package com.slouchcat.app.mobile.live

import android.content.res.Resources
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.ui.draw.drawBehind
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.downloads.fileSize
import com.slouchcat.app.mobile.media.MediaImage
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveImageRef
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LIVE_RECORDING_PLANNED
import com.slouchcat.core.browse.live.LiveRecordingMessage
import com.slouchcat.core.browse.live.LiveUsageLevel
import com.slouchcat.core.browse.live.level
import com.slouchcat.core.browse.live.liveRecordingFailRes
import com.slouchcat.core.browse.live.liveRecordingFailureRes
import com.slouchcat.core.browse.live.liveRecordingStateRes
import com.slouchcat.core.browse.live.running
import com.slouchcat.core.browse.live.unwatched
import com.slouchcat.core.browse.live.usedBytes
import com.slouchcat.core.design.Badge
import com.slouchcat.core.design.BadgeTone
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl
import java.time.Instant

/*
 * The parts the pages of the recordings share in the phone app (concept 28 stage 5, `14` 3.8 to
 * 3.14, mockup `handy` `hp-rr`, `hp-meter`): the words of a recording (its length, its retention,
 * its state), the red dot of «nimmt auf», a row of a recording, the storage of the account and the
 * texts of the short messages. Only what the server says is put into words (rule 12).
 */

/** The red dot of «nimmt auf» (`live.record`); never the only sign, the words stand beside it. */
@Composable
fun RecordDot(modifier: Modifier = Modifier, size: Dp = 10.dp) {
    Box(modifier.size(size).clip(CircleShape).background(SlouchcatTokens.Color.Live.Record.Base).clearAndSetSemantics {})
}

/** «1 Std. 42 Min.», «25 Min.» of [ms]. */
@Composable
fun lengthText(ms: Long): String {
    // In the units of the live pages («Min.», review N9), never broken inside («1 Std. 42 Min.»).
    val minutes = (ms.coerceAtLeast(0) + MINUTE_MS / 2) / MINUTE_MS
    val locale = androidx.compose.ui.platform.LocalConfiguration.current.locales[0]
    val format = android.icu.text.MeasureFormat.getInstance(locale, android.icu.text.MeasureFormat.FormatWidth.SHORT)
    val hours = minutes / MINUTES_PER_HOUR
    val rest = minutes % MINUTES_PER_HOUR
    val text = when {
        hours > 0 && rest > 0 -> format.formatMeasures(android.icu.util.Measure(hours, android.icu.util.MeasureUnit.HOUR), android.icu.util.Measure(rest, android.icu.util.MeasureUnit.MINUTE))
        hours > 0 -> format.format(android.icu.util.Measure(hours, android.icu.util.MeasureUnit.HOUR))
        else -> pluralCount(R.plurals.live_recordings_plan_minutes, minutes.toInt())
    }
    return text.replace(' ', '\u00A0')
}

/** «20:15–21:45» of a recording; «ab 20:15» while it has no end (until stopped). */
@Composable
fun recordingRange(start: Long, end: Long?): String =
    if (end != null) clockText(start) + "–" + clockText(end) else stringResource(R.string.live_recordings_from, clockText(start))

/** «Testsender 1 · Sa 21.11. · 1 Std. 42 Min.» (`hpRecMeta`). */
@Composable
fun recordingMeta(r: LiveRecordingBrief): String {
    val sep = stringResource(R.string.format_separator)
    return listOfNotNull(r.channelName, dayName(dayOf(r.start)), r.end?.let { lengthText(it - r.start) }).joinToString(sep)
}

/** «Wird am 27.12. gelöscht», «Behalten, bis du löschst», «Behalte die letzten 10 Folgen» (the retention of a row). */
@Composable
fun retentionText(retention: LiveRecordingRetention): String {
    val at = retention.deleteAt
    return when {
        retention.mode == LiveRecordingRetention.Mode.DAYS && at != null -> stringResource(R.string.live_recordings_retention_deleteAt, dayName(dayOf(at)))
        retention.mode == LiveRecordingRetention.Mode.KEPT -> stringResource(R.string.live_recordings_retention_kept)
        // Stage 6: «Behalte die letzten 10 Folgen» of a recording of a rule (Z-12).
        retention.mode == LiveRecordingRetention.Mode.KEEP_LAST && retention.keepLast != null -> pluralCount(R.plurals.live_recordings_retention_keepLast, retention.keepLast!!)
        else -> stringResource(R.string.live_recordings_retention_unlimited)
    }
}

