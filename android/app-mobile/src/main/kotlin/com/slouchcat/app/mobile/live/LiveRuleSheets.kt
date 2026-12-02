package com.slouchcat.app.mobile.live

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.audio.Choice
import com.slouchcat.app.mobile.downloads.fileSize
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRulePreview
import com.slouchcat.core.browse.live.LIVE_POST_MINUTES
import com.slouchcat.core.browse.live.LIVE_PRE_MINUTES
import com.slouchcat.core.browse.live.LIVE_RECURRING_MAX_MINUTES
import com.slouchcat.core.browse.live.LIVE_RETENTION_CHOICES
import com.slouchcat.core.browse.live.LiveRecurringPlanner
import com.slouchcat.core.browse.live.LiveRecurringUi
import com.slouchcat.core.browse.live.LiveRepeat
import com.slouchcat.core.browse.live.LiveRuleAsk
import com.slouchcat.core.browse.live.LiveRuleDialogs
import com.slouchcat.core.browse.live.LiveRuleQuestion
import com.slouchcat.core.browse.live.LiveRetentionUi
import com.slouchcat.core.browse.live.LiveSeriesLink
import com.slouchcat.core.browse.live.LiveSeriesPlanner
import com.slouchcat.core.browse.live.LiveSeriesTarget
import com.slouchcat.core.browse.live.LiveSeriesUi
import com.slouchcat.core.browse.live.LiveTimeWindow
import com.slouchcat.core.browse.live.liveKeepChoices
import com.slouchcat.core.browse.live.liveRuleEndQuestionRes
import com.slouchcat.core.browse.live.liveRuleEndTitleRes
import com.slouchcat.core.browse.live.liveRuleSkipReasonRes
import com.slouchcat.core.browse.live.liveRuleSkipWholeRes
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SectionTitle
import com.slouchcat.core.design.SheetText
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTextField
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.data.LiveRuleEnd
import com.slouchcat.core.strings.R

/*
 * The dialogs of the series and recurring recordings in the phone app (concept 28 stage 6, `14`
 * 5.2, 5.3, 5.6; mockup `handy/js/pages-3.js` LD-02, LD-03, LD-06), each a `SlouchcatSheet`, the
 * harmless button first. What they offer and send is the core's ([LiveSeriesPlanner],
 * [LiveRecurringPlanner], [LiveRuleDialogs]); the server decides (rule 12). There is no end of the
 * repetition, no switch «Folgen nicht doppelt» and no free text (AK-L-178, AK-L-363, `14.1a`).
 */

/** Test tags of the dialogs of the rules. */
object LiveRuleSheetKeys {
    const val SUBMIT = "live-rule-submit"
    const val CANCEL = "live-rule-cancel"
    const val END = "live-rule-end-link"
    const val ONE_CHANNEL = "live-rule-one-channel"
    const val ALL_CHANNELS = "live-rule-all-channels"
    const val UNCERTAIN = "live-rule-uncertain"
    const val FILTERS = "live-rule-filters"
    const val WINDOW_ANY = "live-rule-window-any"
    const val WINDOW_BETWEEN = "live-rule-window-between"
    const val WINDOW_FROM = "live-rule-window-from"
    const val WINDOW_TO = "live-rule-window-to"
    const val FIRST_RUN = "live-rule-first-run"
    const val CHANNEL = "live-rule-channel"
    const val BEGIN = "live-rule-begin"
    const val DURATION = "live-rule-duration"
    const val NAME = "live-rule-name"
    const val SKIP_ONE = "live-rule-skip-one"
    const val SKIP_WHOLE = "live-rule-skip-whole"
    const val KEEP_RECORDINGS = "live-rule-keep-recordings"
    const val DELETE_RECORDINGS = "live-rule-delete-recordings"
    const val KEEP_ALWAYS = "live-rule-keep-always"
    fun keep(count: Int?) = "live-rule-keep-${count ?: "all"}"
    fun day(day: Int) = "live-rule-day-$day"
    fun repeat(repeat: LiveRepeat) = "live-rule-repeat-${repeat.name}"
    fun pre(minutes: Int?) = "live-rule-pre-${minutes ?: "standard"}"
    fun post(minutes: Int?) = "live-rule-post-${minutes ?: "standard"}"
    fun retention(choice: LiveRetentionSuggestion) = "live-rule-retention-${choice.value}"
    fun channel(id: Long) = "live-rule-channel-$id"
}

