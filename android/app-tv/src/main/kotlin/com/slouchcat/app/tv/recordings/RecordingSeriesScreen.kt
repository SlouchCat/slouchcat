package com.slouchcat.app.tv.recordings

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.KindLine
import com.slouchcat.app.tv.browse.MetaLine
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.browse.screenWidth
import com.slouchcat.app.tv.common.LoadableContent
import com.slouchcat.app.tv.livetv.LiveLogo
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.ui.BackdropMode
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.LocalOpenedByHeldOk
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvBackdrop
import com.slouchcat.app.tv.ui.TvBadge
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvImage
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.neighbourOf
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingSeriesUiState
import com.slouchcat.core.browse.recordings.recordingEpisode
import com.slouchcat.core.browse.recordings.recordingPlayTarget
import com.slouchcat.core.browse.recordings.recordingSeason
import com.slouchcat.core.browse.recordings.recordingTitle
import com.slouchcat.core.browse.recordings.ruleState
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.MoreState
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.strings.R
import kotlinx.coroutines.launch

/** Test tags and focus keys of the page of a series. */
internal object RecordingSeriesKeys {
    const val PAGE = "recording-series"
    const val PLAY = "recording-series-play"
    const val HINT = "recording-series-hint"
    const val RETRY = "recording-series-retry"
    const val RULE = "recording-series-rule"
    const val MENU = "recording-episode-menu"
    const val MENU_PLAY = "recording-episode-menu-play"
    const val MENU_OPEN = "recording-episode-menu-open"
    const val MENU_MATCH = "recording-episode-menu-match"
    const val MENU_DELETE = "recording-episode-menu-delete"
    const val MENU_STOP = "recording-episode-menu-stop"

    fun episode(id: String) = "ep-$id"
}

/** Where the page of a series leads: back, an episode's page ([open]), the player ([play]), the correction ([match]). */
internal data class RecordingSeriesLinks(
    val back: () -> Unit,
    val open: ((LiveRecording) -> Unit)? = null,
    val play: ((LiveRecording, Boolean) -> Unit)? = null,
    val match: ((LiveRecording) -> Unit)? = null,
)

/** What the page of a series asks of its page; each action acts on one episode only (E-M6). */
internal interface RecordingSeriesEvents {
    fun onRetry()

    fun onMore()

    fun onStop(recording: LiveRecording)

    fun onDelete(recording: LiveRecording)

    /** Deletes the series rule (its recordings stay), after the question of the page. */
    fun onDeleteRule(rule: LiveRecordingRule)
}

/** What lies over the page: the menu of an episode (opened by OK held: [held]), the questions before deleting or ending. */
private sealed interface EpisodeAsk {
    val recording: LiveRecording

    data class Menu(override val recording: LiveRecording, val held: Boolean) : EpisodeAsk

    data class Delete(override val recording: LiveRecording) : EpisodeAsk

    data class Stop(override val recording: LiveRecording) : EpisodeAsk
}

/** What lies over the page for the series rule: its menu (opened by OK held: [held]), the question before deleting it. */
private sealed interface RuleAsk {
    data class Menu(val held: Boolean) : RuleAsk

    data object Delete : RuleAsk
}

/**
 * A recorded series on the TV (concept 32, 14.4 and 14.9; mockup `#tv/serie`, `#tv/serie-menue-folge`,
 * E-M6, E-M21 (b)): the head like the details, without «Löschen» and «Zuordnung korrigieren» for the
 * whole series: «Serie», the title, «Jahr · Sender · n Folgen · Grösse · Originalqualität», the series
 * rule, the summary, «Abspielen: E03» (with the player). A line names the menu; then the seasons with
 * their episodes: OK opens the page of the episode with every action as a button, the menu key and
 * OK held its menu («Aufnahme öffnen», «Abspielen», with `canEdit` «Aufnahme beenden» or «Zuordnung
 * korrigieren» and «Löschen», each only for this episode). A rule without any episode yet stands as
 * an entry of its own with the start focus: OK, the menu key and OK held open the menu of the rule
 * (with `canEdit` «Serienregel löschen»; W-3 of the design review of 7c). The line that names the
 * menu stands only when there is a menu. «Not there» only once every list is read (`missing`, rule
 * 12); the last episode deleted here says «gelöscht» ([gone]).
 */
