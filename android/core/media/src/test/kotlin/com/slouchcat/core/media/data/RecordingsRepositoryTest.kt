package com.slouchcat.core.media.data

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.ClientIdentity
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.SlouchcatHttp
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingMatchSearch
import com.slouchcat.core.api.generated.models.LiveRecordingMatchSet
import com.slouchcat.core.api.generated.models.LiveRecordingRuleCreate
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.media.MediaData
import com.slouchcat.core.media.ulid
import kotlinx.coroutines.test.runTest
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.time.OffsetDateTime

/** The recordings' repository (concept 32 package 7 step A) against a fake server. */
class RecordingsRepositoryTest {
    private val server = MockWebServer()
    private val http = SlouchcatHttp.client(ClientIdentity(ClientIdentity.Kind.MOBILE, "0.1.0"))
    private val data = MediaData.api(ApiCaller(SessionEvents()), http)
    private val repo get() = data.recordings

    @Before
    fun start() = server.start()

    @After
    fun stop() = server.close()

    private fun json(body: String, code: Int = 200) =
        server.enqueue(MockResponse(code = code, body = body, headers = okhttp3.Headers.headersOf("Content-Type", if (code >= 400) "application/problem+json" else "application/json")))

    private fun empty(code: Int) = server.enqueue(MockResponse(code = code))

    private fun recording(n: Int, state: String = "completed", seriesKey: String? = null) =
        """{"id":"${ulid(n)}","kind":"single","state":"$state","channelName":"SRF 1","start":"2026-12-20T20:00:00Z","end":"2026-12-20T21:00:00Z",""" +
            """"windowStart":"2026-12-20T19:55:00Z","windowEnd":"2026-12-20T21:05:00Z","sizeBytes":1000,"missingSeconds":0,"seams":0,"notRunHere":false,"canEdit":true""" +
            (seriesKey?.let { ""","seriesKey":"$it","episodes":3""" } ?: "") + ""","channelId":7,"createdByProfile":"Anna"}"""

    @Test
    fun aViewPagesWithItsCursor() = runTest {
        json("""{"items":[${recording(1)}],"total":2,"nextCursor":"abc"}""")
        val first = (repo.list(server.url("/"), LiveRecordingView.LiveRecordingViewLibrary) as ApiResult.Ok).value
        assertEquals("abc", first.nextCursor)
        assertEquals("Anna", first.items.single().createdByProfile)
        val one = server.takeRequest().url
        assertEquals("/api/v1/live/recordings", one.encodedPath)
        assertEquals("library", one.queryParameter("view"))
        assertNull(one.queryParameter("cursor"))
        assertNull(one.queryParameter("q"))
        assertNull(one.queryParameter("media"))
        assertEquals("50", one.queryParameter("limit"))

        json("""{"items":[${recording(2)}],"total":2}""")
        repo.list(server.url("/"), LiveRecordingView.LiveRecordingViewLibrary, cursor = "abc")
        assertEquals("abc", server.takeRequest().url.queryParameter("cursor"))
    }

    @Test
    fun searchKindAndSeriesGoAsParameters() = runTest {
        json("""{"items":[],"total":0}""")
        repo.list(server.url("/"), LiveRecordingView.LiveRecordingViewLibrary, query = "Tatort", filter = RecordingFilter.Programmes)
        val search = server.takeRequest().url
        assertEquals("Tatort", search.queryParameter("q"))
        assertEquals("programme", search.queryParameter("media"))

        json("""{"items":[${recording(3, seriesKey = "0123456789abcdef0123456789abcdef")}],"total":1}""")
        val group = (repo.list(server.url("/"), LiveRecordingView.LiveRecordingViewLibrary, series = "0123456789abcdef0123456789abcdef") as ApiResult.Ok).value
        assertEquals(3, group.items.single().episodes)
        assertEquals("0123456789abcdef0123456789abcdef", server.takeRequest().url.queryParameter("series"))

        for ((filter, value) in listOf(RecordingFilter.Movies to "movie", RecordingFilter.Shows to "show")) {
            json("""{"items":[],"total":0}""")
            repo.list(server.url("/"), LiveRecordingView.LiveRecordingViewLibrary, filter = filter)
            assertEquals(value, server.takeRequest().url.queryParameter("media"))
        }
        json("""{"items":[${recording(4, "recording")}],"total":1}""")
        val running = (repo.list(server.url("/"), LiveRecordingView.LiveRecordingViewRunning) as ApiResult.Ok).value
        assertEquals(LiveRecordingState.LiveRecordingStateRecording, running.items.single().state)
        assertEquals("running", server.takeRequest().url.queryParameter("view"))
    }

