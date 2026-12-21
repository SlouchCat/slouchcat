package com.slouchcat.app.tv.livetv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.shell.besideClock
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.browse.recordings.GuideMark
import com.slouchcat.core.browse.recordings.marksOf
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.LiveTvZapping
import com.slouchcat.core.strings.R
import java.time.Instant
import java.util.Locale
import kotlinx.coroutines.delay

/** What the programme guide asks of its page. */
interface LiveTvGuideEvents {
    /** Up and Down (Channel +/−: a page). */
    fun onMove(delta: Int)

    /** Left and Right: an earlier or a later programme. */
    fun onStep(delta: Int)

    /** Digits: the row of this number. */
    fun onJump(number: Int)

    /** OK on any cell: watch this channel. */
    fun onWatch(channelId: Long)

    /** Back and Guide: to where the guide was opened. */
    fun onClose()

    /** «Nochmals». */
    fun onRetry()
}

/** Test tags of the programme guide. */
object LiveTvGuideKeys {
    const val GUIDE = "livetv-guide"
    const val GRID = "livetv-guide-grid"
    const val NOW = "livetv-guide-now"
    const val DESCRIPTION = "livetv-guide-description"

    const val RECORDINGS = "livetv-guide-recordings"
    const val LEGEND = "livetv-guide-legend"

    fun row(channelId: Long) = "livetv-guide-row-$channelId"

    /** The marks of a cell (concept 32): edge, dot or rhombus, the word when it fits. */
    fun marks(channelId: Long, start: Instant) = "livetv-guide-marks-$channelId-${start.epochSecond}"

    fun markWord(channelId: Long, start: Instant) = "livetv-guide-mark-word-$channelId-${start.epochSecond}"
}

/**
 * What the guide offers with recordings (concept 32, 14.4, E-M9, E-M19); without, OK watches as
 * before. [onChoice]: OK on a cell opens the choice («Schauen» first); [onRecordKey]: the key Record
 * on a cell; [onAll]: the button «Aufnahmen» on top, Up from the first row; [focusTick]: a menu over
 * the guide closed, the grid takes the focus back.
 */
class GuideRecordings(
    val onChoice: (LiveGuideRow, LiveGuideCell) -> Unit,
    val onRecordKey: (LiveGuideRow, LiveGuideCell) -> Unit,
    val onAll: (() -> Unit)?,
    val focusTick: Int,
)

@Composable
private fun markWord(mark: GuideMark): String = stringResource(
    when (mark) {
        GuideMark.Running -> R.string.liveTv_recordings_mark_running
        GuideMark.Planned -> R.string.liveTv_recordings_mark_planned
        GuideMark.Series -> R.string.liveTv_recordings_mark_series
    },
)

/**
 * «Programmführer» (concept 31, 11.5 and 13; package 6) over the picture: rows are the channels of
 * the chosen group, columns half hours on the device's clock, a line «jetzt», on top the
 * description of the marked programme. The grid is one control that holds the focus and draws the
 * marked cell: Up and Down change the channel at the same time (Channel +/−: a page), Left and
 * Right go to the earlier and the later programme, Info as well, digits jump to the number, OK on
 * any cell watches that channel, Back and Guide close it. The arrows never leave the grid for the
 * picture behind it, and Back always leads out. A gap says «Keine Angabe», a channel without data
 * «Keine Programmdaten».
 */
@Composable
fun LiveTvGuide(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents, recordings: GuideRecordings? = null, framed: Boolean = false) {
    val c = SlouchcatTheme.colors
    val title = stringResource(R.string.liveTv_guide)
    BackHandler(onBack = events::onClose)
    Box(
        Modifier.fillMaxSize().background(c.bg).testTag(LiveTvGuideKeys.GUIDE).semantics { paneTitle = title }
            // Over the page «Fernsehen» (framed): right of the rail, and no arrow leaves it for the
            // page below (B-1 of the design review of 7c); over the picture the whole screen, as before.
            // A focus asked for by name (the choice of a cell, a menu beside the guide) may leave it.
            .then(if (framed) Modifier.focusProperties { onExit = { if (requestedFocusDirection != FocusDirection.Enter) cancelFocusChange() } }.focusGroup() else Modifier)
            .padding(start = if (framed) LocalContentStart.current else TvDimens.safeX, end = TvDimens.safeX, top = TvDimens.safeY, bottom = TvDimens.safeY),
    ) {
        when (ui.state) {
            GuideState.Closed -> Unit
            GuideState.Loading -> GuideLoading(title)
            is GuideState.Ready -> Grid(ui, logo, events, recordings)
            GuideState.NoData -> GuideMessage(R.string.liveTv_noGuide, retry = false, events)
            GuideState.NotAllowed -> GuideMessage(R.string.liveTv_notAllowed, retry = false, events)
            GuideState.Failed -> GuideMessage(R.string.errors_code_unknown, retry = true, events)
        }
    }
}

