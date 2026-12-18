package com.slouchcat.core.player

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** A channel as zapping needs it (`listLiveChannels`, contract 1.59.0). */
data class ZapChannel(
    val id: Long,
    val number: Int,
    /** The login of its source has at most two reception slots (6.4 point 3). */
    val scarce: Boolean = false,
    /** The server marks it `unplayable` (B.14): never asked for. */
    val unplayable: Boolean = false,
)

/** What zapping shows besides the state of [LiveTvController]. */
data class ZapState(
    /** The channel the last choice named: the overlay shows it at once (6.4 point 1). */
    val channelId: Long? = null,
    /** The digits of a direct entry being typed. */
    val digits: String? = null,
    /** Counts every change of channel: the screen shows the overlay for each one. */
    val changes: Int = 0,
)

/**
 * Zapping in one player (concept 31, 6.4 and 11.5, device side). Every key shows its channel at
 * once and loads it at once through [controller], which ends the request before. Two exceptions:
 * a held key (the system's repeats) loads only at [release]; a channel of a source with at most two
 * slots ([ZapChannel.scarce]) loads only after [SCARCE_QUIET_MS] without a key. Digits pick a
 * channel by its number: at OK ([confirm]), at once when no other number starts with them, or
 * after [DIGIT_WAIT_MS]. The request names the neighbours of the channel in the group shown (the
 * ring); the server keeps them warm only for multicast sources (B.16).
 */
class LiveTvZapping(private val scope: CoroutineScope, private val controller: LiveTvController) {
    private val mutable = MutableStateFlow(ZapState())
    val state: StateFlow<ZapState> = mutable.asStateFlow()

    private var all: List<ZapChannel> = emptyList()
    private var ring: List<ZapChannel> = emptyList()

    /** A key is held: the channels it passes show, none loads before [release]. */
    private var held = false

    /** The channel that waits for [SCARCE_QUIET_MS] without a key. */
    private var waiting: ZapChannel? = null
    private var loadJob: Job? = null
    private var digitJob: Job? = null

    /**
     * The channels of the list ([all], by number) and of the group the device shows ([ring], in its
     * order): the ring of up and down and of the neighbours.
     */
    fun channels(all: List<ZapChannel>, ring: List<ZapChannel> = all) {
        this.all = all
        this.ring = ring
    }

    /** A channel chosen on purpose (the first one, a line of the list): loads at once. */
    fun play(channelId: Long) {
        val channel = all.firstOrNull { it.id == channelId } ?: return
        held = false
        choose(channel, wait = false)
    }

    /**
     * Up, Down, Channel +/−: [delta] channels on in the ring. [repeat]: a repeat of the system for a
     * held key. A press of its own ends a hold whose [release] never came.
     */
    fun step(delta: Int, repeat: Boolean = false) {
        if (ring.isEmpty()) return
        held = repeat
        val current = mutable.value.channelId ?: controller.state.value.channelId
        choose(neighbour(current, delta), wait = true)
    }

    /** The key went up: a held key loads the channel it came to. */
    fun release() {
        if (!held) return
        held = false
        val channel = all.firstOrNull { it.id == mutable.value.channelId } ?: return
        load(channel, wait = true)
    }

    /** A digit of a direct entry (11.5). */
    fun digit(digit: Int) {
        require(digit in 0..9) { "digit $digit" }
        digitJob?.cancel()
        val typed = (mutable.value.digits.orEmpty() + digit).takeLast(MAX_DIGITS)
        mutable.update { it.copy(digits = typed) }
        // Every key counts for the quiet time of a scarce source.
        waiting?.let { load(it, wait = true) }
        val prefix = typed.trimStart('0')
        val candidates = if (prefix.isEmpty()) emptyList() else all.filter { it.number.toString().startsWith(prefix) }
        if (typed.length == MAX_DIGITS || (candidates.size == 1 && candidates[0].number == typed.toInt())) {
            commit()
            return
        }
        digitJob = scope.launch {
            delay(DIGIT_WAIT_MS)
            commit()
        }
    }

