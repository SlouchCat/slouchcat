package com.slouchcat.app.tv.live

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.IconAction
import com.slouchcat.app.tv.player.Scrub
import com.slouchcat.app.tv.player.timecode
import com.slouchcat.app.tv.ui.OnRemoteKey
import com.slouchcat.app.tv.ui.RemoteKey
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvActions
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDialog
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvRemoteKeys
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.browse.live.LiveRecordingPlay
import com.slouchcat.core.browse.live.playOffer
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.player.EngineTrack
import com.slouchcat.core.player.RecordingController
import com.slouchcat.core.player.RecordingError
import com.slouchcat.core.player.RecordingPosition
import com.slouchcat.core.player.RecordingStart
import com.slouchcat.core.player.RecordingState
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/*
 * LS-10 «Aufnahme-Player» of the TV app (concept 28 stage 5, `14` 3.10; mockup `tv/js/pages-2.js`
 * `#/live/recordings/:id/play`): the core's [RecordingController] on the app's player.
 */

/** What the page of LS-10 knows besides the controller: the recording, the question «Weiter ab …». */
data class RecordingPlayerUi(
    val recording: LiveRecording? = null,
    /** The question of `ResumeChoice` (`14` 3.10): the own place, until answered. */
    val ask: LiveRecordingPlay.Resume? = null,
    /** The recording could not be read: 404 (gone) or another refusal. */
    val failed: RecordingError? = null,
)

/**
 * LS-10 with [controller]: reads the recording, then plays it from where [from] says (`resume`: the
 * server's place, `start`: the programme, `full`: the start of the pre-roll). Without [from] and with
 * the own place («Weiter ab 35:12») it asks first; another profile's recording starts at the
 * programme without asking (DR-21).
 */
class LiveRecordingPlayerViewModel(
    private val id: String,
    private val from: String?,
    private val repository: LiveRecordingRepository,
    private val server: () -> HttpUrl?,
    controller: (CoroutineScope) -> RecordingController,
) : ViewModel() {
    val player: RecordingController = controller(viewModelScope)
    val state: StateFlow<RecordingState> = player.state

    private val _ui = MutableStateFlow(RecordingPlayerUi())
    val ui: StateFlow<RecordingPlayerUi> = _ui.asStateFlow()

    var ended = false
        private set

    init {
        load()
    }

    private fun load() {
        val base = server() ?: return
        viewModelScope.launch {
            when (val answer = repository.get(base, id)) {
                is ApiResult.Ok -> begin(answer.value)
                else -> _ui.value = RecordingPlayerUi(failed = RecordingController.refusal(answer))
            }
        }
    }

    private fun begin(recording: LiveRecording) {
        val pre = (recording.preMinutes ?: 0) * MINUTE
        val offer = recording.playOffer()
        val start = when {
            recording.ownedByOtherProfile != null -> RecordingStart.At(recording.start)
            from == LiveRecordingPlayRoute.FULL -> RecordingStart.At(recording.start - pre)
            from == LiveRecordingPlayRoute.START -> RecordingStart.At(recording.start)
            from == LiveRecordingPlayRoute.RESUME -> RecordingStart.Server
            offer is LiveRecordingPlay.Resume -> null
            else -> RecordingStart.Server
        }
        _ui.value = RecordingPlayerUi(recording, ask = (offer as? LiveRecordingPlay.Resume).takeIf { start == null })
        if (start != null) player.start(recording, start)
    }

    /** The answer of «Weiter ab 35:12» ([RecordingStart.Server]), «Von vorne» or «Ganze Aufnahme». */
    fun answer(from: String) {
        val recording = _ui.value.recording ?: return
        _ui.value = _ui.value.copy(ask = null)
        player.start(
            recording,
            when (from) {
                LiveRecordingPlayRoute.START -> RecordingStart.At(recording.start)
                LiveRecordingPlayRoute.FULL -> RecordingStart.At(recording.start - (recording.preMinutes ?: 0) * MINUTE)
                else -> RecordingStart.Server
            },
        )
    }

    /** The profile changes or the TV signs out: the session ends now. */
    fun end() {
        ended = true
        player.close()
    }

    override fun onCleared() {
        player.close()
    }

    private companion object {
        const val MINUTE = 60_000L
    }
}

