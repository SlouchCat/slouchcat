package com.slouchcat.app.tv.live

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.pluralCount
import com.slouchcat.app.tv.search.TYPING_START
import com.slouchcat.app.tv.search.TvTyping
import com.slouchcat.app.tv.search.hardwareTyping
import com.slouchcat.app.tv.search.rememberTypingMode
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.TvActions
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDialog
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.rememberFocusMemory
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.browse.live.LIVE_POST_MINUTES
import com.slouchcat.core.browse.live.LIVE_PRE_MINUTES
import com.slouchcat.core.browse.live.LIVE_RETENTION_CHOICES
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveInstantUi
import com.slouchcat.core.browse.live.LiveInstantUntil
import com.slouchcat.core.browse.live.LiveManualTimes
import com.slouchcat.core.browse.live.LivePlanTarget
import com.slouchcat.core.browse.live.LivePlanUi
import com.slouchcat.core.browse.live.LiveRecordingFailure
import com.slouchcat.core.browse.live.LiveRepeat
import com.slouchcat.core.browse.live.LiveSeriesLink
import com.slouchcat.core.browse.live.liveRecordingFailureRes
import com.slouchcat.core.browse.live.usedBytes
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.ZoneId
import java.time.temporal.ChronoUnit

/*
 * The dialogs of the recordings on the TV (concept 28 stage 5, `14` 5.1, 5.3, 5.4, 5.6, 5.11;
 * mockup `tv/js/pages-3.js` LD-01, LD-03, LD-04, LD-06, LD-11): `TvDialog`s whose fields are rows
 * with their value, ←/→ (or OK) step through the values, as LD-05 does. The focus starts on the
 * first field, in LD-06 on the harmless button; Back closes, and the page gives the focus back to
 * what opened the dialog (`14` 5). What the server says (times, size, warnings) shows below; nothing
 * is decided here (rule 12).
 */

/** Test tags of the dialogs. */
object RecordingDialogKeys {
    const val CHANNEL = "dlg-channel"
    const val DAY = "dlg-day"
    const val BEGIN = "dlg-begin"
    const val END = "dlg-end"
    const val NAME = "dlg-name"
    const val PRE = "dlg-pre"
    const val POST = "dlg-post"
    const val RETENTION = "dlg-retention"
    const val UNTIL = "dlg-until"
    const val CANCEL = "dlg-cancel"
    const val SAVE = "dlg-save"
    const val ABORT = "dlg-abort"
    const val MINE = "dlg-mine"
    const val CONFIRM = "dlg-confirm"
    const val STOP_ONLY = "dlg-stop-only"
    const val STOP_DELETE = "dlg-stop-delete"
    const val NAME_APPLY = "dlg-name-apply"
    fun option(index: Int) = "dlg-option-$index"
    fun channel(id: Long) = "dlg-channel-$id"
}

/**
 * A field of a dialog (`tvdCyc`): its label on the left, the value between two chevrons on the
 * right, dimmed at the ends; ← and → step, OK steps forward. A screen reader hears «Label: Wert».
 */
@Composable
fun <T> ChoiceField(
    label: String,
    options: List<T>,
    value: T,
    text: @Composable (T) -> String,
    onChange: (T) -> Unit,
    modifier: Modifier = Modifier,
    hint: String? = null,
    /** Less height (LD-03 has many fields). */
    compact: Boolean = false,
) {
    val c = SlouchcatTheme.colors
    val index = options.indexOf(value).coerceAtLeast(0)
    fun step(by: Int) {
        val next = (index + by).coerceIn(0, options.lastIndex)
        if (next != index) onChange(options[next])
    }
    val shown = text(options.getOrElse(index) { value })
    Column(Modifier.fillMaxWidth()) {
        Surface(
            // OK steps forward like →, and stops at the last value (as LD-05): it never jumps back to the first.
            onClick = { step(1) },
            modifier = modifier
                .fillMaxWidth()
                .onPreviewKeyEvent { event ->
                    if (event.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    when (event.key) {
                        Key.DirectionLeft -> { step(-1); true }
                        Key.DirectionRight -> { step(1); true }
                        else -> false
                    }
                }
                .semantics(mergeDescendants = true) { contentDescription = listOfNotNull("$label: $shown", hint).joinToString(", ") },
            shape = ClickableSurfaceDefaults.shape(shape = RoundedCornerShape(TvDimens.radiusMenuItem)),
            colors = ClickableSurfaceDefaults.colors(containerColor = c.s2, contentColor = c.tx, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
            scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScaleSmall),
        ) {
            Row(Modifier.padding(horizontal = TvDimens.l, vertical = if (compact) TvDimens.s else TvDimens.m), horizontalArrangement = Arrangement.spacedBy(TvDimens.m), verticalAlignment = Alignment.CenterVertically) {
                // The label keeps its words; a long value wraps to a second line between its chevrons.
                Text(label, style = TvType.body, maxLines = 1, modifier = Modifier.widthIn(min = LABEL_MIN).testTag(FIELD_LABEL))
                Row(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(TvDimens.m, Alignment.End), verticalAlignment = Alignment.CenterVertically) {
                    TvIcon(SlouchcatIcon.Right, TvDimens.Button.Icon, modifier = Modifier.rotate(HALF_TURN).alpha(if (index == 0) TvMotion.disabled else 1f))
                    Text(shown, style = TvType.largeStrong, maxLines = 2, overflow = TextOverflow.Ellipsis, textAlign = androidx.compose.ui.text.style.TextAlign.End, modifier = Modifier.weight(1f, fill = false).testTag(FIELD_VALUE))
                    TvIcon(SlouchcatIcon.Right, TvDimens.Button.Icon, modifier = Modifier.alpha(if (index == options.lastIndex) TvMotion.disabled else 1f).testTag(FIELD_NEXT))
                }
            }
        }
        if (hint != null) Text(hint, style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.xs))
    }
}

