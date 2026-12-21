package com.slouchcat.core.browse.recordings

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** The findings of the review of package 7 step A in the shared view models (W-3, hints 11 to 13). */
@OptIn(ExperimentalCoroutinesApi::class)
class RecordingsReviewTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    /** W-3: the codes a correction or an order can meet have their texts. */
    @Test
    fun theCodesOfTheCorrectionHaveTheirTexts() {
        assertEquals(R.string.errors_code_too_many_attempts, recordingErrorRes("too_many_attempts"))
        assertEquals(R.string.errors_code_provider_not_configured, recordingErrorRes("provider_not_configured"))
        assertEquals(R.string.errors_code_tmdb_key_invalid, recordingErrorRes("tmdb_key_invalid"))
        assertEquals(R.string.errors_code_tmdb_unreachable, recordingErrorRes("tmdb_unreachable"))
    }

    /** Hint 11: a state or kind a newer server sends has no text of another state. */
    @Test
    fun anUnknownStateOrKindIsNotNamedAsAnother() {
        assertNull(recordingStateRes(LiveRecordingState.UNKNOWN_DEFAULT_OPEN_API))
        assertNull(recordingKindRes(LiveRecordingKind.UNKNOWN_DEFAULT_OPEN_API))
    }

    /** Hint 12: a page of «Läuft gerade» that failed does not make the series «not there». */
    @Test
    fun aFailedRunningPageIsNoMissingSeries() = runTest(dispatcher) {
        val key = "0123456789abcdef0123456789abcdef"
        val repository = FakeRecordings(views = mutableMapOf(LiveRecordingView.LiveRecordingViewLibrary to mutableListOf())).apply {
            failingViews += LiveRecordingView.LiveRecordingViewRunning
        }
        val s = session(backgroundScope)
        settle()
        val vm = RecordingSeriesViewModel(s, repository, key)
        settle()
        assertEquals(Loadable.Empty, vm.state.value.episodes.items)
        assertFalse(vm.state.value.missing)

        repository.failingViews.clear()
        repository.views[LiveRecordingView.LiveRecordingViewRunning] = mutableListOf(liveRecording(3, LiveRecordingState.LiveRecordingStateRecording, seriesKey = key))
        vm.onResume()
        settle()
        assertEquals(listOf("rec-3"), vm.state.value.shown.map { it.id })
    }

    /** Hint 13: an earlier reading that answers late does not overwrite a newer one. */
    @Test
    fun aLateOlderReadingDoesNotOverwriteANewerOne() = runTest(dispatcher) {
        val repository = FakeRecordings()
        val s = session(backgroundScope)
        settle()
        val vm = RecordingsViewModel(s, repository)
        settle()
        assertTrue(vm.state.value.available)
        // The first reading answers after 1 s with the folder gone, the second at once with it there.
        repository.storageQueue.addLast(1_000L to ApiResult.Ok(recordingStorage(LiveRecordingFolderState.LiveRecordingFolderStateUnset)))
        repository.storageQueue.addLast(0L to ApiResult.Ok(recordingStorage()))
        vm.onResume()
        vm.onResume()
        settle()
        assertTrue(vm.state.value.available)
    }
}
