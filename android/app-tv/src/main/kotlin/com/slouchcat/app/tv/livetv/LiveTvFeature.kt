package com.slouchcat.app.tv.livetv

import android.content.Context
import android.os.SystemClock
import androidx.annotation.OptIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.foundation.layout.fillMaxSize
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import androidx.navigation.NavBackStackEntry
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import com.slouchcat.app.tv.TvGraph
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.audio.AudioForeground
import com.slouchcat.app.tv.browse.LiveTvRoute
import com.slouchcat.app.tv.shell.Label
import com.slouchcat.app.tv.shell.RailEntry
import com.slouchcat.app.tv.shell.RailMedia
import com.slouchcat.app.tv.shell.RailSection
import com.slouchcat.app.tv.shell.TvFeature
import com.slouchcat.app.tv.shell.TvScope
import com.slouchcat.app.tv.shell.isRoute
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.app.tv.player.TvFactsReader
import com.slouchcat.core.player.LiveTvCodecs
import com.slouchcat.core.player.ApiLivePauseCalls
import com.slouchcat.core.player.LivePauseCalls
import com.slouchcat.core.player.LiveTvEngine
import com.slouchcat.core.player.LiveTvPlayer
import com.slouchcat.core.player.ServerPaths
import com.slouchcat.core.strings.R
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.longPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.player.ApiLiveFavorites
import com.slouchcat.core.player.ApiLiveGuide
import com.slouchcat.core.player.LiveFavorites
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.liveLogoUrl
import androidx.compose.runtime.produceState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import kotlin.coroutines.CoroutineContext
import java.util.Collections
import java.util.WeakHashMap

/**
 * «Fernsehen» (concept 31, packages 1 and 3): an entry of the rail just before the radio, shown
 * only when `getSession` says `liveTv` (the server decides, rule 12); OK opens the channel watched
 * last on this TV, else the one with the smallest number, in full screen ([LiveTvRoute], without
 * the rail): from the rail to the picture 2 presses (11.5, B.13). Starting TV stops the radio
 * (`AudioFeature`). Now and next, logos and the programme guide (package 6): the times show on the
 * clock of the device ([wallClock], [zone], read again every [TICK_MS]), the list loads again at
 * programme boundaries on the same clock, the logos come through the app's image loader. Package 8:
 * the star of a channel ([favorites]; a refusal shows as a toast) and the sound tracks of the stream. [player], [channels], [codecs], [last], [guide]: tests bring fakes; [codecs]
 * runs in [background].
 */
