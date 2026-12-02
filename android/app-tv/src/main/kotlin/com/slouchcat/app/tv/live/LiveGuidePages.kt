package com.slouchcat.app.tv.live

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.ControlChip
import com.slouchcat.app.tv.browse.EmptyAction
import com.slouchcat.app.tv.browse.EmptyState
import com.slouchcat.app.tv.browse.IconAction
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.common.LoadableContent
import com.slouchcat.app.tv.search.TYPING_START
import com.slouchcat.app.tv.search.TvTyping
import com.slouchcat.app.tv.search.hardwareTyping
import com.slouchcat.app.tv.search.rememberTypingMode
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDialog
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.browse.live.LiveDayUi
import com.slouchcat.core.browse.live.LiveSearchUi
import com.slouchcat.core.browse.live.ProgrammeTime
import com.slouchcat.core.browse.live.brief
import com.slouchcat.core.browse.live.blocked
import com.slouchcat.core.browse.live.timeAt
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LIVE_REMINDER_LEADS
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl
import java.time.LocalDate
import java.time.ZoneId

/* LS-05 Programmsuche, LS-15 Senderprogramm and LS-13 Erinnerungen of the TV app (concept 28 `14` 3.5, 3.13, 3.15; mockup `tv/js/pages.js`, `pages-3.js`). */

/** What LS-05 can be asked to do. */
interface LiveSearchEvents {
    fun onTab(tab: LiveTab)
    fun onText(text: String)
    fun onWhen(whenStarts: LiveWhen)
    fun onGenre(genre: String?)
    fun onList(list: LiveZapList)
    fun onWatch(channel: LiveChannel)
    fun onRetry()
}

private enum class SearchMenu { Text, When, Genre, Group }

/**
 * LS-05 «Programmsuche» on the TV (`14` 3.5 TV, mockup `#/live/guide/search`): the field with the TV
 * keyboard (titles and episode titles), «Wann», «Genre», «Gruppe» as side menus; the hits by day,
 * a running one with «Einschalten» after it; OK on a hit opens its details as a side menu
 * ([details]). Before a title or a genre: «Gib einen Titel ein oder wähle ein Genre.»; channels
 * without programme data are named («Für 2 Sender gibt es keine Programmdaten.»).
 */
