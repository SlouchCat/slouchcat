package com.slouchcat.app.tv.live

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.saveable.rememberSaveable
import com.slouchcat.core.api.generated.models.LiveRecordingSeries
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.browse.live.LiveRecurringPlanner
import com.slouchcat.core.browse.live.LiveRecurringPrefill
import com.slouchcat.core.browse.live.LiveRepeat
import com.slouchcat.core.browse.live.LiveRulesViewModel
import com.slouchcat.core.browse.live.LiveSeriesLink
import com.slouchcat.core.browse.live.fromRule
import com.slouchcat.core.media.data.LiveRuleRepository
import java.time.ZoneId
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import com.slouchcat.app.tv.TvGraph
import com.slouchcat.app.tv.shell.TvNavigator
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveInstantRecorder
import com.slouchcat.core.browse.live.LiveInstantUntil
import com.slouchcat.core.browse.live.LivePlanTarget
import com.slouchcat.core.browse.live.LiveProfileRecordingsViewModel
import com.slouchcat.core.browse.live.LiveRecordingAccess
import com.slouchcat.core.browse.live.LiveRecordingFailure
import com.slouchcat.core.browse.live.LiveRecordingMessage
import com.slouchcat.core.browse.live.LiveRecordingPlanner
import com.slouchcat.core.browse.live.LiveRecordingViewModel
import com.slouchcat.core.browse.live.LiveRecordingWarningsViewModel
import com.slouchcat.core.browse.live.LiveRecordingWrites
import com.slouchcat.core.browse.live.LiveRecordingsViewModel
import com.slouchcat.core.browse.live.LiveScheduledViewModel
import com.slouchcat.core.browse.live.deleteQuestion
import com.slouchcat.core.browse.live.liveRecordingFailureRes
import com.slouchcat.core.browse.live.toBrief
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.all
import com.slouchcat.core.session.SessionManager
import com.slouchcat.core.strings.R
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch

/*
 * The pages of the recordings in the navigation of the TV app (concept 28 stage 5): each page with
 * its model of the core (`core/browse/live`), its dialogs and the messages as toasts. A dialog that
 * closes gives the focus back to what opened it (`14` 5): the page restores its focus memory.
 */

/**
 * A planner and the writes for a page whose own model has none (LS-08 «Neue Aufnahme», the details
 * of a programme, the ● of the player «Geplant»): LD-01 and LD-03 with their messages.
 */
class LivePlannerViewModel(private val session: SessionManager, private val repository: LiveRecordingRepository) : ViewModel() {
    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()
    private val saved = Channel<Unit>(Channel.CONFLATED)

    /** Something was saved or changed: the page reads again. */
    val changes: Flow<Unit> = saved.receiveAsFlow()

    val planner = LiveRecordingPlanner(viewModelScope, session, repository, { _messages.trySend(it) }) { saved.trySend(Unit) }
    val writes = LiveRecordingWrites(viewModelScope, session, repository, { _messages.trySend(it) }) { saved.trySend(Unit) }

    /** «Ändern» of the own appointment [id] (● «Geplant», «Aufnahme geplant» in the details): LD-01 with its values. */
    fun change(id: String) {
        val server = session.server ?: return
        viewModelScope.launch {
            when (val answer = repository.get(server, id)) {
                is ApiResult.Ok -> planner.change(answer.value.toBrief())
                else -> _messages.send(com.slouchcat.core.browse.live.LiveRecordingMessage.Failed(LiveRecordingFailure.of(answer)))
            }
        }
    }
}

