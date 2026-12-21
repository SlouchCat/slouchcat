package com.slouchcat.app.tv.livetv

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.browse.recordings.GuideMark
import com.slouchcat.core.browse.recordings.marksOf
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideDays
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.channelIdAt
import com.slouchcat.core.strings.R
import java.time.Instant
import java.util.Locale
import kotlin.math.floor

@Composable
internal fun markWord(mark: GuideMark): String = stringResource(
    when (mark) {
        GuideMark.Running -> R.string.liveTv_recordings_mark_running
        GuideMark.Planned -> R.string.liveTv_recordings_mark_planned
        GuideMark.Series -> R.string.liveTv_recordings_mark_series
    },
)

/** The mark where no shape stands beside it, in the head and for a screen reader: «Aufnahme läuft», as «Läuft» alone would say it of the programme. */
@Composable
internal fun markName(mark: GuideMark): String = if (mark == GuideMark.Running) stringResource(R.string.liveTv_recordings_state_recording) else markWord(mark)

/**
 * What the grid shows: the half hours on top, below them the channels with their cells between the
 * two edges of [ui], the line «jetzt» behind them. It holds no focus itself; [focused] says whether
 * the control around it has it: only then the marked cell is light with the ring of the focus, else
 * its frame is neutral. [marks]: with recordings.
 */
@Composable
internal fun GuideCells(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, focused: Boolean, marks: Boolean, list: LazyListState) {
    val locale = LocalConfiguration.current.locales[0]
    // The words of the marks are measured once for the whole grid, not per row (H-4 of the review of 7c).
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val words = GuideMark.entries.associateWith { markWord(it) }
    val wordWidths = remember(words, density) { words.mapValues { (_, word) -> with(density) { measurer.measure(word, TvType.badge).size.width.toDp() } } }
    BoxWithConstraints(Modifier.fillMaxSize()) {
        // What is left below the last whole row: it fades out while more follows, and at the end of
        // the list it stays free, so a whole row always stands on top (T-5 of the design review).
        val room = maxHeight - TvDimens.Badge.Height - TvDimens.xs
        val rest = (room - (ROW_HEIGHT + TvDimens.xs) * floor((room + TvDimens.xs) / (ROW_HEIGHT + TvDimens.xs)) + TvDimens.xs).coerceAtLeast(0.dp)
        val perMinute = (maxWidth - CHANNEL_WIDTH) / (LiveTvGuideViewModel.VISIBLE_SLOTS * LiveGuideTimes.SLOT.toMinutes().toFloat())
        // Behind the rows; the cells draw their piece of it below what they say.
        NowLine(ui, perMinute)
        Column(Modifier.fillMaxSize().fadeBelow(rest, list, SlouchcatTheme.colors.bg), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
            TimeHeader(ui, perMinute, locale)
            val rows = ui.rows
            LazyColumn(state = list, contentPadding = PaddingValues(bottom = rest), verticalArrangement = Arrangement.spacedBy(TvDimens.xs), userScrollEnabled = false) {
                // The keys of all rows, the rows themselves only when they are drawn.
                items(rows.size, key = rows::channelIdAt) { index ->
                    GuideRow(rows[index], ui, focused, index == ui.row, logo, perMinute, locale, words.takeIf { marks }, wordWidths)
                }
            }
        }
    }
    // Opened, or another group: from the marked row on, wherever the rows of before stood (L-3 of the review).
    LaunchedEffect(ui.top) { list.scrollToItem(ui.row) }
    // The marked row stays in sight.
    LaunchedEffect(ui.row, ui.rows.size) {
        val info = list.layoutInfo
        val shown = info.visibleItemsInfo.filter { it.offset >= info.viewportStartOffset && it.offset + it.size <= info.viewportEndOffset }
        val first = shown.firstOrNull()?.index ?: return@LaunchedEffect list.scrollToItem(ui.row)
        val last = shown.last().index
        when {
            ui.row < first -> list.scrollToItem(ui.row)
            ui.row > last -> list.scrollToItem((ui.row - (last - first)).coerceAtLeast(0))
        }
    }
}

