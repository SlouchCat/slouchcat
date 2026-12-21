package com.slouchcat.app.mobile.livetv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsPropertyKey
import androidx.compose.ui.semantics.SemanticsPropertyReceiver
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTag
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.browse.recordings.GuideMark
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.browse.recordings.marksOf
import com.slouchcat.core.design.BarNavigation
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.EmptyState
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.TopBar
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.strings.R
import java.time.Instant
import java.util.Locale
import kotlin.math.roundToInt
import kotlinx.coroutines.delay

/** What the programme guide asks of its page. */
interface LiveTvGuideEvents {
    /** A tap on a cell: the programme of [row] at [at]; its description shows on top. */
    fun onChoose(row: Int, at: Instant)

    /** «Frühere Sendung» (−1), «Spätere Sendung» (+1) on the chosen channel. */
    fun onStep(delta: Int)

    /** The grid was scrolled: [at] is the time at its right edge (the next piece may load). */
    fun onSeen(at: Instant)

    /** «Diesen Sender schauen». */
    fun onWatch(channelId: Long)

    /** «Programmführer schliessen» and the system's Back: to where the guide was opened. */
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
    const val WATCH = "livetv-guide-watch"
    const val RECORD = "livetv-guide-record"
    const val STOP = "livetv-guide-stop"
    const val OPEN_RECORDING = "livetv-guide-open-recording"
    const val OPEN_RULE = "livetv-guide-open-rule"
    const val TITLE = "livetv-guide-title"
    const val NOTE = "livetv-guide-note"
    const val LEGEND = "livetv-guide-legend"
    const val ALL = "livetv-guide-recordings"

    fun mark(channelId: Long, cell: Int) = "livetv-guide-mark-$channelId-$cell"

    internal fun markWord(channelId: Long, cell: Int, mark: GuideMark) = "livetv-guide-mark-$channelId-$cell-word-${mark.name}"

    internal fun markDot(channelId: Long, cell: Int, mark: GuideMark) = "livetv-guide-mark-$channelId-$cell-dot-${mark.name}"

    fun edge(channelId: Long, cell: Int) = "livetv-guide-edge-$channelId-$cell"

    fun row(channelId: Long) = "livetv-guide-row-$channelId"

    fun cell(channelId: Long, index: Int) = "livetv-guide-cell-$channelId-$index"
}

/**
 * «Programmführer» on the phone (concept 31, 11.5 and 13; package 6), over the picture: rows are
 * the channels of the chosen group, columns half hours on the device's clock, a line «jetzt»,
 * the description of the chosen programme on top (quer beside the grid). One finger scrolls the
 * grid both ways: up and down through the channels, sideways through the time (the channel column
 * and the times stay). A tap on a cell chooses its programme; «Frühere Sendung», «Spätere
 * Sendung» and «Diesen Sender schauen» are buttons, so nothing needs a gesture. A gap says «Keine
 * Angabe», a channel without data «Keine Programmdaten». At most 24 hours, loaded in pieces as the
 * grid comes near the end of what is there. The bar's «Programmführer schliessen» and the
 * system's Back lead to where the guide was opened. With [recordings] (concept 32, B2): the marks of
 * the recordings in the cells with a word, and in the description what fits the programme after
 * «Diesen Sender schauen» (E-M1); without them the guide stays as before (E-M9).
 */
@Composable
fun LiveTvGuide(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents, recordings: LiveTvRecordings? = null, bar: ((LiveTvTarget) -> Unit)? = null) {
    BackHandler(onBack = events::onClose)
    if (bar != null) {
        // The target «Programm» of the bar of «Fernsehen» (H-b of the review of 7b).
        LiveTvBarFrame(LiveTvTarget.Programme, recordings = recordings != null, onSelect = bar) { GuidePane(ui, logo, events, recordings, framed = true) }
    } else {
        GuidePane(ui, logo, events, recordings, framed = false)
    }
}

