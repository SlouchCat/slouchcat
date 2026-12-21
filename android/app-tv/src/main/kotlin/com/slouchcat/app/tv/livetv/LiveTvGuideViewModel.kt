package com.slouchcat.app.tv.livetv

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideData
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideTimes
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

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
    /** The moment of the line «jetzt». */
    val now: Instant = Instant.EPOCH,
    /** The zone of the device: every time shows on its clock. */
    val zone: ZoneId = ZoneId.systemDefault(),
    /** The row of the cursor. */
    val row: Int = 0,
    /** The time of the cursor: Up and Down keep it, so the cursor stays at the same hour. */
    val time: Instant = Instant.EPOCH,
) {
    val rows: List<LiveGuideRow> get() = (state as? GuideState.Ready)?.rows.orEmpty()

    val focusedRow: LiveGuideRow? get() = rows.getOrNull(row)

    /** The index of the cell of the cursor in [focusedRow]. */
    val cell: Int get() = focusedRow?.cellAt(time) ?: 0

    /** The marked programme (or gap): its description is on top. */
    val focused: LiveGuideCell? get() = focusedRow?.cells?.getOrNull(cell)

    /** The columns of half an hour of the window. */
    val slots: List<Instant> get() = LiveGuideTimes.slots(from, end)
}

/**
 * The programme guide of the TV (concept 31, 11.5 and 13; package 6): opens on the channel shown at
 * the programme running now, loads the window from the current half hour in pieces of
 * [PIECE_HOURS] hours (the next piece once the cursor comes near the end of what is loaded), at
 * most 24 hours. Up and Down keep the time of the cursor, Left and Right move by programme. The
 * clock and the zone of the device come from [clock] and [zone]; [tick] follows the clock while the
 * guide is open: the line «jetzt» moves, and a cursor on the programme that just ended goes on to
 * the one that follows. The guide shows what the server lists (rule 12).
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

    /** Opens the guide on [channelId] (the channel shown) over [list], the channels of the chosen group. */
    fun open(list: List<LiveChannel>, channelId: Long?) {
        channels = list
        val now = clock()
        val zone = zone()
        val from = LiveGuideTimes.slotStart(now, zone)
        val end = from.plus(Duration.ofHours(LiveGuideTimes.MAX_HOURS.toLong()))
        data = LiveGuideData(from, from)
        val row = list.indexOfFirst { it.id == channelId }.coerceAtLeast(0)
        state.value = LiveTvGuideUi(GuideState.Loading, from = from, end = end, now = now, zone = zone, row = row, time = now)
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

    /**
     * The marks of the recordings changed (an order, a call-off; concept 32): the loaded window is
     * read again into a fresh copy that replaces the old one whole, so a programme moved meanwhile
     * does not stay at its old time; the cursor stays where it is. A piece that fails keeps what is
     * shown. A piece ahead that was on its way when this began is asked for afterwards (H-7 of the
     * review of 7c). Nothing while the guide is not shown.
     */
    fun refresh() {
        if (state.value.state !is GuideState.Ready) return
        val have = data ?: return
        loading?.cancel()
        loading = viewModelScope.launch {
            var fresh = LiveGuideData(have.from, have.from)
            while (fresh.until < have.until) {
                val hours = Duration.between(fresh.until, have.until).toHours().coerceIn(1, PIECE_HOURS.toLong()).toInt()
                val until = fresh.until.plus(Duration.ofHours(hours.toLong()))
                val answer = source.load(fresh.until, hours) as? ApiResult.Ok ?: break
                fresh = fresh.plus(answer.value, until)
            }
            if (fresh.until >= have.until && data != null) {
                data = fresh
                state.update { it.copy(state = if (fresh.empty) GuideState.NoData else GuideState.Ready(fresh.rows(channels))) }
            }
            loadAhead()
        }
    }

    /** «Nochmals»: the window again from the start. */
    fun retry() = open(channels, state.value.focusedRow?.channel?.id ?: channels.getOrNull(state.value.row)?.id)

    /** Up and Down ([delta] rows; Channel +/−: a page), the time stays. */
    fun move(delta: Int) = state.update { ui ->
        if (ui.rows.isEmpty()) ui else ui.copy(row = (ui.row + delta).coerceIn(0, ui.rows.lastIndex))
    }

    /** Left and Right: the programme before or after the marked one. */
    fun step(delta: Int) {
        state.update { ui ->
            val row = ui.focusedRow ?: return@update ui
            val target = row.cells.getOrNull(ui.cell + delta) ?: return@update ui
            ui.copy(time = if (target.holds(ui.now)) ui.now else target.start)
        }
        more()
    }

    /** Digits: the first channel with this number or after it. */
    fun jump(number: Int) = state.update { ui ->
        val index = ui.rows.indexOfFirst { it.channel.number >= number }.takeIf { it >= 0 } ?: ui.rows.lastIndex
        if (index < 0) ui else ui.copy(row = index)
    }

    /** The clock went on (and the zone may have changed): the line moves; a cursor on what just ended follows. */
    fun tick() {
        if (state.value.state == GuideState.Closed) return
        state.update { ui ->
            val now = clock()
            val running = ui.focused?.holds(ui.now) == true || ui.rows.isEmpty()
            ui.copy(now = now, zone = zone(), time = if (running && ui.time < now) now else ui.time)
        }
        if (state.value.state is GuideState.Ready) more()
    }

    /** Loads the next piece of the window, unless one is on its way or the window is full. */
    private fun more() {
        if (loading?.isActive == true) return
        loading = viewModelScope.launch { loadAhead() }
    }

    /** The pieces ahead of the cursor, one after the other, until the window is full or far enough ahead. */
    private suspend fun loadAhead() {
        while (true) {
            val have = data ?: break
            val ui = state.value
            if (have.until >= ui.end) break
            if (ui.state != GuideState.Loading && Duration.between(ui.time, have.until) >= AHEAD) break
            val hours = Duration.between(have.until, ui.end).toHours().coerceIn(1, PIECE_HOURS.toLong()).toInt()
            val until = have.until.plus(Duration.ofHours(hours.toLong()))
            when (val answer = source.load(have.until, hours)) {
                is ApiResult.Ok -> {
                    val merged = (data ?: break).plus(answer.value, until)
                    data = merged
                    state.update { it.copy(state = if (merged.empty) GuideState.NoData else GuideState.Ready(merged.rows(channels))) }
                }
                ApiResult.NotFound -> {
                    state.update { it.copy(state = GuideState.NotAllowed) }
                    break
                }
                // A later piece that fails leaves what is shown (the next move asks again); the first one says so.
                else -> {
                    if (state.value.state == GuideState.Loading) state.update { it.copy(state = GuideState.Failed) }
                    break
                }
            }
        }
    }

    companion object {
        /** The guide loads this many hours at a time. */
        const val PIECE_HOURS = 6

        /** The next piece loads once the cursor is this near to the end of what is loaded. */
        val AHEAD: Duration = Duration.ofHours(3)
    }
}
