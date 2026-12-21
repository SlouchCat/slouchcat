package com.slouchcat.core.browse.recordings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingMatchHit
import com.slouchcat.core.api.generated.models.LiveRecordingMatchSearch
import com.slouchcat.core.api.generated.models.LiveRecordingMatchSet
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.RecordingsRepository
import com.slouchcat.core.media.toLoadable
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** The choice of the correction: a hit of the search, or «Programmdaten behalten» (no match). */
sealed interface MatchChoice {
    data class Hit(val hit: LiveRecordingMatchHit) : MatchChoice

    data object Keep : MatchChoice
}

/** The dialog «Metadaten korrigieren». */
data class RecordingMatchUiState(
    val query: String = "",
    /** The year that narrows the search; `null` without one. */
    val year: Int? = null,
    /** The hits of the last search ([Loadable.Empty]: «Kein Treffer»); `null` before the first. */
    val hits: Loadable<List<LiveRecordingMatchHit>>? = null,
    val choice: MatchChoice? = null,
    val saving: Boolean = false,
) {
    /** «Speichern» needs a choice (web `match.required`). */
    val canSave: Boolean get() = choice != null && !saving
}

sealed interface RecordingMatchMessage {
    /** Saved; [matched]: a hit, else the programme data stay. The page reads the recording again. */
    data class Saved(val matched: Boolean) : RecordingMatchMessage

    data class Failed(val code: String?) : RecordingMatchMessage
}

/**
 * The correction of the metadata of one recording (concept 32 14.3, web `RecordingMatchDialog`) for
 * both apps: search TMDB for a title and year, pick a hit or keep the programme data, save. The
 * server checks that the profile may change the recording (403 `recording_not_yours`, rule 12).
 * [initialQuery]: the title the recording shows; [season] and [episode] of an episode go with a show.
 */
class RecordingMatchViewModel(
    private val session: SessionManager,
    private val repository: RecordingsRepository,
    private val recordingId: String,
    initialQuery: String = "",
    private val season: Int? = null,
    private val episode: Int? = null,
) : ViewModel() {
    private val _state = MutableStateFlow(RecordingMatchUiState(query = initialQuery))
    val state: StateFlow<RecordingMatchUiState> = _state.asStateFlow()
    private var searchJob: Job? = null

    private val _messages = Channel<RecordingMatchMessage>(Channel.BUFFERED)
    val messages: Flow<RecordingMatchMessage> = _messages.receiveAsFlow()

    fun onQuery(text: String) = _state.update { it.copy(query = text) }

    fun onYear(year: Int?) = _state.update { it.copy(year = year) }

    fun onSearch() {
        val query = _state.value.query.trim()
        val server = session.server ?: return
        if (query.isEmpty()) return
        searchJob?.cancel()
        _state.update { it.copy(hits = Loadable.Loading, choice = (it.choice as? MatchChoice.Keep)) }
        searchJob = viewModelScope.launch {
            val result = repository.searchMatch(server, recordingId, LiveRecordingMatchSearch(query = query.take(MAX_QUERY), year = _state.value.year))
            _state.update { it.copy(hits = result.toLoadable { hits -> hits.isEmpty() }) }
        }
    }

    fun onChoose(choice: MatchChoice) = _state.update { if (it.saving) it else it.copy(choice = choice) }

    fun onSave() {
        val choice = _state.value.choice ?: return
        val server = session.server ?: return
        if (_state.value.saving) return
        _state.update { it.copy(saving = true) }
        viewModelScope.launch {
            val result = when (choice) {
                is MatchChoice.Hit -> {
                    val show = choice.hit.media == LiveRecordingMatchHit.Media.LiveRecordingHitShow
                    repository.setMatch(
                        server,
                        recordingId,
                        LiveRecordingMatchSet(
                            media = if (show) LiveRecordingMatchSet.Media.LiveRecordingSetShow else LiveRecordingMatchSet.Media.LiveRecordingSetMovie,
                            tmdbId = choice.hit.tmdbId,
                            season = season.takeIf { show },
                            episode = episode.takeIf { show },
                        ),
                    )
                }
                MatchChoice.Keep -> repository.clearMatch(server, recordingId)
            }
            _state.update { it.copy(saving = false) }
            _messages.send(if (result is ApiResult.Ok) RecordingMatchMessage.Saved(matched = choice is MatchChoice.Hit) else RecordingMatchMessage.Failed(result.problemCode()))
        }
    }

    private companion object {
        /** The longest search text the server takes. */
        const val MAX_QUERY = 100
    }
}
