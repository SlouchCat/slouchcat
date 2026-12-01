package com.slouchcat.core.browse.live

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveProgrammeSearchPage
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.toLoadable
import com.slouchcat.core.media.data.LiveProgrammeQuery
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.media.data.zapLists
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.HttpUrl
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZonedDateTime

/*
 * The programme guide of live TV for both apps (concept 28 stage 2, `14` LS-04, LS-05, LS-06,
 * LS-13, LS-15, LD-05; contract 1.49.0). The server decides what a profile sees, which buttons a
 * programme offers (`actions`) and whether a reminder may be set (rule 12); these models only ask
 * and keep the answers. Times are Unix milliseconds; days and clock times are those of the device.
 */

/** The clock and the zone of the device; tests bring fixed ones. */
data class LiveClock(val now: () -> Long = System::currentTimeMillis, val zone: () -> ZoneId = ZoneId::systemDefault) {
    fun today(): LocalDate = Instant.ofEpochMilli(now()).atZone(zone()).toLocalDate()
}

/** Where a programme stands at [now]: over, running, to come (a programme without an end runs until the next one, `09` 4). */
enum class ProgrammeTime { Past, Running, Future }

fun LiveProgrammeBrief.timeAt(now: Long): ProgrammeTime {
    val end = stop
    return when {
        start > now -> ProgrammeTime.Future
        end != null && end <= now -> ProgrammeTime.Past
        else -> ProgrammeTime.Running
    }
}

/** How far a running programme is, 0 to 1; `null` without an end («Ende unbekannt»). */
fun LiveProgrammeBrief.progressAt(now: Long): Float? {
    val end = stop ?: return null
    if (end <= start) return null
    return ((now - start).toFloat() / (end - start)).coerceIn(0f, 1f)
}

/** The minutes until [stop], rounded up; `null` without an end. */
fun LiveProgrammeBrief.minutesLeft(now: Long): Long? = stop?.let { ((it - now + MINUTE - 1) / MINUTE).coerceAtLeast(0) }

/** The programme of [brief] as a brief (for the cards of the start page and the search). */
fun com.slouchcat.core.api.generated.models.LiveProgrammeCard.brief(): LiveProgrammeBrief =
    LiveProgrammeBrief(ref = ref, title = title, start = start, subtitle = subtitle, stop = stop, flags = flags)

fun LiveProgramme.brief(): LiveProgrammeBrief = LiveProgrammeBrief(ref = ref, title = title, start = start, subtitle = subtitle, stop = stop, flags = flags)

/** Why setting, changing or removing a reminder failed, as the page says it. */
enum class ReminderFailure {
    /** 422 `live_programme_past`: the programme began (or the reminder is no longer open). */
    Past,

    /** 422 `live_no_epg`: a channel without programme data has no reminders (`03` DR-09). */
    NoEpg,

    /** 422 `validation_failed`: more than 200 open reminders. */
    Limit,

    /** 404: the programme left the programme data, or the reminder is gone. */
    Gone,

    /** Anything else (offline, 5xx). */
    Failed,
}

fun reminderFailure(result: ApiResult<*>): ReminderFailure = when {
    result == ApiResult.NotFound -> ReminderFailure.Gone
    result is ApiResult.Failed && result.code == "live_programme_past" -> ReminderFailure.Past
    result is ApiResult.Failed && result.code == "live_no_epg" -> ReminderFailure.NoEpg
    result is ApiResult.Failed && result.code == "validation_failed" -> ReminderFailure.Limit
    else -> ReminderFailure.Failed
}

/** A short message of a page of the programme guide (a toast). */
sealed interface LiveGuideMessage {
    data object ReminderSaved : LiveGuideMessage

    data object ReminderRemoved : LiveGuideMessage

    data class ReminderFailed(val why: ReminderFailure) : LiveGuideMessage

    /** The guide reaches no further back (the look-back of the server) or ahead (its preview). */
    data object NoEarlier : LiveGuideMessage

    data object NoLater : LiveGuideMessage
}

