package com.slouchcat.app.mobile.live

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextLayoutResult
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveDayUi
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.browse.testing.testChannel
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
import java.time.LocalDate

private const val ACROSS = "w915dp-h412dp-land"
private const val UPRIGHT_TABLET = "w800dp-h1280dp"
private const val MINUTES = 60_000L

/**
 * A channel whose source waits for the confirmation of the administrator (`not_permitted`,
 * `live_channel_not_permitted`, contract 1.50.0) on the pages of the phone app (rule 8, AK-L-296):
 * two widths and 200 % font, the lock, «Noch nicht freigegeben» and who can change it as a whole sentence,
 * never the warning colour, «Gestört» or «Läuft gerade»; every control labelled and at least 48 dp,
 * Back leads out; the player offers only «Anderer Sender». A state this app does not know says
 * nothing (AK-L-292).
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class LiveNotPermittedScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val calls = mutableListOf<String>()
    private val refused = testChannel(2, state = LiveChannelState.NOT_PERMITTED).let { it.copy(now = running(it), next = following(it)) }
    private val newer = testChannel(3, state = LiveChannelState.UNKNOWN_DEFAULT_OPEN_API)
    private val channels = listOf(testChannel(1), refused, newer) + (4L..6L).map { testChannel(it) }

    private val line get() = s(R.string.live_channels_notPermitted) + s(R.string.format_separator) + s(R.string.live_channels_notPermittedText)
    private val sentence get() = hasText(line)

    private var warn = 0

    private fun show(content: @Composable () -> Unit) = compose.setContent {
        LiveTest {
            warn = SlouchcatTheme.colors.warn.toArgb()
            Box(Modifier.fillMaxSize()) { content() }
        }
    }

    /** No outage on the whole screen: neither its words nor the warning colour. */
    private fun assertCalm() {
        for (text in listOf(R.string.live_channels_disturbed, R.string.live_channels_unavailable)) {
            compose.onAllNodes(hasText(s(text), substring = true), useUnmergedTree = true).assertCountEquals(0)
        }
        val bitmap = compose.onRoot().captureToImage().asAndroidBitmap()
        val pixels = IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
        assertFalse("the warning colour is on the screen", pixels.contains(warn))
    }

    private fun assertWhole(node: SemanticsNodeInteraction) {
        val layout = mutableListOf<TextLayoutResult>()
        node.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        val text = layout.single()
        assertFalse("the sentence ends too early", text.multiParagraph.didExceedMaxLines || text.isLineEllipsized(text.lineCount - 1))
        // Not `hasVisualOverflow`: it compares with the widest the line could have been, not with its words.
        assertTrue("the sentence is cut off", text.size.height + 1 >= text.multiParagraph.height)
    }

    /** Back would leave the page: no callback of the page catches it. */
    private fun assertBackLeaves() = assertFalse(compose.activity.onBackPressedDispatcher.hasEnabledCallbacks())

    private fun row(channel: LiveChannel) = hasContentDescription(watch(channel), substring = true) and hasClickAction()

    private fun start() {
        val home = LiveHome(recent = listOf(refused, channels[0]), favorites = listOf(newer), epgAvailable = true, now = listOf(card(running(refused), refused)))
        val events = object : LiveStartEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onWatch(channel: LiveChannel, list: LiveZapList) { calls += "watch:${channel.id}:$list" }
            override fun onClearRecent() = Unit
            override fun onFavorites() = Unit
            override fun onRetry() = Unit
        }
        show { LiveStartScreen(Loadable.Ready(LiveStart(home, total = 6)), null, events) }
        // «Jetzt im Fernsehen»: what runs there, then the quiet line as its own.
        compose.reveal(compose.onNode(hasContentDescription(running(refused).title, substring = true) and hasContentDescription(line, substring = true) and hasClickAction()))
        assertWhole(compose.onAllNodes(sentence, useUnmergedTree = true)[0])
        assertCalm()
        // «Zuletzt gesehen»: the card of the channel says it and still switches on (the player says why not).
        compose.reveal(compose.onNode(row(refused) and hasContentDescription("${watch(refused)}, $line"))).performClick()
        compose.onNode(hasContentDescription("${watch(newer)}, ${s(R.string.live_epg_none)}")).assertExists()
        assertCalm()
        compose.assertEveryControlLabelledAndTappable()
        assertEquals(listOf("watch:2:Recent"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun startPhone() = start()

    @Test @Config(qualifiers = TABLET)
    fun startTablet() = start()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun startPhoneLargeFont() = start()

    private fun list() {
        val events = object : LiveChannelsEvents {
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
        show { LiveChannelsScreen(LiveChannelsUi(all = 6), Paged(Loadable.Ready(channels), 6), null, events) }
        compose.reveal(compose.onNode(row(refused) and hasContentDescription(line, substring = true))).assertIsDisplayed()
        assertWhole(compose.onNode(sentence, useUnmergedTree = true))
        assertCalm()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(row(refused)).performClick()
        // A state of a newer server says nothing: the row as ever.
        compose.reveal(compose.onNode(hasContentDescription("${watch(newer)}, ${s(R.string.live_epg_none)}"))).assertExists()
        assertEquals(listOf("watch:2"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun channelsPhone() = list()

    @Test @Config(qualifiers = TABLET)
    fun channelsTablet() = list()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun channelsPhoneLargeFont() = list()

    private fun favorites() {
        val events = object : LiveFavoritesEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onArrange() = Unit
            override fun onStep(channel: LiveChannel, direction: Int) = Unit
            override fun onRemove(channel: LiveChannel) = Unit
            override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
            override fun onChannels() = Unit
            override fun onRetry() = Unit
        }
        show { LiveFavoritesScreen(Loadable.Ready(listOf(refused, newer).map { it.copy(favorite = true) }), null, null, events) }
        compose.onNode(row(refused) and hasContentDescription(line, substring = true)).performClick()
        assertWhole(compose.onNode(sentence, useUnmergedTree = true))
        assertCalm()
        compose.assertEveryControlLabelledAndTappable()
        assertEquals(listOf("watch:2"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun favoritesPhone() = favorites()

    @Test @Config(qualifiers = TABLET)
    fun favoritesTablet() = favorites()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun favoritesPhoneLargeFont() = favorites()

    private fun showGuide() {
        val from = NOW - 41 * MINUTES
        val rows = listOf(
            LiveGuideRow(refused, listOf(running(refused), following(refused))),
            LiveGuideRow(testChannel(7, state = LiveChannelState.NOT_PERMITTED), emptyList()),
            LiveGuideRow(newer, emptyList()),
        )
        val events = object : LiveGuideEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onAt(at: Long?) = Unit
            override fun onShift(minutes: Int) = Unit
            override fun onList(list: LiveZapList) = Unit
            override fun onNearEnd() = Unit
            override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
            override fun onOpen(ref: String) = Unit
            override fun onMenu(ref: String) = Unit
            override fun onSearch() = Unit
            override fun onRetry() = Unit
        }
        show { LiveGuideScreen(LiveGuideUi(from = from, to = from + 360 * MINUTES, rows = Loadable.Ready(rows), total = 3), null, null, events) }
    }

    /** «Jetzt und danach»: the line under the name; without data never «Sender läuft trotzdem», except where it may run. */
    private fun guide() {
        showGuide()
        val head = hasTestTag(LiveGuideKeys.head(refused.id))
        compose.onNode(head and hasContentDescription("${watch(refused)}, $line")).performClick()
        assertWhole(compose.onNode(sentence and hasAnyAncestor(head), useUnmergedTree = true))
        assertCalm()
        compose.assertEveryControlLabelledAndTappable()
        compose.reveal(compose.onNodeWithTag(LiveGuideKeys.head(newer.id))).assertExists()
        compose.onAllNodes(hasText(s(R.string.live_epg_none))).assertCountEquals(1)
        compose.onAllNodes(hasText(s(R.string.live_epg_noneButPlays))).assertCountEquals(1)
        assertEquals(listOf("watch:2"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun guidePhone() = guide()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun guidePhoneLargeFont() = guide()

    @Test @Config(qualifiers = TABLET)
    fun theGridNeverSaysThatItRuns() {
        showGuide()
        compose.onNodeWithTag(LiveGuideKeys.GRID).assertExists()
        compose.onAllNodes(hasText(s(R.string.live_epg_none))).assertCountEquals(1)
        compose.onAllNodes(hasText(s(R.string.live_epg_noneButPlays))).assertCountEquals(1)
        compose.assertEveryControlLabelledAndTappable()
        assertCalm()
    }

    private fun details() {
        val events = object : LiveProgrammeEvents {
            override fun onBack() { calls += "back" }
            override fun onMenu(ref: String) = Unit
            override fun onGuide() = Unit
            override fun onWatch(channel: LiveChannel) = Unit
            override fun onDetails(ref: String) = Unit
            override fun onChannelProgramme(channel: LiveChannel) = Unit
            override fun onRemind(lead: LiveReminderLead) = Unit
            override fun onForget() = Unit
            override fun onRetry() = Unit
        }
        show { LiveProgrammeScreen(Loadable.Ready(programmeOf(running(refused), refused, watch = true, remind = false)), null, false, null, events) }
        assertWhole(compose.reveal(compose.onNode(hasText(s(R.string.live_errors_notPermitted)), useUnmergedTree = false)))
        assertCalm()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        assertEquals(listOf("back"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun detailsPhone() = details()

    @Test @Config(qualifiers = TABLET)
    fun detailsTablet() = details()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun detailsPhoneLargeFont() = details()

    private fun day() {
        val events = object : LiveDayEvents {
            override fun onBack() { calls += "back" }
            override fun onDay(day: LocalDate) = Unit
            override fun onWatch(channel: LiveChannel) = Unit
            override fun onFavorite() = Unit
            override fun onOpen(ref: String) = Unit
            override fun onMenu(ref: String) = Unit
            override fun onRetry() = Unit
        }
        val programme = LiveDayProgramme(refused, TODAY, ZONE.id, false, emptyList())
        show { LiveDayScreen(LiveDayUi((0L until 7L).map { TODAY.plusDays(it) }, TODAY, Loadable.Ready(programme), refused), null, events) }
        compose.onNode(sentence).assertIsDisplayed()
        assertWhole(compose.onNode(sentence))
        assertCalm()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        assertEquals(listOf("back"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun dayPhone() = day()

    @Test @Config(qualifiers = TABLET)
    fun dayTablet() = day()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun dayPhoneLargeFont() = day()

    private val playerEvents = object : LivePlayerEvents {
        override fun onZap(direction: Int) { calls += "zap:$direction" }
        override fun onSelect(channel: LiveChannel) { calls += "select:${channel.id}" }
        override fun onRetry() { calls += "retry" }
        override fun onChooseList(list: LiveZapList) = Unit
        override fun onBack() { calls += "back" }
        override fun onHome() = Unit
    }

    private fun showPlayer(state: LiveState = LiveState(channel = refused, list = channels, since = 0, error = LiveError.NotPermitted)) {
        val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, loading = false)
        show { LivePlayerScreen(state, ui, null, playerEvents, now = { 0 }, screenReader = true) }
    }

    /** The message of the player: one sentence and one button, both whole inside the error picture. */
    private fun assertMessage() {
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertIsDisplayed()
        val text = compose.onNode(hasText(s(R.string.live_errors_notPermitted)) and hasAnyAncestor(hasTestTag(LivePlayerKeys.ERROR)))
        compose.onNode(hasText(s(R.string.live_errors_retry))).assertDoesNotExist()
        assertWhole(text)
        val stage = compose.onNodeWithTag(LivePlayerKeys.STAGE).fetchSemanticsNode().boundsInRoot
        val button = compose.onNode(hasText(s(R.string.live_errors_otherChannel)) and hasClickAction())
        for (node in listOf(text, button)) {
            val at = node.fetchSemanticsNode()
            assertEquals("clipped by the stage", at.size.height.toFloat(), at.boundsInRoot.height, 0.5f)
            assertTrue("$stage ${at.boundsInRoot}", at.boundsInRoot.top >= stage.top && at.boundsInRoot.bottom <= stage.bottom)
        }
        compose.assertEveryControlLabelledAndTappable()
        assertCalm()
    }

    private fun upright() {
        showPlayer()
        assertMessage()
        // The card under the picture: the same quiet line instead of «Jetzt» and «Danach».
        val info = hasAnyAncestor(hasTestTag(LivePlayerKeys.INFO))
        assertWhole(compose.onNode(sentence and info, useUnmergedTree = true))
        compose.onNode(hasText(s(R.string.live_epg_now)) and info, useUnmergedTree = true).assertDoesNotExist()
        compose.onNode(hasText(s(R.string.live_epg_next)) and info, useUnmergedTree = true).assertDoesNotExist()
        // «Anderer Sender» goes to the list: this channel marked, but not «Läuft gerade».
        compose.onNode(hasText(s(R.string.live_errors_otherChannel)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_player_current), substring = true) and hasClickAction()).assertDoesNotExist()
        compose.reveal(compose.onNode(row(refused) and hasContentDescription(line, substring = true))).assertIsSelected()
        compose.reveal(compose.onNode(row(channels[3]))).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()).performClick()
        assertEquals(listOf("select:4", "back"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun playerUprightPhone() = upright()

    @Test @Config(qualifiers = UPRIGHT_TABLET)
    fun playerUprightTablet() = upright()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun playerUprightPhoneLargeFont() = upright()

    private fun across() {
        showPlayer()
        assertMessage()
        compose.onNode(hasText(s(R.string.live_errors_otherChannel)) and hasClickAction()).performClick()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
        compose.onNode(hasContentDescription(s(R.string.live_player_current), substring = true) and hasClickAction()).assertDoesNotExist()
        compose.reveal(compose.onNode(row(refused) and hasContentDescription(line, substring = true))).assertIsSelected()
        assertWhole(compose.onNode(sentence and hasAnyAncestor(hasTestTag(LivePlayerKeys.PANEL)), useUnmergedTree = true))
        assertCalm()
        compose.reveal(compose.onNode(row(channels[0]))).performClick()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()).performClick()
        assertEquals(listOf("select:1", "back"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = ACROSS)
    fun playerAcrossPhone() = across()

    @Test @Config(qualifiers = TABLET)
    fun playerAcrossTablet() = across()

    @Test @Config(qualifiers = ACROSS, fontScale = 2f)
    fun playerAcrossPhoneLargeFont() = across()

    /** While the server still answers, the banner across says it in place of what runs. */
    @Test @Config(qualifiers = ACROSS)
    fun theBannerSaysItInPlaceOfWhatRuns() {
        showPlayer(LiveState(channel = refused, list = channels, since = 0))
        compose.onNode(hasTestTag(LivePlayerKeys.BANNER) and hasAnyDescendant(sentence), useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasText(running(refused).title), useUnmergedTree = true).assertDoesNotExist()
        assertCalm()
    }

    /** A start error of a newer server: the general message with its two buttons, never an outage. */
    @Test @Config(qualifiers = PHONE)
    fun aGeneralErrorKeepsItsTwoButtons() {
        showPlayer(LiveState(channel = newer, list = channels, since = 0, error = LiveError.Failed))
        compose.onNode(hasText(s(R.string.live_errors_failed))).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_errors_otherChannel)) and hasClickAction()).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_errors_retry)) and hasClickAction()).performClick()
        assertEquals(listOf("retry"), calls)
        compose.assertEveryControlLabelledAndTappable()
        assertCalm()
    }
}
