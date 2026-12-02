package com.slouchcat.app.tv.live

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.EmptyAction
import com.slouchcat.app.tv.browse.EmptyState
import com.slouchcat.app.tv.browse.IconAction
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.browse.runtimeText
import com.slouchcat.app.tv.common.LoadableContent
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.StartFocus
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvCardRow
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingSeries
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingPlay
import com.slouchcat.core.browse.live.LiveRecordingsUi
import com.slouchcat.core.browse.live.LiveRuleDetail
import com.slouchcat.core.browse.live.ruleOrigin
import com.slouchcat.core.browse.live.running
import com.slouchcat.core.browse.live.toBrief
import com.slouchcat.core.browse.live.unwatched
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.strings.R
import com.slouchcat.app.tv.player.timecode
import okhttp3.HttpUrl

/* LS-08, LS-09 and LS-14 of the TV app (concept 28 stage 5, `14` 3.8, 3.9, 3.14; mockup `tv/js/pages-3.js`). */

/** What LS-08 can be asked to do. */
interface LiveRecordingsEvents {
    fun onTab(tab: LiveTab)
    fun onOpen(row: LiveRecordingBrief)
    fun onScheduled()
    fun onNew()
    fun onProfiles()
    fun onGuide()
    fun onNearEnd(row: String)
    fun onRetry()

    /** Stage 6: a stack of the row «Serien»: its recordings (LS-08 `?series=`). */
    fun onStack(stack: LiveRecordingSeries) = Unit

    /** Stage 6: «Meine Aufnahmen» of the list of one stack. */
    fun onAllRecordings() = Unit
}

/**
 * LS-08 «Meine Aufnahmen» on the TV (`14` 3.8 TV: rows; mockup `#/live/recordings`): the head with
 * the tab row and the count, «Geplant (5)», «Neue Aufnahme» (LD-03), for the primary profile
 * «Aufnahmen meiner Profile · Luca, Mia» (LS-14), the storage of the account, then the rows
 * «Läuft» (only while one runs), «Neu» (never watched), «Alle» and, closed, «Fehlgeschlagen und
 * nicht aufgenommen» with its count; OK on a card opens LS-09. Serien and the stacks come with
 * stage 6 (Z-1). Empty: «Noch keine Aufnahmen» with «Zum Programm».
 */
