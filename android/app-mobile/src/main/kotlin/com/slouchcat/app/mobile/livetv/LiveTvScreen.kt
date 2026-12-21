package com.slouchcat.app.mobile.livetv

import android.content.Context
import android.view.accessibility.AccessibilityManager
import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.zIndex
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.progressBarRangeInfo
import com.slouchcat.app.mobile.player.PlayPause
import com.slouchcat.app.mobile.player.PlayerFrame
import com.slouchcat.app.mobile.player.PlayerTitleStyle
import com.slouchcat.app.mobile.player.PlayerTopRow
import com.slouchcat.app.mobile.player.SeekRails
import com.slouchcat.app.mobile.player.SkipButton
import com.slouchcat.app.mobile.player.Tool
import com.slouchcat.app.mobile.player.TransportButton
import com.slouchcat.app.mobile.player.playerShade
import com.slouchcat.core.player.LiveGuideTimes
import java.time.Instant
import androidx.annotation.StringRes
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.player.Choice
import com.slouchcat.app.mobile.player.Choices
import com.slouchcat.app.mobile.player.languageName
import com.slouchcat.app.mobile.player.timecode
import com.slouchcat.core.design.Badge
import com.slouchcat.core.design.BadgeTone
import com.slouchcat.core.design.BarNavigation
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.EmptyState
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.TopBar
import com.slouchcat.core.design.SlouchcatDimens
import com.slouchcat.app.mobile.recordings.RecordingsSummary
import com.slouchcat.app.mobile.recordings.recordingsArea
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.player.LiveAudioTrack
import com.slouchcat.core.player.LiveNowNext
import com.slouchcat.core.player.LivePauseEnd
import com.slouchcat.core.player.LivePauseRefusal
import com.slouchcat.core.player.LiveTvController
import com.slouchcat.core.player.LiveTvError
import com.slouchcat.core.player.LiveTvState
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay
import kotlin.math.abs

/** What the live TV page asks of its feature. */
interface LiveTvEvents {
    /** «Nochmals». */
    fun onRetry()

    /** «Zurück»: from the picture back to the list alone (concept 32, E-M2), from the list out of «Fernsehen» (the request ends with the page). */
    fun onBack()

    /** A line of the list or a channel to watch along. */
    fun onPlay(channelId: Long)

    /** A vertical swipe or «Vorheriger/Nächster Sender»: [delta] channels on in the ring. */
    fun onStep(delta: Int)

    /** The group of the list. */
    fun onGroup(choice: LiveTvGroup)

    /** The star of a channel: on or off (K31-F-52). */
    fun onFavorite(channelId: Long)

    /** A sound track of the stream, by its place in [LiveTvUi.audio] (21.6). */
    fun onAudio(index: Int)

    /** «Pause» or «Fortsetzen»: pause, or play on behind live (12). */
    fun onPlayPause()

    /** «Zu Live»: back to the live edge. */
    fun onLive()

    /** The channel list came on the screen or went (hochkant it always stands below the picture). */
    fun onListShown(shown: Boolean)

    /** «Programmführer»: opens on the channel shown over the channels of the chosen group. */
    fun onGuide()
}

/** Test tags of the live TV page. */
object LiveTvKeys {
    const val PICTURE = "livetv-picture"
    const val OVERLAY = "livetv-overlay"
    const val PANEL = "livetv-panel"
    const val AREA_COLUMN = "livetv-area-column"
    const val PAUSE_STATE = "livetv-pause-state"
    const val NAME = "livetv-name"
    const val BAR = "livetv-bar"
    const val BAR_TV = "livetv-bar-tv"
    const val BAR_GUIDE = "livetv-bar-guide"
    const val BAR_RECORDINGS = "livetv-bar-recordings"

    /** «Aufnehmen» in the frame of the picture and «● Aufnahme» beside «LIVE» (concept 32, 14.5). */
    const val RECORD = "livetv-record"
    const val RECORDING_MARK = "livetv-recording-mark"
}

/**
 * «Fernsehen» on the phone (concept 31, 11.2 and 11.5; package 3). Hochkant the picture on top and
 * the channel list below it ([LiveTvChannelList]); quer (a phone turned, a tablet) the picture over
 * the whole screen, the list in a panel over it. On the picture a vertical swipe switches the
 * channel (up: the next one) and a tap shows or hides the frame with every button; nothing is
 * reachable by a gesture only. The frame is the video player's (decision of 15 December 2026,
 * variant A, [LiveFrame]): «Zurück», number, logo, name, «LIVE» and the programme now at the top,
 * «Vorheriger Sender», «Pause»/«Fortsetzen» and «Nächster Sender» in the middle, the course of the
 * programme, «Danach» and quer «Tonspur», «Senderliste» and «Programmführer» at the bottom; it
 * fades in and out as the video player's does. It shows at once on every change of channel and
 * stays [OVERLAY_MS] from the first picture (with a screen reader it stays). No transition between
 * channels: the old picture goes, the frame, the new picture. After a second without picture
 * «Sender wird geladen»; a message names what happened, with «Nochmals» where another attempt can
 * help. [surface] draws the player's picture.
 *
 * Pause (package 7, 12): «Pause» and «Fortsetzen» between the channel buttons; behind live the top
 * row shows the lag («0:12 hinter Live») instead of «LIVE», the bar a mark at the live edge, and
 * «Zu Live» stands where the video player has its skip button. Above the bar the frame also says
 * «Pausiert», «Pause-Speicher voll», why the server refused a pause, that the source was
 * interrupted, «Weiter geht es live» once the kept part played, or that the pause was lost (12.2).
 * While paused the frame stays; it shows at once on every change of the pause.
 */
