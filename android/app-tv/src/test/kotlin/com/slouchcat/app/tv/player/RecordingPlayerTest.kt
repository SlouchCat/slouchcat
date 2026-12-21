package com.slouchcat.app.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.livetv.LastLiveChannel
import com.slouchcat.app.tv.livetv.LiveChannels
import com.slouchcat.app.tv.livetv.LiveTvFeature
import com.slouchcat.app.tv.recordings.RecordingDetailKeys
import com.slouchcat.app.tv.recordings.RecordingMenuKeys
import com.slouchcat.app.tv.recordings.RecordingTileKeys
import com.slouchcat.app.tv.recordings.RecordingsPageKeys
import com.slouchcat.app.tv.testing.EMULATOR_TV
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.app.tv.testing.label
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.MemoryDeviceSettingsStore
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.player.testing.FakeRecordingCalls
import com.slouchcat.core.player.testing.FakeServer
import com.slouchcat.core.player.testing.recordingPlayback
import com.slouchcat.core.strings.R
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext
import kotlinx.coroutines.flow.emptyFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * The playback of a TV recording on the TV (concept 32, package 7 step C6; the phone's
 * `RecordingPlayerTest`): «Abspielen» on the details starts one playback with the recording's own
 * engine, the library's engine stays out; Back hides the controls, then leaves and ends the session;
 * OK on a running tile plays it with «Laufende Aufnahme», «aufgezeichnet bis» and «Zum
 * aufgezeichneten Ende»; a first reading that fails shows «Erneut versuchen», not a spinner.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class RecordingPlayerTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val calls = FakeRecordingCalls()
    private val engines = mutableListOf<FakeEngine>()
    private val libraryEngines = mutableListOf<FakeEngine>()

    private val live = LiveTvFeature(
        player = { _, _ -> FakeLiveTvPlayer() },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(emptyList(), emptyList())) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
    )

    private val player = PlayerFeature(
        engine = { _, _ -> FakeEngine { 0L }.also { libraryEngines += it } },
        server = { FakeServer() },
        deviceSettings = { MemoryDeviceSettingsStore() },
        facts = { _, _ -> EMULATOR_TV },
        outputs = { emptyFlow() },
        background = EmptyCoroutineContext,
        recordingEngine = { _, _, _ -> FakeEngine { 0L }.also { engines += it } },
        recordingCalls = { calls },
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun focused(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().any { it.config.getOrElse(SemanticsProperties.Focused) { false } }

    private fun open(recordings: FakeRecordings) {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live + player
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.app_radio_title))
        idle(FRAME)
        pages.openRail(s(R.string.nav_liveTvRecordings))
        idle(FRAME)
        compose.onNode(hasTestTag(RecordingsPageKeys.PAGE)).assertExists()
    }

    private fun with(view: LiveRecordingView, recording: LiveRecording) = FakeRecordings(views = mutableMapOf(view to mutableListOf(recording))).apply { singles[recording.id] = recording }

    private fun focusCard(id: String) {
        compose.onNode(hasTestTag(RecordingTileKeys.fallback(id))).requestFocus()
        remote.settle()
    }

    @Test
    fun theDetailsPlayWithTheRecordingsOwnEngineAndBackEndsTheSession() {
        open(with(LiveRecordingView.LiveRecordingViewLibrary, liveRecording(4)))
        focusCard("rec-4")
        remote.ok()
        idle(FRAME)
        // With the player «Abspielen» comes first on the details.
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.PLAY))
        remote.ok()
        idle(FRAME)
        assertEquals(listOf("rec-4"), calls.starts.map { it.first })
        assertEquals(1, engines.size)
        assertTrue("the library's engine stays out", libraryEngines.isEmpty())
        assertTrue(!exists(PlayerKeys.RECORDING_RUNNING))
        val inPlayer = hasAnyAncestor(hasTestTag(PlayerKeys.CONTROLS_SHOWN))
        compose.onAllNodes(hasClickAction() and inPlayer).fetchSemanticsNodes().forEach { assertTrue("unlabelled control", label(it).isNotBlank()) }
        // Back hides the controls, then leaves; the session ends, the engine goes.
        remote.back()
        idle(FRAME)
        remote.back()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
        assertTrue(engines.single().released)
        assertEquals(listOf("s-rec-4"), calls.ends)
    }

    @Test
    fun okOnARunningTilePlaysItGrowing() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", growing = true)) }
        open(with(LiveRecordingView.LiveRecordingViewRunning, liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)))
        focusCard("rec-1")
        remote.ok()
        idle(FRAME)
        assertEquals(listOf("rec-1"), calls.starts.map { it.first })
        assertTrue(exists(PlayerKeys.RECORDING_RUNNING))
        assertTrue(exists(PlayerKeys.RECORDED_UNTIL))
        assertTrue(exists(PlayerKeys.TO_END))
        pages.waitFor(s(R.string.liveTv_recordings_player_running))
        assertTrue(libraryEngines.isEmpty())
    }

    @Test
    fun theMenuOfARunningOnePlaysFromItsStart() {
        open(with(LiveRecordingView.LiveRecordingViewRunning, liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)))
        focusCard("rec-1")
        remote.press(androidx.compose.ui.input.key.Key.Menu)
        idle(FRAME)
        assertTrue(remote.focusedLabel(), focused(RecordingMenuKeys.PLAY))
        remote.assertFocused(s(R.string.liveTv_recordings_play_fromStart))
        remote.ok()
        idle(FRAME)
        assertEquals(listOf("rec-1"), calls.starts.map { it.first })
    }

    @Test
    fun aFirstReadingThatFailsOffersRetryNotASpinner() {
        val recordings = with(LiveRecordingView.LiveRecordingViewRunning, liveRecording(1, LiveRecordingState.LiveRecordingStateRecording))
        open(recordings)
        recordings.nextFailures["recording"] = ApiResult.Offline
        focusCard("rec-1")
        remote.ok()
        idle(FRAME)
        assertTrue(exists(PlayerKeys.PROBLEM))
        assertTrue(remote.focusedLabel(), focused(PlayerKeys.RETRY))
        assertTrue(calls.starts.isEmpty())
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(PlayerKeys.PROBLEM))
        assertEquals(listOf("rec-1"), calls.starts.map { it.first })
    }

    /** W-1 of the review of C4 to C6: the radio ends when a recording plays, its media keys go to the recording only. */
    @Test
    fun aRecordingEndsTheRadioAndPlayPauseActsOnTheRecordingOnly() {
        open(with(LiveRecordingView.LiveRecordingViewLibrary, liveRecording(4)))
        pages.openRail(s(R.string.app_radio_title))
        pages.waitFor("Radio 2")
        remote.ok()
        audio.engine.ready()
        idle(FRAME)
        val radioEngine = audio.engine
        assertTrue(audio.radio.calls.none { it.startsWith("end:") })
        pages.openRail(s(R.string.nav_liveTvRecordings))
        idle(FRAME)
        focusCard("rec-4")
        remote.ok()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertEquals(listOf("rec-4"), calls.starts.map { it.first })
        assertTrue(audio.radio.calls.toString(), audio.radio.calls.any { it.startsWith("end:") })
        val recording = engines.single()
        recording.ready()
        idle(FRAME)
        val playing = recording.wantsPlay
        val radioWants = radioEngine.wantsPlay
        // The media key as the system hands it over (TvNavHostTest).
        compose.runOnUiThread {
            pages.graph.remoteKeys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE))
            pages.graph.remoteKeys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_UP, android.view.KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE))
        }
        idle(FRAME)
        assertTrue("Play/Pause acts on the recording", recording.wantsPlay != playing)
        assertEquals("the key leaves the radio alone", radioWants, radioEngine.wantsPlay)
    }

    private companion object {
        const val FRAME = 100L
    }
}
