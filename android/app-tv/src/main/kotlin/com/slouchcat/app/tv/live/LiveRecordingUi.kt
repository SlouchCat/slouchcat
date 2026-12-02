package com.slouchcat.app.tv.live

import android.text.format.DateUtils
import android.text.format.Formatter
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.ProgressBar
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.browse.runtimeText
import com.slouchcat.app.tv.ui.CardShape
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvImage
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LiveUsageLevel
import com.slouchcat.core.browse.live.keepLastCount
import com.slouchcat.core.browse.live.level
import com.slouchcat.core.browse.live.liveRowKindRes
import com.slouchcat.core.browse.live.liveGapReasonRes
import com.slouchcat.core.browse.live.liveRecordingFailRes
import com.slouchcat.core.browse.live.liveRecordingKindRes
import com.slouchcat.core.browse.live.liveRecordingStateRes
import com.slouchcat.core.browse.live.liveWarningKindRes
import com.slouchcat.core.browse.live.running
import com.slouchcat.core.browse.live.unwatched
import com.slouchcat.core.browse.live.usedBytes
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.design.slouchcatIcon
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl

/*
 * What the recording pages of the TV app share (concept 28 stage 5, `14` 3.8 to 3.14, 4.10; mockup
 * `tv/js/pages-3.js` `tvRecCard`, `tvStore`, `tvKeepText`): the icons of the mockup the shared set
 * lacks, the sign «● Nimmt auf», the card of a recording, the storage of the account, the words of a
 * retention, a state, a warning. Only what the server says is put into words (rule 12).
 */

/** The icons of the recordings (mockup `core.js` `record`, `stop`, `calendar`, `edit`), in the live area. */
object RecordingIcons {
    val Record: ImageVector by lazy { slouchcatIcon("record", """<circle cx="12" cy="12" r="6.5" fill="currentColor" stroke="none"/>""") }
    val Stop: ImageVector by lazy { slouchcatIcon("stop", """<rect x="6.5" y="6.5" width="11" height="11" rx="1.5"/>""") }
    val Calendar: ImageVector by lazy { slouchcatIcon("calendar", """<rect x="3.5" y="5" width="17" height="15" rx="2"/><path d="M3.5 10h17M8 3v4M16 3v4"/>""") }
    val Edit: ImageVector by lazy { slouchcatIcon("edit", """<path d="M4 20h4L19 9l-4-4L4 16z"/><path d="m13.5 6.5 4 4"/>""") }
}

/** Focus keys and test tags of the recording pages and dialogs. */
object RecordingKeys {
    const val WAIT = "rec-wait"
    const val RETRY = "rec-retry"
    const val EMPTY = "rec-empty"
    const val SCHEDULED = "rec-scheduled"
    const val NEW = "rec-new"
    const val PROFILES = "rec-profiles"
    const val USAGE = "rec-usage"
    const val ROW_RUNNING = "running"
    const val ROW_NEW = "fresh"
    const val ROW_ALL = "all"
    const val ROW_FAILED = "failed"
    const val FOLD_FAILED = "rec-fold-failed"
    const val PLAY = "rec-play"
    const val RESUME = "rec-resume"
    const val FROM_START = "rec-from-start"
    const val FROM_PRE_ROLL = "rec-from-pre-roll"
    const val RUNNING_NOTE = "rec-running-note"
    const val RETENTION = "rec-retention"
    const val STOP = "rec-stop"
    const val DELETE = "rec-delete"
    const val TO_RECORDINGS = "rec-to-recordings"
    const val TIMELINE = "rec-timeline"
    const val WARNINGS = "rec-warnings"
    const val TO_SCHEDULED = "rec-to-scheduled"
    const val MENU_EDIT = "rec-menu-edit"
    const val MENU_CANCEL = "rec-menu-cancel"
    const val MENU_EXTEND = "rec-menu-extend"
    const val MENU_STOP = "rec-menu-stop"
    const val MENU_MINE = "rec-menu-mine"
    fun card(row: String, id: String) = "$row-$id"
    fun scheduled(id: String) = "rec-sched-$id"
    fun scheduledTime(id: String) = "rec-sched-$id-time"
    fun warning(key: String) = "rec-warn-$key"
    fun profile(id: Long) = "rec-profile-$id"
    fun avatar(id: Long) = "rec-avatar-$id"
    fun profileRow(id: String) = "rec-prow-$id"
    fun profilePlay(id: String) = "rec-prow-$id-play"
    fun profileDelete(id: String) = "rec-prow-$id-del"
}

