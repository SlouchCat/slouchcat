package com.slouchcat.app.mobile.livetv

import androidx.compose.foundation.MutatePriority
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.gestures.scrollable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.ScrollAxisRange
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.horizontalScrollAxisRange
import androidx.compose.ui.semantics.scrollBy
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTag
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.Hyphens
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.browse.recordings.GuideMark
import com.slouchcat.core.browse.recordings.marksOf
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.player.LiveGuideAxis
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideDays
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.channelIdAt
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.Instant
import java.util.Locale
import kotlin.math.floor
import kotlin.math.roundToInt
import kotlinx.coroutines.launch

/**
 * Where the grid stands in time. The axis is up to a week wide, some forty thousand dp: no layout is
 * that wide, so the grid places what is near [left] itself. [left] is read while placing only, a
 * scroll by a pixel composes and measures nothing.
 */
@Stable
internal class GuideScroll(left: Long, place: Long, top: Long, row: Int) {
    /** The left edge of the grid, in milliseconds of the clock, and the part of one a scroll left over. */
    private var at by mutableLongStateOf(left)
    private var rest = 0f

    /** What the grid has followed of the page: [LiveTvGuideUi.place], [LiveTvGuideUi.top], [LiveTvGuideUi.row]. */
    var place by mutableLongStateOf(place)
    var top by mutableLongStateOf(top)
    var row by mutableIntStateOf(row)

    var axis by mutableStateOf(LiveGuideAxis(Instant.EPOCH, Instant.EPOCH, Instant.EPOCH))
    var perMinute by mutableFloatStateOf(1f)
    var view by mutableFloatStateOf(0f)

    val left: Long get() = at
    val visible: Duration get() = Duration.ofMillis((view / perMinute * MILLIS_PER_MINUTE).toLong())

    /** The place of [time] from the left edge, in pixels. */
    fun x(time: Long): Float = (time - at) / MILLIS_PER_MINUTE * perMinute

    /** How far something at the start of a cell that begins at [start] moves into it, so it stays at the left edge; at most [most]. */
    fun stuck(start: Long, most: Float): Int = (-x(start)).coerceIn(0f, most.coerceAtLeast(0f)).roundToInt()

    fun keep() {
        at = axis.clamp(Instant.ofEpochMilli(at), visible).toEpochMilli()
    }

    /** The finger moved by [pixels] (to the right: back in time); what the grid could follow. */
    private fun move(pixels: Float): Float {
        val wanted = -pixels / perMinute * MILLIS_PER_MINUTE + rest
        val before = at
        val to = axis.clamp(Instant.ofEpochMilli(before + wanted.toLong()), visible).toEpochMilli()
        at = to
        val stopped = to != before + wanted.toLong()
        rest = if (stopped) 0f else wanted - wanted.toLong()
        return if (stopped) -(to - before) / MILLIS_PER_MINUTE * perMinute else pixels
    }

    val scrollable = ScrollableState(::move)

    /** An order of the page: a fling that still runs ends. */
    suspend fun go(to: Instant) = scrollable.scroll(MutatePriority.PreventUserInput) {
        rest = 0f
        at = axis.clamp(to, visible).toEpochMilli()
    }

    companion object {
        val Saver: Saver<GuideScroll, Any> = listSaver({ listOf(it.at, it.place, it.top, it.row.toLong()) }, { GuideScroll(it[0], it[1], it[2], it[3].toInt()) })
    }
}

@Composable
internal fun rememberGuideScroll(ui: LiveTvGuideUi): GuideScroll =
    // An order given before the grid is there is where it starts; its rows start at the choice.
    rememberSaveable(saver = GuideScroll.Saver) { GuideScroll(ui.place.left.toEpochMilli(), ui.place.serial, ui.top, ui.row) }

/**
 * The grid: the times on top, the channels below; the channel column stays while the time scrolls
 * sideways, the times stay while the channels scroll. Only the rows on the screen and their cells
 * within an hour of it are there.
 */
