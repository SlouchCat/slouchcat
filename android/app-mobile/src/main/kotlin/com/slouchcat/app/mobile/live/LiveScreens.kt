package com.slouchcat.app.mobile.live

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import com.slouchcat.app.mobile.audio.Choice
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.media.MediaEmpty
import com.slouchcat.app.mobile.media.PagingFooter
import com.slouchcat.app.mobile.media.RowHeader
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.app.mobile.shell.ShellTopBar
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgrammeCard
import com.slouchcat.core.browse.live.LiveArrange
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.ListRow
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SectionTitle
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatSnackbarHost
import com.slouchcat.core.design.SlouchcatTextField
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay
import okhttp3.HttpUrl

/** What LS-01 can be asked to do. */
interface LiveStartEvents {
    fun onTab(tab: LiveTab)
    fun onWatch(channel: LiveChannel, list: LiveZapList)
    fun onClearRecent()
    fun onFavorites()
    fun onRetry()

    /** A card of «Gleich im Fernsehen»: the details (stage 2). */
    fun onOpen(ref: String) = Unit

    /** A chip of «Nach Genre»: the programme search of the genre, «Wann: Jetzt» (stage 2). */
    fun onGenre(genre: String) = Unit

    /** Stage 5: «Meine Aufnahmen» (LS-08). */
    fun onRecordings() = Unit

    /** Stage 5: «Geplant» (LS-11). */
    fun onScheduled() = Unit

    /** Stage 5: the notice of the warnings (LS-12). */
    fun onWarnings() = Unit
}

/** What LS-02 can be asked to do. */
interface LiveChannelsEvents {
    fun onTab(tab: LiveTab)
    fun onSearch(text: String)
    fun onCountry(code: String?)
    fun onLanguage(code: String?)

    /** An entry of «Gruppe»: every channel, «Meine Sender» or a group (stage 1b). */
    fun onList(list: LiveZapList)
    fun onClear()
    fun onFavorite(channel: LiveChannel)
    fun onWatch(channel: LiveChannel)
    fun onNearEnd()
    fun onRetry()

    /** «Senderprogramm» of the menu ⋯ (stage 2). */
    fun onChannelProgramme(channel: LiveChannel) = Unit

    /** «Details zu …» of what runs now, from the menu ⋯ (stage 2). */
    fun onDetails(ref: String) = Unit
}

/** What LS-03 can be asked to do. */
interface LiveFavoritesEvents {
    fun onTab(tab: LiveTab)

    /** «Ordnen» and «Fertig». */
    fun onArrange()

    /** «Nach oben» (-1) or «Nach unten» (+1) on [channel] while arranging; saved at once. */
    fun onStep(channel: LiveChannel, direction: Int)
    fun onRemove(channel: LiveChannel)
    fun onWatch(channel: LiveChannel)
    fun onChannels()
    fun onRetry()
}

/**
 * The frame of a page of the area: the bar of the shell with [title] and [end], the chip row (with
 * Programm and Erinnerungen on a server with the guide, [guide]), the content, the messages.
 */
@Composable
internal fun LivePage(
    title: String,
    tab: LiveTab?,
    onTab: (LiveTab) -> Unit,
    snackbar: SnackbarHostState,
    modifier: Modifier = Modifier,
    end: String? = null,
    guide: Boolean = false,
    actions: @Composable () -> Unit = {},
    content: @Composable () -> Unit,
) {
    val c = SlouchcatTheme.colors
    Box(modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            ShellTopBar(title) {
                if (end != null) Text(end, style = SlouchcatType.caption, color = c.tx2, maxLines = 1, modifier = Modifier.padding(end = 8.dp))
                actions()
            }
            LiveTabs(tab, onTab, Modifier.padding(bottom = 8.dp), guide = guide)
            content()
        }
        SlouchcatSnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter))
    }
}

/**
 * LS-01 «Live-TV-Start» (concept 28 `14` 3.1; mockup `handy` `#/live`): since stage 2 on a server
 * with the programme guide «Jetzt im Fernsehen» (a card switches on) and «Gleich im Fernsehen» (a
 * card opens the details), then «Zuletzt gesehen» with «Liste leeren», «Meine Sender» with «Alle»
 * (both with what runs now), «Nach Genre» (the search of the genre, now), the shortcuts «Alle
 * Sender», «Meine Sender», «Programmzeitschrift» and «Erinnerungen» as a 2 × 2 grid. A server
 * whose channels have no programme data says so instead of the rows of the guide. A channel card
 * switches on; the zap list is the row it came from. Without channels «Noch keine Sender».
 */
