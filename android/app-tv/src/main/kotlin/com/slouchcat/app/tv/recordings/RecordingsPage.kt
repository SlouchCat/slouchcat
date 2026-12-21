package com.slouchcat.app.tv.recordings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.ControlChip
import com.slouchcat.app.tv.browse.EmptyAction
import com.slouchcat.app.tv.browse.EmptyState
import com.slouchcat.app.tv.browse.PageHead
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.shell.besideClock
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvCardRow
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.neighbourOf
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.browse.recordings.ruleState
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.RecordingFilter
import com.slouchcat.core.strings.R

/** Test tags and focus keys of the page «Aufnahmen». */
internal object RecordingsPageKeys {
    const val PAGE = "recordings-page"
    const val RETRY = "recordings-retry"
    const val EMPTY = "recordings-empty"
    const val HINT = "recordings-hint"
    const val HEAD = "recordings-head"
    const val GUIDE = "recordings-guide"
    const val EMPTY_GUIDE = "recordings-empty-guide"
    const val RUNNING = "run"
    const val UPCOMING = "plan"
    const val RULES = "rule"
    const val LIBRARY = "done"

    fun row(rowKey: String) = "recordings-row-$rowKey"

    fun retry(rowKey: String) = "recordings-retry-$rowKey"

    fun filter(filter: RecordingFilter) = "recordings-filter-${filter.name.lowercase()}"

    /** The focus key of a card, as [TvCardRow] names it. */
    fun card(rowKey: String, id: String) = "$rowKey-$id"
}

/**
 * The page «Aufnahmen» of the TV (concept 32, E-M15, 14.3 and 14.9): in the frame of the shell,
 * one page of rows instead of tabs: «Läuft gerade», «Geplant» (waiting ones first), «Serienregeln»
 * and «Fertig» with the chips «Alle», «Filme», «Serien», «Sendungen» (E-M3); no search on the TV
 * (E-M22). A row the server has nothing for is left out, «Fertig» always stands (with its empty
 * sentence); a row that did not load says so with «Erneut versuchen». The storage on top with its
 * warnings (nearly full, quota reached, folder unavailable). OK on a finished card opens its page
 * (a series its series, a rule the series of the rule), on a running or planned one its menu; the
 * menu key and OK held open the menu of every card (E-M21, said in a line on top); a card that went (deleted, ended) hands the focus to its neighbour. Without the right or
 * a folder the page says so (the rail has no entry then, E-M9). «Programmführer» in the head, and
 * on a page without any recording below its sentence, opens «Fernsehen» with the guide open
 * ([onGuide], W-7 of the design review of 7c; mockup `#tv/aufnahmen`, `#tv/aufnahmen-leer`).
 */
@Composable
internal fun RecordingsPage(recordings: TvRecordings, focus: FocusMemory, onGuide: (() -> Unit)?) {
    val state = recordings.state
    val start = LocalContentStart.current
    val title = stringResource(R.string.liveTv_recordings_title)
    Column(Modifier.fillMaxSize().testTag(RecordingsPageKeys.PAGE).padding(top = TvDimens.safeY)) {
        when (val storage = state.storage) {
            Loadable.Loading -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { TvBusy(stringResource(R.string.app_state_loading)) }
            is Loadable.Failed -> if (storage.notFound) Off(title, start) else Failed(title, start, focus, recordings.retry)
            Loadable.Empty -> Off(title, start)
            is Loadable.Ready -> Rows(recordings, focus, start, title, onGuide)
        }
    }
}

private val Loadable.Failed.notFound: Boolean get() = error == com.slouchcat.core.media.LoadError.NotFound

/** Without the right or a folder: the page says so; Back leaves it. */
@Composable
private fun Off(title: String, start: androidx.compose.ui.unit.Dp) {
    Column(Modifier.padding(start = start, end = TvDimens.safeX)) {
        PageHead(SlouchcatIcon.Record.vector, title, null)
        EmptyState(SlouchcatIcon.Record.vector, title, stringResource(R.string.tv_liveTv_recordingsOff), Modifier.testTag(RecordingsPageKeys.EMPTY))
    }
}

/** The storage did not answer: what happened and «Erneut versuchen» with the focus. */
@Composable
private fun Failed(title: String, start: androidx.compose.ui.unit.Dp, focus: FocusMemory, onRetry: () -> Unit) {
    Column(Modifier.padding(start = start, end = TvDimens.safeX), verticalArrangement = Arrangement.spacedBy(TvDimens.l)) {
        PageHead(SlouchcatIcon.Record.vector, title, null)
        EmptyState(SlouchcatIcon.Alert.vector, stringResource(R.string.tv_liveTv_recordingsFailed), null) {
            TvButton(
                stringResource(R.string.app_state_retry),
                onClick = {
                    // The button goes with the error: the focus waits for the page.
                    focus.focus(RecordingsPageKeys.filter(RecordingFilter.All))
                    onRetry()
                },
                icon = SlouchcatIcon.Refresh.vector,
                kind = TvButtonKind.Primary,
                modifier = Modifier.focusKey(focus, RecordingsPageKeys.RETRY).testTag(RecordingsPageKeys.RETRY),
            )
        }
    }
    focus.StartFocus(RecordingsPageKeys.RETRY)
}

