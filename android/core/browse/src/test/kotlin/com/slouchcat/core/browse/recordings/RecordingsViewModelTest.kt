package com.slouchcat.core.browse.recordings

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingMatchHit
import com.slouchcat.core.api.generated.models.LiveRecordingReason
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.api.generated.models.LiveRecordingWaitReason
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingRule
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.RecordingFilter
import com.slouchcat.core.strings.R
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
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.time.OffsetDateTime

/** The view models of the TV recordings (concept 32 package 7 step A) over a fake repository. */
@OptIn(ExperimentalCoroutinesApi::class)
class RecordingsViewModelTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    private fun fake() = FakeRecordings(
        views = mutableMapOf(
            LiveRecordingView.LiveRecordingViewLibrary to mutableListOf(liveRecording(1, channelName = "SRF 1"), liveRecording(2, channelName = "ZDF"), liveRecording(3, canEdit = false)),
            LiveRecordingView.LiveRecordingViewRunning to mutableListOf(liveRecording(4, LiveRecordingState.LiveRecordingStateRecording)),
            LiveRecordingView.LiveRecordingViewUpcoming to mutableListOf(),
        ),
        ruleList = mutableListOf(recordingRule("r1")),
    )

    private fun TestScope.area(repository: FakeRecordings): RecordingsViewModel {
        val s = session(backgroundScope)
        settle()
        val vm = RecordingsViewModel(s, repository)
        settle()
        return vm
    }

    @Test
    fun theAreaLoadsStorageViewsAndRulesWithTheirNumbers() = runTest(dispatcher) {
        val vm = area(fake())
        val state = vm.state.value
        assertTrue(state.available)
        assertEquals(listOf("rec-1", "rec-2", "rec-3"), state.library.loaded.map { it.id })
        assertEquals(3, state.count(RecordingsTab.Library))
        assertEquals(1, state.count(RecordingsTab.Running))
        assertEquals(Loadable.Empty, state.upcoming.items)
        assertEquals(0, state.count(RecordingsTab.Upcoming))
        assertEquals(1, state.count(RecordingsTab.Rules))
    }

    @Test
    fun withoutAFolderOrTheTvRightThereIsNothingOfTheRecordings() = runTest(dispatcher) {
        val unset = fake().apply { storageAnswer = ApiResult.Ok(recordingStorage(LiveRecordingFolderState.LiveRecordingFolderStateUnset)) }
        val vm = area(unset)
        assertEquals(Loadable.Empty, vm.state.value.storage)
        assertFalse(vm.state.value.available)
        assertEquals("no list is asked for without a folder", listOf("storage"), unset.calls)

        val noRight = fake().apply { storageAnswer = ApiResult.NotFound }
        val other = area(noRight)
        assertEquals(Loadable.Failed(LoadError.NotFound), other.state.value.storage)
        assertFalse(other.state.value.available)
    }

    @Test
    fun theLibraryPagesWithTheCursor() = runTest(dispatcher) {
        val repository = fake().apply { pageSize = 2 }
        val vm = area(repository)
        assertEquals(2, vm.state.value.library.loaded.size)
        assertTrue(vm.state.value.library.hasMore)
        vm.onMore(RecordingsTab.Library)
        settle()
        assertEquals(listOf("rec-1", "rec-2", "rec-3"), vm.state.value.library.loaded.map { it.id })
        assertFalse(vm.state.value.library.hasMore)
        assertTrue(repository.calls.contains("list library c=2 q=null m=null s=null"))
    }

    @Test
    fun filterAndSearchAskTheServerAgain() = runTest(dispatcher) {
        val repository = fake().apply { byFilter[RecordingFilter.Movies] = listOf(liveRecording(8)) }
        val vm = area(repository)
        vm.onFilter(RecordingFilter.Movies)
        settle()
        assertEquals(listOf("rec-8"), vm.state.value.library.loaded.map { it.id })
        assertTrue(repository.calls.contains("list library c=null q=null m=movie s=null"))
        vm.onFilter(RecordingFilter.All)
        // One character is no search (the server takes 2 to 100).
        vm.onText("Z")
        vm.onSubmit()
        settle()
        assertEquals(null, vm.state.value.query)
        vm.onText("ZD")
        vm.onSubmit()
        settle()
        assertEquals(listOf("rec-2"), vm.state.value.library.loaded.map { it.id })
        assertTrue(repository.calls.contains("list library c=null q=ZD m=null s=null"))
        // The other views never carry the search.
        assertFalse(repository.calls.any { it.startsWith("list running") && !it.contains("q=null") })
        vm.onClear()
        settle()
        assertEquals(3, vm.state.value.library.loaded.size)
    }

    @Test
    fun aChangeAsksTheServerAndReadsTheListsAgain() = runTest(dispatcher) {
        val repository = fake()
        val vm = area(repository)
        val messages = mutableListOf<RecordingsMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        vm.onDelete(vm.state.value.library.loaded.first())
        settle()
        assertEquals(listOf("rec-2", "rec-3"), vm.state.value.library.loaded.map { it.id })
        repository.failures["delete"] = ApiResult.NotAllowed("recording_not_yours")
        vm.onDelete(vm.state.value.library.loaded.last())
        settle()
        vm.onDeleteRule(recordingRule("r1"))
        settle()
        assertEquals(listOf(RecordingsMessage.Deleted, RecordingsMessage.Failed("recording_not_yours"), RecordingsMessage.RuleDeleted), messages)
        assertEquals(Loadable.Empty, vm.state.value.rules)
        assertEquals(R.string.errors_code_recording_not_yours, recordingErrorRes("recording_not_yours"))
    }

    @Test
    fun theDetailsFollowCanEditAndSayNotFound() = runTest(dispatcher) {
        val repository = fake().apply {
            singles["rec-1"] = liveRecording(1)
            singles["rec-3"] = liveRecording(3, canEdit = false)
            singles["rec-4"] = liveRecording(4, LiveRecordingState.LiveRecordingStateRecording)
        }
        val s = session(backgroundScope)
        settle()
        val own = RecordingViewModel(s, repository, "rec-1")
        val foreign = RecordingViewModel(s, repository, "rec-3")
        val running = RecordingViewModel(s, repository, "rec-4")
        val gone = RecordingViewModel(s, repository, "rec-9")
        settle()
        assertTrue(own.state.value.deletable)
        assertFalse(own.state.value.stoppable)
        assertTrue(own.state.value.playable)
        assertFalse("the server's canEdit decides", foreign.state.value.deletable)
        assertTrue(running.state.value.stoppable)
        assertFalse(running.state.value.deletable)
        assertEquals(Loadable.Failed(LoadError.NotFound), gone.state.value.recording)

        val messages = mutableListOf<RecordingMessage>()
        backgroundScope.launch { own.messages.toList(messages) }
        own.onDelete()
        settle()
        assertEquals(listOf(RecordingMessage.Deleted), messages)
        assertEquals("the deleted recording is not read again", 1, repository.calls.count { it == "recording rec-1" })
    }

    @Test
    fun theSeriesPutsItsRunningEpisodesBeforeTheEndedOnes() = runTest(dispatcher) {
        val key = "0123456789abcdef0123456789abcdef"
        val repository = FakeRecordings(
            views = mutableMapOf(
                LiveRecordingView.LiveRecordingViewLibrary to mutableListOf(liveRecording(1, seriesKey = key), liveRecording(2, seriesKey = "other")),
                LiveRecordingView.LiveRecordingViewRunning to mutableListOf(liveRecording(3, LiveRecordingState.LiveRecordingStateRecording, seriesKey = key), liveRecording(4, LiveRecordingState.LiveRecordingStateRecording)),
            ),
            ruleList = mutableListOf(recordingRule("r1", seriesKey = key)),
            pageSize = 1,
        )
        val s = session(backgroundScope)
        settle()
        val vm = RecordingSeriesViewModel(s, repository, key)
        settle()
        val state = vm.state.value
        assertEquals(listOf("rec-3", "rec-1"), state.shown.map { it.id })
        assertEquals("r1", state.rule?.id)
        assertFalse(state.missing)
        assertTrue("every page of running is read", repository.calls.contains("list running c=1 q=null m=null s=null"))

        val nothing = RecordingSeriesViewModel(s, FakeRecordings(), "ffffffffffffffffffffffffffffffff")
        settle()
        assertTrue(nothing.state.value.missing)
    }

    @Test
    fun aSeriesFromARunningProgrammeRecordsTheRunningEpisodeToo() = runTest(dispatcher) {
        val repository = FakeRecordings()
        val s = session(backgroundScope)
        settle()
        val vm = RecordingActionsViewModel(s, repository)
        val messages = mutableListOf<RecordingActionMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        val start = OffsetDateTime.parse("2026-12-21T20:00:00Z")
        val now = start.toInstant().plusSeconds(600)
        vm.onRecordSeries(7, start, start.plusHours(1), running = true) { now }
        settle()
        assertEquals(listOf("createRule 7", "create 7 instant=true"), repository.calls)
        // E-M11: the second call refused, the rule stands; a message of its own names why.
        repository.failures["create"] = ApiResult.Failed(409, "recording_quota_reached")
        vm.onRecordSeries(7, start, start.plusHours(1), running = true) { now }
        settle()
        vm.onRecordSeries(7, start.plusHours(2), start.plusHours(3), running = false) { now }
        settle()
        repository.failures.clear()
        repository.hidden = true
        vm.onRecord(7, start.plusHours(2), start.plusHours(3)) { now }
        settle()
        repository.failures["createRule"] = ApiResult.Failed(409, "programme_changed")
        vm.onRecordSeries(7, start, start.plusHours(1), running = true) { now }
        settle()
        assertEquals(
            listOf(
                RecordingActionMessage.SeriesRecorded(withRunning = true),
                RecordingActionMessage.SeriesWithoutRunning("recording_quota_reached"),
                RecordingActionMessage.SeriesRecorded(withRunning = false),
                RecordingActionMessage.Recorded(hidden = true, planned = true),
                RecordingActionMessage.Failed("programme_changed"),
            ),
            messages,
        )
        assertEquals("a refused rule orders nothing more", "createRule 7", repository.calls.last())
        assertFalse(vm.busy.value)
    }

    /**
     * What one order of a programme from 20:00 to 21:00 sends and says; the device's clock says
     * [clock] and once an order was sent [later]. [refusal]: the server's answer to the start.
     */
    private fun kotlinx.coroutines.test.TestScope.ordered(series: Boolean, clock: String, later: String = clock, running: Boolean = false, refusal: String? = null): Pair<List<String>, RecordingActionMessage> {
        val repository = FakeRecordings()
        val s = session(backgroundScope)
        settle()
        val vm = RecordingActionsViewModel(s, repository)
        val messages = mutableListOf<RecordingActionMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        if (refusal != null) repository.nextFailures["create"] = ApiResult.Failed(409, refusal)
        val start = OffsetDateTime.parse("2026-12-21T20:00:00Z")
        val now = { OffsetDateTime.parse("2026-12-21T${if (repository.calls.isEmpty()) clock else later}Z").toInstant() }
        if (series) vm.onRecordSeries(7, start, start.plusHours(1), running, now) else vm.onRecord(7, start, start.plusHours(1), now)
        settle()
        // Every order names the programme by its start, also from now.
        assertEquals(repository.asked.toString(), repository.asked.map { start }, repository.asked.map { it.programmeStart })
        return repository.calls.toList() to messages.single()
    }

    /** M-1 of the review of the TV's guide: the server says whether a programme has begun, never a clock that is ahead. */
    @Test
    fun aProgrammeStillToComeIsOrderedByItsStartAndFromNowOnlyWhereTheServerRefusesItAndItRuns() = runTest(dispatcher) {
        val byStart = "create 7 instant=false"
        val fromNow = "create 7 instant=true"
        val gone = "programme_changed"
        assertEquals("the clock is ahead", listOf(byStart) to RecordingActionMessage.Recorded(hidden = false, planned = true), ordered(series = false, clock = "20:00:00"))
        assertEquals("it runs", listOf(byStart, fromNow) to RecordingActionMessage.Recorded(hidden = false), ordered(series = false, clock = "20:00:00", refusal = gone))
        assertEquals("it began on the way", listOf(byStart, fromNow) to RecordingActionMessage.Recorded(hidden = false), ordered(series = false, clock = "19:59:59", later = "20:00:00", refusal = gone))
        assertEquals("it is over", listOf(byStart) to RecordingActionMessage.Over, ordered(series = false, clock = "20:59:59", later = "21:00:00", refusal = gone))
        assertEquals("it left the guide", listOf(byStart) to RecordingActionMessage.Failed(gone), ordered(series = false, clock = "19:59:59", refusal = gone))
        assertEquals("another refusal", listOf(byStart) to RecordingActionMessage.Failed("sandbox"), ordered(series = false, clock = "20:00:00", refusal = "sandbox"))
    }

    /** The programme that runs when the dialog opens, from now and by its start; the server refuses another: nothing more is ordered. */
    @Test
    fun aRunningProgrammeIsOrderedFromNowByItsStartAndNothingMoreWhenRefused() = runTest(dispatcher) {
        val repository = FakeRecordings()
        val s = session(backgroundScope)
        settle()
        val vm = RecordingActionsViewModel(s, repository)
        val messages = mutableListOf<RecordingActionMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        val start = OffsetDateTime.parse("2026-12-21T20:00:00Z")
        var now = start.toInstant().plusSeconds(600)
        vm.onRecordRunning(7, start, start.plusHours(1)) { now }
        settle()
        repository.nextFailures["create"] = ApiResult.Failed(409, "programme_changed")
        vm.onRecordRunning(7, start, start.plusHours(1)) { now }
        settle()
        repository.nextFailures["create"] = ApiResult.Failed(409, "programme_changed")
        vm.onRecordSeries(7, start, start.plusHours(1), running = true) { now }
        settle()
        now = start.toInstant().plusSeconds(3600)
        vm.onRecordRunning(7, start, start.plusHours(1)) { now }
        settle()
        assertEquals(listOf("create 7 instant=true", "create 7 instant=true", "createRule 7", "create 7 instant=true"), repository.calls)
        assertEquals(List(3) { start }, repository.asked.map { it.programmeStart })
        assertEquals(
            listOf(
                RecordingActionMessage.Recorded(hidden = false),
                RecordingActionMessage.Failed("programme_changed"),
                RecordingActionMessage.SeriesWithoutRunning("programme_changed"),
                RecordingActionMessage.Over,
            ),
            messages,
        )
    }

    @Test
    fun aSeriesOrdersItsEpisodeByTheStartAfterTheRule() = runTest(dispatcher) {
        val rule = "createRule 7"
        val byStart = "create 7 instant=false"
        val fromNow = "create 7 instant=true"
        val gone = "programme_changed"
        assertEquals("still to come", listOf(rule) to RecordingActionMessage.SeriesRecorded(withRunning = false), ordered(series = true, clock = "19:59:59"))
        assertEquals("the clock is ahead", listOf(rule, byStart) to RecordingActionMessage.SeriesRecorded(withRunning = false), ordered(series = true, clock = "20:00:00"))
        assertEquals("it runs", listOf(rule, byStart, fromNow) to RecordingActionMessage.SeriesRecorded(withRunning = true), ordered(series = true, clock = "20:00:00", refusal = gone))
        assertEquals("it began on the way", listOf(rule, byStart, fromNow) to RecordingActionMessage.SeriesRecorded(withRunning = true), ordered(series = true, clock = "19:59:59", later = "20:00:00", refusal = gone))
        assertEquals("it is over", listOf(rule, byStart) to RecordingActionMessage.SeriesWithoutRunning(null, over = true), ordered(series = true, clock = "20:59:59", later = "21:00:00", refusal = gone))
        assertEquals("another refusal", listOf(rule, byStart) to RecordingActionMessage.SeriesWithoutRunning("sandbox"), ordered(series = true, clock = "20:00:00", refusal = "sandbox"))
        // It ran already when the dialog opened: from now as before, unless it ended with the rule on its way.
        assertEquals("it ran", listOf(rule, fromNow) to RecordingActionMessage.SeriesRecorded(withRunning = true), ordered(series = true, clock = "20:30:00", running = true))
        assertEquals("it ran and is over", listOf(rule) to RecordingActionMessage.SeriesWithoutRunning(null, over = true), ordered(series = true, clock = "20:59:59", later = "21:00:00", running = true))
    }

    @Test
    fun theCorrectionSavesAHitOrKeepsTheProgrammeData() = runTest(dispatcher) {
        val repository = FakeRecordings().apply { hits = listOf(LiveRecordingMatchHit(LiveRecordingMatchHit.Media.LiveRecordingHitShow, 1399, "Show")) }
        val s = session(backgroundScope)
        settle()
        val vm = RecordingMatchViewModel(s, repository, "rec-1", initialQuery = "Show", season = 2, episode = 5)
        assertFalse(vm.state.value.canSave)
        vm.onYear(2011)
        vm.onSearch()
        settle()
        val hit = (vm.state.value.hits as Loadable.Ready).value.single()
        vm.onChoose(MatchChoice.Hit(hit))
        assertTrue(vm.state.value.canSave)
        val messages = mutableListOf<RecordingMatchMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        vm.onSave()
        settle()
        vm.onChoose(MatchChoice.Keep)
        vm.onSave()
        settle()
        assertEquals(listOf("searchMatch rec-1 Show 2011", "setMatch rec-1 show 1399 2 5", "clearMatch rec-1"), repository.calls)
        assertEquals(listOf(RecordingMatchMessage.Saved(true), RecordingMatchMessage.Saved(false)), messages)
        repository.hits = emptyList()
        vm.onSearch()
        settle()
        assertEquals(Loadable.Empty, vm.state.value.hits)
        assertEquals(MatchChoice.Keep, vm.state.value.choice)
    }

    @Test
    fun theWordsAreThoseOfTheWeb() {
        assertEquals(R.string.liveTv_recordings_state_recording, recordingStateRes(LiveRecordingState.LiveRecordingStateRecording))
        assertEquals(R.string.liveTv_recordings_reason_late_start, recordingReasonRes(LiveRecordingReason.LiveRecordingReasonLateStart))
        assertEquals(null, recordingReasonRes(null))
        assertEquals(R.string.liveTv_recordings_waitReason_quota, recordingWaitRes(LiveRecordingWaitReason.LiveRecordingWaitReasonQuota))
        assertEquals(R.string.liveTv_recordings_kind_instant, recordingKindRes(LiveRecordingKind.LiveRecordingKindInstant))
        assertEquals(R.string.errors_code_recording_quota_reached, recordingErrorRes("recording_quota_reached"))
        assertEquals(R.string.errors_code_unknown, recordingErrorRes("something_new"))
    }
}
