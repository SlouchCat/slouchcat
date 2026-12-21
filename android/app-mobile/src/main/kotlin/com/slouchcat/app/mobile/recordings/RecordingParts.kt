package com.slouchcat.app.mobile.recordings

import android.text.format.DateFormat
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.common.StorageCard
import com.slouchcat.app.mobile.common.StorageShare
import com.slouchcat.app.mobile.common.fileSize
import com.slouchcat.app.mobile.livetv.LiveLogo
import com.slouchcat.app.mobile.media.CardTag
import com.slouchcat.app.mobile.media.MediaCard
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.ItemKind
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingLevel
import com.slouchcat.core.api.generated.models.LiveRecordingReason
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingStorage
import com.slouchcat.core.browse.recordings.recordingKindRes
import com.slouchcat.core.browse.recordings.recordingReasonRes
import com.slouchcat.core.browse.recordings.recordingStateRes
import com.slouchcat.core.browse.recordings.recordingWaitRes
import com.slouchcat.core.design.Badge
import com.slouchcat.core.design.BadgeTone
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatDimens
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.MediaItem
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/**
 * What the pieces of the recordings ask of their page (concept 32, 14.2, 14.4, 14.8): the changes
 * (after the question of the page) and the links to pages that may not be there yet. A link that
 * is `null` shows no control (no button that leads nowhere): the details and the series come with
 * their pages ([open], [openRule]), the playback with the player ([play]).
 */
interface RecordingEvents {
    /** Calls off a planned or waiting recording, ends a running one. */
    fun onStop(recording: LiveRecording)

    /** Deletes a series rule; its recordings stay. */
    fun onDeleteRule(rule: LiveRecordingRule)

    /** Deletes a finished recording for the whole account (the page «Aufnahmen»; the area has no such control). */
    fun onDelete(recording: LiveRecording) = Unit

    val open: ((LiveRecording) -> Unit)? get() = null
    val play: ((LiveRecording) -> Unit)? get() = null
    val openRule: ((LiveRecordingRule) -> Unit)? get() = null
}

/** Test tags of the pieces of the recordings. */
internal object RecordingKeys {
    const val STORAGE = "recordings-storage"

    fun running(id: String) = "recording-running-$id"

    fun planned(id: String) = "recording-planned-$id"

    fun menu(id: String) = "recording-menu-$id"

    fun stop(id: String) = "recording-stop-$id"

    fun rule(id: String) = "recording-rule-$id"

    fun deleteRule(id: String) = "recording-rule-delete-$id"

    fun ruleState(id: String) = "recording-rule-state-$id"

    fun card(id: String) = "recording-card-$id"
}

/** The title a recording shows: the match's, else the programme's, else the channel. */
internal fun recordingTitle(recording: LiveRecording): String = recording.metadata?.title ?: recording.programme?.title ?: recording.channelName

/** A time of the day on the device's clock. */
@Composable
internal fun clockTime(time: OffsetDateTime): String {
    val locale = LocalConfiguration.current.locales[0]
    val format = remember(locale) { DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).withLocale(locale) }
    return time.atZoneSameInstant(ZoneId.systemDefault()).format(format)
}

/** «Heute», «Morgen» or the date («18. Dez.») on the device's calendar. */
@Composable
internal fun dayText(time: OffsetDateTime): String {
    val locale = LocalConfiguration.current.locales[0]
    val format = remember(locale) { DateTimeFormatter.ofPattern(DateFormat.getBestDateTimePattern(locale, "dMMM"), locale) }
    val zone = ZoneId.systemDefault()
    val day = time.atZoneSameInstant(zone).toLocalDate()
    val today = LocalDate.now(zone)
    return when (day) {
        today -> stringResource(R.string.liveTv_recordings_today)
        today.plusDays(1) -> stringResource(R.string.liveTv_recordings_tomorrow)
        else -> time.atZoneSameInstant(zone).format(format)
    }
}