@Composable
fun LiveSearchScreen(
    ui: LiveSearchUi,
    server: HttpUrl?,
    events: LiveSearchEvents,
    details: @Composable (ref: String, onClose: () -> Unit) -> Unit,
    now: Long = rememberNow(),
) {
    val c = SlouchcatTheme.colors
    val focus = rememberFocusMemory()
    var menu by rememberSaveable { mutableStateOf<SearchMenu?>(null) }
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    val query = ui.query
    val hits = ((ui.result as? Loadable.Ready)?.value?.items).orEmpty()
    LazyColumn(
        Modifier.fillMaxSize(),
        state = rememberLazyListState(),
        contentPadding = PaddingValues(top = TvDimens.safeY, bottom = TvDimens.safeY),
        verticalArrangement = Arrangement.spacedBy(TvDimens.s),
    ) {
        item(key = "head") {
            Column {
                LiveHead(stringResource(R.string.live_search_title), null, LiveTab.Guide, focus, events::onTab, guide = true)
                FlowRow(
                    Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l, bottom = TvDimens.m),
                    horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
                    verticalArrangement = Arrangement.spacedBy(TvDimens.m),
                ) {
                    ControlChip(
                        query.text.ifBlank { stringResource(R.string.live_search_field) },
                        SlouchcatIcon.Search.vector,
                        onClick = { menu = SearchMenu.Text },
                        on = query.text.isNotBlank(),
                        modifier = Modifier.focusKey(focus, SearchKeys.FIELD).testTag(SearchKeys.FIELD),
                    )
                    ControlChip(whenName(query.whenStarts), SlouchcatIcon.Clock.vector, onClick = { menu = SearchMenu.When }, menu = true, modifier = Modifier.focusKey(focus, SearchKeys.WHEN).testTag(SearchKeys.WHEN))
                    ControlChip(
                        query.genres.firstOrNull() ?: stringResource(R.string.live_search_allGenres),
                        SlouchcatIcon.Filter.vector,
                        onClick = { menu = SearchMenu.Genre },
                        menu = true,
                        on = query.genres.isNotEmpty(),
                        modifier = Modifier.focusKey(focus, SearchKeys.GENRE).testTag(SearchKeys.GENRE),
                    )
                    ControlChip(zapListName(query.list), SlouchcatIcon.List.vector, onClick = { menu = SearchMenu.Group }, menu = true, on = query.list != LiveZapList.All, modifier = Modifier.focusKey(focus, SearchKeys.GROUP).testTag(SearchKeys.GROUP))
                }
            }
        }
        val result = ui.result
        when {
            result == null -> item(key = "start") {
                TvNote(stringResource(R.string.live_search_start), icon = SlouchcatIcon.Search.vector, modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX))
            }
            result is Loadable.Ready -> {
                val page = result.value
                if (page.missingEpgChannels > 0) item(key = "missing") {
                    TvNote(pluralCount(R.plurals.live_search_missing, page.missingEpgChannels), icon = SlouchcatIcon.Info.vector, small = true, modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX))
                }
                if (page.items.isEmpty()) {
                    item(key = "none") { TvNote(stringResource(R.string.live_search_none), modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX)) }
                }
                var day: LocalDate? = null
                for (hit in page.items) {
                    val brief = hit.brief()
                    val hitDay = java.time.Instant.ofEpochMilli(hit.start).atZone(ZoneId.systemDefault()).toLocalDate()
                    if (hitDay != day) {
                        day = hitDay
                        item(key = "day-$hitDay") { DayHead(hit.start) }
                    }
                    item(key = hit.ref) {
                        ProgrammeRow(
                            brief,
                            hit.channel,
                            server,
                            now,
                            onClick = { open = hit.ref },
                            modifier = Modifier.focusKey(focus, SearchKeys.hit(hit.ref)).testTag(SearchKeys.hit(hit.ref)),
                            outer = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
                        ) {
                            if (brief.timeAt(now) == ProgrammeTime.Running) {
                                WatchAction(brief, onClick = { events.onWatch(hit.channel) }, modifier = Modifier.focusKey(focus, SearchKeys.watch(hit.ref)).testTag(SearchKeys.watch(hit.ref)))
                            }
                        }
                    }
                }
            }
            else -> item(key = "state") {
                LoadableContent(result, onRetry = events::onRetry, modifier = Modifier.padding(start = LocalContentStart.current), retryModifier = Modifier.focusKey(focus, LiveKeys.RETRY)) {}
            }
        }
    }
    focus.StartFocus(hits.firstOrNull()?.let { SearchKeys.hit(it.ref) } ?: SearchKeys.FIELD, ui.result?.let { it::class })
    when (menu) {
        SearchMenu.Text -> TypingMenu(query.text, onApply = { text ->
            menu = null
            events.onText(text)
            focus.restore()
        }, onDismiss = { menu = null; focus.restore() })
        SearchMenu.When -> PickMenu(stringResource(R.string.live_search_when), LiveWhen.entries, query.whenStarts, { whenName(it) }, { it.name }) {
            menu = null
            (it as? LiveWhen)?.let(events::onWhen)
            focus.restore()
        }
        SearchMenu.Genre -> PickMenu(stringResource(R.string.live_search_genre), listOf<String?>(null) + ui.genres, query.genres.firstOrNull(), { it ?: stringResource(R.string.live_search_allGenres) }, { it ?: "all" }) { picked ->
            menu = null
            if (picked !== NOTHING) events.onGenre(picked as String?)
            focus.restore()
        }
        SearchMenu.Group -> PickMenu(stringResource(R.string.live_channels_group), ui.lists, query.list, { zapListName(it) }, { listKey(it) }) {
            menu = null
            (it as? LiveZapList)?.let(events::onList)
            focus.restore()
        }
        null -> Unit
    }
    open?.let { ref ->
        details(ref) {
            open = null
            focus.restore()
        }
    }
}

/** Nothing picked (Back in a menu whose values include `null`). */
private val NOTHING = Any()

/** «Heute», «Morgen» or the date as the head of the hits of a day. */
@Composable
private fun DayHead(ms: Long) {
    Text(
        dayText(ms),
        style = TvType.largeStrong,
        color = SlouchcatTheme.colors.tx,
        modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.m).semantics { heading() },
    )
}

