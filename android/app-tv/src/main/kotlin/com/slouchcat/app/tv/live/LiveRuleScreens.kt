package com.slouchcat.app.tv.live

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import com.slouchcat.app.tv.ui.TvImage
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.live.liveRecordingStateRes
import okhttp3.HttpUrl
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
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
import com.slouchcat.app.tv.ui.CardShape
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvCardRow
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.core.api.generated.models.LiveRecordingSeries
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.browse.live.LiveRuleDetail
import com.slouchcat.core.browse.live.liveRuleKindRes
import com.slouchcat.core.browse.live.liveRuleSkipReasonRes
import com.slouchcat.core.browse.live.liveRuleStateRes
import com.slouchcat.core.browse.live.liveWeekdayRuns
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.slouchcatIcon
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import java.time.DayOfWeek
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.format.TextStyle

/*
 * The series and recurring recordings on the TV (concept 28 stage 6, `14` 3.8, 3.11, 3.14; mockup
 * `tv/js/pages-3.js` `#/live/scheduled` with its tabs, `tvRule`, the stacks of LS-08): the tabs of
 * LS-11, the list of the rules with its side menu, the row «Serien» of LS-08 and the words of a
 * rule. What a profile may do with a rule is its `actions` (rule 12); the dialogs are in
 * `LiveRuleDialogs.kt`.
 */

/** The tabs of LS-11 (`14` 3.11). */
enum class LiveScheduledTab(val route: String, val kind: LiveRuleKind?) {
    Upcoming(LiveScheduledTabRoute.UPCOMING, null),
    Series(LiveScheduledTabRoute.SERIES, LiveRuleKind.SERIES),
    Recurring(LiveScheduledTabRoute.RECURRING, LiveRuleKind.RECURRING),
    ;

    companion object {
        fun of(route: String?): LiveScheduledTab = entries.firstOrNull { it.route == route } ?: Upcoming

        fun of(kind: LiveRuleKind): LiveScheduledTab = if (kind == LiveRuleKind.RECURRING) Recurring else Series
    }
}

/** The symbol `recordSeries` of the mockup (`tv/js/core.js`): a filled and an open circle. */
object RuleIcons {
    val RecordSeries: ImageVector by lazy {
        slouchcatIcon("recordSeries", """<circle cx="8.5" cy="12" r="5" fill="currentColor" stroke="none"/><circle cx="16.5" cy="12" r="4.5"/>""")
    }
}

/** Focus keys and test tags of the rules. */
object RuleKeys {
    const val EMPTY = "rule-empty"
    const val RETRY = "rule-retry"
    const val MENU_EDIT = "rule-menu-edit"
    const val MENU_END = "rule-menu-end"
    const val MENU_EPISODES = "rule-menu-episodes"
    const val MENU_CLOSE = "rule-menu-close"
    const val MENU_PROGRAMME = "rec-menu-programme"
    const val MENU_DETAIL = "rule-menu-detail"
    const val KEEP_ALWAYS = "dlg-keep-always"
    const val ROW_SERIES = "stacks"
    const val ORIGIN = "rec-origin"
    const val ALL_RECORDINGS = "rec-all"
    const val SERIES = "programme-series"
    const val SERIES_LINK = "dlg-series-link"
    const val REPEAT = "dlg-repeat"
    const val CHANNELS = "dlg-channels"
    const val UNCERTAIN = "dlg-uncertain"
    const val KEEP = "dlg-keep"
    const val FIRST_RUN = "dlg-first-run"
    const val FIRST_RUN_LOCKED = "dlg-first-run-locked"
    const val DAYS_LOCKED = "dlg-days-locked"
    const val WINDOW = "dlg-window"
    const val WINDOW_FROM = "dlg-window-from"
    const val WINDOW_TO = "dlg-window-to"
    const val DURATION = "dlg-duration"
    const val END_RULE = "dlg-end-rule"
    const val WHAT = "dlg-what"
    const val RECORDINGS = "dlg-recordings"
    fun tab(tab: LiveScheduledTab) = "rule-tab-${tab.route}"
    fun rule(id: String) = "rule-$id"
    fun stack(ruleId: String) = "$ROW_SERIES-$ruleId"
    fun stackImage(ruleId: String) = "stack-image-$ruleId"
    fun stackLogo(ruleId: String) = "stack-logo-$ruleId"
    fun stackSigns(ruleId: String) = "stack-signs-$ruleId"
    fun weekday(day: Int) = "dlg-weekday-$day"
    fun weekdayOn(day: Int) = "dlg-weekday-$day-on"
    fun profileRule(id: String) = "rule-profile-$id"
    fun profileRuleDetail(id: String) = "rule-profile-$id-detail"
}

