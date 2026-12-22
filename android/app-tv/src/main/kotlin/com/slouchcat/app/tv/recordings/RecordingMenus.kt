package com.slouchcat.app.tv.recordings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.livetv.LiveLogo
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.TvActions
import com.slouchcat.app.tv.ui.TvBadge
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDetailRows
import com.slouchcat.app.tv.ui.TvDialog
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.recordings.recordingKindRes
import com.slouchcat.core.browse.recordings.recordingPlayTarget
import com.slouchcat.core.browse.recordings.recordingTitle
import com.slouchcat.core.browse.recordings.recordingWaitRes
import com.slouchcat.core.browse.recordings.ruleState
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.strings.R
import java.time.OffsetDateTime

/**
 * What «Aufnehmen» records: a programme of [channelId] ([title], [start], [end]; all `null`
 * without programme data), [running] = it runs now (an instant recording, «Sendung aufnehmen»),
 * else a future one («Aufnahme programmieren»).
 */
internal data class RecordTarget(
    val channelId: Long,
    val channelName: String,
    val logo: Any?,
    val title: String?,
    val start: OffsetDateTime?,
    val end: OffsetDateTime?,
    val running: Boolean,
)

/** The choice of «Aufnehmen». */
internal sealed interface RecordChoice {
    /** «Nur diese Sendung». */
    data object Once : RecordChoice

    /** «Serie aufnehmen» (at a running programme the rule and this episode from now on, E-M11). */
    data object Series : RecordChoice

    /** Without programme data: the length (7.5). */
    data class Length(val minutes: LiveRecordingCreate.Minutes) : RecordChoice
}

/** Test tags of the menus and questions of the recordings. */
internal object RecordingMenuKeys {
    const val RECORD = "record-menu"
    const val ONCE = "record-once"
    const val SERIES = "record-series"
    const val SUBMIT = "record-submit"
    const val QUOTA = "record-quota"
    const val CONFIRM = "recording-confirm"
    const val KEEP = "recording-keep"
    const val REMOVE = "recording-remove"
    const val STOP = "recording-stop"
    const val DELETE = "recording-delete"
    const val DELETE_RULE = "recording-delete-rule"
    const val CLOSE = "recording-close"
    const val OPEN = "recording-open"
    const val PLAY = "recording-play"
    const val SERIES_OPEN = "recording-series-open"
    const val MATCH = "recording-menu-match"

    fun length(minutes: Int) = "record-length-$minutes"
}

/** The lengths of an instant recording without programme data (7.5). */
internal val RECORD_LENGTHS = listOf(LiveRecordingCreate.Minutes._30, LiveRecordingCreate.Minutes._60, LiveRecordingCreate.Minutes._90, LiveRecordingCreate.Minutes._120, LiveRecordingCreate.Minutes._180)

/**
 * «Aufnehmen» as the side menu of the TV (concept 32, 14.5 and 14.9; the menu «Wünschen» as
 * model): «Sendung aufnehmen» for the running programme («Ab sofort bis 5 Min. nach
 * Sendungsende»), «Aufnahme programmieren» for a future one (day and time). The logo, the title and
 * the channel stay on top, no poster (10.4). The choice «Nur diese Sendung» or «Serie aufnehmen»;
 * without programme data always an instant recording with a length of 30 to 180 minutes and the
 * line «Keine Programmdaten». At the quota a warning on top; the button stays (E-M5: the server
 * decides, an instant recording it refuses shows as a message). The main button has the focus
 * first, the length chosen when there is one to choose; at the quota of an instant recording
 * «Nur diese Sendung», so OK does not ask for what the server refuses (H-6 of the design review of 7c).
 */