/** The length in whole minutes, at least one. */
private fun minutes(from: OffsetDateTime, to: OffsetDateTime): Long = Duration.between(from, to).toMinutes().coerceAtLeast(1)

/**
 * The sentence below a recording: why it ended early, failed or misses a part, and the hints
 * «Datei fehlt», «Sendung nicht mehr in den Programmdaten», «Läuft nicht auf diesem Server»
 * (14.4). `null` without any.
 */
@Composable
internal fun recordingNote(recording: LiveRecording): String? {
    val parts = buildList {
        val ended = recording.state in setOf(LiveRecordingState.LiveRecordingStateIncomplete, LiveRecordingState.LiveRecordingStateCancelled, LiveRecordingState.LiveRecordingStateFailed)
        if (ended) recordingReasonRes(recording.reason)?.let { add(stringResource(it)) }
        if (recording.fileMissing == true) add(stringResource(R.string.liveTv_recordings_hint_fileMissing))
        if (recording.programmeLost == true) add(stringResource(R.string.liveTv_recordings_hint_programmeLost))
        if (recording.notRunHere) add(stringResource(R.string.liveTv_recordings_hint_notRunHere))
    }
    // Sentences joined by the format of the language, not by a space (N-7 of the review of 7b).
    val sentences = stringResource(R.string.format_sentences)
    return parts.takeIf { it.isNotEmpty() }?.reduce { first, second -> String.format(sentences, first, second) }
}

/** The symbol beside the word of a state. */
private fun stateIcon(state: LiveRecordingState): SlouchcatIcon = when (state) {
    LiveRecordingState.LiveRecordingStateCompleted -> SlouchcatIcon.Check
    LiveRecordingState.LiveRecordingStateFailed -> SlouchcatIcon.Alert
    LiveRecordingState.LiveRecordingStateRecording -> SlouchcatIcon.Record
    LiveRecordingState.LiveRecordingStateCancelled -> SlouchcatIcon.Close
    else -> SlouchcatIcon.Clock
}

/**
 * The storage of the account (8.4, 14.4): «Speicher des Kontos», «belegt / zugewiesen», the bar,
 * «frei» and «Alle Profile»; from 90 % «Speicher fast voll», at the quota the sentence of the
 * quota; an unavailable folder says so instead of the bar.
 */
@Composable
internal fun RecordingStorage(storage: LiveRecordingStorage, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Column(modifier.fillMaxWidth().testTag(RecordingKeys.STORAGE), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (storage.state == LiveRecordingFolderState.LiveRecordingFolderStateUnavailable) {
            Note(stringResource(R.string.liveTv_recordings_storage_unavailable_body), warning = true, title = stringResource(R.string.liveTv_recordings_storage_unavailable_title))
            return@Column
        }
        val used = fileSize(storage.usedBytes)
        val quota = fileSize(storage.quotaBytes)
        val share = if (storage.quotaBytes > 0) (storage.usedBytes.toFloat() / storage.quotaBytes).coerceIn(0f, 1f) else 0f
        StorageCard(
            stringResource(R.string.liveTv_recordings_storage_valueText, used, quota),
            listOf(StorageShare(share.coerceAtLeast(if (storage.usedBytes > 0) 0.006f else 0f), if (storage.level == LiveRecordingLevel.LiveRecordingLevelReached) c.warn else c.accent)),
            top = {
                Text(stringResource(R.string.liveTv_recordings_storage_title), style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.weight(1f))
                Text(stringResource(R.string.liveTv_recordings_storage_amount, used, quota), style = SlouchcatType.strong, color = c.tx)
            },
            bottom = {
                Text(stringResource(R.string.liveTv_recordings_storage_free, fileSize(storage.availableBytes)), style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.weight(1f))
                Text(stringResource(R.string.liveTv_recordings_storage_allProfiles), style = SlouchcatType.caption, color = c.tx2)
            },
        )
        when (storage.level) {
            LiveRecordingLevel.LiveRecordingLevelNear -> Note(stringResource(R.string.liveTv_recordings_storage_near))
            LiveRecordingLevel.LiveRecordingLevelReached -> Note(stringResource(R.string.liveTv_recordings_storage_reached), warning = true)
            else -> Unit
        }
    }
}