/** The lowest [height] goes over into [ground] while [list] has more below: a row that does not fit is not cut hard. */
private fun Modifier.fadeBelow(height: Dp, list: LazyListState, ground: Color): Modifier = drawWithContent {
    drawContent()
    if (height > 0.dp && list.canScrollForward) {
        val top = size.height - height.toPx()
        drawRect(Brush.verticalGradient(listOf(ground.copy(alpha = 0f), ground), top, size.height), Offset(0f, top), Size(size.width, height.toPx()))
    }
}

/** The labels of the half hours in view; in the corner the day of the left edge, at midnight the new day. */
@Composable
private fun TimeHeader(ui: LiveTvGuideUi, perMinute: Dp, locale: Locale) {
    val c = SlouchcatTheme.colors
    val separator = stringResource(R.string.format_separator)
    // The half hours count from the start of the axis, wherever the grid stands; one that begins left of it has no label.
    val columns = remember(ui.axis.from, ui.left, ui.zone, locale) {
        val before = LiveGuideTimes.SLOT.multipliedBy(LiveGuideTimes.minutes(ui.axis.from, ui.left).toLong() / LiveGuideTimes.SLOT.toMinutes())
        LiveGuideDays.columns(LiveGuideTimes.slots(ui.axis.from.plus(before), ui.right), ui.zone, locale)
    }
    Row(Modifier.fillMaxWidth().height(TvDimens.Badge.Height), verticalAlignment = Alignment.CenterVertically) {
        Text(
            LiveGuideDays.weekdayAndDate(ui.edge, locale),
            style = TvType.label,
            color = c.tx,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.width(CHANNEL_WIDTH).testTag(LiveTvGuideKeys.CORNER),
        )
        Box(Modifier.weight(1f).clipToBounds()) {
            columns.forEachIndexed { n, column ->
                if (column.at < ui.left) return@forEachIndexed
                // The corner names the day of the first column; a new day stands at its midnight.
                val text = listOfNotNull(column.time, column.day.takeIf { n > 0 }).joinToString(separator)
                Text(
                    text,
                    style = TvType.small,
                    color = c.tx2,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.offset(x = perMinute * LiveGuideTimes.minutes(ui.left, column.at)).width(perMinute * LiveGuideTimes.SLOT.toMinutes().toFloat()).padding(start = TvDimens.s),
                )
            }
        }
    }
}

/** The line «jetzt» behind the rows, while the moment is in view. */
@Composable
private fun NowLine(ui: LiveTvGuideUi, perMinute: Dp) {
    if (ui.now < ui.left || ui.now >= ui.right) return
    val c = SlouchcatTheme.colors
    val x = CHANNEL_WIDTH + perMinute * LiveGuideTimes.minutes(ui.left, ui.now)
    val now = stringResource(R.string.liveTv_guideNow)
    Box(Modifier.fillMaxHeight().offset(x = x).width(TvDimens.borderThick).background(c.accent).testTag(LiveTvGuideKeys.NOW).semantics { contentDescription = now })
}

/** The piece of the line «jetzt» in a cell from [start] to [end]: over its ground, below what it says. */
private fun Modifier.nowBehind(now: Instant, start: Instant, end: Instant, perMinute: Dp, color: Color): Modifier =
    if (now < start || now >= end) this else drawBehind { drawRect(color, Offset((perMinute * LiveGuideTimes.minutes(start, now)).toPx(), 0f), Size(TvDimens.borderThick.toPx(), size.height)) }

/** The part of a cell that is in view: from [start] to [end]. What is not loaded comes in pieces of an hour. */
private data class ShownCell(val index: Int, val cell: LiveGuideCell, val start: Instant, val end: Instant)

