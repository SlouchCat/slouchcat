package com.slouchcat.core.player

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread

/**
 * The pause store of live TV (concept 31, 12.1 and 12.2) with synthetic bytes and a fake clock:
 * «Live» only passes through, the pause keeps memory and then files, the seam between them, the
 * bounds (stream time, quota, free space, little space), a network break as a new piece, discarding
 * and the leftovers of an earlier run.
 */
class LivePauseStoreTest {
    @get:Rule
    val folder = TemporaryFolder()

    private var now = 0L
    private val space = FakeSpace()
    private val parent: File by lazy { folder.newFolder("cache", LivePauseStore.DIR) }

    private fun store(limits: LivePauseLimits = SMALL) = LivePauseStore(parent, space, { now }, limits)

    private fun bytes(count: Int, from: Int = 0) = ByteArray(count) { ((from + it) % 251).toByte() }

    /** Everything [piece] holds now, in reads of [step] bytes, until it would wait or ends. */
    private fun LivePauseStore.drain(piece: Int, count: Int, step: Int = 13): ByteArray {
        val out = ByteArrayOutputStream()
        val buffer = ByteArray(step)
        while (out.size() < count) {
            val n = read(piece, buffer, 0, minOf(step, count - out.size()))
            if (n < 0) break
            out.write(buffer, 0, n)
        }
        return out.toByteArray()
    }

    @Test
    fun liveOnlyPassesThroughInMemory() {
        val store = store()
        val piece = store.begin()
        assertTrue(store.write(piece, bytes(50), 0, 50))
        assertNull(store.info)
        assertTrue(store.files.isEmpty())
        now = 60_000
        assertEquals(0, store.lagMs())
        assertArrayEquals(bytes(50), store.drain(piece, 50))
        assertEquals(0, store.keptBytes)
    }

    @Test
    fun liveWaitsForThePlayerAtTheMemoryBound() {
        val store = store()
        val piece = store.begin()
        assertTrue(store.write(piece, bytes(SMALL.memoryBytes.toInt()), 0, SMALL.memoryBytes.toInt()))
        val wrote = AtomicReference<Boolean>()
        val writer = thread { wrote.set(store.write(piece, bytes(10, from = 100), 0, 10)) }
        writer.join(SHORT_MS)
        assertNull("a live writer waits while the player has not read", wrote.get())
        assertEquals(20, store.drain(piece, 20).size)
        writer.join(LONG_MS)
        assertEquals(true, wrote.get())
        // Nothing went to a file.
        assertTrue(store.files.isEmpty())
        assertArrayEquals(bytes(90, from = 20), store.drain(piece, 90))
    }

    @Test
    fun thePauseKeepsMemoryThenFilesAndTheSeamReadsInOrder() {
        val store = store()
        val piece = store.begin()
        store.keep()
        var written = 0
        while (written < 300) {
            assertTrue(store.write(piece, bytes(7, from = written), 0, 7))
            written += 7
        }
        // 100 bytes in memory, the rest (201) in files of 64: four files.
        assertEquals(4, store.files.size)
        assertEquals(written.toLong(), store.keptBytes)
        assertArrayEquals(bytes(written), store.drain(piece, written))
        // Read files are deleted.
        assertTrue(store.files.toString(), store.files.isEmpty())
        assertEquals(0, store.keptBytes)
        // After the files the next bytes go to memory again and play in order.
        assertTrue(store.write(piece, bytes(5, from = written), 0, 5))
        assertArrayEquals(bytes(5, from = written), store.drain(piece, 5))
    }

    @Test
    fun theBoundInStreamTimeIsFiveMinutesOnAMeteredNetworkAndThirtyOtherwise() {
        for ((metered, bound) in listOf(true to 5 * 60_000L, false to 30 * 60_000L)) {
            space.metered = metered
            now = 0
            val store = store(SMALL.copy(memoryBytes = 1_000, fileBytes = 1_000))
            val piece = store.begin()
            assertEquals(bound, store.keep().maxMs)
            // Ten bytes per second of stream time, the player paused.
            var seconds = 0
            while (store.write(piece, bytes(10, from = seconds * 10), 0, 10)) {
                seconds++
                now = seconds * 1_000L
            }
            assertEquals(bound / 1_000, seconds.toLong())
            assertTrue(store.isFull)
            // Full: the reception ended, nothing kept is lost, and the piece then ends for the player.
            assertFalse(store.write(piece, bytes(1), 0, 1))
            assertArrayEquals(bytes(seconds * 10), store.drain(piece, seconds * 10))
            assertEquals(LivePauseStore.END, store.read(piece, ByteArray(1), 0, 1))
            store.close()
        }
    }

    @Test
    fun theBoundIsHalfTheFreeQuotaAndLeavesTheFreeSpace() {
        // Half the quota (200) is less than what may be used of the volume (300): 100 memory + 200 files.
        assertEquals(300L, keptUntilFull(free = SMALL.keepFreeBytes + 300, quotaFree = 400))
        // The volume (300 above what stays free) is less than half the quota (5000).
        assertEquals(400L, keptUntilFull(free = SMALL.keepFreeBytes + 300, quotaFree = 10_000))
    }

