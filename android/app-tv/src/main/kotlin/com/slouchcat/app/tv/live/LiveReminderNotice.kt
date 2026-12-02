package com.slouchcat.app.tv.live

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.IconAction
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.browse.live.blocked
import com.slouchcat.core.browse.live.blocks
import com.slouchcat.core.browse.live.status
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay

/*
 * «Erinnern im Moment selbst» of the TV app (concept 28 `14` 3.13): a due reminder shows as a notice
 * at the bottom right over every page and over the picture of the player, «Tatort beginnt in 5 Min.
 * auf SRF 1» with «Einschalten» and ×. It takes no focus itself: the arrows reach its buttons from
 * the page; in the live player OK switches to its channel while it shows, and then the notice says
 * «OK: einschalten» (`live.tv.reminderHint`). It goes after
 * [NOTICE_MS] unless it has the focus. Which reminder is due decides `dueReminder` in `:core:browse`
 * (shared with the phone app's band); the entry in the bell comes from the server as before.
 */

/** How long the notice stays (`14` 3.13: 15 s) while nothing of it has the focus. */
const val NOTICE_MS = 15_000L

/**
 * The notice of [reminder] at the bottom right. [onWatch] switches to its channel, [onClose] and
 * the end of [NOTICE_MS] without focus dismiss it for this session. [okSwitches]: OK on the picture
 * of the player switches to its channel right now; only then the line «OK: einschalten» shows.
 */
@Composable
fun LiveReminderNotice(reminder: LiveReminder, now: Long, onWatch: () -> Unit, onClose: () -> Unit, modifier: Modifier = Modifier, okSwitches: Boolean = false) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusPanel)
    var focused by remember { mutableStateOf(false) }
    val close by rememberUpdatedState(onClose)
    // Gone after 15 s, unless one of its buttons has the focus (then it waits for the person).
    LaunchedEffect(reminder.id, focused) {
        if (focused) return@LaunchedEffect
        delay(NOTICE_MS)
        close()
    }
    val minutes = ((reminder.programme.start - now + MINUTE_MS - 1) / MINUTE_MS).coerceAtLeast(0)
    Box(modifier.fillMaxSize(), contentAlignment = Alignment.BottomEnd) {
        Row(
            Modifier
                .padding(end = TvDimens.safeX, bottom = TvDimens.safeY)
                .widthIn(max = TvDimens.Menu.Width)
                .background(c.elev, shape)
                .border(BorderStroke(TvDimens.borderThin, c.line), shape)
                .padding(horizontal = TvDimens.l, vertical = TvDimens.m)
                .onFocusChanged { focused = it.hasFocus }
                .semantics { liveRegion = LiveRegionMode.Polite }
                .testTag(ReminderNoticeKeys.NOTICE),
            horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TvIcon(SlouchcatIcon.Bell, TvDimens.Browse.Icon, tint = c.accent)
            Column(Modifier.weight(1f, fill = false), verticalArrangement = Arrangement.spacedBy(TvDimens.s)) {
                Text(
                    // At the start (lead «zum Beginn», or late): «… beginnt jetzt auf …», never «in 0 Min.».
                    if (minutes <= 0) {
                        stringResource(R.string.live_reminder_startsNow, reminder.programme.title, reminder.channel.name)
                    } else {
                        stringResource(R.string.live_reminder_startsIn, reminder.programme.title, minutes.toString(), reminder.channel.name)
                    },
                    style = TvType.bodyStrong,
                    color = c.tx,
                    maxLines = 3,
                    overflow = TextOverflow.Ellipsis,
                )
                reminder.channel.status?.takeIf { it.blocks }?.let { BlockedLine(it) }
                Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.m), verticalAlignment = Alignment.CenterVertically) {
                    TvButton(
                        stringResource(R.string.live_reminder_switchOn),
                        onClick = onWatch,
                        icon = SlouchcatIcon.Play.vector,
                        kind = if (reminder.channel.blocked) TvButtonKind.Standard else TvButtonKind.Primary,
                        small = true,
                        modifier = Modifier.testTag(ReminderNoticeKeys.WATCH),
                    )
                    IconAction(SlouchcatIcon.Close.vector, stringResource(R.string.common_close), onClick = onClose, modifier = Modifier.testTag(ReminderNoticeKeys.CLOSE))
                }
                if (okSwitches) {
                    Text(stringResource(R.string.live_tv_reminderHint), style = TvType.small, color = c.tx2, modifier = Modifier.testTag(ReminderNoticeKeys.HINT))
                }
            }
        }
    }
}

/** Test tags of the notice. */
object ReminderNoticeKeys {
    const val NOTICE = "live-reminder-notice"
    const val WATCH = "live-reminder-notice-watch"
    const val CLOSE = "live-reminder-notice-close"
    const val HINT = "live-reminder-notice-hint"
}

private const val MINUTE_MS = 60_000L
