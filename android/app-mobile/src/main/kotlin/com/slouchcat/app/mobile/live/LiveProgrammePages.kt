package com.slouchcat.app.mobile.live

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.audio.Choice
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.media.MediaEmpty
import com.slouchcat.app.mobile.media.MediaImage
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeFlag
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.browse.live.LiveChannelStatus
import com.slouchcat.core.browse.live.LiveDayUi
import com.slouchcat.core.browse.live.LiveSearchUi
import com.slouchcat.core.browse.live.ProgrammeTime
import com.slouchcat.core.browse.live.brief
import com.slouchcat.core.browse.live.blocked
import com.slouchcat.core.browse.live.blocks
import com.slouchcat.core.browse.live.progressAt
import com.slouchcat.core.browse.live.status
import com.slouchcat.core.browse.live.statusAt
import com.slouchcat.core.browse.live.timeAt
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SectionTitle
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatSnackbarHost
import com.slouchcat.core.design.SlouchcatTextField
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.TopBar
import com.slouchcat.core.design.gutter
import com.slouchcat.core.design.isWideLayout
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.DEFAULT_REMINDER_LEAD
import com.slouchcat.core.media.data.LIVE_REMINDER_LEADS
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import com.slouchcat.core.browse.live.LiveRecordMark
import com.slouchcat.core.browse.live.recordMark
import com.slouchcat.core.browse.live.seriesMark
import kotlinx.coroutines.delay
import okhttp3.HttpUrl
import java.time.LocalDate

/*
 * The pages of the programme guide beside LS-04 in the phone app (concept 28 stage 2, `14` 3.5,
 * 3.6, 3.13, 3.15; mockup `handy/js/pages.js`): the programme search, the details of a programme,
 * the programme of a channel and the reminders. The server decides what a profile sees and which
 * actions a programme offers (rule 12).
 */

/** A page of its own with the bar «Zurück» (search, details, channel programme). */
@Composable
private fun BackPage(title: String, onBack: () -> Unit, snackbar: SnackbarHostState, content: @Composable () -> Unit) {
    val c = SlouchcatTheme.colors
    Box(Modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            TopBar(title, navigationLabel = stringResource(R.string.common_back), onNavigation = onBack)
            content()
        }
        SlouchcatSnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter))
    }
}

/** What LS-05 can be asked to do. */
interface LiveSearchEvents {
    fun onBack()
    fun onText(text: String)
    fun onWhen(whenStarts: LiveWhen)
    fun onGenre(genre: String?)
    fun onList(list: LiveZapList)
    fun onOpen(ref: String)
    fun onMenu(ref: String)
    fun onWatch(channel: LiveChannel)
    fun onRetry()
}

/** Test tags of LS-05. */
object LiveSearchKeys {
    const val FIELD = "live-search-field"
    const val FILTERS = "live-search-filters"

    fun whenChip(value: LiveWhen) = "live-search-when-${value.name}"
    fun genre(name: String) = "live-search-genre-$name"
}

/**
 * LS-05 «Programmsuche» (concept 28 `14` 3.5; mockup `handy` `#/live/guide/search`): «Sendungen
 * suchen» (title and episode title, Z-4), «Wann» Jetzt · Heute · Morgen · Nächste 7 Tage, «Filter»
 * (Genre, Gruppe) as a sheet with the chosen ones as chips; the hits by day as programme rows with
 * their channel. Before a title or genre «Gib einen Titel ein oder wähle ein Genre.» with the
 * genres; the channels without programme data are counted above the hits.
 */
