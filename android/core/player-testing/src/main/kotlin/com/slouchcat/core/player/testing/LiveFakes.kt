package com.slouchcat.core.player.testing

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveDecision
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveImageRef
import com.slouchcat.core.api.generated.models.LiveOutputRequest
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.api.generated.models.LiveSessionActions
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveSessionTracks
import com.slouchcat.core.api.generated.models.LiveTimeshift
import com.slouchcat.core.api.generated.models.LiveTimeshiftMinutes
import com.slouchcat.core.api.generated.models.LiveTuneRequest
import com.slouchcat.core.api.generated.models.LiveZapList
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.player.EngineEvent
import com.slouchcat.core.player.EngineMedia
import com.slouchcat.core.player.EngineSignal
import com.slouchcat.core.player.LiveServer
import com.slouchcat.core.player.LiveTimeline
import com.slouchcat.core.player.LiveWindow
import com.slouchcat.core.player.PlayerEngine
import com.slouchcat.core.player.RecordingServer
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import java.math.BigDecimal

/*
 * The fakes of live TV (concept 28 stage 1a, the list, direction and zap overlay of stage 3, the time
 * shift of stage 4, the recording sessions of stage 5) for the tests of :core:player and both apps: a live server that answers what a
 * test sets, a player with a live window, and channels with invented names (never real stations).
 */

/** A channel of the tests: «Testsender [id]» with number [id] unless given. */
fun liveChannel(
    id: Long,
    number: Int? = id.toInt(),
    name: String = "Testsender $id",
    favorite: Boolean = false,
    state: LiveChannelState = LiveChannelState.OK,
) = LiveChannel(
    id = id,
    name = name,
    state = state,
    favorite = favorite,
    logo = LiveImageRef(url = "/api/v1/live/images/channel/$id/w256"),
    number = number,
    country = "CH",
    language = "de",
)

/** A live server that answers what the test sets and records the calls in order. */
class FakeLiveServer : LiveServer {
    val calls = mutableListOf<String>()
    val capabilities = mutableListOf<PlaybackCapabilities?>()

    /** What each create and tune named as its list, and each tune as its direction (contract 1.50.0). */
    val zapLists = mutableListOf<LiveZapList?>()
    val directions = mutableListOf<LiveTuneRequest.Direction?>()

    /** `zapUiOpen` of each heartbeat in order. */
    val zapUiOpen = mutableListOf<Boolean>()

    /** `positionDateTime` of each heartbeat in order (stage 4; `null` without a buffer). */
    val positions = mutableListOf<Long?>()

    /** The targets of `seekLiveSession` in order. */
    val seeks = mutableListOf<Long>()

    /** The answer of a jump: by default the session with a new start position in its list. */
    var seekAnswer: (String, Long) -> ApiResult<LiveSession> = { id, _ -> ApiResult.Failed(404, null) }
    private var tunes = 0

    /** The state of a new tune (`live` at once, or `starting`). */
    var tuneState: LiveSessionState = LiveSessionState.LIVE
    /**
     * The time shift of every new tune (contract 1.51.0); `null`: none named (a server before 1.51.0).
     * With `enabled` the session also offers `actions.pause`.
     */
    var timeshift: LiveTimeshift? = null

    /** The way of every new tune (a transcode lists only what it made). */
    var path: LiveDecision.Path = LiveDecision.Path.ORIGINAL

    private fun tuned(id: String, channel: Long) = session(id, ++tunes, channel, tuneState).let { s ->
        val shift = timeshift
        s.copy(decision = LiveDecision(path = path), timeshift = shift, actions = shift?.let { LiveSessionActions(pause = it.enabled) })
    }

