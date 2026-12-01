package com.slouchcat.core.player

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.infrastructure.ApiResponse
import com.slouchcat.core.api.generated.infrastructure.ClientError
import com.slouchcat.core.api.generated.infrastructure.ClientException
import com.slouchcat.core.api.generated.infrastructure.ServerError
import com.slouchcat.core.api.generated.infrastructure.ServerException
import com.slouchcat.core.api.generated.infrastructure.Success
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveHeartbeatRequest
import com.slouchcat.core.api.generated.models.LiveSeekRequest
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.api.generated.models.LiveSessionRequest
import com.slouchcat.core.api.generated.models.LiveTuneRequest
import com.slouchcat.core.api.generated.models.LiveZapList
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.api.log.Log
import okhttp3.Call
import okhttp3.HttpUrl

/**
 * The operations of a live session (concept 28 `04` 9, T-9, T-21; contract 1.46.0), the seam of the
 * tests. The server decides the way (original, audio or video transcode) from what the device
 * reports and answers a playlist with the live token `lt` (rule 12); the heartbeat keeps the
 * session alive, never a segment request.
 *
 * Since contract 1.50.0 (stage 3, `05` 6) the client names the list it switches through
 * ([LiveZapList]), the direction of a tune and whether its channel list or zap overlay is open; the
 * server alone chooses what it preloads. A server before 1.50.0 ignores the three (it reads no field
 * it does not know), so the session runs there as before.
 */
interface LiveServer {
    /** `createLiveSession`: opens the session on [channelId]; waits up to 3 s for the first segment. */
    suspend fun create(channelId: Long, capabilities: PlaybackCapabilities?, zapList: LiveZapList? = null): ApiResult<LiveSession>

    /** `tuneLiveSession`: another channel in the same session (a new `tune` and `playlistUrl`). */
    suspend fun tune(sessionId: String, channelId: Long, direction: LiveTuneRequest.Direction? = null, zapList: LiveZapList? = null): ApiResult<LiveSession>

    /**
     * `heartbeatLiveSession`: every `heartbeatSeconds`; 410 `live_session_gone` when the session
     * ended. [zapUiOpen]: the channel list or the zap overlay of the player is open (sent only then).
     * [positionDateTime]: where playback stands in the session buffer, Unix ms (contract 1.51.0, only
     * with a buffer; an older server ignores it).
     */
    suspend fun heartbeat(sessionId: String, playing: Boolean, zapUiOpen: Boolean = false, positionDateTime: Long? = null): ApiResult<LiveHeartbeat>

    /**
     * `seekLiveSession` (contract 1.51.0, `05` 4.5): play from [positionDateTime] of the own session
     * buffer; a transcoded session starts its transcode there again and answers a new list. 404
     * without the right or a buffer, 429 `live_too_fast` after two in ten seconds.
     */
    suspend fun seek(sessionId: String, positionDateTime: Long): ApiResult<LiveSession>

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
        return api.call(TAG) { block(SlouchcatApi.create(::LiveApi, base, http)) }
    }

    override suspend fun create(channelId: Long, capabilities: PlaybackCapabilities?, zapList: LiveZapList?) = live {
        it.createLiveSessionWithHttpInfo(LiveSessionRequest(channelId = channelId, capabilities = capabilities, zapList = zapList)).timed("create")
    }

    override suspend fun tune(sessionId: String, channelId: Long, direction: LiveTuneRequest.Direction?, zapList: LiveZapList?) = live {
        it.tuneLiveSessionWithHttpInfo(sessionId, LiveTuneRequest(channelId = channelId, direction = direction, zapList = zapList)).timed("tune")
    }

    override suspend fun heartbeat(sessionId: String, playing: Boolean, zapUiOpen: Boolean, positionDateTime: Long?) =
        // Closed is absent (the contract's default): the request of a closed list is the one of 1.49.0.
        live { it.heartbeatLiveSession(sessionId, LiveHeartbeatRequest(playing = playing, positionDateTime = positionDateTime, zapUiOpen = if (zapUiOpen) true else null)) }

    override suspend fun seek(sessionId: String, positionDateTime: Long) = live { it.seekLiveSession(sessionId, LiveSeekRequest(positionDateTime = positionDateTime)) }

    override suspend fun end(sessionId: String) = live { it.endLiveSession(sessionId) }

    override fun absolute(path: String): String? = server()?.let { ServerPaths.absolute(it, path) }

    companion object {
        private const val TAG = "live"

        /**
         * The body of a `…WithHttpInfo` answer as the generated client returns it (and throws it), and
         * the measuring hook of `05` 8.5: the partial times of the server's `Server-Timing` go to the
         * log as numbers under their fixed names, nothing else of the header (rule 10). A server
         * before 1.50.0 sends no such header: nothing is logged.
         */
        private fun <T> ApiResponse<T?>.timed(operation: String): T? = when (this) {
            is Success -> {
                val parts = serverTiming(headers.entries.filter { it.key.equals(SERVER_TIMING, ignoreCase = true) }.flatMap { it.value })
                if (parts.isNotEmpty()) Log.i(TAG, "server timing", "operation" to operation, *parts.map { (name, ms) -> name to ms }.toTypedArray())
                data
            }
            is ClientError -> throw ClientException("Client error : $statusCode ${message.orEmpty()}", statusCode, this)
            is ServerError -> throw ServerException("Server error : $statusCode ${message.orEmpty()} $body", statusCode, this)
            else -> throw UnsupportedOperationException("Client does not support $responseType responses.")
        }

        const val SERVER_TIMING = "Server-Timing"

        /** The names of `Server-Timing` the contract fixes (`createLiveSession`, `tuneLiveSession`). */
        val TIMING_NAMES = listOf("admit", "receive", "params", "segment", "total")

        /**
         * The parts of `Server-Timing` values (`admit;dur=3, total;dur=180.5`) with a name of
         * [TIMING_NAMES] and a number as `dur`, in milliseconds rounded down; every other part, name
         * or parameter is dropped unread.
         */
        fun serverTiming(values: List<String>): List<Pair<String, Long>> = values
            .flatMap { it.split(',') }
            .mapNotNull { part ->
                val fields = part.split(';').map { it.trim() }
                val name = fields.first().lowercase().takeIf { it in TIMING_NAMES } ?: return@mapNotNull null
                val dur = fields.drop(1).firstNotNullOfOrNull { field ->
                    field.takeIf { it.startsWith("dur=", ignoreCase = true) }?.substring(4)?.trim('"')?.toDoubleOrNull()
                } ?: return@mapNotNull null
                if (dur.isNaN() || dur < 0 || dur > MAX_TIMING_MS) null else name to dur.toLong()
            }
            .distinctBy { it.first }

        /** A part longer than this is no partial time of a tune (the answer waits at most 3 s). */
        private const val MAX_TIMING_MS = 600_000.0
    }
}
