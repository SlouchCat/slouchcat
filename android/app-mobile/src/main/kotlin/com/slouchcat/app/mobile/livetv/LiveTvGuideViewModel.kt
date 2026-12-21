package com.slouchcat.app.mobile.livetv

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.player.LiveGuideAxis
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideLoad
import com.slouchcat.core.player.LiveGuideLoader
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideRows
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.LiveGuideWindows
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

/** Where the guide stands. */
sealed interface GuideState {
    data object Closed : GuideState

    /** The rows of the channels of the chosen group, in its order; what is not loaded (yet) is a placeholder. */
    data class Ready(val rows: List<LiveGuideRow>) : GuideState

    /** No channel has programme data: «Keine Programmdaten». */
    data object NoData : GuideState

    /** 404: the profile may not watch TV (any more). */
    data object NotAllowed : GuideState

    /** No first answer: «Nochmals». */
    data object Failed : GuideState
}

/** Where the grid is told to stand: [left] is its left edge. A new [serial] is a new order, also to the same place. */
data class LiveTvGuidePlace(val left: Instant = Instant.EPOCH, val serial: Int = 0)

/** What the guide draws. */
data class LiveTvGuideUi(
    val state: GuideState = GuideState.Closed,
    /** From the running half hour as far as the data reach (E-M24). */
    val axis: LiveGuideAxis = LiveGuideAxis(Instant.EPOCH, Instant.EPOCH, Instant.EPOCH),
    /** The moment of the line «jetzt». */
    val now: Instant = Instant.EPOCH,
    /** The zone of the device: every time shows on its clock. */
    val zone: ZoneId = ZoneId.systemDefault(),
    /** The chosen channel. */
    val row: Int = 0,
    /** The chosen time: the chosen cell is the one of [row] that holds it. */
    val time: Instant = Instant.EPOCH,
    /** The choice came from a tap, a step or the opening; after a day or a group its frame is neutral (D-2 of the web's review). */
    val picked: Boolean = true,
    /** The day at the left edge of the grid; the corner above the channels names it. */
    val edge: LocalDate = LiveGuideAxis.dayOf(time, zone),
    /** The day chosen last, while the grid stands where it led to. */
    val chosenDay: LocalDate? = null,
    val place: LiveTvGuidePlace = LiveTvGuidePlace(axis.from),
    /** Goes up when the rows start over at the top (another group). */
    val top: Int = 0,
    /** A wanted part of the grid did not load: «Nochmals» beside what is there. */
    val failed: Boolean = false,
    /** The day a screen reader hears after a jump. */
    val announced: LocalDate? = null,
) {
    val rows: List<LiveGuideRow> get() = (state as? GuideState.Ready)?.rows.orEmpty()

    /** The days of the day bar, and the one it marks (E-M25). */
    val days: List<LocalDate> get() = axis.days(zone)
    val day: LocalDate get() = axis.shownDay(chosenDay ?: edge, axis.from, zone)

    /** The chosen channel's row. */
    val chosenRow: LiveGuideRow? get() = rows.getOrNull(row)

    /** The index of the chosen cell in [chosenRow]. */
    val cell: Int get() = chosenRow?.cellAt(time) ?: 0

    /** The chosen programme (or what stands in its place). */
    val chosen: LiveGuideCell? get() = chosenRow?.cells?.getOrNull(cell)
}

/**
 * The programme guide of the phone (concept 31, 11.5 and 13; package 6), the TV's guide for touch:
 * opens on the channel shown at the programme running now. Its axis goes from the running half hour
 * as far as the server has data, at most a week (concept 32, E-M24); [LiveGuideLoader] brings the
 * windows in view ([seen]) and of the choice, and the next one. A tap chooses a programme
 * ([choose]), «Frühere/Spätere Sendung» go by programme ([step]), the day bar leads to «Jetzt» or
 * the same time of another day ([day], E-M25), another group keeps day and time ([group], E-M23).
 * The clock and the zone of the device come from [clock] and [zone]; [tick] follows the clock while
 * the guide is open: the line «jetzt» and the start of the axis move, and a choice on the programme
 * that just ended goes on to the one that follows. The guide shows what the server lists (rule 12).
 */
