package com.slouchcat.core.browse.live

import androidx.annotation.StringRes
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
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
