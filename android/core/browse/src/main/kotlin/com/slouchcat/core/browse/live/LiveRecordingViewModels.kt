package com.slouchcat.core.browse.live

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingPage
import com.slouchcat.core.api.generated.models.LiveRecordingPageCounts
import com.slouchcat.core.api.generated.models.LiveRecordingSeries
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUpdate
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRecordingWarnings
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Page
import com.slouchcat.core.media.PageLoader
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveRecordingQuery
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRecordingSort
import com.slouchcat.core.media.data.LiveRecordingView
import com.slouchcat.core.media.data.LiveRuleRepository
import com.slouchcat.core.media.toLoadable
import com.slouchcat.core.session.SessionManager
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

/*
 * The pages of the recordings both apps share (concept 28 stage 5, `14` 3.8 to 3.12, 3.14):
 * LS-08 «Meine Aufnahmen», LS-09 «Aufnahme-Detail», LS-11 «Geplant» (tab «Termine» only, Z-1),
 * LS-12 «Konflikte und Warnungen», LS-14 «Aufnahmen meiner Profile». Each reads what the server
 * says and offers what `actions` allows (rule 12); the dialogs are [LiveRecordingPlanner] (LD-01,
 * LD-03), [LiveRecordingWrites] (LD-06, LD-11) and, in the player, [LiveInstantRecorder] (LD-04).
 * A 403 `profile_required` (a replaced PIN) becomes [LiveRecordingMessage.ProfileRequired]: the app
 * opens the profile picker.
 */

/** A list of a recording page as [PageLoader] reads it; a disabled one is empty without asking. */
private fun recordingPager(
    vm: ViewModel,
    session: SessionManager,
    repository: LiveRecordingRepository,
    query: () -> LiveRecordingQuery?,
    seen: (ApiResult<LiveRecordingPage>) -> Unit = {},
) = PageLoader<LiveRecordingBrief, LiveRecordingBrief>(vm.viewModelScope, pageSize = RECORDING_PAGE, map = { it }, key = { it.id }) { offset, limit ->
    val server = session.server ?: return@PageLoader ApiResult.Offline
    val q = query() ?: return@PageLoader ApiResult.Ok(Page(emptyList(), 0))
    val answer = repository.list(server, q, offset, limit)
    seen(answer)
    when (answer) {
        is ApiResult.Ok -> ApiResult.Ok(Page(answer.value.items, answer.value.total))
        is ApiResult.NotAllowed -> answer
        ApiResult.NotFound -> ApiResult.NotFound
        ApiResult.Offline -> ApiResult.Offline
        ApiResult.SignedOut -> ApiResult.SignedOut
        ApiResult.AppTooOld -> ApiResult.AppTooOld
        is ApiResult.Failed -> answer
    }
}

/** The rows of a page of recordings to show: what is loaded. */
private val Paged<LiveRecordingBrief>.rows: List<LiveRecordingBrief> get() = loaded

/** «Neu» on LS-08 (`14` 3.8): never watched. */
val LiveRecordingBrief.unwatched: Boolean get() = progress == null

/** What LS-08 shows besides its lists. */
data class LiveRecordingsUi(
    val filter: LiveRecordingFilter = LiveRecordingFilter.All,
    val sort: LiveRecordingSort = LiveRecordingSort.Newest,
    /** The numbers of the filter (`counts` of the server); `null` until the first page came. */
    val counts: LiveRecordingPageCounts? = null,
    /** The storage of the account (own, other profiles without names, free). */
    val usage: LiveRecordingUsage? = null,
    /** «Geplant (5)»: the number of the own appointments. */
    val scheduled: Int? = null,
    /**
     * «Aufnahmen meiner Profile · Luca, Mia» (LS-14): the profiles with an age limit that have
     * recordings or appointments; only for the primary profile (`profileRecordings`), else empty.
     */
    val profiles: List<LiveProfileRecordings> = emptyList(),
    /** «Auswählen» is on, and what is chosen. */
    val choosing: Boolean = false,
    val chosen: Set<String> = emptySet(),
    /**
     * Stage 6: the stacks of the rules among the recordings («Testserie Beta · 6 Folgen», `series` of the
     * server, LS-08 `?series=`); empty in the list of one stack and on a server before 1.53.0.
     */
    val series: List<LiveRecordingSeries> = emptyList(),
) {
    /** [rows] without those of a stack (they show as the stack); in the list of one stack all of them. */
    fun unstacked(rows: List<LiveRecordingBrief>): List<LiveRecordingBrief> {
        val stacked = series.mapTo(HashSet()) { it.ruleId }
        return if (stacked.isEmpty()) rows else rows.filter { it.ruleId == null || it.ruleId !in stacked }
    }
}