/** The messages of the recordings as toasts; a replaced PIN ([LiveRecordingMessage.ProfileRequired]) leads to the profile picker. */
@Composable
internal fun RecordingMessages(messages: Flow<LiveRecordingMessage>, graph: TvGraph, navigator: TvNavigator) {
    val context = androidx.compose.ui.platform.LocalContext.current
    val resources = androidx.compose.ui.platform.LocalResources.current
    LaunchedEffect(messages) {
        messages.collect { message ->
            when (message) {
                is LiveRecordingMessage.Planned -> graph.toasts.show(R.string.live_recordings_plan_saved, message.title)
                LiveRecordingMessage.Changed, LiveRecordingMessage.Extended -> graph.toasts.show(R.string.live_recordings_plan_changedSaved)
                is LiveRecordingMessage.Started -> message.until?.let { graph.toasts.show(R.string.live_rec_instant_started, timeText(context, it)) } ?: graph.toasts.show(R.string.live_rec_instant_startedOpen)
                LiveRecordingMessage.Stopped -> graph.toasts.show(R.string.live_recordings_stopped)
                LiveRecordingMessage.Deleted -> graph.toasts.show(R.string.live_recordings_delete_done)
                LiveRecordingMessage.Cancelled -> graph.toasts.show(R.string.live_recordings_delete_doneAppointment)
                is LiveRecordingMessage.DeletedMany -> graph.toasts.show(
                    resources.getQuantityString(
                        if (message.running > 0) R.plurals.live_recordings_delete_doneSkipped else R.plurals.live_recordings_delete_doneMany,
                        message.deleted,
                        message.deleted.toString(),
                        message.running.toString(),
                    ),
                )
                LiveRecordingMessage.Resolved -> graph.toasts.show(R.string.live_recordings_warnings_hidden)
                is LiveRecordingMessage.Failed -> graph.toasts.show(failureRes(message.failure))
                LiveRecordingMessage.ProfileRequired -> {
                    graph.toasts.show(R.string.live_errors_profileRequired)
                    navigator.toProfiles()
                }
            }
        }
    }
}

/** The sentence of a refusal as a resource. */
internal fun failureRes(failure: LiveRecordingFailure): Int =
    liveRecordingFailureRes(failure) ?: if (failure == LiveRecordingFailure.Offline) R.string.app_state_offline else R.string.live_errors_failed

private fun timeText(context: android.content.Context, ms: Long): String = android.text.format.DateFormat.getTimeFormat(context).format(java.util.Date(ms))

/**
 * Calls [restore] when [open] turns from `true` to `false`: a dialog over a page closed, the page's
 * focus memory takes the focus back to what opened it.
 */
@Composable
internal fun RestoreAfter(open: Boolean, restore: () -> Unit) {
    var was by remember { mutableStateOf(false) }
    val current by rememberUpdatedState(restore)
    LaunchedEffect(open) {
        if (was && !open) current()
        was = open
    }
}

/**
 * LD-01 or LD-03 of [planner] while one is open; the channels for LD-03 come from [live]. «Aufnahme
 * abbrechen» of an appointment being changed calls [onAbort] with it.
 */
@Composable
internal fun PlannerHost(
    planner: LiveRecordingPlanner,
    graph: TvGraph,
    live: LiveRepository,
    onAbort: (LiveRecordingBrief) -> Unit = {},
    /** Stage 6: «Wiederholen» of a new manual recording opens LD-03 «wiederkehrend» of it. */
    recurring: LiveRecurringPlanner? = null,
    /** Stage 6: the link of LD-01 to LD-02 and where it leads (the programme and its channel). */
    seriesLink: LiveSeriesLink? = null,
    onSeries: (LivePlanTarget.Programme) -> Unit = {},
) {
    val ui by planner.ui.collectAsStateWithLifecycle()
    val plan = ui ?: return
    val manual = plan.target is LivePlanTarget.Manual || (plan.target as? LivePlanTarget.Change)?.recording?.kind == com.slouchcat.core.api.generated.models.LiveRecordingKind.MANUAL
    val channels by produceState(emptyList<LiveChannel>(), manual) {
        if (!manual) return@produceState
        val server = graph.session.server ?: return@produceState
        value = (live.all(server, LiveQuery()) as? ApiResult.Ok)?.value.orEmpty()
    }
    PlanDialog(
        plan,
        channels,
        object : PlanDialogEvents {
            override fun onPre(minutes: Int?) = planner.setPre(minutes)
            override fun onPost(minutes: Int?) = planner.setPost(minutes)
            override fun onRetention(choice: com.slouchcat.core.api.generated.models.LiveRetentionSuggestion) = planner.setRetention(choice)
            override fun onManual(channelId: Long?, start: Long?, end: Long?, name: String?) = planner.setManual(channelId, start, end, name)
            override fun onSave() = planner.save()
            override fun onClose() = planner.close()
            override fun onAbort() {
                val row = (plan.target as? LivePlanTarget.Change)?.recording ?: return
                planner.close()
                onAbort(row)
            }
            override fun onRepeat(repeat: LiveRepeat) {
                val to = recurring ?: return
                planner.close()
                to.open(LiveRecurringPrefill.of(plan, channels.firstOrNull { it.id == plan.channelId }?.name, repeat, ZoneId.systemDefault()))
            }
            override fun onSeries() {
                val target = plan.target as? LivePlanTarget.Programme ?: return
                planner.close()
                onSeries(target)
            }
        },
        repeat = recurring != null,
        seriesLink = seriesLink,
    )
}

