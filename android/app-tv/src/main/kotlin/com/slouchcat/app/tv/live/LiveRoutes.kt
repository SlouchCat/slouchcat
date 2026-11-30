package com.slouchcat.app.tv.live

import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
import kotlinx.serialization.Serializable

/** LS-01 «Live-TV-Start» (concept 28 `14` 3.1; mockup `#/live`). */
@Serializable
data object LiveStartRoute

/** LS-02 «Senderübersicht» with its filter (`14` 3.2; mockup `#/live/channels`), since stage 1b with a group. */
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
