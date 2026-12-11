package com.slouchcat.core.player

import com.slouchcat.core.player.testing.FakeLiveTvPlayer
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

/** Concept 31, 5.7 (device side) and 11.1: K31-F-16, K31-N-05 and the rule «Abstand zu Live». */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTvControllerTest {
    private val channel = 7L
    private val url = "http://server.test/api/v1/live/channels/7/stream"
    private val GIVE_UP = LiveTvController.GIVE_UP_MS

    private fun TestScope.controller(player: FakeLiveTvPlayer, signedIn: Boolean = true) =
        LiveTvController(backgroundScope, player, { id -> if (signedIn) "http://server.test/api/v1/live/channels/$id/stream" else null }, clock = { testScheduler.currentTime })
            .also { runCurrent() }

    /** Lets virtual time run to [until]; every new request fails at once. Returns when each request was opened. */
    private fun TestScope.failEveryRequest(player: FakeLiveTvPlayer, until: Long, failure: FakeLiveTvPlayer.() -> Unit): List<Long> {
        val opened = mutableListOf<Long>()
        var seen = 0
        while (testScheduler.currentTime < until) {
            if (player.opens.size > seen) {
                seen = player.opens.size
                opened += testScheduler.currentTime
                player.failure()
                runCurrent()
            } else {
                advanceTimeBy(100)
                runCurrent()
            }
        }
        return opened
    }

    /** 5.7: at once, after 0.5 s, 1 s, 2 s, then every 5 s; the start request at 0 comes first. */
    private val sequence = listOf(0L, 0L, 500L, 1_500L, 3_500L) + (8_500L..58_500L step 5_000L)

    @Test
    fun aStartOpensTheChannelsStreamAndPlaysOnceThePictureIsThere() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        runCurrent()
        assertEquals(listOf(url), player.opens)
        assertEquals(LiveTvState(channelId = channel), live.state.value)
        player.picture()
        runCurrent()
        assertEquals(LiveTvState(channelId = channel, playing = true), live.state.value)
        // The same channel again: nothing new is asked.
        live.start(channel)
        runCurrent()
        assertEquals(1, player.opens.size)
    }

    @Test
    fun theLoadingHintComesAfterOneSecondWithoutPicture() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        advanceTimeBy(999)
        runCurrent()
        assertFalse(live.state.value.loading)
        advanceTimeBy(1)
        runCurrent()
        assertTrue(live.state.value.loading)
        player.picture()
        runCurrent()
        assertFalse(live.state.value.loading)
        assertTrue(live.state.value.playing)
    }

    @Test
    fun aDropoutKeepsTheRequestAndShowsTheHintAfterOneSecond() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        player.stall()
        runCurrent()
        assertFalse(live.state.value.playing)
        assertFalse(live.state.value.loading)
        advanceTimeBy(1_000)
        runCurrent()
        assertTrue(live.state.value.loading)
        // Signs of life keep the request open: the device does not ask again (5.7).
        advanceTimeBy(10_000)
        runCurrent()
        assertEquals(1, player.opens.size)
        assertEquals(0, player.stops)
        player.picture()
        runCurrent()
        assertEquals(LiveTvState(channelId = channel, playing = true), live.state.value)
    }

    @Test
    fun theEndOfABodyThatPlayedAsksAgainAtOnce() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        advanceTimeBy(30_000)
        runCurrent()
        player.end()
        runCurrent()
        // A new generation: asked again at the same moment, the old request ended.
        assertEquals(2, player.opens.size)
        assertEquals(1, player.stops)
        assertNull(live.state.value.error)
        player.picture()
        runCurrent()
        assertTrue(live.state.value.playing)
    }

    @Test
    fun aSourceGoneForFiveSecondsComesBackWithoutHelp() = runTest {
        // K31-F-16: source 5 s gone, the picture returns without anyone pressing anything.
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        advanceTimeBy(10_000)
        runCurrent()
        player.end()
        runCurrent()
        failEveryRequest(player, until = 15_000) { fail() }
        // The request of the next attempt finds the source back.
        advanceTimeBy(5_000)
        runCurrent()
        player.picture()
        runCurrent()
        assertEquals(LiveTvState(channelId = channel, playing = true), live.state.value)
        // A new disturbance after the picture held starts a new sequence: at once again.
        advanceTimeBy(LiveTvController.STEADY_MS)
        runCurrent()
        val before = player.opens.size
        player.end()
        runCurrent()
        assertEquals(before + 1, player.opens.size)
    }

    @Test
    fun aSourceGoneForTwoMinutesEndsWithTheSequenceAndThenTheMessage() = runTest {
        // K31-F-16 and K31-N-05: the sequence of 5.7, the message after 60 s, then quiet.
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        val opened = failEveryRequest(player, until = 59_000) { fail() }
        assertEquals(sequence, opened)
        advanceTimeBy(999)
        runCurrent()
        assertNull(live.state.value.error)
        assertTrue(live.state.value.loading)
        advanceTimeBy(1)
        runCurrent()
        assertEquals(LiveTvState(channelId = channel, error = LiveTvError.Disturbed), live.state.value)
        assertTrue(LiveTvError.Disturbed.offersRetry)
        advanceTimeBy(10 * 60_000)
        runCurrent()
        assertEquals(sequence.size, player.opens.size)
    }

    @Test
    fun busySlotsFollowTheSameSequenceAndEndWithTheirOwnMessage() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        val opened = failEveryRequest(player, until = 60_000) { fail(409, "live_slots_busy") }
        assertEquals(sequence.size, opened.size)
        runCurrent()
        assertEquals(LiveTvError.SlotsBusy, live.state.value.error)
        advanceTimeBy(10 * 60_000)
        runCurrent()
        assertEquals(sequence.size, player.opens.size)
        // «Nochmals»: a new sequence, at once.
        live.retry()
        runCurrent()
        assertEquals(sequence.size + 1, player.opens.size)
        assertNull(live.state.value.error)
    }

    @Test
    fun noSignalFromTheServerFollowsTheSequenceAndEndsWithItsOwnMessage() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        val opened = failEveryRequest(player, until = 60_000) { fail(503, "live_no_signal") }
        assertEquals(sequence, opened)
        assertEquals(LiveTvError.NoSignal, live.state.value.error)
        assertTrue(LiveTvError.NoSignal.offersRetry)
    }

    @Test
    fun aRefusalThatAnotherAttemptCannotChangeEndsAtOnce() = runTest {
        // K31-N-05: after a refused sign-in no attempt at all; the other refusals likewise.
        val cases = listOf(
            Triple(401, null, LiveTvError.SignedOut),
            Triple(426, "app_too_old", LiveTvError.AppTooOld),
            Triple(404, "not_found", LiveTvError.NotAllowed),
            Triple(403, "watch_limit_reached", LiveTvError.WatchLimit),
            Triple(409, "stream_limit_reached", LiveTvError.StreamLimit),
            Triple(409, "sandbox", LiveTvError.Sandbox),
            Triple(409, "live_conversions_busy", LiveTvError.ConversionsBusy),
            Triple(415, "live_not_playable", LiveTvError.NotPlayable),
        )
        for ((status, code, error) in cases) {
            val player = FakeLiveTvPlayer()
            val live = controller(player)
            live.start(channel)
            runCurrent()
            player.fail(status, code)
            runCurrent()
            assertEquals("$status $code", LiveTvState(channelId = channel, error = error), live.state.value)
            advanceTimeBy(10 * 60_000)
            runCurrent()
            assertEquals("$status $code", 1, player.opens.size)
            // «Nochmals» only where a later attempt may find a free conversion.
            assertEquals("$status $code", error == LiveTvError.ConversionsBusy, error.offersRetry)
        }
    }

    @Test
    fun everyOtherRefusalOfTheClientEndsAtOnce() = runTest {
        // Concept 20.1: only `live_slots_busy` and the server's own failures are worth another attempt.
        val cases = listOf(409 to "something_new", 409 to null, 400 to "bad_request", 410 to null)
        for ((status, code) in cases) {
            val player = FakeLiveTvPlayer()
            val live = controller(player)
            live.start(channel)
            runCurrent()
            player.fail(status, code)
            runCurrent()
            advanceTimeBy(10 * 60_000)
            runCurrent()
            assertEquals("$status $code", 1, player.opens.size)
            assertEquals("$status $code", LiveTvError.Disturbed, live.state.value.error)
        }
    }

    @Test
    fun aStreamTheDeviceCannotPlayEndsAtOnceWithoutRetry() = runTest {
        for (failure in listOf(EngineFailure.VideoDecoder, EngineFailure.AudioDecoder, EngineFailure.Container)) {
            val player = FakeLiveTvPlayer()
            val live = controller(player)
            live.start(channel)
            player.picture()
            runCurrent()
            player.emit(LiveTvEvent.Failed(failure))
            runCurrent()
            advanceTimeBy(10 * 60_000)
            runCurrent()
            assertEquals("$failure", 1, player.opens.size)
            assertEquals("$failure", LiveTvState(channelId = channel, error = LiveTvError.NotPlayable), live.state.value)
        }
        assertFalse(LiveTvError.NotPlayable.offersRetry)
    }

    @Test
    fun theNetworkTheServerAndAnotherFailureStayInTheSequence() = runTest {
        val failures = listOf<FakeLiveTvPlayer.() -> Unit>(
            { emit(LiveTvEvent.Failed(EngineFailure.Network)) },
            { emit(LiveTvEvent.Failed(EngineFailure.Other)) },
            { fail(500, null) },
            { fail(502, "bad_gateway") },
            // B.12: the device treats 429 like 5xx.
            { fail(429, "live_too_many_requests") },
            { end() },
        )
        for (failure in failures) {
            val player = FakeLiveTvPlayer()
            val live = controller(player)
            val base = testScheduler.currentTime
            live.start(channel)
            val opened = failEveryRequest(player, until = base + 60_000, failure).map { it - base }
            assertEquals(sequence, opened)
            assertEquals(LiveTvError.Disturbed, live.state.value.error)
        }
    }

    @Test
    fun aDropoutWithoutEndGivesTheMessageSixtySecondsAfterThePictureWent() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        advanceTimeBy(30_000)
        runCurrent()
        // Signs of life keep the request open, but no picture comes back.
        player.stall()
        runCurrent()
        advanceTimeBy(GIVE_UP - 1)
        runCurrent()
        assertNull(live.state.value.error)
        advanceTimeBy(1)
        runCurrent()
        assertEquals(LiveTvState(channelId = channel, error = LiveTvError.Disturbed), live.state.value)
        // The open request ends with the message.
        assertEquals(1, player.stops)
        assertEquals(1, player.opens.size)
    }

    @Test
    fun anAttemptStillOpenAtTheMarkEndsWithTheMessage() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        failEveryRequest(player, until = 58_000) { fail() }
        // The attempt at 58.5 s opens and hangs: no answer, no picture.
        advanceTimeBy(1_000)
        runCurrent()
        assertEquals(sequence.size, player.opens.size)
        val stops = player.stops
        advanceTimeBy(GIVE_UP - testScheduler.currentTime - 1)
        runCurrent()
        assertNull(live.state.value.error)
        advanceTimeBy(1)
        runCurrent()
        assertEquals(LiveTvError.Disturbed, live.state.value.error)
        assertEquals(stops + 1, player.stops)
        advanceTimeBy(10 * 60_000)
        runCurrent()
        assertEquals(sequence.size, player.opens.size)
    }

    @Test
    fun aSourceThatIsReadyAndEndsAtOnceFollowsTheSequence() = runTest {
        // The attempt counter starts anew only after the picture held 10 s (concept 20.1).
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        val opened = mutableListOf<Long>()
        var seen = 0
        while (testScheduler.currentTime < 60_000 && opened.size < 100) {
            if (player.opens.size > seen) {
                seen = player.opens.size
                opened += testScheduler.currentTime
                player.picture()
                player.end()
                runCurrent()
            } else {
                advanceTimeBy(100)
                runCurrent()
            }
        }
        assertEquals(sequence, opened)
        assertEquals(LiveTvError.Disturbed, live.state.value.error)
    }

    @Test
    fun aPictureThatHeldTenSecondsStartsTheSequenceAnew() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        failEveryRequest(player, until = 3_000) { fail() }
        advanceTimeBy(1_000)
        runCurrent()
        player.picture()
        advanceTimeBy(LiveTvController.STEADY_MS)
        runCurrent()
        val before = player.opens.size
        player.end()
        runCurrent()
        // At once, as after a body that played; the message only 60 s from now.
        assertEquals(before + 1, player.opens.size)
        val base = testScheduler.currentTime
        failEveryRequest(player, until = base + GIVE_UP - 100) { fail() }
        advanceTimeBy(base + GIVE_UP - 1 - testScheduler.currentTime)
        runCurrent()
        assertNull(live.state.value.error)
        advanceTimeBy(1)
        runCurrent()
        assertEquals(LiveTvError.Disturbed, live.state.value.error)
    }

    @Test
    fun aFirstFrameBeforeTheNewRequestIsReadyIsNotThePicture() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        player.end()
        runCurrent()
        assertEquals(2, player.opens.size)
        // A late first-frame callback of the old request, tagged with the new one.
        player.emit(LiveTvEvent.FirstFrame)
        runCurrent()
        assertFalse(live.state.value.playing)
        player.picture()
        runCurrent()
        assertTrue(live.state.value.playing)
    }

    @Test
    fun aSignedOutSessionNeverAsks() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player, signedIn = false)
        live.start(channel)
        runCurrent()
        assertEquals(LiveTvError.SignedOut, live.state.value.error)
        assertTrue(player.opens.isEmpty())
        // No «Nochmals» either: the app returns to the sign-in.
        live.retry()
        advanceTimeBy(60_000)
        runCurrent()
        assertTrue(player.opens.isEmpty())
    }

    @Test
    fun theSpeedFollowsTheBufferWhileThePictureRuns() = runTest {
        // 11.1: within 0.97..1.03, 1 within the dead band.
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        player.aheadMs = 1_600
        advanceTimeBy(LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        player.aheadMs = 1_100
        advanceTimeBy(LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        player.aheadMs = 400
        advanceTimeBy(LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertEquals(listOf(1.02f, 1f, 0.98f), player.speeds)
        // During a dropout the rule rests.
        player.stall()
        runCurrent()
        player.aheadMs = 1_600
        advanceTimeBy(5 * LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertEquals(listOf(1.02f, 1f, 0.98f), player.speeds)
        assertEquals(1, player.opens.size)
        assertTrue(live.state.value.loading)
    }

    @Test
    fun aBufferFarAboveTheTargetAsksAgainAtMostOnceAMinute() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        player.aheadMs = LiveTvBuffering.TARGET_BUFFER_MS + LiveEdgeRule.REFETCH_ABOVE_TARGET_MS + 1
        advanceTimeBy(LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertEquals(2, player.opens.size)
        // The new request starts again with a burst above the limit: not asked again before a minute.
        player.picture()
        runCurrent()
        advanceTimeBy(LiveTvController.EDGE_REFETCH_GAP_MS - 2 * LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertEquals(2, player.opens.size)
        assertTrue(live.state.value.playing)
        advanceTimeBy(2 * LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertEquals(3, player.opens.size)
    }

    @Test
    fun aFixedSpeedNeverChangesTheSpeedAndAsksAgainOnceTheBufferGrew() = runTest {
        val player = FakeLiveTvPlayer().apply { speedFixed = true }
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        player.aheadMs = 1_600
        advanceTimeBy(3 * LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertTrue(player.speeds.isEmpty())
        assertEquals(1, player.opens.size)
        player.aheadMs = LiveTvBuffering.TARGET_BUFFER_MS + LiveEdgeRule.FIXED_SPEED_SLACK_MS + 1
        // The lowest of the last five checks decides.
        advanceTimeBy(4 * LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertEquals(1, player.opens.size)
        advanceTimeBy(LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertEquals(2, player.opens.size)
        assertTrue(live.state.value.error == null)
    }

    @Test
    fun aSawtoothBufferNeitherAsksAgainNorFlipsTheSpeed() = runTest {
        // A buffer fed in bursts: the rule reads the lowest value of the last checks.
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        repeat(4) {
            for (ahead in listOf(800L, 2_350L, 3_900L, 5_450L, 7_000L)) {
                player.aheadMs = ahead
                advanceTimeBy(LiveTvController.EDGE_CHECK_MS)
                runCurrent()
            }
        }
        assertEquals(1, player.opens.size)
        assertTrue(player.speeds.toString(), player.speeds.isEmpty())
        assertTrue(live.state.value.playing)
    }

    @Test
    fun whileThePlayerIsPausedOrSilencedTheRuleRestsAndThePictureDoesNotCountAsPlaying() = runTest {
        // Another app took the sound (audio focus): no new request would take it back.
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        player.pause(true)
        runCurrent()
        assertFalse(live.state.value.playing)
        player.aheadMs = LiveTvBuffering.MAX_BUFFER_MS.toLong()
        advanceTimeBy(10 * LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertEquals(1, player.opens.size)
        assertTrue(player.speeds.isEmpty())
        assertNull(live.state.value.error)
        player.pause(false)
        runCurrent()
        assertTrue(live.state.value.playing)
    }

    @Test
    fun aLateEventOfAnOldRequestChangesNothing() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        val old = player.load
        player.end()
        runCurrent()
        player.picture()
        runCurrent()
        player.emit(LiveTvEvent.Failed(EngineFailure.Refused, 401), load = old)
        player.emit(LiveTvEvent.Ended, load = old)
        runCurrent()
        assertEquals(LiveTvState(channelId = channel, playing = true), live.state.value)
        assertEquals(2, player.opens.size)
    }

    @Test
    fun leavingTheFullScreenEndsTheRequestAndNothingFollows() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        runCurrent()
        player.fail()
        runCurrent()
        // An attempt is waiting; leaving cancels it.
        player.fail()
        live.stop()
        advanceTimeBy(10 * 60_000)
        runCurrent()
        assertEquals(LiveTvState(), live.state.value)
        assertEquals(2, player.opens.size)
        live.close()
        assertTrue(player.released)
    }

    @Test
    fun everyRequestNamesThePlayerTheNeighboursAndTheCodecs() = runTest {
        // 6.4: one value per player instance; B.16: the neighbours; B.23: the decoders.
        val player = FakeLiveTvPlayer()
        val live = LiveTvController(backgroundScope, player, { id -> "http://server.test/api/v1/live/channels/$id/stream" }, { testScheduler.currentTime }, { "h264,aac" }, playerId = "p-1")
        runCurrent()
        live.start(channel, prev = 6, next = 8)
        runCurrent()
        assertEquals("$url?prev=6&next=8&codecs=h264%2Caac", player.opens.single())
        assertEquals(mapOf("X-Slouchcat-Player" to "p-1"), player.headers.single())
        // «Nochmals» asks for the same neighbours again.
        player.fail(404, "not_found")
        runCurrent()
        player.headers.clear()
        live.start(9)
        runCurrent()
        assertEquals("http://server.test/api/v1/live/channels/9/stream?codecs=h264%2Caac", player.opens.last())
        assertEquals("p-1", player.headers.single().getValue(LiveTvController.PLAYER_HEADER))
    }

    @Test
    fun aRandomPlayerValueMatchesTheContract() {
        val ids = List(50) { LiveTvController.newPlayerId() }
        assertTrue(ids.all { Regex("^[A-Za-z0-9_-]{1,64}$").matches(it) })
        assertEquals(50, ids.toSet().size)
    }

    @Test
    fun busySlotsCarryTheChannelsThatRunUntilThePictureComes() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        runCurrent()
        player.fail(409, "live_slots_busy", channels = listOf(3, 4))
        runCurrent()
        assertEquals(listOf(3L, 4L), live.state.value.running)
        val opened = failEveryRequest(player, until = GIVE_UP + 1_000) { fail(409, "live_slots_busy", channels = listOf(4)) }
        assertTrue(opened.size > 1)
        assertEquals(LiveTvState(channelId = channel, error = LiveTvError.SlotsBusy, running = listOf(4)), live.state.value)
        live.retry()
        runCurrent()
        player.picture()
        runCurrent()
        assertEquals(LiveTvState(channelId = channel, playing = true), live.state.value)
    }

    @Test
    fun holdEndsTheRequestBeforeAtOnceAndStartAsksLater() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        live.hold(8)
        runCurrent()
        // The old picture and sound end at once; nothing is asked for 8 yet.
        assertEquals(1, player.stops)
        assertEquals(1, player.opens.size)
        assertEquals(LiveTvState(channelId = 8), live.state.value)
        advanceTimeBy(2 * GIVE_UP)
        runCurrent()
        assertEquals(LiveTvState(channelId = 8), live.state.value)
        live.hold(8)
        live.start(8)
        runCurrent()
        assertEquals(listOf(url, "http://server.test/api/v1/live/channels/8/stream"), player.opens)
        assertEquals(1, player.stops)
    }

    @Test
    fun anUnplayableChannelIsNeverAskedFor() = runTest {
        val player = FakeLiveTvPlayer()
        val live = controller(player)
        live.start(channel)
        player.picture()
        runCurrent()
        live.notPlayable(8)
        advanceTimeBy(10 * 60_000)
        runCurrent()
        assertEquals(1, player.opens.size)
        assertEquals(LiveTvState(channelId = 8, error = LiveTvError.NotPlayable), live.state.value)
        // The message offers no «Nochmals».
        assertFalse(live.state.value.error!!.offersRetry)
    }

    /** A channel that plays, then Pause. */
    private fun TestScope.paused(player: FakeLiveTvPlayer): LiveTvController {
        val live = controller(player)
        live.start(channel)
        runCurrent()
        player.picture()
        runCurrent()
        live.togglePause()
        runCurrent()
        return live
    }

    @Test
    fun pauseStandsThePictureAndResumePlaysOnBehindLiveWithoutTheEdgeRule() = runTest {
        val player = FakeLiveTvPlayer()
        val live = paused(player)
        assertEquals(listOf("open", "pause"), player.calls)
        assertTrue(live.state.value.paused)
        assertTrue(live.state.value.behind)
        assertFalse(live.state.value.playing)
        // The lag follows the store; the rule «Abstand zu Live» rests: a buffer far above the target asks nothing.
        player.behindMs = 252_000
        player.aheadMs = 9_000
        live.togglePause()
        runCurrent()
        advanceTimeBy(10 * LiveTvController.EDGE_CHECK_MS)
        runCurrent()
        assertEquals(listOf("open", "pause", "resume"), player.calls)
        assertEquals(252_000, live.state.value.behindMs)
        assertTrue(live.state.value.playing)
        assertTrue(live.state.value.behind)
        assertTrue(player.speeds.all { it == 1f })
        // Fast-forward: the store is discarded and the live edge asked for again.
        live.live()
        runCurrent()
        assertEquals(listOf("open", "pause", "resume", "stop", "open"), player.calls)
        assertEquals(LiveTvState(channelId = channel), live.state.value)
    }

    @Test
    fun aBreakBehindLiveAsksAgainAsTheNextPieceAndKeepsThePause() = runTest {
        val player = FakeLiveTvPlayer()
        val live = paused(player)
        player.fail()
        runCurrent()
        // At once, as the store's next piece: no stop, the kept part stays.
        assertEquals(listOf("open", "pause", "reconnect"), player.calls)
        assertEquals(listOf(url), player.reconnects)
        player.receiving()
        player.end()
        // The second attempt of the sequence comes after 0.5 s.
        advanceTimeBy(500)
        runCurrent()
        assertEquals(2, player.reconnects.size)
        assertTrue(live.state.value.paused)
        assertNull(live.state.value.error)
        live.live()
        runCurrent()
    }

    @Test
    fun whenTheAttemptsEndBehindLiveTheKeptPartPlaysAndThenTheMessageShows() = runTest {
        val player = FakeLiveTvPlayer()
        val live = paused(player)
        player.fail()
        runCurrent()
        var seen = 0
        while (testScheduler.currentTime < GIVE_UP + 1_000) {
            if (player.reconnects.size > seen) {
                seen = player.reconnects.size
                player.fail()
            } else {
                advanceTimeBy(100)
            }
            runCurrent()
        }
        assertTrue(seen > 1)
        // The reception ended; the pause and its kept part stay.
        assertTrue(player.calls.contains("endReception"))
        assertFalse(player.calls.contains("stop"))
        assertNull(live.state.value.error)
        assertTrue(live.state.value.paused)
        player.drained()
        runCurrent()
        assertEquals(LiveTvError.Disturbed, live.state.value.error)
        assertFalse(live.state.value.behind)
        assertEquals("stop", player.calls.last())
    }

    @Test
    fun aFullStoreEndsTheReceptionAndAfterItsKeptPartTheChannelIsLiveAgain() = runTest {
        val player = FakeLiveTvPlayer()
        val live = paused(player)
        player.full()
        runCurrent()
        assertTrue(live.state.value.pauseFull)
        advanceTimeBy(GIVE_UP)
        runCurrent()
        // Nothing is asked while full.
        assertEquals(listOf("open", "pause"), player.calls)
        live.togglePause()
        runCurrent()
        player.drained()
        runCurrent()
        assertEquals(listOf("open", "pause", "resume", "stop", "open"), player.calls)
        assertEquals(LiveTvState(channelId = channel, backToLive = true), live.state.value)
        player.picture()
        runCurrent()
        assertTrue(live.state.value.playing)
        assertFalse(live.state.value.behind)
    }

    @Test
    fun anotherChannelDiscardsThePause() = runTest {
        val player = FakeLiveTvPlayer()
        val live = paused(player)
        live.start(8)
        runCurrent()
        assertEquals(listOf("open", "pause", "stop", "open"), player.calls)
        assertEquals(LiveTvState(channelId = 8), live.state.value)
        // Pause only while the picture is there.
        live.togglePause()
        runCurrent()
        assertFalse(live.state.value.paused)
        live.stop()
    }
}
