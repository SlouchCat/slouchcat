package com.slouchcat.app.mobile.live

import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import androidx.navigation.toRoute
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveProfileRecordingsViewModel
import com.slouchcat.core.browse.live.LiveRecordMark
import com.slouchcat.core.browse.live.LiveRecordingAccess
import com.slouchcat.core.browse.live.LiveRecordingFilter
import com.slouchcat.core.browse.live.LiveRecordingMessage
import com.slouchcat.core.browse.live.LiveRecordingPlanner
import com.slouchcat.core.browse.live.LiveRecordingPlay
import com.slouchcat.core.browse.live.LiveRecordingViewModel
import com.slouchcat.core.browse.live.LiveRecordingWarningsViewModel
import com.slouchcat.core.browse.live.LiveRecordingsViewModel
import com.slouchcat.core.browse.live.LiveScheduledViewModel
import com.slouchcat.core.browse.live.brief
import com.slouchcat.core.browse.live.toBrief
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRecordingSort
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveRuleRepository
import com.slouchcat.core.browse.live.fromRule
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch

/*
 * The pages of the recordings in the navigation of the phone app (concept 28 stage 5): LS-08,
 * LS-09, LS-11, LS-12 and LS-14 with their models from `:core:browse`, the dialogs over them, and
 * the way to the profile picker after a replaced PIN (403 `profile_required`). Only while the server
 * says the profile has «Aufnahmen» (LS-14: «Aufnahmen meiner Profile») does an entry lead here; a
 * page reached without it answers 404 as «nicht mehr da».
 */

/**
 * A planner of LD-01 and LD-03 for a page that has none of its own (LS-08 «Neue Aufnahme», LS-06
 * and the sheets of the guide): its messages go to the page; [change] reads the appointment first.
 */
class LivePlannerModel(private val session: SessionManager, private val repository: LiveRecordingRepository) : ViewModel() {
    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()

    /** After the server took a plan: the page reads again. */
    var saved: () -> Unit = {}

    val planner = LiveRecordingPlanner(viewModelScope, session, repository, { _messages.trySend(it) }) { saved() }

    /** LD-01 to change the own appointment [recordingId] (`● Geplant`). */
    fun change(recordingId: String) {
        val server = session.server ?: return
        viewModelScope.launch {
            val answer = repository.get(server, recordingId)
            if (answer is ApiResult.Ok) planner.change(answer.value.toBrief())
        }
    }

    /** What the record action of [programme] does with [mark]; `true` when it opened a dialog, else the app opens [LiveRecordMark] itself. */
    fun onRecord(programme: LiveProgramme, mark: LiveRecordMark): Boolean = when (mark) {
        LiveRecordMark.Record -> {
            planner.plan(programme.brief(), programme.channel.name)
            true
        }
        is LiveRecordMark.Planned -> {
            change(mark.recordingId)
            true
        }
        else -> false
    }
}

/**
 * The recording side of the live player (`14` 4.10, LD-04): the ● ([button]), «Jetzt aufnehmen»
 * ([instant]) and LD-01 to change a planned one ([planner]); their messages for the player's snackbar.
 */
class LivePlayerRecording(
    session: SessionManager,
    recordings: LiveRecordingRepository,
    live: LiveRepository,
    rights: kotlinx.coroutines.flow.StateFlow<com.slouchcat.core.browse.live.LiveRecordingRights>,
    clock: () -> Long = System::currentTimeMillis,
) : ViewModel() {
    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()

    val button = com.slouchcat.core.browse.live.LiveRecordButtonModel(viewModelScope, session, recordings, live, rights) { _messages.trySend(it) }
    val instant = com.slouchcat.core.browse.live.LiveInstantRecorder(viewModelScope, session, recordings, clock, { _messages.trySend(it) }) { button.started(it) }
    val planner = LiveRecordingPlanner(viewModelScope, session, recordings, { _messages.trySend(it) }) { button.again() }
}

/** The short messages of a page of the recordings in a snackbar; «Wähle dein Profil nochmals» opens the profile picker. */
@Composable
internal fun recordingMessages(messages: Flow<LiveRecordingMessage>, onProfiles: () -> Unit, snackbar: SnackbarHostState = remember { SnackbarHostState() }): SnackbarHostState {
    val resources = LocalResources.current
    val context = LocalContext.current
    LaunchedEffect(messages) {
        val clock = deviceClock(context)
        messages.collect { message ->
            if (message == LiveRecordingMessage.ProfileRequired) onProfiles() else resources.liveRecordingText(message, clock)?.let { snackbar.showSnackbar(it) }
        }
    }
    return snackbar
}

