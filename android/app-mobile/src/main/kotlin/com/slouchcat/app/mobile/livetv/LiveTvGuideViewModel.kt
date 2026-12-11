package com.slouchcat.app.mobile.livetv

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideData
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideTimes
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.time.Duration
import java.time.Instant
import java.time.ZoneId

/** Where the guide stands. */
sealed interface GuideState {
    data object Closed : GuideState

    data object Loading : GuideState

    /** The rows of the channels of the list, in its order. */
    data class Ready(val rows: List<LiveGuideRow>) : GuideState

    /** No channel has programme data in the window: «Keine Programmdaten». */
    data object NoData : GuideState

    /** 404: the profile may not watch TV (any more). */
    data object NotAllowed : GuideState

    /** No answer, or another failure: «Nochmals». */
    data object Failed : GuideState
}

/** What the guide draws. */
data class LiveTvGuideUi(
    val state: GuideState = GuideState.Closed,
    /** The start of the window: the half hour of the moment it opened, on the device's clock. */
    val from: Instant = Instant.EPOCH,
    /** The end of the window: at most 24 hours after [from] (11.5). */
    val end: Instant = Instant.EPOCH,
    /** How far the programmes are loaded: the grid reaches this far. */
    val until: Instant = Instant.EPOCH,
    /** The moment of the line «jetzt». */
    val now: Instant = Instant.EPOCH,
    /** The zone of the device: every time shows on its clock. */
    val zone: ZoneId = ZoneId.systemDefault(),
    /** The row of the chosen programme. */
    val row: Int = 0,
    /** A time within the chosen programme: its description is on top. */
    val time: Instant = Instant.EPOCH,
) {
    val rows: List<LiveGuideRow> get() = (state as? GuideState.Ready)?.rows.orEmpty()

    val chosenRow: LiveGuideRow? get() = rows.getOrNull(row)

    /** The index of the chosen cell in [chosenRow]. */
    val cell: Int get() = chosenRow?.cellAt(time) ?: 0

    /** The chosen programme (or gap). */
    val chosen: LiveGuideCell? get() = chosenRow?.cells?.getOrNull(cell)

    /** The columns of half an hour that are loaded. */
    val slots: List<Instant> get() = LiveGuideTimes.slots(from, until)
}

/**
 * The programme guide of the phone (concept 31, 11.5 and 13; package 6), the TV's guide for touch:
 * opens on the channel shown at the programme running now, loads the window from the current half
 * hour in pieces of [PIECE_HOURS] hours (the next piece once the chosen programme or the right edge
 * of the grid comes near the end of what is loaded, [seen]), at most 24 hours. A tap chooses a
 * programme ([choose]), «Frühere/Spätere Sendung» go by programme ([step]). The clock and the zone
 * of the device come from [clock] and [zone]; [tick] follows the clock while the guide is open: the
 * line «jetzt» moves, and a choice on the programme that just ended goes on to the one that
 * follows. The guide shows what the server lists (rule 12).
 */