/** LD-04 of [recorder] while it is open; «Meine Aufnahmen» with a full quota goes to LS-08. */
@Composable
internal fun InstantHost(recorder: LiveInstantRecorder, onMine: () -> Unit) {
    val ui by recorder.ui.collectAsStateWithLifecycle()
    val open = ui ?: return
    InstantDialog(
        open,
        object : InstantDialogEvents {
            override fun onUntil(until: LiveInstantUntil) = recorder.setUntil(until)
            override fun onRetention(choice: com.slouchcat.core.api.generated.models.LiveRetentionSuggestion) = recorder.setRetention(choice)
            override fun onRecord() = recorder.record()
            override fun onClose() = recorder.close()
            override fun onMine() {
                recorder.close()
                onMine()
            }
        },
    )
}

/** A question of LD-06 that a page asks, with what the dialog needs beside the core's question. */
data class DeleteAsk(val question: LiveDeleteQuestion, val start: Long? = null, val owner: String? = null, val row: LiveRecordingBrief? = null)

/** LD-06 for [ask]; [onDone] after a choice or Back (the page restores its focus). */
@Composable
internal fun DeleteHost(ask: DeleteAsk?, writes: LiveRecordingWrites, onDone: () -> Unit, onDelete: ((DeleteAsk) -> Unit)? = null) {
    val open = ask ?: return
    DeleteDialog(
        open.question,
        object : DeleteDialogEvents {
            override fun onDelete() {
                onDone()
                if (onDelete != null) {
                    onDelete(open)
                } else if (open.question.ids.size == 1) {
                    writes.delete(open.question.ids[0], open.question.appointment)
                } else {
                    writes.deleteAll(open.question.ids)
                }
            }
            override fun onDismiss() = onDone()
            override fun onStopOnly() {
                onDone()
                writes.stop(open.question.ids[0])
            }
            override fun onStopAndDelete() {
                onDone()
                writes.stopAndDelete(open.question.ids[0])
            }
        },
        owner = open.owner,
        start = open.start,
    )
}

/** The way of a page to the others and to the guide's pages. */
internal class RecordingNav(private val navigator: TvNavigator, private val tab: (LiveTab) -> Unit) {
    fun tab(t: LiveTab) = tab.invoke(t)
    fun recordings() = navigator.navigate(LiveRecordingsRoute)
    fun recording(id: String) = navigator.navigate(LiveRecordingRoute(id))
    fun play(id: String, from: String?) = navigator.navigate(LiveRecordingPlayRoute(id, from))
    fun scheduled() = navigator.navigate(LiveScheduledRoute)

    /** Stage 6: LS-11 on the tab of a rule (LS-09 «Herkunft»). */
    fun scheduledTab(kind: LiveRuleKind) = navigator.navigate(LiveScheduledTabRoute(LiveScheduledTab.of(kind).route))

    /** Stage 6: the recordings of one stack (LS-08 `?series=`). */
    fun stack(stack: LiveRecordingSeries) = navigator.navigate(LiveSeriesRecordingsRoute(stack.ruleId, stack.title))
    fun warnings() = navigator.navigate(LiveWarningsRoute)
    fun profiles() = navigator.navigate(LiveProfileRecordingsRoute)
    fun guide() = navigator.navigate(LiveGuideRoute)
    fun back() {
        navigator.back()
    }
}

/**
 * LS-08 with its model, «Neue Aufnahme» (LD-03) and the messages; since stage 6 with the row
 * «Serien», LD-03 «wiederkehrend» ([rules]) and, with [stack], the list of one stack.
 */
