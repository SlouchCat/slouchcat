package com.slouchcat.app.tv.livetv

import androidx.activity.compose.BackHandler
import androidx.annotation.StringRes
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import com.slouchcat.app.tv.player.P
import com.slouchcat.app.tv.player.PlayerClock
import com.slouchcat.app.tv.player.PlayerOverlayFrame
import com.slouchcat.app.tv.player.PlayerStateRow
import com.slouchcat.app.tv.player.PlayerTimes
import com.slouchcat.app.tv.player.PlayerTrack
import com.slouchcat.app.tv.player.languageName
import com.slouchcat.app.tv.player.timecode
import com.slouchcat.app.tv.ui.BadgeTone
import com.slouchcat.app.tv.ui.TvBadge
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveAudioTrack
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.LiveNowNext
import com.slouchcat.core.player.LivePauseEnd
import com.slouchcat.core.player.LivePauseRefusal
import com.slouchcat.core.player.LiveTvController
import com.slouchcat.core.player.LiveTvError
import com.slouchcat.core.player.LiveTvState
import com.slouchcat.core.strings.R
import java.time.Instant
import kotlinx.coroutines.delay

/** What the live TV screen asks of its page. */
interface LiveTvEvents {
    /** «Nochmals». */
    fun onRetry()

    /** Out of the full screen (the request ends with the page). */
    fun onBack()

    /** A line of the list or a channel to watch along. */
    fun onPlay(channelId: Long)

    /** Up, Down, Channel +/− in full screen; [repeat]: a repeat of a held key. */
    fun onStep(delta: Int, repeat: Boolean)

    /** The key of [onStep] went up. */
    fun onRelease()

    fun onDigit(digit: Int)

    /** OK during a direct entry; `false`: none is open. */
    fun onConfirm(): Boolean

    /** The group of the list. */
    fun onGroup(choice: LiveTvGroup)

    /** The star of a channel: set or taken away (K31-F-52). */
    fun onFavorite(channelId: Long)

    /** A sound track of the stream, by its place in [LiveTvUi.audio] (21.6). */
    fun onAudio(index: Int)

    /** Play/Pause in full screen: pause, or play on behind live (12). */
    fun onPlayPause()

    /** Fast-forward in full screen: back to live. */
    fun onLive()

    /** Guide, or Right and Info in the list: the programme guide at [channelId] (11.5). */
    fun onGuide(channelId: Long?)

    /** The channel list opened or closed over the picture (now and next follow while it shows, 11.1). */
    fun onListShown(shown: Boolean) = Unit
}

/** Test tags of the live TV screen. */
object LiveTvKeys {
    const val PICTURE = "livetv-picture"
    const val OVERLAY = "livetv-overlay"
    const val DIGITS = "livetv-digits"

    /** «● Aufnahme» beside «LIVE» while the programme now is recorded (concept 32, 14.5). */
    const val RECORDING_MARK = "livetv-recording-mark"

    /** «Senderliste» of a message. */
    const val MESSAGE_LIST = "livetv-message-list"

    /** A line of the menu of the sound tracks. */
    fun audio(index: Int) = "livetv-audio-$index"
}

/**
 * What the live picture offers with recordings (concept 32, 14.5, E-M20; mockup
 * `#tv/weiche-live-aufnehmen~a`): [action] of the button in the head of the channel list for a
 * channel (record the programme now, end or call off one the profile may change, open another
 * profile's; `null` where it could do nothing) and its words with the channel [label]; [onRecordKey]: the
 * record key in the picture. `null` while the profile has no recordings (E-M9).
 */
class PictureRecordings(
    val action: (LiveChannel) -> (() -> Unit)?,
    val label: @Composable (LiveChannel) -> String,
    val onRecordKey: (LiveChannel) -> Unit,
    /** A menu or a question of the recordings is on screen: the list steps aside as for «Tonspur». */
    val overlayOpen: Boolean = false,
)

