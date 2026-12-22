package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.strings.R

/**
 * The sheet behind «…» (concept 32 14.4 and 14.8: a sheet from below instead of the mockup's
 * dialog; on a wide screen the sheet's dialog): the [title] as heading, the [content] (facts as
 * [ActionFacts], the actions as [ActionRow]), «Schliessen» at the end. Back and a tap outside close it.
 */
@Composable
internal fun ActionSheet(title: String, onDismiss: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    SlouchcatSheet(title, onDismiss) {
        SheetTitle(title)
        content()
        SheetActions {
            SlouchcatButton(stringResource(R.string.common_close), onClick = onDismiss, kind = ButtonKind.Ghost, block = true, modifier = Modifier.weight(1f))
        }
    }
}

/**
 * An action of an [ActionSheet]: a line of at least 56 dp with its symbol, the [label] and a [detail]
 * below it; [danger] in the danger colour (a question follows where the action cannot be undone).
 */
@Composable
internal fun ActionRow(label: String, icon: SlouchcatIcon, onClick: () -> Unit, modifier: Modifier = Modifier, detail: String? = null, danger: Boolean = false, tag: String? = null) {
    val c = SlouchcatTheme.colors
    val tint = if (danger) c.danger else c.tx
    Row(
        modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 56.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .then(if (tag != null) Modifier.testTag(tag) else Modifier)
            .padding(horizontal = gutter(), vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        SlouchcatIconImage(icon, contentDescription = null, size = 22.dp, tint = if (danger) c.danger else c.tx2)
        Column(Modifier.weight(1f)) {
            Text(label, style = SlouchcatType.rowTitle, color = tint)
            if (detail != null) Text(detail, style = SlouchcatType.caption, color = c.tx2)
        }
    }
}

/** The facts at the head of an [ActionSheet], name beside value («Sender», «Tag», «Zeit» …). */
@Composable
internal fun ActionFacts(rows: List<Pair<String, String>>) {
    val c = SlouchcatTheme.colors
    Column(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 4.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        rows.forEach { (name, value) ->
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(name, style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.weight(0.4f))
                Text(value, style = SlouchcatType.body, color = c.tx, modifier = Modifier.weight(0.6f))
            }
        }
    }
}