class LiveTvFeature(
    private val player: (Context, TvGraph) -> LiveTvPlayer = { context, graph -> LiveTvEngine(context, graph.http) },
    private val channels: (TvGraph) -> LiveChannels = { graph -> ApiLiveChannels(graph.api, graph.http) { graph.session.server } },
    private val codecs: (Context, TvGraph) -> String? = { context, graph -> LiveTvCodecs.of(TvFactsReader(context) { graph.device.name }.read()) },
    private val last: (Context) -> LastLiveChannel = ::DataStoreLastLiveChannel,
    private val background: CoroutineContext = Dispatchers.Default,
    private val guide: (TvGraph) -> LiveGuideSource = { graph -> ApiLiveGuide(graph.api, graph.http) { graph.session.server } },
    private val wallClock: () -> Instant = Instant::now,
    private val zone: () -> ZoneId = ZoneId::systemDefault,
    private val favorites: (TvGraph) -> LiveFavorites = { graph -> ApiLiveFavorites(graph.api, graph.http) { graph.session.server } },
    private val pauses: (TvGraph) -> LivePauseCalls = { graph -> ApiLivePauseCalls(graph.api, graph.http) { graph.session.server } },
) : TvFeature {
    /** Whether the active profile of a graph may watch TV, as `getSession` said in this epoch. */
    private val allowed = Collections.synchronizedMap(WeakHashMap<TvGraph, MutableState<Boolean>>())

    /** The answer of the graph shown last: the rail reads it as Compose state, so it follows the answer. */
    private val shown = mutableStateOf<MutableState<Boolean>?>(null)

    override val fullScreen = setOf(LiveTvRoute::class)

    override val media = listOf(
        RailMedia {
            listOfNotNull(
                RailEntry(
                    key = LIVE_TV,
                    section = RailSection.Media,
                    order = ORDER,
                    label = Label.Res(R.string.nav_liveTv),
                    icon = SlouchcatIcon.Tv.vector,
                    route = LiveTvRoute,
                    isCurrent = { it.isRoute(LiveTvRoute::class) },
                ).takeIf { shown.value?.value == true },
            )
        },
    )

    override val overlay: @Composable (TvScope, NavBackStackEntry?, Boolean) -> Unit = { app, _, _ ->
        val graph = app.graph
        val state = remember(graph) { allowed.getOrPut(graph) { mutableStateOf(false) } }
        val epoch by graph.session.epoch.collectAsStateWithLifecycle()
        LaunchedEffect(graph, epoch) {
            shown.value = state
            val server = graph.session.server ?: return@LaunchedEffect
            state.value = (graph.auth.session(server) as? ApiResult.Ok)?.value?.liveTv == true
        }
    }

    @OptIn(UnstableApi::class)
    override fun NavGraphBuilder.register(app: TvScope) {
        val graph = app.graph
        val navigator = app.navigator
        composable<LiveTvRoute> {
            val context = LocalContext.current.applicationContext
            val vm = viewModel {
                LiveTvViewModel(
                    channels = channels(graph),
                    player = player(context, graph),
                    streamUrl = { id -> graph.session.server?.let { ServerPaths.absolute(it, "/api/v1/live/channels/$id/stream") } },
                    sessionEvents = graph.sessionEvents,
                    epoch = { graph.session.epoch.value },
                    clock = SystemClock::elapsedRealtime,
                    codecs = { withContext(background) { codecs(context, graph) } },
                    last = last(context),
                    wallClock = wallClock,
                    favorites = favorites(graph),
                    pauses = pauses(graph),
                    leave = graph.scope,
                )
            }
            val guideVm = viewModel(key = GUIDE) { LiveTvGuideViewModel(guide(graph), wallClock, zone) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            val guideUi by guideVm.ui.collectAsStateWithLifecycle()
            // The clock of the device for now and next and the line «jetzt»; the zone may change while the page is open.
            val clock by produceState(LiveTvClock(wallClock(), zone())) {
                while (true) {
                    delay(TICK_MS)
                    value = LiveTvClock(wallClock(), zone())
                    guideVm.tick()
                }
            }
            val server = graph.session.server
            val logo = remember(server) { { channel: LiveChannel -> liveLogoUrl(server, channel) } }
            LaunchedEffect(vm) {
                vm.messages.collect { message ->
                    when (message) {
                        is LiveTvMessage.FavoriteFailed -> graph.toasts.show(R.string.liveTv_favoriteFailed, message.name)
                    }
                }
            }
            LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vm.onBackground() }
            LifecycleEventEffect(Lifecycle.Event.ON_START) { vm.onForeground() }
            OutputGone(graph, vm)
            // A pause stays on screen: the screen saver would end the request and with it the pause.
            KeepScreenOn(ui.live.playing || ui.live.paused)
            LiveTvScreen(
                ui = ui,
                events = object : LiveTvEvents {
                    override fun onRetry() = vm.retry()
                    override fun onBack() {
                        navigator.back()
                    }

                    override fun onPlay(channelId: Long) = vm.play(channelId)

                    override fun onStep(delta: Int, repeat: Boolean) = vm.step(delta, repeat)

                    override fun onRelease() = vm.release()

                    override fun onDigit(digit: Int) = vm.digit(digit)

                    override fun onConfirm(): Boolean = vm.confirm()

                    override fun onGroup(choice: LiveTvGroup) = vm.chooseGroup(choice)

                    override fun onFavorite(channelId: Long) = vm.toggleFavorite(channelId)

                    override fun onAudio(index: Int) = vm.selectAudio(index)

                    override fun onPlayPause() = vm.togglePause()

                    override fun onLive() = vm.live()

                    override fun onGuide(channelId: Long?) = guideVm.open(vm.ui.value.shown, channelId)

                    override fun onListShown(shown: Boolean) = vm.listShown(shown)
                },
                surface = { (vm.player as? LiveTvEngine)?.let { LiveSurface(it) } },
                clock = clock,
                logo = logo,
                guide = guideUi,
                guideEvents = object : LiveTvGuideEvents {
                    override fun onMove(delta: Int) = guideVm.move(delta)

                    override fun onStep(delta: Int) = guideVm.step(delta)

                    override fun onJump(number: Int) = guideVm.jump(number)

                    override fun onWatch(channelId: Long) {
                        guideVm.close()
                        vm.play(channelId)
                    }

                    override fun onClose() = guideVm.close()

                    override fun onRetry() = guideVm.retry()
                },
            )
        }
    }

    companion object {
        const val LIVE_TV = "livetv"

        /** Directly before the radio (`AudioFeature.RADIO_ORDER` = 1000), after the libraries. */
        const val ORDER = 999

        /** The clock of now and next and of the guide is read again this often. */
        const val TICK_MS = 15_000L

        private const val GUIDE = "livetv-guide"
    }
}

private val Context.liveTvPreferences: DataStore<Preferences> by preferencesDataStore(name = "livetv")

/** [LastLiveChannel] in a DataStore of the app: the channel watched last on this TV (B.13). */
class DataStoreLastLiveChannel(context: Context) : LastLiveChannel {
    private val store = context.applicationContext.liveTvPreferences

    override suspend fun read(): Long? = store.data.first()[LAST]

    override suspend fun write(channelId: Long) {
        store.edit { it[LAST] = channelId }
    }

    private companion object {
        val LAST = longPreferencesKey("last_channel")
    }
}

/**
 * Another input of the TV: the activity stays started, so the HDMI output that went away
 * ([AudioForeground.outputGone], the radio's signal) ends the request; its return starts it again
 * while the page is in front.
 */
@Composable
private fun OutputGone(graph: TvGraph, vm: LiveTvViewModel) {
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val gone = remember(graph) { graph.registry.features.filterIsInstance<AudioFeature>().firstOrNull()?.audioOf(graph, context)?.lifecycle?.outputGone }
    LaunchedEffect(gone, vm) {
        gone?.drop(1)?.collect { away ->
            when {
                away -> vm.onBackground()
                lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED) -> vm.onForeground()
            }
        }
    }
}

/** No screen saver while the picture runs. */
@Composable
private fun KeepScreenOn(playing: Boolean) {
    val view = LocalView.current
    DisposableEffect(view, playing) {
        view.keepScreenOn = playing
        onDispose { view.keepScreenOn = false }
    }
}

/** Media3's view without its controls: the picture of [engine] on a SurfaceView. */
@OptIn(UnstableApi::class)
@Composable
private fun LiveSurface(engine: LiveTvEngine) {
    val edge = SlouchcatTheme.colors.bg.toArgb()
    AndroidView(
        factory = { context ->
            PlayerView(context).apply {
                useController = false
                isFocusable = false
                resizeMode = AspectRatioFrameLayout.RESIZE_MODE_FIT
                setShutterBackgroundColor(edge)
                player = engine.player
            }
        },
        onRelease = { it.player = null },
        modifier = Modifier.fillMaxSize(),
    )
}
