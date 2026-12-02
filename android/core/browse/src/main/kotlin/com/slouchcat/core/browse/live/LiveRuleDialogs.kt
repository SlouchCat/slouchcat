package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingPreviewDefaults
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleCreate
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRulePreview
import com.slouchcat.core.api.generated.models.LiveRuleUpdate
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRuleCreated
import com.slouchcat.core.media.data.LiveRuleEnd
import com.slouchcat.core.media.data.LiveRuleRepository
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZonedDateTime

/*
 * The dialogs of the rules both apps share (concept 28 stage 6, `14` 5.2, 5.3, 5.6; `11` 2.1, 2.4,
 * 3.5, 8.2; web `features/live/rules/{SeriesDialog,RuleDialogs}.tsx`, `recordings/planDialogs.tsx`):
 * LD-02 «Serienaufnahme» ([LiveSeriesPlanner]), LD-03 «wiederkehrend» ([LiveRecurringPlanner]) and
 * LD-06 for the rules with «Gedächtnis leeren» ([LiveRuleDialogs]). Each asks the server for a
 * preview after a choice and saves what the server takes; nothing is decided here (rule 12): a
 * warning does not stop the plan, the server refuses what it does not take. There is no end of the
 * repetition, no switch «Folgen nicht doppelt» and no free text (AK-L-178, AK-L-363, `14.1a`).
 */

/** Choices closer together than this ask the server once. */
private const val RULE_PREVIEW_SETTLE_MS = 300L

/** What LD-02 plans or changes. */
sealed interface LiveSeriesTarget {
    /** LS-06 «Serie aufnehmen», LD-01 «Stattdessen die Serie aufnehmen»: the series of a chosen programme (never a free text). */
    data class Programme(val programme: LiveProgrammeBrief, val channelName: String) : LiveSeriesTarget

    /** LS-11 «Ändern», LS-06 «Serie geplant». */
    data class Change(val rule: LiveRule) : LiveSeriesTarget
}

/**
 * The open LD-02 (`14` 5.2). [pre] and [post] `null` are «Standard» (the server keeps the default
 * of the administration, Z-9); [retention] `null` until the profile chose ([shownRetention] shows
 * the suggestion, E-28-47 (a)); [keepLast] `null` keeps all; [window] `null` is «jederzeit»;
 * [weekdays] empty is every day. [uncertain] sets `matchOnscreen` and `matchSubtitle` together (Z-14).
 */
