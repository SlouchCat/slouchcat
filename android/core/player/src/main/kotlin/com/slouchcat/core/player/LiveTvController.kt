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
    /** Pause pressed: the picture stands, the reception goes on into the pause store (12.1). */
    val paused: Boolean = false,
    /** How the pause store keeps the pause; `null` at the live edge. Behind live while set. */
    val pause: LivePauseInfo? = null,
    /** How far the picture is behind live, in milliseconds, while [behind]. */
    val behindMs: Long = 0,
    /** «Pause-Speicher voll»: the reception ended, the store keeps what it has (12.2). */
    val pauseFull: Boolean = false,
    /** The kept part played and the picture is live again: «Weiter geht es live» (12.2). */
    val backToLive: Boolean = false,
) {
    /** «hinter Live»: the picture plays (or stands) from the pause store. */
    val behind: Boolean get() = pause != null
}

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
 * Pause (concept 31, 12): [pause] stands the picture while the player's pause store goes on
 * receiving; [resume] plays on behind live; [live] (or another channel, leaving) discards the store
 * and asks for the live edge again. Behind live the rule «Abstand zu Live» rests, a broken request
 * is asked again as the next piece of the store (what is kept stays and plays), and when the
 * attempts end or a refusal comes the reception ends: the kept part plays to its end, then the
 * message shows. A full store ends the reception; after its kept part the picture goes live again
 * with [LiveTvState.backToLive].
 */
