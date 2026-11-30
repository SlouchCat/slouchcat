package com.slouchcat.core.media.data

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelFacets
import com.slouchcat.core.api.generated.models.LiveChannelSort
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.api.generated.models.LiveFavoriteOrder
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeSearchPage
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderCreate
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.LiveReminderPage
import com.slouchcat.core.api.generated.models.LiveReminderUpdate
import com.slouchcat.core.api.generated.models.SearchLiveProgrammesWhen
import com.slouchcat.core.api.map
import com.slouchcat.core.media.Page
import okhttp3.Call
import okhttp3.HttpUrl
import java.time.LocalDate
import java.time.ZoneId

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

    /**
     * `listLiveChannels` by number, channels without a number after them by name. [now]: with the
     * programme running now and the next one (`LiveChannel.now`, `next`, contract 1.49.0); a server
     * before 1.49.0 ignores it and sends neither.
     */
    suspend fun channels(server: HttpUrl, query: LiveQuery, offset: Int, limit: Int, now: Boolean = false): ApiResult<Page<LiveChannel>>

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

    /*
     * The programme guide (contract 1.49.0, concept 28 stage 2). A server before 1.49.0 answers 404
     * to each; the apps ask only when `LiveHome.epgAvailable` is present ([knowsGuide]).
     */

    /**
     * `listLiveChannels` with `ids` and `now`: [ids] (at most [ApiLiveRepository.MAX_LIMIT]) with
     * the programme running now and the next one, in the order of the server; invisible ones are
     * left out. The banner of the player and the lists of the favourites and of «Zuletzt gesehen»,
     * whose operations carry no programme.
     */
    suspend fun nowNext(server: HttpUrl, ids: List<Long>): ApiResult<List<LiveChannel>>

    /** `getLiveGuide`: one page of the channels of [list] (all, «Meine Sender» or a group), each with its programmes in [from], [to] (Unix ms, at most 6 h). */
    suspend fun guide(server: HttpUrl, list: LiveZapList, from: Long, to: Long, offset: Int, limit: Int): ApiResult<LiveGuide>

    /** `listLiveChannelProgrammes`: the programme of [channelId] on [day] in [zone], gaps as entries of their own. */
    suspend fun day(server: HttpUrl, channelId: Long, day: LocalDate, zone: ZoneId): ApiResult<LiveDayProgramme>

    /** `getLiveProgramme`: 404 when the programme left the programme data or its channel is not visible. */
    suspend fun programme(server: HttpUrl, ref: String): ApiResult<LiveProgramme>

    /** `searchLiveProgrammes` (title and episode title only, at most 100 hits). */
    suspend fun search(server: HttpUrl, query: LiveProgrammeQuery, zone: ZoneId, offset: Int, limit: Int): ApiResult<LiveProgrammeSearchPage>

    /** `listLiveReminders`: the open reminders of the profile by start. */
    suspend fun reminders(server: HttpUrl, offset: Int, limit: Int): ApiResult<LiveReminderPage>

    /** `createLiveReminder`: idempotent for an open one (the same programme answers the reminder there is). */
    suspend fun remind(server: HttpUrl, ref: String, lead: LiveReminderLead): ApiResult<LiveReminder>

    /** `updateLiveReminder`: another lead time. */
    suspend fun changeReminder(server: HttpUrl, id: String, lead: LiveReminderLead): ApiResult<LiveReminder>

    /** `deleteLiveReminder`. */
    suspend fun forgetReminder(server: HttpUrl, id: String): ApiResult<Unit>
}

/** When a hit of the programme search starts (`14` LS-05 «Wann»). */
enum class LiveWhen(val api: SearchLiveProgrammesWhen) {
    Now(SearchLiveProgrammesWhen.NOW),
    Today(SearchLiveProgrammesWhen.TODAY),
    Tomorrow(SearchLiveProgrammesWhen.TOMORROW),
    Week(SearchLiveProgrammesWhen.WEEK),
}

/**
 * The programme search of LS-05: a title of at least [MIN_TEXT] characters, or genres, or both;
 * when they start; the channels of [list]. [searchable]: the server answers it (without text and
 * genre it is 422).
 */
data class LiveProgrammeQuery(
    val text: String = "",
    val genres: List<String> = emptyList(),
    val whenStarts: LiveWhen = LiveWhen.Week,
    val list: LiveZapList = LiveZapList.All,
) {
    val searchable: Boolean get() = text.trim().length >= MIN_TEXT || genres.isNotEmpty()

    companion object {
        const val MIN_TEXT = 2
    }
}

/** Whether the server has the programme guide (contract 1.49.0): it says `epgAvailable`, true or false; before 1.49.0 it is absent. */
val LiveHome.knowsGuide: Boolean get() = epgAvailable != null

/** The lead times of a reminder (`03` DR-08), 5 minutes the default. */
val LIVE_REMINDER_LEADS: List<LiveReminderLead> = listOf(LiveReminderLead._0, LiveReminderLead._5, LiveReminderLead._15, LiveReminderLead._30)
val DEFAULT_REMINDER_LEAD: LiveReminderLead = LiveReminderLead._5

class ApiLiveRepository(private val api: ApiCaller, private val http: Call.Factory) : LiveRepository {
    private fun live(server: HttpUrl) = SlouchcatApi.create(::LiveApi, server, http)

    override suspend fun home(server: HttpUrl) = api.call("live-home") { live(server).getLiveHome() }

