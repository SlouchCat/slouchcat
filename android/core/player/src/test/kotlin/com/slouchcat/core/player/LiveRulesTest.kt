package com.slouchcat.core.player

import android.media.MediaCodecInfo.CodecProfileLevel
import androidx.annotation.OptIn
import androidx.media3.common.PlaybackException
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultLoadControl
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.player.testing.liveChannel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/**
 * The fixed values of live TV in the apps (concept 28 `05` 5.3, `14` 4.8, `16`; AK-L-088, Media3
 * part): read value by value. The capabilities in TS (T-14), the zap ring, the number entry and
 * the tune bucket are pure rules.
 */
@OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
class LiveRulesTest {
    @Test
    fun media3KeepsItsDefaultLoadControlAndPlaysAtSpeedOne() {
        // No own LoadControl: Media3 1.11.1's defaults are the values of the concept (Nachprüfung Nr. 16).
        assertEquals(LiveRules.MEDIA3_START_BUFFER_MS, DefaultLoadControl.DEFAULT_BUFFER_FOR_PLAYBACK_MS)
        assertEquals(LiveRules.MEDIA3_REBUFFER_MS, DefaultLoadControl.DEFAULT_BUFFER_FOR_PLAYBACK_AFTER_REBUFFER_MS)
        assertEquals(LiveRules.MEDIA3_MAX_BUFFER_MS, DefaultLoadControl.DEFAULT_MAX_BUFFER_MS)
        assertEquals(1_000, LiveRules.MEDIA3_START_BUFFER_MS)
        assertEquals(2_000, LiveRules.MEDIA3_REBUFFER_MS)
        assertEquals(50_000, LiveRules.MEDIA3_MAX_BUFFER_MS)
        val config = liveConfiguration()
        assertEquals(1.0f, config.minPlaybackSpeed)
        assertEquals(1.0f, config.maxPlaybackSpeed)
    }

    @Test
    fun aLiveItemCarriesTheLiveConfigurationAndAFileNone() {
        val live = mediaItemOf(EngineMedia(url = "http://server.test/api/v1/live/play/s/1/index.m3u8?lt=x", hls = true, live = true))
        assertEquals(1.0f, live.liveConfiguration.minPlaybackSpeed)
        assertEquals(1.0f, live.liveConfiguration.maxPlaybackSpeed)
        val file = mediaItemOf(EngineMedia(url = "http://server.test/f.mp4", hls = false))
        assertEquals(androidx.media3.common.C.RATE_UNSET, file.liveConfiguration.minPlaybackSpeed)
    }

    @Test
    fun behindTheLiveWindowContinuesOnlyForLiveTv() {
        assertTrue(continuesLive(true, PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW))
        assertFalse(continuesLive(false, PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW))
        assertFalse(continuesLive(true, PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED))
    }

    @Test
    fun theTimesOfTheConcept() {
        assertEquals(10, LiveRules.HEARTBEAT_S)
        assertEquals(30_000L, LiveRules.BACKGROUND_END_MS)
        assertEquals(LiveLoading.Quiet, LiveRules.loading(0))
        assertEquals(LiveLoading.Quiet, LiveRules.loading(499))
        assertEquals(LiveLoading.Spinner, LiveRules.loading(500))
        assertEquals(LiveLoading.Spinner, LiveRules.loading(2_999))
        assertEquals(LiveLoading.Slow, LiveRules.loading(3_000))
        assertEquals(5_000L, LiveRules.BANNER_MS)
        assertEquals(2_000L, LiveRules.NUMBER_COMMIT_MS)
    }

    private fun tv(vararg mimes: String, passthrough: Set<String> = emptySet()) = DeviceFacts(
        decoders = mimes.map { mime -> DecoderInfo(mime, if (mime == "video/hevc") setOf(CodecProfileLevel.HEVCProfileMain10) else emptySet()) },
        passthrough = passthrough,
        outputChannels = 2,
        display = DisplayInfo(1920, 1080),
        type = DeviceType.Tv,
        name = "Test-TV",
    )

