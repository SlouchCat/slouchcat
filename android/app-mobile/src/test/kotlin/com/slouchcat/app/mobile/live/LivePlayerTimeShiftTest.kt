package com.slouchcat.app.mobile.live

import androidx.activity.ComponentActivity
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import org.robolectric.annotation.GraphicsMode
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
private const val SMALL_PHONE = "w360dp-h780dp"

private const val MINUTE = 60_000L

/** How close (sum over red, green, blue) a pixel is to the stripe colour of a gap. */
private const val STRIPE_NEAR = 60

/** The free inside of the ring of the arrows `Rew` and `Fwd`: a radius of 7 of 24, less the stroke. */
private const val RING_INSIDE = 0.5f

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
    private fun controls() {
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
        // On the picture when they fit, else under it: never across its edge.
        for (part in listOf(bar, pill)) {
            assertTrue("$part across the edge of $stage", part.top >= stage.bottom - 0.5f || part.bottom <= stage.bottom + 0.5f)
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
    fun uprightPhoneLargeFont() = controls()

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

    /**
     * Seventh addendum to question 37, point 4 (Z-4a): a tap on the paused pill goes back to live and
     * plays on, behind live and at the live edge («Pausiert · −0:00»). The pill is a button named
     * what it shows, at least 48 dp.
     */
    private fun tapOnThePausedPill(behind: Long, shown: String, said: String) {
        show(playing.copy(playing = false, shift = shift.copy(paused = true)), behind = behind)
        val text = s(R.string.live_player_pausedPill, shown)
        val pill = compose.onNode(hasTestTag(LivePlayerKeys.TO_LIVE) and hasText(text) and hasClickAction())
        pill.assertIsDisplayed()
        // Its name says where a tap leads (review M2, the web's `live.player.pausedLabel`).
        assertEquals(listOf(said), pill.fetchSemanticsNode().config[SemanticsProperties.ContentDescription])
        tag(LivePlayerKeys.LIVE).assertDoesNotExist()
        compose.assertEveryControlLabelledAndTappable()
        pill.performClick()
        assertEquals(listOf("live"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun aTapOnThePausedPillGoesBackToLive() = tapOnThePausedPill(
        3 * MINUTE + 10_000,
        "3:10",
        s(R.string.live_player_pausedLabel, s(R.string.live_player_pausedPill, "3:10"), spokenOffset(compose.activity.resources, 3 * MINUTE + 10_000)),
    )

    @Test @Config(qualifiers = PHONE)
    fun aTapOnThePausedPillAtTheEdgeGoesOnToo() = tapOnThePausedPill(0, "0:00", atTheEdge)

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun aTapOnThePausedPillAtTheEdgeAcross() = tapOnThePausedPill(0, "0:00", atTheEdge)

    /** At the edge there is no distance to say. */
    private val atTheEdge get() = "${s(R.string.live_player_pausedPill, "0:00")}, ${s(R.string.live_player_backToLive)}"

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

    // ---- Round 2 of the design review (H1, M1 to M3, N1, N2, N6 to N8) ----------------------------

    /** The programme ran before the tuning (a stub), the limit moved after two hours («ab … (höchstens 2 Std.)»). */
    private val programme = CHANNELS[1].copy(
        now = LiveProgrammeBrief(ref = "p-now", title = "Testsendung", start = START - 20 * MINUTE, stop = LIVE + 30 * MINUTE),
        next = LiveProgrammeBrief(ref = "p-next", title = "Spaetere Testsendung", start = LIVE + 30 * MINUTE),
    )

    /**
     * H1: the times stand under the full track, as in the mockup (`hpSeekHtml`); the track takes the
     * whole width but the stub, is at least 48 dp high (N1), every time is whole and «Position …»
     * names the time (N6); the dark ground of the bar holds the times (M1).
     */
    private fun fullTrack() {
        events.position = LivePosition(startMs = START, liveMs = LIVE, positionMs = LIVE - 12 * MINUTE, behindMs = 12 * MINUTE, moved = true)
        compose.setContent {
            SlouchcatTheme { LivePlayerScreen(playing.copy(shift = LiveShift(enabled = true, maxMinutes = 120)), ui.copy(nowNext = programme), null, events, now = { 0L }, screenReader = true) }
        }
        val root = compose.onRoot().fetchSemanticsNode().boundsInRoot
        val seek = bounds(tag(LivePlayerKeys.SEEK))
        with(compose.density) {
            assertTrue("the track is ${seek.width.toDp()} of ${root.width.toDp()}", seek.width >= root.width - 80.dp.toPx())
            assertTrue("the track is ${seek.height.toDp()} high", seek.height >= 48.dp.toPx() - 0.5f)
        }
        tag(LivePlayerKeys.STUB).assertExists()
        for (key in listOf(LivePlayerKeys.SINCE, LivePlayerKeys.LIVE_EDGE, LivePlayerKeys.STUB_TEXT)) {
            val part = bounds(tag(key))
            assertTrue("$key $part is not under the track $seek", part.top >= seek.bottom - 0.5f)
            assertWhole(tag(key))
        }
        assertWhole(tag(LivePlayerKeys.POSITION))
        // «Live 9:30 AM» is never broken.
        assertEquals(1, lines(LivePlayerKeys.LIVE_EDGE))
        val time = tag(LivePlayerKeys.POSITION).fetchSemanticsNode().config[SemanticsProperties.Text].joinToString { it.text }
        assertTrue("«$time»", time.startsWith(s(R.string.live_player_positionAt, "").trim()))
        // The dark ground holds the track, the times and the sign.
        val panel = bounds(tag(LivePlayerKeys.SHIFT_PANEL))
        for (key in listOf(LivePlayerKeys.SEEK, LivePlayerKeys.SINCE, LivePlayerKeys.LIVE_EDGE, LivePlayerKeys.TO_LIVE)) {
            val part = bounds(tag(key))
            assertTrue("$key $part outside the ground $panel", part.top >= panel.top - 0.5f && part.bottom <= panel.bottom + 0.5f)
        }
        // Nothing lies on the round buttons.
        assertTrue(seek.top >= bounds(tag(LivePlayerKeys.PAUSE)).bottom - 0.5f)
    }

    @Test @Config(qualifiers = PHONE)
    fun fullTrack412() = fullTrack()

    @Test @Config(qualifiers = PHONE, fontScale = 1.3f)
    fun fullTrack412At130() = fullTrack()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun fullTrack412At200() = fullTrack()

    @Test @Config(qualifiers = SMALL_PHONE)
    fun fullTrack360() = fullTrack()

    @Test @Config(qualifiers = SMALL_PHONE, fontScale = 1.3f)
    fun fullTrack360At130() = fullTrack()

    @Test @Config(qualifiers = SMALL_PHONE, fontScale = 2f)
    fun fullTrack360At200() = fullTrack()

    @Test @Config(qualifiers = PHONE_ACROSS, fontScale = 2f)
    fun fullTrackAcrossAt200() = fullTrack()

    /** N8: «seit 9:00» stays on one line on a small phone, at 130 % and at 200 %. */
    @Test @Config(qualifiers = SMALL_PHONE, fontScale = 1.3f)
    fun sinceStaysOnOneLineAt130() = sinceOnOneLine()

    @Test @Config(qualifiers = SMALL_PHONE, fontScale = 2f)
    fun sinceStaysOnOneLineAt200() = sinceOnOneLine()

    private fun sinceOnOneLine() {
        show()
        assertEquals(1, lines(LivePlayerKeys.SINCE))
        assertEquals(1, lines(LivePlayerKeys.LIVE_EDGE))
    }

    private fun lines(key: String): Int {
        val layout = mutableListOf<TextLayoutResult>()
        tag(key).fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        return layout.single().lineCount
    }

    /** M2: −10 and +10 carry the number in the arrow like the video player's; it says nothing twice. */
    @Test @Config(qualifiers = PHONE)
    fun theJumpButtonsCarryTheirNumber() {
        show()
        compose.onAllNodesWithTag(LivePlayerKeys.JUMP_NUMBER, useUnmergedTree = true).assertCountEquals(2)
        assertEquals(listOf(s(R.string.player_chrome_back10)), tag(LivePlayerKeys.BACK10).fetchSemanticsNode().config[SemanticsProperties.ContentDescription])
    }

    /**
     * The «10» lies inside the ring of its arrow, as in the video player (34 dp in 64 dp): the ring
     * of `Rew`/`Fwd` has a radius of 7 of 24, so the free inside is half the icon wide. The number
     * stays in it, centred, at 100 % and at 200 %. With the real graphics: the legacy one measures
     * no glyphs.
     */
    private fun numberInsideTheRing() {
        show()
        val icons = compose.onAllNodesWithTag(LivePlayerKeys.JUMP_ICON, useUnmergedTree = true).fetchSemanticsNodes().map { it.boundsInRoot }
        val numbers = compose.onAllNodesWithTag(LivePlayerKeys.JUMP_NUMBER, useUnmergedTree = true).fetchSemanticsNodes().map { it.boundsInRoot }
        assertEquals(2, icons.size)
        assertEquals(2, numbers.size)
        val tolerance = with(compose.density) { 1.5.dp.toPx() }
        for ((icon, number) in icons.zip(numbers)) {
            val inside = icon.width * RING_INSIDE
            assertTrue("the number $number is wider than the inside of the ring of $icon", number.width <= inside)
            assertTrue("the number $number is higher than the inside of the ring of $icon", number.height <= inside)
            assertTrue("the number $number is off the centre of $icon", abs(number.center.x - icon.center.x) <= tolerance && abs(number.center.y - icon.center.y) <= tolerance)
        }
    }

    @Test @Config(qualifiers = PHONE)
    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    fun theNumberLiesInsideTheRing() = numberInsideTheRing()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    fun theNumberLiesInsideTheRingAt200() = numberInsideTheRing()

    @Test @Config(qualifiers = PHONE_ACROSS)
    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    fun theNumberLiesInsideTheRingAcross() = numberInsideTheRing()

    /**
     * M3: across with a large font the banner of a switch lies on no round button, nor on the bar;
     * the controls name the channel instead while they show. The clock stands still, so the banner
     * of the switch is still due.
     */
    private fun bannerClear() {
        compose.mainClock.autoAdvance = false
        show(ui = ui.copy(nowNext = programme))
        compose.mainClock.advanceTimeBy(100)
        compose.onNode(hasText(s(R.string.live_player_title, CHANNELS[1].number.toString(), CHANNELS[1].name)) and isHeading()).assertExists()
        val banner = compose.onAllNodesWithTag(LivePlayerKeys.BANNER).fetchSemanticsNodes().map { it.boundsInRoot }
        for (key in listOf(LivePlayerKeys.BACK10, LivePlayerKeys.PAUSE, LivePlayerKeys.FORWARD10, LivePlayerKeys.SEEK, LivePlayerKeys.TO_LIVE)) {
            val part = bounds(tag(key))
            for (b in banner) assertFalse("the banner $b lies on $key $part", b.overlaps(part))
        }
        for (label in listOf(R.string.live_player_previousChannel, R.string.live_player_nextChannel)) {
            val part = bounds(compose.onNode(hasContentDescription(s(label)) and hasClickAction()))
            for (b in banner) assertFalse("the banner $b lies on $part", b.overlaps(part))
        }
    }

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun theBannerLiesOnNoButtonAcross() = bannerClear()

    @Test @Config(qualifiers = PHONE_ACROSS, fontScale = 2f)
    fun theBannerLiesOnNoButtonAcrossAt200() = bannerClear()

    /** N7: the sign says the distance once: its name is what it shows. */
    @Test @Config(qualifiers = PHONE)
    fun theSignSaysTheDistanceOnce() {
        show()
        val config = tag(LivePlayerKeys.TO_LIVE).fetchSemanticsNode().config
        val said = (config.getOrNull(SemanticsProperties.ContentDescription).orEmpty() + config.getOrNull(SemanticsProperties.Text).orEmpty().map { it.text }).joinToString(" ")
        assertEquals(s(R.string.live_player_shiftedPill, "12:30"), said)
    }

    /** N2: the stub before the limit is hatched like a gap of the guide. */
    @Test @Config(qualifiers = PHONE)
    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    fun theStubIsHatched() {
        show(ui = ui.copy(nowNext = programme))
        val bitmap = tag(LivePlayerKeys.STUB).captureToImage().asAndroidBitmap()
        val pixels = IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
        val stripe = GAP_STRIPE.toArgb()
        fun near(a: Int, b: Int) = abs(android.graphics.Color.red(a) - android.graphics.Color.red(b)) + abs(android.graphics.Color.green(a) - android.graphics.Color.green(b)) + abs(android.graphics.Color.blue(a) - android.graphics.Color.blue(b)) < STRIPE_NEAR
        val striped = pixels.count { near(it, stripe) }
        // Lines of the stripe colour on a calm ground, not one filled bar.
        assertTrue("$striped of ${pixels.size} pixels in the stripe colour", striped > 0 && striped < pixels.size / 2)
    }
}