@Composable
internal fun RecordingSeriesScreen(state: RecordingSeriesUiState, images: ServerImages?, links: RecordingSeriesLinks, events: RecordingSeriesEvents, gone: Boolean = false) {
    val focus = rememberFocusMemory()
    var ask by remember { mutableStateOf<EpisodeAsk?>(null) }
    var ruleAsk by remember { mutableStateOf<RuleAsk?>(null) }
    var inHero by remember { mutableStateOf(true) }
    val shown = state.shown
    val start = LocalContentStart.current
    val head = shown.firstOrNull { it.metadata?.images?.isNotEmpty() == true } ?: shown.firstOrNull()
    Box(Modifier.fillMaxSize().testTag(RecordingSeriesKeys.PAGE)) {
        val width = with(LocalDensity.current) { screenWidth().roundToPx() }
        TvBackdrop(head?.let { images?.recordingBackdrops(it.id, it.metadata?.images)?.pick(width) }, mode = if (inHero) BackdropMode.Hero else BackdropMode.Dim)
        when {
            gone && shown.isEmpty() -> NotThere(stringResource(R.string.liveTv_recordings_done_deleted), links.back, focus)
            state.missing -> NotThere(stringResource(R.string.liveTv_recordings_series_notFound), links.back, focus)
            shown.isEmpty() && state.episodes.items is Loadable.Failed -> LoadableContent(
                state.episodes.items,
                onRetry = events::onRetry,
                modifier = Modifier.padding(start = start, top = TvDimens.Browse.DetailTop),
                retryModifier = Modifier.focusKey(focus, RecordingSeriesKeys.RETRY).testTag(RecordingSeriesKeys.RETRY),
            ) {}
            shown.isEmpty() && !(state.episodes.items is Loadable.Ready || state.episodes.items is Loadable.Empty) || shown.isEmpty() && !(state.runningRead && state.rulesRead) ->
                Box(Modifier.padding(start = start, top = TvDimens.Browse.DetailTop)) { TvBusy(stringResource(R.string.app_state_loading)) }
            else -> Page(state, images, head, links, events, focus, onAsk = { ask = it }, onRule = { ruleAsk = RuleAsk.Menu(it) }, onHero = { inHero = it })
        }
    }
    val order = shown.map { RecordingSeriesKeys.episode(it.id) }
    var before by remember { mutableStateOf(order) }
    val last = focus.last
    val next = nextEpisode(shown)
    val fallback = when {
        gone && shown.isEmpty() || state.missing -> RecordingDetailKeys.BACK
        shown.isEmpty() && state.episodes.items is Loadable.Failed -> RecordingSeriesKeys.RETRY
        last != null && last in before && last !in order -> neighbourOf(last, before, order) ?: order.firstOrNull()
        shown.isEmpty() && state.rule != null -> RecordingSeriesKeys.RULE
        links.play != null && next != null -> RecordingSeriesKeys.PLAY
        else -> order.firstOrNull()
    } ?: RecordingSeriesKeys.PLAY
    LaunchedEffect(order) { before = order }
    // The entry of a rule without episodes comes once the rules are read: the start waits for it.
    focus.StartFocus(fallback, order, state.missing, gone, shown.isEmpty() && state.rule != null)
    val close = {
        ask = null
        focus.restore()
    }
    when (val open = ask) {
        is EpisodeAsk.Menu -> EpisodeMenu(open.recording, open.held, links, onAsk = { ask = it }, onDismiss = close)
        is EpisodeAsk.Delete -> RecordingQuestion(
            stringResource(R.string.liveTv_recordings_delete_title),
            deleteBody(open.recording),
            stringResource(R.string.liveTv_recordings_delete_confirm),
            onConfirm = { events.onDelete(open.recording) },
            onDismiss = close,
        )
        is EpisodeAsk.Stop -> StopQuestion(running = true, episodeName(open.recording), onConfirm = { events.onStop(open.recording) }, onDismiss = close)
        null -> Unit
    }
    val rule = state.rule
    val closeRule = {
        ruleAsk = null
        focus.restore()
    }
    when (val open = ruleAsk) {
        is RuleAsk.Menu -> if (rule != null) {
            CompositionLocalProvider(LocalOpenedByHeldOk provides open.held) {
                RuleMenu(rule, onDelete = { ruleAsk = RuleAsk.Delete }, onDismiss = closeRule)
            }
        }
        RuleAsk.Delete -> if (rule != null) DeleteRuleQuestion(rule, onConfirm = { events.onDeleteRule(rule) }, onDismiss = closeRule)
        null -> Unit
    }
}