@Composable
private fun Rows(recordings: TvRecordings, focus: FocusMemory, start: androidx.compose.ui.unit.Dp, title: String, onGuide: (() -> Unit)?) {
    val state = recordings.state
    val storage = (state.storage as? Loadable.Ready)?.value
    val running = state.running
    val upcoming = state.upcoming
    val rules = state.rules
    val library = state.library
    val all = state.running.total + state.upcoming.total + state.library.total + ((rules as? Loadable.Ready)?.value?.size ?: 0)
    // Something to show, or a filter to take back: only then the hint of the menus and the chips
    // (H-f of the design review of 7c: a page without recordings has no card with a menu).
    val some = all > 0 || library.loaded.isNotEmpty() || state.filter != RecordingFilter.All
    // No recording at all, known once every row and the rules are read (L-4 of the review of the
    // correction round: not while «Läuft» or «Geplant» still load). It stays while the page reads
    // again (the return from the guide), so the focus on the way to the guide is not lost.
    // Each row with its list, in the order of the page (N-1 of the closing review of 7c: the pairs
    // are made here, not by zipping two lists in different orders).
    val rows = listOf(
        RecordingsPageKeys.RUNNING to running.items,
        RecordingsPageKeys.UPCOMING to upcoming.items,
        RecordingsPageKeys.RULES to rules,
        RecordingsPageKeys.LIBRARY to library.items,
    )
    val lists = rows.map { it.second }
    val read = lists.none { it is Loadable.Loading || it is Loadable.Failed }
    var wasEmpty by rememberSaveable { mutableStateOf(false) }
    val nothing = !some && (read || wasEmpty)
    SideEffect { if (read) wasEmpty = nothing }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(TvDimens.xl)) {
        Column(Modifier.padding(start = start, end = TvDimens.safeX), verticalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            Row(Modifier.besideClock().testTag(RecordingsPageKeys.HEAD), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.xl)) {
                PageHead(SlouchcatIcon.Record.vector, title, all.takeIf { it > 0 }?.toString(), Modifier.weight(1f))
                if (onGuide != null) {
                    TvButton(
                        stringResource(R.string.liveTv_guide),
                        onClick = onGuide,
                        icon = SlouchcatIcon.Grid.vector,
                        modifier = Modifier.focusKey(focus, RecordingsPageKeys.GUIDE).testTag(RecordingsPageKeys.GUIDE),
                    )
                }
            }
            storage?.let { RecordingStorage(it, Modifier.widthIn(max = TvDimens.Dialog.Width)) }
            // E-M21: the menu of a card is named on the page, no action is only a gesture.
            if (some) Text(stringResource(R.string.tv_liveTv_menuHint), style = TvType.small, color = SlouchcatTheme.colors.tx3, modifier = Modifier.testTag(RecordingsPageKeys.HINT))
        }
        RecordingRow(stringResource(R.string.liveTv_recordings_tabs_running), RecordingsPageKeys.RUNNING, running, recordings, focus, start)
        // Waiting ones first, with their reason (14.3).
        RecordingRow(stringResource(R.string.liveTv_recordings_tabs_upcoming), RecordingsPageKeys.UPCOMING, upcoming, recordings, focus, start) { list ->
            list.sortedBy { if (it.state == LiveRecordingState.LiveRecordingStateWaiting) 0 else 1 }
        }
        RuleRow(rules, recordings, focus, start)
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            Row(Modifier.padding(start = start, end = TvDimens.safeX), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.m)) {
                Text(stringResource(R.string.liveTv_recordings_tabs_library), style = TvType.largeStrong, modifier = Modifier.padding(end = TvDimens.l))
                // The chips choose among recordings; without any they fall away like an empty row.
                if (some) for (filter in RecordingFilter.entries) {
                    ControlChip(
                        filterName(filter),
                        icon = SlouchcatIcon.Filter.vector,
                        onClick = { recordings.filter(filter) },
                        on = state.filter == filter,
                        modifier = Modifier.focusKey(focus, RecordingsPageKeys.filter(filter)).testTag(RecordingsPageKeys.filter(filter)),
                    )
                }
            }
            val empty = if (state.filter == RecordingFilter.All) stringResource(R.string.liveTv_recordings_empty_library_title) else stringResource(R.string.liveTv_recordings_emptyFilter)
            RecordingRow(null, RecordingsPageKeys.LIBRARY, library, recordings, focus, start, always = true, empty = empty, emptyBody = stringResource(R.string.tv_liveTv_recentEmptyBody).takeIf { state.filter == RecordingFilter.All })
            // No recording at all: the way to the guide below the sentence (muster page 2, TA-1).
            if (nothing && onGuide != null) {
                Box(Modifier.padding(start = start, top = TvDimens.s)) {
                    EmptyAction(
                        stringResource(R.string.liveTv_guide),
                        SlouchcatIcon.Grid.vector,
                        onGuide,
                        Modifier.focusKey(focus, RecordingsPageKeys.EMPTY_GUIDE).testTag(RecordingsPageKeys.EMPTY_GUIDE),
                    )
                }
            }
        }
    }
    // The start: the card that had the focus; one that went hands it to its neighbour of before;
    // else the first card of the first row; without any recording the way to the guide (K-4 of the
    // design review of 7c), else the chip of the filter, else «Erneut versuchen» of a row, else while
    // the rows load «Programmführer» in the head.
    val order = buildList {
        running.loaded.forEach { add(RecordingsPageKeys.card(RecordingsPageKeys.RUNNING, it.id)) }
        upcoming.loaded.forEach { add(RecordingsPageKeys.card(RecordingsPageKeys.UPCOMING, it.id)) }
        (rules as? Loadable.Ready)?.value?.forEach { add(RecordingsPageKeys.card(RecordingsPageKeys.RULES, it.id)) }
        library.loaded.forEach { add(RecordingsPageKeys.card(RecordingsPageKeys.LIBRARY, it.id)) }
    }
    var before by remember { mutableStateOf(order) }
    val last = focus.last
    // «Erneut versuchen» of a row that loaded now: its first card (H-9 of the review of 7c).
    val retried = rows.map { it.first }
        .firstOrNull { last == RecordingsPageKeys.retry(it) }
        ?.let { row -> order.firstOrNull { it.startsWith("$row-") } }
    val fallback = when {
        retried != null -> retried
        last != null && last in before && last !in order -> neighbourOf(last, before, order) ?: order.firstOrNull()
        else -> order.firstOrNull()
    } ?: when {
        nothing && onGuide != null -> RecordingsPageKeys.EMPTY_GUIDE
        some -> RecordingsPageKeys.filter(state.filter)
        else -> rows
            .firstOrNull { (_, items) -> items is Loadable.Failed }
            ?.let { (row, _) -> RecordingsPageKeys.retry(row) }
            // While the rows still load there is no chip yet: «Programmführer» in the head holds the
            // focus, so the page is never without it (N-4 of the closing review of 7c).
            ?: RecordingsPageKeys.GUIDE.takeIf { onGuide != null && lists.any { it is Loadable.Loading } }
            ?: RecordingsPageKeys.filter(state.filter)
    }
    // The head held the focus only for the loading: once the rows are read, the start takes it on.
    // Not when the head had it before (back from the guide): then it stays there.
    var holding by remember { mutableStateOf(false) }
    val loadingFocus = fallback == RecordingsPageKeys.GUIDE
    LaunchedEffect(loadingFocus) {
        if (loadingFocus) {
            if (focus.last == null) holding = true
        } else if (holding) {
            holding = false
            if (focus.last == RecordingsPageKeys.GUIDE) focus.focus(fallback)
        }
    }
    LaunchedEffect(order) { before = order }
    // The fallback counts too: the page found empty only after its first frame takes the way to the guide.
    focus.StartFocus(fallback, order, fallback)
}

