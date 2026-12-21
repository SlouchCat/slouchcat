package com.slouchcat.app.mobile.notifications

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.browse.NotificationsRoute
import com.slouchcat.app.mobile.item.DetailStartFeature
import com.slouchcat.app.mobile.livetv.LastLiveChannel
import com.slouchcat.app.mobile.livetv.LiveTvFeature
import com.slouchcat.app.mobile.livetv.LiveTvKeys
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.app.mobile.recordings.RecordingDetailKeys
import com.slouchcat.app.mobile.recordings.RecordingsPageKeys
import com.slouchcat.app.mobile.shell.AppLink
import com.slouchcat.core.api.generated.models.Notification
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeNotifications
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTPS_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.notification
import com.slouchcat.core.session.StoredCredentials
import com.slouchcat.core.strings.R
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import kotlin.coroutines.EmptyCoroutineContext

/**
 * B6 (concept 32, 15) through the real NavHost: an entry about a failed recording opens its details
 * above the inbox; «Aufnahmen» of the bar replaces the details and Back returns to the inbox (the
 * narrower `swap`, part 2 of the review of step B).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "w412dp-h915dp")
class RecordingFromInboxTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()
    private val recordings = FakeRecordings()
    private val inbox = FakeNotifications(mutableListOf(notification(1, Notification.Kind.RECORDING_FAILED, item = null).copy(recordingId = "rec-1")))

    private fun graph() = AppGraph(
        context,
        features = listOf(
            DetailStartFeature,
            LiveTvFeature(last = { LastLiveChannel.None }, background = EmptyCoroutineContext, recordings = { recordings }),
            NotificationsFeature(notifications = { inbox }, devicePush = { null }, allowed = { true }),
        ),
        serverStore = FakeServers(HTTPS_SERVER),
        tokenStore = FakeTokens(StoredCredentials("token", "device-1")),
        accountStore = FakeAccounts(EMAIL, PRIMARY),
    )

    private fun waitFor(matcher: SemanticsMatcher) {
        compose.waitForIdle()
        compose.onAllNodes(matcher).fetchSemanticsNodes().also { assertTrue("not shown: $matcher", it.isNotEmpty()) }
    }

    private fun back() = compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }

    @Test
    fun inboxRecordingsBackLeadsToTheInbox() {
        recordings.singles["rec-1"] = liveRecording(1, com.slouchcat.core.api.generated.models.LiveRecordingState.LiveRecordingStateFailed)
        val graph = graph()
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("start page"))
        graph.links.request(AppLink("start", listOf(NotificationsRoute)))
        val entry = hasContentDescription(context.getString(R.string.notifications_recording_failed), substring = true) and hasClickAction()
        waitFor(entry)
        compose.onNode(entry).performClick()
        waitFor(hasTestTag(RecordingDetailKeys.INFO))
        val word = context.getString(R.string.liveTv_recordings_title)
        compose.onNode(hasAnyAncestor(hasTestTag(LiveTvKeys.BAR)) and (hasContentDescription(word) or hasText(word)) and hasClickAction()).performClick()
        waitFor(hasTestTag(RecordingsPageKeys.LIST))
        back()
        waitFor(entry)
    }
}
