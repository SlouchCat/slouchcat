package com.slouchcat.app.tv.live

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.semantics.disabled
import com.slouchcat.app.tv.ui.TvIcon
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.slouchcat.app.tv.TvGraph
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.shell.TvNavigator
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.TvActions
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDialog
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvSwitch
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRulePreview
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.browse.live.LIVE_POST_MINUTES
import com.slouchcat.core.browse.live.LIVE_PRE_MINUTES
import com.slouchcat.core.browse.live.LIVE_RECURRING_MAX_MINUTES
import com.slouchcat.core.browse.live.LIVE_RETENTION_CHOICES
import com.slouchcat.core.browse.live.LiveManualTimes
import com.slouchcat.core.browse.live.LiveRecordingPlanner
import com.slouchcat.core.browse.live.LiveRecurringPlanner
import com.slouchcat.core.browse.live.LiveRecurringUi
import com.slouchcat.core.browse.live.LiveRepeat
import com.slouchcat.core.browse.live.LiveRetentionDialog
import com.slouchcat.core.browse.live.LiveRetentionUi
import com.slouchcat.core.browse.live.LiveRuleAsk
import com.slouchcat.core.browse.live.LiveRuleDialogs
import com.slouchcat.core.browse.live.LiveRuleFailure
import com.slouchcat.core.browse.live.LiveRuleMessage
import com.slouchcat.core.browse.live.LiveRuleQuestion
import com.slouchcat.core.browse.live.LiveSeriesPlanner
import com.slouchcat.core.browse.live.LiveSeriesTarget
import com.slouchcat.core.browse.live.LiveSeriesUi
import com.slouchcat.core.browse.live.LiveTimeWindow
import com.slouchcat.core.browse.live.liveKeepChoices
import com.slouchcat.core.browse.live.liveRuleChangedRes
import com.slouchcat.core.browse.live.liveRuleEndQuestionRes
import com.slouchcat.core.browse.live.liveRuleEndTitleRes
import com.slouchcat.core.browse.live.liveRuleEndedDeletedRes
import com.slouchcat.core.browse.live.liveRuleEndedRes
import com.slouchcat.core.browse.live.liveRuleFailureRes
import com.slouchcat.core.browse.live.liveRuleSavedRes
import com.slouchcat.core.browse.live.liveRuleSkipWholeRes
import com.slouchcat.core.browse.live.liveRuleWarningRes
import com.slouchcat.core.browse.live.running
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveRuleEnd
import com.slouchcat.core.media.data.LiveRuleRepository
import com.slouchcat.core.media.data.all
import com.slouchcat.core.session.SessionManager
import com.slouchcat.core.strings.R
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.receiveAsFlow
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId

/*
 * The dialogs of the series and recurring recordings on the TV (concept 28 stage 6, `14` 5.2, 5.3,
 * 5.6; mockup `tv/js/pages-3.js` LD-02, LD-03, LD-06): `TvDialog`s whose fields are rows with their
 * value (←/→ or OK step, as in stage 5), switches and the weekdays as a row of toggles. The core's
 * planners ask the server for a preview after each choice; what it says (appointments, skipped
 * airings, warnings, recordings a smaller N deletes) shows below the fields. Nothing is decided
 * here (rule 12). A held OK confirms nothing: only a press that began in the dialog counts ([FreshOk]).
 */

/**
 * Only a press of OK or Enter that began in the dialog counts (stage 4 seam «gehaltene Taste»):
 * its repeats (`repeatCount > 0`) and the release of a press that began before the dialog opened
 * do nothing. A TV surface clicks on the release, so a key held from the page behind would
 * otherwise confirm the question it opened.
 */
internal class FreshOk {
    private var pressed = false

    fun swallow(event: KeyEvent): Boolean {
        if (event.key != Key.DirectionCenter && event.key != Key.Enter && event.key != Key.NumPadEnter) return false
        return when {
            event.type == KeyEventType.KeyDown && event.nativeKeyEvent.repeatCount == 0 -> {
                pressed = true
                false
            }
            event.type == KeyEventType.KeyDown -> true
            else -> {
                val fresh = pressed
                pressed = false
                !fresh
            }
        }
    }
}

/**
 * The planners of the rules for a page whose own model has none (LS-06 «Serie aufnehmen», LS-08
 * «Neue Aufnahme» with «Wiederholen»): LD-02, LD-03 «wiederkehrend» and LD-06 with their messages.
 */
class LiveRulePlannerViewModel(session: SessionManager, rules: LiveRuleRepository, recordings: LiveRecordingRepository) : ViewModel() {
    private val _messages = Channel<LiveRuleMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRuleMessage> = _messages.receiveAsFlow()
    private val saved = Channel<Unit>(Channel.CONFLATED)

    /** Something was saved or ended: the page reads again. */
    val changes: Flow<Unit> = saved.receiveAsFlow()

    private fun say(message: LiveRuleMessage) {
        _messages.trySend(message)
    }

    val series = LiveSeriesPlanner(viewModelScope, session, rules, recordings, ::say) { saved.trySend(Unit) }
    val recurring = LiveRecurringPlanner(viewModelScope, session, rules, ::say) { saved.trySend(Unit) }
    val dialogs = LiveRuleDialogs(viewModelScope, session, rules, ::say) { saved.trySend(Unit) }
}

/** The messages of the rules as toasts; a replaced PIN leads to the profile picker. */
@Composable
internal fun RuleMessages(messages: Flow<LiveRuleMessage>, graph: TvGraph, navigator: TvNavigator) {
    val resources = LocalResources.current
    LaunchedEffect(messages) {
        messages.collect { message ->
            when (message) {
                is LiveRuleMessage.Saved -> graph.toasts.show(liveRuleSavedRes(message.kind, message.existed), message.title)
                is LiveRuleMessage.Changed -> graph.toasts.show(liveRuleChangedRes(message.kind), message.title)
                is LiveRuleMessage.Ended -> if (message.deleted > 0) {
                    graph.toasts.show(resources.getQuantityString(liveRuleEndedDeletedRes(message.kind), message.deleted, message.deleted.toString(), message.title))
                } else {
                    graph.toasts.show(liveRuleEndedRes(message.kind), message.title)
                }
                LiveRuleMessage.Skipped -> graph.toasts.show(R.string.live_rules_skip_done)
                is LiveRuleMessage.EpisodesCleared -> graph.toasts.show(R.string.live_rules_episodes_done, message.title)
                is LiveRuleMessage.Failed -> graph.toasts.show(ruleFailureRes(message.failure))
                LiveRuleMessage.ProfileRequired -> {
                    graph.toasts.show(R.string.live_errors_profileRequired)
                    navigator.toProfiles()
                }
            }
        }
    }
}

