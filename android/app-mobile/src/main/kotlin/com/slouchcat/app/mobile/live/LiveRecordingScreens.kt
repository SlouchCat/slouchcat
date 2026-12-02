package com.slouchcat.app.mobile.live

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.audio.Choice
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.downloads.fileSize
import com.slouchcat.app.mobile.media.MediaEmpty
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRecordingWarnings
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LIVE_RECORDING_PLANNED
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingFilter
import com.slouchcat.core.browse.live.LiveRecordingPlay
import com.slouchcat.core.browse.live.LiveRecordingsUi
import com.slouchcat.core.browse.live.LiveScheduledUi
import com.slouchcat.core.browse.live.choice
import com.slouchcat.core.browse.live.deleteQuestion
import com.slouchcat.core.browse.live.liveGapReasonRes
import com.slouchcat.core.browse.live.liveRecordingFailRes
import com.slouchcat.core.browse.live.liveRecordingKindRes
import com.slouchcat.core.browse.live.running
import com.slouchcat.core.browse.live.toBrief
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SectionTitle
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatSnackbarHost
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.TopBar
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.MoreState
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveRecordingSort
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl

/*
 * The pages of the recordings in the phone app (concept 28 stage 5, `14` 3.8, 3.9, 3.11, 3.12,
 * 3.14; mockup `handy/js/pages-2.js`, `pages-3.js`): lists and cards instead of the web's grid and
 * tables (`14` 3.8 «Handy: Liste statt Raster», 3.11 «Zeilen als Karten; Reiter als Chips»). Each
 * shows what the server says and offers what `actions` allows (rule 12).
 */

/** A page of its own with the bar «Zurück» (LS-09, LS-12, LS-14). */
@Composable
private fun RecordingBackPage(title: String, onBack: () -> Unit, snackbar: SnackbarHostState, content: @Composable () -> Unit) {
    val c = SlouchcatTheme.colors
    Box(Modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            TopBar(title, navigationLabel = stringResource(R.string.common_back), onNavigation = onBack)
            content()
        }
        SlouchcatSnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter))
    }
}

// ---- LS-08 «Meine Aufnahmen» ---------------------------------------------------------------------

/** What LS-08 can be asked to do. */
interface LiveRecordingsEvents {
    fun onTab(tab: LiveTab)
    fun onOpen(row: LiveRecordingBrief)
    fun onPlay(row: LiveRecordingBrief)
    fun onScheduled()
    fun onNew()
    fun onProfiles()
    fun onFilter(filter: LiveRecordingFilter)
    fun onSort(sort: LiveRecordingSort)
    fun onChoose()
    fun onToggle(id: String)

    /** LD-06 for the chosen rows. */
    fun chosenQuestion(): LiveDeleteQuestion
    fun onDelete(question: LiveDeleteQuestion)
    fun onStop(row: LiveRecordingBrief)

    /** LD-06 of a running one: «Stoppen und löschen» (review M2). */
    fun onStopAndDelete(row: LiveRecordingBrief) = Unit
    fun onMore()
    fun onMoreFailed()
    fun onRetry()
    fun onGuide()
}

/** Test tags of LS-08. */
object LiveRecordingsKeys {
    const val SCHEDULED = "live-recordings-scheduled"
    const val NEW = "live-recordings-new"
    const val CHOOSE = "live-recordings-choose"
    const val PROFILES = "live-recordings-profiles"
    const val SORT = "live-recordings-sort"
    const val FAILED = "live-recordings-failed"
    const val BULK = "live-recordings-bulk"
    const val BULK_DELETE = "live-recordings-bulk-delete"
    const val MORE = "live-recordings-more"
    const val LIST = "live-recordings-list"
    fun filter(filter: LiveRecordingFilter) = "live-recordings-filter-${filter.name}"
    fun sort(sort: LiveRecordingSort) = "live-recordings-sort-${sort.name}"
    fun running(id: String) = "live-recordings-running-$id"
    fun stop(id: String) = "live-recordings-stop-$id"
    fun remove(id: String) = "live-recordings-remove-$id"
}

/** The words of the filter of LS-08. */
@Composable
private fun filterText(filter: LiveRecordingFilter): String = stringResource(
    when (filter) {
        LiveRecordingFilter.All -> R.string.live_recordings_filter_all
        LiveRecordingFilter.Running -> R.string.live_recordings_filter_running
        LiveRecordingFilter.Completed -> R.string.live_recordings_filter_completed
        LiveRecordingFilter.Incomplete -> R.string.live_recordings_filter_incomplete
        LiveRecordingFilter.Failed -> R.string.live_recordings_filter_failed
    },
)

@Composable
private fun sortText(sort: LiveRecordingSort): String = stringResource(
    when (sort) {
        LiveRecordingSort.Newest -> R.string.live_recordings_sort_newest
        LiveRecordingSort.Oldest -> R.string.live_recordings_sort_oldest
        LiveRecordingSort.Channel -> R.string.live_recordings_sort_channel
        LiveRecordingSort.Title -> R.string.live_recordings_sort_title
        LiveRecordingSort.Size -> R.string.live_recordings_sort_size
        LiveRecordingSort.Expiring -> R.string.live_recordings_sort_expiring
    },
)

