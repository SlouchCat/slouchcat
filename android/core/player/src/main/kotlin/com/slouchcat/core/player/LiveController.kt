package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveDecision
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveStartError
import com.slouchcat.core.api.generated.models.LiveStartingReason
import com.slouchcat.core.api.generated.models.LiveTuneRequest
import com.slouchcat.core.api.generated.models.LiveZapList
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.api.log.Log
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Why live TV does not play (`14` 4.12); each has its picture and at most two buttons in the app. */
enum class LiveError {
    /** No first byte, no picture or no first segment within the start deadlines (`live_source_*`, `live_start_timeout`). */
    Unreachable,

    /**
     * Every source of the channel waits for the confirmation of the administrator
     * (`live_channel_not_permitted`, contract 1.50.0): no outage, the server connected to nothing, and
     * trying again does not help. Only «Anderer Sender».
     */
    NotPermitted,

    /** The source refuses a further connection (`live_source_rejected`, `04` 5.3). */
    SourceRefused,

    /** The server is busy: `live_capacity`, `transcode_busy`, 503. The cause is not named. */
    Busy,

    /** 409 `stream_limit_reached`: the existing text of the stream limit. */
    StreamLimit,

    /** 403 `watch_limit_reached`: the existing text of the watch time. */
    WatchLimit,

    /** 404 at a tune: the channel is no longer offered (disabled, gone, source removed). */
    Gone,

    /** The right «Live-TV» was taken away while watching. */
    RightRevoked,

    /** The device cannot decode what the server delivers. */
    NotPlayable,

    /**
     * The device needs a transcode and the server runs none (no containment, `12` SM-22): a failed
     * start whose decision says `containment_unavailable` («Umwandlung nicht verfügbar»).
     */
    TranscodeOff,

    /** No connection. */
    Network,

    /** Anything else. */
    Failed,
}

/** A short message of the live player (a toast of the app). */
sealed interface LiveMessage {
    /** The zap ring went past its end ([toStart]) or its beginning to [channel] («Wieder am Anfang: 1 SRF 1»). */
    data class Wrapped(val channel: LiveChannel, val toStart: Boolean) : LiveMessage

    /** Back from the background after the session ended: the same channel is tuned again («Neu eingeschaltet»). */
    data object Retuned : LiveMessage

    /**
     * The server switched the stream to a fallback source and the session plays on (heartbeat notice
     * `source_switched`, contract 1.50.0): «Auf eine Ersatzquelle umgeschaltet.», once per session
     * (`14` 4.12). The sign in the info follows [LiveState.fallback].
     */
    data object SourceSwitched : LiveMessage
}

/**
 * What the live player draws (`14` 4.5 to 4.12). [channel] is the one chosen last: its banner shows
 * at once, also while the tune still waits (fast zapping shows the chosen channel, the server tunes
 * only the last). [since] is the clock of that choice, for [LiveRules.loading].
 */
