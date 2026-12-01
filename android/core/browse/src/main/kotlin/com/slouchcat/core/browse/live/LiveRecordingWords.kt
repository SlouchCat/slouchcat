package com.slouchcat.core.browse.live

import androidx.annotation.PluralsRes
import androidx.annotation.StringRes
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.api.generated.models.LiveRuleState
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.strings.R

/*
 * What both apps say about a recording (web `features/live/recordings/format.ts`): its state, why
 * it failed, why it has a gap, the kind of a warning, how it was planned, why a request was refused
 * — as keys of `core.strings` (texts of `web/src/locales`, namespace `live`), no Compose. The apps
 * call `stringResource(id)`. Only what the server says is put into words (rule 12).
 */

/** «Geplant», «Nimmt auf», «Fertig» … (`live.recordings.state`). */
@StringRes
fun liveRecordingStateRes(state: LiveRecordingState): Int = when (state) {
    LiveRecordingState.SCHEDULED -> R.string.live_recordings_state_scheduled
    LiveRecordingState.SUSPENDED -> R.string.live_recordings_state_suspended
    LiveRecordingState.WAITING -> R.string.live_recordings_state_waiting
    LiveRecordingState.RECORDING, LiveRecordingState.RECORDING_GAP -> R.string.live_recordings_state_recording
    LiveRecordingState.COMPLETED -> R.string.live_recordings_state_completed
    LiveRecordingState.INCOMPLETE -> R.string.live_recordings_state_incomplete
    LiveRecordingState.FAILED -> R.string.live_recordings_state_failed
    LiveRecordingState.CANCELLED, LiveRecordingState.UNKNOWN_DEFAULT_OPEN_API -> R.string.live_recordings_state_cancelled
}

/** «Nicht aufgenommen: Der Speicher des Kontos war voll.» … (`live.recordings.fail`); a reason this app does not know is the plain «Nicht aufgenommen.». */
@StringRes
fun liveRecordingFailRes(reason: LiveRecordingBrief.FailReason?): Int = when (reason) {
    LiveRecordingBrief.FailReason.QUOTA_FULL -> R.string.live_recordings_fail_quota_full
    LiveRecordingBrief.FailReason.SERVER_BUSY -> R.string.live_recordings_fail_server_busy
    LiveRecordingBrief.FailReason.CHANNEL_UNAVAILABLE -> R.string.live_recordings_fail_channel_unavailable
    LiveRecordingBrief.FailReason.SOURCE_UNREACHABLE -> R.string.live_recordings_fail_source_unreachable
    LiveRecordingBrief.FailReason.SOURCE_REJECTED -> R.string.live_recordings_fail_source_rejected
    LiveRecordingBrief.FailReason.SOURCE_ENCRYPTED -> R.string.live_recordings_fail_source_encrypted
    LiveRecordingBrief.FailReason.STORAGE_FULL -> R.string.live_recordings_fail_storage_full
    LiveRecordingBrief.FailReason.STORAGE_MISSING -> R.string.live_recordings_fail_storage_missing
    LiveRecordingBrief.FailReason.SERVER_NOT_RUNNING -> R.string.live_recordings_fail_server_not_running
    LiveRecordingBrief.FailReason.UNKNOWN_DEFAULT_OPEN_API, null -> R.string.live_recordings_fail_unknown
}

/** Why a gap is there (`live.recordings.gapReason`); `null` for a reason this app does not know (the time alone is named). */
@StringRes
fun liveGapReasonRes(reason: LiveRecordingGap.Reason): Int? = when (reason) {
    LiveRecordingGap.Reason.SOURCE_INTERRUPTED -> R.string.live_recordings_gapReason_source_interrupted
    LiveRecordingGap.Reason.SOURCE_SWITCHED -> R.string.live_recordings_gapReason_source_switched
    LiveRecordingGap.Reason.SOURCE_UNREACHABLE -> R.string.live_recordings_gapReason_source_unreachable
    LiveRecordingGap.Reason.SOURCE_ENCRYPTED -> R.string.live_recordings_gapReason_source_encrypted
    LiveRecordingGap.Reason.STORAGE_FULL -> R.string.live_recordings_gapReason_storage_full
    LiveRecordingGap.Reason.STORAGE_MISSING -> R.string.live_recordings_gapReason_storage_missing
    LiveRecordingGap.Reason.DISK_TOO_SLOW -> R.string.live_recordings_gapReason_disk_too_slow
    LiveRecordingGap.Reason.SERVER_NOT_RUNNING -> R.string.live_recordings_gapReason_server_not_running
    LiveRecordingGap.Reason.STOPPED_BY_ADMIN -> R.string.live_recordings_gapReason_stopped_by_admin
    LiveRecordingGap.Reason.CHANNEL_DISABLED -> R.string.live_recordings_gapReason_channel_disabled
    LiveRecordingGap.Reason.SOURCE_REMOVED -> R.string.live_recordings_gapReason_source_removed
    LiveRecordingGap.Reason.UNKNOWN_DEFAULT_OPEN_API -> null
}