/** The channels LD-03 offers: the first ones, then those of a search (number or name). */
@Composable
internal fun rememberChannelChoice(app: AppScope, live: LiveRepository, active: Boolean): Pair<List<LiveChannel>, (String) -> Unit> {
    var query by remember { mutableStateOf("") }
    var channels by remember { mutableStateOf<List<LiveChannel>>(emptyList()) }
    LaunchedEffect(active, query) {
        if (!active) return@LaunchedEffect
        if (query.isNotEmpty()) delay(SEARCH_PAUSE_MS)
        val server = app.graph.session.server ?: return@LaunchedEffect
        (live.channels(server, LiveQuery(text = query), 0, CHANNEL_PAGE) as? ApiResult.Ok)?.let { channels = it.value.items }
    }
    return channels to { text: String -> query = text }
}

/** LD-01 or LD-03 of [planner] over a page, with the channels of LD-03; «Aufnahme abbrechen» asks LD-06 ([onCancel]). */
@Composable
internal fun PlanSheetHost(
    app: AppScope,
    live: LiveRepository,
    planner: LiveRecordingPlanner,
    onCancel: ((LiveRecordingBrief) -> Unit)? = null,
    extra: (@Composable (com.slouchcat.core.browse.live.LivePlanUi, List<LiveChannel>) -> Unit)? = null,
) {
    val ui by planner.ui.collectAsStateWithLifecycle()
    val open = ui
    val (channels, search) = rememberChannelChoice(app, live, open != null)
    if (open == null) return
    val change = (open.target as? com.slouchcat.core.browse.live.LivePlanTarget.Change)?.recording
    PlanSheet(open, planner, channels, search, onCancelRecording = if (change != null && onCancel != null) ({
        planner.close()
        onCancel(change)
    }) else null, extra = extra?.let { e -> { e(open, channels) } })
}

/** Provides the tab «Aufnahmen» of the chip row while the profile has the right. */
@Composable
internal fun WithRecordingsTab(rights: LiveRecordingAccess, content: @Composable () -> Unit) {
    val r by rights.rights.collectAsStateWithLifecycle()
    CompositionLocalProvider(LocalLiveRecordingsTab provides r.recordings, content = content)
}

