package com.slouchcat.app.mobile.player

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.browse.RecordingRoute
import com.slouchcat.app.mobile.item.DetailStartFeature
import com.slouchcat.app.mobile.livetv.LastLiveChannel
import com.slouchcat.app.mobile.livetv.LiveTvFeature
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.app.mobile.recordings.RecordingDetailKeys
import com.slouchcat.app.mobile.shell.AppLink
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTPS_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.player.DeviceFacts
import com.slouchcat.core.player.DisplayInfo
import com.slouchcat.core.player.MemoryDeviceSettingsStore
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeRecordingCalls
import com.slouchcat.core.player.testing.FakeServer
import com.slouchcat.core.player.testing.recordingPlayback
import com.slouchcat.core.session.StoredCredentials
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import kotlin.coroutines.EmptyCoroutineContext

/**
 * The playback of a recording (concept 32, 11 and 14.5; B5) through the real NavHost: «Abspielen»
 * of the details opens the player with its own engine and starts one playback of the recording; a
 * running one shows «Laufende Aufnahme» with «Zum aufgezeichneten Ende» and no speed choice; a
 * refusal of the server shows its own words (core review of 7a); Back ends the playback and returns
 * to the details. The library's player stays as it was: it gets no engine here.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingPlayerTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()
    private val recordings = FakeRecordings()
    private val calls = FakeRecordingCalls()
    private val engines = mutableListOf<FakeEngine>()
    private val libraryEngines = mutableListOf<FakeEngine>()

    private fun graph() = AppGraph(
        context,
        features = listOf(
            DetailStartFeature,
            LiveTvFeature(last = { LastLiveChannel.None }, background = EmptyCoroutineContext, recordings = { recordings }),
            PlayerFeature(
                engine = { _, _ -> FakeEngine { 0L }.also { libraryEngines += it } },
                server = { FakeServer() },
                settings = { MemoryDeviceSettingsStore() },
                facts = { _, type -> DeviceFacts(emptyList(), emptySet(), 2, DisplayInfo(2424, 1080), type, "Test phone") },
                background = EmptyCoroutineContext,
                recordingEngine = { _, _, _ -> FakeEngine { 0L }.also { engines += it } },
                recordingCalls = { calls },
                recordings = { recordings },
            ),
        ),
        serverStore = FakeServers(HTTPS_SERVER),
        tokenStore = FakeTokens(StoredCredentials("token", "device-1")),
        accountStore = FakeAccounts(EMAIL, PRIMARY),
    )

    private fun waitFor(matcher: SemanticsMatcher) {
        compose.waitForIdle()
        compose.onAllNodes(matcher).fetchSemanticsNodes().also { assertTrue("not shown: $matcher", it.isNotEmpty()) }
    }

    private fun exists(matcher: SemanticsMatcher) = compose.onAllNodes(matcher, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun back() = compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }

    private val closePlayer = hasContentDescription(context.getString(R.string.app_player_close)) and hasClickAction()

    private fun openDetails(state: LiveRecordingState = LiveRecordingState.LiveRecordingStateCompleted) {
        recordings.singles["rec-1"] = liveRecording(1, state)
        val graph = graph()
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("start page"))
        graph.links.request(AppLink("start", listOf(RecordingRoute("rec-1"))))
        waitFor(hasTestTag(RecordingDetailKeys.PLAY))
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.PLAY)).performClick()
        waitFor(closePlayer)
    }

    private fun playsAndBackReturns() {
        openDetails()
        assertEquals(listOf("rec-1"), calls.starts.map { it.first })
        assertEquals(1, engines.size)
        assertTrue("the library's engine stays out", libraryEngines.isEmpty())
        compose.assertEveryControlLabelledAndTappable()
        back()
        waitFor(hasTestTag(RecordingDetailKeys.INFO))
        compose.waitForIdle()
        assertTrue(engines.single().released)
        assertEquals(listOf("s-rec-1"), calls.ends)
    }

    @Test @Config(qualifiers = "w412dp-h915dp")
    fun playsAndBackReturnsPhone() = playsAndBackReturns()

    @Test @Config(qualifiers = "w412dp-h915dp", fontScale = 2f)
    fun playsAndBackReturnsPhoneLargeFont() = playsAndBackReturns()

    @Test @Config(qualifiers = "w1280dp-h800dp-land")
    fun playsAndBackReturnsTablet() = playsAndBackReturns()

    /** A running recording: «Laufende Aufnahme», «Zum aufgezeichneten Ende», no speed choice. */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun aRunningRecordingGrows() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", growing = true)) }
        openDetails(LiveRecordingState.LiveRecordingStateRecording)
        waitFor(hasText(context.getString(R.string.liveTv_recordings_player_running)))
        assertTrue(exists(hasTestTag(RecordingPlayerKeys.TO_END)))
        assertFalse(exists(hasText(context.getString(R.string.player_settings_speed))))
        compose.onNodeWithTag(RecordingPlayerKeys.TO_END).performClick()
        compose.waitForIdle()
        assertEquals(listOf("rec-1"), calls.starts.map { it.first })
    }

    /** A refused start shows the server's words, not «anderswo beendet» (core review of 7a). */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun aRefusalShowsItsWords() {
        calls.answer = { ApiResult.Failed(409, "recording_not_playable") }
        openDetails()
        waitFor(hasText(context.getString(R.string.errors_code_recording_not_playable)))
    }

    // Correction round of 7b (W-1 to W-2, H-1, H-3, H-4, H-18).

    private val retryButton = hasText(context.getString(R.string.app_state_retry)) and hasClickAction()

    private fun readings() = recordings.calls.count { it == "recording rec-1" }

    /** The details, then «Abspielen» with [beforePlay] set up for the player's own reading. */
    private fun openPlayer(state: LiveRecordingState, beforePlay: () -> Unit = {}) {
        recordings.singles["rec-1"] = liveRecording(1, state)
        val graph = graph()
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("start page"))
        graph.links.request(AppLink("start", listOf(RecordingRoute("rec-1"))))
        waitFor(hasTestTag(RecordingDetailKeys.PLAY))
        beforePlay()
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.PLAY)).performClick()
        waitFor(closePlayer)
    }

    /** W-1: the first reading of the player fails (no answer, 5xx): an error with «Erneut versuchen», not an endless spinner. */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun aFailedFirstReadingShowsAnErrorWithRetry() {
        openPlayer(LiveRecordingState.LiveRecordingStateCompleted) { recordings.nextFailures["recording"] = ApiResult.Offline }
        waitFor(hasText(context.getString(R.string.app_state_offline)))
        assertTrue("nothing started without the recording", calls.starts.isEmpty())
        recordings.nextFailures["recording"] = ApiResult.Failed(503, null)
        compose.onNode(retryButton).performClick()
        waitFor(hasText(context.getString(R.string.app_state_failed)))
        compose.onNode(retryButton).performClick()
        compose.waitForIdle()
        assertEquals(listOf("rec-1"), calls.starts.map { it.first })
        assertFalse(exists(hasText(context.getString(R.string.app_state_failed))))
    }

    /** W-2: a new reading that fails keeps «Laufende Aufnahme» (no speed choice while it grows), the readings go on. */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun aFailedNewReadingKeepsTheRunningRecording() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", growing = true)) }
        openPlayer(LiveRecordingState.LiveRecordingStateRecording)
        waitFor(hasText(context.getString(R.string.liveTv_recordings_player_running)))
        val before = readings()
        recordings.nextFailures["recording"] = ApiResult.Failed(503, null)
        compose.mainClock.advanceTimeBy(31_000)
        compose.waitForIdle()
        assertEquals(before + 1, readings())
        assertTrue(exists(hasText(context.getString(R.string.liveTv_recordings_player_running))))
        assertFalse(exists(hasText(context.getString(R.string.player_settings_speed))))
        compose.mainClock.advanceTimeBy(31_000)
        compose.waitForIdle()
        assertEquals("the readings go on", before + 2, readings())
    }

    /** H-1: in the background the page does not read the recording; back in front it does again. */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun theReadingsWaitInTheBackground() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", growing = true)) }
        openPlayer(LiveRecordingState.LiveRecordingStateRecording)
        waitFor(hasText(context.getString(R.string.liveTv_recordings_player_running)))
        val before = readings()
        compose.activityRule.scenario.moveToState(androidx.lifecycle.Lifecycle.State.CREATED)
        compose.mainClock.advanceTimeBy(95_000)
        compose.waitForIdle()
        assertEquals("no reading in the background", before, readings())
        compose.activityRule.scenario.moveToState(androidx.lifecycle.Lifecycle.State.RESUMED)
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(31_000)
        compose.waitForIdle()
        assertEquals(before + 1, readings())
    }

    /** H-4: the recording is gone (404) while it plays: the picture says so and the sound stops. */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun aRecordingGoneWhilePlayingPauses() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", growing = true)) }
        openPlayer(LiveRecordingState.LiveRecordingStateRecording)
        engines.single().ready()
        compose.waitForIdle()
        assertTrue(engines.single().wantsPlay)
        recordings.singles.remove("rec-1")
        compose.mainClock.advanceTimeBy(31_000)
        compose.waitForIdle()
        waitFor(hasText(context.getString(R.string.liveTv_recordings_detail_notFound)))
        assertFalse("paused", engines.single().wantsPlay)
    }

    /** H-3: «Zum aufgezeichneten Ende» not within 30 s of the recorded end (web `TO_END_GAP_MS`). */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun toTheEndIsNotOfferedNearTheEnd() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", availableMs = 20_000, growing = true)) }
        openPlayer(LiveRecordingState.LiveRecordingStateRecording)
        engines.single().duration = 20_000
        waitFor(hasText(context.getString(R.string.liveTv_recordings_player_running)))
        assertFalse(exists(hasTestTag(RecordingPlayerKeys.TO_END)))
    }

    /** H-18: after the end «Abspielen» starts a new playback of the recording (core review of 7a). */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun afterTheEndPlayStartsANewPlayback() {
        openPlayer(LiveRecordingState.LiveRecordingStateCompleted)
        engines.single().ready()
        engines.single().emit(com.slouchcat.core.player.EngineEvent.Ended)
        compose.waitForIdle()
        compose.onNode(hasContentDescription(context.getString(R.string.player_play)) and hasClickAction()).performClick()
        compose.waitForIdle()
        assertEquals(listOf("rec-1", "rec-1"), calls.starts.map { it.first })
    }

    /** H-18: the server ended the session while it pauses (404 on the pause's report): the picture says so without playing first. */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun anEndedSessionShowsInThePause() {
        openPlayer(LiveRecordingState.LiveRecordingStateCompleted)
        engines.single().ready()
        compose.waitForIdle()
        calls.reportAnswer = ApiResult.NotFound
        compose.onNode(hasContentDescription(context.getString(R.string.player_pause)) and hasClickAction()).performClick()
        compose.waitForIdle()
        waitFor(hasText(context.getString(R.string.player_ended_title)))
    }

    /** H8 of the design review of 7b: while it runs, «aufgezeichnet bis … · geplant bis …» and its length so far, not «−0:00». */
    @Test @Config(qualifiers = "w412dp-h915dp")
    fun aRunningRecordingSaysHowFarItIsRecorded() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", availableMs = 600_000, growing = true)) }
        openPlayer(LiveRecordingState.LiveRecordingStateRecording)
        engines.single().duration = 600_000
        waitFor(hasTestTag(RecordingPlayerKeys.RECORDED_UNTIL))
        val end = compose.onNodeWithTag(RecordingPlayerKeys.END_TIME, useUnmergedTree = true).fetchSemanticsNode()
            .config[androidx.compose.ui.semantics.SemanticsProperties.Text].joinToString { it.text }
        assertFalse(end, end.startsWith("\u2212"))
    }
}

/** N-5 of the review of 7b: the jump to the recorded end keeps the web's distance to the growing edge. */
class RecordingToEndTest {
    @Test
    fun theJumpKeepsAwayFromTheGrowingEdge() {
        assertEquals(590_000L, toEndMs(running = true, positionMs = 0, durationMs = 600_000, availableMs = 500_000))
        assertEquals(595_000L, toEndMs(running = true, positionMs = 0, durationMs = 600_000, availableMs = 595_000))
        assertEquals(null, toEndMs(running = true, positionMs = 570_000, durationMs = 600_000, availableMs = null))
        assertEquals(null, toEndMs(running = false, positionMs = 0, durationMs = 600_000, availableMs = 600_000))
    }
}