/**
 * A running recording (14.2, mockup «Läuft gerade»): «Aufnahme läuft» and the channel, the title,
 * the episode, «n von m Min. · bis hh:mm» and the size, the share recorded, why the start is late,
 * «Von Beginn ansehen» (with the player) and «Beenden» (with `canEdit`), «Erstellt von».
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun RunningCard(recording: LiveRecording, events: RecordingEvents, onStop: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(SlouchcatDimens.radius)
    val title = recordingTitle(recording)
    val from = recording.startedAt ?: recording.start
    val now = OffsetDateTime.now()
    val total = minutes(recording.start, recording.end)
    val done = minutes(from, now.coerceAtMost(recording.end)).coerceAtMost(total)
    val open = events.open
    Column(
        modifier
            .fillMaxWidth()
            .clip(shape)
            .background(c.s1)
            .border(BorderStroke(1.dp, c.line), shape)
            .then(if (open != null) Modifier.clickable(role = Role.Button) { open(recording) } else Modifier)
            .testTag(RecordingKeys.running(recording.id))
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            recordingStateRes(recording.state)?.let { Badge(stringResource(it), tone = BadgeTone.Accent, icon = SlouchcatIcon.Record) }
            Text(recording.channelName, style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f).padding(start = 8.dp), textAlign = androidx.compose.ui.text.style.TextAlign.End)
        }
        Text(title, style = SlouchcatType.sheetTitle, color = c.tx)
        recording.programme?.subtitle?.let { Text(it, style = SlouchcatType.caption, color = c.tx2) }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(stringResource(R.string.liveTv_recordings_minutesOf, done.toString(), total.toString(), clockTime(recording.end)), style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.weight(1f))
            Text(fileSize(recording.sizeBytes), style = SlouchcatType.caption, color = c.tx2)
        }
        Box(Modifier.fillMaxWidth().height(4.dp).clip(RoundedCornerShape(2.dp)).background(c.s3)) {
            Box(Modifier.fillMaxWidth((done.toFloat() / total).coerceIn(0.02f, 1f)).height(4.dp).background(c.accent))
        }
        if (recording.reason == LiveRecordingReason.LiveRecordingReasonLateStart || (recording.startedAt?.isAfter(recording.start) == true && recording.missingSeconds > 0)) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                SlouchcatIconImage(SlouchcatIcon.Clock, contentDescription = null, size = 16.dp, tint = c.warn)
                val late = recording.startedAt?.let { Duration.between(recording.start, it).toMinutes().toInt() } ?: 0
                Text(if (late > 0) pluralCount(R.plurals.liveTv_recordings_lateBy, late) else stringResource(R.string.liveTv_recordings_reason_late_start), style = SlouchcatType.caption, color = c.warn)
            }
        }
        val play = events.play
        val stopLabel = stringResource(R.string.liveTv_recordings_stop_confirmFor, title)
        if (play != null || recording.canEdit) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 4.dp)) {
                if (play != null) SlouchcatButton(stringResource(R.string.liveTv_recordings_play_fromStart), onClick = { play(recording) }, kind = ButtonKind.Accent, leadingIcon = SlouchcatIcon.Play)
                if (recording.canEdit) {
                    SlouchcatButton(
                        stringResource(R.string.liveTv_recordings_stop_confirm),
                        onClick = onStop,
                        kind = ButtonKind.Secondary,
                        modifier = Modifier.testTag(RecordingKeys.stop(recording.id)).semantics { contentDescription = stopLabel },
                    )
                }
            }
        }
        recording.createdByProfile?.let { Text(stringResource(R.string.liveTv_recordings_createdBy, it), style = SlouchcatType.caption, color = c.tx3) }
    }
}

/**
 * A planned or waiting recording (14.2, 14.4): the day and the time (a waiting one «Seit»), the
 * channel's logo, the title, «Sender · Zeit · Art · Erstellt von», a waiting one with «Wartend» and
 * its reason in a sentence; «…» opens the sheet «Geplante Aufnahme».
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun PlannedRow(recording: LiveRecording, images: ServerImages?, onMenu: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(SlouchcatDimens.radius)
    val waiting = recording.state == LiveRecordingState.LiveRecordingStateWaiting
    val title = recordingTitle(recording)
    val separator = stringResource(R.string.format_separator)
    val started = waiting && recording.windowStart.isBefore(OffsetDateTime.now())
    val time = clockTime(if (started) recording.windowStart else recording.start)
    val meta = listOfNotNull(
        recording.channelName,
        stringResource(R.string.liveTv_times, clockTime(recording.start), clockTime(recording.end)),
        recordingKindRes(recording.kind)?.let { stringResource(it) },
        recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_createdBy, it) },
    ).joinToString(separator)
    Row(
        modifier
            .fillMaxWidth()
            .clip(shape)
            .background(c.s1)
            .border(BorderStroke(1.dp, if (waiting) c.warn else c.line), shape)
            .testTag(RecordingKeys.planned(recording.id))
            .padding(start = 12.dp, end = 4.dp, top = 10.dp, bottom = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(Modifier.widthIn(min = 48.dp)) {
            Text(if (started) stringResource(R.string.liveTv_recordings_since) else dayText(recording.start), style = SlouchcatType.caption, color = c.tx2)
            Text(time, style = SlouchcatType.strong, color = c.tx)
        }
        LiveLogo(images?.liveLogo(recording.channelId), 32.dp, maxWidth = 48.dp)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
            Text(meta, style = SlouchcatType.caption, color = c.tx2)
            if (waiting) {
                Badge(stringResource(R.string.liveTv_recordings_state_waiting), icon = SlouchcatIcon.Clock)
                recordingWaitRes(recording.waitReason)?.let { Text(stringResource(it), style = SlouchcatType.caption, color = c.warn) }
            }
        }
        SlouchcatIconButton(SlouchcatIcon.Dots, stringResource(R.string.liveTv_recordings_planned_menu, title), onMenu, modifier = Modifier.testTag(RecordingKeys.menu(recording.id)))
    }
}

/** The word of the state of a rule (7.6, 14.4), with what it means. */
private data class RuleState(val word: Int, val ok: Boolean)

