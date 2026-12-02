package com.slouchcat.app.mobile.live

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.media.MediaEmpty
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleState
import com.slouchcat.core.browse.live.LiveRuleDetail
import com.slouchcat.core.browse.live.keepLastCount
import com.slouchcat.core.browse.live.liveRuleSkipReasonRes
import com.slouchcat.core.browse.live.retentionChoice
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.SectionTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatSnackbarHost
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.TopBar
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.MoreState
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl

/*
 * The pages of the series and recurring recordings in the phone app (concept 28 stage 6, `14`
 * 3.8, 3.11, 3.14; mockup `handy/js/pages-3.js` LS-11): cards instead of the web's tables (`14` 3.11
 * «Zeilen als Karten; Reiter als Chips»). Each shows what the server says and offers what the
 * rule's `actions` allow (rule 12).
 */

/** What a card of a rule can be asked to do; `null` offers nothing (LS-14 reads only). */
class RuleCardActions(
    val onEdit: (LiveRule) -> Unit,
    val onEnd: (LiveRule) -> Unit,
    val onClear: (LiveRule) -> Unit,
)

/**
 * A card of a rule (LS-11 «Serien», «Wiederkehrend»; LS-14 read only): the symbol, the name, the
 * channel and what it records («Testsender 1 · nur Erstausstrahlungen · behalte 10», «Mo–Fr ab
 * 19:30, 25 Min.»), «1 Termin geplant · 6 Aufnahmen», the state («Nächster Termin …», «Ruht: kein
 * Recht ‹Aufnahmen›»), «Folgen nicht erkennbar»; the head opens the card ([onToggle], closed until
 * opened) to the facts, the next appointments, the skipped airings and «Gedächtnis leeren».
 * «Ändern» and «Beenden» only where `actions` allow them.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun RuleCard(rule: LiveRule, open: Loadable<LiveRuleDetail>?, onToggle: () -> Unit, actions: RuleCardActions?, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    val opened = open != null
    val state = foldState(opened)
    Column(
        modifier
            .padding(horizontal = gutter(), vertical = 6.dp)
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(c.s1)
            .border(1.dp, if (rule.state == LiveRuleState.ACTIVE) c.frame else c.warn, RoundedCornerShape(12.dp))
            .testTag(LiveRuleKeys.rule(rule.id)),
    ) {
        Row(
            Modifier
                .fillMaxWidth()
                .heightIn(min = 56.dp)
                .clickable(role = Role.Button, onClick = onToggle)
                .semantics(mergeDescendants = true) { stateDescription = state }
                .padding(14.dp)
                .testTag(LiveRuleKeys.open(rule.id)),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.Top,
        ) {
            SlouchcatIconImage(if (rule.kind == LiveRuleKind.RECURRING) SlouchcatIcon.Clock.vector else RuleIcons.Series, contentDescription = null, size = 22.dp, tint = c.tx2)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(rule.name, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(ruleChannel(rule) + sep + ruleSummary(rule), style = SlouchcatType.caption, color = c.tx2)
                Text(ruleCounts(rule), style = SlouchcatType.caption, color = c.tx2)
                Text(ruleStateText(rule), style = SlouchcatType.label, color = c.tx)
                if (rule.kind == LiveRuleKind.SERIES && !rule.episodesDetectable) Text(stringResource(R.string.live_rules_episodesUnknown), style = SlouchcatType.caption, color = c.tx2)
            }
            SlouchcatIconImage(if (opened) SlouchcatIcon.Up else SlouchcatIcon.Down, contentDescription = null, size = 20.dp, tint = c.tx2)
        }
        if (open != null) RuleDetails(rule, open, actions)
        if (actions != null && (rule.actions.edit || rule.actions.delete)) {
            FlowRow(
                Modifier.fillMaxWidth().padding(start = 14.dp, end = 14.dp, bottom = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (rule.actions.edit) {
                    // The name begins with the word on the button (review M3, texts of 476461c9).
                    val label = stringResource(R.string.live_rules_editLabel, rule.name)
                    SlouchcatButton(stringResource(R.string.live_recordings_scheduled_edit), onClick = { actions.onEdit(rule) }, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Settings, modifier = Modifier.testTag(LiveRuleKeys.edit(rule.id)).semantics { contentDescription = label })
                }
                if (rule.actions.delete) {
                    val label = stringResource(R.string.live_rules_endLabel, rule.name)
                    SlouchcatButton(stringResource(R.string.live_rules_endAction), onClick = { actions.onEnd(rule) }, kind = ButtonKind.Danger, small = true, leadingIcon = SlouchcatIcon.Close, modifier = Modifier.testTag(LiveRuleKeys.end(rule.id)).semantics { contentDescription = label })
                }
            }
        }
    }
}

/** The opened part of a card: Vor- und Nachlauf, Aufbewahren, Behalten; the next appointments; the skipped airings (own series only); «Gedächtnis leeren». */
@Composable
private fun RuleDetails(rule: LiveRule, open: Loadable<LiveRuleDetail>, actions: RuleCardActions?) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    Column(Modifier.fillMaxWidth().padding(start = 14.dp, end = 14.dp, bottom = 12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        val full = (open as? Loadable.Ready)?.value?.rule ?: rule
        Fact(stringResource(R.string.live_rules_padding), stringResource(R.string.live_recordings_scheduled_padding, full.preMinutes.toString(), full.postMinutes.toString()))
        Fact(stringResource(R.string.live_recordings_retention_label), retentionChoiceText(full.retentionChoice()))
        // «Behalten   die letzten 10» (the label says «behalte» already).
        val keep = full.keepLast
        Fact(stringResource(R.string.live_rules_keep_label), if (keep == null) stringResource(R.string.live_rules_keep_all) else pluralCount(R.plurals.live_rules_keep_last, keep))
        when (open) {
            is Loadable.Ready -> {
                val detail = open.value
                Text(stringResource(R.string.live_rules_upcomingTitle), style = SlouchcatType.label, color = c.tx, modifier = Modifier.padding(top = 8.dp).semantics { heading() })
                if (detail.upcoming.isEmpty()) Text(stringResource(R.string.live_rules_noUpcoming), style = SlouchcatType.caption, color = c.tx2)
                for (row in detail.upcoming) {
                    Text(listOf(dateText(row.start) + ", " + recordingRange(row.start, row.end), row.channelName, row.title).joinToString(sep), style = SlouchcatType.caption, color = c.tx)
                }
                if (detail.rule.limitReached) Text(stringResource(R.string.live_rules_limitReached), style = SlouchcatType.caption, color = c.tx2)
                // The primary profile does not see what the rule of another profile skips (`07` 4.3).
                if (rule.kind == LiveRuleKind.SERIES && detail.rule.ownedByOtherProfile == null) {
                    Text(stringResource(R.string.live_rules_skippedTitle), style = SlouchcatType.label, color = c.tx, modifier = Modifier.padding(top = 8.dp).semantics { heading() })
                    if (detail.skipped.isEmpty()) Text(stringResource(R.string.live_rules_noSkipped), style = SlouchcatType.caption, color = c.tx2)
                    for (item in detail.skipped) {
                        val what = listOfNotNull(dateText(item.programme.start) + ", " + clockText(item.programme.start), item.channelName, item.episode?.label).joinToString(sep)
                        val reason = liveRuleSkipReasonRes(item.reason)?.let { stringResource(it) }
                        Text(if (reason != null) stringResource(R.string.live_rules_skippedLine, what, reason) else what, style = SlouchcatType.caption, color = c.tx)
                    }
                }
                if (actions != null && detail.rule.actions.clearEpisodes) {
                    val label = stringResource(R.string.live_rules_episodes_label, rule.name)
                    Box(Modifier.padding(top = 8.dp)) {
                        SlouchcatButton(stringResource(R.string.live_rules_episodes_action), onClick = { actions.onClear(detail.rule) }, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Refresh, modifier = Modifier.testTag(LiveRuleKeys.episodes(rule.id)).semantics { contentDescription = label })
                    }
                    Text(stringResource(R.string.live_rules_episodes_hint), style = SlouchcatType.caption, color = c.tx2)
                }
            }
            else -> LoadableContent(open, onRetry = {}) {}
        }
    }
}

