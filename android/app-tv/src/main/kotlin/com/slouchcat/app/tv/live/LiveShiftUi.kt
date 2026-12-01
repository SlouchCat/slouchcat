package com.slouchcat.app.tv.live

import android.content.res.Resources
import android.icu.text.MeasureFormat
import android.icu.util.Measure
import android.icu.util.MeasureUnit
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.zIndex
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvMotion
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalLocale
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.testTag
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import com.slouchcat.app.tv.player.timecode
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.TvActions
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDialog
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvSwitch
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.player.LivePosition
import com.slouchcat.core.player.LiveShiftRules
import com.slouchcat.core.strings.R
import kotlin.math.roundToLong

/*
 * The time shift of LS-07 on the TV (concept 28 stage 4: `14` 4.6 to 4.8, 5.10; mockup `tvpBarHtml`):
 * the bar «Zeitversatz» above the controls, the sign «Pausiert · −3:10» or «−12:30 · Zurück zu Live»,
 * the question LD-10 before a switch from a list, and how a distance to live is written and said.
 */

/** The player bar's sizes (the video player's, `SlouchcatTokens.Tv.Size.Player`). */
private val P = SlouchcatTokens.Tv.Size.Player

/** The nearest second: a jump back of ten seconds reads 0:10, also when it landed at 9.9. */
private fun nearest(ms: Long): Long = (ms / MS_PER_S.toDouble()).roundToLong()

/** «12:30», «1:02:05». */
fun shownOffset(ms: Long): String = timecode(nearest(ms) * MS_PER_S)

/** «12 Minuten 30 Sekunden»; at least a second. */
fun spokenOffset(resources: Resources, ms: Long): String {
    val total = nearest(ms).coerceAtLeast(1)
    val minutes = (total / SECONDS_PER_MINUTE).toInt()
    val seconds = (total % SECONDS_PER_MINUTE).toInt()
    return listOfNotNull(
        minutes.takeIf { it > 0 }?.let { resources.getQuantityString(R.plurals.radio_player_shift_minutes, it, it) },
        seconds.takeIf { it > 0 }?.let { resources.getQuantityString(R.plurals.radio_player_shift_seconds, it, it) },
    ).joinToString(" ")
}

/** «12 Minuten» for the question before a switch: whole minutes from one minute on. */
fun roughOffset(resources: Resources, ms: Long): String {
    val total = nearest(ms)
    if (total < SECONDS_PER_MINUTE) return spokenOffset(resources, ms)
    val minutes = (total / SECONDS_PER_MINUTE).toInt()
    return resources.getQuantityString(R.plurals.radio_player_shift_minutes, minutes, minutes)
}

/**
 * The hint of LD-10 on the TV (`14` 5.10: a toast with the rule of the second press): «Du schaust
 * 12 Minuten zeitversetzt. Beim Senderwechsel geht das verloren. Nochmals drücken zum Wechseln».
 */
fun switchHint(resources: Resources, paused: Boolean, behindMs: Long): String = listOf(
    resources.getString(if (paused) R.string.live_zap_confirmPaused else R.string.live_zap_confirm, roughOffset(resources, behindMs)),
    resources.getString(R.string.live_zap_pressAgain),
).joinToString(" ")

/** The longest time shift in a few letters («2 Std.», «30 Min.»), as the web player writes it. */
@Composable
private fun shortDuration(minutes: Int): String {
    val locale = LocalLocale.current.platformLocale
    return remember(minutes, locale) {
        val hours = minutes % MINUTES_PER_HOUR == 0
        val measure = if (hours) Measure(minutes / MINUTES_PER_HOUR, MeasureUnit.HOUR) else Measure(minutes, MeasureUnit.MINUTE)
        MeasureFormat.getInstance(locale, MeasureFormat.FormatWidth.SHORT).format(measure)
    }
}

