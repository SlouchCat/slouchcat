package com.slouchcat.app.mobile.live

import com.slouchcat.core.media.data.LiveProgrammeQuery
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveWhen
import com.slouchcat.core.media.data.LiveZapList
import kotlinx.serialization.Serializable
import kotlin.reflect.KClass

/*
 * The routes of Live-TV in the phone app (concept 28 `14` 2: `live`, `live/channels`,
 * `live/favorites`, `live/watch/{id}`), stage 1a; since stage 2 `live/guide`, `live/guide/search`,
 * `live/program/{id}`, `live/guide/channel/{id}` and `live/reminders`. Only `LiveTvFeature`
 * registers them, and only while the profile has the right does an entry lead there; the pages of
 * the programme guide only on a server that has it (`LiveAccess.guide`).
 */

/** LS-01 «Live-TV-Start» (`14` 3.1; mockup `#/live`). */
@Serializable
data object LiveStartRoute

/** LS-02 «Senderübersicht» with its filter (`14` 3.2; mockup `#/live/channels`), since stage 1b with a group and its name. */
@Serializable
data class LiveChannelsRoute(
    val q: String = "",
    val country: String? = null,
    val language: String? = null,
    val favorites: Boolean = false,
    val group: Long? = null,
    val groupName: String? = null,
) {
    val query: LiveQuery get() = LiveQuery(text = q, country = country, language = language, favorites = favorites, group = group)
}

/** LS-03 «Meine Sender» (`14` 3.3; mockup `#/live/channels/favorites`). */
@Serializable
data object LiveFavoritesRoute

/**
 * LS-07 «Live-Player» (`14` 4.5; mockup `#/live/watch/:id`): [channelId] and the zap list it came
 * from ([list]: `all`, `fav`, `recent`, `group` with [group] and [groupName] (stage 1b), `filter`
 * with [q], [country], [language], [favorites], [group] and its [groupName]).
 */
@Serializable
data class LiveWatchRoute(
    val channelId: Long,
    val list: String = ALL,
    val q: String = "",
    val country: String? = null,
    val language: String? = null,
    val favorites: Boolean = false,
    val group: Long? = null,
    val groupName: String? = null,
) {
    val zapList: LiveZapList
        get() = when (list) {
            FAVORITES -> LiveZapList.Favorites
            RECENT -> LiveZapList.Recent
            // Without a name the page says «Gruppe» (a blank name).
            GROUP -> if (group != null) LiveZapList.Group(group, groupName.orEmpty()) else LiveZapList.All
            FILTER -> LiveZapList.of(LiveQuery(text = q, country = country, language = language, favorites = favorites, group = group), groupName)
            else -> LiveZapList.All
        }

    companion object {
        const val ALL = "all"
        const val FAVORITES = "fav"
        const val RECENT = "recent"
        const val GROUP = "group"
        const val FILTER = "filter"

        /** The player on [channelId] with [list] as its zap list. */
        fun of(channelId: Long, list: LiveZapList): LiveWatchRoute = when (list) {
            LiveZapList.All -> LiveWatchRoute(channelId)
            LiveZapList.Favorites -> LiveWatchRoute(channelId, FAVORITES)
            LiveZapList.Recent -> LiveWatchRoute(channelId, RECENT)
            is LiveZapList.Group -> LiveWatchRoute(channelId, GROUP, group = list.id, groupName = list.name)
            is LiveZapList.Filtered -> LiveWatchRoute(channelId, FILTER, list.query.text, list.query.country, list.query.language, list.query.favorites, list.query.group, list.groupName)
        }
    }
}

/** LS-04 «Programmzeitschrift» (`14` 4.2; mockup `#/live/guide`): «Jetzt und danach» as a list, from 700 dp the grid. */
@Serializable
data object LiveGuideRoute

/** LS-05 «Programmsuche» (`14` 3.5; mockup `#/live/guide/search?q=&genre=&when=`); [now]: «Wann: Jetzt» (from «Nach Genre»). */
@Serializable
data class LiveSearchRoute(val q: String = "", val genre: String? = null, val now: Boolean = false) {
    val query: LiveProgrammeQuery
        get() = LiveProgrammeQuery(text = q, genres = listOfNotNull(genre), whenStarts = if (now) LiveWhen.Now else LiveWhen.Week)
}

/** LS-06 «Sendungsdetails» (`14` 3.6; mockup `#/live/programs/:id`) of the programme [ref] (`LiveProgrammeRef`). */
@Serializable
data class LiveProgrammeRoute(val ref: String)

/** LS-15 «Senderprogramm» (`14` 3.15; mockup `#/live/guide/channel/:id`). */
@Serializable
data class LiveDayRoute(val channelId: Long)

/** LS-13 «Erinnerungen» (`14` 3.13; mockup `#/live/reminders`). */
@Serializable
data object LiveRemindersRoute

/** The pages of the area with the chip row: a tab replaces them ([com.slouchcat.app.mobile.shell.Navigator.openTab]). */
val LIVE_AREA: Set<KClass<*>> = setOf(LiveStartRoute::class, LiveChannelsRoute::class, LiveFavoritesRoute::class, LiveGuideRoute::class, LiveRemindersRoute::class, LiveRecordingsRoute::class, LiveScheduledRoute::class, LiveRulesRoute::class)

/** Every page of Live-TV: the media entry is marked on each of them. */
val LIVE_ROUTES: Set<KClass<*>> = LIVE_AREA + LIVE_RECORDING_ROUTES + LIVE_RULE_ROUTES + setOf(LiveWatchRoute::class, LiveSearchRoute::class, LiveProgrammeRoute::class, LiveDayRoute::class)