@Composable
fun LiveTvScreen(
    ui: LiveTvUi,
    events: LiveTvEvents,
    surface: @Composable () -> Unit,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    guide: LiveTvGuideUi,
    guideEvents: LiveTvGuideEvents,
    screenReader: Boolean = touchExploration(),
    recordings: LiveTvRecordings? = null,
    guideBar: ((LiveTvTarget) -> Unit)? = null,
) {
    val c = SlouchcatTheme.colors
    if (ui.list !is ChannelList.Ready) {
        StatePage(ui.list, events)
        return
    }
    // The one place that hides recordings while the profile has none (L-2, H-h of the review of 7b).
    val shownRecordings = recordings?.takeIf { it.available }
    val groups = remember(ui.list, ui.group) { ui.groups }
    if (!ui.watching) {
        // The guide as the target «Programm» ([guideBar]) stands alone with its own bar.
        if (guideBar != null && guide.state != GuideState.Closed) {
            LiveTvGuide(guide, logo, guideEvents, shownRecordings, bar = guideBar, groups = groups, group = ui.group)
            return
        }
        ListPage(ui, events, clock, logo, shownRecordings)
        if (guide.state != GuideState.Closed) LiveTvGuide(guide, logo, guideEvents, shownRecordings, groups = groups, group = ui.group)
        return
    }
    var listOpen by rememberSaveable { mutableStateOf(false) }
    var audioOpen by rememberSaveable { mutableStateOf(false) }
    // «Diesen Sender schauen» in the guide watches the channel over the whole picture, also when the guide came from the panel.
    val inGuide = remember(guideEvents) {
        object : LiveTvGuideEvents by guideEvents {
            override fun onWatch(channelId: Long) {
                listOpen = false
                guideEvents.onWatch(channelId)
            }
        }
    }
    BoxWithConstraints(Modifier.fillMaxSize().background(c.bg)) {
        val full = maxWidth > maxHeight
        val width = maxWidth
        if (full) {
            Picture(ui, events, surface, clock, logo, full = true, listOpen, screenReader, onList = { listOpen = true }, onAudio = { audioOpen = true }, Modifier.fillMaxSize(), recordings = shownRecordings)
            if (listOpen) ListPanel(ui, events, clock, logo, onClose = { listOpen = false }, Modifier.width(minOf(PANEL_WIDTH, maxWidth * 0.6f)), marks = shownRecordings != null)
        } else {
            // E-M14: the picture over the list, the bar of «Fernsehen» stays.
            LiveTvBarFrame(LiveTvTarget.Channels, shownRecordings?.onAll != null, onSelect = { target -> barSelect(target, events, shownRecordings) }) {
                Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))) {
                    // At least 16:9; a message at a large font makes it taller instead of cutting it.
                    Picture(ui, events, surface, clock, logo, full = false, listOpen = false, screenReader, onList = {}, onAudio = { audioOpen = true }, Modifier.fillMaxWidth().heightIn(min = width / PICTURE_RATIO), minHeight = width / PICTURE_RATIO, recordings = shownRecordings)
                    RecordingList(ui, events, clock, logo, shownRecordings, Modifier.weight(1f))
                }
            }
        }
        BackHandler(enabled = full && listOpen) { listOpen = false }
        // Back on the picture closes it; the list stays (E-M2). A second Back leaves «Fernsehen».
        BackHandler(enabled = !(full && listOpen)) { events.onBack() }
        LaunchedEffect(full, listOpen) { events.onListShown(!full || listOpen) }
        // Over everything; its Back leads to where it was opened (the picture or the panel).
        if (guide.state != GuideState.Closed) LiveTvGuide(guide, logo, inGuide, shownRecordings, groups = groups, group = ui.group)
    }
    if (audioOpen) AudioSheet(ui.audio, events, onClose = { audioOpen = false })
}

/**
 * «Tonspur» (21.6): the sound tracks of the stream in the player's sheet, the one that plays
 * marked. A choice closes the sheet; «Schliessen», Back and a tap outside as well.
 */
@Composable
private fun AudioSheet(tracks: List<LiveAudioTrack>, events: LiveTvEvents, onClose: () -> Unit) {
    val title = stringResource(R.string.liveTv_audioTrack)
    val names = audioNames(tracks)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        Choices {
            tracks.forEachIndexed { n, track ->
                Choice(names[n], null, track.selected) {
                    events.onAudio(n)
                    onClose()
                }
            }
        }
        SheetActions {
            SlouchcatButton(stringResource(R.string.common_close), onClick = onClose, kind = ButtonKind.Ghost, block = true, modifier = Modifier.weight(1f))
        }
    }
    // A new request without a choice (the stream ended): nothing left to choose.
    LaunchedEffect(tracks.size) { if (tracks.size < 2) onClose() }
}

/**
 * The names of the sound tracks, as on the TV: the language where the stream names it, else its
 * title, else «Tonspur 2»; two tracks of one name get their number as well.
 */