@Composable
fun LiveSearchScreen(ui: LiveSearchUi, server: HttpUrl?, events: LiveSearchEvents, snackbar: SnackbarHostState = SnackbarHostState()) {
    var sheet by rememberSaveable { mutableStateOf(false) }
    val query = ui.query
    val zone = LocalLiveClock.current.zone()
    BackPage(stringResource(R.string.live_search_title), events::onBack, snackbar) {
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
            item("tools") { SearchTools(ui, events, onFilters = { sheet = true }) }
            when (val result = ui.result) {
                null -> item("start") {
                    Column {
                        MediaEmpty(stringResource(R.string.live_search_title), body = stringResource(R.string.live_search_start), icon = SlouchcatIcon.Search)
                        GenreChips(ui.genres, query.genres.firstOrNull(), events::onGenre)
                    }
                }
                is Loadable.Ready -> {
                    val page = result.value
                    if (page.missingEpgChannels > 0) {
                        item("missing") { Note(pluralCount(R.plurals.live_search_missing, page.missingEpgChannels), Modifier.padding(horizontal = gutter(), vertical = 8.dp)) }
                    }
                    if (page.items.isEmpty()) {
                        item("none") { MediaEmpty(stringResource(R.string.live_search_none), icon = SlouchcatIcon.Search) }
                    } else {
                        item("count") {
                            Text(pluralCount(R.plurals.live_search_count, page.total), style = SlouchcatType.caption, color = SlouchcatTheme.colors.tx2, modifier = Modifier.padding(horizontal = gutter(), vertical = 6.dp))
                        }
                        var lastDay: LocalDate? = null
                        for (card in page.items) {
                            val day = java.time.Instant.ofEpochMilli(card.start).atZone(zone).toLocalDate()
                            if (day != lastDay) {
                                lastDay = day
                                item("day-$day") { SectionTitle(dayName(day)) }
                            }
                            item("hit-${card.ref}") {
                                Column {
                                    ProgrammeRow(
                                        card.brief(),
                                        card.channel,
                                        server,
                                        onOpen = { events.onOpen(card.ref) },
                                        onMenu = { events.onMenu(card.ref) },
                                        onWatch = { events.onWatch(card.channel) },
                                        genres = card.genres.orEmpty(),
                                    )
                                    HorizontalDivider(color = SlouchcatTheme.colors.line)
                                }
                            }
                        }
                    }
                }
                else -> item("state") { LoadableContent(result, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
            }
        }
    }
    if (sheet) SearchFilterSheet(ui, events, onClose = { sheet = false })
}

@Composable
private fun SearchTools(ui: LiveSearchUi, events: LiveSearchEvents, onFilters: () -> Unit) {
    val query = ui.query
    var text by rememberSaveable { mutableStateOf(query.text) }
    // The search follows the typing after a short pause (as LS-02); an empty field at once.
    LaunchedEffect(text) {
        if (text.trim() == query.text.trim()) return@LaunchedEffect
        if (text.isNotBlank()) delay(SEARCH_PAUSE_MS)
        events.onText(text)
    }
    Column(Modifier.fillMaxWidth().padding(horizontal = gutter()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        SlouchcatTextField(
            value = text,
            onValueChange = { text = it },
            label = stringResource(R.string.live_search_field),
            placeholder = stringResource(R.string.live_search_placeholder),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { events.onText(text) }),
            trailing = if (text.isEmpty()) {
                null
            } else {
                { SlouchcatIconButton(SlouchcatIcon.Close, stringResource(R.string.app_radio_searchClear), onClick = { text = "" }) }
            },
            modifier = Modifier.fillMaxWidth().testTag(LiveSearchKeys.FIELD),
        )
        val whenLabel = stringResource(R.string.live_search_when)
        Row(
            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).semantics { contentDescription = whenLabel },
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            for ((value, name) in listOf(
                LiveWhen.Now to R.string.live_guide_jumpNow,
                LiveWhen.Today to R.string.live_guide_today,
                LiveWhen.Tomorrow to R.string.live_guide_tomorrow,
                LiveWhen.Week to R.string.live_search_week,
            )) {
                SlouchcatChip(
                    stringResource(name),
                    selected = query.whenStarts == value,
                    onClick = { events.onWhen(value) },
                    modifier = Modifier.heightIn(min = 48.dp).testTag(LiveSearchKeys.whenChip(value)).semantics { selected = query.whenStarts == value },
                )
            }
        }
        val filters = (if (query.genres.isNotEmpty()) 1 else 0) + (if (query.list != LiveZapList.All) 1 else 0)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            SlouchcatChip(
                if (filters == 0) stringResource(R.string.live_channels_filters_label) else pluralCount(R.plurals.live_channels_filters_open, filters),
                selected = filters > 0,
                onClick = onFilters,
                icon = SlouchcatIcon.Filter,
                trailingIcon = SlouchcatIcon.Down,
                modifier = Modifier.heightIn(min = 48.dp).testTag(LiveSearchKeys.FILTERS),
            )
            query.genres.firstOrNull()?.let { genre -> RemovableChip(genre) { events.onGenre(null) } }
            if (query.list != LiveZapList.All) RemovableChip(zapListName(query.list)) { events.onList(LiveZapList.All) }
        }
    }
}

/** A chosen filter as a marked chip with ×; a tap removes it («Filter Krimi entfernen»). */
@Composable
private fun RemovableChip(label: String, onRemove: () -> Unit) {
    val description = stringResource(R.string.live_channels_filters_remove, label)
    SlouchcatChip(label, selected = true, onClick = onRemove, trailingIcon = SlouchcatIcon.Close, modifier = Modifier.heightIn(min = 48.dp).semantics { contentDescription = description })
}

@Composable
private fun GenreChips(genres: List<String>, chosen: String?, onPick: (String?) -> Unit) {
    if (genres.isEmpty()) return
    FlowRow(Modifier.fillMaxWidth().padding(horizontal = gutter()), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (genre in genres) {
            SlouchcatChip(genre, selected = genre == chosen, onClick = { onPick(if (genre == chosen) null else genre) }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveSearchKeys.genre(genre)))
        }
    }
}

