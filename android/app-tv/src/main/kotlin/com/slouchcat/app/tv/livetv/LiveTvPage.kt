package com.slouchcat.app.tv.livetv

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.IconAction
import com.slouchcat.app.tv.recordings.RecordTarget
import com.slouchcat.app.tv.recordings.RecordingsArea
import com.slouchcat.app.tv.recordings.TvRecordings
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.shell.besideClock
import com.slouchcat.app.tv.ui.BadgeTone
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.LocalOpenedByHeldOk
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvBadge
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.browse.recordings.rowMark
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveNowNext
import com.slouchcat.core.player.LiveTvZapping
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Test tags of the page «Fernsehen». */
internal object LiveTvPageKeys {
    const val PAGE = "livetv-page"
    const val GUIDE = "livetv-page-guide"
    const val HINT = "livetv-page-hint"
    const val MENU = "livetv-row-menu"
    const val MENU_WATCH = "livetv-row-menu-watch"
    const val MENU_FAVORITE = "livetv-row-menu-favorite"
    const val MENU_OPEN = "livetv-page-menu-open"
    const val MENU_RECORD = "livetv-row-menu-record"
    const val MENU_GUIDE = "livetv-row-menu-guide"

    fun row(channelId: Long) = "livetv-page-row-$channelId"

    fun star(channelId: Long) = "livetv-page-star-$channelId"

    fun record(channelId: Long) = "livetv-page-record-$channelId"

    fun lastSeen(channelId: Long) = "livetv-page-last-$channelId"

    fun recording(channelId: Long) = "livetv-page-recording-$channelId"

    fun group(choice: LiveTvGroup) = "livetv-page-" + LiveTvListKeys.group(choice)
}

/** What the page «Fernsehen» asks of its feature. */
internal interface LiveTvPageEvents {
    /** A line chosen: the live picture opens with its channel (E-M2: only now a reception). */
    fun onWatch(channelId: Long)

    fun onFavorite(channelId: Long)

    fun onGroup(choice: LiveTvGroup)

    /** The programme guide at [channelId] (the key Guide, «Programmführer», the menu of a line). */
    fun onGuide(channelId: Long?)

    fun onRetry()

    fun onBack()
}

/** The keys of the page's focus memory. */
internal object LiveTvPageFocus {
    const val GUIDE = "guide"
    const val LOADING = "loading"

    fun row(id: Long) = "row-$id"

    fun star(id: Long) = "star-$id"

    fun record(id: Long) = "rec-$id"

    fun group(choice: LiveTvGroup) = "g-" + LiveTvListKeys.group(choice)
}

/**
 * The page «Fernsehen» (concept 32, E-M2, E-M16, E-M17; 14.2 and 14.9): in the frame of the shell,
 * without a live picture: «Fernsehen» and «Programmführer» on top; on the left the group choice and
 * the channels of the group with number, logo, name, now and next, «Zuletzt gesehen» and the word of
 * a recording; on the right the recording area ([recordings], only when the profile has
 * recordings, E-M9). A line: OK opens the live picture with its channel; Right goes into the line,
 * first the star, then «Aufnehmen» (E-M4), and from its last button on into the area; Left back to
 * the line. The menu key and OK held open the menu of the line («Schauen», the star,
 * «Aufnehmen», «Programmführer»); a line says so. Guide and Info open the programme guide at the line, digits
 * jump to the number, Channel +/− by a page. The page starts at the channel watched last, else the
 * one with the smallest number; back from the picture at the channel that ran. Under the open guide
 * ([active] false) the page asks for no focus (N-2 of the closing review of 7c).
 */
