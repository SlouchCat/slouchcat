package com.slouchcat.core.media.data

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.ClientIdentity
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.SlouchcatHttp
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRuleCreate
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.api.generated.models.LiveRuleState
import com.slouchcat.core.api.generated.models.LiveRuleUpdate
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonPrimitive
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/**
 * The series and recurring recordings (concept 28 stage 6, contract 1.53.0) against a fake server:
 * the requests of the seven operations of `/live/rules` and of leaving out an appointment, 200
 * against 201 of an idempotent create (RD-10), a refusal with its problem, a server before 1.53.0
 * (404), and values of a later server the app does not know (AK-L-292). Invented names only.
 */
class LiveRuleRepositoryTest {
    private val server = MockWebServer()
    private val http = SlouchcatHttp.client(ClientIdentity(ClientIdentity.Kind.TV, "0.1.0"))
    private val rules = ApiLiveRuleRepository(ApiCaller(SessionEvents()), http)
    private val recordings = ApiLiveRecordingRepository(ApiCaller(SessionEvents()), http)

    @Before
    fun start() = server.start()

    @After
    fun stop() = server.close()

    private fun json(body: String, code: Int = 200) =
        server.enqueue(MockResponse(code = code, body = body, headers = okhttp3.Headers.headersOf("Content-Type", if (code < 300) "application/json" else "application/problem+json")))

    private fun empty(code: Int = 204) = server.enqueue(MockResponse(code = code))

    private fun rule(id: String = RULE, kind: String = "series", state: String = "active", extra: String = "") =
        """{"id":"$id","kind":"$kind","name":"Testserie Beta","state":"$state","updatedAt":7,"actions":{"edit":true,"delete":true,"clearEpisodes":true},""" +
            """"allChannels":false,"preMinutes":2,"postMinutes":10,"tz":"Europe/Zurich","episodesDetectable":true,"firstRunDetectable":false,""" +
            """"limitReached":false,"counts":{"scheduled":1,"recordings":6,"bytes":6000000000},"channelId":1,"channelName":"Testsender 1"$extra}"""

    @Test
    fun theListAsksForTheKindTheProfileAndAPage() = runTest {
        json("""{"items":[${rule()}],"total":1,"offset":0}""")
        val page = (rules.list(server.url("/"), LiveRuleKind.SERIES, 0, 500) as ApiResult.Ok).value
        assertEquals(listOf(RULE), page.items.map { it.id })
        val url = server.takeRequest().url
        assertEquals("/api/v1/live/rules", url.encodedPath)
        assertEquals("series", url.queryParameter("kind"))
        assertEquals("100", url.queryParameter("limit"))
        assertNull(url.queryParameter("profileId"))
        json("""{"items":[],"total":0,"offset":0}""")
        rules.list(server.url("/"), LiveRuleKind.RECURRING, -3, 10, profileId = 4)
        val second = server.takeRequest().url
        assertEquals("recurring", second.queryParameter("kind"))
        assertEquals("4", second.queryParameter("profileId"))
        assertEquals("0", second.queryParameter("offset"))
    }

    @Test
    fun createTellsANewRuleFromTheOneThatWasThere() = runTest {
        val body = LiveRuleCreate(kind = LiveRuleKind.SERIES, programmeRef = "1-1000-0000abcd")
        json(rule(), code = 201)
        val created = (rules.create(server.url("/"), body) as ApiResult.Ok).value
        assertFalse(created.existed)
        assertEquals(RULE, created.rule.id)
        val request = server.takeRequest()
        assertEquals("POST", request.method)
        assertEquals("/api/v1/live/rules", request.url.encodedPath)
        assertTrue(request.body!!.utf8().contains("\"programmeRef\":\"1-1000-0000abcd\""))
        json(rule(), code = 200)
        assertTrue((rules.create(server.url("/"), body) as ApiResult.Ok).value.existed)
    }

    @Test
    fun aRefusalOfCreateKeepsItsProblem() = runTest {
        json("""{"type":"about:blank","title":"x","status":422,"code":"validation_failed","errors":[{"field":"kind","code":"too_many_rules"}]}""", code = 422)
        val refused = rules.create(server.url("/"), LiveRuleCreate(kind = LiveRuleKind.SERIES, programmeRef = "1-1000-0000abcd")) as ApiResult.Failed
        assertEquals(422, refused.status)
        assertEquals("validation_failed", refused.code)
        assertTrue(refused.problem.toString().contains("too_many_rules"))
        json("""{"type":"about:blank","title":"x","status":500,"code":"internal"}""", code = 500)
        assertEquals(500, (rules.create(server.url("/"), LiveRuleCreate(kind = LiveRuleKind.SERIES)) as ApiResult.Failed).status)
    }

    @Test
    fun aChangeCarriesTheTimeItSawAndAConflictNamesItsReason() = runTest {
        json("""{"type":"about:blank","title":"x","status":409,"code":"live_conflict","reason":"rule_exists","ruleId":"$OTHER"}""", code = 409)
        val refused = rules.update(server.url("/"), RULE, LiveRuleUpdate(updatedAt = 7, keepLast = 0, windowFrom = "", windowTo = "")) as ApiResult.Failed
        assertEquals("rule_exists", (refused.problem?.get("reason") as JsonPrimitive).content)
        val request = server.takeRequest()
        assertEquals("PATCH", request.method)
        assertEquals("/api/v1/live/rules/$RULE", request.url.encodedPath)
        val sent = request.body!!.utf8()
        assertTrue(sent, sent.contains("\"updatedAt\":7") && sent.contains("\"keepLast\":0") && sent.contains("\"windowFrom\":\"\""))
    }

