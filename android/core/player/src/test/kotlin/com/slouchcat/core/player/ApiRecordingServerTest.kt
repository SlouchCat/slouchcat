package com.slouchcat.core.player

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.ClientIdentity
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.SlouchcatHttp
import com.slouchcat.core.api.generated.models.LiveOutputRequest
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.player.testing.FakeRecordingServer
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.Headers.Companion.headersOf
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/**
 * The recording session over HTTP (concept 28 stage 5, contract 1.52.0): `createLiveSession` names
 * the recording and no channel, the heartbeat carries `positionMs`, a jump the date, a 403
 * `profile_required` comes back as such for the profile picker.
 */
class ApiRecordingServerTest {
    private val web = MockWebServer()
    private val http = SlouchcatHttp.client(ClientIdentity(ClientIdentity.Kind.MOBILE, "0.1.0"))
    private val recordings = ApiRecordingServer(ApiCaller(SessionEvents()), http) { web.url("/") }

    @Before
    fun start() = web.start()

    @After
    fun stop() = web.close()

    private fun session() = SlouchcatApi.json.encodeToString(LiveSession.serializer(), FakeRecordingServer().session())

    private fun answer(body: String, code: Int = 200) = web.enqueue(MockResponse(code = code, body = body, headers = headersOf("Content-Type", "application/json")))

    private fun sent(): Pair<String, JsonObject> = web.takeRequest().let { it.target to SlouchcatApi.json.parseToJsonElement(it.body!!.utf8()).jsonObject }

    private fun JsonObject.absent(key: String) = this[key] == null || this[key] == JsonNull

    @Test
    fun theSessionNamesTheRecordingAndNoChannel() = runTest {
        answer(session(), code = 201)
        val result = recordings.create("r-1", null)
        assertEquals(LiveSession.Kind.RECORDING, (result as ApiResult.Ok).value.kind)
        val (path, body) = sent()
        assertEquals("/api/v1/live/sessions", path)
        assertEquals("r-1", body["recordingId"]!!.jsonPrimitive.content)
        assertTrue(body.absent("channelId"))
    }

    @Test
    fun theHeartbeatCarriesThePlaceAndAJumpTheDate() = runTest {
        answer("""{"state":"recording_done","expiresInSeconds":60}""")
        recordings.heartbeat("rs-1", playing = true, positionMs = 125_000, positionDateTime = null)
        val (_, beat) = sent()
        assertEquals("125000", beat["positionMs"]!!.jsonPrimitive.content)
        assertTrue(beat.absent("positionDateTime"))

        answer(session())
        recordings.seek("rs-1", 1_796_069_700_000)
        val (seekPath, seek) = sent()
        assertEquals("/api/v1/live/sessions/rs-1/seek", seekPath)
        assertEquals("1796069700000", seek["positionDateTime"]!!.jsonPrimitive.content)

        answer(session())
        recordings.output("rs-1", LiveOutputRequest(audioTrack = 2))
        val (outputPath, output) = sent()
        assertEquals("/api/v1/live/sessions/rs-1/output", outputPath)
        assertEquals("2", output["audioTrack"]!!.jsonPrimitive.content)
    }

    @Test
    fun aReplacedPinIsProfileRequired() = runTest {
        answer("""{"type":"about:blank","title":"x","status":403,"code":"profile_required"}""", code = 403)
        assertEquals(ApiResult.NotAllowed("profile_required"), recordings.create("r-1", null))
        assertEquals(RecordingError.ProfileRequired, RecordingController.refusal(ApiResult.NotAllowed("profile_required")))
    }
}
