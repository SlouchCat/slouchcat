package com.slouchcat.app.mobile.live

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.browse.live.LiveReminderWatch
import com.slouchcat.core.browse.live.blocked
import com.slouchcat.core.browse.live.blocks
import com.slouchcat.core.browse.live.status
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay

/*
 * «Erinnern im Moment selbst» of the phone app (concept 28 `14` 3.13): while the app is open, a
 * reminder that is due shows as a band at the top of every page, «Tatort beginnt in 5 Min. auf SRF
 * 1» with «Einschalten» and «Schliessen»; it stays until one of them is tapped (`role=status`). The
 * entry in the bell and the message on the channels of the account come from the server as before.
 * The app reads the open reminders of the profile (`listLiveReminders`) when it comes to the front,
 * when the bell changes and every [LiveReminderWatch.REFRESH_MS]; only on a server with the guide.
 * The logic ([dueReminder], [LiveReminderWatch]) is shared with the TV app in `:core:browse`.
 */

/**
 * The band of a due reminder (`14` 3.13): the bell, «Tatort beginnt in 5 Min. auf SRF 1»,
 * «Einschalten» and ×. Said by the screen reader when it appears. «Einschalten» stands beside the
 * text where there is room for it, else below ([TextAndButton]).
 */
@Composable
fun LiveReminderBand(reminder: LiveReminder, now: Long, onWatch: () -> Unit, onClose: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(14.dp)
    val minutes = ((reminder.programme.start - now + MINUTE_MS - 1) / MINUTE_MS).coerceAtLeast(0)
    Row(
        modifier
            .widthIn(max = BAND_MAX)
            .fillMaxWidth()
            .clip(shape)
            .background(c.elev)
            .border(BorderStroke(1.dp, c.line), shape)
            .padding(start = 14.dp, end = 4.dp, top = 6.dp, bottom = 6.dp)
            .semantics(mergeDescendants = false) { liveRegion = LiveRegionMode.Polite }
            .testTag(LiveReminderBandKeys.BAND),
        horizontalArrangement = Arrangement.spacedBy(GAP),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SlouchcatIconImage(SlouchcatIcon.Bell, contentDescription = null, size = 20.dp, tint = c.accent)
        TextAndButton(Modifier.weight(1f)) {
            Column {
                Text(
                    // At the start (lead «zum Beginn», or late): «… beginnt jetzt auf …», never «in 0 Min.».
                    if (minutes <= 0) {
                        stringResource(R.string.live_reminder_startsNow, reminder.programme.title, reminder.channel.name)
                    } else {
                        stringResource(R.string.live_reminder_startsIn, reminder.programme.title, minutes.toString(), reminder.channel.name)
                    },
                    style = SlouchcatType.bodySmall,
                    color = c.tx,
                )
                // Narrow beside the button: only the word.
                reminder.channel.status?.takeIf { it.blocks }?.let { StatusMark(it) }
            }
            Box(Modifier.testTag(LiveReminderBandKeys.WATCH)) {
                SlouchcatButton(
                    stringResource(R.string.live_reminder_switchOn),
                    onClick = onWatch,
                    kind = if (reminder.channel.blocked) ButtonKind.Secondary else ButtonKind.Primary,
                    small = true,
                    leadingIcon = SlouchcatIcon.Play,
                )
            }
        }
        SlouchcatIconButton(SlouchcatIcon.Close, stringResource(R.string.common_close), onClick = onClose, modifier = Modifier.testTag(LiveReminderBandKeys.CLOSE))
    }
}

/**
 * The text and the button of the band ([content], in this order): side by side, or the button below
 * when the width left for the text is less than its longest word needs (its minimum intrinsic width:
 * narrower, the word would break), or when the text gets so many short lines there that the band is
 * lower with the button below. This follows the width of the band, the font and the language alike.
 */
@Composable
private fun TextAndButton(modifier: Modifier, content: @Composable () -> Unit) {
    Layout(content, modifier) { (text, button), constraints ->
        val width = constraints.maxWidth
        val gap = GAP.roundToPx()
        val placedButton = button.measure(Constraints(maxWidth = width))
        val beside = width - gap - placedButton.width
        if (text.minIntrinsicWidth(Constraints.Infinity) <= beside && text.minIntrinsicHeight(beside) <= text.minIntrinsicHeight(width) + placedButton.height) {
            val placedText = text.measure(Constraints(maxWidth = beside))
            val height = maxOf(placedText.height, placedButton.height)
            layout(width, height) {
                placedText.placeRelative(0, (height - placedText.height) / 2)
                placedButton.placeRelative(width - placedButton.width, (height - placedButton.height) / 2)
            }
        } else {
            val placedText = text.measure(Constraints(maxWidth = width))
            layout(width, placedText.height + placedButton.height) {
                placedText.placeRelative(0, 0)
                placedButton.placeRelative(0, placedText.height)
            }
        }
    }
}

/**
 * The band at the top, below the status bar; the shell puts it above the page, which moves down
 * (title, tabs and Back stay visible). While [reminder] is `null` nothing.
 */
@Composable
fun LiveReminderBandHost(reminder: LiveReminder?, now: Long, onWatch: (LiveReminder) -> Unit, onClose: (LiveReminder) -> Unit) {
    reminder ?: return
    Box(Modifier.fillMaxWidth().windowInsetsPadding(WindowInsets.statusBars).padding(horizontal = gutter(), vertical = 8.dp), contentAlignment = Alignment.TopCenter) {
        LiveReminderBand(reminder, now, onWatch = { onWatch(reminder) }, onClose = { onClose(reminder) })
    }
}

/** Reads the reminders again every [LiveReminderWatch.REFRESH_MS] while [active]. */
@Composable
internal fun RefreshEvery(watch: LiveReminderWatch, active: Boolean) {
    LaunchedEffect(watch, active) {
        while (active) {
            delay(LiveReminderWatch.REFRESH_MS)
            watch.refresh()
        }
    }
}

/** Test tags of the band. */
object LiveReminderBandKeys {
    const val BAND = "live-reminder-band"
    const val WATCH = "live-reminder-band-watch"
    const val CLOSE = "live-reminder-band-close"
}

private val BAND_MAX = 640.dp

/** Between the parts of the band. */
private val GAP = 10.dp
