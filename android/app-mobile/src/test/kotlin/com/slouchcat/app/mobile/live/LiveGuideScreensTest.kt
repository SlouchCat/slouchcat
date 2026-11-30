package com.slouchcat.app.mobile.live

import androidx.compose.runtime.Composable
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelectable
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveDayEntry
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.api.generated.models.LiveGenreCount
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveImageRef
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveProgrammeCard
import com.slouchcat.core.api.generated.models.LiveProgrammeSearchPage
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.LiveReminderState
import com.slouchcat.core.browse.live.LiveClock
import com.slouchcat.core.browse.live.LiveDayUi
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.LiveSearchUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveProgrammeQuery
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZonedDateTime

/*
 * The pages of the programme guide in the phone app (concept 28 stage 2, rule 8, AK-L-296): each
 * at phone and tablet width and with 200 % font, every control labelled and at least 48 dp, what a
 * tap does. The clock of the pages is fixed (Monday 30 November 2026, 20:41 in Zurich).
 */

internal val ZONE: ZoneId = ZoneId.of("Europe/Zurich")
internal val TODAY: LocalDate = LocalDate.of(2026, 11, 30)
internal val NOW: Long = ZonedDateTime.of(TODAY, java.time.LocalTime.of(20, 41), ZONE).toInstant().toEpochMilli()
internal val CLOCK = LiveClock(now = { NOW }, zone = { ZONE })
private const val MIN = 60_000L

/** A time of day as the pages write it (the device's format, the zone of the clock). */
internal fun time(ms: Long): String {
    val context = androidx.test.core.app.ApplicationProvider.getApplicationContext<android.content.Context>()
    return android.text.format.DateFormat.getTimeFormat(context).apply { timeZone = java.util.TimeZone.getTimeZone(ZONE) }.format(java.util.Date(ms))
}

internal fun range(p: LiveProgrammeBrief): String = s(R.string.live_epg_range, time(p.start), time(p.stop!!))

/** The page in the theme with the fixed clock. */
@Composable
internal fun LiveTest(content: @Composable () -> Unit) = SlouchcatTheme { ProvideLiveClock(CLOCK, content) }

/** «Testsendung n» running on [channel] now (since 20:10, until 21:10) and the one after it. */
internal fun running(channel: LiveChannel) = testProgramme(channel.id, NOW - 31 * MIN, 60, "Jetzt ${channel.id}", subtitle = "Folge ${channel.id}")
internal fun following(channel: LiveChannel) = testProgramme(channel.id, NOW + 29 * MIN, 30, "Danach ${channel.id}")
internal fun card(p: LiveProgrammeBrief, channel: LiveChannel) = LiveProgrammeCard(ref = p.ref, title = p.title, start = p.start, channel = channel, subtitle = p.subtitle, stop = p.stop, genres = listOf("Krimi"))

internal fun programmeOf(p: LiveProgrammeBrief, channel: LiveChannel, watch: Boolean, remind: Boolean, reminder: String? = null) = LiveProgramme(
    ref = p.ref, title = p.title, start = p.start, channel = channel,
    state = if (watch) LiveProgramme.State.LIVE else LiveProgramme.State.UPCOMING,
    actions = LiveProgrammeAllOfActions(watch = watch, remind = remind),
    subtitle = p.subtitle, stop = p.stop, description = "Beschreibung von ${p.title}", genres = listOf("Krimi"), year = 2024,
    mine = reminder?.let { LiveProgrammeAllOfMine(reminderId = it) },
    moreAirings = listOf(card(following(channel), channel)),
)

private class GuideCalls : LiveGuideEvents {
    val calls = mutableListOf<String>()
    override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
    override fun onAt(at: Long?) { calls += "at:${at?.let { java.time.Instant.ofEpochMilli(it).atZone(ZONE).toLocalDateTime() }}" }
    override fun onShift(minutes: Int) { calls += "shift:$minutes" }
    override fun onList(list: LiveZapList) { calls += "list:${listKey(list)}" }
    override fun onNearEnd() = Unit
    override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
    override fun onOpen(ref: String) { calls += "open:$ref" }
    override fun onMenu(ref: String) { calls += "menu:$ref" }
    override fun onSearch() { calls += "search" }
    override fun onRetry() { calls += "retry" }
}

