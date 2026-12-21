package com.slouchcat.core.browse.recordings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingRuleCreate
import com.slouchcat.core.media.data.RecordingOrder
import com.slouchcat.core.media.data.RecordingsRepository
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import okhttp3.HttpUrl
import java.time.OffsetDateTime

/** What an order or change from the guide, the channel list or the live player tells once. */
sealed interface RecordingActionMessage {
    /** A single or instant recording is ordered; [hidden]: it stands, but this profile may not see it (202). */
    data class Recorded(val hidden: Boolean) : RecordingActionMessage

    /** A series rule is set (and with [withRunning] the running episode records too, E-M11). */
    data class SeriesRecorded(val withRunning: Boolean) : RecordingActionMessage

    /** E-M11, half a success: the rule stands, the running episode does not record; [code] says why. */
    data class SeriesWithoutRunning(val code: String?) : RecordingActionMessage

    data object Stopped : RecordingActionMessage

    data object RuleDeleted : RecordingActionMessage

    /** An ended recording (an episode of a series, E-M6) is deleted for the whole account. */
    data object Deleted : RecordingActionMessage

    /** Refused; [code] for [recordingErrorRes]. */
    data class Failed(val code: String?) : RecordingActionMessage
}

/**
 * The orders and changes of recordings outside «Aufnahmen» (concept 32 14.5 to 14.7): record a
 * programme, record now (with a length), record a series, also from a running programme with its
 * running episode (E-M11: the rule, then an instant recording), call off or end a recording, delete
 * a rule. Which programme may be recorded and which mark a profile may change is the server's
 * (`canEdit` of the marks, V-6; rule 12). After each answer the page reads its marks again.
 */
class RecordingActionsViewModel(
    private val session: SessionManager,
    private val repository: RecordingsRepository,
) : ViewModel() {
    private val _busy = MutableStateFlow(false)

    /** An order or change is on its way: the dialog's buttons wait. */
    val busy: StateFlow<Boolean> = _busy.asStateFlow()

    private val _messages = Channel<RecordingActionMessage>(Channel.BUFFERED)
    val messages: Flow<RecordingActionMessage> = _messages.receiveAsFlow()

    /** Records the programme of [channelId] that starts at [programmeStart]. */
    fun onRecord(channelId: Long, programmeStart: OffsetDateTime) = run { server ->
        order(repository.create(server, LiveRecordingCreate(channelId, programmeStart = programmeStart)))
    }

    /** Records [channelId] from now; [minutes] when no programme is known (30 to 180). */
    fun onRecordNow(channelId: Long, minutes: LiveRecordingCreate.Minutes? = null) = run { server ->
        val first = repository.create(server, LiveRecordingCreate(channelId, instant = true, minutes = minutes))
        // The server may know a programme the client does not (422 `minutes` `not_allowed`): once
        // more without the length, the server records the programme (web `RecordDialog`).
        val again = minutes != null && first.fieldCode(MINUTES) == NOT_ALLOWED
        order(if (again) repository.create(server, LiveRecordingCreate(channelId, instant = true)) else first)
    }

    /**
     * Records the series of the programme; [withRunning] for a programme that runs now: the rule
     * does not plan it, so an instant recording follows (E-M11). When the second call is refused,
     * the rule stands and [RecordingActionMessage.SeriesWithoutRunning] names why.
     */
    fun onRecordSeries(channelId: Long, programmeStart: OffsetDateTime, withRunning: Boolean = false) = run { server ->
        when (val rule = repository.createRule(server, LiveRecordingRuleCreate(channelId, programmeStart))) {
            is ApiResult.Ok -> if (!withRunning) {
                RecordingActionMessage.SeriesRecorded(withRunning = false)
            } else {
                when (val now = repository.create(server, LiveRecordingCreate(channelId, instant = true))) {
                    is ApiResult.Ok -> RecordingActionMessage.SeriesRecorded(withRunning = true)
                    else -> RecordingActionMessage.SeriesWithoutRunning(now.problemCode())
                }
            }
            else -> RecordingActionMessage.Failed(rule.problemCode())
        }
    }

    /** Calls off or ends the recording of a mark. */
    fun onStop(recordingId: String) = run { server ->
        repository.stop(server, recordingId).let { if (it is ApiResult.Ok) RecordingActionMessage.Stopped else RecordingActionMessage.Failed(it.problemCode()) }
    }

    /** Deletes an ended recording, one episode of a series at a time (E-M6), after the page's question. */
    fun onDelete(recordingId: String) = run { server ->
        repository.delete(server, recordingId).let { if (it is ApiResult.Ok) RecordingActionMessage.Deleted else RecordingActionMessage.Failed(it.problemCode()) }
    }

    /** Deletes the series rule of a mark; its recordings stay. */
    fun onDeleteRule(ruleId: String) = run { server ->
        repository.deleteRule(server, ruleId).let { if (it is ApiResult.Ok) RecordingActionMessage.RuleDeleted else RecordingActionMessage.Failed(it.problemCode()) }
    }

    private fun order(result: ApiResult<RecordingOrder<*>>): RecordingActionMessage = when (result) {
        is ApiResult.Ok -> RecordingActionMessage.Recorded(hidden = result.value == RecordingOrder.Hidden)
        else -> RecordingActionMessage.Failed(result.problemCode())
    }

    private fun run(call: suspend (HttpUrl) -> RecordingActionMessage) {
        val server = session.server ?: return
        if (_busy.value) return
        _busy.value = true
        viewModelScope.launch {
            val message = call(server)
            _busy.value = false
            _messages.send(message)
        }
    }

    private companion object {
        const val MINUTES = "minutes"
        const val NOT_ALLOWED = "not_allowed"
    }
}
