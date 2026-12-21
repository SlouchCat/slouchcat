package com.slouchcat.app.mobile.livetv

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import com.slouchcat.app.mobile.recordings.RecordingDetailEvents
import com.slouchcat.app.mobile.recordings.RecordingDetailKeys
import com.slouchcat.app.mobile.recordings.RecordingLinks
import com.slouchcat.app.mobile.recordings.RecordingScreen
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingUiState
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.design.SlouchcatColors
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import kotlin.math.abs

/**
 * H-e of the review of 7b: the tones of H1 and H11 as drawn, not a constant against itself.
 * «Zuletzt gesehen» in the channel list is drawn neutral (the secondary text colour, no accent);
 * «Aufnahme beenden» in the details is drawn in the danger colour. Native graphics, a dense screen.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "w412dp-h915dp-xxhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ToneUseTest {
    @get:Rule
    val compose = createComposeRule()

    private lateinit var colors: SlouchcatColors

    private fun pixels(node: SemanticsNodeInteraction): IntArray {
        val bitmap = node.captureToImage().asAndroidBitmap()
        return IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
    }

    /** Whether some pixel has [color] (within a few steps of each channel, fully opaque). */
    private fun IntArray.has(color: Color): Boolean {
        val want = color.toArgb()
        fun near(a: Int, b: Int, shift: Int) = abs((a shr shift and 0xFF) - (b shr shift and 0xFF)) <= 6
        return any { it ushr 24 == 0xFF && near(it, want, 16) && near(it, want, 8) && near(it, want, 0) }
    }

    @Test
    fun lastWatchedIsDrawnNeutral() {
        compose.setContent {
            SlouchcatTheme {
                colors = SlouchcatTheme.colors
                LiveTvScreen(readyUi().copy(listOnly = true, remembered = CHANNELS.first().id), RecordedLiveTv(), surface = {}, CLOCK, logo = { null }, LiveTvGuideUi(), RecordedGuide())
            }
        }
        compose.waitForIdle()
        val drawn = pixels(compose.onNodeWithTag(LiveTvListKeys.LAST_WATCHED, useUnmergedTree = true))
        assertTrue("the word and the sign in the secondary text colour", drawn.has(colors.tx2))
        assertFalse("no accent", drawn.has(colors.accent))
        assertFalse("no success colour", drawn.has(colors.ok))
    }

    @Test
    fun stoppingARecordingIsDrawnAsADanger() {
        val events = object : RecordingDetailEvents {
            override fun onRetry() = Unit
            override fun onStop() = Unit
            override fun onDelete() = Unit
            override fun onMatch() = Unit
        }
        val state = RecordingUiState(recording = Loadable.Ready(liveRecording(2, LiveRecordingState.LiveRecordingStateRecording)))
        compose.setContent {
            SlouchcatTheme {
                colors = SlouchcatTheme.colors
                RecordingScreen(state, images = null, RecordingLinks(back = {}, bar = {}), events)
            }
        }
        compose.waitForIdle()
        val drawn = pixels(compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.STOP)))
        assertTrue("the danger colour", drawn.has(colors.danger))
        assertFalse("no accent", drawn.has(colors.accent))
    }
}
