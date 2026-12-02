package com.slouchcat.app.tv.live

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.BorderStroke
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import com.slouchcat.app.tv.ui.TvMotion
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTag
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.IconAction
import com.slouchcat.app.tv.browse.ProgressBar
import com.slouchcat.core.browse.live.LiveChannelStatus
import com.slouchcat.core.browse.live.blocks
import com.slouchcat.core.browse.live.progressAt
import com.slouchcat.core.browse.live.status
import com.slouchcat.app.tv.ui.OnRemoteKey
import com.slouchcat.app.tv.ui.OnRecordKey
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.player.timecode
import com.slouchcat.core.browse.live.LiveRecordButton
import androidx.compose.ui.focus.focusRequester
import com.slouchcat.app.tv.ui.RemoteKey
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvRemoteKeys
import com.slouchcat.app.tv.ui.TvToasts
import com.slouchcat.app.tv.player.Scrub
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveStartingReason
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveError
import com.slouchcat.core.player.LiveLoading
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.LiveShift
import com.slouchcat.core.player.LiveShiftRefusal
import com.slouchcat.core.player.LivePosition
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.player.LiveSwitchGuard
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/** What the live player can be asked to do. */
interface LivePlayerEvents {
    /** +1 next, -1 previous channel of the zap list. */
    fun onZap(direction: Int)
    fun onSelect(channel: LiveChannel)

    /** LAST_CHANNEL. */
    fun onLast()
    fun onRetry()

    /** The next list of the channel list. */
    fun onCycleList()
    fun onBack()

    /** «Zur Startseite» (the right was taken away). */
    fun onHome()

    /** The banner shows: read now and next again (stage 2). */
    fun onBanner() = Unit

    /**
     * The channel list, the controls with «Nächster Sender» or the programme guide over the picture
     * opened ([open]) or all closed (stage 3, `zapUiOpen`, `05` 6): the server preloads again.
     */
    fun onZapUi(open: Boolean) = Unit

    /**
     * Next or previous channel after a switch key whose question of LD-10 is answered (its second
     * press) or never came; [onZap] alone is ◂ and ▸ of the controls, which may still ask (stage 4).
     */
    fun onZapConfirmed(direction: Int) = onZap(direction)

    /** A channel chosen from the channel list: from a shifted position it may ask first (LD-10, stage 4). */
    fun onPick(channel: LiveChannel) = onSelect(channel)

    /** The answer of LD-10: [switch] or stay; without [askAgain] the device stops asking. */
    fun onAnswer(switch: Boolean, askAgain: Boolean) = Unit

    /** The pause key and the button (stage 4); without a buffer the controller says why. */
    fun onTogglePause() = Unit

    /** −10 s, +10 s (stage 4); without a buffer the controller says why. */
    fun onSeekBy(seconds: Int) = Unit

    /** The bar spooled to [dateMs]. */
    fun onSeekTo(dateMs: Long) = Unit

    /** «Zurück zu Live». */
    fun onToLive() = Unit

    /** Where playback stands in the session buffer; `null` without one. */
    fun position(): LivePosition? = null

    /** Whether a switch away asks first: paused, or at least a minute behind live. */
    fun shifted(): Boolean = false

    /**
     * The ● and the key RECORD (stage 5, `14` 4.10): «Aufnehmen» opens LD-04, «Geplant» LD-01 to
     * change it; «Nimmt auf» opens the menu of the recording in the player itself.
     */
    fun onRecord() = Unit

    /** «Bis Sendungsende verlängern» of the running recording. */
    fun onExtend() = Unit

    /** «Aufnahme beenden»: LD-06 of the running recording. */
    fun onStopRecording() = Unit

    /** «Zu meinen Aufnahmen»: LS-09 of the running recording (the player ends). */
    fun onToRecording() = Unit
}

/** Focus keys and test tags of the live player. */
object LivePlayerKeys {
    /** The words «Ausgeschaltet · …» of the error picture of a channel whose sources are off. */
    const val SWITCHED_OFF = "live-switched-off"

    /** The picture: holds the focus while nothing else shows, so the remote's keys arrive. */
    const val SURFACE = "live-surface"
    const val PREVIOUS = "live-previous"
    const val NEXT = "live-next"
    const val LIST = "live-list"
    const val INFO = "live-info"
    const val BANNER = "live-banner"
    const val CONTROLS = "live-controls"
    const val PANEL = "live-panel"
    const val LIST_CHOICE = "live-list-choice"
    const val LOADING = "live-loading"
    const val ERROR = "live-error"
    const val RETRY = "live-retry"
    const val OTHER = "live-other"
    const val LEAVE = "live-leave"
    const val LIVE = "live-pill"
    const val AUDIO_OMITTED = "live-audio-omitted"
    const val FALLBACK = "live-fallback"
    const val GUIDE = "live-guide"
    const val GUIDE_OVERLAY = "live-guide-overlay"
    const val PAUSE = "live-pause"
    const val BACK10 = "live-back10"
    const val FORWARD10 = "live-forward10"
    const val SEEK = "live-seek"
    const val STUB = "live-seek-stub"
    const val STUB_TEXT = "live-seek-stub-text"
    const val MARK = "live-seek-mark"
    const val TO_LIVE = "live-to-live"
    const val QUESTION = "live-question"
    const val DONT_ASK = "live-dont-ask"
    const val STAY = "live-stay"
    const val SWITCH = "live-switch"
    const val SHIFT_UNAVAILABLE = "live-shift-unavailable"
    const val JUMP_SECONDS = "live-jump-seconds"
    const val RECORD = "live-record"
    const val RECORDING_SIGN = "live-recording-sign"
    fun zap(id: Long) = "live-zap-$id"
}

/**
 * LS-07 «Live-Player» of the TV (concept 28 `14` 4.5 TV, 4.8, 4.11 to 4.13; mockup `#/live/watch/:id`;
 * steering cross after E-28-57 (A)): full screen without a bar. ↑/↓ change the channel, ← opens
 * the channel list on the left, → the info banner, OK the controls (previous, next, channel list,
 * info); Kanal +/−, digits and LAST_CHANNEL work everywhere. Back closes what is open, then leaves
 * the player (and ends the session). The banner of the new channel shows at once at every switch;
 * the old picture is gone at once, the calm loading sign comes after 0.5 s, «Dauert länger als
 * üblich …» with the server's reason after 3 s. No recording.
 *
 * Since stage 4 (`14` 4.6 to 4.8, 4.13; mockup `tvpBarHtml`), with the session's own buffer: the
 * pause key pauses and plays on (the controls show and stay while paused), OK shows the controls
 * with the focus on «Anhalten», above them the bar «Zeitversatz» (←/→ spool with growing steps,
 * OK pauses), −10 s and +10 s beside the pause, the sign «−12:30 · Zurück zu Live». From a paused
 * position or one at least a minute behind live a switch asks (LD-10): a key with a hint and a
 * second press within 3 s, a channel of the list with a dialog; only a new press counts, the press
 * that asked or answered is spent with its repeats. Without a buffer nothing of it shows; the pause
 * key and ⏪/⏩ say why (the controller's hint), a server before 1.51.0 stays as it was.
 */
