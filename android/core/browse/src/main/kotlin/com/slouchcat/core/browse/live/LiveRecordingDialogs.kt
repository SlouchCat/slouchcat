package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingCreated
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingPreview
import com.slouchcat.core.api.generated.models.LiveRecordingUpdate
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRecordingsDeletedSkippedInner
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.media.data.LiveRecordingQuery
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRecordingSort
import com.slouchcat.core.media.data.LiveRecordingView
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/** A short message of the recordings (a toast of the app, or the way to the profile picker). */
sealed interface LiveRecordingMessage {
    /** LD-01, LD-03: «‹Testsendung› wird aufgenommen.» (`live.recordings.plan.saved`). */
    data class Planned(val title: String) : LiveRecordingMessage

    /** A change of an appointment or its retention was saved (`live.recordings.plan.changedSaved`, `live.recordings.retention.saved`). */
    data object Changed : LiveRecordingMessage

    /** LD-04: «Aufnahme läuft bis 21:55.»; [until] `null`: «Aufnahme läuft, bis du sie beendest.» */
    data class Started(val until: Long?) : LiveRecordingMessage

    /** «Aufnahme beenden»: it stopped and is kept (`live.recordings.stopped`). */
    data object Stopped : LiveRecordingMessage

    /** «Bis Sendungsende verlängern». */
    data object Extended : LiveRecordingMessage

    /** LD-06: one recording deleted (`live.recordings.delete.done`). */
    data object Deleted : LiveRecordingMessage

    /** LD-06: an appointment is not made (`live.recordings.delete.doneAppointment`). */
    data object Cancelled : LiveRecordingMessage

    /** LD-06 for several: [deleted] gone, [running] stay until stopped (`live.recordings.delete.doneMany`, `doneSkipped`). */
    data class DeletedMany(val deleted: Int, val running: Int) : LiveRecordingMessage

    /** LS-12: notes hidden or a programme chosen. */
    data object Resolved : LiveRecordingMessage

    /** The server refused: the page shows the state before, the app the sentence of [failure]. */
    data class Failed(val failure: LiveRecordingFailure) : LiveRecordingMessage

    /** 403 `profile_required` (a replaced PIN ended the choice of the profile): the app opens the profile picker. */
    data object ProfileRequired : LiveRecordingMessage
}

/** [failure] as a message: the choice of the profile ended, or a refusal. */
internal fun messageOf(failure: LiveRecordingFailure): LiveRecordingMessage =
    if (failure == LiveRecordingFailure.ProfileRequired) LiveRecordingMessage.ProfileRequired else LiveRecordingMessage.Failed(failure)

/**
 * The changes every recording page makes (LD-06 «Löschen und Abbrechen», LD-11 «Aufbewahrung
 * ändern», «Aufnahme beenden», «Bis Sendungsende verlängern»), each with its message through [say]
 * and [changed] after the server took it (the page reads its lists again). A refusal leaves
 * everything as it was.
 */
