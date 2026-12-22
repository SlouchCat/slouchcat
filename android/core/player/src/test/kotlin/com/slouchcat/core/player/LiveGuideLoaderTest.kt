package com.slouchcat.core.player

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveGuideGap
import com.slouchcat.core.api.generated.models.LiveProgramme
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Loading the guide by what is in view (concept 32, E-M24; item 6 of the third addendum): only the
 * wanted windows, a scroll once it rests, what is scrolled away ends, «Nochmals» only for what
 * failed, and a bounded number of answers in memory.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveGuideLoaderTest {
    private val from = Instant.parse("2026-12-21T19:30:00Z")
    private val windows = LiveGuideWindows(from)
    private val asked = mutableListOf<Int>()
    private val cancelled = mutableListOf<Int>()
    private var gate: CompletableDeferred<Unit>? = null
    private var refuse: (Int) -> ApiResult<LiveGuide>? = { null }
    private var title = "Sendung"
    private var dataUntil: Instant? = from.plus(Duration.ofHours(160))

    private val channel = LiveChannel(id = 1, name = "Sender 1", number = 1, scarce = false, favorite = false, groupIds = emptyList())

    /** One programme of six hours per window that begins an hour before it: neighbours bring it twice. */
    private val source = LiveGuideSource { start, hours ->
        assertEquals(LiveGuideWindows.HOURS, hours)
        val window = windows.of(start)
        asked += window
        try {
            gate?.await()
        } catch (e: CancellationException) {
            cancelled += window
            throw e
        }
        fun programme(n: Int) = windows.start(n).minusSeconds(3600).let { LiveProgramme(it.atOffset(ZoneOffset.UTC), it.plus(LiveGuideWindows.LENGTH).atOffset(ZoneOffset.UTC), "$title $n") }
        refuse(window) ?: ApiResult.Ok(
            LiveGuide(listOf(LiveGuideChannel(1, listOf(programme(window), programme(window + 1))), LiveGuideChannel(2, emptyList())), dataUntil = dataUntil?.atOffset(ZoneOffset.UTC)),
        )
    }

    private fun LiveGuideLoader.titles(): List<String?> {
        val axis = LiveGuideAxis.of(from, load.value.dataUntil)
        return load.value.rows(listOf(channel), axis, windows)[0].cells.map { it.programme?.title ?: it.kind.name }
    }

    @Test
    fun theWantedWindowsComeOneAfterTheOtherTheMostUrgentFirst() = runTest {
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        assertFalse(loader.load.value.answered)
        loader.want(listOf(12, 0, 13))
        runCurrent()
        assertEquals(listOf(12, 0, 13), asked)
        assertEquals(setOf(0, 12, 13), loader.load.value.loaded)
        assertEquals(dataUntil, loader.load.value.dataUntil)
        // The programme both neighbours bring stands once; between the windows is a placeholder.
        assertEquals(listOf("Sendung 0", "Sendung 1", "Loading", "Sendung 12", "Sendung 13", "Sendung 14", "Loading"), loader.titles())
        // Wanted again: nothing is asked twice.
        loader.want(listOf(0, 12))
        runCurrent()
        assertEquals(3, asked.size)
    }

    @Test
    fun aScrollLoadsOnceItRests() = runTest {
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        loader.want(listOf(0, 1))
        runCurrent()
        // Dragged over the days: nothing is asked for on the way.
        for (n in 2..20) {
            loader.want(listOf(n, n + 1), settle = true)
            advanceTimeBy(50)
        }
        assertEquals(listOf(0, 1), asked)
        // The same windows reported again do not start the wait anew.
        advanceTimeBy(60)
        loader.want(listOf(20, 21), settle = true)
        advanceTimeBy(41)
        assertEquals(listOf(0, 1, 20, 21), asked)
        // What is there shows at once, without a wait.
        loader.want(listOf(0, 1), settle = true)
        loader.want(listOf(1, 2))
        runCurrent()
        assertEquals(2, asked.last())
    }

    /** L-3 of the review of the phone's guide: a slow finger shows the same windows for long, still nothing loads under it. */
    @Test
    fun nothingLoadsWhileTheGridMoves() = runTest {
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        loader.want(listOf(0, 1))
        runCurrent()
        repeat(20) {
            loader.want(listOf(4, 5), settle = true, moving = true)
            advanceTimeBy(100)
        }
        assertEquals(listOf(0, 1), asked)
        // It rests, moves on before the wait is over, and rests again.
        loader.want(listOf(4, 5), settle = true)
        advanceTimeBy(100)
        loader.want(listOf(4, 5), settle = true, moving = true)
        advanceTimeBy(1_000)
        assertEquals(listOf(0, 1), asked)
        loader.want(listOf(4, 5), settle = true)
        advanceTimeBy(151)
        assertEquals(listOf(0, 1, 4, 5), asked)
        // Back over what is there: known at once, also on the way.
        loader.want(listOf(0, 1), settle = true, moving = true)
        loader.want(listOf(1, 2))
        runCurrent()
        assertEquals(2, asked.last())
    }

    @Test
    fun whatIsScrolledAwayEndsAndWhatStaysWantedGoesOn() = runTest {
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        gate = CompletableDeferred()
        loader.want(listOf(0, 1))
        runCurrent()
        loader.want(listOf(1, 0))
        runCurrent()
        assertEquals("still on its way", emptyList<Int>(), cancelled)
        loader.want(listOf(8, 9))
        runCurrent()
        assertEquals(listOf(0), cancelled)
        assertEquals(listOf(0, 8), asked)
        gate!!.complete(Unit)
        runCurrent()
        assertEquals(setOf(8, 9), loader.load.value.loaded)
        // Closing ends what is on its way.
        gate = CompletableDeferred()
        loader.want(listOf(3))
        runCurrent()
        loader.close()
        runCurrent()
        assertEquals(listOf(0, 3), cancelled)
        assertFalse(loader.load.value.answered)
    }

    @Test
    fun retryAsksOnlyForWhatFailed() = runTest {
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        refuse = { if (it == 1) ApiResult.Offline else null }
        loader.want(listOf(0, 1, 2))
        runCurrent()
        assertEquals(setOf(1), loader.load.value.failed)
        // «Nochmals» stands only where the hole is in view, not for one fetched ahead (L-2).
        assertTrue(loader.load.value.failedIn(0..1))
        assertFalse(loader.load.value.failedIn(0..0))
        assertEquals(setOf(0, 2), loader.load.value.loaded)
        // Not again by itself while it stays wanted …
        loader.want(listOf(0, 1))
        runCurrent()
        assertEquals(listOf(0, 1, 2), asked)
        refuse = { null }
        loader.retry()
        runCurrent()
        assertEquals(listOf(0, 1, 2, 1), asked)
        assertEquals(emptySet<Int>(), loader.load.value.failed)
        // … but when it comes back after it was gone.
        refuse = { ApiResult.Offline }
        loader.want(listOf(5))
        runCurrent()
        loader.want(listOf(0))
        assertEquals(emptySet<Int>(), loader.load.value.failed)
        loader.want(listOf(5))
        runCurrent()
        assertEquals(listOf(5, 5), asked.takeLast(2))
    }

    @Test
    fun noRightStopsAndNoDataSaysSo() = runTest {
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        refuse = { ApiResult.NotFound }
        loader.want(listOf(0, 1))
        runCurrent()
        assertTrue(loader.load.value.notAllowed)
        assertEquals(listOf(0), asked)
        refuse = { ApiResult.Ok(LiveGuide(listOf(LiveGuideChannel(1, emptyList())))) }
        loader.open(windows)
        loader.want(listOf(0, 1))
        runCurrent()
        assertTrue(loader.load.value.empty)
        // Nothing in the windows, but the server names a later programme.
        refuse = { ApiResult.Ok(LiveGuide(listOf(LiveGuideChannel(1, emptyList())), dataUntil = from.plusSeconds(90_000).atOffset(ZoneOffset.UTC))) }
        loader.open(windows)
        loader.want(listOf(0))
        runCurrent()
        assertFalse(loader.load.value.empty)
    }

    @Test
    fun theGapsComeWithTheNewestAnswerAndStayOverARefusal() = runTest {
        val gap = LiveGuideGap(from.plusSeconds(90_000).atOffset(ZoneOffset.UTC), from.plusSeconds(200_000).atOffset(ZoneOffset.UTC))
        refuse = { ApiResult.Ok(LiveGuide(listOf(LiveGuideChannel(1, emptyList())), dataUntil = dataUntil?.atOffset(ZoneOffset.UTC), gaps = listOf(gap))) }
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        loader.want(listOf(0))
        runCurrent()
        val want = listOf(LiveGuideHole(from.plusSeconds(90_000), from.plusSeconds(200_000)))
        assertEquals(want, loader.load.value.gaps)
        refuse = { ApiResult.NotFound }
        loader.want(listOf(1))
        runCurrent()
        assertEquals(want, loader.load.value.gaps)
    }

    @Test
    fun aRefreshReadsTheWantedWindowsAgainAndKeepsWhatIsShown() = runTest {
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        loader.want(listOf(3))
        runCurrent()
        loader.want(listOf(0, 1))
        runCurrent()
        title = "Neu"
        gate = CompletableDeferred()
        loader.refresh()
        runCurrent()
        assertEquals("still shown", listOf("Sendung 0", "Sendung 1"), loader.titles().take(2))
        assertEquals("the unwanted one is gone", setOf(0, 1), loader.load.value.loaded)
        gate!!.complete(Unit)
        runCurrent()
        assertEquals(listOf("Neu 0", "Neu 1"), loader.titles().take(2))
        assertEquals(listOf(3, 0, 1, 0, 1), asked)
        // One that does not come keeps what it shows and is no failure.
        refuse = { ApiResult.Offline }
        loader.refresh()
        runCurrent()
        assertEquals(listOf("Neu 0", "Neu 1"), loader.titles().take(2))
        assertEquals(emptySet<Int>(), loader.load.value.failed)
    }

    /** M-1 of the review of the phone's guide: a window to read again that was dropped meanwhile fails like any other, once. */
    @Test
    fun aDroppedWindowIsAskedForOnceAfterARefresh() = runTest {
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        loader.want(listOf(0, 1))
        runCurrent()
        gate = CompletableDeferred()
        loader.refresh()
        runCurrent()
        // Away until the two make room, the answers of the refresh never came.
        gate = null
        for (n in 10..20) {
            loader.want(listOf(n, n + 1))
            runCurrent()
        }
        assertFalse(0 in loader.load.value.loaded)
        refuse = { ApiResult.Offline }
        asked.clear()
        loader.want(listOf(0, 1))
        runCurrent()
        assertEquals("each once", listOf(0, 1), asked)
        assertEquals(setOf(0, 1), loader.load.value.failed)
    }

    @Test
    fun onlyAFewWindowsStayInMemory() = runTest {
        val loader = LiveGuideLoader(this, source)
        loader.open(windows)
        for (n in 0..20) {
            loader.want(listOf(n, n + 1))
            runCurrent()
        }
        assertEquals((18..21).toSet(), loader.load.value.loaded)
        // A wide screen wants more than that: all of them stay, nothing else.
        loader.want((0..5).toList())
        runCurrent()
        assertEquals((0..5).toSet(), loader.load.value.loaded)
    }
}
