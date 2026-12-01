package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingWarnings
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LiveScheduledDay
import com.slouchcat.core.browse.live.LiveScheduledUi
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.Instant
import java.time.ZoneId

/**
 * The D-pad tests of LS-11 and LS-12 of the TV app (concept 28 stage 5, `14` 3.11, 3.12, 5.7;
 * rule 8, AK-L-297 automatic part): the list of the appointments and its side menu, the cards of the
 * warnings and LD-07 with what helps; Back closes what is open and the focus comes back.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveScheduleScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)
    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    private val now = System.currentTimeMillis()
    private val minute = 60_000L
    private fun day(row: LiveRecordingBrief) = Instant.ofEpochMilli(row.start).atZone(ZoneId.systemDefault()).toLocalDate()

    private class ScheduledEvents : LiveScheduledEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onNew() { calls += "new" }
        override fun onWarnings() { calls += "warnings" }
        override fun onChange(row: LiveRecordingBrief) { calls += "change:${row.id}" }
        override fun onCancel(row: LiveRecordingBrief) { calls += "cancel:${row.id}" }
        override fun onGuide() { calls += "guide" }
        override fun onNearEnd() = Unit
        override fun onRetry() { calls += "retry" }
    }

    @Test
    fun anAppointmentOpensItsMenuAndBackComesBackToIt() {
        val soon = testRecording("soon", state = LiveRecordingState.SCHEDULED, start = now + 12 * minute, title = "Testsendung Bald").brief()
        val warned = testRecording("warned", state = LiveRecordingState.SCHEDULED, start = now + 300 * minute, title = "Testsendung Warnung").brief().copy(warnings = listOf(LiveWarningKind.QUOTA))
        val days = listOf(soon, warned).groupBy(::day).map { (d, rows) -> LiveScheduledDay(d, rows) }
        val events = ScheduledEvents()
        remote.show { LiveScheduledScreen(LiveScheduledUi(days = Loadable.Ready(days), total = 2, warned = 1), events, now = now) }
        remote.assertFocused("Testsendung Bald")
        // «Startet in 10 Min.» (the pre-roll of 2 minutes counts), the warning by its kind.
        remote.assertFocused(context.resources.getQuantityString(R.plurals.live_recordings_scheduled_soon, 10, "10"))
        compose.onNodeWithText(s(R.string.live_recordings_scheduled_warning, s(R.string.live_recordings_warningKind_quota))).assertIsDisplayed()
        remote.ok()
        remote.assertFocused(s(R.string.live_recordings_scheduled_edit))
        assertFalse(backLeaves())
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_delete_notRecord))
        remote.back()
        remote.assertFocused("Testsendung Bald")
        remote.ok()
        remote.ok()
        assertEquals("change:soon", events.calls.last())
        remote.down()
        remote.ok()
        remote.down()
        remote.ok()
        assertEquals("cancel:warned", events.calls.last())
        // The tools above the list: «Neue Aufnahme» and «1 Termin mit Warnungen».
        remote.up(2)
        val warned1 = context.resources.getQuantityString(R.plurals.live_recordings_scheduled_warned, 1, "1")
        if (!remote.focusedLabel().contains(warned1)) {
            remote.assertFocused(s(R.string.live_recordings_newRecording))
            remote.right()
        }
        remote.assertFocused(warned1)
        remote.ok()
        assertEquals("warnings", events.calls.last())
        assertTrue(backLeaves())
        remote.assertEveryControlReachable()
    }

    @Test
    fun withoutAppointmentsThePageLeadsToTheGuide() {
        val events = ScheduledEvents()
        remote.show { LiveScheduledScreen(LiveScheduledUi(days = Loadable.Empty), events, guide = true, now = now) }
        compose.onNodeWithText(s(R.string.live_recordings_scheduled_empty)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_home_guide))
        remote.assertEveryControlReachable()
    }

    private class WarningEvents : LiveWarningsEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onScheduled() { calls += "scheduled" }
        override fun onTidy() { calls += "tidy" }
        override fun onAcknowledge(row: LiveRecordingBrief, kind: LiveWarningKind) { calls += "ok:${row.id}:${kind.value}" }
        override fun onCandidates(row: LiveRecordingBrief) { calls += "candidates:${row.id}" }
        override fun onChoose(row: LiveRecordingBrief, ref: String) { calls += "choose:${row.id}:$ref" }
        override fun onOtherChannel(row: LiveRecordingBrief) { calls += "channel:${row.id}" }
        override fun onCancel(row: LiveRecordingBrief) { calls += "cancel:${row.id}" }
        override fun onRetry() { calls += "retry" }
    }

    @Test
    fun eachWarningOffersWhatHelps() {
        val quota = testRecording("q", state = LiveRecordingState.SCHEDULED, start = now + 60 * minute, title = "Testsendung Kontingent").brief()
        val gone = testRecording("g", state = LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.MANUAL, start = now + 120 * minute, title = "Testsendung Sender").brief()
        val moved = testRecording("m", state = LiveRecordingState.SCHEDULED, start = now + 180 * minute, title = "Testsendung Zeit").brief()
        val unclear = testRecording("u", state = LiveRecordingState.SCHEDULED, start = now + 240 * minute, title = "Testsendung Unklar").brief().copy(matchState = LiveRecordingBrief.MatchState.AMBIGUOUS)
        val items = listOf(
            LiveRecordingWarnings(quota, listOf(LiveWarning(LiveWarningKind.QUOTA, LiveWarning.Severity.WARNING, freeBytes = 3_100_000_000, neededBytes = 6_400_000_000))),
            LiveRecordingWarnings(gone, listOf(LiveWarning(LiveWarningKind.CHANNEL_GONE, LiveWarning.Severity.DANGER))),
            LiveRecordingWarnings(moved, listOf(LiveWarning(LiveWarningKind.TIME_CHANGED, LiveWarning.Severity.INFO))),
            LiveRecordingWarnings(unclear, emptyList()),
        )
        val events = WarningEvents()
        val candidates = mapOf("u" to listOf<LiveProgrammeBrief>(testProgramme(1, now + 250 * minute, 30, "Testsendung Kandidat")))
        remote.show { LiveWarningsScreen(Loadable.Ready(items), candidates, events) }
        // The quota first: «Aufnahmen aufräumen».
        remote.assertFocused(s(R.string.live_recordings_warningKind_quota))
        remote.ok()
        remote.assertFocused(s(R.string.live_recordings_warnings_tidy))
        remote.ok()
        assertEquals("tidy", events.calls.last())
        // The channel gone of a manual one: «Anderen Sender wählen», «Nicht aufnehmen».
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_warningKind_channel_gone))
        remote.ok()
        remote.assertFocused(s(R.string.live_recordings_warnings_otherChannel))
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_delete_notRecord))
        remote.ok()
        assertEquals("cancel:g", events.calls.last())
        // A note hides with «OK».
        remote.down()
        remote.ok()
        remote.assertFocused(s(R.string.live_recordings_warnings_ok))
        remote.ok()
        assertEquals("ok:m:time_changed", events.calls.last())
        // Unclear: «Sendung wählen …» lists the programmes the server found.
        remote.down()
        remote.ok()
        remote.assertFocused(s(R.string.live_recordings_warnings_choose))
        remote.ok()
        assertEquals("candidates:u", events.calls.last())
        remote.assertFocused("Testsendung Kandidat")
        remote.ok()
        assertTrue(events.calls.last().startsWith("choose:u:"))
        // Every LD-07 has «Schliessen»; Back closes it and the focus comes back to the card.
        remote.ok()
        remote.back()
        remote.assertFocused(s(R.string.live_recordings_warningKind_programme_gone))
        remote.assertEveryControlReachable()
    }

    @Test
    fun noWarningIsAllInOrder() {
        remote.show { LiveWarningsScreen(Loadable.Empty, emptyMap(), WarningEvents()) }
        compose.onNodeWithText(s(R.string.live_recordings_warnings_emptyTitle), substring = true).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_recordings_warnings_toScheduled))
        compose.onNodeWithTag(RecordingKeys.TO_SCHEDULED).assertIsDisplayed()
    }
}