/** A field that opens a choice of its own (`tvdPickCh`, the name): the value and a chevron. */
@Composable
fun OpenField(label: String, value: String, onClick: () -> Unit, modifier: Modifier = Modifier, compact: Boolean = false) {
    val c = SlouchcatTheme.colors
    Surface(
        onClick = onClick,
        modifier = modifier.fillMaxWidth().semantics(mergeDescendants = true) { contentDescription = "$label: $value" },
        shape = ClickableSurfaceDefaults.shape(shape = RoundedCornerShape(TvDimens.radiusMenuItem)),
        colors = ClickableSurfaceDefaults.colors(containerColor = c.s2, contentColor = c.tx, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
        scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScaleSmall),
    ) {
        Row(Modifier.padding(horizontal = TvDimens.l, vertical = if (compact) TvDimens.s else TvDimens.m), horizontalArrangement = Arrangement.spacedBy(TvDimens.m), verticalAlignment = Alignment.CenterVertically) {
            Text(label, style = TvType.body, maxLines = 1, modifier = Modifier.widthIn(min = LABEL_MIN))
            Text(value, style = TvType.largeStrong, maxLines = 1, overflow = TextOverflow.Ellipsis, textAlign = androidx.compose.ui.text.style.TextAlign.End, modifier = Modifier.weight(1f))
            TvIcon(SlouchcatIcon.Right, TvDimens.Button.Icon)
        }
    }
}

/** The sentence of a refusal in a dialog; the general one where the core has none. */
@Composable
fun failureText(failure: LiveRecordingFailure): String =
    stringResource(liveRecordingFailureRes(failure) ?: if (failure == LiveRecordingFailure.Offline) R.string.app_state_offline else R.string.live_errors_failed)

/** What LD-01 and LD-03 can be asked to do (the core's [com.slouchcat.core.browse.live.LiveRecordingPlanner]). */
interface PlanDialogEvents {
    fun onPre(minutes: Int?)
    fun onPost(minutes: Int?)
    fun onRetention(choice: LiveRetentionSuggestion)
    fun onManual(channelId: Long?, start: Long?, end: Long?, name: String?)
    fun onSave()
    fun onClose()

    /** «Aufnahme abbrechen» of an appointment being changed: LD-06. */
    fun onAbort() = Unit

    /** Stage 6: «Wiederholen» other than «einmal» of a new manual recording: LD-03 «wiederkehrend». */
    fun onRepeat(repeat: LiveRepeat) = Unit

    /** Stage 6: the link of LD-01 to LD-02 («Stattdessen die Serie aufnehmen», Z-27). */
    fun onSeries() = Unit
}

/**
 * LD-01 «Aufnahme planen» and LD-03 «Manuelle Aufnahme» (`14` 5.1, 5.3; stage 5 only «einmal»),
 * also to change an appointment («Aufnahme ändern», with «Aufnahme abbrechen»). LD-01: Vorlauf
 * (not when it runs already), Nachlauf, Aufbewahren; a running programme says «Die Sendung läuft
 * seit 20:15. Die Aufnahme beginnt jetzt.» and the button «Ab jetzt aufnehmen». LD-03: Sender (a
 * side menu of [channels]), Datum (today and six days), Beginn and Ende in steps of 15 minutes
 * (an end before the beginning is the next day), Name (the keyboard), padding 0. Below: «Aufnahme
 * von … bis … · etwa 6,4 GB» from the server's preview, its warnings (LD-07), a refusal.
 */
