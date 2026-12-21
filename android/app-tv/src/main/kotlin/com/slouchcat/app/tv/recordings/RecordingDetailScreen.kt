package com.slouchcat.app.tv.recordings

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.EmptyState
import com.slouchcat.app.tv.browse.KindLine
import com.slouchcat.app.tv.browse.MetaLine
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.browse.screenWidth
import com.slouchcat.app.tv.common.LoadableContent
import com.slouchcat.app.tv.livetv.LiveLogo
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.ui.BackdropMode
import com.slouchcat.app.tv.ui.DetailValue
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvBackdrop
import com.slouchcat.app.tv.ui.TvBadge
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDetailRows
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingUiState
import com.slouchcat.core.browse.recordings.episodeDigits
import com.slouchcat.core.browse.recordings.recordingEpisode
import com.slouchcat.core.browse.recordings.recordingEpisodeTitle
import com.slouchcat.core.browse.recordings.recordingMediaRes
import com.slouchcat.core.browse.recordings.recordingPlayTarget
import com.slouchcat.core.browse.recordings.recordingReasonRes
import com.slouchcat.core.browse.recordings.recordingTitle
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.strings.R
import kotlinx.coroutines.launch

/** Test tags and focus keys of the details of a recording. */
internal object RecordingDetailKeys {
    const val PAGE = "recording-detail"
    const val PLAY = "recording-detail-play"
    const val RESTART = "recording-detail-restart"
    const val SERIES = "recording-detail-series"
    const val MATCH = "recording-detail-match"
    const val DELETE = "recording-detail-delete"
    const val STOP = "recording-detail-stop"
    const val REMOVE = "recording-detail-remove"
    const val INFO = "recording-detail-info"
    const val RETRY = "recording-detail-retry"
    const val BACK = "recording-detail-back"
    const val NOT_YOURS = "recording-detail-not-yours"
}

/**
 * Where the details lead. [play]: the player at the start ([Boolean] `true`) or where the server
 * resumes, `null` while the player is not there; [series]: «Alle Folgen der Serie» of an episode;
 * [match]: «Zuordnung korrigieren», `null` while that page is not there; [back]: leaves the page.
 */
internal data class RecordingDetailLinks(
    val back: () -> Unit,
    val play: ((fromStart: Boolean) -> Unit)? = null,
    val series: (() -> Unit)? = null,
    val match: (() -> Unit)? = null,
)

/** What the details ask of their page; a change that cannot be undone comes after the page's question. */
internal interface RecordingDetailEvents {
    fun onRetry()

    /** Ends a running recording or removes a planned one. */
    fun onStop()

    fun onDelete()
}

private enum class DetailAsk { Delete, Stop }

/**
 * The details of a recording on the TV (concept 32, 14.4 and 14.9; mockup `#tv/folge`,
 * `#tv/ersatzkarte`; E-M21): a film, a programme or one episode of a series. Behind it the picture
 * of the match (dimmed once the focus leaves the head), else the channel's logo; the kind and the
 * state with their words, the title, the episode, «Jahr · Sender · Dauer · Grösse ·
 * Originalqualität» (no age rating, E-M10), where the words come from and why it ended so; then
 * every action as a button: «Abspielen» (with the player), «Alle Folgen der Serie», with `canEdit`
 * «Zuordnung korrigieren» and «Löschen» (ended, after the question; E-M6: only this recording),
 * «Aufnahme beenden» (running, after the question) or «Planung entfernen» (planned, without);
 * without it the sentence of 9.2. Below «Aufnahmeinformationen», a block that takes the focus so Down
 * reaches it. 404 is «not there» with a way back (rule 12).
 */