@Composable
fun LivePlayerScreen(
    state: LiveState,
    ui: LivePlayerUi,
    server: HttpUrl?,
    events: LivePlayerEvents,
    modifier: Modifier = Modifier,
    remoteKeys: TvRemoteKeys? = null,
    surface: @Composable () -> Unit = {},
    autoHide: Boolean = true,
    now: () -> Long = System::currentTimeMillis,
    /**
     * The programme guide over the picture (`14` 4.9, key GUIDE or «Programm»), `null` on a server
     * without it; its argument closes it.
     */
    guide: (@Composable (onClose: () -> Unit) -> Unit)? = null,
    /** A reminder notice shows (`14` 3.13): OK on the picture switches to its channel instead of showing the controls. */
    onReminder: (() -> Unit)? = null,
    /** The channel of that notice: on the picture a screen reader says what OK does. */
    reminderChannel: LiveChannel? = null,
    /**
     * Whether OK on the picture switches to the channel of the notice right now (nothing else open,
     * no number typed): the notice says «OK: einschalten» only then.
     */
    onReminderOk: (Boolean) -> Unit = {},
    /** Where the hint of LD-10 goes (the app's toasts). */
    toasts: TvToasts? = null,
    /** Stage 5: the ● of the channel that plays (only with the right «Aufnahmen»; else hidden). */
    record: LiveRecordButton = LiveRecordButton.Hidden,
) {
    val c = SlouchcatTheme.colors
    val focus = rememberFocusMemory()
    var controls by remember { mutableStateOf(false) }
    var panel by remember { mutableStateOf(false) }
    var info by remember { mutableStateOf(true) }
    var guideOpen by remember { mutableStateOf(false) }
    // Stage 5: the menu of the running recording (`14` 4.10 «Nimmt auf»).
    var recordMenu by remember { mutableStateOf(false) }
    // Every key is a sign of life: the controls and the banner stay a while after the last one.
    var touched by remember { mutableIntStateOf(0) }
    val channel = state.channel?.let { state.shown(it) }
    val error = state.error ?: LiveError.Gone.takeIf { ui.missing }
    // The channel list or the guide is open over the picture: an error waits behind it, the focus stays.
    val covered = panel || guideOpen
    // Where the focus belongs while nothing is open: the picture, or the first button of the error picture.
    val start = when {
        error == null -> LivePlayerKeys.SURFACE
        // A channel whose sources are off: trying again does not help, «Anderer Sender» first.
        switchedOff(channel, error) -> LivePlayerKeys.OTHER
        error in RETRYABLE -> LivePlayerKeys.RETRY
        error in LIMITS || error == LiveError.RightRevoked -> LivePlayerKeys.LEAVE
        // Not allowed, source refused, gone, not playable: «Anderer Sender» first.
        else -> LivePlayerKeys.OTHER
    }
    // While nothing else is open, OK on the picture belongs to the notice of a reminder: it says so.
    val reminderSwitches = reminderChannel?.let { watchLabel(it) }.takeIf { !controls && !panel && !guideOpen && error == null }
    val list = state.list.ifEmpty { ui.zap }
    val shift = state.shift
    val resources = LocalResources.current
    // LD-10 (stage 4): the second press of a switch key, and the key whose press is spent.
    val guard = remember { LiveSwitchGuard(now) }
    var spentKey by remember { mutableStateOf<Key?>(null) }
    val scrub = remember { Scrub() }
    var scrubStart by remember { mutableLongStateOf(0L) }
    var scrubbed by remember { mutableIntStateOf(0) }
    // Where playback stands in the buffer, again and again while the controls show it.
    val position by produceState<LivePosition?>(null, controls, shift.enabled, state.picture) {
        value = if (shift.enabled) events.position() else null
        while (controls && shift.enabled) {
            delay(TICK_MS)
            value = events.position()
        }
    }

    /**
     * A key that switches (channel ±, ↑/↓, LAST_CHANNEL, a number, the media keys) towards
     * [channelId]: from a shifted position the first press asks with a hint, a second new press of
     * the same choice within 3 s switches; a repeat confirms nothing.
     */
    fun switchKey(channelId: Long, repeat: Boolean, key: Key?, go: () -> Unit) {
        val asks = ui.ask && events.shifted()
        when (guard.press(channelId, repeat, asks)) {
            LiveSwitchGuard.Verdict.Switch -> {
                if (asks) spentKey = key
                go()
            }
            LiveSwitchGuard.Verdict.Ask -> {
                spentKey = key
                // The hint takes the place of the banner, never over «Jetzt».
                info = false
                toasts?.show(switchHint(resources, shift.paused, events.position()?.behindMs ?: 0))
            }
            LiveSwitchGuard.Verdict.Ignore -> Unit
        }
    }

    fun zapBy(direction: Int, repeat: Boolean, key: Key?) {
        val target = LiveRules.step(state.list, state.channel?.id, direction)?.channel
        if (target == null) events.onZapConfirmed(direction) else switchKey(target.id, repeat, key) { events.onZapConfirmed(direction) }
    }

    fun spool(direction: Int, repeat: Boolean, at: Long) {
        val p = events.position() ?: return
        if (scrub.targetMs == null) scrubStart = p.startMs
        if (scrub.step(direction, at, p.positionMs - scrubStart, p.liveMs - scrubStart, repeat)) scrubbed++
    }

    fun commitScrub() {
        scrub.commit()?.let { events.onSeekTo(scrubStart + it) }
        scrubbed++
    }
    // Where the channel list starts: on the chosen channel; it may not be in this list, or the list
    // is empty, then on «Liste: …». Read when it opens: a button that did not recompose since holds
    // an older [openPanel].
    val listStart by rememberUpdatedState(list.firstOrNull { it.id == channel?.id }?.let { LivePlayerKeys.zap(it.id) } ?: LivePlayerKeys.LIST_CHOICE)
    val numbers = rememberNumberInput({ ui.all.ifEmpty { list } }) { channel -> switchKey(channel.id, repeat = false, key = null) { events.onSelect(channel) } }
    val reminderOk = onReminder != null && reminderSwitches != null && !numbers.active
    val reportReminderOk by rememberUpdatedState(onReminderOk)
    LaunchedEffect(reminderOk) { reportReminderOk(reminderOk) }
    DisposableEffect(Unit) { onDispose { reportReminderOk(false) } }

    // The banner of the new channel at every switch (`14` 4.10: 5 s).
    LaunchedEffect(channel?.id) { info = true }
    // The sound needs a transcode the server cannot run: the banner says so once it is known.
    LaunchedEffect(state.audioOmitted) { if (state.audioOmitted) info = true }
    // A fallback source (stage 3): the banner shows its sign «Ersatzquelle» for a while (mockup `tvpPhase`).
    LaunchedEffect(state.fallback) { if (state.fallback) info = true }
    // Whatever switches channels is open: the heartbeat says so (`zapUiOpen`), the server preloads again.
    val zapUi = panel || controls || guideOpen
    LaunchedEffect(zapUi) { events.onZapUi(zapUi) }
    LaunchedEffect(info, panel) {
        if (info && !panel) events.onBanner()
        if (!info || panel) return@LaunchedEffect
        delay(LiveRules.BANNER_MS)
        info = false
    }
    // Paused, or while spooling, the controls stay (mockup: the bar of a pause does not hide).
    LaunchedEffect(controls, touched, autoHide, shift.paused, scrubbed) {
        if (!controls || !autoHide || shift.paused || scrub.targetMs != null) return@LaunchedEffect
        delay(CONTROLS_MS)
        controls = false
        focus.focus(LivePlayerKeys.SURFACE)
    }

    // The bar spools once the presses stop (Scrub: not on every step).
    LaunchedEffect(scrubbed) {
        if (scrub.targetMs == null) return@LaunchedEffect
        delay(Scrub.COMMIT_MS)
        commitScrub()
    }

    fun showControls() {
        controls = true
        panel = false
        info = false
        // With a buffer the focus is on «Anhalten» (`14` 4.13), else on the channel list.
        focus.focus(if (shift.enabled) LivePlayerKeys.PAUSE else LivePlayerKeys.LIST)
    }

    fun togglePause() {
        // Pausing shows the controls, and they stay while paused.
        if (shift.enabled && !shift.paused && !controls && error == null) showControls()
        events.onTogglePause()
    }

    fun hide() {
        controls = false
        panel = false
        focus.focus(start)
    }

    fun openGuide() {
        if (guide == null) return
        guideOpen = true
        controls = false
        panel = false
        info = false
    }

    fun openPanel() {
        panel = true
        controls = false
        info = false
        focus.focus(listStart)
    }

    if (remoteKeys != null) {
        OnRemoteKey(remoteKeys) { key ->
            touched++
            when (key) {
                RemoteKey.Next -> zapBy(1, repeat = false, key = null)
                RemoteKey.Previous -> zapBy(-1, repeat = false, key = null)
                RemoteKey.Stop -> events.onBack()
                // Stage 4: pause and spool in the own buffer; without one the controller says why.
                RemoteKey.PlayPause, RemoteKey.Play, RemoteKey.Pause -> if (error == null && state.channel != null) {
                    if (key == RemoteKey.PlayPause || (key == RemoteKey.Play) == shift.paused) togglePause()
                }
                // ⏪ and ⏩ spool like the video player (`14` 4.7 «wie heute»): growing steps, the
                // controls show, one jump when the presses stop. Without a buffer the controller says why.
                RemoteKey.Rewind, RemoteKey.FastForward -> if (error == null) {
                    val direction = if (key == RemoteKey.FastForward) 1 else -1
                    if (shift.enabled && state.picture) {
                        if (!controls) showControls()
                        spool(direction, repeat = false, at = now())
                    } else {
                        events.onSeekBy(direction * SPOOL_S)
                    }
                }
            }
        }
    }
    fun recordPressed() {
        when (record) {
            LiveRecordButton.Hidden -> Unit
            is LiveRecordButton.Recording -> recordMenu = true
            else -> events.onRecord()
        }
    }
    // The key RECORD (`14` 4.13): only with the right «Aufnahmen» (the ● shows), else it does nothing.
    if (remoteKeys != null) OnRecordKey(remoteKeys, enabled = record != LiveRecordButton.Hidden && error == null && !guideOpen) { recordPressed() }
    BackHandler(enabled = numbers.active || panel || controls) {
        when {
            numbers.active -> numbers.cancel()
            else -> hide()
        }
    }

    Box(
        modifier
            .fillMaxSize()
            .background(c.bg)
            .onPreviewKeyEvent { event ->
                if (guideOpen) return@onPreviewKeyEvent false
                if (event.type == KeyEventType.KeyDown && event.key == Key.Guide && guide != null) {
                    openGuide()
                    return@onPreviewKeyEvent true
                }
                // Only a new press counts (LD-10): the repeats of a press that asked or answered do nothing.
                if (event.type == KeyEventType.KeyDown) {
                    if (event.nativeKeyEvent.repeatCount == 0) {
                        spentKey = null
                    } else if (spentKey == event.key) {
                        return@onPreviewKeyEvent true
                    }
                }
                val reminder = onReminder
                if (reminder != null && event.type == KeyEventType.KeyDown && !controls && !panel && error == null && !numbers.active &&
                    (event.key == Key.DirectionCenter || event.key == Key.Enter || event.key == Key.NumPadEnter)
                ) {
                    reminder()
                    return@onPreviewKeyEvent true
                }
                playerKey(
                    event, state, error, numbers, controls, panel, events,
                    onTouch = { touched++ }, onControls = ::showControls, onPanel = ::openPanel, onInfo = { info = !info }, onHide = ::hide,
                    onZap = { direction, repeat -> zapBy(direction, repeat, event.key) },
                    onLast = { repeat -> switchKey(LAST_CHANNEL_CHOICE, repeat, event.key, events::onLast) },
                )
            },
    ) {
        // The picture only with a picture of this tune: never the frozen picture of the channel before.
        if (state.picture && error == null) surface()
        Box(
            Modifier
                .fillMaxSize()
                // Only while nothing else shows: a focus on the picture behind a menu would be invisible.
                .focusProperties { canFocus = error == null && !controls && !panel && !guideOpen }
                .focusKey(focus, LivePlayerKeys.SURFACE)
                .testTag(LivePlayerKeys.SURFACE)
                .semantics {
                    contentDescription = channel?.name.orEmpty()
                    if (onReminder != null && reminderSwitches != null) {
                        onClick(label = reminderSwitches) {
                            onReminder()
                            true
                        }
                    }
                }
                .focusable(),
        )
        if (error == null && channel != null) Loading(state, now, Modifier.align(Alignment.Center))
        if (error != null && !covered) {
            ErrorPicture(channel, error, state.retryInSeconds, server, focus, events, onOther = ::openPanel, modifier = Modifier.align(Alignment.Center))
        }
        if (info && error == null && channel != null && !panel) {
            Banner(channel, ui.nowNext?.takeIf { it.id == channel.id }, server, state.audioOmitted, state.fallback, shift.refusal == LiveShiftRefusal.Unavailable, Modifier.align(Alignment.BottomStart).padding(start = TvDimens.safeX, bottom = TvDimens.safeY), recording = record as? LiveRecordButton.Recording)
        }
        if (controls && error == null) {
            val bar = position?.takeIf { shift.enabled }
            Controls(
                focus, events, onPanel = ::openPanel, onInfo = { info = !info }, onGuide = if (guide != null) ::openGuide else null, record = record, onRecord = ::recordPressed,
                shift = if (shift.enabled) {
                    ShiftControls(
                        shift = shift,
                        position = bar,
                        programme = ui.nowNext?.takeIf { it.id == channel?.id },
                        target = scrub.targetMs?.takeIf { scrubbed >= 0 }?.let { scrubStart + it } ?: shift.seekingMs,
                        seeking = scrub.targetMs == null && shift.seekingMs != null,
                        onSpool = ::spool,
                        onToggle = { if (scrub.targetMs != null) commitScrub() else togglePause() },
                        onPause = ::togglePause,
                    )
                } else {
                    null
                },
                modifier = Modifier.align(Alignment.BottomCenter),
            )
        }
        if (panel) {
            ZapPanel(list, state, ui.list, server, focus, events, onClose = ::hide, modifier = Modifier.align(Alignment.CenterStart))
        }
        NumberBox(numbers, ui.all.ifEmpty { list }, server, Modifier.align(Alignment.TopEnd).padding(top = TvDimens.safeY, end = TvDimens.safeX).testTag(LiveKeys.NUMBER))
        if (guideOpen && guide != null) {
            Box(Modifier.fillMaxSize().testTag(LivePlayerKeys.GUIDE_OVERLAY)) {
                guide {
                    guideOpen = false
                    focus.focus(if (controls) LivePlayerKeys.GUIDE else start)
                }
            }
        }
    }
    if (recordMenu && record is LiveRecordButton.Recording) {
        RecordingMenu(record.recording, now(), events, onClose = {
            recordMenu = false
            focus.restore()
        })
    }
    // LD-10 for a channel chosen from a list (stage 4): the question as a dialog over the picture.
    ui.question?.let { asked -> SwitchQuestion(asked, shift.paused, events.position()?.behindMs ?: 0, events::onAnswer) }
    // Closed, the focus goes back to what asked (`14` 5), or to the picture when that is gone.
    var asking by remember { mutableStateOf(false) }
    LaunchedEffect(ui.question != null) {
        if (ui.question != null) {
            asking = true
        } else if (asking) {
            asking = false
            focus.restore()
        }
    }
    // A new error picture: its first button, not the button the last picture had. It takes the place
    // of the controls, so the first Back leaves the player. Behind the channel list or the guide it
    // waits: closing them leads to its button ([hide]).
    LaunchedEffect(error) {
        if (error != null) {
            controls = false
            if (!covered) focus.focus(start)
        }
    }
    focus.StartFocus(start, error.takeUnless { covered })
}

