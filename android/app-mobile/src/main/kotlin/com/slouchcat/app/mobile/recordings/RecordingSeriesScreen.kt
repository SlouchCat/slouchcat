package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.slouchcat.app.mobile.common.fileSize
import com.slouchcat.app.mobile.item.episodeCode
import com.slouchcat.app.mobile.livetv.LiveTvBarFrame
import com.slouchcat.app.mobile.livetv.LiveTvTarget
import com.slouchcat.app.mobile.media.DetailFacts
import com.slouchcat.app.mobile.media.DetailHero
import com.slouchcat.app.mobile.media.DetailSizes
import com.slouchcat.app.mobile.media.DetailTitle
import com.slouchcat.app.mobile.media.EpisodeLine
import com.slouchcat.app.mobile.media.MediaImage
import com.slouchcat.app.mobile.media.PagingFooter
import com.slouchcat.app.mobile.media.factText
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.RecordingSeriesUiState
import com.slouchcat.core.browse.recordings.episodeDigits
import com.slouchcat.core.browse.recordings.recordingEpisode
import com.slouchcat.core.browse.recordings.recordingPlayTarget
import com.slouchcat.core.browse.recordings.recordingSeason
import com.slouchcat.core.browse.recordings.recordingStateRes
import com.slouchcat.core.browse.recordings.recordingTitle
import com.slouchcat.core.design.Badge
import com.slouchcat.core.design.BadgeTone
import com.slouchcat.core.design.SheetText
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.design.isWideLayout
import com.slouchcat.core.media.ImageSet
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.MoreState
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.strings.R

/** Where the page of a recorded series leads: back, the bar, an episode's details ([open]) and the player ([play], B5). */
internal data class RecordingSeriesLinks(
    val back: () -> Unit,
    val bar: (LiveTvTarget) -> Unit,
    val open: ((LiveRecording) -> Unit)? = null,
    val play: ((LiveRecording, Boolean) -> Unit)? = null,
)

/** What the page of a series asks of its page model; each action acts on one episode only (E-M6). */
internal interface RecordingSeriesEvents {
    fun onRetry()

    fun onMore()

    fun onStop(recording: LiveRecording)

    fun onDelete(recording: LiveRecording)

    fun onMatch(recording: LiveRecording)
}

/** Test tags of the page of a series. */
internal object RecordingSeriesKeys {
    const val PLAY = "recording-series-play"

    fun episode(id: String) = "recording-episode-$id"

    fun play(id: String) = "recording-episode-play-$id"

    fun menu(id: String) = "recording-episode-menu-$id"

    const val SHEET_PLAY = "recording-episode-sheet-play"
    const val SHEET_MATCH = "recording-episode-sheet-match"
    const val SHEET_DELETE = "recording-episode-sheet-delete"
    const val SHEET_STOP = "recording-episode-sheet-stop"
}

/** What the page asks about one episode: its sheet «…», the question before deleting or ending. */
private sealed interface EpisodeAsk {
    val recording: LiveRecording

    data class Menu(override val recording: LiveRecording) : EpisodeAsk

    data class Delete(override val recording: LiveRecording) : EpisodeAsk

    data class Stop(override val recording: LiveRecording) : EpisodeAsk
}

/**
 * A recorded series (concept 32 14.4, 14.8; mockup `#handy/serie`, `#handy/serie-menue-folge`, web
 * `RecordingSeriesPage`): in the frame of «Fernsehen» with «Aufnahmen» chosen; the head like the
 * details, without «Löschen» and «Zuordnung korrigieren» (E-M6): «Serie», the title, «Jahr · Sender ·
 * n Folgen · Grösse · Originalqualität», the series rule, the summary, «Abspielen: E03»; below the
 * seasons with the episode lines (still or fallback card, «E01 · Titel», channel and length, day and
 * «Erstellt von», state and reason, play). «…» of an episode opens its sheet: «Abspielen», with
 * `canEdit` «Zuordnung korrigieren» and «Löschen» (after a question), a running one «Aufnahme
 * beenden» (after a question). «Not there» only once every list is read (`missing`, rule 12).
 */
