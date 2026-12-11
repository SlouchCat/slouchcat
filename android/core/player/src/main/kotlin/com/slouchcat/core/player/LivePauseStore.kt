package com.slouchcat.core.player

import java.io.File
import java.io.IOException
import java.io.InterruptedIOException
import java.io.RandomAccessFile
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock

/** What the device has for a pause, read at the moment of the pause (concept 31, 12.1). */
interface LivePauseSpace {
    /** Bytes free on the volume of the app's cache folder. */
    fun freeBytes(): Long

    /** What the system still grants the app's cache: its cache quota minus what the cache uses now. */
    fun cacheQuotaFreeBytes(): Long

    /** The active network is metered (mobile data): the shorter limit (12.2). */
    fun metered(): Boolean
}

/**
 * The bounds of the pause store (concept 31, 12.1 and 12.2). Settings of the code, not measured
 * values; a test may make them small.
 */
data class LivePauseLimits(
    /** From the pause on the first bytes stay in memory (at 8 Mbit/s about 16 s). */
    val memoryBytes: Long = 16L * MB,
    /** Then files of this size in the app's internal cache folder. */
    val fileBytes: Long = 8L * MB,
    /** The longest pause in stream time (setting, default 30 min; 21.6). */
    val maxMs: Long = 30L * 60_000,
    /** The longest pause on a metered network (12.2). */
    val meteredMaxMs: Long = 5L * 60_000,
    /** This much stays free on the volume; with less free the pause is short. */
    val keepFreeBytes: Long = 500L * MB,
    /** A short pause (little space) keeps only memory, up to this much (at 8 Mbit/s about a minute). */
    val shortBytes: Long = 64L * MB,
    /** Bytes that arrive close together share one entry (its arrival time is that of its first byte). */
    val chunkBytes: Int = 64 * 1024,
) {
    companion object {
        const val MB = 1024L * 1024
    }
}

/** How the store keeps the current pause; fixed at [LivePauseStore.keep]. */
data class LivePauseInfo(
    /** Less than [LivePauseLimits.keepFreeBytes] free: memory only, «Kurze Pause: wenig Speicher». */
    val short: Boolean,
    /** Metered network: the pause goes on loading at the channel's bitrate, at most [maxMs]. */
    val metered: Boolean,
    /** The longest pause in stream time. */
    val maxMs: Long,
)

/**
 * The pause store of live TV (concept 31, 12.1), between the network and the player. Its own
 * reader ([LivePauseReader]) writes every connection of a playback as one piece ([begin], [write],
 * [end]); the player reads the pieces one after the other ([read]), each as an item of its list, so
 * doubled or jumping time stamps after a new connection do not disturb it.
 *
 * While «Live» the store only passes through: the bytes stay in memory until the player reads them,
 * nothing goes to a file, and a writer waits while [LivePauseLimits.memoryBytes] are unread. From
 * [keep] (the pause) on it collects: [LivePauseLimits.memoryBytes] in memory, then files of
 * [LivePauseLimits.fileBytes] in its folder under the app's cache (internal, unreadable for other
 * apps, never part of a backup). The bound is the smallest of [LivePauseInfo.maxMs] of stream time,
 * half the free cache quota and [LivePauseLimits.keepFreeBytes] that stay free; with less free only
 * memory up to [LivePauseLimits.shortBytes]. At the bound the store is full: the write is refused,
 * the reception ends, nothing kept is lost, and the player plays what is kept to its end. Files the
 * player has read are deleted. [reset] (live, another channel, leaving) discards everything; the
 * first store of a process deletes what an earlier process left in [parent].
 *
 * Writers and the player's loader call from their own threads; [clock] is monotonic, in ms.
 */
