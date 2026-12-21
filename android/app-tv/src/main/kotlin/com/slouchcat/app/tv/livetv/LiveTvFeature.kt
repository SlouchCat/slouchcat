package com.slouchcat.app.tv.livetv

import android.content.Context
import android.os.SystemClock
import androidx.annotation.OptIn
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.viewinterop.AndroidView
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.longPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import androidx.navigation.NavBackStackEntry
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import androidx.navigation.toRoute
import com.slouchcat.app.tv.TvGraph
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.audio.AudioForeground
import com.slouchcat.app.tv.browse.LiveTvPictureRoute
import com.slouchcat.app.tv.browse.LiveTvRoute
import com.slouchcat.app.tv.browse.RecordingMatchRoute
import com.slouchcat.app.tv.browse.RecordingRoute
import com.slouchcat.app.tv.browse.RecordingSeriesRoute
import com.slouchcat.app.tv.browse.RecordingsRoute
import com.slouchcat.app.tv.player.TvFactsReader
import com.slouchcat.app.tv.recordings.RecordingsPage
import com.slouchcat.app.tv.recordings.TvRecordings
import com.slouchcat.app.tv.recordings.recordingPages
import com.slouchcat.app.tv.recordings.rememberTvRecordings
import com.slouchcat.app.tv.shell.Label
import com.slouchcat.app.tv.shell.RailEntry
import com.slouchcat.app.tv.shell.RailMedia
import com.slouchcat.app.tv.shell.RailSection
import com.slouchcat.app.tv.shell.TvFeature
import com.slouchcat.app.tv.shell.TvScope
import com.slouchcat.app.tv.shell.isRoute
import com.slouchcat.app.tv.ui.LocalOpenedByHeldOk
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.browse.recordings.rowMark
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.data.available
import com.slouchcat.core.player.ApiLiveFavorites
import com.slouchcat.core.player.ApiLiveGuide
import com.slouchcat.core.player.ApiLivePauseCalls
import com.slouchcat.core.player.LiveFavorites
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LivePauseCalls
import com.slouchcat.core.player.LiveTvCodecs
import com.slouchcat.core.player.LiveTvEngine
import com.slouchcat.core.player.LiveTvPlayer
import com.slouchcat.core.player.ServerPaths
import com.slouchcat.core.player.liveLogoUrl
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.util.Collections
import java.util.WeakHashMap
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext

