package com.slouchcat.app.mobile.recordings

import com.slouchcat.core.browse.recordings.recordingTitle
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.slouchcat.app.mobile.common.DetailRows
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.common.fileSize
import com.slouchcat.app.mobile.item.Section
import com.slouchcat.app.mobile.livetv.LiveTvBarFrame
import com.slouchcat.app.mobile.livetv.LiveTvTarget
import com.slouchcat.app.mobile.media.ClampedText
import com.slouchcat.app.mobile.media.DetailCover
import com.slouchcat.app.mobile.media.DetailFacts
import com.slouchcat.app.mobile.media.DetailHero
import com.slouchcat.app.mobile.media.DetailSizes
import com.slouchcat.app.mobile.media.DetailTitle
import com.slouchcat.app.mobile.media.MediaImage
import com.slouchcat.app.mobile.media.RoundIcon
import com.slouchcat.app.mobile.media.factText
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingUiState
import com.slouchcat.core.browse.recordings.recordingPlayTarget
import com.slouchcat.core.browse.recordings.recordingReasonRes
import com.slouchcat.core.browse.recordings.recordingStateRes
import com.slouchcat.core.design.Badge
import com.slouchcat.core.design.BadgeTone
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.EmptyState
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.design.isWideLayout
import com.slouchcat.core.media.ImageSet
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.OffsetDateTime

/**
 * Where the details of a recording lead (concept 32 14.4, 14.8). [play]: the player (B5) at the
 * start or where the server resumes, `null` without it; [series]: «Alle Folgen der Serie» of an
 * episode; [bar]: a target of the bar of «Fernsehen» (the page stands in its frame, «Aufnahmen» chosen).
 */
internal data class RecordingLinks(
    val back: () -> Unit,
    val bar: (LiveTvTarget) -> Unit,
    val play: ((fromStart: Boolean) -> Unit)? = null,
    val series: (() -> Unit)? = null,
)

/** What the details ask of their page; a change that cannot be undone comes after the page's question. */
internal interface RecordingDetailEvents {
    fun onRetry()

    /** Ends a running recording or removes a planned one. */
    fun onStop()

    fun onDelete()

    /** Opens «Metadaten korrigieren». */
    fun onMatch()
}

/** The sign beside the state word of the details: recording, waiting, and like the card a failed one (H6 of the design review of 7b). */
internal fun detailStateIcon(state: LiveRecordingState): SlouchcatIcon? = when (state) {
    LiveRecordingState.LiveRecordingStateRecording -> SlouchcatIcon.Record
    LiveRecordingState.LiveRecordingStateWaiting -> SlouchcatIcon.Clock
    LiveRecordingState.LiveRecordingStateFailed -> SlouchcatIcon.Alert
    else -> null
}

/** «Aufnahme beenden» in the details is a danger like on the web; the question before it stays (H11 of the design review of 7b). */
internal val DETAIL_STOP_KIND = ButtonKind.Danger

/** Test tags of the details. */
internal object RecordingDetailKeys {
    const val PLAY = "recording-detail-play"
    const val STATE = "recording-detail-state"
    const val RESTART = "recording-detail-restart"
    const val MATCH = "recording-detail-match"
    const val DELETE = "recording-detail-delete"
    const val STOP = "recording-detail-stop"
    const val SERIES = "recording-detail-series"
    const val INFO = "recording-detail-info"
}

/** Film, Serie or Sendung (14.4: «Sendungen» are those without a match). */
internal fun recordingMediaRes(recording: LiveRecording): Int = when (recording.metadata?.media) {
    LiveRecordingMetadata.Media.LiveRecordingMediaMovie -> R.string.liveTv_recordings_detail_media_movie
    LiveRecordingMetadata.Media.LiveRecordingMediaShow -> R.string.liveTv_recordings_detail_media_show
    else -> R.string.liveTv_recordings_detail_media_programme
}

/** The season of a recording: the match's, else the programme data's. */
internal fun recordingSeason(recording: LiveRecording): Int? = recording.metadata?.season ?: recording.programme?.season

