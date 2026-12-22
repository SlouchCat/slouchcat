package com.slouchcat.app.tv.recordings

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.livetv.LiveLogo
import com.slouchcat.app.tv.ui.BadgeTone
import com.slouchcat.app.tv.ui.CardShape
import com.slouchcat.app.tv.ui.TvBadge
import com.slouchcat.app.tv.ui.TvCard
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RuleState
import com.slouchcat.core.browse.recordings.recordingStateRes
import com.slouchcat.core.browse.recordings.recordingTitle
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.strings.R

/** Test tags of the tiles and cards of the recordings. */
internal object RecordingTileKeys {
    fun line(id: String) = "recording-line-$id"

    fun card(id: String) = "recording-card-$id"

    fun fallback(id: String) = "recording-fallback-$id"

    /** «Datum · Dauer» and the progress of a fallback card. */
    const val FALLBACK_LINE = "recording-fallback-line"
    const val FALLBACK_PROGRESS = "recording-fallback-progress"
}

/** The word of a state with its tone and sign (14.1: never the colour alone). */
internal data class StateBadge(val text: String, val tone: BadgeTone, val icon: ImageVector?)

/** The badge of [state]; `null` for one a newer server sends. */
@Composable
internal fun stateBadge(state: LiveRecordingState): StateBadge? {
    val word = recordingStateRes(state)?.let { stringResource(it) } ?: return null
    return when (state) {
        // `BadgeTone.Accent` draws the dot of «● Aufnahme läuft».
        LiveRecordingState.LiveRecordingStateRecording -> StateBadge(word, BadgeTone.Accent, null)
        LiveRecordingState.LiveRecordingStateWaiting -> StateBadge(word, BadgeTone.Warn, SlouchcatIcon.Clock.vector)
        LiveRecordingState.LiveRecordingStateCompleted -> StateBadge(word, BadgeTone.Ok, SlouchcatIcon.Check.vector)
        LiveRecordingState.LiveRecordingStateFailed -> StateBadge(word, BadgeTone.Bad, SlouchcatIcon.Alert.vector)
        LiveRecordingState.LiveRecordingStateIncomplete -> StateBadge(word, BadgeTone.Warn, SlouchcatIcon.Alert.vector)
        LiveRecordingState.LiveRecordingStateCancelled -> StateBadge(word, BadgeTone.Plain, SlouchcatIcon.Close.vector)
        else -> StateBadge(word, BadgeTone.Plain, SlouchcatIcon.Clock.vector)
    }
}

/** The badge of the state of a series rule: «Aktiv» with a check, the others with a warning sign (never the colour alone). */
internal fun ruleBadge(state: RuleState, word: String): StateBadge =
    StateBadge(word, if (state.ok) BadgeTone.Ok else BadgeTone.Warn, if (state.ok) SlouchcatIcon.Check.vector else SlouchcatIcon.Alert.vector)

/**
 * A tile of the recordings in a column (mockup `tv-tile`, 14.9; the row of «Wünsche» as model):
 * the channel's [logo], [title], [line] (day and time or the channel), [why] in one sentence (the
 * reason of a waiting one, «Erstellt von»), the state with its word. [warn]: a waiting one gets the
 * frame of the warning colour. In focus light like every row of the app. The screen reader reads
 * everything as one name; OK [onClick] (the menu of its actions).
 */
@Composable
internal fun RecordingLine(
    logo: Any?,
    title: String,
    line: String,
    why: String?,
    badge: StateBadge?,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    warn: Boolean = false,
    onMenu: ((held: Boolean) -> Unit)? = null,
) {
    val c = SlouchcatTheme.colors
    var focused by remember { mutableStateOf(false) }
    val shape = RoundedCornerShape(TvDimens.radiusPanel)
    // Said in the list format of the language (H-12 of the review of 7c).
    val said = listOfNotNull(title, line, why, badge?.text).joinToString(stringResource(R.string.format_listSeparator))
    Surface(
        onClick = onClick,
        onLongClick = onMenu?.let { { it(true) } },
        modifier = modifier
            .fillMaxWidth()
            .onFocusChanged { focused = it.isFocused }
            .menuKey(stringResource(R.string.tv_liveTv_menu, title), onMenu)
            .semantics(mergeDescendants = true) { contentDescription = said },
        shape = ClickableSurfaceDefaults.shape(shape = shape),
        colors = ClickableSurfaceDefaults.colors(containerColor = c.s1, contentColor = c.tx, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
        border = ClickableSurfaceDefaults.border(
            border = Border(BorderStroke(TvDimens.borderThin, if (warn) c.warn else c.line), shape = shape),
            focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = shape),
        ),
        scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScaleSmall),
    ) {
        Row(Modifier.padding(horizontal = TvDimens.l, vertical = TvDimens.m), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            LiveLogo(logo, TvDimens.Menu.Icon, maxWidth = TvDimens.Menu.IconBox)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                val quiet = if (focused) c.bg else c.tx2
                Text(title, style = TvType.bodyStrong, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(line, style = TvType.small, color = quiet, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (why != null) Text(why, style = TvType.small, color = if (focused) c.bg else if (warn) c.warn else c.tx3, maxLines = 3)
                badge?.let { TvBadge(it.text, tone = it.tone, icon = it.icon, onLight = focused) }
            }
        }
    }
}

/**
 * A finished recording as a poster card (14.4, 14.9): its poster over [TvCard], else the
 * [RecordingFallbackCard] (E-M8). The state with its word on the cover, the profile's progress;
 * the screen reader reads state, title, channel and date and the reason.
 */