@Composable
fun LiveRecordingsScreen(
    ui: LiveRecordingsUi,
    running: Paged<LiveRecordingBrief>,
    grid: Paged<LiveRecordingBrief>,
    failed: Paged<LiveRecordingBrief>,
    server: HttpUrl?,
    events: LiveRecordingsEvents,
    guide: Boolean = false,
    now: Long = rememberNow(),
    /** The dialogs of the page over it; [restore] gives the focus back to what opened them. */
    dialogs: @Composable (restore: () -> Unit) -> Unit = {},
    /** Stage 6: the title of one stack (LS-08 `?series=`): the page lists its recordings only. */
    stackTitle: String? = null,
    /** Stage 6: «Behalte die letzten N» of the stack (`LiveRecordingSeries.keepLast`); `null` takes it from the recordings. */
    stackKeepLast: Int? = null,
) {
    val focus = rememberFocusMemory()
    var failedOpen by rememberSaveable { mutableStateOf(false) }
    val runningRows = running.loaded
    val all = grid.loaded
    // «Neu»: never watched, also with gaps (`14` 3.8 «Neu = nie angesehen»).
    val fresh = all.filter { (it.state == LiveRecordingState.COMPLETED || it.state == LiveRecordingState.INCOMPLETE) && it.unwatched }
    val bad = failed.loaded
    val count = ui.counts?.all
    // Stage 6: the recordings of a stack show in the row «Serien», not again in «Alle» (`14` 3.8).
    val stacks = ui.series
    val rest = ui.unstacked(all)
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(top = TvDimens.safeY, bottom = TvDimens.safeY)) {
        LiveHead(
            title = stackTitle ?: stringResource(R.string.live_recordings_title),
            count = count?.let { pluralCount(if (stackTitle != null) R.plurals.app_item_episodes else R.plurals.live_recordings_count, it) },
            tab = LiveTab.Recordings,
            focus = focus,
            onTab = events::onTab,
            guide = guide,
        )
        if (stackTitle != null) {
            // «Alle Aufnahmen» back, and «Behalte die letzten 10 Folgen» of the rule as its recordings carry it, else «Alle Folgen behalten».
            val keepLast = stackKeepLast ?: (runningRows + all).firstNotNullOfOrNull { it.retention.keepLast }
            Column(Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
                TvButton(
                    stringResource(R.string.live_recordings_series_back),
                    onClick = events::onAllRecordings,
                    icon = SlouchcatIcon.Back.vector,
                    kind = TvButtonKind.Ghost,
                    modifier = Modifier.focusKey(focus, RuleKeys.ALL_RECORDINGS).testTag(RuleKeys.ALL_RECORDINGS),
                )
                Text(
                    keepLast?.let { pluralCount(R.plurals.live_recordings_retention_keepLast, it) } ?: stringResource(R.string.live_recordings_series_keepAll),
                    style = TvType.body,
                    color = SlouchcatTheme.colors.tx2,
                )
            }
        } else FlowRow(
            Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l),
            horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
            verticalArrangement = Arrangement.spacedBy(TvDimens.m),
        ) {
            TvButton(
                ui.scheduled?.let { stringResource(R.string.live_recordings_scheduledCount, it.toString()) } ?: stringResource(R.string.live_recordings_scheduledLink),
                onClick = events::onScheduled,
                icon = SlouchcatIcon.Clock.vector,
                kind = TvButtonKind.Ghost,
                modifier = Modifier.focusKey(focus, RecordingKeys.SCHEDULED).testTag(RecordingKeys.SCHEDULED),
            )
            TvButton(
                stringResource(R.string.live_recordings_newRecording),
                onClick = events::onNew,
                icon = SlouchcatIcon.Plus.vector,
                kind = TvButtonKind.Ghost,
                modifier = Modifier.focusKey(focus, RecordingKeys.NEW).testTag(RecordingKeys.NEW),
            )
            if (ui.profiles.isNotEmpty()) {
                TvButton(
                    stringResource(R.string.live_recordings_profilesLink) + stringResource(R.string.format_separator) + ui.profiles.joinToString(stringResource(R.string.format_listSeparator)) { it.name },
                    onClick = events::onProfiles,
                    icon = SlouchcatIcon.Users.vector,
                    kind = TvButtonKind.Ghost,
                    modifier = Modifier.focusKey(focus, RecordingKeys.PROFILES).testTag(RecordingKeys.PROFILES),
                )
            }
        }
        ui.usage?.let { UsageMeter(it, Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l)) }
        val nothing = runningRows.isEmpty() && all.isEmpty() && bad.isEmpty()
        when {
            !nothing -> {
                if (runningRows.isNotEmpty()) RecordingRow(stringResource(R.string.live_recordings_runningTitle), RecordingKeys.ROW_RUNNING, runningRows, server, focus, now, events)
                if (fresh.isNotEmpty()) RecordingRow(stringResource(R.string.live_recordings_new), RecordingKeys.ROW_NEW, fresh, server, focus, now, events)
                if (stacks.isNotEmpty()) SeriesStackRow(stacks, focus, events::onStack, server)
                if (rest.isNotEmpty()) RecordingRow(stringResource(R.string.live_recordings_filter_all), RecordingKeys.ROW_ALL, rest, server, focus, now, events)
                if (bad.isNotEmpty()) {
                    TvMenuItem(
                        stringResource(R.string.live_recordings_failedTitle),
                        onClick = { failedOpen = !failedOpen },
                        icon = if (failedOpen) SlouchcatIcon.Down.vector else SlouchcatIcon.Right.vector,
                        subtitle = pluralCount(R.plurals.live_recordings_count, failed.total),
                        chevron = false,
                        modifier = Modifier
                            .padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l)
                            .widthIn(max = TvDimens.Note.Max)
                            .focusKey(focus, RecordingKeys.FOLD_FAILED)
                            .testTag(RecordingKeys.FOLD_FAILED),
                    )
                    if (failedOpen) RecordingRow(null, RecordingKeys.ROW_FAILED, bad, server, focus, now, events)
                }
            }
            grid.items == Loadable.Empty && running.items !is Loadable.Loading && failed.items !is Loadable.Loading -> EmptyState(
                RecordingIcons.Record,
                stringResource(R.string.live_recordings_empty_title),
                stringResource(R.string.live_recordings_empty_body),
                modifier = Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX),
                action = if (guide) {
                    { EmptyAction(stringResource(R.string.live_programme_toGuide), SlouchcatIcon.Grid.vector, events::onGuide, Modifier.focusKey(focus, RecordingKeys.EMPTY).testTag(RecordingKeys.EMPTY)) }
                } else {
                    null
                },
            )
            else -> LoadableContent(
                grid.items,
                onRetry = events::onRetry,
                modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l),
                retryModifier = Modifier.focusKey(focus, RecordingKeys.RETRY),
            ) {}
        }
    }
    val first = runningRows.firstOrNull()?.let { RecordingKeys.card(RecordingKeys.ROW_RUNNING, it.id) }
        ?: fresh.firstOrNull()?.let { RecordingKeys.card(RecordingKeys.ROW_NEW, it.id) }
        ?: stacks.firstOrNull()?.let { RuleKeys.stack(it.ruleId) }
        ?: rest.firstOrNull()?.let { RecordingKeys.card(RecordingKeys.ROW_ALL, it.id) }
    focus.StartFocus(
        when {
            first != null -> first
            bad.isNotEmpty() -> RecordingKeys.FOLD_FAILED
            grid.items is Loadable.Failed -> RecordingKeys.RETRY
            grid.items == Loadable.Empty && guide -> RecordingKeys.EMPTY
            stackTitle != null -> RuleKeys.ALL_RECORDINGS
            else -> RecordingKeys.NEW
        },
        grid.items::class,
        running.items::class,
        stacks.isEmpty(),
    )
    dialogs { focus.restore() }
}

