package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleCreate
import com.slouchcat.core.api.generated.models.LiveRuleKind
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import java.time.LocalTime
import java.time.format.DateTimeFormatter

/*
 * The rules of the series and recurring recordings both apps share (concept 28 stage 6, `14` 3.6,
 * 3.8, 3.9, 3.11, 3.14, 5.2, 5.3, 5.6; `11` 2.1, 2.4, 3.5, 8.2; web `features/live/rules`). They
 * only sort and name what the server says (rule 12): whether a programme can be recorded as a
 * series, what a profile may do with a rule (`actions`), whether episodes or reruns can be told,
 * which airings a rule skips — all of it is the server's.
 */

/** Why the server refused a rule (LD-02, LD-03 «wiederkehrend», LD-06, «Gedächtnis leeren»; `08` 2.5, 3.1). */
enum class LiveRuleFailure {
    /** 422 `live_programme_past`: the programme of the series is over. */
    Past,

    /** 422 `live_no_epg`: the channel has no programme data. */
    NoEpg,

    /** 422 `validation_failed`: fields that do not fit together (a filter, a window, a zone). */
    Invalid,

    /** 422 `validation_failed` `too_many_rules`: more rules than a profile may have. */
    TooManyRules,

    /** 409 `live_conflict` `rule_exists`: the change makes the rule equal to another own rule; nothing changed (Z-25). */
    Exists,

    /** 409 `live_conflict` `changed`: the rule changed meanwhile; the page reads it again. */
    Changed,

    /** 404: gone, or not visible (any more); also a server before 1.53.0. */
    NotFound,

    /** 403 `profile_required`: the choice of the profile ended; the app shows the profile picker. */
    ProfileRequired,

    Offline,
    Failed,
    ;

    companion object {
        fun of(result: ApiResult<*>): LiveRuleFailure = when (result) {
            is ApiResult.Ok -> Failed
            ApiResult.NotFound -> NotFound
            is ApiResult.NotAllowed -> if (result.code == LiveRecordingFailure.PROFILE_REQUIRED) ProfileRequired else Failed
            ApiResult.Offline -> Offline
            ApiResult.SignedOut, ApiResult.AppTooOld -> Failed
            is ApiResult.Failed -> when (result.code) {
                "live_programme_past" -> Past
                "live_no_epg" -> NoEpg
                "validation_failed" -> if (fieldCodes(result.problem).contains(TOO_MANY_RULES)) TooManyRules else Invalid
                "live_conflict" -> if ((result.problem?.get("reason") as? JsonPrimitive)?.content == RULE_EXISTS) Exists else Changed
                else -> Failed
            }
        }

        private const val TOO_MANY_RULES = "too_many_rules"
        private const val RULE_EXISTS = "rule_exists"

        /** The `code` of each entry of `errors` of a 422 problem. */
        private fun fieldCodes(problem: JsonObject?): List<String> =
            (problem?.get("errors") as? JsonArray).orEmpty().mapNotNull { ((it as? JsonObject)?.get("code") as? JsonPrimitive)?.content }
    }
}

/** A short message of the rules (a toast of the app, or the way to the profile picker). */
sealed interface LiveRuleMessage {
    /** LD-02, LD-03: «Serienaufnahme ‹…› angelegt.»; [existed]: «Die Serie ‹…› nimmst du schon auf.» (RD-10). */
    data class Saved(val kind: LiveRuleKind, val title: String, val existed: Boolean) : LiveRuleMessage

    /** LD-02, LD-03 «Ändern»: «Serienaufnahme ‹…› gespeichert.» */
    data class Changed(val kind: LiveRuleKind, val title: String) : LiveRuleMessage

    /** LD-06: «Serienaufnahme ‹…› beendet.»; [deleted] > 0: «…, 6 Aufnahmen gelöscht.» */
    data class Ended(val kind: LiveRuleKind, val title: String, val deleted: Int) : LiveRuleMessage

    /** LD-06 «Nur diesen Termin auslassen»: «Der Termin wird ausgelassen und kommt nicht wieder.» */
    data object Skipped : LiveRuleMessage

    /** «Gedächtnis leeren»: «Das Gedächtnis von ‹…› ist leer.» */
    data class EpisodesCleared(val title: String) : LiveRuleMessage

