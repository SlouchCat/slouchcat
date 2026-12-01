import type { TFunction } from 'i18next';
import { formatBytes } from '@/lib/format';
import { clockOf, MINUTE } from '../time';
import {
  isRunningState,
  type LiveRecordingBrief,
  type LiveRecordingGap,
  type LiveRecordingState,
  type LiveWarning,
} from './api';

// Texts of the recordings (concept 28, 14 sections 3.8 to 3.14, 5; 11 3.6, 4.1): states and
// reasons in plain words, the retention, the gaps in words and the warnings. Nothing here decides
// what a profile may do; that comes from the server (`actions`, rule 12).

/** «5,8 GB» in the language of the app. */
export const gb = (bytes: number, language: string) => formatBytes(bytes, language);

/** «Fr., 4.12.» of a moment. */
export const shortDate = (ms: number, language: string) =>
  new Intl.DateTimeFormat(language, { weekday: 'short', day: 'numeric', month: 'numeric' }).format(
    ms,
  );

/**
 * «Di., 2.12., 20:05» of an appointment: a fixed date with the weekday and the time, never «Morgen»,
 * so a sentence such as «Aufnahme … am {{when}} nicht machen?» reads in every language.
 */
export const appointmentWhen = (ms: number, language: string) =>
  `${shortDate(ms, language)}, ${clockOf(ms, language)}`;

/** «Freitag, 4. Dezember 2026» of a moment. */
export const longDate = (ms: number, language: string) =>
  new Intl.DateTimeFormat(language, { dateStyle: 'full' }).format(ms);

/** «20:15–21:45» of the core of a recording; «ab 20:15» without an end («bis ich stoppe»). */
export function coreRange(
  t: TFunction,
  row: Pick<LiveRecordingBrief, 'start' | 'end'>,
  language: string,
) {
  return row.end === undefined
    ? t('live.recordings.from', { time: clockOf(row.start, language) })
    : t('live.epg.range', { from: clockOf(row.start, language), to: clockOf(row.end, language) });
}

/** The length of the core (the programme), or of what was written so far while it runs. */
export function coreMinutes(row: Pick<LiveRecordingBrief, 'start' | 'end'>, now: number): number {
  const end = row.end === undefined ? now : Math.min(row.end, Math.max(now, row.start));
  return Math.max(0, Math.round((end - row.start) / MINUTE));
}

/**
 * «102 Min.» of minutes, as the guide and the details of live TV write a length (live.epg.duration;
 * review N3: not «1 h 42 min» beside «90 Min.»).
 */
export const duration = (t: TFunction, minutes: number) =>
  t('live.epg.duration', { minutes: Math.round(minutes) });

/** The word of a state (LS-08 filter, LS-09 badge, LS-11 column). */
export function stateWord(t: TFunction, state: LiveRecordingState): string {
  switch (state) {
    case 'scheduled':
      return t('live.recordings.state.scheduled');
    case 'suspended':
      return t('live.recordings.state.suspended');
    case 'waiting':
      return t('live.recordings.state.waiting');
    case 'recording':
    case 'recording_gap':
      return t('live.recordings.state.recording');
    case 'completed':
      return t('live.recordings.state.completed');
    case 'incomplete':
      return t('live.recordings.state.incomplete');
    case 'failed':
      return t('live.recordings.state.failed');
    case 'cancelled':
      return t('live.recordings.state.cancelled');
  }
}

/** Why a recording failed, in plain words (14 3.8, 11 3.6). */
export function failText(t: TFunction, reason: LiveRecordingBrief['failReason']): string {
  switch (reason) {
    case 'quota_full':
      return t('live.recordings.fail.quota_full');
    case 'server_busy':
      return t('live.recordings.fail.server_busy');
    case 'channel_unavailable':
      return t('live.recordings.fail.channel_unavailable');
    case 'source_unreachable':
      return t('live.recordings.fail.source_unreachable');
    case 'source_rejected':
      return t('live.recordings.fail.source_rejected');
    case 'source_encrypted':
      return t('live.recordings.fail.source_encrypted');
    case 'storage_full':
      return t('live.recordings.fail.storage_full');
    case 'storage_missing':
      return t('live.recordings.fail.storage_missing');
    case 'server_not_running':
      return t('live.recordings.fail.server_not_running');
    default:
      return t('live.recordings.fail.unknown');
  }
}

/** Why a recording was cancelled («abgebrochen, Recht entzogen»). */
export function cancelText(t: TFunction, reason: LiveRecordingBrief['cancelReason']): string {
  switch (reason) {
    case 'right_revoked':
      return t('live.recordings.cancel.right_revoked');
    case 'channel_deleted':
      return t('live.recordings.cancel.channel_deleted');
    case 'merged':
      return t('live.recordings.cancel.merged');
    default:
      return t('live.recordings.cancel.profile');
  }
}

/** Why a gap is there (11 5.5, `07` 3.9). */
export function gapReason(t: TFunction, reason: LiveRecordingGap['reason']): string {
  return t(`live.recordings.gapReason.${reason}`);
}

/**
 * The gaps in words (14 3.9): «Unvollständig: 2 Lücken, zusammen 6 Minuten.» and when each was
 * with its reason. A gap that still runs counts until `now`.
 */
export function gapsText(
  t: TFunction,
  gaps: readonly LiveRecordingGap[],
  now: number,
  language: string,
): { summary: string; details: string[] } {
  const minutes = Math.max(
    1,
    Math.round(gaps.reduce((sum, gap) => sum + ((gap.to ?? now) - gap.from), 0) / MINUTE),
  );
  return {
    summary: t('live.recordings.gaps', { count: gaps.length, minutes }),
    details: gaps.map((gap) =>
      gap.to === undefined
        ? t('live.recordings.gapOpen', {
            from: clockOf(gap.from, language),
            reason: gapReason(t, gap.reason),
          })
        : t('live.recordings.gapAt', {
            from: clockOf(gap.from, language),
            to: clockOf(gap.to, language),
            reason: gapReason(t, gap.reason),
          }),
    ),
  };
}