private fun shownCells(row: LiveGuideRow, ui: LiveTvGuideUi): List<ShownCell> = buildList {
    row.cells.forEachIndexed { index, cell ->
        val start = maxOf(cell.start, ui.left)
        val end = minOf(cell.end, ui.right)
        if (start >= end) return@forEachIndexed
        if (cell.kind == LiveGuideCellKind.Loading) {
            LiveGuideTimes.hours(start, end, ui.axis.from).forEach { (from, until) -> add(ShownCell(index, cell, from, until)) }
        } else {
            add(ShownCell(index, cell, start, end))
        }
    }
}

@Composable
private fun GuideRow(
    row: LiveGuideRow,
    ui: LiveTvGuideUi,
    focused: Boolean,
    current: Boolean,
    logo: (LiveChannel) -> Any?,
    perMinute: Dp,
    locale: Locale,
    /** With recordings: the words of the marks; `null` shows no mark. */
    words: Map<GuideMark, String>?,
    wordWidths: Map<GuideMark, Dp>,
) {
    val c = SlouchcatTheme.colors
    Row(Modifier.fillMaxWidth().height(ROW_HEIGHT).testTag(LiveTvGuideKeys.row(row.channel.id)), verticalAlignment = Alignment.CenterVertically) {
        Row(Modifier.width(CHANNEL_WIDTH).padding(end = TvDimens.s), horizontalArrangement = Arrangement.spacedBy(TvDimens.s), verticalAlignment = Alignment.CenterVertically) {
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
            for (piece in shownCells(row, ui)) {
                val chosen = piece.index == markedCell && (piece.cell.kind != LiveGuideCellKind.Loading || ui.time >= piece.start && ui.time < piece.end)
                val place = Modifier.offset(x = perMinute * LiveGuideTimes.minutes(ui.left, piece.start)).width(perMinute * LiveGuideTimes.minutes(piece.start, piece.end)).fillMaxHeight().padding(end = if (piece.end < ui.right) TvDimens.xs else 0.dp)
                if (piece.cell.kind == LiveGuideCellKind.Loading) {
                    Placeholder(piece, ui, chosen, focused, perMinute, locale, place)
                } else {
                    GuideCell(row, piece, ui, chosen, focused, perMinute, words, wordWidths, place)
                }
            }
        }
    }
}

/** The ground and the frame of a cell: [chosen] light with the ring of the focus while the grid has it, else a neutral frame. */
@Composable
private fun Modifier.cellGround(piece: ShownCell, ui: LiveTvGuideUi, chosen: Boolean, focused: Boolean, perMinute: Dp): Modifier {
    val c = SlouchcatTheme.colors
    // Straight where the cell goes on beyond the edge of the grid.
    val before = if (piece.start > piece.cell.start) 0.dp else TvDimens.radiusMenuItem
    val after = if (piece.end < piece.cell.end) 0.dp else TvDimens.radiusMenuItem
    val shape = RoundedCornerShape(topStart = before, topEnd = after, bottomEnd = after, bottomStart = before)
    val ground = when {
        chosen && focused -> c.tx
        chosen -> c.s3
        piece.cell.holds(ui.now) && piece.cell.kind != LiveGuideCellKind.Loading -> c.s2
        else -> c.s1
    }
    val frame = when {
        chosen && focused -> Modifier.border(TvDimens.borderFocus, c.focus, shape)
        chosen -> Modifier.border(TvDimens.borderThick, c.tx2, shape)
        else -> Modifier
    }
    return background(ground, shape).nowBehind(ui.now, piece.start, piece.end, perMinute, c.accent).then(frame)
}

/**
 * An hour that is not loaded (yet): a block with a bar where the title will be. The marked one says
 * «Wird geladen …», so the remote does not seem dead while a step waits for it; where nothing is on
 * its way it says its time instead, and the others show no bar.
 */
