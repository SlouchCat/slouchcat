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
import com.slouchcat.app.tv.testing.assertOneSign
import com.slouchcat.app.tv.testing.label
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.HomePage
import com.slouchcat.core.api.generated.models.HomeRowKey
import com.slouchcat.core.api.generated.models.ItemKind
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeDetails
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.film
import com.slouchcat.core.browse.testing.homeRow
import com.slouchcat.core.browse.testing.itemRef
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.posters
import com.slouchcat.core.browse.testing.progress
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.ulid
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

    /** H-4 of the design review of 7c: «● Laufende Aufnahme» has one sign (the dot), not a dot and the sign of recording. */
    @Test
    fun theMarkOfARunningRecordingHasOneSign() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", growing = true)) }
        open(with(LiveRecordingView.LiveRecordingViewRunning, liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)))
        focusCard("rec-1")
        remote.ok()
        idle(FRAME)
        assertOneSign(compose, PlayerKeys.RECORDING_RUNNING, s(R.string.liveTv_recordings_player_running))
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

    /**
     * N-2 of the code review of 7c: an audiobook plays, a recording opens: the book pauses (its
     * session ends, «Läuft gerade» keeps it) and Play/Pause acts on the recording only.
     */
    @Test
    fun aRecordingPausesTheAudiobookAndPlayPauseActsOnTheRecordingOnly() {
        val book = itemRef(40, title = "The Quiet Harbour", kind = ItemKind.AUDIOBOOK, progress = progress(10, minutes = 40), images = posters(ulid(40)))
        val home = FakeHome(
            ApiResult.Ok(
                HomePage(
                    rows = listOf(
                        homeRow(HomeRowKey.SPOTLIGHT, listOf(itemRef(1, title = "Night Train", images = posters(ulid(1))))),
                        homeRow(HomeRowKey.CONTINUE, listOf(book)),
                    ),
                    heroRow = HomeRowKey.SPOTLIGHT,
                ),
            ),
        )
        val recordings = with(LiveRecordingView.LiveRecordingViewLibrary, liveRecording(4))
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live + player
        pages.show({ it.copy(home = home, detail = FakeDetails(film(1, title = "Night Train")), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor("Night Train")
        remote.down()
        remote.assertFocused(book.title)
        remote.ok()
        pages.waitFor(s(R.string.player_seek))
        audio.engine.ready()
        idle(FRAME)
        val bookEngine = audio.engine
        assertTrue("the book plays", bookEngine.wantsPlay)
        // Back to the start page: the book plays on there.
        remote.back()
        pages.waitFor("Night Train")
        idle(FRAME)
        assertTrue("the book plays on", bookEngine.wantsPlay)
        pages.openRail(s(R.string.nav_liveTvRecordings))
        idle(FRAME)
        focusCard("rec-4")
        remote.ok()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertEquals(listOf("rec-4"), calls.starts.map { it.first })
        // The book waits under the video (TvAudio.videoStarts): its session ended, its player stopped.
        assertEquals("the book's session ended", 1, audio.titles.stops.size)
        assertTrue("the book's player stopped", bookEngine.stops > 0)
        val bookStarts = audio.titles.starts.size
        val bookLoads = bookEngine.loads.size
        val recording = engines.single()
        recording.ready()
        idle(FRAME)
        val playing = recording.wantsPlay
        media(android.view.KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE)
        idle(FRAME)
        assertTrue("Play/Pause acts on the recording", recording.wantsPlay != playing)
        assertEquals("the book does not start again", bookStarts, audio.titles.starts.size)
        assertEquals("the book's player loads nothing", bookLoads, bookEngine.loads.size)
    }

    /** The app goes to the background (ON_STOP) while a recording plays: the session ends and the engine stops; back in front it starts again where it stood. */
    @Test
    fun theBackgroundEndsTheSessionAndTheFrontStartsAgain() {
        playFinished(with(LiveRecordingView.LiveRecordingViewLibrary, liveRecording(4)))
        val engine = engines.single()
        assertTrue(engine.wantsPlay)
        compose.activityRule.scenario.moveToState(androidx.lifecycle.Lifecycle.State.CREATED)
        idle(FRAME)
        assertEquals(listOf("s-rec-4"), calls.ends)
        assertTrue("the engine stopped", engine.stops > 0)
        assertTrue("not released: the page is still there", !engine.released)
        compose.activityRule.scenario.moveToState(androidx.lifecycle.Lifecycle.State.RESUMED)
        idle(FRAME)
        assertEquals(listOf("rec-4", "rec-4"), calls.starts.map { it.first })
    }

    private fun media(keyCode: Int) = compose.runOnUiThread {
        pages.graph.remoteKeys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, keyCode))
        pages.graph.remoteKeys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_UP, keyCode))
    }

    private fun readings(recordings: FakeRecordings, id: String) = recordings.calls.count { it == "recording $id" }

    /** From the card of a finished recording to its details and «Abspielen». */
    private fun playFinished(recordings: FakeRecordings) {
        open(recordings)
        focusCard("rec-4")
        remote.ok()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        engines.single().ready()
        idle(FRAME)
    }

    /** Step C6: the recording is gone (404 of a new reading) while it plays: it pauses and says «nicht da». */
    @Test
    fun aRecordingGoneWhilePlayingPausesAndSaysSo() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", growing = true)) }
        val recordings = with(LiveRecordingView.LiveRecordingViewRunning, liveRecording(1, LiveRecordingState.LiveRecordingStateRecording))
        open(recordings)
        focusCard("rec-1")
        remote.ok()
        idle(FRAME)
        engines.single().ready()
        idle(FRAME)
        assertTrue(engines.single().wantsPlay)
        recordings.singles.remove("rec-1")
        idle(RUNNING_REFRESH)
        pages.waitFor(s(R.string.liveTv_recordings_detail_notFound))
        assertTrue(exists(PlayerKeys.PROBLEM))
        assertTrue("paused", !engines.single().wantsPlay)
    }

    /** H-8: a running recording is read again every 30 s only while the page is in front. */
    @Test
    fun theReadingsWaitInTheBackground() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", growing = true)) }
        val recordings = with(LiveRecordingView.LiveRecordingViewRunning, liveRecording(1, LiveRecordingState.LiveRecordingStateRecording))
        open(recordings)
        focusCard("rec-1")
        remote.ok()
        idle(FRAME)
        idle(RUNNING_REFRESH)
        val before = readings(recordings, "rec-1")
        compose.activityRule.scenario.moveToState(androidx.lifecycle.Lifecycle.State.CREATED)
        idle(3 * RUNNING_REFRESH)
        assertEquals("no reading in the background", before, readings(recordings, "rec-1"))
        compose.activityRule.scenario.moveToState(androidx.lifecycle.Lifecycle.State.RESUMED)
        idle(RUNNING_REFRESH)
        assertTrue(recordings.calls.toString(), readings(recordings, "rec-1") > before)
    }

    /** H-8: after the end Play/Pause starts a new playback (`retry()`), not `play()` of the old one. */
    @Test
    fun afterTheEndPlayPauseStartsANewPlayback() {
        playFinished(with(LiveRecordingView.LiveRecordingViewLibrary, liveRecording(4)))
        engines.single().emit(com.slouchcat.core.player.EngineEvent.Ended)
        idle(FRAME)
        media(android.view.KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE)
        idle(FRAME)
        assertEquals(listOf("rec-4", "rec-4"), calls.starts.map { it.first })
    }

    /** H-8, H-2: the session ended while it pauses: the picture says so; behind it only Stop acts. */
    @Test
    fun anEndedSessionShowsInThePauseAndOnlyStopActsBehindIt() {
        playFinished(with(LiveRecordingView.LiveRecordingViewLibrary, liveRecording(4)))
        calls.reportAnswer = ApiResult.NotFound
        media(android.view.KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE)
        idle(FRAME)
        pages.waitFor(s(R.string.player_ended_title))
        assertTrue(!engines.single().wantsPlay)
        media(android.view.KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE)
        media(android.view.KeyEvent.KEYCODE_MEDIA_PLAY)
        idle(FRAME)
        assertTrue("the media keys do nothing behind the picture", !engines.single().wantsPlay)
        assertEquals(1, calls.starts.size)
        assertTrue(exists(PlayerKeys.PROBLEM))
        media(android.view.KeyEvent.KEYCODE_MEDIA_STOP)
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
    }

    /** H-8: a profile change or a sign-out ends the playback at the server. */
    @Test
    fun aProfileChangeEndsThePlayback() {
        playFinished(with(LiveRecordingView.LiveRecordingViewLibrary, liveRecording(4)))
        assertTrue(calls.ends.isEmpty())
        kotlinx.coroutines.runBlocking { pages.graph.hooks.clean() }
        idle(FRAME)
        assertEquals(listOf("s-rec-4"), calls.ends)
    }

    /** H-3: «Zum aufgezeichneten Ende» goes once the jump lands; the focus goes to the bar, not off the screen. */
    @Test
    fun afterTheJumpToTheEndTheBarHasTheFocus() {
        calls.answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", availableMs = 600_000, growing = true)) }
        open(with(LiveRecordingView.LiveRecordingViewRunning, liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)))
        focusCard("rec-1")
        remote.ok()
        idle(FRAME)
        engines.single().duration = 600_000
        engines.single().ready()
        idle(FRAME)
        compose.onNode(hasTestTag(PlayerKeys.TO_END)).requestFocus()
        remote.settle()
        assertTrue(focused(PlayerKeys.TO_END))
        remote.ok()
        idle(FRAME)
        assertTrue(engines.single().seeks.toString(), engines.single().seeks.isNotEmpty())
        assertTrue(!exists(PlayerKeys.TO_END))
        // The bar (focus key `PlayerKeys.BAR`) is named «Wiedergabeposition».
        remote.assertFocused(s(R.string.player_seek))
    }

    private companion object {
        const val FRAME = 100L

        /** A little more than the 30 s between two readings of a running recording. */
        const val RUNNING_REFRESH = 31_000L
    }
}