/** A key of the player (mockup `tvpKey`): `true` when taken. */
private fun playerKey(
    event: KeyEvent,
    state: LiveState,
    error: LiveError?,
    numbers: NumberInput,
    controls: Boolean,
    panel: Boolean,
    events: LivePlayerEvents,
    onTouch: () -> Unit,
    onControls: () -> Unit,
    onPanel: () -> Unit,
    onInfo: () -> Unit,
    onHide: () -> Unit,
    onZap: (direction: Int, repeat: Boolean) -> Unit,
    onLast: (repeat: Boolean) -> Unit,
): Boolean {
    if (event.type != KeyEventType.KeyDown) return false
    onTouch()
    val repeat = event.nativeKeyEvent.repeatCount > 0
    digitOf(event)?.let { digit ->
        // From a shifted position a held digit counts once (LD-10).
        if (!repeat || !events.shifted()) numbers.digit(digit)
        return true
    }
    when (event.key) {
        Key.ChannelUp -> {
            onZap(1, repeat)
            return true
        }
        Key.ChannelDown -> {
            onZap(-1, repeat)
            return true
        }
        Key.LastChannel -> {
            onLast(repeat)
            return true
        }
        Key.Info -> {
            onInfo()
            return true
        }
        Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> if (numbers.active) {
            if (!repeat) numbers.commit()
            return true
        }
        else -> Unit
    }
    // With the channel list open: ← and → close it, the rest is its own (↑/↓ through the rows, OK).
    if (panel) {
        if (event.key == Key.DirectionLeft || event.key == Key.DirectionRight) {
            onHide()
            return true
        }
        return false
    }
    if (controls || error != null || state.channel == null) return false
    return when (event.key) {
        // E-28-57 (A): ↑/↓ without visible controls = channel ±.
        Key.DirectionUp -> {
            onZap(1, repeat)
            true
        }
        Key.DirectionDown -> {
            onZap(-1, repeat)
            true
        }
        Key.DirectionLeft -> {
            onPanel()
            true
        }
        Key.DirectionRight -> {
            onInfo()
            true
        }
        Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> {
            onControls()
            true
        }
        else -> false
    }
}

