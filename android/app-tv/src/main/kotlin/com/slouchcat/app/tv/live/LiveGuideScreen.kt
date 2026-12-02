package com.slouchcat.app.tv.live

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import com.slouchcat.core.browse.live.progressAt
import com.slouchcat.core.design.SlouchcatTokens
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.LocalContentColor
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.ControlChip
import com.slouchcat.app.tv.browse.EmptyState
import com.slouchcat.app.tv.browse.IconAction
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.common.LoadableContent
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.OnRemoteKey
import com.slouchcat.app.tv.ui.OnRecordKey
import com.slouchcat.app.tv.ui.RemoteKey
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvRemoteKeys
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.browse.live.LiveChannelStatus
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.ProgrammeTime
import com.slouchcat.core.browse.live.blocked
import com.slouchcat.core.browse.live.blocks
import com.slouchcat.core.browse.live.status
import com.slouchcat.core.browse.live.statusAt
import com.slouchcat.core.browse.live.timeAt
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import kotlinx.coroutines.launch
import okhttp3.HttpUrl
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId

/* LS-04 «Programmzeitschrift» of the TV app (concept 28 `14` 4.3, 4.4, 4.9; mockup `tv/js/pages-2.js`). */

/** What LS-04 can be asked to do. */
interface LiveGuideEvents {
    fun onTab(tab: LiveTab)
    fun onShift(minutes: Int)
    fun onNow()
    fun onDay(day: LocalDate)
    fun onTime(time: LocalTime)
    fun onList(list: LiveZapList)
    fun onNearEnd()

    /** OK on the channel column or Play on a running programme: switch on, through the list of the guide. */
    fun onWatch(channel: LiveChannel)

    /** OK on a gap («Keine Programmdaten»): the programme of the channel (LS-15). */
    fun onChannelProgramme(channel: LiveChannel)
    fun onSearch()
    fun onRetry()

    /** The focus rests on the programme [ref] (`null`: a gap or a channel): its description for the preview. */
    fun onPreview(ref: String?) = Unit
}

/** A piece of a row in the window: a programme, or a gap without programme data. */
private data class Segment(val key: String, val from: Long, val to: Long, val programme: LiveProgrammeBrief?)

/** The pieces of [row] between [from] and [to], gaps filled in as pieces of their own (nothing invented). */
private fun segments(row: LiveGuideRow, from: Long, to: Long): List<Segment> {
    val out = mutableListOf<Segment>()
    var cursor = from
    for (p in row.programmes.sortedBy { it.start }) {
        val a = maxOf(p.start, from)
        val b = minOf(p.stop ?: to, to)
        if (b <= cursor) continue
        // A gap under two minutes (a source that rounds) is no piece of its own: no sliver to focus.
        if (a - cursor >= MIN_GAP_MS) out += Segment("gap-$cursor", cursor, a, null)
        out += Segment(p.ref, maxOf(a, cursor), b, p)
        cursor = b
        if (cursor >= to) break
    }
    if (to - cursor >= MIN_GAP_MS || out.isEmpty()) out += Segment("gap-$cursor", cursor, to, null)
    return out
}

/** The focus key of a piece of a row, and of the channel cell. */
private fun cellKey(channelId: Long, segment: String) = "g-$channelId-$segment"
private fun channelKey(channelId: Long) = "gc-$channelId"

/** The menus of the tool row. */
private enum class GuideMenu { Day, Time, OtherTime, Group }

/** Where the focus goes once the window moved: the piece of [channelId] at [at]. */
private data class Pending(val channelId: Long, val at: Long)

/**
 * LS-04 on the TV (`14` 4.3): above, the preview of the focused programme (text only; no running
 * picture, no picture in picture); the tool row «Heute ▾», «ab 20:00 ▾», «Alle Sender ▾», «− 2 Std.»,
 * «+ 2 Std.», «Jetzt», «Suche»; the grid: the channels in rows, 2½ hours wide, the line «jetzt», the
 * focus from programme to programme. → at the right edge moves the window by 30 minutes, ← at the
 * left edge back; the spool keys move 2 hours; Kanal +/− one page of seven rows; digits jump to the
 * channel with that number; Play on a running programme switches on; INFO and OK on a programme open its
 * details as a side menu ([details]), on the channel column switches on, on a gap opens the
 * programme of the channel. Back from the grid goes to the tab row, then leaves the page.
 *
 * [overlay]: the same grid over the running picture of the player (`14` 4.9): no tabs, no tool row
 * besides day and time, the start focus on [current]; OK on a running programme switches the
 * channel ([LiveGuideEvents.onWatch]), also where it waits for its confirmation (`14` 4.9; there
 * the cell looks like one to come, so its label and the hint say it), on a future one opens the
 * details; Back or GUIDE closes it ([onClose]).
 */
