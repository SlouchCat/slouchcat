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
import com.slouchcat.core.api.map
import com.slouchcat.core.player.LiveTvController
import com.slouchcat.core.player.LiveTvError
import com.slouchcat.core.player.LiveTvPlayer
import com.slouchcat.core.player.LiveTvState
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import okhttp3.Call
import okhttp3.HttpUrl

/** `listLiveChannels`: the enabled channels the profile may watch, by name, then id (the server decides). */
fun interface LiveChannels {
    suspend fun list(): ApiResult<List<LiveChannel>>
}

class ApiLiveChannels(private val api: ApiCaller, private val http: Call.Factory, private val server: () -> HttpUrl?) : LiveChannels {
    override suspend fun list(): ApiResult<List<LiveChannel>> {
        val base = server() ?: return ApiResult.SignedOut
        return api.call("livetv") { SlouchcatApi.create(::LiveApi, base, http).listLiveChannels() }.map { it.channels }
    }
}

/** Where the channel list stands. */
sealed interface ChannelList {
    data object Loading : ChannelList

    /** The channel that plays: the first of the list (package 1 has no list and no zapping). */
    data class Ready(val channel: LiveChannel) : ChannelList

    /** No channel is set up (or none enabled). */
    data object NoChannel : ChannelList

    /** 404: the profile may not watch TV. */
    data object NotAllowed : ChannelList

    /** No answer, or another failure: «Nochmals». */
    data object Failed : ChannelList
}

/** What [LiveTvScreen] draws. */
data class LiveTvUi(
    val list: ChannelList = ChannelList.Loading,
    val live: LiveTvState = LiveTvState(),
)

/**
 * «Fernsehen» (concept 31, package 1; plan E.2): loads the channel list once, plays its first
 * channel in full screen through [LiveTvController] and ends the request when the page goes. A
 * lost session or a too old app found by the stream goes to the app's [SessionEvents], like an API
 * call's.
 */
class LiveTvViewModel(
    private val channels: LiveChannels,
    /** The player of the page (its surface); released with the ViewModel. */
    val player: LiveTvPlayer,
    streamUrl: (channelId: Long) -> String?,
    private val sessionEvents: SessionEvents,
    private val epoch: () -> Long,
    clock: () -> Long,
) : ViewModel() {
    private val controller = LiveTvController(viewModelScope, player, streamUrl, clock)
    private val list = MutableStateFlow<ChannelList>(ChannelList.Loading)

    /** The page is in front: only then a request may open (a list that answers later waits for it). */
    private var foreground = true

    val ui: StateFlow<LiveTvUi> = combine(list, controller.state, ::LiveTvUi)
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
    }

    private fun load() {
        list.value = ChannelList.Loading
        viewModelScope.launch {
            list.value = when (val answer = channels.list()) {
                is ApiResult.Ok -> answer.value.firstOrNull()?.let { ChannelList.Ready(it) } ?: ChannelList.NoChannel
                ApiResult.NotFound -> ChannelList.NotAllowed
                // 401 and 426 reached the session events through the API call.
                else -> ChannelList.Failed
            }
            (list.value as? ChannelList.Ready)?.takeIf { foreground }?.let { controller.start(it.channel.id) }
        }
    }

    /** «Nochmals»: the list again, or a new sequence of attempts for the channel. */
    fun retry() {
        if (list.value is ChannelList.Ready) controller.retry() else load()
    }

    /**
     * Home, the screen saver, standby, another input of the TV: the request ends and the player gives
     * its decoders back. A message stays as it is: its request already ended.
     */
    fun onBackground() {
        foreground = false
        if (controller.state.value.error == null) controller.stop()
        player.background()
    }

    /**
     * Back in front: the channel again (nothing while it plays already). A refusal without
     * «Nochmals» (a limit, no right, the device cannot play it) stays: the return does not ask again.
     */
    fun onForeground() {
        foreground = true
        val ready = list.value as? ChannelList.Ready ?: return
        if (controller.state.value.error?.offersRetry == false) return
        controller.start(ready.channel.id)
    }

    override fun onCleared() = controller.close()
}
