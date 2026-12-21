package com.slouchcat.app.tv.recordings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalResources
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import com.slouchcat.app.tv.TvGraph
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingLevel
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingActionMessage
import com.slouchcat.core.browse.recordings.RecordingActionsViewModel
import com.slouchcat.core.browse.recordings.RecordingsMessage
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.media.data.RecordingFilter
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.browse.recordings.RecordingsViewModel
import com.slouchcat.core.browse.recordings.recordingErrorRes
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.strings.R
import java.time.OffsetDateTime

/** What lies over a page of the recordings: a menu or a question (14.5 to 14.9). */
sealed interface RecordingOverlay {
    data class Record(val target: RecordTarget) : RecordingOverlay

    /** «Aufnahme beenden?» or «Aufnahme absagen?» of a mark (the button of a channel line, the guide). */
    data class StopMark(val mark: LiveRecordingMark, val title: String) : RecordingOverlay

    data class Planned(val recording: LiveRecording) : RecordingOverlay

    data class Running(val recording: LiveRecording) : RecordingOverlay

    /** «Aufnahme beenden?» of a running recording of a list. */
    data class Stop(val recording: LiveRecording) : RecordingOverlay

    data class Rule(val rule: LiveRecordingRule) : RecordingOverlay

    data class DeleteRule(val rule: LiveRecordingRule) : RecordingOverlay

    data class Finished(val recording: LiveRecording) : RecordingOverlay

    data class Delete(val recording: LiveRecording) : RecordingOverlay
}

/**
 * The mark of the programme running now that a channel line acts on: only a recording that
 * records or waits (web `markOf`); a planned mark on the running programme does not count (H-c of
 * the review of 7b).
 */
fun rowMark(now: com.slouchcat.core.api.generated.models.LiveProgrammeBrief?): LiveRecordingMark? =
    now?.recording?.takeIf { it.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording || it.state == LiveRecordingMark.State.LiveRecordingMarkStateWaiting }

/**
 * The words after a stop (web `stopOutcomeText`): [running] ended; else an episode a series [rule]
 * covers off the plan; else the planning [removed] (14.4, without a question) or called off.
 */
fun stopOutcome(running: Boolean, rule: Boolean, removed: Boolean): Int = when {
    running -> R.string.liveTv_recordings_done_stopped
    rule -> R.string.liveTv_recordings_done_cancelledRule
    removed -> R.string.liveTv_recordings_done_removed
    else -> R.string.liveTv_recordings_done_cancelled
}

/** The words kept for the next «Stopped» after [message]: only that message uses them up (N-6 of the review of 7b). */
fun stopWordsAfter(message: RecordingActionMessage, words: Int?): Int? = if (message == RecordingActionMessage.Stopped) null else words

/** The message after a call-off of a list: a running recording ended, a planned episode of a series off the plan, or a planned one removed. */
fun stoppedText(recording: LiveRecording?): Int = stopOutcome(
    running = recording?.state == LiveRecordingState.LiveRecordingStateRecording,
    rule = recording?.kind == LiveRecordingKind.LiveRecordingKindSeries,
    removed = true,
)

/**
 * The recordings of a TV page (concept 32, package 7 step C): the area's state ([state], the
 * server's; [available] only with the TV right and a folder, L-2, E-M9), the images, and what the
 * page may ask: [record] opens «Aufnehmen», [stopMark] ends or calls off the recording of a mark
 * (after the question, the guide's planned ones without), [open] the menu of a recording, [openRule]
 * the menu of a rule, [retry] reads everything again. Which programme may be recorded and which
 * mark a profile may change is the server's (`canEdit`, rule 12).
 */
