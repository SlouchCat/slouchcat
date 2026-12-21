package com.slouchcat.app.tv.recordings

import android.text.format.DateFormat
import android.text.format.Formatter
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.recordingReasonRes
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/*
 * What the TV says about a recording besides `RecordingWords.kt` of the core: the title, the time
 * of the day, the day, the length, the size and the sentence of its reason and hints (concept 32,
 * 14.4; the phone app has the same words in its own module).
 */

/** The title a recording shows: the match's, else the programme's, else the channel. */
fun recordingTitle(recording: LiveRecording): String = recording.metadata?.title ?: recording.programme?.title ?: recording.channelName

/** A time of the day on the device's clock. */
@Composable
fun clockTime(time: OffsetDateTime): String {
    val locale = LocalConfiguration.current.locales[0]
    val format = remember(locale) { DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).withLocale(locale) }
    return time.atZoneSameInstant(ZoneId.systemDefault()).format(format)
}

/** «Heute», «Morgen» or the date («18. Dez.») on the device's calendar. */
@Composable
fun dayText(time: OffsetDateTime): String {
    val locale = LocalConfiguration.current.locales[0]
    val format = remember(locale) { DateTimeFormatter.ofPattern(DateFormat.getBestDateTimePattern(locale, "dMMM"), locale) }
    val zone = ZoneId.systemDefault()
    val day = time.atZoneSameInstant(zone).toLocalDate()
    val today = LocalDate.now(zone)
    return when (day) {
        today -> stringResource(R.string.liveTv_recordings_today)
        today.plusDays(1) -> stringResource(R.string.liveTv_recordings_tomorrow)
        else -> time.atZoneSameInstant(zone).format(format)
    }
}

/** «Heute, 20:15» and the like: the day and the time of the day. */
@Composable
fun dayTime(time: OffsetDateTime): String = stringResource(R.string.format_dayTime, dayText(time), clockTime(time))

/** «20:15 – 21:45». */
@Composable
fun timeRange(start: OffsetDateTime, end: OffsetDateTime): String = stringResource(R.string.liveTv_times, clockTime(start), clockTime(end))

/** The length in whole minutes, at least one. */
fun recordingMinutes(from: OffsetDateTime, to: OffsetDateTime): Long = Duration.between(from, to).toMinutes().coerceAtLeast(1)

/** The size of a file in the units of the device. */
@Composable
fun sizeText(bytes: Long): String = Formatter.formatShortFileSize(LocalContext.current, bytes.coerceAtLeast(0))

/** Ended early, failed or called off: the states whose reason a card names. */
private val ENDED = setOf(LiveRecordingState.LiveRecordingStateIncomplete, LiveRecordingState.LiveRecordingStateCancelled, LiveRecordingState.LiveRecordingStateFailed)

/**
 * The sentence below a recording: why it ended early, failed or misses a part, and the hints
 * «Datei fehlt», «Sendung nicht mehr in den Programmdaten», «Läuft nicht auf diesem Server»
 * (14.4). `null` without any.
 */
@Composable
fun recordingNote(recording: LiveRecording): String? {
    val parts = buildList {
        if (recording.state in ENDED) recordingReasonRes(recording.reason)?.let { add(stringResource(it)) }
        if (recording.fileMissing == true) add(stringResource(R.string.liveTv_recordings_hint_fileMissing))
        if (recording.programmeLost == true) add(stringResource(R.string.liveTv_recordings_hint_programmeLost))
        if (recording.notRunHere) add(stringResource(R.string.liveTv_recordings_hint_notRunHere))
    }
    val sentences = stringResource(R.string.format_sentences)
    return parts.takeIf { it.isNotEmpty() }?.reduce { first, second -> String.format(sentences, first, second) }
}

/** A series recording that stands for its episodes (a card of «Fertig»). */
fun isSeriesCard(recording: LiveRecording): Boolean = recording.kind == LiveRecordingKind.LiveRecordingKindSeries && recording.episodes != null

/** The word of the state of a rule (7.6, 14.4) and whether it works as it should. */
data class RuleState(val word: Int, val hint: Int, val ok: Boolean)

fun ruleState(rule: LiveRecordingRule): RuleState = when {
    rule.notRunHere -> RuleState(R.string.liveTv_recordings_rule_state_notRunHere, R.string.liveTv_recordings_rule_hint_notRunHere, false)
    rule.channelMissing -> RuleState(R.string.liveTv_recordings_rule_state_channelMissing, R.string.liveTv_recordings_rule_hint_channelMissing, false)
    rule.limitReached -> RuleState(R.string.liveTv_recordings_rule_state_limitReached, R.string.liveTv_recordings_rule_hint_limitReached, false)
    rule.resting -> RuleState(R.string.liveTv_recordings_rule_state_resting, R.string.liveTv_recordings_rule_hint_resting, false)
    else -> RuleState(R.string.liveTv_recordings_rule_state_active, R.string.liveTv_recordings_rule_hint_active, true)
}
