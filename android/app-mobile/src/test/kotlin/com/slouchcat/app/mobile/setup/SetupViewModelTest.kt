package com.slouchcat.app.mobile.setup

import com.slouchcat.app.mobile.scan.ScannerTrouble
import com.slouchcat.app.mobile.scan.isSlouchcatCode
import com.slouchcat.app.mobile.testing.TV_CODE
import com.slouchcat.core.api.crypto.Base64Url
import com.slouchcat.core.session.HostResolver
import com.slouchcat.core.session.ProbeResult
import com.slouchcat.core.session.SavedServer
import com.slouchcat.core.session.ServerCode
import com.slouchcat.core.session.ServerInfo
import com.slouchcat.core.session.ServerProbe
import com.slouchcat.core.session.ServerStore
import androidx.lifecycle.SavedStateHandle
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.net.InetAddress
import java.net.UnknownHostException

@OptIn(ExperimentalCoroutinesApi::class)
class SetupViewModelTest {
    private val dispatcher = StandardTestDispatcher()

    private class FakeStore(initial: SavedServer? = null) : ServerStore {
        val flow = MutableStateFlow(initial)
        override val server = flow
        var saves = 0
        override suspend fun save(server: SavedServer) {
            saves++
            flow.value = server
        }
        override suspend fun confirmKey(serverKey: String) {
            flow.value = flow.value?.copy(serverKey = serverKey)
        }
        override suspend fun updateVersion(version: String) {
            flow.value = flow.value?.copy(version = version)
        }
        override suspend fun clear() {
            flow.value = null
        }
    }

    private class FakeProbe(var result: (HttpUrl) -> ProbeResult) : ServerProbe {
        val asked = mutableListOf<HttpUrl>()
        override suspend fun probe(address: HttpUrl): ProbeResult {
            asked += address
            return result(address)
        }
    }

    private val found = { url: HttpUrl -> ProbeResult.Found(ServerInfo(url, "1.42.0", "1.42.0", serverKey = "server-key")) }
    private val addresses = mapOf(
        "nas.example.test" to listOf(InetAddress.getByName("192.168.77.20")),
        "media.example.test" to listOf(InetAddress.getByName("198.51.100.7")),
        "split.example.test" to listOf(InetAddress.getByName("192.168.77.20"), InetAddress.getByName("198.51.100.7")),
    )
    private val resolver = HostResolver { host ->
        // Literal addresses resolve without DNS; every other unknown name does not exist.
        addresses[host] ?: if (host.first().isDigit()) listOf(InetAddress.getByName(host)) else throw UnknownHostException(host)
    }

    @Before
    fun setUp() = Dispatchers.setMain(dispatcher)

    @After
    fun tearDown() = Dispatchers.resetMain()

    private fun vm(
        probe: ServerProbe = FakeProbe(found),
        store: ServerStore = FakeStore(),
        saved: SavedStateHandle = SavedStateHandle(),
    ) = SetupViewModel(saved, probe, resolver, store)

    @Test
    fun emptyAndBrokenAddressesAreToldWithoutAsking() = runTest(dispatcher) {
        val probe = FakeProbe(found)
        val model = vm(probe)
        model.onConnect()
        assertEquals(SetupError.Empty, model.state.value.error)
        model.onAddressChange("https://exa mple.test")
        assertNull("typing clears the error", model.state.value.error)
        model.onConnect()
        assertEquals(SetupError.Invalid, model.state.value.error)
        advanceUntilIdle()
        assertTrue(probe.asked.isEmpty())
    }

