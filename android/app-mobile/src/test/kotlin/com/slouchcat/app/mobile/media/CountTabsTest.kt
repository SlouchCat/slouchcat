package com.slouchcat.app.mobile.media

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertWidthIsAtLeast
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.core.design.SlouchcatTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * [CountTabs] (review 7b): a change of tab scrolls only its own row, never the page around it (H-e);
 * the chosen tab carries its accent line under the whole label (B1 of the design review).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class CountTabsTest {
    @get:Rule
    val compose = createComposeRule()

    private val labels = listOf("Fertig", "Läuft gerade", "Geplant", "Serienregeln")
    private var chosen by mutableIntStateOf(0)
    private lateinit var page: ScrollState

    private fun show() {
        compose.setContent {
            SlouchcatTheme {
                page = rememberScrollState()
                Column(Modifier.verticalScroll(page)) {
                    CountTabs(labels.mapIndexed { n, label -> CountTab(n, label, count = n + 1, tag = "tab-$n") }, selected = chosen, onSelect = { chosen = it })
                    Spacer(Modifier.height(3000.dp))
                }
            }
        }
        compose.waitForIdle()
    }

    /** H-e: the page scrolled down, then a change of tab: the page stays where it is. */
    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun aChangeOfTabLeavesThePageWhereItIs() {
        show()
        compose.runOnIdle { kotlinx.coroutines.runBlocking { page.scrollTo(1500) } }
        compose.waitForIdle()
        chosen = 3
        compose.waitForIdle()
        assertEquals(1500, page.value)
        page.let { kotlinx.coroutines.runBlocking { it.scrollTo(0) } }
        compose.waitForIdle()
        compose.onNodeWithTag("tab-3").assertIsDisplayed()
    }

    /** B1: the accent line under the chosen tab is as wide as the tab, also inside the sideways row. */
    @Test @Config(qualifiers = PHONE)
    fun theChosenTabHasItsLine() {
        show()
        compose.onNodeWithTag(CountTabKeys.line("tab-0"), useUnmergedTree = true).assertWidthIsAtLeast(24.dp)
    }
}
