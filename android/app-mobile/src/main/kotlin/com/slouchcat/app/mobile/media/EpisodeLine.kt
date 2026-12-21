package com.slouchcat.app.mobile.media

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Spacer
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.isWideLayout

/**
 * The line of an episode (mockup `episodes`, building block d of concept 32): the still 16:9
 * (136 dp, from 700 dp 224 dp) drawn by [still] with the check mark of a [seen] episode and the
 * [progress] bar, the [title], the [meta] line, more lines from [below] (a state, a reason), the
 * [overview] (beside the title from 700 dp, below the line on the phone) and the [actions] at the
 * end (play, «…»), a [label] (a state word) on its own line below. [current] marks the next episode with the surface; [onOpen] makes the line a
 * button ([openLabel] for the screen reader). Used by the episodes of a series (title page) and by
 * the episodes of a recorded series.
 */
@Composable
fun EpisodeLine(
    title: String,
    still: @Composable BoxScope.() -> Unit,
    modifier: Modifier = Modifier,
    meta: String? = null,
    overview: String? = null,
    progress: Float? = null,
    seen: Boolean = false,
    current: Boolean = false,
    onOpen: (() -> Unit)? = null,
    openLabel: String? = null,
    below: (@Composable ColumnScope.() -> Unit)? = null,
    label: (@Composable () -> Unit)? = null,
    actions: @Composable RowScope.() -> Unit = {},
) {
    val c = SlouchcatTheme.colors
    val wide = isWideLayout()
    val stillWidth = if (wide) 224.dp else 136.dp
    val fontScale = LocalDensity.current.fontScale
    BoxWithConstraints(
        modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(if (current) c.s1 else Color.Transparent)
            .then(if (onOpen != null) Modifier.clickable(role = Role.Button, onClickLabel = openLabel, onClick = onOpen) else Modifier)
            .padding(8.dp),
    ) {
        // Little room for the text beside the still (a large font, a narrow phone): the still and the
        // actions on top, the text below over the whole width (W6 of the design review of 7b).
        val stacked = episodeStacked(maxWidth, stillWidth, fontScale)
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            val stillBox = @Composable {
                val shape = RoundedCornerShape(10.dp)
                Box(Modifier.width(stillWidth).aspectRatio(16f / 9f).clip(shape).border(BorderStroke(1.dp, c.line), shape).testTag(EpisodeLineKeys.STILL)) {
                    still()
                    if (seen) {
                        Box(Modifier.align(Alignment.TopEnd).padding(6.dp).size(22.dp).clip(CircleShape).background(c.ok), contentAlignment = Alignment.Center) {
                            SlouchcatIconImage(SlouchcatIcon.Check, contentDescription = null, size = 14.dp, tint = c.bg)
                        }
                    }
                    progress?.let { ProgressBar(it, Modifier.align(Alignment.BottomStart)) }
                }
            }
            val text = @Composable { textModifier: Modifier ->
                Column(textModifier.testTag(EpisodeLineKeys.TEXT)) {
                    Text(title, style = SlouchcatType.rowTitle.copy(fontSize = 15.sp, lineHeight = 19.5.sp), color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    if (!meta.isNullOrEmpty()) Text(meta, style = SlouchcatType.caption, color = c.tx3, modifier = Modifier.padding(top = 3.dp))
                    below?.invoke(this)
                    if (wide) overview?.takeIf { it.isNotBlank() }?.let { Text(it, style = SlouchcatType.caption.copy(fontSize = 14.sp, lineHeight = 20.sp), color = c.tx3, maxLines = 3, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 6.dp)) }
                }
            }
            if (stacked) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
                    stillBox()
                    Spacer(Modifier.weight(1f))
                    actions()
                }
                text(Modifier.fillMaxWidth())
            } else {
                Row(horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
                    stillBox()
                    text(Modifier.weight(1f))
                    actions()
                }
            }
            // A state word on its own line over the whole width, never squeezed beside the still (B2 of the design review of 7b).
            label?.invoke()
            if (!wide) overview?.takeIf { it.isNotBlank() }?.let { Text(it, style = SlouchcatType.caption.copy(fontSize = 13.5.sp, lineHeight = 19.5.sp), color = c.tx3, maxLines = 2, overflow = TextOverflow.Ellipsis) }
        }
    }
}

/** Test tags of [EpisodeLine]. */
internal object EpisodeLineKeys {
    const val STILL = "episode-line-still"
    const val TEXT = "episode-line-text"
}

/**
 * Whether an episode line stacks its text below the still: from a font of 150 % or when the room
 * beside the still (for text and actions, [lineWidth] inside the line's padding) is under 160 dp.
 * At 100 % on a phone of usual width (360 dp and more) the line stays as it is.
 */
internal fun episodeStacked(lineWidth: Dp, stillWidth: Dp, fontScale: Float): Boolean =
    fontScale >= STACK_FONT_SCALE || lineWidth - stillWidth - 14.dp < MIN_TEXT_WIDTH

private const val STACK_FONT_SCALE = 1.5f
private val MIN_TEXT_WIDTH = 160.dp
