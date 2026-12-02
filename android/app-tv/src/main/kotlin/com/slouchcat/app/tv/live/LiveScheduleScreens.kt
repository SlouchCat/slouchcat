package com.slouchcat.app.tv.live

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.EmptyAction
import com.slouchcat.app.tv.browse.EmptyState
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.common.LoadableContent
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvActions
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDialog
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingWarnings
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LiveScheduledUi
import com.slouchcat.core.browse.live.running
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R

/* LS-11 and LS-12 of the TV app (concept 28 stage 5, `14` 3.11, 3.12, 5.7; mockup `tv/js/pages-3.js`). */

/** What LS-11 can be asked to do. */
interface LiveScheduledEvents {
    fun onTab(tab: LiveTab)
    fun onNew()
    fun onWarnings()
    fun onChange(row: LiveRecordingBrief)
    fun onCancel(row: LiveRecordingBrief)
    fun onGuide()
    fun onNearEnd()
    fun onRetry()

    /** Stage 6: «Zur Sendung» of an appointment with its programme (`programmeRef`): LS-06. */
    fun onProgramme(row: LiveRecordingBrief) = Unit
}

/**
 * LS-11 «Geplant» on the TV (`14` 3.11 TV: a list, OK opens a side menu; mockup `#/live/scheduled`),
 * only the tab «Termine» in stage 5 (Z-1): «Neue Aufnahme» (LD-03), «3 Termine mit Warnungen»
 * (LS-12), the appointments by day, each with its time and padding, channel, title and kind, and
 * its state («Geplant», «Startet in 4 Min.», «Nimmt auf», «Warnung: Überschneidung»). OK on a row
 * opens «Ändern» (LD-01 or LD-03) and «Nicht aufnehmen» (LD-06) as far as the server allows.
 */
