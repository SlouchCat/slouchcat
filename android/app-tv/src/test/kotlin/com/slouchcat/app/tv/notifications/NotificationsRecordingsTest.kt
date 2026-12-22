package com.slouchcat.app.tv.notifications

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.livetv.LastLiveChannel
import com.slouchcat.app.tv.livetv.LiveChannels
import com.slouchcat.app.tv.livetv.LiveTvFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.recordings.RecordingDetailKeys
import com.slouchcat.app.tv.recordings.RecordingsPageKeys
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.Notification
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeNotifications
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.FakeWishes
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.notification
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import kotlin.coroutines.EmptyCoroutineContext
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * The entries about TV recordings in «Benachrichtigungen» (concept 32, 15; web `NotificationsPage`,
 * the phone's inbox): «Aufnahme unvollständig» and «Aufnahme fehlgeschlagen» with their own sign,
 * «Titel · Sender» and the minutes missing as the server answers now, «nicht mehr da» after a 404;
 * OK opens the recording's details (gone: the page says so), an entry without a recording the page
 * «Aufnahmen»; without the TV right no entry leads anywhere.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class NotificationsRecordingsTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val live = LiveTvFeature(
        player = { _, _ -> FakeLiveTvPlayer() },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(emptyList(), emptyList())) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
    )

    /** Ten minutes missing; the second one is gone (404); the third names no recording. */
    private val notes = FakeNotifications(
        entries = mutableListOf(
            entry(1, Notification.Kind.RECORDING_INCOMPLETE, "rec-1"),
            entry(2, Notification.Kind.RECORDING_FAILED, "rec-2"),
            entry(3, Notification.Kind.RECORDING_FAILED, null),
        ),
    )
    private val recordings = FakeRecordings().apply {
        singles["rec-1"] = liveRecording(1, LiveRecordingState.LiveRecordingStateIncomplete).copy(missingSeconds = 600)
    }

    private fun entry(id: Long, kind: Notification.Kind, recording: String?) = notification(id, kind, item = null).copy(recordingId = recording)

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun show(liveTv: Boolean, gate: kotlinx.coroutines.CompletableDeferred<Unit>? = null) {
        val auth = FakeAuth().apply {
            info = ApiResult.Ok(sessionInfo().copy(liveTv = liveTv))
            sessionGate = gate
        }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), notifications = notes, wishes = FakeWishes(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.app_radio_title))
        pages.openRail(s(R.string.tv_settings_title))
        pages.waitFor(s(R.string.notifications_title))
        repeat(MAX_ROWS) { if (!remote.focusedLabel().contains(s(R.string.notifications_title))) remote.down() }
        remote.assertFocused(s(R.string.notifications_title))
        remote.ok()
        pages.waitFor(s(R.string.notifications_recording_incomplete))
    }

    /** «SRF 1 · SRF 1 · 10 Minuten fehlen.» as the page writes it (the count as text, `pluralCount`). */
    private fun missingText(minutes: Int): String {
        val line = s(R.string.notifications_recordingContext, "SRF 1", "SRF 1")
        val template = pages.context.resources.getQuantityText(R.plurals.notifications_recordingMissing, minutes).toString().replace("%1\$d", "%1\$s")
        return String.format(template, minutes.toString(), line)
    }

    @Test
    fun anEntryAboutARecordingSaysWhatBecameOfItAndOpensItsDetails() {
        show(liveTv = true)
        compose.waitUntil(5_000) { recordings.calls.contains("recording rec-2") }
        pages.waitFor(missingText(10))
        // The first unread entry has the focus: its kind, «Titel · Sender» and the minutes missing.
        remote.assertFocused(s(R.string.notifications_recording_incomplete))
        remote.assertFocused(missingText(10))
        assertTrue(exists(NotificationsKeys.recordingSign(1)))
        remote.assertEveryControlReachable(pages.page)
        remote.ok()
        compose.waitUntil(5_000) { exists(RecordingDetailKeys.PAGE) }
        assertTrue(notes.calls.contains("read:1"))
        remote.back()
        pages.waitFor(s(R.string.notifications_recording_incomplete))
        remote.assertFocused(missingText(10))
        // Gone (404): «nicht mehr da»; its page says so with a way back, no crash.
        remote.down()
        remote.assertFocused(s(R.string.notifications_recording_failed))
        remote.assertFocused(s(R.string.liveTv_recordings_detail_notFound))
        assertTrue(exists(NotificationsKeys.recordingSign(2)))
        remote.ok()
        compose.waitUntil(5_000) { exists(RecordingDetailKeys.BACK) }
        pages.waitFor(s(R.string.liveTv_recordings_detail_notFound))
        remote.back()
        pages.waitFor(s(R.string.notifications_recording_incomplete))
        // Without a recording: the fixed words, OK opens «Aufnahmen».
        repeat(MAX_ROWS) { if (!remote.focusedLabel().contains(s(R.string.notifications_recordingAlone))) remote.down() }
        remote.assertFocused(s(R.string.notifications_recordingAlone))
        remote.ok()
        compose.waitUntil(5_000) { exists(RecordingsPageKeys.PAGE) }
        remote.back()
        pages.waitFor(s(R.string.notifications_recording_incomplete))
        remote.assertFocused(s(R.string.notifications_recordingAlone))
    }

    @Test
    fun withoutTheTvRightAnEntryAboutARecordingLeadsNowhere() {
        show(liveTv = false)
        remote.assertFocused(s(R.string.notifications_recording_incomplete))
        remote.ok()
        compose.waitUntil(5_000) { notes.calls.contains("read:1") }
        remote.settle()
        assertTrue(!exists(RecordingDetailKeys.PAGE))
        remote.assertFocused(s(R.string.notifications_recording_incomplete))
        repeat(MAX_ROWS) { if (!remote.focusedLabel().contains(s(R.string.notifications_recordingAlone))) remote.down() }
        remote.ok()
        remote.settle()
        assertTrue(!exists(RecordingsPageKeys.PAGE))
        remote.assertFocused(s(R.string.notifications_recordingAlone))
    }

    /** N-8 of the code review of 7c: without the TV right the inbox asks for no recording of its entries. */
    @Test
    fun withoutTheTvRightNoRecordingIsAskedFor() {
        show(liveTv = false)
        remote.settle()
        assertTrue(recordings.calls.toString(), recordings.calls.none { it.startsWith("recording") })
    }

    /** L-3 of the review of the correction round of 7c: the TV right that comes after the inbox opened still brings the recordings of its entries. */
    @Test
    fun theTvRightThatComesLateStillBringsTheRecordings() {
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
        show(liveTv = true, gate = gate)
        remote.settle()
        assertTrue(recordings.calls.toString(), recordings.calls.none { it.startsWith("recording") })
        gate.complete(Unit)
        compose.waitUntil(5_000) { recordings.calls.contains("recording rec-1") }
        pages.waitFor(missingText(10))
        remote.assertFocused(missingText(10))
    }

    private companion object {
        const val MAX_ROWS = 8
    }
}