/** LS-04 «Programmzeitschrift»: «Jetzt und danach» on the phone, the grid from 700 dp. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveGuideScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = GuideCalls()
    private val from = NOW - 41 * MIN
    private val rows = CHANNELS.take(3).map { LiveGuideRow(it, listOf(running(it), following(it))) } + LiveGuideRow(CHANNELS[3], emptyList())
    private val ui = LiveGuideUi(from = from, to = from + 360 * MIN, rows = Loadable.Ready(rows), total = 4)

    private fun show(ui: LiveGuideUi = this.ui, at: Long? = null) = compose.setContent { LiveTest { LiveGuideScreen(ui, at, null, events) } }

    private fun phone() {
        show()
        compose.onNode(hasText(s(R.string.live_tabs_guide)) and isHeading()).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        val first = CHANNELS[0]
        compose.onNodeWithTag(LiveGuideKeys.head(first.id)).performClick()
        compose.onNodeWithTag(LiveGuideKeys.now(first.id)).performClick()
        compose.onNodeWithTag(LiveGuideKeys.next(first.id)).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_guide_actions, running(first).title)) and hasClickAction()).performClick()
        // Tomorrow from «Jetzt»: the evening (mockup `hpGDay`).
        compose.onNodeWithTag(LiveGuideKeys.day(1)).performClick()
        compose.onNodeWithTag(LiveGuideKeys.SEARCH).performClick()
        compose.onNode(hasText(s(R.string.live_tabs_reminders)) and hasClickAction()).performClick()
        assertEquals(
            listOf("watch:1", "open:${running(first).ref}", "open:${following(first).ref}", "menu:${running(first).ref}", "at:2026-12-01T20:15", "search", "tab:Reminders"),
            events.calls,
        )
        // A channel without programme data says so and still plays.
        compose.reveal(compose.onNode(hasText(s(R.string.live_epg_noneButPlays)))).assertExists()
    }

    @Test @Config(qualifiers = PHONE)
    fun guidePhone() = phone()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun guidePhoneLargeFont() = phone()

    private fun grid() {
        show()
        compose.onNodeWithTag(LiveGuideKeys.GRID).assertExists()
        compose.assertEveryControlLabelledAndTappable()
        val first = CHANNELS[0]
        val label = s(R.string.live_guide_cellNow, first.name, running(first).title, range(running(first)))
        compose.onNode(hasContentDescription(label) and hasClickAction()).performClick()
        compose.onNodeWithTag(LiveGuideKeys.LATER).performClick()
        compose.onNodeWithTag(LiveGuideKeys.EARLIER).performClick()
        compose.onNodeWithTag(LiveGuideKeys.NOW).performClick()
        compose.onNodeWithTag(LiveGuideKeys.head(first.id)).performClick()
        assertEquals(listOf("menu:${running(first).ref}", "shift:120", "shift:-120", "at:null", "watch:1"), events.calls)
    }

    @Test @Config(qualifiers = TABLET)
    fun gridTablet() = grid()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun gridTabletLargeFont() = grid()

    /** «Uhrzeit»: Jetzt · 20:15 · 22:00 · Andere Uhrzeit with the hours and their quarter hours (LD-08). */
    @Test @Config(qualifiers = PHONE)
    fun theTimeSheet() {
        show()
        compose.onNodeWithTag(LiveGuideKeys.TIME).performClick()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        val late = ZonedDateTime.of(TODAY, java.time.LocalTime.of(22, 0), ZONE).toInstant().toEpochMilli()
        compose.onNode(hasText(time(late), substring = true) and hasClickAction()).performClick()
        compose.onNodeWithTag(LiveGuideKeys.TIME).performClick()
        compose.onNodeWithTag(LiveGuideKeys.OTHER_TIME).performClick()
        // LD-08: the hour, then its quarter hours, «Springen».
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNodeWithTag(LiveGuideKeys.hour(7))).performClick()
        compose.reveal(compose.onNodeWithTag(LiveGuideKeys.time(7 * 60 + 45))).assertExists()
        compose.reveal(compose.onNodeWithTag(LiveGuideKeys.time(7 * 60 + 30))).performClick()
        compose.reveal(compose.onNodeWithTag(LiveGuideKeys.JUMP)).performClick()
        assertEquals(listOf("at:2026-11-30T22:00", "at:2026-11-30T07:30"), events.calls)
    }

    /** A chosen time: «Um 22:00» and what runs then, without the progress of now. */
    @Test @Config(qualifiers = PHONE)
    fun aChosenTimeShowsWhatRunsThen() {
        val at = NOW + 39 * MIN
        show(at = at)
        compose.onNode(hasText(s(R.string.live_guide_at, time(at))) and hasClickAction()).assertExists()
        compose.onNodeWithTag(LiveGuideKeys.now(CHANNELS[0].id)).assert(hasContentDescription(following(CHANNELS[0]).title, substring = true))
    }

    @Test @Config(qualifiers = PHONE)
    fun theGroupSheet() {
        show(ui.copy(lists = listOf(LiveZapList.All, LiveZapList.Favorites, LiveZapList.Group(3, "Testgruppe Ost"))))
        compose.onNodeWithTag(LiveGuideKeys.GROUP).performClick()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNode(hasText("Testgruppe Ost") and hasClickAction()).performClick()
        assertEquals(listOf("list:g3"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun anEmptyGroupAndARebuild() {
        show(ui.copy(rows = Loadable.Empty, rebuilding = true))
        compose.onNode(hasText(s(R.string.live_guide_noChannels_title))).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_epg_rebuilding))).assertIsDisplayed()
    }

    @Test @Config(qualifiers = PHONE)
    fun aFailedGuideOffersRetry() {
        show(ui.copy(rows = Loadable.Failed(LoadError.Failed)))
        compose.onNode(hasText(s(R.string.app_state_retry)) and hasClickAction()).performClick()
        assertEquals(listOf("retry"), events.calls)
    }
}

