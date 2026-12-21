package com.slouchcat.app.mobile.livetv

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModelStore
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import com.slouchcat.app.mobile.browse.RecordingRoute
import com.slouchcat.app.mobile.browse.RecordingSeriesRoute
import com.slouchcat.app.mobile.common.ShellNotices
import com.slouchcat.app.mobile.recordings.MatchEvents
import com.slouchcat.app.mobile.recordings.MatchSheet
import com.slouchcat.app.mobile.recordings.RecordingDetailEvents
import com.slouchcat.app.mobile.recordings.RecordingLinks
import com.slouchcat.app.mobile.recordings.RecordingScreen
import com.slouchcat.app.mobile.recordings.RecordingSeriesEvents
import com.slouchcat.app.mobile.recordings.RecordingSeriesLinks
import com.slouchcat.app.mobile.recordings.RecordingSeriesScreen
import com.slouchcat.app.mobile.recordings.episodeName
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.browse.recordings.MatchChoice
import com.slouchcat.core.browse.recordings.RecordingActionMessage
import com.slouchcat.core.browse.recordings.RecordingActionsViewModel
import com.slouchcat.core.browse.recordings.RecordingMatchMessage
import com.slouchcat.core.browse.recordings.RecordingMatchViewModel
import com.slouchcat.core.browse.recordings.RecordingMessage
import com.slouchcat.core.browse.recordings.RecordingSeriesViewModel
import com.slouchcat.core.browse.recordings.RecordingViewModel
import com.slouchcat.core.browse.recordings.recordingEpisode
import com.slouchcat.core.browse.recordings.recordingErrorRes
import com.slouchcat.core.browse.recordings.recordingSeason
import com.slouchcat.core.browse.recordings.recordingTitle
import com.slouchcat.core.browse.recordings.stoppedText
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.RecordingsRepository
import com.slouchcat.core.session.SessionManager
import com.slouchcat.core.strings.R

/**
 * Where a recording opens (concept 32, 14.4 and 14.8): a group of a series on the page
 * «Aufnahmen» its series, every other its details.
 */
internal fun recordingRoute(recording: LiveRecording): Any {
    val key = recording.seriesKey
    return if (recording.kind == LiveRecordingKind.LiveRecordingKindSeries && recording.episodes != null && key != null) RecordingSeriesRoute(key) else RecordingRoute(recording.id)
}

/**
 * The page of the details of the recording [id] (B4): its view model per session epoch, read again
 * when the page comes back; a deleted recording leaves the page. [bar]: the targets of the bar of
 * «Fernsehen». [play]: the player (B5), `null` without it.
 */
@Composable
internal fun RecordingDetailPage(app: AppScope, repository: RecordingsRepository, id: String, bar: (LiveTvTarget) -> Unit, play: ((LiveRecording, Boolean) -> Unit)?) {
    val graph = app.graph
    val navigator = app.navigator
    val epoch by graph.session.epoch.collectAsStateWithLifecycle()
    val vm = viewModel(key = "$DETAIL-$id-$epoch") { RecordingViewModel(graph.session, repository, id) }
    val state by vm.state.collectAsStateWithLifecycle()
    var started by remember { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_START) {
        if (started) vm.onResume()
        started = true
    }
    // What the next message names: a running one ended, a planned episode of a rule off the plan,
    // another planned one removed (H-5 of the review of 7b, web `RecordingsPage`).
    var stopWords by remember { mutableIntStateOf(R.string.liveTv_recordings_done_stopped) }
    LaunchedEffect(vm) {
        vm.messages.collect { message ->
            when (message) {
                RecordingMessage.Stopped -> graph.notices.show(stopWords)
                RecordingMessage.Deleted -> {
                    graph.notices.show(R.string.liveTv_recordings_done_deleted)
                    navigator.back()
                }
                is RecordingMessage.Failed -> graph.notices.show(recordingErrorRes(message.code))
            }
        }
    }
    var matching by remember { mutableIntStateOf(0) }
    val recording = (state.recording as? Loadable.Ready)?.value
    RecordingScreen(
        state = state,
        images = vm.images,
        links = RecordingLinks(
            back = navigator::back,
            bar = bar,
            play = if (play != null && recording != null) ({ fromStart -> play(recording, fromStart) }) else null,
            // Back to the series when it is the page below, no second copy (H-8 of the review of 7b).
            series = recording?.seriesKey?.takeIf { navigator.canOpen(RecordingSeriesRoute::class) }?.let { key -> { navigator.navigateOrReturn(RecordingSeriesRoute(key)) } },
        ),
        events = remember(vm) {
            object : RecordingDetailEvents {
                override fun onRetry() = vm.retry()
                override fun onStop() {
                    stopWords = stoppedText((vm.state.value.recording as? Loadable.Ready)?.value)
                    vm.onStop()
                }
                override fun onDelete() = vm.onDelete()
                override fun onMatch() {
                    matching++
                }
            }
        },
    )
    if (matching > 0 && recording != null) {
        MatchHost(recording, graph.session, repository, graph.notices, onClose = { matching = 0 }, onSaved = { matching = 0; vm.onResume() })
    }
}

