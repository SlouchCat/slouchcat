package com.slouchcat.app.tv.livetv

import androidx.compose.ui.unit.dp
import com.slouchcat.app.tv.recordings.RecordingOverlay
import com.slouchcat.app.tv.recordings.TvRecordings
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvToasts
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.ZoneOffset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The plain rules of the guide with recordings after the review of 7c: the key Record (H-6) and the room for the words of the marks (H-4). */
class LiveTvGuideRulesTest {
    private val now = Instant.parse("2026-12-11T19:47:00Z")
    private val channel = LiveChannel(id = 3, name = "Das Erste", number = 1, scarce = false, favorite = false, groupIds = emptyList())
    private val shown = mutableListOf<RecordingOverlay>()
    private val recordings = TvRecordings(RecordingsUiState(), images = null, show = { overlay, _ -> shown += overlay }, stop = { _, _ -> }, retry = {})

    private fun cell(start: String, end: String, state: LiveRecordingMark.State?): Pair<LiveGuideRow, LiveGuideCell> {
        val from = Instant.parse(start)
        val until = Instant.parse(end)
        val mark = state?.let { LiveRecordingMark("rec-1", it, canEdit = true) }
        val cell = LiveGuideCell(from, until, LiveProgramme(from.atOffset(ZoneOffset.UTC), until.atOffset(ZoneOffset.UTC), "Krimi", recording = mark))
        return LiveGuideRow(channel, listOf(cell)) to cell
    }

    private fun recordKey(start: String, end: String, state: LiveRecordingMark.State?): Any? {
        val toasts = TvToasts()
        val (row, cell) = cell(start, end, state)
        guideRecordKey(recordings, row, cell, now, { null }, toasts)
        return toasts.current.value?.second
    }

    /** H-6: the mark first, then the time, like the web: an ended programme that was recorded says «schon aufgenommen». */
    @Test
    fun theRecordKeyNamesTheMarkBeforeTheEnd() {
        val recorded = recordKey("2026-12-11T18:00:00Z", "2026-12-11T19:00:00Z", LiveRecordingMark.State.LiveRecordingMarkStateRecording)
        assertEquals(TvToasts.Message.Res(R.string.liveTv_recordings_choice_alreadyRecorded), recorded)
        val planned = recordKey("2026-12-11T18:00:00Z", "2026-12-11T19:00:00Z", LiveRecordingMark.State.LiveRecordingMarkStatePlanned)
        assertEquals(TvToasts.Message.Res(R.string.liveTv_recordings_choice_alreadyPlanned), planned)
        val ended = recordKey("2026-12-11T18:00:00Z", "2026-12-11T19:00:00Z", null)
        assertEquals(TvToasts.Message.Res(R.string.liveTv_recordings_choice_ended), ended)
        assertTrue(shown.isEmpty())
        // A programme ahead without a mark opens «Aufnehmen».
        assertEquals(null, recordKey("2026-12-11T20:00:00Z", "2026-12-11T21:00:00Z", null))
        assertTrue(shown.single() is RecordingOverlay.Record)
    }

    /** L-7 of the review of the TV's guide: a cell that is not loaded says so; whether there are data is not known yet. */
    @Test
    fun theRecordKeyOnACellThatIsNotLoadedSaysSo() {
        val cell = LiveGuideCell(Instant.parse("2026-12-12T19:30:00Z"), Instant.parse("2026-12-12T21:00:00Z"), null, LiveGuideCellKind.Loading)
        fun press(lost: Boolean): Any? {
            val toasts = TvToasts()
            guideRecordKey(recordings, LiveGuideRow(channel, listOf(cell)), cell, now, { null }, toasts, lost)
            return toasts.current.value?.second
        }
        assertEquals(TvToasts.Message.Res(R.string.common_loading), press(lost = false))
        assertEquals(TvToasts.Message.Res(R.string.errors_code_unknown), press(lost = true))
        assertTrue(shown.isEmpty())
    }

    /** C-1 of the review of the guide: without a programme only the cell that holds this moment records. */
    @Test
    fun theRecordKeyOrdersNothingInAnEmptyCellElsewhere() {
        fun press(start: String, end: String, kind: LiveGuideCellKind): Any? {
            val toasts = TvToasts()
            val cell = LiveGuideCell(Instant.parse(start), Instant.parse(end), null, kind)
            guideRecordKey(recordings, LiveGuideRow(channel, listOf(cell)), cell, now, { null }, toasts)
            return toasts.current.value?.second
        }
        val none = TvToasts.Message.Res(R.string.liveTv_noGuide)
        assertEquals(none, press("2026-12-14T19:30:00Z", "2026-12-14T21:00:00Z", LiveGuideCellKind.NoData))
        assertEquals(none, press("2026-12-11T20:00:00Z", "2026-12-11T20:10:00Z", LiveGuideCellKind.Gap))
        assertEquals("over", none, press("2026-12-11T19:30:00Z", "2026-12-11T19:45:00Z", LiveGuideCellKind.Gap))
        assertTrue(shown.isEmpty())
        assertEquals(null, press("2026-12-11T19:30:00Z", "2026-12-12T19:30:00Z", LiveGuideCellKind.NoData))
        assertTrue(shown.single() is RecordingOverlay.Record)
    }

    /** H-4: the room counts the edge, per mark its shape and word, every gap and a square of title. */
    @Test
    fun theWordsOfTheMarksFitOnlyWithEdgeGapsAndTitle() {
        val words = listOf(40.dp, 50.dp)
        val needed = TvDimens.borderFocus + TvDimens.xs * 2 * 2 + 90.dp + TvDimens.xs * 5 + TvDimens.Menu.Item
        assertTrue(guideMarkWordsFit(needed, words))
        assertFalse(guideMarkWordsFit(needed - 1.dp, words))
        // Without the edge and the gaps between all of them (the count before the review) it would have fit.
        val before = 90.dp + (TvDimens.xs * 2 + TvDimens.xs) * 2 + TvDimens.Menu.Item
        assertFalse(guideMarkWordsFit(before, words))
    }
}