@Composable
fun LiveScheduledScreen(ui: LiveScheduledUi, events: LiveScheduledEvents, guide: Boolean = false, now: Long = rememberNow(),
    /** The dialogs of the page over it; [restore] gives the focus back to what opened them. */
    dialogs: @Composable (restore: () -> Unit) -> Unit = {},
    /** Stage 6: the tabs «Serien» and «Wiederkehrend»; `null` (or no count) hides them (a server before 1.53.0). */
    rules: LiveScheduledRules? = null,
) {
    val focus = rememberFocusMemory()
    val tabs = rules?.takeIf { ui.seriesCount != null || ui.recurringCount != null }
    val ruleTab = tabs?.ui?.takeIf { tabs.tab != LiveScheduledTab.Upcoming }
    var menu by rememberSaveable { mutableStateOf<String?>(null) }
    val days = (ui.days as? Loadable.Ready)?.value.orEmpty()
    val rows = days.flatMap { it.rows }
    Column(Modifier.fillMaxSize().padding(top = TvDimens.safeY)) {
        LiveHead(
            stringResource(R.string.live_recordings_scheduled_title),
            ui.total.takeIf { ui.days is Loadable.Ready }?.let { pluralCount(R.plurals.live_recordings_scheduled_count, it) },
            LiveTab.Recordings,
            focus,
            events::onTab,
            guide = guide,
        )
        FlowRow(
            Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l),
            horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
            verticalArrangement = Arrangement.spacedBy(TvDimens.m),
        ) {
            if (tabs != null) ScheduledTabButtons(tabs.tab, focus, tabs.onTab)
            TvButton(stringResource(R.string.live_recordings_newRecording), onClick = events::onNew, icon = SlouchcatIcon.Plus.vector, kind = TvButtonKind.Ghost, modifier = Modifier.focusKey(focus, RecordingKeys.NEW).testTag(RecordingKeys.NEW))
            if (ui.warned > 0) {
                TvButton(pluralCount(R.plurals.live_recordings_scheduled_warned, ui.warned), onClick = events::onWarnings, icon = SlouchcatIcon.Alert.vector, modifier = Modifier.focusKey(focus, RecordingKeys.WARNINGS).testTag(RecordingKeys.WARNINGS))
            }
        }
        if (ruleTab != null) RulesTab(ruleTab, tabs.events, focus) else when (val state = ui.days) {
            is Loadable.Ready -> LazyColumn(
                state = rememberLazyListState(),
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l, bottom = TvDimens.safeY),
                verticalArrangement = Arrangement.spacedBy(TvDimens.s),
            ) {
                for (day in state.value) {
                    item(key = "day-${day.day}") {
                        val ms = day.day.atStartOfDay(java.time.ZoneId.systemDefault()).toInstant().toEpochMilli()
                        Text(dayText(ms), style = TvType.largeStrong, color = SlouchcatTheme.colors.tx, modifier = Modifier.padding(top = TvDimens.m).semantics { heading() })
                    }
                    items(day.rows, key = { it.id }) { row ->
                        ScheduledRow(
                            row,
                            now,
                            onClick = { menu = row.id },
                            modifier = Modifier
                                .focusKey(focus, RecordingKeys.scheduled(row.id))
                                .testTag(RecordingKeys.scheduled(row.id))
                                .onFocusChanged { if (it.isFocused && rows.indexOf(row) >= rows.size - NEAR_END_ROWS) events.onNearEnd() },
                        )
                    }
                }
            }
            Loadable.Empty -> EmptyState(
                SlouchcatIcon.Clock.vector,
                stringResource(R.string.live_recordings_scheduled_empty),
                null,
                modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
                action = if (guide) {
                    { EmptyAction(stringResource(R.string.live_home_guide), SlouchcatIcon.Grid.vector, events::onGuide, Modifier.focusKey(focus, RecordingKeys.EMPTY).testTag(RecordingKeys.EMPTY)) }
                } else {
                    null
                },
            )
            else -> LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l), retryModifier = Modifier.focusKey(focus, RecordingKeys.RETRY)) {}
        }
    }
    focus.StartFocus(
        when {
            ruleTab != null -> rulesStartKey(ruleTab)
            rows.isNotEmpty() -> RecordingKeys.scheduled(rows.first().id)
            ui.days is Loadable.Failed -> RecordingKeys.RETRY
            ui.days == Loadable.Empty && guide -> RecordingKeys.EMPTY
            else -> RecordingKeys.NEW
        },
        ui.days::class,
        tabs?.tab,
        ruleTab?.list?.items?.let { it::class },
    )
    dialogs { focus.restore() }
    val open = rows.firstOrNull { it.id == menu }
    if (open != null) {
        ScheduledMenu(open, now, onChange = {
            menu = null
            focus.restore()
            events.onChange(open)
        }, onCancel = {
            menu = null
            focus.restore()
            events.onCancel(open)
        }, onDismiss = {
            menu = null
            focus.restore()
        }, onProgramme = {
            menu = null
            focus.restore()
            events.onProgramme(open)
        })
    }
}

/** Stage 6: the tab of LS-11 shown, its change, and the rules of a tab «Serien» or «Wiederkehrend» ([ui] `null` on «Termine»). */
class LiveScheduledRules(val tab: LiveScheduledTab, val onTab: (LiveScheduledTab) -> Unit, val ui: LiveRulesTabUi?, val events: LiveRulesEvents)

/** «Geplant», «Ruht», «Startet in 4 Min.», «Nimmt auf», «Warnung: Kontingent», «Hinweis: Überschneidung». */
@Composable
fun appointmentState(row: LiveRecordingBrief, now: Long): Pair<String, NoteTone> {
    val warnings = row.warnings.orEmpty().filter { it != LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API }
    val conflict = warnings.firstOrNull { it !in NOTE_KINDS }
    val minutes = ((row.start - (row.preMinutes ?: 0) * MINUTE_MS - now + MINUTE_MS - 1) / MINUTE_MS).toInt()
    return when {
        row.state.running -> stringResource(R.string.live_recordings_state_recording) to NoteTone.Bad
        conflict != null -> stringResource(R.string.live_recordings_scheduled_warning, warningKind(conflict).orEmpty()) to NoteTone.Warn
        warnings.isNotEmpty() -> stringResource(R.string.live_recordings_scheduled_note, warningKind(warnings.first()).orEmpty()) to NoteTone.Plain
        row.state == LiveRecordingState.SUSPENDED -> stringResource(R.string.live_recordings_state_suspended) to NoteTone.Plain
        minutes in 1..SOON_MINUTES -> pluralCount(R.plurals.live_recordings_scheduled_soon, minutes) to NoteTone.Plain
        else -> stringResource(R.string.live_recordings_state_scheduled) to NoteTone.Plain
    }
}