@Composable
internal fun GuideGrid(
    ui: LiveTvGuideUi,
    logo: (LiveChannel) -> Any?,
    events: LiveTvGuideEvents,
    marks: Boolean,
    scroll: GuideScroll,
    lines: LazyListState,
    modifier: Modifier,
) {
    val density = LocalDensity.current
    val locale = LocalConfiguration.current.locales[0]
    val rowHeight = rowHeight()
    val current by rememberUpdatedState(events)
    val scope = rememberCoroutineScope()
    // The words of the marks, measured once for the grid at the font of the device (M-1 of the review of 7b).
    val measurer = rememberTextMeasurer()
    val words = GuideMark.entries.map { markText(it) }
    val wordWidths: Map<GuideMark, Dp> = remember(measurer, words, density) {
        GuideMark.entries.zip(words).associate { (mark, word) -> mark to with(density) { measurer.measure(word, SlouchcatType.badge, maxLines = 1).size.width.toDp() } }
    }
    BoxWithConstraints(
        modifier
            .testTag(LiveTvGuideKeys.GRID)
            .clipToBounds()
            // One finger sideways; up and down is the list's. A screen reader scrolls by the same state.
            .scrollable(scroll.scrollable, Orientation.Horizontal)
            .semantics {
                horizontalScrollAxisRange = ScrollAxisRange(
                    { -scroll.x(scroll.axis.from.toEpochMilli()) },
                    { (scroll.x(scroll.axis.until.toEpochMilli()) - scroll.x(scroll.axis.from.toEpochMilli()) - scroll.view).coerceAtLeast(0f) },
                )
                scrollBy { x, _ ->
                    if (x != 0f) scope.launch { scroll.scrollable.scroll { scrollBy(-x) } }
                    x != 0f
                }
            },
    ) {
        val view = with(density) { (maxWidth - CHANNEL_WIDTH).toPx() }
        val perMinute = with(density) { PER_MINUTE.toPx() }
        SideEffect {
            scroll.axis = ui.axis
            scroll.view = view
            scroll.perMinute = perMinute
            scroll.keep()
        }
        // The hours near the screen: what is drawn changes with these only.
        val near by remember(scroll, view, perMinute) {
            derivedStateOf {
                val hour = Math.floorDiv(scroll.left, HOUR)
                val shown = Math.floorDiv((view / perMinute * MILLIS_PER_MINUTE).toLong(), HOUR)
                GuideNear(Instant.ofEpochMilli((hour - 1) * HOUR), Instant.ofEpochMilli((hour + shown + 3) * HOUR))
            }
        }
        // Behind the rows; the cells draw their piece of it below what they say (H-8).
        NowLine(ui, scroll)
        Column(Modifier.fillMaxSize()) {
            TimeHeader(ui, scroll, near, locale)
            val rows = ui.rows
            LazyColumn(Modifier.fillMaxSize(), state = lines) {
                // The keys of hundreds of rows, the rows themselves only when they are drawn (M-4).
                items(rows.size, key = rows::channelIdAt) { index ->
                    GuideRow(rows[index], index, ui, logo, scroll, near, rowHeight, locale, events, if (marks) wordWidths else null, measurer)
                }
            }
        }
        // The page's order first, then what is in view, minute by minute.
        LaunchedEffect(ui.place.serial) {
            if (scroll.place == ui.place.serial) return@LaunchedEffect
            scroll.go(ui.place.left)
            scroll.place = ui.place.serial
        }
        LaunchedEffect(scroll) {
            snapshotFlow { GuideSeen(scroll.left / MINUTE * MINUTE, scroll.visible, scroll.place, scroll.scrollable.isScrollInProgress) }.collect { seen ->
                val from = Instant.ofEpochMilli(seen.left)
                if (seen.visible > Duration.ZERO) current.onSeen(from, from.plus(seen.visible), seen.place, seen.moving)
            }
        }
    }
    LaunchedEffect(ui.top, ui.row) {
        if (scroll.top != ui.top) {
            scroll.top = ui.top
            scroll.row = ui.row
            lines.scrollToItem((ui.row - 1).coerceAtLeast(0))
        }
        if (scroll.row == ui.row) return@LaunchedEffect
        scroll.row = ui.row
        val info = lines.layoutInfo
        if (info.visibleItemsInfo.none { it.index == ui.row && it.offset >= info.viewportStartOffset && it.offset + it.size <= info.viewportEndOffset }) {
            lines.scrollToItem((ui.row - 1).coerceAtLeast(0))
        }
    }
}

/** What the grid tells the page. */
private data class GuideSeen(val left: Long, val visible: Duration, val place: Long, val moving: Boolean)

/** The stretch of time whose cells are drawn. */
internal data class GuideNear(val from: Instant, val until: Instant)

