package com.slouchcat.app.mobile.livetv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.SemanticsPropertyKey
import androidx.compose.ui.semantics.SemanticsPropertyReceiver
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTag
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.browse.recordings.GuideMark
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.design.BarNavigation
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.EmptyState
import com.slouchcat.core.design.SlouchcatActionChip
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatDimens
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.TopBar
import com.slouchcat.core.player.LiveGuideAxis
import com.slouchcat.core.player.LiveGuidePlace
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideDays
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.LocalDate
import java.util.Locale

/** What the programme guide asks of its page. */
interface LiveTvGuideEvents {
    /** A tap on a cell: the programme of [row] at [at]; its description shows on top. */
    fun onChoose(row: Int, at: Instant)

    /** «Frühere Sendung» (−1), «Spätere Sendung» (+1) on the chosen channel. */
    fun onStep(delta: Int)

    /** The grid shows [from] to [until], after the order [place] ([LiveGuidePlace.serial]): what is in view loads once it stops [moving]. */
    fun onSeen(from: Instant, until: Instant, place: Long, moving: Boolean)

    /** The day bar: [day] at the time of day of the left edge, `null` for «Jetzt». */
    fun onDay(day: LocalDate?)

    /** The group row: the channels of [choice], day and time stay. */
    fun onGroup(choice: LiveTvGroup)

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
    const val TEXT = "livetv-guide-description-text"
    const val MORE = "livetv-guide-description-more"
    const val MORE_ARROW = "livetv-guide-description-more-arrow"
    const val WATCH = "livetv-guide-watch"
    const val RECORD = "livetv-guide-record"
    const val STOP = "livetv-guide-stop"
    const val OPEN_RECORDING = "livetv-guide-open-recording"
    const val OPEN_RULE = "livetv-guide-open-rule"
    const val TITLE = "livetv-guide-title"
    const val NOTE = "livetv-guide-note"
    const val LEGEND = "livetv-guide-legend"
    const val ALL = "livetv-guide-recordings"
    const val GROUPS = "livetv-guide-groups"
    const val DAYS = "livetv-guide-days"
    const val DAY_NOW = "livetv-guide-day-now"
    const val CORNER = "livetv-guide-corner"
    const val FAILED = "livetv-guide-failed"
    const val RETRY = "livetv-guide-retry"
    const val ANNOUNCEMENT = "livetv-guide-announcement"

    fun group(choice: LiveTvGroup) = "livetv-guide-" + LiveTvListKeys.group(choice)

    fun day(day: LocalDate) = "livetv-guide-day-$day"

    fun mark(channelId: Long, cell: Int) = "livetv-guide-mark-$channelId-$cell"

    internal fun markWord(channelId: Long, cell: Int, mark: GuideMark) = "livetv-guide-mark-$channelId-$cell-word-${mark.name}"

    internal fun markDot(channelId: Long, cell: Int, mark: GuideMark) = "livetv-guide-mark-$channelId-$cell-dot-${mark.name}"

    fun edge(channelId: Long, cell: Int) = "livetv-guide-edge-$channelId-$cell"

    fun row(channelId: Long) = "livetv-guide-row-$channelId"

    fun cell(channelId: Long, index: Int) = "livetv-guide-cell-$channelId-$index"

    internal fun cellTitle(channelId: Long, index: Int) = "livetv-guide-cell-$channelId-$index-title"
}

/**
 * «Programmführer» on the phone (concept 31, 11.5 and 13; package 6), over the picture: rows are
 * the channels of the chosen group, columns half hours on the device's clock, a line «jetzt»,
 * the description of the chosen programme on top (quer beside the grid). Above the grid the groups of
 * the list ([groups], E-M23) and the days as far as the data reach (E-M25), each a row that scrolls.
 * One finger scrolls the grid both ways: up and down through the channels, sideways through the time
 * (the channel column and the times stay). A tap on a cell chooses its programme; «Frühere Sendung»,
 * «Spätere Sendung» and «Diesen Sender schauen» are buttons, so nothing needs a gesture. A gap says
 * «Keine Angabe», a channel without data «Keine Programmdaten»; what is in view loads, a placeholder
 * stands where it is on its way. The bar's «Programmführer schliessen» and the
 * system's Back lead to where the guide was opened. With [recordings] (concept 32, B2): the marks of
 * the recordings in the cells with a word, and in the description what fits the programme after
 * «Diesen Sender schauen» (E-M1); without them the guide stays as before (E-M9).
 */