    override suspend fun channels(server: HttpUrl, query: LiveQuery, offset: Int, limit: Int, now: Boolean) = api.call("live-channels") {
        live(server).listLiveChannels(
            q = query.text.trim().takeIf { it.isNotEmpty() }?.take(MAX_QUERY),
            country = query.country?.let(::listOf),
            language = query.language?.let(::listOf),
            favorites = if (query.favorites) true else null,
            group = query.group?.let(::listOf),
            // Without now/next no parameter: an older server sees the request of stage 1b.
            now = if (now) true else null,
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

    override suspend fun nowNext(server: HttpUrl, ids: List<Long>) = api.call("live-now") {
        live(server).listLiveChannels(ids = ids.distinct().take(MAX_LIMIT), now = true, limit = MAX_LIMIT)
    }.map { it.items }

    override suspend fun guide(server: HttpUrl, list: LiveZapList, from: Long, to: Long, offset: Int, limit: Int) = api.call("live-guide") {
        live(server).getLiveGuide(
            from = from,
            to = to,
            favorites = if (list == LiveZapList.Favorites) true else null,
            group = (list as? LiveZapList.Group)?.id?.let(::listOf),
            offset = offset,
            limit = limit.coerceIn(1, MAX_GUIDE),
        )
    }

    override suspend fun day(server: HttpUrl, channelId: Long, day: LocalDate, zone: ZoneId) = api.call("live-day") {
        live(server).listLiveChannelProgrammes(channelId, day, zone.id)
    }

    override suspend fun programme(server: HttpUrl, ref: String) = api.call("live-programme") { live(server).getLiveProgramme(ref) }

    override suspend fun search(server: HttpUrl, query: LiveProgrammeQuery, zone: ZoneId, offset: Int, limit: Int) = api.call("live-search") {
        live(server).searchLiveProgrammes(
            q = query.text.trim().takeIf { it.length >= LiveProgrammeQuery.MIN_TEXT }?.take(MAX_QUERY),
            genre = query.genres.take(MAX_GENRES).takeIf { it.isNotEmpty() },
            `when` = query.whenStarts.api,
            tz = zone.id,
            favorites = if (query.list == LiveZapList.Favorites) true else null,
            group = (query.list as? LiveZapList.Group)?.id?.let(::listOf),
            offset = offset.coerceIn(0, MAX_HITS - 1),
            limit = limit.coerceIn(1, MAX_HITS),
        )
    }

    override suspend fun reminders(server: HttpUrl, offset: Int, limit: Int) = api.call("live-reminders") {
        live(server).listLiveReminders(offset, limit.coerceIn(1, MAX_REMINDERS))
    }

    override suspend fun remind(server: HttpUrl, ref: String, lead: LiveReminderLead) = api.call("live-remind") {
        live(server).createLiveReminder(LiveReminderCreate(programmeRef = ref, leadMinutes = lead))
    }

    override suspend fun changeReminder(server: HttpUrl, id: String, lead: LiveReminderLead) = api.call("live-remind") {
        live(server).updateLiveReminder(id, LiveReminderUpdate(leadMinutes = lead))
    }

    override suspend fun forgetReminder(server: HttpUrl, id: String) = api.call("live-remind") { live(server).deleteLiveReminder(id) }

    companion object {
        /** The server's upper bound of a page of channels. */
        const val MAX_LIMIT = 200

        /** The server's upper bound of the search. */
        const val MAX_QUERY = 100

        /** The server's upper bounds of a page of the guide, of the hits of the programme search, of its genres and of a page of reminders. */
        const val MAX_GUIDE = 100
        const val MAX_HITS = 100
        const val MAX_GENRES = 10
        const val MAX_REMINDERS = 200
    }
}

/**
 * Every channel of [query] in pages of [LiveRepositoryPages.PAGE] up to [LiveRepositoryPages.MAX]:
 * the zap list of the player and the number entry (`14` 4.8). The first failure is the answer.
 */
suspend fun LiveRepository.all(server: HttpUrl, query: LiveQuery, now: Boolean = false): ApiResult<List<LiveChannel>> {
    val out = mutableListOf<LiveChannel>()
    while (out.size < LiveRepositoryPages.MAX) {
        when (val page = channels(server, query, out.size, LiveRepositoryPages.PAGE, now)) {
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

/**
 * The channels of [list] in its order (favourites in the profile's order, recent newest first).
 * [now]: with the programme running now and the next one (contract 1.49.0); the favourites and
 * the recent ones get them through [withNowNext].
 */
suspend fun LiveRepository.zapList(server: HttpUrl, list: LiveZapList, now: Boolean = false): ApiResult<List<LiveChannel>> = when (list) {
    LiveZapList.All -> all(server, LiveQuery(), now)
    LiveZapList.Favorites -> favorites(server).let { if (now && it is ApiResult.Ok) ApiResult.Ok(withNowNext(server, it.value)) else it }
    LiveZapList.Recent -> recent(server).let { if (now && it is ApiResult.Ok) ApiResult.Ok(withNowNext(server, it.value)) else it }
    is LiveZapList.Group -> all(server, LiveQuery(group = list.id), now)
    is LiveZapList.Filtered -> all(server, list.query, now)
}

/**
 * [channels] in their order, each with the programme running now and the next one where the
 * server knows them ([LiveRepository.nowNext] in pages); a failed read leaves them as they are
 * (the page shows «Keine Programmdaten» rather than nothing).
 */
suspend fun LiveRepository.withNowNext(server: HttpUrl, channels: List<LiveChannel>): List<LiveChannel> {
    if (channels.isEmpty()) return channels
    val known = mutableMapOf<Long, LiveChannel>()
    for (chunk in channels.map { it.id }.distinct().chunked(ApiLiveRepository.MAX_LIMIT)) {
        val answer = nowNext(server, chunk) as? ApiResult.Ok ?: return channels
        answer.value.forEach { known[it.id] = it }
    }
    return channels.map { c -> known[c.id]?.let { n -> c.copy(now = n.now, next = n.next, hasEpg = n.hasEpg) } ?: c }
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