@Composable
fun LiveStartScreen(
    state: Loadable<LiveStart>,
    server: HttpUrl?,
    events: LiveStartEvents,
    snackbar: SnackbarHostState = SnackbarHostState(),
) {
    val ready = (state as? Loadable.Ready)?.value
    LivePage(
        title = stringResource(R.string.live_home_title),
        tab = LiveTab.Start,
        onTab = events::onTab,
        snackbar = snackbar,
        end = ready?.let { pluralCount(R.plurals.live_channels_count, it.total) },
        guide = ready?.guide == true,
    ) {
        when (state) {
            is Loadable.Ready -> StartContent(state.value, server, events)
            Loadable.Empty -> MediaEmpty(stringResource(R.string.live_home_empty_title), body = stringResource(R.string.live_home_empty_body), icon = SlouchcatIcon.Tv)
            else -> LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {}
        }
    }
}

@Composable
private fun StartContent(start: LiveStart, server: HttpUrl?, events: LiveStartEvents) {
    val recent = start.home.recent
    val favorites = start.home.favorites
    val guide = start.guide && !start.noProgrammeData
    val running = start.home.now.orEmpty().takeIf { guide }.orEmpty()
    val soon = start.home.soon.orEmpty().takeIf { guide }.orEmpty()
    val genres = start.home.genres.orEmpty().takeIf { guide }.orEmpty().sortedByDescending { it.count }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
        if (start.guide && start.noProgrammeData) {
            item("noEpg") { Note(stringResource(R.string.live_home_noEpg), Modifier.padding(horizontal = gutter(), vertical = 8.dp)) }
        }
        // Stage 5 (`14` 3.1 item 2): the band only when appointments have warnings; the server sends
        // the counts only with the right «Aufnahmen».
        val counts = start.home.counts
        if (counts != null && counts.warnings > 0) {
            item("warnings") {
                Column(Modifier.padding(horizontal = gutter(), vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Note(com.slouchcat.app.mobile.media.pluralCount(R.plurals.live_home_warnings, counts.warnings), warning = true)
                    SlouchcatButton(
                        stringResource(R.string.live_recordings_warnings_open),
                        onClick = events::onWarnings,
                        kind = ButtonKind.Secondary,
                        small = true,
                        leadingIcon = SlouchcatIcon.Alert,
                        modifier = Modifier.testTag(LiveStartKeys.WARNINGS),
                    )
                }
            }
        }
        if (running.isNotEmpty()) {
            item("now") {
                Column {
                    RowHeader(stringResource(R.string.live_home_now), onShowAll = null)
                    ProgrammeCardRow(running, server) { card -> events.onWatch(card.channel, LiveZapList.All) }
                }
            }
        }
        if (soon.isNotEmpty()) {
            item("soon") {
                Column {
                    RowHeader(stringResource(R.string.live_home_soon), onShowAll = null)
                    ProgrammeCardRow(soon, server) { card -> events.onOpen(card.ref) }
                }
            }
        }
        if (recent.isNotEmpty()) {
            item("recent") {
                Column {
                    Row(
                        Modifier.fillMaxWidth().padding(start = gutter(), end = gutter() - 8.dp, top = 12.dp, bottom = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            stringResource(R.string.live_home_recent),
                            style = SlouchcatType.strong.copy(fontSize = 19.sp, lineHeight = 24.sp),
                            color = SlouchcatTheme.colors.tx,
                            modifier = Modifier.weight(1f).padding(vertical = 8.dp).semantics { heading() },
                        )
                        SlouchcatButton(stringResource(R.string.live_home_clearRecent), onClick = events::onClearRecent, kind = ButtonKind.Ghost, small = true)
                    }
                    CardRow(recent, server) { events.onWatch(it, LiveZapList.Recent) }
                }
            }
        }
        if (favorites.isNotEmpty()) {
            item("favorites") {
                Column {
                    RowHeader(stringResource(R.string.live_home_favorites), onShowAll = events::onFavorites)
                    CardRow(favorites, server) { events.onWatch(it, LiveZapList.Favorites) }
                }
            }
        }
        if (genres.isNotEmpty()) {
            item("genres") {
                Column {
                    RowHeader(stringResource(R.string.live_home_genres), onShowAll = null)
                    val label = stringResource(R.string.live_home_genres)
                    FlowRow(
                        Modifier.fillMaxWidth().padding(horizontal = gutter()).semantics { contentDescription = label },
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        for (genre in genres) {
                            SlouchcatChip(genre.name, selected = false, onClick = { events.onGenre(genre.name) }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveStartKeys.genre(genre.name)))
                        }
                    }
                }
            }
        }
        item("entries") {
            Column {
                RowHeader(stringResource(R.string.live_home_entries), onShowAll = null)
                // `14` 3.1 Handy: the shortcuts as a 2 × 2 grid; Programmzeitschrift and Erinnerungen on a server with the guide.
                Row(Modifier.fillMaxWidth().padding(horizontal = gutter()), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    LiveShortcut(
                        stringResource(R.string.live_home_allChannels),
                        stringResource(R.string.live_home_allChannelsHint),
                        SlouchcatIcon.List,
                        onClick = { events.onTab(LiveTab.Channels) },
                        modifier = Modifier.weight(1f),
                    )
                    LiveShortcut(
                        stringResource(R.string.live_home_favorites),
                        stringResource(R.string.live_home_myChannelsHint),
                        SlouchcatIcon.Heart,
                        onClick = events::onFavorites,
                        modifier = Modifier.weight(1f),
                    )
                }
                // Stage 5: «Meine Aufnahmen · 1 läuft» and «Geplant · 5 Termine», only with the counts (the right).
                if (counts != null) {
                    Row(Modifier.fillMaxWidth().padding(horizontal = gutter()).padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        LiveShortcut(
                            stringResource(R.string.live_recordings_title),
                            if (counts.recordingsRunning > 0) {
                                com.slouchcat.app.mobile.media.pluralCount(R.plurals.live_home_recordingsRunning, counts.recordingsRunning)
                            } else {
                                stringResource(R.string.live_home_recordingsHint)
                            },
                            RecordingIcons.Record,
                            onClick = events::onRecordings,
                            modifier = Modifier.weight(1f).testTag(LiveStartKeys.RECORDINGS),
                        )
                        LiveShortcut(
                            stringResource(R.string.live_home_scheduled),
                            if (counts.scheduled > 0) {
                                com.slouchcat.app.mobile.media.pluralCount(R.plurals.live_home_scheduledCount, counts.scheduled)
                            } else {
                                stringResource(R.string.live_home_scheduledHint)
                            },
                            SlouchcatIcon.Clock,
                            onClick = events::onScheduled,
                            modifier = Modifier.weight(1f).testTag(LiveStartKeys.SCHEDULED),
                        )
                    }
                }
                if (start.guide) {
                    Row(Modifier.fillMaxWidth().padding(horizontal = gutter()).padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        LiveShortcut(
                            stringResource(R.string.live_home_guide),
                            stringResource(R.string.live_home_guideHint),
                            SlouchcatIcon.Clock,
                            onClick = { events.onTab(LiveTab.Guide) },
                            modifier = Modifier.weight(1f).testTag(LiveStartKeys.GUIDE),
                        )
                        LiveShortcut(
                            stringResource(R.string.live_reminders_title),
                            stringResource(R.string.live_home_remindersHint),
                            SlouchcatIcon.Bell,
                            onClick = { events.onTab(LiveTab.Reminders) },
                            modifier = Modifier.weight(1f).testTag(LiveStartKeys.REMINDERS),
                        )
                    }
                }
            }
        }
    }
}

