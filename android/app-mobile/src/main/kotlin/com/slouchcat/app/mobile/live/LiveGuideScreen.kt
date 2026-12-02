package com.slouchcat.app.mobile.live

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import com.slouchcat.core.design.SlouchcatTokens
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.draw.drawBehind
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.audio.Choice
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.media.MediaEmpty
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.browse.live.LiveChannelStatus
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.ProgrammeTime
import com.slouchcat.core.browse.live.minutesLeft
import com.slouchcat.core.browse.live.blocked
import com.slouchcat.core.browse.live.blocks
import com.slouchcat.core.browse.live.progressAt
import com.slouchcat.core.browse.live.status
import com.slouchcat.core.browse.live.statusAt
import com.slouchcat.core.browse.live.timeAt
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SectionTitle
import com.slouchcat.core.design.SheetText
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.design.isWideLayout
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZonedDateTime

/** What LS-04 can be asked to do. */
interface LiveGuideEvents {
    fun onTab(tab: LiveTab)

    /** A point of the day chips and «Uhrzeit»: [at] Unix ms, `null` for «Jetzt». */
    fun onAt(at: Long?)

    /** The grid from 700 dp: «− 2 Std.» and «+ 2 Std.». */
    fun onShift(minutes: Int)

    /** An entry of «Gruppe»: all, «Meine Sender», a group. */
    fun onList(list: LiveZapList)
    fun onNearEnd()
    fun onWatch(channel: LiveChannel)

    /** The details of a programme (LS-06). */
    fun onOpen(ref: String)

    /** The sheet of a programme (long press, ⋯, a cell of the grid). */
    fun onMenu(ref: String)
    fun onSearch()
    fun onRetry()
}

/** Test tags of LS-04. */
object LiveGuideKeys {
    const val NOW_MARK = "live-guide-now-mark"
    const val JUMP = "live-guide-jump"
    fun hour(hour: Int) = "live-guide-hour-$hour"
    const val TIME = "live-guide-time"
    const val GROUP = "live-guide-group"
    const val SEARCH = "live-guide-search"
    const val GRID = "live-guide-grid"
    const val EARLIER = "live-guide-earlier"
    const val LATER = "live-guide-later"
    const val NOW = "live-guide-now"
    const val OTHER_TIME = "live-guide-other-time"

    fun day(index: Int) = "live-guide-day-$index"
    fun head(channelId: Long) = "live-guide-head-$channelId"
    fun sign(channelId: Long) = "live-guide-sign-$channelId"
    fun now(channelId: Long) = "live-guide-now-$channelId"
    fun next(channelId: Long) = "live-guide-next-$channelId"
    fun time(minutes: Int) = "live-guide-time-$minutes"
}

/** The programme that runs at [at] in [programmes] (an end that is not known runs until the next one) and the one after it. */
fun nowAndNext(programmes: List<LiveProgrammeBrief>, at: Long): Pair<LiveProgrammeBrief?, LiveProgrammeBrief?> {
    val sorted = programmes.sortedBy { it.start }
    val index = sorted.indexOfLast { p -> p.start <= at && (p.stop?.let { it > at } ?: true) }
    val current = sorted.getOrNull(index)
    val next = sorted.firstOrNull { it.start > at }
    return current to next
}

/**
 * LS-04 «Programmzeitschrift» of the phone app (concept 28 `14` 4.2, 4.4; mockup `handy`
 * `#/live/guide`): the day chips, «Jetzt ▾» (Jetzt · 20:15 · 22:00 · Andere Uhrzeit), «Gruppe ▾»,
 * «Im Programm suchen»; below up to 700 dp a list per channel («Jetzt und danach»: what runs at the
 * point with its time, the progress at «Jetzt», «Danach» with its start), from 700 dp the grid of
 * the window with «− 2 Std.» and «+ 2 Std.» (`14` 4.2 «Tablet in der Handy-App»). A tap on the
 * channel switches it on, on the programme opens the details; a long press and ⋯ the sheet of the
 * programme. [at]: the point chosen (`null`: now). A programme data rebuild or a stale source says
 * so above the list; the channels stay watchable.
 */
