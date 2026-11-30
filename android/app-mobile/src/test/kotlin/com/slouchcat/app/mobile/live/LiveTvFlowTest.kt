package com.slouchcat.app.mobile.live

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.lifecycle.Lifecycle
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.app.mobile.shell.Feature
import com.slouchcat.app.mobile.shell.ShellRegistry
import com.slouchcat.app.mobile.shell.ShellTopBar
import com.slouchcat.app.mobile.shell.TopDestination
import com.slouchcat.app.mobile.shell.features
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeLibraries
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTPS_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.browse.testing.TestGroup
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.session.StoredCredentials
import com.slouchcat.core.strings.R
import kotlinx.serialization.Serializable
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit

@Serializable internal data object LiveTestHomeRoute

/** A start page of the shell with the menu button of the media choice, nothing else. */
internal object LiveTestHome : Feature {
    override val destinations = listOf(TopDestination("start", 10, LiveTestHomeRoute, R.string.nav_home, SlouchcatIcon.Home))

    override fun NavGraphBuilder.register(app: AppScope) {
        composable<LiveTestHomeRoute> { Column { ShellTopBar("home page") } }
    }
}

/**
 * Live-TV in the real shell of the phone app (concept 28 `14` 0 Grundsatz 1, 1.1, LS-20; rule 8):
 * the entry «Live-TV» in the media choice only with the right of the profile; Start → «Alle Sender»
 * → a channel → the player, ◂ ▸ tune on the same session, Back ends the session and leaves the area
 * and the app. The app in the background (AK-L-319, `14` 4.5): under 30 s the session stays, after
 * 30 s it ends, and back in front the same channel is tuned again («Neu eingeschaltet»). The server
 * and the player are fakes.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvFlowTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()
    private val live = FakeLive()
    private val server = FakeLiveServer()
    private val engines = mutableListOf<FakeEngine>()
    private var right = true

    /** The activity is in front: compose may be asked to settle (not while it is stopped). */
    private var resumed = true

    private val feature = LiveTvFeature(
        repository = { live },
        server = { server },
        engine = { _, _ -> FakeEngine { 0 }.also { engines += it } },
        rights = { { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = right))) } },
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

    /** Waits on the main looper's clock until [done]. */
    private fun until(done: () -> Boolean) {
        repeat(50) {
            if (done()) return
            ShadowLooper.idleMainLooper(100, TimeUnit.MILLISECONDS)
            // The page transitions of the NavHost run on the clock of compose.
            if (resumed) compose.waitForIdle()
        }
        assertTrue("did not happen: ${server.calls} ${live.calls} engines ${engines.size}", done())
    }

    private fun back() = compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }

    private val entry get() = hasText(s(R.string.live_nav_title)) and hasClickAction()

    /** The start page, then the entry «Live-TV» of the menu (phone) or of the side column (from 700 dp). */
    private fun openLiveTv() {
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("home page"))
        val menu = hasContentDescription(s(R.string.app_shell_menuOpen)) and hasClickAction()
        compose.waitUntil(10_000) { compose.onAllNodes(menu).fetchSemanticsNodes().isNotEmpty() || compose.onAllNodes(entry).fetchSemanticsNodes().isNotEmpty() }
        if (compose.onAllNodes(entry).fetchSemanticsNodes().none { it.boundsInRoot.right > 0f }) compose.onAllNodes(menu).onFirst().performClick()
        waitFor(entry)
        compose.onAllNodes(entry).onFirst().performClick()
        waitFor(hasText(s(R.string.live_home_title)) and isHeading())
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutTheRightThereIsNoEntryPhone() = withoutTheRight()

    @Test @Config(qualifiers = TABLET)
    fun withoutTheRightThereIsNoEntryTablet() = withoutTheRight()

    private fun withoutTheRight() {
        right = false
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("home page"))
        compose.waitForIdle()
        // No entry in the side column, and the phone without any other entry has no menu at all.
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_nav_title))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasContentDescription(s(R.string.app_shell_menuOpen))).fetchSemanticsNodes().isEmpty())
        // The real list of the app has the feature (AK-L-292: the other pages stay as they are).
        assertTrue(features.any { it is LiveTvFeature })
        assertEquals(1, ShellRegistry(features).mediaEntries(emptyList()).count { it.key == LiveTvFeature.KEY })
    }

    private fun walk() {
        openLiveTv()
        compose.onNode(hasText(s(R.string.live_home_allChannels)) and hasClickAction()).performClick()
        waitFor(hasText(s(R.string.live_channels_title)) and isHeading())
        waitFor(hasContentDescription(watch(live.channels[1]), substring = true) and hasClickAction())
        compose.onNode(hasContentDescription(watch(live.channels[1]), substring = true) and hasClickAction()).performClick()
        until { engines.singleOrNull()?.loads?.isNotEmpty() == true }
        // One session on channel 2 with the zap list of the channel list; ▸ tunes the next on the same session.
        assertEquals("create:2", server.calls.first())
        waitFor(hasContentDescription(s(R.string.live_player_nextChannel)) and hasClickAction())
        compose.onNode(hasContentDescription(s(R.string.live_player_nextChannel)) and hasClickAction()).performClick()
        until { "tune:3" in server.calls }
        assertEquals(2, engines.single().loads.size)
        // Back leaves the player: the session ends, the player is released.
        back()
        waitFor(hasText(s(R.string.live_channels_title)) and isHeading())
        until { engines.single().released && "end:s-1" in server.calls }
        // Back leaves the area (the tab replaced the start page) and then the app.
        back()
        waitFor(hasText("home page"))
        back()
        compose.waitForIdle()
        assertTrue(compose.activity.isFinishing)
    }

    @Test @Config(qualifiers = PHONE)
    fun fromTheEntryToThePlayerAndBackOutPhone() = walk()

    @Test @Config(qualifiers = TABLET)
    fun fromTheEntryToThePlayerAndBackOutTablet() = walk()

    /** Stage 1b (`14` 3.2, 4.8): a group of LD-09 is the list the player zaps through; Back leads out again. */
    private fun throughAGroup() {
        // The even channels in «Testgruppe Süd».
        live.channels = (1L..8L).map { id -> testChannel(id, groupIds = listOfNotNull(1L.takeIf { id % 2 == 0L })) }
        live.groups = listOf(TestGroup(1, "Testgruppe Süd"))
        openLiveTv()
        compose.onNode(hasText(s(R.string.live_home_allChannels)) and hasClickAction()).performClick()
        waitFor(hasText(s(R.string.live_channels_title)) and isHeading())
        compose.onNode(hasText(s(R.string.live_channels_filters_label)) and hasClickAction()).performClick()
        waitFor(hasText("Testgruppe Süd") and hasClickAction())
        compose.reveal(compose.onNode(hasText("Testgruppe Süd") and hasClickAction())).performClick()
        until { "channels::null:null:false:0:group=1" in live.calls }
        val show = pluralOf(R.plurals.live_channels_filters_show, 4)
        waitFor(hasText(show) and hasClickAction())
        compose.onNode(hasText(show) and hasClickAction()).performClick()
        val head = context.resources.getQuantityString(R.plurals.live_channels_groupHead, 4, "4", "Testgruppe Süd")
        waitFor(hasText(head.uppercase()) and isHeading())
        compose.onNode(hasContentDescription(watch(live.channels[1]), substring = true) and hasClickAction()).performClick()
        until { engines.singleOrNull()?.loads?.isNotEmpty() == true }
        assertEquals("create:2", server.calls.first())
        // Upright the list under the picture names the group (across it sits in the closed panel).
        if (context.resources.configuration.orientation == android.content.res.Configuration.ORIENTATION_PORTRAIT) {
            waitFor(hasText(s(R.string.live_player_listOf, "Testgruppe Süd")))
        }
        waitFor(hasContentDescription(s(R.string.live_player_nextChannel)) and hasClickAction())
        // Through the group: after 2 comes 4, not 3.
        compose.onNode(hasContentDescription(s(R.string.live_player_nextChannel)) and hasClickAction()).performClick()
        until { "tune:4" in server.calls }
        back()
        waitFor(hasText(head.uppercase()) and isHeading())
        until { engines.single().released && "end:s-1" in server.calls }
        back()
        waitFor(hasText("home page"))
        back()
        compose.waitForIdle()
        assertTrue(compose.activity.isFinishing)
    }

    @Test @Config(qualifiers = PHONE)
    fun aGroupOfTheFiltersIsTheListThePlayerZapsThroughPhone() = throughAGroup()

    @Test @Config(qualifiers = TABLET)
    fun aGroupOfTheFiltersIsTheListThePlayerZapsThroughTablet() = throughAGroup()

    /** The player on the favourite channel 4 (a card of «Meine Sender» on the start page). */
    private fun watchFavourite(favourites: List<Long> = listOf(4)) {
        live.favoriteOrder = favourites.toMutableList()
        openLiveTv()
        waitFor(hasContentDescription(watch(live.channels[3]), substring = true) and hasClickAction())
        compose.onNode(hasContentDescription(watch(live.channels[3]), substring = true) and hasClickAction()).performClick()
        until { engines.singleOrNull()?.loads?.isNotEmpty() == true }
        assertEquals("create:4", server.calls.first())
    }

    @Test @Config(qualifiers = PHONE)
    fun afterThirtySecondsInTheBackgroundTheSessionEndsAndComesBackRetuned() {
        watchFavourite()
        resumed = false
        compose.activityRule.scenario.moveToState(Lifecycle.State.CREATED)
        ShadowLooper.idleMainLooper(29, TimeUnit.SECONDS)
        assertFalse("ended too early: ${server.calls}", server.calls.any { it.startsWith("end:") })
        assertFalse(engines.single().wantsPlay)
        ShadowLooper.idleMainLooper(2, TimeUnit.SECONDS)
        // No sound in the background: the session ended with the stop message of the app.
        assertTrue(server.calls.toString(), "end:s-1" in server.calls)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        resumed = true
        until { server.count("create:") == 2 }
        assertEquals("create:4", server.calls.last { it.startsWith("create:") })
        waitFor(hasText(s(R.string.live_player_retuned)))
        until { engines.single().loads.size == 2 }
    }

    @Test @Config(qualifiers = PHONE)
    fun aShortBreakKeepsTheSession() {
        watchFavourite()
        compose.activityRule.scenario.moveToState(Lifecycle.State.CREATED)
        ShadowLooper.idleMainLooper(10, TimeUnit.SECONDS)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        compose.waitForIdle()
        assertFalse(server.calls.toString(), server.calls.any { it.startsWith("end:") })
        assertEquals(1, server.count("create:"))
        assertTrue(engines.single().wantsPlay)
    }

    @Test @Config(qualifiers = PHONE)
    fun theZapListOfAFavouriteIsMyChannels() {
        watchFavourite(listOf(4, 6))
        compose.onNode(hasText(s(R.string.live_player_listOf, s(R.string.live_channels_myChannels)))).assertExists()
        waitFor(hasContentDescription(s(R.string.live_player_nextChannel)) and hasClickAction())
        compose.onNode(hasContentDescription(s(R.string.live_player_nextChannel)) and hasClickAction()).performClick()
        until { "tune:6" in server.calls }
    }
}
