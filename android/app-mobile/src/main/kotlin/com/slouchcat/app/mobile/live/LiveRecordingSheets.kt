package com.slouchcat.app.mobile.live

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.audio.Choice
import com.slouchcat.app.mobile.downloads.fileSize
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.browse.live.LIVE_POST_MINUTES
import com.slouchcat.core.browse.live.LIVE_PRE_MINUTES
import com.slouchcat.core.browse.live.LIVE_RETENTION_CHOICES
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveInstantRecorder
import com.slouchcat.core.browse.live.LiveInstantUi
import com.slouchcat.core.browse.live.LiveInstantUntil
import com.slouchcat.core.browse.live.LiveManualTimes
import com.slouchcat.core.browse.live.LivePlanTarget
import com.slouchcat.core.browse.live.LivePlanUi
import com.slouchcat.core.browse.live.LiveRecordButton
import com.slouchcat.core.browse.live.LiveRecordingPlanner
import com.slouchcat.core.browse.live.liveRecordingFailureRes
import com.slouchcat.core.browse.live.usedBytes
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SectionTitle
import com.slouchcat.core.design.SheetText
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTextField
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.format.DateTimeFormatter

/*
 * The dialogs of the recordings in the phone app (concept 28 `14` 5.1, 5.3, 5.4, 5.6, 5.11;
 * mockup `handy` LD-01, LD-03, LD-04, LD-06, LD-11), each a `SlouchcatSheet` with `SheetActions`
 * (`14` 5: Handy-App), the harmless button first. What they offer and what they send is the
 * core's ([LiveRecordingPlanner], [LiveInstantRecorder], `LiveRecordingWrites`); the server decides.
 */

/** Test tags of the dialogs. */
object LiveRecordingSheetKeys {
    const val SUBMIT = "live-rec-submit"
    const val CANCEL = "live-rec-cancel"
    const val STOP_ONLY = "live-rec-stop-only"
    const val CANCEL_RECORDING = "live-rec-cancel-recording"
    const val CHANNEL = "live-rec-channel"
    const val BEGIN = "live-rec-begin"
    const val END = "live-rec-end"
    const val NAME = "live-rec-name"
    const val TO_RECORDINGS = "live-rec-to-recordings"
    const val RECORD_BUTTON = "live-rec-button"
    const val FOLD_PRE = "live-rec-fold-pre"
    const val FOLD_POST = "live-rec-fold-post"
    const val FOLD_RETENTION = "live-rec-fold-retention"
    const val FOLD_DAY = "live-rec-fold-day"
    fun pre(minutes: Int?) = "live-rec-pre-${minutes ?: "standard"}"
    fun post(minutes: Int?) = "live-rec-post-${minutes ?: "standard"}"
    fun retention(choice: LiveRetentionSuggestion) = "live-rec-retention-${choice.value}"
    fun day(day: LocalDate) = "live-rec-day-$day"
    fun until(until: LiveInstantUntil) = "live-rec-until-${until.name}"
    fun channel(id: Long) = "live-rec-channel-$id"
}

/**
 * LD-06 «Löschen und Abbrechen» (`14` 5.6): one recording «‹Arena› (4,1 GB) löschen?», several «3
 * Aufnahmen (13,1 GB) löschen?», a running one «… wird noch aufgenommen. Stoppen und löschen?» with
 * «Nur stoppen», an appointment «Aufnahme ‹…› am … nicht machen?»; [owner] another profile's
 * («Mia sieht die Aufnahme danach nicht mehr.»). The harmless button comes first.
 */
