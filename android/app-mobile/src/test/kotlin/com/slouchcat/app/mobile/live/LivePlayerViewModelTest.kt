package com.slouchcat.app.mobile.live

import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.HTTP_SERVER
import com.slouchcat.core.browse.testing.TestGroup
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveTuneRequest.Direction
import com.slouchcat.core.player.LiveMessage
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveController
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.MemoryLiveAskStore
import com.slouchcat.core.player.LiveShiftMessage
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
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
import com.slouchcat.core.api.generated.models.LiveZapList as ContractZapList

/**
 * The page model of LS-07 in the phone app (concept 28 `14` 4.5, 4.8): the zap list it came from,
 * «Liste wählen», a channel gone, the end of the session, and the background (AK-L-319): under 30 s
 * the session stays, after 30 s it ends, back in front the same channel is tuned again.
 */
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
    fun theZapListIsTheListItCameFromAndAnotherCanBeChosen() = runTest(dispatcher) {
        val vm = vm(LiveWatchRoute.of(2, LiveZapList.Favorites))
        runCurrent()
        assertEquals(listOf(5L, 2L), vm.ui.value.zap.map { it.id })
        assertEquals(listOf(LiveZapList.Favorites, LiveZapList.All), vm.ui.value.lists)
        assertEquals("create:2", server.calls.first())
        vm.zap(1)
        runCurrent()
        // Past the end of «Meine Sender»: its beginning.
        assertEquals(5L, vm.state.value.channel?.id)
        vm.chooseList(LiveZapList.All)
        runCurrent()
        assertEquals(LiveZapList.All, vm.ui.value.list)
        assertEquals(8, vm.state.value.list.size)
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
        live.channels = live.channels + testChannel(99)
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
        vm.chooseList(LiveZapList.Group(2, "Testgruppe Nord"))
        runCurrent()
        assertEquals(listOf(1L, 2L), vm.ui.value.zap.map { it.id })
        assertEquals(listOf(1L, 2L), vm.state.value.list.map { it.id })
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
        assertEquals(listOf<ContractZapList?>(ContractZapList(ContractZapList.Kind.GROUP, groupId = 1)), server.zapLists)
        vm.zap(-1)
        runCurrent()
        assertEquals(Direction.PREVIOUS, server.directions.last())
        // «Liste wählen»: all channels; the next tune names them.
        vm.chooseList(LiveZapList.All)
        runCurrent()
        vm.zap(1)
        runCurrent()
        assertEquals(Direction.NEXT, server.directions.last())
        assertEquals(ContractZapList(ContractZapList.Kind.ALL), server.zapLists.last())
        // A row of the list under the picture.
        vm.select(live.channels[6])
        runCurrent()
        assertEquals(Direction.DIRECT, server.directions.last())
        // The controls or the channel list open: one heartbeat says it at once.
        vm.setZapUiOpen(true)
        runCurrent()
        assertEquals(listOf(true), server.zapUiOpen)
        vm.end()
        runCurrent()
    }

    @Test
    fun anEmptyOriginNamesAllChannels() = runTest(dispatcher) {
        // «Meine Sender» emptied meanwhile: every channel stands in, and the server hears all channels.
        live.favoriteOrder = mutableListOf()
        val vm = vm(LiveWatchRoute.of(3, LiveZapList.Favorites))
        runCurrent()
        assertEquals(8, vm.state.value.list.size)
        assertEquals(listOf<ContractZapList?>(ContractZapList(ContractZapList.Kind.ALL)), server.zapLists)
        vm.end()
        runCurrent()
    }

    @Test
    fun aFallbackSourceIsToldOnceAndAnOlderServerTellsNothing() = runTest(dispatcher) {
        val vm = vm(LiveWatchRoute(3))
        val messages = mutableListOf<LiveMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        runCurrent()
        // A server before 1.50.0: heartbeats without notices, no sign, no message.
        advanceTimeBy(25_000)
        assertFalse(vm.state.value.fallback)
        assertTrue(messages.isEmpty())
        server.heartbeatAnswer = { ApiResult.Ok(LiveHeartbeat(state = LiveSessionState.LIVE, expiresInSeconds = 60, notices = listOf(LiveHeartbeat.Notices.SOURCE_SWITCHED))) }
        advanceTimeBy(25_000)
        assertTrue(vm.state.value.fallback)
        assertEquals(listOf<LiveMessage>(LiveMessage.SourceSwitched), messages)
        vm.end()
        runCurrent()
    }

    /** What is read after the session's answer is newer: «Jetzt und Danach» of the card and another list. */
    @Test
    fun anOutageReadAfterTheSessionsAnswerShows() = runTest(dispatcher) {
        val vm = LivePlayerViewModel(LiveWatchRoute(2), live, { HTTP_SERVER.address }, guide = { true }) { scope: CoroutineScope ->
            LiveController(scope, backgroundScope, server, engine, capabilities = { null }, clock = { testScheduler.currentTime })
        }
        runCurrent()
        val row = vm.ui.value.zap.first { it.id == 2L }
        assertEquals(LiveChannelState.OK, vm.state.value.shown(row).state)
        val calm = live.channels
        live.channels = calm.map { if (it.id == 2L) it.copy(state = LiveChannelState.DISTURBED) else it }
        vm.refreshNow()
        runCurrent()
        assertEquals(LiveChannelState.DISTURBED, vm.state.value.shown(row).state)
        live.channels = calm
        vm.chooseList(LiveZapList.Favorites)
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
        val vm = vm(LiveWatchRoute.of(4, LiveZapList.of(LiveQuery(country = "DE"))))
        runCurrent()
        assertEquals(listOf(2L, 4L, 6L, 8L), vm.state.value.list.map { it.id })
        vm.end()
        runCurrent()
    }

    @Test
    fun theBackgroundEndsTheSessionAfterThirtySecondsAndTheForegroundTunesAgain() = runTest(dispatcher) {
        val vm = vm(LiveWatchRoute(3))
        runCurrent()
        vm.onBackground()
        advanceTimeBy(LiveRules.BACKGROUND_END_MS - 1_000)
        assertFalse(server.calls.any { it.startsWith("end:") })
        assertFalse(engine.wantsPlay)
        advanceTimeBy(2_000)
        assertTrue("end:s-1" in server.calls)
        vm.onForeground()
        runCurrent()
        assertEquals(listOf("create:3", "create:3"), server.calls.filter { it.startsWith("create:") })
        vm.end()
        runCurrent()
    }

    /**
     * Stage 4, LD-10 on the phone: from a paused position ◂ ▸ and a channel of a list ask with the
     * sheet (a phone has no second press); «Bleiben» keeps the channel and the position, «Wechseln»
     * switches the way it was asked (▸ as «next»), «Nicht mehr fragen» stays on the device. At live
     * nothing asks.
     */
    @Test
    fun aSwitchFromAShiftedPositionAsksAndNotAskingAgainIsKept() = runTest(dispatcher) {
        val store = MemoryLiveAskStore()
        val engine = FakeLiveEngine { testScheduler.currentTime }
        server.timeshift = FakeLiveServer.buffer(0)
        val vm = LivePlayerViewModel(LiveWatchRoute(2), live, { HTTP_SERVER.address }, askStore = store) { scope: CoroutineScope ->
            LiveController(scope, backgroundScope, server, engine, capabilities = { null }, clock = { testScheduler.currentTime })
        }
        runCurrent()
        engine.ready()
        runCurrent()
        // At live ▸ switches at once.
        vm.zap(1)
        runCurrent()
        assertEquals(3L, vm.state.value.channel?.id)
        assertEquals(null, vm.ui.value.question)
        engine.ready()
        runCurrent()
        // Paused: ▸ asks for the next channel; «Bleiben» keeps the channel and the pause.
        vm.togglePause()
        runCurrent()
        assertTrue(vm.shifted())
        vm.zap(1)
        runCurrent()
        assertEquals(4L, vm.ui.value.question?.id)
        assertEquals(3L, vm.state.value.channel?.id)
        vm.answer(switch = false)
        runCurrent()
        assertEquals(null, vm.ui.value.question)
        assertEquals(3L, vm.state.value.channel?.id)
        assertTrue(vm.state.value.shift.paused)
        // ◂ asks for the channel before; «Wechseln» goes there as «previous».
        vm.zap(-1)
        assertEquals(2L, vm.ui.value.question?.id)
        vm.answer(switch = true)
        runCurrent()
        assertEquals(2L, vm.state.value.channel?.id)
        assertEquals(Direction.PREVIOUS, server.directions.last())
        assertTrue(store.ask.first())
        engine.ready()
        runCurrent()
        // A channel of the list asks too; «Wechseln» with «Nicht mehr fragen» never asks again here.
        vm.togglePause()
        runCurrent()
        vm.pick(testChannel(5))
        assertEquals(5L, vm.ui.value.question?.id)
        vm.answer(switch = true, askAgain = false)
        runCurrent()
        assertEquals(5L, vm.state.value.channel?.id)
        assertFalse(store.ask.first())
        assertFalse(vm.ui.value.ask)
        engine.ready()
        runCurrent()
        vm.togglePause()
        runCurrent()
        vm.zap(1)
        runCurrent()
        assertEquals(null, vm.ui.value.question)
        assertEquals(6L, vm.state.value.channel?.id)
        vm.end()
        runCurrent()
    }

    /** Stage 4: the hints of the time shift come through the page (the toasts). */
    @Test
    fun thePauseWithoutABufferSaysWhy() = runTest(dispatcher) {
        val engine = FakeLiveEngine { testScheduler.currentTime }
        server.timeshift = com.slouchcat.core.api.generated.models.LiveTimeshift(enabled = false, reason = com.slouchcat.core.api.generated.models.LiveTimeshift.Reason.NO_RIGHT)
        val vm = LivePlayerViewModel(LiveWatchRoute(2), live, { HTTP_SERVER.address }) { scope: CoroutineScope ->
            LiveController(scope, backgroundScope, server, engine, capabilities = { null }, clock = { testScheduler.currentTime })
        }
        val heard = mutableListOf<LiveShiftMessage>()
        backgroundScope.launch { vm.shiftMessages.collect { heard += it } }
        runCurrent()
        engine.ready()
        runCurrent()
        vm.togglePause()
        runCurrent()
        assertEquals(listOf<LiveShiftMessage>(LiveShiftMessage.Refused(com.slouchcat.core.player.LiveShiftRefusal.NoRight)), heard)
        // Nothing asks without a buffer.
        assertFalse(vm.shifted())
        vm.zap(1)
        runCurrent()
        assertEquals(3L, vm.state.value.channel?.id)
        vm.end()
        runCurrent()
    }
}
