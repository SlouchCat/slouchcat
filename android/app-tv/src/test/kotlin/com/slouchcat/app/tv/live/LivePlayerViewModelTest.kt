package com.slouchcat.app.tv.live

import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.HTTP_SERVER
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveController
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** The page model of LS-07 (concept 28 `14` 4.8): the zap list it came from, the other lists, LAST_CHANNEL, a channel gone. */
@OptIn(ExperimentalCoroutinesApi::class)
class LivePlayerViewModelTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private val live = FakeLive().apply { favoriteOrder = mutableListOf(5, 2) }
    private val server = FakeLiveServer()
    private val engine = FakeEngine { 0 }

    private fun TestScope.vm(route: LiveWatchRoute) = LivePlayerViewModel(route, live, { HTTP_SERVER.address }) { scope: CoroutineScope ->
        LiveController(scope, backgroundScope, server, engine, capabilities = { null }, clock = { testScheduler.currentTime })
    }

    @Test
    fun theZapListIsTheListItCameFromAndTheChoiceCyclesTheOthers() = runTest(dispatcher) {
        val vm = vm(LiveWatchRoute.of(2, LiveZapList.Favorites))
        runCurrent()
        assertEquals(listOf(5L, 2L), vm.state.value.list.map { it.id })
        assertEquals(listOf(LiveZapList.Favorites, LiveZapList.All), vm.ui.value.lists)
        // Every channel for the numbers.
        assertEquals(8, vm.ui.value.all.size)
        vm.zap(1)
        runCurrent()
        // Past the end of «Meine Sender»: its beginning.
        assertEquals(5L, vm.state.value.channel?.id)
        vm.cycleList()
        runCurrent()
        assertEquals(LiveZapList.All, vm.ui.value.list)
        assertEquals(8, vm.state.value.list.size)
        vm.last()
        runCurrent()
        assertEquals(2L, vm.state.value.channel?.id)
        vm.end()
        runCurrent()
        assertTrue(engine.released)
        assertEquals("end:s-1", server.calls.last())
    }

    @Test
    fun aChannelNoLongerOfferedSaysSoAndRetryReadsAgain() = runTest(dispatcher) {
        val vm = vm(LiveWatchRoute(99))
        runCurrent()
        assertTrue(vm.ui.value.missing)
        assertTrue(server.calls.isEmpty())
        live.channels = live.channels + com.slouchcat.core.browse.testing.testChannel(99)
        vm.retry()
        runCurrent()
        assertFalse(vm.ui.value.missing)
        assertEquals("create:99", server.calls.single())
        vm.end()
        runCurrent()
    }

    @Test
    fun aFilteredListKeepsItsFilter() = runTest(dispatcher) {
        val route = LiveWatchRoute.of(4, LiveZapList.of(com.slouchcat.core.media.data.LiveQuery(country = "DE")))
        assertEquals(LiveWatchRoute.FILTER, route.list)
        val vm = vm(route)
        runCurrent()
        assertEquals(listOf(2L, 4L, 6L, 8L), vm.state.value.list.map { it.id })
        vm.end()
        runCurrent()
    }
}