/** «bis du löschst», «7 Tage» … (a choice of «Aufbewahren»). */
@Composable
fun retentionChoiceText(choice: LiveRetentionSuggestion): String =
    if (choice == LiveRetentionSuggestion._0 || choice == LiveRetentionSuggestion.UNKNOWN_DEFAULT_OPEN_API) {
        stringResource(R.string.live_recordings_retention_untilDeleted)
    } else {
        pluralCount(R.plurals.live_recordings_retention_days, choice.value)
    }

/** «Nimmt auf», «Fertig», «Nicht aufgenommen: …» of a row. */
@Composable
fun recordingStateText(r: LiveRecordingBrief): String =
    if (r.state == LiveRecordingState.FAILED) stringResource(liveRecordingFailRes(r.failReason)) else stringResource(liveRecordingStateRes(r.state))

/** A size the server names, or `null`. */
@Composable
fun sizeOf(bytes: Long?): String? = bytes?.takeIf { it > 0 }?.let { fileSize(it) }

/**
 * The picture of a recording: the programme's picture through the server, else the channel's name
 * on a calm plate (a recording keeps no logo of its own).
 */
@Composable
fun RecordingPicture(server: HttpUrl?, image: LiveImageRef?, channelName: String, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val set = programmeImage(server, image)
    Box(modifier.clip(RoundedCornerShape(8.dp)).background(c.s2).clearAndSetSemantics {}, contentAlignment = Alignment.Center) {
        if (!set.isEmpty) {
            MediaImage(set, channelName, Modifier.fillMaxSize())
        } else {
            Text(initials(channelName), style = SlouchcatType.badge, color = c.tx2, maxLines = 1)
        }
    }
}

/** Test tags of the recording rows and the storage. */
object LiveRecordingKeys {
    fun row(id: String) = "live-recording-$id"
    fun play(id: String) = "live-recording-play-$id"
    fun delete(id: String) = "live-recording-delete-$id"
    fun choose(id: String) = "live-recording-choose-$id"
    fun dot(id: String) = "live-recording-dot-$id"
    const val USAGE = "live-recordings-usage"
    const val USAGE_NOTE = "live-recordings-usage-note"
}

/**
 * A recording in a list (`hp-rr`, `14` 3.8 Handy: a list instead of the grid): picture, title,
 * episode, «Testsender 1 · Sa 21.11. · 1 Std. 42 Min.», the badges «Unvollständig» and «Neu», the
 * retention; a tap opens LS-09, the end has «Abspielen» ([onPlay]) and «Löschen» ([onDelete]).
 * While [choosing] the whole row is a box to choose it ([chosen], [onToggle]). [watchedShare]:
 * the bar of the progress on the picture (never for another profile's recording, DR-21).
 */
