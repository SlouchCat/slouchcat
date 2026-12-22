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
import com.slouchcat.core.browse.recordings.episodeDigits
import com.slouchcat.core.browse.recordings.recordingEpisode
import com.slouchcat.core.browse.recordings.recordingEpisodeTitle
import com.slouchcat.core.browse.recordings.recordingNoteRes
import com.slouchcat.core.browse.recordings.recordingTitle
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
 * 14.4); the plain rules both apps share are in `RecordingRules.kt` of the core.
 */

/** A time of the day on the device's clock. */
@Composable
internal fun clockTime(time: OffsetDateTime): String {
    val locale = LocalConfiguration.current.locales[0]
    val format = remember(locale) { DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).withLocale(locale) }
    return time.atZoneSameInstant(ZoneId.systemDefault()).format(format)
}

/** «Heute», «Morgen» or the date («18. Dez.») on the device's calendar. */
@Composable
internal fun dayText(time: OffsetDateTime): String {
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
internal fun dayTime(time: OffsetDateTime): String = stringResource(R.string.format_dayTime, dayText(time), clockTime(time))

/** «20:15 – 21:45». */
@Composable
internal fun timeRange(start: OffsetDateTime, end: OffsetDateTime): String = stringResource(R.string.liveTv_times, clockTime(start), clockTime(end))

/** The length in whole minutes, at least one. */
internal fun recordingMinutes(from: OffsetDateTime, to: OffsetDateTime): Long = Duration.between(from, to).toMinutes().coerceAtLeast(1)

/** The size of a file in the units of the device. */
@Composable
internal fun sizeText(bytes: Long): String = Formatter.formatShortFileSize(LocalContext.current, bytes.coerceAtLeast(0))

/**
 * The sentence below a recording: the sentences of [recordingNoteRes] (why it ended early, failed or
 * misses a part, and its hints, 14.4) joined in the format of the language. `null` without any.
 */
@Composable
internal fun recordingNote(recording: LiveRecording): String? {
    val parts = recordingNoteRes(recording).map { stringResource(it) }
    val sentences = stringResource(R.string.format_sentences)
    return parts.takeIf { it.isNotEmpty() }?.reduce { first, second -> String.format(sentences, first, second) }
}

/** A series recording that stands for its episodes (a card of «Fertig»). */
internal fun isSeriesCard(recording: LiveRecording): Boolean = recording.kind == LiveRecordingKind.LiveRecordingKindSeries && recording.episodes != null

/** «E02 · Zwischenlandung», «E02», else the episode's title or the title of the recording. */
@Composable
internal fun episodeName(recording: LiveRecording): String {
    val number = recordingEpisode(recording)
    val title = recordingEpisodeTitle(recording)
    return when {
        number != null && title != null -> stringResource(R.string.liveTv_recordings_series_episode, episodeDigits(number), title)
        number != null -> stringResource(R.string.liveTv_recordings_series_episodeNumber, episodeDigits(number))
        else -> title ?: recordingTitle(recording)
    }
}
