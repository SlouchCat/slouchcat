package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.common.StorageCard
import com.slouchcat.app.mobile.common.StorageShare
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.app.mobile.livetv.TABLET
import com.slouchcat.app.mobile.media.CountTab
import com.slouchcat.app.mobile.media.CountTabs
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import androidx.compose.material3.Text
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The building blocks of package 7 (F-5 a, b, e, g; rule 8): tabs with a count, the storage card,
 * the fallback card and the action sheet, each labelled and at least 48 dp, at two widths and 200 % font.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingBlocksTest {
    @get:Rule
    val compose = createComposeRule()

    private val labels = listOf("Fertig", "Läuft gerade", "Geplant", "Serienregeln")

    private fun tabs() {
        compose.setContent {
            SlouchcatTheme {
                var chosen by remember { mutableStateOf(3) }
                CountTabs(labels.mapIndexed { n, label -> CountTab(n, label, count = n + 1, tag = "tab-$n") }, selected = chosen, onSelect = { chosen = it })
            }
        }
        compose.waitForIdle()
    }

    private fun checkTabs() {
        tabs()
        // The chosen last tab is brought into view, also when four tabs do not fit at 200 % font.
        compose.onNodeWithTag("tab-3").assertIsSelected().assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        val tabRoles = compose.onAllNodes(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Tab)).fetchSemanticsNodes()
        assertEquals(4, tabRoles.size)
        compose.onNodeWithTag("tab-0").performClick()
        compose.onNodeWithTag("tab-0").assertIsSelected().assertIsDisplayed()
    }

    @Test @Config(qualifiers = PHONE)
    fun fourTabsPhone() = checkTabs()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun fourTabsPhoneLargeFontScrollToTheChosen() = checkTabs()

    @Test @Config(qualifiers = TABLET)
    fun fourTabsTablet() = checkTabs()

    /** The storage card is one text for the screen reader. */
    @Test @Config(qualifiers = PHONE)
    fun theStorageCardIsOneText() {
        compose.setContent {
            SlouchcatTheme {
                val c = SlouchcatTheme.colors
                StorageCard("41 GB of 50 GB used", listOf(StorageShare(0.8f, c.accent)), top = { Text("41 GB") }, bottom = { Text("9 GB free") })
            }
        }
        compose.onNode(androidx.compose.ui.test.hasContentDescription("41 GB of 50 GB used")).assertIsDisplayed()
    }

    /** The fallback card draws no image and says nothing of its own (the card around it does). */
    @Test @Config(qualifiers = PHONE)
    fun theFallbackCardIsDecorative() {
        compose.setContent { SlouchcatTheme { Box(Modifier.size(120.dp, 180.dp)) { RecordingFallback(null, "SRF 1", "Lokalsport", "19. Dez. · 45 Min.") } } }
        compose.onNodeWithTag(RECORDING_FALLBACK_TAG).assertIsDisplayed()
        assertTrue(compose.onAllNodes(hasText("Lokalsport")).fetchSemanticsNodes().isEmpty())
    }

    private fun sheet(): MutableList<String> {
        val calls = mutableListOf<String>()
        compose.setContent {
            SlouchcatTheme {
                ActionSheet("Geplante Aufnahme", onDismiss = { calls += "dismiss" }) {
                    ActionFacts(listOf("Sender" to "SRF 1"))
                    ActionRow("Aufnahme öffnen", SlouchcatIcon.Info, onClick = { calls += "open" }, tag = "open")
                    ActionRow("Planung entfernen", SlouchcatIcon.Trash, onClick = { calls += "remove" }, danger = true, tag = "remove")
                }
            }
        }
        compose.waitForIdle()
        return calls
    }

    private fun checkSheet() {
        val calls = sheet()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasTestTag("remove")).performClick()
        assertEquals(listOf("remove"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun theActionSheetPhone() = checkSheet()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theActionSheetPhoneLargeFont() = checkSheet()

    @Test @Config(qualifiers = TABLET)
    fun theActionSheetTablet() = checkSheet()
}
