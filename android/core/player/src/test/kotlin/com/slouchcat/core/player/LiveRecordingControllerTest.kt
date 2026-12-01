package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveDecision
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveOutputRequest
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingActions
import com.slouchcat.core.api.generated.models.LiveRecordingAllOfOwnedByOtherProfile
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveStartError
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.testing.FakeRecordingServer
import com.slouchcat.core.player.testing.liveChannel
import kotlinx.coroutines.ExperimentalCoroutinesApi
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
 * The player of a recording (concept 28 stage 5, LS-10, `11` 6, contract 1.52.0): a live session of
 * kind `recording`, the list at the server's `startPosition` (VOD when finished, a live list while
 * it grows), the place in the heartbeat (`positionMs` on the direct path, the date with a
 * transcode), jumps in the list or through `seekLiveSession`, another output, the end of the session
 * (deleted, replaced PIN), the background and the last heartbeat at the end. Invented titles only.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveRecordingControllerTest {
    private val caps = PlaybackCapabilities(video = listOf("h264"), audio = listOf("aac"), hls = PlaybackCapabilities.Hls.MSE, interlacedOk = true)

    private fun recording(
        state: LiveRecordingState = LiveRecordingState.COMPLETED,
        gaps: List<LiveRecordingGap> = emptyList(),
        owner: LiveRecordingAllOfOwnedByOtherProfile? = null,
    ) = LiveRecording(
        id = "r-1",
        kind = LiveRecordingKind.SINGLE,
        state = state,
        rev = 1,
        createdAt = 0,
        actions = LiveRecordingActions(play = true, resume = false, delete = true, stop = false, extend = false, edit = false, retention = true),
        title = "Testsendung Alpha",
        channelName = "Testsender 1",
        start = START,
        retention = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.UNLIMITED),
        gaps = gaps,
        end = START + 90 * MINUTE,
        preMinutes = 2,
        postMinutes = 10,
        ownedByOtherProfile = owner,
    )

    private fun TestScope.controller(server: FakeRecordingServer, engine: PlayerEngine) =
        RecordingController(scope = backgroundScope, finalScope = backgroundScope, server = server, engine = engine, capabilities = { caps })

    private fun TestScope.engine() = FakeEngine { testScheduler.currentTime }.apply { duration = 3 * 60 * MINUTE }

    @Test
    fun aFinishedRecordingLoadsItsListAtTheServersStartPosition() = runTest {
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording())
        runCurrent()
        assertEquals(listOf("create:r-1"), server.calls)
        val (media, startMs, play) = engine.loads.single()
        assertEquals(120_000L, startMs)
        assertTrue(play)
        // A finished recording is a VOD list: no live configuration.
        assertFalse(media.live)
        assertTrue(media.url.startsWith("http://server.test/api/v1/live/play/rs-1/"))
        assertEquals("Testsendung Alpha", media.title)
    }

    @Test
    fun aRunningRecordingGrowsAsALiveList() = runTest {
        val server = FakeRecordingServer().apply { state = LiveSessionState.RECORDING_LIVE }
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording(LiveRecordingState.RECORDING))
        runCurrent()
        assertTrue(engine.loads.single().first.live)
        assertTrue(player.state.value.growing)
        // The heartbeat names the newest picture; the recording ends: the list stops growing.
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.RECORDING_DONE, expiresInSeconds = 60, liveEdge = START + 50 * MINUTE)) }
        engine.ready()
        advanceTimeBy(10_001)
        assertFalse(player.state.value.growing)
        assertEquals(START + 50 * MINUTE, player.state.value.edgeMs)
    }

    @Test
    fun theHeartbeatCarriesTheListPlaceOnTheDirectPathAndTheDateWithATranscode() = runTest {
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording())
        runCurrent()
        engine.ready()
        runCurrent()
        advanceTimeBy(10_001)
        val (positionMs, date) = server.places.last()
        assertEquals(130_000L, positionMs)
        assertNull(date)
        player.close()
        runCurrent()

        // A transcode: the place is the program date-time of Media3's window, never a list position.
        val converted = FakeRecordingServer().apply { path = LiveDecision.Path.VIDEO_TRANSCODE }
        val live = FakeLiveEngine { testScheduler.currentTime }.apply { windowStartMs = testScheduler.currentTime }
        val second = controller(converted, live)
        second.start(recording())
        runCurrent()
        live.ready()
        runCurrent()
        advanceTimeBy(10_001)
        val (ms, at) = converted.places.last()
        assertNull(ms)
        // The beat went out one millisecond before this check.
        assertEquals(live.liveWindow()!!.positionMs - 1, at)
        assertTrue(live.loads.single().first.live)
    }

    @Test
    fun aChosenTimeStartsThroughTheServersJumpAndLoadsAtItsAnswer() = runTest {
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        // «Ab Aufnahmebeginn (mit Vorlauf)».
        player.start(recording(), RecordingStart.At(START - 2 * MINUTE))
        runCurrent()
        assertEquals(listOf(START - 2 * MINUTE), server.seeks)
        assertEquals(600_000L, engine.loads.single().second)
    }

    @Test
    fun aJumpOnTheDirectPathStaysInTheListAndATranscodeAsksTheServer() = runTest {
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording())
        runCurrent()
        engine.ready()
        runCurrent()
        player.seekTo(30 * MINUTE)
        assertEquals(listOf(30 * MINUTE), engine.seeks)
        assertEquals(0, server.count("seek"))
        player.close()
        runCurrent()

        val converted = FakeRecordingServer().apply { path = LiveDecision.Path.VIDEO_TRANSCODE }
        val live = FakeLiveEngine { testScheduler.currentTime }.apply { windowStartMs = testScheduler.currentTime - 30_000 }
        val second = controller(converted, live)
        second.start(recording())
        runCurrent()
        live.ready()
        runCurrent()
        // Far outside the list of the transcode: the server jumps there, the list loads at its answer.
        second.seekTo(60 * MINUTE)
        assertEquals(0, converted.count("seek"))
        advanceTimeBy(LiveShiftRules.JUMP_SETTLE_MS + 1)
        assertEquals(listOf(START - 2 * MINUTE + 60 * MINUTE), converted.seeks)
        assertEquals(2, live.loads.size)
        assertEquals(600_000L, live.loads.last().second)
    }

    @Test
    fun anotherOutputLoadsTheListAgainAtItsStartPosition() = runTest {
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording())
        runCurrent()
        engine.ready()
        runCurrent()
        player.setOutput(LiveOutputRequest(audioTrack = 1))
        runCurrent()
        assertEquals(listOf(LiveOutputRequest(audioTrack = 1)), server.outputs)
        // The place went out first, then the output; the new list starts where the server says.
        assertTrue(server.calls.indexOfFirst { it.startsWith("beat") } < server.calls.indexOfFirst { it.startsWith("output") })
        assertEquals(2, engine.loads.size)
        assertEquals(300_000L, engine.loads.last().second)
    }

    @Test
    fun aDeletedRecordingEndsTheSessionAndOpensOnceMoreThenItIsGone() = runTest {
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording())
        runCurrent()
        engine.ready()
        runCurrent()
        // Deleted: the session ends (410), the new one is 404.
        server.heartbeatAnswer = { ApiResult.Failed(410, "live_session_gone") }
        server.createAnswer = { ApiResult.NotFound }
        advanceTimeBy(10_001)
        assertEquals(2, server.count("create"))
        assertEquals(RecordingError.Gone, player.state.value.error)
    }

    @Test
    fun aReplacedPinLeadsToTheProfilePicker() = runTest {
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording())
        runCurrent()
        engine.ready()
        runCurrent()
        server.heartbeatAnswer = { ApiResult.Failed(410, "live_session_gone") }
        server.createAnswer = { ApiResult.NotAllowed("profile_required") }
        advanceTimeBy(10_001)
        assertEquals(RecordingError.ProfileRequired, player.state.value.error)
        // Once more after the end: the server says why it cannot.
        assertEquals(2, server.count("create"))
    }

    @Test
    fun theSessionOfAnotherProfilesRecordingIsAskedTheSameWay() = runTest {
        // DR-21 is the server's: the client sends the place, the server keeps no progress for the primary profile.
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording(owner = LiveRecordingAllOfOwnedByOtherProfile(2, "Mia")), RecordingStart.At(START))
        runCurrent()
        assertEquals(listOf(START), server.seeks)
    }

    @Test
    fun theBackgroundEndsTheSessionAfter30SecondsAndTheForegroundOpensItAtThePlace() = runTest {
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording())
        runCurrent()
        engine.ready()
        runCurrent()
        player.onBackground()
        assertFalse(engine.wantsPlay)
        advanceTimeBy(LiveRules.BACKGROUND_END_MS + 1)
        assertEquals(1, server.count("end"))
        player.onForeground()
        runCurrent()
        assertEquals(2, server.count("create"))
        assertEquals(1, server.seeks.size)
    }

    @Test
    fun closingSendsTheLastPlaceThenEnds() = runTest {
        val server = FakeRecordingServer()
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording())
        runCurrent()
        engine.ready()
        runCurrent()
        advanceTimeBy(5_000)
        player.close()
        runCurrent()
        assertEquals(listOf("beat:rs-1:false", "end:rs-1"), server.calls.takeLast(2))
        assertEquals(125_000L, server.places.last().first)
        assertTrue(engine.released)
    }

    @Test
    fun aStartWithoutContainmentIsTranscodeOff() = runTest {
        val server = FakeRecordingServer()
        server.createAnswer = {
            ApiResult.Ok(
                server.session().copy(
                    state = LiveSessionState.START_FAILED,
                    decision = LiveDecision(path = LiveDecision.Path.VIDEO_TRANSCODE, reason = LiveController.CONTAINMENT_UNAVAILABLE),
                    startError = LiveStartError(code = LiveStartError.Code.TRANSCODE_BUSY),
                ),
            )
        }
        val engine = engine()
        val player = controller(server, engine)
        player.start(recording())
        runCurrent()
        assertEquals(RecordingError.TranscodeOff, player.state.value.error)
        assertTrue(engine.loads.isEmpty())
    }

    @Test
    fun theTimelineSkipsTheGapsOfTheRecording() {
        // List from 20:13 (pre-roll 2 min), a gap of 3 minutes at 20:41.
        val line = RecordingTimeline(START, listOf(LiveRecordingGap(from = START + 28 * MINUTE, reason = LiveRecordingGap.Reason.SOURCE_UNREACHABLE, to = START + 31 * MINUTE)))
        assertEquals(START + 10 * MINUTE, line.dateAt(10 * MINUTE))
        assertEquals(START + 31 * MINUTE + 2 * MINUTE, line.dateAt(30 * MINUTE))
        assertEquals(30 * MINUTE, line.listAt(START + 33 * MINUTE))
        // A time inside the gap is where the gap begins.
        assertEquals(28 * MINUTE, line.listAt(START + 29 * MINUTE))
        // An open gap at the end: nothing after it.
        val open = RecordingTimeline(START, listOf(LiveRecordingGap(from = START + 5 * MINUTE, reason = LiveRecordingGap.Reason.STORAGE_FULL)))
        assertEquals(5 * MINUTE, open.listAt(START + 50 * MINUTE))
    }

    @Test
    fun theLivePlayerLeadsToTheProfilePickerAfterAReplacedPin() = runTest {
        val server = FakeLiveServer()
        server.createAnswer = { ApiResult.NotAllowed("profile_required") }
        val live = LiveController(backgroundScope, backgroundScope, server, FakeEngine { testScheduler.currentTime }, { caps }, clock = { testScheduler.currentTime })
        live.start(liveChannel(1), listOf(liveChannel(1)))
        runCurrent()
        assertTrue(live.state.value.profileRequired)
        assertEquals(LiveError.Failed, live.state.value.error)
    }

    private companion object {
        const val MINUTE = 60_000L

        /** 30 November 2026, 20:15 UTC: the start of the programme. */
        const val START = 1_796_069_700_000L
    }
}