/** The sentence of a refusal of a rule; the general one where the core has none. */
internal fun ruleFailureRes(failure: LiveRuleFailure): Int =
    liveRuleFailureRes(failure) ?: if (failure == LiveRuleFailure.Offline) R.string.app_state_offline else R.string.live_errors_failed

/** LD-02 of [planner] while it is open; «Serienaufnahme beenden» of a series being changed calls [onEnd] with it. */
@Composable
internal fun SeriesHost(planner: LiveSeriesPlanner, onEnd: (LiveRule) -> Unit) {
    val ui by planner.ui.collectAsStateWithLifecycle()
    val open = ui ?: return
    SeriesDialog(
        open,
        object : SeriesDialogEvents {
            override fun onAllChannels(all: Boolean) = planner.setAllChannels(all)
            override fun onUncertain(on: Boolean) = planner.setUncertain(on)
            override fun onKeep(count: Int?) = planner.setKeep(count)
            override fun onPre(minutes: Int?) = planner.setPre(minutes)
            override fun onPost(minutes: Int?) = planner.setPost(minutes)
            override fun onRetention(choice: LiveRetentionSuggestion) = planner.setRetention(choice)
            override fun onWindow(window: LiveTimeWindow?) = planner.setWindow(window)
            override fun onWeekdays(days: Set<Int>) = planner.setWeekdays(days)
            override fun onFirstRunOnly(on: Boolean) = planner.setFirstRunOnly(on)
            override fun onSave() = planner.save()
            override fun onClose() = planner.close()
            override fun onEnd() {
                val rule = open.rule ?: return
                planner.close()
                onEnd(rule)
            }
        },
    )
}

/**
 * LD-03 «wiederkehrend» of [planner] while it is open, the channels from [live]. «Wiederholen:
 * einmal» goes back to LD-03 «einmal» of [manual] with the channel, the start today and the
 * duration; «Wiederkehrende Aufnahme beenden» of a rule being changed calls [onEnd].
 */
@Composable
internal fun RecurringHost(planner: LiveRecurringPlanner, graph: TvGraph, live: LiveRepository, manual: LiveRecordingPlanner?, onEnd: (LiveRule) -> Unit, zone: ZoneId = ZoneId.systemDefault()) {
    val ui by planner.ui.collectAsStateWithLifecycle()
    val open = ui ?: return
    val channels by produceState(emptyList<LiveChannel>()) {
        val server = graph.session.server ?: return@produceState
        value = (live.all(server, LiveQuery()) as? ApiResult.Ok)?.value.orEmpty()
    }
    val defaultName = recurringDefaultName(open)
    LaunchedEffect(defaultName) { planner.setDefaultName(defaultName) }
    // A new one starts on the next quarter hour for an hour when the way here brought no times.
    LaunchedEffect(Unit) {
        if (open.rule == null && open.start == null) planner.setStart(nextQuarter(System.currentTimeMillis(), zone))
        if (open.rule == null && open.minutes == null) planner.setMinutes(DEFAULT_MINUTES)
    }
    RecurringDialog(
        open,
        channels,
        object : RecurringDialogEvents {
            override fun onChannel(channel: LiveChannel) = planner.setChannel(channel.id, channel.name)
            override fun onRepeat(repeat: LiveRepeat) {
                if (repeat != LiveRepeat.Once) {
                    planner.setRepeat(repeat)
                    return
                }
                if (manual == null || open.rule != null) return
                planner.close()
                val start = open.start
                if (start == null) {
                    manual.manual(open.channelId)
                } else {
                    val times = LiveManualTimes.of(LocalDate.now(zone), start, start.plusMinutes((open.minutes ?: DEFAULT_MINUTES).toLong()), zone)
                    manual.manual(open.channelId, times.start, times.end)
                }
                open.name?.let { name -> manual.ui.value?.let { manual.setManual(it.channelId, it.start, it.end, name) } }
            }
            override fun onWeekdays(days: Set<Int>) = planner.setWeekdays(days)
            override fun onStart(start: LocalTime) = planner.setStart(start)
            override fun onMinutes(minutes: Int) = planner.setMinutes(minutes)
            override fun onPre(minutes: Int) = planner.setPre(minutes)
            override fun onPost(minutes: Int) = planner.setPost(minutes)
            override fun onName(name: String?) = planner.setName(name)
            override fun onKeep(count: Int?) = planner.setKeep(count)
            override fun onRetention(choice: LiveRetentionSuggestion) = planner.setRetention(choice)
            override fun onSave() = planner.save()
            override fun onClose() = planner.close()
            override fun onEnd() {
                val rule = open.rule ?: return
                planner.close()
                onEnd(rule)
            }
        },
        canOnce = manual != null && open.rule == null,
    )
}

/** LD-06 of the rules of [dialogs] while one is open. */
@Composable
internal fun RuleQuestionHost(dialogs: LiveRuleDialogs) {
    val question by dialogs.question.collectAsStateWithLifecycle()
    val open = question ?: return
    RuleQuestionDialog(
        open,
        object : RuleQuestionEvents {
            override fun onWhole(whole: Boolean) = dialogs.setWhole(whole)
            override fun onRecordings(choice: LiveRuleEnd) = dialogs.setRecordings(choice)
            override fun onConfirm() = dialogs.confirm()
            override fun onDismiss() = dialogs.close()
        },
    )
}

/** «Testsender 1, Mo–Fr 21:00» of LD-03 (`14` 5.3); `null` without a channel or a start. */
@Composable
private fun recurringDefaultName(ui: LiveRecurringUi): String? {
    val channel = ui.channelName ?: return null
    val start = ui.start ?: return null
    return stringResource(R.string.live_rules_recurring_defaultName, channel, weekdaysText(ui.days), localClock(start))
}