@Composable
private fun whenName(whenStarts: LiveWhen): String = when (whenStarts) {
    LiveWhen.Now -> stringResource(R.string.live_guide_jumpNow)
    LiveWhen.Today -> stringResource(R.string.live_guide_today)
    LiveWhen.Tomorrow -> stringResource(R.string.live_guide_tomorrow)
    LiveWhen.Week -> stringResource(R.string.live_search_week)
}

/** A side menu of one choice; [onPick] gets the value, or [NOTHING] / `null` on Back. */
@Composable
private fun <T> PickMenu(title: String, values: List<T>, chosen: T, name: @Composable (T) -> String, key: (T) -> String, onPick: (Any?) -> Unit) {
    val first = remember { FocusRequester() }
    val start = if (chosen in values) chosen else values.firstOrNull()
    val hasNull = values.any { it == null }
    TvSideMenu(title, onDismiss = { onPick(if (hasNull) NOTHING else null) }, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            for (value in values) {
                TvMenuItem(
                    name(value),
                    onClick = { onPick(value) },
                    chevron = false,
                    selected = value == chosen,
                    modifier = Modifier.testTag(SearchKeys.option(key(value))).then(if (value == start) Modifier.focusRequester(first) else Modifier),
                )
            }
        }
    }
}

/** The field of the search with the TV keyboard, «Anzeigen» searches. */
@Composable
private fun TypingMenu(initial: String, onApply: (String) -> Unit, onDismiss: () -> Unit) {
    var text by rememberSaveable { mutableStateOf(initial) }
    val keys = rememberFocusMemory()
    val mode = rememberTypingMode()
    TvSideMenu(stringResource(R.string.live_search_field), onDismiss = onDismiss, initialFocus = keys.requester(TYPING_START)) {
        TvTyping(
            text,
            onText = { text = it },
            onClear = { text = "" },
            focus = keys,
            mode = mode,
            placeholder = stringResource(R.string.live_search_placeholder),
            modifier = Modifier.fillMaxWidth().hardwareTyping(mode, { text }) { text = it },
            hint = null,
        )
        TvButton(
            stringResource(R.string.tv_library_show),
            onClick = { onApply(text) },
            icon = SlouchcatIcon.Search.vector,
            kind = TvButtonKind.Primary,
            modifier = Modifier.padding(top = TvDimens.l).testTag(SearchKeys.APPLY),
        )
    }
}

/** What LS-15 can be asked to do. */
interface LiveDayEvents {
    fun onTab(tab: LiveTab)
    fun onDay(day: LocalDate)
    fun onWatch(channel: LiveChannel)
    fun onFavorite()
    fun onRetry()
}

/**
 * LS-15 «Senderprogramm» on the TV (`14` 3.15, mockup `#/live/guide/channel/:id`): logo, number and
 * name, «Einschalten» and the heart; the days (today and the next six) as buttons; the programmes
 * of the day from 00:00, the running one marked and with the start focus (which scrolls the head
 * away: the rows say the status of the channel themselves), past ones on a quieter ground, gaps
 * as rows of their own («20:00–24:00 · Keine Programmdaten»). Without programme data:
 * «Für diesen Sender gibt es keine Programmdaten.» and «Einschalten». OK on a programme opens its
 * details ([details]).
 */
