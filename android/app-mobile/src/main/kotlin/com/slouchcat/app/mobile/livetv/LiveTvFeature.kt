package com.slouchcat.app.mobile.livetv

import android.content.Context
import android.os.SystemClock
import androidx.activity.compose.LocalActivity
import androidx.annotation.OptIn
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalConfiguration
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
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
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
import com.slouchcat.app.mobile.shell.AppLink
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.app.mobile.shell.Feature
import com.slouchcat.app.mobile.shell.Label
import com.slouchcat.app.mobile.shell.MediaEntries
import com.slouchcat.app.mobile.shell.MediaEntry
import com.slouchcat.app.mobile.shell.MediaSection
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.media.data.RecordingsRepository
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.player.ApiLiveFavorites
import com.slouchcat.core.player.ApiLiveGuide
import com.slouchcat.core.player.DeviceFactsReader
import com.slouchcat.core.player.LiveFavorites
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.DeviceType
import com.slouchcat.core.player.LiveTvCodecs
import com.slouchcat.core.player.ApiLivePauseCalls
import com.slouchcat.core.player.LivePauseCalls
import com.slouchcat.core.player.LiveTvEngine
import com.slouchcat.core.player.LiveTvPlayer
import com.slouchcat.core.player.ServerPaths
import com.slouchcat.core.player.liveLogoUrl
import com.slouchcat.core.strings.R
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.withContext
import java.time.Instant
import java.time.ZoneId
import kotlin.coroutines.CoroutineContext

/**
 * «Fernsehen» on the phone (concept 31, 11.2 and 11.5; package 3): an entry of the media choice
 * just before «Webradio», shown only when `getSession` says `liveTv` for the active profile (the
 * server decides, rule 12). It opens [LiveTvRoute] without the shell: the channel watched last on
 * this phone is marked but does not start (concept 32, E-M2): the list opens without a picture,
 * a tapped channel starts and stops the sound (radio, audiobook) then, like the video player. The system bars hide while the picture fills the
 * screen (quer); the screen stays on while it plays or pauses. The request names the decoders of the phone
 * (package 4, 11.4: the server sends the original or the compatible form, or 415 «hier nicht
 * abspielbar»). Leaving the screen ends the request (20.1, 12.2); the return starts the channel
 * again. Now and next, logos and the programme guide (package 6): the times show on the device's
 * clock ([wallClock], [zone]), now and next follow the programme boundaries on the same clock, the
 * logos come through the app's image loader. Package 8: the star of a channel ([favorites]; a
 * refusal shows as a snackbar) and the sound tracks of the stream. Concept 32 (package 7): the
 * recordings of the account below the list, the button «Aufnehmen» of a line ([recordings]).
 * [player], [channels], [codecs], [last], [allowed], [guide]: tests bring fakes; [codecs] runs in [background].
 */
