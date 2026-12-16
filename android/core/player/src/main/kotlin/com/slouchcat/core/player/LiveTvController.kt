package com.slouchcat.core.player

import com.slouchcat.core.api.log.Log
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/** Why live TV stopped; each has its message on the screen. */
enum class LiveTvError(
    /** The message offers «Nochmals». */
    val offersRetry: Boolean,
) {
    /** The attempts of 5.7 came to nothing (no network, the body ended, another failure). */
    Disturbed(true),

    /** 503 `live_no_signal` up to the last attempt: the source sends no picture. */
    NoSignal(true),

    /** 409 `live_slots_busy` up to the last attempt. */
    SlotsBusy(true),

    /** 404: no right, the channel unknown or off (the server decides, rule 12). */
    NotAllowed(false),

    /** 403 `watch_limit_reached`. */
    WatchLimit(false),

    /** 409 `stream_limit_reached`. */
    StreamLimit(false),

    /** 409 `sandbox`: the test mode lets no reception open (rule 13). */
    Sandbox(false),

    /**
     * The device cannot decode the channel's picture or sound, or read its stream; 415
     * `live_not_playable`; a channel the server marks `unplayable`: another attempt reads the same.
     */
    NotPlayable(false),

    /** 409 `live_conversions_busy`: the server converts as many channels as it may (K31-N-10). */
    ConversionsBusy(true),

    /** 401: the session is gone. No attempt follows (K31-N-05). */
    SignedOut(false),

    /** 426: the server wants a newer app. */
    AppTooOld(false),
}

/** What the live TV screen draws. */
data class LiveTvState(
    /** The channel that plays or is being opened; `null`: nothing. */
    val channelId: Long? = null,
    /** The picture runs. */
    val playing: Boolean = false,
    /** «Sender wird geladen»: no picture for [LiveTvController.LOADING_HINT_MS] (start, dropout, attempts). */
    val loading: Boolean = false,
    val error: LiveTvError? = null,
    /** 409 `live_slots_busy`: the channels that run without a new slot, to watch along (11.5). */
    val running: List<Long> = emptyList(),
    /** Pause pressed: the picture stands, the server holds the stream (12). */
    val paused: Boolean = false,
    /**
     * The picture stands without Pause pressed: the system silenced the player (another app took
     * the sound). Play/Pause plays it on live; the server holds nothing.
     */
    val silenced: Boolean = false,
    /** «hinter Live»: the server holds a pause of the player (paused, or playing behind live). */
    val behind: Boolean = false,
    /** How far the picture is behind live, in milliseconds, while [behind]. */
    val behindMs: Long = 0,
    /** The server stopped writing the pause (full, the source changed): what it holds still plays (12.2). */
    val pauseEnd: LivePauseEnd? = null,
    /** The server refused the pause (409 `live_pause_unavailable`): the picture stays live. */
    val refused: LivePauseRefusal? = null,
    /** The kept part played and the picture is live again: «Weiter geht es live» (12.2). */
    val backToLive: Boolean = false,
    /** The pause was gone when the picture came back (a server restart, 90 s without a sign): live again. */
    val pauseLost: Boolean = false,
)