@Composable
private fun audioNames(tracks: List<LiveAudioTrack>): List<String> {
    val numbered = tracks.indices.map { stringResource(R.string.liveTv_audioTrackNumber, (it + 1).toString()) }
    val names = tracks.mapIndexed { n, track -> languageName(track.language) ?: track.label?.takeIf { it.isNotBlank() } ?: numbered[n] }
    val separator = stringResource(R.string.format_separator)
    return names.mapIndexed { n, name -> if (name != numbered[n] && names.count { it == name } > 1) name + separator + numbered[n] else name }
}

/**
 * «Fernsehen» without a picture (concept 32, E-M2): the title with «Programmführer», the channel
 * list with the channel watched last marked, nothing plays until a line is tapped; with recordings
 * the short line above the list and the area below it (E-M13). The bar of «Fernsehen» in the place
 * of the app's bar (E-M12: a side column from 700 dp). Back leaves.
 */
@Composable
private fun ListPage(ui: LiveTvUi, events: LiveTvEvents, clock: LiveTvClock, logo: (LiveChannel) -> Any?, recordings: LiveTvRecordings?) {
    val c = SlouchcatTheme.colors
    LiveTvBarFrame(LiveTvTarget.Channels, recordings?.onAll != null, onSelect = { target -> barSelect(target, events, recordings) }, Modifier.background(c.bg)) {
        Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))) {
            TopBar(stringResource(R.string.liveTv_title), navigation = BarNavigation.Back, navigationLabel = stringResource(R.string.common_back), onNavigation = events::onBack) {
                SlouchcatIconButton(SlouchcatIcon.Grid, stringResource(R.string.liveTv_guide), events::onGuide)
            }
            RecordingList(ui, events, clock, logo, recordings, Modifier.weight(1f))
        }
    }
    // The list is on the screen: now and next follow the programme boundaries (11.1).
    LaunchedEffect(Unit) { events.onListShown(true) }
}

/**
 * The channel list, with recordings the short line, the button «Aufnehmen» of each line and the
 * area below; from 700 dp of its own width (beside the side column of the bar, not the window) the
 * area beside the list in a column of its own and no short line (W5 and K-1 of the design reviews
 * of 7b, E-M12 variant a).
 */
@Composable
private fun RecordingList(ui: LiveTvUi, events: LiveTvEvents, clock: LiveTvClock, logo: (LiveChannel) -> Any?, recordings: LiveTvRecordings?, modifier: Modifier) {
    if (recordings == null) {
        LiveTvChannelList(ui, events, clock, logo, modifier)
        return
    }
    BoxWithConstraints(modifier.fillMaxWidth()) {
        RecordingColumns(ui, events, clock, logo, recordings, twoColumns = areaBesideList(maxWidth))
    }
}

/** Whether the area stands beside the channel list: from 700 dp of content width (K-1 of the design review of 7b). */
internal fun areaBesideList(contentWidth: Dp): Boolean = contentWidth >= SlouchcatDimens.WIDE

@Composable
private fun RecordingColumns(ui: LiveTvUi, events: LiveTvEvents, clock: LiveTvClock, logo: (LiveChannel) -> Any?, recordings: LiveTvRecordings, twoColumns: Boolean) {
    val modifier = Modifier.fillMaxSize()
    if (twoColumns) {
        Row(modifier) {
            LiveTvChannelList(
                ui,
                events,
                clock,
                logo,
                Modifier.weight(1f).fillMaxHeight(),
                rowAction = { channel -> RecordButton(channel, canOpen = recordings.onAll != null, recordings.onRecord) },
            )
            LazyColumn(Modifier.weight(1f).fillMaxHeight().testTag(LiveTvKeys.AREA_COLUMN), contentPadding = PaddingValues(bottom = 24.dp)) {
                recordingsArea(recordings.state, recordings.images, recordings.events, recordings.onAll, recordings.onSheet, recordings.onRetry)
            }
        }
        return
    }
    LiveTvChannelList(
        ui,
        events,
        clock,
        logo,
        modifier,
        summary = { toArea -> RecordingsSummary(recordings.state, onShow = toArea) },
        area = { recordingsArea(recordings.state, recordings.images, recordings.events, recordings.onAll, recordings.onSheet, recordings.onRetry) },
        rowAction = { channel -> RecordButton(channel, canOpen = recordings.onAll != null, recordings.onRecord) },
    )
}

/** A target of the bar of «Fernsehen»: «Programm» opens the guide, «Aufnahmen» the page of the recordings. */
private fun barSelect(target: LiveTvTarget, events: LiveTvEvents, recordings: LiveTvRecordings?) {
    when (target) {
        LiveTvTarget.Channels -> Unit
        LiveTvTarget.Programme -> events.onGuide()
        LiveTvTarget.Recordings -> recordings?.onAll?.invoke(RecordingsTab.Library) ?: Unit
    }
}