/** What LS-10 can be asked to do. */
interface RecordingPlayerEvents {
    fun onTogglePause()
    fun onSeekTo(positionMs: Long)
    fun onSeekBy(seconds: Int)
    fun onToEdge()
    fun onAudio(index: Int)
    fun onText(index: Int?)
    fun onAnswer(from: String)
    fun onRetry()
    fun onBack()
    fun position(): RecordingPosition?
}

/** Focus keys and test tags of LS-10. */
object RecordingPlayerKeys {
    const val SURFACE = "rp-surface"
    const val BAR = "rp-bar"
    const val LINE = "rp-line"
    const val PAUSE = "rp-pause"
    const val BACK10 = "rp-back10"
    const val FORWARD10 = "rp-forward10"
    const val EDGE = "rp-edge"
    const val TRACKS = "rp-tracks"
    const val RETRY = "rp-retry"
    const val LEAVE = "rp-leave"
    const val AGAIN = "rp-again"
    const val ERROR = "rp-error"
    const val TOP = "rp-top"
    const val LOADING = "rp-loading"
    const val RESUME = "rp-resume"
    const val RESTART = "rp-restart"
    const val WHOLE = "rp-whole"
}

/**
 * LS-10 «Aufnahme-Player» on the TV (`14` 3.10; mockup `#/live/recordings/:id/play`): full screen,
 * the recording as the title. Without the bar: ←/→ spool (growing steps), OK and ↑/↓ show the bar,
 * the pause key pauses, 0–9 jump in per cent (the length is known). The bar: the time «35:12 /
 * 1:42:00» («wächst» while it runs), the line of the whole recording with pre- and post-roll lighter
 * and the gaps hatched, Pause, −10 s, +10 s, «Zum aktuellen Stand» while it runs, «Ton und
 * Untertitel». No channel keys (a recording has no channels). Back hides the bar, then leaves.
 * Another profile's recording: «Aufnahme von Mia · Fortschritt wird nicht gespeichert».
 */
