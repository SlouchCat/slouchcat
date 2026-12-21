package com.slouchcat.app.tv.livetv

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SessionEvent
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGroup
import com.slouchcat.core.player.LiveAudioTrack
import com.slouchcat.core.player.LiveFavorites
import com.slouchcat.core.player.LiveListRefresh
import com.slouchcat.core.player.LivePauseCalls
import com.slouchcat.core.player.LiveTvController
import com.slouchcat.core.player.LiveTvError
import com.slouchcat.core.player.LiveTvPlayer
import com.slouchcat.core.player.LiveTvState
import com.slouchcat.core.player.LiveTvZapping
import com.slouchcat.core.player.ZapChannel
import com.slouchcat.core.player.ZapState
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.async
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import okhttp3.Call
import okhttp3.HttpUrl
import java.time.Instant

/** `listLiveChannels`: the enabled channels the profile may watch, by number, and their groups (the server decides). */
fun interface LiveChannels {
    suspend fun list(): ApiResult<LiveChannelList>
}

class ApiLiveChannels(private val api: ApiCaller, private val http: Call.Factory, private val server: () -> HttpUrl?) : LiveChannels {
    override suspend fun list(): ApiResult<LiveChannelList> {
        val base = server() ?: return ApiResult.SignedOut
        return api.call("livetv") { SlouchcatApi.create(::LiveApi, base, http).listLiveChannels() }
    }
}

/** The channel watched last on this device (B.13): the page «Fernsehen» starts at it, the picture plays it when no line chose another. */
interface LastLiveChannel {
    suspend fun read(): Long?

    suspend fun write(channelId: Long)

    /** Remembers nothing. */
    object None : LastLiveChannel {
        override suspend fun read(): Long? = null

        override suspend fun write(channelId: Long) = Unit
    }
}

/** Where the channel list stands. */
sealed interface ChannelList {
    data object Loading : ChannelList

    /** The channels by number and their groups in the order of the server. */
    data class Ready(val channels: List<LiveChannel>, val groups: List<LiveGroup>) : ChannelList

    /** No channel is set up (or none enabled). */
    data object NoChannel : ChannelList

    /** 404: the profile may not watch TV. */
    data object NotAllowed : ChannelList

    /** No answer, or another failure: «Nochmals». */
    data object Failed : ChannelList
}

/** A choice of the group row of the list (11.5): «Favoriten», «Alle», a group of the server. */
sealed interface LiveTvGroup {
    /** The stars of the active profile (K31-F-52). */
    data object Favorites : LiveTvGroup

    data object All : LiveTvGroup

    /** A group of the server by its id (a channel may be in several); [name] is what the chip says. */
    data class Named(val id: Long, val name: String) : LiveTvGroup

    /**
     * The channels of this group in [list]: «Favoriten» and «Alle» by number, a group of the server
     * in its order (`channelIds`); an id without a channel in the list is passed over.
     */
    fun channelsIn(list: ChannelList.Ready): List<LiveChannel> = when (this) {
        Favorites -> list.channels.filter(LiveChannel::favorite)
        All -> list.channels
        is Named -> {
            val byId = list.channels.associateBy(LiveChannel::id)
            list.groups.firstOrNull { it.id == id }?.channelIds.orEmpty().mapNotNull(byId::get)
        }
    }
}

/** A message of the page that shows once (a toast). */
sealed interface LiveTvMessage {
    /** The server did not take a star: it is back as it was ([offline]: no connection). */
    data class FavoriteFailed(val name: String) : LiveTvMessage
}

/** What [LiveTvScreen] draws. */
data class LiveTvUi(
    /** The list with the stars as the page shows them (a change shows before the server answers). */
    val list: ChannelList = ChannelList.Loading,
    val live: LiveTvState = LiveTvState(),
    val zap: ZapState = ZapState(),
    /** The group chosen in the list, the ring of up and down. */
    val group: LiveTvGroup = LiveTvGroup.All,
    /** The sound tracks of the stream that plays (21.6). */
    val audio: List<LiveAudioTrack> = emptyList(),
) {
    private val channels get() = (list as? ChannelList.Ready)?.channels.orEmpty()

    /** The channel the last choice named (6.4: shown at once), else the one that plays. */
    val channel: LiveChannel? get() = (zap.channelId ?: live.channelId)?.let { id -> channels.firstOrNull { it.id == id } }

    /** The channels of [group]. */
    val shown: List<LiveChannel> get() = (list as? ChannelList.Ready)?.let(group::channelsIn).orEmpty()

    /**
     * The group row (11.5, B.30): «Favoriten» first while the profile has one (or while it is
     * chosen, so the focus keeps its place when the last star goes), «Alle», the server's groups.
     */
    val groups: List<LiveTvGroup> get() {
        val ready = list as? ChannelList.Ready ?: return emptyList()
        val favorites = LiveTvGroup.Favorites.takeIf { group == it || ready.channels.any(LiveChannel::favorite) }
        return listOfNotNull(favorites, LiveTvGroup.All) + ready.groups.map { LiveTvGroup.Named(it.id, it.name) }
    }

    /** The channels named by 409 `live_slots_busy` that the profile may watch along. */
    val running: List<LiveChannel> get() = live.running.mapNotNull { id -> channels.firstOrNull { it.id == id } }
}

