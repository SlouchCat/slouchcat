package com.slouchcat.app.mobile.live

import androidx.activity.ComponentActivity
import androidx.activity.ComponentDialog
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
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
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveDayEntry
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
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
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveProgrammeQuery
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveError
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.strings.R
import java.time.LocalDate
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowDialog

private const val ACROSS = "w915dp-h412dp-land"
private const val UPRIGHT_TABLET = "w800dp-h1280dp"
private const val NARROW = "de-rCH-w360dp-h800dp"
private const val MEDIUM = "de-rCH-w393dp-h852dp"
private const val MINUTES = 60_000L

/** A main button is light all over; another one only has light letters. */
private const val MAIN_BUTTON = 0.3f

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

    /** The line as a label says it, and as it shows ([sentence]): the dot stays with the word before it. */
    private val line get() = s(R.string.live_channels_notPermitted) + s(R.string.format_separator) + s(R.string.live_channels_notPermittedText)
    private val sentence get() = hasText(s(R.string.live_channels_notPermitted) + "\u00A0" + s(R.string.format_separator).drop(1) + s(R.string.live_channels_notPermittedText))
    private val word get() = hasText(s(R.string.live_channels_notPermitted))
    private val disturbed = testChannel(8, state = LiveChannelState.DISTURBED)
    private val outage get() = s(R.string.live_channels_disturbed) + s(R.string.format_separator) + s(R.string.live_channels_unavailable)

    private var warn = 0
    private var accent = 0
    private var light = 0
    private var nowGround = 0

    private fun show(content: @Composable () -> Unit) = compose.setContent {
        LiveTest {
            warn = SlouchcatTheme.colors.warn.toArgb()
            accent = SlouchcatTheme.colors.accent.toArgb()
            light = SlouchcatTheme.colors.tx.toArgb()
            nowGround = SlouchcatTokens.Color.Live.Cell.Current.toArgb()
            Box(Modifier.fillMaxSize()) { content() }
        }
    }

    /** No outage on the whole screen: neither its words nor the warning colour. */
    private fun assertCalm() {
        for (text in listOf(R.string.live_channels_disturbed, R.string.live_channels_unavailable)) {
            compose.onAllNodes(hasText(s(text), substring = true), useUnmergedTree = true).assertCountEquals(0)
        }
        assertEquals("the warning colour is on the screen", 0f, share(compose.onRoot(), warn))
    }

    /** How much of [node] has [colour], 0 to 1. */
    private fun share(node: SemanticsNodeInteraction, colour: Int): Float {
        val bitmap = node.captureToImage().asAndroidBitmap()
        val pixels = IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
        return pixels.count { it == colour }.toFloat() / pixels.size
    }

    /** Neither «Läuft» nor «noch 29 Min.» (the clock of these tests). */
    private fun assertNothingRuns(minutes: String = "29") {
        for (text in listOf(s(R.string.live_epg_running), s(R.string.live_epg_remaining, minutes))) {
            // (The heading «Jetzt im Fernsehen» has the same words in English.)
            compose.onAllNodes((hasText(text, substring = true) or hasContentDescription(text, substring = true)) and !isHeading(), useUnmergedTree = true).assertCountEquals(0)
        }
    }

    /** What a tap does is not the whole label again. */
    private fun assertTapSays(node: SemanticsNodeInteraction, label: String) =
        assertEquals(label, node.fetchSemanticsNode().config[SemanticsActions.OnClick].label)

    private fun assertWhole(node: SemanticsNodeInteraction) {
        val layout = mutableListOf<TextLayoutResult>()
        node.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        val text = layout.single()
        assertFalse("the sentence ends too early", text.multiParagraph.didExceedMaxLines || text.isLineEllipsized(text.lineCount - 1))
        // Not `hasVisualOverflow`: it compares with the widest the line could have been, not with its words.
        assertTrue("the sentence is cut off", text.size.height + 1 >= text.multiParagraph.height)
        // Every line ends at a space or a hyphen, none inside a word, and none starts with the dot.
        val words = text.layoutInput.text.text
        for (i in 0 until text.lineCount - 1) {
            val end = text.getLineEnd(i)
            assertTrue("«${words.substring(0, end)}|${words.substring(end)}»", words[end - 1] == ' ' || words[end - 1] == '-')
            assertFalse("a line starts with the dot", words.substring(end).trimStart().startsWith("·"))
        }
    }

    /** Back would leave the page: no callback of the page catches it. */
    private fun assertBackLeaves() = assertFalse(compose.activity.onBackPressedDispatcher.hasEnabledCallbacks())

    private fun row(channel: LiveChannel) = hasContentDescription(watch(channel), substring = true) and hasClickAction()

    private fun start() {
        val home = LiveHome(recent = listOf(refused, channels[0]), favorites = listOf(newer), epgAvailable = true, now = listOf(card(running(refused), refused)), soon = listOf(card(following(disturbed), disturbed), card(following(refused), refused)))
        val events = object : LiveStartEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onWatch(channel: LiveChannel, list: LiveZapList) { calls += "watch:${channel.id}:$list" }
            override fun onClearRecent() = Unit
            override fun onFavorites() = Unit
            override fun onRetry() = Unit
        }
        show { LiveStartScreen(Loadable.Ready(LiveStart(home, total = 6)), null, events) }
        // Before the page moves: a card half out of view would measure too low.
        compose.assertEveryControlLabelledAndTappable()
        // «Jetzt im Fernsehen»: what runs there, then the quiet line as its own.
        compose.reveal(compose.onNode(hasContentDescription(running(refused).title, substring = true) and hasContentDescription(line, substring = true) and hasClickAction()))
        assertWhole(compose.onAllNodes(sentence, useUnmergedTree = true)[0])
        assertCalm()
        assertNothingRuns()
        // «Gleich im Fernsehen»: the missing confirmation as well, but no outage of what is to come.
        val soon = compose.reveal(compose.onNode(hasContentDescription(following(disturbed).title, substring = true) and hasClickAction()))
        assertFalse(soon.fetchSemanticsNode().config[SemanticsProperties.ContentDescription].single().contains(s(R.string.live_channels_unavailable)))
        compose.onNode(hasContentDescription(following(refused).title, substring = true) and hasContentDescription(line, substring = true) and hasClickAction()).assertExists()
        assertCalm()
        // «Zuletzt gesehen»: the card of the channel says it and still switches on (the player says why not).
        val recent = compose.reveal(compose.onNode(row(refused) and hasContentDescription("${watch(refused)}, $line")))
        assertTapSays(recent, watch(refused))
        recent.performClick()
        compose.reveal(compose.onNode(hasContentDescription("${watch(newer)}, ${s(R.string.live_epg_none)}")))
        compose.onNode(hasContentDescription("${watch(newer)}, ${s(R.string.live_epg_none)}")).assertExists()
        assertCalm()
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
        assertTapSays(compose.onNode(row(refused)), watch(refused))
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

    private fun showGuide(more: List<LiveGuideRow> = emptyList()) {
        val from = NOW - 41 * MINUTES
        val rows = listOf(
            LiveGuideRow(refused, listOf(running(refused), following(refused))),
            LiveGuideRow(testChannel(7, state = LiveChannelState.NOT_PERMITTED), emptyList()),
            LiveGuideRow(newer, emptyList()),
        ) + more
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
        show { LiveGuideScreen(LiveGuideUi(from = from, to = from + 360 * MINUTES, rows = Loadable.Ready(rows), total = rows.size), null, null, events) }
    }

    /** «Jetzt und danach»: the line under the name; without data never «Sender läuft trotzdem», except where it may run. */
    private fun guide() {
        showGuide()
        val head = hasTestTag(LiveGuideKeys.head(refused.id))
        compose.onNode(head and hasContentDescription("${watch(refused)}, $line")).performClick()
        assertWhole(compose.onNode(sentence and hasAnyAncestor(head), useUnmergedTree = true))
        assertCalm()
        // What is on by the clock keeps its times, without «noch 29 Min.» and the progress.
        val now = compose.onNodeWithTag(LiveGuideKeys.now(refused.id))
        compose.onNode(hasTestTag(LiveGuideKeys.now(refused.id)) and hasContentDescription(range(running(refused)), substring = true)).assertExists()
        assertNothingRuns()
        assertEquals("a progress bar", 0f, share(now, accent))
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

    /**
     * The grid (from 700 dp, so also on a phone on its side): the sign below the logo in the narrow
     * column, the whole line in its label, for an outage too; a cell keeps its times and says
     * nothing of «läuft».
     */
    private fun grid() {
        showGuide(listOf(LiveGuideRow(disturbed, listOf(running(disturbed), following(disturbed)))))
        compose.reveal(compose.onNodeWithTag(LiveGuideKeys.head(refused.id)))
        for ((channel, says) in listOf(refused to line, disturbed to outage)) {
            val head = compose.reveal(compose.onNode(hasTestTag(LiveGuideKeys.head(channel.id)) and hasContentDescription("${watch(channel)}, $says")))
            head.assertIsDisplayed()
            assertTapSays(head, watch(channel))
            // The sign is whole, below the logo and inside its row of 72 dp.
            val sign = compose.onNodeWithTag(LiveGuideKeys.sign(channel.id), useUnmergedTree = true)
            sign.assertIsDisplayed()
            val inner = sign.fetchSemanticsNode()
            val outer = head.fetchSemanticsNode()
            assertEquals("the sign is cut off", inner.size.height.toFloat(), inner.boundsInRoot.height, 0.5f)
            assertTrue("${inner.positionInRoot.y} + ${inner.size.height}", inner.positionInRoot.y + inner.size.height <= outer.positionInRoot.y + outer.size.height)
            assertTrue(share(sign, warn) > 0f == (channel == disturbed))
        }
        compose.onAllNodes(hasTestTag(LiveGuideKeys.sign(newer.id)), useUnmergedTree = true).assertCountEquals(0)
        // A cell says the status beside its channel (an outage only of what runs); one that is not
        // allowed looks like one to come: no frame, no progress, no «läuft».
        fun name(channel: LiveChannel, status: Int) = "${channel.name}, ${s(status)}"
        val lockedName = name(refused, R.string.live_channels_notPermitted)
        compose.onNode(hasContentDescription(s(R.string.live_guide_cellNow, lockedName, running(refused).title, range(running(refused))))).assertDoesNotExist()
        val cell = compose.onNode(hasContentDescription(s(R.string.live_guide_cell, lockedName, running(refused).title, range(running(refused)))) and hasClickAction())
        assertEquals("a frame or a progress bar", 0f, share(cell, accent))
        compose.onNode(hasContentDescription(s(R.string.live_guide_cellNow, name(disturbed, R.string.live_channels_disturbed), running(disturbed).title, range(running(disturbed)))) and hasClickAction()).assertExists()
        compose.onNode(hasContentDescription(s(R.string.live_guide_cell, disturbed.name, following(disturbed).title, range(following(disturbed)))) and hasClickAction()).assertExists()
        compose.onAllNodes(hasText(s(R.string.live_epg_none))).assertCountEquals(1)
        compose.onAllNodes(hasText(s(R.string.live_epg_noneButPlays))).assertCountEquals(1)
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNodeWithTag(LiveGuideKeys.head(refused.id))).performClick()
        assertEquals(listOf("watch:2"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = TABLET)
    fun gridTablet() = grid()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun gridTabletLargeFont() = grid()

    @Test @Config(qualifiers = ACROSS)
    fun gridPhoneAcross() = grid()

    @Test @Config(qualifiers = ACROSS, fontScale = 2f)
    fun gridPhoneAcrossLargeFont() = grid()

    private fun showSheet(channel: LiveChannel, running: Boolean) {
        val actions = object : ProgrammeActions {
            override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
            override fun onDetails(ref: String) = Unit
            override fun onChannelProgramme(channel: LiveChannel) = Unit
            override fun onRemind(lead: LiveReminderLead) = Unit
            override fun onForget() = Unit
            override fun onRetry() = Unit
        }
        val p = if (running) running(channel) else following(channel)
        show { ProgrammeSheet(Loadable.Ready(programmeOf(p, channel, watch = running, remind = !running)), null, false, actions, onClose = { calls += "close" }) }
    }

    /** The sheet of a cell has the words, also of what is to come, and «Einschalten» stays. */
    private fun sheet() {
        showSheet(refused, running = true)
        assertWhole(compose.onNode(sentence, useUnmergedTree = true))
        // With the margin of the line above it, not at the edge of the sheet.
        val status = compose.onNodeWithTag(ProgrammeKeys.STATUS, useUnmergedTree = true).fetchSemanticsNode()
        val line = compose.onNode(hasText(refused.name + s(R.string.format_separator), substring = true)).fetchSemanticsNode()
        assertEquals(line.boundsInRoot.left, status.boundsInRoot.left, 1f)
        assertCalm()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.WATCH)).performClick()
        assertEquals(listOf("close", "watch:2"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun sheetPhone() = sheet()

    @Test @Config(qualifiers = ACROSS)
    fun sheetPhoneAcross() = sheet()

    @Test @Config(qualifiers = TABLET)
    fun sheetTablet() = sheet()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun sheetPhoneLargeFont() = sheet()

    @Test @Config(qualifiers = PHONE)
    fun theSheetOfWhatIsToComeSaysItBesideTheReminder() {
        showSheet(refused, running = false)
        compose.onNode(sentence, useUnmergedTree = true).assertExists()
        compose.onNodeWithTag(ProgrammeKeys.REMIND).assertExists()
        assertCalm()
    }

    @Test @Config(qualifiers = PHONE)
    fun theSheetSaysAnOutageOnlyOfWhatRuns() {
        showSheet(disturbed, running = false)
        assertCalm()
    }

    @Test @Config(qualifiers = PHONE)
    fun theSheetSaysAnOutageOfWhatRuns() {
        showSheet(disturbed, running = true)
        compose.onNode(hasText(s(R.string.live_channels_disturbed)), useUnmergedTree = true).assertExists()
    }

    private fun showDetails(programme: LiveProgramme) {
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
        show { LiveProgrammeScreen(Loadable.Ready(programme), null, false, null, events) }
    }

    private fun details() {
        showDetails(programmeOf(running(refused), refused, watch = true, remind = false))
        // The times stay in the head; the note, then the buttons: no «Läuft · noch 29 Min.» and no progress.
        compose.onNode(hasText(range(running(refused)), substring = true)).assertExists()
        assertWhole(compose.reveal(compose.onNode(hasText(s(R.string.live_errors_notPermitted)), useUnmergedTree = false)))
        assertCalm()
        assertNothingRuns()
        assertEquals("a progress bar", 0f, share(compose.onRoot(), accent))
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.WATCH)).assertIsDisplayed()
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

    /** A programme to come: the note beside «Erinnern»; an outage is only of what runs. */
    @Test @Config(qualifiers = PHONE)
    fun theDetailsOfWhatIsToComeSayItBesideTheReminder() {
        showDetails(programmeOf(following(refused), refused, watch = false, remind = true))
        compose.reveal(compose.onNode(hasText(s(R.string.live_errors_notPermitted)))).assertIsDisplayed()
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.REMIND)).assertIsDisplayed()
        assertCalm()
    }

    @Test @Config(qualifiers = PHONE)
    fun theDetailsOfWhatIsToComeSayNothingOfAnOutage() {
        showDetails(programmeOf(following(disturbed), disturbed, watch = false, remind = true))
        compose.onNode(hasText(s(R.string.live_errors_unreachable, disturbed.name))).assertDoesNotExist()
        assertCalm()
    }

    private val reminder = LiveReminder(
        "r1", LiveReminderLead._5, following(refused).start - 5 * MINUTES, LiveReminderState.PLANNED, LiveReminder.MatchState.EXACT, following(refused), refused,
    )

    /** LS-13: the row names the channel and shows the word; its label says the whole line. */
    private fun reminders() {
        val events = object : LiveRemindersEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onOpen(reminder: LiveReminder) = Unit
            override fun onChange(reminder: LiveReminder, lead: LiveReminderLead) = Unit
            override fun onRemove(reminder: LiveReminder) = Unit
            override fun onGuide() = Unit
            override fun onRetry() = Unit
        }
        show { LiveRemindersScreen(Loadable.Ready(listOf(reminder)), null, events) }
        compose.onNode(hasContentDescription(following(refused).title, substring = true) and hasContentDescription(line, substring = true) and hasClickAction()).assertIsDisplayed()
        assertWhole(compose.onNode(word, useUnmergedTree = true))
        assertCalm()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun remindersPhone() = reminders()

    @Test @Config(qualifiers = TABLET)
    fun remindersTablet() = reminders()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun remindersPhoneLargeFont() = reminders()

    /** The band of a due reminder: the word below its text; «Einschalten» stays, not as the main button. */
    private fun band() {
        show { LiveReminderBand(reminder, NOW + 24 * MINUTES, onWatch = { calls += "watch" }, onClose = { calls += "close" }) }
        assertWhole(compose.onNode(word, useUnmergedTree = true))
        assertCalm()
        assertTrue("a main button", share(compose.onNodeWithTag(LiveReminderBandKeys.WATCH), light) < MAIN_BUTTON)
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasText(s(R.string.live_reminder_switchOn)) and hasClickAction()).performClick()
        assertEquals(listOf("watch"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun bandPhone() = band()

    @Test @Config(qualifiers = TABLET)
    fun bandTablet() = band()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun bandPhoneLargeFont() = band()

    /**
     * The band in its host (its margins take 2 × 16 dp) in German, whose word is the longest: no text
     * breaks inside a word, «Einschalten» is one line, and everything stays between the margins.
     */
    private fun hostedBand(reminder: LiveReminder = this.reminder) {
        show { LiveReminderBandHost(reminder, NOW + 24 * MINUTES, onWatch = { calls += "watch" }, onClose = { calls += "close" }) }
        assertEquals("Noch nicht freigegeben", s(R.string.live_channels_notPermitted))
        val band = compose.onNodeWithTag(LiveReminderBandKeys.BAND).fetchSemanticsNode()
        val root = compose.onRoot().fetchSemanticsNode()
        // (The node is the content of the band, inside its own 14 and 4 dp.)
        assertEquals(with(compose.density) { (16 + 14).dp.toPx() }, band.boundsInRoot.left, 1f)
        assertEquals(root.size.width - with(compose.density) { (16 + 4).dp.toPx() }, band.boundsInRoot.right, 1f)
        val text = compose.onNode(hasText(reminder.programme.title, substring = true), useUnmergedTree = true)
        val button = compose.onNode(hasText(s(R.string.live_reminder_switchOn)), useUnmergedTree = true)
        assertWhole(text)
        if (reminder.channel == refused) assertWhole(compose.onNode(word, useUnmergedTree = true))
        val layout = mutableListOf<TextLayoutResult>()
        button.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        assertEquals("the button breaks", 1, layout.single().lineCount)
        for (node in listOf(text, button, compose.onNodeWithTag(LiveReminderBandKeys.CLOSE))) {
            val at = node.fetchSemanticsNode()
            assertEquals("cut off at the side", at.size.width.toFloat(), at.boundsInRoot.width, 0.5f)
            assertTrue("${band.boundsInRoot} ${at.boundsInRoot}", at.boundsInRoot.left >= band.boundsInRoot.left && at.boundsInRoot.right <= band.boundsInRoot.right)
        }
        assertCalm()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasText(s(R.string.live_reminder_switchOn)) and hasClickAction()).performClick()
        compose.onNodeWithTag(LiveReminderBandKeys.CLOSE).performClick()
        assertEquals(listOf("watch", "close"), calls)
    }

    @Test @Config(qualifiers = NARROW)
    fun bandInItsHost360() = hostedBand()

    @Test @Config(qualifiers = NARROW, fontScale = 1.15f)
    fun bandInItsHost360At115() = hostedBand()

    @Test @Config(qualifiers = NARROW, fontScale = 1.3f)
    fun bandInItsHost360At130() = hostedBand()

    @Test @Config(qualifiers = NARROW, fontScale = 2f)
    fun bandInItsHost360At200() = hostedBand()

    @Test @Config(qualifiers = MEDIUM)
    fun bandInItsHost393() = hostedBand()

    @Test @Config(qualifiers = MEDIUM, fontScale = 1.15f)
    fun bandInItsHost393At115() = hostedBand()

    @Test @Config(qualifiers = MEDIUM, fontScale = 1.3f)
    fun bandInItsHost393At130() = hostedBand()

    @Test @Config(qualifiers = MEDIUM, fontScale = 2f)
    fun bandInItsHost393At200() = hostedBand()

    /** Every reminder: one long word of its title is enough (no lock here). */
    @Test @Config(qualifiers = NARROW)
    fun aLongWordInTheTitleStaysWhole() = hostedBand(
        reminder.copy(channel = channels[0], programme = following(refused).copy(title = "Nachrichtensendung")),
    )

    /** A column of six short lines beside the button is no room either: the band would be higher than with the button below. */
    @Test @Config(qualifiers = NARROW)
    fun theButtonGoesBelowWhereThatIsLower() {
        hostedBand(reminder.copy(channel = channels[0], programme = following(refused).copy(title = "Das Berghaus")))
        val text = compose.onNode(hasText("Das Berghaus", substring = true), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val button = compose.onNodeWithTag(LiveReminderBandKeys.WATCH).fetchSemanticsNode().boundsInRoot
        assertTrue("$text $button", button.top >= text.bottom)
    }

    /** The room decides, not the font: where both fit, the button stays beside the text, also at 200 %. */
    @Test @Config(qualifiers = "de-rCH-w800dp-h1280dp", fontScale = 2f)
    fun withRoomTheButtonStaysBesideTheText() {
        show { LiveReminderBandHost(reminder, NOW + 24 * MINUTES, onWatch = {}, onClose = {}) }
        val text = compose.onNode(hasText(reminder.programme.title, substring = true), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val button = compose.onNodeWithTag(LiveReminderBandKeys.WATCH).fetchSemanticsNode().boundsInRoot
        assertTrue("$text $button", button.left >= text.right)
    }

    /** LS-05: the word in the rows (the whole line in their labels), also of what is to come; a running one keeps its times without the progress. */
    private fun search() {
        val hits = listOf(card(running(refused), refused), card(following(refused), refused), card(following(newer), newer))
        val events = object : LiveSearchEvents {
            override fun onBack() { calls += "back" }
            override fun onText(text: String) = Unit
            override fun onWhen(whenStarts: LiveWhen) = Unit
            override fun onGenre(genre: String?) = Unit
            override fun onList(list: LiveZapList) = Unit
            override fun onOpen(ref: String) = Unit
            override fun onMenu(ref: String) = Unit
            override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
            override fun onRetry() = Unit
        }
        val ui = LiveSearchUi(
            query = LiveProgrammeQuery(text = "Test", whenStarts = LiveWhen.Week),
            result = Loadable.Ready(LiveProgrammeSearchPage(hits, total = 3, offset = 0, genres = emptyList(), missingEpgChannels = 0)),
        )
        show { LiveSearchScreen(ui, null, events) }
        for (hit in hits.take(2)) {
            compose.reveal(compose.onNode(hasContentDescription(hit.title, substring = true) and hasContentDescription(line, substring = true)))
        }
        compose.onNode(hasContentDescription(hits[2].title, substring = true) and hasContentDescription(s(R.string.live_channels_notPermitted), substring = true)).assertDoesNotExist()
        assertNothingRuns()
        assertCalm()
        compose.reveal(compose.onNode(hasContentDescription(s(R.string.live_programme_watchLabel, hits[0].title, refused.name)) and hasClickAction())).performClick()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        assertEquals(listOf("watch:2", "back"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun searchPhone() = search()

    @Test @Config(qualifiers = TABLET)
    fun searchTablet() = search()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun searchPhoneLargeFont() = search()

    /** LS-15 with data: the row of what is on keeps its times, without «Läuft» and the progress. */
    @Test @Config(qualifiers = PHONE)
    fun theRowsOfTheDaySayNothingOfRunning() {
        showDay(LiveDayProgramme(refused, TODAY, ZONE.id, true, listOf(LiveDayEntry(programme = running(refused)), LiveDayEntry(programme = following(refused)))))
        compose.reveal(compose.onNode(hasContentDescription(running(refused).title, substring = true) and hasContentDescription(range(running(refused)), substring = true))).assertExists()
        assertNothingRuns()
        assertCalm()
    }

    private val wholeDay = testDay(2, TODAY.atStartOfDay(ZONE).toInstant().toEpochMilli())

    /** The row (its details) of the half hour from [hour]:[minute], and what shows in it. */
    private fun half(hour: Int, minute: Int) = wholeDay.single { it.start == TODAY.atTime(hour, minute).atZone(ZONE).toInstant().toEpochMilli() }
    private fun rowOf(p: LiveProgrammeBrief) = hasContentDescription(p.title, substring = true) and hasContentDescription(range(p), substring = true) and hasClickAction()

    /**
     * LS-15 with a whole day opens on what is on now (`14` 3.15), far below its head with the line:
     * what is on and what is to come say the missing confirmation themselves. What is on stays marked,
     * by its ground and «Jetzt», never by «Läuft» or the progress.
     */
    private fun evening() {
        showDay(LiveDayProgramme(refused, TODAY, ZONE.id, true, wholeDay.map { LiveDayEntry(programme = it) }))
        compose.waitForIdle()
        compose.onAllNodes(hasTestTag(LiveDayKeys.WATCH)).assertCountEquals(0)
        compose.onAllNodes(sentence, useUnmergedTree = true).assertCountEquals(0)
        val on = half(20, 30)
        val next = half(21, 0)
        val now = s(R.string.live_epg_now)
        for (p in listOf(on, next)) {
            compose.reveal(compose.onNode(rowOf(p) and hasContentDescription(line, substring = true))).assertIsDisplayed()
            assertWhole(compose.onNode(word and hasAnyAncestor(rowOf(p)), useUnmergedTree = true))
        }
        compose.reveal(compose.onNode(rowOf(on) and hasContentDescription(now, substring = true)))
        compose.onNode(hasText(now) and hasAnyAncestor(rowOf(on)), useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(rowOf(next) and hasContentDescription(now, substring = true)).assertDoesNotExist()
        assertTrue("no mark", share(compose.onNode(rowOf(on)), nowGround) > 0.5f)
        assertEquals("a mark on the next one", 0f, share(compose.onNode(rowOf(next)), nowGround))
        // A past one says nothing of it.
        val past = compose.reveal(compose.onNode(rowOf(half(20, 0))))
        assertFalse(past.fetchSemanticsNode().config[SemanticsProperties.ContentDescription].single().contains(s(R.string.live_channels_notPermitted)))
        assertNothingRuns("19")
        assertEquals("a progress bar", 0f, share(compose.onRoot(), accent))
        assertCalm()
        // The controls of its row in the middle of the page (the ones at its edges are cut off there).
        compose.reveal(compose.onNode(rowOf(on)))
        for (label in listOf(on.title, s(R.string.live_programme_watchLabel, on.title, refused.name), s(R.string.live_guide_actions, on.title))) {
            val bounds = compose.onAllNodes(hasContentDescription(label, substring = label == on.title) and hasClickAction()).fetchSemanticsNodes()
                .filter { label != on.title || it.config[SemanticsProperties.ContentDescription].single().startsWith(label) }
                .first().touchBoundsInRoot
            assertTrue("«$label» $bounds", with(compose.density) { minOf(bounds.width, bounds.height).toDp() } >= 47.5.dp)
        }
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun eveningPhone() = evening()

    @Test @Config(qualifiers = UPRIGHT_TABLET)
    fun eveningTablet() = evening()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun eveningPhoneLargeFont() = evening()

    /** The same with an outage: only what runs says it, beside its progress. */
    @Test @Config(qualifiers = PHONE)
    fun theEveningSaysAnOutageOnlyOfWhatRuns() {
        showDay(LiveDayProgramme(disturbed, TODAY, ZONE.id, true, wholeDay.map { LiveDayEntry(programme = it) }), disturbed)
        compose.waitForIdle()
        compose.onNode(rowOf(half(20, 30)) and hasContentDescription(outage, substring = true) and hasContentDescription(s(R.string.live_epg_remaining, "19"), substring = true)).assertIsDisplayed()
        compose.onAllNodes(hasText(s(R.string.live_channels_disturbed)), useUnmergedTree = true).assertCountEquals(1)
        compose.onNode(rowOf(half(21, 0)) and hasContentDescription(outage, substring = true)).assertDoesNotExist()
    }

    private fun showDay(programme: LiveDayProgramme, channel: LiveChannel = refused) {
        val events = object : LiveDayEvents {
            override fun onBack() { calls += "back" }
            override fun onDay(day: LocalDate) = Unit
            override fun onWatch(channel: LiveChannel) = Unit
            override fun onFavorite() = Unit
            override fun onOpen(ref: String) = Unit
            override fun onMenu(ref: String) = Unit
            override fun onRetry() = Unit
        }
        show { LiveDayScreen(LiveDayUi((0L until 7L).map { TODAY.plusDays(it) }, TODAY, Loadable.Ready(programme), channel), null, events) }
    }

    private fun day() {
        showDay(LiveDayProgramme(refused, TODAY, ZONE.id, false, emptyList()))
        compose.onNode(sentence).assertIsDisplayed()
        assertTrue("a main button", share(compose.onNodeWithTag(LiveDayKeys.WATCH), light) < MAIN_BUTTON)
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
        // The card under the picture keeps the name: the error picture above and the row below say
        // it, the card not a third time, and neither «Jetzt» nor «Danach».
        val info = hasAnyAncestor(hasTestTag(LivePlayerKeys.INFO))
        compose.onNode(hasText(refused.name) and info, useUnmergedTree = true).assertExists()
        compose.onNode(sentence and info, useUnmergedTree = true).assertDoesNotExist()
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
        // The open list is the answer: the error picture is not behind it. Back closes the list first.
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertIsDisplayed()
        assertBackLeaves()
        compose.onNode(hasText(s(R.string.live_errors_otherChannel)) and hasClickAction()).performClick()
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

    private val plays = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
    private val playerUi = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, loading = false)

    /** An error that comes while the list across is open waits behind it; its rows follow, Back goes step by step. */
    @Test @Config(qualifiers = ACROSS)
    fun anErrorBehindTheOpenListWaits() {
        var state by mutableStateOf(plays)
        show { LivePlayerScreen(state, playerUi, null, playerEvents, now = { 0 }, screenReader = true) }
        compose.onNode(hasContentDescription(s(R.string.live_player_channelList)) and hasClickAction()).performClick()
        val playing = hasContentDescription(s(R.string.live_player_current), substring = true) and hasClickAction()
        compose.onNode(playing).assertExists()
        state = plays.copy(picture = false, playing = false, error = LiveError.Unreachable)
        compose.waitForIdle()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
        // A failed start never says «Läuft gerade»; the chosen row stays marked.
        compose.onNode(playing).assertDoesNotExist()
        compose.onNode(row(channels[0])).assertIsSelected()
        compose.assertEveryControlLabelledAndTappable()
        assertFalse("Back leaves with the list open", !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks())
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertIsDisplayed()
        assertBackLeaves()
        assertEquals(emptyList<String>(), calls)
    }

    /** The same with the sheet «Programm» upright: it stays open, then the error picture shows. */
    @Test @Config(qualifiers = PHONE)
    fun anErrorBehindTheOpenGuideWaits() {
        var state by mutableStateOf(plays)
        val from = NOW - 41 * MINUTES
        val rows = listOf(LiveGuideRow(channels[0], listOf(running(channels[0]))))
        val events = object : LiveGuideEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onAt(at: Long?) = Unit
            override fun onShift(minutes: Int) = Unit
            override fun onList(list: LiveZapList) = Unit
            override fun onNearEnd() = Unit
            override fun onWatch(channel: LiveChannel) = Unit
            override fun onOpen(ref: String) = Unit
            override fun onMenu(ref: String) = Unit
            override fun onSearch() = Unit
            override fun onRetry() = Unit
        }
        show {
            LivePlayerScreen(state, playerUi, null, playerEvents, now = { 0 }, screenReader = true, guide = { close ->
                LiveGuideSheet(LiveGuideUi(from = from, to = from + 360 * MINUTES, rows = Loadable.Ready(rows), total = 1), null, events, onClose = close)
            })
        }
        compose.reveal(compose.onNode(hasText(s(R.string.live_player_guide)) and hasClickAction())).performClick()
        compose.onNodeWithTag(LiveGuideKeys.head(1)).assertIsDisplayed()
        state = plays.copy(picture = false, playing = false, error = LiveError.NotPermitted)
        compose.waitForIdle()
        compose.onNodeWithTag(LiveGuideKeys.head(1)).assertIsDisplayed()
        // Back closes the sheet (a window of its own), then the error picture is there.
        compose.runOnUiThread { (ShadowDialog.getLatestDialog() as ComponentDialog).onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onNodeWithTag(LiveGuideKeys.head(1)).assertDoesNotExist()
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertIsDisplayed()
        assertBackLeaves()
        assertEquals(emptyList<String>(), calls)
    }

    /** The row and the card of the chosen channel follow the session, not the list: both directions of an old list. */
    private fun followsTheSession(across: Boolean) {
        var state by mutableStateOf(plays.copy(channel = refused.copy(state = LiveChannelState.OK)))
        // Also the now and next read apart still has the old lock.
        show { LivePlayerScreen(state, playerUi.copy(nowNext = refused), null, playerEvents, now = { 0 }, screenReader = true) }
        if (across) compose.onNode(hasContentDescription(s(R.string.live_player_channelList)) and hasClickAction()).performClick()
        val playing = hasContentDescription(s(R.string.live_player_current), substring = true) and hasClickAction()
        // An old lock hides no «Läuft gerade» of a channel that plays, and shows nowhere.
        compose.reveal(compose.onNode(row(refused) and playing)).assertIsSelected()
        compose.onAllNodes(sentence, useUnmergedTree = true).assertCountEquals(0)
        // A list from before the lock: a failed start says it, and never «Läuft gerade».
        state = LiveState(channel = channels[0], list = channels, since = 0, error = LiveError.NotPermitted)
        compose.waitForIdle()
        compose.onNode(playing).assertDoesNotExist()
        compose.reveal(compose.onNode(row(channels[0]) and hasContentDescription(line, substring = true))).assertIsSelected()
        assertCalm()
    }

    @Test @Config(qualifiers = PHONE)
    fun theChosenChannelFollowsTheSessionUpright() = followsTheSession(across = false)

    @Test @Config(qualifiers = ACROSS)
    fun theChosenChannelFollowsTheSessionAcross() = followsTheSession(across = true)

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
