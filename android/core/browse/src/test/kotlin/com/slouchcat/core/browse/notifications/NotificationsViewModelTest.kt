package com.slouchcat.core.browse.notifications

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.Channel
import com.slouchcat.core.api.generated.models.EventType
import com.slouchcat.core.api.generated.models.Notification
import com.slouchcat.core.browse.testing.CHILD
import com.slouchcat.core.browse.testing.FakeChannels
import com.slouchcat.core.browse.testing.FakeDevicePush
import com.slouchcat.core.browse.testing.FakeNotifications
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.announcement
import com.slouchcat.core.browse.testing.notification
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.browse.testing.ulid
import com.slouchcat.core.media.DevicePushState
import com.slouchcat.core.media.LiveCount
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.NotificationTarget
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class NotificationsViewModelTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private fun TestScope.inbox(repository: FakeNotifications, badge: LiveCount = LiveCount()): NotificationsViewModel {
        val s = session(backgroundScope)
        settle()
        val vm = NotificationsViewModel(s, repository, badge)
        settle()
        return vm
    }

    private fun sample() = FakeNotifications(
        entries = mutableListOf(
            notification(1),
            notification(2, Notification.Kind.WISH_AVAILABLE, item = null, wishTitle = "Hidden title"),
            notification(3, read = true),
        ),
        open = mutableListOf(announcement(9)),
    )

    @Test
    fun theInboxCountsUnreadAndAnnouncementsForTheBell() = runTest(dispatcher) {
        val badge = LiveCount()
        val vm = inbox(sample(), badge)
        val state = vm.state.value
        assertEquals(3, state.entries.loaded.size)
        assertEquals(2, state.unread)
        assertEquals(listOf(9L), state.announcements.map { it.id })
        assertEquals(3, badge.count.value)
    }

    @Test
    fun aHigherBellWhileOpenReadsTheListAgain() = runTest(dispatcher) {
        val repository = sample()
        val badge = LiveCount()
        val vm = inbox(repository, badge)
        assertEquals(3, badge.count.value)
        // A push while the page is open: the server has a new entry, the bell reads 4.
        repository.entries.add(0, notification(4))
        badge.set(4)
        settle()
        assertEquals(4, vm.state.value.entries.loaded.size)
        assertEquals(3, vm.state.value.unread)
        assertEquals(4, badge.count.value)
        // A lower number (an entry read elsewhere) loads nothing more.
        val pages = repository.calls.count { it == "page:0" }
        badge.set(1)
        settle()
        assertEquals(pages, repository.calls.count { it == "page:0" })
    }

    @Test
    fun openingAnEntryMarksItReadAndSaysWhereItLeads() = runTest(dispatcher) {
        val repository = sample()
        val badge = LiveCount()
        val vm = inbox(repository, badge)
        val first = vm.state.value.entries.loaded[0]
        assertEquals(NotificationTarget.Item(ulid(1)), vm.onOpen(first))
        settle()
        assertTrue("read:1" in repository.calls)
        assertFalse(vm.state.value.isUnread(first))
        assertEquals(1, vm.state.value.unread)
        assertEquals(2, badge.count.value)
        // A wish whose title the profile does not see leads to «Meine Wünsche».
        assertEquals(NotificationTarget.Wishes, vm.onOpen(vm.state.value.entries.loaded[1]))
        // A read entry is not marked again.
        vm.onOpen(vm.state.value.entries.loaded[2])
        settle()
        assertFalse("read:3" in repository.calls)
    }

    @Test
    fun markAllReadClearsTheBadge() = runTest(dispatcher) {
        val repository = sample()
        val badge = LiveCount()
        val vm = inbox(repository, badge)
        vm.onMarkAllRead()
        settle()
        assertEquals(0, vm.state.value.unread)
        assertTrue(vm.state.value.entries.loaded.none { vm.state.value.isUnread(it) })
        // The announcement still counts until it is acknowledged.
        assertEquals(1, badge.count.value)
        vm.onAcknowledge(vm.state.value.announcements.single())
        settle()
        assertTrue(vm.state.value.announcements.isEmpty())
        assertEquals(0, badge.count.value)
    }

    @Test
    fun aWithdrawnAnnouncementGoesToo() = runTest(dispatcher) {
        val repository = sample()
        val vm = inbox(repository)
        repository.open.clear()
        vm.onAcknowledge(vm.state.value.announcements.single())
        settle()
        assertTrue(vm.state.value.announcements.isEmpty())
    }

    @Test
    fun aFailedChangeTellsIt() = runTest(dispatcher) {
        val repository = sample()
        val vm = inbox(repository)
        val messages = mutableListOf<NotificationsMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        repository.changeFailure = ApiResult.Offline
        vm.onMarkAllRead()
        settle()
        assertEquals(listOf<NotificationsMessage>(NotificationsMessage.Failed), messages)
        assertEquals(2, vm.state.value.unread)
    }

    @Test
    fun anEmptyInboxIsEmpty() = runTest(dispatcher) {
        val vm = inbox(FakeNotifications())
        assertEquals(Loadable.Empty, vm.state.value.entries.items)
        assertTrue(vm.state.value.empty)
    }
}