    @Test
    fun httpsIsCheckedAtOnceAndStoredOnNext() = runTest(dispatcher) {
        val store = FakeStore()
        val model = vm(store = store)
        model.onAddressChange("media.example.test/")
        model.onConnect()
        assertTrue(model.state.value.busy)
        advanceUntilIdle()
        val state = model.state.value
        assertEquals("https://media.example.test", state.address)
        assertFalse(state.busy)
        assertTrue(state.found!!.encrypted)
        assertNull(state.insecureAddress)

        model.onAddressChange("ignored while found")
        assertEquals("https://media.example.test", model.state.value.address)
        val done = mutableListOf<Unit>()
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) { model.done.collect { done += it } }
        model.onNext()
        model.onNext()
        advanceUntilIdle()
        assertEquals("one move on, however often «Weiter» is tapped", 1, done.size)
        assertTrue(model.state.value.saving)
        assertEquals(1, store.saves)
        assertEquals("1.42.0", store.flow.value!!.version)
        assertEquals("https://media.example.test/", store.flow.value!!.address.toString())
        // The key of «Server weist sich aus» is remembered at the setup (F-38).
        assertEquals("server-key", store.flow.value!!.serverKey)
    }

    @Test
    fun plainHttpInTheHomeNetworkNeedsNoConfirmation() = runTest(dispatcher) {
        val probe = FakeProbe(found)
        val model = vm(probe)
        model.onAddressChange("http://nas.example.test:8096")
        model.onConnect()
        advanceUntilIdle()
        assertNull(model.state.value.insecureAddress)
        assertFalse(model.state.value.found!!.encrypted)
        assertEquals(1, probe.asked.size)
    }

    @Test
    fun plainHttpOutsideTheHomeNetworkWaitsForConfirmation() = runTest(dispatcher) {
        val probe = FakeProbe(found)
        val model = vm(probe)
        model.onAddressChange("http://media.example.test")
        model.onConnect()
        advanceUntilIdle()
        assertEquals("http://media.example.test", model.state.value.insecureAddress)
        assertTrue("nothing sent before the answer", probe.asked.isEmpty())

        model.onDismissInsecure()
        assertNull(model.state.value.insecureAddress)
        assertNull(model.state.value.found)

        model.onConnect()
        advanceUntilIdle()
        model.onConfirmInsecure()
        advanceUntilIdle()
        assertEquals(1, probe.asked.size)
        assertFalse(model.state.value.found!!.encrypted)
    }

    @Test
    fun oneAddressOutsideTheHomeNetworkIsEnoughForTheWarning() = runTest(dispatcher) {
        val model = vm()
        model.onAddressChange("http://split.example.test")
        model.onConnect()
        advanceUntilIdle()
        assertEquals("http://split.example.test", model.state.value.insecureAddress)
    }

    @Test
    fun theAnswersOfTheProbeBecomeErrors() = runTest(dispatcher) {
        val probe = FakeProbe { ProbeResult.Unreachable }
        val model = vm(probe)
        model.onAddressChange("media.example.test")
        model.onConnect()
        advanceUntilIdle()
        assertEquals(SetupError.Unreachable, model.state.value.error)

        probe.result = { ProbeResult.NotSlouchcat }
        model.onConnect()
        advanceUntilIdle()
        assertEquals(SetupError.NotSlouchcat, model.state.value.error)

        probe.result = { ProbeResult.TooOld("1.41.3", "1.42.0") }
        model.onConnect()
        advanceUntilIdle()
        assertEquals(SetupError.TooOld("1.41.3", "1.42.0"), model.state.value.error)
        assertNull(model.state.value.found)
    }

    @Test
    fun theAddressAndAnOpenWarningSurviveTheProcess() = runTest(dispatcher) {
        val saved = SavedStateHandle()
        val first = vm(saved = saved)
        first.onAddressChange("http://media.example.test")
        first.onConnect()
        advanceUntilIdle()
        assertEquals("http://media.example.test", first.state.value.insecureAddress)

        // The process ends; the system hands the saved state to a new ViewModel.
        val probe = FakeProbe(found)
        val second = vm(probe = probe, saved = saved)
        assertEquals("http://media.example.test", second.state.value.address)
        assertEquals("http://media.example.test", second.state.value.insecureAddress)
        second.onConfirmInsecure()
        advanceUntilIdle()
        assertEquals(1, probe.asked.size)
    }

    @Test
    fun aServerThatRequiresHttpsPutsTheHttpsAddressIntoTheField() = runTest(dispatcher) {
        val probe = FakeProbe { ProbeResult.RequiresHttps("https://192.0.2.10:8443/".toHttpUrl()) }
        val model = vm(probe)
        model.onAddressChange("http://192.0.2.10:8096")
        model.onConnect()
        advanceUntilIdle()
        model.onConfirmInsecure()
        advanceUntilIdle()
        assertEquals("https://192.0.2.10:8443", model.state.value.address)
        assertEquals(SetupError.HttpsRequired("https://192.0.2.10:8443"), model.state.value.error)
    }

    @Test
    fun anUnknownHostIsUnreachable() = runTest(dispatcher) {
        val probe = FakeProbe(found)
        val model = vm(probe)
        model.onAddressChange("http://nowhere.example.test")
        model.onConnect()
        advanceUntilIdle()
        assertEquals(SetupError.Unreachable, model.state.value.error)
        assertTrue(probe.asked.isEmpty())
    }

    @Test
    fun anotherAddressStartsFromTheFieldAndTheStoredServerFillsIt() = runTest(dispatcher) {
        val model = vm(store = FakeStore(SavedServer("http://192.0.2.10:8096/".toHttpUrl(), "1.42.0")))
        advanceUntilIdle()
        assertEquals("http://192.0.2.10:8096", model.state.value.address)
        model.onConnect()
        advanceUntilIdle()
        model.onConfirmInsecure()
        advanceUntilIdle()
        assertTrue(model.state.value.found != null)
        model.onChangeAddress()
        assertNull(model.state.value.found)
        model.onAddressChange("https://media.example.test")
        assertEquals("https://media.example.test", model.state.value.address)
    }

    // --- «QR-Code scannen» (concept 35, 4.2) ---

    private val key = Base64Url.encode(ByteArray(32) { 7 })
    private val otherKey = Base64Url.encode(ByteArray(32) { 8 })
    private fun foundWith(key: String?) = { url: HttpUrl -> ProbeResult.Found(ServerInfo(url, "1.63.0", "1.63.0", serverKey = key)) }
    private fun code(address: String, key: String = this.key) = ServerCode.encode(address.toHttpUrl(), key)!!

    private fun SetupViewModel.scan(text: String) {
        onScan()
        assertTrue(state.value.scanning)
        onScanned(text)
        assertFalse(state.value.scanning)
    }

    @Test
    fun aScannedServerWithItsKeyIsFoundAndStoredWithIt() = runTest(dispatcher) {
        val store = FakeStore()
        val probe = FakeProbe(foundWith(key))
        val model = vm(probe, store)
        model.scan(code("https://media.example.test"))
        assertEquals("https://media.example.test", model.state.value.address)
        assertTrue(model.state.value.busy)
        advanceUntilIdle()
        assertEquals(listOf("https://media.example.test/".toHttpUrl()), probe.asked)
        assertTrue(model.state.value.found!!.encrypted)
        assertNull(model.state.value.scanProblem)
        model.onNext()
        advanceUntilIdle()
        assertEquals(key, store.flow.value!!.serverKey)
    }

    @Test
    fun anotherKeyOrNoneIsAnotherServer() = runTest(dispatcher) {
        for (answer in listOf(otherKey, null)) {
            val model = vm(FakeProbe(foundWith(answer)))
            model.scan(code("https://media.example.test"))
            advanceUntilIdle()
            assertNull(model.state.value.found)
            assertFalse(model.state.value.busy)
            assertEquals(SetupScanProblem.OtherServer, model.state.value.scanProblem)
            // «Verbinden» with the same address still asks for the key of the code.
            model.onConnect()
            advanceUntilIdle()
            assertNull(model.state.value.found)
            assertEquals(SetupScanProblem.OtherServer, model.state.value.scanProblem)
        }
    }

    @Test
    fun onlyTheCheckOfAScanIsShownAsOne() = runTest(dispatcher) {
        val model = vm(FakeProbe(foundWith(otherKey)))
        model.scan(code("http://192.0.2.10:8096"))
        assertTrue(model.state.value.checkingScan)
        advanceUntilIdle()
        assertFalse(model.state.value.checkingScan)
        // «Verbinden» with the same address is the check of that button.
        model.onConnect()
        assertTrue(model.state.value.busy)
        assertFalse(model.state.value.checkingScan)
        advanceUntilIdle()
        assertFalse(model.state.value.busy)
    }

    @Test
    fun aSecondCodeBringsItsOwnKey() = runTest(dispatcher) {
        val probe = FakeProbe(foundWith(otherKey))
        val model = vm(probe)
        model.scan(code("https://media.example.test"))
        advanceUntilIdle()
        assertEquals(SetupScanProblem.OtherServer, model.state.value.scanProblem)
        model.scan(code("https://nas.example.test", otherKey))
        advanceUntilIdle()
        assertNull(model.state.value.scanProblem)
        assertEquals(otherKey, model.state.value.found!!.serverKey)
        assertEquals("https://nas.example.test/".toHttpUrl(), probe.asked.last())
    }

    @Test
    fun aTypedAddressForgetsTheKeyOfTheCode() = runTest(dispatcher) {
        val saved = SavedStateHandle()
        val model = vm(FakeProbe(foundWith(otherKey)), saved = saved)
        model.scan(code("https://media.example.test"))
        advanceUntilIdle()
        model.onAddressChange("https://media.example.test")
        assertNull(model.state.value.scanProblem)
        assertNull(saved.get<String>("expectedKey"))
        model.onConnect()
        advanceUntilIdle()
        assertEquals(otherKey, model.state.value.found!!.serverKey)
    }

    @Test
    fun aScannedServerWithoutAnswerAsksForTheNetwork() = runTest(dispatcher) {
        // No answer, and a name that does not exist here (a server only known at home).
        for (address in listOf("https://media.example.test", "http://nowhere.example.test")) {
            val model = vm(FakeProbe { ProbeResult.Unreachable })
            model.scan(code(address))
            advanceUntilIdle()
            assertEquals(SetupScanProblem.Unreachable, model.state.value.scanProblem)
            assertNull(model.state.value.error)
            assertFalse(model.state.value.busy)
        }
    }

    @Test
    fun theOtherAnswersOfAScannedServerStayTheErrorsOfTheField() = runTest(dispatcher) {
        val answers = mapOf(
            ProbeResult.TooOld("1.41.3", "1.42.0") to SetupError.TooOld("1.41.3", "1.42.0"),
            ProbeResult.NotSlouchcat to SetupError.NotSlouchcat,
        )
        for ((answer, error) in answers) {
            val model = vm(FakeProbe { answer })
            model.scan(code("https://media.example.test"))
            advanceUntilIdle()
            assertEquals(error, model.state.value.error)
            assertNull(model.state.value.scanProblem)
        }
    }

    @Test
    fun codesThatAreNoServerCodeOfThisVersionAreNamed() = runTest(dispatcher) {
        val probe = FakeProbe(found)
        val model = vm(probe)
        val problems = mapOf(
            "SLOUCHCAT-SERVER.2.abc" to SetupScanProblem.Newer,
            TV_CODE to SetupScanProblem.TvCode,
            "https://example.test/" to SetupScanProblem.Foreign,
        )
        for ((text, problem) in problems) {
            model.scan(text)
            assertEquals(problem, model.state.value.scanProblem)
            assertEquals("the field stays as it was", "", model.state.value.address)
        }
        advanceUntilIdle()
        assertTrue(probe.asked.isEmpty())
        assertTrue(isSlouchcatCode(TV_CODE) && isSlouchcatCode("SLOUCHCAT-SERVER.2.abc") && isSlouchcatCode(code("https://media.example.test")))
        assertFalse(isSlouchcatCode("https://example.test/"))
    }

    @Test
    fun theScannerClosesReportsAndLoads() = runTest(dispatcher) {
        val model = vm()
        model.onScannerLoading(true)
        assertFalse("nothing without an open scanner", model.state.value.scannerLoading)
        model.onScan()
        model.onScannerLoading(true)
        assertTrue(model.state.value.scannerLoading)
        model.onScanClosed()
        assertFalse(model.state.value.scanning)
        assertFalse(model.state.value.scannerLoading)
        assertNull(model.state.value.scanProblem)
        model.onScan()
        model.onScannerTrouble(ScannerTrouble.NoCamera)
        assertEquals(SetupScanProblem.Scanner(ScannerTrouble.NoCamera), model.state.value.scanProblem)
        // A code that arrives after the scanner closed does nothing.
        model.onScanned(code("https://media.example.test"))
        assertEquals("", model.state.value.address)
    }

    @Test
    fun noScanWhileTheServerIsAskedOrFound() = runTest(dispatcher) {
        val model = vm()
        model.onAddressChange("https://media.example.test")
        model.onConnect()
        model.onScan()
        assertFalse(model.state.value.scanning)
        advanceUntilIdle()
        assertTrue(model.state.value.found != null)
        model.onScan()
        assertFalse(model.state.value.scanning)
    }

    @Test
    fun plainHttpAtHomeFromACodeGoesOnAtOnce() = runTest(dispatcher) {
        val model = vm(FakeProbe(foundWith(key)))
        model.scan(code("http://nas.example.test:8096"))
        advanceUntilIdle()
        assertNull(model.state.value.insecureAddress)
        assertFalse(model.state.value.found!!.encrypted)
    }

    @Test
    fun theKeyOfTheCodeSurvivesTheProcessWithAnOpenWarning() = runTest(dispatcher) {
        val saved = SavedStateHandle()
        val first = vm(FakeProbe(foundWith(otherKey)), saved = saved)
        first.scan(code("http://media.example.test"))
        advanceUntilIdle()
        assertEquals("http://media.example.test", first.state.value.insecureAddress)

        // The process ends with the warning open; the address must not turn into a typed one.
        val probe = FakeProbe(foundWith(otherKey))
        val second = vm(probe, saved = saved)
        assertEquals("http://media.example.test", second.state.value.insecureAddress)
        second.onConfirmInsecure()
        advanceUntilIdle()
        assertEquals(1, probe.asked.size)
        assertNull(second.state.value.found)
        assertEquals(SetupScanProblem.OtherServer, second.state.value.scanProblem)

        probe.result = foundWith(key)
        val third = vm(probe, saved = saved)
        third.onConnect()
        advanceUntilIdle()
        third.onConfirmInsecure()
        advanceUntilIdle()
        assertEquals(key, third.state.value.found!!.serverKey)
    }

    @Test
    fun aScannedHttpAddressFollowsToHttpsOnce() = runTest(dispatcher) {
        val https = "https://nas.example.test:8443/".toHttpUrl()
        val probe = FakeProbe { if (it.isHttps) foundWith(key)(it) else ProbeResult.RequiresHttps(https) }
        val model = vm(probe)
        model.scan(code("http://nas.example.test:8096"))
        advanceUntilIdle()
        assertEquals("https://nas.example.test:8443", model.state.value.address)
        assertTrue(model.state.value.found!!.encrypted)
        assertNull(model.state.value.error)
        assertEquals(2, probe.asked.size)

        // The https address answers with another key: no «Gefunden».
        val other = vm(FakeProbe { if (it.isHttps) foundWith(otherKey)(it) else ProbeResult.RequiresHttps(https) })
        other.scan(code("http://nas.example.test:8096"))
        advanceUntilIdle()
        assertNull(other.state.value.found)
        assertEquals(SetupScanProblem.OtherServer, other.state.value.scanProblem)

        // Only one step by itself; another host never.
        val again = FakeProbe { ProbeResult.RequiresHttps(https) }
        val twice = vm(again)
        twice.scan(code("http://nas.example.test:8096"))
        advanceUntilIdle()
        assertEquals(2, again.asked.size)
        assertEquals(SetupError.HttpsRequired("https://nas.example.test:8443"), twice.state.value.error)
        val elsewhere = FakeProbe { ProbeResult.RequiresHttps("https://media.example.test/".toHttpUrl()) }
        val moved = vm(elsewhere)
        moved.scan(code("http://nas.example.test:8096"))
        advanceUntilIdle()
        assertEquals(1, elsewhere.asked.size)
        assertEquals(SetupError.HttpsRequired("https://media.example.test"), moved.state.value.error)
    }

    @Test
    fun aScannedKeyStillMeetsTheQuestionAboutAChangedKey() = runTest(dispatcher) {
        val address = "https://media.example.test/".toHttpUrl()
        val store = FakeStore(SavedServer(address, "1.63.0", serverKey = otherKey))
        val model = vm(FakeProbe(foundWith(key)), store)
        advanceUntilIdle()
        model.scan(code("https://media.example.test"))
        advanceUntilIdle()
        model.onNext()
        advanceUntilIdle()
        assertTrue(model.state.value.keyChange != null)
        assertEquals("nothing stored before the answer", 0, store.saves)
    }
}
