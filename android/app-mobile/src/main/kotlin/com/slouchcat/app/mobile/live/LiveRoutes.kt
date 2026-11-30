package com.slouchcat.app.mobile.live

import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
import kotlinx.serialization.Serializable
import kotlin.reflect.KClass

/*
 * The routes of Live-TV in the phone app (concept 28 `14` 2: `live`, `live/channels`,
 * `live/favorites`, `live/watch/{id}`), stage 1a. Only `LiveTvFeature` registers them, and only
 * while the profile has the right does an entry lead there.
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

/** The pages of the area with the chip row: a tab replaces them ([com.slouchcat.app.mobile.shell.Navigator.openTab]). */
val LIVE_AREA: Set<KClass<*>> = setOf(LiveStartRoute::class, LiveChannelsRoute::class, LiveFavoritesRoute::class)

/** Every page of Live-TV: the media entry is marked on each of them. */
val LIVE_ROUTES: Set<KClass<*>> = LIVE_AREA + LiveWatchRoute::class
