package com.slouchcat.core.player

import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.Instant
import java.time.ZoneOffset

/** Concept 31, 11.1: now and next follow the programme boundaries; K31-F-44: never on a change. */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveListRefreshTest {
    private val base = Instant.parse("2026-12-11T19:55:00Z")

    private fun brief(title: String, startMin: Long, endMin: Long) =
        LiveProgrammeBrief(title, base.plusSeconds(startMin * 60).atOffset(ZoneOffset.UTC), base.plusSeconds(endMin * 60).atOffset(ZoneOffset.UTC))

    private fun channel(id: Long, now: LiveProgrammeBrief? = null, next: LiveProgrammeBrief? = null) =
        LiveChannel(id = id, name = "Sender $id", number = id.toInt(), scarce = false, favorite = false, groupIds = emptyList(), now = now, next = next)

    private class Harness(scope: TestScope, private val base: Instant, var answer: () -> List<LiveChannel>?, spread: Long = 0) {
        var reloads = 0
        val at = mutableListOf<Instant>()
        val refresh = LiveListRefresh(
            scope.backgroundScope,
            wallClock = { base.plusMillis(scope.testScheduler.currentTime) },
            reload = {
                reloads++
                at += base.plusMillis(scope.testScheduler.currentTime)
                answer()
            },
            spread = { spread },
        )
    }

    private fun minutes(n: Long) = n * 60_000

    @Test
    fun aBoundaryCausesOneReload() = runTest {
        // «Jetzt» ends at 20:00 (5 minutes after the start), «Danach» runs from 20:00 to 20:30.
        val list = listOf(channel(1, now = brief("Tagesschau", -15, 5), next = brief("Film", 5, 35)))
        val fresh = listOf(channel(1, now = brief("Film", 5, 35), next = brief("Spätfilm", 35, 120)))
        val h = Harness(this, base, { fresh }, spread = 7_000)
        h.refresh.active(true)
        h.refresh.follow(list)
        advanceTimeBy(minutes(5) + 7_000 - 1)
        assertEquals(0, h.reloads)
        advanceTimeBy(2)
        runCurrent()
        assertEquals(1, h.reloads)
        assertEquals(Instant.parse("2026-12-11T20:00:07Z"), h.at.single())
        // The new list's next boundary is 20:30: nothing before it.
        advanceTimeBy(minutes(29))
        assertEquals(1, h.reloads)
    }

    @Test
    fun severalBoundariesInOneMinuteCauseOneReload() = runTest {
        // Three channels change programme at 20:00:00, 20:00:20 and 20:00:50.
        val list = listOf(
            channel(1, now = brief("A", -10, 5)),
            channel(2, next = LiveProgrammeBrief("B", base.plusSeconds(320).atOffset(ZoneOffset.UTC), base.plusSeconds(3600).atOffset(ZoneOffset.UTC))),
            channel(3, now = LiveProgrammeBrief("C", base.minusSeconds(600).atOffset(ZoneOffset.UTC), base.plusSeconds(350).atOffset(ZoneOffset.UTC))),
        )
        val h = Harness(this, base, { list })
        h.refresh.active(true)
        h.refresh.follow(list)
        advanceTimeBy(minutes(5) + 59_000)
        runCurrent()
        assertEquals(1, h.reloads)
        // The ones after the first reload wait for the minute to pass, then one reload takes them together.
        advanceTimeBy(1_001)
        runCurrent()
        assertEquals(2, h.reloads)
        assertEquals(60_000L, h.at[1].toEpochMilli() - h.at[0].toEpochMilli())
        // The list holds no later boundary than 20:55 (channel 2 «Danach» ends): until then nothing more.
        advanceTimeBy(minutes(50))
        assertEquals(2, h.reloads)
    }

    @Test
    fun aFailedReloadKeepsTheListAndTriesAtTheNextBoundary() = runTest {
        val list = listOf(channel(1, now = brief("A", -10, 5), next = brief("B", 5, 35)))
        val h = Harness(this, base, { null })
        h.refresh.active(true)
        h.refresh.follow(list)
        advanceTimeBy(minutes(5) + 1)
        runCurrent()
        assertEquals(1, h.reloads)
        // Not again at once, nor every minute: the next boundary of the kept list is 20:30.
        advanceTimeBy(minutes(29))
        assertEquals(1, h.reloads)
        advanceTimeBy(minutes(1) + 1)
        runCurrent()
        assertEquals(2, h.reloads)
        assertEquals(Instant.parse("2026-12-11T20:30:00Z"), h.at[1])
    }

    @Test
    fun noReloadWhileTheListIsNotShownAndNothingPlays() = runTest {
        val list = listOf(channel(1, now = brief("A", -10, 5), next = brief("B", 5, 35)))
        val h = Harness(this, base, { list })
        h.refresh.follow(list)
        advanceTimeBy(minutes(20))
        runCurrent()
        assertEquals(0, h.reloads)
        // The page comes back to the front: the boundary it missed counts once.
        h.refresh.active(true)
        runCurrent()
        assertEquals(1, h.reloads)
    }

    @Test
    fun noReloadDuringAChannelChange() = runTest {
        val list = listOf(channel(1, now = brief("A", -10, 5), next = brief("B", 5, 35)))
        val h = Harness(this, base, { list })
        h.refresh.active(true)
        h.refresh.changing(true)
        h.refresh.follow(list)
        advanceTimeBy(minutes(6))
        runCurrent()
        assertEquals(0, h.reloads)
        h.refresh.changing(false)
        runCurrent()
        assertEquals(1, h.reloads)
    }

    @Test
    fun theBoundaryIsTheFirstChangeAfterTheLoad() {
        val list = listOf(channel(1, now = brief("A", -10, 5), next = brief("B", 5, 35)), channel(2, next = brief("C", 2, 40)), channel(3))
        assertEquals(base.plusSeconds(120), LiveListRefresh.boundary(list, base))
        assertEquals(base.plusSeconds(300), LiveListRefresh.boundary(list, base.plusSeconds(120)))
        // A list without programme data has no boundary: it is never loaded again by itself.
        assertNull(LiveListRefresh.boundary(listOf(channel(3)), base))
        // Times the list already had behind it count no more.
        assertNull(LiveListRefresh.boundary(list, base.plusSeconds(3600)))
    }
}
