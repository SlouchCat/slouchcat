package com.slouchcat.core.browse.recordings

import androidx.annotation.StringRes
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingReason
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingWaitReason
import com.slouchcat.core.strings.R

/*
 * What both apps say about a recording (web `livetv/recordings/words.ts`): the state, why it stopped
 * or is incomplete, what it waits for, its kind and a refused change, as keys of `core.strings`
 * (namespace `liveTv` and `errors.code`). Only the server's values are put into words (rule 12).
 */

/** The state; `null` for one a newer server sends: the page shows no state rather than a wrong one. */
@StringRes
fun recordingStateRes(state: LiveRecordingState): Int? = when (state) {
    LiveRecordingState.LiveRecordingStatePlanned -> R.string.liveTv_recordings_state_planned
    LiveRecordingState.LiveRecordingStateWaiting -> R.string.liveTv_recordings_state_waiting
    LiveRecordingState.LiveRecordingStateRecording -> R.string.liveTv_recordings_state_recording
    LiveRecordingState.LiveRecordingStateCompleted -> R.string.liveTv_recordings_state_completed
    LiveRecordingState.LiveRecordingStateIncomplete -> R.string.liveTv_recordings_state_incomplete
    LiveRecordingState.LiveRecordingStateFailed -> R.string.liveTv_recordings_state_failed
    LiveRecordingState.LiveRecordingStateCancelled -> R.string.liveTv_recordings_state_cancelled
    LiveRecordingState.UNKNOWN_DEFAULT_OPEN_API -> null
}

/** Why a recording ended early, failed or misses a part; `null` without a reason or for one a newer server sends. */
@StringRes
fun recordingReasonRes(reason: LiveRecordingReason?): Int? = when (reason) {
    LiveRecordingReason.LiveRecordingReasonStoppedByUser -> R.string.liveTv_recordings_reason_stopped_by_user
    LiveRecordingReason.LiveRecordingReasonSandbox -> R.string.liveTv_recordings_reason_sandbox
    LiveRecordingReason.LiveRecordingReasonNoRight -> R.string.liveTv_recordings_reason_no_right
    LiveRecordingReason.LiveRecordingReasonChannelGone -> R.string.liveTv_recordings_reason_channel_gone
    LiveRecordingReason.LiveRecordingReasonSourceRefused -> R.string.liveTv_recordings_reason_source_refused
    LiveRecordingReason.LiveRecordingReasonDiskFull -> R.string.liveTv_recordings_reason_disk_full
    LiveRecordingReason.LiveRecordingReasonWriteError -> R.string.liveTv_recordings_reason_write_error
    LiveRecordingReason.LiveRecordingReasonStorageUnavailable -> R.string.liveTv_recordings_reason_storage_unavailable
    LiveRecordingReason.LiveRecordingReasonQuota -> R.string.liveTv_recordings_reason_quota
    LiveRecordingReason.LiveRecordingReasonNoSlot -> R.string.liveTv_recordings_reason_no_slot
    LiveRecordingReason.LiveRecordingReasonMissed -> R.string.liveTv_recordings_reason_missed
    LiveRecordingReason.LiveRecordingReasonSourceFailed -> R.string.liveTv_recordings_reason_source_failed
    LiveRecordingReason.LiveRecordingReasonGap -> R.string.liveTv_recordings_reason_gap
    LiveRecordingReason.LiveRecordingReasonLateStart -> R.string.liveTv_recordings_reason_late_start
    LiveRecordingReason.UNKNOWN_DEFAULT_OPEN_API, null -> null
}

/** What a waiting recording waits for; `null` without one. */
@StringRes
fun recordingWaitRes(reason: LiveRecordingWaitReason?): Int? = when (reason) {
    LiveRecordingWaitReason.LiveRecordingWaitReasonNoSlot -> R.string.liveTv_recordings_waitReason_no_slot
    LiveRecordingWaitReason.LiveRecordingWaitReasonQuota -> R.string.liveTv_recordings_waitReason_quota
    LiveRecordingWaitReason.LiveRecordingWaitReasonStorageUnavailable -> R.string.liveTv_recordings_waitReason_storage_unavailable
    LiveRecordingWaitReason.LiveRecordingWaitReasonDiskFull -> R.string.liveTv_recordings_waitReason_disk_full
    LiveRecordingWaitReason.UNKNOWN_DEFAULT_OPEN_API, null -> null
}