/**
 * The time shift bar of the TV (`LiveSeekBar`, `14` 4.7, mockup `tvp-seek`): above it «seit 20:03»
 * (or «ab 18:41 (höchstens 2 Std.)») and «Live 20:41»; the track from the rewind limit to the live
 * edge, the part played, the starts of programmes as marks, a hatched stub before the limit when
 * the running programme began earlier («Vor 20:03 nicht verfügbar»), the knob in focus with the
 * time of a spooled target. ←/→ spool ([onSpool], growing steps), OK pauses or plays. Told as a
 * slider «Zeitversatz» with the time and the distance to a screen reader.
 */
@Composable
fun LiveSeekBar(
    position: LivePosition,
    paused: Boolean,
    maxMinutes: Int?,
    programme: LiveChannel?,
    focus: FocusMemory,
    /** A target of the spooling or a jump the server still answers; `null` while nothing moves. */
    target: Long?,
    seeking: Boolean,
    onSpool: (direction: Int, repeat: Boolean, at: Long) -> Unit,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val c = SlouchcatTheme.colors
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    val start = position.startMs
    val span = (position.liveMs - start).coerceAtLeast(1)
    val shown = target ?: position.positionMs
    val share = ((shown - start).toFloat() / span).coerceIn(0f, 1f)
    val now = programme?.now
    val next = programme?.next
    // The running programme began before the limit: why its beginning cannot be reached.
    val stub = now != null && now.start < start
    val label = stringResource(R.string.live_player_seekBar)
    val toggleLabel = stringResource(if (paused) R.string.player_play else R.string.player_pause)
    val behind = position.liveMs - shown
    val resources = LocalResources.current
    val value = when {
        behind < LiveShiftRules.LIVE_SNAP_MS && !paused -> stringResource(R.string.live_player_positionLive, clockText(shown))
        paused -> stringResource(R.string.live_player_positionPaused, clockText(shown), spokenOffset(resources, behind))
        else -> stringResource(R.string.live_player_position, clockText(shown), spokenOffset(resources, behind))
    }
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        // Above the track: the programme that runs and the one after it (`14` 4.7).
        if (now != null || next != null) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(TvDimens.m)) {
                if (now != null) Text(listOf(now.title, clockText(now.start)).joinToString(" "), style = TvType.small, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                else Box(Modifier.weight(1f))
                if (next != null && next.start > position.liveMs) {
                    Text(listOf(next.title, stringResource(R.string.live_player_later, clockText(next.start))).joinToString(" "), style = TvType.small, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
        BoxWithConstraints(
            Modifier
                .fillMaxWidth()
                .height(P.Seek)
                .focusKey(focus, LivePlayerKeys.SEEK)
                .testTag(LivePlayerKeys.SEEK)
                .onKeyEvent { event ->
                    if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                    when (event.key) {
                        Key.DirectionLeft, Key.DirectionRight -> {
                            onSpool(if (event.key == Key.DirectionLeft) -1 else 1, event.nativeKeyEvent.repeatCount > 0, event.nativeKeyEvent.eventTime)
                            true
                        }
                        Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> {
                            if (event.nativeKeyEvent.repeatCount == 0) onToggle()
                            true
                        }
                        else -> false
                    }
                }
                .semantics {
                    contentDescription = label
                    stateDescription = value
                    progressBarRangeInfo = ProgressBarRangeInfo(share, 0f..1f)
                    // OK pauses or plays on: the action says so, not the name of the bar.
                    onClick(toggleLabel) {
                        onToggle()
                        true
                    }
                }
                .focusable(interactionSource = interaction),
            contentAlignment = Alignment.CenterStart,
        ) {
            val stubWidth = if (stub) P.Knob * 2 else 0.dp
            val width = maxWidth - stubWidth
            val track = if (focused) P.TrackFocus else P.Track
            val shape = RoundedCornerShape(track / 2)
            if (stub) {
                // Hatched like a gap of the guide (`14` 4.7: «schraffierter Stummel»).
                Box(
                    Modifier
                        .width(stubWidth - P.ChapterMark)
                        .height(P.TrackFocus)
                        .clip(shape)
                        .drawBehind {
                            val step = TvDimens.s.toPx()
                            var x0 = -size.height
                            while (x0 < size.width) {
                                drawLine(GAP_STRIPE, Offset(x0, size.height), Offset(x0 + size.height, 0f), strokeWidth = TvDimens.borderThick.toPx())
                                x0 += step
                            }
                        }
                        .testTag(LivePlayerKeys.STUB),
                )
            }
            // The part to come in the colour of a control's outline: at least 3:1 on the dark ground.
            Box(Modifier.offset(x = stubWidth).width(width).height(track).clip(shape).background(c.ctl))
            Box(Modifier.offset(x = stubWidth).width(width * share).height(track).clip(shape).background(c.accent))
            // The starts of programmes inside the window (`14` 4.7 «Sendungsgrenzen»).
            for (mark in listOfNotNull(now?.start, next?.start)) {
                if (mark <= start || mark >= position.liveMs) continue
                Box(
                    Modifier
                        .offset(x = stubWidth + width * ((mark - start).toFloat() / span) - P.ChapterMark / 2)
                        .size(P.ChapterMark, track)
                        .background(c.bg)
                        .testTag(LivePlayerKeys.MARK),
                )
            }
            // The live edge: a line at the end of the track.
            Box(Modifier.offset(x = maxWidth - P.ChapterMark).size(P.ChapterMark, P.Knob).background(c.tx))
            if (focused || target != null) {
                Box(
                    Modifier
                        .offset(x = stubWidth + width * share - P.Knob / 2)
                        .size(P.Knob)
                        .border(BorderStroke(P.KnobRing, SlouchcatTokens.Tv.Color.GlassStrong), CircleShape)
                        .padding(P.KnobRing)
                        .clip(CircleShape)
                        .background(c.tx),
                )
            }
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            val since = if (position.moved && maxMinutes != null) {
                stringResource(R.string.live_player_sinceMax, clockText(start), shortDuration(maxMinutes))
            } else {
                stringResource(R.string.live_player_since, clockText(start))
            }
            Text(since, style = TvType.small, color = c.tx2, maxLines = 1)
            if (stub) Text(stringResource(R.string.live_player_notBeforeJoin, clockText(start)), style = TvType.small, color = c.tx2, maxLines = 1, modifier = Modifier.testTag(LivePlayerKeys.STUB_TEXT))
            Box(Modifier.weight(1f))
            when {
                seeking && target != null -> Text(stringResource(R.string.live_player_seeking, clockText(target)), style = TvType.small, color = c.tx, maxLines = 1)
                target != null -> Text(clockText(target), style = TvType.label, color = c.tx, maxLines = 1)
                else -> Unit
            }
            Text(stringResource(R.string.live_player_liveEdge, clockText(position.liveMs)), style = TvType.small, color = c.tx2, maxLines = 1)
        }
    }
}

/**
 * The sign of the live position (`LiveIndicator`, `14` 4.6): at the live edge the pill «● LIVE»
 * ([LivePill]); behind it a button «−12:30 · Zurück zu Live», paused «Pausiert · −3:10», both lead
 * back to live. Told with the distance in words.
 */
@Composable
fun ShiftPill(position: LivePosition?, paused: Boolean, focus: FocusMemory, onLive: () -> Unit, modifier: Modifier = Modifier) {
    if (position == null || position.atLive && !paused) {
        LivePill(modifier)
        return
    }
    val resources = LocalResources.current
    val offset = shownOffset(position.behindMs)
    val text = if (paused) stringResource(R.string.live_player_pausedPill, offset) else stringResource(R.string.live_player_shiftedPill, offset)
    val spoken = spokenOffset(resources, position.behindMs)
    val label = if (paused) stringResource(R.string.live_player_pausedLabel, text, spoken) else stringResource(R.string.live_player_shiftedLabel, text, spoken)
    TvButton(
        text,
        onClick = onLive,
        kind = TvButtonKind.Ghost,
        small = true,
        modifier = modifier
            .focusKey(focus, LivePlayerKeys.TO_LIVE)
            .testTag(LivePlayerKeys.TO_LIVE)
            // The distance in words for a screen reader («3 Minuten 10 Sekunden»), not «−3:10».
            .semantics { contentDescription = label },
    )
}

/**
 * LD-10 «Senderwechsel bei Zeitversatz» for a channel chosen from a list (`14` 4.8, 5.10): «Zu 3
 * Testsender 3 wechseln?», the distance, «Nicht mehr fragen» (only this device), [Bleiben] first and
 * focused, so OK by habit never drops the position; Back stays.
 */
@Composable
fun SwitchQuestion(channel: LiveChannel, paused: Boolean, behindMs: Long, onAnswer: (switch: Boolean, askAgain: Boolean) -> Unit) {
    val c = SlouchcatTheme.colors
    val resources = LocalResources.current
    val stay = remember { FocusRequester() }
    var never by remember { mutableStateOf(false) }
    val name = listOfNotNull(channel.number?.toString(), channel.name).joinToString(" ")
    TvDialog(stringResource(R.string.live_zap_title, name), onDismiss = { onAnswer(false, true) }, initialFocus = stay, modifier = Modifier.testTag(LivePlayerKeys.QUESTION)) {
        Text(
            stringResource(if (paused) R.string.live_zap_confirmPaused else R.string.live_zap_confirm, roughOffset(resources, behindMs)),
            style = TvType.body,
            color = c.tx2,
        )
        Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
            TvSwitch(stringResource(R.string.live_zap_dontAsk), checked = never, onCheckedChange = { never = it }, modifier = Modifier.testTag(LivePlayerKeys.DONT_ASK))
            Text(stringResource(R.string.live_zap_thisDevice), style = TvType.small, color = c.tx2)
        }
        TvActions {
            TvButton(stringResource(R.string.live_zap_stay), onClick = { onAnswer(false, true) }, kind = TvButtonKind.Primary, modifier = Modifier.focusRequester(stay).testTag(LivePlayerKeys.STAY))
            TvButton(stringResource(R.string.live_zap_switch), onClick = { onAnswer(true, !never) }, modifier = Modifier.testTag(LivePlayerKeys.SWITCH))
        }
    }
}

/**
 * A round button of the controls with its seconds under the arrow («10»), like the sound player's
 * 15 and 30 (`ListenScreen` `RoundButton`); the name shows below it in focus, as [IconAction].
 */
@Composable
fun NumberAction(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String, number: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    var focused by remember { mutableStateOf(false) }
    val size = TvDimens.Browse.IconButton
    Box(modifier.zIndex(if (focused) 1f else 0f)) {
        Surface(
            onClick = onClick,
            modifier = Modifier
                .size(size)
                .onFocusChanged { focused = it.isFocused }
                .semantics { contentDescription = label },
            shape = ClickableSurfaceDefaults.shape(shape = CircleShape),
            colors = ClickableSurfaceDefaults.colors(
                containerColor = SlouchcatTokens.Tv.Color.Glass,
                contentColor = c.tx,
                focusedContainerColor = c.tx,
                focusedContentColor = c.bg,
                pressedContainerColor = c.tx,
                pressedContentColor = c.bg,
            ),
            border = ClickableSurfaceDefaults.border(focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = CircleShape)),
            scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScale),
        ) {
            Column(Modifier.align(Alignment.Center), horizontalAlignment = Alignment.CenterHorizontally) {
                TvIcon(icon, P.ButtonIcon)
                // Said with the name («10 Sekunden zurück»), not again on its own.
                Text(number, style = TvType.label, modifier = Modifier.clearAndSetSemantics { testTag = LivePlayerKeys.JUMP_SECONDS })
            }
        }
        Text(
            label,
            style = TvType.label,
            color = c.tx,
            maxLines = 1,
            softWrap = false,
            modifier = Modifier
                .align(Alignment.TopCenter)
                .layout { measurable, constraints ->
                    val placeable = measurable.measure(constraints.copy(minWidth = 0, maxWidth = Constraints.Infinity))
                    layout(0, 0) { placeable.place(-placeable.width / 2, (size + TvDimens.s).roundToPx()) }
                }
                .clearAndSetSemantics { }
                .alpha(if (focused) 1f else 0f),
        )
    }
}

private const val MS_PER_S = 1_000L
private const val SECONDS_PER_MINUTE = 60L
private const val MINUTES_PER_HOUR = 60