/** A row of chips with minutes; [standard] adds «Standard (2 Min.)» (`null`). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RuleMinutes(label: String, choices: List<Int>, chosen: Int?, standard: Int?, tag: (Int?) -> String, onChoose: (Int?) -> Unit) {
    SectionTitle(label)
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = gutter()).selectableGroup().semantics { contentDescription = label },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        val options: List<Int?> = (if (standard != null) listOf<Int?>(null) else emptyList()) + choices
        for (option in options) {
            val text = if (option == null) stringResource(R.string.live_recordings_plan_standard, standard!!.toString()) else pluralCount(R.plurals.live_recordings_plan_minutes, option)
            SlouchcatChip(text, selected = option == chosen, onClick = { onChoose(option) }, modifier = Modifier.heightIn(min = 48.dp).testTag(tag(option)).semantics { selected = option == chosen })
        }
    }
}

/** «Aufbewahren» as a group of rows (LD-02, LD-03). */
@Composable
private fun RuleRetention(chosen: LiveRetentionSuggestion, onChoose: (LiveRetentionSuggestion) -> Unit) {
    val group = stringResource(R.string.live_recordings_retention_label)
    SectionTitle(group)
    Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = group }) {
        for (choice in LIVE_RETENTION_CHOICES) {
            Box(Modifier.testTag(LiveRuleSheetKeys.retention(choice))) {
                Choice(retentionChoiceText(choice), selected = choice == chosen) { onChoose(choice) }
            }
        }
    }
}

/** «Behalten»: «alle Folgen», «die letzte», «die letzten 2» … (`11` 8.2), with the sentence how it works and what a smaller N deletes (Z-26). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RuleKeep(keepLast: Int?, drops: Int, onChoose: (Int?) -> Unit) {
    val label = stringResource(R.string.live_rules_keep_label)
    SectionTitle(label)
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = gutter()).selectableGroup().semantics { contentDescription = label },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        val options: List<Int?> = listOf<Int?>(null) + liveKeepChoices(keepLast)
        for (option in options) {
            val text = if (option == null) stringResource(R.string.live_rules_keep_allEpisodes) else pluralCount(R.plurals.live_rules_keep_last, option)
            SlouchcatChip(text, selected = option == keepLast, onClick = { onChoose(option) }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveRuleSheetKeys.keep(option)).semantics { selected = option == keepLast })
        }
    }
    if (keepLast != null) SheetText(stringResource(R.string.live_rules_keep_hint))
    if (drops > 0) Note(pluralCount(R.plurals.live_rules_keep_drops, drops), warning = true, modifier = Modifier.padding(horizontal = gutter()))
}

/** The weekdays as chips (Mo … So, each on or off); none is every day. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun WeekdayChips(chosen: Set<Int>, onChange: (Set<Int>) -> Unit, hint: String?) {
    val label = stringResource(R.string.live_rules_weekdays_label)
    SectionTitle(label)
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = gutter()).semantics { contentDescription = label },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        for (day in 1..7) {
            val on = day in chosen
            SlouchcatChip(weekdayName(day), selected = on, onClick = { onChange(if (on) chosen - day else chosen + day) }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveRuleSheetKeys.day(day)).semantics { selected = on })
        }
    }
    hint?.let { SheetText(it) }
}

/** «Demnächst»: the coming appointments of a preview (the first few, «und 3 weitere») and the skipped airings with their reason. */
@Composable
private fun RulePreviewList(preview: LiveRulePreview?, empty: String) {
    preview ?: return
    SectionTitle(stringResource(R.string.live_rules_preview_title))
    val sep = stringResource(R.string.format_separator)
    if (preview.upcoming.isEmpty()) SheetText(empty)
    for (item in preview.upcoming.take(PREVIEW_ROWS)) {
        SheetText(listOf(dayName(dayOf(item.start)) + ", " + stringResource(R.string.live_epg_range, clockText(item.start), clockText(item.end)), item.channelName, item.title).joinToString(sep))
    }
    val more = preview.upcoming.size - PREVIEW_ROWS
    if (more > 0) SheetText(pluralCount(R.plurals.live_rules_preview_more, more))
    if (preview.limitReached) SheetText(stringResource(R.string.live_rules_limitReached))
    preview.upcoming.firstOrNull()?.expectedBytes?.takeIf { it > 0 }?.let { SheetText(stringResource(R.string.live_rules_preview_size, fileSize(it))) }
    val skipped = preview.skipped.filter { liveRuleSkipReasonRes(it.reason) != null }
    if (skipped.isNotEmpty()) {
        SectionTitle(stringResource(R.string.live_rules_skippedTitle))
        for (item in skipped.take(PREVIEW_ROWS)) {
            val what = listOfNotNull(dayName(dayOf(item.programme.start)) + ", " + clockText(item.programme.start), item.channelName, item.episode?.label).joinToString(sep)
            SheetText(stringResource(R.string.live_rules_skippedLine, what, stringResource(liveRuleSkipReasonRes(item.reason)!!)))
        }
    }
}

