package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.recordings.RecordingsAreaKeys
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingMark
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
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * Point 8 of the correction round of 7c: with the font at 130 % the page «Fernsehen» started at
 * the second channel (watched last) by scrolling it to the top, so the first line was no longer
 * composed and nothing could take its focus directly (the QA shots 01d and 01h). Now the line
 * before the start stays whole above it (H-9); the first line is there, Up reaches it and its menu
 * opens.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = "de-rDE-$TV", fontScale = 1.3f)
class LiveTvPageLargeTextTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val now = Instant.now()
    private fun brief(title: String, mark: LiveRecordingMark? = null) =
        LiveProgrammeBrief(title, now.minus(Duration.ofMinutes(10)).atOffset(ZoneOffset.UTC), now.plus(Duration.ofMinutes(20)).atOffset(ZoneOffset.UTC), recording = mark)

    // The QA's lines: a running recording on the first, a waiting one and a foreign one further down.
    private val channels = listOf(
        channel(3, "Das Erste", 1, brief("Tagesschau", LiveRecordingMark("rec-1", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = true))),
        channel(5, "ZDF", 2, brief("heute")),
        channel(7, "Arte", 3, brief("Kultur", LiveRecordingMark("rec-w", LiveRecordingMark.State.LiveRecordingMarkStateWaiting, canEdit = true))),
        channel(9, "SRF 1", 4, brief("Kassensturz", LiveRecordingMark("rec-g", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = false))),
        channel(11, "3sat", 5, null),
    )
    private var remembered: Long? = 5

    private fun channel(id: Long, name: String, number: Int, now: LiveProgrammeBrief?) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList(), now = now)

    private val live = LiveTvFeature(
        player = { _, _ -> FakeLiveTvPlayer() },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels = channels, groups = emptyList())) } },
        codecs = { _, _ -> null },
        last = {
            object : LastLiveChannel {
                override suspend fun read() = remembered

                override suspend fun write(channelId: Long) {
                    remembered = channelId
                }
            }
        },
        background = EmptyCoroutineContext,
        pauses = { FakeLivePauseCalls() },
        guide = { LiveGuideSource { _, _ -> ApiResult.Ok(LiveGuide(emptyList())) } },
    )

    private fun s(id: Int) = pages.s(id)

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    @Test
    fun theFirstLineIsThereAtTheStartAndUpReachesItsMenu() {
        val recordings = FakeRecordings(
            views = mutableMapOf(LiveRecordingView.LiveRecordingViewRunning to mutableListOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording))),
        )
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle(FRAME)
        pages.waitFor("ZDF")
        idle(3 * FRAME)
        assertTrue(exists(RecordingsAreaKeys.AREA))
        remote.assertFocused("ZDF")
        // The first line is composed and whole below the hint.
        val hint = compose.onNode(hasTestTag(LiveTvPageKeys.HINT), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val rows = compose.onAllNodes(hasTestTag(LiveTvPageKeys.row(3)), useUnmergedTree = true).fetchSemanticsNodes()
        assertTrue("the line of «Das Erste» is not there", rows.isNotEmpty())
        assertTrue("the line of «Das Erste» ${rows.single().boundsInRoot} is cut below the hint $hint", rows.single().boundsInRoot.top >= hint.bottom)
        remote.up()
        remote.assertFocused("Das Erste")
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(exists(LiveTvPageKeys.MENU))
    }

    private companion object {
        const val FRAME = 100L
    }
}
