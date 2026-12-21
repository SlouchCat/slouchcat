package com.slouchcat.core.browse.recordings

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingList
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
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

/** The remnants of the second review of package 7 step A in the shared view models (N-7, hint 13, the limit of ten pages). */
@OptIn(ExperimentalCoroutinesApi::class)
class RecordingsRemnantsTest {
    private val dispatcher = StandardTestDispatcher()
    private val key = "0123456789abcdef0123456789abcdef"

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    /** N-7: an earlier reading of the series that answers late does not overwrite a newer one. */
    @Test
    fun aLateOlderReadingOfTheSeriesDoesNotOverwriteANewerOne() = runTest(dispatcher) {
        val repository = FakeRecordings(views = mutableMapOf(LiveRecordingView.LiveRecordingViewLibrary to mutableListOf()))
        val s = session(backgroundScope)
        settle()
        val vm = RecordingSeriesViewModel(s, repository, key)
        settle()
        val old = liveRecording(1, LiveRecordingState.LiveRecordingStateRecording, seriesKey = key)
        val new = liveRecording(2, LiveRecordingState.LiveRecordingStateRecording, seriesKey = key)
        // The first reading answers after 1 s with the old episode, the second at once with the new one.
        repository.listQueue.addLast(Triple(LiveRecordingView.LiveRecordingViewRunning, 1_000L, ApiResult.Ok(LiveRecordingList(listOf(old), 1, null))))
        repository.listQueue.addLast(Triple(LiveRecordingView.LiveRecordingViewRunning, 0L, ApiResult.Ok(LiveRecordingList(listOf(new), 1, null))))
        vm.onResume()
        vm.onResume()
        settle()
        assertEquals(listOf("rec-2"), vm.state.value.running.map { it.id })
    }

    /** Gap: more than ten pages of «Läuft gerade» count as read with the episodes of the first ten. */
    @Test
    fun theRunningListStopsAfterTenPages() = runTest(dispatcher) {
        val running = (1..12).map { liveRecording(it, LiveRecordingState.LiveRecordingStateRecording, seriesKey = key) }.toMutableList()
        val repository = FakeRecordings(
            views = mutableMapOf(LiveRecordingView.LiveRecordingViewLibrary to mutableListOf(), LiveRecordingView.LiveRecordingViewRunning to running),
            pageSize = 1,
        )
        val s = session(backgroundScope)
        settle()
        val vm = RecordingSeriesViewModel(s, repository, key)
        settle()
        assertTrue(vm.state.value.runningRead)
        assertEquals(10, vm.state.value.running.size)
        assertEquals(10, repository.calls.count { it.startsWith("list running") })
    }

    /** Hint 13: a search of one character is not dropped silently; the page learns it is too short. */
    @Test
    fun aTooShortSearchIsAStateOfThePage() = runTest(dispatcher) {
        val repository = FakeRecordings()
        val s = session(backgroundScope)
        settle()
        val vm = RecordingsViewModel(s, repository)
        settle()
        vm.onText("a")
        vm.onSubmit()
        settle()
        assertTrue(vm.state.value.tooShort)
        assertNull(vm.state.value.query)
        vm.onText("ab")
        settle()
        assertFalse("typing again clears it", vm.state.value.tooShort)
        vm.onSubmit()
        settle()
        assertEquals("ab", vm.state.value.query)
        assertFalse(vm.state.value.tooShort)
    }

    /** Hint 13: the field takes at most 100 characters (the server's rule), nothing is cut later. */
    @Test
    fun theSearchFieldTakesAtMostAHundredCharacters() = runTest(dispatcher) {
        val repository = FakeRecordings()
        val s = session(backgroundScope)
        settle()
        val vm = RecordingsViewModel(s, repository)
        settle()
        vm.onText("x".repeat(150))
        settle()
        assertEquals(100, vm.state.value.text.length)
        vm.onSubmit()
        settle()
        assertEquals("x".repeat(100), vm.state.value.query)
    }
}