/**
 * «Fernsehen» in full screen (concept 31, 11.5; packages 1, 3 and 6). The picture with the overlay
 * in the frame of the video player ([Overlay]; decision of 15 December 2026, variant A, look only):
 * number, logo, name, «LIVE», the programme now with its course, start and end, «Endet um» beside
 * the time, the one next, or «Keine Programmdaten». It fades in and out as the video player's
 * controls do, shows at once on every change of channel and stays [OVERLAY_MS] from the first
 * picture; «Sender wird geladen» after a second without picture; a message with
 * «Nochmals» where another attempt can help. Keys in full screen: Up, Down and Channel +/− switch
 * the channel (also from a message about the one channel), digits pick one by number, Left and OK open the channel list
 * over the picture ([ChannelListPanel]), Right and Info show the overlay, Guide opens the programme guide
 * ([LiveTvGuide]; also from the list with Right and Info; Back there leads to where it came from),
 * Back closes the overlay first, then leaves. Play/Pause pauses and plays on behind live, fast-forward goes back to live
 * (package 7, the pause over the server); the overlay then says «Pausiert», how far behind live the
 * picture is (and the course marks the live edge), «Pause-Speicher voll», why the server refused a pause, that the source was interrupted,
 * «Weiter geht es live» once the kept part played, or that the pause was lost. [surface] draws the player's picture
 * behind everything.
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
    guideRecordings: GuideRecordings? = null,
    recordings: PictureRecordings? = null,
) {
    val c = SlouchcatTheme.colors
    val ready = ui.list is ChannelList.Ready
    val message = message(ui)
    var listOpen by remember { mutableStateOf(false) }
    var audioOpen by remember { mutableStateOf(false) }
    val guideOpen = ready && guide.state != GuideState.Closed
    val zapping = ready && !listOpen && !guideOpen && !audioOpen && message?.zaps != false
    val okPress = remember { OkPress() }
    // OK in the guide watches the channel in full screen, also when the guide came from the list.
    val inGuide = remember(guideEvents) {
        object : LiveTvGuideEvents by guideEvents {
            override fun onWatch(channelId: Long) {
                okPress.acted = true
                listOpen = false
                guideEvents.onWatch(channelId)
            }
        }
    }
    LaunchedEffect(listOpen) { events.onListShown(listOpen) }
    Box(
        Modifier.fillMaxSize().background(c.bg).onPreviewKeyEvent(okPress::take).onKeyEvent { event ->
            // The release of a held Up or Down reaches the zapping also when it stopped during the hold
            // (the guide, the list, a message came): the channel the key came to loads.
            if (event.type == KeyEventType.KeyUp && stepDelta(event.key) != 0) {
                events.onRelease()
                return@onKeyEvent zapping
            }
            // Guide from a message as from the picture (11.5); the picture, the list and the guide take it themselves.
            if (event.type == KeyEventType.KeyDown && event.key == Key.Guide && ready && !guideOpen) {
                events.onGuide(ui.channel?.id)
                return@onKeyEvent true
            }
            zapping && zapKey(event, events)
        },
    ) {
        if (ui.list == ChannelList.Loading) ListLoading()
        val channel = ui.channel
        if (ready && channel != null && message == null) {
            surface()
            // A menu of the recordings (the record key) lies over the picture like the list: once it
            // closes, the picture takes the focus back (W-4 of the design review of 7c).
            Picture(ui, channel, clock, logo, listOpen || guideOpen || audioOpen || recordings?.overlayOpen == true, onList = { listOpen = true }, onAudio = { audioOpen = true }, onOk = { okPress.acted = true }, events = events, recordings = recordings)
        }
        if (message != null && !guideOpen) Message(message, ui, events, listOpen = listOpen, onList = if (ready) ({ listOpen = true }) else null)
        // Below the top row of the overlay (its clock stands top right): it covers nothing.
        ui.zap.digits?.let { Digits(it, Modifier.align(Alignment.CenterEnd)) }
        // The list stays open under the guide: Back in the guide leads to it again.
        // The list steps aside for a menu of the recordings as for «Tonspur»: Back in the menu leads to it again.
        if (ready && listOpen && !guideOpen && !audioOpen && recordings?.overlayOpen != true) {
            ChannelListPanel(ui, clock, logo, events, onGuide = events::onGuide, onAudio = { audioOpen = true }, onClose = { listOpen = false }, recordings = recordings)
        }
        if (guideOpen) LiveTvGuide(guide, logo, inGuide, guideRecordings, groups = ui.groups, group = ui.group)
        // The list stays open under the menu as under the guide: Back in the menu leads to it again.
        if (audioOpen && ready && message == null) AudioMenu(ui.audio, events, onClose = { audioOpen = false })
    }
}

/** The keys that switch the channel in full screen (6.4, 11.5). */
private fun zapKey(event: KeyEvent, events: LiveTvEvents): Boolean {
    val delta = stepDelta(event.key)
    if (delta != 0) {
        // Their release goes to onRelease before this (LiveTvScreen).
        if (event.type == KeyEventType.KeyDown) events.onStep(delta, event.nativeKeyEvent.repeatCount > 0)
        return true
    }
    val digit = DIGITS[event.key] ?: return false
    if (event.type == KeyEventType.KeyDown && event.nativeKeyEvent.repeatCount == 0) events.onDigit(digit)
    return true
}

