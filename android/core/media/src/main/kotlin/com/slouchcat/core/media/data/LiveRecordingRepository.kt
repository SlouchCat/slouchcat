package com.slouchcat.core.media.data

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.apis.ProfilesApi
import com.slouchcat.core.api.generated.models.LiveProfileRecordingsPage
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingCreated
import com.slouchcat.core.api.generated.models.LiveRecordingIds
import com.slouchcat.core.api.generated.models.LiveRecordingPage
import com.slouchcat.core.api.generated.models.LiveRecordingPreview
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUpdate
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRecordingWarningPage
import com.slouchcat.core.api.generated.models.LiveRecordingsDeleted
import com.slouchcat.core.api.generated.models.ProfileLiveUsage
import okhttp3.Call
import okhttp3.HttpUrl

/** Which list of `listLiveRecordings` (contract 1.52.0): the recordings (LS-08, LS-14) or the appointments (LS-11). */
enum class LiveRecordingView(val api: LiveApi.ViewListLiveRecordings) {
    Library(LiveApi.ViewListLiveRecordings.LIBRARY),
    Upcoming(LiveApi.ViewListLiveRecordings.UPCOMING),
}

/** The orders of LS-08 «Sortierung» (`14` 3.8): newest, oldest, channel, title, size, expiring first. */
enum class LiveRecordingSort(val api: LiveApi.SortListLiveRecordings) {
    Newest(LiveApi.SortListLiveRecordings.NEWEST),
    Oldest(LiveApi.SortListLiveRecordings.OLDEST),
    Channel(LiveApi.SortListLiveRecordings.CHANNEL),
    Title(LiveApi.SortListLiveRecordings.TITLE),
    Size(LiveApi.SortListLiveRecordings.SIZE),
    Expiring(LiveApi.SortListLiveRecordings.EXPIRING),
}

/**
 * One request of `listLiveRecordings`: the view, the states, another profile's (LS-14, `profileId`),
 * the order; since contract 1.53.0 the recordings of one rule ([ruleId], the stack of LS-08).
 */
data class LiveRecordingQuery(
    val view: LiveRecordingView = LiveRecordingView.Library,
    val states: List<LiveRecordingState> = emptyList(),
    val profileId: Long? = null,
    val sort: LiveRecordingSort = LiveRecordingSort.Newest,
    val ruleId: String? = null,
)

/**
 * The private recordings of live TV (concept 28 stage 5, contract 1.52.0, `08` 2.4, 2.10, 2.11;
 * web `features/live/recordings/api.ts`). Every operation answers 404 without the effective right
 * «Aufnahmen» (rule 12: the server decides, never 403); the primary profile reaches the recordings
 * of its profiles with an age limit also without its own «Live-TV» (A-12). A server before 1.52.0
 * knows none of them: the apps never ask it, because `SessionInfo.live.recordings` is absent there
 * (`LiveRecordingAccess` of `:core:browse`, AK-L-292). What a profile may do with a row is its `actions`.
 */
interface LiveRecordingRepository {
    /** `listLiveRecordings`: one page of [query]. */
    suspend fun list(server: HttpUrl, query: LiveRecordingQuery, offset: Int, limit: Int): ApiResult<LiveRecordingPage>

    /** `getLiveRecordingUsage`: the storage of the account as the profile sees it; [profileId] for LS-14. */
    suspend fun usage(server: HttpUrl, profileId: Long? = null): ApiResult<LiveRecordingUsage>

    /** `previewLiveRecording`: times, expected size and warnings; stores nothing. */
    suspend fun preview(server: HttpUrl, create: LiveRecordingCreate): ApiResult<LiveRecordingPreview>

    /** `createLiveRecording`: idempotent (200 with the existing row for the same programme). */
    suspend fun create(server: HttpUrl, create: LiveRecordingCreate): ApiResult<LiveRecordingCreated>

    /** `getLiveRecording` with gaps, tracks and origin (LS-09). */
    suspend fun get(server: HttpUrl, id: String): ApiResult<LiveRecording>

