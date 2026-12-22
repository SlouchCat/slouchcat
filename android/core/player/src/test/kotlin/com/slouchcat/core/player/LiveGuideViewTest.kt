package com.slouchcat.core.player

import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * What the guide shows and what is chosen, for the phone and the TV (concept 32, E-M23 to E-M26):
 * the choice after a tap, a step, a day, a group, the clock and an answer. The clock is fixed:
 * Friday, 20:47 in Zurich; the grid shows two hours.
 */
class LiveGuideViewTest {
    private val zurich = ZoneId.of("Europe/Zurich")
    private val now = at("2026-12-11T19:47:00Z")
    private val from = at("2026-12-11T19:30:00Z")
    private val windows = LiveGuideWindows(from)

    private fun at(text: String): Instant = Instant.parse(text)

    private fun hours(n: Long): Duration = Duration.ofHours(n)

    private fun day(text: String): LocalDate = LocalDate.parse(text)

    private fun channel(id: Long) = LiveChannel(id = id, name = "Sender $id", number = id.toInt(), scarce = false, favorite = false, groupIds = emptyList())

    /** Every channel: programmes of two hours from 18:30 UTC on, for a week. */
    private val programmes = (0L..90L).map { n ->
        val start = from.minus(hours(1)).plus(hours(2 * n))
        LiveProgramme(start.atOffset(ZoneOffset.UTC), start.plus(hours(2)).atOffset(ZoneOffset.UTC), "Sendung $n")
    }

    private fun LiveGuideView.rows(vararg loaded: Int, channels: Int = 2): LiveGuideRows {
        val there = loaded.toSet()
        return LiveGuideRows((1L..channels).map(::channel), windows.parts(axis, there)) { _ ->
            programmes.filter { p -> there.any { p.end.toInstant() > windows.start(it) && p.start.toInstant() < windows.start(it + 1) } }
        }
    }

    private fun LiveGuideView.title(rows: List<LiveGuideRow>) = chosen(rows)?.let { it.programme?.title ?: it.kind.name }

    private val open = LiveGuideView().opened(now, zurich, row = 1).follow(from.plus(hours(160))).let { it.seen(it.left, it.left.plus(hours(2)), it.place.serial) }

    @Test
    fun itOpensAtTheRunningProgramme() {
        assertEquals(from, open.axis.from)
        assertEquals(from, open.place.left)
        assertEquals(now, open.time)
        assertEquals(1, open.row)
        assertTrue(open.picked)
        assertEquals("Sendung 0", open.title(open.rows(0)))
        assertEquals(day("2026-12-11"), open.day)
        assertEquals(listOf(0, 1), open.wanted(windows))
    }

    /** L-5: after the process ended the first order of the new guide is not an order the saved grid has followed. */
    @Test
    fun anOpeningIsNeverAnOrderOfAnOlderOne() {
        val before = open.day(day("2026-12-14")).group()
        val later = LiveGuideView().opened(now.plusSeconds(60), zurich, row = 0)
        assertTrue(later.place.serial > before.place.serial)
        assertTrue(later.top > before.top)
        // Opened again at the same moment, too.
        val again = before.opened(now, zurich, row = 0)
        assertEquals(before.place.serial + 1, again.place.serial)
        assertEquals(before.top + 1, again.top)
    }

    @Test
    fun aTapChoosesTheRunningProgrammeByNowAndAnotherByItsStart() {
        val rows = open.rows(0)
        val later = open.choose(rows, 0, at("2026-12-11T21:00:00Z"))
        assertEquals(0, later.row)
        assertEquals(at("2026-12-11T20:30:00Z"), later.time)
        assertEquals(now, later.choose(rows, 0, from).time)
        // One that began left of the view: the left edge, so Up and Down stay in view.
        val scrolled = open.seen(at("2026-12-11T21:00:00Z"), at("2026-12-11T23:00:00Z"), open.place.serial)
        assertEquals(at("2026-12-11T21:00:00Z"), scrolled.choose(rows, 0, at("2026-12-11T20:30:00Z")).time)
        assertSame("no such row", open, open.choose(rows, 7, now))
    }

