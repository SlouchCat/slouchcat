package com.slouchcat.core.browse.testing

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.InvitationPreviewLibrariesInner
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleActions
import com.slouchcat.core.api.generated.models.LiveRuleCounts
import com.slouchcat.core.api.generated.models.LiveRuleCreate
import com.slouchcat.core.api.generated.models.LiveRuleEpisode
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleOwnedByOtherProfile
import com.slouchcat.core.api.generated.models.LiveRulePage
import com.slouchcat.core.api.generated.models.LiveRulePreview
import com.slouchcat.core.api.generated.models.LiveRulePreviewItem
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.api.generated.models.LiveRuleState
import com.slouchcat.core.api.generated.models.LiveRuleUpdate
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.media.data.LiveRuleCreated
import com.slouchcat.core.media.data.LiveRuleEnd
import com.slouchcat.core.media.data.LiveRuleRepository
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import okhttp3.HttpUrl

/*
 * The fakes of the series and recurring recordings (concept 28 stage 6, contract 1.53.0) for the
 * ViewModel and screen tests of both apps: rules with invented names («Testserie Beta» on
 * «Testsender 1», never a real programme), a repository over a list in memory that answers like
 * the server (404 for what the profile does not see, 200 with the same rule, 409 with another
 * `updatedAt`, read only rules of other profiles), and an optional [FakeLiveRecordings] whose
 * appointments of a rule are left out or go with the rule.
 */

private const val MINUTE = 60_000L

/** The actions of an own rule. */
fun ruleActions(edit: Boolean = true, delete: Boolean = true, clearEpisodes: Boolean = true) = LiveRuleActions(edit = edit, delete = delete, clearEpisodes = clearEpisodes)

/** The actions of a rule of another profile (LS-14, read only). */
fun readOnlyRuleActions() = ruleActions(edit = false, delete = false, clearEpisodes = false)

/**
 * A rule of the tests: a series «Testserie [id]» on «Testsender [channelId]» (or on all channels),
 * or a recurring rule from [startLocal] for [durationMinutes] on [weekdays].
 */
fun testRule(
    id: String,
    kind: LiveRuleKind = LiveRuleKind.SERIES,
    name: String = if (kind == LiveRuleKind.RECURRING) "Testzeit $id" else "Testserie $id",
    channelId: Long? = 1,
    allChannels: Boolean = false,
    state: LiveRuleState = LiveRuleState.ACTIVE,
    actions: LiveRuleActions = ruleActions(clearEpisodes = kind == LiveRuleKind.SERIES),
    weekdays: List<Int>? = if (kind == LiveRuleKind.RECURRING) listOf(1, 2, 3, 4, 5) else null,
    startLocal: String? = if (kind == LiveRuleKind.RECURRING) "19:30" else null,
    durationMinutes: Int? = if (kind == LiveRuleKind.RECURRING) 25 else null,
    windowFrom: String? = null,
    windowTo: String? = null,
    firstRunOnly: Boolean? = null,
    keepLast: Int? = null,
    preMinutes: Int = if (kind == LiveRuleKind.RECURRING) 0 else 2,
    postMinutes: Int = if (kind == LiveRuleKind.RECURRING) 0 else 10,
    retentionDays: LiveRule.RetentionDays? = null,
    scheduled: Int = 1,
    recordings: Int = 0,
    bytes: Long = recordings * 1_000_000_000L,
    episodesDetectable: Boolean = true,
    firstRunDetectable: Boolean = true,
    limitReached: Boolean = false,
    upcoming: List<LiveRecordingBrief>? = null,
    skipped: List<LiveRuleSkipped>? = null,
    owner: LiveRuleOwnedByOtherProfile? = null,
    updatedAt: Long = 1,
) = LiveRule(
    id = id,
    kind = kind,
    name = name,
    state = state,
    updatedAt = updatedAt,
    actions = actions,
    allChannels = allChannels,
    preMinutes = preMinutes,
    postMinutes = postMinutes,
    tz = "Europe/Zurich",
    episodesDetectable = episodesDetectable,
    firstRunDetectable = firstRunDetectable,
    limitReached = limitReached,
    counts = LiveRuleCounts(scheduled = scheduled, recordings = recordings, bytes = bytes),
    channelId = if (allChannels) null else channelId,
    channelName = if (allChannels) null else channelId?.let { "Testsender $it" },
    startLocal = startLocal,
    durationMinutes = durationMinutes,
    weekdays = weekdays,
    windowFrom = windowFrom,
    windowTo = windowTo,
    firstRunOnly = firstRunOnly,
    keepLast = keepLast,
    retentionDays = retentionDays,
    upcoming = upcoming,
    skipped = skipped,
    ownedByOtherProfile = owner,
)