class LiveTvFeature(
    private val player: (Context, AppGraph) -> LiveTvPlayer = { context, graph -> LiveTvEngine(context, graph.http) },
    private val channels: (AppGraph) -> LiveChannels = { graph -> ApiLiveChannels(graph.api, graph.http) { graph.session.server } },
    private val codecs: (Context, DeviceType) -> String? = { context, type -> LiveTvCodecs.of(DeviceFactsReader(context).read(type)) },
    private val last: (Context) -> LastLiveChannel = ::DataStoreLastLiveChannel,
    private val allowed: (AppGraph) -> Flow<Boolean> = ::liveTvAllowed,
    private val background: CoroutineContext = Dispatchers.Default,
    private val guide: (AppGraph) -> LiveGuideSource = { graph -> ApiLiveGuide(graph.api, graph.http) { graph.session.server } },
    private val wallClock: () -> Instant = Instant::now,
    private val zone: () -> ZoneId = ZoneId::systemDefault,
    private val favorites: (AppGraph) -> LiveFavorites = { graph -> ApiLiveFavorites(graph.api, graph.http) { graph.session.server } },
    private val pauses: (AppGraph) -> LivePauseCalls = { graph -> ApiLivePauseCalls(graph.api, graph.http) { graph.session.server } },
    private val recordings: (AppGraph) -> RecordingsRepository = { graph -> graph.media.recordings },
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

    /**
     * `tv` and `tv/recordings`, the address of the notifications about recordings (concept 32, 15):
     * «Fernsehen» under «Start», where the media entry opens it too.
     */
    override fun link(address: String): AppLink? = when (address.removePrefix("/").substringBefore('?').trimEnd('/')) {
        "tv", RECORDINGS_ADDRESS -> AppLink("start", listOf(LiveTvRoute))
        else -> null
    }

    @OptIn(UnstableApi::class)
    override fun NavGraphBuilder.register(app: AppScope) {
        val graph = app.graph
        val navigator = app.navigator
        composable<LiveTvRoute> {
            val context = LocalContext.current.applicationContext
            val type = if (LocalConfiguration.current.smallestScreenWidthDp >= TABLET_DP) DeviceType.Tablet else DeviceType.Phone
            val vm = viewModel {
                LiveTvViewModel(
                    channels = channels(graph),
                    player = player(context, graph),
                    streamUrl = { id -> graph.session.server?.let { ServerPaths.absolute(it, "/api/v1/live/channels/$id/stream") } },
                    sessionEvents = graph.sessionEvents,
                    epoch = { graph.session.epoch.value },
                    clock = SystemClock::elapsedRealtime,
                    codecs = { withContext(background) { codecs(context, type) } },
                    last = last(context),
                    wallClock = wallClock,
                    favorites = favorites(graph),
                    pauses = pauses(graph),
                    leave = graph.scope,
                    // One thing at a time (11.1): a channel that starts ends the sound, the list alone does not (14.8).
                    stopSound = graph::stopSound,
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
                        is LiveTvMessage.FavoriteFailed -> graph.notices.show(R.string.liveTv_favoriteFailed, message.name)
                    }
                }
            }
            LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vm.onBackground() }
            LifecycleEventEffect(Lifecycle.Event.ON_START) { vm.onForeground() }
            // A pause keeps the screen on: the screen going off would end the request and with it the pause.
            LiveTvWindow(playing = ui.live.playing || ui.live.paused, picture = ui.watching)
            val recorded = liveTvRecordings(graph.session, remember(graph) { recordings(graph) }, graph.notices, logo, openRecordings = null, onChanged = vm::reloadMarks)
            LiveTvScreen(
                ui = ui,
                events = object : LiveTvEvents {
                    override fun onRetry() = vm.retry()
                    override fun onBack() = if (vm.ui.value.watching) vm.closePicture() else navigator.back()
                    override fun onPlay(channelId: Long) = vm.play(channelId)
                    override fun onStep(delta: Int) = vm.step(delta)
                    override fun onGroup(choice: LiveTvGroup) = vm.chooseGroup(choice)
                    override fun onFavorite(channelId: Long) = vm.toggleFavorite(channelId)
                    override fun onAudio(index: Int) = vm.selectAudio(index)
                    override fun onPlayPause() = vm.togglePause()
                    override fun onLive() = vm.live()
                    override fun onListShown(shown: Boolean) = vm.listShown(shown)
                    override fun onGuide() = guideVm.open(vm.ui.value.shown, vm.ui.value.channel?.id)
                },
                surface = { (vm.player as? LiveTvEngine)?.let { LiveSurface(it) } },
                clock = clock,
                logo = logo,
                guide = guideUi,
                guideEvents = object : LiveTvGuideEvents {
                    override fun onChoose(row: Int, at: Instant) = guideVm.choose(row, at)
                    override fun onStep(delta: Int) = guideVm.step(delta)
                    override fun onSeen(at: Instant) = guideVm.seen(at)
                    override fun onWatch(channelId: Long) {
                        guideVm.close()
                        vm.play(channelId)
                    }
                    override fun onClose() = guideVm.close()
                    override fun onRetry() = guideVm.retry()
                },
                recordings = recorded,
            )
        }
    }

    companion object {
        const val LIVE_TV = "livetv"

        /** The in-app address of the recordings (web route `/tv/recordings`). */
        const val RECORDINGS_ADDRESS = "tv/recordings"

        /** Directly before «Webradio» (order 90 in `AudioFeature`), after the libraries. */
        const val ORDER = 89

        private const val TABLET_DP = 600

        /** The guide's view model beside the page's. */
        private const val GUIDE = "livetv-guide"

        /** The clock of now and next and of the guide moves this often. */
        private const val TICK_MS = 15_000L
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
private fun LiveTvWindow(playing: Boolean, picture: Boolean) {
    val activity = LocalActivity.current ?: return
    val view = LocalView.current
    val landscape = LocalConfiguration.current.orientation == android.content.res.Configuration.ORIENTATION_LANDSCAPE
    // The list alone keeps the system bars as the rest of the app does (E-M2); only a picture quer hides them.
    DisposableEffect(activity, landscape, picture) {
        val bars = WindowCompat.getInsetsController(activity.window, view)
        bars.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        if (landscape && picture) bars.hide(WindowInsetsCompat.Type.systemBars()) else bars.show(WindowInsetsCompat.Type.systemBars())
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