/** The next quarter hour after [now] with half an hour to go (the mockup's start of LD-03). */
private fun nextQuarter(now: Long, zone: ZoneId): LocalTime {
    val t = Instant.ofEpochMilli(now + HALF_HOUR_MS).atZone(zone).toLocalTime()
    val minutes = ((t.hour * 60 + t.minute + 14) / 15 * 15) % (24 * 60)
    return LocalTime.of(minutes / 60, minutes % 60)
}

// ---- LD-02 «Serienaufnahme» ----

/** What LD-02 can be asked to do (the core's [LiveSeriesPlanner]). */
interface SeriesDialogEvents {
    fun onAllChannels(all: Boolean)
    fun onUncertain(on: Boolean)
    fun onKeep(count: Int?)
    fun onPre(minutes: Int?)
    fun onPost(minutes: Int?)
    fun onRetention(choice: LiveRetentionSuggestion)
    fun onWindow(window: LiveTimeWindow?)
    fun onWeekdays(days: Set<Int>)
    fun onFirstRunOnly(on: Boolean)
    fun onSave()
    fun onClose()

    /** «Serienaufnahme beenden» of a series being changed: LD-06. */
    fun onEnd()
}

/**
 * LD-02 «Serie aufnehmen» or «Serienaufnahme ändern» on the TV (`14` 5.2; mockup LD-02): the
 * series with «Slouchcat nimmt jede Sendung mit dem Titel ‹…› auf.», then Sender (only this one or
 * all you can see, with the channels found), Folgen («werden erkannt» or «nicht identifizierbar»,
 * the switch «Auch unsichere Folgenangaben nutzen» where it matters), Behalten, Vorlauf, Nachlauf,
 * Aufbewahren, «Nur Erstausstrahlungen» (locked with its sentence where no channel marks reruns),
 * Zeitfenster, Wochentage; below «Demnächst» from the server's preview. Buttons «Abbrechen», «Serie
 * aufnehmen» or «Speichern», when changing «Serienaufnahme beenden»; the focus starts on the first
 * field, Back closes.
 */
@Composable
fun SeriesDialog(ui: LiveSeriesUi, events: SeriesDialogEvents) {
    val freshOk = remember { FreshOk() }
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    val rule = ui.rule
    val planning = ui.target is LiveSeriesTarget.Programme
    val sep = stringResource(R.string.format_separator)
    TvDialog(stringResource(if (rule != null) R.string.live_rules_series_changeTitle else R.string.live_rules_series_title), onDismiss = events::onClose, initialFocus = first, modifier = Modifier.onPreviewKeyEvent(freshOk::swallow)) {
        val target = ui.target
        if (target is LiveSeriesTarget.Programme) {
            Text(stringResource(R.string.live_rules_series_from, fullTitle(target.programme.title, target.programme.subtitle), programmeWhen(target.programme), target.channelName), style = TvType.body, color = c.tx2)
        }
        Text(stringResource(R.string.live_rules_series_sameTitle, ui.title), style = TvType.bodyStrong, color = c.tx, modifier = Modifier.padding(top = TvDimens.xs))
        if (!ui.editable) TvNote(stringResource(R.string.live_rules_readOnly), small = true, icon = SlouchcatIcon.Info.vector, modifier = Modifier.padding(top = TvDimens.m))
        Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
            var focusSet = false
            fun Modifier.firstField(): Modifier = if (!focusSet) {
                focusSet = true
                focusRequester(first)
            } else {
                this
            }
            if (ui.editable) {
                val channel = ui.ownChannel
                val found = ui.channels
                ChoiceField(
                    stringResource(R.string.live_rules_series_channels),
                    if (ui.oneChannelAllowed) listOf(false, true) else listOf(true),
                    ui.allChannels,
                    text = { all ->
                        when {
                            all -> stringResource(R.string.live_rules_series_allChannels)
                            channel != null -> stringResource(R.string.live_rules_series_oneChannel, channel)
                            else -> stringResource(R.string.live_rules_series_oneChannelGone)
                        }
                    },
                    onChange = events::onAllChannels,
                    modifier = Modifier.firstField().testTag(RuleKeys.CHANNELS),
                    hint = if (ui.allChannels) {
                        listOfNotNull(stringResource(R.string.live_rules_series_allChannelsHint), found.takeIf { it.isNotEmpty() }?.let { stringResource(R.string.live_rules_series_found, it.joinToString(stringResource(R.string.format_listSeparator))) }).joinToString(" ")
                    } else {
                        null
                    },
                )
            }
            TvNote(
                stringResource(if (ui.episodesDetectable) R.string.live_rules_series_episodesKnown else R.string.live_rules_series_episodesUnknown),
                small = true,
                icon = SlouchcatIcon.Info.vector,
            )
            if (ui.editable) {
                if (ui.showUncertain) {
                    TvSwitch(stringResource(R.string.live_rules_series_uncertain), ui.uncertain, events::onUncertain, Modifier.firstField().testTag(RuleKeys.UNCERTAIN))
                }
                KeepField(ui.keepLast, events::onKeep, Modifier.firstField())
                PaddingField(stringResource(R.string.live_recordings_plan_pre), LIVE_PRE_MINUTES, ui.pre, planning, ui.defaults?.preMinutes, events::onPre, Modifier.firstField().testTag(RecordingDialogKeys.PRE))
                PaddingField(stringResource(R.string.live_recordings_plan_post), LIVE_POST_MINUTES, ui.post, planning, ui.defaults?.postMinutes, events::onPost, Modifier.firstField().testTag(RecordingDialogKeys.POST))
                ChoiceField(
                    stringResource(R.string.live_recordings_retention_label),
                    LIVE_RETENTION_CHOICES,
                    ui.shownRetention,
                    text = { retentionChoice(it) },
                    onChange = events::onRetention,
                    modifier = Modifier.firstField().testTag(RecordingDialogKeys.RETENTION),
                    hint = stringResource(R.string.live_recordings_retention_fromEnd),
                )
                if (ui.firstRunDetectable) {
                    TvSwitch(stringResource(R.string.live_rules_firstRunOnlyLabel), ui.firstRunOnly, events::onFirstRunOnly, Modifier.firstField().testTag(RuleKeys.FIRST_RUN))
                    Text(stringResource(R.string.live_rules_firstRun_hint), style = TvType.small, color = c.tx2)
                } else {
                    // Locked (Z-13): no channel of the series marks reruns. It looks like the switch, dimmed,
                    // with a lock and the sentence why; a screen reader hears it as a disabled switch (review N6).
                    LockedSwitch(stringResource(R.string.live_rules_firstRunOnlyLabel), stringResource(R.string.live_rules_firstRun_locked), Modifier.testTag(RuleKeys.FIRST_RUN_LOCKED))
                }
                WindowFields(ui.window, events::onWindow)
                if (!ui.windowValid) TvNote(stringResource(R.string.live_rules_window_invalid), tone = NoteTone.Warn, small = true)
                WeekdayField(ui.weekdays, events::onWeekdays, hint = stringResource(R.string.live_rules_weekdays_hint))
            }
        }
        RulePreviewText(ui.preview, LiveRuleKind.SERIES, ui.previewFailure, sep)
        for (warning in ui.warnings) RuleWarning(warning)
        if (ui.drops > 0) TvNote(pluralCount(R.plurals.live_rules_keep_drops, ui.drops), tone = NoteTone.Warn, small = true, modifier = Modifier.padding(top = TvDimens.s))
        ui.failure?.let { TvNote(stringResource(ruleFailureRes(it)), tone = NoteTone.Bad, small = true, modifier = Modifier.padding(top = TvDimens.s)) }
        // Three buttons do not fit side by side in the dialog: one below the other (review of stage 5, NEU-1).
        TvActions(vertical = rule != null) {
            TvButton(stringResource(R.string.common_cancel), onClick = events::onClose, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.CANCEL))
            if (ui.editable) {
                TvButton(
                    stringResource(if (rule != null) R.string.common_save else R.string.live_rules_series_submit),
                    onClick = events::onSave,
                    icon = RuleIcons.RecordSeries,
                    kind = TvButtonKind.Primary,
                    enabled = !ui.busy && ui.windowValid,
                    modifier = Modifier.testTag(RecordingDialogKeys.SAVE),
                )
            }
            if (rule != null && rule.actions.delete) {
                TvButton(stringResource(R.string.live_rules_series_end), onClick = events::onEnd, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RuleKeys.END_RULE))
            }
        }
    }
}