// ---- The words of a rule (web `features/live/rules/format.ts`) ----

/** «HH:mm» of the contract (`startLocal`, `windowFrom`, `windowTo`) as a time of day; `null` when absent or not readable. */
fun ruleTime(text: String?): LocalTime? = text?.let { runCatching { LocalTime.parse(it) }.getOrNull() }

/** The short name of a weekday (1 = Monday) in the language of the app: «Mo». */
@Composable
fun weekdayShort(day: Int): String {
    val locale = LocalConfiguration.current.locales[0]
    return remember(day, locale) { DayOfWeek.of(day).getDisplayName(TextStyle.SHORT_STANDALONE, locale).trimEnd('.') }
}

/** «täglich» for none or all days; otherwise «Mo–Fr», «Sa, So», «Mo, Mi–Fr». */
@Composable
fun weekdaysText(days: Collection<Int>): String {
    val runs = liveWeekdayRuns(days)
    if (runs.isEmpty()) return stringResource(R.string.live_rules_weekdays_daily)
    val parts = runs.map { run ->
        if (run.first == run.last) weekdayShort(run.first) else stringResource(R.string.live_rules_weekdays_range, weekdayShort(run.first), weekdayShort(run.last))
    }
    return parts.joinToString(stringResource(R.string.format_listSeparator))
}

/** A local time of day of a rule («20:00») in the clock of the device. */
@Composable
fun localClock(time: LocalTime): String =
    // Any day without a change of the clock: only the time of day shows.
    clockText(time.atDate(LocalDate.of(CLOCK_YEAR, 1, CLOCK_DAY)).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli())

/**
 * «Mi., 2. Dez., 20:05» of an appointment: a fixed date with the weekday and the time, never «Heute»
 * (web `appointmentWhen`), so «Aufnahme ‹…› am … nicht machen?» reads (review N3).
 */
@Composable
fun appointmentWhen(ms: Long): String {
    val context = androidx.compose.ui.platform.LocalContext.current
    val date = remember(ms, context) {
        android.text.format.DateUtils.formatDateTime(
            context,
            ms,
            android.text.format.DateUtils.FORMAT_SHOW_WEEKDAY or android.text.format.DateUtils.FORMAT_ABBREV_WEEKDAY or
                android.text.format.DateUtils.FORMAT_SHOW_DATE or android.text.format.DateUtils.FORMAT_NO_YEAR or android.text.format.DateUtils.FORMAT_ABBREV_MONTH,
        )
    }
    return stringResource(R.string.live_epg_when, date, clockText(ms))
}

/** «20:00–22:30» of a time window. */
@Composable
fun windowText(from: LocalTime, to: LocalTime): String = stringResource(R.string.live_epg_range, localClock(from), localClock(to))

/** The channel of a rule: its name, «alle Sender» or «Sender gelöscht». */
@Composable
fun ruleChannel(rule: LiveRule): String = when {
    rule.allChannels -> stringResource(R.string.live_rules_allChannels)
    else -> rule.channelName ?: stringResource(R.string.live_rules_channelGone)
}

/** «behalte 10» or «alle behalten» (`11` 8.2). */
@Composable
fun keepText(keepLast: Int?): String =
    if (keepLast == null) stringResource(R.string.live_rules_keepAll) else pluralCount(R.plurals.live_rules_keepLast, keepLast)

/** «Serie», «Wiederkehrend»; a kind of a later server says nothing. */
@Composable
fun ruleKindWord(kind: LiveRuleKind?): String = liveRuleKindRes(kind)?.let { stringResource(it) }.orEmpty()