/** LD-06 for the rows of a page: how many, their size, the one title, whether one runs. */
data class LiveDeleteQuestion(
    val ids: List<String>,
    val bytes: Long,
    /** The title when it is one row. */
    val title: String?,
    /** One running row: «Die Aufnahme läuft noch. Stoppen und löschen?» with «Nur stoppen». */
    val running: Boolean,
    /** An appointment that has not begun: «Aufnahme ‹…› nicht machen?». */
    val appointment: Boolean,
)

/** LD-06 for [rows]. */
fun deleteQuestion(rows: List<LiveRecordingBrief>): LiveDeleteQuestion = LiveDeleteQuestion(
    ids = rows.map { it.id },
    bytes = rows.sumOf { it.sizeBytes ?: 0 },
    title = rows.singleOrNull()?.title,
    running = rows.size == 1 && rows[0].state.running,
    appointment = rows.size == 1 && rows[0].state in LIVE_RECORDING_PLANNED,
)

/**
 * LS-08 «Meine Aufnahmen» (`14` 3.8): «Läuft» on top (the running states), the grid (finished, with
 * gaps, cancelled with data; or the states of the filter), «Fehlgeschlagen und nicht aufgenommen»,
 * each in pages; the filter with its numbers and the order; the storage of the account; «Geplant
 * (5)»; for the primary profile the way to LS-14 when a profile with an age limit has something.
 * «Auswählen» and LD-06 for several. A 404 is the page without the right (the server decides).
 * Stage 6: the stacks of the rules ([LiveRecordingsUi.series]); with [ruleId] the page is the list
 * of one stack (LS-08 `?series=`, the recordings of that rule).
 */
