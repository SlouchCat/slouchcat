package com.slouchcat.app.mobile.share

import android.content.ClipboardManager
import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.rememberNavController
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.app.mobile.shell.Navigator
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.crypto.Base64Url
import com.slouchcat.core.api.generated.models.Health
import com.slouchcat.core.api.generated.models.ServerShare
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTP_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.session.ServerRepository
import com.slouchcat.core.session.StoredCredentials
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** «Adresse kopieren» in the page as the app registers it: the clipboard and the one message. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "w412dp-h915dp")
class ShareServerFeatureTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()

    private val server = object : ServerRepository {
        override suspend fun health(server: HttpUrl): ApiResult<Health> = ApiResult.Offline

        override suspend fun share(server: HttpUrl): ApiResult<ServerShare> =
            ApiResult.Ok(ServerShare(serverKey = Base64Url.encode(ByteArray(32) { 7 }), publicUrl = "https://media.example.test/"))
    }

    @Test
    fun copyPutsTheShownAddressIntoTheClipboardAndSaysItOnce() {
        val feature = ShareServerFeature { server }
        val graph = AppGraph(
            context,
            serverStore = FakeServers(HTTP_SERVER),
            tokenStore = FakeTokens(StoredCredentials("token", "device-1")),
            accountStore = FakeAccounts(EMAIL, PRIMARY),
        )
        compose.waitUntil(5_000) { graph.session.server != null }
        compose.setContent {
            SlouchcatTheme {
                val controller = rememberNavController()
                val app = AppScope(graph, Navigator(controller, graph.registry))
                NavHost(controller, startDestination = ShareServerRoute) { with(feature) { register(app) } }
            }
        }
        val clipboard = context.getSystemService(ClipboardManager::class.java)
        fun copied() = clipboard.primaryClip!!.getItemAt(0).text.toString()
        val copy = compose.onNodeWithText(context.getString(R.string.app_share_copy))
        copy.performScrollTo().performClick()
        assertEquals("https://media.example.test", copied())

        compose.onNodeWithText(context.getString(R.string.app_share_localOnly)).performScrollTo().performClick()
        repeat(3) { copy.performScrollTo().performClick() }
        assertEquals("http://192.0.2.10:8096", copied())
        val message = context.getString(R.string.app_share_copied)
        compose.onNodeWithText(message).assertIsDisplayed()
        // Four taps leave one message: after the time of one it is gone, none waits behind it.
        compose.mainClock.advanceTimeBy(ONE_MESSAGE_MS)
        compose.waitForIdle()
        compose.onAllNodesWithText(message).fetchSemanticsNodes().let { assertEquals(0, it.size) }
    }

    private companion object {
        /** `SnackbarDuration.Short` (4 s) and its fade. */
        const val ONE_MESSAGE_MS = 5_000L
    }
}
