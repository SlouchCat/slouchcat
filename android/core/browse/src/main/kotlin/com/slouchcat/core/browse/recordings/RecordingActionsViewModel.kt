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
import java.time.Instant
import java.time.OffsetDateTime

/** What an order or change from the guide, the channel list or the live player tells once. */
sealed interface RecordingActionMessage {
    /**
     * A single or instant recording is ordered; [hidden]: it stands, but this profile may not see it
     * (202). [planned]: the server takes the programme from its start; else it records from now.
     */
    data class Recorded(val hidden: Boolean, val planned: Boolean = false) : RecordingActionMessage

    /** A series rule is set (and with [withRunning] the running episode records too, E-M11). */
    data class SeriesRecorded(val withRunning: Boolean) : RecordingActionMessage

    /** E-M11, half a success: the rule stands, the running episode does not record; [code] says why, or it is [over]. */
    data class SeriesWithoutRunning(val code: String?, val over: Boolean = false) : RecordingActionMessage

    /** The programme ended while the order was on its way: nothing is ordered. */
    data object Over : RecordingActionMessage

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
 *
 * Every order from now of a known programme names it by its start: the server records that one while
 * it runs and refuses with 409 `programme_changed` otherwise (a programme that moved, a clock that is
 * ahead); nothing more is ordered then, and the page reads the guide and the list again. Only a length
 * without a programme goes without.
 *
 * Whether a programme has begun is the server's as well: one that was still to come when its dialog
 * opened is ordered by its start, whatever the device's clock says. Were that clock ahead, «from now»
 * would record the programme before it. Only when the server refuses it (409 `programme_changed`) and
 * the clock says that it runs, it is recorded from now.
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

    /** Records the programme of [channelId] from [start] to [end] that had not begun when its dialog opened; [now]: the device's clock. */
    fun onRecord(channelId: Long, start: OffsetDateTime, end: OffsetDateTime?, now: () -> Instant) = run { server ->
        val placed = place(server, channelId, start, end, now)
        if (placed == null) RecordingActionMessage.Over else order(placed.answer, placed.planned)
    }

    /** Records from now the programme of [channelId] that began at [start] and runs until [end]; [now]: the device's clock. */
    fun onRecordRunning(channelId: Long, start: OffsetDateTime, end: OffsetDateTime?, now: () -> Instant) = run { server ->
        val placed = fromNow(server, channelId, start, end, now)
        if (placed == null) RecordingActionMessage.Over else order(placed.answer)
    }

    /** Records [channelId] from now without a programme; [minutes]: the length (30 to 180). */
    fun onRecordNow(channelId: Long, minutes: LiveRecordingCreate.Minutes? = null) = run { server ->
        val first = repository.create(server, LiveRecordingCreate(channelId, instant = true, minutes = minutes))
        // The server may know a programme the client does not (422 `minutes` `not_allowed`): once
        // more without the length, the server records the programme (web `RecordDialog`).
        val again = minutes != null && first.fieldCode(MINUTES) == NOT_ALLOWED
        order(if (again) repository.create(server, LiveRecordingCreate(channelId, instant = true)) else first)
    }

    /**
     * Records the series of the programme from [start] to [end]; [running]: it ran already when its
     * dialog opened, so the rule does not plan it and an instant recording follows (E-M11). One that
     * has begun since by the device's clock [now] is ordered as [onRecord] does; where the rule has
     * planned it, the server answers with that recording. When the second call is refused, the rule
     * stands and [RecordingActionMessage.SeriesWithoutRunning] names why.
     */
    fun onRecordSeries(channelId: Long, start: OffsetDateTime, end: OffsetDateTime?, running: Boolean, now: () -> Instant) = run { server ->
        val rule = repository.createRule(server, LiveRecordingRuleCreate(channelId, start))
        if (rule !is ApiResult.Ok) return@run RecordingActionMessage.Failed(rule.problemCode())
        val placed = when {
            running -> fromNow(server, channelId, start, end, now)
            start.toInstant() <= now() -> place(server, channelId, start, end, now)
            else -> return@run RecordingActionMessage.SeriesRecorded(withRunning = false)
        }
        when {
            placed == null -> RecordingActionMessage.SeriesWithoutRunning(null, over = true)
            placed.answer is ApiResult.Ok -> RecordingActionMessage.SeriesRecorded(withRunning = !placed.planned)
            else -> RecordingActionMessage.SeriesWithoutRunning(placed.answer.problemCode())
        }
    }

    /** The server's [answer] to a programme ordered by its start ([planned]) or from now. */
    private class Placed(val answer: ApiResult<RecordingOrder<*>>, val planned: Boolean)

    /** Orders a programme by its start, and from now only where the server refuses it and it runs; `null`: it is over. */
    private suspend fun place(server: HttpUrl, channelId: Long, start: OffsetDateTime, end: OffsetDateTime?, now: () -> Instant): Placed? {
        val answer = repository.create(server, LiveRecordingCreate(channelId, programmeStart = start))
        val refused = answer !is ApiResult.Ok && answer.problemCode() == PROGRAMME_CHANGED
        return if (refused && start.toInstant() <= now()) fromNow(server, channelId, start, end, now) else Placed(answer, planned = true)
    }

    /**
     * Records from now the programme that began at [start], while it runs: the server refuses another
     * (409 `programme_changed`). `null` when it is over by [now]: nothing is ordered.
     */
    private suspend fun fromNow(server: HttpUrl, channelId: Long, start: OffsetDateTime, end: OffsetDateTime?, now: () -> Instant): Placed? =
        if (end != null && end.toInstant() <= now()) null else Placed(repository.create(server, LiveRecordingCreate(channelId, programmeStart = start, instant = true)), planned = false)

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

    private fun order(result: ApiResult<RecordingOrder<*>>, planned: Boolean = false): RecordingActionMessage = when (result) {
        is ApiResult.Ok -> RecordingActionMessage.Recorded(hidden = result.value == RecordingOrder.Hidden, planned = planned)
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
        const val PROGRAMME_CHANGED = "programme_changed"
    }
}
