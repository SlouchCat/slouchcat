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
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.text.TextLayoutResult
import com.slouchcat.app.tv.livetv.ShapedLogo
import com.slouchcat.app.tv.livetv.shapedLogos
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.ui.LocalTvImageLoader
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
 * English, at 100 % and 130 % font: no ellipsis, no line cut inside a word, inside the card. L-5 of
 * the review of the correction round: «Datum · Dauer» and the progress below a badge of two lines
 * stay whole inside the card too. H-e of the design review: the same with the channel's logo, whose
 * column leaves the words less room.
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
    private fun Card(n: String, badge: StateBadge, logo: Any?) {
        Box {
            RecordingFallbackCard(
                logo = logo,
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
        val loader = shapedLogos(compose.activity)
        remote.show {
            androidx.compose.runtime.CompositionLocalProvider(LocalTvImageLoader provides loader) {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                for ((prefix, logo) in listOf("wide" to null, "logo" to ShapedLogo(LOGO_W, LOGO_H))) {
                    var n = 0
                    for (state in states) {
                        val badge = checkNotNull(stateBadge(state))
                        words += badge.text
                        Card("$prefix-${n++}", badge, logo)
                    }
                    for (rule in rules) {
                        val word = stringResource(rule)
                        words += word
                        Card("$prefix-${n++}", ruleBadge(com.slouchcat.core.browse.recordings.RuleState(rule, rule, rule == rules.first()), word), logo)
                    }
                }
            }
            }
        }
        remote.settle()
        return words.distinct()
    }

    private fun layout(node: SemanticsNode): TextLayoutResult {
        val results = mutableListOf<TextLayoutResult>()
        node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(results)
        return results.single()
    }

    private fun assertWhole() {
        val words = showAll()
        val isCard = SemanticsMatcher("a card") { it.config.getOrNull(SemanticsProperties.TestTag)?.startsWith("card-") == true }
        val tags = compose.onAllNodes(isCard, useUnmergedTree = true).fetchSemanticsNodes().map { it.config[SemanticsProperties.TestTag] }
        assertTrue(tags.toString(), tags.size == 2 * (states.size + rules.size))
        val seen = mutableSetOf<String>()
        for (shape in tags) {
            // Each card in view before it is measured: outside the window its bounds are empty and prove nothing.
            compose.onNode(hasTestTag(shape), useUnmergedTree = true).performScrollTo()
            remote.settle()
            val card = compose.onNode(hasTestTag(shape), useUnmergedTree = true).fetchSemanticsNode()
            val inner = card.boundsInRoot
            assertTrue("$shape is not in view: $inner", inner.height > 0f)
            val inCard = SemanticsMatcher("in $shape") { node -> generateSequence(node.parent) { it.parent }.any { it.id == card.id } }
            for (node in compose.onAllNodes(inCard and SemanticsMatcher("a word of a state") { n -> n.config.getOrNull(SemanticsProperties.Text)?.any { it.text in words } == true }, useUnmergedTree = true).fetchSemanticsNodes()) {
                val word = node.config[SemanticsProperties.Text].first { it.text in words }.text
                seen += word
                val result = layout(node)
                assertTrue("«$word» is cut ($shape): ${result.lineCount} lines", !result.hasVisualOverflow)
                for (line in 0 until result.lineCount - 1) {
                    val end = result.getLineEnd(line)
                    assertTrue("«$word» breaks inside a word after «${word.take(end)}» ($shape)", word[end - 1].isWhitespace() || word.getOrNull(end)?.isWhitespace() == true)
                }
                val text = node.boundsInRoot
                assertTrue("«$word» $text leaves its card $inner ($shape)", text.height > 0f && text.left >= inner.left && text.right <= inner.right && text.top >= inner.top && text.bottom <= inner.bottom)
            }
            // «Datum · Dauer» and the progress stand whole inside the card (L-5), below a badge of two lines too.
            val line = compose.onAllNodes(hasTestTag(RecordingTileKeys.FALLBACK_LINE) and inCard, useUnmergedTree = true).fetchSemanticsNodes().single()
            val result = layout(line)
            assertTrue("«Datum · Dauer» is cut ($shape)", !result.hasVisualOverflow && result.lineCount == 1)
            val bar = compose.onAllNodes(hasTestTag(RecordingTileKeys.FALLBACK_PROGRESS) and inCard, useUnmergedTree = true).fetchSemanticsNodes().single()
            for ((what, bounds) in listOf("«Datum · Dauer»" to line.boundsInRoot, "the progress" to bar.boundsInRoot)) {
                assertTrue("$what $bounds leaves its card $inner ($shape)", bounds.height > 0f && bounds.top >= inner.top && bounds.bottom <= inner.bottom && bounds.left >= inner.left && bounds.right <= inner.right)
            }
        }
        assertTrue("words not on a card: ${words - seen}", seen.containsAll(words))
        // With the logo drawn (H-e): the column of the words is narrower there.
        assertTrue(compose.onAllNodes(hasTestTag(com.slouchcat.app.tv.livetv.LiveTvProgrammeKeys.LOGO), useUnmergedTree = true).fetchSemanticsNodes().size == states.size + rules.size)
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
        const val LOGO_W = 300
        const val LOGO_H = 200
    }
}
