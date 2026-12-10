package com.slouchcat.core.player

import androidx.media3.extractor.ts.DefaultTsPayloadReaderFactory
import androidx.media3.extractor.ts.TsExtractor
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.Duration

/**
 * Concept 31, 11.2 and 5.7: the settings of the live TV player. Robolectric: Media3's extractor
 * factory reads `Uri.EMPTY`.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvBufferingTest {
    @Test
    fun theBufferStartsAtThreeHundredMillisecondsAndWaitsForOneSecondAfterADropout() {
        assertEquals(300, LiveTvBuffering.START_MS)
        assertEquals(1_000, LiveTvBuffering.AFTER_REBUFFER_MS)
        assertEquals(10_000, LiveTvBuffering.MAX_BUFFER_MS)
        // Media3 checks the order of the four values when it builds the load control.
        LiveTvEngine.liveLoadControl()
    }

    @Test
    fun theTsReaderTakesIFramesWithoutIdrAndThePlayerStaysInTheForeground() {
        assertEquals(DefaultTsPayloadReaderFactory.FLAG_ALLOW_NON_IDR_KEYFRAMES, LiveTvBuffering.TS_FLAGS)
        assertTrue(LiveTvBuffering.FOREGROUND_MODE)
    }

    @Test
    fun theTypeIsFixedToMpegTs() {
        val extractors = LiveTvEngine.liveExtractors().createExtractors()
        assertEquals(1, extractors.size)
        assertTrue(extractors.single().underlyingImplementation is TsExtractor)
    }

    @Test
    fun theRequestWaitsFifteenSecondsForDataWithoutALimitForTheWholeCall() {
        val credentials = Interceptor { chain -> chain.proceed(chain.request()) }
        val shared = OkHttpClient.Builder().readTimeout(Duration.ofSeconds(30)).addNetworkInterceptor(credentials).build()
        val live = LiveTvEngine.liveHttp(shared)
        assertEquals(15_000, live.readTimeoutMillis)
        assertEquals(0, live.callTimeoutMillis)
        // The shared client's headers and bearer token stay (its interceptors).
        assertEquals(listOf(credentials), live.networkInterceptors)
        assertEquals(30_000, shared.readTimeoutMillis)
    }

    @Test
    fun theCodeOfTheServersProblemAnswerIsRead() {
        val body = """{"type":"about:blank","title":"Conflict","status":409,"code":"live_slots_busy"}""".encodeToByteArray()
        assertEquals("live_slots_busy", LiveTvEngine.problemCode(body))
        assertNull(LiveTvEngine.problemCode("<html>busy</html>".encodeToByteArray()))
        assertNull(LiveTvEngine.problemCode("""{"code":409}""".encodeToByteArray()))
    }
}
