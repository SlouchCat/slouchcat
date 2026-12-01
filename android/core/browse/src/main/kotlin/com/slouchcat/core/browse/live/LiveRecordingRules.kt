package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId

/*
 * The rules of the recordings both apps share (concept 28 stage 5, `11` 3.6, `14` 3.8 to 3.14,
 * 4.10, 5.1 to 5.11; web `features/live/recordings`). They only sort and name what the server
 * says (rule 12): a state, an action, a warning are the server's; nothing here decides whether a
 * profile may record, see or delete.
 */

/** The states of a recording that is being written (LS-08 «Läuft», ● «Nimmt auf»). */
val LIVE_RECORDING_RUNNING: List<LiveRecordingState> = listOf(LiveRecordingState.WAITING, LiveRecordingState.RECORDING, LiveRecordingState.RECORDING_GAP)

/** The states of the grid of LS-08: finished, with gaps, or cancelled with data (`11` 3.6). */
val LIVE_RECORDING_DONE: List<LiveRecordingState> = listOf(LiveRecordingState.COMPLETED, LiveRecordingState.INCOMPLETE, LiveRecordingState.CANCELLED)

/** The states of an appointment that has not begun (● «Geplant»). */
val LIVE_RECORDING_PLANNED: List<LiveRecordingState> = listOf(LiveRecordingState.SCHEDULED, LiveRecordingState.SUSPENDED)

val LiveRecordingState.running: Boolean get() = this in LIVE_RECORDING_RUNNING

/** The filter of LS-08 (`14` 3.8 «Alle · Läuft · Fertig · Unvollständig · Fehlgeschlagen») and the states it asks for. */
enum class LiveRecordingFilter(val states: List<LiveRecordingState>) {
    All(LIVE_RECORDING_DONE),
    Running(LIVE_RECORDING_RUNNING),
    Completed(listOf(LiveRecordingState.COMPLETED)),
    Incomplete(listOf(LiveRecordingState.INCOMPLETE)),
    Failed(listOf(LiveRecordingState.FAILED)),
}

/** The pre-roll choices of LD-01 and LD-03 in minutes (`14` 5.1); `null` in a dialog is «Standard». */
val LIVE_PRE_MINUTES: List<Int> = listOf(0, 1, 2, 5, 10, 15, 30)

/** The post-roll choices in minutes. */
val LIVE_POST_MINUTES: List<Int> = listOf(0, 5, 10, 15, 30, 60)

/** «Aufbewahren»: until deleted (`_0`), 7, 14, 30 or 90 days (`14` 5.1, 5.11, `03` DR-18). */
val LIVE_RETENTION_CHOICES: List<LiveRetentionSuggestion> =
    listOf(LiveRetentionSuggestion._0, LiveRetentionSuggestion._7, LiveRetentionSuggestion._14, LiveRetentionSuggestion._30, LiveRetentionSuggestion._90)

/** The retention a row has now, as a choice of LD-11 («bis du löschst» for unlimited and kept). */
fun LiveRecordingRetention.choice(): LiveRetentionSuggestion = when (mode) {
    LiveRecordingRetention.Mode.DAYS -> when (days) {
        LiveRecordingRetention.Days._7 -> LiveRetentionSuggestion._7
        LiveRecordingRetention.Days._14 -> LiveRetentionSuggestion._14
        LiveRecordingRetention.Days._30 -> LiveRetentionSuggestion._30
        LiveRecordingRetention.Days._90 -> LiveRetentionSuggestion._90
        else -> LiveRetentionSuggestion._0
    }
    else -> LiveRetentionSuggestion._0
}

/** A choice of «Aufbewahren» for `createLiveRecording`: «bis du löschst» is absent there (E-28-47 (a)). */
fun LiveRetentionSuggestion.forCreate(): LiveRecordingCreate.RetentionDays? = when (this) {
    LiveRetentionSuggestion._7 -> LiveRecordingCreate.RetentionDays._7
    LiveRetentionSuggestion._14 -> LiveRecordingCreate.RetentionDays._14
    LiveRetentionSuggestion._30 -> LiveRecordingCreate.RetentionDays._30
    LiveRetentionSuggestion._90 -> LiveRecordingCreate.RetentionDays._90
    else -> null
}

