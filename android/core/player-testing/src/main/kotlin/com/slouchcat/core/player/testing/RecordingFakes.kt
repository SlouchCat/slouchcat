package com.slouchcat.core.player.testing

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingPlayback
import com.slouchcat.core.api.generated.models.LiveRecordingProgressReport
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.player.LiveRecordingCalls
import kotlinx.coroutines.delay

/**
 * The server of a recording's playback for tests (concept 32 package 7): answers what the test sets
 * and records every report with the time of [clock].
 */
class FakeRecordingCalls(private val clock: () -> Long = { 0L }) : LiveRecordingCalls {
    val starts = mutableListOf<Pair<String, PlaybackCapabilities?>>()
    val reports = mutableListOf<Triple<String, LiveRecordingProgressReport, Long>>()
    val ends = mutableListOf<String>()
    var answer: (String) -> ApiResult<LiveRecordingPlayback> = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id")) }
    var reportAnswer: ApiResult<Unit> = ApiResult.Ok(Unit)

    /** How long a start takes before it answers (a start that still runs). */
    var startDelayMs: Long = 0

    override suspend fun start(recordingId: String, capabilities: PlaybackCapabilities?): ApiResult<LiveRecordingPlayback> {
        starts += recordingId to capabilities
        if (startDelayMs > 0) delay(startDelayMs)
        return answer(recordingId)
    }

    override suspend fun report(sessionId: String, report: LiveRecordingProgressReport): ApiResult<Unit> {
        reports += Triple(sessionId, report, clock())
        return reportAnswer
    }

    override suspend fun end(sessionId: String): ApiResult<Unit> {
        ends += sessionId
        return ApiResult.Ok(Unit)
    }

    override fun absolute(path: String): String = "http://server.test$path"
}

/** A playback of a recording as the server answers `startLiveRecordingPlayback`. */
fun recordingPlayback(
    session: String = "0123456789abcdef0123456789abcdef",
    positionMs: Long = 0,
    availableMs: Long = 600_000,
    growing: Boolean = false,
    form: LiveRecordingPlayback.Form = LiveRecordingPlayback.Form.ORIGINAL,
) = LiveRecordingPlayback(
    form = form,
    sessionId = session,
    playlistUrl = "/api/v1/live/recordings/sessions/$session/index.m3u8",
    positionMs = positionMs,
    availableMs = availableMs,
    growing = growing,
)
