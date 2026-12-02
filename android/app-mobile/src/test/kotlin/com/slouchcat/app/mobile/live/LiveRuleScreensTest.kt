package com.slouchcat.app.mobile.live

import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelected
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.performClick
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingPageCounts
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingSeries
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleOwnedByOtherProfile
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.api.generated.models.LiveRuleState
import com.slouchcat.core.browse.live.LiveClock
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveGapSummary
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingFilter
import com.slouchcat.core.browse.live.LiveRecordingOrigin
import com.slouchcat.core.browse.live.LiveRecordingsUi
import com.slouchcat.core.browse.live.LiveRuleDetail
import com.slouchcat.core.browse.live.LiveScheduledDay
import com.slouchcat.core.browse.live.LiveScheduledUi
import com.slouchcat.core.browse.live.LiveSeriesMark
import com.slouchcat.core.browse.live.deleteQuestion
import com.slouchcat.core.browse.live.playOffer
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.readOnlyRuleActions
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.browse.testing.testRule
import com.slouchcat.core.browse.testing.testSkipped
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveRecordingSort
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.LocalDate
import java.time.ZoneId

private const val RULE_NOW = 1_796_000_000_000L
private const val RULE_MIN = 60_000L
private val RULE_ZONE: ZoneId = ZoneId.of("Europe/Zurich")

/** The short name of a weekday (1 = Monday) as the page writes it. */
private fun shortDay(day: Int): String =
    java.time.DayOfWeek.of(day).getDisplayName(java.time.format.TextStyle.SHORT_STANDALONE, androidx.test.core.app.ApplicationProvider.getApplicationContext<android.content.Context>().resources.configuration.locales[0]).trimEnd('.')

/** «Testserie · 2 Folgen» as the page writes it. */
private fun stackText(title: String, count: Int): String =
    androidx.test.core.app.ApplicationProvider.getApplicationContext<android.content.Context>().resources
        .getQuantityString(R.plurals.live_recordings_series_stack, count).replace("%1\$d", "%1\$s").format(count.toString(), title)

private fun <T> pagedOf(rows: List<T>) = Paged(if (rows.isEmpty()) Loadable.Empty else Loadable.Ready(rows), total = rows.size)

private fun ruleRow(id: String, kind: LiveRuleKind, ruleId: String, title: String, start: Long = RULE_NOW + 1440 * RULE_MIN) =
    testRecording(id, LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.RULE, start = start, title = title, ruleId = ruleId, ruleKind = kind, ruleName = title).brief()

