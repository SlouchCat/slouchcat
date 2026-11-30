package com.slouchcat.core.player

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.ClientIdentity
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.SlouchcatHttp
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveTuneRequest
import com.slouchcat.core.api.generated.models.LiveZapList
import com.slouchcat.core.api.log.Log
import com.slouchcat.core.api.log.LogSink
import com.slouchcat.core.player.testing.FakeLiveServer
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.Headers.Companion.headersOf
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/**
 * The live session over HTTP (concept 28 stage 3, contract 1.50.0): the list and the direction of a
 * tune, `zapUiOpen` of the heartbeat, the header `Server-Timing` as numbers in the log, and a server
 * before 1.50.0 (`docs/dev/VERTRAEGLICHKEIT.md`) that answers without any of it.
 */
class ApiLiveServerTest {
    private val web = MockWebServer()
    private val http = SlouchcatHttp.client(ClientIdentity(ClientIdentity.Kind.TV, "0.1.0"))
    private val live = ApiLiveServer(ApiCaller(SessionEvents()), http) { web.url("/") }
    private val lines = mutableListOf<String>()
    private val before = Log.sink

    @Before
    fun start() {
        web.start()
        Log.sink = object : LogSink {
            override fun write(priority: Int, tag: String, message: String) {
                lines += "$tag $message"
            }
        }
    }

    @After
    fun stop() {
        Log.sink = before
        web.close()
    }

    private fun session(tune: Int = 1) = SlouchcatApi.json.encodeToString(LiveSession.serializer(), FakeLiveServer.session("s-1", tune, 3))

    private fun answer(body: String, code: Int = 200, vararg headers: String) = web.enqueue(
        MockResponse(code = code, body = body, headers = headersOf("Content-Type", "application/json", *headers)),
    )

    private fun sent(): JsonObject = SlouchcatApi.json.parseToJsonElement(web.takeRequest().body!!.utf8()).jsonObject

    /** Absent or `null`: a server reads both as not given. */
    private fun JsonObject.absent(key: String) = this[key] == null || this[key] == JsonNull

    @Test
    fun aTuneNamesItsDirectionAndList() = runTest {
        answer(session(2))
        val result = live.tune("s-1", 3, LiveTuneRequest.Direction.NEXT, LiveZapList(LiveZapList.Kind.GROUP, groupId = 7))
        assertEquals(2, (result as ApiResult.Ok).value.tune)
        val body = sent()
        assertEquals("next", body["direction"]!!.jsonPrimitive.content)
        assertEquals("group", body["zapList"]!!.jsonObject["kind"]!!.jsonPrimitive.content)
        assertEquals("7", body["zapList"]!!.jsonObject["groupId"]!!.jsonPrimitive.content)
        // The create names the list too.
        answer(session(), code = 201)
        live.create(3, null, LiveZapList(LiveZapList.Kind.FAVORITES))
        assertEquals("favorites", sent()["zapList"]!!.jsonObject["kind"]!!.jsonPrimitive.content)
    }

    @Test
    fun theHeartbeatSaysZapUiOpenOnlyWhileItIsOpen() = runTest {
        answer("""{"state":"live","expiresInSeconds":60}""")
        live.heartbeat("s-1", playing = true, zapUiOpen = false)
        val closed = sent()
        // Closed is absent: the request of a closed list is the one of contract 1.49.0.
        assertTrue(closed.absent("zapUiOpen"))
        answer("""{"state":"live","expiresInSeconds":60}""")
        live.heartbeat("s-1", playing = true, zapUiOpen = true)
        assertEquals("true", sent()["zapUiOpen"]!!.jsonPrimitive.content)
    }

    @Test
    fun aServerBefore150AnswersWithoutTheNewFieldsAndNothingChanges() = runTest {
        // A 1.49.0 server: no header Server-Timing, a heartbeat with only the notices it knew.
        answer(session(), code = 201)
        val created = live.create(3, null, null)
        assertEquals("s-1", (created as ApiResult.Ok).value.id)
        val body = sent()
        assertEquals(3L, body["channelId"]!!.jsonPrimitive.content.toLong())
        assertTrue(body.absent("zapList"))
        answer(session(2))
        assertTrue(live.tune("s-1", 4) is ApiResult.Ok)
        val tune = sent()
        assertTrue(tune.absent("direction") && tune.absent("zapList"))
        answer("""{"state":"live","expiresInSeconds":60,"notices":["retry_in"],"retryInSeconds":20}""")
        val beat = (live.heartbeat("s-1", playing = true) as ApiResult.Ok).value
        assertEquals(20, beat.retryInSeconds)
        assertTrue(lines.none { it.contains("server timing") })
    }

