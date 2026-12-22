package com.slouchcat.app.mobile.livetv

import androidx.activity.ComponentActivity
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.recordings.RecordingEvents
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingRuleMark
import com.slouchcat.core.browse.recordings.GuideMark
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.player.LiveGuideData
import com.slouchcat.core.player.LiveGuidePlace
import com.slouchcat.core.player.LiveGuideAxis
import com.slouchcat.core.player.LiveGuideTimes
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * The cells and the description of «Programmführer» with recordings, drawn with native graphics so
 * text has its real width (last round of 7b): the words of the marks only where all of them fit
 * (M-1), no layer for a cell without a mark (H-b), no gap of an empty row of buttons (H-j), and
 * «Diesen Sender schauen» reachable by scrolling at 200 % on a short phone (the whole panel scrolls).
 * The clock is fixed: 20:47 in Zurich.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveTvGuideCellsTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val events = RecordedGuide()
    private val now = CLOCK.now
    private val zone = CLOCK.zone

    private fun at(text: String) = Instant.parse(text).atOffset(ZoneOffset.UTC)

    private val channels = listOf(LiveChannel(id = 3, name = "Das Erste", number = 1, scarce = false, favorite = false, groupIds = emptyList()))

    /** A 30-minute episode, planned by this profile and covered by a series rule: two marks. */
    private val episode = LiveProgramme(
        at("2026-12-11T21:00:00Z"),
        at("2026-12-11T21:30:00Z"),
        "Serie",
        recording = LiveRecordingMark("m-1", LiveRecordingMark.State.LiveRecordingMarkStatePlanned, true),
        seriesRule = LiveRecordingRuleMark("rule-1", canEdit = true),
    )

    private fun ready(programmes: List<LiveProgramme>, time: Instant): LiveTvGuideUi {
        val from = LiveGuideTimes.slotStart(now, zone).minus(Duration.ofHours(1))
        val until = from.plus(Duration.ofHours(6))
        val data = LiveGuideData(from, from).plus(LiveGuide(listOf(LiveGuideChannel(3, programmes))), until)
        return LiveTvGuideUi(GuideState.Ready(data.rows(channels)), LiveGuideAxis(from, data.until, data.until.minusMillis(1)), now, zone, 0, time, place = LiveGuidePlace(maxOf(from, time.minus(Duration.ofMinutes(45)))))
    }

    private fun recordings() = LiveTvRecordings(
        state = RecordingsUiState(storage = Loadable.Ready(recordingStorage())),
        images = null,
        events = object : RecordingEvents {
            override fun onStop(recording: LiveRecording) = Unit
            override fun onDeleteRule(rule: LiveRecordingRule) = Unit
        },
        onAll = {},
        onSheet = {},
        onRecord = {},
        onRetry = {},
    )

    private fun show(ui: LiveTvGuideUi) {
        compose.setContent { SlouchcatTheme { LiveTvGuide(ui, logo = { null }, events = events, recordings = recordings()) } }
        compose.waitForIdle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun bounds(tag: String): Rect = compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

    private fun px(dp: Float) = dp * compose.activity.resources.displayMetrics.density

    private val before = LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T21:00:00Z"), "Vorher")

    /**
     * M-1: the 30-minute episode (cell 2, chosen) shows either the words of both marks, each whole
     * inside the cell, or only the dots; never one word cut («Seri»). The label has both words.
     */
    private fun checkTwoMarks(wordsExpected: Boolean?) {
        show(ready(listOf(before, episode), t("2026-12-11T21:10:00Z")))
        val planned = LiveTvGuideKeys.markWord(3, 2, GuideMark.Planned)
        val series = LiveTvGuideKeys.markWord(3, 2, GuideMark.Series)
        val words = exists(planned)
        assertEquals("both words or none", words, exists(series))
        assertEquals("the dots where the words are not", !words, exists(LiveTvGuideKeys.markDot(3, 2, GuideMark.Planned)) && exists(LiveTvGuideKeys.markDot(3, 2, GuideMark.Series)))
        if (wordsExpected != null) assertEquals(wordsExpected, words)
        if (words) {
            val cell = bounds(LiveTvGuideKeys.cell(3, 2))
            val last = bounds(series)
            assertTrue("the last word $last ends inside the cell $cell", last.right <= cell.right - px(8f) + 0.5f)
        }
        val label = compose.onNodeWithTag(LiveTvGuideKeys.cell(3, 2)).fetchSemanticsNode().config[androidx.compose.ui.semantics.SemanticsProperties.ContentDescription].single()
        assertTrue(label, label.endsWith(s(com.slouchcat.core.strings.R.string.liveTv_recordings_mark_planned) + s(com.slouchcat.core.strings.R.string.format_separator) + s(com.slouchcat.core.strings.R.string.liveTv_recordings_mark_series)))
    }

    private fun t(utc: String) = Instant.parse(utc)

    private fun time(utc: String) = com.slouchcat.core.player.LiveGuideTimes.time(t(utc), CLOCK.zone, compose.activity.resources.configuration.locales[0])

    @Test @Config(qualifiers = PHONE)
    fun twoMarksOnAHalfHourAt100() = checkTwoMarks(wordsExpected = null)

    @Test @Config(qualifiers = "de-$PHONE")
    fun twoMarksOnAHalfHourAt100InGerman() = checkTwoMarks(wordsExpected = null)

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun twoMarksOnAHalfHourAt200() = checkTwoMarks(wordsExpected = false)

    @Test @Config(qualifiers = "de-$PHONE", fontScale = 2f)
    fun twoMarksOnAHalfHourAt200InGerman() = checkTwoMarks(wordsExpected = false)

    /** A long programme with one mark keeps its word at 100 %. */
    @Test @Config(qualifiers = PHONE)
    fun oneMarkOnAnHourKeepsItsWord() {
        show(ready(listOf(before, episode.copy(end = at("2026-12-11T22:00:00Z"), seriesRule = null)), t("2026-12-11T21:10:00Z")))
        assertTrue(exists(LiveTvGuideKeys.markWord(3, 2, GuideMark.Planned)))
    }

    /** The rule for the width: each dot, its gap and its word, 8 dp between two marks, inside the cell less 2 + 2 × 8 dp. */
    @Test
    fun theWordsFitOnlyWhenAllFit() {
        // 120 dp (30 minutes) leave 102 dp: 2 × (6 + 4) + 8 = 28 dp of dots and gaps, 74 dp for the words.
        assertTrue(guideMarksFit(120.dp, listOf(40.dp, 34.dp)))
        assertFalse(guideMarksFit(120.dp, listOf(40.dp, 35.dp)))
        assertTrue(guideMarksFit(120.dp, listOf(70.dp)))
        assertFalse("200 %", guideMarksFit(120.dp, listOf(80.dp, 60.dp)))
        assertTrue(guideMarksFit(60.dp, emptyList()))
    }

    /**
     * A-1: every cell clips to its corners, with or without a mark. It reads the shape the cell names
     * ([GuideCellClip]), not the layers Compose builds for a clip (the former test counted those).
     */
    @Test @Config(qualifiers = PHONE)
    fun everyCellClipsToItsShape() {
        show(ready(listOf(before, episode), t("2026-12-11T21:10:00Z")))
        fun clip(tag: String): Shape? = compose.onNodeWithTag(tag).fetchSemanticsNode().config.getOrNull(GuideCellClip)
        assertEquals("«Vorher» without a mark", RoundedCornerShape(8.dp), clip(LiveTvGuideKeys.cell(3, 1)))
        assertEquals("the episode with its marks", RoundedCornerShape(8.dp), clip(LiveTvGuideKeys.cell(3, 2)))
    }

    /** H-j: a programme without any button of the recording (over, no mark) has one gap of 8 dp above its sentence, not two. */
    @Test @Config(qualifiers = PHONE)
    fun noEmptyRowOfButtons() {
        // «Früher» (18:00 to 19:00 UTC) is over at 19:47 UTC and has no mark: no button of the recording, only «vorbei».
        show(ready(listOf(LiveProgramme(at("2026-12-11T18:00:00Z"), at("2026-12-11T19:00:00Z"), "Früher"), before), t("2026-12-11T18:40:00Z")))
        assertFalse(exists(LiveTvGuideKeys.RECORD))
        assertFalse(exists(LiveTvGuideKeys.STOP))
        assertFalse(exists(LiveTvGuideKeys.OPEN_RECORDING))
        // Title and times stand above the sentence in one block; an empty row between them would add 8 dp more.
        val times = compose.onAllNodes(androidx.compose.ui.test.hasText(s(com.slouchcat.core.strings.R.string.liveTv_times, time("2026-12-11T18:00:00Z"), time("2026-12-11T19:00:00Z")), substring = true)).fetchSemanticsNodes().single()
        val gap = bounds(LiveTvGuideKeys.NOTE).top - times.boundsInRoot.bottom
        assertTrue("one gap of 8 dp above the sentence, not two: $gap px", gap >= px(8f) - 0.5f && gap < px(16f) - 0.5f)
    }

    /** The buttons do not scroll (H-3 of the design review of the guide): at 200 % on a short phone «Diesen Sender schauen» is in view and plays. */
    @Test @Config(qualifiers = "w412dp-h640dp", fontScale = 2f)
    fun watchIsInViewAt200() {
        show(ready(listOf(before, episode), t("2026-12-11T21:10:00Z")))
        compose.waitForIdle()
        val watch = bounds(LiveTvGuideKeys.WATCH)
        val panel = bounds(LiveTvGuideKeys.DESCRIPTION)
        assertTrue("watch $watch in the panel $panel", watch.top >= panel.top - 0.5f && watch.bottom <= panel.bottom + 0.5f && watch.height >= px(48f) - 0.5f)
        compose.onNodeWithTag(LiveTvGuideKeys.WATCH).performClick()
        assertEquals(listOf("watch:3"), events.calls.filter { it.startsWith("watch") })
    }
}
