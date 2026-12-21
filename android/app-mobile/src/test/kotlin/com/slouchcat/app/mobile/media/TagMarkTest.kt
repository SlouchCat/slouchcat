package com.slouchcat.app.mobile.media

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.app.mobile.livetv.s
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * K-2 of the design review of 7b: the state word on the cover of a recording's card stands on one
 * line on a phone of 412 dp at 200 % font («Abgeschlossen», «Fehlgeschlagen»); from 150 % the mark
 * is its word alone, below it keeps its sign. Native graphics, so the text is measured as drawn.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class TagMarkTest {
    @get:Rule
    val compose = createComposeRule()

    /** The cover of a card in the grid «Fertig» at 412 dp: two columns, 16 dp gutter, 12 dp gap. */
    private val cover = ((412 - 2 * 16 - 12) / 2).dp

    private fun lines(word: String): Int {
        val layouts = mutableListOf<TextLayoutResult>()
        compose.onNode(hasText(word), useUnmergedTree = true).fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layouts)
        return layouts.single().lineCount
    }

    private fun check() {
        val words = listOf(R.string.liveTv_recordings_state_completed to SlouchcatIcon.Check, R.string.liveTv_recordings_state_failed to SlouchcatIcon.Alert)
        compose.setContent {
            SlouchcatTheme {
                androidx.compose.foundation.layout.Column {
                    words.forEach { (word, icon) -> Box(Modifier.width(cover)) { TagMark(CardTag(s(word), icon), Modifier.padding(6.dp)) } }
                }
            }
        }
        compose.waitForIdle()
        words.forEach { (word, _) -> assertEquals("«${s(word)}» on one line", 1, lines(s(word))) }
    }

    @Test @Config(qualifiers = GERMAN_PHONE)
    fun theStateWordIsOneLineAt100() = check()

    @Test @Config(qualifiers = GERMAN_PHONE, fontScale = 2f)
    fun theStateWordIsOneLineAt200() = check()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theStateWordIsOneLineAt200InEnglish() = check()

    private companion object {
        /** The words of the review are German: «Abgeschlossen», «Fehlgeschlagen». */
        const val GERMAN_PHONE = "de-$PHONE"
    }

    /** The sign goes from 150 % font; at 100 % and 130 % the mark stays as it was (the library's «✓ Gesehen» too). */
    @Test
    fun theSignGoesFrom150() {
        assertTrue(tagMarkIcon(1f))
        assertTrue(tagMarkIcon(1.3f))
        assertFalse(tagMarkIcon(1.5f))
        assertFalse(tagMarkIcon(2f))
    }
}
