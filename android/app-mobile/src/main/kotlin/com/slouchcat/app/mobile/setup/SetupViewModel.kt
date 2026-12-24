package com.slouchcat.app.mobile.setup

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.app.mobile.scan.ScannerTrouble
import com.slouchcat.app.mobile.scan.isTvCode
import com.slouchcat.core.api.log.Log
import com.slouchcat.core.session.HomeNetwork
import com.slouchcat.core.session.HostResolver
import com.slouchcat.core.session.ParsedAddress
import com.slouchcat.core.session.ProbeResult
import com.slouchcat.core.session.SavedServer
import com.slouchcat.core.session.ServerAddress
import com.slouchcat.core.session.ServerCode
import com.slouchcat.core.session.ServerInfo
import com.slouchcat.core.session.ServerProbe
import com.slouchcat.core.session.ServerStore
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.HttpUrl
import java.net.UnknownHostException

/** Why the address does not lead to a usable server. */
sealed interface SetupError {
    data object Empty : SetupError

    data object Invalid : SetupError

    data object Unreachable : SetupError

    data object NotSlouchcat : SetupError

    data class TooOld(val serverVersion: String, val required: String) : SetupError

    /** The http address leads to https; the field now holds [address]. */
    data class HttpsRequired(val address: String) : SetupError
}

/** Why a scan did not lead to «Gefunden» (concept 35, 4.2); the page shows it above «QR-Code scannen». */
sealed interface SetupScanProblem {
    /** The server of the code does not answer. */
    data object Unreachable : SetupScanProblem

    /** Another server than the one of the code answers: its key is not the one in the code. */
    data object OtherServer : SetupScanProblem

    /** A server code of a higher version. */
    data object Newer : SetupScanProblem

    /** The code of a TV. */
    data object TvCode : SetupScanProblem

    data object Foreign : SetupScanProblem

    data class Scanner(val trouble: ScannerTrouble) : SetupScanProblem
}

data class SetupUiState(
    /** What the field shows; after «Verbinden» the address as the app read it. */
    val address: String = "",
    /** The check is running. */
    val busy: Boolean = false,
    /** The address being checked came from a scan, not from «Verbinden». */
    val fromScan: Boolean = false,
    val error: SetupError? = null,
    /** The warning about plain HTTP outside the home network waits for an answer. */
    val insecureAddress: String? = null,
    /** The server answered; the page shows it and «Weiter». */
    val found: ServerInfo? = null,
    /** «Weiter» is storing the address; a second tap does nothing. */
    val saving: Boolean = false,
    /**
     * The same address answers with another key than the remembered one (security review H-2):
     * the remembered and the new key; storing it ends the session as for another server.
     */
    val keyChange: Pair<String, String>? = null,
    val ownNetwork: Boolean = false,
    /** The scanner is open. */
    val scanning: Boolean = false,
    /** Google's scanner module is being downloaded. */
    val scannerLoading: Boolean = false,
    val scanProblem: SetupScanProblem? = null,
) {
    /** The check of a scanned address is running: the scan button shows it. */
    val checkingScan: Boolean get() = busy && fromScan
}

/**
 * The page «Serveradresse» (concept 27, 6; mockup /setup): read the address, warn about plain HTTP
 * outside the home network (decided on the resolved address), ask `getHealth`, store the address.
 * The address may also come from the server code of another phone (concept 35, 4.2): then only the
 * server with the key of the code counts as found. The scanned text is never logged.
 */
