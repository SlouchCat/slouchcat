package com.slouchcat.app.mobile.livetv

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.browse.LiveTvRoute
import com.slouchcat.app.mobile.item.DetailStartFeature
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.app.mobile.shell.AppLink
import com.slouchcat.app.mobile.testing.FakeAuth
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeLibraries
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTPS_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveTvController
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.session.AuthRepository
import com.slouchcat.core.session.StoredCredentials
import com.slouchcat.core.strings.R
import androidx.lifecycle.Lifecycle
import okhttp3.HttpUrl
import kotlin.coroutines.EmptyCoroutineContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * «Fernsehen» through the real NavHost (concept 31, 11.5; rule 8 «Zurück führt hinaus»): the
 * entry of the media choice only when `getSession` says `liveTv`; it opens the page without the
 * shell and the channel list without a picture (concept 32, E-M2); a tapped channel plays over the stream of the own server with its neighbours and the
 * `X-Slouchcat-Player` of the page and the decoders of the phone; Back leaves, ends the request and
 * releases the player; leaving the screen ends the request, the return starts it again.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvFeatureTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()
    private val player = FakeLiveTvPlayer()
    private var lists = 0

    private fun graph(liveTv: Boolean): AppGraph {
        val auth = object : AuthRepository by FakeAuth() {
            override suspend fun session(server: HttpUrl) = ApiResult.Ok(sessionInfo().copy(liveTv = liveTv))
        }
        return AppGraph(
            context,
            features = listOf(
                DetailStartFeature,
                LiveTvFeature(
                    player = { _, _ -> player },
                    channels = {
                        LiveChannels {
                            lists++
                            ApiResult.Ok(LiveChannelList(channels = CHANNELS, groups = groupsOf(CHANNELS)))
                        }
                    },
                    codecs = { _, _ -> "h264,aac" },
                    last = { LastLiveChannel.None },
                    background = EmptyCoroutineContext,
                ),
            ),
            serverStore = FakeServers(HTTPS_SERVER),
            tokenStore = FakeTokens(StoredCredentials("token", "device-1")),
            accountStore = FakeAccounts(EMAIL, PRIMARY),
            librariesRepository = FakeLibraries(),
            authRepository = auth,
        )
    }

    private fun waitFor(matcher: SemanticsMatcher) {
        compose.waitForIdle()
        compose.onAllNodes(matcher).fetchSemanticsNodes().also { assertTrue("not shown: $matcher", it.isNotEmpty()) }
    }

    private fun back() = compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }

    private fun shown(text: String) = compose.onAllNodes(hasText(text)).fetchSemanticsNodes().isNotEmpty()

    @Test @Config(qualifiers = TABLET)
    fun theEntryShowsOnlyWithTheRight() {
        compose.setContent { SlouchcatNavHost(graph(liveTv = false)) }
        waitFor(hasText("start page"))
        compose.waitForIdle()
        assertTrue(!shown(s(R.string.nav_liveTv)))
        assertEquals(0, lists)
    }

    @Test @Config(qualifiers = TABLET)
    fun theEntryOpensTheListAndATapTheChannelAndBackLeaves() {
        compose.setContent { SlouchcatNavHost(graph(liveTv = true)) }
        waitFor(hasText(s(R.string.nav_liveTv)))
        compose.onNodeWithText(s(R.string.nav_liveTv)).performClick()
        // E-M2 (concept 32): the list without a picture; nothing is asked for until a line is tapped.
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
        assertTrue(player.opens.isEmpty())
        compose.onNodeWithTag(LiveTvListKeys.row(3)).performClick()
        waitFor(hasTestTag(LiveTvKeys.PICTURE))
        // The first channel by number, its neighbours in the ring, one player value for the page.
        // The decoders of the phone name the form the server sends (package 4, 11.4).
        assertEquals(listOf("https://media.example.test/api/v1/live/channels/3/stream?prev=7&next=5&codecs=h264%2Caac"), player.opens)
        assertTrue(player.headers.single()[LiveTvController.PLAYER_HEADER].orEmpty().isNotEmpty())
        // The page has no shell: the media choice is gone.
        assertTrue(!shown(s(R.string.nav_liveTv)))
        // Back closes the picture first (E-M2), the next one leaves «Fernsehen».
        back()
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
        compose.waitForIdle()
        assertEquals(1, player.stops)
        back()
        waitFor(hasText("start page"))
        compose.waitForIdle()
        assertTrue(player.released)
        assertEquals(1, player.stops)
    }

    @Test @Config(qualifiers = PHONE)
    fun theOverlayBackClosesThePictureOnAPhone() {
        val graph = graph(liveTv = true)
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("start page"))
        graph.links.request(AppLink("start", listOf(LiveTvRoute)))
        // E-M2 (concept 32): the list first, a tap starts the channel.
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
        compose.onNodeWithTag(LiveTvListKeys.row(3)).performClick()
        waitFor(hasTestTag(LiveTvKeys.PICTURE))
        assertEquals(1, player.opens.size)
        // A swipe-free way to the next channel: the overlay's button.
        compose.onNode(androidx.compose.ui.test.hasContentDescription(s(R.string.liveTv_nextChannel))).performClick()
        compose.waitForIdle()
        assertEquals("https://media.example.test/api/v1/live/channels/5/stream?prev=3&next=7&codecs=h264%2Caac", player.opens.last())
        // The overlay's «Zurück» closes the picture (E-M2); Back from the list leaves.
        compose.onNode(androidx.compose.ui.test.hasContentDescription(s(R.string.common_back))).performClick()
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
        back()
        waitFor(hasText("start page"))
        compose.waitForIdle()
        assertTrue(player.released)
    }

    /** 20.1 and 12.2: the app leaves the screen, the request ends and the decoders go back; the return starts the channel again. */
    @Test @Config(qualifiers = PHONE)
    fun theBackgroundEndsTheRequestAndTheReturnStartsAgain() {
        val graph = graph(liveTv = true)
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("start page"))
        graph.links.request(AppLink("start", listOf(LiveTvRoute)))
        // E-M2 (concept 32): the list first, a tap starts the channel.
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
        compose.onNodeWithTag(LiveTvListKeys.row(3)).performClick()
        waitFor(hasTestTag(LiveTvKeys.PICTURE))
        assertEquals(listOf("open"), player.calls)
        compose.activityRule.scenario.moveToState(Lifecycle.State.CREATED)
        compose.waitForIdle()
        assertEquals(listOf("open", "stop", "background"), player.calls)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        compose.waitForIdle()
        assertEquals(listOf("open", "stop", "background", "open"), player.calls)
        assertTrue(player.opens.last().endsWith("/3/stream?prev=7&next=5&codecs=h264%2Caac"))
    }
}
