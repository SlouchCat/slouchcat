package com.slouchcat.app.mobile.recordings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.app.mobile.livetv.s
import com.slouchcat.core.browse.recordings.stopOutcome
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingSeriesUiState
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.OffsetDateTime

/** The findings of the code review of 7b in the sheets and the series (W-B, W-C, H-6, H-7, H-k). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingsRoundTest {
    @get:Rule
    val compose = createComposeRule()

    private fun hasWords(text: String) = compose.onAllNodes(hasText(text, substring = true), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** W-B: the words after a stop, as the web's `stopOutcomeText`. */
    @Test
    fun theWordsAfterAStop() {
        assertEquals(R.string.liveTv_recordings_done_stopped, stopOutcome(running = true, rule = true, removed = true))
        assertEquals(R.string.liveTv_recordings_done_cancelledRule, stopOutcome(running = false, rule = true, removed = true))
        assertEquals(R.string.liveTv_recordings_done_removed, stopOutcome(running = false, rule = false, removed = true))
        assertEquals(R.string.liveTv_recordings_done_cancelled, stopOutcome(running = false, rule = false, removed = false))
    }

    /** W-C: without a programme the sheet records from now with a length, even when it was asked for a later gap. */
    @Test @Config(qualifiers = PHONE)
    fun withoutAProgrammeTheSheetRecordsNow() {
        val chosen = mutableListOf<RecordChoice>()
        val target = RecordTarget(7, "SRF 1", null, title = null, start = null, end = null, running = false)
        compose.setContent { SlouchcatTheme { RecordSheet(target, quotaReached = false, busy = false, onRecord = { chosen += it }, onDismiss = {}) } }
        compose.waitForIdle()
        assertTrue(hasWords(s(R.string.liveTv_recordings_dialog_title)))
        assertFalse(hasWords(s(R.string.liveTv_recordings_dialog_planTitle)))
        assertTrue(hasWords(s(R.string.liveTv_recordings_dialog_noGuide)))
        assertFalse(hasWords(s(R.string.liveTv_recordings_dialog_untilEnd)))
        assertFalse(hasWords(s(R.string.liveTv_recordings_dialog_plan)))
        compose.reveal(compose.onNodeWithTag(RecordSheetKeys.length(90))).performClick()
        compose.reveal(compose.onNodeWithTag(RecordSheetKeys.SUBMIT)).performClick()
        assertEquals(listOf<RecordChoice>(RecordChoice.Length(LiveRecordingCreate.Minutes._90)), chosen)
    }

    private val events = object : RecordingEvents {
        override fun onStop(recording: LiveRecording) = Unit
        override fun onDeleteRule(rule: LiveRecordingRule) = Unit
    }

    /** H-k: the sentence about calling off an episode of a rule only where the profile may change it. */
    @Test @Config(qualifiers = PHONE)
    fun theSeriesSentenceNeedsCanEdit() {
        var shown by mutableStateOf(liveRecording(1, LiveRecordingState.LiveRecordingStatePlanned, canEdit = false, seriesKey = "tatort"))
        compose.setContent { SlouchcatTheme { RecordingSheetHost(RecordingSheet.Planned(shown), events, onClose = {}) } }
        compose.waitForIdle()
        assertFalse(hasWords(s(R.string.liveTv_recordings_planned_seriesNote)))
        assertTrue(hasWords(s(R.string.liveTv_recordings_planned_notYours)))
        shown = liveRecording(1, LiveRecordingState.LiveRecordingStatePlanned, canEdit = true, seriesKey = "tatort")
        compose.waitForIdle()
        assertTrue(hasWords(s(R.string.liveTv_recordings_planned_seriesNote)))
    }

    private fun episode(n: Int, season: Int, number: Int) = liveRecording(n, seriesKey = "tatort").copy(
        metadata = LiveRecordingMetadata(match = LiveRecordingMetadata.Match.LiveRecordingMatchAuto, media = LiveRecordingMetadata.Media.LiveRecordingMediaShow, title = "Tatort", season = season, episode = number, episodeTitle = "Fall $number"),
        start = OffsetDateTime.parse("2026-11-20T18:00:00Z").plusDays(n.toLong()),
    )

    private val links = RecordingSeriesLinks(back = {}, bar = {}, play = { _, _ -> })

    private val seriesEvents = object : RecordingSeriesEvents {
        override fun onRetry() = Unit
        override fun onMore() = Unit
        override fun onStop(recording: LiveRecording) = Unit
        override fun onDelete(recording: LiveRecording) = Unit
        override fun onMatch(recording: LiveRecording) = Unit
    }

    /** H-7: with more than one season «Abspielen» names the season too. */
    @Test @Config(qualifiers = PHONE)
    fun playNamesTheSeasonWithSeveralSeasons() {
        val state = RecordingSeriesUiState(
            episodes = Paged(Loadable.Ready(listOf(episode(1, 1, 7), episode(2, 2, 3))), total = 2),
            rulesRead = true,
            runningRead = true,
        )
        compose.setContent { SlouchcatTheme { RecordingSeriesScreen(state, images = null, links, seriesEvents) } }
        compose.waitForIdle()
        val label = compose.onNodeWithTag(RecordingSeriesKeys.PLAY).fetchSemanticsNode().config.toString()
        assertTrue(label, label.contains("S01E07") || label.contains("S02E03"))
    }

    /** H-6: the last episode deleted here: the page says «gelöscht», not «not there». */
    @Test @Config(qualifiers = PHONE)
    fun theLastEpisodeDeletedSaysDeleted() {
        val empty = RecordingSeriesUiState(episodes = Paged(Loadable.Empty), rulesRead = true, runningRead = true)
        compose.setContent { SlouchcatTheme { RecordingSeriesScreen(empty, images = null, links, seriesEvents, gone = true) } }
        compose.waitForIdle()
        assertTrue(hasWords(s(R.string.liveTv_recordings_done_deleted)))
        assertFalse(hasWords(s(R.string.liveTv_recordings_series_notFound)))
    }

    private fun barShown() = compose.onAllNodes(androidx.compose.ui.test.hasTestTag(com.slouchcat.app.mobile.livetv.LiveTvKeys.BAR), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** H-14: «not there» (404: no TV right, or gone) shows no bar with targets the profile may not reach; the page stays (rule 12). */
    @Test @Config(qualifiers = PHONE)
    fun notThereShowsNoBar() {
        var page by mutableStateOf("detail")
        val detailEvents = object : RecordingDetailEvents {
            override fun onRetry() = Unit
            override fun onStop() = Unit
            override fun onDelete() = Unit
            override fun onMatch() = Unit
        }
        val pageEvents = object : RecordingsPageEvents {
            override fun onBack() = Unit
            override fun onRetry() = Unit
            override fun onTab(tab: com.slouchcat.core.browse.recordings.RecordingsTab) = Unit
            override fun onFilter(filter: com.slouchcat.core.media.data.RecordingFilter) = Unit
            override fun onText(text: String) = Unit
            override fun onSubmit() = Unit
            override fun onMore(tab: com.slouchcat.core.browse.recordings.RecordingsTab) = Unit
            override fun onTarget(target: com.slouchcat.app.mobile.livetv.LiveTvTarget) = Unit
        }
        val gone = com.slouchcat.core.media.LoadError.NotFound
        compose.setContent {
            SlouchcatTheme {
                when (page) {
                    "detail" -> RecordingScreen(com.slouchcat.core.browse.recordings.RecordingUiState(recording = Loadable.Failed(gone)), images = null, RecordingLinks(back = {}, bar = {}), detailEvents)
                    "series" -> RecordingSeriesScreen(RecordingSeriesUiState(episodes = Paged(Loadable.Failed(gone)), rulesRead = true, runningRead = true), images = null, links, seriesEvents)
                    else -> RecordingsScreen(com.slouchcat.core.browse.recordings.RecordingsUiState(storage = Loadable.Failed(gone)), images = null, pageEvents, events, onSheet = {})
                }
            }
        }
        compose.waitForIdle()
        assertFalse("details", barShown())
        page = "series"
        compose.waitForIdle()
        assertFalse("series", barShown())
        page = "page"
        compose.waitForIdle()
        assertFalse("page", barShown())
    }

    /** H-g: at the quota the sheet warns on top (E-M5); every length from 30 to 180 minutes can be chosen. */
    @Test @Config(qualifiers = PHONE)
    fun theQuotaWarnsAndEveryLengthCanBeChosen() {
        val chosen = mutableListOf<RecordChoice>()
        val target = RecordTarget(7, "SRF 1", null, title = null, start = null, end = null, running = false)
        compose.setContent { SlouchcatTheme { RecordSheet(target, quotaReached = true, busy = false, onRecord = { chosen += it }, onDismiss = {}) } }
        compose.waitForIdle()
        assertTrue(hasWords(s(R.string.liveTv_recordings_dialog_quotaReachedTitle)))
        assertTrue(hasWords(s(R.string.liveTv_recordings_dialog_quotaReached)))
        val all = listOf(LiveRecordingCreate.Minutes._30, LiveRecordingCreate.Minutes._60, LiveRecordingCreate.Minutes._90, LiveRecordingCreate.Minutes._120, LiveRecordingCreate.Minutes._180)
        all.forEach { minutes ->
            compose.reveal(compose.onNodeWithTag(RecordSheetKeys.length(minutes.value.toInt()))).performClick()
            compose.reveal(compose.onNodeWithTag(RecordSheetKeys.SUBMIT)).performClick()
        }
        assertEquals(all.map { RecordChoice.Length(it) }, chosen)
    }

    /** H-n: a share in per cent and a count in the format of the language, not by toString(). */
    @Test
    fun wholeNumbersFollowTheLanguage() {
        assertEquals("1,234", com.slouchcat.app.mobile.common.formatWhole(1234, java.util.Locale.ENGLISH))
        assertEquals("42", com.slouchcat.app.mobile.common.formatWhole(42, java.util.Locale.GERMAN))
    }

    /** W7 of the design review (QA A1): from a font scale above 1.3 the summary stacks; at 100 % it stays one row. */
    @Test
    fun theSummaryStacksAtLargeFont() {
        assertFalse(summaryStacked(1f))
        assertFalse(summaryStacked(1.3f))
        assertTrue(summaryStacked(1.5f))
        assertTrue(summaryStacked(2f))
    }
}
