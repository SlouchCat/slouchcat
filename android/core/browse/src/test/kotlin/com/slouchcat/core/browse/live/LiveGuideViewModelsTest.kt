package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.SessionInfo
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.TestGroup
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testDay
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.media.LiveAccess
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveProgrammeQuery
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZonedDateTime

/** The programme guide of live TV for both apps (concept 28 stage 2, `14` LS-01, LS-04 to LS-06, LS-13, LS-15). */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveGuideViewModelsTest {
    private val dispatcher = StandardTestDispatcher()
    private val zone = ZoneId.of("Europe/Zurich")

    /** 30 November 2026, 20:41 in Zurich. */
    private val now = ZonedDateTime.of(LocalDate.of(2026, 11, 30), LocalTime.of(20, 41), zone).toInstant().toEpochMilli()
    private val midnight = LocalDate.of(2026, 11, 30).atStartOfDay(zone).toInstant().toEpochMilli()
    private val clock = LiveClock(now = { now }, zone = { zone })

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private fun TestScope.ready() = session(backgroundScope).also { settle() }

    private fun <T> TestScope.collect(flow: Flow<T>): MutableList<T> = mutableListOf<T>().also { out -> backgroundScope.launch { flow.toList(out) } }

    /** Eight channels; the first three with a day of half-hour programmes, the others without programme data. */
    private fun guide() = FakeLive().apply {
        guideKnown = true
        this.now = this@LiveGuideViewModelsTest.now
        programmes = (1L..3L).associateWith { testDay(it, midnight) }.toMutableMap()
    }

    /** The preview of the TV: `null` while the description is read, empty when there is none, so the page can tell them apart. */
    @Test
    fun thePreviewIsNullWhileItIsReadAndEmptyWithoutADescription() = runTest(dispatcher) {
        val vm = LiveGuideViewModel(ready(), guide(), clock)
        settle()
        val programme = vm.ui.value.loaded.first().programmes.first()
        vm.onPreview(programme.ref)
        assertNull(vm.ui.value.previewText)
        settle()
        assertEquals("Beschreibung von ${programme.title}", vm.ui.value.previewText)
        vm.onPreview("gone")
        assertNull(vm.ui.value.previewText)
        settle()
        assertEquals("", vm.ui.value.previewText)
    }

    /** Over the picture the player hears the channels of every page as it arrives, and nothing from a refused one. */
    @Test
    fun theChannelsOfEachPageAreToldAsTheyArrive() = runTest(dispatcher) {
        val live = guide().apply { channels = (1L..60L).map { testChannel(it) } }
        val heard = mutableListOf<List<Long>>()
        val vm = LiveGuideViewModel(ready(), live, clock, onRead = { page -> heard += page.map { it.id } })
        settle()
        assertEquals(listOf((1L..50L).toList()), heard)
        vm.onNearEnd()
        settle()
        assertEquals((51L..60L).toList(), heard.last())
        live.refuseGuide = ApiResult.Failed(422, "validation_failed")
        vm.onShift(-120)
        settle()
        assertEquals(2, heard.size)
    }

    /** The rows with another channel, everything else as it was; without rows nothing changes. */
    @Test
    fun theRowsTakeTheChannelsTheyAreGiven() {
        val rows = listOf(LiveGuideRow(testChannel(1), testDay(1, midnight)), LiveGuideRow(testChannel(2), emptyList()))
        val ui = LiveGuideUi(from = midnight, to = midnight + HOUR, rows = Loadable.Ready(rows), total = 2)
        val shown = ui.withChannels { if (it.id == 1L) it.copy(state = LiveChannelState.NOT_PERMITTED) else it }
        assertEquals(ui.copy(rows = Loadable.Ready(listOf(rows[0].copy(channel = testChannel(1, state = LiveChannelState.NOT_PERMITTED)), rows[1]))), shown)
        val loading = ui.copy(rows = Loadable.Loading)
        assertEquals(loading, loading.withChannels { error("no channel to show") })
    }

    @Test
    fun theGuideOpensAroundNowAndMovesByTheHalfHour() = runTest(dispatcher) {
        val live = guide()
        val vm = LiveGuideViewModel(ready(), live, clock)
        settle()
        val ui = vm.ui.value
        // 20:41 opens at 20:00 (the half hour at least seven minutes before), 2½ hours wide.
        assertEquals(midnight + 20 * HOUR, ui.from)
        assertEquals(ui.from + 150 * MIN, ui.to)
        assertEquals(8, ui.total)
        assertEquals((1L..8L).toList(), ui.loaded.map { it.channel.id })
        assertEquals(5, ui.loaded.first().programmes.size)
        // A channel without programme data has an empty row (it stays watchable).
        assertTrue(ui.loaded.last().programmes.isEmpty())
        vm.onShift(120)
        settle()
        assertEquals(midnight + 22 * HOUR, vm.ui.value.from)
        vm.onTime(LocalTime.of(20, 15))
        settle()
        assertEquals(midnight + 20 * HOUR, vm.ui.value.from)
        vm.onDay(LocalDate.of(2026, 12, 1))
        settle()
        assertEquals(midnight + 44 * HOUR, vm.ui.value.from)
        vm.onNow()
        settle()
        assertEquals(midnight + 20 * HOUR, vm.ui.value.from)
    }

    @Test
    fun aWindowTheServerRefusesStaysWhereItWas() = runTest(dispatcher) {
        val live = guide()
        val vm = LiveGuideViewModel(ready(), live, clock)
        val messages = collect(vm.messages)
        settle()
        live.refuseGuide = ApiResult.Failed(422, "validation_failed")
        vm.onShift(-120)
        settle()
        assertEquals(midnight + 20 * HOUR, vm.ui.value.from)
        assertTrue(vm.ui.value.rows is Loadable.Ready)
        vm.onShift(120)
        settle()
        assertEquals(listOf(LiveGuideMessage.NoEarlier, LiveGuideMessage.NoLater), messages)
    }

    @Test
    fun theGuideLoadsPageByPageAndByList() = runTest(dispatcher) {
        val live = guide().apply {
            channels = (1L..120L).map { testChannel(it, groupIds = if (it % 2 == 0L) listOf(9) else emptyList()) }
            groups = listOf(TestGroup(9))
        }
        val vm = LiveGuideViewModel(ready(), live, clock)
        settle()
        assertEquals(LiveGuideViewModel.PAGE, vm.ui.value.loaded.size)
        assertEquals(120, vm.ui.value.total)
        vm.onNearEnd()
        settle()
        assertEquals(100, vm.ui.value.loaded.size)
        // Moving keeps as many channels as were loaded.
        vm.onShift(30)
        settle()
        assertEquals(100, vm.ui.value.loaded.size)
        assertTrue(vm.ui.value.lists.contains(LiveZapList.Group(9, "Testgruppe 9")))
        vm.onList(LiveZapList.Group(9, "Testgruppe 9"))
        settle()
        assertEquals(60, vm.ui.value.total)
        assertTrue(vm.ui.value.loaded.all { it.channel.id % 2 == 0L })
        assertTrue(live.calls.last().endsWith(":group=9"))
    }

    @Test
    fun whileTheProgrammeDataAreRebuiltThePageSaysSo() = runTest(dispatcher) {
        val live = guide().apply { refuseGuide = ApiResult.Failed(503, "live_epg_rebuilding") }
        val vm = LiveGuideViewModel(ready(), live, clock)
        settle()
        assertTrue(vm.ui.value.rebuilding)
        assertEquals(Loadable.Failed(LoadError.Failed), vm.ui.value.rows)
        live.refuseGuide = null
        vm.retry()
        settle()
        assertFalse(vm.ui.value.rebuilding)
        assertTrue(vm.ui.value.rows is Loadable.Ready)
    }

    @Test
    fun theDetailsSetChangeAndRemoveTheReminder() = runTest(dispatcher) {
        val live = guide()
        val future = live.programmes.getValue(1).first { it.start > now }
        val vm = LiveProgrammeViewModel(ready(), live, future.ref)
        val messages = collect(vm.messages)
        settle()
        val programme = (vm.state.value as Loadable.Ready).value
        assertTrue(programme.actions.remind)
        assertNull(programme.mine)
        vm.onRemind(LiveReminderLead._15)
        settle()
        assertEquals(LiveReminderLead._15, vm.lead.value)
        assertEquals("r1", (vm.state.value as Loadable.Ready).value.mine?.reminderId)
        vm.onRemind(LiveReminderLead._0)
        settle()
        assertTrue("change:r1:0" in live.calls)
        assertEquals(LiveReminderLead._0, live.reminders.single().leadMinutes)
        vm.onForget()
        settle()
        assertTrue(live.reminders.isEmpty())
        assertNull((vm.state.value as Loadable.Ready).value.mine)
        assertEquals(listOf(LiveGuideMessage.ReminderSaved, LiveGuideMessage.ReminderSaved, LiveGuideMessage.ReminderRemoved), messages)
    }

    @Test
    fun aProgrammeThatLeftTheDataIsNotFoundAndAPastOneHasNoReminder() = runTest(dispatcher) {
        val live = guide()
        val gone = LiveProgrammeViewModel(ready(), live, "1-1-00000000")
        settle()
        assertEquals(Loadable.Failed(LoadError.NotFound), gone.state.value)
        val running = live.programmes.getValue(1).first { it.start <= now && it.stop!! > now }
        val vm = LiveProgrammeViewModel(ready(), live, running.ref)
        val messages = collect(vm.messages)
        settle()
        val p = (vm.state.value as Loadable.Ready).value
        assertTrue(p.actions.watch)
        assertFalse(p.actions.remind)
        // The server refuses a reminder of a running programme; the page names why.
        vm.onRemind(LiveReminderLead._5)
        settle()
        assertEquals(LiveGuideMessage.ReminderFailed(ReminderFailure.Past), messages.single())
    }

    @Test
    fun theDayOfAChannelHasItsGapsAndAChannelWithoutDataSaysSo() = runTest(dispatcher) {
        val live = guide().apply { programmes[1] = listOf(testProgramme(1, midnight + 20 * HOUR, 60)) }
        val vm = LiveDayViewModel(ready(), live, 1, clock)
        settle()
        val ui = vm.ui.value
        assertEquals(LocalDate.of(2026, 11, 30), ui.day)
        assertEquals(7, ui.days.size)
        val day = (ui.programme as Loadable.Ready).value
        assertTrue(day.hasEpg)
        // 00:00–20:00 gap, the programme, 21:00–24:00 gap: nothing is filled in.
        assertEquals(listOf(true, false, true), day.propertyEntries.map { it.programme == null })
        vm.onDay(LocalDate.of(2026, 12, 1))
        settle()
        assertEquals("day:1:2026-12-01", live.calls.last())
        vm.onFavorite()
        settle()
        assertTrue(vm.ui.value.channel!!.favorite)
        assertTrue(1L in live.favoriteOrder)
        val none = LiveDayViewModel(ready(), live, 7, clock)
        settle()
        assertFalse((none.ui.value.programme as Loadable.Ready).value.hasEpg)
    }

    @Test
    fun theSearchWaitsForATitleOrAGenre() = runTest(dispatcher) {
        val live = guide().apply { genres = listOf(com.slouchcat.core.api.generated.models.LiveGenreCount("Testgenre", 3)) }
        val vm = LiveSearchViewModel(ready(), live, clock = clock)
        settle()
        assertNull(vm.ui.value.result)
        assertEquals(listOf("Testgenre"), vm.ui.value.genres)
        vm.onText("t")
        settle()
        assertNull("one character is no search", vm.ui.value.result)
        vm.onText("testsendung 1-")
        settle()
        val page = (vm.ui.value.result as Loadable.Ready).value
        assertTrue(page.items.isNotEmpty())
        assertTrue(page.items.all { it.channel.id == 1L })
        assertEquals(5, page.missingEpgChannels)
        vm.onWhen(LiveWhen.Now)
        settle()
        assertEquals(1, (vm.ui.value.result as Loadable.Ready).value.items.size)
        vm.onText("")
        vm.onGenre("Testgenre")
        settle()
        assertTrue(live.calls.last().startsWith("search::Testgenre"))
    }

    @Test
    fun theRemindersAreListedByStartChangedAndRemoved() = runTest(dispatcher) {
        val live = guide()
        val later = live.programmes.getValue(2).last()
        val sooner = live.programmes.getValue(3).first { it.start > now }
        live.remind(com.slouchcat.core.browse.testing.HTTP_SERVER.address, later.ref, LiveReminderLead._5)
        live.remind(com.slouchcat.core.browse.testing.HTTP_SERVER.address, sooner.ref, LiveReminderLead._5)
        val vm = LiveRemindersViewModel(ready(), live)
        val messages = collect(vm.messages)
        settle()
        val list = (vm.state.value as Loadable.Ready).value
        assertEquals(listOf(sooner.ref, later.ref), list.map { it.programme.ref })
        vm.onChange(list.first(), LiveReminderLead._30)
        settle()
        assertEquals(LiveReminderLead._30, (vm.state.value as Loadable.Ready).value.first().leadMinutes)
        live.refuseWrites = ApiResult.Offline
        vm.onRemove(list.last())
        settle()
        assertEquals(2, (vm.state.value as Loadable.Ready).value.size)
        live.refuseWrites = null
        vm.onRemove(list.last())
        vm.onRemove(list.first())
        settle()
        assertEquals(Loadable.Empty, vm.state.value)
        assertEquals(
            listOf(LiveGuideMessage.ReminderSaved, LiveGuideMessage.ReminderFailed(ReminderFailure.Failed), LiveGuideMessage.ReminderRemoved, LiveGuideMessage.ReminderRemoved),
            messages,
        )
    }

    @Test
    fun theStartHasTheRowsOfTheProgrammeDataAndWhatRunsOnTheChannels() = runTest(dispatcher) {
        val live = guide().apply {
            recent = mutableListOf(2, 7)
            favoriteOrder = mutableListOf(1)
        }
        val vm = LiveStartViewModel(ready(), live)
        settle()
        val start = (vm.state.value as Loadable.Ready).value
        assertTrue(start.guide)
        assertFalse(start.noProgrammeData)
        assertEquals(listOf(1L, 2L, 3L), start.home.now!!.map { it.channel.id })
        val running = live.programmes.getValue(2).first { it.start <= now && it.stop!! > now }
        assertEquals(running.title, start.home.recent.first().now?.title)
        assertNull("a channel without programme data has no now", start.home.recent.last().now)
        assertTrue(start.home.favorites.single().now != null)
        // «Meine Sender» with what runs now on a server with the guide.
        val favorites = LiveFavoritesViewModel(ready(), live)
        settle()
        assertTrue((favorites.state.value as Loadable.Ready).value.single().now != null)
        assertTrue(live.calls.any { it.startsWith("now:") })
    }

    @Test
    fun aServerBefore149HasNoGuideAnywhere() = runTest(dispatcher) {
        // Stage 1b: no epgAvailable, the programme operations 404.
        val live = FakeLive().apply { recent = mutableListOf(1) }
        val start = LiveStartViewModel(ready(), live)
        settle()
        val ready = (start.state.value as Loadable.Ready).value
        assertFalse(ready.guide)
        assertNull(ready.home.now)
        assertFalse("no extra request on an older server", live.calls.any { it.startsWith("now:") })
        val channels = LiveChannelsViewModel(ready(), live)
        settle()
        assertTrue((channels.channels.value.items as Loadable.Ready).value.all { it.now == null && it.hasEpg == null })
        // «Meine Sender» asks no now and next there either.
        live.favoriteOrder = mutableListOf(2, 3)
        val favorites = LiveFavoritesViewModel(ready(), live)
        settle()
        assertEquals(listOf(2L, 3L), (favorites.state.value as Loadable.Ready).value.map { it.id })
        assertFalse("no now and next on an older server", live.calls.any { it.startsWith("now:") })
        // LiveAccess says «no guide» there, and «guide» on a server with it, only with the right.
        val rights: suspend (okhttp3.HttpUrl) -> ApiResult<SessionInfo> = { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = true))) }
        val older = LiveAccess(ready(), backgroundScope, { live.home(it) }, rights)
        settle()
        assertTrue(older.tv.value)
        assertFalse(older.guide.value)
        val newer = LiveAccess(ready(), backgroundScope, { guide().home(it) }, rights)
        settle()
        assertTrue(newer.guide.value)
        val without = LiveAccess(ready(), backgroundScope, { guide().home(it) }) { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = false))) }
        settle()
        assertFalse(without.guide.value)
        val noHome: suspend (okhttp3.HttpUrl) -> ApiResult<LiveHome> = { ApiResult.Offline }
        val offline = LiveAccess(ready(), backgroundScope, noHome, rights)
        settle()
        assertFalse(offline.guide.value)
    }

    private companion object {
        const val MIN = 60_000L
        const val HOUR = 60 * MIN
    }
}
