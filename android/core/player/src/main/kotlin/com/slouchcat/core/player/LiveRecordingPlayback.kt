package com.slouchcat.core.player

import androidx.annotation.OptIn
import androidx.media3.common.MediaItem
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.upstream.DefaultLoadErrorHandlingPolicy
import androidx.media3.exoplayer.upstream.LoadErrorHandlingPolicy
import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.models.ItemImages
import com.slouchcat.core.api.generated.models.ItemKind
import com.slouchcat.core.api.generated.models.ItemRef
import com.slouchcat.core.api.generated.models.LiveRecordingPlayRequest
import com.slouchcat.core.api.generated.models.LiveRecordingPlayback
import com.slouchcat.core.api.generated.models.LiveRecordingProgressReport
import com.slouchcat.core.api.generated.models.MediaFileInfo
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.api.generated.models.PlaybackInfo
import com.slouchcat.core.api.generated.models.PlaybackRequest
import com.slouchcat.core.api.generated.models.PlaybackSessionState
import com.slouchcat.core.api.generated.models.Progress
import com.slouchcat.core.api.generated.models.ProgressEvent
import com.slouchcat.core.api.generated.models.Segments
import com.slouchcat.core.api.generated.models.TrackList
import com.slouchcat.core.api.generated.models.TrackSelection
import com.slouchcat.core.api.generated.models.Trickplay
import com.slouchcat.core.api.log.Log
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import okhttp3.Call
import okhttp3.HttpUrl
import java.io.IOException
import java.math.BigDecimal
import java.math.RoundingMode
import java.time.OffsetDateTime

/*
 * The playback of a TV recording in the player of the library (concept 32, sections 11 and 13.3;
 * package 7 step A, L-1). A recording has its own three calls (`startLiveRecordingPlayback`,
 * `reportLiveRecordingProgress`, `endLiveRecordingPlayback`) and no session state, no trickplay and
 * no track list. [LiveRecordingPlaybackServer] answers them as a [PlaybackServer], as the offline
 * player does, so [PlaybackController] plays a recording unchanged. What only a recording needs
 * stays here: the duty to report also while nothing plays (the server refuses segments after 60 s
 * without a report, 409 `progress_required`, and drops the session after two minutes) and the
 * growing playlist of a running recording.
 */

/** The three calls of a recording's playback (the seam of the tests: a fake server). */
interface LiveRecordingCalls {
    /** `startLiveRecordingPlayback`: the server decides the form (rule 12). */
    suspend fun start(recordingId: String, capabilities: PlaybackCapabilities?): ApiResult<LiveRecordingPlayback>

    /** `reportLiveRecordingProgress` (204). */
    suspend fun report(sessionId: String, report: LiveRecordingProgressReport): ApiResult<Unit>

    /** `endLiveRecordingPlayback` (204). */
    suspend fun end(sessionId: String): ApiResult<Unit>

    /** A path of the server (`playlistUrl`) as an absolute address, `null` for another host. */
    fun absolute(path: String): String?
}

/** [LiveRecordingCalls] over the generated client and the shared HTTP client of the app. */
class ApiLiveRecordingCalls(
    private val api: ApiCaller,
    private val http: Call.Factory,
    private val server: () -> HttpUrl?,
) : LiveRecordingCalls {
    private suspend fun <T : Any> live(block: (LiveApi) -> T?): ApiResult<T> {
        val base = server() ?: return ApiResult.SignedOut
        return api.call("recording-player") { block(SlouchcatApi.create(::LiveApi, base, http)) }
    }

    override suspend fun start(recordingId: String, capabilities: PlaybackCapabilities?) =
        live { it.startLiveRecordingPlayback(recordingId, LiveRecordingPlayRequest(capabilities)) }

    override suspend fun report(sessionId: String, report: LiveRecordingProgressReport) = live { it.reportLiveRecordingProgress(sessionId, report) }

    override suspend fun end(sessionId: String) = live { it.endLiveRecordingPlayback(sessionId) }

    override fun absolute(path: String): String? = server()?.let { ServerPaths.absolute(it, path) }
}