class LiveRecordingsViewModel(
    private val session: SessionManager,
    private val repository: LiveRecordingRepository,
    private val rights: StateFlow<LiveRecordingRights>,
    initial: LiveRecordingFilter = LiveRecordingFilter.All,
    initialSort: LiveRecordingSort = LiveRecordingSort.Newest,
    val ruleId: String? = null,
) : ViewModel() {
    private val _ui = MutableStateFlow(LiveRecordingsUi(filter = initial, sort = initialSort))
    val ui: StateFlow<LiveRecordingsUi> = _ui.asStateFlow()

    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()

    /** The profile picker was asked for once (three lists may meet the same 403). */
    private var toldProfile = false

    private fun counted(answer: ApiResult<LiveRecordingPage>) {
        if (answer is ApiResult.Ok) _ui.update { it.copy(counts = answer.value.counts, series = if (ruleId == null) answer.value.series.orEmpty() else emptyList()) }
        if (answer.profileRequired && !toldProfile) {
            toldProfile = true
            _messages.trySend(LiveRecordingMessage.ProfileRequired)
        }
    }

    private val runningPager = recordingPager(this, session, repository, {
        val f = _ui.value.filter
        if (f == LiveRecordingFilter.All || f == LiveRecordingFilter.Running) query(LIVE_RECORDING_RUNNING) else null
    }, ::counted)

    private val gridPager = recordingPager(this, session, repository, {
        when (val f = _ui.value.filter) {
            LiveRecordingFilter.Running, LiveRecordingFilter.Failed -> null
            else -> query(f.states)
        }
    }, ::counted)

    private val failedPager = recordingPager(this, session, repository, {
        val f = _ui.value.filter
        if (f == LiveRecordingFilter.All || f == LiveRecordingFilter.Failed) query(listOf(LiveRecordingState.FAILED)) else null
    }, ::counted)

    /** «Läuft»: always on top while there is one. */
    val running: StateFlow<Paged<LiveRecordingBrief>> = runningPager.state

    /** The grid. */
    val grid: StateFlow<Paged<LiveRecordingBrief>> = gridPager.state

    /** «Fehlgeschlagen und nicht aufgenommen» (closed by default; reasons in words). */
    val failed: StateFlow<Paged<LiveRecordingBrief>> = failedPager.state

    val writes = LiveRecordingWrites(viewModelScope, session, repository, { _messages.trySend(it) }) { reload() }

    private var shown = false

    init {
        load()
    }

    private fun query(states: List<LiveRecordingState>) = LiveRecordingQuery(LiveRecordingView.Library, states, sort = _ui.value.sort, ruleId = ruleId)

    private fun load() {
        runningPager.refresh(keep = true)
        gridPager.refresh(keep = true)
        failedPager.refresh(keep = true)
        loadBeside()
    }

    private fun reload() = load()

    private fun loadBeside() {
        val server = session.server ?: return
        viewModelScope.launch {
            (repository.usage(server) as? ApiResult.Ok)?.let { u -> _ui.update { it.copy(usage = u.value) } }
            (repository.list(server, LiveRecordingQuery(LiveRecordingView.Upcoming), 0, 1) as? ApiResult.Ok)?.let { p -> _ui.update { it.copy(scheduled = p.value.total) } }
            if (rights.value.profileRecordings) {
                (repository.profiles(server, 0, PROFILES_PAGE) as? ApiResult.Ok)?.let { p ->
                    _ui.update { it.copy(profiles = p.value.items.filter(LiveProfileRecordings::hasSomething)) }
                }
            }
        }
    }

    fun retry() = load()

    /** Back to the page: read again (the recordings change by themselves). */
    fun onShown() {
        if (shown) load() else shown = true
    }

    fun onFilter(filter: LiveRecordingFilter) {
        if (filter == _ui.value.filter) return
        _ui.update { it.copy(filter = filter, chosen = emptySet()) }
        runningPager.refresh()
        gridPager.refresh()
        failedPager.refresh()
    }

    fun onSort(sort: LiveRecordingSort) {
        if (sort == _ui.value.sort) return
        _ui.update { it.copy(sort = sort) }
        runningPager.refresh()
        gridPager.refresh()
        failedPager.refresh()
    }

    fun onNearEndRunning() = runningPager.loadMore()

    fun onNearEnd() = gridPager.loadMore()

    fun onNearEndFailed() = failedPager.loadMore()

    /** «Auswählen» and «Fertig». */
    fun onChoose() = _ui.update { it.copy(choosing = !it.choosing, chosen = emptySet()) }

    /** The box of a card while choosing. */
    fun onToggle(id: String) = _ui.update { if (!it.choosing) it else it.copy(chosen = if (id in it.chosen) it.chosen - id else it.chosen + id) }

    private fun shownRows() = running.value.rows + grid.value.rows + failed.value.rows

    /** LD-06 for the chosen rows («2 ausgewählt · 10,0 GB»). */
    fun chosenQuestion(): LiveDeleteQuestion = deleteQuestion(shownRows().filter { it.id in _ui.value.chosen })

    /** LD-06 for one row. */
    fun question(row: LiveRecordingBrief): LiveDeleteQuestion = deleteQuestion(listOf(row))

    /** «Löschen» of LD-06: one through `deleteLiveRecording`, several at once; «Auswählen» ends. */
    fun onDelete(question: LiveDeleteQuestion) {
        if (question.ids.size == 1) writes.delete(question.ids[0], question.appointment) else writes.deleteAll(question.ids)
        _ui.update { it.copy(choosing = false, chosen = emptySet()) }
    }

    /** The bar with the numbers of the filter: the count of [filter] (`null` until known). */
    fun count(filter: LiveRecordingFilter): Int? = _ui.value.counts?.let { c ->
        when (filter) {
            LiveRecordingFilter.All -> c.all
            LiveRecordingFilter.Running -> c.recording
            LiveRecordingFilter.Completed -> c.completed
            LiveRecordingFilter.Incomplete -> c.incomplete
            LiveRecordingFilter.Failed -> c.failed
        }
    }

    private companion object {
        const val PROFILES_PAGE = 100
    }
}

/**
 * The origin of a recording (LS-09 «Herkunft»): «Einzeln geplant am 20.11.», «Sofortaufnahme»,
 * «Manuell geplant am …»; since stage 6 «Aus der Serienaufnahme ‹Testserie Beta›» with the rule
 * ([ruleOrigin], the link to LS-11 with [ruleTab]).
 */
data class LiveRecordingOrigin(
    val kind: LiveRecordingKind,
    val createdAt: Long,
    val ruleId: String? = null,
    val ruleKind: LiveRuleKind? = null,
    val ruleName: String? = null,
) {
    /** The tab of LS-11 the origin links to («Serien», «Wiederkehrend»); `null` without a rule that still exists. */
    val ruleTab: LiveRuleKind? get() = ruleKind?.takeIf { ruleId != null && it != LiveRuleKind.UNKNOWN_DEFAULT_OPEN_API }
}

