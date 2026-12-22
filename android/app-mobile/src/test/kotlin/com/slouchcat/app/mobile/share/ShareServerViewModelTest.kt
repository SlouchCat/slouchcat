package com.slouchcat.app.mobile.share

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.crypto.Base64Url
import com.slouchcat.core.api.generated.models.Health
import com.slouchcat.core.api.generated.models.ServerShare
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.settle
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.session.SavedServer
import com.slouchcat.core.session.ServerCode
import com.slouchcat.core.session.ServerRepository
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** «Server teilen» (concept 35, 3.2 and 4.1): which addresses and codes the page offers. */
@OptIn(ExperimentalCoroutinesApi::class)
class ShareServerViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val key = Base64Url.encode(ByteArray(32) { 7 })

    private class FakeServer(var share: ApiResult<ServerShare>, var health: ApiResult<Health> = ApiResult.Offline) : ServerRepository {
        val asked = mutableListOf<HttpUrl>()

        override suspend fun share(server: HttpUrl) = share.also { asked += server }

        override suspend fun health(server: HttpUrl) = health
    }

    private fun health(key: String) =
        ApiResult.Ok(Health(status = Health.Status.OK, version = "1.62.0", contractVersion = "1.62.0", serverKey = key, uptimeSeconds = 1))

    @Before
    fun setUp() = Dispatchers.setMain(dispatcher)

    @After
    fun tearDown() = Dispatchers.resetMain()

    private fun TestScope.vm(own: String, server: FakeServer): ShareServerViewModel {
        val session = session(backgroundScope, server = SavedServer(own.toHttpUrl(), "1.63.0"))
        settle()
        return ShareServerViewModel(session, server).also { settle() }
    }

    private fun ShareServerViewModel.loaded() = (state.value.server as Loadable.Ready).value

    private fun offered(publicUrl: String?, key: String = this.key) = FakeServer(ApiResult.Ok(ServerShare(serverKey = key, publicUrl = publicUrl)))

    @Test
    fun aChoiceOnlyBetweenTwoDifferentAddresses() = runTest(dispatcher) {
        val server = offered("https://media.example.test")
        val vm = vm("http://192.0.2.10:8096", server)
        assertEquals(listOf("http://192.0.2.10:8096/".toHttpUrl()), server.asked)
        val shared = vm.loaded()
        assertEquals("https://media.example.test", shared.public!!.text)
        assertEquals("http://192.0.2.10:8096", shared.own!!.text)
        assertEquals(ServerCode.Read.Ok("https://media.example.test/".toHttpUrl(), key), ServerCode.read(shared.public.code!!))
        assertEquals(ServerCode.Read.Ok("http://192.0.2.10:8096/".toHttpUrl(), key), ServerCode.read(shared.own.code!!))
        assertFalse(vm.state.value.localOnly)
        vm.onLocalOnly(true)
        assertTrue(vm.state.value.localOnly)
    }

    @Test
    fun theSameAddressWrittenDifferentlyIsNoChoice() = runTest(dispatcher) {
        val shared = vm("https://media.example.test", offered("HTTPS://Media.Example.Test:443/")).loaded()
        assertEquals("https://media.example.test", shared.public!!.text)
        assertNull(shared.own)
    }

    @Test
    fun withoutAPublicAddressTheOwnOneCounts() = runTest(dispatcher) {
        for (public in listOf(null, "", "not an address")) {
            val shared = vm("http://192.0.2.10:8096", offered(public)).loaded()
            assertNull(shared.public)
            assertNotNull(shared.own!!.code)
        }
    }

    @Test
    fun aLoopbackAddressIsNeverOffered() = runTest(dispatcher) {
        for (own in listOf("http://localhost:8096", "http://127.0.0.1:8096", "http://[::1]:8096")) {
            assertNull(vm(own, offered("https://media.example.test")).loaded().own)
            val nothing = vm(own, offered(null)).loaded()
            assertNull(nothing.own)
            assertNull(nothing.public)
        }
    }

    @Test
    fun aPublicLoopbackAddressCountsAsNotSet() = runTest(dispatcher) {
        for (public in listOf("http://localhost:8096", "https://127.0.0.1", "http://[::1]:8096")) {
            val shared = vm("http://192.0.2.10:8096", offered(public)).loaded()
            assertNull(shared.public)
            assertEquals("http://192.0.2.10:8096", shared.own!!.text)
            val nothing = vm("http://localhost:8096", offered(public)).loaded()
            assertNull(nothing.public)
            assertNull(nothing.own)
        }
    }

    @Test
    fun everyRefusalIsAFailureAndNeverTheAnswerOfAnOlderServer() = runTest(dispatcher) {
        // 401, 403, 426, 5xx: only a 404 goes on to the health of the server.
        val refusals = mapOf(
            ApiResult.SignedOut to LoadError.Failed,
            ApiResult.NotAllowed("client_not_allowed") to LoadError.NotAllowed,
            ApiResult.AppTooOld to LoadError.Failed,
            ApiResult.Failed(503, null) to LoadError.Failed,
        )
        for ((answer, error) in refusals) {
            val vm = vm("https://media.example.test", FakeServer(answer, health(key)))
            assertEquals(Loadable.Failed(error), vm.state.value.server)
        }
    }

    @Test
    fun anOlderServerIsSharedWithTheStoredAddressAndTheKeyOfItsHealth() = runTest(dispatcher) {
        val shared = vm("https://media.example.test", FakeServer(ApiResult.NotFound, health(key))).loaded()
        assertNull(shared.public)
        assertEquals(ServerCode.Read.Ok("https://media.example.test/".toHttpUrl(), key), ServerCode.read(shared.own!!.code!!))
    }

    @Test
    fun withoutAValidKeyThereIsAnAddressButNoCode() = runTest(dispatcher) {
        for (server in listOf(offered("https://media.example.test", key = ""), FakeServer(ApiResult.NotFound, health("")))) {
            val shared = vm("https://media.example.test", server).loaded()
            assertFalse(shared.validKey)
            assertNull((shared.public ?: shared.own)!!.code)
        }
    }

    @Test
    fun anAddressTooLongForACodeKeepsItsText() = runTest(dispatcher) {
        val long = "https://media.example.test/" + "a".repeat(400)
        val shared = vm("https://media.example.test", offered(long)).loaded()
        assertTrue(shared.validKey)
        assertEquals(long, shared.public!!.text)
        assertNull(shared.public.code)
        assertNotNull(shared.own!!.code)
    }

    @Test
    fun aFailureIsToldAndTriedAgain() = runTest(dispatcher) {
        val server = FakeServer(ApiResult.Offline)
        val vm = vm("https://media.example.test", server)
        assertEquals(Loadable.Failed(LoadError.Offline), vm.state.value.server)
        // An older server that stops answering between the two questions fails too.
        server.share = ApiResult.NotFound
        vm.load()
        settle()
        assertEquals(Loadable.Failed(LoadError.Offline), vm.state.value.server)
        server.share = ApiResult.Ok(ServerShare(serverKey = key))
        vm.load()
        assertEquals(Loadable.Loading, vm.state.value.server)
        settle()
        assertNotNull(vm.loaded().own)
    }
}
