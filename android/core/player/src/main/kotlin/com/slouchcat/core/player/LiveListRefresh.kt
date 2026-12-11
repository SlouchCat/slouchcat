package com.slouchcat.core.player

import com.slouchcat.core.api.generated.models.LiveChannel
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch
import java.time.Duration
import java.time.Instant
import kotlin.random.Random

/**
 * Keeps now and next of the channel list current (concept 31, 11.1), shared by the TV and the
 * phone app: the device loads the list once and loads it again at a programme boundary, i.e. when
 * the programme shown as «Danach» of any listed channel has become «Jetzt» or a channel's «Jetzt»
 * has ended. The reload runs beside the picture: never while a channel change is under way
 * ([changing]; K31-F-44: programme data is never asked for on a change), only while the list is
 * shown or something plays ([active]), at most once in [MIN_INTERVAL_MS], each [spread] later than
 * the boundary so that the devices of a household do not all ask in the same second. A failed
 * reload ([reload] answers `null`) keeps what is shown; the next attempt is at the next boundary.
 *
 * [wallClock] is the clock of the programme times; [scope] runs the follow-up as long as it lives.
 * The page gives the list it loaded itself with [follow] (at the start and after «Nochmals»).
 */
class LiveListRefresh(
    scope: CoroutineScope,
    private val wallClock: () -> Instant,
    /** `listLiveChannels` again: the new channels (the page shows them), `null` when it failed. */
    private val reload: suspend () -> List<LiveChannel>?,
    /** The delay after a boundary, in milliseconds: random below [SPREAD_MS]. */
    private val spread: () -> Long = { Random.nextLong(SPREAD_MS) },
) {
    private val given = MutableStateFlow<Given?>(null)
    private val active = MutableStateFlow(false)
    private val changing = MutableStateFlow(false)
    private val allowed = combine(active, changing) { shown, change -> shown && !change }

    /** When the last reload was asked for. */
    private var last: Instant? = null

    init {
        scope.launch { given.filterNotNull().collectLatest(::keep) }
    }

    /** The list the page loaded itself at [wallClock]: boundaries count from now on. */
    fun follow(channels: List<LiveChannel>) {
        given.value = Given(channels, wallClock())
    }

    /** The list is shown or a channel plays (the page is in front). */
    fun active(on: Boolean) {
        active.value = on
    }

    /** A channel change is under way: from the key until its first picture. */
    fun changing(on: Boolean) {
        changing.value = on
    }

    private suspend fun keep(start: Given) {
        var channels = start.channels
        var since = start.at
        while (true) {
            val boundary = boundary(channels, since) ?: return
            var at = boundary.plusMillis(spread().coerceAtLeast(0))
            last?.let { at = maxOf(at, it.plusMillis(MIN_INTERVAL_MS)) }
            waitUntil(at)
            allowed.first { it }
            val now = wallClock()
            since = now
            last = now
            channels = reload() ?: channels
        }
    }

    private suspend fun waitUntil(at: Instant) {
        while (true) {
            val ms = Duration.between(wallClock(), at).toMillis()
            if (ms <= 0) return
            delay(ms)
        }
    }

    private data class Given(val channels: List<LiveChannel>, val at: Instant)

    companion object {
        /** At most one reload in this time (11.1). */
        const val MIN_INTERVAL_MS = 60_000L

        /** The random delay after a boundary stays below this. */
        const val SPREAD_MS = 20_000L

        /**
         * The first programme boundary of [channels] after [after]: the end of a «Jetzt», the start
         * or the end of a «Danach». A time the list already had behind it counts no more, so a
         * server without newer data does not cause a reload after every answer.
         */
        fun boundary(channels: List<LiveChannel>, after: Instant): Instant? = channels.asSequence()
            .flatMap { sequenceOf(it.now?.end, it.next?.start, it.next?.end) }
            .filterNotNull()
            .map { it.toInstant() }
            .filter { it > after }
            .minOrNull()
    }
}