/** The guide is on its way: the page holds the focus (Back leaves), «Programmführer» after a second. */
@Composable
private fun GuideLoading(title: String) {
    val focus = remember { FocusRequester() }
    var hint by remember { mutableStateOf(false) }
    Box(Modifier.fillMaxSize().focusRequester(focus).focusable().semantics { contentDescription = title }) {
        if (hint) TvBusy(title, Modifier.align(Alignment.Center))
    }
    LaunchedEffect(Unit) {
        withFrameNanos { }
        runCatching { focus.requestFocus() }
    }
    LaunchedEffect(Unit) {
        delay(HINT_MS)
        hint = true
    }
}

@Composable
private fun GuideMessage(text: Int, retry: Boolean, events: LiveTvGuideEvents) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        Column(Modifier.widthIn(max = TvDimens.Dialog.Width), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            TvIcon(SlouchcatIcon.Tv, TvDimens.Menu.Icon, tint = c.tx3)
            Text(stringResource(text), style = TvType.h2, modifier = Modifier.semantics { heading() })
            Row(Modifier.padding(top = TvDimens.l), horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                if (retry) {
                    TvButton(
                        stringResource(R.string.liveTv_retry),
                        onClick = events::onRetry,
                        icon = SlouchcatIcon.Refresh.vector,
                        kind = TvButtonKind.Primary,
                        modifier = Modifier.focusRequester(first),
                    )
                }
                TvButton(
                    stringResource(R.string.common_back),
                    onClick = events::onClose,
                    icon = SlouchcatIcon.Back.vector,
                    modifier = if (retry) Modifier else Modifier.focusRequester(first),
                )
            }
        }
    }
    LaunchedEffect(text) {
        withFrameNanos { }
        runCatching { first.requestFocus() }
    }
}