@Composable
private fun GuidePane(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents, recordings: LiveTvRecordings?, framed: Boolean) {
    val c = SlouchcatTheme.colors
    val title = stringResource(R.string.liveTv_guide)
    Column(
        Modifier.fillMaxSize().background(c.bg).windowInsetsPadding(WindowInsets.safeDrawing.only(guideInsetSides(framed))).testTag(LiveTvGuideKeys.GUIDE).semantics { paneTitle = title },
    ) {
        val all = recordings?.onAll
        TopBar(title, navigation = BarNavigation.Back, navigationLabel = stringResource(R.string.liveTv_guideClose), onNavigation = events::onClose) {
            // «Aufnahmen» from the guide (B3 of the design review of 7b), only while the profile has recordings.
            if (all != null) {
                SlouchcatIconButton(SlouchcatIcon.Record, stringResource(R.string.liveTv_recordings_title), onClick = { all(RecordingsTab.Library) }, modifier = Modifier.testTag(LiveTvGuideKeys.ALL))
            }
        }
        val body = Modifier.fillMaxWidth().weight(1f)
        when (ui.state) {
            GuideState.Closed -> Unit
            GuideState.Loading -> GuideLoading(title, body)
            is GuideState.Ready -> Ready(ui, logo, events, recordings, body)
            GuideState.NoData -> GuideMessage(R.string.liveTv_noGuide, retry = false, events, body)
            GuideState.NotAllowed -> GuideMessage(R.string.liveTv_notAllowed, retry = false, events, body)
            GuideState.Failed -> GuideMessage(R.string.errors_code_unknown, retry = true, events, body)
        }
    }
}

/**
 * The edges of the window the guide keeps clear itself: all of them over the picture; inside the bar
 * of «Fernsehen» only the top and the sides, the bar takes the bottom (no double edge, like the
 * other pages of the bar).
 */
internal fun guideInsetSides(framed: Boolean): WindowInsetsSides =
    if (framed) WindowInsetsSides.Top + WindowInsetsSides.Horizontal else WindowInsetsSides.Top + WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom

/** The guide is on its way: «Programmführer» with the spinner after a second, like «Sender wird geladen». */
@Composable
private fun GuideLoading(title: String, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    var hint by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(HINT_MS)
        hint = true
    }
    Box(modifier, contentAlignment = Alignment.Center) {
        if (hint) {
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                CircularProgressIndicator(Modifier.size(36.dp), color = c.tx, strokeWidth = 3.dp)
                Text(title, style = SlouchcatType.body, color = c.tx)
            }
        }
    }
}

@Composable
private fun GuideMessage(text: Int, retry: Boolean, events: LiveTvGuideEvents, modifier: Modifier) {
    Column(modifier.verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
        EmptyState(stringResource(text), icon = SlouchcatIcon.Tv)
        if (retry) SlouchcatButton(stringResource(R.string.liveTv_retry), onClick = events::onRetry, kind = ButtonKind.Secondary, leadingIcon = SlouchcatIcon.Refresh)
    }
}

/** Hochkant the description above the grid, quer beside it; with [recordings] the legend of the marks above the grid. */
@Composable
private fun Ready(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents, recordings: LiveTvRecordings?, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    BoxWithConstraints(modifier) {
        val width = maxWidth
        val height = maxHeight
        if (width > height) {
            Row(Modifier.fillMaxSize()) {
                Description(ui, events, recordings, Modifier.width(width * SIDE_SHARE).fillMaxHeight())
                Box(Modifier.width(1.dp).fillMaxHeight().background(c.line))
                Column(Modifier.weight(1f).fillMaxHeight()) {
                    if (recordings != null) GuideLegend()
                    Grid(ui, logo, events, recordings != null, Modifier.fillMaxWidth().weight(1f))
                }
            }
        } else {
            Column(Modifier.fillMaxSize()) {
                Description(ui, events, recordings, Modifier.fillMaxWidth().heightIn(max = height * TOP_SHARE))
                Box(Modifier.fillMaxWidth().height(1.dp).background(c.line))
                if (recordings != null) GuideLegend()
                Grid(ui, logo, events, recordings != null, Modifier.fillMaxWidth().weight(1f))
            }
        }
    }
}