/** What LS-09 shows of one recording, read from the server. */
data class LiveRecordingDetail(
    val recording: LiveRecording,
    /** «Unvollständig: 2 Lücken, zusammen 6 Minuten», counted at the time of reading. */
    val gaps: LiveGapSummary,
    /** The lost gaps in order (a switch of the source is named apart in [switches]). */
    val lost: List<LiveRecordingGap>,
    /** «Um 19:44 auf eine Ersatzquelle gewechselt.»: the times (never a source name). */
    val switches: List<Long>,
    /** What to offer to play; `null`: nothing (failed, files missing, an appointment, another profile without «Live-TV»). */
    val play: LiveRecordingPlay?,
    val origin: LiveRecordingOrigin,
)

/**
 * LS-09 «Aufnahme-Detail» (`14` 3.9): the recording with its gaps, the switches of its source, its
 * tracks and the tracks the source sends beside the stream that were not recorded (U-16), its
 * origin, the offer to play ([LiveRecordingPlay]), «Aufbewahrung» (LD-11), «Löschen» (LD-06) and
 * «Aufnahme beenden» while it runs. [gone] after the deletion: the app goes back. A 404 is
 * «nicht mehr da» (also another profile's recording, rules 2 and 12).
 */
class LiveRecordingViewModel(
    private val session: SessionManager,
    private val repository: LiveRecordingRepository,
    private val id: String,
    private val clock: () -> Long = System::currentTimeMillis,
) : ViewModel() {
    private val _state = MutableStateFlow<Loadable<LiveRecordingDetail>>(Loadable.Loading)
    val state: StateFlow<Loadable<LiveRecordingDetail>> = _state.asStateFlow()

    private val _gone = MutableStateFlow(false)

    /** The recording was deleted here: the page closes. */
    val gone: StateFlow<Boolean> = _gone.asStateFlow()

    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()

    /** A deletion of this page is on its way: its success closes the page. */
    private var deleting = false

    val writes = LiveRecordingWrites(viewModelScope, session, repository, ::said) { if (!_gone.value) load() }

    /** LD-11 with «Diese Folge immer behalten» (stage 6). */
    val retention = LiveRetentionDialog(writes)

    private fun said(message: LiveRecordingMessage) {
        if (deleting) {
            deleting = false
            if (message == LiveRecordingMessage.Deleted || message == LiveRecordingMessage.Cancelled) _gone.value = true
        }
        _messages.trySend(message)
    }

    private var shown = false

    init {
        load()
    }

    fun retry() {
        _state.value = Loadable.Loading
        load()
    }

    fun onShown() {
        if (shown) load() else shown = true
    }

    private fun load() {
        val server = session.server ?: return
        viewModelScope.launch {
            val answer = repository.get(server, id)
            if (answer.profileRequired) _messages.send(LiveRecordingMessage.ProfileRequired)
            val loaded = answer.toLoadable().mapReady(::detail)
            if (loaded is Loadable.Failed && loaded.error != LoadError.NotFound && _state.value is Loadable.Ready) return@launch
            _state.value = loaded
        }
    }

    private fun detail(recording: LiveRecording): LiveRecordingDetail {
        val switches = (recording.sourceSwitches.orEmpty() + recording.gaps.filter { it.reason == LiveRecordingGap.Reason.SOURCE_SWITCHED }.map { it.from }).distinct().sorted()
        return LiveRecordingDetail(
            recording = recording,
            gaps = LiveGapSummary.of(recording.gaps, clock()),
            lost = recording.gaps.filter { it.reason != LiveRecordingGap.Reason.SOURCE_SWITCHED },
            switches = switches,
            play = recording.playOffer(),
            origin = LiveRecordingOrigin(recording.kind, recording.createdAt, recording.ruleId, recording.ruleKind, recording.ruleName),
        )
    }

    private val row: LiveRecordingBrief? get() = (_state.value as? Loadable.Ready)?.value?.recording?.toBrief()

    /** LD-06 of this recording. */
    fun question(): LiveDeleteQuestion? = row?.let { deleteQuestion(listOf(it)) }

    /** «Löschen» (LD-06); the page closes once the server took it. */
    fun onDelete() {
        val r = row ?: return
        deleting = true
        writes.delete(r.id, r.state in LIVE_RECORDING_PLANNED)
    }

    /** «Stoppen und löschen» of a running one. */
    fun onStopAndDelete() {
        val r = row ?: return
        deleting = true
        writes.stopAndDelete(r.id)
    }

    /** «Aufnahme beenden» / «Nur stoppen, behalten». */
    fun onStop() = row?.let { writes.stop(it.id) }

    /** LD-11; [keep] «Diese Folge immer behalten» of a recording of a rule (stage 6, [LiveRetentionUi.keep]). */
    fun onRetention(choice: LiveRetentionSuggestion, keep: Boolean? = null) = row?.let { writes.retention(it, choice, keep) }

    /** «Bis Sendungsende verlängern». */
    fun onExtend() = row?.let { writes.extend(it) }
}

