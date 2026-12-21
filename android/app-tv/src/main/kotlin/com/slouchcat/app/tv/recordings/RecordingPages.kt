package com.slouchcat.app.tv.recordings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import androidx.navigation.toRoute
import com.slouchcat.app.tv.browse.RecordingMatchRoute
import com.slouchcat.app.tv.browse.RecordingPlayerRoute
import com.slouchcat.app.tv.browse.RecordingRoute
import com.slouchcat.app.tv.browse.RecordingSeriesRoute
import com.slouchcat.app.tv.search.rememberVoiceInput
import com.slouchcat.app.tv.shell.TvScope
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.browse.recordings.MatchChoice
import com.slouchcat.core.browse.recordings.RecordingActionMessage
import com.slouchcat.core.browse.recordings.RecordingActionsViewModel
import com.slouchcat.core.browse.recordings.RecordingMatchMessage
import com.slouchcat.core.browse.recordings.RecordingMatchUiState
import com.slouchcat.core.browse.recordings.RecordingMatchViewModel
import com.slouchcat.core.browse.recordings.RecordingMessage
import com.slouchcat.core.browse.recordings.RecordingSeriesViewModel
import com.slouchcat.core.browse.recordings.RecordingViewModel
import com.slouchcat.core.browse.recordings.recordingEpisode
import com.slouchcat.core.browse.recordings.recordingErrorRes
import com.slouchcat.core.browse.recordings.recordingSeason
import com.slouchcat.core.browse.recordings.stoppedText
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R

/**
 * The pages of one recording and of a recorded series (concept 32, step C4), registered by the
 * feature of «Fernsehen»: each in the frame of the shell, with «Aufnahmen» marked in the rail.
 */
internal fun NavGraphBuilder.recordingPages(app: TvScope) {
    composable<RecordingRoute> { entry -> RecordingDetailPage(app, entry.toRoute<RecordingRoute>().id) }
    composable<RecordingSeriesRoute> { entry -> RecordingSeriesPage(app, entry.toRoute<RecordingSeriesRoute>().key) }
    composable<RecordingMatchRoute> { entry -> RecordingMatchPage(app, entry.toRoute<RecordingMatchRoute>().id) }
}

/**
 * The details of the recording [id]: its view model per session epoch, read again when the page
 * comes back (without losing a running one to a passing failure); a deleted recording leaves the page.
 */
@Composable
private fun RecordingDetailPage(app: TvScope, id: String) {
    val graph = app.graph
    val navigator = app.navigator
    val epoch by graph.session.epoch.collectAsStateWithLifecycle()
    val vm = viewModel(key = "$DETAIL-$id-$epoch") { RecordingViewModel(graph.session, graph.media.recordings, id) }
    val state by vm.state.collectAsStateWithLifecycle()
    var started by rememberSaveable { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_START) {
        if (started) vm.onResume()
        started = true
    }
    // What «Stopped» names: a running one ended, a planned episode of a rule off the plan, a planned one removed.
    var stopWords by remember { mutableIntStateOf(R.string.liveTv_recordings_done_stopped) }
    LaunchedEffect(vm) {
        vm.messages.collect { message ->
            when (message) {
                RecordingMessage.Stopped -> graph.toasts.show(stopWords)
                RecordingMessage.Deleted -> {
                    graph.toasts.show(R.string.liveTv_recordings_done_deleted)
                    navigator.back()
                }
                is RecordingMessage.Failed -> graph.toasts.show(recordingErrorRes(message.code))
            }
        }
    }
    val recording = (state.recording as? Loadable.Ready)?.value
    RecordingDetailScreen(
        state = state,
        images = vm.images,
        links = RecordingDetailLinks(
            back = { navigator.back() },
            play = navigator.takeIf { it.canOpen(RecordingPlayerRoute::class) }?.let { nav -> { fromStart: Boolean -> nav.navigate(RecordingPlayerRoute(id, fromStart)) } },
            // Back to the series when it is the page below, no second copy of it.
            series = recording?.seriesKey?.takeIf { navigator.canOpen(RecordingSeriesRoute::class) }?.let { key -> { navigator.navigate(RecordingSeriesRoute(key)) } },
            // Only with `canEdit` (rule 12: the server says so); the page itself shows it only on an ended one.
            match = navigator.takeIf { state.canEdit && it.canOpen(RecordingMatchRoute::class) }?.let { nav -> { nav.navigate(RecordingMatchRoute(id)) } },
        ),
        events = remember(vm) {
            object : RecordingDetailEvents {
                override fun onRetry() = vm.retry()

                override fun onStop() {
                    stopWords = stoppedText((vm.state.value.recording as? Loadable.Ready)?.value)
                    vm.onStop()
                }

                override fun onDelete() = vm.onDelete()
            }
        },
    )
}

