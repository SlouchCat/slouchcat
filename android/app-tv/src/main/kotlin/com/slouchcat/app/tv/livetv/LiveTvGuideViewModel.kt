package com.slouchcat.app.tv.livetv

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
import com.slouchcat.core.player.LiveGuideView
import com.slouchcat.core.player.LiveGuideWindows
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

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

/** What the guide draws: the parts of [LiveGuideView] it needs. */
data class LiveTvGuideUi(
    val state: GuideState = GuideState.Closed,
    /** From the running half hour as far as the data reach (E-M24). */
    val axis: LiveGuideAxis = LiveGuideAxis(Instant.EPOCH, Instant.EPOCH, Instant.EPOCH),
    /** The moment of the line «jetzt». */
    val now: Instant = Instant.EPOCH,
    /** The zone of the device: every time shows on its clock. */
    val zone: ZoneId = ZoneId.systemDefault(),
    /** The left edge of the grid; it shows [LiveTvGuideViewModel.VISIBLE] from here. */
    val left: Instant = Instant.EPOCH,
    /** The row of the cursor. */
    val row: Int = 0,
    /** The time of the cursor: Up and Down keep it, so the cursor stays at the same hour. */
    val time: Instant = Instant.EPOCH,
    /** The day the day bar marks (E-M25). */
    val day: LocalDate = LiveGuideAxis.dayOf(time, zone),
    /** The day a screen reader hears after a jump, and the number of the jump: the same day twice is said twice. */
    val announced: LocalDate? = null,
    val jump: Long = 0,
    /** Goes up when the grid starts anew from the row of the cursor: opened, another group. */
    val top: Long = 0,
    /** A part in view did not load: «Nochmals» below what is there. */
    val failed: Boolean = false,
    /** The windows of [axis] that did not load. */
    val windows: LiveGuideWindows = LiveGuideWindows(axis.from),
    val lost: Set<Int> = emptySet(),
) {
    val rows: List<LiveGuideRow> get() = (state as? GuideState.Ready)?.rows.orEmpty()

    /** The right edge of the grid. */
    val right: Instant get() = left.plus(LiveTvGuideViewModel.VISIBLE)

    /** The day at the left edge: the corner above the channels names it. */
    val edge: LocalDate get() = LiveGuideAxis.dayOf(left, zone)

    /** The days of the day bar, as far as the data reach. */
    val days: List<LocalDate> get() = axis.days(zone)

    /** Whether some of [from] to [until] did not load: nothing is on its way there, so it does not say «Wird geladen …». */
    fun lostIn(from: Instant, until: Instant): Boolean = lost.isNotEmpty() && windows.between(from, until).any { it in lost }

    /** The cursor stands on what did not load. */
    val lostHere: Boolean get() = focused?.kind == LiveGuideCellKind.Loading && lostIn(time, time.plusMillis(1))

    val focusedRow: LiveGuideRow? get() = rows.getOrNull(row)

    /** The index of the cell of the cursor in [focusedRow]. */
    val cell: Int get() = focusedRow?.cellAt(time) ?: 0

    /** The marked programme (or what stands in its place): its description is on top. */
    val focused: LiveGuideCell? get() = focusedRow?.cells?.getOrNull(cell)
}

