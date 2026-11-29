package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.Account
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.api.generated.models.SessionInfo
import com.slouchcat.core.browse.testing.CHILD
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.media.LiveAccess
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.all
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** The live TV pages of stage 1a (concept 28 `14` 3.1 to 3.3) and the right «Live-TV» (`14` 0). */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveViewModelsTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private fun TestScope.ready() = session(backgroundScope).also { settle() }

    private fun <T> TestScope.collect(flow: kotlinx.coroutines.flow.Flow<T>): MutableList<T> = mutableListOf<T>().also { out -> backgroundScope.launch { flow.toList(out) } }

    @Test
    fun theStartShowsRecentAndFavouritesAndClearsRecent() = runTest(dispatcher) {
        val live = FakeLive().apply {
            recent = mutableListOf(3, 1)
            favoriteOrder = mutableListOf(2)
        }
        val vm = LiveStartViewModel(ready(), live)
        val messages = collect(vm.messages)
        settle()
        val start = (vm.state.value as Loadable.Ready).value
        assertEquals(listOf(3L, 1L), start.home.recent.map { it.id })
        assertEquals(listOf(2L), start.home.favorites.map { it.id })
        assertEquals(8, start.total)
        vm.onClearRecent()
        settle()
        assertTrue((vm.state.value as Loadable.Ready).value.home.recent.isEmpty())
        assertEquals(LiveListMessage.RecentCleared, messages.single())
        assertTrue("recent-clear" in live.calls)
    }

    @Test
    fun withoutChannelsTheStartIsEmptyAndWithoutTheRightNotFound() = runTest(dispatcher) {
        val empty = LiveStartViewModel(ready(), FakeLive(channels = emptyList()))
        settle()
        assertEquals(Loadable.Empty, empty.state.value)
        val refused = LiveStartViewModel(ready(), FakeLive().apply { refuse = ApiResult.NotFound })
        settle()
        assertEquals(Loadable.Failed(LoadError.NotFound), refused.state.value)
    }

    @Test
    fun aRefusedClearPutsTheListBack() = runTest(dispatcher) {
        val live = FakeLive().apply {
            recent = mutableListOf(4)
            refuseWrites = ApiResult.Offline
        }
        val vm = LiveStartViewModel(ready(), live)
        val messages = collect(vm.messages)
        settle()
        vm.onClearRecent()
        settle()
        assertEquals(listOf(4L), (vm.state.value as Loadable.Ready).value.home.recent.map { it.id })
        assertEquals(LiveListMessage.Failed, messages.single())
    }

    @Test
    fun theChannelsFilterBySearchCountryAndFavourites() = runTest(dispatcher) {
        val live = FakeLive().apply { favoriteOrder = mutableListOf(1, 4) }
        val vm = LiveChannelsViewModel(ready(), live)
        settle()
        assertEquals(8, vm.channels.value.loaded.size)
        assertEquals(8, vm.ui.value.all)
        assertEquals(setOf("CH", "DE"), vm.ui.value.countries.map { it.`value` }.toSet())
        vm.onCountry("DE")
        settle()
        assertEquals(listOf(2L, 4L, 6L, 8L), vm.channels.value.loaded.map { it.id })
        vm.onFavoritesOnly(true)
        settle()
        assertEquals(listOf(4L), vm.channels.value.loaded.map { it.id })
        assertEquals(2, vm.ui.value.query.filters)
        vm.onClear()
        vm.onSearch("Testsender 7")
        settle()
        assertEquals(listOf(7L), vm.channels.value.loaded.map { it.id })
        // The number counts as well.
        vm.onSearch("3")
        settle()
        assertEquals(listOf(3L), vm.channels.value.loaded.map { it.id })
    }

    @Test
    fun theHeartChangesAtOnceAndGoesBackWhenRefused() = runTest(dispatcher) {
        val live = FakeLive()
        val vm = LiveChannelsViewModel(ready(), live)
        val messages = collect(vm.messages)
        settle()
        val five = vm.channels.value.loaded.first { it.id == 5L }
        vm.onFavorite(five)
        settle()
        assertTrue(vm.channels.value.loaded.first { it.id == 5L }.favorite)
        assertEquals(LiveListMessage.Added("Testsender 5"), messages.last())
        assertEquals(listOf(5L), live.favoriteOrder)
        live.refuseWrites = ApiResult.Failed(500, null)
        vm.onFavorite(vm.channels.value.loaded.first { it.id == 5L })
        settle()
        assertTrue(vm.channels.value.loaded.first { it.id == 5L }.favorite)
        assertEquals(LiveListMessage.Failed, messages.last())
    }

    @Test
    fun allPagesMakeTheZapList() = runTest(dispatcher) {
        val live = FakeLive(channels = (1L..450L).map { testChannel(it) })
        val all = live.all("http://192.0.2.10:8096/".toHttpUrl(), LiveQuery())
        assertEquals(450, (all as ApiResult.Ok).value.size)
        assertEquals(3, live.calls.count { it.startsWith("channels:") })
    }

    @Test
    fun arrangingMovesAndSavesEachStepAndBackKeepsTheOrderBefore() = runTest(dispatcher) {
        val live = FakeLive().apply { favoriteOrder = mutableListOf(1, 2, 3) }
        val vm = LiveFavoritesViewModel(ready(), live)
        val messages = collect(vm.messages)
        settle()
        assertNull(vm.arrange.value)
        vm.onArrange()
        vm.onPick(3)
        assertEquals(3L, vm.arrange.value?.held)
        assertTrue(vm.onMove(-1))
        settle()
        assertEquals(listOf(1L, 3L, 2L), live.favoriteOrder)
        assertEquals(LiveListMessage.Moved("Testsender 3", 2, 3), messages.last())
        assertTrue(vm.onMove(-1))
        // At the top: no further step.
        assertFalse(vm.onMove(-1))
        settle()
        assertEquals(listOf(3L, 1L, 2L), live.favoriteOrder)
        vm.onCancelMove()
        settle()
        assertEquals(listOf(1L, 2L, 3L), live.favoriteOrder)
        assertEquals(listOf(1L, 2L, 3L), (vm.state.value as Loadable.Ready).value.map { it.id })
        assertEquals(LiveListMessage.OrderKept, messages.last())
        // OK again puts a row down; the order stays.
        vm.onPick(2)
        vm.onMove(1)
        vm.onPick(2)
        settle()
        assertNull(vm.arrange.value?.held)
        assertEquals(listOf(1L, 3L, 2L), live.favoriteOrder)
        vm.onArrange()
        assertNull(vm.arrange.value)
    }

    @Test
    fun theHeartRemovesAFavouriteAndTheLastLeavesItEmpty() = runTest(dispatcher) {
        val live = FakeLive().apply { favoriteOrder = mutableListOf(6) }
        val vm = LiveFavoritesViewModel(ready(), live)
        settle()
        vm.onRemove((vm.state.value as Loadable.Ready).value.single())
        settle()
        assertEquals(Loadable.Empty, vm.state.value)
        assertTrue(live.favoriteOrder.isEmpty())
    }

    private fun info(tv: Boolean?) = SessionInfo(
        account = Account(id = 1, email = "viewer@example.test", role = Account.Role.USER, isOwner = false, maxRating = 18, allLibraries = true, libraryIds = emptyList()),
        live = tv?.let { LiveRights(tv = it) },
    )

    @Test
    fun theRightComesFromTheServerAndAProfileChangeHidesItFirst() = runTest(dispatcher) {
        val session = ready()
        var answer: ApiResult<SessionInfo> = ApiResult.Ok(info(true))
        var gate: CompletableDeferred<Unit>? = null
        val access = LiveAccess(session, backgroundScope) {
            gate?.await()
            answer
        }
        settle()
        assertTrue(access.tv.value)
        gate = CompletableDeferred()
        session.profileChosen(CHILD)
        settle()
        // At once false for the new profile, while the server has not answered.
        assertFalse(access.tv.value)
        gate?.complete(Unit)
        gate = null
        settle()
        assertTrue(access.tv.value)
        answer = ApiResult.Ok(info(false))
        access.refresh()
        settle()
        assertFalse(access.tv.value)
        // A failed read changes nothing; an absent `live` is no right.
        answer = ApiResult.Offline
        assertNull(access.check())
        answer = ApiResult.Ok(info(null))
        assertEquals(false, access.check())
    }
}
