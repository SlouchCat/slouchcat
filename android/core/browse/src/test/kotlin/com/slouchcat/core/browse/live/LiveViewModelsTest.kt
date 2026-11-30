package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.Account
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.api.generated.models.SessionInfo
import com.slouchcat.core.browse.testing.CHILD
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.TestGroup
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.media.LiveAccess
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.media.data.all
import com.slouchcat.core.media.data.zapList
import com.slouchcat.core.media.data.zapLists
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

    /** Eight channels: the odd ones in group 1, 1 to 3 in group 2 as well; group 3 has none. */
    private fun grouped() = FakeLive(
        channels = (1L..8L).map { id -> testChannel(id, groupIds = listOfNotNull(1L.takeIf { id % 2 == 1L }, 2L.takeIf { id <= 3 })) },
        groups = listOf(TestGroup(2, "Testgruppe Nord"), TestGroup(1, "Testgruppe Süd"), TestGroup(3)),
    )

    @Test
    fun theChannelsFilterByAGroupOfTheFacetAndZapThroughIt() = runTest(dispatcher) {
        val live = grouped()
        val vm = LiveChannelsViewModel(ready(), live)
        settle()
        // One facet «Gruppe»: all, «Meine Sender», then the groups in the order of the administration,
        // each with its count; one without a channel left out.
        live.favoriteOrder = mutableListOf(1, 2)
        vm.onSearch("Testsender")
        settle()
        assertEquals(
            listOf(LiveZapList.All to 8, LiveZapList.Favorites to 2, LiveZapList.Group(2, "Testgruppe Nord") to 3, LiveZapList.Group(1, "Testgruppe Süd") to 4),
            vm.ui.value.lists.map { it.list to it.count },
        )
        assertEquals(LiveZapList.All, vm.ui.value.list)
        // «Meine Sender» is an entry of the facet: a group replaces it, and the other way round.
        vm.onList(LiveZapList.Favorites)
        settle()
        assertEquals(LiveZapList.Favorites, vm.ui.value.list)
        assertEquals(listOf(1L, 2L), vm.channels.value.loaded.map { it.id })
        // With the search the player gets the filtered list named by its entry («Liste: Meine Sender»).
        assertEquals(LiveZapList.Filtered(LiveQuery(text = "Testsender", favorites = true)), vm.zapList())
        vm.onList(LiveZapList.Group(1, "Testgruppe Süd"))
        settle()
        assertFalse(vm.ui.value.query.favorites)
        assertEquals(listOf(1L, 3L, 5L, 7L), vm.channels.value.loaded.map { it.id })
        assertEquals("Testgruppe Süd", vm.ui.value.groupName)
        assertEquals(LiveZapList.Group(1, "Testgruppe Süd"), vm.ui.value.list)
        assertEquals(1, vm.ui.value.query.filters)
        assertTrue("channels:Testsender:null:null:false:0:group=1" in live.calls)
        vm.onSearch("")
        settle()
        // A group alone: the player zaps through the group (`14` 4.8).
        assertEquals(LiveZapList.Group(1, "Testgruppe Süd"), vm.zapList())
        // With a search the list is the filtered one.
        vm.onSearch("Testsender 7")
        settle()
        assertEquals(listOf(7L), vm.channels.value.loaded.map { it.id })
        assertEquals(LiveZapList.Filtered(LiveQuery(text = "Testsender 7", group = 1), "Testgruppe Süd"), vm.zapList())
        // A search that hides the group from the facet keeps its name.
        vm.onSearch("Testsender 2")
        settle()
        assertEquals(Loadable.Empty, vm.channels.value.items)
        assertEquals(listOf(2L), vm.ui.value.groups?.map { it.id })
        assertEquals("Testgruppe Süd", vm.ui.value.groupName)
        vm.onList(LiveZapList.All)
        settle()
        assertNull(vm.ui.value.groupName)
        assertEquals(listOf(2L), vm.channels.value.loaded.map { it.id })
        vm.onClear()
        settle()
        assertEquals(8, vm.channels.value.loaded.size)
    }

    @Test
    fun aGroupFromTheRouteGetsItsNameFromTheFacet() = runTest(dispatcher) {
        val vm = LiveChannelsViewModel(ready(), grouped(), LiveQuery(group = 2))
        settle()
        assertEquals(listOf(1L, 2L, 3L), vm.channels.value.loaded.map { it.id })
        assertEquals("Testgruppe Nord", vm.ui.value.groupName)
    }

    @Test
    fun anUnknownOrHiddenGroupIsAnEmptyList() = runTest(dispatcher) {
        val vm = LiveChannelsViewModel(ready(), grouped(), LiveQuery(group = 99))
        settle()
        assertEquals(Loadable.Empty, vm.channels.value.items)
        assertNull(vm.ui.value.groupName)
    }

    @Test
    fun aServerWithoutGroupsHasNoGroupFilter() = runTest(dispatcher) {
        // Before contract 1.48.0: no facet `group` (`docs/dev/VERTRAEGLICHKEIT.md`); «Gruppe» offers all and «Meine Sender».
        val vm = LiveChannelsViewModel(ready(), FakeLive())
        settle()
        assertNull(vm.ui.value.groups)
        assertEquals(listOf(LiveZapList.All, LiveZapList.Favorites), vm.ui.value.lists.map { it.list })
        assertEquals(8, vm.channels.value.loaded.size)
        // A server with groups but none with a channel: an empty facet, still a server with groups.
        val none = LiveChannelsViewModel(ready(), FakeLive(groups = listOf(TestGroup(3))))
        settle()
        assertEquals(emptyList<Any>(), none.ui.value.groups)
    }

    @Test
    fun theZapListOfAGroupAndTheListsOfThePlayer() = runTest(dispatcher) {
        val live = grouped()
        val server = "http://192.0.2.10:8096/".toHttpUrl()
        assertEquals(listOf(1L, 2L, 3L), (live.zapList(server, LiveZapList.Group(2, "Testgruppe Nord")) as ApiResult.Ok).value.map { it.id })
        assertEquals(
            listOf(LiveZapList.All, LiveZapList.Favorites, LiveZapList.Group(2, "Testgruppe Nord"), LiveZapList.Group(1, "Testgruppe Süd")),
            live.zapLists(server, LiveZapList.All),
        )
        // Without groups on the server: the lists of stage 1a.
        assertEquals(listOf(LiveZapList.All, LiveZapList.Favorites), FakeLive().zapLists(server, LiveZapList.All))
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
