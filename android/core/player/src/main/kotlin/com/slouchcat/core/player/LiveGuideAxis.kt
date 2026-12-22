package com.slouchcat.core.player

import android.text.format.DateFormat
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.util.Locale

/*
 * The time axis of the programme guide (concept 31, 11.5; concept 32, E-M23 to E-M26), shared by
 * the phone and the TV app and the same as the web's (`guideAxis.ts`): from the running half hour
 * to the last programme the server names (`dataUntil`), the days of the day bar, where a day leads,
 * the windows the guide asks for and the cells of a row. Pure functions; [LiveGuideLoader] loads.
 */

/** A stretch of the axis in which no channel has a programme (`gaps` of the server). */
data class LiveGuideHole(val start: Instant, val end: Instant)

/**
 * The axis from [from], the running half hour, to [until]. [reach] is the start of the last
 * programme there is; without `dataUntil` it is the end of the axis. [gaps] are by start.
 */
data class LiveGuideAxis(val from: Instant, val until: Instant, val reach: Instant, val gaps: List<LiveGuideHole> = emptyList()) {
    /**
     * The days the reach falls into, in order: the entries of the day bar. A day without a programme
     * on any channel after the night ([NIGHT_ENDS]) is left out; today and the last day, on which the
     * last programme starts, are always there.
     */
    fun days(zone: ZoneId): List<LocalDate> {
        val first = dayOf(from, zone)
        val last = dayOf(reach, zone)
        return generateSequence(first) { it.plusDays(1) }.takeWhile { it <= last }.filter { it == first || it == last || !empty(it, zone) }.toList()
    }

    private fun empty(day: LocalDate, zone: ZoneId): Boolean {
        val start = day.atTime(NIGHT_ENDS).atZone(zone).toInstant()
        val end = day.plusDays(1).atStartOfDay(zone).toInstant()
        return gaps.any { it.start <= start && it.end >= end }
    }

    /** [left] as the left edge of a grid that shows [visible] at once: never before now nor beyond the end. */
    fun clamp(left: Instant, visible: Duration): Instant = left.coerceIn(from, maxOf(from, until.minus(visible)))

    /**
     * The left edge after [day] was chosen (rule 4 of E-M25): that day at the time of day the edge
     * [left] stands at; what is over leads to now, what the axis does not hold to its end. The day
     * the edge stands in already changes nothing, unless the edge stands in a gap. Where no channel has a programme at that time it
     * leads to the first one after it that day, or to the last hour before.
     */
    fun jump(day: LocalDate, left: Instant, visible: Duration, zone: ZoneId): Instant {
        val wanted = sameTimeOn(day, left, zone)
        val gap = gaps.firstOrNull { it.start <= wanted && wanted < it.end }
        val to = when {
            gap == null -> wanted
            dayOf(gap.end, zone) == day -> gap.end
            dayOf(gap.start.minusMillis(1), zone) == day -> gap.start.minus(ROOM)
            else -> wanted
        }
        return clamp(to, visible)
    }

    /**
     * The day the day bar marks: the one [chosen] last while the grid stands where it led to (the
     * last day may lie to the right of the edge), else the day of the edge [left]. Data that reach
     * less far than before may have taken the day away, and the grid may stand in a day that is left
     * out: then the last one before it.
     */
    fun shownDay(chosen: LocalDate?, left: Instant, zone: ZoneId): LocalDate {
        val day = chosen ?: dayOf(left, zone)
        val days = days(zone)
        return days.lastOrNull { it <= day } ?: days.first()
    }

    /**
     * The left edge that brings [start]..[end] into view: unchanged ([left]) while its beginning is
     * in view and either all of it fits or it fills the grid; else a quarter of an hour before it.
     */
    fun reveal(start: Instant, end: Instant, left: Instant, visible: Duration): Instant {
        if (visible <= Duration.ZERO) return left
        val begin = maxOf(start, from)
        val right = left.plus(visible)
        val cut = end > right && Duration.between(begin, end) <= visible
        return if (begin >= left && begin <= right.minus(LEAST_VIEW) && !cut) left else clamp(begin.minus(LEAST_VIEW), visible)
    }