@Composable
fun LiveGuideScreen(
    ui: LiveGuideUi,
    at: Long?,
    server: HttpUrl?,
    events: LiveGuideEvents,
    snackbar: SnackbarHostState = SnackbarHostState(),
    wide: Boolean = isWideLayout(),
) {
    var timeSheet by rememberSaveable { mutableStateOf(false) }
    var groupSheet by rememberSaveable { mutableStateOf(false) }
    val clock = LocalLiveClock.current
    val now = rememberNow()
    // The point the list shows: the one chosen while the window holds it, else the window's start.
    val point = when {
        at == null -> now
        at >= ui.from && at < ui.to -> at
        else -> ui.from
    }
    LivePage(stringResource(R.string.live_tabs_guide), LiveTab.Guide, events::onTab, snackbar, guide = true) {
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
            item("tools") {
                GuideTools(ui, at, point, events, onTime = { timeSheet = true }, onGroup = { groupSheet = true })
            }
            item("notes") { GuideNotes(ui) }
            when (val rows = ui.rows) {
                is Loadable.Ready -> if (wide) {
                    item("grid") { GuideGrid(ui, rows.value, server, now, events) }
                } else {
                    items(rows.value, key = { it.channel.id }) { row ->
                        GuideRow(row, point, live = at == null, server, now, events)
                        HorizontalDivider(color = SlouchcatTheme.colors.line)
                    }
                    item("more") {
                        LaunchedEffect(rows.value.size) { events.onNearEnd() }
                        if (ui.busy) Busy()
                    }
                }
                Loadable.Empty -> item("empty") {
                    MediaEmpty(
                        stringResource(R.string.live_guide_noChannels_title),
                        body = stringResource(R.string.live_guide_noChannels_body),
                        icon = SlouchcatIcon.Filter,
                        actionLabel = stringResource(R.string.live_channels_group),
                        action = { groupSheet = true },
                    )
                }
                else -> item("state") { LoadableContent(rows, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
            }
        }
    }
    if (timeSheet) {
        TimeSheet(at, clock.today(), point, onPick = { picked ->
            timeSheet = false
            events.onAt(picked)
        }, onClose = { timeSheet = false })
    }
    if (groupSheet) {
        ListChoiceSheet(ui.lists, ui.list, onPick = {
            groupSheet = false
            events.onList(it)
        }, onClose = { groupSheet = false })
    }
}

/**
 * «Programm» in the player of the phone (`14` 4.9 Handy-App): a sheet from below with «Jetzt und
 * danach» of the zap list's channels; a channel switches in the player ([LiveGuideEvents.onWatch]),
 * «Details» leaves the player and ends the playback (Grundsatz 6).
 */
@Composable
fun LiveGuideSheet(ui: LiveGuideUi, server: HttpUrl?, events: LiveGuideEvents, onClose: () -> Unit) {
    val title = stringResource(R.string.live_player_guide)
    val now = rememberNow()
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        GuideNotes(ui)
        when (val rows = ui.rows) {
            is Loadable.Ready -> {
                for (row in rows.value) {
                    GuideRow(row, now, live = true, server, now, events)
                    HorizontalDivider(color = SlouchcatTheme.colors.line)
                }
                if (ui.loaded.size < ui.total) {
                    Box(Modifier.fillMaxWidth().padding(gutter())) {
                        SlouchcatButton(stringResource(R.string.live_guide_nextPage), onClick = events::onNearEnd, kind = ButtonKind.Secondary, busy = ui.busy, block = true)
                    }
                }
            }
            Loadable.Empty -> SheetText(stringResource(R.string.live_guide_noChannels_title))
            else -> LoadableContent(rows, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {}
        }
    }
}

@Composable
private fun Busy() {
    val label = stringResource(R.string.app_state_loading)
    Box(Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) {
        CircularProgressIndicator(color = SlouchcatTheme.colors.tx2, modifier = Modifier.semantics { contentDescription = label })
    }
}

/** The days (today and six more), the time and the group, the search. */
@Composable
private fun GuideTools(ui: LiveGuideUi, at: Long?, point: Long, events: LiveGuideEvents, onTime: () -> Unit, onGroup: () -> Unit) {
    val clock = LocalLiveClock.current
    val zone = clock.zone()
    val today = clock.today()
    val shownDay = Instant.ofEpochMilli(point).atZone(zone).toLocalDate()
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        val dayLabel = stringResource(R.string.live_guide_day)
        Row(
            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = gutter()).semantics { contentDescription = dayLabel },
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            for (index in 0 until GUIDE_DAYS) {
                val day = today.plusDays(index.toLong())
                SlouchcatChip(
                    dayName(day),
                    selected = day == shownDay,
                    onClick = {
                        // Another day keeps the time chosen; from «Jetzt» it goes to the evening (mockup `hpGDay`).
                        val time = if (at == null) PRIME_TIME else Instant.ofEpochMilli(point).atZone(zone).toLocalTime()
                        events.onAt(if (index == 0 && at == null) null else ZonedDateTime.of(day, time, zone).toInstant().toEpochMilli())
                    },
                    modifier = Modifier.heightIn(min = 48.dp).testTag(LiveGuideKeys.day(index)),
                )
            }
        }
        FlowRow(Modifier.fillMaxWidth().padding(horizontal = gutter()), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            val timeText = if (at == null) stringResource(R.string.live_guide_jumpNow) else stringResource(R.string.live_guide_at, clockText(point))
            SlouchcatChip(
                timeText,
                selected = at != null,
                onClick = onTime,
                icon = SlouchcatIcon.Clock,
                trailingIcon = SlouchcatIcon.Down,
                modifier = Modifier.heightIn(min = 48.dp).testTag(LiveGuideKeys.TIME),
            )
            SlouchcatChip(
                zapListName(ui.list),
                selected = ui.list != LiveZapList.All,
                onClick = onGroup,
                icon = SlouchcatIcon.Filter,
                trailingIcon = SlouchcatIcon.Down,
                modifier = Modifier.heightIn(min = 48.dp).testTag(LiveGuideKeys.GROUP),
            )
            SlouchcatButton(
                stringResource(R.string.live_guide_searchProgram),
                onClick = events::onSearch,
                kind = ButtonKind.Ghost,
                small = true,
                leadingIcon = SlouchcatIcon.Search,
                modifier = Modifier.testTag(LiveGuideKeys.SEARCH),
            )
        }
    }
}