@Composable
internal fun RecordingsPage(
    graph: TvGraph,
    nav: RecordingNav,
    repository: LiveRecordingRepository,
    live: LiveRepository,
    access: LiveRecordingAccess,
    guide: Boolean,
    navigator: TvNavigator,
    rules: LiveRuleRepository? = null,
    stack: LiveSeriesRecordingsRoute? = null,
) {
    val vm = viewModel(key = "live-recordings-${stack?.ruleId.orEmpty()}") { LiveRecordingsViewModel(graph.session, repository, access.rights, ruleId = stack?.ruleId) }
    val plans = viewModel(key = "live-recordings-planner") { LivePlannerViewModel(graph.session, repository) }
    val rulePlans = rules?.let { viewModel(key = "live-recordings-rules") { LiveRulePlannerViewModel(graph.session, it, repository) } }
    if (rulePlans != null) {
        RuleMessages(rulePlans.messages, graph, navigator)
        LaunchedEffect(rulePlans) { rulePlans.changes.collect { vm.retry() } }
    }
    val ui by vm.ui.collectAsStateWithLifecycle()
    val running by vm.running.collectAsStateWithLifecycle()
    val grid by vm.grid.collectAsStateWithLifecycle()
    val failed by vm.failed.collectAsStateWithLifecycle()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
    RecordingMessages(vm.messages, graph, navigator)
    RecordingMessages(plans.messages, graph, navigator)
    LaunchedEffect(plans) { plans.changes.collect { vm.retry() } }
    LiveRecordingsScreen(
        ui = ui,
        running = running,
        grid = grid,
        failed = failed,
        server = graph.session.server,
        guide = guide,
        events = object : LiveRecordingsEvents {
            override fun onTab(tab: LiveTab) = nav.tab(tab)
            override fun onOpen(row: LiveRecordingBrief) = nav.recording(row.id)
            override fun onScheduled() = nav.scheduled()
            override fun onNew() = plans.planner.manual()
            override fun onProfiles() = nav.profiles()
            override fun onGuide() = nav.guide()
            override fun onNearEnd(row: String) = when (row) {
                RecordingKeys.ROW_RUNNING -> vm.onNearEndRunning()
                RecordingKeys.ROW_FAILED -> vm.onNearEndFailed()
                else -> vm.onNearEnd()
            }
            override fun onRetry() = vm.retry()
            override fun onStack(stack: LiveRecordingSeries) = nav.stack(stack)
            override fun onAllRecordings() = nav.back()
        },
        dialogs = { restore ->
            val open by plans.planner.ui.collectAsStateWithLifecycle()
            val recurring = rulePlans?.recurring?.ui?.collectAsStateWithLifecycle()?.value
            val question = rulePlans?.dialogs?.question?.collectAsStateWithLifecycle()?.value
            RestoreAfter(open != null || recurring != null || question != null, restore)
            PlannerHost(plans.planner, graph, live, recurring = rulePlans?.recurring)
            if (rulePlans != null) {
                RecurringHost(rulePlans.recurring, graph, live, plans.planner, onEnd = rulePlans.dialogs::endRule)
                RuleQuestionHost(rulePlans.dialogs)
            }
        },
        stackTitle = stack?.title,
    )
}