@Composable
fun RecordingRow(
    r: LiveRecordingBrief,
    server: HttpUrl?,
    onOpen: () -> Unit,
    modifier: Modifier = Modifier,
    onPlay: (() -> Unit)? = null,
    onDelete: (() -> Unit)? = null,
    choosing: Boolean = false,
    chosen: Boolean = false,
    onToggle: () -> Unit = {},
    showProgress: Boolean = true,
    note: String? = null,
) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    val title = r.subtitle?.let { stringResource(R.string.live_recordings_titleWithSubtitle, r.title, it) } ?: r.title
    val meta = recordingMeta(r)
    val chooseLabel = title + " " + stringResource(R.string.live_recordings_choose)
    // What a screen reader says of the row: the badges and the retention (or the note) too (review M7).
    val spoken = (listOf(title, meta) + rowBadges(r, showProgress).map { it.first } + listOf(note ?: retentionText(r.retention))).joinToString(sep)
    val main = if (choosing) {
        Modifier
            .toggleable(value = chosen, role = Role.Checkbox, onValueChange = { onToggle() })
            .semantics { contentDescription = chooseLabel }
            .testTag(LiveRecordingKeys.choose(r.id))
    } else {
        Modifier.clickable(role = Role.Button, onClick = onOpen).semantics(mergeDescendants = true) { contentDescription = spoken }
    }
    Row(modifier.fillMaxWidth().heightIn(min = 72.dp).testTag(LiveRecordingKeys.row(r.id)), verticalAlignment = Alignment.CenterVertically) {
        Row(Modifier.weight(1f).then(main).padding(start = gutter(), top = 8.dp, bottom = 8.dp, end = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
            if (choosing) {
                Checkbox(checked = chosen, onCheckedChange = null, colors = CheckboxDefaults.colors(checkedColor = c.accent, uncheckedColor = c.ctl, checkmarkColor = c.onAccent))
            }
            Box(Modifier.width(PICTURE_WIDTH).aspectRatio(16f / 9f)) {
                RecordingPicture(server, r.image, r.channelName, Modifier.fillMaxSize())
                val progress = r.progress
                val end = r.end
                if (showProgress && progress != null && end != null && end > r.start) {
                    val share = (progress.positionMs.toFloat() / (end - r.start + (r.preMinutes ?: 0) * MINUTE_MS)).coerceIn(0f, 1f)
                    Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(4.dp).background(c.bg)) {
                        Box(Modifier.fillMaxWidth(if (progress.watched) 1f else share).fillMaxHeight().background(c.accent))
                    }
                }
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(meta, style = SlouchcatType.caption, color = c.tx2, maxLines = 3, overflow = TextOverflow.Ellipsis)
                RowBadges(r, showProgress)
                Text(note ?: retentionText(r.retention), style = SlouchcatType.caption, color = c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
        if (!choosing) {
            if (onPlay != null) SlouchcatIconButton(SlouchcatIcon.Play, stringResource(R.string.live_recordings_profiles_playLabel, r.title), onClick = onPlay, modifier = Modifier.testTag(LiveRecordingKeys.play(r.id)))
            if (onDelete != null) SlouchcatIconButton(SlouchcatIcon.Trash, stringResource(R.string.live_recordings_profiles_deleteLabel, r.title), onClick = onDelete, modifier = Modifier.testTag(LiveRecordingKeys.delete(r.id)))
            Box(Modifier.width(8.dp))
        }
    }
}

/** The badges of a row (words and tone): «Nimmt auf», «Unvollständig», «Abgebrochen», «Dateien fehlen», «Neu». */
@Composable
private fun rowBadges(r: LiveRecordingBrief, withNew: Boolean): List<Pair<String, BadgeTone>> = buildList {
        if (r.state.running) add(stringResource(R.string.live_recordings_state_recording) to BadgeTone.Accent)
        if (r.state == LiveRecordingState.INCOMPLETE) add(stringResource(R.string.live_recordings_state_incomplete) to BadgeTone.Neutral)
        if (r.state == LiveRecordingState.CANCELLED) add(stringResource(R.string.live_recordings_state_cancelled) to BadgeTone.Neutral)
        if (r.filesMissing == true) add(stringResource(R.string.live_recordings_filesMissing) to BadgeTone.Neutral)
        if (withNew && r.unwatched && !r.state.running && r.state !in LIVE_RECORDING_PLANNED && r.state != LiveRecordingState.FAILED) add(stringResource(R.string.live_recordings_new) to BadgeTone.Accent)
    }

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RowBadges(r: LiveRecordingBrief, withNew: Boolean) {
    val badges = rowBadges(r, withNew)
    if (badges.isEmpty()) return
    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp), itemVerticalAlignment = Alignment.CenterVertically) {
        // The red dot before «Nimmt auf», also while choosing (re-check R5).
        if (r.state.running) RecordDot(Modifier.testTag(LiveRecordingKeys.dot(r.id)))
        for ((text, tone) in badges) Badge(text, tone = tone)
    }
}

