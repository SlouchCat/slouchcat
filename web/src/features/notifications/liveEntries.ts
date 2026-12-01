import type { Notification } from '@slouchcat/api-client';
import type { TFunction } from 'i18next';
import { paths } from '@/app/paths';
import type { IconName } from '@/ui';
import { failText } from '@/features/live/recordings/format';

// The entries of the bell about live TV (contract 1.49.0, concept 28 stage 2, 14 LS-23, 07 3.11):
// a reminder that fires, a programme that moved (the reminder followed it, Z-3) and one that left
// the programme data (the reminder is dropped). Only what the entry says (`Notification.live`,
// written when it happened); the web decides nothing about it (rule 12). The bell is private to
// the profile and names title and channel always; the channels of the account do not (SM-56).
// Since contract 1.52.0 (stage 5, 11 11, LS-23) the entries about recordings lead to the recording
// (LS-09), its appointments (LS-11) or its warnings (LS-12); «Kontingent voll» of a profile to the
// primary profile leads to «Aufnahmen meiner Profile» (LS-14), «gelöscht» to the own recordings.
// «Deine PIN wurde vom Hauptprofil geändert» (E-28-63 (b)) has no target and no content. A deleted
// channel that cancelled appointments («Sender entfernt», eighth amendment to question 37) leads to
// the own recordings, where the cancelled appointments stand.

/** The kinds of the bell about reminders (stage 2). */
const REMINDER_KINDS = ['live_reminder', 'live_reminder_dropped'] as const;
/** The kinds of the bell about recordings (stage 5). */
const RECORDING_KINDS = [
  'live_recording_done',
  'live_recording_incomplete',
  'live_recording_failed',
  'live_recording_rejected',
  'live_quota_rejected_profile',
  'live_schedule_unclear',
  'live_schedule_conflict',
  'live_recording_deleted',
  'live_channel_gone',
] as const;

/** The kinds of the bell about live TV, and the replaced PIN of stage 5. */
export const LIVE_KINDS = [
  ...REMINDER_KINDS,
  'live_schedule_moved',
  ...RECORDING_KINDS,
  'profile_pin_changed',
] as const;
type LiveKind = (typeof LIVE_KINDS)[number];

export const isLiveKind = (kind: string): kind is LiveKind =>
  LIVE_KINDS.some((known) => known === kind);

/** The kinds this version knows; a newer server's kind is a general entry (08 O-1). */
const KNOWN_KINDS: readonly string[] = [
  'new_episode',
  'wish_available',
  'wish_season_available',
  'wish_approved',
  'wish_declined',
  'wish_failed',
  ...LIVE_KINDS,
];

export const isKnownKind = (kind: string): boolean => KNOWN_KINDS.includes(kind);

export interface LiveEntry {
  title: string;
  context: string;
  href: string;
  icon: IconName;
}

/**
 * An entry about a moved appointment of a recording, not a reminder: the server writes the lead time
 * and the reason `moved` into every moved reminder (stage 2), neither into a moved appointment.
 */
const isRecordingMove = (entry: Notification) =>
  entry.kind === 'live_schedule_moved' &&
  entry.live?.leadMinutes === undefined &&
  entry.live?.reason !== 'moved';

const recordingKinds: readonly string[] = RECORDING_KINDS;

type FailReason = Parameters<typeof failText>[1];

const clock = (ms: number, language: string) =>
  new Intl.DateTimeFormat(language, { hour: '2-digit', minute: '2-digit' }).format(ms);

const day = (ms: number) => {
  const date = new Date(ms);
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
};

/**
 * Title, context and target of an entry about live TV: a reminder tunes its channel (the
 * programme begins now or in a few minutes), a moved programme leads to the reminders (their new
 * time), a dropped one to the day of its channel. Undefined for the other kinds.
 */
export function liveEntry(
  t: TFunction,
  entry: Notification,
  language: string,
): LiveEntry | undefined {
  if (!isLiveKind(entry.kind)) return undefined;
  const live = entry.live;
  const values = {
    title: live?.title ?? t('notifications.live.programme'),
    time: live?.at !== undefined ? clock(live.at, language) : '',
    channel: live?.channelName ?? '',
  };
  const context = isRecordingMove(entry)
    ? t('notifications.live_schedule_moved_recording')
    : t(`notifications.${entry.kind}`);
  const icon: IconName =
    entry.kind === 'profile_pin_changed'
      ? 'lock'
      : recordingKinds.includes(entry.kind) || isRecordingMove(entry)
        ? 'record'
        : 'reminder';
  // The recording of the entry (`ref`), while the entry names one.
  const recording = live?.ref ? paths.liveRecording(live.ref) : paths.liveRecordings();
  const failed = { ...values, reason: failText(t, live?.reason as FailReason) };
  switch (entry.kind) {
    case 'live_reminder':
      return {
        title: t('notifications.live.startsAt', values),
        context,
        icon,
        href: live?.channelId !== undefined ? paths.liveWatch(live.channelId) : paths.liveReminders,
      };
    case 'live_schedule_moved':
      return isRecordingMove(entry)
        ? {
            title: t('notifications.live.recordingMoved', values),
            context,
            icon,
            href: paths.liveScheduled,
          }
        : {
            title: t('notifications.live.movedTo', values),
            context,
            icon,
            href: paths.liveReminders,
          };
    case 'live_recording_done':
      return {
        title: t('notifications.live.recordingDone', values),
        context,
        icon,
        href: recording,
      };
    case 'live_recording_incomplete':
      return {
        title: t('notifications.live.recordingIncomplete', values),
        context,
        icon,
        href: recording,
      };
    case 'live_recording_failed':
    case 'live_recording_rejected':
      return {
        title: t('notifications.live.recordingFailed', failed),
        context,
        icon,
        href: recording,
      };
    case 'live_quota_rejected_profile':
      return {
        title: live?.title
          ? t('notifications.live.quotaProfileTitled', {
              ...values,
              profile: live.profileName ?? '',
            })
          : t('notifications.live.quotaProfile', { profile: live?.profileName ?? '' }),
        context,
        icon,
        href: paths.liveRecordingProfiles,
      };
    case 'live_schedule_unclear':
      return {
        title: t('notifications.live.scheduleUnclear', values),
        context,
        icon,
        href: paths.liveScheduledWarnings,
      };
    case 'live_schedule_conflict':
      return {
        title: t('notifications.live.scheduleConflict', values),
        context,
        icon,
        href: paths.liveScheduledWarnings,
      };
    case 'live_recording_deleted':
      return {
        title: t('notifications.live.recordingDeleted', values),
        context,
        icon,
        href: paths.liveRecordings(),
      };
    case 'live_channel_gone':
      // A deleted channel cancelled appointments of the profile (eighth amendment to question 37).
      return {
        title: t('notifications.live.channelGone', {
          channel: values.channel,
          count: live?.count ?? 1,
        }),
        context,
        icon,
        href: paths.liveRecordings(),
      };
    case 'profile_pin_changed':
      return {
        title: t('notifications.live.pinChanged'),
        context,
        icon,
        href: paths.notifications,
      };
    case 'live_reminder_dropped':
      return {
        title: t('notifications.live.gone', values),
        context,
        icon,
        href:
          live?.channelId !== undefined
            ? paths.liveChannelProgramme(
                live.channelId,
                live.at !== undefined ? day(live.at) : undefined,
              )
            : paths.liveReminders,
      };
  }
}
