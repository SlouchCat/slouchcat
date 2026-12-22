package com.slouchcat.app.mobile.media

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import com.slouchcat.core.design.SlouchcatTheme
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The edges of [CountTabs] when the tabs do not fit: the chosen tab comes into view with the page's
 * margin beside it, not cut by it (N-3 of the review of 7b), and the row fades out where more tabs
 * are (H3 of the design review of 7b).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "w412dp-h915dp")
class CountTabsEdgeTest {
    @get:Rule
    val compose = createComposeRule()

    private fun tabs(first: Int) {
        compose.setContent {
            SlouchcatTheme {
                var chosen by remember { mutableStateOf(first) }
                CountTabs((0 until 12).map { CountTab(it, "Serienregeln $it", count = it, tag = "tab-$it") }, selected = chosen, onSelect = { chosen = it })
            }
        }
        compose.waitForIdle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty()

    @Test
    fun theLastTabComesIntoViewWithTheMarginBesideIt() {
        tabs(first = 11)
        val density = compose.onRoot().fetchSemanticsNode().layoutInfo.density.density
        val width = compose.onRoot().fetchSemanticsNode().boundsInRoot.width
        val tab = compose.onNodeWithTag("tab-11").fetchSemanticsNode().boundsInRoot
        assertTrue("tab $tab within ${width - 16 * density}", tab.right <= width - 16 * density + 1f)
        assertTrue(exists(CountTabKeys.FADE_START))
        assertFalse(exists(CountTabKeys.FADE_END))
    }

    @Test
    fun theFirstTabWithMoreToTheEnd() {
        tabs(first = 0)
        val tab = compose.onNodeWithTag("tab-0").fetchSemanticsNode().boundsInRoot
        val density = compose.onRoot().fetchSemanticsNode().layoutInfo.density.density
        assertTrue("tab $tab after the margin", tab.left >= 16 * density - 1f)
        assertTrue(exists(CountTabKeys.FADE_END))
        assertFalse(exists(CountTabKeys.FADE_START))
    }
}
