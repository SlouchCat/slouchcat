package com.slouchcat.app.tv.player

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.app.tv.common.text
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.Quality
import com.slouchcat.core.api.generated.models.Track
import com.slouchcat.core.api.log.Log
import com.slouchcat.core.browse.recordings.recordingErrorRes
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.player.CapabilityRules
import com.slouchcat.core.player.DeviceFacts
import com.slouchcat.core.player.DeviceSettings
import com.slouchcat.core.player.LiveRecordingCalls
import com.slouchcat.core.player.LiveRecordingPlaybackServer
import com.slouchcat.core.player.LiveRecordingStarter
import com.slouchcat.core.player.MeteredNetwork
import com.slouchcat.core.player.PlaybackController
import com.slouchcat.core.player.PlayerEngine
import com.slouchcat.core.player.PlayerState
import com.slouchcat.core.player.RecordingLoading
import com.slouchcat.core.player.RecordingSessionEnd
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.FlowPreview
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.debounce
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch

/** A problem of a recording's playback that covers the picture like an error: its words and whether «Erneut versuchen» helps. */
@Immutable
data class PlayerProblem(
    val title: String,
    val body: String,
    val retry: Boolean,
    /** What «Erneut versuchen» does instead of a new playback (a failed reading of the recording reads it again). */
    val onRetry: (() -> Unit)? = null,
)

/**
 * What only the playback of a TV recording adds to the player (concept 32, 11.3 and 14.5; mockup
 * `#tv/player-laufend`): [title] and [channel] instead of a title of the library, [running]
 * «Laufende Aufnahme» with its sentence and «Zum aufgezeichneten Ende» ([toEndMs]), [endsAt] the
 * clock time its window ends, [recordedUntil] up to when it is recorded so far, [problem] a refusal
 * or an ended session of the server. Without it ([PlayerScreen]'s `recording = null`) the player
 * stays as it was.
 */
@Immutable
data class RecordingChrome(
    val title: String,
    val channel: String,
    val running: Boolean = false,
    val endsAt: String? = null,
    val problem: PlayerProblem? = null,
    /** Where «Zum aufgezeichneten Ende» goes; `null` hides it (not running, or within 30 s of that end). */
    val toEndMs: Long? = null,
    val recordedUntil: String? = null,
)

/**
 * The player of one recording on the TV (concept 32, package 7 step C6; the phone's
 * `RecordingPlayerViewModel`): its own [LiveRecordingPlaybackServer] in the page's scope, its own
 * engine with the server's loading rule ([engine] gets [LiveRecordingPlaybackServer.engineLoading];
 * never the library's or live TV's), and a [PlaybackController] over both. It starts only through
 * [open] (the [LiveRecordingStarter], once per recording: a new reading does not start again) and
 * ends the playback when the page goes. After the end OK starts a new playback
 * ([PlaybackController.retry]). When what the TV reports of its sound output changes while it
 * plays ([outputChanges], a sound system switched on or off), a new start where it stands, so the
 * server decides again, as in the library's player (N-1 of the code review of 7c).
 */