data class LiveSeriesUi(
    val target: LiveSeriesTarget,
    val allChannels: Boolean = false,
    val uncertain: Boolean = false,
    val keepLast: Int? = null,
    val pre: Int? = null,
    val post: Int? = null,
    val retention: LiveRetentionSuggestion? = null,
    val window: LiveTimeWindow? = null,
    val weekdays: Set<Int> = emptySet(),
    val firstRunOnly: Boolean = false,
    /** The defaults of the administration (pre- and post-roll, retention) as LD-01 knows them; only when planning. */
    val defaults: LiveRecordingPreviewDefaults? = null,
    /** What the server would plan for the choices now; `null` while unknown. */
    val preview: LiveRulePreview? = null,
    /** The preview was refused (a window, a filter, the programme is over). */
    val previewFailure: LiveRuleFailure? = null,
    val busy: Boolean = false,
    /** The last refusal of saving (shown in the dialog). */
    val failure: LiveRuleFailure? = null,
) {
    /** The rule when changing. */
    val rule: LiveRule? get() = (target as? LiveSeriesTarget.Change)?.rule

    /** «Testserie Beta»: the title of the programme, or the name of the rule. */
    val title: String get() = when (target) {
        is LiveSeriesTarget.Programme -> target.programme.title
        is LiveSeriesTarget.Change -> target.rule.name
    }

    /** The channel of «nur der Sender dieser Sendung (Sender 7)»; `null` when it was deleted. */
    val ownChannel: String? get() = when (target) {
        is LiveSeriesTarget.Programme -> target.channelName
        is LiveSeriesTarget.Change -> target.rule.channelName
    }

    /** The fields may change (`actions.edit`; a new plan always). */
    val editable: Boolean get() = rule?.actions?.edit ?: true

    /** A series on every channel has no channel of its own to go back to (422). */
    val oneChannelAllowed: Boolean get() = rule?.allChannels != true

    val windowValid: Boolean get() = window?.valid ?: true

    /** «Folgen werden erkannt» or «Folgen nicht identifizierbar» (`09` 7.2). */
    val episodesDetectable: Boolean get() = preview?.episodesDetectable ?: rule?.episodesDetectable ?: true

    /** «Nur Erstausstrahlungen» is locked with its sentence where no channel marks reruns (Z-13). */
    val firstRunDetectable: Boolean get() = preview?.firstRunDetectable ?: rule?.firstRunDetectable ?: false

    /** The switch «Auch unsichere Folgenangaben nutzen» only matters where reliable marks are missing. */
    val showUncertain: Boolean get() = !episodesDetectable || uncertain

    /** «Gefunden: Sender 7, Sender 8» with «alle Sender». */
    val channels: List<String> get() = preview?.channels.orEmpty().map { it.name }

    /** The warnings of the preview (LD-07); a kind this app does not know is left out. */
    val warnings: List<LiveWarning> get() = preview?.warnings.orEmpty().filter { it.kind != LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API }

    /** «Nach dem Speichern werden 2 ältere Aufnahmen gelöscht.» (Z-26). */
    val drops: Int get() = preview?.dropsOnKeepLast ?: 0

    val shownRetention: LiveRetentionSuggestion
        get() = retention ?: defaults?.retentionDays?.takeIf { it != LiveRetentionSuggestion.UNKNOWN_DEFAULT_OPEN_API } ?: LiveRetentionSuggestion._0
}

/**
 * LD-02 «Serienaufnahme» (`14` 5.2, `11` 2.1, 2.4, E-28-52 (a), E-28-53 (B)): a series starts
 * from a chosen programme ([plan]) and records every programme with the same title on its channel
 * or on every channel the profile sees, within the filters; [change] changes a series with the
 * `updatedAt` the page saw. A preview of the server after each choice names the coming
 * appointments, the skipped airings with their reason, the warnings and the recordings a smaller N
 * deletes. [saved] after the server took it (the page reads again).
 */
