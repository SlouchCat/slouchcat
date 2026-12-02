package com.slouchcat.app.tv.live

import android.content.Context
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import com.slouchcat.core.browse.live.LiveRecordingAccess
import com.slouchcat.core.browse.live.LiveRecordButton
import com.slouchcat.core.browse.live.LiveRecordMark
import com.slouchcat.core.browse.live.brief
import com.slouchcat.core.browse.live.deleteQuestion
import com.slouchcat.core.browse.live.recordMark
import com.slouchcat.core.browse.live.LiveSeriesMark
import com.slouchcat.core.browse.live.seriesLink
import com.slouchcat.core.browse.live.seriesMark
import com.slouchcat.core.media.data.ApiLiveRuleRepository
import com.slouchcat.core.media.data.LiveRuleRepository
import com.slouchcat.core.media.data.ApiLiveRecordingRepository
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.player.ApiRecordingServer
import com.slouchcat.core.player.RecordingController
import com.slouchcat.core.player.RecordingServer
import androidx.annotation.OptIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.media3.common.util.UnstableApi
import androidx.navigation.NavBackStackEntry
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import androidx.navigation.toRoute
import com.slouchcat.app.tv.TvGraph
import com.slouchcat.app.tv.player.KeepScreenOn
import com.slouchcat.app.tv.player.TvFactsReader
import com.slouchcat.app.tv.player.VideoSurface
import com.slouchcat.app.tv.playback.tvDeviceSettings
import com.slouchcat.app.tv.shell.Label
import com.slouchcat.app.tv.shell.RailEntry
import com.slouchcat.app.tv.shell.RailMedia
import com.slouchcat.app.tv.shell.RailSection
import com.slouchcat.app.tv.shell.TvFeature
import com.slouchcat.app.tv.shell.TvScope
import com.slouchcat.app.tv.shell.isRoute
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.SessionInfo
import com.slouchcat.core.browse.live.LiveChannelsViewModel
import com.slouchcat.core.browse.live.LiveDayViewModel
import com.slouchcat.core.browse.live.LiveGuideMessage
import com.slouchcat.core.browse.live.LiveGuideViewModel
import com.slouchcat.core.browse.live.LiveProgrammeViewModel
import com.slouchcat.core.browse.live.LiveReminderWatch
import com.slouchcat.core.browse.live.dueReminder
import com.slouchcat.core.browse.live.LiveRemindersViewModel
import com.slouchcat.core.browse.live.LiveSearchViewModel
import com.slouchcat.core.browse.live.ReminderFailure
import com.slouchcat.core.browse.live.LiveFavoritesViewModel
import com.slouchcat.core.browse.live.LiveListMessage
import com.slouchcat.core.browse.live.LiveStartViewModel
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.media.LiveAccess
import com.slouchcat.core.media.data.ApiLiveRepository
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.ApiLiveServer
import com.slouchcat.core.player.LiveController
import com.slouchcat.core.player.DataStoreLiveAskStore
import com.slouchcat.core.player.LiveMessage
import com.slouchcat.core.player.LiveShiftMessage
import com.slouchcat.core.player.LiveShiftRefusal
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.LiveServer
import com.slouchcat.core.player.Media3Engine
import com.slouchcat.core.player.PlayerEngine
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.joinAll
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.HttpUrl
import java.util.Collections
import java.util.WeakHashMap

/**
 * Live TV in the TV app, stage 1a (concept 28 `14` 1.1, 3.1 to 3.3, 4.5 to 4.13; mockup
 * `docs/planning/mockups/28-live-tv/tv`): the entry «Live-TV» in the rail's section «Medien» before
 * Webradio (`order` 990), only while the active profile has the right (`SessionInfo.live.tv`; a
 * profile without it gets no entry, no page and no hint, `14` 0 Grundsatz 1); the pages LS-01
 * Start, LS-02 Sender, LS-03 Meine Sender and the player LS-07 (full screen, without timeshift and
 * recording). Starting live TV ends the radio and an audiobook (LS-25, through `AudioFeature`);
 * leaving the player ends the session; a profile change or a sign-out ends it first.
 *
 * [repository], [server], [engine], [rights]: tests bring fakes.
 */
