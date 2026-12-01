package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine
import com.slouchcat.core.api.generated.models.LiveRecordingAllOfOwnedByOtherProfile
import com.slouchcat.core.api.generated.models.LiveRecordingBriefProgress
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingWarnings
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.api.map
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.FakeLiveRecordings
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.refusal
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testDay
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveRepository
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
import okhttp3.HttpUrl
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
 * The recordings of both apps (concept 28 stage 5, `14` LS-08 to LS-12, LS-14, LD-01, LD-03, LD-04,
 * LD-06, LD-11, the ● of 4.10; contract 1.52.0): what each page reads and asks, what it offers from
 * `actions`, the dialogs, a replaced PIN (403 `profile_required`) and a server before 1.52.0 that is
 * asked nothing (AK-L-292). Invented titles only.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class LiveRecordingViewModelsTest {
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

    private fun library() = FakeLiveRecordings(
        mutableListOf(
            testRecording("run", LiveRecordingState.RECORDING, start = now - 20 * MINUTE),
            testRecording("done", LiveRecordingState.COMPLETED, start = now - 3 * DAY, bytes = 4_000_000_000),
            testRecording("gaps", LiveRecordingState.INCOMPLETE, start = now - 2 * DAY, bytes = 2_000_000_000),
            testRecording("fail", LiveRecordingState.FAILED, start = now - DAY, bytes = null, failReason = com.slouchcat.core.api.generated.models.LiveRecording.FailReason.QUOTA_FULL),
            testRecording("plan", LiveRecordingState.SCHEDULED, start = now + DAY),
        ),
        now = now,
    )

    // ---- LS-08 -----------------------------------------------------------------------------------

    @Test
    fun ls08ReadsRunningGridAndFailedApartWithTheNumbersAndTheStorage() = runTest(dispatcher) {
        val repo = library()
        val vm = LiveRecordingsViewModel(ready(), repo, all)
        settle()
        assertEquals(listOf("run"), vm.running.value.loaded.map { it.id })
        assertEquals(listOf("done", "gaps"), vm.grid.value.loaded.map { it.id })
        assertEquals(listOf("fail"), vm.failed.value.loaded.map { it.id })
        assertTrue(repo.calls.contains("list:Library:waiting,recording,recording_gap:"))
        assertTrue(repo.calls.contains("list:Library:completed,incomplete,cancelled:"))
        assertTrue(repo.calls.contains("list:Library:failed:"))
        assertEquals(1, vm.count(LiveRecordingFilter.Running))
        assertEquals(1, vm.count(LiveRecordingFilter.Failed))
        assertEquals(1, vm.ui.value.scheduled)
        assertEquals(repo.usage, vm.ui.value.usage)
    }

    @Test
    fun ls08AFilterAsksOnlyForItsStates() = runTest(dispatcher) {
        val repo = library()
        val vm = LiveRecordingsViewModel(ready(), repo, all)
        settle()
        repo.calls.clear()
        vm.onFilter(LiveRecordingFilter.Failed)
        settle()
        assertEquals(listOf("list:Library:failed:"), repo.calls.filter { it.startsWith("list") })
        assertEquals(Loadable.Empty, vm.grid.value.items)
        assertEquals(Loadable.Empty, vm.running.value.items)
        assertEquals(listOf("fail"), vm.failed.value.loaded.map { it.id })
    }

    @Test
    fun ls08ShowsTheWayToLs14OnlyForThePrimaryProfileAndOnlyWithSomething() = runTest(dispatcher) {
        val repo = library().apply {
            profiles = listOf(LiveProfileRecordings(2, "Mia", 3, 1_000), LiveProfileRecordings(3, "Luca", 0, 0, scheduled = 0), LiveProfileRecordings(4, "Noa", 0, 0, scheduled = 2))
        }
        val vm = LiveRecordingsViewModel(ready(), repo, all)
        settle()
        assertEquals(listOf("Mia", "Noa"), vm.ui.value.profiles.map { it.name })
        val other = LiveRecordingsViewModel(ready(), repo, MutableStateFlow(LiveRecordingRights(tv = true, recordings = true)))
        settle()
        assertTrue(other.ui.value.profiles.isEmpty())
    }

    @Test
    fun ls08DeletesTheChosenOnesAndNamesTheRunningOnesThatStay() = runTest(dispatcher) {
        val repo = library()
        val vm = LiveRecordingsViewModel(ready(), repo, all)
        val messages = collect(vm.messages)
        settle()
        vm.onChoose()
        vm.onToggle("done")
        vm.onToggle("gaps")
        vm.onToggle("run")
        val question = vm.chosenQuestion()
        assertEquals(6_000_000_000 + 1_000_000_000, question.bytes)
        assertFalse(question.running)
        vm.onDelete(question)
        settle()
        assertEquals(LiveRecordingMessage.DeletedMany(deleted = 2, running = 1), messages.last())
        assertFalse(vm.ui.value.choosing)
        assertEquals(emptyList<String>(), vm.grid.value.loaded.map { it.id })
        assertEquals(listOf("run"), vm.running.value.loaded.map { it.id })
    }

    @Test
    fun ls08WithoutTheRightIsNotThereAndAReplacedPinLeadsToThePicker() = runTest(dispatcher) {
        val repo = library().apply { refuse = ApiResult.NotFound }
        val vm = LiveRecordingsViewModel(ready(), repo, all)
        settle()
        assertEquals(Loadable.Failed(LoadError.NotFound), vm.grid.value.items)
        val pin = library().apply { refuse = ApiResult.NotAllowed("profile_required") }
        val second = LiveRecordingsViewModel(ready(), pin, all)
        val messages = collect(second.messages)
        settle()
        assertTrue(LiveRecordingMessage.ProfileRequired in messages)
    }

    // ---- LS-09 -----------------------------------------------------------------------------------

    @Test
    fun ls09CountsTheGapsWithoutASwitchOfTheSourceAndOffersTheOwnPlace() = runTest(dispatcher) {
        val repo = FakeLiveRecordings(
            mutableListOf(
                testRecording(
                    "gaps",
                    LiveRecordingState.INCOMPLETE,
                    start = now - 2 * HOUR,
                    gaps = listOf(
                        LiveRecordingGap(from = now - 100 * MINUTE, reason = LiveRecordingGap.Reason.SOURCE_UNREACHABLE, to = now - 97 * MINUTE),
                        LiveRecordingGap(from = now - 90 * MINUTE, reason = LiveRecordingGap.Reason.SOURCE_SWITCHED, to = now - 90 * MINUTE + 2_000),
                        LiveRecordingGap(from = now - 80 * MINUTE, reason = LiveRecordingGap.Reason.SOURCE_UNREACHABLE, to = now - 77 * MINUTE),
                    ),
                    progress = LiveRecordingBriefProgress(positionMs = 35 * MINUTE + 12_000, watched = false),
                ),
            ),
            now = now,
        )
        val vm = LiveRecordingViewModel(ready(), repo, "gaps") { now }
        settle()
        val detail = (vm.state.value as Loadable.Ready).value
        assertEquals(LiveGapSummary(count = 2, totalMs = 6 * MINUTE, open = false), detail.gaps)
        assertEquals(listOf(now - 90 * MINUTE), detail.switches)
        assertEquals(LiveRecordingPlay.Resume(35 * MINUTE + 12_000), detail.play)
    }

    @Test
    fun ls09OffersNoPlaceOnAnotherProfilesRecordingAndNothingWithoutPlay() = runTest(dispatcher) {
        val repo = FakeLiveRecordings(
            mutableListOf(
                testRecording("mia", progress = LiveRecordingBriefProgress(positionMs = 60_000, watched = false), owner = LiveRecordingAllOfOwnedByOtherProfile(2, "Mia")),
                testRecording("fail", LiveRecordingState.FAILED, actions = com.slouchcat.core.browse.testing.doneActions().copy(play = false)),
            ),
        )
        val mia = LiveRecordingViewModel(ready(), repo, "mia") { now }
        val fail = LiveRecordingViewModel(ready(), repo, "fail") { now }
        settle()
        assertEquals(LiveRecordingPlay.Start, (mia.state.value as Loadable.Ready).value.play)
        assertNull((fail.state.value as Loadable.Ready).value.play)
    }

    @Test
    fun ls09ARunningOneIsStoppedBeforeItIsDeletedAndThePageCloses() = runTest(dispatcher) {
        val repo = library()
        val vm = LiveRecordingViewModel(ready(), repo, "run") { now }
        val messages = collect(vm.messages)
        settle()
        assertTrue(vm.question()!!.running)
        // Deleting it alone is refused: it runs.
        vm.onDelete()
        settle()
        assertEquals(LiveRecordingMessage.Failed(LiveRecordingFailure.Running), messages.last())
        assertFalse(vm.gone.value)
        vm.onStopAndDelete()
        settle()
        assertEquals(listOf("stop:run", "delete:run"), repo.calls.filter { it.startsWith("stop") || it == "delete:run" }.takeLast(2))
        assertTrue(vm.gone.value)
        assertEquals(LiveRecordingMessage.Deleted, messages.last())
    }

    @Test
    fun ls09ChangesTheRetentionWithTheRevItSaw() = runTest(dispatcher) {
        val repo = library()
        val vm = LiveRecordingViewModel(ready(), repo, "done") { now }
        settle()
        vm.onRetention(LiveRetentionSuggestion._30)
        settle()
        val (id, update) = repo.updates.single()
        assertEquals("done", id)
        assertEquals(1, update.rev)
        assertEquals(LiveRetentionSuggestion._30, update.retentionDays)
        assertEquals(LiveRetentionSuggestion._30, (vm.state.value as Loadable.Ready).value.recording.retention.choice())
    }

    // ---- LS-11, LS-12 ------------------------------------------------------------------------------

    @Test
    fun ls11GroupsTheAppointmentsByDayAndCancelsOne() = runTest(dispatcher) {
        val midnight = LocalDate.of(2026, 12, 1).atStartOfDay(zone).toInstant().toEpochMilli()
        val repo = FakeLiveRecordings(
            mutableListOf(
                testRecording("a", LiveRecordingState.SCHEDULED, start = now + 30 * MINUTE),
                testRecording("b", LiveRecordingState.SCHEDULED, start = midnight + 30 * MINUTE),
                testRecording("c", LiveRecordingState.SCHEDULED, start = midnight + 20 * HOUR),
            ),
            now = now,
        ).apply { warnings = mutableListOf(LiveRecordingWarnings(testRecording("c", LiveRecordingState.SCHEDULED).brief(), listOf(LiveWarning(LiveWarningKind.OVERLAP, LiveWarning.Severity.INFO)))) }
        val vm = LiveScheduledViewModel(ready(), repo, clock)
        val messages = collect(vm.messages)
        settle()
        val days = (vm.ui.value.days as Loadable.Ready).value
        assertEquals(listOf(LocalDate.of(2026, 11, 30), LocalDate.of(2026, 12, 1)), days.map { it.day })
        assertEquals(listOf(listOf("a"), listOf("b", "c")), days.map { d -> d.rows.map { it.id } })
        assertEquals(1, vm.ui.value.warned)
        vm.onCancel(days[0].rows[0])
        settle()
        assertEquals(LiveRecordingMessage.Cancelled, messages.last())
        assertEquals(listOf("b", "c"), (vm.ui.value.days as Loadable.Ready).value.flatMap { d -> d.rows.map { it.id } })
    }

    @Test
    fun ls12HidesANoteAndChoosesACandidate() = runTest(dispatcher) {
        val row = testRecording("p", LiveRecordingState.SCHEDULED, start = now + DAY)
        val repo = FakeLiveRecordings(mutableListOf(row), now = now).apply {
            warnings = mutableListOf(LiveRecordingWarnings(row.brief(), listOf(LiveWarning(LiveWarningKind.TIME_CHANGED, LiveWarning.Severity.INFO))))
        }
        val vm = LiveRecordingWarningsViewModel(ready(), repo)
        val messages = collect(vm.messages)
        settle()
        val card = (vm.state.value as Loadable.Ready).value.single()
        vm.onAcknowledge(card.recording, listOf(LiveWarningKind.TIME_CHANGED))
        settle()
        assertEquals(listOf(LiveWarningKind.TIME_CHANGED), repo.updates.single().second.acknowledge)
        assertEquals(1, repo.updates.single().second.rev)
        assertEquals(LiveRecordingMessage.Resolved, messages.last())
        assertEquals(Loadable.Empty, vm.state.value)
        vm.onChoose(card.recording.copy(rev = 2), "1-123-abcdef01")
        settle()
        assertEquals("1-123-abcdef01", repo.updates.last().second.chooseCandidate)
    }

    // ---- LS-14 ---------------------------------------------------------------------------------------

    @Test
    fun ls14OpensAProfileWithItsAppointmentsOnlyToReadAndWithoutLiveTvOnlyItsList() = runTest(dispatcher) {
        val repo = FakeLiveRecordings(now = now).apply {
            profiles = listOf(LiveProfileRecordings(2, "Mia", 1, 1_000_000_000, scheduled = 1), LiveProfileRecordings(3, "Luca", 0, 0, scheduled = 0))
            profileRows = mutableMapOf(2L to mutableListOf(testRecording("m1", owner = LiveRecordingAllOfOwnedByOtherProfile(2, "Mia")), testRecording("m2", LiveRecordingState.SCHEDULED, start = now + DAY)))
        }
        val vm = LiveProfileRecordingsViewModel(ready(), repo, all)
        settle()
        assertEquals(listOf("Mia"), (vm.state.value as Loadable.Ready).value.map { it.name })
        assertTrue(vm.canPlay)
        vm.onOpen(2)
        settle()
        val open = vm.open.value.getValue(2)
        assertEquals(listOf("m1"), (open.recordings as Loadable.Ready).value.map { it.id })
        assertEquals(listOf("m2"), (open.scheduled as Loadable.Ready).value.map { it.id })

        // A-12: without the own «Live-TV» list, usage and delete, no appointments, no playing.
        val a12 = MutableStateFlow(LiveRecordingRights(tv = false, recordings = false, profileRecordings = true))
        repo.calls.clear()
        val bare = LiveProfileRecordingsViewModel(ready(), repo, a12)
        settle()
        bare.onOpen(2)
        settle()
        assertFalse(bare.canPlay)
        assertNull(bare.open.value.getValue(2).scheduled)
        assertFalse(repo.calls.any { it.startsWith("list:Upcoming") })
        bare.onDelete((bare.open.value.getValue(2).recordings as Loadable.Ready).value.single())
        settle()
        assertTrue("delete:m1" in repo.calls)
    }

    // ---- LD-01, LD-03 ------------------------------------------------------------------------------

    @Test
    fun ld01KeepsStandardAbsentPrefillsTheSuggestionAndSavesIt() = runTest(dispatcher) {
        val repo = FakeLiveRecordings(now = now).apply { defaults = defaults.copy(retentionDays = LiveRetentionSuggestion._30) }
        val messages = mutableListOf<LiveRecordingMessage>()
        val planner = LiveRecordingPlanner(this, ready(), repo, { messages += it })
        val programme = testDay(1, now + HOUR, 1).single()
        planner.plan(programme, "Testsender 1")
        settle()
        assertNull(repo.previews.last().preMinutes)
        assertNull(repo.previews.last().postMinutes)
        assertEquals(LiveRetentionSuggestion._30, planner.ui.value!!.shownRetention)
        planner.setPre(5)
        settle()
        assertEquals(5, repo.previews.last().preMinutes)
        planner.save()
        settle()
        val create = repo.creates.single()
        assertEquals(LiveRecordingKind.SINGLE, create.kind)
        assertEquals(programme.ref, create.programmeRef)
        assertEquals(5, create.preMinutes)
        assertNull(create.postMinutes)
        assertEquals(LiveRecordingCreate.RetentionDays._30, create.retentionDays)
        assertNull(planner.ui.value)
        assertTrue(messages.last() is LiveRecordingMessage.Planned)
    }

    @Test
    fun ld01UntilDeletedIsAbsentAndAChangedRowIsNamed() = runTest(dispatcher) {
        val repo = FakeLiveRecordings(now = now)
        val messages = mutableListOf<LiveRecordingMessage>()
        val planner = LiveRecordingPlanner(this, ready(), repo, { messages += it })
        planner.plan(testDay(1, now + HOUR, 1).single(), "Testsender 1")
        settle()
        planner.save()
        settle()
        assertNull(repo.creates.single().retentionDays)

        // Change: the rev the page saw; another one is 409 changed.
        val row = repo.rows.single()
        planner.change(row.brief().copy(rev = 7))
        planner.setPost(15)
        planner.save()
        settle()
        assertEquals(LiveRecordingFailure.Changed, planner.ui.value!!.failure)
        assertEquals(7, repo.updates.single().second.rev)
        assertEquals(15, repo.updates.single().second.postMinutes)
    }

    @Test
    fun ld03IsCompleteOnlyWithChannelAndTimesAndHasNoPaddingByDefault() = runTest(dispatcher) {
        val repo = FakeLiveRecordings(now = now)
        val planner = LiveRecordingPlanner(this, ready(), repo, {})
        planner.manual(channelId = 3)
        settle()
        assertFalse(planner.ui.value!!.complete)
        assertTrue(repo.previews.isEmpty())
        planner.save()
        settle()
        assertTrue(repo.creates.isEmpty())
        // 23:30 to 00:15: the end is on the next day.
        val times = LiveManualTimes.of(LocalDate.of(2026, 11, 30), LocalTime.of(23, 30), LocalTime.of(0, 15), zone)
        assertTrue(times.nextDay)
        assertEquals(45 * MINUTE, times.end - times.start)
        planner.setManual(3, times.start, times.end, "Testsender 3, Mo 30.11., 23:30")
        settle()
        planner.save()
        settle()
        val create = repo.creates.single()
        assertEquals(LiveRecordingKind.MANUAL, create.kind)
        assertEquals(0, create.preMinutes)
        assertEquals(0, create.postMinutes)
        assertEquals(times.start, create.start)
        assertEquals("Testsender 3, Mo 30.11., 23:30", create.name)
    }

    @Test
    fun theRefusalsOfTheServerAreNamed() {
        assertEquals(LiveRecordingFailure.Past, LiveRecordingFailure.of(ApiResult.Failed(422, "live_programme_past")))
        assertEquals(LiveRecordingFailure.QuotaFull, LiveRecordingFailure.of(ApiResult.Failed(507, "live_quota_full")))
        assertEquals(LiveRecordingFailure.Storage, LiveRecordingFailure.of(ApiResult.Failed(503, "live_storage_unavailable")))
        assertEquals(LiveRecordingFailure.Running, LiveRecordingFailure.of(refusal(409, "live_conflict", "running")))
        assertEquals(LiveRecordingFailure.Changed, LiveRecordingFailure.of(refusal(409, "live_conflict", "changed")))
        assertEquals(LiveRecordingFailure.ProfileRequired, LiveRecordingFailure.of(ApiResult.NotAllowed("profile_required")))
    }

    // ---- LD-04 and the ● ----------------------------------------------------------------------------

    @Test
    fun ld04OffersTheEndOfTheProgrammeAndStartsAtTheLivePoint() = runTest(dispatcher) {
        val repo = FakeLiveRecordings(now = now)
        val messages = mutableListOf<LiveRecordingMessage>()
        val started = mutableListOf<String>()
        val recorder = LiveInstantRecorder(backgroundScope, ready(), repo, { now }, { messages += it }) { started += it.id }
        val programme = testDay(1, now - 26 * MINUTE, 1).single().copy(stop = now + 64 * MINUTE)
        recorder.open(testChannel(1), programme, shifted = true)
        settle()
        val ui = recorder.ui.value!!
        assertEquals(LiveInstantUntil.ProgrammeEnd, ui.until)
        assertTrue(ui.shifted)
        assertEquals(listOf(LiveRecordingCreate.Until.PROGRAMME_END, LiveRecordingCreate.Until.UNTIL_STOPPED), repo.previews.map { it.until })
        assertEquals(4, ui.maxHours(now))
        recorder.record()
        settle()
        val create = repo.creates.single()
        assertEquals(LiveRecordingKind.INSTANT, create.kind)
        assertEquals(1L, create.channelId)
        assertEquals(LiveRecordingCreate.Until.PROGRAMME_END, create.until)
        assertNull(create.preMinutes)
        val row = repo.rows.single()
        assertEquals(LiveRecordingMessage.Started(row.end!! + row.postMinutes!! * MINUTE), messages.single())
        assertEquals(listOf(row.id), started)
    }

    @Test
    fun ld04WithoutProgrammeDataOnlyUntilStoppedAndAFullQuotaShowsTheNotice() = runTest(dispatcher) {
        val repo = FakeLiveRecordings(now = now).apply { previewWarnings = listOf(LiveWarning(LiveWarningKind.QUOTA, LiveWarning.Severity.DANGER)) }
        val recorder = LiveInstantRecorder(backgroundScope, ready(), repo, { now }, {})
        recorder.open(testChannel(5), null, shifted = false)
        settle()
        val ui = recorder.ui.value!!
        assertEquals(LiveInstantUntil.UntilStopped, ui.until)
        assertFalse(ui.canProgrammeEnd)
        recorder.setUntil(LiveInstantUntil.ProgrammeEnd)
        assertEquals(LiveInstantUntil.UntilStopped, recorder.ui.value!!.until)
        assertTrue(ui.quotaFull)
        assertEquals(repo.usage, recorder.ui.value!!.usage)
        recorder.record()
        settle()
        assertTrue(repo.creates.isEmpty())

        // Full only when the server refuses the start (507).
        val late = FakeLiveRecordings(now = now).apply { refuseCreate = ApiResult.Failed(507, "live_quota_full") }
        val second = LiveInstantRecorder(backgroundScope, ready(), late, { now }, {})
        second.open(testChannel(5), null, shifted = false)
        settle()
        second.record()
        settle()
        assertTrue(second.ui.value!!.quotaFull)
        assertEquals(LiveRecordingFailure.QuotaFull, second.ui.value!!.failure)
    }

    /** A live repository whose programme of [ref] names the own recording [mine]. */
    private class WithMine(private val base: FakeLive, private val mine: LiveProgrammeAllOfMine?, private val record: Boolean) : LiveRepository by base {
        override suspend fun programme(server: HttpUrl, ref: String): ApiResult<LiveProgramme> =
            base.programme(server, ref).map { it.copy(mine = mine, actions = it.actions.copy(record = record)) }
    }

    private fun guide(): FakeLive = FakeLive().apply {
        guideKnown = true
        this.now = this@LiveRecordingViewModelsTest.now
        programmes = mutableMapOf(1L to testDay(1, now - 11 * MINUTE, 4))
    }

    @Test
    fun theRecordButtonFollowsWhatWritesThePlannedOneAndTheSession() = runTest(dispatcher) {
        val live = guide()
        val ref = live.programmes.getValue(1).first().ref
        val repo = FakeLiveRecordings(mutableListOf(testRecording("run", LiveRecordingState.RECORDING, channelId = 2)), now = now)
        val model = LiveRecordButtonModel(backgroundScope, ready(), repo, WithMine(live, null, true), all) {}
        model.show(1, ref, sessionRecord = true)
        settle()
        assertEquals(LiveRecordButton.Record, model.button.value)
        model.show(2, null, sessionRecord = false)
        settle()
        assertEquals("run", (model.button.value as LiveRecordButton.Recording).recording.id)
        model.show(1, ref, sessionRecord = false)
        settle()
        assertEquals(LiveRecordButton.Hidden, model.button.value)

        repo.rows += testRecording("plan", LiveRecordingState.SCHEDULED, channelId = 1, start = now + HOUR)
        val planned = LiveRecordButtonModel(backgroundScope, ready(), repo, WithMine(live, LiveProgrammeAllOfMine(recordingId = "plan", recordingState = LiveRecordingState.SCHEDULED), true), all) {}
        planned.show(1, ref, sessionRecord = true)
        settle()
        assertEquals("plan", (planned.button.value as LiveRecordButton.Planned).recording.id)
        // Stopping a running one from its menu reads the ● again.
        model.show(2, null, sessionRecord = false)
        settle()
        model.writes.stop("run")
        settle()
        assertEquals(LiveRecordButton.Hidden, model.button.value)
    }

    @Test
    fun aServerBefore152IsAskedNothingAndShowsNoButton() = runTest(dispatcher) {
        val repo = FakeLiveRecordings(now = now)
        val access = LiveRecordingAccess(ready(), backgroundScope) { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = true))) }
        settle()
        assertEquals(LiveRecordingRights(tv = true), access.rights.value)
        val model = LiveRecordButtonModel(backgroundScope, ready(), repo, guide(), access.rights) {}
        model.show(1, "1-0-00000000", sessionRecord = null)
        settle()
        assertEquals(LiveRecordButton.Hidden, model.button.value)
        assertTrue(repo.calls.isEmpty())

        val stage5 = LiveRecordingAccess(ready(), backgroundScope) { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = true, recordings = true, profileRecordings = false))) }
        settle()
        assertEquals(LiveRecordingRights(tv = true, recordings = true), stage5.rights.value)
    }

    @Test
    fun theMarkOfAProgrammeNamesTheOwnRecording() {
        val base = LiveProgramme(
            ref = "1-0-00000000", title = "Testsendung Alpha", start = 0, channel = testChannel(1), state = LiveProgramme.State.UPCOMING,
            actions = com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions(watch = false, remind = true, record = true),
        )
        assertEquals(LiveRecordMark.Record, base.recordMark())
        assertEquals(LiveRecordMark.None, base.copy(actions = base.actions.copy(record = null)).recordMark())
        assertEquals(LiveRecordMark.Planned("x"), base.copy(mine = LiveProgrammeAllOfMine(recordingId = "x", recordingState = LiveRecordingState.SCHEDULED)).recordMark())
        assertEquals(LiveRecordMark.Recording("x"), base.copy(mine = LiveProgrammeAllOfMine(recordingId = "x", recordingState = LiveRecordingState.RECORDING_GAP)).recordMark())
        assertEquals(LiveRecordMark.Recorded("x"), base.copy(mine = LiveProgrammeAllOfMine(recordingId = "x", recordingState = LiveRecordingState.COMPLETED)).recordMark())
    }

    @Test
    fun theStorageIsNearlyFullFrom90PercentAndOverTheQuotaWhenARecordingGrewPastIt() {
        val usage = FakeLiveRecordings().usage
        assertEquals(LiveUsageLevel.Normal, usage.level)
        assertEquals(LiveUsageLevel.Nearly, usage.copy(ownBytes = 15_000_000_000, otherProfilesBytes = 3_000_000_000).level)
        assertEquals(LiveUsageLevel.Over, usage.copy(ownBytes = 19_000_000_000, otherProfilesBytes = 2_000_000_000).level)
    }

    @Test
    fun theProgrammeDetailsPlanAndReadTheirMineAgain() = runTest(dispatcher) {
        val live = guide()
        val programme = live.programmes.getValue(1)[2]
        val repo = FakeLiveRecordings(now = now)
        val vm = LiveProgrammeViewModel(ready(), live, programme.ref, repo)
        val messages = collect(vm.recordMessages)
        settle()
        vm.planner!!.plan(programme, "Testsender 1")
        settle()
        vm.planner!!.save()
        settle()
        assertTrue(messages.single() is LiveRecordingMessage.Planned)
        assertEquals(1, repo.creates.size)
        // Without a repository of recordings the page offers none.
        assertNull(LiveProgrammeViewModel(ready(), live, programme.ref).planner)
    }

    private companion object {
        const val MINUTE = 60_000L
        const val HOUR = 60 * MINUTE
        const val DAY = 24 * HOUR
    }
}
