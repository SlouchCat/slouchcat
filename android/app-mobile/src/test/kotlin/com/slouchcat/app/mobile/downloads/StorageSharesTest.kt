package com.slouchcat.app.mobile.downloads

import org.junit.Assert.assertTrue
import org.junit.Test

/** H-m of the review of 7b: a device nearly full of downloads must not throw while drawing the bar. */
class StorageSharesTest {
    @Test
    fun aNearlyFullDeviceDoesNotThrow() {
        val (a, o) = storageShares(downloads = 999, other = 1, total = 1000)
        assertTrue("$a $o", a + o <= 1f + 1e-6f && a > 0f && o >= 0f)
    }

    @Test
    fun anOrdinaryDeviceShowsBothShares() {
        val (a, o) = storageShares(downloads = 250, other = 250, total = 1000)
        assertTrue("$a $o", a in 0.24f..0.26f && o in 0.24f..0.26f)
    }
}
