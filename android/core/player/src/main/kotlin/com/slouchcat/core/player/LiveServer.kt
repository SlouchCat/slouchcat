package com.slouchcat.core.player

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveHeartbeatRequest
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.api.generated.models.LiveSessionRequest
import com.slouchcat.core.api.generated.models.LiveTuneRequest
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import okhttp3.Call
import okhttp3.HttpUrl

/**
 * The operations of a live session (concept 28 `04` 9, T-9, T-21; contract 1.46.0), the seam of the
 * tests. The server decides the way (original, audio or video transcode) from what the device
 * reports and answers a playlist with the live token `lt` (rule 12); the heartbeat keeps the
 * session alive, never a segment request.
 */
interface LiveServer {
    /** `createLiveSession`: opens the session on [channelId]; waits up to 3 s for the first segment. */
    suspend fun create(channelId: Long, capabilities: PlaybackCapabilities?): ApiResult<LiveSession>

    /** `tuneLiveSession`: another channel in the same session (a new `tune` and `playlistUrl`). */
    suspend fun tune(sessionId: String, channelId: Long): ApiResult<LiveSession>

    /** `heartbeatLiveSession`: every `heartbeatSeconds`; 410 `live_session_gone` when the session ended. */
    suspend fun heartbeat(sessionId: String, playing: Boolean): ApiResult<LiveHeartbeat>

    /** `endLiveSession`. */
    suspend fun end(sessionId: String): ApiResult<Unit>

    /** A path of the server (the playlist) as an absolute address on its own origin. */
    fun absolute(path: String): String?
}

/** [LiveServer] over the generated client and the shared HTTP client of the app. */
class ApiLiveServer(
    private val api: ApiCaller,
    private val http: Call.Factory,
    /** The server of the session; `null` once signed out (a last end after the sign-out ends quietly). */
    private val server: () -> HttpUrl?,
) : LiveServer {
    private suspend fun <T : Any> live(block: (LiveApi) -> T?): ApiResult<T> {
        val base = server() ?: return ApiResult.SignedOut
        return api.call("live") { block(SlouchcatApi.create(::LiveApi, base, http)) }
    }

    override suspend fun create(channelId: Long, capabilities: PlaybackCapabilities?) =
        live { it.createLiveSession(LiveSessionRequest(channelId = channelId, capabilities = capabilities)) }

    override suspend fun tune(sessionId: String, channelId: Long) = live { it.tuneLiveSession(sessionId, LiveTuneRequest(channelId)) }

    override suspend fun heartbeat(sessionId: String, playing: Boolean) = live { it.heartbeatLiveSession(sessionId, LiveHeartbeatRequest(playing = playing)) }

    override suspend fun end(sessionId: String) = live { it.endLiveSession(sessionId) }

    override fun absolute(path: String): String? = server()?.let { ServerPaths.absolute(it, path) }
}
