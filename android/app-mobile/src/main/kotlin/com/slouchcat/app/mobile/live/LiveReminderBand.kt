package com.slouchcat.app.mobile.live

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderState
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import okhttp3.HttpUrl

/*
 * «Erinnern im Moment selbst» of the phone app (concept 28 `14` 3.13): while the app is open, a
 * reminder that is due shows as a band at the top of every page, «Tatort beginnt in 5 Min. auf SRF
 * 1» with «Einschalten» and «Schliessen»; it stays until one of them is tapped (`role=status`). The
 * entry in the bell and the message on the channels of the account come from the server as before.
 * The app reads the open reminders of the profile (`listLiveReminders`) when it comes to the front,
 * when the bell changes and every [LiveReminderWatch.REFRESH_MS]; only on a server with the guide.
 */

/** The reminder whose time has come and whose programme has not been missed, the latest first; `null` for none. */
fun dueReminder(reminders: List<LiveReminder>, now: Long, dismissed: Set<String>): LiveReminder? =
    reminders.filter { r ->
        r.id !in dismissed &&
            (r.state == LiveReminderState.PLANNED || r.state == LiveReminderState.SENT) &&
            r.remindAt <= now &&
            // A reminder counts as missed 10 minutes after the start (`09` 10.4): then the band goes too.
            now < r.programme.start + MISSED_AFTER_MS
    }.maxByOrNull { it.remindAt }

/** The open reminders of the profile for the band, and the ones closed in this session. */
class LiveReminderWatch(private val repository: LiveRepository, private val server: () -> HttpUrl?) {
    private val _reminders = MutableStateFlow<List<LiveReminder>>(emptyList())
    val reminders: StateFlow<List<LiveReminder>> = _reminders.asStateFlow()

    private val _dismissed = MutableStateFlow<Set<String>>(emptySet())
    val dismissed: StateFlow<Set<String>> = _dismissed.asStateFlow()

    /** Reads the open reminders again; a failure keeps what was known. */
    suspend fun refresh() {
        val address = server() ?: return
        (repository.reminders(address, 0, MAX) as? ApiResult.Ok)?.let { _reminders.value = it.value.items }
    }

    fun dismiss(reminder: LiveReminder) = _dismissed.update { it + reminder.id }

    companion object {
        const val MAX = 200
        const val REFRESH_MS = 10 * 60_000L
    }
}

/**
 * The band of a due reminder (`14` 3.13): the bell, «Tatort beginnt in 5 Min. auf SRF 1»,
 * «Einschalten» and ×. Said by the screen reader when it appears.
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
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SlouchcatIconImage(SlouchcatIcon.Bell, contentDescription = null, size = 20.dp, tint = c.accent)
        Text(
            stringResource(R.string.live_reminder_startsIn, reminder.programme.title, minutes.toString(), reminder.channel.name),
            style = SlouchcatType.bodySmall,
            color = c.tx,
            modifier = Modifier.weight(1f),
        )
        Box(Modifier.testTag(LiveReminderBandKeys.WATCH)) {
            SlouchcatButton(stringResource(R.string.live_reminder_switchOn), onClick = onWatch, small = true, leadingIcon = SlouchcatIcon.Play)
        }
        SlouchcatIconButton(SlouchcatIcon.Close, stringResource(R.string.common_close), onClick = onClose, modifier = Modifier.testTag(LiveReminderBandKeys.CLOSE))
    }
}

/** The band over the page at the top, below the status bar; while [reminder] is `null` nothing. */
@Composable
fun LiveReminderBandHost(reminder: LiveReminder?, now: Long, onWatch: (LiveReminder) -> Unit, onClose: (LiveReminder) -> Unit) {
    reminder ?: return
    Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars).padding(horizontal = gutter(), vertical = 8.dp), contentAlignment = Alignment.TopCenter) {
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
private const val MISSED_AFTER_MS = 10 * 60_000L
