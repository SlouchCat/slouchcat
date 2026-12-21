package com.slouchcat.app.tv.player

import android.os.Looper
import androidx.lifecycle.SavedStateHandle
import com.slouchcat.app.tv.testing.EMULATOR_TV
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.player.CapabilityRules
import com.slouchcat.core.player.DeviceSettings
import com.slouchcat.core.player.MeteredNetwork
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeRecordingCalls
import com.slouchcat.core.player.testing.recordingPlayback
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.flowOf
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * The playback of a TV recording after the death of the process (concept 32, step C6; the phone's
 * `RecordingPlayerRestoreTest`): the route still says «Von Beginn ansehen», but the page's saved
 * state knows it started, so a restored page starts where the server resumes, not at 0.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class RecordingPlayerRestoreTest {
    private val calls = FakeRecordingCalls().apply { answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", positionMs = 120_000)) } }

    private fun started(saved: SavedStateHandle): FakeEngine {
        val engine = FakeEngine { 0L }
        val vm = RecordingPlayerViewModel(
            calls = calls,
            engine = { engine },
            capabilities = { narrowing -> CapabilityRules.build(EMULATOR_TV, narrowing = narrowing) },
            settings = flowOf(DeviceSettings()),
            metered = MeteredNetwork { false },
            finalScope = CoroutineScope(SupervisorJob() + Dispatchers.Main),
            clock = { 0L },
            saved = saved,
        )
        vm.open("rec-1", "Krimi", fromStart = true)
        shadowOf(Looper.getMainLooper()).idle()
        return engine
    }

    @Test
    fun theFirstOpenStartsFromTheBeginning() {
        assertEquals(0L, started(SavedStateHandle()).loads.single().second)
    }

    @Test
    fun aRestoredPageDoesNotStartAtZeroAgain() {
        val saved = SavedStateHandle()
        started(saved)
        // The same saved state after the death of the process: a new view model, the same route.
        assertEquals(120_000L, started(saved).loads.single().second)
    }
}
