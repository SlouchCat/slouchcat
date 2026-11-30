package com.slouchcat.core.browse.live

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveFacetCount
import com.slouchcat.core.api.generated.models.LiveGroupFacet
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.PageLoader
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.toLoadable
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** A short message of a live TV page (a toast of the app). */
sealed interface LiveListMessage {
    /** «SRF 1 ist jetzt in Meine Sender». */
    data class Added(val name: String) : LiveListMessage

    /** «SRF 1 ist nicht mehr in Meine Sender». */
    data class Removed(val name: String) : LiveListMessage

    /** The list «Zuletzt gesehen» is empty now. */
    data object RecentCleared : LiveListMessage

    /** A favourite moved to [position] of [count] while arranging («SRF 1, Platz 2 von 5»). */
    data class Moved(val name: String, val position: Int, val count: Int) : LiveListMessage

    /** Arranging was cancelled: the order is the one before. */
    data object OrderKept : LiveListMessage

    /** The server refused; the page shows the state before. */
    data object Failed : LiveListMessage
}

/** What LS-01 «Live-TV-Start» shows in stage 1a (`14` 3.1: Zuletzt gesehen, Meine Sender, Einstiege). */
data class LiveStart(
    val home: LiveHome,
    /** How many channels the profile sees; 0: «Noch keine Sender». */
    val total: Int,
)

/**
 * LS-01 (concept 28 `14` 3.1, stage 1a without the rows of the programme guide): the channels seen
 * last and the favourites (`getLiveHome`), and how many channels there are. [onClearRecent] empties
 * «Zuletzt gesehen». [onShown]: back from the player, read again without a spinner.
 */
class LiveStartViewModel(
    private val session: SessionManager,
    private val repository: LiveRepository,
) : ViewModel() {
    private val _state = MutableStateFlow<Loadable<LiveStart>>(Loadable.Loading)
    val state: StateFlow<Loadable<LiveStart>> = _state.asStateFlow()

    private val _messages = Channel<LiveListMessage>(Channel.BUFFERED)
    val messages: Flow<LiveListMessage> = _messages.receiveAsFlow()

    private var shown = false

    init {
        load()
    }

    fun retry() {
        _state.value = Loadable.Loading
        load()
    }

    fun onShown() {
        if (shown) load() else shown = true
    }

    private fun load() {
        val server = session.server ?: return
        viewModelScope.launch {
            val home = repository.home(server)
            val count = repository.channels(server, LiveQuery(), 0, 1)
            val loaded: Loadable<LiveStart> = when {
                home !is ApiResult.Ok -> failure(home)
                count !is ApiResult.Ok -> failure(count)
                count.value.total == 0 -> Loadable.Empty
                else -> Loadable.Ready(LiveStart(home.value, count.value.total))
            }
            // A failed read again keeps what the page shows.
            if (loaded is Loadable.Failed && _state.value is Loadable.Ready) return@launch
            _state.value = loaded
        }
    }

    fun onClearRecent() {
        val server = session.server ?: return
        val before = _state.value
        _state.update { s -> if (s is Loadable.Ready) Loadable.Ready(s.value.copy(home = s.value.home.copy(recent = emptyList()))) else s }
        viewModelScope.launch {
            if (repository.clearRecent(server) is ApiResult.Ok) {
                _messages.send(LiveListMessage.RecentCleared)
            } else {
                _state.value = before
                _messages.send(LiveListMessage.Failed)
            }
        }
    }
}

/** What LS-02 shows besides the list: the filter, its choices with counts, all channels together. */
data class LiveChannelsUi(
    val query: LiveQuery = LiveQuery(),
    val countries: List<LiveFacetCount> = emptyList(),
    val languages: List<LiveFacetCount> = emptyList(),
    /**
     * The visible groups with their counts in the order of the administration (stage 1b); `null`
     * while unknown and on a server without groups (before contract 1.48.0): then no group filter.
     */
    val groups: List<LiveGroupFacet>? = null,
    /** The name of the chosen group ([LiveQuery.group]); it stays when a search hides the group's facet. */
    val groupName: String? = null,
    /** How many channels the profile sees without a filter («3 von 16 Sendern»); `null` until known. */
    val all: Int? = null,
    /** The channels behind a heart that waits for the server. */
    val busy: Set<Long> = emptySet(),
)

/**
 * LS-02 «Senderübersicht» (`14` 3.2, stage 1a without now and next): every channel the profile
 * sees in pages, by number; a search in name and number, a country, a language, «Meine Sender»,
 * since stage 1b a group; the heart changes at once and goes back when the server refuses. The
 * countries, languages and groups of the filter menu come with their counts
 * (`getLiveChannelFacets`); without the facet of the groups there is no group filter.
 */