class LiveRecordingWrites(
    private val scope: CoroutineScope,
    private val session: SessionManager,
    private val repository: LiveRecordingRepository,
    private val say: (LiveRecordingMessage) -> Unit,
    private val changed: () -> Unit,
) {
    private val _busy = MutableStateFlow<Set<String>>(emptySet())

    /** The rows a change is on its way for. */
    val busy: StateFlow<Set<String>> = _busy.asStateFlow()

    private fun run(id: String, block: suspend (HttpUrl) -> Unit) {
        val server = session.server ?: return
        if (id in _busy.value) return
        _busy.update { it + id }
        scope.launch {
            try {
                block(server)
            } finally {
                _busy.update { it - id }
            }
        }
    }

    private fun refused(answer: ApiResult<*>) = say(messageOf(LiveRecordingFailure.of(answer)))

    /** LD-06: deletes a recording, or does not make an appointment ([appointment]). A running one is refused (409): stop it first. */
    fun delete(id: String, appointment: Boolean = false) = run(id) { server ->
        when (val answer = repository.delete(server, id)) {
            is ApiResult.Ok -> {
                say(if (appointment) LiveRecordingMessage.Cancelled else LiveRecordingMessage.Deleted)
                changed()
            }
            else -> refused(answer)
        }
    }

    /** «Nur stoppen, behalten» and «Aufnahme beenden». */
    fun stop(id: String) = run(id) { server ->
        when (val answer = repository.stop(server, id)) {
            is ApiResult.Ok -> {
                say(LiveRecordingMessage.Stopped)
                changed()
            }
            else -> refused(answer)
        }
    }

    /** «Stoppen und löschen»: two requests (`deleteLiveRecording` refuses a running one). */
    fun stopAndDelete(id: String) = run(id) { server ->
        val stopped = repository.stop(server, id)
        // Stopped meanwhile by itself or by the server: delete all the same.
        if (stopped !is ApiResult.Ok && LiveRecordingFailure.of(stopped) != LiveRecordingFailure.Changed) {
            refused(stopped)
            return@run
        }
        when (val answer = repository.delete(server, id)) {
            is ApiResult.Ok -> say(LiveRecordingMessage.Deleted)
            else -> refused(answer)
        }
        changed()
    }

    /** LS-08 «Auswählen» → LD-06: the chosen ones; running ones stay and are named. */
    fun deleteAll(ids: List<String>) = run(ids.joinToString(",")) { server ->
        when (val answer = repository.deleteAll(server, ids)) {
            is ApiResult.Ok -> {
                val running = answer.value.skipped.count { it.reason == LiveRecordingsDeletedSkippedInner.Reason.RUNNING }
                say(LiveRecordingMessage.DeletedMany(answer.value.deleted, running))
                changed()
            }
            else -> refused(answer)
        }
    }

    /**
     * LD-11: another retention of [row] (with the `rev` the page saw); since stage 6 [keep] «Diese
     * Folge immer behalten» (`null` leaves it, [LiveRetentionUi.keep]).
     */
    fun retention(row: LiveRecordingBrief, choice: LiveRetentionSuggestion, keep: Boolean? = null) = run(row.id) { server ->
        when (val answer = repository.update(server, row.id, LiveRecordingUpdate(rev = row.rev, retentionDays = choice, keep = keep))) {
            is ApiResult.Ok -> {
                say(LiveRecordingMessage.Changed)
                changed()
            }
            else -> {
                refused(answer)
                if (LiveRecordingFailure.of(answer) == LiveRecordingFailure.Changed) changed()
            }
        }
    }

    /** «Bis Sendungsende verlängern» of a running instant recording «bis ich stoppe» (`actions.extend`). */
    fun extend(row: LiveRecordingBrief) = run(row.id) { server ->
        when (val answer = repository.update(server, row.id, LiveRecordingUpdate(rev = row.rev, extendToProgrammeEnd = true))) {
            is ApiResult.Ok -> {
                say(LiveRecordingMessage.Extended)
                changed()
            }
            else -> refused(answer)
        }
    }
}

/** What LD-01 and LD-03 plan or change (`14` 5.1, 5.3). */
sealed interface LivePlanTarget {
    /** LD-01: a programme of the guide, the details or the player. */
    data class Programme(val programme: LiveProgrammeBrief, val channelName: String) : LivePlanTarget

    /**
     * LD-03 «einmal»: a channel and a time by hand; prefilled from LS-15 «Zeit aufnehmen» (the
     * channel, a gap of the programme data) or LS-11 «Neue Aufnahme» (nothing).
     */
    data class Manual(val channelId: Long? = null, val start: Long? = null, val end: Long? = null) : LivePlanTarget

    /** LD-01 or LD-03 changes an appointment (`actions.edit`) or only its retention (`actions.retention`). */
    data class Change(val recording: LiveRecordingBrief) : LivePlanTarget
}

/**
 * The open dialog LD-01 or LD-03: the choices and what the server says of them. [pre] and [post]
 * `null` are «Standard» (LD-01 when planning: the server keeps the default of the administration
 * at the row, `11` 1). [retention] `null` until the profile chose: the field shows the suggestion of
 * the administration ([shownRetention], only prefilled, E-28-47 (a)).
 */
