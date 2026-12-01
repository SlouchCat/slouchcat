package com.slouchcat.core.media

import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.Notification

/*
 * The entries of the bell about live TV (contract 1.49.0, concept 28 `14` LS-23, `07` 3.11): a
 * reminder that fires, one that was dropped because its programme left the programme data, and a
 * programme that moved. Since contract 1.52.0 (stage 5, `11` 11) the entries about recordings and
 * the replaced PIN: they lead to the recording (LS-09), its appointments (LS-11), its warnings
 * (LS-12), «Aufnahmen meiner Profile» (LS-14) or the own recordings (LS-08), as the web does
 * (`features/notifications/liveEntries.ts`). Only what the entry says (`Notification.live`, written
 * when it happened); the app decides nothing about it (rule 12).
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

    /** «Aufnahme verschoben»: an appointment of a recording followed its programme (`live_schedule_moved` without lead and reason). */
    LiveRecordingMoved,

    /** «Aufnahme fertig». */
    LiveRecordingDone,

    /** «Aufnahme unvollständig». */
    LiveRecordingIncomplete,

    /** «Aufnahme fehlgeschlagen», with the reason in `live.reason`. */
    LiveRecordingFailed,

    /** «Nicht aufgenommen» (refused at its start), with the reason in `live.reason`. */
    LiveRecordingRejected,

    /** «Kontingent voll»: a recording of the profile `live.profileName` was refused (to the primary profile). */
    LiveQuotaRejectedProfile,

    /** «Termin nicht eindeutig»: the programme changed and the appointment needs a choice (LS-12). */
    LiveScheduleUnclear,

    /** «Konflikt bei einem Termin» (LS-12). */
    LiveScheduleConflict,

    /** «Aufnahme gelöscht»: the primary profile deleted a recording of this profile. */
    LiveRecordingDeleted,

    /** «Deine PIN wurde vom Hauptprofil geändert» (E-28-63 (b)): no target, no content. */
    ProfilePinChanged,

    /**
     * «Sender entfernt»: a deleted channel cancelled `live.count` appointments of the profile (eighth
     * amendment to question 37); leads to the recordings.
     */
    LiveChannelGone,

    /**
     * A kind of a newer server than this app (`UNKNOWN_DEFAULT_OPEN_API`, `08` O-1): a general
     * entry without a target, never a crash and never another kind's text.
     */
    Other,
}

/** The kinds about recordings (and the moved appointment), drawn with the record symbol. */
val InboxKind.isRecording: Boolean
    get() = when (this) {
        InboxKind.LiveRecordingMoved, InboxKind.LiveRecordingDone, InboxKind.LiveRecordingIncomplete,
        InboxKind.LiveRecordingFailed, InboxKind.LiveRecordingRejected, InboxKind.LiveQuotaRejectedProfile,
        InboxKind.LiveScheduleUnclear, InboxKind.LiveScheduleConflict, InboxKind.LiveRecordingDeleted, InboxKind.LiveChannelGone,
        -> true
        else -> false
    }

/**
 * A moved appointment of a recording, not a reminder: the server writes the lead time and the
 * reason `moved` into every moved reminder (stage 2), neither into a moved appointment.
 */
private val Notification.isRecordingMove: Boolean
    get() = kind == Notification.Kind.LIVE_SCHEDULE_MOVED && live?.leadMinutes == null && live?.reason != "moved"