/** The page while the list loads or when there is nothing to watch: the bar with «Zurück» and what happened. */
@Composable
private fun StatePage(list: ChannelList, events: LiveTvEvents) {
    val c = SlouchcatTheme.colors
    Column(Modifier.fillMaxSize().background(c.bg).windowInsetsPadding(WindowInsets.safeDrawing)) {
        TopBar(stringResource(R.string.liveTv_title), navigation = BarNavigation.Back, navigationLabel = stringResource(R.string.common_back), onNavigation = events::onBack)
        Column(
            Modifier.fillMaxWidth().weight(1f).verticalScroll(rememberScrollState()),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            when (list) {
                ChannelList.Loading -> {
                    // «Sender wird geladen» after the same second as a picture that does not come.
                    var hint by remember { mutableStateOf(false) }
                    LaunchedEffect(Unit) {
                        delay(LiveTvController.LOADING_HINT_MS)
                        hint = true
                    }
                    if (hint) Busy()
                }
                ChannelList.NoChannel -> EmptyState(stringResource(R.string.liveTv_noChannelHere), icon = SlouchcatIcon.Tv)
                ChannelList.NotAllowed -> EmptyState(stringResource(R.string.liveTv_notAllowed), icon = SlouchcatIcon.Tv)
                ChannelList.Failed -> {
                    EmptyState(stringResource(R.string.liveTv_disturbed), icon = SlouchcatIcon.Tv)
                    SlouchcatButton(stringResource(R.string.liveTv_retry), onClick = events::onRetry, kind = ButtonKind.Secondary, leadingIcon = SlouchcatIcon.Refresh)
                }
                is ChannelList.Ready -> Unit
            }
        }
    }
}

/** The spinner with «Sender wird geladen». */
@Composable
private fun Busy(modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Column(modifier, horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
        CircularProgressIndicator(Modifier.size(36.dp), color = c.tx, strokeWidth = 3.dp)
        Text(stringResource(R.string.liveTv_loading), style = SlouchcatType.body, color = c.tx)
    }
}

/**
 * The picture with its gestures, the frame and a message. [full]: over the whole screen;
 * [listOpen]: the panel of the list stands over it (quer), and the frame steps back.
 */
@Composable
private fun Picture(
    ui: LiveTvUi,
    events: LiveTvEvents,
    surface: @Composable () -> Unit,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    full: Boolean,
    listOpen: Boolean,
    screenReader: Boolean,
    onList: () -> Unit,
    onAudio: () -> Unit,
    modifier: Modifier,
    minHeight: Dp = 0.dp,
    recordings: LiveTvRecordings? = null,
) {
    val c = SlouchcatTheme.colors
    val notice = message(ui)
    val channel = ui.channel
    val playing = ui.live.playing
    val zaps = notice?.zaps != false
    val current by rememberUpdatedState(events)
    var overlay by remember { mutableStateOf(true) }
    var wake by remember { mutableIntStateOf(0) }
    // At once on every change (also of the pause); from the picture on it stays OVERLAY_MS, while paused it stays.
    LaunchedEffect(ui.zap.changes, ui.live.paused, ui.live.pauseEnd, ui.live.refused, ui.live.backToLive, ui.live.pauseLost) { overlay = true }
    LaunchedEffect(overlay, wake, playing, screenReader) {
        if (!overlay || !playing || screenReader) return@LaunchedEffect
        delay(OVERLAY_MS)
        overlay = false
    }
    val toggle = {
        overlay = !overlay
        wake++
    }
    val threshold = with(androidx.compose.ui.platform.LocalDensity.current) { SWIPE_DP.toPx() }
    val name = channel?.name ?: stringResource(R.string.liveTv_title)
    // Quer the frame steps back while the panel of the list is open (decision of 15 December 2026).
    val shown = overlay && !(full && listOpen)
    val loading = notice == null && ui.live.loading && !playing
    Box(modifier.background(c.bg)) {
        if (notice == null && channel != null) Box(Modifier.matchParentSize()) { surface() }
        Box(
            Modifier
                .matchParentSize()
                // Hochkant the hidden frame stays in place (it holds the height); the picture lies over it then.
                .zIndex(if (shown) 0f else 1f)
                .testTag(LiveTvKeys.PICTURE)
                .semantics {
                    contentDescription = name
                    onClick {
                        toggle()
                        true
                    }
                }
                .pointerInput(Unit) { detectTapGestures(onTap = { toggle() }) }
                .pointerInput(zaps, threshold) {
                    if (!zaps) return@pointerInput
                    var moved = 0f
                    detectVerticalDragGestures(
                        onDragStart = { moved = 0f },
                        onDragCancel = { moved = 0f },
                        // Up is the next channel (like Up on the remote), down the previous one.
                        onDragEnd = { if (abs(moved) >= threshold) current.onStep(if (moved < 0) 1 else -1) },
                    ) { change, amount ->
                        change.consume()
                        moved += amount
                    }
                },
        )
        // With the frame the spinner stands in its middle row and the words at its bottom.
        if (loading && !shown) Busy(Modifier.align(Alignment.Center))
        if (notice != null) {
            Message(notice, ui, events, full)
            MessageFrame(ui, events, logo, full, zaps, onList, Modifier.matchParentSize())
        } else if (full) {
            // The video player's fade.
            AnimatedVisibility(visible = shown, enter = fadeIn(), exit = fadeOut(), modifier = Modifier.fillMaxSize()) {
                LiveFrame(ui, events, clock, logo, full = true, loading, onList, onAudio, minHeight, shown, recordings = recordings)
            }
        } else {
            // Hochkant the frame sets the height of the picture area (at least 16:9), so its rows never
            // cover the buttons of the middle. It stays laid out while hidden and only fades (the video
            // player's fade spec): showing and hiding it never moves the picture or the list below.
            val alpha by animateFloatAsState(if (shown) 1f else 0f, spring(stiffness = Spring.StiffnessMediumLow), label = "")
            LiveFrame(ui, events, clock, logo, full = false, loading, onList, onAudio, minHeight, shown, Modifier.alpha(alpha), recordings)
        }
    }
}

