package com.slouchcat.core.media.data

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.infrastructure.ClientError
import com.slouchcat.core.api.generated.infrastructure.ClientException
import com.slouchcat.core.api.generated.infrastructure.ServerError
import com.slouchcat.core.api.generated.infrastructure.ServerException
import com.slouchcat.core.api.generated.infrastructure.Success
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleCreate
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRulePage
import com.slouchcat.core.api.generated.models.LiveRulePreview
import com.slouchcat.core.api.generated.models.LiveRuleUpdate
import okhttp3.Call
import okhttp3.HttpUrl

/** What `deleteLiveRecordingRule` does with the recordings of the rule (LD-06, `08` 2.5): keep them, or delete them as well. */
enum class LiveRuleEnd(val api: LiveApi.RecordingsDeleteLiveRecordingRule) {
    Keep(LiveApi.RecordingsDeleteLiveRecordingRule.KEEP),
    Delete(LiveApi.RecordingsDeleteLiveRecordingRule.DELETE),
}

/** The answer of `createLiveRecordingRule`: the rule, and [existed] when the server answered 200 with the same rule that was there already (RD-10). */
data class LiveRuleCreated(val rule: LiveRule, val existed: Boolean)

/**
 * The series and recurring recordings of live TV (concept 28 stage 6, contract 1.53.0, `08` 2.5;
 * web `features/live/rules/api.ts`). Every operation answers 404 without the effective right
 * «Aufnahmen», and so does a server before 1.53.0, which knows none of them: the pages then show no
 * rule (AK-L-292, `docs/dev/VERTRAEGLICHKEIT.md`). What a profile may do with a rule is its
 * `actions` (rule 12); the primary profile reads the rules of its profiles with an age limit only.
 */
interface LiveRuleRepository {
    /** `listLiveRecordingRules`: one page of the rules of [kind]; [profileId] for LS-14 (read only). */
    suspend fun list(server: HttpUrl, kind: LiveRuleKind, offset: Int, limit: Int, profileId: Long? = null): ApiResult<LiveRulePage>

    /** `getLiveRecordingRule` with its next appointments and the airings it skips (LS-11 opened, LS-14). */
    suspend fun get(server: HttpUrl, id: String): ApiResult<LiveRule>

    /** `previewLiveRecordingRule`: what [create] would plan; with [ruleId] the preview of a change of that rule. Stores nothing. */
    suspend fun preview(server: HttpUrl, create: LiveRuleCreate, ruleId: String? = null): ApiResult<LiveRulePreview>

    /** `createLiveRecordingRule`: idempotent (200 with the existing rule, [LiveRuleCreated.existed]). */
    suspend fun create(server: HttpUrl, create: LiveRuleCreate): ApiResult<LiveRuleCreated>

    /** `updateLiveRecordingRule` with the `updatedAt` the page saw; another one is 409 `live_conflict` (`changed`), an equal rule 409 (`rule_exists`). */
    suspend fun update(server: HttpUrl, id: String, update: LiveRuleUpdate): ApiResult<LiveRule>

    /** `deleteLiveRecordingRule`: ends the rule; its recordings stay or go ([recordings]). */
    suspend fun end(server: HttpUrl, id: String, recordings: LiveRuleEnd): ApiResult<Unit>

    /** `clearLiveRuleEpisodes`: «Gedächtnis leeren» of a series (`11` 2.4). */
    suspend fun clearEpisodes(server: HttpUrl, id: String): ApiResult<Unit>

    /** `deleteLiveRecording?skip=true`: leaves out one appointment of a rule; it does not come back (LD-06, Z-7). */
    suspend fun skip(server: HttpUrl, recordingId: String): ApiResult<Unit>
}

/** [LiveRuleRepository] over the generated client and the shared HTTP client of the app. */
class ApiLiveRuleRepository(private val api: ApiCaller, private val http: Call.Factory) : LiveRuleRepository {
    private fun live(server: HttpUrl) = SlouchcatApi.create(::LiveApi, server, http)

    override suspend fun list(server: HttpUrl, kind: LiveRuleKind, offset: Int, limit: Int, profileId: Long?) = api.call(TAG) {
        live(server).listLiveRecordingRules(kind = kind, profileId = profileId, offset = offset.coerceAtLeast(0), limit = limit.coerceIn(1, MAX_LIMIT))
    }

    override suspend fun get(server: HttpUrl, id: String) = api.call(TAG) { live(server).getLiveRecordingRule(id) }

    override suspend fun preview(server: HttpUrl, create: LiveRuleCreate, ruleId: String?) = api.call(TAG) { live(server).previewLiveRecordingRule(create, ruleId) }

    override suspend fun create(server: HttpUrl, create: LiveRuleCreate) = api.call(TAG) {
        // The status tells a new rule (201) from the one that was there (200); the generated call hides it.
        when (val answer = live(server).createLiveRecordingRuleWithHttpInfo(create)) {
            is Success<*> -> (answer.data as LiveRule?)?.let { LiveRuleCreated(it, existed = answer.statusCode == HTTP_OK) }
            is ClientError<*> -> throw ClientException("Client error : ${answer.statusCode} ${answer.message.orEmpty()}", answer.statusCode, answer)
            is ServerError<*> -> throw ServerException("Server error : ${answer.statusCode} ${answer.message.orEmpty()}", answer.statusCode, answer)
            else -> throw UnsupportedOperationException("Client does not support ${answer.responseType} responses.")
        }
    }

    override suspend fun update(server: HttpUrl, id: String, update: LiveRuleUpdate) = api.call(TAG) { live(server).updateLiveRecordingRule(id, update) }

    override suspend fun end(server: HttpUrl, id: String, recordings: LiveRuleEnd) = api.call(TAG) { live(server).deleteLiveRecordingRule(id, recordings.api) }

    override suspend fun clearEpisodes(server: HttpUrl, id: String) = api.call(TAG) { live(server).clearLiveRuleEpisodes(id) }

    override suspend fun skip(server: HttpUrl, recordingId: String) = api.call(TAG) { live(server).deleteLiveRecording(recordingId, skip = true) }

    companion object {
        private const val TAG = "live-rules"
        private const val HTTP_OK = 200

        /** The server's upper bound of a page of rules. */
        const val MAX_LIMIT = 100
    }
}