/** «Die Programmdaten werden gerade neu aufgebaut …», «… Stand vom …», «Für die Sender gibt es gerade keine Programmdaten …». */
@Composable
private fun GuideNotes(ui: LiveGuideUi) {
    val rows = ui.loaded
    val stale = rows.firstOrNull { it.epgStale == true }?.epgAsOf
    val note = when {
        ui.rebuilding -> stringResource(R.string.live_epg_rebuilding)
        rows.isNotEmpty() && rows.all { it.programmes.isEmpty() } -> stringResource(R.string.live_home_noEpg)
        stale != null -> stringResource(R.string.live_epg_stale, dayName(dayOf(stale)) + " " + clockText(stale))
        else -> null
    }
    if (note != null) Note(note, Modifier.padding(horizontal = gutter(), vertical = 8.dp))
}

/**
 * A channel without any programme data: «Sender läuft trotzdem» only where it may run (not without its
 * confirmation, not with its sources off).
 */
@Composable
private fun noProgrammes(channel: LiveChannel): String =
    stringResource(if (channel.blocked) R.string.live_epg_none else R.string.live_epg_noneButPlays)

/**
 * A channel of «Jetzt und danach» (`hp-gr`): number, logo and name (a tap switches it on), a
 * disturbed one with its warning, one without its confirmation with the lock, one with its sources
 * off dimmed with «Ausgeschaltet»; the programme at [point] with its time and, at «Jetzt», the
 * progress and «noch 12 Min.» (not without the confirmation, not with the sources off); ⋯ the sheet; «Danach 22:00 Titel». Without a programme at the point «Keine Programmdaten» (and «Sender läuft trotzdem» without any programme data).
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun GuideRow(row: LiveGuideRow, point: Long, live: Boolean, server: HttpUrl?, now: Long, events: LiveGuideEvents) {
    val c = SlouchcatTheme.colors
    val channel = row.channel
    val (current, next) = nowAndNext(row.programmes, point)
    val sep = stringResource(R.string.format_separator)
    Column(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
        Row(Modifier.fillMaxWidth().padding(end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            val watch = watchLabel(channel)
            val status = channel.status
            val said = listOfNotNull(watch, status?.let { statusLine(it) }).joinToString(", ")
            Row(
                Modifier
                    .weight(1f)
                    .heightIn(min = 48.dp)
                    .clickable(role = Role.Button, onClickLabel = watch, onClick = { events.onWatch(channel) })
                    .semantics(mergeDescendants = true) { contentDescription = said }
                    .padding(start = gutter(), end = 8.dp)
                    .testTag(LiveGuideKeys.head(channel.id)),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                channel.number?.let { Text(it.toString(), style = SlouchcatType.label, color = c.tx2) }
                ChannelLogo(channel, server, width = 40.dp)
                // The sentence of a missing confirmation or a source turned off needs a line of its own, under the name.
                Column(Modifier.weight(1f, fill = false)) {
                    Text(channel.name, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (status?.blocks == true) BlockedLine(status)
                }
                if (status == LiveChannelStatus.Disturbed) {
                    SlouchcatIconImage(SlouchcatIcon.Alert, contentDescription = null, size = 14.dp, tint = c.warn)
                    Text(stringResource(R.string.live_channels_unavailable), style = SlouchcatType.caption, color = c.warn, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            if (current != null) SlouchcatIconButton(SlouchcatIcon.Dots, stringResource(R.string.live_guide_actions, current.title), onClick = { events.onMenu(current.ref) }, tint = c.tx2)
        }
        if (current == null) {
            Text(
                if (row.programmes.isEmpty()) noProgrammes(channel) else stringResource(R.string.live_epg_none),
                style = SlouchcatType.caption,
                color = c.tx2,
                modifier = Modifier.padding(horizontal = gutter(), vertical = 6.dp),
            )
        } else {
            val range = programmeRange(current)
            val line = when {
                live -> listOfNotNull(range, current.minutesLeft(now).takeUnless { channel.blocked }?.let { stringResource(R.string.live_epg_remaining, it.toString()) }).joinToString(sep)
                else -> stringResource(R.string.live_guide_at, clockText(point)) + sep + range
            }
            Column(
                Modifier
                    .fillMaxWidth()
                    .heightIn(min = 48.dp)
                    .combinedClickable(
                        role = Role.Button,
                        onClickLabel = stringResource(R.string.live_programme_details, current.title),
                        onLongClickLabel = stringResource(R.string.live_guide_actions, current.title),
                        onLongClick = { events.onMenu(current.ref) },
                        onClick = { events.onOpen(current.ref) },
                    )
                    .semantics(mergeDescendants = true) { contentDescription = listOf(current.title, line).joinToString(", ") }
                    .padding(start = gutter(), end = gutter(), top = 4.dp, bottom = 4.dp)
                    .testTag(LiveGuideKeys.now(channel.id)),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Text(current.title, style = SlouchcatType.strong, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(line, style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (live && !channel.blocked && current.timeAt(now) == ProgrammeTime.Running) current.progressAt(now)?.let { ProgrammeProgress(it) }
            }
        }
        if (next != null) {
            val nextLine = listOf(stringResource(R.string.live_epg_next), clockText(next.start), next.title).joinToString(" ")
            Row(
                Modifier
                    .fillMaxWidth()
                    .heightIn(min = 48.dp)
                    .clickable(role = Role.Button, onClickLabel = stringResource(R.string.live_programme_details, next.title), onClick = { events.onOpen(next.ref) })
                    .semantics(mergeDescendants = true) { contentDescription = nextLine }
                    .padding(horizontal = gutter())
                    .testTag(LiveGuideKeys.next(channel.id)),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(stringResource(R.string.live_epg_next), style = SlouchcatType.caption, color = c.tx3)
                Text(clockText(next.start), style = SlouchcatType.caption, color = c.tx2)
                Text(next.title, style = SlouchcatType.bodySmall, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

/**
 * The grid from 700 dp (`14` 4.1 with touch, mockup `hpGuideGrid`): «Jetzt», «− 2 Std.», «+ 2 Std.»;
 * the time axis of the window, a row per channel with its programmes as cells, the line of now; the
 * whole grid swipes sideways and starts at now. A tap on the channel switches it on, on a cell opens
 * the sheet of the programme.
 */