class LiveChannelsViewModel(
    private val session: SessionManager,
    private val repository: LiveRepository,
    initial: LiveQuery = LiveQuery(),
    initialGroupName: String? = null,
) : ViewModel() {
    private val _ui = MutableStateFlow(LiveChannelsUi(query = initial, groupName = initialGroupName.takeIf { initial.group != null }))
    val ui: StateFlow<LiveChannelsUi> = _ui.asStateFlow()

    private val pager = PageLoader<LiveChannel, LiveChannel>(viewModelScope, pageSize = PAGE, map = { it }, key = { it.id }) { offset, limit ->
        val server = session.server ?: return@PageLoader ApiResult.Offline
        repository.channels(server, _ui.value.query, offset, limit)
    }

    /** Hearts changed on this page, until the list is read again. */
    private val hearts = MutableStateFlow<Map<Long, Boolean>>(emptyMap())

    val channels: StateFlow<Paged<LiveChannel>> = combine(pager.state, hearts) { paged, changed ->
        if (changed.isEmpty()) {
            paged
        } else {
            paged.copy(items = (paged.items as? Loadable.Ready)?.let { r -> Loadable.Ready(r.value.map { c -> changed[c.id]?.let { c.copy(favorite = it) } ?: c }) } ?: paged.items)
        }
    }.stateIn(viewModelScope, SharingStarted.Eagerly, Paged())

    private val _messages = Channel<LiveListMessage>(Channel.BUFFERED)
    val messages: Flow<LiveListMessage> = _messages.receiveAsFlow()

    init {
        pager.refresh()
        loadFacets()
        loadAll()
    }

    fun retry() {
        hearts.value = emptyMap()
        pager.refresh()
        loadFacets()
        loadAll()
    }

    fun onNearEnd() = pager.loadMore()

    fun onSearch(text: String) = change { it.copy(text = text.trim()) }

    fun onCountry(code: String?) = change { it.copy(country = code) }

    fun onLanguage(code: String?) = change { it.copy(language = code) }

    fun onFavoritesOnly(on: Boolean) = change { it.copy(favorites = on) }

    /** A group of the facet, or `null` for every group («Auswahl aufheben»). */
    fun onGroup(group: LiveGroupFacet?) = change(group?.name) { it.copy(group = group?.id) }

    /** «Filter entfernen»: search and every filter. */
    fun onClear() = change { LiveQuery() }

    /** The zap list of the player from this page: the current filtering (`14` 3.2), a group by its name. */
    fun zapList(): LiveZapList = _ui.value.let { LiveZapList.of(it.query, it.groupName) }

    private fun change(groupName: String? = _ui.value.groupName, edit: (LiveQuery) -> LiveQuery) {
        val next = edit(_ui.value.query)
        if (next == _ui.value.query) return
        val facetsChange = next.text != _ui.value.query.text || next.favorites != _ui.value.query.favorites
        _ui.update { it.copy(query = next, groupName = groupName.takeIf { next.group != null }) }
        hearts.value = emptyMap()
        pager.refresh()
        if (facetsChange) loadFacets()
    }

    private fun loadFacets() {
        val server = session.server ?: return
        val query = _ui.value.query
        viewModelScope.launch {
            val facets = (repository.facets(server, query) as? ApiResult.Ok)?.value ?: return@launch
            _ui.update {
                it.copy(
                    countries = facets.country.sortedByDescending { c -> c.count },
                    languages = facets.language.sortedByDescending { c -> c.count },
                    // The groups keep the order of the administration; a server without groups sends none.
                    groups = facets.group,
                    groupName = it.groupName ?: facets.group?.firstOrNull { g -> g.id == it.query.group }?.name,
                )
            }
        }
    }

    private fun loadAll() {
        val server = session.server ?: return
        viewModelScope.launch {
            val total = (repository.channels(server, LiveQuery(), 0, 1) as? ApiResult.Ok)?.value?.total ?: return@launch
            _ui.update { it.copy(all = total) }
        }
    }

    /** The heart of [channel]: on when it is off, off when on. */
    fun onFavorite(channel: LiveChannel) {
        val server = session.server ?: return
        if (channel.id in _ui.value.busy) return
        val on = !(hearts.value[channel.id] ?: channel.favorite)
        hearts.update { it + (channel.id to on) }
        _ui.update { it.copy(busy = it.busy + channel.id) }
        viewModelScope.launch {
            val answer = repository.setFavorite(server, channel.id, on)
            _ui.update { it.copy(busy = it.busy - channel.id) }
            if (answer is ApiResult.Ok) {
                _messages.send(if (on) LiveListMessage.Added(channel.name) else LiveListMessage.Removed(channel.name))
            } else {
                hearts.update { it + (channel.id to !on) }
                _messages.send(LiveListMessage.Failed)
            }
        }
    }

    private companion object {
        const val PAGE = 60
    }
}