@Composable
internal fun LiveTvPage(
    ui: LiveTvUi,
    lastSeen: Long?,
    returned: Long?,
    onReturned: () -> Unit,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    focus: FocusMemory,
    recordings: TvRecordings?,
    onAllRecordings: (() -> Unit)?,
    events: LiveTvPageEvents,
    active: Boolean = true,
) {
    val start = LocalContentStart.current
    Column(
        Modifier.fillMaxSize().testTag(LiveTvPageKeys.PAGE).padding(start = start, end = TvDimens.safeX, top = TvDimens.safeY),
        verticalArrangement = Arrangement.spacedBy(TvDimens.l),
    ) {
        val ready = ui.list as? ChannelList.Ready
        Row(Modifier.besideClock(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.xl)) {
            Text(stringResource(R.string.liveTv_title), style = TvType.h1, modifier = Modifier.weight(1f).semantics { heading() })
            if (ready != null) {
                TvButton(
                    stringResource(R.string.liveTv_guide),
                    onClick = { events.onGuide(lastSeen) },
                    icon = SlouchcatIcon.Grid.vector,
                    modifier = Modifier.focusKey(focus, LiveTvPageFocus.GUIDE).testTag(LiveTvPageKeys.GUIDE),
                )
            }
        }
        Box(Modifier.weight(1f).fillMaxWidth()) {
            when {
                ui.list == ChannelList.Loading -> {
                    // The shell hands the focus over after the rail closed: the memory tries for some frames.
                    ListLoading(Modifier.focusKey(focus, LiveTvPageFocus.LOADING))
                    if (active) focus.StartFocus(LiveTvPageFocus.LOADING)
                }
                ready == null -> message(ui)?.let { notice ->
                    Message(notice, ui, PageMessageEvents(events), listOpen = false, onList = null)
                }
                else -> Row(Modifier.fillMaxSize(), horizontalArrangement = Arrangement.spacedBy(TvDimens.xxl)) {
                    Channels(ui, lastSeen, returned, onReturned, clock, logo, focus, recordings, events, active, Modifier.weight(1f).fillMaxHeight())
                    // The area also when the storage did not answer: it says so with «Erneut versuchen» (H-10 of the review of 7c).
                    if (recordings != null && (recordings.available || recordings.failed)) {
                        RecordingsArea(
                            recordings,
                            focus,
                            onAll = onAllRecordings,
                            modifier = Modifier.width(TvDimens.Menu.Width).fillMaxHeight(),
                        )
                    }
                }
            }
        }
    }
}

/** A message of the page («Zurück» leaves the page; there is no picture, no channel to step to). */
private class PageMessageEvents(private val page: LiveTvPageEvents) : LiveTvEvents {
    override fun onRetry() = page.onRetry()

    override fun onBack() = page.onBack()

    override fun onPlay(channelId: Long) = page.onWatch(channelId)

    override fun onStep(delta: Int, repeat: Boolean) = Unit

    override fun onRelease() = Unit

    override fun onDigit(digit: Int) = Unit

    override fun onConfirm(): Boolean = false

    override fun onGroup(choice: LiveTvGroup) = page.onGroup(choice)

    override fun onFavorite(channelId: Long) = page.onFavorite(channelId)

    override fun onAudio(index: Int) = Unit

    override fun onPlayPause() = Unit

    override fun onLive() = Unit

    override fun onGuide(channelId: Long?) = page.onGuide(channelId)

    override fun onListShown(shown: Boolean) = Unit
}