@Composable
private fun GuideGrid(ui: LiveGuideUi, rows: List<LiveGuideRow>, server: HttpUrl?, now: Long, events: LiveGuideEvents) {
    val c = SlouchcatTheme.colors
    val minutes = ((ui.to - ui.from) / MINUTE_MS).toInt()
    val width = GRID_DP_PER_MINUTE * minutes
    val scroll = rememberScrollState()
    val density = LocalDensity.current
    LaunchedEffect(ui.from) {
        val offset = ((now - ui.from) / MINUTE_MS - GRID_LEAD_MINUTES).coerceAtLeast(0)
        scroll.scrollTo(with(density) { (GRID_DP_PER_MINUTE * offset.toInt()).roundToPx() })
    }
    Column(Modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            SlouchcatButton(stringResource(R.string.live_guide_jumpNow), onClick = { events.onAt(null) }, kind = ButtonKind.Secondary, small = true, modifier = Modifier.testTag(LiveGuideKeys.NOW))
            val earlier = stringResource(R.string.live_guide_earlierLabel)
            val later = stringResource(R.string.live_guide_laterLabel)
            SlouchcatButton(stringResource(R.string.live_guide_earlier), onClick = { events.onShift(-SHIFT_MINUTES) }, kind = ButtonKind.Ghost, small = true, modifier = Modifier.testTag(LiveGuideKeys.EARLIER).semantics { contentDescription = earlier })
            SlouchcatButton(stringResource(R.string.live_guide_later), onClick = { events.onShift(SHIFT_MINUTES) }, kind = ButtonKind.Ghost, small = true, modifier = Modifier.testTag(LiveGuideKeys.LATER).semantics { contentDescription = later })
        }
        Row(Modifier.fillMaxWidth().testTag(LiveGuideKeys.GRID)) {
            // The channels stay at the left; the times swipe.
            Column(Modifier.width(GRID_HEAD)) {
                Box(Modifier.height(GRID_AXIS))
                for (row in rows) {
                    val watch = watchLabel(row.channel)
                    val status = row.channel.status
                    val said = listOfNotNull(watch, status?.let { statusLine(it) }).joinToString(", ")
                    Row(
                        Modifier
                            .width(GRID_HEAD)
                            .height(GRID_ROW)
                            .clickable(role = Role.Button, onClickLabel = watch, onClick = { events.onWatch(row.channel) })
                            .semantics(mergeDescendants = true) { contentDescription = said }
                            .padding(start = gutter(), end = 6.dp)
                            .testTag(LiveGuideKeys.head(row.channel.id)),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        row.channel.number?.let { Text(it.toString(), style = SlouchcatType.label, color = c.tx2) }
                        // The narrow column has room for the sign; the sheet of a cell has the words.
                        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            ChannelLogo(row.channel, server, width = 40.dp)
                            if (status != null) StatusSign(status, Modifier.testTag(LiveGuideKeys.sign(row.channel.id)))
                        }
                    }
                }
            }
            Column(Modifier.weight(1f).horizontalScroll(scroll)) {
                Box(Modifier.width(width).height(GRID_AXIS)) {
                    for (step in 0..minutes step AXIS_STEP_MINUTES) {
                        Text(
                            clockText(ui.from + step * MINUTE_MS),
                            style = SlouchcatType.caption,
                            color = c.tx2,
                            modifier = Modifier.offset(x = GRID_DP_PER_MINUTE * step).padding(start = 4.dp, top = 8.dp),
                        )
                    }
                    // The mark of now on the axis («20:41», `14` 4.1.2), over the ticks.
                    if (now in ui.from until ui.to) {
                        Text(
                            clockText(now),
                            style = SlouchcatType.caption,
                            color = c.bg,
                            maxLines = 1,
                            modifier = Modifier
                                .offset(x = GRID_DP_PER_MINUTE * ((now - ui.from) / MINUTE_MS).toInt())
                                .padding(top = 6.dp)
                                .background(SlouchcatTokens.Color.Live.NowLine, RoundedCornerShape(4.dp))
                                .padding(horizontal = 4.dp)
                                .testTag(LiveGuideKeys.NOW_MARK),
                        )
                    }
                }
                for (row in rows) GridRow(row, ui.from, ui.to, width, now, scroll, events)
            }
        }
        LaunchedEffect(rows.size) { events.onNearEnd() }
        if (ui.busy) Busy()
    }
}