    /** The server refused: the page shows the state before, the app the sentence of [failure]. */
    data class Failed(val failure: LiveRuleFailure) : LiveRuleMessage

    /** 403 `profile_required`: the app opens the profile picker. */
    data object ProfileRequired : LiveRuleMessage
}

/** [failure] as a message: the choice of the profile ended, or a refusal. */
internal fun ruleMessageOf(failure: LiveRuleFailure): LiveRuleMessage =
    if (failure == LiveRuleFailure.ProfileRequired) LiveRuleMessage.ProfileRequired else LiveRuleMessage.Failed(failure)

/** Monday to Friday, the days of «Mo–Fr» (LD-03). */
val LIVE_WORKDAYS: Set<Int> = setOf(1, 2, 3, 4, 5)

/** Every day (1 = Monday to 7 = Sunday). */
val LIVE_EVERY_DAY: Set<Int> = (1..7).toSet()

/**
 * The weekdays as the pages name them (`14` 3.11): an empty list is «täglich» (none or all seven);
 * otherwise one range per run of days, a run of three or more as «Mo–Fr», shorter runs as single
 * days («Sa, So», «Mo, Mi–Fr»). The apps put the short day names of their language in.
 */
fun liveWeekdayRuns(days: Collection<Int>): List<IntRange> {
    val sorted = days.filter { it in 1..7 }.distinct().sorted()
    if (sorted.isEmpty() || sorted.size == 7) return emptyList()
    val runs = mutableListOf<IntRange>()
    var index = 0
    while (index < sorted.size) {
        var end = index
        while (end + 1 < sorted.size && sorted[end + 1] == sorted[end] + 1) end++
        if (end - index >= 2) runs += sorted[index]..sorted[end] else (index..end).forEach { runs += sorted[it]..sorted[it] }
        index = end + 1
    }
    return runs
}

/** «Wiederholen» of LD-03 (`14` 5.3): once (stage 5, [LiveRecordingPlanner.manual]) or a recurring rule. */
enum class LiveRepeat {
    Once,
    Daily,
    Workdays,
    Weekly,
    ;

    /** The weekdays this repetition records; [Weekly] the [chosen] ones. */
    fun days(chosen: Set<Int>): Set<Int> = when (this) {
        Once -> emptySet()
        Daily -> LIVE_EVERY_DAY
        Workdays -> LIVE_WORKDAYS
        Weekly -> chosen
    }

    companion object {
        /** The repetition of stored weekdays: «täglich» and «Mo–Fr» are only presets of the days. */
        fun of(days: Collection<Int>): LiveRepeat {
            val set = days.toSet()
            return when (set) {
                LIVE_EVERY_DAY -> Daily
                LIVE_WORKDAYS -> Workdays
                else -> Weekly
            }
        }
    }
}

/** The choices of «Behalten» (LD-02, LD-03, `11` 8.2); `null` keeps every recording. */
val LIVE_KEEP_CHOICES: List<Int> = listOf(1, 2, 3, 5, 10, 20)

/** The choices with a stored N that is not in the list (set by another app). */
fun liveKeepChoices(stored: Int?): List<Int> =
    if (stored == null || stored in LIVE_KEEP_CHOICES) LIVE_KEEP_CHOICES else (LIVE_KEEP_CHOICES + stored).sorted()

/** The longest recurring recording in minutes (contract: `durationMinutes` up to 720). */
const val LIVE_RECURRING_MAX_MINUTES = 720

/** «HH:mm» of the contract (`startLocal`, `windowFrom`, `windowTo`). */
private val LOCAL_TIME: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm")

internal fun LocalTime.contract(): String = format(LOCAL_TIME)

internal fun localTimeOf(text: String?): LocalTime? = text?.let { runCatching { LocalTime.parse(it, LOCAL_TIME) }.getOrNull() }

/** The time window of a series (LD-02 «nur zwischen 20:00 und 22:30»); [to] before [from] is the next day. */
data class LiveTimeWindow(val from: LocalTime, val to: LocalTime) {
    /** Two equal times are no window (422, m-6). */
    val valid: Boolean get() = from != to