/** Test tags of LS-01. */
object LiveStartKeys {
    const val GUIDE = "live-start-guide"
    const val REMINDERS = "live-start-reminders"
    const val RECORDINGS = "live-start-recordings"
    const val SCHEDULED = "live-start-scheduled"
    const val WARNINGS = "live-start-warnings"

    fun genre(name: String) = "live-start-genre-$name"
}

@Composable
private fun ProgrammeCardRow(cards: List<LiveProgrammeCard>, server: HttpUrl?, onClick: (LiveProgrammeCard) -> Unit) {
    LazyRow(
        contentPadding = PaddingValues(horizontal = gutter()),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        modifier = Modifier.fillMaxWidth().padding(bottom = 4.dp),
    ) {
        items(cards, key = { it.ref }) { card -> ProgrammeCard(card, server, onClick = { onClick(card) }) }
    }
}

@Composable
private fun CardRow(channels: List<LiveChannel>, server: HttpUrl?, onWatch: (LiveChannel) -> Unit) {
    LazyRow(
        contentPadding = PaddingValues(horizontal = gutter()),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        modifier = Modifier.fillMaxWidth().padding(bottom = 4.dp),
    ) {
        items(channels, key = { it.id }) { channel -> ChannelCard(channel, server, onWatch = { onWatch(channel) }) }
    }
}

