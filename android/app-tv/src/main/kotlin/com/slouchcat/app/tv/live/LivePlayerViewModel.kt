package com.slouchcat.app.tv.live

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.media.data.all
import com.slouchcat.core.media.data.zapList
import com.slouchcat.core.media.data.zapLists
import com.slouchcat.core.player.LiveController
import com.slouchcat.core.player.LiveMessage
import com.slouchcat.core.player.LiveState
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/** What the live player shows besides the session: the zap lists and every channel (the number entry). */
data class LivePlayerUi(
    /** The list «next» and «previous» go through (`14` 4.8: the list it came from). */
    val list: LiveZapList,
    /** The lists the channel list offers, the one it came from first, then all, «Meine Sender» and the groups. */
    val lists: List<LiveZapList>,
    /** The channels of [list] (also while the session has not started). */
    val zap: List<LiveChannel> = emptyList(),
    /** Every channel the profile sees: the channel numbers. */
    val all: List<LiveChannel> = emptyList(),
    /** The chosen channel is not (or no longer) offered: «Diesen Sender gibt es nicht mehr». */
    val missing: Boolean = false,
)

/**
 * LS-07 of the TV app (concept 28 `14` 4.5, 4.8; mockup `#/live/watch/:id`): the [LiveController] of
 * the page (one player for every switch), the zap list it came from and the other lists of the
 * channel list (since stage 1b also the groups: «aus einer Gruppe durch die Gruppe»), every channel
 * for the number entry, «letzter Sender» ([last]). Leaving the page ends the session ([onCleared]).
 */
class LivePlayerViewModel(
    private val route: LiveWatchRoute,
    private val repository: LiveRepository,
    private val server: () -> HttpUrl?,
    controller: (CoroutineScope) -> LiveController,
) : ViewModel() {
    val live: LiveController = controller(viewModelScope)
    val state: StateFlow<LiveState> = live.state
    val messages: Flow<LiveMessage> = live.messages

    private val _ui = MutableStateFlow(LivePlayerUi(list = route.zapList, lists = listOf(route.zapList, LiveZapList.All, LiveZapList.Favorites).distinct()))
    val ui: StateFlow<LivePlayerUi> = _ui.asStateFlow()

    /** The channel before the current one (LAST_CHANNEL). */
    private var previous: LiveChannel? = null

    /** Called by the page's owner when the profile or the session ends: the session ends first. */
    var ended = false
        private set

    init {
        load()
    }

    private fun load() {
        val base = server() ?: return
        viewModelScope.launch {
            val zap = (repository.zapList(base, route.zapList) as? ApiResult.Ok)?.value.orEmpty()
            val all = if (route.zapList == LiveZapList.All) zap else (repository.all(base, LiveQuery()) as? ApiResult.Ok)?.value.orEmpty()
            val list = zap.ifEmpty { all }
            _ui.update { it.copy(zap = list, all = all, missing = false) }
            val channel = list.firstOrNull { it.id == route.channelId }
                ?: all.firstOrNull { it.id == route.channelId }
                ?: (repository.channel(base, route.channelId) as? ApiResult.Ok)?.value
            if (channel == null) {
                _ui.update { it.copy(missing = true) }
                return@launch
            }
            live.start(channel, list)
            // The groups of the list choice after the start: tuning in waits for nothing.
            val lists = repository.zapLists(base, route.zapList)
            _ui.update { it.copy(lists = lists) }
        }
    }

    /** A channel of the list or the number entry. */
    fun select(channel: LiveChannel) {
        val current = state.value.channel
        if (current != null && current.id != channel.id) previous = current
        _ui.update { it.copy(missing = false) }
        live.select(channel)
    }

    fun zap(direction: Int) {
        state.value.channel?.let { previous = it }
        live.zap(direction)
    }

    /** LAST_CHANNEL: back to the channel before. */
    fun last() {
        previous?.let(::select)
    }

    fun retry() {
        if (_ui.value.missing || state.value.channel == null) load() else live.retry()
    }

    /** The next list of the channel list («Liste: Meine Sender ▾»). */
    fun cycleList() {
        val base = server() ?: return
        val lists = _ui.value.lists
        val next = lists[(lists.indexOf(_ui.value.list) + 1) % lists.size]
        _ui.update { it.copy(list = next) }
        viewModelScope.launch {
            val channels = (repository.zapList(base, next) as? ApiResult.Ok)?.value ?: return@launch
            if (_ui.value.list != next) return@launch
            _ui.update { it.copy(zap = channels) }
            live.setList(channels)
        }
    }

    fun onBackground() = live.onBackground()

    fun onForeground() = live.onForeground()

    /** Ends the session now (a profile change, a sign-out); the job of `endLiveSession`. */
    fun end(): Job? {
        ended = true
        return live.close()
    }

    override fun onCleared() {
        live.close()
    }
}