/** The loading picture of a switch (`14` 4.11) and the stall of a running picture. */
@Composable
private fun Loading(state: LiveState, now: () -> Long, modifier: Modifier) {
    val channel = state.channel ?: return
    if (state.picture) {
        if (state.reconnecting) TvBusy(stringResource(R.string.live_player_reconnecting), modifier.testTag(LivePlayerKeys.LOADING))
        return
    }
    val elapsed by produceState(now() - state.since, state.since, state.picture) {
        while (true) {
            value = now() - state.since
            if (value >= LiveRules.SLOW_MS) break
            delay(TICK_MS)
        }
    }
    when (LiveRules.loading(elapsed)) {
        LiveLoading.Quiet -> Unit
        LiveLoading.Spinner -> TvBusy(stringResource(R.string.live_player_loading, channel.name), modifier.testTag(LivePlayerKeys.LOADING))
        LiveLoading.Slow -> {
            val reason = state.startingReason?.let { startingText(it) }
            TvBusy(listOfNotNull(stringResource(R.string.live_player_slow), reason).joinToString(" "), modifier.testTag(LivePlayerKeys.LOADING))
        }
    }
}

@Composable
private fun startingText(reason: LiveStartingReason): String? = when (reason) {
    LiveStartingReason.CONNECTING -> stringResource(R.string.live_player_starting_connecting)
    LiveStartingReason.WAITING_PICTURE -> stringResource(R.string.live_player_starting_waiting_picture)
    LiveStartingReason.WAITING_TRANSCODE -> stringResource(R.string.live_player_starting_waiting_transcode)
    LiveStartingReason.FIRST_SEGMENT -> stringResource(R.string.live_player_starting_first_segment)
    LiveStartingReason.RETRYING -> stringResource(R.string.live_player_starting_retrying)
    LiveStartingReason.UNKNOWN_DEFAULT_OPEN_API -> null
}

/**
 * The info banner (`NowNextBanner`, `14` 4.10): number, logo, name, Jetzt and Danach («Keine
 * Programmdaten» in stage 1a); the quiet notes «Dieser Sender hat keinen Ton.» and, when the sound
 * needs a transcode the server cannot run ([audioOmitted]), «Der Ton dieses Senders braucht eine Umwandlung …».
 * Since stage 3 the sign «Ersatzquelle» beside the name while the stream plays from a fallback
 * source ([fallback], `14` 4.12; mockup `tvpBannerHtml`: a quiet mark, no frame, no address).
 */
