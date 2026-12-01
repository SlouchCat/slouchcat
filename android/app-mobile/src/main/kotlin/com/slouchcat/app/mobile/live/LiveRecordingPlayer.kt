package com.slouchcat.app.mobile.live

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.graphics.Brush
import com.slouchcat.core.design.SlouchcatTokens
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.app.mobile.audio.Choice
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.player.timecode
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.browse.live.LiveRecordingMessage
import com.slouchcat.core.browse.live.profileRequired
import com.slouchcat.core.browse.live.running
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SectionTitle
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatSnackbarHost
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.toLoadable
import com.slouchcat.core.player.RecordingController
import com.slouchcat.core.player.RecordingError
import com.slouchcat.core.player.RecordingPosition
import com.slouchcat.core.player.RecordingStart
import com.slouchcat.core.player.RecordingState
import com.slouchcat.core.player.RecordingTimeline
import com.slouchcat.core.session.SessionManager
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch

/*
 * LS-10 «Aufnahme-Player» of the phone app (concept 28 stage 5, `14` 3.10; mockup `handy`
 * `#/live/recordings/:id/play`): the recording as the title, the line of the whole recording with
 * its gaps hatched and the pre- and post-roll lighter, −10 · ❚❚ · +10, «Aufnahme läuft · Zum
 * aktuellen Stand» while it grows, «Ton und Untertitel». The playing is the core's
 * [RecordingController] (a live session of kind `recording`); the server keeps the progress of the
 * owner and never the primary profile's on another profile's recording (DR-21).
 */

/** Where the player starts [recording] for the way it was opened ([LiveRecordingPlayRoute.from]). */
fun recordingStart(recording: LiveRecording, from: String): RecordingStart = when {
    // Another profile's recording: the programme's start, without asking (DR-21).
    recording.ownedByOtherProfile != null -> RecordingStart.At(recording.start)
    from == LiveRecordingPlayRoute.RESUME -> RecordingStart.Server
    from == LiveRecordingPlayRoute.BEGINNING -> RecordingStart.At(recording.start - (recording.preMinutes ?: 0) * MINUTE_MS)
    else -> RecordingStart.At(recording.start)
}

/**
 * The model of LS-10: reads the recording, starts [controller] at the place of [from], ends the
 * session when it goes (the last place goes with it). A 403 `profile_required` becomes
 * [LiveRecordingMessage.ProfileRequired] (the app opens the profile picker).
 */
class LiveRecordingPlayerViewModel(
    private val session: SessionManager,
    private val repository: LiveRecordingRepository,
    private val id: String,
    private val from: String,
    controller: (CoroutineScope) -> RecordingController,
) : ViewModel() {
    val controller: RecordingController = controller(viewModelScope)

    private val _recording = MutableStateFlow<Loadable<LiveRecording>>(Loadable.Loading)
    val recording: StateFlow<Loadable<LiveRecording>> = _recording.asStateFlow()

    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()

    init {
        load()
        viewModelScope.launch {
            this@LiveRecordingPlayerViewModel.controller.state.collect { if (it.error == RecordingError.ProfileRequired) _messages.send(LiveRecordingMessage.ProfileRequired) }
        }
    }

    private fun load() {
        val server = session.server ?: return
        viewModelScope.launch {
            val answer = repository.get(server, id)
            if (answer.profileRequired) _messages.send(LiveRecordingMessage.ProfileRequired)
            _recording.value = answer.toLoadable()
            if (answer is ApiResult.Ok) this@LiveRecordingPlayerViewModel.controller.start(answer.value, recordingStart(answer.value, from))
        }
    }

    fun retry() {
        if (_recording.value is Loadable.Ready) controller.retry() else load()
    }

    fun onBackground() = controller.onBackground()

    fun onForeground() = controller.onForeground()

    /** Leaves the player: the session ends. */
    fun end() {
        controller.close()
    }

    override fun onCleared() {
        controller.close()
    }
}

/** What LS-10 can be asked to do. */
interface LiveRecordingPlayerEvents {
    fun onBack()
    fun onTogglePause()
    fun onSeekBy(seconds: Int)
    fun onSeekTo(positionMs: Long)
    fun onToEdge()
    fun onAudio(index: Int)
    fun onText(index: Int?)
    fun onDetails()
    fun onRetry()
    fun position(): RecordingPosition?
}