/** The episode «Abspielen» of the head picks (web): the first begun one, else the first not seen to its end, else the first that plays. */
private fun nextEpisode(episodes: List<LiveRecording>): LiveRecording? {
    val playable = episodes.filter { recordingPlayTarget(it) != null }
    return playable.firstOrNull { it.progress?.let { p -> !p.completed && p.positionMs > 0 } == true }
        ?: playable.firstOrNull { it.progress?.completed != true }
        ?: playable.firstOrNull()
}

@Composable
private fun Page(
    state: RecordingSeriesUiState,
    images: ServerImages?,
    head: LiveRecording?,
    links: RecordingSeriesLinks,
    events: RecordingSeriesEvents,
    focus: FocusMemory,
    onAsk: (EpisodeAsk) -> Unit,
    onRule: (held: Boolean) -> Unit,
    onHero: (Boolean) -> Unit,
) {
    val c = SlouchcatTheme.colors
    val start = LocalContentStart.current
    val episodes = state.shown
    val list = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val seasons = episodes.groupBy { recordingSeason(it) }.toSortedMap(compareBy(nullsLast()) { it })
    LazyColumn(state = list, modifier = Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = TvDimens.Browse.DetailTop)) {
        item(key = "hero") {
            Column(
                Modifier
                    .fillMaxWidth()
                    .padding(start = start, end = TvDimens.safeX, top = TvDimens.Browse.DetailTop, bottom = TvDimens.l)
                    .onFocusChanged { focusState ->
                        if (focusState.hasFocus) scope.launch { list.animateScrollToItem(0) }
                        onHero(focusState.hasFocus)
                    },
                verticalArrangement = Arrangement.spacedBy(TvDimens.s),
            ) {
                KindLine(stringResource(R.string.liveTv_recordings_detail_media_show))
                val title = head?.metadata?.title ?: state.rule?.title ?: head?.let { recordingTitle(it) } ?: stringResource(R.string.liveTv_recordings_detail_media_show)
                Text(title, style = TvType.h1, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() }.widthIn(max = TvDimens.Browse.DetailOverview))
                val count = state.episodes.total + state.running.count { running -> state.episodes.loaded.none { it.id == running.id } }
                MetaLine(
                    listOfNotNull(
                        head?.metadata?.year?.toString(),
                        state.rule?.channelName ?: head?.channelName,
                        pluralCount(R.plurals.liveTv_recordings_episodes, count),
                        if (episodes.isNotEmpty()) sizeText(episodes.sumOf { it.sizeBytes }) else null,
                        stringResource(R.string.liveTv_recordings_detail_quality),
                    ),
                )
                state.rule?.let { rule ->
                    val line = rule.createdByProfile?.let { stringResource(R.string.liveTv_recordings_series_ruleBy, it, rule.channelName) } ?: stringResource(R.string.liveTv_recordings_series_rule, rule.channelName)
                    Text(line, style = TvType.small, color = c.tx2)
                }
                head?.metadata?.overview?.takeIf { it.isNotBlank() }?.let {
                    Text(it, style = TvType.body, color = c.tx2, maxLines = 3, overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = TvDimens.Browse.DetailOverview))
                }
                val play = links.play
                val next = nextEpisode(episodes)
                val target = next?.let { recordingPlayTarget(it) }
                if (play != null && next != null && target != null) {
                    TvButton(
                        stringResource(R.string.liveTv_recordings_play_labelFor, stringResource(target.label), episodeName(next)),
                        onClick = { play(next, target.fromStart) },
                        icon = SlouchcatIcon.Play.vector,
                        kind = TvButtonKind.Primary,
                        modifier = Modifier.padding(top = TvDimens.l).focusKey(focus, RecordingSeriesKeys.PLAY).testTag(RecordingSeriesKeys.PLAY),
                    )
                }
            }
        }
        val rule = state.rule
        if (episodes.isNotEmpty() || rule != null) {
            item(key = "hint") {
                // E-M21: the menu of an episode (or of the rule) is named on the page, only when there is one.
                Text(stringResource(R.string.tv_liveTv_menuHint), style = TvType.small, color = c.tx3, modifier = Modifier.padding(start = start, end = TvDimens.safeX, bottom = TvDimens.m).testTag(RecordingSeriesKeys.HINT))
            }
        }
        if (episodes.isEmpty()) {
            item(key = "empty") { Text(stringResource(R.string.liveTv_recordings_series_empty), style = TvType.body, color = c.tx2, modifier = Modifier.padding(start = start, end = TvDimens.safeX)) }
            if (rule != null) {
                item(key = "rule") {
                    RuleLine(
                        rule,
                        images,
                        onMenu = onRule,
                        modifier = Modifier
                            .padding(start = start, end = TvDimens.safeX, top = TvDimens.l)
                            .widthIn(max = TvDimens.Browse.DetailOverview)
                            .focusKey(focus, RecordingSeriesKeys.RULE)
                            .testTag(RecordingSeriesKeys.RULE),
                    )
                }
            }
        }
        seasons.forEach { (season, inSeason) ->
            item(key = "season-$season") {
                Text(
                    if (season == null) stringResource(R.string.liveTv_recordings_series_otherEpisodes) else stringResource(R.string.liveTv_recordings_series_season, season.toString()),
                    style = TvType.largeStrong,
                    modifier = Modifier.padding(start = start, end = TvDimens.safeX, top = TvDimens.l, bottom = TvDimens.s).semantics { heading() },
                )
            }
            items(inSeason.sortedWith(compareBy(nullsLast()) { recordingEpisode(it) }), key = { it.id }) { recording ->
                val lastShown = recording.id == episodes.lastOrNull()?.id
                EpisodeLine(
                    recording,
                    images,
                    links,
                    focus,
                    onAsk = onAsk,
                    modifier = Modifier
                        .padding(start = start, end = TvDimens.safeX, bottom = TvDimens.Menu.ListGap)
                        .widthIn(max = TvDimens.Browse.DetailOverview)
                        .onFocusChanged { if (it.hasFocus && lastShown && state.episodes.hasMore && state.episodes.more == MoreState.Idle) events.onMore() },
                )
            }
        }
        if (state.episodes.more == MoreState.Failed) {
            item(key = "more") {
                Column(Modifier.padding(start = start, end = TvDimens.safeX, top = TvDimens.m), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
                    TvNote(stringResource(R.string.app_state_failed), tone = NoteTone.Warn, small = true)
                    TvButton(stringResource(R.string.app_state_retry), onClick = events::onMore, icon = SlouchcatIcon.Refresh.vector, small = true)
                }
            }
        }
    }
}