data class LivePlanUi(
    val target: LivePlanTarget,
    val pre: Int? = null,
    val post: Int? = null,
    val retention: LiveRetentionSuggestion? = null,
    /** LD-03: the channel, the times (UTC ms), the name; `null` while not set. */
    val channelId: Long? = null,
    val start: Long? = null,
    val end: Long? = null,
    val name: String? = null,
    /** The times, size and warnings of the server for the choices now; `null` while unknown or when changing. */
    val preview: LiveRecordingPreview? = null,
    val busy: Boolean = false,
    /** The last refusal of saving (shown in the dialog). */
    val failure: LiveRecordingFailure? = null,
) {
    val shownRetention: LiveRetentionSuggestion get() = retention ?: preview?.defaults?.retentionDays?.takeIf { it != LiveRetentionSuggestion.UNKNOWN_DEFAULT_OPEN_API } ?: LiveRetentionSuggestion._0

    /** LD-01: the programme runs already: «Die Sendung läuft seit 20:15. Die Aufnahme beginnt jetzt.» and «Ab jetzt aufnehmen». */
    val startsNow: Boolean get() = target is LivePlanTarget.Programme && preview?.startsNow == true

    /** The warnings to show as `Notice` in the dialog (LD-07); a kind this app does not know is left out. */
    val warnings: List<LiveWarning> get() = preview?.warnings.orEmpty().filter { it.kind != LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API }

    /** The fields of times and padding may change (a new plan, or `actions.edit`). */
    val editable: Boolean get() = (target as? LivePlanTarget.Change)?.recording?.actions?.edit ?: true

    /** LD-03 has a channel and both times: it can be saved. */
    val complete: Boolean get() = target !is LivePlanTarget.Manual || (channelId != null && start != null && end != null)
}

/**
 * LD-01 «Aufnahme planen» and LD-03 «Manuelle Aufnahme» (`14` 5.1, 5.3, stage 5 only «einmal»):
 * the choices, a preview of the server after each one (times, expected size, warnings, the
 * defaults of the administration), saving with `createLiveRecording` (idempotent) or
 * `updateLiveRecording` with the `rev` the page saw. Nothing is decided here: a warning does not
 * stop the plan, the server refuses what it does not take ([LivePlanUi.failure]).
 *
 * One per page that plans (the details, the guide, LS-11, LS-12, LS-15), in the page's scope;
 * [saved] after the server took it (the page reads again).
 */