    companion object {
        /** What the field shows when the profile switches the window on. */
        val SUGGESTED = LiveTimeWindow(LocalTime.of(20, 0), LocalTime.of(22, 30))

        /** The window of [rule]; `null` is «jederzeit». */
        fun of(rule: LiveRule): LiveTimeWindow? {
            val from = localTimeOf(rule.windowFrom) ?: return null
            val to = localTimeOf(rule.windowTo) ?: return null
            return LiveTimeWindow(from, to)
        }
    }
}

/** The end of a recurring recording in LD-03: «bis 21:25» or «bis 00:25, endet am Folgetag». */
data class LiveRecurringEnd(val time: LocalTime, val nextDay: Boolean) {
    companion object {
        fun of(start: LocalTime, minutes: Int): LiveRecurringEnd {
            val total = start.hour * 60 + start.minute + minutes
            return LiveRecurringEnd(start.plusMinutes(minutes.toLong()), total >= MINUTES_PER_DAY)
        }

        private const val MINUTES_PER_DAY = 24 * 60
    }
}

/** A choice of «Aufbewahren» for `createLiveRecordingRule`: «bis du löschst» is absent there. */
fun LiveRetentionSuggestion.forRule(): LiveRuleCreate.RetentionDays? = when (this) {
    LiveRetentionSuggestion._7 -> LiveRuleCreate.RetentionDays._7
    LiveRetentionSuggestion._14 -> LiveRuleCreate.RetentionDays._14
    LiveRetentionSuggestion._30 -> LiveRuleCreate.RetentionDays._30
    LiveRetentionSuggestion._90 -> LiveRuleCreate.RetentionDays._90
    else -> null
}

/** The retention a rule copies into its appointments, as a choice of «Aufbewahren» (absent = «bis du löschst»). */
fun LiveRule.retentionChoice(): LiveRetentionSuggestion = when (retentionDays) {
    LiveRule.RetentionDays._7 -> LiveRetentionSuggestion._7
    LiveRule.RetentionDays._14 -> LiveRetentionSuggestion._14
    LiveRule.RetentionDays._30 -> LiveRetentionSuggestion._30
    LiveRule.RetentionDays._90 -> LiveRetentionSuggestion._90
    else -> LiveRetentionSuggestion._0
}

/** «Behalte die letzten 10 Folgen» of a recording (LS-08, LS-09, Z-12); `null` in the other modes. */
val LiveRecordingRetention.keepLastCount: Int? get() = keepLast?.takeIf { mode == LiveRecordingRetention.Mode.KEEP_LAST }

/** An appointment that came from a rule: «Abbrechen» asks LD-06 with «Nur diesen Termin auslassen» or «Ganze Regel beenden». */
val LiveRecordingBrief.fromRule: Boolean get() = kind == LiveRecordingKind.RULE && ruleId != null

/**
 * The second round button of LS-06 (`14` 3.6, Z-19): [Record] «Serie aufnehmen» only when the
 * server offers it (`actions.recordSeries`); [Planned] when an own rule records the programme
 * (`mine.ruleId`, opens LD-02 to change it); else nothing (also on a server before 1.53.0).
 */
sealed interface LiveSeriesMark {
    data object None : LiveSeriesMark

    data object Record : LiveSeriesMark

    data class Planned(val ruleId: String) : LiveSeriesMark
}

fun LiveProgramme.seriesMark(): LiveSeriesMark {
    val rule = mine?.ruleId
    return when {
        rule != null -> LiveSeriesMark.Planned(rule)
        actions.recordSeries == true -> LiveSeriesMark.Record
        else -> LiveSeriesMark.None
    }
}

/**
 * The link of LD-01 to LD-02 (Z-27): [Series] «Stattdessen die Serie aufnehmen» with
 * `actions.recordSeries`; [EveryAiring] «Stattdessen jede Ausstrahlung dieses Titels aufnehmen»
 * for a programme without episode marks that can be recorded (`actions.record`, E-28-52 (a)).
 */
enum class LiveSeriesLink { Series, EveryAiring }

/** The link of LD-01 for [this] programme; `null` when an own rule records it already or it cannot be recorded. */
fun LiveProgramme.seriesLink(): LiveSeriesLink? = when {
    mine?.ruleId != null -> null
    actions.recordSeries == true -> LiveSeriesLink.Series
    actions.record == true -> LiveSeriesLink.EveryAiring
    else -> null
}
