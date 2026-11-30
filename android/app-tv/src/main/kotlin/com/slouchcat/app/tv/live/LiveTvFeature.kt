package com.slouchcat.app.tv.live

import android.content.Context
import androidx.annotation.OptIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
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
import com.slouchcat.core.api.generated.models.LiveGroupFacet
import com.slouchcat.core.api.generated.models.SessionInfo
import com.slouchcat.core.browse.live.LiveChannelsViewModel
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
import com.slouchcat.core.player.LiveMessage
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.LiveServer
import com.slouchcat.core.player.Media3Engine
import com.slouchcat.core.player.PlayerEngine
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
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

    fun accessOf(graph: TvGraph): LiveAccess = accesses.getOrPut(graph) { LiveAccess(graph.session, graph.scope, rights(graph)) }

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
        LaunchedEffect(tv) { allowed = tv }
        // Back from the background the right may have changed (the primary profile switched it).
        LifecycleEventEffect(Lifecycle.Event.ON_START) { access.refresh() }
    }

    override fun NavGraphBuilder.register(app: TvScope) {
        val graph = app.graph
        val navigator = app.navigator
        fun tab(tab: LiveTab) = when (tab) {
            LiveTab.Start -> navigator.navigate(LiveStartRoute)
            LiveTab.Channels -> navigator.navigate(LiveChannelsRoute())
        }
        fun watch(channel: LiveChannel, list: LiveZapList) = navigator.navigate(LiveWatchRoute.of(channel.id, list))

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
                },
            )
        }
        composable<LiveChannelsRoute> { entry ->
            val route = entry.toRoute<LiveChannelsRoute>()
            val vm = viewModel { LiveChannelsViewModel(graph.session, repository(graph), route.query, route.groupName) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            val channels by vm.channels.collectAsStateWithLifecycle()
            ListMessages(vm.messages, graph)
            LiveChannelsScreen(
                ui = ui,
                channels = channels,
                server = graph.session.server,
                events = object : LiveChannelsEvents {
                    override fun onTab(tab: LiveTab) = tab(tab)
                    override fun onSearch(text: String) = vm.onSearch(text)
                    override fun onCountry(code: String?) = vm.onCountry(code)
                    override fun onLanguage(code: String?) = vm.onLanguage(code)
                    override fun onFavoritesOnly(on: Boolean) = vm.onFavoritesOnly(on)
                    override fun onGroup(group: LiveGroupFacet?) = vm.onGroup(group)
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
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            ListMessages(vm.messages, graph)
            LiveFavoritesScreen(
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
        composable<LiveWatchRoute> { entry ->
            val route = entry.toRoute<LiveWatchRoute>()
            val context = LocalContext.current.applicationContext
            val own = sessionsOf(graph)
            val access = accessOf(graph)
            val vm = viewModel {
                LivePlayerViewModel(route, repository(graph), { graph.session.server }) { scope ->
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
                    }
                }
            }
            KeepScreenOn(state.playing)
            val media3 = vm.live.engine as? Media3Engine
            LivePlayerScreen(
                state = state,
                ui = ui,
                server = graph.session.server,
                remoteKeys = graph.remoteKeys,
                surface = { if (media3 != null) VideoSurface(media3, raised = false) },
                events = object : LivePlayerEvents {
                    override fun onZap(direction: Int) = vm.zap(direction)
                    override fun onSelect(channel: LiveChannel) = vm.select(channel)
                    override fun onLast() = vm.last()
                    override fun onRetry() = vm.retry()
                    override fun onCycleList() = vm.cycleList()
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

        val LIVE_ROUTES = listOf(LiveStartRoute::class, LiveChannelsRoute::class, LiveFavoritesRoute::class, LiveWatchRoute::class)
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
