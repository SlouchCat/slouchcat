package com.slouchcat.app.tv.live

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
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
import com.slouchcat.app.tv.ui.CardShape
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvCardRow
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgrammeCard
import com.slouchcat.core.browse.live.LiveArrange
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/* LS-01, LS-02 and LS-03 of the TV app (concept 28 `14` 3.1 to 3.3; mockup `tv/js/pages.js`, `channels.js`). */

/** What LS-01 can be asked to do. */
interface LiveStartEvents {
    fun onTab(tab: LiveTab)
    fun onWatch(channel: LiveChannel, list: LiveZapList)
    fun onClearRecent()
    fun onFavorites()
    fun onRetry()

    /** An entry of «Nach Genre» (stage 2): the programme search with the genre, running now. */
    fun onGenre(genre: String) = Unit

    /** Stage 5 (`14` 3.1 «Einstiege»): «Meine Aufnahmen» (LS-08) and «Geplant» (LS-11), only with the right. */
    fun onRecordings() = Unit
    fun onScheduled() = Unit
}

/** A card of a row of LS-01: a channel, or one of the cards that act («Liste leeren», «Alle», a shortcut). */
private sealed interface StartCard {
    val key: String

    data class Channel(val channel: LiveChannel) : StartCard {
        override val key = "c-${channel.id}"
    }

    data class Action(override val key: String) : StartCard

    /** «Jetzt im Fernsehen» and «Gleich im Fernsehen» (stage 2). */
    data class Programme(val card: LiveProgrammeCard) : StartCard {
        override val key = "p-${card.channel.id}"
    }
}

/**
 * LS-01 «Live-TV-Start» of stage 1a (`14` 3.1, mockup `#/live`): the tab row, «Zuletzt gesehen»
 * with «Liste leeren», «Meine Sender» with «Alle», and the shortcuts «Alle Sender» and «Meine
 * Sender». The rows of the programme guide (Jetzt, Gleich, Nach Genre) come with stage 2. The first
 * row has the start focus; each row keeps its last card.
 */
@Composable
fun LiveStartScreen(
    state: Loadable<LiveStart>,
    server: HttpUrl?,
    events: LiveStartEvents,
    details: @Composable (ref: String, onClose: () -> Unit) -> Unit = { _, _ -> },
    now: Long = rememberNow(),
) {
    val focus = rememberFocusMemory()
    val ready = (state as? Loadable.Ready)?.value
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(top = TvDimens.safeY, bottom = TvDimens.safeY)) {
        LiveHead(
            title = stringResource(R.string.live_home_title),
            count = ready?.let { pluralCount(R.plurals.live_channels_count, it.total) },
            tab = LiveTab.Start,
            focus = focus,
            onTab = events::onTab,
            guide = ready?.guide == true,
        )
        when (state) {
            is Loadable.Ready -> StartRows(state.value, server, focus, events, now, onDetails = { open = it })
            Loadable.Empty -> EmptyState(
                SlouchcatIcon.Tv.vector,
                stringResource(R.string.live_home_empty_title),
                stringResource(R.string.live_home_empty_body),
                modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
            )
            else -> LoadableContent(
                state,
                onRetry = events::onRetry,
                modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l),
                retryModifier = Modifier.focusKey(focus, LiveKeys.RETRY),
            ) {}
        }
    }
    open?.let { ref ->
        details(ref) {
            open = null
            focus.restore()
        }
    }
    val first = ready?.let { start ->
        start.home.now?.firstOrNull()?.let { "${LiveKeys.NOW_ROW}-p-${it.channel.id}" }
            ?: start.home.soon?.firstOrNull()?.let { "${LiveKeys.SOON_ROW}-p-${it.channel.id}" }
            ?: start.home.recent.firstOrNull()?.let { "${LiveKeys.RECENT_ROW}-c-${it.id}" }
            ?: start.home.favorites.firstOrNull()?.let { "${LiveKeys.FAVORITES_ROW}-c-${it.id}" }
            ?: "links-${LiveKeys.LINK_CHANNELS}"
    }
    focus.StartFocus(
        when {
            first != null -> first
            state is Loadable.Failed -> LiveKeys.RETRY
            state is Loadable.Loading -> LiveKeys.WAIT
            else -> LiveKeys.TAB_START
        },
        state::class,
    )
}

