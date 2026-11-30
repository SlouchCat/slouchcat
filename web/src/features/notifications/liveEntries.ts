import type { Notification } from '@slouchcat/api-client';
import type { TFunction } from 'i18next';
import { paths } from '@/app/paths';

// The entries of the bell about live TV (contract 1.49.0, concept 28 stage 2, 14 LS-23, 07 3.11):
// a reminder that fires, a programme that moved (the reminder followed it, Z-3) and one that left
// the programme data (the reminder is dropped). Only what the entry says (`Notification.live`,
// written when it happened); the web decides nothing about it (rule 12). The bell is private to
// the profile and names title and channel always; the channels of the account do not (SM-56).

/** The kinds of the bell about live TV. */
export const LIVE_KINDS = [
  'live_reminder',
  'live_reminder_dropped',
  'live_schedule_moved',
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
}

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
  const context = t(`notifications.${entry.kind}`);
  switch (entry.kind) {
    case 'live_reminder':
      return {
        title: t('notifications.live.startsAt', values),
        context,
        href: live?.channelId !== undefined ? paths.liveWatch(live.channelId) : paths.liveReminders,
      };
    case 'live_schedule_moved':
      return { title: t('notifications.live.movedTo', values), context, href: paths.liveReminders };
    case 'live_reminder_dropped':
      return {
        title: t('notifications.live.gone', values),
        context,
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
