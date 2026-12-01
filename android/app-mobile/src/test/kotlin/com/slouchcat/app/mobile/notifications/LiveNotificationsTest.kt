package com.slouchcat.app.mobile.notifications

import android.content.Context
import androidx.compose.material3.SnackbarHostState
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isToggleable
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.Channel
import com.slouchcat.core.api.generated.models.ChannelSetting
import com.slouchcat.core.api.generated.models.ChannelSettingUpdate
import com.slouchcat.core.api.generated.models.ChannelSettings
import com.slouchcat.core.api.generated.models.EventType
import com.slouchcat.core.api.generated.models.LiveNotifyTitles
import com.slouchcat.core.api.generated.models.Notification
import com.slouchcat.core.api.generated.models.NotificationLive
import com.slouchcat.core.api.generated.models.ProfileAnnouncement
import com.slouchcat.core.browse.notifications.ChannelDraft
import com.slouchcat.core.browse.notifications.ChannelSettingsUiState
import com.slouchcat.core.browse.notifications.NotificationsUiState
import com.slouchcat.core.browse.testing.FakeChannels
import com.slouchcat.core.browse.testing.SERVER_IMAGES
import com.slouchcat.core.browse.testing.channelSettings
import com.slouchcat.core.browse.testing.notification
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.DevicePushState
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import com.slouchcat.core.browse.notifications.ChannelMessage
import com.slouchcat.core.browse.notifications.ChannelSettingsViewModel
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.media.data.ChannelsRepository
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import okhttp3.HttpUrl
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private const val PHONE = "w412dp-h915dp"
private const val TABLET = "w1280dp-h800dp-land"

private fun s(id: Int, vararg args: Any): String = ApplicationProvider.getApplicationContext<Context>().getString(id, *args)

/** A time of day as the bell writes it. */
private fun time(ms: Long): String = android.text.format.DateFormat.getTimeFormat(ApplicationProvider.getApplicationContext<Context>()).format(java.util.Date(ms))

private const val AT = 1_796_000_000_000L

private fun liveEntry(id: Long, kind: Notification.Kind, live: NotificationLive?) = notification(id, kind, item = null).copy(live = live)