/** The group choice and the lines of the channels. */
@Composable
private fun Channels(
    ui: LiveTvUi,
    lastSeen: Long?,
    returned: Long?,
    onReturned: () -> Unit,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    focus: FocusMemory,
    recordings: TvRecordings?,
    events: LiveTvPageEvents,
    active: Boolean,
    modifier: Modifier,
) {
    val c = SlouchcatTheme.colors
    // Made again only for another list or group: there are up to 29 000 channels and hundreds of groups.
    val shown = remember(ui.list, ui.group) { ui.shown }
    val groups = remember(ui.list, ui.group) { ui.groups }
    val list = rememberLazyListState()
    val scope = rememberCoroutineScope()
    var focused by remember { mutableIntStateOf(0) }
    var typed by remember { mutableStateOf("") }
    var menu by remember { mutableStateOf<LiveChannel?>(null) }
    // The menu opened by OK held: the release of that OK still comes and must not choose «Schauen».
    var heldMenu by remember { mutableStateOf(false) }
    val separator = stringResource(R.string.format_separator)
    val notPlayable = stringResource(R.string.liveTv_notPlayableHere)
    val withRecordings = recordings?.available == true

    fun focusRow(index: Int) {
        if (shown.isEmpty()) return
        val target = index.coerceIn(0, shown.lastIndex)
        scope.launch {
            list.scrollToItem(target)
            withFrameNanos { }
            focus.focus(LiveTvPageFocus.row(shown[target].id))
        }
    }

    Column(
        modifier.onKeyEvent { event ->
            if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
            val digit = DIGITS[event.key]
            when {
                // Guide and Info open the guide at the line, as on the list over the picture (H-1 of the review of 7c).
                event.key == Key.Guide || event.key == Key.Info -> {
                    // Held it acts once: the press that closed the guide does not open it again.
                    if (event.nativeKeyEvent.repeatCount == 0) events.onGuide(shown.getOrNull(focused)?.id ?: lastSeen)
                    true
                }
                digit != null -> {
                    // Jump to the number: the channel with the smallest number at or after it.
                    typed = (typed + digit).takeLast(LiveTvZapping.MAX_DIGITS)
                    val number = typed.toInt()
                    focusRow(shown.indices.filter { shown[it].number >= number }.minByOrNull { shown[it].number } ?: shown.lastIndex)
                    true
                }
                event.key == Key.ChannelUp -> {
                    focusRow(focused - PAGE)
                    true
                }
                event.key == Key.ChannelDown -> {
                    focusRow(focused + PAGE)
                    true
                }
                else -> false
            }
        },
        verticalArrangement = Arrangement.spacedBy(TvDimens.m),
    ) {
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(TvDimens.s)) {
            for (group in groups) {
                val selected = group == ui.group
                TvButton(
                    groupName(group),
                    onClick = { events.onGroup(group) },
                    small = true,
                    kind = if (selected) TvButtonKind.Primary else TvButtonKind.Standard,
                    modifier = Modifier.focusKey(focus, LiveTvPageFocus.group(group)).testTag(LiveTvPageKeys.group(group)),
                )
            }
        }
        Text(stringResource(R.string.tv_liveTv_menuHint), style = TvType.small, color = c.tx3, modifier = Modifier.testTag(LiveTvPageKeys.HINT))
        if (shown.isEmpty()) {
            Text(stringResource(if (ui.group == LiveTvGroup.Favorites) R.string.liveTv_noFavorites else R.string.liveTv_emptyGroup), style = TvType.body, color = c.tx2)
        }
        LazyColumn(state = list, verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap), modifier = Modifier.fillMaxWidth()) {
            itemsIndexed(shown, key = { _, channel -> channel.id }) { index, channel ->
                ChannelLine(
                    channel,
                    lastSeen = channel.id == lastSeen,
                    clock = clock,
                    logo = logo,
                    focus = focus,
                    recordings = recordings?.takeIf { withRecordings },
                    numberText = stringResource(R.string.liveTv_number, channel.number).let { if (channel.unplayable != null) it + separator + notPlayable else it },
                    events = events,
                    onMenu = {
                        heldMenu = false
                        menu = channel
                    },
                    onHeld = {
                        heldMenu = true
                        menu = channel
                    },
                    modifier = Modifier.onFocusChanged { if (it.hasFocus) focused = index },
                )
            }
        }
    }
    menu?.let { channel ->
        LineMenu(
            channel,
            recordings = recordings?.takeIf { withRecordings },
            logo = logo,
            events = events,
            held = heldMenu,
            onClose = {
                menu = null
                focus.restore()
            },
        )
    }
    // The start: the channel watched last, else the first of the group (the smallest number); the group choice when the group is empty.
    val startKey = when {
        shown.isEmpty() -> LiveTvPageFocus.group(ui.group)
        else -> LiveTvPageFocus.row(shown.firstOrNull { it.id == lastSeen }?.id ?: shown.first().id)
    }
    LaunchedEffect(startKey) {
        if (returned != null) return@LaunchedEffect
        val index = shown.indexOfFirst { LiveTvPageFocus.row(it.id) == startKey }
        // The line before it stays whole above it: the start line is not the first one cut at the top (H-9 of the design review of 7c).
        if (index > 1) list.scrollToItem(index - 1)
    }
    // Under the open guide the page asks for nothing: new channels there must not take the focus
    // from the guide; closed again, the start runs (N-2 of the closing review of 7c).
    if (active) focus.StartFocus(startKey, shown.size, ui.group)
    // Back from the picture: the line of the channel that ran, scrolled into view first: a line far
    // down the list is not composed yet and could not take the focus (W-2 of the review of 7c).
    LaunchedEffect(returned) {
        val id = returned ?: return@LaunchedEffect
        val index = shown.indexOfFirst { it.id == id }
        if (index >= 0) {
            list.scrollToItem(index)
            withFrameNanos { }
        }
        focus.focus(LiveTvPageFocus.row(id))
        onReturned()
    }
    LaunchedEffect(typed) {
        if (typed.isEmpty()) return@LaunchedEffect
        delay(LiveTvZapping.DIGIT_WAIT_MS)
        typed = ""
    }
}