/** The size of a recording in the device's words («4,1 GB»). */
@Composable
fun sizeText(bytes: Long): String {
    val context = LocalContext.current
    return remember(bytes, context) { Formatter.formatShortFileSize(context, bytes) }
}

/** A day as «27.12.» (the line «Wird am 27.12. gelöscht»). */
@Composable
fun shortDay(ms: Long): String {
    val context = LocalContext.current
    return remember(ms, context) { DateUtils.formatDateTime(context, ms, DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_NO_YEAR or DateUtils.FORMAT_NUMERIC_DATE) }
}

/** «Heute, 20:15». */
@Composable
fun whenText(ms: Long): String = dayText(ms) + " " + clockText(ms)

/** «20:15–21:45» of the core of a recording (without pre- and post-roll); an open end shows the start alone. */
@Composable
fun coreRange(row: LiveRecordingBrief): String {
    val end = row.end ?: return clockText(row.start)
    return stringResource(R.string.live_epg_range, clockText(row.start), clockText(end))
}

/** «Ein starkes Team · «Tödliche Ernte»». */
@Composable
fun fullTitle(title: String, subtitle: String?): String =
    if (subtitle.isNullOrBlank()) title else stringResource(R.string.live_recordings_titleWithSubtitle, title, subtitle)

/** The length of the programme in the recording, to now while it runs. */
fun coreMinutes(row: LiveRecordingBrief, now: Long): Int = (((row.end ?: now).coerceAtMost(maxOf(now, row.start)) - row.start) / REC_MINUTE_MS).toInt().coerceAtLeast(0)

/** «Wird am 27.12. gelöscht», «7 Tage», «Behalten, bis du löschst» (`14` 3.8). */
@Composable
fun retentionText(retention: LiveRecordingRetention): String {
    val deleteAt = retention.deleteAt
    val days = retention.days
    return when {
        retention.mode == LiveRecordingRetention.Mode.DAYS && deleteAt != null -> stringResource(R.string.live_recordings_retention_deleteAt, shortDay(deleteAt))
        retention.mode == LiveRecordingRetention.Mode.DAYS && days != null -> pluralCount(R.plurals.live_recordings_retention_days, days.value)
        retention.mode == LiveRecordingRetention.Mode.KEPT -> stringResource(R.string.live_recordings_retention_kept)
        // Stage 6: «Behalte die letzten 10 Folgen» of a rule (Z-12).
        retention.keepLastCount != null -> pluralCount(R.plurals.live_recordings_retention_keepLast, retention.keepLastCount!!)
        else -> stringResource(R.string.live_recordings_retention_unlimited)
    }
}

/** A choice of «Aufbewahren»: «bis du löschst» or «7 Tage». */
@Composable
fun retentionChoice(choice: LiveRetentionSuggestion): String =
    if (choice == LiveRetentionSuggestion._0 || choice == LiveRetentionSuggestion.UNKNOWN_DEFAULT_OPEN_API) {
        stringResource(R.string.live_recordings_retention_untilDeleted)
    } else {
        pluralCount(R.plurals.live_recordings_retention_days, choice.value)
    }

/** «Einzeln», «Manuell», «Sofortaufnahme»; a kind of a later stage says nothing. */
@Composable
fun kindWord(kind: LiveRecordingKind): String = liveRecordingKindRes(kind)?.let { stringResource(it) }.orEmpty()

/** The kind of a row as LS-11 and LS-14 name it (stage 6): «Einzeln», «Manuell», «Serie», «Wiederkehrend». */
@Composable
fun rowKindWord(row: LiveRecordingBrief): String = liveRowKindRes(row)?.let { stringResource(it) }.orEmpty()