/** «Behalten»: «alle Folgen» or «die letzten 10», with the sentence when a number is chosen (`11` 8.2). */
@Composable
private fun KeepField(value: Int?, onChange: (Int?) -> Unit, modifier: Modifier) {
    val options: List<Int?> = listOf<Int?>(null) + liveKeepChoices(value)
    ChoiceField(
        stringResource(R.string.live_rules_keep_label),
        options,
        value,
        text = { n -> if (n == null) stringResource(R.string.live_rules_keep_allEpisodes) else pluralCount(R.plurals.live_rules_keep_last, n) },
        onChange = onChange,
        modifier = modifier.testTag(RuleKeys.KEEP),
        hint = if (value != null) stringResource(R.string.live_rules_keep_hint) else null,
    )
}

/** «Zeitfenster»: «jederzeit» or «nur zu bestimmten Zeiten» with «Zwischen» and «und» in quarter hours (over midnight too). */
@Composable
private fun WindowFields(window: LiveTimeWindow?, onChange: (LiveTimeWindow?) -> Unit) {
    ChoiceField(
        stringResource(R.string.live_rules_window_label),
        listOf(false, true),
        window != null,
        text = { on -> stringResource(if (on) R.string.live_rules_window_between else R.string.live_rules_window_any) },
        onChange = { on -> onChange(if (on) window ?: LiveTimeWindow.SUGGESTED else null) },
        modifier = Modifier.testTag(RuleKeys.WINDOW),
        hint = stringResource(R.string.live_rules_window_hint),
    )
    if (window != null) {
        TimeField(stringResource(R.string.live_rules_window_from), window.from, { onChange(window.copy(from = it)) }, Modifier.testTag(RuleKeys.WINDOW_FROM))
        TimeField(stringResource(R.string.live_rules_window_to), window.to, { onChange(window.copy(to = it)) }, Modifier.testTag(RuleKeys.WINDOW_TO))
    }
}

/** A time of day in quarter hours (with [value] when it is none). */
@Composable
private fun TimeField(label: String, value: LocalTime, onChange: (LocalTime) -> Unit, modifier: Modifier, hint: String? = null, compact: Boolean = false) {
    val quarters = remember { (0 until QUARTERS).map { LocalTime.of(it / 4, (it % 4) * 15) } }
    ChoiceField(label, if (value in quarters) quarters else (quarters + value).sorted(), value, text = { localClock(it) }, onChange = onChange, modifier = modifier, hint = hint, compact = compact)
}

/** A field that rests here: [label] and [value] dimmed with a lock, [why] below; not focusable, disabled for a screen reader. */
@Composable
private fun LockedField(label: String, value: String, why: String, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Column(modifier.semantics(mergeDescendants = true) { disabled() }, verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Row(
            Modifier
                .fillMaxWidth()
                .border(BorderStroke(TvDimens.borderThin, c.line), RoundedCornerShape(TvDimens.radiusMenuItem))
                .alpha(TvMotion.disabled)
                .padding(horizontal = TvDimens.l, vertical = TvDimens.m),
            horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TvIcon(SlouchcatIcon.Lock, TvDimens.Button.Icon, tint = c.tx2)
            Text(label, style = TvType.body, color = c.tx2, modifier = Modifier.weight(1f))
            Text(value, style = TvType.largeStrong, color = c.tx2, maxLines = 1)
        }
        Text(why, style = TvType.small, color = c.tx2)
    }
}