@Composable
internal fun groupName(group: LiveTvGroup): String = when (group) {
    LiveTvGroup.All -> stringResource(R.string.liveTv_all)
    LiveTvGroup.Favorites -> stringResource(R.string.liveTv_favorites)
    is LiveTvGroup.Named -> group.name
}

/** The label of the button «Aufnehmen» of a line: record, open (another profile's), end (running), call off (waiting). */
@Composable
internal fun recordLabel(channel: LiveChannel, mark: LiveRecordingMark?): String = when {
    mark == null -> stringResource(R.string.liveTv_recordings_row_record, channel.name)
    mark.canEdit != true -> stringResource(R.string.liveTv_recordings_row_open, channel.name)
    mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording -> stringResource(R.string.liveTv_recordings_row_stop, channel.name)
    else -> stringResource(R.string.liveTv_recordings_row_cancel, channel.name)
}

/** The short word of the button «Aufnehmen» of a line, shown in focus; [recordLabel] is said. */
@Composable
private fun recordWord(mark: LiveRecordingMark?): String = stringResource(
    when {
        mark == null -> R.string.liveTv_recordings_choice_record
        mark.canEdit != true -> R.string.liveTv_recordings_choice_open
        mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording -> R.string.liveTv_recordings_choice_stop
        else -> R.string.liveTv_recordings_choice_cancel
    },
)

/** What «Aufnehmen» records for a line: the programme now, or from now without programme data (W-C of the review of 7b). */
internal fun recordTarget(channel: LiveChannel, logo: Any?): RecordTarget {
    val now = channel.now
    return RecordTarget(channel.id, channel.name, logo, now?.title, now?.start, now?.end, running = true)
}

/**
 * The button «Aufnehmen» of a line acts on the mark of the programme now ([rowMark]): without one
 * «Aufnehmen»; with one the profile may change, «Aufnahme beenden» or «Aufnahme absagen» after the
 * question. A mark the profile may not change opens the recording («Aufnahme öffnen», as the phone).
 */
internal fun recordAction(channel: LiveChannel, recordings: TvRecordings, logo: Any?): (() -> Unit)? {
    val mark = rowMark(channel.now)
    return when {
        mark == null -> ({ recordings.record(recordTarget(channel, logo)) })
        mark.canEdit == true -> ({ recordings.stopMark(mark, channel.now?.title ?: channel.name, ask = true) })
        else -> recordings.openRecording?.let { open -> { open(mark.id) } }
    }
}

/**
 * A line of the page: the line itself (OK watches; OK held and the menu key open its menu), the
 * star and, with recordings, «Aufnehmen» beside it as round buttons (E-M4, E-M16).
 */