/** «von dir beendet», «Recht entzogen» … */
@Composable
fun cancelText(reason: LiveRecordingBrief.CancelReason?): String = stringResource(
    when (reason) {
        LiveRecordingBrief.CancelReason.RIGHT_REVOKED -> R.string.live_recordings_cancel_right_revoked
        LiveRecordingBrief.CancelReason.CHANNEL_DELETED -> R.string.live_recordings_cancel_channel_deleted
        LiveRecordingBrief.CancelReason.MERGED -> R.string.live_recordings_cancel_merged
        else -> R.string.live_recordings_cancel_profile
    },
)

/** The tone and word of the sign on a card (`14` 3.8): running, with gaps, failed, cancelled, files missing. */
data class RecordingBadge(val text: String, val running: Boolean, val tone: NoteTone)

@Composable
fun recordingBadge(row: LiveRecordingBrief): RecordingBadge? = when {
    row.filesMissing == true -> RecordingBadge(stringResource(R.string.live_recordings_filesMissing), false, NoteTone.Bad)
    row.state.running -> RecordingBadge(stringResource(liveRecordingStateRes(row.state)), true, NoteTone.Bad)
    row.state == LiveRecordingState.INCOMPLETE -> RecordingBadge(stringResource(liveRecordingStateRes(row.state)), false, NoteTone.Warn)
    row.state == LiveRecordingState.FAILED -> RecordingBadge(stringResource(liveRecordingStateRes(row.state)), false, NoteTone.Bad)
    row.state == LiveRecordingState.CANCELLED -> RecordingBadge(stringResource(R.string.live_recordings_cancelledBecause, cancelText(row.cancelReason)), false, NoteTone.Warn)
    else -> null
}

/**
 * The sign of a recording on a card or over the picture: the dot in `live.record.base` beside the
 * word, never the dot alone (`14` 6.12). [running] the red dot; else the word on its tone.
 */
@Composable
fun RecordingSign(text: String, modifier: Modifier = Modifier, running: Boolean = true, tone: NoteTone = NoteTone.Plain) {
    val c = SlouchcatTheme.colors
    Row(
        modifier
            .background(SlouchcatTokens.Color.Scrim.Solid, RoundedCornerShape(TvDimens.radiusBadge))
            .padding(horizontal = TvDimens.Badge.Pad, vertical = TvDimens.xs / 2),
        horizontalArrangement = Arrangement.spacedBy(TvDimens.xs),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (running) Box(Modifier.size(TvDimens.s + TvDimens.xs).background(SlouchcatTokens.Color.Live.Record.Base, CircleShape))
        Text(
            text,
            style = TvType.badge,
            color = when (tone) {
                NoteTone.Warn -> c.warn
                NoteTone.Bad -> if (running) c.tx else c.danger
                NoteTone.Plain -> c.tx
            },
            maxLines = 1,
        )
    }
}

/** The line under the title of a card: «Testsender 1 · Mo., 30. Nov. · 1 h 42 min», what it writes, or why it failed. */
@Composable
fun recordingLine(row: LiveRecordingBrief, now: Long): String {
    val sep = stringResource(R.string.format_separator)
    return when {
        row.state.running -> stringResource(R.string.live_recordings_writingSince, coreRange(row), sizeText(row.bytes ?: 0))
        row.state == LiveRecordingState.FAILED -> stringResource(liveRecordingFailRes(row.failReason))
        else -> listOf(row.channelName, dayText(row.start), runtimeText(coreMinutes(row, now))).joinToString(sep)
    }
}

/**
 * A card of a recording (`tvRecCard`, `14` 3.8 TV): the programme's picture or the initials of the
 * channel on a calm plate, the sign (running, with gaps, failed, «Neu»), title, the line, the
 * progress of the own playback and the retention. OK opens LS-09.
 */
