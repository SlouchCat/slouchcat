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
import com.slouchcat.core.api.generated.models.LiveRecordingPreview
import com.slouchcat.core.api.generated.models.LiveRecordingPreviewDefaults
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveInstantUi
import com.slouchcat.core.browse.live.LiveInstantUntil
import com.slouchcat.core.browse.live.LivePlanTarget
import com.slouchcat.core.browse.live.LivePlanUi
import com.slouchcat.core.browse.live.LiveRecordingFailure
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import java.time.LocalDate
import java.time.ZoneId
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * The dialogs of the recordings on the TV (concept 28 stage 5, `14` 5.1, 5.3, 5.4, 5.6, 5.11; rule 8):
 * the focus starts on the first field (LD-06 on the harmless button), ←/→ step a field, the
 * buttons are reached with the arrows, Back closes, the focus stays inside.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class RecordingDialogsTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)

    private val now = System.currentTimeMillis()
    private val minute = 60_000L

    private class PlanEvents : PlanDialogEvents {
        val calls = mutableListOf<String>()
        override fun onPre(minutes: Int?) { calls += "pre:$minutes" }
        override fun onPost(minutes: Int?) { calls += "post:$minutes" }
        override fun onRetention(choice: LiveRetentionSuggestion) { calls += "keep:${choice.value}" }
        override fun onManual(channelId: Long?, start: Long?, end: Long?, name: String?) { calls += "manual:$channelId:${start != null}:${end != null}:$name" }
        override fun onSave() { calls += "save" }
        override fun onClose() { calls += "close" }
        override fun onAbort() { calls += "abort" }
    }

    @Test
    fun ld01StepsItsFieldsAndPlans() {
        val programme = testProgramme(3, now + 60 * minute, 90, "Testsendung Plan")
        val preview = LiveRecordingPreview(start = now + 58 * minute, end = now + 160 * minute, warnings = listOf(LiveWarning(LiveWarningKind.OVERLAP, LiveWarning.Severity.INFO)), defaults = LiveRecordingPreviewDefaults(2, 10, LiveRetentionSuggestion._0), expectedBytes = 6_400_000_000)
        var ui by mutableStateOf(LivePlanUi(LivePlanTarget.Programme(programme, "Testsender 3"), preview = preview))
        val events = PlanEvents()
        remote.show { PlanDialog(ui, emptyList(), events, now = now) }
        // Vorlauf first with «Standard (2 Min.)», → steps to 0 Min., ← back.
        remote.assertFocused(s(R.string.live_recordings_plan_pre))
        remote.assertFocused(s(R.string.live_recordings_plan_standard, "2"))
        remote.right()
        assertEquals("pre:0", events.calls.last())
        remote.left()
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_plan_post))
        remote.right()
        assertEquals("post:0", events.calls.last())
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_retention_label))
        remote.right()
        assertEquals("keep:7", events.calls.last())
        // The server's summary and its warning (LD-07 in the dialog).
        compose.onNodeWithText(s(R.string.live_recordings_plan_summary, clockText2(now + 58 * minute), clockText2(now + 160 * minute)), substring = true).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_recordings_warningKind_overlap), substring = true).assertIsDisplayed()
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_plan_submit))
        remote.ok()
        assertEquals("save", events.calls.last())
        // A refusal shows in the dialog.
        ui = ui.copy(failure = LiveRecordingFailure.Past)
        remote.settle()
        compose.onNodeWithText(s(R.string.live_recordings_plan_past)).assertIsDisplayed()
        remote.back()
        assertEquals("close", events.calls.last())
    }

    @Test
    fun ld01OfARunningProgrammeStartsNow() {
        val programme = testProgramme(3, now - 15 * minute, 90, "Testsendung Läuft")
        val preview = LiveRecordingPreview(start = now, end = now + 85 * minute, warnings = emptyList(), defaults = LiveRecordingPreviewDefaults(2, 10, LiveRetentionSuggestion._0), startsNow = true)
        remote.show { PlanDialog(LivePlanUi(LivePlanTarget.Programme(programme, "Testsender 3"), preview = preview), emptyList(), PlanEvents(), now = now) }
        // No pre-roll (no archive): Nachlauf first, the button «Ab jetzt aufnehmen».
        remote.assertFocused(s(R.string.live_recordings_plan_post))
        compose.onNodeWithTag(RecordingDialogKeys.PRE).assertDoesNotExist()
        compose.onNodeWithText(s(R.string.live_recordings_plan_fromNow)).assertIsDisplayed()
    }

    @Test
    fun ld03ChoosesAChannelAndTimes() {
        val ui = manualDialog(at(10, 0))
        // At 10:00 the suggestion is 10:30 to 11:30, after the step of Beginn 10:45 to 11:30.
        assertEquals(at(10, 45), ui.start)
        assertEquals(at(11, 30), ui.end)
        remote.left(8)
        compose.onNodeWithText(s(R.string.live_recordings_manual_nextDay)).assertIsDisplayed()
        remote.assertEveryControlReachable()
    }

    /**
     * Late in the evening (22:30) the suggestion is 23:00 to 00:00, the end on the next day: the hint
     * «endet am Folgetag» joins the fields, the summary and the buttons stay in view, and the focus
     * walks down to them.
     */
    @Test
    fun ld03LateEveningEndsTheNextDay() = lateEvening()

    @Test
    @Config(sdk = [34], qualifiers = "de-$TV")
    fun ld03LateEveningEndsTheNextDayGerman() = lateEvening()

    private fun lateEvening() {
        val ui = manualDialog(at(22, 30), lateEvening = true)
        assertEquals(at(23, 15), ui.start)
        assertEquals(at(0, 0, nextDay = true), ui.end)
        compose.onNodeWithText(s(R.string.live_recordings_manual_nextDay)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_recordings_plan_summary, clockText2(at(23, 15)), clockText2(at(0, 0, nextDay = true))), substring = true).assertIsDisplayed()
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_manual_name))
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_plan_submit))
        compose.onNodeWithTag(RecordingDialogKeys.CANCEL).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_recordings_manual_nextDay)).assertIsDisplayed()
        remote.assertEveryControlReachable()
    }

    /** At 23:40 the suggested beginning 00:15 is tomorrow, never this morning. */
    @Test
    fun ld03AtMidnightBeginsTomorrow() {
        val ui = manualDialog(at(23, 40), afterMidnight = true)
        assertEquals(at(0, 30, nextDay = true), ui.start)
        assertEquals(at(1, 15, nextDay = true), ui.end)
    }

    /** A fixed clock: [hour]:[minute] on 1 December 2026 (or the next day) in the zone of the device. */
    private fun at(hour: Int, minute: Int, nextDay: Boolean = false): Long =
        LocalDate.of(2026, 12, if (nextDay) 2 else 1).atTime(hour, minute).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli()

    /**
     * LD-03 at [now]: chooses «Testsender 3», then steps Beginn by a quarter hour and ends on Ende;
     * returns the times it was given.
     */
    private fun manualDialog(now: Long, lateEvening: Boolean = false, afterMidnight: Boolean = false): LivePlanUi {
        val channels = (1L..4L).map { testChannel(it) }
        var ui by mutableStateOf(LivePlanUi(LivePlanTarget.Manual(), pre = 0, post = 0, retention = LiveRetentionSuggestion._0))
        val events = object : PlanDialogEvents by PlanEvents() {
            val calls = mutableListOf<String>()
            override fun onManual(channelId: Long?, start: Long?, end: Long?, name: String?) {
                calls += "manual:$channelId"
                ui = ui.copy(channelId = channelId, start = start, end = end, name = name)
            }
            override fun onSave() { calls += "save" }
        }
        remote.show { PlanDialog(ui, channels, events, now = now) }
        remote.assertFocused(s(R.string.live_recordings_manual_chooseChannel))
        // The save waits for a channel and times.
        compose.onNodeWithText(s(R.string.live_recordings_manual_incomplete)).assertIsDisplayed()
        // The suggested date: today, after 23:30 tomorrow.
        compose.onNodeWithText(s(if (afterMidnight) R.string.live_guide_tomorrow else R.string.live_guide_today)).assertIsDisplayed()
        // Before 22:30 the suggested end is the same day, from it on the next day.
        if (lateEvening) compose.onNodeWithText(s(R.string.live_recordings_manual_nextDay)).assertIsDisplayed()
        else compose.onNodeWithText(s(R.string.live_recordings_manual_nextDay)).assertDoesNotExist()
        remote.ok()
        remote.assertFocused("Testsender 1")
        remote.down(2)
        remote.ok()
        assertEquals("manual:3", events.calls.last())
        remote.assertFocused(s(R.string.live_recordings_manual_channel))
        remote.assertFocused("Testsender 3")
        // Datum, Beginn, Ende step with →; an end before the beginning is the next day.
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_manual_date))
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_manual_begin))
        remote.right()
        assertEquals("manual:3", events.calls.last())
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_manual_end))
        return ui
    }

    private class InstantEvents : InstantDialogEvents {
        val calls = mutableListOf<String>()
        override fun onUntil(until: LiveInstantUntil) { calls += "until:$until" }
        override fun onRetention(choice: LiveRetentionSuggestion) { calls += "keep:${choice.value}" }
        override fun onRecord() { calls += "record" }
        override fun onClose() { calls += "close" }
        override fun onMine() { calls += "mine" }
    }

    @Test
    fun ld04ChoosesAndStartsWithOk() {
        val channel = testChannel(2)
        val programme = testProgramme(2, now - 20 * minute, 60, "Testsendung Jetzt")
        val events = InstantEvents()
        remote.show { InstantDialog(LiveInstantUi(channel, programme, shifted = false, until = LiveInstantUntil.ProgrammeEnd, programmeEndAt = now + 50 * minute, stoppedEndAt = now + 240 * minute), events, now = now) }
        // «Bis Sendungsende (…, mit Nachlauf bis …)» first, «Bis ich stoppe (höchstens 4 Stunden)» below.
        remote.assertFocused(s(R.string.live_rec_instant_toEnd, clockText2(now + 40 * minute), clockText2(now + 50 * minute)))
        remote.down()
        remote.assertFocused(context.resources.getQuantityString(R.plurals.live_rec_untilStopped, 4, 4))
        remote.ok()
        assertEquals(listOf("until:UntilStopped", "record"), events.calls)
        remote.back()
        assertEquals("close", events.calls.last())
    }

    @Test
    fun ld04BehindLiveRecordsFromTheLivePoint() {
        val events = InstantEvents()
        remote.show { InstantDialog(LiveInstantUi(testChannel(2), null, shifted = true, until = LiveInstantUntil.UntilStopped), events, now = now) }
        compose.onNodeWithText(s(R.string.live_rec_instant_shifted), substring = true).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_rec_instant_until))
        remote.down(2)
        remote.right()
        remote.assertFocused(s(R.string.live_rec_startNowLive))
        remote.ok()
        assertEquals("record", events.calls.last())
    }

    @Test
    fun ld04WithAFullQuotaLeadsToTheRecordings() {
        val events = InstantEvents()
        val usage = LiveRecordingUsage(quotaBytes = 20_000_000_000, ownBytes = 20_000_000_000, otherProfilesBytes = 0, freeBytes = 0)
        remote.show { InstantDialog(LiveInstantUi(testChannel(2), null, shifted = false, until = LiveInstantUntil.UntilStopped, quotaFull = true, usage = usage), events, now = now) }
        remote.assertFocused(s(R.string.live_rec_mine))
        compose.onNodeWithTag(RecordingDialogKeys.option(0)).assertDoesNotExist()
        remote.ok()
        assertEquals("mine", events.calls.last())
    }

    private class DeleteEvents : DeleteDialogEvents {
        val calls = mutableListOf<String>()
        override fun onDelete() { calls += "delete" }
        override fun onDismiss() { calls += "dismiss" }
        override fun onStopOnly() { calls += "stop" }
        override fun onStopAndDelete() { calls += "stopDelete" }
    }

    @Test
    fun ld06StartsOnTheHarmlessButton() {
        val events = DeleteEvents()
        var question by mutableStateOf(LiveDeleteQuestion(listOf("a"), 4_100_000_000, "Testsendung Arena", running = false, appointment = false))
        var owner by mutableStateOf<String?>("Mia")
        remote.show { androidx.compose.runtime.key(question) { DeleteDialog(question, events, owner = owner) } }
        remote.assertFocused(s(R.string.common_cancel))
        compose.onNodeWithText(s(R.string.live_recordings_delete_owner, "Mia")).assertIsDisplayed()
        remote.right()
        remote.assertFocused(s(R.string.live_recordings_delete_confirm))
        remote.ok()
        assertEquals("delete", events.calls.last())
        // A running one: «Nur stoppen» and «Stoppen und löschen».
        owner = null
        question = question.copy(running = true)
        remote.settle()
        remote.assertFocused(s(R.string.live_recordings_stop_continue))
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_stop_keep))
        remote.ok()
        remote.down()
        remote.ok()
        assertEquals(listOf("stop", "stopDelete"), events.calls.takeLast(2))
        // An appointment: «Behalten» first.
        question = LiveDeleteQuestion(listOf("p"), 0, "Testsendung Termin", running = false, appointment = true)
        remote.settle()
        remote.assertFocused(s(R.string.live_recordings_delete_keep))
        remote.back()
        assertEquals("dismiss", events.calls.last())
    }

    @Test
    fun ld11ChangesTheRetention() {
        var saved: LiveRetentionSuggestion? = null
        remote.show { RetentionDialog("Testsendung", LiveRetentionSuggestion._0, onSave = { saved = it }, onDismiss = {}) }
        remote.assertFocused(s(R.string.live_recordings_retention_untilDeleted))
        remote.right(2)
        remote.assertFocused(context.resources.getQuantityString(R.plurals.live_recordings_retention_days, 14, "14"))
        remote.down()
        remote.right()
        remote.ok()
        assertEquals(LiveRetentionSuggestion._14, saved)
    }

    private fun clockText2(ms: Long): String = android.text.format.DateFormat.getTimeFormat(context).format(java.util.Date(ms))
}