/** A switch that cannot change here: dimmed, off, with a lock, and [why] below; not focusable. */
@Composable
private fun LockedSwitch(text: String, why: String, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusField)
    Column(
        modifier.semantics(mergeDescendants = true) {
            role = Role.Switch
            toggleableState = ToggleableState(false)
            disabled()
        },
        verticalArrangement = Arrangement.spacedBy(TvDimens.xs),
    ) {
        Row(
            Modifier
                .widthIn(max = TvDimens.Note.Max)
                .fillMaxWidth()
                .heightIn(min = TvDimens.Switch.Height)
                .border(BorderStroke(TvDimens.borderThin, c.line), shape)
                .alpha(TvMotion.disabled)
                .padding(horizontal = TvDimens.Switch.Pad, vertical = TvDimens.s),
            horizontalArrangement = Arrangement.spacedBy(TvDimens.Switch.Pad),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TvIcon(SlouchcatIcon.Lock, TvDimens.Button.Icon, tint = c.tx2)
            Text(text, style = TvType.body, color = c.tx2, modifier = Modifier.weight(1f))
            Box(
                Modifier
                    .size(TvDimens.Switch.TrackWidth, TvDimens.Switch.TrackHeight)
                    .border(BorderStroke(TvDimens.borderThick, c.ctl), RoundedCornerShape(TvDimens.Switch.TrackHeight / 2)),
            )
        }
        Text(why, style = TvType.small, color = c.tx2)
    }
}

/**
 * «Wochentage» (`14` 6.9 `WeekdayPicker` on the TV): seven toggles Mo to So in a row, OK switches
 * one; none chosen is every day (LD-02) or «Wähle mindestens einen Tag.» (LD-03).
 */
@Composable
private fun WeekdayField(days: Set<Int>, onChange: (Set<Int>) -> Unit, hint: String?) {
    val c = SlouchcatTheme.colors
    val label = stringResource(R.string.live_rules_weekdays_label)
    Column(verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Text(label, style = TvType.body, color = c.tx)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(TvDimens.s), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
            for (day in 1..7) {
                val on = day in days
                val name = weekdayShort(day)
                val shape = RoundedCornerShape(TvDimens.radiusMenuItem)
                Surface(
                    onClick = { onChange(if (on) days - day else days + day) },
                    modifier = Modifier
                        .widthIn(min = TvDimens.Menu.IconBox)
                        .heightIn(min = TvDimens.Menu.IconBox)
                        .testTag(RuleKeys.weekday(day))
                        .semantics(mergeDescendants = true) {
                            role = Role.Checkbox
                            toggleableState = ToggleableState(on)
                            contentDescription = "$label: $name"
                        },
                    shape = ClickableSurfaceDefaults.shape(shape = shape),
                    colors = ClickableSurfaceDefaults.colors(
                        containerColor = if (on) c.accent else c.s2,
                        contentColor = if (on) c.onAccent else c.tx,
                        focusedContainerColor = c.tx,
                        focusedContentColor = c.bg,
                        pressedContainerColor = c.tx,
                        pressedContentColor = c.bg,
                    ),
                    border = ClickableSurfaceDefaults.border(
                        border = Border(BorderStroke(TvDimens.borderThin, if (on) c.accent else c.frame), shape = shape),
                        focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = shape),
                    ),
                    scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScaleSmall),
                ) {
                    // A chosen day carries a check, so it reads as chosen in the focus too (review M1).
                    Row(Modifier.align(Alignment.Center).padding(horizontal = TvDimens.m, vertical = TvDimens.s), horizontalArrangement = Arrangement.spacedBy(TvDimens.xs), verticalAlignment = Alignment.CenterVertically) {
                        if (on) TvIcon(SlouchcatIcon.Check, TvDimens.Button.Icon, modifier = Modifier.testTag(RuleKeys.weekdayOn(day)))
                        Text(name, style = TvType.bodyStrong)
                    }
                }
            }
        }
        if (hint != null) Text(hint, style = TvType.small, color = c.tx2)
    }
}

/** «Demnächst»: the next appointments of the preview (three, «und 4 weitere»), the skipped airings, the size; a refused preview says why. */
@Composable
private fun RulePreviewText(preview: LiveRulePreview?, kind: LiveRuleKind, failure: LiveRuleFailure?, sep: String) {
    val c = SlouchcatTheme.colors
    Column(Modifier.padding(top = TvDimens.m), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        when {
            failure != null -> TvNote(stringResource(ruleFailureRes(failure)), tone = NoteTone.Warn, small = true)
            preview == null -> Unit
            else -> {
                Text(stringResource(R.string.live_rules_preview_title), style = TvType.bodyStrong, color = c.tx)
                if (preview.upcoming.isEmpty()) {
                    Text(stringResource(if (kind == LiveRuleKind.RECURRING) R.string.live_rules_preview_empty_recurring else R.string.live_rules_preview_empty_series), style = TvType.body, color = c.tx2)
                }
                for (item in preview.upcoming.take(PREVIEW_ROWS)) {
                    Text(listOfNotNull(whenText(item.start), item.channelName, fullTitle(item.title, item.subtitle), item.episode?.label).joinToString(sep), style = TvType.body, color = c.tx)
                }
                if (preview.upcoming.size > PREVIEW_ROWS) Text(pluralCount(R.plurals.live_rules_preview_more, preview.upcoming.size - PREVIEW_ROWS), style = TvType.small, color = c.tx2)
                preview.upcoming.firstOrNull()?.expectedBytes?.let { Text(stringResource(R.string.live_rules_preview_size, sizeText(it)), style = TvType.small, color = c.tx2) }
                for (line in preview.skipped.take(PREVIEW_ROWS).mapNotNull { skippedText(it) }) Text(line, style = TvType.small, color = c.tx2)
                if (preview.limitReached) Text(stringResource(R.string.live_rules_limitReached), style = TvType.small, color = c.tx2)
            }
        }
    }
}

/** A warning of the preview (LD-07): the rule's own sentence for `dst_gap` and `overlap`, else the kind. */
@Composable
private fun RuleWarning(warning: LiveWarning) {
    val text = liveRuleWarningRes(warning.kind)?.let { stringResource(it) } ?: return
    TvNote(text, tone = warning.severity.tone, icon = warning.severity.icon(), small = true, modifier = Modifier.padding(top = TvDimens.s))
}

// ---- LD-03 «wiederkehrend» ----