/** The episode of a recording: the match's, else the programme data's. */
internal fun recordingEpisode(recording: LiveRecording): Int? = recording.metadata?.episode ?: recording.programme?.episode

/** The title of an episode: the match's, else the programme's subtitle. */
internal fun recordingEpisodeTitle(recording: LiveRecording): String? = recording.metadata?.episodeTitle ?: recording.programme?.subtitle

/** «02» with two digits (the web's `episodeNumber`). */
internal fun episodeDigits(number: Int): String = number.toString().padStart(2, '0')

/** «E02 · Zwischenlandung», «E02», else the title of the recording. */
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

/** The minutes between two times, at least one. */
internal fun minutesBetween(from: OffsetDateTime, to: OffsetDateTime): Int = Duration.between(from, to).toMinutes().toInt().coerceAtLeast(1)

/**
 * The details of a recording (concept 32 14.4, 14.8; mockup `#handy/ersatzkarte`, web
 * `RecordingPage`): in the frame of «Fernsehen» with «Aufnahmen» chosen; the picture of the match
 * with its shade (else the fallback card without a photo, E-M8), back over it; the kind and the state
 * with their words, the title, the episode, «Jahr · Sender · Dauer · Grösse · Originalqualität» (no
 * age rating, E-M10), where the words come from, why it ended so; «Abspielen» (with the player), with
 * `canEdit` «Zuordnung korrigieren» and «Löschen» (ended), «Beenden» (running) or «Planung entfernen»
 * (planned); the summary and «Aufnahmeinformationen». From 700 dp the cover on the left. 404 is «not
 * there» (rule 12).
 */
@Composable
internal fun RecordingScreen(
    state: RecordingUiState,
    images: ServerImages?,
    links: RecordingLinks,
    events: RecordingDetailEvents,
    modifier: Modifier = Modifier,
) {
    val c = SlouchcatTheme.colors
    var asking by rememberSaveable { mutableStateOf<String?>(null) }
    LiveTvBarFrame(LiveTvTarget.Recordings, recordings = true, onSelect = links.bar, modifier = modifier.background(c.bg), bar = state.recording != Loadable.Failed(LoadError.NotFound)) {
        Box(Modifier.fillMaxSize()) {
            when (val loaded = state.recording) {
                is Loadable.Ready -> RecordingPage(loaded.value, state, images, links, events, onAsk = { asking = it })
                else -> NotThere(loaded, events::onRetry)
            }
            BackOverPicture(links.back)
        }
    }
    val recording = (state.recording as? Loadable.Ready)?.value ?: return
    when (asking) {
        ASK_DELETE -> Question(
            stringResource(R.string.liveTv_recordings_delete_title),
            deleteBody(recording),
            stringResource(R.string.liveTv_recordings_delete_confirm),
            onConfirm = events::onDelete,
            onClose = { asking = null },
        )
        ASK_STOP -> Question(
            stringResource(R.string.liveTv_recordings_stop_title),
            stringResource(R.string.liveTv_recordings_stop_body, recordingTitle(recording)),
            stringResource(R.string.liveTv_recordings_stop_confirm),
            onConfirm = events::onStop,
            onClose = { asking = null },
        )
    }
}

/** The back arrow over the picture (mockup `topBack`, as on the title page). */
@Composable
internal fun BackOverPicture(onBack: () -> Unit) {
    val c = SlouchcatTheme.colors
    Box(Modifier.fillMaxWidth().background(Brush.verticalGradient(listOf(c.bg.copy(alpha = 0.7f), Color.Transparent))).padding(horizontal = 6.dp, vertical = 4.dp)) {
        RoundIcon(SlouchcatIcon.Back, stringResource(R.string.common_back), onBack)
    }
}