@Composable
private fun filterName(filter: RecordingFilter): String = stringResource(
    when (filter) {
        RecordingFilter.All -> R.string.liveTv_recordings_page_media_all
        RecordingFilter.Movies -> R.string.liveTv_recordings_page_media_movie
        RecordingFilter.Shows -> R.string.liveTv_recordings_page_media_show
        RecordingFilter.Programmes -> R.string.liveTv_recordings_page_media_programme
    },
)

/** The tab of a row key, for «Erneut versuchen» and the next page. */
private fun tabOf(rowKey: String) = when (rowKey) {
    RecordingsPageKeys.RUNNING -> RecordingsTab.Running
    RecordingsPageKeys.UPCOMING -> RecordingsTab.Upcoming
    RecordingsPageKeys.RULES -> RecordingsTab.Rules
    else -> RecordingsTab.Library
}

/**
 * A row of recordings: its cards (poster, else the fallback card); left out while empty unless
 * [always] (then [empty] says so); a failure with «Erneut versuchen». The end of the row coming into
 * view asks for the next page.
 */
@Composable
private fun RecordingRow(
    title: String?,
    rowKey: String,
    paged: Paged<LiveRecording>,
    recordings: TvRecordings,
    focus: FocusMemory,
    start: androidx.compose.ui.unit.Dp,
    always: Boolean = false,
    empty: String? = null,
    emptyBody: String? = null,
    order: (List<LiveRecording>) -> List<LiveRecording> = { it },
) {
    val items = paged.items
    when {
        items is Loadable.Failed -> RowFailed(title ?: stringResource(R.string.liveTv_recordings_tabs_library), rowKey, focus, start) { recordings.retryRow(tabOf(rowKey)) }
        items is Loadable.Loading -> if (always) Box(Modifier.padding(start = start)) { TvBusy(stringResource(R.string.app_state_loading)) }
        paged.loaded.isEmpty() -> if (always && empty != null) RowEmpty(empty, emptyBody, start)
        else -> {
            val shown = order(paged.loaded)
            TvCardRow(title, shown, key = { it.id }, focus = focus, rowKey = rowKey, modifier = Modifier.testTag(RecordingsPageKeys.row(rowKey))) { recording, modifier ->
                val index = shown.indexOf(recording)
                RecordingCard(
                    recording,
                    recordings.images,
                    onClick = { recordings.open(recording) },
                    onMenu = { held -> recordings.menu(recording, held) },
                    modifier = modifier.onFocusChanged { if (it.hasFocus && paged.hasMore && index >= shown.size - MORE_AHEAD) recordings.more(tabOf(rowKey)) },
                )
            }
        }
    }
}