    @Test
    fun aTvReportsWhatItPlaysInTs() {
        val caps = LiveRules.capabilities(
            tv("video/avc", "video/hevc", "video/mpeg2", "video/av01", "audio/mp4a-latm", "audio/mpeg", "audio/mpeg-L2", "audio/opus", passthrough = setOf("ac3", "eac3")),
        )
        // AV1 is no codec of TS; Opus neither.
        assertEquals(listOf("h264", "hevc", "mpeg2video"), caps.video)
        assertEquals(listOf("aac", "aac_latm", "mp3", "mp2", "ac3", "eac3"), caps.audio)
        assertEquals(listOf("ts"), caps.containers)
        assertEquals(listOf("dvb_subtitle"), caps.subtitles)
        assertEquals(true, caps.interlacedOk)
        assertEquals(PlaybackCapabilities.Hls.MSE, caps.hls)
        assertEquals(PlaybackCapabilities.Type.TV, caps.type)
        assertNull(caps.selectsTracks)
    }

    @Test
    fun withoutALayerTwoDecoderNoMp2AndWithoutAacNoLatm() {
        val caps = LiveRules.capabilities(tv("video/avc", "audio/mpeg"))
        assertEquals(listOf("h264"), caps.video)
        assertEquals(listOf("mp3"), caps.audio)
        val stereo = LiveRules.capabilities(tv("video/avc", "audio/mp4a-latm", "audio/mpeg-L2", passthrough = setOf("ac3")), AudioSetting.Stereo)
        assertEquals(listOf("aac", "aac_latm", "mp2"), stereo.audio)
    }

    @Test
    fun aNarrowingTakesAway() {
        val caps = LiveRules.capabilities(tv("video/avc", "video/mpeg2", "audio/mp4a-latm"), narrowing = Narrowing(video = setOf("mpeg2video"), audio = setOf("aac_latm")))
        assertEquals(listOf("h264"), caps.video)
        assertEquals(listOf("aac"), caps.audio)
    }

    @Test
    fun theZapListIsARing() {
        val list = (1L..3L).map { liveChannel(it) }
        assertEquals(ZapStep(list[1], false), LiveRules.step(list, 1, 1))
        assertEquals(ZapStep(list[0], true), LiveRules.step(list, 3, 1))
        assertEquals(ZapStep(list[2], true), LiveRules.step(list, 1, -1))
        // Not in the list: its beginning, or its end backwards.
        assertEquals(ZapStep(list[0], false), LiveRules.step(list, 9, 1))
        assertEquals(ZapStep(list[2], false), LiveRules.step(list, 9, -1))
        assertNull(LiveRules.step(emptyList(), 1, 1))
    }

    @Test
    fun aNumberSwitchesAtOnceWhenNoLongerNumberBeginsWithIt() {
        val numbers = listOf(1, 2, 11, 12, 120, 812)
        val one = NumberEntry().add(1)
        assertFalse(one.complete(numbers))
        val twelve = one.add(2)
        assertFalse(twelve.complete(numbers))
        assertTrue(twelve.add(0).complete(numbers))
        assertTrue(NumberEntry().add(2).complete(numbers))
        // Four digits at most; a fifth starts again.
        val four = NumberEntry("1234")
        assertTrue(four.complete(numbers))
        assertEquals("5", four.add(5).digits)
        val channels = listOf(liveChannel(7, number = 12), liveChannel(8, number = 120))
        assertEquals(7L, twelve.match(channels)?.id)
        assertNull(NumberEntry().add(9).match(channels))
    }

    @Test
    fun theBucketAllowsFiveAndThenOneASecond() {
        var now = 0L
        val bucket = TuneBucket({ now })
        repeat(5) {
            assertEquals(0L, bucket.waitMs())
            bucket.take()
        }
        assertEquals(1_000L, bucket.waitMs())
        now += 400
        assertEquals(600L, bucket.waitMs())
        now += 600
        assertEquals(0L, bucket.waitMs())
    }
}