/**
 * [PlaybackServer] for recordings. `start` begins the playback of a recording (the controller's
 * `itemId` is the recording's id) and answers an HLS playback; `progress` reports with its own
 * sequence number per session; `stop` ends the session. [playback] is the latest start for the page
 * (`growing`, `availableMs`: «Laufende Aufnahme»), [refusal] the problem code of a refused start
 * (`recording_not_playable` has no own [PlayerError]).
 *
 * Duty to report: as long as a session is open and it has not ended, a report goes out at the
 * latest every [KEEP_ALIVE_MS] (the pause, buffering at the end of a growing recording); its state
 * is the last one reported and it counts no played time. A 409 `progress_required` of a segment
 * ([progressRequired], from [ProgressRequiredPolicy]) reports at once; Media3 loads the segment
 * again. [scope] lives as long as the page; [clock] is monotonic milliseconds.
 */
class LiveRecordingPlaybackServer(
    private val calls: LiveRecordingCalls,
    private val scope: CoroutineScope,
    private val clock: () -> Long,
    private val now: () -> OffsetDateTime = OffsetDateTime::now,
) : PlaybackServer {
    private val lock = Mutex()
    private val current = MutableStateFlow<LiveRecordingPlayback?>(null)
    val playback: StateFlow<LiveRecordingPlayback?> = current.asStateFlow()

    private val refused = MutableStateFlow<String?>(null)
    val refusal: StateFlow<String?> = refused.asStateFlow()

    /** The title of the playing recording, fixed when it was named ([name]); a new reading does not change it. */
    private var titles = mapOf<String, String>()

    @Volatile
    private var sessionId: String? = null
    private var seq = 0L
    private var lastAt = 0L
    private var lastPosition = 0L
    private var lastState = LiveRecordingProgressReport.State.PLAYING

    /** Why the session ended on the server: the controller learns it from [state]. */
    private var endedBy: PlaybackSessionState.StoppedBy? = null
    private var keepAlive: Job? = null
    @Volatile
    private var urgentAt: Long? = null

    /** The title the player shows for [recordingId]; only the first one counts (W-2). */
    fun name(recordingId: String, title: String) {
        if (recordingId !in titles) titles = titles + (recordingId to title)
    }

    override suspend fun start(itemId: String, request: PlaybackRequest): ApiResult<PlaybackInfo> {
        refused.value = null
        val result = calls.start(itemId, request.capabilities)
        val started = when (result) {
            is ApiResult.Ok -> result.value
            else -> {
                refused.value = (result as? ApiResult.Failed)?.code
                return result.refused()
            }
        }
        val resume = (request.positionMs ?: started.positionMs).coerceAtLeast(0)
        lock.withLock {
            sessionId = started.sessionId
            seq = 0
            endedBy = null
            lastAt = clock()
            lastPosition = resume
            lastState = LiveRecordingProgressReport.State.PLAYING
        }
        current.value = started
        watch(started.sessionId)
        return ApiResult.Ok(info(itemId, started, resume))
    }

    private fun info(recordingId: String, started: LiveRecordingPlayback, resume: Long) = PlaybackInfo(
        mode = PlaybackInfo.Mode.HLS,
        mediaKind = PlaybackInfo.MediaKind.VIDEO,
        item = ItemRef(id = recordingId, kind = ItemKind.MOVIE, title = titles[recordingId].orEmpty(), inWatchlist = false, images = ItemImages()),
        mediaFile = MediaFileInfo(
            id = recordingId,
            container = if (started.form == LiveRecordingPlayback.Form.ORIGINAL) "ts" else "mp4",
            sizeBytes = 0,
            available = true,
            // A running recording grows: the player's own length of the playlist takes over.
            durationMs = started.availableMs.takeIf { !started.growing },
        ),
        streamUrl = started.playlistUrl,
        playbackSessionId = started.sessionId,
        resumePositionMs = resume,
        tracks = TrackList(mediaFileId = recordingId, audio = emptyList(), subtitles = emptyList()),
        selection = TrackSelection(),
        qualities = emptyList(),
        chapters = emptyList(),
        segments = Segments(),
    )

    override suspend fun progress(itemId: String, event: ProgressEvent): ApiResult<Progress> {
        val session = event.playbackSessionId ?: lock.withLock { sessionId } ?: return ApiResult.NotFound
        val state = when (event.state) {
            ProgressEvent.State.PLAYING -> LiveRecordingProgressReport.State.PLAYING
            ProgressEvent.State.ENDED -> LiveRecordingProgressReport.State.ENDED
            else -> LiveRecordingProgressReport.State.PAUSED
        }
        return when (val answer = send(session, event.positionMs, event.playedMs, state)) {
            is ApiResult.Ok -> ApiResult.Ok(
                Progress(
                    positionMs = event.positionMs,
                    durationMs = event.durationMs,
                    percent = if (event.durationMs > 0) BigDecimal(event.positionMs * 100.0 / event.durationMs).setScale(1, RoundingMode.HALF_UP) else BigDecimal.ZERO,
                    completed = state == LiveRecordingProgressReport.State.ENDED,
                    updatedAt = now(),
                ),
            )
            else -> answer.refused()
        }
    }

    /** Any answer but [ApiResult.Ok] as the answer of another call. */
    private fun <T> ApiResult<*>.refused(): ApiResult<T> = when (this) {
        ApiResult.NotFound -> ApiResult.NotFound
        is ApiResult.NotAllowed -> this
        ApiResult.SignedOut -> ApiResult.SignedOut
        ApiResult.AppTooOld -> ApiResult.AppTooOld
        ApiResult.Offline -> ApiResult.Offline
        is ApiResult.Failed -> this
        is ApiResult.Ok -> ApiResult.Failed(status = null, code = "unexpected")
    }

    /** One report of [session] with the next number; remembers what the duty to report repeats. */
    private suspend fun send(session: String, positionMs: Long, playedMs: Long, state: LiveRecordingProgressReport.State): ApiResult<Unit> {
        val report = lock.withLock {
            if (session != sessionId) return ApiResult.NotFound
            lastAt = clock()
            lastPosition = positionMs.coerceAtLeast(0)
            lastState = state
            LiveRecordingProgressReport(seq = ++seq, positionMs = lastPosition, playedMs = playedMs.coerceAtLeast(0), state = state)
        }
        val answer = calls.report(session, report)
        when {
            answer == ApiResult.NotFound -> gone(session, PlaybackSessionState.StoppedBy.PlaybackStoppedByAdmin)
            answer is ApiResult.NotAllowed && answer.code == PlaybackController.WATCH_LIMIT -> gone(session, PlaybackSessionState.StoppedBy.PlaybackStoppedByLimit)
        }
        return answer
    }

    /** The session is gone on the server (404: two minutes without a request, the recording went; 403: the watch time). */
    private suspend fun gone(session: String, by: PlaybackSessionState.StoppedBy) {
        lock.withLock {
            if (session == sessionId) endedBy = by
        }
        keepAlive?.cancel()
    }

    /** The duty to report while the session is open: a report at the latest every [KEEP_ALIVE_MS]. */
    private fun watch(session: String) {
        keepAlive?.cancel()
        keepAlive = scope.launch {
            while (isActive) {
                delay(CHECK_MS)
                remind(session, urgent = false)
            }
        }
    }

    private suspend fun remind(session: String, urgent: Boolean) {
        val (position, state) = lock.withLock {
            if (session != sessionId || endedBy != null || lastState == LiveRecordingProgressReport.State.ENDED) return
            if (!urgent && clock() - lastAt < KEEP_ALIVE_MS) return
            lastPosition to lastState
        }
        send(session, position, 0, state)
    }

    /**
     * A segment or a head answered 409 `progress_required` (from Media3's loading thread): report
     * now, at most once per [URGENT_GAP_MS]; Media3 loads it again after the delay of the policy.
     */
    fun progressRequired() {
        val at = clock()
        val last = urgentAt
        if (last != null && at - last < URGENT_GAP_MS) return
        urgentAt = at
        val session = sessionId ?: return
        Log.i(TAG, "segment refused until a report comes")
        scope.launch { remind(session, urgent = true) }
    }

    /** No state call exists: the session is active until a report met its end (404, the watch time). */
    override suspend fun state(sessionId: String): ApiResult<PlaybackSessionState> {
        val by = lock.withLock { endedBy.takeIf { sessionId == this.sessionId } }
        return ApiResult.Ok(
            if (by == null) {
                PlaybackSessionState(state = PlaybackSessionState.State.PlaybackStateActive)
            } else {
                PlaybackSessionState(state = PlaybackSessionState.State.PlaybackStateStopped, stoppedBy = by)
            },
        )
    }

    override suspend fun stop(sessionId: String): ApiResult<Unit> {
        lock.withLock {
            if (sessionId == this.sessionId) {
                this.sessionId = null
                keepAlive?.cancel()
            }
        }
        return calls.end(sessionId)
    }

    override suspend fun trickplay(itemId: String, mediaFileId: String): ApiResult<Trickplay> = ApiResult.NotFound

    override suspend fun episodes(seasonId: String): ApiResult<List<ItemRef>> = ApiResult.Ok(emptyList())

    override fun absolute(path: String): String? = calls.absolute(path)

    /** The loading rule for the engine of this playback: a 409 reports at once ([progressRequired]). */
    fun engineLoading(): RecordingLoading = RecordingLoading(::progressRequired)

    companion object {
        private const val TAG = "recording-player"

        /** A report at the latest after this long (the server refuses segments after 60 s, W-1). */
        const val KEEP_ALIVE_MS = 30_000L

        /** How often the duty to report looks at the time of the last report. */
        const val CHECK_MS = 5_000L

        /** Two urgent reports after a 409 at least this far apart. */
        const val URGENT_GAP_MS = 5_000L
    }
}

