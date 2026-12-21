package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingProgressReport
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeRecordingCalls
import com.slouchcat.core.player.testing.recordingPlayback
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The remnants of the second review of package 7 step A (N-2, N-3) and its gaps in the tests: the
 * end of a session from both sides at once, a start that still runs at an error, a second `open`,
 * a seek while playing.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveRecordingRemnantsTest {
    private val emulator = DeviceFacts(
        decoders = listOf(DecoderInfo("video/avc"), DecoderInfo("audio/mp4a-latm")),
        passthrough = emptySet(),
        outputChannels = 2,
        display = DisplayInfo(2424, 1080),
        type = DeviceType.Phone,
        name = "Test phone",
    )

    private class Setup(val controller: PlaybackController, val engine: FakeEngine, val calls: FakeRecordingCalls, val server: LiveRecordingPlaybackServer, val starter: LiveRecordingStarter)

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

    /** N-2: without a network every resume after a long silence would report at once; at most one per look. */
    @Test
    fun urgentReportsOfTheResumeAreThrottled() = runTest {
        val s = playing()
        advanceTimeBy(2_500)
        s.controller.pause()
        runCurrent()
        s.calls.reportAnswer = ApiResult.Offline
        advanceTimeBy(50_000)
        val at = testScheduler.currentTime
        repeat(3) {
            s.controller.play()
            runCurrent()
            s.controller.pause()
            runCurrent()
        }
        // The pauses report themselves (the controller's own progress, one per tap); the resumes are the urgent ones.
        val urgent = s.calls.reports.filter { it.third == at && it.second.state == LiveRecordingProgressReport.State.PLAYING }
        assertEquals("reports ${s.calls.reports.filter { it.third == at }.map { it.second.state }}", 1, urgent.size)
    }

    /** N-3: signed out, the duty to report ends; no report every 5 s without an end. */
    @Test
    fun signedOutEndsTheDutyToReport() = runTest {
        val s = playing()
        s.controller.pause()
        runCurrent()
        s.calls.reportAnswer = ApiResult.SignedOut
        advanceTimeBy(LiveRecordingPlaybackServer.KEEP_ALIVE_MS + LiveRecordingPlaybackServer.CHECK_MS + 1)
        val count = s.calls.reports.size
        advanceTimeBy(120_000)
        assertEquals("no report after signing out", count, s.calls.reports.size)
    }

    /** N-3: another 403 falls back to the interval of the duty, not to the next look. */
    @Test
    fun anotherRefusalFallsBackToTheIntervalOfTheDuty() = runTest {
        val s = playing()
        s.controller.pause()
        runCurrent()
        val pausedAt = testScheduler.currentTime
        s.calls.reportAnswer = ApiResult.NotAllowed(code = "forbidden")
        advanceTimeBy(3 * LiveRecordingPlaybackServer.KEEP_ALIVE_MS + LiveRecordingPlaybackServer.CHECK_MS)
        val tries = s.calls.reports.filter { it.third > pausedAt }
        assertTrue("tries ${tries.map { it.third - pausedAt }}", tries.size in 2..3)
        assertTrue(tries.zipWithNext().all { (a, b) -> b.third - a.third >= LiveRecordingPlaybackServer.KEEP_ALIVE_MS })
    }

    /** Gap: the player's error ends the session while the controller stops it too: `end` goes once. */
    @Test
    fun anEndFromBothSidesAtOnceEndsOnce() = runTest {
        val s = playing()
        backgroundScope.launch { s.server.stop("s1") }
        s.engine.emit(EngineEvent.Failed(EngineFailure.Other))
        runCurrent()
        advanceTimeBy(60_000)
        assertEquals(listOf("s1"), s.calls.ends)
    }

    /** Gap: «Erneut versuchen» while the new start still runs keeps the old end and opens the new session's duty. */
    @Test
    fun aStartThatStillRunsAfterAnErrorOpensItsOwnDuty() = runTest {
        val s = playing()
        s.engine.emit(EngineEvent.Failed(EngineFailure.Other))
        runCurrent()
        s.calls.startDelayMs = 3_000
        s.controller.retry()
        runCurrent()
        advanceTimeBy(1_000)
        assertEquals("the old session ended once", listOf("s1"), s.calls.ends)
        assertEquals(2, s.calls.starts.size)
        advanceTimeBy(2_001)
        s.engine.ready()
        runCurrent()
        assertNull(s.controller.state.value.error)
        s.controller.pause()
        runCurrent()
        advanceTimeBy(LiveRecordingPlaybackServer.KEEP_ALIVE_MS + LiveRecordingPlaybackServer.CHECK_MS + 1)
        assertEquals("s2", s.calls.reports.last().first)
        assertEquals(listOf("s1"), s.calls.ends)
    }

    /** Gap: a second `open` of the same recording starts nothing again. */
    @Test
    fun aSecondOpenOfTheSameRecordingStartsNothing() = runTest {
        val s = playing()
        s.starter.open("rec", "Neuer Titel")
        runCurrent()
        assertEquals(1, s.calls.starts.size)
    }

    /** Gap: a seek while playing after a long silence reports at once, where the player now stands. */
    @Test
    fun aSeekWhilePlayingAfterALongSilenceReportsAtOnce() = runTest {
        val s = playing()
        s.calls.reportAnswer = ApiResult.Offline
        advanceTimeBy(50_000)
        s.calls.reportAnswer = ApiResult.Ok(Unit)
        val seekAt = testScheduler.currentTime
        s.controller.seekTo(5_000)
        runCurrent()
        assertTrue(
            "reports ${s.calls.reports.map { it.third to it.second.positionMs }}",
            s.calls.reports.any { it.third == seekAt && it.second.positionMs == 5_000L && it.second.state == LiveRecordingProgressReport.State.PLAYING },
        )
    }

    /** H-6 of the review of step B: a seek the throttle keeps from reporting at once still moves the position the next report names. */
    @Test
    fun aThrottledSeekStillMovesThePositionOfTheNextReport() = runTest {
        val s = playing()
        s.calls.reportAnswer = ApiResult.Offline
        advanceTimeBy(50_000)
        s.controller.seekTo(5_000)
        runCurrent()
        advanceTimeBy(1_000)
        s.controller.seekTo(60_000)
        runCurrent()
        val after = testScheduler.currentTime
        s.calls.reportAnswer = ApiResult.Ok(Unit)
        advanceTimeBy(6_000)
        runCurrent()
        val next = s.calls.reports.firstOrNull { it.third > after }
        assertTrue("reports ${s.calls.reports.map { it.third to it.second.positionMs }}", next != null && next.second.positionMs >= 60_000L)
    }
}
