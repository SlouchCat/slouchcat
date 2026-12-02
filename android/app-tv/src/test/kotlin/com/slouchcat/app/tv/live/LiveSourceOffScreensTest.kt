package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.runtime.Composable
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.size
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveZapList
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
import org.robolectric.annotation.GraphicsMode

/**
 * A channel whose every source the administrator turned off (`source_off`, contract 1.54.0; seventh
 * addendum to question 37, point 7; `14` 18) on the pages of the TV app (rule 8): «Ausgeschaltet» and
 * who can change it, dimmed, without a lock, never the warning colour, «Gestört» or «Läuft»; OK still
 * switches on (Z-7c); reached with the arrows, Back leads out.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveSourceOffScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)

    private val now = System.currentTimeMillis()
    private val off = testChannel(2, state = LiveChannelState.SOURCE_OFF).copy(now = testProgramme(2, now - 10 * MINUTE, 30, "Sendung 2"))
    private val channels: List<LiveChannel> = listOf(testChannel(1), off) + (3L..5L).map { testChannel(it) }

    /** The line as a label says it. */
    private val line get() = s(R.string.live_channels_sourceOff) + s(R.string.format_separator) + s(R.string.live_channels_notPermittedText)

    /** The line as it shows: the dot stays with the word before it. */
    private val shown get() = s(R.string.live_channels_sourceOff) + " " + s(R.string.format_separator).drop(1) + s(R.string.live_channels_notPermittedText)

    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    private var warn = 0
    private var accent = 0

    private fun show(content: @Composable () -> Unit) = remote.show {
        warn = SlouchcatTheme.colors.warn.toArgb()
        accent = SlouchcatTheme.colors.accent.toArgb()
        content()
    }

    private fun has(node: SemanticsNodeInteraction, colour: Int): Boolean {
        val bitmap = node.captureToImage().asAndroidBitmap()
        return IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }.any { it == colour }
    }

    /** No outage and no missing confirmation on the whole screen: neither their words nor the warning colour. */
    private fun assertCalm() {
        for (word in listOf(R.string.live_channels_disturbed, R.string.live_channels_unavailable, R.string.live_channels_notPermitted, R.string.live_errors_notPermitted)) {
            compose.onAllNodesWithText(s(word), substring = true, useUnmergedTree = true).assertCountEquals(0)
        }
        assertFalse("the warning colour is on the screen", has(compose.onRoot(), warn))
    }

    private fun assertNothingRuns(node: SemanticsNodeInteraction = compose.onRoot()) {
        compose.onAllNodesWithText(s(R.string.live_epg_running), substring = true, useUnmergedTree = true).assertCountEquals(0)
        compose.onAllNodesWithText(s(R.string.live_epg_remaining, "20"), substring = true, useUnmergedTree = true).assertCountEquals(0)
        assertFalse("a progress bar or a main button", has(node, accent))
    }

    private class ChannelEvents : LiveChannelsEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) = Unit
        override fun onSearch(text: String) = Unit
        override fun onCountry(code: String?) = Unit
        override fun onLanguage(code: String?) = Unit
        override fun onList(list: LiveZapList) = Unit
        override fun onClear() = Unit
        override fun onFavorite(channel: LiveChannel) { calls += "heart:${channel.id}" }
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onNearEnd() = Unit
        override fun onRetry() = Unit
    }

    @Test
    fun theRowAndThePreviewOfTheChannelsSayIt() {
        val events = ChannelEvents()
        show { LiveChannelsScreen(LiveChannelsUi(all = 5), Paged(Loadable.Ready(channels), total = 5), null, events) }
        remote.down()
        remote.assertFocused(s(R.string.live_channels_watchNumber, "2", off.name))
        remote.assertFocused(line)
        // The row and the preview: the word strong and who can change it, in a quiet note, not the sentence of a lock.
        compose.onAllNodesWithText(shown, useUnmergedTree = true).assertCountEquals(2)
        assertCalm()
        // Switching on stays possible (Z-7c).
        remote.ok()
        assertEquals("watch:2", events.calls.last())
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    private class GuideEvents : LiveGuideEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) = Unit
        override fun onShift(minutes: Int) = Unit
        override fun onNow() = Unit
        override fun onDay(day: java.time.LocalDate) = Unit
        override fun onTime(time: java.time.LocalTime) = Unit
        override fun onList(list: LiveZapList) = Unit
        override fun onNearEnd() = Unit
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onChannelProgramme(channel: LiveChannel) = Unit
        override fun onSearch() = Unit
        override fun onRetry() = Unit
    }

    @Test
    fun theGuideSaysItAndNeverThatTheChannelRuns() {
        val events = GuideEvents()
        val from = now - now % (30 * MINUTE)
        val rows = listOf(testChannel(1), testChannel(4), off).map { LiveGuideRow(it, listOf(testProgramme(it.id, from, 60, "Sendung ${it.id}"))) }
        show { LiveGuideScreen(LiveGuideUi(from = from, to = from + 150 * MINUTE, rows = Loadable.Ready(rows), total = 3), null, events, { _, _ -> }, now = now) }
        // The running cell of the switched-off channel looks like one to come: no frame, no progress.
        assertTrue(has(compose.onNode(hasText("Sendung 4") and hasClickAction()), accent))
        assertFalse(has(compose.onNode(hasText("Sendung 2") and hasClickAction()), accent))
        compose.onNode(hasContentDescription("${off.name}, ${s(R.string.live_channels_sourceOff)}, Sendung 2", substring = true)).assertExists()
        remote.down(2)
        remote.assertFocused("Sendung 2")
        assertFalse(remote.focusedLabel(), remote.focusedLabel().contains(s(R.string.live_guide_cellNow, "", "", "").substringAfterLast(", ")))
        // The preview starts with the word; the channel column says the whole line and switches on.
        compose.onNodeWithText(s(R.string.live_channels_sourceOff) + s(R.string.format_separator) + off.name, substring = true, useUnmergedTree = true).assertIsDisplayed()
        remote.left()
        remote.assertFocused(line)
        remote.ok()
        assertEquals("watch:2", events.calls.last())
        assertFalse("the warning colour is on the screen", has(compose.onRoot(), warn))
        remote.back()
        remote.assertFocused(s(R.string.live_tabs_guide))
        assertTrue(backLeaves())
    }

    private class MenuEvents : ProgrammeMenuEvents {
        val calls = mutableListOf<String>()
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onRemind(lead: com.slouchcat.core.api.generated.models.LiveReminderLead) = Unit
        override fun onForget() = Unit
        override fun onChannelProgramme(channel: LiveChannel) { calls += "channel:${channel.id}" }
        override fun onRetry() = Unit
        override fun onDismiss() { calls += "dismiss" }
    }

    @Test
    fun theDetailsOfWhatRunsThereSayItAndStartOnTheChannelProgramme() {
        val events = MenuEvents()
        val p = testProgramme(2, now - 10 * MINUTE, 30, "Sendung 2")
        val programme = LiveProgramme(
            ref = p.ref, title = p.title, start = p.start, channel = off, stop = p.stop,
            state = LiveProgramme.State.LIVE, actions = LiveProgrammeAllOfActions(watch = true, remind = false),
        )
        show { ProgrammeMenu(Loadable.Ready(programme), null, false, null, events, now = now) }
        compose.onNodeWithText(shown, useUnmergedTree = true).assertIsDisplayed()
        assertCalm()
        assertNothingRuns()
        // «Einschalten» stays and is reached, but the focus starts on «Senderprogramm».
        remote.assertFocused(s(R.string.live_programme_channelProgramme))
        remote.up()
        remote.assertFocused(s(R.string.live_reminder_switchOn))
        remote.ok()
        assertEquals("watch:2", events.calls.last())
        remote.assertEveryControlReachable()
        remote.back()
        assertEquals("dismiss", events.calls.last())
    }

    private class PlayerEvents : LivePlayerEvents {
        override fun onZap(direction: Int) = Unit
        override fun onSelect(channel: LiveChannel) = Unit
        override fun onLast() = Unit
        override fun onRetry() = Unit
        override fun onCycleList() = Unit
        override fun onBack() = Unit
        override fun onHome() = Unit
    }

    @Test
    fun theBannerSaysItInPlaceOfNowAndNext() {
        val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, all = channels)
        show { LivePlayerScreen(LiveState(channel = off, list = channels, since = 0), ui, null, PlayerEvents(), autoHide = false, now = { 0L }) }
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
        compose.onNode(hasTestTag(LivePlayerKeys.BANNER) and hasText(shown)).assertExists()
        compose.onNode(hasTestTag(LivePlayerKeys.BANNER) and hasText("Sendung 2")).assertDoesNotExist()
        assertCalm()
    }

    /**
     * The start of a channel whose sources are off ends as the server ends it (Z-7c): the error picture
     * says «Ausgeschaltet · …» with the sign of a switch, as the web, never «… nicht erreichbar. Slouchcat
     * versucht es weiter.», no countdown and no «Erneut versuchen»; «Anderer Sender» has the focus.
     */
    @Test
    fun thePlayerSaysItIsSwitchedOffNotUnreachable() = playerSaysSwitchedOff(com.slouchcat.core.player.LiveError.Unreachable)

    @Test
    fun aFailedStartSaysItToo() = playerSaysSwitchedOff(com.slouchcat.core.player.LiveError.Failed)

    private fun playerSaysSwitchedOff(error: com.slouchcat.core.player.LiveError) {
        val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, all = channels)
        show { LivePlayerScreen(LiveState(channel = off, list = channels, since = 0, error = error, retryInSeconds = 10), ui, null, PlayerEvents(), autoHide = false, now = { 0L }) }
        compose.onNode(hasTestTag(LivePlayerKeys.SWITCHED_OFF) and hasText(shown)).assertIsDisplayed()
        for (text in listOf(s(R.string.live_errors_unreachable, off.name), s(R.string.live_player_retryIn, "10"), s(R.string.live_errors_retry), s(R.string.live_errors_failed))) {
            compose.onAllNodesWithText(text, substring = true, useUnmergedTree = true).assertCountEquals(0)
        }
        remote.assertFocused(s(R.string.live_errors_otherChannel))
        remote.assertEveryControlReachable(androidx.compose.ui.test.hasAnyAncestor(hasTestTag(LivePlayerKeys.ERROR)))
        assertCalm()
        // Nothing holds Back: it leaves the player.
        assertTrue(backLeaves())
    }

    /** The sign of a switch («Power», as web and phone) where a missing confirmation has the lock, drawn beside the word. */
    @Test
    fun theSignIsTheSwitchNotTheLock() {
        assertEquals(com.slouchcat.core.design.SlouchcatIcon.Power, com.slouchcat.core.browse.live.LiveChannelStatus.SourceOff.icon)
        show {
            androidx.compose.foundation.layout.Column {
                StatusMark(com.slouchcat.core.browse.live.LiveChannelStatus.SourceOff, androidx.compose.ui.Modifier.testTag(OFF))
                StatusMark(com.slouchcat.core.browse.live.LiveChannelStatus.NotPermitted, androidx.compose.ui.Modifier.testTag(LOCK))
                androidx.tv.material3.Text(s(R.string.live_channels_sourceOff), style = com.slouchcat.app.tv.ui.TvType.label, modifier = androidx.compose.ui.Modifier.testTag(WORD))
            }
        }
        fun pixels(tag: String) = compose.onNodeWithTag(tag).captureToImage().asAndroidBitmap().let { b -> IntArray(b.width * b.height).also { b.getPixels(it, 0, b.width, 0, 0, b.width, b.height) }.toList() }
        // A sign beside the word: wider than the word alone.
        assertTrue(compose.onNodeWithTag(OFF).fetchSemanticsNode().size.width > compose.onNodeWithTag(WORD).fetchSemanticsNode().size.width)
        // Not the lock: the sign of «Ausgeschaltet» draws otherwise than the one of «Noch nicht freigegeben».
        val off = pixels(OFF)
        assertFalse(off == pixels(LOCK).take(off.size))
        assertFalse("the warning colour is on the screen", has(compose.onRoot(), warn))
    }

    /** «Ausgegraut» (Marco): logo and picture of a channel whose sources are off have no colour left; another keeps it. */
    @Test
    fun thePictureIsGreyedOut() {
        show {
            androidx.compose.foundation.layout.Row {
                androidx.compose.foundation.layout.Box(androidx.compose.ui.Modifier.testTag(OFF).greyedWhileOff(off).size(TvDimens.Browse.Icon * 2).background(SlouchcatTheme.colors.accent))
                androidx.compose.foundation.layout.Box(androidx.compose.ui.Modifier.testTag(LOCK).greyedWhileOff(channels[0]).size(TvDimens.Browse.Icon * 2).background(SlouchcatTheme.colors.accent))
            }
        }
        // The colour left in a picture: the largest spread of its channels. Dimmed, the page shines through a little.
        fun colour(tag: String) = compose.onNodeWithTag(tag).captureToImage().asAndroidBitmap().let { b ->
            IntArray(b.width * b.height).also { b.getPixels(it, 0, b.width, 0, 0, b.width, b.height) }.maxOf { p ->
                val r = p shr 16 and 0xFF
                val g = p shr 8 and 0xFF
                val bl = p and 0xFF
                maxOf(r, g, bl) - minOf(r, g, bl)
            }
        }
        val page = compose.onRoot().captureToImage().asAndroidBitmap().getPixel(0, 0).let { p -> maxOf(p shr 16 and 0xFF, p shr 8 and 0xFF, p and 0xFF) - minOf(p shr 16 and 0xFF, p shr 8 and 0xFF, p and 0xFF) }
        assertTrue("${colour(OFF)} > $page", colour(OFF) <= page + 2)
        assertTrue(colour(LOCK) > page + 20)
    }

    /**
     * The scrim lies over the whole plate, as on the web: the plate of a channel whose sources are off
     * is darker than another's, in one colour, with no darker square behind the initials (review R1).
     */
    @Test
    fun theScrimCoversTheWholePlate() {
        show {
            androidx.compose.foundation.layout.Row {
                ChannelLogo(off, null, TvDimens.Settings.Avatar, androidx.compose.ui.Modifier.testTag(OFF))
                ChannelLogo(channels[0], null, TvDimens.Settings.Avatar, androidx.compose.ui.Modifier.testTag(LOCK))
            }
        }
        // The colours that fill more than a tenth of a logo: its plate, and behind the initials nothing else.
        fun grounds(tag: String) = compose.onNodeWithTag(tag).captureToImage().asAndroidBitmap().let { b ->
            val pixels = IntArray(b.width * b.height).also { b.getPixels(it, 0, b.width, 0, 0, b.width, b.height) }
            pixels.toList().groupingBy { it }.eachCount().filterValues { it > pixels.size / 10 }.keys
        }
        val off = grounds(OFF)
        val on = grounds(LOCK)
        assertEquals(off.toString(), 1, off.size)
        assertEquals(on.toString(), 1, on.size)
        fun light(p: Int) = (p shr 16 and 0xFF) + (p shr 8 and 0xFF) + (p and 0xFF)
        assertTrue("the plate is not dimmed", light(off.single()) < light(on.single()))
    }

    private companion object {
        const val MINUTE = 60_000L
        const val OFF = "mark-off"
        const val LOCK = "mark-lock"
        const val WORD = "word-off"
    }
}