/**
 * The programme guide of the TV (concept 31, 11.5 and 13; concept 32, E-M23 to E-M26): opens on the
 * channel shown at the programme running now. Its axis goes from the running half hour as far as the
 * server has data, at most a week; [LiveGuideLoader] brings the windows in view and of the cursor,
 * and the next one. Up and Down keep the time of the cursor, Left and Right move by programme, a key
 * held down asks for a part only once it rests; the day bar leads to «Jetzt» or the same time of
 * another day ([day]), another group keeps day and time ([group]). The clock and the zone of the
 * device come from [clock] and [zone]; [tick] follows the clock while the guide is open. The rules of
 * all that are [LiveGuideView]'s, the same as the phone's; nobody scrolls the grid of the TV, so it
 * stands where the view says at once. The guide shows what the server lists (rule 12).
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
    private var view = LiveGuideView()

    /** What the rows were made of; they are made again only when it changed. */
    private var made: Triple<LiveGuideLoad, LiveGuideAxis, List<LiveChannel>>? = null

    init {
        viewModelScope.launch { loader.load.collect { refreshed() } }
    }

    /** Opens the guide on [channelId] (the channel shown) over [list], the channels of [group]. */
    fun open(list: List<LiveChannel>, channelId: Long?, group: LiveTvGroup = LiveTvGroup.All) {
        channels = list
        this.group = group
        made = null
        val next = view.opened(clock(), zone(), row = list.indexOfFirst { it.id == channelId }.coerceAtLeast(0))
        windows = LiveGuideWindows(next.axis.from)
        loader.open(windows)
        show(next, GuideState.Ready(rows(next.axis)))
        want()
    }

    fun close() {
        loader.close()
        made = null
        show(LiveGuideView(place = view.place), GuideState.Closed)
    }

    /** «Nochmals»: only what did not load; without a first answer the guide from the start. */
    fun retry() {
        val ui = state.value
        if (ui.state is GuideState.Ready) loader.retry() else open(channels, channels.getOrNull(ui.row)?.id, group)
    }

    /**
     * The marks of the recordings changed (an order, a call-off; concept 32): what is in view is read
     * again; what is shown stays until the answer comes, also when it does not (H-7 of the review of 7c).
     */
    fun refresh() = loader.refresh()

    /** Another group: its channels [list] from the first one on, at the same day and time (E-M23). */
    fun group(choice: LiveTvGroup, list: List<LiveChannel>) {
        val ui = state.value
        if (ui.state == GuideState.Closed || choice == group) return
        group = choice
        channels = list
        show(view.group(), if (ui.state is GuideState.Ready) GuideState.Ready(rows(view.axis)) else ui.state)
        want()
    }

    /** Up and Down ([delta] rows; Channel +/−: a page), the time stays. */
    fun move(delta: Int) = go(view.move(state.value.rows, delta))

    /** Digits: the first channel with this number or after it. */
    fun jump(number: Int) = go(view.number(state.value.rows, number))

    /** Left and Right: the programme before or after the marked one; [held]: the key repeats. */
    fun step(delta: Int, held: Boolean = false) {
        val rows = state.value.rows
        val next = view.step(rows, delta, windows, loader.load.value.failed)
        // What it waits for says «Wird geladen …»: an hour of it stands in view, so the words fit.
        val waits = delta > 0 && next.chosen(rows)?.kind == LiveGuideCellKind.Loading
        go(if (waits) next.copy(left = next.axis.reveal(next.time, next.time.plus(HOUR), next.left, VISIBLE)) else next, settle = held)
    }

    /** The day bar (E-M25): [day] at the time of day of the left edge; `null` is «Jetzt», the programme running now. */
    fun day(day: LocalDate?) = go(view.day(day))

    /** The clock went on (and the zone may have changed): the line and the axis move; a cursor on what just ended follows. */
    fun tick() {
        val ui = state.value
        if (ui.state == GuideState.Closed) return
        view = view.tick(clock(), zone(), ui.rows)
        refreshed()
    }

    /** What the loader has now, on the axis of this moment. */
    private fun refreshed() {
        if (state.value.state == GuideState.Closed) return
        val load = loader.load.value
        val next = view.follow(load.dataUntil, load.gaps)
        show(
            next,
            when {
                load.notAllowed -> GuideState.NotAllowed
                !load.answered && load.failed.isNotEmpty() -> GuideState.Failed
                load.empty -> GuideState.NoData
                else -> GuideState.Ready(rows(next.axis))
            },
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

    private fun go(next: LiveGuideView, settle: Boolean = false) {
        if (state.value.state !is GuideState.Ready) return
        show(next)
        want(settle)
    }

    /**
     * The left edge on a half hour of the axis, so a time always stands above it (T-3 of the design
     * review; the phone's grid is scrolled by hand and stands anywhere). It goes back to the half hour before; where that
     * would cut the end of the marked programme, which was in view, forward to the next, if the programme begins after it.
     */
    private fun halfHour(next: LiveGuideView, left: Instant, rows: List<LiveGuideRow>): Instant {
        val slot = LiveGuideTimes.SLOT
        val before = next.axis.from.plus(slot.multipliedBy(Duration.between(next.axis.from, left).toMinutes() / slot.toMinutes()))
        val cell = next.chosen(rows)
        if (before == left || cell == null) return before
        val after = before.plus(slot)
        return if (cell.end > before.plus(VISIBLE) && cell.end <= left.plus(VISIBLE) && cell.start >= after) after else before
    }

    /** The grid stands where [next] says, inside the axis on a half hour, and says so at once: nobody else moves it. */
    private fun show(next: LiveGuideView, to: GuideState = state.value.state) {
        val asked = next.axis.clamp(next.left, VISIBLE)
        val left = halfHour(next, asked, (to as? GuideState.Ready)?.rows.orEmpty())
        // It stands where it was told to: the day chosen stays the marked one.
        val placed = if (next.place.left == asked) next.copy(place = next.place.copy(left = left)) else next
        view = placed.seen(left, left.plus(VISIBLE), next.place.serial)
        val load = loader.load.value
        state.value = LiveTvGuideUi(
            to,
            view.axis,
            view.now,
            view.zone,
            view.left,
            view.row,
            view.time,
            view.day,
            view.announced,
            view.place.serial,
            view.top,
            failed = load.failedIn(view.shown(windows)),
            windows,
            load.failed,
        )
    }

    /** The windows in view, and the one of the cursor; [settle]: they load once the movement rests. */
    private fun want(settle: Boolean = false) {
        if (state.value.state != GuideState.Closed) loader.want(view.wanted(windows), settle)
    }

    companion object {
        /** The guide shows this many half hours at once. */
        const val VISIBLE_SLOTS = 4

        /** The time the grid shows at once. */
        val VISIBLE: Duration = LiveGuideTimes.SLOT.multipliedBy(VISIBLE_SLOTS.toLong())

        private val HOUR: Duration = Duration.ofHours(1)
    }
}
