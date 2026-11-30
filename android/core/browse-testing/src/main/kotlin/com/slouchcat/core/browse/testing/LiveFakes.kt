package com.slouchcat.core.browse.testing

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelFacets
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveFacetCount
import com.slouchcat.core.api.generated.models.LiveGroupFacet
import com.slouchcat.core.api.generated.models.LiveDayEntry
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.api.generated.models.LiveGenreCount
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveImageRef
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveProgrammeCard
import com.slouchcat.core.api.generated.models.LiveProgrammeSearchPage
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.LiveReminderPage
import com.slouchcat.core.api.generated.models.LiveReminderState
import com.slouchcat.core.media.Page
import com.slouchcat.core.media.data.LiveProgrammeQuery
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
import okhttp3.HttpUrl
import java.time.LocalDate
import java.time.ZoneId

/*
 * The fakes of the live TV pages (concept 28 stage 1a) for the ViewModel and screen tests of both
 * apps: channels with invented names (never real stations), a repository over a list in memory.
 */

/**
 * A channel of the tests: «Testsender [id]», number [id] unless given, country CH, language de;
 * [groupIds] its visible groups (`null`: a server without groups, before contract 1.48.0).
 */
fun testChannel(
    id: Long,
    number: Int? = id.toInt(),
    name: String = "Testsender $id",
    favorite: Boolean = false,
    state: LiveChannelState = LiveChannelState.OK,
    country: String = "CH",
    language: String = "de",
    groupIds: List<Long>? = null,
) = LiveChannel(
    id = id,
    name = name,
    state = state,
    favorite = favorite,
    logo = LiveImageRef(url = "/api/v1/live/images/channel/$id/w256"),
    number = number,
    country = country,
    language = language,
    groupIds = groupIds,
)

/**
 * A programme of the tests on [channelId]: «Sendung [title]» from [start] for [minutes] (Unix ms);
 * the reference has the form of the server (`<channel>-<startMs>-<8 hex>`).
 */
fun testProgramme(channelId: Long, start: Long, minutes: Int = 30, title: String = "Testsendung $channelId-${start / 60_000}", subtitle: String? = null) = LiveProgrammeBrief(
    ref = "$channelId-$start-${"%08x".format(title.hashCode())}",
    title = title,
    start = start,
    subtitle = subtitle,
    stop = start + minutes * 60_000L,
)

/** A whole day of half-hour programmes on [channelId] from [from], [count] of them. */
fun testDay(channelId: Long, from: Long, count: Int = 48): List<LiveProgrammeBrief> = (0 until count).map { testProgramme(channelId, from + it * 30 * 60_000L) }

/** A group of the tests: «Testgruppe [id]» (the channels name it in `groupIds`). */
data class TestGroup(val id: Long, val name: String = "Testgruppe $id")

/**
 * A live repository over [channels]: the filters as the server applies them (search in name and
 * number, country, language, favourites, group), the favourites in [favoriteOrder], [recent] newest
 * first. [groups]: the visible groups in their order; `null` is a server before contract 1.48.0
 * (no facet `group`). [refuse] makes every call answer it; [refuseWrites] only the changes.
 */