class LiveRecordingPlanner(
    private val scope: CoroutineScope,
    private val session: SessionManager,
    private val repository: LiveRecordingRepository,
    private val say: (LiveRecordingMessage) -> Unit,
    private val saved: () -> Unit = {},
) {
    private val _ui = MutableStateFlow<LivePlanUi?>(null)

    /** The open dialog; `null` while none is open. */
    val ui: StateFlow<LivePlanUi?> = _ui.asStateFlow()

    private var previewing: Job? = null

    /** Opens LD-01 for [programme] on [channelName]. */
    fun plan(programme: LiveProgrammeBrief, channelName: String) = open(LivePlanUi(LivePlanTarget.Programme(programme, channelName)))

    /** Opens LD-03 «einmal», prefilled with what the way here brought (padding 0, `11` 1, Z-7). */
    fun manual(channelId: Long? = null, start: Long? = null, end: Long? = null) =
        open(LivePlanUi(LivePlanTarget.Manual(channelId, start, end), pre = 0, post = 0, retention = LiveRetentionSuggestion._0, channelId = channelId, start = start, end = end))

    /** Opens LD-01 or LD-03 to change [recording], with its values. */
    fun change(recording: LiveRecordingBrief) = open(
        LivePlanUi(
            LivePlanTarget.Change(recording),
            pre = recording.preMinutes ?: 0,
            post = recording.postMinutes ?: 0,
            retention = recording.retention.choice(),
            channelId = recording.channelId,
            start = recording.start,
            end = recording.end,
            name = recording.title,
        ),
    )

    fun close() {
        previewing?.cancel()
        _ui.value = null
    }

    /** Vorlauf: minutes, or `null` for «Standard» (only when planning a programme). */
    fun setPre(minutes: Int?) = edit { it.copy(pre = minutes) }

    fun setPost(minutes: Int?) = edit { it.copy(post = minutes) }

    fun setRetention(choice: LiveRetentionSuggestion) = edit(preview = false) { it.copy(retention = choice) }

    /** LD-03: channel, times in UTC ms ([LiveManualTimes]), name (`null`: the app's default «TeleZüri, Mo 30.11., 21:00»). */
    fun setManual(channelId: Long?, start: Long?, end: Long?, name: String?) = edit { it.copy(channelId = channelId, start = start, end = end, name = name) }

    private fun open(ui: LivePlanUi) {
        _ui.value = ui
        preview()
    }

    private fun edit(preview: Boolean = true, change: (LivePlanUi) -> LivePlanUi) {
        val now = _ui.value ?: return
        _ui.value = change(now).copy(failure = null)
        if (preview) preview()
    }

    /** The body of `createLiveRecording` for the choices; `null` when changing or while LD-03 is not complete. */
    private fun body(ui: LivePlanUi): LiveRecordingCreate? = when (val target = ui.target) {
        is LivePlanTarget.Programme -> LiveRecordingCreate(kind = LiveRecordingKind.SINGLE, programmeRef = target.programme.ref, preMinutes = ui.pre, postMinutes = ui.post)
        is LivePlanTarget.Manual -> if (!ui.complete) {
            null
        } else {
            LiveRecordingCreate(kind = LiveRecordingKind.MANUAL, channelId = ui.channelId, start = ui.start, end = ui.end, name = ui.name, preMinutes = ui.pre ?: 0, postMinutes = ui.post ?: 0)
        }
        is LivePlanTarget.Change -> null
    }

    private fun preview() {
        previewing?.cancel()
        val server = session.server ?: return
        val body = _ui.value?.let(::body) ?: return
        previewing = scope.launch {
            delay(PREVIEW_SETTLE_MS)
            val answer = repository.preview(server, body)
            _ui.update { now -> if (now == null || body(now) != body) now else now.copy(preview = (answer as? ApiResult.Ok)?.value ?: now.preview) }
            if (answer.profileRequired) say(LiveRecordingMessage.ProfileRequired)
        }
    }

    /** «Aufnahme planen», «Ab jetzt aufnehmen» or «Speichern». */
    fun save() {
        val server = session.server ?: return
        val ui = _ui.value ?: return
        if (ui.busy || !ui.complete) return
        _ui.value = ui.copy(busy = true, failure = null)
        scope.launch {
            val answer: ApiResult<*> = when (val target = ui.target) {
                is LivePlanTarget.Change -> repository.update(server, target.recording.id, update(target.recording, ui))
                else -> repository.create(server, body(ui)!!.copy(retentionDays = ui.shownRetention.forCreate()))
            }
            if (answer is ApiResult.Ok) {
                _ui.value = null
                say(if (ui.target is LivePlanTarget.Change) LiveRecordingMessage.Changed else LiveRecordingMessage.Planned(titleOf(ui, answer.value)))
                saved()
                return@launch
            }
            val failure = LiveRecordingFailure.of(answer)
            if (failure == LiveRecordingFailure.ProfileRequired) say(LiveRecordingMessage.ProfileRequired)
            _ui.update { it?.copy(busy = false, failure = failure) }
            // Changed meanwhile: the page shows the row as it is now.
            if (failure == LiveRecordingFailure.Changed) saved()
        }
    }

    private fun update(row: LiveRecordingBrief, ui: LivePlanUi): LiveRecordingUpdate {
        val manual = row.kind == LiveRecordingKind.MANUAL
        return LiveRecordingUpdate(
            rev = row.rev,
            preMinutes = if (row.actions.edit) ui.pre ?: 0 else null,
            postMinutes = if (row.actions.edit) ui.post ?: 0 else null,
            start = if (row.actions.edit && manual) ui.start else null,
            end = if (row.actions.edit && manual) ui.end else null,
            channelId = if (row.actions.edit && manual && ui.channelId != row.channelId) ui.channelId else null,
            retentionDays = if (row.actions.retention) ui.shownRetention else null,
        )
    }

    private fun titleOf(ui: LivePlanUi, answer: Any?): String = (answer as? LiveRecordingCreated)?.recording?.title
        ?: (ui.target as? LivePlanTarget.Programme)?.programme?.title
        ?: ui.name.orEmpty()

    companion object {
        /** Choices closer together than this ask the server once. */
        const val PREVIEW_SETTLE_MS = 300L
    }
}