@Composable
private fun ChannelLine(
    channel: LiveChannel,
    lastSeen: Boolean,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    focus: FocusMemory,
    recordings: TvRecordings?,
    numberText: String,
    events: LiveTvPageEvents,
    onMenu: () -> Unit,
    onHeld: () -> Unit,
    modifier: Modifier,
) {
    val c = SlouchcatTheme.colors
    val mark = rowMark(channel.now)
    val recording = mark?.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording
    val star = stringResource(if (channel.favorite) R.string.liveTv_removeFavorite else R.string.liveTv_addFavorite)
    val menuLabel = stringResource(R.string.tv_liveTv_menu, channel.name)
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
        TvMenuItem(
            channel.name,
            onClick = { events.onWatch(channel.id) },
            subtitle = numberText,
            chevron = false,
            leading = { LiveLogo(logo(channel), TvDimens.Menu.IconBox) },
            below = { focused ->
                Column(verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                    if (lastSeen || (recordings != null && mark != null)) {
                        Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.s)) {
                            if (recordings != null && mark != null) {
                                TvBadge(
                                    stringResource(if (recording) R.string.liveTv_recordings_state_recording else R.string.liveTv_recordings_state_waiting),
                                    tone = if (recording) BadgeTone.Accent else BadgeTone.Warn,
                                    icon = if (recording) null else SlouchcatIcon.Clock.vector,
                                    onLight = focused,
                                    modifier = Modifier.testTag(LiveTvPageKeys.recording(channel.id)),
                                )
                            }
                            if (lastSeen) TvBadge(stringResource(R.string.liveTv_lastWatched), icon = SlouchcatIcon.Clock.vector, onLight = focused, modifier = Modifier.testTag(LiveTvPageKeys.lastSeen(channel.id)))
                        }
                    }
                    NowAndNext(LiveNowNext.of(channel, clock.now), clock, TvDimens.Card.Wide, noGuide = true, tint = if (focused) c.bg else null)
                }
            },
            onLongClick = onHeld,
            modifier = Modifier
                .weight(1f)
                .onKeyEvent { event ->
                    if (event.type == KeyEventType.KeyDown && event.key == Key.Menu) {
                        onMenu()
                        true
                    } else {
                        false
                    }
                }
                .semantics { customActions = listOf(CustomAccessibilityAction(menuLabel) { onMenu(); true }) }
                .focusKey(focus, LiveTvPageFocus.row(channel.id))
                .testTag(LiveTvPageKeys.row(channel.id)),
        )
        IconAction(
            SlouchcatIcon.Star.vector,
            star + stringResource(R.string.format_separator) + channel.name,
            onClick = { events.onFavorite(channel.id) },
            pressed = channel.favorite,
            modifier = Modifier.focusKey(focus, LiveTvPageFocus.star(channel.id)).testTag(LiveTvPageKeys.star(channel.id)),
        )
        val record = recordings?.let { recordAction(channel, it, logo(channel)) }
        if (recordings != null && record != null) {
            // Shown below it only the short word, said the whole sentence with the channel (K-2 of
            // the design review of 7c): the word stays inside the list and off the line's texts.
            IconAction(
                recordIcon(mark),
                recordWord(mark),
                said = recordLabel(channel, mark),
                labelAlign = Alignment.End,
                // Below the two round buttons, right of the line's texts.
                labelWidth = TvDimens.Browse.IconButton * 2 + TvDimens.l,
                onClick = record,
                pressed = mark != null,
                modifier = Modifier.focusKey(focus, LiveTvPageFocus.record(channel.id)).testTag(LiveTvPageKeys.record(channel.id)),
            )
        }
    }
}

/**
 * The menu of a line (E-M16, mockup `chan-menu`): «Jetzt · Titel» or «Keine Programmdaten» on top;
 * «Schauen» (first, with the focus), the star, with recordings «Aufnehmen» or «Aufnahme beenden» /
 * «Aufnahme absagen» (danger colour, after the question), «Programmführer». Back closes it.
 */