@Composable
private fun RecordingRow(title: String?, rowKey: String, items: List<LiveRecordingBrief>, server: HttpUrl?, focus: FocusMemory, now: Long, events: LiveRecordingsEvents) {
    TvCardRow(
        title = title,
        items = items,
        key = { it.id },
        focus = focus,
        rowKey = rowKey,
        modifier = Modifier.padding(top = TvDimens.l),
    ) { row, modifier ->
        val index = items.indexOf(row)
        RecordingCard(
            row,
            server,
            now,
            onClick = { events.onOpen(row) },
            modifier = modifier.testTag(RecordingKeys.card(rowKey, row.id)).onFocusChanged { if (it.isFocused && index >= items.size - NEAR_END) events.onNearEnd(rowKey) },
        )
    }
}

/** What LS-09 can be asked to do. */
interface LiveRecordingEvents {
    fun onTab(tab: LiveTab)
    fun onPlay(from: String)
    fun onRetention()
    fun onStop()
    fun onDelete()
    fun onBack()
    fun onRetry()

    /** Stage 6: «Herkunft» of a recording of a rule: LS-11 on its tab. */
    fun onRule(kind: LiveRuleKind) = Unit
}

/**
 * LS-09 «Aufnahme-Detail» on the TV (`14` 3.9; mockup `#/live/recordings/:id`): on the left the
 * channel and day, the title, «1 Std. 42 Min., davon Vorlauf 2 Min. und Nachlauf 10 Min.» with the
 * size and the retention, the state («Vollständig aufgenommen.», «Unvollständig: 2 Lücken …» with
 * the gaps in words and the line with the gaps hatched, «Nimmt auf …», why it failed), the switch
 * to a fallback source, the tracks, the tracks not recorded (U-16), for the primary profile whose
 * recording it is and whether it plays, the origin. On the right the buttons the server allows
 * (`actions`): «Weiter ab 35:12» and «Von vorne» or «Abspielen», «Aufbewahrung» (LD-11), «Aufnahme
 * beenden», «Löschen» or «Entfernen» (LD-06). A recording that is gone says so.
 */
@Composable
fun LiveRecordingScreen(state: Loadable<LiveRecordingDetail>, events: LiveRecordingEvents, canPlay: Boolean = true, guide: Boolean = false, inLive: Boolean = true, now: Long = rememberNow(),
    /** The dialogs of the page over it; [restore] gives the focus back to what opened them. */
    dialogs: @Composable (restore: () -> Unit) -> Unit = {},
) {
    val c = SlouchcatTheme.colors
    val focus = rememberFocusMemory()
    val detail = (state as? Loadable.Ready)?.value
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(top = TvDimens.safeY, bottom = TvDimens.safeY)) {
        if (inLive) LiveTabs(LiveTab.Recordings, focus, events::onTab, guide = guide)
        when {
            detail != null -> RecordingDetail(detail, focus, events, canPlay, now)
            state is Loadable.Failed && state.error == LoadError.NotFound -> {
                Column(Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.xl), verticalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                    TvNote(stringResource(R.string.live_rec_player_gone), icon = SlouchcatIcon.Info.vector)
                    TvButton(stringResource(R.string.live_rec_mine), onClick = events::onBack, icon = SlouchcatIcon.Film.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusKey(focus, RecordingKeys.TO_RECORDINGS).testTag(RecordingKeys.TO_RECORDINGS))
                }
            }
            else -> LoadableContent(state, onRetry = events::onRetry, modifier = Modifier.padding(start = LocalContentStart.current, top = TvDimens.l), retryModifier = Modifier.focusKey(focus, RecordingKeys.RETRY)) {}
        }
    }
    val r = detail?.recording
    focus.StartFocus(
        when {
            r == null && state is Loadable.Failed && state.error == LoadError.NotFound -> RecordingKeys.TO_RECORDINGS
            r == null && state is Loadable.Failed -> RecordingKeys.RETRY
            r == null -> RecordingKeys.WAIT
            detail.play is LiveRecordingPlay.Resume && canPlay -> RecordingKeys.RESUME
            detail.play != null && canPlay -> RecordingKeys.PLAY
            r.actions.retention -> RecordingKeys.RETENTION
            r.actions.stop -> RecordingKeys.STOP
            else -> RecordingKeys.DELETE
        },
        state::class,
    )
    dialogs { focus.restore() }
}

