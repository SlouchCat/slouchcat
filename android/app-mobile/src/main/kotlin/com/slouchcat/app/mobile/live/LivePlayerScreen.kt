package com.slouchcat.app.mobile.live

import android.content.Context
import android.content.res.Resources
import android.view.accessibility.AccessibilityManager
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.State
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.slouchcat.app.mobile.player.CONTROLS_HIDE_MS
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveStartingReason
import com.slouchcat.core.browse.live.LiveChannelStatus
import com.slouchcat.core.browse.live.blocked
import com.slouchcat.core.browse.live.status
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.ListRow
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatSnackbarHost
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatDimens
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveError
import com.slouchcat.core.player.LiveLoading
import com.slouchcat.core.player.LiveMessage
import com.slouchcat.core.player.LivePosition
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.LiveShiftRefusal
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/** What the live player can be asked to do. */
interface LivePlayerEvents {
    /** Next (+1) or previous (-1) channel of the zap list. */
    fun onZap(direction: Int)

    /** A channel of the list. */
    fun onSelect(channel: LiveChannel)
    fun onRetry()

    /** «Liste wählen»: another zap list. */
    fun onChooseList(list: LiveZapList)

    /** Leaves the player (the session ends). */
    fun onBack()

    /** «Zur Startseite» after the right was taken away. */
    fun onHome()

    /** «Details» of the programme running now: leaves the player (`14` 4.9, Grundsatz 6). */
    fun onDetails(ref: String) = Unit

    /**
     * The controls with ◂ and ▸, the channel list from the right or the sheet «Programm» opened
     * ([open]) or all closed (stage 3, `zapUiOpen`, `05` 6): the server preloads again.
     */
    fun onZapUi(open: Boolean) = Unit

    /** Pause or play on in the session's own buffer (stage 4); only shown with one. */
    fun onTogglePause() = Unit

    /** −10 s (negative) and +10 s (stage 4). */
    fun onSeekBy(seconds: Int) = Unit

    /** The bar was dragged or tapped to [dateMs] (stage 4). */
    fun onSeekTo(dateMs: Long) = Unit

    /** «Zurück zu Live» (stage 4). */
    fun onToLive() = Unit

    /** The answer of LD-10 (stage 4): [switch] or stay; without [askAgain] this device stops asking. */
    fun onAnswer(switch: Boolean, askAgain: Boolean) = Unit

    /** Where playback stands in the session buffer; `null` without one (stage 4). */
    fun position(): LivePosition? = null
}

/**
 * The text of a short message of the live player (a snackbar): past the end of the list, tuned
 * again, and since contract 1.50.0 the switch to a fallback source (once per session from the core,
 * `14` 4.12 «Auf eine Ersatzquelle umgeschaltet.»).
 */
fun Resources.livePlayerText(message: LiveMessage): String = when (message) {
    is LiveMessage.Wrapped -> getString(R.string.live_player_wrapped, listOfNotNull(message.channel.number?.toString(), message.channel.name).joinToString(" "))
    LiveMessage.Retuned -> getString(R.string.live_player_retuned)
    LiveMessage.SourceSwitched -> getString(R.string.live_player_fallback)
}

/** Test tags of the live player. */
object LivePlayerKeys {
    const val STAGE = "live-stage"
    const val LOADING = "live-loading"
    const val BANNER = "live-banner"
    const val ERROR = "live-error"
    const val CONTROLS = "live-controls"
    const val PANEL = "live-panel"
    const val LIST = "live-list"
    const val AUDIO_OMITTED = "live-audio-omitted"
    const val FALLBACK = "live-fallback"
    const val INFO = "live-info"
    const val DETAILS = "live-info-details"
    const val GUIDE = "live-info-guide"

    // Stage 4, the time shift.
    const val PAUSE = "live-pause"
    const val BACK10 = "live-back10"
    const val FORWARD10 = "live-forward10"
    const val SEEK = "live-seek"
    const val STUB = "live-seek-stub"
    const val STUB_TEXT = "live-seek-stub-text"
    const val MARK = "live-seek-mark"
    const val SINCE = "live-seek-since"
    const val LIVE_EDGE = "live-seek-edge"
    const val POSITION = "live-position"
    const val TO_LIVE = "live-to-live"
    const val LIVE = "live-pill"
    const val QUESTION = "live-question"
    const val DONT_ASK = "live-dont-ask"
    const val STAY = "live-stay"
    const val SWITCH = "live-switch"
    const val SHIFT_UNAVAILABLE = "live-shift-unavailable"
    const val SHIFT_PANEL = "live-shift-panel"
    const val JUMP_NUMBER = "live-jump-number"
    const val JUMP_ICON = "live-jump-icon"
}

/** Whether TalkBack explores by touch: then the controls never hide. */
@Composable
internal fun touchExploration(): Boolean {
    val context = LocalContext.current
    return remember(context) {
        (context.getSystemService(Context.ACCESSIBILITY_SERVICE) as? AccessibilityManager)?.isTouchExplorationEnabled == true
    }
}