    @Test
    fun aStepGoesByProgrammeAndBringsItIntoView() {
        val rows = open.rows(0)
        assertSame("nothing before the first", open, open.step(rows, -1, windows, emptySet()))
        val next = open.step(rows, 1, windows, emptySet())
        assertEquals("Sendung 1", next.title(rows))
        assertEquals(open.place.serial + 1, next.place.serial)
        assertEquals(at("2026-12-11T20:15:00Z"), next.left)
        assertEquals("the running one by now", now, next.step(rows, -1, windows, emptySet()).time)
        assertNull("a step is no jump to hear", open.day(day("2026-12-14")).step(open.rows(0, 12, 13), 1, windows, emptySet()).announced)
    }

    /** M-3 of the review of the phone's guide: a key held down does not run over days that are on their way. */
    @Test
    fun aStepWaitsForWhatIsOnItsWay() {
        // Window 0 is there; it ends at 02:30 inside of «Sendung 3» (01:30 to 03:30).
        val rows = open.rows(0)
        var view = open
        repeat(20) { view = view.step(rows, 1, windows, emptySet()) }
        assertEquals("Loading", view.title(rows))
        assertEquals("behind the last programme that is there", at("2026-12-12T02:30:00Z"), view.time)
        assertEquals("what it waits for loads", 1, windows.of(view.time))
        assertTrue(1 in view.wanted(windows))
        // The answer comes: the programme there, and on from it.
        val more = view.rows(0, 1)
        assertEquals("Sendung 4", view.title(more))
        assertEquals("Sendung 5", view.step(more, 1, windows, emptySet()).title(more))
        // Back from a later day: the programme right before, not the one days before.
        val later = view.rows(0, 12, 13)
        var back = open.day(day("2026-12-14"))
        repeat(20) { back = back.step(later, -1, windows, emptySet()) }
        assertEquals("Loading", back.title(later))
        assertEquals(11, windows.of(back.time))
        val before = back.rows(0, 11, 12, 13)
        assertEquals("Sendung 35", back.title(before))
    }

    /** K-1 of the second review: what is on its way holds up only the step into it, not the one back. */
    @Test
    fun aStepThatWaitsMayTurnBack() {
        val rows = open.rows(0)
        var waits = open
        repeat(5) { waits = waits.step(rows, 1, windows, emptySet()) }
        assertEquals("Loading", waits.title(rows))
        val back = waits.step(rows, -1, windows, emptySet())
        assertEquals("the last programme that is there", "Sendung 3", back.title(rows))
        assertEquals("and in again", waits.time, back.step(rows, 1, windows, emptySet()).time)
        // The same the other way: waiting for the days before Monday, forward to its first programme.
        val later = open.rows(0, 12, 13)
        var before = open.day(day("2026-12-14"))
        repeat(5) { before = before.step(later, -1, windows, emptySet()) }
        assertEquals("Loading", before.title(later))
        val first = before.step(later, 1, windows, emptySet())
        assertEquals("Sendung 36", first.title(later))
        assertEquals(before.time, first.step(later, -1, windows, emptySet()).time)
    }

    /** One window that is missing between two that are there is not passed over, from either side. */
    @Test
    fun aStepWaitsAlsoForASingleWindow() {
        val rows = open.rows(0, 2, 3)
        var view = open
        repeat(20) { view = view.step(rows, 1, windows, emptySet()) }
        assertEquals("Loading", view.title(rows))
        assertEquals(1, windows.of(view.time))
        var back = open.day(day("2026-12-12")).copy(time = windows.start(3))
        repeat(20) { back = back.step(rows, -1, windows, emptySet()) }
        assertEquals("Loading", back.title(rows))
        assertEquals(1, windows.of(back.time))
        // A day that leads into the middle of it: nothing is known on either side.
        val middle = view.copy(time = windows.start(1).plus(hours(3)))
        assertSame(middle, middle.step(rows, 1, windows, emptySet()))
        assertSame(middle, middle.step(rows, -1, windows, emptySet()))
    }

