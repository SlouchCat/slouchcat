package com.slouchcat.app.mobile.live

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import androidx.compose.ui.text.TextLayoutResult
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LivePosition
import com.slouchcat.core.player.LiveShift
import com.slouchcat.core.player.LiveShiftRefusal
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import kotlin.math.abs

/** A phone on its side and a tablet upright, beside [PHONE] and [TABLET]. */
private const val PHONE_ACROSS = "w915dp-h412dp-land"
private const val TABLET_UPRIGHT = "w800dp-h1280dp"

private const val MINUTE = 60_000L

/** Tuned in 30 minutes before live (an invented instant). */
private const val START = 1_800_000_000_000L
private const val LIVE = START + 30 * MINUTE

/**
 * The time shift of LS-07 in the phone app (concept 28 stage 4: `14` 4.5 to 4.8, 5.10; rule 8,
 * `XScreenTest` of AK-L-296): with the session's own buffer the controls on the picture carry −10 s,
 * pause and +10 s between ◂ and ▸, the bar «Zeitversatz» to drag or tap, «seit …» and «Live …», the
 * sign «−12:30 · Zurück zu Live» and the time of the position; every control is labelled and at
 * least 48 dp, Back leaves the player. Upright and across, phone and tablet, and at 200 % font
 * without a time cut off. LD-10 as a sheet with «Bleiben» first; without a buffer none of it shows.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LivePlayerTimeShiftTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private class Events : LivePlayerEvents {
        val calls = mutableListOf<String>()
        val seeks = mutableListOf<Long>()
        var position: LivePosition? = null
        override fun onZap(direction: Int) { calls += "zap:$direction" }
        override fun onSelect(channel: LiveChannel) { calls += "select:${channel.id}" }
        override fun onRetry() { calls += "retry" }
        override fun onChooseList(list: LiveZapList) { calls += "list:$list" }
        override fun onBack() { calls += "back" }
        override fun onHome() { calls += "home" }
        override fun onTogglePause() { calls += "pause" }
        override fun onSeekBy(seconds: Int) { calls += "seekBy:$seconds" }
        override fun onSeekTo(dateMs: Long) {
            calls += "seekTo"
            seeks += dateMs
        }
        override fun onToLive() { calls += "live" }
        override fun onAnswer(switch: Boolean, askAgain: Boolean) { calls += "answer:$switch:$askAgain" }
        override fun position(): LivePosition? = position
    }

    private val events = Events()
    private val shift = LiveShift(enabled = true, maxMinutes = 60)
    private val playing = LiveState(channel = CHANNELS[1], list = CHANNELS, since = 0, picture = true, playing = true, shift = shift)
    private val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All, LiveZapList.Favorites), zap = CHANNELS, loading = false)

    /** [behind] milliseconds behind live. */
    private fun at(behind: Long) = LivePosition(startMs = START, liveMs = LIVE, positionMs = LIVE - behind, behindMs = behind, moved = false)

    private fun show(state: LiveState = playing, ui: LivePlayerUi = this.ui, behind: Long? = 12 * MINUTE + 30_000) {
        events.position = behind?.let(::at)
        compose.setContent {
            SlouchcatTheme { LivePlayerScreen(state, ui, null, events, now = { 0L }, screenReader = true) }
        }
    }

    /** The stage measures a second, silent copy of the controls (a large font): only the one drawn counts. */
    private fun tag(tag: String) = compose.onNodeWithTag(tag)

    private fun bounds(node: SemanticsNodeInteraction): Rect = node.fetchSemanticsNode().boundsInRoot

    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    /** The whole text is drawn: no line cut off, nothing ellipsized. */
    private fun assertWhole(node: SemanticsNodeInteraction) {
        val layout = mutableListOf<TextLayoutResult>()
        node.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        val text = layout.single()
        assertFalse("«${text.layoutInput.text}» is cut", text.multiParagraph.didExceedMaxLines || text.isLineEllipsized(text.lineCount - 1))
    }

    /** Every control of the time shift: reachable, labelled, at least 48 dp, and each does its one thing. */
    private fun controls(barBelow: Boolean = false) {
        show()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        tag(LivePlayerKeys.SEEK).assertIsDisplayed()
        // The bar is a slider «Zeitversatz» that says the time and the distance.
        val seek = tag(LivePlayerKeys.SEEK).fetchSemanticsNode().config
        assertEquals(listOf(s(R.string.live_player_seekBar)), seek[SemanticsProperties.ContentDescription])
        assertTrue(seek[SemanticsProperties.StateDescription].isNotBlank())
        compose.onNode(hasContentDescription(s(R.string.player_chrome_back10)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.player_pause)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.player_chrome_forward10)) and hasClickAction()).performClick()
        compose.onNode(hasTestTag(LivePlayerKeys.TO_LIVE) and hasClickAction()).performClick()
        // ◂ and ▸ stay beside them.
        compose.onNode(hasContentDescription(s(R.string.live_player_nextChannel)) and hasClickAction()).performClick()
        // The times beside the bar, never cut (also at 200 %).
        for (key in listOf(LivePlayerKeys.SINCE, LivePlayerKeys.LIVE_EDGE, LivePlayerKeys.POSITION)) assertWhole(tag(key))
        compose.onNode(hasText(s(R.string.live_player_shiftedPill, "12:30"))).assertExists()
        // Nothing of the controls lies on another or outside the picture; upright with a large font
        // the bar and the sign stand under the picture.
        val stage = bounds(tag(LivePlayerKeys.STAGE))
        val back = bounds(compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()))
        val pause = bounds(tag(LivePlayerKeys.PAUSE))
        val bar = bounds(tag(LivePlayerKeys.SEEK))
        val pill = bounds(tag(LivePlayerKeys.TO_LIVE))
        for (part in listOf(back, pause)) assertTrue("$part outside $stage", part.top >= stage.top - 0.5f && part.bottom <= stage.bottom + 0.5f)
        for (part in listOf(bar, pill)) {
            if (barBelow) assertTrue("$part not under $stage", part.top >= stage.bottom - 0.5f) else assertTrue("$part outside $stage", part.top >= stage.top - 0.5f && part.bottom <= stage.bottom + 0.5f)
        }
        assertTrue("pause $pause under back $back", pause.top >= back.bottom - 0.5f)
        assertTrue("bar $bar under pause $pause", bar.top >= pause.bottom - 0.5f)
        assertTrue("pill $pill under bar $bar", pill.top >= bar.bottom - 0.5f)
        // Back leaves the player.
        assertTrue(backLeaves())
        compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()).performClick()
        assertEquals(listOf("seekBy:-10", "pause", "seekBy:10", "live", "zap:1", "back"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun uprightPhone() = controls()

    @Test @Config(qualifiers = TABLET_UPRIGHT)
    fun uprightTablet() = controls()

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun acrossPhone() = controls()

    @Test @Config(qualifiers = TABLET)
    fun acrossTablet() = controls()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun uprightPhoneLargeFont() = controls(barBelow = true)

    @Test @Config(qualifiers = PHONE_ACROSS, fontScale = 2f)
    fun acrossPhoneLargeFont() = controls()

    @Test @Config(qualifiers = PHONE)
    fun uprightThePictureStaysSixteenToNine() = sixteenToNine()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun uprightThePictureStaysSixteenToNineWithALargeFont() = sixteenToNine()

    private fun sixteenToNine() {
        show()
        val stage = bounds(tag(LivePlayerKeys.STAGE))
        assertTrue("the stage is ${stage.width} x ${stage.height}", abs(stage.height - stage.width * 9f / 16f) <= 1f)
    }

    @Test @Config(qualifiers = PHONE)
    fun dragAndTapOnTheBarSeek() {
        show()
        // Dragged back from where it plays: a time before the position, inside the window.
        tag(LivePlayerKeys.SEEK).performTouchInput { swipeLeft(startX = right - 2f, endX = centerX) }
        compose.waitForIdle()
        assertEquals(listOf("seekTo"), events.calls)
        val dragged = events.seeks.single()
        assertTrue("dragged to $dragged", dragged in START..(LIVE - 12 * MINUTE))
        // A tap at the beginning: the limit.
        tag(LivePlayerKeys.SEEK).performTouchInput { click(centerLeft) }
        compose.waitForIdle()
        assertTrue("tapped to ${events.seeks.last()}", events.seeks.last() - START < MINUTE)
        // A screen reader sets the slider.
        tag(LivePlayerKeys.SEEK).performSemanticsAction(SemanticsActions.SetProgress) { it(0.5f) }
        assertEquals(START + 15 * MINUTE, events.seeks.last())
    }

    @Test @Config(qualifiers = PHONE)
    fun pausedSaysSoAndPlaysOn() {
        show(playing.copy(playing = false, shift = shift.copy(paused = true)), behind = 3 * MINUTE + 10_000)
        compose.onNode(hasText(s(R.string.live_player_pausedPill, "3:10"))).assertExists()
        compose.onNode(hasContentDescription(s(R.string.player_play)) and hasClickAction()).performClick()
        assertEquals(listOf("pause"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun atLiveThePillSaysLiveAndLeadsNowhere() {
        show(behind = 0)
        tag(LivePlayerKeys.LIVE).assertExists()
        tag(LivePlayerKeys.TO_LIVE).assertDoesNotExist()
    }

    /** Without a buffer (no right, or a server before 1.51.0): not one control of the time shift (AK-L-192). */
    private fun withoutABuffer(state: LiveState) {
        show(state, behind = null)
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        for (key in listOf(LivePlayerKeys.PAUSE, LivePlayerKeys.BACK10, LivePlayerKeys.FORWARD10, LivePlayerKeys.SEEK, LivePlayerKeys.TO_LIVE)) tag(key).assertDoesNotExist()
        compose.onNode(hasContentDescription(s(R.string.player_pause))).assertDoesNotExist()
        tag(LivePlayerKeys.LIVE).assertExists()
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutTheRightNothingOfTheTimeShiftShows() {
        withoutABuffer(playing.copy(shift = LiveShift(refusal = LiveShiftRefusal.NoRight)))
        tag(LivePlayerKeys.SHIFT_UNAVAILABLE).assertDoesNotExist()
    }

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun anOlderServerShowsThePlayerOfStage3() {
        withoutABuffer(playing.copy(shift = LiveShift()))
        tag(LivePlayerKeys.SHIFT_UNAVAILABLE).assertDoesNotExist()
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutRoomItSaysRewindingIsNotPossibleUpright() {
        withoutABuffer(playing.copy(shift = LiveShift(refusal = LiveShiftRefusal.Unavailable)))
        tag(LivePlayerKeys.SHIFT_UNAVAILABLE).assertExists()
        compose.onNode(hasText(s(R.string.live_errors_timeshiftUnavailable))).assertExists()
    }

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun withoutRoomItSaysRewindingIsNotPossibleAcross() {
        withoutABuffer(playing.copy(shift = LiveShift(refusal = LiveShiftRefusal.Unavailable)))
        tag(LivePlayerKeys.SHIFT_UNAVAILABLE).assertExists()
    }

    /** LD-10 as a sheet: the channel, the distance, «Nicht mehr fragen» on this device, «Bleiben» first. */
    private fun question() {
        var shown by mutableStateOf(ui.copy(question = CHANNELS[3]))
        events.position = at(12 * MINUTE)
        compose.setContent {
            SlouchcatTheme { LivePlayerScreen(playing, shown, null, events, now = { 0L }, screenReader = true) }
        }
        compose.onNode(hasText(s(R.string.live_zap_title, "4 ${CHANNELS[3].name}")) and isHeading()).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_zap_confirm, compose.activity.resources.getQuantityString(R.plurals.radio_player_shift_minutes, 12, 12)), substring = true)).assertExists()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        // «Bleiben» comes first.
        val stay = bounds(tag(LivePlayerKeys.STAY))
        val switch = bounds(tag(LivePlayerKeys.SWITCH))
        assertTrue(stay.left < switch.left || stay.top < switch.top)
        compose.onNode(hasTestTag(LivePlayerKeys.STAY) and hasClickAction()).performClick()
        compose.onNode(hasTestTag(LivePlayerKeys.DONT_ASK)).performClick()
        compose.onNode(hasTestTag(LivePlayerKeys.SWITCH) and hasClickAction()).performClick()
        assertEquals(listOf("answer:false:true", "answer:true:false"), events.calls)
        shown = ui
        compose.waitForIdle()
        tag(LivePlayerKeys.QUESTION).assertDoesNotExist()
    }

    @Test @Config(qualifiers = PHONE)
    fun theQuestionUprightPhone() = question()

    @Test @Config(qualifiers = TABLET)
    fun theQuestionAcrossTablet() = question()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theQuestionLargeFont() = question()
}