/** LS-09 with its model, LD-06 and LD-11; deleted, the page closes. [inLive] `false`: reached from LS-14 outside live TV (A-12). */
@Composable
internal fun RecordingPage(id: String, graph: TvGraph, nav: RecordingNav, repository: LiveRecordingRepository, access: LiveRecordingAccess, guide: Boolean, navigator: TvNavigator) {
    val vm = viewModel(key = "live-recording-$id") { LiveRecordingViewModel(graph.session, repository, id) }
    val state by vm.state.collectAsStateWithLifecycle()
    val gone by vm.gone.collectAsStateWithLifecycle()
    val rights by access.rights.collectAsStateWithLifecycle()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
    LaunchedEffect(gone) { if (gone) nav.back() }
    RecordingMessages(vm.messages, graph, navigator)
    var ask by remember { mutableStateOf<DeleteAsk?>(null) }
    val row = (state as? com.slouchcat.core.media.Loadable.Ready)?.value?.recording
    LiveRecordingScreen(
        state = state,
        canPlay = rights.tv,
        guide = guide,
        inLive = rights.recordings,
        events = object : LiveRecordingEvents {
            override fun onTab(tab: LiveTab) = nav.tab(tab)
            override fun onPlay(from: String) = nav.play(id, from)
            // Stage 6: LD-11 with «Diese Folge immer behalten» of a recording of a rule.
            override fun onRetention() {
                row?.let { vm.retention.open(it.toBrief()) }
            }
            override fun onStop() {
                val q = vm.question() ?: return
                ask = DeleteAsk(q.copy(running = true), row = row?.toBrief())
            }
            override fun onDelete() {
                val q = vm.question() ?: return
                ask = DeleteAsk(q, start = row?.start, owner = row?.ownedByOtherProfile?.profileName)
            }
            override fun onBack() = nav.recordings()
            override fun onRetry() = vm.retry()
            override fun onRule(kind: LiveRuleKind) = nav.scheduledTab(kind)
        },
        dialogs = { restore ->
            val retention by vm.retention.ui.collectAsStateWithLifecycle()
            RestoreAfter(ask != null || retention != null, restore)
            DeleteHost(ask, vm.writes, onDone = { ask = null }, onDelete = { a ->
                if (a.question.running) vm.onStopAndDelete() else vm.onDelete()
            })
            RetentionKeepHost(vm.retention)
        },
    )
}

/**
 * LS-11 with its model, LD-01/LD-03 to change and LD-06 to cancel; since stage 6 with [rules] the
 * tabs «Serien» and «Wiederkehrend» (one [LiveRulesViewModel] each, opened on [initialTab]), LD-02,
 * LD-03 «wiederkehrend» and LD-06 of the rules; «Nicht aufnehmen» of an appointment of a rule asks
 * whether to leave it out or to end the whole rule.
 */
@Composable
internal fun ScheduledPage(
    graph: TvGraph,
    nav: RecordingNav,
    repository: LiveRecordingRepository,
    live: LiveRepository,
    guide: Boolean,
    navigator: TvNavigator,
    rules: LiveRuleRepository? = null,
    initialTab: LiveScheduledTab = LiveScheduledTab.Upcoming,
    /** Stage 6: LS-06 of a programme as a side menu over the page («Zur Sendung»). */
    programme: (@Composable (String, () -> Unit) -> Unit)? = null,
) {
    var programmeOpen by rememberSaveable { mutableStateOf<String?>(null) }
    val vm = viewModel { LiveScheduledViewModel(graph.session, repository, rules = rules) }
    val ui by vm.ui.collectAsStateWithLifecycle()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
    RecordingMessages(vm.messages, graph, navigator)
    RuleMessages(vm.ruleMessages, graph, navigator)
    var ask by remember { mutableStateOf<DeleteAsk?>(null) }
    var tab by rememberSaveable { mutableStateOf(initialTab) }
    val kind = tab.kind
    val tabVm = if (rules != null && kind != null) viewModel(key = "live-rules-${kind.value}") { LiveRulesViewModel(graph.session, rules, repository, kind) } else null
    if (tabVm != null) {
        RuleMessages(tabVm.messages, graph, navigator)
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { tabVm.onShown() }
    }
    val list = tabVm?.list?.collectAsStateWithLifecycle()?.value
    val opened = tabVm?.details?.open?.collectAsStateWithLifecycle()?.value.orEmpty()
    val rulesTab = if (rules != null) {
        LiveScheduledRules(
            tab,
            onTab = { tab = it },
            ui = if (tabVm != null && list != null) LiveRulesTabUi(tabVm.kind, list, opened) else null,
            events = object : LiveRulesEvents {
                override fun onOpen(rule: LiveRule) { if (rule.id !in opened) tabVm?.onOpen(rule) }
                override fun onClose(rule: LiveRule) { if (rule.id in (tabVm?.details?.open?.value ?: emptyMap())) tabVm?.onOpen(rule) }
                override fun onEdit(rule: LiveRule) { tabVm?.onEdit(rule) }
                override fun onEnd(rule: LiveRule) { tabVm?.onEnd(rule) }
                override fun onClearEpisodes(rule: LiveRule) { tabVm?.onClearEpisodes(rule) }
                override fun onNearEnd() { tabVm?.onNearEnd() }
                override fun onRetry() { tabVm?.retry() }
                override fun onNew() = vm.planner.manual()
            },
        )
    } else {
        null
    }
    LiveScheduledScreen(
        ui = ui,
        guide = guide,
        events = object : LiveScheduledEvents {
            override fun onTab(tab: LiveTab) = nav.tab(tab)
            override fun onNew() = vm.planner.manual()
            override fun onWarnings() = nav.warnings()
            override fun onChange(row: LiveRecordingBrief) = vm.onChange(row)
            override fun onCancel(row: LiveRecordingBrief) = cancel(vm, row) { ask = it }
            override fun onProgramme(row: LiveRecordingBrief) {
                if (programme != null) programmeOpen = row.programmeRef
            }
            override fun onGuide() = nav.guide()
            override fun onNearEnd() = vm.onNearEnd()
            override fun onRetry() = vm.retry()
        },
        dialogs = { restore ->
            val plan by vm.planner.ui.collectAsStateWithLifecycle()
            val recurring = vm.recurring?.ui?.collectAsStateWithLifecycle()?.value
            val question = vm.ruleDialogs?.question?.collectAsStateWithLifecycle()?.value
            val series = tabVm?.series?.ui?.collectAsStateWithLifecycle()?.value
            val tabRecurring = tabVm?.recurring?.ui?.collectAsStateWithLifecycle()?.value
            val tabQuestion = tabVm?.dialogs?.question?.collectAsStateWithLifecycle()?.value
            RestoreAfter(ask != null || plan != null || recurring != null || question != null || series != null || tabRecurring != null || tabQuestion != null || programmeOpen != null, restore)
            programmeOpen?.let { ref -> programme?.invoke(ref) { programmeOpen = null } }
            PlannerHost(vm.planner, graph, live, onAbort = { row -> cancel(vm, row) { ask = it } }, recurring = vm.recurring)
            DeleteHost(ask, vm.writes, onDone = { ask = null })
            vm.recurring?.let { RecurringHost(it, graph, live, vm.planner, onEnd = { rule -> vm.ruleDialogs?.endRule(rule) }) }
            vm.ruleDialogs?.let { RuleQuestionHost(it) }
            if (tabVm != null) {
                SeriesHost(tabVm.series, onEnd = tabVm.dialogs::endRule)
                RecurringHost(tabVm.recurring, graph, live, null, onEnd = tabVm.dialogs::endRule)
                RuleQuestionHost(tabVm.dialogs)
            }
        },
        rules = rulesTab,
    )
}

