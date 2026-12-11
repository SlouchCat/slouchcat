package com.slouchcat.core.player

import okhttp3.Call
import okhttp3.Headers.Companion.toHeaders
import okhttp3.Request
import java.io.IOException
import kotlin.concurrent.thread

/** How one connection of [LivePauseReader] ended. */
sealed interface LiveReadOutcome {
    /** The body ended (a new generation, a slow viewer, the end of the reception). */
    data object Ended : LiveReadOutcome

    /** The pause store is full: the reception ends (12.2). */
    data object Full : LiveReadOutcome

    /**
     * The request failed: [httpStatus] `null` for the network, else the server's refusal with the
     * `code` and the ids of the top-level `channels` of its problem answer.
     */
    data class Failed(val httpStatus: Int? = null, val code: String? = null, val channels: List<Long> = emptyList()) : LiveReadOutcome
}

/** One open connection of [LivePauseReader]. */
class LiveConnection internal constructor(private val call: Call) {
    @Volatile
    internal var canceled = false
    internal var worker: Thread? = null

    /** Ends the connection at once; its outcome is not reported. */
    fun cancel() {
        canceled = true
        call.cancel()
        worker?.interrupt()
    }
}

/**
 * The pause store's own reader (concept 31, 12.1): it takes the stream from the network as fast as
 * it comes, however much the player wants just then, so the server never drops the device as a slow
 * viewer during a pause. One connection is one piece of [store]. It goes through [http] (the shared
 * client of the app with the read timeout of the devices, [LiveTvEngine.liveHttp]); it never asks
 * again itself: [LiveTvController] owns the one sequence of attempts (5.7).
 */
class LivePauseReader(private val http: Call.Factory, private val store: LivePauseStore) {
    /**
     * Opens [url] with [headers] into [piece] on a thread of its own. [onData] once the first bytes
     * are kept; [onDone] with the outcome, unless the connection was canceled or its piece
     * discarded. Both run on the reader's thread. The piece ends with the connection, whatever the
     * outcome.
     */
    fun start(
        url: String,
        headers: Map<String, String>,
        piece: Int,
        onData: () -> Unit = {},
        onDone: (LiveReadOutcome) -> Unit,
    ): LiveConnection {
        val call = http.newCall(Request.Builder().url(url).headers(headers.toHeaders()).build())
        val connection = LiveConnection(call)
        connection.worker = thread(name = "livetv-reader", isDaemon = true) {
            val outcome = try {
                call.execute().use { response ->
                    if (!response.isSuccessful) {
                        val body = response.peekBody(MAX_PROBLEM_BYTES).bytes()
                        LiveReadOutcome.Failed(response.code, LiveTvEngine.problemCode(body), LiveTvEngine.problemChannels(body))
                    } else {
                        pump(response.body.byteStream(), piece, onData)
                    }
                }
            } catch (_: IOException) {
                LiveReadOutcome.Failed()
            }
            store.end(piece)
            if (outcome != null && !connection.canceled) onDone(outcome)
        }
        return connection
    }

    /** Copies the body into [piece]; `null`: the piece was discarded. */
    private fun pump(input: java.io.InputStream, piece: Int, onData: () -> Unit): LiveReadOutcome? {
        val buffer = ByteArray(BUFFER_BYTES)
        var first = true
        while (true) {
            val n = input.read(buffer)
            if (n < 0) return LiveReadOutcome.Ended
            if (n == 0) continue
            if (!store.write(piece, buffer, 0, n)) return if (store.isFull) LiveReadOutcome.Full else null
            if (first) {
                first = false
                onData()
            }
        }
    }

    private companion object {
        const val BUFFER_BYTES = 64 * 1024

        /** A problem answer is small; more of a refusal's body is never read. */
        const val MAX_PROBLEM_BYTES = 64L * 1024
    }
}