/**
 * One channel in full screen (concept 31, 11.1 and 5.7, device side): one player, one request. There
 * is one way back after a disturbance: the request ends, the device asks again, immediately, then
 * after 0.5, 1 and 2 s and then every 5 s; after [GIVE_UP_MS] without a picture the screen shows
 * the message with «Nochmals» and nothing is asked any more (K31-F-16, K31-N-05), also when a
 * dropout keeps its request open or an attempt is still open at that mark. The end of a body that
 * played for [STEADY_MS] (a new generation, a slow viewer) asks again at once; a shorter picture
 * stays in the sequence. A refusal that another attempt
 * cannot change (401, 426, 404, 403, 409 other than `live_slots_busy`, every other 4xx, a stream the
 * device cannot decode) ends at once, without any further attempt. While the picture runs, the rule
 * «Abstand zu Live halten» ([LiveEdgeRule]) sets the speed every [EDGE_CHECK_MS].
 *
 * [streamUrl] names the address of a channel's stream on the own server (`null` once signed out);
 * the stream request carries the bearer token of the shared client, the neighbours `prev` and
 * `next` of [start], the decoders of the device ([codecs], `codecs`; `null`: not named) and
 * [playerId] as `X-Slouchcat-Player` (6.4: the server runs only the newest request of a player).
 * [scope] lives as long as the controller; [clock] is monotonic, in milliseconds.
 *
 * Pause over the server (concept 31, 12; contract `setLivePause`): [pause] stands the picture and
 * asks the server to hold the stream; the open request then carries only null packets. [resume]
 * plays on behind live (the same request goes on from the pause), [live] leaves the pause and asks
 * for the live edge again once the server answered. While the server holds a pause the device
 * repeats its state every [PAUSE_BEAT_MS] (the sign of life; behind live it reads `end` with it).
 * A refusal (409) shows its reason and the picture stays live. Behind live the rule «Abstand zu
 * Live» rests; a request that breaks or ends is asked again as always, and its answer says how far
 * behind live it starts (`X-Slouchcat-Live-Behind`): more than 0 goes on with the pause, 0 is live
 * again, with [LiveTvState.backToLive] after a stopped store played out, else [LiveTvState.pauseLost].
 * Another channel, [hold], [stop] and a message end the pause on the server ([leave] carries that
 * call, so it outlives a page that goes).
 */