/**
 * The storage of the account (`hp-meter`, `14` 3.8): «Speicher des Kontos: 142 von 200 GB belegt»,
 * the bar of the own part and the other profiles' (no names), the legend «Du · Übrige Profile ·
 * Frei»; at 90 % «fast voll», over the quota «voll» (E-28-46 (a)).
 */
@Composable
fun UsageMeter(usage: LiveRecordingUsage, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val quota = usage.quotaBytes.coerceAtLeast(1)
    val used = fileSize(usage.usedBytes)
    val total = fileSize(usage.quotaBytes)
    val own = fileSize(usage.ownBytes)
    val others = fileSize(usage.otherProfilesBytes)
    val free = fileSize(usage.freeBytes.coerceAtLeast(0))
    val you = stringResource(R.string.live_recordings_usage_you)
    val legend = listOf(
        stringResource(R.string.live_recordings_usage_own, you, own),
        stringResource(R.string.live_recordings_usage_others, others),
        stringResource(R.string.live_recordings_usage_free, free),
    )
    val sep = stringResource(R.string.format_separator)
    Column(modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 6.dp).testTag(LiveRecordingKeys.USAGE), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        val title = stringResource(R.string.live_recordings_usage_title, used, total)
        Column(Modifier.semantics(mergeDescendants = true) { contentDescription = title + sep + legend.joinToString(sep) }, verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(title, style = SlouchcatType.label, color = c.tx)
            Row(Modifier.fillMaxWidth().height(10.dp).clip(RoundedCornerShape(5.dp)).background(c.s3)) {
                val ownShare = (usage.ownBytes.toFloat() / quota).coerceIn(0f, 1f)
                val otherShare = (usage.otherProfilesBytes.toFloat() / quota).coerceIn(0f, 1f - ownShare)
                if (ownShare > 0f) Box(Modifier.weight(ownShare).fillMaxHeight().background(c.accent))
                if (otherShare > 0f) Box(Modifier.weight(otherShare).fillMaxHeight().background(c.tx2))
                val rest = 1f - ownShare - otherShare
                if (rest > 0f) Box(Modifier.weight(rest).fillMaxHeight())
            }
            Text(legend.joinToString(sep), style = SlouchcatType.caption, color = c.tx2)
        }
        when (usage.level) {
            LiveUsageLevel.Nearly -> Note(stringResource(R.string.live_recordings_usage_nearly), warning = true, title = stringResource(R.string.live_recordings_usage_nearlyTitle), modifier = Modifier.testTag(LiveRecordingKeys.USAGE_NOTE))
            LiveUsageLevel.Over -> Note(stringResource(R.string.live_recordings_usage_over), warning = true, title = stringResource(R.string.live_recordings_usage_overTitle, used, total), modifier = Modifier.testTag(LiveRecordingKeys.USAGE_NOTE))
            LiveUsageLevel.Normal -> Unit
        }
    }
}

/** The kind of a warning in words (`live.recordings.warningKind`); an unknown one is the plain «Hinweis». */
@Composable
fun warningKindText(kind: LiveWarningKind): String = com.slouchcat.core.browse.live.liveWarningKindRes(kind)?.let { stringResource(it) } ?: stringResource(R.string.live_recordings_warnings_title)

/**
 * The sentence of a warning of [r] (`14` 3.12, LD-07; web `WarningNotices`): «Dein Kontingent
 * reicht voraussichtlich nicht (noch 3,1 GB frei, gebraucht 6,4 GB) …», «TV24 ist nicht mehr im
 * Angebot …», «Neue Zeit nach Programmänderung: 20:20–21:50 …».
 */