class LiveSeriesPlanner(
    private val scope: CoroutineScope,
    private val session: SessionManager,
    private val rules: LiveRuleRepository,
    private val recordings: LiveRecordingRepository,
    private val say: (LiveRuleMessage) -> Unit,
    private val saved: () -> Unit = {},
) {
    private val _ui = MutableStateFlow<LiveSeriesUi?>(null)

    /** The open dialog; `null` while none is open. */
    val ui: StateFlow<LiveSeriesUi?> = _ui.asStateFlow()

    private var previewing: Job? = null
    private var defaults: Job? = null

    /** Opens LD-02 for the series of [programme] on [channelName]. */
    fun plan(programme: LiveProgrammeBrief, channelName: String) {
        open(LiveSeriesUi(LiveSeriesTarget.Programme(programme, channelName)))
        val server = session.server ?: return
        defaults?.cancel()
        defaults = scope.launch {
            // The defaults of the administration as LD-01 shows them: the preview of the single programme.
            val answer = recordings.preview(server, LiveRecordingCreate(kind = LiveRecordingKind.SINGLE, programmeRef = programme.ref))
            val found = (answer as? ApiResult.Ok)?.value?.defaults ?: return@launch
            _ui.update { now -> if ((now?.target as? LiveSeriesTarget.Programme)?.programme?.ref == programme.ref) now.copy(defaults = found) else now }
        }
    }

    /** Opens LD-02 to change [rule], with its values. */
    fun change(rule: LiveRule) = open(
        LiveSeriesUi(
            LiveSeriesTarget.Change(rule),
            allChannels = rule.allChannels,
            uncertain = rule.matchOnscreen == true || rule.matchSubtitle == true,
            keepLast = rule.keepLast,
            pre = rule.preMinutes,
            post = rule.postMinutes,
            retention = rule.retentionChoice(),
            window = LiveTimeWindow.of(rule),
            weekdays = rule.weekdays.orEmpty().toSet(),
            firstRunOnly = rule.firstRunOnly == true,
        ),
    )

    /** Opens LD-02 for the rule [ruleId] (LS-06 «Serie geplant»); a rule that is gone says so. */
    fun change(ruleId: String) {
        val server = session.server ?: return
        scope.launch {
            when (val answer = rules.get(server, ruleId)) {
                is ApiResult.Ok -> change(answer.value)
                else -> say(ruleMessageOf(LiveRuleFailure.of(answer)))
            }
        }
    }

    fun close() {
        previewing?.cancel()
        defaults?.cancel()
        _ui.value = null
    }

    fun setAllChannels(all: Boolean) = edit { if (!all && !it.oneChannelAllowed) it else it.copy(allChannels = all) }

    fun setUncertain(on: Boolean) = edit { it.copy(uncertain = on) }

    /** «Behalten»: the last [count], or `null` for all. */
    fun setKeep(count: Int?) = edit { it.copy(keepLast = count) }

    /** Vorlauf: minutes, or `null` for «Standard» (only when planning). */
    fun setPre(minutes: Int?) = edit { it.copy(pre = minutes) }

    fun setPost(minutes: Int?) = edit { it.copy(post = minutes) }

    fun setRetention(choice: LiveRetentionSuggestion) = edit { it.copy(retention = choice) }

    /** The time window of the beginning; `null` is «jederzeit». */
    fun setWindow(window: LiveTimeWindow?) = edit { it.copy(window = window) }

    /** The weekdays (1 = Monday); empty is every day. */
    fun setWeekdays(days: Set<Int>) = edit { it.copy(weekdays = days.filter { d -> d in 1..7 }.toSet()) }

    fun setFirstRunOnly(on: Boolean) = edit { it.copy(firstRunOnly = on) }

    private fun open(ui: LiveSeriesUi) {
        _ui.value = ui
        preview()
    }

    private fun edit(change: (LiveSeriesUi) -> LiveSeriesUi) {
        val now = _ui.value ?: return
        if (!now.editable) return
        _ui.value = change(now).copy(failure = null)
        preview()
    }

    /** The body of `createLiveRecordingRule` and of the preview; `null` while the window is not valid. */
    private fun body(ui: LiveSeriesUi): LiveRuleCreate? {
        if (!ui.windowValid) return null
        return LiveRuleCreate(
            kind = LiveRuleKind.SERIES,
            programmeRef = (ui.target as? LiveSeriesTarget.Programme)?.programme?.ref,
            allChannels = ui.allChannels,
            matchOnscreen = ui.uncertain,
            matchSubtitle = ui.uncertain,
            weekdays = ui.weekdays.takeIf { it.isNotEmpty() },
            windowFrom = ui.window?.from?.contract(),
            windowTo = ui.window?.to?.contract(),
            firstRunOnly = ui.firstRunOnly,
            preMinutes = ui.pre,
            postMinutes = ui.post,
            retentionDays = ui.shownRetention.forRule(),
            keepLast = ui.keepLast,
        )
    }

    private fun preview() {
        previewing?.cancel()
        val server = session.server ?: return
        val ui = _ui.value ?: return
        val body = body(ui) ?: return
        val ruleId = ui.rule?.id
        previewing = scope.launch {
            delay(RULE_PREVIEW_SETTLE_MS)
            val answer = rules.preview(server, body, ruleId)
            if (answer.profileRequired) say(LiveRuleMessage.ProfileRequired)
            _ui.update { now ->
                when {
                    now == null || body(now) != body -> now
                    answer is ApiResult.Ok -> now.copy(preview = answer.value, previewFailure = null)
                    else -> now.copy(previewFailure = LiveRuleFailure.of(answer))
                }
            }
        }
    }

    /** «Serie aufnehmen» or «Speichern». */
    fun save() {
        val server = session.server ?: return
        val ui = _ui.value ?: return
        if (ui.busy || !ui.editable) return
        val body = body(ui) ?: run {
            _ui.value = ui.copy(failure = LiveRuleFailure.Invalid)
            return
        }
        _ui.value = ui.copy(busy = true, failure = null)
        scope.launch {
            val rule = ui.rule
            val answer: ApiResult<*> = if (rule == null) rules.create(server, body) else rules.update(server, rule.id, update(rule, ui))
            when {
                answer is ApiResult.Ok && rule == null -> {
                    val created = answer.value as LiveRuleCreated
                    _ui.value = null
                    say(LiveRuleMessage.Saved(LiveRuleKind.SERIES, created.rule.name, created.existed))
                    saved()
                }
                answer is ApiResult.Ok -> {
                    _ui.value = null
                    say(LiveRuleMessage.Changed(LiveRuleKind.SERIES, ui.title))
                    saved()
                }
                else -> {
                    val failure = LiveRuleFailure.of(answer)
                    if (failure == LiveRuleFailure.ProfileRequired) say(LiveRuleMessage.ProfileRequired)
                    _ui.update { it?.copy(busy = false, failure = failure) }
                    // Changed meanwhile: the page shows the rule as it is now.
                    if (failure == LiveRuleFailure.Changed) saved()
                }
            }
        }
    }

    private fun update(rule: LiveRule, ui: LiveSeriesUi) = LiveRuleUpdate(
        updatedAt = rule.updatedAt,
        allChannels = ui.allChannels.takeIf { it != rule.allChannels },
        matchOnscreen = ui.uncertain,
        matchSubtitle = ui.uncertain,
        weekdays = ui.weekdays,
        // "" is «jederzeit» in a change (contract 1.53.0, P2).
        windowFrom = ui.window?.from?.contract() ?: "",
        windowTo = ui.window?.to?.contract() ?: "",
        firstRunOnly = ui.firstRunOnly,
        preMinutes = ui.pre ?: rule.preMinutes,
        postMinutes = ui.post ?: rule.postMinutes,
        retentionDays = ui.shownRetention,
        keepLast = ui.keepLast ?: 0,
    )
}

