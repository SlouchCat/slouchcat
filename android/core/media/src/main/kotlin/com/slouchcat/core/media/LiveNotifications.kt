package com.slouchcat.core.media

import com.slouchcat.core.api.generated.models.Notification

/*
 * The entries of the bell about live TV (contract 1.49.0, concept 28 `14` LS-23, `07` 3.11): a
 * reminder that fires, one that was dropped because its programme left the programme data, and a
 * programme that moved. Only what the entry says (`Notification.live`, written when it happened);
 * the app decides nothing about it (rule 12).
 */

/** What an entry of the bell is, as the apps draw it. */
enum class InboxKind {
    /** A new episode on the watchlist. */
    Episode,

    /** What became of a wish (`aboutWish`). */
    Wish,

    /** «Tatort um 20:05 auf Testsender 1»: a reminder fired. */
    LiveReminder,

    /** «Erinnerung entfällt»: the programme left the programme data. */
    LiveReminderDropped,

    /** «Sendung verschoben»: the reminder followed the programme to its new start. */
    LiveScheduleMoved,

    /**
     * A kind of a newer server than this app (`UNKNOWN_DEFAULT_OPEN_API`, `08` O-1): a general
     * entry without a target, never a crash and never another kind's text.
     */
    Other,
}

val Notification.inboxKind: InboxKind
    get() = when (kind) {
        Notification.Kind.NEW_EPISODE -> InboxKind.Episode
        Notification.Kind.WISH_AVAILABLE, Notification.Kind.WISH_SEASON_AVAILABLE, Notification.Kind.WISH_APPROVED,
        Notification.Kind.WISH_DECLINED, Notification.Kind.WISH_FAILED,
        -> InboxKind.Wish
        Notification.Kind.LIVE_REMINDER -> InboxKind.LiveReminder
        Notification.Kind.LIVE_REMINDER_DROPPED -> InboxKind.LiveReminderDropped
        Notification.Kind.LIVE_SCHEDULE_MOVED -> InboxKind.LiveScheduleMoved
        // The kinds of the recordings and the replaced PIN (contract 1.52.0): a general entry
        // without a target, as an app before 1.52.0 shows them.
        Notification.Kind.LIVE_RECORDING_DONE, Notification.Kind.LIVE_RECORDING_INCOMPLETE,
        Notification.Kind.LIVE_RECORDING_FAILED, Notification.Kind.LIVE_RECORDING_REJECTED,
        Notification.Kind.LIVE_QUOTA_REJECTED_PROFILE, Notification.Kind.LIVE_SCHEDULE_UNCLEAR,
        Notification.Kind.LIVE_SCHEDULE_CONFLICT, Notification.Kind.LIVE_RECORDING_DELETED,
        Notification.Kind.PROFILE_PIN_CHANGED,
        Notification.Kind.UNKNOWN_DEFAULT_OPEN_API,
        -> InboxKind.Other
    }

/** Where an entry about live TV leads; `null` for the other kinds (their [target]). */
sealed interface LiveInboxTarget {
    /** A reminder fired: its channel, to switch on (the programme begins now or in a few minutes). */
    data class Channel(val channelId: Long) : LiveInboxTarget

    /** A moved programme: the reminders (LS-13) show the new time. */
    data object Reminders : LiveInboxTarget

    /** The programme is gone (or the entry names no channel): the entry is information only. */
    data object None : LiveInboxTarget
}

fun Notification.liveTarget(): LiveInboxTarget? = when (inboxKind) {
    InboxKind.LiveReminder -> live?.channelId?.let { LiveInboxTarget.Channel(it) } ?: LiveInboxTarget.None
    InboxKind.LiveScheduleMoved -> LiveInboxTarget.Reminders
    InboxKind.LiveReminderDropped, InboxKind.Other -> LiveInboxTarget.None
    InboxKind.Episode, InboxKind.Wish -> null
}
