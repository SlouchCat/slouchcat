package com.slouchcat.core.media.data

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelFacets
import com.slouchcat.core.api.generated.models.LiveChannelSort
import com.slouchcat.core.api.generated.models.LiveFavoriteOrder
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.map
import com.slouchcat.core.media.Page
import okhttp3.Call
import okhttp3.HttpUrl

/**
 * The filter of the channel list (`14` 3.2): a search in name and number, a country, a language,
 * and the facet «Gruppe» (`14` LS-02: «Alle Sender · Meine Sender · Gruppen»): [favorites] or,
 * since stage 1b, a group ([group], `LiveGroupFacet.id`), never both (the page model keeps them
 * apart). Every value goes to the server unchanged; the server answers only the channels the
 * profile sees (`live_visible_channels`, rule 12); an unknown or hidden group matches no channel.
 */
data class LiveQuery(
    val text: String = "",
    val country: String? = null,
    val language: String? = null,
    val favorites: Boolean = false,
    val group: Long? = null,
) {
    val unfiltered: Boolean get() = text.isBlank() && country == null && language == null && !favorites && group == null

    /** How many filters other than the search are set (the button «Filter (2)»); «Gruppe» counts once. */
    val filters: Int get() = listOf(country != null, language != null, favorites || group != null).count { it }
}

/**
 * The channels of live TV for the active profile (concept 28 stage 1a, contract 1.46.0; web
 * `features/live`): the start page, the channels in pages, the countries and languages with their
 * counts, since contract 1.48.0 (stage 1b) the visible groups with theirs, the favourites in the
 * profile's order, the channels seen last. Without the right
 * «Live-TV» every operation answers 404 (never 403). Watching (`createLiveSession` …) belongs to
 * the player (`:core:player`, `LiveServer`).
 */
interface LiveRepository {
    /** `getLiveHome`: the channels seen last and the favourites (each at most 24). */
    suspend fun home(server: HttpUrl): ApiResult<LiveHome>

    /** `listLiveChannels` by number, channels without a number after them by name. */
    suspend fun channels(server: HttpUrl, query: LiveQuery, offset: Int, limit: Int): ApiResult<Page<LiveChannel>>

    /** `getLiveChannel`: one channel the profile sees (404: not, or no longer). */
    suspend fun channel(server: HttpUrl, channelId: Long): ApiResult<LiveChannel>

    /**
     * `getLiveChannelFacets` of [query]. `group` is `null` on a server before contract 1.48.0: then
     * there is no group filter (`docs/dev/VERTRAEGLICHKEIT.md`); an empty list is a server with
     * groups of which none has a channel here.
     */
    suspend fun facets(server: HttpUrl, query: LiveQuery): ApiResult<LiveChannelFacets>

    /** `listLiveFavorites` in the profile's order. */
    suspend fun favorites(server: HttpUrl): ApiResult<List<LiveChannel>>

    /** `addLiveFavorite` or `removeLiveFavorite`. */
    suspend fun setFavorite(server: HttpUrl, channelId: Long, on: Boolean): ApiResult<Unit>

    /** `setLiveFavoriteOrder`: the whole order of the favourites. */
    suspend fun setFavoriteOrder(server: HttpUrl, channelIds: List<Long>): ApiResult<Unit>

    /** `listLiveRecentChannels`: newest first. */
    suspend fun recent(server: HttpUrl): ApiResult<List<LiveChannel>>

    /** `clearLiveRecentChannels`. */
    suspend fun clearRecent(server: HttpUrl): ApiResult<Unit>
}

class ApiLiveRepository(private val api: ApiCaller, private val http: Call.Factory) : LiveRepository {
    private fun live(server: HttpUrl) = SlouchcatApi.create(::LiveApi, server, http)

    override suspend fun home(server: HttpUrl) = api.call("live-home") { live(server).getLiveHome() }

    override suspend fun channels(server: HttpUrl, query: LiveQuery, offset: Int, limit: Int) = api.call("live-channels") {
        live(server).listLiveChannels(
            q = query.text.trim().takeIf { it.isNotEmpty() }?.take(MAX_QUERY),
            country = query.country?.let(::listOf),
            language = query.language?.let(::listOf),
            favorites = if (query.favorites) true else null,
            group = query.group?.let(::listOf),
            sort = LiveChannelSort.NUMBER,
            offset = offset,
            limit = limit.coerceIn(1, MAX_LIMIT),
        )
    }.map { Page(it.items, it.total) }

    override suspend fun channel(server: HttpUrl, channelId: Long) = api.call("live-channel") { live(server).getLiveChannel(channelId) }

    override suspend fun facets(server: HttpUrl, query: LiveQuery) = api.call("live-facets") {
        live(server).getLiveChannelFacets(
            q = query.text.trim().takeIf { it.isNotEmpty() }?.take(MAX_QUERY),
            favorites = if (query.favorites) true else null,
        )
    }