/** «Nicht aufnehmen» of an appointment: of a rule LD-06 «Nur diesen Termin auslassen» or the whole rule (stage 6), else LD-06 of stage 5. */
private fun cancel(vm: LiveScheduledViewModel, row: LiveRecordingBrief, ask: (DeleteAsk) -> Unit) {
    val dialogs = vm.ruleDialogs
    if (dialogs != null && row.fromRule) dialogs.leaveOut(row) else ask(DeleteAsk(deleteQuestion(listOf(row)).copy(appointment = true), start = row.start, row = row))
}

/** LS-12 with its model, LD-07, LD-03 («Anderen Sender wählen») and LD-06. */
@Composable
internal fun WarningsPage(graph: TvGraph, nav: RecordingNav, repository: LiveRecordingRepository, live: LiveRepository, guide: Boolean, navigator: TvNavigator) {
    val vm = viewModel { LiveRecordingWarningsViewModel(graph.session, repository) }
    val state by vm.state.collectAsStateWithLifecycle()
    val candidates by vm.candidates.collectAsStateWithLifecycle()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
    RecordingMessages(vm.messages, graph, navigator)
    var ask by remember { mutableStateOf<DeleteAsk?>(null) }
    LiveWarningsScreen(
        state = state,
        candidates = candidates,
        guide = guide,
        events = object : LiveWarningsEvents {
            override fun onTab(tab: LiveTab) = nav.tab(tab)
            override fun onScheduled() = nav.scheduled()
            override fun onTidy() = nav.recordings()
            override fun onAcknowledge(row: LiveRecordingBrief, kind: com.slouchcat.core.api.generated.models.LiveWarningKind) = vm.onAcknowledge(row, listOf(kind))
            override fun onCandidates(row: LiveRecordingBrief) = vm.onCandidates(row)
            override fun onChoose(row: LiveRecordingBrief, ref: String) = vm.onChoose(row, ref)
            override fun onOtherChannel(row: LiveRecordingBrief) = vm.onOtherChannel(row)
            override fun onCancel(row: LiveRecordingBrief) {
                ask = DeleteAsk(deleteQuestion(listOf(row)).copy(appointment = true), start = row.start, row = row)
            }
            override fun onRetry() = vm.retry()
        },
        dialogs = { restore ->
            val plan by vm.planner.ui.collectAsStateWithLifecycle()
            RestoreAfter(ask != null || plan != null, restore)
            PlannerHost(vm.planner, graph, live)
            DeleteHost(ask, vm.writes, onDone = { ask = null })
        },
    )
}

