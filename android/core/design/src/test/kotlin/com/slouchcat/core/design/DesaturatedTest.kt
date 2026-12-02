package com.slouchcat.core.design

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** [desaturated]: «ausgegraut» leaves no colour, and off it changes nothing. */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = "w412dp-h915dp")
class DesaturatedTest {
    @get:Rule
    val compose = createComposeRule()

    private fun pixels(tag: String) = compose.onNodeWithTag(tag).captureToImage().asAndroidBitmap().let { b ->
        IntArray(b.width * b.height).also { b.getPixels(it, 0, b.width, 0, 0, b.width, b.height) }
    }

    private fun Int.grey(): Boolean {
        val r = this shr 16 and 0xFF
        val g = this shr 8 and 0xFF
        val b = this and 0xFF
        return maxOf(r, g, b) - minOf(r, g, b) <= 2
    }

    @Test
    fun onLeavesNoColourAndOffKeepsIt() {
        compose.setContent {
            SlouchcatTheme {
                val accent = SlouchcatTheme.colors.accent
                Row {
                    androidx.compose.foundation.layout.Box(Modifier.testTag("grey").desaturated().size(24.dp).background(accent))
                    androidx.compose.foundation.layout.Box(Modifier.testTag("colour").desaturated(on = false).size(24.dp).background(accent))
                }
            }
        }
        assertTrue(pixels("grey").all { it.grey() })
        assertFalse(pixels("colour").all { it.grey() })
    }
}