/**
 * The chosen programme in one scrolling column (W1 of the design review of 7b): channel, title and
 * times first, so they stay in sight at a large font, then «Frühere Sendung», «Spätere Sendung» and
 * «Diesen Sender schauen», below them what fits the recording (E-M1: «Schauen» first) with its
 * sentence, the description last. A new choice starts at the top again.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Description(ui: LiveTvGuideUi, events: LiveTvGuideEvents, recordings: LiveTvRecordings?, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val separator = stringResource(R.string.format_separator)
    val row = ui.chosenRow
    val cell = ui.chosen
    val programme = cell?.programme
    val scroll = rememberScrollState()
    LaunchedEffect(ui.row, ui.cell) { scroll.scrollTo(0) }
    Column(
        modifier.testTag(LiveTvGuideKeys.DESCRIPTION).verticalScroll(scroll).padding(horizontal = 16.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            row?.let { Text(stringResource(R.string.liveTv_number, it.channel.number) + separator + it.channel.name, style = SlouchcatType.caption, color = c.tx2) }
            Text(cellTitle(row, cell), style = SlouchcatType.strong, color = c.tx, modifier = Modifier.testTag(LiveTvGuideKeys.TITLE).semantics { heading() })
            if (cell != null && row?.noData == false) {
                val times = listOfNotNull(times(cell, ui, locale), programme?.subtitle?.takeIf { it.isNotBlank() }).joinToString(separator)
                Text(times, style = SlouchcatType.bodySmall, color = c.tx2)
            }
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            val cells = row?.cells.orEmpty()
            SlouchcatIconButton(SlouchcatIcon.Prev, stringResource(R.string.liveTv_guideEarlier), onClick = { events.onStep(-1) }, enabled = ui.cell > 0)
            SlouchcatIconButton(SlouchcatIcon.Next, stringResource(R.string.liveTv_guideLater), onClick = { events.onStep(1) }, enabled = ui.cell < cells.lastIndex)
            row?.let {
                SlouchcatButton(
                    stringResource(R.string.liveTv_watchChannel),
                    onClick = { events.onWatch(it.channel.id) },
                    kind = ButtonKind.Accent,
                    leadingIcon = SlouchcatIcon.Play,
                    modifier = Modifier.testTag(LiveTvGuideKeys.WATCH),
                )
            }
        }
        if (recordings != null && cell != null && row != null) {
            // Only with a button: an empty row would add the column's gap of 8 dp (H-j of the review of 7b).
            if (guideRecordingActions(row, cell, ui.now, recordings.onAll != null).isNotEmpty()) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    GuideRecordingActions(row, cell, ui.now, recordings)
                }
            }
            GuideRecordingNote(row, cell, ui.now)
        }
        programme?.description?.takeIf { it.isNotBlank() }?.let { Text(it, style = SlouchcatType.bodySmall, color = c.tx2) }
    }
}

/**
 * What fits a programme (14.6), in the order of the web's choice (W2 of the design review of 7b):
 * «Aufnehmen» or «Aufnahme öffnen» first, then «Aufnahme absagen» or «Aufnahme beenden» as a
 * danger (only with `canEdit` of the mark), then «Serienregel öffnen» for a programme a series
 * rule covers, with or without a mark of its own.
 */