/** Lays its children along the time, each from its [spans] start to its end, moving with [scroll]; as high as the row where that is given. */
@Composable
private fun AlongTheTime(spans: List<Pair<Instant, Instant>>, scroll: GuideScroll, modifier: Modifier, content: @Composable () -> Unit) {
    Layout(content, modifier.clipToBounds()) { measurables, constraints ->
        val perMinute = PER_MINUTE.toPx()
        val placed = measurables.mapIndexed { n, child ->
            val (start, end) = spans[n]
            val width = (Duration.between(start, end).toMillis() / MILLIS_PER_MINUTE * perMinute).roundToInt().coerceAtLeast(0)
            child.measure(if (constraints.hasFixedHeight) Constraints.fixed(width, constraints.maxHeight) else Constraints.fixedWidth(width))
        }
        layout(constraints.maxWidth, if (constraints.hasFixedHeight) constraints.maxHeight else placed.maxOfOrNull { it.height } ?: 0) {
            placed.forEachIndexed { n, child -> child.place(scroll.x(spans[n].first.toEpochMilli()).roundToInt(), 0) }
        }
    }
}

/** The half hours, moving with the grid; in the corner the day of the left edge, at midnight the new day. */
@Composable
private fun TimeHeader(ui: LiveTvGuideUi, scroll: GuideScroll, near: GuideNear, locale: Locale) {
    val c = SlouchcatTheme.colors
    val separator = stringResource(R.string.format_separator)
    // A large font has no room for the day beside the time, and in the corner for its weekday only.
    val roomy = LocalDensity.current.fontScale <= LARGE_FONT
    val columns = remember(ui.axis, ui.zone, near, locale) {
        val first = maxOf(ui.axis.from, near.from)
        LiveGuideDays.columns(LiveGuideTimes.slots(first, minOf(ui.axis.until, near.until)), ui.zone, locale)
    }
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
        Text(
            if (roomy) LiveGuideDays.weekdayAndDate(ui.edge, locale) else LiveGuideDays.weekday(ui.edge, locale),
            style = SlouchcatType.label,
            color = c.tx,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.width(CHANNEL_WIDTH).padding(start = 8.dp, end = 4.dp).testTag(LiveTvGuideKeys.CORNER),
        )
        AlongTheTime(columns.map { it.at to it.at.plus(LiveGuideTimes.SLOT) }, scroll, Modifier.weight(1f)) {
            for ((n, column) in columns.withIndex()) {
                // The corner names the day of the first column; a new day stands at its midnight.
                val day = column.day.takeIf { n > 0 && roomy }
                Text(listOfNotNull(column.time, day).joinToString(separator), style = SlouchcatType.caption, color = c.tx2, maxLines = 1, modifier = Modifier.padding(start = 6.dp))
            }
        }
    }
}

/** The line «jetzt» behind the rows, moving with the grid; clipped to the time area. */
@Composable
private fun NowLine(ui: LiveTvGuideUi, scroll: GuideScroll) {
    if (ui.now < ui.axis.from || ui.now >= ui.axis.until) return
    val c = SlouchcatTheme.colors
    val now = stringResource(R.string.liveTv_guideNow)
    val at = ui.now.toEpochMilli()
    Box(Modifier.fillMaxSize().padding(start = CHANNEL_WIDTH).clipToBounds()) {
        Box(
            Modifier
                // Far behind the edge it stays just outside.
                .offset { IntOffset(scroll.x(at).coerceAtLeast(-HIDDEN).roundToInt(), 0) }
                .fillMaxHeight()
                .width(LINE)
                .background(c.accent)
                .testTag(LiveTvGuideKeys.NOW)
                .semantics { contentDescription = now },
        )
    }
}

/** The piece of the line «jetzt» in a cell from [start] to [end]: over its ground, below what it says. */
private fun Modifier.nowBehind(now: Instant, start: Instant, end: Instant, color: Color): Modifier {
    if (now < start || now >= end) return this
    return drawBehind { drawRect(color, Offset(LiveGuideTimes.minutes(start, now) * PER_MINUTE.toPx(), 0f), Size(LINE.toPx(), size.height)) }
}

/**
 * Text in up to [lines] lines that never cuts a word in two (H-6 of the design review of the guide):
 * where the longest word is wider than [width], one line with an ellipsis. At a large font words
 * may be divided with a hyphen where the device knows the language.
 */