/**
 * LS-07 «Live-Player» of the phone app (concept 28 `14` 4.5, 4.8, 4.11, 4.12; mockup `handy`
 * `#/live/watch/:id`), stage 1a without timeshift, recording, guide and track menus:
 *
 * - **upright:** the picture on top in 16:9; a tap shows the controls for 4 s (back, channel,
 *   ◂ Sender and Sender ▸ in the middle, «LIVE»). Below it the card of the channel (Jetzt: «Keine
 *   Programmdaten» until stage 2) and the channel list of the zap list with «Liste: …», the
 *   channel that plays marked; a tap switches.
 * - **across** (phone on its side, tablet): the picture over the whole screen; the channel list
 *   opens from the right with «Senderliste».
 *
 * A switch shows black and the new channel at once (upright in the card, across in the banner over
 * the picture), the calm loading sign after
 * 0.5 s and «Dauert länger als üblich …» with the server's reason after 3 s; a stall keeps the
 * last picture under «Verbindung wird wiederhergestellt …». An error covers the picture with
 * logo, name, one sentence and at most two buttons. [surface] draws the video (tests leave it
 * empty); [now] is the clock of [LiveState.since].
 *
 * Since stage 3 a fallback source is no error: the small sign «Ersatzquelle» stands beside the name
 * in the info (upright the card, across the banner, which shows again; `14` 4.12,
 * mockup `handy` `hp-info-h`), the toast comes once per session from the core. Whatever switches
 * channels says when it is open ([LivePlayerEvents.onZapUi]).
 *
 * Since stage 4 (`14` 4.5 to 4.8, mockup `handy` `hpSeekHtml`), with the session's own buffer: in
 * the middle ◂ Sender · −10 · ❚❚ · +10 · Sender ▸, at the bottom the bar «Zeitversatz» to drag or
 * tap with «seit …» and «Live …», the sign «−12:30 · Zurück zu Live» with the time of the position;
 * paused the controls stay. Upright with a large font the bar and the sign stand under the picture
 * (they do not fit on 16:9). From a paused position or one at least a minute behind live a switch
 * asks with the sheet LD-10 ([LivePlayerUi.question]). Without a buffer nothing of it shows; a
 * server before 1.51.0 sees the player of stage 3.
 */
@Composable
fun LivePlayerScreen(
    state: LiveState,
    ui: LivePlayerUi,
    server: HttpUrl?,
    events: LivePlayerEvents,
    modifier: Modifier = Modifier,
    snackbar: SnackbarHostState = SnackbarHostState(),
    surface: @Composable () -> Unit = {},
    now: () -> Long = System::currentTimeMillis,
    initialControls: Boolean = true,
    screenReader: Boolean = touchExploration(),
    /** Since stage 2 on a server with the guide: «Programm» opens it as a sheet from below (`14` 4.9 Handy-App). */
    guide: (@Composable (close: () -> Unit) -> Unit)? = null,
    /** Since stage 5: the ● (`14` 4.10), under the picture upright and in the controls across; `null` without the right. */
    record: (@Composable () -> Unit)? = null,
) = CompositionLocalProvider(LocalRecordSlot provides record) {
    LivePlayerContent(state, ui, server, events, modifier, snackbar, surface, now, initialControls, screenReader, guide)
}

/** The ● of the player for the parts of the page (`14` 4.10). */
private val LocalRecordSlot = androidx.compose.runtime.staticCompositionLocalOf<(@Composable () -> Unit)?> { null }

@Composable
private fun LivePlayerContent(
    state: LiveState,
    ui: LivePlayerUi,
    server: HttpUrl?,
    events: LivePlayerEvents,
    modifier: Modifier,
    snackbar: SnackbarHostState,
    surface: @Composable () -> Unit,
    now: () -> Long,
    initialControls: Boolean,
    screenReader: Boolean,
    guide: (@Composable (close: () -> Unit) -> Unit)?,
) {
    val c = SlouchcatTheme.colors
    var controls by rememberSaveable { mutableStateOf(initialControls) }
    var wake by remember { mutableIntStateOf(0) }
    var panel by rememberSaveable { mutableStateOf(false) }
    var choosing by rememberSaveable { mutableStateOf(false) }
    var guiding by rememberSaveable { mutableStateOf(false) }
    // Stage 4: the time the finger holds on the bar while it drags.
    var dragging by remember { mutableStateOf<Long?>(null) }
    val failed = state.error != null || ui.missing
    val idle = !screenReader && state.playing && !failed && !panel && !choosing && !guiding && dragging == null
    LaunchedEffect(controls, wake, idle) {
        if (controls && idle) {
            delay(CONTROLS_HIDE_MS)
            controls = false
        }
    }
    val poke: () -> Unit = { wake++ }
    // The controls with ◂ ▸, the list from the right or the guide sheet: the heartbeat says so (`zapUiOpen`).
    val zapUi = ((controls || !state.playing) && !failed) || panel || guiding
    LaunchedEffect(zapUi) { events.onZapUi(zapUi) }
    val listState = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val shift = state.shift
    val shown = controls || !state.playing || failed
    // Where playback stands in the buffer, again and again while the controls show it; read only
    // where it is drawn, so the list below does not compose four times a second. A sheet over the
    // page (LD-10, «Liste wählen», «Programm») holds it: the position is read again when it closes.
    val sheet = ui.question != null || choosing || guiding
    // Upright the bar fits on a picture of 16:9 only on a large screen (a tablet): else it stands
    // right under it, always shown.
    val barBelow = shift.enabled && !barFitsOnPicture()
    val position = produceState<LivePosition?>(null, shown, barBelow, sheet, shift.enabled, shift.paused, shift.seekingMs, state.picture) {
        value = if (shift.enabled) events.position() else null
        while ((shown || barBelow) && !sheet && shift.enabled) {
            delay(TICK_MS)
            value = events.position()
        }
    }
    val shiftUi = if (shift.enabled) {
        ShiftUi(
            shift.paused, shift.maxMinutes, shift.seekingMs, position, dragging,
            onDrag = { at ->
                dragging = at
                poke()
            },
        )
    } else {
        null
    }

    BoxWithConstraints(modifier.fillMaxSize().background(c.bg)) {
        val across = maxWidth > maxHeight
        // Back closes the channel list over the picture first, then leaves the player.
        BackHandler(enabled = across && panel) { panel = false }
        val stageHeight = maxWidth / PICTURE_RATIO
        val other: () -> Unit = {
            if (across) {
                panel = true
            } else {
                // Upright the list is under the picture: to the channel that plays.
                val index = ui.zap.indexOfFirst { it.id == state.channel?.id }.coerceAtLeast(0)
                scope.launch { listState.animateScrollToItem(BELOW_HEAD + index) }
            }
        }
        val stage = @Composable { stageModifier: Modifier ->
            Stage(state, ui, server, events, across, shown, shiftUi, barBelow, now, surface,
                onToggle = {
                    controls = !controls
                    poke()
                },
                onPanel = {
                    panel = true
                    poke()
                },
                onOther = other,
                poke = poke,
                // The open list is the answer to an error, which waits behind it.
                covered = across && panel,
                modifier = stageModifier,
            )
        }
        if (across) {
            Box(Modifier.fillMaxSize().background(SlouchcatTokens.Color.Media.Backdrop)) {
                stage(Modifier.fillMaxSize())
                if (panel) {
                    SidePanel(state, ui, server, events, onChoose = { choosing = true }, onClose = { panel = false }, modifier = Modifier.align(Alignment.CenterEnd))
                }
            }
        } else {
            Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing)) {
                // An error picture may need more than 16:9 with a large font: the stage grows, the button stays in reach.
                stage(if (failed) Modifier.fillMaxWidth().heightIn(min = stageHeight) else Modifier.fillMaxWidth().aspectRatio(PICTURE_RATIO))
                // The bar of the time shift does not fit on the picture: right under it, always shown.
                if (barBelow && shiftUi != null && !failed) ShiftBar(state, ui.nowNext, events, poke, shiftUi, Modifier.background(SlouchcatTokens.Color.Media.Backdrop).padding(top = 6.dp))
                Below(state, ui, server, events, listState, onChoose = { choosing = true }, onGuide = if (guide != null) ({ guiding = true }) else null, modifier = Modifier.weight(1f))
            }
        }
        SlouchcatSnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter))
    }
    if (choosing) ListSheet(ui, events, onClose = { choosing = false })
    if (guiding && guide != null) guide { guiding = false }
    // LD-10 (stage 4): a switch away from a shifted position waits for this answer.
    ui.question?.let { asked -> SwitchQuestion(asked, shift.paused, events.position()?.behindMs ?: 0, events::onAnswer) }
}

