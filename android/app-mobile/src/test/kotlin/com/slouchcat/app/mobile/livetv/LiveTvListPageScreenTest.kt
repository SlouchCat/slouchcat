package com.slouchcat.app.mobile.livetv

import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveTvState
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * «Fernsehen» without a picture (concept 32, E-M2, E-M12; rule 8): the list with the channel
 * watched last marked and nothing playing, the bar of «Fernsehen» at the bottom of a phone and as a
 * side column from 700 dp, every control labelled and at least 48 dp, at two widths and 200 % font.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvListPageScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = RecordedLiveTv()

    /** The list alone: channel 5 watched last, nothing chosen on the page. */
    private fun listPage() = LiveTvUi(
        list = ChannelList.Ready(CHANNELS, groupsOf(CHANNELS)),
        live = LiveTvState(),
        remembered = 5,
        listOnly = true,
    )

    private fun show(ui: LiveTvUi = listPage()) {
        compose.setContent { SlouchcatTheme { LiveTvScreen(ui, events, surface = {}, CLOCK, logo = { null }, LiveTvGuideUi(), RecordedGuide()) } }
        compose.waitForIdle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun checkPage() {
        show()
        assertTrue("no picture without a chosen channel", !exists(LiveTvKeys.PICTURE))
        assertTrue(exists(LiveTvListKeys.LAST_WATCHED))
        assertTrue(exists(LiveTvKeys.BAR))
        compose.assertEveryControlLabelledAndTappable()
        assertEquals("the list is on the screen", listOf(true), events.listShown)
    }

    @Test @Config(qualifiers = PHONE)
    fun theListAlonePhone() = checkPage()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theListAlonePhoneLargeFont() = checkPage()

    @Test @Config(qualifiers = TABLET)
    fun theListAloneTabletWithTheSideColumn() = checkPage()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun theListAloneTabletLargeFont() = checkPage()

    /** A tap on a line starts its channel; «Programm» in the bar and the button in the head open the guide; «Zurück» leaves. */
    @Test @Config(qualifiers = PHONE)
    fun theLineTheBarAndTheHeadAskTheirFeature() {
        show()
        compose.onNodeWithTag(LiveTvListKeys.row(5)).performClick()
        compose.onNode(androidx.compose.ui.test.hasContentDescription(s(R.string.liveTv_programme))).performClick()
        compose.onNode(androidx.compose.ui.test.hasContentDescription(s(R.string.liveTv_guide))).performClick()
        compose.onNode(androidx.compose.ui.test.hasContentDescription(s(R.string.common_back))).performClick()
        assertEquals(listOf("play:5", "guide", "guide", "back"), events.calls)
        compose.onNode(androidx.compose.ui.test.hasContentDescription(s(R.string.liveTv_title))).assertIsSelected()
    }

    /** E-M14: a chosen channel shows the picture over the list; the bar stays. */
    @Test @Config(qualifiers = PHONE)
    fun aChosenChannelShowsThePictureOverTheListAndTheBarStays() {
        show(readyUi())
        assertTrue(exists(LiveTvKeys.PICTURE))
        assertTrue(exists(LiveTvKeys.BAR))
    }
}