@Composable
fun DeleteSheet(
    question: LiveDeleteQuestion,
    onDelete: () -> Unit,
    onClose: () -> Unit,
    owner: String? = null,
    appointmentWhen: String? = null,
    onStopOnly: (() -> Unit)? = null,
    onStopAndDelete: (() -> Unit)? = null,
) {
    val size = question.bytes.takeIf { it > 0 }?.let { fileSize(it) }
    val title = question.title.orEmpty()
    val heading = stringResource(
        when {
            question.appointment -> R.string.live_recordings_delete_titleAppointment
            question.ids.size > 1 -> R.string.live_recordings_delete_titleMany
            else -> R.string.live_recordings_delete_title
        },
    )
    SlouchcatSheet(heading, onDismiss = onClose) {
        SheetTitle(heading)
        when {
            question.running -> SheetText(stringResource(R.string.live_recordings_delete_running, title))
            question.appointment -> SheetText(stringResource(R.string.live_recordings_delete_appointment, title, appointmentWhen.orEmpty()))
            question.ids.size > 1 -> SheetText(pluralCount(R.plurals.live_recordings_delete_many, question.ids.size, size ?: fileSize(0)))
            size != null -> SheetText(stringResource(R.string.live_recordings_delete_oneSized, title, size))
            else -> SheetText(stringResource(R.string.live_recordings_delete_one, title))
        }
        if (!question.appointment) SheetText(stringResource(R.string.live_recordings_delete_final))
        if (owner != null) SheetText(stringResource(R.string.live_recordings_delete_owner, owner))
        // A running one has three answers: under each other at full width (review H1).
        SheetButtons(if (question.running && onStopOnly != null && onStopAndDelete != null) 3 else 2) { m ->
            val keep = if (question.appointment) R.string.live_recordings_delete_keep else R.string.common_cancel
            SlouchcatButton(stringResource(keep), onClick = onClose, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRecordingSheetKeys.CANCEL))
            if (question.running && onStopOnly != null && onStopAndDelete != null) {
                SlouchcatButton(stringResource(R.string.live_recordings_delete_stopOnly), onClick = onStopOnly, kind = ButtonKind.Secondary, modifier = m.testTag(LiveRecordingSheetKeys.STOP_ONLY))
                SlouchcatButton(stringResource(R.string.live_recordings_delete_stopAndDelete), onClick = onStopAndDelete, kind = ButtonKind.Danger, modifier = m.testTag(LiveRecordingSheetKeys.SUBMIT))
            } else {
                val confirm = if (question.appointment) R.string.live_recordings_delete_notRecord else R.string.live_recordings_delete_confirm
                SlouchcatButton(stringResource(confirm), onClick = onDelete, kind = ButtonKind.Danger, modifier = m.testTag(LiveRecordingSheetKeys.SUBMIT))
            }
        }
    }
}

/**
 * «Aufnahme beenden» of a running recording (`14` 5.6, as the web and the TV app): «‹Arena› läuft
 * noch. Beenden, behalten oder auch löschen?»; «Weiter aufnehmen» first and focused, «Nur stoppen,
 * behalten» the main answer, «Stoppen und löschen» the third, under each other at full width.
 * [owner]: another profile's («Mia sieht die Aufnahme danach nicht mehr.» only when deleting).
 */
@Composable
fun StopSheet(title: String, onStopOnly: () -> Unit, onStopAndDelete: () -> Unit, onClose: () -> Unit, owner: String? = null) {
    val heading = stringResource(R.string.live_recordings_detail_stop)
    val harmless = androidx.compose.runtime.remember { androidx.compose.ui.focus.FocusRequester() }
    SlouchcatSheet(heading, onDismiss = onClose) {
        SheetTitle(heading)
        SheetText(stringResource(R.string.live_recordings_stop_question, title))
        if (owner != null) SheetText(stringResource(R.string.live_recordings_delete_owner, owner))
        // The harmless answer has the focus when the sheet opens (`14` 5 «Fokus startet auf dem harmlosen Knopf»).
        androidx.compose.runtime.LaunchedEffect(Unit) {
            // After the sheet slid in: a node still moving in is not yet a target of the focus.
            kotlinx.coroutines.delay(SHEET_SETTLE_MS)
            runCatching { harmless.requestFocus() }
        }
        SheetButtons(3) { m ->
            SlouchcatButton(stringResource(R.string.live_recordings_stop_continue), onClick = onClose, kind = ButtonKind.Ghost, modifier = m.focusRequester(harmless).testTag(LiveRecordingSheetKeys.CANCEL))
            SlouchcatButton(stringResource(R.string.live_recordings_stop_keep), onClick = onStopOnly, modifier = m.testTag(LiveRecordingSheetKeys.STOP_ONLY))
            SlouchcatButton(stringResource(R.string.live_recordings_delete_stopAndDelete), onClick = onStopAndDelete, kind = ButtonKind.Danger, modifier = m.testTag(LiveRecordingSheetKeys.SUBMIT))
        }
    }
}

