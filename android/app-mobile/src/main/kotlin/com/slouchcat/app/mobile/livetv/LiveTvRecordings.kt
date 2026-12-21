package com.slouchcat.app.mobile.livetv

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import com.slouchcat.app.mobile.common.ShellNotices
import com.slouchcat.app.mobile.player.Tool
import com.slouchcat.app.mobile.recordings.Question
import com.slouchcat.app.mobile.recordings.RecordChoice
import com.slouchcat.app.mobile.recordings.RecordSheet
import com.slouchcat.app.mobile.recordings.RecordTarget
import com.slouchcat.app.mobile.recordings.RecordingEvents
import com.slouchcat.app.mobile.recordings.RecordingSheet
import com.slouchcat.app.mobile.recordings.RecordingSheetHost
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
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
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.browse.recordings.RecordingsViewModel
import com.slouchcat.core.browse.recordings.recordingErrorRes
import com.slouchcat.core.design.Badge
import com.slouchcat.core.design.BadgeTone
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.media.data.RecordingsRepository
import com.slouchcat.core.session.SessionManager
import com.slouchcat.core.strings.R

/**
 * What «Fernsehen» shows of the recordings (concept 32, 14.8): the area of the account ([state],
 * the server's; only while [RecordingsUiState.available], L-2), the links to the page «Aufnahmen»
 * ([onAll], `null` while the app has no such page), the sheets of the page ([onSheet]) and the button «Aufnehmen» of a channel line
 * ([onRecord]: the feature asks the right sheet: record, end, or open). In the programme guide (B2):
 * [onRecordProgramme] opens the sheet «Aufnehmen» for a programme (`null` without programme data;
 * running or later), [onStopMark] calls off a planned one at once (with `true` an episode a series
 * rule covers) or ends a running one after the question; [onOpenMark] opens the details of a marked recording (B4), `null` without them.
 */
@Stable
class LiveTvRecordings(
    val state: RecordingsUiState,
    val images: ServerImages?,
    val events: RecordingEvents,
    val onAll: ((RecordingsTab) -> Unit)?,
    val onSheet: (RecordingSheet) -> Unit,
    val onRecord: (LiveChannel) -> Unit,
    val onRetry: () -> Unit,
    val onRecordProgramme: (LiveChannel, LiveProgramme?, Boolean) -> Unit = { _, _, _ -> },
    val onStopMark: (LiveRecordingMark, String, Boolean) -> Unit = { _, _, _ -> },
    val onOpenMark: ((String) -> Unit)? = null,
) {
    /** The profile has recordings (L-2); [LiveTvScreen] shows nothing of them otherwise. */
    val available: Boolean get() = state.available
}

/**
 * The mark of the programme running now that a channel line and the live picture act on: only a
 * recording that records or waits (web `markOf`); a planned mark on the running programme does not
 * count (H-c of the review of 7b).
 */
internal fun rowMark(channel: LiveChannel?): LiveRecordingMark? =
    channel?.now?.recording?.takeIf { it.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording || it.state == LiveRecordingMark.State.LiveRecordingMarkStateWaiting }

/** The label of the button of a line or the live picture: record, end (running), call off (waiting), or open. */
@Composable
private fun recordLabel(channel: LiveChannel, mark: LiveRecordingMark?): String = when {
    mark == null -> stringResource(R.string.liveTv_recordings_row_record, channel.name)
    mark.canEdit != true -> stringResource(R.string.liveTv_recordings_row_open, channel.name)
    mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording -> stringResource(R.string.liveTv_recordings_row_stop, channel.name)
    else -> stringResource(R.string.liveTv_recordings_row_cancel, channel.name)
}

/**
 * «Aufnehmen» after the star of a channel line (E-M4, 14.2): without a recording of the running
 * programme «<Sender> aufnehmen»; while the account records it or it waits, with a word and the
 * accent, «Aufnahme beenden» or «Aufnahme absagen» (both after the question) where the server says
 * `canEdit`, else «Aufnahme öffnen». Without a page to open ([canOpen] false) a mark the profile may
 * not change shows no button (no button without effect).
 */
@Composable
internal fun RecordButton(channel: LiveChannel, canOpen: Boolean, onRecord: (LiveChannel) -> Unit) {
    val c = SlouchcatTheme.colors
    val mark = rowMark(channel)
    val stoppable = mark?.canEdit == true
    if (mark != null && !stoppable && !canOpen) return
    val label = recordLabel(channel, mark)
    SlouchcatIconButton(
        rowButtonIcon(mark),
        label,
        onClick = { onRecord(channel) },
        tint = if (mark != null) c.danger else c.tx3,
        modifier = Modifier.testTag(LiveTvListKeys.record(channel.id)),
    )
}