@Composable
private fun GridRow(row: LiveGuideRow, from: Long, to: Long, width: androidx.compose.ui.unit.Dp, now: Long, scroll: ScrollState, events: LiveGuideEvents) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(8.dp)
    Box(Modifier.width(width).height(GRID_ROW).padding(vertical = 3.dp)) {
        if (row.programmes.isEmpty()) {
            // «Keine Programmdaten» with the stripes of a gap (`14` 4.1, the web's `live.cell.gap`); the text on a plate.
            Box(Modifier.fillMaxSize().padding(horizontal = 1.dp).clip(shape).background(c.s1).drawBehind { stripes(GAP_STRIPE) }, contentAlignment = Alignment.CenterStart) {
                Text(
                    noProgrammes(row.channel),
                    style = SlouchcatType.caption,
                    color = c.tx2,
                    modifier = Modifier.keepInView(scroll, 0.dp).padding(horizontal = 10.dp).background(c.s1, RoundedCornerShape(4.dp)).padding(horizontal = 4.dp),
                )
            }
        }
        for (p in row.programmes) {
            val a = maxOf(p.start, from)
            val b = minOf(p.stop ?: to, to)
            if (b <= a) continue
            val x = GRID_DP_PER_MINUTE * ((a - from) / MINUTE_MS).toInt()
            val w = (GRID_DP_PER_MINUTE * ((b - a) / MINUTE_MS).toInt() - 2.dp).coerceAtLeast(GRID_MIN_CELL)
            val time = p.timeAt(now)
            // What is on by the clock does not «run» on a channel that waits for its confirmation or whose
            // sources are off: it looks like one to come. The label says the status the channel column
            // shows (an outage only of what runs).
            val runs = time == ProgrammeTime.Running && !row.channel.blocked
            val label = stringResource(
                if (runs) R.string.live_guide_cellNow else R.string.live_guide_cell,
                listOfNotNull(row.channel.name, row.channel.statusAt(time)?.let { statusWord(it) }).joinToString(", "),
                p.title,
                programmeRange(p),
            )
            Column(
                Modifier
                    .offset(x = x)
                    .width(w)
                    .fillMaxHeight()
                    .clip(shape)
                    .background(if (time == ProgrammeTime.Past) c.s1 else c.s2)
                    .then(if (runs) Modifier.border(1.dp, c.accent, shape) else Modifier)
                    .clickable(role = Role.Button, onClickLabel = stringResource(R.string.live_guide_actions, p.title), onClick = { events.onMenu(p.ref) })
                    .semantics(mergeDescendants = true) { contentDescription = label }
                    .padding(horizontal = 8.dp, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                // A programme that began left of the visible part keeps its title in view (`14` 4.1).
                Column(Modifier.fillMaxWidth().keepInView(scroll, x), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(p.title, style = SlouchcatType.label, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(clockText(p.start), style = SlouchcatType.caption, color = c.tx2, maxLines = 1)
                }
                if (runs) p.progressAt(now)?.let { ProgrammeProgress(it) }
            }
        }
        if (now in from until to) {
            Box(Modifier.offset(x = GRID_DP_PER_MINUTE * ((now - from) / MINUTE_MS).toInt()).width(2.dp).fillMaxHeight().background(SlouchcatTokens.Color.Live.NowLine))
        }
    }
}

/**
 * Moves the content of a cell that begins at [start] in the swiped grid right as far as the grid
 * is swiped past it, and narrows it by as much, so its title stays in view; the last
 * [GRID_MIN_CELL] of the cell keep it. Read while placing: swiping recomposes nothing.
 */
private fun Modifier.keepInView(scroll: ScrollState, start: androidx.compose.ui.unit.Dp): Modifier = layout { measurable, constraints ->
    val room = (constraints.maxWidth - GRID_MIN_CELL.roundToPx()).coerceAtLeast(0)
    val shift = (scroll.value - start.roundToPx()).coerceIn(0, room)
    val placeable = measurable.measure(constraints.copy(minWidth = 0, maxWidth = constraints.maxWidth - shift))
    layout(constraints.maxWidth, placeable.height) { placeable.place(shift, 0) }
}

/**
 * «Uhrzeit» (`14` 4.2, LD-08 of the phone): Jetzt · 20:15 Hauptabend · 22:00 Spätabend; «Andere
 * Uhrzeit …» opens the half hours of the day shown. [point]: the time shown; its day stays.
 */
@Composable
private fun TimeSheet(at: Long?, today: LocalDate, point: Long, onPick: (Long?) -> Unit, onClose: () -> Unit) {
    val clock = LocalLiveClock.current
    val zone = clock.zone()
    val day = if (at == null) today else Instant.ofEpochMilli(point).atZone(zone).toLocalDate()
    var other by rememberSaveable { mutableStateOf(false) }
    val title = stringResource(R.string.live_guide_time)
    fun on(time: LocalTime) = ZonedDateTime.of(day, time, zone).toInstant().toEpochMilli()
    val shown = Instant.ofEpochMilli(point).atZone(zone).toLocalTime()
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        Column(Modifier.fillMaxWidth().selectableGroup()) {
            Choice(stringResource(R.string.live_guide_jumpNow), selected = at == null) { onPick(null) }
            val sep = stringResource(R.string.format_separator)
            Choice(clockText(on(PRIME_TIME)) + sep + stringResource(R.string.live_guide_primeTime), selected = at != null && shown == PRIME_TIME) { onPick(on(PRIME_TIME)) }
            Choice(clockText(on(LATE_TIME)) + sep + stringResource(R.string.live_guide_late), selected = at != null && shown == LATE_TIME) { onPick(on(LATE_TIME)) }
            if (!other) {
                Box(Modifier.testTag(LiveGuideKeys.OTHER_TIME)) {
                    Choice(stringResource(R.string.live_guide_otherTime), selected = false) { other = true }
                }
            } else {
                // LD-08 of the phone: the hour, then its quarter hours (15-min steps as the web's time field), «Springen».
                SectionTitle(stringResource(R.string.live_guide_otherTimeTitle) + stringResource(R.string.format_separator) + dayName(day))
                var hour by rememberSaveable { mutableStateOf(if (at != null) shown.hour else PRIME_TIME.hour) }
                var minute by rememberSaveable { mutableStateOf(if (at != null) shown.minute / QUARTER * QUARTER else 0) }
                FlowRow(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (h in 0 until HOURS) {
                        SlouchcatChip(clockText(on(LocalTime.of(h, 0))), selected = h == hour, onClick = { hour = h }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveGuideKeys.hour(h)))
                    }
                }
                Row(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (q in 0 until MINUTES_PER_HOUR step QUARTER) {
                        SlouchcatChip(clockText(on(LocalTime.of(hour, q))), selected = q == minute, onClick = { minute = q }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveGuideKeys.time(hour * MINUTES_PER_HOUR + q)))
                    }
                }
                SlouchcatButton(
                    stringResource(R.string.live_guide_jump),
                    onClick = { onPick(on(LocalTime.of(hour, minute))) },
                    kind = ButtonKind.Accent,
                    modifier = Modifier.padding(horizontal = gutter(), vertical = 8.dp).testTag(LiveGuideKeys.JUMP),
                )
            }
        }
    }
}