/** Test tags of LS-10. */
object LiveRecordingPlayerKeys {
    const val STAGE = "live-rec-player-stage"
    const val SEEK = "live-rec-player-seek"
    const val PAUSE = "live-rec-player-pause"
    const val BACK10 = "live-rec-player-back10"
    const val FWD10 = "live-rec-player-fwd10"
    const val EDGE = "live-rec-player-edge"
    const val TRACKS = "live-rec-player-tracks"
    const val DETAILS = "live-rec-player-details"
    const val ERROR = "live-rec-player-error"
    const val GAP = "live-rec-player-gap"
}

/** The words of an error of LS-10 (`14` 3.10, 4.12). */
@Composable
private fun errorText(error: RecordingError): String = stringResource(
    when (error) {
        RecordingError.Gone -> R.string.live_rec_player_gone
        RecordingError.NotPlayable -> R.string.live_rec_player_notPlayable
        RecordingError.TranscodeOff -> R.string.live_rec_player_transcodeOff
        RecordingError.Busy -> R.string.live_errors_busy
        RecordingError.StreamLimit -> R.string.player_streamLimit_title
        RecordingError.WatchLimit -> R.string.player_watchLimit_title
        RecordingError.ProfileRequired -> R.string.live_errors_profileRequired
        RecordingError.Network -> R.string.app_state_offline
        RecordingError.Failed -> R.string.app_state_failed
    },
)

/**
 * LS-10 of the phone: upright the picture (16:9) on top and the card of the recording below
 * («Details», «Ton und Untertitel», «Unvollständig: 2 Lücken»), across the picture alone. A tap on
 * the picture shows or hides the controls; a screen reader keeps them. [now]: the clock of the
 * position (tests fix it).
 */
@Composable
fun LiveRecordingPlayerScreen(
    recording: Loadable<LiveRecording>,
    state: RecordingState,
    events: LiveRecordingPlayerEvents,
    modifier: Modifier = Modifier,
    snackbar: SnackbarHostState = SnackbarHostState(),
    surface: @Composable () -> Unit = {},
    initialControls: Boolean = true,
    /** A screen reader keeps the controls shown (as in the live player). */
    screenReader: Boolean = touchExploration(),
) {
    val c = SlouchcatTheme.colors
    var controls by rememberSaveable { mutableStateOf(initialControls) }
    var tracks by rememberSaveable { mutableStateOf(false) }
    var dragging by remember { mutableStateOf<Long?>(null) }
    val r = (recording as? Loadable.Ready)?.value
    // Upright the bar stands under the picture, always shown; across it comes with the controls.
    var upright by remember { mutableStateOf(true) }
    val position by produceState<RecordingPosition?>(null, controls, upright, state.picture, state.playing, state.growing) {
        value = events.position()
        while (controls || upright) {
            delay(TICK_MS)
            value = events.position()
        }
    }
    LaunchedEffect(controls, state.playing, dragging, tracks, screenReader) {
        if (!screenReader && controls && state.playing && dragging == null && !tracks) {
            delay(HIDE_MS)
            controls = false
        }
    }
    BoxWithConstraints(modifier.fillMaxSize().background(c.bg)) {
        val across = maxWidth > maxHeight
        upright = !across
        BackHandler(enabled = tracks) { tracks = false }
        val stageModifier = if (across) Modifier.fillMaxSize() else Modifier.fillMaxWidth().aspectRatio(16f / 9f)
        Column(Modifier.fillMaxSize()) {
            Box(
                stageModifier
                    .background(SlouchcatTheme.colors.bg)
                    .testTag(LiveRecordingPlayerKeys.STAGE),
            ) {
                surface()
                val toggle = stringResource(R.string.live_player_toolbar)
                Box(
                    Modifier
                        .fillMaxSize()
                        .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null, onClickLabel = toggle) { controls = !controls }
                        .semantics { contentDescription = toggle },
                )
                when {
                    recording is Loadable.Failed || state.error != null -> ErrorLayer(state.error, recording, events, Modifier.align(Alignment.Center))
                    r == null || state.starting -> Column(Modifier.align(Alignment.Center), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        CircularProgressIndicator(color = c.tx2)
                        if (r != null) Text(stringResource(R.string.live_rec_player_loading, r.title), style = SlouchcatType.bodySmall, color = c.tx)
                    }
                    else -> Unit
                }
                if (controls || r == null || state.error != null) {
                    PlayerControls(r, state, position, dragging, events, across, onDrag = { dragging = it }, onTracks = { tracks = true })
                }
            }
            if (!across && r != null) {
                // Upright the bar does not fit on a picture of 16:9 with 48 dp targets: it stands right under it (as the live player's).
                if (state.picture) BarColumn(r, state, position, dragging, events, onDrag = { dragging = it }, Modifier.background(c.s1))
                Below(r, state, events, onTracks = { tracks = true })
            }
        }
        SlouchcatSnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter))
    }
    if (tracks) TrackSheet(state, events, onClose = { tracks = false })
}