/** What the recurring LD-03 starts from: «Neue Aufnahme» (LS-11), «Zeit aufnehmen» (LS-15), or the choices of LD-03 «einmal» when «Wiederholen» changes. */
data class LiveRecurringPrefill(
    val channelId: Long? = null,
    val channelName: String? = null,
    val start: LocalTime? = null,
    val minutes: Int? = null,
    val repeat: LiveRepeat = LiveRepeat.Daily,
    val weekdays: Set<Int> = emptySet(),
    val name: String? = null,
    val pre: Int = 0,
    val post: Int = 0,
    val retention: LiveRetentionSuggestion = LiveRetentionSuggestion._0,
) {
    companion object {
        /** The choices of LD-03 «einmal» ([plan]) in the zone [zone]: the start as a time of day, the duration in minutes, the weekday of the start. */
        fun of(plan: LivePlanUi, channelName: String?, repeat: LiveRepeat, zone: ZoneId): LiveRecurringPrefill {
            val start = plan.start?.let { ZonedDateTime.ofInstant(java.time.Instant.ofEpochMilli(it), zone) }
            val minutes = if (plan.start != null && plan.end != null) ((plan.end - plan.start) / MINUTE_MS).toInt() else null
            return LiveRecurringPrefill(
                channelId = plan.channelId,
                channelName = channelName,
                start = start?.toLocalTime()?.withSecond(0)?.withNano(0),
                minutes = minutes,
                repeat = repeat,
                weekdays = start?.let { setOf(it.dayOfWeek.value) }.orEmpty(),
                name = plan.name,
                pre = plan.pre ?: 0,
                post = plan.post ?: 0,
                retention = plan.retention ?: LiveRetentionSuggestion._0,
            )
        }

        private const val MINUTE_MS = 60_000L
    }
}

/**
 * The open LD-03 «wiederkehrend» (`14` 5.3, `11` 3.5): a channel, the weekdays ([repeat] with the
 * chosen [weekdays] for [LiveRepeat.Weekly]), the start in local time and the duration in minutes
 * (a change of the clock neither lengthens nor shortens it), the name, pre- and post-roll (0 by
 * default, Z-9), the retention and «Behalten». [name] `null` takes [defaultName], the app's
 * «Sender 7, Mo–Fr 21:00» in its language.
 */