@Composable
internal fun RecordMenu(target: RecordTarget, quotaReached: Boolean, busy: Boolean, onRecord: (RecordChoice) -> Unit, onDismiss: () -> Unit) {
    val c = SlouchcatTheme.colors
    val guided = target.title != null
    // Only a programme of the future is planned; without programme data it records from now.
    val plan = guided && !target.running
    val title = stringResource(if (plan) R.string.liveTv_recordings_dialog_planTitle else R.string.liveTv_recordings_dialog_title)
    var choice by rememberSaveable(target) { mutableStateOf(if (guided) ONCE else RECORD_LENGTHS[1].value.toString()) }
    val submit = remember { FocusRequester() }
    val length = remember { FocusRequester() }
    val once = remember { FocusRequester() }
    val start = when {
        !guided -> length
        quotaReached && !plan -> once
        else -> submit
    }
    TvSideMenu(title, onDismiss = onDismiss, initialFocus = start) {
        Column(Modifier.testTag(RecordingMenuKeys.RECORD), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                LiveLogo(target.logo, TvDimens.Menu.IconBox, maxWidth = TvDimens.Menu.IconBox * 2)
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                    Text(target.title ?: target.channelName, style = TvType.largeStrong, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    if (guided) Text(target.channelName, style = TvType.small, color = c.tx2)
                    val start = target.start
                    val end = target.end
                    val time = when {
                        !guided -> stringResource(R.string.liveTv_recordings_dialog_noGuide)
                        !plan -> stringResource(R.string.liveTv_recordings_dialog_untilEnd)
                        start != null && end != null -> dayText(start) + stringResource(R.string.format_separator) + timeRange(start, end)
                        else -> null
                    }
                    time?.let { Text(it, style = TvType.small, color = c.tx2) }
                }
            }
            if (quotaReached) {
                TvNote(
                    stringResource(R.string.liveTv_recordings_dialog_quotaReachedTitle) + stringResource(R.string.format_separator) +
                        stringResource(if (plan) R.string.liveTv_recordings_dialog_quotaReachedPlan else R.string.liveTv_recordings_dialog_quotaReached),
                    Modifier.testTag(RecordingMenuKeys.QUOTA),
                    tone = NoteTone.Warn,
                    small = true,
                )
            }
            Text(
                stringResource(if (guided) R.string.liveTv_recordings_dialog_what else R.string.liveTv_recordings_dialog_duration),
                style = TvType.label,
                color = c.tx2,
                modifier = Modifier.semantics { heading() },
            )
            Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
                if (guided) {
                    TvMenuItem(
                        stringResource(R.string.liveTv_recordings_dialog_once),
                        onClick = { choice = ONCE },
                        subtitle = stringResource(if (plan) R.string.liveTv_recordings_dialog_onceHelpPlan else R.string.liveTv_recordings_dialog_onceHelp),
                        selected = choice == ONCE,
                        modifier = Modifier.testTag(RecordingMenuKeys.ONCE).focusRequester(once),
                    )
                    TvMenuItem(
                        stringResource(R.string.liveTv_recordings_dialog_series),
                        onClick = { choice = SERIES },
                        subtitle = stringResource(if (plan) R.string.liveTv_recordings_dialog_seriesHelpPlan else R.string.liveTv_recordings_dialog_seriesHelp, target.channelName),
                        // E-M11 «Die Wahlkarte sagt beides»: both sentences whole (W-6 of the design review of 7c).
                        subtitleLines = Int.MAX_VALUE,
                        selected = choice == SERIES,
                        modifier = Modifier.testTag(RecordingMenuKeys.SERIES),
                    )
                } else {
                    RECORD_LENGTHS.forEach { option ->
                        val key = option.value.toString()
                        TvMenuItem(
                            pluralCount(R.plurals.liveTv_recordings_dialog_minutes, option.value),
                            onClick = { choice = key },
                            selected = choice == key,
                            modifier = Modifier.testTag(RecordingMenuKeys.length(option.value)).then(if (option == RECORD_LENGTHS[1]) Modifier.focusRequester(length) else Modifier),
                        )
                    }
                }
            }
            if (!guided) Text(stringResource(R.string.liveTv_recordings_dialog_durationHelp), style = TvType.small, color = c.tx2)
            Text(stringResource(R.string.liveTv_recordings_dialog_quality), style = TvType.small, color = c.tx3)
            TvActions {
                TvButton(
                    stringResource(if (busy) R.string.liveTv_recordings_dialog_submitting else if (plan) R.string.liveTv_recordings_dialog_plan else R.string.liveTv_recordings_dialog_submit),
                    onClick = {
                        if (busy) return@TvButton
                        onRecord(
                            when (choice) {
                                ONCE -> RecordChoice.Once
                                SERIES -> RecordChoice.Series
                                else -> RecordChoice.Length(RECORD_LENGTHS.first { it.value.toString() == choice })
                            },
                        )
                    },
                    icon = SlouchcatIcon.Record.vector,
                    kind = TvButtonKind.Primary,
                    modifier = Modifier.testTag(RecordingMenuKeys.SUBMIT).focusRequester(submit),
                )
            }
        }
    }
}

