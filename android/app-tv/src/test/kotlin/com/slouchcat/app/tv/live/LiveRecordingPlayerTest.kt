package com.slouchcat.app.tv.live

import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.ui.TvRemoteKeys
import com.slouchcat.core.api.generated.models.LiveRecordingAllOfOwnedByOtherProfile
import com.slouchcat.core.api.generated.models.LiveRecordingBriefProgress
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.live.LiveRecordButton
import com.slouchcat.core.browse.live.LiveRecordingPlay
import com.slouchcat.core.browse.testing.FakeLiveRecordings
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.doneActions
import com.slouchcat.core.browse.testing.runningActions
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.player.RecordingController
import com.slouchcat.core.player.RecordingError
import com.slouchcat.core.player.RecordingPosition
import com.slouchcat.core.player.RecordingState
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeRecordingServer
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit

/**
 * LS-10 «Aufnahme-Player» and the ● of LS-07 on the TV (concept 28 stage 5, `14` 3.10, 4.10, 4.13;
 * rule 8, AK-L-297 automatic part, TV parts of AK-L-192 and AK-L-195): the keys of the remote in
 * the recording (OK, ←/→, 0–9, Back), the question «Weiter ab …», the error pictures; the ● only with
 * the right, RECORD and its menu while it records.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveRecordingPlayerTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)
    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    private val now = System.currentTimeMillis()
    private val minute = 60_000L
    private val recording = testRecording(
        "r-1",
        start = now - 200 * minute,
        minutes = 90,
        title = "Testsendung Alpha",
        gaps = listOf(LiveRecordingGap(from = now - 180 * minute, reason = LiveRecordingGap.Reason.SOURCE_UNREACHABLE, to = now - 177 * minute)),
    )

    private class Events : RecordingPlayerEvents {
        val calls = mutableListOf<String>()
        var at = RecordingPosition(positionMs = 600_000, durationMs = 6_000_000, dateMs = null)
        override fun onTogglePause() { calls += "pause" }
        override fun onSeekTo(positionMs: Long) { calls += "seek:$positionMs" }
        override fun onSeekBy(seconds: Int) { calls += "by:$seconds" }
        override fun onToEdge() { calls += "edge" }
        override fun onAudio(index: Int) { calls += "audio:$index" }
        override fun onText(index: Int?) { calls += "text:$index" }
        override fun onAnswer(from: String) { calls += "answer:$from" }
        override fun onRetry() { calls += "retry" }
        override fun onBack() { calls += "back" }
        override fun position() = at
    }

    @Test
    fun okShowsTheBarDigitsJumpInPerCentAndBackLeavesLast() {
        val events = Events()
        val state = RecordingState(recording = recording, picture = true, playing = true, wantsToPlay = true)
        remote.show { LiveRecordingPlayerScreen(state, RecordingPlayerUi(recording), events, autoHide = false) }
        compose.onNodeWithTag(RecordingPlayerKeys.BAR).assertDoesNotExist()
        assertTrue(backLeaves())
        // 5 jumps to 50 % (the length is known).
        remote.press(Key.Five)
        assertEquals("seek:3000000", events.calls.last())
        compose.onNodeWithTag(RecordingPlayerKeys.BAR).assertIsDisplayed()
        // On the line ←/→ spool; OK on the line pauses.
        remote.assertFocused(s(R.string.live_rec_player_whole))
        remote.ok()
        assertEquals("pause", events.calls.last())
        // ↓ to the buttons: pause, −10 s, +10 s.
        remote.down()
        remote.left(3)
        remote.assertFocused(s(R.string.player_pause))
        remote.right()
        remote.ok()
        remote.right()
        remote.ok()
        assertEquals(listOf("by:-10", "by:10"), events.calls.takeLast(2))
        // The gap is counted beside the time.
        compose.onNodeWithText(context.resources.getQuantityString(R.plurals.live_rec_player_gaps, 1, 1)).assertIsDisplayed()
        assertFalse(backLeaves())
        remote.back()
        compose.onNodeWithTag(RecordingPlayerKeys.BAR).assertDoesNotExist()
        assertTrue(backLeaves())
    }

    @Test
    fun withoutTheBarTheArrowsSpoolAndOkPauses() {
        val events = Events()
        val state = RecordingState(recording = recording, picture = true, playing = true, wantsToPlay = true)
        remote.show { LiveRecordingPlayerScreen(state, RecordingPlayerUi(recording), events, autoHide = false) }
        remote.right()
        remote.right()
        // The spool commits once the presses stop (Scrub).
        compose.mainClock.advanceTimeBy(com.slouchcat.app.tv.player.Scrub.COMMIT_MS + 100)
        remote.settle()
        assertTrue(events.calls.any { it.startsWith("seek:") && it.removePrefix("seek:").toLong() > 600_000 })
        remote.back()
        remote.ok()
        assertEquals("pause", events.calls.last())
    }

    @Test
    fun aRunningRecordingGoesToItsNewestPicture() {
        val events = Events()
        val running = testRecording("r-2", state = LiveRecordingState.RECORDING, start = now - 20 * minute, title = "Testsendung Läuft")
        remote.show { LiveRecordingPlayerScreen(RecordingState(recording = running, picture = true, growing = true, wantsToPlay = false), RecordingPlayerUi(running), events, autoHide = false) }
        // Paused: the title with «● Aufnahme läuft» shows.
        compose.onNodeWithText(s(R.string.live_rec_player_running)).assertIsDisplayed()
        remote.ok()
        remote.down()
        remote.right(3)
        remote.assertFocused(s(R.string.live_rec_player_toEdge))
        remote.ok()
        assertEquals("edge", events.calls.last())
        remote.assertEveryControlReachable()
    }

    @Test
    fun theOwnPlaceAsksAndTheChoiceAnswers() {
        val events = Events()
        remote.show { LiveRecordingPlayerScreen(RecordingState(), RecordingPlayerUi(recording, ask = LiveRecordingPlay.Resume(2_112_000)), events) }
        remote.assertFocused(s(R.string.live_rec_player_resume, com.slouchcat.app.tv.player.timecode(2_112_000)))
        remote.down()
        remote.assertFocused(s(R.string.live_rec_player_restart))
        remote.down()
        remote.assertFocused(s(R.string.live_rec_player_whole))
        remote.ok()
        assertEquals("answer:${LiveRecordingPlayRoute.FULL}", events.calls.last())
    }

    @Test
    fun aDeletedRecordingSaysSoAndLeads() {
        val events = Events()
        var error by mutableStateOf<RecordingError?>(RecordingError.Gone)
        remote.show { LiveRecordingPlayerScreen(RecordingState(recording = recording, error = error), RecordingPlayerUi(recording), events) }
        compose.onNodeWithText(s(R.string.live_rec_player_gone)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_rec_mine))
        remote.ok()
        assertEquals("back", events.calls.last())
        error = RecordingError.Busy
        remote.settle()
        remote.assertFocused(s(R.string.live_errors_retry))
        remote.ok()
        assertEquals("retry", events.calls.last())
    }

    /** The model of LS-10 on the core's controller: where it starts (`resume`, `start`, the question, another profile's). */
    @Test
    fun theModelStartsWhereTheWayHereSays() {
        val repo = FakeLiveRecordings(mutableListOf(recording.copy(actions = doneActions(resume = true), progress = LiveRecordingBriefProgress(2_112_000, false))))
        val server = FakeRecordingServer()
        val engine = FakeEngine { System.currentTimeMillis() }
        fun model(from: String?) = LiveRecordingPlayerViewModel("r-1", from, repo, { "https://server.test/".toHttpUrl() }) { scope ->
            RecordingController(scope, CoroutineScope(SupervisorJob() + Dispatchers.Main), server, engine) { null }
        }
        val asking = model(null)
        idle()
        assertNotNull(asking.ui.value.ask)
        assertEquals(emptyList<String>(), server.calls)
        asking.answer(LiveRecordingPlayRoute.START)
        idle()
        assertEquals("create:r-1", server.calls.first())
        val resuming = model(LiveRecordingPlayRoute.RESUME)
        idle()
        assertNull(resuming.ui.value.ask)
        // Another profile's recording never asks (DR-21).
        repo.rows[0] = repo.rows[0].copy(ownedByOtherProfile = LiveRecordingAllOfOwnedByOtherProfile(9, "Mia"))
        val other = model(null)
        idle()
        assertNull(other.ui.value.ask)
        asking.end()
        resuming.end()
        other.end()
    }

    private fun idle() {
        repeat(5) { ShadowLooper.idleMainLooper(50, TimeUnit.MILLISECONDS) }
    }

    // ---- the ● of the live player (LS-07, `14` 4.10) ------------------------------------------------

    private val channels = (1L..3L).map { testChannel(it) }
    private val playing = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
    private val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, all = channels)

    private class PlayerEvents : LivePlayerEvents {
        val calls = mutableListOf<String>()
        override fun onZap(direction: Int) { calls += "zap:$direction" }
        override fun onSelect(channel: com.slouchcat.core.api.generated.models.LiveChannel) = Unit
        override fun onLast() = Unit
        override fun onRetry() = Unit
        override fun onCycleList() = Unit
        override fun onBack() { calls += "back" }
        override fun onHome() = Unit
        override fun onRecord() { calls += "record" }
        override fun onExtend() { calls += "extend" }
        override fun onStopRecording() { calls += "stop" }
        override fun onToRecording() { calls += "toRecording" }
    }

    private fun recordKey(keys: TvRemoteKeys): Boolean {
        var taken = false
        compose.runOnUiThread { taken = keys.dispatch(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_MEDIA_RECORD)) }
        remote.settle()
        return taken
    }

    @Test
    fun withoutTheRightThereIsNoRecordButtonAndTheKeyDoesNothing() {
        val keys = TvRemoteKeys()
        val events = PlayerEvents()
        remote.show { LivePlayerScreen(playing, ui, null, events, remoteKeys = keys, autoHide = false, record = LiveRecordButton.Hidden) }
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        compose.onNodeWithTag(LivePlayerKeys.RECORD).assertDoesNotExist()
        assertFalse(recordKey(keys))
        assertTrue(events.calls.none { it == "record" })
    }

    @Test
    fun recordInTheControlsAndWithTheKey() {
        val keys = TvRemoteKeys()
        val events = PlayerEvents()
        var record by mutableStateOf<LiveRecordButton>(LiveRecordButton.Record)
        remote.show { LivePlayerScreen(playing, ui, null, events, remoteKeys = keys, autoHide = false, record = record) }
        // The key RECORD opens LD-04 without the controls (`14` 4.13).
        assertTrue(recordKey(keys))
        assertEquals("record", events.calls.last())
        // OK: the controls with «● Aufnehmen».
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.RECORD).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_rec_record)).assertIsDisplayed()
        // While it records: «● Nimmt auf · …», the sign in the banner, the menu of the recording.
        val writing = testRecording("w", state = LiveRecordingState.RECORDING, start = now - 2 * minute, actions = runningActions(extend = true)).brief()
        record = LiveRecordButton.Recording(writing)
        remote.settle()
        assertTrue(recordKey(keys))
        remote.assertFocused(s(R.string.live_rec_extend))
        remote.ok()
        assertEquals("extend", events.calls.last())
        assertTrue(recordKey(keys))
        remote.down()
        remote.assertFocused(s(R.string.live_rec_stop))
        remote.ok()
        assertEquals("stop", events.calls.last())
        assertTrue(recordKey(keys))
        remote.down(2)
        remote.assertFocused(s(R.string.live_rec_toRecording))
        remote.ok()
        assertEquals("toRecording", events.calls.last())
        // Back closes the menu first, the player stays.
        assertTrue(recordKey(keys))
        remote.back()
        assertFalse(events.calls.contains("back"))
    }
}