@Composable
fun PlanDialog(
    ui: LivePlanUi,
    channels: List<LiveChannel>,
    events: PlanDialogEvents,
    zone: ZoneId = ZoneId.systemDefault(),
    now: Long = rememberNow(),
    /** Stage 6: a new manual recording offers «Wiederholen» (LD-03 «wiederkehrend»). */
    repeat: Boolean = false,
    /** Stage 6: the link of LD-01 to LD-02 (Z-27); `null` without it. */
    seriesLink: LiveSeriesLink? = null,
) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    var menu by rememberSaveable { mutableStateOf<String?>(null) }
    val target = ui.target
    val change = target as? LivePlanTarget.Change
    val manual = target is LivePlanTarget.Manual || change?.recording?.kind == LiveRecordingKind.MANUAL
    val planning = target is LivePlanTarget.Programme
    val editable = ui.editable
    val title = stringResource(
        when {
            change != null && manual -> R.string.live_recordings_manual_changeTitle
            change != null -> R.string.live_recordings_plan_changeTitle
            manual -> R.string.live_recordings_manual_title
            else -> R.string.live_recordings_plan_title
        },
    )
    val sep = stringResource(R.string.format_separator)
    val channel = channels.firstOrNull { it.id == ui.channelId }
    // Today and the suggested beginning come from [now], never from the clock of the device: late in
    // the evening the beginning is on the next day (23:40 suggests 00:15 tomorrow, not today).
    val today = Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
    val suggested = defaultStart(now, zone)
    val day = ui.start?.let { Instant.ofEpochMilli(it).atZone(zone).toLocalDate() } ?: suggested.toLocalDate()
    val begin = ui.start?.let { Instant.ofEpochMilli(it).atZone(zone).toLocalTime() }
    val end = ui.end?.let { Instant.ofEpochMilli(it).atZone(zone).toLocalTime() }
    val startMs = ui.start
    val defaultName = if (channel != null && startMs != null) stringResource(R.string.live_recordings_manual_defaultName, channel.name, dayText(startMs, today), clockText(startMs)) else null
    fun times(newDay: LocalDate = day, newBegin: LocalTime? = begin, newEnd: LocalTime? = end) {
        val b = newBegin ?: suggested.toLocalTime()
        val e = newEnd ?: b.plusHours(1)
        val t = LiveManualTimes.of(newDay, b, e, zone)
        events.onManual(ui.channelId, t.start, t.end, ui.name)
    }
    val wideDialog = manual && editable
    if (menu == null) TvDialog(title, onDismiss = events::onClose, initialFocus = first, modifier = if (wideDialog) Modifier.width(TvDimens.Dialog.Width * WIDE) else Modifier) {
        when (target) {
            is LivePlanTarget.Programme -> Text(listOf(fullTitle(target.programme.title, target.programme.subtitle), target.channelName, programmeWhen(target.programme)).joinToString(sep), style = TvType.body, color = c.tx2)
            is LivePlanTarget.Change -> Text(listOf(fullTitle(target.recording.title, target.recording.subtitle), target.recording.channelName, whenText(target.recording.start)).joinToString(sep), style = TvType.body, color = c.tx2)
            is LivePlanTarget.Manual -> Text(stringResource(R.string.live_recordings_manual_intro), style = TvType.body, color = c.tx2)
        }
        if (ui.startsNow) {
            val start = (target as LivePlanTarget.Programme).programme.start
            TvNote(stringResource(R.string.live_recordings_plan_running, clockText(start)), small = true, icon = SlouchcatIcon.Info.vector, modifier = Modifier.padding(top = TvDimens.m))
        }
        if (change != null && !editable) TvNote(stringResource(R.string.live_recordings_plan_begun), small = true, icon = SlouchcatIcon.Info.vector, modifier = Modifier.padding(top = TvDimens.m))
        val wide = manual && editable
        // The first field has the start focus; known before the fields are drawn.
        val firstTag = when {
            wide -> RecordingDialogKeys.CHANNEL
            editable && !ui.startsNow -> RecordingDialogKeys.PRE
            editable -> RecordingDialogKeys.POST
            else -> RecordingDialogKeys.RETENTION
        }
        fun Modifier.firstField(tag: String): Modifier = if (tag == firstTag) focusRequester(first) else this
        // LD-03 has eight fields: two columns (channel and times on the left, padding and retention on
        // the right), so the summary and the buttons show without scrolling on a TV of 960 dp.
        val manualFields: @Composable () -> Unit = {
                OpenField(
                    stringResource(R.string.live_recordings_manual_channel),
                    channel?.let { channelTitle(it) } ?: change?.recording?.channelName ?: stringResource(R.string.live_recordings_manual_chooseChannel),
                    onClick = { menu = MENU_CHANNEL },
                    compact = true,
                    modifier = Modifier.firstField(RecordingDialogKeys.CHANNEL).testTag(RecordingDialogKeys.CHANNEL),
                )
                if (repeat && target is LivePlanTarget.Manual) RepeatField(LiveRepeat.Once, canOnce = true, onChange = { if (it != LiveRepeat.Once) events.onRepeat(it) }, modifier = Modifier, compact = true)
                ChoiceField(
                    stringResource(R.string.live_recordings_manual_date),
                    (0L until DAYS).map { today.plusDays(it) }.let { if (day in it) it else listOf(day) + it },
                    day,
                    text = { d -> dayText(d.atStartOfDay(zone).toInstant().toEpochMilli(), today) },
                    onChange = { times(newDay = it) },
                    compact = true,
                    modifier = Modifier.testTag(RecordingDialogKeys.DAY),
                )
                val quarters = remember { (0 until QUARTERS).map { LocalTime.of(it / 4, (it % 4) * 15) } }
                val b = begin ?: suggested.toLocalTime()
                ChoiceField(
                    stringResource(R.string.live_recordings_manual_begin),
                    if (b in quarters) quarters else (quarters + b).sorted(),
                    b,
                    text = { clockText(it.atDate(day).atZone(zone).toInstant().toEpochMilli()) },
                    onChange = { times(newBegin = it) },
                    compact = true,
                    modifier = Modifier.testTag(RecordingDialogKeys.BEGIN),
                )
                val e = end ?: b.plusHours(1)
                ChoiceField(
                    stringResource(R.string.live_recordings_manual_end),
                    if (e in quarters) quarters else (quarters + e).sorted(),
                    e,
                    text = { clockText(it.atDate(day).atZone(zone).toInstant().toEpochMilli()) },
                    onChange = { times(newEnd = it) },
                    compact = true,
                    modifier = Modifier.testTag(RecordingDialogKeys.END),
                    hint = stringResource(R.string.live_recordings_manual_nextDay).takeIf { !e.isAfter(b) },
                )
                OpenField(
                    stringResource(R.string.live_recordings_manual_name),
                    ui.name ?: defaultName ?: "",
                    onClick = { menu = MENU_NAME },
                    compact = true,
                    modifier = Modifier.testTag(RecordingDialogKeys.NAME),
                )
            
        }
        val otherFields: @Composable () -> Unit = {
            if (editable && !ui.startsNow) {
                PaddingField(stringResource(R.string.live_recordings_plan_pre), LIVE_PRE_MINUTES, ui.pre, planning, ui.preview?.defaults?.preMinutes, events::onPre, Modifier.firstField(RecordingDialogKeys.PRE).testTag(RecordingDialogKeys.PRE))
            }
            if (editable) {
                PaddingField(stringResource(R.string.live_recordings_plan_post), LIVE_POST_MINUTES, ui.post, planning, ui.preview?.defaults?.postMinutes, events::onPost, Modifier.firstField(RecordingDialogKeys.POST).testTag(RecordingDialogKeys.POST))
            }
            if (change == null || change.recording.actions.retention) {
                ChoiceField(
                    stringResource(R.string.live_recordings_retention_label),
                    LIVE_RETENTION_CHOICES,
                    ui.shownRetention,
                    text = { retentionChoice(it) },
                    onChange = events::onRetention,
                    modifier = Modifier.firstField(RecordingDialogKeys.RETENTION).testTag(RecordingDialogKeys.RETENTION),
                    hint = stringResource(R.string.live_recordings_retention_fromEnd),
                )
            }
        }
        if (wide) {
            Row(Modifier.padding(top = TvDimens.l), horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) { manualFields() }
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) { otherFields() }
            }
        } else {
            Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) { otherFields() }
        }
        val preview = ui.preview
        val from = preview?.start ?: ui.start
        val to = preview?.end ?: ui.end
        if (from != null && to != null) {
            val range = stringResource(R.string.live_recordings_plan_summary, clockText(from), clockText(to))
            val bytes = preview?.expectedBytes
            Text(
                if (bytes != null) stringResource(R.string.live_recordings_plan_summarySize, range, sizeText(bytes)) else stringResource(R.string.live_recordings_plan_summaryUnknown, range),
                style = TvType.bodyStrong,
                color = c.tx,
                modifier = Modifier.padding(top = TvDimens.m),
            )
        }
        if (target is LivePlanTarget.Manual && !ui.complete) Text(stringResource(R.string.live_recordings_manual_incomplete), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.xs))
        val subject = when (target) {
            is LivePlanTarget.Programme -> WarningSubject(target.programme.title, target.channelName, target.programme.start, target.programme.stop)
            is LivePlanTarget.Change -> WarningSubject.of(target.recording)
            is LivePlanTarget.Manual -> WarningSubject(ui.name ?: defaultName.orEmpty(), channel?.name.orEmpty(), ui.start ?: now, ui.end)
        }
        for (warning in ui.warnings) {
            val kind = warningKind(warning.kind) ?: continue
            Text(kind, style = TvType.bodyStrong, color = c.tx, modifier = Modifier.padding(top = TvDimens.s))
            TvNote(warningText(warning, subject), tone = warning.severity.tone, icon = warning.severity.icon(), small = true)
        }
        ui.failure?.let { TvNote(failureText(it), tone = NoteTone.Bad, small = true, modifier = Modifier.padding(top = TvDimens.s)) }
        // Changing: three buttons do not fit side by side; one below the other (stage 6 review, H2).
        TvActions(vertical = change != null) {
            TvButton(stringResource(R.string.common_cancel), onClick = events::onClose, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.CANCEL))
            TvButton(
                stringResource(
                    when {
                        change != null -> R.string.common_save
                        ui.startsNow -> R.string.live_recordings_plan_fromNow
                        else -> R.string.live_recordings_plan_submit
                    },
                ),
                onClick = events::onSave,
                icon = RecordingIcons.Record,
                kind = TvButtonKind.Primary,
                enabled = !ui.busy && ui.complete,
                modifier = Modifier.testTag(RecordingDialogKeys.SAVE),
            )
            if (change != null && change.recording.actions.delete) {
                TvButton(stringResource(R.string.live_recordings_plan_cancelRecording), onClick = events::onAbort, icon = SlouchcatIcon.Trash.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.ABORT))
            }
        }
        // Stage 6 (`14` 5.1, 3.6, Z-27): LD-02 instead, below the buttons (the mockup's last, small button).
        if (seriesLink != null && planning) {
            TvButton(
                stringResource(if (seriesLink == LiveSeriesLink.Series) R.string.live_recordings_plan_insteadSeries else R.string.live_recordings_plan_insteadTitle),
                onClick = events::onSeries,
                icon = RuleIcons.RecordSeries,
                kind = TvButtonKind.Ghost,
                small = true,
                modifier = Modifier.padding(top = TvDimens.m).testTag(RuleKeys.SERIES_LINK),
            )
        }
    }
    when (menu) {
        MENU_CHANNEL -> ChannelMenu(channels, ui.channelId, onPick = { picked ->
            menu = null
            if (ui.start == null) {
                val b = suggested.toLocalTime()
                val t = LiveManualTimes.of(day, b, b.plusHours(1), zone)
                events.onManual(picked.id, t.start, t.end, ui.name)
            } else {
                events.onManual(picked.id, ui.start, ui.end, ui.name)
            }
        }, onDismiss = { menu = null })
        MENU_NAME -> NameMenu(ui.name ?: defaultName.orEmpty(), onApply = { text ->
            menu = null
            events.onManual(ui.channelId, ui.start, ui.end, text.trim().ifEmpty { null })
        }, onDismiss = { menu = null })
    }
}