@Composable
private fun StartRows(start: LiveStart, server: HttpUrl?, focus: FocusMemory, events: LiveStartEvents, now: Long, onDetails: (String) -> Unit) {
    val recordings = LocalLiveRecordingTab.current
    val counts = start.home.counts
    val recent = start.home.recent
    val favorites = start.home.favorites
    // A server with the guide, but without programme data for any channel: the note instead of the rows (`14` 3.1).
    if (start.noProgrammeData) {
        TvNote(stringResource(R.string.live_home_noEpg), small = true, modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l))
    }
    val favoriteIds = favorites.map { it.id }.toSet()
    val running = start.home.now.orEmpty()
    if (running.isNotEmpty()) {
        TvCardRow(
            title = stringResource(R.string.live_home_now),
            items = running.map { StartCard.Programme(it) },
            key = { it.key },
            focus = focus,
            rowKey = LiveKeys.NOW_ROW,
            modifier = Modifier.padding(top = TvDimens.l),
        ) { card, modifier ->
            val p = (card as StartCard.Programme).card
            // OK switches on, through «Meine Sender» for a favourite (`14` 3.1).
            ProgrammeCard(p, server, now, onClick = { events.onWatch(p.channel, if (p.channel.id in favoriteIds) LiveZapList.Favorites else LiveZapList.All) }, modifier = modifier)
        }
    }
    val soon = start.home.soon.orEmpty()
    if (soon.isNotEmpty()) {
        TvCardRow(
            title = stringResource(R.string.live_home_soon),
            items = soon.map { StartCard.Programme(it) },
            key = { it.key },
            focus = focus,
            rowKey = LiveKeys.SOON_ROW,
            modifier = Modifier.padding(top = TvDimens.l),
        ) { card, modifier ->
            val p = (card as StartCard.Programme).card
            // OK opens the details (the TV has no menu key, `14` 3.1).
            ProgrammeCard(p, server, now, onClick = { onDetails(p.ref) }, modifier = modifier)
        }
    }
    if (recent.isNotEmpty()) {
        TvCardRow(
            title = stringResource(R.string.live_home_recent),
            items = recent.map { StartCard.Channel(it) } + StartCard.Action(LiveKeys.CLEAR_RECENT),
            key = { it.key },
            focus = focus,
            rowKey = LiveKeys.RECENT_ROW,
            modifier = Modifier.padding(top = TvDimens.l),
        ) { card, modifier ->
            when (card) {
                is StartCard.Channel -> ChannelCard(card.channel, server, onClick = { events.onWatch(card.channel, LiveZapList.Recent) }, modifier = modifier)
                is StartCard.Action -> ActionCard(stringResource(R.string.live_home_clearRecent), null, SlouchcatIcon.Trash, events::onClearRecent, modifier.testTag(LiveKeys.CLEAR_RECENT))
                is StartCard.Programme -> Unit
            }
        }
    }
    if (favorites.isNotEmpty()) {
        TvCardRow(
            title = stringResource(R.string.live_home_favorites),
            items = favorites.map { StartCard.Channel(it) } + StartCard.Action(LiveKeys.ALL_FAVORITES),
            key = { it.key },
            focus = focus,
            rowKey = LiveKeys.FAVORITES_ROW,
            modifier = Modifier.padding(top = TvDimens.l),
        ) { card, modifier ->
            when (card) {
                is StartCard.Channel -> ChannelCard(card.channel, server, onClick = { events.onWatch(card.channel, LiveZapList.Favorites) }, modifier = modifier)
                is StartCard.Action -> ActionCard(stringResource(R.string.live_home_all), stringResource(R.string.live_home_allFavorites), SlouchcatIcon.Right, events::onFavorites, modifier.testTag(LiveKeys.ALL_FAVORITES))
                is StartCard.Programme -> Unit
            }
        }
    }
    val genres = start.home.genres.orEmpty()
    if (genres.isNotEmpty()) {
        TvCardRow(
            title = stringResource(R.string.live_home_genres),
            items = genres.map { it.name },
            key = { it },
            focus = focus,
            rowKey = LiveKeys.GENRE_ROW,
            modifier = Modifier.padding(top = TvDimens.l),
        ) { genre, modifier ->
            ControlChip(genre, SlouchcatIcon.Filter.vector, onClick = { events.onGenre(genre) }, modifier = modifier.testTag(LiveKeys.genre(genre)))
        }
    }
    TvCardRow(
        title = stringResource(R.string.live_home_entries),
        items = listOfNotNull(
            LiveKeys.LINK_GUIDE.takeIf { start.guide },
            LiveKeys.LINK_CHANNELS,
            LiveKeys.LINK_FAVORITES,
            LiveKeys.LINK_RECORDINGS.takeIf { recordings },
            LiveKeys.LINK_SCHEDULED.takeIf { recordings },
            LiveKeys.LINK_REMINDERS.takeIf { start.guide },
        ),
        key = { it },
        focus = focus,
        rowKey = "links",
        modifier = Modifier.padding(top = TvDimens.l),
    ) { link, modifier ->
        when (link) {
            LiveKeys.LINK_GUIDE -> ActionCard(stringResource(R.string.live_home_guide), stringResource(R.string.live_home_guideHint), SlouchcatIcon.Grid, { events.onTab(LiveTab.Guide) }, modifier.testTag(link))
            LiveKeys.LINK_CHANNELS -> ActionCard(stringResource(R.string.live_home_allChannels), stringResource(R.string.live_home_allChannelsHint), SlouchcatIcon.List, { events.onTab(LiveTab.Channels) }, modifier.testTag(link))
            LiveKeys.LINK_REMINDERS -> ActionCard(stringResource(R.string.live_reminders_title), stringResource(R.string.live_home_remindersHint), SlouchcatIcon.Bell, { events.onTab(LiveTab.Reminders) }, modifier.testTag(link))
            // Stage 5: «Meine Aufnahmen» with «1 läuft», «Geplant» with «3 Termine» (`LiveHome.counts`, mockup `ln-rec`, `ln-sched`).
            LiveKeys.LINK_RECORDINGS -> ActionCard(
                stringResource(R.string.live_recordings_title),
                counts?.recordingsRunning?.takeIf { it > 0 }?.let { pluralCount(R.plurals.live_home_recordingsRunning, it) } ?: stringResource(R.string.live_home_recordingsHint),
                SlouchcatIcon.Film,
                events::onRecordings,
                modifier.testTag(link),
            )
            LiveKeys.LINK_SCHEDULED -> ActionCard(
                stringResource(R.string.live_home_scheduled),
                counts?.scheduled?.let { pluralCount(R.plurals.live_home_scheduledCount, it) } ?: stringResource(R.string.live_home_scheduledHint),
                SlouchcatIcon.Clock,
                events::onScheduled,
                modifier.testTag(link),
            )
            else -> ActionCard(stringResource(R.string.live_home_favorites), stringResource(R.string.live_home_myChannelsHint), SlouchcatIcon.Heart, events::onFavorites, modifier.testTag(link))
        }
    }
}

