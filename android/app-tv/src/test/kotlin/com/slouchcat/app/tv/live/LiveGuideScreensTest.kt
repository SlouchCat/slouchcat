package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.requestFocus
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.Modifier
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveDayEntry
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.api.generated.models.LiveGenreCount
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveProgrammeCard
import com.slouchcat.core.api.generated.models.LiveProgrammeSearchPage
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.LiveReminderState
import com.slouchcat.core.browse.live.LiveDayUi
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.LiveSearchUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveProgrammeQuery
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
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
import java.time.ZoneId

/**
 * The D-pad tests of the pages of the programme guide of the TV app (concept 28 stage 2, `14` 3.1,
 * 3.5, 3.6, 3.13, 3.15, 4.3, 4.9, 5.5; rule 8, AK-L-297): the start focus, every control reached
 * with the arrows and labelled, no focus trap, the keys of the remote (OK, →, Kanal +/−, Back), the
 * details as a side menu and the dialog of the reminder, Back closes what is open and else leaves.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveGuideScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)

    /** Now, on the half hour plus ten minutes (the window opens on the half hour before). */
    private val now = (System.currentTimeMillis() / HALF_HOUR) * HALF_HOUR + 10 * MINUTE
    private val from = now - 10 * MINUTE
    private val channels = (1L..12L).map { testChannel(it) }

    /** Each channel a programme running now and two after it; the last channel has no programme data. */
    private fun programmes(channel: Long): List<LiveProgrammeBrief> =
        if (channel == 12L) emptyList() else (0..2).map { testProgramme(channel, from + it * HALF_HOUR, 30, "Sendung $channel-$it") }

    private val rows = channels.map { LiveGuideRow(channel = it, programmes = programmes(it.id)) }
    private val guide = LiveGuideUi(from = from, to = from + 150 * MINUTE, rows = Loadable.Ready(rows), total = rows.size)

    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    /** The slot of the details in the page tests: a side menu with one button that closes it. */
    private val opened = mutableListOf<String>()
    private val details: @androidx.compose.runtime.Composable (String, () -> Unit) -> Unit = { ref, close ->
        androidx.compose.runtime.LaunchedEffect(ref) { opened += ref }
        TvSideMenu(ref, onDismiss = close, initialFocus = null) {
            TvButton(s(R.string.common_close), onClick = close, modifier = Modifier.testTag("details-close"))
        }
    }

    private class GuideEvents : LiveGuideEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onShift(minutes: Int) { calls += "shift:$minutes" }
        override fun onNow() { calls += "now" }
        override fun onDay(day: LocalDate) { calls += "day:$day" }
        override fun onTime(time: java.time.LocalTime) { calls += "time:$time" }
        override fun onList(list: LiveZapList) { calls += "list:${listKey(list)}" }
        override fun onNearEnd() = Unit
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onChannelProgramme(channel: LiveChannel) { calls += "channel:${channel.id}" }
        override fun onSearch() { calls += "search" }
        override fun onRetry() { calls += "retry" }
    }

    @Test
    fun theGridGoesFromProgrammeToProgrammeAndOpensTheDetails() {
        val events = GuideEvents()
        remote.show { LiveGuideScreen(guide, null, events, details, now = now) }
        // The start focus: the programme running now on the first channel.
        remote.assertFocused("Sendung 1-0")
        assertFalse(backLeaves())
        remote.right()
        remote.assertFocused("Sendung 1-1")
        remote.right()
        remote.assertFocused("Sendung 1-2")
        // After the data: a gap «Keine Programmdaten», nothing invented; → at the right edge moves the window by 30 minutes.
        remote.right()
        remote.assertFocused(s(R.string.live_epg_none))
        remote.right()
        assertEquals("shift:30", events.calls.last())
        // ↓ to the same time on the next channel (its gap after the data).
        remote.down()
        remote.assertFocused("Testsender 2")
        // ← from the first programme: the channel column; OK switches on.
        remote.left(5)
        remote.assertFocused(s(R.string.live_channels_watchNumber, "2", "Testsender 2"))
        remote.ok()
        assertEquals("watch:2", events.calls.last())
        // OK on a programme: the details as a side menu; Back closes it and the focus comes back.
        remote.right()
        remote.ok()
        assertEquals(programmes(2).first().ref, opened.last())
        compose.onNodeWithTag("details-close").assertIsDisplayed()
        remote.back()
        compose.onNodeWithTag("details-close").assertDoesNotExist()
        remote.assertFocused("Sendung 2-0")
        // Kanal −: a page of seven rows.
        remote.press(Key.ChannelDown)
        remote.assertFocused("Testsender 9")
        // Back from the grid: the tab row first, then nothing catches it (the page is left).
        remote.back()
        remote.assertFocused(s(R.string.live_tabs_guide))
        assertTrue(backLeaves())
    }

    /** INFO (`14` 4.13) opens the details of the focused programme; on a gap it does nothing. */
    @Test
    fun infoOpensTheDetailsOfTheFocusedProgramme() {
        val events = GuideEvents()
        remote.show { LiveGuideScreen(guide, null, events, details, now = now) }
        remote.assertFocused("Sendung 1-0")
        remote.press(Key.Info)
        assertEquals(programmes(1).first().ref, opened.last())
        remote.back()
        remote.assertFocused("Sendung 1-0")
        remote.right(3)
        remote.assertFocused(s(R.string.live_epg_none))
        remote.press(Key.Info)
        assertEquals(1, opened.size)
        remote.assertFocused(s(R.string.live_epg_none))
    }

    /**
     * The notice of a due reminder (`14` 3.13) over a page: it takes no focus, the arrows reach
     * «Einschalten», OK switches on; without focus it goes after 15 s, with focus it stays.
     */
    @Test
    fun theReminderNoticeTakesNoFocusAndIsReachedWithTheArrows() {
        val p = programmes(3)[1]
        val reminder = LiveReminder(id = "r1", leadMinutes = LiveReminderLead._5, remindAt = p.start - 5 * MINUTE, state = LiveReminderState.PLANNED, matchState = LiveReminder.MatchState.EXACT, programme = p, channel = channels[2])
        val calls = mutableListOf<String>()
        var shown by androidx.compose.runtime.mutableStateOf(true)
        remote.show {
            androidx.compose.foundation.layout.Box(androidx.compose.ui.Modifier.fillMaxSize()) {
                TvButton("Seite", onClick = { calls += "page" }, modifier = Modifier.testTag("page"))
                if (shown) LiveReminderNotice(reminder, p.start - 4 * MINUTE, onWatch = { calls += "watch" }, onClose = { calls += "close"; shown = false })
            }
        }
        compose.onNodeWithTag(ReminderNoticeKeys.NOTICE).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_reminder_startsIn, p.title, "4", channels[2].name), substring = true).assertIsDisplayed()
        // The page keeps its focus.
        compose.onNodeWithTag("page").requestFocus()
        remote.settle()
        remote.assertFocused("Seite")
        remote.down()
        repeat(3) { if (!remote.focusedLabel().contains(s(R.string.live_reminder_switchOn))) remote.right() }
        remote.assertFocused(s(R.string.live_reminder_switchOn))
        // With the focus it stays beyond 15 s.
        compose.mainClock.advanceTimeBy(NOTICE_MS + 1_000)
        remote.settle()
        compose.onNodeWithTag(ReminderNoticeKeys.NOTICE).assertIsDisplayed()
        remote.ok()
        assertEquals("watch", calls.last())
        remote.right()
        remote.assertFocused(s(R.string.common_close))
        // Back to the page: without the focus it goes after 15 s.
        compose.onNodeWithTag("page").requestFocus()
        remote.settle()
        compose.mainClock.advanceTimeBy(NOTICE_MS + 1_000)
        remote.settle()
        assertEquals("close", calls.last())
        compose.onNodeWithTag(ReminderNoticeKeys.NOTICE).assertDoesNotExist()
        remote.assertFocused("Seite")
    }

    /** At the start the notice says «beginnt jetzt», never «in 0 Min.». */
    @Test
    fun atTheStartTheNoticeSaysNow() {
        val p = programmes(3)[1]
        val reminder = LiveReminder(id = "r1", leadMinutes = LiveReminderLead._0, remindAt = p.start, state = LiveReminderState.SENT, matchState = LiveReminder.MatchState.EXACT, programme = p, channel = channels[2])
        remote.show { LiveReminderNotice(reminder, p.start + 30_000L, onWatch = {}, onClose = {}) }
        compose.onNodeWithText(s(R.string.live_reminder_startsNow, p.title, channels[2].name), substring = true).assertIsDisplayed()
    }

    /** The preview asks for the description of the programme the focus rests on. */
    @Test
    fun thePreviewAsksForTheFocusedProgramme() {
        val asked = mutableListOf<String?>()
        val events = object : LiveGuideEvents by GuideEvents() {
            override fun onPreview(ref: String?) { asked += ref }
        }
        remote.show { LiveGuideScreen(guide.copy(previewRef = programmes(1)[0].ref, previewText = "Beschreibung eins"), null, events, details, now = now) }
        compose.onNodeWithText("Beschreibung eins").assertIsDisplayed()
        remote.right()
        assertEquals(programmes(1)[1].ref, asked.last())
        remote.left(2)
        assertEquals(null, asked.last())
    }

    @Test
    fun aChannelWithoutDataIsOneGapThatLeadsToItsProgramme() {
        val events = GuideEvents()
        remote.show { LiveGuideScreen(guide, null, events, details, now = now) }
        remote.press(Key.ChannelDown, 2)
        remote.assertFocused("Testsender 12")
        remote.assertFocused(s(R.string.live_epg_none))
        remote.ok()
        assertEquals("channel:12", events.calls.last())
    }

    @Test
    fun theToolsOfTheGuideAreReachableAndOpenTheirMenus() {
        val events = GuideEvents()
        remote.show { LiveGuideScreen(guide, null, events, details, now = now) }
        // ↑ into the tool row, ← to «ab …» (the time).
        remote.up()
        repeat(8) { if (!remote.focusedLabel().contains(s(R.string.live_epg_from, ""))) remote.left() }
        remote.assertFocused(s(R.string.live_epg_from, ""))
        remote.ok()
        compose.onNodeWithTag(GuideKeys.time(null)).assertIsDisplayed()
        remote.down(4)
        remote.ok()
        assertEquals("time:20:15", events.calls.last())
        remote.left()
        remote.assertFocused(s(R.string.live_guide_today))
        remote.right(4)
        remote.assertFocused(s(R.string.live_guide_laterLabel))
        remote.ok()
        assertEquals("shift:120", events.calls.last())
        remote.right()
        remote.ok()
        assertEquals("now", events.calls.last())
        remote.right()
        remote.ok()
        assertEquals("search", events.calls.last())
        remote.left(4)
        remote.ok()
        compose.onNodeWithTag(GuideKeys.group(LiveZapList.Favorites)).assertIsDisplayed()
        remote.down()
        remote.ok()
        assertEquals("list:fav", events.calls.last())
        // Seven rows of programmes and the tools: more controls than a page usually has.
        remote.assertEveryControlReachable(max = 80)
    }

    @Test
    fun theGuideOverThePictureSwitchesARunningProgrammeAndClosesWithBack() {
        val events = GuideEvents()
        var closed = 0
        remote.show { LiveGuideScreen(guide, null, events, details, overlay = true, current = 4, onClose = { closed++ }, now = now) }
        // The start focus: the running programme of the channel that plays.
        remote.assertFocused("Sendung 4-0")
        remote.ok()
        assertEquals("watch:4", events.calls.last())
        // A future one opens the details over the picture.
        remote.right()
        remote.ok()
        assertEquals(programmes(4)[1].ref, opened.last())
        remote.back()
        remote.press(Key.Guide)
        assertEquals(1, closed)
        remote.back()
        assertEquals(2, closed)
        // No tabs and no search over the picture.
        compose.onNodeWithTag(LiveKeys.TAB_GUIDE).assertDoesNotExist()
        compose.onNodeWithTag(GuideKeys.SEARCH).assertDoesNotExist()
    }

    private class MenuEvents : ProgrammeMenuEvents {
        val calls = mutableListOf<String>()
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onRemind(lead: LiveReminderLead) { calls += "remind:${lead.value}" }
        override fun onForget() { calls += "forget" }
        override fun onChannelProgramme(channel: LiveChannel) { calls += "channel:${channel.id}" }
        override fun onRetry() { calls += "retry" }
        override fun onDismiss() { calls += "dismiss" }
    }

    private fun programme(brief: LiveProgrammeBrief, running: Boolean, reminder: String? = null) = LiveProgramme(
        ref = brief.ref, title = brief.title, start = brief.start, channel = channels[2], stop = brief.stop,
        state = if (running) LiveProgramme.State.LIVE else LiveProgramme.State.UPCOMING,
        actions = LiveProgrammeAllOfActions(watch = running, remind = !running),
        description = "Beschreibung", genres = listOf("Testgenre"),
        mine = reminder?.let { LiveProgrammeAllOfMine(reminderId = it) },
    )

    @Test
    fun theDetailsOfARunningProgrammeSwitchOnAndLeadToTheChannel() {
        val events = MenuEvents()
        remote.show { ProgrammeMenu(Loadable.Ready(programme(programmes(3)[0], running = true)), null, false, null, events, now = now) }
        // Only what the server allows: «Einschalten», no reminder for a running programme.
        remote.assertFocused(s(R.string.live_reminder_switchOn))
        compose.onNodeWithTag(ProgrammeKeys.REMIND).assertDoesNotExist()
        remote.ok()
        assertEquals("watch:3", events.calls.last())
        remote.down()
        remote.assertFocused(s(R.string.live_programme_channelProgramme))
        remote.ok()
        assertEquals("channel:3", events.calls.last())
        remote.assertEveryControlReachable()
        remote.back()
        assertEquals("dismiss", events.calls.last())
    }

    @Test
    fun theReminderDialogStepsTheLeadAndSavesIt() {
        val events = MenuEvents()
        remote.show { ProgrammeMenu(Loadable.Ready(programme(programmes(3)[1], running = false)), null, false, null, events, now = now) }
        remote.assertFocused(s(R.string.live_reminder_set))
        compose.onNodeWithTag(ProgrammeKeys.WATCH).assertDoesNotExist()
        remote.ok()
        // The lead starts on 5 minutes (the default); → steps to 15.
        remote.assertFocused(s(R.string.live_reminder_leadDefault, s(R.string.live_reminder_leadMinutes, "5")))
        remote.right()
        remote.assertFocused(s(R.string.live_reminder_leadMinutes, "15"))
        // No wrap: after 30 minutes → stays, and the field is named «Zeitpunkt».
        remote.right(3)
        remote.assertFocused(s(R.string.live_reminder_leadMinutes, "30"))
        remote.assertFocused(s(R.string.live_reminder_lead))
        remote.left()
        remote.assertEveryControlReachable()
        remote.down()
        repeat(2) { if (!remote.focusedLabel().contains(s(R.string.common_cancel))) remote.left() }
        remote.assertFocused(s(R.string.common_cancel))
        remote.right()
        remote.assertFocused(s(R.string.live_reminder_set))
        remote.ok()
        assertEquals("remind:15", events.calls.last())
        compose.onNodeWithTag(ProgrammeKeys.LEAD).assertDoesNotExist()
    }

    @Test
    fun aSetReminderSaysItsTimeAndCanBeRemoved() {
        val events = MenuEvents()
        val p = programmes(3)[2]
        remote.show { ProgrammeMenu(Loadable.Ready(programme(p, running = false, reminder = "r1")), LiveReminderLead._0, false, null, events, now = now) }
        remote.assertFocused(s(R.string.live_reminder_at, ""))
        remote.ok()
        remote.assertFocused(s(R.string.live_reminder_leadStart))
        remote.down()
        remote.right(2)
        remote.assertFocused(s(R.string.live_reminder_remove))
        remote.ok()
        assertEquals("forget", events.calls.last())
    }

    @Test
    fun aProgrammeGoneFromTheDataSaysSo() {
        val events = MenuEvents()
        remote.show { ProgrammeMenu(Loadable.Failed(LoadError.NotFound), null, false, null, events, now = now) }
        compose.onNodeWithText(s(R.string.live_programme_gone)).assertIsDisplayed()
        remote.assertFocused(s(R.string.common_close))
        remote.ok()
        assertEquals("dismiss", events.calls.last())
    }

    private class SearchEvents : LiveSearchEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onText(text: String) { calls += "text:$text" }
        override fun onWhen(whenStarts: LiveWhen) { calls += "when:$whenStarts" }
        override fun onGenre(genre: String?) { calls += "genre:$genre" }
        override fun onList(list: LiveZapList) { calls += "list:${listKey(list)}" }
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onRetry() { calls += "retry" }
    }

    private fun card(p: LiveProgrammeBrief, channel: LiveChannel) = LiveProgrammeCard(ref = p.ref, title = p.title, start = p.start, channel = channel, stop = p.stop)

    @Test
    fun theSearchWaitsForATitleAndListsItsHits() {
        val events = SearchEvents()
        remote.show { LiveSearchScreen(LiveSearchUi(), null, events, details, now = now) }
        compose.onNodeWithText(s(R.string.live_search_start)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_search_field))
        remote.right()
        remote.assertFocused(s(R.string.live_search_week))
        remote.ok()
        // The menu starts on the chosen entry («Nächste 7 Tage», the last); ↑↑ is «Heute».
        remote.assertFocused(s(R.string.live_search_week))
        remote.up(2)
        remote.ok()
        assertEquals("when:Today", events.calls.last())
        remote.assertEveryControlReachable()
    }

    @Test
    fun aHitOpensItsDetailsAndARunningOneSwitchesOn() {
        val events = SearchEvents()
        val hits = listOf(card(programmes(1)[0], channels[0]), card(programmes(2)[1], channels[1]))
        val ui = LiveSearchUi(
            query = LiveProgrammeQuery(text = "sendung"),
            result = Loadable.Ready(LiveProgrammeSearchPage(items = hits, total = 2, offset = 0, genres = listOf(LiveGenreCount("Testgenre", 2)), missingEpgChannels = 1)),
            genres = listOf("Testgenre"),
        )
        remote.show { LiveSearchScreen(ui, null, events, details, now = now) }
        compose.onNodeWithText(context.resources.getQuantityString(R.plurals.live_search_missing, 1, 1)).assertIsDisplayed()
        remote.assertFocused("Sendung 1-0")
        remote.right()
        remote.assertFocused(s(R.string.live_channels_watch, "Sendung 1-0"))
        remote.ok()
        assertEquals("watch:1", events.calls.last())
        remote.left()
        remote.down()
        remote.assertFocused("Sendung 2-1")
        remote.ok()
        assertEquals(hits[1].ref, opened.last())
        remote.back()
        remote.assertFocused("Sendung 2-1")
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    private class DayEvents : LiveDayEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onDay(day: LocalDate) { calls += "day:$day" }
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onFavorite() { calls += "heart" }
        override fun onRetry() { calls += "retry" }
    }

    @Test
    fun theDayOfAChannelStartsOnTheRunningProgrammeAndShowsItsGaps() {
        val events = DayEvents()
        val today = LocalDate.now()
        val list = programmes(5)
        val entries = listOf(LiveDayEntry(gapFrom = from - 60 * MINUTE, gapTo = from)) + list.map { LiveDayEntry(programme = it) }
        val ui = LiveDayUi(days = (0L..6L).map { today.plusDays(it) }, day = today, channel = channels[4], programme = Loadable.Ready(LiveDayProgramme(channel = channels[4], day = today, tz = ZoneId.systemDefault().id, hasEpg = true, propertyEntries = entries)))
        remote.show { LiveDayScreen(ui, null, events, details, now = now) }
        remote.assertFocused("Sendung 5-0")
        compose.onNodeWithText(s(R.string.live_epg_none), substring = true).assertIsDisplayed()
        remote.ok()
        assertEquals(list[0].ref, opened.last())
        remote.back()
        // ↑ leaves the list for the head; the days are buttons of the head.
        remote.up()
        assertFalse(remote.focusedLabel().contains("Sendung"))
        compose.onNodeWithTag(DayKeys.day(today)).requestFocus()
        remote.settle()
        remote.assertFocused(s(R.string.live_guide_today))
        remote.right()
        remote.ok()
        assertEquals("day:${today.plusDays(1)}", events.calls.last())
        repeat(2) { if (!remote.focusedLabel().contains(s(R.string.live_reminder_switchOn))) remote.up() }
        remote.assertFocused(s(R.string.live_reminder_switchOn))
        remote.ok()
        assertEquals("watch:5", events.calls.last())
        remote.right()
        remote.ok()
        assertEquals("heart", events.calls.last())
        remote.assertEveryControlReachable()
    }

    @Test
    fun aChannelWithoutProgrammeDataSaysSoAndStaysWatchable() {
        val events = DayEvents()
        val today = LocalDate.now()
        val ui = LiveDayUi(days = listOf(today), day = today, channel = channels[11], programme = Loadable.Ready(LiveDayProgramme(channel = channels[11], day = today, tz = "UTC", hasEpg = false, propertyEntries = emptyList())))
        remote.show { LiveDayScreen(ui, null, events, details, now = now) }
        compose.onNodeWithText(s(R.string.live_channelProgramme_noEpg)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_reminder_switchOn))
        remote.ok()
        assertEquals("watch:12", events.calls.last())
    }

    private class ReminderEvents : LiveRemindersEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onOpen(reminder: LiveReminder) { calls += "open:${reminder.id}" }
        override fun onChange(reminder: LiveReminder, lead: LiveReminderLead) { calls += "change:${reminder.id}:${lead.value}" }
        override fun onRemove(reminder: LiveReminder) { calls += "remove:${reminder.id}" }
        override fun onGuide() { calls += "guide" }
        override fun onRetry() { calls += "retry" }
    }

    private fun reminder(id: String, p: LiveProgrammeBrief, channel: LiveChannel, match: LiveReminder.MatchState = LiveReminder.MatchState.EXACT) =
        LiveReminder(id = id, leadMinutes = LiveReminderLead._5, remindAt = p.start - 5 * MINUTE, state = LiveReminderState.PLANNED, matchState = match, programme = p, channel = channel)

    @Test
    fun theRemindersChangeTheirLeadAndAreRemoved() {
        val events = ReminderEvents()
        val list = listOf(reminder("r1", programmes(1)[1], channels[0]), reminder("r2", programmes(2)[2], channels[1], LiveReminder.MatchState.MOVED_AUTO))
        remote.show { LiveRemindersScreen(Loadable.Ready(list), null, events, details, now = now) }
        remote.assertFocused("Sendung 1-1")
        remote.assertFocused(s(R.string.live_reminders_reminds, s(R.string.live_reminder_leadMinutes, "5")))
        remote.ok()
        assertEquals(list[0].programme.ref, opened.last())
        remote.back()
        remote.right()
        remote.assertFocused(s(R.string.live_reminders_editLabel, "Sendung 1-1"))
        remote.ok()
        remote.assertFocused(s(R.string.live_reminder_leadDefault, s(R.string.live_reminder_leadMinutes, "5")))
        remote.down()
        remote.ok()
        assertEquals("change:r1:15", events.calls.last())
        remote.right()
        remote.assertFocused(s(R.string.live_reminders_removeLabel, "Sendung 1-1"))
        remote.ok()
        assertEquals("remove:r1", events.calls.last())
        remote.left(2)
        remote.down()
        remote.assertFocused(s(R.string.live_reminders_moved))
        remote.assertEveryControlReachable()
    }

    @Test
    fun withoutRemindersThePageLeadsToTheGuide() {
        val events = ReminderEvents()
        remote.show { LiveRemindersScreen(Loadable.Empty, null, events, details, now = now) }
        compose.onNodeWithText(s(R.string.live_reminders_empty_title)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_programme_toGuide))
        remote.ok()
        assertEquals("guide", events.calls.last())
        // ↑ into the tab row.
        remote.up()
        val tab = remote.focusedLabel()
        assertTrue(tab, listOf(R.string.live_tabs_start, R.string.live_tabs_reminders).any { tab.contains(s(it)) })
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    private class StartEvents : LiveStartEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onWatch(channel: LiveChannel, list: LiveZapList) { calls += "watch:${channel.id}:$list" }
        override fun onClearRecent() { calls += "clear" }
        override fun onFavorites() { calls += "favorites" }
        override fun onRetry() { calls += "retry" }
        override fun onGenre(genre: String) { calls += "genre:$genre" }
    }

    @Test
    fun theStartHasNowSoonAndTheGenresOfTheProgrammeData() {
        val events = StartEvents()
        val favourite = channels[1].copy(favorite = true)
        val home = LiveHome(
            recent = listOf(channels[2].copy(now = programmes(3)[0])),
            favorites = listOf(favourite),
            epgAvailable = true,
            now = listOf(card(programmes(2)[0], favourite), card(programmes(1)[0], channels[0])),
            soon = listOf(card(programmes(4)[1], channels[3])),
            genres = listOf(LiveGenreCount("Testgenre", 3)),
        )
        remote.show { LiveStartScreen(Loadable.Ready(LiveStart(home, total = 12)), null, events, details, now = now) }
        // The guide's tabs on a server with it.
        compose.onNodeWithTag(LiveKeys.TAB_GUIDE).assertIsDisplayed()
        // «Jetzt im Fernsehen» has the start focus; OK switches on, a favourite through «Meine Sender».
        remote.assertFocused("Sendung 2-0")
        remote.ok()
        assertEquals("watch:2:Favorites", events.calls.last())
        remote.right()
        remote.ok()
        assertEquals("watch:1:All", events.calls.last())
        // «Gleich im Fernsehen»: OK opens the details.
        remote.down()
        remote.assertFocused("Sendung 4-1")
        remote.ok()
        assertEquals(programmes(4)[1].ref, opened.last())
        remote.back()
        // «Zuletzt gesehen» says what runs on the channel.
        remote.down()
        remote.assertFocused("Sendung 3-0")
        remote.down(2)
        remote.assertFocused("Testgenre")
        remote.ok()
        assertEquals("genre:Testgenre", events.calls.last())
        remote.down()
        remote.assertFocused(s(R.string.live_home_guide))
        remote.ok()
        assertEquals("tab:Guide", events.calls.last())
        remote.assertEveryControlReachable()
    }

    @Test
    fun aServerWithoutTheGuideShowsNoneOfIt() {
        val home = LiveHome(recent = listOf(channels[2]), favorites = emptyList())
        remote.show { LiveStartScreen(Loadable.Ready(LiveStart(home, total = 12)), null, StartEvents(), details, now = now) }
        compose.onNodeWithTag(LiveKeys.TAB_GUIDE).assertDoesNotExist()
        compose.onNodeWithTag(LiveKeys.TAB_REMINDERS).assertDoesNotExist()
        compose.onNodeWithTag(LiveKeys.LINK_GUIDE).assertDoesNotExist()
        remote.assertFocused(s(R.string.live_epg_none))
        assertFalse(compose.onAllNodes(hasTestTag(LiveKeys.NOW_ROW)).fetchSemanticsNodes().isNotEmpty())
    }

    private companion object {
        const val MINUTE = 60_000L
        const val HALF_HOUR = 30 * MINUTE
    }
}
