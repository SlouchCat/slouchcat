package com.slouchcat.app.tv.livetv

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideLoader
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideTimes
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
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
 * The programme guide of the TV (concept 31, 11.5 and 13; concept 32, E-M23 to E-M26) with a fake
 * clock: the axis from the current half hour in the device's zone as far as the data reach, loaded by
 * what is in view; days and groups; a held key; a clock change; a programme that ends while the guide
 * is shown; no data is «Keine Programmdaten».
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

    /** The answers of the fake server take this long. */
    private var answersAfter = 0L

    /** `dataUntil` of the answers: how far the data reach. */
    private var dataUntil: Instant? = null

    private val source = LiveGuideSource { from, hours ->
        asked += from to hours
        delay(answersAfter)
        refuse ?: ApiResult.Ok(
            LiveGuide(
                channels.map { c ->
                    val until = from.plus(Duration.ofHours(hours.toLong()))
                    LiveGuideChannel(c.id, programmes[c.id].orEmpty().filter { it.end.toInstant() > from && it.start.toInstant() < until })
                },
                dataUntil?.atOffset(ZoneOffset.UTC),
            ),
        )
    }

    private val channels = listOf(channel(3, "Das Erste", 1), channel(5, "ZDF", 2), channel(9, "Phoenix", 4), channel(11, "Arte", 12))

    private fun channel(id: Long, name: String, number: Int) = LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList())

    private fun p(title: String, start: String, end: String) =
        LiveProgramme(Instant.parse(start).atOffset(ZoneOffset.UTC), Instant.parse(end).atOffset(ZoneOffset.UTC), title)

    private fun vm() = LiveTvGuideViewModel(source, clock = { now }, zone = { zone })

    private fun LiveTvGuideUi.title() = focused?.programme?.title

    /** One programme of an hour after the other from 20:00 in Zurich, [days] long, on the first two channels. */
    private fun week(days: Int = 7) {
        val start = Instant.parse("2026-12-11T19:00:00Z")
        val all = (0 until days * 24).map { i -> p("Folge $i", start.plusSeconds(i * 3600L).toString(), start.plusSeconds((i + 1) * 3600L).toString()) }
        programmes = mapOf(3L to all, 5L to all)
        dataUntil = all.last().start.toInstant()
    }

    /** The hours after the start of the axis at which windows were asked for. */
    private fun hours(ui: LiveTvGuideUi) = asked.map { Duration.between(ui.axis.from, it.first).toHours() }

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
        // Channels and times stand at once; what is not there yet is a placeholder.
        assertEquals(LiveGuideCellKind.Loading, vm.ui.value.focused?.kind)
        runCurrent()
        val ui = vm.ui.value
        assertTrue(ui.state is GuideState.Ready)
        // 20:47 in Zurich: the axis starts at 20:30 on the device's clock; without `dataUntil` 24 hours.
        assertEquals("20:30", local(ui.axis.from))
        assertEquals(Duration.ofHours(24), Duration.between(ui.axis.from, ui.axis.until))
        // The window in view and the next one, nothing else.
        assertEquals(listOf(ui.axis.from to 6, ui.axis.from.plus(Duration.ofHours(6)) to 6), asked)
        assertEquals(1, ui.row)
        assertEquals("Show", ui.title())
        assertEquals(listOf(3L, 5L, 9L, 11L), ui.rows.map { it.channel.id })
        // A channel without programmes is «Keine Programmdaten», the guide still shows.
        assertTrue(ui.rows[2].noData)
    }

    /**
     * T-3 of the design review: programmes begin at any minute, but a time label always stands at the
     * left edge, so the grid stands on a half hour of the axis; the marked programme is in view, whole where
     * the two hours hold it, else from where it begins.
     */
    @Test
    fun afterEveryStepTheLeftEdgeIsAHalfHourAndTheProgrammeIsInView() = runTest(dispatcher) {
        val lengths = listOf(7L, 23, 48, 95, 10, 61, 118, 5, 33, 90, 14)
        var at = Instant.parse("2026-12-11T19:12:00Z")
        val all = (0 until 120).map { n ->
            val end = at.plus(Duration.ofMinutes(lengths[n % lengths.size]))
            p("Sendung $n", at.toString(), end.toString()).also { at = end }
        }
        programmes = mapOf(3L to all)
        dataUntil = at
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        fun check(step: String) {
            val ui = vm.ui.value
            val cell = checkNotNull(ui.focused) { step }
            val minutes = Duration.between(ui.axis.from, ui.left).toMinutes()
            assertEquals("$step: ${local(ui.left)}", 0L, minutes % 30)
            assertTrue("$step: begins at ${local(cell.start)}, view from ${local(ui.left)}", maxOf(cell.start, ui.axis.from) in ui.left..ui.right.minus(Duration.ofMinutes(15)) || cell.holds(ui.left))
            val rest = Duration.between(ui.right, cell.end).toMinutes()
            assertTrue("$step: $rest minutes of ${Duration.between(cell.start, cell.end).toMinutes()} cut", rest <= 0 || Duration.between(cell.start, cell.end).toMinutes() > 90)
        }
        check("open")
        repeat(100) {
            vm.step(1)
            runCurrent()
            check("right $it")
        }
        repeat(100) {
            vm.step(-1)
            runCurrent()
            check("left $it")
        }
        // The day chosen stays marked where the edge is rounded.
        vm.day(LocalDate.of(2026, 12, 13))
        runCurrent()
        assertEquals(LocalDate.of(2026, 12, 13), vm.ui.value.day)
        check("day")
    }

    @Test
    fun upAndDownKeepTheTimeLeftAndRightMoveByProgramme() = runTest(dispatcher) {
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
        // Down keeps 21:45 on the device's clock: on ZDF the show still runs then.
        vm.move(1)
        assertEquals(1, vm.ui.value.row)
        assertEquals("Show", vm.ui.value.title())
        vm.step(1)
        assertEquals("Spätnews", vm.ui.value.title())
        // After the late news nothing is known: «Keine Programmdaten», nothing made up.
        vm.step(1)
        assertNull(vm.ui.value.title())
        assertEquals(LiveGuideCellKind.NoData, vm.ui.value.focused?.kind)
        vm.step(-1)
        vm.step(-1)
        vm.step(-1)
        // Not before the start of the window: the first cell stays.
        assertEquals("Show", vm.ui.value.title())
        assertEquals(0, vm.ui.value.cell)
        vm.move(-5)
        assertEquals(0, vm.ui.value.row)
        vm.move(10)
        assertEquals(3, vm.ui.value.row)
        // Digits: the first channel with the number or after it.
        vm.jump(3)
        assertEquals(9L, vm.ui.value.focusedRow?.channel?.id)
        vm.jump(99)
        assertEquals(11L, vm.ui.value.focusedRow?.channel?.id)
    }

    /** The reach of seven days (E-M24): only what is in view and the next part loads, up to the last programme there is. */
    @Test
    fun theDayBarReachesTheWeekAndOnlyWhatIsInViewLoads() = runTest(dispatcher) {
        week()
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(listOf(0L, 6L), hours(vm.ui.value))
        assertEquals((11..18).map { LocalDate.of(2026, 12, it) }, vm.ui.value.days)
        assertEquals(LocalDate.of(2026, 12, 11), vm.ui.value.day)
        // Wednesday, at the time of day the grid stood at; what lies between is not asked for.
        vm.day(LocalDate.of(2026, 12, 16))
        assertEquals("wait at the place it leads to", LiveGuideCellKind.Loading, vm.ui.value.focused?.kind)
        runCurrent()
        assertEquals(listOf(0L, 6L, 120L, 126L), hours(vm.ui.value))
        assertEquals("20:30", local(vm.ui.value.left))
        assertEquals(LocalDate.of(2026, 12, 16), vm.ui.value.day)
        assertEquals(LocalDate.of(2026, 12, 16), vm.ui.value.edge)
        assertEquals("Folge 120", vm.ui.value.title())
        // Down keeps day and time.
        vm.move(1)
        assertEquals(5L, vm.ui.value.focusedRow?.channel?.id)
        assertEquals("Folge 120", vm.ui.value.title())
        // The last day: what does not fit any more ends at the end of the axis, the day stays marked.
        vm.day(LocalDate.of(2026, 12, 18))
        runCurrent()
        assertEquals(vm.ui.value.axis.until, vm.ui.value.right)
        assertEquals(LocalDate.of(2026, 12, 18), vm.ui.value.day)
        // «Jetzt»: the programme running now, on the channel of the cursor.
        vm.day(null)
        runCurrent()
        assertEquals("Folge 0", vm.ui.value.title())
        assertEquals(5L, vm.ui.value.focusedRow?.channel?.id)
        assertEquals(LocalDate.of(2026, 12, 11), vm.ui.value.day)
    }

    /** The left edge follows the cursor by the one rule of the core, and the marked day follows the edge. */
    @Test
    fun theGridFollowsTheCursorAndTheDayFollowsTheEdge() = runTest(dispatcher) {
        week()
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        repeat(24) {
            vm.step(1)
            advanceTimeBy(LiveGuideLoader.SETTLE_MS + 1)
            val ui = vm.ui.value
            assertEquals("Folge ${it + 1}", ui.title())
            assertTrue("the start of the cell is in view", ui.focused!!.start >= ui.left && ui.focused!!.start < ui.right)
        }
        assertEquals(LocalDate.of(2026, 12, 12), vm.ui.value.day)
        // Back over parts that were given up meanwhile: a step that waits is made again.
        repeat(40) {
            vm.step(-1)
            advanceTimeBy(LiveGuideLoader.SETTLE_MS + 1)
        }
        assertEquals("Folge 0", vm.ui.value.title())
        assertEquals(vm.ui.value.axis.from, vm.ui.value.left)
    }

    /** A step waits at what is on its way, so a held key passes no programme; it asks only once the key rests. */
    @Test
    fun aHeldKeyPassesNothingAndAsksOnceItRests() = runTest(dispatcher) {
        week()
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        answersAfter = 600
        val seen = mutableListOf<String>()
        repeat(100) {
            vm.step(1, held = it > 0)
            val ui = vm.ui.value
            if (ui.focused?.kind == LiveGuideCellKind.Loading) {
                // An hour of what it waits for is in view, so «Wird geladen …» can be read.
                assertTrue(ui.time.plus(Duration.ofHours(1)) <= ui.right)
            } else {
                seen += ui.title().orEmpty()
            }
            advanceTimeBy(50)
            // What came meanwhile stands under the cursor before the next repeat of the key.
            vm.ui.value.title()?.let { title -> seen += title }
        }
        val passed = seen.distinct()
        assertTrue("it waited on the way: $seen", passed.size in 13..80)
        assertEquals("nothing was passed over", (1..passed.size).map { "Folge $it" }, passed)
        // Each part once, in order: 6 hours of programmes at 50 ms each are one request, not one per step.
        assertEquals(asked.distinct(), asked)
        assertTrue("${asked.size} requests for ${passed.size} hours", asked.size <= passed.size / 6 + 2)
    }

    /** Another group (E-M23): its first channel at the same day and time; what is loaded is not asked for again. */
    @Test
    fun anotherGroupKeepsDayAndTime() = runTest(dispatcher) {
        week()
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        vm.day(LocalDate.of(2026, 12, 14))
        runCurrent()
        vm.move(3)
        val left = vm.ui.value.left
        val requests = asked.size
        vm.group(LiveTvGroup.Named(7, "Doku"), listOf(channels[1], channels[2]))
        runCurrent()
        val ui = vm.ui.value
        assertEquals(listOf(5L, 9L), ui.rows.map { it.channel.id })
        assertEquals(0, ui.row)
        assertEquals("Folge 72", ui.title())
        assertEquals(left, ui.left)
        assertEquals(LocalDate.of(2026, 12, 14), ui.day)
        assertEquals(requests, asked.size)
    }

    /** What did not load says so where the cursor stands, is passed by a step and comes with «Nochmals». */
    @Test
    fun aPartThatFailsIsSaidPassedAndComesWithRetry() = runTest(dispatcher) {
        week()
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        refuse = ApiResult.Offline
        vm.day(LocalDate.of(2026, 12, 15))
        runCurrent()
        assertTrue(vm.ui.value.state is GuideState.Ready)
        assertTrue(vm.ui.value.failed)
        assertTrue(vm.ui.value.lostHere)
        refuse = null
        vm.retry()
        runCurrent()
        assertTrue(!vm.ui.value.failed)
        assertTrue(!vm.ui.value.lostHere)
        assertEquals("Folge 96", vm.ui.value.title())
    }

    /**
     * H-7 of the review of 7c: a refresh reads what is in view into a fresh copy, so a programme
     * moved meanwhile does not stay at its old time; a failure keeps what is shown.
     */
    @Test
    fun aRefreshReplacesWhatIsInViewAndAFailureKeepsIt() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T20:00:00Z", "2026-12-11T21:00:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        fun titles() = vm.ui.value.rows.first().cells.mapNotNull { it.programme?.let { p -> p.title to p.start.toInstant() } }
        assertEquals(listOf("Krimi" to Instant.parse("2026-12-11T20:00:00Z")), titles())
        // The programme moved by half an hour: after the refresh it stands only at its new time.
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T20:30:00Z", "2026-12-11T21:30:00Z")))
        vm.refresh()
        runCurrent()
        assertEquals(listOf("Krimi" to Instant.parse("2026-12-11T20:30:00Z")), titles())
        refuse = ApiResult.Offline
        vm.refresh()
        runCurrent()
        assertEquals(listOf("Krimi" to Instant.parse("2026-12-11T20:30:00Z")), titles())
        assertTrue(!vm.ui.value.failed)
    }

    @Test
    fun aProgrammeThatEndsWhileShownGivesWayAndTheLineMoves() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Tagesschau", "2026-12-11T19:45:00Z", "2026-12-11T20:00:00Z"), p("Film", "2026-12-11T20:00:00Z", "2026-12-11T21:30:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals("Tagesschau", vm.ui.value.title())
        now = Instant.parse("2026-12-11T20:00:30Z")
        vm.tick()
        assertEquals(now, vm.ui.value.now)
        // The cursor was on what ran: it goes on with the programme now running; the axis starts at this half hour.
        assertEquals("Film", vm.ui.value.title())
        assertEquals("21:00", local(vm.ui.value.axis.from))
        assertEquals("21:00", local(vm.ui.value.left))
        // A cursor on a later programme stays where it is.
        programmes = mapOf(3L to listOf(p("Film", "2026-12-11T20:00:00Z", "2026-12-11T21:30:00Z"), p("Talk", "2026-12-11T21:30:00Z", "2026-12-11T22:30:00Z")))
        vm.open(channels, channelId = 3)
        runCurrent()
        vm.step(1)
        assertEquals("Talk", vm.ui.value.title())
        now = Instant.parse("2026-12-11T21:35:00Z")
        vm.tick()
        assertEquals("Talk", vm.ui.value.title())
    }

    @Test
    fun theClockGoingBackShowsTheRepeatedHourAndAnotherZoneMovesTheLabels() = runTest(dispatcher) {
        // 25 October 2026, 02:40 summer time in Zurich; at 03:00 the clock goes back to 02:00.
        now = Instant.parse("2026-10-25T00:40:00Z")
        programmes = mapOf(3L to listOf(p("Nachtfilm", "2026-10-25T00:00:00Z", "2026-10-25T02:00:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        val ui = vm.ui.value
        assertEquals(listOf("02:30", "02:00", "02:30", "03:00"), LiveGuideTimes.slots(ui.left, ui.right).map { local(it) })
        // The programme lasts two real hours, whatever the clock says.
        assertEquals(Duration.ofHours(2), Duration.between(ui.focused!!.programme!!.start, ui.focused!!.programme!!.end))
        // The device moves to another zone: the same moments, the clock of the new zone.
        zone = ZoneId.of("Europe/London")
        vm.tick()
        assertEquals(ZoneId.of("Europe/London"), vm.ui.value.zone)
        assertEquals(ui.axis.from, vm.ui.value.axis.from)
        // London leaves summer time at the same moment: 00:30 UTC is still 01:30 there.
        assertEquals("01:30", local(vm.ui.value.axis.from))
    }

    @Test
    fun noProgrammeDataAtAllIsSaidAndAFailureOffersRetry() = runTest(dispatcher) {
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(GuideState.NoData, vm.ui.value.state)
        refuse = ApiResult.Failed(status = 500, code = null)
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(GuideState.Failed, vm.ui.value.state)
        refuse = null
        programmes = mapOf(3L to listOf(p("Film", "2026-12-11T19:00:00Z", "2026-12-11T21:00:00Z")))
        vm.retry()
        runCurrent()
        assertEquals("Film", vm.ui.value.title())
        refuse = ApiResult.NotFound
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(GuideState.NotAllowed, vm.ui.value.state)
        vm.close()
        assertEquals(GuideState.Closed, vm.ui.value.state)
    }
}
