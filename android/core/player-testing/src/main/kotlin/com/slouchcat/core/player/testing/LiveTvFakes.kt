package com.slouchcat.core.player.testing

import com.slouchcat.core.player.EngineFailure
import com.slouchcat.core.player.LiveAudioTrack
import com.slouchcat.core.player.LivePauseAnswer
import com.slouchcat.core.player.LivePauseCalls
import com.slouchcat.core.player.LivePauseState
import com.slouchcat.core.player.LivePauseWish
import com.slouchcat.core.player.LiveTvEvent
import com.slouchcat.core.player.LiveTvPlayer
import com.slouchcat.core.player.LiveTvSignal
import com.slouchcat.core.player.PlayerEngine
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow

/**
 * A live TV player without Media3: it records every request and speed; a test says what happens
 * ([picture], [stall], [end], [fail]) and sets the buffer ([aheadMs]) and a fixed speed. Like
 * [com.slouchcat.core.player.LiveTvEngine] it numbers its requests; after [stop] its events belong
 * to no request. [answered] is the server's answer to the request (how far behind live it starts).
 * Its sound tracks are [audio] as the test sets them; [selectAudio] records the choice and marks it.
 */
class FakeLiveTvPlayer : LiveTvPlayer {
    val signals = MutableSharedFlow<LiveTvSignal>(extraBufferCapacity = 64)
    override val events = signals
    private var current = PlayerEngine.NO_LOAD

    /** The number of the current request (to send a late event of an old one in a test). */
    val load: Long get() = current

    /** Every address opened, in order. */
    val opens = mutableListOf<String>()

    /** The headers of every request, in the order of [opens]. */
    val headers = mutableListOf<Map<String, String>>()

    /** Every speed the controller set, in order. */
    val speeds = mutableListOf<Float>()
    var stops = 0

    /** What was asked of the player, in order: `open`, `pause`, `resume`, `stop`, `background`. */
    val calls = mutableListOf<String>()
    var released = false
    override var aheadMs = 0L
    override var speedFixed = false

    fun emit(event: LiveTvEvent, load: Long = current) {
        signals.tryEmit(LiveTvSignal(load, event))
    }

    override fun open(url: String, load: Long, headers: Map<String, String>) {
        current = load
        opens += url
        this.headers += headers
        calls += "open"
        // Like Media3: a new request plays (playWhenReady) again.
        if (held) emit(LiveTvEvent.Paused(false))
        held = false
        emit(LiveTvEvent.Buffering(true))
    }

    /** [pauseLive] holds the picture until [resumeLive] or the next [open]. */
    private var held = false

    override fun pauseLive() {
        calls += "pause"
        held = true
        emit(LiveTvEvent.Paused(true))
    }

    override fun resumeLive() {
        calls += "resume"
        held = false
        emit(LiveTvEvent.Paused(false))
    }

    /** The server answered the request: it starts [behindSeconds] behind live (0: live). */
    fun answered(behindSeconds: Long = 0) = emit(LiveTvEvent.Answered(behindSeconds))

    /** The player is ready and the first picture of the request is there. */
    fun picture() {
        emit(LiveTvEvent.Buffering(false))
        emit(LiveTvEvent.FirstFrame)
    }

    /** A dropout: the player waits for data, the request stays open. */
    fun stall() = emit(LiveTvEvent.Buffering(true))

    /** The player paused itself or another app took the sound ([paused]), or it plays again. */
    fun pause(paused: Boolean) = emit(LiveTvEvent.Paused(paused))

    /** The body of the request ended. */
    fun end() = emit(LiveTvEvent.Ended)

    /** The request failed; with [status] the server refused it with the problem [code] (and its [channels]). */
    fun fail(status: Int? = null, code: String? = null, channels: List<Long> = emptyList()) =
        emit(LiveTvEvent.Failed(if (status == null) EngineFailure.Network else EngineFailure.Refused, status, code, channels))

    override fun setSpeed(speed: Float) {
        speeds += speed
    }

    override val audio = MutableStateFlow<List<LiveAudioTrack>>(emptyList())

    /** Every sound track chosen, by its index. */
    val audioChoices = mutableListOf<Int>()

    override fun selectAudio(index: Int) {
        audioChoices += index
        audio.value = audio.value.mapIndexed { n, track -> track.copy(selected = n == index) }
    }

    override fun stop() {
        current = PlayerEngine.NO_LOAD
        stops++
        calls += "stop"
    }

    override fun background() {
        calls += "background"
    }

    override fun release() {
        released = true
    }
}

/**
 * `setLivePause` without a server: records every call and answers with [answer] (by default the
 * pause holds: `paused` paused, `playing` behind live, `live` live, each [behindMs] behind live).
 */
class FakeLivePauseCalls : LivePauseCalls {
    /** Every call: the channel and the wish, in order. */
    val calls = mutableListOf<Pair<Long, LivePauseWish>>()

    /** The `X-Slouchcat-Player` of every call. */
    val players = mutableListOf<String>()

    var behindMs = 0L
    var answer: (LivePauseWish) -> LivePauseAnswer = { wish ->
        when (wish) {
            LivePauseWish.Paused -> LivePauseAnswer.Held(LivePauseState.Paused, behindMs)
            LivePauseWish.Playing -> LivePauseAnswer.Held(LivePauseState.Behind, behindMs)
            LivePauseWish.Live -> LivePauseAnswer.Held(LivePauseState.Live, 0)
        }
    }

    /** The wishes only, in order. */
    val wishes: List<LivePauseWish> get() = calls.map { it.second }

    override suspend fun set(channelId: Long, playerId: String, wish: LivePauseWish): LivePauseAnswer {
        calls += channelId to wish
        players += playerId
        return answer(wish)
    }
}