/**
 * «Fernsehen» (concept 31, packages 1 and 3; concept 32 E-M2, E-M16 to E-M18): an entry of the
 * rail just before the radio, shown only when `getSession` says `liveTv` (the server decides, rule
 * 12); OK opens the page «Fernsehen» ([LiveTvRoute], in the frame of the shell) with the channels
 * and the recording area, starting at the channel watched last on this TV; OK on a line opens the
 * live picture ([LiveTvPictureRoute], without the rail), and only that asks for a reception (E-M2).
 * Back from the picture leads to the page. Starting TV stops the radio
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
    /** The answer of the graph shown last: the rail reads it as Compose state, so it follows the answer. */
    private val shown = mutableStateOf<MutableState<Boolean>?>(null)

    /** Whether the profile of a graph has recordings in this epoch (TV right and a folder, L-2, E-M9). */
    private val recordable = Collections.synchronizedMap(WeakHashMap<TvGraph, MutableState<Boolean>>())

    private val shownRecordings = mutableStateOf<MutableState<Boolean>?>(null)

    override val fullScreen = setOf(LiveTvPictureRoute::class)

    override val media = listOf(
        RailMedia {
            listOfNotNull(
                RailEntry(
                    key = LIVE_TV,
                    section = RailSection.Media,
                    order = ORDER,
                    label = Label.Res(R.string.nav_liveTv),
                    icon = SlouchcatIcon.Tv.vector,
                    route = LiveTvRoute(),
                    isCurrent = { it.isRoute(LiveTvRoute::class) },
                ).takeIf { shown.value?.value == true },
                // «Aufnahmen» (concept 32, E-M15): right after «Fernsehen», only with recordings.
                RailEntry(
                    key = RECORDINGS,
                    section = RailSection.Media,
                    order = RECORDINGS_ORDER,
                    label = Label.Res(R.string.nav_liveTvRecordings),
                    icon = SlouchcatIcon.Record.vector,
                    route = RecordingsRoute,
                    // The details, the series and the correction belong to «Aufnahmen» (mockup `#tv/serie`, `#tv/folge`, `#tv/korrektur`).
                    isCurrent = { route ->
                        route.isRoute(RecordingsRoute::class) || route.isRoute(RecordingRoute::class) || route.isRoute(RecordingSeriesRoute::class) || route.isRoute(RecordingMatchRoute::class)
                    },
                ).takeIf { shown.value?.value == true && shownRecordings.value?.value == true },
            )
        },
    )

    override val overlay: @Composable (TvScope, NavBackStackEntry?, Boolean) -> Unit = { app, _, _ ->
        val graph = app.graph
        val state = remember(graph) { allowed.getOrPut(graph) { mutableStateOf(false) } }
        val records = remember(graph) { recordable.getOrPut(graph) { mutableStateOf(false) } }
        val epoch by graph.session.epoch.collectAsStateWithLifecycle()
        LaunchedEffect(graph, epoch) {
            shown.value = state
            shownRecordings.value = records
            val server = graph.session.server ?: return@LaunchedEffect
            state.value = (graph.auth.session(server) as? ApiResult.Ok)?.value?.liveTv == true
            // One question per epoch (L-2): the storage of the account says whether there are recordings.
            records.value = state.value && graph.media.recordings.available(server)
        }
    }

    /** The ViewModel of «Fernsehen» in [owner]: the page and the live picture above it share it (E-M17). */
    @Composable
    private fun liveTvViewModel(graph: TvGraph, owner: ViewModelStoreOwner): LiveTvViewModel {
        val context = LocalContext.current.applicationContext
        return viewModel(owner) {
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
    }

    /** The clock of the device for now and next and the line «jetzt»; the zone may change while the page is open. */
    @Composable
    private fun liveClock(guideVm: LiveTvGuideViewModel): LiveTvClock {
        val clock by produceState(LiveTvClock(wallClock(), zone())) {
            while (true) {
                delay(TICK_MS)
                value = LiveTvClock(wallClock(), zone())
                guideVm.tick()
            }
        }
        return clock
    }

    @OptIn(UnstableApi::class)
    override fun NavGraphBuilder.register(app: TvScope) {
        val graph = app.graph
        val navigator = app.navigator
        // The page «Fernsehen» (E-M2, E-M17): the channels and the recordings in the frame of the
        // shell; opening it asks for no reception. Back leads where it came from (E-M18).
        composable<LiveTvRoute> { entry ->
            val owner = checkNotNull(LocalViewModelStoreOwner.current)
            val vm = liveTvViewModel(graph, owner)
            val guideVm = viewModel(key = GUIDE) { LiveTvGuideViewModel(guide(graph), wallClock, zone) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            val lastSeen by vm.lastSeen.collectAsStateWithLifecycle()
            val returned by vm.returned.collectAsStateWithLifecycle()
            // Every key in the guide changes its state: only the guide reads it, so the page below is not built again (M-2 of the review).
            val guideUi = guideVm.ui.collectAsStateWithLifecycle()
            val guideOpen by remember(guideUi) { derivedStateOf { guideUi.value.state != GuideState.Closed } }
            val clock = liveClock(guideVm)
            val server = graph.session.server
            val logo = remember(server) { { channel: LiveChannel -> liveLogoUrl(server, channel) } }
            val focus = rememberFocusMemory()
            var guideTick by remember { mutableIntStateOf(0) }
            val recordings = rememberTvRecordings(
                graph,
                owner,
                onChanged = {
                    vm.refreshMarks()
                    guideVm.refresh()
                },
                // A menu over the guide gives the focus back to the grid, else to the page.
                onClosed = { if (guideVm.ui.value.state != GuideState.Closed) guideTick++ else focus.restore() },
                navigator = navigator,
                now = wallClock,
            )
            FavoriteToasts(graph, vm)
            LifecycleEventEffect(Lifecycle.Event.ON_START) { vm.pageShown(true) }
            LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vm.pageShown(false) }
            val watch: (Long) -> Unit = remember(vm, navigator) {
                { id ->
                    vm.choose(id)
                    navigator.navigate(LiveTvPictureRoute)
                }
            }
            // The guide asked for by «Aufnahmen» (W-7 of the design review of 7c, M-1 of the review of
            // its correction round): once the channels are there, it opens at the channel watched
            // last, once per request.
            val guideRequest = remember(entry) { LiveTvGuideRequest(entry.savedStateHandle, entry.toRoute<LiveTvRoute>().guide) }
            val guideAsked by guideRequest.pending.collectAsStateWithLifecycle()
            val channelsReady = ui.list is ChannelList.Ready
            LaunchedEffect(guideAsked, channelsReady) {
                if (guideAsked && channelsReady && guideRequest.take()) guideVm.open(vm.ui.value.shown, vm.lastSeen.value, vm.ui.value.group)
            }
            val pageEvents = remember(vm, guideVm, navigator) {
                object : LiveTvPageEvents {
                    override fun onWatch(channelId: Long) = watch(channelId)

                    override fun onFavorite(channelId: Long) = vm.toggleFavorite(channelId)

                    override fun onGroup(choice: LiveTvGroup) = vm.chooseGroup(choice)

                    override fun onGuide(channelId: Long?) = guideVm.open(vm.ui.value.shown, channelId, vm.ui.value.group)

                    override fun onRetry() = vm.retry()

                    override fun onBack() {
                        navigator.back()
                    }
                }
            }
            // Under the open guide the page is gone for a screen reader (B-1 of the design review of 7c);
            // the guide keeps every arrow, so the focus does not reach the page either.
            val pageUnderGuide = guideOpen && ui.list is ChannelList.Ready
            Box(if (pageUnderGuide) Modifier.clearAndSetSemantics {} else Modifier) {
                LiveTvPage(
                    ui = ui,
                    lastSeen = lastSeen,
                    // Back from a picture closed below «Aufnahmen» while the guide opens (M-1): the line
                    // takes the focus once the guide is closed, not from under it.
                    returned = returned.takeUnless { guideAsked || guideOpen },
                    onReturned = vm::returnTaken,
                    clock = clock,
                    logo = logo,
                    focus = focus,
                    recordings = recordings,
                    onAllRecordings = navigator.opener(RecordingsRoute),
                    // Under the open guide the page asks for no focus (N-2 of the closing review of 7c).
                    active = !pageUnderGuide,
                    events = pageEvents,
                )
            }
            // The guide closed over the page: the focus goes back to the line it was opened from.
            LaunchedEffect(guideOpen) { if (!guideOpen) focus.restore() }
            if (ui.list is ChannelList.Ready && guideOpen) {
                val watchFromGuide: (Long) -> Unit = remember(guideVm, watch) {
                    { id ->
                        guideVm.close()
                        watch(id)
                    }
                }
                OpenGuide(
                    guideUi,
                    logo,
                    remember(vm, guideVm, watchFromGuide) { guideEvents(vm, guideVm, watchFromGuide) },
                    framed = true,
                    groups = remember(ui.list, ui.group) { ui.groups },
                    group = ui.group,
                ) {
                    // «Aufnahmen» leaves the guide closed behind it: back from there is the page at the line (H-8 of the review of 7c).
                    guideChoices(
                        graph,
                        guideVm,
                        recordings,
                        clock,
                        wallClock,
                        logo,
                        navigator.opener(RecordingsRoute)?.let { open -> { guideVm.close(); open() } },
                        guideTick,
                        { guideTick++ },
                        // «Aufnahme öffnen» leaves the guide closed behind it, as «Aufnahmen» (H-8).
                        recordings.openRecording?.let { open -> { id: String -> guideVm.close(); open(id) } },
                        watchFromGuide,
                    )
                }
            }
        }
        // «Aufnahmen» (concept 32, E-M15): the rows of the recordings in the frame of the shell.
        composable<RecordingsRoute> {
            val owner = checkNotNull(LocalViewModelStoreOwner.current)
            val focus = rememberFocusMemory()
            val recordings = rememberTvRecordings(graph, owner, onClosed = focus::restore, navigator = navigator)
            // «Programmführer» (W-7, M-1 of the review of the correction round): back to «Fernsehen»
            // in the stack, the picture above it closing, and the guide opens there, so the channel
            // chosen in it is the one that plays; without that page a new one with the guide, whose
            // Back closes the guide and then returns here.
            RecordingsPage(
                recordings,
                focus,
                onGuide = {
                    val page = navigator.entry(LiveTvRoute::class)
                    if (page == null) {
                        navigator.navigate(LiveTvRoute(guide = true))
                    } else {
                        LiveTvGuideRequest.ask(page.savedStateHandle)
                        navigator.backTo(page)
                    }
                },
            )
        }
        // The details of a recording and the page of a series (step C4).
        recordingPages(app)
        // The live picture (concept 31, 11.5; E-M17): full screen, above the page; it plays while it is open.
        composable<LiveTvPictureRoute> { entry ->
            val owner = remember(entry) { navigator.entry(LiveTvRoute::class) } ?: checkNotNull(LocalViewModelStoreOwner.current)
            val vm = liveTvViewModel(graph, owner)
            val guideVm = viewModel(owner, key = GUIDE) { LiveTvGuideViewModel(guide(graph), wallClock, zone) }
            val ui by vm.ui.collectAsStateWithLifecycle()
            // Every key in the guide changes its state: only the guide reads it, so the page below is not built again (M-2 of the review).
            val guideUi = guideVm.ui.collectAsStateWithLifecycle()
            val guideOpen by remember(guideUi) { derivedStateOf { guideUi.value.state != GuideState.Closed } }
            val clock = liveClock(guideVm)
            val server = graph.session.server
            val logo = remember(server) { { channel: LiveChannel -> liveLogoUrl(server, channel) } }
            FavoriteToasts(graph, vm)
            var guideTick by remember { mutableIntStateOf(0) }
            val recordings = rememberTvRecordings(
                graph,
                owner,
                onChanged = {
                    vm.refreshMarks()
                    guideVm.refresh()
                },
                onClosed = { guideTick++ },
                navigator = navigator,
                now = wallClock,
            )
            DisposableEffect(vm) {
                vm.openPicture()
                onDispose {
                    guideVm.close()
                    vm.closePicture()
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

                    override fun onGuide(channelId: Long?) = guideVm.open(vm.ui.value.shown, channelId, vm.ui.value.group)

                    override fun onListShown(shown: Boolean) = vm.listShown(shown)
                },
                surface = { (vm.player as? LiveTvEngine)?.let { LiveSurface(it) } },
                clock = clock,
                logo = logo,
                guideShown = guideOpen,
                guide = { onWatched ->
                    // A channel watched from the guide fills the screen, also when the guide came from the list.
                    val watch: (Long) -> Unit = remember(vm, guideVm, onWatched) {
                        { id ->
                            onWatched()
                            guideVm.close()
                            vm.play(id)
                        }
                    }
                    OpenGuide(
                        guideUi,
                        logo,
                        remember(vm, guideVm, watch) { guideEvents(vm, guideVm, watch) },
                        framed = false,
                        groups = remember(ui.list, ui.group) { ui.groups },
                        group = ui.group,
                    ) {
                        // «Aufnahme öffnen» closes the guide first, as on the page (H-7 of the review of C4 to C6).
                        guideChoices(
                            graph,
                            guideVm,
                            recordings,
                            clock,
                            wallClock,
                            logo,
                            navigator.opener(RecordingsRoute),
                            guideTick,
                            { guideTick++ },
                            recordings.openRecording?.let { open -> { id: String -> guideVm.close(); open(id) } },
                            watch,
                        )
                    }
                },
                recordings = pictureRecordings(graph, recordings, logo),
            )
        }
    }

    /**
     * «Aufnehmen» over the live picture (concept 32, 14.5, E-M20): the button in the head of the
     * channel list acts like the button of a line of the page; the record key records the programme
     * now or says why not (it is already recorded or planned). `null` without recordings (E-M9).
     */
    private fun pictureRecordings(graph: TvGraph, recordings: TvRecordings, logo: (LiveChannel) -> Any?): PictureRecordings? =
        if (!recordings.available) {
            null
        } else {
            PictureRecordings(
                action = { channel -> recordAction(channel, recordings, logo(channel)) },
                label = { channel -> recordLabel(channel, rowMark(channel.now)) },
                onRecordKey = { channel ->
                    val mark = rowMark(channel.now)
                    when {
                        mark?.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording -> graph.toasts.show(R.string.liveTv_recordings_choice_alreadyRecorded)
                        mark != null -> graph.toasts.show(R.string.liveTv_recordings_choice_alreadyPlanned)
                        else -> recordings.record(recordTarget(channel, logo(channel)))
                    }
                },
                overlayOpen = recordings.overlayOpen,
            )
        }

    /** The events of the guide; [watch] a channel chosen in it. Its group is the one of the channel list, also over the picture (E-M23). */
    private fun guideEvents(vm: LiveTvViewModel, guideVm: LiveTvGuideViewModel, watch: (Long) -> Unit) = object : LiveTvGuideEvents {
        override fun onMove(delta: Int) = guideVm.move(delta)

        override fun onStep(delta: Int, held: Boolean) = guideVm.step(delta, held)

        override fun onDay(day: LocalDate?) = guideVm.day(day)

        override fun onGroup(choice: LiveTvGroup) {
            val list = vm.ui.value.list as? ChannelList.Ready ?: return
            vm.chooseGroup(choice)
            guideVm.group(choice, choice.channelsIn(list))
        }

        override fun onJump(number: Int) = guideVm.jump(number)

        override fun onWatch(channelId: Long) = watch(channelId)

        override fun onClose() = guideVm.close()

        override fun onRetry() = guideVm.retry()
    }

    companion object {
        const val LIVE_TV = "livetv"

        /** Whether the active profile of a graph may watch TV, as `getSession` said in this epoch. */
        private val allowed = Collections.synchronizedMap(WeakHashMap<TvGraph, MutableState<Boolean>>())

        /** For the inbox (concept 32, 15): whether the profile of [graph] may watch TV; `false` until the server said so. */
        internal fun watches(graph: TvGraph): Boolean = allowed[graph]?.value == true

        /** After the libraries, before «Aufnahmen» and the radio (`AudioFeature.RADIO_ORDER` = 1000). */
        const val ORDER = 998

        const val RECORDINGS = "recordings"

        /** «Aufnahmen» right after «Fernsehen», directly before the radio. */
        const val RECORDINGS_ORDER = 999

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
 * The open guide with its [choices]. Two steps, so a key in it builds nothing else (M-2 of the review):
 * the state of the choice is read here, the one of the guide only in [GuideOf].
 */
@Composable
private fun OpenGuide(
    ui: State<LiveTvGuideUi>,
    logo: (LiveChannel) -> Any?,
    events: LiveTvGuideEvents,
    framed: Boolean,
    groups: List<LiveTvGroup>,
    group: LiveTvGroup,
    choices: @Composable () -> GuideChoices,
) = GuideOf(ui, logo, events, choices(), framed, groups, group)

@Composable
private fun GuideOf(ui: State<LiveTvGuideUi>, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents, choices: GuideChoices, framed: Boolean, groups: List<LiveTvGroup>, group: LiveTvGroup) =
    LiveTvGuide(ui.value, logo, events, choices, framed, groups, group)

/**
 * The choice of a cell of the guide and, with recordings, what they add (concept 32, 14.4, E-M9): the
 * key Record «Aufnehmen», «Aufnahmen» on top opens the page [onAll]. The choice is drawn here; [tick]
 * tells the guide to take the focus back, [bump] after the choice closed. What an order does is
 * decided by [now] at that moment; [clock] is what the guide shows.
 */
@Composable
private fun guideChoices(
    graph: TvGraph,
    guideVm: LiveTvGuideViewModel,
    recordings: TvRecordings,
    clock: LiveTvClock,
    now: () -> Instant,
    logo: (LiveChannel) -> Any?,
    onAll: (() -> Unit)?,
    tick: Int,
    bump: () -> Unit,
    onOpen: ((String) -> Unit)?,
    watch: (Long) -> Unit,
): GuideChoices {
    var choice by remember { mutableStateOf<GuideChoice?>(null) }
    // Where the focus goes with the next [tick]: into the grid, or after «Tag und Gruppe wählen» to the days.
    var toDays by remember { mutableStateOf(false) }
    choice?.let { open ->
        if (open.cell.kind == LiveGuideCellKind.Loading) {
            LaunchedEffect(Unit) {
                guideVm.ui.collect { ui -> choice = choice?.let { if (it.cell.kind == LiveGuideCellKind.Loading) it.follow(ui) else it } }
            }
        }
        val dismiss = {
            choice = null
            bump()
        }
        // Opened by OK held: the panel swallows that OK until it is let go (W-4 of the review of 7c).
        CompositionLocalProvider(LocalOpenedByHeldOk provides open.held) {
            GuideChoiceMenu(
                open,
                recordings.takeIf { it.available },
                now = clock.now,
                onWatch = watch,
                onRecord = {
                    // Over under the open choice: no menu follows, the guide takes the focus.
                    if (open.cell.recordable(now())) choice = null else dismiss()
                    guideRecordKey(recordings, open.row, open.cell, now(), logo, graph.toasts)
                },
                onDays = {
                    toDays = true
                    dismiss()
                },
                onDismiss = dismiss,
                onHandOff = { choice = null },
                onOpen = onOpen,
                onRetry = guideVm::retry,
            )
        }
    }
    return GuideChoices(
        onOpen = { row, cell, held ->
            toDays = false
            choice = GuideChoice(row, cell, lost = guideVm.ui.value.lostHere, held = held)
        },
        focusTick = tick,
        toDays = toDays,
        recordings = if (!recordings.available) {
            null
        } else {
            GuideRecordings(
                onRecordKey = { row, cell ->
                    toDays = false
                    guideRecordKey(recordings, row, cell, now(), logo, graph.toasts, lost = guideVm.ui.value.lostHere)
                },
                onAll = onAll,
            )
        },
    )
}

/** A star the server did not take: a toast (K31-F-52). */
@Composable
private fun FavoriteToasts(graph: TvGraph, vm: LiveTvViewModel) {
    LaunchedEffect(vm) {
        vm.messages.collect { message ->
            when (message) {
                is LiveTvMessage.FavoriteFailed -> graph.toasts.show(R.string.liveTv_favoriteFailed, message.name)
            }
        }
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
