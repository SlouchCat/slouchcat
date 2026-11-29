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

/** LS-02 «Senderübersicht» with its filter (`14` 3.2; mockup `#/live/channels`). */
@Serializable
data class LiveChannelsRoute(val q: String = "", val country: String? = null, val language: String? = null, val favorites: Boolean = false) {
    val query: LiveQuery get() = LiveQuery(text = q, country = country, language = language, favorites = favorites)
}

/** LS-03 «Meine Sender» (`14` 3.3; mockup `#/live/channels/favorites`). */
@Serializable
data object LiveFavoritesRoute

/**
 * LS-07 «Live-Player» (`14` 4.5; mockup `#/live/watch/:id`): [channelId] and the zap list it came
 * from ([list]: `all`, `fav`, `recent`, `filter` with [q], [country], [language], [favorites]).
 */
@Serializable
data class LiveWatchRoute(
    val channelId: Long,
    val list: String = ALL,
    val q: String = "",
    val country: String? = null,
    val language: String? = null,
    val favorites: Boolean = false,
) {
    val zapList: LiveZapList
        get() = when (list) {
            FAVORITES -> LiveZapList.Favorites
            RECENT -> LiveZapList.Recent
            FILTER -> LiveZapList.of(LiveQuery(text = q, country = country, language = language, favorites = favorites))
            else -> LiveZapList.All
        }

    companion object {
        const val ALL = "all"
        const val FAVORITES = "fav"
        const val RECENT = "recent"
        const val FILTER = "filter"

        /** The player on [channelId] with [list] as its zap list. */
        fun of(channelId: Long, list: LiveZapList): LiveWatchRoute = when (list) {
            LiveZapList.All -> LiveWatchRoute(channelId)
            LiveZapList.Favorites -> LiveWatchRoute(channelId, FAVORITES)
            LiveZapList.Recent -> LiveWatchRoute(channelId, RECENT)
            is LiveZapList.Filtered -> LiveWatchRoute(channelId, FILTER, list.query.text, list.query.country, list.query.language, list.query.favorites)
        }
    }
}

/** The pages of the area with the chip row: a tab replaces them ([com.slouchcat.app.mobile.shell.Navigator.openTab]). */
val LIVE_AREA: Set<KClass<*>> = setOf(LiveStartRoute::class, LiveChannelsRoute::class, LiveFavoritesRoute::class)

/** Every page of Live-TV: the media entry is marked on each of them. */
val LIVE_ROUTES: Set<KClass<*>> = LIVE_AREA + LiveWatchRoute::class
