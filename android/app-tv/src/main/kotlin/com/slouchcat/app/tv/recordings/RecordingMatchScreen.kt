package com.slouchcat.app.tv.recordings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import com.slouchcat.app.tv.common.LoadableContent
import com.slouchcat.app.tv.search.TYPING_START
import com.slouchcat.app.tv.search.TvTyping
import com.slouchcat.app.tv.search.hardwareTyping
import com.slouchcat.app.tv.search.rememberTypingMode
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.shell.besideClock
import com.slouchcat.app.tv.ui.DetailValue
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDetailRows
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMatchHit
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.browse.recordings.MatchChoice
import com.slouchcat.core.browse.recordings.RecordingMatchUiState
import com.slouchcat.core.browse.recordings.recordingEpisode
import com.slouchcat.core.browse.recordings.recordingErrorRes
import com.slouchcat.core.browse.recordings.recordingTitle
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R

/** Test tags and focus keys of the correction of the metadata. */
internal object RecordingMatchKeys {
    const val PAGE = "recording-match"
    const val SEARCH = "recording-match-search"
    const val KEEP = "recording-match-keep"
    const val SAVE = "recording-match-save"
    const val HITS = "recording-match-hits"
    const val RETRY = "recording-match-retry"
    const val SHORT = "recording-match-short"
    const val NONE = "recording-match-none"
    const val FAILED = "recording-match-failed"
    const val ASSIGNED = "recording-match-assigned"

    fun hit(hit: LiveRecordingMatchHit) = "recording-match-hit-${hit.media.value}-${hit.tmdbId}"
}

/** What the correction asks of its page (the view model `RecordingMatchViewModel`, the recording's). */
internal interface RecordingMatchEvents {
    fun onQuery(text: String)

    fun onSearch()

    fun onChoose(choice: MatchChoice)

    fun onSave()

    /** Reads the recording again after it failed to load. */
    fun onRetry()
}

/**
 * Whether [recording] has a match from TMDB now: then «Programmdaten behalten» removes it, and the
 * hit of that match is chosen once the hits are there (mobile `MatchHost`, web `MatchRecordingDialog`).
 */
internal fun matchedNow(recording: LiveRecording): Boolean {
    val metadata = recording.metadata
    return metadata != null && metadata.match != LiveRecordingMetadata.Match.LiveRecordingMatchManualNone && metadata.media != null && metadata.tmdbId != null
}

/** The first search: the title of the programme data, else the one of the match (mobile `MatchHost`). */
internal fun matchQuery(recording: LiveRecording): String = (recording.programme?.title ?: recording.metadata?.title ?: "").trim()

/**
 * «Metadaten korrigieren» on the TV (concept 32, 14.6 and 14.9; E-M7; mockup `#tv/korrektur`): a
 * page of its own in the frame of the shell, for one recording or one episode (E-M6). On the left
 * the typing of the search ([TvTyping]: the own keys, «Tastatur des Geräts», [voice] where the TV
 * has it; a plugged-in keyboard types as well), filled with the title, and «Suchen», which needs two
 * characters ([RecordingMatchUiState.canSearch]). On the right what is assigned now, the hits with
 * title, year and kind (no pictures, the contract has none), «Programmdaten behalten», the scope
 * and «Speichern» once something is chosen. [recording]: the recording while it loads, gone (404)
 * or failed; [onBack] leaves the page without saving.
 */