/** The kind of a warning (`live.recordings.warningKind`); `null` for one this app does not know (it is left out). */
@StringRes
fun liveWarningKindRes(kind: LiveWarningKind): Int? = when (kind) {
    LiveWarningKind.QUOTA -> R.string.live_recordings_warningKind_quota
    LiveWarningKind.STORAGE -> R.string.live_recordings_warningKind_storage
    LiveWarningKind.SERVER_BUSY -> R.string.live_recordings_warningKind_server_busy
    LiveWarningKind.CHANNEL_GONE -> R.string.live_recordings_warningKind_channel_gone
    LiveWarningKind.PROGRAMME_GONE -> R.string.live_recordings_warningKind_programme_gone
    LiveWarningKind.SINGLE_STREAM -> R.string.live_recordings_warningKind_single_stream
    LiveWarningKind.OVERLAP -> R.string.live_recordings_warningKind_overlap
    LiveWarningKind.DUPLICATE -> R.string.live_recordings_warningKind_duplicate
    LiveWarningKind.TIME_CHANGED -> R.string.live_recordings_warningKind_time_changed
    LiveWarningKind.DST_GAP -> R.string.live_recordings_warningKind_dst_gap
    LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API -> null
}

/** «Sofortaufnahme», «Einzeln», «Manuell», «Aus einer Regel» (`live.recordings.kind`); a kind this app does not know is left out. */
@StringRes
fun liveRecordingKindRes(kind: LiveRecordingKind): Int? = when (kind) {
    LiveRecordingKind.INSTANT -> R.string.live_recordings_kind_instant
    LiveRecordingKind.SINGLE -> R.string.live_recordings_kind_single
    LiveRecordingKind.MANUAL -> R.string.live_recordings_kind_manual
    LiveRecordingKind.RULE -> R.string.live_recordings_kind_rule
    LiveRecordingKind.UNKNOWN_DEFAULT_OPEN_API -> null
}

/** The sentence of a refusal in a dialog (`live.recordings.plan.*`); `null` where the app shows its general error. */
@StringRes
fun liveRecordingFailureRes(failure: LiveRecordingFailure): Int? = when (failure) {
    LiveRecordingFailure.Past -> R.string.live_recordings_plan_past
    LiveRecordingFailure.NoEpg -> R.string.live_recordings_plan_noEpg
    LiveRecordingFailure.Changed -> R.string.live_recordings_plan_changed
    LiveRecordingFailure.QuotaFull -> R.string.live_recordings_plan_quotaFull
    LiveRecordingFailure.Storage -> R.string.live_recordings_plan_storage
    LiveRecordingFailure.Invalid, LiveRecordingFailure.Running, LiveRecordingFailure.NotFound, LiveRecordingFailure.ProfileRequired,
    LiveRecordingFailure.Offline, LiveRecordingFailure.Failed,
    -> null
}

// ---- Stage 6: the series and recurring recordings (`live.rules`, web `features/live/rules/format.ts`) ----

/** «Serie», «Wiederkehrend» (`live.rules.kind`); a kind this app does not know is left out. */
@StringRes
fun liveRuleKindRes(kind: LiveRuleKind?): Int? = when (kind) {
    LiveRuleKind.SERIES -> R.string.live_rules_kind_series
    LiveRuleKind.RECURRING -> R.string.live_rules_kind_recurring
    LiveRuleKind.UNKNOWN_DEFAULT_OPEN_API, null -> null
}