/** «Serienregeln»: a card per rule (the fallback card: logo, channel, title, next episode, its state). */
@Composable
private fun RuleRow(rules: Loadable<List<LiveRecordingRule>>, recordings: TvRecordings, focus: FocusMemory, start: androidx.compose.ui.unit.Dp) {
    val title = stringResource(R.string.liveTv_recordings_tabs_rules)
    when (rules) {
        is Loadable.Failed -> RowFailed(title, RecordingsPageKeys.RULES, focus, start) { recordings.retryRow(RecordingsTab.Rules) }
        is Loadable.Ready -> if (rules.value.isNotEmpty()) {
            TvCardRow(title, rules.value, key = { it.id }, focus = focus, rowKey = RecordingsPageKeys.RULES, modifier = Modifier.testTag(RecordingsPageKeys.row(RecordingsPageKeys.RULES))) { rule, modifier ->
                val ruleState = ruleState(rule)
                val word = stringResource(ruleState.word)
                val next = rule.next?.let { stringResource(R.string.liveTv_recordings_rule_next, dayTime(it.start)) } ?: stringResource(R.string.liveTv_recordings_rule_noNext)
                val separator = stringResource(R.string.format_listSeparator)
                RecordingFallbackCard(
                    logo = recordings.images?.liveLogo(rule.channelId),
                    overline = rule.channelName,
                    title = rule.title,
                    line = next,
                    said = listOf(word, rule.title, rule.channelName, next).joinToString(separator),
                    badge = ruleBadge(ruleState, word),
                    progress = null,
                    onClick = { recordings.openRule(rule) },
                    modifier = modifier.testTag(RecordingTileKeys.fallback(rule.id)),
                    onMenu = { held -> recordings.ruleMenu(rule, held) },
                )
            }
        }
        else -> Unit
    }
}

@Composable
private fun RowEmpty(text: String, body: String?, start: androidx.compose.ui.unit.Dp) {
    val c = SlouchcatTheme.colors
    Column(Modifier.padding(start = start, end = TvDimens.safeX).fillMaxWidth().testTag(RecordingsPageKeys.EMPTY), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Text(text, style = TvType.body, color = c.tx2)
        if (body != null) Text(body, style = TvType.small, color = c.tx3)
    }
}

/** «‹Reihe› liess sich nicht laden.» and «Erneut versuchen». */
@Composable
private fun RowFailed(title: String, rowKey: String, focus: FocusMemory, start: androidx.compose.ui.unit.Dp, onRetry: () -> Unit) {
    Column(Modifier.padding(start = start, end = TvDimens.safeX), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        Text(title, style = TvType.largeStrong)
        TvNote(stringResource(R.string.liveTv_recordings_area_failed, title), tone = NoteTone.Warn, small = true)
        TvButton(
            stringResource(R.string.app_state_retry),
            onClick = onRetry,
            icon = SlouchcatIcon.Refresh.vector,
            small = true,
            modifier = Modifier.focusKey(focus, RecordingsPageKeys.retry(rowKey)).testTag(RecordingsPageKeys.retry(rowKey)),
        )
    }
}

/** The next page is asked for this many cards before the end of a row. */
private const val MORE_AHEAD = 4
