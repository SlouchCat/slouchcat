package com.slouchcat.app.tv.livetv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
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
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.shell.besideClock
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.browse.recordings.GuideMark
import com.slouchcat.core.browse.recordings.marksOf
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.player.LiveTvZapping
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.LocalDate
import kotlin.math.ceil
import kotlinx.coroutines.delay

/** What the programme guide asks of its page. */
interface LiveTvGuideEvents {
    /** Up and Down (Channel +/−: a page). */
    fun onMove(delta: Int)

    /** Left and Right: an earlier or a later programme; [held]: the key repeats. */
    fun onStep(delta: Int, held: Boolean = false)

    /** The day bar: this day at the same time of day; `null` is «Jetzt». */
    fun onDay(day: LocalDate?)

    /** The group row: the channels of this group, at the same day and time. */
    fun onGroup(choice: LiveTvGroup)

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
    internal const val TITLE = "livetv-guide-title"

    /** The day of the left edge, above the channels. */
    const val CORNER = "livetv-guide-corner"

    /** What the marked cell says while it is not loaded. */
    internal const val WAITING = "livetv-guide-waiting"

    const val RECORDINGS = "livetv-guide-recordings"
    const val LEGEND = "livetv-guide-legend"

    /** The two rows above the grid, and their chips. */
    const val GROUPS = "livetv-guide-groups"
    const val DAYS = "livetv-guide-days"
    const val DAY_NOW = "livetv-guide-day-now"

    fun day(day: LocalDate) = "livetv-guide-day-$day"

    fun group(choice: LiveTvGroup) = "livetv-guide-" + LiveTvListKeys.group(choice)

    /** A part in view did not load: below the grid, with «Nochmals». */
    const val FAILED = "livetv-guide-failed"
    const val RETRY = "livetv-guide-retry"

    /** What a screen reader hears after a jump. */
    internal const val ANNOUNCEMENT = "livetv-guide-announcement"

    fun row(channelId: Long) = "livetv-guide-row-$channelId"

    /** The marks of a cell (concept 32): edge, dot or rhombus, the word when it fits. */
    fun marks(channelId: Long, start: Instant) = "livetv-guide-marks-$channelId-${start.epochSecond}"

    internal fun title(channelId: Long, start: Instant) = "livetv-guide-title-$channelId-${start.epochSecond}"

    fun markWord(channelId: Long, start: Instant) = "livetv-guide-mark-word-$channelId-${start.epochSecond}"
}

/**
 * The choice of a cell («Schauen» first, «Tag und Gruppe wählen» last), with and without recordings.
 * [onOpen] opens it: OK held ([held]) or the menu key on any cell; a short OK where it has more to say
 * than «Schauen»: with [recordings], and on a cell that is not loaded (T-1 and T-2 of the design
 * review of the TV's guide). [focusTick]: a menu over the guide closed, the grid takes the focus
 * back, or with [toDays] the day bar.
 */
class GuideChoices(
    val onOpen: (row: LiveGuideRow, cell: LiveGuideCell, held: Boolean) -> Unit,
    val focusTick: Int = 0,
    val toDays: Boolean = false,
    val recordings: GuideRecordings? = null,
)

/**
 * What the guide offers with recordings (concept 32, 14.4, E-M9, E-M19). [onRecordKey]: the key
 * Record on a cell; [onAll]: the button «Aufnahmen» on top, Up from the first row.
 */
class GuideRecordings(
    val onRecordKey: (LiveGuideRow, LiveGuideCell) -> Unit,
    val onAll: (() -> Unit)?,
)

/**
 * «Programmführer» (concept 31, 11.5 and 13; package 6) over the picture: rows are the channels of
 * the chosen group, columns half hours on the device's clock, a line «jetzt», on top the
 * description of the marked programme. The grid is one control that holds the focus and draws the
 * marked cell: Up and Down change the channel at the same time (Channel +/−: a page), Left and
 * Right go to the earlier and the later programme, Info as well, digits jump to the number, OK
 * watches the channel of the cell or opens its [choices], which OK held and the menu key open on any
 * cell; Back and Guide close it. The arrows never leave the guide for the
 * picture behind it, and Back always leads out. A gap says «Keine Angabe», behind the last
 * programme of a channel stands «Keine Programmdaten».
 */
