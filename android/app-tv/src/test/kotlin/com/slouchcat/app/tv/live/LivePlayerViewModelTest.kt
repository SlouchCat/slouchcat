package com.slouchcat.app.tv.live

import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.HTTP_SERVER
import com.slouchcat.core.browse.testing.TestGroup
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveTuneRequest.Direction
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveController
import com.slouchcat.core.player.MemoryLiveAskStore
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.first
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
import com.slouchcat.core.api.generated.models.LiveZapList as ContractZapList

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
    fun fromAGroupThroughTheGroupAndTheGroupsInTheChoice() = runTest(dispatcher) {
        // Stage 1b (`14` 4.8 «aus einer Gruppe durch die Gruppe»): the even channels in group 1, 1 and 2 in group 2.
        live.channels = (1L..8L).map { id -> testChannel(id, groupIds = listOfNotNull(1L.takeIf { id % 2 == 0L }, 2L.takeIf { id <= 2 })) }
        live.groups = listOf(TestGroup(1, "Testgruppe Süd"), TestGroup(2, "Testgruppe Nord"))
        val route = LiveWatchRoute.of(4, LiveZapList.Group(1, "Testgruppe Süd"))
        assertEquals(LiveWatchRoute.GROUP, route.list)
        assertEquals(LiveZapList.Group(1, "Testgruppe Süd"), route.zapList)
        val vm = vm(route)
        runCurrent()
        assertEquals(listOf(2L, 4L, 6L, 8L), vm.state.value.list.map { it.id })
        assertEquals(
            listOf(LiveZapList.Group(1, "Testgruppe Süd"), LiveZapList.All, LiveZapList.Favorites, LiveZapList.Group(2, "Testgruppe Nord")),
            vm.ui.value.lists,
        )
        vm.zap(1)
        runCurrent()
        assertEquals(6L, vm.state.value.channel?.id)
        // The choice cycles: all, «Meine Sender», the other group, back to the first.
        repeat(3) { vm.cycleList() }
        runCurrent()
        assertEquals(LiveZapList.Group(2, "Testgruppe Nord"), vm.ui.value.list)
        assertEquals(listOf(1L, 2L), vm.state.value.list.map { it.id })
        vm.cycleList()
        runCurrent()
        assertEquals(LiveZapList.Group(1, "Testgruppe Süd"), vm.ui.value.list)
        vm.end()
        runCurrent()
    }

    @Test
    fun theServerHearsTheListTheDirectionAndAnOpenChannelList() = runTest(dispatcher) {
        // Stage 3 (`05` 6, contract 1.50.0): the list as the server names it, for its preload.
        live.channels = (1L..8L).map { id -> testChannel(id, groupIds = listOfNotNull(1L.takeIf { id % 2 == 0L })) }
        live.groups = listOf(TestGroup(1, "Testgruppe Süd"))
        val vm = vm(LiveWatchRoute.of(4, LiveZapList.Group(1, "Testgruppe Süd")))
        runCurrent()
        val group = ContractZapList(ContractZapList.Kind.GROUP, groupId = 1)
        assertEquals(listOf<ContractZapList?>(group), server.zapLists)
        vm.zap(-1)
        runCurrent()
        assertEquals(Direction.PREVIOUS, server.directions.last())
        // «Liste: Alle Sender»: the next tune names all channels.
        vm.cycleList()
        runCurrent()
        vm.zap(1)
        runCurrent()
        assertEquals(Direction.NEXT, server.directions.last())
        assertEquals(ContractZapList(ContractZapList.Kind.ALL), server.zapLists.last())
        vm.last()
        runCurrent()
        assertEquals(Direction.DIRECT, server.directions.last())
        // The channel list opens: one heartbeat says it at once.
        vm.setZapUiOpen(true)
        runCurrent()
        assertEquals(listOf(true), server.zapUiOpen)
        vm.end()
        runCurrent()
    }

    /** What is read after the session's answer is newer: «Jetzt und Danach» of the banner and another list. */
    @Test
    fun anOutageReadAfterTheSessionsAnswerShows() = runTest(dispatcher) {
        val vm = vm(LiveWatchRoute(2))
        runCurrent()
        val row = vm.ui.value.zap.first { it.id == 2L }
        assertEquals(LiveChannelState.OK, vm.state.value.shown(row).state)
        val calm = live.channels
        live.channels = calm.map { if (it.id == 2L) it.copy(state = LiveChannelState.DISTURBED) else it }
        vm.refreshNow()
        runCurrent()
        assertEquals(LiveChannelState.DISTURBED, vm.state.value.shown(row).state)
        live.channels = calm
        vm.cycleList()
        vm.cycleList()
        runCurrent()
        assertEquals(LiveChannelState.OK, vm.state.value.shown(row).state)
        vm.end()
        runCurrent()
    }

    @Test
    fun aServerWithoutGroupsOffersTheListsOfStage1a() = runTest(dispatcher) {
        val vm = vm(LiveWatchRoute.of(3, LiveZapList.All))
        runCurrent()
        assertEquals(listOf(LiveZapList.All, LiveZapList.Favorites), vm.ui.value.lists)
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

    /** Stage 4, LD-10: a channel from a list asks from a paused position; «Nicht mehr fragen» stays on the device. */
    @Test
    fun aPickFromAShiftedPositionAsksAndNotAskingAgainIsKept() = runTest(dispatcher) {
        val store = MemoryLiveAskStore()
        val engine = FakeLiveEngine { testScheduler.currentTime }
        server.timeshift = FakeLiveServer.buffer(0)
        val vm = LivePlayerViewModel(LiveWatchRoute(2), live, { HTTP_SERVER.address }, store) { scope: CoroutineScope ->
            LiveController(scope, backgroundScope, server, engine, capabilities = { null }, clock = { testScheduler.currentTime })
        }
        runCurrent()
        engine.ready()
        runCurrent()
        // At live a pick switches at once.
        vm.pick(testChannel(3))
        runCurrent()
        assertEquals(3L, vm.state.value.channel?.id)
        engine.ready()
        runCurrent()
        // Paused: it asks; «Bleiben» keeps the channel.
        vm.togglePause()
        runCurrent()
        assertTrue(vm.shifted())
        vm.pick(testChannel(5))
        assertEquals(5L, vm.ui.value.question?.id)
        assertEquals(3L, vm.state.value.channel?.id)
        vm.answer(switch = false)
        assertEquals(null, vm.ui.value.question)
        assertEquals(3L, vm.state.value.channel?.id)
        // «Wechseln» with «Nicht mehr fragen»: it switches and never asks again on this device.
        vm.pick(testChannel(5))
        vm.answer(switch = true, askAgain = false)
        runCurrent()
        assertEquals(5L, vm.state.value.channel?.id)
        assertFalse(store.ask.first())
        assertFalse(vm.ui.value.ask)
        engine.ready()
        runCurrent()
        vm.togglePause()
        runCurrent()
        vm.pick(testChannel(4))
        runCurrent()
        assertEquals(null, vm.ui.value.question)
        assertEquals(4L, vm.state.value.channel?.id)
        vm.end()
        runCurrent()
    }
}
