import { describe, expect, it } from 'vitest';
import {
  axisOf,
  daysOf,
  GUIDE_WINDOW_MS,
  jumpTo,
  loadedParts,
  sameTimeOn,
  wantedWindows,
  windowOf,
} from './guideAxis';
import { HOUR_MS, MINUTE_MS } from './programme';

// The time axis of the programme guide (concept 32, E-M24 and E-M25): how far it reaches, which
// days it offers, where a day leads, and which windows are asked for. Zones are fixed; the clock
// changes in Zurich on 25 October 2026 (back) and 28 March 2027 (forward).

const at = (iso: string) => Date.parse(iso);
const ZURICH = 'Europe/Zurich';
const iso = (ms: number) => new Date(ms).toISOString();

describe('axisOf', () => {
  const from = at('2026-12-21T13:00:00Z');

  it('reaches to the last programme the server names, with room to read it', () => {
    const axis = axisOf(from, at('2026-12-24T20:10:00Z'));
    expect(iso(axis.until)).toBe('2026-12-24T21:30:00.000Z');
    expect(iso(axis.reach)).toBe('2026-12-24T20:10:00.000Z');
  });

  it('is 24 hours without `dataUntil`, as before', () => {
    expect(axisOf(from, undefined).until).toBe(from + 24 * HOUR_MS);
  });

  it('is never shorter than one window', () => {
    expect(axisOf(from, from + 20 * MINUTE_MS).until).toBe(from + GUIDE_WINDOW_MS);
    // A programme named before the axis moved on (the guide open for long).
    expect(axisOf(from, from - 5 * HOUR_MS).until).toBe(from + GUIDE_WINDOW_MS);
  });
});

describe('daysOf', () => {
  it('names each local day the reach falls into, today first', () => {
    // 22:30 to 00:10 two days later in Zurich.
    const axis = axisOf(at('2026-12-21T21:30:00Z'), at('2026-12-22T23:10:00Z'));
    expect(daysOf(axis, ZURICH).map((day) => day.key)).toEqual([
      '2026-12-21',
      '2026-12-22',
      '2026-12-23',
    ]);
    expect(daysOf(axis, 'UTC').map((day) => day.key)).toEqual(['2026-12-21', '2026-12-22']);
  });

  it('has eight days for a week, and none twice across a clock change', () => {
    const from = at('2026-10-21T10:00:00Z');
    const days = daysOf(axisOf(from, from + 168 * HOUR_MS), ZURICH).map((day) => day.key);
    expect(days).toHaveLength(8);
    expect(new Set(days).size).toBe(8);
    expect(days.at(-1)).toBe('2026-10-28');
  });
});

describe('sameTimeOn', () => {
  it('keeps the local clock time on another day', () => {
    const left = at('2026-12-21T19:30:00Z'); // 20:30
    expect(iso(sameTimeOn('2026-12-24', left, ZURICH))).toBe('2026-12-24T19:30:00.000Z');
    expect(sameTimeOn('2026-12-21', left, ZURICH)).toBe(left);
  });

  it('keeps it across the end of summer time (a day of 25 hours)', () => {
    const left = at('2026-10-24T18:15:00Z'); // 20:15, summer time
    const next = sameTimeOn('2026-10-25', left, ZURICH);
    expect(iso(next)).toBe('2026-10-25T19:15:00.000Z'); // 20:15, winter time
    expect(next - left).toBe(25 * HOUR_MS);
    // And back again.
    expect(sameTimeOn('2026-10-24', next, ZURICH)).toBe(left);
  });

  it('takes the first of the two when the clock time comes twice', () => {
    const left = at('2026-10-24T00:30:00Z'); // 02:30, summer time
    expect(iso(sameTimeOn('2026-10-25', left, ZURICH))).toBe('2026-10-25T00:30:00.000Z');
  });

  it('keeps it across the start of summer time (a day of 23 hours)', () => {
    const left = at('2027-03-27T19:15:00Z'); // 20:15, winter time
    const next = sameTimeOn('2027-03-28', left, ZURICH);
    expect(iso(next)).toBe('2027-03-28T18:15:00.000Z');
    expect(next - left).toBe(23 * HOUR_MS);
  });

  it('goes on to the time after the gap when the clock leaves the time out', () => {
    const left = at('2027-03-27T01:30:00Z'); // 02:30, which 28 March does not have
    expect(iso(sameTimeOn('2027-03-28', left, ZURICH))).toBe('2027-03-28T01:30:00.000Z'); // 03:30
  });
});

