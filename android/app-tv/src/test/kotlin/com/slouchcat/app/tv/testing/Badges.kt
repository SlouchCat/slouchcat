package com.slouchcat.app.tv.testing

import androidx.compose.ui.test.SemanticsNodeInteractionsProvider
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import com.slouchcat.app.tv.ui.TvDimens
import org.junit.Assert.assertTrue

/**
 * The accent badge [tag] with the word [word] shows one sign: the dot of the accent and no icon
 * beside it (H-4 of the design review of 7c). An icon has no node of its own, so the room beside
 * the word tells: padding, dot and one gap, short of the icon and its gap.
 */
fun assertOneSign(compose: SemanticsNodeInteractionsProvider, tag: String, word: String) {
    val badge = compose.onNode(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNode()
    val text = compose.onNode(hasText(word) and hasAnyAncestor(hasTestTag(tag)), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
    val scale = badge.layoutInfo.density.density
    val room = (badge.boundsInRoot.width - text.width) / scale
    val dotOnly = TvDimens.Badge.Pad.value * 2 + TvDimens.Badge.Dot.value + TvDimens.xs.value
    val withIcon = dotOnly + TvDimens.Badge.Icon.value + TvDimens.xs.value
    assertTrue("«$word» has $room dp beside it: a dot and an icon ($withIcon dp), not one sign ($dotOnly dp)", room < (dotOnly + withIcon) / 2)
}
