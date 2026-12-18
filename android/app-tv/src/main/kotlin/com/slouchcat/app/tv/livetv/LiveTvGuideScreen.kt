package com.slouchcat.app.tv.livetv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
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
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.tv.material3.Text
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.LiveTvZapping
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay
import java.time.Instant
import java.util.Locale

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

    fun row(channelId: Long) = "livetv-guide-row-$channelId"
}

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
fun LiveTvGuide(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents) {
    val c = SlouchcatTheme.colors
    val title = stringResource(R.string.liveTv_guide)
    BackHandler(onBack = events::onClose)
    Box(
        Modifier.fillMaxSize().background(c.bg).testTag(LiveTvGuideKeys.GUIDE).semantics { paneTitle = title }
            .padding(horizontal = TvDimens.safeX, vertical = TvDimens.safeY),
    ) {
        when (ui.state) {
            GuideState.Closed -> Unit
            GuideState.Loading -> GuideLoading(title)
            is GuideState.Ready -> Grid(ui, logo, events)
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
private fun Grid(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents) {
    val c = SlouchcatTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val focus = remember { FocusRequester() }
    var focused by remember { mutableStateOf(false) }
    var typed by remember { mutableStateOf("") }
    // The columns in view move only when the cursor leaves them (not a state: it follows the cursor in the same frame).
    val anchor = remember { ViewAnchor(ui.from) }
    val view = LiveGuideTimes.viewport(anchor.start, ui.time, ui.from, ui.end, VISIBLE_SLOTS).also { anchor.start = it }
    val viewEnd = view.plus(LiveGuideTimes.SLOT.multipliedBy(VISIBLE_SLOTS.toLong()))
    val list = rememberLazyListState()
    val row = ui.focusedRow
    val cell = ui.focused
    val label = row?.let { cellLabel(it, cell, ui, locale) }.orEmpty()
    val watch = stringResource(R.string.liveTv_watchChannel)
    val earlier = stringResource(R.string.liveTv_guideEarlier)
    val later = stringResource(R.string.liveTv_guideLater)
    val close = stringResource(R.string.liveTv_guideClose)
    Column(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        Description(ui, row, cell, locale)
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
                        event.key == Key.DirectionUp -> events.onMove(-1)
                        event.key == Key.DirectionDown -> events.onMove(1)
                        event.key == Key.ChannelUp -> events.onMove(-PAGE)
                        event.key == Key.ChannelDown -> events.onMove(PAGE)
                        event.key == Key.DirectionLeft -> events.onStep(-1)
                        event.key == Key.DirectionRight || event.key == Key.Info -> events.onStep(1)
                        event.key in OK_KEYS -> row?.let { events.onWatch(it.channel.id) }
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
                        row?.let { events.onWatch(it.channel.id) }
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
                        GuideRow(r, ui, index == ui.row && focused, index == ui.row, logo, view, viewEnd, channelWidth, perMinute)
                    }
                }
            }
            NowLine(ui, view, viewEnd, channelWidth, perMinute)
        }
    }
    LaunchedEffect(Unit) {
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
                    )
                }
            }
        }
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
private fun cellLabel(row: LiveGuideRow, cell: LiveGuideCell?, ui: LiveTvGuideUi, locale: Locale): String {
    val separator = stringResource(R.string.format_separator)
    val number = stringResource(R.string.liveTv_number, row.channel.number)
    val title = cellTitle(row, cell)
    val times = if (cell != null && !row.noData) times(cell, ui, locale) else null
    return listOfNotNull(number, row.channel.name, title, times).joinToString(separator)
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