/**
 * The kind of a row as LS-11 and LS-14 name it (`14` 3.11): «Einzeln», «Manuell», «Serie»,
 * «Wiederkehrend»; a row of a rule without a kind this app knows says «Aus einer Regel», a kind of
 * a later server is left out.
 */
@StringRes
fun liveRowKindRes(row: LiveRecordingBrief): Int? =
    if (row.kind == LiveRecordingKind.RULE) liveRuleKindRes(row.ruleKind) ?: liveRecordingKindRes(row.kind) else liveRecordingKindRes(row.kind)

/** The origin of a recording of a rule in words: [res] with [name] as its argument when it has one. */
data class LiveRuleOriginWords(@StringRes val res: Int, val name: String?)

/**
 * Where a recording of a rule comes from (LS-09 «Herkunft», LS-11 opened): «Serienaufnahme ‹Testserie Beta›»
 * or «Wiederkehrende Aufnahme ‹…›»; after the rule was ended «Aus einer beendeten Serienaufnahme»
 * or «… wiederkehrenden Aufnahme», without its kind «Aus einer beendeten Regel». `null` for the
 * other kinds (they keep the words of stage 5).
 */
fun liveRuleOrigin(kind: LiveRecordingKind, ruleId: String?, ruleKind: LiveRuleKind?, ruleName: String?): LiveRuleOriginWords? {
    if (kind != LiveRecordingKind.RULE) return null
    val known = ruleKind?.takeIf { it != LiveRuleKind.UNKNOWN_DEFAULT_OPEN_API }
    return when {
        ruleId != null && ruleName != null && known == LiveRuleKind.SERIES -> LiveRuleOriginWords(R.string.live_rules_origin_series, ruleName)
        ruleId != null && ruleName != null && known == LiveRuleKind.RECURRING -> LiveRuleOriginWords(R.string.live_rules_origin_recurring, ruleName)
        known == LiveRuleKind.SERIES -> LiveRuleOriginWords(R.string.live_rules_origin_ended_series, null)
        known == LiveRuleKind.RECURRING -> LiveRuleOriginWords(R.string.live_rules_origin_ended_recurring, null)
        else -> LiveRuleOriginWords(R.string.live_rules_origin_ended_rule, null)
    }
}

/** [liveRuleOrigin] of a row. */
fun LiveRecordingBrief.ruleOrigin(): LiveRuleOriginWords? = liveRuleOrigin(kind, ruleId, ruleKind, ruleName)

/** [liveRuleOrigin] of LS-09. */
fun LiveRecordingOrigin.ruleOrigin(): LiveRuleOriginWords? = liveRuleOrigin(kind, ruleId, ruleKind, ruleName)

/** Why a rule skips an airing (`live.rules.skipped`, `11` 2.1, 2.4); `null` for a reason this app does not know. */
@StringRes
fun liveRuleSkipReasonRes(reason: LiveRuleSkipped.Reason): Int? = when (reason) {
    LiveRuleSkipped.Reason.ALREADY_RECORDED -> R.string.live_rules_skipped_already_recorded
    LiveRuleSkipped.Reason.ALREADY_SCHEDULED -> R.string.live_rules_skipped_already_scheduled
    LiveRuleSkipped.Reason.OTHER_CHANNEL -> R.string.live_rules_skipped_other_channel
    LiveRuleSkipped.Reason.RULE_LIMIT -> R.string.live_rules_skipped_rule_limit
    LiveRuleSkipped.Reason.BY_PROFILE -> R.string.live_rules_skipped_by_profile
    LiveRuleSkipped.Reason.NO_END -> R.string.live_rules_skipped_no_end
    LiveRuleSkipped.Reason.UNKNOWN_DEFAULT_OPEN_API -> null
}

/** «Ruht: kein Recht ‹Aufnahmen›», «Sender gelöscht» (`live.rules.state`); `null` for an active rule (its next appointment shows) and for a state this app does not know. */
@StringRes
fun liveRuleStateRes(state: LiveRuleState): Int? = when (state) {
    LiveRuleState.SUSPENDED -> R.string.live_rules_state_suspended
    LiveRuleState.CHANNEL_GONE -> R.string.live_rules_state_channel_gone
    LiveRuleState.ACTIVE, LiveRuleState.UNKNOWN_DEFAULT_OPEN_API -> null
}