/** LS-03 while arranging: the row that hangs at the focus and the order before. */
data class LiveArrange(
    /** The channel picked up with OK; `null` while none hangs. */
    val held: Long? = null,
    /** The order when the row was picked up (Back restores it). */
    val before: List<Long> = emptyList(),
)

/**
 * LS-03 «Meine Sender» (`14` 3.3): the favourites in the profile's order; «Ordnen»: a row picked up
 * moves up and down, each step is saved at once (`setLiveFavoriteOrder`), Back puts the order
 * before back; the heart removes a favourite.
 */
class LiveFavoritesViewModel(
    private val session: SessionManager,
    private val repository: LiveRepository,
) : ViewModel() {
    private val _state = MutableStateFlow<Loadable<List<LiveChannel>>>(Loadable.Loading)
    val state: StateFlow<Loadable<List<LiveChannel>>> = _state.asStateFlow()

    /** `null`: not arranging. */
    private val _arrange = MutableStateFlow<LiveArrange?>(null)
    val arrange: StateFlow<LiveArrange?> = _arrange.asStateFlow()

    private val _messages = Channel<LiveListMessage>(Channel.BUFFERED)
    val messages: Flow<LiveListMessage> = _messages.receiveAsFlow()

    private var shown = false

    init {
        load()
    }

    fun retry() {
        _state.value = Loadable.Loading
        load()
    }

    fun onShown() {
        if (shown && _arrange.value == null) load() else shown = true
    }

    private fun load() {
        val server = session.server ?: return
        viewModelScope.launch {
            val loaded = repository.favorites(server).toLoadable { it.isEmpty() }
            if (loaded is Loadable.Failed && _state.value is Loadable.Ready) return@launch
            _state.value = loaded
        }
    }

    private val list: List<LiveChannel> get() = (_state.value as? Loadable.Ready)?.value.orEmpty()

    /** «Ordnen» and «Fertig». */
    fun onArrange() {
        _arrange.value = if (_arrange.value == null) LiveArrange() else null
    }

    /** OK on a row while arranging: picks it up, or puts it down when it hangs. */
    fun onPick(channelId: Long) {
        val current = _arrange.value ?: return
        _arrange.value = if (current.held == channelId) LiveArrange() else LiveArrange(held = channelId, before = list.map { it.id })
    }

    /** ↑ (-1) or ↓ (+1) with a row hanging: one place, saved at once. `false` at the end of the list. */
    fun onMove(direction: Int): Boolean {
        val held = _arrange.value?.held ?: return false
        val order = list.toMutableList()
        val from = order.indexOfFirst { it.id == held }
        val to = from + direction.coerceIn(-1, 1)
        if (from < 0 || to !in order.indices) return false
        val moving = order.removeAt(from)
        order.add(to, moving)
        save(order)
        viewModelScope.launch { _messages.send(LiveListMessage.Moved(moving.name, to + 1, order.size)) }
        return true
    }

    /** Back while a row hangs: the order before, saved again. */
    fun onCancelMove() {
        val current = _arrange.value ?: return
        val held = current.held ?: return
        _arrange.value = LiveArrange()
        val byId = list.associateBy { it.id }
        val before = current.before.mapNotNull { byId[it] }
        if (before.map { it.id } != list.map { it.id } && held in byId) save(before)
        viewModelScope.launch { _messages.send(LiveListMessage.OrderKept) }
    }

    /** The heart: [channel] leaves «Meine Sender». */
    fun onRemove(channel: LiveChannel) {
        val server = session.server ?: return
        val before = list
        val after = before.filter { it.id != channel.id }
        _state.value = if (after.isEmpty()) Loadable.Empty else Loadable.Ready(after)
        if (_arrange.value?.held == channel.id) _arrange.value = LiveArrange()
        viewModelScope.launch {
            if (repository.setFavorite(server, channel.id, false) is ApiResult.Ok) {
                _messages.send(LiveListMessage.Removed(channel.name))
            } else {
                _state.value = Loadable.Ready(before)
                _messages.send(LiveListMessage.Failed)
            }
        }
    }

    private fun save(order: List<LiveChannel>) {
        val server = session.server ?: return
        val before = list
        _state.value = Loadable.Ready(order)
        viewModelScope.launch {
            if (repository.setFavoriteOrder(server, order.map { it.id }) !is ApiResult.Ok) {
                _state.value = Loadable.Ready(before)
                _messages.send(LiveListMessage.Failed)
            }
        }
    }
}

/** The failure of a refused read as the page shows it. */
private fun failure(result: ApiResult<*>): Loadable.Failed = result.toLoadable() as? Loadable.Failed ?: Loadable.Failed(LoadError.Failed)
