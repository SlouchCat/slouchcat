package com.slouchcat.app.mobile.livetv

import android.content.Context
import android.view.accessibility.AccessibilityManager
import androidx.activity.compose.BackHandler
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
import androidx.compose.foundation.layout.WindowInsets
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.graphics.Brush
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

    /** Out of «Fernsehen» (the request ends with the page). */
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
    const val PAUSE_STATE = "livetv-pause-state"
}

/**
 * «Fernsehen» on the phone (concept 31, 11.2 and 11.5; package 3). Hochkant the picture on top and
 * the channel list below it ([LiveTvChannelList]); quer (a phone turned, a tablet) the picture over
 * the whole screen, the list in a panel over it. On the picture a vertical swipe switches the
 * channel (up: the next one) and a tap shows or hides the overlay with every button: «Zurück», the
 * number and name, «LIVE», «Vorheriger Sender», «Nächster Sender» and quer «Senderliste»; nothing is
 * reachable by a gesture only. The overlay shows at once on every change of channel and stays
 * [OVERLAY_MS] from the first picture (with a screen reader it stays). No transition: the old
 * picture goes, the overlay, the new picture. After a second without picture «Sender wird geladen»;
 * a message names what happened, with «Nochmals» where another attempt can help. [surface] draws
 * the player's picture.
 *
 * Pause (package 7, 12): between the channel buttons «Pause» and «Fortsetzen»; behind live the top
 * row shows the lag («0:12 hinter Live») instead of «LIVE» and the bottom row «Zu Live». The bottom
 * row also says «Pausiert», «Pause-Speicher voll», why the server refused a pause, that the source was
 * interrupted, «Weiter geht es live» once the kept part played, or that the pause was lost (12.2).
 * While paused the overlay stays; it shows at once on every change of the pause.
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
) {
    val c = SlouchcatTheme.colors
    if (ui.list !is ChannelList.Ready) {
        StatePage(ui.list, events)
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
            Picture(ui, events, surface, clock, logo, full = true, screenReader, onList = { listOpen = true }, onAudio = { audioOpen = true }, Modifier.fillMaxSize())
            if (listOpen) ListPanel(ui, events, clock, logo, onClose = { listOpen = false }, Modifier.width(minOf(PANEL_WIDTH, maxWidth * 0.6f)))
        } else {
            Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing)) {
                // At least 16:9; a message at a large font makes it taller instead of cutting it.
                Picture(ui, events, surface, clock, logo, full = false, screenReader, onList = {}, onAudio = { audioOpen = true }, Modifier.fillMaxWidth().heightIn(min = width / PICTURE_RATIO), minHeight = width / PICTURE_RATIO)
                LiveTvChannelList(ui, events, clock, logo, Modifier.weight(1f))
            }
        }
        BackHandler(enabled = full && listOpen) { listOpen = false }
        LaunchedEffect(full, listOpen) { events.onListShown(!full || listOpen) }
        // Over everything; its Back leads to where it was opened (the picture or the panel).
        if (guide.state != GuideState.Closed) LiveTvGuide(guide, logo, inGuide)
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

/** The picture with its gestures, the overlay and a message. [full]: over the whole screen. */
@Composable
private fun Picture(
    ui: LiveTvUi,
    events: LiveTvEvents,
    surface: @Composable () -> Unit,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    full: Boolean,
    screenReader: Boolean,
    onList: () -> Unit,
    onAudio: () -> Unit,
    modifier: Modifier,
    minHeight: Dp = 0.dp,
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
    Box(modifier.background(c.bg)) {
        if (notice == null && channel != null) Box(Modifier.matchParentSize()) { surface() }
        Box(
            Modifier
                .matchParentSize()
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
        if (notice == null && ui.live.loading && !playing) Busy(Modifier.align(Alignment.Center))
        if (notice != null) Message(notice, ui, events, full)
        when {
            notice != null -> Overlay(ui, events, clock, logo, full, zaps, onList, onAudio, Modifier.matchParentSize(), picture = false)
            // Over the picture the overlay sets the height (at least that of the picture): its bottom row never covers the buttons.
            overlay -> Overlay(ui, events, clock, logo, full, zaps, onList, onAudio, if (full) Modifier.fillMaxSize() else Modifier.fillMaxWidth().heightIn(min = minHeight), picture = true)
        }
    }
}

/**
 * The overlay: «Zurück», number, logo, name, «LIVE» or the lag, «Tonspur» with two tracks or more, «Programmführer», quer
 * «Senderliste»; below them now and next (over a picture); in the middle the previous channel,
 * «Pause»/«Fortsetzen» and the next channel; below the state of the pause and «Zu Live».
 * [picture]: over a picture (the shade, the pause); else over a message.
 */
@Composable
private fun Overlay(
    ui: LiveTvUi,
    events: LiveTvEvents,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    full: Boolean,
    zaps: Boolean,
    onList: () -> Unit,
    onAudio: () -> Unit,
    modifier: Modifier,
    picture: Boolean,
) {
    val c = SlouchcatTheme.colors
    val channel = ui.channel
    val live = ui.live
    val insets = if (full) Modifier.windowInsetsPadding(WindowInsets.safeDrawing) else Modifier
    val pausable = picture && (live.playing || live.paused)
    Column(
        modifier
            // Over a picture the shade keeps the buttons readable; over a message it would dim its text.
            .then(if (picture) Modifier.background(Brush.verticalGradient(0f to c.scrim, 0.4f to c.scrim.copy(alpha = 0f), 0.7f to c.scrim.copy(alpha = 0f), 1f to c.scrim)) else Modifier)
            .then(insets)
            .testTag(LiveTvKeys.OVERLAY),
        verticalArrangement = Arrangement.SpaceBetween,
    ) {
        Column {
            Row(
                Modifier.fillMaxWidth().padding(8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                RoundButton(SlouchcatIcon.Back, stringResource(R.string.common_back), events::onBack)
                Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (channel != null) {
                        Text(channel.number.toString(), style = SlouchcatType.strong, color = c.tx2, maxLines = 1)
                        LiveLogo(logo(channel), LOGO_SIZE)
                        Text(channel.name, style = SlouchcatType.strong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                    }
                    // 11.5: right «LIVE» or the lag.
                    if (picture && live.behind) {
                        Badge(stringResource(R.string.liveTv_behindLive, timecode(live.behindMs)))
                    } else if (live.playing) {
                        Badge(stringResource(R.string.liveTv_live), tone = BadgeTone.Accent)
                    }
                }
                // 21.6: the sound tracks only when the stream carries more than one.
                if (picture && ui.audio.size > 1) RoundButton(SlouchcatIcon.Audio, stringResource(R.string.liveTv_audioTrack), onAudio)
                RoundButton(SlouchcatIcon.Grid, stringResource(R.string.liveTv_guide), events::onGuide)
                if (full) RoundButton(SlouchcatIcon.List, stringResource(R.string.liveTv_channelList), onList)
            }
            // 11.5: «Jetzt» with times and progress, «Danach»; nothing where the server has no data.
            if (picture && channel != null) {
                NowAndNext(LiveNowNext.of(channel, clock.now), clock, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 4.dp).widthIn(max = NOW_WIDTH).fillMaxWidth(), noGuide = false, tint = c.tx)
            }
        }
        Box(Modifier.fillMaxWidth().padding(horizontal = 8.dp)) {
            if (zaps) {
                RoundButton(SlouchcatIcon.Prev, stringResource(R.string.liveTv_previousChannel), { events.onStep(-1) }, Modifier.align(Alignment.CenterStart))
                RoundButton(SlouchcatIcon.Next, stringResource(R.string.liveTv_nextChannel), { events.onStep(1) }, Modifier.align(Alignment.CenterEnd))
            }
            if (pausable) {
                val icon = if (live.paused) SlouchcatIcon.Play else SlouchcatIcon.Pause
                val label = stringResource(if (live.paused) R.string.liveTv_resume else R.string.liveTv_pause)
                RoundButton(icon, label, events::onPlayPause, Modifier.align(Alignment.Center))
            }
        }
        if (picture) PauseRow(live, events) else Spacer(Modifier)
    }
}

/**
 * The bottom row of the overlay (12.2): «Pausiert», «Pause-Speicher voll», the hint of the pause
 * (a refusal of the server, the source interrupted, the stored part played, the pause lost) and,
 * behind live, «Zu Live». Empty at the live edge without a hint.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PauseRow(live: LiveTvState, events: LiveTvEvents) {
    val c = SlouchcatTheme.colors
    val full = live.pauseEnd == LivePauseEnd.Full
    val hint = pauseHint(live)?.let { stringResource(it) }
    if (!live.paused && !full && hint == null && !live.behind) {
        Spacer(Modifier)
        return
    }
    Row(
        Modifier.fillMaxWidth().padding(8.dp),
        verticalAlignment = Alignment.Bottom,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Column(Modifier.weight(1f).testTag(LiveTvKeys.PAUSE_STATE), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (live.paused || full) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (live.paused) Badge(stringResource(R.string.liveTv_paused), icon = SlouchcatIcon.Pause)
                    if (full) Badge(stringResource(R.string.liveTv_pauseBufferFull), icon = SlouchcatIcon.Alert)
                }
            }
            hint?.let { Text(it, style = SlouchcatType.bodySmall, color = c.tx) }
        }
        if (live.behind) {
            SlouchcatButton(stringResource(R.string.liveTv_toLive), onClick = events::onLive, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Next)
        }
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

/** An icon button on a round scrim, readable over any picture. */
@Composable
private fun RoundButton(icon: SlouchcatIcon, label: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Box(modifier.clip(CircleShape).background(SlouchcatTheme.colors.scrim)) {
        SlouchcatIconButton(icon, label, onClick = onClick)
    }
}

/** The channel list quer: a panel over the picture, closed by «Schliessen», Back or a chosen channel. */
@Composable
private fun ListPanel(ui: LiveTvUi, events: LiveTvEvents, clock: LiveTvClock, logo: (LiveChannel) -> Any?, onClose: () -> Unit, modifier: Modifier) {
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
        LiveTvChannelList(ui, events, clock, logo, Modifier.weight(1f), onChosen = onClose)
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

/** Whether TalkBack (or another screen reader) explores by touch: then the overlay never hides. */
@Composable
private fun touchExploration(): Boolean {
    val context = LocalContext.current
    return remember(context) {
        (context.getSystemService(Context.ACCESSIBILITY_SERVICE) as? AccessibilityManager)?.isTouchExplorationEnabled == true
    }
}

/** The overlay stays this long from the first picture (11.5). */
const val OVERLAY_MS = 4_000L

/** A vertical swipe of at least this length switches the channel. */
private val SWIPE_DP = 48.dp
private const val PICTURE_RATIO = 16f / 9f
private val PANEL_WIDTH = 380.dp
private val LOGO_SIZE = 28.dp

/** Now and next keep a readable line length over a wide picture. */
private val NOW_WIDTH = 560.dp

/** The message keeps clear of the side buttons (48 dp and their margin) and the top row. */
private val SIDE_GAP = 64.dp
private val TOP_GAP = 64.dp