@Composable
private fun GuideRecordingActions(row: LiveGuideRow, cell: LiveGuideCell, now: Instant, recordings: LiveTvRecordings) {
    val programme = cell.programme
    val mark = programme?.recording
    val running = cell.holds(now)
    val title = programme?.title ?: row.channel.name
    val open = recordings.onAll
    val shown = guideRecordingActions(row, cell, now, open != null)
    if (GuideAction.Record in shown) {
        SlouchcatButton(
            stringResource(R.string.liveTv_recordings_choice_record),
            // Without a programme (no data, a gap) always from now (W-C of the review of 7b).
            onClick = {
                val shown = programme?.takeIf { !row.noData }
                recordings.onRecordProgramme(row.channel, shown, running || shown == null)
            },
            kind = ButtonKind.Secondary,
            leadingIcon = SlouchcatIcon.Record,
            modifier = Modifier.testTag(LiveTvGuideKeys.RECORD),
        )
    }
    if (GuideAction.Open in shown && mark != null && open != null) {
        SlouchcatButton(
            stringResource(R.string.liveTv_recordings_choice_open),
            onClick = {
                val details = recordings.onOpenMark
                if (details != null) details(mark.id) else open(if (mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording) RecordingsTab.Running else RecordingsTab.Upcoming)
            },
            kind = ButtonKind.Secondary,
            modifier = Modifier.testTag(LiveTvGuideKeys.OPEN_RECORDING),
        )
    }
    if (GuideAction.Stop in shown && mark != null) {
        val recording = mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording
        SlouchcatButton(
            stringResource(if (recording) R.string.liveTv_recordings_choice_stop else R.string.liveTv_recordings_choice_cancel),
            onClick = { recordings.onStopMark(mark, title, programme?.seriesRule != null) },
            kind = ButtonKind.Danger,
            leadingIcon = SlouchcatIcon.Close,
            modifier = Modifier.testTag(LiveTvGuideKeys.STOP),
        )
    }
    // A programme a series rule covers, also a planned episode of it (W-A of the review of 7b).
    if (GuideAction.Rule in shown && open != null) {
        SlouchcatButton(
            stringResource(R.string.liveTv_recordings_choice_rule),
            onClick = { open(RecordingsTab.Rules) },
            kind = ButtonKind.Ghost,
            modifier = Modifier.testTag(if (mark == null) LiveTvGuideKeys.OPEN_RECORDING else LiveTvGuideKeys.OPEN_RULE),
        )
    }
}

/** A button of the description that fits the recording, in the order it stands. */
internal enum class GuideAction { Record, Open, Stop, Rule }

/** The buttons [GuideRecordingActions] shows for [cell]; [pages]: the page «Aufnahmen» is there. */
internal fun guideRecordingActions(row: LiveGuideRow, cell: LiveGuideCell, now: Instant, pages: Boolean): List<GuideAction> {
    val mark = cell.programme?.recording
    return buildList {
        if (mark == null && cell.recordable(now)) add(GuideAction.Record)
        if (mark != null && pages) add(GuideAction.Open)
        if (cell.end > now && mark != null && mark.canEdit == true) add(GuideAction.Stop)
        if (cell.programme?.seriesRule != null && pages) add(GuideAction.Rule)
    }
}

/**
 * The sentence of the situation: over, recorded already, what calling off a planned one of this
 * profile means (W2 of the design review of 7b), planned already, or how to record now without data.
 */
@Composable
private fun GuideRecordingNote(row: LiveGuideRow, cell: LiveGuideCell, now: Instant) {
    val c = SlouchcatTheme.colors
    val mark = cell.programme?.recording
    val text = when {
        cell.end <= now -> R.string.liveTv_recordings_choice_ended
        mark?.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording -> R.string.liveTv_recordings_choice_alreadyRecorded
        mark != null && mark.canEdit == true && cell.programme?.seriesRule != null -> R.string.liveTv_recordings_choice_cancelRuleHelp
        mark != null && mark.canEdit == true -> R.string.liveTv_recordings_choice_cancelHelp
        mark != null -> R.string.liveTv_recordings_choice_alreadyPlanned
        cell.programme == null && cell.recordable(now) -> R.string.liveTv_recordings_choice_recordNoGuide
        else -> null
    } ?: return
    Text(stringResource(text), style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.testTag(LiveTvGuideKeys.NOTE))
}

/**
 * Whether a cell shows the words of its marks below the title (B3 of the design review of 7b): not
 * in a short programme (under [NARROW]) and not when the row has no room for two lines of the
 * title and the line of the marks (a large font); the dots, the edge and the cell's label stay.
 */
