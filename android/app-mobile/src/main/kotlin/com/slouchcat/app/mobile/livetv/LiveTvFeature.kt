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
import com.slouchcat.app.mobile.browse.LiveTvGuideRoute
import com.slouchcat.app.mobile.browse.LiveTvRoute
import com.slouchcat.app.mobile.browse.RecordingPlayerRoute
import com.slouchcat.app.mobile.browse.RecordingRoute
import com.slouchcat.app.mobile.browse.RecordingSeriesRoute
import com.slouchcat.app.mobile.browse.RecordingsRoute
import com.slouchcat.app.mobile.recordings.RecordingEvents
import com.slouchcat.app.mobile.recordings.RecordingSheet
import com.slouchcat.app.mobile.recordings.RecordingSheetHost
import com.slouchcat.app.mobile.recordings.RecordingsPageEvents
import com.slouchcat.app.mobile.recordings.RecordingsScreen
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.browse.recordings.RecordingsViewModel
import com.slouchcat.core.media.data.RecordingFilter
import androidx.navigation.toRoute
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.saveable.rememberSaveable
import kotlin.reflect.KClass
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
import java.time.LocalDate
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
    override val fullScreen = AREA + PAGES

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
                    isCurrent = { entry -> (AREA + PAGES).any { entry.destination.hasRoute(it) } },
                    shown = allowed,
                ),
            )
        },
    )

    /**
     * `tv`: «Fernsehen» under «Start», where the media entry opens it too; `tv/recordings`, the
     * address of the push messages about recordings (concept 32, 15; they carry no recording, K32-S-08):
     * the page «Aufnahmen» (B6).
     */
    override fun link(address: String): AppLink? = when (address.removePrefix("/").substringBefore('?').trimEnd('/')) {
        "tv" -> AppLink("start", listOf(LiveTvRoute))
        RECORDINGS_ADDRESS -> AppLink("start", listOf(RecordingsRoute()))
        else -> null
    }

    override fun NavGraphBuilder.register(app: AppScope) {
        composable<LiveTvRoute> { TvPage(app, openGuide = false) }
        composable<LiveTvGuideRoute> { TvPage(app, openGuide = true) }
        composable<RecordingsRoute> { entry -> RecordingsPage(app, entry.toRoute<RecordingsRoute>().tab) }
        composable<RecordingRoute> { entry ->
            val graph = app.graph
            RecordingDetailPage(app, remember(graph) { recordings(graph) }, entry.toRoute<RecordingRoute>().id, bar = { target -> pageTarget(app, target) }, play = player(app))
        }
        composable<RecordingSeriesRoute> { entry ->
            val graph = app.graph
            RecordingSeriesPage(app, remember(graph) { recordings(graph) }, entry.toRoute<RecordingSeriesRoute>().key, bar = { target -> pageTarget(app, target) }, play = player(app))
        }
    }

    /**
     * «Fernsehen»: the picture, the list, the guide ([openGuide]: opened once the list is there, the
     * target «Programm» from the page «Aufnahmen») and the recordings of the account.
     */
    @OptIn(UnstableApi::class)
    @Composable
    private fun TvPage(app: AppScope, openGuide: Boolean) {
        val graph = app.graph
        val navigator = app.navigator
        run {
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
            val recorded = liveTvRecordings(
                graph.session,
                remember(graph) { recordings(graph) },
                graph.notices,
                logo,
                openRecordings = { tab -> navigator.swap(RecordingsRoute(recordingsTabKey(tab)), AREA, PAGES) },
                onChanged = {
                    vm.reloadMarks()
                    // The marks of an open guide, too.
                    guideVm.refresh()
                },
                now = wallClock,
                openMark = { id -> navigator.navigate(RecordingRoute(id)) },
                openRecording = { recording -> navigator.navigate(recordingRoute(recording)) },
                play = player(app),
            )
            // The target «Programm» of the page «Aufnahmen»: the guide opens once, when the list is there.
            var guideAsked by rememberSaveable { mutableStateOf(false) }
            // The guide is the target «Programm» itself (H-b of the review of 7b): «Programm» chosen in its bar, and
            // its Back leaves «Fernsehen» at once; after «Diesen Sender schauen» it is the ordinary guide of the page.
            var asTarget by rememberSaveable { mutableStateOf(openGuide) }
            val listReady = ui.list is ChannelList.Ready
            LaunchedEffect(listReady) {
                if (openGuide && listReady && !guideAsked) {
                    guideAsked = true
                    guideVm.open(vm.ui.value.shown, vm.ui.value.channel?.id, vm.ui.value.group)
                }
            }
            // The guide shows the group of the list (E-M23): chosen in either, it is the ring of the swipes.
            LaunchedEffect(ui.group) { guideVm.group(ui.group, ui.shown) }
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
                    override fun onGuide() = guideVm.open(vm.ui.value.shown, vm.ui.value.channel?.id, vm.ui.value.group)
                },
                surface = { (vm.player as? LiveTvEngine)?.let { LiveSurface(it) } },
                clock = clock,
                logo = logo,
                guide = guideUi,
                guideEvents = object : LiveTvGuideEvents {
                    override fun onChoose(row: Int, at: Instant) = guideVm.choose(row, at)
                    override fun onStep(delta: Int) = guideVm.step(delta)
                    override fun onSeen(from: Instant, until: Instant, place: Long, moving: Boolean) = guideVm.seen(from, until, place, moving)
                    override fun onDay(day: LocalDate?) = guideVm.day(day)
                    override fun onGroup(choice: LiveTvGroup) = vm.chooseGroup(choice)
                    override fun onWatch(channelId: Long) {
                        asTarget = false
                        guideVm.close()
                        vm.play(channelId)
                    }
                    override fun onClose() = if (asTarget) navigator.back() else guideVm.close()
                    override fun onRetry() = guideVm.retry()
                },
                recordings = recorded,
                guideBar = if (asTarget) ({ target -> pageTarget(app, target) }) else null,
            )
        }
    }

    /** The page «Aufnahmen» (concept 32, 14.4 and 14.8) at [tab]; its view model per session epoch, read again when the page comes back. */
    @Composable
    private fun RecordingsPage(app: AppScope, tab: String?) {
        val graph = app.graph
        val navigator = app.navigator
        val repository = remember(graph) { recordings(graph) }
        val epoch by graph.session.epoch.collectAsStateWithLifecycle()
        val vm = viewModel(key = "$RECORDINGS_PAGE-$epoch") { RecordingsViewModel(graph.session, repository, recordingsTab(tab)) }
        val state by vm.state.collectAsStateWithLifecycle()
        var sheet by remember { mutableStateOf<RecordingSheet?>(null) }
        val host = recordingsHost(vm, graph.notices)
        val fromStart: ((LiveRecording) -> Unit)? = player(app)?.let { start -> { recording -> start(recording, true) } }
        val events = remember(vm) {
            object : RecordingEvents {
                override fun onStop(recording: LiveRecording) = host.stop(recording)

                override fun onDeleteRule(rule: LiveRecordingRule) = vm.onDeleteRule(rule)

                override fun onDelete(recording: LiveRecording) = vm.onDelete(recording)

                override val open: (LiveRecording) -> Unit = { recording -> navigator.navigate(recordingRoute(recording)) }

                override val openRule: (LiveRecordingRule) -> Unit = { rule -> rule.seriesKey?.let { navigator.navigate(RecordingSeriesRoute(it)) } }

                override val play: ((LiveRecording) -> Unit)? = fromStart
            }
        }
        val page = remember(vm, navigator) {
            object : RecordingsPageEvents {
                override fun onBack() = navigator.back()
                override fun onRetry() = vm.retry()
                override fun onTab(tab: RecordingsTab) = vm.onTab(tab)
                override fun onFilter(filter: RecordingFilter) = vm.onFilter(filter)
                override fun onText(text: String) = vm.onText(text)
                override fun onSubmit() = vm.onSubmit()
                override fun onMore(tab: RecordingsTab) = vm.onMore(tab)
                override fun onTarget(target: LiveTvTarget) = when (target) {
                    LiveTvTarget.Channels -> navigator.swap(LiveTvRoute, AREA, PAGES)
                    LiveTvTarget.Programme -> navigator.swap(LiveTvGuideRoute, AREA, PAGES)
                    LiveTvTarget.Recordings -> Unit
                }
            }
        }
        RecordingsScreen(state, vm.images, page, events, onSheet = { sheet = it })
        RecordingSheetHost(sheet, events, onClose = { sheet = null }, onSheet = { sheet = it })
    }

    /** The player of a recording (B5) at the start or where the server resumes; `null` while no feature has it. */
    private fun player(app: AppScope): ((LiveRecording, Boolean) -> Unit)? =
        if (app.navigator.canOpen(RecordingPlayerRoute::class)) ({ recording, fromStart -> app.navigator.navigate(RecordingPlayerRoute(recording.id, fromStart)) }) else null

    /** A target of the bar from the details of a recording or a series: the details go, with the target below them (14.8). */
    private fun pageTarget(app: AppScope, target: LiveTvTarget) = when (target) {
        LiveTvTarget.Channels -> app.navigator.swap(LiveTvRoute, AREA, PAGES)
        LiveTvTarget.Programme -> app.navigator.swap(LiveTvGuideRoute, AREA, PAGES)
        LiveTvTarget.Recordings -> app.navigator.swap(RecordingsRoute(), AREA, PAGES)
    }

    companion object {
        const val LIVE_TV = "livetv"

        /** The in-app address of the recordings (web route `/tv/recordings`). */
        const val RECORDINGS_ADDRESS = "tv/recordings"

        /** Directly before «Webradio» (order 90 in `AudioFeature`), after the libraries. */
        const val ORDER = 89

        private const val TABLET_DP = 600

        /** The pages of «Fernsehen»: the targets of its bar replace each other (concept 32, 14.8). */
        val AREA: Set<KClass<out Any>> = setOf(LiveTvRoute::class, LiveTvGuideRoute::class, RecordingsRoute::class)

        /** The pages below the targets of «Fernsehen»: the details of a recording and a recorded series (B4); a target of the bar replaces them, too. */
        val PAGES: Set<KClass<out Any>> = setOf(RecordingRoute::class, RecordingSeriesRoute::class)

        private const val RECORDINGS_PAGE = "recordings-page"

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
