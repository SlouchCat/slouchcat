package com.slouchcat.app.mobile.player

import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.testing.liveRecording
import org.junit.Assert.assertEquals
import org.junit.Test

/** M-2 of the review of 7b: «aufgezeichnet bis» counts from when the recording began, not from its window. */
class RecordedUntilTest {
    private val running = liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)

    @Test
    fun aLateStartCountsFromTheStart() {
        // The source answered three minutes after the window opened: ten minutes on disk end 13 minutes after it.
        val late = running.copy(startedAt = running.windowStart.plusMinutes(3))
        assertEquals(running.windowStart.plusMinutes(13), recordedUntil(late, durationMs = 600_000, availableMs = null))
    }

    @Test
    fun withoutAStartTheWindowCounts() {
        assertEquals(running.windowStart.plusMinutes(10), recordedUntil(running.copy(startedAt = null), durationMs = 600_000, availableMs = null))
    }

    @Test
    fun theLongerOfPlayerAndServer() {
        val started = running.copy(startedAt = running.windowStart)
        assertEquals(running.windowStart.plusMinutes(12), recordedUntil(started, durationMs = 600_000, availableMs = 720_000))
        assertEquals(running.windowStart.plusMinutes(10), recordedUntil(started, durationMs = 600_000, availableMs = 300_000))
    }
}