data class LiveRecurringUi(
    val rule: LiveRule? = null,
    val channelId: Long? = null,
    val channelName: String? = null,
    val start: LocalTime? = null,
    val minutes: Int? = null,
    val repeat: LiveRepeat = LiveRepeat.Daily,
    val weekdays: Set<Int> = emptySet(),
    val name: String? = null,
    val defaultName: String? = null,
    val pre: Int = 0,
    val post: Int = 0,
    val retention: LiveRetentionSuggestion = LiveRetentionSuggestion._0,
    val keepLast: Int? = null,
    val preview: LiveRulePreview? = null,
    val previewFailure: LiveRuleFailure? = null,
    val busy: Boolean = false,
    val failure: LiveRuleFailure? = null,
) {
    /** The weekdays the rule records. */
    val days: Set<Int> get() = repeat.days(weekdays)

    val durationValid: Boolean get() = minutes != null && minutes in 1..LIVE_RECURRING_MAX_MINUTES

    /** «bis 21:25» or «bis 00:25, endet am Folgetag». */
    val end: LiveRecurringEnd? get() = if (start != null && durationValid) LiveRecurringEnd.of(start, minutes!!) else null

    /** The name that is saved: the profile's, or the default of the app, or the channel. */
    val finalName: String get() = name?.trim()?.takeIf { it.isNotEmpty() } ?: defaultName?.trim()?.takeIf { it.isNotEmpty() } ?: channelName.orEmpty()

    /** «Wähle einen Sender, einen Beginn, die Tage und eine Dauer.» until this is true. */
    val complete: Boolean get() = repeat != LiveRepeat.Once && channelId != null && start != null && days.isNotEmpty() && durationValid && finalName.isNotEmpty()

    /** The fields may change (`actions.edit`; a new rule always). */
    val editable: Boolean get() = rule?.actions?.edit ?: true

    /** The warnings of the preview (`dst_gap`, `overlap`, LD-07); a kind this app does not know is left out. */
    val warnings: List<LiveWarning> get() = preview?.warnings.orEmpty().filter { it.kind != LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API }

    val drops: Int get() = preview?.dropsOnKeepLast ?: 0
}

/**
 * LD-03 «wiederkehrend» (`14` 5.3, `11` 2.1, 3.5): [open] a new recurring recording, [change] a
 * recurring rule (LS-11 «Wiederkehrend»). It runs until the profile ends it, there is no end of
 * the repetition (E-28-53 (B)); appointments come 14 days ahead. The preview of the server names the
 * coming appointments and the note `dst_gap` (Z-15).
 */