/**
 * The series rule of a series without any episode yet (W-3 of the design review of 7c): the channel's
 * logo, the title, channel and the next episode, the state of the rule as a badge. Its only action is
 * its menu: OK, the menu key and OK held open it.
 */
@Composable
private fun RuleLine(rule: LiveRecordingRule, images: ServerImages?, onMenu: (held: Boolean) -> Unit, modifier: Modifier) {
    val state = ruleState(rule)
    val word = stringResource(state.word)
    val badge = ruleBadge(state, word)
    val separator = stringResource(R.string.format_separator)
    val next = rule.next?.let { stringResource(R.string.liveTv_recordings_rule_next, dayTime(it.start)) } ?: stringResource(R.string.liveTv_recordings_rule_noNext)
    TvMenuItem(
        rule.title,
        onClick = { onMenu(false) },
        subtitle = listOf(rule.channelName, next).joinToString(separator),
        chevron = false,
        leading = {
            Box(Modifier.width(TvDimens.Menu.IconBox * 2).aspectRatio(STILL_RATIO).clip(RoundedCornerShape(TvDimens.radiusCard)).background(SlouchcatTheme.colors.s2), contentAlignment = Alignment.Center) {
                LiveLogo(images?.liveLogo(rule.channelId), TvDimens.Menu.Icon, sign = SlouchcatIcon.Tv.vector)
            }
        },
        below = { focused -> TvBadge(badge.text, tone = badge.tone, icon = badge.icon, onLight = focused) },
        onLongClick = { onMenu(true) },
        modifier = modifier.heightIn(min = TvDimens.Menu.Item).menuKey(stringResource(R.string.tv_liveTv_menu, rule.title), onMenu),
    )
}