/** What the controls show of the time shift (stage 4); `null` without a buffer. */
private class ShiftUi(
    val paused: Boolean,
    val maxMinutes: Int?,
    val seekingMs: Long?,
    val position: State<LivePosition?>,
    val dragging: Long?,
    val onDrag: (Long?) -> Unit,
)

/**
 * The picture with what lies on it: the tap area, the loading sign, the banner after a switch,
 * the controls, the error.
 */
@Composable
private fun Stage(
    state: LiveState,
    ui: LivePlayerUi,
    server: HttpUrl?,
    events: LivePlayerEvents,
    across: Boolean,
    shown: Boolean,
    shift: ShiftUi?,
    /** The bar of the time shift stands under the picture (upright, a large font). */
    barBelow: Boolean,
    now: () -> Long,
    surface: @Composable () -> Unit,
    onToggle: () -> Unit,
    onPanel: () -> Unit,
    onOther: () -> Unit,
    poke: () -> Unit,
    covered: Boolean,
    modifier: Modifier,
) {
    val failed = state.error != null || ui.missing
    val showLabel = stringResource(R.string.app_player_showControls)
    Box(modifier.background(SlouchcatTokens.Color.Media.Backdrop).testTag(LivePlayerKeys.STAGE)) {
        // The old picture goes at once on a switch (the engine stops it); the surface stays one view.
        // It and the controls fill the stage and never make it taller (only an error picture may).
        Box(Modifier.matchParentSize()) { surface() }
        Box(
            Modifier
                .matchParentSize()
                // While the controls are hidden the picture is the one control: a screen reader finds it.
                .semantics {
                    if (!shown && !failed) {
                        contentDescription = showLabel
                        onClick(label = showLabel) {
                            onToggle()
                            true
                        }
                    }
                }
                .pointerInput(Unit) { detectTapGestures(onTap = { onToggle() }) },
        )
        if (!failed) Loading(state, now, Modifier.align(Alignment.Center))
        AnimatedVisibility(visible = shown && !failed, modifier = Modifier.matchParentSize(), enter = fadeIn(), exit = fadeOut()) {
            if (shift != null) ShiftControls(state, ui.nowNext, events, across, onPanel, poke, shift, withBar = !barBelow) else Controls(state, ui.nowNext, events, across, onPanel, poke)
        }
        // Upright the card under the picture names the channel at once; across the banner does, over the controls
        // (with the bar of the time shift above it).
        // While the controls of the time shift show, their top names the channel (and says a switch):
        // the banner would lie on their buttons (review M3).
        if (across && state.channel != null && !failed && !(shift != null && shown)) Banner(state, ui.nowNext, server, Modifier.align(Alignment.BottomStart))
        if (failed) {
            if (!covered) ErrorPicture(state, ui, server, events, onOther, Modifier.align(Alignment.Center))
            // Back stays reachable over an error.
            SlouchcatIconButton(SlouchcatIcon.Back, stringResource(R.string.live_player_back), onClick = events::onBack, modifier = Modifier.align(Alignment.TopStart).padding(4.dp))
        }
    }
}

