package com.slouchcat.core.player

import androidx.media3.extractor.ts.DefaultTsPayloadReaderFactory
import androidx.media3.extractor.ts.TsExtractor
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.exoplayer.LoadControl
import androidx.media3.exoplayer.analytics.PlayerId
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.source.SinglePeriodTimeline
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
    private val player = PlayerId("live")

    /** The stream over the network (the load control keeps other values for a local file). */
    private val stream = SinglePeriodTimeline(C.TIME_UNSET, false, true, false, null, MediaItem.fromUri("https://server.test/api/v1/live/channels/3/stream"))

    private fun parameters(bufferedMs: Long, rebuffering: Boolean = false) = LoadControl.Parameters(
        player,
        stream,
        MediaSource.MediaPeriodId(stream.getUidOfPeriod(0)),
        0,
        bufferedMs * 1_000,
        1f,
        true,
        rebuffering,
        C.TIME_UNSET,
        C.TIME_UNSET,
    )

    @Test
    fun playStartsAtThreeHundredMillisecondsAndAfterADropoutAtOneSecond() {
        val control = LiveTvEngine.liveLoadControl().also { it.onPrepared(player) }
        assertFalse(control.shouldStartPlayback(parameters(299)))
        assertTrue(control.shouldStartPlayback(parameters(300)))
        assertFalse(control.shouldStartPlayback(parameters(999, rebuffering = true)))
        assertTrue(control.shouldStartPlayback(parameters(1_000, rebuffering = true)))
    }

    @Test
    fun thePlayerReadsWithoutPauseUpToTenSeconds() {
        // The lower bound is the upper one: below it the player always reads (5.4), at it it stops.
        val control = LiveTvEngine.liveLoadControl().also { it.onPrepared(player) }
        assertTrue(control.shouldContinueLoading(parameters(0)))
        assertTrue(control.shouldContinueLoading(parameters(9_999)))
        assertFalse(control.shouldContinueLoading(parameters(10_000)))
    }

    @Test
    fun theTsReaderTakesIFramesWithoutIdr() {
        assertEquals(DefaultTsPayloadReaderFactory.FLAG_ALLOW_NON_IDR_KEYFRAMES, LiveTvBuffering.TS_FLAGS and DefaultTsPayloadReaderFactory.FLAG_ALLOW_NON_IDR_KEYFRAMES)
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
        // One attempt of the controller is one connect.
        assertFalse(live.retryOnConnectionFailure)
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