data class LiveState(
    val channel: LiveChannel? = null,
    /** The zap list: where «next» and «previous» go (`14` 4.8, the list it came from). */
    val list: List<LiveChannel> = emptyList(),
    val since: Long = 0,
    /** The first picture of this tune is on the surface. */
    val picture: Boolean = false,
    val playing: Boolean = false,
    val wantsToPlay: Boolean = true,
    /** The server's reason while the session starts («Verbindung zur Quelle wird aufgebaut»). */
    val startingReason: LiveStartingReason? = null,
    /** The stream stalls after it played, or the server reconnects its source: the picture stays. */
    val reconnecting: Boolean = false,
    /** The pause the server names before its next attempt (`retryInSeconds`). */
    val retryInSeconds: Int? = null,
    val error: LiveError? = null,
    /** How the server delivers it (`original`, `audio_transcode`, `video_transcode`). */
    val session: LiveSession? = null,
    /**
     * The channel plays without its sound: the sound needs a transcode the server cannot run
     * (`LiveDecision.audioOmitted` `containment_unavailable`, the heartbeat's notice
     * `audio_needs_transcode`). A quiet hint, no error.
     */
    val audioOmitted: Boolean = false,
    /**
     * The channel plays from a fallback source (the heartbeat's notice `source_switched`, since
     * contract 1.50.0): the small sign «Ersatzquelle» in the info, no error. Always `false` on a
     * server before 1.50.0.
     */
    val fallback: Boolean = false,
    /**
     * The state of [channel] in the newest answer since its choice: the session's, or one read
     * beside it ([LiveController.onRead]), whichever came last. `null` before the first: then an
     * entry's own state counts, the chosen one may come from an older list.
     */
    val known: LiveChannelState? = null,
    /** An error for another reason came after the newest answer: a lock read before it no longer shows. */
    val lockOutdated: Boolean = false,
    /**
     * The time shift of the tune (stage 4, contract 1.51.0): whether the player may pause and seek,
     * why not, and whether it is paused. Without a `timeshift` of the server (before 1.51.0) all off.
     */
    val shift: LiveShift = LiveShift(),
    /**
     * The server answered 403 `profile_required` (contract 1.52.0: the primary profile replaced the
     * PIN of this profile, NF-5, and the choice of the profile ended): the app shows the profile
     * picker. The picture shows the general error until then. A server before 1.52.0 never says it.
     */
    val profileRequired: Boolean = false,
) {
    val active: Boolean get() = channel != null

    /**
     * [entry] (a row of the channel list or of the guide over the picture, the channel with now and
     * next) as the player knows it: a list read earlier keeps an old state, so the chosen channel
     * takes the newest one ([known]), an outage as much as none. Only the lock is corrected beyond
     * that: a start that failed for want of a confirmation says so whatever was read, a picture
     * proves a lock wrong, and beside another error, which says why the channel does not play, an
     * older lock goes. Every other channel stays as it is.
     */
    fun shown(entry: LiveChannel): LiveChannel {
        if (entry.id != channel?.id) return entry
        val newest = known ?: entry.state
        val state = when {
            error == LiveError.NotPermitted -> LiveChannelState.NOT_PERMITTED
            newest == LiveChannelState.NOT_PERMITTED && (lockOutdated || error == null && picture) -> LiveChannelState.UNKNOWN
            else -> newest
        }
        return entry.copy(state = state)
    }

    /**
     * «Läuft gerade» for [entry]: the chosen channel without an error, whatever the list says of it.
     * Only before the session has answered for a channel that shows the lock it says nothing yet:
     * a row never has the lock and the sign of playing at once.
     */
    fun plays(entry: LiveChannel): Boolean =
        entry.id == channel?.id && error == null && shown(entry).state != LiveChannelState.NOT_PERMITTED
}

/**
 * One live session at a time with **one** player for every switch (concept 28 `05` 5.3, T-9, T-21;
 * AK-L-088): `createLiveSession` with the capabilities in TS, `tuneLiveSession` on the same session
 * for each further channel, the playlist with the live token `lt` loaded on the same [engine] only
 * once an answer or a heartbeat reports `live`, a heartbeat every `heartbeatSeconds` (every
 * [LiveRules.STARTING_POLL_MS] while it starts), `endLiveSession` at [close].
 *
 * Zapping: [select] shows the new channel at once and stops the old picture (never a frozen picture
 * of the old channel); tunes go out at most as the [TuneBucket] allows, and an answer of an older
 * tune is dropped (409 `live_superseded`). In the background the player pauses; after
 * [LiveRules.BACKGROUND_END_MS] the session ends, and [onForeground] tunes the same channel again
 * ([LiveMessage.Retuned]).
 *
 * Since contract 1.50.0 (stage 3, `05` 6) every create and tune names the list ([start], [setList])
 * and how the channel was chosen (next, previous, direct), the heartbeat whether the channel list
 * is open ([setZapUiOpen]), and the heartbeat's `source_switched` becomes [LiveState.fallback] and
 * once per session [LiveMessage.SourceSwitched]. A server before 1.50.0 ignores the first two and
 * never sends the notice: the session runs as before.
 *
 * Since contract 1.51.0 (stage 4, `10`, `14` 4.6 to 4.8) a tune with its own session buffer can
 * pause, seek and go back to live ([togglePause], [seekBy], [seekTo], [toLive], [position]) when the
 * [engine] is a [LiveTimeline]; the heartbeat names the position, its window and notices become
 * [LiveState.shift] and the messages of the time shift. A server before 1.51.0 names no `timeshift`:
 * nothing of it shows, and nothing else changes.
 *
 * [scope] lives as long as the controller; [finalScope] outlives it for the last `endLiveSession`.
 * [rightCheck]: whether the profile still has the right «Live-TV» (`null`: unknown), asked when a
 * new session after `live_session_gone` answers 404.
 */