/** The chosen channel with its now and next ([nowNext], read apart) and the state the session knows. */
private fun LiveState.chosen(nowNext: LiveChannel?): LiveChannel? =
    channel?.let { playing -> shown(nowNext?.takeIf { it.id == playing.id } ?: playing) }

/** The controls on the picture (`hp-ctl` without timeshift and recording): top back, channel, list; middle ◂ ▸; bottom LIVE. */
@Composable
private fun Controls(state: LiveState, nowNext: LiveChannel?, events: LivePlayerEvents, across: Boolean, onPanel: () -> Unit, poke: () -> Unit) {
    val c = SlouchcatTheme.colors
    val shade = SlouchcatTokens.Color.Scrim.Solid
    Box(
        Modifier
            .fillMaxSize()
            .background(Brush.verticalGradient(listOf(shade, shade.copy(alpha = 0f), shade)))
            .testTag(LivePlayerKeys.CONTROLS),
    ) {
        ControlsTop(state, nowNext, events, across, onPanel, Modifier.align(Alignment.TopStart))
        // Without a picture the loading sign takes the middle: ◂ and ▸ move to the sides (`hp-mid` of the mockup).
        Row(
            if (state.picture) Modifier.align(Alignment.Center) else Modifier.align(Alignment.Center).fillMaxWidth().padding(horizontal = 16.dp),
            horizontalArrangement = if (state.picture) Arrangement.spacedBy(if (across) 96.dp else 56.dp) else Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ZapButton(previous = true) {
                events.onZap(-1)
                poke()
            }
            ZapButton(previous = false) {
                events.onZap(1)
                poke()
            }
        }
        LivePill(Modifier.align(Alignment.BottomStart).padding(12.dp).testTag(LivePlayerKeys.LIVE))
    }
}

/** The top of the controls: back, the channel with what runs, across «Senderliste». */
@Composable
private fun ControlsTop(state: LiveState, nowNext: LiveChannel?, events: LivePlayerEvents, across: Boolean, onPanel: () -> Unit, modifier: Modifier = Modifier, inBannerPlace: Boolean = false) {
    val c = SlouchcatTheme.colors
    Row(
        modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        SlouchcatIconButton(SlouchcatIcon.Back, stringResource(R.string.live_player_back), onClick = events::onBack)
        Column(Modifier.weight(1f)) {
            state.chosen(nowNext)?.let { channel ->
                Text(
                    channelTitle(channel),
                    style = SlouchcatType.strong.copy(fontSize = 17.sp),
                    color = c.tx,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.semantics {
                        heading()
                        // In the banner's place a switch is said as the banner says it.
                        if (inBannerPlace) liveRegion = LiveRegionMode.Polite
                    },
                )
                if (inBannerPlace && state.fallback) FallbackSign()
                ChannelStateLine(channel)
                // Upright the card under the picture says it, across the controls (they show at the start and on a tap).
                if (across && state.audioOmitted) AudioOmitted()
                if (across && state.shift.refusal == LiveShiftRefusal.Unavailable) ShiftUnavailable()
            }
        }
        if (across) LocalRecordSlot.current?.invoke()
        if (across) SlouchcatIconButton(SlouchcatIcon.List, stringResource(R.string.live_player_channelList), onClick = onPanel)
    }
}

/**
 * The controls with the session's own buffer (stage 4, `14` 4.5 and 4.7, mockup `handy` `hp-ctl`):
 * at the top as without; in the middle ◂ Sender · −10 · ❚❚ · +10 · Sender ▸ (without a picture yet
 * only ◂ and ▸ at the sides, the loading sign between them); at the bottom the bar «Zeitversatz»
 * with «seit …» and «Live …», under it the sign of the position with its time. Stacked, so the
 * stage can measure how high they are (a large font).
 */
@Composable
private fun ShiftControls(state: LiveState, nowNext: LiveChannel?, events: LivePlayerEvents, across: Boolean, onPanel: () -> Unit, poke: () -> Unit, shift: ShiftUi, withBar: Boolean) {
    val shade = SlouchcatTokens.Color.Scrim.Solid
    val small = if (across) ROUND_ACROSS else ROUND_UPRIGHT
    val big = if (across) PAUSE_ACROSS else PAUSE_UPRIGHT
    Column(
        Modifier
            .fillMaxSize()
            .background(Brush.verticalGradient(listOf(shade, shade.copy(alpha = 0f), shade)))
            .testTag(LivePlayerKeys.CONTROLS),
        verticalArrangement = Arrangement.SpaceBetween,
    ) {
        ControlsTop(state, nowNext, events, across, onPanel, inBannerPlace = across)
        Row(
            if (state.picture) Modifier.fillMaxWidth() else Modifier.fillMaxWidth().padding(horizontal = 16.dp),
            horizontalArrangement = if (state.picture) Arrangement.spacedBy(if (across) 32.dp else 12.dp, Alignment.CenterHorizontally) else Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            RoundButton(SlouchcatIcon.Prev, stringResource(R.string.live_player_previousChannel), small, onClick = {
                events.onZap(-1)
                poke()
            })
            if (state.picture) {
                val number = stringResource(R.string.app_player_jumpSeconds, SPOOL_S.toString())
                RoundButton(SlouchcatIcon.Rew, stringResource(R.string.player_chrome_back10), small, onClick = {
                    events.onSeekBy(-SPOOL_S)
                    poke()
                }, modifier = Modifier.testTag(LivePlayerKeys.BACK10), number = number)
                RoundButton(
                    if (shift.paused) SlouchcatIcon.Play else SlouchcatIcon.Pause,
                    stringResource(if (shift.paused) R.string.player_play else R.string.player_pause),
                    big,
                    onClick = {
                        events.onTogglePause()
                        poke()
                    },
                    modifier = Modifier.testTag(LivePlayerKeys.PAUSE),
                )
                RoundButton(SlouchcatIcon.Fwd, stringResource(R.string.player_chrome_forward10), small, onClick = {
                    events.onSeekBy(SPOOL_S)
                    poke()
                }, modifier = Modifier.testTag(LivePlayerKeys.FORWARD10), number = number)
            }
            RoundButton(SlouchcatIcon.Next, stringResource(R.string.live_player_nextChannel), small, onClick = {
                events.onZap(1)
                poke()
            })
        }
        if (withBar) ShiftBar(state, nowNext, events, poke, shift) else Box(Modifier)
    }
}

