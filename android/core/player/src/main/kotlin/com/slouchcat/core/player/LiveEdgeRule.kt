package com.slouchcat.core.player

import kotlin.math.abs
import kotlin.math.roundToInt

/** What the rule «Abstand zu Live halten» asks of the player. */
sealed interface LiveEdgeDecision {
    /** Play at [speed] (1 within the dead band). */
    data class Speed(val speed: Float) : LiveEdgeDecision

    /** The buffer ran away from live: end the request and open a new one. */
    data object Refetch : LiveEdgeDecision
}

/**
 * The rule «Abstand zu Live halten» (concept 31, 11.1): the clocks of the device and of the channel
 * never run exactly alike, so over hours the buffer drains (the picture stalls) or the distance to
 * live grows. Media3 does not regulate a long request itself. In the state «Live» the player
 * therefore plays a little faster or slower, within 0.97 to 1.03, to keep its buffer at
 * [LiveTvBuffering.TARGET_BUFFER_MS]; it asks again when the buffer lies more than
 * [REFETCH_ABOVE_TARGET_MS] above the target, or when its speed is fixed (the sound goes unchanged
 * to an amplifier) and the buffer grew by more than [FIXED_SPEED_SLACK_MS]. Behind live (after a
 * pause, a later package) the rule does not apply.
 */
object LiveEdgeRule {
    const val MIN_SPEED = 0.97f
    const val MAX_SPEED = 1.03f

    /** No correction while the buffer is this close to the target (plan A.3 no. 11). */
    const val DEAD_BAND_MS = 250L

    /** 11.1: «Liegt der Vorrat mehr als 5 s über dem Ziel … ruft er neu ab». */
    const val REFETCH_ABOVE_TARGET_MS = 5_000L

    /**
     * With a fixed speed nothing but a new request brings the player back to live; it asks again
     * once the buffer grew this far above the target. A setting of the code, not a measured value:
     * well above the jitter of a buffer that is fed in bursts, well below the 5 s of the free speed.
     */
    const val FIXED_SPEED_SLACK_MS = 2_000L

    /** The speed reaches its bound at this distance from the target. */
    private const val FULL_CORRECTION_MS = 1_000.0

    /**
     * The decision for a buffer of [aheadMs] ahead of the play position. [speedFixed]: the speed
     * cannot change (passthrough sound). [live]: the player plays at the live edge; `false` while
     * it is paused or another app took the sound: then the speed is 1 and nothing is fetched again.
     */
    fun decide(aheadMs: Long, speedFixed: Boolean, live: Boolean = true): LiveEdgeDecision {
        if (!live) return LiveEdgeDecision.Speed(1f)
        val off = aheadMs - LiveTvBuffering.TARGET_BUFFER_MS
        if (off > REFETCH_ABOVE_TARGET_MS) return LiveEdgeDecision.Refetch
        if (speedFixed) return if (off > FIXED_SPEED_SLACK_MS) LiveEdgeDecision.Refetch else LiveEdgeDecision.Speed(1f)
        if (abs(off) <= DEAD_BAND_MS) return LiveEdgeDecision.Speed(1f)
        // Proportional, in steps of 0.01, so the player does not get a new speed at every check.
        val raw = 1.0 + (MAX_SPEED - 1.0) * (off / FULL_CORRECTION_MS)
        val stepped = (raw * 100).roundToInt() / 100f
        return LiveEdgeDecision.Speed(stepped.coerceIn(MIN_SPEED, MAX_SPEED))
    }
}
