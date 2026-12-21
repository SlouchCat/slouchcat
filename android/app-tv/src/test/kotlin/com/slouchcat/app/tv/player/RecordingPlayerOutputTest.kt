package com.slouchcat.app.tv.player

import android.os.Looper
import com.slouchcat.app.tv.testing.EMULATOR_TV
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.PlaybackCapabilities
import com.slouchcat.core.player.AudioSetting
import com.slouchcat.core.player.DeviceFacts
import com.slouchcat.core.player.DeviceSettings
import com.slouchcat.core.player.MeteredNetwork
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeRecordingCalls
import com.slouchcat.core.player.testing.recordingPlayback
import java.time.Duration
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.flowOf
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * N-1 of the code review of 7c: the sound output changes while a TV recording plays (a receiver
 * switched on). When what the TV reports changed, a new start where it stands with the new
 * capabilities, so the server decides again; with «Immer Stereo» the report stays and nothing starts.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class RecordingPlayerOutputTest {
    private val calls = FakeRecordingCalls().apply { answer = { id -> ApiResult.Ok(recordingPlayback(session = "s-$id")) } }
    private val outputs = MutableSharedFlow<Unit>(extraBufferCapacity = 4)
    private var facts: DeviceFacts = EMULATOR_TV
    private var now = 0L
    private val engine = FakeEngine { now }

    private fun idle(ms: Long = 0) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private fun playing(settings: DeviceSettings = DeviceSettings()): RecordingPlayerViewModel {
        val vm = RecordingPlayerViewModel(
            calls = calls,
            engine = { engine },
            facts = { facts },
            settings = flowOf(settings),
            metered = MeteredNetwork { false },
            finalScope = CoroutineScope(SupervisorJob() + Dispatchers.Main),
            clock = { now },
            outputChanges = outputs,
        )
        vm.open("rec-1", "Krimi", fromStart = false)
        idle()
        engine.ready()
        idle()
        return vm
    }

    @Test
    fun aNewOutputWithAnotherReportStartsAgainWhereItStands() {
        playing()
        now = 5_000
        idle()
        facts = EMULATOR_TV.copy(passthrough = setOf("ac3", "eac3"))
        outputs.tryEmit(Unit)
        idle(OUTPUT_WAIT_MS)
        assertEquals(2, calls.starts.size)
        val again = calls.starts.last().second!!
        assertEquals(PlaybackCapabilities.MaxAudioChannels._6, again.maxAudioChannels)
        assertTrue(again.audio!!.containsAll(listOf("ac3", "eac3")))
        assertTrue("where it stood: ${engine.loads.last().second}", engine.loads.last().second in 4_000L..6_000L)
    }

    @Test
    fun withAlwaysStereoANewOutputStartsNothing() {
        playing(DeviceSettings(audio = AudioSetting.Stereo))
        facts = EMULATOR_TV.copy(passthrough = setOf("ac3"), outputChannels = 6)
        outputs.tryEmit(Unit)
        idle(OUTPUT_WAIT_MS)
        assertEquals(1, calls.starts.size)
    }

    private companion object {
        const val OUTPUT_WAIT_MS = 1_500L
    }
}