/**
 * The bell of the phone app with the three kinds of live TV (concept 28 stage 2, `14` LS-23, rule
 * 8, AK-L-292): each says what happened as it was written («Erinnerung an eine Sendung»,
 * «Testsendung um 20:05 auf Testsender 1», «… beginnt neu um …», «… steht nicht mehr im Programm.»);
 * a kind of a newer server is a general entry, never a crash.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveNotificationsScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val recorder = object : NotificationsEvents {
        override fun onBack() { events += "back" }
        override fun onRetry() { events += "retry" }
        override fun onMore() { events += "more" }
        override fun onOpen(entry: Notification) { events += "open:${entry.id}" }
        override fun onMarkAllRead() { events += "readAll" }
        override fun onAcknowledge(announcement: ProfileAnnouncement) { events += "ack:${announcement.id}" }
        override val onSettings: () -> Unit = { events += "settings" }
    }

    private val entries = listOf(
        liveEntry(1, Notification.Kind.LIVE_REMINDER, NotificationLive(ref = "1-1-aa", title = "Testsendung", channelId = 1, channelName = "Testsender 1", at = AT)),
        liveEntry(2, Notification.Kind.LIVE_SCHEDULE_MOVED, NotificationLive(ref = "2-2-bb", title = "Testkrimi", channelId = 2, channelName = "Testsender 2", at = AT + 600_000, previousAt = AT, reason = "moved")),
        liveEntry(3, Notification.Kind.LIVE_REMINDER_DROPPED, NotificationLive(ref = "3-3-cc", title = "Testshow")),
        liveEntry(4, Notification.Kind.UNKNOWN_DEFAULT_OPEN_API, null),
    )

    private fun page() {
        compose.setContent { SlouchcatTheme { NotificationsScreen(NotificationsUiState(entries = Paged(Loadable.Ready(entries), total = 4), unread = 4), SERVER_IMAGES, recorder, SnackbarHostState()) } }
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        val startsAt = s(R.string.notifications_live_startsAt, "Testsendung", time(AT), "Testsender 1")
        compose.onNode(hasText(startsAt), useUnmergedTree = true).assertExists()
        compose.onNode(hasText(s(R.string.notifications_live_reminder)), useUnmergedTree = true).assertExists()
        compose.onNode(hasText(s(R.string.notifications_live_movedTo, "Testkrimi", time(AT + 600_000), "Testsender 2")), useUnmergedTree = true).assertExists()
        compose.onNode(hasText(s(R.string.notifications_live_gone, "Testshow")), useUnmergedTree = true).assertExists()
        compose.onNode(hasText(s(R.string.notifications_otherBody)), useUnmergedTree = true).assertExists()
        compose.reveal(compose.onNode(hasContentDescription(startsAt, substring = true) and hasClickAction())).performClick()
        compose.reveal(compose.onNode(hasContentDescription(s(R.string.notifications_other), substring = true) and hasClickAction())).performClick()
        assertEquals(listOf("open:1", "open:4"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun livePhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun liveTablet() = page()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun livePhoneLargeFont() = page()
}

/**
 * «Einstellungen › Benachrichtigungen» with live TV (concept 28 stage 2, `14` LS-22, SM-56): the
 * block «Live-TV» with «Titel und Sender in Meldungen nach aussen nennen» (off by default, locked
 * for a profile with a PIN), and «Live-TV: Erinnerungen» in the sheet of a channel; neither on a
 * server before 1.49.0.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveChannelSettingsScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val recorder = object : ChannelSettingsEvents {
        override fun onBack() { events += "back" }
        override fun onRetry() { events += "retry" }
        override fun onOpen(channel: Channel) { events += "open:${channel.value}" }
        override fun onClose() { events += "close" }
        override fun onDraftEnabled(on: Boolean) { events += "enabled:$on" }
        override fun onDraftEvent(event: EventType, on: Boolean) { events += "event:${event.value}:$on" }
        override fun onSave() { events += "save" }
        override fun onTest(channel: Channel) { events += "test:${channel.value}" }
        override fun onLinkTelegram() { events += "link" }
        override fun onUnlinkTelegram() { events += "unlink" }
        override fun onDevicePush(on: Boolean) { events += "push:$on" }
        override fun onAllowNotifications() { events += "allow" }
        override val onSwitchProfile: () -> Unit = { events += "profiles" }
        override fun onLiveTitles(on: Boolean) { events += "titles:$on" }
    }
    private val state = ChannelSettingsUiState(Loadable.Ready(channelSettings()), canChange = true, device = DevicePushState.On)

    private fun show(state: ChannelSettingsUiState = this.state, titles: LiveNotifyTitles? = LiveNotifyTitles(enabled = false, pinLocked = false), reminderEvent: Boolean = true) =
        compose.setContent { SlouchcatTheme { ChannelSettingsScreen(state, false, recorder, SnackbarHostState(), titles = titles, reminderEvent = reminderEvent) } }

    private fun page() {
        show()
        val switch = hasText(s(R.string.settings_notifications_liveTitles_label)) and isToggleable()
        compose.reveal(compose.onNode(switch)).assertIsOff()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNode(switch)).performClick()
        assertEquals(listOf("titles:true"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun titlesPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun titlesTablet() = page()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun titlesPhoneLargeFont() = page()

    @Test @Config(qualifiers = PHONE)
    fun aProfileWithAPinNeverNamesTitles() {
        show(titles = LiveNotifyTitles(enabled = true, pinLocked = true))
        compose.reveal(compose.onNode(hasText(s(R.string.settings_notifications_liveTitles_pinLocked)))).assertExists()
        compose.onNode(hasText(s(R.string.settings_notifications_liveTitles_label)) and isToggleable()).assertIsOff().assertIsNotEnabled()
    }

    @Test @Config(qualifiers = PHONE)
    fun theSheetOffersTheReminders() {
        show(state.copy(draft = ChannelDraft(Channel.PUSH, enabled = true, events = setOf(EventType.NEW_CONTENT))))
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNode(hasText(s(R.string.settings_notifications_events_live_reminder)) and isToggleable())).performClick()
        assertEquals(listOf("event:live_reminder:true"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun anOlderServerShowsNoneOfIt() {
        show(state.copy(draft = ChannelDraft(Channel.PUSH, enabled = true, events = emptySet())), titles = null, reminderEvent = false)
        assertEquals(0, compose.onAllNodes(hasText(s(R.string.settings_notifications_events_live_reminder))).fetchSemanticsNodes().size)
        assertEquals(0, compose.onAllNodes(hasText(s(R.string.settings_notifications_liveTitles_label))).fetchSemanticsNodes().size)
    }
}

/** The switch travels with the stored state of the push channel, and goes back when the server refuses. */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveTitlesModelTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private class Recording(private val inner: FakeChannels, var titles: LiveNotifyTitles?) : ChannelsRepository by inner {
        val updates = mutableListOf<Pair<Channel, ChannelSettingUpdate>>()
        var refuse: ApiResult<Nothing>? = null
        var reads = 0
        override suspend fun channels(server: HttpUrl): ApiResult<ChannelSettings> {
            reads++
            return (inner.channels(server) as ApiResult.Ok).let { ApiResult.Ok(it.value.copy(liveTitles = titles)) }
        }
        override suspend fun update(server: HttpUrl, channel: Channel, update: ChannelSettingUpdate): ApiResult<ChannelSetting> {
            updates += channel to update
            refuse?.let { return it }
            return inner.update(server, channel, update)
        }
    }

    @Test
    fun theSwitchGoesWithThePushChannelAsStored() = runTest(dispatcher) {
        val fake = Recording(FakeChannels(), LiveNotifyTitles(enabled = false, pinLocked = false))
        val channels = LiveTitlesChannels(fake)
        val s = session(backgroundScope)
        settle()
        // The page's model reads the channels; the switch's model reads nothing more.
        val page = ChannelSettingsViewModel(s, channels, null)
        val vm = LiveTitlesModel(s, channels)
        val messages = mutableListOf<ChannelMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        settle()
        assertEquals(1, fake.reads)
        assertEquals(false, vm.titles.value?.enabled)
        vm.onTitles(true)
        settle()
        val (channel, update) = fake.updates.single()
        val push = channelSettings().first { it.channel == Channel.PUSH }
        assertEquals(Channel.PUSH, channel)
        assertEquals(ChannelSettingUpdate(enabled = push.enabled, events = push.events, liveTitles = true), update)
        assertEquals(true, vm.titles.value?.enabled)
        assertEquals(listOf<ChannelMessage>(ChannelMessage.Saved), messages)
        assertTrue(page.state.value.channels is Loadable.Ready)
    }

    @Test
    fun aRefusalPutsTheSwitchBack() = runTest(dispatcher) {
        val fake = Recording(FakeChannels(), LiveNotifyTitles(enabled = false, pinLocked = false)).apply { refuse = ApiResult.Failed(422, "not_allowed") }
        val channels = LiveTitlesChannels(fake)
        val s = session(backgroundScope)
        settle()
        ChannelSettingsViewModel(s, channels, null)
        val vm = LiveTitlesModel(s, channels)
        val messages = mutableListOf<ChannelMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        settle()
        vm.onTitles(true)
        settle()
        assertEquals(false, vm.titles.value?.enabled)
        assertEquals(listOf<ChannelMessage>(ChannelMessage.Failed("not_allowed")), messages)
    }

    @Test
    fun aProfileWithAPinAndAnOlderServerSendNothing() = runTest(dispatcher) {
        for (titles in listOf(LiveNotifyTitles(enabled = false, pinLocked = true), null)) {
            val fake = Recording(FakeChannels(), titles)
            val channels = LiveTitlesChannels(fake)
            val s = session(backgroundScope)
            settle()
            ChannelSettingsViewModel(s, channels, null)
            val vm = LiveTitlesModel(s, channels)
            settle()
            assertEquals(titles, vm.titles.value)
            vm.onTitles(true)
            settle()
            assertTrue(fake.updates.isEmpty())
        }
    }
}