/** «Gruppe»: all, «Meine Sender», the groups the server sends; the chosen one marked. */
@Composable
internal fun ListChoiceSheet(lists: List<LiveZapList>, chosen: LiveZapList, onPick: (LiveZapList) -> Unit, onClose: () -> Unit) {
    val title = stringResource(R.string.live_channels_group)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        Column(Modifier.fillMaxWidth().selectableGroup()) {
            for (list in lists) {
                Box(Modifier.testTag(LiveChannelsKeys.list(list))) {
                    Choice(zapListName(list), selected = listKey(list) == listKey(chosen)) { onPick(list) }
                }
            }
        }
    }
}

/** The days the guide offers: today and six more (the preview of the server, default 7 days). */
const val GUIDE_DAYS = 7

/** The span of the window of the phone (the most the server gives, 6 h): now and next fit in it. */
const val PHONE_GUIDE_SPAN_MINUTES = 360

/** Diagonal stripes over the whole area (a gap without programme data). */
internal fun DrawScope.stripes(color: Color) {
    val step = 12.dp.toPx()
    var x0 = -size.height
    while (x0 < size.width) {
        drawLine(color, Offset(x0, size.height), Offset(x0 + size.height, 0f), strokeWidth = 1.dp.toPx())
        x0 += step
    }
}

/** The stripes of a gap: the token of the web (`live.cell.gap`, ≥ 3:1 against surface.1). */
internal val GAP_STRIPE: Color = SlouchcatTokens.Color.Live.Cell.Gap

private val PRIME_TIME: LocalTime = LocalTime.of(20, 15)
private val LATE_TIME: LocalTime = LocalTime.of(22, 0)
private const val HOURS = 24
private const val QUARTER = 15
private const val MINUTES_PER_HOUR = 60
private const val SHIFT_MINUTES = 120
private const val AXIS_STEP_MINUTES = 30
private const val GRID_LEAD_MINUTES = 20L
private val GRID_DP_PER_MINUTE = 4.dp
private val GRID_HEAD = 112.dp
private val GRID_AXIS = 32.dp
private val GRID_ROW = 72.dp
private val GRID_MIN_CELL = 48.dp
