import { dayOf, HALF_HOUR_MS, HOUR_MS } from './programme';

// The time axis of the programme guide (concept 31, 11.5; concept 32, E-M24 and E-M25), as pure
// functions: from the running half hour to the last programme the server names (`dataUntil`), the
// days of the day bar, where a day leads, and the windows the guide asks for. Every function that
// reads the clock takes the zone, so the tests can fix it; the guide leaves it out and gets the
// browser's.

/** One request of the guide covers this many hours. */
export const GUIDE_WINDOW_HOURS = 6;
export const GUIDE_WINDOW_MS = GUIDE_WINDOW_HOURS * HOUR_MS;
/** The reach without `dataUntil`: no programme of these channels starts after now. */
const DEFAULT_REACH_MS = 24 * HOUR_MS;
/** The server takes no window that starts further ahead (`getLiveGuide`, 422 beyond). */
const FURTHEST_START_MS = 168 * HOUR_MS;
const DAY_MS = 24 * HOUR_MS;

export interface GuideAxis {
  /** The running half hour. */
  from: number;
  /** The end of the axis, a multiple of half an hour after `from`. */
  until: number;
  /** The start of the last programme there is (without `dataUntil` the end of the axis). */
  reach: number;
  /** The stretches in which no channel has a programme, by start (`gaps` of the server). */
  gaps: readonly GuideGap[];
}

/** A stretch of the axis without a programme on any channel. */
export interface GuideGap {
  start: number;
  end: number;
}

/** A day whose programmes end before this local hour is the tail of the night before. */
const NIGHT_ENDS_MS = 6 * HOUR_MS;
const NO_GAPS: readonly GuideGap[] = [];

/**
 * The axis from `from` to the last programme the server names, with at least an hour of room
 * after its start, so its cell can be read. The server decides how far (rule 12); one window is
 * the least, so a guide with little ahead still has the width it always had.
 */
export function axisOf(
  from: number,
  dataUntil: number | undefined,
  gaps: readonly GuideGap[] = NO_GAPS,
): GuideAxis {
  const last = dataUntil === undefined ? from + DEFAULT_REACH_MS - 1 : Math.max(from, dataUntil);
  const end =
    dataUntil === undefined
      ? from + DEFAULT_REACH_MS
      : from + (Math.ceil((last - from) / HALF_HOUR_MS) + 2) * HALF_HOUR_MS;
  return { from, until: Math.max(from + GUIDE_WINDOW_MS, end), reach: last, gaps };
}

/** A day of the day bar: its calendar day and an instant in it, to name it. */
export interface GuideDay {
  key: string;
  at: number;
}

/**
 * The days the reach falls into, in order; half a day at a time, so a day of 23 hours counts. A day
 * without a programme on any channel after the night (6 o'clock) is left out, except the first (today).
 */
export function daysOf(axis: GuideAxis, timeZone?: string): GuideDay[] {
  const days: GuideDay[] = [];
  for (let at = axis.from; ; at = Math.min(at + DAY_MS / 2, axis.reach)) {
    const key = dayOf(at, timeZone);
    if (days.at(-1)?.key !== key) days.push({ key, at });
    if (at >= axis.reach) break;
  }
  return days.filter(({ key }, index) => {
    const next = days[index + 1];
    // Today is always there, and the last programme starts on the last day.
    if (index === 0 || !next) return true;
    const start = instantOn(key, NIGHT_ENDS_MS, timeZone);
    const end = instantOn(next.key, 0, timeZone);
    return !axis.gaps.some((gap) => gap.start <= start && gap.end >= end);
  });
}

/** The calendar day after the one of `at`. */
export const tomorrowOf = (at: number, timeZone?: string): string =>
  new Date(Date.parse(`${dayOf(at, timeZone)}T00:00:00Z`) + DAY_MS).toISOString().slice(0, 10);

/** The entry of the day bar for the day `key`: that day, or when it is left out the one before. */
export const shownDayOf = <T extends { value: string }>(days: readonly T[], key: string) =>
  days.findLast((day) => day.value <= key) ?? days[0];

/** What the clock of the zone shows at `at`, written as if it were UTC. */
function wallClock(at: number, timeZone: string | undefined): number {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    hourCycle: 'h23',
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    hour: 'numeric',
    minute: 'numeric',
    second: 'numeric',
  }).formatToParts(at);
  const value = (type: string) => Number(parts.find((part) => part.type === type)?.value ?? 0);
  return Date.UTC(
    value('year'),
    value('month') - 1,
    value('day'),
    value('hour'),
    value('minute'),
    value('second'),
  );
}