class LiveTvController(
    private val scope: CoroutineScope,
    private val player: LiveTvPlayer,
    private val streamUrl: (channelId: Long) -> String?,
    private val clock: () -> Long = { System.nanoTime() / 1_000_000 },
    private val codecs: () -> String? = { null },
    val playerId: String = newPlayerId(),
    private val pauses: LivePauseCalls = LivePauseCalls.None,
    private val leave: CoroutineScope = scope,
) {
    private val mutable = MutableStateFlow(LiveTvState())
    val state: StateFlow<LiveTvState> = mutable.asStateFlow()

    private var loadId = NO_LOAD
    private var loads = 0L

    /** The neighbours of the channel in the group the device shows (6.4, 7.2). */
    private var prev: Long? = null
    private var next: Long? = null

    /** The channel shows, but its request waits for [start] ([hold]). */
    private var held = false

    /**
     * When the picture went (or the start began); `null` once it held [STEADY_MS]. The message comes
     * [GIVE_UP_MS] after it, whatever is open then.
     */
    private var disturbedSince: Long? = null

    /** The message [giveUpJob] shows: the failure seen last in this sequence. */
    private var pending = LiveTvError.Disturbed

    /** The current request reported ready: only then its first frame is the picture. */
    private var ready = false

    /** The picture of the current request is there (it may be paused). */
    private var picture = false

    /** The player does not play although it could: paused, or another app took the sound. */
    private var paused = false

    /** The requests asked again since [disturbedSince]. */
    private var retries = 0

    /** When the rule last asked again; a second time not before [EDGE_REFETCH_GAP_MS]. */
    private var edgeRefetchAt: Long? = null
    private var speed = 1f
    private var retryJob: Job? = null
    private var giveUpJob: Job? = null
    private var steadyJob: Job? = null
    private var hintJob: Job? = null
    private var edgeJob: Job? = null

    /** The server holds (or was asked for) a pause of this player on the channel. */
    private var onServer = false

    /** [LiveTvState.behindMs] at [behindAt] (clock); it grows while paused. */
    private var behindBase = 0L
    private var behindAt = 0L

    /** The calls of the pause, one after the other; [round] tells a late answer of an earlier channel. */
    private var calls: Job? = null
    private var round = 0L
    private var beatJob: Job? = null

    init {
        scope.launch {
            player.events.collect { signal ->
                when {
                    // Paused belongs to the player, whatever request is open.
                    signal.event is LiveTvEvent.Paused -> onPaused(signal.event.paused)
                    signal.load == loadId -> onEvent(signal.event)
                }
            }
        }
    }

    /**
     * Plays [channelId] from its live edge, with its neighbours [prev] and [next]; a channel already
     * playing or being opened goes on. The request of the channel before ends at once (6.4).
     */
    fun start(channelId: Long, prev: Long? = null, next: Long? = null) {
        val current = mutable.value
        if (current.channelId == channelId && current.error == null && !held) return
        reset()
        this.prev = prev
        this.next = next
        mutable.value = LiveTvState(channelId = channelId)
        edgeRefetchAt = null
        disturbed()
        open()
    }

    /**
     * Shows [channelId] and ends the request of the channel before at once, without asking for
     * [channelId] yet (6.4: a held key, a source with few slots); [start] asks. A channel already
     * playing or shown goes on.
     */
    fun hold(channelId: Long) {
        val current = mutable.value
        if (current.channelId == channelId && current.error == null) return
        reset()
        held = true
        mutable.value = LiveTvState(channelId = channelId)
    }

    /** A channel the server marks `unplayable` (B.14): never asked for, «hier nicht abspielbar». */
    fun notPlayable(channelId: Long) {
        reset()
        mutable.value = LiveTvState(channelId = channelId, error = LiveTvError.NotPlayable)
    }

    /** «Nochmals» after a message: a new sequence of attempts. */
    fun retry() {
        val current = mutable.value
        val channel = current.channelId ?: return
        if (current.error == null || current.error == LiveTvError.SignedOut || current.error == LiveTvError.AppTooOld) return
        start(channel, prev, next)
    }

    /**
     * Play/Pause (11.5). A picture the system silenced plays on live: the server is not asked for a
     * pause it was never meant to hold.
     */
    fun togglePause() {
        val current = mutable.value
        when {
            current.paused -> resume()
            current.silenced -> player.resumeLive()
            else -> pause()
        }
    }

    /**
     * Pause: the picture stands at once and the server is asked to hold the stream (12). Only while
     * the picture is there. A refusal plays on live with its reason.
     */
    fun pause() {
        val current = mutable.value
        val channel = current.channelId ?: return
        if (current.error != null || current.paused || !picture) return
        onServer = true
        // Behind live the lag stood still until now; from here it grows.
        behindAt = clock()
        player.pauseLive()
        mutable.update { it.copy(paused = true, silenced = false, refused = null, backToLive = false, pauseLost = false) }
        ask(channel, LivePauseWish.Paused)
    }

    /** Plays on from where the picture stands: behind live once the server holds the pause. */
    fun resume() {
        val current = mutable.value
        val channel = current.channelId ?: return
        if (!current.paused) return
        player.resumeLive()
        behindBase = behindNow()
        behindAt = clock()
        mutable.update { it.copy(paused = false, silenced = false, behindMs = behindBase) }
        if (onServer) ask(channel, LivePauseWish.Playing)
    }

    /** Fast-forward, «Zu Live»: the server ends the pause, then the live edge is asked for (12.1). */
    fun live() {
        val current = mutable.value
        val channel = current.channelId ?: return
        if (!onServer || current.error != null) return
        onServer = false
        reset()
        mutable.value = LiveTvState(channelId = channel)
        edgeRefetchAt = null
        disturbed()
        val mine = round
        // «Zu Live» does not wait for a pause call that hangs on a slow server: it is called off.
        calls?.cancel()
        calls = scope.launch {
            pauses.set(channel, playerId, LivePauseWish.Live)
            // The stream asked for after the answer is live (another try at once would continue the pause).
            if (mine == round) open()
        }
        armHint()
    }

    /** Leaving the full screen ends the request (and a pause on the server). */
    fun stop() {
        reset()
        mutable.value = LiveTvState()
    }

    /** The controller is gone: stop and release the player. */
    fun close() {
        stop()
        player.release()
    }

    /** Asks the server for [wish] after the calls before; an answer for an earlier channel or pause counts for nothing. */
    private fun ask(channel: Long, wish: LivePauseWish) {
        val mine = round
        val before = calls
        calls = scope.launch {
            before?.join()
            if (mine != round) return@launch
            val answer = pauses.set(channel, playerId, wish)
            if (mine == round) onAnswer(channel, wish, answer)
        }
    }

    private fun onAnswer(channel: Long, wish: LivePauseWish, answer: LivePauseAnswer) {
        when (answer) {
            is LivePauseAnswer.Held -> if (answer.state == LivePauseState.Live) {
                // No pause of the player (any more): its stream ends and comes back live.
                endPause()
                mutable.update { it.copy(behind = false, behindMs = 0, pauseEnd = null) }
            } else {
                behindBase = answer.behindMs
                behindAt = clock()
                mutable.update { it.copy(behind = true, behindMs = answer.behindMs, pauseEnd = answer.end) }
                beat(channel)
            }
            is LivePauseAnswer.Refused -> if (wish == LivePauseWish.Paused && !mutable.value.behind) {
                Log.i(TAG, "pause refused", "reason" to answer.reason.name)
                playOnLive()
                mutable.update { it.copy(refused = answer.reason) }
            }
            // 404 or no answer to the first pause: nothing holds it, the picture plays on live. Later
            // the stream tells (its end, its next answer).
            LivePauseAnswer.Gone, LivePauseAnswer.Failed -> if (wish == LivePauseWish.Paused && !mutable.value.behind) {
                Log.i(TAG, "pause not taken", "answer" to answer.toString())
                playOnLive()
            }
        }
    }

    /** The pause did not start: the picture plays on, at the live edge. */
    private fun playOnLive() {
        endPause()
        if (mutable.value.paused) player.resumeLive()
        mutable.update { it.copy(paused = false, behind = false, behindMs = 0, pauseEnd = null) }
    }

    /** The sign of life (D6): the state of the pause again every [PAUSE_BEAT_MS] while the server holds it. */
    private fun beat(channel: Long) {
        if (beatJob?.isActive == true) return
        beatJob = scope.launch {
            while (onServer) {
                delay(PAUSE_BEAT_MS)
                if (!onServer) break
                ask(channel, if (mutable.value.paused) LivePauseWish.Paused else LivePauseWish.Playing)
            }
        }
    }

    /** The lag now: it grows while the picture stands. */
    private fun behindNow(): Long {
        val current = mutable.value
        if (!current.behind) return 0
        return behindBase + if (current.paused) clock() - behindAt else 0
    }

    /** Nothing holds a pause any more on this device's side. */
    private fun endPause() {
        onServer = false
        beatJob?.cancel()
        beatJob = null
    }

    /**
     * A pause the server holds ends (another channel, leaving, a message), without waiting for the
     * answer. It goes after the calls on their way, so a pause sent before cannot reach the server
     * after its end and stay there.
     */
    private fun dropPause() {
        val channel = mutable.value.channelId
        val before = calls
        if (onServer && channel != null) {
            leave.launch {
                before?.join()
                pauses.set(channel, playerId, LivePauseWish.Live)
            }
        }
        endPause()
    }

    private fun open() {
        val channel = mutable.value.channelId ?: return
        val base = streamUrl(channel)
        if (base == null) {
            fail(LiveTvError.SignedOut)
            return
        }
        loadId = ++loads
        val url = withQuery(base, prev, next, codecs())
        val headers = mapOf(PLAYER_HEADER to playerId)
        ready = false
        picture = false
        speed = 1f
        player.open(url, loadId, headers)
        // A new request in a pause (the network broke): the server goes on holding it, the picture waits.
        if (mutable.value.paused) player.pauseLive() else armHint()
    }

    private fun onEvent(event: LiveTvEvent) {
        when (event) {
            // A first frame before the request is ready may be a late callback of the one before.
            LiveTvEvent.FirstFrame -> if (ready) onPicture()
            // Ready: the renderers have what they need (also a channel without picture).
            is LiveTvEvent.Buffering -> if (event.buffering) {
                // Paused, a new request has no picture until the pause plays on: no dropout.
                if (!mutable.value.paused) onStall()
            } else {
                ready = true
                onPicture()
            }
            // Handled for every request in the collector.
            is LiveTvEvent.Paused -> Unit
            LiveTvEvent.Ended -> {
                Log.i(TAG, "stream ended", "retries" to retries)
                recover(LiveTvError.Disturbed)
            }
            is LiveTvEvent.Answered -> onAnswered(event.behindSeconds)
            is LiveTvEvent.Failed -> {
                Log.i(TAG, "stream failed", "failure" to event.failure.name, "status" to event.httpStatus, "code" to event.code)
                if (event.code == SLOTS_BUSY) mutable.update { it.copy(running = event.channels) }
                val final = finalError(event)
                if (final != null) fail(final) else recover(
                    when (event.code) {
                        SLOTS_BUSY -> LiveTvError.SlotsBusy
                        NO_SIGNAL -> LiveTvError.NoSignal
                        else -> LiveTvError.Disturbed
                    },
                    // Too many requests of this player: the next one not at once and not after 0.5 s.
                    firstWait = if (event.httpStatus == HTTP_TOO_MANY_REQUESTS) TOO_MANY_FIRST_WAIT else 0,
                )
            }
        }
    }

    /**
     * The server answered the request (12): more than 0 behind live goes on with the pause of the
     * player; 0 is live, so a pause the device knew is over: after a stopped store played out
     * «Weiter geht es live», else «Pause verloren».
     */
    private fun onAnswered(behindSeconds: Long) {
        val current = mutable.value
        if (behindSeconds > 0) {
            onServer = true
            behindBase = behindSeconds * 1_000
            behindAt = clock()
            mutable.update { it.copy(behind = true, behindMs = behindBase) }
            current.channelId?.let(::beat)
            if (current.paused) {
                // Paused, the request carries only null packets: it is there, nothing is disturbed.
                giveUpJob?.cancel()
                giveUpJob = null
                hintJob?.cancel()
                hintJob = null
                disturbedSince = null
                retries = 0
                mutable.update { it.copy(loading = false) }
            }
            return
        }
        if (!onServer && !current.behind) return
        Log.i(TAG, "live again after a pause", "end" to current.pauseEnd?.name)
        endPause()
        if (current.paused) player.resumeLive()
        mutable.update {
            it.copy(paused = false, behind = false, behindMs = 0, pauseEnd = null, backToLive = current.pauseEnd != null, pauseLost = current.pauseEnd == null)
        }
    }

    private fun onPicture() {
        giveUpJob?.cancel()
        giveUpJob = null
        if (disturbedSince != null && steadyJob?.isActive != true) {
            steadyJob = scope.launch {
                delay(STEADY_MS)
                disturbedSince = null
                retries = 0
            }
        }
        hintJob?.cancel()
        hintJob = null
        picture = true
        mutable.update { it.copy(playing = !paused, silenced = paused && !it.paused, loading = false, error = null, running = emptyList()) }
        if (edgeJob?.isActive != true) edgeJob = scope.launch { keepLiveEdge() }
    }

    /** A dropout: the last picture stands, after a second the hint (5.7); the request stays open. */
    /**
     * While paused or silenced the picture does not count as playing (the screen may sleep) and the
     * rule «Abstand zu Live halten» treats the player as behind live: no speed, no new request
     * that would take the sound back. Standing without Pause pressed, the picture is silenced.
     */
    private fun onPaused(now: Boolean) {
        paused = now
        if (picture) mutable.update { it.copy(playing = !paused, silenced = paused && !it.paused) }
    }

    private fun onStall() {
        edgeJob?.cancel()
        edgeJob = null
        picture = false
        mutable.update { it.copy(playing = false, silenced = false) }
        disturbed()
        armHint()
    }

    /**
     * The picture went (or the start began): from the first such moment the message comes after
     * [GIVE_UP_MS], also while a request is still open then; a picture that holds [STEADY_MS] ends the
     * sequence.
     */
    private fun disturbed() {
        steadyJob?.cancel()
        steadyJob = null
        val since = disturbedSince ?: clock().also {
            disturbedSince = it
            retries = 0
            pending = LiveTvError.Disturbed
        }
        if (giveUpJob?.isActive == true) return
        giveUpJob = scope.launch {
            delay((since + GIVE_UP_MS - clock()).coerceAtLeast(0))
            fail(pending)
        }
    }

    private fun armHint() {
        if (mutable.value.loading || hintJob?.isActive == true) return
        hintJob = scope.launch {
            delay(LOADING_HINT_MS)
            mutable.update { if (it.playing || it.error != null) it else it.copy(loading = true) }
        }
    }

    /**
     * The request ended or failed in a way a new one may mend: ask again after the next wait of the
     * sequence. When the next attempt would come [GIVE_UP_MS] or later after the picture went, none
     * follows: [error] shows at that mark. [firstWait]: the sequence goes on from at least this step
     * of [WAITS_MS] (429).
     */
    private fun recover(error: LiveTvError, firstWait: Int = 0) {
        endRequest()
        disturbed()
        retries = maxOf(retries, firstWait)
        pending = error
        val now = clock()
        val since = disturbedSince ?: now
        val wait = WAITS_MS[minOf(retries, WAITS_MS.lastIndex)]
        mutable.update { it.copy(playing = false, silenced = false) }
        armHint()
        // No attempt at or after the mark: the message comes there.
        if (now + wait - since >= GIVE_UP_MS) return
        retries++
        retryJob = scope.launch {
            delay(wait)
            open()
        }
    }

    /** The message; no attempt follows until [retry] or [start]. A pause ends with it. */
    private fun fail(error: LiveTvError) {
        dropPause()
        endRequest()
        giveUpJob?.cancel()
        giveUpJob = null
        steadyJob?.cancel()
        steadyJob = null
        hintJob?.cancel()
        hintJob = null
        mutable.update { it.copy(playing = false, silenced = false, loading = false, error = error, paused = false, behind = false, behindMs = 0, pauseEnd = null) }
    }

    /** Every [EDGE_CHECK_MS] while the picture runs: the speed of [LiveEdgeRule], or a new request. */
    private suspend fun keepLiveEdge() {
        val recent = ArrayDeque<Long>(EDGE_WINDOW)
        while (true) {
            delay(EDGE_CHECK_MS)
            // A buffer fed in bursts jumps between checks: its lowest value of the last checks decides.
            recent.addLast(player.aheadMs)
            if (recent.size > EDGE_WINDOW) recent.removeFirst()
            val ahead = recent.min()
            val behind = mutable.value.behind
            if (behind) mutable.update { it.copy(behindMs = behindNow()) }
            // Behind live (after a pause) the rule rests (11.1).
            when (val decision = LiveEdgeRule.decide(ahead, player.speedFixed, live = !paused && !behind)) {
                is LiveEdgeDecision.Speed -> if (decision.speed != speed) {
                    speed = decision.speed
                    player.setSpeed(decision.speed)
                }
                LiveEdgeDecision.Refetch -> {
                    val now = clock()
                    val last = edgeRefetchAt
                    if (last == null || now - last >= EDGE_REFETCH_GAP_MS) {
                        Log.i(TAG, "buffer ran away from live, asking again", "aheadms" to ahead)
                        edgeRefetchAt = now
                        endRequest()
                        mutable.update { it.copy(playing = false, silenced = false) }
                        disturbedSince = null
                        disturbed()
                        open()
                        return
                    }
                }
            }
        }
    }

    private fun endRequest() {
        picture = false
        retryJob?.cancel()
        retryJob = null
        edgeJob?.cancel()
        edgeJob = null
        if (loadId != NO_LOAD) player.stop()
        loadId = NO_LOAD
    }

    private fun reset() {
        held = false
        dropPause()
        round++
        endRequest()
        giveUpJob?.cancel()
        giveUpJob = null
        steadyJob?.cancel()
        steadyJob = null
        hintJob?.cancel()
        hintJob = null
        disturbedSince = null
        retries = 0
    }

    companion object {
        private const val TAG = "livetv"
        private const val HTTP_CONFLICT = 409
        private val CLIENT_ERRORS = 400..499
        private const val HTTP_UNSUPPORTED_MEDIA_TYPE = 415
        private const val HTTP_TOO_MANY_REQUESTS = 429
        private const val SLOTS_BUSY = "live_slots_busy"
        private const val NO_SIGNAL = "live_no_signal"

        /** One value per player instance (contract 1.59.0, `LivePlayerHeader`). */
        const val PLAYER_HEADER = "X-Slouchcat-Player"
        private const val PLAYER_ID_LENGTH = 22
        private val PLAYER_ID_CHARS = ('A'..'Z') + ('a'..'z') + ('0'..'9')

        /** A random `X-Slouchcat-Player` value (`[A-Za-z0-9_-]{1,64}`). */
        fun newPlayerId(random: java.util.Random = java.security.SecureRandom()): String =
            String(CharArray(PLAYER_ID_LENGTH) { PLAYER_ID_CHARS[random.nextInt(PLAYER_ID_CHARS.size)] })

        /** [base] with the query of the stream request: `prev`, `next`, `codecs` where given. */
        internal fun withQuery(base: String, prev: Long?, next: Long?, codecs: String?): String {
            if (prev == null && next == null && codecs == null) return base
            val url = base.toHttpUrlOrNull() ?: return base
            return url.newBuilder().apply {
                prev?.let { addQueryParameter("prev", it.toString()) }
                next?.let { addQueryParameter("next", it.toString()) }
                codecs?.let { addQueryParameter("codecs", it) }
            }.build().toString()
        }

        /**
         * The waits before the attempts after a disturbance (5.7): at once, 0.5, 1, 2 s, then every
         * 5 s (the last one repeats).
         */
        val WAITS_MS = listOf(0L, 500L, 1_000L, 2_000L, 5_000L)

        /**
         * 429 `live_too_many_requests` (the server counts 20 requests of a player in 10 s) goes on
         * from the step of 2 s of [WAITS_MS]: then every 5 s. The server sends no `Retry-After`.
         */
        private val TOO_MANY_FIRST_WAIT = WAITS_MS.indexOf(2_000L)

        /** After this long without a picture the message with «Nochmals» (5.7). */
        const val GIVE_UP_MS = 60_000L

        /**
         * The picture counts as back once it held this long: only then the sequence starts anew
         * (the server's rule in concept 20.1). A source that is ready and ends at once stays in the
         * sequence instead of being asked again without pause.
         */
        const val STEADY_MS = 10_000L

        /** «Sender wird geladen» after this long without a picture (11.1, plan E.2). */
        const val LOADING_HINT_MS = 1_000L

        /** How often the rule «Abstand zu Live halten» reads the buffer. */
        const val EDGE_CHECK_MS = 1_000L

        /** The rule decides on the lowest buffer of this many last checks. */
        const val EDGE_WINDOW = 5

        /**
         * The rule asks again at most once in this time: a channel whose start burst alone is above
         * the limit would otherwise be asked again without end (K31-N-05).
         */
        const val EDGE_REFETCH_GAP_MS = 60_000L

        /** The sign of life of a pause (D6: the server ends it after 90 s without one). */
        const val PAUSE_BEAT_MS = 30_000L

        /** Matches no event, not even those of [LiveTvPlayer.stop]. */
        private const val NO_LOAD = -1L

        /**
         * The failures another attempt cannot change: they end at once (K31-N-05, concept 20.1). Of
         * the client's refusals only `live_slots_busy` and 429 (B.12: like 5xx) are worth another
         * attempt; a 409 with another or no readable code and every other 4xx end, too. A stream the
         * device cannot decode or read, and 415 `live_not_playable`, read the same on the next
         * request. The network, the server's own failures (5xx) and the end of a body stay in the
         * sequence.
         */
        internal fun finalError(failed: LiveTvEvent.Failed): LiveTvError? {
            when (failed.failure) {
                EngineFailure.VideoDecoder, EngineFailure.AudioDecoder, EngineFailure.Container -> return LiveTvError.NotPlayable
                EngineFailure.Network, EngineFailure.Refused, EngineFailure.Other -> Unit
            }
            return when (failed.httpStatus) {
                null -> null
                401 -> LiveTvError.SignedOut
                426 -> LiveTvError.AppTooOld
                404 -> LiveTvError.NotAllowed
                403 -> if (failed.code == "watch_limit_reached") LiveTvError.WatchLimit else LiveTvError.NotAllowed
                HTTP_CONFLICT -> when (failed.code) {
                    SLOTS_BUSY -> null
                    "stream_limit_reached" -> LiveTvError.StreamLimit
                    "sandbox" -> LiveTvError.Sandbox
                    "live_conversions_busy" -> LiveTvError.ConversionsBusy
                    else -> LiveTvError.Disturbed
                }
                HTTP_UNSUPPORTED_MEDIA_TYPE -> LiveTvError.NotPlayable
                HTTP_TOO_MANY_REQUESTS -> null
                in CLIENT_ERRORS -> LiveTvError.Disturbed
                else -> null
            }
        }
    }
}