/** The filters of a series in words: «So · 20:00–22:30 · nur Erstausstrahlungen» (E-28-53 (B)). */
@Composable
fun seriesFilters(rule: LiveRule): List<String> = buildList {
    rule.weekdays?.takeIf { it.isNotEmpty() }?.let { add(weekdaysText(it)) }
    val from = ruleTime(rule.windowFrom)
    val to = ruleTime(rule.windowTo)
    if (from != null && to != null) add(windowText(from, to))
    if (rule.firstRunOnly == true) add(stringResource(R.string.live_rules_firstRunOnly))
}

/** «Mo–Fr ab 19:30, 25 Min.» of a recurring rule. */
@Composable
fun recurringTime(rule: LiveRule): String = stringResource(
    R.string.live_rules_recurringTime,
    weekdaysText(rule.weekdays.orEmpty()),
    localClock(ruleTime(rule.startLocal) ?: LocalTime.MIDNIGHT),
    (rule.durationMinutes ?: 0).toString(),
)

/**
 * The line of a rule on LS-11 (`14` 3.11): «alle Sender · So · 20:00–22:30 · behalte 10 · 1 Termin
 * geplant · 6 Aufnahmen»; recurring «Testsender 1 · Mo–Fr ab 19:30, 25 Min. · behalte 5».
 */
@Composable
fun ruleLine(rule: LiveRule): String {
    val parts = buildList {
        add(ruleChannel(rule))
        if (rule.kind == LiveRuleKind.RECURRING) add(recurringTime(rule)) else addAll(seriesFilters(rule))
        rule.keepLast?.let { add(keepText(it)) }
        add(pluralCount(R.plurals.live_rules_scheduled, rule.counts.scheduled))
        add(pluralCount(R.plurals.live_recordings_count, rule.counts.recordings))
        // «nächster Termin Mo 30.11., 20:15» in the middle of the line (texts of ff0146f0), only while the rule plans.
        if (liveRuleStateRes(rule.state) == null) add(rule.next?.let { stringResource(R.string.live_rules_next, appointmentWhen(it.start)) } ?: stringResource(R.string.live_rules_noNext))
    }
    return parts.joinToString(stringResource(R.string.format_separator))
}

/** «Ruht: kein Recht ‹Aufnahmen›», «Sender gelöscht»; `null` for a rule that plans (its next appointment is in [ruleLine]). */
@Composable
fun ruleStatus(rule: LiveRule): String? = liveRuleStateRes(rule.state)?.let { stringResource(it) }

/** «Mo 30.11. 20:15 · Testsender 1: Folge schon aufgenommen (S2 F5)»; `null` for a reason this app does not know. */
@Composable
fun skippedText(skipped: LiveRuleSkipped): String? {
    val (what, reason) = skippedParts(skipped) ?: return null
    return stringResource(R.string.live_rules_skippedLine, what, reason)
}

/** What was skipped («Mo 30.11. 20:15 · Testsender 1 · S2 F5») and why; `null` for a reason this app does not know. */
@Composable
fun skippedParts(skipped: LiveRuleSkipped): Pair<String, String>? {
    val reason = liveRuleSkipReasonRes(skipped.reason)?.let { stringResource(it) } ?: return null
    val sep = stringResource(R.string.format_separator)
    return listOfNotNull(whenText(skipped.programme.start), skipped.channelName, skipped.episode?.label).joinToString(sep) to reason
}

// ---- LS-11: the tabs and the rules ----

/** The tab row of LS-11 (mockup `.ltv-tools`): «Termine», «Serien», «Wiederkehrend»; the current one is the primary button. */
@Composable
fun ScheduledTabButtons(current: LiveScheduledTab, focus: FocusMemory, onTab: (LiveScheduledTab) -> Unit) {
    for (tab in LiveScheduledTab.entries) {
        val label = stringResource(
            when (tab) {
                LiveScheduledTab.Upcoming -> R.string.live_rules_tab_upcoming
                LiveScheduledTab.Series -> R.string.live_rules_tab_series
                LiveScheduledTab.Recurring -> R.string.live_rules_tab_recurring
            },
        )
        TvButton(
            label,
            onClick = { onTab(tab) },
            kind = if (tab == current) TvButtonKind.Primary else TvButtonKind.Ghost,
            modifier = Modifier.focusKey(focus, RuleKeys.tab(tab)).testTag(RuleKeys.tab(tab)).semantics { selected = tab == current },
        )
    }
}

