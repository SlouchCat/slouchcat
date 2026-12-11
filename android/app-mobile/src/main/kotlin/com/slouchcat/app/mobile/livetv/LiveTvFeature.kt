package com.slouchcat.app.mobile.livetv

import android.content.Context
import android.os.SystemClock
import androidx.activity.compose.LocalActivity
import androidx.annotation.OptIn
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.longPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import androidx.navigation.NavDestination.Companion.hasRoute
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.browse.LiveTvRoute
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.app.mobile.shell.Feature
import com.slouchcat.app.mobile.shell.Label
import com.slouchcat.app.mobile.shell.MediaEntries
import com.slouchcat.app.mobile.shell.MediaEntry
import com.slouchcat.app.mobile.shell.MediaSection
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveTvEngine
import com.slouchcat.core.player.LiveTvPlayer
import com.slouchcat.core.player.ServerPaths
import com.slouchcat.core.strings.R
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow

/**
 * «Fernsehen» on the phone (concept 31, 11.2 and 11.5; package 3): an entry of the media choice
 * just before «Webradio», shown only when `getSession` says `liveTv` for the active profile (the
 * server decides, rule 12). It opens [LiveTvRoute] without the shell: the channel watched last on
 * this phone plays, else the one with the smallest number (B.13). Starting TV stops the sound
 * (radio, audiobook), like the video player. The system bars hide while the picture fills the
 * screen (quer); the screen stays on while it plays. [player], [channels], [last], [allowed]: tests
 * bring fakes.
 */
class LiveTvFeature(
    private val player: (Context, AppGraph) -> LiveTvPlayer = { context, graph -> LiveTvEngine(context, graph.http) },
    private val channels: (AppGraph) -> LiveChannels = { graph -> ApiLiveChannels(graph.api, graph.http) { graph.session.server } },
    private val last: (Context) -> LastLiveChannel = ::DataStoreLastLiveChannel,
    private val allowed: (AppGraph) -> Flow<Boolean> = ::liveTvAllowed,
) : Feature {
    override val fullScreen = setOf(LiveTvRoute::class)

    override val media = listOf(
        MediaEntries {
            listOf(
                MediaEntry(
                    key = LIVE_TV,
                    section = MediaSection.Media,
                    order = ORDER,
                    label = Label.Res(R.string.nav_liveTv),
                    icon = SlouchcatIcon.Tv,
                    route = LiveTvRoute,
                    isCurrent = { it.destination.hasRoute(LiveTvRoute::class) },
                    shown = allowed,
                ),
            )
        },
    )

    @OptIn(UnstableApi::class)
    override fun NavGraphBuilder.register(app: AppScope) {
        val graph = app.graph
        val navigator = app.navigator
        composable<LiveTvRoute> {
            val context = LocalContext.current.applicationContext
            val vm = viewModel {
                // One thing at a time (11.1): TV ends the sound.
                graph.stopSound()
                LiveTvViewModel(
                    channels = channels(graph),
                    player = player(context, graph),
                    streamUrl = { id -> graph.session.server?.let { ServerPaths.absolute(it, "/api/v1/live/channels/$id/stream") } },
                    sessionEvents = graph.sessionEvents,
                    epoch = { graph.session.epoch.value },
                    clock = SystemClock::elapsedRealtime,
                    last = last(context),
                )
            }
            val ui by vm.ui.collectAsStateWithLifecycle()
            LiveTvWindow(playing = ui.live.playing)
            LiveTvScreen(
                ui = ui,
                events = object : LiveTvEvents {
                    override fun onRetry() = vm.retry()
                    override fun onBack() = navigator.back()
                    override fun onPlay(channelId: Long) = vm.play(channelId)
                    override fun onStep(delta: Int) = vm.step(delta)
                    override fun onGroup(name: String?) = vm.chooseGroup(name)
                },
                surface = { (vm.player as? LiveTvEngine)?.let { LiveSurface(it) } },
            )
        }
    }

    companion object {
        const val LIVE_TV = "livetv"

        /** Directly before «Webradio» (order 90 in `AudioFeature`), after the libraries. */
        const val ORDER = 89
    }
}

/** Whether the active profile may watch TV, as `getSession` says (asked once per epoch by the shell). */
fun liveTvAllowed(graph: AppGraph): Flow<Boolean> = flow {
    val server = graph.session.server
    emit(server != null && (graph.auth.session(server) as? ApiResult.Ok)?.value?.liveTv == true)
}

private val Context.liveTvPreferences: DataStore<Preferences> by preferencesDataStore(name = "livetv")

/** [LastLiveChannel] in a DataStore of the app: the channel watched last on this phone (B.13). */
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
 * The window of «Fernsehen»: the system bars hide while the picture fills the screen (quer; a swipe
 * shows them for a moment) and come back hochkant, where the list stands below the picture; the
 * screen stays on while the picture runs. Everything goes back when the page goes. The phone turns
 * freely (11.2: hochkant picture and list, quer full screen).
 */
@Composable
private fun LiveTvWindow(playing: Boolean) {
    val activity = LocalActivity.current ?: return
    val view = LocalView.current
    val landscape = androidx.compose.ui.platform.LocalConfiguration.current.orientation == android.content.res.Configuration.ORIENTATION_LANDSCAPE
    DisposableEffect(activity, landscape) {
        val bars = WindowCompat.getInsetsController(activity.window, view)
        bars.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        if (landscape) bars.hide(WindowInsetsCompat.Type.systemBars()) else bars.show(WindowInsetsCompat.Type.systemBars())
        onDispose { bars.show(WindowInsetsCompat.Type.systemBars()) }
    }
    DisposableEffect(view, playing) {
        view.keepScreenOn = playing
        onDispose { view.keepScreenOn = false }
    }
}

/** Media3's view without its controls: the picture of [engine]. */
@OptIn(UnstableApi::class)
@Composable
private fun LiveSurface(engine: LiveTvEngine) {
    val edge = SlouchcatTheme.colors.bg.toArgb()
    AndroidView(
        factory = { context ->
            PlayerView(context).apply {
                useController = false
                resizeMode = AspectRatioFrameLayout.RESIZE_MODE_FIT
                setShutterBackgroundColor(edge)
                player = engine.player
            }
        },
        onRelease = { it.player = null },
        modifier = Modifier.fillMaxSize(),
    )
}
