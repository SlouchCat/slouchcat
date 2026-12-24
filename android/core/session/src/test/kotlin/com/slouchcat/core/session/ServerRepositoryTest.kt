package com.slouchcat.core.session

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.ClientIdentity
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.SlouchcatHttp
import com.slouchcat.core.api.generated.models.ServerShare
import kotlinx.coroutines.test.runTest
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.Headers.Companion.headersOf
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Test

/** `getServerShare` over the generated client, against answers as they come over the wire. */
class ServerRepositoryTest {
    private val server = MockWebServer()
    private val repository = ApiServerRepository(ApiCaller(SessionEvents()), SlouchcatHttp.client(ClientIdentity(ClientIdentity.Kind.MOBILE, "0.1.0")))

    @Before
    fun start() = server.start()

    @After
    fun stop() = server.close()

    private suspend fun answer(code: Int, type: String, body: String): ApiResult<ServerShare> {
        server.enqueue(MockResponse(code = code, headers = headersOf("Content-Type", type), body = body))
        return repository.share(server.url("/"))
    }

    @Test
    fun aServerBeforeTheContractAnswers404() = runTest {
        val problem = """{"type":"about:blank","title":"Not Found","status":404,"code":"not_found"}"""
        assertEquals(ApiResult.NotFound, answer(404, "application/problem+json", problem))
        assertEquals(ApiResult.NotFound, answer(404, "text/plain", "404 page not found"))
        assertEquals("/api/v1/server/share", server.takeRequest().url.encodedPath)
    }

    @Test
    fun theAnswerWithAndWithoutPublicAddress() = runTest {
        assertEquals(ApiResult.Ok(ServerShare(serverKey = "key")), answer(200, "application/json", """{"serverKey":"key"}"""))
        assertEquals(
            ApiResult.Ok(ServerShare(serverKey = "key", publicUrl = "https://media.example.test")),
            answer(200, "application/json", """{"serverKey":"key","publicUrl":"https://media.example.test"}"""),
        )
    }
}
