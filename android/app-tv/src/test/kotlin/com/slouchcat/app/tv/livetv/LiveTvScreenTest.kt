package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.audio.AudioForeground
import com.slouchcat.app.tv.browse.LibraryRoute
import com.slouchcat.app.tv.navigation.fitRailMedia
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.shell.Label
import com.slouchcat.app.tv.shell.RailEntry
import com.slouchcat.app.tv.shell.RailSection
import com.slouchcat.app.tv.shell.ShellTags
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.core.api.ApiResult
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.player.LiveGuideTimes
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.player.EngineFailure
import com.slouchcat.core.player.LivePauseAnswer
import com.slouchcat.core.player.LivePauseEnd
import com.slouchcat.core.player.LivePauseRefusal
import com.slouchcat.core.player.LivePauseState
import com.slouchcat.core.player.LivePauseWish
import com.slouchcat.core.player.LiveTvEvent
import com.slouchcat.core.player.testing.FakeLivePauseCalls
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CompletableDeferred
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext

/**
 * «Fernsehen» on the TV (concept 31, packages 1 and 3; rule 8): the rail entry only with
 * `liveTv` (K31-F-60), before the radio; it opens the page «Fernsehen» (concept 32, E-M17; its own
 * test is [LiveTvPageTest]), and OK on its start line plays that channel in full screen over its
 * stream address (K31-F-10); the hint after 1 s without picture, the name and «LIVE» for 4 s; Up and
 * Down switch the channel; Back closes the overlay first, then returns to the page and ends the
 * request, Back from the page leaves and releases the player; the messages
 * with «Nochmals» only where it helps; starting TV stops the radio; Play/Pause, «Pausiert», the lag
 * behind live, fast-forward to live and «Pause-Speicher voll» (package 7). The channel list over the
 * picture has its own test ([LiveTvListScreenTest]).
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveTvScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private val server = FakeLivePauseCalls()
    private var channels: ApiResult<LiveChannelList> = list(channel(3, "Das Erste", 1), channel(5, "ZDF", 2))

    private fun list(vararg channels: LiveChannel) = ApiResult.Ok(LiveChannelList(channels = channels.toList(), groups = emptyList()))

    private fun channel(id: Long, name: String, number: Int) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList())

    private var asked = 0

    /** Holds the channel list back until it completes. */
    private var gate: CompletableDeferred<Unit>? = null
    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = {
            LiveChannels {
                asked++
                gate?.await()
                channels
            }
        },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        pauses = { server },
    )
    private val radio = FakeRadio()

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    /** A profile without a recording folder (concept 32, E-M9): the TV as before, no area, no record button. */
    private val noRecordings = com.slouchcat.core.browse.testing.FakeRecordings(
        storageAnswer = com.slouchcat.core.api.ApiResult.Ok(
            com.slouchcat.core.browse.testing.recordingStorage(com.slouchcat.core.api.generated.models.LiveRecordingFolderState.LiveRecordingFolderStateUnset),
        ),
    )

    private fun open(liveTv: Boolean = true) {
        val auth = FakeAuth().apply { if (liveTv) info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = radio, recordings = noRecordings) }, features = features, auth = auth)
    }

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun entry(key: String) = compose.onAllNodes(hasTestTag(ShellTags.entry(key))).fetchSemanticsNodes()

    /**
     * The rail entry opens the page «Fernsehen» (E-M2, E-M17); with [picture] OK on its start line
     * (the channel watched last, else the first) opens the live picture.
     */
    private fun openTv(picture: Boolean = true) {
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle(FRAME)
        if (!picture) return
        compose.onNode(hasTestTag(LiveTvPageKeys.PAGE)).assertExists()
        remote.ok()
        idle(FRAME)
    }

    @Test
    fun withoutTheRightThereIsNoEntry() {
        open(liveTv = false)
        pages.waitFor(s(R.string.app_radio_title))
        assertTrue(entry(LiveTvFeature.LIVE_TV).isEmpty())
        assertEquals(0, asked)
    }

    @Test
    fun theEntrySitsBeforeTheRadioAndPlaysTheFirstChannel() {
        open()
        pages.waitFor(s(R.string.nav_liveTv))
        val tv = entry(LiveTvFeature.LIVE_TV).single().boundsInRoot.top
        val station = entry(AudioFeature.RADIO).single().boundsInRoot.top
        assertTrue("TV $tv above the radio $station", tv < station)
        openTv()
        // The first channel of the list, over the stream of the own server (bearer by the shared client).
        assertEquals(listOf("$STREAM/3/stream?prev=5&next=5"), player.opens)
        // No picture for a second: «Sender wird geladen».
        idle(LOADING_MS)
        pages.waitFor(s(R.string.liveTv_loading))
        player.picture()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertIsDisplayed()
        // Back while the overlay shows closes only the overlay; the page and its request stay.
        remote.back()
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertDoesNotExist()
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertExists()
        assertTrue(!player.released)
        pages.waitFor("Das Erste")
        remote.assertFocused("Das Erste")
        // Up switches to the next channel at once and shows it at once, Down back (6.4, 11.5).
        remote.up()
        idle(FRAME)
        assertEquals("$STREAM/5/stream?prev=3&next=3", player.opens.last())
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertIsDisplayed()
        pages.waitFor("ZDF")
        remote.assertFocused("ZDF")
        remote.down()
        idle(FRAME)
        assertEquals(3, player.opens.size)
        assertEquals(2, player.stops)
        player.picture()
        idle(FRAME)
        // Right shows the overlay again.
        idle(OVERLAY_MS)
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertDoesNotExist()
        remote.right()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertIsDisplayed()
        remote.back()
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertDoesNotExist()
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertExists()
        // The next Back leaves the picture for the page «Fernsehen» (E-M17); that ends the request.
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertDoesNotExist()
        compose.onNode(hasTestTag(LiveTvPageKeys.PAGE)).assertExists()
        assertEquals(listOf("stop", "background"), player.calls.takeLast(2))
        assertTrue(!player.released)
        remote.assertFocused("Das Erste")
        // Back from the page leaves «Fernsehen» (E-M18); the player goes with it.
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvPageKeys.PAGE)).assertDoesNotExist()
        assertTrue(player.released)
    }

    @Test
    fun theOverlayGoesAfterFourSecondsAndInfoBringsItBack() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertExists()
        idle(OVERLAY_MS)
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertDoesNotExist()
        remote.press(Key.Info)
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertExists()
        idle(OVERLAY_MS)
        // Without the overlay Back leaves at once.
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertDoesNotExist()
    }

    @Test
    fun aProfileWithoutTheRightGetsItsMessageWithoutRetry() {
        channels = ApiResult.NotFound
        open()
        openTv(picture = false)
        pages.waitFor(s(R.string.liveTv_notAllowed))
        remote.assertFocused(s(R.string.common_back))
        remote.assertEveryControlReachable(pages.page)
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasText(s(R.string.liveTv_retry))).fetchSemanticsNodes().isEmpty())
        assertTrue(player.opens.isEmpty())
        remote.ok()
        idle(FRAME)
        compose.onAllNodes(androidx.compose.ui.test.hasText(s(R.string.liveTv_notAllowed))).fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }
        // «Zurück» left the page «Fernsehen» (E-M18).
        pages.waitFor(s(R.string.nav_liveTv))
        assertTrue(entry(LiveTvFeature.LIVE_TV).isNotEmpty())
    }

    @Test
    fun whileTheListLoadsTheHintComesAfterASecondAndBackLeaves() {
        gate = CompletableDeferred()
        open()
        // The page «Fernsehen» is a page of the shell now (E-M17): its transition takes frames, so the
        // clock is held while OK opens it and the second of the hint is counted from the press.
        pages.waitFor(s(R.string.nav_liveTv))
        remote.left()
        remote.up(MAX_RAIL)
        // Bounded (H-14 of the review of 7c): a rail without the entry fails here instead of hanging.
        repeat(MAX_RAIL) { if (!remote.focusedLabel().contains(s(R.string.nav_liveTv))) remote.down() }
        remote.assertFocused(s(R.string.nav_liveTv))
        compose.mainClock.autoAdvance = false
        compose.onRoot().performKeyInput { pressKey(Key.DirectionCenter) }
        compose.mainClock.advanceTimeBy(LOADING_MS / 2)
        compose.onNode(hasTestTag(LiveTvPageKeys.PAGE)).assertExists()
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasText(s(R.string.liveTv_loading))).fetchSemanticsNodes().isEmpty())
        compose.mainClock.advanceTimeBy(LOADING_MS)
        compose.mainClock.autoAdvance = true
        pages.waitFor(s(R.string.liveTv_loading))
        remote.assertFocused(s(R.string.liveTv_title))
        remote.back()
        idle(FRAME)
        pages.waitFor(s(R.string.nav_liveTv))
        assertTrue(player.opens.isEmpty())
    }

    @Test
    fun theTestModeSaysSoWithoutRetry() {
        open()
        openTv()
        player.fail(409, "sandbox")
        idle(FRAME)
        pages.waitFor(s(R.string.errors_code_sandbox))
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasText(s(R.string.liveTv_slotsBusy))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasText(s(R.string.liveTv_retry))).fetchSemanticsNodes().isEmpty())
        remote.assertFocused(s(R.string.common_back))
    }

    @Test
    fun noChannelSaysSo() {
        channels = list()
        open()
        openTv(picture = false)
        pages.waitFor(s(R.string.liveTv_noChannelHere))
        assertTrue(player.opens.isEmpty())
    }

    @Test
    fun aDisturbedStartOffersRetryAndRetryPlays() {
        channels = ApiResult.Offline
        open()
        openTv(picture = false)
        pages.waitFor(s(R.string.liveTv_disturbed))
        remote.assertFocused(s(R.string.liveTv_retry))
        remote.assertEveryControlReachable(pages.page)
        channels = list(channel(5, "ZDF", 2))
        remote.ok()
        idle(FRAME)
        // The page asks for no reception (E-M2); OK on the line opens the picture.
        assertTrue(player.opens.isEmpty())
        remote.assertFocused("ZDF")
        remote.ok()
        idle(FRAME)
        assertEquals(listOf("$STREAM/5/stream"), player.opens)
        player.picture()
        idle(FRAME)
        pages.waitFor("ZDF")
    }

    @Test
    fun aRefusedStreamShowsTheLimitWithoutRetry() {
        open()
        openTv()
        player.fail(409, "stream_limit_reached")
        idle(FRAME)
        pages.waitFor(s(R.string.player_streamLimit_title))
        remote.assertFocused(s(R.string.common_back))
        idle(10 * 60_000L)
        assertEquals(1, player.opens.size)
    }

    @Test
    fun aStreamTheDeviceCannotPlayShowsItsMessageWithoutRetry() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        player.emit(LiveTvEvent.Failed(EngineFailure.VideoDecoder))
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_notPlayable))
        remote.assertFocused(s(R.string.common_back))
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasText(s(R.string.liveTv_retry))).fetchSemanticsNodes().isEmpty())
        idle(10 * 60_000L)
        assertEquals(1, player.opens.size)
    }

    @Test
    @Config(qualifiers = WIDE_TV)
    fun theMessageAndThePictureHoldAtASecondWidth() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        pages.waitFor("Das Erste")
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertIsDisplayed()
        remote.assertFocused("Das Erste")
        player.fail(403, "watch_limit_reached")
        idle(FRAME)
        pages.waitFor(s(R.string.player_watchLimit_title))
        remote.assertEveryControlReachable()
    }

    @Test
    fun startingTvStopsTheRadio() {
        open()
        pages.openRail(s(R.string.app_radio_title))
        pages.waitFor("Radio 2")
        remote.ok()
        audio.engine.ready()
        idle(FRAME)
        assertTrue(audio.radio.calls.none { it.startsWith("end:") })
        openTv()
        idle(FRAME)
        assertTrue(audio.radio.calls.toString(), audio.radio.calls.any { it.startsWith("end:") })
    }

    @Test
    fun anotherInputOfTheTvEndsTheRequestAndTheReturnStartsAgain() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        // The same signal that sends the radio away (AudioForeground, review m-7).
        val output = audio.feature.audioOf(pages.graph, compose.activity).lifecycle
        output.onHdmi(plugged = false)
        idle(AudioForeground.GRACE_MS + FRAME)
        assertEquals(listOf("open", "stop", "background"), player.calls)
        output.onHdmi(plugged = true)
        idle(FRAME)
        assertEquals(listOf("open", "stop", "background", "open"), player.calls)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertExists()
    }

    private fun shows(text: String) = compose.onAllNodes(androidx.compose.ui.test.hasText(text), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    @Test
    fun playPausePausesThePictureBehindLiveAndFastForwardGoesLive() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        assertTrue(shows(s(R.string.liveTv_live)))
        // Pause: one press (K31-F-50); the overlay says so and stays.
        server.behindMs = 252_000
        remote.press(Key.MediaPlayPause)
        idle(FRAME)
        assertEquals(listOf("open", "pause"), player.calls)
        assertEquals(listOf(LivePauseWish.Paused), server.wishes)
        idle(OVERLAY_MS + 1_000)
        pages.waitFor(s(R.string.liveTv_paused))
        assertTrue(!shows(s(R.string.liveTv_live)))
        // Play: on behind live, the lag of the server's answer instead of «LIVE».
        remote.press(Key.MediaPlay)
        idle(FRAME)
        assertEquals(listOf("open", "pause", "resume"), player.calls)
        assertEquals(LivePauseWish.Playing, server.wishes.last())
        pages.waitFor(s(R.string.liveTv_behindLive, "4:12"))
        assertTrue(!shows(s(R.string.liveTv_paused)))
        // Up and Down, the list and Back still work as before; fast-forward: to live (one press).
        remote.press(Key.MediaFastForward)
        idle(FRAME)
        assertEquals(LivePauseWish.Live, server.wishes.last())
        assertEquals(listOf("open", "pause", "resume", "stop", "open"), player.calls)
        player.picture()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_live))
        assertTrue(!shows(s(R.string.liveTv_behindLive, "4:12")))
        remote.assertFocused("Das Erste")
    }

    /** N2: another app took the sound: Play plays the picture on live, Pause leaves it standing; the server is asked for nothing. */
    @Test
    fun aPictureTheSystemSilencedPlaysOnWithoutAPauseOnTheServer() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        player.pause(true)
        idle(FRAME)
        remote.press(Key.MediaPause)
        idle(FRAME)
        remote.press(Key.MediaPlay)
        idle(FRAME)
        assertEquals(listOf("open", "resume"), player.calls)
        assertTrue(server.calls.isEmpty())
        assertTrue(!shows(s(R.string.liveTv_paused)))
        // Silenced once more, Play/Pause plays it on as well.
        player.pause(true)
        idle(FRAME)
        remote.press(Key.MediaPlayPause)
        idle(FRAME)
        assertEquals(listOf("open", "resume", "resume"), player.calls)
        assertTrue(server.calls.isEmpty())
        pages.waitFor(s(R.string.liveTv_live))
    }

    @Test
    fun aRefusedPauseSaysWhyAndThePicturePlaysOnLive() {
        server.answer = { LivePauseAnswer.Refused(LivePauseRefusal.Limit) }
        open()
        openTv()
        player.picture()
        idle(FRAME)
        remote.press(Key.MediaPlayPause)
        idle(FRAME)
        assertEquals(listOf("open", "pause", "resume"), player.calls)
        pages.waitFor(s(R.string.liveTv_pauseRefused_limit))
        pages.waitFor(s(R.string.liveTv_live))
        assertTrue(!shows(s(R.string.liveTv_paused)))
        remote.assertFocused("Das Erste")
    }

    @Test
    fun aFullPauseStoreSaysSoAndAfterItsKeptPartTheChannelIsLiveAgain() {
        server.answer = { wish -> LivePauseAnswer.Held(if (wish == LivePauseWish.Paused) LivePauseState.Paused else LivePauseState.Behind, 90_000, LivePauseEnd.Full) }
        open()
        openTv()
        player.picture()
        idle(FRAME)
        remote.press(Key.MediaPause)
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_pauseBufferFull))
        pages.waitFor(s(R.string.liveTv_paused))
        remote.press(Key.MediaPlayPause)
        idle(FRAME)
        assertEquals(listOf("open", "pause", "resume"), player.calls)
        // The kept part played: the stream ends, the next one is live, with the hint.
        player.end()
        idle(FRAME)
        assertEquals(listOf("open", "pause", "resume", "stop", "open"), player.calls)
        player.answered(0)
        player.picture()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_pauseToLive))
        pages.waitFor(s(R.string.liveTv_live))
        assertTrue(!shows(s(R.string.liveTv_pauseBufferFull)))
        // Back leaves the picture; that ends the request (E-M17), leaving the page releases the player.
        remote.back()
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertDoesNotExist()
        assertEquals(listOf("stop", "background"), player.calls.takeLast(2))
        remote.back()
        idle(FRAME)
        assertTrue(player.released)
    }

    @Test
    fun leavingInAPauseEndsItOnTheServer() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        remote.press(Key.MediaPlayPause)
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_paused))
        remote.back()
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertDoesNotExist()
        assertEquals(LivePauseWish.Live, server.wishes.last())
    }

    @Test
    @Config(qualifiers = WIDE_TV)
    fun thePauseHoldsAtASecondWidth() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        server.behindMs = 60_000
        remote.press(Key.MediaPlayPause)
        idle(1_100)
        pages.waitFor(s(R.string.liveTv_paused))
        pages.waitFor(s(R.string.liveTv_behindLive, "1:01"))
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertIsDisplayed()
        remote.assertFocused("Das Erste")
        remote.assertEveryControlReachable()
    }

    private fun brief(title: String, start: Instant, end: Instant) =
        LiveProgrammeBrief(title, start.atOffset(ZoneOffset.UTC), end.atOffset(ZoneOffset.UTC))

    private fun time(at: Instant) = LiveGuideTimes.time(at, ZoneId.systemDefault(), compose.activity.resources.configuration.locales[0])

    /**
     * The frame of the video player (decision of 15 December 2026, variant A, «Nur Aussehen»): the
     * programme now below the name, «Endet um» beside the time, the course between start and end,
     * «Danach» at the bottom; nothing in it takes the focus or acts, the picture keeps the focus.
     */
    @Test
    fun theOverlayWearsTheFrameOfTheVideoPlayerAndTakesNoFocus() {
        val now = Instant.now()
        val start = now.minus(Duration.ofMinutes(20))
        val end = now.plus(Duration.ofMinutes(40))
        val later = end.plus(Duration.ofMinutes(90))
        channels = list(channel(3, "Das Erste", 1).copy(now = brief("Tagesschau", start, end), next = brief("Krimi", end, later)), channel(5, "ZDF", 2))
        open()
        openTv()
        player.picture()
        idle(FRAME)
        val frame = hasAnyAncestor(hasTestTag(LiveTvKeys.OVERLAY))
        val separator = s(R.string.format_separator)
        compose.onNode(hasText(s(R.string.liveTv_now) + separator + "Tagesschau") and frame, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.tv_player_endsAt, time(end))) and frame, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasText(time(start)) and frame, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasText(time(end)) and frame, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.liveTv_next) + separator + time(end) + separator + "Krimi") and frame, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasContentDescription(s(R.string.liveTv_progress, "Tagesschau")) and frame, useUnmergedTree = true).assertIsDisplayed()
        // No button, nothing focusable, no seeking: the keys of 11.5 stay the only way to act.
        val acting = SemanticsMatcher("acts or takes the focus") { node ->
            SemanticsProperties.Focused in node.config || SemanticsActions.OnClick in node.config || SemanticsActions.SetProgress in node.config
        }
        assertTrue(compose.onAllNodes(acting and frame, useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        remote.assertFocused("Das Erste")
        // Behind live the course shows where the picture stands: short of the live edge.
        server.behindMs = 252_000
        remote.press(Key.MediaPlayPause)
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_paused))
        val course = compose.onNode(hasContentDescription(s(R.string.liveTv_progress, "Tagesschau")) and frame, useUnmergedTree = true)
            .fetchSemanticsNode().config[SemanticsProperties.ProgressBarRangeInfo].current
        val edge = Duration.between(start, Instant.now()).toMillis().toFloat() / Duration.between(start, end).toMillis()
        assertTrue("course $course, edge $edge", course < edge - 0.05f)
        remote.assertFocused("Das Erste")
    }

    /** 11.5: while the channel list lies over the picture the overlay steps back; closing the list brings it back. */
    @Test
    fun theOverlayStepsBackWhileTheListIsOpen() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertIsDisplayed()
        remote.ok()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvListKeys.PANEL)).assertExists()
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertDoesNotExist()
        assertTrue(!shows(s(R.string.liveTv_live)))
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvListKeys.PANEL)).assertDoesNotExist()
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertIsDisplayed()
        remote.assertFocused("Das Erste")
    }

    /** The direct entry covers nothing of the overlay; the line of the state is one live region, there also when empty. */
    @Test
    fun theDirectEntryCoversNothingAndThePauseIsAnnounced() {
        channels = list(channel(3, "Das Erste", 1), channel(5, "ZDF", 2), channel(7, "Sport", 12))
        open()
        openTv()
        player.picture()
        idle(FRAME)
        val frame = hasAnyAncestor(hasTestTag(LiveTvKeys.OVERLAY))
        val region = SemanticsMatcher.keyIsDefined(SemanticsProperties.LiveRegion) and frame
        assertEquals(1, compose.onAllNodes(region, useUnmergedTree = true).fetchSemanticsNodes().size)
        remote.press(Key.One)
        idle(FRAME)
        val digits = compose.onNode(hasTestTag(LiveTvKeys.DIGITS)).fetchSemanticsNode().boundsInRoot
        val texts = compose.onAllNodes(SemanticsMatcher.keyIsDefined(SemanticsProperties.Text) and frame, useUnmergedTree = true).fetchSemanticsNodes()
        assertTrue(texts.isNotEmpty())
        for (text in texts) assertTrue("digits $digits over ${text.config[SemanticsProperties.Text]} ${text.boundsInRoot}", !digits.overlaps(text.boundsInRoot))
        remote.ok()
        idle(FRAME)
        player.picture()
        idle(FRAME)
        remote.press(Key.MediaPlayPause)
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_paused))
        // The merged node says what TalkBack announces.
        val announced = compose.onAllNodes(region).fetchSemanticsNodes()
        assertEquals(1, announced.size)
        assertTrue(announced.single().config[SemanticsProperties.Text].any { it.text == s(R.string.liveTv_paused) })
    }

    /** Without programme data the bottom line says so, and the clock has no «Endet um». */
    @Test
    fun withoutDataTheOverlaySaysSo() {
        open()
        openTv()
        player.picture()
        idle(FRAME)
        val frame = hasAnyAncestor(hasTestTag(LiveTvKeys.OVERLAY))
        compose.onNode(hasText(s(R.string.liveTv_noGuide)) and frame, useUnmergedTree = true).assertIsDisplayed()
        assertTrue(compose.onAllNodes(hasTestTag(LiveTvProgrammeKeys.PROGRESS) and frame, useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
    }

    @Test
    fun theRailGivesAPlaceOfALibraryToTheEntry() {
        // TvNavHost: the capacity reserves one place for the radio; «Fernsehen» takes one more library's.
        fun item(key: String, order: Int, route: Any) =
            RailEntry(key, RailSection.Media, order, Label.Plain(key), SlouchcatIcon.Tv.vector, route, isCurrent = { false })
        val libraries = (1..6).map { item("library-$it", 10 + it, LibraryRoute(it.toLong())) }
        val radioEntry = item(AudioFeature.RADIO, AudioFeature.RADIO_ORDER, com.slouchcat.app.tv.browse.RadioRoute)
        val tvEntry = item(LiveTvFeature.LIVE_TV, LiveTvFeature.ORDER, com.slouchcat.app.tv.browse.LiveTvRoute())
        assertEquals(libraries.take(5) + radioEntry, fitRailMedia(libraries + radioEntry, capacity = 5))
        assertEquals(libraries.take(4) + tvEntry + radioEntry, fitRailMedia(libraries + radioEntry + tvEntry, capacity = 5))
        // At least one library stays.
        assertEquals(libraries.take(1) + tvEntry + radioEntry, fitRailMedia(libraries + radioEntry + tvEntry, capacity = 1))
        // «Aufnahmen» (W-4 of the review of 7c) takes the place of one more library, between «Fernsehen» and the radio.
        val recordingsEntry = item(LiveTvFeature.RECORDINGS, LiveTvFeature.RECORDINGS_ORDER, com.slouchcat.app.tv.browse.RecordingsRoute)
        assertEquals(libraries.take(3) + tvEntry + recordingsEntry + radioEntry, fitRailMedia(libraries + radioEntry + recordingsEntry + tvEntry, capacity = 5))
        assertEquals(libraries.take(1) + tvEntry + recordingsEntry + radioEntry, fitRailMedia(libraries + recordingsEntry + radioEntry + tvEntry, capacity = 1))
    }

    private companion object {
        const val FRAME = 100L
        const val LOADING_MS = 1_000L
        const val MAX_RAIL = 14
        const val STREAM = "https://media.example.test/api/v1/live/channels"

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"
    }
}
