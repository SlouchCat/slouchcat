package com.slouchcat.app.mobile.setup

import android.content.Context
import android.view.View
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ComposeTimeoutException
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertHeightIsAtLeast
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import com.slouchcat.app.mobile.scan.ScanActions
import com.slouchcat.app.mobile.scan.ScannerTrouble
import com.slouchcat.app.mobile.testing.TestScanner
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.unit.dp
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.session.ServerInfo
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private const val PHONE = "w412dp-h915dp"
private const val TABLET = "w1280dp-h800dp-land"

private fun s(id: Int, vararg args: Any): String =
    ApplicationProvider.getApplicationContext<Context>().getString(id, *args)

/**
 * The page «Serveradresse» (rule 8 for the phone app): every control reachable and labelled, in
 * both widths of the mockup (412 dp and 1280 dp).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class SetupScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val events = mutableListOf<String>()

    private fun show(state: SetupUiState) {
        compose.setContent {
            SlouchcatTheme {
                SetupScreen(
                    state = state,
                    onAddressChange = { events += "address:$it" },
                    onConnect = { events += "connect" },
                    onConfirmInsecure = { events += "confirm" },
                    onDismissInsecure = { events += "dismiss" },
                    onChangeAddress = { events += "change" },
                    onNext = { events += "next" },
                    scanner = TestScanner(),
                    onScan = { events += "scan" },
                    scan = ScanActions(onClosed = { events += "closed" }),
                )
            }
        }
    }

    private fun emptyPage() {
        show(SetupUiState())
        compose.onNodeWithText(s(R.string.app_setup_title)).assertIsDisplayed()
            .assert(SemanticsMatcher.keyIsDefined(SemanticsProperties.Heading))
        compose.onNodeWithText(s(R.string.app_setup_tagline)).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNodeWithText(s(R.string.app_setup_addressHint)).performScrollTo().assertIsDisplayed()
        compose.onNode(hasSetTextAction() and hasText(s(R.string.app_setup_addressLabel)))
            .performScrollTo()
            .assertHeightIsAtLeast(48.dp)
            .performTextInput("medien.example.test")
        compose.onNodeWithText(s(R.string.app_setup_connect))
            .performScrollTo()
            .assertHeightIsAtLeast(48.dp)
            .assertHasClickAction()
            .performClick()
        assertEquals(listOf("address:medien.example.test", "connect"), events)
    }

    @Test
    @Config(qualifiers = PHONE)
    fun emptyPagePhone() = emptyPage()

    @Test
    @Config(qualifiers = TABLET)
    fun emptyPageTablet() = emptyPage()

    private fun scanEntry() {
        show(SetupUiState(scanProblem = SetupScanProblem.OtherServer))
        compose.onNodeWithText(s(R.string.app_setup_scan_error_otherServer)).performScrollTo().assertIsDisplayed()
        compose.onNode(hasText(s(R.string.app_setup_scan_error_otherServer)) and SemanticsMatcher.expectValue(SemanticsProperties.LiveRegion, LiveRegionMode.Polite)).assertExists()
        compose.onNodeWithText(s(R.string.app_setup_scan_hint)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(s(R.string.app_setup_scan_or)).performScrollTo().assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNodeWithText(s(R.string.app_setup_scan_action)).performScrollTo().assertHeightIsAtLeast(48.dp).performClick()
        assertEquals(listOf("scan"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun scanEntryPhone() = scanEntry()

    @Test @Config(qualifiers = TABLET)
    fun scanEntryTablet() = scanEntry()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun scanEntryPhoneLargeFont() = scanEntry()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun scanEntryTabletLargeFont() = scanEntry()

    private fun scanPage() {
        show(SetupUiState(scanning = true))
        compose.onNodeWithText(s(R.string.app_setup_scan_aim)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.app_setup_connect)).assertDoesNotExist()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithContentDescription(s(R.string.app_tv_scan_close)).performClick()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(listOf("closed", "closed"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun scanPagePhone() = scanPage()

    @Test @Config(qualifiers = TABLET)
    fun scanPageTablet() = scanPage()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun scanPagePhoneLargeFont() = scanPage()

    @Test @Config(qualifiers = PHONE)
    fun everyScanProblemHasItsText() {
        var problem by mutableStateOf<SetupScanProblem>(SetupScanProblem.Unreachable)
        compose.setContent {
            SlouchcatTheme { SetupScreen(SetupUiState(scanProblem = problem), {}, {}, {}, {}, {}, {}, scanner = TestScanner()) }
        }
        val texts = mapOf(
            SetupScanProblem.Unreachable to R.string.app_setup_scan_error_unreachable,
            SetupScanProblem.OtherServer to R.string.app_setup_scan_error_otherServer,
            SetupScanProblem.Newer to R.string.app_setup_scan_error_newer,
            SetupScanProblem.TvCode to R.string.app_setup_scan_error_tvCode,
            SetupScanProblem.Foreign to R.string.app_setup_scan_error_foreign,
            SetupScanProblem.Scanner(ScannerTrouble.NoPlayServices) to R.string.app_tv_problem_noPlayServices,
        )
        for ((value, text) in texts) {
            compose.runOnUiThread { problem = value }
            compose.onNodeWithText(s(text)).performScrollTo().assertIsDisplayed()
        }
    }

    /** What a scan led to is said and shown without a scroll of the reader, also on a low screen. */
    private fun results() {
        var state by mutableStateOf(SetupUiState(scanning = true))
        compose.setContent {
            SlouchcatTheme { SetupScreen(state, {}, {}, {}, {}, {}, {}, scanner = TestScanner()) }
        }
        val polite = SemanticsMatcher.expectValue(SemanticsProperties.LiveRegion, LiveRegionMode.Polite)
        val address = "http://192.0.2.10:8096"
        val errors = mapOf(
            SetupError.TooOld("1.41.3", "1.42.0") to s(R.string.app_setup_error_tooOld, "1.41.3", "1.42.0"),
            SetupError.NotSlouchcat to s(R.string.app_setup_error_notSlouchcat),
            SetupError.HttpsRequired("https://192.0.2.10") to s(R.string.app_tls_httpsRequired, "https://192.0.2.10"),
        )
        for ((error, text) in errors) {
            compose.runOnUiThread { state = SetupUiState(scanning = true) }
            compose.waitForIdle()
            compose.runOnUiThread { state = SetupUiState(address = address, error = error) }
            compose.onNode(hasText(text) and polite).assertIsDisplayed()
        }
        compose.runOnUiThread { state = SetupUiState(scanning = true) }
        compose.waitForIdle()
        compose.runOnUiThread { state = SetupUiState(address = address, found = ServerInfo("$address/".toHttpUrl(), "1.63.0", "1.63.0")) }
        compose.onNode(hasText(s(R.string.app_setup_found)) and polite).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.app_setup_next)).assertIsDisplayed()
    }

    @Test @Config(qualifiers = "w412dp-h560dp")
    fun resultsLowPhone() = results()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun resultsPhoneLargeFont() = results()

    @Test @Config(qualifiers = TABLET)
    fun resultsTablet() = results()

    /** The system's bar at the bottom covers neither a message nor «Weiter» (three buttons: 48 dp). */
    private fun resultsAboveTheBar() {
        var state by mutableStateOf(SetupUiState(scanning = true))
        var view: View? = null
        var bar = 0
        compose.setContent {
            view = LocalView.current
            // Read outside the page too: without any reader Robolectric forgets the bar between two pages.
            bar = WindowInsets.safeDrawing.getBottom(LocalDensity.current)
            SlouchcatTheme { SetupScreen(state, {}, {}, {}, {}, {}, {}, scanner = TestScanner()) }
        }
        compose.runOnIdle {
            ViewCompat.dispatchApplyWindowInsets(
                view!!,
                WindowInsetsCompat.Builder().setInsets(WindowInsetsCompat.Type.navigationBars(), Insets.of(0, 0, 0, 48)).build(),
            )
        }
        val address = "http://192.0.2.10:8096"
        val problem = s(R.string.app_setup_scan_error_unreachable)
        val error = s(R.string.app_setup_error_notSlouchcat)
        val results = listOf(
            problem to SetupUiState(address = address, scanProblem = SetupScanProblem.Unreachable),
            error to SetupUiState(address = address, error = SetupError.NotSlouchcat),
            s(R.string.app_setup_next) to SetupUiState(address = address, found = ServerInfo("$address/".toHttpUrl(), "1.63.0", "1.63.0")),
        )
        for ((text, result) in results) {
            compose.runOnUiThread { state = SetupUiState(scanning = true) }
            compose.waitForIdle()
            compose.runOnUiThread { state = result }
            compose.waitForIdle()
            assertEquals("the bar is there", 48, bar)
            val node = compose.onNode(hasText(text) and !hasSetTextAction()).assertIsDisplayed().fetchSemanticsNode()
            assertEquals("cut: $text", node.size.height.toFloat(), node.boundsInRoot.height, 1f)
            assertTrue("under the bar: $text", node.boundsInRoot.bottom <= view!!.height - 48f)
        }
    }

    @Test @Config(qualifiers = "w412dp-h560dp")
    fun resultsAboveTheBarLowPhone() = resultsAboveTheBar()

    @Test @Config(qualifiers = "w915dp-h412dp-land")
    fun resultsAboveTheBarPhoneOnItsSide() = resultsAboveTheBar()

    /** The button that opened the scanner shows and says that the scanned address is being asked. */
    private fun checkingAScan() {
        var state by mutableStateOf(SetupUiState(scanning = true))
        compose.setContent {
            SlouchcatTheme {
                SetupScreen(state, {}, { events += "connect" }, {}, {}, {}, {}, scanner = TestScanner(), onScan = { events += "scan" })
            }
        }
        compose.waitForIdle()
        compose.runOnUiThread { state = SetupUiState(address = "https://media.example.test", busy = true, fromScan = true) }
        val polite = SemanticsMatcher.expectValue(SemanticsProperties.LiveRegion, LiveRegionMode.Polite)
        compose.onNode(hasText(s(R.string.app_setup_connecting)) and polite).assertIsDisplayed().performClick()
        compose.onNodeWithText(s(R.string.app_setup_scan_action)).assertDoesNotExist()
        compose.onNodeWithText(s(R.string.app_setup_connect)).performScrollTo().assertIsNotEnabled()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        assertEquals(emptyList<String>(), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun checkingAScanPhone() = checkingAScan()

    @Test @Config(qualifiers = TABLET)
    fun checkingAScanTablet() = checkingAScan()

    @Test @Config(qualifiers = "w915dp-h412dp-land", fontScale = 2f)
    fun checkingAScanPhoneOnItsSideLargeFont() = checkingAScan()

    /** With the app's own camera the aiming text is there only while the picture runs. */
    @Test @Config(qualifiers = PHONE)
    fun theAimNeedsThePicture() {
        var picture by mutableStateOf(false)
        compose.setContent {
            SlouchcatTheme {
                SetupScreen(SetupUiState(scanning = true), {}, {}, {}, {}, {}, {}, scanner = remember(picture) { TestScanner(asksForCamera = true, picture = picture) })
            }
        }
        compose.onNodeWithText(s(R.string.app_setup_scan_aim)).assertDoesNotExist()
        compose.onNodeWithContentDescription(s(R.string.app_tv_scan_close)).assertIsDisplayed()
        compose.runOnUiThread { picture = true }
        compose.onNodeWithText(s(R.string.app_setup_scan_aim)).assertIsDisplayed()
    }

    private fun foundPage() {
        show(
            SetupUiState(
                address = "http://192.0.2.10:8096",
                found = ServerInfo("http://192.0.2.10:8096/".toHttpUrl(), "1.42.0", "1.42.0"),
            ),
        )
        compose.onNodeWithText(s(R.string.app_setup_found)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.app_setup_scan_action)).assertDoesNotExist()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNodeWithText(s(R.string.app_setup_notEncrypted)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(s(R.string.app_setup_next)).performScrollTo().assertHeightIsAtLeast(48.dp).performClick()
        compose.onNodeWithText(s(R.string.app_setup_otherAddress)).performScrollTo().assertHeightIsAtLeast(48.dp).performClick()
        assertEquals(listOf("next", "change"), events)
    }

    @Test
    @Config(qualifiers = PHONE, fontScale = 2f)
    fun emptyPagePhoneLargeFont() = emptyPage()

    @Test
    @Config(qualifiers = TABLET, fontScale = 2f)
    fun emptyPageTabletLargeFont() = emptyPage()

    @Test
    @Config(qualifiers = PHONE, fontScale = 2f)
    fun foundPhoneLargeFont() = foundPage()

    @Test
    @Config(qualifiers = TABLET, fontScale = 2f)
    fun foundTabletLargeFont() = foundPage()

    private fun busy() {
        show(SetupUiState(address = "https://media.example.test", busy = true))
        compose.onNodeWithText(s(R.string.app_setup_connecting)).assertIsDisplayed().performClick()
        compose.assertEveryControlLabelledAndTappable()
        assertEquals(emptyList<String>(), events)
    }

    @Test
    @Config(qualifiers = PHONE)
    fun busyPhone() = busy()

    @Test
    @Config(qualifiers = TABLET)
    fun busyTablet() = busy()

    @Test
    @Config(qualifiers = PHONE)
    fun foundPhone() = foundPage()

    @Test
    @Config(qualifiers = TABLET)
    fun foundTablet() = foundPage()

    private fun errors() {
        show(SetupUiState(address = "http://192.0.2.10", error = SetupError.TooOld("1.41.3", "1.42.0")))
        val text = s(R.string.app_setup_error_tooOld, "1.41.3", "1.42.0")
        compose.onNodeWithText(text).assertIsDisplayed()
        compose.onNode(hasSetTextAction() and hasText(s(R.string.app_setup_addressLabel)))
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Error, text))
    }

    @Test
    @Config(qualifiers = PHONE)
    fun errorPhone() = errors()

    @Test
    @Config(qualifiers = TABLET)
    fun errorTablet() = errors()

    private fun insecureWarning() {
        show(SetupUiState(address = "198.51.100.7", insecureAddress = "http://198.51.100.7"))
        compose.onNodeWithText(s(R.string.app_setup_insecure_title)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.app_setup_insecure_body)).assertIsDisplayed()
        compose.onNodeWithText("http://198.51.100.7", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.app_setup_insecure_cancel)).assertHeightIsAtLeast(48.dp).performClick()
        compose.onNodeWithText(s(R.string.app_setup_insecure_confirm)).assertHeightIsAtLeast(48.dp).performClick()
        assertEquals(listOf("dismiss", "confirm"), events)
    }

    @Test
    @Config(qualifiers = PHONE)
    fun insecureWarningPhone() = insecureWarning()

    @Test
    @Config(qualifiers = TABLET)
    fun insecureWarningTablet() = insecureWarning()
}

