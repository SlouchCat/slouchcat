package com.slouchcat.core.browse.recordings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.map
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingStorage
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.media.CursorPage
import com.slouchcat.core.media.CursorPageLoader
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.media.data.RecordingFilter
import com.slouchcat.core.media.data.RecordingsRepository
import com.slouchcat.core.media.toLoadable
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import okhttp3.HttpUrl

/** The tabs of «Aufnahmen» (web `/tv/recordings`, concept 32 14.2): three views of the server and the series rules. */
enum class RecordingsTab(val view: LiveRecordingView?) {
    Library(LiveRecordingView.LiveRecordingViewLibrary),
    Running(LiveRecordingView.LiveRecordingViewRunning),
    Upcoming(LiveRecordingView.LiveRecordingViewUpcoming),
    Rules(null),
}

/**
 * The area «Aufnahmen». [storage]: [Loadable.Ready] when the profile has recordings, [Loadable.Empty]
 * when the account has no recording folder (`unset`), [Loadable.Failed] with [LoadError.NotFound]
 * without the TV right: then the apps show nothing of the recordings (L-2, E-M9).
 */
data class RecordingsUiState(
    val storage: Loadable<LiveRecordingStorage> = Loadable.Loading,
    val tab: RecordingsTab = RecordingsTab.Library,
    /** The kind of «Fertig» (E-M3). */
    val filter: RecordingFilter = RecordingFilter.All,
    /** The text of the search field of «Fertig» (the phone; the TV has none, E-M22). */
    val text: String = "",
    /** The search the list «Fertig» was read with; `null` without one. */
    val query: String? = null,
    /** The submitted text was shorter than the server takes (hint 13 of the review): the page says so; typing clears it. */
    val tooShort: Boolean = false,
    val library: Paged<LiveRecording> = Paged(),
    val running: Paged<LiveRecording> = Paged(),
    val upcoming: Paged<LiveRecording> = Paged(),
    val rules: Loadable<List<LiveRecordingRule>> = Loadable.Loading,
    /** Recordings and rules whose change is on its way. */
    val busy: Set<String> = emptySet(),
) {
    /** The profile has recordings (L-2): the area, the buttons and the marks are there. */
    val available: Boolean get() = storage is Loadable.Ready

    /** The number at a tab: what the server counts for the view, the rules the list holds. */
    fun count(tab: RecordingsTab): Int = when (tab) {
        RecordingsTab.Library -> library.total
        RecordingsTab.Running -> running.total
        RecordingsTab.Upcoming -> upcoming.total
        RecordingsTab.Rules -> (rules as? Loadable.Ready)?.value?.size ?: 0
    }
}

/** What the area tells once. */
sealed interface RecordingsMessage {
    /** A planned or waiting recording was called off, a running one ended. */
    data object Stopped : RecordingsMessage

    data object Deleted : RecordingsMessage

    data object RuleDeleted : RecordingsMessage

    /** A change failed; [code] the problem's code ([recordingErrorRes]). */
    data class Failed(val code: String?) : RecordingsMessage
}

/**
 * The area «Aufnahmen» of both apps (concept 32 14.2 to 14.4 and 14.8, package 7): the storage of
 * the account, the tabs «Fertig», «Läuft gerade», «Geplant» and «Serienregeln» with the numbers of
 * the server, filter and search of «Fertig», and the changes of a list: call off or end, delete,
 * delete a rule. Which entries there are and which a profile may change come from the server
 * (`canEdit`, 403 `recording_not_yours`; rule 12).
 */