/** One day of LS-11: its date in the zone of the device and its appointments by start. */
data class LiveScheduledDay(val day: LocalDate, val rows: List<LiveRecordingBrief>)

/** What LS-11 shows: the appointments by day, and how many have a warning (`Notice` → LS-12). */
data class LiveScheduledUi(
    val days: Loadable<List<LiveScheduledDay>> = Loadable.Loading,
    val total: Int = 0,
    val warned: Int = 0,
    val more: Boolean = false,
    /** Stage 6: «Serien (3)», «Wiederkehrend (1)»; `null` hides the tab (no rules repository, or a server before 1.53.0). */
    val seriesCount: Int? = null,
    val recurringCount: Int? = null,
)

/**
 * LS-11 «Geplant», tab «Termine»: every coming appointment grouped by day in the zone of [clock],
 * each with its warnings (`warnings`); «Ändern» opens [planner] (LD-01 or LD-03, `actions.edit`),
 * «Abbrechen» LD-06; the notice «3 Termine mit Warnungen» from `listLiveRecordingWarnings`. «Neue
 * Aufnahme» is [LiveRecordingPlanner.manual]. Stage 6 with [rules]: the numbers of the tabs
 * «Serien» and «Wiederkehrend» ([LiveRulesViewModel] each), «Abbrechen» of an appointment of a rule
 * asks [ruleDialogs] («Nur diesen Termin auslassen» or the whole rule), «Wiederholen» of LD-03 is
 * [recurring]; their messages are [ruleMessages].
 */
class LiveScheduledViewModel(
    private val session: SessionManager,
    private val repository: LiveRecordingRepository,
    private val clock: LiveClock = LiveClock(),
    private val rules: LiveRuleRepository? = null,
) : ViewModel() {
    private val _ui = MutableStateFlow(LiveScheduledUi())
    val ui: StateFlow<LiveScheduledUi> = _ui.asStateFlow()

    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()

    private val pager = recordingPager(this, session, repository, { LiveRecordingQuery(LiveRecordingView.Upcoming) }) { answer ->
        if (answer.profileRequired) _messages.trySend(LiveRecordingMessage.ProfileRequired)
    }

    val writes = LiveRecordingWrites(viewModelScope, session, repository, { _messages.trySend(it) }) { load() }
    val planner = LiveRecordingPlanner(viewModelScope, session, repository, { _messages.trySend(it) }) { load() }

    private val _ruleMessages = Channel<LiveRuleMessage>(Channel.BUFFERED)
    val ruleMessages: Flow<LiveRuleMessage> = _ruleMessages.receiveAsFlow()

    /** LD-06 of an appointment of a rule ([fromRule]); `null` without [rules]. */
    val ruleDialogs: LiveRuleDialogs? = rules?.let { LiveRuleDialogs(viewModelScope, session, it, { m -> _ruleMessages.trySend(m) }) { load() } }

    /** LD-03 «wiederkehrend»; `null` without [rules]. */
    val recurring: LiveRecurringPlanner? = rules?.let { LiveRecurringPlanner(viewModelScope, session, it, { m -> _ruleMessages.trySend(m) }) { load() } }

    private var shown = false

    init {
        viewModelScope.launch { pager.state.collect { paged -> _ui.update { it.copy(days = group(paged), total = paged.total, more = paged.hasMore) } } }
        load()
    }

    private fun group(paged: Paged<LiveRecordingBrief>): Loadable<List<LiveScheduledDay>> = when (val items = paged.items) {
        is Loadable.Ready -> Loadable.Ready(
            items.value.sortedBy { it.start }
                .groupBy { Instant.ofEpochMilli(it.start).atZone(clock.zone()).toLocalDate() }
                .map { (day, rows) -> LiveScheduledDay(day, rows) },
        )
        Loadable.Empty -> Loadable.Empty
        Loadable.Loading -> Loadable.Loading
        is Loadable.Failed -> items
    }

    private fun load() {
        pager.refresh(keep = true)
        val server = session.server ?: return
        viewModelScope.launch {
            (repository.warnings(server) as? ApiResult.Ok)?.let { w -> _ui.update { it.copy(warned = w.value.total) } }
        }
        val rules = rules ?: return
        viewModelScope.launch {
            // A tab shows only with an answer: a server before 1.53.0 answers 404 (AK-L-292).
            val series = (rules.list(server, LiveRuleKind.SERIES, 0, 1) as? ApiResult.Ok)?.value?.total
            val recurring = (rules.list(server, LiveRuleKind.RECURRING, 0, 1) as? ApiResult.Ok)?.value?.total
            _ui.update { it.copy(seriesCount = series, recurringCount = recurring) }
        }
    }

    fun retry() = load()

    fun onShown() {
        if (shown) load() else shown = true
    }

    fun onNearEnd() = pager.loadMore()

    /** «Abbrechen» (LD-06 «Nicht aufnehmen»). */
    fun onCancel(row: LiveRecordingBrief) = writes.delete(row.id, appointment = true)

    /** «Ändern»: LD-01 for a programme, LD-03 for a manual one. */
    fun onChange(row: LiveRecordingBrief) = planner.change(row)
}