/** A danger link at the end of a change («Serienaufnahme beenden»), when the rule may be ended. */
@Composable
private fun EndLink(rule: LiveRule?, onEnd: ((LiveRule) -> Unit)?) {
    if (rule == null || onEnd == null || !rule.actions.delete) return
    Box(Modifier.padding(horizontal = gutter(), vertical = 6.dp)) {
        SlouchcatButton(stringResource(liveRuleEndTitleRes(rule.kind)), onClick = { onEnd(rule) }, kind = ButtonKind.Danger, small = true, leadingIcon = SlouchcatIcon.Trash, modifier = Modifier.testTag(LiveRuleSheetKeys.END))
    }
}

/**
 * LD-02 «Serie aufnehmen» / «Serienaufnahme ändern» (`14` 5.2; E-28-52 (a), E-28-53 (B)): from a
 * chosen programme («Ausgehend von …»), every programme with the same title on its channel or on
 * every channel the profile sees; whether episodes are told («Folgen werden erkannt» or «Folgen
 * nicht identifizierbar», one switch for the uncertain marks), «Behalten», the filters (closed
 * until opened: time window, weekdays, «nur Erstausstrahlungen», locked where no channel marks
 * reruns), pre- and post-roll, the retention, the preview of the server and its warnings. The
 * change has the danger link «Serienaufnahme beenden» ([onEnd], LD-06).
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SeriesSheet(ui: LiveSeriesUi, planner: LiveSeriesPlanner, onEnd: ((LiveRule) -> Unit)? = null) {
    val change = ui.rule
    val title = stringResource(if (change != null) R.string.live_rules_series_changeTitle else R.string.live_rules_series_title)
    val sep = stringResource(R.string.format_separator)
    var filtersOpen by rememberSaveable { mutableStateOf(ui.window != null || ui.weekdays.isNotEmpty() || ui.firstRunOnly) }
    SlouchcatSheet(title, onDismiss = planner::close) {
        SheetTitle(title)
        when (val target = ui.target) {
            is LiveSeriesTarget.Programme -> SheetText(stringResource(R.string.live_rules_series_from, target.programme.title, dayName(dayOf(target.programme.start)) + ", " + clockText(target.programme.start), target.channelName))
            is LiveSeriesTarget.Change -> SheetText(target.rule.name)
        }
        SheetText(stringResource(R.string.live_rules_series_sameTitle, ui.title))
        if (!ui.editable) Note(stringResource(R.string.live_rules_readOnly), modifier = Modifier.padding(horizontal = gutter()))
        val channelsLabel = stringResource(R.string.live_rules_series_channels)
        SectionTitle(channelsLabel)
        Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = channelsLabel }) {
            if (ui.oneChannelAllowed) {
                val own = ui.ownChannel
                Box(Modifier.testTag(LiveRuleSheetKeys.ONE_CHANNEL)) {
                    Choice(if (own != null) stringResource(R.string.live_rules_series_oneChannel, own) else stringResource(R.string.live_rules_series_oneChannelGone), selected = !ui.allChannels) { planner.setAllChannels(false) }
                }
            }
            Box(Modifier.testTag(LiveRuleSheetKeys.ALL_CHANNELS)) {
                Choice(stringResource(R.string.live_rules_series_allChannels), selected = ui.allChannels, detail = stringResource(R.string.live_rules_series_allChannelsHint)) { planner.setAllChannels(true) }
            }
        }
        if (ui.allChannels && ui.channels.isNotEmpty()) SheetText(stringResource(R.string.live_rules_series_found, ui.channels.joinToString(stringResource(R.string.format_listSeparator))))
        SectionTitle(stringResource(R.string.live_rules_series_episodes))
        SheetText(stringResource(if (ui.episodesDetectable) R.string.live_rules_series_episodesKnown else R.string.live_rules_series_episodesUnknown))
        if (ui.showUncertain) {
            CheckRow(stringResource(R.string.live_rules_series_uncertain), ui.uncertain, { planner.setUncertain(!ui.uncertain) }, Modifier.testTag(LiveRuleSheetKeys.UNCERTAIN), enabled = ui.editable)
        }
        RuleKeep(ui.keepLast, ui.drops, planner::setKeep)
        // The filters closed until opened (Marco's rule «zugeklappt»); open when one is set.
        val filters = stringResource(R.string.live_rules_series_filters)
        val summary = listOfNotNull(
            ui.weekdays.takeIf { it.isNotEmpty() }?.let { weekdaysText(it) },
            ui.window?.let { windowText(it) },
            stringResource(R.string.live_rules_firstRunOnly).takeIf { ui.firstRunOnly },
        ).joinToString(sep).ifEmpty { stringResource(R.string.live_rules_window_any) }
        Box(Modifier.testTag(LiveRuleSheetKeys.FILTERS)) {
            Choice(filters, selected = false, detail = summary + sep + foldState(filtersOpen)) { filtersOpen = !filtersOpen }
        }
        if (filtersOpen) {
            val windowLabel = stringResource(R.string.live_rules_window_label)
            SectionTitle(windowLabel)
            FlowRow(
                Modifier.fillMaxWidth().padding(horizontal = gutter()).selectableGroup().semantics { contentDescription = windowLabel },
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                SlouchcatChip(stringResource(R.string.live_rules_window_any), selected = ui.window == null, onClick = { planner.setWindow(null) }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveRuleSheetKeys.WINDOW_ANY).semantics { selected = ui.window == null })
                SlouchcatChip(stringResource(R.string.live_rules_window_between), selected = ui.window != null, onClick = { if (ui.window == null) planner.setWindow(LiveTimeWindow.SUGGESTED) }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveRuleSheetKeys.WINDOW_BETWEEN).semantics { selected = ui.window != null })
            }
            ui.window?.let { window -> WindowFields(window, planner) }
            SheetText(stringResource(R.string.live_rules_window_hint))
            WeekdayChips(ui.weekdays, planner::setWeekdays, stringResource(R.string.live_rules_weekdays_hint))
            CheckRow(
                stringResource(R.string.live_rules_firstRunOnlyLabel),
                ui.firstRunOnly,
                { planner.setFirstRunOnly(!ui.firstRunOnly) },
                Modifier.testTag(LiveRuleSheetKeys.FIRST_RUN),
                hint = stringResource(if (ui.firstRunDetectable) R.string.live_rules_firstRun_hint else R.string.live_rules_firstRun_locked),
                enabled = ui.editable && (ui.firstRunDetectable || ui.firstRunOnly),
            )
        }
        if (ui.editable) {
            val standard = if (change == null) ui.defaults else null
            RuleMinutes(stringResource(R.string.live_recordings_plan_pre), LIVE_PRE_MINUTES, ui.pre, standard?.preMinutes, LiveRuleSheetKeys::pre, planner::setPre)
            RuleMinutes(stringResource(R.string.live_recordings_plan_post), LIVE_POST_MINUTES, ui.post, standard?.postMinutes, LiveRuleSheetKeys::post, planner::setPost)
            RuleRetention(ui.shownRetention, planner::setRetention)
        }
        RulePreviewList(ui.preview, stringResource(R.string.live_rules_preview_empty_series))
        RuleWarnings(ui.warnings, Modifier.padding(horizontal = gutter()))
        if (!ui.windowValid) Note(stringResource(R.string.live_rules_window_invalid), warning = true, modifier = Modifier.padding(horizontal = gutter()))
        (ui.failure ?: ui.previewFailure)?.let { Note(ruleFailureText(it), warning = true, modifier = Modifier.padding(horizontal = gutter())) }
        EndLink(change, onEnd)
        SheetButtons(2) { m ->
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = planner::close, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRuleSheetKeys.CANCEL))
            if (ui.editable) {
                SlouchcatButton(stringResource(if (change != null) R.string.common_save else R.string.live_rules_series_submit), onClick = planner::save, busy = ui.busy, enabled = ui.windowValid, modifier = m.testTag(LiveRuleSheetKeys.SUBMIT))
            }
        }
    }
}

/** «Zwischen 20:00 und 22:30»: two times of day (the window may cross midnight). */
@Composable
private fun WindowFields(window: LiveTimeWindow, planner: LiveSeriesPlanner) {
    var from by rememberSaveable { mutableStateOf(window.from.toString()) }
    var to by rememberSaveable { mutableStateOf(window.to.toString()) }
    Row(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.Top) {
        SlouchcatTextField(
            value = from,
            onValueChange = {
                from = it
                parseTime(it)?.let { f -> planner.setWindow(LiveTimeWindow(f, window.to)) }
            },
            label = stringResource(R.string.live_rules_window_from),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            modifier = Modifier.weight(1f).testTag(LiveRuleSheetKeys.WINDOW_FROM),
        )
        SlouchcatTextField(
            value = to,
            onValueChange = {
                to = it
                parseTime(it)?.let { t -> planner.setWindow(LiveTimeWindow(window.from, t)) }
            },
            label = stringResource(R.string.live_rules_window_to),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            modifier = Modifier.weight(1f).testTag(LiveRuleSheetKeys.WINDOW_TO),
        )
    }
}