/** The next quarter hour after [now] with half an hour to go (the mockup's start of LD-03), with its day. */
private fun defaultStart(now: Long, zone: ZoneId): LocalDateTime {
    val t = Instant.ofEpochMilli(now + HALF_HOUR_MS).atZone(zone).toLocalDateTime().truncatedTo(ChronoUnit.MINUTES)
    return t.plusMinutes(((QUARTER_MINUTES - t.minute % QUARTER_MINUTES) % QUARTER_MINUTES).toLong())
}

/** Vorlauf or Nachlauf: «Standard (2 Min.)» first when a programme is planned, then the minutes. */
@Composable
internal fun PaddingField(label: String, minutes: List<Int>, value: Int?, standard: Boolean, defaultMinutes: Int?, onChange: (Int?) -> Unit, modifier: Modifier) {
    val options: List<Int?> = if (standard) listOf<Int?>(null) + minutes else minutes
    ChoiceField(
        label,
        options,
        if (!standard && value == null) 0 else value,
        text = { m ->
            if (m == null) {
                defaultMinutes?.let { stringResource(R.string.live_recordings_plan_standard, it.toString()) } ?: stringResource(R.string.live_recordings_plan_standard, "–")
            } else {
                pluralCount(R.plurals.live_recordings_plan_minutes, m)
            }
        },
        onChange = onChange,
        modifier = modifier,
    )
}

