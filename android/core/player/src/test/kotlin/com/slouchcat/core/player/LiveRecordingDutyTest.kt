package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingProgressReport
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeRecordingCalls
import com.slouchcat.core.player.testing.recordingPlayback
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The duty to report of a recording's playback in the cases of the review of package 7 step A: an
 * error of the player, a failed report, the resume after a long pause, a seek in the pause, a
 * session that went, a recording that ended meanwhile.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveRecordingDutyTest {
    private val emulator = DeviceFacts(
        decoders = listOf(DecoderInfo("video/avc"), DecoderInfo("audio/mp4a-latm")),
        passthrough = emptySet(),
        outputChannels = 2,
        display = DisplayInfo(2424, 1080),
        type = DeviceType.Phone,
        name = "Test phone",
    )

    private class Setup(val controller: PlaybackController, val engine: FakeEngine, val calls: FakeRecordingCalls, val server: LiveRecordingPlaybackServer, val starter: LiveRecordingStarter)

    /** Every start opens a new session: `s1`, `s2` … */
    private fun TestScope.setup(): Setup {
        val clock = { testScheduler.currentTime }
        var sessions = 0
        val calls = FakeRecordingCalls(clock).apply { answer = { ApiResult.Ok(recordingPlayback(session = "s${++sessions}")) } }
        val engine = FakeEngine(clock)
        val server = LiveRecordingPlaybackServer(calls, backgroundScope, clock)
        val controller = PlaybackController(
            scope = backgroundScope,
            finalScope = backgroundScope,
            server = server,
            engine = engine,
            capabilities = { narrowing -> CapabilityRules.build(emulator, narrowing = narrowing) },
            settings = MutableStateFlow(DeviceSettings()),
            clock = clock,
        )
        runCurrent()
        return Setup(controller, engine, calls, server, LiveRecordingStarter(controller, server))
    }

    private fun TestScope.playing(): Setup {
        val s = setup()
        s.starter.open("rec", "Sendung")
        runCurrent()
        s.engine.ready()
        runCurrent()
        return s
    }

    /** W-1: after an error of the player nothing is reported any more, the session ends once, and «Erneut versuchen» starts anew. */
    @Test
    fun anErrorOfThePlayerEndsTheDutyToReportAndRetryStartsAgain() = runTest {
        val s = playing()
        advanceTimeBy(3_000)
        s.engine.emit(EngineEvent.Failed(EngineFailure.Other))
        runCurrent()
        assertEquals(PlayerError.Failed, s.controller.state.value.error)
        val failedAt = testScheduler.currentTime
        advanceTimeBy(120_000)
        assertTrue("no report after the error", s.calls.reports.none { it.third > failedAt })
        assertEquals(listOf("s1"), s.calls.ends)

        s.controller.retry()
        runCurrent()
        s.engine.ready()
        runCurrent()
        assertTrue(s.controller.state.value.playing)
        assertNull(s.controller.state.value.error)
        assertEquals("the old session ends only once", listOf("s1"), s.calls.ends)
        assertEquals(2, s.calls.starts.size)
        advanceTimeBy(10_001)
        assertEquals("s2", s.calls.reports.last().first)
    }

    /** W-1: the controller connects again by itself: the session stays. */
    @Test
    fun aLostConnectionKeepsTheSession() = runTest {
        val s = playing()
        s.engine.emit(EngineEvent.Failed(EngineFailure.Network))
        runCurrent()
        assertEquals(PlayerError.Network(retrying = true), s.controller.state.value.error)
        assertTrue(s.calls.ends.isEmpty())
    }

    /** Hint 1: a report that failed is sent again after the next look, not only 30 s later. */
    @Test
    fun aFailedReportIsSentAgainSoon() = runTest {
        val s = playing()
        s.controller.pause()
        runCurrent()
        val pausedAt = testScheduler.currentTime
        s.calls.reportAnswer = ApiResult.Offline
        advanceTimeBy(LiveRecordingPlaybackServer.KEEP_ALIVE_MS + 2 * LiveRecordingPlaybackServer.CHECK_MS + 1)
        val tries = s.calls.reports.filter { it.third > pausedAt }
        assertTrue("tries ${tries.map { it.third - pausedAt }}", tries.size >= 2)
        assertTrue(tries.zipWithNext().all { (a, b) -> b.third - a.third <= LiveRecordingPlaybackServer.CHECK_MS })
    }

    /** Hint 2: the resume after a pause whose last report is older than 30 s reports at once. */
    @Test
    fun theResumeAfterALongSilenceReportsAtOnce() = runTest {
        val s = playing()
        advanceTimeBy(2_500)
        s.controller.pause()
        runCurrent()
        s.calls.reportAnswer = ApiResult.Offline
        advanceTimeBy(50_000)
        s.calls.reportAnswer = ApiResult.Ok(Unit)
        val resumedAt = testScheduler.currentTime
        s.controller.play()
        runCurrent()
        assertTrue(s.calls.reports.any { it.third == resumedAt && it.second.state == LiveRecordingProgressReport.State.PLAYING })
    }

    /** Hint 2: a seek after a silence of more than 30 s reports at once, where the player now stands. */
    @Test
    fun aSeekAfterALongSilenceReportsAtOnce() = runTest {
        val s = playing()
        advanceTimeBy(2_500)
        s.controller.pause()
        runCurrent()
        s.calls.reportAnswer = ApiResult.Offline
        advanceTimeBy(50_000)
        s.calls.reportAnswer = ApiResult.Ok(Unit)
        val seekAt = testScheduler.currentTime
        s.controller.seekTo(20_000)
        runCurrent()
        assertTrue(
            "reports ${s.calls.reports.map { it.third to it.second.positionMs }}",
            s.calls.reports.any { it.third == seekAt && it.second.positionMs == 20_000L && it.second.state == LiveRecordingProgressReport.State.PAUSED },
        )
    }

    /** Hint 2: in the pause the reports name where the player stands, also after a seek in the pause. */
    @Test
    fun aSeekInThePauseIsWhatThePauseReports() = runTest {
        val s = playing()
        advanceTimeBy(5_000)
        s.controller.pause()
        runCurrent()
        s.controller.seekTo(20_000)
        runCurrent()
        advanceTimeBy(40_000)
        val last = s.calls.reports.last()
        // The seek stays in the session (the playlist is seekable); only the position changes.
        assertEquals("s1", last.first)
        assertEquals(20_000L, last.second.positionMs)
        assertEquals(LiveRecordingProgressReport.State.PAUSED, last.second.state)
    }

    /** Hint 4: a report that meets 404 tells the page at once, also in the pause. */
    @Test
    fun aSessionThatWentIsToldWithoutPlaying() = runTest {
        val s = playing()
        s.controller.pause()
        runCurrent()
        s.calls.reportAnswer = ApiResult.NotFound
        advanceTimeBy(LiveRecordingPlaybackServer.KEEP_ALIVE_MS + LiveRecordingPlaybackServer.CHECK_MS + 1)
        assertEquals(RecordingSessionEnd.Gone, s.server.ended.value)
        val count = s.calls.reports.size
        advanceTimeBy(60_000)
        assertEquals("no report after the end", count, s.calls.reports.size)
        assertFalse(s.controller.state.value.playing)
    }

    /** Hint 6: the page read the recording again after its end: the playback says it no longer grows. */
    @Test
    fun aNewReadingTellsThatTheRecordingEnded() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1", availableMs = 120_000, growing = true)) }
        s.starter.open("rec", "Sendung")
        runCurrent()
        assertTrue(s.server.playback.value!!.growing)
        s.server.recordingRead(growing = false, availableMs = 3_600_000)
        assertFalse(s.server.playback.value!!.growing)
        assertEquals(3_600_000L, s.server.playback.value!!.availableMs)
        assertEquals("s1", s.server.playback.value!!.sessionId)
    }
}