@Composable
private fun LineMenu(channel: LiveChannel, recordings: TvRecordings?, logo: (LiveChannel) -> Any?, events: LiveTvPageEvents, held: Boolean, onClose: () -> Unit) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    val mark = rowMark(channel.now)
    // Opened by OK held: its repeats and its release would reach «Schauen», which has the focus by
    // then, and watch at once. The panel swallows them (W-4 of the review of 7c, B-1 of the second).
    CompositionLocalProvider(LocalOpenedByHeldOk provides held) {
    TvSideMenu(channel.name, onDismiss = onClose, initialFocus = first) {
        Column(
            Modifier.testTag(LiveTvPageKeys.MENU),
            verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            Text(
                channel.now?.title?.let { stringResource(R.string.liveTv_nowTitle, it) } ?: stringResource(R.string.liveTv_noGuide),
                style = TvType.body,
                color = c.tx2,
                modifier = Modifier.padding(bottom = TvDimens.m),
            )
            TvMenuItem(
                stringResource(R.string.liveTv_recordings_choice_watch),
                onClick = {
                    onClose()
                    events.onWatch(channel.id)
                },
                icon = SlouchcatIcon.Play.vector,
                subtitle = stringResource(R.string.liveTv_recordings_choice_watchHelp, channel.name),
                chevron = false,
                modifier = Modifier.focusRequester(first).testTag(LiveTvPageKeys.MENU_WATCH),
            )
            TvMenuItem(
                stringResource(if (channel.favorite) R.string.liveTv_removeFavorite else R.string.liveTv_addFavorite),
                onClick = {
                    onClose()
                    events.onFavorite(channel.id)
                },
                icon = SlouchcatIcon.Star.vector,
                chevron = false,
                modifier = Modifier.testTag(LiveTvPageKeys.MENU_FAVORITE),
            )
            val open = recordings?.openRecording
            if (mark != null && open != null) {
                TvMenuItem(
                    stringResource(R.string.liveTv_recordings_choice_open),
                    onClick = {
                        onClose()
                        open(mark.id)
                    },
                    icon = SlouchcatIcon.Info.vector,
                    subtitle = stringResource(R.string.liveTv_recordings_choice_openHelp),
                    modifier = Modifier.testTag(LiveTvPageKeys.MENU_OPEN),
                )
            }
            val record = recordings?.let { recordAction(channel, it, logo(channel)) }
            if (record != null && (mark == null || mark.canEdit == true)) {
                val stop = mark?.canEdit == true
                TvMenuItem(
                    stringResource(
                        when {
                            !stop -> R.string.liveTv_recordings_choice_record
                            mark?.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording -> R.string.liveTv_recordings_choice_stop
                            else -> R.string.liveTv_recordings_choice_cancel
                        },
                    ),
                    onClick = {
                        onClose()
                        record()
                    },
                    icon = if (stop) SlouchcatIcon.Close.vector else SlouchcatIcon.Record.vector,
                    subtitle = if (stop) null else stringResource(if (channel.now == null) R.string.liveTv_recordings_choice_recordNoGuide else R.string.liveTv_recordings_choice_recordNow),
                    chevron = false,
                    danger = stop,
                    modifier = Modifier.testTag(LiveTvPageKeys.MENU_RECORD),
                )
            }
            TvMenuItem(
                stringResource(R.string.liveTv_guide),
                onClick = {
                    onClose()
                    events.onGuide(channel.id)
                },
                icon = SlouchcatIcon.Grid.vector,
                chevron = false,
                modifier = Modifier.testTag(LiveTvPageKeys.MENU_GUIDE),
            )
        }
    }
    }
}

/** Channel +/− on the page: this many lines. */
private const val PAGE = 8

/** The sign of the record button of a line or of the list's head: record, end or cancel one's own, open another profile's. */
internal fun recordIcon(mark: LiveRecordingMark?): ImageVector = when {
    mark == null -> SlouchcatIcon.Record.vector
    mark.canEdit == true -> SlouchcatIcon.Close.vector
    else -> SlouchcatIcon.Info.vector
}