/** «Vor- und Nachlauf   Vorlauf 2 · Nachlauf 10 Min.» */
@Composable
private fun Fact(name: String, value: String) {
    val c = SlouchcatTheme.colors
    // At a large font the label stands above its value, so no word breaks (re-check (1)).
    if (androidx.compose.ui.platform.LocalDensity.current.fontScale >= LARGE_FACTS) {
        Column(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}) {
            Text(name, style = SlouchcatType.caption, color = c.tx2)
            Text(value, style = SlouchcatType.caption, color = c.tx)
        }
        return
    }
    Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        // One width for every label, so the values stand flush (review N2).
        Text(name, style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.width(FACT_LABEL))
        Text(value, style = SlouchcatType.caption, color = c.tx, modifier = Modifier.weight(1f))
    }
}

// ---- LS-11 «Geplant», tabs «Serien» and «Wiederkehrend» --------------------------------------------

/** What the tabs of the rules of LS-11 can be asked to do. */
interface LiveRulesEvents {
    fun onTab(tab: LiveTab)
    fun onScheduledTab(tab: ScheduledTab)
    fun onNew()
    fun onToggle(rule: LiveRule)
    fun onEdit(rule: LiveRule)
    fun onEnd(rule: LiveRule)
    fun onClear(rule: LiveRule)
    fun onMore()
    fun onRetry()
    fun onGuide()
}