@OptIn(ExperimentalCoroutinesApi::class)
class ChannelSettingsViewModelTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    @Test
    fun thePrimaryProfileChangesAChannel() = runTest(dispatcher) {
        val repository = FakeChannels()
        val push = FakeDevicePush(DevicePushState.On)
        val s = session(backgroundScope)
        settle()
        val vm = ChannelSettingsViewModel(s, repository, push)
        val messages = mutableListOf<ChannelMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        settle()
        assertTrue(vm.state.value.canChange)
        assertEquals(DevicePushState.On, vm.state.value.device)
        assertEquals(listOf("refresh"), push.calls)
        vm.onOpen(Channel.EMAIL)
        settle()
        assertEquals(true, vm.state.value.draft?.enabled)
        vm.onDraftEnabled(false)
        vm.onDraftEvent(EventType.WISH_STATUS, true)
        settle()
        vm.onSave()
        settle()
        assertTrue("update:email:false" in repository.calls)
        assertNull(vm.state.value.draft)
        assertEquals(false, vm.state.value.channel(Channel.EMAIL)?.enabled)
        assertTrue(EventType.WISH_STATUS in vm.state.value.channel(Channel.EMAIL)!!.events)
        vm.onTest(Channel.EMAIL)
        settle()
        assertEquals(listOf(ChannelMessage.Saved, ChannelMessage.TestSent), messages)
    }

    @Test
    fun anotherProfileOnlyLooks() = runTest(dispatcher) {
        val repository = FakeChannels()
        val s = session(backgroundScope, profile = CHILD)
        settle()
        val vm = ChannelSettingsViewModel(s, repository, null)
        settle()
        assertFalse(vm.state.value.canChange)
        assertEquals(DevicePushState.NotInBuild, vm.state.value.device)
        vm.onOpen(Channel.EMAIL)
        settle()
        assertNull(vm.state.value.draft)
        vm.onLinkTelegram()
        settle()
        assertFalse("link" in repository.calls)
    }

    @Test
    fun theServerRefusesAndThePageSaysWhy() = runTest(dispatcher) {
        val repository = FakeChannels().apply { changeFailure = ApiResult.NotAllowed("primary_profile_required") }
        val s = session(backgroundScope)
        settle()
        val vm = ChannelSettingsViewModel(s, repository, null)
        val messages = mutableListOf<ChannelMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        settle()
        vm.onOpen(Channel.PUSH)
        settle()
        vm.onSave()
        settle()
        assertEquals(listOf<ChannelMessage>(ChannelMessage.Failed("primary_profile_required")), messages)
        assertEquals(Channel.PUSH, vm.state.value.draft?.channel)
    }

    @Test
    fun theTelegramLinkCodeComesAndGoes() = runTest(dispatcher) {
        val repository = FakeChannels()
        val s = session(backgroundScope)
        settle()
        val vm = ChannelSettingsViewModel(s, repository, null)
        settle()
        vm.onLinkTelegram()
        settle()
        assertEquals("ABC123", vm.state.value.channel(Channel.TELEGRAM)?.telegram?.linkCode)
        vm.onUnlinkTelegram()
        settle()
        assertNull(vm.state.value.channel(Channel.TELEGRAM)?.telegram?.linkCode)
    }

    @Test
    fun theDeviceSwitchGoesToTheDevicePush() = runTest(dispatcher) {
        val push = FakeDevicePush(DevicePushState.Off)
        val s = session(backgroundScope)
        settle()
        val vm = ChannelSettingsViewModel(s, FakeChannels(channelsWithPushOff()), push)
        settle()
        assertTrue(vm.state.value.pushChannelOff)
        vm.onDevicePush(true)
        settle()
        assertEquals(DevicePushState.On, vm.state.value.device)
        vm.onDevicePush(false)
        settle()
        assertEquals(listOf("refresh", "enable", "disable"), push.calls)
    }

    private fun channelsWithPushOff() = com.slouchcat.core.browse.testing.channelSettings(pushEnabled = false).toMutableList()
}