    companion object {
        /** The end of the axis lies at least this long after the start of the last programme, so its cell can be read. */
        private val ROOM: Duration = Duration.ofHours(1)

        /** A day whose programmes end before this time is the tail of the night before. */
        private val NIGHT_ENDS: LocalTime = LocalTime.of(6, 0)

        /** A programme that begins this close to the right edge is not in view. */
        private val LEAST_VIEW: Duration = Duration.ofMinutes(15)

        /**
         * The axis from [from] to the last programme the server names ([dataUntil]): the server
         * decides how far (rule 12). Without it [LiveGuideTimes.MAX_HOURS]; one window is the least.
         */
        fun of(from: Instant, dataUntil: Instant?, gaps: List<LiveGuideHole> = emptyList()): LiveGuideAxis {
            val least = from.plus(LiveGuideWindows.LENGTH)
            if (dataUntil == null) {
                val end = from.plus(Duration.ofHours(LiveGuideTimes.MAX_HOURS.toLong()))
                return LiveGuideAxis(from, end, end.minusMillis(1))
            }
            val reach = maxOf(from, dataUntil)
            val slot = LiveGuideTimes.SLOT.toMillis()
            val slots = Math.floorDiv(Duration.between(from, reach).toMillis() + slot - 1, slot)
            return LiveGuideAxis(from, maxOf(least, from.plusMillis(slots * slot).plus(ROOM)), reach, gaps)
        }

        fun dayOf(at: Instant, zone: ZoneId): LocalDate = at.atZone(zone).toLocalDate()

        /**
         * The instant on [day] when the clock of [zone] shows what it shows at [at]: a day of 23 or
         * 25 hours keeps the clock time, not the distance. A time that comes twice (summer time ends)
         * is the first of the two; one that is left out (it starts) is as long after the change.
         */
        fun sameTimeOn(day: LocalDate, at: Instant, zone: ZoneId): Instant {
            val local = at.atZone(zone)
            return if (local.toLocalDate() == day) at else ZonedDateTime.of(day, local.toLocalTime(), zone).toInstant()
        }
    }
}

/** A stretch of the axis: loaded, or not (yet). */
data class LiveGuidePart(val start: Instant, val end: Instant, val loaded: Boolean)

/**
 * The windows of [HOURS] hours the guide asks for, counted from [base], the half hour in which it
 * opened: they stay the same while the axis moves on.
 */
data class LiveGuideWindows(val base: Instant) {
    /** The window [at] lies in; before [base] it is negative. */
    fun of(at: Instant): Int = Math.floorDiv(Duration.between(base, at).toMillis(), LENGTH.toMillis()).toInt()

    fun start(window: Int): Instant = base.plus(LENGTH.multipliedBy(window.toLong()))

    /** The windows that show [left] to [right]. */
    fun between(left: Instant, right: Instant): IntRange = of(left)..maxOf(of(left), of(right.minusMillis(1)))

    /**
     * The windows the guide asks for, the most urgent first: each of [ranges] (what is in view, the
     * window of the marked cell), then the next one after each, inside [axis] and what the server
     * answers. What lies between two ranges is not asked for.
     */
    fun wanted(axis: LiveGuideAxis, ranges: List<IntRange>): List<Int> {
        val first = of(axis.from)
        val last = last(axis)
        val shown = ranges.map { it.first.coerceIn(first, last)..it.last.coerceIn(first, last) }
        return (shown.flatten() + shown.map { it.last + 1 }).distinct().filter { it <= last }
    }

    /** The last window of [axis] the server answers. */
    private fun last(axis: LiveGuideAxis): Int = of(minOf(axis.until.minusMillis(1), axis.from.plus(FURTHEST_START)))

    /**
     * The whole [axis] in stretches of the same state: [loaded] windows, and what is missing. The
     * rest behind the last window the server answers is not on its way: it counts as loaded, with
     * nothing in it.
     */
    fun parts(axis: LiveGuideAxis, loaded: Set<Int>): List<LiveGuidePart> {
        val parts = mutableListOf<LiveGuidePart>()
        val last = last(axis)
        for (window in of(axis.from)..of(axis.until.minusMillis(1))) {
            val end = minOf(axis.until, start(window + 1))
            val there = window in loaded || window > last
            val before = parts.lastOrNull()
            if (before != null && before.loaded == there) {
                parts[parts.lastIndex] = before.copy(end = end)
            } else {
                parts += LiveGuidePart(maxOf(axis.from, start(window)), end, there)
            }
        }
        return parts
    }

    companion object {
        /** One request of the guide covers this many hours. */
        const val HOURS = 6
        val LENGTH: Duration = Duration.ofHours(HOURS.toLong())

        /** The server takes no window that starts further ahead (`getLiveGuide`, 422 beyond). */
        private val FURTHEST_START: Duration = Duration.ofDays(7)
    }
}

/** What a cell of the guide stands for. */
enum class LiveGuideCellKind {
    Programme,

    /** Nothing named between two programmes: «Keine Angabe» (13.2: nothing is made up). */
    Gap,

    /** Nothing known behind the last programme of a stretch, or in all of it: «Keine Programmdaten». */
    NoData,

    /** Not loaded (yet): a placeholder, drawn in pieces of an hour ([LiveGuideTimes.hours]). */
    Loading,
}

/** Behind the last programme a shorter rest of a stretch is no cell of its own. */
private val LEAST_REST: Duration = Duration.ofMinutes(15)