/** «Wie lange» of LD-04 (`14` 5.4, `11` 1): to the end of the programme with the post-roll, or until stopped (at most the hours of the administration). */
enum class LiveInstantUntil(val api: LiveRecordingCreate.Until) {
    ProgrammeEnd(LiveRecordingCreate.Until.PROGRAMME_END),
    UntilStopped(LiveRecordingCreate.Until.UNTIL_STOPPED),
}

/**
 * The open LD-04 «Jetzt aufnehmen»: the channel, the programme running now (`null` without
 * programme data: only «bis ich stoppe»), whether the viewer watches behind live ([shifted]:
 * «Aufgenommen wird ab dem Live-Zeitpunkt.»), the choice, and the ends the server names for both
 * choices. [quotaFull] replaces the choice by the notice «Im Speicher deines Kontos ist kein Platz
 * frei (200 von 200 GB)» with [usage].
 */
data class LiveInstantUi(
    val channel: LiveChannel,
    val programme: LiveProgrammeBrief?,
    val shifted: Boolean,
    val until: LiveInstantUntil,
    val retention: LiveRetentionSuggestion? = null,
    /** The end of «Bis Sendungsende» with the post-roll (preview), Unix ms. */
    val programmeEndAt: Long? = null,
    /** The longest end of «Bis ich stoppe» (preview), Unix ms. */
    val stoppedEndAt: Long? = null,
    /** The suggestion of the administration for «Aufbewahren» (only prefilled). */
    val suggestion: LiveRetentionSuggestion? = null,
    val quotaFull: Boolean = false,
    val usage: LiveRecordingUsage? = null,
    val busy: Boolean = false,
    val failure: LiveRecordingFailure? = null,
) {
    /** «Bis Sendungsende» needs the end of the programme. */
    val canProgrammeEnd: Boolean get() = programme?.stop != null

    val shownRetention: LiveRetentionSuggestion get() = retention ?: suggestion?.takeIf { it != LiveRetentionSuggestion.UNKNOWN_DEFAULT_OPEN_API } ?: LiveRetentionSuggestion._0

    /** «höchstens 4 Stunden»: the hours of «Bis ich stoppe», once the server named its end. */
    fun maxHours(now: Long): Int? = stoppedEndAt?.let { ((it - now + HALF_HOUR) / HOUR).toInt().coerceAtLeast(1) }

    private companion object {
        const val HOUR = 3_600_000L
        const val HALF_HOUR = HOUR / 2
    }
}

/**
 * LD-04 «Sofortaufnahme im Player» (`14` 5.4, `11` 1, E-28-37 (a)): [open] asks the server for the
 * two ends (`previewLiveRecording`), [record] starts it (`createLiveRecording` kind `instant`); it
 * begins at the live point, also behind live. A full quota shows the notice with the usage instead
 * of the choice, before (a preview warning `quota` of severity `danger`) or after the request (507).
 * [started] gets the new recording (the ● becomes «Nimmt auf»).
 */