/**
 * One episode (E-M21 (b)): the still or the channel's logo, «E01 · Titel», channel and length, day
 * and «Erstellt von», the state as a badge and its first note. OK opens its page; the menu key and
 * OK held open its menu.
 */
@Composable
private fun EpisodeLine(recording: LiveRecording, images: ServerImages?, links: RecordingSeriesLinks, focus: FocusMemory, onAsk: (EpisodeAsk) -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val name = episodeName(recording)
    val separator = stringResource(R.string.format_separator)
    val width = with(LocalDensity.current) { (TvDimens.Menu.IconBox * 2).roundToPx() }
    val still = images?.recordingStills(recording.id, recording.metadata?.images)?.takeIf { !it.isEmpty }?.pick(width)
        ?: images?.recordingBackdrops(recording.id, recording.metadata?.images)?.pick(width)
    val badge = stateBadge(recording.state)
    val note = recordingNote(recording)
    val day = listOfNotNull(dayText(recording.start), recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_createdBy, it) }).joinToString(separator)
    val open = links.open
    val menu: (Boolean) -> Unit = { held -> onAsk(EpisodeAsk.Menu(recording, held)) }
    TvMenuItem(
        name,
        onClick = { if (open != null) open(recording) else menu(false) },
        subtitle = listOf(recording.channelName, pluralCount(R.plurals.liveTv_recordings_dialog_minutes, recordingMinutes(recording.start, recording.end).toInt())).joinToString(separator),
        chevron = open != null,
        leading = {
            // Without a still the logo stands on the ground of a card, not in an empty field (H-7 of the design review of 7c).
            Box(Modifier.width(TvDimens.Menu.IconBox * 2).aspectRatio(STILL_RATIO).clip(RoundedCornerShape(TvDimens.radiusCard)).background(SlouchcatTheme.colors.s2), contentAlignment = Alignment.Center) {
                if (still != null) TvImage(still, Modifier.fillMaxSize()) else LiveLogo(images?.liveLogo(recording.channelId), TvDimens.Menu.Icon, sign = SlouchcatIcon.Tv.vector)
            }
        },
        below = { focused ->
            Column(verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                Text(day, style = TvType.small, color = if (focused) c.bg else c.tx3, maxLines = 2)
                Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.s), verticalAlignment = Alignment.CenterVertically) {
                    badge?.let { TvBadge(it.text, tone = it.tone, icon = it.icon, onLight = focused) }
                }
                note?.let { Text(it, style = TvType.small, color = if (focused) c.bg else if (recording.state == LiveRecordingState.LiveRecordingStateFailed) c.danger else c.warn, maxLines = 3) }
            }
        },
        onLongClick = { menu(true) },
        modifier = modifier.heightIn(min = TvDimens.Menu.Item).menuKey(stringResource(R.string.tv_liveTv_menu, name), menu).focusKey(focus, RecordingSeriesKeys.episode(recording.id)).testTag(RecordingSeriesKeys.episode(recording.id)),
    )
}

/**
 * The menu of one episode (E-M6, E-M21, mockup `#tv/serie-menue-folge`): the name, «Serie · Tag ·
 * Zustand», «Gilt nur für diese Folge»; «Abspielen» (with the player), «Aufnahme öffnen», with
 * `canEdit` a running one «Aufnahme beenden» (after the question), an ended one «Zuordnung
 * korrigieren» (with its page) and «Löschen» («Die übrigen Folgen bleiben», after the question),
 * in the danger colour after the others. The first item has the focus.
 */
