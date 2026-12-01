package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveDecision
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveOutputRequest
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.api.log.Log
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Why a recording does not play (`14` 3.10, 4.12); each has its picture in the app. */
enum class RecordingError {
    /** 404 or 410 again: deleted, or not visible (any more). */
    Gone,

    /** The device cannot decode what the server delivers. */
    NotPlayable,

    /** It plays here only with a transcode and the server runs none (no containment, Z-19). */
    TranscodeOff,

    /** The server is busy (`live_capacity`, `transcode_busy`, 503). */
    Busy,

    /** 409 `stream_limit_reached`. */
    StreamLimit,

    /** 403 `watch_limit_reached`. */
    WatchLimit,

    /** 403 `profile_required`: a replaced PIN ended the choice of the profile; the app opens the profile picker. */
    ProfileRequired,

    /** No connection. */
    Network,

    Failed,
}

/**
 * Where a recording starts (`14` 3.10): [Server] at the place the server names (the own progress,
 * else the start of the programme after the pre-roll), [At] a wall-clock time («Von vorne» is the
 * programme's start, «Ab Aufnahmebeginn» the start of the pre-roll, after the background the place
 * it was).
 */
sealed interface RecordingStart {
    data object Server : RecordingStart

    data class At(val dateMs: Long) : RecordingStart
}

/** What the recording player draws (LS-10). */
data class RecordingState(
    val recording: LiveRecording? = null,
    /** The session of the server; its `decision` names the way (direct or a transcode). */
    val session: LiveSession? = null,
    /** The first picture of the current list is on the surface. */
    val picture: Boolean = false,
    val playing: Boolean = false,
    val wantsToPlay: Boolean = true,
    val buffering: Boolean = false,
    /** The recording runs on: the list grows («Aufnahme läuft», «Zum aktuellen Stand»). */
    val growing: Boolean = false,
    /** The newest picture the server has, Unix ms (heartbeat `liveEdge`). */
    val edgeMs: Long? = null,
    /** A jump through the server is on its way to this time, Unix ms. */
    val seekingMs: Long? = null,
    /** The list played to its end. */
    val ended: Boolean = false,
    val error: RecordingError? = null,
    /** The tracks Media3 reads from the list (the direct path keeps every one, LTV-020). */
    val audio: List<EngineTrack> = emptyList(),
    val text: List<EngineTrack> = emptyList(),
    /** The sound needs a transcode the server cannot run: it plays without sound (a quiet hint). */
    val audioOmitted: Boolean = false,
) {
    /** A transcode delivers it: jumps go through the server, the list holds only what it made. */
    val converted: Boolean get() = session?.decision?.path.let { it != null && it != LiveDecision.Path.ORIGINAL }

    val starting: Boolean get() = error == null && !picture
}

/** Where playback stands in the recording: [positionMs] and [durationMs] on its own line without gaps, [dateMs] the wall-clock time. */
data class RecordingPosition(val positionMs: Long, val durationMs: Long, val dateMs: Long?)

/**
 * The line of a recording (`14` 3.10): the list plays the written parts one after another, a gap
 * (`LiveRecordingGap`) is a jump in time and not in the list. [listStartMs] is the wall-clock time
 * of the list's first picture: the start of the programme less the pre-roll. Converts between a
 * place in the list and a wall-clock time; the server's jumps take the wall-clock time.
 */
class RecordingTimeline(val listStartMs: Long, gaps: List<LiveRecordingGap>) {
    private val gaps = gaps.sortedBy { it.from }

    /** The wall-clock time of [listMs] into the list. */
    fun dateAt(listMs: Long): Long {
        var at = listStartMs
        var left = listMs.coerceAtLeast(0)
        for (gap in gaps) {
            val to = gap.to ?: return (at + left).coerceAtMost(gap.from.coerceAtLeast(at))
            if (to <= at) continue
            val run = (gap.from - at).coerceAtLeast(0)
            if (left < run) return at + left
            left -= run
            at = to
        }
        return at + left
    }