@Composable
fun LiveRecordingPlayerScreen(
    state: RecordingState,
    ui: RecordingPlayerUi,
    events: RecordingPlayerEvents,
    modifier: Modifier = Modifier,
    remoteKeys: TvRemoteKeys? = null,
    surface: @Composable () -> Unit = {},
    autoHide: Boolean = true,
    now: () -> Long = System::currentTimeMillis,
) {
    val c = SlouchcatTheme.colors
    val focus = rememberFocusMemory()
    var bar by remember { mutableStateOf(false) }
    var tracks by remember { mutableStateOf(false) }
    var touched by remember { mutableIntStateOf(0) }
    val scrub = remember { Scrub() }
    var scrubbed by remember { mutableIntStateOf(0) }
    val recording = ui.recording ?: state.recording
    val error = ui.failed ?: state.error
    val position by produceState<RecordingPosition?>(null, bar, state.picture, scrubbed) {
        value = events.position()
        while (bar || state.wantsToPlay) {
            delay(TICK_MS)
            value = events.position()
        }
    }
    fun showBar() {
        bar = true
        touched++
        focus.focus(RecordingPlayerKeys.LINE)
    }
    fun spool(direction: Int, repeat: Boolean, at: Long) {
        val p = events.position() ?: return
        if (scrub.step(direction, at, p.positionMs, p.durationMs, repeat)) scrubbed++
        if (!bar) {
            bar = true
            focus.focus(RecordingPlayerKeys.LINE)
        }
        touched++
    }
    fun commit() {
        scrub.commit()?.let(events::onSeekTo)
        scrubbed++
    }
    LaunchedEffect(scrubbed) {
        if (scrub.targetMs == null) return@LaunchedEffect
        delay(Scrub.COMMIT_MS)
        commit()
    }
    // The bar hides 6 s after the last key, not while paused or spooling (mockup `barUntil`).
    LaunchedEffect(bar, touched, state.wantsToPlay, autoHide) {
        if (!bar || !autoHide || !state.wantsToPlay || scrub.targetMs != null) return@LaunchedEffect
        delay(BAR_MS)
        bar = false
        focus.focus(RecordingPlayerKeys.SURFACE)
    }
    if (remoteKeys != null) {
        OnRemoteKey(remoteKeys) { key ->
            touched++
            when (key) {
                RemoteKey.PlayPause, RemoteKey.Play, RemoteKey.Pause -> if (error == null) {
                    if (key == RemoteKey.PlayPause || (key == RemoteKey.Play) != state.wantsToPlay) events.onTogglePause()
                    if (!bar) showBar()
                }
                RemoteKey.Rewind, RemoteKey.FastForward -> if (error == null) spool(if (key == RemoteKey.FastForward) 1 else -1, repeat = false, at = now())
                RemoteKey.Stop -> events.onBack()
                RemoteKey.Next, RemoteKey.Previous -> Unit
            }
        }
    }
    BackHandler(enabled = bar && error == null && !state.ended) {
        bar = false
        focus.focus(RecordingPlayerKeys.SURFACE)
    }
    Box(
        modifier
            .fillMaxSize()
            .background(c.bg)
            .onPreviewKeyEvent { event ->
                if (event.type != KeyEventType.KeyDown || error != null || ui.ask != null) return@onPreviewKeyEvent false
                touched++
                digitOf(event)?.let { digit ->
                    val p = events.position() ?: return@onPreviewKeyEvent true
                    events.onSeekTo(p.durationMs * digit / DIGITS)
                    if (!bar) showBar()
                    return@onPreviewKeyEvent true
                }
                if (bar) return@onPreviewKeyEvent false
                when (event.key) {
                    Key.DirectionLeft, Key.DirectionRight -> {
                        spool(if (event.key == Key.DirectionLeft) -1 else 1, event.nativeKeyEvent.repeatCount > 0, event.nativeKeyEvent.eventTime)
                        true
                    }
                    Key.DirectionUp, Key.DirectionDown -> {
                        showBar()
                        true
                    }
                    Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> {
                        if (event.nativeKeyEvent.repeatCount == 0) {
                            events.onTogglePause()
                            showBar()
                        }
                        true
                    }
                    else -> false
                }
            },
    ) {
        if (state.picture && error == null) surface()
        Box(
            Modifier
                .fillMaxSize()
                .focusProperties { canFocus = error == null && !bar && !state.ended }
                .focusKey(focus, RecordingPlayerKeys.SURFACE)
                .testTag(RecordingPlayerKeys.SURFACE)
                .semantics { contentDescription = recording?.title.orEmpty() }
                .focusable(),
        )
        if (recording != null && (bar || !state.wantsToPlay || state.starting) && error == null) {
            TopInfo(recording, state, Modifier.align(Alignment.TopStart).padding(start = TvDimens.safeX, top = TvDimens.safeY, end = TvDimens.safeX))
        }
        if (error == null && recording != null && state.starting && ui.ask == null) {
            TvBusy(stringResource(R.string.live_rec_player_loading, recording.title), Modifier.align(Alignment.Center).testTag(RecordingPlayerKeys.LOADING))
        }
        when {
            error != null -> PlayerError(error, focus, events, Modifier.align(Alignment.Center))
            state.ended && !state.growing -> Column(
                Modifier.align(Alignment.Center).semantics(mergeDescendants = false) { liveRegion = LiveRegionMode.Polite },
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(TvDimens.l),
            ) {
                Text(stringResource(R.string.live_rec_player_ended), style = TvType.h2, color = c.tx)
                Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                    TvButton(stringResource(R.string.live_rec_player_again), onClick = events::onTogglePause, icon = SlouchcatIcon.Refresh.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusKey(focus, RecordingPlayerKeys.AGAIN).testTag(RecordingPlayerKeys.AGAIN))
                    TvButton(stringResource(R.string.live_rec_mine), onClick = events::onBack, icon = SlouchcatIcon.Film.vector, modifier = Modifier.focusKey(focus, RecordingPlayerKeys.LEAVE).testTag(RecordingPlayerKeys.LEAVE))
                }
            }
            bar && recording != null -> Bar(recording, state, position, scrub.targetMs, focus, events, onSpool = ::spool, onCommit = ::commit, onTracks = { tracks = true }, Modifier.align(Alignment.BottomCenter))
        }
    }
    if (tracks) {
        TracksMenu(state, onAudio = { events.onAudio(it); tracks = false; focus.restore() }, onText = { events.onText(it); tracks = false; focus.restore() }, onDismiss = { tracks = false; focus.restore() })
    }
    ui.ask?.let { asked -> ResumeQuestion(asked, recording, events::onAnswer) }
    val start = when {
        error == RecordingError.Gone || error == RecordingError.NotPlayable || error == RecordingError.TranscodeOff || error == RecordingError.ProfileRequired -> RecordingPlayerKeys.LEAVE
        error != null -> RecordingPlayerKeys.RETRY
        state.ended && !state.growing -> RecordingPlayerKeys.AGAIN
        bar -> RecordingPlayerKeys.LINE
        else -> RecordingPlayerKeys.SURFACE
    }
    // A new error picture or the end: its first button, not the one the picture before had.
    LaunchedEffect(error, state.ended) { if (error != null || state.ended) focus.focus(start) }
    focus.StartFocus(start, error, state.ended)
}