@Composable
fun LiveTvGuide(
    ui: LiveTvGuideUi,
    logo: (LiveChannel) -> Any?,
    events: LiveTvGuideEvents,
    choices: GuideChoices,
    framed: Boolean = false,
    groups: List<LiveTvGroup> = emptyList(),
    group: LiveTvGroup = LiveTvGroup.All,
) {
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
            is GuideState.Ready -> Ready(ui, logo, events, choices, groups, group)
            GuideState.NoData -> GuideMessage(R.string.liveTv_noGuide, retry = false, events, choices.focusTick)
            GuideState.NotAllowed -> GuideMessage(R.string.liveTv_notAllowed, retry = false, events, choices.focusTick)
            GuideState.Failed -> GuideMessage(R.string.errors_code_unknown, retry = true, events, choices.focusTick)
        }
    }
}

/** What stands in the place of the guide. Its first button takes the focus, also when a menu over it closed ([focusTick], [GuideChoices]). */
@Composable
private fun GuideMessage(text: Int, retry: Boolean, events: LiveTvGuideEvents, focusTick: Int) {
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
    LaunchedEffect(text, focusTick) {
        withFrameNanos { }
        runCatching { first.requestFocus() }
    }
}

/**
 * From top to bottom, and so goes the focus with Up and Down: the description with «Aufnahmen» beside
 * it (E-M19), the groups of the channel list ([groups], E-M23; «Alle» alone is no choice), the days
 * (E-M25), the grid. Up leaves the grid from its first channel only, with a key pressed anew; Down
 * comes back to the same cell; from far down «Tag und Gruppe wählen» of a cell leads to the days. A row above takes the focus at its choice, and after a jump the focus
 * stays there. The line below the grid keeps its height: the legend, or where a part in view did not
 * load «Nochmals», Down from the last channel ([GuideFailure]).
 */
@Composable
private fun Ready(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents, choices: GuideChoices, groups: List<LiveTvGroup>, group: LiveTvGroup) {
    val c = SlouchcatTheme.colors
    val recordings = choices.recordings
    val focus = remember { FocusRequester() }
    val head = remember { FocusRequester() }
    val retry = remember { FocusRequester() }
    val groupBar = rememberGuideBar()
    val dayBar = rememberGuideBar()
    val withGroups = groups.size > 1
    val empty = ui.rows.isEmpty()
    var typed by remember { mutableStateOf("") }
    val toGrid: () -> Unit = { if (!empty) runCatching { focus.requestFocus() } }
    val toHead: () -> Unit = { if (recordings?.onAll != null) runCatching { head.requestFocus() } }
    Column(
        Modifier.fillMaxSize().onKeyEvent { event ->
            if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
            val held = event.nativeKeyEvent.repeatCount > 0
            val digit = DIGITS[event.key]
            when {
                digit != null -> {
                    typed = (typed + digit).takeLast(LiveTvZapping.MAX_DIGITS)
                    events.onJump(typed.toInt())
                    toGrid()
                }
                event.key == Key.ChannelUp -> events.onMove(-PAGE).also { toGrid() }
                event.key == Key.ChannelDown -> events.onMove(PAGE).also { toGrid() }
                // Held it is the press that opened the guide: it acts once.
                event.key == Key.Guide -> if (!held) events.onClose()
                else -> return@onKeyEvent false
            }
            true
        },
        verticalArrangement = Arrangement.spacedBy(TvDimens.m),
    ) {
        // The head leaves the clock's room free over the page (W-1); over the picture there is no clock.
        Row(Modifier.fillMaxWidth().besideClock(), horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            Box(Modifier.weight(1f)) {
                Description(ui, marks = recordings != null)
                Announcement(ui)
            }
            val all = recordings?.onAll
            if (all != null) {
                // The other arrows stay on it: the picture or the rail behind the guide take no focus.
                TvButton(
                    stringResource(R.string.nav_liveTvRecordings),
                    onClick = all,
                    icon = SlouchcatIcon.Record.vector,
                    small = true,
                    modifier = Modifier.testTag(LiveTvGuideKeys.RECORDINGS).focusRequester(head).onKeyEvent { event ->
                        if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                        when (event.key) {
                            Key.DirectionDown -> {
                                if (event.nativeKeyEvent.repeatCount == 0) if (withGroups) groupBar.enter() else dayBar.enter()
                                true
                            }
                            Key.DirectionUp, Key.DirectionLeft, Key.DirectionRight -> true
                            else -> false
                        }
                    },
                )
            }
        }
        if (withGroups) GuideGroups(groupBar, groups, group, events::onGroup, onUp = toHead, onDown = dayBar::enter)
        GuideDays(dayBar, ui, events::onDay, onUp = { if (withGroups) groupBar.enter() else toHead() }, onDown = toGrid)
        if (empty) {
            Text(
                stringResource(if (group == LiveTvGroup.Favorites) R.string.liveTv_noFavorites else R.string.liveTv_emptyGroup),
                style = TvType.body,
                color = c.tx2,
                modifier = Modifier.weight(1f),
            )
        } else {
            Grid(ui, logo, events, choices, focus, onUp = dayBar::enter, onDown = { if (ui.failed) runCatching { retry.requestFocus() } }, Modifier.weight(1f))
        }
        // Always there, also without recordings: «Nochmals» comes and goes without moving the grid.
        Box(Modifier.fillMaxWidth().height(TvDimens.Button.SmallHeight), contentAlignment = Alignment.CenterStart) {
            if (ui.failed) GuideFailure(retry, events::onRetry, toGrid) else if (recordings != null) Legend() else OkHint(R.string.tv_liveTv_guideHint, Modifier.testTag(LiveTvGuideKeys.LEGEND))
        }
    }
    // The last group went while the focus was on its row (N-2 of the second review), seen before the row
    // is gone: the days take the focus, as another chip of the row would ([GuideChips]).
    val gone = remember(withGroups) { !withGroups && groupBar.held != null }
    LaunchedEffect(withGroups) {
        if (!gone) return@LaunchedEffect
        groupBar.held = null
        withFrameNanos { }
        dayBar.enter()
    }
    LaunchedEffect(choices.focusTick) {
        withFrameNanos { }
        when {
            choices.toDays -> dayBar.enter()
            !empty -> runCatching { focus.requestFocus() }
            // A group without channels has no grid: the way on is another group.
            withGroups -> groupBar.enter()
            else -> dayBar.enter()
        }
    }
    LaunchedEffect(typed) {
        if (typed.isEmpty()) return@LaunchedEffect
        delay(LiveTvZapping.DIGIT_WAIT_MS)
        typed = ""
    }
}