class LiveController(
    private val scope: CoroutineScope,
    private val finalScope: CoroutineScope,
    private val server: LiveServer,
    val engine: PlayerEngine,
    private val capabilities: suspend () -> PlaybackCapabilities?,
    private val clock: () -> Long = System::currentTimeMillis,
    private val rightCheck: suspend () -> Boolean? = { null },
    /** A monotonic clock in ms for the measuring hook (`05` 8.5): from the command to the first picture. */
    private val elapsed: () -> Long = { System.nanoTime() / NANOS_PER_MS },
) {
    private val mutable = MutableStateFlow(LiveState())
    val state: StateFlow<LiveState> = mutable.asStateFlow()

    private val channel = Channel<LiveMessage>(Channel.BUFFERED)
    val messages: Flow<LiveMessage> = channel.receiveAsFlow()

    /** The hints of the time shift (stage 4), apart from [messages] so a page of 1.50.0 reads on unchanged. */
    private val shiftChannel = Channel<LiveShiftMessage>(Channel.BUFFERED)
    val shiftMessages: Flow<LiveShiftMessage> = shiftChannel.receiveAsFlow()

    private val bucket = TuneBucket(clock)

    /** The engine's live window (Media3); without it no time shift is offered. */
    private val timeline: LiveTimeline? = engine as? LiveTimeline

    /** Where the next load of the playlist starts (a jump's answer, the window's start); live edge else. */
    private var nextStartMs = PlayerEngine.LIVE_EDGE

    private val shift = LiveTimeShift(
        object : LiveTimeShift.Host {
            override val scope: CoroutineScope get() = this@LiveController.scope
            override val timeline: LiveTimeline? get() = this@LiveController.timeline
            override val engine: PlayerEngine get() = this@LiveController.engine
            override fun now(): Long = clock()
            override fun state(): LiveState = mutable.value
            override fun update(change: (LiveState) -> LiveState) = mutable.update(change)
            override fun message(message: LiveShiftMessage) {
                shiftChannel.trySend(message)
            }
            override suspend fun seek(positionDateTime: Long): ApiResult<LiveSession> {
                val current = session ?: return ApiResult.NotFound
                return server.seek(current.id, positionDateTime)
            }
            override fun accept(session: LiveSession) = onSeeked(session)
            override fun reload(atStart: Boolean) = reloadList(atStart)
            override fun beat() {
                scope.launch { this@LiveController.beat() }
            }
            override fun reopen() = retune()
        },
    )

    /** The session of the server; `null` before the first answer and after it ended. */
    private var session: LiveSession? = null

    /** The create on its way: a further choice waits for its session. */
    private var creating: Job? = null

    /** The number of the last choice: only its answer counts. */
    private var seq = 0L

    /** The choice whose `create` or `tune` answered last: a heartbeat loads only for the latest. */
    private var tunedSeq = -1L

    /** The playlist of the current tune is loaded on the engine. */
    private var loadedTune: Int? = null
    private var loadId = NO_LOAD
    private var loads = 0L
    private var reloads = 0
    private var beats: Job? = null
    private var background: Job? = null
    private var endedInBackground = false
    private var closed = false

    /** The list the server preloads the neighbours of (`05` 6); `null`: not named (the server takes all channels). */
    private var zapList: LiveZapList? = null

    /** The channel list or the zap overlay is open: the heartbeat says so (`zapUiOpen`). */
    private var zapUiOpen = false

    /** When the last heartbeat went out ([elapsed]); an opened zap list sends one early, not more often. */
    private var beatAt = Long.MIN_VALUE

    /** The session whose switch to a fallback source was told ([LiveMessage.SourceSwitched] once per session). */
    private var fallbackTold: String? = null

    /** The measuring hook: when the latest choice was made, how, and when its answer came ([elapsed]). */
    private var chosenAt = 0L
    private var chosenHow = LiveTuneRequest.Direction.DIRECT
    private var answeredAt: Long? = null

    init {
        scope.launch { engine.events.collect { signal -> if (signal.load == loadId) onEvent(signal.event) } }
        timeline?.let { live -> scope.launch { live.windowLeft.collect { load -> if (load == loadId && !closed) shift.onWindowLeft() } } }
    }

    /**
     * Plays [channel]; [list] is the zap list (the list it was chosen from), [zapList] the same list
     * as the server names it, for the preload of its neighbours (`null`: not named).
     */
    fun start(channel: LiveChannel, list: List<LiveChannel>, zapList: LiveZapList? = null) {
        this.zapList = zapList
        mutable.update { it.copy(list = list) }
        select(channel)
    }

    /**
     * Replaces the zap list (the list of the channel list was changed and read, [onRead]), the
     * channel stays; the server hears it at the next tune.
     */
    fun setList(list: List<LiveChannel>, zapList: LiveZapList? = this.zapList) {
        this.zapList = zapList
        mutable.update { it.copy(list = list) }
        onRead(list)
    }

    /**
     * The server just answered [channels] beside the session (now and next, a list, the guide over
     * the picture): when the chosen one is among them, its state there is the newest. Called as each
     * answer arrives, never again for one shown later: the order of the answers is their age.
     */
    fun onRead(channels: List<LiveChannel>) = mutable.update { state ->
        val read = channels.firstOrNull { it.id == state.channel?.id } ?: return@update state
        state.copy(known = read.state, lockOutdated = false)
    }

    /**
     * The channel list or the zap overlay of the player opened or closed (`05` 6): the heartbeat says
     * so while it is open, and an opening sends one at once (the server starts its preload again),
     * unless a heartbeat went out less than [LiveRules.STARTING_POLL_MS] ago.
     */
    fun setZapUiOpen(open: Boolean) {
        if (zapUiOpen == open) return
        zapUiOpen = open
        if (!open || closed || session == null) return
        if (beatAt != Long.MIN_VALUE && elapsed() - beatAt < LiveRules.STARTING_POLL_MS) return
        scope.launch { beat() }
    }

    /** Next (+1) or previous (-1) channel of the zap list, as a ring. */
    fun zap(direction: Int) {
        val current = mutable.value
        val step = LiveRules.step(current.list, current.channel?.id, direction) ?: return
        if (step.wrapped) channel.trySend(LiveMessage.Wrapped(step.channel, toStart = direction > 0))
        choose(step.channel, if (direction > 0) LiveTuneRequest.Direction.NEXT else LiveTuneRequest.Direction.PREVIOUS)
    }

    /** Switches to [channel] (from the list, the zap keys, a number). The same channel without an error stays. */
    fun select(channel: LiveChannel) = choose(channel, LiveTuneRequest.Direction.DIRECT)

    private fun choose(channel: LiveChannel, direction: LiveTuneRequest.Direction) {
        val current = mutable.value
        if (current.channel?.id == channel.id && current.error == null && (session != null || creating != null)) return
        val mine = ++seq
        shift.reset()
        // The old picture goes at once: black and the banner of the new channel.
        stopPicture()
        // Another channel: what was heard of the one before says nothing. The same once more keeps it.
        val same = current.channel?.id == channel.id
        mutable.update {
            it.copy(
                channel = channel, since = clock(), picture = false, playing = false, wantsToPlay = true, startingReason = null, reconnecting = false, retryInSeconds = null, error = null, audioOmitted = false, fallback = false,
                known = it.known.takeIf { same }, lockOutdated = it.lockOutdated && same, shift = LiveShift(), profileRequired = false,
            )
        }
        chosen(direction)
        request(mine, channel, direction)
    }

    /** «Erneut versuchen»: the channel once more (a new session when the old one is gone). */
    fun retry() {
        val current = mutable.value.channel ?: return
        mutable.update { it.copy(error = null) }
        val mine = ++seq
        stopPicture()
        mutable.update { it.copy(since = clock(), picture = false, startingReason = null, reconnecting = false, retryInSeconds = null) }
        chosen(LiveTuneRequest.Direction.DIRECT)
        request(mine, current, LiveTuneRequest.Direction.DIRECT)
    }

    /** The app went to the background or the screen went off: pause, and end the session after [LiveRules.BACKGROUND_END_MS]. */
    fun onBackground() {
        if (closed || mutable.value.channel == null) return
        engine.pause()
        background?.cancel()
        background = scope.launch {
            delay(LiveRules.BACKGROUND_END_MS)
            endedInBackground = true
            endSession()
        }
    }

    /** Back in front: play on, or tune the same channel again when the session ended meanwhile. */
    fun onForeground() {
        if (closed) return
        background?.cancel()
        background = null
        val current = mutable.value.channel ?: return
        if (endedInBackground) {
            endedInBackground = false
            channel.trySend(LiveMessage.Retuned)
            val mine = ++seq
            mutable.update { it.copy(since = clock(), picture = false, error = null, startingReason = null) }
            chosen(LiveTuneRequest.Direction.DIRECT)
            request(mine, current, LiveTuneRequest.Direction.DIRECT)
        } else if (mutable.value.error == null && !mutable.value.shift.paused) {
            engine.play()
        }
    }

    /** The page is gone: the session ends, the player is released. Returns the job of `endLiveSession`. */
    fun close(): Job? {
        if (closed) return null
        closed = true
        seq++
        background?.cancel()
        shift.close()
        val end = endSession()
        engine.release()
        mutable.value = LiveState()
        return end
    }

    /** t0 of the measuring hook: the command, before the bucket or a create holds the tune back. */
    private fun chosen(direction: LiveTuneRequest.Direction) {
        chosenAt = elapsed()
        chosenHow = direction
        answeredAt = null
    }

    private fun request(mine: Long, channel: LiveChannel, direction: LiveTuneRequest.Direction) {
        scope.launch {
            creating?.join()
            if (mine != seq || closed) return@launch
            val current = session
            if (current == null) {
                val job = scope.launch { create(mine, channel) }
                creating = job
                job.join()
                if (creating === job) creating = null
            } else {
                val wait = bucket.waitMs()
                if (wait > 0) delay(wait)
                if (mine != seq || closed) return@launch
                bucket.take()
                tune(current, mine, channel, direction)
            }
        }
    }

    private suspend fun create(mine: Long, channel: LiveChannel) {
        val caps = runCatching { capabilities() }.getOrNull()
        // To its end even when the page goes: a late session is ended at once (below).
        val result = withContext(NonCancellable) { server.create(channel.id, caps, zapList) }
        if (closed) {
            (result as? ApiResult.Ok)?.value?.let { late -> finalScope.launch { server.end(late.id) } }
            return
        }
        when (result) {
            is ApiResult.Ok -> {
                session = result.value
                startBeats(result.value)
                // A newer choice waits for this session and tunes itself.
                if (mine == seq) onTuned(result.value, mine)
            }
            else -> if (mine == seq) fail(refusal(result))
        }
    }

    private suspend fun tune(current: LiveSession, mine: Long, channel: LiveChannel, direction: LiveTuneRequest.Direction) {
        val result = server.tune(current.id, channel.id, direction, zapList)
        if (closed || session?.id != current.id) return
        when (result) {
            is ApiResult.Ok -> if (mine == seq) {
                session = result.value
                onTuned(result.value, mine)
            }
            is ApiResult.Failed -> when {
                result.code == SUPERSEDED -> Unit
                result.status == HTTP_GONE -> {
                    dropSession()
                    if (mine == seq) request(mine, channel, direction)
                }
                result.status == HTTP_TOO_MANY && mine == seq -> {
                    delay((result.retryAfterSeconds ?: 1L) * 1000L)
                    if (mine == seq && !closed) tune(current, mine, channel, direction)
                }
                mine == seq -> fail(refusal(result))
                else -> Unit
            }
            else -> if (mine == seq) fail(refusal(result))
        }
    }

    /** An answer of `create` or `tune` for the latest choice: load now, or wait for «live». */
    private fun onTuned(tuned: LiveSession, mine: Long) {
        tunedSeq = mine
        reloads = 0
        loadedTune = null
        nextStartMs = PlayerEngine.LIVE_EDGE
        answeredAt = elapsed()
        shift.reset()
        // Media3 goes on at the window's start only with a buffer (`10` 3.3), else at the live edge.
        timeline?.setTimeShift(LiveShiftRules.canShift(tuned))
        mutable.update {
            it.copy(session = tuned, channel = tuned.channel ?: it.channel, startingReason = tuned.startingReason, retryInSeconds = null, audioOmitted = audioOmitted(tuned.decision), shift = shiftOf(tuned))
        }
        onRead(listOfNotNull(tuned.channel))
        when {
            tuned.state == LiveSessionState.START_FAILED -> fail(startError(tuned.startError, tuned.decision))
            plays(tuned.state) -> load(tuned.playlistUrl, tuned)
            else -> Unit // starting or reconnecting: the heartbeat reports «live»
        }
        // While it starts the heartbeat comes sooner.
        restartBeats(tuned)
    }

    private fun load(path: String, tuned: LiveSession) {
        val url = server.absolute(path)
        if (url == null) {
            fail(LiveError.Failed)
            return
        }
        loadedTune = tuned.tune
        loadId = ++loads
        val name = mutable.value.channel?.name
        val start = nextStartMs
        nextStartMs = PlayerEngine.LIVE_EDGE
        engine.load(EngineMedia(url = url, hls = true, live = true, title = name), start, play = mutable.value.wantsToPlay && !mutable.value.shift.paused, load = loadId)
    }

    /**
     * The answer of `seekLiveSession` (a jump of a transcoded session, `05` 4.5): a new output
     * generation, its list loaded at its start position once the session plays.
     */
    private fun onSeeked(answer: LiveSession) {
        if (closed || session?.id != answer.id) return
        session = answer
        reloads = 0
        loadedTune = null
        nextStartMs = answer.startPosition?.let { (it.toDouble() * MS_PER_S).toLong() } ?: PlayerEngine.LIVE_EDGE
        mutable.update { it.copy(session = answer, shift = shiftOf(answer, it.shift.paused).copy(seekingMs = it.shift.seekingMs)) }
        if (plays(answer.state)) load(answer.playlistUrl, answer)
        restartBeats(answer)
    }

    /** The list of the session again: at the live edge, or at the window's start ([atStart], `10` 3.3). */
    private fun reloadList(atStart: Boolean) {
        val current = session ?: return
        if (closed || mutable.value.error != null) return
        nextStartMs = if (atStart) LiveShiftRules.WINDOW_INSET_MS else PlayerEngine.LIVE_EDGE
        load(current.playlistUrl, current)
    }

    /** The session ended while paused: a new one for the same channel once the viewer plays on. */
    private fun retune() {
        val current = mutable.value.channel ?: return
        if (closed) return
        val mine = ++seq
        stopPicture()
        // The viewer pressed play: the new session plays at once.
        mutable.update { it.copy(since = clock(), picture = false, wantsToPlay = true, error = null, startingReason = null, shift = LiveShift()) }
        chosen(LiveTuneRequest.Direction.DIRECT)
        request(mine, current, LiveTuneRequest.Direction.DIRECT)
    }

    // ---- the time shift (stage 4) -----------------------------------------------------------------

    /** Where playback stands in the session buffer; `null` without one or before the first picture. */
    fun position(): LivePosition? = shift.position()

    /** Whether a switch away asks first (LD-10): paused, or at least a minute behind live. */
    fun shifted(): Boolean = shift.shifted()

    /**
     * The pause key: pause or play on. Without a buffer the reason as [LiveShiftMessage.Refused]
     * (on a server before 1.51.0 nothing at all).
     */
    fun togglePause() {
        if (closed || mutable.value.error != null) return
        if (!shift.toggle()) refuse()
    }

    /** Back (negative) or forward; where it ended. Without a buffer the reason, `null`. */
    fun seekBy(seconds: Int): LiveSeekEnd? {
        if (!mutable.value.shift.enabled) {
            refuse()
            return null
        }
        return shift.seekBy(seconds)
    }

    /** To [dateMs] of the window (the bar); a time before its start plays from the start, after live from live. */
    fun seekTo(dateMs: Long): LiveSeekEnd? = if (mutable.value.shift.enabled) shift.seekTo(dateMs) else null

    /** «Zurück zu Live». */
    fun toLive() {
        if (mutable.value.shift.enabled) shift.toLive()
    }

    private fun refuse() {
        mutable.value.shift.refusal?.let { shiftChannel.trySend(LiveShiftMessage.Refused(it)) }
    }

    private fun startBeats(opened: LiveSession) = restartBeats(opened)

    private fun restartBeats(current: LiveSession) {
        beats?.cancel()
        val every = current.heartbeatSeconds.value.coerceAtLeast(MIN_HEARTBEAT_S) * 1000L
        beats = scope.launch {
            while (isActive) {
                delay(if (loadedTune == null && mutable.value.error == null) LiveRules.STARTING_POLL_MS else every)
                beat()
            }
        }
    }

    private suspend fun beat() {
        val current = session ?: return
        beatAt = elapsed()
        val at = if (mutable.value.shift.enabled) shift.position()?.positionMs else null
        val answer = server.heartbeat(current.id, mutable.value.wantsToPlay, zapUiOpen, at)
        if (closed || session?.id != current.id) return
        when (answer) {
            is ApiResult.Ok -> onBeat(current, answer.value)
            is ApiResult.NotAllowed -> when (answer.code) {
                WATCH_LIMIT -> {
                    dropSession()
                    fail(LiveError.WatchLimit)
                }
                PROFILE_REQUIRED -> {
                    dropSession()
                    fail(LiveError.Failed)
                    mutable.update { it.copy(profileRequired = true) }
                }
            }
            is ApiResult.Failed -> if (answer.status == HTTP_GONE) onGone()
            ApiResult.NotFound -> onGone()
            // No answer: the next beat tries again (the server keeps the session for 60 s).
            else -> Unit
        }
    }

    private fun onBeat(current: LiveSession, beat: LiveHeartbeat) {
        // Only the latest choice: a beat while a further tune is on its way speaks of the tune before.
        // A notice this app does not know (a newer server) reads as UNKNOWN_DEFAULT_OPEN_API and changes nothing.
        val latest = tunedSeq == seq
        val notices = beat.notices.orEmpty()
        val omitted = if (latest) notices.contains(LiveHeartbeat.Notices.AUDIO_NEEDS_TRANSCODE) else mutable.value.audioOmitted
        val fallback = if (latest) notices.contains(LiveHeartbeat.Notices.SOURCE_SWITCHED) else mutable.value.fallback
        mutable.update { it.copy(startingReason = beat.startingReason, retryInSeconds = beat.retryInSeconds, audioOmitted = omitted, fallback = fallback) }
        if (fallback && latest && fallbackTold != current.id) {
            fallbackTold = current.id
            channel.trySend(LiveMessage.SourceSwitched)
        }
        if (latest) shift.onBeat(beat)
        when (beat.state) {
            // `shifted`, `paused` (stage 4) and a state this app does not know play like `live`; the
            // states of a recording session (contract 1.52.0) come only to a session of kind
            // `recording`, which this controller does not open, so they read like an unknown one.
            LiveSessionState.LIVE, LiveSessionState.SHIFTED, LiveSessionState.PAUSED, LiveSessionState.RECORDING_LIVE,
            LiveSessionState.RECORDING_DONE, LiveSessionState.UNKNOWN_DEFAULT_OPEN_API,
            -> {
                val renewed = beat.playlistUrl
                when {
                    // Only for the latest choice: a tune on its way has no playlist yet.
                    loadedTune == null && mutable.value.error == null && tunedSeq == seq -> load(renewed ?: current.playlistUrl, current)
                    // A new token after 11 hours: the same tune, the new address.
                    loadedTune != null && renewed != null && renewed != current.playlistUrl -> {
                        session = current.copy(playlistUrl = renewed)
                        load(renewed, current)
                    }
                }
                mutable.update { it.copy(reconnecting = false) }
            }
            // Behind live the picture goes on from the buffer (`10` 13): no stall to show.
            LiveSessionState.RECONNECTING -> if (!shift.playsFromBuffer) mutable.update { it.copy(reconnecting = true) }
            // The heartbeat has no decision: the one of the last answer names the cause.
            LiveSessionState.START_FAILED -> if (mutable.value.error == null) fail(startError(beat.startError, current.decision))
            LiveSessionState.STARTING -> Unit
        }
    }

    /** The own session ended on the server (410): a new one for the same channel. */
    private fun onGone() {
        dropSession()
        // Paused longer than the time shift plus 15 minutes: nothing is tuned before the viewer plays on.
        if (shift.expire()) {
            stopPicture()
            return
        }
        val current = mutable.value.channel ?: return
        if (mutable.value.error != null || endedInBackground) return
        val mine = ++seq
        stopPicture()
        mutable.update { it.copy(since = clock(), picture = false) }
        chosen(LiveTuneRequest.Direction.DIRECT)
        request(mine, current, LiveTuneRequest.Direction.DIRECT)
    }

    private fun onEvent(event: EngineEvent) {
        when (event) {
            EngineEvent.FirstFrame -> {
                if (!mutable.value.picture) firstFrame()
                mutable.update { it.copy(picture = true, reconnecting = false) }
                shift.landed()
            }
            is EngineEvent.Playing -> {
                mutable.update { it.copy(playing = event.playing) }
                if (event.playing) shift.landed()
            }
            is EngineEvent.WantsToPlay -> {
                mutable.update { it.copy(wantsToPlay = event.play) }
                // A headphone or the media session paused or played; the background pauses by itself.
                if (!event.play && background == null) shift.onPausedOutside() else if (event.play) shift.onPlayOutside()
            }
            // A stall after the first picture: the picture stays, «Verbindung wird wiederhergestellt».
            is EngineEvent.Buffering -> mutable.update { if (it.picture) it.copy(reconnecting = event.buffering) else it }
            is EngineEvent.Failed -> onFailure(event)
            // A live playlist ends only when the server ended the session.
            EngineEvent.Ended -> scope.launch { beat() }
            else -> Unit
        }
    }

    private fun onFailure(event: EngineEvent.Failed) {
        Log.i(TAG, "live playback failed", "failure" to event.failure.name, "status" to event.httpStatus)
        when (event.failure) {
            EngineFailure.VideoDecoder, EngineFailure.AudioDecoder, EngineFailure.Container -> fail(LiveError.NotPlayable)
            else -> {
                val current = session
                val tuned = mutable.value.session
                if (current == null || tuned == null || reloads >= LiveRules.RELOADS_PER_TUNE) {
                    fail(if (event.failure == EngineFailure.Network) LiveError.Network else LiveError.Failed)
                    return
                }
                reloads++
                // The heartbeat says whether the session still runs; «live» loads the playlist again.
                loadedTune = null
                mutable.update { it.copy(reconnecting = true) }
                scope.launch { beat() }
            }
        }
    }

    /**
     * The measuring hook of `05` 8.5 (AK-L-086, no target value): from the command (t0) to the answer
     * of `create` or `tune` and to Media3's `onRenderedFirstFrame` (t1), in ms of the monotonic clock,
     * with the tune and how it was chosen; only numbers and fixed names (rule 10). The server's
     * partial times of the same tune are the line «server timing» of [ApiLiveServer].
     */
    private fun firstFrame() {
        val now = elapsed()
        Log.i(
            TAG,
            "first frame",
            "tune" to mutable.value.session?.tune,
            "direction" to chosenHow.value,
            "answerMs" to answeredAt?.let { it - chosenAt },
            "frameMs" to now - chosenAt,
        )
    }

    private fun stopPicture() {
        engine.stop()
        loadId = NO_LOAD
        loadedTune = null
    }

    private fun fail(error: LiveError) {
        stopPicture()
        mutable.update { it.copy(error = error, playing = false, reconnecting = false, lockOutdated = error != LiveError.NotPermitted) }
    }

    /** The session ended on the server's side: no `endLiveSession` of ours. */
    private fun dropSession() {
        beats?.cancel()
        beats = null
        session = null
    }

    private fun endSession(): Job? {
        beats?.cancel()
        beats = null
        stopPicture()
        val old = session ?: return null
        session = null
        return finalScope.launch { server.end(old.id) }
    }

    /** A refused `create` or `tune` (`14` 4.12). */
    private suspend fun refusal(result: ApiResult<*>): LiveError = when (result) {
        ApiResult.NotFound -> if (rightCheck() == false) LiveError.RightRevoked else LiveError.Gone
        is ApiResult.NotAllowed -> when (result.code) {
            WATCH_LIMIT -> LiveError.WatchLimit
            PROFILE_REQUIRED -> LiveError.Failed.also { mutable.update { it.copy(profileRequired = true) } }
            else -> LiveError.Failed
        }
        ApiResult.Offline -> LiveError.Network
        is ApiResult.Failed -> when {
            result.code == STREAM_LIMIT -> LiveError.StreamLimit
            result.code == WATCH_LIMIT -> LiveError.WatchLimit
            result.code == CAPACITY || result.code == TRANSCODE_BUSY || result.status == HTTP_UNAVAILABLE -> LiveError.Busy
            else -> LiveError.Failed
        }
        else -> LiveError.Failed
    }

    companion object {
        private const val TAG = "live"

        /**
         * Whether the decision leaves the sound out for want of containment. An unknown value of
         * `audioOmitted` (a newer server) reads as unknown: no hint, the sound may still play.
         */
        fun audioOmitted(decision: LiveDecision?): Boolean = decision?.audioOmitted == LiveDecision.AudioOmitted.CONTAINMENT_UNAVAILABLE

        /** Whether the session plays: `live`, `shifted`, `paused` and a state this app does not know (contract 1.51.0). */
        fun plays(state: LiveSessionState): Boolean = state != LiveSessionState.STARTING && state != LiveSessionState.START_FAILED && state != LiveSessionState.RECONNECTING

        private fun shiftOf(session: LiveSession, paused: Boolean = false) = LiveShiftRules.shiftOf(session, paused)

        private const val MS_PER_S = 1_000L
        const val SUPERSEDED = "live_superseded"
        const val WATCH_LIMIT = "watch_limit_reached"

        /** 403 of a profile whose choice ended (a replaced PIN, contract 1.52.0). */
        const val PROFILE_REQUIRED = "profile_required"
        const val STREAM_LIMIT = "stream_limit_reached"
        const val CAPACITY = "live_capacity"
        const val TRANSCODE_BUSY = "transcode_busy"
        const val HTTP_GONE = 410
        const val HTTP_TOO_MANY = 429
        const val HTTP_UNAVAILABLE = 503

        /** A heartbeat never more often than this, whatever the server names. */
        const val MIN_HEARTBEAT_S = 5

        /** Matches no event, not even those of [PlayerEngine.stop]. */
        private const val NO_LOAD = -1L

        private const val NANOS_PER_MS = 1_000_000L

        /** The reason of a decision that needs a transcode on a server without containment. */
        const val CONTAINMENT_UNAVAILABLE = "containment_unavailable"

        /**
         * The picture of a failed start (`LiveStartError.code`). A refused transcode whose [decision]
         * names [CONTAINMENT_UNAVAILABLE] is «Umwandlung nicht verfügbar» (`14` 4.12), not «ausgelastet».
         * A code this app does not know (a newer server), or none, is the general error: never an
         * outage of the channel (`docs/dev/VERTRAEGLICHKEIT.md`).
         */
        fun startError(error: LiveStartError?, decision: LiveDecision? = null): LiveError = when (error?.code) {
            LiveStartError.Code.TRANSCODE_BUSY if decision?.reason == CONTAINMENT_UNAVAILABLE -> LiveError.TranscodeOff
            LiveStartError.Code.LIVE_SOURCE_REJECTED -> LiveError.SourceRefused
            LiveStartError.Code.TRANSCODE_BUSY, LiveStartError.Code.LIVE_CAPACITY -> LiveError.Busy
            LiveStartError.Code.LIVE_SOURCE_UNREACHABLE, LiveStartError.Code.LIVE_SOURCE_NO_PICTURE, LiveStartError.Code.LIVE_START_TIMEOUT -> LiveError.Unreachable
            LiveStartError.Code.LIVE_CHANNEL_NOT_PERMITTED -> LiveError.NotPermitted
            LiveStartError.Code.UNKNOWN_DEFAULT_OPEN_API, null -> LiveError.Failed
        }
    }
}