    /** `updateLiveRecording`: with the `rev` the page saw; another one is 409 `live_conflict` (`changed`). */
    suspend fun update(server: HttpUrl, id: String, update: LiveRecordingUpdate): ApiResult<LiveRecording>

    /** `stopLiveRecording`: ends a running recording and keeps it. */
    suspend fun stop(server: HttpUrl, id: String): ApiResult<LiveRecording>

    /** `deleteLiveRecording`: a recording or an appointment; a running one is 409 `live_conflict` (`running`). */
    suspend fun delete(server: HttpUrl, id: String): ApiResult<Unit>

    /** `deleteLiveRecordings`: the chosen ones; running ones come back as skipped. */
    suspend fun deleteAll(server: HttpUrl, ids: List<String>): ApiResult<LiveRecordingsDeleted>

    /** `listLiveRecordingWarnings`: the conflicts and notes of the own appointments (LS-12). */
    suspend fun warnings(server: HttpUrl): ApiResult<LiveRecordingWarningPage>

    /** `listProfileLiveRecordings`: the profiles with an age limit and their recordings (LS-14, primary profile). */
    suspend fun profiles(server: HttpUrl, offset: Int, limit: Int): ApiResult<LiveProfileRecordingsPage>

    /** `getProfileLiveUsage`: number and size of a profile's recordings, for the delete dialog of the profile. */
    suspend fun profileUsage(server: HttpUrl, profileId: Long): ApiResult<ProfileLiveUsage>
}

/** [LiveRecordingRepository] over the generated client and the shared HTTP client of the app. */
class ApiLiveRecordingRepository(private val api: ApiCaller, private val http: Call.Factory) : LiveRecordingRepository {
    private fun live(server: HttpUrl) = SlouchcatApi.create(::LiveApi, server, http)

    override suspend fun list(server: HttpUrl, query: LiveRecordingQuery, offset: Int, limit: Int) = api.call(TAG) {
        live(server).listLiveRecordings(
            view = query.view.api,
            state = query.states.takeIf { it.isNotEmpty() },
            ruleId = query.ruleId,
            profileId = query.profileId,
            sort = query.sort.api,
            offset = offset.coerceAtLeast(0),
            limit = limit.coerceIn(1, MAX_LIMIT),
        )
    }

    override suspend fun usage(server: HttpUrl, profileId: Long?) = api.call(TAG) { live(server).getLiveRecordingUsage(profileId) }

    override suspend fun preview(server: HttpUrl, create: LiveRecordingCreate) = api.call(TAG) { live(server).previewLiveRecording(create) }

    override suspend fun create(server: HttpUrl, create: LiveRecordingCreate) = api.call(TAG) { live(server).createLiveRecording(create) }

    override suspend fun get(server: HttpUrl, id: String) = api.call(TAG) { live(server).getLiveRecording(id) }

    override suspend fun update(server: HttpUrl, id: String, update: LiveRecordingUpdate) = api.call(TAG) { live(server).updateLiveRecording(id, update) }

    override suspend fun stop(server: HttpUrl, id: String) = api.call(TAG) { live(server).stopLiveRecording(id) }

    override suspend fun delete(server: HttpUrl, id: String) = api.call(TAG) { live(server).deleteLiveRecording(id) }

    override suspend fun deleteAll(server: HttpUrl, ids: List<String>) = api.call(TAG) { live(server).deleteLiveRecordings(LiveRecordingIds(ids.distinct())) }

    override suspend fun warnings(server: HttpUrl) = api.call(TAG) { live(server).listLiveRecordingWarnings() }

    override suspend fun profiles(server: HttpUrl, offset: Int, limit: Int) = api.call(TAG) {
        live(server).listProfileLiveRecordings(offset.coerceAtLeast(0), limit.coerceIn(1, MAX_LIMIT))
    }

    override suspend fun profileUsage(server: HttpUrl, profileId: Long) = api.call(TAG) {
        SlouchcatApi.create(::ProfilesApi, server, http).getProfileLiveUsage(profileId)
    }

    companion object {
        private const val TAG = "live-recordings"

        /** The server's upper bound of a page of recordings. */
        const val MAX_LIMIT = 100
    }
}
