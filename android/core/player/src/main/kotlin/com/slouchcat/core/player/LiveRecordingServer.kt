package com.slouchcat.core.player

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveHeartbeatRequest
import com.slouchcat.core.api.generated.models.LiveOutputRequest
import com.slouchcat.core.api.generated.models.LiveSeekRequest
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.api.generated.models.LiveSessionRequest
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import okhttp3.Call
import okhttp3.HttpUrl

/**
 * The operations of a live session of kind `recording` (concept 28 stage 5, `11` 6, contract
 * 1.52.0), the seam of the tests: `createLiveSession` with `recordingId`, the heartbeat with the
 * place (`positionMs` in the list on the direct path, the program date-time with a transcode), a
 * jump (`seekLiveSession`, without the right «Timeshift»: the recording is its own buffer), another
 * output (`setLiveSessionOutput`) and the end. The server decides the way and who may play what
 * (rule 12): a recording the profile may not see is 404, a replaced PIN 403 `profile_required`.
 */
interface RecordingServer {
    /** `createLiveSession` with [recordingId]: the list starts at `startPosition` (the own progress or the programme's start). */
    suspend fun create(recordingId: String, capabilities: PlaybackCapabilities?): ApiResult<LiveSession>

    /**
     * `heartbeatLiveSession` every `heartbeatSeconds`: [positionMs] the place in the list on the
     * direct path (the server keeps the owner's progress from it, never the primary profile's on
     * another profile's recording, DR-21), [positionDateTime] the place with a transcode.
     */
    suspend fun heartbeat(sessionId: String, playing: Boolean, positionMs: Long?, positionDateTime: Long?): ApiResult<LiveHeartbeat>

    /** `seekLiveSession`: plays from [positionDateTime]; the answer's `startPosition` is where the next list load starts. */
    suspend fun seek(sessionId: String, positionDateTime: Long): ApiResult<LiveSession>

    /** `setLiveSessionOutput`: another quality or track at the viewer's place; the list is loaded again at `startPosition`. */
    suspend fun output(sessionId: String, output: LiveOutputRequest): ApiResult<LiveSession>

    /** `endLiveSession`. */
    suspend fun end(sessionId: String): ApiResult<Unit>

    /** A path of the server (the playlist) as an absolute address on its own origin. */
    fun absolute(path: String): String?
}

/** [RecordingServer] over the generated client and the shared HTTP client of the app. */
class ApiRecordingServer(
    private val api: ApiCaller,
    private val http: Call.Factory,
    /** The server of the session; `null` once signed out. */
    private val server: () -> HttpUrl?,
) : RecordingServer {
    private suspend fun <T : Any> live(block: (LiveApi) -> T?): ApiResult<T> {
        val base = server() ?: return ApiResult.SignedOut
        return api.call(TAG) { block(SlouchcatApi.create(::LiveApi, base, http)) }
    }

    override suspend fun create(recordingId: String, capabilities: PlaybackCapabilities?) =
        live { it.createLiveSession(LiveSessionRequest(recordingId = recordingId, capabilities = capabilities)) }

    override suspend fun heartbeat(sessionId: String, playing: Boolean, positionMs: Long?, positionDateTime: Long?) =
        live { it.heartbeatLiveSession(sessionId, LiveHeartbeatRequest(playing = playing, positionDateTime = positionDateTime, positionMs = positionMs)) }

    override suspend fun seek(sessionId: String, positionDateTime: Long) = live { it.seekLiveSession(sessionId, LiveSeekRequest(positionDateTime = positionDateTime)) }

    override suspend fun output(sessionId: String, output: LiveOutputRequest) = live { it.setLiveSessionOutput(sessionId, output) }

    override suspend fun end(sessionId: String) = live { it.endLiveSession(sessionId) }

    override fun absolute(path: String): String? = server()?.let { ServerPaths.absolute(it, path) }

    private companion object {
        const val TAG = "live-recording"
    }
}