@Composable
fun LiveGuideScreen(
    ui: LiveGuideUi,
    server: HttpUrl?,
    events: LiveGuideEvents,
    details: @Composable (ref: String, onClose: () -> Unit) -> Unit,
    modifier: Modifier = Modifier,
    remoteKeys: TvRemoteKeys? = null,
    overlay: Boolean = false,
    current: Long? = null,
    onClose: () -> Unit = {},
    now: Long = rememberNow(),
    /**
     * Stage 5, only with the right «Aufnahmen» (else `null`): the key RECORD on a programme that runs
     * or is to come opens LD-01 for it (`14` 4.13); on a past one [onRecordPast] says why not.
     */
    onRecord: ((LiveProgrammeBrief, LiveChannel) -> Unit)? = null,
    onRecordPast: () -> Unit = {},
    /** The dialogs of the page over it (LD-01); [restore] gives the focus back to the cell. */
    dialogs: @Composable (restore: () -> Unit) -> Unit = {},
) {
    val c = SlouchcatTheme.colors
    val focus = rememberFocusMemory()
    val list = rememberLazyListState()
    val scope = rememberCoroutineScope()
    var menu by rememberSaveable { mutableStateOf<GuideMenu?>(null) }
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    var focused by remember { mutableStateOf<Pair<Long, String>?>(null) }
    var pending by remember { mutableStateOf<Pending?>(null) }
    var inGrid by remember { mutableStateOf(false) }
    val rows = ui.loaded
    val segmentsOf = remember(ui.from, ui.to, rows) { rows.associate { it.channel.id to segments(it, ui.from, ui.to) } }

    /** OK on [segment] switches to its channel: over the picture on a gap and on what is on now. */
    fun switches(segment: Segment): Boolean =
        overlay && (segment.programme == null || segment.programme.timeAt(now) == ProgrammeTime.Running)

    /** The anchor of the focus: the start of the focused piece (at least the window's start). */
    fun anchor(): Long {
        val (channel, key) = focused ?: return now.coerceIn(ui.from, ui.to - 1)
        return segmentsOf[channel]?.firstOrNull { it.key == key }?.from ?: ui.from
    }

    fun focusAt(channelId: Long, at: Long) {
        val index = rows.indexOfFirst { it.channel.id == channelId }
        if (index < 0) return
        val segment = segmentsOf[channelId].orEmpty().let { s -> s.firstOrNull { at >= it.from && at < it.to } ?: s.lastOrNull() } ?: return
        scope.launch {
            val visible = list.layoutInfo.visibleItemsInfo.map { it.index }
            // The row in the middle of the rows shown, so one sees what comes (`14` 4.3).
            if (index !in visible) list.scrollToItem((index - visible.size / 2).coerceAtLeast(0))
            // The row is composed a frame after the scroll; the focus memory takes it from there.
            androidx.compose.runtime.withFrameNanos { }
            focus.focus(cellKey(channelId, segment.key))
        }
    }

    fun shift(minutes: Int) {
        val channel = focused?.first ?: rows.firstOrNull()?.channel?.id
        if (channel != null && inGrid) pending = Pending(channel, (anchor() + minutes * MINUTE).coerceAtLeast(ui.from + minutes * MINUTE))
        events.onShift(minutes)
    }

    // The window moved: the focus to the piece at its anchor.
    LaunchedEffect(ui.from, rows) {
        val target = pending ?: return@LaunchedEffect
        if (target.at < ui.from || target.at >= ui.to) return@LaunchedEffect
        pending = null
        focusAt(target.channelId, target.at)
    }

    val numbers = rememberNumberInput({ rows.map { it.channel } }) { channel -> focusAt(channel.id, anchor()) }
    if (remoteKeys != null) {
        OnRemoteKey(remoteKeys) { key ->
            when (key) {
                RemoteKey.FastForward -> shift(SPOOL_MINUTES)
                RemoteKey.Rewind -> shift(-SPOOL_MINUTES)
                RemoteKey.PlayPause, RemoteKey.Play -> {
                    val (channel, key2) = focused ?: return@OnRemoteKey
                    val row = rows.firstOrNull { it.channel.id == channel } ?: return@OnRemoteKey
                    val p = segmentsOf[channel]?.firstOrNull { it.key == key2 }?.programme
                    // Play on a running programme or a channel without data switches on; a future one waits.
                    if (p == null || p.timeAt(now) == ProgrammeTime.Running) events.onWatch(row.channel)
                }
                else -> Unit
            }
        }
    }
    // RECORD on a programme that runs or is to come: LD-01 at once (`14` 4.13); a past one says why not, a gap has none.
    if (remoteKeys != null) {
        OnRecordKey(remoteKeys, enabled = onRecord != null && open == null && menu == null) {
            val (channel, key) = focused ?: return@OnRecordKey
            val programme = segmentsOf[channel]?.firstOrNull { it.key == key }?.programme ?: return@OnRecordKey
            val row = rows.firstOrNull { it.channel.id == channel } ?: return@OnRecordKey
            if (programme.timeAt(now) == ProgrammeTime.Past) onRecordPast() else onRecord?.invoke(programme, row.channel)
        }
    }
    // Back from the grid: first to the tab row (the page), the overlay closes.
    BackHandler(enabled = overlay || (inGrid && open == null && menu == null)) {
        if (overlay) onClose() else focus.focus(LiveKeys.TAB_GUIDE)
    }

    fun gridKey(event: KeyEvent): Boolean {
        if (event.type != KeyEventType.KeyDown) return false
        digitOf(event)?.let {
            numbers.digit(it)
            return true
        }
        when (event.key) {
            Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> if (numbers.active) {
                numbers.commit()
                return true
            }
            Key.Guide -> if (overlay) {
                onClose()
                return true
            }
            // INFO (`14` 4.13): the details of the focused programme; a gap has none.
            Key.Info -> {
                val (channel, key) = focused ?: return false
                val programme = segmentsOf[channel]?.firstOrNull { it.key == key }?.programme ?: return true
                open = programme.ref
                return true
            }
            Key.ChannelDown, Key.ChannelUp, Key.PageDown, Key.PageUp -> {
                val current2 = focused?.first ?: return false
                val index = rows.indexOfFirst { it.channel.id == current2 }
                val by = if (event.key == Key.ChannelDown || event.key == Key.PageDown) PAGE_ROWS else -PAGE_ROWS
                val target = rows.getOrNull((index + by).coerceIn(0, rows.size - 1)) ?: return true
                focusAt(target.channel.id, anchor())
                return true
            }
            else -> Unit
        }
        return false
    }

    Box(modifier.fillMaxSize().background(if (overlay) c.scrim else Color.Transparent)) {
        Column(
            Modifier
                .fillMaxSize()
                .padding(top = TvDimens.safeY)
                .onPreviewKeyEvent(::gridKey),
        ) {
            // The tab row without the title: the grid needs the height (`14` 4.3: seven rows).
            if (!overlay) LiveTabs(LiveTab.Guide, focus, events::onTab, guide = true)
            Preview(rows, segmentsOf, focused, now, if (ui.previewRef == null) "" else ui.previewText, Modifier.padding(start = if (overlay) TvDimens.safeX else LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.m))
            Tools(ui, overlay, focus, events, onMenu = { menu = it }, onShift = ::shift, onNow = {
                pending = focused?.let { Pending(it.first, now) }
                events.onNow()
            })
            if (ui.rebuilding) TvNote(stringResource(R.string.live_epg_rebuilding), small = true, modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.s))
            val stale = rows.filter { it.epgStale == true }.mapNotNull { it.epgAsOf }.minOrNull()
            if (stale != null) TvNote(stringResource(R.string.live_epg_stale, dayText(stale) + " " + clockText(stale)), small = true, modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.s))
            when (val state = ui.rows) {
                is Loadable.Ready -> Grid(
                    ui = ui,
                    rows = rows,
                    segmentsOf = segmentsOf,
                    server = server,
                    now = now,
                    focus = focus,
                    list = list,
                    current = current,
                    switches = ::switches,
                    modifier = Modifier
                        .weight(1f)
                        .padding(start = if (overlay) TvDimens.safeX else LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.m, bottom = TvDimens.safeY)
                        .onFocusChanged { inGrid = it.hasFocus },
                    onFocused = { channel, key, index ->
                        focused = channel to key
                        events.onPreview(segmentsOf[channel]?.firstOrNull { it.key == key }?.programme?.ref)
                        if (index >= rows.size - NEAR_END) events.onNearEnd()
                    },
                    onEdge = { channelId, right ->
                        val segment = segmentsOf[channelId].orEmpty().let { if (right) it.lastOrNull() else it.firstOrNull() }
                        if (right) {
                            pending = Pending(channelId, segment?.to ?: ui.to)
                            events.onShift(EDGE_MINUTES)
                        } else {
                            pending = Pending(channelId, ui.from - 1)
                            events.onShift(-EDGE_MINUTES)
                        }
                    },
                    onChannel = events::onWatch,
                    onSegment = { row, segment ->
                        val p = segment.programme
                        when {
                            switches(segment) -> events.onWatch(row.channel)
                            p == null -> events.onChannelProgramme(row.channel)
                            else -> open = p.ref
                        }
                    },
                )
                Loadable.Empty -> EmptyState(
                    SlouchcatIcon.Grid.vector,
                    stringResource(R.string.live_guide_noChannels_title),
                    stringResource(R.string.live_guide_noChannels_body),
                    modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
                )
                else -> LoadableContent(
                    state,
                    onRetry = events::onRetry,
                    modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l),
                    retryModifier = Modifier.focusKey(focus, LiveKeys.RETRY),
                ) {}
            }
            if (overlay) {
                val (id, key) = focused ?: (null to "")
                val switching = key.isEmpty() || segmentsOf[id]?.firstOrNull { it.key == key }?.let(::switches) == true
                OverlayHint(rows.firstOrNull { it.channel.id == id }?.channel?.takeIf { inGrid && switching && it.blocked })
            }
        }
        NumberBox(numbers, rows.map { it.channel }, server, Modifier.align(Alignment.TopEnd).padding(top = TvDimens.safeY, end = TvDimens.safeX).testTag(LiveKeys.NUMBER))
    }
    val startRow = rows.firstOrNull { it.channel.id == current } ?: rows.firstOrNull()
    val startKey = startRow?.let { row ->
        val s = segmentsOf[row.channel.id].orEmpty()
        (s.firstOrNull { now >= it.from && now < it.to } ?: s.firstOrNull())?.let { cellKey(row.channel.id, it.key) }
    }
    LaunchedEffect(startRow?.channel?.id) {
        val index = rows.indexOf(startRow)
        if (index > LEAD_ROWS) list.scrollToItem(index - LEAD_ROWS)
    }
    focus.StartFocus(
        when {
            startKey != null -> startKey
            ui.rows is Loadable.Failed -> LiveKeys.RETRY
            ui.rows is Loadable.Loading -> LiveKeys.WAIT
            else -> if (overlay) GuideKeys.DAY else LiveKeys.TAB_GUIDE
        },
        ui.rows::class,
    )
    when (menu) {
        GuideMenu.Day -> DayMenu(ui, onPick = { day ->
            menu = null
            events.onDay(day)
            focus.restore()
        }, onDismiss = { menu = null; focus.restore() })
        GuideMenu.Time -> TimeMenu(onPick = { time ->
            menu = null
            if (time == null) events.onNow() else events.onTime(time)
            focus.restore()
        }, onOther = { menu = GuideMenu.OtherTime }, onDismiss = { menu = null; focus.restore() })
        GuideMenu.OtherTime -> HalfHourMenu(ui, onPick = { time ->
            menu = null
            events.onTime(time)
            focus.restore()
        }, onDismiss = { menu = GuideMenu.Time })
        GuideMenu.Group -> GroupMenu(ui, onPick = { picked ->
            menu = null
            events.onList(picked)
            focus.restore()
        }, onDismiss = { menu = null; focus.restore() })
        null -> Unit
    }
    open?.let { ref ->
        details(ref) {
            open = null
            focus.restore()
        }
    }
    dialogs { focus.restore() }
}

