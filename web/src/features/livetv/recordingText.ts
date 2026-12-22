import type { TFunction } from 'i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { clockTime } from './programme';
import type { LiveRecording, LiveRecordingRule } from './queries';

// Words and sentences of the recordings (concept 32, 7.1, 8.4, 14.2): the client only translates
// what the server reports (states, reasons, flags); it decides nothing (rule 12).

/** 1 GB of a quota counts as 2^30 bytes (`LiveRecordingStorage.quotaBytes`). */
export const GIB = 2 ** 30;

/**
 * Bytes of the recordings as the quota counts them ("41,3 GB"): in units of 2^30 bytes, so a
 * quota of 50 GB reads as 50 GB and not as 53,7 GB. From 1000 GB on in TB of 2^40 bytes ("1,2 TB"),
 * so a big disk does not read as "2'000 GB" (design review B8/B9, H-9).
 */
export function formatRecordingBytes(bytes: number, locale: string): string {
  const gb = Math.max(0, bytes) / GIB;
  // Decided on the value as shown (one decimal): 999,96 GB reads «1 TB», not «1'000 GB» (N-6).
  const tb = Math.round(gb * 10) / 10 >= 1000;
  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: tb ? 'terabyte' : 'gigabyte',
    unitDisplay: 'short',
    maximumFractionDigits: 1,
  }).format(tb ? gb / 1024 : gb);
}

/** The title a recording shows: its match, else the programme, else the channel. */
export const recordingTitle = (recording: LiveRecording): string =>
  recording.metadata?.title ?? recording.programme?.title ?? recording.channelName;

/**
 * The sentence of a recording that waits or ended without being whole (7.1): the wait reason of
 * a waiting one, the reason of an incomplete, failed or cancelled one; null otherwise.
 */
export function recordingReason(t: TFunction, recording: LiveRecording): string | null {
  if (recording.state === 'waiting') {
    return recording.waitReason ? t(`liveTv.recordings.waitReason.${recording.waitReason}`) : null;
  }
  if (!['incomplete', 'failed', 'cancelled'].includes(recording.state)) return null;
  return recording.reason ? t(`liveTv.recordings.reason.${recording.reason}`) : null;
}

/** The hints a recording carries beside its state (14.4): file missing, programme lost, other mode. */
export function recordingHints(t: TFunction, recording: LiveRecording): string[] {
  const hints: string[] = [];
  if (recording.fileMissing) hints.push(t('liveTv.recordings.hint.fileMissing'));
  if (recording.programmeLost) hints.push(t('liveTv.recordings.hint.programmeLost'));
  if (recording.notRunHere) hints.push(t('liveTv.recordings.hint.notRunHere'));
  return hints;
}

/**
 * The next planned recordings of the area (14.2): waiting ones first, then by the start of their
 * window, at most `count`.
 */
export function nextUpcoming(items: readonly LiveRecording[], count: number): LiveRecording[] {
  return items
    .slice()
    .sort((a, b) => {
      const waiting = Number(b.state === 'waiting') - Number(a.state === 'waiting');
      return waiting || Date.parse(a.windowStart) - Date.parse(b.windowStart);
    })
    .slice(0, count);
}

const dayOf = (at: number) => {
  const date = new Date(at);
  return new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
};

/** «Heute», «Morgen» or the short date of `iso`, on the device's calendar. */
export function dayLabel(t: TFunction, iso: string, now: number, locale: string): string {
  const at = Date.parse(iso);
  const days = Math.round((dayOf(at) - dayOf(now)) / 86_400_000);
  if (days === 0) return t('liveTv.recordings.today');
  if (days === 1) return t('liveTv.recordings.tomorrow');
  return new Intl.DateTimeFormat(locale, {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
  }).format(new Date(at));
}

/** «Heute 21:00»: the day and the clock time of `iso`. */
export const dayAndTime = (t: TFunction, iso: string, now: number, locale: string): string =>
  `${dayLabel(t, iso, now, locale)} ${clockTime(Date.parse(iso), locale)}`;

/** The state word of a series rule (14.4): the first that applies, else «Aktiv». */
export function ruleState(rule: LiveRecordingRule): {
  key: 'active' | 'resting' | 'channelMissing' | 'limitReached' | 'notRunHere';
  tone: 'success' | 'warning' | 'neutral';
} {
  if (rule.notRunHere) return { key: 'notRunHere', tone: 'neutral' };
  if (rule.channelMissing) return { key: 'channelMissing', tone: 'warning' };
  if (rule.limitReached) return { key: 'limitReached', tone: 'warning' };
  if (rule.resting) return { key: 'resting', tone: 'neutral' };
  return { key: 'active', tone: 'success' };
}

/** Whole minutes from `from` to `to` (ISO or epoch ms), never below 0. */
export const minutesBetween = (from: string | number, to: string | number): number => {
  const start = typeof from === 'string' ? Date.parse(from) : from;
  const end = typeof to === 'string' ? Date.parse(to) : to;
  return Math.max(0, Math.round((end - start) / 60_000));
};

/**
 * The next instant the recordings change by themselves as far as the lists know: the earliest end
 * of a window of a running recording, the earliest start of a window of a planned one; only those
 * after `now` (one already passed would read again and again). Undefined when none is known.
 */
export function nextRecordingBoundary(
  running: readonly Pick<LiveRecording, 'windowEnd'>[],
  upcoming: readonly Pick<LiveRecording, 'windowStart'>[],
  now: number,
): number | undefined {
  let next: number | undefined;
  const take = (iso: string) => {
    const at = Date.parse(iso);
    if (Number.isFinite(at) && at > now && (next === undefined || at < next)) next = at;
  };
  for (const recording of running) take(recording.windowEnd);
  for (const recording of upcoming) take(recording.windowStart);
  return next;
}

/**
 * The sentence for a failed change of a recording or a rule. 409 `sandbox` (17.2): a recording or
 * rule of the other mode, which this server never changes; a deletion says that the test mode
 * deletes nothing (`#web/loeschen-testbetrieb`). Everything else as the server's problem says.
 */
export function recordingProblem(
  t: TFunction,
  error: unknown,
  subject: 'recording' | 'rule' | 'delete',
): string {
  if (isApiError(error, 409) && error.code === 'sandbox') {
    return t(`liveTv.recordings.sandbox.${subject}`);
  }
  return problemMessage(t, error);
}