/** LS-14 with its model and LD-06 («Mia sieht die Aufnahme danach nicht mehr.»). */
@Composable
internal fun ProfileRecordingsPage(graph: TvGraph, nav: RecordingNav, repository: LiveRecordingRepository, access: LiveRecordingAccess, guide: Boolean, navigator: TvNavigator, rules: LiveRuleRepository? = null) {
    val vm = viewModel { LiveProfileRecordingsViewModel(graph.session, repository, access.rights, rules) }
    val ruleOpen = vm.ruleDetails?.open?.collectAsStateWithLifecycle()?.value.orEmpty()
    val state by vm.state.collectAsStateWithLifecycle()
    val open by vm.open.collectAsStateWithLifecycle()
    val usage by vm.usage.collectAsStateWithLifecycle()
    val rights by access.rights.collectAsStateWithLifecycle()
    RecordingMessages(vm.messages, graph, navigator)
    var ask by remember { mutableStateOf<DeleteAsk?>(null) }
    LiveProfileRecordingsScreen(
        state = state,
        open = open,
        usage = usage,
        canPlay = rights.tv,
        inLive = rights.tv && rights.recordings,
        guide = guide,
        events = object : LiveProfileRecordingsEvents {
            override fun onTab(tab: LiveTab) = nav.tab(tab)
            override fun onOpenProfile(profileId: Long) = vm.onOpen(profileId)
            override fun onOpen(row: LiveRecordingBrief) = nav.recording(row.id)
            override fun onPlay(row: LiveRecordingBrief) = nav.play(row.id, LiveRecordingPlayRoute.START)
            override fun onDelete(row: LiveRecordingBrief, owner: String) {
                ask = DeleteAsk(vm.question(row), owner = owner, row = row)
            }
            override fun onRetry() = vm.retry()
            override fun onBack() = nav.back()
            override fun onOpenRule(rule: LiveRule) { vm.ruleDetails?.toggle(rule.id) }
        },
        dialogs = { restore ->
            RestoreAfter(ask != null, restore)
            DeleteHost(ask, vm.writes, onDone = { ask = null }, onDelete = { a -> a.row?.let(vm::onDelete) })
        },
        ruleOpen = ruleOpen,
    )
}

/**
 * The ● of the live player (`14` 4.10) with LD-04 ([instant]) and LD-01 to change the appointment
 * ([planner]); after a change the ● reads again. One per player page.
 */
class LivePlayerRecordViewModel(
    session: SessionManager,
    repository: LiveRecordingRepository,
    live: LiveRepository,
    rights: kotlinx.coroutines.flow.StateFlow<com.slouchcat.core.browse.live.LiveRecordingRights>,
    clock: () -> Long = System::currentTimeMillis,
) : ViewModel() {
    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()

    val button = com.slouchcat.core.browse.live.LiveRecordButtonModel(viewModelScope, session, repository, live, rights) { _messages.trySend(it) }
    val instant = LiveInstantRecorder(viewModelScope, session, repository, clock, { _messages.trySend(it) }) { button.started(it) }
    val planner = LiveRecordingPlanner(viewModelScope, session, repository, { _messages.trySend(it) }) { button.again() }
}

/**
 * The details of a programme opened with the key RECORD (`14` 4.13): LD-01 opens at once once the
 * programme is read. The guide provides it around its details.
 */
val LocalPlanOnOpen = androidx.compose.runtime.staticCompositionLocalOf { false }