@Composable
fun LiveDayScreen(
    ui: LiveDayUi,
    server: HttpUrl?,
    events: LiveDayEvents,
    details: @Composable (ref: String, onClose: () -> Unit) -> Unit,
    now: Long = rememberNow(),
) {
    val c = SlouchcatTheme.colors
    val focus = rememberFocusMemory()
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    val list = rememberLazyListState()
    val channel = ui.channel
    val day = (ui.programme as? Loadable.Ready)?.value
    val entries = day?.propertyEntries.orEmpty()
    val blocked = channel?.blocked == true
    val running = entries.mapNotNull { it.programme }.firstOrNull { it.timeAt(now) == ProgrammeTime.Running }
        ?: entries.mapNotNull { it.programme }.firstOrNull { it.timeAt(now) == ProgrammeTime.Future }
    LazyColumn(
        Modifier.fillMaxSize(),
        state = list,
        contentPadding = PaddingValues(top = TvDimens.safeY, bottom = TvDimens.safeY),
        verticalArrangement = Arrangement.spacedBy(TvDimens.s),
    ) {
        item(key = "head") {
            Column {
                LiveHead(channel?.let { channelTitle(it) } ?: stringResource(R.string.live_programme_channelProgramme), null, LiveTab.Guide, focus, events::onTab, guide = true)
                // Above «Einschalten»: why the channel does not play (as on the phone).
                if (channel != null) StatusNote(channel, Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l))
                Row(
                    Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l),
                    horizontalArrangement = Arrangement.spacedBy(TvDimens.l),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (channel != null) {
                        ChannelLogo(channel, server, TvDimens.Browse.ProfileAvatar)
                        TvButton(stringResource(R.string.live_reminder_switchOn), onClick = { events.onWatch(channel) }, icon = SlouchcatIcon.Play.vector, kind = if (blocked) TvButtonKind.Standard else TvButtonKind.Primary, modifier = Modifier.focusKey(focus, DayKeys.WATCH).testTag(DayKeys.WATCH))
                        IconAction(
                            if (channel.favorite) SlouchcatIcon.HeartOn.vector else SlouchcatIcon.Heart.vector,
                            stringResource(if (channel.favorite) R.string.live_channels_favorite_remove else R.string.live_channels_favorite_add, channel.name),
                            onClick = events::onFavorite,
                            pressed = channel.favorite,
                            enabled = !ui.favoriteBusy,
                            modifier = Modifier.focusKey(focus, DayKeys.HEART).testTag(DayKeys.HEART),
                        )
                    }
                }
                FlowRow(
                    Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l, bottom = TvDimens.m),
                    horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
                    verticalArrangement = Arrangement.spacedBy(TvDimens.m),
                ) {
                    val zone = ZoneId.systemDefault()
                    for (d in ui.days) {
                        ControlChip(
                            dayText(d.atStartOfDay(zone).toInstant().toEpochMilli(), ui.days.first()),
                            SlouchcatIcon.Grid.vector,
                            onClick = { events.onDay(d) },
                            on = d == ui.day,
                            modifier = Modifier.focusKey(focus, DayKeys.day(d)).testTag(DayKeys.day(d)),
                        )
                    }
                }
            }
        }
        when (val state = ui.programme) {
            is Loadable.Ready -> {
                val value = state.value
                if (value.epgStale == true) value.epgAsOf?.let { asOf ->
                    item(key = "stale") { TvNote(stringResource(R.string.live_epg_stale, dayText(asOf) + " " + clockText(asOf)), small = true, modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX)) }
                }
                if (!value.hasEpg || value.propertyEntries.none { it.programme != null }) {
                    item(key = "none") {
                        TvNote(
                            stringResource(if (!value.hasEpg) R.string.live_channelProgramme_noEpg else R.string.live_channelProgramme_noDay),
                            modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
                        )
                    }
                } else {
                    dayEntries(value.propertyEntries, channel, server, now, focus) { open = it }
                }
            }
            else -> item(key = "state") {
                LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(start = LocalContentStart.current), retryModifier = Modifier.focusKey(focus, LiveKeys.RETRY)) {}
            }
        }
    }
    LaunchedEffect(running?.ref) {
        val index = entries.indexOfFirst { it.programme?.ref == running?.ref }
        // Item 0 is the head; the running row a little below the top, the day buttons in sight when it is early.
        if (running != null && index >= 0) list.scrollToItem((index + 1 - DAY_LEAD).coerceAtLeast(0))
    }
    // Without a programme to start on: «Einschalten», or the day for a channel that waits for its
    // confirmation or whose source is off.
    focus.StartFocus(running?.let { DayKeys.row(it.ref) } ?: if (blocked) DayKeys.day(ui.day) else DayKeys.WATCH, ui.programme::class, ui.day)
    open?.let { ref ->
        details(ref) {
            open = null
            focus.restore()
        }
    }
}

private fun LazyListScope.dayEntries(
    entries: List<com.slouchcat.core.api.generated.models.LiveDayEntry>,
    channel: LiveChannel?,
    server: HttpUrl?,
    now: Long,
    focus: FocusMemory,
    onOpen: (String) -> Unit,
) {
    items(entries, key = { it.programme?.ref ?: "gap-${it.gapFrom}" }) { entry ->
        val p = entry.programme
        if (p != null) {
            ProgrammeRow(p, null, server, now, onClick = { onOpen(p.ref) }, modifier = Modifier.focusKey(focus, DayKeys.row(p.ref)).testTag(DayKeys.row(p.ref)), of = channel, outer = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX))
        } else {
            val from = entry.gapFrom
            val to = entry.gapTo
            if (from != null && to != null) {
                Text(
                    stringResource(R.string.live_epg_range, clockText(from), clockText(to)) + stringResource(R.string.format_separator) + stringResource(R.string.live_epg_none),
                    style = TvType.body,
                    color = SlouchcatTheme.colors.tx2,
                    modifier = Modifier.padding(start = LocalContentStart.current + TvDimens.m, top = TvDimens.xs, bottom = TvDimens.xs),
                )
            }
        }
    }
}