/** «Filter» of LS-05 (LD-09 of the phone): Genre (all or one) and Gruppe; each choice applies at once. */
@Composable
private fun SearchFilterSheet(ui: LiveSearchUi, events: LiveSearchEvents, onClose: () -> Unit) {
    val title = stringResource(R.string.live_search_filters)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        val genre = stringResource(R.string.live_search_genre)
        SectionTitle(genre)
        Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = genre }) {
            val chosen = ui.query.genres.firstOrNull()
            Choice(stringResource(R.string.live_search_allGenres), selected = chosen == null) { events.onGenre(null) }
            for (name in ui.genres) Choice(name, selected = name == chosen) { events.onGenre(name) }
        }
        val group = stringResource(R.string.live_channels_group)
        SectionTitle(group)
        Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = group }) {
            for (list in ui.lists) Choice(zapListName(list), selected = listKey(list) == listKey(ui.query.list)) { events.onList(list) }
        }
        SheetActions {
            SlouchcatButton(stringResource(R.string.live_channels_filters_done), onClick = onClose, modifier = Modifier.weight(1f))
        }
    }
}

/** What LS-06 can be asked to do. */
interface LiveProgrammeEvents : ProgrammeActions {
    fun onBack()

    /** The sheet of another airing. */
    fun onMenu(ref: String)

    /** «Zum Programm» from a programme that is gone. */
    fun onGuide()

    /** Stage 6: «Serie aufnehmen» (LD-02) or «Serie geplant» (LD-02 to change the own rule), as [mark] names it. */
    fun onSeries(programme: LiveProgramme, mark: com.slouchcat.core.browse.live.LiveSeriesMark) = Unit
}

/** Test tags of LS-06. */
object LiveProgrammeKeys {
    const val ACTIONS = "live-programme-actions"
    const val GONE = "live-programme-gone"
}

/**
 * LS-06 «Sendungsdetails» of the phone app (concept 28 `14` 3.6; mockup `handy` `#/live/programs/:id`):
 * the picture of the programme (16:9, through the server) or the channel logo on a calm plate;
 * title, episode title, channel, day, time and length, the genres and «Neu»; the state (the progress
 * and «Läuft · noch 64 Min.», «Vorbei. Slouchcat bietet keine verpassten Sendungen an.», «ab 21:45»);
 * the round actions the server allows: Einschalten, Erinnern («Erinnerung um 20:10», LD-05),
 * Senderprogramm; the description; Folge and Jahr; «Weitere Termine». No age rating (E-28-28 (A)).
 * A programme gone from the data: «Diese Sendung steht nicht mehr im Programm.» and «Zum Programm».
 */
@Composable
fun LiveProgrammeScreen(
    state: Loadable<LiveProgramme>,
    lead: LiveReminderLead?,
    busy: Boolean,
    server: HttpUrl?,
    events: LiveProgrammeEvents,
    snackbar: SnackbarHostState = SnackbarHostState(),
) {
    var reminding by rememberSaveable { mutableStateOf(false) }
    val programme = (state as? Loadable.Ready)?.value
    BackPage(stringResource(R.string.live_programme_open), events::onBack, snackbar) {
        when {
            programme != null -> ProgrammeContent(programme, lead, busy, server, events, onRemind = { reminding = true })
            state is Loadable.Failed && state.error == LoadError.NotFound -> MediaEmpty(
                stringResource(R.string.live_programme_gone),
                icon = SlouchcatIcon.Info,
                actionLabel = stringResource(R.string.live_programme_toGuide),
                action = events::onGuide,
                modifier = Modifier.testTag(LiveProgrammeKeys.GONE),
            )
            else -> LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {}
        }
    }
    if (reminding && programme != null) {
        ReminderSheet(programme, lead, onSave = {
            reminding = false
            events.onRemind(it)
        }, onRemove = {
            reminding = false
            events.onForget()
        }, onClose = { reminding = false })
    }
}