@Composable
internal fun RecordingMatchScreen(
    recording: Loadable<LiveRecording>,
    state: RecordingMatchUiState,
    voice: (() -> Unit)?,
    onBack: () -> Unit,
    events: RecordingMatchEvents,
) {
    val focus = rememberFocusMemory()
    val start = LocalContentStart.current
    val shown = (recording as? Loadable.Ready)?.value
    when {
        shown != null && shown.canEdit && !shown.notRunHere -> MatchContent(shown, state, voice, focus, events)
        shown != null -> Column(Modifier.fillMaxSize().testTag(RecordingMatchKeys.PAGE)) {
            // Rule 12: the server decides; the page says why nothing can be changed here.
            NotThere(stringResource(if (shown.notRunHere) R.string.liveTv_recordings_sandbox_recording else R.string.liveTv_recordings_detail_notYours), onBack, focus)
        }
        recording == Loadable.Failed(LoadError.NotFound) -> Column(Modifier.fillMaxSize().testTag(RecordingMatchKeys.PAGE)) {
            NotThere(stringResource(R.string.liveTv_recordings_detail_notFound), onBack, focus)
        }
        else -> Column(Modifier.fillMaxSize().testTag(RecordingMatchKeys.PAGE)) {
            LoadableContent(
                recording,
                onRetry = events::onRetry,
                modifier = Modifier.padding(start = start, top = TvDimens.Browse.DetailTop),
                retryModifier = Modifier.focusKey(focus, RecordingMatchKeys.RETRY).testTag(RecordingMatchKeys.RETRY),
            ) {}
        }
    }
    val first = when {
        shown != null && shown.canEdit && !shown.notRunHere -> TYPING_START
        shown != null || recording == Loadable.Failed(LoadError.NotFound) -> RecordingDetailKeys.BACK
        else -> RecordingMatchKeys.RETRY
    }
    focus.StartFocus(first, recording::class)
    // «Suchen» or «Speichern» locked while it had the focus (a key deleted, a new search): the focus goes to the keys.
    LaunchedEffect(state.canSearch, state.choice != null) {
        val lost = (focus.last == RecordingMatchKeys.SEARCH && !state.canSearch) || (focus.last == RecordingMatchKeys.SAVE && state.choice == null)
        if (lost) focus.focus(TYPING_START)
    }
}

@Composable
private fun MatchContent(recording: LiveRecording, state: RecordingMatchUiState, voice: (() -> Unit)?, focus: FocusMemory, events: RecordingMatchEvents) {
    val c = SlouchcatTheme.colors
    val separator = stringResource(R.string.format_separator)
    val mode = rememberTypingMode()
    val episode = recording.seriesKey != null && recordingEpisode(recording) != null
    val what = if (episode) recordingTitle(recording) + separator + episodeName(recording) else recordingTitle(recording)
    Row(
        Modifier
            .fillMaxSize()
            .testTag(RecordingMatchKeys.PAGE)
            .padding(start = LocalContentStart.current, top = TvDimens.safeY)
            .hardwareTyping(mode, { state.query }, events::onQuery),
        horizontalArrangement = Arrangement.spacedBy(TvDimens.xxl),
    ) {
        Column {
            TvTyping(
                text = state.query,
                onText = events::onQuery,
                onClear = { events.onQuery("") },
                focus = focus,
                mode = mode,
                placeholder = stringResource(R.string.liveTv_recordings_match_query),
                title = {
                    Column(verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
                        Text(stringResource(R.string.liveTv_recordings_match_title), style = TvType.h1, modifier = Modifier.semantics { heading() })
                        Text(what, style = TvType.large, color = c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    }
                },
                voice = voice,
            )
            TvButton(
                stringResource(R.string.liveTv_recordings_match_search),
                onClick = events::onSearch,
                icon = SlouchcatIcon.Search.vector,
                enabled = state.canSearch,
                modifier = Modifier.padding(top = TvDimens.l).focusKey(focus, RecordingMatchKeys.SEARCH).testTag(RecordingMatchKeys.SEARCH),
            )
        }
        CompositionLocalProvider(LocalContentStart provides 0.dp) {
            Hits(recording, state, focus, events, Modifier.weight(1f))
        }
    }
}

@Composable
private fun Hits(recording: LiveRecording, state: RecordingMatchUiState, focus: FocusMemory, events: RecordingMatchEvents, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val matched = matchedNow(recording)
    LazyColumn(
        modifier.fillMaxSize().testTag(RecordingMatchKeys.HITS),
        contentPadding = PaddingValues(end = TvDimens.safeX, bottom = TvDimens.Browse.DetailTop),
        verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap),
    ) {
        item(key = "assigned") {
            TvDetailRows(
                listOf(stringResource(R.string.liveTv_recordings_match_assigned) to @Composable { DetailValue(assignedText(recording)) }),
                keyWidth = TvDimens.Settings.Key,
                // On the clock's line: it leaves the clock's room free (W-1 of the design review of 7c).
                modifier = Modifier.besideClock().padding(bottom = TvDimens.l).testTag(RecordingMatchKeys.ASSIGNED),
            )
        }
        item(key = "heading") {
            Text(stringResource(R.string.liveTv_recordings_match_hits), style = TvType.h2, modifier = Modifier.semantics { heading() }.padding(bottom = TvDimens.s))
        }
        when (val hits = state.hits) {
            null -> if (!state.canSearch) {
                item(key = "short") { Text(stringResource(R.string.search_tooShort), style = TvType.large, color = c.tx2, modifier = Modifier.testTag(RecordingMatchKeys.SHORT)) }
            }
            Loadable.Loading -> item(key = "loading") { TvBusy(stringResource(R.string.liveTv_recordings_match_searching), Modifier.padding(vertical = TvDimens.l)) }
            Loadable.Empty -> item(key = "none") {
                Text(stringResource(R.string.liveTv_recordings_match_none, state.query.trim()), style = TvType.large, color = c.tx2, modifier = Modifier.testTag(RecordingMatchKeys.NONE))
            }
            is Loadable.Failed -> item(key = "failed") {
                TvNote(stringResource(recordingErrorRes(state.searchCode)), tone = NoteTone.Warn, modifier = Modifier.testTag(RecordingMatchKeys.FAILED))
            }
            is Loadable.Ready -> items(hits.value.size, key = { RecordingMatchKeys.hit(hits.value[it]) }) { index ->
                val hit = hits.value[index]
                val chosen = (state.choice as? MatchChoice.Hit)?.hit?.let { it.tmdbId == hit.tmdbId && it.media == hit.media } == true
                val tag = RecordingMatchKeys.hit(hit)
                TvMenuItem(
                    hit.title,
                    onClick = { events.onChoose(MatchChoice.Hit(hit)) },
                    subtitle = hitLine(hit),
                    chevron = false,
                    selected = chosen,
                    modifier = Modifier.focusKey(focus, tag).testTag(tag),
                )
            }
        }
        item(key = "keep") {
            TvMenuItem(
                stringResource(R.string.liveTv_recordings_match_keep),
                onClick = { events.onChoose(MatchChoice.Keep) },
                subtitle = stringResource(if (matched) R.string.liveTv_recordings_match_keepRemoves else R.string.liveTv_recordings_match_keepNone),
                chevron = false,
                selected = state.choice == MatchChoice.Keep,
                modifier = Modifier.padding(top = TvDimens.s).focusKey(focus, RecordingMatchKeys.KEEP).testTag(RecordingMatchKeys.KEEP),
            )
        }
        item(key = "scope") {
            Column(Modifier.fillMaxWidth().padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
                Text(
                    stringResource(if (recording.seriesKey != null) R.string.liveTv_recordings_match_scopeEpisode else R.string.liveTv_recordings_match_scopeRecording),
                    style = TvType.body,
                    color = c.tx2,
                )
                if (state.choice == null) Text(stringResource(R.string.liveTv_recordings_match_required), style = TvType.body, color = c.tx2)
                Row {
                    TvButton(
                        stringResource(if (state.saving) R.string.liveTv_recordings_match_saving else R.string.liveTv_recordings_match_save),
                        // A second OK while it saves does nothing (the view model holds it); the focus stays.
                        onClick = events::onSave,
                        icon = SlouchcatIcon.Check.vector,
                        kind = TvButtonKind.Primary,
                        enabled = state.choice != null,
                        modifier = Modifier.focusKey(focus, RecordingMatchKeys.SAVE).testTag(RecordingMatchKeys.SAVE),
                    )
                }
            }
        }
    }
}