/**
 * The frame over the picture in the places of the video player's (variant A of the decision of
 * 15 December 2026): top «Zurück», number, logo, name, «LIVE» or the lag and below them the
 * programme now; hochkant «Tonspur» (two tracks or more) and «Programmführer» at the end of the
 * top row. In the middle the previous channel, «Pause»/«Fortsetzen» and the next channel in the
 * shapes of the jumps and of play. At the bottom the state of the pause with «Zu Live» where the
 * video player has its skip button, the course of the programme with its start, its end and a mark
 * at the live edge (not draggable), «Danach», and quer the tools «Tonspur», «Senderliste» and
 * «Programmführer». [shown]: `false` while it fades out; a screen reader finds nothing in it then.
 */
@Composable
private fun LiveFrame(
    ui: LiveTvUi,
    events: LiveTvEvents,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    full: Boolean,
    loading: Boolean,
    onList: () -> Unit,
    onAudio: () -> Unit,
    minHeight: Dp,
    shown: Boolean,
    modifier: Modifier = Modifier,
    recordings: LiveTvRecordings? = null,
) {
    val info = ui.channel?.let { LiveNowNext.of(it, clock.now) }
    val channel = ui.channel
    val tag = modifier.then(if (shown) Modifier.testTag(LiveTvKeys.OVERLAY) else Modifier.clearAndSetSemantics {})
    if (full) {
        PlayerFrame(
            top = { LiveTopRow(ui, events, logo, info, chipBelow = false, marks = recordings != null) },
            bottom = {
                LiveBottom(ui, events, info, clock, full = true, loading, onList, onAudio) {
                    if (recordings != null && channel != null) RecordAction(channel, recordings, tool = true)
                }
            },
            modifier = tag,
        ) { Centre(ui, events, loading) }
    } else {
        Column(
            tag.fillMaxWidth().heightIn(min = minHeight).background(playerShade()),
            verticalArrangement = Arrangement.SpaceBetween,
        ) {
            LiveTopRow(ui, events, logo, info, chipBelow = true, marks = recordings != null) {
                if (ui.audio.size > 1) SlouchcatIconButton(SlouchcatIcon.Audio, stringResource(R.string.liveTv_audioTrack), onAudio)
                SlouchcatIconButton(SlouchcatIcon.Grid, stringResource(R.string.liveTv_guide), events::onGuide)
                if (recordings != null && channel != null) RecordAction(channel, recordings, tool = false)
            }
            Row(
                Modifier.align(Alignment.CenterHorizontally).padding(vertical = CENTER_PAD),
                horizontalArrangement = Arrangement.spacedBy(CENTER_GAP_TALL),
                verticalAlignment = Alignment.CenterVertically,
            ) { Centre(ui, events, loading) }
            LiveBottom(ui, events, info, clock, full = false, loading, onList, onAudio)
        }
    }
}

/**
 * The top row (the video player's): «Zurück», the logo over the height of both lines, then number,
 * name, «LIVE» or the lag; below them «Jetzt · …», or «Keine Programmdaten» where the server has none. [info]: `null` over a message
 * (no programme line there). [chipBelow]: «LIVE» or the lag opens the second line instead of
 * following the name, so a narrow screen (hochkant) keeps the name readable; the programme line
 * then follows it, or goes below it where both do not fit.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun LiveTopRow(ui: LiveTvUi, events: LiveTvEvents, logo: (LiveChannel) -> Any?, info: LiveNowNext?, chipBelow: Boolean, marks: Boolean = false, actions: @Composable RowScope.() -> Unit = {}) {
    val c = SlouchcatTheme.colors
    val channel = ui.channel
    val live = ui.live
    // 11.5: «LIVE» or the lag; beside it «● Aufnahme» while the account records the programme now (B5).
    val word: (@Composable () -> Unit)? = when {
        info != null && live.behind -> { { Badge(stringResource(R.string.liveTv_behindLive, timecode(live.behindMs))) } }
        live.playing -> { { Badge(stringResource(R.string.liveTv_live), tone = BadgeTone.Accent) } }
        else -> null
    }
    // «● Aufnahme» only while the profile has recordings (H-15 of the review of 7b).
    val recording = marks && channel?.now?.recording?.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording
    val chip: (@Composable () -> Unit)? = if (!recording) {
        word
    } else {
        {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                word?.invoke()
                RecordingLiveMark(channel)
            }
        }
    }
    PlayerTopRow(stringResource(R.string.common_back), events::onBack, actions = actions) {
        // The logo stands before the two lines and spans both (owner, 16 December 2026); without one the lines start there.
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (channel != null) LiveLogo(logo(channel), LOGO_HEIGHT, maxWidth = LOGO_MAX_WIDTH)
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (channel != null) {
                        Text(channel.number.toString(), style = PlayerTitleStyle, color = c.tx2, maxLines = 1)
                        Text(
                            channel.name,
                            style = PlayerTitleStyle,
                            color = c.tx,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false).testTag(LiveTvKeys.NAME).semantics { heading() },
                        )
                    }
                    if (!chipBelow) chip?.invoke()
                }
                val now = info?.now?.let { stringResource(R.string.liveTv_now) + stringResource(R.string.format_separator) + it.title }
                val caption = now ?: if (info?.empty == true) stringResource(R.string.liveTv_noGuide) else null
                val below = if (chipBelow) chip else null
                if (below != null || caption != null) {
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        if (below != null) Box(Modifier.align(Alignment.CenterVertically)) { below() }
                        caption?.let { Text(it, style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.align(Alignment.CenterVertically)) }
                    }
                }
            }
        }
    }
}

/**
 * The middle row: the previous channel, «Pause»/«Fortsetzen» (only over a picture that plays, is
 * paused or that the system silenced; while it loads the spinner stands there), the next channel.
 */