/** The choices of «Aufbewahren» as a group of rows (LD-01, LD-03, LD-04, LD-11). */
@Composable
private fun RetentionChoices(chosen: LiveRetentionSuggestion, onChoose: (LiveRetentionSuggestion) -> Unit, withTitle: Boolean = true) {
    val group = stringResource(R.string.live_recordings_retention_label)
    if (withTitle) SectionTitle(group)
    Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = group }) {
        for (choice in LIVE_RETENTION_CHOICES) {
            Box(Modifier.testTag(LiveRecordingSheetKeys.retention(choice))) {
                Choice(retentionChoiceText(choice), selected = choice == chosen) { onChoose(choice) }
            }
        }
    }
}

/**
 * LD-11 «Aufbewahrung ändern» (`14` 5.11): «bis du löschst», 7, 14, 30 or 90 days from the end of
 * the recording; «Abgelaufene Aufnahmen löscht Slouchcat automatisch …».
 */
@Composable
fun RetentionSheet(current: LiveRetentionSuggestion, onSave: (LiveRetentionSuggestion) -> Unit, onClose: () -> Unit) {
    var chosen by rememberSaveable { mutableStateOf(current) }
    val title = stringResource(R.string.live_recordings_retention_title)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        RetentionChoices(chosen, { chosen = it })
        SheetText(stringResource(R.string.live_recordings_retention_fromEnd))
        SheetText(stringResource(R.string.live_recordings_retention_auto))
        SheetButtons(2) { m ->
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = onClose, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRecordingSheetKeys.CANCEL))
            SlouchcatButton(stringResource(R.string.common_save), onClick = { onSave(chosen) }, modifier = m.testTag(LiveRecordingSheetKeys.SUBMIT))
        }
    }
}

/** A row of chips with minutes («Standard (2 Min.)», «0 Min.» … ); [standard] adds «Standard» (`null`). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun MinuteChips(label: String, choices: List<Int>, chosen: Int?, standard: Int?, tag: (Int?) -> String, onChoose: (Int?) -> Unit, withTitle: Boolean = true) {
    if (withTitle) SectionTitle(label)
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = gutter()).selectableGroup().semantics { contentDescription = label },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        val options: List<Int?> = (if (standard != null) listOf<Int?>(null) else emptyList()) + choices
        for (option in options) {
            val text = if (option == null) stringResource(R.string.live_recordings_plan_standard, standard!!.toString()) else pluralCount(R.plurals.live_recordings_plan_minutes, option)
            SlouchcatChip(text, selected = option == chosen, onClick = { onChoose(option) }, modifier = Modifier.heightIn(min = 48.dp).testTag(tag(option)).semantics { selected = option == chosen })
        }
    }
}

/**
 * LD-01 «Aufnahme planen» and LD-03 «Manuelle Aufnahme» (`14` 5.1, 5.3), also to change an
 * appointment («Aufnahme ändern», with «Aufnahme abbrechen» as [onCancelRecording]): the programme
 * (or channel, day, beginning, end and name), Vorlauf and Nachlauf («Standard (2 Min.)» names the
 * administration's value), «Aufbewahren», «Aufnahme von 20:13 bis 21:55 · etwa 6,4 GB», the
 * warnings of the server (LD-07) and why it refused. [channels] and [onChannelSearch]: the
 * channels LD-03 offers.
 */
