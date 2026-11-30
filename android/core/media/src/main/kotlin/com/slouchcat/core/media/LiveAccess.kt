package com.slouchcat.core.media

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.SessionInfo
import com.slouchcat.core.media.data.knowsGuide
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
 * [guide]: the server has the programme guide (contract 1.49.0: `LiveHome.epgAvailable` is there,
 * read through [home] once the right is there); `false` on an older server, without the right and
 * while unknown, so an app shows no guide, no reminders and no key GUIDE there
 * (`docs/dev/VERTRAEGLICHKEIT.md`). Without [home] it stays `false`.
 *
 * One per app graph; [refresh] after the profile's settings changed or the app came back.
 */
class LiveAccess(
    private val session: SessionManager,
    private val scope: CoroutineScope,
    private val home: (suspend (HttpUrl) -> ApiResult<LiveHome>)?,
    private val fetch: suspend (HttpUrl) -> ApiResult<SessionInfo>,
) {
    /** Without the guide (stage 1a and 1b): [guide] stays `false`. */
    constructor(session: SessionManager, scope: CoroutineScope, fetch: suspend (HttpUrl) -> ApiResult<SessionInfo>) : this(session, scope, null, fetch)

    private val _tv = MutableStateFlow(false)
    val tv: StateFlow<Boolean> = _tv.asStateFlow()

    private val _guide = MutableStateFlow(false)
    val guide: StateFlow<Boolean> = _guide.asStateFlow()

    private var loading: Job? = null

    init {
        scope.launch {
            combine(session.epoch, session.state) { epoch, state -> epoch to (state as? SessionState.Ready)?.profile?.id }
                .distinctUntilChanged()
                .collect { (_, profile) ->
                    _tv.value = false
                    _guide.value = false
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
            is ApiResult.Ok -> (answer.value.live?.tv == true).also {
                _tv.value = it
                if (!it) _guide.value = false else if (!_guide.value) checkGuide(server)
            }
            else -> null
        }
    }

    private suspend fun checkGuide(server: HttpUrl) {
        val read = home ?: return
        // A failed read keeps what was known; the next refresh asks again.
        (read(server) as? ApiResult.Ok)?.let { _guide.value = it.value.knowsGuide && _tv.value }
    }
}