/**
 * The rest of an OK press whose KeyDown already acted (the picture opened the list or ended a
 * direct entry, the guide watched a channel). A tv-material `Surface` clicks on the release of OK
 * and long-clicks on a repeat; the row or button that gets the focus meanwhile (the current line
 * of the list, «Zurück» of a message) would take the same press. Its repeats and its release are
 * taken here, as `swallowRelease` does on the page of sound. A new press starts afresh.
 */
private class OkPress {
    var acted = false

    fun take(event: KeyEvent): Boolean {
        if (event.key !in OK_KEYS) return false
        return when (event.type) {
            KeyEventType.KeyDown -> if (event.nativeKeyEvent.repeatCount == 0) {
                acted = false
                false
            } else {
                acted
            }
            KeyEventType.KeyUp -> acted.also { acted = false }
            else -> false
        }
    }
}

/** Up and Channel + step on by one, Down and Channel − back; every other key 0. */
private fun stepDelta(key: Key): Int = when (key) {
    Key.DirectionUp, Key.ChannelUp -> 1
    Key.DirectionDown, Key.ChannelDown -> -1
    else -> 0
}

/** The picture as the one control of the full screen: OK and Left open the list, Back closes the overlay first. [onOk]: OK acted on its KeyDown. */
@Composable
private fun Picture(
    ui: LiveTvUi,
    channel: LiveChannel,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    listOpen: Boolean,
    onList: () -> Unit,
    onAudio: () -> Unit,
    onOk: () -> Unit,
    events: LiveTvEvents,
    recordings: PictureRecordings?,
) {
    val live = ui.live
    val playing = live.playing
    var overlay by remember { mutableStateOf(false) }
    var asked by remember { mutableIntStateOf(0) }
    // At once on every change (also of the pause); from the picture on it stays OVERLAY_MS, while paused it stays.
    LaunchedEffect(ui.zap.changes, asked, playing, live.paused, live.pauseEnd, live.refused, live.backToLive, live.pauseLost) {
        overlay = true
        if (!playing) return@LaunchedEffect
        delay(OVERLAY_MS)
        overlay = false
    }
    BackHandler(enabled = overlay && !listOpen) { overlay = false }
    val focus = remember { FocusRequester() }
    Box(
        Modifier.fillMaxSize()
            .testTag(LiveTvKeys.PICTURE)
            .focusRequester(focus)
            .onKeyEvent { event ->
                if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                when (event.key) {
                    // OK first ends a direct entry.
                    in OK_KEYS -> {
                        onOk()
                        if (!events.onConfirm()) onList()
                        true
                    }
                    Key.MediaPlayPause -> {
                        events.onPlayPause()
                        true
                    }
                    // A picture the system silenced plays on with Play, and Pause leaves it standing.
                    Key.MediaPause -> {
                        if (!live.paused && !live.silenced) events.onPlayPause()
                        true
                    }
                    Key.MediaPlay -> {
                        if (live.paused || live.silenced) events.onPlayPause()
                        true
                    }
                    Key.MediaFastForward -> {
                        events.onLive()
                        true
                    }
                    Key.DirectionLeft -> {
                        onList()
                        true
                    }
                    Key.DirectionRight, Key.Info -> {
                        asked++
                        true
                    }
                    Key.Guide -> {
                        events.onGuide(channel.id)
                        true
                    }
                    // The audio key of a remote: the menu of the sound tracks (21.6).
                    Key.MediaAudioTrack -> {
                        if (ui.audio.size > 1) onAudio()
                        true
                    }
                    // The record key: «Aufnehmen» for the programme now, or why not (concept 32, 14.5).
                    Key.MediaRecord -> if (recordings != null) {
                        recordings.onRecordKey(channel)
                        true
                    } else {
                        false
                    }
                    else -> false
                }
            }
            .focusable()
            .semantics {
                contentDescription = channel.name
                onClick {
                    onList()
                    true
                }
            },
    ) {
        if (ui.live.loading && !playing) TvBusy(stringResource(R.string.liveTv_loading), Modifier.align(Alignment.Center))
        // The video player's fade; while it fades out nothing of it is left for a screen reader.
        // While the channel list (or a menu, the guide) lies over the picture the overlay steps back (11.5);
        // its timing runs on, and it comes back with the list closed if its time has not run out.
        val visible = overlay && !listOpen
        val shown by animateFloatAsState(if (visible) 1f else 0f, label = "")
        if (visible || shown > 0f) {
            Overlay(ui, channel, clock, logo, recordings != null, Modifier.alpha(shown).then(if (visible) Modifier.testTag(LiveTvKeys.OVERLAY) else Modifier.clearAndSetSemantics {}))
        }
    }
    // The rail that had the focus is gone with the full screen, and the list may have had it: the picture takes it, once laid out.
    LaunchedEffect(playing, listOpen) {
        if (listOpen) return@LaunchedEffect
        withFrameNanos { }
        runCatching { focus.requestFocus() }
    }
}

