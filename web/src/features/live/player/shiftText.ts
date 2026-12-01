import type { TFunction } from 'i18next';
import { formatPlayerTime } from '@/lib/format';

// How the live player writes and speaks a time behind live (14 sections 4.6 to 4.8).

// The nearest second: a jump back of ten seconds reads 0:10, also when it landed at 9.9.
const nearest = (ms: number) => Math.round(ms / 1000);

/** «12:30», «1:02:05». */
export const shownOffset = (ms: number): string =>
  formatPlayerTime(nearest(ms) * 1000, nearest(ms) * 1000);

/** «12 Minuten 30 Sekunden»; at least a second. */
export function spokenOffset(t: TFunction, ms: number): string {
  const total = Math.max(1, nearest(ms));
  const minutes = Math.floor(total / 60);
  const seconds = total % 60;
  return [
    minutes > 0 && t('radio.player.shift.minutes', { count: minutes }),
    seconds > 0 && t('radio.player.shift.seconds', { count: seconds }),
  ]
    .filter(Boolean)
    .join(' ');
}

/** «12 Minuten» for the question before a switch: whole minutes from one minute on. */
export const roughOffset = (t: TFunction, ms: number): string =>
  nearest(ms) < 60
    ? spokenOffset(t, ms)
    : t('radio.player.shift.minutes', { count: Math.floor(nearest(ms) / 60) });

/**
 * The distance of a pause, which grows by itself: tens of seconds, then whole minutes, so a screen
 * reader on the bar does not speak every second of it.
 */
export function growingOffset(t: TFunction, ms: number): string {
  const step = nearest(ms) < 60 ? 10 : 60;
  return spokenOffset(t, Math.floor(nearest(ms) / step) * step * 1000);
}

/** The longest time shift in a few letters: «30 Min.», «2 Std.». */
export function shortDuration(minutes: number, language: string): string {
  const hours = minutes % 60 === 0;
  return new Intl.NumberFormat(language, {
    style: 'unit',
    unit: hours ? 'hour' : 'minute',
    unitDisplay: 'short',
  }).format(hours ? minutes / 60 : minutes);
}
