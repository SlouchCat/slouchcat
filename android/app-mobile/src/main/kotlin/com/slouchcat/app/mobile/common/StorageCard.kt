package com.slouchcat.app.mobile.common

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.slouchcat.core.design.SlouchcatCard
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType

/** A share of the bar of [StorageCard]: [fraction] of the whole (0..1) in [color]. */
data class StorageShare(val fraction: Float, val color: Color)

/**
 * `md-store`, the storage card of the downloads (9.4) and of the TV recordings (concept 32, 8.4):
 * a row of figures on top ([top]), the bar (10 dp, corner 5 dp, `s3` for what is free, the
 * [shares] from the start), and a row below ([bottom]: a legend or more figures). One text for the
 * screen reader over the whole card ([description]); the parts are not read on their own.
 */
@Composable
fun StorageCard(
    description: String,
    shares: List<StorageShare>,
    modifier: Modifier = Modifier,
    top: @Composable RowScope.() -> Unit,
    bottom: @Composable RowScope.() -> Unit,
) {
    val c = SlouchcatTheme.colors
    SlouchcatCard(modifier.fillMaxWidth().semantics(mergeDescendants = true) { contentDescription = description }) {
        Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(8.dp), content = top)
        Spacer(Modifier.height(10.dp))
        Row(Modifier.fillMaxWidth().height(10.dp).clip(RoundedCornerShape(5.dp)).background(c.s3)) {
            var rest = 1f
            shares.filter { it.fraction > 0f }.forEach { share ->
                val part = share.fraction.coerceAtMost(rest)
                if (part > 0f) Box(Modifier.weight(part).height(10.dp).background(share.color))
                rest -= part
            }
            if (rest > 0.001f) Spacer(Modifier.weight(rest))
        }
        Spacer(Modifier.height(8.dp))
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(14.dp), content = bottom)
    }
}

/** A swatch with its label below a [StorageCard]. */
@Composable
fun StorageLegend(color: Color, label: String) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Box(Modifier.size(10.dp).clip(RoundedCornerShape(3.dp)).background(color).border(BorderStroke(1.dp, SlouchcatTheme.colors.ctl), RoundedCornerShape(3.dp)))
        Text(label, style = SlouchcatType.caption, color = SlouchcatTheme.colors.tx2)
    }
}