/** What LD-03 «wiederkehrend» can be asked to do (the core's [LiveRecurringPlanner]). */
interface RecurringDialogEvents {
    fun onChannel(channel: LiveChannel)
    fun onRepeat(repeat: LiveRepeat)
    fun onWeekdays(days: Set<Int>)
    fun onStart(start: LocalTime)
    fun onMinutes(minutes: Int)
    fun onPre(minutes: Int)
    fun onPost(minutes: Int)
    fun onName(name: String?)
    fun onKeep(count: Int?)
    fun onRetention(choice: LiveRetentionSuggestion)
    fun onSave()
    fun onClose()

    /** «Wiederkehrende Aufnahme beenden» of a rule being changed: LD-06. */
    fun onEnd()
}

/**
 * LD-03 «wiederkehrend» on the TV (`14` 5.3; mockup LD-03): Sender (a side menu of [channels]),
 * Wiederholen (einmal goes back to LD-03 «einmal» when [canOnce], täglich, Mo–Fr, an Wochentagen
 * with the toggles), Beginn in quarter hours, Dauer with «bis 21:25» or «endet am Folgetag», Vorlauf
 * and Nachlauf (0 by default), Name (the keyboard, the default «Testsender 1, Mo–Fr 21:00»),
 * Behalten, Aufbewahren; «Eine wiederkehrende Aufnahme läuft, bis du sie beendest …», the note on
 * the change to summer time, «Demnächst» from the preview with `dst_gap`. There is no end of the
 * repetition (E-28-53 (B)).
 */
@Composable
fun RecurringDialog(ui: LiveRecurringUi, channels: List<LiveChannel>, events: RecurringDialogEvents, canOnce: Boolean = true) {
    val freshOk = remember { FreshOk() }
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    var menu by rememberSaveable { mutableStateOf<String?>(null) }
    val rule = ui.rule
    val sep = stringResource(R.string.format_separator)
    val name = ui.name ?: ui.defaultName.orEmpty()
    if (menu == null) TvDialog(
        stringResource(if (rule != null) R.string.live_rules_recurring_changeTitle else R.string.live_recordings_manual_title),
        onDismiss = events::onClose,
        initialFocus = first,
        modifier = (if (ui.editable) Modifier.width(TvDimens.Dialog.Width * WIDE) else Modifier).onPreviewKeyEvent(freshOk::swallow),
    ) {
        if (rule == null) Text(stringResource(R.string.live_rules_recurring_intro), style = TvType.body, color = c.tx2)
        if (!ui.editable) TvNote(stringResource(R.string.live_rules_readOnly), small = true, icon = SlouchcatIcon.Info.vector, modifier = Modifier.padding(top = TvDimens.m))
        if (ui.editable) {
            // Two columns as LD-03 «einmal» (review N4): channel and times on the left, padding,
            // «Behalten» and retention on the right; the start focus is on the channel.
            Row(Modifier.padding(top = TvDimens.l), horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
                    val channel = channels.firstOrNull { it.id == ui.channelId }
                    OpenField(
                        stringResource(R.string.live_recordings_manual_channel),
                        channel?.let { channelTitle(it) } ?: ui.channelName ?: stringResource(R.string.live_recordings_manual_chooseChannel),
                        onClick = { menu = MENU_CHANNEL },
                        compact = true,
                        modifier = Modifier.focusRequester(first).testTag(RecordingDialogKeys.CHANNEL),
                    )
                    RepeatField(ui.repeat, canOnce, events::onRepeat, Modifier, compact = true)
                    if (ui.repeat == LiveRepeat.Weekly) {
                        WeekdayField(ui.weekdays, events::onWeekdays, hint = null)
                        if (ui.days.isEmpty()) TvNote(stringResource(R.string.live_rules_weekdays_none), tone = NoteTone.Warn, small = true)
                    }
                    val start = ui.start ?: LocalTime.of(DEFAULT_HOUR, 0)
                    TimeField(stringResource(R.string.live_recordings_manual_begin), start, events::onStart, Modifier.testTag(RecordingDialogKeys.BEGIN), compact = true)
                    val minutes = ui.minutes ?: DEFAULT_MINUTES
                    val end = ui.end
                    ChoiceField(
                        stringResource(R.string.live_rules_recurring_duration),
                        if (minutes in DURATIONS) DURATIONS else (DURATIONS + minutes).sorted().filter { it in 1..LIVE_RECURRING_MAX_MINUTES },
                        minutes,
                        text = { pluralCount(R.plurals.live_recordings_plan_minutes, it) },
                        onChange = events::onMinutes,
                        compact = true,
                        modifier = Modifier.testTag(RuleKeys.DURATION),
                        hint = when {
                            end == null -> stringResource(R.string.live_rules_recurring_durationInvalid, LIVE_RECURRING_MAX_MINUTES.toString())
                            end.nextDay -> stringResource(R.string.live_rules_recurring_untilNextDay, localClock(end.time))
                            else -> stringResource(R.string.live_rules_recurring_until, localClock(end.time))
                        },
                    )
                    OpenField(stringResource(R.string.live_recordings_manual_name), name, onClick = { menu = MENU_NAME }, compact = true, modifier = Modifier.testTag(RecordingDialogKeys.NAME))
                }
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
                    PaddingField(stringResource(R.string.live_recordings_plan_pre), LIVE_PRE_MINUTES, ui.pre, false, null, { events.onPre(it ?: 0) }, Modifier.testTag(RecordingDialogKeys.PRE))
                    PaddingField(stringResource(R.string.live_recordings_plan_post), LIVE_POST_MINUTES, ui.post, false, null, { events.onPost(it ?: 0) }, Modifier.testTag(RecordingDialogKeys.POST))
                    KeepField(ui.keepLast, events::onKeep, Modifier)
                    ChoiceField(
                        stringResource(R.string.live_recordings_retention_label),
                        LIVE_RETENTION_CHOICES,
                        ui.retention,
                        text = { retentionChoice(it) },
                        onChange = events::onRetention,
                        modifier = Modifier.testTag(RecordingDialogKeys.RETENTION),
                        hint = stringResource(R.string.live_recordings_retention_fromEnd),
                    )
                }
            }
        }
        Text(stringResource(R.string.live_rules_recurring_untilEnded), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.m))
        Text(stringResource(R.string.live_rules_recurring_dst), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.xs))
        if (!ui.complete) Text(stringResource(R.string.live_rules_recurring_incomplete), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.xs))
        RulePreviewText(ui.preview, LiveRuleKind.RECURRING, ui.previewFailure, sep)
        for (warning in ui.warnings) RuleWarning(warning)
        if (ui.drops > 0) TvNote(pluralCount(R.plurals.live_rules_keep_drops, ui.drops), tone = NoteTone.Warn, small = true, modifier = Modifier.padding(top = TvDimens.s))
        ui.failure?.let { TvNote(stringResource(ruleFailureRes(it)), tone = NoteTone.Bad, small = true, modifier = Modifier.padding(top = TvDimens.s)) }
        TvActions(vertical = rule != null) {
            TvButton(stringResource(R.string.common_cancel), onClick = events::onClose, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.CANCEL))
            if (ui.editable) {
                TvButton(
                    stringResource(if (rule != null) R.string.common_save else R.string.live_recordings_plan_submit),
                    onClick = events::onSave,
                    icon = RecordingIcons.Record,
                    kind = TvButtonKind.Primary,
                    enabled = !ui.busy && ui.complete,
                    modifier = Modifier.testTag(RecordingDialogKeys.SAVE),
                )
            }
            if (rule != null && rule.actions.delete) {
                TvButton(stringResource(R.string.live_rules_recurring_end), onClick = events::onEnd, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RuleKeys.END_RULE))
            }
        }
    }
    when (menu) {
        MENU_CHANNEL -> ChannelMenu(channels, ui.channelId, onPick = { picked ->
            menu = null
            events.onChannel(picked)
        }, onDismiss = { menu = null })
        MENU_NAME -> NameMenu(name, onApply = { text ->
            menu = null
            events.onName(text.trim().ifEmpty { null })
        }, onDismiss = { menu = null })
    }
}