    override suspend fun favorites(server: HttpUrl) = api.call("live-favorites") { live(server).listLiveFavorites() }

    override suspend fun setFavorite(server: HttpUrl, channelId: Long, on: Boolean) = api.call("live-favorite") {
        if (on) live(server).addLiveFavorite(channelId) else live(server).removeLiveFavorite(channelId)
    }

    override suspend fun setFavoriteOrder(server: HttpUrl, channelIds: List<Long>) = api.call("live-favorite-order") {
        live(server).setLiveFavoriteOrder(LiveFavoriteOrder(channelIds))
    }

    override suspend fun recent(server: HttpUrl) = api.call("live-recent") { live(server).listLiveRecentChannels() }

    override suspend fun clearRecent(server: HttpUrl) = api.call("live-recent-clear") { live(server).clearLiveRecentChannels() }

    companion object {
        /** The server's upper bound of a page of channels. */
        const val MAX_LIMIT = 200

        /** The server's upper bound of the search. */
        const val MAX_QUERY = 100
    }
}

/**
 * Every channel of [query] in pages of [LiveRepositoryPages.PAGE] up to [LiveRepositoryPages.MAX]:
 * the zap list of the player and the number entry (`14` 4.8). The first failure is the answer.
 */
suspend fun LiveRepository.all(server: HttpUrl, query: LiveQuery): ApiResult<List<LiveChannel>> {
    val out = mutableListOf<LiveChannel>()
    while (out.size < LiveRepositoryPages.MAX) {
        when (val page = channels(server, query, out.size, LiveRepositoryPages.PAGE)) {
            is ApiResult.Ok -> {
                out += page.value.items
                if (page.value.items.isEmpty() || out.size >= page.value.total) break
            }
            else -> return page.map { emptyList() }
        }
    }
    return ApiResult.Ok(out.distinctBy { it.id })
}

object LiveRepositoryPages {
    const val PAGE = ApiLiveRepository.MAX_LIMIT

    /** The zap list holds at most this many channels (the «2'000 Testsender» of the mockup). */
    const val MAX = 2_000
}

/**
 * The list the player zaps through (`14` 4.8: «Nächster Sender» follows the list it came from):
 * every channel, «Meine Sender», «Zuletzt gesehen», a group (stage 1b: «aus einer Gruppe durch die
 * Gruppe»), or the filtered channel list of LS-02.
 */
sealed interface LiveZapList {
    data object All : LiveZapList

    data object Favorites : LiveZapList

    data object Recent : LiveZapList

    /**
     * The channels of the group [id] by number; [name] is what the channel list says («Liste:
     * Schweiz»), blank when the way here did not carry it (the page then says «Gruppe»).
     */
    data class Group(val id: Long, val name: String) : LiveZapList

    /** The filtered channel list of LS-02; [groupName]: the name of [LiveQuery.group], the entry of «Gruppe» it names. */
    data class Filtered(val query: LiveQuery, val groupName: String? = null) : LiveZapList

    companion object {
        /**
         * The list of [query]: all, «Meine Sender» or the group (named [groupName]) when nothing
         * else filters, else the filtered one, which keeps the name of its group.
         */
        fun of(query: LiveQuery, groupName: String? = null): LiveZapList {
            val group = query.group
            return when {
                query.unfiltered -> All
                query == LiveQuery(favorites = true) -> Favorites
                group != null && query == LiveQuery(group = group) -> Group(group, groupName.orEmpty())
                else -> Filtered(query, groupName.takeIf { group != null })
            }
        }
    }
}

/** The channels of [list] in its order (favourites in the profile's order, recent newest first). */
suspend fun LiveRepository.zapList(server: HttpUrl, list: LiveZapList): ApiResult<List<LiveChannel>> = when (list) {
    LiveZapList.All -> all(server, LiveQuery())
    LiveZapList.Favorites -> favorites(server)
    LiveZapList.Recent -> recent(server)
    is LiveZapList.Group -> all(server, LiveQuery(group = list.id))
    is LiveZapList.Filtered -> all(server, list.query)
}

/**
 * The lists the channel list of the player offers (`14` 4.8, LS-07 «Alle · Meine Sender · Gruppe …»):
 * [first], every channel, «Meine Sender», then the visible groups with a channel in their order.
 * Without groups on the server (before contract 1.48.0) or when the facets fail: no group.
 */
suspend fun LiveRepository.zapLists(server: HttpUrl, first: LiveZapList): List<LiveZapList> {
    val groups = (facets(server, LiveQuery()) as? ApiResult.Ok)?.value?.group.orEmpty()
        .filter { it.count > 0 }
        .map { LiveZapList.Group(it.id, it.name) }
    // A group once: the one it came from keeps its place (and its name) at the front.
    return (listOf(first, LiveZapList.All, LiveZapList.Favorites) + groups).distinctBy { if (it is LiveZapList.Group) it.id else it }
}