@Composable
private fun RecordingDetail(detail: LiveRecordingDetail, focus: FocusMemory, events: LiveRecordingEvents, canPlay: Boolean, now: Long) {
    val c = SlouchcatTheme.colors
    val r = detail.recording
    val sep = stringResource(R.string.format_separator)
    val other = r.ownedByOtherProfile
    val done = r.state in listOf(LiveRecordingState.COMPLETED, LiveRecordingState.INCOMPLETE, LiveRecordingState.CANCELLED) || r.state.running
    Row(Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l), horizontalArrangement = Arrangement.spacedBy(TvDimens.xl)) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
            Text(
                listOfNotNull(listOfNotNull(r.channelNumber?.toString(), r.channelName).joinToString(" "), dayText(r.start), other?.let { stringResource(R.string.live_recordings_detail_otherTitle, it.profileName) }).joinToString(sep),
                style = TvType.body,
                color = c.tx2,
            )
            Text(fullTitle(r.title, r.subtitle), style = TvType.h1, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() })
            if (done) {
                val minutes = coreMinutes(r.toBrief(), now)
                val length = runtimeText(minutes)
                val pre = r.preMinutes ?: 0
                val post = r.postMinutes ?: 0
                val lengthText = if (pre > 0 || post > 0) stringResource(R.string.live_recordings_detail_lengthPadded, length, pre.toString(), post.toString()) else length
                val size = r.bytes?.let { b -> if (r.state.running) stringResource(R.string.live_recordings_detail_sizeSoFar, sizeText(b)) else sizeText(b) }
                Text(listOfNotNull(coreRange(r.toBrief()), lengthText, size).joinToString(sep), style = TvType.large, color = c.tx)
                Text(retentionText(r.retention), style = TvType.body, color = c.tx2)
            }
            StateNote(detail, now)
            for (at in detail.switches) TvNote(stringResource(R.string.live_recordings_detail_switched, clockText(at)), icon = SlouchcatIcon.Info.vector, small = true)
            val tracks = r.tracks
            val audio = tracks?.audio.orEmpty().map { trackName(it.label, it.language) }
            val subtitles = tracks?.subtitles.orEmpty().map { trackName(it.label, it.language) }
            if (audio.isNotEmpty()) Text(stringResource(R.string.live_recordings_detail_audio, audio.joinToString(stringResource(R.string.format_listSeparator))), style = TvType.body, color = c.tx)
            if (subtitles.isNotEmpty()) Text(stringResource(R.string.live_recordings_detail_subtitles, subtitles.joinToString(stringResource(R.string.format_listSeparator))), style = TvType.body, color = c.tx)
            val missing = r.outOfStreamTracks.orEmpty().map { trackName(null, it.language) }
            if (missing.isNotEmpty()) {
                Text(stringResource(R.string.live_recordings_detail_notRecordedTitle), style = TvType.bodyStrong, color = c.tx, modifier = Modifier.semantics { heading() })
                TvNote(stringResource(R.string.live_recordings_detail_notRecorded, missing.joinToString(stringResource(R.string.format_listSeparator))), icon = SlouchcatIcon.Info.vector, small = true)
            }
            if (other != null && done) {
                TvNote(if (canPlay && r.actions.play) stringResource(R.string.live_recordings_detail_otherPlay, other.profileName) else stringResource(R.string.live_recordings_profiles_noPlay), icon = SlouchcatIcon.Info.vector, small = true)
            }
            // Stage 6: «Serienaufnahme ‹Testserie Beta›», a link to LS-11 on its tab while the rule exists (`14` 3.9).
            val rule = detail.origin.ruleOrigin()
            val origin = when {
                rule != null -> rule.name?.let { stringResource(rule.res, it) } ?: stringResource(rule.res)
                r.kind == LiveRecordingKind.INSTANT -> stringResource(R.string.live_recordings_detail_originInstant)
                else -> stringResource(R.string.live_recordings_detail_originPlanned, kindWord(r.kind), shortDay(r.createdAt))
            }
            Text(stringResource(R.string.live_recordings_detail_origin), style = TvType.bodyStrong, color = c.tx, modifier = Modifier.padding(top = TvDimens.s).semantics { heading() })
            val ruleTab = detail.origin.ruleTab
            if (ruleTab != null) {
                // Two lines and «…» for a long name of the rule (review M2), as an entry with a chevron.
                TvMenuItem(origin, onClick = { events.onRule(ruleTab) }, icon = RuleIcons.RecordSeries, modifier = Modifier.focusKey(focus, RuleKeys.ORIGIN).testTag(RuleKeys.ORIGIN))
            } else {
                Text(origin, style = TvType.body, color = c.tx2)
            }
        }
        // As wide as its longest button («Ab Aufnahmebeginn (mit Vorlauf)»), at least a card.
        Column(Modifier.widthIn(min = TvDimens.Card.Wide), verticalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            val play = detail.play.takeIf { canPlay }
            when (play) {
                is LiveRecordingPlay.Resume -> {
                    TvButton(stringResource(R.string.live_recordings_detail_resume, timecode(play.positionMs)), onClick = { events.onPlay(LiveRecordingPlayRoute.RESUME) }, icon = SlouchcatIcon.Play.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusKey(focus, RecordingKeys.RESUME).testTag(RecordingKeys.RESUME))
                    TvButton(stringResource(R.string.live_recordings_detail_fromStart), onClick = { events.onPlay(LiveRecordingPlayRoute.START) }, icon = SlouchcatIcon.Rew.vector, modifier = Modifier.focusKey(focus, RecordingKeys.FROM_START).testTag(RecordingKeys.FROM_START))
                }
                LiveRecordingPlay.Start -> TvButton(stringResource(R.string.live_recordings_detail_play), onClick = { events.onPlay(LiveRecordingPlayRoute.START) }, icon = SlouchcatIcon.Play.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusKey(focus, RecordingKeys.PLAY).testTag(RecordingKeys.PLAY))
                null -> Unit
            }
            // The third start of `14` 3.10: «Ab Aufnahmebeginn (mit Vorlauf)», where there is a pre-roll.
            if (play != null && (r.preMinutes ?: 0) > 0) {
                TvButton(stringResource(R.string.live_rec_player_fromPreRoll), onClick = { events.onPlay(LiveRecordingPlayRoute.FULL) }, icon = SlouchcatIcon.Film.vector, modifier = Modifier.focusKey(focus, RecordingKeys.FROM_PRE_ROLL).testTag(RecordingKeys.FROM_PRE_ROLL))
            }
            if (r.actions.retention) TvButton(stringResource(R.string.live_recordings_detail_retentionAction), onClick = events::onRetention, icon = SlouchcatIcon.Clock.vector, modifier = Modifier.focusKey(focus, RecordingKeys.RETENTION).testTag(RecordingKeys.RETENTION))
            if (r.actions.stop) TvButton(stringResource(R.string.live_recordings_detail_stop), onClick = events::onStop, icon = RecordingIcons.Stop, kind = TvButtonKind.Ghost, modifier = Modifier.focusKey(focus, RecordingKeys.STOP).testTag(RecordingKeys.STOP))
            if (r.actions.delete) {
                TvButton(
                    stringResource(if (r.state == LiveRecordingState.FAILED) R.string.live_recordings_remove else R.string.live_recordings_detail_delete),
                    onClick = events::onDelete,
                    icon = SlouchcatIcon.Trash.vector,
                    kind = TvButtonKind.Ghost,
                    modifier = Modifier.focusKey(focus, RecordingKeys.DELETE).testTag(RecordingKeys.DELETE),
                )
            }
        }
    }
}