/** What LS-13 can be asked to do. */
interface LiveRemindersEvents {
    fun onTab(tab: LiveTab)
    fun onOpen(reminder: LiveReminder)
    fun onChange(reminder: LiveReminder, lead: LiveReminderLead)
    fun onRemove(reminder: LiveReminder)
    fun onGuide()
    fun onRetry()
}

/**
 * LS-13 «Erinnerungen» on the TV (`14` 3.13, mockup `#/live/reminders`): by day, each row time ·
 * channel · title · «Erinnert 5 Min. vorher» (a moved one «Zeit geändert», an unclear one «Laut
 * früherem Programm»), after it «Ändern» (LD-05 for the lead) and «Entfernen». OK on a row opens
 * the details ([details]). Empty: «Keine Erinnerungen» with «Zum Programm».
 */
@Composable
fun LiveRemindersScreen(
    state: Loadable<List<LiveReminder>>,
    server: HttpUrl?,
    events: LiveRemindersEvents,
    details: @Composable (ref: String, onClose: () -> Unit) -> Unit,
    now: Long = rememberNow(),
) {
    val focus = rememberFocusMemory()
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    var changing by rememberSaveable { mutableStateOf<String?>(null) }
    val reminders = (state as? Loadable.Ready)?.value.orEmpty()
    LazyColumn(
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(top = TvDimens.safeY, bottom = TvDimens.safeY),
        verticalArrangement = Arrangement.spacedBy(TvDimens.s),
    ) {
        item(key = "head") {
            LiveHead(
                stringResource(R.string.live_reminders_title),
                reminders.takeIf { it.isNotEmpty() }?.let { pluralCount(R.plurals.live_reminders_count, it.size) },
                LiveTab.Reminders,
                focus,
                events::onTab,
                guide = true,
            )
        }
        when (state) {
            is Loadable.Ready -> {
                var day: LocalDate? = null
                for (reminder in state.value) {
                    val d = java.time.Instant.ofEpochMilli(reminder.programme.start).atZone(ZoneId.systemDefault()).toLocalDate()
                    if (d != day) {
                        day = d
                        item(key = "day-$d") { DayHead(reminder.programme.start) }
                    }
                    item(key = reminder.id) { ReminderRow(reminder, server, now, focus, events, onOpen = { open = reminder.programme.ref }, onChange = { changing = reminder.id }) }
                }
            }
            Loadable.Empty -> item(key = "empty") {
                EmptyState(
                    SlouchcatIcon.Bell.vector,
                    stringResource(R.string.live_reminders_empty_title),
                    stringResource(R.string.live_reminders_empty_body),
                    modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
                    action = { EmptyAction(stringResource(R.string.live_programme_toGuide), SlouchcatIcon.Grid.vector, events::onGuide, Modifier.focusKey(focus, LiveKeys.EMPTY).testTag(LiveKeys.EMPTY)) },
                )
            }
            else -> item(key = "state") {
                LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l), retryModifier = Modifier.focusKey(focus, LiveKeys.RETRY)) {}
            }
        }
    }
    focus.StartFocus(
        when {
            reminders.isNotEmpty() -> RemindersKeys.row(reminders.first().id)
            state == Loadable.Empty -> LiveKeys.EMPTY
            state is Loadable.Failed -> LiveKeys.RETRY
            else -> LiveKeys.TAB_REMINDERS
        },
        state::class,
    )
    val change = reminders.firstOrNull { it.id == changing }
    if (change != null) {
        LeadDialog(change, onPick = { lead ->
            changing = null
            events.onChange(change, lead)
            focus.restore()
        }, onDismiss = { changing = null; focus.restore() })
    }
    open?.let { ref ->
        details(ref) {
            open = null
            focus.restore()
        }
    }
}

