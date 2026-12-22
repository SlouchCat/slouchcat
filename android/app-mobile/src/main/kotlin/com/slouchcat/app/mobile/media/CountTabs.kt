package com.slouchcat.app.mobile.media

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.positionInParent
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlin.math.roundToInt

private val FADE = 24.dp

/** A tab of [CountTabs]: [count] as a small number beside the label; `null` shows none. */
data class CountTab<K>(val key: K, val label: String, val count: Int? = null, val tag: String? = null)

/**
 * The tabs under a page's bar (mockup `.tabs`, first in «Wünsche»): each at least an equal share of
 * the width and 48 dp high, the label in `button`, the chosen one in `tx` with the accent line, the
 * others in `tx2` over `line`, a count as a badge on `s3`; `Role.Tab` with `selected`. When the
 * labels do not fit (four tabs on a phone at 200 % font) the row scrolls sideways and the chosen tab
 * comes into view; labels are never cut.
 */
@Composable
fun <K> CountTabs(tabs: List<CountTab<K>>, selected: K, onSelect: (K) -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    BoxWithConstraints(modifier.fillMaxWidth()) {
        val share = (maxWidth - gutter() * 2) / tabs.size.coerceAtLeast(1)
        val row = rememberScrollState()
        // Where each tab sits in the row (start and end in px), to scroll only the row to the chosen one
        // (H-e of the review of 7b: bringIntoView also pulled the page around the tabs).
        val spans = remember { mutableStateMapOf<K, IntRange>() }
        // The positions are inside the row's padding, the scroll counts it: the chosen tab comes into
        // view with the margin of the page on its side, never cut by it (N-3 of the review of 7b).
        val pad = with(LocalDensity.current) { gutter().roundToPx() }
        LaunchedEffect(selected, row.viewportSize, pad) {
            val span = snapshotFlow { spans[selected] }.filterNotNull().first()
            val start = span.first + pad
            val end = span.last + pad
            val target = when {
                start - pad < row.value -> start - pad
                end + pad > row.value + row.viewportSize -> end + pad - row.viewportSize
                else -> return@LaunchedEffect
            }
            row.animateScrollTo(target.coerceIn(0, row.maxValue))
        }
        Row(Modifier.fillMaxWidth().horizontalScroll(row).padding(horizontal = gutter())) {
            tabs.forEach { tab ->
                val chosen = tab.key == selected
                Column(
                    Modifier
                        // The line below takes the width of the tab (B1 of the design review: in a sideways row
                        // fillMaxWidth alone gave it none).
                        .width(IntrinsicSize.Max)
                        .widthIn(min = share)
                        .heightIn(min = 48.dp)
                        .onPlaced { place ->
                            val start = place.positionInParent().x.roundToInt()
                            spans[tab.key] = start..(start + place.size.width)
                        }
                        .clickable { onSelect(tab.key) }
                        .semantics {
                            role = Role.Tab
                            this.selected = chosen
                        }
                        .then(if (tab.tag != null) Modifier.testTag(tab.tag) else Modifier),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Row(Modifier.padding(horizontal = 4.dp, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(tab.label, style = SlouchcatType.button, color = if (chosen) c.tx else c.tx2, maxLines = 1, overflow = TextOverflow.Visible, softWrap = false)
                        if (tab.count != null) {
                            Box(Modifier.clip(RoundedCornerShape(10.dp)).background(c.s3).padding(horizontal = 7.dp, vertical = 1.dp)) {
                                Text(tab.count.toString(), style = SlouchcatType.badge, color = c.tx)
                            }
                        }
                    }
                    Box(Modifier.fillMaxWidth().height(3.dp).background(if (chosen) c.accent else c.line).then(if (tab.tag != null) Modifier.testTag(CountTabKeys.line(tab.tag)) else Modifier))
                }
            }
        }
        // More tabs beyond an edge: the row fades out there, so a cut label reads as «more» (H3 of the design review of 7b).
        if (row.canScrollBackward) {
            Box(Modifier.align(Alignment.CenterStart).width(FADE).height(48.dp).background(Brush.horizontalGradient(listOf(c.bg, Color.Transparent))).testTag(CountTabKeys.FADE_START))
        }
        if (row.canScrollForward) {
            Box(Modifier.align(Alignment.CenterEnd).width(FADE).height(48.dp).background(Brush.horizontalGradient(listOf(Color.Transparent, c.bg))).testTag(CountTabKeys.FADE_END))
        }
    }
}

/** Test tags of [CountTabs]. */
internal object CountTabKeys {
    const val FADE_START = "count-tabs-fade-start"
    const val FADE_END = "count-tabs-fade-end"

    /** The line under the tab with [tag]. */
    fun line(tag: String) = "$tag-line"
}
