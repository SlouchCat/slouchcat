package com.slouchcat.app.tv.live

import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.requestFocus
import androidx.compose.ui.test.onNodeWithText
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingSeries
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRulePreview
import com.slouchcat.core.api.generated.models.LiveRulePreviewItem
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.api.generated.models.LiveRuleState
import com.slouchcat.core.browse.live.LiveGapSummary
import com.slouchcat.core.browse.live.LivePlanTarget
import com.slouchcat.core.browse.live.LivePlanUi
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingOrigin
import com.slouchcat.core.browse.live.LiveRecordingsUi
import com.slouchcat.core.browse.live.LiveRecurringUi
import com.slouchcat.core.browse.live.LiveRepeat
import com.slouchcat.core.browse.live.LiveRetentionUi
import com.slouchcat.core.browse.live.LiveRuleAsk
import com.slouchcat.core.browse.live.LiveRuleDetail
import com.slouchcat.core.browse.live.LiveRuleQuestion
import com.slouchcat.core.browse.live.LiveScheduledUi
import com.slouchcat.core.browse.live.LiveSeriesLink
import com.slouchcat.core.browse.live.LiveSeriesMark
import com.slouchcat.core.browse.live.LiveSeriesTarget
import com.slouchcat.core.browse.live.LiveSeriesUi
import com.slouchcat.core.browse.live.LiveTimeWindow
import com.slouchcat.core.browse.live.playOffer
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.readOnlyRuleActions
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.browse.testing.testRule
import com.slouchcat.core.browse.testing.testSkipped
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveRuleEnd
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
import java.time.LocalTime

