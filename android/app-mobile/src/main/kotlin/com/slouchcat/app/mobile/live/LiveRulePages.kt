package com.slouchcat.app.mobile.live

import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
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
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.browse.live.LivePlanTarget
import com.slouchcat.core.browse.live.LivePlanUi
import com.slouchcat.core.browse.live.LiveRecordMark
import com.slouchcat.core.browse.live.LiveRecordingAccess
import com.slouchcat.core.browse.live.LiveRecordingPlanner
import com.slouchcat.core.browse.live.LiveRecordingsViewModel
import com.slouchcat.core.browse.live.LiveRecurringPlanner
import com.slouchcat.core.browse.live.LiveRecurringPrefill
import com.slouchcat.core.browse.live.LiveRepeat
import com.slouchcat.core.browse.live.LiveRuleDialogs
import com.slouchcat.core.browse.live.LiveRuleMessage
import com.slouchcat.core.browse.live.LiveRulesViewModel
import com.slouchcat.core.browse.live.LiveSeriesLink
import com.slouchcat.core.browse.live.LiveSeriesMark
import com.slouchcat.core.browse.live.LiveSeriesPlanner
import com.slouchcat.core.browse.live.brief
import com.slouchcat.core.browse.live.seriesLink
import com.slouchcat.core.browse.live.seriesMark
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveRuleRepository
import com.slouchcat.core.session.SessionManager
import com.slouchcat.core.strings.R
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow

/*
 * The series and recurring recordings in the navigation of the phone app (concept 28 stage 6):
 * LS-11 tabs «Serien» and «Wiederkehrend», LS-08 of one stack, the dialogs LD-02, LD-03
 * «wiederkehrend» and LD-06 over every page that plans (LS-06 «Serie aufnehmen», LD-01 «Stattdessen
 * die Serie aufnehmen», LD-03 «Wiederholen»), with their models from `:core:browse`. On a server
 * before 1.53.0 every operation of the rules answers 404: no tab, no button, no link (AK-L-292).
 */

/**
 * The dialogs of the rules for a page that plans: LD-02 ([series]), LD-03 «wiederkehrend»
 * ([recurring]) and LD-06 of the rules ([dialogs]); their messages go to the page. [offer]
 * remembers which link LD-01 shows for a programme (Z-27).
 */
class LiveRulePlannerModel(session: SessionManager, rules: LiveRuleRepository, recordings: LiveRecordingRepository) : ViewModel() {
    private val _messages = Channel<LiveRuleMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRuleMessage> = _messages.receiveAsFlow()

    /** After the server took a rule: the page reads again. */
    var saved: () -> Unit = {}

    val series = LiveSeriesPlanner(viewModelScope, session, rules, recordings, { _messages.trySend(it) }) { saved() }
    val recurring = LiveRecurringPlanner(viewModelScope, session, rules, { _messages.trySend(it) }) { saved() }
    val dialogs = LiveRuleDialogs(viewModelScope, session, rules, { _messages.trySend(it) }) { saved() }

    private val _link = MutableStateFlow<Pair<String, LiveSeriesLink>?>(null)

    /** The link of LD-01 for the programme of that `ref` (Z-27). */
    val link: StateFlow<Pair<String, LiveSeriesLink>?> = _link.asStateFlow()

    /** LD-01 opens for [programme]: the link it shows comes from the programme's `actions` and `mine`. */
    fun offer(programme: LiveProgramme) {
        _link.value = programme.seriesLink()?.let { programme.ref to it }
    }

    /** LS-06 «Serie aufnehmen» (LD-02 for the programme) or «Serie geplant» (LD-02 to change the own rule). */
    fun onSeries(programme: LiveProgramme, mark: LiveSeriesMark) {
        when (mark) {
            LiveSeriesMark.Record -> series.plan(programme.brief(), programme.channel.name)
            is LiveSeriesMark.Planned -> series.change(mark.ruleId)
            LiveSeriesMark.None -> Unit
        }
    }
}

/** The record action of [programme] with the link of LD-01 to the series ([rules]); see [LivePlannerModel.onRecord]. */
fun LivePlannerModel.onRecord(programme: LiveProgramme, mark: LiveRecordMark, rules: LiveRulePlannerModel): Boolean {
    rules.offer(programme)
    return onRecord(programme, mark)
}

/**
 * LS-06 «Serie aufnehmen» (`14` 3.6, Z-19): only when the server offers it
 * (`actions.recordSeries`); «Serie geplant» filled when an own rule records the programme (opens
 * LD-02 to change it); nothing on a server before 1.53.0.
 */
@Composable
internal fun SeriesAction(programme: LiveProgramme, busy: Boolean, onSeries: (LiveProgramme, LiveSeriesMark) -> Unit, modifier: Modifier = Modifier) {
    val mark = programme.seriesMark()
    if (mark == LiveSeriesMark.None) return
    val planned = mark is LiveSeriesMark.Planned
    RoundVectorAction(
        RuleIcons.Series,
        stringResource(if (planned) R.string.live_rec_seriesPlanned else R.string.live_rec_series),
        on = planned,
        onClick = { onSeries(programme, mark) },
        enabled = !busy,
        spoken = stringResource(if (planned) R.string.live_rec_seriesPlannedLabel else R.string.live_rec_series),
        modifier = modifier.testTag(LiveRuleKeys.SERIES_ACTION),
    )
}