    /** The place in the list of [dateMs]; a time inside a gap is where the gap begins. */
    fun listAt(dateMs: Long): Long {
        var at = listStartMs
        var played = 0L
        for (gap in gaps) {
            if (dateMs <= gap.from) break
            val to = gap.to ?: return played + (gap.from - at).coerceAtLeast(0)
            if (to <= at) continue
            played += (gap.from - at).coerceAtLeast(0)
            if (dateMs < to) return played
            at = to
        }
        return played + (dateMs - at).coerceAtLeast(0)
    }

    companion object {
        private const val MINUTE_MS = 60_000L

        fun of(recording: LiveRecording) = RecordingTimeline(recording.start - (recording.preMinutes ?: 0) * MINUTE_MS, recording.gaps)
    }
}

/**
 * The player of a recording (concept 28 stage 5, LS-10, `11` 6, contract 1.52.0; web
 * `recordingPlayback.ts`): a live session of kind `recording` on the [engine]. A finished
 * recording is a complete list (VOD), a running one grows (`recording_live`, Media3 plays it as a
 * live list without catching up). The list is loaded once a response or a heartbeat reports that
 * it plays, at the answer's `startPosition`. Every jump on the direct path stays in the list; with a
 * transcode a jump outside what the list holds goes through `seekLiveSession` and the list is loaded
 * again at the new `startPosition` (as after [setOutput]). The heartbeat carries the place:
 * `positionMs` on the direct path, the program date-time with a transcode; the server keeps the
 * progress of the owner and never the primary profile's on another profile's recording (DR-21),
 * the app then starts at the programme ([RecordingStart.At]) without asking.
 *
 * Deleting the recording or replacing the PIN ends the session (410): it opens once more at the
 * place, and the server's answer says why it cannot (404 [RecordingError.Gone], 403
 * [RecordingError.ProfileRequired]). A pause does not end it (the recording is its own buffer,
 * Z-10); [onBackground] pauses and ends it after [LiveRules.BACKGROUND_END_MS], [onForeground]
 * opens it again at the place.
 */