@Composable
private fun Banner(channel: LiveChannel, nowNext: LiveChannel?, server: HttpUrl?, audioOmitted: Boolean, fallback: Boolean, shiftUnavailable: Boolean, modifier: Modifier, recording: LiveRecordButton.Recording? = null) {
    val c = SlouchcatTheme.colors
    Column(
        modifier
            .widthIn(max = TvDimens.Browse.ProfileList)
            .background(SlouchcatTokens.Color.Scrim.Solid, RoundedCornerShape(TvDimens.radiusPanel))
            .padding(horizontal = TvDimens.l, vertical = TvDimens.m)
            .testTag(LivePlayerKeys.BANNER)
            .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        verticalArrangement = Arrangement.spacedBy(TvDimens.s),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.m), verticalAlignment = Alignment.CenterVertically) {
            channel.number?.let { Text(it.toString(), style = TvType.h1, color = c.tx) }
            ChannelLogo(channel, server, TvDimens.Browse.ProfileAvatar)
            Text(channel.name, style = TvType.h2, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
            if (fallback) FallbackSign()
            // Stage 5: the own recording of this channel (`14` 4.10 «Abzeichen ● nimmt auf»).
            if (recording != null) RecordingSign(stringResource(R.string.live_rec_recording), Modifier.testTag(LivePlayerKeys.RECORDING_SIGN))
            if (channel.status == LiveChannelStatus.Disturbed) StateLine(channel)
        }
        // A channel without its confirmation or with its source off does not play: who can change it, in
        // place of Jetzt and Danach.
        val blocking = channel.status?.takeIf { it.blocks }
        if (blocking != null) BlockedLine(blocking) else BannerNowNext(nowNext ?: channel)
        if (channel.noAudio == true) Text(stringResource(R.string.live_player_noAudio), style = TvType.body, color = c.tx2)
        if (audioOmitted) Text(stringResource(R.string.live_player_audioOmitted), style = TvType.body, color = c.tx2, modifier = Modifier.testTag(LivePlayerKeys.AUDIO_OMITTED))
        // Stage 4: the buffer is off for now (no room, the location missing): «Zurückspulen ist gerade nicht möglich.»
        if (shiftUnavailable) Text(stringResource(R.string.live_errors_timeshiftUnavailable), style = TvType.body, color = c.tx2, modifier = Modifier.testTag(LivePlayerKeys.SHIFT_UNAVAILABLE))
    }
}

/** Jetzt with its progress and Danach of the banner (since stage 2, `14` 4.10: «Jetzt 20:10–22:00 Happy Day»). */
@Composable
private fun BannerNowNext(channel: LiveChannel) {
    val c = SlouchcatTheme.colors
    val running = channel.now
    val next = channel.next
    Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.m), verticalAlignment = Alignment.CenterVertically) {
        Text(stringResource(R.string.live_epg_now).uppercase(), style = TvType.section, color = c.tx2)
        if (running == null) {
            Text(stringResource(R.string.live_epg_none), style = TvType.large, color = c.tx2)
        } else {
            Text(programmeRange(running), style = TvType.large, color = c.tx2, maxLines = 1)
            Text(running.title, style = TvType.largeStrong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
        }
    }
    if (running != null) running.progressAt(rememberNow())?.let { ProgressBar(it, TvDimens.Browse.ProfileList / 2) }
    if (next != null) {
        Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.m), verticalAlignment = Alignment.CenterVertically) {
            Text(stringResource(R.string.live_epg_next).uppercase(), style = TvType.section, color = c.tx2)
            Text(clockText(next.start), style = TvType.large, color = c.tx2, maxLines = 1)
            Text(next.title, style = TvType.large, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
        }
    }
}

/**
 * «↻ Ersatzquelle» of the banner: the symbol and the word in the quiet colour of the info. A screen
 * reader hears it once from the toast, not again from the banner, a polite live region that opens
 * with it: the sign itself is silent.
 */
@Composable
private fun FallbackSign(modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Row(
        modifier.clearAndSetSemantics { testTag = LivePlayerKeys.FALLBACK },
        horizontalArrangement = Arrangement.spacedBy(TvDimens.xs),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TvIcon(SlouchcatIcon.Refresh, TvDimens.Browse.Icon, tint = c.tx2)
        Text(stringResource(R.string.live_player_fallbackBadge), style = TvType.label, color = c.tx2, maxLines = 1)
    }
}

/** What the controls show of the time shift (stage 4); `null` without a buffer. */
private class ShiftControls(
    val shift: LiveShift,
    val position: LivePosition?,
    val programme: LiveChannel?,
    val target: Long?,
    val seeking: Boolean,
    val onSpool: (Int, Boolean, Long) -> Unit,
    val onToggle: () -> Unit,
    val onPause: () -> Unit,
)

/**
 * The controls at the bottom (OK, `tvpBarHtml` without recording): channel −, LIVE, channel +,
 * list, info; with the session's buffer (stage 4) the bar «Zeitversatz» above them and −10 s,
 * pause, +10 s between the channel buttons, the sign of the position leading back to live.
 */
@Composable
private fun Controls(focus: com.slouchcat.app.tv.ui.FocusMemory, events: LivePlayerEvents, onPanel: () -> Unit, onInfo: () -> Unit, onGuide: (() -> Unit)?, shift: ShiftControls?, modifier: Modifier, record: LiveRecordButton = LiveRecordButton.Hidden, onRecord: () -> Unit = {}) {
    // With the bar of the time shift a fixed dark ground under it, faded in above (like the video
    // player's `ShadeStrong`), so its texts and track stay readable on a bright picture.
    Column(modifier.fillMaxWidth()) {
        if (shift != null) {
            Box(Modifier.fillMaxWidth().height(TvDimens.safeY * 2).background(Brush.verticalGradient(listOf(SlouchcatTokens.Tv.Color.ShadeNone, SlouchcatTokens.Tv.Color.ShadeStrong))))
        }
        ControlsGround(focus, events, onPanel, onInfo, onGuide, shift, record, onRecord)
    }
}

