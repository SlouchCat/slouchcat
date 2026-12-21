package com.slouchcat.app.mobile.livetv

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGroup
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveUnplayable
import com.slouchcat.core.player.LiveAudioTrack
import com.slouchcat.core.player.LiveFavorites
import com.slouchcat.core.player.LivePauseWish
import com.slouchcat.core.player.LiveTvError
import com.slouchcat.core.player.testing.FakeLivePauseCalls
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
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
import java.time.Instant
import java.time.ZoneOffset

/**
 * «Fernsehen» on the phone (concept 31, packages 3 and 4): the request names the decoders of the
 * phone; it runs only while the app is in front (20.1, 12.2); a refusal without «Nochmals» is not
 * asked again on the return; a channel the server marks `unplayable` is never asked for; the
 * channel watched last first (B.13); the chosen group is the ring. Pause, resume and live go to the
 * controller; a pause holds only while the app is visible (12.2).
 *
 * A picture starts the rule «Abstand zu Live» without end: every test that shows one sends the page
 * to the background before `runTest` ends.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTvViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val player = FakeLiveTvPlayer()
    private val answer = CompletableDeferred<ApiResult<LiveChannelList>>()
    private val remembered = MemoryLastChannel()

    private class MemoryLastChannel(var id: Long? = null) : LastLiveChannel {
        val written = mutableListOf<Long>()

        override suspend fun read() = id

        override suspend fun write(channelId: Long) {
            written += channelId
            id = channelId
        }
    }

    /** The answers of `putLiveFavorite` and `deleteLiveFavorite`, and what was asked. */
    private val starred = mutableListOf<Pair<Long, Boolean>>()
    private var starAnswer: ApiResult<Unit> = ApiResult.Ok(Unit)
    private var gate: CompletableDeferred<Unit>? = null
    private val server = FakeLivePauseCalls()
    private val stars = LiveFavorites { id, on ->
        starred += id to on
        gate?.await()
        starAnswer
    }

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
        codecs = { "h264,aac" },
        last = remembered,
        favorites = stars,
        pauses = server,
    ).also { runCurrent() }

    private fun list(vararg channels: com.slouchcat.core.api.generated.models.LiveChannel = arrayOf(channel(3, "Das Erste", 1)), groups: List<LiveGroup> = groupsOf(channels.toList())) =
        ApiResult.Ok(LiveChannelList(channels = channels.toList(), groups = groups))

    private val news = arrayOf(channel(3, "Das Erste", 1, HAUPT), channel(5, "ZDF", 2, HAUPT), channel(7, "n-tv", 3, NEWS), channel(9, "Phoenix", 4, NEWS))

    @Test
    fun theRequestNamesTheDecodersOfThePhone() = runTest(dispatcher) {
        answer.complete(list(channel(5, "ZDF", 2), channel(3, "Das Erste", 1)))
        // E-M2 (concept 32): nothing starts on opening; the tap on a line starts the channel.
        vm().play(3)
        runCurrent()
        // The ring by number, though the smallest came second.
        assertEquals("https://server.test/api/v1/live/channels/3/stream?prev=5&next=5&codecs=h264%2Caac", player.opens.single())
    }

    @Test
    fun leavingBeforeTheListAnswersStartsNothingUntilTheReturn() = runTest(dispatcher) {
        val vm = vm()
        vm.onBackground()
        answer.complete(list())
        runCurrent()
        assertTrue(player.opens.isEmpty())
        vm.onForeground()
        runCurrent()
        // E-M2 (concept 32): the return to the list alone opens no request either.
        assertTrue(player.opens.isEmpty())
        vm.play(3)
        runCurrent()
        assertEquals(1, player.opens.size)
        vm.onForeground()
        runCurrent()
        assertEquals(1, player.opens.size)
    }

    @Test
    fun theBackgroundEndsTheRequestAndGivesTheDecodersBack() = runTest(dispatcher) {
        answer.complete(list())
        val vm = vm()
        // E-M2 (concept 32): nothing starts on opening; the tap on a line starts the channel.
        vm.play(3)
        runCurrent()
        player.picture()
        runCurrent()
        assertEquals(listOf(3L), remembered.written)
        vm.onBackground()
        runCurrent()
        assertEquals(listOf("open", "stop", "background"), player.calls)
        vm.onForeground()
        runCurrent()
        assertEquals(listOf("open", "stop", "background", "open"), player.calls)
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun aFinalRefusalIsNotAskedAgainOnTheReturn() = runTest(dispatcher) {
        answer.complete(list())
        val vm = vm()
        // E-M2 (concept 32): nothing starts on opening; the tap on a line starts the channel.
        vm.play(3)
        runCurrent()
        player.fail(415, "live_not_playable")
        runCurrent()
        assertEquals(LiveTvError.NotPlayable, vm.ui.value.live.error)
        vm.onBackground()
        vm.onForeground()
        advanceTimeBy(60_000)
        runCurrent()
        assertEquals(1, player.opens.size)
    }

    @Test
    fun busySlotsNameTheRunningChannelsAndAMessageWithRetryStartsAgainOnTheReturn() = runTest(dispatcher) {
        answer.complete(list(*news))
        val vm = vm()
        // E-M2 (concept 32): nothing starts on opening; the tap on a line starts the channel.
        vm.play(3)
        runCurrent()
        player.fail(409, "live_slots_busy", channels = listOf(7))
        runCurrent()
        assertEquals(listOf(7L), vm.ui.value.running.map { it.id })
        advanceTimeBy(61_000)
        runCurrent()
        assertEquals(LiveTvError.SlotsBusy, vm.ui.value.live.error)
        val asked = player.opens.size
        vm.onBackground()
        vm.onForeground()
        runCurrent()
        assertEquals(asked + 1, player.opens.size)
        assertEquals(null, vm.ui.value.live.error)
        // Watching along: the running channel plays at once.
        vm.play(7)
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun aChannelTheServerMarksUnplayableIsNeverAskedFor() = runTest(dispatcher) {
        answer.complete(list(channel(3, "Das Erste", 1), channel(5, "Pay TV", 2, unplayable = LiveUnplayable.DRM)))
        val vm = vm()
        // E-M2 (concept 32): nothing starts on opening; the tap on a line starts the channel.
        vm.play(3)
        runCurrent()
        vm.step(1)
        runCurrent()
        assertEquals(5L, vm.ui.value.live.channelId)
        assertEquals(LiveTvError.NotPlayable, vm.ui.value.live.error)
        assertEquals(1, player.opens.size)
    }

    @Test
    fun pauseResumeAndLiveReachThePlayer() = runTest(dispatcher) {
        answer.complete(list())
        val vm = vm()
        // E-M2 (concept 32): nothing starts on opening; the tap on a line starts the channel.
        vm.play(3)
        runCurrent()
        player.picture()
        runCurrent()
        vm.togglePause()
        runCurrent()
        assertTrue(vm.ui.value.live.paused)
        assertTrue(vm.ui.value.live.behind)
        vm.togglePause()
        runCurrent()
        assertTrue(!vm.ui.value.live.paused)
        assertTrue(vm.ui.value.live.behind)
        vm.live()
        runCurrent()
        assertTrue(!vm.ui.value.live.behind)
        assertEquals(listOf("open", "pause", "resume", "stop", "open"), player.calls)
        assertEquals(listOf(LivePauseWish.Paused, LivePauseWish.Playing, LivePauseWish.Live), server.wishes)
        vm.onBackground()
        runCurrent()
    }

    /** 12.2: on the phone a pause holds only while the app is visible; the return plays live. */
    @Test
    fun theBackgroundEndsThePauseAndTheReturnPlaysLive() = runTest(dispatcher) {
        answer.complete(list())
        val vm = vm()
        // E-M2 (concept 32): nothing starts on opening; the tap on a line starts the channel.
        vm.play(3)
        runCurrent()
        player.picture()
        runCurrent()
        vm.togglePause()
        runCurrent()
        vm.onBackground()
        runCurrent()
        assertTrue(!vm.ui.value.live.paused)
        assertEquals(listOf("open", "pause", "stop", "background"), player.calls)
        assertEquals(listOf(3L to LivePauseWish.Paused, 3L to LivePauseWish.Live), server.calls)
        vm.onForeground()
        runCurrent()
        assertEquals(listOf("open", "pause", "stop", "background", "open"), player.calls)
        assertTrue(!vm.ui.value.live.behind)
        assertEquals(3L, vm.ui.value.live.channelId)
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun aRememberedChannelIsMarkedAndTheChosenGroupIsTheRing() = runTest(dispatcher) {
        remembered.id = 9
        answer.complete(list(*news))
        val vm = vm()
        // E-M2 (concept 32): the channel watched last is marked, not started; a tap starts it.
        assertEquals(9L, vm.ui.value.remembered)
        assertTrue(player.opens.isEmpty())
        vm.play(9)
        runCurrent()
        assertEquals(9L, vm.ui.value.live.channelId)
        vm.chooseGroup(chip(NEWS))
        vm.step(1)
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        vm.step(1)
        runCurrent()
        assertEquals(9L, vm.ui.value.live.channelId)
        assertEquals(listOf(7L, 9L), vm.ui.value.shown.map { it.id })
    }

    @Test
    fun nowAndNextFollowTheBoundaryBesideThePicture() = runTest(dispatcher) {
        // 11.1: «Danach» of n-tv becomes «Jetzt» at 20:00; the list loads again, the channel, the group and the request stay.
        val base = Instant.parse("2026-12-11T19:55:00Z")
        fun brief(title: String, from: Long, to: Long) = LiveProgrammeBrief(title, base.plusSeconds(from * 60).atOffset(ZoneOffset.UTC), base.plusSeconds(to * 60).atOffset(ZoneOffset.UTC))
        val before = news.map { if (it.id == 7L) it.copy(now = brief("Nachrichten", -25, 5), next = brief("Reportage", 5, 35)) else it }
        val after = news.map { if (it.id == 7L) it.copy(now = brief("Reportage", 5, 35), next = brief("Börse", 35, 40)) else it }
        val answers = ArrayDeque(listOf<ApiResult<LiveChannelList>>(list(*before.toTypedArray()), list(*after.toTypedArray(), groups = groupsOf(after, listOf(HAUPT, NEWS.copy(name = "Nachrichten")))), ApiResult.Offline))
        val vm = LiveTvViewModel(
            channels = { answers.removeFirst() },
            player = player,
            streamUrl = { id -> "https://server.test/api/v1/live/channels/$id/stream" },
            sessionEvents = SessionEvents(),
            epoch = { 0L },
            clock = { testScheduler.currentTime },
            last = remembered,
            wallClock = { base.plusMillis(testScheduler.currentTime) },
            favorites = stars,
        )
        runCurrent()
        vm.chooseGroup(chip(NEWS))
        vm.play(7)
        runCurrent()
        player.picture()
        runCurrent()
        val calls = player.calls.toList()
        advanceTimeBy(6 * 60_000L)
        runCurrent()
        assertEquals(1, answers.size)
        assertEquals("Reportage", vm.ui.value.channel?.now?.title)
        assertEquals(7L, vm.ui.value.live.channelId)
        // Package 10: the operator renamed «News» meanwhile; the group (same id) stays chosen under its new name.
        assertEquals(LiveTvGroup.Named(NEWS.id, "Nachrichten"), vm.ui.value.group)
        assertEquals(listOf(7L, 9L), vm.ui.value.shown.map { it.id })
        assertEquals(calls, player.calls)
        // The next boundary (20:30) fails: what is shown stays.
        advanceTimeBy(31 * 60_000L)
        runCurrent()
        assertEquals(0, answers.size)
        assertEquals("Börse", vm.ui.value.channel?.next?.title)
        assertTrue(vm.ui.value.list is ChannelList.Ready)
        assertEquals(calls, player.calls)
        vm.onBackground()
        runCurrent()
    }

    /** In the background nothing plays and no list shows: no reload at the boundary until the return. */
    @Test
    fun theBackgroundHoldsTheReloadUntilTheReturn() = runTest(dispatcher) {
        val base = Instant.parse("2026-12-11T19:55:00Z")
        val now = LiveProgrammeBrief("Nachrichten", base.minusSeconds(60).atOffset(ZoneOffset.UTC), base.plusSeconds(60).atOffset(ZoneOffset.UTC))
        var asked = 0
        val vm = LiveTvViewModel(
            channels = { asked++; list(channel(3, "Das Erste", 1).copy(now = now)) },
            player = player,
            streamUrl = { id -> "https://server.test/api/v1/live/channels/$id/stream" },
            sessionEvents = SessionEvents(),
            epoch = { 0L },
            clock = { testScheduler.currentTime },
            wallClock = { base.plusMillis(testScheduler.currentTime) },
            favorites = stars,
        )
        runCurrent()
        // E-M2 (concept 32): nothing starts on opening; the tap on a line starts the channel.
        vm.play(3)
        runCurrent()
        vm.onBackground()
        advanceTimeBy(5 * 60_000L)
        runCurrent()
        assertEquals(1, asked)
        vm.listShown(true)
        vm.onForeground()
        runCurrent()
        // The channel starts again: not while it changes (K31-F-44), but with its first picture.
        assertEquals(1, asked)
        player.picture()
        runCurrent()
        assertEquals(2, asked)
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun theGroupsComeInTheServersOrderAndAChannelInTwoGroupsIsInEach() = runTest(dispatcher) {
        // Package 10: ZDF is in «Haupt» and in «News»; the server names «News» first and the app keeps that order.
        val both = arrayOf(channel(3, "Das Erste", 1, HAUPT), channel(5, "ZDF", 2, HAUPT, NEWS), channel(7, "n-tv", 3, NEWS))
        answer.complete(list(*both, groups = groupsOf(both.toList(), listOf(NEWS, HAUPT))))
        val vm = vm()
        assertEquals(listOf(LiveTvGroup.All, chip(NEWS), chip(HAUPT)), vm.ui.value.groups)
        vm.chooseGroup(chip(HAUPT))
        runCurrent()
        assertEquals(listOf(3L, 5L), vm.ui.value.shown.map { it.id })
        vm.chooseGroup(chip(NEWS))
        runCurrent()
        assertEquals(listOf(5L, 7L), vm.ui.value.shown.map { it.id })
        // The ring of «News» by number; prev and next of the request come from it.
        vm.play(5)
        runCurrent()
        assertEquals("https://server.test/api/v1/live/channels/5/stream?prev=7&next=7&codecs=h264%2Caac", player.opens.last())
        vm.step(1)
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        vm.step(1)
        runCurrent()
        assertEquals(5L, vm.ui.value.live.channelId)
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun aGroupOfTheServerKeepsItsOwnOrderInTheListAndTheRing() = runTest(dispatcher) {
        // Package 12: «News» is 9, 3, 7 and «Haupt» 5, 3, 9, not by number; Das Erste and Phoenix stand at
        // another place in each. 42 has no channel in the list and is passed over. «Alle» stays by number.
        val all = arrayOf(channel(3, "Das Erste", 1, HAUPT, NEWS), channel(5, "ZDF", 2, HAUPT), channel(7, "n-tv", 3, NEWS), channel(9, "Phoenix", 4, NEWS, HAUPT))
        answer.complete(list(*all, groups = groupsOf(all.toList(), channelOrder = mapOf(NEWS.id to listOf(9L, 3L, 7L, 42L), HAUPT.id to listOf(5L, 3L, 9L)))))
        val vm = vm()
        assertEquals(listOf(3L, 5L, 7L, 9L), vm.ui.value.shown.map { it.id })
        vm.chooseGroup(chip(NEWS))
        runCurrent()
        assertEquals(listOf(9L, 3L, 7L), vm.ui.value.shown.map { it.id })
        // prev and next of the request come from the ring in the server's order.
        vm.play(9)
        runCurrent()
        assertEquals("https://server.test/api/v1/live/channels/9/stream?prev=7&next=3&codecs=h264%2Caac", player.opens.last())
        vm.step(1)
        runCurrent()
        assertEquals(3L, vm.ui.value.live.channelId)
        assertEquals("https://server.test/api/v1/live/channels/3/stream?prev=9&next=7&codecs=h264%2Caac", player.opens.last())
        vm.step(1)
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        vm.step(1)
        runCurrent()
        assertEquals(9L, vm.ui.value.live.channelId)
        vm.chooseGroup(chip(HAUPT))
        runCurrent()
        assertEquals(listOf(5L, 3L, 9L), vm.ui.value.shown.map { it.id })
        vm.play(5)
        runCurrent()
        assertEquals("https://server.test/api/v1/live/channels/5/stream?prev=9&next=3&codecs=h264%2Caac", player.opens.last())
        vm.chooseGroup(LiveTvGroup.All)
        runCurrent()
        assertEquals(listOf(3L, 5L, 7L, 9L), vm.ui.value.shown.map { it.id })
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun aStarShowsAtOnceAndTheGroupFavoritesFollowsIt() = runTest(dispatcher) {
        answer.complete(list(*news))
        val vm = vm()
        // Without a star there is no «Favoriten» (B.30).
        assertEquals(listOf(LiveTvGroup.All, chip(HAUPT), chip(NEWS)), vm.ui.value.groups)
        gate = CompletableDeferred()
        vm.toggleFavorite(9)
        runCurrent()
        // Before the server answers.
        assertTrue(vm.ui.value.shown.single { it.id == 9L }.favorite)
        assertEquals(LiveTvGroup.Favorites, vm.ui.value.groups.first())
        gate?.complete(Unit)
        runCurrent()
        assertEquals(listOf(9L to true), starred)
        vm.chooseGroup(LiveTvGroup.Favorites)
        runCurrent()
        assertEquals(listOf(9L), vm.ui.value.shown.map { it.id })
        // The ring of the swipes is the favourites: one channel, it stays.
        vm.play(9)
        runCurrent()
        vm.step(1)
        runCurrent()
        assertEquals(9L, vm.ui.value.live.channelId)
        // The last star goes: the group stays chosen and is empty.
        vm.toggleFavorite(9)
        runCurrent()
        assertEquals(listOf(9L to true, 9L to false), starred)
        assertTrue(vm.ui.value.shown.isEmpty())
        assertEquals(LiveTvGroup.Favorites, vm.ui.value.groups.first())
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun aRefusedStarGoesBackWithAMessage() = runTest(dispatcher) {
        answer.complete(list(*news))
        val vm = vm()
        val messages = mutableListOf<LiveTvMessage>()
        backgroundScope.launch { vm.messages.collect { messages += it } }
        starAnswer = ApiResult.NotFound
        gate = CompletableDeferred()
        vm.toggleFavorite(5)
        runCurrent()
        assertTrue(vm.ui.value.shown.single { it.id == 5L }.favorite)
        // A second tap while the answer is out changes nothing.
        vm.toggleFavorite(5)
        gate?.complete(Unit)
        runCurrent()
        assertEquals(listOf(5L to true), starred)
        assertEquals(false, vm.ui.value.shown.single { it.id == 5L }.favorite)
        assertEquals(listOf<LiveTvMessage>(LiveTvMessage.FavoriteFailed("ZDF")), messages)
        starAnswer = ApiResult.Offline
        vm.toggleFavorite(5)
        runCurrent()
        assertEquals(LiveTvMessage.FavoriteFailed("ZDF"), messages.last())
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun theSoundTracksOfTheStreamAreTheChoice() = runTest(dispatcher) {
        answer.complete(list())
        val vm = vm()
        player.audio.value = listOf(LiveAudioTrack("de", null, 2, selected = true), LiveAudioTrack("en", null, 6))
        runCurrent()
        assertEquals(listOf("de", "en"), vm.ui.value.audio.map { it.language })
        vm.selectAudio(1)
        runCurrent()
        assertEquals(listOf(1), player.audioChoices)
        assertTrue(vm.ui.value.audio[1].selected)
        vm.onBackground()
        runCurrent()
    }
}
