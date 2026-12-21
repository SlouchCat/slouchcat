package com.slouchcat.app.tv.recordings

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvTheme
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * B-2 of the second review of 7c: «Erneut versuchen» of a block of the area. The state of the
 * recordings may reach the page a frame after the choice, so the old failure is still shown then;
 * the answer counts only once the block was seen loading (or its state changed), and the focus goes
 * to the first entry, not lost with the button.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class RecordingsAreaRetryTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)

    private val failed = RecordingsUiState(
        storage = Loadable.Ready(recordingStorage()),
        running = Paged(Loadable.Ready(listOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording))), total = 1),
        upcoming = Paged(Loadable.Failed(LoadError.Failed)),
        library = Paged(Loadable.Empty),
        rules = Loadable.Empty,
    )
    private var state by mutableStateOf(failed)
    private val retried = mutableListOf<RecordingsTab>()

    private fun focused(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().any { it.config.getOrElse(SemanticsProperties.Focused) { false } }

    @Test
    fun aStaleFailureRightAfterTheChoiceDoesNotEndTheWait() {
        compose.setContent {
            TvTheme {
                // The choice changes nothing at once: the new state comes later, as from the view model.
                val recordings = TvRecordings(state, images = null, show = { _, _ -> }, stop = { _, _ -> }, retry = {}, retryRow = { retried += it })
                val focus = rememberFocusMemory()
                RecordingsArea(recordings, focus, onAll = null)
                // As on the page: the memory moves the focus.
                focus.StartFocus(RecordingsAreaFocus.retry("upcoming"))
            }
        }
        remote.settle()
        compose.onNode(hasTestTag(RecordingsAreaKeys.retry("upcoming"))).requestFocus()
        remote.settle()
        remote.ok()
        assertEquals(listOf(RecordingsTab.Upcoming), retried)
        // The stale failure for a frame, then the reading, then the answer.
        remote.settle()
        state = failed.copy(upcoming = Paged())
        remote.settle()
        state = failed.copy(upcoming = Paged(Loadable.Ready(listOf(liveRecording(2, LiveRecordingState.LiveRecordingStatePlanned))), total = 1))
        remote.settle()
        assertTrue(remote.focusedLabel(), focused(RecordingTileKeys.line("rec-2")))
    }
}