    /** A window that did not load is no wall: one window per step, also over several. */
    @Test
    fun aStepPassesWhatFailed() {
        val rows = open.rows(0)
        val failed = setOf(1, 2)
        var view = open.copy(time = at("2026-12-12T02:30:00Z"))
        view = view.step(rows, 1, windows, failed)
        assertEquals(windows.start(2), view.time)
        view = view.step(rows, 1, windows, failed)
        assertEquals(windows.start(3), view.time)
        assertSame("on its way again", view, view.step(rows, 1, windows, failed))
        val back = view.step(rows, -1, windows, setOf(3))
        assertEquals(2, windows.of(back.time))
        assertEquals(1, windows.of(back.step(rows, -1, windows, setOf(2)).time))
        // The first window of the stretch: the programme before it.
        assertEquals("Sendung 3", back.step(rows, -1, windows, setOf(2)).step(rows, -1, windows, setOf(1)).title(rows))
    }

    /** Behind a window that failed the next one is on its way: both are one stretch, and the way back over their edge is free, as is the one on again. */
    @Test
    fun aStepPastWhatFailedMayTurnBack() {
        val rows = open.rows(0)
        val failed = setOf(1)
        val past = open.copy(time = at("2026-12-12T02:30:00Z")).step(rows, 1, windows, failed)
        assertEquals(windows.start(2), past.time)
        assertSame("the next one is on its way", past, past.step(rows, 1, windows, failed))
        val back = past.step(rows, -1, windows, failed)
        assertEquals("the end of the window before", windows.start(2).minusMillis(1), back.time)
        assertEquals("and over the edge again", windows.start(2), back.step(rows, 1, windows, failed).time)
        // Asked for again meanwhile: the edge stays open, but neither window is passed over.
        assertEquals(windows.start(2), back.step(rows, 1, windows, emptySet()).time)
        assertEquals(back.time, past.step(rows, -1, windows, emptySet()).time)
        assertSame(back, back.step(rows, -1, windows, emptySet()))
    }

    /** What the buttons say is what a step does: at the ends, into what is on its way and past what failed. */
    @Test
    fun aStepIsOfferedWhereItLeadsSomewhere() {
        val rows = open.rows(0)
        fun LiveGuideView.can(failed: Set<Int> = emptySet()) = listOf(-1, 1).map { canStep(rows, it, windows, failed) }
        assertEquals("nothing before the first", listOf(false, true), open.can())
        var waits = open
        repeat(5) { waits = waits.step(rows, 1, windows, emptySet()) }
        assertEquals("back, but not on", listOf(true, false), waits.can())
        assertEquals("past what failed", listOf(true, true), waits.can(setOf(1)))
        assertEquals("a day on its way", listOf(false, false), open.day(day("2026-12-14")).copy(time = windows.start(12).plusSeconds(60)).can())
    }

    /** K-2 of the second review: Up, Down, a page and digits change the channel, the time stays. */
    @Test
    fun anotherChannelKeepsTheTime() {
        val at = at("2026-12-11T21:00:00Z")
        val rows = open.rows(0, channels = 20)
        val view = open.copy(row = 5, time = at, picked = false)
        val down = view.move(rows, 1)
        assertEquals(6, down.row)
        assertEquals(at, down.time)
        assertTrue(down.picked)
        assertEquals("the grid stays", view.place, down.place)
        assertEquals(4, view.move(rows, -1).row)
        assertEquals("a page", 11, view.move(rows, 6).row)
        assertEquals("the first", 0, view.move(rows, -6).row)
        assertEquals("the last", 19, view.move(rows, 60).row)
        assertSame("no channels", view, view.move(emptyList(), 1))
        assertSame(view, view.number(emptyList(), 3))
    }

    @Test
    fun digitsLeadToTheNumberOrTheNextOne() {
        var made = 0
        val numbers = listOf(1, 2, 7, 12, 300)
        val rows = LiveGuideRows(numbers.map { channel(it.toLong()) }, windows.parts(open.axis, setOf(0))) {
            made++
            emptyList()
        }
        assertEquals(listOf(0, 1, 2, 2, 3, 4, 4), listOf(1, 2, 3, 7, 12, 13, 999).map { open.number(rows, it).row })
        assertEquals(open.time, open.number(rows, 12).time)
        assertTrue(open.copy(picked = false).number(rows, 12).picked)
        assertEquals("no row is made to look for it", 0, made)
    }

