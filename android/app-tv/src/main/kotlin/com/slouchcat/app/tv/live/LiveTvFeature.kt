package com.slouchcat.app.tv.live

import android.content.Context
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

    /** Whether the profile shown has the right: the rail reads it (a Compose state, so the rail follows). */
    private var allowed by mutableStateOf(false)

    /** The right and, since stage 2, whether the server has the programme guide (`LiveHome.epgAvailable`). */
    fun accessOf(graph: TvGraph): LiveAccess = accesses.getOrPut(graph) {
        val live = repository(graph)
        LiveAccess(graph.session, graph.scope, { server -> live.home(server) }, rights(graph))
    }

    private fun sessionsOf(graph: TvGraph): LiveSessions = sessions.getOrPut(graph) { LiveSessions(graph) }

    override val fullScreen = setOf(LiveWatchRoute::class)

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
        // Back from the background the right may have changed (the primary profile switched it).
        LifecycleEventEffect(Lifecycle.Event.ON_START) { access.refresh() }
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
        }
        fun watch(channel: LiveChannel, list: LiveZapList) = navigator.navigate(LiveWatchRoute.of(channel.id, list))
        val access = accessOf(graph)

        /** LS-06 as a side menu over the page, with its own model per programme. */
        val details: @Composable (String, () -> Unit) -> Unit = { ref, onClose ->
            ProgrammeDetails(graph, repository(graph), ref, onClose, onWatch = { watch(it, LiveZapList.All) }, onChannel = { navigator.navigate(LiveDayRoute(it.id)) })
        }

        composable<LiveStartRoute> {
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
                },
                details = details,
            )
        }
        composable<LiveChannelsRoute> { entry ->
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
        composable<LiveFavoritesRoute> {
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
        composable<LiveGuideRoute> {
            val vm = viewModel { LiveGuideViewModel(graph.session, repository(graph)) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            GuideMessages(vm.messages, graph)
            LiveGuideScreen(
                ui = ui,
                server = graph.session.server,
                remoteKeys = graph.remoteKeys,
                events = guideEvents(vm, onTab = ::tab, onWatch = { watch(it, ui.list) }, onChannel = { navigator.navigate(LiveDayRoute(it.id)) }, onSearch = { navigator.navigate(LiveSearchRoute()) }),
                details = details,
            )
        }
        composable<LiveSearchRoute> { entry ->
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
        composable<LiveDayRoute> { entry ->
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
        composable<LiveRemindersRoute> {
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
        composable<LiveWatchRoute> { entry ->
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
            val media3 = vm.live.engine as? Media3Engine
            val guideKnown by access.guide.collectAsStateWithLifecycle()
            // The programme over the picture (`14` 4.9): a running programme switches in this player.
            val overlayGuide: (@Composable (() -> Unit) -> Unit)? = if (!guideKnown) null else { close ->
                val list = route.zapList.takeIf { it == LiveZapList.All || it == LiveZapList.Favorites || it is LiveZapList.Group } ?: LiveZapList.All
                val guideVm = viewModel(key = "live-guide-overlay") { LiveGuideViewModel(graph.session, repository(graph), initial = list, onRead = vm.live::onRead) }
                val guideUi by guideVm.ui.collectAsStateWithLifecycle()
                GuideMessages(guideVm.messages, graph)
                LiveGuideScreen(
                    // The chosen channel as the session knows it, like the rows of the channel list.
                    ui = remember(guideUi, state) { guideUi.withChannels(state::shown) },
                    server = graph.session.server,
                    overlay = true,
                    current = state.channel?.id,
                    onClose = close,
                    // A switch from the guide asks first from a shifted position (LD-10).
                    events = guideEvents(guideVm, onTab = {}, onWatch = { close(); vm.pick(it) }, onChannel = { close(); vm.pick(it) }, onSearch = {}),
                    details = { ref, onClose ->
                        ProgrammeDetails(graph, repository(graph), ref, onClose, onWatch = { onClose(); close(); vm.pick(it) }, onChannel = { onClose(); close(); navigator.navigate(LiveDayRoute(it.id)) })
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
                },
            )
        }
    }

    companion object {
        const val KEY = "livetv"

        /** Before Webradio (`AudioFeature.RADIO_ORDER` 1'000), `14` 1.1. */
        const val ORDER = 990

        val LIVE_ROUTES = listOf(
            LiveStartRoute::class, LiveChannelsRoute::class, LiveFavoritesRoute::class, LiveWatchRoute::class,
            LiveGuideRoute::class, LiveSearchRoute::class, LiveDayRoute::class, LiveRemindersRoute::class,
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

    init {
        graph.hooks.onProfileOrSessionEnd {
            playing.toList().forEach { it.end() }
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
) {
    val vm = viewModel(key = "live-programme-$ref") { LiveProgrammeViewModel(graph.session, repository, ref) }
    val state by vm.state.collectAsStateWithLifecycle()
    val lead by vm.lead.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    GuideMessages(vm.messages, graph)
    ProgrammeMenu(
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
