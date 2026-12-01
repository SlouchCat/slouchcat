package com.slouchcat.app.tv.live

import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.FakeLiveRecordings
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.testing.FakeRecordingServer
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
 * The recordings in the real shell of the TV app (concept 28 stage 5, `14` 1.1, 3.8 to 3.10, 4.13;
 * AK-L-297 automatic part, TV parts of AK-L-192 and AK-L-195): the tab «Aufnahmen» and the key DVR
 * only with the right «Aufnahmen» (a server before 1.52.0 sends none, AK-L-292); DVR → LS-08 → OK
 * → LS-09 → «Abspielen» → LS-10 with a session of the recording, Back out of it ends the session;
 * «Aufnehmen» in the details of a programme plans it (LD-01). The server is a fake.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveRecordingFlowTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val live = FakeLive()
    private val recordings = FakeLiveRecordings()
    private val recordingServer = FakeRecordingServer()
    private val engine = FakeEngine { System.currentTimeMillis() }

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun until(done: () -> Boolean) {
        repeat(WAIT_STEPS) {
            if (done()) return
            ShadowLooper.idleMainLooper(STEP_MS, TimeUnit.MILLISECONDS)
            remote.settle()
        }
        assertTrue("did not happen: ${recordings.calls} ${recordingServer.calls}", done())
    }

    /** The programmes of the fake offer «Aufnehmen» (`actions.record`, the server's decision). */
    private val recordable = object : LiveRepository by live {
        override suspend fun programme(server: HttpUrl, ref: String): ApiResult<LiveProgramme> =
            when (val answer = live.programme(server, ref)) {
                is ApiResult.Ok -> ApiResult.Ok(answer.value.copy(actions = answer.value.actions.copy(record = answer.value.state != LiveProgramme.State.PAST)))
                else -> answer
            }
    }

    private fun features(recordingsRight: Boolean) = com.slouchcat.app.tv.shell.features.filterNot { it is LiveTvFeature } + LiveTvFeature(
        repository = { recordable },
        server = { FakeLiveServer() },
        engine = { _, _ -> engine },
        rights = { { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = true, recordings = recordingsRight))) } },
        recordings = { recordings },
        recordingServer = { recordingServer },
        capabilities = { _, _ -> { null } },
    )

    private fun dvr(): Boolean {
        var taken = false
        compose.runOnUiThread { taken = pages.graph.remoteKeys.dispatch(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DVR)) }
        remote.settle()
        return taken
    }

    @Test
    fun withoutTheRightThereIsNoTabAndDvrDoesNothing() {
        pages.show({ it.copy(home = FakeHome()) }, features = features(recordingsRight = false))
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_allChannels))
        compose.onNodeWithTag(LiveKeys.TAB_RECORDINGS).assertDoesNotExist()
        assertFalse(dvr())
        assertEquals(0, recordings.count("list"))
    }

    @Test
    fun dvrOpensTheRecordingsAndARecordingPlays() = walk()

    @Test
    @Config(qualifiers = "w1280dp-h720dp-land-television-mdpi")
    fun theSameWayOnALargerTv() = walk()

    private fun walk() {
        val now = System.currentTimeMillis()
        recordings.now = now
        recordings.rows += testRecording("r-1", start = now - 200 * 60_000L, minutes = 60, title = "Testsendung Alpha")
        pages.show({ it.copy(home = FakeHome()) }, features = features(recordingsRight = true))
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_allChannels))
        compose.onNodeWithTag(LiveKeys.TAB_RECORDINGS).assertExists()
        // DVR from the start page (`14` 4.13): «Meine Aufnahmen».
        assertTrue(dvr())
        pages.waitFor("Testsendung Alpha")
        remote.assertFocused("Testsendung Alpha")
        remote.ok()
        until { recordings.count("get:r-1") > 0 }
        pages.waitFor(s(R.string.live_recordings_detail_play))
        remote.assertFocused(s(R.string.live_recordings_detail_play))
        remote.ok()
        until { recordingServer.calls.any { it.startsWith("create:r-1") } }
        until { engine.loads.isNotEmpty() }
        // Back out of the player ends the session and lands on LS-09 again.
        remote.back()
        until { recordingServer.calls.any { it.startsWith("end:") } }
        pages.waitFor(s(R.string.live_recordings_detail_play))
    }

    @Test
    fun theDetailsOfAProgrammePlanItsRecording() {
        val now = System.currentTimeMillis()
        val half = 30 * 60_000L
        live.guideKnown = true
        live.now = now
        recordings.now = now
        val from = (now / half) * half
        live.programmes = (1L..4L).associateWith { id -> (0..3).map { testProgramme(id, from + it * half, 30, "Sendung $id-$it") } }.toMutableMap()
        pages.show({ it.copy(home = FakeHome()) }, features = features(recordingsRight = true))
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_now))
        remote.up()
        repeat(4) { if (!remote.focusedLabel().contains(s(R.string.live_tabs_guide))) remote.right() }
        remote.ok()
        until { live.calls.any { it.startsWith("guide:") } }
        remote.settle()
        remote.right()
        remote.assertFocused("Sendung 1-1")
        // RECORD on a programme to come: its details with LD-01 at once (`14` 4.13).
        compose.runOnUiThread { pages.graph.remoteKeys.dispatch(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_MEDIA_RECORD)) }
        until { recordings.count("preview") > 0 }
        pages.waitFor(s(R.string.live_recordings_plan_title))
        remote.assertFocused(s(R.string.live_recordings_plan_pre))
        // Down to «Aufnahme planen».
        repeat(4) { if (!remote.focusedLabel().contains(s(R.string.live_recordings_plan_submit))) remote.down() }
        remote.assertFocused(s(R.string.live_recordings_plan_submit))
        remote.ok()
        until { recordings.creates.isNotEmpty() }
        assertEquals(LiveRecordingKind.SINGLE, recordings.creates.single().kind)
        pages.waitFor(s(R.string.live_recordings_plan_saved, "Testsendung neu"))
        assertEquals(LiveRecordingState.SCHEDULED, recordings.rows.single().state)
    }

    private companion object {
        const val WAIT_STEPS = 60
        const val STEP_MS = 100L
    }
}