class LiveRecurringPlanner(
    private val scope: CoroutineScope,
    private val session: SessionManager,
    private val rules: LiveRuleRepository,
    private val say: (LiveRuleMessage) -> Unit,
    private val saved: () -> Unit = {},
) {
    private val _ui = MutableStateFlow<LiveRecurringUi?>(null)
    val ui: StateFlow<LiveRecurringUi?> = _ui.asStateFlow()

    private var previewing: Job? = null

    /** Opens LD-03 «wiederkehrend» with what the way here brought. */
    fun open(prefill: LiveRecurringPrefill = LiveRecurringPrefill()) = show(
        LiveRecurringUi(
            channelId = prefill.channelId,
            channelName = prefill.channelName,
            start = prefill.start,
            minutes = prefill.minutes,
            repeat = prefill.repeat.takeIf { it != LiveRepeat.Once } ?: LiveRepeat.Daily,
            weekdays = prefill.weekdays,
            name = prefill.name,
            pre = prefill.pre,
            post = prefill.post,
            retention = prefill.retention,
        ),
    )

    /** Opens LD-03 to change the recurring [rule], with its values. */
    fun change(rule: LiveRule) {
        val days = rule.weekdays.orEmpty().toSet()
        show(
            LiveRecurringUi(
                rule = rule,
                channelId = rule.channelId,
                channelName = rule.channelName,
                start = localTimeOf(rule.startLocal),
                minutes = rule.durationMinutes,
                repeat = LiveRepeat.of(days),
                weekdays = days,
                name = rule.name,
                pre = rule.preMinutes,
                post = rule.postMinutes,
                retention = rule.retentionChoice(),
                keepLast = rule.keepLast,
            ),
        )
    }

    fun close() {
        previewing?.cancel()
        _ui.value = null
    }

    fun setChannel(channelId: Long?, channelName: String?) = edit { it.copy(channelId = channelId, channelName = channelName) }

    fun setStart(start: LocalTime?) = edit { it.copy(start = start?.withSecond(0)?.withNano(0)) }

    fun setMinutes(minutes: Int?) = edit { it.copy(minutes = minutes) }

    /** «täglich», «Mo–Fr» or «an Wochentagen» ([LiveRepeat.Once] belongs to [LiveRecordingPlanner.manual]). */
    fun setRepeat(repeat: LiveRepeat) = edit { if (repeat == LiveRepeat.Once) it else it.copy(repeat = repeat) }

    fun setWeekdays(days: Set<Int>) = edit { it.copy(weekdays = days.filter { d -> d in 1..7 }.toSet()) }

    /** The profile's name; `null` or blank takes the default. */
    fun setName(name: String?) = edit { it.copy(name = name) }

    /** The app's default name for the choices now («Sender 7, Mo–Fr 21:00»). */
    fun setDefaultName(name: String?) {
        val now = _ui.value ?: return
        if (now.defaultName == name) return
        _ui.value = now.copy(defaultName = name)
        preview()
    }

    fun setPre(minutes: Int) = edit { it.copy(pre = minutes) }

    fun setPost(minutes: Int) = edit { it.copy(post = minutes) }

    fun setRetention(choice: LiveRetentionSuggestion) = edit { it.copy(retention = choice) }

    fun setKeep(count: Int?) = edit { it.copy(keepLast = count) }

    private fun show(ui: LiveRecurringUi) {
        _ui.value = ui
        preview()
    }

    private fun edit(change: (LiveRecurringUi) -> LiveRecurringUi) {
        val now = _ui.value ?: return
        if (!now.editable) return
        _ui.value = change(now).copy(failure = null)
        preview()
    }

    /** The body of `createLiveRecordingRule` and of the preview; `null` while it is not complete. */
    private fun body(ui: LiveRecurringUi): LiveRuleCreate? {
        if (!ui.complete) return null
        return LiveRuleCreate(
            kind = LiveRuleKind.RECURRING,
            // The fields of a series stay off (the server refuses them switched on, 422).
            allChannels = false,
            matchOnscreen = false,
            matchSubtitle = false,
            firstRunOnly = false,
            channelId = ui.channelId,
            weekdays = ui.days,
            startLocal = ui.start!!.contract(),
            durationMinutes = ui.minutes,
            name = ui.finalName,
            preMinutes = ui.pre,
            postMinutes = ui.post,
            retentionDays = ui.retention.forRule(),
            keepLast = ui.keepLast,
        )
    }

    private fun preview() {
        previewing?.cancel()
        val server = session.server ?: return
        val ui = _ui.value ?: return
        val body = body(ui) ?: return
        val ruleId = ui.rule?.id
        previewing = scope.launch {
            delay(RULE_PREVIEW_SETTLE_MS)
            val answer = rules.preview(server, body, ruleId)
            if (answer.profileRequired) say(LiveRuleMessage.ProfileRequired)
            _ui.update { now ->
                when {
                    now == null || body(now) != body -> now
                    answer is ApiResult.Ok -> now.copy(preview = answer.value, previewFailure = null)
                    else -> now.copy(previewFailure = LiveRuleFailure.of(answer))
                }
            }
        }
    }

    /** «Aufnahme planen» or «Speichern». */
    fun save() {
        val server = session.server ?: return
        val ui = _ui.value ?: return
        if (ui.busy || !ui.editable) return
        val body = body(ui) ?: run {
            _ui.value = ui.copy(failure = LiveRuleFailure.Invalid)
            return
        }
        _ui.value = ui.copy(busy = true, failure = null)
        scope.launch {
            val rule = ui.rule
            val answer: ApiResult<*> = if (rule == null) rules.create(server, body) else rules.update(server, rule.id, update(rule, body, ui))
            when {
                answer is ApiResult.Ok && rule == null -> {
                    val created = answer.value as LiveRuleCreated
                    _ui.value = null
                    say(LiveRuleMessage.Saved(LiveRuleKind.RECURRING, created.rule.name, created.existed))
                    saved()
                }
                answer is ApiResult.Ok -> {
                    _ui.value = null
                    say(LiveRuleMessage.Changed(LiveRuleKind.RECURRING, body.name.orEmpty()))
                    saved()
                }
                else -> {
                    val failure = LiveRuleFailure.of(answer)
                    if (failure == LiveRuleFailure.ProfileRequired) say(LiveRuleMessage.ProfileRequired)
                    _ui.update { it?.copy(busy = false, failure = failure) }
                    if (failure == LiveRuleFailure.Changed) saved()
                }
            }
        }
    }

    private fun update(rule: LiveRule, body: LiveRuleCreate, ui: LiveRecurringUi) = LiveRuleUpdate(
        updatedAt = rule.updatedAt,
        name = body.name,
        channelId = body.channelId,
        weekdays = body.weekdays,
        startLocal = body.startLocal,
        durationMinutes = body.durationMinutes,
        preMinutes = body.preMinutes,
        postMinutes = body.postMinutes,
        retentionDays = ui.retention,
        keepLast = ui.keepLast ?: 0,
    )
}