internal fun guideMarkWords(cellWidth: Dp, rowHeight: Dp, titleLine: Dp, markLine: Dp): Boolean =
    cellWidth >= NARROW && rowHeight - CELL_INSET >= titleLine * 2 + markLine

/**
 * Whether the words of all the marks of a cell fit on its line (M-1 of the review of 7b): each a
 * dot, a gap and its word ([wordWidths], measured once), the gap between them, inside the cell's
 * padding. Else no word at all: the dots and the edge stay, the words are in the cell's label.
 */
internal fun guideMarksFit(cellWidth: Dp, wordWidths: List<Dp>): Boolean {
    if (wordWidths.isEmpty()) return true
    val needed = wordWidths.fold(0.dp) { sum, word -> sum + DOT + MARK_WORD_GAP + word } + MARKS_GAP * (wordWidths.size - 1)
    return needed <= cellWidth - CELL_END - CELL_PADDING * 2
}

@Composable
private fun markText(mark: GuideMark): String = stringResource(
    when (mark) {
        GuideMark.Planned -> R.string.liveTv_recordings_mark_planned
        GuideMark.Running -> R.string.liveTv_recordings_mark_running
        GuideMark.Series -> R.string.liveTv_recordings_mark_series
    },
)

@Composable
private fun markColor(mark: GuideMark): Color {
    val c = SlouchcatTheme.colors
    return when (mark) {
        GuideMark.Planned -> c.warn
        GuideMark.Running -> c.danger
        GuideMark.Series -> c.tx2
    }
}

/** The dot of a mark: round, «Serie» a diamond like the web, so the marks differ in shape too. */
@Composable
private fun MarkDot(mark: GuideMark, modifier: Modifier = Modifier) {
    val color = markColor(mark)
    Box(modifier.size(DOT), contentAlignment = Alignment.Center) {
        if (mark == GuideMark.Series) {
            Box(Modifier.size(DOT - 1.dp).rotate(45f).background(color))
        } else {
            Box(Modifier.size(DOT).background(color, CircleShape))
        }
    }
}

/** A mark with its dot and its word. */
@Composable
private fun MarkLabel(mark: GuideMark, style: TextStyle, modifier: Modifier = Modifier, wordModifier: Modifier = Modifier) {
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(MARK_WORD_GAP), verticalAlignment = Alignment.CenterVertically) {
        MarkDot(mark)
        Text(markText(mark), style = style, color = SlouchcatTheme.colors.tx2, maxLines = 1, modifier = wordModifier)
    }
}

/** Above the grid: what the dots mean, and how to choose a programme (B3 of the design review of 7b). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun GuideLegend() {
    val c = SlouchcatTheme.colors
    val hint = stringResource(R.string.liveTv_recordings_guide_hint)
    // One announcement: what the dots are, their three words and the sentence (H-a of the review of 7b, like the TV).
    val said = (listOf(stringResource(R.string.liveTv_recordings_guide_legend)) + GuideMark.entries.map { markText(it) } + hint).joinToString(stringResource(R.string.format_separator))
    Column(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp).testTag(LiveTvGuideKeys.LEGEND).semantics(mergeDescendants = true) { contentDescription = said },
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            GuideMark.entries.forEach { MarkLabel(it, SlouchcatType.caption) }
        }
        Text(hint, style = SlouchcatType.caption, color = c.tx2)
    }
}

/**
 * The grid: the time row on top, the channels below; the channel column stays while the time
 * scrolls sideways (one scroll state for every row), the time row stays while the channels scroll.
 */