@Composable
fun RecordingCard(row: LiveRecordingBrief, server: HttpUrl?, now: Long, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val corner = RoundedCornerShape(TvDimens.radiusCard)
    val ring = RoundedCornerShape(TvDimens.radiusCard + TvDimens.Card.RingGap)
    val badge = recordingBadge(row)
    val fresh = badge == null && row.state == LiveRecordingState.COMPLETED && row.unwatched
    val line = recordingLine(row, now)
    val keep = retentionText(row.retention).takeIf { row.state != LiveRecordingState.FAILED }
    val title = fullTitle(row.title, row.subtitle)
    val said = listOfNotNull(title, row.channelName.takeIf { row.state.running }, line, badge?.text, stringResource(R.string.live_recordings_new).takeIf { fresh }, keep).joinToString(", ")
    Column(Modifier.width(TvDimens.Card.Wide), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Surface(
            onClick = onClick,
            modifier = modifier
                .fillMaxWidth()
                .aspectRatio(CardShape.Wide.ratio)
                .semantics(mergeDescendants = true) { contentDescription = said },
            shape = ClickableSurfaceDefaults.shape(shape = corner),
            colors = ClickableSurfaceDefaults.colors(containerColor = c.s2, focusedContainerColor = c.s2, pressedContainerColor = c.s2),
            scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScale),
            border = ClickableSurfaceDefaults.border(focusedBorder = Border(BorderStroke(TvDimens.Card.Ring, c.tx), inset = -TvDimens.Card.RingGap, shape = ring)),
        ) {
            Box(Modifier.fillMaxSize().clip(corner), contentAlignment = Alignment.Center) {
                val image = programmeImage(server, row.image)
                if (image != null) TvImage(image, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                else Text(initials(row.channelName), style = TvType.h1, color = c.tx2, maxLines = 1)
                val sign = Modifier.align(Alignment.TopStart).padding(TvDimens.s)
                when {
                    badge != null -> RecordingSign(badge.text, sign, running = badge.running, tone = badge.tone)
                    fresh -> RecordingSign(stringResource(R.string.live_recordings_new), sign, running = false)
                }
            }
        }
        Text(title, style = TvType.bodyStrong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(line, style = TvType.small, color = if (row.state == LiveRecordingState.FAILED) c.tx else c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
        watchedShare(row, now)?.let { ProgressBar(it, TvDimens.Card.Wide) }
        if (keep != null) Text(keep, style = TvType.small, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** How far the own playback came, 0..1; `null` without one or when watched (`14` 3.8 «Fortschritt»). */
fun watchedShare(row: LiveRecordingBrief, now: Long): Float? {
    val progress = row.progress ?: return null
    if (progress.watched) return null
    val total = ((row.end ?: now) - row.start) + ((row.preMinutes ?: 0) + (row.postMinutes ?: 0)) * REC_MINUTE_MS
    if (total <= 0 || progress.positionMs <= 0) return null
    return (progress.positionMs.toFloat() / total).coerceIn(0f, 1f)
}

/**
 * «Speicher des Kontos: 142 von 200 GB belegt» with the bar of the own part and the other profiles'
 * (never their names), the legend, and at 90 % or over the quota the note (`14` 3.8, E-28-46 (a)).
 */
@Composable
fun UsageMeter(usage: LiveRecordingUsage, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val used = sizeText(usage.usedBytes)
    val total = sizeText(usage.quotaBytes)
    val own = stringResource(R.string.live_recordings_usage_own, stringResource(R.string.live_recordings_usage_you), sizeText(usage.ownBytes))
    val others = stringResource(R.string.live_recordings_usage_others, sizeText(usage.otherProfilesBytes))
    val free = stringResource(R.string.live_recordings_usage_free, sizeText(usage.freeBytes.coerceAtLeast(0)))
    val title = stringResource(R.string.live_recordings_usage_title, used, total)
    val sep = stringResource(R.string.format_separator)
    Column(modifier.widthIn(max = TvDimens.Note.Max).testTag(RecordingKeys.USAGE), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
        Column(Modifier.semantics(mergeDescendants = true) { contentDescription = listOf(title, own, others, free).joinToString(sep) }, verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
            Text(title, style = TvType.bodyStrong, color = c.tx)
            BoxWithConstraints(Modifier.fillMaxWidth().height(TvDimens.Card.Progress * 2).clip(CircleShape).background(SlouchcatTokens.Tv.Color.GlassStrong)) {
                val quota = usage.quotaBytes.coerceAtLeast(1).toFloat()
                val ownShare = (usage.ownBytes / quota).coerceIn(0f, 1f)
                val otherShare = (usage.otherProfilesBytes / quota).coerceIn(0f, 1f - ownShare)
                Box(Modifier.width(maxWidth * ownShare).fillMaxHeight().background(c.accent))
                Box(Modifier.offset(x = maxWidth * ownShare).width(maxWidth * otherShare).fillMaxHeight().background(c.tx2))
            }
            Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                Legend(own, c.accent)
                Legend(others, c.tx2)
                Legend(free, null)
            }
        }
        when (usage.level) {
            LiveUsageLevel.Over -> TvNote(stringResource(R.string.live_recordings_usage_overTitle, used, total) + " " + stringResource(R.string.live_recordings_usage_over), tone = NoteTone.Bad, small = true)
            LiveUsageLevel.Nearly -> TvNote(stringResource(R.string.live_recordings_usage_nearlyTitle) + " " + stringResource(R.string.live_recordings_usage_nearly), tone = NoteTone.Warn, small = true)
            LiveUsageLevel.Normal -> Unit
        }
    }
}

@Composable
private fun Legend(text: String, color: Color?) {
    val c = SlouchcatTheme.colors
    Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.xs), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(TvDimens.s + TvDimens.xs).clip(CircleShape).background(color ?: SlouchcatTokens.Tv.Color.GlassStrong))
        Text(text, style = TvType.small, color = c.tx2, maxLines = 1)
    }
}

/** «Von 19:41 bis 19:44: Der Sender war nicht erreichbar.», «Seit 20:01: …». */
@Composable
fun gapText(gap: LiveRecordingGap): String {
    val reason = liveGapReasonRes(gap.reason)?.let { stringResource(it) }.orEmpty()
    val to = gap.to
    return if (to == null) stringResource(R.string.live_recordings_gapOpen, clockText(gap.from), reason) else stringResource(R.string.live_recordings_gapAt, clockText(gap.from), clockText(to), reason)
}

/**
 * The line of a recording with its gaps hatched (`LiveSeekBar` variant recording, `14` 3.9, 6.5):
 * pre- and post-roll lighter, a gap in the stripes of `live.cell.gap`; [position] 0..1 the place of
 * the player, `null` on LS-09.
 */
@Composable
fun RecordingLine(start: Long, end: Long, preMs: Long, postMs: Long, gaps: List<LiveRecordingGap>, now: Long, modifier: Modifier = Modifier, height: Dp = TvDimens.Card.Progress * 2, position: Float? = null) {
    val c = SlouchcatTheme.colors
    val from = start - preMs
    val to = maxOf(end + postMs, from + 1)
    val span = (to - from).toFloat()
    val stripe = c.tx
    BoxWithConstraints(modifier.fillMaxWidth().height(height).clip(CircleShape).background(c.ctl)) {
        val w = maxWidth
        fun x(ms: Long) = w * ((ms - from).coerceIn(0, to - from) / span)
        // Pre- and post-roll a step lighter than the programme.
        Box(Modifier.width(x(start)).fillMaxHeight().background(c.tx3))
        Box(Modifier.offset(x = x(end)).width(w - x(end)).fillMaxHeight().background(c.tx3))
        if (position != null) Box(Modifier.width(w * position.coerceIn(0f, 1f)).fillMaxHeight().background(c.accent))
        for (gap in gaps) {
            if (gap.reason == LiveRecordingGap.Reason.SOURCE_SWITCHED) continue
            val g0 = x(gap.from)
            val g1 = x(gap.to ?: now)
            Box(
                Modifier
                    .offset(x = g0)
                    .width((g1 - g0).coerceAtLeast(TvDimens.xs))
                    .fillMaxHeight()
                    .background(c.bg)
                    .drawBehind {
                        val step = TvDimens.s.toPx()
                        var x0 = -size.height
                        while (x0 < size.width) {
                            // Light stripes on the dark ground: ≥ 3:1 against the ground and the line beside the gap (WCAG 1.4.11).
                            drawLine(stripe, Offset(x0, size.height), Offset(x0 + size.height, 0f), strokeWidth = TvDimens.borderThick.toPx())
                            x0 += step
                        }
                    },
            )
        }
    }
}

/** The word of a warning's kind; `null` for one this app does not know. */
@Composable
fun warningKind(kind: LiveWarningKind): String? = liveWarningKindRes(kind)?.let { stringResource(it) }

/** What a warning is about: an appointment, or the choices of a dialog before it is saved. */
data class WarningSubject(val title: String, val channelName: String, val start: Long, val end: Long?, val adjustedFrom: Long? = null) {
    companion object {
        fun of(row: LiveRecordingBrief) = WarningSubject(row.title, row.channelName, row.start, row.end, row.adjustedFrom)
    }
}

/** «20:15–21:45» of [subject]. */
@Composable
private fun subjectRange(subject: WarningSubject): String =
    subject.end?.let { stringResource(R.string.live_epg_range, clockText(subject.start), clockText(it)) } ?: clockText(subject.start)

/** What a warning means (`14` 3.12, web `warningText`); [other] the second appointment of an overlap or a duplicate. */
@Composable
fun warningText(warning: LiveWarning, row: WarningSubject, other: LiveRecordingBrief? = null): String {
    val free = warning.freeBytes
    val needed = warning.neededBytes
    return when (warning.kind) {
        LiveWarningKind.QUOTA -> if (free != null && needed != null) stringResource(R.string.live_recordings_warning_quotaBytes, sizeText(free), sizeText(needed)) else stringResource(R.string.live_recordings_warning_quota)
        LiveWarningKind.STORAGE -> stringResource(R.string.live_recordings_warning_storage)
        LiveWarningKind.SERVER_BUSY -> stringResource(R.string.live_recordings_warning_server_busy)
        LiveWarningKind.CHANNEL_GONE -> stringResource(R.string.live_recordings_warning_channel_gone, row.channelName)
        LiveWarningKind.PROGRAMME_GONE -> stringResource(R.string.live_recordings_warning_programme_gone, row.title, row.channelName, dayText(row.start))
        LiveWarningKind.SINGLE_STREAM -> stringResource(R.string.live_recordings_warning_single_stream)
        LiveWarningKind.OVERLAP -> if (other != null) stringResource(R.string.live_recordings_warning_overlapWith, row.title, other.title, coreRange(other)) else stringResource(R.string.live_recordings_warning_overlap, row.title)
        LiveWarningKind.DUPLICATE -> if (other != null) stringResource(R.string.live_recordings_warning_duplicateWith, row.title, whenText(other.start), other.channelName) else stringResource(R.string.live_recordings_warning_duplicate, row.title)
        LiveWarningKind.TIME_CHANGED -> row.adjustedFrom?.let { stringResource(R.string.live_recordings_warning_time_changedFrom, subjectRange(row), clockText(it)) } ?: stringResource(R.string.live_recordings_warning_time_changed, subjectRange(row))
        LiveWarningKind.DST_GAP -> stringResource(R.string.live_recordings_warning_dst_gap, subjectRange(row))
        LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API -> ""
    }
}

/** The tone of a warning's severity. */
val LiveWarning.Severity.tone: NoteTone
    get() = when (this) {
        LiveWarning.Severity.DANGER -> NoteTone.Bad
        LiveWarning.Severity.WARNING -> NoteTone.Warn
        else -> NoteTone.Plain
    }

/** The notes a profile hides with «OK» (`acknowledge`, web `NOTE_KINDS`); conflicts stay until they are gone. */
val NOTE_KINDS = setOf(LiveWarningKind.OVERLAP, LiveWarningKind.DUPLICATE, LiveWarningKind.TIME_CHANGED, LiveWarningKind.DST_GAP)

/** The sign of a warning as an icon: information or a warning. */
fun LiveWarning.Severity.icon(): ImageVector = if (this == LiveWarning.Severity.INFO) SlouchcatIcon.Info.vector else SlouchcatIcon.Alert.vector

private const val REC_MINUTE_MS = 60_000L