/** «Vollständig aufgenommen.», «Unvollständig: …» with the gaps, «Nimmt auf …», why it failed or was cancelled. */
@Composable
private fun StateNote(detail: LiveRecordingDetail, now: Long) {
    val r = detail.recording
    val c = SlouchcatTheme.colors
    when {
        r.filesMissing == true -> TvNote(stringResource(R.string.live_recordings_detail_filesMissing), tone = NoteTone.Bad, small = true)
        r.state == LiveRecordingState.FAILED -> {
            TvNote(stringResource(com.slouchcat.core.browse.live.liveRecordingFailRes(r.toBrief().failReason)), tone = NoteTone.Bad, small = true)
            if (r.failReason?.value == "quota_full") Text(stringResource(R.string.live_recordings_detail_quotaReported), style = TvType.small, color = c.tx2)
        }
        // The dot in `live.record`, never a white one (`14` 6.12), beside the words.
        r.state.running -> RecordingLineNote(stringResource(R.string.live_recordings_writingSince, coreRange(r.toBrief()), sizeText(r.bytes ?: 0)))
        r.state == LiveRecordingState.CANCELLED -> TvNote(stringResource(R.string.live_recordings_cancelledBecause, cancelText(r.toBrief().cancelReason)), tone = NoteTone.Warn, small = true)
        detail.gaps.count > 0 -> Unit
        r.state == LiveRecordingState.COMPLETED -> TvNote(stringResource(R.string.live_recordings_detail_complete), icon = SlouchcatIcon.Check.vector, small = true)
    }
    if (detail.gaps.count > 0) {
        val minutes = ((detail.gaps.totalMs + 30_000) / 60_000).toInt()
        val gaps = pluralCount(R.plurals.live_recordings_gaps, detail.gaps.count, minutes.toString())
        TvNote(stringResource(R.string.live_recordings_detail_incomplete, gaps), tone = NoteTone.Warn, small = true)
        for (gap in detail.lost) Text(gapText(gap), style = TvType.body, color = c.tx)
        val end = r.end ?: now
        RecordingLine(r.start, end, (r.preMinutes ?: 0) * 60_000L, (r.postMinutes ?: 0) * 60_000L, r.gaps, now, Modifier.padding(top = TvDimens.s).testTag(RecordingKeys.TIMELINE))
        Text(pluralCount(R.plurals.live_recordings_detail_gapsHatched, detail.gaps.count), style = TvType.small, color = c.tx2)
    }
}