/** «Wiederholen» of LD-03 (`14` 5.3): einmal, täglich, Mo–Fr, an Wochentagen; [onOnce] `null` offers no «einmal» (a change of a rule). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun RepeatChips(chosen: LiveRepeat, onChoose: (LiveRepeat) -> Unit, offerOnce: Boolean = true) {
    val label = stringResource(R.string.live_rules_repeat_label)
    SectionTitle(label)
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = gutter()).selectableGroup().semantics { contentDescription = label },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        for (repeat in LiveRepeat.entries) {
            if (repeat == LiveRepeat.Once && !offerOnce) continue
            val text = stringResource(
                when (repeat) {
                    LiveRepeat.Once -> R.string.live_rules_repeat_once
                    LiveRepeat.Daily -> R.string.live_rules_repeat_daily
                    LiveRepeat.Workdays -> R.string.live_rules_repeat_workdays
                    LiveRepeat.Weekly -> R.string.live_rules_repeat_weekly
                },
            )
            SlouchcatChip(text, selected = repeat == chosen, onClick = { onChoose(repeat) }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveRuleSheetKeys.repeat(repeat)).semantics { selected = repeat == chosen })
        }
    }
}

/**
 * LD-03 «wiederkehrend» (`14` 5.3, `11` 3.5): «Wiederholen» (back to «einmal» with [onOnce]), the
 * channel, the beginning in local time and the duration in minutes («bis 21:25» or «endet am
 * Folgetag»), the name (empty takes «Sender 7, Mo–Fr 21:00»), pre- and post-roll (0 by default),
 * the retention and «Behalten»; it runs until the profile ends it, appointments come 14 days ahead,
 * the hour of the change to summer time starts at 03:00. A change has the danger link (LD-06).
 */