@Composable
private fun ErrorLayer(error: RecordingError?, recording: Loadable<LiveRecording>, events: LiveRecordingPlayerEvents, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    Column(modifier.padding(gutter()).testTag(LiveRecordingPlayerKeys.ERROR), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (error != null) {
            Text(errorText(error), style = SlouchcatType.bodySmall, color = c.tx)
            if (error != RecordingError.Gone && error != RecordingError.ProfileRequired) SlouchcatButton(stringResource(R.string.live_errors_retry), onClick = events::onRetry, kind = ButtonKind.Secondary, small = true)
        } else {
            LoadableContent(recording, onRetry = events::onRetry) {}
        }
    }
}

@Composable
private fun PlayerControls(
    r: LiveRecording?,
    state: RecordingState,
    position: RecordingPosition?,
    dragging: Long?,
    events: LiveRecordingPlayerEvents,
    across: Boolean,
    onDrag: (Long?) -> Unit,
    onTracks: () -> Unit,
) {
    val c = SlouchcatTheme.colors
    // A solid shade at the top and the bottom as the live player's (review M1: text ≥ 4.5:1 and
    // symbols ≥ 3:1 also over a bright picture), clear in the middle where the round buttons have their own ground.
    val shade = SlouchcatTokens.Color.Scrim.Solid
    // Re-check R1: the ground goes with the row, however high it grows (16:9 upright, 200 %): solid
    // behind the words, fading out only below them.
    Box(Modifier.fillMaxSize()) {
        Row(
            Modifier
                .fillMaxWidth()
                .align(Alignment.TopStart)
                .background(Brush.verticalGradient(0f to shade, 0.7f to shade, 1f to shade.copy(alpha = 0f)))
                .padding(start = 4.dp, end = 4.dp, top = 4.dp, bottom = FADE),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            SlouchcatIconButton(SlouchcatIcon.Back, stringResource(R.string.common_back), onClick = events::onBack)
            if (r != null) {
                Column(Modifier.weight(1f)) {
                    Text(r.title, style = SlouchcatType.strong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() })
                    Text(r.subtitle ?: r.channelName, style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (across) SlouchcatIconButton(SlouchcatIcon.Settings, stringResource(R.string.live_player_settings), onClick = onTracks, modifier = Modifier.testTag(LiveRecordingPlayerKeys.TRACKS))
            }
        }
        if (r != null && state.picture) {
            Row(Modifier.align(Alignment.Center), horizontalArrangement = Arrangement.spacedBy(24.dp), verticalAlignment = Alignment.CenterVertically) {
                RoundButton(SlouchcatIcon.Rew, stringResource(R.string.player_chrome_back10), 56.dp, onClick = { events.onSeekBy(-JUMP_S) }, modifier = Modifier.testTag(LiveRecordingPlayerKeys.BACK10), number = JUMP_S.toString())
                RoundButton(
                    if (state.wantsToPlay && !state.ended) SlouchcatIcon.Pause else SlouchcatIcon.Play,
                    stringResource(if (state.wantsToPlay && !state.ended) R.string.player_pause else R.string.player_play),
                    64.dp,
                    onClick = events::onTogglePause,
                    modifier = Modifier.testTag(LiveRecordingPlayerKeys.PAUSE),
                )
                RoundButton(SlouchcatIcon.Fwd, stringResource(R.string.player_chrome_forward10), 56.dp, onClick = { events.onSeekBy(JUMP_S) }, modifier = Modifier.testTag(LiveRecordingPlayerKeys.FWD10), number = JUMP_S.toString())
            }
            if (across) {
                BarColumn(
                    r, state, position, dragging, events, onDrag,
                    Modifier
                        .align(Alignment.BottomStart)
                        .background(Brush.verticalGradient(0f to shade.copy(alpha = 0f), 0.3f to shade, 1f to shade))
                        .padding(top = FADE),
                )
            }
        }
    }
}

/** The bar of the recording with its times and the sign «Aufnahme läuft» or «Zum aktuellen Stand». */
@Composable
private fun BarColumn(r: LiveRecording, state: RecordingState, position: RecordingPosition?, dragging: Long?, events: LiveRecordingPlayerEvents, onDrag: (Long?) -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Column(modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        if (position != null) {
            RecordingSeekBar(r, position, dragging, onDrag, events::onSeekTo)
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Text(timecode(dragging ?: position.positionMs), style = SlouchcatType.caption, color = c.tx2)
                Text(timecode(position.durationMs), style = SlouchcatType.caption, color = c.tx2)
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            when {
                state.ended -> Text(stringResource(R.string.live_rec_player_ended), style = SlouchcatType.label, color = c.tx)
                state.growing && position != null && position.durationMs - position.positionMs > EDGE_NEAR_MS -> SlouchcatButton(
                    stringResource(R.string.live_rec_player_running) + stringResource(R.string.format_separator) + stringResource(R.string.live_rec_player_toEdge),
                    onClick = events::onToEdge,
                    kind = ButtonKind.Secondary,
                    small = true,
                    modifier = Modifier.testTag(LiveRecordingPlayerKeys.EDGE),
                )
                state.growing -> Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    RecordDot()
                    Text(stringResource(R.string.live_rec_player_running), style = SlouchcatType.label, color = c.tx)
                }
                position != null -> Text(stringResource(R.string.live_rec_player_whole) + " " + timecode(position.durationMs), style = SlouchcatType.caption, color = c.tx2)
            }
        }
    }
}

