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

    private fun problem(code: Int, body: String) =
        HttpDataSource.InvalidResponseCodeException(code, null, null, emptyMap(), spec, body.toByteArray())

    /** W-2 of the review of package 7 step A: only `progress_required` waits for a report. */
    @Test
    fun onlyProgressRequiredWaitsForAReport() {
        var reports = 0
        val refused = mutableListOf<String>()
        val policy = ProgressRequiredPolicy({ reports++ }, { refused += it })
        val required = problem(409, """{"code":"progress_required","status":409,"title":"Conflict"}""")
        assertEquals(ProgressRequiredPolicy.RETRY_MS, policy.getRetryDelayMsFor(info(required, 1)))
        assertEquals(1, reports)
        assertEquals(emptyList<String>(), refused)

        val notPlayable = problem(409, """{"type":"about:blank", "code" : "recording_not_playable","status":409}""")
        val default = DefaultLoadErrorHandlingPolicy()
        assertEquals(default.getRetryDelayMsFor(info(notPlayable, 2)), policy.getRetryDelayMsFor(info(notPlayable, 2)))
        assertEquals("no report for another conflict", 1, reports)
        assertEquals(listOf("recording_not_playable"), refused)
    }

    /** A conflict whose body cannot be read counts as the duty to report (the server's usual 409 of a segment). */
    @Test
    fun aConflictWithoutAReadableBodyCountsAsTheDutyToReport() {
        var reports = 0
        val refused = mutableListOf<String>()
        val policy = ProgressRequiredPolicy({ reports++ }, { refused += it })
        for (body in listOf("", "<html>busy</html>", "{\"status\":409}")) {
            assertEquals(ProgressRequiredPolicy.RETRY_MS, policy.getRetryDelayMsFor(info(problem(409, body), 1)))
        }
        assertEquals(3, reports)
        assertEquals(emptyList<String>(), refused)
    }
}