/**
 * The words kept for the next «Stopped» after [message]: only that message uses them up; another
 * message in between (a recording ordered meanwhile) leaves them (N-6 of the review of 7b).
 */
internal fun stopWordsAfter(message: RecordingActionMessage, words: Int?): Int? = if (message == RecordingActionMessage.Stopped) null else words

/** The sign of the button of a line: ✕ where it ends or calls off the recording, like the guide and the details (H2 of the design review of 7b); else the record sign. */
internal fun rowButtonIcon(mark: LiveRecordingMark?): SlouchcatIcon = if (mark?.canEdit == true) SlouchcatIcon.Close else SlouchcatIcon.Record

/**
 * «Aufnehmen» in the frame of the live picture (B5, 14.5): hochkant a round button at the end of the
 * top row, quer a tool [tool] beside «Programmführer». It asks the same as the button of the line
 * ([LiveTvRecordings.onRecord]): the sheet «Aufnehmen» for the programme now, «Aufnahme beenden»
 * after the question where the server says `canEdit`, else «Aufnahme öffnen»; nothing where it
 * could open nothing.
 */
@Composable
internal fun RecordAction(channel: LiveChannel, recordings: LiveTvRecordings, tool: Boolean) {
    val c = SlouchcatTheme.colors
    val mark = rowMark(channel)
    val stoppable = mark?.canEdit == true
    if (mark != null && !stoppable && recordings.onAll == null && recordings.onOpenMark == null) return
    val label = recordLabel(channel, mark)
    if (tool) {
        val word = when {
            mark == null -> R.string.liveTv_recordings_choice_record
            !stoppable -> R.string.liveTv_recordings_choice_open
            mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording -> R.string.liveTv_recordings_choice_stop
            else -> R.string.liveTv_recordings_choice_cancel
        }
        Box(Modifier.testTag(LiveTvKeys.RECORD).semantics(mergeDescendants = true) { contentDescription = label }) {
            Tool(SlouchcatIcon.Record, stringResource(word), on = mark != null) { recordings.onRecord(channel) }
        }
    } else {
        SlouchcatIconButton(SlouchcatIcon.Record, label, onClick = { recordings.onRecord(channel) }, tint = if (mark != null) c.danger else c.tx, modifier = Modifier.testTag(LiveTvKeys.RECORD))
    }
}

/** «● Aufnahme» beside «LIVE» while the account records the programme now (B5, 14.5); the screen reader reads its word. */
@Composable
internal fun RecordingLiveMark(channel: LiveChannel?) {
    if (channel?.now?.recording?.state != LiveRecordingMark.State.LiveRecordingMarkStateRecording) return
    Badge(stringResource(R.string.liveTv_recordings_player_liveMark), tone = BadgeTone.Accent, icon = SlouchcatIcon.Record, modifier = Modifier.testTag(LiveTvKeys.RECORDING_MARK))
}

/**
 * The recordings of «Fernsehen» (concept 32, 14.2, 14.5, 14.8): the area's view model in the page
 * (one per session epoch, read again when the page comes back, L-2), the orders of the button
 * «Aufnehmen» and the sheets; each answer shows as a message and reads the marks of the list
 * again ([onChanged]). [openRecordings]: the page «Aufnahmen» at a tab, `null` without it;
 * [openMark]: the details of a marked recording by its id, [openRecording]: a card of the area
 * (its details or its series, B4); [play]: the player of a recording (B5); `null` without them.
 * `null` while the profile has no recordings (no folder, no right): the page stays as before (E-M9).
 */
