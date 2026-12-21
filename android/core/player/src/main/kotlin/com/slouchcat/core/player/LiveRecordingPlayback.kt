package com.slouchcat.core.player

import androidx.annotation.OptIn
import androidx.media3.common.C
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
import kotlin.math.abs
import okhttp3.Call
import okhttp3.HttpUrl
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
 * (`growing`, `availableMs`: «Laufende Aufnahme»; [recordingRead] brings a new reading of the
 * recording in), [refusal] the problem code of a refused start or a refused playlist or segment
 * (`recording_not_playable` has no own [PlayerError]), [ended] why the server ended the session.
 *
 * Duty to report: as long as a session is open and it has not ended, a report goes out at the
 * latest every [KEEP_ALIVE_MS] (the pause, buffering at the end of a growing recording); its state
 * is the one the player shows and it counts no played time. A failed report is sent again at the
 * next look ([CHECK_MS]). A 409 `progress_required` of a segment ([progressRequired], from
 * [ProgressRequiredPolicy]) reports at once; Media3 loads the segment again. With the player's state
 * ([follow], from [LiveRecordingStarter]) the resume after a silence of [KEEP_ALIVE_MS] reports at
 * once, the pause reports where the player stands, and an error of the player (other than one the
 * controller repairs by itself) ends the duty and the session once. [scope] lives as long as the
 * page; [clock] is monotonic milliseconds.
 */