/**
 * Starts the playback of a recording once per recording (W-2): a new reading of the recording (the
 * metadata arrived, its title changed) calls [open] again and changes nothing; what builds the
 * player hangs on the recording's id alone.
 */
class LiveRecordingStarter(private val controller: PlaybackController, private val server: LiveRecordingPlaybackServer) {
    private var started: String? = null

    fun open(recordingId: String, title: String, startAtMs: Long? = null, fromStart: Boolean = false) {
        if (started == recordingId) return
        started = recordingId
        server.name(recordingId, title)
        controller.start(recordingId, startAtMs, fromStart)
    }
}

/**
 * The loading rule of a recording's playback for [Media3Engine]: a 409 (`progress_required`, the
 * duty to report) is no reason to give up or to change the source. It calls [onProgressRequired]
 * and loads again after [RETRY_MS] times the attempt (Media3's default would load again at once); a
 * playback that is refused more often than the policy's attempts ends with the error. Every other
 * error keeps the default.
 */
@OptIn(UnstableApi::class)
class ProgressRequiredPolicy(private val onProgressRequired: () -> Unit) : DefaultLoadErrorHandlingPolicy() {
    override fun getRetryDelayMsFor(loadErrorInfo: LoadErrorHandlingPolicy.LoadErrorInfo): Long {
        if (!isProgressRequired(loadErrorInfo.exception)) return super.getRetryDelayMsFor(loadErrorInfo)
        onProgressRequired()
        return RETRY_MS * loadErrorInfo.errorCount
    }

    companion object {
        const val RETRY_MS = 1_500L
        const val HTTP_CONFLICT = 409

        fun isProgressRequired(error: IOException): Boolean =
            (error as? HttpDataSource.InvalidResponseCodeException)?.responseCode == HTTP_CONFLICT
    }
}

/**
 * What [Media3Engine] does differently for a recording ([LiveRecordingPlaybackServer.engineLoading]):
 * the loading rule of the duty to report, and the speed of a growing playlist held at 1.0 (Media3
 * may otherwise speed up or slow down a live playlist toward its target distance from the end;
 * the documentation names min and max speed 1.0 as the way to switch that off).
 */
@OptIn(UnstableApi::class)
class RecordingLoading(onProgressRequired: () -> Unit) {
    val policy: LoadErrorHandlingPolicy = ProgressRequiredPolicy(onProgressRequired)

    companion object {
        val STEADY: MediaItem.LiveConfiguration = MediaItem.LiveConfiguration.Builder()
            .setMinPlaybackSpeed(1f)
            .setMaxPlaybackSpeed(1f)
            .build()
    }
}