@Composable
internal fun liveTvRecordings(
    session: SessionManager,
    repository: RecordingsRepository,
    notices: ShellNotices,
    logo: (LiveChannel) -> Any?,
    openRecordings: ((RecordingsTab) -> Unit)?,
    onChanged: () -> Unit,
    openMark: ((String) -> Unit)? = null,
    openRecording: ((LiveRecording) -> Unit)? = null,
    play: ((LiveRecording, Boolean) -> Unit)? = null,
): LiveTvRecordings? {
    val epoch by session.epoch.collectAsStateWithLifecycle()
    val area = viewModel(key = "$AREA-$epoch") { RecordingsViewModel(session, repository) }
    val actions = viewModel(key = "$ACTIONS-$epoch") { RecordingActionsViewModel(session, repository) }
    val state by area.state.collectAsStateWithLifecycle()
    val busy by actions.busy.collectAsStateWithLifecycle()
    val context = LocalContext.current
    var sheet by remember { mutableStateOf<RecordingSheet?>(null) }
    var target by remember { mutableStateOf<RecordTarget?>(null) }
    var stopping by remember { mutableStateOf<Pair<LiveRecordingMark, String>?>(null) }
    // The words of the next «Stopped»: ended, called off, the planning removed (W-B of the review of 7b).
    var stopWords by remember { mutableStateOf<Int?>(null) }
    // What the next message names: the title ordered or the kind of what was called off.
    var ordered by remember { mutableStateOf<RecordTarget?>(null) }
    val host = recordingsHost(area, notices, onChanged)
    LaunchedEffect(actions) {
        actions.messages.collect { message ->
            val title = ordered?.title ?: ordered?.channelName.orEmpty()
            when (message) {
                is RecordingActionMessage.Recorded -> when {
                    message.hidden -> notices.show(R.string.liveTv_recordings_done_hidden)
                    ordered?.running == false -> notices.show(R.string.liveTv_recordings_done_planned, title)
                    else -> notices.show(R.string.liveTv_recordings_done_started, title)
                }
                is RecordingActionMessage.SeriesRecorded ->
                    if (message.withRunning) notices.show(R.string.liveTv_recordings_done_series) else notices.show(R.string.liveTv_recordings_done_rule, title)
                is RecordingActionMessage.SeriesWithoutRunning -> notices.show(R.string.liveTv_recordings_done_seriesHalf, context.getString(recordingErrorRes(message.code)))
                RecordingActionMessage.Stopped -> notices.show(stopWords ?: R.string.liveTv_recordings_done_stopped)
                RecordingActionMessage.RuleDeleted -> notices.show(R.string.liveTv_recordings_done_ruleDeleted)
                RecordingActionMessage.Deleted -> notices.show(R.string.liveTv_recordings_done_deleted)
                is RecordingActionMessage.Failed -> notices.show(recordingErrorRes(message.code))
            }
            target = null
            stopWords = stopWordsAfter(message, stopWords)
            area.onResume()
            onChanged()
        }
    }
    val fromStart: ((LiveRecording) -> Unit)? = play?.let { start -> { recording -> start(recording, true) } }
    val events = remember(area) {
        object : RecordingEvents {
            override fun onStop(recording: LiveRecording) = host.stop(recording)

            override fun onDeleteRule(rule: LiveRecordingRule) = area.onDeleteRule(rule)

            override val open: ((LiveRecording) -> Unit)? = openRecording

            // «Von Beginn ansehen» of a running card (B5).
            override val play: ((LiveRecording) -> Unit)? = fromStart
        }
    }
    RecordingSheetHost(sheet, events, onClose = { sheet = null })
    target?.let { shown ->
        RecordSheet(
            shown,
            quotaReached = (state.storage as? Loadable.Ready)?.value?.level == LiveRecordingLevel.LiveRecordingLevelReached,
            busy = busy,
            onRecord = { choice ->
                ordered = shown
                val start = shown.start
                when {
                    choice is RecordChoice.Length -> actions.onRecordNow(shown.channelId, choice.minutes)
                    choice == RecordChoice.Series && start != null -> actions.onRecordSeries(shown.channelId, start, withRunning = shown.running)
                    shown.running || start == null -> actions.onRecordNow(shown.channelId)
                    else -> actions.onRecord(shown.channelId, start)
                }
            },
            onDismiss = { target = null },
        )
    }
    val stop: (LiveRecordingMark, Int) -> Unit = { mark, words ->
        stopWords = words
        actions.onStop(mark.id)
    }
    stopping?.let { (mark, title) ->
        // A running one is ended, a waiting one called off (web `RecordButton`); both after the question.
        if (mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording) {
            Question(
                stringResource(R.string.liveTv_recordings_stop_title),
                stringResource(R.string.liveTv_recordings_stop_body, title),
                stringResource(R.string.liveTv_recordings_stop_confirm),
                onConfirm = { stop(mark, stopOutcome(running = true, rule = false, removed = false)) },
                onClose = { stopping = null },
            )
        } else {
            Question(
                stringResource(R.string.liveTv_recordings_stop_cancelTitle),
                stringResource(R.string.liveTv_recordings_stop_cancelBody, title),
                stringResource(R.string.liveTv_recordings_stop_cancelConfirm),
                onConfirm = { stop(mark, stopOutcome(running = false, rule = false, removed = false)) },
                onClose = { stopping = null },
            )
        }
    }
    return LiveTvRecordings(
        state = state,
        images = area.images,
        events = events,
        onAll = openRecordings,
        onSheet = { sheet = it },
        onRecord = { channel ->
            val mark = rowMark(channel)
            val now = channel.now
            when {
                mark == null -> target = RecordTarget(channel.id, channel.name, logo(channel), now?.title, now?.start, now?.end, running = true)
                mark.canEdit == true -> stopping = mark to (now?.title ?: channel.name)
                openMark != null -> openMark(mark.id)
                else -> openRecordings?.invoke(if (mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording) RecordingsTab.Running else RecordingsTab.Upcoming)
            }
        },
        onRetry = area::retry,
        onRecordProgramme = { channel, programme, running ->
            // Without a programme always an instant recording (W-C of the review of 7b).
            target = RecordTarget(channel.id, channel.name, logo(channel), programme?.title, programme?.start, programme?.end, running = running || programme == null)
        },
        onStopMark = { mark, title, rule ->
            // A planned or waiting one goes without a further question (14.6), a running one asks.
            if (mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording) stopping = mark to title else stop(mark, stopOutcome(running = false, rule = rule, removed = true))
        },
        onOpenMark = openMark,
    )
}