/** 503 `live_epg_rebuilding`: the programme data are rebuilt after a version change; watching goes on. */
val ApiResult<*>.rebuilding: Boolean get() = this is ApiResult.Failed && code == "live_epg_rebuilding"

/** What LS-04 shows: the window, the rows of the loaded channels, how many channels the list has. */
data class LiveGuideUi(
    val list: LiveZapList = LiveZapList.All,
    /** Start and end of the window (Unix ms); the start lies on a half hour. */
    val from: Long,
    val to: Long,
    val rows: Loadable<List<LiveGuideRow>> = Loadable.Loading,
    /** The channels of [list] on all pages. */
    val total: Int = 0,
    /** A new window or the next page is on its way; the rows shown stay. */
    val busy: Boolean = false,
    /** The programme data are rebuilt (503): the page says so, the channels still play. */
    val rebuilding: Boolean = false,
    /** The lists of «Gruppe»: all, «Meine Sender», the visible groups. */
    val lists: List<LiveZapList> = listOf(LiveZapList.All, LiveZapList.Favorites),
    /**
     * The programme the focus rests on ([LiveGuideViewModel.onPreview]) and its description, for the
     * preview of the TV (`14` 4.3): `null` while it is read, empty when there is none.
     */
    val previewRef: String? = null,
    val previewText: String? = null,
) {
    val loaded: List<LiveGuideRow> get() = (rows as? Loadable.Ready)?.value.orEmpty()

    /** The same rows with each channel as [shown] gives it: over the picture the chosen one follows the session. */
    fun withChannels(shown: (LiveChannel) -> LiveChannel): LiveGuideUi =
        if (rows is Loadable.Ready) copy(rows = Loadable.Ready(rows.value.map { it.copy(channel = shown(it.channel)) })) else this
}

/**
 * LS-04 «Programmzeitschrift» (`14` 4.1 to 4.4): the channels of a list (all, «Meine Sender», a
 * group) page by page, each with its programmes in a window of [spanMinutes] (the TV shows 2½
 * hours). The window opens around now (on the half hour at least seven minutes before now, the
 * mockup's `tvgSnap`), moves by [onShift], jumps to a day ([onDay]), a time ([onTime]) or back to
 * now ([onNow]). A window beyond the look-back or the preview of the server (422) stays where it
 * was with «Weiter zurück gibt es nichts» or «Das Programm reicht nicht weiter». [onRead] hears the
 * channels of each page as its answer arrives (over the picture: how the chosen one is now).
 */