/**
 * What a screen reader hears after a jump: «Programm von Mi 23.12.»; nothing to see. Only a change is
 * said, so every other jump ends with a space: the same day twice is heard twice, as on the phone.
 */
@Composable
private fun Announcement(ui: LiveTvGuideUi) {
    val text = ui.announced?.let { stringResource(R.string.liveTv_guideDayShown, dayName(it, ui)) }.orEmpty()
    val said = if (ui.jump % 2 == 0L) text else text.padEnd(text.length + 1)
    Box(
        Modifier.size(TvDimens.borderThin).testTag(LiveTvGuideKeys.ANNOUNCEMENT).semantics {
            liveRegion = LiveRegionMode.Polite
            contentDescription = said
        },
    )
}

/**
 * The grid as one control with the focus: Up and Down go by channel, from the first one Up leaves it
 * ([onUp]), from the last one Down ([onDown]), a held key ends there; Left and Right by programme, held down they pass nothing that is still on its way.
 * OK acts when it is let go, or once at its first repeat as OK held: a menu or a page that opened on
 * the press would get its release and choose what has the focus by then (H-1 of the code review).
 */
@Composable
private fun Grid(ui: LiveTvGuideUi, logo: (LiveChannel) -> Any?, events: LiveTvGuideEvents, choices: GuideChoices, focus: FocusRequester, onUp: () -> Unit, onDown: () -> Unit, modifier: Modifier) {
    val locale = LocalConfiguration.current.locales[0]
    var focused by remember { mutableStateOf(false) }
    val list = rememberLazyListState()
    val row = ui.focusedRow
    val cell = ui.focused
    val recordings = choices.recordings
    val label = row?.let { cellLabel(it, cell, ui, locale, marks = recordings != null) }.orEmpty()
    // OK went down here and has not acted yet.
    val ok = remember { OkDown() }
    val open: (Boolean) -> Unit = { held -> if (row != null && cell != null) choices.onOpen(row, cell, held) }
    val choice = cell != null && (recordings != null || cell.kind == LiveGuideCellKind.Loading)
    val choose: () -> Unit = {
        if (choice) open(false) else if (row != null) events.onWatch(row.channel.id)
    }
    val watch = if (choice) stringResource(R.string.liveTv_recordings_choice_label, cellTitle(cell)) else stringResource(R.string.liveTv_watchChannel)
    val earlier = stringResource(R.string.liveTv_guideEarlier)
    val later = stringResource(R.string.liveTv_guideLater)
    val close = stringResource(R.string.liveTv_guideClose)
    val menu = stringResource(R.string.tv_liveTv_menu, row?.channel?.name.orEmpty())
    Box(
        modifier.fillMaxWidth()
            .testTag(LiveTvGuideKeys.GRID)
            .focusRequester(focus)
            .onFocusChanged {
                focused = it.isFocused
                if (!it.isFocused) ok.down = false
            }
            .onKeyEvent { event ->
                val held = event.nativeKeyEvent.repeatCount > 0
                if (event.key in OK_KEYS) {
                    val was = ok.down
                    ok.down = event.type == KeyEventType.KeyDown && !held
                    if (was && event.type == KeyEventType.KeyUp) choose() else if (was && held) open(true)
                    return@onKeyEvent true
                }
                if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                when {
                    event.key == Key.DirectionUp && ui.row == 0 -> if (!held) onUp()
                    event.key == Key.DirectionUp -> events.onMove(-1)
                    event.key == Key.DirectionDown && ui.row == ui.rows.lastIndex -> if (!held) onDown()
                    event.key == Key.DirectionDown -> events.onMove(1)
                    event.key == Key.DirectionLeft -> events.onStep(-1, held)
                    event.key == Key.DirectionRight || event.key == Key.Info -> events.onStep(1, held)
                    event.key == Key.Menu -> if (!held) open(false)
                    event.key == Key.MediaRecord && recordings != null -> if (!held && row != null && cell != null) recordings.onRecordKey(row, cell)
                    else -> return@onKeyEvent false
                }
                // Every arrow stays in the guide: the picture behind it is not a place for the focus.
                true
            }
            .focusable()
            .semantics {
                contentDescription = label
                onClick(label = watch) {
                    choose()
                    true
                }
                onLongClick(label = menu) {
                    open(false)
                    true
                }
                customActions = listOf(
                    CustomAccessibilityAction(earlier) { events.onStep(-1).let { true } },
                    CustomAccessibilityAction(later) { events.onStep(1).let { true } },
                    CustomAccessibilityAction(close) { events.onClose().let { true } },
                )
            },
    ) { GuideCells(ui, logo, focused, marks = recordings != null, list) }
}