@Composable
internal fun RecordingSeriesScreen(
    state: RecordingSeriesUiState,
    images: ServerImages?,
    links: RecordingSeriesLinks,
    events: RecordingSeriesEvents,
    modifier: Modifier = Modifier,
    /** The last episode was deleted here: the page says «gelöscht», not «not there» (H-6 of the review of 7b, web). */
    gone: Boolean = false,
) {
    val c = SlouchcatTheme.colors
    var ask by remember { mutableStateOf<EpisodeAsk?>(null) }
    LiveTvBarFrame(LiveTvTarget.Recordings, recordings = true, onSelect = links.bar, modifier = modifier.background(c.bg), bar = !state.missing) {
        Box(Modifier.fillMaxSize()) {
            val shown = state.shown
            when {
                gone && shown.isEmpty() -> NotThere(Loadable.Failed(LoadError.NotFound), events::onRetry, R.string.liveTv_recordings_done_deleted)
                state.missing -> NotThere(Loadable.Failed(LoadError.NotFound), events::onRetry, R.string.liveTv_recordings_series_notFound)
                shown.isEmpty() && state.episodes.items !is Loadable.Ready -> NotThere(state.episodes.items, events::onRetry)
                shown.isEmpty() && !(state.runningRead && state.rulesRead) -> NotThere(Loadable.Loading, events::onRetry)
                else -> SeriesPage(state, images, links, events, onAsk = { ask = it })
            }
            BackOverPicture(links.back)
        }
    }
    when (val shown = ask) {
        is EpisodeAsk.Menu -> EpisodeSheet(shown.recording, links, events, onAsk = { ask = it }, onClose = { ask = null })
        is EpisodeAsk.Delete -> Question(
            stringResource(R.string.liveTv_recordings_delete_title),
            deleteBody(shown.recording),
            stringResource(R.string.liveTv_recordings_delete_confirm),
            onConfirm = { events.onDelete(shown.recording) },
            onClose = { ask = null },
        )
        is EpisodeAsk.Stop -> Question(
            stringResource(R.string.liveTv_recordings_stop_title),
            stringResource(R.string.liveTv_recordings_stop_body, episodeName(shown.recording)),
            stringResource(R.string.liveTv_recordings_stop_confirm),
            onConfirm = { events.onStop(shown.recording) },
            onClose = { ask = null },
        )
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

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SeriesPage(state: RecordingSeriesUiState, images: ServerImages?, links: RecordingSeriesLinks, events: RecordingSeriesEvents, onAsk: (EpisodeAsk) -> Unit) {
    val c = SlouchcatTheme.colors
    val wide = isWideLayout()
    val episodes = state.shown
    val head = episodes.firstOrNull { it.metadata?.images?.isNotEmpty() == true } ?: episodes.firstOrNull()
    val title = head?.metadata?.title ?: state.rule?.title ?: head?.let { recordingTitle(it) } ?: stringResource(R.string.liveTv_recordings_detail_media_show)
    val backdrop = head?.let { images?.recordingBackdrops(it.id, it.metadata?.images) } ?: ImageSet.NONE
    val poster = head?.let { images?.recordingPosters(it.id, it.metadata?.images) } ?: ImageSet.NONE
    val heroHeight = if (wide) DetailSizes.HERO_WIDE else DetailSizes.HERO_PHONE
    val pictured = !backdrop.isEmpty || !poster.isEmpty
    val pad = if (wide) Modifier.padding(horizontal = 40.dp) else Modifier.padding(horizontal = gutter())
    // The head overlaps the picture; on a wide screen it rises further into it.
    val overlap = if (wide) DetailSizes.HEAD_OVERLAP + 120.dp else DetailSizes.HEAD_OVERLAP
    val headTop = if (pictured) heroHeight - overlap else 64.dp
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(bottom = 32.dp)) {
        Box(Modifier.fillMaxWidth()) {
            if (pictured) DetailHero(backdrop, title, wide, Modifier.fillMaxWidth().height(heroHeight), blurred = poster)
            Column(
                Modifier.fillMaxWidth().padding(top = headTop).then(pad).widthIn(max = 860.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) { Badge(stringResource(R.string.liveTv_recordings_detail_media_show)) }
                DetailTitle(title, ImageSet.NONE, centered = false)
                val channel = state.rule?.channelName ?: head?.channelName
                val count = state.episodes.total + state.running.count { running -> state.episodes.loaded.none { it.id == running.id } }
                val bytes = episodes.sumOf { it.sizeBytes }
                val facts = listOfNotNull(
                    head?.metadata?.year?.toString(),
                    channel,
                    pluralCount(R.plurals.liveTv_recordings_episodes, count),
                    if (episodes.isNotEmpty()) fileSize(bytes) else null,
                    stringResource(R.string.liveTv_recordings_detail_quality),
                )
                DetailFacts(facts.map { factText(it) }, centered = false)
                state.rule?.let { rule ->
                    val line = rule.createdByProfile?.let { stringResource(R.string.liveTv_recordings_series_ruleBy, it, rule.channelName) } ?: stringResource(R.string.liveTv_recordings_series_rule, rule.channelName)
                    Text(line, style = SlouchcatType.caption, color = c.tx2)
                }
                head?.metadata?.overview?.takeIf { it.isNotBlank() }?.let { Text(it, style = SlouchcatType.body, color = c.tx2, maxLines = 4) }
                val play = links.play
                val next = nextEpisode(episodes)
                val target = next?.let { recordingPlayTarget(it) }
                if (play != null && next != null && target != null) {
                    // «S02E03» once the series has more than one season (H-7 of the review of 7b), else «E03».
                    val seasons = episodes.mapNotNull { recordingSeason(it) }.distinct().size
                    val number = recordingEpisode(next)
                    val code = when {
                        number == null -> episodeName(next)
                        seasons > 1 -> episodeCode(recordingSeason(next), number, null) ?: episodeName(next)
                        else -> stringResource(R.string.liveTv_recordings_series_episodeNumber, episodeDigits(number))
                    }
                    SlouchcatButton(
                        stringResource(R.string.liveTv_recordings_play_labelFor, stringResource(target.label), code),
                        onClick = { play(next, target.fromStart) },
                        leadingIcon = SlouchcatIcon.Play,
                        modifier = Modifier.heightIn(min = 54.dp).testTag(RecordingSeriesKeys.PLAY),
                    )
                }
            }
        }
        val seasons = episodes.groupBy { recordingSeason(it) }.toSortedMap(compareBy(nullsLast()) { it })
        Column(pad.widthIn(max = 860.dp).padding(top = 18.dp)) {
            if (episodes.isEmpty()) SheetText(stringResource(R.string.liveTv_recordings_series_empty))
            seasons.forEach { (season, list) ->
                Text(
                    if (season == null) stringResource(R.string.liveTv_recordings_series_otherEpisodes) else stringResource(R.string.liveTv_recordings_series_season, season.toString()),
                    style = SlouchcatType.strong.copy(fontSize = 19.sp, lineHeight = 24.sp),
                    color = c.tx,
                    modifier = Modifier.padding(top = 12.dp, bottom = 6.dp).semantics { heading() },
                )
                list.sortedWith(compareBy(nullsLast()) { recordingEpisode(it) }).forEach { recording ->
                    EpisodeRow(recording, images, links, onAsk)
                }
            }
            val paged = state.episodes
            if (paged.hasMore || paged.more != MoreState.Idle) {
                LaunchedEffect(paged.loaded.size, paged.more) { if (paged.hasMore && paged.more == MoreState.Idle) events.onMore() }
                PagingFooter(paged.more, onRetry = events::onMore)
            }
        }
    }
}

/**
 * One episode of the series (building block d): the still or the fallback card (with the episode's
 * code and title, not the series again: H7 of the design review of 7b), the name, the facts, the
 * state, play and «…».
 */
@Composable
private fun EpisodeRow(recording: LiveRecording, images: ServerImages?, links: RecordingSeriesLinks, onAsk: (EpisodeAsk) -> Unit) {
    val c = SlouchcatTheme.colors
    val name = episodeName(recording)
    val separator = stringResource(R.string.format_separator)
    val still = images?.recordingStills(recording.id, recording.metadata?.images)?.takeIf { !it.isEmpty } ?: images?.recordingBackdrops(recording.id, recording.metadata?.images) ?: ImageSet.NONE
    val meta = listOf(recording.channelName, pluralCount(R.plurals.liveTv_recordings_dialog_minutes, minutesBetween(recording.start, recording.end))).joinToString(separator)
    val target = recordingPlayTarget(recording)
    val play = links.play
    val open = links.open
    val progress = recording.progress?.takeIf { it.positionMs > 0 && it.durationMs > 0 }?.let { (it.positionMs.toFloat() / it.durationMs).coerceIn(0f, 1f) }
    EpisodeLine(
        title = name,
        still = { if (still.isEmpty) RecordingStandIn(recording, images, Modifier.fillMaxSize(), title = name) else MediaImage(still, name, Modifier.fillMaxSize()) },
        modifier = Modifier.testTag(RecordingSeriesKeys.episode(recording.id)),
        meta = meta,
        progress = progress,
        onOpen = open?.let { { it(recording) } },
        openLabel = stringResource(R.string.liveTv_recordings_choice_open),
        below = {
            val line = listOfNotNull(dayText(recording.start), recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_createdBy, it) }).joinToString(separator)
            Text(line, style = SlouchcatType.caption, color = c.tx3)
            recordingNotes(recording).firstOrNull()?.let { (text, danger) -> Text(text, style = SlouchcatType.caption, color = if (danger) c.danger else c.warn) }
        },
        label = recordingStateRes(recording.state)?.let { word ->
            {
                val running = recording.state == LiveRecordingState.LiveRecordingStateRecording
                Badge(stringResource(word), tone = if (running) BadgeTone.Accent else BadgeTone.Neutral, icon = if (running) SlouchcatIcon.Record else null)
            }
        },
    ) {
        if (play != null && target != null) {
            SlouchcatIconButton(
                SlouchcatIcon.Play,
                stringResource(R.string.liveTv_recordings_play_labelFor, stringResource(target.label), name),
                onClick = { play(recording, target.fromStart) },
                tint = c.tx2,
                modifier = Modifier.testTag(RecordingSeriesKeys.play(recording.id)),
            )
        }
        if (recording.canEdit && !recording.notRunHere || (play != null && target != null)) {
            SlouchcatIconButton(SlouchcatIcon.Dots, stringResource(R.string.liveTv_recordings_planned_menu, name), onClick = { onAsk(EpisodeAsk.Menu(recording)) }, modifier = Modifier.testTag(RecordingSeriesKeys.menu(recording.id)))
        }
    }
}

