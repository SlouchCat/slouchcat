package com.slouchcat.core.player.testing

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveDecision
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveImageRef
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveSessionTracks
import com.slouchcat.core.api.generated.models.LiveTuneRequest
import com.slouchcat.core.api.generated.models.LiveZapList
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.player.LiveServer
import kotlinx.coroutines.CompletableDeferred

/*
 * The fakes of live TV (concept 28 stage 1a, the list, direction and zap overlay of stage 3) for the tests of :core:player and both apps: a live
 * server that answers what a test sets, and channels with invented names (never real stations).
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
    private var tunes = 0

    /** The state of a new tune (`live` at once, or `starting`). */
    var tuneState: LiveSessionState = LiveSessionState.LIVE
    var createAnswer: (Long) -> ApiResult<LiveSession> = { channel -> ApiResult.Ok(session("s-1", ++tunes, channel, tuneState)) }
    var tuneAnswer: (String, Long) -> ApiResult<LiveSession> = { id, channel -> ApiResult.Ok(session(id, ++tunes, channel, tuneState)) }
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

    override suspend fun heartbeat(sessionId: String, playing: Boolean, zapUiOpen: Boolean): ApiResult<LiveHeartbeat> {
        calls += "beat:$sessionId:$playing"
        this.zapUiOpen += zapUiOpen
        return heartbeatAnswer()
    }

    override suspend fun end(sessionId: String): ApiResult<Unit> {
        calls += "end:$sessionId"
        return ApiResult.Ok(Unit)
    }

    override fun absolute(path: String): String = "http://server.test$path"

    fun count(prefix: String) = calls.count { it.startsWith(prefix) }

    companion object {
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
