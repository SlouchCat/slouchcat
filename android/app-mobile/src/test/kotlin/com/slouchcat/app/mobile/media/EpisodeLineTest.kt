package com.slouchcat.app.mobile.media

import androidx.compose.foundation.layout.padding
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatTheme
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The line of an episode (W6 of the design review of 7b): from a font of 150 % or with little room
 * beside the still the text goes below the still and the actions; at 100 % on a phone of usual
 * width it stays beside the still, as on the title page before.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class EpisodeLineTest {
    @get:Rule
    val compose = createComposeRule()

    private fun show() {
        compose.setContent {
            SlouchcatTheme {
                EpisodeLine(
                    title = "S01E03 · The long title of an episode",
                    still = {},
                    meta = "45 min",
                    modifier = Modifier.padding(horizontal = 16.dp),
                    actions = { SlouchcatIconButton(SlouchcatIcon.Play, "Play", onClick = {}) },
                )
            }
        }
        compose.waitForIdle()
    }

    private fun bounds(tag: String) = compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

    @Test @Config(qualifiers = "w412dp-h915dp")
    fun atAUsualFontTheTextStandsBesideTheStill() {
        show()
        val still = bounds(EpisodeLineKeys.STILL)
        val text = bounds(EpisodeLineKeys.TEXT)
        assertTrue("beside: $still, $text", text.left >= still.right && text.top < still.bottom)
    }

    @Test @Config(qualifiers = "w412dp-h915dp", fontScale = 2f)
    fun atALargeFontTheTextGoesBelowTheStill() {
        show()
        val still = bounds(EpisodeLineKeys.STILL)
        val text = bounds(EpisodeLineKeys.TEXT)
        assertTrue("below: $still, $text", text.top >= still.bottom && text.left <= still.left + 1f)
    }

    @Test
    fun theThreshold() {
        assertFalse("412 dp phone at 100 %", episodeStacked(364.dp, 136.dp, 1f))
        assertFalse("360 dp phone at 100 %", episodeStacked(312.dp, 136.dp, 1f))
        assertFalse("130 %", episodeStacked(364.dp, 136.dp, 1.3f))
        assertTrue("150 %", episodeStacked(364.dp, 136.dp, 1.5f))
        assertTrue("narrow", episodeStacked(300.dp, 136.dp, 1f))
    }
}
