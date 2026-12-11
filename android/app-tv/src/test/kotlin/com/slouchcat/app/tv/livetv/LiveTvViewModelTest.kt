package com.slouchcat.app.tv.livetv

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.player.LiveTvError
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** «Fernsehen» (concept 31, package 1): the request only while the app is in front. */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTvViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val player = FakeLiveTvPlayer()
    private val answer = CompletableDeferred<ApiResult<List<LiveChannel>>>()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private fun TestScope.vm() = LiveTvViewModel(
        channels = { answer.await() },
        player = player,
        streamUrl = { id -> "https://server.test/api/v1/live/channels/$id/stream" },
        sessionEvents = SessionEvents(),
        epoch = { 0L },
        clock = { testScheduler.currentTime },
    ).also { runCurrent() }

    private fun channels() = ApiResult.Ok(listOf(channel(3, "Das Erste", 1)))

    private fun channel(id: Long, name: String, number: Int) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false)

    @Test
    fun leavingBeforeTheListAnswersStartsNothingUntilTheReturn() = runTest(dispatcher) {
        val vm = vm()
        vm.onBackground()
        answer.complete(channels())
        runCurrent()
        assertTrue(player.opens.isEmpty())
        vm.onForeground()
        runCurrent()
        assertEquals(1, player.opens.size)
        vm.onForeground()
        runCurrent()
        assertEquals(1, player.opens.size)
    }

    @Test
    fun theBackgroundEndsTheRequestAndGivesTheDecodersBack() = runTest(dispatcher) {
        answer.complete(channels())
        val vm = vm()
        player.picture()
        runCurrent()
        vm.onBackground()
        runCurrent()
        assertEquals(listOf("open", "stop", "background"), player.calls)
        vm.onForeground()
        runCurrent()
        assertEquals(listOf("open", "stop", "background", "open"), player.calls)
    }

    @Test
    fun aFinalRefusalIsNotAskedAgainOnTheReturn() = runTest(dispatcher) {
        answer.complete(channels())
        val vm = vm()
        player.fail(409, "stream_limit_reached")
        runCurrent()
        vm.onBackground()
        vm.onForeground()
        advanceTimeBy(60_000)
        runCurrent()
        assertEquals(1, player.opens.size)
        assertEquals(LiveTvError.StreamLimit, vm.ui.value.live.error)
    }

    @Test
    fun aMessageWithRetryStartsAgainOnTheReturn() = runTest(dispatcher) {
        answer.complete(channels())
        val vm = vm()
        player.fail(400, null)
        runCurrent()
        assertEquals(LiveTvError.Disturbed, vm.ui.value.live.error)
        vm.onBackground()
        vm.onForeground()
        runCurrent()
        assertEquals(2, player.opens.size)
        assertEquals(null, vm.ui.value.live.error)
    }
}
