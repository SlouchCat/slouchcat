package com.slouchcat.core.browse.recordings

import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.media.Loadable
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** H-9 of the review of 7c: «Erneut versuchen» of one list reads only that list again. */
@OptIn(ExperimentalCoroutinesApi::class)
class RecordingsRowRetryTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    @Test
    fun theRetryOfOneListReadsOnlyThatList() = runTest(dispatcher) {
        val repository = FakeRecordings(
            views = mutableMapOf(
                LiveRecordingView.LiveRecordingViewRunning to mutableListOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)),
                LiveRecordingView.LiveRecordingViewLibrary to mutableListOf(liveRecording(2)),
            ),
        )
        repository.failingViews += LiveRecordingView.LiveRecordingViewRunning
        val s = session(backgroundScope)
        settle()
        val vm = RecordingsViewModel(s, repository)
        settle()
        assertTrue(vm.state.value.running.items is Loadable.Failed)
        repository.failingViews.clear()
        repository.calls.clear()
        vm.retry(RecordingsTab.Running)
        settle()
        assertEquals(listOf("rec-1"), vm.state.value.running.loaded.map { it.id })
        // Only the list of the row: no storage, no other list, no rules; the storage stays shown.
        assertEquals(repository.calls.toString(), listOf("list running"), repository.calls.map { it.substringBefore(" c=") })
        assertTrue(vm.state.value.storage is Loadable.Ready)
        assertEquals(listOf("rec-2"), vm.state.value.library.loaded.map { it.id })
    }
}
