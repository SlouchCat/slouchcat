package com.slouchcat.app.tv.recordings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalResources
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import com.slouchcat.app.tv.TvGraph
import com.slouchcat.app.tv.browse.RecordingMatchRoute
import com.slouchcat.app.tv.browse.RecordingPlayerRoute
import com.slouchcat.app.tv.browse.RecordingRoute
import com.slouchcat.app.tv.browse.RecordingSeriesRoute
import com.slouchcat.app.tv.shell.TvNavigator
import com.slouchcat.app.tv.ui.LocalOpenedByHeldOk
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
import com.slouchcat.core.browse.recordings.seriesWithoutRunningRes
import com.slouchcat.core.browse.recordings.recordingPlayTarget
import com.slouchcat.core.browse.recordings.recordingTitle
import com.slouchcat.core.browse.recordings.stopOutcome
import com.slouchcat.core.browse.recordings.stopWordsAfter
import com.slouchcat.core.browse.recordings.stoppedText
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.media.data.RecordingFilter
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.OffsetDateTime

/** What lies over a page of the recordings: a menu or a question (14.5 to 14.9). */
internal sealed interface RecordingOverlay {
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
 * The recordings of a TV page (concept 32, package 7 step C): the area's state ([state], the
 * server's; [available] only with the TV right and a folder, L-2, E-M9), the images, and what the
 * page may ask: [record] opens «Aufnehmen», [stopMark] ends or calls off the recording of a mark
 * (after the question, the guide's planned ones without), [open] the menu of a recording, [openRule]
 * the menu of a rule, [retry] reads everything again. Which programme may be recorded and which
 * mark a profile may change is the server's (`canEdit`, rule 12).
 */
@Stable
internal class TvRecordings internal constructor(
    val state: RecordingsUiState,
    val images: ServerImages?,
    private val show: (RecordingOverlay, Boolean) -> Unit,
    private val stop: (LiveRecordingMark, Int) -> Unit,
    val retry: () -> Unit,
    /** The kind of «Fertig» (E-M3; filter chips of the page «Aufnahmen»). */
    val filter: (RecordingFilter) -> Unit = {},
    /** The next page of a list (the end of a row came into view). */
    val more: (RecordingsTab) -> Unit = {},
    /** «Erneut versuchen» of one list: only that list again (H-9 of the review of 7c). */
    val retryRow: (RecordingsTab) -> Unit = { retry() },
    /** The details of a recording by its id (step C4); `null` while that page is not registered. */
    val openRecording: ((String) -> Unit)? = null,
    /** The page of a recorded series by its key (step C4); `null` while that page is not registered. */
    val openSeries: ((String) -> Unit)? = null,
    /** A menu or a question of the recordings is on screen (the list over the picture steps aside for it, step C6). */
    val overlayOpen: Boolean = false,
    /** The player of a recording ([Boolean]: from its start), step C6; `null` while it is not registered. */
    val play: ((LiveRecording, Boolean) -> Unit)? = null,
) {
    /** The profile has recordings (L-2): the area, the buttons and the marks are there. */
    val available: Boolean get() = state.available

    /**
     * The storage did not answer (offline, an error of the server), so whether there are recordings
     * is not known: the area says so with «Erneut versuchen» instead of vanishing (H-10 of the review
     * of 7c). Not for a profile without the right (404): that one has no area at all.
     */
    val failed: Boolean get() = (state.storage as? Loadable.Failed)?.error.let { it != null && it != LoadError.NotFound && it != LoadError.NotAllowed }

    /** The quota of the account is reached (E-M5: planning warns, an instant recording is refused by the server). */
    val quotaReached: Boolean get() = (state.storage as? Loadable.Ready)?.value?.level == LiveRecordingLevel.LiveRecordingLevelReached

    fun record(target: RecordTarget) = show(RecordingOverlay.Record(target), false)

    /**
     * A mark the profile may change ([LiveRecordingMark.canEdit]): a running one is ended after the
     * question, a waiting one of a channel line called off after the question ([ask]); a planned or
     * waiting one of the guide goes without a further question (14.6; [rule]: an episode a series
     * rule covers).
     */
    fun stopMark(mark: LiveRecordingMark, title: String, ask: Boolean, rule: Boolean = false) {
        val running = mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording
        if (running || ask) show(RecordingOverlay.StopMark(mark, title), false) else stop(mark, stopOutcome(running = false, rule = rule, removed = true))
    }

    /**
     * OK on a recording of a list (E-M21, mockup `#tv/aufnahmen`): a finished one opens its page
     * (a group of a series the series, [recordingTarget]); a running, planned or waiting one its menu.
     */
    fun open(recording: LiveRecording) {
        val finished = recording.state !in OPEN
        val series = recording.seriesKey?.takeIf { isSeriesCard(recording) }
        val target = recordingPlayTarget(recording)
        when {
            finished && series != null && openSeries != null -> openSeries(series)
            finished && series == null && openRecording != null -> openRecording(recording.id)
            // A running one plays (mockup `#tv/weiche-live-aufnehmen~a`: OK on the tile «Läuft»).
            recording.state == LiveRecordingState.LiveRecordingStateRecording && play != null && target != null -> play(recording, target.fromStart)
            else -> menu(recording)
        }
    }

    /** The menu of a recording of a list (the menu key, OK held: [held]): running, planned or waiting, or finished. */
    fun menu(recording: LiveRecording, held: Boolean = false) = show(
        when (recording.state) {
            LiveRecordingState.LiveRecordingStateRecording -> RecordingOverlay.Running(recording)
            LiveRecordingState.LiveRecordingStatePlanned, LiveRecordingState.LiveRecordingStateWaiting -> RecordingOverlay.Planned(recording)
            else -> RecordingOverlay.Finished(recording)
        },
        held,
    )

    /** OK on a rule: the page of its series when it has one, else its menu. */
    fun openRule(rule: LiveRecordingRule) {
        val key = rule.seriesKey
        if (key != null && openSeries != null) openSeries(key) else ruleMenu(rule)
    }

    /** The menu of a rule (the menu key, OK held: [held]). */
    fun ruleMenu(rule: LiveRecordingRule, held: Boolean = false) = show(RecordingOverlay.Rule(rule), held)

    private companion object {
        val OPEN = setOf(LiveRecordingState.LiveRecordingStatePlanned, LiveRecordingState.LiveRecordingStateWaiting, LiveRecordingState.LiveRecordingStateRecording)
    }
}

/**
 * The view models of the recordings of a page, one per session epoch in [owner] (the page
 * «Fernsehen» shares them with the live picture above it), read again when the page comes back;
 * the menus and questions they open; each answer as a toast, then [onChanged] (the marks of the page
 * read again). [onClosed]: a menu or question closed (the page puts its focus back). [now]: the clock
 * an order is checked against when it is sent, not when its menu opened.
 */
@Composable
internal fun rememberTvRecordings(
    graph: TvGraph,
    owner: ViewModelStoreOwner,
    onChanged: () -> Unit = {},
    onClosed: () -> Unit = {},
    navigator: TvNavigator? = null,
    now: () -> Instant = Instant::now,
): TvRecordings {
    val epoch by graph.session.epoch.collectAsStateWithLifecycle()
    val area = viewModel(owner, key = "$AREA-$epoch") { RecordingsViewModel(graph.session, graph.media.recordings) }
    val actions = viewModel(owner, key = "$ACTIONS-$epoch") { RecordingActionsViewModel(graph.session, graph.media.recordings) }
    val state by area.state.collectAsStateWithLifecycle()
    val busy by actions.busy.collectAsStateWithLifecycle()
    val resources = LocalResources.current
    var overlay by remember { mutableStateOf<RecordingOverlay?>(null) }
    // The menu shown was opened by OK held: it swallows that OK until it is let go.
    var held by remember { mutableStateOf(false) }
    val openRecording = navigator?.takeIf { it.canOpen(RecordingRoute::class) }?.let { nav -> { id: String -> nav.navigate(RecordingRoute(id)) } }
    val openSeries = navigator?.takeIf { it.canOpen(RecordingSeriesRoute::class) }?.let { nav -> { key: String -> nav.navigate(RecordingSeriesRoute(key)) } }
    val match = navigator?.takeIf { it.canOpen(RecordingMatchRoute::class) }?.let { nav -> { id: String -> nav.navigate(RecordingMatchRoute(id)) } }
    val play = navigator?.takeIf { it.canOpen(RecordingPlayerRoute::class) }?.let { nav -> { recording: LiveRecording, fromStart: Boolean -> nav.navigate(RecordingPlayerRoute(recording.id, fromStart)) } }
    // The words of the next «Stopped»: ended, called off, the planning removed (W-B of the review of 7b).
    var stopWords by remember { mutableStateOf<Int?>(null) }
    // What the next message names: the title ordered.
    var ordered by remember { mutableStateOf<RecordTarget?>(null) }
    // The recording of a list called off last: its message names what it was.
    var called by remember { mutableStateOf<LiveRecording?>(null) }
    // Saved with the page's entry: back on the page (from «Aufnahmen», the details, the background)
    // the area and the marks of the page are read again (W-1 of the review of 7c).
    var started by rememberSaveable { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_START) {
        if (started) {
            area.onResume()
            onChanged()
        }
        started = true
    }
    LaunchedEffect(actions) {
        actions.messages.collect { message ->
            val title = ordered?.title ?: ordered?.channelName.orEmpty()
            when (message) {
                is RecordingActionMessage.Recorded -> when {
                    message.hidden -> graph.toasts.show(R.string.liveTv_recordings_done_hidden)
                    message.planned -> graph.toasts.show(R.string.liveTv_recordings_done_planned, title)
                    else -> graph.toasts.show(R.string.liveTv_recordings_done_started, title)
                }
                is RecordingActionMessage.SeriesRecorded ->
                    if (message.withRunning) graph.toasts.show(R.string.liveTv_recordings_done_series) else graph.toasts.show(R.string.liveTv_recordings_done_rule, title)
                is RecordingActionMessage.SeriesWithoutRunning -> graph.toasts.show(R.string.liveTv_recordings_done_seriesHalf, resources.getString(seriesWithoutRunningRes(message)))
                RecordingActionMessage.Over -> graph.toasts.show(R.string.liveTv_recordings_choice_ended)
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
    // «Abspielen» of a menu: the menu goes, the player comes (step C6).
    val playOf: (LiveRecording) -> ((Boolean) -> Unit)? = { recording -> play?.let { open -> { fromStart: Boolean -> close(); open(recording, fromStart) } } }
    // A step from one menu to its question keeps the page's focus where it is until the question closes.
    val next: (RecordingOverlay) -> Unit = {
        held = false
        overlay = it
    }
    // «Aufnahme öffnen» of a menu: the menu closes, the page opens.
    val openOf: (LiveRecording) -> (() -> Unit)? = { recording -> openRecording?.let { open -> { close(); open(recording.id) } } }
    val stopMark: (LiveRecordingMark, Int) -> Unit = { mark, words ->
        stopWords = words
        actions.onStop(mark.id)
    }
    CompositionLocalProvider(LocalOpenedByHeldOk provides held) {
    when (val shown = overlay) {
        null -> Unit
        is RecordingOverlay.Record -> RecordMenu(
            shown.target,
            quotaReached = (state.storage as? Loadable.Ready)?.value?.level == LiveRecordingLevel.LiveRecordingLevelReached,
            busy = busy,
            onRecord = { choice ->
                // Whether it has begun under the open menu is the server's to say (M-1 of the review of the
                // TV's guide): what was still to come is ordered by its start.
                val target = shown.target
                ordered = target
                val start = target.start
                val end = target.end
                when {
                    // The programme ended under the open menu: an order from now on would record what follows (R-2 of the review of the guide).
                    end != null && end.toInstant() <= now() -> {
                        close()
                        graph.toasts.show(R.string.liveTv_recordings_choice_ended)
                    }
                    choice is RecordChoice.Length -> actions.onRecordNow(target.channelId, choice.minutes)
                    choice == RecordChoice.Series && start != null -> actions.onRecordSeries(target.channelId, start, end, target.running, now)
                    start == null -> actions.onRecordNow(target.channelId)
                    // A running programme from now, by its start: the server records that one and no other.
                    target.running -> actions.onRecordRunning(target.channelId, start, end, now)
                    else -> actions.onRecord(target.channelId, start, end, now)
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
            onOpen = openOf(shown.recording),
            onRemove = {
                called = shown.recording
                area.onStop(shown.recording)
            },
            onDismiss = close,
        )
        is RecordingOverlay.Running -> RunningMenu(
            shown.recording,
            OffsetDateTime.now(),
            onOpen = openOf(shown.recording),
            onStop = { next(RecordingOverlay.Stop(shown.recording)) },
            onDismiss = close,
            onPlay = playOf(shown.recording),
        )
        is RecordingOverlay.Stop -> StopQuestion(
            running = true,
            recordingTitle(shown.recording),
            onConfirm = {
                called = shown.recording
                area.onStop(shown.recording)
            },
            onDismiss = close,
        )
        is RecordingOverlay.Rule -> RuleMenu(
            shown.rule,
            onSeries = shown.rule.seriesKey?.let { key -> openSeries?.let { open -> { close(); open(key) } } },
            onDelete = { next(RecordingOverlay.DeleteRule(shown.rule)) },
            onDismiss = close,
        )
        is RecordingOverlay.DeleteRule -> DeleteRuleQuestion(shown.rule, onConfirm = { area.onDeleteRule(shown.rule) }, onDismiss = close)
        is RecordingOverlay.Finished -> {
            val recording = shown.recording
            val series = recording.seriesKey?.takeIf { isSeriesCard(recording) }
            FinishedMenu(
                recording,
                onOpen = if (series != null) openSeries?.let { open -> { close(); open(series) } } else openOf(recording),
                onDelete = { next(RecordingOverlay.Delete(recording)) },
                onDismiss = close,
                // A series card plays nothing of its own: its episodes do.
                onPlay = if (series != null) null else playOf(recording),
                // Its match is corrected per episode (E-M6), not for a whole series card.
                onMatch = if (series != null) null else match?.let { open -> { close(); open(recording.id) } },
            )
        }
        is RecordingOverlay.Delete -> DeleteQuestion(shown.recording, onConfirm = { area.onDelete(shown.recording) }, onDismiss = close)
    }
    }
    return TvRecordings(
        state,
        area.images,
        show = { shown, byHold ->
            held = byHold
            overlay = shown
        },
        stop = stopMark,
        retry = area::retry,
        filter = area::onFilter,
        more = area::onMore,
        retryRow = area::retry,
        openRecording = openRecording,
        openSeries = openSeries,
        overlayOpen = overlay != null,
        play = play,
    )
}

private const val AREA = "tv-recordings"
private const val ACTIONS = "tv-recording-actions"