/**
 * «Fernsehen» (concept 31, packages 1 and 3; concept 32 E-M2 and E-M17): loads the channel list
 * once for the page «Fernsehen» and the live picture above it, and plays only while the picture is
 * open ([openPicture], [closePicture]): opening the list asks for no reception. The picture starts
 * with the channel chosen on the list, else the one watched last on this device ([lastSeen]) or the
 * one with the smallest number (B.13), and zaps through
 * [LiveTvZapping] in the ring of the chosen group. The request names the decoders of the device
 * ([codecs], B.23). It ends when the page goes. A lost session or a too old app found by the stream
 * goes to the app's [SessionEvents], like an API call's. Now and next follow the programme
 * boundaries ([LiveListRefresh], 11.1): the list loads again beside the picture, on the clock
 * [wallClock], and keeps the channel, the group and what the list shows. Package 8: the star of a
 * channel ([favorites], [toggleFavorite]) and the group «Favoriten»; the sound tracks of the
 * stream ([selectAudio]).
 */
class LiveTvViewModel(
    private val channels: LiveChannels,
    /** The player of the page (its surface); released with the ViewModel. */
    val player: LiveTvPlayer,
    streamUrl: (channelId: Long) -> String?,
    private val sessionEvents: SessionEvents,
    private val epoch: () -> Long,
    clock: () -> Long,
    private val codecs: suspend () -> String? = { null },
    private val last: LastLiveChannel = LastLiveChannel.None,
    wallClock: () -> Instant = Instant::now,
    private val favorites: LiveFavorites,
    /** `setLivePause` (12): pause, play on behind live, leave the pause. */
    pauses: LivePauseCalls = LivePauseCalls.None,
    /** Where the end of a pause is sent when the page goes (outlives the ViewModel); `null`: the ViewModel's own. */
    leave: CoroutineScope? = null,
) : ViewModel() {
    private var decoders: String? = null
    private val controller = LiveTvController(viewModelScope, player, streamUrl, clock, codecs = { decoders }, pauses = pauses, leave = leave ?: viewModelScope)
    private val zapping = LiveTvZapping(viewModelScope, controller)
    private val list = MutableStateFlow<ChannelList>(ChannelList.Loading)
    private val group = MutableStateFlow<LiveTvGroup>(LiveTvGroup.All)

    /** Stars set or taken away whose answer is still out: they show at once (K31-F-52). */
    private val starring = MutableStateFlow<Map<Long, Boolean>>(emptyMap())
    private val notes = Channel<LiveTvMessage>(Channel.BUFFERED)

    /** What the page says once: a star the server did not take. */
    val messages: Flow<LiveTvMessage> = notes.receiveAsFlow()

    /** The app is in front (started, its output there): only then a request may open; a list that answers later waits for it. */
    private val foreground = MutableStateFlow(true)

    /** The live picture is open (E-M17): only then a request may open at all (E-M2). */
    private val pictureOpen = MutableStateFlow(false)

    /** The channel a line of the page «Fernsehen» chose while the picture was closed: the picture opens with it. */
    private var chosen: Long? = null

    /** The page «Fernsehen» shows the list: now and next follow there as well (11.1). */
    private val pageShown = MutableStateFlow(false)

    private val _lastSeen = MutableStateFlow<Long?>(null)

    /** The channel watched last on this device, when the list still has it: the start of the page and its mark «Zuletzt gesehen». */
    val lastSeen: StateFlow<Long?> = _lastSeen

    private val _returned = MutableStateFlow<Long?>(null)

    /** The channel shown when the picture closed: the page puts its focus on its line ([returnTaken]). */
    val returned: StateFlow<Long?> = _returned

    /** The channel list is open over the picture. */
    private val listShown = MutableStateFlow(false)

    private val refresh = LiveListRefresh(viewModelScope, wallClock, reload = ::reload)

    /** The channel «Fernsehen» starts with. */
    private var first: Long? = null

    /** The list with the stars whose answer is out. */
    private val starred = combine(list, starring, ::withStars)

    val ui: StateFlow<LiveTvUi> = combine(starred, controller.state, zapping.state, group, player.audio, ::LiveTvUi)
        .stateIn(viewModelScope, SharingStarted.Eagerly, LiveTvUi())

    init {
        load()
        viewModelScope.launch {
            controller.state.map { it.error }.distinctUntilChanged().collect { error ->
                when (error) {
                    LiveTvError.SignedOut -> sessionEvents.report(SessionEvent.SignedOut, epoch())
                    LiveTvError.AppTooOld -> sessionEvents.report(SessionEvent.AppTooOld, epoch())
                    else -> Unit
                }
            }
        }
        viewModelScope.launch {
            controller.state.filter { it.playing }.map { it.channelId }.distinctUntilChanged().collect { id ->
                id ?: return@collect
                last.write(id)
                _lastSeen.value = id
            }
        }
        viewModelScope.launch {
            combine(controller.state, zapping.state, foreground, listShown, pageShown) { live, zap, front, shown, page ->
                val watching = live.playing || live.paused || live.behind
                refresh.active(page || (front && (shown || watching)))
                // From the key until the first picture of the channel (K31-F-44).
                val chosen = zap.channelId != null && zap.channelId != live.channelId
                refresh.changing(chosen || (live.channelId != null && live.error == null && !watching))
            }.collect()
        }
    }

    private fun load() {
        list.value = ChannelList.Loading
        viewModelScope.launch {
            val facts = async { runCatching { codecs() }.getOrNull() }
            val answer = channels.list()
            decoders = facts.await()
            list.value = when (answer) {
                is ApiResult.Ok -> answer.value.takeIf { it.channels.isNotEmpty() }?.let { ChannelList.Ready(it.channels.sortedBy(LiveChannel::number), it.groups) } ?: ChannelList.NoChannel
                ApiResult.NotFound -> ChannelList.NotAllowed
                // 401 and 426 reached the session events through the API call.
                else -> ChannelList.Failed
            }
            val ready = list.value as? ChannelList.Ready ?: return@launch
            ring()
            refresh.follow(ready.channels)
            val remembered = last.read()?.takeIf { id -> ready.channels.any { it.id == id } }
            _lastSeen.value = remembered
            first = remembered ?: ready.channels.first().id
            // Only a picture opened before the list answered plays now (E-M2).
            if (foreground.value && pictureOpen.value) {
                (chosen ?: first)?.let(zapping::play)
                chosen = null
            }
        }
    }

    /**
     * The list again at a programme boundary: the new now and next, the same channel, group and
     * ring; nothing opens or ends a request. A failure or an empty answer keeps what is shown.
     */
    private suspend fun reload(): List<LiveChannel>? {
        val answer = channels.list() as? ApiResult.Ok ?: return null
        val fresh = answer.value.channels.takeIf { it.isNotEmpty() }?.sortedBy(LiveChannel::number) ?: return null
        if (list.value !is ChannelList.Ready) return null
        list.value = ChannelList.Ready(fresh, answer.value.groups)
        // A group renamed meanwhile stays chosen under its new name (same id).
        (group.value as? LiveTvGroup.Named)?.let { chosen -> answer.value.groups.firstOrNull { it.id == chosen.id }?.let { group.value = LiveTvGroup.Named(it.id, it.name) } }
        ring()
        return fresh
    }

    private fun ring() {
        val ready = withStars(list.value, starring.value) as? ChannelList.Ready ?: return
        zapping.channels(ready.channels.map(::zap), group.value.channelsIn(ready).map(::zap))
    }

    /**
     * The star of a channel (11.5, K31-F-52): shows at once, and goes back with a message when the
     * server does not take it. One change per channel at a time.
     */
    fun toggleFavorite(channelId: Long) {
        val ready = withStars(list.value, starring.value) as? ChannelList.Ready ?: return
        if (channelId in starring.value) return
        val channel = ready.channels.firstOrNull { it.id == channelId } ?: return
        val name = channel.name
        val on = !channel.favorite
        starring.update { it + (channelId to on) }
        ring()
        viewModelScope.launch {
            val answer = favorites.set(channelId, on)
            if (answer is ApiResult.Ok) {
                (list.value as? ChannelList.Ready)?.let { now -> list.value = now.copy(channels = now.channels.map { if (it.id == channelId) it.copy(favorite = on) else it }) }
            }
            starring.update { it - channelId }
            ring()
            if (answer !is ApiResult.Ok) notes.send(LiveTvMessage.FavoriteFailed(name))
        }
    }

    /** A sound track of the stream, by its place in [LiveTvUi.audio] (21.6). */
    fun selectAudio(index: Int) = player.selectAudio(index)

    /** «Nochmals»: the list again, or a new sequence of attempts for the channel. */
    fun retry() {
        if (list.value is ChannelList.Ready) controller.retry() else load()
    }

    /** A line of the list over the picture, a channel to watch along: plays at once. */
    fun play(channelId: Long) = zapping.play(channelId)

    /**
     * A line of the page «Fernsehen» (or the guide over it): [openPicture] starts this channel. A
     * second OK that comes after the picture opened is no choice: the picture zaps on its own, and
     * the return from the background plays the channel zapped to (H-2 of the review of 7c).
     */
    fun choose(channelId: Long) {
        if (pictureOpen.value) return
        chosen = channelId
    }

    /**
     * The live picture opened (E-M17): the channel chosen on the page, else the one that played,
     * else the one «Fernsehen» starts with. A list still on its way plays it once it answers.
     */
    fun openPicture() {
        pictureOpen.value = true
        if (list.value !is ChannelList.Ready || !foreground.value) return
        (chosen ?: zapping.state.value.channelId ?: first)?.let(zapping::play)
        chosen = null
    }

    /**
     * Back from the picture to the page: the request ends (and a pause on the server), the player
     * gives its decoders back; the list and its group stay. A message ends with it.
     */
    fun closePicture() {
        _returned.value = ui.value.channel?.id
        pictureOpen.value = false
        listShown.value = false
        chosen = null
        zapping.cancel()
        // The picture's own lifecycle stopped first and ended the request already (onBackground).
        if (!foreground.value && controller.state.value.error == null) return
        controller.stop()
        player.background()
    }

    /** The page put its focus on the line of [returned]. */
    fun returnTaken() {
        _returned.value = null
    }

    /** The marks of the recordings changed (an order, a call-off): the list again, as at a programme boundary. */
    fun refreshMarks() {
        viewModelScope.launch { reload() }
    }

    /** The page «Fernsehen» shows or hides its list (its lifecycle): now and next follow while it shows. */
    fun pageShown(shown: Boolean) {
        pageShown.value = shown
    }

    /** Up, Down, Channel +/− in full screen ([repeat]: a held key). */
    fun step(delta: Int, repeat: Boolean) = zapping.step(delta, repeat)

    fun release() = zapping.release()

    /** Play/Pause in full screen: pause, or play on behind live (12). */
    fun togglePause() = controller.togglePause()

    /** Fast-forward: back to the live edge. */
    fun live() = controller.live()

    fun digit(digit: Int) = zapping.digit(digit)

    /** OK during a direct entry; `false`: none is open. */
    fun confirm(): Boolean = zapping.confirm()

    /** The channel list opened or closed over the picture: while it shows, now and next follow (11.1). */
    fun listShown(shown: Boolean) {
        listShown.value = shown
    }

    /** The group of the list: its channels are the ring from now on. */
    fun chooseGroup(choice: LiveTvGroup) {
        group.value = choice
        ring()
    }

    /**
     * Home, the screen saver, standby, another input of the TV: the request ends and the player gives
     * its decoders back. A message stays as it is: its request already ended.
     */
    fun onBackground() {
        foreground.value = false
        zapping.cancel()
        if (controller.state.value.error == null) controller.stop()
        player.background()
    }

    /**
     * Back in front: the channel again (nothing while it plays already). A refusal without
     * «Nochmals» (a limit, no right, the device cannot play it) stays: the return does not ask again.
     */
    fun onForeground() {
        foreground.value = true
        if (!pictureOpen.value || list.value !is ChannelList.Ready) return
        if (controller.state.value.error?.offersRetry == false && chosen == null) return
        (chosen ?: zapping.state.value.channelId ?: first)?.let(zapping::play)
        chosen = null
    }

    override fun onCleared() = controller.close()

    private companion object {
        fun withStars(list: ChannelList, stars: Map<Long, Boolean>): ChannelList {
            if (list !is ChannelList.Ready || stars.isEmpty()) return list
            return list.copy(channels = list.channels.map { channel -> stars[channel.id]?.let { channel.copy(favorite = it) } ?: channel })
        }

        fun zap(channel: LiveChannel) = ZapChannel(channel.id, channel.number, channel.scarce, channel.unplayable != null)
    }
}