/**
 * «Wiederholen» of LD-03 (`14` 5.3): «einmal» (only when it may go back to a single manual
 * recording), «täglich», «Mo–Fr», «an Wochentagen».
 */
@Composable
fun RepeatField(value: LiveRepeat, canOnce: Boolean, onChange: (LiveRepeat) -> Unit, modifier: Modifier, compact: Boolean = false) {
    val options = if (canOnce) LiveRepeat.entries else LiveRepeat.entries - LiveRepeat.Once
    ChoiceField(
        stringResource(R.string.live_rules_repeat_label),
        options,
        value,
        text = { r ->
            stringResource(
                when (r) {
                    LiveRepeat.Once -> R.string.live_rules_repeat_once
                    LiveRepeat.Daily -> R.string.live_rules_repeat_daily
                    LiveRepeat.Workdays -> R.string.live_rules_repeat_workdays
                    LiveRepeat.Weekly -> R.string.live_rules_repeat_weekly
                },
            )
        },
        onChange = onChange,
        modifier = modifier.testTag(RuleKeys.REPEAT),
        compact = compact,
    )
}

// ---- LD-06 for the rules ----

/** What LD-06 for the rules can be asked to do (the core's [LiveRuleDialogs]). */
interface RuleQuestionEvents {
    fun onWhole(whole: Boolean)
    fun onRecordings(choice: LiveRuleEnd)
    fun onConfirm()
    fun onDismiss()
}

/**
 * LD-06 for the rules on the TV (`14` 5.6; mockup LD-06 `occurrence`, `series`, `rule`):
 * «Serienaufnahme ‹…› beenden?» with the appointments that go and, with recordings, «Deine 6
 * Aufnahmen: behalten / auch löschen (31,4 GB)»; an appointment of a rule «Aufnahme ‹…› am … nicht
 * machen?» with «Nur diesen Termin auslassen» or «Ganze Serienaufnahme ‹…› beenden»; «Gedächtnis
 * leeren?». The focus starts on the harmless button «Behalten».
 */
@Composable
fun RuleQuestionDialog(question: LiveRuleQuestion, events: RuleQuestionEvents) {
    val freshOk = remember { FreshOk() }
    val c = SlouchcatTheme.colors
    val harmless = remember { FocusRequester() }
    val kind = question.kind
    val title = question.title
    val heading = stringResource(
        when (question.ask) {
            LiveRuleAsk.End -> liveRuleEndTitleRes(kind)
            LiveRuleAsk.Appointment -> R.string.live_recordings_delete_titleAppointment
            LiveRuleAsk.Episodes -> R.string.live_rules_episodes_title
        },
    )
    TvDialog(heading, onDismiss = events::onDismiss, initialFocus = harmless, modifier = Modifier.onPreviewKeyEvent(freshOk::swallow)) {
        when (question.ask) {
            LiveRuleAsk.End -> Text(stringResource(liveRuleEndQuestionRes(kind), title), style = TvType.large, color = c.tx)
            LiveRuleAsk.Appointment -> {
                val row = question.row
                Text(stringResource(R.string.live_recordings_delete_appointment, row?.title.orEmpty(), row?.let { appointmentWhen(it.start) }.orEmpty()), style = TvType.large, color = c.tx)
                Column(Modifier.padding(top = TvDimens.l)) {
                    ChoiceField(
                        stringResource(R.string.live_rules_skip_what),
                        listOf(false, true),
                        question.whole,
                        text = { whole -> if (whole) stringResource(liveRuleSkipWholeRes(kind), title) else stringResource(R.string.live_rules_skip_one) },
                        onChange = events::onWhole,
                        modifier = Modifier.testTag(RuleKeys.WHAT),
                    )
                }
            }
            LiveRuleAsk.Episodes -> {
                Text(stringResource(R.string.live_rules_episodes_question, title), style = TvType.large, color = c.tx)
                Text(stringResource(R.string.live_rules_episodes_kept), style = TvType.body, color = c.tx2, modifier = Modifier.padding(top = TvDimens.s))
            }
        }
        if (question.ending) {
            val rule = question.rule
            when {
                question.loading || rule == null -> Text(stringResource(R.string.common_loading), style = TvType.body, color = c.tx2, modifier = Modifier.padding(top = TvDimens.s))
                else -> {
                    Text(pluralCount(R.plurals.live_rules_end_appointments, rule.counts.scheduled), style = TvType.body, color = c.tx2, modifier = Modifier.padding(top = TvDimens.s))
                    if (rule.next?.state?.running == true) {
                        Text(stringResource(R.string.live_rules_end_running), style = TvType.body, color = c.tx2)
                    }
                    if (question.asksRecordings) {
                        val size = sizeText(rule.counts.bytes)
                        Column(Modifier.padding(top = TvDimens.m)) {
                            ChoiceField(
                                pluralCount(R.plurals.live_rules_end_recordings, rule.counts.recordings),
                                listOf(LiveRuleEnd.Keep, LiveRuleEnd.Delete),
                                question.recordings,
                                text = { choice -> if (choice == LiveRuleEnd.Delete) stringResource(R.string.live_rules_end_delete, size) else stringResource(R.string.live_rules_end_keep) },
                                onChange = events::onRecordings,
                                modifier = Modifier.testTag(RuleKeys.RECORDINGS),
                            )
                        }
                    }
                }
            }
        }
        question.failure?.let { TvNote(stringResource(ruleFailureRes(it)), tone = NoteTone.Bad, small = true, modifier = Modifier.padding(top = TvDimens.s)) }
        TvActions {
            TvButton(
                stringResource(if (question.ask == LiveRuleAsk.Episodes) R.string.common_cancel else R.string.live_recordings_delete_keep),
                onClick = events::onDismiss,
                icon = SlouchcatIcon.Back.vector,
                kind = TvButtonKind.Primary,
                modifier = Modifier.focusRequester(harmless).testTag(RecordingDialogKeys.CANCEL),
            )
            TvButton(
                stringResource(
                    when {
                        question.ask == LiveRuleAsk.Episodes -> R.string.live_rules_episodes_confirm
                        question.ending -> R.string.live_rules_end_confirm
                        else -> R.string.live_recordings_delete_notRecord
                    },
                ),
                onClick = events::onConfirm,
                icon = if (question.ask == LiveRuleAsk.Episodes) SlouchcatIcon.Trash.vector else SlouchcatIcon.Close.vector,
                kind = TvButtonKind.Ghost,
                enabled = question.canConfirm,
                modifier = Modifier.testTag(RecordingDialogKeys.CONFIRM),
            )
        }
    }
}