    var createAnswer: (Long) -> ApiResult<LiveSession> = { channel -> ApiResult.Ok(tuned("s-1", channel)) }
    var tuneAnswer: (String, Long) -> ApiResult<LiveSession> = { id, channel -> ApiResult.Ok(tuned(id, channel)) }
    var heartbeatAnswer: () -> ApiResult<LiveHeartbeat> = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60)) }

    /** When set, a tune waits for it (the server waiting for the first segment). */
    var tuneGate: CompletableDeferred<Unit>? = null

    /** When set, a create waits for it. */
    var createGate: CompletableDeferred<Unit>? = null

    override suspend fun create(channelId: Long, capabilities: PlaybackCapabilities?, zapList: LiveZapList?): ApiResult<LiveSession> {
        calls += "create:$channelId"
        this.capabilities += capabilities
        zapLists += zapList
        createGate?.await()
        return createAnswer(channelId)
    }

    override suspend fun tune(sessionId: String, channelId: Long, direction: LiveTuneRequest.Direction?, zapList: LiveZapList?): ApiResult<LiveSession> {
        calls += "tune:$channelId"
        directions += direction
        zapLists += zapList
        tuneGate?.await()
        return tuneAnswer(sessionId, channelId)
    }

    override suspend fun heartbeat(sessionId: String, playing: Boolean, zapUiOpen: Boolean, positionDateTime: Long?): ApiResult<LiveHeartbeat> {
        calls += "beat:$sessionId:$playing"
        this.zapUiOpen += zapUiOpen
        positions += positionDateTime
        return heartbeatAnswer()
    }

    override suspend fun seek(sessionId: String, positionDateTime: Long): ApiResult<LiveSession> {
        calls += "seek:$sessionId"
        seeks += positionDateTime
        return seekAnswer(sessionId, positionDateTime)
    }

    override suspend fun end(sessionId: String): ApiResult<Unit> {
        calls += "end:$sessionId"
        return ApiResult.Ok(Unit)
    }

    override fun absolute(path: String): String = "http://server.test$path"

    fun count(prefix: String) = calls.count { it.startsWith(prefix) }

    companion object {
        /** A session buffer from [windowStart] (Unix ms) with the longest time shift of the server. */
        fun buffer(windowStart: Long, maxMinutes: LiveTimeshiftMinutes = LiveTimeshiftMinutes._60) =
            LiveTimeshift(enabled = true, maxMinutes = maxMinutes, windowStart = windowStart)

        /** A session as the server answers it; the playlist carries an invented token `lt`. */
        fun session(id: String, tune: Int, channelId: Long, state: LiveSessionState = LiveSessionState.LIVE) = LiveSession(
            id = id,
            kind = LiveSession.Kind.LIVE,
            tune = tune,
            playlistUrl = "/api/v1/live/play/$id/$tune/index.m3u8?lt=LIVETOKEN$tune",
            heartbeatSeconds = LiveSession.HeartbeatSeconds._10,
            state = state,
            decision = LiveDecision(path = LiveDecision.Path.ORIGINAL),
            tracks = LiveSessionTracks(audio = emptyList(), subtitles = emptyList(), qualities = emptyList()),
            channel = liveChannel(channelId),
        )
    }
}

/**
 * A player of live lists without Media3 (stage 4): the list's window runs from [windowStartMs] to
 * the test clock (the clock is Unix ms here), its default position [liveOffsetMs] before the end;
 * the position runs with the clock while it plays. Like [FakeEngine] it numbers its loads, and
 * [leaveWindow] is Media3's «behind the live window» with a session buffer.
 */
class FakeLiveEngine(private val clock: () -> Long) : PlayerEngine, LiveTimeline {
    val signals = MutableSharedFlow<EngineSignal>(extraBufferCapacity = 64)
    override val events = signals
    private var current = PlayerEngine.NO_LOAD
    private val lefts = MutableSharedFlow<Long>(extraBufferCapacity = 8)
    override val windowLeft: Flow<Long> = lefts

    val loads = mutableListOf<Triple<EngineMedia, Long, Boolean>>()

    /** The dates of [seekToDate] in order. */
    val seeks = mutableListOf<Long>()
    var liveEdgeSeeks = 0
    var stops = 0
    var released = false

    /** What [setTimeShift] set last. */
    var timeShift = false
        private set

    /** The first program date-time of the list; `null`: a list without one (no window). */
    var windowStartMs: Long? = 0

    /** How far behind the end of the list the default position is. */
    var liveOffsetMs = 6_000L

    val wantsPlay: Boolean get() = wants
    private var wants = false
    private var running = false
    private var baseDate = 0L
    private var since = 0L

    /** The date that plays now. */
    val positionDate: Long get() = minOf(clock(), if (running) baseDate + (clock() - since) else baseDate)

    override val positionMs: Long get() = positionDate - (windowStartMs ?: 0)
    override val durationMs: Long get() = clock() - (windowStartMs ?: 0)
    override val bufferedMs: Long get() = positionMs

    fun emit(event: EngineEvent, load: Long = current) {
        signals.tryEmit(EngineSignal(load, event))
    }

    override fun load(media: EngineMedia, startMs: Long, play: Boolean, load: Long) {
        current = load
        loads += Triple(media, startMs, play)
        running = false
        wants = play
        baseDate = if (startMs == PlayerEngine.LIVE_EDGE) clock() - liveOffsetMs else (windowStartMs ?: 0) + startMs
        emit(EngineEvent.WantsToPlay(play))
    }

    /** The list is loaded: it plays if it was asked to, the first picture is there. */
    fun ready() {
        emit(EngineEvent.Tracks(emptyList(), emptyList()))
        emit(EngineEvent.WantsToPlay(wants))
        if (wants) start()
        emit(EngineEvent.FirstFrame)
    }

    private fun start() {
        baseDate = positionDate
        since = clock()
        running = true
        emit(EngineEvent.Playing(true))
    }

    override fun play() {
        wants = true
        emit(EngineEvent.WantsToPlay(true))
        if (!running && current != PlayerEngine.NO_LOAD) start()
    }

    override fun pause() {
        baseDate = positionDate
        running = false
        wants = false
        emit(EngineEvent.WantsToPlay(false))
        emit(EngineEvent.Playing(false))
    }