/** «Sender wählen …» of LD-03: the channels with their numbers, the chosen one marked and focused. */
@Composable
internal fun ChannelMenu(channels: List<LiveChannel>, chosen: Long?, onPick: (LiveChannel) -> Unit, onDismiss: () -> Unit) {
    val initial = remember { FocusRequester() }
    val start = channels.firstOrNull { it.id == chosen } ?: channels.firstOrNull()
    TvSideMenu(stringResource(R.string.live_recordings_manual_chooseChannel), onDismiss = onDismiss, initialFocus = initial) {
        Column(verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            for (channel in channels) {
                TvMenuItem(
                    channelTitle(channel),
                    onClick = { onPick(channel) },
                    chevron = false,
                    selected = channel.id == chosen,
                    modifier = Modifier.testTag(RecordingDialogKeys.channel(channel.id)).then(if (channel == start) Modifier.focusRequester(initial) else Modifier),
                )
            }
        }
    }
}

/** The name of a manual recording with the TV keyboard. */
@Composable
internal fun NameMenu(initial: String, onApply: (String) -> Unit, onDismiss: () -> Unit) {
    var text by rememberSaveable { mutableStateOf(initial) }
    val keys = rememberFocusMemory()
    val mode = rememberTypingMode()
    TvSideMenu(stringResource(R.string.live_recordings_manual_name), onDismiss = onDismiss, initialFocus = keys.requester(TYPING_START)) {
        TvTyping(
            text,
            onText = { text = it },
            onClear = { text = "" },
            focus = keys,
            mode = mode,
            placeholder = stringResource(R.string.live_recordings_manual_name),
            modifier = Modifier.fillMaxWidth().hardwareTyping(mode, { text }) { text = it },
            hint = null,
        )
        TvButton(stringResource(R.string.common_save), onClick = { onApply(text) }, icon = SlouchcatIcon.Check.vector, kind = TvButtonKind.Primary, modifier = Modifier.padding(top = TvDimens.l).testTag(RecordingDialogKeys.NAME_APPLY))
    }
}

