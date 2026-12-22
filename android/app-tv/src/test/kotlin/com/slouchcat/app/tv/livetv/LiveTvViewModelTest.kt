package com.slouchcat.app.tv.livetv

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGroup
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.player.LiveAudioTrack
import com.slouchcat.core.player.LiveFavorites
import com.slouchcat.core.player.LiveTvError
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
 * «Fernsehen» (concept 31, packages 1 and 3): the request only while the app is in front; the
 * channel watched last first (B.13); the chosen group is the ring; the decoders in the request.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTvViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val player = FakeLiveTvPlayer()
    private val answer = CompletableDeferred<ApiResult<LiveChannelList>>()
    private val remembered = MemoryLastChannel()

    /** The answers of `putLiveFavorite` and `deleteLiveFavorite`, and what was asked. */
    private var starAnswer: ApiResult<Unit> = ApiResult.Ok(Unit)
    private val starred = mutableListOf<Pair<Long, Boolean>>()
    private val starGate = CompletableDeferred<Unit>().apply { complete(Unit) }
    private var gate = starGate
    private val stars = LiveFavorites { id, on ->
        starred += id to on
        gate.await()
        starAnswer
    }

    private class MemoryLastChannel(var id: Long? = null) : LastLiveChannel {
        val written = mutableListOf<Long>()

        override suspend fun read() = id

        override suspend fun write(channelId: Long) {
            written += channelId
            id = channelId
        }
    }

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    /** The ViewModel with the live picture open ([picture], E-M17): only then a reception starts. */
    private fun TestScope.vm(picture: Boolean = true) = LiveTvViewModel(
        channels = { answer.await() },
        player = player,
        streamUrl = { id -> "https://server.test/api/v1/live/channels/$id/stream" },
        sessionEvents = SessionEvents(),
        epoch = { 0L },
        clock = { testScheduler.currentTime },
        codecs = { "h264,aac" },
        last = remembered,
        favorites = stars,
    ).also {
        if (picture) it.openPicture()
        runCurrent()
    }

    private fun channels(vararg list: LiveChannel = arrayOf(channel(3, "Das Erste", 1)), groups: List<LiveGroup> = groupsOf(list.toList())) =
        ApiResult.Ok(LiveChannelList(channels = list.toList(), groups = groups))

    private fun channel(id: Long, name: String, number: Int, vararg groups: LiveGroup) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = groups.map(LiveGroup::id))

    private val news = arrayOf(channel(3, "Das Erste", 1, HAUPT), channel(5, "ZDF", 2, HAUPT), channel(7, "n-tv", 3, NEWS), channel(9, "Phoenix", 4, NEWS))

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

    @Test
    fun theChannelWatchedLastPlaysFirstElseTheSmallestNumber() = runTest(dispatcher) {
        // B.13: one channel by number 1 that came second in the answer still starts.
        answer.complete(channels(channel(5, "ZDF", 2), channel(3, "Das Erste", 1)))
        val vm = vm()
        assertEquals("https://server.test/api/v1/live/channels/3/stream?prev=5&next=5&codecs=h264%2Caac", player.opens.single())
        assertTrue(remembered.written.isEmpty())
        player.picture()
        runCurrent()
        assertEquals(listOf(3L), remembered.written)
        // The picture runs the rule «Abstand zu Live» without end: the page goes before runTest ends.
        vm.onBackground()
        runCurrent()
    }

    @Test
    fun aRememberedChannelStartsAndAnUnknownOneIsIgnored() = runTest(dispatcher) {
        remembered.id = 9
        answer.complete(channels(*news))
        assertEquals(9L, vm().ui.value.live.channelId)
        remembered.id = 42
        val again = LiveTvViewModel({ channels(*news) }, FakeLiveTvPlayer(), { "https://server.test/$it" }, SessionEvents(), { 0L }, { testScheduler.currentTime }, last = remembered, favorites = stars)
        again.openPicture()
        runCurrent()
        assertEquals(3L, again.ui.value.live.channelId)
    }

    /**
     * E-M2, E-M17: the page «Fernsehen» asks for no reception; a line chosen opens the picture with
     * its channel, closing it ends the request (the player stays for the next line), and the page
     * starts at the channel that ran ([LiveTvViewModel.lastSeen], [LiveTvViewModel.returned]).
     */
    @Test
    fun onlyTheOpenPicturePlaysAndClosingItEndsTheRequest() = runTest(dispatcher) {
        remembered.id = 5
        answer.complete(channels(*news))
        val vm = vm(picture = false)
        vm.pageShown(true)
        runCurrent()
        assertTrue(player.opens.isEmpty())
        assertEquals(5L, vm.lastSeen.value)
        // A return to the front on the page starts nothing either.
        vm.onForeground()
        runCurrent()
        assertTrue(player.opens.isEmpty())
        vm.choose(7)
        vm.openPicture()
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        player.picture()
        runCurrent()
        assertEquals(7L, vm.lastSeen.value)
        assertEquals(listOf(7L), remembered.written)
        vm.closePicture()
        runCurrent()
        assertEquals(listOf("open", "stop", "background"), player.calls)
        assertEquals(7L, vm.returned.value)
        assertTrue(!player.released)
        vm.returnTaken()
        assertEquals(null, vm.returned.value)
        // The next line: the picture opens with it, not with the channel before.
        vm.choose(9)
        vm.openPicture()
        runCurrent()
        assertEquals(9L, vm.ui.value.live.channelId)
        vm.closePicture()
        runCurrent()
    }

    /**
     * H-2 of the review of 7c: a second OK that comes after the picture opened is no choice; the
     * picture zapped on, and the return from the background plays the channel zapped to.
     */
    @Test
    fun aChoiceWhileThePictureIsOpenIsIgnored() = runTest(dispatcher) {
        answer.complete(channels(*news))
        val vm = vm()
        vm.choose(5)
        vm.play(7)
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        vm.onBackground()
        runCurrent()
        vm.onForeground()
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        vm.closePicture()
        runCurrent()
    }

    /** A picture closed by its own lifecycle first (onBackground) opens with the next line on its return to the front. */
    @Test
    fun aLineChosenAfterTheBackgroundPlaysOnTheReturn() = runTest(dispatcher) {
        answer.complete(channels(*news))
        val vm = vm()
        vm.onBackground()
        vm.closePicture()
        runCurrent()
        assertEquals(listOf("open", "stop", "background"), player.calls)
        vm.choose(9)
        vm.openPicture()
        runCurrent()
        assertEquals(1, player.opens.size)
        vm.onForeground()
        runCurrent()
        assertEquals(9L, vm.ui.value.live.channelId)
        vm.closePicture()
        runCurrent()
    }

    @Test
    fun theChosenGroupIsTheRingOfUpAndDown() = runTest(dispatcher) {
        answer.complete(channels(*news))
        val vm = vm()
        vm.chooseGroup(chip(NEWS))
        vm.play(7)
        runCurrent()
        assertEquals("https://server.test/api/v1/live/channels/7/stream?prev=9&next=9&codecs=h264%2Caac", player.opens.last())
        vm.step(+1, repeat = false)
        runCurrent()
        assertEquals(9L, vm.ui.value.live.channelId)
        vm.step(+1, repeat = false)
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        assertEquals(listOf(7L, 9L), vm.ui.value.shown.map { it.id })
        vm.chooseGroup(LiveTvGroup.All)
        vm.step(+1, repeat = false)
        runCurrent()
        assertEquals(9L, vm.ui.value.live.channelId)
    }

    @Test
    fun theReturnPlaysTheChannelZappedToLast() = runTest(dispatcher) {
        answer.complete(channels(*news))
        val vm = vm()
        vm.step(+1, repeat = false)
        runCurrent()
        vm.onBackground()
        runCurrent()
        assertEquals(null, vm.ui.value.live.channelId)
        vm.onForeground()
        runCurrent()
        assertEquals(5L, vm.ui.value.live.channelId)
    }

    @Test
    fun nowAndNextFollowTheBoundaryBesideThePicture() = runTest(dispatcher) {
        // 11.1: «Danach» of n-tv becomes «Jetzt» at 20:00; the list loads again, the channel, the group and the request stay.
        val base = Instant.parse("2026-12-11T19:55:00Z")
        fun brief(title: String, from: Long, to: Long) = LiveProgrammeBrief(title, base.plusSeconds(from * 60).atOffset(ZoneOffset.UTC), base.plusSeconds(to * 60).atOffset(ZoneOffset.UTC))
        val before = news.map { if (it.id == 7L) it.copy(now = brief("Nachrichten", -25, 5), next = brief("Reportage", 5, 35)) else it }
        val after = news.map { if (it.id == 7L) it.copy(now = brief("Reportage", 5, 35), next = brief("Börse", 35, 40)) else it }
        val answers = ArrayDeque(listOf<ApiResult<LiveChannelList>>(channels(*before.toTypedArray()), channels(*after.toTypedArray(), groups = groupsOf(after, listOf(HAUPT, NEWS.copy(name = "Nachrichten")))), ApiResult.Offline))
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

    @Test
    fun theGroupsComeInTheServersOrderAndAChannelInTwoGroupsIsInEach() = runTest(dispatcher) {
        // Package 10: ZDF is in «Haupt» and in «News»; the server names «News» first and the app keeps that order.
        val both = arrayOf(channel(3, "Das Erste", 1, HAUPT), channel(5, "ZDF", 2, HAUPT, NEWS), channel(7, "n-tv", 3, NEWS))
        answer.complete(channels(*both, groups = groupsOf(both.toList(), listOf(NEWS, HAUPT))))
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
        vm.step(+1, repeat = false)
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        vm.step(+1, repeat = false)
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
        answer.complete(channels(*all, groups = groupsOf(all.toList(), channelOrder = mapOf(NEWS.id to listOf(9L, 3L, 7L, 42L), HAUPT.id to listOf(5L, 3L, 9L)))))
        val vm = vm()
        assertEquals(listOf(3L, 5L, 7L, 9L), vm.ui.value.shown.map { it.id })
        vm.chooseGroup(chip(NEWS))
        runCurrent()
        assertEquals(listOf(9L, 3L, 7L), vm.ui.value.shown.map { it.id })
        // prev and next of the request come from the ring in the server's order.
        vm.play(9)
        runCurrent()
        assertEquals("https://server.test/api/v1/live/channels/9/stream?prev=7&next=3&codecs=h264%2Caac", player.opens.last())
        vm.step(+1, repeat = false)
        runCurrent()
        assertEquals(3L, vm.ui.value.live.channelId)
        assertEquals("https://server.test/api/v1/live/channels/3/stream?prev=9&next=7&codecs=h264%2Caac", player.opens.last())
        vm.step(+1, repeat = false)
        runCurrent()
        assertEquals(7L, vm.ui.value.live.channelId)
        vm.step(+1, repeat = false)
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
        answer.complete(channels(*news))
        val vm = vm()
        // Without a star there is no «Favoriten» (B.30).
        assertEquals(listOf(LiveTvGroup.All, chip(HAUPT), chip(NEWS)), vm.ui.value.groups)
        gate = CompletableDeferred()
        vm.toggleFavorite(9)
        runCurrent()
        // Before the server answers.
        assertTrue(vm.ui.value.shown.single { it.id == 9L }.favorite)
        assertEquals(LiveTvGroup.Favorites, vm.ui.value.groups.first())
        gate.complete(Unit)
        runCurrent()
        assertEquals(listOf(9L to true), starred)
        vm.chooseGroup(LiveTvGroup.Favorites)
        runCurrent()
        assertEquals(listOf(9L), vm.ui.value.shown.map { it.id })
        // The ring of up and down is the favourites: one channel, it stays.
        vm.play(9)
        runCurrent()
        vm.step(+1, repeat = false)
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
        answer.complete(channels(*news))
        val vm = vm()
        val messages = mutableListOf<LiveTvMessage>()
        backgroundScope.launch { vm.messages.collect { messages += it } }
        starAnswer = ApiResult.NotFound
        gate = CompletableDeferred()
        vm.toggleFavorite(5)
        runCurrent()
        assertTrue(vm.ui.value.shown.single { it.id == 5L }.favorite)
        // A second press while the answer is out changes nothing.
        vm.toggleFavorite(5)
        gate.complete(Unit)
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
        answer.complete(channels())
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