/**
 * LS-02 «Senderübersicht» (concept 28 `14` 3.2, stage 1a without now and next; mockup `handy`
 * `#/live/channels`, pattern `RadioScreen`): the count in the bar, the search in name and number,
 * «Filter (n)» as a sheet (LD-09: Gruppe «Alle Sender · Meine Sender · Gruppen», Land, Sprache),
 * the active filters as chips, with a group the head of the group
 * («Schweiz · 6 Sender»), the channels as two-line rows with the heart. A tap switches the channel
 * on; the zap list is the filtered list, a group alone zaps through the group (`14` 4.8).
 */
@Composable
fun LiveChannelsScreen(
    ui: LiveChannelsUi,
    channels: Paged<LiveChannel>,
    server: HttpUrl?,
    events: LiveChannelsEvents,
    snackbar: SnackbarHostState = SnackbarHostState(),
    initialFilterSheet: Boolean = false,
    guide: Boolean = false,
) {
    var sheet by rememberSaveable { mutableStateOf(initialFilterSheet) }
    var menu by rememberSaveable { mutableStateOf<Long?>(null) }
    val query = ui.query
    val all = ui.all
    val count = when {
        channels.items !is Loadable.Ready -> null
        query.unfiltered || all == null -> pluralCount(R.plurals.live_channels_count, channels.total)
        else -> pluralCount(R.plurals.live_channels_countOf, all, channels.total.toString())
    }
    LivePage(stringResource(R.string.live_channels_title), LiveTab.Channels, events::onTab, snackbar, end = count, guide = guide) {
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
            item("tools") { ChannelTools(ui, events, onFilters = { sheet = true }) }
            if (query.group != null) {
                // The head of the group (mockup `.sec` «Gruppe Schweiz · 6 Sender»); while the list loads the name alone, the line stays.
                item("group") {
                    val name = zapListName(ui.list)
                    val known = channels.items is Loadable.Ready || channels.items == Loadable.Empty
                    SectionTitle(if (known) pluralCount(R.plurals.live_channels_groupHead, channels.total, name) else name, Modifier.testTag(LiveChannelsKeys.GROUP_HEAD))
                }
            }
            when (val items = channels.items) {
                is Loadable.Ready -> {
                    items(items.value, key = { it.id }) { channel ->
                        ChannelRow(
                            channel,
                            server,
                            onWatch = { events.onWatch(channel) },
                            onFavorite = { events.onFavorite(channel) },
                            busy = channel.id in ui.busy,
                            onMenu = if (guide) ({ menu = channel.id }) else null,
                        )
                        HorizontalDivider(color = SlouchcatTheme.colors.line)
                    }
                    item("more") {
                        LaunchedEffect(items.value.size) { events.onNearEnd() }
                        Box(Modifier.padding(horizontal = gutter())) { PagingFooter(channels.more, onRetry = events::onNearEnd) }
                    }
                }
                Loadable.Empty -> item("empty") {
                    if (query.unfiltered) {
                        MediaEmpty(stringResource(R.string.live_channels_empty_title), body = stringResource(R.string.live_channels_empty_body), icon = SlouchcatIcon.Tv)
                    } else {
                        MediaEmpty(stringResource(R.string.live_channels_noMatch_title), icon = SlouchcatIcon.Filter, actionLabel = stringResource(R.string.live_channels_noMatch_action), action = events::onClear)
                    }
                }
                else -> item("state") { LoadableContent(items, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
            }
        }
    }
    if (sheet) FilterSheet(ui, channels, events, onClose = { sheet = false })
    val chosen = menu?.let { id -> (channels.items as? Loadable.Ready)?.value?.firstOrNull { it.id == id } }
    if (chosen != null) ChannelMenuSheet(chosen, events, onClose = { menu = null })
}

/**
 * The menu ⋯ of a channel row (`14` LS-02, mockup `channels.js` `chMenu`): «Senderprogramm»,
 * «Details zu …» of what runs now (with programme data), «… zu Meine Sender» or «… aus Meine
 * Sender»; «Schliessen».
 */
@Composable
private fun ChannelMenuSheet(channel: LiveChannel, events: LiveChannelsEvents, onClose: () -> Unit) {
    val title = channelTitle(channel)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        ListRow(stringResource(R.string.live_programme_channelProgramme), icon = SlouchcatIcon.List, onClick = {
            onClose()
            events.onChannelProgramme(channel)
        }, modifier = Modifier.testTag(LiveChannelsKeys.MENU_PROGRAMME))
        channel.now?.let { running ->
            ListRow(stringResource(R.string.live_programme_details, running.title), icon = SlouchcatIcon.Info, subtitle = programmeRange(running), onClick = {
                onClose()
                events.onDetails(running.ref)
            }, modifier = Modifier.testTag(LiveChannelsKeys.MENU_DETAILS))
        }
        ListRow(
            stringResource(if (channel.favorite) R.string.live_channels_favorite_remove else R.string.live_channels_favorite_add, channel.name),
            icon = if (channel.favorite) SlouchcatIcon.HeartOn else SlouchcatIcon.Heart,
            onClick = {
                onClose()
                events.onFavorite(channel)
            },
            modifier = Modifier.testTag(LiveChannelsKeys.MENU_FAVORITE),
        )
        SheetActions {
            SlouchcatButton(stringResource(R.string.common_close), onClick = onClose, kind = ButtonKind.Ghost, modifier = Modifier.weight(1f))
        }
    }
}

