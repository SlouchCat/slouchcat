package com.slouchcat.app.tv.recordings

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.livetv.LastLiveChannel
import com.slouchcat.app.tv.livetv.LiveChannels
import com.slouchcat.app.tv.livetv.LiveTvFeature
import com.slouchcat.app.tv.livetv.LiveTvGuideKeys
import com.slouchcat.app.tv.player.PlayerFeature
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
 * W-7 of the design review of 7c: from «Aufnahmen» to the programme guide (mockup `#tv/aufnahmen`,
 * `#tv/aufnahmen-leer`, muster page 2): «Programmführer» in the head, and below the sentence of a
 * page without recordings, open «Fernsehen» with the guide open, nothing plays; Back closes the
 * guide on the page «Fernsehen», Back again returns to «Aufnahmen».
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class RecordingsGuideWayTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private val now = Instant.now()
    private val running = LiveProgrammeBrief("Tagesschau", now.minus(Duration.ofMinutes(10)).atOffset(ZoneOffset.UTC), now.plus(Duration.ofMinutes(20)).atOffset(ZoneOffset.UTC))
    private val channels = (1..4).map { LiveChannel(id = it.toLong(), name = "Kanal $it", number = it, scarce = false, favorite = false, groupIds = emptyList(), now = running) }

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels = channels, groups = emptyList())) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        pauses = { FakeLivePauseCalls() },
        guide = { LiveGuideSource { _, _ -> ApiResult.Ok(LiveGuide(channels.map { LiveGuideChannel(it.id, listOf(LiveProgramme(running.start, running.end, it.name + " live"))) })) } },
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun open(recordings: FakeRecordings) {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.app_radio_title))
        idle(FRAME)
        pages.openRail(s(R.string.nav_liveTvRecordings))
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.PAGE))
    }

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** OK on [button]: «Fernsehen» with the guide; Back to the page «Fernsehen»; Back to «Aufnahmen» on [button]. */
    private fun theWayThereAndBack(button: String) {
        compose.onNode(hasTestTag(button)).requestFocus()
        remote.settle()
        remote.assertFocused(s(R.string.liveTv_guide))
        remote.ok()
        idle(FRAME)
        pages.waitFor("Kanal 1 live")
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
        assertTrue(!exists(RecordingsPageKeys.PAGE))
        // Nothing plays.
        assertTrue(player.opens.isEmpty())
        remote.back()
        idle(FRAME)
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertTrue(exists(com.slouchcat.app.tv.livetv.LiveTvPageKeys.PAGE))
        remote.assertFocused("Kanal 1")
        // The guide does not open again by itself.
        idle(FRAME)
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        remote.back()
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.PAGE))
        assertTrue(remote.focusedLabel(), compose.onAllNodes(hasTestTag(button)).fetchSemanticsNodes().single().config.getOrElse(androidx.compose.ui.semantics.SemanticsProperties.Focused) { false })
        assertTrue(exists(ShellTags.CLOCK))
    }

    @Test
    fun theHeadLeadsToTheGuideAndBackReturnsStepByStep() {
        open(FakeRecordings(views = mutableMapOf(LiveRecordingView.LiveRecordingViewRunning to mutableListOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)))))
        theWayThereAndBack(RecordingsPageKeys.GUIDE)
    }

    @Test
    fun anEmptyPageLeadsToTheGuideBelowItsSentence() {
        open(FakeRecordings())
        pages.waitFor(s(R.string.liveTv_recordings_empty_library_title))
        theWayThereAndBack(RecordingsPageKeys.EMPTY_GUIDE)
    }

    private companion object {
        const val FRAME = 100L
    }
}