@OptIn(FlowPreview::class)
internal class RecordingPlayerViewModel(
    calls: LiveRecordingCalls,
    engine: (RecordingLoading) -> PlayerEngine,
    /** The facts of the TV now (decoders, display, output); read before every start. */
    private val facts: suspend () -> DeviceFacts,
    private val settings: Flow<DeviceSettings>,
    metered: MeteredNetwork,
    finalScope: CoroutineScope,
    clock: () -> Long,
    /** The page's saved state (survives the death of the process); `null` in tests. */
    private val saved: SavedStateHandle? = null,
    outputChanges: Flow<Unit> = emptyFlow(),
) : ViewModel(), PlayerEvents {
    val server = LiveRecordingPlaybackServer(calls, viewModelScope, clock)
    val engine: PlayerEngine = engine(server.engineLoading())

    /** What the TV reported of its sound output at the last start. */
    private var reportedOutput: SoundOutput? = null

    private val controller = PlaybackController(
        viewModelScope,
        finalScope,
        server,
        this.engine,
        { narrowing ->
            val now = facts()
            reportedOutput = SoundOutput.of(now)
            CapabilityRules.build(now, settings.first().audio, narrowing)
        },
        settings,
        metered,
        clock,
    )
    private val starter = LiveRecordingStarter(controller, server)
    val state: StateFlow<PlayerState> = controller.state

    /** Set by the page: Zurück and the error pictures leave through the navigation. */
    var leave: () -> Unit = {}

    private var ended = false

    init {
        viewModelScope.launch { outputChanges.debounce(OUTPUT_SETTLE_MS).collect { outputChanged() } }
    }

    /** An output came or went: when what the TV reports changed, a new start where it stands (`PlayerViewModel.outputChanged`). */
    private suspend fun outputChanged() {
        val before = reportedOutput ?: return
        val now = SoundOutput.of(facts())
        val setting = settings.first().audio
        if (reported(setting, now) == reported(setting, before)) {
            reportedOutput = now
            return
        }
        Log.i(TAG, "audio output changed", "channels" to now.channels, "passthrough" to now.passthrough.joinToString(","))
        controller.capabilitiesChanged()
    }

    /**
     * Starts [recordingId] once (the title counts only the first time). After the process died the
     * route still says [fromStart]; the server has the progress since then, so a restored page
     * starts where the server resumes, not at 0.
     */
    fun open(recordingId: String, title: String, fromStart: Boolean) {
        val restored = saved?.get<Boolean>(STARTED) == true
        saved?.set(STARTED, true)
        starter.open(recordingId, title, startAtMs = null, fromStart = fromStart && !restored)
    }

    /** The recording is gone (404 of a new reading): the picture says so, the sound stops. */
    fun onGone() = controller.pause()

    /** A new reading of the recording: whether it still grows; the playback goes on. */
    fun recordingRead(recording: LiveRecording) = server.recordingRead(growing = recording.state == LiveRecordingState.LiveRecordingStateRecording)

    /** The app went to the background (ON_STOP) and came back (ON_START). */
    fun onBackground() = controller.moveToBackground()

    fun onForeground() = controller.resumeFromBackground()

    /** Ends the playback now (the page goes, a profile change, a sign-out). */
    fun end() {
        if (ended) return
        ended = true
        controller.close()
    }

    override fun onCleared() = end()

    override fun onBack() = leave()

    // After the end a new playback, not `play()` (core review of 7a).
    override fun onTogglePlay() = if (controller.state.value.ended) controller.retry() else controller.togglePlay()
    override fun onPlay() = if (controller.state.value.ended) controller.retry() else controller.play()
    override fun onPause() = controller.pause()
    override fun onSeekTo(positionMs: Long) = controller.seekTo(positionMs)
    override fun onAudio(track: Track) = controller.selectAudio(track)
    override fun onSubtitle(track: Track?) = controller.selectSubtitle(track)
    override fun onQuality(quality: Quality) = controller.selectQuality(quality)
    override fun onSkipIntro() = controller.skipIntro()
    override fun onSkipOutro() = controller.skipOutro()
    override fun onPrevious() = Unit
    override fun onNext() = Unit
    override fun onEpisode(id: String) = Unit
    override fun onCancelCountdown() = controller.cancelCountdown()
    override fun onRetry() = controller.retry()
    override fun onEpisodesOpened() = Unit
    override fun onSeason(seasonId: String) = Unit
    override fun onSoundSettings() = Unit

    private companion object {
        const val STARTED = "recording-started"
        const val TAG = "tv-recording-player"

        /** How long the output must stay as it is before it counts, as in the library's player (a receiver waking up). */
        const val OUTPUT_SETTLE_MS = 1_000L
    }
}

/**
 * The problem the page shows over the player: the recording is not there (404 of its reading), its
 * first reading failed ([onRetryReading] reads it again); with an error of the player first the
 * server's refusal ([refusal]), then why the server ended the session ([ended], also in the pause
 * without an error), only then the player's own error (`null` here: [PlayerScreen] shows it).
 */
@Composable
internal fun recordingProblem(
    recording: Loadable<LiveRecording>,
    state: PlayerState,
    refusal: String?,
    ended: RecordingSessionEnd?,
    onRetryReading: () -> Unit = {},
): PlayerProblem? = when {
    recording is Loadable.Failed && recording.error == LoadError.NotFound ->
        PlayerProblem(stringResource(R.string.app_player_error_notFoundTitle), stringResource(R.string.liveTv_recordings_detail_notFound), retry = false)
    // Any other failed first reading (no answer, 5xx, a timeout): its words and «Erneut versuchen», not a spinner.
    recording is Loadable.Failed -> PlayerProblem(stringResource(R.string.player_error_title), recording.error.text(), retry = true, onRetry = onRetryReading)
    state.error != null && refusal != null -> PlayerProblem(
        stringResource(
            when (refusal) {
                "stream_limit_reached" -> R.string.player_streamLimit_title
                "watch_limit_reached" -> R.string.player_watchLimit_title
                else -> R.string.player_error_title
            },
        ),
        stringResource(recordingErrorRes(refusal)),
        retry = refusal == "stream_limit_reached" || refusal == "transcode_busy",
    )
    ended == RecordingSessionEnd.Gone -> PlayerProblem(stringResource(R.string.player_ended_title), stringResource(R.string.player_ended_body), retry = true)
    ended == RecordingSessionEnd.WatchLimit -> PlayerProblem(stringResource(R.string.player_watchLimit_title), stringResource(R.string.player_watchLimit_bodyUnknown), retry = false)
    else -> null
}
