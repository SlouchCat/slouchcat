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
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.text.TextLayoutResult
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveDayEntry
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine
import com.slouchcat.core.api.generated.models.LiveProgrammeCard
import com.slouchcat.core.api.generated.models.LiveProgrammeSearchPage
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.LiveReminderState
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveDayUi
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.LiveSearchUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testDay
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveProgrammeQuery
import com.slouchcat.core.media.data.LiveWhen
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

    /** The line as a label says it, and as it shows: the dot stays with the word before it. */
    private val line get() = s(R.string.live_channels_notPermitted) + s(R.string.format_separator) + s(R.string.live_channels_notPermittedText)
    private val disturbed = testChannel(4, state = LiveChannelState.DISTURBED)
    private val outage get() = s(R.string.live_channels_disturbed) + s(R.string.format_separator) + s(R.string.live_channels_unavailable)
    private val shown get() = s(R.string.live_channels_notPermitted) + "\u00A0" + s(R.string.format_separator).drop(1) + s(R.string.live_channels_notPermittedText)

    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    private var warn = 0
    private var accent = 0

    private fun show(content: @Composable () -> Unit) = remote.show {
        warn = SlouchcatTheme.colors.warn.toArgb()
        accent = SlouchcatTheme.colors.accent.toArgb()
        content()
    }

    /** No outage on the whole screen: neither its words nor the warning colour; the sentence is whole. */
    private fun assertCalm() {
        compose.onAllNodesWithText(s(R.string.live_channels_disturbed), substring = true, useUnmergedTree = true).assertCountEquals(0)
        compose.onAllNodesWithText(s(R.string.live_channels_unavailable), substring = true, useUnmergedTree = true).assertCountEquals(0)
        assertFalse("the warning colour is on the screen", has(compose.onRoot(), warn))
    }

    private fun count(node: SemanticsNodeInteraction, colour: Int): Int {
        val bitmap = node.captureToImage().asAndroidBitmap()
        return IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }.count { it == colour }
    }

    private fun has(node: SemanticsNodeInteraction, colour: Int) = count(node, colour) > 0

    /** Neither the words («Läuft», «noch 20 Min.») nor the accent of a progress bar or a main button in [node]. */
    private fun assertNothingRuns(node: SemanticsNodeInteraction = compose.onRoot()) {
        compose.onAllNodesWithText(s(R.string.live_epg_running), substring = true, useUnmergedTree = true).assertCountEquals(0)
        compose.onAllNodesWithText(s(R.string.live_epg_remaining, "20"), substring = true, useUnmergedTree = true).assertCountEquals(0)
        assertFalse("a progress bar or a main button", has(node, accent))
    }

    private fun assertFocusedWithout(vararg texts: Int) {
        for (text in texts) assertFalse(remote.focusedLabel(), remote.focusedLabel().contains(s(text)))
    }

    private fun assertWhole(node: SemanticsNodeInteraction) {
        val layout = mutableListOf<TextLayoutResult>()
        node.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        val text = layout.single()
        assertFalse("the sentence ends too early", text.multiParagraph.didExceedMaxLines || text.isLineEllipsized(text.lineCount - 1))
        assertTrue("the sentence is cut off", text.size.height + 1 >= text.multiParagraph.height)
        // Every line ends at a space or a hyphen, none inside a word, and none starts with the dot.
        val words = text.layoutInput.text.text
        for (i in 0 until text.lineCount - 1) {
            val end = text.getLineEnd(i)
            assertTrue("«${words.substring(0, end)}|${words.substring(end)}»", words[end - 1] == ' ' || words[end - 1] == '-')
            assertFalse("a line starts with the dot", words.substring(end).trimStart().startsWith("·"))
        }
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
        val sentences = compose.onAllNodesWithText(shown, useUnmergedTree = true)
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

    /** The card of «Jetzt im Fernsehen» says what it shows: its times and the state, never «Läuft · noch … Min.». */
    @Test
    fun theCardOfWhatRunsSaysItInItsLabel() {
        val p = testProgramme(2, now - 10 * MINUTE, 30, "Sendung 2")
        val home = LiveHome(recent = emptyList(), favorites = emptyList(), now = listOf(LiveProgrammeCard(ref = p.ref, title = p.title, start = p.start, channel = refused, stop = p.stop)))
        show { LiveStartScreen(Loadable.Ready(LiveStart(home, total = 6)), null, StartEvents()) }
        // The start focus is on this card; nothing moves before the check.
        remote.assertFocused("Sendung 2")
        remote.assertFocused(line)
        assertFocusedWithout(R.string.live_epg_running)
        // The times stay, on the card and in its label.
        val range = remote.focusedLabel().split(", ")[2]
        compose.onNodeWithText(range, useUnmergedTree = true).assertIsDisplayed()
        compose.onAllNodesWithText(s(R.string.live_epg_remaining, "20"), substring = true, useUnmergedTree = true).assertCountEquals(0)
        // (The chosen tab has the accent too: only the row of the card is looked at.)
        assertWhole(compose.onNodeWithText(shown, useUnmergedTree = true))
        assertCalm()
    }

    /** A card of what runs on a disturbed channel shows the outage in place of «Läuft · noch … Min.»: its label says the times. */
    @Test
    fun theCardOfADisturbedChannelSaysItsTimes() {
        val p = testProgramme(4, now - 10 * MINUTE, 30, "Sendung 4")
        val home = LiveHome(recent = emptyList(), favorites = emptyList(), now = listOf(LiveProgrammeCard(ref = p.ref, title = p.title, start = p.start, channel = disturbed, stop = p.stop)))
        show { LiveStartScreen(Loadable.Ready(LiveStart(home, total = 6)), null, StartEvents()) }
        remote.assertFocused("Sendung 4")
        assertFocusedWithout(R.string.live_epg_running)
        // The channel, the title, the times, the outage; nothing else.
        val said = compose.onNode(isFocused()).fetchSemanticsNode().config[SemanticsProperties.ContentDescription].single().split(", ")
        assertEquals(said.toString(), 4, said.size)
        assertEquals(outage, said.last())
        compose.onNodeWithText(s(R.string.live_channels_disturbed), useUnmergedTree = true).assertIsDisplayed()
        compose.onAllNodesWithText(s(R.string.live_epg_remaining, "20"), substring = true, useUnmergedTree = true).assertCountEquals(0)
    }

    /** «Gleich im Fernsehen»: the missing confirmation as well, with «ab 21:45»; an outage only of what runs now. */
    @Test
    fun theCardsOfWhatIsToComeSayItButNoOutage() {
        fun card(channel: LiveChannel) = testProgramme(channel.id, now + 10 * MINUTE, 30, "Sendung ${channel.id}")
            .let { LiveProgrammeCard(ref = it.ref, title = it.title, start = it.start, channel = channel, stop = it.stop) }
        val home = LiveHome(recent = emptyList(), favorites = emptyList(), soon = listOf(card(refused), card(disturbed)))
        show { LiveStartScreen(Loadable.Ready(LiveStart(home, total = 6)), null, StartEvents()) }
        remote.assertFocused(line)
        assertWhole(compose.onNodeWithText(shown, useUnmergedTree = true))
        remote.right()
        remote.assertFocused("Sendung 4")
        assertFocusedWithout(R.string.live_channels_disturbed, R.string.live_channels_notPermitted)
        assertCalm()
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
        assertWhole(compose.onNodeWithText(shown, useUnmergedTree = true))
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
        // The cell and the preview keep the times, but neither says «läuft».
        assertFalse(remote.focusedLabel(), remote.focusedLabel().contains(s(R.string.live_guide_cellNow, "", "", "").substringAfterLast(", ")))
        compose.onAllNodesWithText(s(R.string.live_epg_running), substring = true, useUnmergedTree = true).assertCountEquals(0)
        // The preview starts with the status, so a long line does not cut it off; who can change it
        // stands where there is no description.
        compose.onNodeWithText(s(R.string.live_channels_notPermitted) + s(R.string.format_separator) + refused.name, substring = true, useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_channels_notPermittedText), useUnmergedTree = true).assertExists()
        assertCalm()
        // Without programme data: not «Sender läuft trotzdem».
        remote.down()
        compose.onNodeWithText(s(R.string.live_channels_notPermitted) + s(R.string.format_separator) + s(R.string.live_epg_none)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_channels_notPermittedText), useUnmergedTree = true).assertExists()
        compose.onNodeWithText(s(R.string.live_epg_noneButPlays)).assertDoesNotExist()
        // The channel column has the sign, its label the whole line; a newer state says nothing.
        remote.left()
        remote.assertFocused(line)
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

    /** The same programme on two channels: the cell of the one that is not allowed looks like one to come (no frame, no progress). */
    @Test
    fun theCellLooksLikeOneToCome() {
        val from = now - now % (30 * MINUTE)
        val rows = listOf(testChannel(1), testChannel(4), refused).map { LiveGuideRow(it, listOf(testProgramme(it.id, from - 60 * MINUTE, 120, "Sendung ${it.id}"))) }
        show { LiveGuideScreen(LiveGuideUi(from = from, to = from + 150 * MINUTE, rows = Loadable.Ready(rows), total = 3), null, GuideEvents(), { _, _ -> }, now = now) }
        fun accent(title: String) = count(compose.onNode(hasText(title) and hasClickAction()), accent)
        assertTrue(accent("Sendung 4") > 0)
        assertEquals(0, accent("Sendung 2"))
        // Its label says the status beside the channel.
        compose.onNode(hasContentDescription("${refused.name}, ${s(R.string.live_channels_notPermitted)}, Sendung 2", substring = true)).assertExists()
    }

    /**
     * Over the picture OK on what is on now switches (`14` 4.9). The cell of a channel that is not
     * allowed looks like one to come, whose hint promises the details: there its label and the hint
     * say what OK does.
     */
    @Test
    fun overThePictureALockedChannelSaysThatOkSwitches() {
        val from = now - now % (30 * MINUTE)
        val first = testChannel(1)
        val rows = listOf(
            LiveGuideRow(first, listOf(testProgramme(1, from, 60, "Sendung 1"), testProgramme(1, from + 60 * MINUTE, 90, "Danach 1"))),
            LiveGuideRow(refused, listOf(testProgramme(2, from, 60, "Sendung 2"), testProgramme(2, from + 60 * MINUTE, 60, "Danach 2"))),
        )
        val events = GuideEvents()
        show {
            LiveGuideScreen(
                LiveGuideUi(from = from, to = from + 150 * MINUTE, rows = Loadable.Ready(rows), total = 2), null, events,
                { ref, _ -> events.calls += "details:$ref" }, overlay = true, current = 1, now = now,
            )
        }
        val hint = compose.onNodeWithText(s(R.string.live_tv_guideOverlayHint))
        val switches = s(R.string.live_channels_watchNumber, "2", refused.name)
        // The hint of the web (`live.tv.guideOverlaySwitchHint`): «OK schaltet … ein · Zurück oder Guide schliesst».
        val switchHint = compose.onNodeWithText(s(R.string.live_tv_guideOverlaySwitchHint, refused.name))
        remote.assertFocused("Sendung 1")
        hint.assertIsDisplayed()
        switchHint.assertDoesNotExist()
        remote.down()
        remote.assertFocused("Sendung 2")
        remote.assertFocused(switches)
        hint.assertDoesNotExist()
        switchHint.assertIsDisplayed()
        assertCalm()
        remote.ok()
        assertEquals(listOf("watch:2"), events.calls)
        // What is to come opens its details: the hint is true there, and nothing says «einschalten».
        remote.right()
        remote.assertFocused("Danach 2")
        assertFalse(remote.focusedLabel(), remote.focusedLabel().contains(switches))
        hint.assertIsDisplayed()
        switchHint.assertDoesNotExist()
        // A gap switches as well.
        remote.right()
        remote.assertFocused(s(R.string.live_epg_none))
        remote.assertFocused(switches)
        switchHint.assertIsDisplayed()
        remote.ok()
        assertEquals(listOf("watch:2", "watch:2"), events.calls)
        remote.left()
        remote.ok()
        assertEquals("details:${rows[1].programmes[1].ref}", events.calls.last())
    }

    /** On the page itself OK on that cell opens the details: nothing else is promised. */
    @Test
    fun onThePageOkOnALockedCellStaysTheDetails() {
        val from = now - now % (30 * MINUTE)
        val rows = listOf(LiveGuideRow(refused, listOf(testProgramme(2, from, 60, "Sendung 2"))))
        val opened = mutableListOf<String>()
        show { LiveGuideScreen(LiveGuideUi(from = from, to = from + 150 * MINUTE, rows = Loadable.Ready(rows), total = 1), null, GuideEvents(), { ref, _ -> opened += ref }, now = now) }
        remote.assertFocused("Sendung 2")
        assertFalse(remote.focusedLabel(), remote.focusedLabel().contains(s(R.string.live_channels_watchNumber, "2", refused.name)))
        remote.ok()
        assertEquals(listOf(rows[0].programmes[0].ref), opened.distinct())
    }

    /** While the description is read, the preview shows nothing yet; one that is there takes the place of the sentence. */
    @Test
    fun thePreviewSaysWhoCanChangeItOnlyWithoutADescription() {
        val from = now - now % (30 * MINUTE)
        val p = testProgramme(2, from, 60, "Sendung 2")
        var ui by mutableStateOf(LiveGuideUi(from = from, to = from + 150 * MINUTE, rows = Loadable.Ready(listOf(LiveGuideRow(refused, listOf(p)))), total = 1, previewRef = p.ref))
        show { LiveGuideScreen(ui, null, GuideEvents(), { _, _ -> }, now = now) }
        val sentence = compose.onNodeWithText(s(R.string.live_channels_notPermittedText), useUnmergedTree = true)
        sentence.assertDoesNotExist()
        ui = ui.copy(previewText = "")
        remote.settle()
        sentence.assertIsDisplayed()
        ui = ui.copy(previewText = "Beschreibung")
        remote.settle()
        sentence.assertDoesNotExist()
        compose.onNodeWithText("Beschreibung").assertIsDisplayed()
    }

    private class MenuEvents : ProgrammeMenuEvents {
        val calls = mutableListOf<String>()
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onRemind(lead: LiveReminderLead) = Unit
        override fun onForget() = Unit
        override fun onChannelProgramme(channel: LiveChannel) { calls += "channel:${channel.id}" }
        override fun onRetry() = Unit
        override fun onDismiss() { calls += "dismiss" }
    }

    private fun programme(channel: LiveChannel, start: Long, watch: Boolean, reminder: String? = null): LiveProgramme {
        val p = testProgramme(channel.id, start, 30, "Sendung ${channel.id}")
        return LiveProgramme(
            ref = p.ref, title = p.title, start = p.start, channel = channel, stop = p.stop,
            state = if (watch) LiveProgramme.State.LIVE else LiveProgramme.State.UPCOMING,
            actions = LiveProgrammeAllOfActions(watch = watch, remind = !watch),
            mine = reminder?.let { LiveProgrammeAllOfMine(reminderId = it) },
        )
    }

    @Test
    fun theDetailsOfWhatRunsThereSayItInAQuietNote() {
        val events = MenuEvents()
        show { ProgrammeMenu(Loadable.Ready(programme(refused, now - 10 * MINUTE, watch = true)), null, false, null, events, now = now) }
        val note = compose.onNodeWithText(s(R.string.live_errors_notPermitted), useUnmergedTree = true)
        note.assertIsDisplayed()
        assertCalm()
        // No «Läuft · noch 20 Min.», no progress, and «Einschalten» is not the main button.
        assertNothingRuns()
        // «Einschalten» stays (the state may be old) and is reached, but the focus starts on «Senderprogramm».
        remote.assertFocused(s(R.string.live_programme_channelProgramme))
        remote.up()
        remote.assertFocused(s(R.string.live_reminder_switchOn))
        remote.ok()
        remote.down()
        remote.ok()
        assertEquals(listOf("watch:2", "channel:2"), events.calls)
        remote.assertEveryControlReachable()
        remote.back()
        assertEquals("dismiss", events.calls.last())
    }

    /** With a reminder between the two buttons the focus still starts on «Senderprogramm». */
    @Test
    fun theDetailsWithAReminderStartOnTheChannelProgrammeToo() {
        show { ProgrammeMenu(Loadable.Ready(programme(refused, now - 10 * MINUTE, watch = true, reminder = "r1")), LiveReminderLead._5, false, null, MenuEvents(), now = now) }
        remote.assertFocused(s(R.string.live_programme_channelProgramme))
        remote.assertEveryControlReachable()
    }

    /** A programme to come: the note beside «Erinnern», which keeps the first focus; its day and length stay. */
    @Test
    fun theDetailsOfWhatIsToComeSayItBesideTheReminder() {
        show { ProgrammeMenu(Loadable.Ready(programme(refused, now + 30 * MINUTE, watch = false)), null, false, null, MenuEvents(), now = now) }
        compose.onNodeWithText(s(R.string.live_errors_notPermitted), useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_epg_duration, "30"), substring = true, useUnmergedTree = true).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_reminder_set))
        assertCalm()
        remote.assertEveryControlReachable()
    }

    /** An outage is only of what runs: nothing about it in the details of a later programme. */
    @Test
    fun theDetailsOfWhatIsToComeSayNothingOfAnOutage() {
        show { ProgrammeMenu(Loadable.Ready(programme(disturbed, now + 30 * MINUTE, watch = false)), null, false, null, MenuEvents(), now = now) }
        compose.onNodeWithText(s(R.string.live_errors_unreachable, disturbed.name), useUnmergedTree = true).assertDoesNotExist()
        assertCalm()
    }

    private class DayEvents : LiveDayEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) = Unit
        override fun onDay(day: java.time.LocalDate) { calls += "day" }
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onFavorite() = Unit
        override fun onRetry() = Unit
    }

    private fun day(entries: List<LiveDayEntry>): LiveDayUi {
        val today = java.time.LocalDate.now()
        val programme = LiveDayProgramme(refused, today, java.time.ZoneId.systemDefault().id, entries.isNotEmpty(), entries)
        return LiveDayUi(days = (0L..6L).map { today.plusDays(it) }, day = today, channel = refused, programme = Loadable.Ready(programme))
    }

    /** LS-15: the note above «Einschalten», which is no main button; the row keeps its times and says nothing of «läuft». */
    @Test
    fun theDayOfTheChannelSaysItAboveSwitchOn() {
        val events = DayEvents()
        val entries = listOf(LiveDayEntry(programme = testProgramme(2, now - 10 * MINUTE, 30, "Sendung 2")))
        show { LiveDayScreen(day(entries), null, events, { _, _ -> }, now = now) }
        val note = compose.onNodeWithText(s(R.string.live_errors_notPermitted), useUnmergedTree = true)
        val watch = compose.onNodeWithTag(DayKeys.WATCH)
        assertTrue(note.fetchSemanticsNode().boundsInRoot.bottom <= watch.fetchSemanticsNode().boundsInRoot.top)
        remote.assertFocused("Sendung 2")
        assertFocusedWithout(R.string.live_epg_running)
        assertNothingRuns(watch)
        assertCalm()
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    /** 20:41 today: a whole day of half hours, so the page opens far below its head (`14` 3.15). */
    private val evening = java.time.LocalDate.now().atTime(20, 41).atZone(java.time.ZoneId.systemDefault()).toInstant().toEpochMilli()
    private val wholeDay = testDay(2, java.time.LocalDate.now().atStartOfDay(java.time.ZoneId.systemDefault()).toInstant().toEpochMilli())

    private fun showEvening(channel: LiveChannel) {
        val ui = day(wholeDay.map { LiveDayEntry(programme = it) }).copy(channel = channel)
        show { LiveDayScreen(ui, null, DayEvents(), { _, _ -> }, now = evening) }
        // The head with the note and «Einschalten» is out of the picture.
        compose.onAllNodes(hasTestTag(DayKeys.WATCH)).assertCountEquals(0)
        compose.onAllNodesWithText(s(R.string.live_errors_notPermitted), useUnmergedTree = true).assertCountEquals(0)
    }

    private fun rowOf(start: Int) = wholeDay.single { java.time.Instant.ofEpochMilli(it.start).atZone(java.time.ZoneId.systemDefault()).toLocalTime() == java.time.LocalTime.of(start / 100, start % 100) }

    /**
     * LS-15 opens on what is on now, with the head scrolled away: what is on and what is to come say
     * the missing confirmation themselves. What is on stays marked (`14` 3.15): by the frame and, also
     * in focus, by «Jetzt»; never by «Läuft» or the progress.
     */
    @Test
    fun theRowsOfAFullEveningSayItWithoutTheHead() {
        showEvening(refused)
        val (past, on, next) = listOf(rowOf(2000), rowOf(2030), rowOf(2100))
        val marked = compose.onNodeWithTag(DayKeys.row(on.ref))
        val word = s(R.string.live_channels_notPermitted)
        fun inRow(ref: String, text: String) = compose.onNode(hasText(text) and hasAnyAncestor(hasTestTag(DayKeys.row(ref))), useUnmergedTree = true)
        remote.assertFocused(on.title)
        remote.assertFocused(line)
        remote.assertFocused(s(R.string.live_epg_now))
        assertFocusedWithout(R.string.live_epg_running)
        inRow(on.ref, word).assertIsDisplayed()
        inRow(on.ref, s(R.string.live_epg_now)).assertIsDisplayed()
        // The next one: the sign and the line as well, but no mark.
        remote.down()
        remote.assertFocused(next.title)
        remote.assertFocused(line)
        assertFocusedWithout(R.string.live_epg_now, R.string.live_epg_running)
        inRow(next.ref, word).assertIsDisplayed()
        inRow(next.ref, s(R.string.live_epg_now)).assertDoesNotExist()
        // Out of focus the frame of the running one has the accent, a progress bar it has not.
        assertTrue("no mark", has(marked, accent))
        assertEquals("a frame on the next one", 0, count(compose.onNodeWithTag(DayKeys.row(next.ref)), accent))
        assertTrue("a progress bar", compose.onAllNodesWithText(s(R.string.live_epg_remaining, "19"), substring = true, useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        // A past one says nothing of it.
        remote.up(2)
        remote.assertFocused(past.title)
        assertFocusedWithout(R.string.live_channels_notPermitted, R.string.live_epg_now)
        inRow(past.ref, word).assertDoesNotExist()
        assertCalm()
        assertTrue(backLeaves())
    }

    /** The same with an outage: only what runs says it, and it still says «Läuft». */
    @Test
    fun theRowsOfAFullEveningSayAnOutageOnlyOfWhatRuns() {
        showEvening(disturbed)
        remote.assertFocused(rowOf(2030).title)
        remote.assertFocused(outage)
        remote.assertFocused(s(R.string.live_epg_running))
        compose.onAllNodesWithText(s(R.string.live_channels_disturbed), useUnmergedTree = true).assertCountEquals(1)
        remote.down()
        remote.assertFocused(rowOf(2100).title)
        assertFocusedWithout(R.string.live_channels_disturbed)
    }

    /** Without programme data the focus starts on the day, not on «Einschalten». */
    @Test
    fun theDayWithoutProgrammesDoesNotStartOnSwitchOn() {
        val events = DayEvents()
        show { LiveDayScreen(day(emptyList()), null, events, { _, _ -> }, now = now) }
        remote.ok()
        assertEquals(listOf("day"), events.calls)
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    /** LS-05 and LS-13: a row that names the channel says the word, also where the programme is to come. */
    @Test
    fun theRowsOfTheSearchSayTheWord() {
        fun hit(channel: LiveChannel, start: Long) = testProgramme(channel.id, start, 30, "Sendung ${channel.id}-$start")
            .let { LiveProgrammeCard(ref = it.ref, title = it.title, start = it.start, channel = channel, stop = it.stop) }
        val hits = listOf(hit(refused, now - 10 * MINUTE), hit(refused, now + 60 * MINUTE), hit(newer, now + 60 * MINUTE), hit(disturbed, now + 60 * MINUTE))
        val ui = LiveSearchUi(
            query = LiveProgrammeQuery(text = "sendung"),
            result = Loadable.Ready(LiveProgrammeSearchPage(items = hits, total = 4, offset = 0, genres = emptyList(), missingEpgChannels = 0)),
        )
        val events = object : LiveSearchEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onText(text: String) = Unit
            override fun onWhen(whenStarts: LiveWhen) = Unit
            override fun onGenre(genre: String?) = Unit
            override fun onList(list: LiveZapList) = Unit
            override fun onWatch(channel: LiveChannel) = Unit
            override fun onRetry() = Unit
        }
        show { LiveSearchScreen(ui, null, events, { _, _ -> }, now = now) }
        remote.assertFocused(hits[0].title)
        // The row shows the sign and the word, its label the whole line.
        remote.assertFocused(line)
        assertFocusedWithout(R.string.live_epg_running)
        compose.onAllNodesWithText(s(R.string.live_channels_notPermitted), useUnmergedTree = true).assertCountEquals(2)
        remote.down()
        remote.assertFocused(line)
        remote.down()
        remote.assertFocused(hits[2].title)
        assertFocusedWithout(R.string.live_channels_notPermitted)
        // An outage is only of what runs.
        remote.down()
        remote.assertFocused(hits[3].title)
        assertCalm()
    }

    private val reminder = testProgramme(2, now + 5 * MINUTE, 30, "Sendung 2").let {
        LiveReminder(id = "r1", leadMinutes = LiveReminderLead._5, remindAt = it.start - 5 * MINUTE, state = LiveReminderState.PLANNED, matchState = LiveReminder.MatchState.EXACT, programme = it, channel = refused)
    }

    @Test
    fun theReminderRowSaysTheWord() {
        val events = object : LiveRemindersEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onOpen(reminder: LiveReminder) = Unit
            override fun onChange(reminder: LiveReminder, lead: LiveReminderLead) = Unit
            override fun onRemove(reminder: LiveReminder) = Unit
            override fun onGuide() = Unit
            override fun onRetry() = Unit
        }
        show { LiveRemindersScreen(Loadable.Ready(listOf(reminder)), null, events, { _, _ -> }, now = now) }
        remote.assertFocused("Sendung 2")
        remote.assertFocused(line)
        assertCalm()
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    /** An outage of what runs, in the rows of the search and of the reminders: the sign, and the whole line in the label. */
    @Test
    fun aRowOfWhatRunsSaysTheWholeOutage() {
        val p = testProgramme(4, now - 10 * MINUTE, 30, "Sendung 4")
        show { ProgrammeRow(p, disturbed, null, now, onClick = {}) }
        remote.down()
        remote.assertFocused("Sendung 4")
        remote.assertFocused(outage)
        compose.onNodeWithText(s(R.string.live_channels_disturbed), useUnmergedTree = true).assertIsDisplayed()
    }

    /** The notice of a due reminder: the line, and «Einschalten» stays but is no main button. */
    @Test
    fun theReminderNoticeSaysIt() {
        show { LiveReminderNotice(reminder, now, onWatch = {}, onClose = {}) }
        assertWhole(compose.onNodeWithText(shown, useUnmergedTree = true))
        assertFalse(has(compose.onNodeWithTag(ReminderNoticeKeys.WATCH), accent))
        assertCalm()
    }

    /** Over the picture OK belongs to the notice (`14` 3.13): the picture says what it does, only while it does. */
    @Test
    fun thePictureSaysWhatOkDoesWhileAReminderShows() {
        val done = mutableListOf<String>()
        var due by mutableStateOf(true)
        val plays = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
        show {
            LivePlayerScreen(
                plays, ui, null, PlayerEvents(), autoHide = false, now = { 0L },
                onReminder = { done += "switch" }.takeIf { due }, reminderChannel = refused.takeIf { due },
            )
        }
        val picture = compose.onNodeWithTag(LivePlayerKeys.SURFACE)
        remote.assertFocused(channels[0].name)
        assertEquals(s(R.string.live_channels_watchNumber, "2", refused.name), picture.fetchSemanticsNode().config[SemanticsActions.OnClick].label)
        picture.performSemanticsAction(SemanticsActions.OnClick)
        remote.ok()
        assertEquals(listOf("switch", "switch"), done)
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertDoesNotExist()
        // With the channel list open, and without a notice, OK does something else: nothing is promised.
        remote.left()
        assertFalse(picture.fetchSemanticsNode().config.contains(SemanticsActions.OnClick))
        remote.back()
        due = false
        remote.settle()
        assertFalse(picture.fetchSemanticsNode().config.contains(SemanticsActions.OnClick))
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        assertEquals(2, done.size)
    }

    /**
     * `14` 3.13: over the picture the notice says «OK: einschalten» (`live.tv.reminderHint`), wired
     * as the feature does it, and only while OK on the picture does that: not with the channel list
     * open, not while a number is typed.
     */
    @Test
    fun theNoticeSaysOkSwitchesOnlyWhileItDoes() {
        val done = mutableListOf<String>()
        var okSwitches by mutableStateOf(false)
        val plays = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
        show {
            androidx.compose.foundation.layout.Box {
                LivePlayerScreen(
                    // Channel 12 keeps «1» open: the entry waits for a second digit.
                    plays, ui.copy(all = channels + testChannel(12)), null, PlayerEvents(), autoHide = false, now = { 0L },
                    onReminder = { done += "switch" }, reminderChannel = refused, onReminderOk = { okSwitches = it },
                )
                LiveReminderNotice(reminder, now, onWatch = {}, onClose = {}, okSwitches = okSwitches)
            }
        }
        val hint = compose.onNodeWithText(s(R.string.live_tv_reminderHint))
        remote.assertFocused(channels[0].name)
        hint.assertIsDisplayed()
        remote.left()
        hint.assertDoesNotExist()
        remote.back()
        hint.assertIsDisplayed()
        remote.press(Key.One)
        compose.onNodeWithTag(LiveKeys.NUMBER).assertIsDisplayed()
        hint.assertDoesNotExist()
        remote.back()
        hint.assertIsDisplayed()
        remote.ok()
        assertEquals(listOf("switch"), done)
        // Outside the player nothing takes OK for the notice: it does not say so.
        okSwitches = false
        remote.settle()
        hint.assertDoesNotExist()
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
        assertWhole(compose.onNodeWithText(shown, useUnmergedTree = true))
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

    /**
     * The channel list without the chosen channel, or without any: the focus goes to «Liste: …», with
     * the error picture behind it and from the picture alike; Back leads to where it came from.
     */
    @Test
    fun aListWithoutTheChosenChannelStartsOnItsChoice() {
        val choice = s(R.string.live_player_listOf, s(R.string.live_channels_allChannels))
        val plays = LiveState(channel = refused.copy(state = LiveChannelState.OK), since = 0, picture = true, playing = true)
        var state by mutableStateOf(failed)
        var zap by mutableStateOf(ui)
        show { LivePlayerScreen(state, zap, null, PlayerEvents(), autoHide = false, now = { 0L }) }
        for (list in listOf(channels - refused, emptyList())) {
            zap = ui.copy(zap = list)
            state = failed.copy(list = list)
            remote.settle()
            remote.assertFocused(s(R.string.live_errors_otherChannel))
            remote.ok()
            compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
            remote.assertFocused(choice)
            // ↓ to its first channel and back; without one the focus stays (← and → close the list).
            remote.down()
            remote.assertFocused(list.firstOrNull()?.name ?: choice)
            remote.up()
            remote.assertFocused(choice)
            remote.back()
            remote.assertFocused(s(R.string.live_errors_otherChannel))
            state = plays.copy(list = list)
            remote.settle()
            remote.left()
            remote.assertFocused(choice)
            remote.back()
            remote.assertFocused(refused.name)
        }
        assertTrue(backLeaves())
    }

    /** An error that comes while the channel list is open waits behind it: the focus stays, Back goes step by step. */
    @Test
    fun anErrorBehindTheOpenListMovesNoFocus() {
        val plays = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
        var state by mutableStateOf(plays)
        show { LivePlayerScreen(state, ui, null, PlayerEvents(), autoHide = false, now = { 0L }) }
        for (error in listOf(LiveError.NotPermitted, LiveError.Unreachable)) {
            state = plays
            remote.settle()
            remote.left()
            remote.assertFocused(s(R.string.live_player_current))
            remote.down(3)
            remote.assertFocused(channels[3].name)
            state = plays.copy(picture = false, playing = false, error = error)
            remote.settle()
            compose.mainClock.advanceTimeBy(1_000)
            remote.settle()
            // The same row, the picture of the error not behind the list, and no «Läuft gerade» any more.
            remote.assertFocused(channels[3].name)
            compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
            compose.onNode(hasContentDescription(s(R.string.live_player_current), substring = true)).assertDoesNotExist()
            remote.up()
            remote.assertFocused(channels[2].name)
            // Back: the list, then the button of the error picture, then the player.
            assertFalse(backLeaves())
            remote.back()
            compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
            compose.onNodeWithTag(LivePlayerKeys.ERROR).assertIsDisplayed()
            remote.assertFocused(s(if (error == LiveError.NotPermitted) R.string.live_errors_otherChannel else R.string.live_errors_retry))
            assertTrue(backLeaves())
        }
    }

    /** The same behind the programme guide over the picture. */
    @Test
    fun anErrorBehindTheOpenGuideMovesNoFocus() {
        val from = now - now % (30 * MINUTE)
        val rows = channels.map { LiveGuideRow(it, listOf(testProgramme(it.id, from, 60, "Sendung ${it.id}"), testProgramme(it.id, from + 60 * MINUTE, 60, "Danach ${it.id}"))) }
        val guide = LiveGuideUi(from = from, to = from + 150 * MINUTE, rows = Loadable.Ready(rows), total = rows.size)
        val plays = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
        var state by mutableStateOf(plays)
        show {
            LivePlayerScreen(state, ui, null, PlayerEvents(), autoHide = false, now = { 0L }, guide = { close ->
                LiveGuideScreen(guide, null, GuideEvents(), { _, _ -> }, overlay = true, current = 1, onClose = close, now = now)
            })
        }
        remote.press(Key.Guide)
        remote.assertFocused("Sendung 1")
        remote.right()
        remote.assertFocused("Danach 1")
        state = failed.copy(channel = channels[0])
        remote.settle()
        compose.mainClock.advanceTimeBy(1_000)
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.GUIDE_OVERLAY).assertIsDisplayed()
        remote.assertFocused("Danach 1")
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
        remote.down()
        remote.assertFocused("Danach 2")
        // Back: the guide, then the button of the error picture, then the player.
        assertFalse(backLeaves())
        remote.back()
        compose.onNodeWithTag(LivePlayerKeys.GUIDE_OVERLAY).assertDoesNotExist()
        remote.assertFocused(s(R.string.live_errors_otherChannel))
        assertTrue(backLeaves())
    }

    /** The row of the chosen channel follows the session, not the list: both directions of an old list. */
    @Test
    fun theRowOfTheChosenChannelFollowsTheSession() {
        val fresh = refused.copy(state = LiveChannelState.OK)
        var state by mutableStateOf(LiveState(channel = fresh, list = channels, since = 0, picture = true, playing = true))
        show { LivePlayerScreen(state, ui, null, PlayerEvents(), autoHide = false, now = { 0L }) }
        // An old lock in the list hides no «Läuft gerade» of a channel that plays.
        remote.left()
        remote.assertFocused(s(R.string.live_player_current))
        assertFocusedWithout(R.string.live_channels_notPermitted)
        remote.back()
        // A list from before the lock: a failed start says it, and never «Läuft gerade».
        val before = channels[0]
        state = LiveState(channel = before, list = channels, since = 0, error = LiveError.NotPermitted)
        remote.settle()
        remote.ok()
        remote.assertFocused(before.name)
        remote.assertFocused(line)
        assertFocusedWithout(R.string.live_player_current)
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
        compose.onNode(hasTestTag(LivePlayerKeys.BANNER) and hasText(shown)).assertExists()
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