class SetupViewModel(
    private val saved: SavedStateHandle,
    private val probe: ServerProbe,
    private val resolver: HostResolver,
    private val store: ServerStore,
) : ViewModel() {
    // What the user typed and an open warning survive the end of the process (SavedStateHandle);
    // a running check or a found server are asked again.
    private val _state = MutableStateFlow(
        SetupUiState(address = saved[ADDRESS] ?: "", insecureAddress = saved[INSECURE]),
    )
    val state: StateFlow<SetupUiState> = _state.asStateFlow()

    private val _done = Channel<Unit>(Channel.BUFFERED)

    /** One event when the address is stored: the page moves on. An event, not a state. */
    val done: Flow<Unit> = _done.receiveAsFlow()

    /**
     * The key the server at the address must have, from the scanned code; `null` for a typed
     * address. It is saved with the address, so the end of the process never turns a scanned
     * address into a typed one, whose key would be trusted unseen.
     */
    private var expectedKey: String?
        get() = saved[EXPECTED_KEY]
        set(value) {
            saved[EXPECTED_KEY] = value
        }

    init {
        // Changing the address starts from the stored one (mockup: `U.addr = S.server`).
        if (saved.get<String>(ADDRESS) == null) {
            viewModelScope.launch {
                val stored = store.server.first() ?: return@launch
                update { if (it.address.isEmpty()) it.copy(address = ServerAddress.display(stored.address)) else it }
            }
        }
    }

    private fun update(change: (SetupUiState) -> SetupUiState) {
        _state.update(change)
        saved[ADDRESS] = _state.value.address
        saved[INSECURE] = _state.value.insecureAddress
    }

    fun onAddressChange(text: String) {
        if (_state.value.found != null || _state.value.busy) return
        expectedKey = null
        update { it.copy(address = text, error = null, scanProblem = null) }
    }

    /** «QR-Code scannen». */
    fun onScan() {
        val now = _state.value
        if (now.busy || now.found != null) return
        update { it.copy(scanning = true, scannerLoading = false, scanProblem = null, error = null) }
    }

    fun onScanClosed() = endScan(null)

    fun onScannerLoading(loading: Boolean) {
        if (_state.value.scanning) update { it.copy(scannerLoading = loading) }
    }

    fun onScannerTrouble(trouble: ScannerTrouble) = endScan(SetupScanProblem.Scanner(trouble))

    /** The scanner read [text]: the address of a server code is checked at once, as «Verbinden» does. */
    fun onScanned(text: String) {
        if (!_state.value.scanning) return
        when (val read = ServerCode.read(text)) {
            is ServerCode.Read.Ok -> {
                expectedKey = read.serverKey
                endScan(null)
                connect(read.address, fromScan = true)
            }
            ServerCode.Read.Newer -> endScan(SetupScanProblem.Newer)
            ServerCode.Read.Foreign -> endScan(if (isTvCode(text)) SetupScanProblem.TvCode else SetupScanProblem.Foreign)
        }
    }

    private fun endScan(problem: SetupScanProblem?) {
        if (_state.value.scanning) update { it.copy(scanning = false, scannerLoading = false, scanProblem = problem) }
    }

    fun onConnect() {
        val now = _state.value
        if (now.busy || now.found != null) return
        when (val parsed = ServerAddress.parse(now.address)) {
            ParsedAddress.Empty -> update { it.copy(error = SetupError.Empty) }
            ParsedAddress.Invalid -> update { it.copy(error = SetupError.Invalid) }
            is ParsedAddress.Valid -> connect(parsed.url, fromScan = false)
        }
    }

    private fun connect(url: HttpUrl, fromScan: Boolean) {
        update { it.copy(fromScan = fromScan, address = ServerAddress.display(url), error = null, scanProblem = null) }
        if (url.isHttps) check(url) else checkPlain(url)
    }

    /** Plain HTTP: no warning in the home network, a warning with confirmation outside it. */
    private fun checkPlain(url: HttpUrl) {
        update { it.copy(busy = true) }
        viewModelScope.launch {
            val home = try {
                resolver.resolve(url.host).let { all -> all.isNotEmpty() && all.all(HomeNetwork::isHome) }
            } catch (e: UnknownHostException) {
                Log.i(TAG, "host not resolved", error = e)
                unreachable()
                return@launch
            }
            if (home) {
                runCheck(url)
            } else {
                update { it.copy(busy = false, insecureAddress = ServerAddress.display(url)) }
            }
        }
    }

    fun onConfirmInsecure() {
        val url = (ServerAddress.parse(_state.value.insecureAddress ?: return) as? ParsedAddress.Valid)?.url ?: return
        update { it.copy(insecureAddress = null) }
        check(url)
    }

    fun onDismissInsecure() {
        update { it.copy(insecureAddress = null) }
    }

    private fun check(url: HttpUrl) {
        update { it.copy(busy = true) }
        viewModelScope.launch { runCheck(url) }
    }

    /** No answer; after a scan the page also asks whether the address only works at home. */
    private fun unreachable() {
        val scanned = expectedKey != null
        update { it.copy(busy = false, error = if (scanned) null else SetupError.Unreachable, scanProblem = if (scanned) SetupScanProblem.Unreachable else null) }
    }

    /** [mayFollow]: a scanned http address goes on to https of the same host once by itself (concept 35, 4.2). */
    private suspend fun runCheck(url: HttpUrl, mayFollow: Boolean = true) {
        val expected = expectedKey
        val error = when (val result = probe.probe(url)) {
            is ProbeResult.Found -> {
                if (expected != null && result.info.serverKey != expected) {
                    update { it.copy(busy = false, scanProblem = SetupScanProblem.OtherServer) }
                } else {
                    update { it.copy(busy = false, found = result.info) }
                }
                return
            }
            ProbeResult.Unreachable -> return unreachable()
            ProbeResult.NotSlouchcat -> SetupError.NotSlouchcat
            is ProbeResult.TooOld -> SetupError.TooOld(result.serverVersion, result.required)
            is ProbeResult.RequiresHttps -> {
                val https = ServerAddress.display(result.address)
                if (expected != null && mayFollow && result.address.host == url.host) {
                    update { it.copy(address = https) }
                    return runCheck(result.address, mayFollow = false)
                }
                update { it.copy(busy = false, address = https, error = SetupError.HttpsRequired(https)) }
                return
            }
        }
        update { it.copy(busy = false, error = error) }
    }

    /** «Andere Adresse»: back to the field, the address stays to be edited. */
    fun onChangeAddress() {
        update { it.copy(found = null, error = null, scanProblem = null) }
    }

    /** «Weiter»: store the server and move on; another key under the stored address asks first. */
    fun onNext() {
        val now = _state.value
        val info = now.found ?: return
        if (now.saving || now.keyChange != null) return
        viewModelScope.launch {
            val stored = store.server.first()
            val remembered = stored?.serverKey
            val presented = info.serverKey
            if (stored != null && stored.address == info.address && remembered != null && presented != null && remembered != presented) {
                update { it.copy(keyChange = remembered to presented, ownNetwork = false) }
                return@launch
            }
            save(info)
        }
    }

    fun onOwnNetwork(own: Boolean) = update { it.copy(ownNetwork = own) }

    /** Takes the new key after the statement «Ich bin in meinem eigenen Netz». */
    fun onAcceptKey() {
        val now = _state.value
        val info = now.found ?: return
        if (now.keyChange == null || !now.ownNetwork || now.saving) return
        update { it.copy(keyChange = null) }
        viewModelScope.launch { save(info) }
    }

    fun onDismissKey() = update { it.copy(keyChange = null, ownNetwork = false) }

    private suspend fun save(info: ServerInfo) {
        if (_state.value.saving) return
        update { it.copy(saving = true) }
        run {
            store.save(SavedServer(info.address, info.version, info.userCertificate, info.serverKey))
            Log.i(TAG, "server stored", "version" to info.version, "encrypted" to info.encrypted)
            _done.send(Unit)
        }
    }

    private companion object {
        const val TAG = "setup"
        const val ADDRESS = "address"
        const val INSECURE = "insecureAddress"
        const val EXPECTED_KEY = "expectedKey"
    }
}