/**
 * A question before what cannot be undone (14.6, the question «Wunsch zurückziehen?» as model):
 * [body] in a sentence, the action [confirm] and «Abbrechen», which has the focus first.
 */
@Composable
internal fun RecordingQuestion(title: String, body: String, confirm: String, onConfirm: () -> Unit, onDismiss: () -> Unit) {
    val keep = remember { FocusRequester() }
    TvDialog(title, onDismiss = onDismiss, initialFocus = keep) {
        Text(body, style = TvType.large, color = SlouchcatTheme.colors.tx2)
        TvActions {
            TvButton(
                confirm,
                onClick = {
                    onDismiss()
                    onConfirm()
                },
                icon = SlouchcatIcon.Close.vector,
                modifier = Modifier.testTag(RecordingMenuKeys.CONFIRM),
            )
            TvButton(stringResource(R.string.common_cancel), onClick = onDismiss, kind = TvButtonKind.Primary, modifier = Modifier.focusRequester(keep).testTag(RecordingMenuKeys.KEEP))
        }
    }
}

/** «Aufnahme beenden?» for a running recording, «Aufnahme absagen?» for a waiting one (web `RecordButton`). */
@Composable
internal fun StopQuestion(running: Boolean, title: String, onConfirm: () -> Unit, onDismiss: () -> Unit) = if (running) {
    RecordingQuestion(
        stringResource(R.string.liveTv_recordings_stop_title),
        stringResource(R.string.liveTv_recordings_stop_body, title),
        stringResource(R.string.liveTv_recordings_stop_confirm),
        onConfirm,
        onDismiss,
    )
} else {
    RecordingQuestion(
        stringResource(R.string.liveTv_recordings_stop_cancelTitle),
        stringResource(R.string.liveTv_recordings_stop_cancelBody, title),
        stringResource(R.string.liveTv_recordings_stop_cancelConfirm),
        onConfirm,
        onDismiss,
    )
}

/** The rows of facts of a menu: label and value. */
@Composable
private fun Facts(rows: List<Pair<String, String>>) {
    TvDetailRows(
        rows.map { (key, value) -> key to @Composable { Text(value, style = TvType.body, color = SlouchcatTheme.colors.tx, maxLines = 2, overflow = TextOverflow.Ellipsis) } },
        keyWidth = TvDimens.Menu.IconBox * 3,
    )
}

/** «Schliessen» of a menu with nothing else to do (the focus needs a place). */
@Composable
private fun CloseItem(onDismiss: () -> Unit, modifier: Modifier) =
    TvMenuItem(stringResource(R.string.common_close), onClick = onDismiss, icon = SlouchcatIcon.Close.vector, chevron = false, modifier = modifier.testTag(RecordingMenuKeys.CLOSE))

/** «Aufnahme öffnen» (or [title]) of a menu: the page of the recording, first and with the focus; danger actions follow it (14.6). */
@Composable
private fun OpenItem(onOpen: () -> Unit, first: FocusRequester?, title: Int = R.string.liveTv_recordings_choice_open, tag: String = RecordingMenuKeys.OPEN) =
    TvMenuItem(
        stringResource(title),
        onClick = onOpen,
        icon = SlouchcatIcon.Info.vector,
        subtitle = stringResource(R.string.liveTv_recordings_choice_openHelp).takeIf { title == R.string.liveTv_recordings_choice_open },
        modifier = (first?.let { Modifier.focusRequester(it) } ?: Modifier).testTag(tag),
    )

/** «Abspielen», «Weiterschauen» or «Von Beginn ansehen» of a recording that plays (step C6), first in its menu. */
@Composable
private fun PlayItem(recording: LiveRecording, onPlay: (fromStart: Boolean) -> Unit, first: FocusRequester) {
    val target = recordingPlayTarget(recording) ?: return
    TvMenuItem(
        stringResource(target.label),
        onClick = { onPlay(target.fromStart) },
        icon = SlouchcatIcon.Play.vector,
        chevron = false,
        modifier = Modifier.focusRequester(first).testTag(RecordingMenuKeys.PLAY),
    )
}

