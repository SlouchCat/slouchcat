package com.slouchcat.app.mobile.notifications

import android.content.Context
import androidx.compose.material3.SnackbarHostState
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.Notification
import com.slouchcat.core.api.generated.models.NotificationLive
import com.slouchcat.core.api.generated.models.ProfileAnnouncement
import com.slouchcat.core.browse.notifications.NotificationsUiState
import com.slouchcat.core.browse.testing.SERVER_IMAGES
import com.slouchcat.core.browse.testing.notification
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private const val PHONE = "w412dp-h915dp"
private const val TABLET = "w1280dp-h800dp-land"

private fun s(id: Int, vararg args: Any): String = ApplicationProvider.getApplicationContext<Context>().getString(id, *args)

private fun plural(id: Int, n: Int, vararg args: Any): String =
    ApplicationProvider.getApplicationContext<Context>().resources.getQuantityString(id, n, *args)

private fun time(ms: Long): String = android.text.format.DateFormat.getTimeFormat(ApplicationProvider.getApplicationContext<Context>()).format(java.util.Date(ms))

private const val AT = 1_796_000_000_000L

private fun entry(id: Long, kind: Notification.Kind, live: NotificationLive?) = notification(id, kind, item = null).copy(live = live)

/**
 * The bell of the phone app with the eleven kinds of stage 5 (concept 28 `11` 11, `14` LS-23, contract
 * 1.52.0, rule 8): each names what happened in words of its own (never «Diese Fassung der App kennt
 * diese Art noch nicht.»), the reason of a failed recording in words, a moved appointment of a
 * recording apart from a moved reminder; every entry is a labelled button of 48 dp.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRecordingNotificationsScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val opened = mutableListOf<Long>()
    private val events = object : NotificationsEvents {
        override fun onBack() = Unit
        override fun onRetry() = Unit
        override fun onMore() = Unit
        override fun onOpen(entry: Notification) {
            opened += entry.id
        }
        override fun onMarkAllRead() = Unit
        override fun onAcknowledge(announcement: ProfileAnnouncement) = Unit
        override val onSettings: () -> Unit = {}
    }

    private val entries = listOf(
        entry(1, Notification.Kind.LIVE_RECORDING_DONE, NotificationLive(ref = "01JREC1", title = "Testsendung")),
        entry(2, Notification.Kind.LIVE_RECORDING_INCOMPLETE, NotificationLive(ref = "01JREC2", title = "Testkrimi")),
        entry(3, Notification.Kind.LIVE_RECORDING_FAILED, NotificationLive(ref = "01JREC3", title = "Testshow", reason = "quota_full")),
        entry(4, Notification.Kind.LIVE_RECORDING_REJECTED, NotificationLive(ref = "01JREC4", title = "Testfilm", reason = "a_reason_of_a_newer_server")),
        entry(5, Notification.Kind.LIVE_QUOTA_REJECTED_PROFILE, NotificationLive(ref = "01JREC5", profileName = "Testkind")),
        entry(6, Notification.Kind.LIVE_SCHEDULE_UNCLEAR, NotificationLive(ref = "01JREC6", title = "Testquiz")),
        entry(7, Notification.Kind.LIVE_SCHEDULE_CONFLICT, NotificationLive(ref = "01JREC7", title = "Testmagazin")),
        entry(8, Notification.Kind.LIVE_RECORDING_DELETED, NotificationLive(ref = "01JREC8", title = "Testserie")),
        entry(9, Notification.Kind.PROFILE_PIN_CHANGED, null),
        entry(10, Notification.Kind.LIVE_SCHEDULE_MOVED, NotificationLive(ref = "01JREC10", title = "Testreportage", channelId = 2, channelName = "Testsender 2", at = AT, previousAt = AT - 300_000)),
        entry(11, Notification.Kind.LIVE_CHANNEL_GONE, NotificationLive(ref = "01JREC11", channelId = 3, channelName = "Testsender 3", count = 2)),
    )

    private fun page() {
        compose.setContent { SlouchcatTheme { NotificationsScreen(NotificationsUiState(entries = Paged(Loadable.Ready(entries), total = entries.size), unread = entries.size), SERVER_IMAGES, events, SnackbarHostState()) } }
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        val said = listOf(
            s(R.string.notifications_live_recordingDone, "Testsendung") to s(R.string.notifications_live_recording_done),
            s(R.string.notifications_live_recordingIncomplete, "Testkrimi") to s(R.string.notifications_live_recording_incomplete),
            s(R.string.notifications_live_recordingFailed, "Testshow", s(R.string.live_recordings_fail_quota_full)) to s(R.string.notifications_live_recording_failed),
            s(R.string.notifications_live_recordingFailed, "Testfilm", s(R.string.live_recordings_fail_unknown)) to s(R.string.notifications_live_recording_rejected),
            s(R.string.notifications_live_quotaProfile, "Testkind") to s(R.string.notifications_live_quota_rejected_profile),
            s(R.string.notifications_live_scheduleUnclear, "Testquiz") to s(R.string.notifications_live_schedule_unclear),
            s(R.string.notifications_live_scheduleConflict, "Testmagazin") to s(R.string.notifications_live_schedule_conflict),
            s(R.string.notifications_live_recordingDeleted, "Testserie") to s(R.string.notifications_live_recording_deleted),
            s(R.string.notifications_live_pinChanged) to s(R.string.notifications_profile_pin_changed),
            s(R.string.notifications_live_recordingMoved, "Testreportage", time(AT), "Testsender 2") to s(R.string.notifications_live_schedule_moved_recording),
            plural(R.plurals.notifications_live_channelGone, 2, 2, "Testsender 3") to s(R.string.notifications_live_channel_gone),
        )
        said.forEach { (title, context) ->
            compose.onNode(hasText(title), useUnmergedTree = true).assertExists()
            compose.onNode(hasText(context), useUnmergedTree = true).assertExists()
        }
        compose.onNode(hasText(s(R.string.notifications_otherBody)), useUnmergedTree = true).assertDoesNotExist()
        compose.reveal(compose.onNode(hasContentDescription(said[0].first, substring = true) and hasClickAction())).performClick()
        compose.reveal(compose.onNode(hasContentDescription(said[9].first, substring = true) and hasClickAction())).performClick()
        assertEquals(listOf(1L, 10L), opened)
    }

    @Test @Config(qualifiers = PHONE)
    fun recordingEntriesPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun recordingEntriesTablet() = page()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun recordingEntriesPhoneLargeFont() = page()
}