// ---- LD-11 with «Diese Folge immer behalten» ----

/** What LD-11 can be asked to do (the core's [com.slouchcat.core.browse.live.LiveRetentionDialog]). */
interface RetentionKeepEvents {
    fun onDays(choice: LiveRetentionSuggestion)
    fun onAlways(on: Boolean)
    fun onSave()
    fun onClose()
}

/**
 * LD-11 «Aufbewahrung ändern» on the TV with the part of stage 6 (`14` 5.11, `11` 8.2, Z-12; web
 * `recordings/retention.tsx`): «Aufbewahren» (bis du löschst · 7 · 14 · 30 · 90 Tage ab dem Ende),
 * for a recording of a rule that keeps the last N the switch «Diese Folge immer behalten (zählt
 * nicht zu den 10)»; while it is on, the days rest and show without focus. The focus starts on the
 * first control, Back closes.
 */
@Composable
fun RetentionKeepDialog(ui: LiveRetentionUi, title: String, events: RetentionKeepEvents) {
    val c = SlouchcatTheme.colors
    val freshOk = remember { FreshOk() }
    val first = remember { FocusRequester() }
    TvDialog(stringResource(R.string.live_recordings_retention_title), onDismiss = events::onClose, initialFocus = first, modifier = Modifier.onPreviewKeyEvent(freshOk::swallow)) {
        Text(title, style = TvType.body, color = c.tx2)
        Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
            if (ui.daysLocked) {
                // Kept goes first (Z-12): the days stay visible, locked, with the reason (decision of the coordinator on LD-11).
                LockedField(stringResource(R.string.live_recordings_retention_label), retentionChoice(ui.days), stringResource(R.string.live_recordings_retention_daysResting), Modifier.testTag(RuleKeys.DAYS_LOCKED))
            } else {
                ChoiceField(
                    stringResource(R.string.live_recordings_retention_label),
                    LIVE_RETENTION_CHOICES,
                    ui.days,
                    text = { retentionChoice(it) },
                    onChange = events::onDays,
                    modifier = Modifier.focusRequester(first).testTag(RecordingDialogKeys.RETENTION),
                    hint = stringResource(R.string.live_recordings_retention_fromEnd),
                )
            }
            val keepLast = ui.keepLast
            if (ui.offersAlways && keepLast != null) {
                TvSwitch(
                    pluralCount(R.plurals.live_recordings_retention_keepAlways, keepLast),
                    ui.always,
                    events::onAlways,
                    (if (ui.daysLocked) Modifier.focusRequester(first) else Modifier).testTag(RuleKeys.KEEP_ALWAYS),
                )
            }
        }
        Text(stringResource(R.string.live_recordings_retention_auto), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.m))
        TvActions {
            TvButton(stringResource(R.string.common_cancel), onClick = events::onClose, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.CANCEL))
            TvButton(stringResource(R.string.common_save), onClick = events::onSave, icon = SlouchcatIcon.Check.vector, kind = TvButtonKind.Primary, modifier = Modifier.testTag(RecordingDialogKeys.SAVE))
        }
    }
}

/** LD-11 of [dialog] while it is open. */
@Composable
internal fun RetentionKeepHost(dialog: LiveRetentionDialog) {
    val ui by dialog.ui.collectAsStateWithLifecycle()
    val open = ui ?: return
    RetentionKeepDialog(
        open,
        fullTitle(open.row.title, open.row.subtitle),
        object : RetentionKeepEvents {
            override fun onDays(choice: LiveRetentionSuggestion) = dialog.setDays(choice)
            override fun onAlways(on: Boolean) = dialog.setAlways(on)
            override fun onSave() = dialog.save()
            override fun onClose() = dialog.close()
        },
    )
}

private const val MENU_CHANNEL = "channel"
private const val MENU_NAME = "name"
private const val QUARTERS = 96
private const val PREVIEW_ROWS = 3
private const val DEFAULT_MINUTES = 60
private const val DEFAULT_HOUR = 20
private const val HALF_HOUR_MS = 30 * 60_000L
private val DURATIONS = listOf(15, 30, 45, 60, 75, 90, 105, 120, 150, 180, 240)