    @Test
    fun theRefusalsStayWhatTheyWere() = runTest {
        // The answer with its headers is read by hand: a refusal must still be the same ApiResult.
        answer("""{"type":"about:blank","title":"Conflict","status":409,"code":"live_superseded"}""", code = 409)
        val superseded = live.tune("s-1", 3, LiveTuneRequest.Direction.PREVIOUS, null)
        assertEquals(LiveController.SUPERSEDED, (superseded as ApiResult.Failed).code)
        assertEquals(409, superseded.status)
        answer("""{"type":"about:blank","title":"Too many","status":429,"code":"too_many_attempts"}""", 429, "Retry-After", "2")
        assertEquals(2L, (live.tune("s-1", 3) as ApiResult.Failed).retryAfterSeconds)
        answer("""{"type":"about:blank","title":"Gone","status":410,"code":"live_session_gone"}""", code = 410)
        assertEquals(410, (live.tune("s-1", 3) as ApiResult.Failed).status)
        answer("""{"type":"about:blank","title":"Not found","status":404}""", code = 404)
        assertEquals(ApiResult.NotFound, live.create(3, null))
        answer("""{"type":"about:blank","title":"Unavailable","status":503,"code":"live_capacity"}""", code = 503)
        val busy = live.create(3, null)
        assertEquals(503, (busy as ApiResult.Failed).status)
        assertEquals(LiveController.CAPACITY, busy.code)
    }

    /**
     * `live_channel_not_permitted` and `not_permitted` (contract 1.50.0) in the answer of a tune and in
     * the heartbeat, next to a code and a state no app knows yet: each is read, and the code of a newer
     * server is the general error.
     */
    @Test
    fun theStartErrorsAndChannelStatesOfANewerServerAreRead() = runTest {
        fun failed(code: String, state: String): String {
            val tuned = SlouchcatApi.json.parseToJsonElement(session()).jsonObject
            return JsonObject(
                tuned + mapOf(
                    "state" to JsonPrimitive("start_failed"),
                    "startError" to JsonObject(mapOf("code" to JsonPrimitive(code))),
                    "channel" to JsonObject(tuned.getValue("channel").jsonObject + ("state" to JsonPrimitive(state))),
                ),
            ).toString()
        }
        answer(failed("live_channel_not_permitted", "not_permitted"))
        val refused = (live.tune("s-1", 3) as ApiResult.Ok).value
        assertEquals(LiveSessionState.START_FAILED, refused.state)
        assertEquals(LiveChannelState.NOT_PERMITTED, refused.channel?.state)
        assertEquals(LiveError.NotPermitted, LiveController.startError(refused.startError, refused.decision))
        answer(failed("live_something_newer", "something_newer"))
        val newer = (live.tune("s-1", 3) as ApiResult.Ok).value
        assertEquals(LiveChannelState.UNKNOWN_DEFAULT_OPEN_API, newer.channel?.state)
        assertEquals(LiveError.Failed, LiveController.startError(newer.startError, newer.decision))
        answer("""{"state":"start_failed","expiresInSeconds":60,"startError":{"code":"live_channel_not_permitted"}}""")
        assertEquals(LiveError.NotPermitted, LiveController.startError((live.heartbeat("s-1", playing = true) as ApiResult.Ok).value.startError))
        answer("""{"state":"start_failed","expiresInSeconds":60,"startError":{"code":"live_something_newer"}}""")
        assertEquals(LiveError.Failed, LiveController.startError((live.heartbeat("s-1", playing = true) as ApiResult.Ok).value.startError))
    }

    @Test
    fun serverTimingGoesToTheLogAsNumbersOnly() = runTest {
        answer(
            session(2),
            200,
            "Server-Timing",
            """admit;dur=3, receive;dur=120.7, cdn;desc="http://source.invalid/live?lt=SECRET";dur=5, total;dur=180""",
        )
        assertTrue(live.tune("s-1", 3, LiveTuneRequest.Direction.DIRECT, null) is ApiResult.Ok)
        val line = lines.single { it.contains("server timing") }
        assertTrue(line, line.contains("operation=tune") && line.contains("admit=3") && line.contains("receive=120") && line.contains("total=180"))
        // Every other part of the header stays out (rule 10).
        assertFalse(line, line.contains("source.invalid") || line.contains("SECRET") || line.contains("cdn"))
    }

    @Test
    fun theTimingParserKeepsTheFixedNamesWithANumber() {
        assertEquals(
            listOf("admit" to 3L, "params" to 40L, "segment" to 1200L, "total" to 1300L),
            ApiLiveServer.serverTiming(listOf("admit;dur=3, params;dur=40.9", "segment;desc=\"x\";dur=1200, total;dur=1300")),
        )
        // Unknown names, no number, a negative or absurd value, a repeated name: dropped.
        assertEquals(
            listOf("admit" to 1L),
            ApiLiveServer.serverTiming(listOf("admit;dur=1, admit;dur=9, receive, params;dur=abc, segment;dur=-4, total;dur=1e12, db;dur=2")),
        )
        assertTrue(ApiLiveServer.serverTiming(emptyList()).isEmpty())
    }
}