describe('jumpTo', () => {
  const axis = axisOf(at('2026-12-21T13:00:00Z'), at('2026-12-26T10:00:00Z'));
  const visible = 9 * HOUR_MS;
  const jump = (day: string, left: string) => iso(jumpTo(axis, day, at(left), visible, ZURICH));

  it('leads to the day at the time of the left edge', () => {
    expect(jump('2026-12-24', '2026-12-21T19:00:00Z')).toBe('2026-12-24T19:00:00.000Z');
  });

  it('leads to now where that time is over', () => {
    expect(jump('2026-12-21', '2026-12-24T07:00:00Z')).toBe('2026-12-21T13:00:00.000Z');
  });

  it('leads to the end where the programme data do not reach', () => {
    // The axis ends at 10:30 UTC on the 26th: nine hours before that.
    expect(jump('2026-12-26', '2026-12-21T19:00:00Z')).toBe('2026-12-26T02:00:00.000Z');
  });

  it('stays at the start when the screen shows the whole axis', () => {
    const short = axisOf(axis.from, undefined);
    expect(jumpTo(short, '2026-12-22', axis.from, 30 * HOUR_MS, ZURICH)).toBe(axis.from);
  });
});

describe('the windows', () => {
  const base = at('2026-12-21T13:00:00Z');
  const axis = axisOf(base, at('2026-12-28T12:00:00Z'));

  it('counts them from the opening of the guide', () => {
    expect(windowOf(base, base)).toBe(0);
    expect(windowOf(base + GUIDE_WINDOW_MS - 1, base)).toBe(0);
    expect(windowOf(base + 3 * GUIDE_WINDOW_MS, base)).toBe(3);
  });

  it('asks for those in view and the next, and for those of the focus and the next', () => {
    expect(wantedWindows(axis, base, [{ first: 0, last: 1 }])).toEqual([0, 1, 2]);
    // A jump to a later day asks for nothing in between.
    expect(
      wantedWindows(axis, base, [
        { first: 12, last: 13 },
        { first: 0, last: 0 },
      ]),
    ).toEqual([0, 1, 12, 13, 14]);
  });

  it('asks for nothing before the axis, beyond its end or further ahead than the server takes', () => {
    expect(wantedWindows(axis, base, [{ first: 27, last: 40 }])).toEqual([27]);
    const full = axisOf(base, base + 168 * HOUR_MS);
    const last = wantedWindows(full, base, [{ first: 27, last: 40 }]).at(-1)!;
    expect(base + last * GUIDE_WINDOW_MS).toBeLessThanOrEqual(base + 168 * HOUR_MS);
    // Open for 13 hours: the windows that are over are not asked for again.
    const later = axisOf(base + 13 * HOUR_MS, axis.reach);
    expect(wantedWindows(later, base, [{ first: 0, last: 2 }])).toEqual([2, 3]);
  });

  it('joins neighbours into parts and keeps the loading ones apart', () => {
    const parts = loadedParts(axis, base, [0, 1, 2, 12, 13], (index) => index !== 2);
    expect(
      parts.map((part) => [
        (part.start - base) / HOUR_MS,
        (part.end - base) / HOUR_MS,
        part.loaded,
      ]),
    ).toEqual([
      [0, 12, true],
      [12, 18, false],
      [72, 84, true],
    ]);
  });
});
