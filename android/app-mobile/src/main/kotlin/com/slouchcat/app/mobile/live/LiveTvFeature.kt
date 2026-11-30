package com.slouchcat.app.mobile.live

import android.content.Context
import androidx.activity.compose.LocalActivity
import androidx.annotation.OptIn
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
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
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.app.mobile.shell.Feature
import com.slouchcat.app.mobile.shell.Label
import com.slouchcat.app.mobile.shell.MediaEntries
import com.slouchcat.app.mobile.shell.MediaEntry
import com.slouchcat.app.mobile.shell.MediaSection
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGroupFacet
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.api.generated.models.SessionInfo
import com.slouchcat.core.browse.live.LiveChannelsViewModel
import com.slouchcat.core.browse.live.LiveFavoritesViewModel
import com.slouchcat.core.browse.live.LiveListMessage
import com.slouchcat.core.browse.live.LiveStartViewModel
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.media.LiveAccess
import com.slouchcat.core.media.data.ApiLiveRepository
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.ApiLiveServer
import com.slouchcat.core.player.DataStoreDeviceSettingsStore
import com.slouchcat.core.player.DeviceFactsReader
import com.slouchcat.core.player.DeviceType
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
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.onStart
import kotlinx.coroutines.joinAll
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.HttpUrl
import java.util.Collections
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

    fun accessOf(graph: AppGraph): LiveAccess = accesses.getOrPut(graph) { LiveAccess(graph.session, graph.scope, rights(graph)) }

    private fun sessionsOf(graph: AppGraph): LiveSessions = sessions.getOrPut(graph) { LiveSessions(graph) }

    override val fullScreen = setOf(LiveWatchRoute::class)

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
                    visible = { graph -> accessOf(graph).let { access -> access.tv.onStart { access.refresh() } } },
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

    override fun NavGraphBuilder.register(app: AppScope) {
        val graph = app.graph
        val navigator = app.navigator
        val tab: (LiveTab) -> Unit = { tab ->
            when (tab) {
                LiveTab.Start -> navigator.openTab(LiveStartRoute, LIVE_AREA)
                LiveTab.Channels -> navigator.openTab(LiveChannelsRoute(), LIVE_AREA)
            }
        }
        val watch: (LiveChannel, LiveZapList) -> Unit = { channel, list -> navigator.navigate(LiveWatchRoute.of(channel.id, list)) }

        composable<LiveStartRoute> {
            val vm = viewModel { LiveStartViewModel(graph.session, repository(graph)) }
            val state by vm.state.collectAsStateWithLifecycle()
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            val snackbar = listMessages(vm.messages)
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
                snackbar = snackbar,
            )
        }
        composable<LiveChannelsRoute> { entry ->
            val route = entry.toRoute<LiveChannelsRoute>()
            val vm = viewModel { LiveChannelsViewModel(graph.session, repository(graph), route.query, route.groupName) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            val channels by vm.channels.collectAsStateWithLifecycle()
            val snackbar = listMessages(vm.messages)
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
                snackbar = snackbar,
            )
        }
        composable<LiveFavoritesRoute> {
            val vm = viewModel { LiveFavoritesViewModel(graph.session, repository(graph)) }
            val state by vm.state.collectAsStateWithLifecycle()
            val arrange by vm.arrange.collectAsStateWithLifecycle()
            LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.onShown() }
            val snackbar = listMessages(vm.messages)
            LiveFavoritesScreen(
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
        composable<LiveWatchRoute> { entry -> PlayerPage(app, entry.toRoute()) }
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
            LivePlayerViewModel(route, repository(graph), { graph.session.server }) { scope ->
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
        // Home, another app, the screen off: pause; after 30 s the session ends, back in front the
        // same channel is tuned again («Neu eingeschaltet», `14` 4.5, AK-L-319).
        LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vm.onBackground() }
        LifecycleEventEffect(Lifecycle.Event.ON_START) { vm.onForeground() }
        val snackbar = remember { SnackbarHostState() }
        val resources = LocalResources.current
        LaunchedEffect(vm) {
            vm.messages.collect { message ->
                val text = when (message) {
                    is LiveMessage.Wrapped -> resources.getString(R.string.live_player_wrapped, listOfNotNull(message.channel.number?.toString(), message.channel.name).joinToString(" "))
                    LiveMessage.Retuned -> resources.getString(R.string.live_player_retuned)
                }
                snackbar.showSnackbar(text)
            }
        }
        val across = LocalWindowInfo.current.containerSize.let { it.width > it.height }
        LiveWindow(across = across, playing = state.playing)
        val media3 = vm.live.engine as? Media3Engine
        LivePlayerScreen(
            state = state,
            ui = ui,
            server = graph.session.server,
            snackbar = snackbar,
            surface = { if (media3 != null) VideoSurface(media3) },
            events = object : LivePlayerEvents {
                override fun onZap(direction: Int) = vm.zap(direction)
                override fun onSelect(channel: LiveChannel) = vm.select(channel)
                override fun onRetry() = vm.retry()
                override fun onChooseList(list: LiveZapList) = vm.chooseList(list)
                override fun onBack() = navigator.back()
                override fun onHome() = navigator.toHome()
            },
        )
    }

    companion object {
        const val KEY = "livetv"

        /** Right after Webradio (`AudioFeature`, order 90), `14` 1.1. */
        const val ORDER = 95

        private const val TABLET_DP = 600
    }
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
        withTimeoutOrNull(STOP_WAIT_MS) { finals.children.toList().joinAll() }
    }

    private companion object {
        const val STOP_WAIT_MS = 3_000L
    }
}