/**
 * What LD-01 and LD-03 «einmal» show of the rules (the slot of [PlanSheet]): LD-03 «Wiederholen»
 * (täglich, Mo–Fr, an Wochentagen open LD-03 «wiederkehrend» of [recurring] with the choices so
 * far), LD-01 the link «Stattdessen die Serie aufnehmen» to LD-02 of [series] when [link] names
 * the programme (Z-27).
 */
internal fun planExtra(
    planner: LiveRecordingPlanner,
    recurring: LiveRecurringPlanner,
    series: LiveSeriesPlanner?,
    link: StateFlow<Pair<String, LiveSeriesLink>?>?,
    zone: () -> java.time.ZoneId,
): @Composable (LivePlanUi, List<LiveChannel>) -> Unit = { ui, channels ->
    when (val target = ui.target) {
        is LivePlanTarget.Manual -> RepeatChips(LiveRepeat.Once, { repeat ->
            if (repeat != LiveRepeat.Once) {
                val name = channels.firstOrNull { it.id == ui.channelId }?.name
                // The name of «einmal» names one day; the recurring rule takes its own default.
                recurring.open(LiveRecurringPrefill.of(ui, name, repeat, zone()).copy(name = null))
                planner.close()
            }
        })
        is LivePlanTarget.Programme -> if (series != null && link != null) {
            val offered by link.collectAsStateWithLifecycle()
            offered?.takeIf { it.first == target.programme.ref }?.let { (_, kind) ->
                SeriesLinkButton(kind) {
                    planner.close()
                    series.plan(target.programme, target.channelName)
                }
            }
        }
        is LivePlanTarget.Change -> Unit
    }
}

/**
 * The dialogs of the rules over a page: LD-02 ([series]), LD-03 «wiederkehrend» ([recurring],
 * «einmal» goes back to [onOnce]) and LD-06 of the rules ([dialogs]); the danger link of a change
 * opens LD-06 «… beenden».
 */
@Composable
internal fun RuleSheets(
    app: AppScope,
    live: LiveRepository,
    series: LiveSeriesPlanner?,
    recurring: LiveRecurringPlanner?,
    dialogs: LiveRuleDialogs?,
    onOnce: ((Long?) -> Unit)? = null,
) {
    val end: ((LiveRule) -> Unit)? = dialogs?.let { d -> { rule: LiveRule -> series?.close(); recurring?.close(); d.endRule(rule) } }
    series?.let { planner ->
        val ui by planner.ui.collectAsStateWithLifecycle()
        ui?.let { SeriesSheet(it, planner, end) }
    }
    recurring?.let { planner ->
        val ui by planner.ui.collectAsStateWithLifecycle()
        val open = ui
        val (channels, search) = rememberChannelChoice(app, live, open != null)
        if (open != null) {
            RecurringSheet(open, planner, channels, search, onOnce = onOnce?.let { back -> { planner.close(); back(open.channelId) } }, onEnd = end)
        }
    }
    dialogs?.let { d ->
        val q by d.question.collectAsStateWithLifecycle()
        q?.let { RuleQuestionSheet(it, d) }
    }
}

/** [PlanSheetHost] with what LD-01 and LD-03 show of the rules ([rules]), and the dialogs of the rules over the page. */
@Composable
internal fun RulePlanSheetHost(app: AppScope, live: LiveRepository, planner: LiveRecordingPlanner, rules: LiveRulePlannerModel, onCancel: ((LiveRecordingBrief) -> Unit)? = null) {
    val zone = LocalLiveClock.current
    PlanSheetHost(app, live, planner, onCancel, extra = planExtra(planner, rules.recurring, rules.series, rules.link) { zone.zone() })
    RuleSheets(app, live, rules.series, rules.recurring, rules.dialogs, onOnce = { channel -> planner.manual(channel) })
}

/** How many series and recurring rules the profile has (the chips of LS-11); `null` each on a server without them (404). */
@Composable
internal fun rememberRuleCounts(app: AppScope, rules: LiveRuleRepository, again: Int): Pair<Int?, Int?> {
    var counts by remember { mutableStateOf<Pair<Int?, Int?>>(null to null) }
    LaunchedEffect(again) {
        val server = app.graph.session.server ?: return@LaunchedEffect
        val series = (rules.list(server, LiveRuleKind.SERIES, 0, 1) as? ApiResult.Ok)?.value?.total
        val recurring = (rules.list(server, LiveRuleKind.RECURRING, 0, 1) as? ApiResult.Ok)?.value?.total
        counts = series to recurring
    }
    return counts
}

