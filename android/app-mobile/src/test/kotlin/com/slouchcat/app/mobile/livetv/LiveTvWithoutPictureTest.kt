package com.slouchcat.app.mobile.livetv

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.player.LiveFavorites
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/**
 * «Fernsehen» without a picture (concept 32, E-M2 and 14.8): opening takes no reception and keeps
 * the sound of the app; the first tapped channel ends the sound; Back from the picture ends the
 * request and the return to the list alone opens none.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTvWithoutPictureTest {
    private val dispatcher = StandardTestDispatcher()
    private val player = FakeLiveTvPlayer()
    private var silenced = 0

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private fun TestScope.vm() = LiveTvViewModel(
        channels = { ApiResult.Ok(LiveChannelList(channels = CHANNELS, groups = groupsOf(CHANNELS))) },
        player = player,
        streamUrl = { id -> "https://server.test/api/v1/live/channels/$id/stream" },
        sessionEvents = SessionEvents(),
        epoch = { 0L },
        clock = { testScheduler.currentTime },
        favorites = LiveFavorites { _, _ -> ApiResult.Ok(Unit) },
        stopSound = { silenced++ },
    ).also { runCurrent() }

    @Test
    fun openingTakesNoReceptionAndKeepsTheSound() = runTest(dispatcher) {
        val vm = vm()
        assertTrue(vm.ui.value.list is ChannelList.Ready)
        assertTrue(player.opens.isEmpty())
        assertEquals(0, silenced)
        assertTrue(vm.ui.value.listOnly)
        assertFalse(vm.ui.value.watching)
    }

    @Test
    fun theFirstTappedChannelEndsTheSoundOnce() = runTest(dispatcher) {
        val vm = vm()
        vm.play(3)
        runCurrent()
        vm.play(5)
        runCurrent()
        assertEquals(1, silenced)
        assertTrue(vm.ui.value.watching)
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun backFromThePictureEndsTheRequestAndTheReturnOpensNone() = runTest(dispatcher) {
        val vm = vm()
        vm.play(3)
        runCurrent()
        player.picture()
        runCurrent()
        vm.closePicture()
        runCurrent()
        assertTrue(vm.ui.value.listOnly)
        assertTrue(player.calls.contains("stop"))
        val opens = player.opens.size
        vm.onBackground()
        vm.onForeground()
        runCurrent()
        assertEquals(opens, player.opens.size)
    }
}
