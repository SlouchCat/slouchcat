package com.slouchcat.core.player

import android.net.Uri
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.source.LoadEventInfo
import androidx.media3.exoplayer.source.MediaLoadData
import androidx.media3.exoplayer.upstream.DefaultLoadErrorHandlingPolicy
import androidx.media3.exoplayer.upstream.LoadErrorHandlingPolicy
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.IOException

/**
 * The loading rule of a recording (concept 32 package 7 step A, W-1 of the web player's review): a
 * 409 `progress_required` reports and loads again, any other error as Media3 decides.
 * Robolectric: a `DataSpec` holds an Android `Uri`.
 */
@OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class ProgressRequiredPolicyTest {
    private val spec = DataSpec(Uri.parse("http://server.test/api/v1/live/recordings/sessions/s1/seg/3"))

    private fun info(error: IOException, count: Int) =
        LoadErrorHandlingPolicy.LoadErrorInfo(LoadEventInfo(1, spec, spec.uri, emptyMap(), 0, 0, 0), MediaLoadData(C.DATA_TYPE_MEDIA), error, count)

    private fun status(code: Int) = HttpDataSource.InvalidResponseCodeException(code, null, null, emptyMap(), spec, ByteArray(0))

    @Test
    fun aConflictReportsAndLoadsAgainLater() {
        var reports = 0
        val policy = ProgressRequiredPolicy { reports++ }
        assertEquals(ProgressRequiredPolicy.RETRY_MS, policy.getRetryDelayMsFor(info(status(409), 1)))
        assertEquals(2 * ProgressRequiredPolicy.RETRY_MS, policy.getRetryDelayMsFor(info(status(409), 2)))
        assertEquals(2, reports)
        // As many attempts as Media3 gives any load: a playback refused again and again ends with the error.
        assertEquals(DefaultLoadErrorHandlingPolicy().getMinimumLoadableRetryCount(C.DATA_TYPE_MEDIA), policy.getMinimumLoadableRetryCount(C.DATA_TYPE_MEDIA))
    }

    @Test
    fun everyOtherErrorKeepsMedia3sRule() {
        var reports = 0
        val policy = ProgressRequiredPolicy { reports++ }
        val default = DefaultLoadErrorHandlingPolicy()
        for (error in listOf(status(404), status(503), IOException("gone"))) {
            assertEquals(default.getRetryDelayMsFor(info(error, 2)), policy.getRetryDelayMsFor(info(error, 2)))
        }
        assertEquals(0, reports)
    }
}