@Composable
internal fun RecordingDetailScreen(state: RecordingUiState, images: ServerImages?, links: RecordingDetailLinks, events: RecordingDetailEvents) {
    val focus = rememberFocusMemory()
    var ask by remember { mutableStateOf<DetailAsk?>(null) }
    var inHero by remember { mutableStateOf(true) }
    val recording = (state.recording as? Loadable.Ready)?.value
    val start = LocalContentStart.current
    Box(Modifier.fillMaxSize().testTag(RecordingDetailKeys.PAGE)) {
        val width = with(LocalDensity.current) { screenWidth().roundToPx() }
        val backdrop = recording?.let { images?.recordingBackdrops(it.id, it.metadata?.images)?.pick(width) }
        TvBackdrop(backdrop, mode = if (inHero) BackdropMode.Hero else BackdropMode.Dim)
        when (val loaded = state.recording) {
            is Loadable.Ready -> {
                val list = rememberLazyListState()
                val scope = rememberCoroutineScope()
                LazyColumn(state = list, modifier = Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = TvDimens.Browse.DetailTop)) {
                    item(key = "hero") {
                        Hero(loaded.value, state, images, backdrop == null, links, focus, onAsk = { ask = it }, onRemove = events::onStop, onFocus = { has ->
                            if (has && !inHero) scope.launch { list.animateScrollToItem(0) }
                            inHero = has
                        })
                    }
                    item(key = "info") { Info(loaded.value, focus) }
                }
            }
            is Loadable.Failed -> if (loaded.error == LoadError.NotFound) {
                NotThere(stringResource(R.string.liveTv_recordings_detail_notFound), links.back, focus)
            } else {
                LoadableContent(loaded, onRetry = events::onRetry, modifier = Modifier.padding(start = start, top = TvDimens.Browse.DetailTop), retryModifier = Modifier.focusKey(focus, RecordingDetailKeys.RETRY).testTag(RecordingDetailKeys.RETRY)) {}
            }
            else -> LoadableContent(loaded, onRetry = events::onRetry, modifier = Modifier.padding(start = start, top = TvDimens.Browse.DetailTop)) {}
        }
    }
    val first = when {
        recording == null -> if (state.recording == Loadable.Failed(LoadError.NotFound)) RecordingDetailKeys.BACK else RecordingDetailKeys.RETRY
        else -> firstAction(recording, state, links)
    }
    // A new state takes its button along («Aufnahme beenden», «Planung entfernen»): the focus goes to the first one then (H-4).
    focus.StartFocus(first, state.recording::class, recording?.state)
    if (recording != null) {
        when (ask) {
            DetailAsk.Delete -> RecordingQuestion(
                stringResource(R.string.liveTv_recordings_delete_title),
                deleteBody(recording),
                stringResource(R.string.liveTv_recordings_delete_confirm),
                onConfirm = events::onDelete,
                onDismiss = {
                    ask = null
                    focus.restore()
                },
            )
            DetailAsk.Stop -> StopQuestion(
                running = true,
                recordingTitle(recording),
                onConfirm = events::onStop,
                onDismiss = {
                    ask = null
                    focus.restore()
                },
            )
            null -> Unit
        }
    }
}

/** «Aufnahme löschen?»: the title, what is freed, the whole account; for an episode «Die übrigen Folgen der Serie bleiben.». */
@Composable
internal fun deleteBody(recording: LiveRecording): String {
    val body = stringResource(R.string.liveTv_recordings_delete_body, recordingTitle(recording), sizeText(recording.sizeBytes))
    val episode = recording.kind == LiveRecordingKind.LiveRecordingKindSeries || recording.seriesKey != null
    return if (episode) stringResource(R.string.format_sentences, body, stringResource(R.string.liveTv_recordings_delete_episodeNote)) else body
}

/** Gone (404) or deleted: [title] and the way back, which takes the focus. */
@Composable
internal fun NotThere(title: String, onBack: () -> Unit, focus: FocusMemory) {
    Column(Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.Browse.DetailTop)) {
        EmptyState(SlouchcatIcon.Record.vector, title, null) {
            TvButton(
                stringResource(R.string.liveTv_recordings_detail_toRecordings),
                onClick = onBack,
                icon = SlouchcatIcon.Back.vector,
                kind = TvButtonKind.Primary,
                modifier = Modifier.focusKey(focus, RecordingDetailKeys.BACK).testTag(RecordingDetailKeys.BACK),
            )
        }
    }
}

