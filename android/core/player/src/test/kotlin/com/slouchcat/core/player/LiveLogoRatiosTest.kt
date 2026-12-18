package com.slouchcat.core.player

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** N3: the proportion of a logo seen once, bounded to the logos used last. */
class LiveLogoRatiosTest {
    @Test
    fun aLogoSeenOnceKeepsItsProportionAndTheOldestUnusedGoes() {
        val ratios = LiveLogoRatios(capacity = 2)
        ratios.put("a", 1.5f)
        ratios.put("b", 6f)
        // Reading «a» makes it the one used last: «b» goes when «c» comes.
        assertEquals(1.5f, ratios.get("a"))
        ratios.put("c", 2f)
        assertNull(ratios.get("b"))
        assertEquals(1.5f, ratios.get("a"))
        assertEquals(2f, ratios.get("c"))
        ratios.clear()
        assertNull(ratios.get("a"))
    }
}
