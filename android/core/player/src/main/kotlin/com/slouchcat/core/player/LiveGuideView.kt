package com.slouchcat.core.player

import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

/**
 * Where the grid is told to stand: [left] is its left edge. A new [serial] is a new order, also to
 * the same place; it goes on over the openings of the guide, so a grid that comes back after the
 * process ended knows that its saved place belongs to an older one (L-5 of the review of the phone's guide).
 */
data class LiveGuidePlace(val left: Instant = Instant.EPOCH, val serial: Long = 0)

/**
 * What the programme guide shows and what is chosen (concept 32, E-M23 to E-M26), the same on the
 * phone and the TV: each action of the user, the clock and an answer make the next view. Pure; the
 * page keeps one, draws it, and asks [LiveGuideLoader] for [wanted].
 *
 * The chosen cell is the one of [row] that holds [time] ([LiveGuideRow.cellAt]).
 */
data class LiveGuideView(
    /** From the running half hour as far as the data reach (E-M24). */
    val axis: LiveGuideAxis = LiveGuideAxis(Instant.EPOCH, Instant.EPOCH, Instant.EPOCH),
    /** The moment of the line «jetzt». */
    val now: Instant = Instant.EPOCH,
    /** The zone of the device: every time shows on its clock. */
    val zone: ZoneId = ZoneId.systemDefault(),
    /** The left edge of the grid, and how much time it shows (zero until it is measured). */
    val left: Instant = axis.from,
    val visible: Duration = Duration.ZERO,
    /** The grid is being scrolled. */
    val moving: Boolean = false,
    /** The chosen channel and the chosen time. */
    val row: Int = 0,
    val time: Instant = now,
    /** The choice came from the user or the opening; after a day or a group it is neutral (D-2 of the web's review). */
    val picked: Boolean = true,
    /** The day chosen last, while the grid stands where it led to. */
    val chosenDay: LocalDate? = null,
    /** The day a screen reader hears after a jump; the [place] tells one jump from the next. */
    val announced: LocalDate? = null,
    val place: LiveGuidePlace = LiveGuidePlace(left),
    /** Goes up when the rows start over at [row]: the opening, another group. */
    val top: Long = 0,
) {
    /** The day at the left edge: the corner above the channels names it. */
    val edge: LocalDate get() = LiveGuideAxis.dayOf(left, zone)

    /** The day the day bar marks (E-M25). */
    val day: LocalDate get() = axis.shownDay(chosenDay ?: edge, axis.from, zone)

    /** The chosen cell in [rows]. */
    fun chosen(rows: List<LiveGuideRow>): LiveGuideCell? = rows.getOrNull(row)?.let { it.cells.getOrNull(it.cellAt(time)) }

    /** The guide opens at [now] on the channel [row], at the programme running now. The reach comes with the first answer ([follow]). */
    fun opened(now: Instant, zone: ZoneId, row: Int): LiveGuideView {
        val axis = LiveGuideAxis.of(LiveGuideTimes.slotStart(now, zone), null)
        val serial = maxOf(now.toEpochMilli(), place.serial + 1)
        return LiveGuideView(axis, now, zone, row = row, place = LiveGuidePlace(axis.from, serial), top = maxOf(serial, top + 1))
    }

    /** The cell of [row] at [at]: the running one by the moment «jetzt», another by its start or what is in view of it. */
    fun choose(rows: List<LiveGuideRow>, row: Int, at: Instant): LiveGuideView {
        val cell = rows.getOrNull(row)?.let { it.cells.getOrNull(it.cellAt(at)) } ?: return this
        return toRow(rows, row).copy(time = timeOf(cell))
    }

    /**
     * The channel of [row], or the nearest one there is; the time stays, so the chosen cell is what
     * runs there at that time. The rule for every way to another channel (K-2 of the second review
     * of the phone's guide): [choose] on it, [move] and [number].
     */
    fun toRow(rows: List<LiveGuideRow>, row: Int): LiveGuideView =
        if (rows.isEmpty()) this else copy(row = row.coerceIn(rows.indices), picked = true)

    /** Up and Down ([delta] −1 and +1), or a page of channels; it ends at the first and the last one. */
    fun move(rows: List<LiveGuideRow>, delta: Int): LiveGuideView = toRow(rows, row + delta)

    /** Digits: the first channel with [number] or a higher one, else the last. */
    fun number(rows: List<LiveGuideRow>, number: Int): LiveGuideView =
        toRow(rows, rows.indices.firstOrNull { rows.channelAt(it).number >= number } ?: rows.lastIndex)

    /** The time that stands for [cell]: now where it runs, else its start, or what is in view of it. */
    fun timeOf(cell: LiveGuideCell): Instant = when {
        cell.holds(now) -> now
        cell.holds(left) -> left
        else -> cell.start
    }

    /**
     * The programme before ([delta] −1) or after (+1) the chosen one, brought into view. What is on
     * its way holds the step up: the choice stays until it is there, so no programme is passed over,
     * also with a key held down (M-3 of the review of the phone's guide). Back out of what it waits
     * for is free (K-1 of the second one). A window that [failed] is passed, to the edge of the next one.
     */
    fun step(rows: List<LiveGuideRow>, delta: Int, windows: LiveGuideWindows, failed: Set<Int>): LiveGuideView {
        val cells = rows.getOrNull(row)?.cells ?: return this
        val index = rows[row].cellAt(time)
        val cell = cells.getOrNull(index) ?: return this
        // At the near edge of what is not loaded nothing unknown lies on the way out.
        val out = if (delta > 0) time >= cell.end.minusMillis(1) else time <= cell.start
        if (cell.kind == LiveGuideCellKind.Loading && !out) {
            val window = windows.of(time)
            val edge = windows.start(if (delta > 0) window + 1 else window)
            // Two windows in one stretch: over the edge between them nothing is passed over either.
            val atEdge = if (delta > 0) time >= edge.minusMillis(1) else time <= edge
            if (window !in failed && !atEdge) return this
            // Inside of the same stretch: the next window, forward its start, back its end.
            if (delta > 0 && edge < cell.end) return shown(edge, minOf(cell.end, windows.start(window + 2)), edge)
            if (delta < 0 && edge > cell.start) return back(maxOf(cell.start, windows.start(window - 1)), edge)
        }
        val target = cells.getOrNull(index + delta) ?: return this
        if (target.kind == LiveGuideCellKind.Loading) {
            val window = windows.of(if (delta > 0) target.start else target.end.minusMillis(1))
            // Back into what is not loaded: its end, where the programme before the chosen one will be.
            if (delta < 0) return back(maxOf(target.start, windows.start(window)), target.end)
            return shown(target.start, minOf(target.end, windows.start(window + 1)), target.start)
        }
        return shown(target.start, target.end, if (target.holds(now)) now else target.start)
    }

    /** Whether [step] leads anywhere: the buttons «Frühere» and «Spätere Sendung» are on. */
    fun canStep(rows: List<LiveGuideRow>, delta: Int, windows: LiveGuideWindows, failed: Set<Int>): Boolean = step(rows, delta, windows, failed) != this

    private fun back(start: Instant, end: Instant) = shown(maxOf(start, end.minus(LiveGuideTimes.SLOT)), end, end.minusMillis(1))

    /** The choice at [time], with [start]..[end] in view. */
    private fun shown(start: Instant, end: Instant, time: Instant): LiveGuideView {
        val to = axis.reveal(start, end, left, visible)
        val next = copy(time = time, picked = true)
        return if (to == left) next else next.placed(to)
    }

    /**
     * The day bar (E-M25): [day] at the time of day of the left edge; `null` is «Jetzt». The choice
     * is what the same channel shows at the left edge, at the start of the axis the running programme.
     */
    fun day(day: LocalDate?): LiveGuideView {
        val to = if (day == null) axis.from else axis.jump(day, left, visible, zone)
        return placed(to).copy(
            time = if (to == axis.from) maxOf(now, to) else to,
            picked = false,
            chosenDay = day,
            announced = day ?: LiveGuideAxis.dayOf(axis.from, zone),
        )
    }

    /** Another group (E-M23): its first channel at the same day and time; a choice out of view gives way to the left edge. */
    fun group(): LiveGuideView {
        val inView = time >= left && time < left.plus(visible)
        return copy(row = 0, time = if (inView) time else left, picked = false, top = top + 1)
    }

    /**
     * The grid shows [from] to [until] and has followed the order [serial]; what it reports before
     * that is of a place it is about to leave. [moving]: it is still on its way.
     */
    fun seen(from: Instant, until: Instant, serial: Long, moving: Boolean = false): LiveGuideView {
        if (serial != place.serial) return this
        val there = Duration.between(place.left, from).abs() < Duration.ofMinutes(1)
        return copy(left = from, visible = Duration.between(from, until), moving = moving, chosenDay = chosenDay.takeIf { there })
    }

    /** The clock went on (and the zone may have changed): a choice in [rows] on what ran until now follows it. */
    fun tick(now: Instant, zone: ZoneId, rows: List<LiveGuideRow>): LiveGuideView {
        val running = rows.isEmpty() || chosen(rows)?.holds(this.now) == true
        return copy(now = now, zone = zone, time = if (running && time < now) now else time)
    }

    /**
     * The axis of this moment, as far as the data reach ([dataUntil] and [gaps] of the newest answer). Its start
     * goes on under a grid that stands there; anywhere else the grid stays.
     */
    fun follow(dataUntil: Instant?, gaps: List<LiveGuideHole> = emptyList()): LiveGuideView {
        val axis = LiveGuideAxis.of(LiveGuideTimes.slotStart(now, zone), dataUntil, gaps)
        return copy(axis = axis, left = maxOf(left, axis.from), time = maxOf(time, axis.from))
    }

    /** The windows in view. */
    fun shown(windows: LiveGuideWindows): IntRange = windows.between(left, left.plus(visible))

    /** The windows to load, the most urgent first: those in view, the one of the choice, and the next after each. */
    fun wanted(windows: LiveGuideWindows): List<Int> {
        val mark = windows.of(time)
        return windows.wanted(axis, listOf(shown(windows), mark..mark))
    }

    /** The grid is told to stand at [to]. */
    private fun placed(to: Instant) = copy(left = to, moving = false, place = LiveGuidePlace(to, place.serial + 1), chosenDay = null, announced = null)
}
