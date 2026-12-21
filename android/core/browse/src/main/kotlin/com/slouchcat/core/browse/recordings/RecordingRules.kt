package com.slouchcat.core.browse.recordings

import androidx.annotation.StringRes
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.strings.R

/*
 * The plain rules both apps follow when they show recordings (concept 32, 14.2 to 14.6; H-11 of the
 * review of 7c): which mark a channel line acts on, the words after a stop, the state of a rule, the
 * notes of a recording and the marks of a guide cell. No drawing here: the apps put the keys into
 * their own words and shapes. Only the server's values are read (rule 12).
 */

/** The title a recording shows: the match's, else the programme's, else the channel. */
fun recordingTitle(recording: LiveRecording): String = recording.metadata?.title ?: recording.programme?.title ?: recording.channelName

/**
 * The mark of the programme running now ([now]) that a channel line and the live picture act on:
 * only a recording that records or waits (web `markOf`); a planned mark on the running programme
 * does not count (H-c of the review of 7b).
 */
fun rowMark(now: LiveProgrammeBrief?): LiveRecordingMark? =
    now?.recording?.takeIf { it.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording || it.state == LiveRecordingMark.State.LiveRecordingMarkStateWaiting }

/**
 * The words after a stop (web `stopOutcomeText`): [running] ended; else an episode a series [rule]
 * covers off the plan; else the planning [removed] (14.4, without a question) or called off.
 */
@StringRes
fun stopOutcome(running: Boolean, rule: Boolean, removed: Boolean): Int = when {
    running -> R.string.liveTv_recordings_done_stopped
    rule -> R.string.liveTv_recordings_done_cancelledRule
    removed -> R.string.liveTv_recordings_done_removed
    else -> R.string.liveTv_recordings_done_cancelled
}

/**
 * The words kept for the next «Stopped» after [message]: only that message uses them up; another
 * message in between (a recording ordered meanwhile) leaves them (N-6 of the review of 7b).
 */
fun stopWordsAfter(message: RecordingActionMessage, words: Int?): Int? = if (message == RecordingActionMessage.Stopped) null else words

/** The message after a call-off of a list: a running recording ended, a planned episode of a series off the plan, or a planned one removed. */
@StringRes
fun stoppedText(recording: LiveRecording?): Int = stopOutcome(
    running = recording?.state == LiveRecordingState.LiveRecordingStateRecording,
    rule = recording?.kind == LiveRecordingKind.LiveRecordingKindSeries,
    removed = true,
)

/** The word of the state of a rule (7.6, 14.4), the sentence that explains it, and whether it works as it should. */
data class RuleState(@param:StringRes val word: Int, @param:StringRes val hint: Int, val ok: Boolean)

fun ruleState(rule: LiveRecordingRule): RuleState = when {
    rule.notRunHere -> RuleState(R.string.liveTv_recordings_rule_state_notRunHere, R.string.liveTv_recordings_rule_hint_notRunHere, false)
    rule.channelMissing -> RuleState(R.string.liveTv_recordings_rule_state_channelMissing, R.string.liveTv_recordings_rule_hint_channelMissing, false)
    rule.limitReached -> RuleState(R.string.liveTv_recordings_rule_state_limitReached, R.string.liveTv_recordings_rule_hint_limitReached, false)
    rule.resting -> RuleState(R.string.liveTv_recordings_rule_state_resting, R.string.liveTv_recordings_rule_hint_resting, false)
    else -> RuleState(R.string.liveTv_recordings_rule_state_active, R.string.liveTv_recordings_rule_hint_active, true)
}

/** Ended early, failed or called off: the states whose reason a recording names. */
private val ENDED = setOf(LiveRecordingState.LiveRecordingStateIncomplete, LiveRecordingState.LiveRecordingStateCancelled, LiveRecordingState.LiveRecordingStateFailed)

/**
 * The sentences below a recording, in this order: why it ended early, failed or misses a part, and
 * the hints «Datei fehlt», «Sendung nicht mehr in den Programmdaten», «Läuft nicht auf diesem
 * Server» (14.4). Empty without any; the apps join them with `format_sentences`.
 */