/** Which question of LD-06 for the rules is open (`14` 5.6). */
enum class LiveRuleAsk {
    /** «Serienaufnahme ‹Testserie Beta› beenden?» with the appointments that go and «behalten» / «auch löschen (31,4 GB)». */
    End,

    /** «Aufnahme ‹…› am … nicht machen?» with «Nur diesen Termin auslassen» / «Ganze Regel beenden». */
    Appointment,

    /** «Soll ‹Testserie Beta› vergessen, welche Folgen schon aufgenommen sind?» (`11` 2.4). */
    Episodes,
}

/**
 * The open LD-06 of a rule. [rule] is known for [LiveRuleAsk.End] and [LiveRuleAsk.Episodes]; for
 * an appointment it is read once the profile chose to end the whole rule ([whole], [loading]).
 * [recordings] is asked only when the rule has recordings.
 */
data class LiveRuleQuestion(
    val ask: LiveRuleAsk,
    val rule: LiveRule? = null,
    /** The appointment of [LiveRuleAsk.Appointment]. */
    val row: LiveRecordingBrief? = null,
    val whole: Boolean = false,
    val loading: Boolean = false,
    val recordings: LiveRuleEnd = LiveRuleEnd.Keep,
    val busy: Boolean = false,
    val failure: LiveRuleFailure? = null,
) {
    /** Series or recurring: the rule's kind, or the one the appointment names. */
    val kind: LiveRuleKind? get() = rule?.kind ?: row?.ruleKind

    /** «Testserie Beta»: the name of the rule (the title of the appointment when the rule has none). */
    val title: String get() = rule?.name ?: row?.ruleName ?: row?.title.orEmpty()

    /** The whole rule ends with «Beenden». */
    val ending: Boolean get() = ask == LiveRuleAsk.End || (ask == LiveRuleAsk.Appointment && whole)

    /** «Deine 6 Aufnahmen: behalten / auch löschen» only when there are some. */
    val asksRecordings: Boolean get() = ending && (rule?.counts?.recordings ?: 0) > 0

    /** The danger button is ready (ending needs the numbers of the rule). */
    val canConfirm: Boolean get() = !busy && (!ending || rule != null)
}

/**
 * LD-06 for the rules (`14` 5.6, `08` 2.5, Z-7, Z-8): [endRule] «Serienaufnahme beenden» with the
 * appointments that go and the choice for the recordings, [leaveOut] an appointment of a rule
 * («Nur diesen Termin auslassen», it does not come back, or the whole rule ended), and
 * [clearEpisodes] «Gedächtnis leeren» of a series (`11` 2.4). [changed] after the server took it.
 */
