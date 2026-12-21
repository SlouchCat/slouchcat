package com.slouchcat.app.mobile.livetv

import androidx.activity.ComponentActivity
import com.slouchcat.app.mobile.media.LocalMediaImageLoader
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.click
import androidx.compose.ui.test.percentOffset
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.test.swipeUp
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.reveal
import androidx.compose.ui.test.onFirst
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.player.LiveAudioTrack
import com.slouchcat.core.player.LiveGuideData
import com.slouchcat.core.player.LiveGuideAxis
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.LivePauseEnd
import com.slouchcat.core.player.LivePauseRefusal
import com.slouchcat.core.player.LiveTvError
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import androidx.compose.ui.unit.dp
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset
import java.util.Locale

/**
 * «Fernsehen» on the phone (concept 31, 11.2 and 11.5; rule 8): hochkant the picture above the
 * list, quer the picture over the whole screen with the list in a panel; two widths, 200 % font.
 * Every gesture has its button: a vertical swipe and «Vorheriger/Nächster Sender» switch the
 * channel, a tap shows the overlay; the overlay goes after 4 s; Back in the overlay leaves, the
 * system's Back first closes the panel; the messages offer «Nochmals» only where it helps; busy
 * slots offer the running channels; a channel the phone cannot play says so. Pause (package 7):
 * «Pause», «Fortsetzen» and «Zu Live» are buttons; behind live the lag stands instead of «LIVE»;
 * «Pausiert», «Pause-Speicher voll», the bound on a metered network and «Weiter geht es live».
 * Through the real NavHost: [LiveTvFeatureTest].
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    /** The proportions of the logos are kept per process: every test starts from logos never seen. */
    @org.junit.Before
    fun forgetLogos() = com.slouchcat.core.player.LiveLogoRatios.shared.clear()

    private val events = RecordedLiveTv()

    /** [screenReader]: the overlay stays, so every control can be checked without a clock. */
    private fun show(ui: LiveTvUi, screenReader: Boolean = true) = compose.setContent {
        SlouchcatTheme { LiveTvScreen(ui, events, surface = {}, CLOCK, logo = { null }, LiveTvGuideUi(), RecordedGuide(), screenReader = screenReader) }
    }

    /** The state written by a tap reaches the next frame (the looper is paused under Robolectric). */
    private fun frame() {
        ShadowLooper.idleMainLooper()
        compose.mainClock.advanceTimeBy(FRAME)
    }

    private fun back() = compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** A control by its name: an icon button names it in its description, a tool of the frame in its word. */
    private fun button(label: String) = compose.onNode((hasText(label) or hasContentDescription(label)) and hasClickAction())

    private fun noButton(label: String) = compose.onAllNodes((hasText(label) or hasContentDescription(label)) and hasClickAction()).fetchSemanticsNodes().isEmpty()

    private fun pictureAndList() {
        show(readyUi())
        compose.onNodeWithTag(LiveTvKeys.PICTURE).assertIsDisplayed()
        compose.onNodeWithTag(LiveTvListKeys.LIST).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.liveTv_live)).assertIsDisplayed()
        // Hochkant the list stands below the picture: no button for it.
        assertTrue(noButton(s(R.string.liveTv_channelList)))
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithContentDescription(s(R.string.liveTv_nextChannel)).performClick()
        compose.onNodeWithContentDescription(s(R.string.liveTv_previousChannel)).performClick()
        compose.onNodeWithTag(LiveTvKeys.PICTURE).performTouchInput { swipeUp() }
        compose.onNodeWithTag(LiveTvKeys.PICTURE).performTouchInput { swipeDown() }
        compose.onNodeWithText("ZDF").performClick()
        compose.onNodeWithContentDescription(s(R.string.common_back)).performClick()
        assertEquals(listOf("step:1", "step:-1", "step:1", "step:-1", "play:5", "back"), events.calls)
        // Hochkant the list is always on the screen: now and next follow (11.1).
        assertEquals(listOf(true), events.listShown)
    }

    @Test @Config(qualifiers = PHONE)
    fun pictureAndListPhone() = pictureAndList()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun pictureAndListPhoneLargeFont() = pictureAndList()

    private fun fullScreen() {
        show(readyUi())
        assertTrue(!exists(LiveTvListKeys.LIST))
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithTag(LiveTvKeys.PICTURE).performTouchInput { swipeUp() }
        // The list opens in a panel over the picture, and the frame steps back; the system's Back closes it first.
        button(s(R.string.liveTv_channelList)).performClick()
        compose.onNodeWithTag(LiveTvKeys.PANEL).assertIsDisplayed()
        assertTrue(!exists(LiveTvKeys.OVERLAY))
        compose.assertEveryControlLabelledAndTappable()
        back()
        compose.waitForIdle()
        assertTrue(!exists(LiveTvKeys.PANEL))
        assertTrue(exists(LiveTvKeys.OVERLAY))
        // A line plays its channel and closes the panel; «Schliessen» closes it, too.
        button(s(R.string.liveTv_channelList)).performClick()
        compose.onNodeWithText("n-tv").performClick()
        assertTrue(!exists(LiveTvKeys.PANEL))
        button(s(R.string.liveTv_channelList)).performClick()
        compose.onNodeWithContentDescription(s(R.string.common_close)).performClick()
        assertTrue(!exists(LiveTvKeys.PANEL))
        compose.onNodeWithContentDescription(s(R.string.common_back)).performClick()
        assertEquals(listOf("step:1", "play:7", "back"), events.calls)
        // Quer the list shows only while its panel is open.
        assertEquals(listOf(false, true, false, true, false, true, false), events.listShown)
    }

    @Test @Config(qualifiers = TABLET)
    fun fullScreenTablet() = fullScreen()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun fullScreenTabletLargeFont() = fullScreen()

    /** A phone turned: the picture fills the screen as on a tablet. */
    @Test @Config(qualifiers = "w915dp-h412dp-land")
    fun aTurnedPhoneShowsThePictureOverTheWholeScreen() = fullScreen()

    @Test @Config(qualifiers = PHONE)
    fun theOverlayGoesAfterFourSecondsAndATapBringsItBack() {
        compose.mainClock.autoAdvance = false
        show(readyUi(), screenReader = false)
        compose.mainClock.advanceTimeByFrame()
        assertTrue(exists(LiveTvKeys.OVERLAY))
        compose.mainClock.advanceTimeBy(OVERLAY_MS + FRAME)
        assertTrue(!exists(LiveTvKeys.OVERLAY))
        // The frame fades out as the video player's does; then nothing of it is left on the picture.
        compose.mainClock.advanceTimeBy(FADE)
        assertTrue(noButton(s(R.string.liveTv_pause)))
        // A tap on the picture beside the buttons of the middle row brings it back.
        compose.onNodeWithTag(LiveTvKeys.PICTURE).performTouchInput { click(percentOffset(0.05f, 0.5f)) }
        frame()
        assertTrue(exists(LiveTvKeys.OVERLAY))
        // A second tap hides it again.
        compose.onNodeWithTag(LiveTvKeys.PICTURE).performTouchInput { click(percentOffset(0.05f, 0.5f)) }
        frame()
        assertTrue(!exists(LiveTvKeys.OVERLAY))
        assertTrue(events.calls.isEmpty())
    }

    /** N10: TalkBack switched on while the screen shows: from then on the overlay stays. */
    @Test @Config(qualifiers = PHONE)
    fun aScreenReaderSwitchedOnLaterHoldsTheOverlay() {
        compose.mainClock.autoAdvance = false
        compose.setContent {
            SlouchcatTheme { LiveTvScreen(readyUi(), events, surface = {}, CLOCK, logo = { null }, LiveTvGuideUi(), RecordedGuide()) }
        }
        compose.mainClock.advanceTimeByFrame()
        assertTrue(exists(LiveTvKeys.OVERLAY))
        val manager = compose.activity.getSystemService(android.view.accessibility.AccessibilityManager::class.java)
        compose.runOnUiThread { org.robolectric.Shadows.shadowOf(manager).setTouchExplorationEnabled(true) }
        frame()
        compose.mainClock.advanceTimeBy(OVERLAY_MS + FRAME)
        compose.mainClock.advanceTimeBy(FADE)
        assertTrue(exists(LiveTvKeys.OVERLAY))
    }

    private fun bounds(tag: String) = compose.onNodeWithTag(tag).fetchSemanticsNode().boundsInRoot

    /*
     * The tests below measure real text (native graphics): the default mode of Robolectric gives
     * every glyph a width of one pixel.
     */

    /**
     * Hochkant the frame holds its place while hidden: showing and hiding it moves neither the
     * picture nor the list below ([tap]: hide it by a tap, as while paused, instead of the 4 s).
     */
    private fun frameMovesNothing(ui: LiveTvUi, tap: Boolean) {
        compose.mainClock.autoAdvance = false
        show(ui, screenReader = false)
        compose.mainClock.advanceTimeByFrame()
        assertTrue(exists(LiveTvKeys.OVERLAY))
        val picture = bounds(LiveTvKeys.PICTURE)
        val list = bounds(LiveTvListKeys.LIST)
        if (tap) {
            compose.onNodeWithTag(LiveTvKeys.PICTURE).performTouchInput { click(percentOffset(0.05f, 0.5f)) }
            frame()
        } else {
            compose.mainClock.advanceTimeBy(OVERLAY_MS + FRAME)
        }
        compose.mainClock.advanceTimeBy(FADE)
        assertTrue(!exists(LiveTvKeys.OVERLAY))
        assertEquals(picture, bounds(LiveTvKeys.PICTURE))
        assertEquals(list, bounds(LiveTvListKeys.LIST))
        compose.onNodeWithTag(LiveTvKeys.PICTURE).performTouchInput { click(percentOffset(0.05f, 0.5f)) }
        frame()
        compose.mainClock.advanceTimeBy(FADE)
        assertTrue(exists(LiveTvKeys.OVERLAY))
        assertEquals(picture, bounds(LiveTvKeys.PICTURE))
        assertEquals(list, bounds(LiveTvListKeys.LIST))
        assertTrue(events.calls.isEmpty())
    }

    private fun behindUi() = pausedUi().let { it.copy(live = it.live.copy(paused = false, playing = true)) }

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test @Config(qualifiers = PHONE)
    fun theFrameMovesNothingPhone() = frameMovesNothing(readyUi(), tap = false)

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theFrameMovesNothingPhoneLargeFont() = frameMovesNothing(readyUi(), tap = false)

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test @Config(qualifiers = NARROW)
    fun theFrameMovesNothingBehindLiveOnANarrowPhone() = frameMovesNothing(behindUi(), tap = false)

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theFrameMovesNothingWhilePausedLargeFont() = frameMovesNothing(pausedUi(), tap = true)

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test @Config(qualifiers = NARROW, fontScale = 2f)
    fun theFrameMovesNothingWhilePausedOnANarrowPhoneLargeFont() = frameMovesNothing(pausedUi(), tap = true)

    /**
     * Behind live on a narrow phone the lag goes below the name: a long name stays readable beside
     * the widest logo the frame allows (96 dp at 48 dp high), which stands before both lines. At
     * 100 % it spans the name's line and the lag's; at 200 % the lines grow past it.
     */
    private fun aLongNameStaysReadable(spansBothLines: Boolean) {
        val long = channel(3, "Schweizer Radio und Fernsehen 1 HD", 1, HAUPT)
        val ui = behindUi().copy(list = readyUi(channels = listOf(long) + CHANNELS.drop(1)).list)
        val loader = shapedLogos(compose.activity)
        compose.setContent {
            SlouchcatTheme {
                CompositionLocalProvider(LocalMediaImageLoader provides loader) {
                    LiveTvScreen(ui, events, surface = {}, CLOCK, logo = { ShapedLogo(600, 100) }, LiveTvGuideUi(), RecordedGuide(), screenReader = true)
                }
            }
        }
        val frameLogo = hasTestTag(LiveTvProgrammeKeys.LOGO) and hasAnyAncestor(hasTestTag(LiveTvKeys.OVERLAY))
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            compose.onAllNodes(frameLogo, useUnmergedTree = true).fetchSemanticsNodes().singleOrNull()
                ?.let { with(compose.density) { it.size.width.toDp() } }?.let { it >= 95.dp } == true
        }
        compose.onNodeWithText(s(R.string.liveTv_behindLive, "0:12")).assertIsDisplayed()
        val logo = compose.onNode(frameLogo, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val name = compose.onNodeWithTag(LiveTvKeys.NAME, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val lag = compose.onNodeWithText(s(R.string.liveTv_behindLive, "0:12"), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        with(compose.density) {
            assertEquals(96f, Math.round(logo.width.toDp().value).toFloat())
            assertEquals(48f, Math.round(logo.height.toDp().value).toFloat())
            val width = name.width.toDp()
            assertTrue("name $width wide", width >= 96.dp)
        }
        assertTrue("logo before the name", logo.right <= name.left)
        assertTrue("logo before the lag", logo.right <= lag.left)
        if (spansBothLines) {
            assertTrue("logo $logo spans the name $name", logo.top <= name.center.y && logo.bottom >= name.center.y)
            assertTrue("logo $logo spans the lag $lag", logo.top <= lag.center.y && logo.bottom >= lag.center.y)
        }
        compose.assertEveryControlLabelledAndTappable()
    }

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test @Config(qualifiers = NARROW)
    fun aLongNameStaysReadableBehindLive() = aLongNameStaysReadable(spansBothLines = true)

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test @Config(qualifiers = NARROW, fontScale = 2f)
    fun aLongNameStaysReadableBehindLiveLargeFont() = aLongNameStaysReadable(spansBothLines = false)

    /** While a channel loads the spinner has a slot of its own: both channel buttons keep their size at 200 %. */
    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun whileLoadingTheChannelButtonsKeepTheirSizeLargeFont() {
        show(readyUi(playing = false).let { it.copy(live = it.live.copy(loading = true)) })
        compose.onNodeWithText(s(R.string.liveTv_loading)).assertIsDisplayed()
        for (label in listOf(R.string.liveTv_previousChannel, R.string.liveTv_nextChannel)) {
            val box = button(s(label)).fetchSemanticsNode().boundsInRoot
            with(compose.density) {
                assertTrue("${s(label)} ${box.width.toDp()} x ${box.height.toDp()}", box.width.toDp() >= 63.5.dp && box.height.toDp() >= 63.5.dp)
            }
        }
        compose.assertEveryControlLabelledAndTappable()
    }

    @Test @Config(qualifiers = PHONE)
    fun whileThePictureIsMissingTheOverlayStaysAndTheHintShows() {
        compose.mainClock.autoAdvance = false
        show(readyUi(playing = false).let { it.copy(live = it.live.copy(loading = true)) }, screenReader = false)
        compose.mainClock.advanceTimeBy(OVERLAY_MS + FRAME)
        assertTrue(exists(LiveTvKeys.OVERLAY))
        compose.onNodeWithText(s(R.string.liveTv_loading)).assertExists()
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_live))).fetchSemanticsNodes().isEmpty())
    }

    @Test @Config(qualifiers = PHONE)
    fun aDisturbedChannelOffersRetryAndTheOtherChannels() {
        show(readyUi(error = LiveTvError.Disturbed))
        compose.onNodeWithText(s(R.string.liveTv_disturbed)).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithText(s(R.string.liveTv_retry)).performClick()
        compose.onNodeWithContentDescription(s(R.string.liveTv_nextChannel)).performClick()
        assertEquals(listOf("retry", "step:1"), events.calls)
    }

    @Test @Config(qualifiers = TABLET)
    fun aLimitHoldsForEveryChannelWithoutRetry() {
        show(readyUi(error = LiveTvError.StreamLimit))
        compose.onNodeWithText(s(R.string.player_streamLimit_title)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.player_streamLimit_bodyUnknown)).assertIsDisplayed()
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_retry))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasContentDescription(s(R.string.liveTv_nextChannel))).fetchSemanticsNodes().isEmpty())
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithContentDescription(s(R.string.common_back)).performClick()
        assertEquals(listOf("back"), events.calls)
    }

    /** 11.5: busy slots name the channels that run without a new slot; each plays at a tap. */
    private fun slotsBusy() {
        show(readyUi(error = LiveTvError.SlotsBusy, running = listOf(5, 7)))
        compose.onNodeWithText(s(R.string.liveTv_slotsBusyWatch)).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        // The message comes first on the page; hochkant the list below it names the channel, too.
        compose.reveal(compose.onAllNodes(hasText("ZDF")).onFirst()).performClick()
        compose.reveal(compose.onNode(hasText(s(R.string.liveTv_retry)))).performClick()
        assertEquals(listOf("play:5", "retry"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun busySlotsOfferTheRunningChannelsPhone() = slotsBusy()

    @Test @Config(qualifiers = TABLET)
    fun busySlotsOfferTheRunningChannelsTablet() = slotsBusy()

    @Test @Config(qualifiers = "w915dp-h412dp-land", fontScale = 2f)
    fun busySlotsOfferTheRunningChannelsOnATurnedPhoneAtLargeFont() = slotsBusy()

    /** 11.4: a channel this phone cannot play says so without «Nochmals»; the other channels stay a swipe away. */
    @Test @Config(qualifiers = PHONE)
    fun aChannelThePhoneCannotPlaySaysSoWithoutRetry() {
        show(readyUi(error = LiveTvError.NotPlayable))
        compose.onNodeWithText(s(R.string.liveTv_notPlayable)).assertIsDisplayed()
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_retry))).fetchSemanticsNodes().isEmpty())
        compose.onNodeWithContentDescription(s(R.string.liveTv_nextChannel)).performClick()
        assertEquals(listOf("step:1"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun tooManyConversionsOfferRetry() {
        show(readyUi(error = LiveTvError.ConversionsBusy))
        compose.onNodeWithText(s(R.string.liveTv_conversionsBusy)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.liveTv_retry)).assertIsDisplayed()
    }

    @Test @Config(qualifiers = PHONE)
    fun theTestModeSaysSoWithoutRetry() {
        show(readyUi(error = LiveTvError.Sandbox))
        compose.onNodeWithText(s(R.string.errors_code_sandbox)).assertExists()
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_retry))).fetchSemanticsNodes().isEmpty())
    }

    @Test @Config(qualifiers = PHONE)
    fun whileTheListLoadsTheBarLeadsBackAndTheHintComesAfterASecond() {
        compose.mainClock.autoAdvance = false
        show(LiveTvUi())
        compose.mainClock.advanceTimeByFrame()
        compose.onNodeWithText(s(R.string.liveTv_title)).assertExists()
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_loading))).fetchSemanticsNodes().isEmpty())
        compose.mainClock.advanceTimeBy(1_000L + FRAME)
        compose.onNodeWithText(s(R.string.liveTv_loading)).assertExists()
        compose.onNodeWithContentDescription(s(R.string.common_back)).performClick()
        assertEquals(listOf("back"), events.calls)
    }

    private fun states(list: ChannelList, text: Int, retry: Boolean) {
        show(LiveTvUi(list = list))
        compose.onNodeWithText(s(text)).assertIsDisplayed()
        assertEquals(retry, compose.onAllNodes(hasText(s(R.string.liveTv_retry))).fetchSemanticsNodes().isNotEmpty())
        compose.assertEveryControlLabelledAndTappable()
    }

    /** No channel listed although the profile may watch (away from home only «Nur im Heimnetz» channels): one sentence, the way back. */
    private fun noChannel() {
        states(ChannelList.NoChannel, R.string.liveTv_noChannelHere, retry = false)
        compose.onNodeWithContentDescription(s(R.string.common_back)).performClick()
        assertEquals(listOf("back"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun noChannelSaysSo() = noChannel()

    @Test @Config(qualifiers = "w915dp-h412dp-land", fontScale = 2f)
    fun noChannelSaysSoOnATurnedPhoneAtLargeFont() = noChannel()

    @Test @Config(qualifiers = TABLET)
    fun aProfileWithoutTheRightGetsItsMessageWithoutRetry() = states(ChannelList.NotAllowed, R.string.liveTv_notAllowed, retry = false)

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun aListThatDidNotComeOffersRetry() {
        states(ChannelList.Failed, R.string.liveTv_disturbed, retry = true)
        compose.onNodeWithText(s(R.string.liveTv_retry)).performClick()
        assertEquals(listOf("retry"), events.calls)
    }

    private fun pausedUi(end: LivePauseEnd? = null) = readyUi(playing = false).let {
        it.copy(live = it.live.copy(paused = true, behind = true, behindMs = 12_000, pauseEnd = end))
    }

    private fun none(text: String) = compose.onAllNodes(hasText(text)).fetchSemanticsNodes().isEmpty()

    /** 12: at the live edge «Pause» stands between the channel buttons, no «Zu Live». */
    private fun pauseAtTheLiveEdge() {
        show(readyUi())
        compose.onNodeWithText(s(R.string.liveTv_live)).assertIsDisplayed()
        assertTrue(none(s(R.string.liveTv_toLive)))
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithContentDescription(s(R.string.liveTv_pause)).performClick()
        assertEquals(listOf("playPause"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun pauseAtTheLiveEdgePhone() = pauseAtTheLiveEdge()

    @Test @Config(qualifiers = TABLET)
    fun pauseAtTheLiveEdgeTablet() = pauseAtTheLiveEdge()

    /** Paused: the lag instead of «LIVE», «Pausiert», «Fortsetzen», «Zu Live». */
    private fun paused() {
        show(pausedUi())
        compose.onNodeWithText(s(R.string.liveTv_behindLive, "0:12")).assertIsDisplayed()
        assertTrue(none(s(R.string.liveTv_live)))
        compose.onNodeWithText(s(R.string.liveTv_paused)).assertIsDisplayed()
        assertTrue(none(s(R.string.liveTv_pauseBufferFull)))
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithContentDescription(s(R.string.liveTv_resume)).performClick()
        compose.onNodeWithText(s(R.string.liveTv_toLive)).performClick()
        // The channel buttons stay: another channel discards the pause.
        compose.onNodeWithContentDescription(s(R.string.liveTv_nextChannel)).performClick()
        assertEquals(listOf("playPause", "live", "step:1"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun aPauseShowsItsStateAndItsButtonsPhone() = paused()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun aPauseShowsItsStateAndItsButtonsPhoneLargeFont() = paused()

    @Test @Config(qualifiers = TABLET)
    fun aPauseShowsItsStateAndItsButtonsTablet() = paused()

    @Test @Config(qualifiers = "w915dp-h412dp-land", fontScale = 2f)
    fun aPauseShowsItsStateAndItsButtonsOnATurnedPhoneAtLargeFont() = paused()

    /** 409 `live_pause_unavailable`: the reason of the server, the picture plays on live with «Pause». */
    private fun refused() {
        val ui = mutableStateOf(readyUi())
        compose.setContent {
            SlouchcatTheme { LiveTvScreen(ui.value, events, surface = {}, CLOCK, logo = { null }, LiveTvGuideUi(), RecordedGuide(), screenReader = true) }
        }
        for (reason in LivePauseRefusal.entries) {
            ui.value = readyUi().let { it.copy(live = it.live.copy(refused = reason)) }
            compose.waitForIdle()
            val text = when (reason) {
                LivePauseRefusal.Off -> R.string.liveTv_pauseRefused_off
                LivePauseRefusal.Full -> R.string.liveTv_pauseRefused_full
                LivePauseRefusal.Unusable -> R.string.liveTv_pauseRefused_unusable
                LivePauseRefusal.Limit -> R.string.liveTv_pauseRefused_limit
            }
            compose.onNodeWithText(s(text)).assertIsDisplayed()
            compose.onNodeWithText(s(R.string.liveTv_live)).assertIsDisplayed()
            compose.onNodeWithContentDescription(s(R.string.liveTv_pause)).assertIsDisplayed()
            assertTrue(none(s(R.string.liveTv_toLive)))
            compose.assertEveryControlLabelledAndTappable()
        }
    }

    @Test @Config(qualifiers = PHONE)
    fun aRefusedPauseNamesItsReasonPhone() = refused()

    @Test @Config(qualifiers = "w915dp-h412dp-land", fontScale = 2f)
    fun aRefusedPauseNamesItsReasonOnATurnedPhoneAtLargeFont() = refused()

    /** A pause the server holds says nothing of a refusal or of the source. */
    @Test @Config(qualifiers = PHONE)
    fun aPauseThatHoldsNamesNoProblem() {
        show(pausedUi())
        assertTrue(none(s(R.string.liveTv_pauseRefused_off)))
        assertTrue(none(s(R.string.liveTv_pauseSourceLost)))
        assertTrue(none(s(R.string.liveTv_pauseBufferFull)))
    }

    /** `end: source`: the stored part still plays, then live; the hint says so. */
    @Test @Config(qualifiers = PHONE)
    fun aSourceThatChangedInThePauseSaysSo() {
        show(pausedUi(end = LivePauseEnd.Source))
        compose.onNodeWithText(s(R.string.liveTv_pauseSourceLost)).assertIsDisplayed()
        assertTrue(none(s(R.string.liveTv_pauseBufferFull)))
        compose.onNodeWithContentDescription(s(R.string.liveTv_resume)).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
    }

    /** The pause was gone when the stream came back (a server restart): live, with the hint. */
    @Test @Config(qualifiers = PHONE)
    fun aLostPauseSaysSoAndPlaysLive() {
        show(readyUi().let { it.copy(live = it.live.copy(pauseLost = true)) })
        compose.onNodeWithText(s(R.string.liveTv_pauseExpired)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.liveTv_live)).assertIsDisplayed()
        assertTrue(none(s(R.string.liveTv_toLive)))
    }

    @Test @Config(qualifiers = PHONE)
    fun aFullStoreSaysSoAndResumePlaysTheKeptPart() {
        show(pausedUi(end = LivePauseEnd.Full))
        compose.onNodeWithText(s(R.string.liveTv_pauseBufferFull)).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithContentDescription(s(R.string.liveTv_resume)).performClick()
        assertEquals(listOf("playPause"), events.calls)
    }

    /** Behind live and playing: the lag, «Pause» again, «Zu Live»; no «Pausiert». */
    @Test @Config(qualifiers = TABLET)
    fun behindLiveThePictureRunsWithTheLagAndGoLive() {
        show(pausedUi().let { it.copy(live = it.live.copy(paused = false, playing = true)) })
        compose.onNodeWithText(s(R.string.liveTv_behindLive, "0:12")).assertIsDisplayed()
        assertTrue(none(s(R.string.liveTv_live)))
        assertTrue(none(s(R.string.liveTv_paused)))
        compose.onNodeWithContentDescription(s(R.string.liveTv_pause)).performClick()
        compose.onNodeWithText(s(R.string.liveTv_toLive)).performClick()
        assertEquals(listOf("playPause", "live"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun afterTheKeptPartTheHintSaysItGoesOnLive() {
        show(readyUi().let { it.copy(live = it.live.copy(backToLive = true)) })
        compose.onNodeWithText(s(R.string.liveTv_pauseToLive)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.liveTv_live)).assertIsDisplayed()
        assertTrue(none(s(R.string.liveTv_toLive)))
    }

    @Test @Config(qualifiers = PHONE)
    fun whilePausedTheOverlayStays() {
        compose.mainClock.autoAdvance = false
        show(pausedUi(), screenReader = false)
        compose.mainClock.advanceTimeBy(OVERLAY_MS + FRAME)
        assertTrue(exists(LiveTvKeys.OVERLAY))
        compose.onNodeWithContentDescription(s(R.string.liveTv_resume)).assertExists()
    }

    /** N2: another app took the sound: the picture stands without a pause, «Fortsetzen» plays it on. */
    @Test @Config(qualifiers = PHONE)
    fun aPictureTheSystemSilencedOffersToPlayOn() {
        show(readyUi(playing = false).let { it.copy(live = it.live.copy(silenced = true)) })
        assertTrue(none(s(R.string.liveTv_paused)))
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithContentDescription(s(R.string.liveTv_resume)).performClick()
        assertEquals(listOf("playPause"), events.calls)
    }

    /** Over a message there is nothing to pause. */
    @Test @Config(qualifiers = PHONE)
    fun aMessageOffersNoPause() {
        show(readyUi(error = LiveTvError.Disturbed))
        assertTrue(compose.onAllNodes(hasContentDescription(s(R.string.liveTv_pause))).fetchSemanticsNodes().isEmpty())
        assertTrue(none(s(R.string.liveTv_toLive)))
    }

    private fun brief(title: String, start: String, end: String) =
        LiveProgrammeBrief(title, Instant.parse(start).atOffset(ZoneOffset.UTC), Instant.parse(end).atOffset(ZoneOffset.UTC))

    private val programmed = listOf(
        CHANNELS[0].copy(now = brief("Tagesschau", "2026-12-11T19:30:00Z", "2026-12-11T20:00:00Z"), next = brief("Krimi", "2026-12-11T20:00:00Z", "2026-12-11T21:30:00Z")),
    ) + CHANNELS.drop(1)

    private fun time(utc: String) = LiveGuideTimes.time(Instant.parse(utc), CLOCK.zone, compose.activity.resources.configuration.locales[0])

    /** 11.5: «Jetzt» with its times and progress and «Danach» in the overlay and in the line of the list; nothing where there is no data. */
    private fun nowAndNext() {
        show(readyUi(channels = programmed))
        val separator = s(R.string.format_separator)
        val now = s(R.string.liveTv_now) + separator + "Tagesschau" + separator + s(R.string.liveTv_times, time("2026-12-11T19:30:00Z"), time("2026-12-11T20:00:00Z"))
        val next = s(R.string.liveTv_next) + separator + time("2026-12-11T20:00:00Z") + separator + "Krimi"
        val list = if (exists(LiveTvListKeys.LIST)) 1 else 0
        // The frame (variant A): «Jetzt · Tagesschau» below the name, start and end beside the course, «Danach» below it.
        val frame = hasAnyAncestor(hasTestTag(LiveTvKeys.OVERLAY))
        compose.onNode(hasText(s(R.string.liveTv_now) + separator + "Tagesschau") and frame, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasText(time("2026-12-11T19:30:00Z")) and frame, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasText(time("2026-12-11T20:00:00Z")) and frame, useUnmergedTree = true).assertIsDisplayed()
        assertEquals(list, compose.onAllNodes(hasText(now), useUnmergedTree = true).fetchSemanticsNodes().size)
        assertEquals(list + 1, compose.onAllNodes(hasText(next), useUnmergedTree = true).fetchSemanticsNodes().size)
        assertEquals(list + 1, compose.onAllNodes(hasContentDescription(s(R.string.liveTv_progress, "Tagesschau")), useUnmergedTree = true).fetchSemanticsNodes().size)
        // The course is no seek bar: nothing to drag, nothing to tap.
        val course = compose.onNode(hasContentDescription(s(R.string.liveTv_progress, "Tagesschau")) and frame, useUnmergedTree = true).fetchSemanticsNode().config
        assertTrue(SemanticsActions.SetProgress !in course && SemanticsActions.OnClick !in course)
        // The list and the frame do not say «Keine Programmdaten» for ZDF and n-tv: they say nothing.
        assertTrue(none(s(R.string.liveTv_noGuide)))
        compose.assertEveryControlLabelledAndTappable()
        button(s(R.string.liveTv_guide)).performClick()
        assertEquals(listOf("guide"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun nowAndNextShowInTheOverlayAndTheListPhone() = nowAndNext()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun nowAndNextShowInTheOverlayAndTheListPhoneLargeFont() = nowAndNext()

    @Test @Config(qualifiers = TABLET)
    fun nowAndNextShowInTheOverlayTablet() = nowAndNext()

    /** Quer the guide opens from the panel, too; «Diesen Sender schauen» watches over the whole picture, Back leads to the panel. */
    @Test @Config(qualifiers = TABLET)
    fun theGuideFromThePanelWatchesOverTheWholePicture() {
        val from = LiveGuideTimes.slotStart(CLOCK.now, CLOCK.zone)
        val ready = LiveTvGuideUi(
            GuideState.Ready(LiveGuideData(from, from.plus(Duration.ofHours(6))).rows(CHANNELS)),
            LiveGuideAxis.of(from, null), CLOCK.now, CLOCK.zone, row = 1, time = CLOCK.now,
        )
        var guide by mutableStateOf(LiveTvGuideUi())
        val guideEvents = object : LiveTvGuideEvents by RecordedGuide() {
            override fun onWatch(channelId: Long) {
                events.calls += "watch:$channelId"
                guide = LiveTvGuideUi()
            }

            override fun onClose() {
                events.calls += "close"
                guide = LiveTvGuideUi()
            }
        }
        compose.setContent {
            SlouchcatTheme { LiveTvScreen(readyUi(), events, surface = {}, CLOCK, logo = { null }, guide, guideEvents, screenReader = true) }
        }
        button(s(R.string.liveTv_channelList)).performClick()
        compose.onNode(hasContentDescription(s(R.string.liveTv_guide)) and hasAnyAncestor(hasTestTag(LiveTvKeys.PANEL))).performClick()
        guide = ready
        compose.waitForIdle()
        compose.onNodeWithTag(LiveTvGuideKeys.GUIDE).assertIsDisplayed()
        back()
        compose.waitForIdle()
        // Back closes the guide only: the panel is there again.
        assertTrue(exists(LiveTvKeys.PANEL))
        guide = ready
        compose.waitForIdle()
        compose.onNodeWithText(s(R.string.liveTv_watchChannel)).performClick()
        compose.waitForIdle()
        assertTrue(!exists(LiveTvKeys.PANEL))
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertEquals(listOf("guide", "close", "watch:5"), events.calls)
    }

    /** 21.6: «Tonspur» only with two tracks or more; the sheet of the player names them and a choice closes it. */
    private fun audio() {
        show(readyUi().copy(audio = listOf(LiveAudioTrack("de", null, 2, selected = true), LiveAudioTrack("en", "Original", 6))))
        compose.assertEveryControlLabelledAndTappable()
        button(s(R.string.liveTv_audioTrack)).performClick()
        compose.waitForIdle()
        compose.onNode(hasText(Locale.GERMAN.getDisplayLanguage(Locale.ENGLISH))).assertIsSelected()
        compose.onNode(hasText(Locale.ENGLISH.getDisplayLanguage(Locale.ENGLISH))).performClick()
        compose.waitForIdle()
        assertEquals(listOf("audio:1"), events.calls)
        assertTrue(none(Locale.ENGLISH.getDisplayLanguage(Locale.ENGLISH)))
    }

    @Test @Config(qualifiers = PHONE)
    fun theSoundTrackChoicePhone() = audio()

    @Test @Config(qualifiers = TABLET)
    fun theSoundTrackChoiceTablet() = audio()

    @Test @Config(qualifiers = PHONE)
    fun oneSoundTrackOffersNoChoice() {
        show(readyUi().copy(audio = listOf(LiveAudioTrack("de", null, 2, selected = true))))
        assertTrue(noButton(s(R.string.liveTv_audioTrack)))
    }

    private companion object {
        const val FRAME = 100L

        /** A narrow phone (rule 8, review of variant A). */
        const val NARROW = "w360dp-h800dp"

        /** Longer than the video player's fade (Compose's default `fadeOut`). */
        const val FADE = 1_000L
    }
}