    override fun seekTo(positionMs: Long) {
        baseDate = (windowStartMs ?: 0) + positionMs
        since = clock()
    }

    override fun setSpeed(speed: Float) = Unit

    override fun selectAudio(index: Int) = Unit

    override fun selectText(index: Int?) = Unit

    override fun stop() {
        current = PlayerEngine.NO_LOAD
        stops++
        val was = running
        running = false
        emit(EngineEvent.Tracks(emptyList(), emptyList()))
        if (was) emit(EngineEvent.Playing(false))
    }

    override fun release() {
        released = true
    }

    override fun liveWindow(): LiveWindow? {
        val start = windowStartMs ?: return null
        if (current == PlayerEngine.NO_LOAD) return null
        return LiveWindow(start, clock(), positionDate)
    }

    override fun seekToDate(dateMs: Long): Boolean {
        val window = liveWindow() ?: return false
        if (dateMs < window.startMs || dateMs > window.endMs) return false
        seeks += dateMs
        baseDate = dateMs
        since = clock()
        return true
    }

    override fun seekToLiveEdge() {
        liveEdgeSeeks++
        baseDate = clock() - liveOffsetMs
        since = clock()
    }

    override fun setTimeShift(on: Boolean) {
        timeShift = on
    }

    /** Media3 fell behind the window of the current load. */
    fun leaveWindow() {
        lefts.tryEmit(current)
    }
}

/**
 * A server of recording sessions (stage 5, contract 1.52.0) that answers what the test sets and
 * records the calls in order: the heartbeat's places, the jumps, the outputs.
 */
class FakeRecordingServer : RecordingServer {
    val calls = mutableListOf<String>()

    /** `positionMs` and `positionDateTime` of each heartbeat in order. */
    val places = mutableListOf<Pair<Long?, Long?>>()
    val seeks = mutableListOf<Long>()
    val outputs = mutableListOf<LiveOutputRequest>()

    /** The way of the session (a transcode lists only what it made). */
    var path: LiveDecision.Path = LiveDecision.Path.ORIGINAL

    /** The state of the session: a finished recording, or one that grows. */
    var state: LiveSessionState = LiveSessionState.RECORDING_DONE

    /** Where the list starts, in seconds (the own progress or the programme's start). */
    var startPosition: Double? = 120.0
    private var generation = 0

    fun session(id: String = "rs-1", startAt: Double? = startPosition) = LiveSession(
        id = id,
        kind = LiveSession.Kind.RECORDING,
        tune = 1,
        playlistUrl = "/api/v1/live/play/$id/${++generation}/index.m3u8?lt=RECTOKEN$generation",
        heartbeatSeconds = LiveSession.HeartbeatSeconds._10,
        state = state,
        decision = LiveDecision(path = path),
        tracks = LiveSessionTracks(audio = emptyList(), subtitles = emptyList(), qualities = emptyList()),
        startPosition = startAt?.let { BigDecimal.valueOf(it) },
    )

    var createAnswer: (String) -> ApiResult<LiveSession> = { ApiResult.Ok(session()) }
    var heartbeatAnswer: () -> ApiResult<LiveHeartbeat> = { ApiResult.Ok(LiveHeartbeat(state = state, expiresInSeconds = 60)) }

    /** The answer of a jump: by default the session with the list position of [seekPosition]. */
    var seekAnswer: (String, Long) -> ApiResult<LiveSession> = { id, _ -> ApiResult.Ok(session(id, seekPosition)) }
    var seekPosition: Double? = 600.0
    var outputAnswer: (String, LiveOutputRequest) -> ApiResult<LiveSession> = { id, _ -> ApiResult.Ok(session(id, 300.0)) }

    override suspend fun create(recordingId: String, capabilities: PlaybackCapabilities?): ApiResult<LiveSession> {
        calls += "create:$recordingId"
        return createAnswer(recordingId)
    }

    override suspend fun heartbeat(sessionId: String, playing: Boolean, positionMs: Long?, positionDateTime: Long?): ApiResult<LiveHeartbeat> {
        calls += "beat:$sessionId:$playing"
        places += positionMs to positionDateTime
        return heartbeatAnswer()
    }

    override suspend fun seek(sessionId: String, positionDateTime: Long): ApiResult<LiveSession> {
        calls += "seek:$sessionId"
        seeks += positionDateTime
        return seekAnswer(sessionId, positionDateTime)
    }

    override suspend fun output(sessionId: String, output: LiveOutputRequest): ApiResult<LiveSession> {
        calls += "output:$sessionId"
        outputs += output
        return outputAnswer(sessionId, output)
    }

    override suspend fun end(sessionId: String): ApiResult<Unit> {
        calls += "end:$sessionId"
        return ApiResult.Ok(Unit)
    }

    override fun absolute(path: String): String = "http://server.test$path"

    fun count(prefix: String) = calls.count { it.startsWith(prefix) }
}