/** «Vorlauf 2 · Nachlauf 10 Min.» or «ohne Vor- und Nachlauf». */
@Composable
fun paddingText(row: LiveRecordingBrief): String {
    val pre = row.preMinutes ?: 0
    val post = row.postMinutes ?: 0
    return if (pre == 0 && post == 0) stringResource(R.string.live_recordings_scheduled_noPadding) else stringResource(R.string.live_recordings_scheduled_padding, pre.toString(), post.toString())
}

/** A row of LS-11 (`tvp-pr`): time and padding · channel · title and kind · state; one row is one focus. */
@Composable
private fun ScheduledRow(row: LiveRecordingBrief, now: Long, onClick: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusMenuItem)
    val (state, tone) = appointmentState(row, now)
    val range = coreRange(row)
    val padding = paddingText(row)
    val title = fullTitle(row.title, row.subtitle)
    val kind = rowKindWord(row)
    var focused by remember { mutableStateOf(false) }
    Surface(
        onClick = onClick,
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = TvDimens.Browse.ProfileRow)
            .onFocusChanged { focused = it.isFocused }
            .semantics(mergeDescendants = true) { contentDescription = listOf(range, padding, row.channelName, title, kind, state).filter { it.isNotEmpty() }.joinToString(", ") },
        shape = ClickableSurfaceDefaults.shape(shape = shape),
        colors = ClickableSurfaceDefaults.colors(containerColor = c.s1, contentColor = c.tx, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
        border = ClickableSurfaceDefaults.border(
            border = Border(BorderStroke(TvDimens.borderThin, c.frame), shape = shape),
            focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = shape),
        ),
        scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScaleSmall),
    ) {
        val ink = if (focused) c.bg else null
        // Centred in the row's height (a row has at least the height of a profile row).
        Row(Modifier.fillMaxWidth().align(Alignment.CenterStart).padding(horizontal = TvDimens.m, vertical = TvDimens.s), horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.width(TvDimens.Card.Wide).testTag(RecordingKeys.scheduledTime(row.id))) {
                Text(range, style = TvType.bodyStrong, maxLines = 1)
                Text(padding, style = TvType.small, color = ink ?: c.tx2, maxLines = 1)
            }
            Text(listOfNotNull(row.channelNumber?.toString(), row.channelName).joinToString(" "), style = TvType.body, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.width(TvDimens.Card.Wide))
            Column(Modifier.weight(1f)) {
                Text(title, style = TvType.largeStrong, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (kind.isNotEmpty()) Text(kind, style = TvType.small, color = ink ?: c.tx2, maxLines = 1)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.xs), verticalAlignment = Alignment.CenterVertically) {
                if (row.state.running) RecordingSign(state, running = true) else {
                    if (tone != NoteTone.Plain) TvIcon(SlouchcatIcon.Alert, TvDimens.Browse.Icon, tint = ink ?: c.warn)
                    Text(state, style = TvType.label, color = ink ?: if (tone == NoteTone.Warn) c.warn else c.tx, maxLines = 1)
                }
            }
        }
    }
}