@Composable
fun PlanSheet(
    ui: LivePlanUi,
    planner: LiveRecordingPlanner,
    channels: List<LiveChannel> = emptyList(),
    onChannelSearch: (String) -> Unit = {},
    onCancelRecording: (() -> Unit)? = null,
    /** Stage 6: what the dialog shows of the rules (LD-03 «Wiederholen», LD-01 «Stattdessen die Serie aufnehmen»). */
    extra: (@Composable () -> Unit)? = null,
) {
    val target = ui.target
    val change = target as? LivePlanTarget.Change
    val manual = target is LivePlanTarget.Manual || change?.recording?.kind == LiveRecordingKind.MANUAL
    val title = stringResource(
        when {
            manual && change != null -> R.string.live_recordings_manual_changeTitle
            manual -> R.string.live_recordings_manual_title
            change != null -> R.string.live_recordings_plan_changeTitle
            else -> R.string.live_recordings_plan_title
        },
    )
    var picking by rememberSaveable { mutableStateOf(false) }
    SlouchcatSheet(title, onDismiss = planner::close) {
        SheetTitle(title)
        when {
            target is LivePlanTarget.Programme -> {
                SheetText(target.programme.title)
                SheetText(listOf(target.channelName, programmeWhen(target.programme)).joinToString(stringResource(R.string.format_separator)))
            }
            change != null && !manual -> {
                SheetText(change.recording.title)
                SheetText(listOf(change.recording.channelName, dateText(change.recording.start) + ", " + recordingRange(change.recording.start, change.recording.end)).joinToString(stringResource(R.string.format_separator)))
            }
            else -> Unit
        }
        extra?.invoke()
        if (ui.startsNow) {
            val begins = (target as LivePlanTarget.Programme).programme.start
            Note(stringResource(R.string.live_recordings_plan_running, clockText(begins)), title = stringResource(R.string.live_recordings_plan_runningTitle), modifier = Modifier.padding(horizontal = gutter()))
        }
        if (manual) {
            ManualFields(ui, planner, channels, onPick = { picking = true })
        }
        if (ui.editable) {
            // «Standard» only when a programme is planned (`11` 1); manual and changed rows carry their minutes.
            val standard = if (target is LivePlanTarget.Programme) ui.preview?.defaults else null
            // Closed to one line each (`14` 5.1 «Vorlauf [Standard (2 Min.) ▾]», review N12).
            val pre = stringResource(R.string.live_recordings_plan_pre)
            ChoiceFold(pre, minutesText(ui.pre, standard?.preMinutes), LiveRecordingSheetKeys.FOLD_PRE) { close ->
                MinuteChips(pre, LIVE_PRE_MINUTES, ui.pre, standard?.preMinutes, LiveRecordingSheetKeys::pre, { planner.setPre(it); close() }, withTitle = false)
            }
            val post = stringResource(R.string.live_recordings_plan_post)
            ChoiceFold(post, minutesText(ui.post, standard?.postMinutes), LiveRecordingSheetKeys.FOLD_POST) { close ->
                MinuteChips(post, LIVE_POST_MINUTES, ui.post, standard?.postMinutes, LiveRecordingSheetKeys::post, { planner.setPost(it); close() }, withTitle = false)
            }
        } else {
            Note(stringResource(R.string.live_recordings_plan_begun), modifier = Modifier.padding(horizontal = gutter()))
        }
        if (change == null || change.recording.actions.retention) {
            ChoiceFold(stringResource(R.string.live_recordings_retention_label), retentionChoiceText(ui.shownRetention), LiveRecordingSheetKeys.FOLD_RETENTION) { close ->
                RetentionChoices(ui.shownRetention, { planner.setRetention(it); close() }, withTitle = false)
            }
        }
        ui.preview?.let { p ->
            val range = stringResource(R.string.live_recordings_plan_summary, clockText(p.start), clockText(p.end))
            val size = p.expectedBytes?.takeIf { it > 0 }
            SheetText(if (size != null) stringResource(R.string.live_recordings_plan_summarySize, range, fileSize(size)) else stringResource(R.string.live_recordings_plan_summaryUnknown, range))
        }
        if (ui.warnings.isNotEmpty()) WarningNotes(ui.warnings, change?.recording, Modifier.padding(horizontal = gutter()))
        if (manual && !ui.complete) SheetText(stringResource(R.string.live_recordings_manual_incomplete))
        ui.failure?.let { failure ->
            Note(stringResource(liveRecordingFailureRes(failure) ?: R.string.app_state_failed), warning = true, modifier = Modifier.padding(horizontal = gutter()))
        }
        if (change != null && onCancelRecording != null && change.recording.actions.delete) {
            Box(Modifier.padding(horizontal = gutter())) {
                SlouchcatButton(stringResource(R.string.live_recordings_plan_cancelRecording), onClick = onCancelRecording, kind = ButtonKind.Ghost, small = true, leadingIcon = SlouchcatIcon.Trash, modifier = Modifier.testTag(LiveRecordingSheetKeys.CANCEL_RECORDING))
            }
        }
        SheetButtons(2) { m ->
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = planner::close, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRecordingSheetKeys.CANCEL))
            val submit = when {
                change != null -> R.string.common_save
                ui.startsNow -> R.string.live_recordings_plan_fromNow
                else -> R.string.live_recordings_plan_submit
            }
            SlouchcatButton(stringResource(submit), onClick = planner::save, busy = ui.busy, enabled = ui.complete, modifier = m.testTag(LiveRecordingSheetKeys.SUBMIT))
        }
    }
    if (picking) {
        ChannelPickSheet(channels, onSearch = onChannelSearch, onPick = { channel ->
            picking = false
            planner.setManual(channel.id, ui.start, ui.end, ui.name)
        }, onClose = { picking = false })
    }
}

