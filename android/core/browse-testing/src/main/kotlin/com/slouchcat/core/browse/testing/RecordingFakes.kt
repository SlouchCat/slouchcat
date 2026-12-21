package com.slouchcat.core.browse.testing

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingLevel
import com.slouchcat.core.api.generated.models.LiveRecordingList
import com.slouchcat.core.api.generated.models.LiveRecordingMatchHit
import com.slouchcat.core.api.generated.models.LiveRecordingMatchSearch
import com.slouchcat.core.api.generated.models.LiveRecordingMatchSet
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingRuleCreate
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingStorage
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.media.data.RecordingFilter
import com.slouchcat.core.media.data.RecordingOrder
import com.slouchcat.core.media.data.RecordingsRepository
import kotlinx.coroutines.delay
import okhttp3.HttpUrl

/* Test doubles of the TV recordings (concept 32 package 7) for both apps. */

fun liveRecording(
    n: Int,
    state: LiveRecordingState = LiveRecordingState.LiveRecordingStateCompleted,
    canEdit: Boolean = true,
    seriesKey: String? = null,
    channelName: String = "SRF 1",
) = LiveRecording(
    id = "rec-$n",
    kind = if (seriesKey != null) LiveRecordingKind.LiveRecordingKindSeries else LiveRecordingKind.LiveRecordingKindSingle,
    state = state,
    channelName = channelName,
    start = AT,
    end = AT.plusHours(1),
    windowStart = AT.minusMinutes(5),
    windowEnd = AT.plusMinutes(65),
    sizeBytes = 1_000_000L * n,
    missingSeconds = 0,
    seams = 0,
    notRunHere = false,
    canEdit = canEdit,
    channelId = 7,
    seriesKey = seriesKey,
)

fun recordingRule(id: String, seriesKey: String? = null, canEdit: Boolean = true) = LiveRecordingRule(
    id = id,
    channelName = "SRF 1",
    title = "Rule $id",
    createdAt = AT,
    canEdit = canEdit,
    notRunHere = false,
    channelMissing = false,
    limitReached = false,
    resting = false,
    recordings = 0,
    channelId = 7,
    seriesKey = seriesKey,
)

fun recordingStorage(state: LiveRecordingFolderState = LiveRecordingFolderState.LiveRecordingFolderStateOk) =
    LiveRecordingStorage(usedBytes = 10, quotaBytes = 100, availableBytes = 90, level = LiveRecordingLevel.LiveRecordingLevelOk, state = state)

/**
 * The recordings of a fake server: each view is a list, paged by [pageSize] with the index as the
 * cursor; the library honours `q` (in the channel name), the kind (only «All» finds anything else
 * than [byFilter]) and `series`. Every call is in [calls].
 */