    @Test
    fun theStorageSaysWhetherThereAreRecordings() = runTest {
        json("""{"usedBytes":10,"quotaBytes":100,"availableBytes":90,"level":"ok","state":"ok"}""")
        assertTrue(repo.available(server.url("/")))
        assertEquals("/api/v1/live/recordings/storage", server.takeRequest().url.encodedPath)
        json("""{"usedBytes":0,"quotaBytes":100,"availableBytes":100,"level":"ok","state":"unset"}""")
        assertFalse(repo.available(server.url("/")))
        json("""{"code":"not_found","status":404}""", code = 404)
        assertFalse(repo.available(server.url("/")))
        json("""{"usedBytes":0,"quotaBytes":100,"availableBytes":100,"level":"ok","state":"unavailable"}""")
        assertEquals(LiveRecordingFolderState.LiveRecordingFolderStateUnavailable, (repo.storage(server.url("/")) as ApiResult.Ok).value.state)
    }

    @Test
    fun anOrderTheProfileMayNotSeeStandsHidden() = runTest {
        json(recording(5, "planned"), code = 201)
        val start = OffsetDateTime.parse("2026-12-21T20:00:00Z")
        val seen = (repo.create(server.url("/"), LiveRecordingCreate(channelId = 7, programmeStart = start)) as ApiResult.Ok).value
        assertEquals(ulid(5), (seen as RecordingOrder.Seen).value.id)
        val body = server.takeRequest().body!!.utf8()
        assertTrue(body, body.contains("\"channelId\":7"))
        empty(202)
        assertEquals(RecordingOrder.Hidden, (repo.create(server.url("/"), LiveRecordingCreate(channelId = 7, instant = true)) as ApiResult.Ok).value)
        server.takeRequest()
        json("""{"code":"recording_quota_reached","status":409}""", code = 409)
        val refused = repo.create(server.url("/"), LiveRecordingCreate(channelId = 7, instant = true)) as ApiResult.Failed
        assertEquals("recording_quota_reached", refused.code)
        server.takeRequest()

        empty(202)
        assertEquals(RecordingOrder.Hidden, (repo.createRule(server.url("/"), LiveRecordingRuleCreate(7, start)) as ApiResult.Ok).value)
        assertEquals("/api/v1/live/recordings/rules", server.takeRequest().url.encodedPath)
    }

    @Test
    fun changesGoToTheirAddresses() = runTest {
        val id = ulid(6)
        empty(204)
        assertTrue(repo.stop(server.url("/"), id) is ApiResult.Ok)
        server.takeRequest().let { assertEquals("POST" to "/api/v1/live/recordings/$id/stop", it.method to it.url.encodedPath) }
        json("""{"code":"recording_not_yours","status":403}""", code = 403)
        assertEquals(ApiResult.NotAllowed("recording_not_yours"), repo.delete(server.url("/"), id))
        server.takeRequest().let { assertEquals("DELETE" to "/api/v1/live/recordings/$id", it.method to it.url.encodedPath) }
        empty(204)
        repo.deleteRule(server.url("/"), ulid(9))
        server.takeRequest().let { assertEquals("DELETE" to "/api/v1/live/recordings/rules/${ulid(9)}", it.method to it.url.encodedPath) }
        json("""{"items":[{"media":"movie","tmdbId":603,"title":"Matrix","year":1999}]}""")
        val hits = (repo.searchMatch(server.url("/"), id, LiveRecordingMatchSearch(query = "Matrix")) as ApiResult.Ok).value
        assertEquals(603L, hits.single().tmdbId)
        assertEquals("/api/v1/live/recordings/$id/match/search", server.takeRequest().url.encodedPath)
        empty(204)
        repo.setMatch(server.url("/"), id, LiveRecordingMatchSet(LiveRecordingMatchSet.Media.LiveRecordingSetMovie, 603))
        server.takeRequest().let { assertEquals("PUT" to "/api/v1/live/recordings/$id/match", it.method to it.url.encodedPath) }
        empty(204)
        repo.clearMatch(server.url("/"), id)
        server.takeRequest().let { assertEquals("DELETE" to "/api/v1/live/recordings/$id/match", it.method to it.url.encodedPath) }
        json("""{"code":"not_found","status":404}""", code = 404)
        assertEquals(ApiResult.NotFound, repo.recording(server.url("/"), id))
    }
}