@Composable
private fun Grid(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents, marks: Boolean, modifier: Modifier) {
    val density = LocalDensity.current
    val locale = LocalConfiguration.current.locales[0]
    val scroll = rememberScrollState()
    val rows = rememberLazyListState(initialFirstVisibleItemIndex = (ui.row - 1).coerceAtLeast(0))
    val content = PER_MINUTE * LiveGuideTimes.minutes(ui.from, ui.until)
    val rowHeight = rowHeight()
    val current by rememberUpdatedState(events)
    // The words of the marks, measured once for the grid at the font of the device (M-1 of the review of 7b).
    val measurer = rememberTextMeasurer()
    val words = GuideMark.entries.map { markText(it) }
    val wordWidths: Map<GuideMark, Dp> = remember(measurer, words, density) {
        GuideMark.entries.zip(words).associate { (mark, word) -> mark to with(density) { measurer.measure(word, SlouchcatType.badge, maxLines = 1).size.width.toDp() } }
    }
    BoxWithConstraints(modifier.testTag(LiveTvGuideKeys.GRID).clipToBounds()) {
        val viewPx = with(density) { (maxWidth - CHANNEL_WIDTH).toPx() }
        val perMinutePx = with(density) { PER_MINUTE.toPx() }
        Column(Modifier.fillMaxSize()) {
            TimeHeader(ui, scroll, content, locale)
            LazyColumn(Modifier.fillMaxSize(), state = rows) {
                itemsIndexed(ui.rows, key = { _, r -> r.channel.id }) { index, row ->
                    GuideRow(row, index, ui, logo, scroll, content, rowHeight, locale, events, if (marks) wordWidths else null)
                }
            }
        }
        NowLine(ui, scroll)
        // The right edge of the grid in time: the next piece loads before the scroll reaches the end.
        LaunchedEffect(ui.from, viewPx) {
            snapshotFlow { scroll.value }.collect { px ->
                current.onSeen(ui.from.plusMillis(((px + viewPx) / perMinutePx * MILLIS_PER_MINUTE).toLong()))
            }
        }
        // «Frühere/Spätere Sendung» keep the chosen programme in sight.
        LaunchedEffect(ui.row, ui.cell, ui.until) {
            val cell = ui.chosen ?: return@LaunchedEffect
            val start = LiveGuideTimes.minutes(ui.from, maxOf(cell.start, ui.from)) * perMinutePx
            val end = LiveGuideTimes.minutes(ui.from, cell.end) * perMinutePx
            val slot = LiveGuideTimes.SLOT.toMinutes() * perMinutePx
            when {
                start < scroll.value -> scroll.scrollTo(start.roundToInt())
                start > scroll.value + viewPx - slot / 2 || (end > scroll.value + viewPx && end - start <= viewPx) -> scroll.scrollTo((start - slot / 2).coerceAtLeast(0f).roundToInt())
            }
        }
    }
    LaunchedEffect(ui.row) {
        val info = rows.layoutInfo
        if (info.visibleItemsInfo.none { it.index == ui.row && it.offset >= info.viewportStartOffset && it.offset + it.size <= info.viewportEndOffset }) {
            rows.scrollToItem((ui.row - 1).coerceAtLeast(0))
        }
    }
}

/** The labels of the half hours (with the day when it is not today), moving with the grid. */
@Composable
private fun TimeHeader(ui: LiveTvGuideUi, scroll: ScrollState, content: Dp, locale: Locale) {
    val c = SlouchcatTheme.colors
    val separator = stringResource(R.string.format_separator)
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
        Spacer(Modifier.width(CHANNEL_WIDTH))
        Box(Modifier.weight(1f).horizontalScroll(scroll)) {
            Box(Modifier.width(content)) {
                for (slot in ui.slots) {
                    val day = LiveGuideTimes.otherDay(slot, ui.now, ui.zone, locale)
                    val text = listOfNotNull(day, LiveGuideTimes.time(slot, ui.zone, locale)).joinToString(separator)
                    Text(
                        text,
                        style = SlouchcatType.caption,
                        color = c.tx2,
                        maxLines = 1,
                        modifier = Modifier.offset(x = PER_MINUTE * LiveGuideTimes.minutes(ui.from, slot)).width(SLOT_WIDTH).padding(start = 6.dp),
                    )
                }
            }
        }
    }
}

