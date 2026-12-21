package com.slouchcat.app.tv.recordings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.browse.recordings.recordingTitle
import com.slouchcat.core.browse.recordings.recordingWaitRes
import com.slouchcat.core.browse.recordings.ruleState
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R

/** Test tags of the recording area of «Fernsehen». */
internal object RecordingsAreaKeys {
    const val AREA = "recordings-area"
    const val ALL = "recordings-area-all"

    fun block(name: String) = "recordings-area-$name"

    fun retry(name: String) = "recordings-area-retry-$name"
}

/** The keys of the area in the page's focus memory. */
internal object RecordingsAreaFocus {
    const val ALL = "area-all"

    fun item(id: String) = "area-$id"

    fun retry(name: String) = "area-retry-$name"
}

/**
 * The recording area beside the channels (concept 32, 14.2 and 14.9, mockup `tvRecArea`): the
 * same blocks in the same order as the web, built from tiles and cards of the TV: the storage,
 * «Läuft gerade», «Geplant» (the next two, waiting ones first), «Serienaufnahmen» (two),
 * «Zuletzt aufgenommen» (three), «Alle Aufnahmen» on top ([onAll], `null` while there is no such
 * page). An empty block says so in a sentence, a block that did not load says so with «Erneut
 * versuchen». OK on a finished tile opens its page, on another its menu; the menu key and OK held open every menu (E-M21). Not shown at all without recordings (E-M9).
 */
@Composable
internal fun RecordingsArea(recordings: TvRecordings, focus: FocusMemory, onAll: (() -> Unit)?, modifier: Modifier = Modifier) {
    val state = recordings.state
    val storage = (state.storage as? Loadable.Ready)?.value
    val folderGone = storage?.state == LiveRecordingFolderState.LiveRecordingFolderStateUnavailable
    // The block whose «Erneut versuchen» was chosen: once it answers, the focus goes to its first
    // entry (or back to the button), not lost with the button (H-9 of the review of 7c). The state
    // may reach the page a frame after the choice: the old failure counts as no answer until the
    // block was seen loading or its state changed (B-2 of the second review).
    var pending by remember { mutableStateOf<PendingRetry?>(null) }
    val retry: (String) -> Unit = { name ->
        pending = PendingRetry(name, blockState(name, recordings))
        if (name == STORAGE) recordings.retry() else recordings.retryRow(tabOf(name))
    }
    Column(
        modifier.testTag(RecordingsAreaKeys.AREA).verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(TvDimens.l),
    ) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            Text(stringResource(R.string.liveTv_recordings_title), style = TvType.h2, modifier = Modifier.weight(1f).semantics { heading() })
            if (onAll != null) {
                TvButton(
                    stringResource(R.string.liveTv_recordings_area_all),
                    onClick = onAll,
                    icon = SlouchcatIcon.Right.vector,
                    kind = TvButtonKind.Ghost,
                    small = true,
                    modifier = Modifier.focusKey(focus, RecordingsAreaFocus.ALL).testTag(RecordingsAreaKeys.ALL),
                )
            }
        }
        storage?.let { RecordingStorage(it) }
        if (recordings.failed) {
            // The storage did not answer: no block can be shown, the area says so (H-10 of the review of 7c).
            Failed(stringResource(R.string.tv_liveTv_recordingsFailed), STORAGE, focus, retry, whole = true)
            return@Column
        }
        Block(stringResource(R.string.liveTv_recordings_area_running), count = state.running.total, name = RUNNING) {
            PagedBlock(state.running, RUNNING, focus, retry, empty = stringResource(R.string.liveTv_recordings_empty_running_title)) { items ->
                items.forEach { Line(it, recordings, focus, folderGone) }
            }
        }
        Block(stringResource(R.string.liveTv_recordings_area_upcoming), count = state.upcoming.total, name = UPCOMING) {
            PagedBlock(state.upcoming, UPCOMING, focus, retry, empty = stringResource(R.string.liveTv_recordings_empty_upcoming_title)) { items ->
                // Waiting ones first, with their reason (14.2).
                items.sortedBy { if (it.state == LiveRecordingState.LiveRecordingStateWaiting) 0 else 1 }.take(SCHEDULE).forEach { Line(it, recordings, focus, folderGone) }
            }
        }
        val rules = state.rules
        Block(stringResource(R.string.liveTv_recordings_area_rules), count = (rules as? Loadable.Ready)?.value?.size ?: 0, name = RULES) {
            when (rules) {
                Loadable.Loading -> TvBusy(stringResource(R.string.app_state_loading))
                Loadable.Empty -> Empty(stringResource(R.string.liveTv_recordings_empty_rules_title))
                is Loadable.Failed -> Failed(stringResource(R.string.liveTv_recordings_area_rules), RULES, focus, retry)
                is Loadable.Ready -> if (rules.value.isEmpty()) Empty(stringResource(R.string.liveTv_recordings_empty_rules_title)) else rules.value.take(SCHEDULE).forEach { RuleLine(it, recordings, focus) }
            }
        }
        Block(stringResource(R.string.liveTv_recordings_area_recent), count = 0, name = RECENT) {
            PagedBlock(state.library, RECENT, focus, retry, empty = stringResource(R.string.liveTv_recordings_empty_library_title), emptyBody = stringResource(R.string.tv_liveTv_recentEmptyBody)) { items ->
                // A row that scrolls (mockup `row-scroll`): the cards keep their form, a fallback card
                // its width, so the word of its state has the room (W-2 of the design review of 7c).
                Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(TvDimens.gap)) {
                    items.take(RECENT_CARDS).forEach { recording ->
                        RecordingCard(
                            recording,
                            recordings.images,
                            onClick = { recordings.open(recording) },
                            modifier = Modifier.focusKey(focus, RecordingsAreaFocus.item(recording.id)),
                            onMenu = { held -> recordings.menu(recording, held) },
                        )
                    }
                }
            }
        }
    }
    val waiting = pending
    val answered = waiting?.let { blockAnswer(it.name, recordings) }
    val fresh = waiting != null && (waiting.seen || blockState(waiting.name, recordings) !== waiting.before)
    LaunchedEffect(waiting, answered, fresh) {
        val now = waiting ?: return@LaunchedEffect
        if (answered == null) {
            if (!now.seen) pending = now.copy(seen = true)
            return@LaunchedEffect
        }
        if (!fresh) return@LaunchedEffect
        pending = null
        focus.focus(answered.ifEmpty { if (onAll != null) RecordingsAreaFocus.ALL else RecordingsAreaFocus.retry(now.name) })
    }
}

