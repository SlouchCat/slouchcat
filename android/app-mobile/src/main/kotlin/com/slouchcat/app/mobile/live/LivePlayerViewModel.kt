package com.slouchcat.app.mobile.live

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

/** What the live player shows besides the session: the zap list, the lists to choose from. */
data class LivePlayerUi(
    /** The list «next» and «previous» go through (`14` 4.8: the list it came from). */
    val list: LiveZapList,
    /** The lists the sheet «Liste wählen» offers: the one it came from first, then all, «Meine Sender» and the groups. */
    val lists: List<LiveZapList>,
    /** The channels of [list] (also while the session has not started): the list under the picture. */
    val zap: List<LiveChannel> = emptyList(),
    /** The zap list is still read. */
    val loading: Boolean = true,
    /** The chosen channel is not (or no longer) offered: «Diesen Sender gibt es nicht mehr». */
    val missing: Boolean = false,
    /** The channel that plays with what runs on it now and next (stage 2, the card under the picture); absent on an older server. */
    val nowNext: LiveChannel? = null,
    /** The player asks before a switch away from a shifted position (LD-10; «Nicht mehr fragen» turns it off on this device). */
    val ask: Boolean = true,
    /** A switch waits for the answer of LD-10 (stage 4): the channel it would switch to. */
    val question: LiveChannel? = null,
)

/**
 * LS-07 of the phone app (concept 28 `14` 4.5, 4.8; mockup `handy` `#/live/watch/:id`): the
 * [LiveController] of the page (one player for every switch), the zap list it came from and the
 * other lists of the sheet «Liste wählen» (since stage 1b also the groups: «aus einer Gruppe durch
 * die Gruppe»). Leaving the page ends the session ([onCleared]); the app
 * in the background pauses, and after 30 s the session ends ([onBackground], [onForeground]).
 *
 * The same page model as the TV app's (`app-tv` `LivePlayerViewModel`) without the number entry and
 * LAST_CHANNEL: a phone has no digit keys (`14` 4.8).
 *
 * Since stage 4 the time shift of the controller and LD-10: from a paused position or one at least a
 * minute behind live a switch ([zap], [pick]) waits for [answer]; a phone has no keys, so there is no
 * second press, every switch asks with the sheet (`14` 4.8 «Handy»). «Nicht mehr fragen» is kept in
 * [askStore], only on this device (W-11).
 */