private class SearchCalls : LiveSearchEvents {
    val calls = mutableListOf<String>()
    override fun onBack() { calls += "back" }
    override fun onText(text: String) { calls += "text:$text" }
    override fun onWhen(whenStarts: LiveWhen) { calls += "when:$whenStarts" }
    override fun onGenre(genre: String?) { calls += "genre:$genre" }
    override fun onList(list: LiveZapList) { calls += "list:${listKey(list)}" }
    override fun onOpen(ref: String) { calls += "open:$ref" }
    override fun onMenu(ref: String) { calls += "menu:$ref" }
    override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
    override fun onRetry() { calls += "retry" }
}

/** LS-05 «Programmsuche». */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveSearchScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = SearchCalls()
    private val hits = listOf(card(running(CHANNELS[0]), CHANNELS[0]), card(following(CHANNELS[1]), CHANNELS[1]), card(testProgramme(3, NOW + 24 * 60 * MIN, 45, "Morgen 3"), CHANNELS[2]))
    private val ui = LiveSearchUi(
        query = LiveProgrammeQuery(text = "Test", whenStarts = LiveWhen.Week),
        result = Loadable.Ready(LiveProgrammeSearchPage(hits, total = 3, offset = 0, genres = listOf(LiveGenreCount("Krimi", 3)), missingEpgChannels = 2)),
        genres = listOf("Krimi", "Sport"),
    )

    private fun show(ui: LiveSearchUi = this.ui) = compose.setContent { LiveTest { LiveSearchScreen(ui, null, events) } }

    private fun search() {
        show()
        compose.onNode(hasText(s(R.string.live_search_title)) and isHeading()).assertIsDisplayed()
        compose.onNode(hasText(pluralOf(R.plurals.live_search_missing, 2))).assertExists()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithTag(LiveSearchKeys.whenChip(LiveWhen.Today)).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_programme_watchLabel, hits[0].title, CHANNELS[0].name)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_guide_actions, hits[1].title)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(hits[1].title, substring = true) and hasClickAction() and hasContentDescription(CHANNELS[1].name, substring = true)).performClick()
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        assertEquals(listOf("when:Today", "watch:1", "menu:${hits[1].ref}", "open:${hits[1].ref}", "back"), events.calls)
        // The hits by day: today, then tomorrow.
        compose.reveal(compose.onNode(hasText(s(R.string.live_guide_tomorrow).uppercase()) and isHeading())).assertExists()
    }

    @Test @Config(qualifiers = PHONE)
    fun searchPhone() = search()

    @Test @Config(qualifiers = TABLET)
    fun searchTablet() = search()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun searchPhoneLargeFont() = search()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun searchTabletLargeFont() = search()

    @Test @Config(qualifiers = PHONE)
    fun beforeATitleTheGenres() {
        show(LiveSearchUi(genres = listOf("Krimi", "Sport")))
        compose.onNode(hasText(s(R.string.live_search_start))).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNodeWithTag(LiveSearchKeys.genre("Sport"))).performClick()
        assertEquals(listOf("genre:Sport"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun theFilterSheet() {
        show(ui.copy(lists = listOf(LiveZapList.All, LiveZapList.Favorites)))
        compose.onNodeWithTag(LiveSearchKeys.FILTERS).performClick()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNode(hasText("Krimi") and isSelectable())).performClick()
        compose.reveal(compose.onNode(hasText(s(R.string.live_channels_myChannels)) and isSelectable())).performClick()
        assertEquals(listOf("genre:Krimi", "list:fav"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun nothingFound() {
        show(ui.copy(result = Loadable.Ready(LiveProgrammeSearchPage(emptyList(), 0, 0, emptyList(), 0))))
        compose.onNode(hasText(s(R.string.live_search_none))).assertIsDisplayed()
    }
}

private class ProgrammeCalls : LiveProgrammeEvents {
    val calls = mutableListOf<String>()
    override fun onBack() { calls += "back" }
    override fun onMenu(ref: String) { calls += "menu:$ref" }
    override fun onGuide() { calls += "guide" }
    override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
    override fun onDetails(ref: String) { calls += "details:$ref" }
    override fun onChannelProgramme(channel: LiveChannel) { calls += "channel:${channel.id}" }
    override fun onRemind(lead: LiveReminderLead) { calls += "remind:${lead.value}" }
    override fun onForget() { calls += "forget" }
    override fun onRetry() { calls += "retry" }
}

/** LS-06 «Sendungsdetails» with LD-05. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveProgrammeScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = ProgrammeCalls()
    private val channel = CHANNELS[0]

    /** The round actions in view (a tablet across shows the picture first). */
    private fun toActions() {
        compose.onNode(hasScrollToNodeAction()).performScrollToNode(hasTestTag(LiveProgrammeKeys.ACTIONS))
    }

    private fun show(state: Loadable<LiveProgramme>, lead: LiveReminderLead? = null) = compose.setContent { LiveTest { LiveProgrammeScreen(state, lead, busy = false, server = null, events = events) } }

    private fun runningOne() {
        show(Loadable.Ready(programmeOf(running(channel), channel, watch = true, remind = false)))
        compose.onNode(hasText(running(channel).title) and isHeading()).assertIsDisplayed()
        toActions()
        compose.onNodeWithTag(ProgrammeKeys.WATCH).performClick()
        compose.onNodeWithTag(ProgrammeKeys.CHANNEL).performClick()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        // No reminder for a programme that runs (`actions.remind` false).
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasTestTag(ProgrammeKeys.REMIND)).fetchSemanticsNodes().isEmpty())
        compose.reveal(compose.onNode(hasContentDescription(s(R.string.live_guide_actions, following(channel).title)) and hasClickAction())).performClick()
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        assertEquals(listOf("watch:1", "channel:1", "menu:${following(channel).ref}", "back"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun runningPhone() = runningOne()

    @Test @Config(qualifiers = TABLET)
    fun runningTablet() = runningOne()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun runningPhoneLargeFont() = runningOne()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun runningTabletLargeFont() = runningOne()

    /** LD-05: the lead as a choice, 5 minutes the default, «Erinnern». */
    private fun remind() {
        show(Loadable.Ready(programmeOf(following(channel), channel, watch = false, remind = true)))
        toActions()
        compose.onNodeWithTag(ProgrammeKeys.REMIND).performClick()
        compose.onNode(hasText(s(R.string.live_reminder_dialogTitle, following(channel).title))).assertExists()
        // The sheet over the page: the controls on screen (scrolling the page below would move them).
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasText(s(R.string.live_reminder_leadDefault, s(R.string.live_reminder_leadMinutes, "5"))) and hasClickAction()).assertIsSelected()
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.lead(LiveReminderLead._15))).performClick()
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.SAVE)).performClick()
        assertEquals(listOf("remind:15"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun remindPhone() = remind()

    @Test @Config(qualifiers = TABLET)
    fun remindTablet() = remind()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun remindPhoneLargeFont() = remind()

    @Test @Config(qualifiers = PHONE)
    fun aReminderThereSaysItsTimeAndCanGo() {
        show(Loadable.Ready(programmeOf(following(channel), channel, watch = false, remind = true, reminder = "r1")), lead = LiveReminderLead._5)
        toActions()
        compose.onNode(hasContentDescription(s(R.string.live_reminder_at, time(following(channel).start - 5 * MIN))) and hasClickAction()).performClick()
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.REMOVE)).performClick()
        assertEquals(listOf("forget"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun aProgrammeGoneFromTheData() {
        show(Loadable.Failed(LoadError.NotFound))
        compose.onNode(hasText(s(R.string.live_programme_gone))).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasText(s(R.string.live_programme_toGuide)) and hasClickAction()).performClick()
        assertEquals(listOf("guide"), events.calls)
    }

    /** The sheet of a programme: Einschalten, Details, Erinnern, Senderprogramm, Schliessen. */
    @Test @Config(qualifiers = PHONE)
    fun theSheetOfAProgramme() {
        val calls = mutableListOf<String>()
        val actions = object : ProgrammeActions {
            override fun onWatch(channel: LiveChannel) { calls += "watch" }
            override fun onDetails(ref: String) { calls += "details" }
            override fun onChannelProgramme(channel: LiveChannel) { calls += "channel" }
            override fun onRemind(lead: LiveReminderLead) { calls += "remind:${lead.value}" }
            override fun onForget() { calls += "forget" }
            override fun onRetry() { calls += "retry" }
        }
        compose.setContent { LiveTest { ProgrammeSheet(Loadable.Ready(programmeOf(following(channel), channel, watch = false, remind = true)), null, false, actions, onClose = { calls += "close" }) } }
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNodeWithTag(ProgrammeKeys.DETAILS).performClick()
        assertEquals(listOf("close", "details"), calls)
    }
}

private class DayCalls : LiveDayEvents {
    val calls = mutableListOf<String>()
    override fun onBack() { calls += "back" }
    override fun onDay(day: LocalDate) { calls += "day:$day" }
    override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
    override fun onFavorite() { calls += "heart" }
    override fun onOpen(ref: String) { calls += "open:$ref" }
    override fun onMenu(ref: String) { calls += "menu:$ref" }
    override fun onRetry() { calls += "retry" }
}

/** LS-15 «Senderprogramm». */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveDayScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = DayCalls()
    private val channel = CHANNELS[0]
    private val days = (0L until 7L).map { TODAY.plusDays(it) }
    private val gapFrom = NOW + 59 * MIN
    private val entries = listOf(LiveDayEntry(programme = running(channel)), LiveDayEntry(programme = following(channel)), LiveDayEntry(gapFrom = gapFrom, gapTo = gapFrom + 120 * MIN))

    private fun show(hasEpg: Boolean = true, list: List<LiveDayEntry> = entries) = compose.setContent {
        LiveTest { LiveDayScreen(LiveDayUi(days, TODAY, Loadable.Ready(LiveDayProgramme(channel, TODAY, ZONE.id, hasEpg, list)), channel), null, events) }
    }

    private fun day() {
        show()
        compose.onNode(hasText(s(R.string.live_programme_channelProgramme)) and isHeading()).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNodeWithTag(LiveDayKeys.HEART)).performClick()
        compose.reveal(compose.onNodeWithTag(LiveDayKeys.day(1))).performClick()
        compose.reveal(compose.onNode(hasContentDescription(following(channel).title, substring = true) and hasContentDescription(range(following(channel)), substring = true) and hasClickAction())).performClick()
        compose.reveal(compose.onNodeWithTag(LiveDayKeys.gap(gapFrom))).assertExists()
        assertEquals(listOf("heart", "day:${TODAY.plusDays(1)}", "open:${following(channel).ref}"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun dayPhone() = day()

    @Test @Config(qualifiers = TABLET)
    fun dayTablet() = day()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun dayPhoneLargeFont() = day()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun dayTabletLargeFont() = day()

    @Test @Config(qualifiers = PHONE)
    fun aChannelWithoutProgrammeDataStillSwitchesOn() {
        show(hasEpg = false, list = emptyList())
        compose.onNode(hasText(s(R.string.live_channelProgramme_noEpg))).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_reminder_switchOn)) and hasClickAction()).performClick()
        assertEquals(listOf("watch:1"), events.calls)
    }
}