class LiveInstantRecorder(
    private val scope: CoroutineScope,
    private val session: SessionManager,
    private val repository: LiveRecordingRepository,
    private val clock: () -> Long,
    private val say: (LiveRecordingMessage) -> Unit,
    private val started: (LiveRecording) -> Unit = {},
) {
    private val _ui = MutableStateFlow<LiveInstantUi?>(null)
    val ui: StateFlow<LiveInstantUi?> = _ui.asStateFlow()

    private var opening: Job? = null

    /** Opens LD-04 on [channel]; [programme] runs now (with its end), [shifted] behind live. */
    fun open(channel: LiveChannel, programme: LiveProgrammeBrief?, shifted: Boolean) {
        val server = session.server ?: return
        val withEnd = programme?.takeIf { it.stop != null && it.stop!! > clock() }
        val ui = LiveInstantUi(channel, withEnd, shifted, if (withEnd != null) LiveInstantUntil.ProgrammeEnd else LiveInstantUntil.UntilStopped)
        _ui.value = ui
        opening?.cancel()
        opening = scope.launch {
            val toEnd = if (withEnd != null) async { repository.preview(server, body(ui, LiveInstantUntil.ProgrammeEnd)) } else null
            val stopped = async { repository.preview(server, body(ui, LiveInstantUntil.UntilStopped)) }
            val end = toEnd?.await() as? ApiResult.Ok
            val open = stopped.await()
            if (open.profileRequired) say(LiveRecordingMessage.ProfileRequired)
            val previews = listOfNotNull(end?.value, (open as? ApiResult.Ok)?.value)
            val full = previews.any { p -> p.warnings.any { it.kind == LiveWarningKind.QUOTA && it.severity == LiveWarning.Severity.DANGER } }
            _ui.update { now ->
                now?.copy(
                    programmeEndAt = end?.value?.end,
                    stoppedEndAt = (open as? ApiResult.Ok)?.value?.end,
                    suggestion = previews.firstOrNull()?.defaults?.retentionDays,
                    quotaFull = full,
                )
            }
            if (full) loadUsage(server)
        }
    }

    fun close() {
        opening?.cancel()
        _ui.value = null
    }

    fun setUntil(until: LiveInstantUntil) = _ui.update { now -> if (now == null || (until == LiveInstantUntil.ProgrammeEnd && !now.canProgrammeEnd)) now else now.copy(until = until, failure = null) }

    fun setRetention(choice: LiveRetentionSuggestion) = _ui.update { it?.copy(retention = choice, failure = null) }

    /** «Aufnehmen» or «Ab jetzt aufnehmen (live)». */
    fun record() {
        val server = session.server ?: return
        val ui = _ui.value ?: return
        if (ui.busy || ui.quotaFull) return
        _ui.value = ui.copy(busy = true, failure = null)
        scope.launch {
            val answer = repository.create(server, body(ui, ui.until).copy(retentionDays = ui.shownRetention.forCreate()))
            if (answer is ApiResult.Ok) {
                _ui.value = null
                val recording = answer.value.recording
                val until = if (recording.untilStopped == true) null else recording.end?.let { it + (recording.postMinutes ?: 0) * MINUTE }
                say(LiveRecordingMessage.Started(until))
                started(recording)
                return@launch
            }
            val failure = LiveRecordingFailure.of(answer)
            if (failure == LiveRecordingFailure.ProfileRequired) say(LiveRecordingMessage.ProfileRequired)
            _ui.update { it?.copy(busy = false, failure = failure, quotaFull = failure == LiveRecordingFailure.QuotaFull) }
            if (failure == LiveRecordingFailure.QuotaFull) loadUsage(server)
        }
    }

    private suspend fun loadUsage(server: HttpUrl) {
        val usage = (repository.usage(server) as? ApiResult.Ok)?.value ?: return
        _ui.update { it?.copy(usage = usage) }
    }

    private fun body(ui: LiveInstantUi, until: LiveInstantUntil) = LiveRecordingCreate(kind = LiveRecordingKind.INSTANT, channelId = ui.channel.id, until = until.api)
}

/**
 * The ● of the live player (`14` 4.10), only with the right «Aufnahmen»: [Record] «● Aufnehmen»
 * (LD-04), [Planned] «● Geplant» (LD-01 to change it), [Recording] «● Nimmt auf · 0:29» with its
 * menu (extend, stop, to the recordings). Recordings of other profiles are nowhere to be seen.
 */
sealed interface LiveRecordButton {
    data object Hidden : LiveRecordButton

    data object Record : LiveRecordButton

    data class Planned(val recording: LiveRecordingBrief) : LiveRecordButton

    /** [recording] writes this channel now; «Nimmt auf · 0:29» counts from its `start`. */
    data class Recording(val recording: LiveRecordingBrief) : LiveRecordButton
}

/**
 * Which ● the live player shows for the channel it plays (`14` 4.10): the own recording that
 * writes this channel now (`listLiveRecordings` with the running states), else the own appointment of
 * the programme running now (`getLiveProgramme` `mine`), else «Aufnehmen» when the session offers
 * it (`LiveSessionActions.record`, the server's decision), else nothing. Without the right
 * «Aufnahmen» and on a server before 1.52.0 nothing is asked and nothing shows (AK-L-292).
 *
 * [show] after every tune and every change of the programme; an answer for an older channel is
 * dropped. [writes] has the changes of the menu (stop, stop and delete, extend).
 */