/** A card of LS-01 that acts (`tvp-card more`, `tvp-link`): an icon, a title, a hint. */
@Composable
private fun ActionCard(title: String, hint: String?, icon: SlouchcatIcon, onClick: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val corner = RoundedCornerShape(TvDimens.radiusCard)
    val ring = RoundedCornerShape(TvDimens.radiusCard + TvDimens.Card.RingGap)
    Column(Modifier.width(TvDimens.Card.Wide)) {
        Surface(
            onClick = onClick,
            modifier = modifier
                .fillMaxWidth()
                .aspectRatio(CardShape.Wide.ratio)
                .semantics(mergeDescendants = true) { contentDescription = listOfNotNull(title, hint).joinToString(", ") },
            shape = ClickableSurfaceDefaults.shape(shape = corner),
            colors = ClickableSurfaceDefaults.colors(containerColor = c.s1, focusedContainerColor = c.s2, pressedContainerColor = c.s2),
            scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScale),
            border = ClickableSurfaceDefaults.border(
                border = Border(BorderStroke(TvDimens.borderThin, c.frame), shape = corner),
                focusedBorder = Border(BorderStroke(TvDimens.Card.Ring, c.tx), inset = -TvDimens.Card.RingGap, shape = ring),
            ),
        ) {
            Column(Modifier.fillMaxSize().padding(TvDimens.m), verticalArrangement = Arrangement.spacedBy(TvDimens.s, Alignment.CenterVertically)) {
                TvIcon(icon, TvDimens.Browse.HeadIcon, tint = c.tx2)
                Text(title, style = TvType.largeStrong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (hint != null) Text(hint, style = TvType.small, color = c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
    }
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
}

/** The menus of LS-02: the filters, a choice of one of them, the search. */
private enum class ChannelsMenu { Filters, Group, Country, Language, Search }

/**
 * LS-02 «Senderübersicht» (`14` 3.2 TV, mockup `#/live/channels`): the head with the count («3 von
 * 16 Sendern»), the search with the TV keyboard, the filters as a side menu from the right (Gruppe:
 * «Alle Sender · Meine Sender · Gruppen» since stage 1b, Land, Sprache), with a group the head of
 * the group («Schweiz · 6 Sender»), then the channels as big rows (one row = one
 * focus) with the heart at the end (→), and on the right the preview of the focused channel. OK
 * switches on, Kanal +/− moves a page of seven rows, digits jump to the channel with that number.
 * Back closes a menu first.
 */
@Composable
fun LiveChannelsScreen(ui: LiveChannelsUi, channels: Paged<LiveChannel>, server: HttpUrl?, events: LiveChannelsEvents, guide: Boolean = false) {
    val focus = rememberFocusMemory()
    var menu by rememberSaveable { mutableStateOf<ChannelsMenu?>(null) }
    // The choice the filters come back from: its entry has the focus again.
    var from by rememberSaveable { mutableStateOf<ChannelsMenu?>(null) }
    val list = rememberLazyListState()
    val scope = rememberCoroutineScope()
    var focused by remember { mutableStateOf<Long?>(null) }
    val loaded = channels.loaded
    fun focusRow(index: Int) {
        val target = loaded.getOrNull(index.coerceIn(0, (loaded.size - 1).coerceAtLeast(0))) ?: return
        scope.launch {
            list.scrollToItem(loaded.indexOf(target))
            focus.focus(LiveKeys.row(target.id))
        }
    }
    val numbers = rememberNumberInput({ loaded }) { channel -> focusRow(loaded.indexOf(channel)) }
    val query = ui.query
    Box(Modifier.fillMaxSize()) {
    Row(
        Modifier
            .fillMaxSize()
            .padding(top = TvDimens.safeY)
            .onPreviewKeyEvent { event -> channelsKey(event, numbers, loaded, focused, ::focusRow) },
    ) {
        Column(Modifier.weight(1f).fillMaxHeight()) {
            val all = ui.all
            val count = when {
                channels.items !is Loadable.Ready -> null
                query.unfiltered || all == null -> pluralCount(R.plurals.live_channels_count, channels.total)
                else -> pluralCount(R.plurals.live_channels_countOf, all, channels.total.toString())
            }
            LiveHead(stringResource(R.string.live_channels_title), count, LiveTab.Channels, focus, events::onTab, guide = guide)
            // A row that wraps: «Filter entfernen» goes below when the three chips do not fit beside the preview.
            FlowRow(
                Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l),
                horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
                verticalArrangement = Arrangement.spacedBy(TvDimens.m),
            ) {
                ControlChip(
                    if (query.text.isBlank()) stringResource(R.string.live_channels_search) else stringResource(R.string.live_channels_filters_search, query.text),
                    SlouchcatIcon.Search.vector,
                    onClick = { menu = ChannelsMenu.Search },
                    on = query.text.isNotBlank(),
                    modifier = Modifier.focusKey(focus, LiveKeys.SEARCH).testTag(LiveKeys.SEARCH),
                )
                ControlChip(
                    if (query.filters == 0) stringResource(R.string.live_channels_filters_label) else pluralCount(R.plurals.live_channels_filters_open, query.filters),
                    SlouchcatIcon.Filter.vector,
                    onClick = {
                        from = null
                        menu = ChannelsMenu.Filters
                    },
                    on = query.filters > 0,
                    menu = true,
                    modifier = Modifier.focusKey(focus, LiveKeys.FILTER).testTag(LiveKeys.FILTER),
                )
                if (!query.unfiltered) {
                    ControlChip(
                        stringResource(R.string.live_channels_noMatch_action),
                        SlouchcatIcon.Close.vector,
                        onClick = events::onClear,
                        ghost = true,
                        modifier = Modifier.focusKey(focus, LiveKeys.CLEAR).testTag(LiveKeys.CLEAR),
                    )
                }
            }
            if (query.group != null) {
                // The line stays while the list loads (no jump): the name alone until the count is known.
                val name = zapListName(ui.list)
                val known = channels.items is Loadable.Ready || channels.items == Loadable.Empty
                Text(
                    if (known) pluralCount(R.plurals.live_channels_groupHead, channels.total, name) else name,
                    style = TvType.largeStrong,
                    color = SlouchcatTheme.colors.tx,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier
                        .padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l)
                        .semantics { heading() }
                        .testTag(LiveKeys.GROUP_HEAD),
                )
            }
            when (val items = channels.items) {
                is Loadable.Ready -> ChannelList(items.value, list, server, focus, events, onFocused = { focused = it }, modifier = Modifier.weight(1f))
                Loadable.Empty -> EmptyState(
                    SlouchcatIcon.Tv.vector,
                    stringResource(if (query.unfiltered) R.string.live_channels_empty_title else R.string.live_channels_noMatch_title),
                    if (query.unfiltered) stringResource(R.string.live_channels_empty_body) else null,
                    modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
                    action = if (query.unfiltered) {
                        null
                    } else {
                        { EmptyAction(stringResource(R.string.live_channels_noMatch_action), SlouchcatIcon.Close.vector, events::onClear, Modifier.focusKey(focus, LiveKeys.EMPTY)) }
                    },
                )
                else -> LoadableContent(
                    items,
                    onRetry = events::onRetry,
                    modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l),
                    retryModifier = Modifier.focusKey(focus, LiveKeys.RETRY),
                ) {}
            }
        }
        val preview = loaded.firstOrNull { it.id == focused } ?: loaded.firstOrNull()
        if (preview != null) ChannelPreview(preview, server, Modifier.padding(end = TvDimens.safeX, bottom = TvDimens.safeY))
    }
    NumberBox(numbers, loaded, server, Modifier.align(Alignment.TopEnd).padding(top = TvDimens.safeY, end = TvDimens.safeX).testTag(LiveKeys.NUMBER))
    }
    val first = loaded.firstOrNull()
    focus.StartFocus(
        when {
            first != null -> LiveKeys.row(first.id)
            channels.items is Loadable.Loading -> LiveKeys.WAIT
            channels.items is Loadable.Failed -> LiveKeys.RETRY
            channels.items == Loadable.Empty && !query.unfiltered -> LiveKeys.EMPTY
            else -> LiveKeys.SEARCH
        },
        channels.items::class,
    )
    when (menu) {
        ChannelsMenu.Filters -> FiltersMenu(
            ui,
            start = from,
            onChoice = { choice ->
                from = choice
                menu = choice
            },
            onDismiss = {
                menu = null
                focus.restore()
            },
        )
        ChannelsMenu.Group -> ChoiceMenu(
            stringResource(R.string.live_channels_group),
            "group",
            ui.lists,
            listKey(ui.list),
            key = { listKey(it.list) },
            count = { it.count },
            name = { zapListName(it.list) },
            onPick = { option ->
                events.onList(option?.list ?: LiveZapList.All)
                menu = ChannelsMenu.Filters
            },
            onDismiss = { menu = ChannelsMenu.Filters },
            // «Alle Sender» is the first entry: no «Auswahl aufheben» (`14` LS-02).
            clearable = false,
        )
        ChannelsMenu.Country -> ChoiceMenu(
            stringResource(R.string.live_channels_country),
            "country",
            ui.countries,
            query.country,
            key = { it.`value` },
            count = { it.count },
            name = { liveCountryName(it.`value`) },
            onPick = { value ->
                events.onCountry(value?.`value`)
                menu = ChannelsMenu.Filters
            },
            onDismiss = { menu = ChannelsMenu.Filters },
        )
        ChannelsMenu.Language -> ChoiceMenu(
            stringResource(R.string.live_channels_language),
            "language",
            ui.languages,
            query.language,
            key = { it.`value` },
            count = { it.count },
            name = { liveLanguageName(it.`value`) },
            onPick = { value ->
                events.onLanguage(value?.`value`)
                menu = ChannelsMenu.Filters
            },
            onDismiss = { menu = ChannelsMenu.Filters },
        )
        ChannelsMenu.Search -> SearchMenu(
            query.text,
            onApply = { text ->
                menu = null
                events.onSearch(text)
                focus.restore()
            },
            onDismiss = {
                menu = null
                focus.restore()
            },
        )
        null -> Unit
    }
}

