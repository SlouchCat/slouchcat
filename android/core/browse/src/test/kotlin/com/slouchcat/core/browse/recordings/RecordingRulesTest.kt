package com.slouchcat.core.browse.recordings

import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingReason
import com.slouchcat.core.api.generated.models.LiveRecordingRuleMark
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingRule
import com.slouchcat.core.strings.R
import java.time.OffsetDateTime
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * The plain rules both apps share (H-11 of the review of 7c): the same answers as the phone app
 * gave before, and the guide marks like the web's `marksOf` (a waiting recording counts as planned,
 * H-5 of the review of 7c).
 */
class RecordingRulesTest {
    private val start = OffsetDateTime.parse("2026-12-21T20:15:00Z")
    private val end = start.plusMinutes(90)

    private fun mark(state: LiveRecordingMark.State) = LiveRecordingMark("rec-1", state, canEdit = true)

    @Test
    fun aChannelLineActsOnlyOnARecordingThatRunsOrWaits() {
        val brief = LiveProgrammeBrief("Krimi", start, end)
        assertNull(rowMark(null))
        assertNull(rowMark(brief))
        assertNull(rowMark(brief.copy(recording = mark(LiveRecordingMark.State.LiveRecordingMarkStatePlanned))))
        assertEquals("rec-1", rowMark(brief.copy(recording = mark(LiveRecordingMark.State.LiveRecordingMarkStateWaiting)))?.id)
        assertEquals("rec-1", rowMark(brief.copy(recording = mark(LiveRecordingMark.State.LiveRecordingMarkStateRecording)))?.id)
    }

    @Test
    fun theGuideMarksAreAtMostTwoAndAWaitingOneIsPlanned() {
        val programme = LiveProgramme(start, end, "Serie")
        assertEquals(emptyList<GuideMark>(), marksOf(null))
        assertEquals(emptyList<GuideMark>(), marksOf(programme))
        assertEquals(listOf(GuideMark.Planned), marksOf(programme.copy(recording = mark(LiveRecordingMark.State.LiveRecordingMarkStateWaiting))))
        assertEquals(listOf(GuideMark.Running, GuideMark.Series), marksOf(programme.copy(recording = mark(LiveRecordingMark.State.LiveRecordingMarkStateRecording), seriesRule = LiveRecordingRuleMark("r1", canEdit = true))))
    }

    @Test
    fun theWordsAfterAStopAndTheirLife() {
        assertEquals(R.string.liveTv_recordings_done_stopped, stopOutcome(running = true, rule = true, removed = true))
        assertEquals(R.string.liveTv_recordings_done_cancelledRule, stopOutcome(running = false, rule = true, removed = false))
        assertEquals(R.string.liveTv_recordings_done_removed, stopOutcome(running = false, rule = false, removed = true))
        assertEquals(R.string.liveTv_recordings_done_cancelled, stopOutcome(running = false, rule = false, removed = false))
        assertEquals(R.string.liveTv_recordings_done_stopped, stoppedText(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)))
        assertEquals(R.string.liveTv_recordings_done_removed, stoppedText(liveRecording(1, LiveRecordingState.LiveRecordingStatePlanned)))
        assertEquals(7, stopWordsAfter(RecordingActionMessage.Deleted, 7))
        assertNull(stopWordsAfter(RecordingActionMessage.Stopped, 7))
    }

    @Test
    fun theTitleTheRuleStateAndTheNotes() {
        val recording = liveRecording(1, LiveRecordingState.LiveRecordingStateFailed)
        assertEquals(recording.programme?.title ?: recording.channelName, recordingTitle(recording.copy(metadata = null)))
        val matched = recording.copy(metadata = LiveRecordingMetadata(match = LiveRecordingMetadata.Match.LiveRecordingMatchAuto, title = "Treffer"))
        assertEquals("Treffer", recordingTitle(matched))
        assertEquals(RuleState(R.string.liveTv_recordings_rule_state_active, R.string.liveTv_recordings_rule_hint_active, true), ruleState(recordingRule("r1")))
        assertEquals(R.string.liveTv_recordings_rule_state_resting, ruleState(recordingRule("r1").copy(resting = true)).word)
        // The reason first (only for an ended one), then the hints in their order.
        val noted = recording.copy(reason = LiveRecordingReason.LiveRecordingReasonWriteError, fileMissing = true, notRunHere = true)
        assertEquals(listOf(recordingReasonRes(LiveRecordingReason.LiveRecordingReasonWriteError), R.string.liveTv_recordings_hint_fileMissing, R.string.liveTv_recordings_hint_notRunHere), recordingNoteRes(noted))
        assertEquals(emptyList<Int>(), recordingNoteRes(liveRecording(2, LiveRecordingState.LiveRecordingStateRecording).copy(reason = LiveRecordingReason.LiveRecordingReasonWriteError)))
    }

    @Test
    fun theEpisodeFollowsTheMatchElseTheProgrammeData() {
        val programme = com.slouchcat.core.api.generated.models.LiveRecordingProgramme(AT, AT.plusHours(1), "Die Fluglinie", subtitle = "Zwischenlandung", season = 1, episode = 2)
        val plain = liveRecording(1).copy(programme = programme)
        assertEquals(1, recordingSeason(plain))
        assertEquals(2, recordingEpisode(plain))
        assertEquals("Zwischenlandung", recordingEpisodeTitle(plain))
        assertEquals(R.string.liveTv_recordings_detail_media_programme, recordingMediaRes(plain))
        val matched = plain.copy(metadata = LiveRecordingMetadata(LiveRecordingMetadata.Match.LiveRecordingMatchAuto, media = LiveRecordingMetadata.Media.LiveRecordingMediaShow, season = 3, episode = 4, episodeTitle = "Abflug"))
        assertEquals(3, recordingSeason(matched))
        assertEquals(4, recordingEpisode(matched))
        assertEquals("Abflug", recordingEpisodeTitle(matched))
        assertEquals(R.string.liveTv_recordings_detail_media_show, recordingMediaRes(matched))
        assertEquals("02", episodeDigits(2))
        assertEquals("12", episodeDigits(12))
    }


    /** The jump to the recorded end keeps its distance; «aufgezeichnet bis» counts from the start of the recording. */
    @Test
    fun theRecordedEndKeepsItsDistanceAndCountsFromTheStart() {
        assertEquals(590_000L, toEndMs(running = true, positionMs = 0, durationMs = 600_000, availableMs = null))
        assertEquals(null, toEndMs(running = true, positionMs = 570_000, durationMs = 600_000, availableMs = null))
        assertEquals(null, toEndMs(running = false, positionMs = 0, durationMs = 600_000, availableMs = null))
        val recording = com.slouchcat.core.browse.testing.liveRecording(1, com.slouchcat.core.api.generated.models.LiveRecordingState.LiveRecordingStateRecording)
        assertEquals(recording.windowStart.plusMinutes(10), recordedUntil(recording, 600_000, null))
        val started = recording.copy(startedAt = recording.windowStart.plusMinutes(2))
        assertEquals(recording.windowStart.plusMinutes(12), recordedUntil(started, 0, 600_000))
    }
    private companion object {
        val AT: OffsetDateTime = OffsetDateTime.parse("2026-12-11T20:15:00+01:00")
    }
}
