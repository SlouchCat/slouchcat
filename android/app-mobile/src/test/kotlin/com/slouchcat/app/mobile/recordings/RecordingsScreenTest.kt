package com.slouchcat.app.mobile.recordings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performScrollToNode
import com.slouchcat.app.mobile.livetv.LiveTvKeys
import com.slouchcat.app.mobile.livetv.LiveTvTarget
import com.slouchcat.app.mobile.livetv.PHONE
import com.slouchcat.app.mobile.livetv.TABLET
import com.slouchcat.app.mobile.livetv.s
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableInLazyList
import com.slouchcat.core.api.generated.models.LiveRecording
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
import com.slouchcat.core.media.MoreState
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.RecordingFilter
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import androidx.compose.ui.test.assertContentDescriptionEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The page «Aufnahmen» on the phone (concept 32, 14.4, 14.8, E-M3; rule 8): four tabs with the
 * numbers of the server, the filter and the search of «Fertig» (a short text shows the hint), the
 * cards, the lines and the rules; each change only with `canEdit` and after a question; the next
 * page when the foot comes into view; loading, empty and failed in place; every control labelled
 * and at least 48 dp at two widths and 200 % font; the bar of «Fernsehen» with «Aufnahmen» chosen.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingsScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val asked = mutableListOf<String>()

    private fun <T> page(list: List<T>, total: Int = list.size, more: MoreState = MoreState.Idle) = Paged(Loadable.Ready(list), total = total, more = more)

    private fun full(tab: RecordingsTab = RecordingsTab.Library) = RecordingsUiState(
        storage = Loadable.Ready(recordingStorage()),
        tab = tab,
        library = page(listOf(liveRecording(4), liveRecording(5, canEdit = false), liveRecording(6, LiveRecordingState.LiveRecordingStateFailed)), total = 3),
        running = page(listOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording))),
        upcoming = page(listOf(liveRecording(2, LiveRecordingState.LiveRecordingStatePlanned), liveRecording(3, LiveRecordingState.LiveRecordingStateWaiting))),
        rules = Loadable.Ready(listOf(recordingRule("r1"), recordingRule("r2", canEdit = false))),
    )

    private val events = object : RecordingEvents {
        override fun onStop(recording: LiveRecording) { asked += "stop:${recording.id}" }
        override fun onDeleteRule(rule: LiveRecordingRule) { asked += "deleteRule:${rule.id}" }
        override fun onDelete(recording: LiveRecording) { asked += "delete:${recording.id}" }
    }

    private val pageEvents = object : RecordingsPageEvents {
        override fun onBack() { asked += "back" }
        override fun onRetry() { asked += "retry" }
        override fun onTab(tab: RecordingsTab) { asked += "tab:$tab" }
        override fun onFilter(filter: RecordingFilter) { asked += "filter:$filter" }
        override fun onText(text: String) { asked += "text:$text" }
        override fun onSubmit() { asked += "submit" }
        override fun onMore(tab: RecordingsTab) { asked += "more:$tab" }
        override fun onTarget(target: LiveTvTarget) { asked += "target:$target" }
    }

    private var shown by mutableStateOf(RecordingsUiState())
    private var content = false

    /** The page with its sheets, as the feature shows it; a second call changes the state shown. */
    private fun show(state: RecordingsUiState) {
        shown = state
        if (!content) {
            content = true
            compose.setContent {
                var sheet by remember { mutableStateOf<RecordingSheet?>(null) }
                SlouchcatTheme {
                    RecordingsScreen(shown, images = null, pageEvents, events, onSheet = { sheet = it })
                    RecordingSheetHost(sheet, events, onClose = { sheet = null }, onSheet = { sheet = it })
                }
            }
        }
        compose.waitForIdle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun list() = compose.onNodeWithTag(RecordingsPageKeys.LIST)

    private fun checkEveryTab() {
        RecordingsTab.entries.forEach { tab ->
            show(full(tab))
            compose.onNodeWithTag(RecordingsPageKeys.tab(tab)).assertIsSelected()
            compose.assertEveryControlLabelledAndTappableInLazyList(RecordingsPageKeys.LIST)
        }
    }

    @Test @Config(qualifiers = PHONE)
    fun everyTabPhone() = checkEveryTab()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun everyTabPhoneLargeFont() = checkEveryTab()

    @Test @Config(qualifiers = TABLET)
    fun everyTabTablet() = checkEveryTab()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun everyTabTabletLargeFont() = checkEveryTab()

    /** The tabs, the filter, the search, the bar and Back ask their feature. */
    @Test @Config(qualifiers = PHONE)
    fun theControlsAskTheirFeature() {
        show(full())
        compose.onNodeWithTag(RecordingsPageKeys.tab(RecordingsTab.Rules)).performClick()
        compose.onNodeWithTag(RecordingsPageKeys.filter(RecordingFilter.Movies)).performClick()
        compose.onNode(androidx.compose.ui.test.hasContentDescription(s(R.string.liveTv_recordings_page_search)) and androidx.compose.ui.test.hasClickAction()).performClick()
        compose.onNode(androidx.compose.ui.test.hasContentDescription(s(R.string.liveTv_guide))).performClick()
        compose.onNode(androidx.compose.ui.test.hasContentDescription(s(R.string.common_back))).performClick()
        assertEquals(listOf("tab:Rules", "filter:Movies", "submit", "target:Programme", "back"), asked)
        assertTrue(exists(LiveTvKeys.BAR))
    }

    /** E-M3: a search of one character shows the hint of the server's rule. */
    @Test @Config(qualifiers = PHONE)
    fun aShortSearchShowsTheHint() {
        show(full().copy(text = "a", tooShort = true))
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_page_searchHint)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
    }

    /** A card the profile may change offers «Löschen»; the question deletes; one of another profile without a page is no control. */
    @Test @Config(qualifiers = PHONE)
    fun aFinishedRecordingIsDeletedAfterTheQuestion() {
        show(full())
        list().performScrollToNode(hasTestTag(RecordingKeys.card("rec-4")))
        compose.onNodeWithTag(RecordingKeys.card("rec-4")).performClick()
        compose.onNodeWithTag(RecordingSheetKeys.DELETE).performClick()
        compose.onNodeWithTag(RecordingSheetKeys.CONFIRM).performClick()
        compose.waitForIdle()
        assertEquals(listOf("delete:rec-4"), asked)
        assertTrue("no control without a page and without the right", compose.onAllNodes(hasTestTag(RecordingKeys.card("rec-5")) and androidx.compose.ui.test.hasClickAction()).fetchSemanticsNodes().isEmpty())
    }

    /** «Beenden» of a running one and «Serienregel löschen» each after a question; a rule of another profile has no button. */
    @Test @Config(qualifiers = PHONE)
    fun stopAndDeleteRuleAskFirst() {
        show(full(RecordingsTab.Running))
        list().performScrollToNode(hasTestTag(RecordingKeys.stop("rec-1")))
        compose.onNodeWithTag(RecordingKeys.stop("rec-1")).performClick()
        assertTrue(asked.isEmpty())
        compose.onNodeWithTag(RecordingSheetKeys.CONFIRM).performClick()
        show(full(RecordingsTab.Rules))
        compose.onNodeWithTag(RecordingKeys.deleteRule("r1")).performClick()
        compose.onNodeWithTag(RecordingSheetKeys.CONFIRM).performClick()
        compose.waitForIdle()
        assertFalse(exists(RecordingKeys.deleteRule("r2")))
        assertEquals(listOf("stop:rec-1", "deleteRule:r1"), asked)
    }

    /** «…» of a planned one: «Planung entfernen» without another question. */
    @Test @Config(qualifiers = PHONE)
    fun aPlannedOneLeavesThePlanFromItsSheet() {
        show(full(RecordingsTab.Upcoming))
        compose.onNodeWithTag(RecordingKeys.menu("rec-2")).performClick()
        compose.onNodeWithTag(RecordingSheetKeys.REMOVE).performClick()
        compose.waitForIdle()
        assertEquals(listOf("stop:rec-2"), asked)
    }

    /** The foot asks for the next page while the server has more. */
    @Test @Config(qualifiers = PHONE)
    fun theFootLoadsTheNextPage() {
        show(full().copy(library = page(listOf(liveRecording(4)), total = 9)))
        // Head, tabs, filter, search, cards, foot: the foot is the sixth entry.
        list().performScrollToIndex(5)
        compose.waitForIdle()
        assertTrue(asked.toString(), asked.contains("more:Library"))
    }

    /** Empty, empty after a filter, failed with «Erneut versuchen», and the storage still loading. */
    @Test @Config(qualifiers = PHONE)
    fun theStatesShowInPlace() {
        show(full().copy(library = page(emptyList())))
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_empty_library_title)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        show(full().copy(library = page(emptyList()), filter = RecordingFilter.Shows))
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_emptyFilter)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        show(full().copy(running = Paged(Loadable.Failed(LoadError.Offline)), tab = RecordingsTab.Running))
        compose.onNode(hasText(s(R.string.app_state_retry))).performClick()
        show(RecordingsUiState(storage = Loadable.Failed(LoadError.Offline)))
        compose.onNode(hasText(s(R.string.app_state_retry))).performClick()
        assertEquals(listOf("retry", "retry"), asked)
    }

    /** H-l of the review of 7b: the cards of «Fertig» are lazy entries, one row of the grid each. */
    @Test @Config(qualifiers = PHONE)
    fun theCardsOfFinishedAreLazyRows() {
        show(full().copy(library = page((1..40).map { liveRecording(it) }, total = 40)))
        val index = compose.onNodeWithTag(RecordingsPageKeys.LIST).fetchSemanticsNode().config[androidx.compose.ui.semantics.SemanticsProperties.IndexForKey]
        assertTrue("row of rec-1", index("grid-Library-rec-1") >= 0)
        assertTrue("row of rec-39", index("grid-Library-rec-39") > index("grid-Library-rec-1"))
    }

    /** H9 of the design review of 7b: a typed search has «Löschen», which empties the text; an empty field has none. */
    @Test @Config(qualifiers = PHONE)
    fun aTypedSearchCanBeCleared() {
        show(full())
        assertTrue(compose.onAllNodes(hasTestTag(RecordingsPageKeys.SEARCH_CLEAR), useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        show(full().copy(text = "Tatort"))
        compose.onNodeWithTag(RecordingsPageKeys.SEARCH_CLEAR).assertContentDescriptionEquals(s(R.string.app_search_clear)).performClick()
        assertEquals("text:", asked.last())
    }
}