/** «Aufnahme löschen?»: the title, the size set free, the whole account; for an episode «Die übrigen Folgen der Serie bleiben.». */
@Composable
internal fun deleteBody(recording: LiveRecording): String {
    val body = stringResource(R.string.liveTv_recordings_delete_body, recordingTitle(recording), fileSize(recording.sizeBytes))
    return if (recording.kind == LiveRecordingKind.LiveRecordingKindSeries || recording.seriesKey != null) stringResource(R.string.format_sentences, body, stringResource(R.string.liveTv_recordings_delete_episodeNote)) else body
}

private const val ASK_DELETE = "delete"
private const val ASK_STOP = "stop"

/** Loading, a failure with «Erneut versuchen», or «not there» (404) with [title]. */
@Composable
internal fun NotThere(state: Loadable<*>, onRetry: () -> Unit, title: Int = R.string.liveTv_recordings_detail_notFound) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = gutter(), end = gutter(), top = 72.dp)) {
        if (state is Loadable.Failed && state.error == LoadError.NotFound) {
            EmptyState(stringResource(title), icon = SlouchcatIcon.Record)
        } else {
            LoadableContent(state, onRetry = onRetry) {}
        }
    }
}

@Composable
private fun RecordingPage(recording: LiveRecording, state: RecordingUiState, images: ServerImages?, links: RecordingLinks, events: RecordingDetailEvents, onAsk: (String) -> Unit) {
    val wide = isWideLayout()
    val poster = images?.recordingPosters(recording.id, recording.metadata?.images) ?: ImageSet.NONE
    val backdrop = images?.recordingBackdrops(recording.id, recording.metadata?.images) ?: ImageSet.NONE
    val title = recordingTitle(recording)
    val fallback: @Composable () -> Unit = { RecordingStandIn(recording, images, Modifier.fillMaxSize()) }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(bottom = 32.dp)) {
        if (wide) {
            Box(Modifier.fillMaxWidth()) {
                DetailHero(backdrop, title, wide = true, Modifier.fillMaxWidth().height(DetailSizes.HERO_WIDE), blurred = poster)
                Row(Modifier.fillMaxWidth().padding(start = 32.dp, end = 40.dp, top = DetailSizes.WIDE_TOP), horizontalArrangement = Arrangement.spacedBy(44.dp)) {
                    Column(Modifier.width(DetailSizes.COVER_WIDE), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                        if (poster.isEmpty) {
                            DetailCover(16f / 9f, Modifier.fillMaxWidth()) { fallback() }
                        } else {
                            DetailCover(2f / 3f, Modifier.fillMaxWidth()) { MediaImage(poster, title, Modifier.fillMaxSize()) }
                        }
                        RecordingActions(recording, state, links, events, onAsk)
                    }
                    Column(Modifier.weight(1f).padding(top = 72.dp)) {
                        RecordingHead(recording, links.series, centered = false, modifier = Modifier.widthIn(max = 720.dp))
                        RecordingBody(recording, Modifier.widthIn(max = 720.dp))
                    }
                }
            }
        } else if (backdrop.isEmpty && poster.isEmpty) {
            // Without a picture the fallback card stands on top (mockup `#handy/ersatzkarte`), the head below it.
            DetailCover(16f / 9f, Modifier.padding(start = gutter(), end = gutter(), top = 60.dp).fillMaxWidth()) { fallback() }
            RecordingHead(recording, links.series, centered = false, modifier = Modifier.padding(start = gutter(), end = gutter(), top = 18.dp))
            RecordingActions(recording, state, links, events, onAsk, Modifier.padding(start = gutter(), end = gutter(), top = 16.dp))
            RecordingBody(recording, Modifier.padding(horizontal = gutter()))
        } else {
            Box(Modifier.fillMaxWidth()) {
                DetailHero(backdrop, title, wide = false, Modifier.fillMaxWidth().height(DetailSizes.HERO_PHONE), blurred = poster)
                Column(Modifier.fillMaxWidth().padding(top = DetailSizes.HERO_PHONE - DetailSizes.HEAD_OVERLAP)) {
                    RecordingHead(recording, links.series, centered = true, modifier = Modifier.padding(horizontal = gutter()))
                    RecordingActions(recording, state, links, events, onAsk, Modifier.padding(start = gutter(), end = gutter(), top = 18.dp))
                }
            }
            RecordingBody(recording, Modifier.padding(horizontal = gutter()))
        }
    }
}