@Composable
private fun ProgrammeContent(programme: LiveProgramme, lead: LiveReminderLead?, busy: Boolean, server: HttpUrl?, events: LiveProgrammeEvents, onRemind: () -> Unit) {
    val c = SlouchcatTheme.colors
    val now = rememberNow()
    val p = programme.brief()
    val time = p.timeAt(now)
    val sep = stringResource(R.string.format_separator)
    val facts = listOfNotNull(
        programme.episode?.let { e ->
            val season = e.season
            val number = e.number
            val text = when {
                season != null && number != null -> stringResource(R.string.live_programme_seasonEpisode, season.toString(), number.toString())
                number != null -> stringResource(R.string.live_programme_episodeOnly, number.toString())
                else -> e.onscreen
            }
            text?.let { stringResource(R.string.live_programme_episode) to it }
        },
        programme.year?.let { stringResource(R.string.live_programme_year) to it.toString() },
    )
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
        item("head") {
            Column(Modifier.fillMaxWidth()) {
                val image = programmeImage(server, programme.image)
                Box(Modifier.padding(horizontal = if (isWideLayout()) gutter() else 0.dp).widthIn(max = PICTURE_MAX).fillMaxWidth().aspectRatio(16f / 9f).background(c.s2), contentAlignment = Alignment.Center) {
                    if (!image.isEmpty) {
                        // Greyed out while the channel's sources are off, as its card (review N2).
                        MediaImage(image, programme.title, Modifier.fillMaxSize().dimmed(dimsPicture(programme.channel)))
                    } else {
                        // No placeholder picture: the logo of the channel on a calm plate (`14` 3.6).
                        ChannelLogo(programme.channel, server, width = 120.dp)
                    }
                }
                Column(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(programme.title, style = SlouchcatType.strong.copy(fontSize = SlouchcatType.barTitle.fontSize), color = c.tx, modifier = Modifier.semantics { heading() })
                    programme.subtitle?.let { Text(it, style = SlouchcatType.bodySmall, color = c.tx) }
                    val length = programme.stop?.let { stringResource(R.string.live_epg_duration, ((it - programme.start) / MINUTE_MS).toString()) }
                    Text(listOfNotNull(channelTitle(programme.channel), programmeWhen(p), length).joinToString(sep), style = SlouchcatType.caption, color = c.tx2)
                    val tags = programme.genres.orEmpty() + listOfNotNull(stringResource(R.string.live_epg_new).takeIf { programme.flags.orEmpty().contains(LiveProgrammeFlag.NEW) })
                    if (tags.isNotEmpty()) Text(tags.joinToString(sep), style = SlouchcatType.caption, color = c.tx2)
                }
            }
        }
        item("state") {
            Column(Modifier.fillMaxWidth().padding(horizontal = gutter()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                // A missing confirmation or a source turned off first, also of what is to come; the times
                // above stay, but nothing «runs» there.
                val status = programme.channel.statusAt(time)
                when (status) {
                    LiveChannelStatus.NotPermitted -> Note(stringResource(R.string.live_errors_notPermitted), icon = SlouchcatIcon.Lock)
                    // No lock: nothing waits for a confirmation, the administrator turned the sources off (`14` 18).
                    // The word strong above what it means, as BlockedLine sets it (review N1).
                    LiveChannelStatus.SourceOff -> Note(statusText(status), icon = SlouchcatIcon.Power, title = statusWord(status))
                    LiveChannelStatus.Disturbed, null -> Unit
                }
                when (time) {
                    ProgrammeTime.Running -> if (status?.blocks != true) {
                        p.progressAt(now)?.let { ProgrammeProgress(it) }
                        Text(programmeState(p, now), style = SlouchcatType.label, color = c.tx)
                    }
                    ProgrammeTime.Past -> Text(stringResource(R.string.live_epg_past), style = SlouchcatType.bodySmall, color = c.tx)
                    // The day and the time stand in the line above (once, review 12).
                    ProgrammeTime.Future -> Unit
                }
                if (programme.epgStale == true) programme.epgAsOf?.let { Note(stringResource(R.string.live_epg_asOf, dayName(dayOf(it)) + " " + clockText(it))) }
                if (status == LiveChannelStatus.Disturbed) Note(stringResource(R.string.live_errors_unreachable, programme.channel.name), warning = true)
            }
        }
        item("actions") {
            val reminded = programme.mine?.reminderId != null
            // At a large font two per row, so «Aufnehmen» never breaks inside the word (review N2).
            val large = androidx.compose.ui.platform.LocalDensity.current.fontScale >= LARGE_ACTIONS_FONT
            // Stage 6: four or more on a phone stand two per row, so «Senderprogramm» never breaks (review M4).
            val count = listOf(programme.actions.watch, programme.actions.remind || reminded, recordMarkText(programme.recordMark()) != null, programme.seriesMark() != com.slouchcat.core.browse.live.LiveSeriesMark.None, true).count { it }
            val narrow = androidx.compose.ui.platform.LocalConfiguration.current.screenWidthDp < WIDE_ACTIONS_DP
            FlowRow(
                Modifier.padding(horizontal = gutter(), vertical = 14.dp).widthIn(max = PICTURE_MAX).fillMaxWidth().testTag(LiveProgrammeKeys.ACTIONS),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                // At the largest fonts on a phone one per row: «Senderprogramm» is one word (re-check (2)).
                maxItemsInEachRow = when {
                    narrow && androidx.compose.ui.platform.LocalDensity.current.fontScale >= HUGE_ACTIONS_FONT -> 1
                    large || (narrow && count >= 4) -> 2
                    else -> Int.MAX_VALUE
                },
            ) {
                if (programme.actions.watch) {
                    RoundAction(SlouchcatIcon.Play.vector, stringResource(R.string.live_reminder_switchOn), on = false, onClick = { events.onWatch(programme.channel) }, modifier = Modifier.weight(1f).testTag(ProgrammeKeys.WATCH))
                }
                if (programme.actions.remind || reminded) {
                    val at = lead?.let { programme.start - it.value * MINUTE_MS }
                    val label = when {
                        reminded && at != null -> stringResource(R.string.live_reminder_at, clockText(at))
                        reminded -> stringResource(R.string.live_reminder_edit)
                        else -> stringResource(R.string.live_reminder_set)
                    }
                    RoundAction(SlouchcatIcon.Bell.vector, label, on = reminded, enabled = !busy, onClick = onRemind, modifier = Modifier.weight(1f).testTag(ProgrammeKeys.REMIND))
                }
                // Stage 5: «Aufnehmen», «Aufnahme geplant» (filled), «Nimmt auf», «Deine Aufnahme ansehen» (`14` 3.6).
                val mark = programme.recordMark()
                recordMarkText(mark)?.let { text ->
                    RoundAction(RecordingIcons.Record, text, on = mark is LiveRecordMark.Planned || mark is LiveRecordMark.Recording, enabled = !busy, onClick = { events.onRecord(programme, mark) }, modifier = Modifier.weight(1f).testTag(ProgrammeKeys.RECORD))
                }
                // Stage 6: «Serie aufnehmen» only with `actions.recordSeries`, «Serie geplant» filled (`14` 3.6, Z-19).
                SeriesAction(programme, busy, events::onSeries, Modifier.weight(1f))
                RoundAction(SlouchcatIcon.List.vector, stringResource(R.string.live_programme_channelProgramme), on = false, onClick = { events.onChannelProgramme(programme.channel) }, modifier = Modifier.weight(1f).testTag(ProgrammeKeys.CHANNEL))
            }
        }
        programme.description?.let { text ->
            item("description") { Text(text, style = SlouchcatType.bodySmall, color = c.tx, modifier = Modifier.padding(horizontal = gutter(), vertical = 4.dp)) }
        }
        if (facts.isNotEmpty()) {
            item("facts") {
                Column(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    for ((name, value) in facts) {
                        Row(Modifier.semantics(mergeDescendants = true) {}, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            Text(name, style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.widthIn(min = 80.dp))
                            Text(value, style = SlouchcatType.caption, color = c.tx)
                        }
                    }
                }
            }
        }
        val more = programme.moreAirings.orEmpty()
        if (more.isNotEmpty()) {
            item("more-head") { SectionTitle(stringResource(R.string.live_programme_more)) }
            items(more, key = { "more-${it.ref}" }) { card ->
                ProgrammeRow(card.brief(), card.channel, server, onOpen = { events.onDetails(card.ref) }, onMenu = { events.onMenu(card.ref) }, onWatch = { events.onWatch(card.channel) }, genres = card.genres.orEmpty())
                HorizontalDivider(color = c.line)
            }
        }
    }
}