class LivePauseStore(
    private val parent: File,
    private val space: LivePauseSpace,
    private val clock: () -> Long = { System.nanoTime() / 1_000_000 },
    private val limits: LivePauseLimits = LivePauseLimits(),
) {
    private val lock = ReentrantLock()
    private val changed = lock.newCondition()
    private val pieces = ArrayDeque<Piece>()
    private var pieceCount = 0
    private var fileCount = 0
    private var keeping: LivePauseInfo? = null
    private var fileBudget = 0L
    private var memoryUsed = 0L
    private var filesUsed = 0L
    private var writeFile: PauseFile? = null
    private val openFiles = mutableListOf<PauseFile>()
    private var full = false
    private var receptionOver = false
    private var lastReadArrival: Long? = null
    private var closed = false

    /** This store's own folder: nothing of another store is ever touched. */
    private val dir: File

    init {
        clearLeftovers(parent)
        dir = File(parent, UUID.randomUUID().toString())
    }

    /** How the current pause is kept; `null`: «Live», the store passes through. */
    val info: LivePauseInfo? get() = lock.withLock { keeping }

    /** The bound was reached: the reception ended, the player plays what is kept. */
    val isFull: Boolean get() = lock.withLock { full }

    /** Bytes kept and not read yet, in memory and in files. */
    val keptBytes: Long get() = lock.withLock { memoryUsed + filesUsed }

    /** The files on disk now (tests). */
    internal val files: List<File> get() = lock.withLock { dir.listFiles()?.sortedBy { it.name }.orEmpty() }

    /**
     * How far the player's reading is behind live: from the arrival of the oldest unread byte (or of
     * the byte read last) to now; 0 while «Live».
     */
    fun lagMs(): Long = lock.withLock {
        if (keeping == null) return 0
        val now = clock()
        now - (oldestUnread() ?: lastReadArrival ?: now)
    }

    /** The pause: from now on the store keeps what comes, within the bounds read now. */
    fun keep(): LivePauseInfo = lock.withLock {
        keeping?.let { return it }
        val free = space.freeBytes()
        val metered = space.metered()
        val short = free < limits.keepFreeBytes
        fileBudget = if (short) 0 else minOf(space.cacheQuotaFreeBytes() / 2, free - limits.keepFreeBytes).coerceAtLeast(0)
        val info = LivePauseInfo(short = short, metered = metered, maxMs = if (metered) limits.meteredMaxMs else limits.maxMs)
        keeping = info
        changed.signalAll()
        info
    }

    /** A new connection: its piece, after the ones there. */
    fun begin(): Int = lock.withLock {
        val piece = Piece(++pieceCount)
        pieces.addLast(piece)
        piece.id
    }

    /** The player has [piece] in its list: the piece before it ends for the player at its end. */
    fun listed(piece: Int) = lock.withLock {
        pieces.lastOrNull { it.id < piece }?.listedNext = true
        changed.signalAll()
    }

    /**
     * Keeps [length] bytes of [data] from [offset] for [piece]. `false`: nothing more is taken for
     * it: the store is full ([isFull]), or the piece was discarded. While «Live» it waits for the
     * player when [LivePauseLimits.memoryBytes] are unread.
     */
    fun write(piece: Int, data: ByteArray, offset: Int, length: Int): Boolean = lock.withLock {
        var at = offset
        var left = length
        while (left > 0) {
            if (closed || full) return false
            val target = pieces.firstOrNull { it.id == piece } ?: return false
            val mode = keeping
            val taken: Int
            if (mode == null) {
                val room = limits.memoryBytes - memoryUsed
                if (room <= 0) {
                    await()
                    continue
                }
                taken = minOf(left.toLong(), room).toInt()
                toMemory(target, data, at, taken)
            } else {
                val memoryCap = if (mode.short) limits.shortBytes else limits.memoryBytes
                val now = clock()
                if (now - (oldestUnread() ?: now) >= mode.maxMs) return becomeFull()
                taken = when {
                    memoryUsed < memoryCap -> minOf(left.toLong(), memoryCap - memoryUsed).toInt().also { toMemory(target, data, at, it) }
                    filesUsed < fileBudget -> toFile(target, data, at, minOf(left.toLong(), fileBudget - filesUsed).toInt())
                    else -> return becomeFull()
                }
            }
            at += taken
            left -= taken
        }
        changed.signalAll()
        true
    }

    /** The connection of [piece] ended: the player reads the piece to its end. */
    fun end(piece: Int) = lock.withLock {
        pieces.firstOrNull { it.id == piece }?.ended = true
        changed.signalAll()
    }

    /**
     * Nothing more comes (the attempts are over, a final refusal): what is kept plays to its end,
     * then the player's list ends.
     */
    fun endReception() = lock.withLock {
        receptionOver = true
        pieces.forEach { it.ended = true }
        changed.signalAll()
    }

    /**
     * The player's next bytes of [piece], at most [length]: waits until there are some. -1: the
     * piece is played to its end (its connection ended and the player has the next piece, or
     * nothing more comes). Throws once the piece is discarded or the waiting thread is interrupted.
     */
    fun read(piece: Int, buffer: ByteArray, offset: Int, length: Int): Int {
        if (length == 0) return 0
        lock.lock()
        try {
            while (true) {
                if (closed) throw IOException("pause store closed")
                val target = pieces.firstOrNull { it.id == piece } ?: throw IOException("pause piece discarded")
                val chunk = target.chunks.firstOrNull()
                if (chunk != null) return readChunk(target, chunk, buffer, offset, length)
                if (target.ended && (target.listedNext || receptionOver)) {
                    pieces.remove(target)
                    return END
                }
                await()
            }
        } finally {
            lock.unlock()
        }
    }

    /** Live, another channel, leaving: everything is discarded, the files deleted, «Live» again. */
    fun reset() = lock.withLock {
        pieces.clear()
        openFiles.forEach { it.delete() }
        openFiles.clear()
        writeFile = null
        memoryUsed = 0
        filesUsed = 0
        keeping = null
        fileBudget = 0
        full = false
        receptionOver = false
        lastReadArrival = null
        changed.signalAll()
    }

    /** The playback is over: discard and delete the folder; the store takes nothing more. */
    fun close() = lock.withLock {
        reset()
        closed = true
        dir.deleteRecursively()
    }

    private fun becomeFull(): Boolean {
        full = true
        receptionOver = true
        pieces.forEach { it.ended = true }
        changed.signalAll()
        return false
    }

    private fun oldestUnread(): Long? = pieces.firstNotNullOfOrNull { it.chunks.firstOrNull()?.arrival }

    private fun toMemory(piece: Piece, data: ByteArray, offset: Int, length: Int) {
        var at = offset
        var left = length
        while (left > 0) {
            val tail = piece.chunks.lastOrNull()?.takeIf { it.memory != null && it.length < it.memory.size }
                ?: Chunk(clock(), ByteArray(limits.chunkBytes), null, 0).also { piece.chunks.addLast(it) }
            val n = minOf(left, tail.memory!!.size - tail.length)
            System.arraycopy(data, at, tail.memory, tail.length, n)
            tail.length += n
            at += n
            left -= n
        }
        memoryUsed += length
    }

    /** Writes up to [length] bytes into the current file (a new one when it is full); returns how many. */
    private fun toFile(piece: Piece, data: ByteArray, offset: Int, length: Int): Int {
        val file = writeFile?.takeIf { it.written < limits.fileBytes } ?: newFile()
        val n = minOf(length.toLong(), limits.fileBytes - file.written).toInt()
        file.access.seek(file.written)
        file.access.write(data, offset, n)
        val tail = piece.chunks.lastOrNull()
        if (tail != null && tail.file === file && tail.fileOffset + tail.length == file.written && tail.length < limits.chunkBytes) {
            tail.length += n
        } else {
            piece.chunks.addLast(Chunk(clock(), null, file, file.written, n))
        }
        file.written += n
        file.unread += n
        filesUsed += n
        return n
    }

    private fun newFile(): PauseFile {
        writeFile?.let { old ->
            old.sealed = true
            if (old.unread == 0L) old.delete().also { openFiles.remove(old) }
        }
        dir.mkdirs()
        val file = File(dir, (++fileCount).toString().padStart(FILE_DIGITS, '0') + ".ts")
        return PauseFile(file, RandomAccessFile(file, "rw")).also {
            openFiles += it
            writeFile = it
        }
    }

    private fun readChunk(piece: Piece, chunk: Chunk, buffer: ByteArray, offset: Int, length: Int): Int {
        val n = minOf(length, chunk.length - chunk.read)
        val memory = chunk.memory
        val file = chunk.file
        if (memory != null) {
            System.arraycopy(memory, chunk.read, buffer, offset, n)
            memoryUsed -= n
        } else if (file != null) {
            file.access.seek(chunk.fileOffset + chunk.read)
            file.access.readFully(buffer, offset, n)
            file.unread -= n
            filesUsed -= n
            // A file read to its end goes; the next bytes start a new one.
            if (file.unread == 0L && (file.sealed || file === writeFile)) {
                if (file === writeFile) writeFile = null
                file.delete()
                openFiles.remove(file)
            }
        }
        chunk.read += n
        lastReadArrival = chunk.arrival
        if (chunk.read == chunk.length) piece.chunks.removeFirst()
        changed.signalAll()
        return n
    }

    private fun await() {
        try {
            changed.await(WAIT_MS, TimeUnit.MILLISECONDS)
        } catch (e: InterruptedException) {
            Thread.currentThread().interrupt()
            throw InterruptedIOException("pause store wait interrupted").apply { initCause(e) }
        }
    }

    private class Piece(val id: Int) {
        val chunks = ArrayDeque<Chunk>()

        /** Its connection ended. */
        var ended = false

        /** The player has the piece after it in its list. */
        var listedNext = false
    }

    /** Bytes that arrived at [arrival]: in [memory], or in [file] from [fileOffset]. */
    private class Chunk(val arrival: Long, val memory: ByteArray?, val file: PauseFile?, val fileOffset: Long, var length: Int = 0) {
        var read = 0
    }

    private class PauseFile(val file: File, val access: RandomAccessFile) {
        var written = 0L
        var unread = 0L

        /** No more bytes go into it. */
        var sealed = false

        fun delete() {
            runCatching { access.close() }
            file.delete()
        }
    }

    companion object {
        /** The folder under the app's cache folder. */
        const val DIR = "livepause"

        /** [read]: the piece is played to its end. */
        const val END = -1

        /** A waiting thread looks again after this long, also without a signal. */
        private const val WAIT_MS = 100L

        /** File names sort in the order they were written. */
        private const val FILE_DIGITS = 6

        private val cleared = ConcurrentHashMap.newKeySet<String>()

        /**
         * Deletes what an earlier run of the app left in [parent] (12.2: «Beim nächsten Start löscht
         * die App alle Reste»), once per process: a store alive in this process is never touched.
         */
        fun clearLeftovers(parent: File) {
            if (cleared.add(parent.absolutePath)) parent.listFiles()?.forEach { it.deleteRecursively() }
        }
    }
}