/**
 * LS-11 «Geplant», tab «Serien» or «Wiederkehrend» of the phone (`14` 3.11; mockup
 * `#/live/scheduled`): the chips of the tabs, «Neue Aufnahme», the rules of [kind] as cards
 * ([RuleCard]), «Weitere laden»; without rules «Keine Serienaufnahmen. Öffne eine Sendung und wähle
 * ‹Serie aufnehmen›.» or «Keine wiederkehrenden Aufnahmen.».
 */
@Composable
fun LiveRulesScreen(
    kind: LiveRuleKind,
    list: Paged<LiveRule>,
    open: Map<String, Loadable<LiveRuleDetail>>,
    series: Int?,
    recurring: Int?,
    events: LiveRulesEvents,
    guide: Boolean,
    snackbar: SnackbarHostState = SnackbarHostState(),
) {
    val tab = if (kind == LiveRuleKind.RECURRING) ScheduledTab.Recurring else ScheduledTab.Series
    val actions = RuleCardActions(events::onEdit, events::onEnd, events::onClear)
    LivePage(stringResource(R.string.live_recordings_scheduled_title), LiveTab.Recordings, events::onTab, snackbar, guide = guide) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
            LazyColumn(Modifier.widthIn(max = RULE_LIST_MAX).fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
                item("tabs") { ScheduledTabs(tab, series, recurring, events::onScheduledTab) }
                item("tools") {
                    Box(Modifier.padding(horizontal = gutter(), vertical = 4.dp)) {
                        ToolButton(stringResource(R.string.live_recordings_newRecording), SlouchcatIcon.Plus, events::onNew, Modifier.testTag(LiveRuleKeys.NEW))
                    }
                }
                when (val items = list.items) {
                    is Loadable.Ready -> {
                        items(list.loaded, key = { it.id }) { rule -> RuleCard(rule, open[rule.id], { events.onToggle(rule) }, actions) }
                        if (list.hasMore) {
                            item("more") {
                                Box(Modifier.fillMaxWidth().padding(gutter()), contentAlignment = Alignment.Center) {
                                    SlouchcatButton(stringResource(R.string.live_recordings_more), onClick = events::onMore, kind = ButtonKind.Secondary, small = true, busy = list.more == MoreState.Loading)
                                }
                            }
                        }
                    }
                    Loadable.Empty -> item("empty") {
                        if (kind == LiveRuleKind.RECURRING) {
                            MediaEmpty(stringResource(R.string.live_rules_empty_recurring), icon = SlouchcatIcon.Clock, modifier = Modifier.testTag(LiveRuleKeys.EMPTY))
                        } else {
                            MediaEmpty(
                                stringResource(R.string.live_rules_empty_series),
                                body = stringResource(R.string.live_rules_empty_seriesBody),
                                icon = SlouchcatIcon.Film,
                                actionLabel = stringResource(R.string.live_programme_toGuide),
                                action = events::onGuide,
                                modifier = Modifier.testTag(LiveRuleKeys.EMPTY),
                            )
                        }
                    }
                    else -> item("state") { LoadableContent(items, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
                }
            }
        }
    }
}

// ---- LS-14 «Aufnahmen meiner Profile»: the rules of a profile, read only ---------------------------

/** The rules of the opened profiles of LS-14 (read only, E-28-43 (B)) and how to open one. */
class ProfileRules(
    val open: Map<String, Loadable<LiveRuleDetail>>,
    val onToggle: (LiveRule) -> Unit,
)