@Composable
private fun Placeholder(piece: ShownCell, ui: LiveTvGuideUi, chosen: Boolean, focused: Boolean, perMinute: Dp, locale: Locale, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    Box(modifier.cellGround(piece, ui, chosen, focused, perMinute).padding(horizontal = TvDimens.s), contentAlignment = Alignment.CenterStart) {
        when {
            chosen -> Text(
                if (ui.lostHere) moment(ui.time, ui, locale) else stringResource(R.string.common_loading),
                style = TvType.body.copy(fontWeight = if (focused) FontWeight.SemiBold else FontWeight.Normal),
                color = if (focused) c.bg else c.tx,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.testTag(LiveTvGuideKeys.WAITING),
            )
            !ui.lostIn(piece.start, piece.end) -> Box(Modifier.fillMaxWidth(BAR_SHARE).height(TvDimens.m).background(c.s3, RoundedCornerShape(TvDimens.radiusBadge)))
        }
    }
}

/** A programme or what stands in its place. What it says stays in the part of it that is in view. */
@Composable
private fun GuideCell(
    row: LiveGuideRow,
    piece: ShownCell,
    ui: LiveTvGuideUi,
    chosen: Boolean,
    focused: Boolean,
    perMinute: Dp,
    words: Map<GuideMark, String>?,
    wordWidths: Map<GuideMark, Dp>,
    modifier: Modifier,
) {
    val c = SlouchcatTheme.colors
    val cell = piece.cell
    val on = chosen && focused
    val shown = if (words != null) marksOf(cell.programme) else emptyList()
    val width = perMinute * LiveGuideTimes.minutes(piece.start, piece.end) - TvDimens.xs
    val whole = perMinute * LiveGuideTimes.minutes(cell.start, cell.end) - TvDimens.xs
    // A rest of a programme too small for a few letters says nothing; its marks stay.
    val pad = if (width < LEAST_TITLE) TvDimens.xs else TvDimens.s
    val rest = guideTitleRest(width, whole) || (shown.isNotEmpty() && guideMarksLeaveNoTitle(width - pad * 2, shown.size))
    val title = @Composable { at: Modifier ->
        if (rest) {
            Spacer(at)
        } else {
            Text(
                cellTitle(cell),
                style = TvType.body.copy(fontWeight = if (on) FontWeight.SemiBold else FontWeight.Normal),
                color = when {
                    on -> c.bg
                    cell.end <= ui.now || cell.programme == null -> c.tx3
                    else -> c.tx
                },
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = at.testTag(LiveTvGuideKeys.title(row.channel.id, cell.start)),
            )
        }
    }
    Box(modifier.cellGround(piece, ui, chosen, focused, perMinute).padding(horizontal = pad), contentAlignment = Alignment.CenterStart) {
        if (shown.isEmpty() || words == null) {
            title(Modifier)
        } else {
            // The words only when the cell has room for all of them beside some title; else the
            // shapes and the edge, the words in the announcement (lesson of 7b).
            CellMarks(shown, words, showWords = guideMarkWordsFit(width - pad * 2, shown.map(wordWidths::getValue)), onLight = on, row.channel.id, cell.start, title)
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
        // On the light ground of the focus the colours are too pale to be seen; there the shapes tell the marks apart.
        onLight -> c.bg
        GuideMark.Running in marks -> c.accent
        GuideMark.Planned in marks -> c.warn
        else -> c.tx2
    }
    Row(Modifier.fillMaxSize().testTag(LiveTvGuideKeys.marks(channelId, start)), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Box(Modifier.width(TvDimens.borderFocus).fillMaxHeight(0.6f).background(edge, RoundedCornerShape(TvDimens.borderFocus)))
        for (mark in marks) {
            val tint = when {
                onLight -> c.bg
                mark == GuideMark.Running -> c.accent
                mark == GuideMark.Planned -> c.warn
                else -> c.tx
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

/** Whether a cell of which [width] of its [whole] width is in view shows no title: the rest of a programme too small for a few letters. A short programme that is all in view keeps its. */
internal fun guideTitleRest(width: Dp, whole: Dp): Boolean = width < minOf(whole, LEAST_TITLE) - TvDimens.borderThin

/** Whether the edge and the shapes of [marks] marks leave no room for a letter in the [inner] width of a cell: «…» alone says nothing. */
internal fun guideMarksLeaveNoTitle(inner: Dp, marks: Int): Boolean =
    inner - TvDimens.borderFocus - (MARK_SIZE + TvDimens.xs) * marks - TvDimens.xs < TvDimens.xl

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
internal val MARK_SIZE = TvDimens.xs * 2

/** The shape of a mark: a filled dot (running), a ring (planned, also waiting), a rhombus (series). */
@Composable
internal fun MarkShape(mark: GuideMark, tint: Color) {
    val size = MARK_SIZE
    when (mark) {
        GuideMark.Running -> Box(Modifier.size(size).background(tint, CircleShape))
        GuideMark.Planned -> Box(Modifier.size(size).border(TvDimens.borderThick, tint, CircleShape))
        GuideMark.Series -> Box(Modifier.size(size).rotate(45f).background(tint))
    }
}

/** The title of a cell: the programme, «Keine Angabe» between two, «Keine Programmdaten» behind the last one, or that it is on its way. */
@Composable
internal fun cellTitle(cell: LiveGuideCell?): String = when (cell?.kind) {
    LiveGuideCellKind.Programme -> cell.programme?.title.orEmpty()
    LiveGuideCellKind.Gap -> stringResource(R.string.liveTv_noInfo)
    LiveGuideCellKind.Loading -> stringResource(R.string.common_loading)
    LiveGuideCellKind.NoData, null -> stringResource(R.string.liveTv_noGuide)
}

/** «14:00», with the day when it is not today («Di 15.12. · 20:30»). */
@Composable
internal fun moment(at: Instant, ui: LiveTvGuideUi, locale: Locale): String =
    listOfNotNull(LiveGuideDays.otherDay(at, ui.now, ui.zone, locale), LiveGuideTimes.time(at, ui.zone, locale)).joinToString(stringResource(R.string.format_separator))

/**
 * «14:00 – 15:00», with the day when it is not today; behind the last programme only the time of
 * the cursor (its cell ends where a window ends, which says nothing), and nothing while it loads.
 */
@Composable
internal fun times(cell: LiveGuideCell, ui: LiveTvGuideUi, locale: Locale): String? {
    if (cell.kind == LiveGuideCellKind.Loading) return null
    if (cell.kind == LiveGuideCellKind.NoData) return moment(ui.time, ui, locale)
    val start = cell.programme?.start?.toInstant() ?: cell.start
    val end = cell.programme?.end?.toInstant() ?: cell.end
    val text = stringResource(R.string.liveTv_times, LiveGuideTimes.time(start, ui.zone, locale), LiveGuideTimes.time(end, ui.zone, locale))
    return listOfNotNull(LiveGuideDays.otherDay(start, ui.now, ui.zone, locale), text).joinToString(stringResource(R.string.format_separator))
}

/** What a screen reader says on the grid: channel, programme, times; where it did not load the channel and that time. */
@Composable
internal fun cellLabel(row: LiveGuideRow, cell: LiveGuideCell?, ui: LiveTvGuideUi, locale: Locale, marks: Boolean = false): String {
    val number = stringResource(R.string.liveTv_number, row.channel.number)
    val title = if (ui.lostHere) moment(ui.time, ui, locale) else cellTitle(cell)
    // The words of the marks are always said, also where the cell shows only the shapes.
    val words = if (marks && cell != null) marksOf(cell.programme).map { markName(it) } else emptyList()
    return (listOfNotNull(number, row.channel.name, title, cell?.let { times(it, ui, locale) }) + words).joinToString(stringResource(R.string.format_separator))
}

/** The column of the channels. */
private val CHANNEL_WIDTH = TvDimens.Card.Wide

/** A row holds one line of text beside a logo; low enough that five channels show below the two bars. */
private val ROW_HEIGHT = TvDimens.Button.Height

/** A rest of a programme narrower than this shows no title. */
private val LEAST_TITLE = TvDimens.Menu.Item + TvDimens.m

/** The bar of a placeholder takes this share of its hour. */
private const val BAR_SHARE = 0.5f