@Stable
class TvRecordings internal constructor(
    val state: RecordingsUiState,
    val images: ServerImages?,
    private val show: (RecordingOverlay) -> Unit,
    private val stop: (LiveRecordingMark, Int) -> Unit,
    val retry: () -> Unit,
    /** The kind of «Fertig» (E-M3; filter chips of the page «Aufnahmen»). */
    val filter: (RecordingFilter) -> Unit = {},
    /** The next page of a list (the end of a row came into view). */
    val more: (RecordingsTab) -> Unit = {},
) {
    /** The profile has recordings (L-2): the area, the buttons and the marks are there. */
    val available: Boolean get() = state.available

    /** The quota of the account is reached (E-M5: planning warns, an instant recording is refused by the server). */
    val quotaReached: Boolean get() = (state.storage as? Loadable.Ready)?.value?.level == LiveRecordingLevel.LiveRecordingLevelReached

    fun record(target: RecordTarget) = show(RecordingOverlay.Record(target))

    /**
     * A mark the profile may change ([LiveRecordingMark.canEdit]): a running one is ended after the
     * question, a waiting one of a channel line called off after the question ([ask]); a planned or
     * waiting one of the guide goes without a further question (14.6; [rule]: an episode a series
     * rule covers).
     */
    fun stopMark(mark: LiveRecordingMark, title: String, ask: Boolean, rule: Boolean = false) {
        val running = mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording
        if (running || ask) show(RecordingOverlay.StopMark(mark, title)) else stop(mark, stopOutcome(running = false, rule = rule, removed = true))
    }

    /** The menu of a recording of a list: running, planned or waiting, or finished. */
    fun open(recording: LiveRecording) = show(
        when (recording.state) {
            LiveRecordingState.LiveRecordingStateRecording -> RecordingOverlay.Running(recording)
            LiveRecordingState.LiveRecordingStatePlanned, LiveRecordingState.LiveRecordingStateWaiting -> RecordingOverlay.Planned(recording)
            else -> RecordingOverlay.Finished(recording)
        },
    )

    fun openRule(rule: LiveRecordingRule) = show(RecordingOverlay.Rule(rule))
}

/**
 * The view models of the recordings of a page, one per session epoch in [owner] (the page
 * «Fernsehen» shares them with the live picture above it), read again when the page comes back;
 * the menus and questions they open; each answer as a toast, then [onChanged] (the marks of the page
 * read again). [onClosed]: a menu or question closed (the page puts its focus back).
 */
