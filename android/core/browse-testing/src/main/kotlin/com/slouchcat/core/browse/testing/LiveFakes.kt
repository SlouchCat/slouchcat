package com.slouchcat.core.browse.testing

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelFacets
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveFacetCount
import com.slouchcat.core.api.generated.models.LiveGroupFacet
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveImageRef
import com.slouchcat.core.media.Page
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRepository
import okhttp3.HttpUrl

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
        return ApiResult.Ok(LiveHome(recent = recent.mapNotNull { id -> channels.firstOrNull { it.id == id }?.let(::withFavorites) }, favorites = favoriteOrder.mapNotNull { id -> channels.firstOrNull { it.id == id }?.let(::withFavorites) }))
    }

    override suspend fun channels(server: HttpUrl, query: LiveQuery, offset: Int, limit: Int): ApiResult<Page<LiveChannel>> {
        calls += "channels:${query.text}:${query.country}:${query.language}:${query.favorites}:$offset" + (query.group?.let { ":group=$it" } ?: "")
        refuse?.let { return it }
        val all = filtered(query)
        return ApiResult.Ok(Page(all.drop(offset).take(limit), all.size))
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
        return ApiResult.Ok(favoriteOrder.mapNotNull { id -> channels.firstOrNull { it.id == id }?.let(::withFavorites) })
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
