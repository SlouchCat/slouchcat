package com.slouchcat.app.mobile.live

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.api.generated.models.LiveSessionActions
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeLibraries
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.FakeLiveRecordings
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTPS_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.testing.FakeRecordingServer
import com.slouchcat.core.session.StoredCredentials
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit

/**
 * The recordings in the real shell of the phone app (concept 28 stage 5, `14` 0 Grundsatz 1, 3.8
 * to 3.11, 4.10; rule 8, AK-L-296): the tab «Aufnahmen» only with the right; LS-08 → LS-09 →
 * LS-10 plays the recording on a session of kind `recording` and Back ends it, then leads out of
 * the area and the app; «Geplant» (LS-11) with «Ändern» (LD-01) and «Neue Aufnahme» (LD-03); the ●
 * of the live player opens LD-04 and starts a recording. The server and the players are fakes.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRecordingFlowTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()
    private val live = FakeLive()
    private val server = FakeLiveServer().apply {
        createAnswer = { channel -> ApiResult.Ok(FakeLiveServer.session("s-1", 1, channel).copy(actions = LiveSessionActions(record = true))) }
    }
    private val recordingServer = FakeRecordingServer()
    private val engines = mutableListOf<FakeEngine>()
    private var right = true
    private val now = System.currentTimeMillis()
    private val recordings = FakeLiveRecordings(
        rows = mutableListOf(
            testRecording("r1", start = now - 2 * DAY, title = "Testfilm"),
            testRecording("a1", LiveRecordingState.SCHEDULED, start = now + DAY, title = "Testplan"),
        ),
        now = now,
    )

    private val feature = LiveTvFeature(
        repository = { live },
        server = { server },
        engine = { _, _ -> FakeEngine { 0 }.also { engines += it } },
        rights = { { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = true, recordings = right, profileRecordings = right))) } },
        capabilities = { _, _ -> { null } },
        recordings = { recordings },
        recordingServer = { recordingServer },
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

    private fun until(done: () -> Boolean) {
        repeat(50) {
            if (done()) return
            ShadowLooper.idleMainLooper(100, TimeUnit.MILLISECONDS)
            compose.waitForIdle()
        }
        assertTrue("did not happen: ${recordings.calls} ${recordingServer.calls} ${server.calls}", done())
    }

    private fun back() = compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }

    private val tab get() = hasText(s(R.string.live_tabs_recordings)) and hasClickAction()

    private fun openLiveTv() {
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("home page"))
        val entry = hasText(s(R.string.live_nav_title)) and hasClickAction()
        val menu = hasContentDescription(s(R.string.app_shell_menuOpen)) and hasClickAction()
        compose.waitUntil(10_000) { compose.onAllNodes(menu).fetchSemanticsNodes().isNotEmpty() || compose.onAllNodes(entry).fetchSemanticsNodes().isNotEmpty() }
        if (compose.onAllNodes(entry).fetchSemanticsNodes().none { it.boundsInRoot.right > 0f }) compose.onAllNodes(menu).onFirst().performClick()
        waitFor(entry)
        compose.onAllNodes(entry).onFirst().performClick()
        waitFor(hasText(s(R.string.live_home_title)) and isHeading())
    }

    /** The start page, the tab «Aufnahmen»: LS-08. */
    private fun openRecordings() {
        openLiveTv()
        waitFor(tab)
        compose.onNode(tab).performClick()
        waitFor(hasText(s(R.string.live_recordings_title)) and isHeading())
        waitFor(hasTestTag(LiveRecordingKeys.row("r1")))
    }

    private fun playAndBackOut() {
        openRecordings()
        compose.reach(hasText("Testfilm", substring = true) and hasClickAction()).performClick()
        waitFor(hasTestTag(LiveRecordingDetailKeys.PLAY))
        compose.reach(hasTestTag(LiveRecordingDetailKeys.PLAY)).performClick()
        until { engines.lastOrNull()?.loads?.isNotEmpty() == true }
        assertTrue(recordingServer.calls.toString(), recordingServer.calls.first().startsWith("create:r1"))
        // Back ends the session of the recording and goes back to the detail, then the list, the start page, the app.
        back()
        waitFor(hasTestTag(LiveRecordingDetailKeys.PLAY))
        until { recordingServer.calls.any { it.startsWith("end:") } }
        back()
        waitFor(hasText(s(R.string.live_recordings_title)) and isHeading())
        back()
        waitFor(hasText("home page"))
        back()
        compose.waitForIdle()
        assertTrue(compose.activity.isFinishing)
    }

    @Test @Config(qualifiers = PHONE)
    fun fromTheTabToThePlayerAndBackOutPhone() = playAndBackOut()

    @Test @Config(qualifiers = TABLET)
    fun fromTheTabToThePlayerAndBackOutTablet() = playAndBackOut()

    @Test @Config(qualifiers = PHONE)
    fun withoutTheRightThereIsNoTab() {
        right = false
        openLiveTv()
        compose.waitForIdle()
        assertTrue(compose.onAllNodes(tab).fetchSemanticsNodes().isEmpty())
    }

    private fun scheduledAndPlans() {
        openRecordings()
        // «Neue Aufnahme» (LD-03): the manual dialog, cancelled.
        compose.reach(hasTestTag(LiveRecordingsKeys.NEW)).performClick()
        waitFor(hasText(s(R.string.live_recordings_manual_intro)))
        compose.onNodeWithTagSafe(LiveRecordingSheetKeys.CANCEL).performClick()
        // «Geplant» (LS-11): «Ändern» of the appointment is LD-01 to change it; saving updates it.
        compose.reach(hasTestTag(LiveRecordingsKeys.SCHEDULED)).performClick()
        waitFor(hasTestTag(LiveScheduledKeys.change("a1")))
        compose.reach(hasTestTag(LiveScheduledKeys.change("a1"))).performClick()
        waitFor(hasText(s(R.string.live_recordings_plan_changeTitle)) and isHeading())
        compose.reach(hasTestTag(LiveRecordingSheetKeys.FOLD_POST)).performClick()
        compose.reach(hasTestTag(LiveRecordingSheetKeys.post(15))).performClick()
        compose.onNodeWithTagSafe(LiveRecordingSheetKeys.SUBMIT).performClick()
        until { recordings.updates.isNotEmpty() }
        assertEquals(15, recordings.updates.single().second.postMinutes)
        back()
        waitFor(hasText(s(R.string.live_recordings_title)) and isHeading())
    }

    @Test @Config(qualifiers = PHONE)
    fun scheduledAndThePlansPhone() = scheduledAndPlans()

    @Test @Config(qualifiers = TABLET)
    fun scheduledAndThePlansTablet() = scheduledAndPlans()

    @Test @Config(qualifiers = PHONE)
    fun theRecordButtonOfThePlayerStartsARecording() {
        openLiveTv()
        compose.onNode(hasText(s(R.string.live_home_allChannels)) and hasClickAction()).performClick()
        waitFor(hasContentDescription(watch(live.channels[1]), substring = true) and hasClickAction())
        compose.onNode(hasContentDescription(watch(live.channels[1]), substring = true) and hasClickAction()).performClick()
        until { engines.singleOrNull()?.loads?.isNotEmpty() == true }
        waitFor(hasTestTag(LiveRecordingSheetKeys.RECORD_BUTTON))
        compose.reach(hasTestTag(LiveRecordingSheetKeys.RECORD_BUTTON)).performClick()
        waitFor(hasText(s(R.string.live_rec_instant_title)) and isHeading())
        compose.onNodeWithTagSafe(LiveRecordingSheetKeys.SUBMIT).performClick()
        until { recordings.creates.isNotEmpty() }
        assertEquals(2L, recordings.creates.single().channelId)
        // The ● now says «Nimmt auf».
        waitFor(hasContentDescription(s(R.string.live_rec_runningLabel, "0:00"), substring = true) or hasText(s(R.string.live_rec_recording), substring = true))
    }

    private fun androidx.compose.ui.test.junit4.ComposeTestRule.onNodeWithTagSafe(tag: String) =
        onAllNodes(hasTestTag(tag)).let { waitFor(hasTestTag(tag)); onNode(hasTestTag(tag)) }

    private companion object {
        const val DAY = 24 * 60 * 60_000L
    }
}