/** The fields of LD-03 «einmal»: channel, day (today and the 13 days after), beginning and end in local time, name. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ManualFields(ui: LivePlanUi, planner: LiveRecordingPlanner, channels: List<LiveChannel>, onPick: () -> Unit) {
    val zone = LocalLiveClock.current.zone()
    val now = rememberNow()
    val today = Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
    val start = ui.start?.let { Instant.ofEpochMilli(it).atZone(zone) }
    val endAt = ui.end?.let { Instant.ofEpochMilli(it).atZone(zone) }
    var day by rememberSaveable { mutableStateOf((start?.toLocalDate() ?: today).toString()) }
    var begin by rememberSaveable { mutableStateOf(start?.toLocalTime()?.format(HH_MM).orEmpty()) }
    var end by rememberSaveable { mutableStateOf(endAt?.toLocalTime()?.format(HH_MM).orEmpty()) }
    var name by rememberSaveable { mutableStateOf(if ((ui.target as? LivePlanTarget.Change) != null) ui.name.orEmpty() else "") }
    val channelName = channels.firstOrNull { it.id == ui.channelId }?.name ?: (ui.target as? LivePlanTarget.Change)?.recording?.channelName
    val chosenDay = LocalDate.parse(day)
    val beginTime = parseTime(begin)
    val endTime = parseTime(end)
    val times = if (beginTime != null && endTime != null) LiveManualTimes.of(chosenDay, beginTime, endTime, zone) else null
    val defaultName = if (channelName != null && beginTime != null) stringResource(R.string.live_recordings_manual_defaultName, channelName, dayName(chosenDay), clockText(chosenDay.atTime(beginTime).atZone(zone).toInstant().toEpochMilli())) else null
    val push = { channelId: Long?, t: LiveManualTimes?, n: String ->
        planner.setManual(channelId, t?.start, t?.end, n.ifBlank { null } ?: defaultName)
    }
    SheetText(stringResource(R.string.live_recordings_manual_intro))
    SectionTitle(stringResource(R.string.live_recordings_manual_channel))
    Box(Modifier.padding(horizontal = gutter())) {
        SlouchcatButton(
            channelName ?: stringResource(R.string.live_recordings_manual_chooseChannel),
            onClick = onPick,
            kind = ButtonKind.Secondary,
            trailingIcon = SlouchcatIcon.Down,
            modifier = Modifier.testTag(LiveRecordingSheetKeys.CHANNEL),
        )
    }
    val dayLabel = stringResource(R.string.live_recordings_manual_date)
    ChoiceFold(dayLabel, dayName(chosenDay), LiveRecordingSheetKeys.FOLD_DAY) { close ->
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = gutter()).selectableGroup().semantics { contentDescription = dayLabel },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        for (offset in 0 until MANUAL_DAYS) {
            val d = today.plusDays(offset.toLong())
            SlouchcatChip(dayName(d), selected = d == chosenDay, onClick = {
                day = d.toString()
                val t = if (beginTime != null && endTime != null) LiveManualTimes.of(d, beginTime, endTime, zone) else null
                push(ui.channelId, t, name)
                close()
            }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveRecordingSheetKeys.day(d)).semantics { selected = d == chosenDay })
        }
    }
    }
    Row(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.Top) {
        SlouchcatTextField(
            value = begin,
            onValueChange = {
                begin = it
                val b = parseTime(it)
                push(ui.channelId, if (b != null && endTime != null) LiveManualTimes.of(chosenDay, b, endTime, zone) else null, name)
            },
            label = stringResource(R.string.live_recordings_manual_begin),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            modifier = Modifier.weight(1f).testTag(LiveRecordingSheetKeys.BEGIN),
        )
        SlouchcatTextField(
            value = end,
            onValueChange = {
                end = it
                val e = parseTime(it)
                push(ui.channelId, if (beginTime != null && e != null) LiveManualTimes.of(chosenDay, beginTime, e, zone) else null, name)
            },
            label = stringResource(R.string.live_recordings_manual_end),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            modifier = Modifier.weight(1f).testTag(LiveRecordingSheetKeys.END),
        )
    }
    if (times?.nextDay == true) SheetText(stringResource(R.string.live_recordings_manual_nextDay))
    Box(Modifier.padding(horizontal = gutter())) {
        SlouchcatTextField(
            value = name,
            onValueChange = {
                name = it
                push(ui.channelId, times, it)
            },
            label = stringResource(R.string.live_recordings_manual_name),
            placeholder = defaultName,
            modifier = Modifier.fillMaxWidth().testTag(LiveRecordingSheetKeys.NAME),
        )
    }
}

/** «20:15», «2015», «9:05» as a time of day; `null` while it is none. */
internal fun parseTime(text: String): LocalTime? {
    val digits = text.trim().replace('.', ':')
    val parts = when {
        ':' in digits -> digits.split(':')
        digits.length in 3..4 && digits.all(Char::isDigit) -> listOf(digits.dropLast(2), digits.takeLast(2))
        else -> return null
    }
    val h = parts.getOrNull(0)?.toIntOrNull() ?: return null
    val m = parts.getOrNull(1)?.toIntOrNull() ?: return null
    return if (h in 0..23 && m in 0..59 && parts.size == 2) LocalTime.of(h, m) else null
}