class FakeLive(
    var channels: List<LiveChannel> = (1L..8L).map { testChannel(it, country = if (it % 2 == 0L) "DE" else "CH") },
    var groups: List<TestGroup>? = null,
) : LiveRepository {
    val calls = mutableListOf<String>()
    var favoriteOrder: MutableList<Long> = channels.filter { it.favorite }.map { it.id }.toMutableList()
    var recent: MutableList<Long> = mutableListOf()
    var refuse: ApiResult<Nothing>? = null
    var refuseWrites: ApiResult<Nothing>? = null

    /**
     * The programme guide (contract 1.49.0): `false` is a server before 1.49.0 (no `epgAvailable`,
     * every programme operation 404). [programmes]: per channel, by start; a channel without an
     * entry has no programme data. [now]: the clock of the server.
     */
    var guideKnown: Boolean = false
    var programmes: MutableMap<Long, List<LiveProgrammeBrief>> = mutableMapOf()
    var now: Long = 0L
    var genres: List<LiveGenreCount> = emptyList()
    val reminders: MutableList<LiveReminder> = mutableListOf()
    /** Makes the programme operations answer it (a 503 `live_epg_rebuilding`, a 422 of a window too far). */
    var refuseGuide: ApiResult<Nothing>? = null
    private var nextReminder = 1

    private fun withFavorites(c: LiveChannel) = c.copy(favorite = c.id in favoriteOrder)

    fun filtered(query: LiveQuery): List<LiveChannel> = channels.map(::withFavorites).filter { c ->
        val text = query.text.trim()
        (text.isEmpty() || c.name.contains(text, ignoreCase = true) || c.number?.toString()?.startsWith(text) == true) &&
            (query.country == null || c.country == query.country) &&
            (query.language == null || c.language == query.language) &&
            (!query.favorites || c.favorite) &&
            // An unknown or hidden group matches no channel (no oracle, contract 1.48.0).
            (query.group == null || (groups?.any { it.id == query.group } == true && query.group in c.groupIds.orEmpty()))
    }

    override suspend fun home(server: HttpUrl): ApiResult<LiveHome> {
        calls += "home"
        refuse?.let { return it }
        val home = LiveHome(recent = recent.mapNotNull { id -> channels.firstOrNull { it.id == id }?.let(::withFavorites) }, favorites = favoriteOrder.mapNotNull { id -> channels.firstOrNull { it.id == id }?.let(::withFavorites) })
        if (!guideKnown) return ApiResult.Ok(home)
        val visible = channels.map(::withFavorites)
        val running = visible.mapNotNull { c -> runningOn(c.id)?.let { card(it, c) } }
        val soon = visible.mapNotNull { c -> programmes[c.id].orEmpty().firstOrNull { it.start > now && it.start <= now + 60 * 60_000L }?.let { card(it, c) } }
        return ApiResult.Ok(home.copy(epgAvailable = programmes.isNotEmpty(), now = running.takeIf { it.isNotEmpty() }, soon = soon.takeIf { it.isNotEmpty() }, genres = genres.takeIf { it.isNotEmpty() }))
    }

    private fun runningOn(channelId: Long): LiveProgrammeBrief? = programmes[channelId].orEmpty().firstOrNull { it.start <= now && (it.stop ?: Long.MAX_VALUE) > now }

    private fun card(p: LiveProgrammeBrief, c: LiveChannel) = LiveProgrammeCard(ref = p.ref, title = p.title, start = p.start, channel = c, subtitle = p.subtitle, stop = p.stop, flags = p.flags)

    /** [c] with now and next as `listLiveChannels` `now=true` gives them (on a server that knows the guide). */
    private fun withNow(c: LiveChannel): LiveChannel {
        if (!guideKnown) return c
        val list = programmes[c.id].orEmpty()
        val running = runningOn(c.id)
        val next = list.firstOrNull { it.start > now }
        return c.copy(hasEpg = list.isNotEmpty(), now = running, next = next)
    }

    override suspend fun channels(server: HttpUrl, query: LiveQuery, offset: Int, limit: Int, now: Boolean): ApiResult<Page<LiveChannel>> {
        calls += "channels:${query.text}:${query.country}:${query.language}:${query.favorites}:$offset" + (query.group?.let { ":group=$it" } ?: "")
        refuse?.let { return it }
        val all = filtered(query)
        return ApiResult.Ok(Page(all.drop(offset).take(limit).map { if (now) withNow(it) else it }, all.size))
    }

    override suspend fun nowNext(server: HttpUrl, ids: List<Long>): ApiResult<List<LiveChannel>> {
        calls += "now:${ids.joinToString(",")}"
        refuse?.let { return it }
        return ApiResult.Ok(channels.filter { it.id in ids }.map(::withFavorites).map(::withNow))
    }

    private fun guideRefusal(): ApiResult<Nothing>? = refuse ?: refuseGuide ?: if (!guideKnown) ApiResult.NotFound else null

    private fun listChannels(list: LiveZapList): List<LiveChannel> = when (list) {
        LiveZapList.Favorites -> filtered(LiveQuery(favorites = true))
        is LiveZapList.Group -> filtered(LiveQuery(group = list.id))
        else -> filtered(LiveQuery())
    }

    override suspend fun guide(server: HttpUrl, list: LiveZapList, from: Long, to: Long, offset: Int, limit: Int): ApiResult<LiveGuide> {
        calls += "guide:$from:$to:$offset" + ((list as? LiveZapList.Group)?.let { ":group=${it.id}" } ?: if (list == LiveZapList.Favorites) ":fav" else "")
        guideRefusal()?.let { return it }
        val all = listChannels(list)
        val rows = all.drop(offset).take(limit).map { c ->
            LiveGuideRow(channel = c, programmes = programmes[c.id].orEmpty().filter { it.start < to && (it.stop ?: Long.MAX_VALUE) > from })
        }
        return ApiResult.Ok(LiveGuide(from = from, to = to, rows = rows, total = all.size, offset = offset))
    }

    override suspend fun day(server: HttpUrl, channelId: Long, day: LocalDate, zone: ZoneId): ApiResult<LiveDayProgramme> {
        calls += "day:$channelId:$day"
        guideRefusal()?.let { return it }
        val channel = channels.firstOrNull { it.id == channelId }?.let(::withFavorites) ?: return ApiResult.NotFound
        val start = day.atStartOfDay(zone).toInstant().toEpochMilli()
        val end = day.plusDays(1).atStartOfDay(zone).toInstant().toEpochMilli()
        val list = programmes[channelId]
        val entries = mutableListOf<LiveDayEntry>()
        var cursor = start
        for (p in list.orEmpty().filter { it.start < end && (it.stop ?: Long.MAX_VALUE) > start }) {
            if (p.start > cursor) entries += LiveDayEntry(gapFrom = cursor, gapTo = p.start)
            entries += LiveDayEntry(programme = p)
            cursor = maxOf(cursor, p.stop ?: p.start)
        }
        if (list != null && cursor < end) entries += LiveDayEntry(gapFrom = cursor, gapTo = end)
        return ApiResult.Ok(LiveDayProgramme(channel = channel, day = day, tz = zone.id, hasEpg = list != null, propertyEntries = entries))
    }

    private fun find(ref: String): Pair<LiveChannel, LiveProgrammeBrief>? {
        for ((id, list) in programmes) {
            val p = list.firstOrNull { it.ref == ref } ?: continue
            return (channels.firstOrNull { it.id == id }?.let(::withFavorites) ?: return null) to p
        }
        return null
    }

    override suspend fun programme(server: HttpUrl, ref: String): ApiResult<LiveProgramme> {
        calls += "programme:$ref"
        guideRefusal()?.let { return it }
        val (channel, p) = find(ref) ?: return ApiResult.NotFound
        val running = p.start <= now && (p.stop ?: Long.MAX_VALUE) > now
        val state = when {
            p.start > now -> LiveProgramme.State.UPCOMING
            running -> LiveProgramme.State.LIVE
            else -> LiveProgramme.State.PAST
        }
        val more = programmes.flatMap { (id, list) -> list.filter { it.title == p.title && it.ref != p.ref && it.start > now }.map { id to it } }
            .mapNotNull { (id, q) -> channels.firstOrNull { it.id == id }?.let { card(q, it) } }
        return ApiResult.Ok(
            LiveProgramme(
                ref = p.ref, title = p.title, start = p.start, channel = channel, state = state,
                actions = LiveProgrammeAllOfActions(watch = running, remind = p.start > now),
                subtitle = p.subtitle, stop = p.stop, flags = p.flags, description = "Beschreibung von ${p.title}",
                genres = listOf("Testgenre"),
                mine = reminders.firstOrNull { it.programme.ref == ref }?.let { LiveProgrammeAllOfMine(reminderId = it.id) },
                moreAirings = more.takeIf { it.isNotEmpty() },
            ),
        )
    }

    override suspend fun search(server: HttpUrl, query: LiveProgrammeQuery, zone: ZoneId, offset: Int, limit: Int): ApiResult<LiveProgrammeSearchPage> {
        calls += "search:${query.text}:${query.genres.joinToString(",")}:${query.whenStarts}"
        guideRefusal()?.let { return it }
        if (!query.searchable) return ApiResult.Failed(422, "validation_failed")
        val visible = listChannels(query.list)
        val hits = visible.flatMap { c ->
            programmes[c.id].orEmpty().filter { p ->
                val text = query.text.trim()
                (text.length < LiveProgrammeQuery.MIN_TEXT || p.title.contains(text, ignoreCase = true) || p.subtitle?.contains(text, ignoreCase = true) == true) &&
                    (query.genres.isEmpty() || "Testgenre" in query.genres) &&
                    (query.whenStarts != LiveWhen.Now || (p.start <= now && (p.stop ?: Long.MAX_VALUE) > now)) &&
                    (p.stop ?: Long.MAX_VALUE) > now
            }.map { card(it, c).copy(genres = listOf("Testgenre")) }
        }.sortedBy { it.start }.take(100)
        return ApiResult.Ok(
            LiveProgrammeSearchPage(
                items = hits.drop(offset).take(limit),
                total = hits.size,
                offset = offset,
                genres = if (hits.isEmpty()) emptyList() else listOf(LiveGenreCount("Testgenre", hits.size)),
                missingEpgChannels = visible.count { it.id !in programmes },
            ),
        )
    }

    override suspend fun reminders(server: HttpUrl, offset: Int, limit: Int): ApiResult<LiveReminderPage> {
        calls += "reminders"
        guideRefusal()?.let { return it }
        return ApiResult.Ok(LiveReminderPage(items = reminders.drop(offset).take(limit), total = reminders.size, offset = offset))
    }

    override suspend fun remind(server: HttpUrl, ref: String, lead: LiveReminderLead): ApiResult<LiveReminder> {
        calls += "remind:$ref:${lead.value}"
        (refuseWrites ?: guideRefusal())?.let { return it }
        reminders.firstOrNull { it.programme.ref == ref }?.let { return ApiResult.Ok(it) }
        val (channel, p) = find(ref) ?: return ApiResult.NotFound
        if (p.start <= now) return ApiResult.Failed(422, "live_programme_past")
        val reminder = LiveReminder(
            id = "r${nextReminder++}", leadMinutes = lead, remindAt = p.start - lead.value * 60_000L,
            state = LiveReminderState.PLANNED, matchState = LiveReminder.MatchState.EXACT, programme = p, channel = channel,
        )
        reminders += reminder
        return ApiResult.Ok(reminder)
    }

    override suspend fun changeReminder(server: HttpUrl, id: String, lead: LiveReminderLead): ApiResult<LiveReminder> {
        calls += "change:$id:${lead.value}"
        (refuseWrites ?: guideRefusal())?.let { return it }
        val index = reminders.indexOfFirst { it.id == id }
        if (index < 0) return ApiResult.NotFound
        reminders[index] = reminders[index].copy(leadMinutes = lead, remindAt = reminders[index].programme.start - lead.value * 60_000L)
        return ApiResult.Ok(reminders[index])
    }

    override suspend fun forgetReminder(server: HttpUrl, id: String): ApiResult<Unit> {
        calls += "forget:$id"
        (refuseWrites ?: guideRefusal())?.let { return it }
        return if (reminders.removeAll { it.id == id }) ApiResult.Ok(Unit) else ApiResult.NotFound
    }

    override suspend fun channel(server: HttpUrl, channelId: Long): ApiResult<LiveChannel> {
        calls += "channel:$channelId"
        refuse?.let { return it }
        return channels.firstOrNull { it.id == channelId }?.let { ApiResult.Ok(withFavorites(it)) } ?: ApiResult.NotFound
    }

    override suspend fun facets(server: HttpUrl, query: LiveQuery): ApiResult<LiveChannelFacets> {
        calls += "facets"
        refuse?.let { return it }
        val all = filtered(LiveQuery(text = query.text, favorites = query.favorites))
        fun counts(of: (LiveChannel) -> String?) = all.mapNotNull(of).groupingBy { it }.eachCount().map { (v, n) -> LiveFacetCount(v, n) }
        // The groups in their order with their channels under the other filters; empty ones left out.
        val group = groups?.map { g -> LiveGroupFacet(g.id, g.name, all.count { g.id in it.groupIds.orEmpty() }) }?.filter { it.count > 0 }
        return ApiResult.Ok(LiveChannelFacets(country = counts { it.country }, language = counts { it.language }, category = emptyList(), group = group))
    }

    override suspend fun favorites(server: HttpUrl): ApiResult<List<LiveChannel>> {
        calls += "favorites"
        refuse?.let { return it }
        // A server with the guide names `hasEpg` on every channel (contract 1.49.0), as `getLiveFavorites` does.
        return ApiResult.Ok(favoriteOrder.mapNotNull { id -> channels.firstOrNull { it.id == id }?.let(::withFavorites)?.let { c -> if (guideKnown) c.copy(hasEpg = c.id in programmes) else c } })
    }

    override suspend fun setFavorite(server: HttpUrl, channelId: Long, on: Boolean): ApiResult<Unit> {
        calls += "favorite:$channelId:$on"
        (refuseWrites ?: refuse)?.let { return it }
        if (on && channelId !in favoriteOrder) favoriteOrder += channelId
        if (!on) favoriteOrder.remove(channelId)
        return ApiResult.Ok(Unit)
    }

    override suspend fun setFavoriteOrder(server: HttpUrl, channelIds: List<Long>): ApiResult<Unit> {
        calls += "order:${channelIds.joinToString(",")}"
        (refuseWrites ?: refuse)?.let { return it }
        favoriteOrder = channelIds.toMutableList()
        return ApiResult.Ok(Unit)
    }

    override suspend fun recent(server: HttpUrl): ApiResult<List<LiveChannel>> {
        calls += "recent"
        refuse?.let { return it }
        return ApiResult.Ok(recent.mapNotNull { id -> channels.firstOrNull { it.id == id } })
    }

    override suspend fun clearRecent(server: HttpUrl): ApiResult<Unit> {
        calls += "recent-clear"
        (refuseWrites ?: refuse)?.let { return it }
        recent.clear()
        return ApiResult.Ok(Unit)
    }
}