/** The search and «Filter (n)», below them the active filters (`ActiveFilters` of the phone). */
@Composable
private fun ChannelTools(ui: LiveChannelsUi, events: LiveChannelsEvents, onFilters: () -> Unit) {
    val query = ui.query
    var text by rememberSaveable { mutableStateOf(query.text) }
    // The search follows the typing after a short pause (as the radio); an empty field at once.
    LaunchedEffect(text) {
        if (text.trim() == query.text.trim()) return@LaunchedEffect
        if (text.isNotBlank()) delay(SEARCH_PAUSE_MS)
        events.onSearch(text)
    }
    // «Filter entfernen» empties the field too.
    LaunchedEffect(query.text) { if (query.text.isEmpty() && text.isNotBlank() && query.unfiltered) text = "" }
    Column(Modifier.fillMaxWidth().padding(horizontal = gutter()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            SlouchcatTextField(
                value = text,
                onValueChange = { text = it },
                label = stringResource(R.string.live_channels_search),
                placeholder = stringResource(R.string.live_channels_searchPlaceholder),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(onSearch = { events.onSearch(text) }),
                trailing = if (text.isEmpty()) {
                    null
                } else {
                    { SlouchcatIconButton(SlouchcatIcon.Close, stringResource(R.string.app_radio_searchClear), onClick = { text = "" }) }
                },
                modifier = Modifier.weight(1f),
            )
        }
        val filters = query.filters
        SlouchcatChip(
            if (filters == 0) stringResource(R.string.live_channels_filters_label) else pluralCount(R.plurals.live_channels_filters_open, filters),
            selected = filters > 0,
            onClick = onFilters,
            icon = SlouchcatIcon.Filter,
            trailingIcon = SlouchcatIcon.Down,
            modifier = Modifier.heightIn(min = 48.dp),
        )
        if (filters > 0) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                // The entry of «Gruppe» (a group or «Meine Sender»); × goes back to all channels.
                if (ui.list != LiveZapList.All) ActiveFilter(zapListName(ui.list)) { events.onList(LiveZapList.All) }
                query.country?.let { code -> ActiveFilter(liveCountryName(code)) { events.onCountry(null) } }
                query.language?.let { code -> ActiveFilter(liveLanguageName(code)) { events.onLanguage(null) } }
                SlouchcatChip(stringResource(R.string.live_channels_filters_reset), selected = false, onClick = events::onClear, modifier = Modifier.heightIn(min = 48.dp))
            }
        }
    }
}