/** Which button has the focus first: the first of the head, else the information. */
private fun firstAction(recording: LiveRecording, state: RecordingUiState, links: RecordingDetailLinks): String {
    val editable = state.canEdit && !recording.notRunHere
    return when {
        links.play != null && recordingPlayTarget(recording) != null -> RecordingDetailKeys.PLAY
        links.series != null && recording.seriesKey != null -> RecordingDetailKeys.SERIES
        editable && state.deletable && links.match != null -> RecordingDetailKeys.MATCH
        editable && state.deletable -> RecordingDetailKeys.DELETE
        editable && recording.state == LiveRecordingState.LiveRecordingStateRecording -> RecordingDetailKeys.STOP
        editable && state.stoppable -> RecordingDetailKeys.REMOVE
        else -> RecordingDetailKeys.INFO
    }
}

private val OPEN_STATES = setOf(LiveRecordingState.LiveRecordingStatePlanned, LiveRecordingState.LiveRecordingStateWaiting, LiveRecordingState.LiveRecordingStateRecording)

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Hero(
    recording: LiveRecording,
    state: RecordingUiState,
    images: ServerImages?,
    withoutPicture: Boolean,
    links: RecordingDetailLinks,
    focus: FocusMemory,
    onAsk: (DetailAsk) -> Unit,
    onRemove: () -> Unit,
    onFocus: (Boolean) -> Unit,
) {
    val c = SlouchcatTheme.colors
    val separator = stringResource(R.string.format_separator)
    val ended = recording.state !in OPEN_STATES
    Column(
        Modifier
            .fillMaxWidth()
            .heightIn(min = TvDimens.Browse.HeroHeight)
            .padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.Browse.DetailTop, bottom = TvDimens.Browse.DetailBottom)
            .onFocusChanged { onFocus(it.hasFocus) },
        verticalArrangement = Arrangement.spacedBy(TvDimens.s),
    ) {
        // Without a picture the channel's logo stands for it (the fallback card, E-M8).
        if (withoutPicture) LiveLogo(images?.liveLogo(recording.channelId), TvDimens.Browse.HeadIcon, maxWidth = TvDimens.Browse.HeadIcon * 2)
        Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
            KindLine(stringResource(recordingMediaRes(recording)))
            stateBadge(recording.state)?.let { TvBadge(it.text, tone = it.tone, icon = it.icon) }
        }
        Text(recordingTitle(recording), style = TvType.h1, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() }.widthIn(max = TvDimens.Browse.DetailOverview))
        val episode = listOfNotNull(recordingEpisode(recording)?.let { stringResource(R.string.liveTv_recordings_series_episodeNumber, episodeDigits(it)) }, recordingEpisodeTitle(recording)).joinToString(separator)
        if (episode.isNotEmpty()) Text(episode, style = TvType.largeStrong, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
        MetaLine(
            listOfNotNull(
                recording.metadata?.year?.toString(),
                recording.channelName,
                pluralCount(R.plurals.liveTv_recordings_dialog_minutes, recordingMinutes(recording.start, recording.end).toInt()),
                sizeText(recording.sizeBytes),
                stringResource(R.string.liveTv_recordings_detail_quality),
            ),
        )
        val source = when {
            recording.metadata?.match == LiveRecordingMetadata.Match.LiveRecordingMatchManualNone -> R.string.liveTv_recordings_match_removedNote
            recording.metadata == null && ended -> R.string.liveTv_recordings_match_noMatchNote
            else -> null
        }
        source?.let { Text(stringResource(it), style = TvType.small, color = c.tx2) }
        detailNotes(recording).forEach { (text, failed) -> TvNote(text, tone = if (failed) NoteTone.Bad else NoteTone.Warn, small = true) }
        val overview = recording.metadata?.episodeOverview ?: recording.metadata?.overview ?: recording.programme?.description
        overview?.takeIf { it.isNotBlank() }?.let {
            Text(it, style = TvType.body, color = c.tx2, maxLines = 3, overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = TvDimens.Browse.DetailOverview))
        }
        Actions(recording, state, links, focus, onAsk, onRemove)
    }
}

