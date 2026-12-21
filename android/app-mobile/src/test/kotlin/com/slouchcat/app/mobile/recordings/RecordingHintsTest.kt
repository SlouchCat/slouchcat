package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.layout.Column
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.app.mobile.livetv.s
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingSeriesUiState
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingRule
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** Hints of the design review of 7b on the pages of the recordings: H4, H5, H6, H7, H11. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = PHONE)
class RecordingHintsTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = object : RecordingEvents {
        override fun onStop(recording: LiveRecording) = Unit
        override fun onDeleteRule(rule: LiveRecordingRule) = Unit
    }

    private fun bounds(tag: String) = compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

    /** H4: the state of a rule stands in the same place with and without «Löschen», and the rule says what it records. */
    @Test
    fun theStateOfARuleDoesNotJump() {
        val mine = recordingRule("r1", canEdit = true)
        val other = recordingRule("r2", canEdit = false)
        compose.setContent {
            SlouchcatTheme {
                Column {
                    RuleRow(mine, images = null, events = events, onDelete = {})
                    RuleRow(other, images = null, events = events, onDelete = {})
                }
            }
        }
        compose.waitForIdle()
        assertEquals(bounds(RecordingKeys.ruleState("r1")).left, bounds(RecordingKeys.ruleState("r2")).left, 0.5f)
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_choice_ruleHelp, "SRF 1")), useUnmergedTree = true).fetchSemanticsNodes().size == 2)
    }

    /** H5: the length in the facts of the details as «60 Min.», like everywhere else of the recordings. */
    @Test
    fun theLengthOfTheDetailsInMinutes() {
        compose.setContent { SlouchcatTheme { RecordingHead(liveRecording(1), series = null, centered = false) } }
        compose.waitForIdle()
        val minutes = androidx.test.core.app.ApplicationProvider.getApplicationContext<android.content.Context>().resources.getQuantityString(R.plurals.liveTv_recordings_dialog_minutes, 60, "60")
        assertTrue(compose.onAllNodes(hasText(minutes, substring = true), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
    }

    /** H6 and H11: a failed one has the warning sign in the details too; «Aufnahme beenden» is a danger. */
    @Test
    fun theStateSignAndTheStopButton() {
        assertEquals(SlouchcatIcon.Alert, detailStateIcon(LiveRecordingState.LiveRecordingStateFailed))
        assertEquals(SlouchcatIcon.Record, detailStateIcon(LiveRecordingState.LiveRecordingStateRecording))
        assertEquals(ButtonKind.Danger, DETAIL_STOP_KIND)
    }

    /** H7: the fallback card of an episode names the episode, not the series again. */
    @Test
    fun theFallbackOfAnEpisodeNamesTheEpisode() {
        val episode = liveRecording(1, seriesKey = "tatort").copy(
            metadata = LiveRecordingMetadata(match = LiveRecordingMetadata.Match.LiveRecordingMatchAuto, media = LiveRecordingMetadata.Media.LiveRecordingMediaShow, title = "Tatort", season = 1, episode = 3, episodeTitle = "Fall 3"),
        )
        val state = RecordingSeriesUiState(episodes = Paged(Loadable.Ready(listOf(episode)), total = 1), rulesRead = true, runningRead = true)
        val links = RecordingSeriesLinks(back = {}, bar = {}, open = {}, play = { _, _ -> })
        val seriesEvents = object : RecordingSeriesEvents {
            override fun onRetry() = Unit
            override fun onMore() = Unit
            override fun onStop(recording: LiveRecording) = Unit
            override fun onDelete(recording: LiveRecording) = Unit
            override fun onMatch(recording: LiveRecording) = Unit
        }
        compose.setContent { SlouchcatTheme { RecordingSeriesScreen(state, images = null, links, seriesEvents) } }
        compose.waitForIdle()
        val titles = compose.onAllNodes(androidx.compose.ui.test.SemanticsMatcher.keyIsDefined(FallbackTitle), useUnmergedTree = true).fetchSemanticsNodes().map { it.config[FallbackTitle] }
        assertTrue(titles.toString(), titles.isNotEmpty() && titles.none { it == "Tatort" } && titles.all { it.contains("Fall 3") })
    }

    /** N-7 of the review of 7b: the sentences of a note are joined by the format of the language. */
    @Test
    fun theSentencesOfANoteUseTheFormat() {
        val recording = liveRecording(1, state = LiveRecordingState.LiveRecordingStateFailed).copy(
            reason = com.slouchcat.core.api.generated.models.LiveRecordingReason.LiveRecordingReasonNoRight,
            fileMissing = true,
        )
        var note: String? = null
        compose.setContent { SlouchcatTheme { note = recordingNote(recording) } }
        compose.waitForIdle()
        assertEquals(s(R.string.format_sentences, s(R.string.liveTv_recordings_reason_no_right), s(R.string.liveTv_recordings_hint_fileMissing)), note)
    }
}
