package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.text.TextLayoutResult
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveProgrammeCard
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveError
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
 * A channel whose source waits for the confirmation of the administrator (`not_permitted`,
 * `live_channel_not_permitted`, contract 1.50.0) on the pages of the TV app (rule 8, AK-L-297): the
 * lock, «Noch nicht freigegeben» and who can change it, never the warning colour, «Gestört» or «Läuft
 * gerade»; reached with the arrows, Back leads out; the player offers only «Anderer Sender». A state
 * this app does not know says nothing (AK-L-292).
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveNotPermittedScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)

    private val now = System.currentTimeMillis()
    private val refused = testChannel(2, state = LiveChannelState.NOT_PERMITTED).copy(now = testProgramme(2, now - 10 * MINUTE, 30, "Sendung 2"))
    private val newer = testChannel(3, state = LiveChannelState.UNKNOWN_DEFAULT_OPEN_API)
    private val channels: List<LiveChannel> = listOf(testChannel(1), refused, newer) + (4L..6L).map { testChannel(it) }

    private val line get() = s(R.string.live_channels_notPermitted) + s(R.string.format_separator) + s(R.string.live_channels_notPermittedText)

    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    private var warn = 0

    private fun show(content: @Composable () -> Unit) = remote.show {
        warn = SlouchcatTheme.colors.warn.toArgb()
        content()
    }

    /** No outage on the whole screen: neither its words nor the warning colour; the sentence is whole. */
    private fun assertCalm() {
        compose.onAllNodesWithText(s(R.string.live_channels_disturbed), substring = true, useUnmergedTree = true).assertCountEquals(0)
        compose.onAllNodesWithText(s(R.string.live_channels_unavailable), substring = true, useUnmergedTree = true).assertCountEquals(0)
        val bitmap = compose.onRoot().captureToImage().asAndroidBitmap()
        val pixels = IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
        assertFalse("the warning colour is on the screen", pixels.contains(warn))
    }

    private fun assertWhole(node: SemanticsNodeInteraction) {
        val layout = mutableListOf<TextLayoutResult>()
        node.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        val text = layout.single()
        assertFalse("the sentence ends too early", text.multiParagraph.didExceedMaxLines || text.isLineEllipsized(text.lineCount - 1))
        assertTrue("the sentence is cut off", text.size.height + 1 >= text.multiParagraph.height)
    }

    private class StartEvents : LiveStartEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) = Unit
        override fun onWatch(channel: LiveChannel, list: LiveZapList) { calls += "watch:${channel.id}" }
        override fun onClearRecent() = Unit
        override fun onFavorites() = Unit
        override fun onRetry() = Unit
    }

    @Test
    fun theCardsOfTheStartSayIt() {
        val events = StartEvents()
        val p = testProgramme(2, now - 10 * MINUTE, 30, "Sendung 2")
        val home = LiveHome(
            recent = listOf(refused, channels[0]),
            favorites = listOf(newer),
            now = listOf(LiveProgrammeCard(ref = p.ref, title = p.title, start = p.start, channel = refused, stop = p.stop)),
        )
        show { LiveStartScreen(Loadable.Ready(LiveStart(home, total = 6)), null, events) }
        // «Jetzt im Fernsehen» and «Zuletzt gesehen»: the same quiet line under both cards, whole.
        val sentences = compose.onAllNodesWithText(line, useUnmergedTree = true)
        sentences.assertCountEquals(2)
        repeat(2) { assertWhole(sentences[it]) }
        assertCalm()
        remote.down()
        remote.assertFocused(line)
        // It stays a channel of its row: OK switches on, the player says why it does not play.
        remote.ok()
        assertEquals("watch:2", events.calls.last())
        assertTrue(backLeaves())
    }

    @Test
    fun everyControlOfTheStartIsReachable() {
        show { LiveStartScreen(Loadable.Ready(LiveStart(LiveHome(recent = listOf(refused, channels[0]), favorites = listOf(newer)), total = 6)), null, StartEvents()) }
        remote.assertEveryControlReachable()
        remote.assertFocusVisible(compose.onNodeWithText(s(R.string.live_tabs_channels)), compose.onNodeWithText(s(R.string.live_tabs_start)))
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
        show { LiveChannelsScreen(LiveChannelsUi(all = 6), Paged(Loadable.Ready(channels), total = 6), null, events) }
        assertCalm()
        remote.down()
        remote.assertFocused(s(R.string.live_channels_watchNumber, "2", refused.name))
        remote.assertFocused(line)
        assertWhole(compose.onNodeWithText(line, useUnmergedTree = true))
        // The preview of the focused channel: the sentence of the player in a quiet note.
        compose.onNodeWithText(s(R.string.live_errors_notPermitted), useUnmergedTree = true).assertIsDisplayed()
        assertCalm()
        remote.ok()
        remote.right()
        remote.ok()
        assertEquals(listOf("watch:2", "heart:2"), events.calls)
        // A state of a newer server says nothing: the row as ever.
        remote.left()
        remote.down()
        remote.assertFocused(s(R.string.live_epg_none))
        compose.onNodeWithText(s(R.string.live_errors_notPermitted), useUnmergedTree = true).assertDoesNotExist()
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    private class FavoriteEvents : LiveFavoritesEvents {
        override fun onTab(tab: LiveTab) = Unit
        override fun onArrange() = Unit
        override fun onPick(channel: LiveChannel) = Unit
        override fun onMove(direction: Int) = true
        override fun onCancelMove() = Unit
        override fun onRemove(channel: LiveChannel) = Unit
        override fun onWatch(channel: LiveChannel) = Unit
        override fun onChannels() = Unit
        override fun onRetry() = Unit
    }

    @Test
    fun myChannelsSayIt() {
        show { LiveFavoritesScreen(Loadable.Ready(channels.take(3).map { it.copy(favorite = true) }), null, null, FavoriteEvents()) }
        remote.down()
        remote.assertFocused(line)
        assertCalm()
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
        val p = testProgramme(2, from, 60, "Sendung 2")
        val rows = listOf(
            LiveGuideRow(refused, listOf(p)),
            LiveGuideRow(testChannel(7, state = LiveChannelState.NOT_PERMITTED), emptyList()),
            LiveGuideRow(newer, emptyList()),
        )
        show { LiveGuideScreen(LiveGuideUi(from = from, to = from + 150 * MINUTE, rows = Loadable.Ready(rows), total = 3), null, events, { _, _ -> }, now = now) }
        remote.assertFocused("Sendung 2")
        // The preview of what runs on it ends with «Noch nicht freigegeben».
        compose.onNodeWithText(s(R.string.live_channels_notPermitted), substring = true, useUnmergedTree = true).assertIsDisplayed()
        assertCalm()
        // Without programme data: not «Sender läuft trotzdem».
        remote.down()
        compose.onNodeWithText(s(R.string.live_epg_none) + s(R.string.format_separator) + s(R.string.live_channels_notPermitted)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_epg_noneButPlays)).assertDoesNotExist()
        // The channel column says it, also to a screen reader; a newer state says nothing.
        remote.left()
        remote.assertFocused(s(R.string.live_channels_notPermitted))
        assertCalm()
        remote.ok()
        assertEquals("watch:7", events.calls.last())
        remote.down()
        assertFalse(remote.focusedLabel().contains(s(R.string.live_channels_notPermitted)))
        remote.right()
        compose.onNodeWithText(s(R.string.live_epg_noneButPlays)).assertIsDisplayed()
        // Back: the tab row first, then nothing catches it.
        remote.back()
        remote.assertFocused(s(R.string.live_tabs_guide))
        assertTrue(backLeaves())
    }

    @Test
    fun theDetailsOfWhatRunsThereSayItInAQuietNote() {
        val p = testProgramme(2, now - 10 * MINUTE, 30, "Sendung 2")
        var dismissed = 0
        val events = object : ProgrammeMenuEvents {
            override fun onWatch(channel: LiveChannel) = Unit
            override fun onRemind(lead: LiveReminderLead) = Unit
            override fun onForget() = Unit
            override fun onChannelProgramme(channel: LiveChannel) = Unit
            override fun onRetry() = Unit
            override fun onDismiss() { dismissed++ }
        }
        val programme = LiveProgramme(
            ref = p.ref, title = p.title, start = p.start, channel = refused, stop = p.stop,
            state = LiveProgramme.State.LIVE, actions = LiveProgrammeAllOfActions(watch = true, remind = false),
        )
        show { ProgrammeMenu(Loadable.Ready(programme), null, false, null, events, now = now) }
        compose.onNodeWithText(s(R.string.live_errors_notPermitted), useUnmergedTree = true).assertIsDisplayed()
        assertCalm()
        remote.assertFocused(s(R.string.live_reminder_switchOn))
        remote.assertEveryControlReachable()
        remote.back()
        assertEquals(1, dismissed)
    }

    private class PlayerEvents : LivePlayerEvents {
        val calls = mutableListOf<String>()
        override fun onZap(direction: Int) { calls += "zap:$direction" }
        override fun onSelect(channel: LiveChannel) { calls += "select:${channel.id}" }
        override fun onLast() = Unit
        override fun onRetry() { calls += "retry" }
        override fun onCycleList() = Unit
        override fun onBack() { calls += "back" }
        override fun onHome() = Unit
    }

    private val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, all = channels)
    private val failed = LiveState(channel = refused, list = channels, since = 0, error = LiveError.NotPermitted)

    @Test
    fun thePlayerOffersOnlyAnotherChannelAndTheListNeverSaysItPlays() {
        val events = PlayerEvents()
        var state by mutableStateOf(failed)
        show { LivePlayerScreen(state, ui, null, events, autoHide = false, now = { 0L }) }
        compose.onNodeWithText(s(R.string.live_errors_notPermitted)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_errors_retry)).assertDoesNotExist()
        assertCalm()
        // One button, with the focus; the arrows keep it there, Back leaves the player.
        remote.assertFocused(s(R.string.live_errors_otherChannel))
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(LivePlayerKeys.ERROR)))
        for (key in listOf(Key.DirectionUp, Key.DirectionDown, Key.DirectionLeft, Key.DirectionRight)) {
            remote.press(key)
            remote.assertFocused(s(R.string.live_errors_otherChannel))
        }
        assertTrue(backLeaves())
        // OK: the channel list on this channel, marked but not «Läuft gerade».
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
        remote.assertFocused(line)
        assertFalse(remote.focusedLabel(), remote.focusedLabel().contains(s(R.string.live_player_current)))
        assertWhole(compose.onNodeWithText(line, useUnmergedTree = true))
        assertCalm()
        // Back closes the list; the focus is on the button again, and the next Back leaves.
        remote.back()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        remote.assertFocused(s(R.string.live_errors_otherChannel))
        assertTrue(backLeaves())
        // ← closes it as well, and OK on the same channel does not try again.
        remote.ok()
        remote.left()
        remote.assertFocused(s(R.string.live_errors_otherChannel))
        remote.ok()
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        remote.assertFocused(s(R.string.live_errors_otherChannel))
        assertEquals(emptyList<String>(), events.calls)
        // Another channel from the list.
        remote.ok()
        remote.up()
        remote.assertFocused(s(R.string.live_channels_watchNumber, "1", channels[0].name))
        remote.ok()
        assertEquals("select:1", events.calls.last())
        // Kanal + and − go on as well.
        remote.press(Key.ChannelUp)
        assertEquals("zap:1", events.calls.last())
        // The next one plays: the picture has the focus again.
        state = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
        remote.settle()
        remote.assertFocused(channels[0].name)
    }

    /** Reached with «Nächster Sender» of the controls: the message takes their place, the first Back leaves. */
    @Test
    fun fromTheControlsTheFirstBackLeaves() {
        var state by mutableStateOf(LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true))
        show { LivePlayerScreen(state, ui, null, PlayerEvents(), autoHide = false, now = { 0L }) }
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        assertFalse(backLeaves())
        state = failed
        remote.settle()
        remote.assertFocused(s(R.string.live_errors_otherChannel))
        assertTrue(backLeaves())
        state = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
        remote.settle()
        remote.assertFocused(channels[0].name)
    }

    /** While the server still answers, the banner says it in place of what runs. */
    @Test
    fun theBannerSaysItInPlaceOfNowAndNext() {
        show { LivePlayerScreen(LiveState(channel = refused, list = channels, since = 0), ui, null, PlayerEvents(), autoHide = false, now = { 0L }) }
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
        compose.onNode(hasTestTag(LivePlayerKeys.BANNER) and hasText(line)).assertExists()
        compose.onNode(hasTestTag(LivePlayerKeys.BANNER) and hasText("Sendung 2")).assertDoesNotExist()
        assertCalm()
    }

    /** A start error of a newer server: the general message with «Erneut versuchen», never an outage. */
    @Test
    fun aGeneralErrorKeepsItsTwoButtons() {
        show { LivePlayerScreen(failed.copy(channel = newer, error = LiveError.Failed), ui, null, PlayerEvents(), autoHide = false, now = { 0L }) }
        compose.onNodeWithText(s(R.string.live_errors_failed)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_errors_retry))
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(LivePlayerKeys.ERROR)))
        assertCalm()
        assertTrue(backLeaves())
    }

    private companion object {
        const val MINUTE = 60_000L
    }
}
