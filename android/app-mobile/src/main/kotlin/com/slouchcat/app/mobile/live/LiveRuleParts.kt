package com.slouchcat.app.mobile.live

import android.content.res.Resources
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveRecordingSeries
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.browse.live.LiveRuleFailure
import com.slouchcat.core.browse.live.LiveRuleMessage
import com.slouchcat.core.browse.live.LiveTimeWindow
import com.slouchcat.core.browse.live.liveRuleChangedRes
import com.slouchcat.core.browse.live.liveRuleEndedDeletedRes
import com.slouchcat.core.browse.live.liveRuleEndedRes
import com.slouchcat.core.browse.live.liveRuleFailureRes
import com.slouchcat.core.browse.live.liveRuleSavedRes
import com.slouchcat.core.browse.live.liveRuleStateRes
import com.slouchcat.core.browse.live.liveRuleWarningRes
import com.slouchcat.core.browse.live.liveWeekdayRuns
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.strings.R
import kotlinx.coroutines.flow.Flow
import java.time.DayOfWeek
import java.time.LocalDate
import java.time.LocalTime
import java.time.format.TextStyle

/*
 * The words and small parts of the series and recurring recordings in the phone app (concept 28
 * stage 6, `14` 3.11, 3.14, 5.2, 5.3, 5.6; web `features/live/rules/format.ts`). They only name
 * what the server says (rule 12); what a profile may do with a rule is its `actions`.
 */

/** The tabs of LS-11 «Geplant» (`14` 3.11, chips on the phone). */
enum class ScheduledTab { Upcoming, Series, Recurring }

/** Test tags of the parts of the rules. */
object LiveRuleKeys {
    const val TABS = "live-rules-tabs"
    const val NEW = "live-rules-new"
    const val EMPTY = "live-rules-empty"
    fun tab(tab: ScheduledTab) = "live-rules-tab-${tab.name}"
    fun rule(id: String) = "live-rule-$id"
    fun open(id: String) = "live-rule-open-$id"
    fun edit(id: String) = "live-rule-edit-$id"
    fun end(id: String) = "live-rule-end-$id"
    fun episodes(id: String) = "live-rule-episodes-$id"
    fun stack(ruleId: String) = "live-rule-stack-$ruleId"
    fun stackLogo(ruleId: String) = "live-rule-stack-logo-$ruleId"
    const val ORIGIN = "live-rule-origin"
    const val SERIES_ACTION = "live-rule-series-action"
    const val SERIES_LINK = "live-rule-series-link"
}

/** The short name of a weekday (1 = Monday) in the language of the device: «Mo», «Di» (without a full stop). */
@Composable
fun weekdayName(day: Int): String {
    val locale = LocalConfiguration.current.locales[0]
    return remember(day, locale) { DayOfWeek.of(day).getDisplayName(TextStyle.SHORT_STANDALONE, locale).trimEnd('.') }
}

/** The weekdays in words: «täglich» for none or all, «Mo–Fr», «Sa, So», «Mo, Mi–Fr». */
@Composable
fun weekdaysText(days: Collection<Int>): String {
    val runs = liveWeekdayRuns(days)
    if (runs.isEmpty()) return stringResource(R.string.live_rules_weekdays_daily)
    val parts = runs.map { run ->
        if (run.first == run.last) weekdayName(run.first) else stringResource(R.string.live_rules_weekdays_range, weekdayName(run.first), weekdayName(run.last))
    }
    return parts.joinToString(stringResource(R.string.format_listSeparator))
}

/** «20:00» of a local time of day in the clock of the device (a day without a change of the clock). */
@Composable
fun localTimeText(time: LocalTime): String {
    val zone = LocalLiveClock.current.zone()
    return clockText(LocalDate.of(2026, 1, 5).atTime(time).atZone(zone).toInstant().toEpochMilli())
}

/** «20:00–22:30» of a time window. */
@Composable
fun windowText(window: LiveTimeWindow): String = stringResource(R.string.live_epg_range, localTimeText(window.from), localTimeText(window.to))