/** What LD-04 can be asked to do (the core's [com.slouchcat.core.browse.live.LiveInstantRecorder]). */
interface InstantDialogEvents {
    fun onUntil(until: LiveInstantUntil)
    fun onRetention(choice: LiveRetentionSuggestion)
    fun onRecord()
    fun onClose()

    /** «Meine Aufnahmen» with a full quota. */
    fun onMine()
}

/**
 * LD-04 «Jetzt aufnehmen» on the TV (`14` 5.4: a `TvDialog` with the choices as a list, OK chooses
 * and starts): «Bis Sendungsende (21:45, mit Nachlauf bis 21:55)» (only with programme data) and
 * «Bis ich stoppe (höchstens 4 Stunden)», «Aufbewahren», «Die Aufnahme beginnt jetzt (20:41) …».
 * Behind live: «Du schaust zeitversetzt. Aufgenommen wird ab dem Live-Zeitpunkt.», the choice as a
 * field and «Ab jetzt aufnehmen (live)». A full quota: the notice with the usage, «Meine Aufnahmen».
 */
@Composable
fun InstantDialog(ui: LiveInstantUi, events: InstantDialogEvents, now: Long = rememberNow()) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    val sep = stringResource(R.string.format_separator)
    TvDialog(stringResource(R.string.live_rec_instant_title), onDismiss = events::onClose, initialFocus = first) {
        val programme = ui.programme
        val stop = programme?.stop
        Text(
            when {
                programme != null && stop != null -> stringResource(R.string.live_rec_instant_lead, ui.channel.name, programme.title, clockText(stop))
                programme != null -> stringResource(R.string.live_rec_instant_leadOpen, ui.channel.name, programme.title)
                else -> stringResource(R.string.live_rec_instant_leadNoEpg, ui.channel.name)
            },
            style = TvType.body,
            color = c.tx2,
        )
        if (ui.quotaFull) {
            val usage = ui.usage
            TvNote(
                if (usage != null) stringResource(R.string.live_rec_instant_quotaFull, sizeText(usage.usedBytes), sizeText(usage.quotaBytes)) else stringResource(R.string.live_rec_instant_quotaFullPlain),
                tone = NoteTone.Bad,
                modifier = Modifier.padding(top = TvDimens.l),
            )
            TvActions {
                TvButton(stringResource(R.string.live_rec_mine), onClick = events::onMine, icon = SlouchcatIcon.Film.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusRequester(first).testTag(RecordingDialogKeys.MINE))
                TvButton(stringResource(R.string.common_close), onClick = events::onClose, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.CANCEL))
            }
            return@TvDialog
        }
        val toEnd = if (stop != null) {
            ui.programmeEndAt?.takeIf { it > stop }?.let { stringResource(R.string.live_rec_instant_toEnd, clockText(stop), clockText(it)) } ?: stringResource(R.string.live_rec_instant_toEndPlain, clockText(stop))
        } else {
            null
        }
        val untilStopped = ui.maxHours(now)?.let { pluralCount(R.plurals.live_rec_untilStopped, it) } ?: stringResource(R.string.live_rec_instant_untilStoppedPlain)
        val options = listOfNotNull(LiveInstantUntil.ProgrammeEnd.takeIf { ui.canProgrammeEnd }, LiveInstantUntil.UntilStopped)
        @Composable
        fun optionText(until: LiveInstantUntil) = if (until == LiveInstantUntil.ProgrammeEnd) toEnd.orEmpty() else untilStopped
        if (ui.shifted) {
            TvNote(stringResource(R.string.live_rec_instant_shiftedTitle) + " " + stringResource(R.string.live_rec_instant_shifted), small = true, icon = SlouchcatIcon.Info.vector, modifier = Modifier.padding(top = TvDimens.m))
            Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
                ChoiceField(stringResource(R.string.live_rec_instant_until), options, ui.until, text = { optionText(it) }, onChange = events::onUntil, modifier = Modifier.focusRequester(first).testTag(RecordingDialogKeys.UNTIL))
                RetentionField(ui.shownRetention, events::onRetention, Modifier)
            }
        } else {
            Column(Modifier.padding(top = TvDimens.l), verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
                options.forEachIndexed { index, until ->
                    TvMenuItem(
                        optionText(until),
                        onClick = {
                            events.onUntil(until)
                            events.onRecord()
                        },
                        icon = RecordingIcons.Record,
                        chevron = false,
                        enabled = !ui.busy,
                        modifier = Modifier.testTag(RecordingDialogKeys.option(index)).then(if (index == 0) Modifier.focusRequester(first) else Modifier),
                    )
                }
            }
            RetentionField(ui.shownRetention, events::onRetention, Modifier.padding(top = TvDimens.s))
        }
        Text(listOf(stringResource(R.string.live_rec_startsNow, clockText(now))).joinToString(sep), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.m))
        ui.failure?.let { TvNote(failureText(it), tone = NoteTone.Bad, small = true, modifier = Modifier.padding(top = TvDimens.s)) }
        TvActions {
            TvButton(stringResource(R.string.common_cancel), onClick = events::onClose, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.CANCEL))
            if (ui.shifted) {
                TvButton(stringResource(R.string.live_rec_startNowLive), onClick = events::onRecord, icon = RecordingIcons.Record, kind = TvButtonKind.Primary, enabled = !ui.busy, modifier = Modifier.testTag(RecordingDialogKeys.SAVE))
            }
        }
    }
}