/** The title at the top (`tvr-top`): title, channel and day, «● Aufnahme läuft», another profile's. */
@Composable
private fun TopInfo(recording: LiveRecording, state: RecordingState, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    Column(
        modifier
            .widthIn(max = TvDimens.Browse.ProfileList)
            .background(SlouchcatTokens.Color.Scrim.Solid, androidx.compose.foundation.shape.RoundedCornerShape(TvDimens.radiusPanel))
            .padding(horizontal = TvDimens.l, vertical = TvDimens.m)
            .testTag(RecordingPlayerKeys.TOP),
        verticalArrangement = Arrangement.spacedBy(TvDimens.xs),
    ) {
        Text(fullTitle(recording.title, recording.subtitle), style = TvType.h2, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(listOf(recording.channelName, whenText(recording.start)).joinToString(sep), style = TvType.body, color = c.tx2)
        if (state.growing) RecordingSign(stringResource(R.string.live_rec_player_running))
        recording.ownedByOtherProfile?.let { other ->
            Text(stringResource(R.string.live_rec_player_ofProfile, other.profileName) + sep + stringResource(R.string.live_rec_player_noProgress), style = TvType.body, color = c.tx2)
        }
    }
}

/** The bar at the bottom: time, the line with gaps, the buttons. The line has the focus first; ←/→ spool there. */
@Composable
private fun Bar(
    recording: LiveRecording,
    state: RecordingState,
    position: RecordingPosition?,
    target: Long?,
    focus: com.slouchcat.app.tv.ui.FocusMemory,
    events: RecordingPlayerEvents,
    onSpool: (Int, Boolean, Long) -> Unit,
    onCommit: () -> Unit,
    onTracks: () -> Unit,
    modifier: Modifier,
) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    val at = target ?: position?.positionMs ?: 0L
    val duration = position?.durationMs ?: 0L
    val share = if (duration > 0) (at.toFloat() / duration).coerceIn(0f, 1f) else 0f
    val gaps = recording.gaps.count { it.reason != com.slouchcat.core.api.generated.models.LiveRecordingGap.Reason.SOURCE_SWITCHED }
    Column(
        modifier
            .fillMaxWidth()
            .background(SlouchcatTokens.Tv.Color.ShadeStrong)
            .padding(horizontal = TvDimens.safeX, vertical = TvDimens.safeY)
            .testTag(RecordingPlayerKeys.BAR),
        verticalArrangement = Arrangement.spacedBy(TvDimens.m),
    ) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            Text(
                listOfNotNull(timecode(at) + " / " + timecode(duration), stringResource(R.string.live_rec_player_growing).takeIf { state.growing }).joinToString(sep),
                style = TvType.bodyStrong,
                color = c.tx,
                modifier = Modifier.weight(1f),
            )
            if (gaps > 0) Text(pluralCount(R.plurals.live_rec_player_gaps, gaps), style = TvType.small, color = c.tx2)
            if ((recording.preMinutes ?: 0) > 0 || (recording.postMinutes ?: 0) > 0) Text(stringResource(R.string.live_rec_player_padding), style = TvType.small, color = c.tx2)
        }
        val label = stringResource(R.string.live_rec_player_whole)
        val toggle = stringResource(if (state.wantsToPlay) R.string.player_pause else R.string.player_play)
        Box(
            Modifier
                .fillMaxWidth()
                .focusKey(focus, RecordingPlayerKeys.LINE)
                .testTag(RecordingPlayerKeys.LINE)
                .onKeyEvent { event ->
                    if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                    when (event.key) {
                        Key.DirectionLeft, Key.DirectionRight -> {
                            onSpool(if (event.key == Key.DirectionLeft) -1 else 1, event.nativeKeyEvent.repeatCount > 0, event.nativeKeyEvent.eventTime)
                            true
                        }
                        Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> {
                            if (event.nativeKeyEvent.repeatCount == 0) {
                                if (target != null) onCommit() else events.onTogglePause()
                            }
                            true
                        }
                        else -> false
                    }
                }
                .semantics {
                    contentDescription = label
                    stateDescription = timecode(at) + " / " + timecode(duration)
                    progressBarRangeInfo = ProgressBarRangeInfo(share, 0f..1f)
                    onClick(toggle) {
                        events.onTogglePause()
                        true
                    }
                }
                .focusable(),
        ) {
            val start = recording.start
            val end = recording.end ?: state.edgeMs ?: System.currentTimeMillis()
            RecordingLine(start, end, (recording.preMinutes ?: 0) * MINUTE_MS, (recording.postMinutes ?: 0) * MINUTE_MS, recording.gaps, state.edgeMs ?: end, height = TvDimens.Card.Progress * 3, position = share)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
            IconAction(
                if (state.wantsToPlay) SlouchcatIcon.Pause.vector else SlouchcatIcon.Play.vector,
                toggle,
                onClick = events::onTogglePause,
                modifier = Modifier.focusKey(focus, RecordingPlayerKeys.PAUSE).testTag(RecordingPlayerKeys.PAUSE),
            )
            NumberAction(SlouchcatIcon.Rew.vector, stringResource(R.string.player_chrome_back10), SPOOL_S.toString(), onClick = { events.onSeekBy(-SPOOL_S) }, modifier = Modifier.focusKey(focus, RecordingPlayerKeys.BACK10).testTag(RecordingPlayerKeys.BACK10))
            NumberAction(SlouchcatIcon.Fwd.vector, stringResource(R.string.player_chrome_forward10), SPOOL_S.toString(), onClick = { events.onSeekBy(SPOOL_S) }, modifier = Modifier.focusKey(focus, RecordingPlayerKeys.FORWARD10).testTag(RecordingPlayerKeys.FORWARD10))
            if (state.growing) {
                TvButton(stringResource(R.string.live_rec_player_toEdge), onClick = events::onToEdge, icon = RecordingIcons.Record, modifier = Modifier.focusKey(focus, RecordingPlayerKeys.EDGE).testTag(RecordingPlayerKeys.EDGE))
            }
            Box(Modifier.weight(1f))
            if (state.audio.size > 1 || state.text.isNotEmpty()) {
                TvButton(stringResource(R.string.player_tracks_audio) + " · " + stringResource(R.string.player_tracks_subtitles), onClick = onTracks, icon = SlouchcatIcon.Audio.vector, modifier = Modifier.focusKey(focus, RecordingPlayerKeys.TRACKS).testTag(RecordingPlayerKeys.TRACKS))
            }
        }
    }
}

