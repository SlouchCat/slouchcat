package com.slouchcat.app.mobile.recordings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import com.slouchcat.app.mobile.livetv.LiveTvKeys
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.app.mobile.livetv.TABLET
import com.slouchcat.app.mobile.livetv.s
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingSeriesUiState
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingRule
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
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
 * A recorded series on the phone (concept 32, 14.4, 14.8, E-M6; rule 8): the head without «Löschen»
 * and «Zuordnung korrigieren», «Abspielen: E01», the rule, the seasons with their episodes; «…» of
 * an episode opens its sheet with play, correct and delete (after a question) only for this episode,
 * a running one «Aufnahme beenden» after a question; «not there» once every list is read; every
 * control labelled and at least 48 dp at two widths and 200 % font; Back leaves.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingSeriesScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val asked = mutableListOf<String>()

    private fun episode(n: Int, number: Int, state: LiveRecordingState = LiveRecordingState.LiveRecordingStateCompleted, canEdit: Boolean = true) =
        liveRecording(n, state, canEdit = canEdit, seriesKey = "tatort").copy(
            metadata = LiveRecordingMetadata(match = LiveRecordingMetadata.Match.LiveRecordingMatchAuto, media = LiveRecordingMetadata.Media.LiveRecordingMediaShow, title = "Tatort", season = 1, episode = number, episodeTitle = "Fall $number"),
        )

    private fun full() = RecordingSeriesUiState(
        episodes = Paged(Loadable.Ready(listOf(episode(1, 1), episode(2, 2, canEdit = false))), total = 2),
        running = listOf(episode(3, 3, LiveRecordingState.LiveRecordingStateRecording)),
        rule = recordingRule("r1", seriesKey = "tatort"),
        rulesRead = true,
        runningRead = true,
    )

    private val links = RecordingSeriesLinks(
        back = { asked += "back" },
        bar = { target -> asked += "bar:$target" },
        open = { recording -> asked += "open:${recording.id}" },
        play = { recording, fromStart -> asked += "play:${recording.id}:$fromStart" },
    )

    private val events = object : RecordingSeriesEvents {
        override fun onRetry() { asked += "retry" }
        override fun onMore() { asked += "more" }
        override fun onStop(recording: LiveRecording) { asked += "stop:${recording.id}" }
        override fun onDelete(recording: LiveRecording) { asked += "delete:${recording.id}" }
        override fun onMatch(recording: LiveRecording) { asked += "match:${recording.id}" }
    }

    private var shown by mutableStateOf(RecordingSeriesUiState())
    private var content = false

    private fun show(state: RecordingSeriesUiState) {
        shown = state
        if (!content) {
            content = true
            compose.setContent { SlouchcatTheme { RecordingSeriesScreen(shown, images = null, links, events) } }
        }
        compose.waitForIdle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun hasWords(text: String) = compose.onAllNodes(hasText(text, substring = true), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun checkControls() {
        show(full())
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

    /** The head, the season and the episodes in their order; no «Löschen» in the head (E-M6). */
    @Test @Config(qualifiers = PHONE)
    fun theSeriesShowsItsEpisodes() {
        show(full())
        assertTrue(hasWords(s(R.string.liveTv_recordings_series_season, "1")))
        assertTrue(hasWords(s(R.string.liveTv_recordings_series_episode, "01", "Fall 1")))
        assertTrue(hasWords(s(R.string.liveTv_recordings_series_rule, "SRF 1")))
        assertFalse(exists(RecordingDetailKeys.DELETE))
        compose.reveal(compose.onNodeWithTag(RecordingSeriesKeys.PLAY)).performClick()
        compose.reveal(compose.onNodeWithTag(RecordingSeriesKeys.episode("rec-2"))).performClick()
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        assertEquals(listOf("play:rec-3:true", "open:rec-2", "back"), asked)
    }

    /** «…» of an episode: correct and delete only for it, delete after the question; a running one ends after the question. */
    @Test @Config(qualifiers = PHONE)
    fun theSheetOfAnEpisodeActsOnItAlone() {
        show(full())
        compose.reveal(compose.onNodeWithTag(RecordingSeriesKeys.menu("rec-1"))).performClick()
        assertTrue(hasWords(s(R.string.liveTv_recordings_episodeMenu_scope)))
        compose.onNodeWithTag(RecordingSeriesKeys.SHEET_DELETE).performClick()
        assertFalse(asked.any { it.startsWith("delete") })
        compose.onNode(hasText(s(R.string.liveTv_recordings_delete_confirm)) and hasClickAction()).performClick()
        compose.reveal(compose.onNodeWithTag(RecordingSeriesKeys.menu("rec-1"))).performClick()
        compose.onNodeWithTag(RecordingSeriesKeys.SHEET_MATCH).performClick()
        compose.reveal(compose.onNodeWithTag(RecordingSeriesKeys.menu("rec-3"))).performClick()
        assertFalse(exists(RecordingSeriesKeys.SHEET_DELETE))
        compose.onNodeWithTag(RecordingSeriesKeys.SHEET_STOP).performClick()
        compose.onNode(hasText(s(R.string.liveTv_recordings_stop_confirm)) and hasClickAction()).performClick()
        assertEquals(listOf("delete:rec-1", "match:rec-1", "stop:rec-3"), asked)
    }

    /** An episode of another profile has play but no change in its sheet. */
    @Test @Config(qualifiers = PHONE)
    fun anotherProfilesEpisodeOnlyPlays() {
        show(full())
        compose.reveal(compose.onNodeWithTag(RecordingSeriesKeys.menu("rec-2"))).performClick()
        assertTrue(exists(RecordingSeriesKeys.SHEET_PLAY))
        assertFalse(exists(RecordingSeriesKeys.SHEET_MATCH))
        assertFalse(exists(RecordingSeriesKeys.SHEET_DELETE))
    }

    /** Nothing of the series is there for the profile: «not there» (rule 12). */
    @Test @Config(qualifiers = PHONE)
    fun aMissingSeriesIsNotThere() {
        show(RecordingSeriesUiState(episodes = Paged(Loadable.Failed(LoadError.NotFound)), rulesRead = true, runningRead = true))
        assertTrue(hasWords(s(R.string.liveTv_recordings_series_notFound)))
    }
}
