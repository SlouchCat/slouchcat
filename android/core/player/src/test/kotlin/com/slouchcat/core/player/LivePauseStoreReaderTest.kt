package com.slouchcat.core.player

import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody
import okhttp3.ResponseBody.Companion.asResponseBody
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer
import okio.Source
import okio.Timeout
import okio.buffer
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.IOException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference

/**
 * The pause store's own reader (concept 31, 12.1) against synthetic answers: the body goes into its
 * piece, a refusal carries status, code and channels, a network break keeps what came, a full store
 * ends the reception. No real stream, no network.
 */
class LivePauseStoreReaderTest {
    @get:Rule
    val folder = TemporaryFolder()

    private val asked = AtomicInteger()
    private var answer: () -> Response.Builder = { Response.Builder().code(200).message("OK").body(BODY.toResponseBody()) }
    private val http = OkHttpClient.Builder().addInterceptor { chain ->
        asked.incrementAndGet()
        answer().request(chain.request()).protocol(Protocol.HTTP_1_1).build()
    }.build()

    private val space = object : LivePauseSpace {
        override fun freeBytes() = 1L shl 40

        override fun cacheQuotaFreeBytes() = 1L shl 40

        override fun metered() = false
    }

    private fun store(limits: LivePauseLimits = LivePauseLimits()) = LivePauseStore(folder.newFolder(LivePauseStore.DIR), space, limits = limits)

    private fun LivePauseStore.receive(): Pair<LiveReadOutcome, Int> {
        val piece = begin()
        val outcome = AtomicReference<LiveReadOutcome>()
        val done = CountDownLatch(1)
        LivePauseReader(http, this).start(URL, mapOf(LiveTvController.PLAYER_HEADER to "p1"), piece) {
            outcome.set(it)
            done.countDown()
        }
        assertTrue("no outcome", done.await(5, TimeUnit.SECONDS))
        return outcome.get() to piece
    }

    private fun LivePauseStore.readAll(piece: Int): ByteArray {
        endReception()
        val out = java.io.ByteArrayOutputStream()
        val buffer = ByteArray(4096)
        while (true) {
            val n = read(piece, buffer, 0, buffer.size)
            if (n < 0) return out.toByteArray()
            out.write(buffer, 0, n)
        }
    }

    @Test
    fun theBodyGoesIntoItsPieceAndItsEndIsReported() {
        val store = store()
        val (outcome, piece) = store.receive()
        assertEquals(LiveReadOutcome.Ended, outcome)
        assertEquals(1, asked.get())
        assertArrayEquals(BODY, store.readAll(piece))
    }

    @Test
    fun aRefusalCarriesItsStatusCodeAndChannels() {
        answer = {
            Response.Builder().code(409).message("Conflict")
                .body("""{"code":"live_slots_busy","channels":[{"id":3,"name":"Eins","number":1}]}""".toResponseBody())
        }
        val (outcome, _) = store().receive()
        assertEquals(LiveReadOutcome.Failed(409, "live_slots_busy", listOf(3L)), outcome)
        assertEquals(1, asked.get())
    }

    @Test
    fun aNetworkBreakKeepsTheBytesThatCame() {
        answer = { Response.Builder().code(200).message("OK").body(breaking(BODY.copyOf(100))) }
        val store = store()
        store.keep()
        val (outcome, piece) = store.receive()
        assertEquals(LiveReadOutcome.Failed(), outcome)
        assertArrayEquals(BODY.copyOf(100), store.readAll(piece))
    }

    @Test
    fun aFullStoreEndsTheReception() {
        val store = store(LivePauseLimits(memoryBytes = 100, fileBytes = 64, keepFreeBytes = 1L shl 41, shortBytes = 256, chunkBytes = 16))
        assertTrue(store.keep().short)
        val (outcome, piece) = store.receive()
        assertEquals(LiveReadOutcome.Full, outcome)
        assertArrayEquals(BODY.copyOf(256), store.readAll(piece))
    }

    /** A body that sends [bytes] and then breaks like a lost connection. */
    private fun breaking(bytes: ByteArray): ResponseBody = object : Source {
        private var sent = false

        override fun read(sink: Buffer, byteCount: Long): Long {
            if (sent) throw IOException("connection reset")
            sent = true
            sink.write(bytes)
            return bytes.size.toLong()
        }

        override fun timeout() = Timeout.NONE

        override fun close() = Unit
    }.buffer().asResponseBody(null, -1)

    private companion object {
        const val URL = "https://server.test/api/v1/live/channels/3/stream"
        val BODY = ByteArray(1_000) { (it % 251).toByte() }
    }
}