/**
 * «Tonspur» (21.6): the sound tracks of the stream in the player's side menu, the one that plays
 * marked and focused. A choice closes the menu; Back closes it as well.
 */
@Composable
private fun AudioMenu(tracks: List<LiveAudioTrack>, events: LiveTvEvents, onClose: () -> Unit) {
    val first = remember { FocusRequester() }
    val names = audioNames(tracks)
    TvSideMenu(stringResource(R.string.liveTv_audioTrack), onDismiss = onClose, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            val chosen = tracks.indexOfFirst { it.selected }.coerceAtLeast(0)
            tracks.forEachIndexed { n, track ->
                TvMenuItem(
                    names[n],
                    onClick = {
                        onClose()
                        events.onAudio(n)
                    },
                    selected = track.selected,
                    modifier = Modifier.testTag(LiveTvKeys.audio(n)).then(if (n == chosen) Modifier.focusRequester(first) else Modifier),
                )
            }
        }
    }
    // A new request without a choice (the stream ended): nothing left to choose.
    LaunchedEffect(tracks.size) { if (tracks.size < 2) onClose() }
}

/**
 * The names of the sound tracks: the language where the stream names it, else its title, else
 * «Tonspur 2»; two tracks of one name get their number as well.
 */
@Composable
private fun audioNames(tracks: List<LiveAudioTrack>): List<String> {
    val numbered = tracks.indices.map { stringResource(R.string.liveTv_audioTrackNumber, (it + 1).toString()) }
    val names = tracks.mapIndexed { n, track -> languageName(track.language) ?: track.label?.takeIf { it.isNotBlank() } ?: numbered[n] }
    val separator = stringResource(R.string.format_separator)
    return names.mapIndexed { n, name -> if (name != numbered[n] && names.count { it == name } > 1) name + separator + numbered[n] else name }
}

/**
 * The overlay in the frame of the video player (decision of 15 December 2026, variant A, «Nur
 * Aussehen»): its shade, top left the logo over the height of two lines, then number and name
 * with «LIVE» or the lag and «Jetzt · …» below,
 * top right the time and «Endet um» for the programme now; at the bottom the state of the pause,
 * the course of the programme in the track of the video player's bar with its start and end, a
 * mark at the live edge behind live, and «Danach» where the video player has its buttons. Nothing
 * in it takes the focus: the picture keeps it, and the keys stay those of 11.5.
 */