val Notification.inboxKind: InboxKind
    get() = when (kind) {
        Notification.Kind.NEW_EPISODE -> InboxKind.Episode
        Notification.Kind.WISH_AVAILABLE, Notification.Kind.WISH_SEASON_AVAILABLE, Notification.Kind.WISH_APPROVED,
        Notification.Kind.WISH_DECLINED, Notification.Kind.WISH_FAILED,
        -> InboxKind.Wish
        Notification.Kind.LIVE_REMINDER -> InboxKind.LiveReminder
        Notification.Kind.LIVE_REMINDER_DROPPED -> InboxKind.LiveReminderDropped
        Notification.Kind.LIVE_SCHEDULE_MOVED -> if (isRecordingMove) InboxKind.LiveRecordingMoved else InboxKind.LiveScheduleMoved
        Notification.Kind.LIVE_RECORDING_DONE -> InboxKind.LiveRecordingDone
        Notification.Kind.LIVE_RECORDING_INCOMPLETE -> InboxKind.LiveRecordingIncomplete
        Notification.Kind.LIVE_RECORDING_FAILED -> InboxKind.LiveRecordingFailed
        Notification.Kind.LIVE_RECORDING_REJECTED -> InboxKind.LiveRecordingRejected
        Notification.Kind.LIVE_QUOTA_REJECTED_PROFILE -> InboxKind.LiveQuotaRejectedProfile
        Notification.Kind.LIVE_SCHEDULE_UNCLEAR -> InboxKind.LiveScheduleUnclear
        Notification.Kind.LIVE_SCHEDULE_CONFLICT -> InboxKind.LiveScheduleConflict
        Notification.Kind.LIVE_RECORDING_DELETED -> InboxKind.LiveRecordingDeleted
        Notification.Kind.PROFILE_PIN_CHANGED -> InboxKind.ProfilePinChanged
        Notification.Kind.LIVE_CHANNEL_GONE -> InboxKind.LiveChannelGone
        Notification.Kind.UNKNOWN_DEFAULT_OPEN_API -> InboxKind.Other
    }

/**
 * Why a recording of a `live_recording_failed`/`_rejected` entry failed, as the contract names it
 * (`live.reason`); `null` for no reason, [LiveRecordingBrief.FailReason.UNKNOWN_DEFAULT_OPEN_API] for
 * one of a newer server (the plain «Nicht aufgenommen.»).
 */
val Notification.liveFailReason: LiveRecordingBrief.FailReason?
    get() = live?.reason?.let { code ->
        LiveRecordingBrief.FailReason.entries.firstOrNull { it.value == code } ?: LiveRecordingBrief.FailReason.UNKNOWN_DEFAULT_OPEN_API
    }

/** Where an entry about live TV leads; `null` for the other kinds (their [target]). */
sealed interface LiveInboxTarget {
    /** A reminder fired: its channel, to switch on (the programme begins now or in a few minutes). */
    data class Channel(val channelId: Long) : LiveInboxTarget

    /** A moved programme: the reminders (LS-13) show the new time. */
    data object Reminders : LiveInboxTarget

    /** One recording (LS-09): done, incomplete, failed or refused. */
    data class Recording(val recordingId: String) : LiveInboxTarget

    /** The own recordings (LS-08): a recording deleted by the primary profile, a channel that took appointments with it, or one without its id. */
    data object Recordings : LiveInboxTarget

    /** The appointments (LS-11): an appointment of a recording moved with its programme. */
    data object Scheduled : LiveInboxTarget

    /** The warnings (LS-12): an appointment that is unclear or in conflict. */
    data object Warnings : LiveInboxTarget

    /** «Aufnahmen meiner Profile» (LS-14): a recording of a profile was refused (quota). */
    data object ProfileRecordings : LiveInboxTarget

    /** The programme is gone, the PIN was replaced, or the entry names no channel: the entry is information only. */
    data object None : LiveInboxTarget
}

fun Notification.liveTarget(): LiveInboxTarget? = when (inboxKind) {
    InboxKind.LiveReminder -> live?.channelId?.let { LiveInboxTarget.Channel(it) } ?: LiveInboxTarget.None
    InboxKind.LiveScheduleMoved -> LiveInboxTarget.Reminders
    InboxKind.LiveRecordingDone, InboxKind.LiveRecordingIncomplete, InboxKind.LiveRecordingFailed, InboxKind.LiveRecordingRejected,
    -> live?.ref?.takeIf { it.isNotEmpty() }?.let { LiveInboxTarget.Recording(it) } ?: LiveInboxTarget.Recordings
    InboxKind.LiveRecordingDeleted, InboxKind.LiveChannelGone -> LiveInboxTarget.Recordings
    InboxKind.LiveRecordingMoved -> LiveInboxTarget.Scheduled
    InboxKind.LiveScheduleUnclear, InboxKind.LiveScheduleConflict -> LiveInboxTarget.Warnings
    InboxKind.LiveQuotaRejectedProfile -> LiveInboxTarget.ProfileRecordings
    InboxKind.LiveReminderDropped, InboxKind.ProfilePinChanged, InboxKind.Other -> LiveInboxTarget.None
    InboxKind.Episode, InboxKind.Wish -> null
}
