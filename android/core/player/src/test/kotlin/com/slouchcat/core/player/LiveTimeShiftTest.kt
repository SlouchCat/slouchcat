package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveDecision
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveTimeshift
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.testing.liveChannel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.math.BigDecimal

/**
 * The time shift of the apps (concept 28 stage 4: `10` 3 to 6, `14` 4.6 to 4.8, `16` Matrix F;
 * contract 1.51.0): pause and play on, jumps inside Media3's window and through `seekLiveSession`
 * for a transcode, «Zurück zu Live», the window start after «behind the live window», the window
 * and notices of the heartbeat, a session that ended while paused, the reasons without a buffer,
 * and nothing of it on a server before 1.51.0. The test clock is Unix ms.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTimeShiftTest {
    private val channels = (1L..4L).map { liveChannel(it) }
    private val caps = PlaybackCapabilities(video = listOf("h264"), audio = listOf("aac"), hls = PlaybackCapabilities.Hls.MSE, interlacedOk = true)

    private fun TestScope.controller(server: FakeLiveServer, engine: PlayerEngine) = LiveController(
        scope = backgroundScope,
        finalScope = backgroundScope,
        server = server,
        engine = engine,
        capabilities = { caps },
        clock = { testScheduler.currentTime },
    )

    /** A session with a buffer from [TUNED], playing at live after the first picture. */
    private fun TestScope.playing(server: FakeLiveServer = FakeLiveServer(), engine: FakeLiveEngine = FakeLiveEngine { testScheduler.currentTime }): Triple<LiveController, FakeLiveServer, FakeLiveEngine> {
        advanceTimeBy(TUNED)
        server.timeshift = FakeLiveServer.buffer(windowStart = START)
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60, windowStart = START)) }
        engine.windowStartMs = START
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        engine.ready()
        runCurrent()
        return Triple(live, server, engine)
    }

    private fun TestScope.messages(live: LiveController): MutableList<LiveShiftMessage> {
        val got = mutableListOf<LiveShiftMessage>()
        backgroundScope.launch { live.shiftMessages.collect { got += it } }
        runCurrent()
        return got
    }

    @Test
    fun aServerBefore151OffersNoTimeShiftAndNothingChanges() = runTest {
        val server = FakeLiveServer()
        val engine = FakeLiveEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        val got = messages(live)
        live.start(channels[0], channels)
        runCurrent()
        engine.ready()
        runCurrent()
        assertEquals(LiveShift(), live.state.value.shift)
        assertFalse(engine.timeShift)
        assertNull(live.position())
        live.togglePause()
        assertNull(live.seekBy(-10))
        runCurrent()
        assertTrue(engine.wantsPlay)
        assertTrue(got.isEmpty())
        advanceTimeBy(10_001)
        // The heartbeat names no position: the request of 1.50.0.
        assertEquals(listOf<Long?>(null), server.positions)
        // An engine without a live window (stage 1a) never offers one either.
        val old = controller(FakeLiveServer().apply { timeshift = FakeLiveServer.buffer(0) }, FakeEngine { testScheduler.currentTime })
        old.start(channels[0], channels)
        runCurrent()
        assertTrue(old.state.value.shift.enabled)
        assertNull(old.position())
    }

    @Test
    fun withoutTheRightOrWithoutRoomThePauseKeySaysWhy() = runTest {
        val server = FakeLiveServer().apply { timeshift = LiveTimeshift(enabled = false, reason = LiveTimeshift.Reason.NO_RIGHT) }
        val engine = FakeLiveEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        val got = messages(live)
        live.start(channels[0], channels)
        runCurrent()
        engine.ready()
        runCurrent()
        assertEquals(LiveShiftRefusal.NoRight, live.state.value.shift.refusal)
        live.togglePause()
        runCurrent()
        assertEquals(listOf<LiveShiftMessage>(LiveShiftMessage.Refused(LiveShiftRefusal.NoRight)), got)
        assertTrue(engine.wantsPlay)
        // No room on the location: a new tune plays without a buffer, «gerade nicht möglich».
        server.timeshift = LiveTimeshift(enabled = false, reason = LiveTimeshift.Reason.STORAGE_FULL)
        live.select(channels[1])
        advanceTimeBy(1_001)
        assertEquals(LiveShiftRefusal.Unavailable, live.state.value.shift.refusal)
        assertNull(live.seekBy(-10))
        runCurrent()
        assertEquals(LiveShiftMessage.Refused(LiveShiftRefusal.Unavailable), got.last())
    }

    @Test
    fun pauseHoldsThePositionAndTheHeartbeatSaysSo() = runTest {
        val (live, server, engine) = playing()
        assertTrue(live.state.value.shift.enabled)
        assertTrue(engine.timeShift)
        assertEquals(60, live.state.value.shift.maxMinutes)
        val start = live.position()!!
        assertTrue(start.atLive)
        live.togglePause()
        runCurrent()
        assertTrue(live.state.value.shift.paused)
        assertFalse(engine.wantsPlay)
        advanceTimeBy(30_000)
        val paused = live.position()!!
        // Live goes on with the clock, the position stands.
        assertEquals(start.positionMs, paused.positionMs)
        assertEquals(30_000L, paused.liveMs - start.liveMs)
        assertEquals(30_000L, paused.behindMs)
        // The heartbeat: «paused» and the position of the buffer.
        advanceTimeBy(10_000)
        assertTrue(server.calls.last().endsWith(":false"))
        assertEquals(paused.positionMs, server.positions.last())
        live.togglePause()
        runCurrent()
        assertFalse(live.state.value.shift.paused)
        assertTrue(engine.wantsPlay)
        advanceTimeBy(5_000)
        assertEquals(40_000L, live.position()!!.behindMs)
        // From a minute behind live a switch asks first (LD-10).
        assertFalse(live.shifted())
        // Paused it asks, however close to live.
        live.togglePause()
        runCurrent()
        assertTrue(live.shifted())
    }

    @Test
    fun jumpsStayInTheWindowAndLiveGoesToTheEdge() = runTest {
        val (live, _, engine) = playing()
        advanceTimeBy(120_000)
        val at = live.position()!!
        assertEquals(LiveSeekEnd.Inside, live.seekBy(-60))
        assertEquals(at.positionMs - 60_000, engine.seeks.last())
        assertEquals(60_000L, live.position()!!.behindMs)
        // Never before the own tuning (E-28-35 (a)): the start, a hair inside.
        assertEquals(LiveSeekEnd.Start, live.seekBy(-600))
        assertEquals(START + LiveShiftRules.WINDOW_INSET_MS, engine.seeks.last())
        // Forward up to live is live; «Zurück zu Live» from a pause plays on at the edge.
        live.togglePause()
        runCurrent()
        live.toLive()
        runCurrent()
        assertEquals(1, engine.liveEdgeSeeks)
        assertFalse(live.state.value.shift.paused)
        assertTrue(engine.wantsPlay)
        assertTrue(live.position()!!.atLive)
        assertEquals(LiveSeekEnd.Inside, live.seekBy(-30))
        assertEquals(LiveSeekEnd.Live, live.seekBy(29))
        assertEquals(2, engine.liveEdgeSeeks)
    }

    /** Seventh addendum to question 37, point 4: the paused pill «Pausiert · −0:00» plays on at the edge too. */
    @Test
    fun backToLiveFromAPauseAtTheEdgePlaysOn() = runTest {
        val (live, _, engine) = playing()
        advanceTimeBy(120_000)
        assertTrue(live.position()!!.atLive)
        // At live and playing there is nothing to do.
        live.toLive()
        runCurrent()
        assertEquals(0, engine.liveEdgeSeeks)
        live.togglePause()
        runCurrent()
        assertTrue(live.state.value.shift.paused)
        assertTrue(live.position()!!.atLive)
        live.toLive()
        runCurrent()
        assertFalse(live.state.value.shift.paused)
        assertTrue(engine.wantsPlay)
        assertEquals(1, engine.liveEdgeSeeks)
    }

    @Test
    fun aTranscodedSessionJumpsThroughTheServerAndLoadsItsNewList() = runTest {
        val server = FakeLiveServer().apply { path = LiveDecision.Path.VIDEO_TRANSCODE }
        val (live, _, engine) = playing(server)
        advanceTimeBy(300_000)
        // The transcode lists only what it made: its list begins now.
        engine.windowStartMs = testScheduler.currentTime - 20_000
        var answers = 0
        server.seekAnswer = { id, date ->
            answers++
            if (answers == 1) ApiResult.Failed(429, "live_too_fast", retryAfterSeconds = 2) else ApiResult.Ok(FakeLiveServer.session(id, 1, 1, LiveSessionState.SHIFTED).copy(startPosition = BigDecimal("4.5"), decision = LiveDecision(path = LiveDecision.Path.VIDEO_TRANSCODE), timeshift = FakeLiveServer.buffer(START), actions = live.state.value.session?.actions).also { assertTrue(date > 0) })
        }
        val loads = engine.loads.size
        live.seekBy(-120)
        live.seekBy(-60)
        // Two presses close together are one jump, sent after the presses settle.
        runCurrent()
        assertTrue(server.seeks.isEmpty())
        assertEquals(live.state.value.shift.seekingMs, live.position()!!.positionMs)
        advanceTimeBy(LiveShiftRules.JUMP_SETTLE_MS + 1)
        assertEquals(1, server.seeks.size)
        // 429: once more after Retry-After.
        advanceTimeBy(2_001)
        assertEquals(2, server.seeks.size)
        assertEquals(server.seeks[0], server.seeks[1])
        assertEquals(loads + 1, engine.loads.size)
        assertEquals(4_500L, engine.loads.last().second)
        engine.ready()
        runCurrent()
        assertNull(live.state.value.shift.seekingMs)
    }

    @Test
    fun behindTheWindowGoesOnAtItsStartWithAHint() = runTest {
        val (live, _, engine) = playing()
        val got = messages(live)
        advanceTimeBy(120_000)
        live.seekBy(-100)
        engine.leaveWindow()
        runCurrent()
        // Not at the live edge (`10` 3.3): the list again at the window's start.
        assertEquals(LiveShiftRules.WINDOW_INSET_MS, engine.loads.last().second)
        assertEquals(LiveShiftMessage.OldestGone(START), got.single())
        // Paused: said when it plays on.
        engine.ready()
        runCurrent()
        live.togglePause()
        runCurrent()
        engine.leaveWindow()
        runCurrent()
        assertEquals(1, got.size)
        assertFalse(engine.loads.last().third)
        live.togglePause()
        runCurrent()
        assertTrue(got.last() is LiveShiftMessage.OldestGone)
        assertEquals(2, got.size)
    }

    @Test
    fun theHeartbeatShortensEndsAndRenewsTheBuffer() = runTest {
        val (live, server, engine) = playing()
        val got = messages(live)
        advanceTimeBy(600_000)
        live.seekBy(-300)
        // The cap shortened this buffer: the new limit, said once.
        val moved = START + 130_000
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.SHIFTED, expiresInSeconds = 60, windowStart = moved, notices = listOf(LiveHeartbeat.Notices.TIMESHIFT_SHORTENED))) }
        advanceTimeBy(10_000)
        advanceTimeBy(10_000)
        assertEquals(listOf<LiveShiftMessage>(LiveShiftMessage.Shortened(moved)), got)
        assertEquals(moved, live.state.value.session?.timeshift?.windowStart)
        assertTrue(live.position()!!.moved)
        // The buffer ended (write error) while paused: live plays on from the edge, the keys say why.
        live.togglePause()
        runCurrent()
        val loads = engine.loads.size
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60, notices = listOf(LiveHeartbeat.Notices.TIMESHIFT_UNAVAILABLE))) }
        // The pause ran the heartbeat due now; the next one comes 10 s later.
        advanceTimeBy(10_001)
        assertEquals(LiveShiftMessage.Unavailable, got.last())
        assertFalse(live.state.value.shift.enabled)
        assertEquals(LiveShiftRefusal.Unavailable, live.state.value.shift.refusal)
        assertFalse(engine.timeShift)
        assertEquals(loads + 1, engine.loads.size)
        assertEquals(PlayerEngine.LIVE_EDGE, engine.loads.last().second)
        assertTrue(engine.loads.last().third)
        assertFalse(live.state.value.shift.paused)
        // The location is in order again: a new buffer from now on.
        val renewed = testScheduler.currentTime
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60, windowStart = renewed)) }
        advanceTimeBy(10_000)
        assertTrue(live.state.value.shift.enabled)
        assertTrue(engine.timeShift)
        assertEquals(renewed, live.state.value.session?.timeshift?.windowStart)
    }

    @Test
    fun aSessionThatEndedWhilePausedTunesAnewOnlyWhenPlayingOn() = runTest {
        val (live, server, engine) = playing()
        val got = messages(live)
        live.togglePause()
        runCurrent()
        server.heartbeatAnswer = { ApiResult.Failed(410, "live_session_gone") }
        advanceTimeBy(10_001)
        assertEquals(1, server.count("create:"))
        advanceTimeBy(60_000)
        assertEquals(1, server.count("create:"))
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60)) }
        live.togglePause()
        runCurrent()
        assertEquals(LiveShiftMessage.PausedTooLong, got.last())
        assertEquals(2, server.count("create:"))
        assertFalse(live.state.value.shift.paused)
        // The new session plays at once.
        assertTrue(engine.loads.last().third)
    }

    @Test
    fun shiftedAndPausedPlayLikeLive() = runTest {
        val server = FakeLiveServer().apply {
            tuneState = LiveSessionState.STARTING
            timeshift = FakeLiveServer.buffer(0)
            heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.PAUSED, expiresInSeconds = 60, windowStart = 0)) }
        }
        val engine = FakeLiveEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        assertTrue(engine.loads.isEmpty())
        advanceTimeBy(LiveRules.STARTING_POLL_MS + 1)
        assertEquals(1, engine.loads.size)
        assertTrue(LiveController.plays(LiveSessionState.SHIFTED))
        assertTrue(LiveController.plays(LiveSessionState.UNKNOWN_DEFAULT_OPEN_API))
        assertFalse(LiveController.plays(LiveSessionState.RECONNECTING))
        assertTrue(live.state.value.shift.enabled)
    }

    @Test
    fun aSecondPressSwitchesAndAHeldKeyNeverConfirms() {
        var now = 0L
        val guard = LiveSwitchGuard { now }
        // Without a question a held key zaps on.
        assertEquals(LiveSwitchGuard.Verdict.Switch, guard.press(2, repeat = false, ask = false))
        assertEquals(LiveSwitchGuard.Verdict.Switch, guard.press(3, repeat = true, ask = false))
        // Shifted: the first press asks, its repeats do nothing, a new press of the same choice switches.
        assertEquals(LiveSwitchGuard.Verdict.Ask, guard.press(4, repeat = false, ask = true))
        assertEquals(4L, guard.pending)
        now += 500
        assertEquals(LiveSwitchGuard.Verdict.Ignore, guard.press(4, repeat = true, ask = true))
        assertEquals(LiveSwitchGuard.Verdict.Switch, guard.press(4, repeat = false, ask = true))
        // The press that switched is spent: its repeats do nothing after the switch either.
        assertEquals(LiveSwitchGuard.Verdict.Ignore, guard.press(5, repeat = true, ask = false))
        assertEquals(LiveSwitchGuard.Verdict.Switch, guard.press(5, repeat = false, ask = false))
        // Another choice asks anew; after 3 s the same one asks again.
        assertEquals(LiveSwitchGuard.Verdict.Ask, guard.press(6, repeat = false, ask = true))
        assertEquals(LiveSwitchGuard.Verdict.Ask, guard.press(7, repeat = false, ask = true))
        now += LiveShiftRules.PRESS_AGAIN_MS
        assertNull(guard.pending)
        assertEquals(LiveSwitchGuard.Verdict.Ask, guard.press(7, repeat = false, ask = true))
        guard.clear()
        assertEquals(LiveSwitchGuard.Verdict.Ask, guard.press(7, repeat = false, ask = true))
    }

    @Test
    fun notAskingAnyMoreIsKeptOnTheDevice() = runTest {
        val store = MemoryLiveAskStore()
        assertTrue(store.ask.first())
        store.stopAsking()
        assertFalse(store.ask.first())
    }

    @Test
    fun theSwitchOfTheSettingsAsksAgain() = runTest {
        val store = MemoryLiveAskStore()
        store.stopAsking()
        store.setAsk(true)
        assertTrue(store.ask.first())
        store.setAsk(false)
        assertFalse(store.ask.first())
    }

    private companion object {
        /** When the viewer tuned in, Unix ms of the test clock. */
        const val TUNED = 1_000_000L

        /** The rewind limit: the first segment after the tuning (the run-up of the ring before it, `10` 4). */
        const val START = TUNED - 10_000L
    }
}
