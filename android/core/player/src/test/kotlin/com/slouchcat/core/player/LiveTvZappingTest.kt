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

/** Concept 31, 6.4 and 11.5 (device side): K31-F-13, K31-F-50, B.13, B.14, B.16, B.23. */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTvZappingTest {
    private val base = "http://server.test/api/v1/live/channels"

    /** Channels 1 to 3 and 12, 21; ids are ten times the number. */
    private val channels = listOf(1, 2, 3, 12, 21).map { ZapChannel(id = it * 10L, number = it) }

    private class Setup(val player: FakeLiveTvPlayer, val live: LiveTvController, val zap: LiveTvZapping)

    private fun TestScope.setup(all: List<ZapChannel> = channels, ring: List<ZapChannel> = all): Setup {
        val player = FakeLiveTvPlayer()
        val live = LiveTvController(backgroundScope, player, { id -> "$base/$id/stream" }, { testScheduler.currentTime })
        val zap = LiveTvZapping(backgroundScope, live)
        zap.channels(all, ring)
        runCurrent()
        return Setup(player, live, zap)
    }

    /** The channel ids of the requests opened, in order. */
    private fun FakeLiveTvPlayer.channelsAsked(): List<Long> = opens.map { it.removePrefix("$base/").substringBefore('/').toLong() }

    @Test
    fun everyKeyShowsAndLoadsAtOnceAndEndsTheRequestBefore() = runTest {
        val s = setup()
        s.zap.play(10)
        runCurrent()
        s.player.picture()
        runCurrent()
        s.zap.step(+1)
        runCurrent()
        assertEquals(20L, s.zap.state.value.channelId)
        assertEquals(20L, s.live.state.value.channelId)
        assertEquals(listOf(10L, 20L), s.player.channelsAsked())
        assertEquals(1, s.player.stops)
        s.zap.step(-1)
        runCurrent()
        assertEquals(listOf(10L, 20L, 10L), s.player.channelsAsked())
        assertEquals(3, s.zap.state.value.changes)
    }

    @Test
    fun tenSwitchesInTwoSecondsEndWithOneRequestOnTheLastChannel() = runTest {
        // K31-F-13 on the device: every press loads, each ends the one before; one request stays.
        val s = setup()
        s.zap.play(10)
        runCurrent()
        repeat(10) {
            s.zap.step(+1)
            s.zap.release()
            advanceTimeBy(200)
            runCurrent()
        }
        assertEquals(11, s.player.opens.size)
        assertEquals(10, s.player.stops)
        // 1 → 2 → 3 → 12 → 21 → 1 → … ten steps on: index 10 % 5 = 0.
        assertEquals(10L, s.live.state.value.channelId)
        assertEquals(s.player.calls.count { it == "open" } - 1, s.player.calls.count { it == "stop" })
    }

    /** N4: a held key whose release never came: the next press of its own loads at once. */
    @Test
    fun aNewPressAfterALostReleaseLoadsAtOnce() = runTest {
        val s = setup()
        s.zap.play(10)
        runCurrent()
        s.zap.step(+1)
        s.zap.step(+1, repeat = true)
        runCurrent()
        assertEquals(listOf(10L, 20L), s.player.channelsAsked())
        // No release: the next KeyDown is a press of its own.
        s.zap.step(+1)
        runCurrent()
        assertEquals(listOf(10L, 20L, 120L), s.player.channelsAsked())
        assertEquals(120L, s.live.state.value.channelId)
    }

    @Test
    fun theRingWrapsAndNamesTheNeighboursInTheGroup() = runTest {
        val group = channels.filter { it.number in setOf(2, 12, 21) }
        val s = setup(ring = group)
        s.zap.play(210)
        runCurrent()
        assertEquals("$base/210/stream?prev=120&next=20", s.player.opens.last())
        s.zap.step(+1)
        runCurrent()
        assertEquals("$base/20/stream?prev=210&next=120", s.player.opens.last())
        s.zap.step(-1)
        runCurrent()
        assertEquals(210L, s.live.state.value.channelId)
        // From a channel outside the group up goes to the next one of the group by number.
        s.zap.play(30)
        runCurrent()
        assertEquals("$base/30/stream?prev=20&next=120", s.player.opens.last())
        s.zap.step(+1)
        runCurrent()
        assertEquals(120L, s.live.state.value.channelId)
    }

    @Test
    fun aHeldKeyShowsTheChannelsAndLoadsOnlyAtRelease() = runTest {
        val s = setup()
        s.zap.play(10)
        runCurrent()
        s.player.picture()
        runCurrent()
        // The first press loads at once; the repeats of the system only show.
        s.zap.step(+1)
        s.zap.step(+1, repeat = true)
        s.zap.step(+1, repeat = true)
        advanceTimeBy(5_000)
        runCurrent()
        assertEquals(listOf(10L, 20L), s.player.channelsAsked())
        assertEquals(120L, s.zap.state.value.channelId)
        assertEquals(LiveTvState(channelId = 120L), s.live.state.value)
        assertEquals(2, s.player.stops)
        s.zap.release()
        runCurrent()
        assertEquals(listOf(10L, 20L, 120L), s.player.channelsAsked())
        // A release without a held key changes nothing.
        s.zap.release()
        runCurrent()
        assertEquals(3, s.player.opens.size)
    }

    @Test
    fun aScarceSourceLoadsOnlyAfterQuietTime() = runTest {
        val scarce = channels.map { it.copy(scarce = it.number in setOf(2, 3)) }
        val s = setup(all = scarce)
        s.zap.play(10)
        runCurrent()
        s.zap.step(+1)
        runCurrent()
        // The picture before ends at once, the scarce channel waits.
        assertEquals(1, s.player.opens.size)
        assertEquals(1, s.player.stops)
        assertEquals(LiveTvState(channelId = 20L), s.live.state.value)
        advanceTimeBy(LiveTvZapping.SCARCE_QUIET_MS - 100)
        runCurrent()
        s.zap.step(+1)
        advanceTimeBy(LiveTvZapping.SCARCE_QUIET_MS - 1)
        runCurrent()
        assertEquals(1, s.player.opens.size)
        advanceTimeBy(1)
        runCurrent()
        // Only the channel the keys stopped at was asked for: one connection at the provider.
        assertEquals(listOf(10L, 30L), s.player.channelsAsked())
        // A channel with enough slots loads at once again.
        s.zap.step(+1)
        runCurrent()
        assertEquals(listOf(10L, 30L, 120L), s.player.channelsAsked())
    }

    @Test
    fun digitsLoadAtOkAtAUniqueNumberOrAfterTheWait() = runTest {
        val s = setup()
        s.zap.play(10)
        runCurrent()
        // «2» is not unique (2, 21): it waits for 1.5 s.
        s.zap.digit(2)
        runCurrent()
        assertEquals("2", s.zap.state.value.digits)
        advanceTimeBy(LiveTvZapping.DIGIT_WAIT_MS - 1)
        runCurrent()
        assertEquals(1, s.player.opens.size)
        advanceTimeBy(1)
        runCurrent()
        assertEquals(listOf(10L, 20L), s.player.channelsAsked())
        assertNull(s.zap.state.value.digits)
        // «1», «2»: 12 is unique once both are typed.
        s.zap.digit(1)
        runCurrent()
        assertEquals(2, s.player.opens.size)
        s.zap.digit(2)
        runCurrent()
        assertEquals(listOf(10L, 20L, 120L), s.player.channelsAsked())
        // «2» and OK: at once.
        s.zap.digit(2)
        assertTrue(s.zap.confirm())
        runCurrent()
        assertEquals(listOf(10L, 20L, 120L, 20L), s.player.channelsAsked())
        // OK without digits is not the entry's.
        assertFalse(s.zap.confirm())
        // «3» is unique at once; «9» matches nothing and is dropped after the wait.
        s.zap.digit(3)
        runCurrent()
        assertEquals(30L, s.live.state.value.channelId)
        s.zap.digit(9)
        advanceTimeBy(LiveTvZapping.DIGIT_WAIT_MS)
        runCurrent()
        assertEquals(30L, s.live.state.value.channelId)
        assertNull(s.zap.state.value.digits)
        assertEquals(5, s.player.opens.size)
    }

    @Test
    fun anUnplayableChannelShowsItsStateAndIsNotAskedFor() = runTest {
        val marked = channels.map { it.copy(unplayable = it.number == 2) }
        val s = setup(all = marked)
        s.zap.play(10)
        runCurrent()
        s.zap.step(+1)
        runCurrent()
        assertEquals(LiveTvState(channelId = 20L, error = LiveTvError.NotPlayable), s.live.state.value)
        assertEquals(1, s.player.opens.size)
        s.zap.step(+1)
        runCurrent()
        assertEquals(listOf(10L, 30L), s.player.channelsAsked())
    }

    @Test
    fun cancelLeavesNothingWaiting() = runTest {
        val scarce = channels.map { it.copy(scarce = true) }
        val s = setup(all = scarce)
        s.zap.play(10)
        runCurrent()
        s.zap.step(+1)
        s.zap.digit(2)
        s.zap.cancel()
        s.live.stop()
        advanceTimeBy(10_000)
        runCurrent()
        assertEquals(1, s.player.opens.size)
        assertNull(s.zap.state.value.digits)
    }

    @Test
    fun theCodecsNameWhatTheDeviceDecodesOrPassesOn() {
        val facts = DeviceFacts(
            decoders = listOf(DecoderInfo("video/avc"), DecoderInfo("video/mpeg2"), DecoderInfo("audio/mp4a-latm"), DecoderInfo("audio/mpeg-L2")),
            passthrough = setOf("ac3"),
            outputChannels = 2,
            display = DisplayInfo(1920, 1080),
            type = DeviceType.Tv,
            name = "TV",
        )
        assertEquals("h264,mpeg2,aac,ac3,mp2", LiveTvCodecs.of(facts))
        assertEquals("hevc,eac3", LiveTvCodecs.of(facts.copy(decoders = listOf(DecoderInfo("video/hevc"), DecoderInfo("audio/eac3")), passthrough = emptySet())))
        assertNull(LiveTvCodecs.of(facts.copy(decoders = emptyList(), passthrough = emptySet())))
    }
}
