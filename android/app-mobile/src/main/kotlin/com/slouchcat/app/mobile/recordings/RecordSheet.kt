package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.livetv.LiveLogo
import com.slouchcat.app.mobile.media.pluralCount
import com.slouchcat.app.mobile.player.Choice
import com.slouchcat.app.mobile.player.Choices
import com.slouchcat.core.api.generated.models.LiveRecordingCreate
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.strings.R
import java.time.OffsetDateTime

/**
 * What the sheet «Aufnehmen» records: a programme of [channelId] ([title], [start], [end]; all
 * `null` without programme data), [running] = it runs now (an instant recording, «Sendung
 * aufnehmen»), else a future one («Aufnahme programmieren»).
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

/** The choice of the sheet «Aufnehmen». */
internal sealed interface RecordChoice {
    /** «Nur diese Sendung». */
    data object Once : RecordChoice

    /** «Serie aufnehmen» (at a running programme the rule and this episode from now on, E-M11). */
    data object Series : RecordChoice

    /** Without programme data: the length (7.5). */
    data class Length(val minutes: LiveRecordingCreate.Minutes) : RecordChoice
}

/** Test tags of the sheet «Aufnehmen». */
internal object RecordSheetKeys {
    const val ONCE = "record-once"
    const val SERIES = "record-series"
    const val SUBMIT = "record-submit"

    fun length(minutes: Int) = "record-length-$minutes"
}

private val LENGTHS = listOf(LiveRecordingCreate.Minutes._30, LiveRecordingCreate.Minutes._60, LiveRecordingCreate.Minutes._90, LiveRecordingCreate.Minutes._120, LiveRecordingCreate.Minutes._180)

/**
 * The sheet «Aufnehmen» (concept 32, 14.5 and 14.8; one sheet for the channel list, the programme
 * guide and later the live player): «Sendung aufnehmen» for the running programme («Ab sofort bis 5
 * Min. nach Sendungsende»), «Aufnahme programmieren» for a future one (day and time); the logo, the
 * title and the channel, no poster (10.4). The choice «Nur diese Sendung» or «Serie aufnehmen»;
 * without programme data always an instant recording with the length 30 to 180 minutes and the
 * line «Keine Programmdaten» (web `dialog.noGuide`; W-C of the review of 7b). At the quota a warning on top; the button
 * stays (E-M5: the server decides, an instant recording it refuses shows as a message).
 */
@Composable
internal fun RecordSheet(target: RecordTarget, quotaReached: Boolean, busy: Boolean, onRecord: (RecordChoice) -> Unit, onDismiss: () -> Unit) {
    val c = SlouchcatTheme.colors
    val guided = target.title != null
    // Only a programme of the future is planned; without programme data it records from now.
    val plan = guided && !target.running
    val title = stringResource(if (plan) R.string.liveTv_recordings_dialog_planTitle else R.string.liveTv_recordings_dialog_title)
    var choice by rememberSaveable(target) { mutableStateOf<String>(if (guided) ONCE else LENGTHS[1].value.toString()) }
    SlouchcatSheet(title, onDismiss) {
        SheetTitle(title)
        if (quotaReached) {
            Note(
                stringResource(if (plan) R.string.liveTv_recordings_dialog_quotaReachedPlan else R.string.liveTv_recordings_dialog_quotaReached),
                Modifier.padding(horizontal = gutter(), vertical = 6.dp),
                warning = true,
                title = stringResource(R.string.liveTv_recordings_dialog_quotaReachedTitle),
            )
        }
        Row(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            LiveLogo(target.logo, 40.dp, maxWidth = 64.dp)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(target.title ?: target.channelName, style = SlouchcatType.rowTitle, color = c.tx)
                if (guided) Text(target.channelName, style = SlouchcatType.caption, color = c.tx2)
                val start = target.start
                val end = target.end
                val time = when {
                    !guided -> stringResource(R.string.liveTv_recordings_dialog_noGuide)
                    !plan -> stringResource(R.string.liveTv_recordings_dialog_untilEnd)
                    start != null && end != null -> dayText(start) + stringResource(R.string.format_separator) + stringResource(R.string.liveTv_times, clockTime(start), clockTime(end))
                    else -> null
                }
                time?.let { Text(it, style = SlouchcatType.caption, color = c.tx2) }
            }
        }
        Text(
            stringResource(if (guided) R.string.liveTv_recordings_dialog_what else R.string.liveTv_recordings_dialog_duration),
            style = SlouchcatType.label,
            color = c.tx2,
            modifier = Modifier.padding(horizontal = gutter(), vertical = 6.dp).semantics { heading() },
        )
        Choices {
            if (guided) {
                Choice(stringResource(R.string.liveTv_recordings_dialog_once), stringResource(if (plan) R.string.liveTv_recordings_dialog_onceHelpPlan else R.string.liveTv_recordings_dialog_onceHelp), choice == ONCE, Modifier.testTag(RecordSheetKeys.ONCE)) { choice = ONCE }
                Choice(
                    stringResource(R.string.liveTv_recordings_dialog_series),
                    stringResource(if (plan) R.string.liveTv_recordings_dialog_seriesHelpPlan else R.string.liveTv_recordings_dialog_seriesHelp, target.channelName),
                    choice == SERIES,
                    Modifier.testTag(RecordSheetKeys.SERIES),
                ) { choice = SERIES }
            } else {
                LENGTHS.forEach { length ->
                    Choice(pluralCount(R.plurals.liveTv_recordings_dialog_minutes, length.value), null, choice == length.value.toString(), Modifier.testTag(RecordSheetKeys.length(length.value))) { choice = length.value.toString() }
                }
            }
        }
        if (!guided) Text(stringResource(R.string.liveTv_recordings_dialog_durationHelp), style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.padding(horizontal = gutter(), vertical = 4.dp))
        Text(stringResource(R.string.liveTv_recordings_dialog_quality), style = SlouchcatType.caption, color = c.tx2, modifier = Modifier.padding(horizontal = gutter(), vertical = 6.dp))
        SheetActions {
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = onDismiss, kind = ButtonKind.Secondary, block = true, modifier = Modifier.weight(1f))
            SlouchcatButton(
                stringResource(if (busy) R.string.liveTv_recordings_dialog_submitting else if (plan) R.string.liveTv_recordings_dialog_plan else R.string.liveTv_recordings_dialog_submit),
                onClick = {
                    onRecord(
                        when (choice) {
                            ONCE -> RecordChoice.Once
                            SERIES -> RecordChoice.Series
                            else -> RecordChoice.Length(LENGTHS.first { it.value.toString() == choice })
                        },
                    )
                },
                kind = ButtonKind.Accent,
                block = true,
                busy = busy,
                enabled = !busy,
                modifier = Modifier.weight(1f).testTag(RecordSheetKeys.SUBMIT),
            )
        }
    }
}

private const val ONCE = "once"
private const val SERIES = "series"
