package com.slouchcat.core.media.data

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingList
import com.slouchcat.core.api.generated.models.LiveRecordingListMedia
import com.slouchcat.core.api.generated.models.LiveRecordingMatchHit
import com.slouchcat.core.api.generated.models.LiveRecordingMatchSearch
import com.slouchcat.core.api.generated.models.LiveRecordingMatchSet
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingRuleCreate
import com.slouchcat.core.api.generated.models.LiveRecordingStorage
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.api.map
import okhttp3.Call
import okhttp3.HttpUrl

/** The filter of «Fertig» (E-M3): all, films, series, programmes without a match. */
enum class RecordingFilter(val media: LiveRecordingListMedia?) {
    All(null),
    Movies(LiveRecordingListMedia.LiveRecordingListMediaMovie),
    Shows(LiveRecordingListMedia.LiveRecordingListMediaShow),
    Programmes(LiveRecordingListMedia.LiveRecordingListMediaProgramme),
}

/**
 * The answer of an order (`createLiveRecording`, `createLiveRecordingRule`): 201 or 200 with what
 * the profile sees, or 202 without content when the order stands but the profile may not see it
 * (concept 32, 9.3).
 */
sealed interface RecordingOrder<out T> {
    data class Seen<T>(val value: T) : RecordingOrder<T>

    data object Hidden : RecordingOrder<Nothing>
}

/**
 * The TV recordings of the account as the active profile sees them (concept 32, sections 7 to 10
 * and 13.1; package 7 step A): the storage of the account, the three views with cursor, search and
 * kind, one recording, the series rules, the orders and changes a viewer may make, the correction
 * of the metadata. Shared by both apps. Rule 12: the server decides what the profile sees (404) and
 * may change (`canEdit`, 403 `recording_not_yours`); the app shows it. The playback has its own seam
 * in `core:player` (`LiveRecordingCalls`).
 */
interface RecordingsRepository {
    /** `getLiveRecordingStorage`: 404 without the TV right. */
    suspend fun storage(server: HttpUrl): ApiResult<LiveRecordingStorage>

    /**
     * One page of [view] (`listLiveRecordings`). [query] (2 to 100 characters) and [filter] only for
     * [LiveRecordingView.LiveRecordingViewLibrary] without [series]; [cursor] belongs to the same view and filters.
     */
    suspend fun list(
        server: HttpUrl,
        view: LiveRecordingView,
        cursor: String? = null,
        limit: Int = PAGE,
        query: String? = null,
        filter: RecordingFilter = RecordingFilter.All,
        series: String? = null,
    ): ApiResult<LiveRecordingList>

    suspend fun recording(server: HttpUrl, id: String): ApiResult<LiveRecording>

    suspend fun rules(server: HttpUrl): ApiResult<List<LiveRecordingRule>>

    /** 409 `programme_changed`, `recording_storage_unavailable`, `recording_quota_reached`, `sandbox`; 422 are [ApiResult.Failed]. */
    suspend fun create(server: HttpUrl, order: LiveRecordingCreate): ApiResult<RecordingOrder<LiveRecording>>

    suspend fun createRule(server: HttpUrl, order: LiveRecordingRuleCreate): ApiResult<RecordingOrder<LiveRecordingRule>>

    /** Cancel a planned or waiting recording, end a running one (`stopLiveRecording`). */
    suspend fun stop(server: HttpUrl, id: String): ApiResult<Unit>

    suspend fun delete(server: HttpUrl, id: String): ApiResult<Unit>

    suspend fun deleteRule(server: HttpUrl, id: String): ApiResult<Unit>

    suspend fun searchMatch(server: HttpUrl, id: String, search: LiveRecordingMatchSearch): ApiResult<List<LiveRecordingMatchHit>>

    suspend fun setMatch(server: HttpUrl, id: String, match: LiveRecordingMatchSet): ApiResult<Unit>

    suspend fun clearMatch(server: HttpUrl, id: String): ApiResult<Unit>

    companion object {
        /** Entries per page: the default of `listLiveRecordings`. */
        const val PAGE = 50
    }
}

/**
 * Whether the profile has recordings at all (L-2): the TV right and a recording folder. `false` for
 * 404 (no TV right), a folder that is not set (`unset`) and no answer; the shell asks once per
 * session epoch, as it asks `getSession` for «Fernsehen».
 */
suspend fun RecordingsRepository.available(server: HttpUrl): Boolean =
    (storage(server) as? ApiResult.Ok)?.value?.state.let { it != null && it != LiveRecordingFolderState.LiveRecordingFolderStateUnset }

class ApiRecordingsRepository(private val api: ApiCaller, private val http: Call.Factory) : RecordingsRepository {
    private fun live(server: HttpUrl) = SlouchcatApi.create(::LiveApi, server, http)

    override suspend fun storage(server: HttpUrl) = api.call(TAG) { live(server).getLiveRecordingStorage() }

    override suspend fun list(server: HttpUrl, view: LiveRecordingView, cursor: String?, limit: Int, query: String?, filter: RecordingFilter, series: String?) =
        api.call(TAG) { live(server).listLiveRecordings(view, query, filter.media, series, cursor, limit) }

    override suspend fun recording(server: HttpUrl, id: String) = api.call(TAG) { live(server).getLiveRecording(id) }

    override suspend fun rules(server: HttpUrl) = api.call(TAG) { live(server).listLiveRecordingRules() }.map { it.items }

    override suspend fun create(server: HttpUrl, order: LiveRecordingCreate): ApiResult<RecordingOrder<LiveRecording>> =
        api.call(TAG) { live(server).createLiveRecording(order)?.let { RecordingOrder.Seen(it) } ?: RecordingOrder.Hidden }

    override suspend fun createRule(server: HttpUrl, order: LiveRecordingRuleCreate): ApiResult<RecordingOrder<LiveRecordingRule>> =
        api.call(TAG) { live(server).createLiveRecordingRule(order)?.let { RecordingOrder.Seen(it) } ?: RecordingOrder.Hidden }

    override suspend fun stop(server: HttpUrl, id: String) = api.call(TAG) { live(server).stopLiveRecording(id) }

    override suspend fun delete(server: HttpUrl, id: String) = api.call(TAG) { live(server).deleteLiveRecording(id) }

    override suspend fun deleteRule(server: HttpUrl, id: String) = api.call(TAG) { live(server).deleteLiveRecordingRule(id) }

    override suspend fun searchMatch(server: HttpUrl, id: String, search: LiveRecordingMatchSearch) =
        api.call(TAG) { live(server).searchLiveRecordingMatch(id, search) }.map { it.items }

    override suspend fun setMatch(server: HttpUrl, id: String, match: LiveRecordingMatchSet) = api.call(TAG) { live(server).setLiveRecordingMatch(id, match) }

    override suspend fun clearMatch(server: HttpUrl, id: String) = api.call(TAG) { live(server).clearLiveRecordingMatch(id) }

    private companion object {
        const val TAG = "recordings"
    }
}
