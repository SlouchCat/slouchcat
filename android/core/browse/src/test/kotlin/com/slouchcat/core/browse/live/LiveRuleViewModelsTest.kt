package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleOwnedByOtherProfile
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.testing.FakeLiveRecordings
import com.slouchcat.core.browse.testing.FakeLiveRules
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.fieldRefusal
import com.slouchcat.core.browse.testing.readOnlyRuleActions
import com.slouchcat.core.browse.testing.refusal
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.browse.testing.testRule
import com.slouchcat.core.browse.testing.testSkipped
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveRuleEnd
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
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
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZonedDateTime

/**
 * The series and recurring recordings of both apps (concept 28 stage 6, contract 1.53.0; `14`
 * LS-08, LS-09, LS-11, LS-14, LD-02, LD-03, LD-06): what each page reads and asks, what it offers
 * from `actions` (rule 12), the bodies of the dialogs, the refusals, and a server before 1.53.0 that
 * answers 404 to every rule (AK-L-292). Invented names only.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveRuleViewModelsTest {
    private val dispatcher = StandardTestDispatcher()
    private val zone = ZoneId.of("Europe/Zurich")

    /** 30 November 2026, 20:41 in Zurich. */
    private val now = ZonedDateTime.of(LocalDate.of(2026, 11, 30), LocalTime.of(20, 41), zone).toInstant().toEpochMilli()
    private val clock = LiveClock(now = { now }, zone = { zone })
    private val all = MutableStateFlow(LiveRecordingRights(tv = true, recordings = true, profileRecordings = true))

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private fun TestScope.ready() = session(backgroundScope).also { settle() }

    private fun <T> TestScope.collect(flow: Flow<T>): MutableList<T> = mutableListOf<T>().also { out -> backgroundScope.launch { flow.toList(out) } }

    /** A series «Testserie a» with 6 recordings, a recurring rule «Testzeit b», their appointments. */
    private fun rules(): Pair<FakeLiveRules, FakeLiveRecordings> {
        val recordings = FakeLiveRecordings(
            mutableListOf(
                testRecording("single", LiveRecordingState.SCHEDULED, start = now + HOUR),
                testRecording("ra", LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.RULE, start = now + DAY, ruleId = "a", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie a"),
                testRecording("ra-done", LiveRecordingState.COMPLETED, kind = LiveRecordingKind.RULE, start = now - DAY, ruleId = "a", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie a"),
            ),
            now = now,
        )
        val fake = FakeLiveRules(
            mutableListOf(
                testRule(
                    "a", recordings = 6, keepLast = 10, weekdays = listOf(7), windowFrom = "20:00", windowTo = "22:30",
                    upcoming = listOf(recordings.rows[1].brief()),
                    skipped = listOf(
                        testSkipped(testProgramme(1, now + 2 * DAY), LiveRuleSkipped.Reason.ALREADY_RECORDED),
                        testSkipped(testProgramme(1, now + 3 * DAY), LiveRuleSkipped.Reason.UNKNOWN_DEFAULT_OPEN_API),
                    ),
                ),
                testRule("b", kind = LiveRuleKind.RECURRING),
            ),
            recordings,
            now,
        )
        return fake to recordings
    }

    // ---- LS-11 «Serien», «Wiederkehrend» ------------------------------------------------------------

    @Test
    fun ls11ATabListsTheRulesOfItsKindAndOpensOneWithItsAppointmentsAndSkippedAirings() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val vm = LiveRulesViewModel(ready(), fake, recordings, LiveRuleKind.SERIES)
        settle()
        assertEquals(listOf("a"), vm.list.value.loaded.map { it.id })
        assertTrue(fake.calls.contains("list:series:"))
        // The list carries no appointments; opening reads the rule.
        assertNull(vm.list.value.loaded[0].upcoming)
        vm.onOpen(vm.list.value.loaded[0])
        settle()
        val detail = (vm.details.open.value["a"] as Loadable.Ready).value
        assertEquals(listOf("ra"), detail.upcoming.map { it.id })
        // A reason of a later server is left out, the known one stays.
        assertEquals(listOf(LiveRuleSkipped.Reason.ALREADY_RECORDED), detail.skipped.map { it.reason })
        vm.onOpen(vm.list.value.loaded[0])
        assertFalse("a" in vm.details.open.value)
    }

    @Test
    fun ls11OffersOnlyWhatTheActionsAllow() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        fake.rules.add(testRule("c", actions = readOnlyRuleActions()))
        val vm = LiveRulesViewModel(ready(), fake, recordings, LiveRuleKind.SERIES)
        settle()
        val c = fake.rules.first { it.id == "c" }
        vm.onEdit(c)
        vm.onEnd(c)
        vm.onClearEpisodes(c)
        assertNull(vm.series.ui.value)
        assertNull(vm.dialogs.question.value)
        vm.onEdit(fake.rules[0])
        assertEquals("a", vm.series.ui.value?.rule?.id)
        vm.onEdit(fake.rules[1])
        assertEquals("b", vm.recurring.ui.value?.rule?.id)
    }

    @Test
    fun ls11WithoutTheRightOrOnAServerBefore153IsEmptyAndHasNoTabs() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        fake.refuse = ApiResult.NotFound
        val vm = LiveRulesViewModel(ready(), fake, recordings, LiveRuleKind.RECURRING)
        settle()
        assertTrue(vm.list.value.items is Loadable.Failed)
        val scheduled = LiveScheduledViewModel(ready(), recordings, clock, fake)
        settle()
        assertNull(scheduled.ui.value.seriesCount)
        assertNull(scheduled.ui.value.recurringCount)
        // The tab «Termine» reads as in stage 5.
        assertEquals(2, scheduled.ui.value.total)
    }

    @Test
    fun ls11TermineCountsTheTabsAndLeavesOutAnAppointmentOfARule() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val vm = LiveScheduledViewModel(ready(), recordings, clock, fake)
        val said = collect(vm.ruleMessages)
        settle()
        assertEquals(1, vm.ui.value.seriesCount)
        assertEquals(1, vm.ui.value.recurringCount)
        val rows = (vm.ui.value.days as Loadable.Ready).value.flatMap { it.rows }
        val single = rows.first { it.id == "single" }
        val fromRule = rows.first { it.id == "ra" }
        // Only an appointment of a rule gets the question of the rules.
        vm.ruleDialogs!!.leaveOut(single)
        assertNull(vm.ruleDialogs!!.question.value)
        vm.ruleDialogs!!.leaveOut(fromRule)
        assertEquals(LiveRuleAsk.Appointment, vm.ruleDialogs!!.question.value?.ask)
        assertEquals("Testserie a", vm.ruleDialogs!!.question.value?.title)
        vm.ruleDialogs!!.confirm()
        settle()
        assertTrue(fake.calls.contains("skip:ra"))
        assertEquals(0, fake.count("end:"))
        assertEquals(listOf<LiveRuleMessage>(LiveRuleMessage.Skipped), said)
        val after = (vm.ui.value.days as Loadable.Ready).value.flatMap { it.rows }.map { it.id }
        assertEquals(listOf("single"), after)
    }

    @Test
    fun ls11TermineWithoutTheRulesRepositoryAsksNothingOfStage6() = runTest(dispatcher) {
        val (_, recordings) = rules()
        val vm = LiveScheduledViewModel(ready(), recordings, clock)
        settle()
        assertNull(vm.ruleDialogs)
        assertNull(vm.recurring)
        assertNull(vm.ui.value.seriesCount)
        // A row of a kind this app does not know is carried and has no word (AK-L-292).
        recordings.rows.add(testRecording("later", LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.UNKNOWN_DEFAULT_OPEN_API, start = now + 2 * HOUR))
        vm.retry()
        settle()
        val later = (vm.ui.value.days as Loadable.Ready).value.flatMap { it.rows }.first { it.id == "later" }
        assertNull(liveRowKindRes(later))
        assertFalse(later.fromRule)
    }

    // ---- LD-06 for the rules -------------------------------------------------------------------

    @Test
    fun ld06EndsARuleKeepingOrDeletingItsRecordings() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val vm = LiveRulesViewModel(ready(), fake, recordings, LiveRuleKind.SERIES)
        val said = collect(vm.messages)
        settle()
        val a = vm.list.value.loaded.first()
        vm.onEnd(a)
        val q = vm.dialogs.question.value!!
        assertTrue(q.ending)
        assertTrue(q.asksRecordings)
        vm.dialogs.setRecordings(LiveRuleEnd.Delete)
        vm.dialogs.confirm()
        settle()
        assertEquals(listOf("a" to LiveRuleEnd.Delete), fake.ends)
        assertEquals(listOf<LiveRuleMessage>(LiveRuleMessage.Ended(LiveRuleKind.SERIES, "Testserie a", 6)), said)
        assertTrue(recordings.rows.none { it.ruleId == "a" })
        assertTrue(vm.list.value.loaded.isEmpty())
    }

    @Test
    fun ld06ARuleWithoutRecordingsIsEndedWithoutTheQuestionAndKeeps() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val vm = LiveRulesViewModel(ready(), fake, recordings, LiveRuleKind.RECURRING)
        val said = collect(vm.messages)
        settle()
        vm.onEnd(vm.list.value.loaded.first())
        assertFalse(vm.dialogs.question.value!!.asksRecordings)
        vm.dialogs.setRecordings(LiveRuleEnd.Delete)
        vm.dialogs.confirm()
        settle()
        assertEquals(listOf("b" to LiveRuleEnd.Keep), fake.ends)
        assertEquals(listOf<LiveRuleMessage>(LiveRuleMessage.Ended(LiveRuleKind.RECURRING, "Testzeit b", 0)), said)
    }

    @Test
    fun ld06TheWholeRuleOfAnAppointmentIsReadBeforeItCanEnd() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val dialogs = LiveRuleDialogs(this, ready(), fake, {})
        dialogs.leaveOut(recordings.rows[1].brief())
        dialogs.setWhole(true)
        assertFalse(dialogs.question.value!!.canConfirm)
        settle()
        val q = dialogs.question.value!!
        assertEquals("a", q.rule?.id)
        assertTrue(q.canConfirm)
        dialogs.confirm()
        settle()
        assertEquals(listOf("a" to LiveRuleEnd.Keep), fake.ends)
        assertEquals(0, fake.count("skip:"))
    }

    @Test
    fun clearingTheEpisodesNeedsItsActionAndSaysSo() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val vm = LiveRulesViewModel(ready(), fake, recordings, LiveRuleKind.SERIES)
        val said = collect(vm.messages)
        settle()
        vm.onClearEpisodes(vm.list.value.loaded.first())
        assertEquals(LiveRuleAsk.Episodes, vm.dialogs.question.value?.ask)
        vm.dialogs.confirm()
        settle()
        assertTrue(fake.calls.contains("clearEpisodes:a"))
        assertEquals(listOf<LiveRuleMessage>(LiveRuleMessage.EpisodesCleared("Testserie a")), said)
    }

    // ---- LD-02 «Serienaufnahme» --------------------------------------------------------------------

    @Test
    fun ld02PlansFromTheProgrammeWithTheDefaultsAndThePreview() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val programme = testProgramme(1, now + DAY, title = "Testserie Neu")
        fake.titles[programme.ref] = "Testserie Neu"
        val said = mutableListOf<LiveRuleMessage>()
        val planner = LiveSeriesPlanner(this, ready(), fake, recordings, { said += it })
        planner.plan(programme, "Testsender 1")
        settle()
        val ui = planner.ui.value!!
        assertEquals(recordings.defaults, ui.defaults)
        assertEquals("Testserie Neu", ui.title)
        val (body, ruleId) = fake.previews.last()
        assertEquals(programme.ref, body.programmeRef)
        assertNull(ruleId)
        // «Standard» leaves pre- and post-roll to the server (Z-9); no filter, no N, no name (AK-L-178).
        assertNull(body.preMinutes)
        assertNull(body.weekdays)
        assertNull(body.windowFrom)
        assertNull(body.keepLast)
        assertNull(body.name)
        planner.setAllChannels(true)
        planner.setUncertain(true)
        planner.setKeep(5)
        planner.setWeekdays(setOf(6, 7, 9))
        planner.setWindow(LiveTimeWindow(LocalTime.of(23, 0), LocalTime.of(1, 0)))
        planner.setFirstRunOnly(true)
        planner.setRetention(LiveRetentionSuggestion._30)
        settle()
        val sent = fake.previews.last().first
        assertEquals(true, sent.allChannels)
        assertEquals(true, sent.matchOnscreen)
        assertEquals(true, sent.matchSubtitle)
        assertEquals(5, sent.keepLast)
        assertEquals(setOf(6, 7), sent.weekdays)
        assertEquals("23:00", sent.windowFrom)
        assertEquals("01:00", sent.windowTo)
        assertEquals(true, sent.firstRunOnly)
        assertEquals(30, sent.retentionDays?.value)
        planner.save()
        settle()
        assertNull(planner.ui.value)
        assertEquals(LiveRuleMessage.Saved(LiveRuleKind.SERIES, "Testserie Neu", existed = false), said.last())
        planner.plan(programme, "Testsender 1")
        planner.setAllChannels(true)
        planner.save()
        settle()
        assertEquals(LiveRuleMessage.Saved(LiveRuleKind.SERIES, "Testserie Neu", existed = true), said.last())
        assertEquals(1, fake.rules.count { it.name == "Testserie Neu" })
    }

    @Test
    fun ld02AWindowOfTwoEqualTimesIsNotAskedNorSaved() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val planner = LiveSeriesPlanner(this, ready(), fake, recordings, {})
        planner.plan(testProgramme(1, now + DAY), "Testsender 1")
        settle()
        val asked = fake.previews.size
        planner.setWindow(LiveTimeWindow(LocalTime.of(20, 0), LocalTime.of(20, 0)))
        settle()
        assertEquals(asked, fake.previews.size)
        assertFalse(planner.ui.value!!.windowValid)
        planner.save()
        settle()
        assertEquals(LiveRuleFailure.Invalid, planner.ui.value?.failure)
        assertEquals(0, fake.count("create:"))
    }

    @Test
    fun ld02ChangesASeriesWithItsTimeAndClearsWhatWasSwitchedOff() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val said = mutableListOf<LiveRuleMessage>()
        val planner = LiveSeriesPlanner(this, ready(), fake, recordings, { said += it })
        planner.change(fake.rules[0])
        settle()
        val ui = planner.ui.value!!
        assertEquals(10, ui.keepLast)
        assertEquals(LiveTimeWindow(LocalTime.of(20, 0), LocalTime.of(22, 30)), ui.window)
        assertEquals("a", fake.previews.last().second)
        planner.setWindow(null)
        planner.setKeep(null)
        planner.setWeekdays(emptySet())
        planner.save()
        settle()
        val (id, update) = fake.updates.single()
        assertEquals("a", id)
        assertEquals(1L, update.updatedAt)
        assertEquals("", update.windowFrom)
        assertEquals("", update.windowTo)
        assertEquals(0, update.keepLast)
        assertEquals(emptySet<Int>(), update.weekdays)
        assertNull(update.allChannels)
        assertEquals(2, update.preMinutes)
        assertEquals(LiveRuleMessage.Changed(LiveRuleKind.SERIES, "Testserie a"), said.single())
    }

    @Test
    fun ld02TheRefusalsOfTheServerStayInTheDialog() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        var reloaded = 0
        val planner = LiveSeriesPlanner(this, ready(), fake, recordings, {}) { reloaded++ }
        planner.change(fake.rules[0].copy(updatedAt = 0))
        planner.save()
        settle()
        assertEquals(LiveRuleFailure.Changed, planner.ui.value?.failure)
        assertEquals(1, reloaded)
        fake.refuseUpdate = refusal(409, "live_conflict", "rule_exists")
        planner.change(fake.rules[0])
        planner.save()
        settle()
        assertEquals(LiveRuleFailure.Exists, planner.ui.value?.failure)
        fake.refuseCreate = fieldRefusal("kind", "too_many_rules")
        planner.plan(testProgramme(1, now + DAY), "Testsender 1")
        planner.save()
        settle()
        assertEquals(LiveRuleFailure.TooManyRules, planner.ui.value?.failure)
        fake.refuseCreate = refusal(422, "live_programme_past")
        planner.save()
        settle()
        assertEquals(LiveRuleFailure.Past, planner.ui.value?.failure)
    }

    @Test
    fun ld02ASeriesOnEveryChannelCannotGoBackAndAReadOnlyRuleCannotChange() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val planner = LiveSeriesPlanner(this, ready(), fake, recordings, {})
        planner.change(testRule("x", allChannels = true))
        planner.setAllChannels(false)
        assertTrue(planner.ui.value!!.allChannels)
        assertFalse(planner.ui.value!!.oneChannelAllowed)
        planner.change(testRule("y", actions = readOnlyRuleActions(), owner = LiveRuleOwnedByOtherProfile(4, "Testprofil")))
        planner.setKeep(3)
        planner.save()
        settle()
        assertNull(planner.ui.value!!.keepLast)
        assertEquals(0, fake.count("update:"))
    }

    @Test
    fun ld02NamesWhatTheServerSaysOfEpisodesAndReruns() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        fake.episodesDetectable = false
        fake.firstRunDetectable = false
        fake.previewWarnings = listOf(
            LiveWarning(LiveWarningKind.OVERLAP, LiveWarning.Severity.INFO),
            LiveWarning(LiveWarningKind.UNKNOWN_DEFAULT_OPEN_API, LiveWarning.Severity.INFO),
        )
        fake.channels = listOf("Testsender 1", "Testsender 2")
        val planner = LiveSeriesPlanner(this, ready(), fake, recordings, {})
        planner.plan(testProgramme(1, now + DAY), "Testsender 1")
        planner.setFirstRunOnly(true)
        settle()
        val ui = planner.ui.value!!
        assertFalse(ui.episodesDetectable)
        assertTrue(ui.showUncertain)
        assertFalse(ui.firstRunDetectable)
        assertEquals(listOf("Testsender 1", "Testsender 2"), ui.channels)
        assertEquals(listOf(LiveWarningKind.OVERLAP), ui.warnings.map { it.kind })
        planner.change(fake.rules[0])
        planner.setKeep(2)
        settle()
        assertEquals(4, planner.ui.value!!.drops)
    }

    @Test
    fun ls06SeriesPlannedOpensTheRuleAndAGoneRuleSaysSo() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val said = mutableListOf<LiveRuleMessage>()
        val planner = LiveSeriesPlanner(this, ready(), fake, recordings, { said += it })
        planner.change("a")
        settle()
        assertEquals("a", planner.ui.value?.rule?.id)
        planner.close()
        planner.change("gone")
        settle()
        assertNull(planner.ui.value)
        assertEquals(LiveRuleMessage.Failed(LiveRuleFailure.NotFound), said.single())
    }

    // ---- LD-03 «wiederkehrend» -----------------------------------------------------------------

    @Test
    fun ld03TakesTheChoicesOfOnceAndSavesARecurringRule() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        val said = mutableListOf<LiveRuleMessage>()
        val start = ZonedDateTime.of(LocalDate.of(2026, 12, 1), LocalTime.of(23, 30), zone).toInstant().toEpochMilli()
        val once = LivePlanUi(LivePlanTarget.Manual(), pre = 2, post = 5, retention = LiveRetentionSuggestion._14, channelId = 7, start = start, end = start + 90 * MINUTE)
        val planner = LiveRecurringPlanner(this, ready(), fake, { said += it })
        planner.open(LiveRecurringPrefill.of(once, "Testsender 7", LiveRepeat.Weekly, zone))
        val ui = planner.ui.value!!
        assertEquals(LocalTime.of(23, 30), ui.start)
        assertEquals(90, ui.minutes)
        assertEquals(setOf(2), ui.days)
        assertEquals(LiveRecurringEnd(LocalTime.of(1, 0), nextDay = true), ui.end)
        // Without a name of the profile or of the app the channel names it.
        assertEquals("Testsender 7", ui.finalName)
        planner.setDefaultName("Testsender 7, Di 23:30")
        planner.setRepeat(LiveRepeat.Workdays)
        planner.setKeep(3)
        settle()
        val sent = fake.previews.last().first
        assertEquals(LiveRuleKind.RECURRING, sent.kind)
        assertEquals(setOf(1, 2, 3, 4, 5), sent.weekdays)
        assertEquals("23:30", sent.startLocal)
        assertEquals(90, sent.durationMinutes)
        assertEquals("Testsender 7, Di 23:30", sent.name)
        assertEquals(7L, sent.channelId)
        assertEquals(2, sent.preMinutes)
        assertEquals(14, sent.retentionDays?.value)
        assertEquals(3, sent.keepLast)
        assertEquals(false, sent.allChannels)
        assertEquals(false, sent.firstRunOnly)
        planner.save()
        settle()
        assertEquals(LiveRuleMessage.Saved(LiveRuleKind.RECURRING, "Testsender 7, Di 23:30", existed = false), said.single())
        assertNull(planner.ui.value)
    }

    @Test
    fun ld03IsNotCompleteWithoutDaysOrWithATooLongDuration() = runTest(dispatcher) {
        val (fake, _) = rules()
        val planner = LiveRecurringPlanner(this, ready(), fake, {})
        planner.open(LiveRecurringPrefill(channelId = 1, channelName = "Testsender 1", start = LocalTime.of(19, 30), minutes = 25, repeat = LiveRepeat.Weekly))
        assertFalse(planner.ui.value!!.complete)
        planner.setWeekdays(setOf(1))
        assertTrue(planner.ui.value!!.complete)
        planner.setMinutes(LIVE_RECURRING_MAX_MINUTES + 1)
        assertFalse(planner.ui.value!!.complete)
        planner.save()
        settle()
        assertEquals(LiveRuleFailure.Invalid, planner.ui.value?.failure)
        assertEquals(0, fake.count("create:"))
        assertEquals(0, fake.count("preview:"))
    }

    @Test
    fun ld03ChangesARecurringRule() = runTest(dispatcher) {
        val (fake, _) = rules()
        val said = mutableListOf<LiveRuleMessage>()
        val planner = LiveRecurringPlanner(this, ready(), fake, { said += it })
        planner.change(fake.rules[1])
        assertEquals(LiveRepeat.Workdays, planner.ui.value?.repeat)
        assertEquals(LocalTime.of(19, 30), planner.ui.value?.start)
        planner.setStart(LocalTime.of(20, 0))
        planner.setRepeat(LiveRepeat.Daily)
        planner.save()
        settle()
        val update = fake.updates.single().second
        assertEquals("20:00", update.startLocal)
        assertEquals((1..7).toSet(), update.weekdays)
        assertEquals("Testzeit b", update.name)
        assertEquals(0, update.keepLast)
        assertEquals(LiveRuleMessage.Changed(LiveRuleKind.RECURRING, "Testzeit b"), said.single())
    }

    // ---- LS-08 stacks, LS-09 origin, LS-14 rules read only ------------------------------------

    @Test
    fun aStackCarriesWhatItsCardShows() = runTest(dispatcher) {
        val (_, recordings) = rules()
        // Contract 1.53.0 (5b1eb5d7): size, the newest one, «Neu», «Unvollständig», «Behalte die letzten N», channel and picture.
        recordings.rows.add(
            testRecording("ra-gap", LiveRecordingState.INCOMPLETE, kind = LiveRecordingKind.RULE, start = now - 2 * DAY, ruleId = "a", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie a", channelId = 3)
                .copy(retention = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEEP_LAST, keepLast = 10)),
        )
        val vm = LiveRecordingsViewModel(ready(), recordings, all)
        settle()
        val stack = vm.ui.value.series.single()
        val rows = recordings.rows.filter { it.ruleId == "a" && it.state != LiveRecordingState.SCHEDULED }
        assertEquals(2, stack.count)
        assertEquals(rows.sumOf { it.bytes ?: 0L }, stack.bytes)
        assertEquals(now - DAY, stack.latestStart)
        assertEquals(1, stack.incompleteCount)
        assertEquals(2, stack.newCount)
        assertEquals(10, stack.keepLast)
        assertEquals(rows.maxBy { it.start }.channelName, stack.channelName)
    }

    @Test
    fun ls08ShowsTheStacksOfTheRulesAndAStackListsItsRecordings() = runTest(dispatcher) {
        val (_, recordings) = rules()
        recordings.rows.add(testRecording("plain", LiveRecordingState.COMPLETED, start = now - 2 * DAY))
        val vm = LiveRecordingsViewModel(ready(), recordings, all)
        settle()
        assertEquals(listOf("a"), vm.ui.value.series.map { it.ruleId })
        assertEquals("Testserie a", vm.ui.value.series.single().title)
        assertEquals(listOf("plain"), vm.ui.value.unstacked(vm.grid.value.loaded).map { it.id })
        val stack = LiveRecordingsViewModel(ready(), recordings, all, ruleId = "a")
        settle()
        assertEquals(listOf("ra-done"), stack.grid.value.loaded.map { it.id })
        assertTrue(recordings.calls.contains("list:Library:completed,incomplete,cancelled::rule=a"))
        assertTrue(stack.ui.value.series.isEmpty())
        assertEquals(listOf("ra-done"), stack.ui.value.unstacked(stack.grid.value.loaded).map { it.id })
    }

    @Test
    fun ls09NamesTheRuleARecordingComesFrom() = runTest(dispatcher) {
        val (_, recordings) = rules()
        val vm = LiveRecordingViewModel(ready(), recordings, "ra-done")
        settle()
        val origin = (vm.state.value as Loadable.Ready).value.origin
        assertEquals("a", origin.ruleId)
        assertEquals(LiveRuleKind.SERIES, origin.ruleTab)
        assertEquals(LiveRuleOriginWords(com.slouchcat.core.strings.R.string.live_rules_origin_series, "Testserie a"), origin.ruleOrigin())
        // An ended rule: no link, the words without the name.
        val ended = origin.copy(ruleId = null, ruleName = null)
        assertNull(ended.ruleTab)
        assertEquals(LiveRuleOriginWords(com.slouchcat.core.strings.R.string.live_rules_origin_ended_series, null), ended.ruleOrigin())
    }

    @Test
    fun ls14ReadsTheRulesOfAProfileOnlyWithTheOwnLiveTv() = runTest(dispatcher) {
        val (fake, recordings) = rules()
        recordings.profiles = listOf(LiveProfileRecordings(profileId = 4, name = "Testprofil", count = 0, bytes = 0, scheduled = 0, rules = 1))
        recordings.profileRows[4] = mutableListOf()
        fake.profileRules[4] = mutableListOf(testRule("p", actions = readOnlyRuleActions(), owner = LiveRuleOwnedByOtherProfile(4, "Testprofil")))
        val vm = LiveProfileRecordingsViewModel(ready(), recordings, all, fake)
        settle()
        // A profile with rules only is there (m-10).
        assertEquals(listOf(4L), (vm.state.value as Loadable.Ready).value.map { it.profileId })
        vm.onOpen(4)
        settle()
        assertEquals(listOf("p"), (vm.open.value[4]?.rules as Loadable.Ready).value.map { it.id })
        assertTrue(fake.calls.containsAll(listOf("list:series:4", "list:recurring:4")))

        val noTv = MutableStateFlow(LiveRecordingRights(tv = false, recordings = true, profileRecordings = true))
        fake.calls.clear()
        val other = LiveProfileRecordingsViewModel(ready(), recordings, noTv, fake)
        settle()
        other.onOpen(4)
        settle()
        assertNull(other.open.value[4]?.rules)
        assertEquals(0, fake.count("list:"))
    }

    // ---- LD-11 «Diese Folge immer behalten» ----------------------------------------------------

    @Test
    fun ld11KeepsAnEpisodeOfARuleWithNAndTheDaysRest() = runTest(dispatcher) {
        val recordings = FakeLiveRecordings(
            mutableListOf(
                testRecording(
                    "ep", LiveRecordingState.COMPLETED, kind = LiveRecordingKind.RULE, start = now - DAY, ruleId = "a", ruleKind = LiveRuleKind.SERIES,
                    ruleName = "Testserie a", retention = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEEP_LAST, keepLast = 10),
                ),
            ),
            now = now,
        )
        val vm = LiveRecordingViewModel(ready(), recordings, "ep")
        settle()
        val row = (vm.state.value as Loadable.Ready).value.recording.toBrief()
        vm.retention.open(row)
        var ui = vm.retention.ui.value!!
        assertTrue(ui.offersAlways)
        assertFalse(ui.always)
        assertEquals(10, ui.keepLast)
        vm.retention.setAlways(true)
        vm.retention.setDays(LiveRetentionSuggestion._7)
        ui = vm.retention.ui.value!!
        assertTrue(ui.daysLocked)
        assertEquals(LiveRetentionSuggestion._0, ui.days)
        vm.retention.save()
        settle()
        val sent = recordings.updates.last().second
        assertEquals(true, sent.keep)
        assertEquals(LiveRetentionSuggestion._0, sent.retentionDays)
        assertEquals(LiveRecordingRetention.Mode.KEPT, recordings.rows[0].retention.mode)
        // Opened again the switch is on; off again the N counts the episode.
        vm.retention.open((vm.state.value as Loadable.Ready).value.recording.toBrief())
        assertTrue(vm.retention.ui.value!!.always)
        vm.retention.setAlways(false)
        vm.retention.save()
        settle()
        assertEquals(false, recordings.updates.last().second.keep)
        assertEquals(LiveRecordingRetention.Mode.KEEP_LAST, recordings.rows[0].retention.mode)
    }

    @Test
    fun ld11OfOtherRecordingsSendsNoKeepUnlessAKeptOneGetsDays() = runTest(dispatcher) {
        val recordings = FakeLiveRecordings(
            mutableListOf(
                testRecording("plain", LiveRecordingState.COMPLETED, start = now - DAY),
                testRecording("kept", LiveRecordingState.COMPLETED, start = now - DAY, retention = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEPT)),
            ),
            now = now,
        )
        val writes = LiveRecordingWrites(this, ready(), recordings, {}) {}
        val dialog = LiveRetentionDialog(writes)
        dialog.open(recordings.rows[0].brief())
        dialog.setAlways(true)
        assertFalse(dialog.ui.value!!.offersAlways)
        assertFalse(dialog.ui.value!!.always)
        dialog.setDays(LiveRetentionSuggestion._30)
        assertNull(dialog.ui.value!!.keep)
        dialog.save()
        settle()
        assertNull(recordings.updates.last().second.keep)
        assertEquals(LiveRetentionSuggestion._30, recordings.updates.last().second.retentionDays)
        dialog.open(recordings.rows[1].brief())
        assertNull(dialog.ui.value!!.keep)
        dialog.setDays(LiveRetentionSuggestion._7)
        dialog.save()
        settle()
        assertEquals(false, recordings.updates.last().second.keep)
        assertEquals(LiveRecordingRetention.Mode.DAYS, recordings.rows[1].retention.mode)
    }

    private companion object {
        const val MINUTE = 60_000L
        const val HOUR = 60 * MINUTE
        const val DAY = 24 * HOUR
    }
}
