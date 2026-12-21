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
 * The playback of a recording in the player of the library (concept 32 package 7 step A, L-1):
 * [LiveRecordingPlaybackServer] under [PlaybackController] against a fake player and a fake server,
 * in the virtual time of the test.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveRecordingPlaybackTest {
    private val emulator = DeviceFacts(
        decoders = listOf(DecoderInfo("video/avc"), DecoderInfo("audio/mp4a-latm")),
        passthrough = emptySet(),
        outputChannels = 2,
        display = DisplayInfo(2424, 1080),
        type = DeviceType.Phone,
        name = "Test phone",
    )

    private class Setup(val controller: PlaybackController, val engine: FakeEngine, val calls: FakeRecordingCalls, val server: LiveRecordingPlaybackServer)

    private fun TestScope.setup(calls: FakeRecordingCalls = FakeRecordingCalls { testScheduler.currentTime }): Setup {
        val clock = { testScheduler.currentTime }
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
        return Setup(controller, engine, calls, server)
    }

    private fun Setup.reports() = calls.reports.map { it.second }

    @Test
    fun theStartPlaysThePlaylistWhereTheProfileStopped() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1", positionMs = 42_000)) }
        s.server.name("rec", "Tatort")
        s.controller.start("rec")
        runCurrent()
        assertEquals("rec", s.calls.starts.single().first)
        assertTrue(s.calls.starts.single().second!!.video.isNotEmpty())
        val (media, start, play) = s.engine.loads.single()
        assertEquals("http://server.test/api/v1/live/recordings/sessions/s1/index.m3u8", media.url)
        assertTrue(media.hls)
        assertEquals(42_000L, start)
        assertTrue(play)
        assertEquals("Tatort", s.controller.state.value.item?.title)
        assertEquals("s1", s.server.playback.value?.sessionId)
    }

    @Test
    fun fromTheStartBeginsAtZero() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1", positionMs = 42_000)) }
        s.controller.start("rec", fromStart = true)
        runCurrent()
        assertEquals(0L, s.engine.loads.single().second)
    }

    @Test
    fun progressCarriesItsOwnSequenceAndThePlayedTime() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1")) }
        s.controller.start("rec")
        runCurrent()
        s.engine.ready()
        runCurrent()
        advanceTimeBy(10_001)
        s.controller.pause()
        runCurrent()
        val reports = s.reports()
        assertEquals(listOf(1L, 2L), reports.map { it.seq })
        assertEquals(listOf(LiveRecordingProgressReport.State.PLAYING, LiveRecordingProgressReport.State.PAUSED), reports.map { it.state })
        assertEquals(10_000L, reports[0].playedMs)
        assertEquals(10_000L, reports[0].positionMs)
        assertTrue(s.calls.reports.all { it.first == "s1" })
    }

    /** W-1 of the web player's review: a pause of more than 60 s, then on; the playback goes on. */
    @Test
    fun aLongPauseKeepsReportingAndThePlaybackGoesOn() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1")) }
        s.controller.start("rec")
        runCurrent()
        s.engine.ready()
        runCurrent()
        advanceTimeBy(5_000)
        s.controller.pause()
        runCurrent()
        val pausedAt = testScheduler.currentTime
        advanceTimeBy(95_000)
        runCurrent()
        val inPause = s.calls.reports.filter { it.third >= pausedAt }
        // The pause itself and at least one report per 35 s: the server never waits 60 s.
        assertTrue(inPause.size >= 4)
        inPause.zipWithNext().forEach { (a, b) -> assertTrue("gap ${b.third - a.third}", b.third - a.third <= 35_000) }
        assertTrue(inPause.all { it.second.state == LiveRecordingProgressReport.State.PAUSED })
        assertTrue(inPause.drop(1).all { it.second.playedMs == 0L && it.second.positionMs == 5_000L })
        val seqs = s.reports().map { it.seq }
        assertEquals(seqs.sorted(), seqs)
        assertEquals(seqs.size, seqs.toSet().size)

        s.controller.play()
        runCurrent()
        advanceTimeBy(10_001)
        assertTrue(s.controller.state.value.playing)
        assertNull(s.controller.state.value.error)
        assertEquals(1, s.engine.loads.size)
        assertEquals(1, s.calls.starts.size)
        assertEquals(LiveRecordingProgressReport.State.PLAYING, s.reports().last().state)
    }

    @Test
    fun aRefusedSegmentReportsAtOnceAndOnlyOnceInAShortTime() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1")) }
        s.controller.start("rec")
        runCurrent()
        s.engine.ready()
        runCurrent()
        advanceTimeBy(2_000)
        s.server.progressRequired()
        s.server.progressRequired()
        runCurrent()
        assertEquals(1, s.calls.reports.size)
        assertEquals(LiveRecordingProgressReport.State.PLAYING, s.reports().single().state)
        assertEquals(0L, s.reports().single().playedMs)
        assertNull(s.controller.state.value.error)
        advanceTimeBy(LiveRecordingPlaybackServer.URGENT_GAP_MS + 1)
        s.server.progressRequired()
        runCurrent()
        assertEquals(2, s.calls.reports.size)
    }

    @Test
    fun leavingEndsTheSessionAndNothingIsReportedAfterwards() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1")) }
        s.controller.start("rec")
        runCurrent()
        s.engine.ready()
        runCurrent()
        advanceTimeBy(3_000)
        s.controller.close()
        runCurrent()
        assertEquals(listOf("s1"), s.calls.ends)
        val count = s.calls.reports.size
        advanceTimeBy(120_000)
        assertEquals(count, s.calls.reports.size)
    }

    @Test
    fun theEndIsReportedAndThenNoMore() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1", availableMs = 60_000)) }
        s.controller.start("rec")
        runCurrent()
        s.engine.ready()
        runCurrent()
        advanceTimeBy(5_000)
        s.engine.end()
        runCurrent()
        assertEquals(LiveRecordingProgressReport.State.ENDED, s.reports().last().state)
        val count = s.calls.reports.size
        advanceTimeBy(90_000)
        assertEquals(count, s.calls.reports.size)
        assertTrue(s.controller.state.value.ended)
    }

    /** DVR-013: a running recording grows; the length follows the player's playlist. */
    @Test
    fun aRunningRecordingGrowsWithItsPlaylist() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1", availableMs = 120_000, growing = true)) }
        s.engine.duration = 120_000
        s.controller.start("rec")
        runCurrent()
        assertTrue(s.server.playback.value!!.growing)
        assertEquals(120_000L, s.server.playback.value!!.availableMs)
        s.engine.ready()
        runCurrent()
        s.engine.duration = 180_000
        advanceTimeBy(PlaybackController.TICK_MS + 1)
        assertEquals(180_000L, s.controller.state.value.durationMs)
        // Seeking stays inside what is recorded.
        s.controller.seekTo(500_000)
        assertEquals(180_000L, s.engine.seeks.last())
    }

    @Test
    fun aRecordingThatIsGoneIsNotFound() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.NotFound }
        s.controller.start("rec")
        runCurrent()
        assertEquals(PlayerError.NotFound, s.controller.state.value.error)
        assertTrue(s.engine.loads.isEmpty())
    }

    @Test
    fun aRecordingWithoutPlayableDataNamesItsCode() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Failed(409, "recording_not_playable") }
        s.controller.start("rec")
        runCurrent()
        assertEquals(PlayerError.Failed, s.controller.state.value.error)
        assertEquals("recording_not_playable", s.server.refusal.value)
        assertTrue(s.engine.loads.isEmpty())
    }

    /** The session went on the server (two minutes without a request, the recording deleted): the report meets 404. */
    @Test
    fun aSessionThatWentEndsThePlayback() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1")) }
        s.controller.start("rec")
        runCurrent()
        s.engine.ready()
        runCurrent()
        s.calls.reportAnswer = ApiResult.NotFound
        advanceTimeBy(10_001)
        advanceTimeBy(PlaybackController.STATE_INTERVAL_MS + 1)
        assertEquals(PlayerError.StoppedElsewhere, s.controller.state.value.error)
        assertFalse(s.controller.state.value.playing)
    }

    @Test
    fun theWatchTimeEndsThePlayback() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1")) }
        s.controller.start("rec")
        runCurrent()
        s.engine.ready()
        runCurrent()
        s.calls.reportAnswer = ApiResult.NotAllowed(PlaybackController.WATCH_LIMIT)
        advanceTimeBy(10_001)
        advanceTimeBy(PlaybackController.STATE_INTERVAL_MS + 1)
        assertEquals(PlayerError.WatchLimit, s.controller.state.value.error)
    }

    /** W-2 of the web player's review: a new reading with another title starts nothing again. */
    @Test
    fun aNewReadingOfTheRecordingStartsNothingAgain() = runTest {
        val s = setup()
        s.calls.answer = { ApiResult.Ok(recordingPlayback(session = "s1")) }
        val starter = LiveRecordingStarter(s.controller, s.server)
        starter.open("rec", "Sendung")
        runCurrent()
        s.engine.ready()
        runCurrent()
        starter.open("rec", "Tatort: Der Fall")
        runCurrent()
        assertEquals(1, s.calls.starts.size)
        assertEquals(1, s.engine.loads.size)
        assertEquals("Sendung", s.controller.state.value.item?.title)
        assertTrue(s.controller.state.value.playing)
    }
}
