package com.slouchcat.app.mobile.player

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.api.generated.models.Quality
import com.slouchcat.core.api.generated.models.Track
import com.slouchcat.app.mobile.common.text
import com.slouchcat.core.browse.recordings.recordingErrorRes
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.player.DeviceSettings
import com.slouchcat.core.player.LiveRecordingCalls
import com.slouchcat.core.player.LiveRecordingPlaybackServer
import com.slouchcat.core.player.LiveRecordingStarter
import com.slouchcat.core.player.MeteredNetwork
import com.slouchcat.core.player.Narrowing
import com.slouchcat.core.player.PlaybackController
import com.slouchcat.core.player.PlayerEngine
import com.slouchcat.core.player.PlayerState
import com.slouchcat.core.player.RecordingLoading
import com.slouchcat.core.player.RecordingSessionEnd
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow

/** A problem of a recording's playback that covers the picture like an error (B5): its words and whether «Erneut versuchen» helps. */
@Immutable
data class PlayerProblem(
    val title: String,
    val body: String,
    val retry: Boolean,
    /** What «Erneut versuchen» does instead of a new playback (a failed reading of the recording reads it again). */
    val onRetry: (() -> Unit)? = null,
)

/**
 * What only the playback of a TV recording adds to the player (concept 32, 11.3 and 14.5; B5):
 * [running] «Laufende Aufnahme» with its sentence, «Zum aufgezeichneten Ende» and no speed choice,
 * [endsAt] the clock time its window ends, [problem] a refusal or an ended session of the server.
 * Without it ([PlayerScreen]'s `recording = null`) the player stays as it was.
 */
@Immutable
data class RecordingChrome(
    val running: Boolean = false,
    val endsAt: String? = null,
    val problem: PlayerProblem? = null,
    /** Where «Zum aufgezeichneten Ende» goes; `null` hides it (not running, or within [TO_END_GAP_MS] of that end). */
    val toEndMs: Long? = null,
    /** While it runs: the clock time up to which it is recorded so far, shown beside [endsAt] (H8 of the design review of 7b). */
    val recordedUntil: String? = null,
)

/** «Zum aufgezeichneten Ende» is not offered this close to the end recorded so far (web `TO_END_GAP_MS`). */
internal const val TO_END_GAP_MS = 30_000L

/** The jump to the recorded end keeps this far from the edge that grows (web `GROWTH_EDGE_MS`, N-5 of the review of 7b). */
internal const val GROWTH_EDGE_MS = 10_000L

/**
 * Where «Zum aufgezeichneten Ende» goes while [running]: like the web's limit, the end the server
 * confirms ([availableMs]) or [GROWTH_EDGE_MS] before the end the player has grown to, whichever is
 * later; nothing when the playback is within [TO_END_GAP_MS] of it.
 */
internal fun toEndMs(running: Boolean, positionMs: Long, durationMs: Long, availableMs: Long?): Long? {
    if (!running) return null
    val recorded = maxOf(availableMs ?: 0L, durationMs - GROWTH_EDGE_MS)
    return recorded.takeIf { positionMs < it - TO_END_GAP_MS }
}

/**
 * The moment up to which a running recording is on disk: from when it began ([LiveRecording.startedAt],
 * the window's start until the server names it; M-2 of the review of 7b) plus the length the player
 * has grown to or the server confirms ([availableMs]), whichever is longer.
 */
internal fun recordedUntil(recording: LiveRecording, durationMs: Long, availableMs: Long?): java.time.OffsetDateTime =
    (recording.startedAt ?: recording.windowStart).plusNanos(maxOf(durationMs, availableMs ?: 0L) * 1_000_000)

/** Test tags of the recording's player. */
internal object RecordingPlayerKeys {
    const val TO_END = "recording-player-to-end"
    const val RECORDED_UNTIL = "recording-player-recorded-until"
    const val END_TIME = "recording-player-end-time"
}

/**
 * The player of one recording (B5; core review of 7a): its own [LiveRecordingPlaybackServer] in the
 * page's scope with the monotonic [clock], its own engine with the server's loading rule
 * ([engine] gets [LiveRecordingPlaybackServer.engineLoading]; never shared with the library or
 * live TV), and a [PlaybackController] over both. It starts only through [open] (the
 * [LiveRecordingStarter], once per recording: a new reading does not start again) and ends the
 * playback when the page goes ([onCleared]). After the end «Abspielen» starts a new playback
 * ([PlaybackController.retry]); a running recording plays at 1.0.
 */
internal class RecordingPlayerViewModel(
    calls: LiveRecordingCalls,
    engine: (RecordingLoading) -> PlayerEngine,
    capabilities: suspend (Narrowing) -> PlaybackCapabilities,
    settings: Flow<DeviceSettings>,
    metered: MeteredNetwork,
    finalScope: CoroutineScope,
    clock: () -> Long,
    /** The page's saved state (survives the death of the process); `null` in tests. */
    private val saved: SavedStateHandle? = null,
) : ViewModel(), PlayerEvents {
    val server = LiveRecordingPlaybackServer(calls, viewModelScope, clock)
    val engine: PlayerEngine = engine(server.engineLoading())
    private val controller = PlaybackController(viewModelScope, finalScope, server, this.engine, capabilities, settings, metered, clock)
    private val starter = LiveRecordingStarter(controller, server)
    val state: StateFlow<PlayerState> = controller.state

    /** Set by the page: Zurück and the error pictures leave through the navigation. */
    var leave: () -> Unit = {}

    /**
     * Starts [recordingId] once (the title counts only the first time). After the process died the
     * route still says [fromStart]; the server has the progress since then, so a restored page
     * starts where the server resumes (H-2 of the review of 7b, as the library's player does).
     */
    fun open(recordingId: String, title: String, fromStart: Boolean) {
        val restored = saved?.get<Boolean>(STARTED) == true
        saved?.set(STARTED, true)
        starter.open(recordingId, title, startAtMs = null, fromStart = fromStart && !restored)
    }

    /** The recording is gone (404 of a new reading): the picture says so, the sound stops (H-4). */
    fun onGone() = controller.pause()

    /** A new reading of the recording: whether it still grows; the playback goes on. */
    fun recordingRead(recording: LiveRecording) = server.recordingRead(growing = recording.state == LiveRecordingState.LiveRecordingStateRecording)

    /** The app went to the background (ON_STOP) and came back (ON_START); the duty to report stays with the server. */
    fun onBackground() = controller.moveToBackground()

    fun onForeground() = controller.resumeFromBackground()

    override fun onCleared() {
        controller.close()
    }

    override fun onBack() = leave()

    // After the end a new playback, not `play()` (core review of 7a).
    override fun onTogglePlay() = if (controller.state.value.ended) controller.retry() else controller.togglePlay()
    override fun onSeekTo(positionMs: Long) = controller.seekTo(positionMs)
    override fun onSeekBy(deltaMs: Long) = controller.seekBy(deltaMs)
    override fun onSpeed(speed: Float) = controller.setSpeed(speed)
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

    private companion object {
        const val STARTED = "recording-started"
    }
}

/**
 * The problem the page shows over the player (core review of 7a, «Was 7b und 7c anders machen
 * müssen», 1): the recording is not there (404 of its reading), its first reading failed
 * ([onRetryReading] reads it again); with an error of the player first
 * the server's refusal ([refusal], also beside `StoppedElsewhere`), then why the server ended the
 * session ([ended], also in the pause without an error), only then the player's own error (`null`
 * here: [PlayerScreen] shows it).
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
    // Any other failed first reading (no answer, 5xx, a timeout; W-1): its words and «Erneut versuchen».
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