/** The kind; `null` for one a newer server sends: the page shows no kind rather than a wrong one. */
@StringRes
fun recordingKindRes(kind: LiveRecordingKind): Int? = when (kind) {
    LiveRecordingKind.LiveRecordingKindSeries -> R.string.liveTv_recordings_kind_series
    LiveRecordingKind.LiveRecordingKindInstant -> R.string.liveTv_recordings_kind_instant
    LiveRecordingKind.LiveRecordingKindSingle -> R.string.liveTv_recordings_kind_single
    LiveRecordingKind.UNKNOWN_DEFAULT_OPEN_API -> null
}

/** A refused order or change of a recording, by the problem's code (web `errors.code.*`); every other code: «Etwas ist schiefgelaufen». */
@StringRes
fun recordingErrorRes(code: String?): Int = when (code) {
    "recording_quota_reached" -> R.string.errors_code_recording_quota_reached
    "recording_storage_unavailable" -> R.string.errors_code_recording_storage_unavailable
    "recording_active" -> R.string.errors_code_recording_active
    "recording_not_playable" -> R.string.errors_code_recording_not_playable
    "programme_changed" -> R.string.errors_code_programme_changed
    "recording_not_yours" -> R.string.errors_code_recording_not_yours
    "programme_too_long" -> R.string.errors_code_programme_too_long
    "recording_folder_invalid" -> R.string.errors_code_recording_folder_invalid
    "sandbox" -> R.string.errors_code_sandbox
    "watch_limit_reached" -> R.string.errors_code_watch_limit_reached
    "stream_limit_reached" -> R.string.errors_code_stream_limit_reached
    "transcode_busy" -> R.string.errors_code_transcode_busy
    "too_many_attempts" -> R.string.errors_code_too_many_attempts
    "provider_not_configured" -> R.string.errors_code_provider_not_configured
    "tmdb_key_invalid" -> R.string.errors_code_tmdb_key_invalid
    "tmdb_unreachable" -> R.string.errors_code_tmdb_unreachable
    "not_found" -> R.string.errors_code_not_found
    "forbidden" -> R.string.errors_code_forbidden
    "validation_failed" -> R.string.errors_code_validation_failed
    "network" -> R.string.errors_code_network
    else -> R.string.errors_code_unknown
}

/** Why the running episode of a new series does not record: it is over, or the server's reason. */
@StringRes
fun seriesWithoutRunningRes(message: RecordingActionMessage.SeriesWithoutRunning): Int =
    if (message.over) R.string.liveTv_recordings_choice_ended else recordingErrorRes(message.code)

/**
 * What «Abspielen» does with a recording (concept 32 14.4, web `recordingPlayTarget`), for both
 * apps: its [label], whether the player starts [fromStart], and whether «Von Beginn ansehen» stands
 * beside it ([restart], a begun one). `null` when nothing is recorded yet or the file is missing.
 */
data class RecordingPlayTarget(@param:StringRes val label: Int, val fromStart: Boolean, val restart: Boolean)

fun recordingPlayTarget(recording: com.slouchcat.core.api.generated.models.LiveRecording): RecordingPlayTarget? {
    if (recording.state !in PLAYABLE_STATES || recording.fileMissing == true) return null
    val progress = recording.progress
    if (progress != null && !progress.completed && progress.positionMs > 0) return RecordingPlayTarget(R.string.liveTv_recordings_play_resume, fromStart = false, restart = true)
    if (recording.state == LiveRecordingState.LiveRecordingStateRecording) return RecordingPlayTarget(R.string.liveTv_recordings_play_fromStart, fromStart = true, restart = false)
    // Seen to its end: again from the start; else where the server keeps the position.
    return RecordingPlayTarget(R.string.liveTv_recordings_play_play, fromStart = progress?.completed == true, restart = false)
}

private val PLAYABLE_STATES = setOf(LiveRecordingState.LiveRecordingStateRecording, LiveRecordingState.LiveRecordingStateCompleted, LiveRecordingState.LiveRecordingStateIncomplete)
