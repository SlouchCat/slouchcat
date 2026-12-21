package com.slouchcat.app.mobile.livetv

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.browse.LiveTvRoute
import com.slouchcat.app.mobile.browse.RecordingRoute
import com.slouchcat.app.mobile.browse.RecordingSeriesRoute
import com.slouchcat.app.mobile.item.DetailStartFeature
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.app.mobile.recordings.RecordingDetailKeys
import com.slouchcat.app.mobile.recordings.RecordSheetKeys
import com.slouchcat.app.mobile.recordings.RecordingSheetKeys
import com.slouchcat.app.mobile.shell.AppLink
import com.slouchcat.app.mobile.testing.FakeAuth
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeLibraries
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTPS_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.session.AuthRepository
import com.slouchcat.core.session.StoredCredentials
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.OffsetDateTime
import kotlin.coroutines.EmptyCoroutineContext

/**
 * The findings of the code review of 7b through the real NavHost: the button of a line acts like
 * the web's (H-c: a waiting recording is called off after the question, the line says «Wartend», a
 * planned mark on the running programme does not count), the messages after a stop (W-B, H-5) and
 * «Alle Folgen der Serie» returns to the series below instead of stacking it (H-8).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvRecordingsRoundTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()
    private val recordings = FakeRecordings()
    private val now = OffsetDateTime.now()

    /** Channel 3 waits to record (this profile may change it); channel 7 has a planned mark on its running programme. */
    private val channels = listOf(
        CHANNELS[0].copy(now = LiveProgrammeBrief("Tagesschau", now.minusMinutes(10), now.plusMinutes(20), recording = LiveRecordingMark("rec-w", LiveRecordingMark.State.LiveRecordingMarkStateWaiting, canEdit = true))),
        CHANNELS[1],
        CHANNELS[2].copy(now = LiveProgrammeBrief("Nachrichten", now.minusMinutes(5), now.plusMinutes(25), recording = LiveRecordingMark("rec-p", LiveRecordingMark.State.LiveRecordingMarkStatePlanned, canEdit = true))),
    )

    private fun graph(): AppGraph {
        val auth = object : AuthRepository by FakeAuth() {
            override suspend fun session(server: HttpUrl) = ApiResult.Ok(sessionInfo().copy(liveTv = true))
        }
        return AppGraph(
            context,
            features = listOf(
                DetailStartFeature,
                LiveTvFeature(
                    player = { _, _ -> FakeLiveTvPlayer() },
                    channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels = channels, groups = groupsOf(channels))) } },
                    codecs = { _, _ -> "h264,aac" },
                    last = { LastLiveChannel.None },
                    background = EmptyCoroutineContext,
                    recordings = { recordings },
                ),
            ),
            serverStore = FakeServers(HTTPS_SERVER),
            tokenStore = FakeTokens(StoredCredentials("token", "device-1")),
            accountStore = FakeAccounts(EMAIL, PRIMARY),
            librariesRepository = FakeLibraries(),
            authRepository = auth,
        )
    }

    private fun waitFor(matcher: SemanticsMatcher) {
        compose.waitForIdle()
        compose.onAllNodes(matcher, useUnmergedTree = true).fetchSemanticsNodes().also { assertTrue("not shown: $matcher", it.isNotEmpty()) }
    }

    private fun back() = compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }

    private fun open(vararg pages: Any): AppGraph {
        val graph = graph()
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("start page"))
        graph.links.request(AppLink("start", pages.toList()))
        return graph
    }

    /** H-c and W-B: «Aufnahme absagen» of a waiting one after the question, «Aufnahme abgesagt.»; the line says «Wartend». */
    @Test @Config(qualifiers = PHONE)
    fun aWaitingRecordingIsCalledOffAfterTheQuestion() {
        open(LiveTvRoute)
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
        waitFor(hasText(s(R.string.liveTv_recordings_state_waiting)))
        waitFor(hasContentDescription(s(R.string.liveTv_recordings_row_cancel, "Das Erste")))
        // The planned mark of channel 7 runs now but neither records nor waits: the button records.
        waitFor(hasContentDescription(s(R.string.liveTv_recordings_row_record, "n-tv")))
        compose.onNodeWithTag(LiveTvListKeys.record(3)).performClick()
        waitFor(hasText(s(R.string.liveTv_recordings_stop_cancelTitle)))
        compose.onNode(hasText(s(R.string.liveTv_recordings_stop_cancelConfirm))).performClick()
        waitFor(hasText(s(R.string.liveTv_recordings_done_cancelled)))
        assertTrue(recordings.calls.toString(), recordings.calls.contains("stop rec-w"))
    }

    /** H-5: «Planung entfernen» of a planned episode of a rule says the rule does not plan it again. */
    @Test @Config(qualifiers = PHONE)
    fun removingAPlannedEpisodeOfARuleSaysSo() {
        recordings.singles["rec-1"] = liveRecording(1, LiveRecordingState.LiveRecordingStatePlanned, seriesKey = "tatort")
        open(RecordingRoute("rec-1"))
        waitFor(hasTestTag(RecordingDetailKeys.STOP))
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.STOP)).performClick()
        compose.waitForIdle()
        compose.onAllNodes(hasTestTag(RecordingSheetKeys.CONFIRM)).fetchSemanticsNodes().takeIf { it.isNotEmpty() }?.let {
            compose.onNodeWithTag(RecordingSheetKeys.CONFIRM).performClick()
        }
        waitFor(hasText(s(R.string.liveTv_recordings_done_cancelledRule)))
    }

    /** H-8: series › details › «Alle Folgen der Serie» goes back to the series; one more Back leaves it. */
    @Test @Config(qualifiers = PHONE)
    fun allEpisodesReturnsToTheSeriesBelow() {
        val episode = liveRecording(1, seriesKey = "0123456789abcdef0123456789abcdef")
        recordings.views[LiveRecordingView.LiveRecordingViewLibrary] = mutableListOf(episode)
        recordings.singles[episode.id] = episode
        open(RecordingSeriesRoute("0123456789abcdef0123456789abcdef"), RecordingRoute(episode.id))
        waitFor(hasTestTag(RecordingDetailKeys.SERIES))
        compose.reveal(compose.onNodeWithTag(RecordingDetailKeys.SERIES)).performClick()
        compose.waitForIdle()
        assertTrue("the series shows", compose.onAllNodes(hasTestTag(RecordingDetailKeys.SERIES), useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        back()
        waitFor(hasText("start page"))
    }

    /** H-g, E-M11: the rule is set but the running episode is refused: «half» with the reason. */
    @Test @Config(qualifiers = PHONE)
    fun aSeriesWithoutItsRunningEpisodeSaysSo() {
        recordings.nextFailures["create"] = ApiResult.Failed(409, "quota_reached")
        open(LiveTvRoute)
        waitFor(hasTestTag(LiveTvListKeys.record(7)))
        compose.onNodeWithTag(LiveTvListKeys.record(7)).performClick()
        waitFor(hasTestTag(RecordSheetKeys.SERIES))
        compose.onNodeWithTag(RecordSheetKeys.SERIES).performClick()
        compose.onNodeWithTag(RecordSheetKeys.SUBMIT).performClick()
        compose.waitForIdle()
        val half = context.getString(R.string.liveTv_recordings_done_seriesHalf, "")
        waitFor(hasText(half.trim().take(12), substring = true))
        assertTrue(recordings.calls.toString(), recordings.calls.any { it.startsWith("createRule 7") })
    }
}
