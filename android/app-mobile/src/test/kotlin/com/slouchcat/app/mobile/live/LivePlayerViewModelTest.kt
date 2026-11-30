package com.slouchcat.app.mobile.live

import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.HTTP_SERVER
import com.slouchcat.core.browse.testing.TestGroup
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveController
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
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
}
