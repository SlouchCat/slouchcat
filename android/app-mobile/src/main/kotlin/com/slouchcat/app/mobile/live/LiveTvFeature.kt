package com.slouchcat.app.mobile.live

import com.slouchcat.core.browse.live.dueReminder
import com.slouchcat.core.browse.live.LiveReminderWatch
import android.content.Context
import androidx.activity.compose.LocalActivity
import androidx.annotation.OptIn
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.media3.common.util.UnstableApi
import androidx.navigation.NavDestination.Companion.hasRoute
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import androidx.navigation.toRoute
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.common.SignOutStep
import com.slouchcat.app.mobile.player.VideoSurface
import com.slouchcat.app.mobile.shell.AppLink
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.app.mobile.shell.Feature
import com.slouchcat.app.mobile.shell.Label
import com.slouchcat.app.mobile.shell.MediaEntries
import com.slouchcat.app.mobile.shell.MediaEntry
import com.slouchcat.app.mobile.shell.MediaSection
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.api.generated.models.SessionInfo
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.browse.live.LiveChannelsViewModel
import com.slouchcat.core.browse.live.LiveDayViewModel
import com.slouchcat.core.browse.live.LiveGuideMessage
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.LiveGuideViewModel
import com.slouchcat.core.browse.live.LiveProgrammeViewModel
import com.slouchcat.core.browse.live.LiveRemindersViewModel
import com.slouchcat.core.browse.live.LiveSearchViewModel
import com.slouchcat.core.browse.live.LiveFavoritesViewModel
import com.slouchcat.core.browse.live.LiveListMessage
import com.slouchcat.core.browse.live.LiveStartViewModel
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.media.LiveAccess
import com.slouchcat.core.media.data.ApiLiveRepository
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.ApiLiveServer
import com.slouchcat.core.player.DataStoreDeviceSettingsStore
import com.slouchcat.core.player.DeviceFactsReader
import com.slouchcat.core.player.DeviceType
import com.slouchcat.core.player.DataStoreLiveAskStore
import com.slouchcat.core.player.LiveController
import com.slouchcat.core.player.LivePosition
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.LiveServer
import com.slouchcat.core.player.Media3Engine
import com.slouchcat.core.player.PlayerEngine
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.browse.live.LiveRecordButton
import com.slouchcat.core.browse.live.LiveRecordMark
import com.slouchcat.core.browse.live.LiveRecordingAccess
import com.slouchcat.core.media.data.ApiLiveRecordingRepository
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.player.ApiRecordingServer
import com.slouchcat.core.player.LiveShiftRules
import com.slouchcat.core.player.RecordingController
import com.slouchcat.core.player.RecordingServer
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.onStart
import kotlinx.coroutines.joinAll
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.HttpUrl
import android.text.format.DateFormat
import java.util.Collections
import java.util.Date
import java.util.TimeZone
import java.util.WeakHashMap

/**
 * Live-TV in the phone app, stage 1a (concept 28 `14` 1.1, 3.1 to 3.3, 4.5 to 4.12; mockup
 * `docs/planning/mockups/28-live-tv/handy`): the entry «Live-TV» in the media choice, group
 * «Medien», right after Webradio (`order` 95) with the number of channels, only while the active
 * profile has the right (`SessionInfo.live.tv`; without it no entry and no hint, `14` 0
 * Grundsatz 1; the bottom bar stays as it is); the pages LS-01 Start, LS-02 Sender, LS-03 Meine
 * Sender with the chip row of the area, and the player LS-07 (without the shell, without timeshift
 * and recording). Starting live TV ends the radio and an audiobook (LS-25, as the video player);
 * leaving the player ends the session, the app in the background ends it after 30 s (`14` 4.5,
 * AK-L-319); a profile change or a sign-out ends it first.
 *
 * [repository], [server], [engine], [rights], [capabilities]: tests bring fakes.
 */
