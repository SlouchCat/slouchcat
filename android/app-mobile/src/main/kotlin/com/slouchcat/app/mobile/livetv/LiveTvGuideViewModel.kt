package com.slouchcat.app.mobile.livetv

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.player.LiveGuideAxis
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideLoad
import com.slouchcat.core.player.LiveGuideLoader
import com.slouchcat.core.player.LiveGuidePlace
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideRows
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideView
import com.slouchcat.core.player.LiveGuideWindows
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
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

/** What the guide draws: the parts of [LiveGuideView] it needs, without the left edge a scroll moves. */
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
    val place: LiveGuidePlace = LiveGuidePlace(axis.from),
    /** Goes up when the rows start over at the choice (the opening, another group). */
    val top: Long = 0,
    /** A part in view did not load: «Nochmals» beside what is there. */
    val failed: Boolean = false,
    /** The day a screen reader hears after a jump. */
    val announced: LocalDate? = null,
    /** «Frühere Sendung» and «Spätere Sendung» lead somewhere ([LiveGuideView.canStep]). */
    val earlier: Boolean = false,
    val later: Boolean = false,
    /** The windows of [axis] that did not load. */
    val windows: LiveGuideWindows = LiveGuideWindows(axis.from),
    val lost: Set<Int> = emptySet(),
) {
    val rows: List<LiveGuideRow> get() = (state as? GuideState.Ready)?.rows.orEmpty()

    /** The days of the day bar, and the one it marks (E-M25). */
    val days: List<LocalDate> get() = axis.days(zone)
    val day: LocalDate get() = axis.shownDay(chosenDay ?: edge, axis.from, zone)

    /** Where what did not load begins between [from] and [until]: nothing is on its way there (N-1 of the design review). */
    fun lostAt(from: Instant, until: Instant): Instant? =
        if (lost.isEmpty()) null else windows.between(from, until).firstOrNull { it in lost }?.let { maxOf(from, windows.start(it)) }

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
 * that just ended goes on to the one that follows. The rules of all that are [LiveGuideView]'s, the
 * same as the TV's. The guide shows what the server lists (rule 12).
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
        show(LiveGuideView(place = view.place, top = view.top), GuideState.Closed)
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
        show(view.group(), if (ui.state is GuideState.Ready) GuideState.Ready(rows(view.axis)) else ui.state)
        want()
    }

    /** A tap on a cell: the programme of [row] at [at]; the running one by the moment «jetzt». */
    fun choose(row: Int, at: Instant) = go(view.choose(state.value.rows, row, at))

    /** «Frühere Sendung» and «Spätere Sendung»: the programme before or after the chosen one, brought into view. */
    fun step(delta: Int) = go(view.step(state.value.rows, delta, windows, loader.load.value.failed))

    /** The day bar (E-M25): [day] at the time of day of the left edge; `null` is «Jetzt», the programme running now. */
    fun day(day: LocalDate?) = go(view.day(day))

    /** The grid shows [from] to [until] and has followed the order [place]; [moving]: it is being scrolled. */
    fun seen(from: Instant, until: Instant, place: Long, moving: Boolean = false) {
        if (state.value.state == GuideState.Closed || place != view.place.serial) return
        show(view.seen(from, until, place, moving))
        want(settle = true)
    }

    /** The clock went on (and the zone may have changed): the line and the axis move; a choice on what just ended follows. */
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

    private fun go(next: LiveGuideView) {
        if (state.value.state == GuideState.Closed) return
        show(next)
        want()
    }

    /** A scroll that changes nothing the guide draws makes no new state. */
    private fun show(next: LiveGuideView, to: GuideState = state.value.state) {
        view = next
        val load = loader.load.value
        val rows = (to as? GuideState.Ready)?.rows.orEmpty()
        state.value = LiveTvGuideUi(
            to,
            next.axis,
            next.now,
            next.zone,
            next.row,
            next.time,
            next.picked,
            next.edge,
            next.chosenDay,
            next.place,
            next.top,
            failed = load.failedIn(next.shown(windows)),
            next.announced,
            earlier = next.canStep(rows, -1, windows, load.failed),
            later = next.canStep(rows, 1, windows, load.failed),
            windows,
            load.failed,
        )
    }

    /** The windows in view, and the one of the choice; [settle]: they come from a scroll. */
    private fun want(settle: Boolean = false) {
        if (state.value.state != GuideState.Closed) loader.want(view.wanted(windows), settle, view.moving)
    }
}