private class RemindersCalls : LiveRemindersEvents {
    val calls = mutableListOf<String>()
    override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
    override fun onOpen(reminder: LiveReminder) { calls += "open:${reminder.id}" }
    override fun onChange(reminder: LiveReminder, lead: LiveReminderLead) { calls += "change:${reminder.id}:${lead.value}" }
    override fun onRemove(reminder: LiveReminder) { calls += "remove:${reminder.id}" }
    override fun onGuide() { calls += "guide" }
    override fun onRetry() { calls += "retry" }
}

/** LS-13 «Erinnerungen». */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRemindersScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = RemindersCalls()
    private val reminders = listOf(
        LiveReminder("r1", LiveReminderLead._5, following(CHANNELS[0]).start - 5 * MIN, LiveReminderState.PLANNED, LiveReminder.MatchState.EXACT, following(CHANNELS[0]), CHANNELS[0]),
        LiveReminder("r2", LiveReminderLead._0, NOW + 25 * 60 * MIN, LiveReminderState.PLANNED, LiveReminder.MatchState.MOVED_AUTO, testProgramme(2, NOW + 25 * 60 * MIN, 30, "Morgen 2"), CHANNELS[1]),
    )

    private fun show(state: Loadable<List<LiveReminder>>) = compose.setContent { LiveTest { LiveRemindersScreen(state, null, events) } }

    private fun page() {
        show(Loadable.Ready(reminders))
        compose.onNode(hasText(s(R.string.live_reminders_title)) and isHeading()).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNode(hasContentDescription(s(R.string.live_reminders_moved), substring = true))).assertExists()
        compose.reveal(compose.onAllNodes(hasText(s(R.string.live_reminders_remove)) and hasClickAction()).onFirst()).performClick()
        compose.reveal(compose.onNode(hasContentDescription("Morgen 2", substring = true) and hasClickAction())).performClick()
        compose.onAllNodes(hasText(s(R.string.live_reminders_edit)) and hasClickAction()).onFirst().performClick()
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.lead(LiveReminderLead._30))).performClick()
        compose.reveal(compose.onNodeWithTag(ProgrammeKeys.SAVE)).performClick()
        assertEquals(listOf("remove:r1", "open:r2", "change:r1:30"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun remindersPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun remindersTablet() = page()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun remindersPhoneLargeFont() = page()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun remindersTabletLargeFont() = page()

    @Test @Config(qualifiers = PHONE)
    fun noRemindersLeadToTheGuide() {
        show(Loadable.Empty)
        compose.onNode(hasText(s(R.string.live_reminders_empty_title))).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_programme_toGuide)) and hasClickAction()).performClick()
        assertEquals(listOf("guide"), events.calls)
    }
}