/** The notes below the facts (14.4): the reason (a failure as such), the minutes missing, the breaks, the hints. */
@Composable
private fun detailNotes(recording: LiveRecording): List<Pair<String, Boolean>> {
    val ended = recording.state !in OPEN_STATES
    val failed = recording.state == LiveRecordingState.LiveRecordingStateFailed
    val missing = ((recording.missingSeconds + 59) / 60).toInt()
    return buildList {
        if (ended && recording.state != LiveRecordingState.LiveRecordingStateCompleted) recordingReasonRes(recording.reason)?.let { add(stringResource(it) to failed) }
        if (ended && !failed && missing > 0) add(pluralCount(R.plurals.liveTv_recordings_detail_missingNote, missing) to false)
        if (recording.seams > 0) add(pluralCount(R.plurals.liveTv_recordings_detail_seamsNote, recording.seams) to false)
        if (recording.fileMissing == true) add(stringResource(R.string.liveTv_recordings_hint_fileMissing) to false)
        if (recording.programmeLost == true) add(stringResource(R.string.liveTv_recordings_hint_programmeLost) to false)
        if (recording.notRunHere) add(stringResource(R.string.liveTv_recordings_hint_notRunHere) to false)
    }
}

/** The buttons of the head (E-M21: every action of the menus as a button). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Actions(recording: LiveRecording, state: RecordingUiState, links: RecordingDetailLinks, focus: FocusMemory, onAsk: (DetailAsk) -> Unit, onRemove: () -> Unit) {
    val target = recordingPlayTarget(recording)
    val editable = state.canEdit && !recording.notRunHere
    FlowRow(Modifier.padding(top = TvDimens.l), horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        val play = links.play
        if (play != null && target != null) {
            TvButton(stringResource(target.label), onClick = { play(target.fromStart) }, icon = SlouchcatIcon.Play.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusKey(focus, RecordingDetailKeys.PLAY).testTag(RecordingDetailKeys.PLAY))
            if (target.restart) {
                TvButton(stringResource(R.string.liveTv_recordings_play_fromStart), onClick = { play(true) }, icon = SlouchcatIcon.Rew.vector, modifier = Modifier.focusKey(focus, RecordingDetailKeys.RESTART).testTag(RecordingDetailKeys.RESTART))
            }
        }
        val series = links.series
        if (series != null && recording.seriesKey != null) {
            TvButton(stringResource(R.string.liveTv_recordings_detail_allEpisodes), onClick = series, icon = SlouchcatIcon.Tv.vector, modifier = Modifier.focusKey(focus, RecordingDetailKeys.SERIES).testTag(RecordingDetailKeys.SERIES))
        }
        when {
            editable && state.deletable -> {
                links.match?.let { match ->
                    TvButton(stringResource(R.string.liveTv_recordings_match_button), onClick = match, icon = SlouchcatIcon.Search.vector, modifier = Modifier.focusKey(focus, RecordingDetailKeys.MATCH).testTag(RecordingDetailKeys.MATCH))
                }
                TvButton(
                    stringResource(R.string.liveTv_recordings_delete_button),
                    onClick = { if (!state.busy) onAsk(DetailAsk.Delete) },
                    icon = SlouchcatIcon.Trash.vector,
                    danger = true,
                    modifier = Modifier.focusKey(focus, RecordingDetailKeys.DELETE).testTag(RecordingDetailKeys.DELETE),
                )
            }
            editable && recording.state == LiveRecordingState.LiveRecordingStateRecording -> TvButton(
                stringResource(R.string.liveTv_recordings_choice_stop),
                onClick = { if (!state.busy) onAsk(DetailAsk.Stop) },
                icon = SlouchcatIcon.Close.vector,
                danger = true,
                modifier = Modifier.focusKey(focus, RecordingDetailKeys.STOP).testTag(RecordingDetailKeys.STOP),
            )
            // A planned one goes without a question (14.4).
            editable && state.stoppable -> TvButton(
                stringResource(R.string.liveTv_recordings_planned_remove),
                onClick = { if (!state.busy) onRemove() },
                icon = SlouchcatIcon.Trash.vector,
                danger = true,
                modifier = Modifier.focusKey(focus, RecordingDetailKeys.REMOVE).testTag(RecordingDetailKeys.REMOVE),
            )
        }
    }
    when {
        recording.notRunHere -> TvNote(stringResource(R.string.liveTv_recordings_sandbox_recording), small = true)
        !recording.canEdit -> TvNote(stringResource(R.string.liveTv_recordings_detail_notYours), small = true, modifier = Modifier.testTag(RecordingDetailKeys.NOT_YOURS))
    }
}

/** «Aufnahmeinformationen» (14.4), in the order of the web; the block takes the focus, so Down reaches and shows it. */
@Composable
private fun Info(recording: LiveRecording, focus: FocusMemory) {
    val c = SlouchcatTheme.colors
    var focused by remember { mutableStateOf(false) }
    val heading = stringResource(R.string.liveTv_recordings_detail_info)
    Column(Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX).widthIn(max = TvDimens.Dialog.Width), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        Text(heading, style = TvType.largeStrong, modifier = Modifier.semantics { heading() })
        Box(
            Modifier
                .fillMaxWidth()
                .focusKey(focus, RecordingDetailKeys.INFO)
                .onFocusChanged { focused = it.isFocused }
                .focusable()
                // The block a screen reader lands on has the heading as its name; its rows follow (H-1 of the design review of 7c).
                .semantics(mergeDescendants = true) { contentDescription = heading }
                .border(BorderStroke(TvDimens.borderThick, if (focused) c.tx else Color.Transparent), RoundedCornerShape(TvDimens.radiusField))
                .padding(TvDimens.s)
                .testTag(RecordingDetailKeys.INFO),
        ) {
            TvDetailRows(infoRows(recording).map { (key, value) -> key to @Composable { DetailValue(value) } }, keyWidth = TvDimens.Settings.Key)
        }
    }
}