/** «Nimmt auf: 20:12–21:55 · 1,2 GB bisher» with the dot of a recording in `live.record`. */
@Composable
private fun RecordingLineNote(text: String) {
    val c = SlouchcatTheme.colors
    Row(
        Modifier
            .widthIn(max = TvDimens.Note.Max)
            .background(c.s1, androidx.compose.foundation.shape.RoundedCornerShape(TvDimens.radiusField))
            .padding(horizontal = TvDimens.l, vertical = TvDimens.m)
            .testTag(RecordingKeys.RUNNING_NOTE),
        horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(TvDimens.s + TvDimens.xs).background(com.slouchcat.core.design.SlouchcatTokens.Color.Live.Record.Base, CircleShape))
        Text(text, style = TvType.body, color = c.tx)
    }
}

/** A track by its label or its language («Deutsch»), else «unbekannt». */
@Composable
private fun trackName(label: String?, language: String?): String =
    label?.takeIf { it.isNotBlank() } ?: language?.let { liveLanguageName(it) } ?: stringResource(R.string.live_recordings_detail_trackUnknown)

/** What LS-14 can be asked to do. */
interface LiveProfileRecordingsEvents {
    fun onTab(tab: LiveTab)
    fun onOpenProfile(profileId: Long)
    fun onOpen(row: LiveRecordingBrief)
    fun onPlay(row: LiveRecordingBrief)
    fun onDelete(row: LiveRecordingBrief, owner: String)
    fun onRetry()
    fun onBack()

    /** Stage 6: a rule of a profile opened or closed (its next appointments, read only). */
    fun onOpenRule(rule: LiveRule) = Unit
}

/**
 * LS-14 «Aufnahmen meiner Profile» on the TV (`14` 3.14; mockup `tvProfilesPage`), the primary
 * profile only: the sentence of the page, the storage, then one fold per profile with an age limit
 * («Mia · 4 Aufnahmen · 3,3 GB · 2 geplant»); open, its recordings as rows (OK: LS-09) with
 * «Abspielen» (only with the own «Live-TV», DR-03) and «Löschen» after them, and its appointments
 * only to read with «Planungen ändert nur Mia selbst.». Without the own «Live-TV» (A-12): «Zum
 * Abspielen braucht dein Profil selbst Live-TV.» and no appointments. [inLive] `false`: reached from
 * «Profile verwalten» outside live TV, without the tab row.
 */