/**
 * LS-12 «Konflikte und Warnungen» (`14` 3.12): one card per appointment with its warnings. The
 * notes «Zeit geändert» and «Sommer-/Winterzeit» hide with «OK» ([onAcknowledge]); «Nicht
 * eindeutig» offers the candidates of the server ([candidates], [onChoose]); «Nicht mehr im
 * Programm» and «Sender nicht verfügbar» «Löschen»/«Abbrechen» ([onCancel]); «Doppelt geplant»
 * «Einzelaufnahme entfernen» ([onCancel]); «Anderen Sender wählen» opens LD-03 ([planner]).
 */
class LiveRecordingWarningsViewModel(
    private val session: SessionManager,
    private val repository: LiveRecordingRepository,
) : ViewModel() {
    private val _state = MutableStateFlow<Loadable<List<LiveRecordingWarnings>>>(Loadable.Loading)
    val state: StateFlow<Loadable<List<LiveRecordingWarnings>>> = _state.asStateFlow()

    private val _candidates = MutableStateFlow<Map<String, List<LiveProgrammeBrief>>>(emptyMap())

    /** The programmes to choose from per appointment («Sendung wählen»), once read. */
    val candidates: StateFlow<Map<String, List<LiveProgrammeBrief>>> = _candidates.asStateFlow()

    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()

    val writes = LiveRecordingWrites(viewModelScope, session, repository, { _messages.trySend(it) }) { load() }
    val planner = LiveRecordingPlanner(viewModelScope, session, repository, { _messages.trySend(it) }) { load() }

    private var shown = false

    init {
        load()
    }

    fun retry() {
        _state.value = Loadable.Loading
        load()
    }

    fun onShown() {
        if (shown) load() else shown = true
    }

    private fun load() {
        val server = session.server ?: return
        viewModelScope.launch {
            val answer = repository.warnings(server)
            if (answer.profileRequired) _messages.send(LiveRecordingMessage.ProfileRequired)
            val loaded = answer.toLoadable().mapReady { page ->
                page.items
                    .map { w -> w.copy(warnings = w.warnings.filter { it.kind != LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API }) }
                    .filter { it.warnings.isNotEmpty() || it.recording.matchState == LiveRecordingBrief.MatchState.AMBIGUOUS }
            }.emptyWhen { it.isEmpty() }
            if (loaded is Loadable.Failed && _state.value is Loadable.Ready) return@launch
            _state.value = loaded
        }
    }

    /** «OK» of a note: hides [kinds] of [row] (`acknowledge`). */
    fun onAcknowledge(row: LiveRecordingBrief, kinds: List<LiveWarningKind>) = update(row, LiveRecordingUpdate(rev = row.rev, acknowledge = kinds))

    /** Reads the candidates of an ambiguous appointment («Sendung wählen»). */
    fun onCandidates(row: LiveRecordingBrief) {
        val server = session.server ?: return
        viewModelScope.launch {
            val answer = repository.get(server, row.id) as? ApiResult.Ok ?: return@launch
            _candidates.update { it + (row.id to answer.value.candidates.orEmpty()) }
        }
    }

    /** The chosen programme of an ambiguous appointment. */
    fun onChoose(row: LiveRecordingBrief, ref: String) = update(row, LiveRecordingUpdate(rev = row.rev, chooseCandidate = ref))

    /** «Löschen», «Abbrechen», «Einzelaufnahme entfernen». */
    fun onCancel(row: LiveRecordingBrief) = writes.delete(row.id, appointment = true)

    /** «Anderen Sender wählen» (K-4): LD-03 with the times of the appointment. */
    fun onOtherChannel(row: LiveRecordingBrief) = planner.change(row)

    private fun update(row: LiveRecordingBrief, body: LiveRecordingUpdate) {
        val server = session.server ?: return
        viewModelScope.launch {
            when (val answer = repository.update(server, row.id, body)) {
                is ApiResult.Ok -> {
                    _messages.send(LiveRecordingMessage.Resolved)
                    load()
                }
                else -> {
                    _messages.send(messageOf(LiveRecordingFailure.of(answer)))
                    load()
                }
            }
        }
    }
}

