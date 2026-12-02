package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.requestFocus
import androidx.compose.ui.text.TextLayoutResult
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.browse.live.LiveGapSummary
import com.slouchcat.core.browse.live.LivePlanTarget
import com.slouchcat.core.browse.live.LivePlanUi
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingOrigin
import com.slouchcat.core.browse.live.LiveRecurringUi
import com.slouchcat.core.browse.live.LiveRepeat
import com.slouchcat.core.browse.live.LiveRetentionUi
import com.slouchcat.core.browse.live.LiveRuleAsk
import com.slouchcat.core.browse.live.LiveRuleDetail
import com.slouchcat.core.browse.live.LiveRuleQuestion
import com.slouchcat.core.browse.live.LiveScheduledDay
import com.slouchcat.core.browse.live.LiveScheduledUi
import com.slouchcat.core.browse.live.LiveSeriesTarget
import com.slouchcat.core.browse.live.LiveSeriesUi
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
import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId

/**
 * The findings of the design review of stage 6 on the TV (review-6-design-tv H1, H2, M1 to M3, N1
 * to N4, N6), each as a D-pad or layout test: what a menu says stays where it can be read, three
 * buttons do not cut one another, a chosen weekday reads as chosen in the focus, a long origin ends
 * with «…», the last button keeps a margin, an appointment names its date, LD-03 «wiederkehrend» has
 * two columns, a locked field reads as locked.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveRuleReviewTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)
    private fun q(id: Int, count: Int, vararg args: Any) = context.resources.getQuantityText(id, count).toString().replace("%1\$d", "%1\$s").format(count.toString(), *args)

    private val now = System.currentTimeMillis()
    private val minute = 60_000L

    private fun bounds(tag: String): Rect = compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

    private class RuleEvents : LiveRulesEvents {
        override fun onOpen(rule: LiveRule) = Unit
        override fun onClose(rule: LiveRule) = Unit
        override fun onEdit(rule: LiveRule) = Unit
        override fun onEnd(rule: LiveRule) = Unit
        override fun onClearEpisodes(rule: LiveRule) = Unit
        override fun onNearEnd() = Unit
        override fun onRetry() = Unit
        override fun onNew() = Unit
    }

    private class ScheduledEvents : LiveScheduledEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) = Unit
        override fun onNew() = Unit
        override fun onWarnings() = Unit
        override fun onChange(row: LiveRecordingBrief) = Unit
        override fun onCancel(row: LiveRecordingBrief) = Unit
        override fun onGuide() = Unit
        override fun onNearEnd() = Unit
        override fun onRetry() = Unit
        override fun onProgramme(row: LiveRecordingBrief) { calls += "programme:${row.programmeRef}" }
    }

    private fun appointment(id: String, offset: Long) = testRecording(id, state = LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.RULE, start = now + offset * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta").brief()

    @Test
    fun h1TheMenuOfARuleSaysItsAppointmentsAboveItsEntries() {
        val rule = testRule("s1", name = "Testserie Beta")
        val upcoming = (1..5).map { appointment("a-$it", it * 1440L) }
        val skipped = (1..4).map { testSkipped(testProgramme(2, now + it * 2000 * minute, 45, "Testserie Beta"), LiveRuleSkipped.Reason.ALREADY_RECORDED) }
        val open = mapOf("s1" to Loadable.Ready(LiveRuleDetail(rule.copy(upcoming = upcoming, skipped = skipped))))
        remote.show {
            LiveScheduledScreen(
                LiveScheduledUi(days = Loadable.Empty, seriesCount = 1, recurringCount = 0),
                ScheduledEvents(),
                now = now,
                rules = LiveScheduledRules(LiveScheduledTab.Series, onTab = {}, ui = LiveRulesTabUi(LiveRuleKind.SERIES, Paged(Loadable.Ready(listOf(rule)), 1), open), events = RuleEvents()),
            )
        }
        remote.ok()
        remote.assertFocused(s(R.string.live_recordings_scheduled_edit))
        // Three of each, «und 2 weitere», «und 1 weitere», above the first entry and on the screen.
        compose.onNodeWithTag(RuleKeys.MENU_DETAIL).assertIsDisplayed()
        assertTrue(bounds(RuleKeys.MENU_DETAIL).bottom <= bounds(RuleKeys.MENU_EDIT).top)
        compose.onNodeWithText(q(R.plurals.live_rules_preview_more, 2)).assertIsDisplayed()
        compose.onNodeWithText(q(R.plurals.live_rules_preview_more, 1)).assertIsDisplayed()
    }

    @Test
    fun theNamesOfTheRuleEntriesBeginWithTheirVisibleWord() {
        val rule = testRule("s1", name = "Testserie Beta")
        remote.show {
            LiveScheduledScreen(
                LiveScheduledUi(days = Loadable.Empty, seriesCount = 1, recurringCount = 0),
                ScheduledEvents(),
                now = now,
                rules = LiveScheduledRules(LiveScheduledTab.Series, onTab = {}, ui = LiveRulesTabUi(LiveRuleKind.SERIES, Paged(Loadable.Ready(listOf(rule)), 1), emptyMap()), events = RuleEvents()),
            )
        }
        remote.ok()
        // «Ändern: «Testserie Beta»», «Beenden: …», «Gedächtnis leeren: …» (texts of 476461c9): the name says the visible word first, then the rule.
        for ((tag, word, label) in listOf(
            Triple(RuleKeys.MENU_EDIT, s(R.string.live_recordings_scheduled_edit), s(R.string.live_rules_editLabel, "Testserie Beta")),
            Triple(RuleKeys.MENU_END, s(R.string.live_rules_endAction), s(R.string.live_rules_endLabel, "Testserie Beta")),
            Triple(RuleKeys.MENU_EPISODES, s(R.string.live_rules_episodes_action), s(R.string.live_rules_episodes_label, "Testserie Beta")),
        )) {
            val node = compose.onNodeWithTag(tag).fetchSemanticsNode()
            val name = node.config[SemanticsProperties.ContentDescription].first()
            val shown = node.config[SemanticsProperties.Text].first().text
            assertEquals(word, shown)
            assertEquals(label, name)
            assertTrue("«$name» begins with «$shown»", name.startsWith(shown))
        }
    }

    private class ProfileEvents(val onRule: (LiveRule) -> Unit) : LiveProfileRecordingsEvents {
        override fun onTab(tab: LiveTab) = Unit
        override fun onOpenProfile(profileId: Long) = Unit
        override fun onOpen(row: LiveRecordingBrief) = Unit
        override fun onPlay(row: LiveRecordingBrief) = Unit
        override fun onDelete(row: LiveRecordingBrief, owner: String) = Unit
        override fun onRetry() = Unit
        override fun onBack() = Unit
        override fun onOpenRule(rule: LiveRule) = onRule(rule)
    }

    @Test
    fun h1TheAppointmentsOfARuleOfAProfileComeIntoView() {
        val rule = testRule("p-1", name = "Testserie Kind", actions = readOnlyRuleActions())
        val rows = (1..8).map { testRecording("r-$it", start = now - it * 600 * minute, title = "Testsendung $it").brief() }
        val profile = LiveProfileRecordings(9, "Mia", rows.size, 8_000_000_000, scheduled = 0, rules = 1)
        val profiles = mapOf(9L to LiveProfileOpen(recordings = Loadable.Ready(rows), scheduled = Loadable.Empty, rules = Loadable.Ready(listOf(rule))))
        var ruleOpen by mutableStateOf<Map<String, Loadable<LiveRuleDetail>>>(emptyMap())
        val detail = rule.copy(upcoming = listOf(appointment("a-1", 1440)))
        remote.show {
            LiveProfileRecordingsScreen(Loadable.Ready(listOf(profile)), profiles, null, canPlay = false, events = ProfileEvents { ruleOpen = mapOf(it.id to Loadable.Ready(LiveRuleDetail(detail))) }, now = now, ruleOpen = ruleOpen)
        }
        compose.onNodeWithTag(RuleKeys.profileRule("p-1")).requestFocus()
        remote.settle()
        remote.ok()
        remote.settle()
        compose.onNodeWithTag(RuleKeys.profileRuleDetail("p-1")).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_rules_upcomingTitle)).assertIsDisplayed()
    }

    private class PlanEvents : PlanDialogEvents {
        override fun onPre(minutes: Int?) = Unit
        override fun onPost(minutes: Int?) = Unit
        override fun onRetention(choice: LiveRetentionSuggestion) = Unit
        override fun onManual(channelId: Long?, start: Long?, end: Long?, name: String?) = Unit
        override fun onSave() = Unit
        override fun onClose() = Unit
    }

    @Test
    fun h2ChangingAnAppointmentPutsItsThreeButtonsOneBelowTheOther() {
        val row = testRecording("c-1", state = LiveRecordingState.SCHEDULED, start = now + 120 * minute, title = "Testsendung Ändern").brief()
        remote.show { PlanDialog(LivePlanUi(LivePlanTarget.Change(row), pre = 2, post = 10), emptyList(), PlanEvents(), now = now) }
        val save = bounds(RecordingDialogKeys.SAVE)
        val abort = bounds(RecordingDialogKeys.ABORT)
        assertTrue("«Aufnahme abbrechen» below «Speichern»: $save $abort", abort.top >= save.bottom)
        remote.assertEveryControlReachable()
    }

    private class SeriesEvents : SeriesDialogEvents {
        val calls = mutableListOf<String>()
        override fun onAllChannels(all: Boolean) = Unit
        override fun onUncertain(on: Boolean) = Unit
        override fun onKeep(count: Int?) = Unit
        override fun onPre(minutes: Int?) = Unit
        override fun onPost(minutes: Int?) = Unit
        override fun onRetention(choice: LiveRetentionSuggestion) = Unit
        override fun onWindow(window: com.slouchcat.core.browse.live.LiveTimeWindow?) = Unit
        override fun onWeekdays(days: Set<Int>) { calls += "weekdays:${days.sorted()}" }
        override fun onFirstRunOnly(on: Boolean) = Unit
        override fun onSave() = Unit
        override fun onClose() = Unit
        override fun onEnd() = Unit
    }

    @Test
    fun m1AChosenWeekdayReadsAsChosenInTheFocus() {
        val programme = testProgramme(1, now + 60 * minute, 45, "Testserie Beta")
        remote.show { SeriesDialog(LiveSeriesUi(LiveSeriesTarget.Programme(programme, "Testsender 1"), weekdays = setOf(1)), SeriesEvents()) }
        compose.onNodeWithTag(RuleKeys.weekday(1)).requestFocus()
        remote.settle()
        // The check of a chosen day shows while it has the focus; a day not chosen has none.
        compose.onNodeWithTag(RuleKeys.weekdayOn(1), useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag(RuleKeys.weekdayOn(2), useUnmergedTree = true).assertDoesNotExist()
        remote.assertFocusVisible(compose.onNodeWithTag(RuleKeys.weekday(1)), compose.onNodeWithTag(RuleKeys.weekday(2)))
    }

    private class DetailEvents : LiveRecordingEvents {
        override fun onTab(tab: LiveTab) = Unit
        override fun onPlay(from: String) = Unit
        override fun onRetention() = Unit
        override fun onStop() = Unit
        override fun onDelete() = Unit
        override fun onBack() = Unit
        override fun onRetry() = Unit
    }

    @Test
    fun m2ALongOriginEndsWithAnEllipsisNotACut() {
        val name = "Testserie mit einem sehr langen Namen, der auf einem Fernseher nicht auf eine Zeile passt, und noch länger"
        val recording = testRecording("e-2", kind = LiveRecordingKind.RULE, start = now - 300 * minute, title = "Testserie", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = name)
        val detail = LiveRecordingDetail(
            recording = recording,
            gaps = LiveGapSummary.of(recording.gaps, now),
            lost = recording.gaps.filter { it.reason != LiveRecordingGap.Reason.SOURCE_SWITCHED },
            switches = emptyList(),
            play = recording.playOffer(),
            origin = LiveRecordingOrigin(recording.kind, recording.createdAt, recording.ruleId, recording.ruleKind, recording.ruleName),
        )
        remote.show { LiveRecordingScreen(Loadable.Ready(detail), DetailEvents(), now = now) }
        val text = s(R.string.live_rules_origin_series, name)
        val node = compose.onNodeWithText(text, useUnmergedTree = true).fetchSemanticsNode()
        val layouts = mutableListOf<TextLayoutResult>()
        node.config[SemanticsActions.GetTextLayoutResult].action!!.invoke(layouts)
        val layout = layouts.single()
        val last = layout.lineCount - 1
        assertFalse("the origin is cut without «…»", layout.hasVisualOverflow && !layout.isLineEllipsized(last))
    }

    @Test
    fun m3TheLastButtonKeepsTheMarginOfTheDialog() {
        val rule = testRule("s2", name = "Testserie Gamma", firstRunDetectable = true, episodesDetectable = false)
        remote.show { SeriesDialog(LiveSeriesUi(LiveSeriesTarget.Change(rule), pre = 2, post = 10, uncertain = true), SeriesEvents()) }
        compose.onNodeWithTag(RuleKeys.END_RULE).requestFocus()
        remote.settle()
        compose.onNode(isFocused() and hasTestTag(RuleKeys.END_RULE)).assertExists()
        val pane = compose.onNode(SemanticsMatcher.keyIsDefined(SemanticsProperties.PaneTitle)).fetchSemanticsNode().boundsInRoot
        val button = bounds(RuleKeys.END_RULE)
        val margin = with(compose.density) { TvDimens.Dialog.PadY.toPx() }
        assertTrue("gap ${pane.bottom - button.bottom} < $margin", pane.bottom - button.bottom >= margin * 0.9f)
    }

    private class QuestionEvents : RuleQuestionEvents {
        override fun onWhole(whole: Boolean) = Unit
        override fun onRecordings(choice: LiveRuleEnd) = Unit
        override fun onConfirm() = Unit
        override fun onDismiss() = Unit
    }

    @Test
    fun n3AnAppointmentNamesItsDateNotToday() {
        val row = appointment("a-9", 30)
        remote.show { RuleQuestionDialog(LiveRuleQuestion(LiveRuleAsk.Appointment, row = row), QuestionEvents()) }
        val today = s(R.string.live_guide_today)
        val tomorrow = s(R.string.live_guide_tomorrow)
        val sentence = compose.onNodeWithText("Testserie Beta", substring = true).fetchSemanticsNode().config[SemanticsProperties.Text].joinToString { it.text }
        assertFalse(sentence, sentence.contains(today) || sentence.contains(tomorrow))
        val day = Instant.ofEpochMilli(row.start).atZone(ZoneId.systemDefault()).dayOfMonth.toString()
        assertTrue(sentence, sentence.contains(day))
    }

    private class RecurringEvents : RecurringDialogEvents {
        override fun onChannel(channel: com.slouchcat.core.api.generated.models.LiveChannel) = Unit
        override fun onRepeat(repeat: LiveRepeat) = Unit
        override fun onWeekdays(days: Set<Int>) = Unit
        override fun onStart(start: LocalTime) = Unit
        override fun onMinutes(minutes: Int) = Unit
        override fun onPre(minutes: Int) = Unit
        override fun onPost(minutes: Int) = Unit
        override fun onName(name: String?) = Unit
        override fun onKeep(count: Int?) = Unit
        override fun onRetention(choice: LiveRetentionSuggestion) = Unit
        override fun onSave() = Unit
        override fun onClose() = Unit
        override fun onEnd() = Unit
    }

    @Test
    fun n4TheRecurringRecordingHasTwoColumnsAsTheSingleOne() {
        val ui = LiveRecurringUi(channelId = 1, channelName = "Testsender 1", start = LocalTime.of(19, 30), minutes = 25, repeat = LiveRepeat.Workdays, weekdays = setOf(1, 2, 3, 4, 5), name = "Testzeit")
        remote.show { RecurringDialog(ui, listOf(testChannel(1)), RecurringEvents()) }
        assertTrue(bounds(RecordingDialogKeys.PRE).left >= bounds(RecordingDialogKeys.CHANNEL).right)
        remote.assertFocused(s(R.string.live_recordings_manual_channel))
        remote.right()
        remote.assertFocused(s(R.string.live_recordings_plan_pre))
        remote.assertEveryControlReachable()
    }

    @Test
    fun n6TheLockedFirstRunReadsAsLocked() {
        val rule = testRule("s3", name = "Testserie Delta", firstRunDetectable = false)
        remote.show { SeriesDialog(LiveSeriesUi(LiveSeriesTarget.Change(rule), pre = 2, post = 10), SeriesEvents()) }
        compose.onNodeWithTag(RuleKeys.FIRST_RUN_LOCKED).assertIsNotEnabled()
        compose.onNodeWithText(s(R.string.live_rules_firstRun_locked), useUnmergedTree = true).assertExists()
    }

    @Test
    fun n1TheMenuOfAnAppointmentLeadsToTheProgramme() {
        val row = testRecording("a-5", state = LiveRecordingState.SCHEDULED, start = now + 120 * minute, title = "Testsendung Mit", programmeRef = "1-ref-a").brief()
        val events = ScheduledEvents()
        remote.show { LiveScheduledScreen(LiveScheduledUi(days = Loadable.Ready(listOf(LiveScheduledDay(Instant.ofEpochMilli(row.start).atZone(ZoneId.systemDefault()).toLocalDate(), listOf(row)))), total = 1), events, now = now) }
        remote.ok()
        repeat(4) { if (!remote.focusedLabel().contains(s(R.string.live_recordings_scheduled_toProgramme))) remote.down() }
        remote.assertFocused(s(R.string.live_recordings_scheduled_toProgramme))
        remote.ok()
        assertEquals("programme:1-ref-a", events.calls.last())
    }

    private class ListEvents : LiveRecordingsEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) = Unit
        override fun onOpen(row: LiveRecordingBrief) = Unit
        override fun onScheduled() = Unit
        override fun onNew() = Unit
        override fun onProfiles() = Unit
        override fun onGuide() = Unit
        override fun onNearEnd(row: String) = Unit
        override fun onRetry() = Unit
        override fun onStack(stack: com.slouchcat.core.api.generated.models.LiveRecordingSeries) { calls += "stack:${stack.ruleId}" }
    }

    /** An episode of the stack, watched (not in «Neu»): it shows only as the stack. */
    private val watchedEpisode get() = testRecording("e-0", kind = LiveRecordingKind.RULE, start = now - 300 * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta").brief()
        .copy(progress = com.slouchcat.core.api.generated.models.LiveRecordingBriefProgress(positionMs = 1, watched = true))

    private val server = okhttp3.HttpUrl.Builder().scheme("https").host("server.invalid").build()

    private val logo = com.slouchcat.core.api.generated.models.LiveImageRef(url = "/api/v1/live/images/channel/1/w256?v=h1", hash = "h1")

    private fun stack(
        image: com.slouchcat.core.api.generated.models.LiveImageRef? = null,
        channelLogo: com.slouchcat.core.api.generated.models.LiveImageRef? = logo,
        newCount: Int = 2,
    ) = com.slouchcat.core.api.generated.models.LiveRecordingSeries(
        ruleId = "s1", title = "Testserie Beta", count = 6, bytes = 12_400_000_000, latestStart = now - 3 * 1440 * minute, newCount = newCount, incompleteCount = 1, keepLast = 10,
        channelId = 1, channelName = "Testsender 1", channelNumber = 1, image = image, channelLogo = channelLogo,
    )

    private fun layoutOf(node: androidx.compose.ui.semantics.SemanticsNode): TextLayoutResult {
        val layouts = mutableListOf<TextLayoutResult>()
        node.config[SemanticsActions.GetTextLayoutResult].action!!.invoke(layouts)
        return layouts.single()
    }

    @Test
    fun r3AStackWithoutAStoredLogoLoadsNothing() {
        // `channelLogo` without a hash: the channel has no stored logo (or is not visible), the initials show.
        remote.show { LiveRecordingsScreen(com.slouchcat.core.browse.live.LiveRecordingsUi(series = listOf(stack(channelLogo = com.slouchcat.core.api.generated.models.LiveImageRef(url = "/api/v1/live/images/channel/1/w256")))), Paged(Loadable.Empty, 0), Paged(Loadable.Ready(listOf(watchedEpisode)), 1), Paged(Loadable.Empty, 0), server, ListEvents(), now = now) }
        compose.onNodeWithTag(RuleKeys.stackLogo("s1"), useUnmergedTree = true).assertDoesNotExist()
        compose.onNodeWithText("T1", useUnmergedTree = true).assertExists()
    }

    @Test
    @Config(fontScale = 2f)
    fun r2TheSignsOfAStackWrapInsteadOfCuttingAWord() {
        remote.show { LiveRecordingsScreen(com.slouchcat.core.browse.live.LiveRecordingsUi(series = listOf(stack(newCount = 12))), Paged(Loadable.Empty, 0), Paged(Loadable.Ready(listOf(watchedEpisode)), 1), Paged(Loadable.Empty, 0), server, ListEvents(), now = now) }
        val card = bounds(RuleKeys.stack("s1"))
        for (text in listOf(s(R.string.live_rules_kind_series), q(R.plurals.live_recordings_series_newCount, 12), s(R.string.live_recordings_state_incomplete))) {
            val node = compose.onNode(androidx.compose.ui.test.hasText(text) and androidx.compose.ui.test.hasAnyAncestor(hasTestTag(RuleKeys.stackSigns("s1"))), useUnmergedTree = true).fetchSemanticsNode()
            assertFalse("«$text» is cut", layoutOf(node).hasVisualOverflow)
            assertTrue("«$text» leaves the card", node.boundsInRoot.right <= card.right + 1f)
        }
    }

    @Test
    fun r1ASkippedAiringKeepsItsReasonOnTwoLines() {
        val rule = testRule("s1", name = "Testserie Beta")
        val longChannel = com.slouchcat.core.api.generated.models.LiveRuleSkipped(
            programme = testProgramme(2, now + 2000 * minute, 45, "Testserie Beta"),
            channelName = "Testsender mit einem ziemlich langen Namen für den Fernseher",
            reason = LiveRuleSkipped.Reason.OTHER_CHANNEL,
            channelId = 2,
        )
        val open = mapOf("s1" to Loadable.Ready(LiveRuleDetail(rule.copy(upcoming = emptyList(), skipped = listOf(longChannel)))))
        remote.show {
            LiveScheduledScreen(
                LiveScheduledUi(days = Loadable.Empty, seriesCount = 1, recurringCount = 0),
                ScheduledEvents(),
                now = now,
                rules = LiveScheduledRules(LiveScheduledTab.Series, onTab = {}, ui = LiveRulesTabUi(LiveRuleKind.SERIES, Paged(Loadable.Ready(listOf(rule)), 1), open), events = RuleEvents()),
            )
        }
        remote.ok()
        val reason = s(R.string.live_rules_skipped_other_channel)
        val node = compose.onNode(androidx.compose.ui.test.hasText(reason, substring = true), useUnmergedTree = true).fetchSemanticsNode()
        val layout = layoutOf(node)
        // Every character is laid out and nothing is hidden: the reason at the end is read in full.
        assertEquals("the reason is cut", layout.layoutInput.text.length, layout.getLineEnd(layout.lineCount - 1, visibleEnd = true))
        assertFalse("the reason is cut", layout.hasVisualOverflow)
    }

    @Test
    fun ls08TheStackOfASeriesShowsWhatItsNeighboursShow() {
        val events = ListEvents()
        remote.show { LiveRecordingsScreen(com.slouchcat.core.browse.live.LiveRecordingsUi(series = listOf(stack())), Paged(Loadable.Empty, 0), Paged(Loadable.Ready(listOf(watchedEpisode)), 1), Paged(Loadable.Empty, 0), server, events, now = now) }
        // «Testserie Beta · 6 Folgen», the signs «Serie», «2 neu», «Unvollständig», the size, channel and «letzte …», «Behalte die letzten 10 Folgen».
        remote.assertFocused(q(R.plurals.live_recordings_series_stack, 6, "Testserie Beta"))
        val size = s(R.string.live_recordings_series_size, android.text.format.Formatter.formatShortFileSize(context, 12_400_000_000))
        for (text in listOf(q(R.plurals.live_recordings_series_newCount, 2), s(R.string.live_recordings_state_incomplete), size, q(R.plurals.live_recordings_retention_keepLast, 10))) {
            remote.assertFocused(text)
            compose.onNodeWithText(text, useUnmergedTree = true).assertIsDisplayed()
        }
        remote.assertFocused("Testsender 1")
        remote.assertFocused(s(R.string.live_recordings_series_latest, "\u0000").substringBefore("\u0000"))
        // Channel and «letzte …» under the card, as its neighbours' line.
        compose.onNodeWithText("1 Testsender 1", substring = true, useUnmergedTree = true).assertIsDisplayed()
        // Without a picture the logo of the channel of the newest recording.
        compose.onNodeWithTag(RuleKeys.stackLogo("s1"), useUnmergedTree = true).assertExists()
        compose.onNodeWithTag(RuleKeys.stackImage("s1"), useUnmergedTree = true).assertDoesNotExist()
        remote.ok()
        assertEquals("stack:s1", events.calls.last())
        remote.assertEveryControlReachable()
    }

    @Test
    fun ls08TheStackShowsThePictureOfItsNewestRecording() {
        val picture = com.slouchcat.core.api.generated.models.LiveImageRef(url = "/api/v1/live/images/programme/p1/w640", hash = "h1")
        remote.show { LiveRecordingsScreen(com.slouchcat.core.browse.live.LiveRecordingsUi(series = listOf(stack(picture))), Paged(Loadable.Empty, 0), Paged(Loadable.Ready(listOf(watchedEpisode)), 1), Paged(Loadable.Empty, 0), server, ListEvents(), now = now) }
        compose.onNodeWithTag(RuleKeys.stackImage("s1"), useUnmergedTree = true).assertExists()
        compose.onNodeWithTag(RuleKeys.stackLogo("s1"), useUnmergedTree = true).assertDoesNotExist()
    }

    @Test
    fun ls08TheListOfAStackTakesTheNOfItsRule() {
        // The recordings of the page carry no N (another profile's view, an older recording): the stack's N counts.
        val episode = testRecording("e-1", kind = LiveRecordingKind.RULE, start = now - 300 * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta").brief()
        remote.show { LiveRecordingsScreen(com.slouchcat.core.browse.live.LiveRecordingsUi(), Paged(Loadable.Empty, 0), Paged(Loadable.Ready(listOf(episode)), 1), Paged(Loadable.Empty, 0), null, ListEvents(), now = now, stackTitle = "Testserie Beta", stackKeepLast = 10) }
        compose.onNodeWithText(q(R.plurals.live_recordings_retention_keepLast, 10)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_recordings_series_keepAll)).assertDoesNotExist()
    }

    private class KeepEvents : RetentionKeepEvents {
        override fun onDays(choice: LiveRetentionSuggestion) = Unit
        override fun onAlways(on: Boolean) = Unit
        override fun onSave() = Unit
        override fun onClose() = Unit
    }

    @Test
    fun n2TheRestingDaysStayVisibleLockedWithTheirReason() {
        val kept = testRecording(
            "e-9", kind = LiveRecordingKind.RULE, start = now - 300 * minute, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta",
            retention = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEPT, keepLast = 10),
        ).brief()
        remote.show { RetentionKeepDialog(LiveRetentionUi.of(kept), "Testserie Beta", KeepEvents()) }
        // The days first, visible and locked with the reason, then the switch with the focus.
        compose.onNodeWithTag(RuleKeys.DAYS_LOCKED).assertIsDisplayed().assertIsNotEnabled()
        compose.onNodeWithText(s(R.string.live_recordings_retention_daysResting), useUnmergedTree = true).assertIsDisplayed()
        assertTrue(bounds(RuleKeys.DAYS_LOCKED).bottom <= bounds(RuleKeys.KEEP_ALWAYS).top)
        remote.assertFocused(q(R.plurals.live_recordings_retention_keepAlways, 10))
    }
}
