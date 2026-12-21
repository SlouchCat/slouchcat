package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.common.fileSize
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.recordingKindRes
import com.slouchcat.core.browse.recordings.recordingWaitRes
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetHeadIcon
import com.slouchcat.core.design.SheetText
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.strings.R

/** The sheets of the recordings (14.4, 14.8: a sheet from below instead of a dialog). */
sealed interface RecordingSheet {
    /** «Aufnahme beenden?» for a running recording, «Aufnahme absagen?» for a planned or waiting one. */
    data class Stop(val recording: LiveRecording) : RecordingSheet

    /** «Geplante Aufnahme» behind «…». */
    data class Planned(val recording: LiveRecording) : RecordingSheet

    /** «Serienregel löschen?». */
    data class DeleteRule(val rule: LiveRecordingRule) : RecordingSheet

    /** What a finished recording offers: «Aufnahme öffnen» (with its page) and «Löschen» (with `canEdit`). */
    data class Actions(val recording: LiveRecording) : RecordingSheet

    /** «Aufnahme löschen?». */
    data class Delete(val recording: LiveRecording) : RecordingSheet
}

/** Test tags of the sheets. */
object RecordingSheetKeys {
    const val CONFIRM = "recording-sheet-confirm"
    const val OPEN = "recording-sheet-open"
    const val REMOVE = "recording-sheet-remove"
    const val DELETE = "recording-sheet-delete"
}

/** Whether a finished recording offers anything in [RecordingSheet.Actions]: its page or, with `canEdit`, «Löschen». */
fun hasActions(recording: LiveRecording, events: RecordingEvents): Boolean = events.open != null || (recording.canEdit && !recording.notRunHere)

/** Shows [sheet]; a confirmed action goes to [events], every way out to [onClose]; [onSheet] opens the next one. */
@Composable
fun RecordingSheetHost(sheet: RecordingSheet?, events: RecordingEvents, onClose: () -> Unit, onSheet: (RecordingSheet) -> Unit = {}) {
    when (sheet) {
        null -> Unit
        is RecordingSheet.Actions -> {
            val recording = sheet.recording
            ActionSheet(recordingTitle(recording), onDismiss = onClose) {
                events.open?.let { open ->
                    ActionRow(stringResource(R.string.liveTv_recordings_choice_open), SlouchcatIcon.Info, onClick = { onClose(); open(recording) }, detail = stringResource(R.string.liveTv_recordings_choice_openHelp), tag = RecordingSheetKeys.OPEN)
                }
                if (recording.canEdit && !recording.notRunHere) {
                    ActionRow(stringResource(R.string.liveTv_recordings_delete_button), SlouchcatIcon.Trash, onClick = { onSheet(RecordingSheet.Delete(recording)) }, danger = true, tag = RecordingSheetKeys.DELETE)
                }
            }
        }
        is RecordingSheet.Delete -> {
            val recording = sheet.recording
            val body = stringResource(R.string.liveTv_recordings_delete_body, recordingTitle(recording), fileSize(recording.sizeBytes))
            Question(
                stringResource(R.string.liveTv_recordings_delete_title),
                if (recording.kind == LiveRecordingKind.LiveRecordingKindSeries) body + " " + stringResource(R.string.liveTv_recordings_delete_episodeNote) else body,
                stringResource(R.string.liveTv_recordings_delete_confirm),
                onConfirm = { events.onDelete(recording) },
                onClose = onClose,
            )
        }
        is RecordingSheet.Stop -> {
            val title = recordingTitle(sheet.recording)
            if (sheet.recording.state == LiveRecordingState.LiveRecordingStateRecording) {
                Question(
                    stringResource(R.string.liveTv_recordings_stop_title),
                    stringResource(R.string.liveTv_recordings_stop_body, title),
                    stringResource(R.string.liveTv_recordings_stop_confirm),
                    onConfirm = { events.onStop(sheet.recording) },
                    onClose = onClose,
                )
            } else {
                Question(
                    stringResource(R.string.liveTv_recordings_stop_cancelTitle),
                    stringResource(R.string.liveTv_recordings_stop_cancelBody, title),
                    stringResource(R.string.liveTv_recordings_stop_cancelConfirm),
                    onConfirm = { events.onStop(sheet.recording) },
                    onClose = onClose,
                )
            }
        }
        is RecordingSheet.DeleteRule -> Question(
            stringResource(R.string.liveTv_recordings_ruleDelete_title),
            stringResource(R.string.liveTv_recordings_ruleDelete_body, sheet.rule.title),
            stringResource(R.string.liveTv_recordings_ruleDelete_confirm),
            onConfirm = { events.onDeleteRule(sheet.rule) },
            onClose = onClose,
        )
        is RecordingSheet.Planned -> PlannedSheet(sheet.recording, events, onClose)
    }
}