/** The keys of LS-02 besides the arrows: digits, OK of an entry, Kanal +/− (seven rows). */
private fun channelsKey(event: KeyEvent, numbers: NumberInput, loaded: List<LiveChannel>, focused: Long?, focusRow: (Int) -> Unit): Boolean {
    if (event.type != KeyEventType.KeyDown) return false
    digitOf(event)?.let { digit ->
        numbers.digit(digit)
        return true
    }
    val index = loaded.indexOfFirst { it.id == focused }
    return when (event.key) {
        Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> if (numbers.active) {
            numbers.commit()
            true
        } else {
            false
        }
        Key.ChannelDown, Key.PageDown -> {
            if (loaded.isNotEmpty()) focusRow(if (index < 0) 0 else index + PAGE_ROWS)
            loaded.isNotEmpty()
        }
        Key.ChannelUp, Key.PageUp -> {
            if (loaded.isNotEmpty()) focusRow(if (index < 0) 0 else index - PAGE_ROWS)
            loaded.isNotEmpty()
        }
        else -> false
    }
}

@Composable
private fun ChannelList(
    channels: List<LiveChannel>,
    state: LazyListState,
    server: HttpUrl?,
    focus: FocusMemory,
    events: LiveChannelsEvents,
    onFocused: (Long) -> Unit,
    modifier: Modifier,
) {
    LazyColumn(
        state = state,
        modifier = modifier.fillMaxWidth(),
        contentPadding = PaddingValues(start = LocalContentStart.current, end = TvDimens.l, top = TvDimens.l, bottom = TvDimens.safeY),
        verticalArrangement = Arrangement.spacedBy(TvDimens.s),
    ) {
        itemsIndexed(channels, key = { _, channel -> channel.id }) { index, channel ->
            val heart = stringResource(if (channel.favorite) R.string.live_channels_favorite_remove else R.string.live_channels_favorite_add, channel.name)
            ChannelRow(
                channel = channel,
                server = server,
                onClick = { events.onWatch(channel) },
                number = channel.number?.toString(),
                modifier = Modifier
                    .focusKey(focus, LiveKeys.row(channel.id))
                    .testTag(LiveKeys.row(channel.id))
                    .onFocusChanged {
                        if (it.isFocused) {
                            onFocused(channel.id)
                            if (index >= channels.size - NEAR_END) events.onNearEnd()
                        }
                    },
            ) {
                IconAction(
                    if (channel.favorite) SlouchcatIcon.HeartOn.vector else SlouchcatIcon.Heart.vector,
                    heart,
                    onClick = { events.onFavorite(channel) },
                    pressed = channel.favorite,
                    modifier = Modifier.focusKey(focus, LiveKeys.heart(channel.id)).testTag(LiveKeys.heart(channel.id)).onFocusChanged { if (it.hasFocus) onFocused(channel.id) },
                )
            }
        }
    }
}