/**
 * The page of the recorded series [key] (B4): its view model per session epoch, read again when the
 * page comes back; the actions of one episode (end, delete, correct, E-M6) through the actions of the
 * recordings, each answer reads the series again.
 */
@Composable
internal fun RecordingSeriesPage(app: AppScope, repository: RecordingsRepository, key: String, bar: (LiveTvTarget) -> Unit, play: ((LiveRecording, Boolean) -> Unit)?) {
    val graph = app.graph
    val navigator = app.navigator
    val epoch by graph.session.epoch.collectAsStateWithLifecycle()
    val vm = viewModel(key = "$SERIES-$key-$epoch") { RecordingSeriesViewModel(graph.session, repository, key) }
    val actions = viewModel(key = "$SERIES_ACTIONS-$key-$epoch") { RecordingActionsViewModel(graph.session, repository) }
    val state by vm.state.collectAsStateWithLifecycle()
    var started by remember { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_START) {
        if (started) vm.onResume()
        started = true
    }
    // The words of the next «Stopped» (H-5); the deletion of the last episode shows «gelöscht» as the page (H-6).
    var stopWords by remember { mutableIntStateOf(R.string.liveTv_recordings_done_stopped) }
    var deletingLast by remember { mutableStateOf(false) }
    var gone by remember { mutableStateOf(false) }
    LaunchedEffect(actions) {
        actions.messages.collect { message ->
            when (message) {
                RecordingActionMessage.Stopped -> graph.notices.show(stopWords)
                RecordingActionMessage.Deleted -> if (deletingLast) gone = true else graph.notices.show(R.string.liveTv_recordings_done_deleted)
                is RecordingActionMessage.Failed -> graph.notices.show(recordingErrorRes(message.code))
                else -> Unit
            }
            deletingLast = false
            vm.onResume()
        }
    }
    var matching by remember { mutableStateOf<LiveRecording?>(null) }
    RecordingSeriesScreen(
        state = state,
        images = vm.images,
        links = RecordingSeriesLinks(
            back = navigator::back,
            bar = bar,
            open = { recording -> navigator.navigate(RecordingRoute(recording.id)) },
            play = play,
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
                override fun onMatch(recording: LiveRecording) {
                    matching = recording
                }
            }
        },
        gone = gone,
    )
    matching?.let { recording ->
        MatchHost(recording, graph.session, repository, graph.notices, onClose = { matching = null }, onSaved = { matching = null; vm.onResume() })
    }
}

/**
 * «Metadaten korrigieren» for [recording] (14.6, web `MatchRecordingDialog`): a fresh view model each
 * time it opens, owned by the sheet and cleared when it closes (H-9 of the review of 7b); the first search with the title once, the current match chosen once the
 * hits are there (without a match «Programmdaten behalten»). An episode keeps its season and episode
 * with a show and the sheet says it holds for this episode only (E-M6).
 */