/** The channel of a rule: its name, «alle Sender» or «Sender gelöscht». */
@Composable
fun ruleChannel(rule: LiveRule): String = when {
    rule.allChannels -> stringResource(R.string.live_rules_allChannels)
    else -> rule.channelName ?: stringResource(R.string.live_rules_channelGone)
}

/** «behalte 10» or «alle behalten» (`11` 8.2). */
@Composable
fun keepText(keepLast: Int?): String = if (keepLast == null) stringResource(R.string.live_rules_keepAll) else pluralCount(R.plurals.live_rules_keepLast, keepLast)

/** What a rule records: the filters of a series («So · 20:00–22:30 · nur Erstausstrahlungen») or «Mo–Fr ab 19:30, 25 Min.», then «behalte N». */
@Composable
fun ruleSummary(rule: LiveRule): String {
    val parts = mutableListOf<String>()
    if (rule.kind == LiveRuleKind.RECURRING) {
        val start = rule.startLocal?.let { runCatching { LocalTime.parse(it) }.getOrNull() } ?: LocalTime.MIDNIGHT
        parts += stringResource(R.string.live_rules_recurringTime, weekdaysText(rule.weekdays.orEmpty()), localTimeText(start), (rule.durationMinutes ?: 0).toString())
    } else {
        if (rule.weekdays.orEmpty().isNotEmpty()) parts += weekdaysText(rule.weekdays.orEmpty())
        LiveTimeWindow.of(rule)?.let { parts += windowText(it) }
        if (rule.firstRunOnly == true) parts += stringResource(R.string.live_rules_firstRunOnly)
    }
    parts += keepText(rule.keepLast)
    return parts.joinToString(stringResource(R.string.format_separator))
}

/** «1 Termin geplant · 6 Aufnahmen». */
@Composable
fun ruleCounts(rule: LiveRule): String =
    pluralCount(R.plurals.live_rules_scheduled, rule.counts.scheduled) + stringResource(R.string.format_separator) + pluralCount(R.plurals.live_recordings_count, rule.counts.recordings)

/** «Ruht: kein Recht ‹Aufnahmen›», «Sender gelöscht», «Nächster Termin Mo 20.11., 20:15» or «Kein Termin im Programm». */
@Composable
fun ruleStateText(rule: LiveRule): String {
    liveRuleStateRes(rule.state)?.let { return stringResource(it) }
    val next = rule.next ?: return stringResource(R.string.live_rules_noNext)
    return stringResource(R.string.live_rules_next, dayName(dayOf(next.start)) + ", " + clockText(next.start))
}

/** The sentence of a refusal of a rule, or the general one. */
@Composable
fun ruleFailureText(failure: LiveRuleFailure): String = stringResource(liveRuleFailureRes(failure) ?: R.string.app_state_failed)

/** A message of the rules in words; `null` for the way to the profile picker. */
fun Resources.liveRuleText(message: LiveRuleMessage): String? = when (message) {
    is LiveRuleMessage.Saved -> getString(liveRuleSavedRes(message.kind, message.existed), message.title)
    is LiveRuleMessage.Changed -> getString(liveRuleChangedRes(message.kind), message.title)
    is LiveRuleMessage.Ended -> if (message.deleted > 0) {
        getQuantityString(liveRuleEndedDeletedRes(message.kind), message.deleted, message.deleted.toString(), message.title)
    } else {
        getString(liveRuleEndedRes(message.kind), message.title)
    }
    LiveRuleMessage.Skipped -> getString(R.string.live_rules_skip_done)
    is LiveRuleMessage.EpisodesCleared -> getString(R.string.live_rules_episodes_done, message.title)
    is LiveRuleMessage.Failed -> getString(liveRuleFailureRes(message.failure) ?: R.string.app_state_failed)
    LiveRuleMessage.ProfileRequired -> null
}