/** An airing a rule skips, with its [reason] and the episode «S2 F5». */
fun testSkipped(programme: LiveProgrammeBrief, reason: LiveRuleSkipped.Reason, channelId: Long = 1, episode: String? = "S2 F5") =
    LiveRuleSkipped(programme = programme, channelName = "Testsender $channelId", reason = reason, channelId = channelId, episode = episode?.let { LiveRuleEpisode(it, reliable = true) })

/** A 422 `validation_failed` with one entry of `errors` ([field], [code]), e.g. `too_many_rules`. */
fun fieldRefusal(field: String, code: String) = ApiResult.Failed(422, "validation_failed").also { failed ->
    failed.problem = JsonObject(
        mapOf(
            "code" to JsonPrimitive("validation_failed"),
            "errors" to JsonArray(listOf(JsonObject(mapOf("field" to JsonPrimitive(field), "code" to JsonPrimitive(code))))),
        ),
    )
}

/**
 * The rules of one profile in memory, answered as the server does; [now] is the server's clock.
 * [refuse] answers every call with it (404 without the right, or a server before 1.53.0),
 * [refuseWrites] every change, [refuseCreate] and [refuseUpdate] only those. [recordings] holds the
 * appointments and recordings of the rules (`ruleId`), when a test needs them.
 */