/**
 * The recorded series [key]: its view model per session epoch, read again when the page comes back;
 * the actions of one episode (end, delete, E-M6) through the actions of the recordings, each answer
 * reads the series again.
 */
@Composable
private fun RecordingSeriesPage(app: TvScope, key: String) {
    val graph = app.graph
    val navigator = app.navigator
    val epoch by graph.session.epoch.collectAsStateWithLifecycle()
    val vm = viewModel(key = "$SERIES-$key-$epoch") { RecordingSeriesViewModel(graph.session, graph.media.recordings, key) }
    val actions = viewModel(key = "$SERIES_ACTIONS-$key-$epoch") { RecordingActionsViewModel(graph.session, graph.media.recordings) }
    val state by vm.state.collectAsStateWithLifecycle()
    var started by rememberSaveable { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_START) {
        if (started) vm.onResume()
        started = true
    }
    var stopWords by remember { mutableIntStateOf(R.string.liveTv_recordings_done_stopped) }
    var deletingLast by remember { mutableStateOf(false) }
    var gone by remember { mutableStateOf(false) }
    LaunchedEffect(actions) {
        actions.messages.collect { message ->
            when (message) {
                RecordingActionMessage.Stopped -> graph.toasts.show(stopWords)
                RecordingActionMessage.Deleted -> if (deletingLast) gone = true else graph.toasts.show(R.string.liveTv_recordings_done_deleted)
                // The rule of a series without episodes (W-3): nothing is left on the page, back to where it came from.
                RecordingActionMessage.RuleDeleted -> {
                    graph.toasts.show(R.string.liveTv_recordings_done_ruleDeleted)
                    if (vm.state.value.shown.isEmpty()) navigator.back()
                }
                is RecordingActionMessage.Failed -> graph.toasts.show(recordingErrorRes(message.code))
                else -> Unit
            }
            deletingLast = false
            vm.onResume()
        }
    }
    RecordingSeriesScreen(
        state = state,
        images = vm.images,
        links = RecordingSeriesLinks(
            back = { navigator.back() },
            open = navigator.takeIf { it.canOpen(RecordingRoute::class) }?.let { nav -> { recording: LiveRecording -> nav.navigate(RecordingRoute(recording.id)) } },
            play = navigator.takeIf { it.canOpen(RecordingPlayerRoute::class) }?.let { nav -> { recording: LiveRecording, fromStart: Boolean -> nav.navigate(RecordingPlayerRoute(recording.id, fromStart)) } },
            // The menu offers it only for an episode the profile may change (`canEdit`, rule 12; E-M6: this episode only).
            match = navigator.takeIf { it.canOpen(RecordingMatchRoute::class) }?.let { nav -> { recording: LiveRecording -> nav.navigate(RecordingMatchRoute(recording.id)) } },
        ),
        events = remember(vm, actions) {
            object : RecordingSeriesEvents {
                override fun onRetry() = vm.retry()

                override fun onMore() = vm.onMore()

                override fun onStop(recording: LiveRecording) {
                    stopWords = stoppedText(recording)
                    actions.onStop(recording.id)
                }

                override fun onDeleteRule(rule: LiveRecordingRule) = actions.onDeleteRule(rule.id)

                override fun onDelete(recording: LiveRecording) {
                    deletingLast = vm.state.value.shown.let { it.size == 1 && it.single().id == recording.id } && !vm.state.value.episodes.hasMore
                    actions.onDelete(recording.id)
                }
            }
        },
        gone = gone,
    )
}

