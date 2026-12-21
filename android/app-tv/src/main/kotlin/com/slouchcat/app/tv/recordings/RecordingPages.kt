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
import com.slouchcat.app.tv.browse.RecordingPlayerRoute
import com.slouchcat.app.tv.browse.RecordingRoute
import com.slouchcat.app.tv.browse.RecordingSeriesRoute
import com.slouchcat.app.tv.shell.TvScope
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.browse.recordings.RecordingActionMessage
import com.slouchcat.core.browse.recordings.RecordingActionsViewModel
import com.slouchcat.core.browse.recordings.RecordingMessage
import com.slouchcat.core.browse.recordings.RecordingSeriesViewModel
import com.slouchcat.core.browse.recordings.RecordingViewModel
import com.slouchcat.core.browse.recordings.recordingErrorRes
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
        ),
        events = remember(vm, actions) {
            object : RecordingSeriesEvents {
                override fun onRetry() = vm.retry()

                override fun onMore() = vm.onMore()

                override fun onStop(recording: LiveRecording) {
                    stopWords = stoppedText(recording)
                    actions.onStop(recording.id)
                }

                override fun onDelete(recording: LiveRecording) {
                    deletingLast = vm.state.value.shown.let { it.size == 1 && it.single().id == recording.id } && !vm.state.value.episodes.hasMore
                    actions.onDelete(recording.id)
                }
            }
        },
        gone = gone,
    )
}

private const val DETAIL = "tv-recording-detail"
private const val SERIES = "tv-recording-series"
private const val SERIES_ACTIONS = "tv-recording-series-actions"
