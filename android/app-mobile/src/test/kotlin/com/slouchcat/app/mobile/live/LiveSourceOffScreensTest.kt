package com.slouchcat.app.mobile.live

import androidx.activity.ComponentActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasAnyAncestor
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
import com.slouchcat.core.api.generated.models.LiveProgrammeSearchPage
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.LiveReminderState
import com.slouchcat.core.browse.live.LiveChannelStatus
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveDayUi
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.LiveSearchUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.design.SlouchcatTheme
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

private const val ACROSS = "w915dp-h412dp-land"
private const val MINUTES = 60_000L

/** A main button is light all over; another one only has light letters. */
private const val MAIN_BUTTON = 0.3f

/**
 * A channel whose every source the administrator turned off (`source_off`, contract 1.54.0, seventh
 * addendum to question 37, point 7, Z-7a to Z-7c) on the pages of the phone app (rule 8): two widths
 * and 200 % font; the logo dimmed, «Ausgeschaltet» and who can change it as a whole sentence in strong
 * text, the sign of a switch where the lock would stand; never the lock, the warning colour,
 * «Gestört», «Läuft» or a progress; switching on stays possible, but not as the main button; every
 * control labelled and at least 48 dp, Back leads out.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class LiveSourceOffScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val calls = mutableListOf<String>()
    private val off = testChannel(2, state = LiveChannelState.SOURCE_OFF).let { it.copy(now = running(it), next = following(it)) }
    private val channels = listOf(testChannel(1), off) + (3L..5L).map { testChannel(it) }

    /** The line as a label says it, and as it shows ([sentence]): the dot stays with the word before it. */
    private val line get() = s(R.string.live_channels_sourceOff) + s(R.string.format_separator) + s(R.string.live_channels_notPermittedText)
    private val sentence get() = hasText(s(R.string.live_channels_sourceOff) + " " + s(R.string.format_separator).drop(1) + s(R.string.live_channels_notPermittedText))
    private val word get() = hasText(s(R.string.live_channels_sourceOff))

    private var warn = 0
    private var accent = 0
    private var light = 0
    private var plate = 0

    private fun show(content: @Composable () -> Unit) = compose.setContent {
        LiveTest {
            warn = SlouchcatTheme.colors.warn.toArgb()
            accent = SlouchcatTheme.colors.accent.toArgb()
            light = SlouchcatTheme.colors.tx.toArgb()
            plate = SlouchcatTheme.colors.s3.toArgb()
            Box(Modifier.fillMaxSize()) { content() }
        }
    }

    /** How much of [node] has [colour], 0 to 1. */
    private fun share(node: SemanticsNodeInteraction, colour: Int): Float {
        val bitmap = node.captureToImage().asAndroidBitmap()
        val pixels = IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
        return pixels.count { it == colour }.toFloat() / pixels.size
    }

    /** No outage and no lock on the whole screen: neither their words, the warning colour nor the lock's sentence. */
    private fun assertCalm() {
        for (text in listOf(R.string.live_channels_disturbed, R.string.live_channels_unavailable, R.string.live_channels_notPermitted, R.string.live_errors_notPermitted)) {
            compose.onAllNodes(hasText(s(text), substring = true), useUnmergedTree = true).assertCountEquals(0)
        }
        assertEquals("the warning colour is on the screen", 0f, share(compose.onRoot(), warn))
    }

    /** Neither «Läuft» nor «noch 29 Min.» (the clock of these tests), on the screen or inside [within]. */
    private fun assertNothingRuns(minutes: String = "29", within: SemanticsMatcher? = null) {
        for (text in listOf(s(R.string.live_epg_running), s(R.string.live_epg_remaining, minutes))) {
            val says = (hasText(text, substring = true) or hasContentDescription(text, substring = true)) and !isHeading()
            compose.onAllNodes(if (within == null) says else says and (within or hasAnyAncestor(within)), useUnmergedTree = true).assertCountEquals(0)
        }
    }

    private fun assertWhole(node: SemanticsNodeInteraction) {
        val layout = mutableListOf<TextLayoutResult>()
        node.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        val text = layout.single()
        assertFalse("the sentence ends too early", text.multiParagraph.didExceedMaxLines || text.isLineEllipsized(text.lineCount - 1))
        assertTrue("the sentence is cut off", text.size.height + 1 >= text.multiParagraph.height)
        val words = text.layoutInput.text.text
        for (i in 0 until text.lineCount - 1) {
            val end = text.getLineEnd(i)
            assertFalse("a line starts with the dot", words.substring(end).trimStart().startsWith("·"))
        }
        // The word stays as strong as the text around it: only the pictures dim.
        assertTrue("the word is not in the light text", share(node, light) > 0f)
    }

    /** The plate of a logo shows as it is on a channel that plays, and dimmed on one whose sources are off. */
    private fun assertDimmed(dimmed: SemanticsNodeInteraction, plain: SemanticsNodeInteraction) {
        assertEquals("the logo is not dimmed", 0f, share(dimmed, plate))
        assertTrue("the plate of a channel that plays is missing", share(plain, plate) > 0f)
    }

    private fun assertBackLeaves() = assertFalse(compose.activity.onBackPressedDispatcher.hasEnabledCallbacks())

    private fun row(channel: LiveChannel) = hasContentDescription(watch(channel), substring = true) and hasClickAction()

    /** LS-02: the row says it, its logo dims, a tap still switches on. */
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
        show { LiveChannelsScreen(LiveChannelsUi(all = 5), Paged(Loadable.Ready(channels), 5), null, events) }
        val offRow = compose.reveal(compose.onNode(row(off) and hasContentDescription("${watch(off)}, $line")))
        offRow.assertIsDisplayed()
        assertWhole(compose.onNode(sentence, useUnmergedTree = true))
        assertDimmed(offRow, compose.onNode(row(channels[0])))
        assertCalm()
        assertNothingRuns()
        compose.assertEveryControlLabelledAndTappable()
        assertEquals(watch(off), offRow.fetchSemanticsNode().config[SemanticsActions.OnClick].label)
        offRow.performClick()
        assertEquals(listOf("watch:2"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun channelsPhone() = list()

    @Test @Config(qualifiers = TABLET)
    fun channelsTablet() = list()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun channelsPhoneLargeFont() = list()

    /** LS-01: «Zuletzt gesehen» and «Jetzt im Fernsehen» say it; nothing runs there. */
    @Test @Config(qualifiers = PHONE)
    fun startSaysItAndNothingRuns() {
        val home = LiveHome(recent = listOf(off, channels[0]), favorites = emptyList(), epgAvailable = true, now = listOf(card(running(off), off)), soon = listOf(card(following(off), off)))
        val events = object : LiveStartEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onWatch(channel: LiveChannel, list: LiveZapList) { calls += "watch:${channel.id}:$list" }
            override fun onClearRecent() = Unit
            override fun onFavorites() = Unit
            override fun onRetry() = Unit
        }
        show { LiveStartScreen(Loadable.Ready(LiveStart(home, total = 5)), null, events) }
        compose.assertEveryControlLabelledAndTappable()
        compose.reveal(compose.onNode(hasContentDescription(running(off).title, substring = true) and hasContentDescription(line, substring = true) and hasClickAction()))
        compose.onNode(hasContentDescription(following(off).title, substring = true) and hasContentDescription(line, substring = true) and hasClickAction()).assertExists()
        assertNothingRuns()
        assertEquals("a progress bar", 0f, share(compose.onRoot(), accent))
        assertCalm()
        compose.reveal(compose.onNode(row(off) and hasContentDescription("${watch(off)}, $line"))).performClick()
        assertEquals(listOf("watch:2:Recent"), calls)
        assertBackLeaves()
    }

    private fun showGuide(across: Boolean) {
        val from = NOW - 41 * MINUTES
        val rows = listOf(
            LiveGuideRow(off, listOf(running(off), following(off))),
            LiveGuideRow(testChannel(7, state = LiveChannelState.SOURCE_OFF), emptyList()),
            LiveGuideRow(channels[0], listOf(running(channels[0]))),
            LiveGuideRow(channels[2], listOf(running(channels[2]), following(channels[2]))),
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
        show { LiveGuideScreen(LiveGuideUi(from = from, to = from + 360 * MINUTES, rows = Loadable.Ready(rows), total = rows.size), null, null, events) }
        if (across) compose.waitForIdle()
    }

    /** LS-03 «Jetzt und danach»: the line under the name; the times stay, without «noch» and the progress; never «Sender läuft trotzdem». */
    private fun guide() {
        showGuide(across = false)
        val head = hasTestTag(LiveGuideKeys.head(off.id))
        compose.onNode(head and hasContentDescription("${watch(off)}, $line")).assertIsDisplayed()
        assertWhole(compose.onNode(sentence and hasAnyAncestor(head), useUnmergedTree = true))
        compose.onNode(hasTestTag(LiveGuideKeys.now(off.id)) and hasContentDescription(range(running(off)), substring = true)).assertExists()
        // (The channel that plays below has its «noch 29 Min.».)
        assertNothingRuns(within = hasTestTag(LiveGuideKeys.now(off.id)))
        assertEquals("a progress bar", 0f, share(compose.onNodeWithTag(LiveGuideKeys.now(off.id)), accent))
        compose.onAllNodes(hasText(s(R.string.live_epg_noneButPlays))).assertCountEquals(0)
        assertCalm()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(head).performClick()
        assertEquals(listOf("watch:2"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun guidePhone() = guide()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun guidePhoneLargeFont() = guide()

    /**
     * The grid: the narrow column has the sign of a switch below the dimmed logo (never the dimming alone),
     * its label the whole line; a cell says «Ausgeschaltet» beside the channel and looks like one to
     * come: no frame, no progress, no «läuft». [everyControl]: the whole page is measured control by
     * control; a phone on its side is lower than the lazy page, whose top leaves the tree while it
     * scrolls (the helper counts by index), so there the controls of the channel are measured.
     */
    private fun grid(everyControl: Boolean = true) {
        showGuide(across = true)
        val head = compose.reveal(compose.onNode(hasTestTag(LiveGuideKeys.head(off.id)) and hasContentDescription("${watch(off)}, $line")))
        head.assertIsDisplayed()
        val sign = compose.onNodeWithTag(LiveGuideKeys.sign(off.id), useUnmergedTree = true)
        sign.assertIsDisplayed()
        val inner = sign.fetchSemanticsNode()
        val outer = head.fetchSemanticsNode()
        assertTrue("the sign is outside its row", inner.positionInRoot.y + inner.size.height <= outer.positionInRoot.y + outer.size.height)
        assertDimmed(head, compose.onNode(hasTestTag(LiveGuideKeys.head(channels[0].id))))
        val name = "${off.name}, ${s(R.string.live_channels_sourceOff)}"
        compose.onNode(hasContentDescription(s(R.string.live_guide_cellNow, name, running(off).title, range(running(off))))).assertDoesNotExist()
        val cell = compose.onNode(hasContentDescription(s(R.string.live_guide_cell, name, running(off).title, range(running(off)))) and hasClickAction())
        assertEquals("a frame or a progress bar", 0f, share(cell, accent))
        compose.onAllNodes(hasText(s(R.string.live_epg_noneButPlays))).assertCountEquals(0)
        assertCalm()
        if (everyControl) {
            compose.assertEveryControlLabelledAndTappableWhenScrolled()
        } else {
            for (control in listOf(compose.onNodeWithTag(LiveGuideKeys.head(off.id)), cell)) {
                val bounds = compose.reveal(control).fetchSemanticsNode().touchBoundsInRoot
                with(compose.density) { assertTrue("$bounds", minOf(bounds.width, bounds.height).toDp() >= 47.5.dp) }
            }
        }
        compose.reveal(compose.onNodeWithTag(LiveGuideKeys.head(off.id))).performClick()
        assertEquals(listOf("watch:2"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = TABLET)
    fun gridTablet() = grid()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun gridTabletLargeFont() = grid()

    @Test @Config(qualifiers = ACROSS)
    fun gridPhoneAcross() = grid(everyControl = false)

    @Test @Config(qualifiers = ACROSS, fontScale = 2f)
    fun gridPhoneAcrossLargeFont() = grid(everyControl = false)

    private fun showDetails(programme: LiveProgramme) {
        val events = object : LiveProgrammeEvents {
            override fun onBack() { calls += "back" }
            override fun onMenu(ref: String) = Unit
            override fun onGuide() = Unit
            override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
            override fun onDetails(ref: String) = Unit
            override fun onChannelProgramme(channel: LiveChannel) = Unit
            override fun onRemind(lead: LiveReminderLead) = Unit
            override fun onForget() = Unit
            override fun onRetry() = Unit
        }
        show { LiveProgrammeScreen(Loadable.Ready(programme), null, false, null, events) }
    }

    /** LS-04 details: the note with the info sign (no lock), the times in the head; no «Läuft», no progress; «Einschalten» stays. */
    private fun details() {
        showDetails(programmeOf(running(off), off, watch = true, remind = false))
        compose.onNode(hasText(range(running(off)), substring = true)).assertExists()
        assertNote()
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

    /** What is to come says it as well, beside «Erinnern». */
    @Test @Config(qualifiers = PHONE)
    fun theDetailsOfWhatIsToComeSayItToo() {
        showDetails(programmeOf(following(off), off, watch = false, remind = true))
        assertNote()
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.REMIND)).assertIsDisplayed()
        assertCalm()
    }

    /** The sheet of a cell has the words, also of what is to come; «Einschalten» stays. */
    @Test @Config(qualifiers = PHONE)
    fun theSheetSaysIt() {
        val actions = object : ProgrammeActions {
            override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
            override fun onDetails(ref: String) = Unit
            override fun onChannelProgramme(channel: LiveChannel) = Unit
            override fun onRemind(lead: LiveReminderLead) = Unit
            override fun onForget() = Unit
            override fun onRetry() = Unit
        }
        show { ProgrammeSheet(Loadable.Ready(programmeOf(running(off), off, watch = true, remind = false)), null, false, actions, onClose = { calls += "close" }) }
        assertWhole(compose.onNode(sentence, useUnmergedTree = true))
        assertCalm()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.WATCH)).performClick()
        assertEquals(listOf("close", "watch:2"), calls)
    }

    private fun day() {
        val events = object : LiveDayEvents {
            override fun onBack() { calls += "back" }
            override fun onDay(day: LocalDate) = Unit
            override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
            override fun onFavorite() = Unit
            override fun onOpen(ref: String) = Unit
            override fun onMenu(ref: String) = Unit
            override fun onRetry() = Unit
        }
        val programme = LiveDayProgramme(off, TODAY, ZONE.id, true, listOf(LiveDayEntry(programme = running(off)), LiveDayEntry(programme = following(off))))
        show { LiveDayScreen(LiveDayUi((0L until 7L).map { TODAY.plusDays(it) }, TODAY, Loadable.Ready(programme), off), null, events) }
        compose.waitForIdle()
        // The rows keep their times and say the line in their labels; nothing runs.
        compose.reveal(compose.onNode(hasContentDescription(running(off).title, substring = true) and hasContentDescription(line, substring = true) and hasClickAction())).assertExists()
        compose.onNode(hasContentDescription(following(off).title, substring = true) and hasContentDescription(line, substring = true) and hasClickAction()).assertExists()
        assertNothingRuns()
        assertEquals("a progress bar", 0f, share(compose.onRoot(), accent))
        assertCalm()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun dayPhone() = day()

    @Test @Config(qualifiers = TABLET)
    fun dayTablet() = day()

    /** LS-15 without data: the head says the whole sentence; «Einschalten» stays, not as the main button. */
    @Test @Config(qualifiers = PHONE)
    fun theHeadOfTheDaySaysIt() {
        val events = object : LiveDayEvents {
            override fun onBack() { calls += "back" }
            override fun onDay(day: LocalDate) = Unit
            override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
            override fun onFavorite() = Unit
            override fun onOpen(ref: String) = Unit
            override fun onMenu(ref: String) = Unit
            override fun onRetry() = Unit
        }
        show { LiveDayScreen(LiveDayUi((0L until 7L).map { TODAY.plusDays(it) }, TODAY, Loadable.Ready(LiveDayProgramme(off, TODAY, ZONE.id, false, emptyList())), off), null, events) }
        compose.onNode(sentence).assertIsDisplayed()
        assertWhole(compose.onNode(sentence))
        assertTrue("a main button", share(compose.onNodeWithTag(LiveDayKeys.WATCH), light) < MAIN_BUTTON)
        assertCalm()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNode(hasText(s(R.string.live_reminder_switchOn)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        assertEquals(listOf("watch:2", "back"), calls)
    }

    private val reminder = LiveReminder(
        "r1", LiveReminderLead._5, following(off).start - 5 * MINUTES, LiveReminderState.PLANNED, LiveReminder.MatchState.EXACT, following(off), off,
    )

    /** The band of a due reminder: the sign of a switch and the word; «Einschalten» stays, not as the main button. */
    private fun band() {
        show { LiveReminderBand(reminder, NOW + 24 * MINUTES, onWatch = { calls += "watch" }, onClose = { calls += "close" }) }
        compose.onNode(word, useUnmergedTree = true).assertIsDisplayed()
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

    /** The row says the line once in its label, never the lock nor «Noch nicht freigegeben». */
    @Test @Config(qualifiers = PHONE)
    fun theLineHasNoLockAndTheDescriptionSaysItOnce() {
        show { ChannelRow(off, null, onWatch = { calls += "watch" }) }
        val said = compose.onNode(row(off)).fetchSemanticsNode().config[SemanticsProperties.ContentDescription].single()
        assertEquals("${watch(off)}, $line", said)
        compose.onAllNodes(hasText(s(R.string.live_channels_notPermitted), substring = true), useUnmergedTree = true).assertCountEquals(0)
        assertCalm()
    }

    /** The sign of a switch from the shared set (`SlouchcatIcon.Power`, as web and TV): drawn, and not the lock. */
    @Test @Config(qualifiers = PHONE)
    fun theSignIsTheSwitchNotTheLock() {
        show {
            androidx.compose.foundation.layout.Row {
                StatusSign(LiveChannelStatus.SourceOff, Modifier.testTag("sign-off"))
                StatusSign(LiveChannelStatus.NotPermitted, Modifier.testTag("sign-lock"))
                com.slouchcat.core.design.SlouchcatIconImage(com.slouchcat.core.design.SlouchcatIcon.Power, contentDescription = null, modifier = Modifier.testTag("power"), size = with(androidx.compose.ui.platform.LocalDensity.current) { androidx.compose.ui.unit.TextUnit(14f, androidx.compose.ui.unit.TextUnitType.Sp).toDp() }, tint = SlouchcatTheme.colors.tx2)
            }
        }
        fun pixels(tag: String) = compose.onNodeWithTag(tag).captureToImage().asAndroidBitmap().let { b -> IntArray(b.width * b.height).also { b.getPixels(it, 0, b.width, 0, 0, b.width, b.height) }.toList() }
        // The same sign as `SlouchcatIcon.Power` (up to the edge smoothing of its place), not the lock.
        val off = pixels("sign-off")
        fun differs(other: List<Int>) = off.indices.count { off[it] != other.getOrNull(it) }
        assertTrue("not the sign of a switch", differs(pixels("power")) * 4 < differs(pixels("sign-lock")))
        assertTrue("nothing drawn", off.toSet().size > 1)
    }

    /** «Ausgegraut» (Marco): the picture of a channel whose sources are off has no colour left; another keeps it. */
    @Test @Config(qualifiers = PHONE)
    fun thePictureIsGreyedOut() {
        show {
            val accent = SlouchcatTheme.colors.accent
            androidx.compose.foundation.layout.Row {
                Box(Modifier.testTag("off").dimmed(dimsPicture(off)).size(24.dp).background(accent))
                Box(Modifier.testTag("on").dimmed(dimsPicture(channels[0])).size(24.dp).background(accent))
            }
        }
        fun grey(tag: String) = compose.onNodeWithTag(tag).captureToImage().asAndroidBitmap().let { b ->
            IntArray(b.width * b.height).also { b.getPixels(it, 0, b.width, 0, 0, b.width, b.height) }.all { p ->
                val r = p shr 16 and 0xFF
                val g = p shr 8 and 0xFF
                val bl = p and 0xFF
                maxOf(r, g, bl) - minOf(r, g, bl) <= 2
            }
        }
        assertTrue(grey("off"))
        assertFalse(grey("on"))
    }

    /** LS-02 «Meine Sender»: the row says it, its logo greys out, a tap still switches on. */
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
        show { LiveFavoritesScreen(Loadable.Ready(listOf(off, channels[0]).map { it.copy(favorite = true) }), null, null, events) }
        val offRow = compose.onNode(row(off) and hasContentDescription(line, substring = true))
        assertWhole(compose.onNode(sentence, useUnmergedTree = true))
        assertDimmed(offRow, compose.onNode(row(channels[0])))
        assertCalm()
        compose.assertEveryControlLabelledAndTappable()
        offRow.performClick()
        assertEquals(listOf("watch:2"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun favoritesPhone() = favorites()

    @Test @Config(qualifiers = TABLET)
    fun favoritesTablet() = favorites()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun favoritesPhoneLargeFont() = favorites()

    /** LS-05: the word in the rows (the whole line in their labels), also of what is to come; nothing runs. */
    private fun search() {
        val hits = listOf(card(running(off), off), card(following(off), off), card(following(channels[0]), channels[0]))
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
        compose.onNode(hasContentDescription(hits[2].title, substring = true) and hasContentDescription(s(R.string.live_channels_sourceOff), substring = true)).assertDoesNotExist()
        assertNothingRuns()
        assertCalm()
        compose.reveal(compose.onNode(hasContentDescription(s(R.string.live_programme_watchLabel, hits[0].title, off.name)) and hasClickAction())).performClick()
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
        compose.onNode(hasContentDescription(following(off).title, substring = true) and hasContentDescription(line, substring = true) and hasClickAction()).assertIsDisplayed()
        compose.onNode(word, useUnmergedTree = true).assertIsDisplayed()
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

    private val playerEvents = object : LivePlayerEvents {
        override fun onZap(direction: Int) { calls += "zap:$direction" }
        override fun onSelect(channel: LiveChannel) { calls += "select:${channel.id}" }
        override fun onRetry() { calls += "retry" }
        override fun onChooseList(list: LiveZapList) = Unit
        override fun onBack() { calls += "back" }
        override fun onHome() = Unit
    }

    /**
     * Review M1: the start of a channel whose sources are off ends as the server ends it (unreachable,
     * or failed), and the error picture says the channel's state: the sign of a switch, «Ausgeschaltet»
     * and who can change it, never «nicht erreichbar … versucht es weiter», no countdown, no «Erneut
     * versuchen»; «Anderer Sender» stays. The card under the picture does not say it a second time.
     */
    private fun player(error: LiveError, across: Boolean) {
        val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, loading = false)
        show { LivePlayerScreen(LiveState(channel = off, list = channels, since = 0, error = error, retryInSeconds = 5), ui, null, playerEvents, now = { 0 }, screenReader = true) }
        val picture = hasAnyAncestor(hasTestTag(LivePlayerKeys.ERROR))
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertIsDisplayed()
        compose.onNode(word and picture).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_channels_notPermittedText)) and picture).assertIsDisplayed()
        for (text in listOf(s(R.string.live_errors_unreachable, off.name), s(R.string.live_errors_failed), s(R.string.live_player_retryIn, "5"), s(R.string.live_errors_retry))) {
            compose.onAllNodes(hasText(text, substring = true), useUnmergedTree = true).assertCountEquals(0)
        }
        assertCalm()
        compose.assertEveryControlLabelledAndTappable()
        if (!across) {
            val info = hasAnyAncestor(hasTestTag(LivePlayerKeys.INFO))
            compose.onNode(hasText(off.name) and info, useUnmergedTree = true).assertExists()
            compose.onNode(sentence and info, useUnmergedTree = true).assertDoesNotExist()
        }
        compose.onNode(hasText(s(R.string.live_errors_otherChannel)) and hasClickAction()).performClick()
        compose.reveal(compose.onNode(row(off) and hasContentDescription(line, substring = true))).assertIsSelected()
        compose.reveal(compose.onNode(row(channels[0]))).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()).performClick()
        assertEquals(listOf("select:1", "back"), calls)
        assertBackLeaves()
    }

    @Test @Config(qualifiers = PHONE)
    fun playerUprightPhone() = player(LiveError.Unreachable, across = false)

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun playerUprightPhoneLargeFont() = player(LiveError.Unreachable, across = false)

    @Test @Config(qualifiers = PHONE)
    fun playerUprightPhoneFailed() = player(LiveError.Failed, across = false)

    @Test @Config(qualifiers = ACROSS)
    fun playerAcrossPhone() = player(LiveError.Unreachable, across = true)

    @Test @Config(qualifiers = TABLET)
    fun playerAcrossTablet() = player(LiveError.Unreachable, across = true)

    /** Another channel that is unreachable keeps its sentence, countdown and «Erneut versuchen». */
    @Test @Config(qualifiers = PHONE)
    fun anUnreachableChannelKeepsItsMessage() {
        val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, loading = false)
        show { LivePlayerScreen(LiveState(channel = channels[0], list = channels, since = 0, error = LiveError.Unreachable, retryInSeconds = 5), ui, null, playerEvents, now = { 0 }, screenReader = true) }
        compose.onNode(hasText(s(R.string.live_errors_unreachable, channels[0].name))).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_player_retryIn, "5"))).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_errors_retry)) and hasClickAction()).performClick()
        assertEquals(listOf("retry"), calls)
    }

    /** Review N1, N2: the note of the details has the word strong above what it means; the large picture greys out. */
    @Test @Config(qualifiers = PHONE)
    fun theNoteOfTheDetailsHasTheWordStrong() {
        showDetails(programmeOf(running(off), off, watch = true, remind = false))
        assertNote()
        assertTrue("the word is not in the light text", share(compose.onNode(word and !hasClickAction()), light) > 0f)
    }

    /** The note of the details: the word as its title, what it means below (review N1). */
    private fun assertNote() {
        compose.reveal(compose.onNode(word and !hasClickAction())).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_channels_notPermittedText)) and !hasClickAction()).assertIsDisplayed()
    }
}