@Composable
fun rememberTvRecordings(graph: TvGraph, owner: ViewModelStoreOwner, onChanged: () -> Unit = {}, onClosed: () -> Unit = {}): TvRecordings {
    val epoch by graph.session.epoch.collectAsStateWithLifecycle()
    val area = viewModel(owner, key = "$AREA-$epoch") { RecordingsViewModel(graph.session, graph.media.recordings) }
    val actions = viewModel(owner, key = "$ACTIONS-$epoch") { RecordingActionsViewModel(graph.session, graph.media.recordings) }
    val state by area.state.collectAsStateWithLifecycle()
    val busy by actions.busy.collectAsStateWithLifecycle()
    val resources = LocalResources.current
    var overlay by remember { mutableStateOf<RecordingOverlay?>(null) }
    // The words of the next «Stopped»: ended, called off, the planning removed (W-B of the review of 7b).
    var stopWords by remember { mutableStateOf<Int?>(null) }
    // What the next message names: the title ordered.
    var ordered by remember { mutableStateOf<RecordTarget?>(null) }
    // The recording of a list called off last: its message names what it was.
    var called by remember { mutableStateOf<LiveRecording?>(null) }
    var started by remember { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_START) {
        if (started) area.onResume()
        started = true
    }
    LaunchedEffect(actions) {
        actions.messages.collect { message ->
            val title = ordered?.title ?: ordered?.channelName.orEmpty()
            when (message) {
                is RecordingActionMessage.Recorded -> when {
                    message.hidden -> graph.toasts.show(R.string.liveTv_recordings_done_hidden)
                    ordered?.running == false && ordered?.title != null -> graph.toasts.show(R.string.liveTv_recordings_done_planned, title)
                    else -> graph.toasts.show(R.string.liveTv_recordings_done_started, title)
                }
                is RecordingActionMessage.SeriesRecorded ->
                    if (message.withRunning) graph.toasts.show(R.string.liveTv_recordings_done_series) else graph.toasts.show(R.string.liveTv_recordings_done_rule, title)
                is RecordingActionMessage.SeriesWithoutRunning -> graph.toasts.show(R.string.liveTv_recordings_done_seriesHalf, resources.getString(recordingErrorRes(message.code)))
                RecordingActionMessage.Stopped -> graph.toasts.show(stopWords ?: R.string.liveTv_recordings_done_stopped)
                RecordingActionMessage.RuleDeleted -> graph.toasts.show(R.string.liveTv_recordings_done_ruleDeleted)
                RecordingActionMessage.Deleted -> graph.toasts.show(R.string.liveTv_recordings_done_deleted)
                is RecordingActionMessage.Failed -> graph.toasts.show(recordingErrorRes(message.code))
            }
            if (overlay is RecordingOverlay.Record) {
                overlay = null
                onClosed()
            }
            stopWords = stopWordsAfter(message, stopWords)
            area.onResume()
            onChanged()
        }
    }
    LaunchedEffect(area) {
        area.messages.collect { message ->
            when (message) {
                RecordingsMessage.Stopped -> graph.toasts.show(stoppedText(called))
                RecordingsMessage.Deleted -> graph.toasts.show(R.string.liveTv_recordings_done_deleted)
                RecordingsMessage.RuleDeleted -> graph.toasts.show(R.string.liveTv_recordings_done_ruleDeleted)
                is RecordingsMessage.Failed -> graph.toasts.show(recordingErrorRes(message.code))
            }
            onChanged()
        }
    }
    val close = {
        overlay = null
        onClosed()
    }
    // A step from one menu to its question keeps the page's focus where it is until the question closes.
    val next: (RecordingOverlay) -> Unit = { overlay = it }
    val stopMark: (LiveRecordingMark, Int) -> Unit = { mark, words ->
        stopWords = words
        actions.onStop(mark.id)
    }
    when (val shown = overlay) {
        null -> Unit
        is RecordingOverlay.Record -> RecordMenu(
            shown.target,
            quotaReached = (state.storage as? Loadable.Ready)?.value?.level == LiveRecordingLevel.LiveRecordingLevelReached,
            busy = busy,
            onRecord = { choice ->
                val target = shown.target
                ordered = target
                val start = target.start
                when {
                    choice is RecordChoice.Length -> actions.onRecordNow(target.channelId, choice.minutes)
                    choice == RecordChoice.Series && start != null -> actions.onRecordSeries(target.channelId, start, withRunning = target.running)
                    target.running || start == null -> actions.onRecordNow(target.channelId)
                    else -> actions.onRecord(target.channelId, start)
                }
            },
            onDismiss = close,
        )
        is RecordingOverlay.StopMark -> {
            val running = shown.mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording
            StopQuestion(running, shown.title, onConfirm = { stopMark(shown.mark, stopOutcome(running = running, rule = false, removed = false)) }, onDismiss = close)
        }
        is RecordingOverlay.Planned -> PlannedMenu(
            shown.recording,
            onRemove = {
                called = shown.recording
                area.onStop(shown.recording)
            },
            onDismiss = close,
        )
        is RecordingOverlay.Running -> RunningMenu(shown.recording, OffsetDateTime.now(), onStop = { next(RecordingOverlay.Stop(shown.recording)) }, onDismiss = close)
        is RecordingOverlay.Stop -> StopQuestion(
            running = true,
            recordingTitle(shown.recording),
            onConfirm = {
                called = shown.recording
                area.onStop(shown.recording)
            },
            onDismiss = close,
        )
        is RecordingOverlay.Rule -> RuleMenu(shown.rule, onDelete = { next(RecordingOverlay.DeleteRule(shown.rule)) }, onDismiss = close)
        is RecordingOverlay.DeleteRule -> DeleteRuleQuestion(shown.rule, onConfirm = { area.onDeleteRule(shown.rule) }, onDismiss = close)
        is RecordingOverlay.Finished -> FinishedMenu(shown.recording, onDelete = { next(RecordingOverlay.Delete(shown.recording)) }, onDismiss = close)
        is RecordingOverlay.Delete -> DeleteQuestion(shown.recording, onConfirm = { area.onDelete(shown.recording) }, onDismiss = close)
    }
    return TvRecordings(state, area.images, show = { overlay = it }, stop = stopMark, retry = area::retry, filter = area::onFilter, more = area::onMore)
}

private const val AREA = "tv-recordings"
private const val ACTIONS = "tv-recording-actions"