/** OK on a row of LS-11 (`tvOcc`): the appointment, its state and warnings, the expected size, «Ändern», «Nicht aufnehmen». */
@Composable
private fun ScheduledMenu(row: LiveRecordingBrief, now: Long, onChange: () -> Unit, onCancel: () -> Unit, onDismiss: () -> Unit, onProgramme: () -> Unit = {}) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    val sep = stringResource(R.string.format_separator)
    TvSideMenu(fullTitle(row.title, row.subtitle), onDismiss = onDismiss, initialFocus = first) {
        Text(listOf(row.channelName, whenText(row.start), rowKindWord(row)).filter { it.isNotEmpty() }.joinToString(sep), style = TvType.body, color = c.tx2)
        Text(appointmentState(row, now).first, style = TvType.bodyStrong, color = c.tx, modifier = Modifier.padding(top = TvDimens.s))
        Text(paddingText(row), style = TvType.small, color = c.tx2)
        Text(retentionText(row.retention), style = TvType.small, color = c.tx2)
        val expected = row.expectedBytes
        Text(stringResource(R.string.live_recordings_scheduled_expected), style = TvType.small, color = c.tx, modifier = Modifier.padding(top = TvDimens.s))
        Text(expected?.let { stringResource(R.string.live_recordings_scheduled_about, sizeText(it)) } ?: stringResource(R.string.live_recordings_scheduled_sizeUnknown), style = TvType.small, color = c.tx2)
        row.adjustedFrom?.let { Text(stringResource(R.string.live_recordings_scheduled_adjustedText, clockText(row.start), clockText(it)), style = TvType.small, color = c.tx2) }
        Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            var focusSet = false
            fun Modifier.firstItem(): Modifier = if (!focusSet) {
                focusSet = true
                focusRequester(first)
            } else {
                this
            }
            if (row.actions.edit || row.actions.retention) {
                TvMenuItem(stringResource(R.string.live_recordings_scheduled_edit), onClick = onChange, icon = RecordingIcons.Edit, modifier = Modifier.firstItem().testTag(RecordingKeys.MENU_EDIT))
            }
            if (row.actions.delete) {
                TvMenuItem(stringResource(R.string.live_recordings_delete_notRecord), onClick = onCancel, icon = SlouchcatIcon.Close.vector, modifier = Modifier.firstItem().testTag(RecordingKeys.MENU_CANCEL))
            }
            // Stage 6 (`14` 3.11 TV «Zur Sendung»): the details of its programme, while the appointment has one.
            if (row.programmeRef != null) {
                TvMenuItem(stringResource(R.string.live_recordings_scheduled_toProgramme), onClick = onProgramme, icon = SlouchcatIcon.Info.vector, modifier = Modifier.firstItem().testTag(RuleKeys.MENU_PROGRAMME))
            }
            TvMenuItem(stringResource(R.string.common_close), onClick = onDismiss, icon = SlouchcatIcon.Back.vector, chevron = false, modifier = Modifier.firstItem())
        }
    }
}

/** One card of LS-12: an appointment and one of its warnings ([warning] `null`: unclear, `matchState`). */
data class WarningCard(val key: String, val row: LiveRecordingBrief, val warning: LiveWarning?, val other: LiveRecordingBrief?)

/**
 * The cards of LS-12 (web `cardsOf`): one per appointment and warning, an overlap of two appointments
 * once; an appointment whose programme is unclear (`matchState` missing or ambiguous) without the
 * warning «Nicht mehr im Programm» gets a card of its own.
 */
fun warningCards(items: List<LiveRecordingWarnings>): List<WarningCard> {
    val byId = items.associate { it.recording.id to it.recording }
    val seen = mutableSetOf<String>()
    val cards = mutableListOf<WarningCard>()
    for (item in items) {
        val row = item.recording
        for (warning in item.warnings) {
            if (warning.kind == LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API) continue
            val otherId = warning.otherRecordingId
            val key = if (warning.kind == LiveWarningKind.OVERLAP && otherId != null) "overlap-${listOf(row.id, otherId).sorted().joinToString("-")}" else "${warning.kind.value}-${row.id}"
            if (!seen.add(key)) continue
            cards += WarningCard(key, row, warning, otherId?.let(byId::get))
        }
        val unclear = (row.matchState == LiveRecordingBrief.MatchState.MISSING || row.matchState == LiveRecordingBrief.MatchState.AMBIGUOUS) &&
            item.warnings.none { it.kind == LiveWarningKind.PROGRAMME_GONE }
        if (unclear) cards += WarningCard("programme_gone-${row.id}", row, null, null)
    }
    return cards
}