/** A message of [RecordingsViewModel] as a notice of the shell; [called] the recording called off last. */
internal fun showRecordingsMessage(notices: ShellNotices, message: RecordingsMessage, called: LiveRecording?) {
    when (message) {
        RecordingsMessage.Stopped -> notices.show(stoppedText(called))
        RecordingsMessage.Deleted -> notices.show(R.string.liveTv_recordings_done_deleted)
        RecordingsMessage.RuleDeleted -> notices.show(R.string.liveTv_recordings_done_ruleDeleted)
        is RecordingsMessage.Failed -> notices.show(recordingErrorRes(message.code))
    }
}

/** The message after a call-off: a running recording ended, a planned episode of a series off the plan, or a planned one removed. */
internal fun stoppedText(recording: LiveRecording?): Int = stopOutcome(
    running = recording?.state == LiveRecordingState.LiveRecordingStateRecording,
    rule = recording?.kind == LiveRecordingKind.LiveRecordingKindSeries,
    removed = true,
)

/**
 * The words after a stop (web `stopOutcomeText`): [running] ended; else an episode a series [rule]
 * covers off the plan; else the planning [removed] (14.4, without a question) or called off.
 */
internal fun stopOutcome(running: Boolean, rule: Boolean, removed: Boolean): Int = when {
    running -> R.string.liveTv_recordings_done_stopped
    rule -> R.string.liveTv_recordings_done_cancelledRule
    removed -> R.string.liveTv_recordings_done_removed
    else -> R.string.liveTv_recordings_done_cancelled
}

private const val AREA = "livetv-recordings"
private const val ACTIONS = "livetv-recording-actions"

/** The tab of a [com.slouchcat.app.mobile.browse.RecordingsRoute] (`library`, `running`, `upcoming`, `rules`). */
internal fun recordingsTab(key: String?): RecordingsTab = RecordingsTab.entries.firstOrNull { it.name.lowercase() == key } ?: RecordingsTab.Library

/** The key of [tab] in a [com.slouchcat.app.mobile.browse.RecordingsRoute]. */
internal fun recordingsTabKey(tab: RecordingsTab): String = tab.name.lowercase()

/** What [recordingsHost] keeps for a [RecordingsViewModel]: [stop] remembers what was called off, so the message can name it. */
@Stable
internal class RecordingsHost(private val vm: RecordingsViewModel) {
    internal var called by mutableStateOf<LiveRecording?>(null)

    fun stop(recording: LiveRecording) {
        called = recording
        vm.onStop(recording)
    }
}

/**
 * The part the area under the channels and the page «Aufnahmen» share (H-h of the review of 7b): the
 * view model reads again when the page comes back (the marks may have changed), and its messages are
 * shown with the recording called off; [onChanged] after each.
 */
@Composable
internal fun recordingsHost(vm: RecordingsViewModel, notices: ShellNotices, onChanged: () -> Unit = {}): RecordingsHost {
    val host = remember(vm) { RecordingsHost(vm) }
    var started by remember { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_START) {
        if (started) vm.onResume()
        started = true
    }
    LaunchedEffect(vm) {
        vm.messages.collect { message ->
            showRecordingsMessage(notices, message, host.called)
            onChanged()
        }
    }
    return host
}
