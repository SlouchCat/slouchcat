package com.slouchcat.app.mobile.player

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.strings.R

/*
 * The frame of the video player, shared with the live player (concept 31 11.5, decision of
 * 15 December 2026, variant A «Gleicher Rahmen»): the shade, the top row, the round buttons of the
 * middle, the tools and the rails of the bar. The video player's look is the reference; the live
 * player fills the same places with its own content.
 */

/** The title of the top row (`.vp-title`): 17 sp, bold. */
internal val PlayerTitleStyle: TextStyle = SlouchcatType.strong.copy(fontSize = 17.sp)

/** The gap between the buttons of the middle row over the whole screen. */
internal val PLAYER_CENTER_GAP = 56.dp

/** The shade of the controls: dark at the top and at the bottom, clear in between. */
@Composable
internal fun playerShade(): Brush {
    val scrim = SlouchcatTheme.colors.scrim
    return remember(scrim) {
        Brush.verticalGradient(0f to scrim, 0.3f to scrim.copy(alpha = 0f), 0.6f to scrim.copy(alpha = 0f), 1f to scrim)
    }
}

/**
 * The controls over the whole screen: the shade, [top] and [bottom] inside the safe area, [center]
 * in the middle of the screen (none: nothing there, e.g. while the player is busy).
 */
@Composable
internal fun PlayerFrame(
    top: @Composable () -> Unit,
    bottom: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    centerGap: Dp = PLAYER_CENTER_GAP,
    center: (@Composable RowScope.() -> Unit)? = null,
) {
    Box(modifier.fillMaxSize().background(playerShade())) {
        Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing)) {
            top()
            Spacer(Modifier.weight(1f))
            bottom()
        }
        if (center != null) {
            Row(
                Modifier.align(Alignment.Center),
                horizontalArrangement = Arrangement.spacedBy(centerGap),
                verticalAlignment = Alignment.CenterVertically,
                content = center,
            )
        }
    }
}

/** The top row: back, the titles ([titles], weighted) and the [actions] at the end. */
@Composable
internal fun PlayerTopRow(
    backLabel: String,
    onBack: () -> Unit,
    actions: @Composable RowScope.() -> Unit = {},
    titles: @Composable ColumnScope.() -> Unit,
) {
    Row(
        Modifier
            .fillMaxWidth()
            .padding(start = 8.dp, end = 8.dp, top = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        SlouchcatIconButton(SlouchcatIcon.Back, backLabel, onBack)
        Column(Modifier.weight(1f), content = titles)
        actions()
    }
}

/**
 * A round button of the middle row without a ground (`.vp-jump`): 64 dp, the icon 34 dp; [inside]
 * a word in the icon (the number of the jump), which the [label] says already.
 */
@Composable
internal fun TransportButton(icon: SlouchcatIcon, label: String, onClick: () -> Unit, modifier: Modifier = Modifier, inside: String? = null) {
    val c = SlouchcatTheme.colors
    Box(
        modifier
            .size(64.dp)
            .clip(CircleShape)
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        SlouchcatIconImage(icon, contentDescription = label, size = 34.dp, tint = c.tx)
        if (inside != null) {
            Text(inside, style = SlouchcatType.badge.copy(fontSize = 11.sp, fontWeight = FontWeight.ExtraBold), color = c.tx, modifier = Modifier.padding(top = 4.dp).clearAndSetSemantics {})
        }
    }
}

/** Play and pause in the middle (`.vp-play`): 84 dp on a dark ground with a frame. [label]: what a screen reader says. */
@Composable
internal fun PlayPause(
    playing: Boolean,
    label: String = stringResource(if (playing) R.string.player_pause else R.string.player_play),
    onClick: () -> Unit,
) {
    val c = SlouchcatTheme.colors
    Box(
        Modifier
            .size(84.dp)
            .clip(CircleShape)
            .background(c.bg.copy(alpha = 0.55f))
            .border(BorderStroke(1.dp, c.frame), CircleShape)
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        SlouchcatIconImage(
            if (playing) SlouchcatIcon.Pause else SlouchcatIcon.Play,
            contentDescription = label,
            size = 40.dp,
            tint = c.tx,
        )
    }
}

/** A tool of the bar (`.vp-tool`): icon and word. */
@Composable
internal fun Tool(icon: SlouchcatIcon, label: String, on: Boolean, onClick: () -> Unit) {
    val c = SlouchcatTheme.colors
    val color = if (on) c.accent else c.tx2
    Row(
        Modifier
            .defaultMinSize(minHeight = 48.dp, minWidth = 48.dp)
            .clip(RoundedCornerShape(24.dp))
            .clickable(role = Role.Button, onClick = onClick)
            .padding(start = 12.dp, end = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        SlouchcatIconImage(icon, contentDescription = null, size = 22.dp, tint = color)
        Text(label, style = SlouchcatType.label.copy(fontSize = 14.sp), color = color, maxLines = 1)
    }
}

/** The button bottom right over the bar («Vorspann überspringen»; live: «Zu Live»). */
@Composable
internal fun SkipButton(label: String, onClick: () -> Unit) {
    SlouchcatButton(label, onClick = onClick, kind = ButtonKind.Secondary, trailingIcon = SlouchcatIcon.Next)
}

/**
 * The rails of the bar (`.vp-track`), to be placed in a box that centres them vertically: the
 * rail, the part up to [buffered] and the played part up to [played] in the accent.
 */
@Composable
internal fun SeekRails(played: Float, buffered: Float) {
    val c = SlouchcatTheme.colors
    Box(Modifier.fillMaxWidth().height(4.dp).clip(RoundedCornerShape(2.dp)).background(c.tx.copy(alpha = 0.28f)))
    Box(Modifier.fillMaxWidth(buffered.coerceAtLeast(played)).height(4.dp).clip(RoundedCornerShape(2.dp)).background(c.tx.copy(alpha = 0.45f)))
    Box(Modifier.fillMaxWidth(played).height(4.dp).clip(RoundedCornerShape(2.dp)).background(c.accent))
}
