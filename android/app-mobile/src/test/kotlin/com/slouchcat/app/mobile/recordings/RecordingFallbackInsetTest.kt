package com.slouchcat.app.mobile.recordings

import android.content.Context
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.recordingStateRes
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.design.SlouchcatTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** W4 of the design review of 7b: the logo of the fallback card stands below the state word on the cover, never under it. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingFallbackInsetTest {
    @get:Rule
    val compose = createComposeRule()

    private fun card(state: LiveRecordingState) {
        compose.setContent { SlouchcatTheme { Box(Modifier.width(160.dp)) { RecordingCard(liveRecording(1, state = state), images = null, onClick = {}) } } }
        compose.waitForIdle()
    }

    private fun top(tag: String) = compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

    @Test @Config(qualifiers = PHONE)
    fun theContentStartsBelowTheStateWord() {
        card(LiveRecordingState.LiveRecordingStateFailed)
        val word = ApplicationProvider.getApplicationContext<Context>().getString(requireNotNull(recordingStateRes(LiveRecordingState.LiveRecordingStateFailed)))
        val mark = compose.onNode(hasText(word), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val content = top(RECORDING_FALLBACK_CONTENT_TAG)
        assertTrue("content $content below the word $mark", content.top >= mark.bottom)
    }

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theContentStartsBelowTheStateWordAtALargeFont() = theContentStartsBelowTheStateWord()

    @Test @Config(qualifiers = PHONE)
    fun withoutAStateWordNoRoomIsKept() {
        compose.setContent { SlouchcatTheme { Box(Modifier.width(160.dp)) { RecordingFallback(null, "SRF 1", "Lokalsport", "45 Min.") } } }
        compose.waitForIdle()
        // The card's tag lies inside its padding: no room kept above the logo.
        assertEquals(top(RECORDING_FALLBACK_TAG).top, top(RECORDING_FALLBACK_CONTENT_TAG).top, 0.5f)
    }
}