/** One active filter: a marked chip with ×; a tap removes it («Filter Schweiz entfernen»). */
@Composable
private fun ActiveFilter(label: String, onRemove: () -> Unit) {
    val description = stringResource(R.string.live_channels_filters_remove, label)
    SlouchcatChip(
        label,
        selected = true,
        onClick = onRemove,
        trailingIcon = SlouchcatIcon.Close,
        modifier = Modifier.heightIn(min = 48.dp).semantics { contentDescription = description },
    )
}

/**
 * LD-09 «Filter» of the phone (`14` 5.9): «Gruppe» first, one facet (`14` LS-02: «Alle Sender ·
 * Meine Sender · Gruppen», the groups in the order of the administration, only those the server
 * sends, `docs/dev/VERTRAEGLICHKEIT.md`), each with its count like the TV; then «Land» and
 * «Sprache» by their counts; every choice applies at once, «N Sender zeigen» closes, «Alle Filter
 * entfernen» clears. Back and a tap outside close it.
 */
@Composable
private fun FilterSheet(ui: LiveChannelsUi, channels: Paged<LiveChannel>, events: LiveChannelsEvents, onClose: () -> Unit) {
    val title = stringResource(R.string.live_channels_filters_label)
    val query = ui.query
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        val group = stringResource(R.string.live_channels_group)
        SectionTitle(group)
        Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = group }) {
            val chosen = listKey(ui.list)
            for (option in ui.lists) {
                // The radio row of the sheets (`Choice`, as «Land» of the radio).
                Box(Modifier.testTag(LiveChannelsKeys.list(option.list))) {
                    Choice(
                        zapListName(option.list),
                        selected = listKey(option.list) == chosen,
                        detail = option.count?.let { pluralCount(R.plurals.live_channels_count, it) },
                    ) { events.onList(option.list) }
                }
            }
        }
        SectionTitle(stringResource(R.string.live_channels_country))
        FacetChips(ui.countries.map { it.`value` }, query.country, { liveCountryName(it) }, events::onCountry)
        SectionTitle(stringResource(R.string.live_channels_language))
        FacetChips(ui.languages.map { it.`value` }, query.language, { liveLanguageName(it) }, events::onLanguage)
        SheetActions {
            SlouchcatButton(stringResource(R.string.live_channels_filters_reset), onClick = events::onClear, kind = ButtonKind.Ghost, enabled = !query.unfiltered, modifier = Modifier.weight(1f))
            val show = if (channels.items is Loadable.Ready || channels.items is Loadable.Empty) {
                pluralCount(R.plurals.live_channels_filters_show, channels.total)
            } else {
                stringResource(R.string.live_channels_filters_done)
            }
            SlouchcatButton(show, onClick = onClose, modifier = Modifier.weight(1f))
        }
    }
}

/**
 * The values of a facet as chips in the order given: [all] first («Alle»), the chosen one marked.
 * [chosenElsewhere]: a value is chosen that [values] no longer lists, so [all] is not marked.
 */
@Composable
private fun <T> FacetChips(
    values: List<T>,
    chosen: T?,
    name: @Composable (T) -> String,
    onPick: (T?) -> Unit,
    all: String = stringResource(R.string.live_home_all),
    chosenElsewhere: Boolean = chosen != null,
) {
    if (values.isEmpty() && !chosenElsewhere) {
        Text(stringResource(R.string.live_channels_filters_none), style = SlouchcatType.caption, color = SlouchcatTheme.colors.tx3, modifier = Modifier.padding(horizontal = gutter()))
        return
    }
    FlowRow(Modifier.fillMaxWidth().padding(horizontal = gutter()), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SlouchcatChip(all, selected = !chosenElsewhere, onClick = { onPick(null) }, modifier = Modifier.heightIn(min = 48.dp))
        for (value in values) {
            SlouchcatChip(
                name(value),
                selected = chosen == value,
                onClick = { onPick(if (chosen == value) null else value) },
                modifier = Modifier.heightIn(min = 48.dp),
            )
        }
    }
}

/**
 * LS-03 «Meine Sender» (concept 28 `14` 3.3; mockup `handy` `#/live/channels/favorites`): the
 * favourites in the profile's order with the heart; «Ordnen» gives each row «Nach oben», «Nach
 * unten», «Entfernen» (no drag needed), each step is saved at once; «Fertig» ends it. Empty: «Noch
 * keine Lieblingssender» and «Zu den Sendern».
 */
