package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performSemanticsAction
import com.slouchcat.app.tv.shell.ShellTags
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveStartError
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.TestGroup
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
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
import java.util.concurrent.TimeUnit

/**
 * Live TV in the real shell of the TV app (concept 28 `14` 0 Grundsatz 1, 1.1, LS-20): the entry
 * «Live-TV» only with the right of the profile, the way Start → Sender → player and Back out of the
 * player, which ends the session (`14` 0 Grundsatz 6). The server is a fake, the player too.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveTvFlowTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val live = FakeLive()
    private val server = FakeLiveServer()
    private val engine = FakeEngine { 0 }

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    /** Waits (on the main looper's clock) until [done]. */
    private fun until(done: () -> Boolean) {
        repeat(WAIT_STEPS) {
            if (done()) return
            ShadowLooper.idleMainLooper(STEP_MS, TimeUnit.MILLISECONDS)
            remote.settle()
        }
        assertTrue("did not happen: ${server.calls}", done())
    }

    private companion object {
        const val WAIT_STEPS = 50
        const val STEP_MS = 100L
    }

    private fun features(tv: Boolean) = com.slouchcat.app.tv.shell.features.filterNot { it is LiveTvFeature } + LiveTvFeature(
        repository = { live },
        server = { server },
        engine = { _, _ -> engine },
        rights = { { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = tv))) } },
        capabilities = { _, _ -> { null } },
    )

    @Test
    fun withoutTheRightThereIsNoEntry() {
        pages.show({ it.copy(home = FakeHome()) }, features = features(tv = false))
        compose.onNodeWithTag(ShellTags.entry(LiveTvFeature.KEY)).assertDoesNotExist()
        // The real list of the app has the feature, and without the right no entry either (AK-L-292).
        assertTrue(com.slouchcat.app.tv.shell.features.any { it is LiveTvFeature })
    }

    @Test
    fun fromTheStartToTheChannelsToThePlayerAndBackOut() = walk()

    @Test
    @Config(qualifiers = "w1280dp-h720dp-land-television-mdpi")
    fun theSameWayOnALargerTv() = walk()

    @Test
    fun aGroupOfTheFiltersIsTheListThePlayerZapsThrough() {
        // Stage 1b (`14` 3.2, 4.8): the even channels in «Testgruppe Süd».
        live.channels = (1L..8L).map { id -> testChannel(id, groupIds = listOfNotNull(1L.takeIf { id % 2 == 0L })) }
        live.groups = listOf(TestGroup(1, "Testgruppe Süd"))
        pages.show({ it.copy(home = FakeHome()) }, features = features(tv = true))
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_allChannels))
        remote.ok()
        pages.waitFor("Testsender 1")
        remote.up()
        if (!remote.focusedLabel().contains(s(R.string.live_channels_filters_label))) remote.right()
        remote.ok()
        remote.assertFocused(s(R.string.live_channels_group))
        remote.ok()
        remote.assertFocused(s(R.string.live_channels_allChannels))
        remote.down(2)
        remote.assertFocused("Testgruppe Süd")
        remote.ok()
        until { "channels::null:null:false:0:group=1" in live.calls }
        remote.back()
        pages.waitFor(compose.activity.resources.getQuantityString(R.plurals.live_channels_groupHead, 4, "4", "Testgruppe Süd"))
        // Below the chips «Filter entfernen» (its own line beside the preview), then the list.
        remote.down()
        remote.assertFocused(s(R.string.live_channels_noMatch_action))
        remote.down()
        remote.assertFocused("Testsender 2")
        remote.ok()
        until { server.calls.isNotEmpty() && engine.loads.isNotEmpty() }
        assertEquals("create:2", server.calls.first())
        // Through the group: after 2 comes 4, not 3.
        remote.up()
        until { "tune:4" in server.calls }
        remote.back()
        until { engine.released }
    }

    /**
     * Stage 2 (contract 1.49.0): on a server with the guide the start has «Jetzt im Fernsehen», the
     * tab «Programm» opens the grid, OK on a future programme its details, «Erinnern» sets the
     * reminder with the default lead, and the tab «Erinnerungen» lists it.
     */
    @Test
    fun aReminderFromTheGuideIsInTheReminders() {
        val now = System.currentTimeMillis()
        val half = 30 * 60_000L
        live.guideKnown = true
        live.now = now
        val from = (now / half) * half
        live.programmes = (1L..8L).associateWith { id -> (0..5).map { testProgramme(id, from + it * half, 30, "Sendung $id-$it") } }.toMutableMap()
        pages.show({ it.copy(home = FakeHome()) }, features = features(tv = true))
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_now))
        remote.assertFocused("Sendung 1-0")
        // ↑ into the tab row, to «Programm».
        remote.up()
        repeat(4) { if (!remote.focusedLabel().contains(s(R.string.live_tabs_guide))) remote.right() }
        remote.assertFocused(s(R.string.live_tabs_guide))
        remote.ok()
        pages.waitFor(s(R.string.live_guide_searchProgram))
        until { live.calls.any { it.startsWith("guide:") } }
        remote.settle()
        remote.assertFocused("Sendung 1-0")
        remote.right()
        remote.assertFocused("Sendung 1-1")
        remote.ok()
        until { live.calls.any { it.startsWith("programme:") } }
        pages.waitFor(s(R.string.live_reminder_set))
        remote.assertFocused(s(R.string.live_reminder_set))
        remote.ok()
        remote.down()
        remote.right()
        remote.assertFocused(s(R.string.live_reminder_set))
        remote.ok()
        until { live.reminders.isNotEmpty() }
        assertEquals(com.slouchcat.core.api.generated.models.LiveReminderLead._5, live.reminders.single().leadMinutes)
        pages.waitFor(s(R.string.live_reminder_saved))
        // Back closes the details, Back again leaves the grid for the tab row; → to «Erinnerungen».
        remote.back()
        remote.back()
        remote.assertFocused(s(R.string.live_tabs_guide))
        remote.right()
        remote.assertFocused(s(R.string.live_tabs_reminders))
        remote.ok()
        until { "reminders" in live.calls }
        pages.waitFor("Sendung 1-1")
    }

    /** LS-24: the search of the app leads into the programme search, only on a server with the guide. */
    @Test
    fun theSearchOfTheAppLeadsIntoTheProgrammeSearch() {
        live.guideKnown = true
        live.now = System.currentTimeMillis()
        live.programmes = mutableMapOf(1L to listOf(testProgramme(1, live.now + 60 * 60_000L, 30, "Nachtzug")))
        pages.show({ it.copy(home = FakeHome(), search = com.slouchcat.core.browse.testing.FakeSearch(titles = emptyList())) }, features = features(tv = true))
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.nav_search))
        pages.waitFor(s(R.string.tv_search_space))
        for (ch in "na") {
            compose.onNode(androidx.compose.ui.test.hasContentDescription(ch.toString()) and androidx.compose.ui.test.hasClickAction())
                .performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.OnClick)
            remote.settle()
        }
        pages.waitFor(s(R.string.live_search_inGuide, "na"))
        compose.onNodeWithTag(com.slouchcat.app.tv.search.LIVE_GUIDE).performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.OnClick)
        until { live.calls.any { it.startsWith("search:na") } }
        pages.waitFor("Nachtzug")
    }

    /** `14` 3.13: a due reminder shows over the page; «Einschalten» opens the player on its channel. */
    @Test
    fun aDueReminderShowsOverThePageAndSwitchesOn() {
        val now = System.currentTimeMillis()
        live.guideKnown = true
        live.now = now
        val programme = testProgramme(3, now + 3 * 60_000L, 30, "Sendung bald")
        live.programmes = mutableMapOf(3L to listOf(programme))
        live.reminders += com.slouchcat.core.api.generated.models.LiveReminder(
            id = "r1", leadMinutes = com.slouchcat.core.api.generated.models.LiveReminderLead._5, remindAt = now - 2 * 60_000L,
            state = com.slouchcat.core.api.generated.models.LiveReminderState.PLANNED, matchState = com.slouchcat.core.api.generated.models.LiveReminder.MatchState.EXACT,
            programme = programme, channel = live.channels[2],
        )
        pages.show({ it.copy(home = FakeHome()) }, features = features(tv = true))
        pages.waitFor(s(R.string.live_reminder_switchOn))
        until { "reminders" in live.calls }
        compose.onNodeWithTag(ReminderNoticeKeys.NOTICE).assertIsDisplayed()
        // The page keeps its focus; the notice is reached on purpose.
        assertTrue(!remote.focusedLabel().contains(s(R.string.live_reminder_switchOn)))
        compose.onNodeWithTag(ReminderNoticeKeys.WATCH).performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.OnClick)
        until { server.calls.isNotEmpty() && engine.loads.isNotEmpty() }
        assertEquals("create:3", server.calls.first())
        compose.onNodeWithTag(ReminderNoticeKeys.NOTICE).assertDoesNotExist()
        remote.back()
        until { engine.released }
    }

    /** A server with the guide, the player on channel 1 from «Jetzt im Fernsehen», and its programme over the picture. */
    private fun programmeOverThePicture(beforeGuide: () -> Unit = {}) {
        val now = System.currentTimeMillis()
        val half = 30 * 60_000L
        live.guideKnown = true
        live.now = now
        val from = (now / half) * half
        live.programmes = (1L..8L).associateWith { id -> (0..5).map { testProgramme(id, from + it * half, 30, "Sendung $id-$it") } }.toMutableMap()
        pages.show({ it.copy(home = FakeHome()) }, features = features(tv = true))
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_now))
        remote.assertFocused("Sendung 1-0")
        remote.ok()
        until { "create:1" in server.calls }
        remote.settle()
        beforeGuide()
        val read = live.calls.count { it.startsWith("guide:") }
        remote.press(Key.Guide)
        until { live.calls.count { it.startsWith("guide:") } > read }
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.GUIDE_OVERLAY).assertIsDisplayed()
        remote.assertFocused("Sendung 1-0")
    }

    /** `14` 4.9 over a failed start: the programme says the missing confirmation the session told, not what its rows read. */
    @Test
    fun theProgrammeOverThePictureFollowsTheSession() {
        server.createAnswer = { channel ->
            ApiResult.Ok(FakeLiveServer.session("s-1", 1, channel, LiveSessionState.START_FAILED).copy(startError = LiveStartError(LiveStartError.Code.LIVE_CHANNEL_NOT_PERMITTED)))
        }
        programmeOverThePicture { pages.waitFor(s(R.string.live_errors_notPermitted)) }
        remote.assertFocused(s(R.string.live_channels_notPermitted))
        val cell = remote.focusedLabel()
        assertTrue(cell, !cell.contains(s(R.string.live_guide_cellNow, "", "", "").substringAfterLast(", ")))
        // ← over the gap before it (the window opens earlier), then the channel.
        remote.left(2)
        remote.assertFocused(s(R.string.live_channels_notPermittedText))
        // Another channel stays as its row says.
        remote.down()
        assertTrue(remote.focusedLabel(), !remote.focusedLabel().contains(s(R.string.live_channels_notPermitted)))
        remote.back()
        remote.assertFocused(s(R.string.live_errors_otherChannel))
        remote.back()
        until { engine.released }
    }

    /** The programme read while the channel plays is newer than the session's answer: its «Gestört» shows in the channel list too. */
    @Test
    fun anOutageOfTheProgrammeOverThePictureShowsInTheChannelList() {
        programmeOverThePicture { live.channels = live.channels.map { if (it.id == 1L) it.copy(state = LiveChannelState.DISTURBED) else it } }
        remote.assertFocused(s(R.string.live_channels_disturbed))
        remote.back()
        remote.left()
        remote.assertFocused(s(R.string.live_channels_unavailable))
        remote.back()
        remote.back()
        until { engine.released }
    }

    private fun walk() {
        pages.show({ it.copy(home = FakeHome()) }, features = features(tv = true))
        pages.waitFor(s(R.string.live_nav_title))
        compose.onNodeWithTag(ShellTags.entry(LiveTvFeature.KEY)).assertIsDisplayed()
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_allChannels))
        // Nothing seen yet and no favourites: the shortcuts have the start focus.
        remote.assertFocused(s(R.string.live_home_allChannels))
        remote.ok()
        pages.waitFor("Testsender 1")
        remote.assertFocused("Testsender 1")
        remote.down()
        remote.ok()
        until { server.calls.isNotEmpty() && engine.loads.isNotEmpty() }
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
        // The player: one session on channel 2, the zap list of the channel list; ↑ tunes the next.
        assertEquals("create:2", server.calls.first())
        assertEquals(1, engine.loads.size)
        remote.up()
        until { "tune:3" in server.calls }
        assertEquals(2, engine.loads.size)
        // Back leaves the player: the session ends, the player is released.
        remote.back()
        pages.waitFor("Testsender 1")
        until { engine.released }
        assertEquals("end:s-1", server.calls.last())
    }
}