private fun ruleState(rule: LiveRecordingRule): RuleState = when {
    rule.notRunHere -> RuleState(R.string.liveTv_recordings_rule_state_notRunHere, false)
    rule.channelMissing -> RuleState(R.string.liveTv_recordings_rule_state_channelMissing, false)
    rule.limitReached -> RuleState(R.string.liveTv_recordings_rule_state_limitReached, false)
    rule.resting -> RuleState(R.string.liveTv_recordings_rule_state_resting, false)
    else -> RuleState(R.string.liveTv_recordings_rule_state_active, true)
}

/**
 * A series rule (14.4): the channel's logo, the title, the channel, the next episode and how many
 * are there, «Erstellt von» and the state with a word; with `canEdit` and [onDelete] «Serienregel
 * löschen» (after the question of the page).
 */
@Composable
internal fun RuleRow(rule: LiveRecordingRule, images: ServerImages?, events: RecordingEvents, onDelete: (() -> Unit)?, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(SlouchcatDimens.radius)
    val state = ruleState(rule)
    val separator = stringResource(R.string.format_separator)
    val next = rule.next?.let { stringResource(R.string.liveTv_recordings_rule_next, stringResource(R.string.format_dayTime, dayText(it.start), clockTime(it.start))) } ?: stringResource(R.string.liveTv_recordings_rule_noNext)
    val line = listOf(next, pluralCount(R.plurals.liveTv_recordings_rule_recorded, rule.recordings)).joinToString(separator)
    val open = events.openRule?.takeIf { rule.seriesKey != null }
    Row(
        modifier
            .fillMaxWidth()
            .clip(shape)
            .background(c.s1)
            .border(BorderStroke(1.dp, c.line), shape)
            .testTag(RecordingKeys.rule(rule.id))
            .padding(start = 12.dp, end = 4.dp, top = 10.dp, bottom = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(
            Modifier
                .weight(1f)
                .heightIn(min = 48.dp)
                .then(if (open != null) Modifier.clickable(role = Role.Button) { open(rule) } else Modifier)
                .semantics(mergeDescendants = true) {},
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            LiveLogo(images?.liveLogo(rule.channelId), 32.dp, maxWidth = 48.dp)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(rule.title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
                // The state below the title: it stays in place with or without «Löschen» (H4 of the design review of 7b).
                Badge(
                    stringResource(state.word),
                    tone = if (state.ok) BadgeTone.Ok else BadgeTone.Neutral,
                    icon = if (state.ok) SlouchcatIcon.Check else SlouchcatIcon.Alert,
                    modifier = Modifier.testTag(RecordingKeys.ruleState(rule.id)),
                )
                // What the rule records, like the web: «Jede Folge einmal · nur <Sender>».
                Text(stringResource(R.string.liveTv_recordings_choice_ruleHelp, rule.channelName), style = SlouchcatType.caption, color = c.tx2)
                Text(line, style = SlouchcatType.caption, color = c.tx2)
                rule.createdByProfile?.let { Text(stringResource(R.string.liveTv_recordings_createdBy, it), style = SlouchcatType.caption, color = c.tx3) }
            }
        }
        if (onDelete != null && rule.canEdit && !rule.notRunHere) {
            SlouchcatIconButton(SlouchcatIcon.Trash, stringResource(R.string.liveTv_recordings_ruleDelete_buttonFor, rule.title), onDelete, modifier = Modifier.testTag(RecordingKeys.deleteRule(rule.id)))
        }
    }
}

/**
 * A finished recording as a card (14.4): its poster, else the fallback card (E-M8); the title,
 * «Sender · Datum» or «Sender · n Folgen» for a series, the state with its word on the cover, the
 * reason in a sentence below, the profile's progress on the cover. [width] `null` fills a grid cell.
 */
@Composable
internal fun RecordingCard(recording: LiveRecording, images: ServerImages?, onClick: (() -> Unit)?, modifier: Modifier = Modifier, width: androidx.compose.ui.unit.Dp? = null) {
    val title = recordingTitle(recording)
    val separator = stringResource(R.string.format_separator)
    val series = recording.kind == LiveRecordingKind.LiveRecordingKindSeries && recording.episodes != null
    val caption = listOf(recording.channelName, if (series) pluralCount(R.plurals.liveTv_recordings_episodes, recording.episodes ?: 0) else dayText(recording.start)).joinToString(separator)
    val poster = images?.recordingPosters(recording.id, recording.metadata?.images) ?: com.slouchcat.core.media.ImageSet.NONE
    val item = MediaItem(
        id = recording.id,
        kind = if (series) ItemKind.SERIES else ItemKind.MOVIE,
        title = title,
        poster = poster,
        progress = recording.progress?.takeIf { it.positionMs > 0 && it.durationMs > 0 }?.let { (it.positionMs.toFloat() / it.durationMs).coerceIn(0f, 1f) },
    )
    val tag = recordingStateRes(recording.state)?.let { CardTag(stringResource(it), stateIcon(recording.state)) }
    val overline = recording.programme?.subtitle ?: recording.channelName
    val line = dayText(recording.start) + separator + pluralCount(R.plurals.liveTv_recordings_dialog_minutes, minutes(recording.start, recording.end).toInt())
    MediaCard(
        item,
        onClick,
        modifier.testTag(RecordingKeys.card(recording.id)),
        caption = caption,
        tag = tag,
        width = width,
        note = recordingNote(recording),
        image = if (poster.isEmpty) ({ RecordingFallback(images?.liveLogo(recording.channelId), overline, title, line, Modifier.fillMaxSize(), topInset = if (tag != null) fallbackTagInset() else 0.dp) }) else null,
    )
}
