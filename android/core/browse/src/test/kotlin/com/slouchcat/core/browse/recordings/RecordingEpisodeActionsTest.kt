package com.slouchcat.core.browse.recordings

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.Progress
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.strings.R
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test
import java.math.BigDecimal
import java.time.OffsetDateTime

/** Package 7 step B4: what «Abspielen» does with a recording, and deleting one episode of a series (E-M6). */
@OptIn(ExperimentalCoroutinesApi::class)
class RecordingEpisodeActionsTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private fun progress(position: Long, completed: Boolean) =
        Progress(positionMs = position, durationMs = 3_600_000, percent = BigDecimal.ZERO, completed = completed, updatedAt = OffsetDateTime.parse("2026-12-21T20:00:00Z"))

    /** Web `recordingPlayTarget`: begun = «Fortsetzen» with «Von Beginn ansehen» beside it; running = from the start; seen = again from the start. */
    @Test
    fun thePlayTargetFollowsTheStateAndTheProgress() {
        assertEquals(RecordingPlayTarget(R.string.liveTv_recordings_play_play, fromStart = false, restart = false), recordingPlayTarget(liveRecording(1)))
        assertEquals(
            RecordingPlayTarget(R.string.liveTv_recordings_play_resume, fromStart = false, restart = true),
            recordingPlayTarget(liveRecording(1).copy(progress = progress(60_000, completed = false))),
        )
        assertEquals(
            RecordingPlayTarget(R.string.liveTv_recordings_play_play, fromStart = true, restart = false),
            recordingPlayTarget(liveRecording(1).copy(progress = progress(3_600_000, completed = true))),
        )
        assertEquals(
            RecordingPlayTarget(R.string.liveTv_recordings_play_fromStart, fromStart = true, restart = false),
            recordingPlayTarget(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)),
        )
        assertEquals(
            RecordingPlayTarget(R.string.liveTv_recordings_play_play, fromStart = false, restart = false),
            recordingPlayTarget(liveRecording(1, LiveRecordingState.LiveRecordingStateIncomplete)),
        )
        assertNull(recordingPlayTarget(liveRecording(1, LiveRecordingState.LiveRecordingStatePlanned)))
        assertNull(recordingPlayTarget(liveRecording(1, LiveRecordingState.LiveRecordingStateFailed)))
        assertNull(recordingPlayTarget(liveRecording(1, LiveRecordingState.LiveRecordingStateCancelled)))
        assertNull(recordingPlayTarget(liveRecording(1).copy(fileMissing = true)))
    }

    /** E-M6: one episode is deleted by its id; a refusal names its code. */
    @Test
    fun anEpisodeIsDeletedByItsId() = runTest(dispatcher) {
        val repository = FakeRecordings()
        val s = session(backgroundScope)
        settle()
        val vm = RecordingActionsViewModel(s, repository)
        val messages = mutableListOf<RecordingActionMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        vm.onDelete("rec-2")
        settle()
        repository.failures["delete"] = ApiResult.Failed(403, "recording_not_yours")
        vm.onDelete("rec-2")
        settle()
        assertEquals(listOf("delete rec-2", "delete rec-2"), repository.calls.filter { it.startsWith("delete") })
        assertEquals(listOf(RecordingActionMessage.Deleted, RecordingActionMessage.Failed("recording_not_yours")), messages)
    }
}