/**
 * The retention line of a card and of LS-09 (14 3.8): «Wird am 27.12. gelöscht», «Behalten, bis du
 * löschst» or, for a recording of a rule with an N, «Behalte die letzten 10 Folgen». The mode comes
 * from the server: `kept` before `days` before `keep_last` (Z-12).
 */
export function retentionText(
  t: TFunction,
  retention: LiveRecordingBrief['retention'],
  language: string,
): string {
  if (retention.mode === 'days' && retention.deleteAt !== undefined) {
    return t('live.recordings.retention.deleteAt', {
      date: new Intl.DateTimeFormat(language, { day: 'numeric', month: 'numeric' }).format(
        retention.deleteAt,
      ),
    });
  }
  if (retention.mode === 'days' && retention.days !== undefined) {
    return t('live.recordings.retention.days', { count: retention.days });
  }
  if (retention.mode === 'kept') return t('live.recordings.retention.kept');
  if (retention.mode === 'keep_last' && retention.keepLast !== undefined) {
    return t('live.recordings.retention.keepLast', { count: retention.keepLast });
  }
  return t('live.recordings.retention.unlimited');
}

/** The tones of `Chip` a badge of a recording uses. */
type ChipTone = 'warning' | 'danger';

/** The tone and word of the badge of a card or a row. */
export function stateBadge(
  t: TFunction,
  row: Pick<LiveRecordingBrief, 'state' | 'cancelReason' | 'filesMissing'>,
): { tone: ChipTone; text: string } | undefined {
  if (row.filesMissing) return { tone: 'danger', text: t('live.recordings.filesMissing') };
  if (isRunningState(row.state)) return { tone: 'danger', text: stateWord(t, row.state) };
  if (row.state === 'incomplete') return { tone: 'warning', text: stateWord(t, row.state) };
  if (row.state === 'failed') return { tone: 'danger', text: stateWord(t, row.state) };
  if (row.state === 'cancelled') {
    return {
      tone: 'warning',
      text: t('live.recordings.cancelledBecause', { reason: cancelText(t, row.cancelReason) }),
    };
  }
  return undefined;
}

/** The word of the kind of a recording (LS-11 «Art», LS-09 «Herkunft»). */
export const kindWord = (t: TFunction, kind: LiveRecordingBrief['kind']) =>
  t(`live.recordings.kind.${kind}`);

/** A title of a row with its subtitle: «Ein starkes Team · «Tödliche Ernte»». */
export const fullTitle = (t: TFunction, row: Pick<LiveRecordingBrief, 'title' | 'subtitle'>) =>
  row.subtitle
    ? t('live.recordings.titleWithSubtitle', { title: row.title, subtitle: row.subtitle })
    : row.title;

/** What a warning means, in the words of LS-12 (14 3.12, 11 4.1). */
export function warningText(
  t: TFunction,
  warning: LiveWarning,
  row: Pick<LiveRecordingBrief, 'title' | 'channelName' | 'start' | 'end' | 'adjustedFrom'>,
  language: string,
  other?: Pick<LiveRecordingBrief, 'title' | 'channelName' | 'start' | 'end'>,
): string {
  switch (warning.kind) {
    case 'quota':
      return warning.freeBytes !== undefined && warning.neededBytes !== undefined
        ? t('live.recordings.warning.quotaBytes', {
            free: gb(warning.freeBytes, language),
            needed: gb(warning.neededBytes, language),
          })
        : t('live.recordings.warning.quota');
    case 'storage':
      return t('live.recordings.warning.storage');
    case 'server_busy':
      return t('live.recordings.warning.server_busy');
    case 'channel_gone':
      return t('live.recordings.warning.channel_gone', { channel: row.channelName });
    case 'programme_gone':
      return t('live.recordings.warning.programme_gone', {
        title: row.title,
        channel: row.channelName,
        date: shortDate(row.start, language),
      });
    case 'single_stream':
      return t('live.recordings.warning.single_stream');
    case 'overlap':
      return other
        ? t('live.recordings.warning.overlapWith', {
            title: row.title,
            other: other.title,
            otherRange: coreRange(t, other, language),
          })
        : t('live.recordings.warning.overlap', { title: row.title });
    case 'duplicate':
      return other
        ? t('live.recordings.warning.duplicateWith', {
            title: row.title,
            when: `${shortDate(other.start, language)} ${clockOf(other.start, language)}`,
            channel: other.channelName,
          })
        : t('live.recordings.warning.duplicate', { title: row.title });
    case 'time_changed':
      return row.adjustedFrom !== undefined
        ? t('live.recordings.warning.time_changedFrom', {
            range: coreRange(t, row, language),
            before: clockOf(row.adjustedFrom, language),
          })
        : t('live.recordings.warning.time_changed', { range: coreRange(t, row, language) });
    case 'dst_gap':
      return t('live.recordings.warning.dst_gap', { range: coreRange(t, row, language) });
  }
}

/** The heading word of a warning card (LS-12 «Art»). */
export const warningKind = (t: TFunction, kind: LiveWarning['kind']) =>
  t(`live.recordings.warningKind.${kind}`);

/** The notes a profile can hide with «OK» (`acknowledge`); conflicts stay until they are gone. */
export const NOTE_KINDS: readonly LiveWarning['kind'][] = [
  'overlap',
  'duplicate',
  'time_changed',
  'dst_gap',
];