/** The line «jetzt» over the rows, moving with the grid; clipped to the time area. */
@Composable
private fun NowLine(ui: LiveTvGuideUi, scroll: ScrollState) {
    if (ui.now < ui.from || ui.now >= ui.until) return
    val c = SlouchcatTheme.colors
    val density = LocalDensity.current
    val now = stringResource(R.string.liveTv_guideNow)
    val x = with(density) { (PER_MINUTE * LiveGuideTimes.minutes(ui.from, ui.now)).toPx() }
    Box(Modifier.fillMaxSize().padding(start = CHANNEL_WIDTH).clipToBounds()) {
        Box(
            Modifier
                .offset { IntOffset((x - scroll.value).roundToInt(), 0) }
                .fillMaxHeight()
                .width(2.dp)
                .background(c.accent)
                .testTag(LiveTvGuideKeys.NOW)
                .semantics { contentDescription = now },
        )
    }
}

/** A row: number, logo and name of the channel, then its programmes along the time. */
@Composable
private fun GuideRow(
    row: LiveGuideRow,
    index: Int,
    ui: LiveTvGuideUi,
    logo: (LiveChannel) -> Any?,
    scroll: ScrollState,
    content: Dp,
    rowHeight: Dp,
    locale: Locale,
    events: LiveTvGuideEvents,
    /** With recordings: the widths of the words of the marks; `null` shows no mark. */
    wordWidths: Map<GuideMark, Dp>?,
) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(8.dp)
    val chosenRow = index == ui.row
    val density = LocalDensity.current
    val titleLine = with(density) { SlouchcatType.bodySmall.lineHeight.toDp() }
    val markLine = with(density) { SlouchcatType.badge.lineHeight.toDp() }
    Row(Modifier.fillMaxWidth().height(rowHeight).padding(vertical = 2.dp).testTag(LiveTvGuideKeys.row(row.channel.id))) {
        Column(Modifier.width(CHANNEL_WIDTH).fillMaxHeight().padding(horizontal = 8.dp), verticalArrangement = Arrangement.Center) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(row.channel.number.toString(), style = SlouchcatType.label, color = if (chosenRow) c.accent else c.tx3, maxLines = 1)
                LiveLogo(logo(row.channel), LOGO_SIZE)
            }
            Text(row.channel.name, style = SlouchcatType.bodySmall, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        Box(Modifier.weight(1f).fillMaxHeight().horizontalScroll(scroll)) {
            Box(Modifier.width(content).fillMaxHeight()) {
                row.cells.forEachIndexed { n, cell ->
                    val on = chosenRow && n == ui.cell
                    val past = cell.end <= ui.now
                    val shown = if (wordWidths != null) marksOf(cell.programme) else emptyList()
                    val label = (listOf(cellLabel(row, cell, ui, locale)) + shown.map { markText(it) }).joinToString(stringResource(R.string.format_separator))
                    val width = PER_MINUTE * LiveGuideTimes.minutes(cell.start, cell.end)
                    val words = shown.isNotEmpty() && guideMarkWords(width, rowHeight, titleLine, markLine) &&
                        guideMarksFit(width, shown.map { wordWidths?.get(it) ?: 0.dp })
                    // Without the words the dots still need a line: the title keeps one line when two do not fit beside them.
                    val twoLines = width >= NARROW && (shown.isEmpty() || words || rowHeight - CELL_INSET >= titleLine * 2 + DOT + 4.dp)
                    Box(
                        Modifier
                            .offset(x = PER_MINUTE * LiveGuideTimes.minutes(ui.from, cell.start))
                            .width(width)
                            .fillMaxHeight()
                            .padding(end = CELL_END)
                            // Every cell clips to its corners: the ripple and the marks' edge stay inside (A-1).
                            .guideCellClip(shape)
                            .background(if (on) c.s3 else if (cell.holds(ui.now)) c.s2 else c.s1, shape)
                            .clickable(role = Role.Button) { events.onChoose(index, cell.start) }
                            .semantics {
                                contentDescription = label
                                selected = on
                            }
                            .testTag(LiveTvGuideKeys.cell(row.channel.id, n)),
                    ) {
                        // The edge of the first mark over the whole height (never colour alone: dot, word and label say it too).
                        shown.firstOrNull()?.let { first ->
                            Box(Modifier.align(Alignment.CenterStart).width(EDGE).fillMaxHeight().background(markColor(first)).testTag(LiveTvGuideKeys.edge(row.channel.id, n)))
                        }
                        val title = @Composable {
                            Text(
                                cellTitle(row, cell),
                                style = SlouchcatType.bodySmall.copy(fontWeight = if (on) FontWeight.SemiBold else FontWeight.Normal),
                                color = if (past || cell.programme == null) c.tx3 else c.tx,
                                // A short programme: one line with an ellipsis rather than a word broken letter by letter.
                                maxLines = if (twoLines) 2 else 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.clearAndSetSemantics {},
                            )
                        }
                        val inner = Modifier.fillMaxSize().padding(horizontal = CELL_PADDING, vertical = 4.dp)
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
                        if (on) Box(Modifier.matchParentSize().border(2.dp, c.accent, shape))
                    }
                }
            }
        }
    }
}