/** The messages of the rules in [snackbar]; «Wähle dein Profil nochmals» opens the profile picker. */
@Composable
internal fun RuleMessages(messages: Flow<LiveRuleMessage>, onProfiles: () -> Unit, snackbar: SnackbarHostState) {
    val resources = LocalResources.current
    LaunchedEffect(messages) {
        messages.collect { message ->
            if (message == LiveRuleMessage.ProfileRequired) onProfiles() else resources.liveRuleText(message)?.let { snackbar.showSnackbar(it) }
        }
    }
}

/** The warnings of a preview of a rule (LD-07): the rule's own sentence for `dst_gap` and `overlap`. */
@Composable
fun RuleWarnings(warnings: List<LiveWarning>, modifier: Modifier = Modifier) {
    if (warnings.isEmpty()) return
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        for (w in warnings) {
            val text = liveRuleWarningRes(w.kind)?.let { stringResource(it) } ?: warningKindText(w.kind)
            Note(text, warning = true)
        }
    }
}

/**
 * The chips of LS-11 «Termine · Serien · Wiederkehrend» (`14` 3.11, «Reiter als Chips»): a tab of
 * the rules shows only when the server answered its number ([series], [recurring] `null`: a
 * server before 1.53.0, AK-L-292); without either there is no row.
 */
@Composable
fun ScheduledTabs(chosen: ScheduledTab, series: Int?, recurring: Int?, onTab: (ScheduledTab) -> Unit, modifier: Modifier = Modifier) {
    if (series == null && recurring == null) return
    val label = stringResource(R.string.live_rules_tabs)
    Row(
        modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = gutter(), vertical = 4.dp)
            .selectableGroup()
            .semantics { contentDescription = label }
            .testTag(LiveRuleKeys.TABS),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        val tabs = listOfNotNull(
            ScheduledTab.Upcoming to null,
            series?.let { ScheduledTab.Series to it },
            recurring?.let { ScheduledTab.Recurring to it },
        )
        for ((tab, count) in tabs) {
            val word = stringResource(
                when (tab) {
                    ScheduledTab.Upcoming -> R.string.live_rules_tab_upcoming
                    ScheduledTab.Series -> R.string.live_rules_tab_series
                    ScheduledTab.Recurring -> R.string.live_rules_tab_recurring
                },
            )
            val text = word + (count?.let { " $it" } ?: "")
            SlouchcatChip(
                text,
                selected = tab == chosen,
                onClick = { onTab(tab) },
                modifier = Modifier.heightIn(min = 48.dp).testTag(LiveRuleKeys.tab(tab)).semantics { selected = tab == chosen },
            )
        }
    }
}

