package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.recordings.RecordingDetailKeys
import com.slouchcat.app.tv.recordings.RecordingMatchKeys
import com.slouchcat.app.tv.recordings.RecordingTileKeys
import com.slouchcat.app.tv.recordings.RecordingsPageKeys
import com.slouchcat.app.tv.shell.ShellTags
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
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.testing.FakeLivePauseCalls
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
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
 * The frame of the shell around «Fernsehen» and «Aufnahmen» (B-1 and W-1 of the design review of
 * 7c): the guide over the page starts right of the rail, the page below it is gone for a screen
 * reader and no arrow reaches it; the heads on the clock's line (the button «Programmführer» of
 * «Fernsehen», «Aufnahmen» of the guide, the head of «Aufnahmen», «Zugeordnet» of the correction)
 * end before the clock; at both widths.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveTvFrameTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val now = Instant.now()
    private val running = LiveProgrammeBrief("Tagesschau", now.minus(Duration.ofMinutes(10)).atOffset(ZoneOffset.UTC), now.plus(Duration.ofMinutes(20)).atOffset(ZoneOffset.UTC))
    private val channels = (1..CHANNELS).map { LiveChannel(id = it.toLong(), name = "Kanal $it", number = it, scarce = false, favorite = false, groupIds = emptyList(), now = running) }
    private var guideAnswers = true

    private val live = LiveTvFeature(
        player = { _, _ -> FakeLiveTvPlayer() },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels = channels, groups = emptyList())) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        pauses = { FakeLivePauseCalls() },
        guide = {
            LiveGuideSource { _, _ ->
                if (guideAnswers) ApiResult.Ok(LiveGuide(channels.map { LiveGuideChannel(it.id, listOf(LiveProgramme(running.start, running.end, it.name + " live"))) })) else ApiResult.Offline
            }
        },
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun withRecordings() = FakeRecordings(
        views = mutableMapOf(
            LiveRecordingView.LiveRecordingViewRunning to mutableListOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)),
            LiveRecordingView.LiveRecordingViewLibrary to mutableListOf(film()),
        ),
    ).apply { singles[film().id] = film() }

    /** A finished film whose match has a long title: the line «Zugeordnet» of the correction is full. */
    private fun film() = liveRecording(4).copy(
        metadata = LiveRecordingMetadata(
            match = LiveRecordingMetadata.Match.LiveRecordingMatchAuto,
            media = LiveRecordingMetadata.Media.LiveRecordingMediaMovie,
            tmdbId = 102,
            title = "Tatort: Borowski und der gute Mensch aus dem langen Titel",
            year = 2019,
        ),
    )

    private fun open(recordings: FakeRecordings, entry: Int = R.string.nav_liveTv) {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        idle(FRAME)
        pages.openRail(s(entry))
        idle(RAIL_MS)
    }

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun bounds(tag: String): Rect = compose.onNode(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** Whether a screen reader finds a node of the page (the merged tree: what it reads). */
    private fun pageSaid() = compose.onAllNodes(hasTestTag(LiveTvPageKeys.PAGE)).fetchSemanticsNodes().isNotEmpty() ||
        compose.onAllNodes(hasAnyAncestor(hasTestTag(LiveTvPageKeys.PAGE))).fetchSemanticsNodes().isNotEmpty()

    private fun assertBesideTheClock(tag: String) {
        val head = bounds(tag)
        val clock = bounds(ShellTags.CLOCK)
        assertTrue("$tag $head reaches the clock $clock", head.right <= clock.left)
        assertTrue("$tag $head is not on the clock's line $clock", head.top < clock.bottom && head.bottom > clock.top)
    }

    /** The guide over the page: right of the rail, the head beside the clock, the page gone below it. */
    private fun guideOverThePage() {
        open(withRecordings())
        pages.waitFor(s(R.string.liveTv_recordings_area_running))
        assertBesideTheClock(LiveTvPageKeys.GUIDE)
        remote.press(Key.Guide)
        idle(FRAME)
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
        val rail = bounds(ShellTags.RAIL)
        for (tag in listOf(LiveTvGuideKeys.DESCRIPTION, LiveTvGuideKeys.GRID, LiveTvGuideKeys.row(1), LiveTvGuideKeys.LEGEND)) {
            assertTrue("$tag ${bounds(tag)} lies under the rail $rail", bounds(tag).left >= rail.right)
        }
        assertBesideTheClock(LiveTvGuideKeys.RECORDINGS)
        // No node of the page is left for a screen reader, and the focus is in the guide.
        assertTrue(!pageSaid())
        assertTrue(remote.focusedLabel(), compose.onAllNodes(isFocused() and hasAnyAncestor(hasTestTag(LiveTvGuideKeys.GUIDE))).fetchSemanticsNodes().size == 1)
        // Back: the page is there again, the focus on its line.
        remote.back()
        idle(FRAME)
        assertTrue(pageSaid())
        remote.assertFocused("Kanal 1")
    }

    @Test
    fun theGuideOverThePageStartsRightOfTheRailAndHidesThePage() = guideOverThePage()

    @Test
    @Config(qualifiers = WIDE_TV)
    fun theGuideOverThePageStartsRightOfTheRailAndHidesThePageAtTheSecondWidth() = guideOverThePage()

    /** A guide that did not load: its buttons keep the focus, no arrow goes to the page below. */
    @Test
    fun noArrowLeavesAGuideThatDidNotLoad() {
        guideAnswers = false
        open(withRecordings())
        pages.waitFor(s(R.string.liveTv_recordings_area_running))
        remote.press(Key.Guide)
        idle(FRAME)
        remote.assertFocused(s(R.string.liveTv_retry))
        for (key in listOf(Key.DirectionDown, Key.DirectionDown, Key.DirectionLeft, Key.DirectionLeft, Key.DirectionUp, Key.DirectionRight, Key.DirectionRight, Key.DirectionDown)) {
            remote.press(key)
            idle(FRAME)
            assertTrue("$key: ${remote.focusedLabel()}", compose.onAllNodes(isFocused() and hasAnyAncestor(hasTestTag(LiveTvGuideKeys.GUIDE))).fetchSemanticsNodes().size == 1)
        }
        assertTrue(!pageSaid())
    }

    /** The head of «Aufnahmen» and the line «Zugeordnet» of the correction beside the clock. */
    private fun headsOfTheRecordings() {
        open(withRecordings(), entry = R.string.nav_liveTvRecordings)
        assertTrue(exists(RecordingsPageKeys.PAGE))
        assertBesideTheClock(RecordingsPageKeys.HEAD)
        compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-4"))).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        compose.onNode(hasTestTag(RecordingDetailKeys.MATCH)).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingMatchKeys.PAGE))
        assertBesideTheClock(RecordingMatchKeys.ASSIGNED)
    }

    @Test
    fun theHeadsOfTheRecordingsLeaveTheClockFree() = headsOfTheRecordings()

    @Test
    @Config(qualifiers = WIDE_TV)
    fun theHeadsOfTheRecordingsLeaveTheClockFreeAtTheSecondWidth() = headsOfTheRecordings()

    private companion object {
        const val FRAME = 100L
        const val RAIL_MS = 600L
        const val CHANNELS = 12

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"
    }
}