/** One profile of LS-14 opened: its recordings and, with the own «Live-TV», its appointments and rules (read only). */
data class LiveProfileOpen(
    val recordings: Loadable<List<LiveRecordingBrief>> = Loadable.Loading,
    /** `null` without the own «Live-TV» (A-12: list, usage and delete only). */
    val scheduled: Loadable<List<LiveRecordingBrief>>? = null,
    /** Stage 6: its series and recurring rules, read only (E-28-43 (B)); `null` without the own «Live-TV» or without rules. */
    val rules: Loadable<List<LiveRule>>? = null,
)

/** A profile of LS-14 with recordings, appointments or (stage 6) rules (m-10). */
val LiveProfileRecordings.hasSomething: Boolean get() = count > 0 || (scheduled ?: 0) > 0 || (rules ?: 0) > 0

/**
 * LS-14 «Aufnahmen meiner Profile» (`14` 3.14), the primary profile only: the profiles with an age
 * limit that have recordings or appointments, each opened on demand ([onOpen]) with its recordings
 * (play and delete, without progress, DR-21) and its appointments only to read (E-28-43 (B)).
 * Without the own «Live-TV» (A-12, [LiveRecordingRights.tv] false): list, usage and delete, no
 * playing ([canPlay]) and no appointments. Deleting tells the profile in its bell (the server).
 * Stage 6 with [rules]: the series and recurring rules of an opened profile, read only, each opened
 * with its next appointments ([ruleDetails]); only with the own «Live-TV» (A-12 is for recordings).
 */