/** The channels LD-03 offers, with a search (number or name). */
@Composable
private fun ChannelPickSheet(channels: List<LiveChannel>, onSearch: (String) -> Unit, onPick: (LiveChannel) -> Unit, onClose: () -> Unit) {
    var text by rememberSaveable { mutableStateOf("") }
    val title = stringResource(R.string.live_recordings_manual_channel)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        Box(Modifier.padding(horizontal = gutter())) {
            SlouchcatTextField(value = text, onValueChange = {
                text = it
                onSearch(it)
            }, label = stringResource(R.string.live_recordings_manual_channelSearch), modifier = Modifier.fillMaxWidth())
        }
        Column(Modifier.fillMaxWidth().selectableGroup()) {
            for (channel in channels) {
                Box(Modifier.testTag(LiveRecordingSheetKeys.channel(channel.id))) {
                    MenuRow(channelTitle(channel), onClick = { onPick(channel) })
                }
            }
        }
        SheetButtons(1) { m ->
            SlouchcatButton(stringResource(R.string.common_close), onClick = onClose, kind = ButtonKind.Ghost, modifier = m)
        }
    }
}

/**
 * LD-04 «Jetzt aufnehmen» (`14` 5.4): the channel and the programme running now; «Bis
 * Sendungsende (21:45, mit Nachlauf bis 21:55)» or «Bis ich stoppe (höchstens 4 Stunden)» (only
 * that without programme data), «Aufbewahren», «Die Aufnahme beginnt jetzt (20:41) …», behind live
 * «Du schaust zeitversetzt. Aufgenommen wird ab dem Live-Zeitpunkt.» and «Ab jetzt aufnehmen
 * (live)». A full quota shows «Im Speicher deines Kontos ist kein Platz frei (200 von 200 GB) …»
 * with [onToRecordings] instead of the choice.
 */