class LiveGuideViewModel(
    private val session: SessionManager,
    private val repository: LiveRepository,
    private val clock: LiveClock = LiveClock(),
    private val spanMinutes: Int = DEFAULT_SPAN_MINUTES,
    initial: LiveZapList = LiveZapList.All,
    private val onRead: (List<LiveChannel>) -> Unit = {},
) : ViewModel() {
    private val span = spanMinutes * MINUTE

    private val _ui = MutableStateFlow(LiveGuideUi(list = initial, from = openAt(clock.now()), to = openAt(clock.now()) + span))
    val ui: StateFlow<LiveGuideUi> = _ui.asStateFlow()

    private val _messages = Channel<LiveGuideMessage>(Channel.BUFFERED)
    val messages: Flow<LiveGuideMessage> = _messages.receiveAsFlow()

    private var loading: Job? = null

    init {
        load(_ui.value.from, PAGE)
        loadLists()
    }

    fun retry() {
        _ui.update { it.copy(rows = Loadable.Loading, rebuilding = false) }
        load(_ui.value.from, PAGE)
    }

    /** The window moves by [minutes] (± 120 with the buttons and the spool keys, + 30 at the right edge). */
    fun onShift(minutes: Int) = moveTo(snap(_ui.value.from + minutes * MINUTE), if (minutes < 0) LiveGuideMessage.NoEarlier else LiveGuideMessage.NoLater)

    /** «Jetzt»: the window around now. */
    fun onNow() = moveTo(openAt(clock.now()), LiveGuideMessage.NoLater)

    /** A day of the menu «Tag»: the same time of day on [day]. */
    fun onDay(day: LocalDate) {
        val zone = clock.zone()
        val time = Instant.ofEpochMilli(_ui.value.from).atZone(zone).toLocalTime()
        val target = snap(ZonedDateTime.of(day, time, zone).toInstant().toEpochMilli())
        moveTo(target, if (target < _ui.value.from) LiveGuideMessage.NoEarlier else LiveGuideMessage.NoLater)
    }

    /** A time of the menu «Uhrzeit» on the day of the window. */
    fun onTime(time: LocalTime) {
        val zone = clock.zone()
        val day = Instant.ofEpochMilli(_ui.value.from).atZone(zone).toLocalDate()
        val target = snap(ZonedDateTime.of(day, time, zone).toInstant().toEpochMilli())
        moveTo(target, if (target < _ui.value.from) LiveGuideMessage.NoEarlier else LiveGuideMessage.NoLater)
    }

    /** Another list of «Gruppe»: the first page of its channels in the same window. */
    fun onList(list: LiveZapList) {
        if (list == _ui.value.list) return
        _ui.update { it.copy(list = list, rows = Loadable.Loading, total = 0) }
        load(_ui.value.from, PAGE)
    }

    /** The focus came near the last loaded channel: the next page, in the same window. */
    fun onNearEnd() {
        val ui = _ui.value
        if (ui.busy || ui.rows !is Loadable.Ready || ui.loaded.size >= ui.total) return
        val server = session.server ?: return
        _ui.update { it.copy(busy = true) }
        loading = viewModelScope.launch {
            val page = repository.guide(server, ui.list, ui.from, ui.to, ui.loaded.size, PAGE)
            heard(page)
            val now = _ui.value
            if (now.from != ui.from || now.list != ui.list) return@launch
            _ui.update {
                if (page is ApiResult.Ok) {
                    it.copy(rows = Loadable.Ready((it.loaded + page.value.rows).distinctBy { r -> r.channel.id }), total = page.value.total, busy = false)
                } else {
                    it.copy(busy = false)
                }
            }
        }
    }

    private var previewing: Job? = null

    /**
     * The focus rests on the programme [ref] (`null`: a gap or a channel): its description for the
     * preview, read after [PREVIEW_SETTLE_MS] so walking through the grid asks nothing; the guide
     * itself carries no descriptions.
     */
    fun onPreview(ref: String?) {
        if (ref == _ui.value.previewRef) return
        previewing?.cancel()
        _ui.update { it.copy(previewRef = ref, previewText = null) }
        val server = session.server ?: return
        if (ref == null) return
        previewing = viewModelScope.launch {
            delay(PREVIEW_SETTLE_MS)
            val text = (repository.programme(server, ref) as? ApiResult.Ok)?.value?.description.orEmpty()
            _ui.update { if (it.previewRef == ref) it.copy(previewText = text) else it }
        }
    }

    private fun moveTo(target: Long, refused: LiveGuideMessage) {
        val ui = _ui.value
        if (target == ui.from) return
        load(target, maxOf(ui.loaded.size, PAGE), refused)
    }

    /**
     * The window from [from] with as many channels as [count] (in pages of [PAGE]); while it loads
     * the rows shown stay. A refused window (422) keeps the one before and sends [refused].
     */
    private fun load(from: Long, count: Int, refused: LiveGuideMessage? = null) {
        val server = session.server ?: return
        val list = _ui.value.list
        loading?.cancel()
        _ui.update { it.copy(busy = it.rows is Loadable.Ready) }
        loading = viewModelScope.launch {
            val rows = mutableListOf<LiveGuideRow>()
            var total = 0
            var failure: ApiResult<*>? = null
            while (rows.size < count) {
                val page = repository.guide(server, list, from, from + span, rows.size, PAGE)
                if (page !is ApiResult.Ok) {
                    failure = page
                    break
                }
                heard(page)
                total = page.value.total
                rows += page.value.rows
                if (page.value.rows.isEmpty() || rows.size >= total) break
            }
            val failed = failure
            when {
                failed == null -> _ui.update {
                    it.copy(from = from, to = from + span, rows = if (rows.isEmpty()) Loadable.Empty else Loadable.Ready(rows.distinctBy { r -> r.channel.id }), total = total, busy = false, rebuilding = false)
                }
                refused != null && failed is ApiResult.Failed && failed.status == UNPROCESSABLE -> {
                    _ui.update { it.copy(busy = false) }
                    _messages.send(refused)
                }
                // A failed move keeps the rows shown; a first load shows the failure.
                _ui.value.rows is Loadable.Ready && refused != null -> {
                    _ui.update { it.copy(busy = false, rebuilding = failed.rebuilding) }
                }
                else -> _ui.update {
                    it.copy(rows = failed.toLoadable() as? Loadable.Failed ?: Loadable.Failed(LoadError.Failed), busy = false, rebuilding = failed.rebuilding)
                }
            }
        }
    }

    private fun heard(page: ApiResult<LiveGuide>) {
        if (page is ApiResult.Ok) onRead(page.value.rows.map { it.channel })
    }

    private fun loadLists() {
        val server = session.server ?: return
        viewModelScope.launch {
            val lists = repository.zapLists(server, LiveZapList.All)
            _ui.update { it.copy(lists = lists) }
        }
    }

    /** The start of the window that opens at [now]: the half hour at least seven minutes before it. */
    private fun openAt(now: Long): Long = snap(now - OPEN_BEFORE)

    private fun snap(t: Long): Long = Math.floorDiv(t, HALF_HOUR) * HALF_HOUR

    companion object {
        /** The TV shows 2½ hours (`14` 4.3). */
        const val DEFAULT_SPAN_MINUTES = 150
        const val PAGE = 50
        const val PREVIEW_SETTLE_MS = 600L
        private const val OPEN_BEFORE = 37 * MINUTE
        private const val HALF_HOUR = 30 * MINUTE
        private const val UNPROCESSABLE = 422
    }
}