/** What a tab of the rules shows: the rules of its [kind] and the opened ones (`getLiveRecordingRule`). */
data class LiveRulesTabUi(
    val kind: LiveRuleKind,
    val list: Paged<LiveRule>,
    val open: Map<String, Loadable<LiveRuleDetail>> = emptyMap(),
)

/** What a tab of the rules can be asked to do (the core's `LiveRulesViewModel`). */
interface LiveRulesEvents {
    /** The side menu of [rule] opened: its next appointments and skipped airings are read. */
    fun onOpen(rule: LiveRule)

    /** The side menu of [rule] closed. */
    fun onClose(rule: LiveRule)
    fun onEdit(rule: LiveRule)
    fun onEnd(rule: LiveRule)
    fun onClearEpisodes(rule: LiveRule)
    fun onNearEnd()
    fun onRetry()

    /** «Neue Aufnahme» of the empty tab «Wiederkehrend» (LD-03). */
    fun onNew()
}

/** The focus key a tab of the rules starts on. */
fun rulesStartKey(ui: LiveRulesTabUi): String = when {
    ui.list.loaded.isNotEmpty() -> RuleKeys.rule(ui.list.loaded.first().id)
    ui.list.items is Loadable.Failed -> RuleKeys.RETRY
    ui.list.items == Loadable.Empty && ui.kind == LiveRuleKind.RECURRING -> RuleKeys.EMPTY
    else -> RuleKeys.tab(LiveScheduledTab.of(ui.kind))
}

/**
 * The tab «Serien» or «Wiederkehrend» of LS-11 on the TV (`14` 3.11 TV: a list, OK opens a side
 * menu; mockup `tvRule`): one row per rule with its name, its line and its state; OK opens the
 * menu with the next appointments, the skipped airings with their reason and «Ändern», «Beenden»,
 * «Gedächtnis leeren» as far as the rule's `actions` allow. Empty: «Keine Serienaufnahmen. Öffne
 * eine Sendung …» or «Keine wiederkehrenden Aufnahmen.» with «Neue Aufnahme».
 */
@Composable
fun ColumnScope.RulesTab(ui: LiveRulesTabUi, events: LiveRulesEvents, focus: FocusMemory) {
    var menu by rememberSaveable(ui.kind) { mutableStateOf<String?>(null) }
    val rules = ui.list.loaded
    when (val state = ui.list.items) {
        is Loadable.Ready -> LazyColumn(
            state = rememberLazyListState(),
            modifier = Modifier.weight(1f).fillMaxWidth(),
            contentPadding = PaddingValues(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l, bottom = TvDimens.safeY),
            verticalArrangement = Arrangement.spacedBy(TvDimens.s),
        ) {
            items(state.value, key = { it.id }) { rule ->
                RuleRow(
                    rule,
                    onClick = {
                        menu = rule.id
                        events.onOpen(rule)
                    },
                    modifier = Modifier
                        .focusKey(focus, RuleKeys.rule(rule.id))
                        .testTag(RuleKeys.rule(rule.id))
                        .onFocusChanged { if (it.isFocused && rules.indexOf(rule) >= rules.size - NEAR_END_RULES) events.onNearEnd() },
                )
            }
        }
        Loadable.Empty -> EmptyState(
            if (ui.kind == LiveRuleKind.RECURRING) RecordingIcons.Calendar else RuleIcons.RecordSeries,
            stringResource(if (ui.kind == LiveRuleKind.RECURRING) R.string.live_rules_empty_recurring else R.string.live_rules_empty_series),
            if (ui.kind == LiveRuleKind.RECURRING) null else stringResource(R.string.live_rules_empty_seriesBody),
            modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
            action = if (ui.kind == LiveRuleKind.RECURRING) {
                { EmptyAction(stringResource(R.string.live_recordings_newRecording), SlouchcatIcon.Plus.vector, events::onNew, Modifier.focusKey(focus, RuleKeys.EMPTY).testTag(RuleKeys.EMPTY)) }
            } else {
                null
            },
        )
        else -> LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l), retryModifier = Modifier.focusKey(focus, RuleKeys.RETRY)) {}
    }
    val open = rules.firstOrNull { it.id == menu }
    if (open != null) {
        fun close(then: (LiveRule) -> Unit = {}) {
            menu = null
            events.onClose(open)
            focus.restore()
            then(open)
        }
        RuleMenu(open, ui.open[open.id], onEdit = { close(events::onEdit) }, onEnd = { close(events::onEnd) }, onClearEpisodes = { close(events::onClearEpisodes) }, onDismiss = { close() })
    }
}