@Composable
private fun Overlay(ui: LiveTvUi, channel: LiveChannel, clock: LiveTvClock, logo: (LiveChannel) -> Any?, recordable: Boolean, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val live = ui.live
    val info = LiveNowNext.of(channel, clock.now)
    val locale = LocalConfiguration.current.locales[0]
    val separator = stringResource(R.string.format_separator)
    fun time(at: Instant) = LiveGuideTimes.time(at, clock.zone, locale)
    PlayerOverlayFrame(
        modifier,
        titles = {
            // The logo stands before the two lines and spans both (owner, 16 December 2026); without one the lines start there.
            Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
                LiveLogo(logo(channel), LOGO_HEIGHT, maxWidth = LOGO_MAX_WIDTH)
                Column(Modifier.weight(1f)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
                        Text(channel.number.toString(), style = TvType.h1, color = c.tx2, maxLines = 1)
                        Text(channel.name, style = TvType.h1, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false).semantics { heading() })
                        if (live.behind) {
                            TvBadge(stringResource(R.string.liveTv_behindLive, timecode(live.behindMs)))
                        } else if (live.playing) {
                            TvBadge(stringResource(R.string.liveTv_live), tone = BadgeTone.Accent)
                        }
                        // «● Aufnahme» while the programme now is recorded (14.5): the word with the dot of the accent, not the colour
                        // alone; the dot is its sign, no second one (H-4 of the design review of 7c).
                        // Only for a profile with recordings (E-M9, H-1 of the review of C4 to C6).
                        if (recordable && channel.now?.recording?.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording) {
                            TvBadge(stringResource(R.string.liveTv_recordings_player_liveMark), tone = BadgeTone.Accent, modifier = Modifier.testTag(LiveTvKeys.RECORDING_MARK))
                        }
                    }
                    info.now?.let { now ->
                        Text(
                            stringResource(R.string.liveTv_now) + separator + now.title,
                            style = TvType.largeStrong,
                            color = c.tx2,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.padding(top = TvDimens.xs).testTag(LiveTvProgrammeKeys.NOW),
                        )
                    }
                }
            }
        },
        clock = { PlayerClock(time(clock.now), info.now?.let { time(it.end.toInstant()) }) },
    ) {
        // One node that stays composed, also empty: TalkBack announces «Pausiert» and the hints as they come.
        PlayerStateRow(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }) {
            if (live.paused) {
                TvIcon(SlouchcatIcon.Pause, P.StateIcon)
                Text(stringResource(R.string.liveTv_paused), style = TvType.largeStrong)
            }
            if (live.pauseEnd == LivePauseEnd.Full) TvBadge(stringResource(R.string.liveTv_pauseBufferFull), tone = BadgeTone.Warn)
            pauseHint(live)?.let { Text(stringResource(it), style = TvType.body, color = c.tx2) }
        }
        info.now?.let { now ->
            val start = now.start.toInstant()
            val end = now.end.toInstant()
            ProgrammeBar(now.title, start, end, clock.now, live)
            PlayerTimes(time(start), time(end))
        }
        val next = info.next?.let { stringResource(R.string.liveTv_next) + separator + time(it.start.toInstant()) + separator + it.title }
        // Without data the line says so (11.5); without a programme now but with one later only «Danach».
        val line = next ?: if (info.empty) stringResource(R.string.liveTv_noGuide) else null
        if (line != null) {
            Box(Modifier.padding(top = P.ButtonsTop).heightIn(min = P.Button), contentAlignment = Alignment.CenterStart) {
                Text(
                    line,
                    style = TvType.bodyStrong,
                    color = c.tx2,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.testTag(if (next != null) LiveTvProgrammeKeys.NEXT else LiveTvProgrammeKeys.NO_GUIDE),
                )
            }
        }
    }
}

/**
 * The course of the programme now in the track of the video player's bar, without its knob and
 * not focusable: the accent up to the picture shown, behind live a lighter part up to the live
 * edge and a mark there. A progress bar for a screen reader, without an action.
 */
@Composable
private fun ProgrammeBar(title: String, start: Instant, end: Instant, now: Instant, live: LiveTvState) {
    val c = SlouchcatTheme.colors
    val edge = LiveNowNext.progress(start, end, now)
    val at = if (live.behind) LiveNowNext.progress(start, end, now.minusMillis(live.behindMs)) else edge
    val label = stringResource(R.string.liveTv_progress, title)
    BoxWithConstraints(
        Modifier
            .fillMaxWidth()
            .height(P.Seek)
            .testTag(LiveTvProgrammeKeys.PROGRESS)
            .semantics {
                contentDescription = label
                progressBarRangeInfo = ProgressBarRangeInfo(at, 0f..1f)
            },
        contentAlignment = Alignment.CenterStart,
    ) {
        PlayerTrack(at, P.Track, ahead = edge)
        if (at < edge) {
            Box(Modifier.offset(x = maxWidth * edge - EDGE_WIDTH / 2).size(EDGE_WIDTH, EDGE_HEIGHT).clip(RoundedCornerShape(EDGE_WIDTH / 2)).background(c.tx))
        }
    }
}