/**
 * LS-06 «Sendungsdetails» (`14` 3.6) with LD-05 «Erinnerung» (`14` 5.5): the programme as the
 * server resolves its reference now (404: «steht nicht mehr im Programm»), its buttons as
 * `actions` say, and the reminder of the profile (`mine.reminderId`): [onRemind] sets or changes
 * it, [onForget] removes it; afterwards the programme is read again.
 */
class LiveProgrammeViewModel(
    private val session: SessionManager,
    private val repository: LiveRepository,
    private val ref: String,
    /** Since stage 5 (contract 1.52.0): «Aufnehmen» (LD-01) of the programme; `null`: the page offers none. */
    recordings: LiveRecordingRepository? = null,
) : ViewModel() {
    private val _state = MutableStateFlow<Loadable<LiveProgramme>>(Loadable.Loading)
    val state: StateFlow<Loadable<LiveProgramme>> = _state.asStateFlow()

    /** A reminder is on its way to the server. */
    private val _busy = MutableStateFlow(false)
    val busy: StateFlow<Boolean> = _busy.asStateFlow()

    /** The lead of the open reminder, once known from the list of reminders (the programme names only its id). */
    private val _lead = MutableStateFlow<LiveReminderLead?>(null)
    val lead: StateFlow<LiveReminderLead?> = _lead.asStateFlow()

    private val _messages = Channel<LiveGuideMessage>(Channel.BUFFERED)
    val messages: Flow<LiveGuideMessage> = _messages.receiveAsFlow()

    private val _recordMessages = Channel<LiveRecordingMessage>(Channel.BUFFERED)

    /** The messages of «Aufnehmen» and of the own recording (stage 5). */
    val recordMessages: Flow<LiveRecordingMessage> = _recordMessages.receiveAsFlow()

    /**
     * LD-01 for this programme ([LiveRecordingPlanner.plan]) or to change the own appointment
     * ([LiveRecordingPlanner.change]); saving reads the programme again (its `mine`). The button
     * follows [LiveProgramme.recordMark]. `null` without a repository of recordings.
     */
    val planner: LiveRecordingPlanner? = recordings?.let { LiveRecordingPlanner(viewModelScope, session, it, { m -> _recordMessages.trySend(m) }) { load() } }

    init {
        load()
    }

    fun retry() {
        _state.value = Loadable.Loading
        load()
    }

    private var shown = false

    /** Back to the page (from the player, from LS-09): reads the programme again, its `mine` may have changed. */
    fun onShown() {
        if (shown) load() else shown = true
    }

    private fun load() {
        val server = session.server ?: return
        viewModelScope.launch {
            val answer = repository.programme(server, ref)
            _state.value = answer.toLoadable()
            val id = (answer as? ApiResult.Ok)?.value?.mine?.reminderId
            _lead.value = if (id == null) null else findLead(server, id)
        }
    }

    private suspend fun findLead(server: HttpUrl, id: String): LiveReminderLead? {
        val page = repository.reminders(server, 0, MAX_REMINDERS) as? ApiResult.Ok ?: return null
        return page.value.items.firstOrNull { it.id == id }?.leadMinutes
    }

    /** «Erinnern» or «Speichern» of LD-05. */
    fun onRemind(lead: LiveReminderLead) {
        val server = session.server ?: return
        val programme = (_state.value as? Loadable.Ready)?.value ?: return
        if (_busy.value) return
        _busy.value = true
        viewModelScope.launch {
            val id = programme.mine?.reminderId
            val answer = if (id != null) repository.changeReminder(server, id, lead) else repository.remind(server, programme.ref, lead)
            _busy.value = false
            if (answer is ApiResult.Ok) {
                _lead.value = answer.value.leadMinutes
                _state.value = Loadable.Ready(programme.copy(mine = com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine(reminderId = answer.value.id)))
                _messages.send(LiveGuideMessage.ReminderSaved)
            } else {
                _messages.send(LiveGuideMessage.ReminderFailed(reminderFailure(answer)))
                if (answer == ApiResult.NotFound || answer is ApiResult.Failed) load()
            }
        }
    }

    /** «Erinnerung entfernen». */
    fun onForget() {
        val server = session.server ?: return
        val programme = (_state.value as? Loadable.Ready)?.value ?: return
        val id = programme.mine?.reminderId ?: return
        if (_busy.value) return
        _busy.value = true
        viewModelScope.launch {
            val answer = repository.forgetReminder(server, id)
            _busy.value = false
            // Gone already counts as removed.
            if (answer is ApiResult.Ok || answer == ApiResult.NotFound) {
                _lead.value = null
                _state.value = Loadable.Ready(programme.copy(mine = null))
                _messages.send(LiveGuideMessage.ReminderRemoved)
            } else {
                _messages.send(LiveGuideMessage.ReminderFailed(reminderFailure(answer)))
            }
        }
    }

    private companion object {
        const val MAX_REMINDERS = 200
    }
}

