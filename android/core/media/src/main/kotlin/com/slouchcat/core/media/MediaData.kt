package com.slouchcat.core.media

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.media.data.ApiAudioRepository
import com.slouchcat.core.media.data.ApiChannelsRepository
import com.slouchcat.core.media.data.ApiCollectionsRepository
import com.slouchcat.core.media.data.ApiRadioRepository
import com.slouchcat.core.media.data.ApiRecordingsRepository
import com.slouchcat.core.media.data.AudioRepository
import com.slouchcat.core.media.data.ApiDetailRepository
import com.slouchcat.core.media.data.ApiHomeRepository
import com.slouchcat.core.media.data.ApiLibraryRepository
import com.slouchcat.core.media.data.ApiMyListsRepository
import com.slouchcat.core.media.data.ApiNotificationsRepository
import com.slouchcat.core.media.data.ApiPersonRepository
import com.slouchcat.core.media.data.ApiProfileSettingsRepository
import com.slouchcat.core.media.data.ApiSearchRepository
import com.slouchcat.core.media.data.ApiWishesRepository
import com.slouchcat.core.media.data.ChannelsRepository
import com.slouchcat.core.media.data.CollectionsRepository
import com.slouchcat.core.media.data.DetailRepository
import com.slouchcat.core.media.data.HomeRepository
import com.slouchcat.core.media.data.ItemRepository
import com.slouchcat.core.media.data.LibraryRepository
import com.slouchcat.core.media.data.MyListsRepository
import com.slouchcat.core.media.data.NotificationsRepository
import com.slouchcat.core.media.data.PersonRepository
import com.slouchcat.core.media.data.ProfileSettingsRepository
import com.slouchcat.core.media.data.RadioRepository
import com.slouchcat.core.media.data.RecordingsRepository
import com.slouchcat.core.media.data.SearchRepository
import com.slouchcat.core.media.data.WishesRepository
import okhttp3.Call

/**
 * Everything a page of the phone or the TV app reads about titles, people, lists and profiles: the
 * repositories over the generated client and the counts the shell shows next to its entries. One
 * per app graph ([of]); the repositories are stateless, the counts live as long as the graph.
 *
 * A page never builds a repository itself; it takes the one of its graph (`graph.media`: the app
 * graph holds one, built on first use from [api] or from what a test gave the graph's constructor,
 * `MediaData.api(api, http).copy(home = FakeHome())`).
 * Every answer passed the visibility layer of the active profile on the server; not visible is 404
 * (`ApiResult.NotFound`, rules 2 and 12).
 */
data class MediaData(
    val home: HomeRepository,
    val library: LibraryRepository,
    /** `getItem` and the watchlist; the start page and the lists change «Merken» through it. */
    val items: ItemRepository,
    /** The detail pages: [items] plus trailers, «gesehen» and «Empfehlen». */
    val detail: DetailRepository,
    val person: PersonRepository,
    val search: SearchRepository,
    val myLists: MyListsRepository,
    val collections: CollectionsRepository,
    val profiles: ProfileSettingsRepository,
    /** Audiobook series and the episodes of a podcast (stage 7). */
    val audio: AudioRepository,
    /** The web radio's catalogue, favourites and «Jetzt läuft» (stage 7). */
    val radio: RadioRepository,
    /** «Wünsche» through Seerr (stage 8): rights, «Entdecken», a title outside the library, «Meine Wünsche». */
    val wishes: WishesRepository,
    /** The inbox and the announcements of the profile (stage 8). */
    val notifications: NotificationsRepository,
    /** The channels of the account and the push subscription of this device (stage 8). */
    val channels: ChannelsRepository,
    /** The TV recordings of the account (concept 32, package 7): views, one recording, rules, orders, correction. */
    val recordings: RecordingsRepository,
    /** «Merkliste» in the media choice and «Mehr»: every page that changes the list adjusts it. */
    val watchlistCount: LiveCount = LiveCount(),
    /** «Sammlungen» in the media choice. */
    val collectionsCount: LiveCount = LiveCount(),
    /** «Profile verwalten» in «Mehr». */
    val profilesCount: LiveCount = LiveCount(),
    /** The unread entries of the inbox: the badge of the bell on «Start» (stage 8). */
    val unreadCount: LiveCount = LiveCount(),
    /** The open wishes of the profile: the number at «Meine Wünsche» (stage 8). */
    val openWishesCount: LiveCount = LiveCount(),
) {
    /** Forgets the counts (another profile, signed out): the shell reads them again for the next one. */
    fun clearCounts() {
        watchlistCount.set(null)
        collectionsCount.set(null)
        profilesCount.set(null)
        unreadCount.set(null)
        openWishesCount.set(null)
    }

    companion object {
        /** The repositories over the generated client of one app graph. */
        fun api(api: ApiCaller, http: Call.Factory): MediaData {
            val detail = ApiDetailRepository(api, http)
            return MediaData(
                home = ApiHomeRepository(api, http),
                library = ApiLibraryRepository(api, http),
                items = detail,
                detail = detail,
                person = ApiPersonRepository(api, http),
                search = ApiSearchRepository(api, http),
                myLists = ApiMyListsRepository(api, http),
                collections = ApiCollectionsRepository(api, http),
                profiles = ApiProfileSettingsRepository(api, http),
                audio = ApiAudioRepository(api, http),
                radio = ApiRadioRepository(api, http),
                wishes = ApiWishesRepository(api, http),
                notifications = ApiNotificationsRepository(api, http),
                channels = ApiChannelsRepository(api, http),
                recordings = ApiRecordingsRepository(api, http),
            )
        }
    }
}