/**
 * The sentence about the pause over the picture (12.2): why the server refused it, that the source
 * was interrupted, that the stored part played or that the pause was lost; `null`: none.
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

/** «Direktwahl 12» while digits are typed. */
@Composable
private fun Digits(digits: String, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    Text(
        stringResource(R.string.liveTv_directEntry, digits),
        style = TvType.h2,
        modifier = modifier
            .padding(horizontal = TvDimens.safeX, vertical = TvDimens.safeY)
            .background(c.elev, RoundedCornerShape(TvDimens.radiusPanel))
            .padding(horizontal = TvDimens.l, vertical = TvDimens.m)
            .testTag(LiveTvKeys.DIGITS),
    )
}

/**
 * The channel list is on its way: the page holds the focus (Back leaves as always) and shows
 * «Sender wird geladen» after the same second as a picture that does not come.
 */
@Composable
internal fun ListLoading(modifier: Modifier = Modifier) {
    var hint by remember { mutableStateOf(false) }
    val focus = remember { FocusRequester() }
    val title = stringResource(R.string.liveTv_title)
    Box(modifier.fillMaxSize().focusRequester(focus).focusable().semantics { contentDescription = title }) {
        if (hint) TvBusy(stringResource(R.string.liveTv_loading), Modifier.align(Alignment.Center))
    }
    LaunchedEffect(Unit) {
        withFrameNanos { }
        runCatching { focus.requestFocus() }
    }
    LaunchedEffect(Unit) {
        delay(LiveTvController.LOADING_HINT_MS)
        hint = true
    }
}

/**
 * A message: what happened, «Nochmals» where it helps, «Senderliste» once the list is there,
 * «Zurück» (Guide opens the programme guide from it as from the picture). [watchAlong]: busy slots with
 * the channels that run without a new slot, each a button (11.5). [zaps]: Up, Down and digits go
 * on to another channel; not where the message holds for every channel (a limit, the test mode)
 * and not where Up and Down move between the rows of buttons.
 */
internal data class Notice(
    @StringRes val title: Int,
    @StringRes val body: Int?,
    val retry: Boolean,
    val watchAlong: Boolean = false,
    val zaps: Boolean = !watchAlong,
)

internal fun message(ui: LiveTvUi): Notice? = when (ui.list) {
    ChannelList.Loading -> null
    ChannelList.NoChannel -> Notice(R.string.liveTv_noChannelHere, null, retry = false)
    ChannelList.NotAllowed -> Notice(R.string.liveTv_notAllowed, null, retry = false)
    ChannelList.Failed -> Notice(R.string.liveTv_disturbed, null, retry = true)
    is ChannelList.Ready -> when (val error = ui.live.error) {
        null -> null
        LiveTvError.Disturbed -> Notice(R.string.liveTv_disturbed, null, error.offersRetry)
        LiveTvError.NoSignal -> Notice(R.string.liveTv_noSignal, null, error.offersRetry)
        LiveTvError.NotPlayable -> Notice(R.string.liveTv_notPlayable, null, error.offersRetry)
        LiveTvError.SlotsBusy -> if (ui.running.isEmpty()) {
            Notice(R.string.liveTv_slotsBusy, null, error.offersRetry)
        } else {
            Notice(R.string.liveTv_slotsBusyWatch, null, error.offersRetry, watchAlong = true)
        }
        LiveTvError.ConversionsBusy -> Notice(R.string.liveTv_conversionsBusy, null, error.offersRetry)
        // The test mode opens no reception (rule 13): the app's own text for it.
        LiveTvError.Sandbox -> Notice(R.string.errors_code_sandbox, null, retry = false, zaps = false)
        LiveTvError.NotAllowed -> Notice(R.string.liveTv_notAllowed, null, retry = false)
        LiveTvError.WatchLimit -> Notice(R.string.player_watchLimit_title, R.string.player_watchLimit_bodyUnknown, retry = false, zaps = false)
        LiveTvError.StreamLimit -> Notice(R.string.player_streamLimit_title, R.string.player_streamLimit_bodyUnknown, retry = false, zaps = false)
        // The app returns to the sign-in or asks for an update (session events): nothing to offer here.
        LiveTvError.SignedOut, LiveTvError.AppTooOld -> Notice(R.string.liveTv_disturbed, null, retry = false, zaps = false)
    }
}