/** The height of a row: the number and logo line and two lines of the name, at the font size of the device. */
@Composable
private fun rowHeight(): Dp {
    val density = LocalDensity.current
    val text = with(density) { SlouchcatType.label.lineHeight.toDp() + SlouchcatType.bodySmall.lineHeight.toDp() * 2 }
    return maxOf(ROW_MIN, maxOf(text, LOGO_SIZE + with(density) { SlouchcatType.bodySmall.lineHeight.toDp() * 2 }) + 12.dp)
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

/** What a screen reader says on a cell: channel, programme, times. */
@Composable
private fun cellLabel(row: LiveGuideRow, cell: LiveGuideCell, ui: LiveTvGuideUi, locale: Locale): String {
    val separator = stringResource(R.string.format_separator)
    val number = stringResource(R.string.liveTv_number, row.channel.number)
    val times = if (!row.noData) times(cell, ui, locale) else null
    return listOfNotNull(number, row.channel.name, cellTitle(row, cell), times).joinToString(separator)
}

/** Half an hour is this wide: a phone hochkant shows about two and a half. */
private val PER_MINUTE = 4.dp
private val SLOT_WIDTH = PER_MINUTE * 30
private val CHANNEL_WIDTH = 112.dp
private val LOGO_SIZE = 24.dp
private val ROW_MIN = 64.dp

/** A cell narrower than this (a programme under 20 minutes) keeps its title on one line and shows no words of its marks. */
internal val NARROW = 80.dp

/** The vertical padding of a row (2 dp twice) and of a cell (4 dp twice). */
internal val CELL_INSET = 12.dp

/** The edge of a marked cell and the dot of a mark. */
private val EDGE = 3.dp
private val DOT = 6.dp

/** The gap after a cell, its padding at the sides, between a dot and its word, and between two marks. */
private val CELL_END = 2.dp
private val CELL_PADDING = 8.dp
private val MARK_WORD_GAP = 4.dp
private val MARKS_GAP = 8.dp
private const val MILLIS_PER_MINUTE = 60_000f

/** Hochkant the description takes at most this share of the height, quer this share of the width. */
private const val TOP_SHARE = 0.42f
private const val SIDE_SHARE = 0.36f

/** «Programmführer» shows after this long without an answer, like «Sender wird geladen». */
private const val HINT_MS = 1_000L

/** The shape a cell of the guide is clipped to (A-1): the test reads it, not the layers Compose builds for a clip. */
internal val GuideCellClip = SemanticsPropertyKey<Shape>("GuideCellClip")

private var SemanticsPropertyReceiver.guideCellClip by GuideCellClip

/** Clips a cell of the guide to [shape] and names the shape in its semantics. */
internal fun Modifier.guideCellClip(shape: Shape): Modifier = clip(shape).semantics { guideCellClip = shape }