class LiveTvGuideViewModel(
    private val source: LiveGuideSource,
    private val clock: () -> Instant = Instant::now,
    private val zone: () -> ZoneId = ZoneId::systemDefault,
) : ViewModel() {
    private val state = MutableStateFlow(LiveTvGuideUi())
    val ui: StateFlow<LiveTvGuideUi> = state.asStateFlow()

    private var channels: List<LiveChannel> = emptyList()
    private var data: LiveGuideData? = null
    private var loading: Job? = null

    /** The time at the right edge of the grid on the screen. */
    private var edge: Instant = Instant.EPOCH

    /** Opens the guide on [channelId] (the channel shown) over [list], the channels of the chosen group. */
    fun open(list: List<LiveChannel>, channelId: Long?) {
        channels = list
        val now = clock()
        val zone = zone()
        val from = LiveGuideTimes.slotStart(now, zone)
        val end = from.plus(Duration.ofHours(LiveGuideTimes.MAX_HOURS.toLong()))
        data = LiveGuideData(from, from)
        edge = from
        val row = list.indexOfFirst { it.id == channelId }.coerceAtLeast(0)
        state.value = LiveTvGuideUi(GuideState.Loading, from = from, end = end, until = from, now = now, zone = zone, row = row, time = now)
        loading?.cancel()
        loading = null
        more()
    }

    fun close() {
        loading?.cancel()
        loading = null
        data = null
        state.value = LiveTvGuideUi()
    }

    /** «Nochmals»: the window again from the start. */
    fun retry() = open(channels, state.value.chosenRow?.channel?.id ?: channels.getOrNull(state.value.row)?.id)

    /** A tap on a cell: the programme of [row] at [at]; the running one by the moment «jetzt». */
    fun choose(row: Int, at: Instant) {
        state.update { ui ->
            val target = ui.rows.getOrNull(row)?.let { it.cells.getOrNull(it.cellAt(at)) } ?: return@update ui
            ui.copy(row = row, time = if (target.holds(ui.now)) ui.now else target.start)
        }
        more()
    }

    /** «Frühere Sendung» and «Spätere Sendung»: the programme before or after the chosen one. */
    fun step(delta: Int) {
        state.update { ui ->
            val row = ui.chosenRow ?: return@update ui
            val target = row.cells.getOrNull(ui.cell + delta) ?: return@update ui
            ui.copy(time = if (target.holds(ui.now)) ui.now else target.start)
        }
        more()
    }

    /** The grid was scrolled: [at] is the time at its right edge; near the end of what is loaded the next piece comes. */
    fun seen(at: Instant) {
        if (at <= edge) return
        edge = at
        if (state.value.state is GuideState.Ready || state.value.state is GuideState.NoData) more()
    }

    /** The clock went on (and the zone may have changed): the line moves; a choice on what just ended follows. */
    fun tick() {
        if (state.value.state == GuideState.Closed) return
        state.update { ui ->
            val now = clock()
            val running = ui.chosen?.holds(ui.now) == true || ui.rows.isEmpty()
            ui.copy(now = now, zone = zone(), time = if (running && ui.time < now) now else ui.time)
        }
        if (state.value.state is GuideState.Ready) more()
    }

    /** Loads the next piece of the window, unless one is on its way or the window is full. */
    private fun more() {
        if (loading?.isActive == true) return
        loading = viewModelScope.launch {
            while (true) {
                val have = data ?: break
                val ui = state.value
                if (have.until >= ui.end) break
                if (ui.state != GuideState.Loading && Duration.between(maxOf(ui.time, edge), have.until) >= AHEAD) break
                val hours = Duration.between(have.until, ui.end).toHours().coerceIn(1, PIECE_HOURS.toLong()).toInt()
                val until = have.until.plus(Duration.ofHours(hours.toLong()))
                when (val answer = source.load(have.until, hours)) {
                    is ApiResult.Ok -> {
                        val merged = (data ?: break).plus(answer.value, until)
                        data = merged
                        state.update { it.copy(state = if (merged.empty) GuideState.NoData else GuideState.Ready(merged.rows(channels)), until = merged.until) }
                    }
                    ApiResult.NotFound -> {
                        state.update { it.copy(state = GuideState.NotAllowed) }
                        break
                    }
                    // A later piece that fails leaves what is shown (the next scroll asks again); the first one says so.
                    else -> {
                        if (state.value.state == GuideState.Loading) state.update { it.copy(state = GuideState.Failed) }
                        break
                    }
                }
            }
        }
    }

    companion object {
        /** The guide loads this many hours at a time. */
        const val PIECE_HOURS = 6

        /** The next piece loads once the chosen programme or the edge of the grid is this near to the end of what is loaded. */
        val AHEAD: Duration = Duration.ofHours(3)
    }
}