@OptIn(UnstableApi::class)
class LiveTvFeature(
    private val repository: (TvGraph) -> LiveRepository = { graph -> ApiLiveRepository(graph.api, graph.http) },
    private val server: (TvGraph) -> LiveServer = { graph -> ApiLiveServer(graph.api, graph.http) { graph.session.server } },
    /** One player for every switch of a page; no media session (no sound in the background, `05` 5.3). */
    private val engine: (Context, TvGraph) -> PlayerEngine = { context, graph -> Media3Engine(context, graph.http, withSession = false) },
    private val rights: (TvGraph) -> suspend (HttpUrl) -> ApiResult<SessionInfo> = { graph -> { server -> graph.auth.session(server) } },
    /** Stage 5 (contract 1.52.0): the recordings; tests bring fakes. */
    private val recordings: (TvGraph) -> LiveRecordingRepository = { graph -> ApiLiveRecordingRepository(graph.api, graph.http) },
    /** Stage 6 (contract 1.53.0): the series and recurring rules; tests bring fakes. */
    private val rules: (TvGraph) -> LiveRuleRepository = { graph -> ApiLiveRuleRepository(graph.api, graph.http) },
    /** The sessions of the recording player (LS-10). */
    private val recordingServer: (TvGraph) -> RecordingServer = { graph -> ApiRecordingServer(graph.api, graph.http) { graph.session.server } },
    /** The capabilities in TS (T-14); tests bring fixed ones. */
    private val capabilities: (Context, TvGraph) -> suspend () -> com.slouchcat.core.api.generated.models.PlaybackCapabilities? = { context, graph ->
        {
            withContext(Dispatchers.Default) {
                LiveRules.capabilities(TvFactsReader(context) { graph.device.name }.read(), tvDeviceSettings(context).settings.first().audio)
            }
        }
    },
) : TvFeature {
    private val accesses = Collections.synchronizedMap(WeakHashMap<TvGraph, LiveAccess>())
    private val sessions = Collections.synchronizedMap(WeakHashMap<TvGraph, LiveSessions>())
    private val recordingAccesses = Collections.synchronizedMap(WeakHashMap<TvGraph, LiveRecordingAccess>())
    private val recordingRepos = Collections.synchronizedMap(WeakHashMap<TvGraph, LiveRecordingRepository>())

    /** The rights «Aufnahmen» and «Aufnahmen meiner Profile» (stage 5, `SessionInfo.live`); `false` on a server before 1.52.0. */
    fun recordingAccessOf(graph: TvGraph): LiveRecordingAccess = recordingAccesses.getOrPut(graph) { LiveRecordingAccess(graph.session, graph.scope, rights(graph)) }

    private fun recordingsOf(graph: TvGraph): LiveRecordingRepository = recordingRepos.getOrPut(graph) { recordings(graph) }

    private val ruleRepos = Collections.synchronizedMap(WeakHashMap<TvGraph, LiveRuleRepository>())

    private fun rulesOf(graph: TvGraph): LiveRuleRepository = ruleRepos.getOrPut(graph) { rules(graph) }

    /**
     * The number and size of the recordings of [profileId] (`getProfileLiveUsage`, `14` LS-21): the
     * delete dialog of «Profile verwalten» names them; `null` when the server does not say (before 1.52.0).
     */
    suspend fun profileUsage(graph: TvGraph, profileId: Long): com.slouchcat.core.api.generated.models.ProfileLiveUsage? {
        val server = graph.session.server ?: return null
        return (recordingsOf(graph).profileUsage(server, profileId) as? ApiResult.Ok)?.value
    }

    /** Whether the profile shown has the right «Aufnahmen»: the tab «Aufnahmen» follows it on every live page. */
    private var recordingsAllowed by mutableStateOf(false)

    /** Every live page with the tab «Aufnahmen» as the right says ([LocalLiveRecordingTab]). */
    private inline fun <reified T : Any> NavGraphBuilder.page(noinline content: @Composable (NavBackStackEntry) -> Unit) {
        composable<T> { entry -> CompositionLocalProvider(LocalLiveRecordingTab provides recordingsAllowed) { content(entry) } }
    }

    /** Whether the profile shown has the right: the rail reads it (a Compose state, so the rail follows). */
    private var allowed by mutableStateOf(false)

    /** The right and, since stage 2, whether the server has the programme guide (`LiveHome.epgAvailable`). */
    fun accessOf(graph: TvGraph): LiveAccess = accesses.getOrPut(graph) {
        val live = repository(graph)
        LiveAccess(graph.session, graph.scope, { server -> live.home(server) }, rights(graph))
    }

    private fun sessionsOf(graph: TvGraph): LiveSessions = sessions.getOrPut(graph) { LiveSessions(graph) }

    override val fullScreen = setOf(LiveWatchRoute::class, LiveRecordingPlayRoute::class)

    override val media = listOf(
        RailMedia {
            listOfNotNull(
                RailEntry(
                    key = KEY,
                    section = RailSection.Media,
                    order = ORDER,
                    label = Label.Res(R.string.live_nav_title),
                    icon = SlouchcatIcon.Tv.vector,
                    route = LiveStartRoute,
                    isCurrent = { entry -> LIVE_ROUTES.any { entry.isRoute(it) } },
                ).takeIf { allowed },
            )
        },
    )

    override val overlay: @Composable (TvScope, NavBackStackEntry?, Boolean) -> Unit = { app, _, _ ->
        val access = remember(app.graph) { accessOf(app.graph) }
        val tv by access.tv.collectAsStateWithLifecycle()
        val guide by access.guide.collectAsStateWithLifecycle()
        LaunchedEffect(tv) { allowed = tv }
        val recordingAccess = remember(app.graph) { recordingAccessOf(app.graph) }
        val recordingRights by recordingAccess.rights.collectAsStateWithLifecycle()
        LaunchedEffect(recordingRights.recordings) { recordingsAllowed = recordingRights.recordings }
        // Back from the background the right may have changed (the primary profile switched it).
        LifecycleEventEffect(Lifecycle.Event.ON_START) {
            access.refresh()
            recordingAccess.refresh()
        }
        // DVR opens «Meine Aufnahmen» from everywhere (`14` 4.13), only with the right «Aufnahmen».
        if (tv && recordingRights.recordings) {
            LaunchedEffect(app.graph) { app.graph.remoteKeys.dvr.collect { app.navigator.navigate(LiveRecordingsRoute) } }
        }
        // GUIDE opens the programme guide from everywhere (`14` 4.13); the player and the guide take it themselves.
        if (tv && guide) {
            LaunchedEffect(app.graph) { app.graph.remoteKeys.guide.collect { app.navigator.navigate(LiveGuideRoute) } }
        }
        ReminderNotice(app, active = tv && guide)
    }

    /** The reminder that is due now (the notice shows it); the player switches to it with OK. */
    private var due by mutableStateOf<LiveReminder?>(null)
    /** OK on the picture of the live player switches to [due] right now: the notice says so. */
    private var okSwitches by mutableStateOf(false)
    private val watches = Collections.synchronizedMap(WeakHashMap<TvGraph, LiveReminderWatch>())
    private var tuneTo: ((LiveChannel) -> Unit)? = null

    /**
     * «Erinnern im Moment selbst» (`14` 3.13): the open reminders are read when the app comes to the
     * front, when the bell changes and every 10 minutes, only with the right on a server with the
     * guide; a due one shows as [LiveReminderNotice] over every page.
     */
    @Composable
    private fun ReminderNotice(app: TvScope, active: Boolean) {
        val graph = app.graph
        val watch = remember(graph) { watches.getOrPut(graph) { LiveReminderWatch(repository(graph)) { graph.session.server } } }
        val bell by graph.media.unreadCount.count.collectAsStateWithLifecycle()
        var started by remember { mutableIntStateOf(0) }
        LifecycleEventEffect(Lifecycle.Event.ON_START) { started++ }
        LaunchedEffect(active, bell, started) { if (active) watch.refresh() }
        LaunchedEffect(watch, active) {
            while (active) {
                delay(LiveReminderWatch.REFRESH_MS)
                watch.refresh()
            }
        }
        val reminders by watch.reminders.collectAsStateWithLifecycle()
        val dismissed by watch.dismissed.collectAsStateWithLifecycle()
        val now = rememberNow()
        val reminder = if (active) dueReminder(reminders, now, dismissed) else null
        LaunchedEffect(reminder) { due = reminder }
        reminder ?: return
        LiveReminderNotice(
            reminder,
            now,
            onWatch = { watchReminder(app, watch, reminder) },
            onClose = { watch.dismiss(reminder) },
            okSwitches = okSwitches,
        )
    }

    /** «Einschalten»: in the live player the channel switches there, elsewhere the player opens on it. */
    private fun watchReminder(app: TvScope, watch: LiveReminderWatch, reminder: LiveReminder) {
        watch.dismiss(reminder)
        due = null
        val tune = tuneTo
        if (tune != null) tune(reminder.channel) else app.navigator.navigate(LiveWatchRoute.of(reminder.channel.id, LiveZapList.All))
    }

    override fun NavGraphBuilder.register(app: TvScope) {
        val graph = app.graph
        val navigator = app.navigator
        fun tab(tab: LiveTab) = when (tab) {
            LiveTab.Start -> navigator.navigate(LiveStartRoute)
            LiveTab.Channels -> navigator.navigate(LiveChannelsRoute())
            LiveTab.Guide -> navigator.navigate(LiveGuideRoute)
            LiveTab.Reminders -> navigator.navigate(LiveRemindersRoute)
            LiveTab.Recordings -> navigator.navigate(LiveRecordingsRoute)
        }
        fun watch(channel: LiveChannel, list: LiveZapList) = navigator.navigate(LiveWatchRoute.of(channel.id, list))
        val access = accessOf(graph)

        /** LS-06 as a side menu over the page, with its own model per programme. */
        val details: @Composable (String, () -> Unit) -> Unit = { ref, onClose ->
            ProgrammeDetails(graph, repository(graph), ref, onClose, onWatch = { watch(it, LiveZapList.All) }, onChannel = { navigator.navigate(LiveDayRoute(it.id)) }, recordings = recordingsOf(graph), recordingAccess = recordingAccessOf(graph), navigator = navigator, rules = rulesOf(graph))
        }
        val recordingNav = RecordingNav(navigator, ::tab)

        // Stage 5: the pages of the recordings (`14` 3.8 to 3.14).
        page<LiveRecordingsRoute> {
            val guide by access.guide.collectAsStateWithLifecycle()
            RecordingsPage(graph, recordingNav, recordingsOf(graph), repository(graph), recordingAccessOf(graph), guide, navigator, rulesOf(graph))
        }
        // Stage 6: the recordings of one stack (LS-08 `?series=`) and LS-11 on a tab of the rules.
        page<LiveSeriesRecordingsRoute> { entry ->
            val guide by access.guide.collectAsStateWithLifecycle()
            RecordingsPage(graph, recordingNav, recordingsOf(graph), repository(graph), recordingAccessOf(graph), guide, navigator, rulesOf(graph), entry.toRoute<LiveSeriesRecordingsRoute>())
        }
        page<LiveScheduledTabRoute> { entry ->
            val guide by access.guide.collectAsStateWithLifecycle()
            ScheduledPage(graph, recordingNav, recordingsOf(graph), repository(graph), guide, navigator, rulesOf(graph), LiveScheduledTab.of(entry.toRoute<LiveScheduledTabRoute>().tab), programme = details)
        }
        page<LiveRecordingRoute> { entry ->
            val guide by access.guide.collectAsStateWithLifecycle()
            RecordingPage(entry.toRoute<LiveRecordingRoute>().id, graph, recordingNav, recordingsOf(graph), recordingAccessOf(graph), guide, navigator)
        }
        page<LiveScheduledRoute> {
            val guide by access.guide.collectAsStateWithLifecycle()
            ScheduledPage(graph, recordingNav, recordingsOf(graph), repository(graph), guide, navigator, rulesOf(graph), programme = details)
        }
        page<LiveWarningsRoute> {
            val guide by access.guide.collectAsStateWithLifecycle()
            WarningsPage(graph, recordingNav, recordingsOf(graph), repository(graph), guide, navigator)
        }
        page<LiveProfileRecordingsRoute> {
            val guide by access.guide.collectAsStateWithLifecycle()
            ProfileRecordingsPage(graph, recordingNav, recordingsOf(graph), recordingAccessOf(graph), guide, navigator, rulesOf(graph))
        }
        page<LiveRecordingPlayRoute> { entry ->
            val route = entry.toRoute<LiveRecordingPlayRoute>()
            RecordingPlayerPage(route, graph, navigator)
        }

        page<LiveStartRoute> {
            val vm = viewModel { LiveStartViewModel(graph.session, repository(graph)) }
            val state by vm.state.collectAsStateWithLifecycle()
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            ListMessages(vm.messages, graph)
            LiveStartScreen(
                state = state,
                server = graph.session.server,
                events = object : LiveStartEvents {
                    override fun onTab(tab: LiveTab) = tab(tab)
                    override fun onWatch(channel: LiveChannel, list: LiveZapList) = watch(channel, list)
                    override fun onClearRecent() = vm.onClearRecent()
                    override fun onFavorites() = navigator.navigate(LiveFavoritesRoute)
                    override fun onRetry() = vm.retry()
                    override fun onGenre(genre: String) = navigator.navigate(LiveSearchRoute(genre = genre, now = true))
                    override fun onRecordings() = navigator.navigate(LiveRecordingsRoute)
                    override fun onScheduled() = navigator.navigate(LiveScheduledRoute)
                },
                details = details,
            )
        }
        page<LiveChannelsRoute> { entry ->
            val route = entry.toRoute<LiveChannelsRoute>()
            val vm = viewModel { LiveChannelsViewModel(graph.session, repository(graph), route.query, route.groupName) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            val channels by vm.channels.collectAsStateWithLifecycle()
            val guide by access.guide.collectAsStateWithLifecycle()
            ListMessages(vm.messages, graph)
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
                },
            )
        }
        page<LiveFavoritesRoute> {
            val vm = viewModel { LiveFavoritesViewModel(graph.session, repository(graph)) }
            val state by vm.state.collectAsStateWithLifecycle()
            val arrange by vm.arrange.collectAsStateWithLifecycle()
            val guide by access.guide.collectAsStateWithLifecycle()
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            ListMessages(vm.messages, graph)
            LiveFavoritesScreen(
                guide = guide,
                state = state,
                arrange = arrange,
                server = graph.session.server,
                events = object : LiveFavoritesEvents {
                    override fun onTab(tab: LiveTab) = tab(tab)
                    override fun onArrange() = vm.onArrange()
                    override fun onPick(channel: LiveChannel) = vm.onPick(channel.id)
                    override fun onMove(direction: Int) = vm.onMove(direction)
                    override fun onCancelMove() = vm.onCancelMove()
                    override fun onRemove(channel: LiveChannel) = vm.onRemove(channel)
                    override fun onWatch(channel: LiveChannel) = watch(channel, LiveZapList.Favorites)
                    override fun onChannels() = navigator.navigate(LiveChannelsRoute())
                    override fun onRetry() = vm.retry()
                },
            )
        }
        page<LiveGuideRoute> {
            val vm = viewModel { LiveGuideViewModel(graph.session, repository(graph)) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            GuideMessages(vm.messages, graph)
            val recordRights by recordingAccessOf(graph).rights.collectAsStateWithLifecycle()
            val plans = viewModel(key = "live-guide-plans") { LivePlannerViewModel(graph.session, recordingsOf(graph)) }
            RecordingMessages(plans.messages, graph, navigator)
            LiveGuideScreen(
                ui = ui,
                server = graph.session.server,
                remoteKeys = graph.remoteKeys,
                events = guideEvents(vm, onTab = ::tab, onWatch = { watch(it, ui.list) }, onChannel = { navigator.navigate(LiveDayRoute(it.id)) }, onSearch = { navigator.navigate(LiveSearchRoute()) }),
                details = details,
                onRecord = if (recordRights.recordings) { p, channel -> plans.planner.plan(p, channel.name) } else null,
                onRecordPast = { graph.toasts.show(R.string.live_recordings_plan_past) },
                dialogs = { restore ->
                    val open by plans.planner.ui.collectAsStateWithLifecycle()
                    RestoreAfter(open != null, restore)
                    PlannerHost(plans.planner, graph, repository(graph))
                },
            )
        }
        page<LiveSearchRoute> { entry ->
            val route = entry.toRoute<LiveSearchRoute>()
            val vm = viewModel { LiveSearchViewModel(graph.session, repository(graph), route.query) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            LiveSearchScreen(
                ui = ui,
                server = graph.session.server,
                events = object : LiveSearchEvents {
                    override fun onTab(tab: LiveTab) = tab(tab)
                    override fun onText(text: String) = vm.onText(text)
                    override fun onWhen(whenStarts: com.slouchcat.core.media.data.LiveWhen) = vm.onWhen(whenStarts)
                    override fun onGenre(genre: String?) = vm.onGenre(genre)
                    override fun onList(list: LiveZapList) = vm.onList(list)
                    override fun onWatch(channel: LiveChannel) = watch(channel, LiveZapList.All)
                    override fun onRetry() = vm.retry()
                },
                details = details,
            )
        }
        page<LiveDayRoute> { entry ->
            val route = entry.toRoute<LiveDayRoute>()
            val vm = viewModel { LiveDayViewModel(graph.session, repository(graph), route.channelId) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            LiveDayScreen(
                ui = ui,
                server = graph.session.server,
                events = object : LiveDayEvents {
                    override fun onTab(tab: LiveTab) = tab(tab)
                    override fun onDay(day: java.time.LocalDate) = vm.onDay(day)
                    override fun onWatch(channel: LiveChannel) = watch(channel, LiveZapList.All)
                    override fun onFavorite() = vm.onFavorite()
                    override fun onRetry() = vm.retry()
                },
                details = details,
            )
        }
        page<LiveRemindersRoute> {
            val vm = viewModel { LiveRemindersViewModel(graph.session, repository(graph)) }
            val state by vm.state.collectAsStateWithLifecycle()
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            GuideMessages(vm.messages, graph)
            LiveRemindersScreen(
                state = state,
                server = graph.session.server,
                events = object : LiveRemindersEvents {
                    override fun onTab(tab: LiveTab) = tab(tab)
                    override fun onOpen(reminder: com.slouchcat.core.api.generated.models.LiveReminder) = Unit
                    override fun onChange(reminder: com.slouchcat.core.api.generated.models.LiveReminder, lead: com.slouchcat.core.api.generated.models.LiveReminderLead) = vm.onChange(reminder, lead)
                    override fun onRemove(reminder: com.slouchcat.core.api.generated.models.LiveReminder) = vm.onRemove(reminder)
                    override fun onGuide() = navigator.navigate(LiveGuideRoute)
                    override fun onRetry() = vm.retry()
                },
                details = details,
            )
        }
        page<LiveWatchRoute> { entry ->
            val route = entry.toRoute<LiveWatchRoute>()
            val context = LocalContext.current.applicationContext
            val own = sessionsOf(graph)
            val access = accessOf(graph)
            val vm = viewModel {
                LivePlayerViewModel(route, repository(graph), { graph.session.server }, DataStoreLiveAskStore(context)) { scope ->
                    LiveController(
                        scope = scope,
                        // The last end is a child of `finals`: a profile change waits for it.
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
            // Home, the screen saver, standby: pause; after 30 s the session ends (`14` 4.5).
            LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vm.onBackground() }
            LifecycleEventEffect(Lifecycle.Event.ON_START) { vm.onForeground() }
            LaunchedEffect(vm) {
                vm.messages.collect { message ->
                    when (message) {
                        is LiveMessage.Wrapped -> graph.toasts.show(R.string.live_player_wrapped, listOfNotNull(message.channel.number?.toString(), message.channel.name).joinToString(" "))
                        LiveMessage.Retuned -> graph.toasts.show(R.string.live_player_retuned)
                        // Stage 3: the stream plays from a fallback source (once per session, `14` 4.12).
                        LiveMessage.SourceSwitched -> graph.toasts.show(R.string.live_player_fallback)
                    }
                }
            }
            // Stage 4: the hints of the time shift (`14` 4.7).
            LaunchedEffect(vm) {
                vm.shiftMessages.collect { message ->
                    when (message) {
                        is LiveShiftMessage.Shortened -> graph.toasts.show(R.string.live_player_shortened, timeOfDay(context, message.atMs))
                        is LiveShiftMessage.OldestGone -> graph.toasts.show(R.string.live_player_oldestGone, timeOfDay(context, message.atMs))
                        LiveShiftMessage.Unavailable -> graph.toasts.show(R.string.live_errors_timeshiftUnavailable)
                        LiveShiftMessage.PausedTooLong -> graph.toasts.show(R.string.live_player_pausedTooLong)
                        is LiveShiftMessage.Refused -> graph.toasts.show(
                            if (message.refusal == LiveShiftRefusal.NoRight) R.string.live_errors_noTimeshift else R.string.live_errors_timeshiftUnavailable,
                        )
                    }
                }
            }
            KeepScreenOn(state.playing)
            // A replaced PIN ended the choice of the profile (stage 5): the profile picker.
            LaunchedEffect(state.profileRequired) { if (state.profileRequired) navigator.toProfiles() }
            // Stage 5: the ● of the channel that plays, LD-04, LD-01 to change, LD-06 to stop (`14` 4.10).
            val recorder = viewModel(key = "live-record") { LivePlayerRecordViewModel(graph.session, recordingsOf(graph), repository(graph), recordingAccessOf(graph).rights) }
            val record by recorder.button.button.collectAsStateWithLifecycle()
            LaunchedEffect(state.channel?.id, ui.nowNext?.now?.ref, state.session?.actions?.record) {
                recorder.button.show(state.channel?.id, ui.nowNext?.takeIf { it.id == state.channel?.id }?.now?.ref, state.session?.actions?.record)
            }
            RecordingMessages(recorder.messages, graph, navigator)
            var stopAsk by remember { mutableStateOf<DeleteAsk?>(null) }
            val media3 = vm.live.engine as? Media3Engine
            val guideKnown by access.guide.collectAsStateWithLifecycle()
            // The programme over the picture (`14` 4.9): a running programme switches in this player.
            val overlayGuide: (@Composable (() -> Unit) -> Unit)? = if (!guideKnown) null else { close ->
                val list = route.zapList.takeIf { it == LiveZapList.All || it == LiveZapList.Favorites || it is LiveZapList.Group } ?: LiveZapList.All
                val guideVm = viewModel(key = "live-guide-overlay") { LiveGuideViewModel(graph.session, repository(graph), initial = list, onRead = vm.live::onRead) }
                val guideUi by guideVm.ui.collectAsStateWithLifecycle()
                val overlayPlans = viewModel(key = "live-guide-overlay-plans") { LivePlannerViewModel(graph.session, recordingsOf(graph)) }
                RecordingMessages(overlayPlans.messages, graph, navigator)
                GuideMessages(guideVm.messages, graph)
                LiveGuideScreen(
                    // The chosen channel as the session knows it, like the rows of the channel list.
                    ui = remember(guideUi, state) { guideUi.withChannels(state::shown) },
                    server = graph.session.server,
                    remoteKeys = graph.remoteKeys,
                    onRecord = if (recordingAccessOf(graph).rights.collectAsStateWithLifecycle().value.recordings) { p, channel -> overlayPlans.planner.plan(p, channel.name) } else null,
                    onRecordPast = { graph.toasts.show(R.string.live_recordings_plan_past) },
                    dialogs = { restore ->
                        val open by overlayPlans.planner.ui.collectAsStateWithLifecycle()
                        RestoreAfter(open != null, restore)
                        PlannerHost(overlayPlans.planner, graph, repository(graph))
                    },
                    overlay = true,
                    current = state.channel?.id,
                    onClose = close,
                    // A switch from the guide asks first from a shifted position (LD-10).
                    events = guideEvents(guideVm, onTab = {}, onWatch = { close(); vm.pick(it) }, onChannel = { close(); vm.pick(it) }, onSearch = {}),
                    details = { ref, onClose ->
                        ProgrammeDetails(graph, repository(graph), ref, onClose, onWatch = { onClose(); close(); vm.pick(it) }, onChannel = { onClose(); close(); navigator.navigate(LiveDayRoute(it.id)) }, recordings = recordingsOf(graph), recordingAccess = recordingAccessOf(graph), navigator = navigator, rules = rulesOf(graph))
                    },
                )
            }
            // While this player shows, «Einschalten» of a reminder switches in it (one player, `14` 0 Grundsatz 6).
            DisposableEffect(vm) {
                tuneTo = { channel -> vm.pick(channel) }
                onDispose { tuneTo = null }
            }
            val reminder = due
            LivePlayerScreen(
                onReminder = reminder?.let { r -> { watches[graph]?.let { watchReminder(app, it, r) } ?: Unit } },
                reminderChannel = reminder?.channel,
                onReminderOk = { okSwitches = it },
                state = state,
                ui = ui,
                server = graph.session.server,
                remoteKeys = graph.remoteKeys,
                toasts = graph.toasts,
                surface = { if (media3 != null) VideoSurface(media3, raised = false) },
                guide = overlayGuide,
                events = object : LivePlayerEvents {
                    override fun onBanner() = vm.refreshNow()
                    override fun onZap(direction: Int) = vm.zap(direction)
                    override fun onZapConfirmed(direction: Int) = vm.zap(direction, confirmed = true)
                    override fun onSelect(channel: LiveChannel) = vm.select(channel)
                    override fun onLast() = vm.last()
                    override fun onRetry() = vm.retry()
                    override fun onCycleList() = vm.cycleList()
                    override fun onZapUi(open: Boolean) = vm.setZapUiOpen(open)
                    override fun onPick(channel: LiveChannel) = vm.pick(channel)
                    override fun onAnswer(switch: Boolean, askAgain: Boolean) = vm.answer(switch, askAgain)
                    override fun onTogglePause() = vm.togglePause()
                    override fun onSeekBy(seconds: Int) {
                        vm.seekBy(seconds)
                    }
                    override fun onSeekTo(dateMs: Long) {
                        vm.seekTo(dateMs)
                    }
                    override fun onToLive() = vm.toLive()
                    override fun position() = vm.position()
                    override fun shifted() = vm.shifted()
                    override fun onBack() {
                        navigator.back()
                    }
                    override fun onHome() = navigator.openerOf(graph.registry.home.key)?.invoke() ?: Unit
                    override fun onRecord() {
                        val channel = state.channel ?: return
                        when (val button = record) {
                            is LiveRecordButton.Planned -> recorder.planner.change(button.recording)
                            LiveRecordButton.Record -> recorder.instant.open(channel, ui.nowNext?.takeIf { it.id == channel.id }?.now, vm.shifted())
                            else -> Unit
                        }
                    }
                    override fun onExtend() {
                        (record as? LiveRecordButton.Recording)?.let { recorder.button.writes.extend(it.recording) }
                    }
                    override fun onStopRecording() {
                        val running = (record as? LiveRecordButton.Recording)?.recording ?: return
                        stopAsk = DeleteAsk(deleteQuestion(listOf(running)).copy(running = true), row = running)
                    }
                    override fun onToRecording() {
                        (record as? LiveRecordButton.Recording)?.let { navigator.navigate(LiveRecordingRoute(it.recording.id)) }
                    }
                },
                record = record,
            )
            PlannerHost(recorder.planner, graph, repository(graph))
            InstantHost(recorder.instant, onMine = { navigator.navigate(LiveRecordingsRoute) })
            DeleteHost(stopAsk, recorder.button.writes, onDone = { stopAsk = null })
        }
    }

    /** LS-10 with the core's recording player on the app's engine; its session ends with the page, a profile change, a sign-out. */
    @Composable
    private fun RecordingPlayerPage(route: LiveRecordingPlayRoute, graph: TvGraph, navigator: com.slouchcat.app.tv.shell.TvNavigator) {
        val context = LocalContext.current.applicationContext
        val own = sessionsOf(graph)
        val vm = viewModel(key = "live-recording-player-${route.id}-${route.from}") {
            LiveRecordingPlayerViewModel(route.id, route.from, recordingsOf(graph), { graph.session.server }) { scope ->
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
        val state by vm.state.collectAsStateWithLifecycle()
        val ui by vm.ui.collectAsStateWithLifecycle()
        LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vm.player.onBackground() }
        LifecycleEventEffect(Lifecycle.Event.ON_START) { vm.player.onForeground() }
        val error = ui.failed ?: state.error
        LaunchedEffect(error) { if (error == com.slouchcat.core.player.RecordingError.ProfileRequired) navigator.toProfiles() }
        KeepScreenOn(state.playing)
        val media3 = vm.player.engine as? Media3Engine
        LiveRecordingPlayerScreen(
            state = state,
            ui = ui,
            remoteKeys = graph.remoteKeys,
            surface = { if (media3 != null) VideoSurface(media3, raised = false) },
            events = object : RecordingPlayerEvents {
                override fun onTogglePause() = vm.player.togglePause()
                override fun onSeekTo(positionMs: Long) = vm.player.seekTo(positionMs)
                override fun onSeekBy(seconds: Int) = vm.player.seekBy(seconds)
                override fun onToEdge() = vm.player.toEdge()
                override fun onAudio(index: Int) = vm.player.selectAudio(index)
                override fun onText(index: Int?) = vm.player.selectText(index)
                override fun onRetry() = vm.player.retry()
                override fun onBack() {
                    navigator.back()
                }
                override fun position() = vm.player.position()
            },
        )
    }

    companion object {
        const val KEY = "livetv"

        /** Before Webradio (`AudioFeature.RADIO_ORDER` 1'000), `14` 1.1. */
        const val ORDER = 990

        val LIVE_ROUTES = listOf(
            LiveStartRoute::class, LiveChannelsRoute::class, LiveFavoritesRoute::class, LiveWatchRoute::class,
            LiveGuideRoute::class, LiveSearchRoute::class, LiveDayRoute::class, LiveRemindersRoute::class,
            LiveRecordingsRoute::class, LiveRecordingRoute::class, LiveRecordingPlayRoute::class, LiveScheduledRoute::class,
            LiveWarningsRoute::class, LiveProfileRecordingsRoute::class, LiveScheduledTabRoute::class, LiveSeriesRecordingsRoute::class,
        )
    }
}

/**
 * The live players of a graph and their last `endLiveSession` on its way (`finals`): before the
 * profile changes or the TV signs out, a session ends with the profile it began with (as `Playbacks`).
 */
private class LiveSessions(graph: TvGraph) {
    val finals: Job = SupervisorJob(graph.scope.coroutineContext[Job])
    val playing: MutableSet<LivePlayerViewModel> = Collections.synchronizedSet(mutableSetOf())

    /** The recording players (stage 5): their sessions end with the profile too. */
    val recordings: MutableSet<LiveRecordingPlayerViewModel> = Collections.synchronizedSet(mutableSetOf())

    init {
        graph.hooks.onProfileOrSessionEnd {
            playing.toList().forEach { it.end() }
            recordings.toList().forEach { it.end() }
            withTimeoutOrNull(STOP_WAIT_MS) { finals.children.toList().joinAll() }
        }
    }

    private companion object {
        const val STOP_WAIT_MS = 3_000L
    }
}

/** The short messages of the live pages as toasts. */
@Composable
private fun ListMessages(messages: kotlinx.coroutines.flow.Flow<LiveListMessage>, graph: TvGraph) {
    LaunchedEffect(messages) {
        messages.collect { message ->
            when (message) {
                is LiveListMessage.Added -> graph.toasts.show(R.string.live_channels_favorite_added, message.name)
                is LiveListMessage.Removed -> graph.toasts.show(R.string.live_channels_favorite_removed, message.name)
                LiveListMessage.RecentCleared -> graph.toasts.show(R.string.live_home_recentCleared)
                is LiveListMessage.Moved -> graph.toasts.show(R.string.live_favorites_position, message.count, message.name, message.position.toString())
                LiveListMessage.OrderKept -> Unit
                LiveListMessage.Failed -> graph.toasts.show(R.string.live_channels_favorite_failed)
            }
        }
    }
}

/** The events of LS-04 (page and overlay) on its model. */
private fun guideEvents(
    vm: LiveGuideViewModel,
    onTab: (LiveTab) -> Unit,
    onWatch: (LiveChannel) -> Unit,
    onChannel: (LiveChannel) -> Unit,
    onSearch: () -> Unit,
) = object : LiveGuideEvents {
    override fun onTab(tab: LiveTab) = onTab(tab)
    override fun onShift(minutes: Int) = vm.onShift(minutes)
    override fun onNow() = vm.onNow()
    override fun onDay(day: java.time.LocalDate) = vm.onDay(day)
    override fun onTime(time: java.time.LocalTime) = vm.onTime(time)
    override fun onList(list: LiveZapList) = vm.onList(list)
    override fun onNearEnd() = vm.onNearEnd()
    override fun onWatch(channel: LiveChannel) = onWatch(channel)
    override fun onChannelProgramme(channel: LiveChannel) = onChannel(channel)
    override fun onSearch() = onSearch()
    override fun onRetry() = vm.retry()
    override fun onPreview(ref: String?) = vm.onPreview(ref)
}

/** LS-06 with its model (one per programme of the page) and the messages of its reminder. */
@Composable
private fun ProgrammeDetails(
    graph: TvGraph,
    repository: LiveRepository,
    ref: String,
    onClose: () -> Unit,
    onWatch: (LiveChannel) -> Unit,
    onChannel: (LiveChannel) -> Unit,
    recordings: LiveRecordingRepository? = null,
    recordingAccess: LiveRecordingAccess? = null,
    navigator: com.slouchcat.app.tv.shell.TvNavigator? = null,
    /** Stage 6: «Serie aufnehmen» (LD-02) with the right «Aufnahmen». */
    rules: LiveRuleRepository? = null,
) {
    val rights = recordingAccess?.rights?.collectAsStateWithLifecycle()?.value
    // Stage 5: «Aufnehmen» only with the right «Aufnahmen» (and a server that has it).
    val withRecordings = recordings != null && rights?.recordings == true
    val vm = viewModel(key = "live-programme-$ref-$withRecordings") { LiveProgrammeViewModel(graph.session, repository, ref, recordings.takeIf { withRecordings }) }
    val state by vm.state.collectAsStateWithLifecycle()
    val planner = vm.planner
    val plan = planner?.ui?.collectAsStateWithLifecycle()?.value
    if (navigator != null) RecordingMessages(vm.recordMessages, graph, navigator)
    val programme = (state as? com.slouchcat.core.media.Loadable.Ready)?.value
    val mark = if (withRecordings) programme?.recordMark() ?: LiveRecordMark.None else LiveRecordMark.None
    val changes = if (withRecordings && recordings != null) viewModel(key = "live-programme-plans-$ref") { LivePlannerViewModel(graph.session, recordings) } else null
    fun record(it: LiveRecordMark) {
        val p = programme ?: return
        when (it) {
            LiveRecordMark.Record -> planner?.plan(p.brief(), p.channel.name)
            is LiveRecordMark.Planned -> changes?.change(it.recordingId)
            is LiveRecordMark.Recording -> { onClose(); navigator?.navigate(LiveRecordingRoute(it.recordingId)) }
            is LiveRecordMark.Recorded -> { onClose(); navigator?.navigate(LiveRecordingRoute(it.recordingId)) }
            LiveRecordMark.None -> Unit
        }
    }
    val changePlan = changes?.planner?.ui?.collectAsStateWithLifecycle()?.value
    if (changes != null) {
        if (navigator != null) RecordingMessages(changes.messages, graph, navigator)
        LaunchedEffect(changes) { changes.changes.collect { vm.retry() } }
    }
    // Stage 6 (`14` 3.6, Z-19): «Serie aufnehmen» only where the server offers it, «Serienaufnahme ändern» for an own rule.
    val rulePlans = if (withRecordings && rules != null && recordings != null) viewModel(key = "live-programme-rules-$ref") { LiveRulePlannerViewModel(graph.session, rules, recordings) } else null
    val series = if (rulePlans != null) programme?.seriesMark() ?: LiveSeriesMark.None else LiveSeriesMark.None
    if (rulePlans != null) {
        if (navigator != null) RuleMessages(rulePlans.messages, graph, navigator)
        LaunchedEffect(rulePlans) { rulePlans.changes.collect { vm.retry() } }
    }
    fun recordSeries(mark: LiveSeriesMark) {
        val p = programme ?: return
        when (mark) {
            LiveSeriesMark.Record -> rulePlans?.series?.plan(p.brief(), p.channel.name)
            is LiveSeriesMark.Planned -> rulePlans?.series?.change(mark.ruleId)
            LiveSeriesMark.None -> Unit
        }
    }
    val seriesUi = rulePlans?.series?.ui?.collectAsStateWithLifecycle()?.value
    val ruleQuestion = rulePlans?.dialogs?.question?.collectAsStateWithLifecycle()?.value
    val lead by vm.lead.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    GuideMessages(vm.messages, graph)
    if (seriesUi != null && rulePlans != null) {
        SeriesHost(rulePlans.series, onEnd = rulePlans.dialogs::endRule)
        return
    }
    if (ruleQuestion != null && rulePlans != null) {
        RuleQuestionHost(rulePlans.dialogs)
        return
    }
    if (plan != null && planner != null) {
        PlannerHost(
            planner,
            graph,
            repository,
            seriesLink = if (rulePlans != null) programme?.seriesLink() else null,
            onSeries = { target -> rulePlans?.series?.plan(target.programme, target.channelName) },
        )
        return
    }
    if (changePlan != null && changes != null) {
        PlannerHost(changes.planner, graph, repository, onAbort = { row -> changes.writes.delete(row.id, appointment = true) })
        return
    }
    ProgrammeMenu(
        record = mark,
        onRecord = ::record,
        series = series,
        onSeries = ::recordSeries,
        state = state,
        lead = lead,
        busy = busy,
        server = graph.session.server,
        events = object : ProgrammeMenuEvents {
            override fun onWatch(channel: LiveChannel) {
                onClose()
                onWatch(channel)
            }
            override fun onRemind(lead: com.slouchcat.core.api.generated.models.LiveReminderLead) = vm.onRemind(lead)
            override fun onForget() = vm.onForget()
            override fun onChannelProgramme(channel: LiveChannel) {
                onClose()
                onChannel(channel)
            }
            override fun onRetry() = vm.retry()
            override fun onDismiss() = onClose()
        },
    )
}

/** The short messages of the programme guide as toasts. */
@Composable
private fun GuideMessages(messages: kotlinx.coroutines.flow.Flow<LiveGuideMessage>, graph: TvGraph) {
    LaunchedEffect(messages) {
        messages.collect { message ->
            when (message) {
                LiveGuideMessage.ReminderSaved -> graph.toasts.show(R.string.live_reminder_saved)
                LiveGuideMessage.ReminderRemoved -> graph.toasts.show(R.string.live_reminder_removed)
                LiveGuideMessage.NoEarlier -> graph.toasts.show(R.string.live_guide_noEarlier)
                LiveGuideMessage.NoLater -> graph.toasts.show(R.string.live_guide_noLater)
                is LiveGuideMessage.ReminderFailed -> graph.toasts.show(
                    when (message.why) {
                        ReminderFailure.Past -> R.string.live_reminder_past
                        ReminderFailure.NoEpg -> R.string.live_reminder_noEpg
                        ReminderFailure.Limit -> R.string.live_reminder_limit
                        ReminderFailure.Gone -> R.string.live_programme_gone
                        ReminderFailure.Failed -> R.string.live_reminder_failed
                    },
                )
            }
        }
    }
}

/** A time of day in the device's format for a toast («19:52»). */
private fun timeOfDay(context: android.content.Context, ms: Long): String =
    android.text.format.DateFormat.getTimeFormat(context).format(java.util.Date(ms))