/** A row of a rule (`tvp-pr`): name, its line and, for a series without episode marks, «Folgen nicht erkennbar …»; the state on the right. */
@Composable
private fun RuleRow(rule: LiveRule, onClick: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusMenuItem)
    val line = ruleLine(rule)
    val unknown = if (rule.kind == LiveRuleKind.SERIES && !rule.episodesDetectable) stringResource(R.string.live_rules_episodesUnknown) else null
    val status = ruleStatus(rule)
    val listSep = stringResource(R.string.format_listSeparator)
    var focused by remember { mutableStateOf(false) }
    Surface(
        onClick = onClick,
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = TvDimens.Browse.ProfileRow)
            .onFocusChanged { focused = it.isFocused }
            .semantics(mergeDescendants = true) { contentDescription = listOfNotNull(rule.name, line, unknown, status).joinToString(listSep) },
        shape = ClickableSurfaceDefaults.shape(shape = shape),
        colors = ClickableSurfaceDefaults.colors(containerColor = c.s1, contentColor = c.tx, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
        border = ClickableSurfaceDefaults.border(
            border = Border(BorderStroke(TvDimens.borderThin, c.frame), shape = shape),
            focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = shape),
        ),
        scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScaleSmall),
    ) {
        val ink = if (focused) c.bg else null
        Row(Modifier.fillMaxWidth().padding(horizontal = TvDimens.m, vertical = TvDimens.s), horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(rule.name, style = TvType.largeStrong, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(line, style = TvType.small, color = ink ?: c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (unknown != null) Text(unknown, style = TvType.small, color = ink ?: c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
            if (status != null) Text(status, style = TvType.label, color = ink ?: c.warn, maxLines = 2, modifier = Modifier.width(TvDimens.Card.Wide))
        }
    }
}

/**
 * OK on a rule (`tvRule`): its kind and line, the state, «Nächste Termine» (three, «und 4 weitere»,
 * «Weitere Termine folgen.»), «Übersprungen» with the reason, then «Ändern» (LD-02 or LD-03), «Beenden»
 * (LD-06), «Gedächtnis leeren» and «Schliessen». Without any action: «Diese Regel kannst du
 * nur ansehen.»
 */
@Composable
private fun RuleMenu(rule: LiveRule, detail: Loadable<LiveRuleDetail>?, onEdit: () -> Unit, onEnd: () -> Unit, onClearEpisodes: () -> Unit, onDismiss: () -> Unit) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    val sep = stringResource(R.string.format_separator)
    TvSideMenu(rule.name, onDismiss = onDismiss, initialFocus = first) {
        Text(listOf(ruleKindWord(rule.kind), ruleLine(rule)).filter { it.isNotEmpty() }.joinToString(sep), style = TvType.body, color = c.tx2)
        ruleStatus(rule)?.let { Text(it, style = TvType.bodyStrong, color = c.warn, modifier = Modifier.padding(top = TvDimens.s)) }
        // Above the entries, compact (mockup `tvRule`): below the last focus target nothing could be scrolled into view (review H1).
        RuleDetailText(detail, Modifier.padding(top = TvDimens.m).testTag(RuleKeys.MENU_DETAIL))
        Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            var focusSet = false
            fun Modifier.firstItem(): Modifier = if (!focusSet) {
                focusSet = true
                focusRequester(first)
            } else {
                this
            }
            if (rule.actions.edit) {
                // The name begins with the visible word and carries the rule (texts of 476461c9).
                val label = stringResource(R.string.live_rules_editLabel, rule.name)
                TvMenuItem(stringResource(R.string.live_recordings_scheduled_edit), onClick = onEdit, icon = RecordingIcons.Edit, modifier = Modifier.firstItem().testTag(RuleKeys.MENU_EDIT).semantics { contentDescription = label })
            }
            if (rule.actions.delete) {
                val label = stringResource(R.string.live_rules_endLabel, rule.name)
                TvMenuItem(stringResource(R.string.live_rules_endAction), onClick = onEnd, icon = SlouchcatIcon.Close.vector, modifier = Modifier.firstItem().testTag(RuleKeys.MENU_END).semantics { contentDescription = label })
            }
            if (rule.actions.clearEpisodes) {
                val label = stringResource(R.string.live_rules_episodes_label, rule.name)
                TvMenuItem(stringResource(R.string.live_rules_episodes_action), onClick = onClearEpisodes, icon = SlouchcatIcon.Trash.vector, subtitle = stringResource(R.string.live_rules_episodes_hint), modifier = Modifier.firstItem().testTag(RuleKeys.MENU_EPISODES).semantics { contentDescription = label })
            }
            TvMenuItem(stringResource(R.string.common_close), onClick = onDismiss, icon = SlouchcatIcon.Back.vector, chevron = false, modifier = Modifier.firstItem().testTag(RuleKeys.MENU_CLOSE))
        }
        if (!rule.actions.edit && !rule.actions.delete) Text(stringResource(R.string.live_rules_readOnly), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.s))
    }
}

