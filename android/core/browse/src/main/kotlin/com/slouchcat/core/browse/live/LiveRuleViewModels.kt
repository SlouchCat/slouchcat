package com.slouchcat.core.browse.live

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.api.map
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Page
import com.slouchcat.core.media.PageLoader
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveRecordingRepository
import com.slouchcat.core.media.data.LiveRuleRepository
import com.slouchcat.core.media.toLoadable
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/*
 * The pages of the rules both apps share (concept 28 stage 6, `14` 3.11, 3.14): LS-11 tabs
 * «Serien» and «Wiederkehrend» ([LiveRulesViewModel]) and the opened rule with its next
 * appointments and skipped airings ([LiveRuleDetails], also read only on LS-14). What a profile may
 * do with a rule is its `actions` (rule 12); the dialogs are [LiveSeriesPlanner] (LD-02),
 * [LiveRecurringPlanner] (LD-03) and [LiveRuleDialogs] (LD-06, «Gedächtnis leeren»).
 */

/** A page of rules asks for this many (the server allows 100). */
internal const val RULE_PAGE = 50

/** The opened rule (LS-11, LS-14): the rule with `upcoming` (at most 50) and `skipped`, read on demand. */
data class LiveRuleDetail(val rule: LiveRule) {
    /** The next appointments; «Weitere Termine folgen» with [LiveRule.limitReached]. */
    val upcoming get() = rule.upcoming.orEmpty()

    /** The skipped airings whose reason this app can name (a new reason of a later server is left out). */
    val skipped: List<LiveRuleSkipped> get() = rule.skipped.orEmpty().filter { it.reason != LiveRuleSkipped.Reason.UNKNOWN_DEFAULT_OPEN_API }
}

/**
 * The opened rules of a page, each read with `getLiveRecordingRule` when it opens ([toggle]); the
 * primary profile reads the rules of its profiles the same way (LS-14, the server answers read
 * only). [reload] reads the open ones again after a change.
 */
class LiveRuleDetails(
    private val scope: CoroutineScope,
    private val session: SessionManager,
    private val rules: LiveRuleRepository,
    private val say: (LiveRuleMessage) -> Unit = {},
) {
    private val _open = MutableStateFlow<Map<String, Loadable<LiveRuleDetail>>>(emptyMap())
    val open: StateFlow<Map<String, Loadable<LiveRuleDetail>>> = _open.asStateFlow()

    /** Opens or closes the rule [id]. */
    fun toggle(id: String) {
        if (id in _open.value) {
            _open.update { it - id }
            return
        }
        _open.update { it + (id to Loadable.Loading) }
        read(id)
    }

    fun reload() = _open.value.keys.forEach(::read)

    private fun read(id: String) {
        val server = session.server ?: return
        scope.launch {
            val answer = rules.get(server, id)
            if (answer.profileRequired) say(LiveRuleMessage.ProfileRequired)
            val loaded = answer.toLoadable().mapReady(::LiveRuleDetail)
            _open.update { if (id in it) it + (id to loaded) else it }
        }
    }
}

/**
 * LS-11 «Geplant», tab «Serien» or «Wiederkehrend» ([kind], `14` 3.11): the own rules of the kind
 * in pages, each opened with its next appointments, the skipped airings with their reason and
 * «Gedächtnis leeren» ([details]); «Ändern» opens LD-02 ([series]) or LD-03 ([recurring]),
 * «Beenden» LD-06 ([dialogs]) — each only where the rule's `actions` allow it. A 404 (no right, or
 * a server before 1.53.0) is the empty page; LS-11 then shows no tab of the rules.
 */
class LiveRulesViewModel(
    private val session: SessionManager,
    private val rules: LiveRuleRepository,
    recordings: LiveRecordingRepository,
    val kind: LiveRuleKind,
) : ViewModel() {
    private val _messages = Channel<LiveRuleMessage>(Channel.BUFFERED)
    val messages: Flow<LiveRuleMessage> = _messages.receiveAsFlow()

    private fun said(message: LiveRuleMessage) {
        _messages.trySend(message)
    }

    private val pager = PageLoader<LiveRule, LiveRule>(viewModelScope, pageSize = RULE_PAGE, map = { it }, key = { it.id }) { offset, limit ->
        val server = session.server ?: return@PageLoader ApiResult.Offline
        val answer = rules.list(server, kind, offset, limit)
        if (answer.profileRequired) said(LiveRuleMessage.ProfileRequired)
        answer.map { Page(it.items, it.total) }
    }

    /** The rules of the kind. */
    val list: StateFlow<Paged<LiveRule>> = pager.state

    val details = LiveRuleDetails(viewModelScope, session, rules, ::said)
    val series = LiveSeriesPlanner(viewModelScope, session, rules, recordings, ::said) { load() }
    val recurring = LiveRecurringPlanner(viewModelScope, session, rules, ::said) { load() }
    val dialogs = LiveRuleDialogs(viewModelScope, session, rules, ::said) { load() }

    private var shown = false

    init {
        load()
    }

    private fun load() {
        pager.refresh(keep = true)
        details.reload()
    }

    fun retry() = load()

    /** Back to the page: read again (expand plans by itself). */
    fun onShown() {
        if (shown) load() else shown = true
    }

    fun onNearEnd() = pager.loadMore()

    /** Opens or closes [rule] (Enter on its row). */
    fun onOpen(rule: LiveRule) = details.toggle(rule.id)

    /** «Ändern» (`actions.edit`): LD-02 for a series, LD-03 for a recurring rule. */
    fun onEdit(rule: LiveRule) {
        if (!rule.actions.edit) return
        when (rule.kind) {
            LiveRuleKind.SERIES -> series.change(rule)
            LiveRuleKind.RECURRING -> recurring.change(rule)
            LiveRuleKind.UNKNOWN_DEFAULT_OPEN_API -> Unit
        }
    }

    /** «Beenden» (`actions.delete`): LD-06. */
    fun onEnd(rule: LiveRule) {
        if (rule.actions.delete) dialogs.endRule(rule)
    }

    /** «Gedächtnis leeren» (`actions.clearEpisodes`). */
    fun onClearEpisodes(rule: LiveRule) {
        if (rule.actions.clearEpisodes) dialogs.clearEpisodes(rule)
    }
}