/** «Unvollständig: 2 Lücken, zusammen 6 Minuten» (LS-09): the gaps, their sum, an open one at the end. */
data class LiveGapSummary(val count: Int, val totalMs: Long, val open: Boolean) {
    companion object {
        /**
         * [gaps] counted; an open gap ([LiveRecordingGap.to] absent, the recording is still in it)
         * counts up to [now]. A switch to a fallback source is no gap (it lost nothing) and does not
         * count; it is named apart («Um 19:44 auf eine Ersatzquelle gewechselt»).
         */
        fun of(gaps: List<LiveRecordingGap>, now: Long): LiveGapSummary {
            val lost = gaps.filter { it.reason != LiveRecordingGap.Reason.SOURCE_SWITCHED }
            val total = lost.sumOf { ((it.to ?: now) - it.from).coerceAtLeast(0) }
            return LiveGapSummary(lost.size, total, lost.any { it.to == null })
        }
    }
}

/** Where LS-09 and the player start a recording (`14` 3.9, 3.10): the offer of the page. */
sealed interface LiveRecordingPlay {
    /** «Abspielen»: at the start of the programme (after the pre-roll). */
    data object Start : LiveRecordingPlay

    /** «Weiter ab 35:12» and «Von vorne»: the own position [positionMs] (list time) is there. */
    data class Resume(val positionMs: Long) : LiveRecordingPlay
}

/**
 * What LS-09 offers to play: nothing without `actions.play`; «Weiter ab» only with the own
 * position the server names (`actions.resume`, never on another profile's recording, DR-21) and
 * not when it was watched to the end.
 */
fun LiveRecording.playOffer(): LiveRecordingPlay? = when {
    !actions.play -> null
    actions.resume && ownedByOtherProfile == null && progress != null && progress!!.positionMs > 0 && !progress!!.watched ->
        LiveRecordingPlay.Resume(progress!!.positionMs)
    else -> LiveRecordingPlay.Start
}

/** How full the storage of the account is (LS-08 `14` 3.8): normal, ≥ 90 % («fast voll»), over the quota («voll»). */
enum class LiveUsageLevel { Normal, Nearly, Over }

/** Used = own plus the other profiles (without their names); over the quota when a running recording grew past it (E-28-46 (a)). */
val LiveRecordingUsage.usedBytes: Long get() = ownBytes + otherProfilesBytes

val LiveRecordingUsage.level: LiveUsageLevel
    get() = when {
        quotaBytes <= 0 -> LiveUsageLevel.Normal
        usedBytes > quotaBytes -> LiveUsageLevel.Over
        usedBytes * 10 >= quotaBytes * 9 -> LiveUsageLevel.Nearly
        else -> LiveUsageLevel.Normal
    }

/**
 * The times of a manual recording (LD-03, `14` 5.3): [day] at [begin] to [end] in local time of
 * [zone], to UTC milliseconds; an end not after the beginning is on the next day ([nextDay], «endet
 * am Folgetag»). A beginning that does not exist on [day] (spring forward) moves to the first
 * valid time, as java.time does; the server names it with the note `dst_gap`.
 */
data class LiveManualTimes(val start: Long, val end: Long, val nextDay: Boolean) {
    companion object {
        fun of(day: LocalDate, begin: LocalTime, end: LocalTime, zone: ZoneId): LiveManualTimes {
            val nextDay = !end.isAfter(begin)
            val from = day.atTime(begin).atZone(zone).toInstant().toEpochMilli()
            val to = (if (nextDay) day.plusDays(1) else day).atTime(end).atZone(zone).toInstant().toEpochMilli()
            return LiveManualTimes(from, to, nextDay)
        }
    }
}

