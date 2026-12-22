package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.common.DetailRows
import com.slouchcat.app.mobile.player.Choice
import com.slouchcat.app.mobile.player.Choices
import com.slouchcat.core.api.generated.models.LiveRecordingMatchHit
import com.slouchcat.core.browse.recordings.MatchChoice
import com.slouchcat.core.browse.recordings.RecordingMatchUiState
import com.slouchcat.core.browse.recordings.recordingErrorRes
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetText
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTextField
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R

/** What «Metadaten korrigieren» asks of its page (the view model `RecordingMatchViewModel`). */
internal interface MatchEvents {
    fun onQuery(text: String)

    fun onSearch()

    fun onChoose(choice: MatchChoice)

    fun onSave()

    fun onClose()
}

/** Test tags of the correction. */
internal object MatchSheetKeys {
    const val QUERY = "match-query"
    const val KEEP = "match-keep"
    const val SAVE = "match-save"

    fun hit(tmdbId: Long) = "match-hit-$tmdbId"
}

/**
 * «Metadaten korrigieren» (concept 32 14.6, 14.8; mockup `#handy/korrektur`): a sheet in full
 * height (building block f) with what is corrected ([what]) and what is assigned ([assigned]) on
 * top, the search field with the title filled in, the hits as choices with title, year and kind (no
 * pictures, the contract has none), «Programmdaten behalten» as the last choice, a sentence without
 * hits, the scope ([episode]: only this episode, E-M6) and «Speichern» once something is chosen.
 */
@Composable
internal fun MatchSheet(state: RecordingMatchUiState, what: String, assigned: String, episode: Boolean, removes: Boolean, events: MatchEvents) {
    val title = stringResource(R.string.liveTv_recordings_match_title)
    SlouchcatSheet(title, onDismiss = events::onClose, fullHeight = true) {
        SheetTitle(title)
        Column(Modifier.padding(horizontal = gutter())) {
            DetailRows(
                listOf(
                    stringResource(R.string.liveTv_recordings_match_recording) to what,
                    stringResource(R.string.liveTv_recordings_match_assigned) to assigned,
                ),
            )
        }
        SlouchcatTextField(
            state.query,
            events::onQuery,
            label = stringResource(R.string.liveTv_recordings_match_query),
            modifier = Modifier.padding(horizontal = gutter(), vertical = 8.dp),
            fieldModifier = Modifier.testTag(MatchSheetKeys.QUERY),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            // The contract takes a search of 2 characters at least (W-3 of the review of 7b).
            keyboardActions = KeyboardActions(onSearch = { if (state.canSearch) events.onSearch() }),
            trailing = { SlouchcatIconButton(SlouchcatIcon.Search, stringResource(R.string.liveTv_recordings_match_search), onClick = events::onSearch, enabled = state.canSearch) },
        )
        val hitsLabel = stringResource(R.string.liveTv_recordings_match_hits)
        Box(Modifier.fillMaxWidth().semantics { contentDescription = hitsLabel }) {
            Choices {
                when (val hits = state.hits) {
                    Loadable.Loading -> Box(Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(Modifier.size(28.dp), color = SlouchcatTheme.colors.tx, strokeWidth = 3.dp)
                    }
                    Loadable.Empty -> SheetText(stringResource(R.string.liveTv_recordings_match_none, state.query.trim()))
                    is Loadable.Failed -> Note(stringResource(recordingErrorRes(state.searchCode)), Modifier.padding(horizontal = gutter()), warning = true)
                    is Loadable.Ready -> hits.value.forEach { hit ->
                        val chosen = (state.choice as? MatchChoice.Hit)?.hit?.tmdbId == hit.tmdbId && (state.choice as MatchChoice.Hit).hit.media == hit.media
                        Choice(hit.title, hitLine(hit), selected = chosen, modifier = Modifier.testTag(MatchSheetKeys.hit(hit.tmdbId))) { events.onChoose(MatchChoice.Hit(hit)) }
                    }
                    null -> Unit
                }
                Choice(
                    stringResource(R.string.liveTv_recordings_match_keep),
                    stringResource(if (removes) R.string.liveTv_recordings_match_keepRemoves else R.string.liveTv_recordings_match_keepNone),
                    selected = state.choice == MatchChoice.Keep,
                    modifier = Modifier.testTag(MatchSheetKeys.KEEP),
                ) { events.onChoose(MatchChoice.Keep) }
            }
        }
        SheetText(stringResource(if (episode) R.string.liveTv_recordings_match_scopeEpisode else R.string.liveTv_recordings_match_scopeRecording))
        if (state.choice == null) SheetText(stringResource(R.string.liveTv_recordings_match_required))
        SheetActions {
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = events::onClose, kind = ButtonKind.Secondary, block = true, modifier = Modifier.weight(1f))
            SlouchcatButton(
                stringResource(R.string.liveTv_recordings_match_save),
                onClick = events::onSave,
                enabled = state.canSave,
                busy = state.saving,
                block = true,
                modifier = Modifier.weight(1f).testTag(MatchSheetKeys.SAVE),
            )
        }
    }
}

/** «2025 · Serie» of a hit. */
@Composable
private fun hitLine(hit: LiveRecordingMatchHit): String = listOfNotNull(
    hit.year?.toString(),
    stringResource(if (hit.media == LiveRecordingMatchHit.Media.LiveRecordingHitShow) R.string.liveTv_recordings_detail_media_show else R.string.liveTv_recordings_detail_media_movie),
).joinToString(stringResource(R.string.format_separator))