/**
 * On top: the title of the marked programme, below it channel, times, with [marks] the words of its
 * marks (a narrow cell shows only their shapes; T-6 of the design review) and subtitle, then two lines
 * of its description. Every line is always there, so nothing below moves from programme to programme.
 */
@Composable
private fun Description(ui: LiveTvGuideUi, marks: Boolean) {
    val c = SlouchcatTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val separator = stringResource(R.string.format_separator)
    val row = ui.focusedRow
    val cell = ui.focused
    val programme = cell?.programme
    Column(Modifier.fillMaxWidth().testTag(LiveTvGuideKeys.DESCRIPTION), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        // Where nothing is on its way the time instead of «Wird geladen …».
        val title = when {
            row == null -> ""
            ui.lostHere -> moment(ui.time, ui, locale)
            else -> cellTitle(cell)
        }
        Text(title, style = TvType.h2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.lines(TvType.h2, 1, below = TvDimens.borderFocus).testTag(LiveTvGuideKeys.TITLE).semantics { heading() })
        val channel = row?.let { stringResource(R.string.liveTv_number, it.channel.number) + separator + it.channel.name }
        val words = if (marks) marksOf(programme).map { markName(it) } else emptyList()
        val line = (listOfNotNull(channel, cell?.let { times(it, ui, locale) }) + words + listOfNotNull(programme?.subtitle?.takeIf { it.isNotBlank() })).joinToString(separator)
        Text(line, style = TvType.body, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.lines(TvType.body, 1))
        Text(programme?.description.orEmpty(), style = TvType.body, color = c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.lines(TvType.body, 2))
    }
}