/**
 * Back on the first page leaves the app (rule 8: «Zurück führt hinaus»).
 *
 * Over stores in memory, like the other back tests: the stores of the app are process-wide (the
 * DataStores of `preferencesDataStore` stay with the data folder of the first test of the JVM, and
 * every Robolectric test starts the whole app on them). Twice, in CI run 45365030231 and in a
 * local run on 23 November 2026, the session stayed loading for the whole class here and the
 * first page never came; the cause is not found. Should it wait too long again, the test writes
 * the state of the session and the threads of the app to its log.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class SetupBackTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val graph = AppGraph(
        ApplicationProvider.getApplicationContext(),
        serverStore = FakeServers(null),
        tokenStore = FakeTokens(),
        accountStore = FakeAccounts(),
    )

    private fun backLeaves() {
        compose.setContent { SlouchcatTheme { SlouchcatNavHost(graph) } }
        try {
            compose.waitUntil(5_000) {
                compose.onAllNodesWithText(s(R.string.app_setup_title)).fetchSemanticsNodes().isNotEmpty()
            }
        } catch (e: ComposeTimeoutException) {
            report()
            throw e
        }
        compose.onNodeWithText(s(R.string.app_setup_title)).assertExists()
        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        compose.activityRule.scenario.onActivity { assertTrue(it.isFinishing) }
    }

    /** What the next failure needs: where the session stands and what the threads of the app are doing. */
    private fun report() {
        System.err.println("SetupBackTest: session ${graph.session.state.value::class.simpleName}")
        for ((thread, stack) in Thread.getAllStackTraces()) {
            if (thread == Thread.currentThread()) continue
            if (stack.none { it.className.startsWith("com.slouchcat") || it.className.startsWith("androidx.datastore") }) continue
            System.err.println("SetupBackTest: thread ${thread.name} ${thread.state}")
            stack.take(STACK_LINES).forEach { System.err.println("    at $it") }
        }
    }

    @Test
    @Config(qualifiers = PHONE)
    fun backLeavesPhone() = backLeaves()

    @Test
    @Config(qualifiers = TABLET)
    fun backLeavesTablet() = backLeaves()

    private companion object {
        const val STACK_LINES = 40
    }
}
