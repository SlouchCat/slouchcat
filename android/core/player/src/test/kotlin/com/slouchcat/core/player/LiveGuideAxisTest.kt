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
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The time axis of the guide (concept 32, E-M24 and E-M25), the same rules as the web's
 * `guideAxis.test.ts`: its reach, its days, the jump to a day (also over a clock change of 23 and
 * 25 hours), the windows and the cells.
 */
class LiveGuideAxisTest {
    private val zurich = ZoneId.of("Europe/Zurich")

    private fun at(text: String): Instant = Instant.parse(text)

    private fun day(text: String): LocalDate = LocalDate.parse(text)

    private fun hours(n: Long): Duration = Duration.ofHours(n)

    private fun programme(title: String, start: String, end: String) = LiveProgramme(at(start).atOffset(ZoneOffset.UTC), at(end).atOffset(ZoneOffset.UTC), title)

    private fun channel(id: Long) = LiveChannel(id = id, name = "Sender $id", number = id.toInt(), scarce = false, favorite = false, groupIds = emptyList())

    /** 20:30 in Zurich. */
    private val from = at("2026-12-21T19:30:00Z")

    // ---------- the reach ----------

    @Test
    fun theServerSaysHowFarTheAxisReaches() {
        // The last programme starts on Wednesday at 21:40: an hour of room after the next half hour.
        val axis = LiveGuideAxis.of(from, at("2026-12-23T20:40:00Z"))
        assertEquals(from, axis.from)
        assertEquals(at("2026-12-23T22:00:00Z"), axis.until)
        assertEquals(at("2026-12-23T20:40:00Z"), axis.reach)
        // On the half hour itself: just the hour.
        assertEquals(at("2026-12-23T21:30:00Z"), LiveGuideAxis.of(from, at("2026-12-23T20:30:00Z")).until)
    }

    @Test
    fun withoutAReachItIs24HoursAndNeverLessThanAWindow() {
        assertEquals(from.plus(hours(24)), LiveGuideAxis.of(from, null).until)
        assertEquals(from.plus(hours(6)), LiveGuideAxis.of(from, from.plusSeconds(600)).until)
        // Data that ended already: a window, not a negative axis.
        assertEquals(LiveGuideAxis(from, from.plus(hours(6)), from), LiveGuideAxis.of(from, from.minus(hours(3))))
    }

    /** L-4 of the review of the phone's guide: behind the last window the server answers nothing is on its way for ever. */
    @Test
    fun atTheFullReachTheEndIsNoPlaceholder() {
        // Open for five and a half hours: the axis moved on, the windows did not.
        val windows = LiveGuideWindows(from)
        val opened = from.plus(hours(5)).plusSeconds(1800)
        val axis = LiveGuideAxis.of(opened, opened.plus(hours(168)))
        val asked = windows.wanted(axis, listOf(windows.between(axis.until.minus(hours(2)), axis.until)))
        val parts = windows.parts(axis, asked.toSet())
        assertEquals(axis.until, parts.last().end)
        assertTrue("$parts", parts.last().loaded)
        assertTrue(liveGuideCells(emptyList(), parts).last().kind == LiveGuideCellKind.NoData)
    }

    // ---------- the days ----------

    @Test
    fun theDayBarHasTheDaysTheReachFallsInto() {
        val until = at("2026-12-23T22:59:00Z") // Wednesday, 23:59
        assertEquals(listOf(day("2026-12-21"), day("2026-12-22"), day("2026-12-23")), LiveGuideAxis.of(from, until).days(zurich))
        // One minute later it is Thursday.
        assertEquals(day("2026-12-24"), LiveGuideAxis.of(from, until.plusSeconds(60)).days(zurich).last())
        // The room behind the last programme gives no day of its own.
        assertEquals(1, LiveGuideAxis.of(from, at("2026-12-21T22:50:00Z")).days(zurich).size)
        assertEquals(2, LiveGuideAxis.of(from, null).days(zurich).size)
        // 24 hours from midnight on are one day.
        assertEquals(1, LiveGuideAxis.of(at("2026-12-20T23:00:00Z"), null).days(zurich).size)
    }

    @Test
    fun aDayOf23Or25HoursIsOneDay() {
        // Summer time starts on 28 March 2027 and ends on 31 October 2027.
        for ((start, last) in listOf("2027-03-26T18:00:00Z" to "2027-04-01T18:00:00Z", "2027-10-29T18:00:00Z" to "2027-11-04T18:00:00Z")) {
            val days = LiveGuideAxis.of(at(start), at(last)).days(zurich)
            assertEquals(7, days.size)
            assertEquals(days.distinct(), days)
            assertEquals(LiveGuideAxis.dayOf(at(last), zurich), days.last())
        }
    }

    // ---------- the gaps ----------