/** A warning in LD-02 and LD-03 (`live.rules.warning`): the rule's own sentence for `dst_gap` and `overlap`, else the kind of stage 5. */
@StringRes
fun liveRuleWarningRes(kind: LiveWarningKind): Int? = when (kind) {
    LiveWarningKind.DST_GAP -> R.string.live_rules_warning_dst_gap
    LiveWarningKind.OVERLAP -> R.string.live_rules_warning_overlap
    else -> liveWarningKindRes(kind)
}

/** The sentence of a refusal of a rule; `null` where the app shows its general error. */
@StringRes
fun liveRuleFailureRes(failure: LiveRuleFailure): Int? = when (failure) {
    LiveRuleFailure.Exists -> R.string.live_rules_refused_exists
    LiveRuleFailure.Changed -> R.string.live_rules_refused_changed
    LiveRuleFailure.Invalid -> R.string.live_rules_refused_invalid
    LiveRuleFailure.TooManyRules -> R.string.errors_field_too_many_rules
    LiveRuleFailure.Past -> R.string.live_recordings_plan_past
    LiveRuleFailure.NoEpg -> R.string.live_recordings_plan_noEpg
    LiveRuleFailure.NotFound, LiveRuleFailure.ProfileRequired, LiveRuleFailure.Offline, LiveRuleFailure.Failed -> null
}

/** «Serienaufnahme ‹…› angelegt.» or, the same rule was there, «Die Serie ‹…› nimmst du schon auf.» (argument: the title). */
@StringRes
fun liveRuleSavedRes(kind: LiveRuleKind, existed: Boolean): Int = when {
    kind == LiveRuleKind.RECURRING && existed -> R.string.live_rules_recurring_exists
    kind == LiveRuleKind.RECURRING -> R.string.live_rules_recurring_saved
    existed -> R.string.live_rules_series_exists
    else -> R.string.live_rules_series_saved
}

/** «Serienaufnahme ‹…› gespeichert.» (argument: the title). */
@StringRes
fun liveRuleChangedRes(kind: LiveRuleKind): Int =
    if (kind == LiveRuleKind.RECURRING) R.string.live_rules_recurring_changed else R.string.live_rules_series_changed

/** «Serienaufnahme ‹…› beendet.» (argument: the title); with deleted recordings [liveRuleEndedDeletedRes]. */
@StringRes
fun liveRuleEndedRes(kind: LiveRuleKind): Int =
    if (kind == LiveRuleKind.RECURRING) R.string.live_rules_end_done_recurring else R.string.live_rules_end_done_series

/** «Serienaufnahme ‹…› beendet, 6 Aufnahmen gelöscht.» (count, then the title). */
@PluralsRes
fun liveRuleEndedDeletedRes(kind: LiveRuleKind): Int =
    if (kind == LiveRuleKind.RECURRING) R.plurals.live_rules_end_doneDeleted_recurring else R.plurals.live_rules_end_doneDeleted_series

/** «Serienaufnahme beenden» / «Wiederkehrende Aufnahme beenden»: the title of LD-06 and the danger link of LD-02, LD-03. */
@StringRes
fun liveRuleEndTitleRes(kind: LiveRuleKind?): Int =
    if (kind == LiveRuleKind.RECURRING) R.string.live_rules_end_title_recurring else R.string.live_rules_end_title_series

/** «Serienaufnahme ‹Testserie Beta› beenden?» (argument: the title). */
@StringRes
fun liveRuleEndQuestionRes(kind: LiveRuleKind?): Int =
    if (kind == LiveRuleKind.RECURRING) R.string.live_rules_end_question_recurring else R.string.live_rules_end_question_series

/** «Ganze Serienaufnahme ‹Testserie Beta› beenden» of LD-06 for an appointment (argument: the title). */
@StringRes
fun liveRuleSkipWholeRes(kind: LiveRuleKind?): Int =
    if (kind == LiveRuleKind.RECURRING) R.string.live_rules_skip_rule_recurring else R.string.live_rules_skip_rule_series