@Composable
fun warningText(w: LiveWarning, r: LiveRecordingBrief?): String {
    val title = r?.title.orEmpty()
    val channel = r?.channelName.orEmpty()
    val range = r?.let { recordingRange(it.start, it.end) }.orEmpty()
    val free = w.freeBytes
    val needed = w.neededBytes
    return when (w.kind) {
        LiveWarningKind.QUOTA -> if (free != null && needed != null) stringResource(R.string.live_recordings_warning_quotaBytes, fileSize(free), fileSize(needed)) else stringResource(R.string.live_recordings_warning_quota)
        LiveWarningKind.STORAGE -> stringResource(R.string.live_recordings_warning_storage)
        LiveWarningKind.SERVER_BUSY -> stringResource(R.string.live_recordings_warning_server_busy)
        LiveWarningKind.CHANNEL_GONE -> stringResource(R.string.live_recordings_warning_channel_gone, channel)
        LiveWarningKind.PROGRAMME_GONE -> stringResource(R.string.live_recordings_warning_programme_gone, title, channel, r?.let { dayName(dayOf(it.start)) }.orEmpty())
        LiveWarningKind.SINGLE_STREAM -> stringResource(R.string.live_recordings_warning_single_stream)
        LiveWarningKind.OVERLAP -> stringResource(R.string.live_recordings_warning_overlap, title)
        LiveWarningKind.DUPLICATE -> stringResource(R.string.live_recordings_warning_duplicate, title)
        LiveWarningKind.TIME_CHANGED -> stringResource(R.string.live_recordings_warning_time_changed, range)
        LiveWarningKind.DST_GAP -> stringResource(R.string.live_recordings_warning_dst_gap, range)
        LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API -> stringResource(R.string.live_recordings_warnings_title)
    }
}

/** The warnings of a dialog or a card as notices (LD-07): the dangerous ones framed as a warning. */
@Composable
fun WarningNotes(warnings: List<LiveWarning>, r: LiveRecordingBrief?, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (w in warnings) {
            Note(warningText(w, r), warning = w.severity != LiveWarning.Severity.INFO, title = warningKindText(w.kind))
        }
    }
}

/**
 * The short messages of the recordings in a snackbar: planned, changed, started, stopped,
 * deleted, refused; `null` for [LiveRecordingMessage.ProfileRequired] (the app opens the profile
 * picker instead).
 */
fun Resources.liveRecordingText(message: LiveRecordingMessage, time: (Long) -> String): String? = when (message) {
    is LiveRecordingMessage.Planned -> getString(R.string.live_recordings_plan_saved, message.title)
    LiveRecordingMessage.Changed, LiveRecordingMessage.Extended, LiveRecordingMessage.Resolved -> getString(R.string.live_recordings_plan_changedSaved)
    is LiveRecordingMessage.Started -> message.until?.let { getString(R.string.live_rec_instant_started, time(it)) } ?: getString(R.string.live_rec_instant_startedOpen)
    LiveRecordingMessage.Stopped -> getString(R.string.live_recordings_stopped)
    LiveRecordingMessage.Deleted -> getString(R.string.live_recordings_delete_done)
    LiveRecordingMessage.Cancelled -> getString(R.string.live_recordings_delete_doneAppointment)
    is LiveRecordingMessage.DeletedMany -> if (message.running > 0) {
        getQuantityString(R.plurals.live_recordings_delete_doneSkipped, message.deleted, message.deleted.toString(), message.running.toString())
    } else {
        getQuantityString(R.plurals.live_recordings_delete_doneMany, message.deleted, message.deleted.toString())
    }
    is LiveRecordingMessage.Failed -> getString(
        liveRecordingFailureRes(message.failure) ?: when (message.failure) {
            com.slouchcat.core.browse.live.LiveRecordingFailure.Offline -> R.string.app_state_offline
            com.slouchcat.core.browse.live.LiveRecordingFailure.NotFound -> R.string.app_state_notFound
            else -> R.string.app_state_failed
        },
    )
    LiveRecordingMessage.ProfileRequired -> null
}

/** The time of a day in the zone of the device for [Resources.liveRecordingText]. */
fun deviceClock(context: android.content.Context): (Long) -> String {
    val format = android.text.format.DateFormat.getTimeFormat(context)
    return { format.format(java.util.Date(it)) }
}

/**
 * The line of a recording with its gaps hatched and its pre- and post-roll lighter (`14` 3.9, 3.10,
 * mockup `hp-tl`): [start] to [end] (Unix ms), the programme from [programmeFrom] to [programmeTo].
 */