@OptIn(UnstableApi::class)
class LiveTvFeature(
    private val repository: (AppGraph) -> LiveRepository = { graph -> ApiLiveRepository(graph.api, graph.http) },
    private val server: (AppGraph) -> LiveServer = { graph -> ApiLiveServer(graph.api, graph.http) { graph.session.server } },
    /** One player for every switch of a page; no media session: no sound in the background (`05` 5.3). */
    private val engine: (Context, AppGraph) -> PlayerEngine = { context, graph -> Media3Engine(context, graph.http, withSession = false) },
    private val rights: (AppGraph) -> suspend (HttpUrl) -> ApiResult<SessionInfo> = { graph -> { address -> graph.auth.session(address) } },
    /** Stage 5: the recordings of the profile (contract 1.52.0). */
    private val recordings: (AppGraph) -> LiveRecordingRepository = { graph -> ApiLiveRecordingRepository(graph.api, graph.http) },
    /** Stage 5: the live sessions of kind `recording` (LS-10). */
    private val recordingServer: (AppGraph) -> RecordingServer = { graph -> ApiRecordingServer(graph.api, graph.http) { graph.session.server } },
    /** Stage 6: the series and recurring rules of the profile (contract 1.53.0). */
    private val rules: (AppGraph) -> com.slouchcat.core.media.data.LiveRuleRepository = { graph -> com.slouchcat.core.media.data.ApiLiveRuleRepository(graph.api, graph.http) },
    /** The capabilities in TS (T-14); tests bring fixed ones. */
    private val capabilities: (Context, AppGraph) -> suspend () -> PlaybackCapabilities? = { context, _ ->
        {
            withContext(Dispatchers.Default) {
                val tablet = context.resources.configuration.smallestScreenWidthDp >= TABLET_DP
                LiveRules.capabilities(
                    DeviceFactsReader(context).read(if (tablet) DeviceType.Tablet else DeviceType.Phone),
                    DataStoreDeviceSettingsStore(context).settings.first().audio,
                )
            }
        }
    },
) : Feature {
    private val accesses = Collections.synchronizedMap(WeakHashMap<AppGraph, LiveAccess>())
    private val sessions = Collections.synchronizedMap(WeakHashMap<AppGraph, LiveSessions>())
    private val recordingAccesses = Collections.synchronizedMap(WeakHashMap<AppGraph, LiveRecordingAccess>())
    private val recordingRepositories = Collections.synchronizedMap(WeakHashMap<AppGraph, LiveRecordingRepository>())

    /** Stage 5: what the profile may do with recordings (`SessionInfo.live.recordings`, `profileRecordings`). */
    fun recordingAccessOf(graph: AppGraph): LiveRecordingAccess = recordingAccesses.getOrPut(graph) {
        LiveRecordingAccess(graph.session, graph.scope, rights(graph))
    }

    private fun recordingsOf(graph: AppGraph): LiveRecordingRepository = recordingRepositories.getOrPut(graph) { recordings(graph) }

    private val ruleRepositories = Collections.synchronizedMap(WeakHashMap<AppGraph, com.slouchcat.core.media.data.LiveRuleRepository>())

    private fun rulesOf(graph: AppGraph): com.slouchcat.core.media.data.LiveRuleRepository = ruleRepositories.getOrPut(graph) { rules(graph) }

    /** The right and, since stage 2, whether the server has the programme guide (`LiveHome.epgAvailable`). */
    fun accessOf(graph: AppGraph): LiveAccess = accesses.getOrPut(graph) {
        val live = repository(graph)
        LiveAccess(graph.session, graph.scope, { address -> live.home(address) }, rights(graph))
    }

    private fun sessionsOf(graph: AppGraph): LiveSessions = sessions.getOrPut(graph) { LiveSessions(graph) }

    override val fullScreen = setOf(LiveWatchRoute::class, LiveRecordingPlayRoute::class)

    override val media = listOf(
        MediaEntries {
            listOf(
                MediaEntry(
                    key = KEY,
                    section = MediaSection.Media,
                    order = ORDER,
                    label = Label.Res(R.string.live_nav_title),
                    icon = SlouchcatIcon.Tv,
                    route = LiveStartRoute,
                    liveCount = ::channelCount,
                    // Read again each time the app comes back: the primary profile may have switched it.
                    visible = { graph ->
                        accessOf(graph).let { access ->
                            access.tv.onStart {
                                access.refresh()
                                recordingAccessOf(graph).refresh()
                            }
                        }
                    },
                    isCurrent = { entry -> LIVE_ROUTES.any { @Suppress("UNCHECKED_CAST") entry.destination.hasRoute(it as kotlin.reflect.KClass<Any>) } },
                ),
            )
        },
    )

    /** How many channels the profile sees (the end of the entry, mockup «16 Sender»); `null` until known. */
    private fun channelCount(graph: AppGraph): Flow<Int?> = flow {
        emit(null)
        val address = graph.session.server ?: return@flow
        (repository(graph).channels(address, LiveQuery(), 0, 1) as? ApiResult.Ok)?.let { emit(it.value.total) }
    }

    /**
     * The band of a due reminder over every page (`14` 3.13), only with the right and on a server
     * with the guide; «Einschalten» tunes the channel (in place of a player that runs).
     */
    override val banner: @Composable (AppScope) -> Unit = { app -> ReminderBand(app) }

    @Composable
    private fun ReminderBand(app: AppScope) {
        val graph = app.graph
        val access = accessOf(graph)
        val tv by access.tv.collectAsStateWithLifecycle()
        val guide by access.guide.collectAsStateWithLifecycle()
        val active = tv && guide
        val watch = remember(graph) { LiveReminderWatch(repository(graph)) { graph.session.server } }
        val bell by graph.media.unreadCount.count.collectAsStateWithLifecycle()
        // When the app comes to the front, when the bell changes (a push arrived) and every few minutes.
        var started by remember { mutableIntStateOf(0) }
        LifecycleEventEffect(Lifecycle.Event.ON_START) { started++ }
        LaunchedEffect(active, bell, started) { if (active) watch.refresh() }
        RefreshEvery(watch, active)
        if (!active) return
        val reminders by watch.reminders.collectAsStateWithLifecycle()
        val dismissed by watch.dismissed.collectAsStateWithLifecycle()
        val now = rememberNow()
        LiveReminderBandHost(
            dueReminder(reminders, now, dismissed),
            now,
            onWatch = { reminder ->
                watch.dismiss(reminder)
                app.navigator.openTab(LiveWatchRoute(reminder.channel.id), setOf(LiveWatchRoute::class))
            },
            onClose = watch::dismiss,
        )
    }

    /**
     * The links of the push messages of reminders (`notify` stage 2): `live/reminders` and
     * `live/programs/<ref>`, since stage 5 of the recordings `live/recordings` and
     * `live/recordings/<id>`, each above the start page of the area, so Back leads out.
     */
    override fun link(address: String): AppLink? {
        val path = address.removePrefix("/").substringBefore('?').trimEnd('/')
        return when {
            path == "live/reminders" -> AppLink(START_TARGET, listOf(LiveStartRoute, LiveRemindersRoute))
            // Stage 5 (`notify` of the recordings): the own recordings, or one recording above them.
            path == "live/recordings" -> AppLink(START_TARGET, listOf(LiveStartRoute, LiveRecordingsRoute()))
            path == "live/recordings/profiles" -> AppLink(START_TARGET, listOf(LiveStartRoute, LiveProfileRecordingsRoute))
            path.startsWith(RECORDINGS) && path.length > RECORDINGS.length && '/' !in path.removePrefix(RECORDINGS) ->
                AppLink(START_TARGET, listOf(LiveStartRoute, LiveRecordingsRoute(), LiveRecordingRoute(path.removePrefix(RECORDINGS))))
            path.startsWith(PROGRAMMES) && path.length > PROGRAMMES.length && '/' !in path.removePrefix(PROGRAMMES) ->
                AppLink(START_TARGET, listOf(LiveStartRoute, LiveProgrammeRoute(path.removePrefix(PROGRAMMES))))
            else -> null
        }
    }

    override fun NavGraphBuilder.register(app: AppScope) {
        val graph = app.graph
        val navigator = app.navigator
        val tab: (LiveTab) -> Unit = { tab ->
            when (tab) {
                LiveTab.Start -> navigator.openTab(LiveStartRoute, LIVE_AREA)
                LiveTab.Channels -> navigator.openTab(LiveChannelsRoute(), LIVE_AREA)
                LiveTab.Guide -> navigator.openTab(LiveGuideRoute, LIVE_AREA)
                LiveTab.Recordings -> navigator.openTab(LiveRecordingsRoute(), LIVE_AREA)
                LiveTab.Reminders -> navigator.openTab(LiveRemindersRoute, LIVE_AREA)
            }
        }
        val watch: (LiveChannel, LiveZapList) -> Unit = { channel, list -> navigator.navigate(LiveWatchRoute.of(channel.id, list)) }
        val access = accessOf(graph)
        val details: (String) -> Unit = { ref -> navigator.navigate(LiveProgrammeRoute(ref)) }
        val channelProgramme: (LiveChannel) -> Unit = { channel -> navigator.navigate(LiveDayRoute(channel.id)) }
        val recordingAccess = recordingAccessOf(graph)
        val toProfiles: () -> Unit = { navigator.toProfiles() }
        /** «Nimmt auf» and «Deine Aufnahme ansehen» of a programme lead to the recording (LS-09). */
        val toRecording: (LiveRecordMark) -> Unit = { mark ->
            when (mark) {
                is LiveRecordMark.Recording -> navigator.navigate(LiveRecordingRoute(mark.recordingId))
                is LiveRecordMark.Recorded -> navigator.navigate(LiveRecordingRoute(mark.recordingId))
                else -> Unit
            }
        }
        /**
         * The sheet of a programme over a page ([ref] `null`: none open), with its own model per
         * programme; its messages go to [snackbar]. Since stage 5 «Aufnehmen» of the sheet opens LD-01
         * over the page (the sheet is gone by then).
         */
        val sheet: @Composable (String?, SnackbarHostState, () -> Unit) -> Unit = { ref, snackbar, close ->
            val plans = viewModel(key = "live-sheet-planner") { LivePlannerModel(graph.session, recordingsOf(graph)) }
            val rulePlans = viewModel(key = "live-sheet-rules") { LiveRulePlannerModel(graph.session, rulesOf(graph), recordingsOf(graph)) }
            recordingMessages(plans.messages, toProfiles, snackbar)
            RuleMessages(rulePlans.messages, toProfiles, snackbar)
            if (ref != null) {
                ProgrammeSheetHost(graph, repository(graph), ref, snackbar, close, onWatch = { watch(it, LiveZapList.All) }, onDetails = details, onChannel = channelProgramme, onRecord = { programme, mark ->
                    if (!plans.onRecord(programme, mark, rulePlans)) toRecording(mark)
                })
            }
            RulePlanSheetHost(app, repository(graph), plans.planner, rulePlans)
        }

        composable<LiveStartRoute> {
            val vm = viewModel { LiveStartViewModel(graph.session, repository(graph)) }
            val state by vm.state.collectAsStateWithLifecycle()
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            val snackbar = listMessages(vm.messages)
            WithRecordingsTab(recordingAccess) {
                LiveStartScreen(
                    state = state,
                    server = graph.session.server,
                    events = object : LiveStartEvents {
                        override fun onTab(tab: LiveTab) = tab(tab)
                        override fun onWatch(channel: LiveChannel, list: LiveZapList) = watch(channel, list)
                        override fun onClearRecent() = vm.onClearRecent()
                        override fun onFavorites() = navigator.navigate(LiveFavoritesRoute)
                        override fun onRetry() = vm.retry()
                        override fun onOpen(ref: String) = details(ref)
                        override fun onGenre(genre: String) = navigator.navigate(LiveSearchRoute(genre = genre, now = true))
                        override fun onRecordings() = navigator.openTab(LiveRecordingsRoute(), LIVE_AREA)
                        override fun onScheduled() = navigator.navigate(LiveScheduledRoute)
                        override fun onWarnings() = navigator.navigate(LiveWarningsRoute)
                    },
                    snackbar = snackbar,
                )
            }
        }
        composable<LiveChannelsRoute> { entry ->
            val route = entry.toRoute<LiveChannelsRoute>()
            val vm = viewModel { LiveChannelsViewModel(graph.session, repository(graph), route.query, route.groupName) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            val channels by vm.channels.collectAsStateWithLifecycle()
            val guide by access.guide.collectAsStateWithLifecycle()
            val snackbar = listMessages(vm.messages)
            WithRecordingsTab(recordingAccess) {
                LiveChannelsScreen(
                    guide = guide,
                    ui = ui,
                    channels = channels,
                    server = graph.session.server,
                    events = object : LiveChannelsEvents {
                        override fun onTab(tab: LiveTab) = tab(tab)
                        override fun onSearch(text: String) = vm.onSearch(text)
                        override fun onCountry(code: String?) = vm.onCountry(code)
                        override fun onLanguage(code: String?) = vm.onLanguage(code)
                        override fun onList(list: LiveZapList) = vm.onList(list)
                        override fun onClear() = vm.onClear()
                        override fun onFavorite(channel: LiveChannel) = vm.onFavorite(channel)
                        // The zap list is the current filtering (`14` 3.2), a group alone zaps through the group (`14` 4.8).
                        override fun onWatch(channel: LiveChannel) = watch(channel, vm.zapList())
                        override fun onNearEnd() = vm.onNearEnd()
                        override fun onRetry() = vm.retry()
                        override fun onChannelProgramme(channel: LiveChannel) = channelProgramme(channel)
                        override fun onDetails(ref: String) = details(ref)
                    },
                    snackbar = snackbar,
                )
            }
        }
        composable<LiveFavoritesRoute> {
            val vm = viewModel { LiveFavoritesViewModel(graph.session, repository(graph)) }
            val state by vm.state.collectAsStateWithLifecycle()
            val arrange by vm.arrange.collectAsStateWithLifecycle()
            val guide by access.guide.collectAsStateWithLifecycle()
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            val snackbar = listMessages(vm.messages)
            WithRecordingsTab(recordingAccess) {
                LiveFavoritesScreen(
                    guide = guide,
                    state = state,
                    arrange = arrange,
                    server = graph.session.server,
                    events = object : LiveFavoritesEvents {
                        override fun onTab(tab: LiveTab) = tab(tab)
                        override fun onArrange() = vm.onArrange()

                        // A step of the phone: pick the row up, move it one place, put it down (the core's arranging of the TV).
                        override fun onStep(channel: LiveChannel, direction: Int) {
                            vm.onPick(channel.id)
                            vm.onMove(direction)
                            vm.onPick(channel.id)
                        }
                        override fun onRemove(channel: LiveChannel) = vm.onRemove(channel)
                        override fun onWatch(channel: LiveChannel) = watch(channel, LiveZapList.Favorites)
                        override fun onChannels() = navigator.openTab(LiveChannelsRoute(), LIVE_AREA)
                        override fun onRetry() = vm.retry()
                    },
                    snackbar = snackbar,
                )
            }
        }
        composable<LiveGuideRoute> {
            val vm = viewModel { LiveGuideViewModel(graph.session, repository(graph), spanMinutes = PHONE_GUIDE_SPAN_MINUTES) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            var at by rememberSaveable { mutableStateOf<Long?>(null) }
            var menu by rememberSaveable { mutableStateOf<String?>(null) }
            val snackbar = guideMessages(vm.messages)
            WithRecordingsTab(recordingAccess) {
                LiveGuideScreen(
                    ui = ui,
                    at = at,
                    server = graph.session.server,
                    events = guideEvents(vm, ui, onAt = { at = it }, onTab = tab, onWatch = { watch(it, ui.list) }, onOpen = details, onMenu = { menu = it }, onSearch = { navigator.navigate(LiveSearchRoute()) }),
                    snackbar = snackbar,
                )
            }
            sheet(menu, snackbar) { menu = null }
        }
        composable<LiveSearchRoute> { entry ->
            val route = entry.toRoute<LiveSearchRoute>()
            val vm = viewModel { LiveSearchViewModel(graph.session, repository(graph), route.query) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            var menu by rememberSaveable { mutableStateOf<String?>(null) }
            val snackbar = remember { SnackbarHostState() }
            LiveSearchScreen(
                ui = ui,
                server = graph.session.server,
                events = object : LiveSearchEvents {
                    override fun onBack() = navigator.back()
                    override fun onText(text: String) = vm.onText(text)
                    override fun onWhen(whenStarts: LiveWhen) = vm.onWhen(whenStarts)
                    override fun onGenre(genre: String?) = vm.onGenre(genre)
                    override fun onList(list: LiveZapList) = vm.onList(list)
                    override fun onOpen(ref: String) = details(ref)
                    override fun onMenu(ref: String) { menu = ref }
                    override fun onWatch(channel: LiveChannel) = watch(channel, LiveZapList.All)
                    override fun onRetry() = vm.retry()
                },
                snackbar = snackbar,
            )
            sheet(menu, snackbar) { menu = null }
        }
        composable<LiveProgrammeRoute> { entry ->
            val route = entry.toRoute<LiveProgrammeRoute>()
            val vm = viewModel { LiveProgrammeViewModel(graph.session, repository(graph), route.ref) }
            val plans = viewModel(key = "live-programme-planner") { LivePlannerModel(graph.session, recordingsOf(graph)) }
            plans.saved = vm::retry
            val rulePlans = viewModel(key = "live-programme-rules") { LiveRulePlannerModel(graph.session, rulesOf(graph), recordingsOf(graph)) }
            rulePlans.saved = vm::retry
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            val state by vm.state.collectAsStateWithLifecycle()
            val lead by vm.lead.collectAsStateWithLifecycle()
            val busy by vm.busy.collectAsStateWithLifecycle()
            var menu by rememberSaveable { mutableStateOf<String?>(null) }
            val snackbar = guideMessages(vm.messages)
            LiveProgrammeScreen(
                state = state,
                lead = lead,
                busy = busy,
                server = graph.session.server,
                events = object : LiveProgrammeEvents {
                    override fun onBack() = navigator.back()
                    override fun onWatch(channel: LiveChannel) = watch(channel, LiveZapList.All)
                    override fun onDetails(ref: String) = details(ref)
                    override fun onChannelProgramme(channel: LiveChannel) = channelProgramme(channel)
                    override fun onRemind(lead: LiveReminderLead) = vm.onRemind(lead)
                    override fun onForget() = vm.onForget()
                    override fun onRetry() = vm.retry()
                    override fun onMenu(ref: String) { menu = ref }
                    override fun onGuide() = navigator.openTab(LiveGuideRoute, LIVE_AREA)
                    override fun onRecord(programme: LiveProgramme, mark: LiveRecordMark) {
                        if (!plans.onRecord(programme, mark, rulePlans)) toRecording(mark)
                    }
                    override fun onSeries(programme: LiveProgramme, mark: com.slouchcat.core.browse.live.LiveSeriesMark) = rulePlans.onSeries(programme, mark)
                },
                snackbar = snackbar,
            )
            recordingMessages(plans.messages, toProfiles, snackbar)
            RuleMessages(rulePlans.messages, toProfiles, snackbar)
            RulePlanSheetHost(app, repository(graph), plans.planner, rulePlans)
            sheet(menu, snackbar) { menu = null }
        }
        composable<LiveDayRoute> { entry ->
            val route = entry.toRoute<LiveDayRoute>()
            val vm = viewModel { LiveDayViewModel(graph.session, repository(graph), route.channelId) }
            val plans = viewModel(key = "live-day-planner") { LivePlannerModel(graph.session, recordingsOf(graph)) }
            val recordRights by recordingAccess.rights.collectAsStateWithLifecycle()
            val ui by vm.ui.collectAsStateWithLifecycle()
            var menu by rememberSaveable { mutableStateOf<String?>(null) }
            val snackbar = remember { SnackbarHostState() }
            LiveDayScreen(
                ui = ui,
                server = graph.session.server,
                events = object : LiveDayEvents {
                    override fun onBack() = navigator.back()
                    override fun onDay(day: java.time.LocalDate) = vm.onDay(day)
                    override fun onWatch(channel: LiveChannel) = watch(channel, LiveZapList.All)
                    override fun onFavorite() = vm.onFavorite()
                    override fun onOpen(ref: String) = details(ref)
                    override fun onMenu(ref: String) { menu = ref }
                    override fun onRetry() = vm.retry()
                    // Stage 5: «Zeit aufnehmen» opens LD-03 with the channel (and the gap's times).
                    override fun onRecordTime(start: Long?, end: Long?) = plans.planner.manual(route.channelId, start, end)
                },
                recordTime = recordRights.recordings,
                snackbar = snackbar,
            )
            recordingMessages(plans.messages, toProfiles, snackbar)
            val rulePlans = viewModel(key = "live-day-rules") { LiveRulePlannerModel(graph.session, rulesOf(graph), recordingsOf(graph)) }
            RuleMessages(rulePlans.messages, toProfiles, snackbar)
            RulePlanSheetHost(app, repository(graph), plans.planner, rulePlans)
            sheet(menu, snackbar) { menu = null }
        }
        composable<LiveRemindersRoute> {
            val vm = viewModel { LiveRemindersViewModel(graph.session, repository(graph)) }
            val state by vm.state.collectAsStateWithLifecycle()
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            val snackbar = guideMessages(vm.messages)
            WithRecordingsTab(recordingAccess) {
                LiveRemindersScreen(
                    state = state,
                    server = graph.session.server,
                    events = object : LiveRemindersEvents {
                        override fun onTab(tab: LiveTab) = tab(tab)
                        override fun onOpen(reminder: LiveReminder) = details(reminder.programme.ref)
                        override fun onChange(reminder: LiveReminder, lead: LiveReminderLead) = vm.onChange(reminder, lead)
                        override fun onRemove(reminder: LiveReminder) = vm.onRemove(reminder)
                        override fun onGuide() = navigator.openTab(LiveGuideRoute, LIVE_AREA)
                        override fun onRetry() = vm.retry()
                    },
                    snackbar = snackbar,
                )
            }
        }
        composable<LiveWatchRoute> { entry -> PlayerPage(app, entry.toRoute()) }
        // Stage 5: the recordings (LS-08 to LS-12, LS-14) and their player (LS-10).
        recordingPages(app, repository(graph), recordingsOf(graph), recordingAccess, guide = { access.guide.collectAsStateWithLifecycle().value }, tab = tab, rules = rulesOf(graph))
        // Stage 6: the tabs «Serien» and «Wiederkehrend» of LS-11 and the list of one stack of LS-08.
        rulePages(app, repository(graph), recordingsOf(graph), rulesOf(graph), recordingAccess, guide = { access.guide.collectAsStateWithLifecycle().value }, tab = tab)
        composable<LiveRecordingPlayRoute> { entry -> RecordingPlayerPage(app, entry.toRoute()) }
    }

    @Composable
    private fun PlayerPage(app: AppScope, route: LiveWatchRoute) {
        val graph = app.graph
        val navigator = app.navigator
        val context = LocalContext.current.applicationContext
        val own = sessionsOf(graph)
        val access = accessOf(graph)
        val vm = viewModel {
            // One sound at a time (LS-25): live TV ends the radio and an audiobook before it tunes.
            graph.stopSound()
            LivePlayerViewModel(route, repository(graph), { graph.session.server }, guide = { access.guide.value }, askStore = DataStoreLiveAskStore(context)) { scope ->
                LiveController(
                    scope = scope,
                    // The last end is a child of `finals`: a profile change and the sign-out wait for it.
                    finalScope = CoroutineScope(graph.scope.coroutineContext + own.finals),
                    server = server(graph),
                    engine = engine(context, graph),
                    capabilities = capabilities(context, graph),
                    rightCheck = { access.check() },
                )
            }
        }
        DisposableEffect(vm) {
            own.playing += vm
            onDispose { own.playing -= vm }
        }
        val state by vm.state.collectAsStateWithLifecycle()
        val ui by vm.ui.collectAsStateWithLifecycle()
        // Stage 5: the ● of the player, LD-04, LD-01 for «Geplant» and the menu of «Nimmt auf» (`14` 4.10).
        val recording = viewModel(key = "live-player-recording") {
            LivePlayerRecording(graph.session, recordingsOf(graph), repository(graph), recordingAccessOf(graph).rights)
        }
        val channelNow = state.channel
        LaunchedEffect(channelNow?.id, channelNow?.now?.ref, state.session?.actions?.record) {
            recording.button.show(channelNow?.id, channelNow?.now?.ref, state.session?.actions?.record)
        }
        // A replaced PIN ended the choice of the profile: the picker, still signed in (E-28-63 (b)).
        LaunchedEffect(state.profileRequired) { if (state.profileRequired) navigator.toProfiles() }
        // Home, another app, the screen off: pause; after 30 s the session ends, back in front the
        // same channel is tuned again («Neu eingeschaltet», `14` 4.5, AK-L-319).
        LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vm.onBackground() }
        LifecycleEventEffect(Lifecycle.Event.ON_START) { vm.onForeground() }
        val snackbar = remember { SnackbarHostState() }
        val resources = LocalResources.current
        LaunchedEffect(vm) {
            vm.messages.collect { message -> snackbar.showSnackbar(resources.livePlayerText(message)) }
        }
        recordingMessages(recording.messages, { navigator.toProfiles() }, snackbar)
        val recordSlot: @Composable () -> Unit = {
            val button by recording.button.button.collectAsStateWithLifecycle()
            var menu by remember { mutableStateOf(false) }
            var stopping by remember { mutableStateOf(false) }
            RecordButton(
                button,
                now = rememberNow(),
                onRecord = {
                    val channel = state.channel ?: return@RecordButton
                    val behind = vm.position()?.let { it.behindMs > LiveShiftRules.LIVE_SNAP_MS } == true || state.shift.paused
                    recording.instant.open(channel, channel.now, shifted = behind)
                },
                onPlanned = { (button as? LiveRecordButton.Planned)?.let { recording.planner.change(it.recording) } },
                onMenu = { menu = true },
            )
            val running = button as? LiveRecordButton.Recording
            if (menu && running != null) {
                RecordingMenuSheet(
                    running,
                    onExtend = {
                        menu = false
                        recording.button.writes.extend(running.recording)
                    },
                    onOpen = {
                        menu = false
                        navigator.openTab(LiveRecordingRoute(running.recording.id), setOf(LiveWatchRoute::class))
                    },
                    onMine = {
                        menu = false
                        navigator.openTab(LiveRecordingsRoute(), setOf(LiveWatchRoute::class))
                    },
                    onStop = {
                        // «Aufnahme beenden» asks first (LD-06, review M2).
                        menu = false
                        stopping = true
                    },
                    onClose = { menu = false },
                )
            }
            if (stopping && running != null) {
                StopSheet(
                    running.recording.title,
                    onClose = { stopping = false },
                    onStopOnly = {
                        stopping = false
                        recording.button.writes.stop(running.recording.id)
                    },
                    onStopAndDelete = {
                        stopping = false
                        recording.button.writes.stopAndDelete(running.recording.id)
                    },
                )
            }
        }
        // Stage 4: the hints of the time shift (`14` 4.7), the times in the zone of the live pages.
        val zone = LocalLiveClock.current.zone()
        LaunchedEffect(vm, zone) {
            val format = DateFormat.getTimeFormat(context).apply { timeZone = TimeZone.getTimeZone(zone) }
            vm.shiftMessages.collect { message -> snackbar.showSnackbar(resources.liveShiftText(message) { format.format(Date(it)) }) }
        }
        val across = LocalWindowInfo.current.containerSize.let { it.width > it.height }
        LiveWindow(across = across, playing = state.playing)
        val media3 = vm.live.engine as? Media3Engine
        val guideKnown by access.guide.collectAsStateWithLifecycle()
        // «Details» leaves the player and ends the playback (`14` 4.9, Grundsatz 6): the details take its place.
        val leaveFor: (String) -> Unit = { ref -> navigator.openTab(LiveProgrammeRoute(ref), setOf(LiveWatchRoute::class)) }
        // «Programm» as a sheet from below with «Jetzt und danach» (`14` 4.9 Handy-App); a channel switches in this player.
        val guideSheet: (@Composable (() -> Unit) -> Unit)? = if (!guideKnown) null else { close ->
            val list = route.zapList.takeIf { it == LiveZapList.All || it == LiveZapList.Favorites || it is LiveZapList.Group } ?: LiveZapList.All
            val guideVm = viewModel(key = "live-guide-sheet") { LiveGuideViewModel(graph.session, repository(graph), spanMinutes = PHONE_GUIDE_SPAN_MINUTES, initial = list, onRead = vm.live::onRead) }
            val guideUi by guideVm.ui.collectAsStateWithLifecycle()
            LiveGuideSheet(
                // The chosen channel as the session knows it, like the rows under the picture.
                ui = remember(guideUi, state) { guideUi.withChannels(state::shown) },
                server = graph.session.server,
                events = guideEvents(
                    guideVm,
                    guideUi,
                    onAt = {},
                    onTab = {},
                    onWatch = {
                        close()
                        // From a shifted position it asks first (LD-10).
                        vm.pick(it)
                    },
                    onOpen = {
                        close()
                        leaveFor(it)
                    },
                    onMenu = {
                        close()
                        leaveFor(it)
                    },
                    onSearch = {},
                ),
                onClose = close,
            )
        }
        LivePlayerScreen(
            state = state,
            ui = ui,
            server = graph.session.server,
            snackbar = snackbar,
            surface = { if (media3 != null) VideoSurface(media3) },
            events = object : LivePlayerEvents {
                override fun onZap(direction: Int) = vm.zap(direction)
                override fun onSelect(channel: LiveChannel) = vm.pick(channel)
                override fun onRetry() = vm.retry()
                override fun onChooseList(list: LiveZapList) = vm.chooseList(list)
                override fun onBack() = navigator.back()
                override fun onHome() = navigator.toHome()
                override fun onDetails(ref: String) = leaveFor(ref)
                override fun onZapUi(open: Boolean) = vm.setZapUiOpen(open)
                override fun onTogglePause() = vm.togglePause()
                override fun onSeekBy(seconds: Int) {
                    vm.seekBy(seconds)
                }
                override fun onSeekTo(dateMs: Long) {
                    vm.seekTo(dateMs)
                }
                override fun onToLive() = vm.toLive()
                override fun onAnswer(switch: Boolean, askAgain: Boolean) = vm.answer(switch, askAgain)
                override fun position(): LivePosition? = vm.position()
            },
            guide = guideSheet,
            record = recordSlot,
        )
        recording.instant.ui.collectAsStateWithLifecycle().value?.let { open ->
            InstantSheet(open, recording.instant, rememberNow(), onToRecordings = {
                recording.instant.close()
                navigator.openTab(LiveRecordingsRoute(), setOf(LiveWatchRoute::class))
            })
        }
        PlanSheetHost(app, repository(graph), recording.planner)
    }

    /**
     * LS-10 «Aufnahme-Player» (`14` 3.10): the recording on its own player, without the shell;
     * starting it ends the radio and an audiobook (LS-25), leaving it ends its session, a profile
     * change and the sign-out end it first; the app in the background pauses it and ends it after
     * a while (the core's [RecordingController]).
     */
    @Composable
    private fun RecordingPlayerPage(app: AppScope, route: LiveRecordingPlayRoute) {
        val graph = app.graph
        val navigator = app.navigator
        val context = LocalContext.current.applicationContext
        val own = sessionsOf(graph)
        val vm = viewModel {
            graph.stopSound()
            LiveRecordingPlayerViewModel(graph.session, recordingsOf(graph), route.id, route.from) { scope ->
                RecordingController(
                    scope = scope,
                    finalScope = CoroutineScope(graph.scope.coroutineContext + own.finals),
                    server = recordingServer(graph),
                    engine = engine(context, graph),
                    capabilities = capabilities(context, graph),
                )
            }
        }
        DisposableEffect(vm) {
            own.recordings += vm
            onDispose { own.recordings -= vm }
        }
        val recordingState by vm.recording.collectAsStateWithLifecycle()
        val state by vm.controller.state.collectAsStateWithLifecycle()
        LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vm.onBackground() }
        LifecycleEventEffect(Lifecycle.Event.ON_START) { vm.onForeground() }
        val snackbar = recordingMessages(vm.messages, { navigator.toProfiles() })
        val across = LocalWindowInfo.current.containerSize.let { it.width > it.height }
        LiveWindow(across = across, playing = state.playing)
        val media3 = vm.controller.engine as? Media3Engine
        LiveRecordingPlayerScreen(
            recording = recordingState,
            state = state,
            snackbar = snackbar,
            surface = { if (media3 != null) VideoSurface(media3) },
            events = object : LiveRecordingPlayerEvents {
                override fun onBack() = navigator.back()
                override fun onTogglePause() = vm.controller.togglePause()
                override fun onSeekBy(seconds: Int) = vm.controller.seekBy(seconds)
                override fun onSeekTo(positionMs: Long) = vm.controller.seekTo(positionMs)
                override fun onToEdge() = vm.controller.toEdge()
                override fun onAudio(index: Int) = vm.controller.selectAudio(index)
                override fun onText(index: Int?) = vm.controller.selectText(index)
                override fun onDetails() = navigator.openTab(LiveRecordingRoute(route.id), setOf(LiveRecordingPlayRoute::class))
                override fun onRetry() = vm.retry()
                override fun position() = vm.controller.position()
            },
        )
    }

    companion object {
        const val KEY = "livetv"

        /** Right after Webradio (`AudioFeature`, order 90), `14` 1.1. */
        const val ORDER = 95

        private const val TABLET_DP = 600

        /** The target the area opens under (the media entry names none: «Start»). */
        private const val START_TARGET = "start"
        private const val PROGRAMMES = "live/programs/"
        private const val RECORDINGS = "live/recordings/"
    }
}

/** The short messages of a page of the programme guide in a snackbar of its own. */
@Composable
private fun guideMessages(messages: Flow<LiveGuideMessage>): SnackbarHostState {
    val snackbar = remember { SnackbarHostState() }
    val resources = LocalResources.current
    LaunchedEffect(messages) {
        messages.collect { message -> snackbar.showSnackbar(resources.liveGuideText(message)) }
    }
    return snackbar
}

/** The events of LS-04 (page and sheet of the player) on its model; [onAt] keeps the point the page shows. */
private fun guideEvents(
    vm: LiveGuideViewModel,
    ui: LiveGuideUi,
    onAt: (Long?) -> Unit,
    onTab: (LiveTab) -> Unit,
    onWatch: (LiveChannel) -> Unit,
    onOpen: (String) -> Unit,
    onMenu: (String) -> Unit,
    onSearch: () -> Unit,
) = object : LiveGuideEvents {
    override fun onTab(tab: LiveTab) = onTab(tab)

    override fun onAt(at: Long?) {
        onAt(at)
        // The window around the point: the half hour before it (the model snaps), «Jetzt» around now.
        if (at == null) vm.onNow() else vm.onShift(Math.floorDiv(at - ui.from, MINUTE_MS).toInt())
    }

    override fun onShift(minutes: Int) {
        onAt(ui.from + minutes * MINUTE_MS)
        vm.onShift(minutes)
    }
    override fun onList(list: LiveZapList) = vm.onList(list)
    override fun onNearEnd() = vm.onNearEnd()
    override fun onWatch(channel: LiveChannel) = onWatch(channel)
    override fun onOpen(ref: String) = onOpen(ref)
    override fun onMenu(ref: String) = onMenu(ref)
    override fun onSearch() = onSearch()
    override fun onRetry() = vm.retry()
}

/** LS-06 as the sheet of a programme with its model (one per programme of the page). */
@Composable
private fun ProgrammeSheetHost(
    graph: AppGraph,
    repository: LiveRepository,
    ref: String,
    snackbar: SnackbarHostState,
    onClose: () -> Unit,
    onWatch: (LiveChannel) -> Unit,
    onDetails: (String) -> Unit,
    onChannel: (LiveChannel) -> Unit,
    onRecord: (LiveProgramme, LiveRecordMark) -> Unit = { _, _ -> },
) {
    val vm = viewModel(key = "live-programme-sheet-$ref") { LiveProgrammeViewModel(graph.session, repository, ref) }
    val state by vm.state.collectAsStateWithLifecycle()
    val lead by vm.lead.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val resources = LocalResources.current
    // After a reminder was saved or removed the sheet is gone but stays composed until its answer
    // is shown, so the message is never lost (and never shown again on the next sheet).
    var done by remember { mutableStateOf(false) }
    LaunchedEffect(vm) {
        vm.messages.collect {
            snackbar.showSnackbar(resources.liveGuideText(it))
            if (done) onClose()
        }
    }
    if (done) return
    ProgrammeSheet(
        state = state,
        lead = lead,
        busy = busy,
        onDone = { done = true },
        actions = object : ProgrammeActions {
            override fun onWatch(channel: LiveChannel) = onWatch(channel)
            override fun onDetails(ref: String) = onDetails(ref)
            override fun onChannelProgramme(channel: LiveChannel) = onChannel(channel)
            override fun onRemind(lead: LiveReminderLead) = vm.onRemind(lead)
            override fun onForget() = vm.onForget()
            override fun onRetry() = vm.retry()
            override fun onRecord(programme: LiveProgramme, mark: LiveRecordMark) = onRecord(programme, mark)
        },
        onClose = onClose,
    )
}

/** The short messages of a live page in a snackbar of its own. */
@Composable
private fun listMessages(messages: Flow<LiveListMessage>): SnackbarHostState {
    val snackbar = remember { SnackbarHostState() }
    val resources = LocalResources.current
    LaunchedEffect(messages) {
        messages.collect { message -> resources.liveListText(message)?.let { snackbar.showSnackbar(it) } }
    }
    return snackbar
}

/**
 * The window of the live player: across, the system bars hidden (a swipe shows them for a moment);
 * upright they stay. The screen stays on while it plays. Turning the phone changes nothing on the
 * playback (`14` 4.5): no orientation is forced.
 */
@Composable
private fun LiveWindow(across: Boolean, playing: Boolean) {
    val activity = LocalActivity.current ?: return
    val view = LocalView.current
    DisposableEffect(activity, across) {
        val bars = WindowCompat.getInsetsController(activity.window, view)
        if (across) {
            bars.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            bars.hide(WindowInsetsCompat.Type.systemBars())
        }
        onDispose { bars.show(WindowInsetsCompat.Type.systemBars()) }
    }
    DisposableEffect(view, playing) {
        view.keepScreenOn = playing
        onDispose { view.keepScreenOn = false }
    }
}

/**
 * The live players of a graph and their last `endLiveSession` on its way (`finals`): before the
 * profile changes or the app signs out, a session ends with the profile it began with (as the sound
 * of stage 7, code review M-2 of concept 27).
 */
private class LiveSessions(graph: AppGraph) {
    val finals: Job = SupervisorJob(graph.scope.coroutineContext[Job])
    val playing: MutableSet<LivePlayerViewModel> = Collections.synchronizedSet(mutableSetOf())

    /** Stage 5: the recording players (LS-10); their sessions end the same way. */
    val recordings: MutableSet<LiveRecordingPlayerViewModel> = Collections.synchronizedSet(mutableSetOf())

    init {
        graph.hooks.onBeforeProfileChange { endAll() }
        graph.hooks.addSignOutStep(
            object : SignOutStep {
                override suspend fun beforeSignOut(answer: Boolean) = endAll()
            },
        )
    }

    private suspend fun endAll() {
        playing.toList().forEach { it.end() }
        recordings.toList().forEach { it.end() }
        withTimeoutOrNull(STOP_WAIT_MS) { finals.children.toList().joinAll() }
    }

    private companion object {
        const val STOP_WAIT_MS = 3_000L
    }
}