/** «Erneut versuchen» of the block [name] on its way: its state at the choice ([before]) and whether it was seen loading. */
private data class PendingRetry(val name: String, val before: Any?, val seen: Boolean = false)

/** The state of the block [name] as the view model hands it on: a new reading is a new object. */
private fun blockState(name: String, recordings: TvRecordings): Any? {
    val state = recordings.state
    return when (name) {
        STORAGE -> state.storage
        RUNNING -> state.running.items
        UPCOMING -> state.upcoming.items
        RULES -> state.rules
        else -> state.library.items
    }
}

/**
 * Where the focus goes once the block [name] answered after «Erneut versuchen»: its first entry,
 * its button again when it failed again, `""` when it is empty; `null` while it loads.
 */
private fun blockAnswer(name: String, recordings: TvRecordings): String? {
    val state = recordings.state
    fun paged(paged: Paged<LiveRecording>, order: (List<LiveRecording>) -> List<LiveRecording> = { it }): String? = when (paged.items) {
        Loadable.Loading -> null
        is Loadable.Failed -> RecordingsAreaFocus.retry(name)
        else -> order(paged.loaded).firstOrNull()?.let { RecordingsAreaFocus.item(it.id) } ?: ""
    }
    return when (name) {
        STORAGE -> when {
            state.storage == Loadable.Loading -> null
            recordings.failed -> RecordingsAreaFocus.retry(STORAGE)
            else -> ""
        }
        RUNNING -> paged(state.running)
        UPCOMING -> paged(state.upcoming) { list -> list.sortedBy { if (it.state == LiveRecordingState.LiveRecordingStateWaiting) 0 else 1 } }
        RULES -> when (val rules = state.rules) {
            Loadable.Loading -> null
            is Loadable.Failed -> RecordingsAreaFocus.retry(name)
            is Loadable.Ready -> rules.value.firstOrNull()?.let { RecordingsAreaFocus.item(it.id) } ?: ""
            Loadable.Empty -> ""
        }
        else -> paged(state.library)
    }
}

/** The list of a block, for its own «Erneut versuchen». */
private fun tabOf(name: String) = when (name) {
    RUNNING -> RecordingsTab.Running
    UPCOMING -> RecordingsTab.Upcoming
    RULES -> RecordingsTab.Rules
    else -> RecordingsTab.Library
}

/** A block of the area: its title (with the number of the server) and its content. */
@Composable
private fun Block(title: String, count: Int, name: String, content: @Composable () -> Unit) {
    val c = SlouchcatTheme.colors
    Column(Modifier.fillMaxWidth().testTag(RecordingsAreaKeys.block(name)), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            Text(title, style = TvType.largeStrong, color = c.tx, modifier = Modifier.semantics { heading() })
            if (count > 0) Text(count.toString(), style = TvType.body, color = c.tx3)
        }
        content()
    }
}

/** A list of the server in a block: loading, empty (a sentence), failed (with «Erneut versuchen»), or its entries. */
@Composable
private fun PagedBlock(paged: Paged<LiveRecording>, name: String, focus: FocusMemory, onRetry: (String) -> Unit, empty: String, emptyBody: String? = null, content: @Composable (List<LiveRecording>) -> Unit) {
    when (val items = paged.items) {
        Loadable.Loading -> TvBusy(stringResource(R.string.app_state_loading))
        Loadable.Empty -> Empty(empty, emptyBody)
        is Loadable.Failed -> Failed(blockTitle(name), name, focus, onRetry)
        is Loadable.Ready -> if (items.value.isEmpty()) Empty(empty, emptyBody) else content(items.value)
    }
}