@Composable
private fun WholeWords(text: String, style: TextStyle, color: Color, width: () -> Dp, lines: Int, measurer: TextMeasurer, modifier: Modifier = Modifier) {
    val density = LocalDensity.current
    val shown = if (density.fontScale > LARGE_FONT) style.copy(hyphens = Hyphens.Auto) else style
    val word = remember(text, style, density, measurer) { with(density) { measurer.measure(text, style, density = density).multiParagraph.intrinsics.minIntrinsicWidth.toDp() } }
    val current by rememberUpdatedState(width)
    val fits by remember(word) { derivedStateOf { word <= current() } }
    Text(text, style = shown, color = color, maxLines = if (fits) lines else 1, overflow = TextOverflow.Ellipsis, modifier = modifier)
}

/** A row: number, logo and name of the channel, then its cells near the screen along the time. */
@Composable
private fun GuideRow(
    row: LiveGuideRow,
    index: Int,
    ui: LiveTvGuideUi,
    logo: (LiveChannel) -> Any?,
    scroll: GuideScroll,
    near: GuideNear,
    rowHeight: Dp,
    locale: Locale,
    events: LiveTvGuideEvents,
    /** With recordings: the widths of the words of the marks; `null` shows no mark. */
    wordWidths: Map<GuideMark, Dp>?,
    measurer: TextMeasurer,
) {
    val c = SlouchcatTheme.colors
    val chosenRow = index == ui.row
    Row(Modifier.fillMaxWidth().height(rowHeight).padding(vertical = 2.dp).testTag(LiveTvGuideKeys.row(row.channel.id))) {
        Column(Modifier.width(CHANNEL_WIDTH).fillMaxHeight().padding(horizontal = 8.dp), verticalArrangement = Arrangement.Center) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(row.channel.number.toString(), style = SlouchcatType.label, color = if (chosenRow && ui.picked) c.accent else c.tx3, maxLines = 1)
                LiveLogo(logo(row.channel), LOGO_SIZE)
            }
            // The column does not grow with the font: its names grow less, so more of them is left to read (N-4 of the design review).
            val density = LocalDensity.current
            CompositionLocalProvider(LocalDensity provides if (density.fontScale > NAME_FONT) Density(density.density, NAME_FONT) else density) {
                WholeWords(row.channel.name, SlouchcatType.bodySmall, c.tx, { CHANNEL_WIDTH - 16.dp }, lines = 2, measurer)
            }
        }
        val drawn = remember(row, near, ui.axis) { drawnCells(row, near, ui.axis) }
        AlongTheTime(drawn.map { it.start to it.end }, scroll, Modifier.weight(1f).fillMaxHeight()) {
            for (piece in drawn) {
                val on = chosenRow && piece.index == ui.cell
                if (piece.cell.kind == LiveGuideCellKind.Loading) {
                    Placeholder(row, piece, near.until, ui, locale, chosen = on && (ui.time >= piece.start && ui.time < piece.end))
                } else {
                    GuideCell(row, piece, index, on, ui, scroll, rowHeight, locale, events, wordWidths, measurer)
                }
            }
        }
    }
}

/** What is drawn of the cell number [index] of a row: [start] to [end], cut at what is near; [first]: the piece a screen reader hears. */
internal data class DrawnCell(val index: Int, val cell: LiveGuideCell, val start: Instant, val end: Instant, val first: Boolean)

internal fun drawnCells(row: LiveGuideRow, near: GuideNear, axis: LiveGuideAxis): List<DrawnCell> = buildList {
    row.cells.forEachIndexed { n, cell ->
        val start = maxOf(cell.start, near.from)
        val end = minOf(cell.end, near.until)
        if (start >= end) return@forEachIndexed
        if (cell.kind == LiveGuideCellKind.Loading) {
            LiveGuideTimes.hours(start, end, axis.from).forEachIndexed { k, (from, until) -> add(DrawnCell(n, cell, from, until, k == 0)) }
        } else {
            add(DrawnCell(n, cell, start, end, true))
        }
    }
}

/** An hour that is not loaded (yet): a block with a bar where the title will be. The first one speaks for all that are drawn, up to [until]. */
@Composable
private fun Placeholder(row: LiveGuideRow, piece: DrawnCell, until: Instant, ui: LiveTvGuideUi, locale: Locale, chosen: Boolean) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(8.dp)
    val label = cellLabel(row, piece.cell, ui, locale, lost = ui.lostAt(piece.start, minOf(piece.cell.end, until)))
    Box(
        Modifier
            .padding(end = CELL_END)
            .background(c.s1, shape)
            .nowBehind(ui.now, piece.start, piece.end, c.accent)
            .then(if (chosen) Modifier.border(2.dp, if (ui.picked) c.accent else c.tx2, shape) else Modifier)
            .clearAndSetSemantics {
                if (!piece.first) return@clearAndSetSemantics
                contentDescription = label
                testTag = LiveTvGuideKeys.cell(row.channel.id, piece.index)
            },
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(Modifier.padding(horizontal = CELL_PADDING).fillMaxWidth(0.5f).height(10.dp).background(c.s3, RoundedCornerShape(5.dp)))
    }
}