class LiveTvGuideViewModel(
    source: LiveGuideSource,
    private val clock: () -> Instant = Instant::now,
    private val zone: () -> ZoneId = ZoneId::systemDefault,
) : ViewModel() {
    private val state = MutableStateFlow(LiveTvGuideUi())
    val ui: StateFlow<LiveTvGuideUi> = state.asStateFlow()

    private val loader = LiveGuideLoader(viewModelScope, source)
    private var channels: List<LiveChannel> = emptyList()
    private var group: LiveTvGroup = LiveTvGroup.All
    private var windows = LiveGuideWindows(Instant.EPOCH)

    /** The grid on the screen: its left edge, and how much time it shows. */
    private var left: Instant = Instant.EPOCH
    private var visible: Duration = Duration.ZERO

    /** What the rows were made of; they are made again only when it changed. */
    private var made: Triple<LiveGuideLoad, LiveGuideAxis, List<LiveChannel>>? = null

    init {
        viewModelScope.launch { loader.load.collect { refreshed() } }
    }

    /** Opens the guide on [channelId] (the channel shown) over [list], the channels of [group]. */
    fun open(list: List<LiveChannel>, channelId: Long?, group: LiveTvGroup = LiveTvGroup.All) {
        channels = list
        this.group = group
        val now = clock()
        val zone = zone()
        val from = LiveGuideTimes.slotStart(now, zone)
        windows = LiveGuideWindows(from)
        left = from
        made = null
        loader.open(windows)
        val axis = LiveGuideAxis.of(from, null)
        val before = state.value
        state.value = LiveTvGuideUi(
            GuideState.Ready(rows(axis)),
            axis,
            now,
            zone,
            row = list.indexOfFirst { it.id == channelId }.coerceAtLeast(0),
            time = now,
            place = LiveTvGuidePlace(from, before.place.serial + 1),
            top = before.top,
        )
        want()
    }

    fun close() {
        loader.close()
        made = null
        state.value = LiveTvGuideUi(place = state.value.place, top = state.value.top)
    }

    /** «Nochmals»: only what did not load; without a first answer the guide from the start. */
    fun retry() {
        val ui = state.value
        if (ui.state is GuideState.Ready) loader.retry() else open(channels, channels.getOrNull(ui.row)?.id, group)
    }

    /** A recording was ordered or called off: the marks of what is in view are read again. */
    fun refresh() = loader.refresh()

    /** The group of the list changed: its channels from the first one on, at the same day and time (E-M23). */
    fun group(choice: LiveTvGroup, list: List<LiveChannel>) {
        val ui = state.value
        if (ui.state == GuideState.Closed || choice == group) return
        group = choice
        channels = list
        val inView = ui.time >= left && ui.time < left.plus(visible)
        state.value = ui.copy(
            state = if (ui.state is GuideState.Ready) GuideState.Ready(rows(ui.axis)) else ui.state,
            row = 0,
            time = if (inView) ui.time else left,
            picked = false,
            top = ui.top + 1,
        )
        want()
    }

    /** A tap on a cell: the programme of [row] at [at]; the running one by the moment «jetzt». */
    fun choose(row: Int, at: Instant) {
        val ui = state.value
        val target = ui.rows.getOrNull(row)?.let { it.cells.getOrNull(it.cellAt(at)) } ?: return
        state.value = ui.copy(row = row, time = timeOf(target, ui), picked = true)
        want()
    }

    /** «Frühere Sendung» and «Spätere Sendung»: the programme before or after the chosen one, brought into view. */
    fun step(delta: Int) {
        val ui = state.value
        val target = ui.chosenRow?.cells?.getOrNull(ui.cell + delta) ?: return
        // Back into what is not loaded: its end, where the programme before the chosen one will be.
        val end = delta < 0 && target.kind == LiveGuideCellKind.Loading
        val start = if (end) maxOf(target.start, target.end.minus(LiveGuideTimes.SLOT)) else target.start
        val to = ui.axis.reveal(start, target.end, left, visible)
        val next = ui.copy(time = if (target.holds(ui.now)) ui.now else if (end) target.end.minusMillis(1) else target.start, picked = true)
        state.value = if (to == left) next else next.placed(to)
        want()
    }

    /** The day bar (E-M25): [day] at the time of day of the left edge; `null` is «Jetzt», the programme running now. */
    fun day(day: LocalDate?) {
        val ui = state.value
        val to = if (day == null) ui.axis.from else ui.axis.jump(day, left, visible, ui.zone)
        state.value = ui.copy(
            // The first programme in view of the same channel; at the start of the axis the running one.
            time = if (to == ui.axis.from) maxOf(ui.now, to) else to,
            picked = false,
            announced = day ?: LiveGuideAxis.dayOf(ui.axis.from, ui.zone),
        ).placed(to).copy(chosenDay = day)
        want()
    }

    /**
     * The grid shows [from] to [until] and has followed the order [place]; what it reports before that
     * is of a place it is about to leave.
     */
    fun seen(from: Instant, until: Instant, place: Int) {
        val ui = state.value
        if (ui.state == GuideState.Closed || place != ui.place.serial) return
        left = from
        visible = Duration.between(from, until)
        val edge = LiveGuideAxis.dayOf(from, ui.zone)
        val there = Duration.between(ui.place.left, from).abs() < Duration.ofMinutes(1)
        val chosenDay = ui.chosenDay.takeIf { there }
        if (edge != ui.edge || chosenDay != ui.chosenDay) state.value = ui.copy(edge = edge, chosenDay = chosenDay)
        want(settle = true)
    }

    /** The clock went on (and the zone may have changed): the line and the axis move; a choice on what just ended follows. */
    fun tick() {
        val before = state.value
        if (before.state == GuideState.Closed) return
        val now = clock()
        val running = before.chosen?.holds(before.now) == true || before.rows.isEmpty()
        state.value = before.copy(now = now, zone = zone(), time = if (running && before.time < now) now else before.time)
        refreshed()
    }

    /** What the loader has now, on the axis of this moment. */
    private fun refreshed() {
        val ui = state.value
        if (ui.state == GuideState.Closed) return
        val load = loader.load.value
        val axis = LiveGuideAxis.of(LiveGuideTimes.slotStart(ui.now, ui.zone), load.dataUntil)
        // The start of the axis goes on under a grid that stands there; anywhere else it stays.
        left = maxOf(left, axis.from)
        val next = when {
            load.notAllowed -> GuideState.NotAllowed
            !load.answered && load.failed.isNotEmpty() -> GuideState.Failed
            load.empty -> GuideState.NoData
            else -> GuideState.Ready(rows(axis))
        }
        state.value = ui.copy(
            state = next,
            axis = axis,
            time = maxOf(ui.time, axis.from),
            edge = LiveGuideAxis.dayOf(left, ui.zone),
            failed = load.answered && load.failed.isNotEmpty(),
        )
        want(settle = true)
    }

    private fun rows(axis: LiveGuideAxis): LiveGuideRows {
        val load = loader.load.value
        val old = made
        val shown = (state.value.state as? GuideState.Ready)?.rows as? LiveGuideRows
        if (old != null && shown != null && old.first === load && old.second == axis && old.third === channels) return shown
        made = Triple(load, axis, channels)
        return load.rows(channels, axis, windows)
    }

    private fun LiveTvGuideUi.placed(to: Instant): LiveTvGuideUi {
        left = to
        return copy(place = LiveTvGuidePlace(to, place.serial + 1), edge = LiveGuideAxis.dayOf(to, zone), chosenDay = null)
    }

    /** The time that stands for [cell]: now where it runs, else its start, or what is in view of it. */
    private fun timeOf(cell: LiveGuideCell, ui: LiveTvGuideUi): Instant = when {
        cell.holds(ui.now) -> ui.now
        cell.holds(left) -> left
        else -> cell.start
    }

    /** The windows in view, and the one of the choice; [settle]: they come from a scroll. */
    private fun want(settle: Boolean = false) {
        val ui = state.value
        if (ui.state == GuideState.Closed) return
        val mark = windows.of(ui.time)
        loader.want(windows.wanted(ui.axis, listOf(windows.between(left, left.plus(visible)), mark..mark)), settle)
    }
}