/** What LS-12 can be asked to do. */
interface LiveWarningsEvents {
    fun onTab(tab: LiveTab)
    fun onScheduled()
    fun onTidy()
    fun onAcknowledge(row: LiveRecordingBrief, kind: LiveWarningKind)
    fun onCandidates(row: LiveRecordingBrief)
    fun onChoose(row: LiveRecordingBrief, ref: String)
    fun onOtherChannel(row: LiveRecordingBrief)
    fun onCancel(row: LiveRecordingBrief)
    fun onRetry()
}

/**
 * LS-12 «Konflikte und Warnungen» on the TV (`14` 3.12; mockup `#/live/scheduled/warnings`): the
 * sentence that there are no tuners, «Zu den geplanten Aufnahmen», then a card per warning (its
 * kind, what it means, the appointment); OK opens LD-07 with what helps: «Aufnahmen aufräumen»
 * (Kontingent), «Anderen Sender wählen» (Sender weg, a manual one), «Sendung wählen …» (unclear),
 * «OK» (the notes), «Nicht aufnehmen», «Schliessen». Empty: «Alles in Ordnung.»
 */
@Composable
fun LiveWarningsScreen(
    state: Loadable<List<LiveRecordingWarnings>>,
    candidates: Map<String, List<LiveProgrammeBrief>>,
    events: LiveWarningsEvents,
    guide: Boolean = false,
    /** The dialogs of the page over it; [restore] gives the focus back to what opened them. */
    dialogs: @Composable (restore: () -> Unit) -> Unit = {},
) {
    val c = SlouchcatTheme.colors
    val focus = rememberFocusMemory()
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    var choosing by rememberSaveable { mutableStateOf<String?>(null) }
    val cards = (state as? Loadable.Ready)?.value?.let(::warningCards).orEmpty()
    val sep = stringResource(R.string.format_separator)
    Column(Modifier.fillMaxSize().padding(top = TvDimens.safeY)) {
        LiveHead(stringResource(R.string.live_recordings_warnings_title), cards.size.takeIf { it > 0 }?.let { pluralCount(R.plurals.live_recordings_warnings_count, it) }, LiveTab.Recordings, focus, events::onTab, guide = guide)
        Column(Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            Text(stringResource(R.string.live_recordings_warnings_intro), style = TvType.body, color = c.tx2)
            TvButton(stringResource(R.string.live_recordings_warnings_toScheduled), onClick = events::onScheduled, icon = SlouchcatIcon.Clock.vector, kind = TvButtonKind.Ghost, modifier = Modifier.focusKey(focus, RecordingKeys.TO_SCHEDULED).testTag(RecordingKeys.TO_SCHEDULED))
        }
        when (state) {
            is Loadable.Ready -> LazyColumn(
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l, bottom = TvDimens.safeY),
                verticalArrangement = Arrangement.spacedBy(TvDimens.m),
            ) {
                items(cards, key = { it.key }) { card ->
                    WarningCardView(card, onClick = { open = card.key }, modifier = Modifier.focusKey(focus, RecordingKeys.warning(card.key)).testTag(RecordingKeys.warning(card.key)))
                }
            }
            Loadable.Empty -> TvNote(stringResource(R.string.live_recordings_warnings_emptyTitle) + " " + stringResource(R.string.live_recordings_warnings_empty), icon = SlouchcatIcon.Check.vector, modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l))
            else -> LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l), retryModifier = Modifier.focusKey(focus, RecordingKeys.RETRY)) {}
        }
    }
    focus.StartFocus(
        when {
            cards.isNotEmpty() -> RecordingKeys.warning(cards.first().key)
            state is Loadable.Failed -> RecordingKeys.RETRY
            else -> RecordingKeys.TO_SCHEDULED
        },
        state::class,
    )
    dialogs { focus.restore() }
    val card = cards.firstOrNull { it.key == open }
    val chosenFor = cards.firstOrNull { it.key == choosing }
    fun close() {
        open = null
        choosing = null
        focus.restore()
    }
    when {
        chosenFor != null -> CandidatesMenu(chosenFor.row, candidates[chosenFor.row.id], onChoose = { ref ->
            events.onChoose(chosenFor.row, ref)
            close()
        }, onDismiss = { choosing = null })
        card != null -> WarningDialog(card, sep, events, onChoose = {
            events.onCandidates(card.row)
            choosing = card.key
        }, onClose = ::close)
    }
}