/**
 * A big channel row (`ltv-row`, `14` 6.1 TV): number · logo · name · the line «Keine Programmdaten»
 * or «Gestört · Gerade nicht erreichbar»; one row is one focus, [end] (the heart) after it.
 * [current]: the channel that plays (the zap list), a frame of the accent. [held]: the row hangs at
 * the focus while arranging (LS-03, mockup `.ltv-ch.held`). It is lifted, not coloured: the light
 * ground of the focus at its own size, an outer ring with a gap and the sign ↑↓ instead of its
 * place, so it never looks like a favourite, the chosen tab or «Fertig», which carry the accent.
 */
@Composable
fun ChannelRow(
    channel: LiveChannel,
    server: HttpUrl?,
    onClick: () -> Unit,
    number: String?,
    modifier: Modifier = Modifier,
    held: Boolean = false,
    current: Boolean = false,
    label: String? = null,
    end: @Composable () -> Unit = {},
) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusMenuItem)
    val said = label ?: (channel.number?.let { stringResource(R.string.live_channels_watchNumber, it.toString(), channel.name) } ?: stringResource(R.string.live_channels_watch, channel.name))
    val line = channelLine(channel)
    var focused by remember { mutableStateOf(false) }
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
        Surface(
            onClick = onClick,
            modifier = modifier
                .weight(1f)
                .heightIn(min = TvDimens.Browse.ProfileRow)
                .onFocusChanged { focused = it.isFocused }
                // A lifted row: a ring outside it with a gap (the card focus of the TV app), never the accent.
                .then(if (held) Modifier.drawBehind { liftRing(c.tx) } else Modifier)
                .semantics(mergeDescendants = true) {
                    contentDescription = "$said, $line"
                    if (held) stateDescription = said
                },
            shape = ClickableSurfaceDefaults.shape(shape = shape),
            colors = ClickableSurfaceDefaults.colors(
                containerColor = when {
                    held -> c.tx
                    current -> c.s2
                    else -> c.s1
                },
                contentColor = if (held) c.bg else c.tx,
                focusedContainerColor = c.tx,
                focusedContentColor = c.bg,
                pressedContainerColor = c.tx,
                pressedContentColor = c.bg,
            ),
            border = ClickableSurfaceDefaults.border(
                border = Border(BorderStroke(TvDimens.borderThick, if (current) c.accent else Color.Transparent), shape = shape),
                focusedBorder = Border(BorderStroke(TvDimens.borderThick, if (current) c.accent else c.tx), shape = shape),
            ),
            // A lifted row keeps its size: the ring outside it stays clear of the rows beside it and of the heart.
            scale = ClickableSurfaceDefaults.scale(focusedScale = if (held) 1f else TvMotion.focusScaleSmall),
        ) {
            Row(
                Modifier.fillMaxWidth().padding(horizontal = TvDimens.m, vertical = TvDimens.s),
                horizontalArrangement = Arrangement.spacedBy(TvDimens.l),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(Modifier.width(TvDimens.Browse.HeadIcon + TvDimens.s)) {
                    if (held) TvIcon(SlouchcatIcon.Sort, TvDimens.Browse.Icon) else Text(number.orEmpty(), style = TvType.largeStrong, maxLines = 1)
                }
                ChannelLogo(channel, server, TvDimens.Browse.ProfileAvatar)
                Column(Modifier.weight(1f)) {
                    Text(channel.name, style = TvType.largeStrong, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    // On the light ground of the focus the line takes the dark ink of the row (mockup `.is-f`).
                    StateLine(channel, ink = if (focused || held) c.bg else null)
                }
            }
        }
        end()
    }
}