@Composable
fun RecordingTimelineBar(
    start: Long,
    end: Long,
    programmeFrom: Long,
    programmeTo: Long,
    gaps: List<Pair<Long, Long>>,
    modifier: Modifier = Modifier,
) {
    val c = SlouchcatTheme.colors
    val span = (end - start).coerceAtLeast(1).toFloat()
    Box(
        modifier
            .fillMaxWidth()
            .height(12.dp)
            .clip(RoundedCornerShape(6.dp))
            .background(c.tx)
            .drawBehind {
                val w = size.width
                val pre = ((programmeFrom - start) / span).coerceIn(0f, 1f)
                val post = ((programmeTo - start) / span).coerceIn(0f, 1f)
                // The padding around the programme lighter (the ground), the programme itself in the accent (review N4).
                drawRect(c.accent, topLeft = androidx.compose.ui.geometry.Offset(pre * w, 0f), size = androidx.compose.ui.geometry.Size((post - pre) * w, size.height))
                for ((from, to) in gaps) {
                    val a = ((from - start) / span).coerceIn(0f, 1f) * w
                    val b = (((to - start) / span).coerceIn(0f, 1f) * w).coerceAtLeast(a + MIN_GAP.toPx())
                    drawRect(c.s1, topLeft = androidx.compose.ui.geometry.Offset(a, 0f), size = androidx.compose.ui.geometry.Size(b - a, size.height))
                    clipRect(left = a, right = b) { stripes(GAP_STRIPE) }
                }
            }
            .clearAndSetSemantics {},
    )
}

/** A swatch of the legend under the line: the padding, or a gap hatched (review N4). */
@Composable
fun LegendSwatch(gap: Boolean) {
    val c = SlouchcatTheme.colors
    Box(
        Modifier
            .size(width = 16.dp, height = 10.dp)
            .clip(RoundedCornerShape(3.dp))
            .background(if (gap) c.s1 else c.tx)
            .drawBehind { if (gap) stripes(GAP_STRIPE) }
            .clearAndSetSemantics {},
    )
}

/** «Sa 21.11.» of a time. */
@Composable
fun dateText(ms: Long): String = dayName(Instant.ofEpochMilli(ms).atZone(LocalLiveClock.current.zone()).toLocalDate())

/** A button of a recording row or a page that leads elsewhere («Geplant (5)», «Neue Aufnahme»). */
@Composable
fun ToolButton(text: String, icon: SlouchcatIcon, onClick: () -> Unit, modifier: Modifier = Modifier, kind: ButtonKind = ButtonKind.Secondary) {
    SlouchcatButton(text, onClick = onClick, kind = kind, small = true, leadingIcon = icon, modifier = modifier)
}

private const val MINUTES_PER_HOUR = 60L
private val MIN_GAP = 3.dp
private val PICTURE_WIDTH = 96.dp

/** The icons of the recordings (mockup `core.js` `record`, `stop`, `calendar`), as the TV app draws them. */
object RecordingIcons {
    val Record: androidx.compose.ui.graphics.vector.ImageVector by lazy { com.slouchcat.core.design.slouchcatIcon("record", """<circle cx="12" cy="12" r="6.5" fill="currentColor" stroke="none"/>""") }
    val Stop: androidx.compose.ui.graphics.vector.ImageVector by lazy { com.slouchcat.core.design.slouchcatIcon("stop", """<rect x="6.5" y="6.5" width="11" height="11" rx="1.5"/>""") }
    val Calendar: androidx.compose.ui.graphics.vector.ImageVector by lazy { com.slouchcat.core.design.slouchcatIcon("calendar", """<rect x="3.5" y="5" width="17" height="15" rx="2"/><path d="M3.5 10h17M8 3v4M16 3v4"/>""") }
}

/** Test tag of the record symbol (where a page shows «Aufnehmen»). */
const val RECORD_ICON = "live-record-icon"

/**
 * The buttons of a sheet (`SheetActions`): side by side while they fit; three of them, a large
 * font or a narrow screen put them under each other at full width, so no word breaks (review H1, N1).
 */