/** A programme or what stands in its place; a tap chooses it. */
@Composable
private fun GuideCell(
    row: LiveGuideRow,
    piece: DrawnCell,
    index: Int,
    on: Boolean,
    ui: LiveTvGuideUi,
    scroll: GuideScroll,
    rowHeight: Dp,
    locale: Locale,
    events: LiveTvGuideEvents,
    wordWidths: Map<GuideMark, Dp>?,
    measurer: TextMeasurer,
) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(8.dp)
    val density = LocalDensity.current
    val titleLine = with(density) { SlouchcatType.bodySmall.lineHeight.toDp() }
    val markLine = with(density) { SlouchcatType.badge.lineHeight.toDp() }
    val cell = piece.cell
    val n = piece.index
    val past = cell.end <= ui.now
    val shown = if (wordWidths != null) marksOf(cell.programme) else emptyList()
    val label = (listOf(cellLabel(row, cell, ui, locale)) + shown.map { markText(it) }).joinToString(stringResource(R.string.format_separator))
    val width = PER_MINUTE * LiveGuideTimes.minutes(piece.start, piece.end)
    val widths = shown.map { wordWidths?.get(it) ?: 0.dp }
    // Title and marks stay in the part of the cell that is in view (D-1 and N-1 of the web's review), and so
    // the rules for a narrow cell hold for that part.
    val part = partInView(scroll, piece, dots = shown.size)
    // Less than a few letters of a title say nothing (H-5): the cell without words, its marks stay.
    val rest by remember(part, density, width) { derivedStateOf { with(density) { part.value.toDp() } < minOf(width, LEAST_CONTENT) - 1.dp } }
    val narrow by remember(part, density) { derivedStateOf { with(density) { part.value.toDp() } < NARROW } }
    val fit by remember(part, density, widths) { derivedStateOf { guideMarksFit(with(density) { part.value.toDp() }, widths) } }
    val words = shown.isNotEmpty() && fit && !narrow && guideMarkWords(width, rowHeight, titleLine, markLine)
    // Without the words the dots still need a line: the title keeps one line when two do not fit beside them.
    val twoLines = !narrow && (shown.isEmpty() || words || rowHeight - CELL_INSET >= titleLine * 2 + DOT + 4.dp)
    Box(
        Modifier
            .padding(end = CELL_END)
            // Every cell clips to its corners: the ripple and the marks' edge stay inside (A-1).
            .guideCellClip(shape)
            .background(if (on) c.s3 else if (cell.holds(ui.now)) c.s2 else c.s1, shape)
            .nowBehind(ui.now, piece.start, piece.end, c.accent)
            .clickable(role = Role.Button) { events.onChoose(index, cell.start) }
            .semantics {
                contentDescription = label
                selected = on
            }
            .testTag(LiveTvGuideKeys.cell(row.channel.id, n)),
    ) {
        // The edge of the first mark over the whole height (never colour alone: dot, word and label say it too).
        shown.firstOrNull()?.let { first ->
            val start = piece.start.toEpochMilli()
            Box(Modifier.align(Alignment.CenterStart).offset { IntOffset(scroll.stuck(start, (width - CELL_END - EDGE).toPx()), 0) }.width(EDGE).fillMaxHeight().background(markColor(first)).testTag(LiveTvGuideKeys.edge(row.channel.id, n)))
        }
        val title = @Composable {
            if (rest) {
                Spacer(Modifier)
            } else {
                WholeWords(
                    cellTitle(cell),
                    SlouchcatType.bodySmall.copy(fontWeight = if (on) FontWeight.SemiBold else FontWeight.Normal),
                    if (past || cell.programme == null) c.tx3 else c.tx,
                    width = { with(density) { part.value.toDp() } - CELL_PADDING * 2 },
                    // A short programme: one line with an ellipsis.
                    lines = if (twoLines) 2 else 1,
                    measurer,
                    Modifier.clearAndSetSemantics { testTag = LiveTvGuideKeys.cellTitle(row.channel.id, n) },
                )
            }
        }
        val inner = Modifier.fillMaxHeight().inView(scroll, piece, part).padding(horizontal = CELL_PADDING, vertical = 4.dp)
        if (shown.isEmpty()) {
            Box(inner, contentAlignment = Alignment.CenterStart) { title() }
        } else {
            Column(inner, verticalArrangement = Arrangement.SpaceBetween) {
                title()
                // The words are in the cell's label already: shown, not read twice.
                Row(
                    Modifier.testTag(LiveTvGuideKeys.mark(row.channel.id, n)),
                    horizontalArrangement = Arrangement.spacedBy(MARKS_GAP),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    shown.forEach { mark ->
                        if (words) {
                            MarkLabel(
                                mark,
                                SlouchcatType.badge,
                                wordModifier = Modifier.clearAndSetSemantics { testTag = LiveTvGuideKeys.markWord(row.channel.id, n, mark) },
                            )
                        } else {
                            MarkDot(mark, Modifier.clearAndSetSemantics { testTag = LiveTvGuideKeys.markDot(row.channel.id, n, mark) })
                        }
                    }
                }
            }
        }
        // The choice: the accent after a tap or a step, neutral after a day or a group (D-2).
        if (on) Box(Modifier.matchParentSize().border(2.dp, if (ui.picked) c.accent else c.tx2, shape))
    }
}