/**
 * LS-08 «Meine Aufnahmen» of the phone (`14` 3.8; mockup `#/live/recordings`): «Geplant (5)»,
 * «Neue Aufnahme», «Auswählen»; the storage of the account in one bar with its notices; for the
 * primary profile «Aufnahmen meiner Profile · Luca, Mia»; the filter with its numbers and the
 * order; «Läuft» on top (Ansehen, Details, Beenden); the list; «Fehlgeschlagen und nicht
 * aufgenommen» closed with its number. While choosing, the rows are boxes and a bar «2 ausgewählt ·
 * 10,0 GB · Löschen» opens LD-06.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun LiveRecordingsScreen(
    ui: LiveRecordingsUi,
    running: Paged<LiveRecordingBrief>,
    grid: Paged<LiveRecordingBrief>,
    failed: Paged<LiveRecordingBrief>,
    server: HttpUrl?,
    events: LiveRecordingsEvents,
    guide: Boolean,
    snackbar: SnackbarHostState = SnackbarHostState(),
    /** Stage 6: a stack of a rule opens the list of its recordings (`?series=`); `null` shows no stacks. */
    onSeries: ((com.slouchcat.core.api.generated.models.LiveRecordingSeries) -> Unit)? = null,
) {
    val c = SlouchcatTheme.colors
    var sorting by rememberSaveable { mutableStateOf(false) }
    var failedOpen by rememberSaveable { mutableStateOf(false) }
    var asking by rememberSaveable { mutableStateOf<String?>(null) }
    var stopping by rememberSaveable { mutableStateOf<String?>(null) }
    var askingMany by rememberSaveable { mutableStateOf(false) }
    val rows = running.loaded + grid.loaded + failed.loaded
    val now = rememberNow()
    LivePage(stringResource(R.string.live_recordings_title), LiveTab.Recordings, events::onTab, snackbar, guide = guide) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
            val nothing = ui.counts?.let { it.all == 0 && it.failed == 0 && it.recording == 0 } == true && running.loaded.isEmpty() && grid.loaded.isEmpty() && failed.loaded.isEmpty()
            val firstFailed = listOf(running.items, grid.items, failed.items).firstOrNull { it is Loadable.Failed }
            // A tablet keeps the list readable instead of stretching it over 1232 dp (review N8).
            LazyColumn(Modifier.widthIn(max = LIST_MAX).fillMaxSize().testTag(LiveRecordingsKeys.LIST), contentPadding = PaddingValues(bottom = if (ui.choosing) 96.dp else 24.dp)) {
                item("tools") {
                    FlowRow(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        val scheduled = ui.scheduled?.let { stringResource(R.string.live_recordings_scheduledCount, it.toString()) } ?: stringResource(R.string.live_recordings_scheduledLink)
                        ToolButton(scheduled, SlouchcatIcon.Clock, events::onScheduled, Modifier.testTag(LiveRecordingsKeys.SCHEDULED))
                        ToolButton(stringResource(R.string.live_recordings_newRecording), SlouchcatIcon.Plus, events::onNew, Modifier.testTag(LiveRecordingsKeys.NEW))
                        if (rows.isNotEmpty()) {
                            ToolButton(
                                stringResource(if (ui.choosing) R.string.live_recordings_chooseEnd else R.string.live_recordings_chooseStart),
                                SlouchcatIcon.Check,
                                events::onChoose,
                                Modifier.testTag(LiveRecordingsKeys.CHOOSE),
                                kind = if (ui.choosing) ButtonKind.Primary else ButtonKind.Secondary,
                            )
                        }
                    }
                }
                ui.usage?.let { usage -> item("usage") { UsageMeter(usage) } }
                if (ui.profiles.isNotEmpty()) {
                    item("profiles") {
                        LinkCard(stringResource(R.string.live_recordings_profilesLink), ui.profiles.joinToString(", ") { it.name }, events::onProfiles, Modifier.testTag(LiveRecordingsKeys.PROFILES))
                    }
                }
                item("filter") {
                    val label = stringResource(R.string.live_recordings_filterLabel)
                    Row(
                        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = gutter(), vertical = 4.dp).selectableGroup().semantics { contentDescription = label },
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        for (f in LiveRecordingFilter.entries) {
                            val n = ui.counts?.let { c2 ->
                                when (f) {
                                    LiveRecordingFilter.All -> c2.all
                                    LiveRecordingFilter.Running -> c2.recording
                                    LiveRecordingFilter.Completed -> c2.completed
                                    LiveRecordingFilter.Incomplete -> c2.incomplete
                                    LiveRecordingFilter.Failed -> c2.failed
                                }
                            }
                            val text = filterText(f) + (n?.let { " $it" } ?: "")
                            SlouchcatChip(text, selected = f == ui.filter, onClick = { events.onFilter(f) }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveRecordingsKeys.filter(f)).semantics { selected = f == ui.filter })
                        }
                    }
                }
                item("sort") {
                    Box(Modifier.padding(horizontal = gutter(), vertical = 4.dp)) {
                        SlouchcatButton(
                            stringResource(R.string.live_recordings_sortLabel) + ": " + sortText(ui.sort),
                            onClick = { sorting = true },
                            kind = ButtonKind.Ghost,
                            small = true,
                            leadingIcon = SlouchcatIcon.Sort,
                            modifier = Modifier.testTag(LiveRecordingsKeys.SORT),
                        )
                    }
                }
                if (nothing) {
                    item("empty") {
                        MediaEmpty(
                            stringResource(R.string.live_recordings_empty_title),
                            body = stringResource(R.string.live_recordings_empty_body),
                            icon = SlouchcatIcon.Film,
                            actionLabel = stringResource(R.string.live_programme_toGuide),
                            action = events::onGuide,
                        )
                    }
                } else if (firstFailed != null && rows.isEmpty()) {
                    item("error") { LoadableContent(firstFailed, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
                } else if (running.items is Loadable.Loading && grid.items is Loadable.Loading) {
                    item("loading") { LoadableContent(Loadable.Loading, onRetry = events::onRetry) {} }
                } else {
                    if (running.loaded.isNotEmpty()) {
                        item("running-head") { SectionTitle(stringResource(R.string.live_recordings_runningTitle)) }
                        items(running.loaded, key = { "run-${it.id}" }) { r ->
                            if (ui.choosing) {
                                RecordingRow(r, server, onOpen = {}, choosing = true, chosen = r.id in ui.chosen, onToggle = { events.onToggle(r.id) })
                            } else {
                                RunningCard(r, now, events, onStop = { stopping = r.id })
                            }
                        }
                    }
                    if (grid.loaded.isNotEmpty()) {
                        item("grid-head") { SectionTitle(stringResource(R.string.live_recordings_gridTitle)) }
                        // Stage 6: the recordings of a rule as one stack (filter «Alle», not while choosing, from 2 on).
                        val stacks = if (onSeries != null && ui.filter == LiveRecordingFilter.All && !ui.choosing) ui.series.filter { it.count >= 2 } else emptyList()
                        items(stacks, key = { "stack-${it.ruleId}" }) { stack ->
                            SeriesStackCard(stack, server, onOpen = { onSeries?.invoke(stack) })
                            HorizontalDivider(color = c.line)
                        }
                        val stacked = stacks.mapTo(HashSet()) { it.ruleId }
                        items(if (stacked.isEmpty()) grid.loaded else grid.loaded.filter { it.ruleId !in stacked }, key = { "rec-${it.id}" }) { r ->
                            RecordingRow(
                                r,
                                server,
                                onOpen = { events.onOpen(r) },
                                onPlay = if (r.actions.play) ({ events.onPlay(r) }) else null,
                                choosing = ui.choosing,
                                chosen = r.id in ui.chosen,
                                onToggle = { events.onToggle(r.id) },
                            )
                            HorizontalDivider(color = c.line)
                        }
                        if (grid.hasMore) item("more") { MoreButton(grid.more, events::onMore) }
                    } else if (ui.filter != LiveRecordingFilter.Failed && ui.filter != LiveRecordingFilter.Running && grid.items is Loadable.Empty && running.loaded.isEmpty()) {
                        item("filtered-empty") { Text(stringResource(R.string.live_recordings_empty_filtered), style = SlouchcatType.bodySmall, color = c.tx2, modifier = Modifier.padding(gutter())) }
                    }
                    if (failed.loaded.isNotEmpty()) {
                        val open = failedOpen || ui.filter == LiveRecordingFilter.Failed
                        item("failed-head") {
                            Fold(stringResource(R.string.live_recordings_failedTitle), pluralCount(R.plurals.live_recordings_count, failed.total), open, { failedOpen = !failedOpen }, Modifier.testTag(LiveRecordingsKeys.FAILED))
                        }
                        if (open) {
                            items(failed.loaded, key = { "fail-${it.id}" }) { r ->
                                if (ui.choosing) {
                                    RecordingRow(r, server, onOpen = {}, choosing = true, chosen = r.id in ui.chosen, onToggle = { events.onToggle(r.id) }, note = recordingStateText(r))
                                } else {
                                    FailedRow(r, onOpen = { events.onOpen(r) }, onRemove = if (r.actions.delete) ({ asking = r.id }) else null)
                                }
                                HorizontalDivider(color = c.line)
                            }
                            if (failed.hasMore) item("more-failed") { MoreButton(failed.more, events::onMoreFailed) }
                        }
                    }
                }
            }
            if (ui.choosing) {
                val question = events.chosenQuestion()
                Row(
                    Modifier.align(Alignment.BottomCenter).fillMaxWidth().background(c.elev).navigationBarsPadding().padding(horizontal = gutter(), vertical = 8.dp).testTag(LiveRecordingsKeys.BULK),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Text(pluralCount(R.plurals.live_recordings_chosen, question.ids.size, fileSize(question.bytes)), style = SlouchcatType.label, color = c.tx, modifier = Modifier.weight(1f))
                    SlouchcatButton(
                        stringResource(R.string.live_recordings_delete_confirm),
                        onClick = { askingMany = true },
                        kind = ButtonKind.Danger,
                        small = true,
                        enabled = question.ids.isNotEmpty(),
                        leadingIcon = SlouchcatIcon.Trash,
                        modifier = Modifier.testTag(LiveRecordingsKeys.BULK_DELETE),
                    )
                }
            }
        }
    }
    if (sorting) {
        val title = stringResource(R.string.live_recordings_sortLabel)
        SlouchcatSheet(title, onDismiss = { sorting = false }) {
            SheetTitle(title)
            Column(Modifier.fillMaxWidth().selectableGroup()) {
                for (s in LiveRecordingSort.entries) {
                    Box(Modifier.testTag(LiveRecordingsKeys.sort(s))) {
                        Choice(sortText(s), selected = s == ui.sort) {
                            sorting = false
                            events.onSort(s)
                        }
                    }
                }
            }
            SheetButtons(1) { m -> SlouchcatButton(stringResource(R.string.common_close), onClick = { sorting = false }, kind = ButtonKind.Ghost, modifier = m) }
        }
    }
    rows.firstOrNull { it.id == asking }?.let { row ->
        val question = deleteQuestion(listOf(row))
        DeleteSheet(question, onDelete = {
            asking = null
            events.onDelete(question)
        }, onClose = { asking = null }, onStopOnly = {
            asking = null
            events.onStop(row)
        }, onStopAndDelete = {
            asking = null
            events.onStopAndDelete(row)
        })
    }
    rows.firstOrNull { it.id == stopping }?.let { row ->
        StopSheet(row.title, onStopOnly = {
            stopping = null
            events.onStop(row)
        }, onStopAndDelete = {
            stopping = null
            events.onStopAndDelete(row)
        }, onClose = { stopping = null })
    }
    if (askingMany) {
        val question = events.chosenQuestion()
        DeleteSheet(question, onDelete = {
            askingMany = false
            events.onDelete(question)
        }, onClose = { askingMany = false })
    }
}