@Composable
private fun RetentionField(value: LiveRetentionSuggestion, onChange: (LiveRetentionSuggestion) -> Unit, modifier: Modifier) =
    ChoiceField(
        stringResource(R.string.live_recordings_retention_label),
        LIVE_RETENTION_CHOICES,
        value,
        text = { retentionChoice(it) },
        onChange = onChange,
        modifier = modifier.testTag(RecordingDialogKeys.RETENTION),
    )

/** What LD-06 can be asked to do. */
interface DeleteDialogEvents {
    fun onDelete()
    fun onDismiss()
    fun onStopOnly() = Unit
    fun onStopAndDelete() = Unit
}

/**
 * LD-06 «Löschen und Abbrechen» (`14` 5.6): one recording «‹Arena› (4,1 GB) löschen?», several
 * «3 Aufnahmen (13,1 GB) löschen?», a running one «… wird noch aufgenommen. Stoppen und löschen?»
 * with «Nur stoppen», an appointment «Aufnahme ‹…› am … nicht machen?» with «Behalten»; on LS-14
 * also «Mia sieht die Aufnahme danach nicht mehr.» ([owner]). The focus starts on the harmless button.
 */
@Composable
fun DeleteDialog(question: LiveDeleteQuestion, events: DeleteDialogEvents, owner: String? = null, start: Long? = null) {
    val c = SlouchcatTheme.colors
    val harmless = remember { FocusRequester() }
    val title = question.title.orEmpty()
    val size = question.bytes.takeIf { it > 0 }?.let { sizeText(it) }
    val heading = stringResource(
        when {
            // «Aufnahme beenden» of a running one (`14` 5.6, mockup TV `pages-3.js` LD-06 `running`).
            question.running -> R.string.live_recordings_detail_stop
            question.appointment -> R.string.live_recordings_delete_titleAppointment
            question.ids.size > 1 -> R.string.live_recordings_delete_titleMany
            else -> R.string.live_recordings_delete_title
        },
    )
    TvDialog(heading, onDismiss = events::onDismiss, initialFocus = harmless) {
        val text = when {
            question.appointment -> stringResource(R.string.live_recordings_delete_appointment, title, start?.let { appointmentWhen(it) }.orEmpty())
            question.running -> stringResource(R.string.live_recordings_stop_question, title)
            question.ids.size > 1 -> pluralCount(R.plurals.live_recordings_delete_many, question.ids.size, sizeText(question.bytes))
            size != null -> stringResource(R.string.live_recordings_delete_oneSized, title, size)
            else -> stringResource(R.string.live_recordings_delete_one, title)
        }
        Text(text, style = TvType.large, color = c.tx)
        if (!question.appointment && !question.running) Text(stringResource(R.string.live_recordings_delete_final), style = TvType.body, color = c.tx2, modifier = Modifier.padding(top = TvDimens.s))
        if (owner != null) Text(stringResource(R.string.live_recordings_delete_owner, owner), style = TvType.body, color = c.tx2, modifier = Modifier.padding(top = TvDimens.s))
        // Three choices of a running one do not fit in a row of the dialog: one below the other, as LD-07.
        TvActions(vertical = question.running) {
            when {
                question.appointment -> {
                    TvButton(stringResource(R.string.live_recordings_delete_keep), onClick = events::onDismiss, icon = SlouchcatIcon.Back.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusRequester(harmless).testTag(RecordingDialogKeys.CANCEL))
                    TvButton(stringResource(R.string.live_recordings_delete_notRecord), onClick = events::onDelete, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.CONFIRM))
                }
                question.running -> {
                    // Recording on keeps the focus; «Nur stoppen, behalten» is the main way, deleting the quiet one.
                    TvButton(stringResource(R.string.live_recordings_stop_continue), onClick = events::onDismiss, icon = SlouchcatIcon.Back.vector, kind = TvButtonKind.Ghost, modifier = Modifier.focusRequester(harmless).testTag(RecordingDialogKeys.CANCEL))
                    TvButton(stringResource(R.string.live_recordings_stop_keep), onClick = events::onStopOnly, icon = RecordingIcons.Stop, kind = TvButtonKind.Primary, modifier = Modifier.testTag(RecordingDialogKeys.STOP_ONLY))
                    TvButton(stringResource(R.string.live_recordings_delete_stopAndDelete), onClick = events::onStopAndDelete, icon = SlouchcatIcon.Trash.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.STOP_DELETE))
                }
                else -> {
                    TvButton(stringResource(R.string.common_cancel), onClick = events::onDismiss, icon = SlouchcatIcon.Back.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusRequester(harmless).testTag(RecordingDialogKeys.CANCEL))
                    TvButton(stringResource(R.string.live_recordings_delete_confirm), onClick = events::onDelete, icon = SlouchcatIcon.Trash.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.CONFIRM))
                }
            }
        }
    }
}