/** Registers LS-11 «Serien» and «Wiederkehrend» and LS-08 of one stack. */
internal fun NavGraphBuilder.rulePages(
    app: AppScope,
    live: LiveRepository,
    recordings: LiveRecordingRepository,
    rules: LiveRuleRepository,
    rights: LiveRecordingAccess,
    guide: @Composable () -> Boolean,
    tab: (LiveTab) -> Unit,
) {
    val graph = app.graph
    val navigator = app.navigator
    val toProfiles: () -> Unit = { navigator.toProfiles() }

    composable<LiveRulesRoute> { entry ->
        val route = entry.toRoute<LiveRulesRoute>()
        val kind = route.ruleKind
        val vm = viewModel(key = "live-rules-${route.kind}") { LiveRulesViewModel(graph.session, rules, recordings, kind) }
        val plans = viewModel(key = "live-rules-planner") { LivePlannerModel(graph.session, recordings) }
        val list by vm.list.collectAsStateWithLifecycle()
        val open by vm.details.open.collectAsStateWithLifecycle()
        var again by remember { mutableIntStateOf(0) }
        plans.saved = { again++ }
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
            vm.onShown()
            again++
        }
        val (series, recurring) = rememberRuleCounts(app, rules, again)
        val snackbar = remember { SnackbarHostState() }
        ruleMessages(vm.messages, toProfiles, snackbar)
        recordingMessages(plans.messages, toProfiles, snackbar)
        WithRecordingsTab(rights) {
            LiveRulesScreen(
                kind = kind,
                list = list,
                open = open,
                series = series,
                recurring = recurring,
                guide = guide(),
                snackbar = snackbar,
                events = object : LiveRulesEvents {
                    override fun onTab(tab: LiveTab) = tab(tab)
                    override fun onScheduledTab(tab: ScheduledTab) = openScheduledTab(app, tab)
                    // «Neue Aufnahme»: LD-03 «wiederkehrend» on its tab, LD-03 «einmal» on the tab of the series.
                    override fun onNew() = if (kind == LiveRuleKind.RECURRING) vm.recurring.open() else plans.planner.manual()
                    override fun onToggle(rule: LiveRule) = vm.onOpen(rule)
                    override fun onEdit(rule: LiveRule) = vm.onEdit(rule)
                    override fun onEnd(rule: LiveRule) = vm.onEnd(rule)
                    override fun onClear(rule: LiveRule) = vm.onClearEpisodes(rule)
                    override fun onMore() = vm.onNearEnd()
                    override fun onRetry() = vm.retry()
                    override fun onGuide() = navigator.openTab(LiveGuideRoute, LIVE_AREA)
                },
            )
        }
        val zone = LocalLiveClock.current
        PlanSheetHost(app, live, plans.planner, extra = planExtra(plans.planner, vm.recurring, null, null) { zone.zone() })
        RuleSheets(app, live, vm.series, vm.recurring, vm.dialogs, onOnce = { channel -> plans.planner.manual(channel) })
    }

    composable<LiveRecordingSeriesRoute> { entry ->
        val route = entry.toRoute<LiveRecordingSeriesRoute>()
        val vm = viewModel { LiveRecordingsViewModel(graph.session, recordings, rights.rights, ruleId = route.ruleId) }
        val grid by vm.grid.collectAsStateWithLifecycle()
        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
        val snackbar = recordingMessages(vm.messages, toProfiles)
        LiveSeriesRecordingsScreen(
            title = grid.loaded.firstOrNull()?.ruleName ?: route.title,
            rows = grid,
            server = graph.session.server,
            snackbar = snackbar,
            events = object : LiveSeriesRecordingsEvents {
                override fun onBack() = navigator.back()
                override fun onOpen(row: LiveRecordingBrief) = navigator.navigate(LiveRecordingRoute(row.id))
                override fun onPlay(row: LiveRecordingBrief) {
                    val resume = row.actions.resume && row.progress?.let { it.positionMs > 0 && !it.watched } == true
                    navigator.navigate(LiveRecordingPlayRoute(row.id, if (resume) LiveRecordingPlayRoute.RESUME else LiveRecordingPlayRoute.START))
                }
                override fun onMore() = vm.onNearEnd()
                override fun onRetry() = vm.retry()
            },
        )
    }
}

/** A tab of LS-11: «Termine» is [LiveScheduledRoute], the rules [LiveRulesRoute]; the tab replaces the one shown, so Back leaves LS-11 at once. */
internal fun openScheduledTab(app: AppScope, tab: ScheduledTab) = when (tab) {
    ScheduledTab.Upcoming -> app.navigator.openTab(LiveScheduledRoute, LIVE_SCHEDULED_TABS)
    ScheduledTab.Series -> app.navigator.openTab(LiveRulesRoute.of(LiveRuleKind.SERIES), LIVE_SCHEDULED_TABS)
    ScheduledTab.Recurring -> app.navigator.openTab(LiveRulesRoute.of(LiveRuleKind.RECURRING), LIVE_SCHEDULED_TABS)
}