class FakeLiveRules(
    var rules: MutableList<LiveRule> = mutableListOf(),
    var recordings: FakeLiveRecordings? = null,
    var now: Long = 0L,
) : LiveRuleRepository {
    val calls = mutableListOf<String>()
    val creates = mutableListOf<LiveRuleCreate>()
    val previews = mutableListOf<Pair<LiveRuleCreate, String?>>()
    val updates = mutableListOf<Pair<String, LiveRuleUpdate>>()
    val ends = mutableListOf<Pair<String, LiveRuleEnd>>()
    var refuse: ApiResult<Nothing>? = null
    var refuseWrites: ApiResult<Nothing>? = null
    var refuseCreate: ApiResult<Nothing>? = null
    var refuseUpdate: ApiResult<Nothing>? = null
    var refusePreview: ApiResult<Nothing>? = null

    /** The rules of other profiles (LS-14), by profile id; the server answers them read only. */
    var profileRules: MutableMap<Long, MutableList<LiveRule>> = mutableMapOf()

    /** What a preview says beside its appointment: the warnings, the detection, the found channels. */
    var previewWarnings: List<LiveWarning> = emptyList()
    var previewSkipped: List<LiveRuleSkipped> = emptyList()
    var episodesDetectable = true
    var firstRunDetectable = true
    var channels: List<String> = listOf("Testsender 1")

    /** The title of a new series by `programmeRef` (the server takes it from the programme). */
    var titles: MutableMap<String, String> = mutableMapOf()
    private var next = 1

    private fun all() = rules + profileRules.values.flatten()

    private fun find(id: String) = all().firstOrNull { it.id == id }

    override suspend fun list(server: HttpUrl, kind: LiveRuleKind, offset: Int, limit: Int, profileId: Long?): ApiResult<LiveRulePage> {
        calls += "list:${kind.value}:${profileId ?: ""}"
        refuse?.let { return it }
        val source = if (profileId == null) rules else profileRules[profileId] ?: return ApiResult.NotFound
        val chosen = source.filter { it.kind == kind }
        // The list carries neither the next appointments nor the skipped airings (`08` 2.5).
        return ApiResult.Ok(LiveRulePage(chosen.drop(offset).take(limit).map { it.copy(upcoming = null, skipped = null) }, chosen.size, offset))
    }

    override suspend fun get(server: HttpUrl, id: String): ApiResult<LiveRule> {
        calls += "get:$id"
        refuse?.let { return it }
        return find(id)?.let { ApiResult.Ok(it) } ?: ApiResult.NotFound
    }

    override suspend fun preview(server: HttpUrl, create: LiveRuleCreate, ruleId: String?): ApiResult<LiveRulePreview> {
        calls += "preview:${create.kind.value}:${ruleId ?: ""}"
        previews += create to ruleId
        refuse?.let { return it }
        refusePreview?.let { return it }
        if (ruleId != null && rules.none { it.id == ruleId }) return ApiResult.NotFound
        val start = now + 60 * MINUTE
        val title = create.name ?: create.programmeRef?.let { titles[it] } ?: ruleId?.let { find(it)?.name } ?: "Testsendung neu"
        val item = LiveRulePreviewItem(start = start, end = start + (create.durationMinutes ?: 45) * MINUTE, channelName = "Testsender ${create.channelId ?: 1}", title = title, channelId = create.channelId ?: 1)
        val held = ruleId?.let { find(it) }?.counts?.recordings ?: 0
        val drops = if (ruleId != null && create.keepLast != null && held > create.keepLast!!) held - create.keepLast!! else null
        return ApiResult.Ok(
            LiveRulePreview(
                upcoming = listOf(item),
                skipped = previewSkipped,
                channels = channels.mapIndexed { index, name -> InvitationPreviewLibrariesInner(index + 1L, name) },
                episodesDetectable = episodesDetectable,
                firstRunDetectable = firstRunDetectable,
                limitReached = false,
                warnings = previewWarnings,
                dropsOnKeepLast = drops,
            ),
        )
    }

    private fun same(rule: LiveRule, create: LiveRuleCreate): Boolean = rule.kind == create.kind && when (create.kind) {
        LiveRuleKind.SERIES -> rule.name == (create.programmeRef?.let { titles[it] } ?: "Testsendung neu") && rule.allChannels == (create.allChannels == true)
        else -> rule.channelId == create.channelId && rule.startLocal == create.startLocal && rule.weekdays.orEmpty().toSet() == create.weekdays.orEmpty()
    }

    override suspend fun create(server: HttpUrl, create: LiveRuleCreate): ApiResult<LiveRuleCreated> {
        calls += "create:${create.kind.value}"
        creates += create
        refuse?.let { return it }
        refuseWrites?.let { return it }
        refuseCreate?.let { return it }
        rules.firstOrNull { same(it, create) }?.let { return ApiResult.Ok(LiveRuleCreated(it, existed = true)) }
        val series = create.kind == LiveRuleKind.SERIES
        val rule = testRule(
            id = "rule-new-${next++}",
            kind = create.kind,
            name = if (series) create.programmeRef?.let { titles[it] } ?: "Testsendung neu" else create.name.orEmpty(),
            channelId = create.channelId ?: 1,
            allChannels = create.allChannels == true,
            weekdays = create.weekdays?.sorted(),
            startLocal = create.startLocal,
            durationMinutes = create.durationMinutes,
            windowFrom = create.windowFrom,
            windowTo = create.windowTo,
            firstRunOnly = create.firstRunOnly,
            keepLast = create.keepLast,
            preMinutes = create.preMinutes ?: if (series) 2 else 0,
            postMinutes = create.postMinutes ?: if (series) 10 else 0,
            updatedAt = now,
        )
        rules.add(rule)
        return ApiResult.Ok(LiveRuleCreated(rule, existed = false))
    }

    override suspend fun update(server: HttpUrl, id: String, update: LiveRuleUpdate): ApiResult<LiveRule> {
        calls += "update:$id"
        updates += id to update
        refuse?.let { return it }
        refuseWrites?.let { return it }
        val rule = rules.firstOrNull { it.id == id } ?: return ApiResult.NotFound
        if (!rule.actions.edit) return ApiResult.NotFound
        refuseUpdate?.let { return it }
        if (update.updatedAt != null && update.updatedAt != rule.updatedAt) return refusal(409, "live_conflict", "changed")
        val changed = rule.copy(
            updatedAt = rule.updatedAt + 1,
            name = update.name ?: rule.name,
            allChannels = update.allChannels ?: rule.allChannels,
            channelId = update.channelId ?: rule.channelId,
            weekdays = update.weekdays?.sorted() ?: rule.weekdays,
            startLocal = update.startLocal ?: rule.startLocal,
            durationMinutes = update.durationMinutes ?: rule.durationMinutes,
            windowFrom = update.windowFrom?.takeIf { it.isNotEmpty() } ?: if (update.windowFrom == "") null else rule.windowFrom,
            windowTo = update.windowTo?.takeIf { it.isNotEmpty() } ?: if (update.windowTo == "") null else rule.windowTo,
            firstRunOnly = update.firstRunOnly ?: rule.firstRunOnly,
            matchOnscreen = update.matchOnscreen ?: rule.matchOnscreen,
            matchSubtitle = update.matchSubtitle ?: rule.matchSubtitle,
            preMinutes = update.preMinutes ?: rule.preMinutes,
            postMinutes = update.postMinutes ?: rule.postMinutes,
            keepLast = update.keepLast?.let { if (it == 0) null else it } ?: rule.keepLast,
        )
        rules.replaceAll { if (it.id == id) changed else it }
        return ApiResult.Ok(changed)
    }

    override suspend fun end(server: HttpUrl, id: String, recordings: LiveRuleEnd): ApiResult<Unit> {
        calls += "end:$id:${recordings.api.value}"
        ends += id to recordings
        refuse?.let { return it }
        refuseWrites?.let { return it }
        val rule = rules.firstOrNull { it.id == id } ?: return ApiResult.NotFound
        if (!rule.actions.delete) return ApiResult.NotFound
        rules.removeAll { it.id == id }
        this.recordings?.let { fake ->
            // The appointments go; the recordings go as well or stay without their rule (Z-8).
            fake.rows.removeAll { it.ruleId == id && (it.state == LiveRecordingState.SCHEDULED || it.state == LiveRecordingState.SUSPENDED || recordings == LiveRuleEnd.Delete) }
            fake.rows.replaceAll { if (it.ruleId == id) it.copy(ruleId = null, ruleName = null) else it }
        }
        return ApiResult.Ok(Unit)
    }

    override suspend fun clearEpisodes(server: HttpUrl, id: String): ApiResult<Unit> {
        calls += "clearEpisodes:$id"
        refuse?.let { return it }
        refuseWrites?.let { return it }
        val rule = rules.firstOrNull { it.id == id } ?: return ApiResult.NotFound
        return if (rule.actions.clearEpisodes) ApiResult.Ok(Unit) else ApiResult.NotFound
    }

    override suspend fun skip(server: HttpUrl, recordingId: String): ApiResult<Unit> {
        calls += "skip:$recordingId"
        refuse?.let { return it }
        refuseWrites?.let { return it }
        val fake = recordings ?: return ApiResult.Ok(Unit)
        val row = fake.rows.firstOrNull { it.id == recordingId } ?: return ApiResult.NotFound
        // Left out (`cancelled`, `skipped`): it leaves the appointments and does not come back.
        fake.rows.remove(row)
        return ApiResult.Ok(Unit)
    }

    fun count(prefix: String) = calls.count { it.startsWith(prefix) }
}