/** The ring of a lifted row ([ChannelRow] `held`): [TvDimens.Card.RingGap] outside its bounds, [TvDimens.Card.Ring] wide. */
private fun DrawScope.liftRing(color: Color) {
    val gap = TvDimens.Card.RingGap.toPx()
    val ring = TvDimens.Card.Ring.toPx()
    val out = gap + ring / 2
    val radius = TvDimens.radiusMenuItem.toPx() + out
    drawRoundRect(
        color = color,
        topLeft = Offset(-out, -out),
        size = Size(size.width + 2 * out, size.height + 2 * out),
        cornerRadius = CornerRadius(radius, radius),
        style = Stroke(width = ring),
    )
}

/** The preview of the focused channel on the right (`ltv-prev`): logo, number and name, country and language, now. */
@Composable
private fun ChannelPreview(channel: LiveChannel, server: HttpUrl?, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    Column(
        modifier
            .width(TvDimens.Settings.Pane)
            .padding(top = TvDimens.Browse.HeadHeight + TvDimens.xl)
            .background(c.s1, RoundedCornerShape(TvDimens.radiusPanel))
            .padding(horizontal = TvDimens.Settings.PanePadX, vertical = TvDimens.Settings.PanePadY)
            .semantics(mergeDescendants = true) { },
        verticalArrangement = Arrangement.spacedBy(TvDimens.s),
    ) {
        ChannelLogo(channel, server, TvDimens.Settings.Avatar)
        Text(channelTitle(channel), style = TvType.h2, maxLines = 2, overflow = TextOverflow.Ellipsis)
        val origin = listOfNotNull(channel.country?.let { liveCountryName(it) }, channel.language?.let { liveLanguageName(it) })
        if (origin.isNotEmpty()) Text(origin.joinToString(stringResource(R.string.format_separator)), style = TvType.body, color = c.tx2)
        StatusNote(channel)
        Text(stringResource(R.string.live_epg_now).uppercase(), style = TvType.section, color = c.tx2, modifier = Modifier.padding(top = TvDimens.s))
        val running = channel.now
        if (running == null) {
            Text(stringResource(R.string.live_epg_none), style = TvType.large, color = c.tx2)
        } else {
            // Since stage 2: now and next (`14` LS-02 «Jetzt · Danach»).
            Text(running.title, style = TvType.largeStrong, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
            Text(programmeRange(running), style = TvType.body, color = c.tx2)
            channel.next?.let { next ->
                Text(stringResource(R.string.live_epg_next).uppercase(), style = TvType.section, color = c.tx2, modifier = Modifier.padding(top = TvDimens.s))
                Text(next.title, style = TvType.large, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(stringResource(R.string.live_epg_from, clockText(next.start)), style = TvType.body, color = c.tx2)
            }
        }
    }
}

/**
 * The filters of LS-02 (`ltv02FilterHtml`): Gruppe («Alle Sender · Meine Sender · Gruppen», one
 * facet, `14` LS-02), Land and Sprache open their choice.
 */
@Composable
private fun FiltersMenu(ui: LiveChannelsUi, start: ChannelsMenu?, onChoice: (ChannelsMenu) -> Unit, onDismiss: () -> Unit) {
    val initial = remember { FocusRequester() }
    val query = ui.query
    // The focus starts on the entry the choice came back from, else on the first one.
    val first = if (start == ChannelsMenu.Country || start == ChannelsMenu.Language) start else ChannelsMenu.Group
    fun Modifier.startFocus(entry: ChannelsMenu) = if (entry == first) focusRequester(initial) else this
    TvSideMenu(stringResource(R.string.live_channels_filters_label), onDismiss = onDismiss, initialFocus = initial) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            TvMenuItem(
                stringResource(R.string.live_channels_group),
                onClick = { onChoice(ChannelsMenu.Group) },
                icon = SlouchcatIcon.List.vector,
                subtitle = zapListName(ui.list),
                modifier = Modifier.startFocus(ChannelsMenu.Group).testTag(LiveKeys.filter("group")),
            )
            TvMenuItem(
                stringResource(R.string.live_channels_country),
                onClick = { onChoice(ChannelsMenu.Country) },
                icon = SlouchcatIcon.Globe.vector,
                subtitle = query.country?.let { liveCountryName(it) },
                modifier = Modifier.startFocus(ChannelsMenu.Country).testTag(LiveKeys.filter("country")),
            )
            TvMenuItem(
                stringResource(R.string.live_channels_language),
                onClick = { onChoice(ChannelsMenu.Language) },
                icon = SlouchcatIcon.Audio.vector,
                subtitle = query.language?.let { liveLanguageName(it) },
                modifier = Modifier.startFocus(ChannelsMenu.Language).testTag(LiveKeys.filter("language")),
            )
        }
        TvButton(
            stringResource(R.string.live_channels_filters_done),
            onClick = onDismiss,
            icon = SlouchcatIcon.Check.vector,
            kind = TvButtonKind.Primary,
            modifier = Modifier.padding(top = TvDimens.Menu.ActionsTop).testTag(LiveKeys.filter("done")),
        )
    }
}