/** What LS-15 shows: the days to choose, the chosen one, its programme. */
data class LiveDayUi(
    val days: List<LocalDate>,
    val day: LocalDate,
    val programme: Loadable<LiveDayProgramme> = Loadable.Loading,
    /** The channel as the last answer named it (head, heart); `null` until known. */
    val channel: LiveChannel? = null,
    val favoriteBusy: Boolean = false,
)

/**
 * LS-15 «Senderprogramm» (`14` 3.15): the programme of one channel on one day of the device's
 * zone, the gaps as entries of their own («Keine Programmdaten»), today and the next six days to
 * choose; the heart of the channel. A channel without programme data says so (`hasEpg` false) and
 * stays watchable.
 */
class LiveDayViewModel(
    private val session: SessionManager,
    private val repository: LiveRepository,
    private val channelId: Long,
    private val clock: LiveClock = LiveClock(),
) : ViewModel() {
    private val _ui = MutableStateFlow(clock.today().let { today -> LiveDayUi(days = (0L until DAYS).map { today.plusDays(it) }, day = today) })
    val ui: StateFlow<LiveDayUi> = _ui.asStateFlow()

    private var loading: Job? = null

    init {
        load()
    }

    fun retry() {
        _ui.update { it.copy(programme = Loadable.Loading) }
        load()
    }

    fun onDay(day: LocalDate) {
        if (day == _ui.value.day) return
        _ui.update { it.copy(day = day, programme = Loadable.Loading) }
        load()
    }

    private fun load() {
        val server = session.server ?: return
        val day = _ui.value.day
        loading?.cancel()
        loading = viewModelScope.launch {
            val answer = repository.day(server, channelId, day, clock.zone())
            if (_ui.value.day != day) return@launch
            _ui.update { it.copy(programme = answer.toLoadable(), channel = (answer as? ApiResult.Ok)?.value?.channel ?: it.channel) }
        }
    }

    /** The heart: «Meine Sender» on or off; back when the server refuses. */
    fun onFavorite() {
        val server = session.server ?: return
        val channel = _ui.value.channel ?: return
        if (_ui.value.favoriteBusy) return
        val on = !channel.favorite
        _ui.update { it.copy(channel = channel.copy(favorite = on), favoriteBusy = true) }
        viewModelScope.launch {
            val answer = repository.setFavorite(server, channelId, on)
            _ui.update { it.copy(channel = if (answer is ApiResult.Ok) it.channel else channel, favoriteBusy = false) }
        }
    }

    private companion object {
        const val DAYS = 7L
    }
}