fun recordingNoteRes(recording: LiveRecording): List<Int> = buildList {
    if (recording.state in ENDED) recordingReasonRes(recording.reason)?.let(::add)
    if (recording.fileMissing == true) add(R.string.liveTv_recordings_hint_fileMissing)
    if (recording.programmeLost == true) add(R.string.liveTv_recordings_hint_programmeLost)
    if (recording.notRunHere) add(R.string.liveTv_recordings_hint_notRunHere)
}

/** The marks of a programme in the guide (14.6): planned (also waiting), running, series. */
enum class GuideMark { Planned, Running, Series }

/** The marks of [programme], in this order and at most two, like the web's `marksOf`: a waiting recording counts as planned. */
fun marksOf(programme: LiveProgramme?): List<GuideMark> {
    programme ?: return emptyList()
    return buildList {
        when (programme.recording?.state) {
            LiveRecordingMark.State.LiveRecordingMarkStateRecording -> add(GuideMark.Running)
            LiveRecordingMark.State.LiveRecordingMarkStatePlanned, LiveRecordingMark.State.LiveRecordingMarkStateWaiting -> add(GuideMark.Planned)
            else -> Unit
        }
        if (programme.seriesRule != null) add(GuideMark.Series)
    }
}

/** Film, Serie or Sendung (14.4: «Sendungen» are those without a match). */
@StringRes
fun recordingMediaRes(recording: LiveRecording): Int = when (recording.metadata?.media) {
    LiveRecordingMetadata.Media.LiveRecordingMediaMovie -> R.string.liveTv_recordings_detail_media_movie
    LiveRecordingMetadata.Media.LiveRecordingMediaShow -> R.string.liveTv_recordings_detail_media_show
    else -> R.string.liveTv_recordings_detail_media_programme
}

/** The season of a recording: the match's, else the programme data's. */
fun recordingSeason(recording: LiveRecording): Int? = recording.metadata?.season ?: recording.programme?.season

/** The episode of a recording: the match's, else the programme data's. */
fun recordingEpisode(recording: LiveRecording): Int? = recording.metadata?.episode ?: recording.programme?.episode

/** The title of an episode: the match's, else the programme's subtitle. */
fun recordingEpisodeTitle(recording: LiveRecording): String? = recording.metadata?.episodeTitle ?: recording.programme?.subtitle

/** «02» with two digits (the web's `episodeNumber`). */
fun episodeDigits(number: Int): String = number.toString().padStart(2, '0')

/** «Zum aufgezeichneten Ende» is not offered this close to the end recorded so far (web `TO_END_GAP_MS`). */
const val TO_END_GAP_MS = 30_000L

/** The jump to the recorded end keeps this far from the edge that grows (web `GROWTH_EDGE_MS`, N-5 of the review of 7b). */
const val GROWTH_EDGE_MS = 10_000L

/**
 * Where «Zum aufgezeichneten Ende» goes while [running]: like the web's limit, the end the server
 * confirms ([availableMs]) or [GROWTH_EDGE_MS] before the end the player has grown to, whichever is
 * later; nothing when the playback is within [TO_END_GAP_MS] of it.
 */
fun toEndMs(running: Boolean, positionMs: Long, durationMs: Long, availableMs: Long?): Long? {
    if (!running) return null
    val recorded = maxOf(availableMs ?: 0L, durationMs - GROWTH_EDGE_MS)
    return recorded.takeIf { positionMs < it - TO_END_GAP_MS }
}

/**
 * The moment up to which a running recording is on disk: from when it began ([LiveRecording.startedAt],
 * the window's start until the server names it; M-2 of the review of 7b) plus the length the player
 * has grown to or the server confirms ([availableMs]), whichever is longer.
 */
fun recordedUntil(recording: LiveRecording, durationMs: Long, availableMs: Long?): java.time.OffsetDateTime =
    (recording.startedAt ?: recording.windowStart).plusNanos(maxOf(durationMs, availableMs ?: 0L) * 1_000_000)
