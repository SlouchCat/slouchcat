package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.browse.IconActionKeys
import com.slouchcat.app.tv.player.PlayerFeature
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
 * K-2 of the design review of 7c (N6 of the picture check): the focused record button of a line of
 * «Fernsehen» shows only its short word below it, so the word stays inside the list (not cut at the
 * recording area) and covers no text of the line, at 100 % and 130 % font; the whole sentence with
 * the channel stays what a screen reader says.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = "de-rDE-$TV")
class LiveTvRowLabelTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val now = Instant.now()
    private fun brief(title: String, mark: LiveRecordingMark? = null) =
        LiveProgrammeBrief(title, now.minus(Duration.ofMinutes(10)).atOffset(ZoneOffset.UTC), now.plus(Duration.ofMinutes(20)).atOffset(ZoneOffset.UTC), recording = mark)

    // Each word of the button once: «Aufnahme beenden», «Aufnehmen», «Aufnahme absagen», «Aufnahme öffnen».
    private val channels = listOf(
        channel(3, "Das Erste HD Bayerischer Rundfunk", 1, brief("Tagesschau", LiveRecordingMark("rec-1", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = true))),
        channel(5, "ZDF", 2, brief("heute")),
        channel(7, "Arte", 3, brief("Kultur", LiveRecordingMark("rec-w", LiveRecordingMark.State.LiveRecordingMarkStateWaiting, canEdit = true))),
        channel(9, "SRF 1", 4, brief("Kassensturz", LiveRecordingMark("rec-g", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = false))),
    )

    private fun channel(id: Long, name: String, number: Int, now: LiveProgrammeBrief?) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList(), now = now)

    private val live = LiveTvFeature(
        player = { _, _ -> FakeLiveTvPlayer() },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels = channels, groups = emptyList())) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        pauses = { FakeLivePauseCalls() },
        guide = { LiveGuideSource { _, _ -> ApiResult.Ok(LiveGuide(emptyList())) } },
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun assertTheWordsStayInTheList() {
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
        val area = compose.onNode(hasTestTag(RecordingsAreaKeys.AREA), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val expected = mapOf(
            3L to (s(R.string.liveTv_recordings_choice_stop) to s(R.string.liveTv_recordings_row_stop, channels[0].name)),
            5L to (s(R.string.liveTv_recordings_choice_record) to s(R.string.liveTv_recordings_row_record, "ZDF")),
            7L to (s(R.string.liveTv_recordings_choice_cancel) to s(R.string.liveTv_recordings_row_cancel, "Arte")),
            9L to (s(R.string.liveTv_recordings_choice_open) to s(R.string.liveTv_recordings_row_open, "SRF 1")),
        )
        for ((id, words) in expected) {
            val (shown, said) = words
            compose.onNode(hasTestTag(LiveTvPageKeys.row(id))).requestFocus()
            remote.settle()
            remote.right(2)
            idle(FRAME)
            val button = compose.onNode(hasTestTag(LiveTvPageKeys.record(id)), useUnmergedTree = true)
            // The whole sentence with the channel is what a screen reader says.
            remote.assertFocused(said)
            val focused = compose.onAllNodes(androidx.compose.ui.test.isFocused()).fetchSemanticsNodes().single()
            assertEquals(said, label(focused))
            val word = compose.onAllNodes(hasTestTag(IconActionKeys.LABEL) and hasAnyAncestor(hasTestTag(LiveTvPageKeys.record(id))), useUnmergedTree = true).fetchSemanticsNodes().single()
            // Not clipped: a word cut at the edge of the list must not look as if it ended there.
            val bounds = androidx.compose.ui.geometry.Rect(word.positionInRoot, androidx.compose.ui.geometry.Size(word.size.width.toFloat(), word.size.height.toFloat()))
            val row = compose.onNode(hasTestTag(LiveTvPageKeys.row(id)), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
            assertTrue("«$shown» $bounds reaches into the recording area $area", bounds.right <= area.left)
            assertTrue("«$shown» $bounds leaves the list on the left of the line $row", bounds.left >= row.left)
            // No text of any line under the word (the time of the line, the next line).
            val texts = compose.onAllNodes(hasAnyAncestor(hasTestTag(LiveTvPageKeys.PAGE)), useUnmergedTree = true).fetchSemanticsNodes()
                .filter { it.config.getOrNull(SemanticsProperties.Text) != null && it.boundsInRoot.width > 0f }
            for (text in texts) {
                val other = text.boundsInRoot
                assertTrue("«$shown» $bounds covers «${text.config[SemanticsProperties.Text].joinToString()}» $other", !bounds.overlaps(other))
            }
            assertTrue(button.fetchSemanticsNode().boundsInRoot.width > 0f)
        }
    }

    @Test
    fun theWordOfTheButtonStaysInTheList() {
        assertTheWordsStayInTheList()
    }

    @Test
    @Config(fontScale = 1.3f)
    fun theWordOfTheButtonStaysInTheListWithALargeFont() {
        assertTheWordsStayInTheList()
    }

    private companion object {
        const val FRAME = 100L
    }
}