/** What LS-05 shows: the search, its choices, the answer (`null` before a title or a genre). */
data class LiveSearchUi(
    val query: LiveProgrammeQuery = LiveProgrammeQuery(),
    val result: Loadable<LiveProgrammeSearchPage>? = null,
    /** The genres to choose: those of the next hours (`getLiveHome`) and of the hits, the most first. */
    val genres: List<String> = emptyList(),
    val lists: List<LiveZapList> = listOf(LiveZapList.All, LiveZapList.Favorites),
)

/**
 * LS-05 «Programmsuche» (`14` 3.5): titles and episode titles of all visible channels (never the
 * description, Z-4), «Wann» (now, today, tomorrow, the next 7 days), a genre, a list. It searches
 * once the title has [LiveProgrammeQuery.MIN_TEXT] characters or a genre is chosen; the server
 * names the channels without programme data (`missingEpgChannels`).
 */
class LiveSearchViewModel(
    private val session: SessionManager,
    private val repository: LiveRepository,
    initial: LiveProgrammeQuery = LiveProgrammeQuery(),
    private val clock: LiveClock = LiveClock(),
) : ViewModel() {
    private val _ui = MutableStateFlow(LiveSearchUi(query = initial))
    val ui: StateFlow<LiveSearchUi> = _ui.asStateFlow()

    private var searching: Job? = null
    private var homeGenres: List<String> = emptyList()

    init {
        val server = session.server
        if (server != null) {
            viewModelScope.launch {
                homeGenres = (repository.home(server) as? ApiResult.Ok)?.value?.genres.orEmpty().sortedByDescending { it.count }.map { it.name }
                _ui.update { it.copy(genres = mergeGenres(it.result)) }
                val lists = repository.zapLists(server, LiveZapList.All)
                _ui.update { it.copy(lists = lists) }
            }
        }
        search()
    }

    fun onText(text: String) = change { it.copy(text = text.trim(), whenStarts = if (text.isNotBlank() && it.whenStarts == LiveWhen.Now && it.text.isBlank()) LiveWhen.Week else it.whenStarts) }

    fun onWhen(whenStarts: LiveWhen) = change { it.copy(whenStarts = whenStarts) }

    /** One genre, or all (`null`). */
    fun onGenre(genre: String?) = change { it.copy(genres = listOfNotNull(genre)) }

    fun onList(list: LiveZapList) = change { it.copy(list = list) }

    fun retry() = search()

    private fun change(edit: (LiveProgrammeQuery) -> LiveProgrammeQuery) {
        val next = edit(_ui.value.query)
        if (next == _ui.value.query) return
        _ui.update { it.copy(query = next) }
        search()
    }

    private fun search() {
        val query = _ui.value.query
        searching?.cancel()
        if (!query.searchable) {
            _ui.update { it.copy(result = null) }
            return
        }
        val server = session.server ?: return
        _ui.update { it.copy(result = Loadable.Loading) }
        searching = viewModelScope.launch {
            val answer = repository.search(server, query, clock.zone(), 0, HITS)
            if (_ui.value.query != query) return@launch
            val result = answer.toLoadable()
            _ui.update { it.copy(result = result, genres = mergeGenres(result)) }
        }
    }

    private fun mergeGenres(result: Loadable<LiveProgrammeSearchPage>?): List<String> {
        val hits = (result as? Loadable.Ready)?.value?.genres.orEmpty().sortedByDescending { it.count }.map { it.name }
        return (homeGenres + hits + _ui.value.query.genres).distinct()
    }

    private companion object {
        const val HITS = 100
    }
}