@Composable
private fun ControlsGround(focus: com.slouchcat.app.tv.ui.FocusMemory, events: LivePlayerEvents, onPanel: () -> Unit, onInfo: () -> Unit, onGuide: (() -> Unit)?, shift: ShiftControls?, record: LiveRecordButton, onRecord: () -> Unit) {
    Column(
        Modifier
            .fillMaxWidth()
            // ShadeStrong also without a buffer (stage 5, `14` 6.12): the ● and its words stay ≥ 4.5:1 on a bright picture.
            .background(SlouchcatTokens.Tv.Color.ShadeStrong)
            .padding(horizontal = TvDimens.safeX, vertical = TvDimens.safeY)
            .testTag(LivePlayerKeys.CONTROLS)
            // ↑ and ↓ stay in the controls (the picture behind them takes no focus while they show).
            .focusProperties { onExit = { if (requestedFocusDirection == FocusDirection.Up || requestedFocusDirection == FocusDirection.Down) cancelFocusChange() } }
            .focusGroup(),
        verticalArrangement = Arrangement.spacedBy(TvDimens.m),
    ) {
        val position = shift?.position
        if (shift != null && position != null) {
            LiveSeekBar(position, shift.shift.paused, shift.shift.maxMinutes, shift.programme, focus, shift.target, shift.seeking, shift.onSpool, shift.onToggle)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
            ControlButtons(focus, events, onPanel, onInfo, onGuide, shift, record, onRecord)
        }
    }
}

@Composable
private fun androidx.compose.foundation.layout.RowScope.ControlButtons(
    focus: com.slouchcat.app.tv.ui.FocusMemory,
    events: LivePlayerEvents,
    onPanel: () -> Unit,
    onInfo: () -> Unit,
    onGuide: (() -> Unit)?,
    shift: ShiftControls?,
    record: LiveRecordButton,
    onRecord: () -> Unit,
) {
        IconAction(SlouchcatIcon.Prev.vector, stringResource(R.string.live_player_previousChannel), onClick = { events.onZap(-1) }, modifier = Modifier.focusKey(focus, LivePlayerKeys.PREVIOUS).testTag(LivePlayerKeys.PREVIOUS))
        if (shift != null) {
            NumberAction(SlouchcatIcon.Rew.vector, stringResource(R.string.player_chrome_back10), SPOOL_S.toString(), onClick = { events.onSeekBy(-SPOOL_S) }, modifier = Modifier.focusKey(focus, LivePlayerKeys.BACK10).testTag(LivePlayerKeys.BACK10))
            val paused = shift.shift.paused
            IconAction(
                if (paused) SlouchcatIcon.Play.vector else SlouchcatIcon.Pause.vector,
                stringResource(if (paused) R.string.player_play else R.string.player_pause),
                onClick = shift.onPause,
                modifier = Modifier.focusKey(focus, LivePlayerKeys.PAUSE).testTag(LivePlayerKeys.PAUSE),
            )
            NumberAction(SlouchcatIcon.Fwd.vector, stringResource(R.string.player_chrome_forward10), SPOOL_S.toString(), onClick = { events.onSeekBy(SPOOL_S) }, modifier = Modifier.focusKey(focus, LivePlayerKeys.FORWARD10).testTag(LivePlayerKeys.FORWARD10))
        }
        IconAction(SlouchcatIcon.Next.vector, stringResource(R.string.live_player_nextChannel), onClick = { events.onZap(1) }, modifier = Modifier.focusKey(focus, LivePlayerKeys.NEXT).testTag(LivePlayerKeys.NEXT))
        if (shift != null) ShiftPill(shift.position, shift.shift.paused, focus, onLive = events::onToLive) else LivePill()
        Box(Modifier.weight(1f))
        RecordButton(record, focus, onRecord)
        TvButton(stringResource(R.string.live_player_channelList), onClick = onPanel, icon = SlouchcatIcon.List.vector, modifier = Modifier.focusKey(focus, LivePlayerKeys.LIST).testTag(LivePlayerKeys.LIST))
        if (onGuide != null) TvButton(stringResource(R.string.live_tabs_guide), onClick = onGuide, icon = SlouchcatIcon.Grid.vector, modifier = Modifier.focusKey(focus, LivePlayerKeys.GUIDE).testTag(LivePlayerKeys.GUIDE))
        TvButton(stringResource(R.string.live_player_info), onClick = onInfo, icon = SlouchcatIcon.Info.vector, modifier = Modifier.focusKey(focus, LivePlayerKeys.INFO).testTag(LivePlayerKeys.INFO))
}

/**
 * «● LIVE» (`LiveIndicator` at the live edge, `14` 4.6 and 6.6), the same pill as on the phone:
 * filled dark, the dot in `live.record.base`, the word in `text.primary`; the screen reader says «Live».
 */
@Composable
internal fun LivePill(modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val label = stringResource(R.string.live_player_liveLabel)
    Row(
        modifier
            .background(SlouchcatTokens.Color.Scrim.Solid, CircleShape)
            .padding(horizontal = TvDimens.m, vertical = TvDimens.xs)
            .testTag(LivePlayerKeys.LIVE)
            .clearAndSetSemantics { contentDescription = label },
        horizontalArrangement = Arrangement.spacedBy(TvDimens.s),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(TvDimens.s + TvDimens.xs).background(SlouchcatTokens.Color.Live.Record.Base, CircleShape))
        Text(stringResource(R.string.live_player_live), style = TvType.label, color = c.tx)
    }
}


/**
 * The channel list over the picture (`ChannelZapList`, `14` 6.4 TV: a column on the left): the list
 * it zaps through with its choice at the top, the current channel marked and focused; OK switches
 * and closes, ← → and Back close. The picture plays on behind it (one player).
 */