/** The requester of a danger item or «Schliessen»: the first item only without «Aufnahme öffnen». */
private fun Modifier.firstUnless(first: FocusRequester, open: Boolean): Modifier = if (open) this else focusRequester(first)

/**
 * «Geplante Aufnahme» or «Wartende Aufnahme» (14.4, 14.9): title, channel, day, time, kind and
 * «Erstellt von», the reason of a waiting one, the note of a series; with `canEdit` «Planung
 * entfernen» without another question (in the danger colour), else the sentence of 9.2.
 */
@Composable
internal fun PlannedMenu(recording: LiveRecording, onRemove: () -> Unit, onDismiss: () -> Unit, onOpen: (() -> Unit)? = null) {
    val waiting = recording.state == LiveRecordingState.LiveRecordingStateWaiting
    val first = remember { FocusRequester() }
    TvSideMenu(stringResource(if (waiting) R.string.liveTv_recordings_planned_titleWaiting else R.string.liveTv_recordings_planned_title), onDismiss = onDismiss, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            Text(recordingTitle(recording), style = TvType.largeStrong, maxLines = 2, overflow = TextOverflow.Ellipsis)
            stateBadge(recording.state)?.let { TvBadge(it.text, tone = it.tone, icon = it.icon) }
            Facts(
                listOfNotNull(
                    stringResource(R.string.liveTv_recordings_planned_channel) to recording.channelName,
                    stringResource(R.string.liveTv_recordings_planned_day) to dayText(recording.start),
                    stringResource(R.string.liveTv_recordings_planned_time) to timeRange(recording.start, recording.end),
                    recordingKindRes(recording.kind)?.let { stringResource(R.string.liveTv_recordings_planned_kind) to stringResource(it) },
                    recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_planned_createdBy) to it },
                ),
            )
            if (waiting) recordingWaitRes(recording.waitReason)?.let { TvNote(stringResource(it), tone = NoteTone.Warn, small = true) }
            onOpen?.let { OpenItem(it, first) }
            val series = recording.kind == LiveRecordingKind.LiveRecordingKindSeries
            when {
                recording.notRunHere -> TvNote(stringResource(R.string.liveTv_recordings_sandbox_recording), small = true)
                recording.canEdit -> {
                    if (series) Text(stringResource(R.string.liveTv_recordings_planned_seriesNote), style = TvType.small, color = SlouchcatTheme.colors.tx2)
                    TvMenuItem(
                        stringResource(R.string.liveTv_recordings_planned_remove),
                        onClick = {
                            onDismiss()
                            onRemove()
                        },
                        icon = SlouchcatIcon.Trash.vector,
                        subtitle = stringResource(if (series) R.string.liveTv_recordings_choice_cancelRuleHelp else R.string.liveTv_recordings_choice_cancelHelp),
                        chevron = false,
                        danger = true,
                        modifier = Modifier.firstUnless(first, onOpen != null).testTag(RecordingMenuKeys.REMOVE),
                    )
                }
                else -> TvNote(stringResource(R.string.liveTv_recordings_planned_notYours), small = true)
            }
            if (!recording.canEdit || recording.notRunHere) CloseItem(onDismiss, Modifier.firstUnless(first, onOpen != null))
        }
    }
}

/**
 * A running recording (14.2): title, channel, «n von m Min. · bis hh:mm», «Erstellt von»; with
 * `canEdit` «Aufnahme beenden» (in the danger colour, after the question of [onStop]), else the
 * sentence of 9.2. «Von Beginn ansehen» first plays it (step C6).
 */
