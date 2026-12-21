package com.slouchcat.app.mobile.livetv

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.semantics
import com.slouchcat.app.mobile.shell.TabBar
import com.slouchcat.app.mobile.shell.TabBarItem
import com.slouchcat.app.mobile.shell.TabColumn
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.isWideLayout
import com.slouchcat.core.strings.R

/** The targets of the bar of «Fernsehen» (concept 32, 14.8). */
enum class LiveTvTarget { Channels, Programme, Recordings }

/**
 * The bar of «Fernsehen» (concept 32, 14.8, E-M2, E-M12) around [content]: «Fernsehen», «Programm»
 * and, while the profile has recordings ([recordings], L-2; without a recording folder the bar has
 * no «Aufnahmen», E-M9), «Aufnahmen». At the bottom of a phone, a side column from 700 dp; it
 * replaces the app's bar there. The targets do not stack: Back from each leaves «Fernsehen». The
 * column takes the insets of its side and the top; the content gets the rest (no double edge, H-3
 * of the review). A group for the screen reader without a stop of its own (H-4).
 */
@Composable
internal fun LiveTvBarFrame(selected: LiveTvTarget, recordings: Boolean, onSelect: (LiveTvTarget) -> Unit, modifier: Modifier = Modifier, bar: Boolean = true, content: @Composable () -> Unit) {
    // Without the bar (a page «not there»: no TV right or gone, H-14 of the review of 7b) only the page.
    if (!bar) {
        Box(modifier.fillMaxSize()) { content() }
        return
    }
    val items = buildList {
        add(TabBarItem(LiveTvKeys.BAR_TV, stringResource(R.string.liveTv_title), SlouchcatIcon.Tv, selected = selected == LiveTvTarget.Channels))
        add(TabBarItem(LiveTvKeys.BAR_GUIDE, stringResource(R.string.liveTv_programme), SlouchcatIcon.Grid, selected = selected == LiveTvTarget.Programme))
        if (recordings) add(TabBarItem(LiveTvKeys.BAR_RECORDINGS, stringResource(R.string.liveTv_recordings_title), SlouchcatIcon.Record, selected = selected == LiveTvTarget.Recordings))
    }
    val select = { key: String ->
        when (key) {
            LiveTvKeys.BAR_TV -> onSelect(LiveTvTarget.Channels)
            LiveTvKeys.BAR_GUIDE -> onSelect(LiveTvTarget.Programme)
            LiveTvKeys.BAR_RECORDINGS -> onSelect(LiveTvTarget.Recordings)
        }
    }
    val group = Modifier.semantics { isTraversalGroup = true }.testTag(LiveTvKeys.BAR)
    if (isWideLayout()) {
        val side = WindowInsets.safeDrawing.only(WindowInsetsSides.Start + WindowInsetsSides.Top)
        Row(modifier.fillMaxSize()) {
            TabColumn(items, Modifier.windowInsetsPadding(side).then(group), onSelect = select)
            Box(
                Modifier
                    .weight(1f)
                    .fillMaxHeight()
                    .consumeWindowInsets(WindowInsets.safeDrawing.only(WindowInsetsSides.Start))
                    .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom)),
            ) { content() }
        }
    } else {
        Column(modifier.fillMaxSize()) {
            Box(Modifier.weight(1f).fillMaxWidth()) { content() }
            TabBar(items, group, onSelect = select)
        }
    }
}
