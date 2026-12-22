package com.slouchcat.app.mobile.livetv

import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.unit.dp
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import com.slouchcat.app.mobile.recordings.RecordingEvents
import com.slouchcat.app.mobile.recordings.RecordingKeys
import com.slouchcat.app.mobile.recordings.RecordingSheet
import com.slouchcat.app.mobile.recordings.RecordingsAreaKeys
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableInLazyList
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingRule
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.player.LiveTvState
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

/**
 * «Fernsehen» with recordings (concept 32, 14.2, 14.8, E-M4, E-M9, E-M13; rule 8): the short line
 * above the list leads to the area below it, the area as entries of the same list, the button
 * «Aufnehmen» after the star, nothing of it without recordings; the bar of «Fernsehen» at the
 * bottom of a phone and as a side column from 700 dp (also a phone quer), every control labelled
 * and at least 48 dp at two widths and 200 % font. Also the gaps of the review of part 1 (W-2,
 * the side column, the phone quer).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvRecordingsScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = RecordedLiveTv()
    private val asked = mutableListOf<String>()

    private val now = OffsetDateTime.parse("2026-12-11T20:15:00+01:00")

    private fun brief(title: String, mark: LiveRecordingMark? = null) = LiveProgrammeBrief(title = title, start = now.minusMinutes(30), end = now.plusMinutes(30), recording = mark)

    /** Channel 3 records now (the profile may end it), channel 5 records for another profile, channel 7 has no mark. */
    private val channels: List<LiveChannel> = listOf(
        CHANNELS[0].copy(now = brief("Tagesschau", LiveRecordingMark("rec-1", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = true))),
        CHANNELS[1].copy(now = brief("heute", LiveRecordingMark("rec-2", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = false))),
        CHANNELS[2].copy(now = brief("Nachrichten")),
    )

    private fun listPage(list: List<LiveChannel> = channels) = LiveTvUi(list = ChannelList.Ready(list, groupsOf(list)), live = LiveTvState(), listOnly = true)

    private fun area(empty: Boolean = false): RecordingsUiState {
        fun <T> page(list: List<T>) = Paged(Loadable.Ready(if (empty) emptyList() else list), total = if (empty) 0 else list.size)
        return RecordingsUiState(
            storage = Loadable.Ready(recordingStorage()),
            running = page(listOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording))),
            upcoming = page(listOf(liveRecording(2, LiveRecordingState.LiveRecordingStatePlanned), liveRecording(3, LiveRecordingState.LiveRecordingStateWaiting, canEdit = false))),
            library = page(listOf(liveRecording(4))),
            rules = Loadable.Ready(if (empty) emptyList() else listOf(recordingRule("r1"))),
        )
    }

    private fun recordings(state: RecordingsUiState = area(), pages: Boolean = true) = LiveTvRecordings(
        state = state,
        images = null,
        events = object : RecordingEvents {
            override fun onStop(recording: LiveRecording) { asked += "stop:${recording.id}" }
            override fun onDeleteRule(rule: LiveRecordingRule) { asked += "deleteRule:${rule.id}" }
        },
        onAll = if (pages) ({ tab: RecordingsTab -> asked += "all:$tab" }) else null,
        onSheet = { sheet -> asked += "sheet:" + sheet::class.simpleName + ":" + (sheet as? RecordingSheet.Planned)?.recording?.id.orEmpty() },
        onRecord = { channel -> asked += "record:${channel.id}" },
        onRetry = { asked += "retry" },
    )

    private fun show(ui: LiveTvUi = listPage(), recorded: LiveTvRecordings? = recordings()) {
        compose.setContent { SlouchcatTheme { LiveTvScreen(ui, events, surface = {}, CLOCK, logo = { null }, LiveTvGuideUi(), RecordedGuide(), recordings = recorded) } }
        compose.waitForIdle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** A target of the bar of «Fernsehen», found by its word. */
    private fun barItem(word: Int) = androidx.compose.ui.test.hasAnyAncestor(hasTestTag(LiveTvKeys.BAR)) and (hasContentDescription(s(word)) or androidx.compose.ui.test.hasText(s(word))) and androidx.compose.ui.test.hasClickAction()

    private fun barShows(word: Int) = compose.onAllNodes(barItem(word)).fetchSemanticsNodes().isNotEmpty()

    private fun list(): SemanticsNodeInteraction = compose.onNode(hasTestTag(LiveTvListKeys.ROWS))

    private fun checkPage() {
        show()
        // From 700 dp of content width the area stands beside the list and the short line is gone (W5, K-1 of the design reviews of 7b).
        assertEquals(!wide(), exists(RecordingsAreaKeys.SUMMARY))
        assertTrue(exists(LiveTvListKeys.record(3)))
        assertTrue(barShows(R.string.liveTv_recordings_title))
        compose.assertEveryControlLabelledAndTappableInLazyList(LiveTvListKeys.ROWS)
    }

    @Test @Config(qualifiers = PHONE)
    fun withRecordingsPhone() = checkPage()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun withRecordingsPhoneLargeFont() = checkPage()

    @Test @Config(qualifiers = TABLET)
    fun withRecordingsTablet() = checkPage()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun withRecordingsTabletLargeFont() = checkPage()

    /** E-M13: the area stands below the channels in the same list, in the order of the mockup. */
    @Test @Config(qualifiers = PHONE)
    fun theAreaFollowsTheChannelsInTheSameList() {
        show()
        list().performScrollToNode(hasTestTag(RecordingKeys.running("rec-1")))
        assertTrue(exists(RecordingKeys.STORAGE))
        list().performScrollToNode(hasTestTag(RecordingKeys.planned("rec-3")))
        list().performScrollToNode(hasTestTag(RecordingKeys.rule("r1")))
        list().performScrollToNode(hasTestTag(RecordingKeys.card("rec-4")))
    }

    /** The short line leads to the area; «Alle» leads to the tabs; the bar to the page. */
    @Test @Config(qualifiers = PHONE)
    fun theShortLineTheLinksAndTheBarAskTheirPage() {
        show()
        compose.onNodeWithTag(RecordingsAreaKeys.SUMMARY).performClick()
        compose.waitForIdle()
        assertTrue("the area came into view", compose.onAllNodes(hasTestTag(RecordingsAreaKeys.AREA)).fetchSemanticsNodes().isNotEmpty())
        compose.onNode(barItem(R.string.liveTv_recordings_title)).performClick()
        list().performScrollToNode(hasTestTag(RecordingKeys.stop("rec-1")))
        compose.onNodeWithTag(RecordingKeys.stop("rec-1")).performClick()
        list().performScrollToNode(hasTestTag(RecordingKeys.menu("rec-2")))
        compose.onNodeWithTag(RecordingKeys.menu("rec-2")).performClick()
        assertEquals(listOf("all:Library", "sheet:Stop:", "sheet:Planned:rec-2"), asked)
    }

    /** The waiting one stands first among the planned ones; the one of another profile has no change. */
    @Test @Config(qualifiers = PHONE)
    fun theWaitingOneStandsFirst() {
        show()
        list().performScrollToNode(hasTestTag(RecordingKeys.planned("rec-3")))
        val waiting = compose.onNodeWithTag(RecordingKeys.planned("rec-3")).fetchSemanticsNode().boundsInRoot.top
        list().performScrollToNode(hasTestTag(RecordingKeys.planned("rec-2")))
        val planned = compose.onNodeWithTag(RecordingKeys.planned("rec-2")).fetchSemanticsNode().boundsInRoot.top
        assertTrue("waiting above planned", waiting < planned)
    }

    /** E-M4: the button after the star; its word follows the mark and `canEdit` of the server. */
    @Test @Config(qualifiers = PHONE)
    fun theButtonAfterTheStarSaysWhatItDoes() {
        show()
        compose.onNode(hasContentDescription(s(R.string.liveTv_recordings_row_stop, "Das Erste"))).performClick()
        compose.onNode(hasContentDescription(s(R.string.liveTv_recordings_row_open, "ZDF"))).assertExists()
        compose.onNode(hasContentDescription(s(R.string.liveTv_recordings_row_record, "n-tv"))).performClick()
        assertTrue(exists(LiveTvListKeys.recording(3)))
        assertFalse(exists(LiveTvListKeys.recording(7)))
        val star = compose.onNodeWithTag(LiveTvListKeys.star(3)).fetchSemanticsNode().boundsInRoot
        val record = compose.onNodeWithTag(LiveTvListKeys.record(3)).fetchSemanticsNode().boundsInRoot
        assertTrue("the record button follows the star", record.left >= star.right)
        assertEquals(listOf("record:3", "record:7"), asked)
    }

    /** No button without effect: without the page «Aufnahmen» a mark of another profile has no button, the bar no «Aufnahmen». */
    @Test @Config(qualifiers = PHONE)
    fun withoutThePageTheOpenButtonAndTheBarTargetStayAway() {
        show(recorded = recordings(pages = false))
        assertTrue(exists(LiveTvListKeys.record(3)))
        assertFalse(exists(LiveTvListKeys.record(5)))
        assertFalse(barShows(R.string.liveTv_recordings_title))
    }

    /** E-M9 and L-2: without a folder or the right (storage not there) the page stays as before. */
    @Test @Config(qualifiers = PHONE)
    fun withoutRecordingsThePageStaysAsBefore() {
        show(recorded = recordings(RecordingsUiState(storage = Loadable.Failed(LoadError.NotFound))))
        assertFalse(exists(RecordingsAreaKeys.SUMMARY))
        assertFalse(exists(LiveTvListKeys.record(7)))
        assertFalse(barShows(R.string.liveTv_recordings_title))
        assertTrue(barShows(R.string.liveTv_programme))
    }

    /** An account without any recording: each block says so in a sentence. */
    @Test @Config(qualifiers = PHONE)
    fun anEmptyAreaSaysSo() {
        show(recorded = recordings(area(empty = true)))
        list().performScrollToNode(hasTestTag(RecordingsAreaKeys.AREA))
        list().performScrollToNode(androidx.compose.ui.test.hasText(s(R.string.liveTv_recordings_area_recentEmpty)))
    }

    /** Review of part 1, gap: from 700 dp the bar is a side column, on a phone a bar at the bottom. */
    @Test @Config(qualifiers = TABLET)
    fun fromSevenHundredTheBarIsASideColumn() {
        show()
        val bar = compose.onNodeWithTag(LiveTvKeys.BAR).fetchSemanticsNode().boundsInRoot
        assertTrue("a column: taller than wide ($bar)", bar.height > bar.width)
    }

    @Test @Config(qualifiers = PHONE)
    fun onAPhoneTheBarStandsAtTheBottom() {
        show()
        val bar = compose.onNodeWithTag(LiveTvKeys.BAR).fetchSemanticsNode().boundsInRoot
        assertTrue("a bar: wider than tall ($bar)", bar.width > bar.height)
    }

    /** Review of part 1, gap: a phone quer with the list alone (915 dp wide: the side column). */
    @Test @Config(qualifiers = PHONE_QUER)
    fun aPhoneQuerWithTheListAlone() {
        show(recorded = null)
        assertFalse(exists(LiveTvKeys.PICTURE))
        val bar = compose.onNodeWithTag(LiveTvKeys.BAR).fetchSemanticsNode().boundsInRoot
        assertTrue("a column: taller than wide ($bar)", bar.height > bar.width)
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
    }

    /** W-2 of the review: a channel chosen earlier but not shown is not selected; the one watched last is marked again. */
    @Test @Config(qualifiers = PHONE)
    fun aClosedPictureSelectsNoLine() {
        show(readyUi().copy(listOnly = true, remembered = CHANNELS.first().id), recorded = null)
        compose.onNodeWithTag(LiveTvListKeys.row(CHANNELS.first().id)).assertIsNotSelected()
        assertTrue(exists(LiveTvListKeys.LAST_WATCHED))
    }

    /** B5, 14.5: the picture of a channel the account records: «● Aufnahme» beside «LIVE», the button ends after the question. */
    private fun checkPictureWhileRecording() {
        show(readyUi(channels))
        assertTrue(exists(LiveTvKeys.RECORDING_MARK))
        assertTrue(compose.onAllNodes(hasContentDescription(s(R.string.liveTv_recordings_row_stop, channels[0].name)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        compose.onNodeWithTag(LiveTvKeys.RECORD).performClick()
        assertEquals(listOf("record:3"), asked)
        // The button of the frame reaches 48 dp at every size (rule 8); the rest of the page is checked above.
        val bounds = compose.onNodeWithTag(LiveTvKeys.RECORD).fetchSemanticsNode().touchBoundsInRoot
        with(compose.density) { assertTrue("$bounds", bounds.width >= 48.dp.toPx() - 0.5f && bounds.height >= 48.dp.toPx() - 0.5f) }
    }

    @Test @Config(qualifiers = PHONE)
    fun thePictureRecordsHochkant() = checkPictureWhileRecording()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun thePictureRecordsHochkantLargeFont() = checkPictureWhileRecording()

    @Test @Config(qualifiers = PHONE_QUER)
    fun thePictureRecordsQuer() = checkPictureWhileRecording()

    /** Without a mark: «<Sender> aufnehmen» and no «● Aufnahme»; without recordings no button at all. */
    @Test @Config(qualifiers = PHONE)
    fun thePictureWithoutAMark() {
        val free = listOf(channels[2]) + channels.take(2)
        show(readyUi(free))
        assertFalse(exists(LiveTvKeys.RECORDING_MARK))
        assertTrue(compose.onAllNodes(hasContentDescription(s(R.string.liveTv_recordings_row_record, free[0].name)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
    }

    @Test @Config(qualifiers = PHONE)
    fun thePictureWithoutRecordings() {
        show(readyUi(channels), recorded = null)
        assertFalse(exists(LiveTvKeys.RECORD))
    }

    private companion object {
        const val PHONE_QUER = "w915dp-h412dp-land"

        /** A small tablet hochkant (the render «tv840» of the QA). */
        const val TABLET_840 = "w840dp-h1200dp"
    }

    /** H-15 of the review of 7b: without recordings for the profile no «● Aufnahme» in the picture, even with a mark. */
    @Test @Config(qualifiers = PHONE)
    fun withoutRecordingsThePictureHasNoMark() {
        show(readyUi(channels), recorded = null)
        assertFalse(exists(LiveTvKeys.RECORDING_MARK))
    }

    private fun scrollToNode(matcher: androidx.compose.ui.test.SemanticsMatcher) = list().performScrollToNode(matcher)

    /** H-j of the review of 7b: «Läuft gerade» has «Alle» to its tab; a failed block says its error once, with «Erneut versuchen». */
    @Test @Config(qualifiers = PHONE)
    fun theRunningBlockHasAllAndAFailedBlockSaysItOnce() {
        val title = s(R.string.liveTv_recordings_area_running)
        show(recorded = recordings(area().copy(upcoming = Paged(Loadable.Failed(LoadError.Failed)))))
        val all = hasContentDescription(s(R.string.app_browse_showAllLabel, title))
        scrollToNode(all)
        compose.onNode(all).performClick()
        assertEquals(listOf("all:Running"), asked)
        val failed = androidx.compose.ui.test.hasText(s(R.string.liveTv_recordings_area_failed, s(R.string.liveTv_recordings_area_upcoming)))
        scrollToNode(failed)
        assertEquals(0, compose.onAllNodes(androidx.compose.ui.test.hasText(s(R.string.app_state_failed)), useUnmergedTree = true).fetchSemanticsNodes().size)
        assertEquals(1, compose.onAllNodes(androidx.compose.ui.test.hasText(s(R.string.app_state_retry)), useUnmergedTree = true).fetchSemanticsNodes().size)
    }

    /** H10 of the design review (with H-15): without recordings for the profile the line has no «Aufnahme läuft». */
    @Test @Config(qualifiers = PHONE)
    fun withoutRecordingsTheLineHasNoMark() {
        show(listPage(channels), recorded = null)
        assertTrue(exists(LiveTvListKeys.row(3)))
        assertFalse(exists(LiveTvListKeys.recording(3)))
    }

    /** Two columns from 700 dp of content width: the window less the side column of the bar (236 dp) where it is one (K-1 of the design review of 7b). */
    private fun wide(): Boolean {
        val window = androidx.test.core.app.ApplicationProvider.getApplicationContext<android.content.Context>().resources.configuration.screenWidthDp
        return (if (window >= 700) window - 236 else window) >= 700
    }

    /** W5 of the design review of 7b: from 700 dp the area stands beside the channel list, both from the top, no short line. */
    @Test @Config(qualifiers = TABLET)
    fun fromSevenHundredTheAreaStandsBesideTheList() {
        show()
        assertFalse(exists(RecordingsAreaKeys.SUMMARY))
        val rows = compose.onNodeWithTag(LiveTvListKeys.ROWS).fetchSemanticsNode().boundsInRoot
        val area = compose.onNodeWithTag(LiveTvKeys.AREA_COLUMN).fetchSemanticsNode().boundsInRoot
        assertTrue("beside: $rows, $area", rows.right <= area.left && area.top < rows.bottom && rows.top < area.bottom)
        assertTrue("the area is in sight", compose.onAllNodes(hasTestTag(RecordingsAreaKeys.AREA)).fetchSemanticsNodes().isNotEmpty())
        compose.assertEveryControlLabelledAndTappableInLazyList(LiveTvKeys.AREA_COLUMN)
    }

    /** On a phone the area stays below the channels in the same list. */
    @Test @Config(qualifiers = PHONE)
    fun onAPhoneTheAreaStaysInTheList() {
        show()
        assertFalse(exists(LiveTvKeys.AREA_COLUMN))
        assertTrue(exists(RecordingsAreaKeys.SUMMARY))
    }

    /**
     * K-1 of the design review of 7b: a window of 840 dp has the side column of the bar, beside it
     * only about 604 dp; there the page keeps the phone's layout with the short line, so no word of
     * the area breaks («Aufna/hme»).
     */
    @Test @Config(qualifiers = TABLET_840)
    fun at840TheAreaStaysInTheList() {
        show()
        val bar = compose.onNodeWithTag(LiveTvKeys.BAR).fetchSemanticsNode().boundsInRoot
        assertTrue("the side column is there ($bar)", bar.height > bar.width)
        assertFalse(exists(LiveTvKeys.AREA_COLUMN))
        assertTrue(exists(RecordingsAreaKeys.SUMMARY))
        compose.assertEveryControlLabelledAndTappableInLazyList(LiveTvListKeys.ROWS)
    }

    @Test @Config(qualifiers = TABLET_840)
    fun withRecordings840() = checkPage()

    /** The threshold itself: two columns from 700 dp of the width beside the side column. */
    @Test
    fun theAreaStandsBesideTheListFrom700OfContent() {
        assertFalse(areaBesideList(604.dp))
        assertFalse(areaBesideList(699.dp))
        assertTrue(areaBesideList(700.dp))
        assertTrue(areaBesideList(1044.dp))
    }
}