@Composable
fun RecurringSheet(
    ui: LiveRecurringUi,
    planner: LiveRecurringPlanner,
    channels: List<LiveChannel>,
    onChannelSearch: (String) -> Unit,
    onOnce: (() -> Unit)? = null,
    onEnd: ((LiveRule) -> Unit)? = null,
) {
    val change = ui.rule
    val title = stringResource(if (change != null) R.string.live_rules_recurring_changeTitle else R.string.live_recordings_manual_title)
    var picking by rememberSaveable { mutableStateOf(false) }
    var begin by rememberSaveable { mutableStateOf(ui.start?.toString().orEmpty()) }
    var minutes by rememberSaveable { mutableStateOf(ui.minutes?.toString().orEmpty()) }
    var name by rememberSaveable { mutableStateOf(ui.name.orEmpty()) }
    val channelName = channels.firstOrNull { it.id == ui.channelId }?.name ?: ui.channelName
    val start = ui.start
    val defaultName = if (channelName != null && start != null) stringResource(R.string.live_rules_recurring_defaultName, channelName, weekdaysText(ui.days), localTimeText(start)) else null
    LaunchedEffect(defaultName) { planner.setDefaultName(defaultName) }
    SlouchcatSheet(title, onDismiss = planner::close) {
        SheetTitle(title)
        if (change == null) SheetText(stringResource(R.string.live_rules_recurring_intro))
        if (!ui.editable) Note(stringResource(R.string.live_rules_readOnly), modifier = Modifier.padding(horizontal = gutter()))
        RepeatChips(ui.repeat, { repeat -> if (repeat == LiveRepeat.Once) onOnce?.invoke() else planner.setRepeat(repeat) }, offerOnce = change == null && onOnce != null)
        if (ui.repeat == LiveRepeat.Weekly) {
            WeekdayChips(ui.weekdays, planner::setWeekdays, null)
            if (ui.days.isEmpty()) SheetText(stringResource(R.string.live_rules_weekdays_none))
        }
        SectionTitle(stringResource(R.string.live_recordings_manual_channel))
        Box(Modifier.padding(horizontal = gutter())) {
            SlouchcatButton(
                channelName ?: stringResource(R.string.live_recordings_manual_chooseChannel),
                onClick = { picking = true },
                kind = ButtonKind.Secondary,
                enabled = ui.editable,
                trailingIcon = SlouchcatIcon.Down,
                modifier = Modifier.testTag(LiveRuleSheetKeys.CHANNEL),
            )
        }
        Row(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.Top) {
            SlouchcatTextField(
                value = begin,
                onValueChange = {
                    begin = it
                    planner.setStart(parseTime(it))
                },
                label = stringResource(R.string.live_recordings_manual_begin),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                modifier = Modifier.weight(1f).testTag(LiveRuleSheetKeys.BEGIN),
            )
            SlouchcatTextField(
                value = minutes,
                onValueChange = {
                    minutes = it.filter(Char::isDigit).take(MINUTE_DIGITS)
                    planner.setMinutes(minutes.toIntOrNull())
                },
                label = stringResource(R.string.live_rules_recurring_duration),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                modifier = Modifier.weight(1f).testTag(LiveRuleSheetKeys.DURATION),
            )
        }
        ui.end?.let { end -> SheetText(stringResource(if (end.nextDay) R.string.live_rules_recurring_untilNextDay else R.string.live_rules_recurring_until, localTimeText(end.time))) }
        if (minutes.isNotEmpty() && !ui.durationValid) Note(stringResource(R.string.live_rules_recurring_durationInvalid, LIVE_RECURRING_MAX_MINUTES.toString()), warning = true, modifier = Modifier.padding(horizontal = gutter()))
        Box(Modifier.padding(horizontal = gutter())) {
            SlouchcatTextField(
                value = name,
                onValueChange = {
                    name = it
                    planner.setName(it.ifBlank { null })
                },
                label = stringResource(R.string.live_recordings_manual_name),
                placeholder = defaultName,
                modifier = Modifier.fillMaxWidth().testTag(LiveRuleSheetKeys.NAME),
            )
        }
        if (ui.editable) {
            RuleMinutes(stringResource(R.string.live_recordings_plan_pre), LIVE_PRE_MINUTES, ui.pre, null, LiveRuleSheetKeys::pre) { planner.setPre(it ?: 0) }
            RuleMinutes(stringResource(R.string.live_recordings_plan_post), LIVE_POST_MINUTES, ui.post, null, LiveRuleSheetKeys::post) { planner.setPost(it ?: 0) }
            RuleRetention(ui.retention, planner::setRetention)
        }
        RuleKeep(ui.keepLast, ui.drops, planner::setKeep)
        SheetText(stringResource(R.string.live_rules_recurring_untilEnded))
        SheetText(stringResource(R.string.live_rules_recurring_dst))
        RulePreviewList(ui.preview, stringResource(R.string.live_rules_preview_empty_recurring))
        RuleWarnings(ui.warnings, Modifier.padding(horizontal = gutter()))
        if (!ui.complete) SheetText(stringResource(R.string.live_rules_recurring_incomplete))
        (ui.failure ?: ui.previewFailure)?.let { Note(ruleFailureText(it), warning = true, modifier = Modifier.padding(horizontal = gutter())) }
        EndLink(change, onEnd)
        SheetButtons(2) { m ->
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = planner::close, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRuleSheetKeys.CANCEL))
            if (ui.editable) {
                SlouchcatButton(stringResource(if (change != null) R.string.common_save else R.string.live_recordings_plan_submit), onClick = planner::save, busy = ui.busy, enabled = ui.complete, modifier = m.testTag(LiveRuleSheetKeys.SUBMIT))
            }
        }
    }
    if (picking) {
        RuleChannelSheet(channels, onSearch = onChannelSearch, onPick = { channel ->
            picking = false
            planner.setChannel(channel.id, channel.name)
        }, onClose = { picking = false })
    }
}