@Composable
private fun Grid(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents, recordings: GuideRecordings?) {
    val locale = LocalConfiguration.current.locales[0]
    val focus = remember { FocusRequester() }
    var focused by remember { mutableStateOf(false) }
    var typed by remember { mutableStateOf("") }
    // The columns in view move only when the cursor leaves them (not a state: it follows the cursor in the same frame).
    val anchor = remember { ViewAnchor(ui.from) }
    val view = LiveGuideTimes.viewport(anchor.start, ui.time, ui.from, ui.end, VISIBLE_SLOTS).also { anchor.start = it }
    val viewEnd = view.plus(LiveGuideTimes.SLOT.multipliedBy(VISIBLE_SLOTS.toLong()))
    val list = rememberLazyListState()
    // The words of the marks are measured once for the whole grid, not per row (H-4 of the review of 7c).
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val words = GuideMark.entries.associateWith { markWord(it) }
    val wordWidths = remember(words, density) { words.mapValues { (_, word) -> with(density) { measurer.measure(word, TvType.badge).size.width.toDp() } } }
    val row = ui.focusedRow
    val cell = ui.focused
    val label = row?.let { cellLabel(it, cell, ui, locale, marks = recordings != null) }.orEmpty()
    val head = remember { FocusRequester() }
    val choose: () -> Unit = {
        if (row != null) {
            if (recordings != null && cell != null) recordings.onChoice(row, cell) else events.onWatch(row.channel.id)
        }
    }
    val watch = if (recordings != null) stringResource(R.string.liveTv_recordings_choice_label, cellTitle(row, cell)) else stringResource(R.string.liveTv_watchChannel)
    val earlier = stringResource(R.string.liveTv_guideEarlier)
    val later = stringResource(R.string.liveTv_guideLater)
    val close = stringResource(R.string.liveTv_guideClose)
    Column(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        // The head leaves the clock's room free over the page (W-1); over the picture there is no clock.
        Row(Modifier.fillMaxWidth().besideClock(), horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            Box(Modifier.weight(1f)) { Description(ui, row, cell, locale) }
            val all = recordings?.onAll
            if (all != null) {
                // «Aufnahmen» on top (E-M19): Up from the first row; Down back into the grid; the
                // other arrows stay on it, the picture or the rail behind the guide take no focus.
                TvButton(
                    stringResource(R.string.nav_liveTvRecordings),
                    onClick = all,
                    icon = SlouchcatIcon.Record.vector,
                    small = true,
                    modifier = Modifier.testTag(LiveTvGuideKeys.RECORDINGS).focusRequester(head).onKeyEvent { event ->
                        if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                        when (event.key) {
                            Key.DirectionDown -> {
                                runCatching { focus.requestFocus() }
                                true
                            }
                            Key.DirectionUp, Key.DirectionLeft, Key.DirectionRight -> true
                            else -> false
                        }
                    },
                )
            }
        }
        BoxWithConstraints(
            Modifier.fillMaxWidth().weight(1f)
                .testTag(LiveTvGuideKeys.GRID)
                .focusRequester(focus)
                .onFocusChanged { focused = it.isFocused }
                .onKeyEvent { event ->
                    if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                    val digit = DIGITS[event.key]
                    when {
                        digit != null -> {
                            typed = (typed + digit).takeLast(LiveTvZapping.MAX_DIGITS)
                            events.onJump(typed.toInt())
                        }
                        event.key == Key.DirectionUp && ui.row == 0 && recordings?.onAll != null -> runCatching { head.requestFocus() }
                        event.key == Key.DirectionUp -> events.onMove(-1)
                        event.key == Key.DirectionDown -> events.onMove(1)
                        event.key == Key.ChannelUp -> events.onMove(-PAGE)
                        event.key == Key.ChannelDown -> events.onMove(PAGE)
                        event.key == Key.DirectionLeft -> events.onStep(-1)
                        event.key == Key.DirectionRight || event.key == Key.Info -> events.onStep(1)
                        event.key in OK_KEYS -> choose()
                        event.key == Key.MediaRecord && recordings != null -> if (row != null && cell != null) recordings.onRecordKey(row, cell)
                        event.key == Key.Guide -> events.onClose()
                        else -> return@onKeyEvent false
                    }
                    // Every arrow stays in the grid: the picture behind it is not a place for the focus.
                    true
                }
                .focusable()
                .semantics {
                    contentDescription = label
                    onClick(label = watch) {
                        choose()
                        true
                    }
                    customActions = listOf(
                        CustomAccessibilityAction(earlier) { events.onStep(-1).let { true } },
                        CustomAccessibilityAction(later) { events.onStep(1).let { true } },
                        CustomAccessibilityAction(close) { events.onClose().let { true } },
                    )
                },
        ) {
            val channelWidth = TvDimens.Card.Wide
            val timeWidth = maxWidth - channelWidth
            val perMinute = timeWidth / (VISIBLE_SLOTS * LiveGuideTimes.SLOT.toMinutes().toFloat())
            Column(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                TimeHeader(ui, view, viewEnd, channelWidth, perMinute, locale)
                LazyColumn(state = list, verticalArrangement = Arrangement.spacedBy(TvDimens.xs), userScrollEnabled = false) {
                    itemsIndexed(ui.rows, key = { _, r -> r.channel.id }) { index, r ->
                        GuideRow(r, ui, index == ui.row && focused, index == ui.row, logo, view, viewEnd, channelWidth, perMinute, marks = recordings != null, words = words, wordWidths = wordWidths)
                    }
                }
            }
            NowLine(ui, view, viewEnd, channelWidth, perMinute)
        }
        if (recordings != null) Legend()
    }
    LaunchedEffect(recordings?.focusTick) {
        withFrameNanos { }
        runCatching { focus.requestFocus() }
    }
    // The marked row stays in sight.
    LaunchedEffect(ui.row) {
        val info = list.layoutInfo
        val shown = info.visibleItemsInfo.filter { it.offset >= info.viewportStartOffset && it.offset + it.size <= info.viewportEndOffset }
        val first = shown.firstOrNull()?.index ?: return@LaunchedEffect list.scrollToItem(ui.row)
        val last = shown.last().index
        when {
            ui.row < first -> list.scrollToItem(ui.row)
            ui.row > last -> list.scrollToItem((ui.row - (last - first)).coerceAtLeast(0))
        }
    }
    LaunchedEffect(typed) {
        if (typed.isEmpty()) return@LaunchedEffect
        delay(LiveTvZapping.DIGIT_WAIT_MS)
        typed = ""
    }
}