@Composable
private fun Centre(ui: LiveTvUi, events: LiveTvEvents, loading: Boolean) {
    val live = ui.live
    val standing = live.paused || live.silenced
    TransportButton(SlouchcatIcon.Prev, stringResource(R.string.liveTv_previousChannel), { events.onStep(-1) })
    when {
        live.playing || standing -> PlayPause(
            playing = !standing,
            onClick = events::onPlayPause,
            label = stringResource(if (standing) R.string.liveTv_resume else R.string.liveTv_pause),
        )
        // A fixed slot: the words go to the bottom of the frame, so the channel buttons keep their size at any font.
        loading -> Box(Modifier.size(PLAY_SIZE), contentAlignment = Alignment.Center) {
            CircularProgressIndicator(Modifier.size(36.dp), color = SlouchcatTheme.colors.tx, strokeWidth = 3.dp)
        }
        // Keeps the channel buttons where they stand.
        else -> Spacer(Modifier.size(PLAY_SIZE))
    }
    TransportButton(SlouchcatIcon.Next, stringResource(R.string.liveTv_nextChannel), { events.onStep(1) })
}

/**
 * The bottom of the frame (the video player's BottomBar): the state of the pause with «Zu Live»,
 * the course of the programme between its start and its end, «Danach», quer the tools.
 */
@Composable
private fun LiveBottom(ui: LiveTvUi, events: LiveTvEvents, info: LiveNowNext?, clock: LiveTvClock, full: Boolean, loading: Boolean, onList: () -> Unit, onAudio: () -> Unit, more: @Composable () -> Unit = {}) {
    val c = SlouchcatTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val separator = stringResource(R.string.format_separator)
    fun time(at: Instant) = LiveGuideTimes.time(at, clock.zone, locale)
    Column(Modifier.fillMaxWidth().padding(start = 20.dp, end = 20.dp, bottom = 10.dp)) {
        if (loading) Text(stringResource(R.string.liveTv_loading), style = SlouchcatType.body, color = c.tx)
        PauseRow(ui.live, events)
        info?.now?.let { now ->
            val start = now.start.toInstant()
            val end = now.end.toInstant()
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                Text(time(start), style = SlouchcatType.label, color = c.tx2, modifier = Modifier.widthIn(min = TIME_WIDTH))
                ProgrammeBar(now.title, start, end, clock.now, ui.live, Modifier.weight(1f))
                Text(time(end), style = SlouchcatType.label, color = c.tx2, textAlign = TextAlign.End, modifier = Modifier.widthIn(min = TIME_WIDTH))
            }
        }
        info?.next?.let { next ->
            Text(
                stringResource(R.string.liveTv_next) + separator + time(next.start.toInstant()) + separator + next.title,
                style = SlouchcatType.caption,
                color = c.tx2,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (full) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                // 21.6: the sound tracks only when the stream carries more than one.
                if (ui.audio.size > 1) Tool(SlouchcatIcon.Audio, stringResource(R.string.liveTv_audioTrack), on = false, onClick = onAudio)
                Tool(SlouchcatIcon.List, stringResource(R.string.liveTv_channelList), on = false, onClick = onList)
                Tool(SlouchcatIcon.Grid, stringResource(R.string.liveTv_guide), on = false, onClick = events::onGuide)
                more()
            }
        }
    }
}

/**
 * The course of the programme now where the video player has its seek bar, not draggable: the
 * accent up to the picture shown, behind live the lighter part up to the live edge with a mark.
 * A progress bar for a screen reader, without an action.
 */
@Composable
private fun ProgrammeBar(title: String, start: Instant, end: Instant, now: Instant, live: LiveTvState, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val edge = LiveNowNext.progress(start, end, now)
    val at = if (live.behind) LiveNowNext.progress(start, end, now.minusMillis(live.behindMs)) else edge
    val label = stringResource(R.string.liveTv_progress, title)
    BoxWithConstraints(
        modifier
            .height(BAR_HEIGHT)
            .testTag(LiveTvProgrammeKeys.PROGRESS)
            .semantics {
                contentDescription = label
                progressBarRangeInfo = ProgressBarRangeInfo(at, 0f..1f)
            },
        contentAlignment = Alignment.CenterStart,
    ) {
        SeekRails(played = at, buffered = edge)
        if (at < edge) {
            Box(Modifier.offset(x = maxWidth * edge - EDGE_WIDTH / 2).width(EDGE_WIDTH).height(EDGE_HEIGHT).clip(RoundedCornerShape(1.dp)).background(c.tx))
        }
    }
}