/**
 * As high as [count] lines of [style], whatever the text: a line of another script may be a little
 * higher. A line is as high in proportion to its letters at a large font as at the normal one, also
 * where the device enlarges great letters less than small ones. [below]: more room for what hangs
 * below the letters where the lines are set tight (T-4 of the design review).
 */
@Composable
private fun Modifier.lines(style: TextStyle, count: Int, below: Dp = 0.dp): Modifier =
    height(below + with(LocalDensity.current) { (ceil(style.fontSize.toPx() * (style.lineHeight.value / style.fontSize.value)) * count).toDp() })

/**
 * A part in view did not load. «Nochmals» asks for that part only; it goes away with it, so the
 * focus moves back into the grid first ([toGrid]), as with Up.
 */
@Composable
private fun GuideFailure(retry: FocusRequester, onRetry: () -> Unit, toGrid: () -> Unit) {
    val c = SlouchcatTheme.colors
    Row(
        Modifier.testTag(LiveTvGuideKeys.FAILED),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(TvDimens.l),
    ) {
        TvIcon(SlouchcatIcon.Alert, TvDimens.Button.Icon, tint = c.warn)
        Text(stringResource(R.string.errors_code_unknown), style = TvType.body, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false).semantics { liveRegion = LiveRegionMode.Polite })
        TvButton(
            stringResource(R.string.liveTv_retry),
            onClick = {
                toGrid()
                onRetry()
            },
            icon = SlouchcatIcon.Refresh.vector,
            small = true,
            modifier = Modifier.testTag(LiveTvGuideKeys.RETRY).focusRequester(retry).onKeyEvent { event ->
                if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                when (event.key) {
                    Key.DirectionUp -> {
                        if (event.nativeKeyEvent.repeatCount == 0) toGrid()
                        true
                    }
                    Key.DirectionDown, Key.DirectionLeft, Key.DirectionRight -> true
                    else -> false
                }
            },
        )
    }
}

/** What OK does in the grid, short and held: the way to the days and groups from far down (T-7 of the design review). */
@Composable
private fun OkHint(text: Int, modifier: Modifier = Modifier) =
    Text(stringResource(text), style = TvType.small, color = SlouchcatTheme.colors.tx3, modifier = modifier, maxLines = 1, overflow = TextOverflow.Ellipsis)

/**
 * The legend under the grid: the three marks with their words (TalkBack says them), and what OK does.
 * Where a large font leaves no room for all of it, the heading goes: the marks and the hint speak for themselves.
 */
@Composable
private fun Legend() {
    val c = SlouchcatTheme.colors
    val legend = stringResource(R.string.liveTv_recordings_guide_legend)
    val marks = listOf(GuideMark.Running, GuideMark.Planned, GuideMark.Series).map { it to markWord(it) }
    val hint = stringResource(R.string.tv_liveTv_guideHintRecord)
    val separator = stringResource(R.string.format_separator)
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val needed = remember(legend, marks, hint, density) {
        val texts = (marks.map { it.second } + legend + hint).sumOf { measurer.measure(it, TvType.small, maxLines = 1).size.width }
        with(density) { texts.toDp() } + (MARK_SIZE + TvDimens.xs) * marks.size + TvDimens.l * (marks.size + 1)
    }
    BoxWithConstraints(
        Modifier.fillMaxWidth().testTag(LiveTvGuideKeys.LEGEND).clearAndSetSemantics { contentDescription = (listOf(legend) + marks.map { it.second } + hint).joinToString(separator) },
    ) {
        val heading = needed <= maxWidth
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            if (heading) Text(legend, style = TvType.small, color = c.tx2, maxLines = 1)
            for ((mark, word) in marks) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                    MarkShape(mark, if (mark == GuideMark.Running) c.accent else if (mark == GuideMark.Series) c.tx else c.warn)
                    Text(word, style = TvType.small, color = c.tx, maxLines = 1)
                }
            }
            OkHint(R.string.tv_liveTv_guideHintRecord, Modifier.weight(1f))
        }
    }
}

/** Channel +/− in the guide: this many rows. */
private const val PAGE = 6

/** Whether OK is down in the grid. */
private class OkDown {
    var down = false
}

private val OK_KEYS = setOf(Key.DirectionCenter, Key.Enter, Key.NumPadEnter)