/**
 * The choice of the group facet, a country or a language with its counts; [clearable]: «Auswahl
 * aufheben» first. The chosen one ([chosen] is its [key]) has the focus; a chosen value the list
 * no longer holds (a search hides its channels) leaves it on the first entry.
 */
@Composable
private fun <T> ChoiceMenu(
    title: String,
    tag: String,
    values: List<T>,
    chosen: String?,
    key: (T) -> String,
    count: (T) -> Int?,
    name: @Composable (T) -> String,
    onPick: (T?) -> Unit,
    onDismiss: () -> Unit,
    clearable: Boolean = true,
) {
    val initial = remember { FocusRequester() }
    val start = chosen?.takeIf { c -> values.any { key(it) == c } } ?: if (clearable) null else values.firstOrNull()?.let(key)
    TvSideMenu(title, onDismiss = onDismiss, initialFocus = initial) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            if (clearable) {
                TvMenuItem(
                    stringResource(R.string.live_channels_filters_clear),
                    onClick = { onPick(null) },
                    chevron = false,
                    selected = chosen == null,
                    modifier = Modifier.testTag(LiveKeys.option(tag, null)).then(if (start == null) Modifier.focusRequester(initial) else Modifier),
                )
            }
            if (values.isEmpty()) Text(stringResource(R.string.live_channels_filters_none), style = TvType.body, color = SlouchcatTheme.colors.tx2)
            for (value in values) {
                val id = key(value)
                TvMenuItem(
                    name(value),
                    onClick = { onPick(value) },
                    subtitle = count(value)?.let { pluralCount(R.plurals.live_channels_count, it) },
                    chevron = false,
                    selected = chosen == id,
                    modifier = Modifier.testTag(LiveKeys.option(tag, id)).then(if (start == id) Modifier.focusRequester(initial) else Modifier),
                )
            }
        }
    }
}

/** The search for channels: the keyboard of the TV's search, «Anzeigen» searches (name or number). */
@Composable
private fun SearchMenu(initial: String, onApply: (String) -> Unit, onDismiss: () -> Unit) {
    var text by rememberSaveable { mutableStateOf(initial) }
    val keys = rememberFocusMemory()
    val mode = rememberTypingMode()
    TvSideMenu(stringResource(R.string.live_channels_search), onDismiss = onDismiss, initialFocus = keys.requester(TYPING_START)) {
        TvTyping(
            text,
            onText = { text = it },
            onClear = { text = "" },
            focus = keys,
            mode = mode,
            placeholder = stringResource(R.string.live_channels_searchPlaceholder),
            modifier = Modifier.fillMaxWidth().hardwareTyping(mode, { text }) { text = it },
            hint = null,
        )
        TvButton(
            stringResource(R.string.tv_library_show),
            onClick = { onApply(text) },
            icon = SlouchcatIcon.Search.vector,
            kind = TvButtonKind.Primary,
            modifier = Modifier.padding(top = TvDimens.l).testTag(LiveKeys.SEARCH_APPLY),
        )
    }
}

/** What LS-03 can be asked to do. */
interface LiveFavoritesEvents {
    fun onTab(tab: LiveTab)
    fun onArrange()
    fun onPick(channel: LiveChannel)

    /** ↑ (-1) or ↓ (+1) with a row hanging; `false` at the end of the list. */
    fun onMove(direction: Int): Boolean
    fun onCancelMove()
    fun onRemove(channel: LiveChannel)
    fun onWatch(channel: LiveChannel)
    fun onChannels()
    fun onRetry()
}