/**
 * LD-11 «Aufbewahrung ändern» (`14` 5.11): bis du löschst · 7 · 14 · 30 · 90 Tage ab dem Ende der
 * Aufnahme, «Abgelaufene Aufnahmen löscht Slouchcat automatisch, weil du es so eingestellt hast.»
 */
@Composable
fun RetentionDialog(title: String, current: LiveRetentionSuggestion, onSave: (LiveRetentionSuggestion) -> Unit, onDismiss: () -> Unit) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    var choice by rememberSaveable { mutableStateOf(current) }
    TvDialog(stringResource(R.string.live_recordings_retention_title), onDismiss = onDismiss, initialFocus = first) {
        Text(title, style = TvType.body, color = c.tx2)
        Column(Modifier.padding(top = TvDimens.l)) {
            ChoiceField(
                stringResource(R.string.live_recordings_retention_label),
                LIVE_RETENTION_CHOICES,
                choice,
                text = { retentionChoice(it) },
                onChange = { choice = it },
                modifier = Modifier.focusRequester(first).testTag(RecordingDialogKeys.RETENTION),
                hint = stringResource(R.string.live_recordings_retention_fromEnd),
            )
        }
        Text(stringResource(R.string.live_recordings_retention_auto), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.m))
        TvActions {
            TvButton(stringResource(R.string.common_cancel), onClick = onDismiss, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(RecordingDialogKeys.CANCEL))
            TvButton(stringResource(R.string.common_save), onClick = { onSave(choice) }, icon = SlouchcatIcon.Check.vector, kind = TvButtonKind.Primary, modifier = Modifier.testTag(RecordingDialogKeys.SAVE))
        }
    }
}

/** Test tags of a field's parts (layout tests). */
const val FIELD_LABEL = "field-label"
const val FIELD_VALUE = "field-value"
const val FIELD_NEXT = "field-next"
private val LABEL_MIN = TvDimens.Card.Wide / 2
internal const val WIDE = 1.6f

private const val MENU_CHANNEL = "channel"
private const val MENU_NAME = "name"
private const val DAYS = 7L
private const val QUARTERS = 96
private const val HALF_HOUR_MS = 30 * 60_000L
private const val QUARTER_MINUTES = 15
private const val HALF_TURN = 180f
