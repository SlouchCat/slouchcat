package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveReminder
import com.slouchcat.core.api.generated.models.LiveReminderState
import com.slouchcat.core.media.data.LiveRepository
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import okhttp3.HttpUrl

/*
 * «Erinnern im Moment selbst» of both apps (concept 28 `14` 3.13): while the app is open, a reminder
 * that is due shows over every page (the phone a band at the top, the TV a notice at the bottom
 * right). The entry in the bell and the message on the channels of the account come from the server
 * as before. The apps read the open reminders of the profile (`listLiveReminders`) when they come to
 * the front, when the bell changes and every [LiveReminderWatch.REFRESH_MS]; only on a server with
 * the guide.
 */

/** The reminder whose time has come and whose programme has not been missed, the latest first; `null` for none. */
fun dueReminder(reminders: List<LiveReminder>, now: Long, dismissed: Set<String>): LiveReminder? =
    reminders.filter { r ->
        r.id !in dismissed &&
            (r.state == LiveReminderState.PLANNED || r.state == LiveReminderState.SENT) &&
            r.remindAt <= now &&
            // A reminder counts as missed 10 minutes after the start (`09` 10.4): then the notice goes too.
            now < r.programme.start + LiveReminderWatch.MISSED_AFTER_MS
    }.maxByOrNull { it.remindAt }

/** The open reminders of the profile for the notice, and the ones closed in this session. */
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
        const val MISSED_AFTER_MS = 10 * 60_000L
    }
}
