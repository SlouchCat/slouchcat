package com.slouchcat.app.tv.livetv

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.tv.material3.Text
import com.slouchcat.app.tv.recordings.RecordTarget
import com.slouchcat.app.tv.recordings.TvRecordings
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvToasts
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.player.LiveGuideCell
import com.slouchcat.core.player.LiveGuideCellKind
import com.slouchcat.core.player.LiveGuideRow
import com.slouchcat.core.strings.R
import java.time.Instant

/** Test tags of the choice of a guide cell. */
internal object GuideChoiceKeys {
    const val MENU = "guide-choice"
    const val WATCH = "guide-choice-watch"
    const val OPEN = "guide-choice-open"
    const val RECORD = "guide-choice-record"
    const val STOP = "guide-choice-stop"
    const val CANCEL = "guide-choice-cancel"
    const val RULE = "guide-choice-rule"
    const val RETRY = "guide-choice-retry"
    const val DAYS = "guide-choice-days"
}

/**
 * The cell the choice is open for; [lost]: it did not load; [held]: OK held opened it; [retry]:
 * «Nochmals» was offered, and stays while the choice is open, so the focus on it does.
 */
internal data class GuideChoice(val row: LiveGuideRow, val cell: LiveGuideCell, val lost: Boolean = false, val held: Boolean = false, val retry: Boolean = lost) {
    /** The cell as the guide has it now: while it is on its way, the choice follows what comes (L-5 of the review). */
    fun follow(ui: LiveTvGuideUi): GuideChoice {
        // The guide itself did not load (N-1 of the second review): no rows, but «Nochmals» all the same.
        if (ui.state == GuideState.Failed) return copy(lost = true, retry = true)
        val row = ui.focusedRow?.takeIf { it.channel.id == row.channel.id } ?: return this
        val cell = ui.focused ?: return this
        return copy(row = row, cell = cell, lost = ui.lostHere, retry = retry || ui.lostHere)
    }
}

/** What «Aufnehmen» records for a cell: its programme, or from now without programme data (W-C of the review of 7b). */
internal fun guideTarget(row: LiveGuideRow, cell: LiveGuideCell, now: Instant, logo: Any?): RecordTarget {
    val programme = cell.programme
    return RecordTarget(
        row.channel.id,
        row.channel.name,
        logo,
        programme?.title,
        programme?.start,
        programme?.end,
        running = programme == null || cell.holds(now),
    )
}

/**
 * The key Record on a guide cell (14.4): a programme already marked, else one that ended, says so in
 * a toast; else «Aufnehmen» opens for it. A cell that is not loaded says that, or with [lost] that it
 * failed: whether there are programme data is not known yet. An empty cell records only where it holds [now]: an order
 * without a programme starts at once, whatever time the cell stands at (C-1 of the review of the guide).
 */
internal fun guideRecordKey(recordings: TvRecordings, row: LiveGuideRow, cell: LiveGuideCell, now: Instant, logo: (LiveChannel) -> Any?, toasts: TvToasts, lost: Boolean = false) {
    val mark = cell.programme?.recording
    // The mark first, then the time, like the web (H-6 of the review of 7c).
    when {
        mark?.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording -> toasts.show(R.string.liveTv_recordings_choice_alreadyRecorded)
        mark != null -> toasts.show(R.string.liveTv_recordings_choice_alreadyPlanned)
        cell.programme != null && cell.end <= now -> toasts.show(R.string.liveTv_recordings_choice_ended)
        cell.kind == LiveGuideCellKind.Loading -> toasts.show(if (lost) R.string.errors_code_unknown else R.string.common_loading)
        !cell.recordable(now) -> toasts.show(R.string.liveTv_noGuide)
        else -> recordings.record(guideTarget(row, cell, now, logo(row.channel)))
    }
}

/**
 * The choice of a guide cell (14.4, mockup `cellActions`, E-M9): «Schauen» first
 * with the focus; with [recordings] for a programme without a mark that has not ended «Aufnehmen», without programme
 * data (with a length to choose) only in the cell that holds [now]; a running recording «Aufnahme beenden» after the question, a
 * planned or waiting one «Aufnahme absagen» without one, both only when the profile may change it
 * and in the colour of danger; «Serienregel öffnen» for an episode of a rule; «Aufnahme öffnen»
 * for any mark, also without `canEdit` ([onOpen], step C4); where the cell did not load «Nochmals»
 * ([onRetry]), also far from the button below the last channel; last «Tag und Gruppe wählen» ([onDays], T-1 of the
 * design review), which closes it itself. [onDismiss]: closed,
 * the grid takes the focus; [onRecord]: «Aufnehmen», which decides by the clock whether there is
 * something to record still, and closes the choice; [onHandOff]: another menu or question follows and gives the focus back
 * itself.
 */
