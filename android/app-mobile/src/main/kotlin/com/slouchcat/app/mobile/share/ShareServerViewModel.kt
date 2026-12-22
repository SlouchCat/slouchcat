package com.slouchcat.app.mobile.share

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.map
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.toLoadable
import com.slouchcat.core.session.ServerAddress
import com.slouchcat.core.session.ServerCode
import com.slouchcat.core.session.ServerRepository
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/** An address to hand on; [code] is `null` when it is too long for one or the server names no valid key. */
data class SharedAddress(val address: HttpUrl, val code: String?) {
    val text: String get() = ServerAddress.display(address)
}

/**
 * What the page can show (concept 35, 3.2); a loopback address never counts. [public]: the server's
 * public address. [own]: the one this phone is connected through, only when it differs. Both
 * `null`: there is no address another device could use.
 */
data class SharedServer(val public: SharedAddress?, val own: SharedAddress?, val validKey: Boolean)

data class ShareServerUiState(
    val server: Loadable<SharedServer> = Loadable.Loading,
    /** «Nur hier im Netz» instead of «Überall»; counts only when there is a choice. */
    val localOnly: Boolean = false,
)

/** «Server teilen» (concept 35, 4.1): the parts of the code from `getServerShare`, an older server's from `getHealth`. */
class ShareServerViewModel(private val session: SessionManager, private val server: ServerRepository) : ViewModel() {
    private val _state = MutableStateFlow(ShareServerUiState())
    val state: StateFlow<ShareServerUiState> = _state.asStateFlow()
    private var run: Job? = null

    init {
        load()
    }

    fun load() {
        if (run?.isActive == true) return
        _state.update { it.copy(server = Loadable.Loading) }
        run = viewModelScope.launch {
            val own = session.server
            val loaded = if (own == null) Loadable.Failed(LoadError.Failed) else ask(own).toLoadable()
            _state.update { it.copy(server = loaded) }
        }
    }

    fun onLocalOnly(localOnly: Boolean) = _state.update { it.copy(localOnly = localOnly) }

    private suspend fun ask(own: HttpUrl): ApiResult<SharedServer> = when (val share = server.share(own)) {
        // A server before contract 1.63.0: the stored address and the key every server names.
        ApiResult.NotFound -> when (val health = server.health(own)) {
            ApiResult.NotFound -> ApiResult.Offline
            else -> health.map { shared(own, null, it.serverKey) }
        }
        else -> share.map { shared(own, it.publicUrl, it.serverKey) }
    }

    private fun shared(own: HttpUrl, publicUrl: String?, key: String): SharedServer {
        // A public address of this device only is as good as none, whatever the server has set.
        val public = publicUrl?.let(ServerCode::address)?.takeIf { it.host !in LOOPBACK }
        // The stored address went through ServerAddress.parse at the setup; once more costs nothing and compares alike.
        val here = ServerCode.address(ServerAddress.display(own))?.takeIf { it != public && it.host !in LOOPBACK }
        return SharedServer(
            public = public?.let { SharedAddress(it, ServerCode.encode(it, key)) },
            own = here?.let { SharedAddress(it, ServerCode.encode(it, key)) },
            validKey = ServerCode.isKey(key),
        )
    }

    private companion object {
        val LOOPBACK = setOf("localhost", "127.0.0.1", "::1")
    }
}