/**
 * «Metadaten korrigieren» of the recording [id] (C7, E-M7): the recording read once per session
 * epoch; the view model of the correction once it is there, with its title as the first search and
 * the current match chosen once the hits are there (without one «Programmdaten behalten»), like the
 * sheet of the phone (`MatchHost`). Saved: a toast and back to where it came from, which reads the
 * recording again on its return. A failure stays on the page as a toast.
 */
@Composable
private fun RecordingMatchPage(app: TvScope, id: String) {
    val graph = app.graph
    val navigator = app.navigator
    val epoch by graph.session.epoch.collectAsStateWithLifecycle()
    val loader = viewModel(key = "$MATCH_RECORDING-$id-$epoch") { RecordingViewModel(graph.session, graph.media.recordings, id) }
    val loaded by loader.state.collectAsStateWithLifecycle()
    val recording = (loaded.recording as? Loadable.Ready)?.value
    val vm = recording?.let { shown ->
        viewModel(key = "$MATCH-$id-$epoch") {
            RecordingMatchViewModel(graph.session, graph.media.recordings, id, matchQuery(shown), recordingSeason(shown), recordingEpisode(shown))
        }
    }
    val state = vm?.state?.collectAsStateWithLifecycle()?.value ?: RecordingMatchUiState()
    if (vm != null && recording != null) {
        LaunchedEffect(vm) {
            val matched = matchedNow(recording)
            if (!matched && vm.state.value.choice == null) vm.onChoose(MatchChoice.Keep)
            if (vm.state.value.hits == null && vm.state.value.canSearch) vm.onSearch()
        }
        LaunchedEffect(vm, state.hits) {
            val hits = (state.hits as? Loadable.Ready)?.value ?: return@LaunchedEffect
            val metadata = recording.metadata
            if (matchedNow(recording) && vm.state.value.choice == null) {
                hits.firstOrNull { it.tmdbId == metadata?.tmdbId && it.media.value == metadata?.media?.value }?.let { vm.onChoose(MatchChoice.Hit(it)) }
            }
        }
        LaunchedEffect(vm) {
            vm.messages.collect { message ->
                when (message) {
                    is RecordingMatchMessage.Saved -> {
                        graph.toasts.show(if (message.matched) R.string.liveTv_recordings_match_done_matched else R.string.liveTv_recordings_match_done_unmatched)
                        navigator.back()
                    }
                    is RecordingMatchMessage.Failed -> graph.toasts.show(recordingErrorRes(message.code))
                }
            }
        }
    }
    val voice = rememberVoiceInput { said -> vm?.onQuery(said) }
    RecordingMatchScreen(
        recording = loaded.recording,
        state = state,
        voice = voice,
        onBack = { navigator.back() },
        events = remember(vm, loader) {
            object : RecordingMatchEvents {
                override fun onQuery(text: String) {
                    vm?.onQuery(text)
                }

                override fun onSearch() {
                    vm?.onSearch()
                }

                override fun onChoose(choice: MatchChoice) {
                    vm?.onChoose(choice)
                }

                override fun onSave() {
                    vm?.onSave()
                }

                override fun onRetry() = loader.retry()
            }
        },
    )
}

private const val DETAIL = "tv-recording-detail"
private const val MATCH = "tv-recording-match"
private const val MATCH_RECORDING = "tv-recording-match-recording"
private const val SERIES = "tv-recording-series"
private const val SERIES_ACTIONS = "tv-recording-series-actions"