    @Test
    fun aDayAndNowLeadToTheirPlaceAndAreNeutral() {
        val monday = open.day(day("2026-12-14"))
        assertEquals(at("2026-12-14T19:30:00Z"), monday.left)
        assertEquals(monday.left, monday.time)
        assertEquals(1, monday.row)
        assertFalse(monday.picked)
        assertEquals(day("2026-12-14"), monday.day)
        assertEquals(day("2026-12-14"), monday.announced)
        assertEquals(listOf(12, 13), monday.wanted(windows))
        // The same day again is a new order.
        assertEquals(monday.place.serial + 1, monday.day(day("2026-12-14")).place.serial)
        val back = monday.day(null)
        assertEquals(from, back.left)
        assertEquals(now, back.time)
        assertEquals(day("2026-12-11"), back.day)
        assertEquals(day("2026-12-11"), back.announced)
    }

    @Test
    fun anotherGroupKeepsTheTimeInViewElseTakesTheLeftEdge() {
        val chosen = open.choose(open.rows(0), 1, at("2026-12-11T21:00:00Z"))
        assertEquals(at("2026-12-11T20:30:00Z"), chosen.group().time)
        assertEquals(0, chosen.group().row)
        assertFalse(chosen.group().picked)
        assertEquals("the grid stays", chosen.place, chosen.group().place)
        assertEquals(chosen.top + 1, chosen.group().top)
        val scrolled = chosen.seen(at("2026-12-12T10:00:00Z"), at("2026-12-12T12:00:00Z"), chosen.place.serial)
        assertEquals(at("2026-12-12T10:00:00Z"), scrolled.group().time)
    }

    @Test
    fun theDayBarFollowsTheLeftEdgeOnceTheGridMovesOn() {
        // The last day ends to the right of the edge: it stays marked while the grid stands there.
        val last = open.day(day("2026-12-18"))
        assertEquals(day("2026-12-18"), last.day)
        val old = last.seen(from, from.plus(hours(2)), open.place.serial)
        assertSame("of the place it leaves", last, old)
        val there = last.seen(last.left, last.left.plus(hours(2)), last.place.serial)
        assertEquals(day("2026-12-18"), there.day)
        val moved = there.seen(at("2026-12-15T10:00:00Z"), at("2026-12-15T12:00:00Z"), last.place.serial, moving = true)
        assertEquals(day("2026-12-15"), moved.day)
        assertTrue(moved.moving)
        assertFalse(moved.day(null).moving)
    }

    @Test
    fun theClockTakesAlongWhatRanUntilNow() {
        val rows = open.rows(0)
        val next = at("2026-12-11T20:31:00Z")
        val ticked = open.tick(next, zurich, rows).follow(from.plus(hours(160)))
        assertEquals("Sendung 1", ticked.title(rows))
        assertEquals(at("2026-12-11T20:30:00Z"), ticked.axis.from)
        assertEquals("a grid at the start goes along", ticked.axis.from, ticked.left)
        // A later choice stays, and so does a grid that stands elsewhere.
        val monday = open.day(day("2026-12-14"))
        val later = monday.tick(next, zurich, monday.rows(0, 12)).follow(from.plus(hours(160)))
        assertEquals(monday.time, later.time)
        assertEquals(monday.left, later.left)
    }

    // ---------- rows and words ----------

    /** M-4 of the review of the phone's guide: the keys of a long list make no rows. */
    @Test
    fun theChannelOfARowIsKnownWithoutMakingIt() {
        var made = 0
        val rows = LiveGuideRows((1L..1000L).map(::channel), windows.parts(open.axis, setOf(0))) {
            made++
            emptyList()
        }
        assertEquals((1L..1000L).toList(), rows.indices.map(rows::channelIdAt))
        assertEquals(0, made)
        assertEquals(2L, listOf(rows[0], rows[1]).channelIdAt(1))
    }
}

/** The words of a day need the date patterns of the device. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveGuideOtherDayTest {
    /** H-7 of the design review: one form of the day everywhere in the guide. */
    @Test
    fun anotherDayHasTheFormOfTheDayBar() {
        val zurich = ZoneId.of("Europe/Zurich")
        val today = Instant.parse("2026-12-11T19:47:00Z")
        val monday = Instant.parse("2026-12-14T19:47:00Z")
        assertNull(LiveGuideDays.otherDay(today, today, zurich, Locale.GERMAN))
        assertEquals(LiveGuideDays.weekdayAndDate(LocalDate.parse("2026-12-14"), Locale.GERMAN), LiveGuideDays.otherDay(monday, today, zurich, Locale.GERMAN))
    }
}