/** A round action of the details (`hp-ra`): the symbol in a circle, its name below; [on] filled. */
@Composable
internal fun RoundAction(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String, on: Boolean, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true, spoken: String = label) {
    val c = SlouchcatTheme.colors
    Column(
        modifier
            .heightIn(min = 72.dp)
            .clip(RoundedCornerShape(12.dp))
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics(mergeDescendants = true) {
                contentDescription = spoken
                if (on) selected = true
            }
            .padding(vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Box(Modifier.size(48.dp).clip(CircleShape).background(if (on) c.tx else c.s2), contentAlignment = Alignment.Center) {
            SlouchcatIconImage(icon, contentDescription = null, size = 24.dp, tint = if (on) c.bg else c.tx, modifier = if (icon === RecordingIcons.Record) Modifier.testTag(RECORD_ICON) else Modifier)
        }
        Text(label, style = SlouchcatType.caption, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
    }
}

/** What LS-15 can be asked to do. */
interface LiveDayEvents {
    fun onBack()
    fun onDay(day: LocalDate)
    fun onWatch(channel: LiveChannel)
    fun onFavorite()
    fun onOpen(ref: String)
    fun onMenu(ref: String)
    fun onRetry()

    /** Stage 5: «Zeit aufnehmen» (LD-03 with the channel, and the times of a gap). */
    fun onRecordTime(start: Long?, end: Long?) = Unit
}

/** Test tags of LS-15. */
object LiveDayKeys {
    const val WATCH = "live-day-watch"
    const val HEART = "live-day-heart"
    const val NO_EPG = "live-day-no-epg"

    fun day(index: Int) = "live-day-$index"
    fun gap(from: Long) = "live-day-gap-$from"
    const val RECORD_TIME = "live-day-record-time"
    fun recordTime(from: Long) = "live-day-record-time-$from"
}

/**
 * LS-15 «Senderprogramm» (concept 28 `14` 3.15; mockup `handy` `#/live/guide/channel/:id`): logo,
 * number and name with the heart, «Einschalten»; today and the next six days; the programme of the
 * day as rows, the running one marked and in view (with the head scrolled away in the evening: the
 * rows say the status of the channel themselves), past ones quieter; gaps as rows of their own
 * («20:00–24:00 · Keine Programmdaten»). Without programme data «Für diesen Sender gibt es keine
 * Programmdaten.» and «Einschalten» (recording a time comes with stage 5).
 */
@Composable
fun LiveDayScreen(
    ui: LiveDayUi,
    server: HttpUrl?,
    events: LiveDayEvents,
    snackbar: SnackbarHostState = SnackbarHostState(),
    /** Stage 5: the profile has the right «Aufnahmen»: «Zeit aufnehmen» (`14` 3.15). */
    recordTime: Boolean = false,
) {
    val c = SlouchcatTheme.colors
    val now = rememberNow()
    val listState = rememberLazyListState()
    // The running programme in view when a day opens (`14` 3.15); the head and the days stay above it.
    val entries = (ui.programme as? Loadable.Ready)?.value?.propertyEntries
    val stale = (ui.programme as? Loadable.Ready)?.value?.let { it.epgStale == true && it.epgAsOf != null } == true
    val running = entries?.indexOfFirst { e -> e.programme?.timeAt(now) == ProgrammeTime.Running } ?: -1
    LaunchedEffect(ui.day, running >= 0) {
        // Near the top of the day the head stays in view; further down the entry before the running one is first.
        if (running >= SCROLL_FROM) listState.scrollToItem(running + DAY_HEAD_ITEMS + (if (stale) 1 else 0) - 1)
    }
    BackPage(stringResource(R.string.live_programme_channelProgramme), events::onBack, snackbar) {
        LazyColumn(Modifier.fillMaxSize(), state = listState, contentPadding = PaddingValues(bottom = 24.dp)) {
            item("head") { DayHead(ui, server, events) }
            item("days") {
                val dayLabel = stringResource(R.string.live_guide_day)
                Row(
                    Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = gutter(), vertical = 8.dp).semantics { contentDescription = dayLabel },
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    ui.days.forEachIndexed { index, day ->
                        SlouchcatChip(dayName(day), selected = day == ui.day, onClick = { events.onDay(day) }, modifier = Modifier.heightIn(min = 48.dp).testTag(LiveDayKeys.day(index)).semantics { selected = day == ui.day })
                    }
                }
            }
            when (val loaded = ui.programme) {
                is Loadable.Ready -> {
                    val day = loaded.value
                    val programmes = day.propertyEntries.mapNotNull { it.programme }
                    when {
                        !day.hasEpg -> item("none") {
                            Column(Modifier.testTag(LiveDayKeys.NO_EPG), horizontalAlignment = Alignment.CenterHorizontally) {
                                MediaEmpty(stringResource(R.string.live_epg_none), body = stringResource(R.string.live_channelProgramme_noEpg), icon = SlouchcatIcon.Clock)
                                // Stage 5 (`14` 3.15 «Ohne EPG»): LD-03 with the channel.
                                if (recordTime) {
                                    SlouchcatButton(
                                        stringResource(R.string.live_rec_recordTime),
                                        onClick = { events.onRecordTime(null, null) },
                                        kind = ButtonKind.Secondary,
                                        modifier = Modifier.testTag(LiveDayKeys.RECORD_TIME),
                                    )
                                }
                            }
                        }
                        programmes.isEmpty() -> item("noDay") {
                            MediaEmpty(stringResource(R.string.live_epg_none), body = stringResource(R.string.live_channelProgramme_noDay), icon = SlouchcatIcon.Clock)
                        }
                        else -> {
                            if (day.epgStale == true) day.epgAsOf?.let { asOf ->
                                item("stale") { Note(stringResource(R.string.live_epg_asOf, dayName(dayOf(asOf)) + " " + clockText(asOf)), Modifier.padding(horizontal = gutter(), vertical = 6.dp)) }
                            }
                            day.propertyEntries.forEachIndexed { index, entry ->
                                val programme = entry.programme
                                val from = entry.gapFrom
                                val to = entry.gapTo
                                item("entry-$index") {
                                    if (programme != null) {
                                        ProgrammeRow(programme, null, server, onOpen = { events.onOpen(programme.ref) }, onMenu = { events.onMenu(programme.ref) }, onWatch = { ui.channel?.let(events::onWatch) }, now = now, of = ui.channel)
                                    } else if (from != null && to != null) {
                                        // Stage 5: a gap still to come can be recorded as a time (`14` 3.15, `19` 6).
                                        GapRow(from, to, onRecord = if (recordTime && to > now) ({ events.onRecordTime(from, to) }) else null)
                                    }
                                    HorizontalDivider(color = c.line)
                                }
                            }
                        }
                    }
                }
                else -> item("state") { LoadableContent(loaded, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {} }
            }
        }
    }
}

@Composable
private fun DayHead(ui: LiveDayUi, server: HttpUrl?, events: LiveDayEvents) {
    val c = SlouchcatTheme.colors
    val channel = ui.channel ?: return
    Column(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            ChannelLogo(channel, server, width = 56.dp)
            Column(Modifier.weight(1f)) {
                Text(channelTitle(channel), style = SlouchcatType.strong, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() })
                when (val status = channel.status) {
                    LiveChannelStatus.Disturbed -> Text(stringResource(R.string.live_channels_unavailable), style = SlouchcatType.caption, color = c.warn)
                    LiveChannelStatus.NotPermitted, LiveChannelStatus.SourceOff -> BlockedLine(status)
                    null -> Unit
                }
            }
            SlouchcatIconButton(
                if (channel.favorite) SlouchcatIcon.HeartOn else SlouchcatIcon.Heart,
                stringResource(if (channel.favorite) R.string.live_channels_favorite_remove else R.string.live_channels_favorite_add, channel.name),
                onClick = events::onFavorite,
                tint = if (channel.favorite) c.accent else c.tx2,
                enabled = !ui.favoriteBusy,
                modifier = Modifier.testTag(LiveDayKeys.HEART).semantics { selected = channel.favorite },
            )
        }
        Box(Modifier.testTag(LiveDayKeys.WATCH)) {
            SlouchcatButton(
                stringResource(R.string.live_reminder_switchOn),
                onClick = { events.onWatch(channel) },
                kind = if (channel.blocked) ButtonKind.Secondary else ButtonKind.Primary,
                leadingIcon = SlouchcatIcon.Play,
                small = true,
            )
        }
    }
}

