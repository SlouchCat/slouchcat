package com.slouchcat.core.browse.recordings

import androidx.annotation.StringRes
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.notifications.RecordingLookup

/**
 * What an entry of the inbox about a TV recording says of it (web `entryContext`, concept 32, 15),
 * for both apps; each app puts it into its words (N-7 of the code review of 7c).
 */
sealed interface RecordingContext {
    /** Before the answer, or when the reading failed: the fixed words «Fernsehaufnahme». */
    data object Alone : RecordingContext

    /** 404: «nicht mehr da». */
    data object Gone : RecordingContext

    /**
     * «Titel · Sender», why it ended so ([reason], `null`: nothing to say) and the minutes missing
     * ([missingMinutes], 0: none).
     */
    data class Known(val title: String, val channel: String, @param:StringRes val reason: Int?, val missingMinutes: Int) : RecordingContext
}

/** The states after which an entry names the reason. */
private val ENDED_SO = setOf(LiveRecordingState.LiveRecordingStateIncomplete, LiveRecordingState.LiveRecordingStateFailed, LiveRecordingState.LiveRecordingStateCancelled)

/** The context of an entry from the recording as the server answers it now ([lookup]; `null` before the answer). */
fun recordingContext(lookup: RecordingLookup?): RecordingContext {
    val recording = when (lookup) {
        null -> return RecordingContext.Alone
        RecordingLookup.Gone -> return RecordingContext.Gone
        is RecordingLookup.Found -> lookup.recording
    }
    val reason = if (recording.state in ENDED_SO) recordingReasonRes(recording.reason) else null
    val missing = if (recording.state == LiveRecordingState.LiveRecordingStateIncomplete) ((recording.missingSeconds + SECONDS - 1) / SECONDS).toInt() else 0
    return RecordingContext.Known(recordingTitle(recording), recording.channelName, reason, missing)
}

private const val SECONDS = 60