/**
 * The mark of a programme in the guide, the details and the player's banner (`14` 4.10, LS-04,
 * LS-06): [Record] offers «Aufnehmen» (`actions.record`), [Planned] and [Recording] name the own
 * recording (`mine`); without the right and on a server before 1.52.0 [None].
 */
sealed interface LiveRecordMark {
    data object None : LiveRecordMark

    data object Record : LiveRecordMark

    /** «● Geplant»: opens LD-01 to change it. */
    data class Planned(val recordingId: String) : LiveRecordMark

    /** «● Nimmt auf». */
    data class Recording(val recordingId: String) : LiveRecordMark

    /** The own recording of the programme ended (finished, with gaps or failed): «Zur Aufnahme». */
    data class Recorded(val recordingId: String) : LiveRecordMark
}

/** The mark of [this] programme from what the server says of it. */
fun LiveProgramme.recordMark(): LiveRecordMark {
    val id = mine?.recordingId
    val state = mine?.recordingState
    return when {
        id != null && state != null && state.running -> LiveRecordMark.Recording(id)
        id != null && state in LIVE_RECORDING_PLANNED -> LiveRecordMark.Planned(id)
        id != null && state != null && state != LiveRecordingState.UNKNOWN_DEFAULT_OPEN_API -> LiveRecordMark.Recorded(id)
        actions.record == true -> LiveRecordMark.Record
        else -> LiveRecordMark.None
    }
}

/** Why the server refused a recording request (LD-01, LD-03, LD-04, LD-06, LD-11; `08` 3.5). */
enum class LiveRecordingFailure {
    /** 422 `live_programme_past`: «Diese Sendung ist schon vorbei.» */
    Past,

    /** 422 `live_no_epg`: the channel has no programme data. */
    NoEpg,

    /** 422 `validation_failed`: a time or a value the server does not take (over 24 h, Z-9). */
    Invalid,

    /** 409 `live_conflict` `changed`: the row changed meanwhile; the page reads it again. */
    Changed,

    /** 409 `live_conflict` `running`: it runs, stop it first. */
    Running,

    /** 507 `live_quota_full`: no room in the account's storage (`14` 5.4). */
    QuotaFull,

    /** 507 `live_storage_full`, 503 `live_storage_unavailable`: the server has no room or no location for recordings. */
    Storage,

    /** 404: gone, or not visible (any more). */
    NotFound,

    /** 403 `profile_required`: the choice of the profile ended (a replaced PIN); the app shows the profile picker. */
    ProfileRequired,

    Offline,
    Failed,
    ;

    companion object {
        const val PROFILE_REQUIRED = "profile_required"

        fun of(result: ApiResult<*>): LiveRecordingFailure = when (result) {
            is ApiResult.Ok -> Failed
            ApiResult.NotFound -> NotFound
            is ApiResult.NotAllowed -> if (result.code == PROFILE_REQUIRED) ProfileRequired else Failed
            ApiResult.Offline -> Offline
            ApiResult.SignedOut, ApiResult.AppTooOld -> Failed
            is ApiResult.Failed -> when (result.code) {
                "live_programme_past" -> Past
                "live_no_epg" -> NoEpg
                "validation_failed" -> Invalid
                "live_quota_full" -> QuotaFull
                "live_storage_full", "live_storage_unavailable" -> Storage
                "live_conflict" -> if ((result.problem?.get("reason") as? kotlinx.serialization.json.JsonPrimitive)?.content == "running") Running else Changed
                else -> Failed
            }
        }
    }
}

/** Whether [this] answer of the server means the profile must be chosen again (403 `profile_required`). */
val ApiResult<*>.profileRequired: Boolean get() = this is ApiResult.NotAllowed && code == LiveRecordingFailure.PROFILE_REQUIRED

/** Bytes of the brief that LD-06 names («‹Arena› (4,1 GB) löschen?»): what is written, or `null`. */
val LiveRecordingBrief.sizeBytes: Long? get() = bytes?.takeIf { it > 0 }