    private fun keptUntilFull(free: Long, quotaFree: Long): Long {
        space.free = free
        space.quotaFree = quotaFree
        val store = store()
        val piece = store.begin()
        assertFalse(store.keep().short)
        var i = 0
        while (store.write(piece, bytes(1, from = i), 0, 1)) i++
        return store.keptBytes.also { store.close() }
    }

    @Test
    fun littleSpaceKeepsOnlyMemoryUpToTheShortBound() {
        space.free = SMALL.keepFreeBytes - 1
        val store = store()
        val piece = store.begin()
        assertTrue(store.keep().short)
        var i = 0
        while (store.write(piece, bytes(3, from = i * 3), 0, 3)) i++
        assertTrue(store.isFull)
        assertEquals(SMALL.shortBytes, store.keptBytes)
        assertTrue(store.files.isEmpty())
    }

    @Test
    fun aNetworkBreakKeepsWhatIsStoredAndTheNextConnectionIsAPieceOfItsOwn() {
        val store = store()
        val first = store.begin()
        store.keep()
        assertTrue(store.write(first, bytes(150), 0, 150))
        // The connection broke: the kept bytes stay and play.
        store.end(first)
        now = 5_000
        assertArrayEquals(bytes(150), store.drain(first, 150))
        // The end of the piece waits for the next one in the player's list.
        val result = AtomicReference<Int>()
        val reader = thread { result.set(store.read(first, ByteArray(1), 0, 1)) }
        reader.join(SHORT_MS)
        assertNull(result.get())
        val second = store.begin()
        assertTrue(store.write(second, bytes(40, from = 7), 0, 40))
        store.listed(second)
        reader.join(LONG_MS)
        assertEquals(LivePauseStore.END, result.get())
        assertArrayEquals(bytes(40, from = 7), store.drain(second, 40))
    }

    @Test
    fun resetDiscardsDeletesTheFilesAndEndsAWaitingRead() {
        val store = store()
        val piece = store.begin()
        store.keep()
        assertTrue(store.write(piece, bytes(300), 0, 300))
        assertTrue(store.files.isNotEmpty())
        val next = store.begin()
        val failed = AtomicReference<Throwable>()
        val reader = thread { failed.set(runCatching { store.read(next, ByteArray(1), 0, 1) }.exceptionOrNull()) }
        reader.join(SHORT_MS)
        store.reset()
        reader.join(LONG_MS)
        assertTrue(failed.get() is IOException)
        assertTrue(store.files.isEmpty())
        assertNull(store.info)
        assertEquals(0, store.keptBytes)
        assertFalse(store.write(piece, bytes(1), 0, 1))
    }

    @Test
    fun leftoversOfAnEarlierRunAreDeletedAtTheStart() {
        val old = File(parent, "earlier-run").apply { mkdirs() }
        File(old, "000001.ts").writeBytes(bytes(10))
        File(parent, "stray.ts").writeBytes(bytes(10))
        val store = store()
        assertTrue(parent.listFiles().orEmpty().isEmpty())
        store.keep()
        val piece = store.begin()
        assertTrue(store.write(piece, bytes(200), 0, 200))
        store.close()
        assertTrue(parent.listFiles().orEmpty().isEmpty())
    }

    @Test
    fun theLagGrowsWithThePause() {
        val store = store()
        val piece = store.begin()
        assertTrue(store.write(piece, bytes(10), 0, 10))
        store.drain(piece, 10)
        store.keep()
        now = 1_000
        assertTrue(store.write(piece, bytes(10), 0, 10))
        now = 61_000
        assertEquals(60_000, store.lagMs())
        store.drain(piece, 10)
        // Read to its end: the lag stays where the reading stands.
        now = 62_000
        assertEquals(61_000, store.lagMs())
    }

    @Test
    fun theDefaultsAreTheBoundsOfTheConcept() {
        val limits = LivePauseLimits()
        val mb = LivePauseLimits.MB
        assertEquals(16 * mb, limits.memoryBytes)
        assertEquals(8 * mb, limits.fileBytes)
        assertEquals(30 * 60_000L, limits.maxMs)
        assertEquals(5 * 60_000L, limits.meteredMaxMs)
        assertEquals(500 * mb, limits.keepFreeBytes)
        assertEquals(64 * mb, limits.shortBytes)
    }

    private class FakeSpace(var free: Long = 1L shl 40, var quotaFree: Long = 1L shl 40, var metered: Boolean = false) : LivePauseSpace {
        override fun freeBytes() = free

        override fun cacheQuotaFreeBytes() = quotaFree

        override fun metered() = metered
    }

    private companion object {
        /** The bounds of the concept, made small: the same rules with bytes instead of megabytes. */
        val SMALL = LivePauseLimits(memoryBytes = 100, fileBytes = 64, keepFreeBytes = 1_000, shortBytes = 200, chunkBytes = 16)
        const val SHORT_MS = 100L
        const val LONG_MS = 5_000L
    }
}