class LivePlayerViewModel(
    private val route: LiveWatchRoute,
    private val repository: LiveRepository,
    private val server: () -> HttpUrl?,
    /** The server has the programme guide (`LiveAccess.guide`): only then now and next are asked for. */
    private val guide: () -> Boolean = { false },
    private val askStore: LiveAskStore = MemoryLiveAskStore(),
    controller: (CoroutineScope) -> LiveController,
) : ViewModel() {
    val live: LiveController = controller(viewModelScope)
    val state: StateFlow<LiveState> = live.state
    val messages: Flow<LiveMessage> = live.messages
    val shiftMessages: Flow<LiveShiftMessage> = live.shiftMessages

    private val _ui = MutableStateFlow(LivePlayerUi(list = route.zapList, lists = listOf(route.zapList, LiveZapList.All, LiveZapList.Favorites).distinct()))
    val ui: StateFlow<LivePlayerUi> = _ui.asStateFlow()

    /** The direction of the switch LD-10 asks about: ◂ or ▸ switch as «previous» and «next»; `null` for a chosen channel. */
    private var questionZap: Int? = null

    /** The session of this page ended for good (a profile change, a sign-out). */
    var ended = false
        private set

    init {
        load()
        viewModelScope.launch { askStore.ask.collect { ask -> _ui.update { it.copy(ask = ask) } } }
        // The card of every channel with what runs on it (`14` 4.5, 4.10), on a server with the guide.
        viewModelScope.launch {
            state.map { it.channel?.id }.distinctUntilChanged().collect { id -> if (id != null) refreshNow(id) }
        }
    }

    /** Reads now and next of the channel that plays; a failure keeps what was there. */
    fun refreshNow(channelId: Long? = state.value.channel?.id) {
        val base = server() ?: return
        val id = channelId ?: return
        if (!guide()) return
        viewModelScope.launch {
            val channel = (repository.nowNext(base, listOf(id)) as? ApiResult.Ok)?.value?.firstOrNull { it.id == id } ?: return@launch
            if (state.value.channel?.id == id) _ui.update { it.copy(nowNext = channel) }
            // Its state is newer than the one the session answered with.
            live.onRead(listOf(channel))
        }
    }

    private fun load() {
        val base = server() ?: return
        _ui.update { it.copy(loading = true) }
        viewModelScope.launch {
            // With now and next for the channel list on a server with the guide; an older one is asked as before.
            val zap = (repository.zapList(base, route.zapList, now = guide()) as? ApiResult.Ok)?.value.orEmpty()
            // An empty list of the origin (all favourites removed meanwhile): every channel.
            val list = zap.ifEmpty { (repository.all(base, LiveQuery()) as? ApiResult.Ok)?.value.orEmpty() }
            _ui.update { it.copy(zap = list, loading = false, missing = false) }
            val channel = list.firstOrNull { it.id == route.channelId }
                ?: (repository.channel(base, route.channelId) as? ApiResult.Ok)?.value
            if (channel == null) {
                _ui.update { it.copy(missing = true) }
                return@launch
            }
            // The list as the server names it, for the preload of its neighbours (stage 3, `05` 6);
            // the origin came back empty and every channel stands in for it: all channels.
            live.start(channel, list, (if (zap.isEmpty()) LiveZapList.All else route.zapList).contract())
            // The groups of the list choice after the start: tuning in waits for nothing.
            val lists = repository.zapLists(base, route.zapList)
            _ui.update { it.copy(lists = lists) }
        }
    }

    /** A channel of the list under the picture (or of the sheet in landscape). */
    fun select(channel: LiveChannel) {
        _ui.update { it.copy(missing = false) }
        live.select(channel)
    }

    /**
     * Next (+1) or previous (-1) channel of the zap list, as a ring; from a shifted position it asks
     * first (LD-10) and switches the same way on «Wechseln».
     */
    fun zap(direction: Int) {
        val target = LiveRules.step(state.value.list, state.value.channel?.id, direction)?.channel
        if (target != null && asks(target)) {
            questionZap = direction
            _ui.update { it.copy(question = target) }
        } else {
            live.zap(direction)
        }
    }

    /**
     * A channel of the list under the picture, of the list from the right or of the guide sheet:
     * from a paused position or one at least a minute behind live it asks first (LD-10, `14` 4.8).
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
        if (direction != null && step?.channel?.id == channel.id) live.zap(direction) else select(channel)
    }

    /** Whether a switch to [channel] asks first: another channel, a shifted position, the device still asks. */
    private fun asks(channel: LiveChannel): Boolean =
        channel.id != state.value.channel?.id && state.value.error == null && _ui.value.ask && live.shifted()

    fun togglePause() = live.togglePause()

    fun seekBy(seconds: Int): LiveSeekEnd? = live.seekBy(seconds)

    fun seekTo(dateMs: Long): LiveSeekEnd? = live.seekTo(dateMs)

    fun toLive() = live.toLive()

    fun position(): LivePosition? = live.position()

    fun shifted(): Boolean = live.shifted()

    fun retry() {
        if (_ui.value.missing || state.value.channel == null) load() else live.retry()
    }

    /** «Liste wählen»: the zap list from now on; the channel stays. */
    fun chooseList(list: LiveZapList) {
        val base = server() ?: return
        if (list == _ui.value.list) return
        _ui.update { it.copy(list = list) }
        viewModelScope.launch {
            val channels = (repository.zapList(base, list, now = guide()) as? ApiResult.Ok)?.value ?: return@launch
            if (_ui.value.list != list) return@launch
            _ui.update { it.copy(zap = channels) }
            live.setList(channels, list.contract())
        }
    }

    /**
     * The controls with ◂ and ▸, the channel list from the right or a sheet that switches channels
     * are open (`zapUiOpen`, stage 3, `05` 6): the server preloads the neighbours again.
     */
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
