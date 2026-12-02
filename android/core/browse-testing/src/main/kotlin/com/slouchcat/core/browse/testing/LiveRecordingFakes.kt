package com.slouchcat.core.browse.testing

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProfileRecordingsPage
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingActions
import com.slouchcat.core.api.generated.models.LiveRecordingAllOfOwnedByOtherProfile
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingBriefProgress
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingCreated
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingPage
import com.slouchcat.core.api.generated.models.LiveRecordingPageCounts
import com.slouchcat.core.api.generated.models.LiveRecordingPreview
import com.slouchcat.core.api.generated.models.LiveRecordingPreviewDefaults
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingSeries
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUpdate
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRecordingWarningPage
import com.slouchcat.core.api.generated.models.LiveRecordingWarnings
import com.slouchcat.core.api.generated.models.LiveRecordingsDeleted
import com.slouchcat.core.api.generated.models.LiveRecordingsDeletedSkippedInner
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.ProfileLiveUsage

import com.slouchcat.core.media.data.LiveRecordingQuery
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRecordingView
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import okhttp3.HttpUrl

/*
 * The fakes of the recordings (concept 28 stage 5, contract 1.52.0) for the ViewModel and screen
 * tests of both apps: rows with invented titles («Testsendung Alpha», never a real programme), a
 * repository over a list in memory that answers like the server (404 for what the profile does not
 * see, 409 `running` for a running recording, 507 with a full quota).
 */

private const val MINUTE = 60_000L

/** The states of a recording that is being written, as the server names them. */
private val LIVE_RECORDING_RUNNING = listOf(LiveRecordingState.WAITING, LiveRecordingState.RECORDING, LiveRecordingState.RECORDING_GAP)

/** The actions of a finished recording of the own profile. */
fun doneActions(resume: Boolean = false) = LiveRecordingActions(play = true, resume = resume, delete = true, stop = false, extend = false, edit = false, retention = true)

/** The actions of a running one: stop, no delete before the stop (409 `running`). */
fun runningActions(extend: Boolean = false) = LiveRecordingActions(play = true, resume = false, delete = false, stop = true, extend = extend, edit = false, retention = true)

/** The actions of an appointment that has not begun. */
fun plannedActions() = LiveRecordingActions(play = false, resume = false, delete = true, stop = false, extend = false, edit = true, retention = true)

/** A recording of the tests: «Testsendung [id]» on «Testsender [channelId]» from [start] for [minutes]. */
fun testRecording(
    id: String,
    state: LiveRecordingState = LiveRecordingState.COMPLETED,
    kind: LiveRecordingKind = LiveRecordingKind.SINGLE,
    channelId: Long? = 1,
    start: Long = 0,
    minutes: Int = 30,
    title: String = "Testsendung $id",
    bytes: Long? = 1_000_000_000,
    gaps: List<LiveRecordingGap> = emptyList(),
    progress: LiveRecordingBriefProgress? = null,
    actions: LiveRecordingActions = when {
        state in LIVE_RECORDING_RUNNING -> runningActions()
        state == LiveRecordingState.SCHEDULED -> plannedActions()
        else -> doneActions(resume = progress != null)
    },
    retention: LiveRecordingRetention = LiveRecordingRetention(mode = LiveRecordingRetention.Mode.UNLIMITED),
    preMinutes: Int? = 2,
    postMinutes: Int? = 10,
    untilStopped: Boolean? = null,
    failReason: LiveRecording.FailReason? = null,
    owner: LiveRecordingAllOfOwnedByOtherProfile? = null,
    rev: Int = 1,
    ruleId: String? = null,
    ruleKind: LiveRuleKind? = null,
    ruleName: String? = null,
    programmeRef: String? = null,
) = LiveRecording(
    id = id,
    kind = kind,
    state = state,
    rev = rev,
    createdAt = start - 60 * MINUTE,
    actions = actions,
    title = title,
    channelName = "Testsender ${channelId ?: 0}",
    start = start,
    retention = retention,
    gaps = gaps,
    channelId = channelId,
    channelNumber = channelId?.toInt(),
    end = if (untilStopped == true) null else start + minutes * MINUTE,
    preMinutes = preMinutes,
    postMinutes = postMinutes,
    untilStopped = untilStopped,
    bytes = bytes,
    progress = progress,
    failReason = failReason,
    ownedByOtherProfile = owner,
    ruleId = ruleId,
    ruleKind = ruleKind,
    ruleName = ruleName,
    episodeReliable = if (kind == LiveRecordingKind.RULE) true else null,
    programmeRef = programmeRef,
)

