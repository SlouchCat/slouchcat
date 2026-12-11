package com.slouchcat.app.mobile.livetv

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideTimes
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.Locale

/**
 * The programme guide of the phone (concept 31, 11.5 and 13; package 6) with a fake clock: the
 * window from the current half hour in the device's zone, at most 24 hours, loaded in pieces as
 * the grid scrolls; a tap chooses, «Frühere/Spätere Sendung» go by programme; a programme that
 * ends while the guide is shown; a clock change; no data, no right, no answer.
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
    private var gate: CompletableDeferred<Unit>? = null

    private val source = LiveGuideSource { from, hours ->
        asked += from to hours
        gate?.await()
        refuse ?: ApiResult.Ok(
            LiveGuide(
                channels.map { c ->
                    val until = from.plus(Duration.ofHours(hours.toLong()))
                    LiveGuideChannel(c.id, programmes[c.id].orEmpty().filter { it.end.toInstant() > from && it.start.toInstant() < until })
                },
            ),
        )
    }

    private val channels = listOf(channel(3, "Das Erste", 1), channel(5, "ZDF", 2), channel(9, "Phoenix", 4))

    private fun p(title: String, start: String, end: String) =
        LiveProgramme(Instant.parse(start).atOffset(ZoneOffset.UTC), Instant.parse(end).atOffset(ZoneOffset.UTC), title)

    private fun vm() = LiveTvGuideViewModel(source, clock = { now }, zone = { zone })

    private fun LiveTvGuideUi.title() = chosen?.programme?.title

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
        assertEquals(ui.from.plus(Duration.ofHours(6)), ui.until)
        assertEquals(1, ui.row)
        assertEquals("Show", ui.title())
        assertEquals(listOf(3L, 5L, 9L), ui.rows.map { it.channel.id })
        // A channel without programmes is «Keine Programmdaten», the guide still shows.
        assertTrue(ui.rows[2].noData)
    }

    @Test
    fun aTapChoosesAndTheButtonsGoByProgramme() = runTest(dispatcher) {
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
        // At the first cell «Frühere Sendung» changes nothing.
        vm.step(-1)
        vm.step(-1)
        assertEquals("Krimi", vm.ui.value.title())
        // A tap on ZDF at 22:15: the programme there; on the one running now: the moment «jetzt».
        vm.choose(1, Instant.parse("2026-12-11T21:15:00Z"))
        assertEquals("Spätnews", vm.ui.value.title())
        assertEquals(1, vm.ui.value.row)
        vm.choose(1, Instant.parse("2026-12-11T19:30:00Z"))
        assertEquals("Show", vm.ui.value.title())
        assertEquals(now, vm.ui.value.time)
        // A gap is a cell, too («Keine Angabe»).
        vm.choose(1, Instant.parse("2026-12-11T22:00:00Z"))
        assertEquals(null, vm.ui.value.chosen?.programme)
        // A channel without data: the one cell of its row.
        vm.choose(2, Instant.parse("2026-12-11T20:00:00Z"))
        assertTrue(vm.ui.value.chosenRow!!.noData)
    }

    @Test
    fun scrollingNearTheEndLoadsTheNextPieceAndNeverBeyond24Hours() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Nacht", "2026-12-11T19:30:00Z", "2026-12-12T19:30:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        val from = vm.ui.value.from
        assertEquals(1, asked.size)
        // The right edge two hours in: far from the end of the first six hours.
        vm.seen(from.plus(Duration.ofHours(2)))
        runCurrent()
        assertEquals(1, asked.size)
        vm.seen(from.plus(Duration.ofHours(4)))
        runCurrent()
        assertEquals(listOf(from to 6, from.plus(Duration.ofHours(6)) to 6), asked)
        assertEquals(from.plus(Duration.ofHours(12)), vm.ui.value.until)
        // Scrolling back loads nothing.
        vm.seen(from.plus(Duration.ofHours(1)))
        runCurrent()
        assertEquals(2, asked.size)
        vm.seen(from.plus(Duration.ofHours(23)))
        runCurrent()
        assertEquals(4, asked.size)
        assertEquals(vm.ui.value.end, vm.ui.value.until)
        vm.seen(from.plus(Duration.ofHours(30)))
        runCurrent()
        assertEquals(4, asked.size)
    }

    @Test
    fun theProgrammeThatEndsWhileTheGuideIsShownGivesWayAndTheLineMoves() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T19:50:00Z"), p("Talk", "2026-12-11T19:50:00Z", "2026-12-11T21:00:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals("Krimi", vm.ui.value.title())
        now = Instant.parse("2026-12-11T19:51:00Z")
        vm.tick()
        assertEquals(now, vm.ui.value.now)
        assertEquals("Talk", vm.ui.value.title())
        // A later programme stays chosen while the clock moves.
        vm.step(1)
        val chosen = vm.ui.value.time
        now = Instant.parse("2026-12-11T19:52:00Z")
        vm.tick()
        assertEquals(chosen, vm.ui.value.time)
    }

    @Test
    fun aChangedZoneShowsOnTheNextTick() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        zone = ZoneId.of("Europe/London")
        vm.tick()
        assertEquals(zone, vm.ui.value.zone)
        assertEquals("19:30", local(vm.ui.value.from))
    }

    @Test
    fun noDataNoRightAndNoAnswerSaySo() = runTest(dispatcher) {
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        assertEquals(GuideState.NoData, vm.ui.value.state)
        refuse = ApiResult.NotFound
        vm.retry()
        runCurrent()
        assertEquals(GuideState.NotAllowed, vm.ui.value.state)
        refuse = ApiResult.Offline
        vm.retry()
        runCurrent()
        assertEquals(GuideState.Failed, vm.ui.value.state)
        // «Nochmals» asks again from the start.
        refuse = null
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")))
        vm.retry()
        runCurrent()
        assertEquals("Krimi", vm.ui.value.title())
    }

    @Test
    fun aLaterPieceThatFailsKeepsWhatIsShownAndClosingStopsTheLoad() = runTest(dispatcher) {
        programmes = mapOf(3L to listOf(p("Krimi", "2026-12-11T19:15:00Z", "2026-12-11T20:45:00Z")))
        val vm = vm()
        vm.open(channels, channelId = 3)
        runCurrent()
        val from = vm.ui.value.from
        refuse = ApiResult.Offline
        vm.seen(from.plus(Duration.ofHours(5)))
        runCurrent()
        assertTrue(vm.ui.value.state is GuideState.Ready)
        assertEquals("Krimi", vm.ui.value.title())
        // A piece on its way when the guide closes is dropped.
        refuse = null
        gate = CompletableDeferred()
        vm.seen(from.plus(Duration.ofHours(6)))
        runCurrent()
        vm.close()
        gate?.complete(Unit)
        runCurrent()
        assertEquals(GuideState.Closed, vm.ui.value.state)
    }
}
