package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveTuneRequest.Direction
import com.slouchcat.core.api.generated.models.LiveZapList
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.api.log.Log
import com.slouchcat.core.api.log.LogSink
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.testing.liveChannel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * What stage 3 «Empfang und Umschalten» adds to the live session of the apps (concept 28 `05` 6,
 * `14` 4.12, contract 1.50.0): the list and the direction of each tune, `zapUiOpen` in the
 * heartbeat, the notice `source_switched` («Ersatzquelle»), the measuring hook of the first
 * picture, and a server before 1.50.0 that knows none of it (AK-L-292).
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveReceptionTest {
    private val channels = (1L..6L).map { liveChannel(it) }
    private val caps = PlaybackCapabilities(video = listOf("h264"), audio = listOf("aac"), hls = PlaybackCapabilities.Hls.MSE, interlacedOk = true)
    private val group = LiveZapList(LiveZapList.Kind.GROUP, groupId = 7)
    private val favorites = LiveZapList(LiveZapList.Kind.FAVORITES)
    private val before = Log.sink

    @After
    fun restore() {
        Log.sink = before
    }

    private fun TestScope.controller(server: FakeLiveServer, engine: FakeEngine) = LiveController(
        scope = backgroundScope,
        finalScope = backgroundScope,
        server = server,
        engine = engine,
        capabilities = { caps },
        clock = { testScheduler.currentTime },
        elapsed = { testScheduler.currentTime },
    )

    private fun beat(vararg notices: LiveHeartbeat.Notices) =
        ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60, notices = notices.toList().ifEmpty { null }))

    @Test
    fun eachTuneNamesItsListAndHowItWasChosen() = runTest {
        val server = FakeLiveServer()
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        live.start(channels[2], channels, group)
        runCurrent()
        live.zap(1)
        runCurrent()
        live.zap(-1)
        runCurrent()
        live.select(channels[5])
        runCurrent()
        // Another list of the channel list: the next tune names it.
        live.setList(channels.reversed(), favorites)
        live.zap(1)
        runCurrent()
        live.retry()
        runCurrent()
        assertEquals(listOf("create:3", "tune:4", "tune:3", "tune:6", "tune:5", "tune:5"), server.calls.filter { !it.startsWith("beat") })
        assertEquals(listOf(Direction.NEXT, Direction.PREVIOUS, Direction.DIRECT, Direction.NEXT, Direction.DIRECT), server.directions)
        assertEquals(listOf(group, group, group, group, favorites, favorites), server.zapLists)
        // The list alone keeps the one named before.
        live.setList(channels)
        live.zap(1)
        // Six tunes at once: the seventh waits for the bucket.
        advanceTimeBy(1_100)
        assertEquals(7, server.zapLists.size)
        assertEquals(favorites, server.zapLists.last())
    }

    @Test
    fun anOpenChannelListIsInTheHeartbeatAndOpeningSendsOneAtOnce() = runTest {
        val server = FakeLiveServer()
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        live.start(channels[0], channels)
        runCurrent()
        advanceTimeBy(10_001)
        assertEquals(listOf(false), server.zapUiOpen)
        advanceTimeBy(3_000)
        live.setZapUiOpen(true)
        runCurrent()
        // At once, not with the next beat in 7 s: the server starts its preload again.
        assertEquals(listOf(false, true), server.zapUiOpen)
        // Closed and opened again within 2 s of that beat: no further one (the heartbeat limit).
        live.setZapUiOpen(false)
        live.setZapUiOpen(true)
        runCurrent()
        assertEquals(2, server.zapUiOpen.size)
        advanceTimeBy(10_001)
        assertEquals(listOf(false, true, true), server.zapUiOpen)
        live.setZapUiOpen(false)
        runCurrent()
        assertEquals(3, server.zapUiOpen.size)
        advanceTimeBy(10_001)
        assertEquals(false, server.zapUiOpen.last())
    }

    @Test
    fun openingWithoutASessionSendsNothing() = runTest {
        val server = FakeLiveServer()
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        live.setZapUiOpen(true)
        runCurrent()
        assertTrue(server.calls.isEmpty())
        // The first heartbeat of the session then says it.
        live.start(channels[0], channels)
        advanceTimeBy(10_001)
        assertEquals(listOf(true), server.zapUiOpen)
    }

    @Test
    fun aFallbackSourceIsASignAndOneMessagePerSession() = runTest {
        val server = FakeLiveServer()
        server.heartbeatAnswer = { beat(LiveHeartbeat.Notices.SOURCE_SWITCHED) }
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        val messages = mutableListOf<LiveMessage>()
        backgroundScope.launch { live.messages.toList(messages) }
        live.start(channels[0], channels)
        runCurrent()
        assertFalse(live.state.value.fallback)
        advanceTimeBy(10_001)
        // It plays on: a sign and a toast, no error, no new load.
        assertTrue(live.state.value.fallback)
        assertNull(live.state.value.error)
        assertEquals(listOf<LiveMessage>(LiveMessage.SourceSwitched), messages)
        advanceTimeBy(10_000)
        assertEquals(1, messages.size)
        // Back on the main source: the sign goes; a second switch in the same session tells nothing new.
        server.heartbeatAnswer = { beat() }
        advanceTimeBy(10_000)
        assertFalse(live.state.value.fallback)
        server.heartbeatAnswer = { beat(LiveHeartbeat.Notices.SOURCE_SWITCHED) }
        advanceTimeBy(10_000)
        assertTrue(live.state.value.fallback)
        assertEquals(1, messages.size)
        // Another channel: the sign goes with the switch until its own heartbeat says it.
        server.heartbeatAnswer = { beat() }
        live.select(channels[1])
        assertFalse(live.state.value.fallback)
        advanceTimeBy(10_001)
        assertFalse(live.state.value.fallback)
    }

    @Test
    fun aNewSessionMayTellItAgain() = runTest {
        val server = FakeLiveServer()
        var created = 0
        server.createAnswer = { channel -> ApiResult.Ok(FakeLiveServer.session("s-${++created}", created, channel)) }
        server.heartbeatAnswer = { beat(LiveHeartbeat.Notices.SOURCE_SWITCHED) }
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        val messages = mutableListOf<LiveMessage>()
        backgroundScope.launch { live.messages.toList(messages) }
        live.start(channels[0], channels)
        advanceTimeBy(10_001)
        live.onBackground()
        advanceTimeBy(LiveRules.BACKGROUND_END_MS + 1)
        live.onForeground()
        advanceTimeBy(10_001)
        assertEquals(2, messages.count { it == LiveMessage.SourceSwitched })
    }

    @Test
    fun aServerBefore150ChangesNothing() = runTest {
        // A 1.49.0 server: no source_switched; a newer server's unknown notice reads as unknown.
        val server = FakeLiveServer()
        server.heartbeatAnswer = { beat(LiveHeartbeat.Notices.RETRY_IN, LiveHeartbeat.Notices.UNKNOWN_DEFAULT_OPEN_API) }
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        val messages = mutableListOf<LiveMessage>()
        backgroundScope.launch { live.messages.toList(messages) }
        live.start(channels[0], channels)
        runCurrent()
        live.zap(1)
        runCurrent()
        advanceTimeBy(30_001)
        assertFalse(live.state.value.fallback)
        assertNull(live.state.value.error)
        assertTrue(messages.isEmpty())
        assertEquals(2, engine.loads.size)
        // Without a list named by the page, none goes out: the server takes all channels.
        assertEquals(listOf(null, null), server.zapLists)
        assertTrue(server.zapUiOpen.all { !it })
    }

    @Test
    fun theFirstPictureIsMeasuredFromTheCommand() = runTest {
        val lines = mutableListOf<String>()
        Log.sink = object : LogSink {
            override fun write(priority: Int, tag: String, message: String) {
                lines += message
            }
        }
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        advanceTimeBy(400)
        engine.emit(EngineEvent.FirstFrame)
        runCurrent()
        live.zap(1)
        runCurrent()
        advanceTimeBy(250)
        engine.emit(EngineEvent.FirstFrame)
        runCurrent()
        // A second first frame of the same tune (after a stall) is no new measurement.
        engine.emit(EngineEvent.FirstFrame)
        runCurrent()
        val frames = lines.filter { it.startsWith("first frame") }
        assertEquals(2, frames.size)
        assertTrue(frames[0], frames[0].contains("tune=1") && frames[0].contains("direction=direct") && frames[0].contains("answerMs=0") && frames[0].contains("frameMs=400"))
        assertTrue(frames[1], frames[1].contains("tune=2") && frames[1].contains("direction=next") && frames[1].contains("frameMs=250"))
        // Numbers and fixed names only: never the playlist or its token.
        assertTrue(lines.none { it.contains("LIVETOKEN") || it.contains("m3u8") })
    }
}