/** The brief of [this] row, as lists and sessions carry it. */
fun LiveRecording.brief() = LiveRecordingBrief(
    id = id, kind = kind, state = state, rev = rev, createdAt = createdAt, actions = actions, title = title, channelName = channelName,
    start = start, retention = retention, subtitle = subtitle, channelId = channelId, channelNumber = channelNumber, end = end,
    preMinutes = preMinutes, postMinutes = postMinutes, untilStopped = untilStopped, bytes = bytes, expectedBytes = expectedBytes,
    progress = progress, failReason = failReason?.let { r -> LiveRecordingBrief.FailReason.entries.first { it.value == r.value } },
    image = image, filesMissing = filesMissing,
    ruleId = ruleId, ruleKind = ruleKind, ruleName = ruleName, episodeReliable = episodeReliable, programmeRef = programmeRef,
)

/** A refusal of the server with its problem `code` (and the `reason` of a 409). */
fun refusal(status: Int, code: String, reason: String? = null) = ApiResult.Failed(status, code).also { failed ->
    if (reason != null) failed.problem = JsonObject(mapOf("code" to JsonPrimitive(code), "reason" to JsonPrimitive(reason)))
}

/**
 * The recordings of one profile in memory, answered as the server does; [now] is the server's
 * clock. [refuse] answers every call with it (404 without the right), [refuseWrites] every change.
 */