@Composable
fun SheetButtons(count: Int, content: @Composable (Modifier) -> Unit) {
    androidx.compose.foundation.layout.BoxWithConstraints(Modifier.fillMaxWidth().padding(start = gutter(), end = gutter(), top = 14.dp)) {
        val large = androidx.compose.ui.platform.LocalDensity.current.fontScale >= LARGE_FONT
        val stacked = count >= 3 || large || maxWidth < NARROW_SHEET
        if (stacked) {
            Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) { content(Modifier.fillMaxWidth()) }
        } else {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) { content(Modifier.weight(1f)) }
        }
    }
}

/** A row of a menu sheet (an action, not a choice: no «ausgewählt», review N6). */
@Composable
fun MenuRow(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, detail: String? = null) {
    val c = SlouchcatTheme.colors
    Column(
        modifier
            .fillMaxWidth()
            .heightIn(min = 56.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = gutter(), vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
    ) {
        Text(text, style = SlouchcatType.rowTitle, color = c.tx)
        if (detail != null) Text(detail, style = SlouchcatType.caption, color = c.tx2)
    }
}

/**
 * A choice of a dialog closed to one line with its value (`14` 5.1 «Vorlauf [Standard (2 Min.) ▾]»,
 * Marco's rule «zugeklappt»): a tap opens the choices below it, a choice closes it again (review N12).
 */
@Composable
fun ChoiceFold(label: String, value: String, tag: String, content: @Composable (close: () -> Unit) -> Unit) {
    val c = SlouchcatTheme.colors
    val openState = androidx.compose.runtime.saveable.rememberSaveable(tag) { androidx.compose.runtime.mutableStateOf(false) }
    val open = openState.value
    val state = androidx.compose.ui.res.stringResource(if (open) R.string.app_state_expanded else R.string.app_state_collapsed)
    Row(
        Modifier
            .fillMaxWidth()
            .heightIn(min = 56.dp)
            .clickable(role = Role.Button) { openState.value = !open }
            .semantics(mergeDescendants = true) { stateDescription = state }
            .padding(horizontal = gutter(), vertical = 8.dp)
            .testTag(tag),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(Modifier.weight(1f)) {
            Text(label, style = SlouchcatType.caption, color = c.tx2)
            Text(value, style = SlouchcatType.rowTitle, color = c.tx)
        }
        com.slouchcat.core.design.SlouchcatIconImage(if (open) SlouchcatIcon.Up else SlouchcatIcon.Down, contentDescription = null, size = 20.dp, tint = c.tx2)
    }
    if (open) content { openState.value = false }
}

/** «h:mm» of a running time («0:29», «1:05»), as the concept writes «Nimmt auf · 0:29» (review N9). */
fun hoursMinutes(ms: Long): String {
    val minutes = ms.coerceAtLeast(0) / MINUTE_MS
    return "%d:%02d".format(java.util.Locale.ROOT, minutes / MINUTES_PER_HOUR, minutes % MINUTES_PER_HOUR)
}

private const val LARGE_FONT = 1.3f
private val NARROW_SHEET = 340.dp

/** `ListRow` with an icon of the live area's own set (the record symbol in the sheet of a programme). */
@Composable
fun IconListRow(icon: androidx.compose.ui.graphics.vector.ImageVector, title: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Row(
        modifier
            .fillMaxWidth()
            .heightIn(min = 56.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = gutter(), vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Box(Modifier.size(40.dp).clip(RoundedCornerShape(12.dp)).background(c.s2), contentAlignment = Alignment.Center) {
            com.slouchcat.core.design.SlouchcatIconImage(icon, contentDescription = null, size = 22.dp, tint = if (icon === RecordingIcons.Record) SlouchcatTokens.Color.Live.Record.Base else c.tx2, modifier = if (icon === RecordingIcons.Record) Modifier.testTag(RECORD_ICON) else Modifier)
        }
        Text(title, style = SlouchcatType.rowTitle, color = c.tx, modifier = Modifier.weight(1f))
        com.slouchcat.core.design.SlouchcatIconImage(SlouchcatIcon.Right, contentDescription = null, size = 18.dp, tint = c.tx3)
    }
}
