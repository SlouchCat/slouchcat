package com.slouchcat.core.player

import android.net.Uri
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.ExoPlaybackException
import androidx.media3.exoplayer.source.LoadEventInfo
import androidx.media3.exoplayer.source.MediaLoadData
import androidx.media3.exoplayer.upstream.LoadErrorHandlingPolicy
import androidx.test.core.app.ApplicationProvider
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper
import java.io.IOException
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

/** Concept 31, 5.7, 11.2 and 12.1: what the live TV engine makes of Media3's failures its one attempt and the lag the server names. */
@androidx.annotation.OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvEngineTest {
    private val spec = DataSpec(Uri.parse("https://server.test/api/v1/live/channels/3/stream"))

    private fun refusal(status: Int, body: String) = ExoPlaybackException.createForSource(
        HttpDataSource.InvalidResponseCodeException(status, "refused", null, emptyMap(), spec, body.encodeToByteArray()),
        PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS,
    )

    private fun decoder(mime: String, code: Int) = ExoPlaybackException.createForRenderer(
        IllegalStateException("decoder"),
        "renderer",
        0,
        Format.Builder().setSampleMimeType(mime).build(),
        C.FORMAT_HANDLED,
        false,
        code,
    )

    @Test
    fun aRefusalOfTheServerCarriesItsStatusAndCode() {
        val busy = """{"type":"about:blank","title":"Conflict","status":409,"code":"live_slots_busy"}"""
        assertEquals(LiveTvEvent.Failed(EngineFailure.Refused, 409, "live_slots_busy"), LiveTvEngine.failure(refusal(409, busy)))
        // A body that is no problem answer: the status alone.
        assertEquals(LiveTvEvent.Failed(EngineFailure.Refused, 409, null), LiveTvEngine.failure(refusal(409, "<html>busy</html>")))
        // Contract 1.59.0: the channels that run without a new slot, top-level.
        val running = """{"status":409,"code":"live_slots_busy","channels":[{"id":3,"name":"A"},{"id":"x"},{"id":5,"name":"B"}]}"""
        assertEquals(LiveTvEvent.Failed(EngineFailure.Refused, 409, "live_slots_busy", listOf(3, 5)), LiveTvEngine.failure(refusal(409, running)))
        assertEquals(LiveTvEvent.Failed(EngineFailure.Refused, 429, "live_too_many_requests"), LiveTvEngine.failure(refusal(429, """{"code":"live_too_many_requests"}""")))
    }

    @Test
    fun aDecoderFailureNamesTheTrackItFailedOn() {
        assertEquals(
            LiveTvEvent.Failed(EngineFailure.VideoDecoder),
            LiveTvEngine.failure(decoder(MimeTypes.VIDEO_H264, PlaybackException.ERROR_CODE_DECODER_INIT_FAILED)),
        )
        assertEquals(
            LiveTvEvent.Failed(EngineFailure.AudioDecoder),
            LiveTvEngine.failure(decoder(MimeTypes.AUDIO_AC3, PlaybackException.ERROR_CODE_DECODING_FORMAT_UNSUPPORTED)),
        )
        val container = ExoPlaybackException.createForSource(IOException("bad"), PlaybackException.ERROR_CODE_PARSING_CONTAINER_MALFORMED)
        assertEquals(LiveTvEvent.Failed(EngineFailure.Container), LiveTvEngine.failure(container))
        val network = ExoPlaybackException.createForSource(IOException("gone"), PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED)
        assertEquals(LiveTvEvent.Failed(EngineFailure.Network), LiveTvEngine.failure(network))
    }

    @Test
    fun theLoadPolicyNeverRetries() {
        for (count in 1..6) {
            val info = LoadErrorHandlingPolicy.LoadErrorInfo(LoadEventInfo(0, spec, 0), MediaLoadData(C.DATA_TYPE_MEDIA), IOException("gone"), count)
            assertEquals(C.TIME_UNSET, LiveTvEngine.NO_RETRY.getRetryDelayMsFor(info))
        }
    }

    @Test
    fun aFailedRequestIsAskedOnceAndReportedAtOnce() {
        // The policy is installed: a 500 comes back as the failure of that request after one request.
        val asked = AtomicInteger()
        val http = OkHttpClient.Builder().addInterceptor { chain ->
            asked.incrementAndGet()
            Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1).code(500).message("down")
                .body("".toResponseBody()).build()
        }.build()
        val engine = LiveTvEngine(ApplicationProvider.getApplicationContext(), http)
        val seen = CopyOnWriteArrayList<LiveTvSignal>()
        val collector = CoroutineScope(Dispatchers.Unconfined).launch { engine.events.collect { seen += it } }
        engine.open("https://server.test/api/v1/live/channels/3/stream", 1)
        var waited = 0L
        while (seen.none { it.event is LiveTvEvent.Failed } && waited < WAIT_MS) {
            ShadowLooper.idleMainLooper(STEP_MS, TimeUnit.MILLISECONDS)
            Thread.sleep(STEP_MS)
            waited += STEP_MS
        }
        val failed = seen.firstOrNull { it.event is LiveTvEvent.Failed }
        assertNotNull("no failure within $WAIT_MS ms, asked ${asked.get()} times", failed)
        assertEquals(1, asked.get())
        assertEquals(LiveTvSignal(1, LiveTvEvent.Failed(EngineFailure.Refused, 500, null)), failed)
        collector.cancel()
        engine.release()
    }

    @Test
    fun theAnswerOfTheServerSaysHowFarBehindLiveTheRequestStarts() {
        // Contract 1.59.0: X-Slouchcat-Live-Behind, whole seconds, 0 live; it goes to the controller with its request.
        val http = OkHttpClient.Builder().addInterceptor { chain ->
            Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1).code(200).message("ok")
                .header(LiveTvEngine.BEHIND_HEADER, "42").body(ByteArray(188).toResponseBody()).build()
        }.build()
        val engine = LiveTvEngine(ApplicationProvider.getApplicationContext(), http)
        val seen = CopyOnWriteArrayList<LiveTvSignal>()
        val collector = CoroutineScope(Dispatchers.Unconfined).launch { engine.events.collect { seen += it } }
        engine.open("https://server.test/api/v1/live/channels/3/stream", 2, mapOf(LiveTvController.PLAYER_HEADER to "p-1"))
        var waited = 0L
        while (seen.none { it.event is LiveTvEvent.Answered } && waited < WAIT_MS) {
            ShadowLooper.idleMainLooper(STEP_MS, TimeUnit.MILLISECONDS)
            Thread.sleep(STEP_MS)
            waited += STEP_MS
        }
        assertEquals(LiveTvSignal(2, LiveTvEvent.Answered(42)), seen.firstOrNull { it.event is LiveTvEvent.Answered })
        collector.cancel()
        engine.release()
    }

    @Test
    fun aMissingOrUnreadableLagIsLive() {
        assertEquals(0L, LiveTvEngine.behindSeconds(emptyMap()))
        assertEquals(0L, LiveTvEngine.behindSeconds(mapOf("x-slouchcat-live-behind" to listOf("soon"))))
        assertEquals(0L, LiveTvEngine.behindSeconds(mapOf("X-Slouchcat-Live-Behind" to listOf("-3"))))
        assertEquals(7L, LiveTvEngine.behindSeconds(mapOf("x-slouchcat-live-behind" to listOf(" 7"))))
    }

    @Test
    fun aPauseIsLongerThanTheReadTimeoutOnlyBecauseTheServerSendsEverySecond() {
        // 12: in a pause the open request carries one null packet per second; the read timeout of the
        // devices must stay well above that, and the request has no limit as a whole.
        val http = LiveTvEngine.liveHttp(OkHttpClient())
        assertEquals(LiveTvBuffering.READ_TIMEOUT.toMillis().toInt(), http.readTimeoutMillis)
        assertEquals(0, http.callTimeoutMillis)
        assertTrue(http.readTimeoutMillis >= 10 * 1_000)
    }

    private companion object {
        const val STEP_MS = 10L
        const val WAIT_MS = 5_000L
    }
}
