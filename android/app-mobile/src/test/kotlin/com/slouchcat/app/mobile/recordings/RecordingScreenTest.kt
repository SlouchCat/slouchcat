package com.slouchcat.app.mobile.recordings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performTextReplacement
import com.slouchcat.app.mobile.livetv.LiveTvKeys
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.app.mobile.livetv.TABLET
import com.slouchcat.app.mobile.livetv.s
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMatchHit
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingReason
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.MatchChoice
import com.slouchcat.core.browse.recordings.RecordingMatchUiState
import com.slouchcat.core.browse.recordings.RecordingUiState
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The details of a recording on the phone (concept 32, 14.4, 14.8, E-M6, E-M10; rule 8): the
 * fallback card without a picture, the kind and the state with their words, the facts without an
 * age rating, the notes; «Abspielen» only with the player; «Zuordnung korrigieren» and «Löschen»
 * (after a question) only with `canEdit` on an ended one, «Beenden» after a question on a running
 * one, «Planung entfernen» on a planned one; «Aufnahmeinformationen»; «not there» for 404; every
 * control labelled and at least 48 dp at two widths and 200 % font; the bar of «Fernsehen» with
 * «Aufnahmen» chosen; Back leaves. And the sheet «Metadaten korrigieren» (building block f).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val asked = mutableListOf<String>()

    private val programme = LiveRecordingProgramme(start = liveRecording(1).start, end = liveRecording(1).end, title = "Tatort", subtitle = "Der Fall", description = "Ein Fall für zwei.")

    private fun ended(canEdit: Boolean = true) = liveRecording(1, canEdit = canEdit).copy(
        programme = programme,
        metadata = LiveRecordingMetadata(match = LiveRecordingMetadata.Match.LiveRecordingMatchAuto, media = LiveRecordingMetadata.Media.LiveRecordingMediaShow, title = "Tatort", year = 2024, season = 1, episode = 3, minAge = 16),
        missingSeconds = 120,
        startedAt = liveRecording(1).start,
        endedAt = liveRecording(1).end,
        createdByProfile = "Marco",
        seriesKey = "tatort",
    )

    private val links = RecordingLinks(
        back = { asked += "back" },
        bar = { target -> asked += "bar:$target" },
        play = { fromStart -> asked += "play:$fromStart" },
        series = { asked += "series" },
    )

    private val events = object : RecordingDetailEvents {
        override fun onRetry() { asked += "retry" }
        override fun onStop() { asked += "stop" }
        override fun onDelete() { asked += "delete" }
        override fun onMatch() { asked += "match" }
    }

    private var shown by mutableStateOf(RecordingUiState())
    private var content = false

    private fun show(recording: LiveRecording?, failed: LoadError? = null, withLinks: RecordingLinks = links) {
        shown = RecordingUiState(recording = recording?.let { Loadable.Ready(it) } ?: failed?.let { Loadable.Failed(it) } ?: Loadable.Loading)
        if (!content) {
            content = true
            compose.setContent { SlouchcatTheme { RecordingScreen(shown, images = null, withLinks, events) } }
        }
        compose.waitForIdle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun hasWords(text: String) = compose.onAllNodes(hasText(text, substring = true), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun checkControls() {
        show(ended())
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        assertTrue(exists(LiveTvKeys.BAR))
    }

    @Test @Config(qualifiers = PHONE)
    fun everyControlPhone() = checkControls()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun everyControlPhoneLargeFont() = checkControls()

    @Test @Config(qualifiers = TABLET)
    fun everyControlTablet() = checkControls()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun everyControlTabletLargeFont() = checkControls()

    /** The head: the kind, the state, the title, the episode, the facts without an age rating (E-M10), the notes and the information. */
    @Test @Config(qualifiers = PHONE)
    fun theHeadShowsWhatTheServerSays() {
        show(ended())
        assertTrue(hasWords(s(R.string.liveTv_recordings_detail_media_show)))
        assertTrue(hasWords(s(R.string.liveTv_recordings_state_completed)))
        assertTrue(hasWords("Tatort"))
        assertTrue(hasWords("E03"))
        assertTrue(hasWords(s(R.string.liveTv_recordings_detail_quality)))
        assertFalse("no age rating (E-M10)", hasWords("16"))
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.INFO))
        assertTrue(hasWords(s(R.string.liveTv_recordings_detail_info)))
        assertTrue(hasWords("Marco"))
    }

    /** Play, the series, the correction, Back and the bar ask their page; «Löschen» only after the question. */
    @Test @Config(qualifiers = PHONE)
    fun theControlsAskTheirPage() {
        show(ended())
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.PLAY)).performClick()
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.SERIES)).performClick()
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.MATCH)).performClick()
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.DELETE)).performClick()
        assertFalse("not deleted before the question", "delete" in asked)
        compose.onNode(hasText(s(R.string.liveTv_recordings_delete_confirm)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        compose.onNode(androidx.compose.ui.test.hasAnyAncestor(hasTestTag(LiveTvKeys.BAR)) and (hasContentDescription(s(R.string.liveTv_title)) or hasText(s(R.string.liveTv_title))) and hasClickAction()).performClick()
        assertEquals(listOf("play:false", "series", "match", "delete", "back", "bar:Channels"), asked)
    }

    /** Without `canEdit` no change, the sentence of 9.2 instead; without the player no «Abspielen». */
    @Test @Config(qualifiers = PHONE)
    fun withoutTheRightNothingChanges() {
        show(ended(canEdit = false), withLinks = links.copy(play = null))
        assertFalse(exists(RecordingDetailKeys.MATCH))
        assertFalse(exists(RecordingDetailKeys.DELETE))
        assertFalse(exists(RecordingDetailKeys.PLAY))
        assertTrue(hasWords(s(R.string.liveTv_recordings_detail_notYours)))
    }

    /** A running one ends after the question; a planned one goes at once; the reason of a failed one shows. */
    @Test @Config(qualifiers = PHONE)
    fun runningPlannedAndFailed() {
        show(liveRecording(2, LiveRecordingState.LiveRecordingStateRecording))
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.STOP)).performClick()
        assertFalse("stop" in asked)
        compose.onNode(hasText(s(R.string.liveTv_recordings_stop_confirm)) and hasClickAction()).performClick()
        assertEquals(listOf("stop"), asked)
        show(liveRecording(3, LiveRecordingState.LiveRecordingStatePlanned))
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.STOP)).performClick()
        assertEquals(listOf("stop", "stop"), asked)
        show(liveRecording(4, LiveRecordingState.LiveRecordingStateFailed).copy(reason = LiveRecordingReason.LiveRecordingReasonSourceFailed))
        assertTrue(hasWords(s(R.string.liveTv_recordings_state_failed)))
        assertFalse(exists(RecordingDetailKeys.PLAY))
    }

    /** 404 is «not there» (rule 12); the bar and Back stay. */
    @Test @Config(qualifiers = PHONE)
    fun aMissingRecordingIsNotThere() {
        show(null, failed = LoadError.NotFound)
        assertTrue(hasWords(s(R.string.liveTv_recordings_detail_notFound)))
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        assertEquals(listOf("back"), asked)
    }

    private val hit = LiveRecordingMatchHit(media = LiveRecordingMatchHit.Media.LiveRecordingHitShow, tmdbId = 42, title = "Tatort", year = 1970)

    private var match by mutableStateOf(RecordingMatchUiState())

    private val matchEvents = object : MatchEvents {
        override fun onQuery(text: String) { asked += "query:$text" }
        override fun onSearch() { asked += "search" }
        override fun onChoose(choice: MatchChoice) { asked += "choose:${if (choice is MatchChoice.Hit) choice.hit.tmdbId else "keep"}" }
        override fun onSave() { asked += "save" }
        override fun onClose() { asked += "close" }
    }

    private fun showMatch(state: RecordingMatchUiState) {
        match = state
        if (!content) {
            content = true
            compose.setContent { SlouchcatTheme { MatchSheet(match, what = "Tatort", assigned = "Tatort · 1970 · Serie", episode = true, removes = true, events = matchEvents) } }
        }
        compose.waitForIdle()
    }

    private fun checkMatch() {
        showMatch(RecordingMatchUiState(query = "Tatort", hits = Loadable.Ready(listOf(hit)), choice = MatchChoice.Keep))
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
    }

    @Test @Config(qualifiers = PHONE)
    fun theCorrectionPhone() = checkMatch()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theCorrectionPhoneLargeFont() = checkMatch()

    @Test @Config(qualifiers = TABLET)
    fun theCorrectionTablet() = checkMatch()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun theCorrectionTabletLargeFont() = checkMatch()

    /** The field, the search, the hits and «Programmdaten behalten» ask the page; «Speichern» only with a choice; the scope of an episode (E-M6). */
    @Test @Config(qualifiers = PHONE)
    fun theCorrectionAsksItsPage() {
        showMatch(RecordingMatchUiState(query = "Tatort", hits = Loadable.Ready(listOf(hit))))
        assertTrue(hasWords(s(R.string.liveTv_recordings_match_scopeEpisode)))
        assertTrue(hasWords(s(R.string.liveTv_recordings_match_required)))
        compose.onNodeWithTag(MatchSheetKeys.QUERY).performTextReplacement("Polizeiruf")
        compose.onNode(hasContentDescription(s(R.string.liveTv_recordings_match_search)) and hasClickAction()).performClick()
        compose.reveal(compose.onNodeWithTag(MatchSheetKeys.hit(42))).performClick()
        compose.reveal(compose.onNodeWithTag(MatchSheetKeys.KEEP)).performClick()
        compose.reveal(compose.onNodeWithTag(MatchSheetKeys.SAVE)).performClick()
        assertEquals(listOf("query:Polizeiruf", "search", "choose:42", "choose:keep"), asked)
        showMatch(RecordingMatchUiState(query = "Tatort", hits = Loadable.Empty, choice = MatchChoice.Keep))
        assertTrue(hasWords(s(R.string.liveTv_recordings_match_none, "Tatort")))
        compose.reveal(compose.onNodeWithTag(MatchSheetKeys.SAVE)).performClick()
        assertEquals("save", asked.last())
    }

    /** W-3 of the review of 7b: a failed search names its code; a search needs 2 characters (the contract). */
    @Test @Config(qualifiers = PHONE)
    fun theCorrectionNamesTheSearchErrorAndNeedsTwoCharacters() {
        showMatch(RecordingMatchUiState(query = "Tatort", hits = Loadable.Failed(LoadError.Failed), searchCode = "tmdb_unreachable"))
        assertTrue(hasWords(s(R.string.errors_code_tmdb_unreachable)))
        assertFalse(hasWords(s(R.string.errors_code_unknown)))
        showMatch(RecordingMatchUiState(query = "T"))
        compose.onNode(hasContentDescription(s(R.string.liveTv_recordings_match_search)) and hasClickAction()).assertIsNotEnabled()
        compose.onNodeWithTag(MatchSheetKeys.QUERY).performImeAction()
        assertFalse("no search below 2 characters", asked.contains("search"))
    }
}