/** Registers LS-08, LS-09, LS-11, LS-12 and LS-14. */
internal fun NavGraphBuilder.recordingPages(
    app: AppScope,
    live: LiveRepository,
    repository: LiveRecordingRepository,
    rights: LiveRecordingAccess,
    guide: @Composable () -> Boolean,
    tab: (LiveTab) -> Unit,
    /** Stage 6: the series and recurring rules (contract 1.53.0); `null` leaves the pages as in stage 5. */
    rules: LiveRuleRepository? = null,
) {
    val graph = app.graph
    val navigator = app.navigator
    val toProfiles: () -> Unit = { navigator.toProfiles() }
    val play: (String, String) -> Unit = { id, from -> navigator.navigate(LiveRecordingPlayRoute(id, from)) }
    val playRow: (LiveRecordingBrief) -> Unit = { row ->
        val resume = row.actions.resume && row.progress?.let { it.positionMs > 0 && !it.watched } == true
        play(row.id, if (resume) LiveRecordingPlayRoute.RESUME else LiveRecordingPlayRoute.START)
    }

    composable<LiveRecordingsRoute> { entry ->
        val route = entry.toRoute<LiveRecordingsRoute>()
        val sort = LiveRecordingSort.entries.firstOrNull { it.name == route.sort } ?: LiveRecordingSort.Newest
        val vm = viewModel { LiveRecordingsViewModel(graph.session, repository, rights.rights, initialSort = sort) }
        val plans = viewModel(key = "live-recordings-planner") { LivePlannerModel(graph.session, repository) }
        plans.saved = vm::retry
        val rulePlans = rules?.let { r -> viewModel(key = "live-recordings-rules") { LiveRulePlannerModel(graph.session, r, repository) } }
        val ui by vm.ui.collectAsStateWithLifecycle()
        val running by vm.running.collectAsStateWithLifecycle()
        val grid by vm.grid.collectAsStateWithLifecycle()
        val failed by vm.failed.collectAsStateWithLifecycle()
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
        val snackbar = recordingMessages(vm.messages, toProfiles)
        recordingMessages(plans.messages, toProfiles, snackbar)
        WithRecordingsTab(rights) {
            LiveRecordingsScreen(
                ui = ui,
                running = running,
                grid = grid,
                failed = failed,
                server = graph.session.server,
                guide = guide(),
                snackbar = snackbar,
                // Stage 6: the stacks of the rules («‹Testserie› · 6 Folgen») lead to the list of one stack.
                onSeries = { s -> navigator.navigate(LiveRecordingSeriesRoute(s.ruleId, s.title)) },
                events = object : LiveRecordingsEvents {
                    override fun onTab(tab: LiveTab) = tab(tab)
                    override fun onOpen(row: LiveRecordingBrief) = navigator.navigate(LiveRecordingRoute(row.id))
                    override fun onPlay(row: LiveRecordingBrief) = playRow(row)
                    override fun onScheduled() = navigator.navigate(LiveScheduledRoute)
                    override fun onNew() = plans.planner.manual()
                    override fun onProfiles() = navigator.navigate(LiveProfileRecordingsRoute)
                    override fun onFilter(filter: LiveRecordingFilter) = vm.onFilter(filter)
                    override fun onSort(sort: LiveRecordingSort) = vm.onSort(sort)
                    override fun onChoose() = vm.onChoose()
                    override fun onToggle(id: String) = vm.onToggle(id)
                    override fun chosenQuestion(): LiveDeleteQuestion = vm.chosenQuestion()
                    override fun onDelete(question: LiveDeleteQuestion) = vm.onDelete(question)
                    override fun onStop(row: LiveRecordingBrief) {
                        vm.writes.stop(row.id)
                    }
                    override fun onStopAndDelete(row: LiveRecordingBrief) {
                        vm.writes.stopAndDelete(row.id)
                    }
                    override fun onMore() = vm.onNearEnd()
                    override fun onMoreFailed() = vm.onNearEndFailed()
                    override fun onRetry() = vm.retry()
                    override fun onGuide() = navigator.openTab(LiveGuideRoute, LIVE_AREA)
                },
            )
        }
        if (rulePlans != null) {
            RuleMessages(rulePlans.messages, toProfiles, snackbar)
            RulePlanSheetHost(app, live, plans.planner, rulePlans)
        } else {
            PlanSheetHost(app, live, plans.planner)
        }
    }

    composable<LiveRecordingRoute> { entry ->
        val route = entry.toRoute<LiveRecordingRoute>()
        val vm = viewModel { LiveRecordingViewModel(graph.session, repository, route.id) }
        val state by vm.state.collectAsStateWithLifecycle()
        val gone by vm.gone.collectAsStateWithLifecycle()
        val busy by vm.writes.busy.collectAsStateWithLifecycle()
        val r by rights.rights.collectAsStateWithLifecycle()
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
        LaunchedEffect(gone) { if (gone) navigator.back() }
        val snackbar = recordingMessages(vm.messages, toProfiles)
        // Stage 6: «Herkunft» of an own recording of a rule leads to its tab of LS-11.
        val own = (state as? com.slouchcat.core.media.Loadable.Ready)?.value?.recording?.ownedByOtherProfile == null
        // The body keeps the indentation of stage 5, so its later fixes merge cleanly.
        CompositionLocalProvider(LocalRuleOriginLink provides if (rules != null && r.recordings && own) ({ kind -> navigator.navigate(LiveRulesRoute.of(kind)) }) else null) {
        LiveRecordingScreen(
            state = state,
            busy = busy.isNotEmpty(),
            server = graph.session.server,
            // Another profile's recording plays only with the own «Live-TV» (A-12, DR-03).
            canPlay = r.tv,
            snackbar = snackbar,
            events = object : LiveRecordingEvents {
                override fun onBack() = navigator.back()
                override fun onPlay(from: String) = play(route.id, from)
                override fun onStop() {
                    vm.onStop()
                }
                override fun onStopAndDelete() = vm.onStopAndDelete()
                override fun onDelete() = vm.onDelete()
                override fun onRetention(choice: LiveRetentionSuggestion) {
                    vm.onRetention(choice)
                }
                override fun onKeep(ui: com.slouchcat.core.browse.live.LiveRetentionUi) {
                    vm.onRetention(ui.days, ui.keep)
                }
                override fun onExtend() {
                    vm.onExtend()
                }
                override fun onRetry() = vm.retry()
            },
        )
        }
    }

    composable<LiveScheduledRoute> {
        val vm = viewModel { LiveScheduledViewModel(graph.session, repository, rules = rules) }
        val ui by vm.ui.collectAsStateWithLifecycle()
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
        val snackbar = recordingMessages(vm.messages, toProfiles)
        RuleMessages(vm.ruleMessages, toProfiles, snackbar)
        val ruleDialogs = vm.ruleDialogs
        // Stage 6: «Abbrechen» of an appointment of a rule asks «Nur diesen Termin auslassen» or the whole rule (LD-06).
        val leaveOut: (LiveRecordingBrief) -> Boolean = { row ->
            if (ruleDialogs != null && row.fromRule) {
                ruleDialogs.leaveOut(row)
                true
            } else {
                false
            }
        }
        WithRecordingsTab(rights) {
            LiveScheduledScreen(
                ui = ui,
                guide = guide(),
                snackbar = snackbar,
                tabs = { ScheduledTabs(ScheduledTab.Upcoming, ui.seriesCount, ui.recurringCount, { openScheduledTab(app, it) }) },
                onRuleCancel = leaveOut,
                events = object : LiveScheduledEvents {
                    override fun onTab(tab: LiveTab) = tab(tab)
                    override fun onChange(row: LiveRecordingBrief) = vm.onChange(row)
                    override fun onCancel(row: LiveRecordingBrief) {
                        vm.onCancel(row)
                    }
                    override fun onNew() = vm.planner.manual()
                    override fun onWarnings() = navigator.navigate(LiveWarningsRoute)
                    override fun onMore() = vm.onNearEnd()
                    override fun onRetry() = vm.retry()
                    override fun onGuide() = navigator.openTab(LiveGuideRoute, LIVE_AREA)
                },
            )
        }
        val recurring = vm.recurring
        if (recurring != null) {
            val zone = LocalLiveClock.current
            PlanSheetHost(app, live, vm.planner, onCancel = { if (!leaveOut(it)) vm.onCancel(it) }, extra = planExtra(vm.planner, recurring, null, null) { zone.zone() })
            RuleSheets(app, live, null, recurring, ruleDialogs, onOnce = { channel -> vm.planner.manual(channel) })
        } else {
            PlanSheetHost(app, live, vm.planner, onCancel = { vm.onCancel(it) })
        }
    }

    composable<LiveWarningsRoute> {
        val vm = viewModel { LiveRecordingWarningsViewModel(graph.session, repository) }
        val state by vm.state.collectAsStateWithLifecycle()
        val candidates by vm.candidates.collectAsStateWithLifecycle()
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
        val snackbar = recordingMessages(vm.messages, toProfiles)
        LiveWarningsScreen(
            state = state,
            candidates = candidates,
            snackbar = snackbar,
            events = object : LiveWarningsEvents {
                override fun onBack() = navigator.back()
                override fun onAcknowledge(row: LiveRecordingBrief, kinds: List<LiveWarningKind>) = vm.onAcknowledge(row, kinds)
                override fun onCandidates(row: LiveRecordingBrief) = vm.onCandidates(row)
                override fun onChoose(row: LiveRecordingBrief, ref: String) = vm.onChoose(row, ref)
                override fun onCancel(row: LiveRecordingBrief) {
                    vm.onCancel(row)
                }
                override fun onOtherChannel(row: LiveRecordingBrief) = vm.onOtherChannel(row)
                override fun onTidy() = navigator.navigate(LiveRecordingsRoute(sort = LiveRecordingSort.Size.name))
                override fun onScheduled() = navigator.navigate(LiveScheduledRoute)
                override fun onRetry() = vm.retry()
            },
        )
        PlanSheetHost(app, live, vm.planner)
    }

    composable<LiveProfileRecordingsRoute> {
        val vm = viewModel { LiveProfileRecordingsViewModel(graph.session, repository, rights.rights, rules) }
        val state by vm.state.collectAsStateWithLifecycle()
        val open by vm.open.collectAsStateWithLifecycle()
        val usage by vm.usage.collectAsStateWithLifecycle()
        val r by rights.rights.collectAsStateWithLifecycle()
        val snackbar = recordingMessages(vm.messages, toProfiles)
        // Stage 6: the rules of an opened profile, read only (E-28-43 (B)).
        val ruleOpen = vm.ruleDetails?.open?.collectAsStateWithLifecycle()
        LiveProfileRecordingsScreen(
            rules = vm.ruleDetails?.let { d -> ProfileRules(ruleOpen?.value.orEmpty()) { rule -> d.toggle(rule.id) } },
            state = state,
            open = open,
            usage = usage,
            canPlay = r.tv,
            server = graph.session.server,
            snackbar = snackbar,
            events = object : LiveProfileRecordingsEvents {
                override fun onBack() = navigator.back()
                override fun onOpen(profileId: Long) = vm.onOpen(profileId)
                override fun onPlay(row: LiveRecordingBrief) = play(row.id, LiveRecordingPlayRoute.START)
                override fun onDelete(row: LiveRecordingBrief) {
                    vm.onDelete(row)
                }
                override fun onRetry() = vm.retry()
                override fun onOpenRecording(row: LiveRecordingBrief) = navigator.navigate(LiveRecordingRoute(row.id))
            },
        )
    }
}

private const val SEARCH_PAUSE_MS = 300L
private const val CHANNEL_PAGE = 50