class LiveTvController(
    private val scope: CoroutineScope,
    private val player: LiveTvPlayer,
    private val streamUrl: (channelId: Long) -> String?,
    private val clock: () -> Long = { System.nanoTime() / 1_000_000 },
    private val codecs: () -> String? = { null },
    val playerId: String = newPlayerId(),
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

    /** The pause store holds the pause (from [pause] to [live], another channel or leaving). */
    private var behind = false

    /** Behind live, the reception ended for this message: it shows once the kept part played. */
    private var atDrain: LiveTvError? = null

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

    /** Play/Pause (11.5). */
    fun togglePause() = if (mutable.value.paused) resume() else pause()

    /**
     * Pause: the picture stands, the reception goes on into the pause store (12.1). Only while the
     * picture is there.
     */
    fun pause() {
        val current = mutable.value
        if (current.channelId == null || current.error != null || current.paused || !picture) return
        behind = true
        val info = player.pauseLive()
        mutable.update { it.copy(paused = true, pause = info, behindMs = player.behindMs, backToLive = false) }
    }

    /** Plays on from the pause store, behind live. */
    fun resume() {
        if (!mutable.value.paused) return
        player.resumeLive()
        mutable.update { it.copy(paused = false) }
    }

    /** Fast-forward: back to the live edge (12.1: the store is discarded, a warm switch to the same channel). */
    fun live() {
        val current = mutable.value
        val channel = current.channelId ?: return
        if (!behind || current.error != null) return
        goLive(channel, backToLive = false)
    }

    private fun goLive(channel: Long, backToLive: Boolean) {
        reset()
        mutable.value = LiveTvState(channelId = channel, backToLive = backToLive)
        edgeRefetchAt = null
        disturbed()
        open()
    }

    /** Leaving the full screen ends the request. */
    fun stop() {
        reset()
        mutable.value = LiveTvState()
    }

    /** The controller is gone: stop and release the player. */
    fun close() {
        stop()
        player.release()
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
        if (behind) {
            // The kept part stays and plays; the new request is the store's next piece.
            player.reconnect(url, loadId, headers)
            return
        }
        ready = false
        picture = false
        speed = 1f
        player.open(url, loadId, headers)
        armHint()
    }

    private fun onEvent(event: LiveTvEvent) {
        when (event) {
            // A first frame before the request is ready may be a late callback of the one before.
            LiveTvEvent.FirstFrame -> if (ready) onPicture()
            // Ready: the renderers have what they need (also a channel without picture).
            is LiveTvEvent.Buffering -> if (event.buffering) {
                onStall()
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
            LiveTvEvent.Receiving -> if (behind) onReceiving()
            LiveTvEvent.PauseFull -> {
                Log.i(TAG, "pause store full, reception ended")
                retryJob?.cancel()
                retryJob = null
                giveUpJob?.cancel()
                giveUpJob = null
                mutable.update { it.copy(pauseFull = true) }
            }
            LiveTvEvent.Drained -> onDrained()
            is LiveTvEvent.Failed -> {
                Log.i(TAG, "stream failed", "failure" to event.failure.name, "status" to event.httpStatus, "code" to event.code)
                if (event.code == SLOTS_BUSY && !behind) mutable.update { it.copy(running = event.channels) }
                val final = finalError(event)
                // Behind live a refusal of the request ends the reception; the kept part still plays.
                val keep = behind && (event.failure == EngineFailure.Network || event.failure == EngineFailure.Refused)
                if (final != null) fail(final, keep) else recover(
                    when (event.code) {
                        SLOTS_BUSY -> LiveTvError.SlotsBusy
                        NO_SIGNAL -> LiveTvError.NoSignal
                        else -> LiveTvError.Disturbed
                    },
                )
            }
        }
    }

    /** Behind live the request delivers again: the sequence of attempts ends as with a picture. */
    private fun onReceiving() {
        giveUpJob?.cancel()
        giveUpJob = null
        if (disturbedSince != null && steadyJob?.isActive != true) {
            steadyJob = scope.launch {
                delay(STEADY_MS)
                disturbedSince = null
                retries = 0
            }
        }
    }

    /** The kept part is played and nothing more comes: the message, or live again (12.2). */
    private fun onDrained() {
        val channel = mutable.value.channelId ?: return
        if (!behind) {
            recover(LiveTvError.Disturbed)
            return
        }
        val error = atDrain
        if (error != null) {
            fail(error, keepPause = false)
        } else {
            Log.i(TAG, "pause played, back to live")
            goLive(channel, backToLive = true)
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
        mutable.update { it.copy(playing = !paused, loading = false, error = null, running = emptyList()) }
        if (edgeJob?.isActive != true) edgeJob = scope.launch { keepLiveEdge() }
    }

    /** A dropout: the last picture stands, after a second the hint (5.7); the request stays open. */
    /**
     * While paused or silenced the picture does not count as playing (the screen may sleep) and the
     * rule «Abstand zu Live halten» treats the player as behind live: no speed, no new request
     * that would take the sound back.
     */
    private fun onPaused(now: Boolean) {
        paused = now
        if (picture) mutable.update { it.copy(playing = !paused) }
    }

    private fun onStall() {
        edgeJob?.cancel()
        edgeJob = null
        picture = false
        mutable.update { it.copy(playing = false) }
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
     * follows: [error] shows at that mark.
     */
    private fun recover(error: LiveTvError) {
        if (behind) {
            recoverBehind(error)
            return
        }
        endRequest()
        disturbed()
        pending = error
        val now = clock()
        val since = disturbedSince ?: now
        val wait = WAITS_MS[minOf(retries, WAITS_MS.lastIndex)]
        mutable.update { it.copy(playing = false) }
        armHint()
        // No attempt at or after the mark: the message comes there.
        if (now + wait - since >= GIVE_UP_MS) return
        retries++
        retryJob = scope.launch {
            delay(wait)
            open()
        }
    }

    /**
     * Behind live: the request ended or failed, the player plays on from the store. The same
     * sequence of attempts asks again as the store's next piece; at its mark the reception ends.
     */
    private fun recoverBehind(error: LiveTvError) {
        retryJob?.cancel()
        retryJob = null
        disturbed()
        pending = error
        val now = clock()
        val since = disturbedSince ?: now
        val wait = WAITS_MS[minOf(retries, WAITS_MS.lastIndex)]
        if (now + wait - since >= GIVE_UP_MS) return
        retries++
        retryJob = scope.launch {
            delay(wait)
            open()
        }
    }

    /**
     * The message; no attempt follows until [retry] or [start]. [keepPause]: behind live the
     * reception ends but the kept part plays to its end first, then the message shows.
     */
    private fun fail(error: LiveTvError, keepPause: Boolean = behind) {
        if (keepPause) {
            Log.i(TAG, "reception ended behind live", "error" to error.name)
            retryJob?.cancel()
            retryJob = null
            giveUpJob?.cancel()
            giveUpJob = null
            steadyJob?.cancel()
            steadyJob = null
            atDrain = error
            player.endReception()
            return
        }
        behind = false
        atDrain = null
        endRequest()
        giveUpJob?.cancel()
        giveUpJob = null
        steadyJob?.cancel()
        steadyJob = null
        hintJob?.cancel()
        hintJob = null
        mutable.update { it.copy(playing = false, loading = false, error = error, paused = false, pause = null, behindMs = 0, pauseFull = false) }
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
            if (behind) mutable.update { it.copy(behindMs = player.behindMs) }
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
                        mutable.update { it.copy(playing = false) }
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
        behind = false
        atDrain = null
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