/** «Serien und wiederkehrende Aufnahmen von Testkind»: the rules of [name], each card only to read. */
internal fun LazyListScope.profileRules(profileId: Long, name: String, rules: Loadable<List<LiveRule>>?, profile: ProfileRules) {
    rules ?: return
    item("p$profileId-rules-head") { SectionTitle(androidx.compose.ui.res.stringResource(R.string.live_rules_profileCaption, name)) }
    when (rules) {
        is Loadable.Ready -> items(rules.value, key = { "p$profileId-rule-${it.id}" }) { rule -> RuleCard(rule, profile.open[rule.id], { profile.onToggle(rule) }, actions = null) }
        Loadable.Empty -> Unit
        else -> item("p$profileId-rules-state") { LoadableContent(rules, onRetry = {}, modifier = Modifier.padding(horizontal = gutter())) {} }
    }
}

// ---- LS-08 of one stack («‹Testserie› · 6 Folgen», `?series=`) -------------------------------------

/** What the list of one stack can be asked to do. */
interface LiveSeriesRecordingsEvents {
    fun onBack()
    fun onOpen(row: LiveRecordingBrief)
    fun onPlay(row: LiveRecordingBrief)
    fun onMore()
    fun onRetry()
}

/**
 * LS-08 of one stack (`14` 3.8, `?series=`): «Zurück» to all recordings, the title «‹Testserie› ·
 * 6 Folgen», «Behalte die letzten 10 Folgen» or «Alle Folgen behalten», the recordings of the rule
 * as rows (open, play). A stack of another profile is «nicht mehr da» (404 of the server).
 */
@Composable
fun LiveSeriesRecordingsScreen(
    title: String,
    rows: Paged<LiveRecordingBrief>,
    server: HttpUrl?,
    events: LiveSeriesRecordingsEvents,
    snackbar: SnackbarHostState = SnackbarHostState(),
) {
    val c = SlouchcatTheme.colors
    val loaded = rows.loaded
    val heading = if (rows.total > 0) pluralCount(R.plurals.live_recordings_series_stack, rows.total, title) else title
    Box(Modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            TopBar(heading, navigationLabel = stringResource(R.string.live_recordings_series_back), onNavigation = events::onBack)
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
                LazyColumn(Modifier.widthIn(max = RULE_LIST_MAX).fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
                    when (val items = rows.items) {
                        is Loadable.Ready -> {
                            item("keep") {
                                val keep = loaded.firstNotNullOfOrNull { it.retention.keepLastCount }
                                val text = if (keep != null) pluralCount(R.plurals.live_recordings_retention_keepLast, keep) else stringResource(R.string.live_recordings_series_keepAll)
                                Text(text, style = SlouchcatType.bodySmall, color = c.tx, modifier = Modifier.padding(horizontal = gutter(), vertical = 8.dp))
                            }
                            items(loaded, key = { it.id }) { r ->
                                // «Behalte die letzten 10 Folgen» stands once above; a row says its state instead (review N4).
                                val note = if (r.retention.keepLastCount != null) recordingStateText(r) else null
                                RecordingRow(r, server, onOpen = { events.onOpen(r) }, onPlay = if (r.actions.play) ({ events.onPlay(r) }) else null, note = note)
                                HorizontalDivider(color = c.line)
                            }
                            if (rows.hasMore) {
                                item("more") {
                                    Box(Modifier.fillMaxWidth().padding(gutter()), contentAlignment = Alignment.Center) {
                                        SlouchcatButton(stringResource(R.string.live_recordings_more), onClick = events::onMore, kind = ButtonKind.Secondary, small = true, busy = rows.more == MoreState.Loading)
                                    }
                                }
                            }
                        }
                        is Loadable.Failed -> item("gone") {
                            if (items.error == LoadError.NotFound) {
                                MediaEmpty(stringResource(R.string.live_rec_player_gone), icon = SlouchcatIcon.Info, actionLabel = stringResource(R.string.live_recordings_series_back), action = events::onBack)
                            } else {
                                LoadableContent(items, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {}
                            }
                        }
                        Loadable.Empty -> item("empty") { MediaEmpty(stringResource(R.string.live_recordings_empty_title), icon = SlouchcatIcon.Film, actionLabel = stringResource(R.string.live_recordings_series_back), action = events::onBack) }
                        else -> item("state") { LoadableContent(items, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
                    }
                }
            }
        }
        SlouchcatSnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter))
    }
}

/** The widest a list of the rules grows on a tablet (lesson of stage 5: the bound before `fillMaxSize`). */
internal val RULE_LIST_MAX = 840.dp

/** From this font scale a fact's label stands above its value. */
private const val LARGE_FACTS = 1.3f

/** The width of the labels of the facts of an opened rule. */
private val FACT_LABEL = 128.dp
