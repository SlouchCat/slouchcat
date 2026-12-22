package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.recordings.RecordingMenuKeys
import com.slouchcat.app.tv.recordings.RecordingTileKeys
import com.slouchcat.app.tv.recordings.RecordingsAreaKeys
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.app.tv.testing.label
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.testing.FakeLivePauseCalls
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * The page «Fernsehen» (concept 32, package 7 step C1; E-M2, E-M16 to E-M18; rule 8): opening it
 * asks for no reception; it starts at the channel watched last with «Zuletzt gesehen»; OK on a line
 * opens the picture with its channel, Back from the picture returns to that line, Back from the page
 * leaves; Right walks into the line (star, «Aufnehmen») and on into the recording area; the menu key
 * opens the menu of the line; the buttons and the area only with recordings (E-M9); every control
 * reachable with the arrows, named for TalkBack, no trap, the focus visible.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveTvPageTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private val now = Instant.now()
    private val tagesschau = LiveProgrammeBrief("Tagesschau", now.minus(Duration.ofMinutes(10)).atOffset(ZoneOffset.UTC), now.plus(Duration.ofMinutes(20)).atOffset(ZoneOffset.UTC))
    private var channels: ApiResult<LiveChannelList> = list(channel(3, "Das Erste", 1).copy(now = tagesschau), channel(5, "ZDF", 2), channel(7, "Arte", 3))
    private var remembered: Long? = 5

    private fun list(vararg channels: LiveChannel) = ApiResult.Ok(LiveChannelList(channels = channels.toList(), groups = emptyList()))

    private fun channel(id: Long, name: String, number: Int) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList())

    private val last = object : LastLiveChannel {
        override suspend fun read() = remembered

        override suspend fun write(channelId: Long) {
            remembered = channelId
        }
    }

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { channels } },
        codecs = { _, _ -> null },
        last = { last },
        background = EmptyCoroutineContext,
        pauses = { FakeLivePauseCalls() },
        // The guide shows the programmes now: each channel one from ten minutes ago to in twenty.
        guide = {
            LiveGuideSource { _, _ ->
                val all = (channels as ApiResult.Ok).value.channels
                ApiResult.Ok(LiveGuide(all.map { LiveGuideChannel(it.id, listOf(LiveProgramme(tagesschau.start, tagesschau.end, it.name + " live"))) }))
            }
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
        pages.waitFor("ZDF")
    }

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private val inPage = hasAnyAncestor(hasTestTag(LiveTvPageKeys.PAGE))
    private val inMenu = hasAnyAncestor(SemanticsMatcher.keyIsDefined(SemanticsProperties.PaneTitle))

    /** A profile without a recording folder: the TV as before (E-M9). */
    private fun unset() = FakeRecordings(storageAnswer = ApiResult.Ok(recordingStorage(LiveRecordingFolderState.LiveRecordingFolderStateUnset)))

    @Test
    fun thePageAsksForNoReceptionAndStartsAtTheChannelWatchedLast() {
        open(unset())
        assertTrue(player.opens.isEmpty())
        remote.assertFocused("ZDF")
        assertTrue(exists(LiveTvPageKeys.lastSeen(5)))
        // Without recordings: no button «Aufnehmen», no area.
        assertTrue(!exists(LiveTvPageKeys.record(5)))
        assertTrue(!exists(RecordingsAreaKeys.AREA))
        // The hint of the menu says what the menu key and OK held do.
        assertTrue(exists(LiveTvPageKeys.HINT))
        remote.assertEveryControlReachable(inPage)
        compose.onAllNodes(androidx.compose.ui.test.hasClickAction() and inPage).fetchSemanticsNodes().forEach { node ->
            assertTrue("unlabelled control", label(node).isNotBlank())
        }
        remote.assertFocusVisible(compose.onNode(hasTestTag(LiveTvPageKeys.row(5))), compose.onNode(hasTestTag(LiveTvPageKeys.row(7))))
        // Left from a line reaches the rail; Back from the page leaves «Fernsehen» (E-M18).
        remote.back()
        idle(FRAME)
        assertTrue(!exists(LiveTvPageKeys.PAGE))
        assertTrue(player.opens.isEmpty())
    }

    @Test
    fun okOnALineOpensThePictureAndBackReturnsToTheLine() {
        open(unset())
        remote.down()
        remote.assertFocused("Arte")
        remote.ok()
        idle(FRAME)
        assertEquals(7L, player.opens.single().substringAfter("/live/channels/").substringBefore('/').toLong())
        assertTrue(exists(LiveTvKeys.PICTURE))
        player.picture()
        idle(FRAME)
        // Up in the picture: the next channel; Back closes the overlay, then returns to the page at the line that ran.
        remote.up()
        idle(FRAME)
        player.picture()
        idle(OVERLAY_MS)
        remote.back()
        idle(FRAME)
        assertTrue(exists(LiveTvPageKeys.PAGE))
        assertEquals(listOf("stop", "background"), player.calls.takeLast(2))
        remote.assertFocused("Das Erste")
        assertTrue(exists(LiveTvPageKeys.lastSeen(3)))
    }

    @Test
    fun theGuideKeyOpensTheGuideAtTheLineAndOkThereOpensThePicture() {
        open(unset())
        remote.press(Key.Guide)
        idle(FRAME)
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
        assertTrue(player.opens.isEmpty())
        remote.back()
        idle(FRAME)
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        remote.assertFocused("ZDF")
        // Without recordings OK in the guide watches (E-M9): the picture opens with the channel of the cell.
        remote.press(Key.Guide)
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertTrue(exists(LiveTvKeys.PICTURE))
        assertEquals(5L, player.opens.single().substringAfter("/live/channels/").substringBefore('/').toLong())
    }

    @Test
    fun theMenuOfALineOffersWatchStarRecordAndGuide() {
        open(FakeRecordings())
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(exists(LiveTvPageKeys.MENU))
        remote.assertFocused(s(R.string.liveTv_recordings_choice_watch))
        assertTrue(exists(LiveTvPageKeys.MENU_FAVORITE))
        assertTrue(exists(LiveTvPageKeys.MENU_RECORD))
        assertTrue(exists(LiveTvPageKeys.MENU_GUIDE))
        remote.assertEveryControlReachable(inMenu)
        // Back closes the menu; the focus is back on the line.
        remote.back()
        idle(FRAME)
        assertTrue(!exists(LiveTvPageKeys.MENU))
        remote.assertFocused("ZDF")
        // «Schauen» opens the picture with the channel of the line.
        remote.press(Key.Menu)
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertEquals(5L, player.opens.single().substringAfter("/live/channels/").substringBefore('/').toLong())
    }

    @Test
    fun rightWalksIntoTheLineAndOnIntoTheArea() {
        val recordings = FakeRecordings(views = mutableMapOf(LiveRecordingView.LiveRecordingViewRunning to mutableListOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording))))
        open(recordings)
        pages.waitFor(s(R.string.liveTv_recordings_area_running))
        assertTrue(exists(RecordingsAreaKeys.AREA))
        remote.right()
        remote.assertFocused(s(R.string.liveTv_addFavorite))
        remote.right()
        remote.assertFocused(s(R.string.liveTv_recordings_row_record, "ZDF"))
        remote.right()
        assertTrue(remote.focusedLabel(), compose.onNode(hasTestTag(RecordingTileKeys.line("rec-1"))).fetchSemanticsNode().config.getOrElse(SemanticsProperties.Focused) { false })
        remote.left()
        remote.assertFocused(s(R.string.liveTv_recordings_row_record, "ZDF"))
        remote.assertEveryControlReachable(inPage)
        // The tile of a running recording opens its menu; Back returns to the tile.
        compose.onNode(hasTestTag(RecordingTileKeys.line("rec-1"))).requestFocusSafely()
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingMenuKeys.STOP))
        remote.back()
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.STOP))
        assertTrue(compose.onNode(hasTestTag(RecordingTileKeys.line("rec-1"))).fetchSemanticsNode().config.getOrElse(SemanticsProperties.Focused) { false })
    }

    @Test
    fun aRecordButtonOrdersTheRunningProgramme() {
        val recordings = FakeRecordings()
        open(recordings)
        remote.up()
        remote.assertFocused("Das Erste")
        remote.right()
        remote.right()
        remote.assertFocused(s(R.string.liveTv_recordings_row_record, "Das Erste"))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingMenuKeys.RECORD))
        remote.assertFocused(s(R.string.liveTv_recordings_dialog_submit))
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.any { it == "create 3 instant=true" })
        assertEquals(listOf(tagesschau.start), recordings.asked.map { it.programmeStart })
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        pages.waitFor(s(R.string.liveTv_recordings_done_started, "Tagesschau"))
        remote.assertFocused(s(R.string.liveTv_recordings_row_record, "Das Erste"))
    }

    @Test
    fun aRunningRecordingEndsOnlyAfterTheQuestion() {
        channels = list(channel(3, "Das Erste", 1).copy(now = tagesschau.copy(recording = LiveRecordingMark("rec-9", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = true))), channel(5, "ZDF", 2))
        val recordings = FakeRecordings()
        open(recordings)
        remote.up()
        assertTrue(exists(LiveTvPageKeys.recording(3)))
        remote.right()
        remote.right()
        remote.assertFocused(s(R.string.liveTv_recordings_row_stop, "Das Erste"))
        remote.ok()
        idle(FRAME)
        remote.assertFocused(s(R.string.common_cancel))
        remote.back()
        idle(FRAME)
        assertTrue(recordings.calls.none { it.startsWith("stop") })
        remote.assertFocused(s(R.string.liveTv_recordings_row_stop, "Das Erste"))
        remote.ok()
        idle(FRAME)
        compose.onNode(hasTestTag(RecordingMenuKeys.CONFIRM)).requestFocusSafely()
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("stop rec-9"))
        pages.waitFor(s(R.string.liveTv_recordings_done_stopped))
    }

    /** Step C4: a recording of another profile is opened from its line, by the button and in the menu of the line. */
    @Test
    fun aRecordingOfAnotherProfileOpensFromTheLineAndItsMenu() {
        channels = list(channel(3, "Das Erste", 1).copy(now = tagesschau.copy(recording = LiveRecordingMark("rec-9", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = false))), channel(5, "ZDF", 2))
        val recordings = FakeRecordings().apply { singles["rec-9"] = com.slouchcat.core.browse.testing.liveRecording(9, com.slouchcat.core.api.generated.models.LiveRecordingState.LiveRecordingStateRecording, canEdit = false) }
        open(recordings)
        remote.up()
        remote.assertFocused("Das Erste")
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(exists(LiveTvPageKeys.MENU_OPEN))
        assertTrue(!exists(LiveTvPageKeys.MENU_RECORD))
        remote.back()
        idle(FRAME)
        remote.right()
        remote.right()
        remote.assertFocused(s(R.string.liveTv_recordings_row_open, "Das Erste"))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(com.slouchcat.app.tv.recordings.RecordingDetailKeys.PAGE))
        assertTrue(recordings.calls.none { it.startsWith("stop") })
        remote.back()
        idle(FRAME)
        assertTrue(exists(LiveTvPageKeys.PAGE))
    }

    @Test
    fun withoutTheRightToRecordThereIsNoAreaAndNoButton() {
        open(FakeRecordings(storageAnswer = ApiResult.NotFound))
        assertTrue(!exists(RecordingsAreaKeys.AREA))
        assertTrue(!exists(LiveTvPageKeys.record(5)))
        remote.right()
        remote.assertFocused(s(R.string.liveTv_addFavorite))
    }

    private fun androidx.compose.ui.test.SemanticsNodeInteraction.requestFocusSafely() {
        requestFocus()
        remote.settle()
    }

    /** H-9 of the design review of 7c: at the start the line before the channel watched last stands whole above it. */
    private fun theLineBeforeTheStartStaysWhole(start: Long, before: Long) {
        // The page is there once «ZDF» is (open): the channel of the start.
        fun name(id: Long) = if (id == start) "ZDF" else "Kanal $id"
        channels = list(*(1L..20L).map { channel(it, name(it), it.toInt()) }.toTypedArray())
        remembered = start
        open(unset())
        remote.assertFocused(name(start))
        val hint = compose.onNode(hasTestTag(LiveTvPageKeys.HINT), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val rows = compose.onAllNodes(hasTestTag(LiveTvPageKeys.row(before)), useUnmergedTree = true).fetchSemanticsNodes()
        assertTrue("the line of ${name(before)} is not there", rows.isNotEmpty())
        val line = rows.single().boundsInRoot
        assertTrue("the line of ${name(before)} $line is cut below the hint $hint", line.top >= hint.bottom)
    }

    @Test
    fun theFirstLineStaysWholeAboveTheSecondAtTheStart() = theLineBeforeTheStartStaysWhole(start = 2, before = 1)

    @Test
    fun theLineBeforeAStartFurtherDownStaysWhole() = theLineBeforeTheStartStaysWhole(start = 10, before = 9)

    private companion object {
        const val FRAME = 100L
    }
}