@Composable
private fun ReminderRow(reminder: LiveReminder, server: HttpUrl?, now: Long, focus: FocusMemory, events: LiveRemindersEvents, onOpen: () -> Unit, onChange: () -> Unit) {
    val note = when (reminder.matchState) {
        LiveReminder.MatchState.MOVED_AUTO -> stringResource(R.string.live_reminders_moved)
        LiveReminder.MatchState.AMBIGUOUS -> stringResource(R.string.live_reminders_ambiguous)
        else -> stringResource(R.string.live_reminders_reminds, leadText(reminder.leadMinutes))
    }
    ProgrammeRow(
        reminder.programme,
        reminder.channel,
        server,
        now,
        onClick = onOpen,
        note = note,
        modifier = Modifier.focusKey(focus, RemindersKeys.row(reminder.id)).testTag(RemindersKeys.row(reminder.id)),
        outer = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.m), verticalAlignment = Alignment.CenterVertically) {
            // Text buttons (`14` 3.13 «Ändern», «Entfernen»); the screen reader names the programme.
            val change = stringResource(R.string.live_reminders_editLabel, reminder.programme.title)
            val remove = stringResource(R.string.live_reminders_removeLabel, reminder.programme.title)
            TvButton(
                stringResource(R.string.live_reminders_edit),
                onClick = onChange,
                icon = SlouchcatIcon.Clock.vector,
                kind = TvButtonKind.Ghost,
                small = true,
                modifier = Modifier.focusKey(focus, RemindersKeys.change(reminder.id)).testTag(RemindersKeys.change(reminder.id)).semantics { contentDescription = change },
            )
            TvButton(
                stringResource(R.string.live_reminders_remove),
                onClick = { events.onRemove(reminder) },
                icon = SlouchcatIcon.Trash.vector,
                kind = TvButtonKind.Ghost,
                small = true,
                modifier = Modifier.focusKey(focus, RemindersKeys.remove(reminder.id)).testTag(RemindersKeys.remove(reminder.id)).semantics { contentDescription = remove },
            )
        }
    }
}

/** LD-05 from the list: only the lead (removing is the trash of the row). */
@Composable
private fun LeadDialog(reminder: LiveReminder, onPick: (LiveReminderLead) -> Unit, onDismiss: () -> Unit) {
    val first = remember { FocusRequester() }
    TvDialog(stringResource(R.string.live_reminder_edit), onDismiss = onDismiss, initialFocus = first) {
        Text(reminder.programme.title, style = TvType.largeStrong, color = SlouchcatTheme.colors.tx)
        Text(listOf(programmeWhen(reminder.programme), reminder.channel.name).joinToString(stringResource(R.string.format_separator)), style = TvType.body, color = SlouchcatTheme.colors.tx2)
        Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            for (lead in LIVE_REMINDER_LEADS) {
                TvMenuItem(
                    leadText(lead, standard = true),
                    onClick = { onPick(lead) },
                    subtitle = stringResource(R.string.live_reminder_at, clockText(reminder.programme.start - lead.value * MINUTE_MS)),
                    chevron = false,
                    selected = lead == reminder.leadMinutes,
                    modifier = Modifier.testTag(RemindersKeys.lead(lead)).then(if (lead == reminder.leadMinutes) Modifier.focusRequester(first) else Modifier),
                )
            }
        }
    }
}

/** Focus keys and test tags of LS-05. */
object SearchKeys {
    const val FIELD = "search-field"
    const val WHEN = "search-when"
    const val GENRE = "search-genre"
    const val GROUP = "search-group"
    const val APPLY = "search-apply"
    fun hit(ref: String) = "search-hit-$ref"
    fun watch(ref: String) = "search-watch-$ref"
    fun option(key: String) = "search-option-$key"
}

/** Focus keys and test tags of LS-15. */
object DayKeys {
    const val WATCH = "day-watch"
    const val HEART = "day-heart"
    fun day(day: LocalDate) = "day-$day"
    fun row(ref: String) = "day-row-$ref"
}

/** Focus keys and test tags of LS-13. */
object RemindersKeys {
    fun row(id: String) = "reminder-$id"
    fun change(id: String) = "reminder-change-$id"
    fun remove(id: String) = "reminder-remove-$id"
    fun lead(lead: LiveReminderLead) = "reminder-lead-${lead.value}"
}

private const val MINUTE_MS = 60_000L

private const val DAY_LEAD = 2