    /** Data for today and the night after it, then again from Sunday at 17:00. */
    private val hole = LiveGuideHole(at("2026-12-23T01:00:00Z"), at("2026-12-27T16:00:00Z"))
    private val morning = at("2026-12-22T08:00:00Z")
    private val holed = LiveGuideAxis.of(morning, at("2026-12-28T05:00:00Z"), listOf(hole))

    @Test
    fun aDayWithoutProgrammesIsLeftOut() {
        assertEquals(listOf(day("2026-12-22"), day("2026-12-27"), day("2026-12-28")), holed.days(zurich))
        // A programme in the evening of the 24th keeps that day.
        val evening = at("2026-12-24T19:00:00Z")
        val split = holed.copy(gaps = listOf(LiveGuideHole(hole.start, evening), LiveGuideHole(evening.plus(hours(2)), hole.end)))
        assertTrue(day("2026-12-24") in split.days(zurich))
        assertFalse(day("2026-12-25") in split.days(zurich))
        // Today and the last day stay in any case.
        assertEquals(2, holed.copy(gaps = listOf(LiveGuideHole(morning, holed.reach))).days(zurich).size)
        // The grid may stand in a day that is left out: the bar marks the one before.
        assertEquals(day("2026-12-22"), holed.shownDay(null, at("2026-12-25T12:00:00Z"), zurich))
    }

    @Test
    fun aJumpIntoAGapLeadsToWhereTheProgrammesAre() {
        assertEquals(hole.end, holed.jump(day("2026-12-27"), morning, hours(2), zurich))
        // Nothing more that day: the last hour before.
        val ends = at("2026-12-24T12:00:00Z")
        val early = holed.copy(gaps = listOf(LiveGuideHole(ends, hole.end)))
        assertEquals(ends.minus(hours(1)), early.jump(day("2026-12-24"), morning.plus(hours(8)), hours(2), zurich))
    }

    // ---------- the jump ----------

    @Test
    fun aDayKeepsTheTimeOfTheLeftEdge() {
        val axis = LiveGuideAxis.of(from, from.plus(hours(168)))
        assertEquals(at("2026-12-24T19:30:00Z"), axis.jump(day("2026-12-24"), from, hours(2), zurich))
        // From Thursday 08:15 back to Tuesday 08:15.
        assertEquals(at("2026-12-22T07:15:00Z"), axis.jump(day("2026-12-22"), at("2026-12-24T07:15:00Z"), hours(2), zurich))
        // Today at 08:15 is over: now.
        assertEquals(from, axis.jump(day("2026-12-21"), at("2026-12-24T07:15:00Z"), hours(2), zurich))
        // Behind the data: the last stretch of the axis.
        val short = LiveGuideAxis.of(from, at("2026-12-22T10:00:00Z"))
        assertEquals(short.until.minus(hours(2)), short.jump(day("2026-12-22"), from, hours(2), zurich))
        // A screen wider than the axis stays at its start.
        assertEquals(from, short.jump(day("2026-12-22"), from, hours(48), zurich))
    }

    @Test
    fun theClockTimeStaysOverAClockChange() {
        fun over(start: String, target: String) = LiveGuideAxis.of(at(start), at(start).plus(hours(168))).jump(day(target), at(start), hours(2), zurich)
        // Spring: 20:00 winter time is 20:00 summer time two days later, 47 hours on.
        assertEquals(at("2027-03-28T18:00:00Z"), over("2027-03-26T19:00:00Z", "2027-03-28"))
        // Autumn: 49 hours on.
        assertEquals(at("2027-10-31T19:00:00Z"), over("2027-10-29T18:00:00Z", "2027-10-31"))
        // 02:30 is left out in spring: as long after the change, 03:30.
        assertEquals(at("2027-03-28T01:30:00Z"), LiveGuideAxis.sameTimeOn(day("2027-03-28"), at("2027-03-27T01:30:00Z"), zurich))
        // 02:30 comes twice in autumn: the first.
        assertEquals(at("2027-10-31T00:30:00Z"), LiveGuideAxis.sameTimeOn(day("2027-10-31"), at("2027-10-30T00:30:00Z"), zurich))
        // The second 02:30 of the night on its own day stays where it is.
        assertEquals(at("2027-10-31T01:30:00Z"), LiveGuideAxis.sameTimeOn(day("2027-10-31"), at("2027-10-31T01:30:00Z"), zurich))
    }