/** LS-01 with the rows of stage 2: Jetzt, Gleich, Nach Genre, the shortcuts to the guide and the reminders. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveStartGuideScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private val events = object : LiveStartEvents {
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onWatch(channel: LiveChannel, list: LiveZapList) { calls += "watch:${channel.id}:$list" }
        override fun onClearRecent() { calls += "clear" }
        override fun onFavorites() { calls += "favorites" }
        override fun onRetry() { calls += "retry" }
        override fun onOpen(ref: String) { calls += "open:$ref" }
        override fun onGenre(genre: String) { calls += "genre:$genre" }
    }
    private val withNow = CHANNELS[2].copy(now = running(CHANNELS[2]), hasEpg = true)
    private val home = LiveHome(
        recent = listOf(withNow),
        favorites = emptyList(),
        epgAvailable = true,
        now = listOf(card(running(CHANNELS[0]), CHANNELS[0]).copy(image = LiveImageRef(url = "/x"))),
        soon = listOf(card(following(CHANNELS[1]), CHANNELS[1])),
        genres = listOf(LiveGenreCount("Sport", 2), LiveGenreCount("Krimi", 5)),
    )

    private fun show(home: LiveHome = this.home) = compose.setContent { LiveTest { LiveStartScreen(Loadable.Ready(LiveStart(home, 7)), null, events) } }

    private fun start() {
        show()
        compose.onNode(hasText(s(R.string.live_home_now)) and isHeading()).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasContentDescription(watch(CHANNELS[0]), substring = true) and hasClickAction()).performClick()
        compose.reveal(compose.onNode(hasContentDescription(s(R.string.live_programme_details, following(CHANNELS[1]).title), substring = true) and hasClickAction())).performClick()
        // «Zuletzt gesehen» with what runs now.
        compose.reveal(compose.onNode(hasContentDescription(running(CHANNELS[2]).title, substring = true) and hasClickAction())).performClick()
        compose.reveal(compose.onNodeWithTag(LiveStartKeys.genre("Krimi"))).performClick()
        compose.reveal(compose.onNodeWithTag(LiveStartKeys.GUIDE)).performClick()
        compose.reveal(compose.onNodeWithTag(LiveStartKeys.REMINDERS)).performClick()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        assertEquals(
            listOf("watch:1:All", "open:${following(CHANNELS[1]).ref}", "watch:3:Recent", "genre:Krimi", "tab:Guide", "tab:Reminders"),
            calls,
        )
    }

    @Test @Config(qualifiers = PHONE)
    fun startPhone() = start()

    @Test @Config(qualifiers = TABLET)
    fun startTablet() = start()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun startPhoneLargeFont() = start()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun startTabletLargeFont() = start()

    /** A server with the guide whose channels have no programme data: the note instead of the rows; still the tabs. */
    @Test @Config(qualifiers = PHONE)
    fun withoutProgrammeDataTheNote() {
        show(home.copy(epgAvailable = false, now = null, soon = null, genres = null))
        compose.onNode(hasText(s(R.string.live_home_noEpg))).assertIsDisplayed()
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_home_now))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_tabs_reminders)) and hasClickAction()).fetchSemanticsNodes().isNotEmpty())
    }

    /** A server before 1.49.0 (no `epgAvailable`): no rows of the guide, no tabs Programm and Erinnerungen, no shortcuts. */
    @Test @Config(qualifiers = PHONE)
    fun anOlderServerShowsNothingOfTheGuide() {
        show(LiveHome(recent = listOf(CHANNELS[2]), favorites = emptyList()))
        for (text in listOf(s(R.string.live_tabs_guide), s(R.string.live_tabs_reminders), s(R.string.live_home_now), s(R.string.live_home_guide))) {
            assertTrue(text, compose.onAllNodes(hasText(text)).fetchSemanticsNodes().isEmpty())
        }
    }
}