/** What is assigned now: the match with year and kind, else whether the programme data stand alone. */
@Composable
private fun assignedText(recording: LiveRecording): String {
    val metadata = recording.metadata
    val separator = stringResource(R.string.format_separator)
    return when {
        metadata?.match == LiveRecordingMetadata.Match.LiveRecordingMatchManualNone -> stringResource(R.string.liveTv_recordings_match_assignedRemoved)
        metadata?.title != null -> listOfNotNull(
            metadata.title,
            metadata.media?.let { media ->
                listOfNotNull(
                    metadata.year?.toString(),
                    stringResource(if (media == LiveRecordingMetadata.Media.LiveRecordingMediaShow) R.string.liveTv_recordings_detail_media_show else R.string.liveTv_recordings_detail_media_movie),
                ).joinToString(separator)
            },
        ).joinToString(separator)
        else -> stringResource(R.string.liveTv_recordings_match_assignedNone)
    }
}

/** «2025 · Serie» of a hit. */
@Composable
private fun hitLine(hit: LiveRecordingMatchHit): String = listOfNotNull(
    hit.year?.toString(),
    stringResource(if (hit.media == LiveRecordingMatchHit.Media.LiveRecordingHitShow) R.string.liveTv_recordings_detail_media_show else R.string.liveTv_recordings_detail_media_movie),
).joinToString(stringResource(R.string.format_separator))