/**
 * The opened rule, compact: «Nächste Termine» (three, «und 4 weitere», «Weitere Termine folgen.»),
 * «Übersprungen» with the reasons (three, «und 2 weitere»).
 */
@Composable
fun RuleDetailText(detail: Loadable<LiveRuleDetail>?, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    Column(modifier, verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        when (detail) {
            is Loadable.Ready -> {
                val d = detail.value
                Text(stringResource(R.string.live_rules_upcomingTitle), style = TvType.bodyStrong, color = c.tx, modifier = Modifier.semantics { heading() })
                if (d.upcoming.isEmpty()) Text(stringResource(R.string.live_rules_noUpcoming), style = TvType.small, color = c.tx2)
                for (row in d.upcoming.take(DETAIL_ROWS)) {
                    Text(listOf(whenText(row.start), row.channelName, fullTitle(row.title, row.subtitle)).joinToString(sep), style = TvType.small, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (d.upcoming.size > DETAIL_ROWS) Text(pluralCount(R.plurals.live_rules_preview_more, d.upcoming.size - DETAIL_ROWS), style = TvType.small, color = c.tx2)
                if (d.rule.limitReached) Text(stringResource(R.string.live_rules_limitReached), style = TvType.small, color = c.tx2)
                Text(stringResource(R.string.live_rules_skippedTitle), style = TvType.bodyStrong, color = c.tx, modifier = Modifier.padding(top = TvDimens.xs).semantics { heading() })
                val skipped = d.skipped.mapNotNull { skippedParts(it) }
                if (skipped.isEmpty()) Text(stringResource(R.string.live_rules_noSkipped), style = TvType.small, color = c.tx2)
                // Two lines each: what was skipped, then its reason on a line of its own (re-check R1).
                for ((what, reason) in skipped.take(DETAIL_ROWS)) {
                    Column(Modifier.semantics(mergeDescendants = true) {}) {
                        Text(what, style = TvType.small, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(reason, style = TvType.small, color = c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    }
                }
                if (skipped.size > DETAIL_ROWS) Text(pluralCount(R.plurals.live_rules_preview_more, skipped.size - DETAIL_ROWS), style = TvType.small, color = c.tx2)
            }
            null, Loadable.Loading -> Text(stringResource(R.string.common_loading), style = TvType.body, color = c.tx2)
            else -> TvNote(stringResource(R.string.live_errors_failed), tone = NoteTone.Warn, small = true)
        }
    }
}

// ---- LS-08: the row «Serien» ----

/** The row «Serien» of LS-08 (`14` 3.8 TV): one stack per rule («Testserie Beta · 6 Folgen»), OK opens its recordings. */
@Composable
fun SeriesStackRow(stacks: List<LiveRecordingSeries>, focus: FocusMemory, onStack: (LiveRecordingSeries) -> Unit, server: HttpUrl? = null) {
    TvCardRow(
        title = stringResource(R.string.live_rules_tab_series),
        items = stacks,
        key = { it.ruleId },
        focus = focus,
        rowKey = RuleKeys.ROW_SERIES,
        modifier = Modifier.padding(top = TvDimens.l),
    ) { stack, modifier ->
        StackCard(stack, server, onClick = { onStack(stack) }, modifier = modifier.testTag(RuleKeys.stack(stack.ruleId)))
    }
}

/** The logo of the channel of the stack (`LiveRecordingSeries.channelLogo`, 26e437f8) as [channelLogo] does it: only with a hash, else nothing loads. */
private fun stackLogo(server: HttpUrl?, logo: com.slouchcat.core.api.generated.models.LiveImageRef?): String? {
    if (logo?.hash == null) return null
    return server?.let { com.slouchcat.core.player.ServerPaths.absolute(it, logo.url) }
}

/** «So., 22.11.» of «letzte …»: a fixed date with the weekday. */
@Composable
private fun shortWeekDate(ms: Long): String {
    val context = androidx.compose.ui.platform.LocalContext.current
    return remember(ms, context) {
        android.text.format.DateUtils.formatDateTime(
            context,
            ms,
            android.text.format.DateUtils.FORMAT_SHOW_WEEKDAY or android.text.format.DateUtils.FORMAT_ABBREV_WEEKDAY or
                android.text.format.DateUtils.FORMAT_SHOW_DATE or android.text.format.DateUtils.FORMAT_NO_YEAR or android.text.format.DateUtils.FORMAT_NUMERIC_DATE,
        )
    }
}

/**
 * A stack of a series (`14` 3.8 point 6, mockup `tvp-card rec stack`, contract `LiveRecordingSeries`
 * 5b1eb5d7, 26e437f8) like its neighbours: the picture of the newest recording, else the logo of its channel
 * (the initials when there is none), the signs «Serie», «2 neu» and «Unvollständig»; below
 * «Testserie Beta · 6 Folgen», «Serienaufnahme · 12,4 GB», channel and «letzte So., 22.11.», and
 * «Behalte die letzten 10 Folgen» or «Alle Folgen behalten». An older server sends only title and count.
 */
@Composable
private fun StackCard(stack: LiveRecordingSeries, server: HttpUrl?, onClick: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val corner = RoundedCornerShape(TvDimens.radiusCard)
    val ring = RoundedCornerShape(TvDimens.radiusCard + TvDimens.Card.RingGap)
    val sep = stringResource(R.string.format_separator)
    val listSep = stringResource(R.string.format_listSeparator)
    val caption = pluralCount(R.plurals.live_recordings_series_stack, stack.count, stack.title)
    val kind = stringResource(R.string.live_rules_kind_series)
    val fresh = stack.newCount?.takeIf { it > 0 }?.let { pluralCount(R.plurals.live_recordings_series_newCount, it) }
    val incomplete = stack.incompleteCount?.takeIf { it > 0 }?.let { stringResource(liveRecordingStateRes(LiveRecordingState.INCOMPLETE)) }
    val size = stack.bytes?.let { stringResource(R.string.live_recordings_series_size, sizeText(it)) }
    val latest = stack.latestStart?.let { stringResource(R.string.live_recordings_series_latest, shortWeekDate(it)) }
    val channel = stack.channelName?.let { name -> listOfNotNull(stack.channelNumber?.toString(), name).joinToString(" ") }
    val where = listOfNotNull(channel, latest).joinToString(sep).ifEmpty { null }
    val keep = when {
        stack.keepLast != null -> pluralCount(R.plurals.live_recordings_retention_keepLast, stack.keepLast!!)
        stack.bytes != null -> stringResource(R.string.live_recordings_series_keepAll)
        else -> null
    }
    Column(Modifier.width(TvDimens.Card.Wide), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Surface(
            onClick = onClick,
            modifier = modifier
                .fillMaxWidth()
                .aspectRatio(CardShape.Wide.ratio)
                .semantics(mergeDescendants = true) { contentDescription = listOfNotNull(caption, kind, fresh, incomplete, size, where, keep).joinToString(listSep) },
            shape = ClickableSurfaceDefaults.shape(shape = corner),
            colors = ClickableSurfaceDefaults.colors(containerColor = c.s2, focusedContainerColor = c.s2, pressedContainerColor = c.s2),
            scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScale),
            border = ClickableSurfaceDefaults.border(focusedBorder = Border(BorderStroke(TvDimens.Card.Ring, c.tx), inset = -TvDimens.Card.RingGap, shape = ring)),
        ) {
            Box(Modifier.fillMaxSize().clip(corner), contentAlignment = Alignment.Center) {
                val image = programmeImage(server, stack.image)
                if (image != null) {
                    TvImage(image, Modifier.fillMaxSize().testTag(RuleKeys.stackImage(stack.ruleId)), contentScale = ContentScale.Crop)
                } else {
                    Text(initials(stack.channelName ?: stack.title), style = TvType.h1, color = c.tx2, maxLines = 1)
                    stackLogo(server, stack.channelLogo)?.let { logo ->
                        TvImage(logo, Modifier.fillMaxSize().padding(TvDimens.xl).testTag(RuleKeys.stackLogo(stack.ruleId)), contentScale = ContentScale.Fit)
                    }
                }
                // The signs wrap to a second line rather than cut a word (re-check R2).
                FlowRow(
                    Modifier.align(Alignment.TopStart).fillMaxWidth().padding(TvDimens.s).testTag(RuleKeys.stackSigns(stack.ruleId)),
                    horizontalArrangement = Arrangement.spacedBy(TvDimens.xs),
                    verticalArrangement = Arrangement.spacedBy(TvDimens.xs),
                ) {
                    RecordingSign(kind, running = false)
                    if (fresh != null) RecordingSign(fresh, running = false)
                    if (incomplete != null) RecordingSign(incomplete, running = false, tone = NoteTone.Warn)
                }
            }
        }
        Text(caption, style = TvType.bodyStrong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (size != null) Text(size, style = TvType.small, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (where != null) Text(where, style = TvType.small, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (keep != null) Text(keep, style = TvType.small, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

// ---- LS-14: the rules of a profile, read only ----

/**
 * The series and recurring rules of a profile on LS-14 (`14` 3.14, E-28-43 (B)): only to read, each
 * with its kind and line; OK opens its next appointments and skipped airings.
 */
@Composable
fun ProfileRules(name: String, rules: Loadable<List<LiveRule>>, open: Map<String, Loadable<LiveRuleDetail>>, focus: FocusMemory, onOpen: (LiveRule) -> Unit, onRetry: () -> Unit) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    Text(stringResource(R.string.live_rules_profileCaption, name), style = TvType.largeStrong, color = c.tx, modifier = Modifier.padding(top = TvDimens.s).semantics { heading() })
    when (rules) {
        is Loadable.Ready -> for (rule in rules.value) {
            val opened = open[rule.id]
            TvMenuItem(
                rule.name,
                onClick = { onOpen(rule) },
                icon = if (opened != null) SlouchcatIcon.Down.vector else SlouchcatIcon.Right.vector,
                subtitle = listOf(ruleKindWord(rule.kind), ruleLine(rule)).filter { it.isNotEmpty() }.joinToString(sep),
                chevron = false,
                modifier = Modifier.focusKey(focus, RuleKeys.profileRule(rule.id)).testTag(RuleKeys.profileRule(rule.id)),
            )
            if (opened != null) {
                // Below the last focus target of the page: scrolled into view once read (review H1).
                val view = remember(rule.id) { BringIntoViewRequester() }
                LaunchedEffect(opened is Loadable.Ready) { if (opened is Loadable.Ready) view.bringIntoView() }
                RuleDetailText(opened, Modifier.padding(start = TvDimens.xl).bringIntoViewRequester(view).testTag(RuleKeys.profileRuleDetail(rule.id)))
            }
        }
        Loadable.Empty -> Unit
        else -> LoadableContent(rules, onRetry = onRetry) {}
    }
}

private const val NEAR_END_RULES = 6
private const val DETAIL_ROWS = 3
private const val CLOCK_YEAR = 2026
private const val CLOCK_DAY = 5
