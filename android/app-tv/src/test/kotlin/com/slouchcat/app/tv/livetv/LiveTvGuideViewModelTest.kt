package com.slouchcat.app.tv.livetv

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideTimes
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.Locale

/**
 * The programme guide of the TV (concept 31, 11.5 and 13; package 6) with a fake clock: the window
 * from the current half hour in the device's zone, at most 24 hours, loaded in pieces; a clock
 * change; a programme that ends while the guide is shown; no data is «Keine Programmdaten».
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTvGuideViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private var now: Instant = Instant.parse("2026-12-11T19:47:00Z")
    private var zone: ZoneId = ZoneId.of("Europe/Zurich")

    /** The windows asked for, and what the fake server answers per channel. */
    private val asked = mutableListOf<Pair<Instant, Int>>()
    private var programmes: Map<Long, List<LiveProgramme>> = emptyMap()
    private var refuse: ApiResult<LiveGuide>? = null

    private val source = LiveGuideSource { from, hours ->
        asked += from to hours
        refuse ?: ApiResult.Ok(
            LiveGuide(
                channels.map { c ->
                    val until = from.plus(Duration.ofHours(hours.toLong()))
                    LiveGuideChannel(c.id, programmes[c.id].orEmpty().filter { it.end.toInstant() > from && it.start.toInstant() < until })
                },
            ),
        )
    }

    private val channels = listOf(channel(3, "Das Erste", 1), channel(5, "ZDF", 2), channel(9, "Phoenix", 4), channel(11, "Arte", 12))

    private fun channel(id: Long, name: String, number: Int) = LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList())

    private fun p(title: String, start: String, end: String) =
        LiveProgramme(Instant.parse(start).atOffset(ZoneOffset.UTC), Instant.parse(end).atOffset(ZoneOffset.UTC), title)

    private fun vm() = LiveTvGuideViewModel(source, clock = { now }, zone = { zone })

    private fun LiveTvGuideUi.title() = focused?.programme?.title

    private fun local(at: Instant) = LiveGuideTimes.time(at, zone, Locale.GERMAN)

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    @Test
    fun theGuideOpensAtTheChannelShownOnTheProgrammeRunningNow() = runTest(dispatcher) {
        programmes = mapOf(
            3L to listOf(p("Tagesschau", "2026-12-11T19:00:00Z", "2026-12-11T19:15:00Z"), p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")),
            5L to listOf(p("heute", "2026-12-11T19:00:00Z", "2026-12-11T19:30:00Z"), p("Show", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z")),
        )
        val vm = vm()
        vm.open(channels, channelId = 5)
        assertEquals(GuideState.Loading, vm.ui.value.state)
        runCurrent()
        val ui = vm.ui.value
        assertTrue(ui.state is GuideState.Ready)
        // 20:47 in Zurich: the window starts at 20:30 on the device's clock, at most 24 hours.
        assertEquals("20:30", local(ui.from))
        assertEquals(Duration.ofHours(24), Duration.between(ui.from, ui.end))
        assertEquals(listOf(ui.from to LiveTvGuideViewModel.PIECE_HOURS), asked)
        assertEquals(1, ui.row)
        assertEquals("Show", ui.title())
        assertEquals(listOf(3L, 5L, 9L, 11L), ui.rows.map { it.channel.id })
        // A channel without programmes is «Keine Programmdaten», the guide still shows.
        assertTrue(ui.rows[2].noData)
    }

    @Test
    fun upAndDownKeepTheTimeLeftAndRightMoveByProgramme() = runTest(dispatcher) {
        programmes = mapOf(
            3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z"), p("Talk", "2026-12-11T20:45:00Z", "2026-12-11T22:00:00Z")),
            5L to listOf(p("Show", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z"), p("Spätnews", "2026-12-11T21:00:00Z", "2026-12-11T21:30:00Z")),
        )
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals("Krimi", vm.ui.value.title())
        vm.step(1)
        assertEquals("Talk", vm.ui.value.title())
        // Down keeps 21:45 on the device's clock: on ZDF the show still runs then.
        vm.move(1)
        assertEquals(1, vm.ui.value.row)
        assertEquals("Show", vm.ui.value.title())
        vm.step(1)
        assertEquals("Spätnews", vm.ui.value.title())
        // After the late news nothing is known: a gap («Keine Angabe»), nothing made up.
        vm.step(1)
        assertNull(vm.ui.value.title())
        assertNull(vm.ui.value.focused?.programme)
        vm.step(-1)
        vm.step(-1)
        vm.step(-1)
        // Not before the start of the window: the first cell stays.
        assertEquals("Show", vm.ui.value.title())
        assertEquals(0, vm.ui.value.cell)
        vm.move(-5)
        assertEquals(0, vm.ui.value.row)
        vm.move(10)
        assertEquals(3, vm.ui.value.row)
        // Digits: the first channel with the number or after it.
        vm.jump(3)
        assertEquals(9L, vm.ui.value.focusedRow?.channel?.id)
        vm.jump(99)
        assertEquals(11L, vm.ui.value.focusedRow?.channel?.id)
    }

    @Test
    fun theNextPieceLoadsNearTheEndAndNeverBeyond24Hours() = runTest(dispatcher) {
        // One programme of an hour after the other, a whole day long.
        val start = Instant.parse("2026-12-11T19:00:00Z")
        programmes = mapOf(3L to (0 until 30).map { i -> p("Folge $i", start.plusSeconds(i * 3600L).toString(), start.plusSeconds((i + 1) * 3600L).toString()) })
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(1, asked.size)
        repeat(40) {
            vm.step(1)
            runCurrent()
        }
        val ui = vm.ui.value
        assertEquals(listOf(0L, 6L, 12L, 18L), asked.map { Duration.between(ui.from, it.first).toHours() })
        assertTrue(asked.all { it.second == LiveTvGuideViewModel.PIECE_HOURS })
        // The last cell ends with the window: 24 hours after its start.
        assertEquals(ui.end, ui.rows.first().cells.last().end)
        assertTrue(ui.focused!!.end <= ui.end)
    }

    /**
     * H-7 of the review of 7c: a refresh reads the loaded window into a fresh copy, so a programme
     * moved meanwhile does not stay at its old time; a failure keeps what is shown; the piece ahead
     * that was on its way is asked for afterwards.
     */
    @Test
    fun aRefreshReplacesTheWindowAndLoadsThePieceAheadAfterwards() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T20:00:00Z", "2026-12-11T21:00:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(1, asked.size)
        fun titles() = vm.ui.value.rows.first().cells.mapNotNull { it.programme?.let { p -> p.title to p.start.toInstant() } }
        assertEquals(listOf("Krimi" to Instant.parse("2026-12-11T20:00:00Z")), titles())
        // The programme moved by half an hour: after the refresh it stands only at its new time.
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T20:30:00Z", "2026-12-11T21:30:00Z")))
        vm.refresh()
        runCurrent()
        assertEquals(listOf("Krimi" to Instant.parse("2026-12-11T20:30:00Z")), titles())
        // A refresh that fails keeps what is shown.
        refuse = ApiResult.Offline
        vm.refresh()
        runCurrent()
        assertEquals(listOf("Krimi" to Instant.parse("2026-12-11T20:30:00Z")), titles())
        refuse = null
        // Near the end of the loaded piece the next one is asked for; a refresh meanwhile does not drop it.
        val start = Instant.parse("2026-12-11T19:00:00Z")
        programmes = mapOf(3L to (0 until 30).map { i -> p("Folge $i", start.plusSeconds(i * 3600L).toString(), start.plusSeconds((i + 1) * 3600L).toString()) })
        vm.refresh()
        runCurrent()
        val before = asked.size
        repeat(5) { vm.step(1) }
        vm.refresh()
        runCurrent()
        val ui = vm.ui.value
        assertTrue(asked.drop(before).any { Duration.between(ui.from, it.first).toHours() == 6L })
    }

    @Test
    fun aProgrammeThatEndsWhileShownGivesWayAndTheLineMoves() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Tagesschau", "2026-12-11T19:45:00Z", "2026-12-11T20:00:00Z"), p("Film", "2026-12-11T20:00:00Z", "2026-12-11T21:30:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals("Tagesschau", vm.ui.value.title())
        now = Instant.parse("2026-12-11T20:00:30Z")
        vm.tick()
        assertEquals(now, vm.ui.value.now)
        // The cursor was on what ran: it goes on with the programme now running; the window stays.
        assertEquals("Film", vm.ui.value.title())
        assertEquals("20:30", local(vm.ui.value.from))
        // A cursor on a later programme stays where it is.
        programmes = mapOf(3L to listOf(p("Film", "2026-12-11T20:00:00Z", "2026-12-11T21:30:00Z"), p("Talk", "2026-12-11T21:30:00Z", "2026-12-11T22:30:00Z")))
        vm.open(channels, channelId = 3)
        runCurrent()
        vm.step(1)
        assertEquals("Talk", vm.ui.value.title())
        now = Instant.parse("2026-12-11T21:35:00Z")
        vm.tick()
        assertEquals("Talk", vm.ui.value.title())
    }

    @Test
    fun theClockGoingBackShowsTheRepeatedHourAndAnotherZoneMovesTheLabels() = runTest(dispatcher) {
        // 25 October 2026, 02:40 summer time in Zurich; at 03:00 the clock goes back to 02:00.
        now = Instant.parse("2026-10-25T00:40:00Z")
        programmes = mapOf(3L to listOf(p("Nachtfilm", "2026-10-25T00:00:00Z", "2026-10-25T02:00:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        val ui = vm.ui.value
        assertEquals(listOf("02:30", "02:00", "02:30", "03:00"), ui.slots.take(4).map { local(it) })
        // The programme lasts two real hours, whatever the clock says.
        assertEquals(Duration.ofHours(2), Duration.between(ui.focused!!.programme!!.start, ui.focused!!.programme!!.end))
        // The device moves to another zone: the same moments, the clock of the new zone.
        zone = ZoneId.of("Europe/London")
        vm.tick()
        assertEquals(ZoneId.of("Europe/London"), vm.ui.value.zone)
        assertEquals(ui.from, vm.ui.value.from)
        // London leaves summer time at the same moment: 00:30 UTC is still 01:30 there.
        assertEquals("01:30", local(vm.ui.value.from))
    }

    @Test
    fun noProgrammeDataAtAllIsSaidAndAFailureOffersRetry() = runTest(dispatcher) {
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(GuideState.NoData, vm.ui.value.state)
        refuse = ApiResult.Failed(status = 500, code = null)
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(GuideState.Failed, vm.ui.value.state)
        refuse = null
        programmes = mapOf(3L to listOf(p("Film", "2026-12-11T19:00:00Z", "2026-12-11T21:00:00Z")))
        vm.retry()
        runCurrent()
        assertEquals("Film", vm.ui.value.title())
        refuse = ApiResult.NotFound
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(GuideState.NotAllowed, vm.ui.value.state)
        vm.close()
        assertEquals(GuideState.Closed, vm.ui.value.state)
    }
}
