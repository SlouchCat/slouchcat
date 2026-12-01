package com.slouchcat.app.tv.ui

import android.view.KeyEvent
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The keys RECORD and DVR of the remote (concept 28 stage 5, `14` 4.13): a page takes them only
 * while it listens; without one (no right «Aufnahmen», no player or guide seen) they go on to the
 * system. A press counts once, its repeats and its release are taken with it.
 */
@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class RemoteKeysTest {
    private fun down(code: Int, repeat: Int = 0) = KeyEvent(0L, 0L, KeyEvent.ACTION_DOWN, code, repeat)
    private fun up(code: Int) = KeyEvent(KeyEvent.ACTION_UP, code)

    @Test
    fun recordAndDvrGoOnWhileNobodyListens() {
        val keys = TvRemoteKeys()
        assertFalse(keys.dispatch(down(KeyEvent.KEYCODE_MEDIA_RECORD)))
        assertFalse(keys.dispatch(down(KeyEvent.KEYCODE_DVR)))
    }

    @Test
    fun aListenerTakesOnePressOfEachKeyOnly() = runTest(UnconfinedTestDispatcher()) {
        val keys = TvRemoteKeys()
        val records = mutableListOf<Unit>()
        val dvrs = mutableListOf<Unit>()
        val a = launch(start = CoroutineStart.UNDISPATCHED) { keys.record.toList(records) }
        val b = launch(start = CoroutineStart.UNDISPATCHED) { keys.dvr.toList(dvrs) }
        assertTrue(keys.dispatch(down(KeyEvent.KEYCODE_MEDIA_RECORD)))
        assertTrue(keys.dispatch(down(KeyEvent.KEYCODE_MEDIA_RECORD, repeat = 1)))
        assertTrue(keys.dispatch(up(KeyEvent.KEYCODE_MEDIA_RECORD)))
        assertTrue(keys.dispatch(down(KeyEvent.KEYCODE_DVR)))
        assertEquals(1, records.size)
        assertEquals(1, dvrs.size)
        // RECORD is no media key: the players' keys hear nothing of it.
        assertFalse(keys.dispatch(down(KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE)))
        a.cancel()
        b.cancel()
    }
}