/** The fallback card of a recording (E-M8): logo, the programme's subtitle or the channel, the title, day and length. */
@Composable
internal fun RecordingStandIn(recording: LiveRecording, images: ServerImages?, modifier: Modifier = Modifier, title: String = recordingTitle(recording)) {
    val overline = recording.programme?.subtitle ?: recording.channelName
    val line = dayText(recording.start) + stringResource(R.string.format_separator) + pluralCount(R.plurals.liveTv_recordings_dialog_minutes, minutesBetween(recording.start, recording.end))
    RecordingFallback(images?.liveLogo(recording.channelId), overline, title, line, modifier)
}

/**
 * The head: «Alle Folgen der Serie» of an episode ([series]), the kind and the state with their
 * words, the title, the episode, the facts, where the words come from without a match, and the notes
 * (why it ended so, what is missing, the hints).
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun RecordingHead(recording: LiveRecording, series: (() -> Unit)?, centered: Boolean, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val align = if (centered) Alignment.CenterHorizontally else Alignment.Start
    val running = recording.state == LiveRecordingState.LiveRecordingStateRecording
    val ended = recording.state !in OPEN_STATES
    Column(modifier.fillMaxWidth(), horizontalAlignment = align, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        series?.let {
            SlouchcatButton(stringResource(R.string.liveTv_recordings_detail_allEpisodes), onClick = it, kind = ButtonKind.Ghost, small = true, trailingIcon = SlouchcatIcon.Right, modifier = Modifier.heightIn(min = 48.dp).testTag(RecordingDetailKeys.SERIES))
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp, align), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Badge(stringResource(recordingMediaRes(recording)))
            recordingStateRes(recording.state)?.let {
                Badge(
                    stringResource(it),
                    tone = when {
                        running -> BadgeTone.Accent
                        recording.state == LiveRecordingState.LiveRecordingStateCompleted -> BadgeTone.Ok
                        else -> BadgeTone.Neutral
                    },
                    icon = detailStateIcon(recording.state),
                    modifier = Modifier.testTag(RecordingDetailKeys.STATE),
                )
            }
        }
        DetailTitle(recordingTitle(recording), ImageSet.NONE, centered)
        val episode = listOfNotNull(
            recordingEpisode(recording)?.let { stringResource(R.string.liveTv_recordings_series_episodeNumber, episodeDigits(it)) },
            recordingEpisodeTitle(recording),
        ).joinToString(stringResource(R.string.format_separator))
        if (episode.isNotEmpty()) Text(episode, style = SlouchcatType.body, color = c.tx2)
        val facts = listOfNotNull(
            recording.metadata?.year?.toString(),
            recording.channelName,
            // «60 Min.» as everywhere else of the recordings (H5 of the design review of 7b).
            pluralCount(R.plurals.liveTv_recordings_dialog_minutes, minutesBetween(recording.start, recording.end)),
            fileSize(recording.sizeBytes),
            stringResource(R.string.liveTv_recordings_detail_quality),
        )
        DetailFacts(facts.map { factText(it, centered) }, centered)
        val source = when {
            recording.metadata?.match == LiveRecordingMetadata.Match.LiveRecordingMatchManualNone -> R.string.liveTv_recordings_match_removedNote
            recording.metadata == null && ended -> R.string.liveTv_recordings_match_noMatchNote
            else -> null
        }
        source?.let { NoteLine(SlouchcatIcon.Tv, stringResource(it), c.tx2) }
        recordingNotes(recording).forEach { (text, danger) -> NoteLine(SlouchcatIcon.Alert, text, if (danger) c.danger else c.warn) }
    }
}

private val OPEN_STATES = setOf(LiveRecordingState.LiveRecordingStatePlanned, LiveRecordingState.LiveRecordingStateWaiting, LiveRecordingState.LiveRecordingStateRecording)

/** A sentence with its symbol in [tint] (the source of the words, a note); the text stays readable. */
@Composable
internal fun NoteLine(icon: SlouchcatIcon, text: String, tint: Color) {
    val c = SlouchcatTheme.colors
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
        SlouchcatIconImage(icon, contentDescription = null, size = 16.dp, tint = tint)
        Text(text, style = SlouchcatType.caption, color = if (tint == c.tx2) c.tx2 else c.tx)
    }
}