/** The channels LD-03 offers, with a search (number or name). */
@Composable
private fun RuleChannelSheet(channels: List<LiveChannel>, onSearch: (String) -> Unit, onPick: (LiveChannel) -> Unit, onClose: () -> Unit) {
    var text by rememberSaveable { mutableStateOf("") }
    val title = stringResource(R.string.live_recordings_manual_channel)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        Box(Modifier.padding(horizontal = gutter())) {
            SlouchcatTextField(value = text, onValueChange = {
                text = it
                onSearch(it)
            }, label = stringResource(R.string.live_recordings_manual_channelSearch), modifier = Modifier.fillMaxWidth())
        }
        Column(Modifier.fillMaxWidth().selectableGroup()) {
            for (channel in channels) {
                Box(Modifier.testTag(LiveRuleSheetKeys.channel(channel.id))) {
                    Choice(channelTitle(channel), selected = false) { onPick(channel) }
                }
            }
        }
        SheetButtons(1) { m -> SlouchcatButton(stringResource(R.string.common_close), onClick = onClose, kind = ButtonKind.Ghost, modifier = m) }
    }
}

/**
 * LD-06 of the rules (`14` 5.6, Z-7, Z-8): «Serienaufnahme ‹…› beenden?» with the appointments
 * that go and «Deine 6 Aufnahmen: behalten / auch löschen (31,4 GB)»; an appointment of a rule
 * «Aufnahme ‹…› am … nicht machen?» with «Nur diesen Termin auslassen» (it does not come back) or
 * «Ganze Serienaufnahme ‹…› beenden»; «Gedächtnis leeren?» of a series (`11` 2.4). The harmless
 * button comes first.
 */
