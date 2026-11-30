package com.slouchcat.app.mobile.live

import android.content.res.Resources
import android.icu.text.MeasureFormat
import android.icu.util.Measure
import android.icu.util.MeasureUnit
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLocale
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.material3.Text
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetText
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.SwitchRow
import com.slouchcat.core.player.LivePosition
import com.slouchcat.core.player.LiveShiftMessage
import com.slouchcat.core.player.LiveShiftRefusal
import com.slouchcat.core.player.LiveShiftRules
import com.slouchcat.app.mobile.player.timecode
import com.slouchcat.core.strings.R
import kotlin.math.roundToLong

/*
 * The time shift of LS-07 in the phone app (concept 28 stage 4: `14` 4.6 to 4.8, 5.10; mockup `handy`
 * `hpSeekHtml`, `LD-10`): the bar «Zeitversatz» to drag or tap, the sign «−12:30 · Zurück zu Live»
 * with the time of the position, the round buttons −10 s, pause, +10 s, the sheet LD-10, the toasts,
 * and how a distance to live is written and said. The TV app writes them the same way (`app-tv`
 * `LiveShiftUi.kt`); the two apps share no page code.
 */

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

/** The toast of a hint of the time shift (`14` 4.7); [time] writes a time of day («19:52»). */
fun Resources.liveShiftText(message: LiveShiftMessage, time: (Long) -> String): String = when (message) {
    is LiveShiftMessage.Shortened -> getString(R.string.live_player_shortened, time(message.atMs))
    is LiveShiftMessage.OldestGone -> getString(R.string.live_player_oldestGone, time(message.atMs))
    LiveShiftMessage.Unavailable -> getString(R.string.live_errors_timeshiftUnavailable)
    LiveShiftMessage.PausedTooLong -> getString(R.string.live_player_pausedTooLong)
    is LiveShiftMessage.Refused -> getString(
        if (message.refusal == LiveShiftRefusal.NoRight) R.string.live_errors_noTimeshift else R.string.live_errors_timeshiftUnavailable,
    )
}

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
 * The bar «Zeitversatz» of the phone (`LiveSeekBar`, `14` 4.7, mockup `hp-seekrow` and `hp-lbls`):
 * the track from the rewind limit to the live edge, the part played, the starts of programmes as
 * marks, a hatched stub before the limit when the running programme began earlier, the knob;
 * dragging shows the target and seeks when the finger lifts, a tap seeks at once ([onSeekTo] in
 * Unix ms). Under it «seit 20:03» (or «ab 18:41 (höchstens 2 Std.)», with «Vor 20:03 nicht
 * verfügbar» beside a stub) and «Live 20:41»; the times wrap at a large font, never cut. A slider
 * «Zeitversatz» for a screen reader with the time and the distance in words.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun LiveSeekBar(
    position: LivePosition,
    paused: Boolean,
    maxMinutes: Int?,
    programme: LiveChannel?,
    /** The time the finger holds while dragging; `null` else. */
    dragging: Long?,
    onDrag: (Long?) -> Unit,
    onSeekTo: (Long) -> Unit,
    modifier: Modifier = Modifier,
) {
    val c = SlouchcatTheme.colors
    val start = position.startMs
    val span = (position.liveMs - start).coerceAtLeast(1)
    val shown = dragging ?: position.positionMs
    val share = ((shown - start).toFloat() / span).coerceIn(0f, 1f)
    val running = programme?.now
    // The running programme began before the limit: why its beginning cannot be reached.
    val stub = running != null && running.start < start
    val resources = LocalResources.current
    val label = stringResource(R.string.live_player_seekBar)
    val behind = position.liveMs - shown
    val value = when {
        behind < LiveShiftRules.LIVE_SNAP_MS && !paused -> stringResource(R.string.live_player_positionLive, clockText(shown))
        paused -> stringResource(R.string.live_player_positionPaused, clockText(shown), spokenOffset(resources, behind))
        else -> stringResource(R.string.live_player_position, clockText(shown), spokenOffset(resources, behind))
    }
    val at = { fraction: Float -> start + (fraction.coerceIn(0f, 1f) * span).toLong() }
    val since = if (position.moved && maxMinutes != null) {
        stringResource(R.string.live_player_sinceMax, clockText(start), shortDuration(maxMinutes))
    } else {
        stringResource(R.string.live_player_since, clockText(start))
    }
    val lead = if (stub) stringResource(R.string.live_player_notBeforeJoin, clockText(start)) + stringResource(R.string.format_separator) + since else since
    val sinceText = @Composable { Text(lead, style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.testTag(LivePlayerKeys.SINCE)) }
    val edgeText = @Composable { Text(stringResource(R.string.live_player_liveEdge, clockText(position.liveMs)), style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.testTag(LivePlayerKeys.LIVE_EDGE)) }
    // The times beside the track as in the video player, so the bar fits a picture of 16:9 upright;
    // with a large font under it, where they wrap instead of squeezing the track.
    val beside = LocalDensity.current.fontScale <= BESIDE_UP_TO_FONT_SCALE
    Column(modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(if (beside) 10.dp else 0.dp)) {
            if (beside) sinceText()
            if (stub) {
                Box(
                    Modifier
                        .padding(end = MARK)
                        .width(STUB_WIDTH)
                        .height(TRACK)
                        .clip(RoundedCornerShape(TRACK / 2))
                        .background(SlouchcatTokens.Color.Live.Cell.Gap)
                        .testTag(LivePlayerKeys.STUB),
                )
            }
            var width by remember { mutableFloatStateOf(1f) }
            val density = LocalDensity.current
            Box(
                Modifier
                    .weight(1f)
                    .height(TOUCH)
                    .onSizeChanged { width = it.width.toFloat().coerceAtLeast(1f) }
                    .pointerInput(start, span) {
                        detectTapGestures { offset -> onSeekTo(at(offset.x / width)) }
                    }
                    .pointerInput(start, span) {
                        var last = 0L
                        detectHorizontalDragGestures(
                            onDragStart = { offset ->
                                last = at(offset.x / width)
                                onDrag(last)
                            },
                            onDragEnd = {
                                onDrag(null)
                                onSeekTo(last)
                            },
                            onDragCancel = { onDrag(null) },
                        ) { change, _ ->
                            last = at(change.position.x / width)
                            onDrag(last)
                        }
                    }
                    .semantics {
                        contentDescription = label
                        stateDescription = value
                        progressBarRangeInfo = ProgressBarRangeInfo(share, 0f..1f)
                        setProgress { target ->
                            onSeekTo(at(target))
                            true
                        }
                    }
                    .testTag(LivePlayerKeys.SEEK),
                contentAlignment = Alignment.CenterStart,
            ) {
                val shape = RoundedCornerShape(TRACK / 2)
                Box(Modifier.fillMaxWidth().height(TRACK).clip(shape).background(c.tx.copy(alpha = RAIL_ALPHA)))
                Box(Modifier.fillMaxWidth(share).height(TRACK).clip(shape).background(c.accent))
                // The starts of programmes inside the window (`14` 4.7 «Sendungsgrenzen»).
                for (mark in listOfNotNull(running?.start, programme?.next?.start)) {
                    if (mark <= start || mark >= position.liveMs) continue
                    val x = with(density) { (width * (mark - start) / span).toDp() }
                    Box(Modifier.offset(x = x - MARK / 2).size(MARK, TRACK).background(c.bg).testTag(LivePlayerKeys.MARK))
                }
                val knob = with(density) { (width * share).toDp() }
                val size = if (dragging != null) KNOB_DRAGGING else KNOB
                Box(Modifier.offset(x = knob - size / 2).size(size).clip(CircleShape).background(c.accent))
            }
            if (beside) edgeText()
        }
        if (!beside) {
            FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                sinceText()
                edgeText()
            }
        }
    }
}