/**
 * The state of the pause (12.2) at the top of the bottom: «Pausiert», «Pause-Speicher voll», the
 * hint of the pause (a refusal of the server, the source interrupted, the stored part played, the
 * pause lost) and, behind live, «Zu Live» at its end. Nothing at the live edge without a hint.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PauseRow(live: LiveTvState, events: LiveTvEvents) {
    val c = SlouchcatTheme.colors
    val full = live.pauseEnd == LivePauseEnd.Full
    val hint = pauseHint(live)?.let { stringResource(it) }
    if (!live.paused && !full && hint == null && !live.behind) return
    Row(
        Modifier.fillMaxWidth().padding(bottom = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Column(Modifier.weight(1f).testTag(LiveTvKeys.PAUSE_STATE), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (live.paused || full) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (live.paused) Badge(stringResource(R.string.liveTv_paused), icon = SlouchcatIcon.Pause)
                    if (full) Badge(stringResource(R.string.liveTv_pauseBufferFull), icon = SlouchcatIcon.Alert)
                }
            }
            hint?.let { Text(it, style = SlouchcatType.bodySmall, color = c.tx) }
        }
        if (live.behind) SkipButton(stringResource(R.string.liveTv_toLive), events::onLive)
    }
}

/**
 * The sentence about the pause (12.2): why the server refused it, that the source was interrupted,
 * that the stored part played or that the pause was lost; `null`: none.
 */
private fun pauseHint(live: LiveTvState): Int? = live.refused?.let(::refusalText) ?: when {
    live.backToLive -> R.string.liveTv_pauseToLive
    live.pauseLost -> R.string.liveTv_pauseExpired
    live.pauseEnd == LivePauseEnd.Source -> R.string.liveTv_pauseSourceLost
    else -> null
}

private fun refusalText(reason: LivePauseRefusal): Int = when (reason) {
    LivePauseRefusal.Off -> R.string.liveTv_pauseRefused_off
    LivePauseRefusal.Full -> R.string.liveTv_pauseRefused_full
    LivePauseRefusal.Unusable -> R.string.liveTv_pauseRefused_unusable
    LivePauseRefusal.Limit -> R.string.liveTv_pauseRefused_limit
}

/**
 * Over a message, which has no picture and no shade: the top row with «Programmführer» and quer
 * «Senderliste» as icons, the channel buttons at the sides where the message keeps clear of them
 * (not where the message holds for every channel).
 */
@Composable
private fun MessageFrame(ui: LiveTvUi, events: LiveTvEvents, logo: (LiveChannel) -> Any?, full: Boolean, zaps: Boolean, onList: () -> Unit, modifier: Modifier) {
    val insets = if (full) Modifier.windowInsetsPadding(WindowInsets.safeDrawing) else Modifier
    Column(modifier.then(insets).testTag(LiveTvKeys.OVERLAY), verticalArrangement = Arrangement.SpaceBetween) {
        LiveTopRow(ui, events, logo, info = null, chipBelow = !full) {
            SlouchcatIconButton(SlouchcatIcon.Grid, stringResource(R.string.liveTv_guide), events::onGuide)
            if (full) SlouchcatIconButton(SlouchcatIcon.List, stringResource(R.string.liveTv_channelList), onList)
        }
        Box(Modifier.fillMaxWidth().padding(horizontal = 8.dp)) {
            if (zaps) {
                TransportButton(SlouchcatIcon.Prev, stringResource(R.string.liveTv_previousChannel), { events.onStep(-1) }, Modifier.align(Alignment.CenterStart))
                TransportButton(SlouchcatIcon.Next, stringResource(R.string.liveTv_nextChannel), { events.onStep(1) }, Modifier.align(Alignment.CenterEnd))
            }
        }
        Spacer(Modifier)
    }
}

/** The channel list quer: a panel over the picture, closed by «Schliessen», Back or a chosen channel. */
@Composable
private fun ListPanel(ui: LiveTvUi, events: LiveTvEvents, clock: LiveTvClock, logo: (LiveChannel) -> Any?, onClose: () -> Unit, modifier: Modifier, marks: Boolean = false) {
    val c = SlouchcatTheme.colors
    val title = stringResource(R.string.liveTv_channelList)
    Column(
        modifier
            .fillMaxHeight()
            .background(c.elev)
            .border(BorderStroke(1.dp, c.line))
            .windowInsetsPadding(WindowInsets.safeDrawing)
            .testTag(LiveTvKeys.PANEL)
            .semantics { paneTitle = title },
    ) {
        TopBar(title, navigation = BarNavigation.None, actions = {
            SlouchcatIconButton(SlouchcatIcon.Grid, stringResource(R.string.liveTv_guide), onClick = events::onGuide)
            SlouchcatIconButton(SlouchcatIcon.Close, stringResource(R.string.common_close), onClick = onClose)
        })
        LiveTvChannelList(ui, events, clock, logo, Modifier.weight(1f), onChosen = onClose, marks = marks)
    }
}

/**
 * A message over the picture: what happened and «Nochmals» where another attempt can help.
 * [watchAlong]: busy slots with the channels that run without a new slot, each a button (11.5).
 * [zaps]: the swipes and the buttons go on to another channel; not where the message holds for
 * every channel (a limit, the test mode).
 */