/** A gap of the programme data as a row of its own («20:00–24:00 · Keine Programmdaten»). */
@Composable
private fun GapRow(from: Long, to: Long, onRecord: (() -> Unit)? = null) {
    val c = SlouchcatTheme.colors
    val range = stringResource(R.string.live_epg_range, clockText(from), clockText(to))
    val said = range + stringResource(R.string.format_separator) + stringResource(R.string.live_epg_none)
    // The words on their own line, «Zeit aufnehmen» under them (review H2: never a column of letters at 200 %).
    Column(Modifier.fillMaxWidth().background(c.s1).padding(horizontal = gutter(), vertical = 10.dp).testTag(LiveDayKeys.gap(from)), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        FlowRow(
            Modifier.fillMaxWidth().heightIn(min = 36.dp).semantics(mergeDescendants = true) { contentDescription = said },
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(range, style = SlouchcatType.caption, color = c.tx2)
            Text(stringResource(R.string.live_epg_none), style = SlouchcatType.caption, color = c.tx2)
        }
        if (onRecord != null) {
            val label = stringResource(R.string.live_rec_recordTimeRange, range)
            SlouchcatButton(
                stringResource(R.string.live_rec_recordTime),
                onClick = onRecord,
                kind = ButtonKind.Secondary,
                small = true,
                modifier = Modifier.testTag(LiveDayKeys.recordTime(from)).semantics { contentDescription = label },
            )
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

/** Test tags of LS-13. */
object LiveRemindersKeys {
    fun row(id: String) = "live-reminder-$id"
    fun edit(id: String) = "live-reminder-edit-$id"
    fun remove(id: String) = "live-reminder-remove-$id"
}

/**
 * LS-13 «Erinnerungen» (concept 28 `14` 3.13; mockup `handy` `#/live/reminders`): the open
 * reminders of the profile by day: time, channel, title, «Erinnert 5 Min. vorher», «Zeit geändert»
 * after a move, «Laut früherem Programm» when unclear; «Ändern» (the lead, LD-05) and «Entfernen».
 * A tap on the row opens the details. Empty: «Keine Erinnerungen.» and «Zum Programm».
 */
@Composable
fun LiveRemindersScreen(state: Loadable<List<LiveReminder>>, server: HttpUrl?, events: LiveRemindersEvents, snackbar: SnackbarHostState = SnackbarHostState()) {
    val c = SlouchcatTheme.colors
    var editing by rememberSaveable { mutableStateOf<String?>(null) }
    val list = (state as? Loadable.Ready)?.value.orEmpty()
    val zone = LocalLiveClock.current.zone()
    LivePage(
        stringResource(R.string.live_reminders_title),
        LiveTab.Reminders,
        events::onTab,
        snackbar,
        end = if (list.isEmpty()) null else pluralCount(R.plurals.live_reminders_count, list.size),
        guide = true,
    ) {
        when (state) {
            is Loadable.Ready -> LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 24.dp)) {
                item("hint") { Text(stringResource(R.string.live_reminders_hint), style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.padding(horizontal = gutter(), vertical = 6.dp)) }
                var lastDay: LocalDate? = null
                for (reminder in state.value) {
                    val day = java.time.Instant.ofEpochMilli(reminder.programme.start).atZone(zone).toLocalDate()
                    if (day != lastDay) {
                        lastDay = day
                        item("day-$day") { SectionTitle(dayName(day)) }
                    }
                    item(reminder.id) {
                        Column {
                            ReminderRow(reminder, server, events, onEdit = { editing = reminder.id })
                            HorizontalDivider(color = c.line)
                        }
                    }
                }
            }
            Loadable.Empty -> MediaEmpty(
                stringResource(R.string.live_reminders_empty_title),
                body = stringResource(R.string.live_reminders_empty_body),
                icon = SlouchcatIcon.Bell,
                actionLabel = stringResource(R.string.live_programme_toGuide),
                action = events::onGuide,
            )
            else -> LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(horizontal = gutter())) {}
        }
    }
    val reminder = list.firstOrNull { it.id == editing }
    if (reminder != null) {
        LeadSheet(reminder, onSave = {
            editing = null
            events.onChange(reminder, it)
        }, onClose = { editing = null })
    }
}

