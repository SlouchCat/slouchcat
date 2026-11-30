package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveDecision
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveStartError
import com.slouchcat.core.api.generated.models.LiveStartingReason
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.testing.liveChannel
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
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

/**
 * The live session of the apps (concept 28 `05` 5.3, `14` 4.8 to 4.12, T-9, T-21): one player for
 * every switch, the heartbeat, «starting» until «live», the throttled tunes, the background, the
 * pictures of the errors.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveControllerTest {
    private val channels = (1L..6L).map { liveChannel(it) }
    private val caps = PlaybackCapabilities(video = listOf("h264"), audio = listOf("aac"), hls = PlaybackCapabilities.Hls.MSE, interlacedOk = true)

    private fun TestScope.controller(server: FakeLiveServer, engine: FakeEngine, rightCheck: suspend () -> Boolean? = { null }) = LiveController(
        scope = backgroundScope,
        finalScope = backgroundScope,
        server = server,
        engine = engine,
        capabilities = { caps },
        clock = { testScheduler.currentTime },
        rightCheck = rightCheck,
    )

    @Test
    fun aLiveAnswerLoadsThePlaylistAtOnceWithItsCapabilities() = runTest {
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        assertEquals(listOf("create:1"), server.calls)
        assertEquals(caps, server.capabilities.single())
        val (media, start, play) = engine.loads.single()
        assertEquals("http://server.test/api/v1/live/play/s-1/1/index.m3u8?lt=LIVETOKEN1", media.url)
        assertTrue(media.hls && media.live)
        // The start point comes from the server (EXT-X-START): the default position, not a seek.
        assertEquals(PlayerEngine.LIVE_EDGE, start)
        assertTrue(play)
        assertEquals(1L, live.state.value.channel?.id)
        // The token never shows in what the engine media say about themselves (rule 10).
        assertFalse(media.toString().contains("LIVETOKEN"))
    }

    @Test
    fun startingWaitsForTheHeartbeatThatReportsLive() = runTest {
        val server = FakeLiveServer().apply { tuneState = LiveSessionState.STARTING }
        var beat = LiveHeartbeat(state = LiveSessionState.STARTING, expiresInSeconds = 60, startingReason = LiveStartingReason.WAITING_PICTURE)
        server.heartbeatAnswer = { ApiResult.Ok(beat) }
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        assertTrue(engine.loads.isEmpty())
        advanceTimeBy(LiveRules.STARTING_POLL_MS + 1)
        assertEquals(LiveStartingReason.WAITING_PICTURE, live.state.value.startingReason)
        assertTrue(engine.loads.isEmpty())
        beat = LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60)
        advanceTimeBy(LiveRules.STARTING_POLL_MS)
        assertEquals(1, engine.loads.size)
        // Once it plays, the heartbeat goes every 10 s.
        val before = server.count("beat:")
        advanceTimeBy(9_000)
        assertEquals(before, server.count("beat:"))
        advanceTimeBy(1_100)
        assertEquals(before + 1, server.count("beat:"))
    }

    @Test
    fun aFailedStartShowsItsPicture() = runTest {
        val server = FakeLiveServer().apply { tuneState = LiveSessionState.STARTING }
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.START_FAILED, expiresInSeconds = 60, startError = LiveStartError(LiveStartError.Code.LIVE_SOURCE_REJECTED))) }
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        live.start(channels[0], channels)
        advanceTimeBy(LiveRules.STARTING_POLL_MS + 1)
        assertEquals(LiveError.SourceRefused, live.state.value.error)
        assertEquals(LiveError.Unreachable, LiveController.startError(LiveStartError(LiveStartError.Code.LIVE_START_TIMEOUT)))
        assertEquals(LiveError.Busy, LiveController.startError(LiveStartError(LiveStartError.Code.LIVE_CAPACITY)))
    }

    /** Contract 1.50.0: a missing confirmation, in the answer of the start and in the heartbeat. */
    @Test
    fun aChannelWithoutItsConfirmationIsNoOutageAndTheNextOnePlays() = runTest {
        val refused = LiveStartError(LiveStartError.Code.LIVE_CHANNEL_NOT_PERMITTED)
        val server = FakeLiveServer()
        server.createAnswer = { channel -> ApiResult.Ok(FakeLiveServer.session("s-1", 1, channel, LiveSessionState.START_FAILED).copy(startError = refused)) }
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        assertEquals(LiveError.NotPermitted, live.state.value.error)
        assertEquals(channels[0].id, live.state.value.channel?.id)
        assertTrue(engine.loads.isEmpty())
        // «Anderer Sender»: the same session tunes on.
        live.select(channels[1])
        runCurrent()
        assertNull(live.state.value.error)
        assertEquals(1, engine.loads.size)
        // The heartbeat while it starts says it too.
        val starting = FakeLiveServer().apply { tuneState = LiveSessionState.STARTING }
        starting.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.START_FAILED, expiresInSeconds = 60, startError = refused)) }
        val later = controller(starting, FakeEngine { testScheduler.currentTime })
        later.start(channels[0], channels)
        advanceTimeBy(LiveRules.STARTING_POLL_MS + 1)
        assertEquals(LiveError.NotPermitted, later.state.value.error)
    }

    /** The row of the chosen channel follows the session, not the list read earlier, in both directions. */
    @Test
    fun theChosenRowTakesItsStateFromTheSession() = runTest {
        val locked = channels[0].copy(state = LiveChannelState.NOT_PERMITTED)
        val server = FakeLiveServer().apply { tuneState = LiveSessionState.STARTING }
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        // The list still has the lock. Before the answer: the lock, and no «Läuft gerade» beside it.
        live.start(locked, listOf(locked, channels[1]))
        assertEquals(LiveChannelState.NOT_PERMITTED, live.state.value.shown(locked).state)
        assertFalse(live.state.value.plays(locked))
        // The session answers with the state of now: no old lock hides a channel that plays.
        runCurrent()
        assertEquals(LiveChannelState.OK, live.state.value.shown(locked).state)
        assertTrue(live.state.value.plays(locked))
        assertFalse(live.state.value.plays(channels[1]))
        assertEquals(channels[1], live.state.value.shown(channels[1]))
        // The other direction: a list from before says nothing, the start fails. No «Läuft gerade».
        val failed = LiveState(channel = channels[0], error = LiveError.NotPermitted)
        assertEquals(LiveChannelState.NOT_PERMITTED, failed.shown(channels[0]).state)
        for (error in LiveError.entries) assertFalse(error.name, failed.copy(error = error).plays(channels[0]))
        // A picture proves an old lock wrong, also one the session's answer still had.
        val playing = LiveState(channel = locked, picture = true)
        assertEquals(LiveChannelState.UNKNOWN, playing.shown(locked).state)
        assertTrue(playing.plays(locked))
        // The rest of the entry (now and next) stays the one of the list.
        assertEquals(locked.name, playing.shown(locked).name)
    }

    /** «Gestört» of the chosen channel is the one of the newest answer, in both orders of a list and the session. */
    @Test
    fun theNewestAnswerSaysWhetherTheChosenChannelIsDisturbed() = runTest {
        val disturbed = channels[0].copy(state = LiveChannelState.DISTURBED)
        val server = FakeLiveServer()
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        // The session answers, then «Liste: …» reads the channels again: the list is newer.
        live.start(channels[0], channels)
        runCurrent()
        assertEquals(LiveChannelState.OK, live.state.value.shown(channels[0]).state)
        live.setList(listOf(disturbed, channels[1]))
        for (entry in listOf(disturbed, channels[0])) assertEquals(LiveChannelState.DISTURBED, live.state.value.shown(entry).state)
        // A list without the chosen channel says nothing about it.
        live.setList(listOf(channels[1]))
        assertEquals(LiveChannelState.DISTURBED, live.state.value.shown(channels[0]).state)
        // Away and back, the list is read while the tune still waits: the answer of the session is newer.
        live.select(channels[1])
        advanceTimeBy(5_000)
        val gate = CompletableDeferred<Unit>()
        server.tuneGate = gate
        live.select(disturbed)
        advanceTimeBy(5_000)
        assertEquals(LiveChannelState.DISTURBED, live.state.value.shown(disturbed).state)
        live.setList(listOf(disturbed, channels[1]))
        assertEquals(LiveChannelState.DISTURBED, live.state.value.shown(channels[0]).state)
        gate.complete(Unit)
        runCurrent()
        for (entry in listOf(disturbed, channels[0])) assertEquals(LiveChannelState.OK, live.state.value.shown(entry).state)
    }

    /** Before any answer since the choice a row says what its own list read: the chosen entry may be older. */
    @Test
    fun beforeAnAnswerARowKeepsWhatItsListSays() = runTest {
        val server = FakeLiveServer().apply { createGate = CompletableDeferred() }
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        live.start(channels[0], channels)
        runCurrent()
        val disturbed = channels[0].copy(state = LiveChannelState.DISTURBED)
        assertEquals(LiveChannelState.DISTURBED, live.state.value.shown(disturbed).state)
        assertEquals(LiveChannelState.OK, live.state.value.shown(channels[0]).state)
    }

    /** A newer «Gestört» stays beside «nicht erreichbar», also in the rows of a list read before it. */
    @Test
    fun aNewerOutageStaysBesideTheErrorPicture() = runTest {
        val server = FakeLiveServer()
        server.createAnswer = { channel ->
            ApiResult.Ok(FakeLiveServer.session("s-1", 1, channel, LiveSessionState.START_FAILED).copy(startError = LiveStartError(LiveStartError.Code.LIVE_SOURCE_UNREACHABLE)))
        }
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        live.start(channels[0], channels)
        runCurrent()
        assertEquals(LiveError.Unreachable, live.state.value.error)
        live.setList(listOf(channels[0].copy(state = LiveChannelState.DISTURBED)))
        assertEquals(LiveChannelState.DISTURBED, live.state.value.shown(channels[0]).state)
    }

    /**
     * Without an answer of the session an old lock goes beside another error: that says why the
     * channel does not play. An answer read after it counts again; only a missing confirmation
     * always shows the lock.
     */
    @Test
    fun anOldLockGoesBesideAnotherError() = runTest {
        val locked = channels[0].copy(state = LiveChannelState.NOT_PERMITTED)
        val server = FakeLiveServer()
        server.createAnswer = { ApiResult.Failed(409, LiveController.STREAM_LIMIT) }
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        live.start(locked, listOf(locked, channels[1]))
        assertEquals(LiveChannelState.NOT_PERMITTED, live.state.value.shown(locked).state)
        runCurrent()
        assertEquals(LiveError.StreamLimit, live.state.value.error)
        assertEquals(LiveChannelState.UNKNOWN, live.state.value.shown(locked).state)
        assertFalse(live.state.value.plays(locked))
        // «Gestört» is no lock: it stays.
        assertEquals(LiveChannelState.DISTURBED, live.state.value.shown(locked.copy(state = LiveChannelState.DISTURBED)).state)
        // Trying again brings the old lock back neither while it waits nor at the same error.
        live.retry()
        assertEquals(LiveChannelState.UNKNOWN, live.state.value.shown(locked).state)
        runCurrent()
        assertEquals(LiveChannelState.UNKNOWN, live.state.value.shown(locked).state)
        // A list read after the error is newer than it.
        live.setList(listOf(locked, channels[1]))
        assertEquals(LiveChannelState.NOT_PERMITTED, live.state.value.shown(locked).state)
        // Another channel starts anew.
        server.createAnswer = { ApiResult.Failed(503, null) }
        live.select(channels[1].copy(state = LiveChannelState.NOT_PERMITTED))
        assertEquals(LiveChannelState.NOT_PERMITTED, live.state.value.shown(channels[1].copy(state = LiveChannelState.NOT_PERMITTED)).state)
    }

    /** Every code has its picture; one of a newer server (or none) is the general error, never an outage. */
    @Test
    fun anUnknownStartErrorIsTheGeneralOne() {
        val pictures = LiveStartError.Code.entries.associateWith { LiveController.startError(LiveStartError(it)) }
        assertEquals(LiveError.Failed, pictures[LiveStartError.Code.UNKNOWN_DEFAULT_OPEN_API])
        assertEquals(LiveError.Failed, LiveController.startError(null))
        assertEquals(
            setOf(LiveStartError.Code.LIVE_SOURCE_UNREACHABLE, LiveStartError.Code.LIVE_SOURCE_NO_PICTURE, LiveStartError.Code.LIVE_START_TIMEOUT),
            pictures.filterValues { it == LiveError.Unreachable }.keys,
        )
        assertEquals(setOf(LiveStartError.Code.LIVE_CHANNEL_NOT_PERMITTED), pictures.filterValues { it == LiveError.NotPermitted }.keys)
    }

    @Test
    fun aRefusedTranscodeWithoutContainmentIsTranscodeOff() = runTest {
        // The answer of the start already knows the decision: «Umwandlung nicht verfügbar», not «ausgelastet».
        val refused = LiveDecision(path = LiveDecision.Path.VIDEO_TRANSCODE, reason = LiveController.CONTAINMENT_UNAVAILABLE)
        val server = FakeLiveServer()
        server.createAnswer = { channel ->
            ApiResult.Ok(
                FakeLiveServer.session("s-1", 1, channel, LiveSessionState.START_FAILED)
                    .copy(decision = refused, startError = LiveStartError(LiveStartError.Code.TRANSCODE_BUSY)),
            )
        }
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        live.start(channels[0], channels)
        runCurrent()
        assertEquals(LiveError.TranscodeOff, live.state.value.error)
        // The heartbeat carries no decision: the one of the last answer names the cause.
        val starting = FakeLiveServer().apply { tuneState = LiveSessionState.STARTING }
        starting.createAnswer = { channel -> ApiResult.Ok(FakeLiveServer.session("s-2", 1, channel, LiveSessionState.STARTING).copy(decision = refused)) }
        starting.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.START_FAILED, expiresInSeconds = 60, startError = LiveStartError(LiveStartError.Code.TRANSCODE_BUSY))) }
        val later = controller(starting, FakeEngine { testScheduler.currentTime })
        later.start(channels[0], channels)
        advanceTimeBy(LiveRules.STARTING_POLL_MS + 1)
        assertEquals(LiveError.TranscodeOff, later.state.value.error)
        // A busy transcode with another reason stays «ausgelastet».
        assertEquals(LiveError.Busy, LiveController.startError(LiveStartError(LiveStartError.Code.TRANSCODE_BUSY), LiveDecision(path = LiveDecision.Path.VIDEO_TRANSCODE)))
        assertEquals(LiveError.Busy, LiveController.startError(LiveStartError(LiveStartError.Code.TRANSCODE_BUSY), null))
    }

    @Test
    fun aChannelWithoutItsSoundSaysSoQuietly() = runTest {
        val server = FakeLiveServer()
        server.createAnswer = { channel ->
            ApiResult.Ok(
                FakeLiveServer.session("s-1", 1, channel).copy(
                    decision = LiveDecision(path = LiveDecision.Path.ORIGINAL, reason = "audio_codec", audioOmitted = LiveDecision.AudioOmitted.CONTAINMENT_UNAVAILABLE),
                ),
            )
        }
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60, notices = listOf(LiveHeartbeat.Notices.AUDIO_NEEDS_TRANSCODE))) }
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        // It plays: a hint, no error.
        assertTrue(live.state.value.audioOmitted)
        assertNull(live.state.value.error)
        assertEquals(1, engine.loads.size)
        advanceTimeBy(10_001)
        assertTrue(live.state.value.audioOmitted)
        // The next channel has its sound: the hint goes with the switch and stays away.
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60)) }
        live.select(channels[1])
        assertFalse(live.state.value.audioOmitted)
        advanceTimeBy(11_000)
        assertFalse(live.state.value.audioOmitted)
        // An unknown notice and an unknown reason (a newer server) read as unknown: no hint.
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60, notices = listOf(LiveHeartbeat.Notices.UNKNOWN_DEFAULT_OPEN_API))) }
        advanceTimeBy(10_001)
        assertFalse(live.state.value.audioOmitted)
        assertFalse(LiveController.audioOmitted(LiveDecision(path = LiveDecision.Path.ORIGINAL, audioOmitted = LiveDecision.AudioOmitted.UNKNOWN_DEFAULT_OPEN_API)))
    }

    @Test
    fun onePlayerForFiftySwitches() = runTest {
        val server = FakeLiveServer()
        var engines = 0
        val engine = FakeEngine { testScheduler.currentTime }.also { engines++ }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        repeat(50) {
            live.zap(1)
            advanceTimeBy(1_100)
        }
        assertEquals(1, engines)
        assertTrue(live.engine === engine)
        assertEquals(1, server.count("create:"))
        assertEquals(50, server.count("tune:"))
        assertEquals(51, engine.loads.size)
        assertFalse(engine.released)
        live.close()
        runCurrent()
        assertTrue(engine.released)
        assertEquals("end:s-1", server.calls.last())
    }

    @Test
    fun fastZappingShowsEachChannelAtOnceAndTunesOnlyTheLast() = runTest {
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        // Five tunes go at once (the burst), the next waits for the bucket.
        repeat(5) {
            live.zap(1)
            runCurrent()
        }
        assertEquals(5, server.count("tune:"))
        assertEquals(6L, live.state.value.channel?.id)
        // The ring: past the end to the beginning; the banner shows each choice at once.
        live.zap(1)
        assertEquals(1L, live.state.value.channel?.id)
        live.zap(1)
        assertEquals(2L, live.state.value.channel?.id)
        runCurrent()
        assertEquals(5, server.count("tune:"))
        // The old picture went at once: no frozen picture of the channel before.
        assertFalse(live.state.value.picture)
        advanceTimeBy(1_100)
        assertEquals(6, server.count("tune:"))
        assertEquals("tune:2", server.calls.last { it.startsWith("tune:") })
    }

    @Test
    fun anOlderTuneThatAnswersLateIsDropped() = runTest {
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        val gate = CompletableDeferred<Unit>()
        server.tuneGate = gate
        live.select(channels[1])
        runCurrent()
        live.select(channels[2])
        runCurrent()
        gate.complete(Unit)
        runCurrent()
        // Both answers came; only the newer one loads.
        assertEquals(2, engine.loads.size)
        assertEquals(3L, live.state.value.channel?.id)
        assertTrue(engine.loads.last().first.url.contains("index.m3u8"))
    }

    @Test
    fun aSupersededAnswerIsNoError() = runTest {
        val server = FakeLiveServer()
        server.tuneAnswer = { _, _ -> ApiResult.Failed(409, LiveController.SUPERSEDED) }
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        live.start(channels[0], channels)
        runCurrent()
        live.select(channels[1])
        runCurrent()
        assertNull(live.state.value.error)
    }

    @Test
    fun aGoneSessionOpensANewOne() = runTest {
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        server.heartbeatAnswer = { ApiResult.Failed(410, "live_session_gone") }
        advanceTimeBy(10_100)
        assertEquals(2, server.count("create:"))
        assertEquals(2, engine.loads.size)
        assertNull(live.state.value.error)
    }

    @Test
    fun aRefusedNewSessionWithoutTheRightSaysSo() = runTest {
        val server = FakeLiveServer()
        val live = controller(server, FakeEngine { testScheduler.currentTime }, rightCheck = { false })
        live.start(channels[0], channels)
        runCurrent()
        server.heartbeatAnswer = { ApiResult.Failed(410, "live_session_gone") }
        server.createAnswer = { ApiResult.NotFound }
        advanceTimeBy(10_100)
        assertEquals(LiveError.RightRevoked, live.state.value.error)
    }

    @Test
    fun aTuneToAChannelNoLongerOfferedIsGone() = runTest {
        val server = FakeLiveServer()
        server.tuneAnswer = { _, _ -> ApiResult.NotFound }
        val live = controller(server, FakeEngine { testScheduler.currentTime }, rightCheck = { true })
        live.start(channels[0], channels)
        runCurrent()
        live.select(channels[1])
        runCurrent()
        assertEquals(LiveError.Gone, live.state.value.error)
    }

    @Test
    fun refusalsOfTheStart() = runTest {
        for ((answer, error) in listOf(
            ApiResult.Failed(409, LiveController.STREAM_LIMIT) to LiveError.StreamLimit,
            ApiResult.NotAllowed(LiveController.WATCH_LIMIT) to LiveError.WatchLimit,
            ApiResult.Failed(503, LiveController.CAPACITY) to LiveError.Busy,
            ApiResult.Failed(503, LiveController.TRANSCODE_BUSY) to LiveError.Busy,
            ApiResult.Offline to LiveError.Network,
        )) {
            val server = FakeLiveServer().apply { createAnswer = { answer } }
            val live = controller(server, FakeEngine { testScheduler.currentTime })
            live.start(channels[0], channels)
            runCurrent()
            assertEquals(error, live.state.value.error)
        }
    }

    @Test
    fun aDecoderFailureIsNotPlayableAndANetworkFailureLoadsAgain() = runTest {
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        engine.ready()
        runCurrent()
        assertTrue(live.state.value.picture)
        engine.emit(EngineEvent.Failed(EngineFailure.Network))
        runCurrent()
        // The heartbeat said «live»: the playlist loads again on the same player.
        assertEquals(2, engine.loads.size)
        assertNull(live.state.value.error)
        engine.emit(EngineEvent.Failed(EngineFailure.VideoDecoder))
        runCurrent()
        assertEquals(LiveError.NotPlayable, live.state.value.error)
    }

    @Test
    fun aStallAfterThePictureKeepsItAndSaysReconnecting() = runTest {
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        engine.emit(EngineEvent.Buffering(true))
        runCurrent()
        assertFalse(live.state.value.reconnecting)
        engine.ready()
        runCurrent()
        engine.emit(EngineEvent.Buffering(true))
        runCurrent()
        assertTrue(live.state.value.reconnecting)
        engine.emit(EngineEvent.Buffering(false))
        runCurrent()
        assertFalse(live.state.value.reconnecting)
    }

    @Test
    fun aShortBreakInTheBackgroundKeepsTheSession() = runTest {
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        engine.ready()
        runCurrent()
        live.onBackground()
        assertFalse(engine.wantsPlay)
        advanceTimeBy(20_000)
        live.onForeground()
        runCurrent()
        assertTrue(engine.wantsPlay)
        assertEquals(1, server.count("create:"))
        assertEquals(0, server.count("end:"))
    }

    @Test
    fun thirtySecondsInTheBackgroundEndTheSessionAndTheReturnTunesAgain() = runTest {
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        val messages = mutableListOf<LiveMessage>()
        backgroundScope.launch { live.messages.toList(messages) }
        live.start(channels[2], channels)
        runCurrent()
        live.onBackground()
        advanceTimeBy(LiveRules.BACKGROUND_END_MS + 1)
        assertEquals("end:s-1", server.calls.last())
        live.onForeground()
        runCurrent()
        assertEquals(listOf("create:3", "create:3"), server.calls.filter { it.startsWith("create:") })
        assertEquals(LiveMessage.Retuned, messages.last())
        assertEquals(2, engine.loads.size)
    }

    @Test
    fun theWrapOfTheRingIsAMessage() = runTest {
        val server = FakeLiveServer()
        val live = controller(server, FakeEngine { testScheduler.currentTime })
        val messages = mutableListOf<LiveMessage>()
        backgroundScope.launch { live.messages.toList(messages) }
        live.start(channels[5], channels)
        runCurrent()
        live.zap(1)
        runCurrent()
        assertEquals(LiveMessage.Wrapped(channels[0], toStart = true), messages.single())
    }

    @Test
    fun aNewTokenAfterElevenHoursSwapsTheAddress() = runTest {
        val server = FakeLiveServer()
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60, playlistUrl = "/api/v1/live/play/s-1/1/index.m3u8?lt=NEW")) }
        advanceTimeBy(10_100)
        assertEquals(2, engine.loads.size)
        assertTrue(engine.loads.last().first.url.endsWith("lt=NEW"))
        // The same address again changes nothing.
        advanceTimeBy(10_000)
        assertEquals(2, engine.loads.size)
    }

    @Test
    fun aSessionThatAnswersAfterTheCloseIsEndedAtOnce() = runTest {
        val server = FakeLiveServer()
        val gate = CompletableDeferred<Unit>()
        server.createGate = gate
        val engine = FakeEngine { testScheduler.currentTime }
        val live = controller(server, engine)
        live.start(channels[0], channels)
        runCurrent()
        live.close()
        gate.complete(Unit)
        runCurrent()
        assertEquals(listOf("create:1", "end:s-1"), server.calls)
        assertTrue(engine.loads.isEmpty())
    }
}