@Composable
fun LiveProfileRecordingsScreen(
    state: Loadable<List<LiveProfileRecordings>>,
    open: Map<Long, LiveProfileOpen>,
    usage: LiveRecordingUsage?,
    canPlay: Boolean,
    events: LiveProfileRecordingsEvents,
    inLive: Boolean = true,
    guide: Boolean = false,
    now: Long = rememberNow(),
    /** The dialogs of the page over it; [restore] gives the focus back to what opened them. */
    dialogs: @Composable (restore: () -> Unit) -> Unit = {},
    /** Stage 6: the opened rules of the profiles (`getLiveRecordingRule`, read only). */
    ruleOpen: Map<String, Loadable<LiveRuleDetail>> = emptyMap(),
) {
    val c = SlouchcatTheme.colors
    val focus = rememberFocusMemory()
    val profiles = (state as? Loadable.Ready)?.value.orEmpty()
    val sep = stringResource(R.string.format_separator)
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(top = TvDimens.safeY, bottom = TvDimens.safeY)) {
        if (inLive) {
            LiveHead(stringResource(R.string.live_recordings_profiles_title), null, LiveTab.Recordings, focus, events::onTab, guide = guide)
        } else {
            com.slouchcat.app.tv.browse.PageHead(SlouchcatIcon.Users.vector, stringResource(R.string.live_recordings_profiles_title), null, Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX))
        }
        Column(Modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.l).widthIn(max = TvDimens.Note.Max * 2), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            Text(stringResource(R.string.live_recordings_profiles_intro), style = TvType.large, color = c.tx2)
            if (!canPlay) TvNote(stringResource(R.string.live_recordings_profiles_noPlay) + " " + stringResource(R.string.live_recordings_profiles_noPlayBody), icon = SlouchcatIcon.Info.vector, small = true)
            usage?.let { UsageMeter(it) }
            when (state) {
                is Loadable.Ready -> for (profile in profiles) {
                    val opened = open[profile.profileId]
                    val summary = listOfNotNull(
                        pluralCount(R.plurals.live_recordings_count, profile.count),
                        sizeText(profile.bytes),
                        profile.scheduled?.takeIf { it > 0 && canPlay }?.let { pluralCount(R.plurals.live_recordings_profiles_scheduled, it) },
                        profile.rules?.takeIf { it > 0 && canPlay }?.let { pluralCount(R.plurals.live_rules_profileRules, it) },
                    ).joinToString(sep)
                    ProfileFold(profile, summary, opened != null, onClick = { events.onOpenProfile(profile.profileId) }, modifier = Modifier.focusKey(focus, RecordingKeys.profile(profile.profileId)).testTag(RecordingKeys.profile(profile.profileId)))
                    if (opened != null) ProfileOpen(profile, opened, canPlay, focus, events, now, ruleOpen)
                }
                // No profile with an age limit has recordings or appointments: the page has nothing more.
                Loadable.Empty -> TvButton(stringResource(R.string.common_back), onClick = events::onBack, icon = SlouchcatIcon.Back.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusKey(focus, RecordingKeys.EMPTY).testTag(RecordingKeys.EMPTY))
                else -> LoadableContent(state, onRetry = events::onRetry, retryModifier = Modifier.focusKey(focus, RecordingKeys.RETRY)) {}
            }
        }
    }
    focus.StartFocus(
        when {
            profiles.isNotEmpty() -> RecordingKeys.profile(profiles.first().profileId)
            state is Loadable.Failed -> RecordingKeys.RETRY
            state == Loadable.Empty -> RecordingKeys.EMPTY
            else -> if (inLive) LiveKeys.TAB_RECORDINGS else RecordingKeys.WAIT
        },
        state::class,
    )
    dialogs { focus.restore() }
}

@Composable
private fun ProfileOpen(profile: LiveProfileRecordings, opened: LiveProfileOpen, canPlay: Boolean, focus: FocusMemory, events: LiveProfileRecordingsEvents, now: Long, ruleOpen: Map<String, Loadable<LiveRuleDetail>>) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    Column(Modifier.padding(start = TvDimens.xl), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
        Text(stringResource(R.string.live_recordings_profiles_caption, profile.name), style = TvType.largeStrong, color = c.tx, modifier = Modifier.semantics { heading() })
        when (val recordings = opened.recordings) {
            is Loadable.Ready -> for (row in recordings.value) {
                ProfileRow(row, profile.name, canPlay, focus, events, now)
            }
            Loadable.Empty -> Text(stringResource(R.string.live_recordings_profiles_noRecordings, profile.name), style = TvType.body, color = c.tx2)
            else -> LoadableContent(recordings, onRetry = events::onRetry) {}
        }
        val scheduled = opened.scheduled
        if (scheduled != null) {
            Text(stringResource(R.string.live_recordings_profiles_plannedCaption, profile.name), style = TvType.largeStrong, color = c.tx, modifier = Modifier.padding(top = TvDimens.s).semantics { heading() })
            when (scheduled) {
                is Loadable.Ready -> for (row in scheduled.value) {
                    Text(listOf(whenText(row.start), row.channelName, fullTitle(row.title, row.subtitle), rowKindWord(row)).filter { it.isNotEmpty() }.joinToString(sep), style = TvType.body, color = c.tx)
                }
                Loadable.Empty -> Text(stringResource(R.string.live_recordings_profiles_noScheduled), style = TvType.body, color = c.tx2)
                else -> LoadableContent(scheduled, onRetry = events::onRetry) {}
            }
            // Stage 6 (E-28-43 (B)): its series and recurring rules, only to read.
            opened.rules?.let { ProfileRules(profile.name, it, ruleOpen, focus, events::onOpenRule, events::onRetry) }
            Text(stringResource(R.string.live_recordings_profiles_readOnly, profile.name), style = TvType.small, color = c.tx2)
        }
    }
}

