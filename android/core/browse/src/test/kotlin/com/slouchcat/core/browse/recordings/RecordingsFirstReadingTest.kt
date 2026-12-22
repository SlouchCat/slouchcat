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

/**
 * H-2 of the review of package 7 step B: the number of the reading is declared before `init`, so
 * the first reading the view model starts on its own counts (no reset by a later initialiser).
 */
@OptIn(ExperimentalCoroutinesApi::class)
class RecordingsFirstReadingTest {
    private val dispatcher = StandardTestDispatcher()
    private val key = "0123456789abcdef0123456789abcdef"

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    @Test
    fun theAreaShowsItsFirstReadingWithoutAnotherCall() = runTest(dispatcher) {
        val repository = FakeRecordings(views = mutableMapOf(LiveRecordingView.LiveRecordingViewLibrary to mutableListOf(liveRecording(1))))
        val s = session(backgroundScope)
        settle()
        val vm = RecordingsViewModel(s, repository)
        settle()
        assertTrue(vm.state.value.storage is Loadable.Ready)
        assertEquals(1, vm.state.value.library.total)
    }

    @Test
    fun theSeriesShowsItsFirstReadingWithoutAnotherCall() = runTest(dispatcher) {
        val running = liveRecording(2, LiveRecordingState.LiveRecordingStateRecording, seriesKey = key)
        val repository = FakeRecordings(views = mutableMapOf(LiveRecordingView.LiveRecordingViewLibrary to mutableListOf(), LiveRecordingView.LiveRecordingViewRunning to mutableListOf(running)))
        val s = session(backgroundScope)
        settle()
        val vm = RecordingSeriesViewModel(s, repository, key)
        settle()
        assertTrue(vm.state.value.runningRead)
        assertEquals(listOf("rec-2"), vm.state.value.running.map { it.id })
    }
}