@Composable
internal fun GuideChoiceMenu(
    choice: GuideChoice,
    recordings: TvRecordings?,
    now: Instant,
    onWatch: (Long) -> Unit,
    onRecord: () -> Unit,
    onDays: () -> Unit,
    onDismiss: () -> Unit,
    onHandOff: () -> Unit,
    onOpen: ((String) -> Unit)? = null,
    onRetry: (() -> Unit)? = null,
) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    val row = choice.row
    val cell = choice.cell
    val programme = cell.programme
    // Nothing is on its way in a cell that did not load, so it is not «Wird geladen …».
    val title = if (choice.lost) row.channel.name else cellTitle(cell)
    val mark = programme?.recording.takeIf { recordings != null }
    val rule = programme?.seriesRule?.let { ruleMark -> (recordings?.state?.rules as? Loadable.Ready)?.value?.firstOrNull { it.id == ruleMark.id } }
    // Offered once, it stays: the focus may be on it when the programme ends (L-4 of the review).
    val recordable = remember(cell) { cell.recordable(now) }
    TvSideMenu(title, onDismiss = onDismiss, initialFocus = first) {
        Column(Modifier.testTag(GuideChoiceKeys.MENU), verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap)) {
            Text(if (choice.lost) stringResource(R.string.errors_code_unknown) else row.channel.name, style = TvType.body, color = c.tx2, modifier = Modifier.padding(bottom = TvDimens.m))
            TvMenuItem(
                stringResource(R.string.liveTv_recordings_choice_watch),
                onClick = {
                    onDismiss()
                    onWatch(row.channel.id)
                },
                icon = SlouchcatIcon.Play.vector,
                subtitle = stringResource(R.string.liveTv_recordings_choice_watchHelp, row.channel.name),
                chevron = false,
                modifier = Modifier.focusRequester(first).testTag(GuideChoiceKeys.WATCH),
            )
            if (choice.retry && onRetry != null) {
                TvMenuItem(
                    stringResource(R.string.liveTv_retry),
                    onClick = {
                        onDismiss()
                        onRetry()
                    },
                    icon = SlouchcatIcon.Refresh.vector,
                    chevron = false,
                    modifier = Modifier.testTag(GuideChoiceKeys.RETRY),
                )
            }
            // «Aufnahme öffnen» of any mark, also one the profile may not change (step C4); the danger after it (14.6).
            if (mark != null && onOpen != null) {
                TvMenuItem(
                    stringResource(R.string.liveTv_recordings_choice_open),
                    onClick = {
                        onDismiss()
                        onOpen(mark.id)
                    },
                    icon = SlouchcatIcon.Info.vector,
                    subtitle = stringResource(R.string.liveTv_recordings_choice_openHelp),
                    modifier = Modifier.testTag(GuideChoiceKeys.OPEN),
                )
            }
            when {
                recordings == null -> Unit
                mark?.state == LiveRecordingMark.State.LiveRecordingMarkStateRecording -> if (mark.canEdit == true) {
                    TvMenuItem(
                        stringResource(R.string.liveTv_recordings_choice_stop),
                        onClick = {
                            onHandOff()
                            recordings.stopMark(mark, title, ask = true)
                        },
                        icon = SlouchcatIcon.Close.vector,
                        subtitle = stringResource(R.string.liveTv_recordings_choice_stopHelp),
                        chevron = false,
                        danger = true,
                        modifier = Modifier.testTag(GuideChoiceKeys.STOP),
                    )
                }
                mark != null -> if (mark.canEdit == true) {
                    TvMenuItem(
                        stringResource(R.string.liveTv_recordings_choice_cancel),
                        onClick = {
                            onDismiss()
                            recordings.stopMark(mark, title, ask = false, rule = programme?.seriesRule != null)
                        },
                        icon = SlouchcatIcon.Close.vector,
                        subtitle = stringResource(if (programme?.seriesRule != null) R.string.liveTv_recordings_choice_cancelRuleHelp else R.string.liveTv_recordings_choice_cancelHelp),
                        chevron = false,
                        danger = true,
                        modifier = Modifier.testTag(GuideChoiceKeys.CANCEL),
                    )
                }
                recordable -> TvMenuItem(
                    stringResource(R.string.liveTv_recordings_choice_record),
                    onClick = onRecord,
                    icon = SlouchcatIcon.Record.vector,
                    subtitle = stringResource(
                        when {
                            programme == null -> R.string.liveTv_recordings_choice_recordNoGuide
                            cell.holds(now) -> R.string.liveTv_recordings_choice_recordNow
                            else -> R.string.liveTv_recordings_choice_recordHelp
                        },
                    ),
                    chevron = false,
                    modifier = Modifier.testTag(GuideChoiceKeys.RECORD),
                )
            }
            if (recordings != null && rule != null) {
                TvMenuItem(
                    stringResource(R.string.liveTv_recordings_choice_rule),
                    onClick = {
                        onHandOff()
                        recordings.openRule(rule)
                    },
                    icon = SlouchcatIcon.List.vector,
                    subtitle = stringResource(R.string.liveTv_recordings_choice_ruleHelp, rule.channelName),
                    chevron = false,
                    modifier = Modifier.testTag(GuideChoiceKeys.RULE),
                )
            }
            TvMenuItem(
                stringResource(R.string.tv_liveTv_guideDays),
                onClick = onDays,
                icon = SlouchcatIcon.Clock.vector,
                chevron = false,
                modifier = Modifier.testTag(GuideChoiceKeys.DAYS),
            )
        }
    }
}
