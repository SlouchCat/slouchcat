package com.slouchcat.app.mobile.player

import android.os.Looper
import androidx.lifecycle.SavedStateHandle
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.player.CapabilityRules
import com.slouchcat.core.player.DeviceFacts
import com.slouchcat.core.player.DeviceSettings
import com.slouchcat.core.player.DeviceType
import com.slouchcat.core.player.DisplayInfo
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
 * H-2 of the review of 7b: after the process died the route still says «Von Beginn ansehen»; the
 * server has the progress since then, so a restored page starts where the server resumes (as the
 * library's `PlayerViewModel` does with its saved state).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingPlayerRestoreTest {
    private val calls = FakeRecordingCalls().apply { answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id", positionMs = 120_000)) } }

    private fun started(saved: SavedStateHandle): FakeEngine {
        val engine = FakeEngine { 0L }
        val vm = RecordingPlayerViewModel(
            calls = calls,
            engine = { engine },
            capabilities = { narrowing -> CapabilityRules.build(DeviceFacts(emptyList(), emptySet(), 2, DisplayInfo(2424, 1080), DeviceType.Phone, "Test phone"), narrowing = narrowing) },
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
    fun aRestoredPageStartsWhereTheServerResumes() {
        val saved = SavedStateHandle()
        started(saved)
        // The same saved state after the death of the process: a new view model, the same route.
        assertEquals(120_000L, started(saved).loads.single().second)
    }
}
