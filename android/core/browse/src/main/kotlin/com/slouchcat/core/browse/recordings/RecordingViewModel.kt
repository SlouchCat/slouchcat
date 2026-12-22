package com.slouchcat.core.browse.recordings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.media.data.RecordingsRepository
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

/**
 * The details of one recording. [recording]: [Loadable.Failed] with [LoadError.NotFound] when it is
 * gone or not for this profile (404, rule 12).
 */
data class RecordingUiState(
    val recording: Loadable<LiveRecording> = Loadable.Loading,
    /** A change is on its way. */
    val busy: Boolean = false,
) {
    private val shown: LiveRecording? get() = (recording as? Loadable.Ready)?.value

    /** The server lets this profile change the recording (`canEdit`); the buttons follow it. */
    val canEdit: Boolean get() = shown?.canEdit == true

    /** «Abspielen» once something is recorded: running, completed or incomplete. */
    val playable: Boolean get() = shown?.state in PLAYABLE

    /** «Absagen» or «Beenden»: planned, waiting or running. */
    val stoppable: Boolean get() = canEdit && shown?.state in OPEN

    /** «Löschen»: an ended recording. */
    val deletable: Boolean get() = canEdit && shown?.state.let { it != null && it !in OPEN }

    private companion object {
        val OPEN = setOf(LiveRecordingState.LiveRecordingStatePlanned, LiveRecordingState.LiveRecordingStateWaiting, LiveRecordingState.LiveRecordingStateRecording)
        val PLAYABLE = setOf(LiveRecordingState.LiveRecordingStateRecording, LiveRecordingState.LiveRecordingStateCompleted, LiveRecordingState.LiveRecordingStateIncomplete)
    }
}

sealed interface RecordingMessage {
    data object Stopped : RecordingMessage

    /** Deleted: the page goes back. */
    data object Deleted : RecordingMessage

    data class Failed(val code: String?) : RecordingMessage
}

/**
 * The details of one recording (web `/tv/recordings/:id`, concept 32 14.3, E-M10), shared by both
 * apps: the recording as the server shows it to the profile, «Absagen»/«Beenden» and «Löschen» when
 * `canEdit` says so. The player is opened by id (`LiveRecordingStarter`), never by what this page
 * read: a new reading with another title starts nothing again (W-2).
 */
class RecordingViewModel(
    private val session: SessionManager,
    private val repository: RecordingsRepository,
    val recordingId: String,
) : ViewModel() {
    val images: ServerImages? = session.server?.let(::ServerImages)
    private val _state = MutableStateFlow(RecordingUiState())
    val state: StateFlow<RecordingUiState> = _state.asStateFlow()

    private val _messages = Channel<RecordingMessage>(Channel.BUFFERED)
    val messages: Flow<RecordingMessage> = _messages.receiveAsFlow()

    init {
        load()
    }

    private var reading = 0

    private fun load(keep: Boolean = false) {
        val server = session.server ?: return _state.update { it.copy(recording = Loadable.Failed(LoadError.Offline)) }
        if (!keep) _state.update { it.copy(recording = Loadable.Loading) }
        val mine = ++reading
        viewModelScope.launch {
            val result = repository.recording(server, recordingId)
            // An older reading that answers late changes nothing (hint 13 of the review).
            if (mine != reading) return@launch
            // A passing failure while the recording is shown (no answer, 5xx, a timeout): the last
            // reading stays, a running one keeps growing on the page; gone (404) is said at once.
            val passing = result !is ApiResult.Ok && result != ApiResult.NotFound
            if (keep && passing && _state.value.recording is Loadable.Ready) return@launch
            _state.update { it.copy(recording = result.toLoadable()) }
        }
    }

    fun retry() = load()

    /** Back on the page, or at the planned end of a running recording: read again, the page stays. */
    fun onResume() = load(keep = true)

    fun onStop() = change(RecordingMessage.Stopped) { server -> repository.stop(server, recordingId) }

    fun onDelete() = change(RecordingMessage.Deleted) { server -> repository.delete(server, recordingId) }

    private fun change(done: RecordingMessage, call: suspend (okhttp3.HttpUrl) -> ApiResult<Unit>) {
        val server = session.server ?: return
        if (_state.value.busy) return
        _state.update { it.copy(busy = true) }
        viewModelScope.launch {
            val result = call(server)
            _state.update { it.copy(busy = false) }
            when {
                result is ApiResult.Ok -> _messages.send(done)
                result == ApiResult.NotFound -> Unit
                else -> _messages.send(RecordingMessage.Failed(result.problemCode()))
            }
            if (done != RecordingMessage.Deleted || result !is ApiResult.Ok) load(keep = true)
        }
    }
}
