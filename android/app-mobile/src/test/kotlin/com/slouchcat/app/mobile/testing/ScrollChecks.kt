package com.slouchcat.app.mobile.testing

import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.ComposeTestRule
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertTrue

/**
 * [assertEveryControlLabelledAndTappable] for a page longer than the screen (a detail page): each
 * control is brought into view first, so one below the fold is measured where the reader meets it,
 * not clipped to nothing by the scroll container. The page's vertical scroll moves first, then the
 * row the control lies in (`performScrollTo` alone moves only the closest scroll parent).
 */
fun ComposeTestRule.assertEveryControlLabelledAndTappableWhenScrolled() {
    val matcher = hasClickAction() or hasSetTextAction()
    val count = onAllNodes(matcher).fetchSemanticsNodes().size
    assertTrue("no control on the screen", count > 0)
    for (i in 0 until count) {
        val node = reveal(onAllNodes(matcher)[i])
        val config = node.fetchSemanticsNode().config
        val label = buildList {
            config.getOrNull(SemanticsProperties.ContentDescription)?.let { addAll(it) }
            config.getOrNull(SemanticsProperties.Text)?.let { texts -> addAll(texts.map { it.text }) }
        }.filter { it.isNotBlank() }
        assertTrue("control without a label: $config", label.isNotEmpty())
        val bounds = node.fetchSemanticsNode().touchBoundsInRoot
        with(density) {
            val minimum = 48.dp.toPx() - 0.5f
            assertTrue("«${label.first()}» is ${bounds.width.toDp()} wide", bounds.width >= minimum)
            assertTrue("«${label.first()}» is ${bounds.height.toDp()} high", bounds.height >= minimum)
        }
    }
}

private val vertical = SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange) and SemanticsMatcher.keyIsDefined(SemanticsActions.ScrollBy)

/**
 * Brings [node] into view: the tallest vertical scroll of the screen (the page) moves it to the
 * middle, then the row it lies in. Returns [node] for the next action.
 */
fun ComposeTestRule.reveal(node: SemanticsNodeInteraction): SemanticsNodeInteraction {
    val pages = onAllNodes(vertical).fetchSemanticsNodes()
    val page = pages.indices.maxByOrNull { pages[it].size.height }
    if (page != null) {
        val target = node.fetchSemanticsNode()
        val middle = pages[page].boundsInRoot.top + pages[page].size.height / 2f
        val offset = target.positionInRoot.y + target.size.height / 2f - middle
        onAllNodes(vertical)[page].performSemanticsAction(SemanticsActions.ScrollBy) { it(0f, offset) }
    }
    // A control outside any row stays where it is.
    runCatching { node.performScrollTo() }
    return node
}

/**
 * [assertEveryControlLabelledAndTappable] for a lazy list ([listTag]) that recycles its entries:
 * the list moves to its end at most half a screen at a time, and never further than the top of the
 * first control cut off at the bottom, so that control stands wholly inside at the next stop (N-2 a
 * of the review of 7b: a control between half and the whole height of the list was skipped). At
 * each stop every control that lies wholly inside the list or outside it (the fixed parts of the
 * page) is checked. Entries out of view are not composed and so not counted twice or measured
 * clipped. Nothing passes unchecked (H-f of the review of 7b): a control cut off sideways (a row
 * that scrolls sideways), in the list or in a fixed part (N-2 b), is scrolled into view and checked;
 * one higher than the list is checked at its own size; a list that does not reach its end within
 * [MAX_STOPS] fails.
 *
 * The gap that stays (N-2 c): a lazy row (`LazyRow`) composes only the entries in its view; the ones
 * beyond its edge are not in the tree and so not checked here. Pages with such a row check it by
 * scrolling it themselves (`performScrollToNode`).
 */