/**
 * LS-13 «Erinnerungen» (`14` 3.13): the open reminders of the profile by start; a moved programme
 * says «Zeit geändert», an unclear one «laut früherem Programm». [onChange] sets another lead,
 * [onRemove] removes one at once (back when the server refuses).
 */
class LiveRemindersViewModel(
    private val session: SessionManager,
    private val repository: LiveRepository,
) : ViewModel() {
    private val _state = MutableStateFlow<Loadable<List<LiveReminder>>>(Loadable.Loading)
    val state: StateFlow<Loadable<List<LiveReminder>>> = _state.asStateFlow()

    private val _messages = Channel<LiveGuideMessage>(Channel.BUFFERED)
    val messages: Flow<LiveGuideMessage> = _messages.receiveAsFlow()

    private var shown = false

    init {
        load()
    }

    fun retry() {
        _state.value = Loadable.Loading
        load()
    }

    /** Back from the details: read again without a spinner. */
    fun onShown() {
        if (shown) load() else shown = true
    }

    private fun load() {
        val server = session.server ?: return
        viewModelScope.launch {
            val loaded = repository.reminders(server, 0, MAX).toLoadable { it.items.isEmpty() }
            if (loaded is Loadable.Failed && _state.value is Loadable.Ready) return@launch
            _state.value = when (loaded) {
                is Loadable.Ready -> Loadable.Ready(loaded.value.items.sortedBy { it.programme.start })
                Loadable.Empty -> Loadable.Empty
                is Loadable.Failed -> loaded
                Loadable.Loading -> Loadable.Loading
            }
        }
    }

    private val list: List<LiveReminder> get() = (_state.value as? Loadable.Ready)?.value.orEmpty()

    fun onChange(reminder: LiveReminder, lead: LiveReminderLead) {
        val server = session.server ?: return
        if (lead == reminder.leadMinutes) return
        viewModelScope.launch {
            val answer = repository.changeReminder(server, reminder.id, lead)
            if (answer is ApiResult.Ok) {
                _state.value = Loadable.Ready(list.map { if (it.id == reminder.id) answer.value else it })
                _messages.send(LiveGuideMessage.ReminderSaved)
            } else {
                _messages.send(LiveGuideMessage.ReminderFailed(reminderFailure(answer)))
                if (answer == ApiResult.NotFound) load()
            }
        }
    }

    fun onRemove(reminder: LiveReminder) {
        val server = session.server ?: return
        val before = list
        val after = before.filter { it.id != reminder.id }
        _state.value = if (after.isEmpty()) Loadable.Empty else Loadable.Ready(after)
        viewModelScope.launch {
            val answer = repository.forgetReminder(server, reminder.id)
            if (answer is ApiResult.Ok || answer == ApiResult.NotFound) {
                _messages.send(LiveGuideMessage.ReminderRemoved)
            } else {
                _state.value = Loadable.Ready(before)
                _messages.send(LiveGuideMessage.ReminderFailed(reminderFailure(answer)))
            }
        }
    }

    private companion object {
        const val MAX = 200
    }
}

internal const val MINUTE = 60_000L
