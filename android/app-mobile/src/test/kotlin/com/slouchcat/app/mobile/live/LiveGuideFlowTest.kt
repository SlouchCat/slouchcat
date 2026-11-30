package com.slouchcat.app.mobile.live

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.activity.ComponentDialog
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.app.mobile.shell.AppLink
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveStartError
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeLibraries
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTPS_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.session.StoredCredentials
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowDialog

/**
 * The programme guide in the real shell of the phone app (concept 28 stage 2, rule 8, AK-L-296,
 * AK-L-292): on a server with the guide the tabs Programm and Erinnerungen; the guide → the details
 * of what comes next → a reminder with 5 minutes → the reminders; Back leads from each page out of
 * the area and the app. A server before 1.49.0 (no `LiveHome.epgAvailable`) shows none of it and is
 * asked nothing of it (`docs/dev/VERTRAEGLICHKEIT.md`). Server and player are fakes.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveGuideFlowTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()
    private val live = FakeLive()
    private val server = FakeLiveServer()

    private val feature = LiveTvFeature(
        repository = { live },
        server = { server },
        engine = { _, _ -> FakeEngine { 0 } },
        rights = { { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = true))) } },
        capabilities = { _, _ -> { null } },
    )

    private val graph by lazy {
        AppGraph(
            context,
            features = listOf(LiveTestHome, feature),
            serverStore = FakeServers(HTTPS_SERVER),
            tokenStore = FakeTokens(StoredCredentials("token", "device-1")),
            accountStore = FakeAccounts(EMAIL, PRIMARY),
            librariesRepository = FakeLibraries(ApiResult.Ok(emptyList())),
        )
    }

    private fun waitFor(matcher: SemanticsMatcher) =
        compose.waitUntil(10_000) { compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty() }

    private fun back() = compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }

    private fun openLiveTv() {
        val entry = hasText(s(R.string.live_nav_title)) and hasClickAction()
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("home page"))
        val menu = hasContentDescription(s(R.string.app_shell_menuOpen)) and hasClickAction()
        compose.waitUntil(10_000) { compose.onAllNodes(menu).fetchSemanticsNodes().isNotEmpty() || compose.onAllNodes(entry).fetchSemanticsNodes().isNotEmpty() }
        if (compose.onAllNodes(entry).fetchSemanticsNodes().none { it.boundsInRoot.right > 0f }) compose.onAllNodes(menu).onFirst().performClick()
        waitFor(entry)
        compose.onAllNodes(entry).onFirst().performClick()
        waitFor(hasText(s(R.string.live_home_title)) and isHeading())
    }

    private val guideCalls get() = live.calls.filter { call -> listOf("guide", "now:", "reminders", "remind", "search", "day", "programme").any { call.startsWith(it) } }

    private fun anOlderServer() {
        live.guideKnown = false
        openLiveTv()
        compose.waitForIdle()
        for (text in listOf(s(R.string.live_tabs_guide), s(R.string.live_tabs_reminders), s(R.string.live_home_guide))) {
            assertTrue(text, compose.onAllNodes(hasText(text)).fetchSemanticsNodes().isEmpty())
        }
        compose.onNode(hasText(s(R.string.live_home_allChannels)) and hasClickAction()).performClick()
        waitFor(hasText(s(R.string.live_channels_title)) and isHeading())
        compose.waitForIdle()
        // No programme operation, and the channel list is asked as in stage 1b (the fake answers 404 to the guide).
        assertEquals(emptyList<String>(), guideCalls)
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_tabs_guide))).fetchSemanticsNodes().isEmpty())
    }

    @Test @Config(qualifiers = PHONE)
    fun anOlderServerHasNoGuidePhone() = anOlderServer()

    @Test @Config(qualifiers = TABLET)
    fun anOlderServerHasNoGuideTablet() = anOlderServer()

    private fun guideToReminder() {
        val now = System.currentTimeMillis()
        live.guideKnown = true
        live.now = now
        val next = testProgramme(1, now + 20 * 60_000L, 30, "Spaeter Testsendung")
        live.programmes = mutableMapOf(
            1L to listOf(testProgramme(1, now - 10 * 60_000L, 30, "Erste Testsendung"), next),
            2L to listOf(testProgramme(2, now - 5 * 60_000L, 60, "Zweite Testsendung")),
        )
        openLiveTv()
        waitFor(hasText(s(R.string.live_tabs_guide)) and hasClickAction())
        compose.onNode(hasText(s(R.string.live_tabs_guide)) and hasClickAction()).performClick()
        waitFor(hasText(s(R.string.live_tabs_guide)) and isHeading())
        val wide = context.resources.configuration.screenWidthDp >= 700
        if (wide) {
            // The grid: a cell opens the sheet, «Details» the page.
            waitFor(hasContentDescription(next.title, substring = true) and hasClickAction())
            compose.reveal(compose.onAllNodes(hasContentDescription(next.title, substring = true) and hasClickAction()).onFirst()).performClick()
            waitFor(hasTestTag(ProgrammeKeys.DETAILS))
            compose.onNode(hasTestTag(ProgrammeKeys.DETAILS)).performClick()
        } else {
            waitFor(hasTestTag(LiveGuideKeys.next(1)))
            compose.onNode(hasTestTag(LiveGuideKeys.next(1))).performClick()
        }
        waitFor(hasText(next.title) and isHeading())
        waitFor(hasScrollToNodeAction())
        compose.onNode(hasScrollToNodeAction()).performScrollToNode(hasTestTag(ProgrammeKeys.REMIND))
        compose.onNode(hasTestTag(ProgrammeKeys.REMIND)).performClick()
        waitFor(hasTestTag(ProgrammeKeys.SAVE))
        compose.reveal(compose.onNode(hasTestTag(ProgrammeKeys.SAVE))).performClick()
        compose.waitUntil(10_000) { live.reminders.isNotEmpty() }
        assertTrue(live.calls.toString(), "remind:${next.ref}:5" in live.calls)
        // Back to the guide, then to the reminders: the new one is there.
        back()
        waitFor(hasText(s(R.string.live_tabs_guide)) and isHeading())
        compose.onNode(hasText(s(R.string.live_tabs_reminders)) and hasClickAction()).performClick()
        waitFor(hasText(s(R.string.live_reminders_title)) and isHeading())
        waitFor(hasTestTag(LiveRemindersKeys.row("r1")))
        // Back leaves the area (the tabs replaced each other) and then the app.
        back()
        waitFor(hasText("home page"))
        back()
        compose.waitForIdle()
        assertTrue(compose.activity.isFinishing)
    }

    @Test @Config(qualifiers = PHONE)
    fun fromTheGuideToAReminderAndBackOutPhone() = guideToReminder()

    @Test @Config(qualifiers = TABLET)
    fun fromTheGuideToAReminderAndBackOutTablet() = guideToReminder()

    /** The player on channel 1 from «Jetzt im Fernsehen» and the sheet «Programm» over it, once [beforeSheet] is done. */
    private fun programmeInThePlayer(beforeSheet: () -> Unit) {
        val now = System.currentTimeMillis()
        live.guideKnown = true
        live.now = now
        live.programmes = (1L..8L).associateWith { id -> listOf(testProgramme(id, now - 10 * 60_000L, 30, "Testsendung $id")) }.toMutableMap()
        openLiveTv()
        val card = hasContentDescription("Testsendung 1", substring = true) and hasClickAction()
        waitFor(card)
        compose.reveal(compose.onAllNodes(card).onFirst()).performClick()
        compose.waitUntil(10_000) { "create:1" in server.calls }
        beforeSheet()
        waitFor(hasTestTag(LivePlayerKeys.GUIDE))
        compose.onNode(hasText(s(R.string.live_player_guide)) and hasClickAction()).performClick()
        waitFor(hasTestTag(LiveGuideKeys.head(1)))
    }

    private fun closeSheet() {
        compose.runOnUiThread { (ShadowDialog.getLatestDialog() as ComponentDialog).onBackPressedDispatcher.onBackPressed() }
        compose.waitUntil(10_000) { compose.onAllNodes(hasTestTag(LiveGuideKeys.head(1))).fetchSemanticsNodes().isEmpty() }
    }

    private val sheetHead get() = hasTestTag(LiveGuideKeys.head(1))

    /** `14` 4.9 over a failed start: the sheet says the missing confirmation the session told, not what its rows read. */
    @Test @Config(qualifiers = PHONE)
    fun theProgrammeInThePlayerFollowsTheSession() {
        server.createAnswer = { channel ->
            ApiResult.Ok(FakeLiveServer.session("s-1", 1, channel, LiveSessionState.START_FAILED).copy(startError = LiveStartError(LiveStartError.Code.LIVE_CHANNEL_NOT_PERMITTED)))
        }
        programmeInThePlayer { waitFor(hasTestTag(LivePlayerKeys.ERROR)) }
        compose.onNode(sheetHead and hasContentDescription(s(R.string.live_channels_notPermitted), substring = true)).assertExists()
        compose.onNode(hasTestTag(LiveGuideKeys.now(1)) and hasContentDescription(s(R.string.live_epg_remaining, "20"), substring = true)).assertDoesNotExist()
        // Another channel stays as its row says.
        compose.onNode(hasTestTag(LiveGuideKeys.head(2)) and hasContentDescription(s(R.string.live_channels_notPermitted), substring = true)).assertDoesNotExist()
        closeSheet()
        compose.onNode(hasTestTag(LivePlayerKeys.ERROR)).assertExists()
    }

    /** The programme read while the channel plays is newer than the session's answer: its «Gestört» shows in the list too. */
    @Test @Config(qualifiers = PHONE)
    fun anOutageOfTheProgrammeInThePlayerShowsInTheList() {
        programmeInThePlayer {
            compose.waitForIdle()
            live.channels = live.channels.map { if (it.id == 1L) it.copy(state = LiveChannelState.DISTURBED) else it }
        }
        val outage = hasContentDescription(s(R.string.live_channels_disturbed), substring = true)
        compose.onNode(sheetHead and outage).assertExists()
        closeSheet()
        waitFor(hasContentDescription(watch(live.channels[0]), substring = true) and outage and hasClickAction())
    }

    /** The links of the push messages of reminders lead to the reminders and to a programme, above the start of the area. */
    @Test
    fun theLinksOfThePushMessages() {
        assertEquals(AppLink("start", listOf(LiveStartRoute, LiveRemindersRoute)), feature.link("/live/reminders"))
        assertEquals(AppLink("start", listOf(LiveStartRoute, LiveProgrammeRoute("1-1796000000000-0a1b2c3d"))), feature.link("/live/programs/1-1796000000000-0a1b2c3d"))
        assertEquals(null, feature.link("/live/programs/"))
        assertEquals(null, feature.link("/live/programs/a/b"))
    }
}