/**
 * LS-11 «Geplant», tabs «Serien» and «Wiederkehrend» of the phone (concept 28 stage 6, `14` 3.11,
 * rule 8, AK-L-296): the chips of the tabs, each rule a card that is closed until opened (the next
 * appointments, the skipped airings with their reason, «Gedächtnis leeren»), «Ändern» and
 * «Beenden» only where `actions` allow; every control reachable and labelled at two widths and a
 * large font; the empty tab says what to do.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRulesScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private var open = mapOf<String, Loadable<LiveRuleDetail>>()

    private val recorder = object : LiveRulesEvents {
        override fun onTab(tab: LiveTab) { events += "tab:$tab" }
        override fun onScheduledTab(tab: ScheduledTab) { events += "scheduled:$tab" }
        override fun onNew() { events += "new" }
        override fun onToggle(rule: LiveRule) { events += "toggle:${rule.id}" }
        override fun onEdit(rule: LiveRule) { events += "edit:${rule.id}" }
        override fun onEnd(rule: LiveRule) { events += "end:${rule.id}" }
        override fun onClear(rule: LiveRule) { events += "clear:${rule.id}" }
        override fun onMore() { events += "more" }
        override fun onRetry() { events += "retry" }
        override fun onGuide() { events += "guide" }
    }

    private val upcoming = ruleRow("u1", LiveRuleKind.SERIES, "s1", "Testserie s1")
    private val skipped = testSkipped(testProgramme(2, RULE_NOW + 2 * 1440 * RULE_MIN, title = "Testserie s1"), LiveRuleSkipped.Reason.ALREADY_RECORDED)
    private val series = testRule("s1", firstRunOnly = true, keepLast = 10, scheduled = 1, recordings = 6, windowFrom = "20:00", windowTo = "22:30", upcoming = listOf(upcoming), skipped = listOf(skipped))
    private val suspended = testRule("s2", allChannels = true, state = LiveRuleState.SUSPENDED, episodesDetectable = false, actions = readOnlyRuleActions(), scheduled = 0)

    private fun show(kind: LiveRuleKind, rules: List<LiveRule>) {
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { RULE_NOW }, zone = { RULE_ZONE })) {
                    LiveRulesScreen(kind, pagedOf(rules), open, series = 2, recurring = 1, events = recorder, guide = true, snackbar = SnackbarHostState())
                }
            }
        }
    }

    private fun page() {
        open = mapOf("s1" to Loadable.Ready(LiveRuleDetail(series)))
        show(LiveRuleKind.SERIES, listOf(series, suspended))
        compose.assertControlsThroughTheList()
        // The chips of LS-11 with their numbers; «Serien» is chosen.
        compose.onNode(hasTestTag(LiveRuleKeys.tab(ScheduledTab.Series)) and isSelected()).assertExists()
        compose.onNode(hasText(s(R.string.live_rules_tab_recurring) + " 1") and hasClickAction()).performClick()
        // What the rule records, in words.
        compose.reach(hasText(s(R.string.live_rules_firstRunOnly), substring = true)).assertExists()
        compose.reach(hasText(pluralOf(R.plurals.live_rules_scheduled, 1), substring = true)).assertExists()
        // Opened: the next appointment and the skipped airing with its reason; «Gedächtnis leeren».
        compose.reach(hasText(s(R.string.live_rules_upcomingTitle))).assertExists()
        compose.reach(hasText(s(R.string.live_rules_skipped_already_recorded), substring = true)).assertExists()
        compose.reach(hasTestTag(LiveRuleKeys.episodes("s1"))).performClick()
        compose.reach(hasTestTag(LiveRuleKeys.edit("s1"))).performClick()
        compose.reach(hasTestTag(LiveRuleKeys.end("s1"))).performClick()
        // A rule the profile may not change: its state, «Folgen nicht erkennbar», no buttons.
        compose.reach(hasText(s(R.string.live_rules_state_suspended))).assertExists()
        compose.reach(hasText(s(R.string.live_rules_episodesUnknown), substring = true)).assertExists()
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.edit("s2"))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.end("s2"))).fetchSemanticsNodes().isEmpty())
        compose.reach(hasTestTag(LiveRuleKeys.open("s2"))).performClick()
        assertEquals(listOf("scheduled:Recurring", "clear:s1", "edit:s1", "end:s1", "toggle:s2"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun seriesPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun seriesTablet() = page()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun seriesPhoneLargeFont() = page()

    @Test @Config(qualifiers = PHONE)
    fun aClosedCardShowsNoAppointments() {
        show(LiveRuleKind.SERIES, listOf(series))
        compose.assertControlsThroughTheList()
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_rules_upcomingTitle))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.episodes("s1"))).fetchSemanticsNodes().isEmpty())
    }

    @Test @Config(qualifiers = PHONE)
    fun aRecurringRuleNamesItsDaysAndTime() {
        show(LiveRuleKind.RECURRING, listOf(testRule("r1", kind = LiveRuleKind.RECURRING, keepLast = 5)))
        compose.assertControlsThroughTheList()
        compose.onNode(hasTestTag(LiveRuleKeys.tab(ScheduledTab.Recurring)) and isSelected()).assertExists()
        val days = s(R.string.live_rules_weekdays_range, shortDay(1), shortDay(5))
        val time = android.text.format.DateFormat.getTimeFormat(androidx.test.core.app.ApplicationProvider.getApplicationContext()).apply { timeZone = java.util.TimeZone.getTimeZone(RULE_ZONE) }
            .format(java.util.Date(LocalDate.of(2026, 1, 5).atTime(19, 30).atZone(RULE_ZONE).toInstant().toEpochMilli()))
        compose.reach(hasText(s(R.string.live_rules_recurringTime, days, time, "25"), substring = true)).assertExists()
        compose.reach(hasTestTag(LiveRuleKeys.NEW)).performClick()
        assertEquals(listOf("new"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun anEmptyTabSaysWhatToDo() {
        show(LiveRuleKind.SERIES, emptyList())
        compose.assertControlsThroughTheList()
        compose.reach(hasText(s(R.string.live_rules_empty_seriesBody))).assertExists()
    }
}

/**
 * LS-11 tab «Termine» with stage 6 (`14` 3.11, AK-L-292): the chips of the rules only when the
 * server answered them (a server before 1.53.0 has none); an appointment of a rule says «Serie»
 * and «Abbrechen» asks its own LD-06.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveScheduledTabsTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val row = ruleRow("u1", LiveRuleKind.SERIES, "s1", "Testserie s1")
    private val single = testRecording("a1", LiveRecordingState.SCHEDULED, start = RULE_NOW + 2 * 1440 * RULE_MIN, title = "Testplan").brief()

    private fun show(series: Int?, recurring: Int?) {
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { RULE_NOW }, zone = { RULE_ZONE })) {
                    val day = LocalDate.ofInstant(java.time.Instant.ofEpochMilli(row.start), RULE_ZONE)
                    val ui = LiveScheduledUi(days = Loadable.Ready(listOf(LiveScheduledDay(day, listOf(row, single)))), total = 2, seriesCount = series, recurringCount = recurring)
                    LiveScheduledScreen(
                        ui,
                        object : LiveScheduledEvents {
                            override fun onTab(tab: LiveTab) = Unit
                            override fun onChange(row: LiveRecordingBrief) { events += "change:${row.id}" }
                            override fun onCancel(row: LiveRecordingBrief) { events += "cancel:${row.id}" }
                            override fun onNew() = Unit
                            override fun onWarnings() = Unit
                            override fun onMore() = Unit
                            override fun onRetry() = Unit
                            override fun onGuide() = Unit
                        },
                        guide = true,
                        tabs = { ScheduledTabs(ScheduledTab.Upcoming, series, recurring, { events += "tab:$it" }) },
                        onRuleCancel = { r -> (r.ruleId != null).also { if (it) events += "leaveOut:${r.id}" } },
                    )
                }
            }
        }
    }

    private fun page() {
        show(series = 3, recurring = 0)
        compose.assertControlsThroughTheList()
        compose.onNode(hasTestTag(LiveRuleKeys.tab(ScheduledTab.Upcoming)) and isSelected()).assertExists()
        compose.onNode(hasText(s(R.string.live_rules_tab_series) + " 3") and hasClickAction()).performClick()
        compose.reach(hasTestTag(LiveScheduledKeys.row("u1"))).assertExists()
        compose.onNode(hasText(s(R.string.live_rules_kind_series), substring = true) and hasAnyAncestor(hasTestTag(LiveScheduledKeys.row("u1"))), useUnmergedTree = true).assertExists()
        compose.reach(hasTestTag(LiveScheduledKeys.cancel("u1"))).performClick()
        // A single appointment keeps the LD-06 of stage 5.
        compose.reach(hasTestTag(LiveScheduledKeys.cancel("a1"))).performClick()
        compose.onNode(hasTestTag(LiveRecordingSheetKeys.SUBMIT)).performClick()
        assertEquals(listOf("tab:Series", "leaveOut:u1", "cancel:a1"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun tabsPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun tabsTablet() = page()

    @Test @Config(qualifiers = PHONE)
    fun aServerBefore153HasNoTabs() {
        show(series = null, recurring = null)
        compose.assertControlsThroughTheList()
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.TABS)).fetchSemanticsNodes().isEmpty())
    }
}

/**
 * LS-06 «Serie aufnehmen» of the phone (`14` 3.6, Z-19, AK-L-192 in the app): the round action only
 * when the server offers it (`actions.recordSeries`), «Serie geplant» filled for the own rule
 * (`mine.ruleId`), nothing without the offer (a server before 1.53.0, AK-L-292).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveProgrammeSeriesTest {
    @get:Rule
    val compose = createComposeRule()

    private val marks = mutableListOf<String>()

    private fun programme(recordSeries: Boolean?, ruleId: String? = null) = LiveProgramme(
        ref = "1-1-aa",
        title = "Testserie",
        start = RULE_NOW + 60 * RULE_MIN,
        stop = RULE_NOW + 90 * RULE_MIN,
        channel = testChannel(1),
        state = LiveProgramme.State.UPCOMING,
        actions = LiveProgrammeAllOfActions(watch = false, remind = true, record = true, recordSeries = recordSeries),
        mine = ruleId?.let { LiveProgrammeAllOfMine(ruleId = it) },
    )

    private fun show(p: LiveProgramme) {
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { RULE_NOW }, zone = { RULE_ZONE })) {
                    LiveProgrammeScreen(Loadable.Ready(p), lead = null, busy = false, server = null, events = object : LiveProgrammeEvents {
                        override fun onBack() = Unit
                        override fun onMenu(ref: String) = Unit
                        override fun onGuide() = Unit
                        override fun onWatch(channel: com.slouchcat.core.api.generated.models.LiveChannel) = Unit
                        override fun onDetails(ref: String) = Unit
                        override fun onChannelProgramme(channel: com.slouchcat.core.api.generated.models.LiveChannel) = Unit
                        override fun onRemind(lead: com.slouchcat.core.api.generated.models.LiveReminderLead) = Unit
                        override fun onForget() = Unit
                        override fun onRetry() = Unit
                        override fun onSeries(programme: LiveProgramme, mark: LiveSeriesMark) {
                            marks += mark.toString()
                        }
                    })
                }
            }
        }
    }

    private fun record() {
        show(programme(recordSeries = true))
        compose.assertControlsThroughTheList()
        compose.reach(hasTestTag(LiveRuleKeys.SERIES_ACTION)).assertExists()
        compose.onNode(hasText(s(R.string.live_rec_series)) and hasClickAction()).performClick()
        assertEquals(listOf("Record"), marks)
    }

    @Test @Config(qualifiers = PHONE)
    fun recordTheSeriesPhone() = record()

    @Test @Config(qualifiers = TABLET)
    fun recordTheSeriesTablet() = record()

    @Test @Config(qualifiers = PHONE)
    fun theOwnSeriesIsPlanned() {
        show(programme(recordSeries = true, ruleId = "s1"))
        compose.onNode(hasContentDescription(s(R.string.live_rec_seriesPlannedLabel)) and hasClickAction() and isSelected()).performClick()
        assertEquals(listOf("Planned(ruleId=s1)"), marks)
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutTheOfferThereIsNoButton() {
        show(programme(recordSeries = null))
        compose.waitForIdle()
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.SERIES_ACTION)).fetchSemanticsNodes().isEmpty())
    }
}

/**
 * The recordings of the rules on LS-08, LS-09 and LS-14 of the phone (`14` 3.8, 3.9, 3.14): a stack
 * «‹Testserie› · 2 Folgen» in the filter «Alle» instead of its rows, and its own list; «Herkunft»
 * «Serienaufnahme ‹…›» as the way to LS-11, the words of an ended rule without one; LS-14 the rules
 * of a profile only to read; «Behalte die letzten 10 Folgen» as the retention of a row.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRuleRecordingsTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val keepTen = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEEP_LAST, keepLast = 10)
    private val ep1 = testRecording("e1", start = RULE_NOW - 2 * 1440 * RULE_MIN, kind = LiveRecordingKind.RULE, title = "Testserie s1", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie s1").brief().copy(retention = keepTen)
    private val ep2 = testRecording("e2", start = RULE_NOW - 1440 * RULE_MIN, kind = LiveRecordingKind.RULE, title = "Testserie s1", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie s1").brief().copy(retention = keepTen)
    private val film = testRecording("f1", start = RULE_NOW - 3 * 1440 * RULE_MIN, title = "Testfilm").brief()

    private val recordings = object : LiveRecordingsEvents {
        override fun onTab(tab: LiveTab) = Unit
        override fun onOpen(row: LiveRecordingBrief) { events += "open:${row.id}" }
        override fun onPlay(row: LiveRecordingBrief) = Unit
        override fun onScheduled() = Unit
        override fun onNew() = Unit
        override fun onProfiles() = Unit
        override fun onFilter(filter: LiveRecordingFilter) = Unit
        override fun onSort(sort: LiveRecordingSort) = Unit
        override fun onChoose() = Unit
        override fun onToggle(id: String) = Unit
        override fun chosenQuestion(): LiveDeleteQuestion = deleteQuestion(emptyList())
        override fun onDelete(question: LiveDeleteQuestion) = Unit
        override fun onStop(row: LiveRecordingBrief) = Unit
        override fun onMore() = Unit
        override fun onMoreFailed() = Unit
        override fun onRetry() = Unit
        override fun onGuide() = Unit
    }

    private fun showStacks(filter: LiveRecordingFilter) {
        val ui = LiveRecordingsUi(
            filter = filter,
            counts = LiveRecordingPageCounts(all = 3, recording = 0, completed = 3, incomplete = 0, failed = 0),
            series = listOf(LiveRecordingSeries(ruleId = "s1", title = "Testserie s1", count = 2)),
        )
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { RULE_NOW }, zone = { RULE_ZONE })) {
                    LiveRecordingsScreen(ui, pagedOf(emptyList()), pagedOf(listOf(ep2, ep1, film)), pagedOf(emptyList()), null, recordings, guide = true, onSeries = { events += "series:${it.ruleId}" })
                }
            }
        }
    }

    private fun stacks() {
        showStacks(LiveRecordingFilter.All)
        compose.assertControlsThroughTheList()
        // The two episodes are one stack, the film stays a row.
        assertTrue(compose.onAllNodes(hasTestTag(LiveRecordingKeys.row("e1"))).fetchSemanticsNodes().isEmpty())
        compose.reach(hasTestTag(LiveRecordingKeys.row("f1"))).assertExists()
        compose.reach(hasContentDescription(stackText("Testserie s1", 2), substring = true)).assertExists()
        compose.reach(hasTestTag(LiveRuleKeys.stack("s1"))).performClick()
        assertEquals(listOf("series:s1"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun stacksPhone() = stacks()

    @Test @Config(qualifiers = TABLET)
    fun stacksTablet() = stacks()

    @Test @Config(qualifiers = PHONE)
    fun anotherFilterShowsTheRows() {
        showStacks(LiveRecordingFilter.Completed)
        compose.reach(hasTestTag(LiveRecordingKeys.row("e1"))).assertExists()
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.stack("s1"))).fetchSemanticsNodes().isEmpty())
    }

    private fun stackList() {
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { RULE_NOW }, zone = { RULE_ZONE })) {
                    LiveSeriesRecordingsScreen("Testserie s1", pagedOf(listOf(ep2, ep1)), null, object : LiveSeriesRecordingsEvents {
                        override fun onBack() { events += "back" }
                        override fun onOpen(row: LiveRecordingBrief) { events += "open:${row.id}" }
                        override fun onPlay(row: LiveRecordingBrief) { events += "play:${row.id}" }
                        override fun onMore() = Unit
                        override fun onRetry() = Unit
                    })
                }
            }
        }
        compose.assertControlsThroughTheList()
        // «Behalte die letzten 10 Folgen» once, above the rows (review N4).
        assertEquals(1, compose.onAllNodes(hasText(pluralOf(R.plurals.live_recordings_retention_keepLast, 10)), useUnmergedTree = true).fetchSemanticsNodes().size)
        compose.reach(hasTestTag(LiveRecordingKeys.play("e1"))).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_recordings_series_back)) and hasClickAction()).performClick()
        assertEquals(listOf("play:e1", "back"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun theListOfOneStackPhone() = stackList()

    @Test @Config(qualifiers = TABLET)
    fun theListOfOneStackTablet() = stackList()

    private fun detail(r: com.slouchcat.core.api.generated.models.LiveRecording) = LiveRecordingDetail(
        recording = r,
        gaps = LiveGapSummary.of(r.gaps, RULE_NOW),
        lost = emptyList(),
        switches = emptyList(),
        play = r.playOffer(),
        origin = LiveRecordingOrigin(r.kind, r.createdAt, r.ruleId, r.ruleKind, r.ruleName),
    )

    private fun showDetail(r: com.slouchcat.core.api.generated.models.LiveRecording, link: Boolean) {
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { RULE_NOW }, zone = { RULE_ZONE })) {
                    CompositionLocalProvider(LocalRuleOriginLink provides if (link) ({ kind -> events += "rule:$kind" }) else null) {
                        LiveRecordingScreen(Loadable.Ready(detail(r)), busy = false, server = null, events = object : LiveRecordingEvents {
                            override fun onBack() = Unit
                            override fun onPlay(from: String) = Unit
                            override fun onStop() = Unit
                            override fun onStopAndDelete() = Unit
                            override fun onDelete() = Unit
                            override fun onRetention(choice: LiveRetentionSuggestion) { events += "retention:${choice.value}" }
                            override fun onKeep(ui: com.slouchcat.core.browse.live.LiveRetentionUi) { events += "keep:${ui.keep}:${ui.days.value}" }
                            override fun onExtend() = Unit
                            override fun onRetry() = Unit
                        })
                    }
                }
            }
        }
    }

    @Test @Config(qualifiers = PHONE)
    fun theOriginLeadsToTheRule() {
        showDetail(testRecording("e1", start = RULE_NOW - 1440 * RULE_MIN, kind = LiveRecordingKind.RULE, title = "Testserie s1", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie s1"), link = true)
        compose.assertControlsThroughTheList()
        compose.reach(hasText(s(R.string.live_rules_origin_series, "Testserie s1")) and hasClickAction()).performClick()
        assertEquals(listOf("rule:${LiveRuleKind.SERIES}"), events)
    }

    private fun keepAlways() {
        val r = testRecording("e1", start = RULE_NOW - 1440 * RULE_MIN, kind = LiveRecordingKind.RULE, title = "Testserie s1", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie s1")
            .copy(retention = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEEP_LAST, keepLast = 10))
        showDetail(r, link = true)
        compose.reach(hasTestTag(LiveRecordingDetailKeys.RETENTION)).performClick()
        // LD-11 of a recording of a rule with N: the days first, then «Diese Folge immer behalten (zählt nicht zu den 10)»;
        // while it is on the days stay in view but rest, with the sentence why (review M6).
        val days = compose.onNode(hasTestTag(LiveRuleSheetKeys.retention(LiveRetentionSuggestion._30))).assertIsEnabled().fetchSemanticsNode().boundsInRoot
        val always = compose.onNode(hasTestTag(LiveRuleSheetKeys.KEEP_ALWAYS) and hasText(pluralOf(R.plurals.live_recordings_retention_keepAlways, 10)))
        assertTrue("days before the switch", days.top < always.fetchSemanticsNode().boundsInRoot.top)
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleSheetKeys.DAYS_RESTING)).fetchSemanticsNodes().isEmpty())
        always.performClick()
        compose.onNode(hasTestTag(LiveRuleSheetKeys.retention(LiveRetentionSuggestion._30))).assertIsNotEnabled()
        compose.onNode(hasTestTag(LiveRuleSheetKeys.DAYS_RESTING)).assertExists()
        compose.onNode(hasTestTag(LiveRuleSheetKeys.SUBMIT)).performClick()
        assertEquals(listOf("keep:true:0"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun keepOneEpisodeAlwaysPhone() = keepAlways()

    @Test @Config(qualifiers = TABLET)
    fun keepOneEpisodeAlwaysTablet() = keepAlways()

    @Test @Config(qualifiers = PHONE)
    fun aRecordingWithoutARuleKeepsTheSheetOfStage5() {
        showDetail(testRecording("f1", start = RULE_NOW - 1440 * RULE_MIN, title = "Testfilm"), link = true)
        compose.reach(hasTestTag(LiveRecordingDetailKeys.RETENTION)).performClick()
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleSheetKeys.KEEP_ALWAYS)).fetchSemanticsNodes().isEmpty())
        compose.onNode(hasTestTag(LiveRecordingSheetKeys.retention(LiveRetentionSuggestion._30))).performClick()
        compose.onNode(hasTestTag(LiveRecordingSheetKeys.SUBMIT)).performClick()
        assertEquals(listOf("retention:30"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun anEndedRuleIsOnlyWords() {
        showDetail(testRecording("e1", start = RULE_NOW - 1440 * RULE_MIN, kind = LiveRecordingKind.RULE, title = "Testserie s1", ruleKind = LiveRuleKind.SERIES), link = true)
        compose.reach(hasText(s(R.string.live_rules_origin_ended_series))).assertExists()
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_rules_origin_ended_series)) and hasClickAction()).fetchSemanticsNodes().isEmpty())
    }

    private fun profiles() {
        val rule = testRule("k1", name = "Testserie k1", actions = readOnlyRuleActions(), owner = LiveRuleOwnedByOtherProfile(profileId = 5, profileName = "Testkind"))
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { RULE_NOW }, zone = { RULE_ZONE })) {
                    LiveProfileRecordingsScreen(
                        state = Loadable.Ready(listOf(LiveProfileRecordings(profileId = 5, name = "Testkind", count = 0, bytes = 0, scheduled = 0, rules = 1))),
                        open = mapOf(5L to LiveProfileOpen(recordings = Loadable.Empty, scheduled = Loadable.Empty, rules = Loadable.Ready(listOf(rule)))),
                        usage = null,
                        canPlay = true,
                        server = null,
                        events = object : LiveProfileRecordingsEvents {
                            override fun onBack() = Unit
                            override fun onOpen(profileId: Long) = Unit
                            override fun onPlay(row: LiveRecordingBrief) = Unit
                            override fun onDelete(row: LiveRecordingBrief) = Unit
                            override fun onRetry() = Unit
                        },
                        rules = ProfileRules(mapOf("k1" to Loadable.Ready(LiveRuleDetail(rule)))) { events += "toggle:${it.id}" },
                    )
                }
            }
        }
        compose.assertControlsThroughTheList()
        compose.reach(hasText(s(R.string.live_rules_profileCaption, "Testkind"), ignoreCase = true)).assertExists()
        compose.reach(hasTestTag(LiveRuleKeys.rule("k1"))).assertExists()
        // Only to read: no «Ändern», no «Beenden», no «Gedächtnis leeren», nothing skipped shown.
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.edit("k1"))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.end("k1"))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.episodes("k1"))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_rules_skippedTitle))).fetchSemanticsNodes().isEmpty())
        compose.reach(hasTestTag(LiveRuleKeys.open("k1"))).performClick()
        assertEquals(listOf("toggle:k1"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun profilesPhone() = profiles()

    @Test @Config(qualifiers = TABLET)
    fun profilesTablet() = profiles()

    @Test @Config(qualifiers = PHONE)
    fun aGoneStackSaysSo() {
        compose.setContent {
            SlouchcatTheme {
                LiveSeriesRecordingsScreen("Testserie s1", Paged(Loadable.Failed(LoadError.NotFound), total = 0), null, object : LiveSeriesRecordingsEvents {
                    override fun onBack() { events += "back" }
                    override fun onOpen(row: LiveRecordingBrief) = Unit
                    override fun onPlay(row: LiveRecordingBrief) = Unit
                    override fun onMore() = Unit
                    override fun onRetry() = Unit
                })
            }
        }
        compose.onNode(hasText(s(R.string.live_rec_player_gone))).assertExists()
    }
}