@Composable
private fun ZapPanel(
    channels: List<LiveChannel>,
    player: LiveState,
    list: LiveZapList,
    server: HttpUrl?,
    focus: com.slouchcat.app.tv.ui.FocusMemory,
    events: LivePlayerEvents,
    onClose: () -> Unit,
    modifier: Modifier,
) {
    val c = SlouchcatTheme.colors
    val current = player.channel
    val state = rememberLazyListState(initialFirstVisibleItemIndex = channels.indexOfFirst { it.id == current?.id }.coerceAtLeast(0))
    val scope = rememberCoroutineScope()
    val title = stringResource(R.string.live_player_channelList)
    Column(
        modifier
            .width(TvDimens.Menu.Width + TvDimens.Settings.Pane / 2)
            .fillMaxHeight()
            .background(c.elev)
            .padding(start = TvDimens.safeX, end = TvDimens.l, top = TvDimens.safeY)
            .testTag(LivePlayerKeys.PANEL)
            .semantics { paneTitle = title }
            .focusProperties { onExit = { cancelFocusChange() } }
            .focusGroup()
            .onPreviewKeyEvent { event ->
                if (event.type != KeyEventType.KeyDown || (event.key != Key.ChannelUp && event.key != Key.ChannelDown)) return@onPreviewKeyEvent false
                val index = channels.indexOfFirst { focus.last == LivePlayerKeys.zap(it.id) }
                val target = channels.getOrNull((index + if (event.key == Key.ChannelDown) PAGE_ROWS else -PAGE_ROWS).coerceIn(0, (channels.size - 1).coerceAtLeast(0)))
                if (target != null) {
                    scope.launch {
                        state.scrollToItem(channels.indexOf(target))
                        focus.focus(LivePlayerKeys.zap(target.id))
                    }
                }
                true
            },
        verticalArrangement = Arrangement.spacedBy(TvDimens.m),
    ) {
        Text(title, style = TvType.h2, color = c.tx, modifier = Modifier.semantics { heading() })
        TvButton(
            stringResource(R.string.live_player_listOf, zapListName(list)),
            onClick = events::onCycleList,
            icon = SlouchcatIcon.Sort.vector,
            kind = TvButtonKind.Ghost,
            small = true,
            modifier = Modifier.focusKey(focus, LivePlayerKeys.LIST_CHOICE).testTag(LivePlayerKeys.LIST_CHOICE),
        )
        if (channels.isEmpty()) {
            Text(stringResource(R.string.live_player_listEmpty), style = TvType.body, color = c.tx2)
        } else {
            LazyColumn(state = state, contentPadding = PaddingValues(bottom = TvDimens.safeY), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
                itemsIndexed(channels, key = { _, entry -> entry.id }) { _, entry ->
                    // The chosen channel as the session knows it; after a failed start it does not play.
                    val channel = player.shown(entry)
                    val chosen = channel.id == current?.id
                    val playing = player.plays(entry)
                    val label = listOfNotNull(
                        watchLabel(channel),
                        stringResource(R.string.live_player_current).takeIf { playing },
                        stringResource(R.string.live_channels_myChannels).takeIf { channel.favorite },
                    ).joinToString(", ")
                    ChannelRow(
                        channel = channel,
                        server = server,
                        onClick = {
                            onClose()
                            if (!chosen) events.onPick(channel)
                        },
                        number = channel.number?.toString(),
                        current = chosen,
                        label = label,
                        modifier = Modifier.focusKey(focus, LivePlayerKeys.zap(channel.id)).testTag(LivePlayerKeys.zap(channel.id)),
                    )
                }
            }
        }
    }
}

/** The error pictures (`14` 4.12): logo and name, one sentence, at most two buttons; the focus on the first. */
@Composable
private fun ErrorPicture(
    channel: LiveChannel?,
    error: LiveError,
    retryIn: Int?,
    server: HttpUrl?,
    focus: com.slouchcat.app.tv.ui.FocusMemory,
    events: LivePlayerEvents,
    onOther: () -> Unit,
    modifier: Modifier,
) {
    val c = SlouchcatTheme.colors
    val name = channel?.name.orEmpty()
    // The start of a channel whose sources are off ends as the server ends it (Z-7c): the picture says
    // the words of the channel's state, as the web (`14` 18), not «… versucht es weiter».
    val off = switchedOff(channel, error)
    val text = when (error) {
        LiveError.Unreachable -> stringResource(R.string.live_errors_unreachable, name)
        LiveError.NotPermitted -> stringResource(R.string.live_errors_notPermitted)
        LiveError.SourceRefused -> stringResource(R.string.live_errors_sourceRefused)
        LiveError.Busy -> stringResource(R.string.live_errors_busy)
        LiveError.StreamLimit -> stringResource(R.string.player_streamLimit_bodyUnknown)
        LiveError.WatchLimit -> stringResource(R.string.player_watchLimit_bodyUnknown)
        LiveError.Gone -> stringResource(if (channel == null) R.string.live_errors_gone else R.string.live_errors_unavailable)
        LiveError.RightRevoked -> stringResource(R.string.live_errors_rightRevoked)
        LiveError.NotPlayable -> stringResource(R.string.live_errors_notPlayable)
        LiveError.TranscodeOff -> stringResource(R.string.live_errors_transcodeOff)
        LiveError.Network -> stringResource(R.string.app_state_offline)
        LiveError.Failed -> stringResource(R.string.live_errors_failed)
    }
    Column(
        modifier
            .widthIn(max = TvDimens.Browse.ProfileList)
            .padding(TvDimens.safeX)
            .testTag(LivePlayerKeys.ERROR)
            .semantics(mergeDescendants = false) { liveRegion = LiveRegionMode.Assertive },
        verticalArrangement = Arrangement.spacedBy(TvDimens.l),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (channel != null) ChannelLogo(channel, server, TvDimens.Settings.Avatar)
        if (channel != null) Text(channel.name, style = TvType.h2, color = c.tx, modifier = Modifier.semantics { heading() })
        val title = when (error) {
            LiveError.StreamLimit -> stringResource(R.string.player_streamLimit_title)
            LiveError.WatchLimit -> stringResource(R.string.player_watchLimit_title)
            else -> null
        }
        if (title != null) Text(title, style = TvType.largeStrong, color = c.tx)
        if (error == LiveError.NotPermitted) TvIcon(SlouchcatIcon.Lock, TvDimens.Browse.Icon, tint = c.tx2)
        if (off) {
            val status = LiveChannelStatus.SourceOff
            TvIcon(status.icon, TvDimens.Browse.Icon, tint = c.tx2)
            Text(
                blockedText(status),
                style = TvType.large,
                color = c.tx2,
                textAlign = TextAlign.Center,
                modifier = Modifier.testTag(LivePlayerKeys.SWITCHED_OFF),
            )
        } else {
            Text(text, style = TvType.large, color = c.tx2, textAlign = TextAlign.Center)
        }
        if (retryIn != null && error == LiveError.Unreachable && !off) Text(stringResource(R.string.live_player_retryIn, retryIn.toString()), style = TvType.body, color = c.tx2)
        Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            val retry = @Composable { primary: Boolean ->
                TvButton(stringResource(R.string.live_errors_retry), onClick = events::onRetry, icon = SlouchcatIcon.Refresh.vector, kind = if (primary) TvButtonKind.Primary else TvButtonKind.Standard, modifier = Modifier.focusKey(focus, LivePlayerKeys.RETRY).testTag(LivePlayerKeys.RETRY))
            }
            val other = @Composable { primary: Boolean ->
                TvButton(stringResource(R.string.live_errors_otherChannel), onClick = onOther, icon = SlouchcatIcon.List.vector, kind = if (primary) TvButtonKind.Primary else TvButtonKind.Standard, modifier = Modifier.focusKey(focus, LivePlayerKeys.OTHER).testTag(LivePlayerKeys.OTHER))
            }
            when (error) {
                LiveError.Unreachable, LiveError.Failed -> if (off) {
                    other(true)
                } else {
                    retry(true)
                    other(false)
                }
                LiveError.SourceRefused -> {
                    other(true)
                    retry(false)
                }
                LiveError.Busy, LiveError.Network -> retry(true)
                // «Erneut versuchen» would never help: the administrator has to allow the source first.
                LiveError.NotPermitted, LiveError.Gone, LiveError.NotPlayable, LiveError.TranscodeOff -> other(true)
                LiveError.StreamLimit, LiveError.WatchLimit -> TvButton(stringResource(R.string.live_errors_back), onClick = events::onBack, icon = SlouchcatIcon.Back.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusKey(focus, LivePlayerKeys.LEAVE).testTag(LivePlayerKeys.LEAVE))
                LiveError.RightRevoked -> TvButton(stringResource(R.string.live_errors_toStart), onClick = events::onHome, icon = SlouchcatIcon.Home.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusKey(focus, LivePlayerKeys.LEAVE).testTag(LivePlayerKeys.LEAVE))
            }
        }
    }
}