    /** OK during a direct entry loads the number typed; `false`: no entry is open. */
    fun confirm(): Boolean {
        if (mutable.value.digits == null) return false
        commit()
        return true
    }

    /** Leaving the full screen: nothing waits any more. */
    fun cancel() {
        loadJob?.cancel()
        digitJob?.cancel()
        waiting = null
        held = false
        mutable.update { it.copy(digits = null) }
    }

    private fun commit() {
        digitJob?.cancel()
        val typed = mutable.value.digits ?: return
        mutable.update { it.copy(digits = null) }
        val channel = all.firstOrNull { it.number == typed.toInt() } ?: return
        choose(channel, wait = true)
    }

    private fun choose(channel: ZapChannel, wait: Boolean) {
        mutable.update { ZapState(channelId = channel.id, changes = it.changes + 1) }
        digitJob?.cancel()
        load(channel, wait)
    }

    private fun load(channel: ZapChannel, wait: Boolean) {
        loadJob?.cancel()
        waiting = null
        if (channel.unplayable) {
            controller.notPlayable(channel.id)
            return
        }
        val quiet = wait && channel.scarce
        if (held || quiet) {
            // The picture and the sound before end at once (6.4 point 1).
            controller.hold(channel.id)
            if (held) return
            waiting = channel
            loadJob = scope.launch {
                delay(SCARCE_QUIET_MS)
                waiting = null
                start(channel)
            }
            return
        }
        start(channel)
    }

    private fun start(channel: ZapChannel) {
        val (prev, next) = neighbours(channel)
        controller.start(channel.id, prev, next)
    }

    /** The channel [delta] on from [current] in the ring; from outside the ring the next by number. */
    private fun neighbour(current: Long?, delta: Int): ZapChannel {
        val index = ring.indexOfFirst { it.id == current }
        if (index >= 0) return ring[Math.floorMod(index + delta, ring.size)]
        val number = all.firstOrNull { it.id == current }?.number ?: return if (delta >= 0) ring.first() else ring.last()
        return if (delta >= 0) ring.firstOrNull { it.number > number } ?: ring.first() else ring.lastOrNull { it.number < number } ?: ring.last()
    }

    /** The previous and the next channel in the ring (or the whole list for a channel outside it). */
    private fun neighbours(channel: ZapChannel): Pair<Long?, Long?> {
        val list = if (ring.any { it.id == channel.id }) ring else all
        val index = list.indexOfFirst { it.id == channel.id }
        if (index < 0 || list.size < 2) return null to null
        return list[Math.floorMod(index - 1, list.size)].id to list[Math.floorMod(index + 1, list.size)].id
    }

    companion object {
        /** Sources with at most two slots: the device asks only after this long without a key (6.4). */
        const val SCARCE_QUIET_MS = 400L

        /** A direct entry loads after this long without a further digit (11.5). */
        const val DIGIT_WAIT_MS = 1_500L

        /** Channel numbers have at most this many digits (a list holds at most 50 000 channels). */
        const val MAX_DIGITS = 5
    }
}

/**
 * `codecs` of the stream request (contract 1.59.0, B.23, 11.4): the decoders of the device and the
 * sound its output takes as it is, by the names of the contract. HEVC counts with any decoder: a
 * 10-bit channel the decoder cannot play ends as «nicht abspielbar» like before, without the
 * parameter the server would refuse it anyway.
 */
object LiveTvCodecs {
    /** The names of the contract and the MIME types of their decoders. */
    val NAMES = linkedMapOf(
        "h264" to "video/avc",
        "hevc" to "video/hevc",
        "mpeg2" to "video/mpeg2",
        "aac" to "audio/mp4a-latm",
        "ac3" to "audio/ac3",
        "eac3" to "audio/eac3",
        "mp2" to "audio/mpeg-L2",
    )

    /** `null` when the device names none of them (the parameter needs one). */
    fun of(facts: DeviceFacts): String? = NAMES.filter { (name, mime) ->
        name in facts.passthrough || facts.decoders.any { it.mime.equals(mime, ignoreCase = true) }
    }.keys.joinToString(",").ifEmpty { null }
}