/**
 * The sign of the live position and the time of the position (`LiveIndicator`, `14` 4.6, mockup
 * `hp-brow`): at the live edge the pill «● LIVE»; behind it a button «−12:30 · Zurück zu Live»,
 * paused «Pausiert · −3:10», both lead back to live, told with the distance in words; beside it the
 * wall-clock time of the position («20:28»), while dragging the target, while the server answers a
 * jump «Springe zu 20:10 …».
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ShiftRow(position: LivePosition?, paused: Boolean, dragging: Long?, seekingMs: Long?, onLive: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    FlowRow(modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp), itemVerticalAlignment = Alignment.CenterVertically) {
        if (position == null || position.atLive && !paused) {
            LivePill(Modifier.testTag(LivePlayerKeys.LIVE))
        } else {
            val resources = LocalResources.current
            val offset = shownOffset(position.behindMs)
            val text = if (paused) stringResource(R.string.live_player_pausedPill, offset) else stringResource(R.string.live_player_shiftedPill, offset)
            val spoken = spokenOffset(resources, position.behindMs)
            val label = if (paused) stringResource(R.string.live_player_pausedLabel, text, spoken) else stringResource(R.string.live_player_shiftedLabel, text, spoken)
            SlouchcatButton(
                text,
                onClick = onLive,
                kind = ButtonKind.Ghost,
                small = true,
                // The distance in words for a screen reader («3 Minuten 10 Sekunden»), not «−3:10».
                modifier = Modifier.testTag(LivePlayerKeys.TO_LIVE).semantics { contentDescription = label },
            )
        }
        val time = when {
            dragging != null -> clockText(dragging)
            seekingMs != null -> stringResource(R.string.live_player_seeking, clockText(seekingMs))
            position != null -> clockText(position.positionMs)
            else -> null
        }
        if (time != null) Text(time, style = SlouchcatType.label, color = c.tx, modifier = Modifier.testTag(LivePlayerKeys.POSITION))
    }
}

/** A round button in the middle of the picture (`hp-bigb`): ◂, −10 s, pause, +10 s, ▸. */
@Composable
fun RoundButton(icon: SlouchcatIcon, label: String, size: Dp, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Box(
        modifier
            .size(size)
            .clip(CircleShape)
            .background(c.bg.copy(alpha = ROUND_ALPHA))
            .border(BorderStroke(1.dp, c.frame), CircleShape)
            .clickable(role = Role.Button, onClickLabel = null, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        SlouchcatIconImage(icon, contentDescription = label, size = size * ICON_SHARE, tint = c.tx)
    }
}

/**
 * LD-10 «Senderwechsel bei Zeitversatz» on the phone (`14` 4.8, 5.10; mockup `handy` `LD-10`): a
 * sheet «Zu 3 Testsender 3 wechseln?» with the distance, «Nicht mehr fragen» (only this device),
 * [Bleiben] first and filled, [Wechseln] beside it. Back, a tap outside and «Bleiben» stay; the
 * choice «Nicht mehr fragen» counts with «Wechseln» only, as in the web and TV apps.
 */
@Composable
fun SwitchQuestion(channel: LiveChannel, paused: Boolean, behindMs: Long, onAnswer: (switch: Boolean, askAgain: Boolean) -> Unit) {
    val resources = LocalResources.current
    var never by rememberSaveable(channel.id) { mutableStateOf(false) }
    val name = listOfNotNull(channel.number?.toString(), channel.name).joinToString(" ")
    val title = stringResource(R.string.live_zap_title, name)
    SlouchcatSheet(title, onDismiss = { onAnswer(false, true) }) {
        Column(Modifier.testTag(LivePlayerKeys.QUESTION)) {
            SheetTitle(title)
            SheetText(stringResource(if (paused) R.string.live_zap_confirmPaused else R.string.live_zap_confirm, roughOffset(resources, behindMs)))
            SwitchRow(
                stringResource(R.string.live_zap_dontAsk),
                checked = never,
                onCheckedChange = { never = it },
                subtitle = stringResource(R.string.live_zap_thisDevice),
                modifier = Modifier.padding(top = 8.dp).testTag(LivePlayerKeys.DONT_ASK),
            )
            SheetActions {
                SlouchcatButton(stringResource(R.string.live_zap_stay), onClick = { onAnswer(false, true) }, kind = ButtonKind.Primary, modifier = Modifier.weight(1f).testTag(LivePlayerKeys.STAY))
                SlouchcatButton(stringResource(R.string.live_zap_switch), onClick = { onAnswer(true, !never) }, kind = ButtonKind.Secondary, modifier = Modifier.weight(1f).testTag(LivePlayerKeys.SWITCH))
            }
        }
    }
}

/** The track's line, its touch height, the knob. */
private val TRACK = 4.dp
private val TOUCH = 44.dp
private val KNOB = 14.dp
private val KNOB_DRAGGING = 20.dp
private val MARK = 2.dp

/** Up to this font scale the times stand beside the track; above it under it. */
private const val BESIDE_UP_TO_FONT_SCALE = 1.3f

/** The hatched stub before the limit. */
private val STUB_WIDTH = 28.dp

/** The share of the icon in a round button; the ground of the round buttons over the picture. */
private const val ICON_SHARE = 0.47f
private const val ROUND_ALPHA = 0.55f
private const val RAIL_ALPHA = 0.28f

private const val MS_PER_S = 1_000L
private const val SECONDS_PER_MINUTE = 60L
private const val MINUTES_PER_HOUR = 60