/** «Ton» and «Untertitel» of the recording: every track Media3 reads from it (LTV-020). */
@Composable
private fun TracksMenu(state: RecordingState, onAudio: (Int) -> Unit, onText: (Int?) -> Unit, onDismiss: () -> Unit) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    TvSideMenu(stringResource(R.string.player_tracks_audio), onDismiss = onDismiss, initialFocus = first) {
        state.audio.forEachIndexed { index, track ->
            TvMenuItem(trackLabel(track), onClick = { onAudio(index) }, chevron = false, modifier = if (index == 0) Modifier.focusRequester(first) else Modifier)
        }
        if (state.text.isNotEmpty()) {
            Text(stringResource(R.string.player_tracks_subtitles), style = TvType.largeStrong, color = c.tx, modifier = Modifier.padding(top = TvDimens.l))
            TvMenuItem(stringResource(R.string.player_tracks_off), onClick = { onText(null) }, chevron = false, modifier = if (state.audio.isEmpty()) Modifier.focusRequester(first) else Modifier)
            state.text.forEachIndexed { index, track -> TvMenuItem(trackLabel(track), onClick = { onText(index) }, chevron = false) }
        }
    }
}

@Composable
private fun trackLabel(track: EngineTrack): String =
    track.label?.takeIf { it.isNotBlank() } ?: track.language?.let { liveLanguageName(it) } ?: stringResource(R.string.player_tracks_unknown)