@Composable
fun InstantSheet(ui: LiveInstantUi, recorder: LiveInstantRecorder, now: Long, onToRecordings: () -> Unit) {
    val title = stringResource(R.string.live_rec_instant_title)
    val programme = ui.programme
    val stop = programme?.stop
    SlouchcatSheet(title, onDismiss = recorder::close) {
        SheetTitle(title)
        SheetText(
            when {
                programme != null && stop != null -> stringResource(R.string.live_rec_instant_lead, ui.channel.name, programme.title, clockText(stop))
                programme != null -> stringResource(R.string.live_rec_instant_leadOpen, ui.channel.name, programme.title)
                else -> stringResource(R.string.live_rec_instant_leadNoEpg, ui.channel.name)
            },
        )
        if (ui.quotaFull) {
            val usage = ui.usage
            Note(
                if (usage != null) stringResource(R.string.live_rec_instant_quotaFull, fileSize(usage.usedBytes), fileSize(usage.quotaBytes)) else stringResource(R.string.live_rec_instant_quotaFullPlain),
                warning = true,
                title = stringResource(R.string.live_rec_instant_quotaTitle),
                modifier = Modifier.padding(horizontal = gutter()),
            )
            SheetButtons(2) { m ->
                SlouchcatButton(stringResource(R.string.common_close), onClick = recorder::close, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRecordingSheetKeys.CANCEL))
                SlouchcatButton(stringResource(R.string.live_rec_toMine), onClick = onToRecordings, modifier = m.testTag(LiveRecordingSheetKeys.TO_RECORDINGS))
            }
            return@SlouchcatSheet
        }
        val group = stringResource(R.string.live_rec_instant_until)
        SectionTitle(group)
        Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = group }) {
            if (ui.canProgrammeEnd && stop != null) {
                val text = ui.programmeEndAt?.takeIf { it > stop }?.let { stringResource(R.string.live_rec_instant_toEnd, clockText(stop), clockText(it)) }
                    ?: stringResource(R.string.live_rec_instant_toEndPlain, clockText(stop))
                Box(Modifier.testTag(LiveRecordingSheetKeys.until(LiveInstantUntil.ProgrammeEnd))) {
                    Choice(text, selected = ui.until == LiveInstantUntil.ProgrammeEnd) { recorder.setUntil(LiveInstantUntil.ProgrammeEnd) }
                }
            }
            val hours = ui.maxHours(now)
            Box(Modifier.testTag(LiveRecordingSheetKeys.until(LiveInstantUntil.UntilStopped))) {
                Choice(
                    if (hours != null) pluralCount(R.plurals.live_rec_untilStopped, hours) else stringResource(R.string.live_rec_instant_untilStoppedPlain),
                    selected = ui.until == LiveInstantUntil.UntilStopped,
                ) { recorder.setUntil(LiveInstantUntil.UntilStopped) }
            }
        }
        RetentionChoices(ui.shownRetention, recorder::setRetention)
        if (ui.shifted) {
            Note(stringResource(R.string.live_rec_instant_shifted), title = stringResource(R.string.live_rec_instant_shiftedTitle), modifier = Modifier.padding(horizontal = gutter()))
        } else {
            SheetText(stringResource(R.string.live_rec_startsNow, clockText(now)))
        }
        ui.failure?.let { failure ->
            Note(stringResource(liveRecordingFailureRes(failure) ?: R.string.app_state_failed), warning = true, modifier = Modifier.padding(horizontal = gutter()))
        }
        SheetButtons(2) { m ->
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = recorder::close, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRecordingSheetKeys.CANCEL))
            SlouchcatButton(
                stringResource(if (ui.shifted) R.string.live_rec_startNowLive else R.string.live_rec_record),
                onClick = recorder::record,
                busy = ui.busy,
                modifier = m.testTag(LiveRecordingSheetKeys.SUBMIT),
            )
        }
    }
}

/**
 * The ● of the live player (`14` 4.10): «● Aufnehmen» (LD-04), «● Geplant» (LD-01 to change it),
 * «● Nimmt auf · 0:29» with its menu ([onMenu]); nothing without the right or on an older server.
 */