@Composable
internal fun RecordingCard(
    recording: LiveRecording,
    images: ServerImages?,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    width: Dp? = CardShape.Poster.width,
    onMenu: ((held: Boolean) -> Unit)? = null,
) {
    val title = recordingTitle(recording)
    val separator = stringResource(R.string.format_separator)
    val series = isSeriesCard(recording)
    val caption = listOf(recording.channelName, if (series) pluralCount(R.plurals.liveTv_recordings_episodes, recording.episodes ?: 0) else dayText(recording.start)).joinToString(separator)
    val state = stateBadge(recording.state)
    val note = recordingNote(recording)
    val said = listOfNotNull(state?.text, title, caption, note).joinToString(stringResource(R.string.format_listSeparator))
    val progress = recording.progress?.takeIf { it.positionMs > 0 && it.durationMs > 0 }?.let { (it.positionMs.toFloat() / it.durationMs).coerceIn(0f, 1f) }
    val poster = images?.recordingPosters(recording.id, recording.metadata?.images)
    val widthPx = with(LocalDensity.current) { (width ?: TvDimens.Card.Width).roundToPx() }
    val image = poster?.takeIf { !it.isEmpty }?.pick(widthPx)
    if (image != null) {
        TvCard(
            said,
            image,
            onClick,
            modifier.menuKey(stringResource(R.string.tv_liveTv_menu, title), onMenu).testTag(RecordingTileKeys.card(recording.id)),
            caption = title,
            subcaption = caption,
            tag = state?.text,
            progress = progress,
            width = width,
            onLongClick = onMenu?.let { { it(true) } },
        )
    } else {
        val line = dayText(recording.start) + separator + pluralCount(R.plurals.liveTv_recordings_dialog_minutes, recordingMinutes(recording.start, recording.end).toInt())
        RecordingFallbackCard(
            logo = images?.liveLogo(recording.channelId),
            overline = recording.programme?.subtitle ?: recording.channelName,
            title = title,
            line = line,
            said = said,
            badge = state,
            progress = progress,
            onClick = onClick,
            modifier = modifier.testTag(RecordingTileKeys.fallback(recording.id)),
            width = width?.let { CardShape.Wide.width },
            onMenu = onMenu,
        )
    }
}

/**
 * The fallback card of a recording without a poster (E-M8, mockup `.subst`), wide ([CardShape.Wide],
 * W-2 of the design review of 7c): on a ground in the shades of the theme the channel's logo on the
 * left; beside it the state as a badge with its tone and sign (never the colour alone; H-12 of the
 * review of 7c), the overline (episode or channel), the title and «Datum · Dauer», the progress over
 * the width of the words. With a large font the badge leaves its sign out and the overline gives its
 * room to the title (the screen reader says it), so the word of the state always stands whole (it
 * breaks at a space, never inside a word). Its own building block, not a variant of [TvCard]
 * (decision of 20 December 2026); frame and focus as a card.
 */
@Composable
internal fun RecordingFallbackCard(
    logo: Any?,
    overline: String,
    title: String,
    line: String,
    said: String,
    badge: StateBadge?,
    progress: Float?,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    width: Dp? = CardShape.Wide.width,
    onMenu: ((held: Boolean) -> Unit)? = null,
) {
    val c = SlouchcatTheme.colors
    val corner = RoundedCornerShape(TvDimens.radiusCard)
    val ring = RoundedCornerShape(TvDimens.radiusCard + TvDimens.Card.RingGap)
    val large = LocalDensity.current.fontScale > 1f
    Surface(
        onClick = onClick,
        onLongClick = onMenu?.let { { it(true) } },
        modifier = modifier
            .menuKey(stringResource(R.string.tv_liveTv_menu, title), onMenu)
            .then(if (width != null) Modifier.width(width) else Modifier.fillMaxWidth())
            .aspectRatio(CardShape.Wide.ratio)
            .semantics(mergeDescendants = true) { contentDescription = said },
        shape = ClickableSurfaceDefaults.shape(shape = corner),
        colors = ClickableSurfaceDefaults.colors(containerColor = c.s2, focusedContainerColor = c.s2, pressedContainerColor = c.s2),
        scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScale),
        border = ClickableSurfaceDefaults.border(focusedBorder = Border(BorderStroke(TvDimens.Card.Ring, c.tx), inset = -TvDimens.Card.RingGap, shape = ring)),
    ) {
        Row(
            Modifier.fillMaxSize().clip(corner).background(Brush.verticalGradient(listOf(c.s3, c.s2, c.s1))).padding(TvDimens.m),
            horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
        ) {
            LiveLogo(logo, TvDimens.Menu.Icon, maxWidth = TvDimens.Menu.IconBox)
            Column(Modifier.weight(1f).fillMaxHeight(), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                badge?.let { TvBadge(it.text, tone = it.tone, icon = it.icon.takeIf { !large }) }
                if (!large) Text(overline, style = TvType.small, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(title, style = TvType.bodyStrong, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                Text(line, style = TvType.small, color = c.tx3, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.testTag(RecordingTileKeys.FALLBACK_LINE))
                if (progress != null) BoxWithConstraints(Modifier.fillMaxWidth().testTag(RecordingTileKeys.FALLBACK_PROGRESS)) { com.slouchcat.app.tv.browse.ProgressBar(progress, maxWidth) }
            }
        }
    }
}

/**
 * The menu key opens the menu of a tile, card or episode (concept 32, E-M21; OK held is the
 * element's long click); a screen reader gets the menu as an action named [label].
 */
internal fun Modifier.menuKey(label: String, onMenu: ((held: Boolean) -> Unit)?): Modifier = if (onMenu == null) {
    this
} else {
    onKeyEvent { event ->
        if (event.type == KeyEventType.KeyDown && event.key == Key.Menu) {
            onMenu(false)
            true
        } else {
            false
        }
    }.semantics { customActions = listOf(CustomAccessibilityAction(label) { onMenu(false); true }) }
}