/**
 * The sheet «…» of one episode (E-M6, mockup `#handy/serie-menue-folge`, web `EpisodeMenu`): the
 * name, «Gilt nur für diese Folge», «Abspielen» or «Fortsetzen»; with `canEdit` a running one
 * «Aufnahme beenden», an ended one «Zuordnung korrigieren» and «Löschen» («Die übrigen Folgen bleiben»).
 */
@Composable
private fun EpisodeSheet(recording: LiveRecording, links: RecordingSeriesLinks, events: RecordingSeriesEvents, onAsk: (EpisodeAsk) -> Unit, onClose: () -> Unit) {
    val name = episodeName(recording)
    ActionSheet(name, onDismiss = onClose) {
        val state = recordingStateRes(recording.state)?.let { stringResource(it) }
        SheetText(listOfNotNull(recordingTitle(recording), dayText(recording.start), state).joinToString(stringResource(R.string.format_separator)))
        SheetText(stringResource(R.string.liveTv_recordings_episodeMenu_scope))
        val play = links.play
        val target = recordingPlayTarget(recording)
        if (play != null && target != null) {
            ActionRow(stringResource(target.label), SlouchcatIcon.Play, onClick = { onClose(); play(recording, target.fromStart) }, tag = RecordingSeriesKeys.SHEET_PLAY)
        }
        val editable = recording.canEdit && !recording.notRunHere
        if (editable && recording.state == LiveRecordingState.LiveRecordingStateRecording) {
            ActionRow(stringResource(R.string.liveTv_recordings_choice_stop), SlouchcatIcon.Close, onClick = { onAsk(EpisodeAsk.Stop(recording)) }, danger = true, tag = RecordingSeriesKeys.SHEET_STOP)
        } else if (editable && recording.state !in setOf(LiveRecordingState.LiveRecordingStatePlanned, LiveRecordingState.LiveRecordingStateWaiting)) {
            ActionRow(stringResource(R.string.liveTv_recordings_match_button), SlouchcatIcon.Search, onClick = { onClose(); events.onMatch(recording) }, tag = RecordingSeriesKeys.SHEET_MATCH)
            ActionRow(
                stringResource(R.string.liveTv_recordings_delete_button),
                SlouchcatIcon.Trash,
                onClick = { onAsk(EpisodeAsk.Delete(recording)) },
                detail = stringResource(R.string.liveTv_recordings_episodeMenu_deleteHelp),
                danger = true,
                tag = RecordingSeriesKeys.SHEET_DELETE,
            )
        }
    }
}
