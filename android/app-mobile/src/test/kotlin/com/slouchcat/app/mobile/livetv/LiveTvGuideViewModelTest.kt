package com.slouchcat.app.mobile.livetv

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideTimes
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.Locale

/**
 * The programme guide of the phone (concept 31, 11.5 and 13; package 6) with a fake clock: the
 * axis from the current half hour in the device's zone as far as the data reach, loaded by what is
 * in view; the jump to a day and another group (concept 32, E-M23 to E-M25); a tap chooses, «Frühere/Spätere Sendung» go by programme; a programme that
 * ends while the guide is shown; a clock change; no data, no right, no answer.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTvGuideViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private var now: Instant = Instant.parse("2026-12-11T19:47:00Z")
    private var zone: ZoneId = ZoneId.of("Europe/Zurich")

    /** The windows asked for, and what the fake server answers per channel. */
    private val asked = mutableListOf<Pair<Instant, Int>>()
    private var programmes: Map<Long, List<LiveProgramme>> = emptyMap()
    private var refuse: ApiResult<LiveGuide>? = null
    private var gate: CompletableDeferred<Unit>? = null

    /** How far the server's data reach; `null`: it does not say. */
    private var dataUntil: Instant? = null

    private val source = LiveGuideSource { from, hours ->
        asked += from to hours
        gate?.await()
        refuse ?: ApiResult.Ok(
            LiveGuide(
                dataUntil = dataUntil?.atOffset(ZoneOffset.UTC),
                channels = channels.map { c ->
                    val until = from.plus(Duration.ofHours(hours.toLong()))
                    LiveGuideChannel(c.id, programmes[c.id].orEmpty().filter { it.end.toInstant() > from && it.start.toInstant() < until })
                },
            ),
        )
    }

    private val channels = listOf(channel(3, "Das Erste", 1), channel(5, "ZDF", 2), channel(9, "Phoenix", 4))

    private fun p(title: String, start: String, end: String) =
        LiveProgramme(Instant.parse(start).atOffset(ZoneOffset.UTC), Instant.parse(end).atOffset(ZoneOffset.UTC), title)

    private fun vm() = LiveTvGuideViewModel(source, clock = { now }, zone = { zone })

    private fun LiveTvGuideUi.title() = chosen?.programme?.title

    private fun local(at: Instant) = LiveGuideTimes.time(at, zone, Locale.GERMAN)

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    @Test
    fun theGuideOpensAtTheChannelShownOnTheProgrammeRunningNow() = runTest(dispatcher) {
        programmes = mapOf(
            3L to listOf(p("Tagesschau", "2026-12-11T19:00:00Z", "2026-12-11T19:15:00Z"), p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")),
            5L to listOf(p("heute", "2026-12-11T19:00:00Z", "2026-12-11T19:30:00Z"), p("Show", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z")),
        )
        val vm = vm()
        vm.open(channels, channelId = 5)
        // The channels stand at once, their programmes are placeholders.
        assertEquals(listOf(3L, 5L, 9L), vm.ui.value.rows.map { it.channel.id })
        assertEquals(LiveGuideCellKind.Loading, vm.ui.value.chosen?.kind)
        runCurrent()
        val ui = vm.ui.value
        assertTrue(ui.state is GuideState.Ready)
        // 20:47 in Zurich: the window starts at 20:30 on the device's clock, at most 24 hours.
        assertEquals("20:30", local(ui.axis.from))
        assertEquals(Duration.ofHours(24), Duration.between(ui.axis.from, ui.axis.until))
        // What is in view and the next window (E-M24).
        assertEquals(listOf(0L, 6L), askedHours(ui))
        assertEquals(1, ui.row)
        assertEquals("Show", ui.title())
        assertEquals(listOf(3L, 5L, 9L), ui.rows.map { it.channel.id })
        // A channel without programmes is «Keine Programmdaten», the guide still shows.
        assertTrue(ui.rows[2].noData)
    }

    @Test
    fun aTapChoosesAndTheButtonsGoByProgramme() = runTest(dispatcher) {
        programmes = mapOf(
            3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z"), p("Talk", "2026-12-11T20:45:00Z", "2026-12-11T22:00:00Z")),
            5L to listOf(p("Show", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z"), p("Spätnews", "2026-12-11T21:00:00Z", "2026-12-11T21:30:00Z")),
        )
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals("Krimi", vm.ui.value.title())
        vm.step(1)
        assertEquals("Talk", vm.ui.value.title())
        // At the first cell «Frühere Sendung» changes nothing.
        vm.step(-1)
        vm.step(-1)
        assertEquals("Krimi", vm.ui.value.title())
        // A tap on ZDF at 22:15: the programme there; on the one running now: the moment «jetzt».
        vm.choose(1, Instant.parse("2026-12-11T21:15:00Z"))
        assertEquals("Spätnews", vm.ui.value.title())
        assertEquals(1, vm.ui.value.row)
        vm.choose(1, Instant.parse("2026-12-11T19:30:00Z"))
        assertEquals("Show", vm.ui.value.title())
        assertEquals(now, vm.ui.value.time)
        // A gap is a cell, too («Keine Angabe»).
        vm.choose(1, Instant.parse("2026-12-11T22:00:00Z"))
        assertEquals(null, vm.ui.value.chosen?.programme)
        // A channel without data: the one cell of its row.
        vm.choose(2, Instant.parse("2026-12-11T20:00:00Z"))
        assertTrue(vm.ui.value.chosenRow!!.noData)
    }

    /** Which windows were asked for, in hours from the start of the axis. */
    private fun askedHours(ui: LiveTvGuideUi) = asked.map { (from, hours) ->
        assertEquals(6, hours)
        Duration.between(ui.axis.from, from).toHours()
    }

    private fun LiveTvGuideViewModel.show(from: Instant, hours: Long = 2) = seen(from, from.plus(Duration.ofHours(hours)), ui.value.place.serial)

    /** E-M24: the grid loads what is in view once the scroll rests, and the next window; nothing in between, nothing beyond the reach. */
    @Test
    fun aScrollLoadsWhatIsInViewOnceItRests() = runTest(dispatcher) {
        dataUntil = Instant.parse("2026-12-18T19:00:00Z")
        programmes = mapOf(3L to listOf(p("Nacht", "2026-12-11T19:30:00Z", "2026-12-12T19:30:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        val from = vm.ui.value.axis.from
        // As far as the server says, with an hour of room: beyond 24 hours.
        assertEquals(Instant.parse("2026-12-18T20:00:00Z"), vm.ui.value.axis.until)
        vm.show(from)
        runCurrent()
        assertEquals(listOf(0L, 6L), askedHours(vm.ui.value))
        // Dragged over two days: nothing on the way.
        for (hour in 3L..48L) {
            vm.show(from.plus(Duration.ofHours(hour)))
            advanceTimeBy(20)
        }
        assertEquals(2, asked.size)
        advanceTimeBy(200)
        assertEquals(listOf(0L, 6L, 48L, 54L), askedHours(vm.ui.value))
        // Back at the start: there already.
        vm.show(from)
        advanceTimeBy(200)
        assertEquals(4, asked.size)
    }

    private val week = Instant.parse("2026-12-18T12:00:00Z")

    private fun LiveTvGuideUi.dayName() = day.toString()

    /** E-M25: a day at the time of the left edge; only its window loads; the group and the channel stay; «Jetzt» leads back. */
    @Test
    fun aDayLeadsToItsTimeOfDayAndNowBack() = runTest(dispatcher) {
        dataUntil = week
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")), 5L to listOf(p("Film am Montag", "2026-12-14T18:30:00Z", "2026-12-14T20:30:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 5)
        runCurrent()
        vm.show(vm.ui.value.axis.from)
        assertEquals(8, vm.ui.value.days.size)
        assertEquals("2026-12-11", vm.ui.value.dayName())
        val before = vm.ui.value.place.serial
        vm.day(LocalDate.parse("2026-12-14"))
        runCurrent()
        var ui = vm.ui.value
        assertEquals(before + 1, ui.place.serial)
        assertEquals("20:30", local(ui.place.left))
        assertEquals("2026-12-14", ui.dayName())
        assertEquals(LocalDate.parse("2026-12-14"), ui.announced)
        // The first programme in view of the same channel, marked but not picked (D-2).
        assertEquals(1, ui.row)
        assertEquals("Film am Montag", ui.title())
        assertEquals(false, ui.picked)
        assertEquals(listOf(0L, 6L, 72L, 78L), askedHours(ui))
        // What the grid reports of the place it leaves changes nothing.
        vm.seen(ui.axis.from, ui.axis.from.plusSeconds(7200), before)
        assertEquals("2026-12-14", vm.ui.value.dayName())
        // Scrolled on from there, the bar follows the left edge.
        vm.show(Instant.parse("2026-12-15T10:00:00Z"))
        assertEquals("2026-12-15", vm.ui.value.dayName())
        // The last day ends before 11:00: its last stretch, and the day stays marked.
        vm.day(LocalDate.parse("2026-12-18"))
        ui = vm.ui.value
        assertEquals("2026-12-18", ui.dayName())
        assertEquals(Instant.parse("2026-12-18T10:00:00Z"), ui.place.left)
        vm.day(null)
        ui = vm.ui.value
        assertEquals(ui.axis.from, ui.place.left)
        assertEquals("2026-12-11", ui.dayName())
        assertEquals(now, ui.time)
    }

    /** M-3: «Spätere Sendung» tapped fast stops at what is on its way instead of running over the days. */
    @Test
    fun aStepWaitsForWhatIsOnItsWay() = runTest(dispatcher) {
        dataUntil = week
        val start = Instant.parse("2026-12-11T19:30:00Z")
        programmes = mapOf(3L to (0L..80L).map { start.plus(Duration.ofHours(2 * it)) }.map { p("Um $it", it.toString(), it.plus(Duration.ofHours(2)).toString()) })
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        vm.show(start)
        // Monday is there already, the days before it are not.
        vm.day(LocalDate.parse("2026-12-14"))
        runCurrent()
        vm.day(null)
        runCurrent()
        gate = CompletableDeferred()
        repeat(30) { vm.step(1) }
        runCurrent()
        assertEquals(LiveGuideCellKind.Loading, vm.ui.value.chosen?.kind)
        // N-2 of the design review: the buttons say so; K-1: back is free meanwhile.
        assertEquals(listOf(true, false), listOf(vm.ui.value.earlier, vm.ui.value.later))
        vm.step(-1)
        assertEquals(LiveGuideCellKind.Programme, vm.ui.value.chosen?.kind)
        vm.step(1)
        assertEquals("the first that is missing", start.plus(Duration.ofHours(12)), vm.ui.value.time)
        gate?.complete(Unit)
        runCurrent()
        vm.step(1)
        assertEquals("Um " + start.plus(Duration.ofHours(14)), vm.ui.value.title())
    }

    /** L-2: a window that was only fetched ahead fails without a word until it is in view. */
    @Test
    fun aWindowOutOfViewFailsWithoutAWord() = runTest(dispatcher) {
        dataUntil = week
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        refuse = ApiResult.Offline
        val from = vm.ui.value.axis.from
        vm.show(from.plus(Duration.ofHours(7)))
        advanceTimeBy(200)
        assertEquals(listOf(0L, 6L, 12L), askedHours(vm.ui.value))
        assertEquals(false, vm.ui.value.failed)
        vm.show(from.plus(Duration.ofHours(11)))
        assertEquals(true, vm.ui.value.failed)
        vm.show(from)
        assertEquals(false, vm.ui.value.failed)
    }

    /** E-M23: another group keeps day and time and starts at its first channel; the loaded windows stay. */
    @Test
    fun anotherGroupKeepsDayAndTime() = runTest(dispatcher) {
        dataUntil = week
        programmes = mapOf(9L to listOf(p("Runde", "2026-12-13T19:00:00Z", "2026-12-13T21:00:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 5)
        runCurrent()
        vm.show(vm.ui.value.axis.from)
        vm.day(LocalDate.parse("2026-12-13"))
        runCurrent()
        val place = vm.ui.value.place
        val requests = asked.size
        val top = vm.ui.value.top
        // The group it opened with is no change.
        vm.group(LiveTvGroup.All, channels)
        assertEquals(top, vm.ui.value.top)
        vm.group(LiveTvGroup.Named(2, "News"), channels.takeLast(1))
        runCurrent()
        val ui = vm.ui.value
        assertEquals(listOf(9L), ui.rows.map { it.channel.id })
        assertEquals("Runde", ui.title())
        assertEquals(place, ui.place)
        assertEquals("2026-12-13", ui.dayName())
        assertEquals(top + 1, ui.top)
        assertEquals("nothing is asked again", requests, asked.size)
        // An empty group has no row and no choice.
        vm.group(LiveTvGroup.Favorites, emptyList())
        assertEquals(null, vm.ui.value.chosen)
        vm.step(1)
        vm.tick()
        assertTrue(vm.ui.value.state is GuideState.Ready)
    }

    /** Item 10 of the third addendum: midnight takes a day away; the choice and the bar stay on what there is. */
    @Test
    fun atMidnightTheFirstDayGoes() = runTest(dispatcher) {
        now = Instant.parse("2026-12-11T22:50:00Z")
        dataUntil = week
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        vm.show(vm.ui.value.axis.from)
        assertEquals("2026-12-11", vm.ui.value.dayName())
        now = Instant.parse("2026-12-11T23:00:05Z")
        vm.tick()
        val ui = vm.ui.value
        assertEquals("00:00", local(ui.axis.from))
        assertEquals("2026-12-12", ui.dayName())
        assertEquals(LocalDate.parse("2026-12-12"), ui.days.first())
        assertEquals(now, ui.time)
    }

    /** After an order the marks of the open guide are read again; what is shown stays meanwhile. */
    @Test
    fun aRefreshReadsTheMarksAgain() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        gate = CompletableDeferred()
        vm.refresh()
        runCurrent()
        assertEquals("Krimi", vm.ui.value.title())
        programmes = mapOf(3L to listOf(p("Krimi, geändert", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")))
        gate?.complete(Unit)
        runCurrent()
        assertEquals("Krimi, geändert", vm.ui.value.title())
    }

    @Test
    fun theProgrammeThatEndsWhileTheGuideIsShownGivesWayAndTheLineMoves() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T19:50:00Z"), p("Talk", "2026-12-11T19:50:00Z", "2026-12-11T21:00:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals("Krimi", vm.ui.value.title())
        now = Instant.parse("2026-12-11T19:51:00Z")
        vm.tick()
        assertEquals(now, vm.ui.value.now)
        assertEquals("Talk", vm.ui.value.title())
        // A later programme stays chosen while the clock moves.
        vm.step(1)
        val chosen = vm.ui.value.time
        now = Instant.parse("2026-12-11T19:52:00Z")
        vm.tick()
        assertEquals(chosen, vm.ui.value.time)
    }

    @Test
    fun aChangedZoneShowsOnTheNextTick() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        zone = ZoneId.of("Europe/London")
        vm.tick()
        assertEquals(zone, vm.ui.value.zone)
        assertEquals("19:30", local(vm.ui.value.axis.from))
    }

    @Test
    fun noDataNoRightAndNoAnswerSaySo() = runTest(dispatcher) {
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(GuideState.NoData, vm.ui.value.state)
        refuse = ApiResult.NotFound
        vm.retry()
        runCurrent()
        assertEquals(GuideState.NotAllowed, vm.ui.value.state)
        refuse = ApiResult.Offline
        vm.retry()
        runCurrent()
        assertEquals(GuideState.Failed, vm.ui.value.state)
        // «Nochmals» asks again from the start.
        refuse = null
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")))
        vm.retry()
        runCurrent()
        assertEquals("Krimi", vm.ui.value.title())
    }

    @Test
    fun aLaterWindowThatFailsKeepsWhatIsShownAndOnlyItIsAskedAgain() = runTest(dispatcher) {
        dataUntil = week
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        val from = vm.ui.value.axis.from
        refuse = ApiResult.Offline
        // From 07:30 on: the window there is loaded, the next one, half in view, fails.
        vm.show(from.plus(Duration.ofHours(11)))
        advanceTimeBy(200)
        assertTrue(vm.ui.value.state is GuideState.Ready)
        assertEquals("Krimi", vm.ui.value.title())
        assertTrue(vm.ui.value.failed)
        // N-1 and N-2: what did not load is known by its time, and the steps lead past it.
        assertEquals(from.plus(Duration.ofHours(12)), vm.ui.value.lostAt(from, from.plus(Duration.ofHours(13))))
        assertEquals(null, vm.ui.value.lostAt(from, from.plus(Duration.ofHours(12))))
        vm.day(LocalDate.parse("2026-12-15"))
        advanceTimeBy(200)
        assertEquals(vm.ui.value.time, vm.ui.value.lostAt(vm.ui.value.time, vm.ui.value.time.plusMillis(1)))
        assertEquals(listOf(true, true), listOf(vm.ui.value.earlier, vm.ui.value.later))
        vm.show(from.plus(Duration.ofHours(11)))
        vm.choose(0, from)
        vm.show(from.plus(Duration.ofHours(11)))
        advanceTimeBy(200)
        refuse = null
        asked.clear()
        vm.retry()
        runCurrent()
        // … and the one after it, which was fetched ahead.
        assertEquals(listOf(12L, 18L), askedHours(vm.ui.value))
        assertEquals(false, vm.ui.value.failed)
        // A window on its way when the guide closes is dropped.
        gate = CompletableDeferred()
        vm.day(LocalDate.parse("2026-12-15"))
        runCurrent()
        vm.close()
        gate?.complete(Unit)
        runCurrent()
        assertEquals(GuideState.Closed, vm.ui.value.state)
    }
}