@Composable
fun LiveFavoritesScreen(
    state: Loadable<List<LiveChannel>>,
    arrange: LiveArrange?,
    server: HttpUrl?,
    events: LiveFavoritesEvents,
    snackbar: SnackbarHostState = SnackbarHostState(),
    guide: Boolean = false,
) {
    val c = SlouchcatTheme.colors
    val list = (state as? Loadable.Ready)?.value.orEmpty()
    LivePage(
        title = stringResource(R.string.live_favorites_title),
        tab = LiveTab.Channels,
        onTab = events::onTab,
        snackbar = snackbar,
        end = if (list.isEmpty()) null else pluralCount(R.plurals.live_channels_count, list.size),
        guide = guide,
    ) {
        when (state) {
            is Loadable.Ready -> LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
                item("tools") {
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 4.dp),
                        horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.End),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        SlouchcatButton(stringResource(R.string.live_home_allChannels), onClick = events::onChannels, kind = ButtonKind.Ghost, small = true)
                        val arranging = arrange != null
                        SlouchcatButton(
                            stringResource(if (arranging) R.string.live_favorites_done else R.string.live_favorites_order),
                            onClick = events::onArrange,
                            kind = if (arranging) ButtonKind.Primary else ButtonKind.Secondary,
                            small = true,
                            leadingIcon = if (arranging) SlouchcatIcon.Check else SlouchcatIcon.Sort,
                        )
                    }
                }
                if (arrange != null) {
                    itemsIndexed(state.value, key = { _, channel -> channel.id }) { index, channel ->
                        ArrangeRow(channel, index, state.value.size, server, events)
                        HorizontalDivider(color = c.line)
                    }
                } else {
                    items(state.value, key = { it.id }) { channel ->
                        ChannelRow(channel, server, onWatch = { events.onWatch(channel) }, onFavorite = { events.onRemove(channel) })
                        HorizontalDivider(color = c.line)
                    }
                }
            }
            Loadable.Empty -> MediaEmpty(
                stringResource(R.string.live_favorites_empty_title),
                body = stringResource(R.string.live_favorites_empty_body),
                icon = SlouchcatIcon.Heart,
                actionLabel = stringResource(R.string.live_favorites_empty_action),
                action = events::onChannels,
            )
            else -> LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {}
        }
    }
}

/** A row while arranging (`hp-ordrow`): place, logo, name; up, down, remove. The ends cannot move further. */
@Composable
private fun ArrangeRow(channel: LiveChannel, index: Int, count: Int, server: HttpUrl?, events: LiveFavoritesEvents) {
    val c = SlouchcatTheme.colors
    Row(
        Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(start = gutter(), end = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text((index + 1).toString(), style = SlouchcatType.label, color = c.tx2, modifier = Modifier.widthIn(min = 28.dp))
        ChannelLogo(channel, server)
        Text(channel.name, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        SlouchcatIconButton(SlouchcatIcon.Up, stringResource(R.string.live_favorites_moveUp, channel.name), onClick = { events.onStep(channel, -1) }, enabled = index > 0)
        SlouchcatIconButton(SlouchcatIcon.Down, stringResource(R.string.live_favorites_moveDown, channel.name), onClick = { events.onStep(channel, 1) }, enabled = index < count - 1)
        SlouchcatIconButton(SlouchcatIcon.Close, stringResource(R.string.live_favorites_remove, channel.name), onClick = { events.onRemove(channel) })
    }
}

/** The test tags of LS-02. */
object LiveChannelsKeys {
    const val GROUP_HEAD = "live-channels-group-head"
    const val MENU_PROGRAMME = "live-channel-menu-programme"
    const val MENU_DETAILS = "live-channel-menu-details"
    const val MENU_FAVORITE = "live-channel-menu-favorite"

    /** The button ⋯ of a channel row. */
    fun menu(channelId: Long) = "live-channel-menu-$channelId"

    /** An entry of «Gruppe» in LD-09. */
    fun list(list: LiveZapList) = "live-channels-list-${listKey(list)}"
}

/** The key of an entry of «Gruppe»: one per group, all and «Meine Sender». */
fun listKey(list: LiveZapList): String = when (list) {
    LiveZapList.Favorites -> "fav"
    is LiveZapList.Group -> "g${list.id}"
    else -> "all"
}

/** The pause after the last key before the search runs (as the radio). */
private const val SEARCH_PAUSE_MS = 300L