@Composable
private fun EpisodeMenu(recording: LiveRecording, held: Boolean, links: RecordingSeriesLinks, onAsk: (EpisodeAsk) -> Unit, onDismiss: () -> Unit) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    val separator = stringResource(R.string.format_separator)
    CompositionLocalProvider(LocalOpenedByHeldOk provides held) {
        TvSideMenu(episodeName(recording), onDismiss = onDismiss, initialFocus = first) {
            Column(Modifier.testTag(RecordingSeriesKeys.MENU), verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
                val state = stateBadge(recording.state)?.text
                Text(listOfNotNull(recordingTitle(recording), dayText(recording.start), state).joinToString(separator), style = TvType.body, color = c.tx2)
                Text(stringResource(R.string.liveTv_recordings_episodeMenu_scope), style = TvType.small, color = c.tx3, modifier = Modifier.padding(bottom = TvDimens.m))
                var taken = false
                fun firstOnce(): Modifier = if (taken) Modifier else Modifier.focusRequester(first).also { taken = true }
                val play = links.play
                val target = recordingPlayTarget(recording)
                if (play != null && target != null) {
                    TvMenuItem(stringResource(target.label), onClick = { onDismiss(); play(recording, target.fromStart) }, icon = SlouchcatIcon.Play.vector, chevron = false, modifier = firstOnce().testTag(RecordingSeriesKeys.MENU_PLAY))
                }
                links.open?.let { open ->
                    TvMenuItem(stringResource(R.string.liveTv_recordings_choice_open), onClick = { onDismiss(); open(recording) }, icon = SlouchcatIcon.Info.vector, subtitle = stringResource(R.string.liveTv_recordings_choice_openHelp), modifier = firstOnce().testTag(RecordingSeriesKeys.MENU_OPEN))
                }
                val editable = recording.canEdit && !recording.notRunHere
                if (editable && recording.state == LiveRecordingState.LiveRecordingStateRecording) {
                    TvMenuItem(
                        stringResource(R.string.liveTv_recordings_choice_stop),
                        onClick = { onAsk(EpisodeAsk.Stop(recording)) },
                        icon = SlouchcatIcon.Close.vector,
                        subtitle = stringResource(R.string.liveTv_recordings_choice_stopHelp),
                        chevron = false,
                        danger = true,
                        modifier = firstOnce().testTag(RecordingSeriesKeys.MENU_STOP),
                    )
                } else if (editable && recording.state != LiveRecordingState.LiveRecordingStatePlanned && recording.state != LiveRecordingState.LiveRecordingStateWaiting) {
                    links.match?.let { match ->
                        TvMenuItem(stringResource(R.string.liveTv_recordings_match_button), onClick = { onDismiss(); match(recording) }, icon = SlouchcatIcon.Search.vector, chevron = false, modifier = firstOnce().testTag(RecordingSeriesKeys.MENU_MATCH))
                    }
                    TvMenuItem(
                        stringResource(R.string.liveTv_recordings_delete_button),
                        onClick = { onAsk(EpisodeAsk.Delete(recording)) },
                        icon = SlouchcatIcon.Trash.vector,
                        subtitle = stringResource(R.string.liveTv_recordings_episodeMenu_deleteHelp),
                        chevron = false,
                        danger = true,
                        modifier = firstOnce().testTag(RecordingSeriesKeys.MENU_DELETE),
                    )
                } else if (!recording.canEdit) {
                    TvNote(stringResource(R.string.liveTv_recordings_detail_notYours), small = true)
                }
                if (!taken) TvMenuItem(stringResource(R.string.common_close), onClick = onDismiss, icon = SlouchcatIcon.Close.vector, chevron = false, modifier = firstOnce().testTag(RecordingMenuKeys.CLOSE))
            }
        }
    }
}

/** The still of an episode line: 16:9. */
private const val STILL_RATIO = 16f / 9f