/**
 * How much of a cell is on the screen, in pixels: all of it, or less in steps, so text is measured only
 * now and then; never less than the [dots] of its marks need (or the cell).
 */
@Composable
private fun partInView(scroll: GuideScroll, piece: DrawnCell, dots: Int): State<Float> {
    val start = piece.start.toEpochMilli()
    val end = piece.end.toEpochMilli()
    val density = LocalDensity.current
    return remember(scroll, start, end, density, dots) {
        derivedStateOf {
            with(density) {
                val cell = (end - start) / MILLIS_PER_MINUTE * PER_MINUTE.toPx()
                val seen = scroll.x(end).coerceAtMost(scroll.view) - scroll.x(start).coerceAtLeast(0f)
                val step = CONTENT_STEP.toPx()
                val part = if (seen >= cell - 1f) cell else floor(seen / step) * step
                part.coerceAtLeast(minOf(cell, (CELL_PADDING * 2 + CELL_END + DOT * dots + MARKS_GAP * (dots - 1).coerceAtLeast(0)).toPx()))
            }
        }
    }
}

/** Keeps what a cell says inside the [part] of it that is on the screen: it moves along with the left edge and ends at the right one. */
private fun Modifier.inView(scroll: GuideScroll, piece: DrawnCell, part: State<Float>): Modifier = layout { measurable, constraints ->
    val inner = part.value.roundToInt().coerceAtMost(constraints.maxWidth)
    val placeable = measurable.measure(constraints.copy(minWidth = inner, maxWidth = inner))
    layout(constraints.maxWidth, placeable.height) {
        placeable.place(scroll.stuck(piece.start.toEpochMilli(), (constraints.maxWidth - inner).toFloat()), 0)
    }
}

/** The height of a row: the number and logo line and two lines of the name, at the font size of the device. */
@Composable
private fun rowHeight(): Dp {
    val density = LocalDensity.current
    val text = with(density) { SlouchcatType.label.lineHeight.toDp() + SlouchcatType.bodySmall.lineHeight.toDp() * 2 }
    return maxOf(ROW_MIN, maxOf(text, LOGO_SIZE + with(density) { SlouchcatType.bodySmall.lineHeight.toDp() * 2 }) + 12.dp)
}

/** Half an hour is 120 dp wide: a phone hochkant shows about two and a half. */
private val PER_MINUTE = 4.dp
private val CHANNEL_WIDTH = 112.dp

/** The names in it grow with the font up to this scale. */
private const val NAME_FONT = 1.5f
private val LOGO_SIZE = 24.dp
private val ROW_MIN = 64.dp

/** The edge of a marked cell. */
private val EDGE = 3.dp

/** The line «jetzt». */
private val LINE = 2.dp

/** Less of a cell than this (a quarter of an hour) on the screen has no title; what it says changes its width in these steps. */
private val LEAST_CONTENT = 60.dp
private val CONTENT_STEP = 20.dp

/** The line «jetzt» left of the grid: this many pixels are outside for sure. */
private const val HIDDEN = 1_000f
private const val MILLIS_PER_MINUTE = 60_000f
private const val MINUTE = 60_000L
private const val HOUR = 3_600_000L