@Composable
fun LiveTvGuide(
    ui: LiveTvGuideUi,
    logo: (LiveChannel) -> Any?,
    events: LiveTvGuideEvents,
    recordings: LiveTvRecordings? = null,
    bar: ((LiveTvTarget) -> Unit)? = null,
    groups: List<LiveTvGroup> = emptyList(),
    group: LiveTvGroup = LiveTvGroup.All,
) {
    BackHandler(onBack = events::onClose)
    val pane = @Composable { framed: Boolean -> GuidePane(ui, logo, events, recordings, groups, group, framed) }
    if (bar != null) {
        // The target «Programm» of the bar of «Fernsehen» (H-b of the review of 7b).
        LiveTvBarFrame(LiveTvTarget.Programme, recordings = recordings != null, onSelect = bar) { pane(true) }
    } else {
        pane(false)
    }
}

@Composable
private fun GuidePane(
    ui: LiveTvGuideUi,
    logo: (LiveChannel) -> Any?,
    events: LiveTvGuideEvents,
    recordings: LiveTvRecordings?,
    groups: List<LiveTvGroup>,
    group: LiveTvGroup,
    framed: Boolean,
) {
    val c = SlouchcatTheme.colors
    val title = stringResource(R.string.liveTv_guide)
    // Outside of the two layouts: a turned phone keeps its place in time and in the channels.
    val scroll = rememberGuideScroll(ui)
    val lines = rememberLazyListState(initialFirstVisibleItemIndex = (ui.row - 1).coerceAtLeast(0))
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
            is GuideState.Ready -> Ready(ui, logo, events, recordings, groups, group, scroll, lines, body)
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

@Composable
private fun GuideMessage(text: Int, retry: Boolean, events: LiveTvGuideEvents, modifier: Modifier) {
    Column(modifier.verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
        EmptyState(stringResource(text), icon = SlouchcatIcon.Tv)
        if (retry) SlouchcatButton(stringResource(R.string.liveTv_retry), onClick = events::onRetry, kind = ButtonKind.Secondary, leadingIcon = SlouchcatIcon.Refresh)
    }
}

/**
 * Groups, days and grid together in view: hochkant the groups and days, the description, then the
 * grid; quer the description beside the other three. The description keeps its height, so the grid
 * stays where it is while another programme is chosen (D-5 of the web's review). With [recordings]
 * the legend of the marks stands above the grid, on a low screen or at a large font at the end of the
 * description.
 */
@Composable
private fun Ready(
    ui: LiveTvGuideUi,
    logo: (LiveChannel) -> Any?,
    events: LiveTvGuideEvents,
    recordings: LiveTvRecordings?,
    groups: List<LiveTvGroup>,
    group: LiveTvGroup,
    scroll: GuideScroll,
    lines: LazyListState,
    modifier: Modifier,
) {
    val c = SlouchcatTheme.colors
    Announcement(ui)
    BoxWithConstraints(modifier) {
        val width = maxWidth
        val height = maxHeight
        // A large font needs more room for the words of the buttons, and the legend more than the grid can give (H-3).
        val large = LocalDensity.current.fontScale > LARGE_FONT
        val low = height < LOW || large
        val bars = @Composable {
            GuideGroups(groups, group, events)
            GuideDays(ui, events)
        }
        val grid = @Composable { place: Modifier ->
            if (ui.rows.isEmpty()) {
                Text(emptyGroupText(group), style = SlouchcatType.body, color = c.tx2, modifier = place.padding(horizontal = 16.dp, vertical = 16.dp))
            } else {
                Box(place) {
                    GuideGrid(ui, logo, events, recordings != null, scroll, lines, Modifier.fillMaxSize())
                    if (ui.failed) GuideFailure(events, Modifier.align(Alignment.BottomCenter))
                }
            }
        }
        if (width > height) {
            Row(Modifier.fillMaxSize()) {
                Description(ui, events, recordings, legend = low, Modifier.width(width * SIDE_SHARE).fillMaxHeight())
                Box(Modifier.width(1.dp).fillMaxHeight().background(c.line))
                Column(Modifier.weight(1f).fillMaxHeight()) {
                    bars()
                    if (recordings != null && !low) GuideLegend(Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                    grid(Modifier.fillMaxWidth().weight(1f))
                }
            }
        } else {
            Column(Modifier.fillMaxSize()) {
                bars()
                Description(ui, events, recordings, legend = low, Modifier.fillMaxWidth().height(maxOf(height * TOP_SHARE, minOf(if (large) TOP_LEAST_LARGE else TOP_LEAST, height * TOP_MOST))))
                Box(Modifier.fillMaxWidth().height(1.dp).background(c.line))
                if (recordings != null && !low) GuideLegend(Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                grid(Modifier.fillMaxWidth().weight(1f))
            }
        }
    }
}

/**
 * What a screen reader hears after a jump: «Programm von Mi 23.12.»; nothing to see. Only a change is
 * said, so every other jump ends with a space: the same day tapped twice is heard twice (L-6 of the
 * code review of the guide).
 */
@Composable
private fun Announcement(ui: LiveTvGuideUi) {
    val day = ui.announced
    val text = if (day == null) "" else stringResource(R.string.liveTv_guideDayShown, dayName(day, ui))
    val said = if (ui.place.serial % 2 == 0L) text else text.padEnd(text.length + 1)
    Box(
        Modifier.size(1.dp).testTag(LiveTvGuideKeys.ANNOUNCEMENT).semantics {
            liveRegion = LiveRegionMode.Polite
            contentDescription = said
        },
    )
}

/** «Heute», «Morgen», then «Mi 23.12.». */
@Composable
private fun dayName(day: LocalDate, ui: LiveTvGuideUi): String {
    val today = LiveGuideAxis.dayOf(ui.axis.from, ui.zone)
    return when (day) {
        today -> stringResource(R.string.liveTv_recordings_today)
        today.plusDays(1) -> stringResource(R.string.liveTv_recordings_tomorrow)
        else -> LiveGuideDays.weekdayAndDate(day, LocalConfiguration.current.locales[0])
    }
}

/** The groups of the list (E-M23); «Alle» alone is no choice, as there. */
@Composable
private fun GuideGroups(groups: List<LiveTvGroup>, group: LiveTvGroup, events: LiveTvGuideEvents) {
    if (groups.size < 2) return
    GuideChips(stringResource(R.string.liveTv_groups), groups.indexOf(group), LiveTvGuideKeys.GROUPS) {
        items(groups, key = { LiveTvListKeys.group(it) }) { entry ->
            GuideChip(groupName(entry), selected = entry == group, LiveTvGuideKeys.group(entry)) { events.onGroup(entry) }
        }
    }
}

/** «Jetzt», then the days the data reach; the one at the left edge of the grid is marked (E-M25). */
@Composable
private fun GuideDays(ui: LiveTvGuideUi, events: LiveTvGuideEvents) {
    val days = ui.days
    val shown = ui.day
    GuideChips(stringResource(R.string.liveTv_recordings_planned_day), days.indexOf(shown) + 1, LiveTvGuideKeys.DAYS) {
        item(key = LiveTvGuideKeys.DAY_NOW) {
            SlouchcatActionChip(stringResource(R.string.liveTv_guideNow), onClick = { events.onDay(null) }, Modifier.heightIn(min = SlouchcatDimens.touch).testTag(LiveTvGuideKeys.DAY_NOW))
        }
        items(days, key = { it.toString() }) { day ->
            GuideChip(dayName(day, ui), selected = day == shown, LiveTvGuideKeys.day(day)) { events.onDay(day) }
        }
    }
}

@Composable
private fun GuideChip(text: String, selected: Boolean, tag: String, onClick: () -> Unit) =
    SlouchcatChip(text, selected, onClick, Modifier.heightIn(min = SlouchcatDimens.touch).testTag(tag))

/** A row of chips named [name]: it scrolls, fades out where more follows, and keeps the [chosen] one in view. */
@Composable
private fun GuideChips(name: String, chosen: Int, tag: String, content: LazyListScope.() -> Unit) {
    val bg = SlouchcatTheme.colors.bg
    val state = rememberLazyListState()
    val fade = with(LocalDensity.current) { FADE.toPx() }
    LaunchedEffect(chosen) {
        if (chosen < 0 || state.chipClear(chosen, fade)) return@LaunchedEffect
        // With the one before it, so it is seen that there is more; where both do not fit, right behind the fade.
        state.scrollToItem((chosen - 1).coerceAtLeast(0))
        if (!state.chipClear(chosen, fade)) state.scrollToItem(chosen, (state.layoutInfo.beforeContentPadding - fade).toInt())
    }
    LazyRow(
        Modifier
            .fillMaxWidth()
            .testTag(tag)
            .semantics { contentDescription = name }
            .drawWithContent {
                drawContent()
                if (state.canScrollBackward) drawRect(Brush.horizontalGradient(listOf(bg, bg.copy(alpha = 0f)), 0f, fade), size = Size(fade, size.height))
                if (state.canScrollForward) drawRect(Brush.horizontalGradient(listOf(bg.copy(alpha = 0f), bg), size.width - fade, size.width), Offset(size.width - fade, 0f), Size(fade, size.height))
            },
        state = state,
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        content = content,
    )
}

/** Whether the chip [index] is in view and clear of the [fade], in pixels, at both edges of the row (H-9 of the design review of the guide). */
private fun LazyListState.chipClear(index: Int, fade: Float): Boolean {
    val info = layoutInfo
    val item = info.visibleItemsInfo.firstOrNull { it.index == index } ?: return false
    // The first and the last chip end at the row's padding, where nothing fades.
    val from = if (index == 0) 0f else info.viewportStartOffset + fade
    val until = if (index == info.totalItemsCount - 1) (info.viewportEndOffset - info.afterContentPadding).toFloat() else info.viewportEndOffset - fade
    return item.offset >= from && item.offset + item.size <= until
}

/** A part of the grid did not load: over its lower edge, so nothing moves; «Nochmals» asks for that part only. */
@Composable
private fun GuideFailure(events: LiveTvGuideEvents, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(10.dp)
    Row(
        modifier.padding(12.dp).background(c.elev, shape).border(1.dp, c.frame, shape).padding(start = 16.dp, end = 8.dp, top = 4.dp, bottom = 4.dp).testTag(LiveTvGuideKeys.FAILED).semantics { liveRegion = LiveRegionMode.Polite },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(stringResource(R.string.errors_code_unknown), style = SlouchcatType.bodySmall, color = c.tx, modifier = Modifier.weight(1f, fill = false))
        SlouchcatButton(stringResource(R.string.liveTv_retry), onClick = events::onRetry, kind = ButtonKind.Ghost, leadingIcon = SlouchcatIcon.Refresh, modifier = Modifier.testTag(LiveTvGuideKeys.RETRY))
    }
}

/**
 * The chosen programme. Its controls keep their place whatever is chosen, also while it loads (H-1
 * and H-2 of the design review of the guide): on top the channel with «Frühere» and «Spätere
 * Sendung», at the bottom «Diesen Sender schauen» and «Aufnehmen» ([GuideButtons]). The text between
 * them scrolls, and fades out over an arrow where more follows: title and times, the other actions of a recording
 * with their sentence, the description, on a low screen or at a large font the [legend]. A new
 * choice starts at the top again.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Description(ui: LiveTvGuideUi, events: LiveTvGuideEvents, recordings: LiveTvRecordings?, legend: Boolean, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val separator = stringResource(R.string.format_separator)
    val row = ui.chosenRow
    val cell = ui.chosen
    val programme = cell?.programme
    val scroll = rememberScrollState()
    LaunchedEffect(ui.row, ui.cell) { scroll.scrollTo(0) }
    Column(modifier.testTag(LiveTvGuideKeys.DESCRIPTION)) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            val channel = row?.let { stringResource(R.string.liveTv_number, it.channel.number) + separator + it.channel.name }.orEmpty()
            Text(channel, style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            SlouchcatIconButton(SlouchcatIcon.Prev, stringResource(R.string.liveTv_guideEarlier), onClick = { events.onStep(-1) }, enabled = ui.earlier)
            SlouchcatIconButton(SlouchcatIcon.Next, stringResource(R.string.liveTv_guideLater), onClick = { events.onStep(1) }, enabled = ui.later)
        }
        Box(Modifier.fillMaxWidth().weight(1f)) {
            Column(
                Modifier.fillMaxSize().testTag(LiveTvGuideKeys.TEXT).verticalScroll(scroll).padding(horizontal = 16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    // Beside «Nochmals» nothing is on its way: the time instead of «Wird geladen …» (N-1 of the design review).
                    val lost = cell?.kind == LiveGuideCellKind.Loading && ui.lostAt(ui.time, ui.time.plusMillis(1)) != null
                    Text(
                        if (lost) moment(ui.time, ui, locale) else cellTitle(cell),
                        style = SlouchcatType.strong,
                        color = c.tx,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.testTag(LiveTvGuideKeys.TITLE).semantics { heading() },
                    )
                    val times = when (cell?.kind) {
                        LiveGuideCellKind.Loading, null -> null
                        // Where the data end is where a window ends: only the chosen time means something (M-2 of the code review).
                        LiveGuideCellKind.NoData -> moment(ui.time, ui, locale)
                        else -> listOfNotNull(times(cell, ui, locale), programme?.subtitle?.takeIf { it.isNotBlank() }).joinToString(separator)
                    }
                    if (times != null) Text(times, style = SlouchcatType.bodySmall, color = c.tx2)
                }
                if (recordings != null && cell != null && row != null) {
                    // Only with a button: an empty row would add the column's gap of 8 dp (H-j of the review of 7b).
                    if (guideRecordingActions(cell, ui.now, recordings.onAll != null).any { it == GuideAction.Stop || it == GuideAction.Rule }) {
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            GuideRecordingActions(row, cell, ui.now, recordings)
                        }
                    }
                    GuideRecordingNote(cell, ui.now)
                }
                programme?.description?.takeIf { it.isNotBlank() }?.let { Text(it, style = SlouchcatType.bodySmall, color = c.tx2) }
                if (legend && recordings != null) GuideLegend()
            }
            if (scroll.canScrollForward) {
                // The arrow stands on the ground alone, so no letter shows through it (N-3 of the design review).
                Box(
                    Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(FADE)
                        .background(Brush.verticalGradient(0f to c.bg.copy(alpha = 0f), 0.55f to c.bg, 1f to c.bg))
                        .testTag(LiveTvGuideKeys.MORE),
                    contentAlignment = Alignment.BottomCenter,
                ) {
                    SlouchcatIconImage(SlouchcatIcon.Down, contentDescription = null, Modifier.testTag(LiveTvGuideKeys.MORE_ARROW), size = 18.dp, tint = c.tx2)
                }
            }
        }
        if (row != null) GuideButtons(row, cell, ui.now, events, recordings)
    }
}

/**
 * «Diesen Sender schauen» first (E-M1), beside it «Aufnehmen», or «Aufnahme öffnen» where one is
 * there already; below each other where half the width is too narrow for the words. The place of the
 * second one is kept when it has nothing to say, so the first never moves.
 */
@Composable
private fun GuideButtons(row: LiveGuideRow, cell: LiveGuideCell?, now: Instant, events: LiveTvGuideEvents, recordings: LiveTvRecordings?) {
    val watch = @Composable { place: Modifier ->
        SlouchcatButton(
            stringResource(R.string.liveTv_watchChannel),
            onClick = { events.onWatch(row.channel.id) },
            kind = ButtonKind.Accent,
            leadingIcon = SlouchcatIcon.Play,
            modifier = place.testTag(LiveTvGuideKeys.WATCH),
        )
    }
    val pages = recordings?.onAll
    val shown = if (recordings != null && cell != null) guideRecordingActions(cell, now, pages != null) else emptyList()
    val record = @Composable { place: Modifier ->
        val programme = cell?.programme
        val mark = programme?.recording
        Box(place, propagateMinConstraints = true) {
            SlouchcatButton(
                stringResource(R.string.liveTv_recordings_choice_record),
                // Without a programme (no data, a gap) always from now (W-C of the review of 7b).
                onClick = { recordings?.onRecordProgramme(row.channel, programme, programme == null || cell.holds(now)) },
                kind = ButtonKind.Secondary,
                leadingIcon = SlouchcatIcon.Record,
                enabled = GuideAction.Record in shown,
                modifier = Modifier.guideSlot(GuideAction.Record in shown, LiveTvGuideKeys.RECORD),
            )
            if (pages != null) {
                SlouchcatButton(
                    stringResource(R.string.liveTv_recordings_choice_open),
                    onClick = {
                        val details = recordings.onOpenMark
                        when {
                            mark == null -> Unit
                            details != null -> details(mark.id)
                            else -> pages(if (mark.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording) RecordingsTab.Running else RecordingsTab.Upcoming)
                        }
                    },
                    kind = ButtonKind.Secondary,
                    enabled = GuideAction.Open in shown,
                    modifier = Modifier.guideSlot(GuideAction.Open in shown, LiveTvGuideKeys.OPEN_RECORDING),
                )
            }
        }
    }
    val scale = LocalDensity.current.fontScale
    BoxWithConstraints(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(top = 4.dp, bottom = 8.dp)) {
        when {
            recordings == null -> watch(Modifier)
            (maxWidth - 8.dp) / 2 < LEAST_BUTTON * scale -> Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                watch(Modifier.fillMaxWidth())
                record(Modifier.fillMaxWidth())
            }
            else -> Row(Modifier.widthIn(max = BUTTONS_MOST).height(IntrinsicSize.Max), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                // A little more for the longer words: two lines instead of three on a phone 360 dp wide.
                watch(Modifier.weight(1.13f).fillMaxHeight())
                record(Modifier.weight(1f).fillMaxHeight())
            }
        }
    }
}

/** One of the buttons that share a place: not [shown], it only keeps its size, for no eye, finger or screen reader. */
private fun Modifier.guideSlot(shown: Boolean, tag: String): Modifier =
    if (shown) {
        testTag(tag)
    } else {
        layout { measurable, constraints ->
            val size = measurable.measure(constraints)
            layout(size.width, size.height) {}
        }.clearAndSetSemantics {}
    }

/**
 * The actions of a recording in the text that scrolls, in the order of the web's choice (W2 of the
 * design review of 7b): «Aufnahme absagen» or «Aufnahme beenden» as a danger (only with `canEdit` of
 * the mark), then «Serienregel öffnen» for a programme a series rule covers, with or without a mark
 * of its own.
 */
@Composable
private fun GuideRecordingActions(row: LiveGuideRow, cell: LiveGuideCell, now: Instant, recordings: LiveTvRecordings) {
    val programme = cell.programme
    val mark = programme?.recording
    val title = programme?.title ?: row.channel.name
    val open = recordings.onAll
    val shown = guideRecordingActions(cell, now, open != null)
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

/** The actions that fit [cell]; [pages]: the page «Aufnahmen» is there. */
internal fun guideRecordingActions(cell: LiveGuideCell, now: Instant, pages: Boolean): List<GuideAction> {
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
private fun GuideRecordingNote(cell: LiveGuideCell, now: Instant) {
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
internal fun markText(mark: GuideMark): String = stringResource(
    when (mark) {
        GuideMark.Planned -> R.string.liveTv_recordings_mark_planned
        GuideMark.Running -> R.string.liveTv_recordings_mark_running
        GuideMark.Series -> R.string.liveTv_recordings_mark_series
    },
)

@Composable
internal fun markColor(mark: GuideMark): Color {
    val c = SlouchcatTheme.colors
    return when (mark) {
        GuideMark.Planned -> c.warn
        GuideMark.Running -> c.danger
        GuideMark.Series -> c.tx2
    }
}

/** The dot of a mark: round, «Serie» a diamond like the web, so the marks differ in shape too. */
@Composable
internal fun MarkDot(mark: GuideMark, modifier: Modifier = Modifier) {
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
internal fun MarkLabel(mark: GuideMark, style: TextStyle, modifier: Modifier = Modifier, wordModifier: Modifier = Modifier) {
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(MARK_WORD_GAP), verticalAlignment = Alignment.CenterVertically) {
        MarkDot(mark)
        Text(markText(mark), style = style, color = SlouchcatTheme.colors.tx2, maxLines = 1, modifier = wordModifier)
    }
}

/** What the dots mean, and how to choose a programme (B3 of the design review of 7b). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun GuideLegend(modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val hint = stringResource(R.string.liveTv_recordings_guide_hint)
    // One announcement: what the dots are, their three words and the sentence (H-a of the review of 7b, like the TV).
    val said = (listOf(stringResource(R.string.liveTv_recordings_guide_legend)) + GuideMark.entries.map { markText(it) } + hint).joinToString(stringResource(R.string.format_separator))
    Column(
        modifier.fillMaxWidth().testTag(LiveTvGuideKeys.LEGEND).semantics(mergeDescendants = true) { contentDescription = said },
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            GuideMark.entries.forEach { MarkLabel(it, SlouchcatType.caption) }
        }
        Text(hint, style = SlouchcatType.caption, color = c.tx2)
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

/** «14:00», with the day when it is not today. */
@Composable
private fun moment(at: Instant, ui: LiveTvGuideUi, locale: Locale): String =
    listOfNotNull(LiveGuideDays.otherDay(at, ui.now, ui.zone, locale), LiveGuideTimes.time(at, ui.zone, locale)).joinToString(stringResource(R.string.format_separator))

/** «14:00 – 15:00», with the day when it is not today. */
@Composable
private fun times(cell: LiveGuideCell, ui: LiveTvGuideUi, locale: Locale): String {
    val start = cell.programme?.start?.toInstant() ?: cell.start
    val end = cell.programme?.end?.toInstant() ?: cell.end
    val text = stringResource(R.string.liveTv_times, LiveGuideTimes.time(start, ui.zone, locale), LiveGuideTimes.time(end, ui.zone, locale))
    return listOfNotNull(LiveGuideDays.otherDay(start, ui.now, ui.zone, locale), text).joinToString(stringResource(R.string.format_separator))
}

/** What a screen reader says on a cell: channel, programme, times; where it did not load ([lost]) the channel and that time. */
@Composable
internal fun cellLabel(row: LiveGuideRow, cell: LiveGuideCell, ui: LiveTvGuideUi, locale: Locale, lost: Instant? = null): String {
    val separator = stringResource(R.string.format_separator)
    val number = stringResource(R.string.liveTv_number, row.channel.number)
    val times = if (!row.noData && cell.kind != LiveGuideCellKind.Loading) times(cell, ui, locale) else null
    return listOfNotNull(number, row.channel.name, if (lost != null) moment(lost, ui, locale) else cellTitle(cell), times).joinToString(separator)
}

/** A cell narrower than this (a programme under 20 minutes) keeps its title on one line and shows no words of its marks. */
internal val NARROW = 80.dp

/** The vertical padding of a row (2 dp twice) and of a cell (4 dp twice). */
internal val CELL_INSET = 12.dp

/** The dot of a mark. */
internal val DOT = 6.dp

/** The gap after a cell, its padding at the sides, between a dot and its word, and between two marks. */
internal val CELL_END = 2.dp
internal val CELL_PADDING = 8.dp
private val MARK_WORD_GAP = 4.dp
internal val MARKS_GAP = 8.dp

/** Hochkant the description takes this share of the height, on a low screen what channel, two lines of title and the buttons need; quer this share of the width. */
private const val TOP_SHARE = 0.32f
private val TOP_LEAST = 200.dp
private val TOP_LEAST_LARGE = 300.dp
private const val TOP_MOST = 0.42f
private const val SIDE_SHARE = 0.36f

/** Below this height the legend goes into the description, so groups, days and grid stay in view together. */
private val LOW = 600.dp

/** Above this scale of the font the guide shows less at once: the legend scrolls, the day has its weekday only, words are not cut in two. */
internal const val LARGE_FONT = 1.3f

/** «Diesen Sender schauen» and «Aufnehmen» stand side by side while each has this width at a normal font, and both together never wider than that. */
private val LEAST_BUTTON = 148.dp
private val BUTTONS_MOST = 560.dp

/** A row of chips and the description fade out over this length where more follows. */
internal val FADE = 28.dp

/** The shape a cell of the guide is clipped to (A-1): the test reads it, not the layers Compose builds for a clip. */
internal val GuideCellClip = SemanticsPropertyKey<Shape>("GuideCellClip")

private var SemanticsPropertyReceiver.guideCellClip by GuideCellClip

/** Clips a cell of the guide to [shape] and names the shape in its semantics. */
internal fun Modifier.guideCellClip(shape: Shape): Modifier = clip(shape).semantics { guideCellClip = shape }