@Composable
private fun WarningCardView(card: WarningCard, onClick: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusField)
    val severity = card.warning?.severity ?: LiveWarning.Severity.WARNING
    val tone = severity.tone
    val kind = card.warning?.let { warningKind(it.kind) } ?: stringResource(R.string.live_recordings_warningKind_programme_gone)
    val text = card.warning?.let { warningText(it, WarningSubject.of(card.row), card.other) } ?: stringResource(R.string.live_recordings_warning_ambiguous, card.row.title)
    val affected = listOf(fullTitle(card.row.title, card.row.subtitle), whenText(card.row.start), card.row.channelName).joinToString(stringResource(R.string.format_separator))
    var focused by remember { mutableStateOf(false) }
    Surface(
        onClick = onClick,
        modifier = modifier
            .fillMaxWidth()
            .onFocusChanged { focused = it.isFocused }
            .semantics(mergeDescendants = true) { contentDescription = listOf(kind, text, affected).joinToString(", ") },
        shape = ClickableSurfaceDefaults.shape(shape = shape),
        colors = ClickableSurfaceDefaults.colors(containerColor = c.s1, contentColor = c.tx, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
        border = ClickableSurfaceDefaults.border(
            border = Border(BorderStroke(TvDimens.borderThick, when (tone) { NoteTone.Bad -> c.danger; NoteTone.Warn -> c.warn; NoteTone.Plain -> c.frame }), shape = shape),
            focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = shape),
        ),
        scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScaleSmall),
    ) {
        val ink = if (focused) c.bg else null
        Row(Modifier.fillMaxWidth().padding(TvDimens.l), horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            TvIcon(severity.icon(), TvDimens.Note.Icon, tint = ink ?: when (tone) { NoteTone.Bad -> c.danger; NoteTone.Warn -> c.warn; NoteTone.Plain -> c.tx2 })
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                Text(kind, style = TvType.largeStrong)
                Text(text, style = TvType.body)
                Text(stringResource(R.string.live_recordings_warnings_affected), style = TvType.small, color = ink ?: c.tx2)
                Text(affected, style = TvType.small, color = ink ?: c.tx2)
            }
        }
    }
}

