package com.slouchcat.app.mobile.shell

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.Wordmark
import com.slouchcat.core.strings.R

/** A target of a [TabBar] or a [TabColumn] (F-1 a of package 7: the shell's targets, the targets of «Fernsehen»). */
@Immutable
internal data class TabBarItem(val key: String, val label: String, val icon: SlouchcatIcon, val selected: Boolean, val badge: ShellBadge? = null)

/**
 * The bottom bar of the phone (`#tabs`): icon in a pill, label under it; the marked one in the
 * accent. The shell draws its targets with it, «Fernsehen» its own («Fernsehen», «Programm»,
 * «Aufnahmen»; concept 32, 14.8).
 */
@Composable
internal fun TabBar(items: List<TabBarItem>, modifier: Modifier = Modifier, onSelect: (String) -> Unit) {
    val c = SlouchcatTheme.colors
    Column(modifier.fillMaxWidth().background(c.elev)) {
        HorizontalDivider(color = c.line)
        Row(
            Modifier
                .fillMaxWidth()
                .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
                .padding(vertical = 8.dp),
        ) {
            for (item in items) {
                val said = badgeText(item.badge)
                Column(
                    Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 56.dp)
                        .clickable(role = Role.Tab, onClick = { onSelect(item.key) })
                        .clearAndSetSemantics {
                            contentDescription = if (said != null) "${item.label}, ${said.first}" else item.label
                            role = Role.Tab
                            selected = item.selected
                            onClick { onSelect(item.key); true }
                        },
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Box {
                        Box(
                            Modifier
                                .size(width = 64.dp, height = 32.dp)
                                .clip(CircleShape)
                                .background(if (item.selected) c.accent else c.elev),
                            contentAlignment = Alignment.Center,
                        ) {
                            SlouchcatIconImage(item.icon, contentDescription = null, size = 22.dp, tint = if (item.selected) c.onAccent else c.tx2)
                        }
                        if (said != null) BadgeMark(said.second, Modifier.align(Alignment.TopEnd).offset(x = (-10).dp, y = 2.dp))
                    }
                    Text(
                        item.label,
                        style = SlouchcatType.caption.copy(fontWeight = if (item.selected) FontWeight.Bold else FontWeight.Normal),
                        color = if (item.selected) c.tx else c.tx2,
                        maxLines = 1,
                    )
                }
            }
        }
    }
}

/**
 * The same targets as a side column from 700 dp, in the rows and the width of the shell's side
 * column (E-M12: «Fernsehen» replaces the app's column with its own).
 */
@Composable
internal fun TabColumn(items: List<TabBarItem>, modifier: Modifier = Modifier, onSelect: (String) -> Unit) {
    val c = SlouchcatTheme.colors
    Column(
        modifier
            .width(236.dp)
            .fillMaxHeight()
            .background(c.elev)
            .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
            .verticalScroll(rememberScrollState())
            .padding(vertical = 14.dp),
    ) {
        Row(Modifier.padding(start = 22.dp, bottom = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            Wordmark(stringResource(R.string.app_name), modifier = Modifier.padding(top = 4.dp))
        }
        for (item in items) {
            NavRow(label = item.label, icon = item.icon, selected = item.selected, onClick = { onSelect(item.key) }, dense = true, badge = item.badge)
        }
    }
}
