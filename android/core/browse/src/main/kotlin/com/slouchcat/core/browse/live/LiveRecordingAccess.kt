package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRights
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
 * What the active profile may do with recordings (concept 28 stage 5, contract 1.52.0, rule 12):
 * the server says it in `SessionInfo.live`. [rights] holds both flags, `false` until the server said
 * `true` for this profile (a profile change hides every entry at once) and kept as they were when a
 * read fails. A server before 1.52.0 sends neither flag: both stay `false` and the apps show no
 * entry, no ● and no page of recordings (AK-L-292, `docs/dev/VERTRAEGLICHKEIT.md`).
 *
 * One per app graph next to `LiveAccess` (which keeps «Live-TV» and the guide); [refresh] when that
 * one refreshes (the profile's settings changed, the app came back).
 */
class LiveRecordingAccess(
    private val session: SessionManager,
    private val scope: CoroutineScope,
    private val fetch: suspend (HttpUrl) -> ApiResult<SessionInfo>,
) {
    private val _rights = MutableStateFlow(LiveRecordingRights())
    val rights: StateFlow<LiveRecordingRights> = _rights.asStateFlow()

    private var loading: Job? = null

    init {
        scope.launch {
            combine(session.epoch, session.state) { epoch, state -> epoch to (state as? SessionState.Ready)?.profile?.id }
                .distinctUntilChanged()
                .collect { (_, profile) ->
                    _rights.value = LiveRecordingRights()
                    if (profile != null) refresh()
                }
        }
    }

    /** Reads the rights again in the background. */
    fun refresh() {
        loading?.cancel()
        loading = scope.launch { check() }
    }

    /** Reads the rights now; `null` when they could not be read (the shown ones stay). */
    suspend fun check(): LiveRecordingRights? {
        val server = session.server ?: return null
        if (session.state.value !is SessionState.Ready) return null
        val answer = fetch(server) as? ApiResult.Ok ?: return null
        return LiveRecordingRights.of(answer.value.live).also { _rights.value = it }
    }
}

/**
 * The two rights of stage 5 as the server sends them: [recordings] the effective right «Aufnahmen»
 * (LS-08 to LS-12, ●, «Aufnehmen»); [profileRecordings] the primary profile may open «Aufnahmen
 * meiner Profile» (LS-14), also without its own «Live-TV» (A-12). [tv] is the right «Live-TV»: LS-14
 * plays a recording only with it.
 */
data class LiveRecordingRights(
    val tv: Boolean = false,
    val recordings: Boolean = false,
    val profileRecordings: Boolean = false,
) {
    companion object {
        /** The flags of [live]; absent (a server before 1.52.0, no profile) is `false`. */
        fun of(live: LiveRights?): LiveRecordingRights = LiveRecordingRights(
            tv = live?.tv == true,
            recordings = live?.recordings == true,
            profileRecordings = live?.profileRecordings == true,
        )
    }
}