    @Test
    fun previewEndClearAndSkipAskTheirOperations() = runTest {
        json("""{"upcoming":[],"skipped":[],"channels":[{"id":1,"name":"Testsender 1"}],"episodesDetectable":false,"firstRunDetectable":true,"limitReached":false,"warnings":[],"dropsOnKeepLast":2}""")
        val preview = (rules.preview(server.url("/"), LiveRuleCreate(kind = LiveRuleKind.SERIES), ruleId = RULE) as ApiResult.Ok).value
        assertEquals(2, preview.dropsOnKeepLast)
        val previewUrl = server.takeRequest().url
        assertEquals("/api/v1/live/rules/preview", previewUrl.encodedPath)
        assertEquals(RULE, previewUrl.queryParameter("ruleId"))

        empty()
        assertTrue(rules.end(server.url("/"), RULE, LiveRuleEnd.Delete) is ApiResult.Ok)
        val end = server.takeRequest()
        assertEquals("DELETE", end.method)
        assertEquals("/api/v1/live/rules/$RULE", end.url.encodedPath)
        assertEquals("delete", end.url.queryParameter("recordings"))

        empty()
        assertTrue(rules.clearEpisodes(server.url("/"), RULE) is ApiResult.Ok)
        val clear = server.takeRequest()
        assertEquals("DELETE", clear.method)
        assertEquals("/api/v1/live/rules/$RULE/episodes", clear.url.encodedPath)

        empty()
        assertTrue(rules.skip(server.url("/"), "01KAAAAAAAAAAAAAAAAAAAAAAB") is ApiResult.Ok)
        val skip = server.takeRequest()
        assertEquals("DELETE", skip.method)
        assertEquals("/api/v1/live/recordings/01KAAAAAAAAAAAAAAAAAAAAAAB", skip.url.encodedPath)
        assertEquals("true", skip.url.queryParameter("skip"))
    }

    @Test
    fun theRecordingsOfOneRuleAreAskedWithItsId() = runTest {
        json("""{"items":[],"total":0,"offset":0,"counts":{"all":0,"recording":0,"completed":0,"incomplete":0,"failed":0},"series":[{"ruleId":"$RULE","title":"Testserie Beta","count":6}]}""")
        val page = (recordings.list(server.url("/"), LiveRecordingQuery(ruleId = RULE), 0, 50) as ApiResult.Ok).value
        assertEquals(6, page.series!!.single().count)
        assertEquals(RULE, server.takeRequest().url.queryParameter("ruleId"))
        json("""{"items":[],"total":0,"offset":0,"counts":{"all":0,"recording":0,"completed":0,"incomplete":0,"failed":0}}""")
        recordings.list(server.url("/"), LiveRecordingQuery(), 0, 50)
        // A query without a rule does not name one (a server before 1.53.0 knows no `ruleId`).
        assertNull(server.takeRequest().url.queryParameter("ruleId"))
    }

    @Test
    fun aServerBefore153KnowsNoRule() = runTest {
        json("""{"type":"about:blank","title":"Not Found","status":404,"code":"not_found"}""", code = 404)
        assertEquals(ApiResult.NotFound, rules.list(server.url("/"), LiveRuleKind.SERIES, 0, 1))
    }

    @Test
    fun valuesOfALaterServerAreCarriedAsUnknown() = runTest {
        json(
            rule(
                kind = "weekly",
                state = "paused",
                extra = ""","skipped":[{"programme":{"ref":"1-1000-0000abcd","title":"Testserie Beta","start":1000},"channelName":"Testsender 1","reason":"by_moon"}],""" +
                    """"upcoming":[{"id":"r1","kind":"rule","state":"scheduled","rev":1,"createdAt":1,"actions":{"play":false,"resume":false,"delete":true,"stop":false,"extend":false,"edit":true,"retention":true},""" +
                    """"title":"Testserie Beta","channelName":"Testsender 1","start":1000,"retention":{"mode":"keep_last","keepLast":5},"ruleId":"$RULE","ruleKind":"later"}]""",
            ),
        )
        val got = (rules.get(server.url("/"), RULE) as ApiResult.Ok).value
        assertEquals(LiveRuleKind.UNKNOWN_DEFAULT_OPEN_API, got.kind)
        assertEquals(LiveRuleState.UNKNOWN_DEFAULT_OPEN_API, got.state)
        assertEquals(LiveRuleSkipped.Reason.UNKNOWN_DEFAULT_OPEN_API, got.skipped!!.single().reason)
        val row = got.upcoming!!.single()
        assertEquals(LiveRecordingKind.RULE, row.kind)
        assertEquals(LiveRuleKind.UNKNOWN_DEFAULT_OPEN_API, row.ruleKind)
        assertEquals(5, row.retention.keepLast)
    }

    private companion object {
        const val RULE = "01KAAAAAAAAAAAAAAAAAAAAAAA"
        const val OTHER = "01KBBBBBBBBBBBBBBBBBBBBBBB"
    }
}