class LiveRecordingPlaybackServer(
    private val calls: LiveRecordingCalls,
    private val scope: CoroutineScope,
    private val clock: () -> Long,
    private val now: () -> OffsetDateTime = OffsetDateTime::now,
) : PlaybackServer {
    /** The state of the session. */
    private val lock = Mutex()

    /** One report at a time: the check, its number and its call in order (hint 3 of the review). */
    private val reporting = Mutex()
    private val current = MutableStateFlow<LiveRecordingPlayback?>(null)
    val playback: StateFlow<LiveRecordingPlayback?> = current.asStateFlow()

    private val refused = MutableStateFlow<String?>(null)
    val refusal: StateFlow<String?> = refused.asStateFlow()

    private val end = MutableStateFlow<RecordingSessionEnd?>(null)

    /**
     * Why the server ended the open session, as soon as a report met it (also in the pause, when
     * the player only learns it when it plays again): [RecordingSessionEnd.Gone] for 404 (the
     * session expired or the recording went), [RecordingSessionEnd.WatchLimit] for the watch time.
     * `null` again with the next start.
     */
    val ended: StateFlow<RecordingSessionEnd?> = end.asStateFlow()

    /** The title of the playing recording, fixed when it was named ([name]); a new reading does not change it. */
    private var titles = mapOf<String, String>()

    @Volatile
    private var sessionId: String? = null
    private var seq = 0L
    private var lastAt = 0L
    private var lastPosition = 0L
    private var lastState = LiveRecordingProgressReport.State.PLAYING

    /** Sessions this side ended already ([abandon], [stop]): they end only once. */
    private var closed = setOf<String>()

    /** Why the session ended on the server: the controller learns it from [state]. */
    private var endedBy: PlaybackSessionState.StoppedBy? = null
    private var sessionGone = false
    private var keepAlive: Job? = null
    private var following: Job? = null

    @Volatile
    private var urgentAt: Long? = null

    /** The time of the last urgent report of a resume or a seek ([follow]): at most one per [CHECK_MS] (N-2). */
    private var resumedAt: Long? = null

    /** The title the player shows for [recordingId]; only the first one counts (W-2). */
    fun name(recordingId: String, title: String) {
        if (recordingId !in titles) titles = titles + (recordingId to title)
    }

    /**
     * A new reading of the playing recording (hint 6 of the review): the page reads the recording
     * again (at its planned end, on «Läuft gerade») and tells whether it still grows and, if known,
     * how much is recorded. Only [playback] changes; the player keeps playing.
     */
    fun recordingRead(growing: Boolean, availableMs: Long? = null) {
        current.value = current.value?.let { it.copy(growing = growing, availableMs = availableMs ?: it.availableMs) }
    }

    override suspend fun start(itemId: String, request: PlaybackRequest): ApiResult<PlaybackInfo> {
        if (following == null) Log.w(TAG, "started without a starter: an error of the player does not end the duty to report")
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
            sessionGone = false
            lastAt = clock()
            lastPosition = resume
            lastState = LiveRecordingProgressReport.State.PLAYING
        }
        end.value = null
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
        val answer = report(session) { Report(event.positionMs, event.playedMs, state) }
        return when (answer) {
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

    private data class Report(val positionMs: Long, val playedMs: Long, val state: LiveRecordingProgressReport.State)

    /**
     * One report of [session]: [what] decides under the lock whether and what to report (`null`:
     * nothing), then it gets the next number and goes out, all inside [reporting]. Only a report the
     * server took counts as the last one (hint 1): a failed one is sent again at the next look.
     */
    private suspend fun report(session: String, what: () -> Report?): ApiResult<Unit> = reporting.withLock {
        val report = lock.withLock {
            if (session != sessionId || session in closed) return@withLock null
            val next = what() ?: return@withLock null
            lastPosition = next.positionMs.coerceAtLeast(0)
            lastState = next.state
            LiveRecordingProgressReport(seq = ++seq, positionMs = lastPosition, playedMs = next.playedMs.coerceAtLeast(0), state = next.state)
        } ?: return@withLock ApiResult.NotFound
        val answer = calls.report(session, report)
        when {
            answer is ApiResult.Ok -> lock.withLock { if (session == sessionId) lastAt = clock() }
            answer == ApiResult.NotFound -> gone(session, RecordingSessionEnd.Gone)
            answer is ApiResult.NotAllowed && answer.code == PlaybackController.WATCH_LIMIT -> gone(session, RecordingSessionEnd.WatchLimit)
            // Signed out or too old: no report can succeed any more; the session events of the app take over (N-3).
            answer == ApiResult.SignedOut || answer == ApiResult.AppTooOld -> silence(session)
            // Another refusal does not pass by itself: the next try after the interval of the duty, not at the next look (N-3).
            answer is ApiResult.NotAllowed -> lock.withLock { if (session == sessionId) lastAt = clock() }
        }
        answer
    }

    /** No more reports for [session] and no `end` (it could not succeed either); the player plays on until the server refuses it. */
    private suspend fun silence(session: String) {
        lock.withLock {
            if (session != sessionId) return@withLock
            closed = closed + session
            keepAlive?.cancel()
        }
    }

    /**
     * The session is gone on the server (404: two minutes without a request, the recording went;
     * 403: the watch time). The controller learns it at its next look at [state] while it plays (a
     * 404 has no own reason: «stopped» without `stoppedBy`, as the server names no one); the page at
     * once from [ended].
     */
    private suspend fun gone(session: String, why: RecordingSessionEnd) {
        val now = lock.withLock {
            if (session != sessionId) return@withLock false
            sessionGone = true
            endedBy = if (why == RecordingSessionEnd.WatchLimit) PlaybackSessionState.StoppedBy.PlaybackStoppedByLimit else null
            keepAlive?.cancel()
            true
        }
        if (now) end.value = why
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

    /** A report without played time, with the state and position the player shows; [urgent]: whatever the time of the last one. */
    private suspend fun remind(session: String, urgent: Boolean, state: LiveRecordingProgressReport.State? = null) {
        report(session) {
            when {
                sessionGone || lastState == LiveRecordingProgressReport.State.ENDED -> null
                !urgent && clock() - lastAt < KEEP_ALIVE_MS -> null
                else -> Report(lastPosition, 0, state ?: lastState)
            }
        }
    }

    /**
     * Follows the player's state (from [LiveRecordingStarter], once): the pause reports where the
     * player stands; the resume and a seek report at once when the last report is older than
     * [KEEP_ALIVE_MS] (hint 2 of the review); an error the controller does not
     * repair by itself ends the duty to report and the session (W-1 of the review).
     *
     * It reads [sessionId] outside the lock (N-5 of the second review): safe only because [scope] is
     * the page's scope, confined to the main thread, as is every other caller of this class but
     * [progressRequired] and [segmentRefused] (Media3's loading thread, which read but never write it).
     */
    internal fun follow(states: StateFlow<PlayerState>) {
        if (following != null) return
        following = scope.launch {
            var wasPlaying = false
            var seenPosition: Long? = null
            var seenAt = 0L
            states.collect { state ->
                val error = state.error
                if (error != null && !repairs(error)) {
                    abandon()
                    wasPlaying = false
                    seenPosition = null
                    return@collect
                }
                val session = sessionId
                if (session != null && error == null && !state.loading && !state.switching) {
                    val position = state.positionMs.coerceAtLeast(0)
                    val at = clock()
                    // A seek: in the pause the position moved, while playing it jumped off the clock.
                    val before = seenPosition
                    val expected = if (before == null) null else if (state.playing && wasPlaying) before + (at - seenAt) else before
                    val sought = expected != null && abs(position - expected) > SEEK_JUMP_MS
                    if (!state.playing) {
                        lock.withLock { if (session == sessionId && !sessionGone) lastPosition = position }
                    }
                    if ((state.playing && !wasPlaying) || sought) {
                        // Also when the throttle holds the report back: the next one names where the player stands (H-6 of the review of step B).
                        lock.withLock { if (session == sessionId && !sessionGone) lastPosition = position }
                        val silent = lock.withLock { clock() - lastAt >= KEEP_ALIVE_MS }
                        val now = if (state.playing) LiveRecordingProgressReport.State.PLAYING else LiveRecordingProgressReport.State.PAUSED
                        // Without a network every resume would report: at most one urgent report per look (N-2).
                        val throttled = resumedAt?.let { at - it < CHECK_MS } == true
                        if (silent && !throttled) {
                            resumedAt = at
                            remind(session, urgent = true, state = now)
                        }
                    }
                    seenPosition = position
                    seenAt = at
                }
                wasPlaying = state.playing
            }
        }
    }

    /** The errors the controller repairs by itself: the session stays. */
    private fun repairs(error: PlayerError) = (error is PlayerError.Network && error.retrying) || (error is PlayerError.Busy && error.retrying)

    /** Ends the open session from this side, once: no more reports, `endLiveRecordingPlayback`. */
    private suspend fun abandon() {
        val session = lock.withLock {
            val open = sessionId ?: return@withLock null
            if (open in closed) return@withLock null
            closed = closed + open
            sessionId = null
            keepAlive?.cancel()
            open
        } ?: return
        calls.end(session)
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

    /** The playlist or a segment was refused with another 409 (from Media3's loading thread): the page names [code]. */
    fun segmentRefused(code: String) {
        Log.i(TAG, "segment refused", "code" to code)
        refused.value = code
    }

    /** No state call exists: the session is active until a report met its end (404, the watch time). */
    override suspend fun state(sessionId: String): ApiResult<PlaybackSessionState> {
        val (gone, by) = lock.withLock { (sessionId == this.sessionId && sessionGone) to endedBy }
        return ApiResult.Ok(
            if (!gone) {
                PlaybackSessionState(state = PlaybackSessionState.State.PlaybackStateActive)
            } else {
                PlaybackSessionState(state = PlaybackSessionState.State.PlaybackStateStopped, stoppedBy = by)
            },
        )
    }

    override suspend fun stop(sessionId: String): ApiResult<Unit> {
        val already = lock.withLock {
            val was = sessionId in closed
            closed = closed + sessionId
            if (sessionId == this.sessionId) {
                this.sessionId = null
                keepAlive?.cancel()
            }
            was
        }
        // Ended once already (after an error of the player): the controller's late stop sends nothing.
        return if (already) ApiResult.Ok(Unit) else calls.end(sessionId)
    }

    override suspend fun trickplay(itemId: String, mediaFileId: String): ApiResult<Trickplay> = ApiResult.NotFound

    override suspend fun episodes(seasonId: String): ApiResult<List<ItemRef>> = ApiResult.Ok(emptyList())

    override fun absolute(path: String): String? = calls.absolute(path)

    /** The loading rule for the engine of this playback: a 409 reports at once ([progressRequired]) or names its code ([segmentRefused]). */
    fun engineLoading(): RecordingLoading = RecordingLoading(::progressRequired, ::segmentRefused)

    companion object {
        private const val TAG = "recording-player"

        /** A report at the latest after this long (the server refuses segments after 60 s, W-1). */
        const val KEEP_ALIVE_MS = 30_000L

        /** How often the duty to report looks at the time of the last report. */
        const val CHECK_MS = 5_000L

        /** Two urgent reports after a 409 at least this far apart. */
        const val URGENT_GAP_MS = 5_000L

        /** A position this far off the expected one is a seek (the player's state ticks every 250 ms). */
        const val SEEK_JUMP_MS = 2_000L
    }
}

/** Why the server ended a recording's playback session ([LiveRecordingPlaybackServer.ended]). */
enum class RecordingSessionEnd {
    /** 404 on a report: the session expired (two minutes without a request) or the recording went. */
    Gone,

    /** 403 `watch_limit_reached`. */
    WatchLimit,
}

/**
 * Starts the playback of a recording once per recording (W-2): a new reading of the recording (the
 * metadata arrived, its title changed) calls [open] again and changes nothing; what builds the
 * player hangs on the recording's id alone. It hands the player's state to the server for the duty
 * to report ([LiveRecordingPlaybackServer.follow]).
 */
class LiveRecordingStarter(private val controller: PlaybackController, private val server: LiveRecordingPlaybackServer) {
    private var started: String? = null

    fun open(recordingId: String, title: String, startAtMs: Long? = null, fromStart: Boolean = false) {
        if (started == recordingId) return
        started = recordingId
        server.name(recordingId, title)
        server.follow(controller.state)
        controller.start(recordingId, startAtMs, fromStart)
    }
}

/**
 * The loading rule of a recording's playback for [Media3Engine]: a 409 `progress_required` (the
 * duty to report) is no reason to give up or to change the source. It calls [onProgressRequired]
 * and loads again after [RETRY_MS] times the attempt (Media3's default would load again at once); a
 * playback that is refused more often than the policy's attempts ends with the error. A 409 with
 * another code (`recording_not_playable`) goes to [onRefused] and is not loaded again: the player
 * fails at once (W-2 of the review, N-1 of the second one). Every other error keeps Media3's rule.
 */
@OptIn(UnstableApi::class)
class ProgressRequiredPolicy(private val onProgressRequired: () -> Unit, private val onRefused: (String) -> Unit) : DefaultLoadErrorHandlingPolicy() {
    constructor(onProgressRequired: () -> Unit) : this(onProgressRequired, {})

    override fun getRetryDelayMsFor(loadErrorInfo: LoadErrorHandlingPolicy.LoadErrorInfo): Long {
        val conflict = (loadErrorInfo.exception as? HttpDataSource.InvalidResponseCodeException)?.takeIf { it.responseCode == HTTP_CONFLICT }
            ?: return super.getRetryDelayMsFor(loadErrorInfo)
        val code = codeOf(conflict.responseBody)
        if (code != null && code != PROGRESS_REQUIRED) {
            onRefused(code)
            // The recording cannot be played (`recording_not_playable`): another try changes nothing, the player fails at once (N-1).
            return C.TIME_UNSET
        }
        onProgressRequired()
        return RETRY_MS * loadErrorInfo.errorCount
    }

    companion object {
        const val RETRY_MS = 1_500L
        const val HTTP_CONFLICT = 409
        const val PROGRESS_REQUIRED = "progress_required"
        private val CODE = Regex("\"code\"\\s*:\\s*\"([a-z0-9_]{1,64})\"")

        /**
         * The problem's `code` of a refused load; `null` when the body has none (empty, not JSON).
         * Such a 409 counts as `progress_required`: it is what the server answers a segment without
         * reports, and a wrong guess costs only the delayed attempts until Media3 gives up.
         */
        fun codeOf(body: ByteArray): String? = CODE.find(String(body.take(MAX_BODY).toByteArray(), Charsets.UTF_8))?.groupValues?.get(1)

        private const val MAX_BODY = 4_096
    }
}

/**
 * What [Media3Engine] does differently for a recording ([LiveRecordingPlaybackServer.engineLoading]):
 * the loading rule of the duty to report, and the speed of a growing playlist held at 1.0 (Media3
 * may otherwise speed up or slow down a live playlist toward its target distance from the end;
 * the documentation names min and max speed 1.0 as the way to switch that off).
 */
@OptIn(UnstableApi::class)
class RecordingLoading(onProgressRequired: () -> Unit, onRefused: (String) -> Unit = {}) {
    val policy: LoadErrorHandlingPolicy = ProgressRequiredPolicy(onProgressRequired, onRefused)

    companion object {
        val STEADY: MediaItem.LiveConfiguration = MediaItem.LiveConfiguration.Builder()
            .setMinPlaybackSpeed(1f)
            .setMaxPlaybackSpeed(1f)
            .build()
    }
}