/** The notes beside the state (14.4, web): the reason (a failure in the danger colour), the minutes missing, the breaks, the hints. */
@Composable
internal fun recordingNotes(recording: LiveRecording): List<Pair<String, Boolean>> {
    val ended = recording.state !in OPEN_STATES
    val failed = recording.state == LiveRecordingState.LiveRecordingStateFailed
    val missing = (recording.missingSeconds + 59) / 60
    return buildList {
        if (ended && recording.state != LiveRecordingState.LiveRecordingStateCompleted) recordingReasonRes(recording.reason)?.let { add(stringResource(it) to failed) }
        if (ended && !failed && missing > 0) add(pluralCount(R.plurals.liveTv_recordings_detail_missingNote, missing) to false)
        if (recording.seams > 0) add(pluralCount(R.plurals.liveTv_recordings_detail_seamsNote, recording.seams) to false)
        if (recording.fileMissing == true) add(stringResource(R.string.liveTv_recordings_hint_fileMissing) to false)
        if (recording.programmeLost == true) add(stringResource(R.string.liveTv_recordings_hint_programmeLost) to false)
        if (recording.notRunHere) add(stringResource(R.string.liveTv_recordings_hint_notRunHere) to false)
    }
}

/**
 * The buttons: «Abspielen»/«Fortsetzen»/«Von Beginn ansehen» (with the player) and «Von Beginn
 * ansehen» beside a begun one; with `canEdit` «Zuordnung korrigieren» and «Löschen» (ended),
 * «Beenden» (running) or «Planung entfernen» (planned, no question); without it the sentence of 9.2.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RecordingActions(recording: LiveRecording, state: RecordingUiState, links: RecordingLinks, events: RecordingDetailEvents, onAsk: (String) -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val play = links.play
    val target = recordingPlayTarget(recording)
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (play != null && target != null) {
            SlouchcatButton(stringResource(target.label), onClick = { play(target.fromStart) }, block = true, leadingIcon = SlouchcatIcon.Play, modifier = Modifier.heightIn(min = 54.dp).testTag(RecordingDetailKeys.PLAY))
            if (target.restart) {
                SlouchcatButton(stringResource(R.string.liveTv_recordings_play_fromStart), onClick = { play(true) }, kind = ButtonKind.Secondary, block = true, modifier = Modifier.testTag(RecordingDetailKeys.RESTART))
            }
        }
        val editable = state.canEdit && !recording.notRunHere
        when {
            editable && state.deletable -> FlowRow(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                SlouchcatButton(stringResource(R.string.liveTv_recordings_match_button), onClick = events::onMatch, kind = ButtonKind.Secondary, modifier = Modifier.testTag(RecordingDetailKeys.MATCH))
                SlouchcatButton(stringResource(R.string.liveTv_recordings_delete_button), onClick = { onAsk(ASK_DELETE) }, kind = ButtonKind.Danger, busy = state.busy, leadingIcon = SlouchcatIcon.Trash, modifier = Modifier.testTag(RecordingDetailKeys.DELETE))
            }
            editable && recording.state == LiveRecordingState.LiveRecordingStateRecording ->
                SlouchcatButton(stringResource(R.string.liveTv_recordings_choice_stop), onClick = { onAsk(ASK_STOP) }, kind = DETAIL_STOP_KIND, busy = state.busy, leadingIcon = SlouchcatIcon.Close, modifier = Modifier.testTag(RecordingDetailKeys.STOP))
            editable && state.stoppable ->
                SlouchcatButton(stringResource(R.string.liveTv_recordings_planned_remove), onClick = events::onStop, kind = ButtonKind.Secondary, busy = state.busy, leadingIcon = SlouchcatIcon.Close, modifier = Modifier.testTag(RecordingDetailKeys.STOP))
            !recording.canEdit -> Text(stringResource(R.string.liveTv_recordings_detail_notYours), style = SlouchcatType.caption, color = c.tx2)
        }
    }
}

/** The summary and «Aufnahmeinformationen». */
@Composable
private fun RecordingBody(recording: LiveRecording, modifier: Modifier = Modifier) {
    var open by rememberSaveable(recording.id) { mutableStateOf(false) }
    val overview = recording.metadata?.episodeOverview ?: recording.metadata?.overview ?: recording.programme?.description
    Column(modifier.fillMaxWidth()) {
        overview?.takeIf { it.isNotBlank() }?.let {
            ClampedText(
                it,
                open = open,
                onToggle = { open = !open },
                more = stringResource(R.string.app_item_more),
                less = stringResource(R.string.app_item_less),
                style = SlouchcatType.body.copy(fontSize = 15.5.sp, lineHeight = 24.sp),
                lines = 4,
                modifier = Modifier.padding(top = 18.dp),
            )
        }
        Section(stringResource(R.string.liveTv_recordings_detail_info), Modifier.testTag(RecordingDetailKeys.INFO)) {
            DetailRows(infoRows(recording))
        }
    }
}