/**
 * The head of a profile on LS-14 (`14` 3.14 «Kopfzeile mit Avatar und Zusammenfassung»): the avatar
 * in the profile's colour, name and «4 Aufnahmen · 3,3 GB · 2 geplant», the chevron of the fold.
 */
@Composable
private fun ProfileFold(profile: LiveProfileRecordings, summary: String, open: Boolean, onClick: () -> Unit, modifier: Modifier) {
    val c = SlouchcatTheme.colors
    val state = stringResource(if (open) R.string.app_state_expanded else R.string.app_state_collapsed)
    val listSeparator = stringResource(R.string.format_listSeparator)
    androidx.tv.material3.Surface(
        onClick = onClick,
        modifier = modifier
            .fillMaxWidth()
            .semantics(mergeDescendants = true) {
                contentDescription = listOf(profile.name, summary).joinToString(listSeparator)
                stateDescription = state
            },
        shape = androidx.tv.material3.ClickableSurfaceDefaults.shape(shape = androidx.compose.foundation.shape.RoundedCornerShape(TvDimens.radiusMenuItem)),
        colors = androidx.tv.material3.ClickableSurfaceDefaults.colors(containerColor = c.s1, contentColor = c.tx, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
        scale = androidx.tv.material3.ClickableSurfaceDefaults.scale(focusedScale = com.slouchcat.app.tv.ui.TvMotion.focusScaleSmall),
    ) {
        Row(Modifier.fillMaxWidth().padding(horizontal = TvDimens.l, vertical = TvDimens.s), horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
            com.slouchcat.core.design.Avatar(profile.name, profile.accent?.value, size = TvDimens.Browse.ProfileAvatar, modifier = Modifier.testTag(RecordingKeys.avatar(profile.profileId)))
            Column(Modifier.weight(1f)) {
                Text(profile.name, style = TvType.largeStrong, maxLines = 1)
                Text(summary, style = TvType.small, maxLines = 1)
            }
            com.slouchcat.app.tv.ui.TvIcon(if (open) SlouchcatIcon.Up else SlouchcatIcon.Down, TvDimens.Button.Icon)
        }
    }
}

/** A recording of a profile: day and length, channel, title with size and retention; «Abspielen» and «Löschen» after it. */
@Composable
private fun ProfileRow(row: LiveRecordingBrief, owner: String, canPlay: Boolean, focus: FocusMemory, events: LiveProfileRecordingsEvents, now: Long) {
    val c = SlouchcatTheme.colors
    val sep = stringResource(R.string.format_separator)
    Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.weight(1f)) {
            TvMenuItem(
                fullTitle(row.title, row.subtitle),
                onClick = { events.onOpen(row) },
                // Another profile's recording: «Behalten, bis gelöscht», never «bis du löschst» (the wrong person).
                subtitle = listOfNotNull(
                    dayText(row.start),
                    row.channelName,
                    recordingLine(row, now).takeIf { row.state == LiveRecordingState.FAILED || row.state.running },
                    row.bytes?.let { sizeText(it) },
                    if (row.retention.mode == com.slouchcat.core.api.generated.models.LiveRecordingRetention.Mode.DAYS) retentionText(row.retention) else stringResource(R.string.live_recordings_retention_unlimitedOther),
                ).joinToString(sep),
                chevron = false,
                modifier = Modifier.focusKey(focus, RecordingKeys.profileRow(row.id)).testTag(RecordingKeys.profileRow(row.id)),
            )
        }
        if (canPlay && row.actions.play) {
            IconAction(SlouchcatIcon.Play.vector, stringResource(R.string.live_recordings_profiles_playLabel, row.title), onClick = { events.onPlay(row) }, modifier = Modifier.focusKey(focus, RecordingKeys.profilePlay(row.id)).testTag(RecordingKeys.profilePlay(row.id)))
        }
        if (row.actions.delete) {
            IconAction(SlouchcatIcon.Trash.vector, stringResource(R.string.live_recordings_profiles_deleteLabel, row.title), onClick = { events.onDelete(row, owner) }, modifier = Modifier.focusKey(focus, RecordingKeys.profileDelete(row.id)).testTag(RecordingKeys.profileDelete(row.id)))
        }
    }
}

private const val NEAR_END = 6