    @Test
    fun theDayBarMarksTheDayOfTheLeftEdge() {
        val axis = LiveGuideAxis.of(from, at("2026-12-23T10:00:00Z"))
        assertEquals(day("2026-12-21"), axis.shownDay(null, from, zurich))
        assertEquals(day("2026-12-22"), axis.shownDay(null, at("2026-12-22T10:00:00Z"), zurich))
        // The day chosen stays marked where the data end before its time of day.
        assertEquals(day("2026-12-23"), axis.shownDay(day("2026-12-23"), at("2026-12-22T20:00:00Z"), zurich))
        // A day that is gone (midnight, less data): the first or the last one there is.
        assertEquals(day("2026-12-23"), axis.shownDay(day("2026-12-26"), from, zurich))
        assertEquals(day("2026-12-21"), axis.shownDay(day("2026-12-20"), from, zurich))
    }

    @Test
    fun aStepBringsItsProgrammeIntoView() {
        val axis = LiveGuideAxis.of(from, null)
        val left = from.plus(hours(2))
        fun reveal(start: Long, end: Long) = axis.reveal(from.plusSeconds(start * 60), from.plusSeconds(end * 60), left, hours(2))
        assertEquals("in view", left, reveal(150, 210))
        assertEquals("before the edge", from.plusSeconds(45 * 60), reveal(60, 120))
        assertEquals("cut at the right", from.plusSeconds(195 * 60), reveal(210, 270))
        assertEquals("longer than the grid: its beginning is enough", left, reveal(180, 600))
        assertEquals("never before now", from, reveal(-60, 30))
        assertEquals("nothing laid out", left, axis.reveal(from, from, left, Duration.ZERO))
    }

    // ---------- the windows ----------

    private val week = LiveGuideAxis.of(from, from.plus(hours(167)))
    private val windows = LiveGuideWindows(from)

    @Test
    fun onlyWhatIsInViewAndTheNextWindowIsAskedFor() {
        assertEquals(listOf(0, 1), windows.wanted(week, listOf(0..0)))
        // Two windows in view: both first, then the next.
        assertEquals(listOf(2, 3, 4), windows.wanted(week, listOf(2..3)))
        // The view and the marked cell apart: nothing in between.
        assertEquals(listOf(12, 0, 13, 1), windows.wanted(week, listOf(12..12, 0..0)))
        assertEquals(12, windows.of(from.plus(hours(72))))
        assertEquals(11..12, windows.between(from.plus(hours(71)), from.plus(hours(73))))
        assertEquals(11..11, windows.between(from.plus(hours(70)), from.plus(hours(72))))
        assertEquals(-1, windows.of(from.minusMillis(1)))
    }

    @Test
    fun noWindowBeforeNowBehindTheAxisOrBeyondTheServer() {
        val later = LiveGuideAxis.of(from.plus(hours(13)), from.plus(hours(20)))
        assertEquals(listOf(2, 3), windows.wanted(later, listOf(0..0)))
        assertEquals(listOf(3), windows.wanted(later, listOf(3..9)))
        // The server takes no start more than 168 hours ahead.
        val furthest = LiveGuideAxis.of(from, from.plus(hours(168)))
        assertEquals(28, windows.of(furthest.until))
        assertTrue(windows.wanted(furthest, listOf(28..28)).all { windows.start(it) <= from.plus(hours(168)) })
    }

    @Test
    fun theAxisFallsIntoStretchesOfOneState() {
        val axis = LiveGuideAxis.of(from.plus(hours(1)), from.plus(hours(28)))
        val parts = windows.parts(axis, setOf(0, 1, 3))
        assertEquals(
            listOf(
                LiveGuidePart(from.plus(hours(1)), from.plus(hours(12)), true),
                LiveGuidePart(from.plus(hours(12)), from.plus(hours(18)), false),
                LiveGuidePart(from.plus(hours(18)), from.plus(hours(24)), true),
                LiveGuidePart(from.plus(hours(24)), from.plus(hours(29)), false),
            ),
            parts,
        )
    }

    // ---------- the cells ----------

    private fun cells(parts: List<LiveGuidePart>, vararg programmes: LiveProgramme) = liveGuideCells(programmes.toList(), parts)

    private fun shape(cells: List<LiveGuideCell>) = cells.map { (it.programme?.title ?: it.kind.name) + " " + Duration.between(from, it.start).toMinutes() + "-" + Duration.between(from, it.end).toMinutes() }

    private val loaded = listOf(LiveGuidePart(from, from.plus(hours(6)), true))

    @Test
    fun behindTheLastProgrammeStandsNoProgrammeData() {
        val news = programme("News", "2026-12-21T19:00:00Z", "2026-12-21T20:00:00Z")
        val film = programme("Film", "2026-12-21T20:30:00Z", "2026-12-21T22:00:00Z")
        // Between two programmes «Keine Angabe», behind the last one «Keine Programmdaten».
        assertEquals(listOf("News 0-30", "Gap 30-60", "Film 60-150", "NoData 150-360"), shape(cells(loaded, news, film)))
        assertEquals(listOf("NoData 0-360"), shape(cells(loaded)))
        // A rest under a quarter of an hour is no cell; the row still finds one at that time.
        val late = programme("Spät", "2026-12-21T19:00:00Z", "2026-12-22T01:20:00Z")
        val row = LiveGuideRow(channel(1), cells(loaded, late))
        assertEquals(listOf("Spät 0-350"), shape(row.cells))
        assertEquals(0, row.cellAt(from.plusSeconds(355 * 60)))
    }