@Composable
private fun ReminderRow(reminder: LiveReminder, server: HttpUrl?, events: LiveRemindersEvents, onEdit: () -> Unit) {
    val c = SlouchcatTheme.colors
    val p = reminder.programme
    val note = when (reminder.matchState) {
        LiveReminder.MatchState.MOVED_AUTO -> stringResource(R.string.live_reminders_moved)
        LiveReminder.MatchState.AMBIGUOUS -> stringResource(R.string.live_reminders_ambiguous)
        else -> null
    }
    val reminds = stringResource(R.string.live_reminders_reminds, leadText(reminder.leadMinutes))
    Column(Modifier.fillMaxWidth().testTag(LiveRemindersKeys.row(reminder.id))) {
        ProgrammeRow(p, reminder.channel, server, onOpen = { events.onOpen(reminder) }, note = listOfNotNull(reminds, note).joinToString(stringResource(R.string.format_separator)))
        Row(Modifier.fillMaxWidth().padding(start = gutter(), end = gutter(), bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.End)) {
            Box(Modifier.testTag(LiveRemindersKeys.edit(reminder.id))) {
                SlouchcatButton(stringResource(R.string.live_reminders_edit), onClick = onEdit, kind = ButtonKind.Secondary, small = true, leadingIcon = SlouchcatIcon.Clock)
            }
            Box(Modifier.testTag(LiveRemindersKeys.remove(reminder.id))) {
                SlouchcatButton(stringResource(R.string.live_reminders_remove), onClick = { events.onRemove(reminder) }, kind = ButtonKind.Ghost, small = true, leadingIcon = SlouchcatIcon.Trash)
            }
        }
    }
}