class FakeLiveRecordings(
    var rows: MutableList<LiveRecording> = mutableListOf(),
    var now: Long = 0L,
) : LiveRecordingRepository {
    val calls = mutableListOf<String>()
    val creates = mutableListOf<LiveRecordingCreate>()
    val previews = mutableListOf<LiveRecordingCreate>()
    val updates = mutableListOf<Pair<String, LiveRecordingUpdate>>()
    var refuse: ApiResult<Nothing>? = null
    var refuseWrites: ApiResult<Nothing>? = null

    /** The answer of a create instead of a new row (507 `live_quota_full` …). */
    var refuseCreate: ApiResult<Nothing>? = null
    var usage = LiveRecordingUsage(quotaBytes = 20_000_000_000, ownBytes = 2_000_000_000, otherProfilesBytes = 1_000_000_000, freeBytes = 17_000_000_000)
    var defaults = LiveRecordingPreviewDefaults(preMinutes = 2, postMinutes = 10, retentionDays = LiveRetentionSuggestion._0)

    /** The warnings of a preview, and of the own appointments (`listLiveRecordingWarnings`). */
    var previewWarnings: List<LiveWarning> = emptyList()
    var warnings: MutableList<LiveRecordingWarnings> = mutableListOf()
    var profiles: List<LiveProfileRecordings> = emptyList()

    /** The rows of other profiles (LS-14), by profile id. */
    var profileRows: MutableMap<Long, MutableList<LiveRecording>> = mutableMapOf()

    /** The longest instant recording «bis ich stoppe» (`dvr_instant_max_hours`, 4 h ab Werk). */
    var instantMaxHours = 4
    private var next = 1

    private fun rowsOf(profileId: Long?) = if (profileId == null) rows else profileRows[profileId].orEmpty()

    private fun all(): List<LiveRecording> = rows + profileRows.values.flatten()

    private fun find(id: String) = all().firstOrNull { it.id == id }

    private fun replace(row: LiveRecording) {
        rows.replaceAll { if (it.id == row.id) row else it }
        profileRows.values.forEach { list -> list.replaceAll { if (it.id == row.id) row else it } }
    }

    private fun remove(id: String) {
        rows.removeAll { it.id == id }
        profileRows.values.forEach { list -> list.removeAll { it.id == id } }
    }

    override suspend fun list(server: HttpUrl, query: LiveRecordingQuery, offset: Int, limit: Int): ApiResult<LiveRecordingPage> {
        calls += "list:${query.view}:${query.states.joinToString(",") { it.value }}:${query.profileId ?: ""}" + (query.ruleId?.let { ":rule=$it" } ?: "")
        refuse?.let { return it }
        val source = rowsOf(query.profileId).filter { query.ruleId == null || it.ruleId == query.ruleId }
        val view = source.filter { (it.state == LiveRecordingState.SCHEDULED || it.state == LiveRecordingState.SUSPENDED) == (query.view == LiveRecordingView.Upcoming) }
        val chosen = view.filter { query.states.isEmpty() || it.state in query.states }
        val library = source.filter { it.state != LiveRecordingState.SCHEDULED && it.state != LiveRecordingState.SUSPENDED }
        val counts = LiveRecordingPageCounts(
            all = library.count { it.state != LiveRecordingState.FAILED },
            recording = library.count { it.state in LIVE_RECORDING_RUNNING },
            completed = library.count { it.state == LiveRecordingState.COMPLETED },
            incomplete = library.count { it.state == LiveRecordingState.INCOMPLETE },
            failed = library.count { it.state == LiveRecordingState.FAILED },
        )
        // Stage 6: the stacks of the rules among the recordings (absent without any, as a server before 1.53.0).
        val series = if (query.view == LiveRecordingView.Library && query.ruleId == null) {
            library.filter { it.ruleId != null }.groupBy { it.ruleId!! }.map { (id, list) -> stack(id, list) }
        } else {
            emptyList()
        }
        return ApiResult.Ok(LiveRecordingPage(chosen.drop(offset).take(limit).map { it.brief() }, chosen.size, offset, counts, series.takeIf { it.isNotEmpty() }))
    }

    /**
     * A stack as the server forms it (contract 1.53.0, 5b1eb5d7): the size together, the newest
     * recording with data (never a failed or cancelled one) for «letzte …», its channel and picture,
     * the unwatched finished ones («Neu»), the incomplete ones and the N of the rule.
     */
    private fun stack(id: String, list: List<LiveRecording>): LiveRecordingSeries {
        val newest = list.filter { it.state != LiveRecordingState.FAILED && it.state != LiveRecordingState.CANCELLED }.maxByOrNull { it.start }
        val finished = list.filter { it.state == LiveRecordingState.COMPLETED || it.state == LiveRecordingState.INCOMPLETE }
        return LiveRecordingSeries(
            ruleId = id,
            title = list.first().ruleName ?: list.first().title,
            count = list.size,
            bytes = list.sumOf { it.bytes ?: 0L },
            latestStart = newest?.start,
            newCount = finished.count { it.progress == null },
            incompleteCount = list.count { it.state == LiveRecordingState.INCOMPLETE },
            keepLast = list.firstNotNullOfOrNull { it.retention.keepLast },
            channelId = newest?.channelId,
            channelName = newest?.channelName,
            channelNumber = newest?.channelNumber,
            image = newest?.image,
        )
    }

    override suspend fun usage(server: HttpUrl, profileId: Long?): ApiResult<LiveRecordingUsage> {
        calls += "usage:${profileId ?: ""}"
        refuse?.let { return it }
        return ApiResult.Ok(usage)
    }

    override suspend fun preview(server: HttpUrl, create: LiveRecordingCreate): ApiResult<LiveRecordingPreview> {
        calls += "preview:${create.kind.value}"
        previews += create
        refuse?.let { return it }
        val (start, end) = timesOf(create)
        return ApiResult.Ok(
            LiveRecordingPreview(start = start, end = end, warnings = previewWarnings, defaults = defaults, startsNow = create.kind == LiveRecordingKind.INSTANT || start <= now, expectedBytes = (end - start) / 1000 * 1_000_000),
        )
    }

    private fun timesOf(create: LiveRecordingCreate): Pair<Long, Long> = when (create.kind) {
        LiveRecordingKind.INSTANT -> now to when (create.until) {
            LiveRecordingCreate.Until.UNTIL_STOPPED -> now + instantMaxHours * 60 * MINUTE
            else -> now + 30 * MINUTE + (create.postMinutes ?: defaults.postMinutes) * MINUTE
        }
        LiveRecordingKind.MANUAL -> (create.start ?: now) - (create.preMinutes ?: 0) * MINUTE to (create.end ?: now) + (create.postMinutes ?: 0) * MINUTE
        else -> now + 60 * MINUTE - (create.preMinutes ?: defaults.preMinutes) * MINUTE to now + 90 * MINUTE + (create.postMinutes ?: defaults.postMinutes) * MINUTE
    }

    override suspend fun create(server: HttpUrl, create: LiveRecordingCreate): ApiResult<LiveRecordingCreated> {
        calls += "create:${create.kind.value}"
        creates += create
        refuse?.let { return it }
        refuseWrites?.let { return it }
        refuseCreate?.let { return it }
        val (start, end) = timesOf(create)
        val instant = create.kind == LiveRecordingKind.INSTANT
        val row = testRecording(
            id = "r-new-${next++}",
            state = if (instant) LiveRecordingState.RECORDING else LiveRecordingState.SCHEDULED,
            kind = create.kind,
            channelId = create.channelId ?: 1,
            start = start,
            minutes = ((end - start) / MINUTE).toInt(),
            title = create.name ?: "Testsendung neu",
            untilStopped = if (create.until == LiveRecordingCreate.Until.UNTIL_STOPPED) true else null,
            actions = if (instant) runningActions(extend = create.until == LiveRecordingCreate.Until.UNTIL_STOPPED) else plannedActions(),
        )
        rows.add(row)
        return ApiResult.Ok(LiveRecordingCreated(row, previewWarnings))
    }

    override suspend fun get(server: HttpUrl, id: String): ApiResult<LiveRecording> {
        calls += "get:$id"
        refuse?.let { return it }
        return find(id)?.let { ApiResult.Ok(it) } ?: ApiResult.NotFound
    }

    override suspend fun update(server: HttpUrl, id: String, update: LiveRecordingUpdate): ApiResult<LiveRecording> {
        calls += "update:$id"
        updates += id to update
        refuse?.let { return it }
        refuseWrites?.let { return it }
        val row = find(id) ?: return ApiResult.NotFound
        if (update.rev != null && update.rev != row.rev) return refusal(409, "live_conflict", "changed")
        val retention = if (update.retentionDays == null && update.keep == null) row.retention else retentionOf(row.retention, update)
        val changed = row.copy(
            rev = row.rev + 1,
            preMinutes = update.preMinutes ?: row.preMinutes,
            postMinutes = update.postMinutes ?: row.postMinutes,
            start = update.start ?: row.start,
            end = update.end ?: row.end,
            channelId = update.channelId ?: row.channelId,
            retention = retention,
            untilStopped = if (update.extendToProgrammeEnd == true) false else row.untilStopped,
            warnings = row.warnings?.filter { it !in update.acknowledge.orEmpty() },
        )
        replace(changed)
        update.acknowledge?.let { kinds -> warnings.replaceAll { w -> if (w.recording.id == id) w.copy(warnings = w.warnings.filter { it.kind !in kinds }) else w } }
        warnings.removeAll { it.warnings.isEmpty() }
        return ApiResult.Ok(changed)
    }

    /**
     * The retention after [update] as the server forms it (Z-12): «behalten» (`keep`, it stays until
     * `keep: false`) goes before the days, the days before the N of the rule, which always comes along.
     */
    private fun retentionOf(now: LiveRecordingRetention, update: LiveRecordingUpdate): LiveRecordingRetention {
        val kept = update.keep ?: (now.mode == LiveRecordingRetention.Mode.KEPT)
        val days = update.retentionDays?.let { r -> LiveRecordingRetention.Days.entries.firstOrNull { it.value == r.value } }
            ?: now.days.takeIf { update.retentionDays == null }
        val mode = when {
            kept -> LiveRecordingRetention.Mode.KEPT
            days != null -> LiveRecordingRetention.Mode.DAYS
            now.keepLast != null -> LiveRecordingRetention.Mode.KEEP_LAST
            else -> LiveRecordingRetention.Mode.UNLIMITED
        }
        return LiveRecordingRetention(mode = mode, days = days.takeIf { mode == LiveRecordingRetention.Mode.DAYS }, keepLast = now.keepLast)
    }

    override suspend fun stop(server: HttpUrl, id: String): ApiResult<LiveRecording> {
        calls += "stop:$id"
        refuse?.let { return it }
        refuseWrites?.let { return it }
        val row = find(id) ?: return ApiResult.NotFound
        if (row.state !in LIVE_RECORDING_RUNNING) return refusal(409, "live_conflict", "changed")
        val stopped = row.copy(state = LiveRecordingState.COMPLETED, rev = row.rev + 1, actions = doneActions(), end = now)
        replace(stopped)
        return ApiResult.Ok(stopped)
    }

    override suspend fun delete(server: HttpUrl, id: String): ApiResult<Unit> {
        calls += "delete:$id"
        refuse?.let { return it }
        refuseWrites?.let { return it }
        val row = find(id) ?: return ApiResult.NotFound
        if (row.state in LIVE_RECORDING_RUNNING) return refusal(409, "live_conflict", "running")
        remove(id)
        warnings.removeAll { it.recording.id == id }
        return ApiResult.Ok(Unit)
    }

    override suspend fun deleteAll(server: HttpUrl, ids: List<String>): ApiResult<LiveRecordingsDeleted> {
        calls += "deleteAll:${ids.joinToString(",")}"
        refuse?.let { return it }
        refuseWrites?.let { return it }
        val skipped = mutableListOf<LiveRecordingsDeletedSkippedInner>()
        var deleted = 0
        for (id in ids) {
            val row = find(id)
            when {
                row == null -> skipped += LiveRecordingsDeletedSkippedInner(id, LiveRecordingsDeletedSkippedInner.Reason.NOT_FOUND)
                row.state in LIVE_RECORDING_RUNNING -> skipped += LiveRecordingsDeletedSkippedInner(id, LiveRecordingsDeletedSkippedInner.Reason.RUNNING)
                else -> {
                    remove(id)
                    deleted++
                }
            }
        }
        return ApiResult.Ok(LiveRecordingsDeleted(deleted, skipped))
    }

    override suspend fun warnings(server: HttpUrl): ApiResult<LiveRecordingWarningPage> {
        calls += "warnings"
        refuse?.let { return it }
        return ApiResult.Ok(LiveRecordingWarningPage(warnings.toList(), warnings.size))
    }

    override suspend fun profiles(server: HttpUrl, offset: Int, limit: Int): ApiResult<LiveProfileRecordingsPage> {
        calls += "profiles"
        refuse?.let { return it }
        return ApiResult.Ok(LiveProfileRecordingsPage(profiles.drop(offset).take(limit), profiles.size, offset))
    }

    override suspend fun profileUsage(server: HttpUrl, profileId: Long): ApiResult<ProfileLiveUsage> {
        calls += "profileUsage:$profileId"
        refuse?.let { return it }
        val list = profileRows[profileId].orEmpty()
        return ApiResult.Ok(ProfileLiveUsage(recordings = list.size, bytes = list.sumOf { it.bytes ?: 0 }))
    }

    fun count(prefix: String) = calls.count { it.startsWith(prefix) }
}