@Composable
private fun MatchHost(recording: LiveRecording, session: SessionManager, repository: RecordingsRepository, notices: ShellNotices, onClose: () -> Unit, onSaved: () -> Unit) {
    val metadata = recording.metadata
    val matched = metadata != null && metadata.match != LiveRecordingMetadata.Match.LiveRecordingMatchManualNone && metadata.media != null && metadata.tmdbId != null
    val start = (recording.programme?.title ?: metadata?.title ?: "").trim()
    // Its own store while the sheet is there: closed, the view model goes (no old ones left in the page's store).
    val owner = remember(recording.id) { SheetViewModels() }
    DisposableEffect(owner) { onDispose { owner.viewModelStore.clear() } }
    val vm = viewModel(viewModelStoreOwner = owner) {
        RecordingMatchViewModel(session, repository, recording.id, start, recordingSeason(recording), recordingEpisode(recording))
    }
    val state by vm.state.collectAsStateWithLifecycle()
    LaunchedEffect(vm) {
        if (!matched) vm.onChoose(MatchChoice.Keep)
        if (start.length >= 2 && vm.state.value.hits == null) vm.onSearch()
    }
    LaunchedEffect(state.hits) {
        val hits = (state.hits as? Loadable.Ready)?.value ?: return@LaunchedEffect
        if (matched && state.choice == null) hits.firstOrNull { it.tmdbId == metadata?.tmdbId && it.media.value == metadata?.media?.value }?.let { vm.onChoose(MatchChoice.Hit(it)) }
    }
    LaunchedEffect(vm) {
        vm.messages.collect { message ->
            when (message) {
                is RecordingMatchMessage.Saved -> {
                    notices.show(if (message.matched) R.string.liveTv_recordings_match_done_matched else R.string.liveTv_recordings_match_done_unmatched)
                    onSaved()
                }
                is RecordingMatchMessage.Failed -> notices.show(recordingErrorRes(message.code))
            }
        }
    }
    val separator = stringResource(R.string.format_separator)
    val assigned = when {
        metadata?.match == LiveRecordingMetadata.Match.LiveRecordingMatchManualNone -> stringResource(R.string.liveTv_recordings_match_assignedRemoved)
        metadata?.title != null -> listOfNotNull(
            metadata.title,
            metadata.media?.let { media ->
                listOfNotNull(
                    metadata.year?.toString(),
                    stringResource(if (media == LiveRecordingMetadata.Media.LiveRecordingMediaShow) R.string.liveTv_recordings_detail_media_show else R.string.liveTv_recordings_detail_media_movie),
                ).joinToString(separator)
            },
        ).joinToString(separator)
        else -> stringResource(R.string.liveTv_recordings_match_assignedNone)
    }
    val episode = recording.seriesKey != null && recordingEpisode(recording) != null
    val close = onClose
    MatchSheet(
        state = state,
        what = if (episode) recordingTitle(recording) + separator + episodeName(recording) else recordingTitle(recording),
        assigned = assigned,
        episode = recording.seriesKey != null,
        removes = matched,
        events = remember(vm) {
            object : MatchEvents {
                override fun onQuery(text: String) = vm.onQuery(text)
                override fun onSearch() = vm.onSearch()
                override fun onChoose(choice: MatchChoice) = vm.onChoose(choice)
                override fun onSave() = vm.onSave()
                override fun onClose() = close()
            }
        },
    )
}

private const val DETAIL = "recording-detail"
private const val SERIES = "recording-series"
private const val SERIES_ACTIONS = "recording-series-actions"

/** The store of the view model of a sheet: lives as long as the sheet is shown. */
private class SheetViewModels : ViewModelStoreOwner {
    override val viewModelStore = ViewModelStore()
}
