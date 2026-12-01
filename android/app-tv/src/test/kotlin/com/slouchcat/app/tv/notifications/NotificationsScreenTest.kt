package com.slouchcat.app.tv.notifications

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import com.slouchcat.app.tv.shell.ShellTags
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.Notification
import com.slouchcat.core.browse.testing.FakeDetails
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeNotifications
import com.slouchcat.core.browse.testing.FakeWishes
import com.slouchcat.core.browse.testing.announcement
import com.slouchcat.core.browse.testing.film
import com.slouchcat.core.browse.testing.itemRef
import com.slouchcat.core.browse.testing.notification
import com.slouchcat.core.strings.R
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * «Benachrichtigungen» with the remote (mockup `/notifications`, reference photo tv 35): from
 * «Einstellungen», the announcement with «Verstanden» first, the unread entries, an entry to its
 * title or to «Meine Wünsche» and back, «Alle als gelesen markieren», the empty inbox, a failure,
 * and the number on «Einstellungen» in the rail. The focus moves on after every change.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class NotificationsScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote

    private val notes = FakeNotifications(
        entries = mutableListOf(
            notification(1, item = itemRef(5, "Pilot Five")),
            notification(2, Notification.Kind.WISH_APPROVED, item = null, wishTitle = "Wished Two"),
            notification(3, read = true, item = itemRef(6, "Old Six")),
        ),
        open = mutableListOf(announcement(9, "Maintenance Nine")),
    )
    private val details = FakeDetails(film(5, title = "Pilot Five"))

    private fun show() = pages.show({ it.copy(home = FakeHome(), notifications = notes, wishes = FakeWishes(), detail = details, items = details) })

    /** «Einstellungen» from the rail, then down to «Benachrichtigungen», OK. */
    private fun open() {
        pages.openRail(pages.s(R.string.tv_settings_title))
        pages.waitFor(pages.s(R.string.notifications_title))
        repeat(MAX_ROWS) { if (!remote.focusedLabel().contains(pages.s(R.string.notifications_title))) remote.down() }
        remote.assertFocused(pages.s(R.string.notifications_title))
        remote.ok()
    }

    /** The entry «Einstellungen» of the rail says [text] (its number is read a moment after the rail is drawn). */
    private fun badgeSays(text: String) = compose.waitUntil(5_000) {
        runCatching { compose.onNodeWithTag(ShellTags.entry("settings")).assert(hasContentDescription(text, substring = true)) }.isSuccess
    }

    private fun unreadLabel(count: Int) = pages.context.resources.getQuantityString(R.plurals.notifications_unreadLabel, count, count)

    @Test
    fun theAnnouncementComesFirstAndAnEntryLeadsToItsTitle() {
        show()
        // Two unread entries and an announcement: the number on «Einstellungen».
        badgeSays(unreadLabel(3))
        open()
        pages.waitFor("Maintenance Nine")
        // The page counts as the rail and the row: two entries and the announcement (code review m-6).
        pages.waitFor(pages.context.resources.getQuantityString(R.plurals.notifications_summary, 3, 3))
        remote.assertFocused(pages.s(R.string.announcements_acknowledge))
        remote.assertFocused("Maintenance Nine")
        remote.assertEveryControlReachable(pages.page)
        // «Verstanden»: the card goes, the focus to «Alle als gelesen markieren».
        remote.ok()
        compose.waitUntil(5_000) { notes.calls.contains("ack:9") }
        remote.settle()
        remote.assertFocused(pages.s(R.string.notifications_markAllRead))
        remote.down()
        remote.assertFocused("Pilot Five")
        remote.ok()
        pages.waitFor(pages.s(R.string.tv_item_more))
        assertTrue(notes.calls.contains("read:1"))
        remote.back()
        remote.assertFocused("Pilot Five")
        badgeSays(unreadLabel(1))
    }

    @Test
    fun anEntryAboutAWishLeadsToMyWishes() {
        show()
        open()
        pages.waitFor("Wished Two")
        repeat(MAX_ROWS) { if (!remote.focusedLabel().contains("Wished Two")) remote.down() }
        remote.assertFocused(pages.s(R.string.notifications_wish_approved))
        remote.ok()
        pages.waitFor(pages.s(R.string.wishes_page_empty_title))
        remote.assertFocused(pages.s(R.string.wishes_area_mine))
        // Back returns to the entry, as from a title (code review m-7); the rail's «Einstellungen» opens its own first page.
        remote.back()
        pages.waitFor("Wished Two")
        remote.assertFocused("Wished Two")
        pages.openRail(pages.s(R.string.tv_settings_title))
        pages.waitFor(pages.s(R.string.tv_settings_switchPane))
    }

    @Test
    fun markAllReadMovesTheFocusToTheList() {
        notes.open.clear()
        show()
        open()
        pages.waitFor("Pilot Five")
        // Without an announcement the first unread entry has the focus.
        remote.assertFocused("Pilot Five")
        // The focus is visible on an entry.
        val entry = { text: String -> compose.onNode(hasContentDescription(text, substring = true) and androidx.compose.ui.test.hasClickAction()) }
        remote.assertFocusVisible(entry("Pilot Five"), entry("Wished Two"))
        remote.assertFocused("Pilot Five")
        remote.up()
        remote.assertFocused(pages.s(R.string.notifications_markAllRead))
        remote.ok()
        compose.waitUntil(5_000) { notes.calls.contains("readAll") }
        pages.waitFor(pages.s(R.string.tv_notifications_allRead))
        remote.assertFocused("Pilot Five")
    }

    @Test
    fun anEmptyInboxLeadsToStartAndAFailureOffersRetry() {
        notes.entries.clear()
        notes.open.clear()
        show()
        open()
        pages.waitFor(pages.s(R.string.notifications_empty_title))
        remote.assertFocused(pages.s(R.string.app_lists_toStart))
        remote.back()
        notes.failure = ApiResult.Offline
        remote.ok()
        pages.waitFor(pages.s(R.string.app_state_retry))
        remote.assertFocused(pages.s(R.string.app_state_retry))
        notes.failure = null
        notes.entries += notification(4, item = itemRef(5, "Pilot Five"))
        remote.ok()
        pages.waitFor("Pilot Five")
        remote.assertFocused("Pilot Five")
    }

    @Test
    fun aRefusedAcknowledgementKeepsTheCardAndTheFocus() {
        show()
        notes.changeFailure = ApiResult.Offline
        open()
        pages.waitFor("Maintenance Nine")
        remote.ok()
        compose.waitUntil(5_000) { notes.calls.contains("ack:9") }
        pages.waitFor(pages.s(R.string.app_state_failed))
        // The card stays, the focus is on the next control, not lost.
        pages.waitFor("Maintenance Nine")
        remote.assertFocused(pages.s(R.string.notifications_markAllRead))
        remote.up()
        remote.assertFocused(pages.s(R.string.announcements_acknowledge))
    }

    /**
     * Contract 1.49.0: the entries about live TV say what the entry names (title, time, channel),
     * and a kind of a newer server is a general entry that leads nowhere (`08` O-1, AK-L-292).
     */
    @Test
    fun liveEntriesAndAnUnknownKindHaveTheirOwnText() {
        notes.open.clear()
        notes.entries.clear()
        notes.entries += notification(1, Notification.Kind.LIVE_REMINDER, item = null).copy(
            live = com.slouchcat.core.api.generated.models.NotificationLive(ref = "r1", title = "Testsendung Eins", channelId = 5, channelName = "Testsender 5", at = 1_000_000),
        )
        notes.entries += notification(2, Notification.Kind.LIVE_REMINDER_DROPPED, item = null).copy(
            live = com.slouchcat.core.api.generated.models.NotificationLive(ref = "r2", title = "Testsendung Zwei", reason = "missing"),
        )
        notes.entries += notification(3, Notification.Kind.UNKNOWN_DEFAULT_OPEN_API, item = null)
        show()
        open()
        pages.waitFor(pages.s(R.string.notifications_live_reminder))
        remote.assertFocused("Testsendung Eins")
        remote.assertFocused("Testsender 5")
        remote.down()
        remote.assertFocused(pages.s(R.string.notifications_live_gone, "Testsendung Zwei"))
        remote.assertFocused(pages.s(R.string.notifications_live_reminder_dropped))
        remote.down()
        remote.assertFocused(pages.s(R.string.notifications_other))
        remote.assertFocused(pages.s(R.string.notifications_otherBody))
        // A general entry is read when opened and stays on the page.
        remote.ok()
        compose.waitUntil(5_000) { notes.calls.contains("read:3") }
        remote.assertFocused(pages.s(R.string.notifications_other))
        remote.assertEveryControlReachable(pages.page)
    }

    /**
     * Contract 1.52.0 (stage 5, `14` LS-23): the entries about recordings and the replaced PIN say what
     * the entry names, the reason of a failed one in words, the profile of a refused one; the PIN
     * entry has no target.
     */
    @Test
    fun recordingEntriesHaveTheirOwnText() {
        notes.open.clear()
        notes.entries.clear()
        notes.entries += notification(1, Notification.Kind.LIVE_RECORDING_DONE, item = null).copy(
            live = com.slouchcat.core.api.generated.models.NotificationLive(ref = "rec-1", title = "Testsendung Fertig"),
        )
        notes.entries += notification(2, Notification.Kind.LIVE_RECORDING_FAILED, item = null).copy(
            live = com.slouchcat.core.api.generated.models.NotificationLive(ref = "rec-2", title = "Testsendung Fehler", reason = "quota_full"),
        )
        notes.entries += notification(3, Notification.Kind.LIVE_QUOTA_REJECTED_PROFILE, item = null).copy(
            live = com.slouchcat.core.api.generated.models.NotificationLive(ref = "rec-3", profileName = "Mia"),
        )
        notes.entries += notification(4, Notification.Kind.PROFILE_PIN_CHANGED, item = null)
        show()
        open()
        pages.waitFor(pages.s(R.string.notifications_live_recording_done))
        remote.assertFocused(pages.s(R.string.notifications_live_recordingDone, "Testsendung Fertig"))
        remote.down()
        remote.assertFocused(pages.s(R.string.notifications_live_recordingFailed, "Testsendung Fehler", pages.s(R.string.live_recordings_fail_quota_full)))
        remote.assertFocused(pages.s(R.string.notifications_live_recording_failed))
        remote.down()
        remote.assertFocused(pages.s(R.string.notifications_live_quotaProfile, "Mia"))
        remote.down()
        remote.assertFocused(pages.s(R.string.notifications_live_pinChanged))
        remote.assertFocused(pages.s(R.string.notifications_profile_pin_changed))
        // No target: it is read and the page stays.
        remote.ok()
        compose.waitUntil(5_000) { notes.calls.contains("read:4") }
        remote.assertFocused(pages.s(R.string.notifications_live_pinChanged))
    }

    /** Eighth amendment to question 37: a deleted channel cancelled appointments; the entry says how many in words of its own. */
    @Test
    fun theEntryOfADeletedChannelHasItsOwnText() {
        notes.open.clear()
        notes.entries.clear()
        notes.entries += notification(1, Notification.Kind.LIVE_CHANNEL_GONE, item = null).copy(
            live = com.slouchcat.core.api.generated.models.NotificationLive(ref = "rec-1", channelId = 3, channelName = "Testsender 3", count = 2),
        )
        show()
        open()
        pages.waitFor(pages.s(R.string.notifications_live_channel_gone))
        val title = pages.context.resources.getQuantityString(R.plurals.notifications_live_channelGone, 2, 2, "Testsender 3")
        remote.assertFocused(title)
        remote.assertFocused(pages.s(R.string.notifications_live_channel_gone))
        // OK reads it and leads to the recordings (the target LiveInboxTarget.Recordings, core/media).
        remote.ok()
        compose.waitUntil(5_000) { notes.calls.contains("read:1") }
    }

    private companion object {
        const val MAX_ROWS = 8
    }
}
