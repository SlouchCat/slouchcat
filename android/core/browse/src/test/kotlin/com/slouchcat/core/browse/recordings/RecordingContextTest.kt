package com.slouchcat.core.browse.recordings

import com.slouchcat.core.api.generated.models.LiveRecordingReason
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.notifications.RecordingLookup
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Test

/** N-7 of the code review of 7c: what an entry of the inbox says of its recording, once for both apps (web `entryContext`). */
class RecordingContextTest {
    @Test
    fun beforeTheAnswerAndWhenGoneTheFixedWords() {
        assertEquals(RecordingContext.Alone, recordingContext(null))
        assertEquals(RecordingContext.Gone, recordingContext(RecordingLookup.Gone))
    }

    @Test
    fun anIncompleteRecordingSaysWhyAndTheMinutesMissingRoundedUp() {
        val recording = liveRecording(2, LiveRecordingState.LiveRecordingStateIncomplete).copy(reason = LiveRecordingReason.LiveRecordingReasonGap, missingSeconds = 541)
        assertEquals(RecordingContext.Known("SRF 1", "SRF 1", R.string.liveTv_recordings_reason_gap, 10), recordingContext(RecordingLookup.Found(recording)))
    }

    @Test
    fun aFailedRecordingSaysWhyButNoMinutes() {
        val recording = liveRecording(3, LiveRecordingState.LiveRecordingStateFailed).copy(reason = LiveRecordingReason.LiveRecordingReasonSourceFailed, missingSeconds = 600)
        assertEquals(RecordingContext.Known("SRF 1", "SRF 1", R.string.liveTv_recordings_reason_source_failed, 0), recordingContext(RecordingLookup.Found(recording)))
    }

    @Test
    fun aCompletedRecordingSaysNoReason() {
        val recording = liveRecording(4).copy(reason = LiveRecordingReason.LiveRecordingReasonGap)
        assertEquals(RecordingContext.Known("SRF 1", "SRF 1", null, 0), recordingContext(RecordingLookup.Found(recording)))
    }
}
