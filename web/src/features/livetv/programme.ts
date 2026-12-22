import type { components } from '@slouchcat/api-client';

// Programme data for viewers (concept 31, 11.5 and 13; contract 1.59.0): now and next of a
// channel, its progress, and the time axis of the guide in half hours. The server stores and
// answers UTC; the browser shows its own time zone, so summer and winter time need no special
// case (13.2, K31-F-43). Every function takes the zone, so the tests can fix it; the pages leave
// it out and get the browser's.

export type LiveProgrammeBrief = components['schemas']['LiveProgrammeBrief'];
export type LiveProgramme = components['schemas']['LiveProgramme'];

export const MINUTE_MS = 60_000;
export const HALF_HOUR_MS = 30 * MINUTE_MS;
export const HOUR_MS = 60 * MINUTE_MS;

const ms = (iso: string) => Date.parse(iso);

/** The minutes and seconds of an instant on the clock of `timeZone` (undefined: the browser's). */
function clockParts(at: number, timeZone: string | undefined) {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    hourCycle: 'h23',
    minute: 'numeric',
    second: 'numeric',
  }).formatToParts(at);
  const value = (type: string) => Number(parts.find((part) => part.type === type)?.value ?? 0);
  return { minute: value('minute'), second: value('second') };
}

/**
 * The start of the half hour `at` lies in, on the local clock: 20:47 gives 20:30. Zones a quarter
 * hour off (Kathmandu, +5:45) start on their own :00 and :30, not on those of UTC.
 */
export function halfHourStart(at: number, timeZone?: string): number {
  const { minute, second } = clockParts(at, timeZone);
  return at - ((minute % 30) * 60 + second) * 1000 - (((at % 1000) + 1000) % 1000);
}

/** The columns of the guide: every half hour from `from` for `hours` hours. */
export function halfHours(from: number, hours: number): number[] {
  return Array.from({ length: hours * 2 }, (_, index) => from + index * HALF_HOUR_MS);
}

/** The format of «20:15», for many times at once. */
export const clockFormat = (locale: string, timeZone?: string) =>
  new Intl.DateTimeFormat(locale, { timeZone, hour: '2-digit', minute: '2-digit' });

/** «20:15» on the local clock. */
export const clockTime = (at: number, locale: string, timeZone?: string): string =>
  clockFormat(locale, timeZone).format(at);

/** The format of a calendar day as `2026-12-23`, to tell days apart. */
const calendarFormat = (timeZone?: string) =>
  new Intl.DateTimeFormat('en-CA', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  });

/** The local calendar day of an instant, `2026-12-23`. */
export const dayOf = (at: number, timeZone?: string): string => calendarFormat(timeZone).format(at);

/** «Mi». */
export const weekdayOf = (at: number, locale: string, timeZone?: string): string =>
  new Intl.DateTimeFormat(locale, { timeZone, weekday: 'short' }).format(at);

/** «Mi 23.12.»: weekday and date of an instant, in the order the language writes a date. */
export function weekdayAndDate(at: number, locale: string, timeZone?: string): string {
  const date = new Intl.DateTimeFormat(locale, { timeZone, day: 'numeric', month: 'numeric' });
  return `${weekdayOf(at, locale, timeZone)} ${date.format(at)}`;
}

/** A label of the time axis: the clock time, and the day where a new day starts. */
export interface ColumnLabel {
  at: number;
  time: string;
  day?: string;
}

/**
 * The labels of the guide's columns. A clock change shows as it happens: in autumn 02:00 and 02:30
 * come twice, in spring 02:00 and 02:30 are left out. The first column carries the weekday, the
 * first one of each new day weekday and date (E-M25).
 */
export function columnLabels(starts: readonly number[], locale: string, timeZone?: string) {
  // One format for all columns: a week has more than three hundred.
  const clock = clockFormat(locale, timeZone);
  const calendar = calendarFormat(timeZone);
  let before: string | undefined;
  return starts.map((at): ColumnLabel => {
    const day = calendar.format(at);
    const label =
      before === undefined
        ? { day: weekdayOf(at, locale, timeZone) }
        : before !== day
          ? { day: weekdayAndDate(at, locale, timeZone) }
          : {};
    before = day;
    return { at, time: clock.format(at), ...label };
  });
}

/** How far a programme has run at `now`, 0 to 100. */
export function progressOf(programme: { start: string; end: string }, now: number): number {
  const start = ms(programme.start);
  const length = ms(programme.end) - start;
  if (!(length > 0)) return 0;
  return Math.min(100, Math.max(0, ((now - start) / length) * 100));
}

/** Now and next as they stand at `now`. */
export interface NowNext {
  now?: LiveProgrammeBrief;
  next?: LiveProgrammeBrief;
}

/**
 * Now and next of a channel at `now`. The server renews its table at programme boundaries (13.4);
 * until the list is loaded again, an ended programme gives way to the next one here, and a
 * programme that has not begun is only «next».
 */
export function nowNextAt(channel: NowNext, now: number): NowNext {
  const current = channel.now;
  const following = channel.next;
  if (current && ms(current.start) <= now && ms(current.end) > now) {
    return { now: current, ...(following ? { next: following } : {}) };
  }
  if (following && ms(following.start) <= now && ms(following.end) > now) {
    return { now: following };
  }
  if (current && ms(current.start) > now) {
    return { next: current };
  }
  if (following && ms(following.start) > now) return { next: following };
  return {};
}

/** Whether the server's now or next of a channel has passed, so the list is due again. */
export function nowNextPassed(channel: NowNext, now: number): boolean {
  if (channel.now) return ms(channel.now.end) <= now;
  return channel.next !== undefined && ms(channel.next.start) <= now;
}

/**
 * The programmes of a channel for the guide from `from` on: in order of start, each start once
 * (the windows of the guide overlap at their edges), without those that ended before `from`.
 */
export function programmesFrom(
  programmes: readonly LiveProgramme[],
  from: number,
): LiveProgramme[] {
  const byStart = new Map<number, LiveProgramme>();
  for (const programme of programmes) {
    const start = ms(programme.start);
    if (ms(programme.end) > from && ms(programme.end) > start) byStart.set(start, programme);
  }
  return [...byStart.entries()].sort(([a], [b]) => a - b).map(([, programme]) => programme);
}

/** Where a programme stands on the time axis, in hours from `from`, cut to the window. */
export function placeOf(
  programme: { start: string; end: string },
  from: number,
  until: number,
): { offset: number; length: number } {
  const start = Math.max(ms(programme.start), from);
  const end = Math.min(ms(programme.end), until);
  return { offset: (start - from) / HOUR_MS, length: Math.max(0, end - start) / HOUR_MS };
}

/**
 * The programme of a row at the instant `at`: the one running then, else the first after it,
 * else the last before it; -1 for a row without programmes. Up and down keep the time this way.
 */
export function programmeAt(programmes: readonly { start: string; end: string }[], at: number) {
  if (programmes.length === 0) return -1;
  const running = programmes.findIndex((p) => ms(p.start) <= at && ms(p.end) > at);
  if (running >= 0) return running;
  const after = programmes.findIndex((p) => ms(p.start) > at);
  return after >= 0 ? after : programmes.length - 1;
}

/** The instant a programme of the guide stands for when the focus leaves its row. */
export const anchorOf = (programme: { start: string }, from: number) =>
  Math.max(ms(programme.start), from);
