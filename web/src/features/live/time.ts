import type { TFunction } from 'i18next';

// Days and times of the programme guide in the time zone of the device (concept 28, 14 section
// 4.4): the server cuts nothing but the day of a channel's programme (`tz`); the guide asks for
// windows in Unix milliseconds.

export const MINUTE = 60_000;
export const HOUR = 60 * MINUTE;

const pad = (value: number) => String(value).padStart(2, '0');

/** `YYYY-MM-DD` of a moment in the time zone of the device. */
export function localDay(ms: number): string {
  const date = new Date(ms);
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** Local midnight of a day (`YYYY-MM-DD`). */
export function dayStart(day: string): number {
  const [year, month, date] = day.split('-').map(Number) as [number, number, number];
  return new Date(year, month - 1, date).getTime();
}

/** The day `count` days after `day` (calendar days, so a change of summer time does not count). */
export function addDays(day: string, count: number): string {
  const [year, month, date] = day.split('-').map(Number) as [number, number, number];
  return localDay(new Date(year, month - 1, date + count).getTime());
}

/** The moment of a time of the day (`HH:MM`) on a day, in the time zone of the device. */
export function atTime(day: string, time: string): number {
  const [year, month, date] = day.split('-').map(Number) as [number, number, number];
  const [hours, minutes] = time.split(':').map(Number) as [number, number];
  return new Date(year, month - 1, date, hours, minutes).getTime();
}

/** `HH:MM` of a moment. */
export function timeOfDay(ms: number): string {
  const date = new Date(ms);
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** The IANA time zone of the device (`tz` of the contract). */
export const deviceTimeZone = (): string => Intl.DateTimeFormat().resolvedOptions().timeZone;

/** «20:15» in the language of the app. */
export const clockOf = (ms: number, language: string): string =>
  new Intl.DateTimeFormat(language, { hour: '2-digit', minute: '2-digit' }).format(ms);

/** «Heute», «Morgen» or a short weekday with the date («Mo., 30.11.»). */
export function dayLabel(t: TFunction, day: string, today: string, language: string): string {
  if (day === today) return t('live.guide.today');
  if (day === addDays(today, 1)) return t('live.guide.tomorrow');
  return new Intl.DateTimeFormat(language, {
    weekday: 'short',
    day: 'numeric',
    month: 'numeric',
  }).format(dayStart(day));
}

/** «20:10–22:00», or «20:10 · Ende unbekannt» without an end. */
export function rangeOf(t: TFunction, start: number, stop: number | undefined, language: string) {
  return stop === undefined
    ? `${clockOf(start, language)} · ${t('live.epg.endUnknown')}`
    : t('live.epg.range', { from: clockOf(start, language), to: clockOf(stop, language) });
}

/** How far a running programme is, 0 … 100; undefined without an end. */
export function progressOf(start: number, stop: number | undefined, now: number) {
  if (stop === undefined || stop <= start) return undefined;
  return Math.min(100, Math.max(0, ((now - start) / (stop - start)) * 100));
}

/** Whether a programme runs at `now`. */
export const isRunning = (start: number, stop: number | undefined, now: number) =>
  start <= now && (stop === undefined || now < stop);
