package com.slouchcat.app.mobile.share

import android.content.Context
import android.view.View
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertHeightIsAtLeast
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.navigation.NavHostController
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.crypto.Base64Url
import com.slouchcat.core.design.QrContent
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.session.ServerCode
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private const val PHONE = "w412dp-h915dp"
private const val TABLET = "w1280dp-h800dp-land"

private fun s(id: Int, vararg args: Any): String = ApplicationProvider.getApplicationContext<Context>().getString(id, *args)

/** «Server teilen» (rule 8): two widths, the large font, every control labelled and reachable, back leads out. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class ShareServerScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val events = mutableListOf<String>()
    private val key = Base64Url.encode(ByteArray(32) { 7 })

    private fun address(text: String, code: Boolean = true) = text.toHttpUrl().let { SharedAddress(it, if (code) ServerCode.encode(it, key) else null) }

    private val public = address("https://media.example.test")
    private val own = address("http://192.0.2.10:8096")

    private fun show(state: ShareServerUiState) = compose.setContent {
        SlouchcatTheme {
            ShareServerScreen(
                state = state,
                snackbar = SnackbarHostState(),
                onBack = { events += "back" },
                onRetry = { events += "retry" },
                onLocalOnly = { events += "local:$it" },
                onCopy = { events += "copy:$it" },
            )
        }
    }

    private fun show(public: SharedAddress?, own: SharedAddress?, validKey: Boolean = true, localOnly: Boolean = false) =
        show(ShareServerUiState(Loadable.Ready(SharedServer(public, own, validKey)), localOnly))

    private fun shows(id: Int) = compose.onNodeWithText(s(id), substring = true).performScrollTo().assertIsDisplayed()

    private fun lacks(id: Int) = compose.onNodeWithText(s(id), substring = true).assertDoesNotExist()

    private fun code(address: SharedAddress) = compose.reveal(compose.onNodeWithContentDescription(s(R.string.app_share_codeLabel, address.text)))
        .assertIsDisplayed().assert(SemanticsMatcher.expectValue(QrContent, address.code!!))

    private fun choice() {
        show(public, own)
        compose.onNodeWithText(s(R.string.app_share_title)).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        code(public)
        compose.onNodeWithText(s(R.string.app_share_everywhere)).performScrollTo().assertIsSelected()
        compose.onNodeWithText(s(R.string.app_share_localOnly)).assertIsNotSelected().performClick()
        lacks(R.string.app_share_localHint)
        lacks(R.string.app_share_ownHint)
        lacks(R.string.app_more_insecureTitle)
        compose.onNodeWithText(s(R.string.app_share_copy)).performScrollTo().assertHeightIsAtLeast(48.dp).performClick()
        for (id in listOf(R.string.app_share_step1, R.string.app_share_step2, R.string.app_share_step3, R.string.app_share_noPassword)) shows(id)
        compose.onNodeWithContentDescription(s(R.string.common_back)).performClick()
        assertEquals(listOf("local:true", "copy:https://media.example.test", "back"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun choicePhone() = choice()

    @Test @Config(qualifiers = TABLET)
    fun choiceTablet() = choice()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun choicePhoneLargeFont() = choice()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun choiceTabletLargeFont() = choice()

    private fun local() {
        show(public, own, localOnly = true)
        code(own)
        shows(R.string.app_share_localHint)
        shows(R.string.app_more_insecureTitle)
        compose.onNodeWithText(s(R.string.app_share_copy)).performScrollTo().performClick()
        assertEquals(listOf("copy:http://192.0.2.10:8096"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun localPhone() = local()

    @Test @Config(qualifiers = TABLET)
    fun localTablet() = local()

    @Test @Config(qualifiers = PHONE)
    fun onlyTheOwnAddress() {
        show(null, own)
        code(own)
        shows(R.string.app_share_ownHint)
        shows(R.string.app_more_insecureTitle)
        lacks(R.string.app_share_everywhere)
    }

    @Test @Config(qualifiers = PHONE)
    fun noAddressForAnotherDevice() {
        show(null, null)
        shows(R.string.app_share_loopback)
        lacks(R.string.app_share_copy)
        lacks(R.string.app_share_step1)
    }

    @Test @Config(qualifiers = PHONE)
    fun tooLongForACode() {
        show(address("https://media.example.test", code = false), null)
        shows(R.string.app_share_tooLong)
        shows(R.string.app_share_copy)
        lacks(R.string.app_share_step1)
    }

    @Test @Config(qualifiers = PHONE)
    fun noKeyNoCode() {
        show(null, address("https://media.example.test", code = false), validKey = false)
        shows(R.string.app_share_noKey)
        lacks(R.string.app_share_tooLong)
        shows(R.string.app_share_copy)
    }

    /**
     * The whole code stands in the visible part before anyone scrolls. [column] and [top] are what
     * the frame of the app takes in a window of this size: its side column and the status bar.
     */
    private fun wholeCode(besides: Boolean, column: Dp = 0.dp, top: Dp = 24.dp) {
        compose.setContent {
            SlouchcatTheme {
                Box(Modifier.padding(start = column, top = top)) {
                    ShareServerScreen(ShareServerUiState(Loadable.Ready(SharedServer(public, own, true))), SnackbarHostState(), {}, {}, {}, {})
                }
            }
        }
        val node = compose.onNodeWithContentDescription(s(R.string.app_share_codeLabel, public.text)).fetchSemanticsNode()
        val visible = node.boundsInRoot
        assertEquals("cut", node.size.height.toFloat(), visible.height, 1f)
        assertEquals("not a square", visible.width, visible.height, 1f)
        assertTrue("too small to scan: ${visible.height}", visible.height >= 200f)
        val choice = compose.onNodeWithText(s(R.string.app_share_everywhere)).fetchSemanticsNode().boundsInRoot
        if (besides) assertTrue("the choice stands right of the code", choice.left > visible.right) else assertTrue("the choice stands above the code", choice.bottom < visible.top)
        compose.onNodeWithText(s(R.string.app_share_noPassword)).performScrollTo().assertIsDisplayed()
        if (besides) assertEquals("the code stays", visible, node.boundsInRoot)
    }

    @Test @Config(qualifiers = "w915dp-h412dp-land")
    fun wholeCodePhoneOnItsSide() = wholeCode(besides = true, column = 236.dp)

    @Test @Config(qualifiers = "w800dp-h360dp-land")
    fun wholeCodeLowPhoneOnItsSide() = wholeCode(besides = true, column = 236.dp)

    @Test @Config(qualifiers = "w640dp-h360dp-land")
    fun wholeCodeSmallPhoneOnItsSide() = wholeCode(besides = true)

    @Test @Config(qualifiers = "w800dp-h360dp-land", fontScale = 2f)
    fun wholeCodeLowPhoneOnItsSideLargeFont() = wholeCode(besides = true, column = 236.dp)

    @Test @Config(qualifiers = TABLET)
    fun wholeCodeTablet() = wholeCode(besides = true, column = 236.dp)

    @Test @Config(qualifiers = PHONE)
    fun wholeCodePhone() = wholeCode(besides = false)

    private fun failed() {
        show(ShareServerUiState(Loadable.Failed(LoadError.Offline)))
        compose.onNodeWithText(s(R.string.app_share_failed)).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.app_share_failed)) and SemanticsMatcher.expectValue(SemanticsProperties.LiveRegion, LiveRegionMode.Polite)).assertExists()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithText(s(R.string.app_share_retry)).assertHeightIsAtLeast(48.dp).performClick()
        assertEquals(listOf("retry"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun failedPhone() = failed()

    @Test @Config(qualifiers = TABLET)
    fun failedTablet() = failed()

    private fun staysOn(view: View): Boolean =
        view.keepScreenOn || (view as? android.view.ViewGroup)?.let { g -> (0 until g.childCount).any { staysOn(g.getChildAt(it)) } } == true

    @Test @Config(qualifiers = PHONE)
    fun theScreenIsBrightAndOnOnlyWhileThePageIsOpen() {
        var open by mutableStateOf(true)
        compose.setContent {
            SlouchcatTheme { if (open) ShareServerScreen(ShareServerUiState(), SnackbarHostState(), {}, {}, {}, {}) }
        }
        compose.waitForIdle()
        val window = compose.activity.window
        assertEquals(WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_FULL, window.attributes.screenBrightness)
        assertTrue(staysOn(window.decorView))
        compose.runOnUiThread { open = false }
        compose.waitForIdle()
        assertEquals(WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE, window.attributes.screenBrightness)
        assertFalse(staysOn(window.decorView))
    }

    @Test @Config(qualifiers = PHONE)
    fun theBackOfTheSystemLeadsOut() {
        var nav: NavHostController? = null
        compose.setContent {
            val controller = rememberNavController().also { nav = it }
            SlouchcatTheme {
                NavHost(controller, startDestination = "more") {
                    composable("more") {}
                    composable("share") { ShareServerScreen(ShareServerUiState(), SnackbarHostState(), {}, {}, {}, {}) }
                }
            }
        }
        compose.runOnUiThread { nav!!.navigate("share") }
        compose.onNodeWithText(s(R.string.app_share_title)).assertIsDisplayed()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals("more", nav!!.currentDestination!!.route)
    }
}