/** LD-07 «Konflikt oder Warnung» (`14` 5.7): the warning and what helps. */
@Composable
private fun WarningDialog(card: WarningCard, sep: String, events: LiveWarningsEvents, onChoose: () -> Unit, onClose: () -> Unit) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    val row = card.row
    val warning = card.warning
    val kind = warning?.kind ?: LiveWarningKind.PROGRAMME_GONE
    val title = warning?.let { warningKind(it.kind) } ?: stringResource(R.string.live_recordings_warningKind_programme_gone)
    TvDialog(title, onDismiss = onClose, initialFocus = first) {
        Text(warning?.let { warningText(it, WarningSubject.of(row), card.other) } ?: stringResource(R.string.live_recordings_warning_ambiguous, row.title), style = TvType.large, color = c.tx)
        Text(listOf(fullTitle(row.title, row.subtitle), whenText(row.start), row.channelName).joinToString(sep), style = TvType.body, color = c.tx2, modifier = Modifier.padding(top = TvDimens.s))
        TvActions(vertical = true) {
            var focusSet = false
            fun Modifier.firstButton(): Modifier = if (!focusSet) {
                focusSet = true
                focusRequester(first)
            } else {
                this
            }
            if (kind == LiveWarningKind.QUOTA) {
                TvButton(stringResource(R.string.live_recordings_warnings_tidy), onClick = { onClose(); events.onTidy() }, icon = SlouchcatIcon.Trash.vector, kind = TvButtonKind.Primary, modifier = Modifier.firstButton().testTag("warn-tidy"))
            }
            if (kind == LiveWarningKind.CHANNEL_GONE && row.kind == LiveRecordingKind.MANUAL && row.actions.edit) {
                TvButton(stringResource(R.string.live_recordings_warnings_otherChannel), onClick = { onClose(); events.onOtherChannel(row) }, icon = RecordingIcons.Edit, kind = TvButtonKind.Primary, modifier = Modifier.firstButton().testTag("warn-channel"))
            }
            if (kind == LiveWarningKind.PROGRAMME_GONE && row.matchState == LiveRecordingBrief.MatchState.AMBIGUOUS && row.actions.edit) {
                TvButton(stringResource(R.string.live_recordings_warnings_choose), onClick = onChoose, icon = SlouchcatIcon.List.vector, kind = TvButtonKind.Primary, modifier = Modifier.firstButton().testTag("warn-choose"))
            }
            if (warning != null && warning.kind in NOTE_KINDS) {
                TvButton(stringResource(R.string.live_recordings_warnings_ok), onClick = { onClose(); events.onAcknowledge(row, warning.kind) }, icon = SlouchcatIcon.Check.vector, kind = TvButtonKind.Primary, modifier = Modifier.firstButton().testTag("warn-ok"))
            }
            if (row.actions.delete && kind in listOf(LiveWarningKind.CHANNEL_GONE, LiveWarningKind.PROGRAMME_GONE, LiveWarningKind.DUPLICATE)) {
                TvButton(stringResource(R.string.live_recordings_delete_notRecord), onClick = { onClose(); events.onCancel(row) }, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.firstButton().testTag("warn-cancel"))
            }
            TvButton(stringResource(R.string.common_close), onClick = onClose, icon = SlouchcatIcon.Back.vector, kind = TvButtonKind.Ghost, modifier = Modifier.firstButton().testTag("warn-close"))
        }
    }
}

/** «Sendung wählen» of an unclear appointment: the programmes the server found; `null` while they are read. */
@Composable
private fun CandidatesMenu(row: LiveRecordingBrief, found: List<LiveProgrammeBrief>?, onChoose: (String) -> Unit, onDismiss: () -> Unit) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    TvSideMenu(stringResource(R.string.live_recordings_warnings_chooseTitle), onDismiss = onDismiss, initialFocus = first) {
        Text(fullTitle(row.title, row.subtitle), style = TvType.body, color = c.tx2)
        Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            when {
                found == null -> Text(stringResource(R.string.common_loading), style = TvType.body, color = c.tx2)
                found.isEmpty() -> Text(stringResource(R.string.live_recordings_warnings_noCandidates), style = TvType.body, color = c.tx2)
                else -> found.forEachIndexed { index, p ->
                    TvMenuItem(
                        fullTitle(p.title, p.subtitle),
                        onClick = { onChoose(p.ref) },
                        subtitle = programmeWhen(p),
                        chevron = false,
                        modifier = (if (index == 0) Modifier.focusRequester(first) else Modifier).testTag("warn-candidate-$index"),
                    )
                }
            }
            TvMenuItem(stringResource(R.string.common_close), onClick = onDismiss, icon = SlouchcatIcon.Back.vector, chevron = false, modifier = if (found.isNullOrEmpty()) Modifier.focusRequester(first) else Modifier)
        }
    }
}

private const val MINUTE_MS = 60_000L
private const val SOON_MINUTES = 60
private const val NEAR_END_ROWS = 6