/**
 * «Geplante Aufnahme» (14.4): title, channel, day, time, kind and «Erstellt von», the reason of a
 * waiting one, the note of a series; «Aufnahme öffnen» (with its page) and, with `canEdit`,
 * «Planung entfernen» without another question; without the right the sentence of 9.2.
 */
@Composable
private fun PlannedSheet(recording: LiveRecording, events: RecordingEvents, onClose: () -> Unit) {
    val waiting = recording.state == LiveRecordingState.LiveRecordingStateWaiting
    val title = stringResource(if (waiting) R.string.liveTv_recordings_planned_titleWaiting else R.string.liveTv_recordings_planned_title)
    val c = SlouchcatTheme.colors
    ActionSheet(title, onDismiss = onClose) {
        Text(recordingTitle(recording), style = SlouchcatType.rowTitle, color = c.tx, modifier = Modifier.padding(horizontal = gutter(), vertical = 4.dp))
        ActionFacts(
            listOfNotNull(
                stringResource(R.string.liveTv_recordings_planned_channel) to recording.channelName,
                stringResource(R.string.liveTv_recordings_planned_day) to dayText(recording.start),
                stringResource(R.string.liveTv_recordings_planned_time) to stringResource(R.string.liveTv_times, clockTime(recording.start), clockTime(recording.end)),
                recordingKindRes(recording.kind)?.let { stringResource(R.string.liveTv_recordings_planned_kind) to stringResource(it) },
                recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_planned_createdBy) to it },
            ),
        )
        if (waiting) recordingWaitRes(recording.waitReason)?.let { Note(stringResource(it), Modifier.padding(horizontal = gutter(), vertical = 6.dp), warning = true) }
        if (recording.kind == LiveRecordingKind.LiveRecordingKindSeries) SheetText(stringResource(R.string.liveTv_recordings_planned_seriesNote))
        events.open?.let { open ->
            ActionRow(stringResource(R.string.liveTv_recordings_choice_open), SlouchcatIcon.Info, onClick = { onClose(); open(recording) }, detail = stringResource(R.string.liveTv_recordings_choice_openHelp), tag = RecordingSheetKeys.OPEN)
        }
        when {
            recording.notRunHere -> SheetText(stringResource(R.string.liveTv_recordings_sandbox_recording))
            recording.canEdit -> ActionRow(
                stringResource(R.string.liveTv_recordings_planned_remove),
                SlouchcatIcon.Trash,
                onClick = {
                    onClose()
                    events.onStop(recording)
                },
                detail = if (recording.kind == LiveRecordingKind.LiveRecordingKindSeries) stringResource(R.string.liveTv_recordings_choice_cancelRuleHelp) else stringResource(R.string.liveTv_recordings_choice_cancelHelp),
                danger = true,
                tag = RecordingSheetKeys.REMOVE,
            )
            else -> SheetText(stringResource(R.string.liveTv_recordings_planned_notYours))
        }
    }
}

/** A question before what cannot be undone (`SheetHeadIcon` warning, «Abbrechen», the action in the danger colour). */
@Composable
fun Question(title: String, body: String, confirm: String, onConfirm: () -> Unit, onClose: () -> Unit) {
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetHeadIcon(SlouchcatIcon.Alert, warning = true)
        SheetTitle(title, centered = true)
        SheetText(body, centered = true)
        SheetActions {
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = onClose, kind = ButtonKind.Secondary, block = true, modifier = Modifier.weight(1f))
            SlouchcatButton(
                confirm,
                onClick = {
                    onClose()
                    onConfirm()
                },
                kind = ButtonKind.Danger,
                block = true,
                modifier = Modifier.weight(1f).testTag(RecordingSheetKeys.CONFIRM),
            )
        }
    }
}

