package com.slouchcat.app.tv.live

import com.slouchcat.core.media.data.LiveProgrammeQuery
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveWhen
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

/** LS-04 «Programmzeitschrift» (`14` 4.3; mockup `#/live/guide`), also the key GUIDE. */
@Serializable
data object LiveGuideRoute

/** LS-05 «Programmsuche» (`14` 3.5; mockup `#/live/guide/search?q=&genre=&when=`); [now]: «Wann: Jetzt» (from «Nach Genre»). */
@Serializable
data class LiveSearchRoute(val q: String = "", val genre: String? = null, val now: Boolean = false) {
    val query: LiveProgrammeQuery
        get() = LiveProgrammeQuery(text = q, genres = listOfNotNull(genre), whenStarts = if (now) LiveWhen.Now else LiveWhen.Week)
}

/** LS-15 «Senderprogramm» (`14` 3.15; mockup `#/live/guide/channel/:id`). */
@Serializable
data class LiveDayRoute(val channelId: Long)

/** LS-13 «Erinnerungen» (`14` 3.13; mockup `#/live/reminders`). */
@Serializable
data object LiveRemindersRoute

/** LS-08 «Meine Aufnahmen» (stage 5, `14` 3.8 TV: rows; mockup `#/live/recordings`), also the key DVR. */
@Serializable
data object LiveRecordingsRoute

/** LS-09 «Aufnahme-Detail» (`14` 3.9; mockup `#/live/recordings/:id`). */
@Serializable
data class LiveRecordingRoute(val id: String)

/**
 * LS-10 «Aufnahme-Player» (`14` 3.10; mockup `#/live/recordings/:id/play?from=`): [from] `resume`
 * (where the profile stopped, the server's place), `start` (the start of the programme), `full`
 * (the start of the pre-roll); absent: the server's place, with the question «Weiter ab …» when
 * the own progress is there.
 */
@Serializable
data class LiveRecordingPlayRoute(val id: String, val from: String? = null) {
    companion object {
        const val RESUME = "resume"
        const val START = "start"
        const val FULL = "full"
    }
}

/** LS-11 «Geplant» on its tab «Termine» (`14` 3.11; mockup `#/live/scheduled`); since stage 6 with «Serien» and «Wiederkehrend». */
@Serializable
data object LiveScheduledRoute

/**
 * LS-11 «Geplant» opened on a tab (stage 6, `14` 3.11; mockup `#/live/scheduled` with `TVS.ctab`):
 * [tab] [SERIES] or [RECURRING], the way of LS-09 «Herkunft» to the rule. The tabs of the page
 * itself change in place; [LiveScheduledRoute] opens it on «Termine».
 */
@Serializable
data class LiveScheduledTabRoute(val tab: String) {
    companion object {
        const val UPCOMING = "upcoming"
        const val SERIES = "series"
        const val RECURRING = "recurring"
    }
}

/**
 * LS-08 «Meine Aufnahmen» of one stack (stage 6, `14` 3.8 «Serien sind als Stapel
 * zusammengefasst», LS-08 `?series=`; mockup `#/live/recordings?series=`): the recordings of the
 * rule [ruleId] with its [title] and the N of the rule ([keepLast], from the stack); Back leads to
 * all recordings.
 */
@Serializable
data class LiveSeriesRecordingsRoute(val ruleId: String, val title: String, val keepLast: Int? = null)

/** LS-12 «Konflikte und Warnungen» (`14` 3.12; mockup `#/live/scheduled/warnings`). */
@Serializable
data object LiveWarningsRoute

/**
 * LS-14 «Aufnahmen meiner Profile» (`14` 3.14; mockup `#/live/recordings/profiles`), the primary
 * profile only; also reached from «Profile verwalten» without the own «Live-TV» (A-12).
 */
@Serializable
data object LiveProfileRecordingsRoute