/** The rows of «Aufnahmeinformationen» in the order of the web. */
@Composable
private fun infoRows(recording: LiveRecording): List<Pair<String, String>> {
    val before = if (recording.windowStart.isBefore(recording.start)) recordingMinutes(recording.windowStart, recording.start) else 0L
    val after = if (recording.windowEnd.isAfter(recording.end)) recordingMinutes(recording.end, recording.windowEnd) else 0L
    val started = recording.startedAt
    val endedAt = recording.endedAt
    val recorded = when {
        started != null && endedAt != null -> timeRange(started, endedAt)
        started != null -> stringResource(R.string.liveTv_recordings_detail_since, clockTime(started))
        else -> stringResource(R.string.liveTv_recordings_detail_recordedNone)
    }
    val missing = ((recording.missingSeconds + 59) / 60).toInt()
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
        stringResource(R.string.liveTv_recordings_detail_size) to sizeText(recording.sizeBytes),
        stringResource(R.string.liveTv_recordings_detail_margins) to margins,
        stringResource(R.string.liveTv_recordings_detail_recorded) to recorded,
        stringResource(R.string.liveTv_recordings_detail_broadcast) to timeRange(recording.start, recording.end),
        stringResource(R.string.liveTv_recordings_detail_missing) to
            if (missing > 0) pluralCount(R.plurals.liveTv_recordings_dialog_minutes, missing) else stringResource(R.string.liveTv_recordings_detail_missingNone),
        if (recording.seams > 0) stringResource(R.string.liveTv_recordings_detail_seams) to recording.seams.toString() else null,
        stringResource(R.string.liveTv_recordings_detail_metadata_label) to stringResource(metadata),
        recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_planned_createdBy) to it },
    )
}