@Composable
internal fun RunningMenu(recording: LiveRecording, now: OffsetDateTime, onStop: () -> Unit, onDismiss: () -> Unit, onOpen: (() -> Unit)? = null, onPlay: ((Boolean) -> Unit)? = null) {
    val plays = onPlay != null && recordingPlayTarget(recording) != null
    val first = remember { FocusRequester() }
    val title = recordingTitle(recording)
    TvSideMenu(title, onDismiss = onDismiss, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            stateBadge(recording.state)?.let { TvBadge(it.text, tone = it.tone, icon = it.icon) }
            Facts(
                listOfNotNull(
                    stringResource(R.string.liveTv_recordings_planned_channel) to recording.channelName,
                    stringResource(R.string.liveTv_recordings_planned_time) to runningText(recording, now),
                    recording.createdByProfile?.let { stringResource(R.string.liveTv_recordings_planned_createdBy) to it },
                ),
            )
            onPlay?.takeIf { plays }?.let { PlayItem(recording, it, first) }
            onOpen?.let { OpenItem(it, first.takeUnless { plays }) }
            when {
                recording.notRunHere -> TvNote(stringResource(R.string.liveTv_recordings_sandbox_recording), small = true)
                recording.canEdit -> TvMenuItem(
                    stringResource(R.string.liveTv_recordings_choice_stop),
                    onClick = {
                        onDismiss()
                        onStop()
                    },
                    icon = SlouchcatIcon.Close.vector,
                    subtitle = stringResource(R.string.liveTv_recordings_choice_stopHelp),
                    chevron = false,
                    danger = true,
                    modifier = Modifier.firstUnless(first, onOpen != null || plays).testTag(RecordingMenuKeys.STOP),
                )
                else -> TvNote(stringResource(R.string.liveTv_recordings_detail_notYours), small = true)
            }
            if (!recording.canEdit || recording.notRunHere) CloseItem(onDismiss, Modifier.firstUnless(first, onOpen != null || plays))
        }
    }
}

/** «12 von 60 Min. · bis 21:45»: how much a running recording has, counted from its real start (`startedAt`, else the window). */
@Composable
internal fun runningText(recording: LiveRecording, now: OffsetDateTime): String {
    val from = recording.startedAt ?: recording.windowStart
    val total = recordingMinutes(recording.start, recording.end)
    val done = recordingMinutes(from, if (now.isBefore(recording.end)) now else recording.end).coerceAtMost(total)
    return stringResource(R.string.liveTv_recordings_minutesOf, done.toString(), total.toString(), clockTime(recording.end))
}

/**
 * A series rule (14.4): the channel, what it records, the next episode and how many are there, its
 * state with word and hint, «Erstellt von»; with `canEdit` «Serienregel löschen» (in the danger
 * colour, after the question of [onDelete]). «Alle Folgen der Serie» ([onSeries]) opens the page of its series.
 */
@Composable
internal fun RuleMenu(rule: LiveRecordingRule, onDelete: () -> Unit, onDismiss: () -> Unit, onSeries: (() -> Unit)? = null) {
    val first = remember { FocusRequester() }
    val state = ruleState(rule)
    TvSideMenu(rule.title, onDismiss = onDismiss, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            ruleBadge(state, stringResource(state.word)).let { TvBadge(it.text, tone = it.tone, icon = it.icon) }
            Text(stringResource(R.string.liveTv_recordings_choice_ruleHelp, rule.channelName), style = TvType.body, color = SlouchcatTheme.colors.tx2)
            Facts(
                listOfNotNull(
                    stringResource(R.string.liveTv_recordings_planned_channel) to rule.channelName,
                    stringResource(R.string.liveTv_recordings_planned_time) to (rule.next?.let { stringResource(R.string.liveTv_recordings_rule_next, dayTime(it.start)) } ?: stringResource(R.string.liveTv_recordings_rule_noNext)),
                    rule.createdByProfile?.let { stringResource(R.string.liveTv_recordings_planned_createdBy) to it },
                ),
            )
            Text(pluralCount(R.plurals.liveTv_recordings_rule_recorded, rule.recordings), style = TvType.small, color = SlouchcatTheme.colors.tx2)
            TvNote(stringResource(state.hint), tone = if (state.ok) NoteTone.Plain else NoteTone.Warn, small = true)
            onSeries?.let { OpenItem(it, first, R.string.liveTv_recordings_detail_allEpisodes, RecordingMenuKeys.SERIES_OPEN) }
            val deletable = rule.canEdit && !rule.notRunHere
            if (deletable) {
                TvMenuItem(
                    stringResource(R.string.liveTv_recordings_ruleDelete_button),
                    onClick = {
                        onDismiss()
                        onDelete()
                    },
                    icon = SlouchcatIcon.Trash.vector,
                    chevron = false,
                    danger = true,
                    modifier = Modifier.firstUnless(first, onSeries != null).testTag(RecordingMenuKeys.DELETE_RULE),
                )
            } else {
                if (rule.notRunHere) TvNote(stringResource(R.string.liveTv_recordings_sandbox_rule), small = true)
                CloseItem(onDismiss, Modifier.firstUnless(first, onSeries != null))
            }
        }
    }
}

