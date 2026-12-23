package com.slouchcat.core.design

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertHeightIsAtLeast
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.assertTouchHeightIsEqualTo
import androidx.compose.ui.test.assertWidthIsAtLeast
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** The building blocks: tap targets of 48 dp (K27 3.2), labels for the screen reader, states. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "w412dp-h915dp")
class ComponentsTest {
    @get:Rule
    val compose = createComposeRule()

    /** The label alone stands in the middle; with the tick both do, as one group, also at 200 %. */
    @Test @Config(fontScale = 2f)
    fun aCenteredChipKeepsItsContentInTheMiddle() {
        var selected by mutableStateOf(false)
        compose.setContent {
            SlouchcatTheme {
                SlouchcatChip("Only here in the network", selected, onClick = {}, modifier = Modifier.width(180.dp), icon = SlouchcatIcon.Check, centered = true)
            }
        }
        val label = compose.onNodeWithText("Only here in the network", useUnmergedTree = true)
        val before = label.fetchSemanticsNode().boundsInRoot
        val chip = compose.onNodeWithText("Only here in the network").fetchSemanticsNode().boundsInRoot
        assertTrue("room above the label", before.top - chip.top >= 8f)
        assertTrue("room below the label", chip.bottom - before.bottom >= 8f)
        assertEquals("the label in the middle", chip.center.x, before.center.x, 1f)
        selected = true
        compose.waitForIdle()
        // The tick (18 dp and a gap of 8 dp) belongs to the group.
        val after = label.fetchSemanticsNode().boundsInRoot
        assertEquals("one group in the middle", chip.center.x, (after.left - 26f + after.right) / 2, 1f)
    }

    @Test
    fun buttonsAreAtLeast48dp() {
        var clicks = 0
        compose.setContent {
            SlouchcatTheme {
                Column {
                    for (kind in ButtonKind.entries) SlouchcatButton("Button $kind", onClick = { clicks++ }, kind = kind)
                    SlouchcatButton("Small", onClick = {}, small = true)
                    SlouchcatIconButton(SlouchcatIcon.Back, contentDescription = "Back", onClick = { clicks++ })
                    SlouchcatChip("Chip", selected = false, onClick = {})
                }
            }
        }
        for (kind in ButtonKind.entries) {
            compose.onNodeWithText("Button $kind").assertHeightIsAtLeast(48.dp).assertHasClickAction()
        }
        compose.onNodeWithText("Small").assertTouchHeightIsEqualTo(48.dp)
        compose.onNodeWithContentDescription("Back").assertHeightIsAtLeast(48.dp).assertWidthIsAtLeast(48.dp).performClick()
        compose.onNodeWithText("Chip").assertTouchHeightIsEqualTo(48.dp)
        compose.onNodeWithText("Button Primary").performClick()
        assertEquals(2, clicks)
    }

    @Test
    fun aBusyButtonTakesNoSecondTap() {
        var clicks = 0
        compose.setContent { SlouchcatTheme { SlouchcatButton("Wait", onClick = { clicks++ }, busy = true) } }
        compose.onNodeWithText("Wait").performClick()
        assertEquals(0, clicks)
    }

    @Test
    fun theTextFieldIsNamedByItsLabelAndTellsItsError() {
        compose.setContent {
            SlouchcatTheme {
                var value by remember { mutableStateOf("") }
                Column {
                    SlouchcatTextField(value, { value = it }, label = "Address", hint = "The hint")
                    SlouchcatTextField("x", {}, label = "Broken", error = "Wrong")
                }
            }
        }
        compose.onNodeWithText("The hint").assertIsDisplayed()
        // The label belongs to the field's node: no description over the content.
        compose.onNode(hasSetTextAction() and hasText("Address")).assertHeightIsAtLeast(48.dp)
            .assert(SemanticsMatcher.keyNotDefined(SemanticsProperties.ContentDescription))
        compose.onNode(hasSetTextAction() and hasText("Broken")).assert(SemanticsMatcher.expectValue(SemanticsProperties.Error, "Wrong"))
        compose.onNodeWithText("Wrong").assertIsDisplayed()
    }

    @Test
    fun aSwitchRowIsOneSwitch() {
        compose.setContent {
            SlouchcatTheme {
                var on by remember { mutableStateOf(false) }
                SwitchRow("Wifi only", checked = on, onCheckedChange = { on = it }, subtitle = "Downloads")
            }
        }
        compose.onNodeWithText("Wifi only", useUnmergedTree = false).assertIsOff().assertHeightIsAtLeast(48.dp).performClick()
        compose.onNodeWithText("Wifi only").assertIsOn()
    }