@Composable
fun RecordButton(button: LiveRecordButton, now: Long, onRecord: () -> Unit, onPlanned: () -> Unit, onMenu: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val (text, label, action) = when (button) {
        LiveRecordButton.Hidden -> return
        LiveRecordButton.Record -> Triple(stringResource(R.string.live_rec_record), stringResource(R.string.live_rec_record), onRecord)
        is LiveRecordButton.Planned -> Triple(stringResource(R.string.live_rec_planned), stringResource(R.string.live_rec_plannedLabel), onPlanned)
        is LiveRecordButton.Recording -> {
            val elapsed = hoursMinutes(now - button.recording.start)
            Triple(stringResource(R.string.live_rec_runningFor, elapsed), stringResource(R.string.live_rec_runningLabel, elapsed), onMenu)
        }
    }
    // `14` 4.10, 6.12 (as the web): «Aufnehmen» outlined on a ground of its own, «Geplant» filled
    // light, «Nimmt auf» filled with the colour of recording and dark text; always with its word.
    val record = SlouchcatTokens.Color.Live.Record
    val (fill, ink, dot) = when (button) {
        is LiveRecordButton.Recording -> Triple(record.Base, record.On, record.On)
        is LiveRecordButton.Planned -> Triple(c.tx, c.bg, record.Base)
        else -> Triple(c.bg, c.tx, record.Base)
    }
    val shape = RoundedCornerShape(24.dp)
    Row(
        modifier
            .heightIn(min = 48.dp)
            .clip(shape)
            .background(fill)
            .then(if (button is LiveRecordButton.Record) Modifier.border(1.dp, c.ctl, shape) else Modifier)
            .clickable(role = Role.Button, onClick = action)
            .semantics(mergeDescendants = true) { contentDescription = label }
            .padding(horizontal = 14.dp)
            .testTag(LiveRecordingSheetKeys.RECORD_BUTTON),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        com.slouchcat.core.design.SlouchcatIconImage(RecordingIcons.Record, contentDescription = null, size = 16.dp, tint = dot)
        Text(text, style = SlouchcatType.label, color = ink, maxLines = 1)
    }
}

/** The menu of «● Nimmt auf» (`14` 4.10): extend to the programme's end, to the recording, to my recordings, stop. */
@Composable
fun RecordingMenuSheet(button: LiveRecordButton.Recording, onExtend: () -> Unit, onOpen: () -> Unit, onMine: () -> Unit, onStop: () -> Unit, onClose: () -> Unit) {
    val title = button.recording.title
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        SheetText(recordingRange(button.recording.start, button.recording.end))
        Column(Modifier.fillMaxWidth()) {
            if (button.recording.actions.extend) MenuRow(stringResource(R.string.live_rec_extend), onExtend)
            MenuRow(stringResource(R.string.live_rec_toRecording), onOpen)
            MenuRow(stringResource(R.string.live_rec_toMine), onMine)
        }
        SheetButtons(2) { m ->
            SlouchcatButton(stringResource(R.string.common_close), onClick = onClose, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRecordingSheetKeys.CANCEL))
            if (button.recording.actions.stop) {
                SlouchcatButton(stringResource(R.string.live_rec_stop), onClick = onStop, kind = ButtonKind.Danger, modifier = m.testTag(LiveRecordingSheetKeys.SUBMIT))
            }
        }
    }
}

private val HH_MM: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm")

/** LD-03 offers today and the 13 days after (the guide's week and the next). */
private const val MANUAL_DAYS = 14

/** «Standard (2 Min.)» or «5 Min.» of a padding choice. */
@Composable
private fun minutesText(chosen: Int?, standard: Int?): String = when {
    chosen != null -> pluralCount(R.plurals.live_recordings_plan_minutes, chosen)
    standard != null -> stringResource(R.string.live_recordings_plan_standard, standard.toString())
    // «Standard» while the server's preview has not named its minutes yet (re-check), never «0 Min.».
    else -> stringResource(R.string.player_option_default)
}

/** How long a sheet takes to slide in before its first answer takes the focus. */
private const val SHEET_SETTLE_MS = 400L