class LiveRuleDialogs(
    private val scope: CoroutineScope,
    private val session: SessionManager,
    private val rules: LiveRuleRepository,
    private val say: (LiveRuleMessage) -> Unit,
    private val changed: () -> Unit = {},
) {
    private val _question = MutableStateFlow<LiveRuleQuestion?>(null)

    /** The open question; `null` while none is open. */
    val question: StateFlow<LiveRuleQuestion?> = _question.asStateFlow()

    private var loading: Job? = null

    /** «Beenden» of a rule (`actions.delete`). */
    fun endRule(rule: LiveRule) = open(LiveRuleQuestion(LiveRuleAsk.End, rule = rule))

    /** «Abbrechen» of an appointment of a rule ([fromRule]); other rows have the LD-06 of the recordings. */
    fun leaveOut(row: LiveRecordingBrief) {
        if (!row.fromRule) return
        open(LiveRuleQuestion(LiveRuleAsk.Appointment, row = row))
    }

    /** «Gedächtnis leeren» of a series (`actions.clearEpisodes`). */
    fun clearEpisodes(rule: LiveRule) = open(LiveRuleQuestion(LiveRuleAsk.Episodes, rule = rule))

    private fun open(question: LiveRuleQuestion) {
        loading?.cancel()
        _question.value = question
    }

    fun close() {
        loading?.cancel()
        _question.value = null
    }

    /** «Ganze Regel beenden» ([whole]) or «Nur diesen Termin auslassen»; the rule is read for its numbers. */
    fun setWhole(whole: Boolean) {
        val now = _question.value ?: return
        if (now.ask != LiveRuleAsk.Appointment || now.whole == whole) return
        _question.value = now.copy(whole = whole, failure = null)
        if (!whole || now.rule != null) return
        val server = session.server ?: return
        val ruleId = now.row?.ruleId ?: return
        _question.update { it?.copy(loading = true) }
        loading?.cancel()
        loading = scope.launch {
            val answer = rules.get(server, ruleId)
            if (answer.profileRequired) say(LiveRuleMessage.ProfileRequired)
            _question.update { q ->
                when {
                    q == null || q.row?.ruleId != ruleId -> q
                    answer is ApiResult.Ok -> q.copy(rule = answer.value, loading = false)
                    else -> q.copy(loading = false, failure = LiveRuleFailure.of(answer))
                }
            }
        }
    }

    /** «behalten» or «auch löschen». */
    fun setRecordings(choice: LiveRuleEnd) = _question.update { it?.copy(recordings = choice, failure = null) }

    /** The danger button: «Nicht aufnehmen», «Beenden» or «Gedächtnis leeren». */
    fun confirm() {
        val server = session.server ?: return
        val q = _question.value ?: return
        if (!q.canConfirm) return
        _question.value = q.copy(busy = true, failure = null)
        scope.launch {
            val rule = q.rule
            val choice = if (q.asksRecordings) q.recordings else LiveRuleEnd.Keep
            val answer: ApiResult<Unit> = when {
                q.ask == LiveRuleAsk.Episodes && rule != null -> rules.clearEpisodes(server, rule.id)
                q.ask == LiveRuleAsk.Appointment && !q.whole && q.row != null -> rules.skip(server, q.row.id)
                rule != null -> rules.end(server, rule.id, choice)
                else -> return@launch
            }
            if (answer is ApiResult.Ok) {
                _question.value = null
                say(
                    when {
                        q.ask == LiveRuleAsk.Episodes -> LiveRuleMessage.EpisodesCleared(q.title)
                        !q.ending -> LiveRuleMessage.Skipped
                        else -> LiveRuleMessage.Ended(rule!!.kind, q.title, if (choice == LiveRuleEnd.Delete) rule.counts.recordings else 0)
                    },
                )
                changed()
                return@launch
            }
            val failure = LiveRuleFailure.of(answer)
            if (failure == LiveRuleFailure.ProfileRequired) say(LiveRuleMessage.ProfileRequired)
            _question.update { it?.copy(busy = false, failure = failure) }
        }
    }
}