    @Test
    fun listRowsNotesBadgesAndTheBar() {
        var back = false
        compose.setContent {
            SlouchcatTheme {
                Column {
                    TopBar("Title", navigationLabel = "Back", onNavigation = { back = true })
                    SectionTitle("Section")
                    ListRow("Row", icon = SlouchcatIcon.Server, subtitle = "Second line", onClick = {})
                    Note("A note", warning = true)
                    Note("Second line of a note", title = "Note title")
                    Badge("Found", tone = BadgeTone.Ok, icon = SlouchcatIcon.Check)
                    EmptyState("Nothing here", body = "Add something")
                    SlouchcatCard { Wordmark("Slouchcat") }
                }
            }
        }
        compose.onNodeWithContentDescription("Back").performClick()
        assertTrue(back)
        compose.onNodeWithText("SECTION").assertIsDisplayed()
        compose.onNodeWithText("Row").assertHeightIsAtLeast(22.dp)
        compose.onNodeWithText("A note").assertIsDisplayed()
        compose.onNodeWithText("Note title").assertIsDisplayed()
        compose.onNodeWithText("Second line of a note").assertIsDisplayed()
        compose.onNodeWithText("Found").assertIsDisplayed()
        compose.onNodeWithText("Nothing here").assertIsDisplayed()
        compose.onNodeWithText("Slouchcat").assertIsDisplayed()
    }

    @Test
    fun aPasswordFieldHidesItsTextAndItsEyeIsAButton() {
        var shown = false
        compose.setContent {
            SlouchcatTheme {
                var visible by remember { mutableStateOf(false) }
                SlouchcatTextField(
                    value = "secret",
                    onValueChange = {},
                    label = "Password",
                    visualTransformation = if (visible) androidx.compose.ui.text.input.VisualTransformation.None else androidx.compose.ui.text.input.PasswordVisualTransformation(),
                    trailing = { SlouchcatIconButton(SlouchcatIcon.Eye, contentDescription = "Show", onClick = { visible = true; shown = true }) },
                )
            }
        }
        compose.onNode(hasSetTextAction() and hasText("Password")).assert(SemanticsMatcher.keyIsDefined(SemanticsProperties.Password))
        compose.onNodeWithContentDescription("Show").assertHeightIsAtLeast(48.dp).performClick()
        assertTrue(shown)
    }

    @Test
    fun anAvatarShowsTheInitial() {
        compose.setContent { SlouchcatTheme { Avatar("lea", accent = "sky") } }
        compose.onNodeWithText("L").assertIsDisplayed()
        assertEquals(SlouchcatTokens.Color.Accent.Sky.Base, ProfileAccents.of("sky").base)
        assertEquals(SlouchcatTokens.Color.Accent.Ember.Base, ProfileAccents.of(null).base)
    }

    /** A text field in a sheet as a dialog from 700 dp: the dialog has a definite width and settles. */
    @Test
    @Config(qualifiers = "w1280dp-h800dp-land")
    fun aSheetWithAFieldSettlesOnAWideScreen() {
        compose.setContent { SlouchcatTheme { SlouchcatSheet("Sheet", onDismiss = {}) { SlouchcatTextField("", {}, label = "Field") } } }
        compose.onNode(hasSetTextAction() and hasText("Field")).assertIsDisplayed()
    }

    /** Concept 32, 14.8: a sheet in full height fills the phone; without it a sheet stays as high as its content. */
    @Test
    fun aSheetInFullHeightFillsThePhone() {
        var full by mutableStateOf(true)
        compose.setContent { SlouchcatTheme { SlouchcatSheet("Sheet", onDismiss = {}, fullHeight = full) { SlouchcatTextField("", {}, label = "Field") } } }
        val pane = SemanticsMatcher.expectValue(SemanticsProperties.PaneTitle, "Sheet")
        compose.onNode(pane).assertHeightIsAtLeast(700.dp)
        full = false
        compose.waitForIdle()
        assertTrue(compose.onNode(pane).fetchSemanticsNode().size.height < with(compose.density) { 300.dp.roundToPx() })
    }

    /** From 700 dp the dialog in full height takes the window's height less the margins. */
    @Test
    @Config(qualifiers = "w1280dp-h800dp-land")
    fun aSheetInFullHeightFillsTheWindowOnAWideScreen() {
        compose.setContent { SlouchcatTheme { SlouchcatSheet("Sheet", onDismiss = {}, fullHeight = true) { SlouchcatTextField("", {}, label = "Field") } } }
        compose.onNode(SemanticsMatcher.expectValue(SemanticsProperties.PaneTitle, "Sheet")).assertHeightIsAtLeast(650.dp)
        compose.onNode(hasSetTextAction() and hasText("Field")).assertIsDisplayed()
    }

    /** A chip that opens a choice («Genre ⌄»): the symbol after the label, one control, 48 dp. */
    @Test
    fun aChipWithATrailingSymbolIsOneControl() {
        var clicks = 0
        compose.setContent { SlouchcatTheme { SlouchcatChip("Genre", selected = true, onClick = { clicks++ }, trailingIcon = SlouchcatIcon.Down) } }
        compose.onNodeWithText("Genre").assertTouchHeightIsEqualTo(48.dp).assertHasClickAction().performClick()
        assertEquals(1, clicks)
    }

    /** A chip that may not be chosen (a rating above the account's ceiling): disabled, a tap does nothing. */
    @Test
    fun aDisabledChipIsNoControl() {
        var clicks = 0
        compose.setContent { SlouchcatTheme { SlouchcatChip("18", selected = false, onClick = { clicks++ }, enabled = false) } }
        compose.onNodeWithText("18").assertIsNotEnabled().performClick()
        assertEquals(0, clicks)
    }

    @Test
    fun everyIconOfTheMockupBuilds() {
        for (icon in SlouchcatIcon.entries) {
            assertEquals(icon.name, 24f, icon.vector.viewportWidth)
        }
    }
}
