package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveRecordingAllOfOwnedByOtherProfile
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingBriefProgress
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingPageCounts
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.browse.live.LiveGapSummary
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingOrigin
import com.slouchcat.core.browse.live.LiveRecordingsUi
import com.slouchcat.core.browse.live.playOffer
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import com.slouchcat.app.tv.player.timecode
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.RobolectricTestRunner

/**
 * The D-pad tests of LS-08, LS-09 and LS-14 of the TV app (concept 28 stage 5, `14` 3.8, 3.9, 3.14;
 * rule 8, AK-L-297 automatic part): the start focus, every control reached with the arrows and
 * labelled, no focus trap, OK, Back; what each page shows of what the server says.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveRecordingScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)
    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    private val now = System.currentTimeMillis()
    private val minute = 60_000L
    private val running = testRecording("run", state = LiveRecordingState.RECORDING, start = now - 10 * minute, minutes = 60, title = "Testsendung Läuft").brief()
    private val fresh = testRecording("new", start = now - 300 * minute, title = "Testsendung Neu").brief()
    private val seen = testRecording("seen", start = now - 600 * minute, title = "Testsendung Gesehen", progress = LiveRecordingBriefProgress(positionMs = 600_000, watched = false)).brief()
    private val failed = testRecording("bad", state = LiveRecordingState.FAILED, start = now - 900 * minute, title = "Testsendung Fehler", failReason = com.slouchcat.core.api.generated.models.LiveRecording.FailReason.QUOTA_FULL).brief()
    private val usage = LiveRecordingUsage(quotaBytes = 20_000_000_000, ownBytes = 8_000_000_000, otherProfilesBytes = 2_000_000_000, freeBytes = 10_000_000_000)

    private fun paged(vararg rows: LiveRecordingBrief) = Paged(if (rows.isEmpty()) Loadable.Empty else Loadable.Ready(rows.toList()), rows.size)

    private class ListEvents : LiveRecordingsEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onOpen(row: LiveRecordingBrief) { calls += "open:${row.id}" }
        override fun onScheduled() { calls += "scheduled" }
        override fun onNew() { calls += "new" }
        override fun onProfiles() { calls += "profiles" }
        override fun onGuide() { calls += "guide" }
        override fun onNearEnd(row: String) = Unit
        override fun onRetry() { calls += "retry" }
    }

    @Test
    fun theRecordingsAreRowsWithTheRunningOnesFirst() {
        val events = ListEvents()
        val ui = LiveRecordingsUi(counts = LiveRecordingPageCounts(all = 2, recording = 1, completed = 2, incomplete = 0, failed = 1), usage = usage, scheduled = 3, profiles = listOf(LiveProfileRecordings(9, "Mia", 2, 1_000_000_000)))
        remote.show {
            androidx.compose.runtime.CompositionLocalProvider(LocalLiveRecordingTab provides true) {
                LiveRecordingsScreen(ui, paged(running), paged(fresh, seen), paged(failed), null, events, guide = true, now = now)
            }
        }
        // The start focus: the running recording (`14` 3.8 «Läuft» always on top).
        remote.assertFocused("Testsendung Läuft")
        remote.assertFocused(s(R.string.live_recordings_state_recording))
        // Below: «Neu» (never watched) and «Alle»; OK opens LS-09.
        remote.down()
        remote.assertFocused("Testsendung Neu")
        remote.assertFocused(s(R.string.live_recordings_new))
        remote.down()
        remote.assertFocused("Testsendung Neu")
        remote.right()
        remote.assertFocused("Testsendung Gesehen")
        remote.ok()
        assertEquals("open:seen", events.calls.last())
        // The failed ones are closed; OK opens them, their reason in words.
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_failedTitle))
        compose.onNodeWithText("Testsendung Fehler").assertDoesNotExist()
        remote.ok()
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_fail_quota_full))
        // Up to the tools: «Geplant (3)», «Neue Aufnahme», «Aufnahmen meiner Profile · Mia».
        remote.up(5)
        remote.assertFocused(s(R.string.live_recordings_scheduledCount, "3"))
        remote.ok()
        remote.right()
        remote.ok()
        remote.right()
        remote.assertFocused("Mia")
        remote.ok()
        assertEquals(listOf("scheduled", "new", "profiles"), events.calls.takeLast(3))
        // Above them the tab row with «Aufnahmen».
        remote.up()
        assertTrue(remote.focusedLabel() in listOf(R.string.live_tabs_start, R.string.live_tabs_channels, R.string.live_tabs_guide, R.string.live_tabs_recordings, R.string.live_tabs_reminders).map { s(it) })
        compose.onNodeWithTag(LiveKeys.TAB_RECORDINGS).assertIsDisplayed()
        compose.onNodeWithTag(RecordingKeys.USAGE).assertIsDisplayed()
        assertTrue(backLeaves())
        remote.assertEveryControlReachable()
    }

    @Test
    fun withoutRecordingsThePageLeadsToTheGuide() {
        val events = ListEvents()
        remote.show { LiveRecordingsScreen(LiveRecordingsUi(usage = usage), paged(), paged(), paged(), null, events, guide = true, now = now) }
        compose.onNodeWithText(s(R.string.live_recordings_empty_title)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_programme_toGuide))
        remote.ok()
        assertEquals("guide", events.calls.last())
        // Without the right the tab «Aufnahmen» is not there (`LocalLiveRecordingTab` false).
        compose.onNodeWithTag(LiveKeys.TAB_RECORDINGS).assertDoesNotExist()
        remote.assertEveryControlReachable()
    }

    @Test
    fun overTheQuotaTheStorageSaysSo() {
        val over = usage.copy(ownBytes = 19_000_000_000, otherProfilesBytes = 2_000_000_000, freeBytes = 0)
        remote.show { LiveRecordingsScreen(LiveRecordingsUi(usage = over), paged(), paged(fresh), paged(), null, ListEvents(), now = now) }
        compose.onNodeWithText(s(R.string.live_recordings_usage_over), substring = true).assertIsDisplayed()
    }

    private class DetailEvents : LiveRecordingEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onPlay(from: String) { calls += "play:$from" }
        override fun onRetention() { calls += "retention" }
        override fun onStop() { calls += "stop" }
        override fun onDelete() { calls += "delete" }
        override fun onBack() { calls += "back" }
        override fun onRetry() { calls += "retry" }
    }

    private fun detail(recording: com.slouchcat.core.api.generated.models.LiveRecording) = LiveRecordingDetail(
        recording = recording,
        gaps = LiveGapSummary.of(recording.gaps, now),
        lost = recording.gaps.filter { it.reason != LiveRecordingGap.Reason.SOURCE_SWITCHED },
        switches = recording.gaps.filter { it.reason == LiveRecordingGap.Reason.SOURCE_SWITCHED }.map { it.from },
        play = recording.playOffer(),
        origin = LiveRecordingOrigin(recording.kind, recording.createdAt),
    )

    @Test
    fun theDetailResumesWithItsGapsInWords() {
        val start = now - 200 * minute
        val recording = testRecording(
            "inc",
            state = LiveRecordingState.INCOMPLETE,
            start = start,
            minutes = 90,
            title = "Testsendung Lücke",
            progress = LiveRecordingBriefProgress(positionMs = 2_112_000, watched = false),
            gaps = listOf(LiveRecordingGap(from = start + 20 * minute, reason = LiveRecordingGap.Reason.SOURCE_UNREACHABLE, to = start + 23 * minute)),
        )
        val events = DetailEvents()
        remote.show { LiveRecordingScreen(Loadable.Ready(detail(recording)), events, now = now) }
        // «Weiter ab 35:12» first, then «Von vorne», «Aufbewahrung», «Löschen».
        remote.assertFocused(s(R.string.live_recordings_detail_resume, timecode(2_112_000)))
        remote.ok()
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_detail_fromStart))
        remote.ok()
        remote.down()
        remote.assertFocused(s(R.string.live_rec_player_fromPreRoll))
        remote.ok()
        remote.down()
        remote.ok()
        remote.down()
        remote.ok()
        assertEquals(listOf("play:${LiveRecordingPlayRoute.RESUME}", "play:${LiveRecordingPlayRoute.START}", "play:${LiveRecordingPlayRoute.FULL}", "retention", "delete"), events.calls)
        compose.onNodeWithText(context.resources.getQuantityString(R.plurals.live_recordings_gaps, 1, "1", "3"), substring = true).assertIsDisplayed()
        compose.onNodeWithTag(RecordingKeys.TIMELINE).assertIsDisplayed()
        remote.assertEveryControlReachable()
    }

    @Test
    fun aRunningOneStopsAndAFailedOneIsRemoved() {
        val events = DetailEvents()
        val run = testRecording("run", state = LiveRecordingState.RECORDING, start = now - 10 * minute, title = "Testsendung Läuft")
        var state by mutableStateOf<Loadable<LiveRecordingDetail>>(Loadable.Ready(detail(run)))
        remote.show { LiveRecordingScreen(state, events, now = now) }
        remote.assertFocused(s(R.string.live_recordings_detail_play))
        remote.down(3)
        remote.assertFocused(s(R.string.live_recordings_detail_stop))
        remote.ok()
        assertEquals("stop", events.calls.last())
        // A failed one: no play, the reason, «Entfernen» with the focus.
        state = Loadable.Ready(
            detail(
                testRecording(
                    "bad",
                    state = LiveRecordingState.FAILED,
                    start = now - 100 * minute,
                    failReason = com.slouchcat.core.api.generated.models.LiveRecording.FailReason.STORAGE_MISSING,
                    actions = com.slouchcat.core.api.generated.models.LiveRecordingActions(play = false, resume = false, delete = true, stop = false, extend = false, edit = false, retention = false),
                ),
            ),
        )
        remote.settle()
        compose.onNodeWithText(s(R.string.live_recordings_fail_storage_missing)).assertIsDisplayed()
        compose.onNodeWithTag(RecordingKeys.PLAY).assertDoesNotExist()
        compose.onNodeWithTag(RecordingKeys.DELETE).assertIsDisplayed()
        // Gone: the sentence and the way back.
        state = Loadable.Failed(LoadError.NotFound)
        remote.settle()
        remote.assertFocused(s(R.string.live_rec_mine))
        remote.ok()
        assertEquals("back", events.calls.last())
    }

    @Test
    fun anotherProfilesRecordingPlaysOnlyWithTheOwnLiveTv() {
        val other = testRecording("kid", start = now - 100 * minute, title = "Testsendung Kind", owner = LiveRecordingAllOfOwnedByOtherProfile(9, "Mia"))
        remote.show { LiveRecordingScreen(Loadable.Ready(detail(other)), DetailEvents(), canPlay = false, inLive = false, now = now) }
        compose.onNodeWithTag(RecordingKeys.PLAY).assertDoesNotExist()
        compose.onNodeWithText(s(R.string.live_recordings_profiles_noPlay), substring = true).assertIsDisplayed()
        // A-12: outside live TV, no tab row.
        compose.onNodeWithTag(LiveKeys.TAB_START).assertDoesNotExist()
        remote.assertFocused(s(R.string.live_recordings_detail_retentionAction))
    }

    private class ProfileEvents : LiveProfileRecordingsEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onOpenProfile(profileId: Long) { calls += "profile:$profileId" }
        override fun onOpen(row: LiveRecordingBrief) { calls += "open:${row.id}" }
        override fun onPlay(row: LiveRecordingBrief) { calls += "play:${row.id}" }
        override fun onDelete(row: LiveRecordingBrief, owner: String) { calls += "delete:${row.id}:$owner" }
        override fun onRetry() { calls += "retry" }
        override fun onBack() { calls += "back" }
    }

    @Test
    fun theProfilesOpenWithTheirRecordingsAndAppointmentsToRead() {
        val events = ProfileEvents()
        val profiles = listOf(LiveProfileRecordings(9, "Mia", 1, 1_000_000_000, scheduled = 1), LiveProfileRecordings(10, "Luca", 0, 0, scheduled = 1))
        var open by mutableStateOf<Map<Long, LiveProfileOpen>>(emptyMap())
        val kid = testRecording("kid", start = now - 100 * minute, title = "Testsendung Kind").brief()
        val plan = testRecording("plan", state = LiveRecordingState.SCHEDULED, start = now + 100 * minute, title = "Testsendung Termin").brief()
        remote.show { LiveProfileRecordingsScreen(Loadable.Ready(profiles), open, usage, canPlay = true, events = events, now = now) }
        remote.assertFocused("Mia")
        remote.ok()
        assertEquals("profile:9", events.calls.last())
        open = mapOf(9L to LiveProfileOpen(Loadable.Ready(listOf(kid)), Loadable.Ready(listOf(plan))))
        remote.settle()
        remote.down()
        remote.assertFocused("Testsendung Kind")
        remote.right()
        remote.assertFocused(s(R.string.live_recordings_profiles_playLabel, "Testsendung Kind"))
        remote.ok()
        remote.right()
        remote.ok()
        assertEquals(listOf("play:kid", "delete:kid:Mia"), events.calls.takeLast(2))
        // The appointments only to read, with whose they are.
        compose.onNodeWithText("Testsendung Termin", substring = true).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_recordings_profiles_readOnly, "Mia")).assertIsDisplayed()
        remote.assertEveryControlReachable()
    }

    @Test
    fun withoutTheOwnLiveTvTheProfilesDeleteButDoNotPlay() {
        val events = ProfileEvents()
        val kid = testRecording("kid", start = now - 100 * minute, title = "Testsendung Kind").brief()
        val open = mapOf(9L to LiveProfileOpen(Loadable.Ready(listOf(kid)), null))
        remote.show { LiveProfileRecordingsScreen(Loadable.Ready(listOf(LiveProfileRecordings(9, "Mia", 1, 1_000_000_000))), open, usage, canPlay = false, events = events, inLive = false, now = now) }
        compose.onNodeWithText(s(R.string.live_recordings_profiles_noPlay), substring = true).assertIsDisplayed()
        compose.onNodeWithTag(RecordingKeys.profilePlay("kid")).assertDoesNotExist()
        compose.onNodeWithTag(RecordingKeys.profileDelete("kid")).assertIsDisplayed()
        compose.onNodeWithTag(LiveKeys.TAB_START).assertDoesNotExist()
        assertFalse(events.calls.any { it.startsWith("play") })
        remote.assertEveryControlReachable()
    }
}
