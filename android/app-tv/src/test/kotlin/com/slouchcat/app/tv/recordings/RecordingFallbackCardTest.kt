package com.slouchcat.app.tv.recordings

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.text.TextLayoutResult
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.strings.R
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * W-2 of the design review of 7c, with the real measure of the text (native graphics): every word
 * of a state (the recordings and the series rules) on the fallback card stands whole, in German and
 * English, at 100 % and 130 % font: no ellipsis, no line cut inside a word, inside the card.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class RecordingFallbackCardTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)

    private val states = LiveRecordingState.entries.filter { it != LiveRecordingState.UNKNOWN_DEFAULT_OPEN_API }
    private val rules = listOf(
        R.string.liveTv_recordings_rule_state_active,
        R.string.liveTv_recordings_rule_state_resting,
        R.string.liveTv_recordings_rule_state_channelMissing,
        R.string.liveTv_recordings_rule_state_limitReached,
        R.string.liveTv_recordings_rule_state_notRunHere,
    )

    @Composable
    private fun Card(n: String, badge: StateBadge) {
        Box {
            RecordingFallbackCard(
                logo = null,
                overline = "SRF 1",
                title = "Tagesschau",
                line = "20. Nov. · 60 Min.",
                said = badge.text,
                badge = badge,
                progress = PROGRESS,
                onClick = {},
                modifier = Modifier.testTag("card-$n"),
            )
        }
    }

    /** Every word on a fallback card (a row of the page «Aufnahmen» or the area). */
    private fun showAll(): List<String> {
        val words = mutableListOf<String>()
        remote.show {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                run {
                    var n = 0
                    val prefix = "wide"
                    for (state in states) {
                        val badge = checkNotNull(stateBadge(state))
                        words += badge.text
                        Card("$prefix-${n++}", badge)
                    }
                    for (rule in rules) {
                        val word = stringResource(rule)
                        words += word
                        Card("$prefix-${n++}", ruleBadge(com.slouchcat.core.browse.recordings.RuleState(rule, rule, rule == rules.first()), word))
                    }
                }
            }
        }
        return words.distinct()
    }

    private fun layout(node: SemanticsNode): TextLayoutResult {
        val results = mutableListOf<TextLayoutResult>()
        node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(results)
        return results.single()
    }

    private fun assertWhole() {
        val words = showAll()
        for (word in words) {
            val nodes = compose.onAllNodes(SemanticsMatcher("text $word") { node -> node.config.getOrNull(SemanticsProperties.Text)?.any { it.text == word } == true } and hasAnyAncestor(SemanticsMatcher("a card") { it.config.getOrNull(SemanticsProperties.TestTag)?.startsWith("card-") == true }), useUnmergedTree = true).fetchSemanticsNodes()
            assertTrue("$word is not on a card", nodes.isNotEmpty())
            for (node in nodes) {
                val card = generateSequence(node.parent) { it.parent }.first { it.config.getOrNull(SemanticsProperties.TestTag)?.startsWith("card-") == true }
                val shape = card.config[SemanticsProperties.TestTag]
                val result = layout(node)
                assertTrue("«$word» is cut ($shape): ${result.lineCount} lines", !result.hasVisualOverflow)
                for (line in 0 until result.lineCount - 1) {
                    val end = result.getLineEnd(line)
                    assertTrue("«$word» breaks inside a word after «${word.take(end)}» ($shape)", word[end - 1].isWhitespace() || word.getOrNull(end)?.isWhitespace() == true)
                }
                val inner = card.boundsInRoot
                val text = node.boundsInRoot
                assertTrue("«$word» $text leaves its card $inner ($shape)", text.left >= inner.left && text.right <= inner.right && text.top >= inner.top && text.bottom <= inner.bottom)
            }
        }
        // The card names the state for a screen reader as well.
        assertTrue(compose.onAllNodes(hasTestTag("card-wide-0")).fetchSemanticsNodes().isNotEmpty())
    }

    @Test
    @Config(qualifiers = "+de")
    fun everyWordOfAStateStandsWholeInGerman() {
        assertWhole()
    }

    @Test
    @Config(qualifiers = "+en")
    fun everyWordOfAStateStandsWholeInEnglish() {
        assertWhole()
    }

    @Test
    @Config(qualifiers = "+de", fontScale = LARGE)
    fun everyWordOfAStateStandsWholeInGermanWithALargeFont() {
        assertWhole()
    }

    @Test
    @Config(qualifiers = "+en", fontScale = LARGE)
    fun everyWordOfAStateStandsWholeInEnglishWithALargeFont() {
        assertWhole()
    }

    private companion object {
        const val LARGE = 1.3f
        const val PROGRESS = 0.3f
    }
}