/**
 * The line of the recording (`state.track` with `live.gap`): the part played, the pre-roll at the
 * start and the post-roll at the end lighter, a gap (a jump in time, not in the list) as a hatched
 * mark where it lies; tap or drag to seek; a slider for a screen reader.
 */
@Composable
private fun RecordingSeekBar(r: LiveRecording, position: RecordingPosition, dragging: Long?, onDrag: (Long?) -> Unit, onSeekTo: (Long) -> Unit) {
    val c = SlouchcatTheme.colors
    val duration = position.durationMs.coerceAtLeast(1)
    val shown = dragging ?: position.positionMs
    val share = (shown.toFloat() / duration).coerceIn(0f, 1f)
    val line = remember(r) { RecordingTimeline.of(r) }
    val gaps = r.gaps.map { line.listAt(it.from) }
    val pre = ((r.preMinutes ?: 0) * MINUTE_MS).toFloat() / duration
    // The post-roll only on a finished line: while it grows, its end is not written yet.
    val post = if (r.end != null && !r.state.running) ((r.postMinutes ?: 0) * MINUTE_MS).toFloat() / duration else 0f
    var width by remember { mutableFloatStateOf(1f) }
    val label = stringResource(R.string.live_rec_player_label)
    val value = timecode(shown) + " / " + timecode(duration) + (if (gaps.isNotEmpty()) ", " + com.slouchcat.app.mobile.media.pluralCount(R.plurals.live_rec_player_gaps, gaps.size) else "")
    val at = { fraction: Float -> (fraction.coerceIn(0f, 1f) * duration).toLong() }
    Box(
        Modifier
            .fillMaxWidth()
            .height(48.dp)
            .onSizeChanged { width = it.width.toFloat().coerceAtLeast(1f) }
            .pointerInput(duration) { detectTapGestures { onSeekTo(at(it.x / width)) } }
            .pointerInput(duration) {
                var last = 0L
                detectHorizontalDragGestures(
                    onDragStart = {
                        last = at(it.x / width)
                        onDrag(last)
                    },
                    onDragEnd = {
                        onDrag(null)
                        onSeekTo(last)
                    },
                    onDragCancel = { onDrag(null) },
                ) { change, _ ->
                    last = at(change.position.x / width)
                    onDrag(last)
                }
            }
            .semantics {
                contentDescription = label
                stateDescription = value
                progressBarRangeInfo = ProgressBarRangeInfo(share, 0f..1f)
                setProgress { target ->
                    onSeekTo(at(target))
                    true
                }
            }
            .testTag(LiveRecordingPlayerKeys.SEEK),
        contentAlignment = Alignment.CenterStart,
    ) {
        val rail = c.tx.copy(alpha = RAIL_ALPHA)
        val padding = c.tx.copy(alpha = PADDING_ALPHA)
        Box(
            Modifier
                .fillMaxWidth()
                .height(6.dp)
                .clip(RoundedCornerShape(3.dp))
                .drawBehind {
                    drawRect(rail)
                    if (pre > 0f) drawRect(padding, size = androidx.compose.ui.geometry.Size(size.width * pre.coerceAtMost(1f), size.height))
                    if (post > 0f) drawRect(padding, topLeft = androidx.compose.ui.geometry.Offset(size.width * (1f - post).coerceAtLeast(0f), 0f))
                    drawRect(c.accent, size = androidx.compose.ui.geometry.Size(size.width * share, size.height))
                    for (g in gaps) {
                        val x = size.width * (g.toFloat() / duration).coerceIn(0f, 1f)
                        val half = GAP_HALF.toPx()
                        clipRect(left = x - half, right = x + half) { drawRect(c.s1); stripes(GAP_STRIPE) }
                    }
                },
        )
        val knob = with(LocalDensity.current) { (width * share).toDp() }
        Box(Modifier.offset(x = knob - 7.dp).size(14.dp).clip(CircleShape).background(c.accent))
        if (gaps.isNotEmpty()) Box(Modifier.size(1.dp).testTag(LiveRecordingPlayerKeys.GAP))
    }
}