class RecordingsViewModel(
    private val session: SessionManager,
    private val repository: RecordingsRepository,
    initialTab: RecordingsTab = RecordingsTab.Library,
) : ViewModel() {
    /** The images of the cards (posters of a match, logos of the channels). */
    val images: ServerImages? = session.server?.let(::ServerImages)
    private val local = MutableStateFlow(RecordingsUiState(tab = initialTab))

    private fun pager(view: LiveRecordingView, library: Boolean = false) = CursorPageLoader<LiveRecording, LiveRecording>(viewModelScope, map = { it }, key = { it.id }) { cursor ->
        val server = session.server ?: return@CursorPageLoader ApiResult.Offline
        val now = local.value
        repository.list(
            server,
            view,
            cursor = cursor,
            query = now.query.takeIf { library },
            filter = if (library) now.filter else RecordingFilter.All,
        ).map { CursorPage(it.items, it.total, it.nextCursor) }
    }

    private val library = pager(LiveRecordingView.LiveRecordingViewLibrary, library = true)
    private val running = pager(LiveRecordingView.LiveRecordingViewRunning)
    private val upcoming = pager(LiveRecordingView.LiveRecordingViewUpcoming)

    val state: StateFlow<RecordingsUiState> = combine(local, library.state, running.state, upcoming.state) { own, done, now, planned ->
        own.copy(library = done, running = now, upcoming = planned)
    }.stateIn(viewModelScope, SharingStarted.Eagerly, RecordingsUiState(tab = initialTab))

    private val _messages = Channel<RecordingsMessage>(Channel.BUFFERED)
    val messages: Flow<RecordingsMessage> = _messages.receiveAsFlow()

    /** The number of the latest reading: an older one that answers late changes nothing (hint 13 of the review). */
    private var reading = 0

    init {
        load()
    }

    private fun load(keep: Boolean = false) {
        val server = session.server ?: return local.update { it.copy(storage = Loadable.Failed(LoadError.Offline)) }
        if (!keep) local.update { it.copy(storage = Loadable.Loading) }
        val mine = ++reading
        viewModelScope.launch {
            val answer = repository.storage(server)
            if (mine != reading) return@launch
            val storage = when (val result = answer) {
                is ApiResult.Ok -> if (result.value.state == LiveRecordingFolderState.LiveRecordingFolderStateUnset) Loadable.Empty else Loadable.Ready(result.value)
                else -> result.toLoadable().let { it as? Loadable.Failed ?: Loadable.Failed(LoadError.Failed) }
            }
            // No answer while the area is shown: it stays as it is.
            if (keep && storage == Loadable.Failed(LoadError.Offline) && local.value.available) return@launch
            local.update { it.copy(storage = storage) }
            if (storage !is Loadable.Ready) return@launch
            library.refresh(keep)
            running.refresh(keep)
            upcoming.refresh(keep)
            loadRules(keep, mine)
        }
    }

    private suspend fun loadRules(keep: Boolean, mine: Int) {
        val server = session.server ?: return
        if (!keep) local.update { it.copy(rules = Loadable.Loading) }
        val result = repository.rules(server)
        if (mine != reading) return
        if (keep && result !is ApiResult.Ok && local.value.rules is Loadable.Ready) return
        local.update { it.copy(rules = result.toLoadable { list -> list.isEmpty() }) }
    }

    fun retry() = load()

    /**
     * «Erneut versuchen» of one list that did not load: only that list again, the others and the
     * storage stay as they are (H-9 of the review of 7c). Without the storage the whole page loads.
     */
    fun retry(tab: RecordingsTab) {
        if (!local.value.available) return load()
        when (tab) {
            RecordingsTab.Library -> library.refresh()
            RecordingsTab.Running -> running.refresh()
            RecordingsTab.Upcoming -> upcoming.refresh()
            RecordingsTab.Rules -> viewModelScope.launch { loadRules(keep = false, mine = reading) }
        }
    }

    /** Back on the page (a recording may have started or ended meanwhile): everything again, the lists stay while it loads. */
    fun onResume() = load(keep = true)

    fun onTab(tab: RecordingsTab) = local.update { it.copy(tab = tab) }

    fun onFilter(filter: RecordingFilter) {
        if (filter == local.value.filter) return
        local.update { it.copy(filter = filter) }
        if (local.value.available) library.refresh()
    }

    /** The text of the search field, at most [MAX_QUERY] characters (the server's rule). */
    fun onText(text: String) {
        local.update { it.copy(text = text.take(MAX_QUERY), tooShort = false) }
        if (text.isBlank() && local.value.query != null) onSubmit()
    }

    /** Searches «Fertig» for the text: at least two characters (the server's rule; shorter: [RecordingsUiState.tooShort]), an empty text shows all again. */
    fun onSubmit() {
        val text = local.value.text.trim()
        val query = text.takeIf { it.length >= MIN_QUERY }
        if (text.isNotEmpty() && query == null) return local.update { it.copy(tooShort = true) }
        if (query == local.value.query) return
        local.update { it.copy(query = query) }
        if (local.value.available) library.refresh()
    }

    fun onClear() {
        local.update { it.copy(text = "") }
        onSubmit()
    }

    fun onMore(tab: RecordingsTab) = when (tab) {
        RecordingsTab.Library -> library.loadMore()
        RecordingsTab.Running -> running.loadMore()
        RecordingsTab.Upcoming -> upcoming.loadMore()
        RecordingsTab.Rules -> Unit
    }

    /** Calls off a planned or waiting recording, ends a running one (after the page's question). */
    fun onStop(recording: LiveRecording) = change(recording.id, RecordingsMessage.Stopped) { server -> repository.stop(server, recording.id) }

    /** Deletes an ended recording for the whole account (after the page's question). */
    fun onDelete(recording: LiveRecording) = change(recording.id, RecordingsMessage.Deleted) { server -> repository.delete(server, recording.id) }

    /** Deletes a series rule; its recordings stay. */
    fun onDeleteRule(rule: LiveRecordingRule) = change(rule.id, RecordingsMessage.RuleDeleted) { server -> repository.deleteRule(server, rule.id) }

    private fun change(id: String, done: RecordingsMessage, call: suspend (HttpUrl) -> ApiResult<Unit>) {
        val server = session.server ?: return
        if (id in local.value.busy) return
        local.update { it.copy(busy = it.busy + id) }
        viewModelScope.launch {
            val result = call(server)
            local.update { it.copy(busy = it.busy - id) }
            when (result) {
                is ApiResult.Ok -> _messages.send(done)
                // Gone meanwhile (another profile, the end of the recording): the lists say it.
                ApiResult.NotFound -> Unit
                else -> _messages.send(RecordingsMessage.Failed(result.problemCode()))
            }
            load(keep = true)
        }
    }

    companion object {
        /** The shortest search the server takes (`q`, 2 to 100 characters). */
        const val MIN_QUERY = 2
        const val MAX_QUERY = 100
    }
}

/** The problem's code of a refused call; `network` without an answer, `null` for anything else. */
internal fun ApiResult<*>.problemCode(): String? = when (this) {
    is ApiResult.Failed -> code
    is ApiResult.NotAllowed -> code
    ApiResult.Offline -> "network"
    ApiResult.NotFound -> "not_found"
    else -> null
}

/** The code of the field error of [field] in a 422 of the contract (`errors[].field`, `errors[].code`); `null` without one. */
internal fun ApiResult<*>.fieldCode(field: String): String? {
    val problem = (this as? ApiResult.Failed)?.takeIf { it.status == 422 }?.problem ?: return null
    return (problem["errors"] as? JsonArray).orEmpty().firstNotNullOfOrNull { error ->
        val fields = error as? JsonObject ?: return@firstNotNullOfOrNull null
        if ((fields["field"] as? JsonPrimitive)?.content != field) null else (fields["code"] as? JsonPrimitive)?.content
    }
}