fun ComposeTestRule.assertEveryControlLabelledAndTappableInLazyList(listTag: String) {
    val matcher = hasClickAction() or hasSetTextAction()
    val list = onNode(androidx.compose.ui.test.hasTestTag(listTag))
    var checked = 0
    repeat(MAX_STOPS) {
        waitForIdle()
        val view = list.fetchSemanticsNode().boundsInRoot
        val sideways = mutableListOf<Int>()
        onAllNodes(matcher).fetchSemanticsNodes().forEach { node ->
            val b = node.boundsInRoot
            val inside = b.top >= view.top - 0.5f && b.bottom <= view.bottom + 0.5f
            val wholeHigh = b.height >= node.size.height - 0.5f
            val wholeWide = b.width >= node.size.width - 0.5f
            when {
                // Wholly shown, in the list or in the fixed parts of the page.
                wholeHigh && wholeWide && (inside || !b.overlaps(view)) -> { checkControl(node, whole = true); checked++ }
                // Higher than the list: never wholly inside; checked at its own size.
                node.size.height > view.height && b.height >= view.height - 0.5f -> { checkControl(node, whole = false); checked++ }
                // Cut off sideways only (also wholly, then its bounds are empty), in the list or in a fixed
                // part of the page: scrolled into view below.
                !wholeWide && (insideBy(node, view) || outsideBy(node, view)) -> sideways += node.id
            }
        }
        sideways.forEach { id ->
            val one = onNode(SemanticsMatcher("node $id") { it.id == id }, useUnmergedTree = false)
            one.performScrollTo()
            waitForIdle()
            val node = one.fetchSemanticsNode()
            val b = node.boundsInRoot
            assertTrue("control cut off and not checked: ${node.config}", b.width >= node.size.width - 0.5f && b.height >= node.size.height - 0.5f)
            checkControl(node, whole = true)
            checked++
        }
        val range = list.fetchSemanticsNode().config.getOrNull(SemanticsProperties.VerticalScrollAxisRange) ?: return@repeat
        if (range.value() >= range.maxValue()) {
            assertTrue("no control on the screen", checked > 0)
            return
        }
        // The first control cut off at the bottom (and not higher than the list) comes wholly into view next.
        val cut = onAllNodes(matcher).fetchSemanticsNodes()
            .filter { it.positionInRoot.y > view.top + 0.5f && it.positionInRoot.y < view.bottom && it.positionInRoot.y + it.size.height > view.bottom + 0.5f && it.size.height <= view.height }
            .minOfOrNull { it.positionInRoot.y - view.top }
        val step = (cut ?: view.height / 2f).coerceIn(1f, view.height / 2f)
        list.performSemanticsAction(SemanticsActions.ScrollBy) { it(0f, step) }
    }
    val range = list.fetchSemanticsNode().config.getOrNull(SemanticsProperties.VerticalScrollAxisRange)
    assertTrue("the list did not reach its end in $MAX_STOPS stops", range == null || range.value() >= range.maxValue())
    assertTrue("no control on the screen", checked > 0)
}

/** Whether [node], by its own unclipped place, lies between the top and the bottom of the list. */
private fun insideBy(node: androidx.compose.ui.semantics.SemanticsNode, view: androidx.compose.ui.geometry.Rect): Boolean {
    val top = node.positionInRoot.y
    return top >= view.top - 0.5f && top + node.size.height <= view.bottom + 0.5f
}

/** Whether [node], by its own unclipped place, lies wholly above or below the list (a fixed part of the page). */
private fun outsideBy(node: androidx.compose.ui.semantics.SemanticsNode, view: androidx.compose.ui.geometry.Rect): Boolean {
    val top = node.positionInRoot.y
    return top + node.size.height <= view.top + 0.5f || top >= view.bottom - 0.5f
}

/** A control has a label and 48 dp each way ([whole]: by its touch bounds; else by its own size). */
private fun ComposeTestRule.checkControl(node: androidx.compose.ui.semantics.SemanticsNode, whole: Boolean) {
    val config = node.config
    val label = buildList {
        config.getOrNull(SemanticsProperties.ContentDescription)?.let { addAll(it) }
        config.getOrNull(SemanticsProperties.Text)?.let { texts -> addAll(texts.map { it.text }) }
    }.filter { it.isNotBlank() }
    assertTrue("control without a label: $config", label.isNotEmpty())
    val width = if (whole) node.touchBoundsInRoot.width else node.size.width.toFloat()
    val height = if (whole) node.touchBoundsInRoot.height else node.size.height.toFloat()
    with(density) {
        val minimum = 48.dp.toPx() - 0.5f
        assertTrue("«${label.first()}» is ${width.toDp()} wide", width >= minimum)
        assertTrue("«${label.first()}» is ${height.toDp()} high", height >= minimum)
    }
}

private const val MAX_STOPS = 120