/**
 * LS-03 «Meine Sender» (`14` 3.3 TV, mockup `#/live/channels/favorites`): the favourites in the
 * profile's order, the heart (→) removes one. «Ordnen»: OK picks a row up (it hangs at the focus),
 * ↑ and ↓ move it, each step saved at once, OK puts it down, Back puts the order before back; Back
 * without a hanging row ends arranging. The position is said («SRF 1, Platz 2 von 5»).
 */
@Composable
fun LiveFavoritesScreen(state: Loadable<List<LiveChannel>>, arrange: LiveArrange?, server: HttpUrl?, events: LiveFavoritesEvents, guide: Boolean = false) {
    val c = SlouchcatTheme.colors
    val focus = rememberFocusMemory()
    val list = rememberLazyListState()
    val favorites = (state as? Loadable.Ready)?.value.orEmpty()
    val held = arrange?.held
    BackHandler(enabled = arrange != null) { if (held != null) events.onCancelMove() else events.onArrange() }
    Column(
        Modifier
            .fillMaxSize()
            .padding(top = TvDimens.safeY)
            .onPreviewKeyEvent { event ->
                if (event.type != KeyEventType.KeyDown || held == null) return@onPreviewKeyEvent false
                when (event.key) {
                    Key.DirectionUp, Key.DirectionDown -> {
                        events.onMove(if (event.key == Key.DirectionUp) -1 else 1)
                        // The row moves under the focus: the focus stays on it.
                        focus.focus(LiveKeys.row(held))
                        true
                    }
                    // Nothing else while a row hangs (no heart, no tab).
                    Key.DirectionLeft, Key.DirectionRight -> true
                    else -> false
                }
            },
    ) {
        LiveHead(
            stringResource(R.string.live_favorites_title),
            if (favorites.isEmpty()) null else pluralCount(R.plurals.live_channels_count, favorites.size),
            LiveTab.Channels,
            focus,
            events::onTab,
            guide = guide,
        )
        when (state) {
            is Loadable.Ready -> {
                Row(
                    Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l),
                    horizontalArrangement = Arrangement.spacedBy(TvDimens.l),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TvButton(
                        stringResource(if (arrange == null) R.string.live_favorites_order else R.string.live_favorites_done),
                        onClick = events::onArrange,
                        icon = if (arrange == null) SlouchcatIcon.Sort.vector else SlouchcatIcon.Check.vector,
                        kind = if (arrange == null) TvButtonKind.Standard else TvButtonKind.Primary,
                        modifier = Modifier.focusKey(focus, LiveKeys.ARRANGE).testTag(LiveKeys.ARRANGE),
                    )
                    // While arranging the keys are said beside «Fertig» (mockup `tvp-hint`).
                    if (arrange != null) Text(stringResource(R.string.live_tv_arrangeHint), style = TvType.body, color = c.tx2)
                }
                LazyColumn(
                    state = list,
                    modifier = Modifier.weight(1f).fillMaxWidth(),
                    contentPadding = PaddingValues(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l, bottom = TvDimens.safeY),
                    verticalArrangement = Arrangement.spacedBy(TvDimens.s),
                ) {
                    itemsIndexed(state.value, key = { _, channel -> channel.id }) { index, channel ->
                        val position = stringResource(R.string.live_favorites_position, favorites.size, channel.name, (index + 1).toString())
                        ChannelRow(
                            channel = channel,
                            server = server,
                            onClick = { if (arrange != null) events.onPick(channel) else events.onWatch(channel) },
                            number = if (arrange != null) (index + 1).toString() else channel.number?.toString(),
                            held = held == channel.id,
                            label = if (arrange != null) position else null,
                            modifier = Modifier.focusKey(focus, LiveKeys.row(channel.id)).testTag(LiveKeys.row(channel.id)),
                        ) {
                            IconAction(
                                SlouchcatIcon.HeartOn.vector,
                                stringResource(R.string.live_favorites_remove, channel.name),
                                onClick = { events.onRemove(channel) },
                                pressed = true,
                                enabled = held == null,
                                modifier = Modifier.focusKey(focus, LiveKeys.heart(channel.id)).testTag(LiveKeys.heart(channel.id)),
                            )
                        }
                    }
                }
            }
            Loadable.Empty -> EmptyState(
                SlouchcatIcon.Heart.vector,
                stringResource(R.string.live_favorites_empty_title),
                stringResource(R.string.live_favorites_empty_body),
                modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
                action = { EmptyAction(stringResource(R.string.live_favorites_empty_action), SlouchcatIcon.List.vector, events::onChannels, Modifier.focusKey(focus, LiveKeys.EMPTY).testTag(LiveKeys.EMPTY)) },
            )
            else -> LoadableContent(
                state,
                onRetry = events::onRetry,
                modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l),
                retryModifier = Modifier.focusKey(focus, LiveKeys.RETRY),
            ) {}
        }
    }
    val first = favorites.firstOrNull()
    focus.StartFocus(
        when {
            first != null -> LiveKeys.row(first.id)
            state == Loadable.Empty -> LiveKeys.EMPTY
            state is Loadable.Failed -> LiveKeys.RETRY
            else -> LiveKeys.WAIT
        },
        state::class,
    )
}

/** Kanal +/− on LS-02 moves this many rows (mockup: seven). */
private const val PAGE_ROWS = 7
private const val NEAR_END = 8