/**
 * The menu of a finished recording (the menu key, OK held; E-M21): state, channel, day, time
 * and the reason; «Aufnahme öffnen» ([onOpen]), with `canEdit` «Zuordnung korrigieren» ([onMatch],
 * as in the menu of an episode; N-6 of the code review of 7c) and «Löschen» (in the danger colour,
 * after the question of [onDelete]).
 */
@Composable
internal fun FinishedMenu(
    recording: LiveRecording,
    onDelete: () -> Unit,
    onDismiss: () -> Unit,
    onOpen: (() -> Unit)? = null,
    onPlay: ((Boolean) -> Unit)? = null,
    onMatch: (() -> Unit)? = null,
) {
    val plays = onPlay != null && recordingPlayTarget(recording) != null
    val first = remember { FocusRequester() }
    TvSideMenu(recordingTitle(recording), onDismiss = onDismiss, initialFocus = first) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
            stateBadge(recording.state)?.let { TvBadge(it.text, tone = it.tone, icon = it.icon) }
            Facts(
                listOfNotNull(
                    stringResource(R.string.liveTv_recordings_planned_channel) to recording.channelName,
                    stringResource(R.string.liveTv_recordings_planned_day) to dayText(recording.start),
                    stringResource(R.string.liveTv_recordings_planned_time) to timeRange(recording.start, recording.end),
                    stringResource(R.string.liveTv_recordings_detail_size) to sizeText(recording.sizeBytes),
                ),
            )
            recordingNote(recording)?.let { TvNote(it, tone = if (recording.state == LiveRecordingState.LiveRecordingStateFailed) NoteTone.Bad else NoteTone.Warn, small = true) }
            onPlay?.takeIf { plays }?.let { PlayItem(recording, it, first) }
            onOpen?.let { OpenItem(it, first.takeUnless { plays }) }
            if (recording.canEdit && !recording.notRunHere) {
                onMatch?.let { match ->
                    TvMenuItem(
                        stringResource(R.string.liveTv_recordings_match_button),
                        onClick = match,
                        icon = SlouchcatIcon.Search.vector,
                        chevron = false,
                        modifier = Modifier.firstUnless(first, onOpen != null || plays).testTag(RecordingMenuKeys.MATCH),
                    )
                }
            }
            when {
                recording.notRunHere -> TvNote(stringResource(R.string.liveTv_recordings_sandbox_recording), small = true)
                recording.canEdit -> TvMenuItem(
                    stringResource(R.string.liveTv_recordings_delete_button),
                    onClick = {
                        onDismiss()
                        onDelete()
                    },
                    icon = SlouchcatIcon.Trash.vector,
                    chevron = false,
                    danger = true,
                    modifier = Modifier.firstUnless(first, onOpen != null || plays || onMatch != null).testTag(RecordingMenuKeys.DELETE),
                )
                else -> TvNote(stringResource(R.string.liveTv_recordings_detail_notYours), small = true)
            }
            if (!recording.canEdit || recording.notRunHere) CloseItem(onDismiss, Modifier.firstUnless(first, onOpen != null || plays))
        }
    }
}

/** «Aufnahme löschen?»: for the whole account, what is freed. */
@Composable
internal fun DeleteQuestion(recording: LiveRecording, onConfirm: () -> Unit, onDismiss: () -> Unit) = RecordingQuestion(
    stringResource(R.string.liveTv_recordings_delete_title),
    // An episode: «Die übrigen Folgen der Serie bleiben.» (E-M6, H-5 of the review of C4 to C6).
    deleteBody(recording),
    stringResource(R.string.liveTv_recordings_delete_confirm),
    onConfirm,
    onDismiss,
)

/** «Serienregel löschen?». */
@Composable
internal fun DeleteRuleQuestion(rule: LiveRecordingRule, onConfirm: () -> Unit, onDismiss: () -> Unit) = RecordingQuestion(
    stringResource(R.string.liveTv_recordings_ruleDelete_title),
    stringResource(R.string.liveTv_recordings_ruleDelete_body, rule.title),
    stringResource(R.string.liveTv_recordings_ruleDelete_confirm),
    onConfirm,
    onDismiss,
)

private const val ONCE = "once"
private const val SERIES = "series"