private data class Notice(
    @StringRes val title: Int,
    @StringRes val body: Int? = null,
    val retry: Boolean,
    val zaps: Boolean = true,
    val watchAlong: Boolean = false,
)

private fun message(ui: LiveTvUi): Notice? = when (val error = ui.live.error) {
    null -> null
    LiveTvError.Disturbed -> Notice(R.string.liveTv_disturbed, retry = error.offersRetry)
    LiveTvError.NoSignal -> Notice(R.string.liveTv_noSignal, retry = error.offersRetry)
    LiveTvError.NotPlayable -> Notice(R.string.liveTv_notPlayable, retry = error.offersRetry)
    LiveTvError.SlotsBusy -> if (ui.running.isEmpty()) {
        Notice(R.string.liveTv_slotsBusy, retry = error.offersRetry)
    } else {
        Notice(R.string.liveTv_slotsBusyWatch, retry = error.offersRetry, watchAlong = true)
    }
    LiveTvError.ConversionsBusy -> Notice(R.string.liveTv_conversionsBusy, retry = error.offersRetry)
    // The test mode opens no reception (rule 13): the app's own text for it.
    LiveTvError.Sandbox -> Notice(R.string.errors_code_sandbox, retry = false, zaps = false)
    LiveTvError.NotAllowed -> Notice(R.string.liveTv_notAllowed, retry = false)
    LiveTvError.WatchLimit -> Notice(R.string.player_watchLimit_title, R.string.player_watchLimit_bodyUnknown, retry = false, zaps = false)
    LiveTvError.StreamLimit -> Notice(R.string.player_streamLimit_title, R.string.player_streamLimit_bodyUnknown, retry = false, zaps = false)
    // The app returns to the sign-in or asks for an update (session events): nothing to offer here.
    LiveTvError.SignedOut, LiveTvError.AppTooOld -> Notice(R.string.liveTv_disturbed, retry = false, zaps = false)
}

/**
 * The message, clear of the top row and the side buttons. Hochkant it sets the height of the
 * picture area (at least 16:9); quer a long text at a large font scrolls.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Message(notice: Notice, ui: LiveTvUi, events: LiveTvEvents, full: Boolean) {
    val c = SlouchcatTheme.colors
    Column(
        (if (full) Modifier.fillMaxSize().verticalScroll(rememberScrollState()) else Modifier.fillMaxWidth())
            .padding(start = SIDE_GAP, end = SIDE_GAP, top = TOP_GAP, bottom = 16.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
    ) {
        Text(stringResource(notice.title), style = SlouchcatType.strong, color = c.tx, textAlign = TextAlign.Center, modifier = Modifier.semantics { heading() })
        notice.body?.let { Text(stringResource(it), style = SlouchcatType.bodySmall, color = c.tx2, textAlign = TextAlign.Center) }
        if (notice.watchAlong) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ui.running.forEach { channel ->
                    SlouchcatButton(channel.name, onClick = { events.onPlay(channel.id) }, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Tv)
                }
            }
        }
        if (notice.retry) {
            SlouchcatButton(stringResource(R.string.liveTv_retry), onClick = events::onRetry, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Refresh)
        }
    }
}

/**
 * Whether TalkBack (or another screen reader) explores by touch: then the overlay never hides.
 * It follows the changes: TalkBack switched on while the screen shows holds the overlay as well.
 */
@Composable
private fun touchExploration(): Boolean {
    val manager = LocalContext.current.getSystemService(Context.ACCESSIBILITY_SERVICE) as? AccessibilityManager ?: return false
    var on by remember(manager) { mutableStateOf(manager.isTouchExplorationEnabled) }
    DisposableEffect(manager) {
        val listener = AccessibilityManager.TouchExplorationStateChangeListener { on = it }
        manager.addTouchExplorationStateChangeListener(listener)
        onDispose { manager.removeTouchExplorationStateChangeListener(listener) }
    }
    return on
}

/** The overlay stays this long from the first picture (11.5). */
const val OVERLAY_MS = 4_000L

/** A vertical swipe of at least this length switches the channel. */
private val SWIPE_DP = 48.dp
private const val PICTURE_RATIO = 16f / 9f
private val PANEL_WIDTH = 380.dp
/**
 * The channel logo before the frame's two title lines: the height of both lines at 100 % font, as
 * wide as its own proportion up to the maximum (owner, 16 December 2026: «deutlich grösser»).
 */
private val LOGO_HEIGHT = 48.dp
private val LOGO_MAX_WIDTH = 96.dp

/** The size of play and pause in the middle row (the video player's PlayPause). */
private val PLAY_SIZE = 84.dp

/** Hochkant the middle row is narrower and keeps clear of the top and the bottom rows. */
private val CENTER_GAP_TALL = 40.dp
private val CENTER_PAD = 10.dp

/** The times beside the bar, the bar and its mark at the live edge (the video player's SeekBar). */
private val TIME_WIDTH = 52.dp
private val BAR_HEIGHT = 48.dp
private val EDGE_WIDTH = 2.dp
private val EDGE_HEIGHT = 12.dp

/** The message keeps clear of the channel buttons at its sides (64 dp and their margin) and the top row. */
private val SIDE_GAP = 72.dp
private val TOP_GAP = 64.dp