/** A row with a box to tick (a switch of LD-02: «Nur Erstausstrahlungen», «Auch unsichere Folgenangaben nutzen»). */
@Composable
fun CheckRow(title: String, checked: Boolean, onToggle: () -> Unit, modifier: Modifier = Modifier, hint: String? = null, enabled: Boolean = true) {
    val c = SlouchcatTheme.colors
    Row(
        modifier
            .fillMaxWidth()
            .heightIn(min = 56.dp)
            .toggleable(value = checked, enabled = enabled, role = Role.Checkbox, onValueChange = { onToggle() })
            .padding(horizontal = gutter(), vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Checkbox(
            checked = checked,
            onCheckedChange = null,
            enabled = enabled,
            colors = CheckboxDefaults.colors(checkedColor = c.accent, uncheckedColor = c.ctl, checkmarkColor = c.onAccent, disabledCheckedColor = c.s3),
        )
        Column(Modifier.weight(1f)) {
            Text(title, style = SlouchcatType.rowTitle, color = if (enabled) c.tx else c.tx2)
            hint?.let { Text(it, style = SlouchcatType.caption, color = c.tx2) }
        }
    }
}

/**
 * A stack of LS-08 (`14` 3.8, mockup `handy/js/pages-2.js` hpStackRow): a row like its neighbours
 * with the picture of the newest recording (else the channel), «Testserie · 6 Folgen»,
 * «Serienaufnahme · 12,4 GB · letzte Do., 3.12.», the chips «Serie», «2 neu» and «Unvollständig»
 * and «Behalte die letzten 10 Folgen»; it opens the list of its recordings (`?series=`).
 */
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
fun SeriesStackCard(series: LiveRecordingSeries, server: okhttp3.HttpUrl?, onOpen: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    val title = pluralCount(R.plurals.live_recordings_series_stack, series.count, series.title)
    val facts = listOfNotNull(
        series.bytes?.let { stringResource(R.string.live_recordings_series_size, com.slouchcat.app.mobile.downloads.fileSize(it)) },
        // The date in the form of the rows beside it (re-check (4)).
        series.latestStart?.let { stringResource(R.string.live_recordings_series_latest, dayName(dayOf(it))) },
    ).joinToString(sep)
    val badges = listOfNotNull(
        stringResource(R.string.live_rules_kind_series) to com.slouchcat.core.design.BadgeTone.Neutral,
        series.newCount?.takeIf { it > 0 }?.let { pluralCount(R.plurals.live_recordings_series_newCount, it) to com.slouchcat.core.design.BadgeTone.Accent },
        stringResource(R.string.live_recordings_state_incomplete).takeIf { (series.incompleteCount ?: 0) > 0 }?.let { it to com.slouchcat.core.design.BadgeTone.Neutral },
    )
    val keep = series.keepLast?.let { pluralCount(R.plurals.live_recordings_retention_keepLast, it) } ?: stringResource(R.string.live_recordings_series_keepAll)
    val spoken = (listOf(title, facts) + badges.map { it.first } + keep).filter { it.isNotEmpty() }.joinToString(sep)
    Row(
        modifier
            .fillMaxWidth()
            .heightIn(min = 72.dp)
            .clickable(role = Role.Button, onClick = onOpen)
            .semantics(mergeDescendants = true) { contentDescription = spoken }
            .padding(start = gutter(), top = 8.dp, bottom = 8.dp, end = gutter())
            .testTag(LiveRuleKeys.stack(series.ruleId)),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(Modifier.width(STACK_PICTURE).aspectRatio(16f / 9f)) {
            val logo = stackLogo(server, series.channelLogo)
            if (series.image == null && !logo.isEmpty) {
                // No picture: the logo of the channel on a calm plate, loaded only with its hash (26e437f8).
                Box(Modifier.fillMaxSize().clip(RoundedCornerShape(8.dp)).background(c.s2).testTag(LiveRuleKeys.stackLogo(series.ruleId)), contentAlignment = Alignment.Center) {
                    com.slouchcat.app.mobile.media.MediaImage(logo, series.channelName ?: series.title, Modifier.fillMaxSize().padding(6.dp), contentScale = androidx.compose.ui.layout.ContentScale.Fit, surface = false)
                }
            } else {
                RecordingPicture(server, series.image, series.channelName ?: series.title, Modifier.fillMaxSize())
            }
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (facts.isNotEmpty()) Text(facts, style = SlouchcatType.caption, color = c.tx2, maxLines = 3, overflow = TextOverflow.Ellipsis)
            androidx.compose.foundation.layout.FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                for ((text, tone) in badges) com.slouchcat.core.design.Badge(text, tone = tone)
            }
            Text(keep, style = SlouchcatType.caption, color = c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        SlouchcatIconImage(com.slouchcat.core.design.SlouchcatIcon.Right, contentDescription = null, size = 18.dp, tint = c.tx2)
    }
}

/** The picture of a stack as wide as the pictures of its neighbours. */
private val STACK_PICTURE = 96.dp

/** The logo of the channel of a stack, only with its hash (else the initials, nothing loaded). */
private fun stackLogo(server: okhttp3.HttpUrl?, logo: com.slouchcat.core.api.generated.models.LiveImageRef?): com.slouchcat.core.media.ImageSet {
    if (logo?.hash == null) return com.slouchcat.core.media.ImageSet.NONE
    val url = server?.let { com.slouchcat.core.player.ServerPaths.absolute(it, logo.url) } ?: return com.slouchcat.core.media.ImageSet.NONE
    return com.slouchcat.core.media.ImageSet(listOf(com.slouchcat.core.media.ImageSource(url, STACK_LOGO_WIDTH)))
}

/** The width of a logo the app asks for. */
private const val STACK_LOGO_WIDTH = 256

/** The way from LS-09 «Herkunft» to the tab of the rule on LS-11 (`null`: no link, only words). */
internal val LocalRuleOriginLink = compositionLocalOf<((LiveRuleKind) -> Unit)?> { null }

/**
 * LS-09 «Herkunft» of a recording of a rule (`14` 3.9): «Serienaufnahme ‹Testserie›» as a link to
 * the tab of LS-11 while the rule exists and the page offers the way ([LocalRuleOriginLink]),
 * otherwise in words («Aus einer beendeten Serienaufnahme»). `false` when the recording has no rule.
 */
@Composable
internal fun showRuleOrigin(origin: com.slouchcat.core.browse.live.LiveRecordingOrigin): Boolean {
    val words = originWords(origin) ?: return false
    val c = SlouchcatTheme.colors
    val link = LocalRuleOriginLink.current
    val tab = origin.ruleTab
    if (link != null && tab != null) {
        // A link with the symbol of the series (review N5), the whole row the target.
        Row(
            Modifier
                .fillMaxWidth()
                .heightIn(min = 48.dp)
                .clickable(role = Role.Button) { link(tab) }
                .semantics(mergeDescendants = true) {}
                .padding(horizontal = gutter(), vertical = 8.dp)
                .testTag(LiveRuleKeys.ORIGIN),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            SlouchcatIconImage(if (tab == LiveRuleKind.RECURRING) com.slouchcat.core.design.SlouchcatIcon.Clock.vector else RuleIcons.Series, contentDescription = null, size = 20.dp, tint = c.accent)
            Text(words, style = SlouchcatType.bodySmall, color = c.accent, modifier = Modifier.weight(1f))
            SlouchcatIconImage(com.slouchcat.core.design.SlouchcatIcon.Right, contentDescription = null, size = 18.dp, tint = c.tx2)
        }
    } else {
        Text(words, style = SlouchcatType.bodySmall, color = c.tx, modifier = Modifier.padding(horizontal = gutter()).testTag(LiveRuleKeys.ORIGIN))
    }
    return true
}

/** The words of [origin] when it is a recording of a rule. */
@Composable
private fun originWords(origin: com.slouchcat.core.browse.live.LiveRecordingOrigin): String? {
    val words = com.slouchcat.core.browse.live.liveRuleOrigin(origin.kind, origin.ruleId, origin.ruleKind, origin.ruleName) ?: return null
    return if (words.name != null) stringResource(words.res, words.name!!) else stringResource(words.res)
}

/** «aufgeklappt» or «zugeklappt» of a fold. */
@Composable
internal fun foldState(open: Boolean): String = stringResource(if (open) R.string.app_state_expanded else R.string.app_state_collapsed)


/** «Do., 3.12.» of a day: a fixed date with the weekday, never «Morgen» (as the web's `shortDate`). */
@Composable
internal fun appointmentDay(ms: Long): String {
    val locale = LocalConfiguration.current.locales[0]
    val zone = LocalLiveClock.current.zone()
    return remember(ms, locale, zone) {
        val pattern = android.text.format.DateFormat.getBestDateTimePattern(locale, "EEEdM")
        java.time.format.DateTimeFormatter.ofPattern(pattern, locale).format(java.time.Instant.ofEpochMilli(ms).atZone(zone))
    }
}

/** «Do., 3.12., 20:05» of an appointment (web `appointmentWhen`, review N1): reads in every sentence and language. */
@Composable
internal fun appointmentWhen(ms: Long): String = appointmentDay(ms) + ", " + clockText(ms)