class RecordingController(
    private val scope: CoroutineScope,
    private val finalScope: CoroutineScope,
    private val server: RecordingServer,
    val engine: PlayerEngine,
    private val capabilities: suspend () -> PlaybackCapabilities?,
) {
    private val mutable = MutableStateFlow(RecordingState())
    val state: StateFlow<RecordingState> = mutable.asStateFlow()

    private val timelineEngine: LiveTimeline? = engine as? LiveTimeline

    private var timeline: RecordingTimeline? = null
    private var session: LiveSession? = null
    private var start: RecordingStart = RecordingStart.Server
    private var loadId = NO_LOAD
    private var loads = 0L
    private var loaded = false
    private var reloads = 0
    private var reopened = false
    private var beats: Job? = null
    private var jump: Job? = null
    private var background: Job? = null
    private var endedInBackground = false
    private var resumeAt: Long? = null
    private var closed = false

    init {
        scope.launch { engine.events.collect { signal -> if (signal.load == loadId && loadId != NO_LOAD) onEvent(signal.event) } }
    }

    /** Plays [recording] from [from]. A second call does nothing. */
    fun start(recording: LiveRecording, from: RecordingStart = RecordingStart.Server) {
        if (closed || mutable.value.recording != null) return
        timeline = RecordingTimeline.of(recording)
        start = from
        mutable.value = RecordingState(recording = recording, growing = recording.state in GROWING_STATES)
        open()
    }

    private fun open() {
        val recording = mutable.value.recording ?: return
        scope.launch {
            val caps = runCatching { capabilities() }.getOrNull()
            val answer = withContext(NonCancellable) { server.create(recording.id, caps) }
            if (closed) {
                (answer as? ApiResult.Ok)?.value?.let { late -> finalScope.launch { server.end(late.id) } }
                return@launch
            }
            when (answer) {
                is ApiResult.Ok -> {
                    session = answer.value
                    accept(answer.value)
                }
                else -> fail(refusal(answer))
            }
        }
    }

    /** A new answer of the server for the own session (create, jump, output). */
    private fun accept(answer: LiveSession) {
        session = answer
        mutable.update {
            it.copy(session = answer, seekingMs = null, growing = if (answer.state == LiveSessionState.RECORDING_LIVE) true else it.growing, audioOmitted = LiveController.audioOmitted(answer.decision))
        }
        when {
            answer.state == LiveSessionState.START_FAILED -> fail(startError(answer))
            LiveController.plays(answer.state) -> loadIfReady()
        }
        restartBeats()
    }

    /** Loads the list once the session plays; a chosen time goes through the server first. */
    private fun loadIfReady() {
        val current = session ?: return
        if (loaded || closed || mutable.value.error != null || !LiveController.plays(current.state)) return
        val at = start as? RecordingStart.At
        start = RecordingStart.Server
        if (at != null) {
            // The server knows where a time stands in its list (gaps, parts, a transcode's output).
            jumpTo(at.dateMs, settle = false)
            return
        }
        load(current)
    }

    private fun load(current: LiveSession) {
        val url = server.absolute(current.playlistUrl)
        if (url == null) {
            fail(RecordingError.Failed)
            return
        }
        loaded = true
        loadId = ++loads
        val startMs = current.startPosition?.let { (it.toDouble() * MS_PER_S).toLong() } ?: 0L
        val growing = mutable.value.growing || current.state == LiveSessionState.RECORDING_LIVE
        mutable.update { it.copy(picture = false, ended = false, error = null) }
        engine.load(
            EngineMedia(url = url, hls = true, live = growing || mutable.value.converted, title = mutable.value.recording?.title),
            startMs,
            play = mutable.value.wantsToPlay,
            load = loadId,
        )
    }

    // ---- what the page asks ------------------------------------------------------------------------

    /** Where playback stands; `null` before the first picture. */
    fun position(): RecordingPosition? {
        val now = mutable.value
        if (!loaded || !now.picture) return null
        val line = timeline ?: return null
        if (!now.converted) {
            val at = engine.positionMs.coerceAtLeast(0)
            val duration = maxOf(engine.durationMs, now.edgeMs?.let(line::listAt) ?: 0L, at)
            return RecordingPosition(at, duration, line.dateAt(at))
        }
        val window = timelineEngine?.liveWindow() ?: return null
        val end = maxOf(now.edgeMs ?: window.endMs, window.endMs)
        val at = line.listAt(window.positionMs)
        return RecordingPosition(at, maxOf(line.listAt(end), at), window.positionMs)
    }

    /** Plays from [positionMs] of the recording's line (the bar, 0–9 in per cent, ±10 s). */
    fun seekTo(positionMs: Long) {
        if (closed || mutable.value.error != null || !loaded) return
        val now = mutable.value
        mutable.update { it.copy(ended = false) }
        if (!now.converted) {
            val duration = position()?.durationMs ?: engine.durationMs
            engine.seekTo(positionMs.coerceIn(0, duration.coerceAtLeast(0)))
            return
        }
        val line = timeline ?: return
        val date = line.dateAt(positionMs.coerceAtLeast(0))
        if (now.seekingMs == null && timelineEngine?.seekToDate(date) == true) return
        jumpTo(date, settle = true)
    }

    /** ±[seconds] from where it plays. */
    fun seekBy(seconds: Int) {
        val at = position() ?: return
        seekTo(at.positionMs + seconds * MS_PER_S)
    }

    /** «Zum aktuellen Stand» of a running recording (the pattern of «Zurück zu Live», `14` 4.6). */
    fun toEdge() {
        val at = position() ?: return
        seekTo((at.durationMs - EDGE_MARGIN_MS).coerceAtLeast(0))
        if (!mutable.value.wantsToPlay) engine.play()
    }

    /** Pause and play on; at the end it plays again from the start of the programme. */
    fun togglePause() {
        if (closed || mutable.value.error != null || !loaded) return
        if (mutable.value.ended) {
            val line = timeline ?: return
            val recording = mutable.value.recording ?: return
            seekTo(line.listAt(recording.start))
            engine.play()
            return
        }
        if (mutable.value.wantsToPlay) engine.pause() else engine.play()
    }

    /** The [index]-th sound of the list (Media3 has every track of the recording on the direct path). */
    fun selectAudio(index: Int) = engine.selectAudio(index)

    /** The [index]-th text track; `null` none. */
    fun selectText(index: Int?) = engine.selectText(index)

    /**
     * Another quality or track through the server (`setLiveSessionOutput`): the server decides the
     * way anew at the viewer's place, and the list is loaded again at its `startPosition`.
     */
    fun setOutput(output: LiveOutputRequest) {
        val current = session ?: return
        if (closed) return
        scope.launch {
            beat()
            val answer = server.output(current.id, output)
            if (closed || session?.id != current.id) return@launch
            when (answer) {
                is ApiResult.Ok -> reloadWith(answer.value)
                else -> problem(answer)
            }
        }
    }

    /** The app went to the background: pause, and end the session after [LiveRules.BACKGROUND_END_MS] (Z-10). */
    fun onBackground() {
        if (closed || session == null) return
        engine.pause()
        background?.cancel()
        background = scope.launch {
            delay(LiveRules.BACKGROUND_END_MS)
            resumeAt = position()?.dateMs
            endedInBackground = true
            endSession()
        }
    }

    /** Back in front: play on, or open the session again at the place it was. */
    fun onForeground() {
        if (closed) return
        background?.cancel()
        background = null
        if (endedInBackground) {
            endedInBackground = false
            start = resumeAt?.let { RecordingStart.At(it) } ?: RecordingStart.Server
            reopened = false
            open()
        } else if (mutable.value.error == null && mutable.value.wantsToPlay) {
            engine.play()
        }
    }

    /** «Erneut versuchen» after an error: the session once more at the place. */
    fun retry() {
        if (closed || mutable.value.error == null || mutable.value.error == RecordingError.ProfileRequired) return
        val at = position()?.dateMs
        endSession()
        start = at?.let { RecordingStart.At(it) } ?: RecordingStart.Server
        reopened = false
        mutable.update { it.copy(error = null, picture = false) }
        open()
    }

    /** The page is gone: a last heartbeat with the place (the progress), the end, the player released. */
    fun close(): Job? {
        if (closed) return null
        closed = true
        background?.cancel()
        jump?.cancel()
        beats?.cancel()
        val old = session
        val place = placeOf()
        session = null
        engine.stop()
        engine.release()
        mutable.value = RecordingState()
        old ?: return null
        return finalScope.launch {
            server.heartbeat(old.id, false, place.first, place.second)
            server.end(old.id)
        }
    }

    // ---- the server ----------------------------------------------------------------------------------

    private fun jumpTo(dateMs: Long, settle: Boolean) {
        val current = session ?: return
        mutable.update { it.copy(seekingMs = dateMs) }
        jump?.cancel()
        jump = scope.launch {
            if (settle) delay(LiveShiftRules.JUMP_SETTLE_MS)
            while (isActive && !closed) {
                val target = mutable.value.seekingMs ?: return@launch
                val answer = server.seek(current.id, target)
                if (closed || session?.id != current.id) return@launch
                when {
                    answer is ApiResult.Ok -> {
                        reloadWith(answer.value)
                        return@launch
                    }
                    answer is ApiResult.Failed && answer.status == HTTP_TOO_MANY -> delay((answer.retryAfterSeconds ?: (LiveShiftRules.JUMP_RETRY_MS / MS_PER_S)) * MS_PER_S)
                    answer is ApiResult.Failed && answer.status == HTTP_GONE -> {
                        mutable.update { it.copy(seekingMs = null) }
                        onGone()
                        return@launch
                    }
                    answer is ApiResult.NotAllowed -> {
                        problem(answer)
                        return@launch
                    }
                    else -> {
                        // A time the server has no picture for (a gap, before the list): the place stays,
                        // a list not loaded yet starts where the server says; the heartbeat tells whether
                        // the session still runs.
                        mutable.update { it.copy(seekingMs = null) }
                        if (!loaded) load(current)
                        beat()
                        return@launch
                    }
                }
            }
        }
    }

    /** An answer that names a new list (a jump, another output): stop the old one, load the new one at its start. */
    private fun reloadWith(answer: LiveSession) {
        engine.stop()
        loadId = NO_LOAD
        loaded = false
        reloads = 0
        start = RecordingStart.Server
        accept(answer)
    }

    private fun restartBeats() {
        beats?.cancel()
        val current = session ?: return
        val every = current.heartbeatSeconds.value.coerceAtLeast(LiveController.MIN_HEARTBEAT_S) * MS_PER_S
        beats = scope.launch {
            while (isActive) {
                delay(if (!loaded && mutable.value.error == null) LiveRules.STARTING_POLL_MS else every)
                beat()
            }
        }
    }

    /** The place for the heartbeat: `positionMs` on the direct path, the program date-time with a transcode. */
    private fun placeOf(): Pair<Long?, Long?> {
        if (!loaded || !mutable.value.picture) return null to null
        return if (mutable.value.converted) null to timelineEngine?.liveWindow()?.positionMs else engine.positionMs.coerceAtLeast(0) to null
    }

    private suspend fun beat() {
        val current = session ?: return
        if (mutable.value.error != null) return
        val (positionMs, date) = placeOf()
        val answer = server.heartbeat(current.id, mutable.value.wantsToPlay, positionMs, date)
        if (closed || session?.id != current.id) return
        when (answer) {
            is ApiResult.Ok -> onBeat(current, answer.value)
            is ApiResult.Failed -> if (answer.status == HTTP_GONE) onGone()
            ApiResult.NotFound -> onGone()
            is ApiResult.NotAllowed -> problem(answer)
            // No answer: the next beat tries again (the server keeps the session for 60 s).
            else -> Unit
        }
    }

    private fun onBeat(current: LiveSession, beat: LiveHeartbeat) {
        reopened = false
        val omitted = beat.notices.orEmpty().contains(LiveHeartbeat.Notices.AUDIO_NEEDS_TRANSCODE) || LiveController.audioOmitted(current.decision)
        mutable.update { it.copy(growing = beat.state == LiveSessionState.RECORDING_LIVE, edgeMs = beat.liveEdge ?: it.edgeMs, audioOmitted = omitted) }
        when {
            beat.state == LiveSessionState.START_FAILED -> fail(startError(current.copy(startError = beat.startError)))
            !LiveController.plays(beat.state) -> Unit
            !loaded -> {
                session = current.copy(state = beat.state)
                loadIfReady()
            }
            // A new token after 11 hours (T-29): the same list with the new one, at the place.
            beat.playlistUrl != null && beat.playlistUrl != current.playlistUrl -> {
                val at = engine.positionMs.coerceAtLeast(0)
                session = current.copy(playlistUrl = beat.playlistUrl!!, startPosition = java.math.BigDecimal.valueOf(at).movePointLeft(3))
                loaded = false
                load(session!!)
            }
        }
    }

    /** The session ended on the server: once it opens again at the place, and the server says why it cannot. */
    private fun onGone() {
        val at = position()?.dateMs
        beats?.cancel()
        session = null
        engine.stop()
        loadId = NO_LOAD
        loaded = false
        if (reopened) {
            fail(RecordingError.Gone)
            return
        }
        reopened = true
        start = at?.let { RecordingStart.At(it) } ?: RecordingStart.Server
        mutable.update { it.copy(picture = false) }
        open()
    }

    private fun onEvent(event: EngineEvent) {
        when (event) {
            EngineEvent.FirstFrame -> mutable.update { it.copy(picture = true, buffering = false) }
            is EngineEvent.Playing -> mutable.update { it.copy(playing = event.playing) }
            is EngineEvent.WantsToPlay -> mutable.update { it.copy(wantsToPlay = event.play) }
            is EngineEvent.Buffering -> mutable.update { it.copy(buffering = event.buffering) }
            is EngineEvent.Tracks -> mutable.update { it.copy(audio = event.audio, text = event.text) }
            EngineEvent.Ended -> mutable.update { it.copy(ended = true, playing = false) }
            is EngineEvent.Failed -> onFailure(event)
            is EngineEvent.VideoSize -> Unit
        }
    }

    private fun onFailure(event: EngineEvent.Failed) {
        Log.i(TAG, "recording playback failed", "failure" to event.failure.name, "status" to event.httpStatus)
        when (event.failure) {
            EngineFailure.VideoDecoder, EngineFailure.AudioDecoder, EngineFailure.Container -> fail(RecordingError.NotPlayable)
            else -> {
                if (reloads >= LiveRules.RELOADS_PER_TUNE) {
                    fail(if (event.failure == EngineFailure.Network) RecordingError.Network else RecordingError.Failed)
                    return
                }
                reloads++
                // The heartbeat says whether the session still runs; then the list again at the place.
                val current = session ?: return
                val at = engine.positionMs.coerceAtLeast(0)
                loaded = false
                session = current.copy(startPosition = java.math.BigDecimal.valueOf(at).movePointLeft(3))
                scope.launch { beat() }
            }
        }
    }

    private fun problem(answer: ApiResult<*>) = fail(refusal(answer))

    private fun fail(error: RecordingError) {
        jump?.cancel()
        engine.stop()
        loadId = NO_LOAD
        loaded = false
        mutable.update { it.copy(error = error, playing = false, buffering = false, seekingMs = null) }
    }

    private fun endSession() {
        beats?.cancel()
        jump?.cancel()
        engine.stop()
        loadId = NO_LOAD
        loaded = false
        val old = session ?: return
        session = null
        finalScope.launch { server.end(old.id) }
    }

    companion object {
        private const val TAG = "live"
        private const val MS_PER_S = 1_000L

        /** «Zum aktuellen Stand» lands this far before the newest picture, so it has something to play. */
        const val EDGE_MARGIN_MS = 3_000L

        private const val HTTP_GONE = 410
        private const val HTTP_TOO_MANY = 429

        /** Matches no event, not even those of [PlayerEngine.stop]. */
        private const val NO_LOAD = -1L

        /** The states of a recording whose list grows. */
        private val GROWING_STATES = setOf(LiveRecordingState.WAITING, LiveRecordingState.RECORDING, LiveRecordingState.RECORDING_GAP)

        /** A refused create, jump, output or heartbeat (`14` 3.10, 4.12). */
        fun refusal(answer: ApiResult<*>): RecordingError = when (answer) {
            ApiResult.NotFound -> RecordingError.Gone
            is ApiResult.NotAllowed -> when (answer.code) {
                LiveController.PROFILE_REQUIRED -> RecordingError.ProfileRequired
                LiveController.WATCH_LIMIT -> RecordingError.WatchLimit
                else -> RecordingError.Failed
            }
            ApiResult.Offline -> RecordingError.Network
            is ApiResult.Failed -> when {
                answer.status == HTTP_GONE -> RecordingError.Gone
                answer.code == LiveController.STREAM_LIMIT -> RecordingError.StreamLimit
                answer.code == LiveController.WATCH_LIMIT -> RecordingError.WatchLimit
                answer.code == LiveController.CAPACITY || answer.code == LiveController.TRANSCODE_BUSY || answer.status == LiveController.HTTP_UNAVAILABLE -> RecordingError.Busy
                else -> RecordingError.Failed
            }
            else -> RecordingError.Failed
        }

        /** A failed start: no transcode without containment, a busy server, else the general error. */
        fun startError(session: LiveSession): RecordingError = when (LiveController.startError(session.startError, session.decision)) {
            LiveError.TranscodeOff -> RecordingError.TranscodeOff
            LiveError.Busy -> RecordingError.Busy
            else -> RecordingError.Failed
        }
    }
}