/** `ResumeChoice` (`14` 3.10): «Weiter ab 35:12», «Von vorne», «Ganze Aufnahme» (with the pre-roll). */
@Composable
private fun ResumeQuestion(asked: LiveRecordingPlay.Resume, recording: LiveRecording?, onAnswer: (String) -> Unit) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    TvDialog(recording?.title ?: stringResource(R.string.live_rec_player_recording), onDismiss = { onAnswer(LiveRecordingPlayRoute.RESUME) }, initialFocus = first) {
        Text(stringResource(R.string.live_rec_player_resumeBody), style = TvType.large, color = c.tx2)
        TvActions(vertical = true) {
            TvButton(stringResource(R.string.live_rec_player_resume, timecode(asked.positionMs)), onClick = { onAnswer(LiveRecordingPlayRoute.RESUME) }, icon = SlouchcatIcon.Play.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusRequester(first).testTag(RecordingPlayerKeys.RESUME))
            TvButton(stringResource(R.string.live_rec_player_restart), onClick = { onAnswer(LiveRecordingPlayRoute.START) }, icon = SlouchcatIcon.Rew.vector, modifier = Modifier.testTag(RecordingPlayerKeys.RESTART))
            if ((recording?.preMinutes ?: 0) > 0) TvButton(stringResource(R.string.live_rec_player_whole), onClick = { onAnswer(LiveRecordingPlayRoute.FULL) }, icon = SlouchcatIcon.Film.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingPlayerKeys.WHOLE))
        }
    }
}

/** The error pictures of LS-10 (`14` 3.10, 4.12): one sentence, «Erneut versuchen» where it can help, «Meine Aufnahmen». */
@Composable
private fun PlayerError(error: RecordingError, focus: com.slouchcat.app.tv.ui.FocusMemory, events: RecordingPlayerEvents, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val text = when (error) {
        RecordingError.Gone -> stringResource(R.string.live_rec_player_gone)
        RecordingError.NotPlayable -> stringResource(R.string.live_rec_player_notPlayable)
        RecordingError.TranscodeOff -> stringResource(R.string.live_rec_player_transcodeOff)
        RecordingError.Busy -> stringResource(R.string.live_errors_busy)
        RecordingError.StreamLimit -> stringResource(R.string.player_streamLimit_bodyUnknown)
        RecordingError.WatchLimit -> stringResource(R.string.player_watchLimit_bodyUnknown)
        RecordingError.ProfileRequired -> stringResource(R.string.live_errors_profileRequired)
        RecordingError.Network -> stringResource(R.string.app_state_offline)
        RecordingError.Failed -> stringResource(R.string.live_errors_failed)
    }
    val retry = error in setOf(RecordingError.Busy, RecordingError.Network, RecordingError.Failed, RecordingError.StreamLimit, RecordingError.WatchLimit)
    Column(
        modifier.widthIn(max = TvDimens.Browse.ProfileList).padding(TvDimens.safeX).testTag(RecordingPlayerKeys.ERROR).semantics(mergeDescendants = false) { liveRegion = LiveRegionMode.Assertive },
        verticalArrangement = Arrangement.spacedBy(TvDimens.l),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(text, style = TvType.large, color = c.tx2, textAlign = TextAlign.Center)
        Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            if (retry) TvButton(stringResource(R.string.live_errors_retry), onClick = events::onRetry, icon = SlouchcatIcon.Refresh.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusKey(focus, RecordingPlayerKeys.RETRY).testTag(RecordingPlayerKeys.RETRY))
            TvButton(stringResource(R.string.live_rec_mine), onClick = events::onBack, icon = SlouchcatIcon.Film.vector, kind = if (retry) TvButtonKind.Standard else TvButtonKind.Primary, modifier = Modifier.focusKey(focus, RecordingPlayerKeys.LEAVE).testTag(RecordingPlayerKeys.LEAVE))
        }
    }
}

@Composable
private fun pluralCount(id: Int, count: Int): String = com.slouchcat.app.tv.browse.pluralCount(id, count)

private const val MINUTE_MS = 60_000L
private const val TICK_MS = 250L
private const val BAR_MS = 6_000L
private const val SPOOL_S = 10
private const val DIGITS = 10
