package com.slouchcat.app.mobile.livetv

import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.design.BadgeTone
import com.slouchcat.core.design.SlouchcatIcon
import org.junit.Assert.assertEquals
import org.junit.Test

/** Hints of the design review of 7b on «Fernsehen»: H1 (the tone of «Zuletzt gesehen»), H2 (the sign of the button of a line). */
class LiveTvHintsTest {
    private fun mark(state: LiveRecordingMark.State, canEdit: Boolean?) = LiveRecordingMark("m", state, canEdit)

    @Test
    fun lastWatchedIsNeutral() = assertEquals(BadgeTone.Neutral, LAST_WATCHED_TONE)

    @Test
    fun theButtonOfALineShowsTheCrossWhereItEnds() {
        assertEquals(SlouchcatIcon.Record, rowButtonIcon(null))
        assertEquals(SlouchcatIcon.Close, rowButtonIcon(mark(LiveRecordingMark.State.LiveRecordingMarkStateRecording, true)))
        assertEquals(SlouchcatIcon.Close, rowButtonIcon(mark(LiveRecordingMark.State.LiveRecordingMarkStateWaiting, true)))
        assertEquals(SlouchcatIcon.Record, rowButtonIcon(mark(LiveRecordingMark.State.LiveRecordingMarkStateRecording, false)))
    }
}
