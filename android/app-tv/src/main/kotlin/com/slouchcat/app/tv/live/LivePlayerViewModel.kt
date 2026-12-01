package com.slouchcat.app.tv.live

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.media.data.all
import com.slouchcat.core.media.data.contract
import com.slouchcat.core.media.data.zapList
import com.slouchcat.core.media.data.zapLists
import com.slouchcat.core.player.LiveAskStore
import com.slouchcat.core.player.LiveController
import com.slouchcat.core.player.LiveMessage
import com.slouchcat.core.player.LivePosition
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.LiveSeekEnd
import com.slouchcat.core.player.LiveShiftMessage
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.player.MemoryLiveAskStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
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
    /** The channel that plays with what runs on it now and next (stage 2, the banner); absent on an older server. */
    val nowNext: LiveChannel? = null,
    /** The player asks before a switch away from a shifted position (LD-10; «Nicht mehr fragen» turns it off on this device). */
    val ask: Boolean = true,
    /** A switch chosen from a list waits for the answer of LD-10 (stage 4). */
    val question: LiveChannel? = null,
)

/**
 * LS-07 of the TV app (concept 28 `14` 4.5, 4.8; mockup `#/live/watch/:id`): the [LiveController] of
 * the page (one player for every switch), the zap list it came from and the other lists of the
 * channel list (since stage 1b also the groups: «aus einer Gruppe durch die Gruppe»), every channel
 * for the number entry, «letzter Sender» ([last]). Leaving the page ends the session ([onCleared]).
 * Since stage 4 the time shift of the controller and LD-10: a channel chosen from a list ([pick])
 * from a shifted position waits for [answer]; «Nicht mehr fragen» is kept in [askStore].
 */
class LivePlayerViewModel(
    private val route: LiveWatchRoute,
    private val repository: LiveRepository,
    private val server: () -> HttpUrl?,
    private val askStore: LiveAskStore = MemoryLiveAskStore(),
    controller: (CoroutineScope) -> LiveController,
) : ViewModel() {
    val live: LiveController = controller(viewModelScope)
    val state: StateFlow<LiveState> = live.state
    val messages: Flow<LiveMessage> = live.messages
    val shiftMessages: Flow<LiveShiftMessage> = live.shiftMessages

    private val _ui = MutableStateFlow(LivePlayerUi(list = route.zapList, lists = listOf(route.zapList, LiveZapList.All, LiveZapList.Favorites).distinct()))
    val ui: StateFlow<LivePlayerUi> = _ui.asStateFlow()

    /** The channel before the current one (LAST_CHANNEL). */
    private var previous: LiveChannel? = null

    /** Called by the page's owner when the profile or the session ends: the session ends first. */
    var ended = false
        private set

    init {
        load()
        viewModelScope.launch { askStore.ask.collect { ask -> _ui.update { it.copy(ask = ask) } } }
        // The banner of every channel with what runs on it (`14` 4.10); again when the banner asks.
        viewModelScope.launch {
            state.map { it.channel?.id }.distinctUntilChanged().collect { id -> if (id != null) refreshNow(id) }
        }
    }

    /** Reads now and next of the channel that plays (the banner shows them); a failure keeps what was there. */
    fun refreshNow(channelId: Long? = state.value.channel?.id) {
        val base = server() ?: return
        val id = channelId ?: return
        viewModelScope.launch {
            val channel = (repository.nowNext(base, listOf(id)) as? ApiResult.Ok)?.value?.firstOrNull { it.id == id } ?: return@launch
            if (state.value.channel?.id == id) _ui.update { it.copy(nowNext = channel) }
            // Its state is newer than the one the session answered with.
            live.onRead(listOf(channel))
        }
    }

    private fun load() {
        val base = server() ?: return
        viewModelScope.launch {
            // With now and next for the channel list (stage 2); an older server sends neither.
            val zap = (repository.zapList(base, route.zapList, now = true) as? ApiResult.Ok)?.value.orEmpty()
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
            // The list as the server names it, for the preload of its neighbours (stage 3, `05` 6).
            live.start(channel, list, route.zapList.contract())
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

    /**
     * Next (+1) or previous (-1) channel of the zap list. From a shifted position ◂ and ▸ of the
     * controls ask first (LD-10, `14` 4.8) and switch the same way on «Wechseln»; a key whose
     * second press already answered the question comes [confirmed].
     */
    fun zap(direction: Int, confirmed: Boolean = false) {
        val target = LiveRules.step(state.value.list, state.value.channel?.id, direction)?.channel
        if (!confirmed && target != null && asks(target)) {
            questionZap = direction
            _ui.update { it.copy(question = target) }
            return
        }
        state.value.channel?.let { previous = it }
        live.zap(direction)
    }

    /** ◂ and ▸ waiting for the answer of LD-10: they go on as «previous» and «next». */
    private var questionZap: Int? = null

    /** Whether a switch to [channel] asks first: another channel, a shifted position, the device still asks. */
    private fun asks(channel: LiveChannel): Boolean =
        channel.id != state.value.channel?.id && state.value.error == null && _ui.value.ask && live.shifted()

    /**
     * A channel chosen from a list, the guide over the picture or a reminder: from a paused position
     * or one at least a minute behind live it asks first (LD-10, `14` 4.8), else it switches.
     */
    fun pick(channel: LiveChannel) {
        if (asks(channel)) {
            questionZap = null
            _ui.update { it.copy(question = channel) }
        } else {
            select(channel)
        }
    }

    /** The answer of LD-10: [switch] or stay; without [askAgain] the device never asks again. */
    fun answer(switch: Boolean, askAgain: Boolean = true) {
        val channel = _ui.value.question ?: return
        val direction = questionZap
        questionZap = null
        _ui.update { it.copy(question = null) }
        if (!switch) return
        if (!askAgain) viewModelScope.launch { askStore.stopAsking() }
        // ◂ and ▸ go on as «previous» and «next» while the list still leads there.
        val step = direction?.let { LiveRules.step(state.value.list, state.value.channel?.id, it) }
        if (direction != null && step?.channel?.id == channel.id) zap(direction, confirmed = true) else select(channel)
    }

    fun togglePause() = live.togglePause()

    fun seekBy(seconds: Int): LiveSeekEnd? = live.seekBy(seconds)

    fun seekTo(dateMs: Long): LiveSeekEnd? = live.seekTo(dateMs)

    fun toLive() = live.toLive()

    fun position(): LivePosition? = live.position()

    fun shifted(): Boolean = live.shifted()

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
            val channels = (repository.zapList(base, next, now = true) as? ApiResult.Ok)?.value ?: return@launch
            if (_ui.value.list != next) return@launch
            _ui.update { it.copy(zap = channels) }
            live.setList(channels, next.contract())
        }
    }

    /** The channel list, the controls or the guide over the picture are open (`zapUiOpen`, stage 3). */
    fun setZapUiOpen(open: Boolean) = live.setZapUiOpen(open)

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