/** On top: channel, title, times, subtitle and description of the marked programme. */
@Composable
private fun Description(ui: LiveTvGuideUi, row: LiveGuideRow?, cell: LiveGuideCell?, locale: Locale) {
    val c = SlouchcatTheme.colors
    val separator = stringResource(R.string.format_separator)
    val programme = cell?.programme
    // Every line is always there, so the grid below does not jump from programme to programme.
    Column(Modifier.fillMaxWidth().testTag(LiveTvGuideKeys.DESCRIPTION), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        val channel = row?.let { stringResource(R.string.liveTv_number, it.channel.number) + separator + it.channel.name }.orEmpty()
        Text(channel, style = TvType.small, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(cellTitle(row, cell), style = TvType.h2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() })
        val times = if (cell != null && row?.noData == false) {
            listOfNotNull(times(cell, ui, locale), programme?.subtitle?.takeIf { it.isNotBlank() }).joinToString(separator)
        } else {
            ""
        }
        Text(times, style = TvType.body, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(programme?.description.orEmpty(), style = TvType.body, color = c.tx2, minLines = 2, maxLines = 2, overflow = TextOverflow.Ellipsis)
    }
}

/** The labels of the half hours in view, «Jetzt» over the line. */
@Composable
private fun TimeHeader(ui: LiveTvGuideUi, view: Instant, viewEnd: Instant, channelWidth: Dp, perMinute: Dp, locale: Locale) {
    val c = SlouchcatTheme.colors
    val separator = stringResource(R.string.format_separator)
    Box(Modifier.fillMaxWidth().height(TvDimens.Badge.Height).clipToBounds()) {
        for (slot in LiveGuideTimes.slots(view, viewEnd)) {
            val day = LiveGuideTimes.otherDay(slot, ui.now, ui.zone, locale)
            val text = listOfNotNull(day, LiveGuideTimes.time(slot, ui.zone, locale)).joinToString(separator)
            Text(text, style = TvType.small, color = c.tx2, maxLines = 1, modifier = Modifier.offset(x = channelWidth + perMinute * LiveGuideTimes.minutes(view, slot)).padding(start = TvDimens.xs))
        }
    }
}

/** The line «jetzt» over the rows, while the moment is in view. */
@Composable
private fun NowLine(ui: LiveTvGuideUi, view: Instant, viewEnd: Instant, channelWidth: Dp, perMinute: Dp) {
    if (ui.now < view || ui.now >= viewEnd) return
    val c = SlouchcatTheme.colors
    val x = channelWidth + perMinute * LiveGuideTimes.minutes(view, ui.now)
    val now = stringResource(R.string.liveTv_guideNow)
    Box(Modifier.fillMaxHeight().offset(x = x).width(TvDimens.borderThick).background(c.accent).testTag(LiveTvGuideKeys.NOW).semantics { contentDescription = now })
}

@Composable
private fun GuideRow(
    row: LiveGuideRow,
    ui: LiveTvGuideUi,
    marked: Boolean,
    current: Boolean,
    logo: (LiveChannel) -> Any?,
    view: Instant,
    viewEnd: Instant,
    channelWidth: Dp,
    perMinute: Dp,
    marks: Boolean,
    words: Map<GuideMark, String>,
    wordWidths: Map<GuideMark, Dp>,
) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusMenuItem)
    Row(Modifier.fillMaxWidth().height(TvDimens.Menu.Item).testTag(LiveTvGuideKeys.row(row.channel.id)), verticalAlignment = Alignment.CenterVertically) {
        Row(Modifier.width(channelWidth).padding(end = TvDimens.s), horizontalArrangement = Arrangement.spacedBy(TvDimens.s), verticalAlignment = Alignment.CenterVertically) {
            Text(row.channel.number.toString(), style = TvType.small, color = c.tx2)
            LiveLogo(logo(row.channel), TvDimens.Menu.IconBox)
            Text(
                row.channel.name,
                style = if (current) TvType.bodyStrong else TvType.body,
                color = if (current) c.tx else c.tx2,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Box(Modifier.weight(1f).fillMaxHeight().clipToBounds()) {
            val markedCell = if (current) ui.cell else -1
            row.cells.forEachIndexed { index, cell ->
                if (cell.end <= view || cell.start >= viewEnd) return@forEachIndexed
                val start = maxOf(cell.start, view)
                val end = minOf(cell.end, viewEnd)
                val on = marked && index == markedCell
                val past = cell.end <= ui.now
                val ground = when {
                    on -> c.tx
                    index == markedCell -> c.s3
                    cell.holds(ui.now) -> c.s2
                    else -> c.s1
                }
                Box(
                    Modifier.offset(x = perMinute * LiveGuideTimes.minutes(view, start))
                        .width(perMinute * LiveGuideTimes.minutes(start, end))
                        .fillMaxHeight()
                        .padding(end = TvDimens.xs)
                        .background(ground, shape)
                        .then(if (on) Modifier.border(TvDimens.borderFocus, c.focus, shape) else Modifier)
                        .padding(horizontal = TvDimens.s),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    val cellMarks = if (marks) marksOf(cell.programme) else emptyList()
                    val title = @Composable { modifier: Modifier ->
                        Text(
                            cellTitle(row, cell),
                            style = TvType.body.copy(fontWeight = if (on) FontWeight.SemiBold else FontWeight.Normal),
                            color = when {
                                on -> c.bg
                                past || cell.programme == null -> c.tx3
                                else -> c.tx
                            },
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = modifier,
                        )
                    }
                    if (cellMarks.isEmpty()) {
                        title(Modifier)
                    } else {
                        // The words only when the cell has room for all of them beside some title; else
                        // the shapes and the edge, the words in the announcement (lesson of 7b).
                        val inner = perMinute * LiveGuideTimes.minutes(start, end) - TvDimens.xs - TvDimens.s * 2
                        CellMarks(cellMarks, words, showWords = guideMarkWordsFit(inner, cellMarks.map(wordWidths::getValue)), onLight = on, row.channel.id, cell.start, title)
                    }
                }
            }
        }
    }
}

/**
 * A cell with marks: a coloured edge on the left, a dot (running filled, planned or waiting as a
 * ring) or a rhombus (series) per mark, with the word when [showWords]; then the title.
 */
@Composable
private fun CellMarks(marks: List<GuideMark>, words: Map<GuideMark, String>, showWords: Boolean, onLight: Boolean, channelId: Long, start: Instant, title: @Composable (Modifier) -> Unit) {
    val c = SlouchcatTheme.colors
    val edge = when {
        GuideMark.Running in marks -> c.accent
        GuideMark.Planned in marks -> c.warn
        else -> c.tx2
    }
    Row(Modifier.fillMaxSize().testTag(LiveTvGuideKeys.marks(channelId, start)), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Box(Modifier.width(TvDimens.borderFocus).fillMaxHeight(0.6f).background(edge, RoundedCornerShape(TvDimens.borderFocus)))
        for (mark in marks) {
            val tint = when (mark) {
                GuideMark.Running -> c.accent
                GuideMark.Planned -> c.warn
                GuideMark.Series -> if (onLight) c.bg else c.tx
            }
            MarkShape(mark, tint)
            if (showWords) {
                Text(
                    words.getValue(mark),
                    style = TvType.badge,
                    color = if (onLight) c.bg else c.tx2,
                    maxLines = 1,
                    softWrap = false,
                    modifier = Modifier.testTag(LiveTvGuideKeys.markWord(channelId, start)),
                )
            }
        }
        title(Modifier.weight(1f))
    }
}

/**
 * Whether the words of the marks of a cell fit in its [inner] width beside some title (H-4 of the
 * review of 7c): the edge, per mark its shape and its measured word ([wordWidths]), the gaps between
 * all of them (the row of [CellMarks]), then at least a square of title.
 */
internal fun guideMarkWordsFit(inner: Dp, wordWidths: List<Dp>): Boolean {
    val gaps = TvDimens.xs * (wordWidths.size * 2 + 1)
    val needed = TvDimens.borderFocus + wordWidths.fold(0.dp) { sum, word -> sum + MARK_SIZE + word } + gaps + TvDimens.Menu.Item
    return needed <= inner
}

/** The size of the shape of a mark. */
private val MARK_SIZE = TvDimens.xs * 2

/** The shape of a mark: a filled dot (running), a ring (planned, also waiting), a rhombus (series). */
@Composable
private fun MarkShape(mark: GuideMark, tint: androidx.compose.ui.graphics.Color) {
    val size = MARK_SIZE
    when (mark) {
        GuideMark.Running -> Box(Modifier.size(size).background(tint, CircleShape))
        GuideMark.Planned -> Box(Modifier.size(size).border(TvDimens.borderThick, tint, CircleShape))
        GuideMark.Series -> Box(Modifier.size(size).rotate(45f).background(tint))
    }
}

/** The legend under the grid: the three marks with their words (TalkBack says them), and what OK does. */
@Composable
private fun Legend() {
    val c = SlouchcatTheme.colors
    val legend = stringResource(R.string.liveTv_recordings_guide_legend)
    val running = stringResource(R.string.liveTv_recordings_mark_running)
    val planned = stringResource(R.string.liveTv_recordings_mark_planned)
    val series = stringResource(R.string.liveTv_recordings_mark_series)
    val hint = stringResource(R.string.liveTv_recordings_guide_hint)
    val separator = stringResource(R.string.format_separator)
    Row(
        Modifier.fillMaxWidth().testTag(LiveTvGuideKeys.LEGEND).clearAndSetSemantics { contentDescription = listOf(legend, running, planned, series, hint).joinToString(separator) },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(TvDimens.l),
    ) {
        Text(legend, style = TvType.small, color = c.tx2)
        listOf(GuideMark.Running to running, GuideMark.Planned to planned, GuideMark.Series to series).forEach { (mark, word) ->
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                MarkShape(mark, if (mark == GuideMark.Running) c.accent else if (mark == GuideMark.Series) c.tx else c.warn)
                Text(word, style = TvType.small, color = c.tx)
            }
        }
        Text(hint, style = TvType.small, color = c.tx3, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** The title of a cell: the programme, «Keine Angabe» for a gap, «Keine Programmdaten» for a channel without any. */
@Composable
private fun cellTitle(row: LiveGuideRow?, cell: LiveGuideCell?): String = when {
    row == null || row.noData -> stringResource(R.string.liveTv_noGuide)
    else -> cell?.programme?.title ?: stringResource(R.string.liveTv_noInfo)
}

/** «14:00 – 15:00», with the day when it is not today. */
@Composable
private fun times(cell: LiveGuideCell, ui: LiveTvGuideUi, locale: Locale): String {
    val start = cell.programme?.start?.toInstant() ?: cell.start
    val end = cell.programme?.end?.toInstant() ?: cell.end
    val text = stringResource(R.string.liveTv_times, LiveGuideTimes.time(start, ui.zone, locale), LiveGuideTimes.time(end, ui.zone, locale))
    return listOfNotNull(LiveGuideTimes.otherDay(start, ui.now, ui.zone, locale), text).joinToString(stringResource(R.string.format_separator))
}

/** What a screen reader says on the grid: channel, programme, times. */
@Composable
private fun cellLabel(row: LiveGuideRow, cell: LiveGuideCell?, ui: LiveTvGuideUi, locale: Locale, marks: Boolean = false): String {
    val separator = stringResource(R.string.format_separator)
    val number = stringResource(R.string.liveTv_number, row.channel.number)
    val title = cellTitle(row, cell)
    val times = if (cell != null && !row.noData) times(cell, ui, locale) else null
    // The words of the marks are always said, also where the cell shows only the shapes.
    val words = if (marks && cell != null) marksOf(cell.programme).map { markWord(it) } else emptyList()
    return (listOfNotNull(number, row.channel.name, title, times) + words).joinToString(separator)
}

/** The first column in view, kept from frame to frame. */
private class ViewAnchor(var start: Instant)

/** The guide shows this many half hours at once. */
private const val VISIBLE_SLOTS = 4

/** Channel +/− in the guide: this many rows. */
private const val PAGE = 6

/** «Programmführer» shows after this long without an answer, like «Sender wird geladen». */
private const val HINT_MS = 1_000L

private val OK_KEYS = setOf(Key.DirectionCenter, Key.Enter, Key.NumPadEnter)