/** W3 of the design review of 7b: the recording of an entry of the inbox, read once (like the web). */
@OptIn(ExperimentalCoroutinesApi::class)
class NotificationsRecordingLookupTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private fun recordingEntry(id: Long, recordingId: String, kind: Notification.Kind = Notification.Kind.RECORDING_FAILED) =
        notification(id, kind, item = null).copy(recordingId = recordingId)

    private fun TestScope.inboxWithRecordings(repository: FakeNotifications, recordings: FakeRecordings?): NotificationsViewModel {
        val s = session(backgroundScope)
        settle()
        val vm = NotificationsViewModel(s, repository, LiveCount(), recordings)
        settle()
        return vm
    }

    @Test
    fun theRecordingOfAnEntryIsReadOnceAndAGoneOneSaysSo() = runTest(dispatcher) {
        val recordings = FakeRecordings().apply { singles["rec-1"] = liveRecording(1) }
        val inbox = FakeNotifications(entries = mutableListOf(recordingEntry(1, "rec-1"), recordingEntry(2, "rec-2", Notification.Kind.RECORDING_INCOMPLETE), notification(3)))
        val vm = inboxWithRecordings(inbox, recordings)
        assertEquals(RecordingLookup.Found(liveRecording(1)), vm.state.value.recordings["rec-1"])
        assertEquals(RecordingLookup.Gone, vm.state.value.recordings["rec-2"])
        assertEquals(2, vm.state.value.recordings.size)
        // A new reading of the list (resume, a push) asks nothing again.
        vm.refresh()
        settle()
        assertEquals(listOf("recording rec-1", "recording rec-2"), recordings.calls)
    }

    @Test
    fun aFailedReadingKeepsTheFixedText() = runTest(dispatcher) {
        val recordings = FakeRecordings().apply { failures["recording"] = ApiResult.Offline }
        val vm = inboxWithRecordings(FakeNotifications(entries = mutableListOf(recordingEntry(1, "rec-1"))), recordings)
        assertNull(vm.state.value.recordings["rec-1"])
        assertEquals(listOf("recording rec-1"), recordings.calls)
    }

    /** A-3 of the second review of 7c: a reading that failed is asked again with the next reading of the list, an answered one not. */
    @Test
    fun aFailedReadingIsAskedAgainOnRefreshAnAnsweredOneNot() = runTest(dispatcher) {
        val recordings = FakeRecordings().apply {
            singles["rec-1"] = liveRecording(1)
            singles["rec-2"] = liveRecording(2)
            nextFailures["recording"] = ApiResult.Offline
        }
        val vm = inboxWithRecordings(FakeNotifications(entries = mutableListOf(recordingEntry(1, "rec-1"), recordingEntry(2, "rec-2"))), recordings)
        assertEquals(1, vm.state.value.recordings.size)
        val failed = listOf("rec-1", "rec-2").single { vm.state.value.recordings[it] == null }
        vm.refresh()
        settle()
        assertEquals(RecordingLookup.Found(liveRecording(failed.removePrefix("rec-").toInt())), vm.state.value.recordings[failed])
        assertEquals(3, recordings.calls.count { it.startsWith("recording ") })
        vm.refresh()
        settle()
        assertEquals(3, recordings.calls.count { it.startsWith("recording ") })
    }

    @Test
    fun withoutTheRepositoryNothingIsRead() = runTest(dispatcher) {
        val vm = inboxWithRecordings(FakeNotifications(entries = mutableListOf(recordingEntry(1, "rec-1"))), recordings = null)
        assertTrue(vm.state.value.recordings.isEmpty())
    }

    /**
     * H-h of the review of 7b: an entry that arrives while there is no server is not counted as
     * asked; once the server is back, the next reading of the list asks for its recording.
     */
    @Test
    fun withoutAServerTheRecordingIsAskedLater() = runTest(dispatcher) {
        val recordings = FakeRecordings().apply { singles["rec-1"] = liveRecording(1) }
        val servers = com.slouchcat.core.browse.testing.FakeServers(com.slouchcat.core.browse.testing.HTTP_SERVER)
        val s = session(backgroundScope, servers = servers)
        settle()
        val inbox = FakeNotifications(entries = mutableListOf(recordingEntry(1, "rec-1")))
        var first = true
        // The server goes while the first page is on its way (the setup is reset, for example).
        val going = object : com.slouchcat.core.media.data.NotificationsRepository by inbox {
            override suspend fun page(server: okhttp3.HttpUrl, offset: Int, limit: Int) = inbox.page(server, offset, limit).also {
                if (first) {
                    first = false
                    servers.flow.value = null
                    kotlinx.coroutines.yield()
                }
            }
        }
        val vm = NotificationsViewModel(s, going, LiveCount(), recordings)
        settle()
        assertTrue("nothing asked without a server", recordings.calls.isEmpty())
        servers.flow.value = com.slouchcat.core.browse.testing.HTTP_SERVER
        settle()
        vm.refresh()
        settle()
        assertEquals(listOf("recording rec-1"), recordings.calls)
        assertEquals(RecordingLookup.Found(liveRecording(1)), vm.state.value.recordings["rec-1"])
    }
}
