package com.slouchcat.core.browse.recordings

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingMatchHit
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** The findings of the code review of package 7 step B in the shared view models (W-2, W-3, H-d). */
@OptIn(ExperimentalCoroutinesApi::class)
class RecordingsCorrectionRoundTest {
    private val dispatcher = StandardTestDispatcher()

    @Before
    fun main() = Dispatchers.setMain(dispatcher)

    @After
    fun reset() = Dispatchers.resetMain()

    /** A 422 of the contract with one field error, as the server sends it. */
    private fun fieldError(field: String, code: String) = ApiResult.Failed(422, "validation_failed").apply {
        problem = buildJsonObject {
            put("code", "validation_failed")
            put("errors", buildJsonArray { add(buildJsonObject { put("field", field); put("code", code) }) })
        }
    }

    /** W-2: a passing failure of a new reading keeps the last reading; only 404 says «gone». */
    @Test
    fun aFailedNewReadingKeepsTheShownRecording() = runTest(dispatcher) {
        val running = liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)
        val repository = FakeRecordings().apply { singles["rec-1"] = running }
        val s = session(backgroundScope)
        settle()
        val vm = RecordingViewModel(s, repository, "rec-1")
        settle()
        assertEquals(Loadable.Ready(running), vm.state.value.recording)
        for (failure in listOf(ApiResult.Failed(503, null), ApiResult.Failed(null, null), ApiResult.Offline)) {
            repository.nextFailures["recording"] = failure
            vm.onResume()
            settle()
            assertEquals("kept after $failure", Loadable.Ready(running), vm.state.value.recording)
        }
        repository.singles.remove("rec-1")
        vm.onResume()
        settle()
        assertEquals(Loadable.Failed(LoadError.NotFound), vm.state.value.recording)
    }

    /** W-3 (a): a failed search keeps its code for the page's words. */
    @Test
    fun aFailedSearchKeepsItsCode() = runTest(dispatcher) {
        val repository = FakeRecordings().apply { failures["searchMatch"] = ApiResult.Failed(502, "tmdb_unreachable") }
        val s = session(backgroundScope)
        settle()
        val vm = RecordingMatchViewModel(s, repository, "rec-1", initialQuery = "Show")
        vm.onSearch()
        settle()
        assertTrue(vm.state.value.hits is Loadable.Failed)
        assertEquals("tmdb_unreachable", vm.state.value.searchCode)
        repository.failures.clear()
        vm.onSearch()
        settle()
        assertNull("a search that passes forgets the code", vm.state.value.searchCode)
    }

    /** N-3 of the code review of 7c: «Suchen» while the choice is being saved changes nothing; the choice stays. */
    @Test
    fun aSearchWhileSavingIsIgnored() = runTest(dispatcher) {
        val hit = LiveRecordingMatchHit(LiveRecordingMatchHit.Media.LiveRecordingHitMovie, 603, "Film")
        val repository = FakeRecordings().apply { hits = listOf(hit) }
        val s = session(backgroundScope)
        settle()
        val vm = RecordingMatchViewModel(s, repository, "rec-1", initialQuery = "Film")
        vm.onSearch()
        settle()
        vm.onChoose(MatchChoice.Hit(hit))
        vm.onSave()
        assertTrue(vm.state.value.saving)
        vm.onSearch()
        assertEquals(MatchChoice.Hit(hit), vm.state.value.choice)
        settle()
        assertEquals(listOf("searchMatch rec-1 Film null", "setMatch rec-1 movie 603 null null"), repository.calls)
        assertEquals(MatchChoice.Hit(hit), vm.state.value.choice)
    }

    /** W-3 (b): TMDB does not know the episode of the programme data: once more with the series alone (web). */
    @Test
    fun aRefusedEpisodeSavesTheSeriesAlone() = runTest(dispatcher) {
        val repository = FakeRecordings().apply { hits = listOf(LiveRecordingMatchHit(LiveRecordingMatchHit.Media.LiveRecordingHitShow, 1399, "Show")) }
        val s = session(backgroundScope)
        settle()
        val vm = RecordingMatchViewModel(s, repository, "rec-1", initialQuery = "Show", season = 2, episode = 5)
        val messages = mutableListOf<RecordingMatchMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        vm.onSearch()
        settle()
        vm.onChoose(MatchChoice.Hit((vm.state.value.hits as Loadable.Ready).value.single()))
        repository.nextFailures["setMatch"] = fieldError("episode", "not_found")
        vm.onSave()
        settle()
        assertEquals(listOf("searchMatch rec-1 Show null", "setMatch rec-1 show 1399 2 5", "setMatch rec-1 show 1399 null null"), repository.calls)
        assertEquals(listOf<RecordingMatchMessage>(RecordingMatchMessage.Saved(true)), messages)

        // Another refusal is no reason to try again; the second answer stands.
        repository.calls.clear()
        repository.nextFailures["setMatch"] = fieldError("tmdbId", "not_found")
        vm.onSave()
        settle()
        repository.failures["setMatch"] = fieldError("season", "not_found")
        vm.onSave()
        settle()
        assertEquals(
            listOf("setMatch rec-1 show 1399 2 5", "setMatch rec-1 show 1399 2 5", "setMatch rec-1 show 1399 null null"),
            repository.calls,
        )
        assertEquals(RecordingMatchMessage.Failed("validation_failed"), messages[1])
        assertEquals(RecordingMatchMessage.Failed("validation_failed"), messages[2])
    }

    /** W-3 (c): the server takes a search of 2 characters at least (web `startQuery.length < 2`). */
    @Test
    fun aSearchNeedsTwoCharacters() = runTest(dispatcher) {
        val repository = FakeRecordings()
        val s = session(backgroundScope)
        settle()
        val vm = RecordingMatchViewModel(s, repository, "rec-1", initialQuery = "A")
        assertFalse(vm.state.value.canSearch)
        vm.onSearch()
        settle()
        vm.onQuery(" B ")
        vm.onSearch()
        settle()
        assertTrue("nothing asked", repository.calls.isEmpty())
        assertNull(vm.state.value.hits)
        vm.onQuery("Bo")
        assertTrue(vm.state.value.canSearch)
        vm.onSearch()
        settle()
        assertEquals(listOf("searchMatch rec-1 Bo null"), repository.calls)
    }

    /** H-d: the server knows a programme the client did not (422 `minutes` `not_allowed`): once more without the length (web). */
    @Test
    fun anInstantRecordingWithALengthTheServerRefusesGoesOnWithout() = runTest(dispatcher) {
        val repository = FakeRecordings()
        val s = session(backgroundScope)
        settle()
        val vm = RecordingActionsViewModel(s, repository)
        val messages = mutableListOf<RecordingActionMessage>()
        backgroundScope.launch { vm.messages.toList(messages) }
        repository.nextFailures["create"] = fieldError("minutes", "not_allowed")
        vm.onRecordNow(7, LiveRecordingCreate.Minutes._60)
        settle()
        assertEquals(listOf("create 7 instant=true", "create 7 instant=true"), repository.calls)
        assertEquals(listOf(null), repository.orders.map { (it as LiveRecordingCreate).minutes })
        assertEquals(listOf<RecordingActionMessage>(RecordingActionMessage.Recorded(hidden = false)), messages)

        // Only once, and only for that refusal.
        repository.calls.clear()
        repository.failures["create"] = fieldError("minutes", "not_allowed")
        vm.onRecordNow(7, LiveRecordingCreate.Minutes._60)
        settle()
        repository.failures["create"] = fieldError("channelId", "not_found")
        vm.onRecordNow(7, LiveRecordingCreate.Minutes._60)
        settle()
        repository.failures["create"] = fieldError("minutes", "not_allowed")
        vm.onRecordNow(7)
        settle()
        assertEquals(List(4) { "create 7 instant=true" }, repository.calls)
        assertEquals(3, messages.count { it == RecordingActionMessage.Failed("validation_failed") })
    }
}
