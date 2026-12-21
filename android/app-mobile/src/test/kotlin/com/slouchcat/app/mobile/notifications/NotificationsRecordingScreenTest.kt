package com.slouchcat.app.mobile.notifications

import android.content.Context
import androidx.compose.material3.SnackbarHostState
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.core.api.generated.models.LiveRecordingReason
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.Notification
import com.slouchcat.core.api.generated.models.ProfileAnnouncement
import com.slouchcat.core.browse.notifications.NotificationsUiState
import com.slouchcat.core.browse.notifications.RecordingLookup
import com.slouchcat.core.browse.testing.SERVER_IMAGES
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.notification
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private fun s(id: Int, vararg args: Any): String = ApplicationProvider.getApplicationContext<Context>().getString(id, *args)

private fun plural(id: Int, count: Int, vararg args: Any): String =
    ApplicationProvider.getApplicationContext<Context>().resources.getQuantityString(id, count, count.toString(), *args)

/**
 * The entries about recordings in «Benachrichtigungen» (W3 of the design review of 7b, web
 * `NotificationsPage`): «Titel · Sender», the reason and the missing minutes as the server answers
 * them, «nicht mehr da» for a gone one, the fixed text before an answer; a tile with a symbol; the
 * whole row opens the recording.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "w412dp-h915dp")
class NotificationsRecordingScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val opened = mutableListOf<Long>()

    private val events = object : NotificationsEvents {
        override fun onBack() = Unit
        override fun onRetry() = Unit
        override fun onMore() = Unit
        override fun onOpen(entry: Notification) { opened += entry.id }
        override fun onMarkAllRead() = Unit
        override fun onAcknowledge(announcement: ProfileAnnouncement) = Unit
        override val onSettings: (() -> Unit)? = null
    }

    private fun entry(id: Long, kind: Notification.Kind, recordingId: String) = notification(id, kind, item = null).copy(recordingId = recordingId)

    private val failed = liveRecording(1, state = LiveRecordingState.LiveRecordingStateFailed, channelName = "SRF 1").copy(reason = LiveRecordingReason.LiveRecordingReasonNoRight)
    private val incomplete = liveRecording(2, state = LiveRecordingState.LiveRecordingStateIncomplete, channelName = "arte").copy(missingSeconds = 125)

    private fun state() = NotificationsUiState(
        entries = Paged(
            Loadable.Ready(
                listOf(
                    entry(1, Notification.Kind.RECORDING_FAILED, "rec-1"),
                    entry(2, Notification.Kind.RECORDING_INCOMPLETE, "rec-2"),
                    entry(3, Notification.Kind.RECORDING_FAILED, "rec-3"),
                    entry(4, Notification.Kind.RECORDING_FAILED, "rec-4"),
                ),
            ),
            total = 4,
        ),
        recordings = mapOf("rec-1" to RecordingLookup.Found(failed), "rec-2" to RecordingLookup.Found(incomplete), "rec-3" to RecordingLookup.Gone),
    )

    private fun show() {
        compose.setContent { SlouchcatTheme { NotificationsScreen(state(), SERVER_IMAGES, events, SnackbarHostState()) } }
        compose.waitForIdle()
    }

    private fun row(text: String) = compose.onNode(hasContentDescription(text, substring = true))

    @Test
    fun theEntriesSayWhichRecordingAndWhy() {
        show()
        val line = s(R.string.notifications_recordingContext, "SRF 1", "SRF 1")
        row(s(R.string.notifications_recordingReason, line, s(R.string.liveTv_recordings_reason_no_right))).assertExists()
        row(plural(R.plurals.notifications_recordingMissing, 3, s(R.string.notifications_recordingContext, "arte", "arte"))).assertExists()
        row(s(R.string.liveTv_recordings_detail_notFound)).assertExists()
        row(s(R.string.notifications_recordingAlone)).assertExists()
    }

    @Test
    fun aTileWithASymbolAndTheWholeRowOpens() {
        show()
        for (id in 1L..4L) assertTrue(compose.onAllNodes(hasTestTag(NotificationsKeys.recordingTile(id)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        val node = row(s(R.string.liveTv_recordings_detail_notFound)).fetchSemanticsNode()
        assertEquals(s(R.string.liveTv_recordings_choice_open), node.config[SemanticsActions.OnClick].label)
        node.config[SemanticsActions.OnClick].action?.invoke()
        assertEquals(listOf(3L), opened)
    }
}