class LiveRecordButtonModel(
    private val scope: CoroutineScope,
    private val session: SessionManager,
    private val recordings: LiveRecordingRepository,
    private val live: LiveRepository,
    private val rights: StateFlow<LiveRecordingRights>,
    private val say: (LiveRecordingMessage) -> Unit,
) {
    private val _button = MutableStateFlow<LiveRecordButton>(LiveRecordButton.Hidden)
    val button: StateFlow<LiveRecordButton> = _button.asStateFlow()

    private var seq = 0L
    private var shown: Triple<Long, String?, Boolean?>? = null
    private var job: Job? = null

    val writes = LiveRecordingWrites(scope, session, recordings, say) { again() }

    init {
        // The rights come after the player opened (or change): the ● follows them.
        scope.launch { rights.collect { again() } }
    }

    /** The player plays [channelId] with [programmeRef] running now; [sessionRecord] is `LiveSession.actions.record`. */
    fun show(channelId: Long?, programmeRef: String?, sessionRecord: Boolean?) {
        if (channelId == null) {
            shown = null
            seq++
            _button.value = LiveRecordButton.Hidden
            return
        }
        val next = Triple(channelId, programmeRef, sessionRecord)
        if (next == shown) return
        shown = next
        resolve(next)
    }

    /** Reads the ● again (after a change, or when the player comes back). */
    fun again() {
        shown?.let(::resolve)
    }

    /** LD-04 started [recording] on the channel. */
    fun started(recording: LiveRecording) {
        if (recording.channelId == shown?.first) _button.value = LiveRecordButton.Recording(recording.toBrief())
        again()
    }

    private fun resolve(input: Triple<Long, String?, Boolean?>) {
        val mine = ++seq
        job?.cancel()
        if (!rights.value.recordings) {
            _button.value = LiveRecordButton.Hidden
            return
        }
        val server = session.server ?: return
        val (channelId, ref, record) = input
        job = scope.launch {
            val writing = (recordings.list(server, LiveRecordingQuery(LiveRecordingView.Library, LIVE_RECORDING_RUNNING, sort = LiveRecordingSort.Newest), 0, RUNNING_PAGE) as? ApiResult.Ok)
                ?.value?.items?.firstOrNull { it.channelId == channelId }
            val planned = if (writing == null && ref != null) plannedOf(server, ref) else null
            if (mine != seq) return@launch
            _button.value = when {
                writing != null -> LiveRecordButton.Recording(writing)
                planned != null -> LiveRecordButton.Planned(planned)
                record == true -> LiveRecordButton.Record
                else -> LiveRecordButton.Hidden
            }
        }
    }

    private suspend fun plannedOf(server: HttpUrl, ref: String): LiveRecordingBrief? {
        val programme = (live.programme(server, ref) as? ApiResult.Ok)?.value ?: return null
        val id = (programme.recordMark() as? LiveRecordMark.Planned)?.recordingId ?: return null
        return (recordings.get(server, id) as? ApiResult.Ok)?.value?.toBrief()
    }

    private companion object {
        const val RUNNING_PAGE = 100
    }
}

/** The brief of a whole recording (what lists carry). */
fun LiveRecording.toBrief() = LiveRecordingBrief(
    id = id, kind = kind, state = state, rev = rev, createdAt = createdAt, actions = actions, title = title, channelName = channelName,
    start = start, retention = retention, subtitle = subtitle, channelId = channelId, channelNumber = channelNumber, end = end,
    preMinutes = preMinutes, postMinutes = postMinutes, untilStopped = untilStopped, bytes = bytes, expectedBytes = expectedBytes,
    progress = progress, failReason = failReason?.let { r -> LiveRecordingBrief.FailReason.entries.firstOrNull { it.value == r.value } },
    cancelReason = cancelReason?.let { r -> LiveRecordingBrief.CancelReason.entries.firstOrNull { it.value == r.value } },
    ruleId = ruleId, ruleKind = ruleKind, ruleName = ruleName, episodeReliable = episodeReliable, programmeRef = programmeRef,
    warnings = warnings,
    matchState = matchState?.let { r -> LiveRecordingBrief.MatchState.entries.firstOrNull { it.value == r.value } },
    adjustedFrom = adjustedFrom, image = image, filesMissing = filesMissing, outOfStreamTracks = outOfStreamTracks,
)