/**
 * The D-pad tests of the series and recurring recordings on the TV (concept 28 stage 6, `14` 3.6,
 * 3.8, 3.9, 3.11, 3.14, 5.2, 5.3, 5.6; rule 8, AK-L-297 automatic part, TV part of AK-L-196): the
 * tabs of LS-11 with the rules and their side menu, LD-02, LD-03 «wiederkehrend», LD-06 of the
 * rules, «Serie aufnehmen» in LS-06, the row «Serien» of LS-08 and its stack, «Herkunft» of LS-09
 * and the rules of a profile on LS-14: every control reached with the arrows and labelled, the
 * focus visible, no trap, OK, Back. Names are invented («Testserie», «Testsender»).
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveRuleScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)
    private fun q(id: Int, count: Int, vararg args: Any) = context.resources.getQuantityText(id, count).toString().replace("%1\$d", "%1\$s").format(count.toString(), *args)
    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    private val now = System.currentTimeMillis()
    private val minute = 60_000L

    private class RuleEvents : LiveRulesEvents {
        val calls = mutableListOf<String>()
        override fun onOpen(rule: LiveRule) { calls += "open:${rule.id}" }
        override fun onClose(rule: LiveRule) { calls += "close:${rule.id}" }
        override fun onEdit(rule: LiveRule) { calls += "edit:${rule.id}" }
        override fun onEnd(rule: LiveRule) { calls += "end:${rule.id}" }
        override fun onClearEpisodes(rule: LiveRule) { calls += "episodes:${rule.id}" }
        override fun onNearEnd() = Unit
        override fun onRetry() { calls += "retry" }
        override fun onNew() { calls += "new" }
    }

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

    private fun showTab(tab: LiveScheduledTab, rules: List<LiveRule>, events: RuleEvents, tabs: MutableList<LiveScheduledTab> = mutableListOf(), open: Map<String, Loadable<LiveRuleDetail>> = emptyMap()) {
        val kind = tab.kind ?: LiveRuleKind.SERIES
        val list = Paged(if (rules.isEmpty()) Loadable.Empty else Loadable.Ready(rules), rules.size)
        remote.show {
            LiveScheduledScreen(
                LiveScheduledUi(days = Loadable.Empty, seriesCount = 1, recurringCount = 1),
                ScheduledEvents(),
                now = now,
                rules = LiveScheduledRules(tab, onTab = { tabs += it }, ui = LiveRulesTabUi(kind, list, open), events = events),
            )
        }
    }

    @Test
    fun theTabSeriesListsTheRulesAndTheMenuOffersWhatTheRuleAllows() {
        val upcoming = testRecording("a-1", state = LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.RULE, start = now + 120 * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta").brief()
        val skipped = testSkipped(testProgramme(2, now + 200 * minute, 45, "Testserie Beta"), LiveRuleSkipped.Reason.ALREADY_RECORDED)
        val series = testRule("s1", name = "Testserie Beta", allChannels = true, keepLast = 10, recordings = 6, episodesDetectable = false, weekdays = listOf(7), windowFrom = "20:00", windowTo = "22:30", firstRunOnly = true)
        val open = mapOf("s1" to Loadable.Ready(LiveRuleDetail(series.copy(upcoming = listOf(upcoming), skipped = listOf(skipped)))))
        val events = RuleEvents()
        val tabs = mutableListOf<LiveScheduledTab>()
        showTab(LiveScheduledTab.Series, listOf(series), events, tabs, open)
        // The row: its name, «alle Sender · So · 20:00–22:30 · nur Erstausstrahlungen · behalte 10 · 1 Termin geplant · 6 Aufnahmen» and «Folgen nicht erkennbar …».
        remote.assertFocused("Testserie Beta")
        remote.assertFocused(s(R.string.live_rules_allChannels))
        remote.assertFocused(s(R.string.live_rules_firstRunOnly))
        remote.assertFocused(q(R.plurals.live_rules_keepLast, 10))
        remote.assertFocused(q(R.plurals.live_recordings_count, 6))
        remote.assertFocused(s(R.string.live_rules_episodesUnknown))
        // OK opens the menu: the next appointments, the skipped airing with its reason, and the actions.
        remote.ok()
        assertEquals("open:s1", events.calls.last())
        remote.assertFocused(s(R.string.live_recordings_scheduled_edit))
        assertFalse(backLeaves())
        compose.onNodeWithText(s(R.string.live_rules_upcomingTitle)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_rules_skipped_already_recorded), substring = true).assertExists()
        remote.down()
        remote.assertFocused(s(R.string.live_rules_end_title_series))
        remote.down()
        remote.assertFocused(s(R.string.live_rules_episodes_action))
        remote.assertEveryControlReachable(hasTestTag(RuleKeys.MENU_CLOSE) or hasTestTag(RuleKeys.MENU_EDIT) or hasTestTag(RuleKeys.MENU_END) or hasTestTag(RuleKeys.MENU_EPISODES))
        // Back closes the menu and the focus comes back to the rule.
        remote.back()
        assertEquals("close:s1", events.calls.last())
        remote.assertFocused("Testserie Beta")
        remote.ok()
        remote.ok()
        assertEquals(listOf("close:s1", "edit:s1"), events.calls.takeLast(2))
        remote.ok()
        remote.down()
        remote.ok()
        assertEquals("end:s1", events.calls.last())
        remote.ok()
        remote.down(2)
        remote.ok()
        assertEquals("episodes:s1", events.calls.last())
        // Up to the tabs: «Serien» is the current one, «Termine» left of it.
        remote.up()
        repeat(3) { if (!remote.focusedLabel().contains(s(R.string.live_rules_tab_series))) remote.left() }
        remote.assertFocused(s(R.string.live_rules_tab_series))
        remote.left()
        remote.assertFocused(s(R.string.live_rules_tab_upcoming))
        remote.ok()
        assertEquals(listOf(LiveScheduledTab.Upcoming), tabs)
        remote.assertFocusVisible(compose.onNodeWithTag(RuleKeys.tab(LiveScheduledTab.Upcoming)), compose.onNodeWithTag(RuleKeys.rule("s1")))
        assertTrue(backLeaves())
        remote.assertEveryControlReachable()
    }

    @Test
    fun aRuleOnlyToReadHasNoActionButClose() {
        val rule = testRule("r9", kind = LiveRuleKind.RECURRING, name = "Testzeit Neun", actions = readOnlyRuleActions(), state = LiveRuleState.SUSPENDED)
        val events = RuleEvents()
        showTab(LiveScheduledTab.Recurring, listOf(rule), events)
        remote.assertFocused("Testzeit Neun")
        remote.assertFocused(s(R.string.live_rules_state_suspended))
        remote.ok()
        remote.assertFocused(s(R.string.common_close))
        compose.onNodeWithText(s(R.string.live_rules_readOnly)).assertIsDisplayed()
        compose.onNodeWithTag(RuleKeys.MENU_EDIT).assertDoesNotExist()
        compose.onNodeWithTag(RuleKeys.MENU_END).assertDoesNotExist()
        remote.ok()
        remote.assertFocused("Testzeit Neun")
    }

    @Test
    fun noRecurringRuleOffersANewRecording() {
        val events = RuleEvents()
        showTab(LiveScheduledTab.Recurring, emptyList(), events)
        compose.onNodeWithText(s(R.string.live_rules_empty_recurring)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_recordings_newRecording))
        remote.ok()
        assertEquals("new", events.calls.last())
        remote.assertEveryControlReachable()
    }

    @Test
    fun withoutAnAnswerOnTheRulesThereAreNoTabs() {
        // A server before 1.53.0 (404 on the rules): no counts, no tabs (AK-L-292).
        remote.show {
            LiveScheduledScreen(
                LiveScheduledUi(days = Loadable.Empty),
                ScheduledEvents(),
                now = now,
                rules = LiveScheduledRules(LiveScheduledTab.Upcoming, onTab = {}, ui = null, events = RuleEvents()),
            )
        }
        compose.onNodeWithTag(RuleKeys.tab(LiveScheduledTab.Series)).assertDoesNotExist()
        compose.onNodeWithText(s(R.string.live_recordings_scheduled_empty)).assertIsDisplayed()
    }

    private class SeriesEvents : SeriesDialogEvents {
        val calls = mutableListOf<String>()
        override fun onAllChannels(all: Boolean) { calls += "all:$all" }
        override fun onUncertain(on: Boolean) { calls += "uncertain:$on" }
        override fun onKeep(count: Int?) { calls += "keep:$count" }
        override fun onPre(minutes: Int?) { calls += "pre:$minutes" }
        override fun onPost(minutes: Int?) { calls += "post:$minutes" }
        override fun onRetention(choice: LiveRetentionSuggestion) { calls += "retention:${choice.value}" }
        override fun onWindow(window: LiveTimeWindow?) { calls += "window:${window?.from}-${window?.to}" }
        override fun onWeekdays(days: Set<Int>) { calls += "weekdays:${days.sorted()}" }
        override fun onFirstRunOnly(on: Boolean) { calls += "firstRun:$on" }
        override fun onSave() { calls += "save" }
        override fun onClose() { calls += "close" }
        override fun onEnd() { calls += "end" }
    }

    private fun focused(tag: String): Boolean = compose.onAllNodes(isFocused() and hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty()

    private fun focusedTag(): String? = compose.onAllNodes(isFocused()).fetchSemanticsNodes().singleOrNull()?.config?.getOrNull(SemanticsProperties.TestTag)

    /** Down until [tag] has the focus; a row of buttons or toggles on the way is walked with ←/→. */
    private fun focusTo(tag: String, steps: Int = 30) {
        repeat(steps) {
            if (focused(tag)) return
            val row = ROWS.firstOrNull { tag in it && focusedTag() in it }
            if (row != null) {
                val here = focusedTag()
                if (row.indexOf(tag) > row.indexOf(here)) remote.right() else remote.left()
                // The buttons one below the other: down.
                if (focusedTag() == here) remote.down()
            } else {
                remote.down()
            }
        }
        assertTrue("«$tag» should have the focus, «${focusedTag()}» has it", focused(tag))
    }

    @Test
    fun ld02PlansASeriesFromItsProgrammeWithItsFilters() {
        val programme = testProgramme(1, now + 60 * minute, 45, "Testserie Beta")
        val item = LiveRulePreviewItem(start = now + 60 * minute, end = now + 105 * minute, channelName = "Testsender 1", title = "Testserie Beta", channelId = 1)
        val preview = LiveRulePreview(upcoming = listOf(item), skipped = emptyList(), channels = emptyList(), episodesDetectable = true, firstRunDetectable = true, limitReached = false, warnings = emptyList())
        val ui = LiveSeriesUi(LiveSeriesTarget.Programme(programme, "Testsender 1"), window = LiveTimeWindow(LocalTime.of(20, 0), LocalTime.of(22, 30)), preview = preview)
        val events = SeriesEvents()
        remote.show { SeriesDialog(ui, events) }
        compose.onNodeWithText(s(R.string.live_rules_preview_title)).assertExists()
        compose.onNodeWithText(s(R.string.live_rules_series_sameTitle, "Testserie Beta")).assertIsDisplayed()
        // The focus starts on «Sender»: → all channels.
        remote.assertFocused(s(R.string.live_rules_series_channels))
        remote.assertFocused(s(R.string.live_rules_series_oneChannel, "Testsender 1"))
        remote.right()
        assertEquals("all:true", events.calls.last())
        assertFalse(backLeaves())
        // «Behalten» → «die letzte».
        remote.down()
        remote.assertFocused(s(R.string.live_rules_keep_label))
        remote.right()
        assertEquals("keep:1", events.calls.last())
        // Episodes detected: no switch «unsichere Folgenangaben»; reruns marked: «Nur Erstausstrahlungen» switches.
        compose.onNodeWithTag(RuleKeys.UNCERTAIN).assertDoesNotExist()
        focusTo(RuleKeys.FIRST_RUN)
        remote.ok()
        assertEquals("firstRun:true", events.calls.last())
        // The window «20:00–22:30» with «Zwischen» and «und», then the weekdays.
        focusTo(RuleKeys.WINDOW_FROM)
        remote.right()
        assertEquals("window:20:15-22:30", events.calls.last())
        focusTo(RuleKeys.weekday(1))
        remote.ok()
        assertEquals("weekdays:[1]", events.calls.last())
        remote.right(6)
        compose.onNode(isFocused() and hasTestTag(RuleKeys.weekday(7))).assertExists()
        // The buttons: «Abbrechen», «Serie aufnehmen»; no «beenden» while planning.
        remote.down()
        focusTo(RecordingDialogKeys.SAVE)
        remote.assertFocused(s(R.string.live_rules_series_submit))
        remote.ok()
        assertEquals("save", events.calls.last())
        compose.onNodeWithTag(RuleKeys.END_RULE).assertDoesNotExist()
        remote.assertEveryControlReachable()
        remote.back()
        assertEquals("close", events.calls.last())
    }

    @Test
    fun ld02ChangesASeriesAndLocksWhatTheProgrammeDoesNotMark() {
        val rule = testRule("s2", name = "Testserie Gamma", firstRunDetectable = false, episodesDetectable = false)
        val ui = LiveSeriesUi(LiveSeriesTarget.Change(rule), pre = 2, post = 10)
        val events = SeriesEvents()
        remote.show { SeriesDialog(ui, events) }
        compose.onNodeWithText(s(R.string.live_rules_series_changeTitle)).assertIsDisplayed()
        // Without reliable episode marks: the sentence and the switch for the uncertain ones.
        compose.onNodeWithText(s(R.string.live_rules_series_episodesUnknown)).assertIsDisplayed()
        compose.onNodeWithTag(RuleKeys.UNCERTAIN).assertExists()
        // «Nur Erstausstrahlungen» is locked with its sentence, not a switch.
        compose.onNodeWithText(s(R.string.live_rules_firstRun_locked)).assertExists()
        compose.onNodeWithTag(RuleKeys.FIRST_RUN).assertDoesNotExist()
        // Three buttons one below the other: «Abbrechen», «Speichern», «Serienaufnahme beenden».
        focusTo(RuleKeys.END_RULE, steps = 40)
        remote.assertFocused(s(R.string.live_rules_series_end))
        remote.ok()
        assertEquals("end", events.calls.last())
        remote.up()
        remote.assertFocused(s(R.string.common_save))
        remote.assertEveryControlReachable()
    }

    private class RecurringEvents : RecurringDialogEvents {
        val calls = mutableListOf<String>()
        override fun onChannel(channel: LiveChannel) { calls += "channel:${channel.id}" }
        override fun onRepeat(repeat: LiveRepeat) { calls += "repeat:$repeat" }
        override fun onWeekdays(days: Set<Int>) { calls += "weekdays:${days.sorted()}" }
        override fun onStart(start: LocalTime) { calls += "start:$start" }
        override fun onMinutes(minutes: Int) { calls += "minutes:$minutes" }
        override fun onPre(minutes: Int) { calls += "pre:$minutes" }
        override fun onPost(minutes: Int) { calls += "post:$minutes" }
        override fun onName(name: String?) { calls += "name:$name" }
        override fun onKeep(count: Int?) { calls += "keep:$count" }
        override fun onRetention(choice: LiveRetentionSuggestion) { calls += "retention:${choice.value}" }
        override fun onSave() { calls += "save" }
        override fun onClose() { calls += "close" }
        override fun onEnd() { calls += "end" }
    }

    private val channels = listOf(1L, 2L).map { testChannel(it) }

    @Test
    fun ld03RepeatsAChannelAndATimeWithItsDuration() {
        val ui = LiveRecurringUi(channelId = 1, channelName = "Testsender 1", start = LocalTime.of(23, 30), minutes = 60, repeat = LiveRepeat.Weekly, weekdays = emptySet(), defaultName = "Testsender 1, täglich 23:30")
        val events = RecurringEvents()
        remote.show { RecurringDialog(ui, channels, events) }
        remote.assertFocused(s(R.string.live_recordings_manual_channel))
        // «Wiederholen: an Wochentagen» without a day: «Wähle mindestens einen Tag.»
        remote.down()
        remote.assertFocused(s(R.string.live_rules_repeat_weekly))
        remote.left()
        assertEquals("repeat:${LiveRepeat.Workdays}", events.calls.last())
        compose.onNodeWithText(s(R.string.live_rules_weekdays_none)).assertIsDisplayed()
        focusTo(RuleKeys.weekday(1))
        remote.ok()
        assertEquals("weekdays:[1]", events.calls.last())
        // The duration says where it ends: 23:30 + 60 min ends the next day.
        focusTo(RuleKeys.DURATION)
        remote.assertFocused(s(R.string.live_rules_recurring_untilNextDay, "\u0000").substringAfter("\u0000"))
        remote.right()
        assertEquals("minutes:75", events.calls.last())
        compose.onNodeWithText(s(R.string.live_rules_recurring_untilEnded)).assertExists()
        // The name opens the keyboard; Back returns to the dialog.
        focusTo(RecordingDialogKeys.NAME)
        remote.assertFocused("Testsender 1, täglich 23:30")
        // The channel opens its menu; a pick comes back.
        repeat(20) { if (!remote.focusedLabel().contains(s(R.string.live_recordings_manual_channel))) remote.up() }
        remote.ok()
        remote.assertFocused("Testsender 1")
        remote.down()
        remote.ok()
        assertEquals("channel:2", events.calls.last())
        // Without a day the dialog is not complete: «Aufnahme planen» waits.
        compose.onNodeWithTag(RecordingDialogKeys.SAVE).assertIsNotEnabled()
        compose.onNodeWithText(s(R.string.live_rules_recurring_incomplete)).assertExists()
        remote.assertEveryControlReachable()
        remote.back()
        assertEquals("close", events.calls.last())
    }

    @Test
    fun ld03ChangesARecurringRuleAndEndsIt() {
        val rule = testRule("w1", kind = LiveRuleKind.RECURRING, name = "Testzeit Eins")
        val ui = LiveRecurringUi(rule = rule, channelId = 1, channelName = "Testsender 1", start = LocalTime.of(19, 30), minutes = 25, repeat = LiveRepeat.Daily, weekdays = (1..7).toSet(), name = "Testzeit Eins")
        val events = RecurringEvents()
        remote.show { RecurringDialog(ui, channels, events, canOnce = false) }
        compose.onNodeWithText(s(R.string.live_rules_recurring_changeTitle)).assertIsDisplayed()
        // A rule stays a rule: «einmal» is not offered, «täglich» is the first choice.
        remote.down()
        remote.assertFocused(s(R.string.live_rules_repeat_daily))
        remote.left()
        assertTrue(events.calls.isEmpty())
        remote.right()
        assertEquals("repeat:${LiveRepeat.Workdays}", events.calls.last())
        // The three buttons one below the other: «Abbrechen», «Speichern», «Wiederkehrende Aufnahme beenden».
        compose.onNodeWithTag(RecordingDialogKeys.CANCEL).requestFocus()
        remote.settle()
        remote.down()
        remote.assertFocused(s(R.string.common_save))
        remote.ok()
        assertEquals("save", events.calls.last())
        remote.down()
        remote.assertFocused(s(R.string.live_rules_recurring_end))
        remote.ok()
        assertEquals("end", events.calls.last())
        remote.assertEveryControlReachable()
    }

    private class QuestionEvents : RuleQuestionEvents {
        val calls = mutableListOf<String>()
        override fun onWhole(whole: Boolean) { calls += "whole:$whole" }
        override fun onRecordings(choice: LiveRuleEnd) { calls += "recordings:$choice" }
        override fun onConfirm() { calls += "confirm" }
        override fun onDismiss() { calls += "dismiss" }
    }

    @Test
    fun ld06EndsASeriesAndAsksAboutItsRecordings() {
        val rule = testRule("s3", name = "Testserie Delta", scheduled = 2, recordings = 6)
        val events = QuestionEvents()
        remote.show { RuleQuestionDialog(LiveRuleQuestion(LiveRuleAsk.End, rule = rule), events) }
        compose.onNodeWithText(s(R.string.live_rules_end_question_series, "Testserie Delta")).assertIsDisplayed()
        compose.onNodeWithText(q(R.plurals.live_rules_end_appointments, 2)).assertIsDisplayed()
        // The harmless button first.
        remote.assertFocused(s(R.string.live_recordings_delete_keep))
        // A held OK (a repeat of the press that opened the question) does nothing.
        holdOk()
        assertTrue(events.calls.isEmpty())
        remote.up()
        remote.assertFocused(q(R.plurals.live_rules_end_recordings, 6))
        remote.right()
        assertEquals("recordings:${LiveRuleEnd.Delete}", events.calls.last())
        remote.down()
        remote.right()
        remote.assertFocused(s(R.string.live_rules_end_confirm))
        remote.ok()
        assertEquals("confirm", events.calls.last())
        remote.assertEveryControlReachable()
        remote.back()
        assertEquals("dismiss", events.calls.last())
    }

    @Test
    fun ld06LeavesOutOneAppointmentOfARule() {
        val row = testRecording("a-2", state = LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.RULE, start = now + 90 * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta").brief()
        val events = QuestionEvents()
        remote.show { RuleQuestionDialog(LiveRuleQuestion(LiveRuleAsk.Appointment, row = row), events) }
        remote.assertFocused(s(R.string.live_recordings_delete_keep))
        remote.up()
        remote.assertFocused(s(R.string.live_rules_skip_one))
        remote.right()
        assertEquals("whole:true", events.calls.last())
        remote.down()
        remote.right()
        remote.assertFocused(s(R.string.live_recordings_delete_notRecord))
        remote.ok()
        assertEquals("confirm", events.calls.last())
        remote.assertEveryControlReachable()
    }

    /** OK held down: the key arrives again with a repeat count. */
    private fun holdOk() {
        compose.runOnUiThread {
            val t = android.os.SystemClock.uptimeMillis()
            compose.activity.dispatchKeyEvent(KeyEvent(t, t, KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DPAD_CENTER, 1))
            compose.activity.dispatchKeyEvent(KeyEvent(t, t, KeyEvent.ACTION_UP, KeyEvent.KEYCODE_DPAD_CENTER, 0))
        }
        remote.settle()
    }

    private class MenuEvents : ProgrammeMenuEvents {
        val calls = mutableListOf<String>()
        override fun onWatch(channel: LiveChannel) { calls += "watch" }
        override fun onRemind(lead: com.slouchcat.core.api.generated.models.LiveReminderLead) { calls += "remind" }
        override fun onForget() { calls += "forget" }
        override fun onChannelProgramme(channel: LiveChannel) { calls += "channel" }
        override fun onRetry() { calls += "retry" }
        override fun onDismiss() { calls += "dismiss" }
    }

    private fun programme(series: Boolean, ruleId: String? = null): LiveProgramme {
        val brief = testProgramme(1, now + 60 * minute, 45, "Testserie Beta")
        return LiveProgramme(
            ref = brief.ref, title = brief.title, start = brief.start, channel = channels[0], stop = brief.stop,
            state = LiveProgramme.State.UPCOMING,
            actions = LiveProgrammeAllOfActions(watch = false, remind = true, record = true, recordSeries = series),
            mine = ruleId?.let { LiveProgrammeAllOfMine(ruleId = it) },
        )
    }

    @Test
    fun ls06OffersTheSeriesWhereTheServerDoes() {
        val events = MenuEvents()
        val marks = mutableListOf<LiveSeriesMark>()
        remote.show { ProgrammeMenu(Loadable.Ready(programme(series = true)), null, false, null, events, now = now, series = LiveSeriesMark.Record, onSeries = { marks += it }) }
        repeat(4) { if (!remote.focusedLabel().contains(s(R.string.live_rules_series_title))) remote.down() }
        remote.assertFocused(s(R.string.live_rules_series_title))
        remote.ok()
        assertEquals(listOf<LiveSeriesMark>(LiveSeriesMark.Record), marks)
        remote.assertEveryControlReachable()
    }

    @Test
    fun ls06NamesAPlannedSeriesToChangeIt() {
        val marks = mutableListOf<LiveSeriesMark>()
        remote.show { ProgrammeMenu(Loadable.Ready(programme(series = true, ruleId = "s1")), null, false, null, MenuEvents(), now = now, series = LiveSeriesMark.Planned("s1"), onSeries = { marks += it }) }
        repeat(4) { if (!remote.focusedLabel().contains(s(R.string.live_rec_seriesPlannedLabel))) remote.down() }
        remote.assertFocused(s(R.string.live_rec_seriesPlanned))
        remote.ok()
        assertEquals(listOf<LiveSeriesMark>(LiveSeriesMark.Planned("s1")), marks)
    }

    private class KeepEvents : RetentionKeepEvents {
        val calls = mutableListOf<String>()
        override fun onDays(choice: LiveRetentionSuggestion) { calls += "days:${choice.value}" }
        override fun onAlways(on: Boolean) { calls += "always:$on" }
        override fun onSave() { calls += "save" }
        override fun onClose() { calls += "close" }
    }

    private val episode = testRecording(
        "e-9", kind = LiveRecordingKind.RULE, start = now - 300 * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta",
        retention = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEEP_LAST, keepLast = 10),
    ).brief()

    @Test
    fun ld11KeepsOneEpisodeOfASeriesBesideItsN() {
        val events = KeepEvents()
        remote.show { RetentionKeepDialog(LiveRetentionUi.of(episode), "Testserie Beta", events) }
        // «Aufbewahren» first, then «Diese Folge immer behalten (zählt nicht zu den 10)».
        remote.assertFocused(s(R.string.live_recordings_retention_label))
        remote.right()
        assertEquals("days:7", events.calls.last())
        remote.down()
        remote.assertFocused(q(R.plurals.live_recordings_retention_keepAlways, 10))
        remote.ok()
        assertEquals("always:true", events.calls.last())
        remote.down()
        focusTo(RecordingDialogKeys.SAVE)
        remote.ok()
        assertEquals("save", events.calls.last())
        remote.assertEveryControlReachable()
        remote.back()
        assertEquals("close", events.calls.last())
    }

    @Test
    fun ld11RestsTheDaysWhileTheEpisodeIsKept() {
        val events = KeepEvents()
        val kept = episode.copy(retention = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEPT, keepLast = 10))
        remote.show { RetentionKeepDialog(LiveRetentionUi.of(kept), "Testserie Beta", events) }
        // The days rest (Z-12): no field to step, the switch has the focus.
        compose.onNodeWithTag(RecordingDialogKeys.RETENTION).assertDoesNotExist()
        remote.assertFocused(q(R.plurals.live_recordings_retention_keepAlways, 10))
        remote.ok()
        assertEquals("always:false", events.calls.last())
        remote.assertEveryControlReachable()
    }

    @Test
    fun ld11WithoutTheNOfARuleHasNoSwitch() {
        val single = testRecording("x-9", start = now - 300 * minute, title = "Testsendung Einzeln").brief()
        remote.show { RetentionKeepDialog(LiveRetentionUi.of(single), "Testsendung Einzeln", KeepEvents()) }
        remote.assertFocused(s(R.string.live_recordings_retention_label))
        compose.onNodeWithTag(RuleKeys.KEEP_ALWAYS).assertDoesNotExist()
    }

    private class ProgrammeEvents : LiveScheduledEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) = Unit
        override fun onNew() = Unit
        override fun onWarnings() = Unit
        override fun onChange(row: LiveRecordingBrief) { calls += "change:${row.id}" }
        override fun onCancel(row: LiveRecordingBrief) { calls += "cancel:${row.id}" }
        override fun onGuide() = Unit
        override fun onNearEnd() = Unit
        override fun onRetry() = Unit
        override fun onProgramme(row: LiveRecordingBrief) { calls += "programme:${row.programmeRef}" }
    }

    @Test
    fun ls11LeadsFromAnAppointmentToItsProgramme() {
        val withRef = testRecording("a-5", state = LiveRecordingState.SCHEDULED, start = now + 120 * minute, title = "Testsendung Mit", programmeRef = "1-ref-a").brief()
        val without = testRecording("a-6", state = LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.MANUAL, start = now + 240 * minute, title = "Testsendung Ohne").brief()
        val days = listOf(withRef, without).groupBy { java.time.Instant.ofEpochMilli(it.start).atZone(java.time.ZoneId.systemDefault()).toLocalDate() }.map { (d, rows) -> com.slouchcat.core.browse.live.LiveScheduledDay(d, rows) }
        val events = ProgrammeEvents()
        remote.show { LiveScheduledScreen(LiveScheduledUi(days = Loadable.Ready(days), total = 2), events, now = now) }
        remote.assertFocused("Testsendung Mit")
        remote.ok()
        repeat(4) { if (!remote.focusedLabel().contains(s(R.string.live_recordings_scheduled_toProgramme))) remote.down() }
        remote.assertFocused(s(R.string.live_recordings_scheduled_toProgramme))
        remote.ok()
        assertEquals("programme:1-ref-a", events.calls.last())
        remote.assertFocused("Testsendung Mit")
        // Without a programme (a manual one): no «Zur Sendung».
        remote.down()
        remote.assertFocused("Testsendung Ohne")
        remote.ok()
        compose.onNodeWithTag(RuleKeys.MENU_PROGRAMME).assertDoesNotExist()
    }

    private class PlanEvents : PlanDialogEvents {
        val calls = mutableListOf<String>()
        override fun onPre(minutes: Int?) { calls += "pre:$minutes" }
        override fun onPost(minutes: Int?) { calls += "post:$minutes" }
        override fun onRetention(choice: LiveRetentionSuggestion) { calls += "retention" }
        override fun onManual(channelId: Long?, start: Long?, end: Long?, name: String?) { calls += "manual" }
        override fun onSave() { calls += "save" }
        override fun onClose() { calls += "close" }
        override fun onRepeat(repeat: LiveRepeat) { calls += "repeat:$repeat" }
        override fun onSeries() { calls += "series" }
    }

    @Test
    fun ld01LeadsToTheSeriesBelowItsButtons() {
        val programme = testProgramme(1, now + 60 * minute, 45, "Testsendung Ohne Folgen")
        val events = PlanEvents()
        remote.show { PlanDialog(LivePlanUi(LivePlanTarget.Programme(programme, "Testsender 1")), emptyList(), events, now = now, seriesLink = LiveSeriesLink.EveryAiring) }
        // Down from the fields still reaches «Aufnahme planen» first; the link comes after the buttons.
        focusTo(RecordingDialogKeys.SAVE)
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_plan_insteadTitle))
        remote.ok()
        assertEquals("series", events.calls.last())
        remote.assertEveryControlReachable()
    }

    @Test
    fun ld03OnceOffersTheRepetition() {
        val events = PlanEvents()
        remote.show { PlanDialog(LivePlanUi(LivePlanTarget.Manual(), pre = 0, post = 0), emptyList(), events, now = now, repeat = true) }
        remote.down()
        remote.assertFocused(s(R.string.live_rules_repeat_once))
        remote.right()
        assertEquals("repeat:${LiveRepeat.Daily}", events.calls.last())
    }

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
        override fun onStack(stack: LiveRecordingSeries) { calls += "stack:${stack.ruleId}" }
        override fun onAllRecordings() { calls += "all" }
    }

    private fun paged(vararg rows: LiveRecordingBrief) = Paged(if (rows.isEmpty()) Loadable.Empty else Loadable.Ready(rows.toList()), rows.size)

    @Test
    fun ls08StacksTheEpisodesOfASeriesInTheRowSeries() {
        val keepLast = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEEP_LAST, keepLast = 10)
        val episode = testRecording("e-1", kind = LiveRecordingKind.RULE, start = now - 300 * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta", retention = keepLast).brief().copy(progress = com.slouchcat.core.api.generated.models.LiveRecordingBriefProgress(positionMs = 1, watched = true))
        val single = testRecording("x-1", start = now - 600 * minute, title = "Testsendung Einzeln").brief().copy(progress = com.slouchcat.core.api.generated.models.LiveRecordingBriefProgress(positionMs = 1, watched = true))
        val ui = LiveRecordingsUi(series = listOf(LiveRecordingSeries(ruleId = "s1", title = "Testserie Beta", count = 6)))
        val events = ListEvents()
        remote.show { LiveRecordingsScreen(ui, paged(), paged(episode, single), paged(), null, events, now = now) }
        // The stack first («Testserie Beta», «6 Folgen», «Serie»); the episode is not again in «Alle».
        remote.assertFocused(q(R.plurals.live_recordings_series_stack, 6, "Testserie Beta"))
        compose.onNodeWithTag(RecordingKeys.card(RecordingKeys.ROW_ALL, "e-1")).assertDoesNotExist()
        compose.onNodeWithTag(RecordingKeys.card(RecordingKeys.ROW_ALL, "x-1")).assertExists()
        remote.ok()
        assertEquals("stack:s1", events.calls.last())
        remote.assertEveryControlReachable()
    }

    @Test
    fun ls08OfOneStackListsItsEpisodesAndLeadsBack() {
        val keepLast = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEEP_LAST, keepLast = 10)
        val episode = testRecording("e-1", kind = LiveRecordingKind.RULE, start = now - 300 * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta", retention = keepLast).brief()
        val events = ListEvents()
        remote.show { LiveRecordingsScreen(LiveRecordingsUi(counts = com.slouchcat.core.api.generated.models.LiveRecordingPageCounts(all = 1, recording = 0, completed = 1, incomplete = 0, failed = 0)), paged(), paged(episode), paged(), null, events, now = now, stackTitle = "Testserie Beta") }
        assertTrue(compose.onAllNodesWithText("Testserie Beta").fetchSemanticsNodes().isNotEmpty())
        // «Behalte die letzten 10 Folgen» on the card (Z-12).
        assertTrue(compose.onAllNodesWithText(q(R.plurals.live_recordings_retention_keepLast, 10)).fetchSemanticsNodes().isNotEmpty())
        compose.onNodeWithTag(RecordingKeys.SCHEDULED).assertDoesNotExist()
        // The card says «Behalte die letzten 10 Folgen» (Z-12).
        remote.assertFocused("Testserie Beta")
        remote.assertFocused(q(R.plurals.live_recordings_retention_keepLast, 10))
        remote.up()
        remote.assertFocused(s(R.string.live_recordings_series_back))
        remote.ok()
        assertEquals("all", events.calls.last())
        remote.assertEveryControlReachable()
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
        override fun onRule(kind: LiveRuleKind) { calls += "rule:${kind.value}" }
    }

    @Test
    fun ls09LeadsFromTheOriginToTheTabOfTheRule() {
        val recording = testRecording("e-2", kind = LiveRecordingKind.RULE, start = now - 300 * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta")
        val detail = LiveRecordingDetail(
            recording = recording,
            gaps = LiveGapSummary.of(recording.gaps, now),
            lost = recording.gaps.filter { it.reason != LiveRecordingGap.Reason.SOURCE_SWITCHED },
            switches = emptyList(),
            play = recording.playOffer(),
            origin = LiveRecordingOrigin(recording.kind, recording.createdAt, recording.ruleId, recording.ruleKind, recording.ruleName),
        )
        val events = DetailEvents()
        remote.show { LiveRecordingScreen(Loadable.Ready(detail), events, now = now) }
        remote.left()
        remote.assertFocused(s(R.string.live_rules_origin_series, "Testserie Beta"))
        remote.ok()
        assertEquals("rule:series", events.calls.last())
        remote.assertEveryControlReachable()
    }

    private class ProfileEvents : LiveProfileRecordingsEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onOpenProfile(profileId: Long) { calls += "profile:$profileId" }
        override fun onOpen(row: LiveRecordingBrief) { calls += "open:${row.id}" }
        override fun onPlay(row: LiveRecordingBrief) { calls += "play:${row.id}" }
        override fun onDelete(row: LiveRecordingBrief, owner: String) { calls += "delete:${row.id}" }
        override fun onRetry() { calls += "retry" }
        override fun onBack() { calls += "back" }
        override fun onOpenRule(rule: LiveRule) { calls += "rule:${rule.id}" }
    }

    private companion object {
        /** The rows walked sideways: the weekdays and the buttons of a dialog. */
        val ROWS = listOf((1..7).map { RuleKeys.weekday(it) }, listOf(RecordingDialogKeys.CANCEL, RecordingDialogKeys.SAVE))
    }

    @Test
    fun ls14ShowsTheRulesOfAProfileOnlyToRead() {
        val rule = testRule("p-1", name = "Testserie Kind", actions = readOnlyRuleActions())
        val profile = LiveProfileRecordings(9, "Mia", 0, 0, scheduled = 1, rules = 1)
        val open = mapOf(9L to LiveProfileOpen(recordings = Loadable.Empty, scheduled = Loadable.Empty, rules = Loadable.Ready(listOf(rule))))
        val events = ProfileEvents()
        remote.show { LiveProfileRecordingsScreen(Loadable.Ready(listOf(profile)), open, null, canPlay = true, events = events, now = now) }
        remote.assertFocused(q(R.plurals.live_rules_profileRules, 1))
        compose.onNodeWithText(s(R.string.live_rules_profileCaption, "Mia")).assertIsDisplayed()
        remote.down()
        remote.assertFocused("Testserie Kind")
        remote.ok()
        assertEquals("rule:p-1", events.calls.last())
        // Read only: nothing to change, end or forget on the page.
        compose.onNodeWithTag(RuleKeys.MENU_EDIT).assertDoesNotExist()
        compose.onNodeWithText(s(R.string.live_recordings_profiles_readOnly, "Mia")).assertExists()
        remote.assertEveryControlReachable()
    }
}
