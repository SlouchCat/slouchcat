package com.slouchcat.app.tv.live

import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
import kotlinx.serialization.Serializable

/** LS-01 «Live-TV-Start» (concept 28 `14` 3.1; mockup `#/live`). */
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
