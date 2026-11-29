package com.slouchcat.core.media

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.SessionInfo
import com.slouchcat.core.session.SessionManager
import com.slouchcat.core.session.SessionState
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/**
 * Whether the active profile has the right «Live-TV» (concept 28 `14` 0, Grundsatz 1; rule 12): the
 * server says it in `SessionInfo.live.tv` (account and profile both allow it). Without it the apps
 * show no entry, no page and no hint. [tv] is `false` until the server said `true` for this profile
 * (a profile change hides the entry at once), and stays as it was when a read fails.
 *
 * One per app graph; [refresh] after the profile's settings changed or the app came back.
 */
class LiveAccess(
    private val session: SessionManager,
    private val scope: CoroutineScope,
    private val fetch: suspend (HttpUrl) -> ApiResult<SessionInfo>,
) {
    private val _tv = MutableStateFlow(false)
    val tv: StateFlow<Boolean> = _tv.asStateFlow()

    private var loading: Job? = null

    init {
        scope.launch {
            combine(session.epoch, session.state) { epoch, state -> epoch to (state as? SessionState.Ready)?.profile?.id }
                .distinctUntilChanged()
                .collect { (_, profile) ->
                    _tv.value = false
                    if (profile != null) refresh()
                }
        }
    }

    /** Reads the right again in the background. */
    fun refresh() {
        loading?.cancel()
        loading = scope.launch { check() }
    }

    /** Reads the right now: `true` or `false` as the server says it, `null` when it could not be read. */
    suspend fun check(): Boolean? {
        val server = session.server ?: return null
        if (session.state.value !is SessionState.Ready) return null
        return when (val answer = fetch(server)) {
            is ApiResult.Ok -> (answer.value.live?.tv == true).also { _tv.value = it }
            else -> null
        }
    }
}