@Composable
fun RuleQuestionSheet(q: LiveRuleQuestion, dialogs: LiveRuleDialogs) {
    val kind = q.kind
    val heading = stringResource(
        when (q.ask) {
            LiveRuleAsk.End -> liveRuleEndTitleRes(kind)
            LiveRuleAsk.Appointment -> R.string.live_recordings_delete_titleAppointment
            LiveRuleAsk.Episodes -> R.string.live_rules_episodes_title
        },
    )
    SlouchcatSheet(heading, onDismiss = dialogs::close) {
        SheetTitle(heading)
        when (q.ask) {
            LiveRuleAsk.Episodes -> {
                SheetText(stringResource(R.string.live_rules_episodes_question, q.title))
                SheetText(stringResource(R.string.live_rules_episodes_kept))
            }
            LiveRuleAsk.End -> SheetText(stringResource(liveRuleEndQuestionRes(kind), q.title))
            LiveRuleAsk.Appointment -> {
                val row = q.row
                if (row != null) SheetText(stringResource(R.string.live_recordings_delete_appointment, row.title, dateText(row.start) + ", " + clockText(row.start)))
                val what = stringResource(R.string.live_rules_skip_what)
                SectionTitle(what)
                Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = what }) {
                    Box(Modifier.testTag(LiveRuleSheetKeys.SKIP_ONE)) { Choice(stringResource(R.string.live_rules_skip_one), selected = !q.whole) { dialogs.setWhole(false) } }
                    Box(Modifier.testTag(LiveRuleSheetKeys.SKIP_WHOLE)) { Choice(stringResource(liveRuleSkipWholeRes(kind), q.title), selected = q.whole) { dialogs.setWhole(true) } }
                }
            }
        }
        if (q.ending) {
            val rule = q.rule
            if (rule != null) {
                if (rule.counts.scheduled > 0) SheetText(pluralCount(R.plurals.live_rules_end_appointments, rule.counts.scheduled))
                if (q.asksRecordings) {
                    val mine = pluralCount(R.plurals.live_rules_end_recordings, rule.counts.recordings)
                    SectionTitle(mine)
                    Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = mine }) {
                        Box(Modifier.testTag(LiveRuleSheetKeys.KEEP_RECORDINGS)) { Choice(stringResource(R.string.live_rules_end_keep), selected = q.recordings == LiveRuleEnd.Keep) { dialogs.setRecordings(LiveRuleEnd.Keep) } }
                        Box(Modifier.testTag(LiveRuleSheetKeys.DELETE_RECORDINGS)) {
                            Choice(stringResource(R.string.live_rules_end_delete, fileSize(rule.counts.bytes)), selected = q.recordings == LiveRuleEnd.Delete) { dialogs.setRecordings(LiveRuleEnd.Delete) }
                        }
                    }
                }
            } else if (q.loading) {
                SheetText(stringResource(R.string.app_state_loading))
            }
        }
        q.failure?.let { Note(ruleFailureText(it), warning = true, modifier = Modifier.padding(horizontal = gutter())) }
        SheetButtons(2) { m ->
            val keep = if (q.ask == LiveRuleAsk.Episodes) R.string.common_cancel else R.string.live_recordings_delete_keep
            SlouchcatButton(stringResource(keep), onClick = dialogs::close, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRuleSheetKeys.CANCEL))
            val confirm = when {
                q.ask == LiveRuleAsk.Episodes -> R.string.live_rules_episodes_confirm
                q.ending -> R.string.live_rules_end_confirm
                else -> R.string.live_recordings_delete_notRecord
            }
            SlouchcatButton(stringResource(confirm), onClick = dialogs::confirm, kind = ButtonKind.Danger, busy = q.busy, enabled = q.canConfirm, modifier = m.testTag(LiveRuleSheetKeys.SUBMIT))
        }
    }
}

