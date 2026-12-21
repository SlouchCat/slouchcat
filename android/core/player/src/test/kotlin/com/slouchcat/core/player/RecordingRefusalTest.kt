package com.slouchcat.core.player

import android.net.Uri
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.source.LoadEventInfo
import androidx.media3.exoplayer.source.MediaLoadData
import androidx.media3.exoplayer.upstream.LoadErrorHandlingPolicy
import com.slouchcat.core.player.testing.FakeRecordingCalls
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * N-1 of the second review of package 7 step A: a 409 that is not `progress_required` (the
 * recording cannot be played) fails at once, and the page learns its code from the server's
 * [LiveRecordingPlaybackServer.refusal] through the engine's loading rule. Robolectric: a
 * `DataSpec` holds an Android `Uri`.
 */
@OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingRefusalTest {
    private val spec = DataSpec(Uri.parse("http://server.test/api/v1/live/recordings/sessions/s1/seg/3"))

    private fun info(body: String, count: Int = 1) = LoadErrorHandlingPolicy.LoadErrorInfo(
        LoadEventInfo(1, spec, spec.uri, emptyMap(), 0, 0, 0),
        MediaLoadData(C.DATA_TYPE_MEDIA),
        HttpDataSource.InvalidResponseCodeException(409, null, null, emptyMap(), spec, body.toByteArray()),
        count,
    )

    @Test
    fun aRecordingThatCannotBePlayedFailsAtOnceAndNamesItsCode() = runTest {
        val server = LiveRecordingPlaybackServer(FakeRecordingCalls(), backgroundScope, { 0L })
        assertNull(server.refusal.value)
        val policy = server.engineLoading().policy
        assertEquals(C.TIME_UNSET, policy.getRetryDelayMsFor(info("""{"code":"recording_not_playable","status":409}""")))
        assertEquals("recording_not_playable", server.refusal.value)
    }

    @Test
    fun theDutyToReportStillLoadsAgain() = runTest {
        val server = LiveRecordingPlaybackServer(FakeRecordingCalls(), backgroundScope, { 0L })
        val policy = server.engineLoading().policy
        assertEquals(ProgressRequiredPolicy.RETRY_MS, policy.getRetryDelayMsFor(info("""{"code":"progress_required"}""")))
        assertNull(server.refusal.value)
    }
}
