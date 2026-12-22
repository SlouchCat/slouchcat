package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.common.wholeNumber
import com.slouchcat.app.mobile.media.RowHeader
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatDimens
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.strings.R

/** Test tags of the area of the recordings on «Fernsehen». */
internal object RecordingsAreaKeys {
    const val SUMMARY = "recordings-summary"
    const val AREA = "recordings-area"
}

/** The planned recordings as the area and the tab show them: waiting ones first (7.1, 14.2). */
internal fun plannedOrder(list: List<LiveRecording>): List<LiveRecording> = list.sortedBy { it.state != LiveRecordingState.LiveRecordingStateWaiting }

/**
 * The short line above the channel list (concept 32, E-M13; mockup `#handy/weiche-bereich~c`):
 * «Aufnahmen», how many run, how many are planned, the share of the storage used; a tap leads to
 * the area below the list ([onShow]). One control with one text for the screen reader.
 */
@Composable
internal fun RecordingsSummary(state: RecordingsUiState, onShow: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val storage = (state.storage as? Loadable.Ready)?.value ?: return
    val shape = RoundedCornerShape(SlouchcatDimens.radius)
    val title = stringResource(R.string.liveTv_recordings_title)
    val separator = stringResource(R.string.format_separator)
    val percent = wholeNumber(if (storage.quotaBytes > 0) storage.usedBytes * 100 / storage.quotaBytes else 0)
    val line = listOf(
        pluralCount(R.plurals.liveTv_recordings_area_summaryRunning, state.running.total),
        pluralCount(R.plurals.liveTv_recordings_area_summaryUpcoming, state.upcoming.total),
        stringResource(R.string.liveTv_recordings_area_summaryUsed, percent),
    ).joinToString(separator)
    val action = stringResource(R.string.liveTv_recordings_area_skip)
    Row(
        modifier
            .fillMaxWidth()
            .padding(horizontal = gutter(), vertical = 4.dp)
            .clip(shape)
            .border(BorderStroke(1.dp, c.frame), shape)
            .clickable(onClick = onShow)
            .testTag(RecordingsAreaKeys.SUMMARY)
            .clearAndSetSemantics {
                contentDescription = title + separator + line
                role = Role.Button
                onClick(label = action) {
                    onShow()
                    true
                }
            }
            .heightIn(min = SlouchcatDimens.touch)
            .padding(horizontal = 14.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(Modifier.size(10.dp).clip(CircleShape).background(if (state.running.total > 0) c.danger else c.tx3))
        if (summaryStacked(LocalDensity.current.fontScale)) {
            // Large font (W7 of the design review of 7b, QA A1): the title above the numbers, which are never cut.
            Column(Modifier.weight(1f)) {
                Text(title, style = SlouchcatType.rowTitle, color = c.tx)
                Text(line, style = SlouchcatType.caption, color = c.tx2)
            }
        } else {
            Text(title, style = SlouchcatType.rowTitle, color = c.tx)
            Text(line, style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.weight(1f), maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        SlouchcatIconImage(SlouchcatIcon.Right, contentDescription = null, size = 16.dp, tint = c.tx2)
    }
}

/**
 * The area «Aufnahmen» below the channel list (14.2, 14.8, E-M13) as entries of the same lazy list:
 * «Aufnahmen» with «Alle Aufnahmen», the storage, «Läuft gerade» with its number, the next two
 * planned recordings, at most two series rules, the three last recordings; each block with «Alle»
 * to its tab ([onAll]; none while the app has no page «Aufnahmen») and a sentence when it is empty. [onSheet] opens a sheet of the page.
 */
internal fun LazyListScope.recordingsArea(
    state: RecordingsUiState,
    images: ServerImages?,
    events: RecordingEvents,
    onAll: ((RecordingsTab) -> Unit)?,
    onSheet: (RecordingSheet) -> Unit,
    onRetry: () -> Unit,
) {
    val storage = (state.storage as? Loadable.Ready)?.value ?: return
    item(key = RecordingsAreaKeys.AREA) {
        Column(Modifier.testTag(RecordingsAreaKeys.AREA)) {
            RowHeader(stringResource(R.string.liveTv_recordings_title), onShowAll = onAll?.let { { it(RecordingsTab.Library) } })
            RecordingStorage(storage, Modifier.padding(horizontal = gutter(), vertical = 6.dp))
        }
    }
    item(key = "recordings-running") {
        val title = stringResource(R.string.liveTv_recordings_area_running)
        Section(title, count = state.running.total.takeIf { it > 0 }?.let { pluralCount(R.plurals.liveTv_recordings_area_runningCount, it) }, onAll = onAll?.let { { it(RecordingsTab.Running) } })
        Block(state.running.items, title, onRetry, empty = R.string.liveTv_recordings_empty_running_title) { list ->
            list.forEach { recording ->
                RunningCard(recording, events, onStop = { onSheet(RecordingSheet.Stop(recording)) }, Modifier.padding(horizontal = gutter(), vertical = 5.dp))
            }
        }
    }
    item(key = "recordings-upcoming") {
        val title = stringResource(R.string.liveTv_recordings_area_upcoming)
        Section(title, count = null, onAll = onAll?.let { { it(RecordingsTab.Upcoming) } })
        Block(state.upcoming.items, title, onRetry, empty = R.string.liveTv_recordings_empty_upcoming_title) { list ->
            plannedOrder(list).take(2).forEach { recording ->
                PlannedRow(recording, images, onMenu = { onSheet(RecordingSheet.Planned(recording)) }, Modifier.padding(horizontal = gutter(), vertical = 4.dp))
            }
        }
    }
    item(key = "recordings-rules") {
        val title = stringResource(R.string.liveTv_recordings_area_rules)
        val rules = state.rules
        Section(title, count = (rules as? Loadable.Ready)?.value?.size?.toString(), onAll = onAll?.let { { it(RecordingsTab.Rules) } })
        Block(rules, title, onRetry, empty = R.string.liveTv_recordings_empty_rules_title) { list ->
            list.take(2).forEach { rule -> RuleRow(rule, images, events, onDelete = null, Modifier.padding(horizontal = gutter(), vertical = 4.dp)) }
        }
    }
    item(key = "recordings-recent") {
        val title = stringResource(R.string.liveTv_recordings_area_recent)
        Section(title, count = null, onAll = onAll?.let { { it(RecordingsTab.Library) } })
        Block(state.library.items, title, onRetry, empty = R.string.liveTv_recordings_area_recentEmpty) { list ->
            Row(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                val shown = list.take(3)
                shown.forEach { recording ->
                    val open = events.open
                    RecordingCard(recording, images, onClick = open?.let { { it(recording) } }, Modifier.weight(1f))
                }
                repeat(3 - shown.size) { Spacer(Modifier.weight(1f)) }
            }
        }
        Spacer(Modifier.padding(bottom = 16.dp))
    }
}

@Composable
private fun Section(title: String, count: String?, onAll: (() -> Unit)?) {
    RowHeader(title, onShowAll = onAll, count = count)
}

/** A block of the area: loading, failed («… liess sich nicht laden» with «Erneut versuchen»), empty with its sentence, or its entries. */
@Composable
private fun <T> Block(state: Loadable<List<T>>, title: String, onRetry: () -> Unit, empty: Int, content: @Composable (List<T>) -> Unit) {
    val c = SlouchcatTheme.colors
    val none = @Composable { Text(stringResource(empty), style = SlouchcatType.body, color = c.tx2, modifier = Modifier.padding(horizontal = gutter(), vertical = 8.dp)) }
    if (state is Loadable.Failed) {
        // One sentence for the block, not a second general one below it (H-j of the review of 7b).
        Column(Modifier.padding(horizontal = gutter(), vertical = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(stringResource(R.string.liveTv_recordings_area_failed, title), style = SlouchcatType.body, color = c.warn)
            SlouchcatButton(stringResource(R.string.app_state_retry), onClick = onRetry, kind = ButtonKind.Secondary)
        }
        return
    }
    LoadableContent(state, onRetry, Modifier.padding(horizontal = gutter()), empty = none) { list -> if (list.isEmpty()) none() else content(list) }
}

/** Whether the summary stacks its title above the numbers: from a font scale above 1.3. */
internal fun summaryStacked(fontScale: Float): Boolean = fontScale > STACK_FONT_SCALE

private const val STACK_FONT_SCALE = 1.3f
