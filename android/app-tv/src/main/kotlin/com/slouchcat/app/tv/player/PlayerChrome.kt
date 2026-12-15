package com.slouchcat.app.tv.player

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.Dp
import androidx.tv.material3.Text
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.strings.R

/*
 * The frame of the video player's controls, shared with the live picture (concept 31 11.5,
 * decision of 15 December 2026, variant A «Gleicher Rahmen», «Nur Aussehen» on the TV): the
 * shade, titles and clock at the top, the bottom block, the clock, the line of the state and the
 * track of the bar. Nothing here takes the focus; the video player's bar adds its own.
 */

/** The six stops of the shade: strong at the edges, clear in the middle of the picture. */
private const val TOP_MID = 0.12f
private const val TOP_END = 0.3f
private const val BOTTOM_START = 0.48f
private const val BOTTOM_MID = 0.76f

private val shade = Brush.verticalGradient(
    0f to SlouchcatTokens.Tv.Color.ShadeStrong,
    TOP_MID to SlouchcatTokens.Tv.Color.ShadeMid,
    TOP_END to SlouchcatTokens.Tv.Color.ShadeNone,
    BOTTOM_START to SlouchcatTokens.Tv.Color.ShadeNone,
    BOTTOM_MID to SlouchcatTokens.Tv.Color.ShadeMid,
    1f to SlouchcatTokens.Tv.Color.ShadeStrong,
)

/**
 * The controls over the whole picture (mockup `.br-ctl`): the shade, [titles] and the [clock] at the
 * top (`.br-ptop`), [bottom] at the bottom (`.br-pbot`), both inside the safe area.
 */
@Composable
internal fun PlayerOverlayFrame(
    modifier: Modifier,
    titles: @Composable ColumnScope.() -> Unit,
    clock: @Composable () -> Unit,
    bottom: @Composable ColumnScope.() -> Unit,
) {
    Box(modifier.fillMaxSize()) {
        Box(Modifier.fillMaxSize().background(shade))
        Row(
            Modifier.fillMaxWidth().padding(horizontal = TvDimens.safeX, vertical = TvDimens.safeY),
            horizontalArrangement = Arrangement.spacedBy(P.TitleGap),
        ) {
            Column(Modifier.weight(1f), content = titles)
            clock()
        }
        Column(Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(horizontal = TvDimens.safeX, vertical = TvDimens.safeY), content = bottom)
    }
}

/** The time of day and «Endet um …» below it (mockup `.br-pclock`); [endsAt] `null`: only the time. */
@Composable
internal fun PlayerClock(time: String, endsAt: String?) {
    val c = SlouchcatTheme.colors
    Column(horizontalAlignment = Alignment.End) {
        Text(time, style = TvType.largeStrong)
        if (endsAt != null) Text(stringResource(R.string.tv_player_endsAt, endsAt), style = TvType.small, color = c.tx2)
    }
}

/** The line of the state above the bar (mockup `.br-state`): «Pausiert» and its icon. */
@Composable
internal fun PlayerStateRow(modifier: Modifier = Modifier, content: @Composable RowScope.() -> Unit) {
    Row(modifier.heightIn(min = P.State), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.m), content = content)
}

/**
 * The track of the bar (`.br-track`), to be placed in a box that centres it vertically: the glass,
 * the accent up to [share]; [ahead] beyond [share]: a lighter part up to there (live: up to the live
 * edge).
 */
@Composable
internal fun PlayerTrack(share: Float, track: Dp, ahead: Float = share) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(track / 2)
    Box(Modifier.fillMaxWidth().height(track).clip(shape).background(SlouchcatTokens.Tv.Color.GlassStrong))
    if (ahead > share) Box(Modifier.fillMaxWidth(ahead).height(track).clip(shape).background(c.tx3.copy(alpha = AHEAD_ALPHA)))
    Box(Modifier.fillMaxWidth(share).height(track).clip(shape).background(c.accent))
}

/** The times below the bar (`.br-times`): [start] on the left, [end] on the right in the second colour. */
@Composable
internal fun PlayerTimes(start: String, end: String) {
    val c = SlouchcatTheme.colors
    Row(Modifier.fillMaxWidth().padding(top = P.TimesTop)) {
        Text(start, style = TvType.bodyStrong, modifier = Modifier.weight(1f))
        Text(end, style = TvType.bodyStrong, color = c.tx2)
    }
}

/** The part of the bar ahead of the picture (mockup 31 `.tf-track.ahead`). */
private const val AHEAD_ALPHA = 0.55f
