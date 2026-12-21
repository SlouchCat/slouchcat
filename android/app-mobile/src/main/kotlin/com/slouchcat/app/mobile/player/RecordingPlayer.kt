package com.slouchcat.app.mobile.player

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.api.generated.models.Quality
import com.slouchcat.core.api.generated.models.Track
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
data class PlayerProblem(val title: String, val body: String, val retry: Boolean)

/**
 * What only the playback of a TV recording adds to the player (concept 32, 11.3 and 14.5; B5):
 * [running] «Laufende Aufnahme» with its sentence, «Zum aufgezeichneten Ende» and no speed choice,
 * [endsAt] the clock time its window ends, [problem] a refusal or an ended session of the server.
 * Without it ([PlayerScreen]'s `recording = null`) the player stays as it was.
 */
@Immutable
data class RecordingChrome(val running: Boolean = false, val endsAt: String? = null, val problem: PlayerProblem? = null)

/** Test tags of the recording's player. */
object RecordingPlayerKeys {
    const val TO_END = "recording-player-to-end"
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
class RecordingPlayerViewModel(
    calls: LiveRecordingCalls,
    engine: (RecordingLoading) -> PlayerEngine,
    capabilities: suspend (Narrowing) -> PlaybackCapabilities,
    settings: Flow<DeviceSettings>,
    metered: MeteredNetwork,
    finalScope: CoroutineScope,
    clock: () -> Long,
) : ViewModel(), PlayerEvents {
    val server = LiveRecordingPlaybackServer(calls, viewModelScope, clock)
    val engine: PlayerEngine = engine(server.engineLoading())
    private val controller = PlaybackController(viewModelScope, finalScope, server, this.engine, capabilities, settings, metered, clock)
    private val starter = LiveRecordingStarter(controller, server)
    val state: StateFlow<PlayerState> = controller.state

    /** Set by the page: Zurück and the error pictures leave through the navigation. */
    var leave: () -> Unit = {}

    /** Starts [recordingId] once (the title counts only the first time). */
    fun open(recordingId: String, title: String, fromStart: Boolean) = starter.open(recordingId, title, startAtMs = null, fromStart = fromStart)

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
}

/**
 * The problem the page shows over the player (core review of 7a, «Was 7b und 7c anders machen
 * müssen», 1): the recording is not there (404 of its reading); with an error of the player first
 * the server's refusal ([refusal], also beside `StoppedElsewhere`), then why the server ended the
 * session ([ended], also in the pause without an error), only then the player's own error (`null`
 * here: [PlayerScreen] shows it).
 */
@Composable
fun recordingProblem(recording: Loadable<LiveRecording>, state: PlayerState, refusal: String?, ended: RecordingSessionEnd?): PlayerProblem? = when {
    recording is Loadable.Failed && recording.error == LoadError.NotFound ->
        PlayerProblem(stringResource(R.string.app_player_error_notFoundTitle), stringResource(R.string.liveTv_recordings_detail_notFound), retry = false)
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