/**
 * The instant on the calendar day `day` when the local clock shows what it shows at `at`: a day of
 * 23 or 25 hours keeps the clock time, not the distance. A time that comes twice (summer time
 * ends) is the first of the two; one that is left out (it starts) is as long after the change.
 */
export const sameTimeOn = (day: string, at: number, timeZone?: string): number =>
  instantOn(day, wallClock(at, timeZone) % DAY_MS, timeZone);

/** The instant on the calendar day `day` when the local clock shows `time` (after its midnight). */
function instantOn(day: string, time: number, timeZone: string | undefined): number {
  const wanted = Date.parse(`${day}T00:00:00Z`) + time;
  // The offsets of the zone before and after any change near that day.
  const before = wanted - (wallClock(wanted - DAY_MS, timeZone) - (wanted - DAY_MS));
  const after = wanted - (wallClock(wanted + DAY_MS, timeZone) - (wanted + DAY_MS));
  const right = [before, after].find((instant) => wallClock(instant, timeZone) === wanted);
  return right ?? before;
}

/**
 * The left edge of the grid after a day was chosen (rule 4 of E-M25): that day at the time of day
 * the left edge `left` stands at; what is over leads to now, what the axis does not hold leads to
 * its end (`visible` is what the screen shows at once). Where no channel has a programme at that
 * time it leads to the first one after it that day, or to the last hour before.
 */
export function jumpTo(
  axis: GuideAxis,
  day: string,
  left: number,
  visible: number,
  timeZone?: string,
): number {
  const furthest = Math.max(axis.from, axis.until - visible);
  const wanted = sameTimeOn(day, left, timeZone);
  const gap = axis.gaps.find((entry) => isIn(entry, wanted));
  let at = wanted;
  if (gap && dayOf(gap.end, timeZone) === day) at = gap.end;
  else if (gap && dayOf(gap.start - 1, timeZone) === day) at = gap.start - HOUR_MS;
  return Math.min(furthest, Math.max(axis.from, at));
}

/** The window `at` lies in; the windows count from `base`, where the axis began on opening. */
export const windowOf = (at: number, base: number) => Math.floor((at - base) / GUIDE_WINDOW_MS);

/** Windows in a row, both ends included. */
export interface WindowRange {
  first: number;
  last: number;
}

/**
 * The windows the guide asks for: each range (what is in view, what the focus is on) and the next
 * window after it, inside the axis. What lies between two ranges is not asked for.
 */
export function wantedWindows(
  axis: GuideAxis,
  base: number,
  ranges: readonly WindowRange[],
): number[] {
  const first = windowOf(axis.from, base);
  const last = windowOf(Math.min(axis.until - 1, axis.from + FURTHEST_START_MS), base);
  const wanted = new Set<number>();
  for (const range of ranges) {
    const end = Math.min(last, range.last + 1);
    for (let index = Math.max(first, Math.min(range.first, last)); index <= end; index += 1) {
      wanted.add(index);
    }
  }
  return [...wanted].sort((a, b) => a - b);
}

/** A stretch of the axis the guide has asked for: loaded, or still on its way (or failed). */
export interface GuidePart {
  start: number;
  end: number;
  loaded: boolean;
}

/** Whether an instant falls into a stretch of the axis. */
export const isIn = (part: Pick<GuidePart, 'start' | 'end'>, at: number) =>
  at >= part.start && at < part.end;

/** The stretches of the `wanted` windows, neighbours of the same state joined, cut to the axis. */
export function loadedParts(
  axis: GuideAxis,
  base: number,
  wanted: readonly number[],
  isLoaded: (window: number, position: number) => boolean,
): GuidePart[] {
  const parts: GuidePart[] = [];
  wanted.forEach((window, position) => {
    const start = Math.max(axis.from, base + window * GUIDE_WINDOW_MS);
    const end = Math.min(axis.until, base + (window + 1) * GUIDE_WINDOW_MS);
    const loaded = isLoaded(window, position);
    const before = parts.at(-1);
    if (before && before.end === start && before.loaded === loaded) before.end = end;
    else if (end > start) parts.push({ start, end, loaded });
  });
  return parts;
}