/**
 * The preview of the focused piece (`tvg-pv`, `14` 4.3): title «episode» with the clock on the right,
 * channel · time · state, two lines of description (read once the focus rests; `null` while it is
 * read); a gap says «Keine Programmdaten». The status of the channel comes first, where a long line
 * is not cut; without a description the one of a missing confirmation says who can change it. Its
 * height stays the same, so the grid does not jump.
 */
@Composable
private fun Preview(rows: List<LiveGuideRow>, segmentsOf: Map<Long, List<Segment>>, focused: Pair<Long, String>?, now: Long, description: String?, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val row = rows.firstOrNull { it.channel.id == focused?.first } ?: rows.firstOrNull()
    val segment = row?.let { r -> segmentsOf[r.channel.id].orEmpty().let { s -> s.firstOrNull { it.key == focused?.second } ?: s.firstOrNull { now >= it.from && now < it.to } } }
    val p = segment?.programme
    Column(
        modifier.fillMaxWidth().semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        verticalArrangement = Arrangement.spacedBy(TvDimens.xs / 2),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            val title = when {
                row == null -> ""
                p == null -> row.channel.name
                else -> listOfNotNull(p.title, p.subtitle).joinToString(stringResource(R.string.format_separator))
            }
            Text(title, style = TvType.h2, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            // The clock of the guide (`tvg-pv-h span`).
            Text(clockText(now), style = TvType.large, color = c.tx3, maxLines = 1)
        }
        val time = p?.timeAt(now)
        // A gap counts as what is to come: only a status that blocks says something there.
        val status = row?.channel?.statusAt(time ?: ProgrammeTime.Future)
        val blocked = status?.blocks == true
        val meta = when {
            row == null -> ""
            // A channel without its confirmation or with its source off does not run: neither «läuft»
            // nor «Sender läuft trotzdem».
            p == null -> listOfNotNull(
                status?.let { statusShort(it) },
                stringResource(if (blocked) R.string.live_epg_none else R.string.live_epg_noneButPlays),
            ).joinToString(stringResource(R.string.format_separator))
            else -> listOfNotNull(
                status?.let { statusShort(it) },
                row.channel.name,
                programmeRange(p),
                programmeState(p, now).takeUnless { blocked && time == ProgrammeTime.Running },
            ).joinToString(stringResource(R.string.format_separator))
        }
        Text(meta, style = TvType.body, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
        val text = if (status != null && blocked && (p == null || description?.isEmpty() == true)) statusText(status) else description.orEmpty()
        Text(text, style = TvType.small, color = c.tx3, minLines = PREVIEW_LINES, maxLines = PREVIEW_LINES, overflow = TextOverflow.Ellipsis)
    }
}

/**
 * What OK does over the picture. On a channel that waits for its confirmation or whose source is off ([locked]) nothing
 * shows what is on now, so where OK switches to it the hint says that alone («OK schaltet SRF 1 ein
 * · Zurück oder Guide schliesst», as the web's `ProgrammeOverlay`); else the general one.
 */
@Composable
private fun OverlayHint(locked: LiveChannel?) {
    val c = SlouchcatTheme.colors
    Text(
        if (locked == null) stringResource(R.string.live_tv_guideOverlayHint) else stringResource(R.string.live_tv_guideOverlaySwitchHint, locked.name),
        style = TvType.small,
        color = c.tx2,
        modifier = Modifier.padding(start = TvDimens.safeX, bottom = TvDimens.safeY),
    )
}

/** The tool row (`tvg-tools`): day, time, group, ± 2 hours, «Jetzt», «Suche» (not in the overlay). */
@Composable
private fun Tools(ui: LiveGuideUi, overlay: Boolean, focus: FocusMemory, events: LiveGuideEvents, onMenu: (GuideMenu) -> Unit, onShift: (Int) -> Unit, onNow: () -> Unit) {
    FlowRow(
        Modifier.padding(start = if (overlay) TvDimens.safeX else LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.m),
        horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
        verticalArrangement = Arrangement.spacedBy(TvDimens.m),
    ) {
        ControlChip(dayText(ui.from), SlouchcatIcon.Grid.vector, onClick = { onMenu(GuideMenu.Day) }, menu = true, modifier = Modifier.focusKey(focus, GuideKeys.DAY).testTag(GuideKeys.DAY))
        ControlChip(stringResource(R.string.live_epg_from, clockText(ui.from)), SlouchcatIcon.Clock.vector, onClick = { onMenu(GuideMenu.Time) }, menu = true, modifier = Modifier.focusKey(focus, GuideKeys.TIME).testTag(GuideKeys.TIME))
        if (!overlay) {
            ControlChip(zapListName(ui.list), SlouchcatIcon.List.vector, onClick = { onMenu(GuideMenu.Group) }, menu = true, on = ui.list != LiveZapList.All, modifier = Modifier.focusKey(focus, GuideKeys.GROUP).testTag(GuideKeys.GROUP))
        }
        // «− 2 Std.» and «+ 2 Std.» as labelled chips (`14` 4.3); the screen reader says «2 Stunden zurück».
        val earlier = stringResource(R.string.live_guide_earlierLabel)
        val later = stringResource(R.string.live_guide_laterLabel)
        TvButton(stringResource(R.string.live_guide_earlier), onClick = { onShift(-SPOOL_MINUTES) }, kind = TvButtonKind.Ghost, small = true, modifier = Modifier.align(Alignment.CenterVertically).focusKey(focus, GuideKeys.EARLIER).testTag(GuideKeys.EARLIER).semantics { contentDescription = earlier })
        TvButton(stringResource(R.string.live_guide_later), onClick = { onShift(SPOOL_MINUTES) }, kind = TvButtonKind.Ghost, small = true, modifier = Modifier.align(Alignment.CenterVertically).focusKey(focus, GuideKeys.LATER).testTag(GuideKeys.LATER).semantics { contentDescription = later })
        ControlChip(stringResource(R.string.live_guide_jumpNow), SlouchcatIcon.Tv.vector, onClick = onNow, modifier = Modifier.focusKey(focus, GuideKeys.NOW).testTag(GuideKeys.NOW))
        if (!overlay) {
            IconAction(SlouchcatIcon.Search.vector, stringResource(R.string.live_guide_searchProgram), onClick = events::onSearch, modifier = Modifier.focusKey(focus, GuideKeys.SEARCH).testTag(GuideKeys.SEARCH))
        }
    }
}

/**
 * The grid: the time axis with the mark of now, then one row per channel with its pieces. Seven rows
 * fill the height (`14` 4.3); the corner counts the rows shown in full.
 */
@Composable
private fun Grid(
    ui: LiveGuideUi,
    rows: List<LiveGuideRow>,
    segmentsOf: Map<Long, List<Segment>>,
    server: HttpUrl?,
    now: Long,
    focus: FocusMemory,
    list: LazyListState,
    current: Long?,
    switches: (Segment) -> Boolean,
    modifier: Modifier,
    onFocused: (channelId: Long, key: String, index: Int) -> Unit,
    onEdge: (channelId: Long, right: Boolean) -> Unit,
    onChannel: (LiveChannel) -> Unit,
    onSegment: (LiveGuideRow, Segment) -> Unit,
) {
    val c = SlouchcatTheme.colors
    val density = LocalDensity.current
    BoxWithConstraints(modifier.fillMaxWidth()) {
        val channelWidth = TvDimens.Settings.Pane * CHANNEL_SHARE
        val cells = maxWidth - channelWidth - TvDimens.s
        val span = (ui.to - ui.from).coerceAtLeast(1)
        fun x(t: Long): Dp = cells * ((t - ui.from).toFloat() / span)
        val axis = TvDimens.l * 2
        val rowHeight = ((maxHeight - axis - TvDimens.xs * (VISIBLE_ROWS - 1)) / VISIBLE_ROWS).coerceAtLeast(TvDimens.Browse.Icon)
        // Two lines (title and start) where the row has the height, else the title alone.
        val twoLines = rowHeight >= with(density) { CellType.title.lineHeight.toDp() + CellType.time.lineHeight.toDp() } + TvDimens.xs
        Column(Modifier.fillMaxSize()) {
            Row(Modifier.fillMaxWidth().height(axis), verticalAlignment = Alignment.CenterVertically) {
                // The corner counts the channels shown in full («Sender 1–7 von 40»); the day is the chip above.
                val info = list.layoutInfo
                val full = info.visibleItemsInfo.filter { it.offset >= 0 && it.offset + it.size <= info.viewportEndOffset }
                Text(
                    if (ui.total > 0 && full.isNotEmpty()) {
                        // The count comes first in the generated resource («Sender %2$s–%3$s von %1$d»).
                        stringResource(R.string.live_guide_page, ui.total, (full.first().index + 1).toString(), (full.last().index + 1).toString())
                    } else {
                        dayText(ui.from)
                    },
                    style = TvType.label,
                    color = c.tx2,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.width(channelWidth + TvDimens.s),
                )
                Box(Modifier.width(cells).fillMaxHeight()) {
                    var t = ui.from
                    while (t < ui.to) {
                        Text(clockText(t), style = TvType.small, color = c.tx2, maxLines = 1, modifier = Modifier.offset(x = x(t)).align(Alignment.CenterStart))
                        t += HALF_HOUR
                    }
                    // The mark of now on the axis; in the rows the line runs behind the texts of the cells.
                    if (now >= ui.from && now < ui.to) Box(Modifier.offset(x = x(now)).width(NOW_LINE).fillMaxHeight().background(SlouchcatTokens.Color.Live.NowLine))
                }
            }
            LazyColumn(
                state = list,
                modifier = Modifier.fillMaxSize().testTag(GuideKeys.GRID),
                verticalArrangement = Arrangement.spacedBy(TvDimens.xs),
            ) {
                itemsIndexed(rows, key = { _, row -> row.channel.id }) { index, row ->
                    Row(Modifier.fillMaxWidth().height(rowHeight), horizontalArrangement = Arrangement.spacedBy(TvDimens.s)) {
                        ChannelCell(row.channel, server, current = row.channel.id == current, onClick = { onChannel(row.channel) }, modifier = Modifier
                            .width(channelWidth)
                            .fillMaxHeight()
                            .focusKey(focus, channelKey(row.channel.id))
                            .testTag(channelKey(row.channel.id))
                            .onFocusChanged { if (it.isFocused) onFocused(row.channel.id, "", index) })
                        Box(Modifier.width(cells).fillMaxHeight()) {
                            val pieces = segmentsOf[row.channel.id].orEmpty()
                            pieces.forEachIndexed { i, segment ->
                                val width = (x(segment.to) - x(segment.from) - CELL_GAP).coerceAtLeast(MIN_CELL)
                                val nowAt = if (now >= segment.from && now < segment.to) (x(now) - x(segment.from)) / width else null
                                Cell(
                                    row = row,
                                    segment = segment,
                                    now = now,
                                    width = width,
                                    nowAt = nowAt,
                                    twoLines = twoLines,
                                    switches = switches(segment),
                                    onClick = { onSegment(row, segment) },
                                    modifier = Modifier
                                        .offset(x = x(segment.from))
                                        .width(width)
                                        .fillMaxHeight()
                                        .focusKey(focus, cellKey(row.channel.id, segment.key))
                                        .testTag(cellKey(row.channel.id, segment.key))
                                        .onFocusChanged { if (it.isFocused) onFocused(row.channel.id, segment.key, index) }
                                        .onPreviewKeyEvent { event ->
                                            if (event.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                                            when {
                                                event.key == Key.DirectionRight && i == pieces.lastIndex -> { onEdge(row.channel.id, true); true }
                                                event.key == Key.DirectionLeft && i == 0 && segment.programme?.let { it.start < ui.from } == true -> { onEdge(row.channel.id, false); true }
                                                else -> false
                                            }
                                        },
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

/** The texts of a cell: tight lines, so two fit into a row of the seven. */
private object CellType {
    val title = TvType.small.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold, lineHeight = TvType.small.fontSize * CELL_LINE)
    val time = TvType.small.copy(lineHeight = TvType.small.fontSize * CELL_LINE)
}

/** The channel column of a row: number, logo, name; OK switches on. */
@Composable
private fun ChannelCell(channel: LiveChannel, server: HttpUrl?, current: Boolean, onClick: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusMenuItem)
    val said = watchLabel(channel)
    val status = channel.status
    // The column has room for the sign alone: the label says the whole line, as on the web.
    val statusSaid = status?.let { statusLine(it) }
    Surface(
        onClick = onClick,
        modifier = modifier.semantics(mergeDescendants = true) { contentDescription = listOfNotNull(said, statusSaid).joinToString(", ") },
        shape = ClickableSurfaceDefaults.shape(shape = shape),
        colors = ClickableSurfaceDefaults.colors(containerColor = if (current) c.s2 else c.s1, contentColor = c.tx, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
        border = ClickableSurfaceDefaults.border(
            border = Border(BorderStroke(TvDimens.borderThick, if (current) c.accent else Color.Transparent), shape = shape),
            focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = shape),
        ),
        scale = ClickableSurfaceDefaults.scale(focusedScale = 1f),
    ) {
        Row(Modifier.fillMaxSize().padding(horizontal = TvDimens.s), horizontalArrangement = Arrangement.spacedBy(TvDimens.s), verticalAlignment = Alignment.CenterVertically) {
            Text(channel.number?.toString().orEmpty(), style = TvType.bodyStrong, maxLines = 1, modifier = Modifier.width(TvDimens.Browse.HeadIcon))
            ChannelLogo(channel, server, TvDimens.Browse.HeadIcon)
            Text(channel.name, style = TvType.bodyStrong, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            // An outage in the warning colour, a missing confirmation in the ink of the cell (also in focus);
            // a source turned off has no sign: its logo is dimmed and the label says the word.
            status?.icon?.let { icon ->
                val tint = if (status == LiveChannelStatus.Disturbed) c.warn else LocalContentColor.current
                com.slouchcat.app.tv.ui.TvIcon(icon, TvDimens.Browse.Icon, tint = tint)
            }
        }
    }
}

/**
 * One piece of a row (`14` 4.1): a programme with title and start (a running one on its own ground
 * with the progress at its bottom, a past one quieter), or a gap «Keine Programmdaten» with stripes.
 * The line of now runs behind the texts. A very narrow cell keeps only its ground (a mark); a gap
 * says its text only where it has room.
 */
@Composable
private fun Cell(row: LiveGuideRow, segment: Segment, now: Long, width: Dp, nowAt: Float?, twoLines: Boolean, switches: Boolean, onClick: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusMenuItem)
    val p = segment.programme
    val time = p?.timeAt(now)
    val none = stringResource(R.string.live_epg_none)
    // What is on by the clock does not «run» on a channel that waits for its confirmation or whose
    // source is off: it looks like one to come. The label says the status the channel column shows (an
    // outage only of what runs).
    val runs = time == ProgrammeTime.Running && !row.channel.blocked
    val name = listOfNotNull(row.channel.name, row.channel.statusAt(time ?: ProgrammeTime.Future)?.let { statusWord(it) }).joinToString(", ")
    val piece = when {
        p == null -> "$name, $none"
        runs -> stringResource(R.string.live_guide_cellNow, name, p.title, programmeRange(p))
        else -> stringResource(R.string.live_guide_cell, name, p.title, programmeRange(p))
    }
    // Like one to come it would promise its details: where OK switches, it says so.
    val said = if (switches && row.channel.blocked) listOf(piece, watchLabel(row.channel)).joinToString(", ") else piece
    var focused by remember { mutableStateOf(false) }
    val stripe = GAP_STRIPE
    val progress = if (runs) p.progressAt(now) else null
    val accent = c.accent
    Surface(
        onClick = onClick,
        modifier = modifier.onFocusChanged { focused = it.isFocused }.semantics(mergeDescendants = true) { contentDescription = said },
        shape = ClickableSurfaceDefaults.shape(shape = shape),
        colors = ClickableSurfaceDefaults.colors(
            containerColor = when {
                p == null -> c.s1
                time == ProgrammeTime.Past -> SlouchcatTokens.Color.Live.Cell.Past
                runs -> SlouchcatTokens.Color.Live.Cell.Current
                else -> c.s1
            },
            contentColor = c.tx,
            focusedContainerColor = c.tx,
            focusedContentColor = c.bg,
            pressedContainerColor = c.tx,
            pressedContentColor = c.bg,
        ),
        border = ClickableSurfaceDefaults.border(
            border = Border(BorderStroke(TvDimens.borderThin, if (runs) accent else c.frame), shape = shape),
            focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = shape),
        ),
        scale = ClickableSurfaceDefaults.scale(focusedScale = 1f),
    ) {
        Box(
            Modifier.fillMaxSize().drawBehind {
                // The stripes of «Keine Programmdaten» (the web's `live.cell.gap`), not while focused.
                if (p == null && !focused) {
                    val step = STRIPE_STEP.toPx()
                    var x0 = -size.height
                    while (x0 < size.width) {
                        drawLine(stripe, Offset(x0, size.height), Offset(x0 + size.height, 0f), strokeWidth = STRIPE_WIDTH.toPx())
                        x0 += step
                    }
                }
                // The line of now, behind the texts.
                if (nowAt != null && !focused) {
                    val lx = size.width * nowAt
                    drawRect(SlouchcatTokens.Color.Live.NowLine, topLeft = Offset(lx, 0f), size = Size(NOW_LINE.toPx(), size.height))
                }
                // How far a running programme is, at the bottom of its cell.
                if (progress != null) {
                    val h = PROGRESS.toPx()
                    drawRect(accent, topLeft = Offset(0f, size.height - h), size = Size(size.width * progress, h))
                }
            },
        ) {
            val ink = if (focused) c.bg else c.tx2
            Column(Modifier.fillMaxSize().padding(horizontal = TvDimens.s, vertical = TvDimens.xs / 2), verticalArrangement = Arrangement.Center) {
                when {
                    p == null -> if (width >= GAP_TEXT_MIN) {
                        // On a plate over the stripes, so the text keeps its contrast.
                        Text(
                            none,
                            style = CellType.time,
                            color = ink,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.background(if (focused) Color.Transparent else c.s1, RoundedCornerShape(TvDimens.radiusBadge)).padding(horizontal = TvDimens.xs),
                        )
                    }
                    width < TEXT_MIN -> Unit
                    else -> {
                        Text(p.title, style = CellType.title, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (twoLines) Text(clockText(p.start), style = CellType.time, color = ink, maxLines = 1, overflow = TextOverflow.Clip)
                    }
                }
            }
        }
    }
}

/** «Tag» (LD-08 TV): today and the next six days; a day beyond the preview of the server stays where it was. */
@Composable
private fun DayMenu(ui: LiveGuideUi, onPick: (LocalDate) -> Unit, onDismiss: () -> Unit) {
    val first = remember { FocusRequester() }
    val zone = ZoneId.systemDefault()
    val today = LocalDate.now(zone)
    val chosen = Instant.ofEpochMilli(ui.from).atZone(zone).toLocalDate()
    TvSideMenu(stringResource(R.string.live_guide_day), onDismiss = onDismiss, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            for (offset in 0L until DAYS) {
                val day = today.plusDays(offset)
                val ms = day.atStartOfDay(zone).toInstant().toEpochMilli()
                TvMenuItem(
                    dayText(ms, today),
                    onClick = { onPick(day) },
                    chevron = false,
                    selected = day == chosen,
                    modifier = Modifier.testTag(GuideKeys.day(day)).then(if (day == chosen || (offset == 0L && chosen !in today..today.plusDays(DAYS - 1))) Modifier.focusRequester(first) else Modifier),
                )
            }
        }
    }
}

/** «Uhrzeit»: now, the parts of the day (`TVG_TIMES` of the mockup), «Andere Uhrzeit …». `null` is «Jetzt». */
@Composable
private fun TimeMenu(onPick: (LocalTime?) -> Unit, onOther: () -> Unit, onDismiss: () -> Unit) {
    val first = remember { FocusRequester() }
    TvSideMenu(stringResource(R.string.live_guide_time), onDismiss = onDismiss, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            TvMenuItem(stringResource(R.string.live_guide_jumpNow), onClick = { onPick(null) }, chevron = false, modifier = Modifier.focusRequester(first).testTag(GuideKeys.time(null)))
            val parts = listOf(
                R.string.live_guide_morning to LocalTime.of(6, 0),
                R.string.live_guide_noon to LocalTime.of(12, 0),
                R.string.live_guide_evening to LocalTime.of(18, 0),
                R.string.live_guide_primeTime to LocalTime.of(20, 15),
                R.string.live_guide_late to LocalTime.of(22, 0),
                R.string.live_guide_night to LocalTime.MIDNIGHT,
            )
            for ((name, time) in parts) {
                TvMenuItem(stringResource(name), onClick = { onPick(time) }, subtitle = clockText(todayAt(time)), chevron = false, modifier = Modifier.testTag(GuideKeys.time(time)))
            }
            TvMenuItem(stringResource(R.string.live_guide_otherTime), onClick = onOther, modifier = Modifier.testTag(GuideKeys.OTHER_TIME))
        }
    }
}

/** «Andere Uhrzeit …» (LD-08 TV): the half hours of the day. */
@Composable
private fun HalfHourMenu(ui: LiveGuideUi, onPick: (LocalTime) -> Unit, onDismiss: () -> Unit) {
    val first = remember { FocusRequester() }
    val chosen = Instant.ofEpochMilli(ui.from).atZone(ZoneId.systemDefault()).toLocalTime()
    TvSideMenu(stringResource(R.string.live_guide_time), onDismiss = onDismiss, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            for (half in 0 until HALF_HOURS) {
                val time = LocalTime.of(half / 2, (half % 2) * HALF_HOUR_MINUTES)
                TvMenuItem(
                    clockText(todayAt(time)),
                    onClick = { onPick(time) },
                    chevron = false,
                    selected = time == chosen,
                    modifier = Modifier.testTag(GuideKeys.time(time)).then(if (time == chosen) Modifier.focusRequester(first) else Modifier),
                )
            }
        }
    }
}

/** «Gruppe»: all, «Meine Sender», the visible groups. */
@Composable
private fun GroupMenu(ui: LiveGuideUi, onPick: (LiveZapList) -> Unit, onDismiss: () -> Unit) {
    val first = remember { FocusRequester() }
    TvSideMenu(stringResource(R.string.live_channels_group), onDismiss = onDismiss, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            for (entry in ui.lists) {
                TvMenuItem(
                    zapListName(entry),
                    onClick = { onPick(entry) },
                    chevron = false,
                    selected = entry == ui.list,
                    modifier = Modifier.testTag(GuideKeys.group(entry)).then(if (entry == ui.list) Modifier.focusRequester(first) else Modifier),
                )
            }
        }
    }
}

private fun todayAt(time: LocalTime): Long = LocalDate.now().atTime(time).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli()

/** Focus keys and test tags of LS-04. */
object GuideKeys {
    const val DAY = "guide-day"
    const val TIME = "guide-time"
    const val GROUP = "guide-group"
    const val EARLIER = "guide-earlier"
    const val LATER = "guide-later"
    const val NOW = "guide-now"
    const val SEARCH = "guide-search"
    const val GRID = "guide-grid"
    const val OTHER_TIME = "guide-time-other"
    fun cell(channelId: Long, ref: String) = cellKey(channelId, ref)
    fun gap(channelId: Long, from: Long) = cellKey(channelId, "gap-$from")
    fun channel(channelId: Long) = channelKey(channelId)
    fun day(day: LocalDate) = "guide-day-$day"
    fun time(time: LocalTime?) = "guide-time-${time ?: "now"}"
    fun group(list: LiveZapList) = "guide-group-${listKey(list)}"
}

private const val MINUTE = 60_000L
private const val HALF_HOUR = 30 * MINUTE
private const val HALF_HOUR_MINUTES = 30
private const val HALF_HOURS = 48
private const val SPOOL_MINUTES = 120
private const val EDGE_MINUTES = 30
private const val PAGE_ROWS = 7
private const val LEAD_ROWS = 3
private const val NEAR_END = 8
private const val DAYS = 7L
private const val CHANNEL_SHARE = 0.8f
private val NOW_LINE = TvDimens.borderThick
private val CELL_GAP = TvDimens.xs
private val MIN_CELL = TvDimens.s
private val PROGRESS = TvDimens.Card.Progress
private val STRIPE_STEP = TvDimens.m
private val STRIPE_WIDTH = TvDimens.borderThin

/** Below this width a cell shows no text (only its ground); a gap says «Keine Programmdaten» from [GAP_TEXT_MIN]. */
private val TEXT_MIN = TvDimens.Browse.HeadHeight
private val GAP_TEXT_MIN = TvDimens.Card.Wide / 2

/** The stripes of a gap: the token of the web (`live.cell.gap`, ≥ 3:1 against surface.1). */
internal val GAP_STRIPE = SlouchcatTokens.Color.Live.Cell.Gap
private const val VISIBLE_ROWS = 7
private const val PREVIEW_LINES = 2
private const val CELL_LINE = 1.15f
private const val MIN_GAP_MS = 120_000L
