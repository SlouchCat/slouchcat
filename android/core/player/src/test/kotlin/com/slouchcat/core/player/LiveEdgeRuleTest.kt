package com.slouchcat.core.player

import com.slouchcat.core.player.LiveEdgeDecision.Refetch
import com.slouchcat.core.player.LiveEdgeDecision.Speed
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Concept 31, 11.1: the rule «Abstand zu Live halten». */
class LiveEdgeRuleTest {
    private val target = LiveTvBuffering.TARGET_BUFFER_MS

    @Test
    fun theTargetIsTheBufferAfterADropout() {
        // Plan A.3 no. 11: the start buffer after a dropout of 11.2 is the middle of the dead band.
        val afterDropout = LiveTvBuffering.AFTER_REBUFFER_MS.toLong()
        assertEquals(Speed(1f), LiveEdgeRule.decide(afterDropout, speedFixed = false))
        assertEquals(Speed(1f), LiveEdgeRule.decide(afterDropout + LiveEdgeRule.DEAD_BAND_MS, speedFixed = false))
        assertEquals(Speed(1f), LiveEdgeRule.decide(afterDropout - LiveEdgeRule.DEAD_BAND_MS, speedFixed = false))
        assertEquals(Speed(1.01f), LiveEdgeRule.decide(afterDropout + LiveEdgeRule.DEAD_BAND_MS + 1, speedFixed = false))
        assertEquals(Speed(0.99f), LiveEdgeRule.decide(afterDropout - LiveEdgeRule.DEAD_BAND_MS - 1, speedFixed = false))
    }

    @Test
    fun withinTheDeadBandThePlayerPlaysAtOne() {
        for (ahead in listOf(target, target - 250, target + 250, target + 100, target - 100)) {
            assertEquals("ahead $ahead", Speed(1f), LiveEdgeRule.decide(ahead, speedFixed = false))
        }
    }

    @Test
    fun aGrowingBufferPlaysFasterAndADrainingOneSlowerWithinTheBand() {
        assertEquals(Speed(1.01f), LiveEdgeRule.decide(target + 300, speedFixed = false))
        assertEquals(Speed(1.02f), LiveEdgeRule.decide(target + 600, speedFixed = false))
        assertEquals(Speed(0.99f), LiveEdgeRule.decide(target - 300, speedFixed = false))
        assertEquals(Speed(0.98f), LiveEdgeRule.decide(target - 600, speedFixed = false))
    }

    @Test
    fun theSpeedNeverLeavesTheBand() {
        for (ahead in 0L..(target + LiveEdgeRule.REFETCH_ABOVE_TARGET_MS) step 50) {
            val decision = LiveEdgeRule.decide(ahead, speedFixed = false)
            assertTrue("ahead $ahead: $decision", decision is Speed && decision.speed in 0.97f..1.03f)
        }
        assertEquals(Speed(1.03f), LiveEdgeRule.decide(target + 4_000, speedFixed = false))
        assertEquals(Speed(0.97f), LiveEdgeRule.decide(0, speedFixed = false))
    }

    @Test
    fun moreThanFiveSecondsAboveTheTargetAsksAgain() {
        assertEquals(Speed(1.03f), LiveEdgeRule.decide(target + 5_000, speedFixed = false))
        assertEquals(Refetch, LiveEdgeRule.decide(target + 5_001, speedFixed = false))
        assertEquals(Refetch, LiveEdgeRule.decide(target + 20_000, speedFixed = false))
    }

    @Test
    fun aFixedSpeedStaysAtOneAndAsksAgainOnceTheBufferGrew() {
        // Passthrough sound: no speed but 1; a draining buffer is Media3's own rebuffering.
        assertEquals(Speed(1f), LiveEdgeRule.decide(0, speedFixed = true))
        assertEquals(Speed(1f), LiveEdgeRule.decide(target + 600, speedFixed = true))
        assertEquals(Speed(1f), LiveEdgeRule.decide(target + LiveEdgeRule.FIXED_SPEED_SLACK_MS, speedFixed = true))
        assertEquals(Refetch, LiveEdgeRule.decide(target + LiveEdgeRule.FIXED_SPEED_SLACK_MS + 1, speedFixed = true))
        assertEquals(Refetch, LiveEdgeRule.decide(target + 5_001, speedFixed = true))
    }

    @Test
    fun behindLiveTheRuleDoesNotApply() {
        assertEquals(Speed(1f), LiveEdgeRule.decide(target + 600, speedFixed = false, live = false))
        assertEquals(Speed(1f), LiveEdgeRule.decide(target + 60_000, speedFixed = false, live = false))
        assertEquals(Speed(1f), LiveEdgeRule.decide(target + 60_000, speedFixed = true, live = false))
    }
}