class LiveProfileRecordingsViewModel(
    private val session: SessionManager,
    private val repository: LiveRecordingRepository,
    private val rights: StateFlow<LiveRecordingRights>,
    private val rules: LiveRuleRepository? = null,
) : ViewModel() {
    private val _state = MutableStateFlow<Loadable<List<LiveProfileRecordings>>>(Loadable.Loading)
    val state: StateFlow<Loadable<List<LiveProfileRecordings>>> = _state.asStateFlow()

    private val _open = MutableStateFlow<Map<Long, LiveProfileOpen>>(emptyMap())
    val open: StateFlow<Map<Long, LiveProfileOpen>> = _open.asStateFlow()

    private val _usage = MutableStateFlow<LiveRecordingUsage?>(null)

    /** The storage of the account (LS-14 «Belegung»). */
    val usage: StateFlow<LiveRecordingUsage?> = _usage.asStateFlow()

    private val _messages = Channel<LiveRecordingMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRecordingMessage> = _messages.receiveAsFlow()

    val writes = LiveRecordingWrites(viewModelScope, session, repository, { _messages.trySend(it) }) { reload() }

    /** The opened rules of the profiles (LS-14, read only); `null` without [rules]. */
    val ruleDetails: LiveRuleDetails? = rules?.let { LiveRuleDetails(viewModelScope, session, it) }

    /** «Abspielen» only with the own «Live-TV» (`03` DR-03); without it the sentence «Zum Abspielen braucht dein Profil selbst Live-TV.» */
    val canPlay: Boolean get() = rights.value.tv

    init {
        load()
    }

    fun retry() {
        _state.value = Loadable.Loading
        load()
    }

    private fun load() {
        val server = session.server ?: return
        viewModelScope.launch {
            val answer = repository.profiles(server, 0, PROFILES)
            if (answer.profileRequired) _messages.send(LiveRecordingMessage.ProfileRequired)
            _state.value = answer.toLoadable().mapReady { page -> page.items.filter(LiveProfileRecordings::hasSomething) }.emptyWhen { it.isEmpty() }
            (repository.usage(server) as? ApiResult.Ok)?.let { _usage.value = it.value }
        }
    }

    private fun reload() {
        load()
        _open.value.keys.forEach { readProfile(it) }
        ruleDetails?.reload()
    }

    /** Opens or closes the profile [profileId]; opening reads its lists. */
    fun onOpen(profileId: Long) {
        if (profileId in _open.value) {
            _open.update { it - profileId }
            return
        }
        _open.update { it + (profileId to LiveProfileOpen(scheduled = if (rights.value.tv) Loadable.Loading else null, rules = if (withRules(profileId)) Loadable.Loading else null)) }
        readProfile(profileId)
    }

    /** The rules of [profileId] are read: with the own «Live-TV» and when the server counts some. */
    private fun withRules(profileId: Long): Boolean =
        rules != null && rights.value.tv && ((_state.value as? Loadable.Ready)?.value?.firstOrNull { it.profileId == profileId }?.rules ?: 0) > 0

    private fun readProfile(profileId: Long) {
        val server = session.server ?: return
        val withScheduled = rights.value.tv
        val withRules = withRules(profileId)
        viewModelScope.launch {
            val recordings = list(server, LiveRecordingQuery(LiveRecordingView.Library, profileId = profileId))
            val scheduled = if (withScheduled) list(server, LiveRecordingQuery(LiveRecordingView.Upcoming, profileId = profileId)) else null
            val profileRules = if (withRules) rulesOf(server, profileId) else null
            _open.update { if (profileId in it) it + (profileId to LiveProfileOpen(recordings, scheduled, profileRules)) else it }
        }
    }

    /** The series, then the recurring rules of [profileId] (the server answers them read only). */
    private suspend fun rulesOf(server: HttpUrl, profileId: Long): Loadable<List<LiveRule>> {
        val repository = rules ?: return Loadable.Empty
        val series = repository.list(server, LiveRuleKind.SERIES, 0, LIST, profileId)
        val recurring = repository.list(server, LiveRuleKind.RECURRING, 0, LIST, profileId)
        val failed = listOf(series, recurring).firstOrNull { it !is ApiResult.Ok }
        if (failed != null) return failed.toLoadable().mapReady { it.items }
        val all = (series as ApiResult.Ok).value.items + (recurring as ApiResult.Ok).value.items
        return if (all.isEmpty()) Loadable.Empty else Loadable.Ready(all)
    }

    private suspend fun list(server: HttpUrl, query: LiveRecordingQuery): Loadable<List<LiveRecordingBrief>> =
        repository.list(server, query, 0, LIST).toLoadable { it.items.isEmpty() }.mapReady { it.items }

    /** LD-06 of [row] of [profile]: «Mia sieht die Aufnahme danach nicht mehr.» with [LiveDeleteQuestion]. */
    fun question(row: LiveRecordingBrief): LiveDeleteQuestion = deleteQuestion(listOf(row))

    /** «Löschen», also when the right «Aufnahmen» of the profile or the account is off. */
    fun onDelete(row: LiveRecordingBrief) = writes.delete(row.id)

    private companion object {
        const val PROFILES = 100
        const val LIST = 100
    }
}

/** A page of recordings asks for this many rows (the server allows 100). */
internal const val RECORDING_PAGE = 60

/** [this] with [transform] on what is there; loading, empty and failed stay. */
internal inline fun <T, R> Loadable<T>.mapReady(transform: (T) -> R): Loadable<R> = when (this) {
    is Loadable.Ready -> Loadable.Ready(transform(value))
    Loadable.Empty -> Loadable.Empty
    Loadable.Loading -> Loadable.Loading
    is Loadable.Failed -> this
}

/** A loaded value that counts as nothing ([isEmpty]) is [Loadable.Empty]. */
internal inline fun <T> Loadable<T>.emptyWhen(isEmpty: (T) -> Boolean): Loadable<T> = if (this is Loadable.Ready && isEmpty(value)) Loadable.Empty else this