class FakeRecordings(
    var storageAnswer: ApiResult<LiveRecordingStorage> = ApiResult.Ok(recordingStorage()),
    val views: MutableMap<LiveRecordingView, MutableList<LiveRecording>> = mutableMapOf(),
    var ruleList: MutableList<LiveRecordingRule> = mutableListOf(),
    var pageSize: Int = 50,
) : RecordingsRepository {
    val calls = mutableListOf<String>()

    /** The library's entries for a kind other than «All». */
    var byFilter: MutableMap<RecordingFilter, List<LiveRecording>> = mutableMapOf()

    /** The single recordings `getLiveRecording` knows. */
    val singles: MutableMap<String, LiveRecording> = mutableMapOf()

    /** Answers by call name (`create`, `createRule`, `stop`, `delete`, `deleteRule`, `setMatch`, `clearMatch`, `searchMatch`, `recording`, `list`). */
    val failures: MutableMap<String, ApiResult<Nothing>> = mutableMapOf()

    /** `create` and `createRule` answer 202 (the profile may not see the order). */
    var hidden = false
    var hits: List<LiveRecordingMatchHit> = emptyList()
    val orders = mutableListOf<Any>()

    /** Every order of `create` as it was sent, also one the server refused; [orders] holds only those it took. */
    val asked = mutableListOf<LiveRecordingCreate>()

    /** Answers of the next call by name, each used once (a refusal and then a second try that passes); before [failures]. */
    val nextFailures: MutableMap<String, ApiResult<Nothing>> = mutableMapOf()

    private fun <T> answer(name: String, detail: String = "", value: () -> T): ApiResult<T> {
        calls += if (detail.isEmpty()) name else "$name $detail"
        nextFailures.remove(name)?.let { return it }
        return failures[name] ?: ApiResult.Ok(value())
    }

    /** Answers of the next `storage` calls, each after its delay (an earlier call that answers late); then [storageAnswer]. */
    val storageQueue = ArrayDeque<Pair<Long, ApiResult<LiveRecordingStorage>>>()

    /** Views whose `list` fails without an answer. */
    val failingViews = mutableSetOf<LiveRecordingView>()

    override suspend fun storage(server: HttpUrl): ApiResult<LiveRecordingStorage> {
        calls += "storage"
        val (wait, answer) = storageQueue.removeFirstOrNull() ?: return storageAnswer
        delay(wait)
        return answer
    }

    /** Answers of the next `list` calls of a view, each after its delay (an earlier call that answers late); then the lists above. */
    val listQueue = ArrayDeque<Triple<LiveRecordingView, Long, ApiResult<LiveRecordingList>>>()

    override suspend fun list(server: HttpUrl, view: LiveRecordingView, cursor: String?, limit: Int, query: String?, filter: RecordingFilter, series: String?): ApiResult<LiveRecordingList> {
        val queued = listQueue.firstOrNull { it.first == view }
        if (queued != null) {
            listQueue.remove(queued)
            calls += "list ${view.value} queued"
            delay(queued.second)
            return queued.third
        }
        return listed(view, cursor, query, filter, series)
    }

    private fun listed(view: LiveRecordingView, cursor: String?, query: String?, filter: RecordingFilter, series: String?): ApiResult<LiveRecordingList> =
        if (view in failingViews) ApiResult.Offline.also { calls += "list ${view.value} failed" } else answer("list", "${view.value} c=$cursor q=$query m=${filter.media?.value} s=$series") {
            var all: List<LiveRecording> = if (filter == RecordingFilter.All) views[view].orEmpty() else byFilter[filter].orEmpty()
            if (series != null) all = all.filter { it.seriesKey == series }
            if (query != null) all = all.filter { it.channelName.contains(query, ignoreCase = true) }
            val from = cursor?.toInt() ?: 0
            val page = all.drop(from).take(pageSize)
            LiveRecordingList(page, all.size, (from + pageSize).takeIf { it < all.size }?.toString())
        }

    override suspend fun recording(server: HttpUrl, id: String): ApiResult<LiveRecording> {
        calls += "recording $id"
        nextFailures.remove("recording")?.let { return it }
        failures["recording"]?.let { return it }
        return singles[id]?.let { ApiResult.Ok(it) } ?: ApiResult.NotFound
    }

    override suspend fun rules(server: HttpUrl) = answer("rules") { ruleList.toList() }

    override suspend fun create(server: HttpUrl, order: LiveRecordingCreate): ApiResult<RecordingOrder<LiveRecording>> {
        asked += order
        return answer("create", "${order.channelId} instant=${order.instant == true}") {
            orders += order
            if (hidden) RecordingOrder.Hidden else RecordingOrder.Seen(liveRecording(99, LiveRecordingState.LiveRecordingStatePlanned))
        }
    }

    override suspend fun createRule(server: HttpUrl, order: LiveRecordingRuleCreate) = answer("createRule", "${order.channelId}") {
        orders += order
        if (hidden) RecordingOrder.Hidden else RecordingOrder.Seen(recordingRule("rule-new"))
    }

    override suspend fun stop(server: HttpUrl, id: String) = answer("stop", id) { }

    override suspend fun delete(server: HttpUrl, id: String) = answer("delete", id) {
        views.values.forEach { list -> list.removeAll { it.id == id } }
        singles.remove(id)
        Unit
    }

    override suspend fun deleteRule(server: HttpUrl, id: String) = answer("deleteRule", id) {
        ruleList.removeAll { it.id == id }
        Unit
    }

    override suspend fun searchMatch(server: HttpUrl, id: String, search: LiveRecordingMatchSearch) = answer("searchMatch", "$id ${search.query} ${search.year}") { hits }

    /** How long `setMatch` takes to answer (a slow server: a second OK meanwhile). */
    var matchWait: Long = 0

    override suspend fun setMatch(server: HttpUrl, id: String, match: LiveRecordingMatchSet): ApiResult<Unit> {
        val result = answer("setMatch", "$id ${match.media.value} ${match.tmdbId} ${match.season} ${match.episode}") { }
        if (matchWait > 0) delay(matchWait)
        return result
    }

    override suspend fun clearMatch(server: HttpUrl, id: String) = answer("clearMatch", id) { }
}