@Composable
private fun blockTitle(name: String): String = stringResource(
    when (name) {
        RUNNING -> R.string.liveTv_recordings_area_running
        UPCOMING -> R.string.liveTv_recordings_area_upcoming
        RULES -> R.string.liveTv_recordings_area_rules
        else -> R.string.liveTv_recordings_area_recent
    },
)

@Composable
private fun Empty(title: String, body: String? = null) {
    val c = SlouchcatTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Text(title, style = TvType.body, color = c.tx2)
        if (body != null) Text(body, style = TvType.small, color = c.tx3)
    }
}

/**
 * «‹Block› liess sich nicht laden.» (or, [whole], [title] as the sentence of the whole area) and
 * «Erneut versuchen» (focusable, a key of the page's memory).
 */
@Composable
private fun Failed(title: String, name: String, focus: FocusMemory, onRetry: (String) -> Unit, whole: Boolean = false) {
    Column(verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        TvNote(if (whole) title else stringResource(R.string.liveTv_recordings_area_failed, title), tone = NoteTone.Warn, small = true)
        TvButton(
            stringResource(R.string.app_state_retry),
            onClick = { onRetry(name) },
            icon = SlouchcatIcon.Refresh.vector,
            small = true,
            modifier = Modifier.focusKey(focus, RecordingsAreaFocus.retry(name)).testTag(RecordingsAreaKeys.retry(name)),
        )
    }
}

/** A running, planned or waiting recording as a tile; [folderGone]: a waiting one waits for the folder (14.9). */
@Composable
private fun Line(recording: LiveRecording, recordings: TvRecordings, focus: FocusMemory, folderGone: Boolean) {
    val separator = stringResource(R.string.format_separator)
    val waiting = recording.state == LiveRecordingState.LiveRecordingStateWaiting
    val running = recording.state == LiveRecordingState.LiveRecordingStateRecording
    val line = when {
        running -> recording.programme?.subtitle ?: recording.channelName
        waiting && recording.windowStart.isBefore(java.time.OffsetDateTime.now()) -> stringResource(R.string.format_dayTime, stringResource(R.string.liveTv_recordings_since), clockTime(recording.windowStart)) + separator + recording.channelName
        else -> dayText(recording.start) + separator + timeRange(recording.start, recording.end) + separator + recording.channelName
    }
    val why = when {
        waiting && folderGone -> stringResource(R.string.liveTv_recordings_waitReason_storage_unavailable)
        waiting -> recordingWaitRes(recording.waitReason)?.let { stringResource(it) }
        running -> listOfNotNull(runningText(recording, java.time.OffsetDateTime.now()), recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_createdBy, it) }).joinToString(separator)
        else -> recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_createdBy, it) }
    }
    RecordingLine(
        logo = recordings.images?.liveLogo(recording.channelId),
        title = recordingTitle(recording),
        line = line,
        why = why,
        badge = stateBadge(recording.state),
        onClick = { recordings.open(recording) },
        onMenu = { held -> recordings.menu(recording, held) },
        warn = waiting,
        modifier = Modifier.focusKey(focus, RecordingsAreaFocus.item(recording.id)).testTag(RecordingTileKeys.line(recording.id)),
    )
}

/** A series rule as a tile: channel and next episode, its state with word and hint. */
@Composable
private fun RuleLine(rule: LiveRecordingRule, recordings: TvRecordings, focus: FocusMemory) {
    val separator = stringResource(R.string.format_separator)
    val state = ruleState(rule)
    val next = rule.next?.let { stringResource(R.string.liveTv_recordings_rule_next, dayTime(it.start)) } ?: stringResource(R.string.liveTv_recordings_rule_noNext)
    RecordingLine(
        logo = recordings.images?.liveLogo(rule.channelId),
        title = rule.title,
        line = rule.channelName + separator + next,
        why = if (state.ok) pluralCount(R.plurals.liveTv_recordings_rule_recorded, rule.recordings) else stringResource(state.hint),
        badge = ruleBadge(state, stringResource(state.word)),
        onClick = { recordings.openRule(rule) },
        onMenu = { held -> recordings.ruleMenu(rule, held) },
        modifier = Modifier.focusKey(focus, RecordingsAreaFocus.item(rule.id)).testTag(RecordingTileKeys.line(rule.id)),
    )
}

private const val RUNNING = "running"
private const val UPCOMING = "upcoming"
private const val RULES = "rules"
private const val RECENT = "recent"
private const val STORAGE = "storage"

/** «Geplant» and «Serienaufnahmen» show this many (14.2). */
private const val SCHEDULE = 2

/** «Zuletzt aufgenommen» shows this many. */
private const val RECENT_CARDS = 3
