package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.requestFocus
import androidx.compose.ui.text.TextLayoutResult
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.recordings.RecordingMenuKeys
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.app.tv.testing.assertOneSign
import com.slouchcat.app.tv.testing.label
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingLevel
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveFavorites
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveTvZapping
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.ZoneId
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
 * The live picture with recordings (concept 32, package 7 step C6, 14.5, E-M20; mockup
 * `#tv/weiche-live-aufnehmen~a`): «Aufnehmen» in the head of the channel list over the picture,
 * the key model of that list unchanged with recordings (Right opens the guide, OK held sets the
 * star, OK watches), the record key in the picture and «● Aufnahme» beside «LIVE».
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveTvPictureRecordingsTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private val now = Instant.parse("2026-12-11T19:47:00Z")

    private fun at(text: String) = Instant.parse(text).atOffset(ZoneOffset.UTC)

    private val tagesschau = LiveProgrammeBrief("Tagesschau", at("2026-12-11T19:30:00Z"), at("2026-12-11T20:00:00Z"))

    private var channels = listOf(channel(3, "Das Erste", 1, tagesschau), channel(5, "ZDF", 2, null))

    private fun channel(id: Long, name: String, number: Int, now: LiveProgrammeBrief?) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList(), now = now)

    private val starred = mutableListOf<Pair<Long, Boolean>>()

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels, emptyList())) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        favorites = { LiveFavorites { id, on -> starred += id to on; ApiResult.Ok(Unit) } },
        guide = { LiveGuideSource { _, _ -> ApiResult.Ok(LiveGuide(channels.map { LiveGuideChannel(it.id, listOf(LiveProgramme(tagesschau.start, tagesschau.end, it.name + " live"))) })) } },
        wallClock = { now },
        zone = { ZoneId.of("Europe/Zurich") },
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun focused(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().any { it.config.getOrElse(androidx.compose.ui.semantics.SemanticsProperties.Focused) { false } }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** The page «Fernsehen», then the picture of the first channel. */
    private fun openPicture(recordings: FakeRecordings) {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        player.picture()
        idle(FRAME)
        assertTrue(exists(LiveTvKeys.PICTURE))
    }

    private fun holdOk() {
        compose.onRoot().performKeyInput {
            keyDown(Key.DirectionCenter)
            advanceEventTime(HOLD_MS)
            keyUp(Key.DirectionCenter)
        }
        remote.settle()
        idle(FRAME)
    }

    @Test
    fun theListOverThePictureKeepsItsKeysAndOffersRecordInItsHead() {
        openPicture(FakeRecordings())
        remote.ok()
        idle(FRAME)
        assertTrue(exists(LiveTvListKeys.PANEL))
        assertTrue(exists(LiveTvListKeys.RECORD))
        // The key model of 11.5 with recordings: OK held sets the star, the list stays open.
        remote.down()
        remote.assertFocused("ZDF")
        holdOk()
        assertEquals(listOf(5L to true), starred)
        assertTrue(exists(LiveTvListKeys.PANEL))
        remote.assertFocused("ZDF")
        // Right opens the guide at the line; Back leads to the list again.
        remote.right()
        idle(FRAME)
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
        remote.back()
        idle(FRAME)
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertTrue(exists(LiveTvListKeys.PANEL))
        // «Aufnehmen» in the head is reached with the arrows and names the channel that plays.
        compose.onNode(hasTestTag(LiveTvListKeys.group(LiveTvGroup.All))).requestFocus()
        remote.settle()
        remote.up()
        assertTrue(remote.focusedLabel(), compose.onNode(hasTestTag(LiveTvListKeys.RECORD)).fetchSemanticsNode().config.getOrElse(androidx.compose.ui.semantics.SemanticsProperties.Focused) { false })
        // Right on a line opens the guide (above), so the walk goes without it.
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(LiveTvListKeys.PANEL)), directions = listOf(Key.DirectionUp, Key.DirectionDown, Key.DirectionLeft))
        compose.onNode(hasTestTag(LiveTvListKeys.RECORD)).requestFocus()
        remote.settle()
        assertEquals(s(R.string.liveTv_recordings_row_record, "Das Erste"), remote.focusedLabel())
        remote.ok()
        idle(FRAME)
        // The menu takes the focus; the list steps aside and comes back with Back.
        assertTrue(exists(RecordingMenuKeys.RECORD))
        remote.assertFocused(s(R.string.liveTv_recordings_dialog_submit))
        remote.back()
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        assertTrue(exists(LiveTvListKeys.PANEL))
        // The list comes back with the focus on the line that plays, as after «Tonspur» (H-8 of the review of C4 to C6).
        assertTrue(remote.focusedLabel(), focused(LiveTvListKeys.row(3)))
        // OK on a line still watches it.
        compose.onNode(hasTestTag(LiveTvListKeys.row(5))).requestFocus()
        remote.settle()
        remote.assertFocused("ZDF")
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(LiveTvListKeys.PANEL))
        assertTrue(player.opens.last().contains("/live/channels/5/"))
    }

    @Test
    fun theRecordKeyInThePictureRecordsTheProgrammeNow() {
        val recordings = FakeRecordings()
        openPicture(recordings)
        assertTrue(!exists(LiveTvKeys.RECORDING_MARK))
        remote.press(Key.MediaRecord)
        idle(FRAME)
        assertTrue(exists(RecordingMenuKeys.RECORD))
        remote.assertFocused(s(R.string.liveTv_recordings_dialog_submit))
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.any { it == "create 3 instant=true" })
        // The programme that runs, by its start: the server records that one and no other.
        assertEquals(listOf(tagesschau.start), recordings.asked.map { it.programmeStart })
    }

    @Test
    fun aRecordedProgrammeShowsTheMarkAndTheKeySaysSo() {
        channels = listOf(channel(3, "Das Erste", 1, tagesschau.copy(recording = LiveRecordingMark("rec-9", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = true))), channel(5, "ZDF", 2, null))
        val recordings = FakeRecordings()
        openPicture(recordings)
        assertTrue(exists(LiveTvKeys.RECORDING_MARK))
        pages.waitFor(s(R.string.liveTv_recordings_player_liveMark))
        remote.press(Key.MediaRecord)
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        pages.waitFor(s(R.string.liveTv_recordings_choice_alreadyRecorded))
        // The button in the head of the list ends it after the question.
        remote.ok()
        idle(FRAME)
        val button = compose.onNode(hasTestTag(LiveTvListKeys.RECORD)).fetchSemanticsNode()
        assertEquals(s(R.string.liveTv_recordings_row_stop, "Das Erste"), label(button))
        compose.onNode(hasTestTag(LiveTvListKeys.RECORD)).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        remote.assertFocused(s(R.string.common_cancel))
        assertTrue(recordings.calls.none { it.startsWith("stop") })
    }

    @Test
    fun withoutRecordingsTheHeadHasNoRecordAndTheKeyDoesNothing() {
        val recordings = FakeRecordings(storageAnswer = ApiResult.NotFound)
        openPicture(recordings)
        remote.press(Key.MediaRecord)
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(LiveTvListKeys.PANEL))
        assertTrue(!exists(LiveTvListKeys.RECORD))
        remote.assertFocused("Das Erste")
    }

    /** H-8 of the review of C4 to C6: with recordings the keys of 11.5 keep their meaning; Up from the first line reaches the button. */
    @Test
    fun withRecordingsDigitsChannelKeysInfoAndTheWayUpKeepTheirMeaning() {
        openPicture(FakeRecordings())
        // A digit picks the channel with that number.
        remote.press(Key.Two)
        idle(LiveTvZapping.DIGIT_WAIT_MS)
        assertTrue(player.opens.toString(), player.opens.last().contains("/live/channels/5/"))
        // Info in the picture shows the overlay.
        idle(OVERLAY_MS + FRAME)
        remote.press(Key.Info)
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertExists()
        // The list: channel + leads to the first line.
        remote.ok()
        idle(FRAME)
        assertTrue(exists(LiveTvListKeys.PANEL))
        remote.press(Key.ChannelDown)
        remote.assertFocused("ZDF")
        remote.press(Key.ChannelUp)
        remote.assertFocused("Das Erste")
        // Up from the first line: the groups, then «Aufnehmen» in its row below the title (W-5 of the
        // design review of 7c); Down leads back the same way: the groups, then the first line, as
        // from the groups (LiveTvListScreenTest), and once more the next one, the line that plays.
        remote.up(2)
        assertTrue(remote.focusedLabel(), focused(LiveTvListKeys.RECORD))
        remote.down()
        assertTrue(remote.focusedLabel(), focused(LiveTvListKeys.group(LiveTvGroup.All)))
        remote.down()
        assertTrue(remote.focusedLabel(), focused(LiveTvListKeys.row(3)))
        remote.down()
        assertTrue(remote.focusedLabel(), focused(LiveTvListKeys.row(5)))
        // Info on a line opens the guide at it, Back the list again.
        remote.press(Key.Info)
        idle(FRAME)
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
        remote.back()
        idle(FRAME)
        assertTrue(exists(LiveTvListKeys.PANEL))
    }

    /** H-1 of the review of C4 to C6: without recordings no «● Aufnahme» in the picture, also on a recorded programme. */
    @Test
    fun withoutRecordingsThePictureShowsNoMark() {
        channels = listOf(channel(3, "Das Erste", 1, tagesschau.copy(recording = LiveRecordingMark("rec-9", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = true))), channel(5, "ZDF", 2, null))
        openPicture(FakeRecordings(storageAnswer = ApiResult.NotFound))
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertExists()
        assertTrue(!exists(LiveTvKeys.RECORDING_MARK))
    }

    /** W-4 of the design review of 7c: after the menu of the record key the picture has the focus again (Back and «Aufnehmen»). */
    @Test
    fun afterTheMenuOfTheRecordKeyThePictureHasTheFocus() {
        openPicture(FakeRecordings())
        assertTrue(remote.focusedLabel(), focused(LiveTvKeys.PICTURE))
        remote.press(Key.MediaRecord)
        idle(FRAME)
        assertTrue(exists(RecordingMenuKeys.RECORD))
        remote.back()
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        assertTrue(remote.focusedLabel(), focused(LiveTvKeys.PICTURE))
        remote.press(Key.MediaRecord)
        idle(FRAME)
        remote.assertFocused(s(R.string.liveTv_recordings_dialog_submit))
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        assertTrue(remote.focusedLabel(), focused(LiveTvKeys.PICTURE))
        // The keys of the picture work again: OK opens the list.
        remote.ok()
        idle(FRAME)
        assertTrue(exists(LiveTvListKeys.PANEL))
    }

    /** W-5: the buttons of the head stand in a row of their own below the title, wholly inside the list, its sentence whole. */
    private fun theHeadButtonsStandBelowTheTitle() {
        openPicture(FakeRecordings())
        remote.ok()
        idle(FRAME)
        val inPanel = hasAnyAncestor(hasTestTag(LiveTvListKeys.PANEL))
        val panel = compose.onNode(hasTestTag(LiveTvListKeys.PANEL)).fetchSemanticsNode().boundsInRoot
        val title = compose.onAllNodes(isHeading() and inPanel).fetchSemanticsNodes().first().boundsInRoot
        val record = compose.onNode(hasTestTag(LiveTvListKeys.RECORD)).fetchSemanticsNode().boundsInRoot
        assertTrue("record $record below the title $title", record.top >= title.bottom)
        assertTrue("record $record inside the list $panel", record.right <= panel.right && record.left >= panel.left)
        val text = s(R.string.liveTv_recordings_row_record, "Das Erste")
        val node = compose.onNode(hasText(text) and hasAnyAncestor(hasTestTag(LiveTvListKeys.RECORD)), useUnmergedTree = true).fetchSemanticsNode()
        val layout = mutableListOf<TextLayoutResult>()
        node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        assertTrue("«$text» is cut", !layout.single().hasVisualOverflow)
    }

    @Test
    fun theButtonsOfTheListHeadStandInARowOfTheirOwn() = theHeadButtonsStandBelowTheTitle()

    @Test
    @Config(qualifiers = "+de", fontScale = 1.3f)
    fun theButtonsOfTheListHeadStandInARowOfTheirOwnWithALargeFont() = theHeadButtonsStandBelowTheTitle()

    /** W-6 (E-M11 «Die Wahlkarte sagt beides»): both sentences of «Serie aufnehmen» stand whole. */
    private fun theSeriesChoiceSaysAllOfIt() {
        openPicture(FakeRecordings())
        remote.press(Key.MediaRecord)
        idle(FRAME)
        val text = s(R.string.liveTv_recordings_dialog_seriesHelp, "Das Erste")
        val node = compose.onNode(hasText(text) and hasAnyAncestor(hasTestTag(RecordingMenuKeys.SERIES)), useUnmergedTree = true).fetchSemanticsNode()
        val layout = mutableListOf<TextLayoutResult>()
        node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        assertTrue("«$text» is cut after ${layout.single().lineCount} lines", !layout.single().hasVisualOverflow)
    }

    @Test
    @Config(qualifiers = "+de")
    fun theSeriesChoiceSaysAllOfItInGerman() = theSeriesChoiceSaysAllOfIt()

    @Test
    @Config(qualifiers = "+en")
    fun theSeriesChoiceSaysAllOfItInEnglish() = theSeriesChoiceSaysAllOfIt()

    @Test
    @Config(qualifiers = "+de", fontScale = 1.3f)
    fun theSeriesChoiceSaysAllOfItWithALargeFont() = theSeriesChoiceSaysAllOfIt()

    /** H-6 of the design review of 7c: at the quota the menu of the record key starts on «Nur diese Sendung», not on «Aufnehmen». */
    @Test
    fun atTheQuotaTheRecordKeyStartsOnTheSafeChoice() {
        openPicture(FakeRecordings(storageAnswer = ApiResult.Ok(recordingStorage().copy(level = LiveRecordingLevel.LiveRecordingLevelReached))))
        remote.press(Key.MediaRecord)
        idle(FRAME)
        assertTrue(exists(RecordingMenuKeys.QUOTA))
        assertTrue(remote.focusedLabel(), focused(RecordingMenuKeys.ONCE))
    }

    /** H-4 of the design review of 7c: «● Aufnahme» in the picture has one sign (the dot), not a dot and the sign of recording. */
    @Test
    fun theMarkInThePictureHasOneSign() {
        channels = listOf(channel(3, "Das Erste", 1, tagesschau.copy(recording = LiveRecordingMark("rec-9", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = true))), channel(5, "ZDF", 2, null))
        openPicture(FakeRecordings())
        assertOneSign(compose, LiveTvKeys.RECORDING_MARK, s(R.string.liveTv_recordings_player_liveMark))
    }

    private companion object {
        const val FRAME = 100L
        const val HOLD_MS = 1_000L
    }
}
