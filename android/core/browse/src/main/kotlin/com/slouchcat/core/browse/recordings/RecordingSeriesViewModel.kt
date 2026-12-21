package com.slouchcat.core.browse.recordings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.api.map
import com.slouchcat.core.media.CursorPage
import com.slouchcat.core.media.CursorPageLoader
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.media.data.RecordingsRepository
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/**
 * The page of a recorded series. [episodes]: its ended recordings, by season and episode;
 * [running]: those that record now; [rule]: its series rule, if there is one.
 */
data class RecordingSeriesUiState(
    val episodes: Paged<LiveRecording> = Paged(),
    val running: List<LiveRecording> = emptyList(),
    val rule: LiveRecordingRule? = null,
    /** The rules are read (with or without one of this series). */
    val rulesRead: Boolean = false,
    /** Every page of «Läuft gerade» is read; `false` while it loads or after a page failed. */
    val runningRead: Boolean = false,
) {
    /**
     * Nothing of this series is there for the profile (web W-3): 404 of the list, or an empty list,
     * nothing running and no rule, each of them read (hint 12 of the review).
     */
    val missing: Boolean get() = episodes.items == Loadable.Failed(LoadError.NotFound) ||
        (episodes.items == Loadable.Empty && runningRead && running.isEmpty() && rulesRead && rule == null)

    /** The episodes the page shows: the running ones first, then the ended ones, each once. */
    val shown: List<LiveRecording> get() = running + episodes.loaded.filter { ended -> running.none { it.id == ended.id } }
}

/**
 * A recorded series (web `/tv/recordings/series/:key`, concept 32 14.4) for both apps: the group
 * of the view `library` (`series`), the running recordings of the account with the same series key
 * and its rule. What the profile sees in each list is the server's (rule 12); the app only puts the
 * lists side by side by the key the server gives.
 */
class RecordingSeriesViewModel(
    private val session: SessionManager,
    private val repository: RecordingsRepository,
    val seriesKey: String,
) : ViewModel() {
    val images: ServerImages? = session.server?.let(::ServerImages)
    private val local = MutableStateFlow(RecordingSeriesUiState())

    private val episodes = CursorPageLoader<LiveRecording, LiveRecording>(viewModelScope, map = { it }, key = { it.id }) { cursor ->
        val server = session.server ?: return@CursorPageLoader ApiResult.Offline
        repository.list(server, LiveRecordingView.LiveRecordingViewLibrary, cursor = cursor, series = seriesKey).map { CursorPage(it.items, it.total, it.nextCursor) }
    }

    val state: StateFlow<RecordingSeriesUiState> = combine(local, episodes.state) { own, list -> own.copy(episodes = list) }
        .stateIn(viewModelScope, SharingStarted.Eagerly, RecordingSeriesUiState())

    /** The number of the latest reading: an older one that answers late changes nothing (N-7 of the second review). */
    private var reading = 0

    init {
        load()
    }

    private fun load(keep: Boolean = false) {
        episodes.refresh(keep)
        val server = session.server ?: return
        val mine = ++reading
        viewModelScope.launch { loadRunning(server, mine) }
        viewModelScope.launch {
            val rules = repository.rules(server)
            if (mine != reading) return@launch
            if (rules is ApiResult.Ok) local.update { it.copy(rule = rules.value.firstOrNull { rule -> rule.seriesKey == seriesKey }, rulesRead = true) }
        }
    }

    /**
     * Every page of `running`: the account's running recordings are few, an episode may be on any
     * page (web H-g). A page that fails leaves the last list and [RecordingSeriesUiState.runningRead]
     * `false`; more than [MAX_RUNNING_PAGES] pages count as read with the episodes found so far.
     */
    private suspend fun loadRunning(server: HttpUrl, mine: Int) {
        val all = mutableListOf<LiveRecording>()
        var cursor: String? = null
        var pages = 0
        while (pages++ < MAX_RUNNING_PAGES) {
            val answer = repository.list(server, LiveRecordingView.LiveRecordingViewRunning, cursor = cursor)
            if (mine != reading) return
            val list = (answer as? ApiResult.Ok)?.value ?: return local.update { it.copy(runningRead = false) }
            all += list.items
            cursor = list.nextCursor ?: break
        }
        local.update { it.copy(running = all.filter { entry -> entry.seriesKey == seriesKey }, runningRead = true) }
    }

    fun retry() = load()

    /** Back on the page, after a change of an episode or at the end of a running one. */
    fun onResume() = load(keep = true)

    fun onMore() = episodes.loadMore()

    private companion object {
        const val MAX_RUNNING_PAGES = 10
    }
}