/** The rows of «Aufnahmeinformationen» in the order of the web. */
@Composable
private fun infoRows(recording: LiveRecording): List<Pair<String, String>> {
    val before = if (recording.windowStart.isBefore(recording.start)) minutesBetween(recording.windowStart, recording.start) else 0
    val after = if (recording.windowEnd.isAfter(recording.end)) minutesBetween(recording.end, recording.windowEnd) else 0
    val started = recording.startedAt
    val endedAt = recording.endedAt
    val recorded = when {
        started != null && endedAt != null -> stringResource(R.string.liveTv_times, clockTime(started), clockTime(endedAt))
        started != null -> stringResource(R.string.liveTv_recordings_detail_since, clockTime(started))
        else -> stringResource(R.string.liveTv_recordings_detail_recordedNone)
    }
    val missing = (recording.missingSeconds + 59) / 60
    val metadata = when {
        recording.metadata?.match == LiveRecordingMetadata.Match.LiveRecordingMatchManualNone -> R.string.liveTv_recordings_detail_metadata_removed
        recording.metadata != null -> R.string.liveTv_recordings_detail_metadata_matched
        else -> R.string.liveTv_recordings_detail_metadata_programme
    }
    val margins = if (recording.kind == LiveRecordingKind.LiveRecordingKindInstant) {
        stringResource(R.string.liveTv_recordings_detail_marginsInstant, after.toString())
    } else {
        stringResource(R.string.liveTv_recordings_detail_marginsValue, before.toString(), after.toString())
    }
    return listOfNotNull(
        stringResource(R.string.liveTv_recordings_detail_date) to dayText(recording.start),
        stringResource(R.string.liveTv_recordings_planned_channel) to recording.channelName,
        stringResource(R.string.liveTv_recordings_detail_size) to fileSize(recording.sizeBytes),
        stringResource(R.string.liveTv_recordings_detail_margins) to margins,
        stringResource(R.string.liveTv_recordings_detail_recorded) to recorded,
        stringResource(R.string.liveTv_recordings_detail_broadcast) to stringResource(R.string.liveTv_times, clockTime(recording.start), clockTime(recording.end)),
        stringResource(R.string.liveTv_recordings_detail_missing) to
            if (missing > 0) pluralCount(R.plurals.liveTv_recordings_dialog_minutes, missing) else stringResource(R.string.liveTv_recordings_detail_missingNone),
        if (recording.seams > 0) stringResource(R.string.liveTv_recordings_detail_seams) to recording.seams.toString() else null,
        stringResource(R.string.liveTv_recordings_detail_metadata_label) to stringResource(metadata),
        recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_planned_createdBy) to it },
    )
}