/** «Weitere laden» of a list. */
@Composable
private fun MoreButton(more: MoreState, onMore: () -> Unit) {
    Box(Modifier.fillMaxWidth().padding(gutter()), contentAlignment = Alignment.Center) {
        SlouchcatButton(stringResource(R.string.live_recordings_more), onClick = onMore, kind = ButtonKind.Secondary, small = true, busy = more == MoreState.Loading, modifier = Modifier.testTag(LiveRecordingsKeys.MORE))
    }
}

/** A card that leads to another page (`hp-card-link`): title, line below, the arrow. */
@Composable
private fun LinkCard(title: String, line: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Row(
        modifier
            .padding(horizontal = gutter(), vertical = 6.dp)
            .fillMaxWidth()
            .heightIn(min = 56.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(c.s1)
            .border(1.dp, c.frame, RoundedCornerShape(12.dp))
            .clickable(role = Role.Button, onClick = onClick)
            .semantics(mergeDescendants = true) {}
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Column(Modifier.weight(1f)) {
            Text(title, style = SlouchcatType.rowTitle, color = c.tx)
            Text(line, style = SlouchcatType.caption, color = c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        SlouchcatIconImage(SlouchcatIcon.Right, contentDescription = null, size = 18.dp, tint = c.tx2)
    }
}

/** A closed or open section with its summary in the head (`hp-fold`, Marco's rule «zugeklappt»). */
@Composable
private fun Fold(
    title: String,
    summary: String,
    open: Boolean,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
    leading: @Composable () -> Unit = { SlouchcatIconImage(SlouchcatIcon.Alert, contentDescription = null, size = 20.dp, tint = SlouchcatTheme.colors.tx2) },
) {
    val c = SlouchcatTheme.colors
    val state = stringResource(if (open) R.string.app_state_expanded else R.string.app_state_collapsed)
    Row(
        modifier
            .fillMaxWidth()
            .heightIn(min = 56.dp)
            .clickable(role = Role.Button, onClick = onToggle)
            .semantics(mergeDescendants = true) { stateDescription = state }
            .padding(horizontal = gutter(), vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        leading()
        Column(Modifier.weight(1f)) {
            Text(title, style = SlouchcatType.rowTitle, color = c.tx, modifier = Modifier.semantics { heading() })
            Text(summary, style = SlouchcatType.caption, color = c.tx2)
        }
        SlouchcatIconImage(if (open) SlouchcatIcon.Up else SlouchcatIcon.Down, contentDescription = null, size = 20.dp, tint = c.tx2)
    }
}

/** A running recording on top of LS-08 (`hp-run`): «● Nimmt auf», title, «Testsender 1 · Nimmt auf: 20:12–21:55 · 1,2 GB bisher», Ansehen, Details, Beenden. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RunningCard(r: LiveRecordingBrief, now: Long, events: LiveRecordingsEvents, onStop: () -> Unit) {
    val c = SlouchcatTheme.colors
    Column(
        Modifier
            .padding(horizontal = gutter(), vertical = 6.dp)
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(c.s1)
            .border(1.dp, c.frame, RoundedCornerShape(12.dp))
            .padding(14.dp)
            .testTag(LiveRecordingsKeys.running(r.id)),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(Modifier.semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            RecordDot()
            Text(stringResource(R.string.live_recordings_state_recording), style = SlouchcatType.label, color = c.tx)
            Text(r.title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        }
        val size = sizeOf(r.bytes) ?: fileSize(0)
        Text(r.channelName + stringResource(R.string.format_separator) + stringResource(R.string.live_recordings_writingSince, recordingRange(r.start, r.end), size), style = SlouchcatType.caption, color = c.tx2)
        r.end?.let { end -> if (end > r.start) ProgrammeProgress(((now - r.start).toFloat() / (end - r.start)).coerceIn(0f, 1f)) }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (r.actions.play) ToolButton(stringResource(R.string.live_recordings_detail_play), SlouchcatIcon.Play, { events.onPlay(r) })
            ToolButton(stringResource(R.string.live_recordings_details), SlouchcatIcon.Info, { events.onOpen(r) }, kind = ButtonKind.Ghost)
            // «Aufnahme beenden» asks first (LD-06, review M2).
            if (r.actions.stop) ToolButton(stringResource(R.string.live_recordings_detail_stop), SlouchcatIcon.Close, onStop, Modifier.testTag(LiveRecordingsKeys.stop(r.id)), kind = ButtonKind.Ghost)
        }
    }
}

/** A failed recording (`14` 3.8): title, channel and day, the reason in words, «Entfernen». */
@Composable
private fun FailedRow(r: LiveRecordingBrief, onOpen: () -> Unit, onRemove: (() -> Unit)?) {
    val c = SlouchcatTheme.colors
    Row(Modifier.fillMaxWidth().heightIn(min = 72.dp).testTag(LiveRecordingKeys.row(r.id)), verticalAlignment = Alignment.CenterVertically) {
        Column(
            Modifier.weight(1f).clickable(role = Role.Button, onClick = onOpen).semantics(mergeDescendants = true) {}.padding(start = gutter(), end = 8.dp, top = 8.dp, bottom = 8.dp),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(r.title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
            Text(r.channelName + stringResource(R.string.format_separator) + dateText(r.start) + ", " + recordingRange(r.start, r.end), style = SlouchcatType.caption, color = c.tx2)
            Text(stringResource(liveRecordingFailRes(r.failReason)), style = SlouchcatType.caption, color = c.tx)
        }
        if (onRemove != null) {
            Box(Modifier.padding(end = gutter())) {
                val label = stringResource(R.string.live_recordings_removeLabel, r.title)
                SlouchcatButton(stringResource(R.string.live_recordings_remove), onClick = onRemove, kind = ButtonKind.Ghost, small = true, modifier = Modifier.testTag(LiveRecordingsKeys.remove(r.id)).semantics { contentDescription = label })
            }
        }
    }
}

// ---- LS-09 «Aufnahme-Detail» ---------------------------------------------------------------------

/** What LS-09 can be asked to do. */
interface LiveRecordingEvents {
    fun onBack()
    /** Plays from [from]: `LiveRecordingPlayRoute.RESUME`, `START` or `BEGINNING` (with the pre-roll). */
    fun onPlay(from: String)
    fun onStop()
    fun onStopAndDelete()
    fun onDelete()
    fun onRetention(choice: LiveRetentionSuggestion)

    /** Stage 6: LD-11 of a recording of a rule with «Diese Folge immer behalten» ([com.slouchcat.core.browse.live.LiveRetentionUi.keep]). */
    fun onKeep(ui: com.slouchcat.core.browse.live.LiveRetentionUi) = onRetention(ui.days)
    fun onExtend()
    fun onRetry()
}

/** Test tags of LS-09. */
object LiveRecordingDetailKeys {
    const val ACTIONS = "live-recording-actions"
    const val PLAY = "live-recording-detail-play"
    const val FROM_START = "live-recording-detail-from-start"
    const val FROM_PRE_ROLL = "live-recording-detail-from-pre-roll"
    const val STOP = "live-recording-detail-stop"
    const val RETENTION = "live-recording-detail-retention"
    const val DELETE = "live-recording-detail-delete"
    const val EXTEND = "live-recording-detail-extend"
    const val GAPS = "live-recording-detail-gaps"
    const val TIMELINE = "live-recording-detail-timeline"
    const val GONE = "live-recording-detail-gone"
}

/**
 * LS-09 «Aufnahme-Detail» of the phone (`14` 3.9; mockup `#/live/recordings/:id`): the picture,
 * title, «Testsender 1 · Sa 21.11., 20:13–21:55 · 1 Std. 42 Min., davon Vorlauf 2 Min. und
 * Nachlauf 10 Min.», state and size; the round actions «Abspielen» or «Weiter ab 35:12» and «Von
 * vorne», «Aufnahme beenden», «Aufbewahrung» (LD-11), «Löschen» (LD-06); the state in words with
 * the gaps («Unvollständig: 2 Lücken, zusammen 6 Minuten.» and each with its reason, the line with
 * the gaps hatched), the switches of the source, the tracks and those not recorded, the retention
 * and the origin. Another profile's recording (LS-14) names its owner; without the own «Live-TV»
 * there is no «Abspielen».
 */
@Composable
fun LiveRecordingScreen(
    state: Loadable<LiveRecordingDetail>,
    busy: Boolean,
    server: HttpUrl?,
    events: LiveRecordingEvents,
    canPlay: Boolean = true,
    snackbar: SnackbarHostState = SnackbarHostState(),
) {
    var deleting by rememberSaveable { mutableStateOf(false) }
    var stopping by rememberSaveable { mutableStateOf(false) }
    var keeping by rememberSaveable { mutableStateOf(false) }
    val detail = (state as? Loadable.Ready)?.value
    RecordingBackPage(stringResource(R.string.live_rec_player_recording), events::onBack, snackbar) {
        when {
            detail != null -> RecordingContent(detail, busy, server, events, canPlay, onDelete = { deleting = true }, onRetention = { keeping = true }, onStop = { stopping = true })
            state is Loadable.Failed && state.error == LoadError.NotFound -> MediaEmpty(
                stringResource(R.string.live_rec_player_gone),
                icon = SlouchcatIcon.Info,
                actionLabel = stringResource(R.string.common_back),
                action = events::onBack,
                modifier = Modifier.testTag(LiveRecordingDetailKeys.GONE),
            )
            else -> LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {}
        }
    }
    val recording = detail?.recording
    if (deleting && recording != null) {
        val question = deleteQuestion(listOf(recording.toBrief()))
        DeleteSheet(
            question,
            onDelete = {
                deleting = false
                events.onDelete()
            },
            onClose = { deleting = false },
            owner = recording.ownedByOtherProfile?.profileName,
            appointmentWhen = appointmentWhen(recording.start),
            onStopOnly = {
                deleting = false
                events.onStop()
            },
            onStopAndDelete = {
                deleting = false
                events.onStopAndDelete()
            },
        )
    }
    if (stopping && recording != null) {
        StopSheet(recording.title, owner = recording.ownedByOtherProfile?.profileName, onStopOnly = {
            stopping = false
            events.onStop()
        }, onStopAndDelete = {
            stopping = false
            events.onStopAndDelete()
        }, onClose = { stopping = false })
    }
    // Stage 6: a recording of a rule that keeps the last N has «Diese Folge immer behalten» (LD-11).
    if (keeping && recording != null && recording.retention.keepLast != null) {
        KeepRetentionSheet(com.slouchcat.core.browse.live.LiveRetentionUi.of(recording.toBrief()), onSave = {
            keeping = false
            events.onKeep(it)
        }, onClose = { keeping = false })
    } else if (keeping && recording != null) {
        RetentionSheet(recording.retention.choice(), onSave = {
            keeping = false
            events.onRetention(it)
        }, onClose = { keeping = false })
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RecordingContent(
    detail: LiveRecordingDetail,
    busy: Boolean,
    server: HttpUrl?,
    events: LiveRecordingEvents,
    canPlay: Boolean,
    onDelete: () -> Unit,
    onRetention: () -> Unit,
    onStop: () -> Unit,
) {
    val c = SlouchcatTheme.colors
    val r = detail.recording
    val sep = stringResource(R.string.format_separator)
    val now = rememberNow()
    val failed = r.state == LiveRecordingState.FAILED
    val owner = r.ownedByOtherProfile?.profileName
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
        if (owner != null) {
            item("owner") {
                Note(stringResource(if (canPlay) R.string.live_recordings_detail_otherPlay else R.string.live_recordings_profiles_noPlay, owner), title = stringResource(R.string.live_recordings_detail_otherTitle, owner), modifier = Modifier.padding(gutter()))
            }
        }
        item("head") {
            Column(Modifier.fillMaxWidth()) {
                RecordingPicture(server, r.image, r.channelName, Modifier.padding(horizontal = gutter()).widthIn(max = 560.dp).fillMaxWidth().aspectRatio(16f / 9f))
                Column(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(r.title, style = SlouchcatType.strong.copy(fontSize = SlouchcatType.barTitle.fontSize), color = c.tx, modifier = Modifier.semantics { heading() })
                    r.subtitle?.let { Text(it, style = SlouchcatType.bodySmall, color = c.tx) }
                    val end = r.end
                    val length = end?.let {
                        val text = lengthText(it - r.start)
                        val pre = r.preMinutes ?: 0
                        val post = r.postMinutes ?: 0
                        if (pre > 0 || post > 0) stringResource(R.string.live_recordings_detail_lengthPadded, text, pre.toString(), post.toString()) else text
                    }
                    Text(listOfNotNull(r.channelName, dateText(r.start) + ", " + recordingRange(r.start, end), length).joinToString(sep), style = SlouchcatType.caption, color = c.tx2)
                    val size = sizeOf(r.bytes)
                    val stateLine = listOfNotNull(
                        stringResource(com.slouchcat.core.browse.live.liveRecordingStateRes(r.state)),
                        size?.let { if (r.state.running) stringResource(R.string.live_recordings_detail_sizeSoFar, it) else it }.takeIf { !failed },
                    ).joinToString(sep)
                    Text(stateLine, style = SlouchcatType.label, color = c.tx)
                }
            }
        }
        item("actions") {
            FlowRow(
                Modifier.padding(horizontal = gutter(), vertical = 8.dp).fillMaxWidth().testTag(LiveRecordingDetailKeys.ACTIONS),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                val play = detail.play
                if (play != null && canPlay) {
                    val label = if (play is LiveRecordingPlay.Resume) stringResource(R.string.live_recordings_detail_resume, shownOffset(play.positionMs)) else stringResource(R.string.live_recordings_detail_play)
                    val first = if (play is LiveRecordingPlay.Resume) LiveRecordingPlayRoute.RESUME else LiveRecordingPlayRoute.START
                    RoundAction(SlouchcatIcon.Play.vector, label, on = false, onClick = { events.onPlay(first) }, modifier = Modifier.widthIn(min = 88.dp).testTag(LiveRecordingDetailKeys.PLAY))
                    if (play is LiveRecordingPlay.Resume) {
                        RoundAction(SlouchcatIcon.Rew.vector, stringResource(R.string.live_recordings_detail_fromStart), on = false, onClick = { events.onPlay(LiveRecordingPlayRoute.START) }, modifier = Modifier.widthIn(min = 88.dp).testTag(LiveRecordingDetailKeys.FROM_START))
                    }
                    // The third start of `14` 3.10 «Ab Aufnahmebeginn (mit Vorlauf)» (review M8, as the web).
                    if ((r.preMinutes ?: 0) > 0) {
                        RoundAction(SlouchcatIcon.Prev.vector, stringResource(R.string.live_rec_player_fromPreRoll), on = false, onClick = { events.onPlay(LiveRecordingPlayRoute.BEGINNING) }, modifier = Modifier.widthIn(min = 88.dp).testTag(LiveRecordingDetailKeys.FROM_PRE_ROLL))
                    }
                }
                if (r.actions.stop) {
                    // «Aufnahme beenden» asks first (LD-06 «Nur stoppen» or «Stoppen und löschen», review M2).
                    RoundAction(RecordingIcons.Stop, stringResource(R.string.live_recordings_detail_stop), on = false, enabled = !busy, onClick = onStop, modifier = Modifier.widthIn(min = 88.dp).testTag(LiveRecordingDetailKeys.STOP))
                }
                if (r.actions.extend) {
                    RoundAction(SlouchcatIcon.Clock.vector, stringResource(R.string.live_rec_extend), on = false, enabled = !busy, onClick = events::onExtend, modifier = Modifier.widthIn(min = 88.dp).testTag(LiveRecordingDetailKeys.EXTEND))
                }
                if (r.actions.retention && !failed) {
                    RoundAction(RecordingIcons.Calendar, stringResource(R.string.live_recordings_detail_retentionAction), on = false, enabled = !busy, onClick = onRetention, modifier = Modifier.widthIn(min = 88.dp).testTag(LiveRecordingDetailKeys.RETENTION))
                }
                if (r.actions.delete || (r.actions.stop && owner == null)) {
                    val label = stringResource(if (failed) R.string.live_recordings_remove else R.string.live_recordings_detail_delete)
                    RoundAction(SlouchcatIcon.Trash.vector, label, on = false, enabled = !busy, onClick = onDelete, modifier = Modifier.widthIn(min = 88.dp).testTag(LiveRecordingDetailKeys.DELETE))
                }
            }
        }
        item("state") {
            SectionTitle(stringResource(R.string.live_recordings_detail_state))
            Column(Modifier.fillMaxWidth().padding(horizontal = gutter()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                when {
                    failed -> Note(stringResource(liveRecordingFailRes(r.failReason?.let { f -> LiveRecordingBrief.FailReason.entries.firstOrNull { it.value == f.value } })), warning = true, title = stringResource(R.string.live_recordings_state_failed))
                    r.state.running -> Text(stringResource(R.string.live_recordings_writingSince, recordingRange(r.start, r.end), sizeOf(r.bytes) ?: fileSize(0)), style = SlouchcatType.bodySmall, color = c.tx)
                    detail.gaps.count > 0 -> Unit
                    r.state == LiveRecordingState.COMPLETED -> Text(stringResource(R.string.live_recordings_detail_complete), style = SlouchcatType.bodySmall, color = c.tx)
                    r.state in LIVE_RECORDING_PLANNED -> Text(stringResource(com.slouchcat.core.browse.live.liveRecordingStateRes(r.state)), style = SlouchcatType.bodySmall, color = c.tx)
                    else -> Unit
                }
                if (detail.gaps.count > 0) {
                    val minutes = ((detail.gaps.totalMs + MINUTE_MS / 2) / MINUTE_MS).toInt()
                    val gaps = pluralCount(R.plurals.live_recordings_gaps, detail.gaps.count, minutes.toString())
                    Note(
                        stringResource(R.string.live_recordings_detail_incomplete, gaps),
                        warning = true,
                        modifier = Modifier.testTag(LiveRecordingDetailKeys.GAPS),
                    )
                    for (gap in detail.lost) {
                        val reason = liveGapReasonRes(gap.reason)?.let { stringResource(it) }.orEmpty()
                        val to = gap.to
                        Text(
                            if (to != null) stringResource(R.string.live_recordings_gapAt, clockText(gap.from), clockText(to), reason) else stringResource(R.string.live_recordings_gapOpen, clockText(gap.from), reason),
                            style = SlouchcatType.caption,
                            color = c.tx,
                        )
                    }
                }
                // A running one is written up to now, not to its planned end (review N4).
                val end = if (r.state.running) now else r.end
                if (!failed && end != null && r.state !in LIVE_RECORDING_PLANNED) {
                    val pre = (r.preMinutes ?: 0) * MINUTE_MS
                    val post = (r.postMinutes ?: 0) * MINUTE_MS
                    val label = if (detail.lost.isEmpty()) stringResource(R.string.live_recordings_detail_noGaps) else pluralCount(R.plurals.live_recordings_detail_gapsHatched, detail.lost.size)
                    Box(Modifier.fillMaxWidth().semantics { contentDescription = label }.testTag(LiveRecordingDetailKeys.TIMELINE)) {
                        RecordingTimelineBar(
                            start = r.start - pre,
                            // Re-check R2: a running one has no post-roll after «jetzt» yet.
                            end = if (r.end != null && !r.state.running) end + post else end,
                            programmeFrom = r.start,
                            programmeTo = end,
                            gaps = detail.lost.map { it.from to (it.to ?: now) },
                        )
                    }
                    if (pre > 0 || post > 0 || detail.lost.isNotEmpty()) {
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            if (pre > 0 || post > 0) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    LegendSwatch(gap = false)
                                    Text(stringResource(R.string.live_recordings_detail_legendPadding), style = SlouchcatType.caption, color = c.tx2)
                                }
                            }
                            if (detail.lost.isNotEmpty()) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    LegendSwatch(gap = true)
                                    Text(stringResource(R.string.live_recordings_detail_legendGap), style = SlouchcatType.caption, color = c.tx2)
                                }
                            }
                        }
                    }
                }
                for (at in detail.switches) Note(stringResource(R.string.live_recordings_detail_switched, clockText(at)))
                if (r.filesMissing == true) Note(stringResource(R.string.live_recordings_detail_filesMissing), warning = true)
                r.tracks?.let { tracks ->
                    val unknown = stringResource(R.string.live_recordings_detail_trackUnknown)
                    val audio = mutableListOf<String>()
                    for (t in tracks.audio.orEmpty()) audio += t.label ?: t.language?.let { liveLanguageName(it) } ?: unknown
                    val subs = mutableListOf<String>()
                    for (t in tracks.subtitles.orEmpty()) subs += t.label ?: t.language?.let { liveLanguageName(it) } ?: unknown
                    if (audio.isNotEmpty()) Text(stringResource(R.string.live_recordings_detail_audio, audio.joinToString(", ")), style = SlouchcatType.caption, color = c.tx)
                    if (subs.isNotEmpty()) Text(stringResource(R.string.live_recordings_detail_subtitles, subs.joinToString(", ")), style = SlouchcatType.caption, color = c.tx)
                    if (audio.isNotEmpty() || subs.isNotEmpty()) Text(stringResource(R.string.live_recordings_detail_original), style = SlouchcatType.caption, color = c.tx2)
                }
                val outside = r.outOfStreamTracks.orEmpty()
                if (outside.isNotEmpty()) {
                    val unknown = stringResource(R.string.live_recordings_detail_trackUnknown)
                    val names = mutableListOf<String>()
                    for (t in outside) names += t.language?.let { liveLanguageName(it) } ?: unknown
                    Note(stringResource(R.string.live_recordings_detail_notRecorded, names.joinToString(", ")), title = stringResource(R.string.live_recordings_detail_notRecordedTitle))
                }
            }
        }
        item("facts") {
            SectionTitle(stringResource(R.string.live_recordings_detail_retention))
            Text(retentionText(r.retention), style = SlouchcatType.bodySmall, color = c.tx, modifier = Modifier.padding(horizontal = gutter()))
            SectionTitle(stringResource(R.string.live_recordings_detail_origin))
            val origin = detail.origin
            // Stage 6: «Serienaufnahme ‹…›» with the way to LS-11, or the words of an ended rule.
            if (!showRuleOrigin(origin)) {
            val kind = liveRecordingKindRes(origin.kind)?.let { stringResource(it) }
            val text = when {
                origin.kind == com.slouchcat.core.api.generated.models.LiveRecordingKind.INSTANT -> stringResource(R.string.live_recordings_detail_originInstant)
                kind != null -> stringResource(R.string.live_recordings_detail_originPlanned, kind, dateText(origin.createdAt))
                else -> dateText(origin.createdAt)
            }
            Text(text, style = SlouchcatType.bodySmall, color = c.tx, modifier = Modifier.padding(horizontal = gutter()))
            }
        }
    }
}

// ---- LS-11 «Geplant» -------------------------------------------------------------------------------

/** What LS-11 can be asked to do. */
interface LiveScheduledEvents {
    fun onTab(tab: LiveTab)
    fun onChange(row: LiveRecordingBrief)
    fun onCancel(row: LiveRecordingBrief)
    fun onNew()
    fun onWarnings()
    fun onMore()
    fun onRetry()
    fun onGuide()
}

/** Test tags of LS-11. */
object LiveScheduledKeys {
    const val NEW = "live-scheduled-new"
    const val WARNED = "live-scheduled-warned"
    fun row(id: String) = "live-scheduled-$id"
    fun change(id: String) = "live-scheduled-change-$id"
    fun cancel(id: String) = "live-scheduled-cancel-$id"
    fun dot(id: String) = "live-scheduled-dot-$id"
}

/**
 * LS-11 «Geplant» of the phone (`14` 3.11, tab «Termine» only in stage 5, Z-1; mockup
 * `#/live/scheduled`): «Neue Aufnahme» (LD-03), the notice «3 Termine mit Warnungen» (to LS-12),
 * the appointments by day as cards: «23:30–00:55» and «Vorlauf 2 · Nachlauf 10 Min.», channel,
 * title, kind, state («Geplant», «Startet in 4 Min.», «Warnung: Überschneidung»), «Ändern» (LD-01
 * or LD-03) and «Abbrechen» (LD-06).
 */
@Composable
fun LiveScheduledScreen(
    ui: LiveScheduledUi,
    events: LiveScheduledEvents,
    guide: Boolean,
    snackbar: SnackbarHostState = SnackbarHostState(),
    /** Stage 6: the chips «Termine · Serien · Wiederkehrend». */
    tabs: @Composable () -> Unit = {},
    /** Stage 6: «Abbrechen» of an appointment of a rule asks its own LD-06; `true` when it did. */
    onRuleCancel: (LiveRecordingBrief) -> Boolean = { false },
) {
    var cancelling by rememberSaveable { mutableStateOf<String?>(null) }
    val rows = (ui.days as? Loadable.Ready)?.value.orEmpty().flatMap { it.rows }
    val now = rememberNow()
    LivePage(
        stringResource(R.string.live_recordings_scheduled_title),
        LiveTab.Recordings,
        events::onTab,
        snackbar,
        end = if (ui.total > 0) pluralCount(R.plurals.live_recordings_scheduled_count, ui.total) else null,
        guide = guide,
    ) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        LazyColumn(Modifier.widthIn(max = LIST_MAX).fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
            item("tabs") { tabs() }
            item("tools") {
                Box(Modifier.padding(horizontal = gutter(), vertical = 4.dp)) {
                    ToolButton(stringResource(R.string.live_recordings_newRecording), SlouchcatIcon.Plus, events::onNew, Modifier.testTag(LiveScheduledKeys.NEW))
                }
            }
            if (ui.warned > 0) {
                item("warned") {
                    Column(Modifier.padding(horizontal = gutter(), vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Note(stringResource(R.string.live_recordings_scheduled_warnedBody), warning = true, title = pluralCount(R.plurals.live_recordings_scheduled_warned, ui.warned))
                        ToolButton(stringResource(R.string.live_recordings_warnings_open), SlouchcatIcon.Alert, events::onWarnings, Modifier.testTag(LiveScheduledKeys.WARNED))
                    }
                }
            }
            when (val days = ui.days) {
                is Loadable.Ready -> {
                    for (day in days.value) {
                        item("day-${day.day}") { SectionTitle(dayName(day.day)) }
                        items(day.rows, key = { it.id }) { row -> AppointmentCard(row, now, onChange = { events.onChange(row) }, onCancel = { if (!onRuleCancel(row)) cancelling = row.id }) }
                    }
                    if (ui.more) item("more") { MoreButton(MoreState.Idle, events::onMore) }
                }
                Loadable.Empty -> item("empty") {
                    MediaEmpty(stringResource(R.string.live_recordings_scheduled_empty), icon = SlouchcatIcon.Clock, actionLabel = stringResource(R.string.live_programme_toGuide), action = events::onGuide)
                }
                else -> item("state") { LoadableContent(days, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
            }
        }
        }
    }
    rows.firstOrNull { it.id == cancelling }?.let { row ->
        DeleteSheet(deleteQuestion(listOf(row)), onDelete = {
            cancelling = null
            events.onCancel(row)
        }, onClose = { cancelling = null }, appointmentWhen = appointmentWhen(row.start))
    }
}

/** The state of an appointment in words (`14` 3.11): its first warning, «Startet in 4 Min.», or its state. */
@Composable
private fun appointmentState(row: LiveRecordingBrief, now: Long): String {
    val warning = row.warnings.orEmpty().firstOrNull { it != LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API }
    val soon = ((row.start - (row.preMinutes ?: 0) * MINUTE_MS - now) / MINUTE_MS).toInt()
    return when {
        warning != null && warning !in NOTE_KINDS -> stringResource(R.string.live_recordings_scheduled_warning, warningKindText(warning))
        warning != null -> stringResource(R.string.live_recordings_scheduled_note, warningKindText(warning))
        row.state == LiveRecordingState.SCHEDULED && soon in 0..SOON_MINUTES -> pluralCount(R.plurals.live_recordings_scheduled_soon, soon.coerceAtLeast(1))
        else -> stringResource(com.slouchcat.core.browse.live.liveRecordingStateRes(row.state))
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AppointmentCard(row: LiveRecordingBrief, now: Long, onChange: (() -> Unit)?, onCancel: (() -> Unit)?) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    Column(
        Modifier
            .padding(horizontal = gutter(), vertical = 6.dp)
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(c.s1)
            .border(1.dp, c.frame, RoundedCornerShape(12.dp))
            .padding(14.dp)
            .testTag(LiveScheduledKeys.row(row.id)),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Column(Modifier.semantics(mergeDescendants = true) {}, verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(row.title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
            val pre = row.preMinutes ?: 0
            val post = row.postMinutes ?: 0
            val padding = if (pre > 0 || post > 0) stringResource(R.string.live_recordings_scheduled_padding, pre.toString(), post.toString()) else stringResource(R.string.live_recordings_scheduled_noPadding)
            Text(recordingRange(row.start, row.end) + sep + padding, style = SlouchcatType.caption, color = c.tx2)
            Text(listOfNotNull(row.channelName, com.slouchcat.core.browse.live.liveRowKindRes(row)?.let { stringResource(it) }).joinToString(sep), style = SlouchcatType.caption, color = c.tx2)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                // `StatusDot` of LS-11 (review N10): red while it records, yellow with a warning, quiet else.
                val warned = row.warnings.orEmpty().any { it != LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API && it !in NOTE_KINDS }
                when {
                    row.state.running -> RecordDot()
                    else -> androidx.compose.foundation.layout.Box(Modifier.padding(1.dp).size(8.dp).clip(androidx.compose.foundation.shape.CircleShape).background(if (warned) c.warn else c.tx3).testTag(LiveScheduledKeys.dot(row.id)))
                }
                Text(appointmentState(row, now), style = SlouchcatType.label, color = c.tx)
            }
            row.adjustedFrom?.let { before -> Text(stringResource(R.string.live_recordings_scheduled_adjustedText, clockText(row.start), clockText(before)), style = SlouchcatType.caption, color = c.tx2) }
        }
        if (onChange != null || onCancel != null) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End), modifier = Modifier.fillMaxWidth()) {
                if (onChange != null && (row.actions.edit || row.actions.retention)) {
                    val label = stringResource(R.string.live_recordings_scheduled_editLabel, row.title)
                    SlouchcatButton(stringResource(R.string.live_recordings_scheduled_edit), onClick = onChange, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Settings, modifier = Modifier.testTag(LiveScheduledKeys.change(row.id)).semantics { contentDescription = label })
                }
                if (onCancel != null && row.actions.delete) {
                    val label = stringResource(R.string.live_recordings_scheduled_cancelLabel, row.title)
                    SlouchcatButton(stringResource(R.string.live_recordings_scheduled_cancel), onClick = onCancel, kind = ButtonKind.Ghost, small = true, leadingIcon = SlouchcatIcon.Close, modifier = Modifier.testTag(LiveScheduledKeys.cancel(row.id)).semantics { contentDescription = label })
                }
            }
        }
    }
}

// ---- LS-12 «Konflikte und Warnungen» -----------------------------------------------------------

/** What LS-12 can be asked to do. */
interface LiveWarningsEvents {
    fun onBack()
    fun onAcknowledge(row: LiveRecordingBrief, kinds: List<LiveWarningKind>)
    fun onCandidates(row: LiveRecordingBrief)
    fun onChoose(row: LiveRecordingBrief, ref: String)
    fun onCancel(row: LiveRecordingBrief)
    fun onOtherChannel(row: LiveRecordingBrief)
    fun onTidy()
    fun onScheduled()
    fun onRetry()
}

/** Test tags of LS-12. */
object LiveWarningsKeys {
    const val EMPTY = "live-warnings-empty"
    fun card(id: String) = "live-warnings-$id"
    fun ok(id: String) = "live-warnings-ok-$id"
    fun cancel(id: String) = "live-warnings-cancel-$id"
    fun other(id: String) = "live-warnings-other-$id"
    fun tidy(id: String) = "live-warnings-tidy-$id"
    fun choose(id: String) = "live-warnings-choose-$id"
    fun candidate(ref: String) = "live-warnings-candidate-$ref"
}

/** The kinds that are notes and hide with «OK» (`14` 3.12; web: `acknowledge` only for these). */
private val NOTE_KINDS = setOf(LiveWarningKind.OVERLAP, LiveWarningKind.DUPLICATE, LiveWarningKind.TIME_CHANGED, LiveWarningKind.DST_GAP)

/**
 * LS-12 «Konflikte und Warnungen» of the phone (`14` 3.12; mockup `#/live/scheduled/warnings`):
 * the sentence that there are no tuners, then one card per appointment with its warnings in words
 * and their actions: «Aufnahmen aufräumen» (Kontingent, to LS-08 by size), «Anderen Sender wählen»
 * and «Abbrechen» (Sender weg), «Löschen» (nicht mehr im Programm), «Einzelaufnahme entfernen»
 * (doppelt), «Sendung wählen …» (nicht eindeutig), «OK» (notes). Empty: «Alles in Ordnung.».
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun LiveWarningsScreen(
    state: Loadable<List<LiveRecordingWarnings>>,
    candidates: Map<String, List<LiveProgrammeBrief>>,
    events: LiveWarningsEvents,
    snackbar: SnackbarHostState = SnackbarHostState(),
) {
    val c = SlouchcatTheme.colors
    var choosing by rememberSaveable { mutableStateOf<String?>(null) }
    var cancelling by rememberSaveable { mutableStateOf<String?>(null) }
    val list = (state as? Loadable.Ready)?.value.orEmpty()
    RecordingBackPage(stringResource(R.string.live_recordings_warnings_title), events::onBack, snackbar) {
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
            item("intro") { Text(stringResource(R.string.live_recordings_warnings_intro), style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.padding(horizontal = gutter(), vertical = 6.dp)) }
            when (state) {
                is Loadable.Ready -> items(state.value, key = { it.recording.id }) { w -> WarningCard(w, events, onChoose = { choosing = w.recording.id }, onCancel = { cancelling = w.recording.id }) }
                Loadable.Empty -> item("empty") {
                    MediaEmpty(stringResource(R.string.live_recordings_warnings_emptyTitle), body = stringResource(R.string.live_recordings_warnings_empty), icon = SlouchcatIcon.Check, actionLabel = stringResource(R.string.live_recordings_warnings_toScheduled), action = events::onScheduled, modifier = Modifier.testTag(LiveWarningsKeys.EMPTY))
                }
                else -> item("state") { LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
            }
        }
    }
    list.firstOrNull { it.recording.id == choosing }?.let { w ->
        val found = candidates[w.recording.id]
        val title = stringResource(R.string.live_recordings_warnings_chooseTitle)
        SlouchcatSheet(title, onDismiss = { choosing = null }) {
            SheetTitle(title)
            SectionTitle(stringResource(R.string.live_recordings_warnings_candidates))
            when {
                found == null -> LoadableContent(Loadable.Loading, onRetry = {}) {}
                found.isEmpty() -> Text(stringResource(R.string.live_recordings_warnings_noCandidates), style = SlouchcatType.bodySmall, color = c.tx, modifier = Modifier.padding(horizontal = gutter()))
                else -> Column(Modifier.fillMaxWidth().selectableGroup()) {
                    for (p in found) {
                        Box(Modifier.testTag(LiveWarningsKeys.candidate(p.ref))) {
                            Choice(p.title, selected = false, detail = programmeWhen(p)) {
                                choosing = null
                                events.onChoose(w.recording, p.ref)
                            }
                        }
                    }
                }
            }
            SheetButtons(1) { m -> SlouchcatButton(stringResource(R.string.common_cancel), onClick = { choosing = null }, kind = ButtonKind.Ghost, modifier = m) }
        }
    }
    list.firstOrNull { it.recording.id == cancelling }?.let { w ->
        DeleteSheet(deleteQuestion(listOf(w.recording)), onDelete = {
            cancelling = null
            events.onCancel(w.recording)
        }, onClose = { cancelling = null }, appointmentWhen = appointmentWhen(w.recording.start))
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun WarningCard(w: LiveRecordingWarnings, events: LiveWarningsEvents, onChoose: () -> Unit, onCancel: () -> Unit) {
    val c = SlouchcatTheme.colors
    val r = w.recording
    // The frame in the colour of its notices (review N7: a red frame around yellow notices read as two things).
    val warned = w.warnings.any { it.severity != LiveWarning.Severity.INFO } || r.matchState == LiveRecordingBrief.MatchState.AMBIGUOUS
    val danger = w.warnings.any { it.severity == LiveWarning.Severity.DANGER }
    Column(
        Modifier
            .padding(horizontal = gutter(), vertical = 6.dp)
            .testTag(LiveWarningsKeys.card(r.id))
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(c.s1)
            // The frame after the severity (`14` 3.12, re-check R3): «Gefahr» red, a warning yellow, a note quiet.
            .border(1.dp, if (danger) c.danger else if (warned) c.warn else c.frame, RoundedCornerShape(12.dp))
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Column(Modifier.semantics(mergeDescendants = true) {}, verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(r.title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
            Text(r.channelName + stringResource(R.string.format_separator) + dateText(r.start) + ", " + recordingRange(r.start, r.end), style = SlouchcatType.caption, color = c.tx2)
        }
        if (r.matchState == LiveRecordingBrief.MatchState.AMBIGUOUS) Note(stringResource(R.string.live_recordings_warning_ambiguous, r.title), warning = true)
        WarningNotes(w.warnings, r)
        val kinds = w.warnings.map { it.kind }.toSet()
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (r.matchState == LiveRecordingBrief.MatchState.AMBIGUOUS) {
                ToolButton(stringResource(R.string.live_recordings_warnings_choose), SlouchcatIcon.List, {
                    events.onCandidates(r)
                    onChoose()
                }, Modifier.testTag(LiveWarningsKeys.choose(r.id)))
            }
            if (LiveWarningKind.QUOTA in kinds) ToolButton(stringResource(R.string.live_recordings_warnings_tidy), SlouchcatIcon.Trash, events::onTidy, Modifier.testTag(LiveWarningsKeys.tidy(r.id)))
            if (LiveWarningKind.CHANNEL_GONE in kinds && r.actions.edit) ToolButton(stringResource(R.string.live_recordings_warnings_otherChannel), SlouchcatIcon.Tv, { events.onOtherChannel(r) }, Modifier.testTag(LiveWarningsKeys.other(r.id)))
            val cancelText = when {
                LiveWarningKind.CHANNEL_GONE in kinds -> R.string.live_recordings_scheduled_cancel
                LiveWarningKind.PROGRAMME_GONE in kinds || LiveWarningKind.DUPLICATE in kinds -> R.string.live_recordings_detail_delete
                else -> null
            }
            if (cancelText != null && r.actions.delete) ToolButton(stringResource(cancelText), SlouchcatIcon.Close, onCancel, Modifier.testTag(LiveWarningsKeys.cancel(r.id)), kind = ButtonKind.Ghost)
            val notes = w.warnings.map { it.kind }.filter { it in NOTE_KINDS }
            if (notes.isNotEmpty()) ToolButton(stringResource(R.string.live_recordings_warnings_ok), SlouchcatIcon.Check, { events.onAcknowledge(r, notes) }, Modifier.testTag(LiveWarningsKeys.ok(r.id)), kind = ButtonKind.Ghost)
        }
    }
}

// ---- LS-14 «Aufnahmen meiner Profile» -----------------------------------------------------------

/** What LS-14 can be asked to do. */
interface LiveProfileRecordingsEvents {
    fun onBack()
    fun onOpen(profileId: Long)
    fun onPlay(row: LiveRecordingBrief)
    fun onDelete(row: LiveRecordingBrief)
    fun onRetry()

    /** A row: the recording's detail (LS-09, review M6). */
    fun onOpenRecording(row: LiveRecordingBrief) = Unit
}

/** Test tags of LS-14. */
object LiveProfileRecordingsKeys {
    const val NO_PLAY = "live-profile-recordings-no-play"
    fun profile(id: Long) = "live-profile-recordings-$id"
    fun avatar(id: Long) = "live-profile-recordings-avatar-$id"
    fun scheduled(id: String) = "live-profile-recordings-scheduled-$id"
}

/**
 * LS-14 «Aufnahmen meiner Profile» of the phone, the primary profile only (`14` 3.14; mockup
 * `#/live/recordings/profiles`): the sentence that only profiles with an age limit appear, the
 * storage, one closed section per profile («Mia · 4 Aufnahmen · 3,3 GB · 2 geplant»); open: its
 * recordings with «Abspielen» and «Löschen» (without progress, DR-21; LD-06 «Mia sieht die
 * Aufnahme danach nicht mehr.»), its appointments only to read and «Planungen ändert nur Mia
 * selbst.». Without the own «Live-TV» (A-12, [canPlay] false) no «Abspielen» and no appointments,
 * with «Zum Abspielen braucht dein Profil selbst Live-TV.».
 */
@Composable
fun LiveProfileRecordingsScreen(
    state: Loadable<List<LiveProfileRecordings>>,
    open: Map<Long, LiveProfileOpen>,
    usage: LiveRecordingUsage?,
    canPlay: Boolean,
    server: HttpUrl?,
    events: LiveProfileRecordingsEvents,
    snackbar: SnackbarHostState = SnackbarHostState(),
    /** Stage 6: the rules of the opened profiles, read only; `null` shows none. */
    rules: ProfileRules? = null,
) {
    val c = SlouchcatTheme.colors
    var deleting by rememberSaveable { mutableStateOf<String?>(null) }
    val sep = stringResource(R.string.format_separator)
    RecordingBackPage(stringResource(R.string.live_recordings_profiles_title), events::onBack, snackbar) {
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
            item("intro") { Text(stringResource(R.string.live_recordings_profiles_intro), style = SlouchcatType.bodySmall, color = c.tx, modifier = Modifier.padding(horizontal = gutter(), vertical = 6.dp)) }
            if (!canPlay) {
                item("no-play") { Note(stringResource(R.string.live_recordings_profiles_noPlayBody), title = stringResource(R.string.live_recordings_profiles_noPlay), modifier = Modifier.padding(gutter()).testTag(LiveProfileRecordingsKeys.NO_PLAY)) }
            }
            usage?.let { u -> item("usage") { UsageMeter(u) } }
            when (state) {
                is Loadable.Ready -> for (p in state.value) {
                    val opened = open[p.profileId]
                    item("profile-${p.profileId}") {
                        val summary = listOfNotNull(
                            pluralCount(R.plurals.live_recordings_count, p.count),
                            fileSize(p.bytes),
                            p.scheduled?.takeIf { it > 0 && canPlay }?.let { pluralCount(R.plurals.live_recordings_profiles_scheduled, it) },
                        ).joinToString(sep)
                        // The head with the profile's avatar (review M6), not a warning sign.
                        Fold(p.name, summary, opened != null, { events.onOpen(p.profileId) }, Modifier.testTag(LiveProfileRecordingsKeys.profile(p.profileId))) {
                            com.slouchcat.core.design.Avatar(p.name, p.accent?.value, Modifier.testTag(LiveProfileRecordingsKeys.avatar(p.profileId)), size = 36.dp)
                        }
                    }
                    // Stage 6: the rules of the profile before the sentence «Planungen ändert nur … selbst.» (review N6).
                    if (opened != null) profileLists(p, opened, canPlay, server, events, onDelete = { deleting = it.id }) { if (rules != null) profileRules(p.profileId, p.name, opened.rules, rules) }
                }
                Loadable.Empty -> item("empty") { MediaEmpty(stringResource(R.string.live_recordings_empty_title), icon = SlouchcatIcon.Users) }
                else -> item("state") { LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
            }
        }
    }
    val all = open.entries.flatMap { (id, o) -> (o.recordings as? Loadable.Ready)?.value.orEmpty().map { id to it } }
    all.firstOrNull { it.second.id == deleting }?.let { (profileId, row) ->
        val owner = (state as? Loadable.Ready)?.value?.firstOrNull { it.profileId == profileId }?.name
        DeleteSheet(deleteQuestion(listOf(row)), onDelete = {
            deleting = null
            events.onDelete(row)
        }, onClose = { deleting = null }, owner = owner)
    }
}

private fun LazyListScope.profileLists(
    p: LiveProfileRecordings,
    opened: LiveProfileOpen,
    canPlay: Boolean,
    server: HttpUrl?,
    events: LiveProfileRecordingsEvents,
    onDelete: (LiveRecordingBrief) -> Unit,
    beforeReadOnly: LazyListScope.() -> Unit = {},
) {
    when (val recordings = opened.recordings) {
        is Loadable.Ready -> items(recordings.value, key = { "p${p.profileId}-${it.id}" }) { r ->
            RecordingRow(
                r,
                server,
                onOpen = { events.onOpenRecording(r) },
                onPlay = if (canPlay && r.actions.play) ({ events.onPlay(r) }) else null,
                onDelete = if (r.actions.delete) ({ onDelete(r) }) else null,
                showProgress = false,
            )
        }
        Loadable.Empty -> item("p${p.profileId}-none") {
            Text(androidx.compose.ui.res.stringResource(R.string.live_recordings_profiles_noRecordings, p.name), style = SlouchcatType.bodySmall, color = SlouchcatTheme.colors.tx2, modifier = Modifier.padding(horizontal = gutter(), vertical = 8.dp))
        }
        else -> item("p${p.profileId}-state") { LoadableContent(recordings, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
    }
    val scheduled = opened.scheduled ?: return
    item("p${p.profileId}-planned-head") { SectionTitle(androidx.compose.ui.res.stringResource(R.string.live_recordings_profiles_plannedCaption, p.name)) }
    when (scheduled) {
        is Loadable.Ready -> items(scheduled.value, key = { "p${p.profileId}-s-${it.id}" }) { r ->
            Box(Modifier.testTag(LiveProfileRecordingsKeys.scheduled(r.id))) { AppointmentCard(r, rememberNow(), onChange = null, onCancel = null) }
        }
        Loadable.Empty -> item("p${p.profileId}-s-none") {
            Text(androidx.compose.ui.res.stringResource(R.string.live_recordings_profiles_noScheduled), style = SlouchcatType.bodySmall, color = SlouchcatTheme.colors.tx2, modifier = Modifier.padding(horizontal = gutter(), vertical = 8.dp))
        }
        else -> item("p${p.profileId}-s-state") { LoadableContent(scheduled, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
    }
    beforeReadOnly()
    item("p${p.profileId}-readonly") {
        Text(androidx.compose.ui.res.stringResource(R.string.live_recordings_profiles_readOnly, p.name), style = SlouchcatType.caption, color = SlouchcatTheme.colors.tx2, modifier = Modifier.padding(horizontal = gutter(), vertical = 8.dp))
    }
}

/** «Startet in 4 Min.» up to this many minutes before the pre-roll. */
private const val SOON_MINUTES = 60

/** The widest a list of the recordings grows on a tablet (review N8). */
private val LIST_MAX = 840.dp