/** [onList]: «Senderliste», `null` while there is no list; [listOpen]: it lies over the message, which takes the focus back when it closes. */
@Composable
internal fun Message(notice: Notice, ui: LiveTvUi, events: LiveTvEvents, listOpen: Boolean, onList: (() -> Unit)?) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    val separator = stringResource(R.string.format_separator)
    Box(Modifier.fillMaxSize().padding(horizontal = TvDimens.safeX, vertical = TvDimens.safeY), contentAlignment = Alignment.Center) {
        Column(Modifier.widthIn(max = TvDimens.Dialog.Width), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            TvIcon(SlouchcatIcon.Tv, TvDimens.Menu.Icon, tint = c.warn)
            // Zapping lands here, too: which channel it is.
            ui.channel?.let { Text(stringResource(R.string.liveTv_number, it.number) + separator + it.name, style = TvType.body, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis) }
            Text(stringResource(notice.title), style = TvType.h2, modifier = Modifier.semantics { heading() })
            notice.body?.let { Text(stringResource(it), style = TvType.body, color = c.tx2) }
            if (notice.watchAlong) {
                Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                    ui.running.forEachIndexed { index, channel ->
                        TvButton(channel.name, onClick = { events.onPlay(channel.id) }, icon = SlouchcatIcon.Tv.vector, modifier = if (index == 0) Modifier.focusRequester(first) else Modifier)
                    }
                }
            }
            Row(Modifier.padding(top = TvDimens.l), horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                if (notice.retry) {
                    TvButton(
                        stringResource(R.string.liveTv_retry),
                        onClick = events::onRetry,
                        icon = SlouchcatIcon.Refresh.vector,
                        kind = TvButtonKind.Primary,
                        modifier = if (notice.watchAlong) Modifier else Modifier.focusRequester(first),
                    )
                }
                if (onList != null) {
                    TvButton(
                        stringResource(R.string.liveTv_channelList),
                        onClick = onList,
                        icon = SlouchcatIcon.List.vector,
                        modifier = Modifier.testTag(LiveTvKeys.MESSAGE_LIST),
                    )
                }
                TvButton(
                    stringResource(R.string.common_back),
                    onClick = events::onBack,
                    icon = SlouchcatIcon.Back.vector,
                    modifier = if (notice.retry || notice.watchAlong) Modifier else Modifier.focusRequester(first),
                )
            }
        }
    }
    LaunchedEffect(notice, listOpen) {
        if (listOpen) return@LaunchedEffect
        runCatching { first.requestFocus() }
    }
}

private val OK_KEYS = setOf(Key.DirectionCenter, Key.Enter, Key.NumPadEnter)

/** The digit keys of the remote and of a keyboard. */
internal val DIGITS = mapOf(
    Key.Zero to 0, Key.One to 1, Key.Two to 2, Key.Three to 3, Key.Four to 4,
    Key.Five to 5, Key.Six to 6, Key.Seven to 7, Key.Eight to 8, Key.Nine to 9,
    Key.NumPad0 to 0, Key.NumPad1 to 1, Key.NumPad2 to 2, Key.NumPad3 to 3, Key.NumPad4 to 4,
    Key.NumPad5 to 5, Key.NumPad6 to 6, Key.NumPad7 to 7, Key.NumPad8 to 8, Key.NumPad9 to 9,
)

/** The overlay stays this long from the first picture (11.5). */
const val OVERLAY_MS = 4_000L

/**
 * The channel logo before the two title lines (mockup 31 `.ta-logo`): the height of the name and
 * the «Jetzt» line, as wide as its own proportion up to the maximum (owner, 16 December 2026:
 * «deutlich grösser»).
 */
private val LOGO_HEIGHT = 72.dp
private val LOGO_MAX_WIDTH = 180.dp

/** The mark at the live edge on the bar (mockup 31 `.ta-edge`). */
private val EDGE_WIDTH = 2.dp
private val EDGE_HEIGHT = 14.dp
