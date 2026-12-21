package com.slouchcat.app.tv.livetv

import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyPress
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.recordings.RecordingTileKeys
import com.slouchcat.app.tv.recordings.RecordingsAreaKeys
import com.slouchcat.app.tv.recordings.RecordingsPageKeys
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveFavorites
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.testing.FakeLivePauseCalls
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext

/**
 * The corrections of the page «Fernsehen» after the review of 7c (W-1, W-2, W-4, H-1, H-8, H-10,
 * H-14): back from «Aufnahmen» the area and the marks are read again; back from the picture at a
 * channel far down the list its line is scrolled into view and focused; OK held on a line opens its
 * menu and sets no star; Info opens the guide; the guide with recordings over the page, and
 * «Aufnahmen» from the guide leaves it closed behind; a storage that does not answer says so with
 * «Erneut versuchen»; digits, Channel + and − and the button «Programmführer»; the second width.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveTvPageRoundTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private val now = Instant.now()
    private val running = LiveProgrammeBrief("Tagesschau", now.minus(Duration.ofMinutes(10)).atOffset(ZoneOffset.UTC), now.plus(Duration.ofMinutes(20)).atOffset(ZoneOffset.UTC))

    /** Forty channels: «Kanal 1» to «Kanal 40», numbers 1 to 40, so most lines lie far below the window. */
    private var channels: List<LiveChannel> = (1..CHANNELS).map { channel(it.toLong(), "Kanal $it", it) }
    private var remembered: Long? = 1
    private var channelReads = 0

    /** How long a read of the channels takes (a list that answers late). */
    private var channelWait = 0L

    private fun channel(id: Long, name: String, number: Int) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList(), now = running)

    private val last = object : LastLiveChannel {
        override suspend fun read() = remembered

        override suspend fun write(channelId: Long) {
            remembered = channelId
        }
    }

    private val starred = mutableListOf<Pair<Long, Boolean>>()

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = {
            LiveChannels {
                channelReads++
                if (channelWait > 0) kotlinx.coroutines.delay(channelWait)
                ApiResult.Ok(LiveChannelList(channels = channels, groups = emptyList()))
            }
        },
        codecs = { _, _ -> null },
        last = { last },
        background = EmptyCoroutineContext,
        pauses = { FakeLivePauseCalls() },
        favorites = { LiveFavorites { id, on -> starred += id to on; ApiResult.Ok(Unit) } },
        guide = {
            LiveGuideSource { _, _ -> ApiResult.Ok(LiveGuide(channels.map { LiveGuideChannel(it.id, listOf(LiveProgramme(running.start, running.end, it.name + " live"))) })) }
        },
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun open(recordings: FakeRecordings) {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle(FRAME)
        pages.waitFor("Kanal 1")
    }

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun focusedTag(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().any { it.config.getOrElse(SemanticsProperties.Focused) { false } }

    private val inPage = hasAnyAncestor(hasTestTag(LiveTvPageKeys.PAGE))

    private fun withRunning() = FakeRecordings(views = mutableMapOf(LiveRecordingView.LiveRecordingViewRunning to mutableListOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording))))

    /** W-1: back from «Aufnahmen» the area of the page and the marks of the lines are read again. */
    @Test
    fun backFromTheRecordingsTheAreaAndTheMarksAreReadAgain() {
        val recordings = withRunning()
        open(recordings)
        pages.waitFor(s(R.string.liveTv_recordings_area_running))
        assertTrue(exists(RecordingTileKeys.line("rec-1")))
        // «Alle Aufnahmen» of the area opens the page «Aufnahmen».
        compose.onNode(hasTestTag(RecordingsAreaKeys.ALL)).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.PAGE))
        // Meanwhile a second recording starts (elsewhere); back on the page the area shows it.
        recordings.views.getValue(LiveRecordingView.LiveRecordingViewRunning) += liveRecording(2, LiveRecordingState.LiveRecordingStateRecording)
        val readsBefore = channelReads
        remote.back()
        idle(FRAME)
        assertTrue(exists(LiveTvPageKeys.PAGE))
        pages.waitFor(s(R.string.liveTv_recordings_area_running))
        assertTrue(exists(RecordingTileKeys.line("rec-2")))
        assertTrue("the marks were not read again", channelReads > readsBefore)
    }

    /** W-2: back from the picture at a channel far down the list, its line is scrolled into view and focused. */
    @Test
    fun backFromThePictureAtAFarChannelItsLineIsFocused() {
        open(FakeRecordings())
        remote.assertFocused("Kanal 1")
        remote.ok()
        idle(FRAME)
        assertTrue(exists(LiveTvKeys.PICTURE))
        player.picture()
        idle(FRAME)
        // Digits in the picture: channel 35, far below the window of the page.
        remote.press(Key.Three)
        remote.press(Key.Five)
        idle(OVERLAY_MS)
        player.picture()
        idle(OVERLAY_MS)
        remote.back()
        idle(FRAME)
        assertTrue(exists(LiveTvPageKeys.PAGE))
        remote.assertFocused("Kanal 35")
    }

    /** W-4 (b): OK held on a line opens its menu; it sets no star. */
    @Test
    fun okHeldOnALineOpensTheMenuAndSetsNoStar() {
        open(FakeRecordings())
        remote.assertFocused("Kanal 1")
        // Held as a device sends it: a first press, a repeat of it (the long press), the release.
        for ((action, repeat) in listOf(KeyEvent.ACTION_DOWN to 0, KeyEvent.ACTION_DOWN to 1, KeyEvent.ACTION_UP to 0)) {
            compose.onRoot().performKeyPress(androidx.compose.ui.input.key.KeyEvent(KeyEvent(0L, HOLD_MS * repeat, action, KeyEvent.KEYCODE_DPAD_CENTER, repeat)))
        }
        remote.settle()
        idle(FRAME)
        assertTrue("${player.opens} ${remote.focusedLabel()}", exists(LiveTvPageKeys.MENU))
        assertTrue(starred.toString(), starred.isEmpty())
        assertTrue(player.opens.isEmpty())
        remote.back()
        idle(FRAME)
        remote.assertFocused("Kanal 1")
    }

    /**
     * B-1 of the second review of 7c: the menu opened by OK held swallows only that OK's repeats
     * and its release; when the release does not reach the menu, a fresh OK still chooses «Schauen».
     */
    @Test
    fun aFreshOkInTheMenuOpenedByHoldingWatches() {
        open(FakeRecordings())
        remote.assertFocused("Kanal 1")
        // Held, but the release never reaches the menu (it went elsewhere): a first press and a repeat.
        for ((action, repeat) in listOf(KeyEvent.ACTION_DOWN to 0, KeyEvent.ACTION_DOWN to 1)) {
            compose.onRoot().performKeyPress(androidx.compose.ui.input.key.KeyEvent(KeyEvent(0L, HOLD_MS * repeat, action, KeyEvent.KEYCODE_DPAD_CENTER, repeat)))
        }
        remote.settle()
        idle(FRAME)
        assertTrue(exists(LiveTvPageKeys.MENU))
        assertTrue(player.opens.isEmpty())
        // A further repeat of the held OK is still swallowed.
        compose.onRoot().performKeyPress(androidx.compose.ui.input.key.KeyEvent(KeyEvent(0L, HOLD_MS * 2, KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DPAD_CENTER, 2)))
        remote.settle()
        assertTrue(exists(LiveTvPageKeys.MENU))
        // A fresh press of OK on «Schauen» watches.
        remote.assertFocused(s(R.string.liveTv_recordings_choice_watch))
        remote.ok()
        idle(FRAME)
        assertTrue(player.opens.toString(), player.opens.isNotEmpty())
    }

    /** H-1: Info opens the guide at the line, like the key Guide. */
    @Test
    fun infoOpensTheGuideAtTheLine() {
        open(FakeRecordings())
        remote.down()
        remote.assertFocused("Kanal 2")
        remote.press(Key.Info)
        idle(FRAME)
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
        remote.back()
        idle(FRAME)
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        remote.assertFocused("Kanal 2")
    }

    /**
     * W-4 (c), H-8: the guide with recordings over the page; Back returns to the line. «Aufnahmen»
     * of the guide opens the page «Aufnahmen»; back from there the guide is closed and the focus is
     * on the line.
     */
    @Test
    fun theGuideWithRecordingsOverThePageAndBackFromTheRecordings() {
        open(withRunning())
        pages.waitFor(s(R.string.liveTv_recordings_area_running))
        remote.down()
        remote.assertFocused("Kanal 2")
        remote.press(Key.Guide)
        idle(FRAME)
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
        remote.back()
        idle(FRAME)
        remote.assertFocused("Kanal 2")
        remote.press(Key.Guide)
        idle(FRAME)
        // Up from the first row of the guide: the button «Aufnahmen» on top.
        remote.up(CHANNELS)
        remote.assertFocused(s(R.string.nav_liveTvRecordings))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.PAGE))
        remote.back()
        idle(FRAME)
        assertTrue(exists(LiveTvPageKeys.PAGE))
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        remote.assertFocused("Kanal 2")
    }

    /**
     * Found with M-1 of the code review of the correction round: the guide over the page keeps every
     * arrow (B-1), but the choice of a cell is drawn beside it and takes the focus; «Schauen» there
     * opens the picture with the channel of the cell, and Back from the choice is the cell again.
     */
    @Test
    fun theChoiceOfTheGuideOverThePageTakesTheFocusAndWatches() {
        open(FakeRecordings())
        remote.press(Key.Guide)
        idle(FRAME)
        pages.waitFor("Kanal 1 live")
        remote.down(2)
        remote.assertFocused("Kanal 3 live")
        remote.ok()
        idle(FRAME)
        assertTrue(exists(GuideChoiceKeys.MENU))
        remote.assertFocused(s(R.string.liveTv_recordings_choice_watch))
        remote.back()
        idle(FRAME)
        assertTrue(!exists(GuideChoiceKeys.MENU))
        remote.assertFocused("Kanal 3 live")
        remote.ok()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertTrue(exists(LiveTvKeys.PICTURE))
        assertEquals(3L, player.opens.single().substringAfter("/live/channels/").substringBefore('/').toLong())
    }

    /**
     * N-2 of the closing review of 7c: under the open guide the page asks for no focus. Its channels
     * read again (one more) while the guide is open: the focus stays in the guide; once it is
     * closed, the page has the focus again.
     */
    @Test
    fun thePageBelowTheOpenGuideTakesNoFocusWhenItsChannelsChange() {
        val recordings = FakeRecordings()
        open(recordings)
        remote.press(Key.Guide)
        idle(FRAME)
        pages.waitFor("Kanal 1 live")
        val inGuide = isFocused() and hasAnyAncestor(hasTestTag(LiveTvGuideKeys.GUIDE))
        assertTrue(remote.focusedLabel(), compose.onAllNodes(inGuide).fetchSemanticsNodes().isNotEmpty())
        // An order from the guide reads the channels again; the answer comes late and with one more.
        channels = channels + channel(CHANNELS + 1L, "Kanal ${CHANNELS + 1}", CHANNELS + 1)
        channelWait = SLOW_MS
        val readsBefore = channelReads
        remote.press(Key.MediaRecord)
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.any { it.startsWith("create ") })
        idle(SLOW_MS)
        idle(FRAME)
        assertTrue("the channels were not read again", channelReads > readsBefore)
        assertTrue(remote.focusedLabel(), compose.onAllNodes(inGuide).fetchSemanticsNodes().isNotEmpty())
        remote.back()
        idle(FRAME)
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertTrue(remote.focusedLabel(), compose.onAllNodes(isFocused() and inPage).fetchSemanticsNodes().isNotEmpty())
    }

    /**
     * L-6 of the review of the correction round of 7c: the wide fallback cards of «Zuletzt
     * aufgenommen» fit the narrow area (none wider than it), the row scrolls so the focused card is
     * inside it, and Right on the last card keeps the focus there.
     */
    @Test
    fun theRecentCardsFitTheAreaAndRightOnTheLastKeepsTheFocus() {
        val ids = listOf(4, 5, 6)
        open(FakeRecordings(views = mutableMapOf(LiveRecordingView.LiveRecordingViewLibrary to ids.map { liveRecording(it) }.toMutableList())))
        pages.waitFor(s(R.string.liveTv_recordings_area_recent))
        val area = compose.onNode(hasTestTag(RecordingsAreaKeys.AREA)).fetchSemanticsNode().boundsInRoot
        fun card(id: Int) = compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-$id")), useUnmergedTree = true)
        compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-4"))).requestFocus()
        remote.settle()
        for ((index, id) in ids.withIndex()) {
            if (index > 0) remote.right()
            idle(FRAME)
            assertTrue(remote.focusedLabel(), focusedTag(RecordingTileKeys.fallback("rec-$id")))
            val bounds = card(id).fetchSemanticsNode().boundsInRoot
            assertTrue("card rec-$id $bounds is wider than the area $area", bounds.width <= area.width)
            assertTrue("focused card rec-$id $bounds is not inside the area $area", bounds.left >= area.left && bounds.right <= area.right)
        }
        // Right on the last card: the focus stays on it, it is not lost.
        remote.right()
        idle(FRAME)
        assertTrue(remote.focusedLabel(), focusedTag(RecordingTileKeys.fallback("rec-6")))
    }

    /** H-10: a storage that does not answer: the area says so with «Erneut versuchen», which reads it again. */
    @Test
    fun aStorageThatDoesNotAnswerSaysSoWithRetry() {
        val recordings = withRunning()
        // Offline twice: the rail asks once for its entry «Aufnahmen», the page once.
        repeat(2) { recordings.storageQueue.addLast(0L to ApiResult.Offline) }
        open(recordings)
        pages.waitFor(s(R.string.tv_liveTv_recordingsFailed))
        assertTrue(exists(RecordingsAreaKeys.retry("storage")))
        compose.onNode(hasTestTag(RecordingsAreaKeys.retry("storage"))).requestFocus()
        remote.settle()
        remote.assertFocused(s(R.string.app_state_retry))
        remote.ok()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_area_running))
        assertTrue(exists(RecordingTileKeys.line("rec-1")))
        // The focus did not get lost with the button: it is on the area's first entry or its link.
        assertTrue(remote.focusedLabel(), remote.focusedLabel() != "nothing")
    }

    /**
     * B-2 of the second review: «Erneut versuchen» of a block that loads a while: the answer counts only
     * once the block was seen loading, so the focus goes to its first entry and is not lost with the button.
     */
    @Test
    fun theRetryOfABlockThatLoadsAWhileHandsTheFocusToItsFirstEntry() {
        val recordings = withRunning()
        recordings.listQueue.addLast(Triple(LiveRecordingView.LiveRecordingViewRunning, 0L, ApiResult.Offline))
        open(recordings)
        assertTrue(exists(RecordingsAreaKeys.retry("running")))
        recordings.listQueue.addLast(Triple(LiveRecordingView.LiveRecordingViewRunning, SLOW_MS, ApiResult.Ok(com.slouchcat.core.api.generated.models.LiveRecordingList(listOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)), 1))))
        compose.onNode(hasTestTag(RecordingsAreaKeys.retry("running"))).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(RecordingsAreaKeys.retry("running")))
        idle(SLOW_MS)
        idle(FRAME)
        assertTrue(exists(RecordingTileKeys.line("rec-1")))
        assertTrue(remote.focusedLabel(), focusedTag(RecordingTileKeys.line("rec-1")))
    }

    /** H-14: digits jump to the number, Channel + and − page through the list, the button «Programmführer» opens the guide. */
    @Test
    fun digitsChannelKeysAndTheGuideButton() {
        open(FakeRecordings())
        remote.press(Key.Two)
        remote.press(Key.Seven)
        idle(FRAME)
        remote.assertFocused("Kanal 27")
        remote.press(Key.ChannelDown)
        idle(FRAME)
        remote.assertFocused("Kanal 35")
        remote.press(Key.ChannelUp)
        idle(FRAME)
        remote.assertFocused("Kanal 27")
        assertTrue(player.opens.isEmpty())
        compose.onNode(hasTestTag(LiveTvPageKeys.GUIDE)).requestFocus()
        remote.settle()
        remote.assertFocused(s(R.string.liveTv_guide))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
    }

    /** H-14: the second width (rule 8): every control reachable, the focus visible, the area beside the lines. */
    @Test
    @Config(qualifiers = WIDE_TV)
    fun theSecondWidth() {
        open(withRunning())
        pages.waitFor(s(R.string.liveTv_recordings_area_running))
        remote.assertFocused("Kanal 1")
        remote.assertFocusVisible(compose.onNode(hasTestTag(LiveTvPageKeys.row(1))), compose.onNode(hasTestTag(LiveTvPageKeys.row(2))))
        remote.right()
        remote.right()
        remote.right()
        assertTrue(remote.focusedLabel(), focusedTag(RecordingTileKeys.line("rec-1")))
        remote.assertEveryControlReachable(inPage)
    }

    private companion object {
        const val FRAME = 100L
        const val CHANNELS = 40
        const val HOLD_MS = 1_000L

        /** A list that answers after a while. */
        const val SLOW_MS = 2_000L

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"
    }
}