    @Test
    fun whatIsNotLoadedIsAPlaceholderAndAProgrammeOverTheEdgeIsOneCell() {
        val parts = listOf(LiveGuidePart(from, from.plus(hours(6)), true), LiveGuidePart(from.plus(hours(6)), from.plus(hours(18)), false), LiveGuidePart(from.plus(hours(18)), from.plus(hours(24)), true))
        val night = programme("Nacht", "2026-12-21T19:30:00Z", "2026-12-22T03:30:00Z") // to minute 480
        val noon = programme("Mittag", "2026-12-22T12:30:00Z", "2026-12-22T15:30:00Z") // from minute 1020
        assertEquals(listOf("Nacht 0-480", "Loading 480-1020", "Mittag 1020-1200", "NoData 1200-1440"), shape(cells(parts, night, noon)))
        assertEquals(listOf("NoData 0-360", "Loading 360-1080", "NoData 1080-1440"), shape(cells(parts)))
        assertEquals(listOf(400L to 420L, 420L to 480L, 480L to 500L), LiveGuideTimes.hours(from.plusSeconds(400 * 60), from.plusSeconds(500 * 60), from).map { (a, b) -> Duration.between(from, a).toMinutes() to Duration.between(from, b).toMinutes() })
    }

    /** C-1 of the review: only the empty cell that holds now can record; a later one, a placeholder and what is over cannot. */
    @Test
    fun onlyTheEmptyCellOfNowRecords() {
        val now = from.plusSeconds(600)
        fun cell(start: Long, end: Long, kind: LiveGuideCellKind) = LiveGuideCell(from.plusSeconds(start * 60), from.plusSeconds(end * 60), null, kind)
        assertTrue(cell(0, 360, LiveGuideCellKind.NoData).recordable(now))
        assertTrue(cell(0, 30, LiveGuideCellKind.Gap).recordable(now))
        assertFalse(cell(30, 60, LiveGuideCellKind.Gap).recordable(now))
        assertFalse(cell(4320, 4680, LiveGuideCellKind.NoData).recordable(now))
        assertFalse(cell(0, 360, LiveGuideCellKind.Loading).recordable(now))
        val later = programme("Film", "2026-12-24T20:30:00Z", "2026-12-24T22:00:00Z")
        assertTrue(LiveGuideCell(later.start.toInstant(), later.end.toInstant(), later).recordable(now))
        assertFalse(LiveGuideCell(later.start.toInstant(), later.end.toInstant(), later).recordable(later.end.toInstant()))
    }

    /** M-2 and item 9 of the third addendum: a row is made when it is read, and two answers are never compared. */
    @Test
    fun rowsAreMadeWhenReadAndComparedByIdentity() {
        val read = mutableListOf<Long>()
        fun rows() = LiveGuideRows(List(30_000) { channel(it.toLong()) }, loaded) { id ->
            read += id
            emptyList()
        }
        val one = rows()
        assertEquals(30_000, one.size)
        assertEquals(emptyList<Long>(), read)
        assertSame(one[29_000], one[29_000])
        assertEquals(listOf(29_000L), read)
        assertNotEquals(one, rows())
        assertEquals("comparing reads no row", 1, read.size)
    }
}

/** The words of the axis as the device writes them. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveGuideDaysTest {
    private val zurich = ZoneId.of("Europe/Zurich")

    @Test
    fun aDayIsWeekdayAndDateInTheOrderOfTheLanguage() {
        val day = LocalDate.parse("2026-12-23")
        assertEquals("Mi 23.12.", LiveGuideDays.weekdayAndDate(day, Locale.GERMANY))
        assertEquals("Wed 12/23", LiveGuideDays.weekdayAndDate(day, Locale.US))
        assertEquals("Mi", LiveGuideDays.weekday(day, Locale.forLanguageTag("de-CH")))
    }

    @Test
    fun theAxisNamesTheDayAtItsStartAndWhereANewOneBegins() {
        val starts = LiveGuideTimes.slots(Instant.parse("2026-12-21T22:00:00Z"), Instant.parse("2026-12-22T00:00:00Z"))
        val labels = LiveGuideDays.columns(starts, zurich, Locale.GERMANY)
        assertEquals(listOf("23:00", "23:30", "00:00", "00:30"), labels.map { it.time })
        assertEquals(listOf("Mo", null, "Di 22.12.", null), labels.map { it.day })
    }
}