/**
 * The ● of the controls (`14` 4.10 and 6.12, mockup `tvpBarHtml` `pl-rec`): «● Aufnehmen» framed
 * (LD-04), «● Geplant» filled light (LD-01), «● Nimmt auf · 0:29» filled in `live.record` with the
 * text in `live.record.on` (its menu); in focus light with dark text, as every control. Nothing
 * without the right «Aufnahmen».
 */
@Composable
private fun RecordButton(record: LiveRecordButton, focus: com.slouchcat.app.tv.ui.FocusMemory, onRecord: () -> Unit) {
    val c = SlouchcatTheme.colors
    val elapsed = (record as? LiveRecordButton.Recording)?.let { timecode((rememberNow(tickMs = RECORD_TICK_MS) - it.recording.start).coerceAtLeast(0)) }
    val text = when (record) {
        LiveRecordButton.Hidden -> return
        LiveRecordButton.Record -> stringResource(R.string.live_rec_record)
        is LiveRecordButton.Planned -> stringResource(R.string.live_rec_planned)
        is LiveRecordButton.Recording -> stringResource(R.string.live_rec_runningFor, elapsed.orEmpty())
    }
    val label = when (record) {
        is LiveRecordButton.Planned -> stringResource(R.string.live_rec_plannedLabel)
        is LiveRecordButton.Recording -> stringResource(R.string.live_rec_runningLabel, elapsed.orEmpty())
        else -> text
    }
    // Ground, text and dot of each state at rest (`14` 6.12).
    val (ground, ink, dot) = when (record) {
        is LiveRecordButton.Recording -> Triple(SlouchcatTokens.Color.Live.Record.Base, SlouchcatTokens.Color.Live.Record.On, SlouchcatTokens.Color.Live.Record.On)
        // «Geplant» on glass with a frame in `live.record`: never the light ground of the focus (rule 8).
        is LiveRecordButton.Planned -> Triple(SlouchcatTokens.Tv.Color.Glass, c.tx, SlouchcatTokens.Color.Live.Record.Base)
        else -> Triple(Color.Transparent, c.tx, SlouchcatTokens.Color.Live.Record.Base)
    }
    var focused by remember { mutableStateOf(false) }
    val shape = CircleShape
    Surface(
        onClick = onRecord,
        modifier = Modifier
            .height(TvDimens.Button.Height)
            .onFocusChanged { focused = it.isFocused }
            .focusKey(focus, LivePlayerKeys.RECORD)
            .testTag(LivePlayerKeys.RECORD)
            .semantics(mergeDescendants = true) { contentDescription = label },
        shape = ClickableSurfaceDefaults.shape(shape = shape),
        colors = ClickableSurfaceDefaults.colors(containerColor = ground, contentColor = ink, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
        border = ClickableSurfaceDefaults.border(
            border = Border(
                BorderStroke(
                    TvDimens.borderThick,
                    when (record) {
                        LiveRecordButton.Record -> c.tx
                        is LiveRecordButton.Planned -> SlouchcatTokens.Color.Live.Record.Base
                        else -> Color.Transparent
                    },
                ),
                shape = shape,
            ),
            focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = shape),
        ),
        scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScale),
    ) {
        Row(
            Modifier.align(Alignment.Center).padding(horizontal = TvDimens.Button.Pad),
            horizontalArrangement = Arrangement.spacedBy(TvDimens.Button.Gap),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            // In focus on the light ground the dot keeps `live.record` (≥ 3:1 there), else the colour of its state.
            Box(Modifier.size(TvDimens.Button.Icon / 2).background(if (focused) SlouchcatTokens.Color.Live.Record.Base else dot, CircleShape))
            Text(text, style = TvType.button, maxLines = 1)
        }
    }
}

/** «Nimmt auf» (`14` 4.10): «Bis Sendungsende verlängern» (a recording «bis ich stoppe» with programme data), «Aufnahme beenden», «Zu meinen Aufnahmen». */
@Composable
private fun RecordingMenu(recording: com.slouchcat.core.api.generated.models.LiveRecordingBrief, now: Long, events: LivePlayerEvents, onClose: () -> Unit) {
    val first = remember { androidx.compose.ui.focus.FocusRequester() }
    TvSideMenu(stringResource(R.string.live_rec_recording), onDismiss = onClose, initialFocus = first) {
        Text(recording.title, style = TvType.body, color = SlouchcatTheme.colors.tx2)
        Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            if (recording.actions.extend) {
                TvMenuItem(stringResource(R.string.live_rec_extend), onClick = { onClose(); events.onExtend() }, icon = SlouchcatIcon.Clock.vector, modifier = Modifier.focusRequester(first).testTag(RecordingKeys.MENU_EXTEND))
            }
            if (recording.actions.stop) {
                TvMenuItem(stringResource(R.string.live_rec_stop), onClick = { onClose(); events.onStopRecording() }, icon = RecordingIcons.Stop, subtitle = stringResource(R.string.live_rec_stopHint), modifier = (if (!recording.actions.extend) Modifier.focusRequester(first) else Modifier).testTag(RecordingKeys.MENU_STOP))
            }
            TvMenuItem(stringResource(R.string.live_rec_toMine), onClick = { onClose(); events.onToRecording() }, icon = SlouchcatIcon.Film.vector, subtitle = stringResource(R.string.live_rec_toMineHint), modifier = (if (!recording.actions.extend && !recording.actions.stop) Modifier.focusRequester(first) else Modifier).testTag(RecordingKeys.MENU_MINE))
        }
    }
}

private const val RECORD_TICK_MS = 1_000L

/** A start that failed on a channel whose sources are all turned off (contract 1.54.0, `source_off`). */
private fun switchedOff(channel: LiveChannel?, error: LiveError?): Boolean =
    channel?.status == LiveChannelStatus.SourceOff && (error == LiveError.Unreachable || error == LiveError.Failed)

/** The errors whose first button is «Erneut versuchen». */
private val RETRYABLE = setOf(LiveError.Unreachable, LiveError.Failed, LiveError.Busy, LiveError.Network)
private val LIMITS = setOf(LiveError.StreamLimit, LiveError.WatchLimit)

/** The controls hide after this without a key (mockup: 8 s). */
private const val CONTROLS_MS = 8_000L
private const val TICK_MS = 250L

/** −10 s and +10 s (`14` 4.7). */
private const val SPOOL_S = 10

/** The choice of LAST_CHANNEL for the second press of LD-10 (no channel id is negative). */
private const val LAST_CHANNEL_CHOICE = -1L
private const val PAGE_ROWS = 7
