package com.slouchcat.app.mobile.media

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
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
        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = gutter())) {
            tabs.forEach { tab ->
                val chosen = tab.key == selected
                val into = remember { BringIntoViewRequester() }
                LaunchedEffect(chosen) { if (chosen) into.bringIntoView() }
                Column(
                    Modifier
                        .widthIn(min = share)
                        .heightIn(min = 48.dp)
                        .bringIntoViewRequester(into)
                        .clickable { onSelect(tab.key) }
                        .semantics {
                            role = Role.Tab
                            this.selected = chosen
                        }
                        .then(if (tab.tag != null) Modifier.testTag(tab.tag) else Modifier),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Row(Modifier.padding(horizontal = 6.dp, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(tab.label, style = SlouchcatType.button, color = if (chosen) c.tx else c.tx2, maxLines = 1, overflow = TextOverflow.Visible, softWrap = false)
                        if (tab.count != null) {
                            Box(Modifier.clip(RoundedCornerShape(10.dp)).background(c.s3).padding(horizontal = 7.dp, vertical = 1.dp)) {
                                Text(tab.count.toString(), style = SlouchcatType.badge, color = c.tx)
                            }
                        }
                    }
                    Box(Modifier.fillMaxWidth().height(3.dp).background(if (chosen) c.accent else c.line))
                }
            }
        }
    }
}