/** «Ändern» of a reminder (LD-05 without removing): the lead; «Speichern». */
@Composable
private fun LeadSheet(reminder: LiveReminder, onSave: (LiveReminderLead) -> Unit, onClose: () -> Unit) {
    var chosen by rememberSaveable { mutableIntStateOf(LIVE_REMINDER_LEADS.indexOf(reminder.leadMinutes).takeIf { it >= 0 } ?: LIVE_REMINDER_LEADS.indexOf(DEFAULT_REMINDER_LEAD)) }
    val title = stringResource(R.string.live_reminders_editLabel, reminder.programme.title)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        val group = stringResource(R.string.live_reminder_lead)
        SectionTitle(group)
        Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = group }) {
            LIVE_REMINDER_LEADS.forEachIndexed { index, option ->
                Box(Modifier.testTag(ProgrammeKeys.lead(option))) { Choice(leadText(option, standard = true), selected = index == chosen) { chosen = index } }
            }
        }
        SheetActions {
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = onClose, kind = ButtonKind.Ghost, modifier = Modifier.weight(1f).testTag(ProgrammeKeys.CANCEL))
            SlouchcatButton(stringResource(R.string.common_save), onClick = { onSave(LIVE_REMINDER_LEADS[chosen]) }, modifier = Modifier.weight(1f).testTag(ProgrammeKeys.SAVE))
        }
    }
}

/** From this font scale on a phone the round actions of LS-06 stand one per row. */
private const val HUGE_ACTIONS_FONT = 1.7f

/** Narrower than this (a phone), four round actions of LS-06 stand two per row. */
private const val WIDE_ACTIONS_DP = 600

/** From this font scale the round actions of LS-06 stand two per row. */
private const val LARGE_ACTIONS_FONT = 1.3f

/** The picture of a programme at most this wide (a tablet keeps the actions in view). */
private val PICTURE_MAX = 560.dp

/** The rows of LS-15 before the first entry (head and days). */
private const val DAY_HEAD_ITEMS = 2

/** From this entry on the day scrolls to its running programme. */
private const val SCROLL_FROM = 3

/** The pause after the last key before the programme search runs. */
private const val SEARCH_PAUSE_MS = 300L