/**
 * The cells of a row over [parts], which follow each other: the [programmes] (by start, each once),
 * «Keine Angabe» before a programme, «Keine Programmdaten» behind the last one of a loaded stretch,
 * placeholders for what is not loaded. A programme that reaches into a stretch that is not loaded
 * is one whole cell. So Up and Down find a cell at their time also where a channel has data for
 * fewer days than its neighbours (M-4 of the review of the guide).
 */
fun liveGuideCells(programmes: List<LiveProgramme>, parts: List<LiveGuidePart>): List<LiveGuideCell> {
    val from = parts.firstOrNull()?.start ?: return emptyList()
    val until = parts.last().end
    val cells = mutableListOf<LiveGuideCell>()
    fun fill(start: Instant, end: Instant, follows: Boolean) {
        for (part in parts) {
            val a = maxOf(start, part.start)
            val b = minOf(end, part.end)
            if (a >= b) continue
            when {
                !part.loaded -> cells += LiveGuideCell(a, b, null, LiveGuideCellKind.Loading)
                follows && b == end -> cells += LiveGuideCell(a, b, null, LiveGuideCellKind.Gap)
                Duration.between(a, b) >= LEAST_REST -> cells += LiveGuideCell(a, b, null, LiveGuideCellKind.NoData)
            }
        }
    }
    var at = from
    for (programme in programmes) {
        val start = maxOf(programme.start.toInstant(), from)
        val end = minOf(programme.end.toInstant(), until)
        // Outside the axis, or overlapping the one before: the server cut overlaps already (13.2).
        if (end <= start || end <= at) continue
        if (start > at) fill(at, start, follows = true)
        cells += LiveGuideCell(maxOf(start, at), end, programme)
        at = end
    }
    fill(at, until, follows = false)
    return cells
}

/**
 * The rows of [channels], each made when it is read first: a group may have hundreds of channels,
 * «Alle» tens of thousands, and only those near the screen are drawn. Two lists of rows are the same
 * only when they are one object, so nobody compares whole answers while the grid scrolls.
 */
class LiveGuideRows(
    val channels: List<LiveChannel>,
    private val parts: List<LiveGuidePart>,
    private val programmes: (channelId: Long) -> List<LiveProgramme>,
) : AbstractList<LiveGuideRow>(), RandomAccess {
    private val made = HashMap<Int, LiveGuideRow>()

    override val size: Int get() = channels.size

    override fun get(index: Int): LiveGuideRow = made.getOrPut(index) {
        val channel = channels[index]
        LiveGuideRow(channel, liveGuideCells(programmes(channel.id), parts))
    }

    override fun equals(other: Any?): Boolean = this === other

    override fun hashCode(): Int = System.identityHashCode(this)
}

/** The channel of the row [index] without making the row (M-4 of the review of the phone's guide). */
fun List<LiveGuideRow>.channelAt(index: Int): LiveChannel = if (this is LiveGuideRows) channels[index] else this[index].channel

/** Its id: the key of a list that draws a few of many. */
fun List<LiveGuideRow>.channelIdAt(index: Int): Long = channelAt(index).id

/** A label of the time axis: the clock time, and the day where a new day starts. */
data class LiveGuideColumn(val at: Instant, val time: String, val day: String?)

/** The words of the axis; weekday and date come from the device, not from texts (rule 8 of E-M25). */
object LiveGuideDays {
    /** «Mi»: the short weekday. */
    fun weekday(day: LocalDate, locale: Locale): String = DateTimeFormatter.ofPattern("ccc", locale).format(day)

    /** «Mi 23.12.»: weekday and date, the date in the order of the language. */
    fun weekdayAndDate(day: LocalDate, locale: Locale): String =
        weekday(day, locale) + " " + DateTimeFormatter.ofPattern(DateFormat.getBestDateTimePattern(locale, "dM"), locale).format(day)

    /** The day of [at] when it is not the day of [today] («Mi 23.12.»), else `null`: before the times of a programme. */
    fun otherDay(at: Instant, today: Instant, zone: ZoneId, locale: Locale): String? {
        val day = LiveGuideAxis.dayOf(at, zone)
        return if (day == LiveGuideAxis.dayOf(today, zone)) null else weekdayAndDate(day, locale)
    }

    /**
     * The labels of the columns that start at [starts]. A clock change shows as it happens. The
     * first column carries the weekday, the first one of each new day weekday and date.
     */
    fun columns(starts: List<Instant>, zone: ZoneId, locale: Locale): List<LiveGuideColumn> {
        var before: LocalDate? = null
        return starts.map { at ->
            val day = LiveGuideAxis.dayOf(at, zone)
            val label = when (before) {
                null -> weekday(day, locale)
                day -> null
                else -> weekdayAndDate(day, locale)
            }
            before = day
            LiveGuideColumn(at, LiveGuideTimes.time(at, zone, locale), label)
        }
    }
}