/**
 * The bar «Zeitversatz» with «seit …» and «Live …», under it the sign of the position with its
 * time, on a dark ground of its own like the video player's bar: readable on a light picture (M1).
 */
@Composable
private fun ShiftBar(state: LiveState, nowNext: LiveChannel?, events: LivePlayerEvents, poke: () -> Unit, shift: ShiftUi, modifier: Modifier = Modifier) {
    val position = shift.position.value
    Column(
        modifier
            .fillMaxWidth()
            .padding(start = 8.dp, end = 8.dp, bottom = 4.dp)
            .clip(RoundedCornerShape(PANEL_RADIUS))
            .background(SlouchcatTokens.Color.Scrim.Solid)
            .padding(start = 12.dp, end = 12.dp, bottom = 4.dp)
            .testTag(LivePlayerKeys.SHIFT_PANEL),
    ) {
        if (position != null) {
            LiveSeekBar(position, shift.paused, shift.maxMinutes, nowNext?.takeIf { it.id == state.channel?.id }, shift.dragging, shift.onDrag, onSeekTo = events::onSeekTo)
        }
        ShiftRow(position, shift.paused, shift.dragging, shift.seekingMs, onLive = {
            events.onToLive()
            poke()
        })
    }
}

/** «Zurückspulen ist gerade nicht möglich.»: the server has no room or no location for a buffer now (stage 4). */
@Composable
private fun ShiftUnavailable() {
    Text(
        stringResource(R.string.live_errors_timeshiftUnavailable),
        style = SlouchcatType.caption,
        color = SlouchcatTheme.colors.tx2,
        modifier = Modifier.testTag(LivePlayerKeys.SHIFT_UNAVAILABLE),
    )
}

/** ◂ Sender and Sender ▸ in the middle of the picture (Konzept 23 «Folgenknöpfe in der Mitte»). */
@Composable
private fun ZapButton(previous: Boolean, onClick: () -> Unit) {
    val c = SlouchcatTheme.colors
    Box(
        Modifier
            .size(64.dp)
            .clip(CircleShape)
            .background(c.bg.copy(alpha = 0.55f))
            .border(BorderStroke(1.dp, c.frame), CircleShape)
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        SlouchcatIconImage(
            if (previous) SlouchcatIcon.Prev else SlouchcatIcon.Next,
            contentDescription = stringResource(if (previous) R.string.live_player_previousChannel else R.string.live_player_nextChannel),
            size = 30.dp,
            tint = c.tx,
        )
    }
}

/**
 * «● LIVE» (`LiveIndicator` at the live edge, `14` 4.6 and 6.6), the same pill as on the TV: filled
 * dark, the dot in `live.record.base`, the word in `text.primary`; the dot never alone.
 */
@Composable
internal fun LivePill(modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val label = stringResource(R.string.live_player_liveLabel)
    Row(
        modifier
            .clip(CircleShape)
            .background(SlouchcatTokens.Color.Scrim.Solid)
            .padding(horizontal = 10.dp, vertical = 4.dp)
            .clearAndSetSemantics { contentDescription = label },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Box(Modifier.size(8.dp).clip(CircleShape).background(SlouchcatTokens.Color.Live.Record.Base))
        Text(stringResource(R.string.live_player_live), style = SlouchcatType.badge, color = c.tx)
    }
}

/** The loading picture of a switch (`14` 4.11) and the stall of a running picture. */
@Composable
private fun Loading(state: LiveState, now: () -> Long, modifier: Modifier) {
    val channel = state.channel ?: return
    if (state.picture) {
        if (state.reconnecting) Busy(stringResource(R.string.live_player_reconnecting), modifier)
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
        LiveLoading.Spinner -> Busy(stringResource(R.string.live_player_loading, channel.name), modifier)
        LiveLoading.Slow -> {
            val reason = state.startingReason?.let { startingText(it) }
            Busy(listOfNotNull(stringResource(R.string.live_player_slow), reason).joinToString(" "), modifier)
        }
    }
}