/** The link of LD-01 to LD-02 (Z-27): «Stattdessen die Serie aufnehmen» or «Stattdessen jede Ausstrahlung dieses Titels aufnehmen». */
@Composable
fun SeriesLinkButton(link: LiveSeriesLink, onClick: () -> Unit) {
    Box(Modifier.padding(horizontal = gutter(), vertical = 4.dp)) {
        SlouchcatButton(
            stringResource(if (link == LiveSeriesLink.Series) R.string.live_recordings_plan_insteadSeries else R.string.live_recordings_plan_insteadTitle),
            onClick = onClick,
            kind = ButtonKind.Ghost,
            small = true,
            modifier = Modifier.testTag(LiveRuleKeys.SERIES_LINK),
        )
    }
}

/** The first appointments of a preview that LD-02 and LD-03 name; the rest is «und 3 weitere». */
private const val PREVIEW_ROWS = 5

/** At most this many digits of the duration («720»). */
private const val MINUTE_DIGITS = 3

/**
 * LD-11 «Aufbewahrung ändern» of a recording of a rule with «Behalte die letzten N» (`14` 5.11, Z-12):
 * the switch «Diese Folge immer behalten (zählt nicht zu den 10)», then «Aufbewahren»; while the
 * switch is on, the days rest (they are not offered). [onSave] gets the choices ([LiveRetentionUi.keep]).
 */
@Composable
fun KeepRetentionSheet(start: LiveRetentionUi, onSave: (LiveRetentionUi) -> Unit, onClose: () -> Unit) {
    var always by rememberSaveable { mutableStateOf(start.always) }
    var days by rememberSaveable { mutableStateOf(start.days) }
    val ui = start.copy(always = always, days = days)
    val title = stringResource(R.string.live_recordings_retention_title)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        val n = ui.keepLast ?: 0
        CheckRow(pluralCount(R.plurals.live_recordings_retention_keepAlways, n), always, { always = !always }, Modifier.testTag(LiveRuleSheetKeys.KEEP_ALWAYS))
        if (!ui.daysLocked) {
            RuleRetention(days) { days = it }
            SheetText(stringResource(R.string.live_recordings_retention_fromEnd))
            SheetText(stringResource(R.string.live_recordings_retention_auto))
        }
        SheetButtons(2) { m ->
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = onClose, kind = ButtonKind.Ghost, modifier = m.testTag(LiveRuleSheetKeys.CANCEL))
            SlouchcatButton(stringResource(R.string.common_save), onClick = { onSave(ui) }, modifier = m.testTag(LiveRuleSheetKeys.SUBMIT))
        }
    }
}
