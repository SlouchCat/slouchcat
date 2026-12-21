package com.slouchcat.app.tv.livetv

import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** W-3 of the review of 7c: the German of Germany writes «ß» where the Swiss German writes «ss». */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class LiveTvTextsTest {
    private val context: Context get() = ApplicationProvider.getApplicationContext()

    @Test
    @Config(qualifiers = "de-rDE")
    fun theFailedRecordingsAreSaidWithEszettInGermany() {
        assertEquals("Die Aufnahmen ließen sich nicht laden.", context.getString(R.string.tv_liveTv_recordingsFailed))
    }

    @Test
    @Config(qualifiers = "de")
    fun theFailedRecordingsAreSaidWithDoubleSElsewhere() {
        assertEquals("Die Aufnahmen liessen sich nicht laden.", context.getString(R.string.tv_liveTv_recordingsFailed))
    }
}
