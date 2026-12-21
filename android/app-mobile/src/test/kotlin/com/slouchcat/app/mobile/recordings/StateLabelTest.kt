package com.slouchcat.app.mobile.recordings

import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.text.TextLayoutResult
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.app.mobile.livetv.s
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingSeriesUiState
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** B2 of the design review of 7b: the state words of the episodes are never cut, at 412 dp with 100 % and 200 % font. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class StateLabelTest {
    @get:Rule
    val compose = createComposeRule()

    private fun episode(n: Int, state: LiveRecordingState) = liveRecording(n, state, seriesKey = "tatort").copy(
        metadata = LiveRecordingMetadata(match = LiveRecordingMetadata.Match.LiveRecordingMatchAuto, media = LiveRecordingMetadata.Media.LiveRecordingMediaShow, title = "Tatort", season = 1, episode = n, episodeTitle = "Ein ziemlich langer Folgentitel $n"),
    )

    private val events = object : RecordingSeriesEvents {
        override fun onRetry() = Unit
        override fun onMore() = Unit
        override fun onStop(recording: LiveRecording) = Unit
        override fun onDelete(recording: LiveRecording) = Unit
        override fun onMatch(recording: LiveRecording) = Unit
    }

    private fun check() {
        val state = RecordingSeriesUiState(
            episodes = Paged(Loadable.Ready(listOf(episode(1, LiveRecordingState.LiveRecordingStateCompleted), episode(2, LiveRecordingState.LiveRecordingStateFailed))), total = 2),
            running = listOf(episode(3, LiveRecordingState.LiveRecordingStateRecording)),
            rulesRead = true,
            runningRead = true,
        )
        compose.setContent { SlouchcatTheme { RecordingSeriesScreen(state, images = null, RecordingSeriesLinks(back = {}, bar = {}), events) } }
        compose.waitForIdle()
        listOf(R.string.liveTv_recordings_state_recording, R.string.liveTv_recordings_state_completed).forEach { word ->
            val node = compose.onAllNodes(hasText(s(word)), useUnmergedTree = true).onFirst()
            compose.reveal(node)
            val layouts = mutableListOf<TextLayoutResult>()
            node.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layouts)
            assertTrue(s(word), layouts.isNotEmpty())
            // Robolectric measures text roughly one pixel a letter, so the cut itself is not measurable here; what is:
            // the word may take two lines and has the whole width of the line (beside the still it had about a third).
            val l = layouts.first()
            val root = compose.onRoot().fetchSemanticsNode().size.width
            assertTrue("«${s(word)}» may not wrap", l.layoutInput.maxLines >= 2)
            assertTrue("«${s(word)}» has ${l.layoutInput.constraints.maxWidth} of $root px", l.layoutInput.constraints.maxWidth >= root * 0.6f)
        }
    }

    @Test @Config(qualifiers = PHONE)
    fun theWordsAreWholeAt100() = check()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theWordsAreWholeAt200() = check()
}