/** Upright under the picture (`hp-below`): title, line, the owner, «Details», «Ton und Untertitel», the gaps. */
@Composable
private fun Below(r: LiveRecording, state: RecordingState, events: LiveRecordingPlayerEvents, onTracks: () -> Unit) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(gutter()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(r.title, style = SlouchcatType.strong, color = c.tx)
        r.subtitle?.let { Text(it, style = SlouchcatType.bodySmall, color = c.tx) }
        Text(listOfNotNull(r.channelName, dateText(r.start) + ", " + recordingRange(r.start, r.end)).joinToString(sep), style = SlouchcatType.caption, color = c.tx2)
        r.ownedByOtherProfile?.let { owner ->
            Text(stringResource(R.string.live_rec_player_ofProfile, owner.profileName) + sep + stringResource(R.string.live_rec_player_noProgress), style = SlouchcatType.caption, color = c.tx2)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            SlouchcatButton(stringResource(R.string.live_recordings_details), onClick = events::onDetails, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Info, modifier = Modifier.testTag(LiveRecordingPlayerKeys.DETAILS))
            SlouchcatButton(stringResource(R.string.live_player_settings), onClick = onTracks, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Subs, modifier = Modifier.testTag(LiveRecordingPlayerKeys.TRACKS))
        }
        val lost = r.gaps.count { it.reason != com.slouchcat.core.api.generated.models.LiveRecordingGap.Reason.SOURCE_SWITCHED }
        // In the words of LS-09 (review N5): «Unvollständig: 1 Lücke, zusammen 2 Minuten.».
        if (lost > 0) {
            val gaps = r.gaps.filter { it.reason != com.slouchcat.core.api.generated.models.LiveRecordingGap.Reason.SOURCE_SWITCHED }
            val minutes = ((com.slouchcat.core.browse.live.LiveGapSummary.of(r.gaps, System.currentTimeMillis()).totalMs + MINUTE_MS / 2) / MINUTE_MS).toInt()
            Note(stringResource(R.string.live_recordings_detail_incomplete, com.slouchcat.app.mobile.media.pluralCount(R.plurals.live_recordings_gaps, gaps.size, minutes.toString())), warning = true)
        }
        if (state.audioOmitted) Text(stringResource(R.string.live_player_audioOmitted), style = SlouchcatType.caption, color = c.tx2)
    }
}

/** «Ton und Untertitel» of the recording: the tracks Media3 reads (all of them are kept, LTV-020); no choice of quality. */
@Composable
private fun TrackSheet(state: RecordingState, events: LiveRecordingPlayerEvents, onClose: () -> Unit) {
    var audio by rememberSaveable { mutableIntStateOf(0) }
    var text by rememberSaveable { mutableStateOf<Int?>(null) }
    val title = stringResource(R.string.live_player_settings)
    val unknown = stringResource(R.string.live_recordings_detail_trackUnknown)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        SectionTitle(stringResource(R.string.live_player_audio))
        Column(Modifier.fillMaxWidth().selectableGroup()) {
            state.audio.forEachIndexed { index, track ->
                Choice(track.label ?: track.language?.let { liveLanguageName(it) } ?: unknown, selected = index == audio) {
                    audio = index
                    events.onAudio(index)
                }
            }
        }
        SectionTitle(stringResource(R.string.live_player_subtitles))
        Column(Modifier.fillMaxWidth().selectableGroup()) {
            Choice(stringResource(R.string.player_tracks_off), selected = text == null) {
                text = null
                events.onText(null)
            }
            state.text.forEachIndexed { index, track ->
                Choice(track.label ?: track.language?.let { liveLanguageName(it) } ?: unknown, selected = index == text) {
                    text = index
                    events.onText(index)
                }
            }
        }
        SheetButtons(1) { m -> SlouchcatButton(stringResource(R.string.common_close), onClick = onClose, modifier = m) }
    }
}

private const val TICK_MS = 250L
private const val HIDE_MS = 4_500L
private const val JUMP_S = 10
private const val EDGE_NEAR_MS = 15_000L
private const val RAIL_ALPHA = 0.38f
private const val PADDING_ALPHA = 0.6f
private val GAP_HALF = 3.dp

/** How far the ground of the controls fades out beyond them. */
private val FADE = 24.dp

