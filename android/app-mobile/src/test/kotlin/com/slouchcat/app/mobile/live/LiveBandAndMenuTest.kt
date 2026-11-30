package com.slouchcat.app.mobile.live

import com.slouchcat.core.browse.live.dueReminder
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.LiveReminderState
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private const val MIN = 60_000L

private fun reminder(id: String, channel: LiveChannel, start: Long, lead: LiveReminderLead = LiveReminderLead._5, state: LiveReminderState = LiveReminderState.PLANNED) = LiveReminder(
    id = id, leadMinutes = lead, remindAt = start - lead.value * MIN, state = state, matchState = LiveReminder.MatchState.EXACT,
    programme = com.slouchcat.core.browse.testing.testProgramme(channel.id, start, 30, "Sendung $id"), channel = channel,
)

/** Which reminder the band shows (`14` 3.13): due, not missed, not closed; the latest first. */
class DueReminderTest {
    @Test
    fun theDueOneNotTheEarlyOneNorTheMissedOne() {
        val early = reminder("early", CHANNELS[0], NOW + 30 * MIN)
        val due = reminder("due", CHANNELS[1], NOW + 4 * MIN)
        val older = reminder("older", CHANNELS[2], NOW + 2 * MIN, lead = LiveReminderLead._15)
        val missed = reminder("missed", CHANNELS[3], NOW - 11 * MIN)
        val dropped = reminder("dropped", CHANNELS[4], NOW + 3 * MIN, state = LiveReminderState.DROPPED)
        val list = listOf(early, due, older, missed, dropped)
        assertEquals("due", dueReminder(list, NOW, emptySet())?.id)
        assertEquals("older", dueReminder(list, NOW, setOf("due"))?.id)
        assertNull(dueReminder(list, NOW, setOf("due", "older")))
        // At the start and up to 10 minutes after it the band stays; a sent reminder counts too.
        assertEquals("s", dueReminder(listOf(reminder("s", CHANNELS[0], NOW - 9 * MIN, state = LiveReminderState.SENT)), NOW, emptySet())?.id)
    }
}

/** The band of a due reminder (rule 8): two widths and 200 % font, «Einschalten» and ×. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveReminderBandTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private val due = reminder("r1", CHANNELS[1], NOW + 5 * MIN)

    private fun band() {
        compose.setContent { LiveTest { LiveReminderBandHost(due, NOW, onWatch = { calls += "watch:${it.id}" }, onClose = { calls += "close:${it.id}" }) } }
        compose.onNode(hasText(s(R.string.live_reminder_startsIn, due.programme.title, "5", CHANNELS[1].name))).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithTag(LiveReminderBandKeys.WATCH).performClick()
        compose.onNodeWithTag(LiveReminderBandKeys.CLOSE).performClick()
        assertEquals(listOf("watch:r1", "close:r1"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun bandPhone() = band()

    @Test @Config(qualifiers = TABLET)
    fun bandTablet() = band()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun bandPhoneLargeFont() = band()

    /** At the start (lead «zum Beginn»): «… beginnt jetzt auf …», never «in 0 Min.». */
    @Test @Config(qualifiers = PHONE)
    fun atTheStartTheBandSaysNow() {
        compose.setContent { LiveTest { LiveReminderBandHost(due, due.programme.start, onWatch = {}, onClose = {}) } }
        compose.onNode(hasText(s(R.string.live_reminder_startsNow, due.programme.title, CHANNELS[1].name))).assertIsDisplayed()
    }
}

/** LS-02 «Menü ⋯» of a channel row (`14` 3.2): Senderprogramm, Details zu what runs, Meine Sender. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveChannelMenuTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private val events = object : LiveChannelsEvents {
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
        override fun onChannelProgramme(channel: LiveChannel) { calls += "programme:${channel.id}" }
        override fun onDetails(ref: String) { calls += "details:$ref" }
    }
    private val channels = CHANNELS.map { it.copy(now = running(it), hasEpg = true) }

    private fun show(guide: Boolean) = compose.setContent {
        LiveTest { LiveChannelsScreen(LiveChannelsUi(all = channels.size), Paged(Loadable.Ready(channels), channels.size), null, events, guide = guide) }
    }

    private fun menu() {
        show(guide = true)
        compose.assertEveryControlLabelledAndTappable()
        val first = channels[0]
        compose.onNodeWithTag(LiveChannelsKeys.menu(first.id)).performClick()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNodeWithTag(LiveChannelsKeys.MENU_DETAILS)).performClick()
        compose.onNodeWithTag(LiveChannelsKeys.menu(first.id)).performClick()
        compose.reveal(compose.onNodeWithTag(LiveChannelsKeys.MENU_PROGRAMME)).performClick()
        compose.onNodeWithTag(LiveChannelsKeys.menu(first.id)).performClick()
        compose.reveal(compose.onNodeWithTag(LiveChannelsKeys.MENU_FAVORITE)).performClick()
        assertEquals(listOf("details:${running(first).ref}", "programme:1", "heart:1"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun menuPhone() = menu()

    @Test @Config(qualifiers = TABLET)
    fun menuTablet() = menu()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun menuPhoneLargeFont() = menu()

    /** A server before 1.49.0: no menu (Senderprogramm and Details need the guide). */
    @Test @Config(qualifiers = PHONE)
    fun withoutTheGuideNoMenu() {
        show(guide = false)
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasTestTag(LiveChannelsKeys.menu(1))).fetchSemanticsNodes().isEmpty())
    }
}

/** The grid from 700 dp: a programme that began left of the visible part keeps its title in view (`14` 4.1). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveGridTitleTest {
    @get:Rule
    val compose = createComposeRule()

    @Test @Config(qualifiers = TABLET)
    fun theTitleStaysInView() {
        val from = NOW - 41 * MIN
        val rows = CHANNELS.take(2).map { LiveGuideRow(it, listOf(running(it), following(it))) }
        val noop = object : LiveGuideEvents {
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
        compose.setContent { LiveTest { LiveGuideScreen(LiveGuideUi(from = from, to = from + 360 * MIN, rows = Loadable.Ready(rows), total = 2), null, null, noop) } }
        compose.waitForIdle()
        // The grid opens 20 minutes before now; «Jetzt 1» began 31 minutes before now, so 11 minutes are out of view.
        val head = compose.onNodeWithTag(LiveGuideKeys.head(CHANNELS[0].id)).fetchSemanticsNode().boundsInRoot
        val title = compose.onNode(hasText(running(CHANNELS[0]).title), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        with(compose.density) { assertTrue("title at ${title.left.toDp()}, the times begin at ${head.right.toDp()}", title.left >= head.right - 1.dp.toPx()) }
    }
}