@Composable
private fun Busy(text: String, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    Column(
        modifier
            .padding(24.dp)
            .clip(RoundedCornerShape(14.dp))
            .background(c.scrim)
            .padding(horizontal = 18.dp, vertical = 14.dp)
            .testTag(LivePlayerKeys.LOADING)
            .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        CircularProgressIndicator(Modifier.size(32.dp), color = c.tx, strokeWidth = 3.dp)
        Text(text, style = SlouchcatType.strong, color = c.tx, textAlign = TextAlign.Center)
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

/** The banner of the channel after each switch (`NowNextBanner`, `14` 4.10), for [LiveRules.BANNER_MS]. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Banner(state: LiveState, nowNext: LiveChannel?, server: HttpUrl?, modifier: Modifier) {
    val channel = state.chosen(nowNext) ?: return
    var shown by remember(state.since) { mutableStateOf(true) }
    LaunchedEffect(state.since, state.fallback) {
        // A switch to a fallback source shows the banner again with its sign (stage 3).
        if (state.fallback) shown = true
        delay(LiveRules.BANNER_MS)
        shown = false
    }
    if (!shown) return
    val c = SlouchcatTheme.colors
    Row(
        modifier
            .padding(start = 12.dp, end = 12.dp, bottom = 44.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(c.scrim)
            .padding(horizontal = 12.dp, vertical = 8.dp)
            .testTag(LivePlayerKeys.BANNER)
            .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        channel.number?.let { Text(it.toString(), style = SlouchcatType.strong, color = c.tx) }
        ChannelLogo(channel, server, width = 40.dp)
        Column {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), itemVerticalAlignment = Alignment.CenterVertically) {
                Text(channel.name, style = SlouchcatType.strong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
                // Silent here: the banner is a live region, a screen reader hears the toast once.
                if (state.fallback) FallbackSign(Modifier.clearAndSetSemantics { testTag = LivePlayerKeys.FALLBACK })
            }
            ChannelStateLine(channel)
        }
    }
}

/**
 * A start of a channel whose sources are all off ended as the server ends it: unreachable or failed
 * (Z-7c). The words come from the channel's state the server sent (rule 12).
 */
private fun LiveState.sourceOffError(): Boolean =
    channel?.status == LiveChannelStatus.SourceOff && (error == LiveError.Unreachable || error == LiveError.Failed)

/** The error pictures (`14` 4.12): logo and name, one sentence, at most two buttons. */
@Composable
private fun ErrorPicture(state: LiveState, ui: LivePlayerUi, server: HttpUrl?, events: LivePlayerEvents, onOther: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val channel = state.channel
    val error = state.error ?: LiveError.Gone
    val name = channel?.name.orEmpty()
    // Every source of the channel is off (contract 1.54.0, review of the seventh addendum M1): the
    // start ends as the server ends it (Z-7c, an unreachable or failed start), and the picture says
    // why from the channel's state, as for «Noch nicht freigegeben»: the sign of a switch, the word
    // and who can change it, no «versucht es weiter», no countdown, nothing to try again. Only the
    // words of the state the server sent, no rule of the client (rule 12; web `LivePlayerPage`).
    val sourceOff = !ui.missing && state.sourceOffError()
    val text = when {
        ui.missing -> stringResource(R.string.live_errors_gone)
        sourceOff -> statusText(LiveChannelStatus.SourceOff)
        else -> when (error) {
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
    }
    val title = when {
        ui.missing -> null
        error == LiveError.StreamLimit -> stringResource(R.string.player_streamLimit_title)
        error == LiveError.WatchLimit -> stringResource(R.string.player_watchLimit_title)
        else -> null
    }
    Column(
        modifier
            .widthIn(max = 480.dp)
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 24.dp, vertical = 12.dp)
            .testTag(LivePlayerKeys.ERROR)
            .semantics { liveRegion = LiveRegionMode.Assertive },
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (channel != null && !ui.missing) {
            ChannelLogo(channel, server, width = 44.dp)
            Text(channel.name, style = SlouchcatType.strong, color = c.tx, modifier = Modifier.semantics { heading() })
        }
        if (title != null) Text(title, style = SlouchcatType.strong, color = c.tx, textAlign = TextAlign.Center)
        if (error == LiveError.NotPermitted && !ui.missing) StatusSign(LiveChannelStatus.NotPermitted, size = 20.sp)
        if (sourceOff) {
            StatusSign(LiveChannelStatus.SourceOff, size = 20.sp)
            Text(statusWord(LiveChannelStatus.SourceOff), style = SlouchcatType.label.copy(fontSize = SlouchcatType.bodySmall.fontSize), color = c.tx, textAlign = TextAlign.Center)
        }
        Text(text, style = SlouchcatType.bodySmall, color = c.tx2, textAlign = TextAlign.Center)
        val retryIn = state.retryInSeconds
        if (retryIn != null && error == LiveError.Unreachable && !ui.missing && !sourceOff) {
            Text(stringResource(R.string.live_player_retryIn, retryIn.toString()), style = SlouchcatType.caption, color = c.tx2)
        }
        Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            val retry = @Composable { kind: ButtonKind -> SlouchcatButton(stringResource(R.string.live_errors_retry), onClick = events::onRetry, kind = kind, small = true) }
            val otherChannel = @Composable { kind: ButtonKind -> SlouchcatButton(stringResource(R.string.live_errors_otherChannel), onClick = onOther, kind = kind, small = true) }
            // As without the confirmation: the administrator has to turn a source on first.
            if (ui.missing || sourceOff) otherChannel(ButtonKind.Secondary) else when (error) {
                LiveError.Unreachable, LiveError.Failed -> {
                    retry(ButtonKind.Secondary)
                    otherChannel(ButtonKind.Ghost)
                }
                LiveError.SourceRefused -> {
                    otherChannel(ButtonKind.Secondary)
                    retry(ButtonKind.Ghost)
                }
                LiveError.Busy, LiveError.Network -> retry(ButtonKind.Secondary)
                // «Erneut versuchen» would never help: the administrator has to allow the source first.
                LiveError.NotPermitted, LiveError.Gone, LiveError.NotPlayable, LiveError.TranscodeOff -> otherChannel(ButtonKind.Secondary)
                LiveError.StreamLimit, LiveError.WatchLimit ->
                    SlouchcatButton(stringResource(R.string.live_errors_back), onClick = events::onBack, kind = ButtonKind.Secondary, small = true)
                LiveError.RightRevoked ->
                    SlouchcatButton(stringResource(R.string.live_errors_toStart), onClick = events::onHome, kind = ButtonKind.Secondary, small = true)
            }
        }
    }
}

/** Upright under the picture: the card of the channel, «Liste: …», the channels of the zap list. */
@Composable
private fun Below(
    state: LiveState,
    ui: LivePlayerUi,
    server: HttpUrl?,
    events: LivePlayerEvents,
    listState: LazyListState,
    onChoose: () -> Unit,
    onGuide: (() -> Unit)?,
    modifier: Modifier,
) {
    val c = SlouchcatTheme.colors
    LazyColumn(modifier.fillMaxWidth().testTag(LivePlayerKeys.LIST), state = listState, contentPadding = PaddingValues(bottom = 24.dp)) {
        item("info") {
            state.chosen(ui.nowNext)?.let { info ->
                // The error picture above and the row below say it already.
                InfoCard(info, server, state.audioOmitted, state.fallback, said = state.error == LiveError.NotPermitted || state.sourceOffError(), onDetails = events::onDetails, onGuide = onGuide, shiftUnavailable = state.shift.refusal == LiveShiftRefusal.Unavailable)
            }
        }
        item("head") {
            Row(
                Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SlouchcatButton(
                    stringResource(R.string.live_player_listOf, zapListName(ui.list)),
                    onClick = onChoose,
                    kind = ButtonKind.Ghost,
                    small = true,
                    trailingIcon = SlouchcatIcon.Down,
                )
            }
            HorizontalDivider(color = c.line)
        }
        if (ui.zap.isEmpty() && !ui.loading) {
            item("empty") { Text(stringResource(R.string.live_player_listEmpty), style = SlouchcatType.bodySmall, color = c.tx2, modifier = Modifier.padding(gutter())) }
        }
        items(ui.zap, key = { it.id }) { channel ->
            val current = channel.id == state.channel?.id
            ChannelRow(state.shown(channel), server, onWatch = { if (!current || state.error != null) events.onSelect(channel) }, current = current, playing = state.plays(channel))
            HorizontalDivider(color = c.line)
        }
    }
}

/**
 * The card of the channel under the picture (`hp-info`, `14` 4.5): number, logo, name; «Jetzt»
 * with title, time and progress, «Danach» with its start (stage 2; without programme data «Keine
 * Programmdaten»); «Details» of what runs (leaves the player) and «Programm» (the sheet of the
 * guide, [onGuide] on a server with the guide); the quiet notes «Dieser Sender hat keinen Ton.» and,
 * when the sound needs a transcode the server cannot run ([audioOmitted]), «Der Ton dieses Senders
 * braucht eine Umwandlung …»; since stage 3 the sign «Ersatzquelle» beside the name ([fallback]).
 * [said]: the error picture already says that the channel waits for its confirmation or that its
 * sources are off.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun InfoCard(channel: LiveChannel, server: HttpUrl?, audioOmitted: Boolean, fallback: Boolean, said: Boolean, onDetails: (String) -> Unit, onGuide: (() -> Unit)?, shiftUnavailable: Boolean = false) {
    val c = SlouchcatTheme.colors
    Column(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 14.dp).testTag(LivePlayerKeys.INFO), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
            channel.number?.let { Text(it.toString(), style = SlouchcatType.strong, color = c.tx2) }
            ChannelLogo(channel, server)
            // The sign goes under the name when both do not fit (a long name, a large font).
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                itemVerticalAlignment = Alignment.CenterVertically,
            ) {
                Text(channel.name, style = SlouchcatType.strong.copy(fontSize = 19.sp), color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() })
                if (fallback) FallbackSign(Modifier.testTag(LivePlayerKeys.FALLBACK))
            }
        }
        if (!said) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.Top) {
                // «Jetzt» says what runs: a channel without its confirmation or with its sources off does not run.
                if (!channel.blocked) {
                    Text(stringResource(R.string.live_epg_now), style = SlouchcatType.caption, color = c.tx3, modifier = Modifier.widthIn(min = 56.dp))
                }
                ChannelStateLine(channel)
            }
        }
        val next = channel.next
        if (next != null && channel.status == null) {
            Row(Modifier.semantics(mergeDescendants = true) {}, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.live_epg_next), style = SlouchcatType.caption, color = c.tx3, modifier = Modifier.widthIn(min = 56.dp))
                Text(clockText(next.start), style = SlouchcatType.caption, color = c.tx2)
                Text(next.title, style = SlouchcatType.caption, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        val running = channel.now
        val record = LocalRecordSlot.current
        if (running != null || onGuide != null || record != null) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                record?.invoke()
                if (running != null) {
                    Box(Modifier.testTag(LivePlayerKeys.DETAILS)) {
                        SlouchcatButton(stringResource(R.string.live_programme_open), onClick = { onDetails(running.ref) }, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Info)
                    }
                }
                if (onGuide != null) {
                    Box(Modifier.testTag(LivePlayerKeys.GUIDE)) {
                        SlouchcatButton(stringResource(R.string.live_player_guide), onClick = onGuide, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Clock)
                    }
                }
            }
        }
        if (channel.noAudio == true) Text(stringResource(R.string.live_player_noAudio), style = SlouchcatType.caption, color = c.tx2)
        if (audioOmitted) AudioOmitted()
        // Stage 4: the server has no room or no location for a buffer now (`14` 4.7).
        if (shiftUnavailable) ShiftUnavailable()
    }
}

/** «Der Ton dieses Senders braucht eine Umwandlung …»: the picture plays, the sound is left out (no error). */
@Composable
private fun AudioOmitted() {
    Text(
        stringResource(R.string.live_player_audioOmitted),
        style = SlouchcatType.caption,
        color = SlouchcatTheme.colors.tx2,
        modifier = Modifier.testTag(LivePlayerKeys.AUDIO_OMITTED),
    )
}

/**
 * «Ersatzquelle» beside the name (stage 3, `14` 4.12 «in der Info ein kleines Zeichen»; mockup
 * `handy` `hp-info-h small`): the word in the quietest colour of the info, like «Keine
 * Programmdaten», no frame, no address.
 */
@Composable
private fun FallbackSign(modifier: Modifier = Modifier) {
    Text(
        stringResource(R.string.live_player_fallbackBadge),
        style = SlouchcatType.caption,
        color = SlouchcatTheme.colors.tx3,
        maxLines = 1,
        modifier = modifier,
    )
}

/** Across: the channel list from the right over the picture (`ChannelZapList`, `14` 6.4), the picture plays on. */
@Composable
private fun SidePanel(state: LiveState, ui: LivePlayerUi, server: HttpUrl?, events: LivePlayerEvents, onChoose: () -> Unit, onClose: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val title = stringResource(R.string.live_player_channelList)
    val listState = rememberLazyListState(initialFirstVisibleItemIndex = ui.zap.indexOfFirst { it.id == state.channel?.id }.coerceAtLeast(0))
    Column(
        modifier
            .fillMaxHeight()
            .width(PANEL_WIDTH)
            .background(c.elev)
            .windowInsetsPadding(WindowInsets.safeDrawing)
            .testTag(LivePlayerKeys.PANEL)
            .semantics { paneTitle = title },
    ) {
        Row(Modifier.fillMaxWidth().padding(start = 8.dp, end = 4.dp, top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            SlouchcatButton(stringResource(R.string.live_player_listOf, zapListName(ui.list)), onClick = onChoose, kind = ButtonKind.Ghost, small = true, trailingIcon = SlouchcatIcon.Down, modifier = Modifier.weight(1f, fill = false))
            Box(Modifier.weight(1f))
            SlouchcatIconButton(SlouchcatIcon.Close, stringResource(R.string.common_close), onClick = onClose)
        }
        HorizontalDivider(color = c.line)
        if (ui.zap.isEmpty() && !ui.loading) {
            Text(stringResource(R.string.live_player_listEmpty), style = SlouchcatType.bodySmall, color = c.tx2, modifier = Modifier.padding(gutter()))
        }
        LazyColumn(Modifier.fillMaxWidth(), state = listState) {
            items(ui.zap, key = { it.id }) { channel ->
                val current = channel.id == state.channel?.id
                ChannelRow(
                    state.shown(channel),
                    server,
                    onWatch = {
                        onClose()
                        if (!current || state.error != null) events.onSelect(channel)
                    },
                    current = current,
                    playing = state.plays(channel),
                )
                HorizontalDivider(color = c.line)
            }
        }
    }
}

/** «Liste wählen»: the list it came from, «Alle Sender», «Meine Sender», the groups (stage 1b); the chosen one ticked. */
@Composable
private fun ListSheet(ui: LivePlayerUi, events: LivePlayerEvents, onClose: () -> Unit) {
    val title = stringResource(R.string.live_player_listChoice)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        for (list in ui.lists) {
            val chosen = list == ui.list
            ListRow(
                zapListName(list),
                icon = SlouchcatIcon.List,
                onClick = {
                    onClose()
                    events.onChooseList(list)
                },
                end = if (chosen) {
                    { SlouchcatIconImage(SlouchcatIcon.Check, contentDescription = stringResource(R.string.live_player_current), size = 20.dp) }
                } else {
                    null
                },
                modifier = Modifier.heightIn(min = 56.dp),
            )
        }
    }
}


/** The picture upright (`14` 4.5: «Bild oben 16:9»). */
private const val PICTURE_RATIO = 16f / 9f

/** The rows of the list under the picture before the first channel (the card and «Liste: …»). */
private const val BELOW_HEAD = 2

private val PANEL_WIDTH = 360.dp
private const val TICK_MS = 250L

/** The round buttons of the time shift in the middle of the picture (stage 4). */
private val ROUND_UPRIGHT = 52.dp
private val PAUSE_UPRIGHT = 56.dp
private val ROUND_ACROSS = 60.dp
private val PAUSE_ACROSS = 72.dp

/** −10 s and +10 s (`14` 4.7). */
private const val SPOOL_S = 10

private val PANEL_RADIUS = 14.dp

/**
 * Whether the controls of the time shift with the bar fit on the picture upright (16:9 of the
 * width): the top, the round buttons, the bar of 48 dp, a line of times, the sign of 48 dp. On a
 * phone they do not (412 dp: 232 dp of picture), on a tablet they do.
 */
@Composable
private fun barFitsOnPicture(): Boolean {
    val window = LocalWindowInfo.current.containerSize
    val density = LocalDensity.current
    if (window.width > window.height) return true
    return with(density) {
        val line = { style: androidx.compose.ui.text.TextStyle -> style.lineHeight.toDp() }
        val top = maxOf(SlouchcatDimens.touch, line(SlouchcatType.strong) + line(SlouchcatType.caption)) + 8.dp
        val bar = 48.dp + line(SlouchcatType.caption) + maxOf(SlouchcatDimens.touch, line(SlouchcatType.buttonSmall) + 16.dp) + 12.dp
        window.width.toDp() / PICTURE_RATIO >= top + PAUSE_UPRIGHT + bar
    }
}

