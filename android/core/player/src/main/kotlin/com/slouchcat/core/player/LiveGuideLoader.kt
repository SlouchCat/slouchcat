package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveProgramme
import java.time.Instant
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/**
 * What [LiveGuideLoader] has of the guide. Not a data class on purpose: an answer carries every
 * channel, and nobody compares whole answers.
 */
class LiveGuideLoad internal constructor(
    /** The programmes by window and channel; a channel without programmes in a window is missing. */
    internal val programmes: Map<Int, Map<Long, List<LiveProgramme>>> = emptyMap(),
    /** `dataUntil` of the newest answer: the start of the last programme the profile may see. */
    val dataUntil: Instant? = null,
    /** An answer has come: before that the reach of the axis is not known. */
    val answered: Boolean = false,
    /** Wanted windows that did not load; [LiveGuideLoader.retry] asks for them again. */
    val failed: Set<Int> = emptySet(),
    /** 404: the profile may not watch TV (any more). */
    val notAllowed: Boolean = false,
) {
    val loaded: Set<Int> get() = programmes.keys

    /** No programme is there and none is to come: «Keine Programmdaten» for the whole guide. */
    val empty: Boolean get() = answered && dataUntil == null && programmes.values.all { it.isEmpty() }

    /**
     * The rows of [channels] along [axis]: the axis comes from [dataUntil] ([LiveGuideAxis.of]), the
     * [windows] are those of [LiveGuideLoader.open]. A programme that reaches over a window's edge
     * comes with both and is kept once (by its start).
     */
    fun rows(channels: List<LiveChannel>, axis: LiveGuideAxis, windows: LiveGuideWindows): LiveGuideRows {
        val sorted = programmes.toSortedMap().values.toList()
        return LiveGuideRows(channels, windows.parts(axis, loaded)) { id ->
            sorted.flatMap { it[id].orEmpty() }.associateBy { it.start.toInstant() }.toSortedMap().values.toList()
        }
    }

    internal fun with(
        programmes: Map<Int, Map<Long, List<LiveProgramme>>> = this.programmes,
        failed: Set<Int> = this.failed,
        notAllowed: Boolean = this.notAllowed,
    ) = LiveGuideLoad(programmes, dataUntil, answered, failed, notAllowed)

    internal fun plus(window: Int, guide: LiveGuide, keep: (Int) -> Boolean) = LiveGuideLoad(
        programmes.filterKeys { it == window || keep(it) } + (window to guide.channels.filter { it.programmes.isNotEmpty() }.associate { it.id to it.programmes }),
        guide.dataUntil?.toInstant(),
        answered = true,
        failed = failed - window,
    )
}

/**
 * Loads the programme guide by what is in view (concept 32, E-M24; rule 2 of the guide), for the
 * phone and the TV: the page says which windows it wants ([want]; [LiveGuideWindows.wanted] knows
 * them), the most urgent first, and one after the other comes. A request for a window that is not
 * wanted any more ends; a scroll asks only once it rests ([SETTLE_MS]). A window that fails waits for
 * [retry], or until it is wanted anew. Only [KEPT] windows stay: each carries every channel.
 */
class LiveGuideLoader(private val scope: CoroutineScope, private val source: LiveGuideSource) {
    private val state = MutableStateFlow(LiveGuideLoad())

    /** What is loaded; replaced as a whole. */
    val load: StateFlow<LiveGuideLoad> = state.asStateFlow()

    private var windows: LiveGuideWindows? = null
    private var wanted: List<Int> = emptyList()

    /** Loaded windows the server is asked for once more ([refresh]); they show until the answer comes. */
    private var stale: Set<Int> = emptySet()
    private var loading: Job? = null
    private var current: Int? = null
    private var settling: Pair<List<Int>, Job>? = null

    /** Starts over with [windows], without anything loaded or wanted. */
    fun open(windows: LiveGuideWindows) {
        close()
        this.windows = windows
    }

    fun close() {
        stop()
        settling?.second?.cancel()
        settling = null
        windows = null
        wanted = emptyList()
        stale = emptySet()
        state.value = LiveGuideLoad()
    }

    /**
     * The windows the page shows or is about to, the most urgent first. [settle]: they come from a
     * scroll and load once they stay the same for [SETTLE_MS]; what is there already shows at once.
     */
    fun want(list: List<Int>, settle: Boolean = false) {
        if (settle && settling?.first == list) return
        settling?.second?.cancel()
        settling = null
        if (list == wanted) return
        if (!settle || state.value.loaded.containsAll(list)) return ask(list)
        settling = list to scope.launch {
            delay(SETTLE_MS)
            settling = null
            ask(list)
        }
    }

    /** «Nochmals»: only the windows that failed. */
    fun retry() {
        state.value = state.value.with(failed = emptySet())
        pump()
    }

    /**
     * The marks of the recordings changed (an order, a call-off): the wanted windows are read again,
     * the others go. What is shown stays until the answer comes, also when it does not.
     */
    fun refresh() {
        if (windows == null) return
        stop()
        val now = state.value
        state.value = now.with(programmes = now.programmes.filterKeys { it in wanted })
        stale = state.value.loaded
        pump()
    }

    private fun ask(list: List<Int>) {
        wanted = list
        // A failed window that leaves the wanted ones is asked for when it comes back.
        val failed = state.value.failed
        if (!list.containsAll(failed)) state.value = state.value.with(failed = failed.intersect(list.toSet()))
        if (current != null && current !in list) stop()
        pump()
    }

    private fun stop() {
        loading?.cancel()
        loading = null
        current = null
    }

    private fun next(): Int? {
        val now = state.value
        if (now.notAllowed) return null
        return wanted.firstOrNull { it !in now.failed && it !in now.loaded } ?: wanted.firstOrNull { it in stale }
    }

    private fun pump() {
        val windows = windows ?: return
        if (current != null) return
        current = next() ?: return
        loading = scope.launch {
            while (true) {
                val window = current ?: break
                val answer = source.load(windows.start(window), LiveGuideWindows.HOURS)
                val again = window in stale
                stale = stale - window
                val now = state.value
                when (answer) {
                    is ApiResult.Ok -> state.value = now.plus(window, answer.value, keep = kept(now.loaded + window))
                    ApiResult.NotFound -> state.value = now.with(notAllowed = true)
                    // A window read again that does not come keeps what it shows.
                    else -> if (!again) state.value = now.with(failed = now.failed + window)
                }
                current = next()
            }
        }
    }

    /** Which of [loaded] stay: the wanted ones, and of the others those nearest to what is in view. */
    private fun kept(loaded: Set<Int>): (Int) -> Boolean {
        val view = wanted.firstOrNull() ?: 0
        val others = loaded.filter { it !in wanted }.sortedBy { Math.abs(it - view) }.take((KEPT - wanted.size).coerceAtLeast(0)).toSet()
        return { it in wanted || it in others }
    }

    companion object {
        /** A scroll asks for what is in view once it rests this long. */
        const val SETTLE_MS = 150L

        /** This many windows stay loaded: a day and a half, beyond what any screen shows at once. */
        const val KEPT = 6
    }
}
