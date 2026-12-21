import { describe, expect, it } from 'vitest';
import {
  HALF_HOUR_MS,
  clockTime,
  columnLabels,
  dayOf,
  halfHourStart,
  halfHours,
  nowNextAt,
  nowNextPassed,
  placeOf,
  programmeAt,
  programmesFrom,
  progressOf,
  weekdayAndDate,
} from './programme';

// Times of the guide in fixed zones (concept 31, 13.2, K31-F-43): the server answers UTC, the
// browser shows its zone; the two clock changes of 2026 in Zurich (29 March, 25 October) and a zone
// a quarter hour off UTC.

const at = (iso: string) => Date.parse(iso);
const ZURICH = 'Europe/Zurich';

describe('halfHourStart', () => {
  it('starts the half hour on the local clock', () => {
    // 20:47:13.250 in Zurich (CET, UTC+1) is 19:47:13.250 UTC.
    expect(halfHourStart(at('2026-12-11T19:47:13.250Z'), ZURICH)).toBe(at('2026-12-11T19:30:00Z'));
    expect(halfHourStart(at('2026-12-11T19:30:00Z'), ZURICH)).toBe(at('2026-12-11T19:30:00Z'));
    expect(halfHourStart(at('2026-12-11T19:29:59Z'), 'UTC')).toBe(at('2026-12-11T19:00:00Z'));
  });

  it('follows a zone a quarter hour off UTC', () => {
    // Kathmandu is UTC+5:45: 20:50 there is 15:05 UTC, its half hour starts at 20:30 = 14:45 UTC.
    expect(halfHourStart(at('2026-12-11T15:05:00Z'), 'Asia/Kathmandu')).toBe(
      at('2026-12-11T14:45:00Z'),
    );
  });
});

describe('columnLabels', () => {
  it('shows 02:00 and 02:30 twice when summer time ends', () => {
    // 25 October 2026: at 01:00 UTC the clock in Zurich goes from 03:00 back to 02:00.
    const starts = halfHours(at('2026-10-24T23:30:00Z'), 2);
    expect(columnLabels(starts, 'de-CH', ZURICH).map((label) => label.time)).toEqual([
      '01:30',
      '02:00',
      '02:30',
      '02:00',
    ]);
  });

  it('leaves out the hour from 02:00 when summer time starts', () => {
    // 29 March 2026: at 01:00 UTC the clock in Zurich goes from 02:00 to 03:00.
    const starts = halfHours(at('2026-03-29T00:00:00Z'), 2);
    expect(columnLabels(starts, 'de-CH', ZURICH).map((label) => label.time)).toEqual([
      '01:00',
      '01:30',
      '03:00',
      '03:30',
    ]);
  });

  it('names the weekday in the first column and at midnight', () => {
    const starts = halfHours(at('2026-12-11T22:00:00Z'), 1);
    const labels = columnLabels(starts, 'de-CH', ZURICH);
    expect(labels.map((label) => label.time)).toEqual(['23:00', '23:30']);
    expect(labels[0]?.day).toBeDefined();
    expect(labels[1]?.day).toBeUndefined();
    const midnight = columnLabels(halfHours(at('2026-12-11T22:30:00Z'), 1), 'de-CH', ZURICH);
    expect(midnight.map((label) => [label.time, label.day !== undefined])).toEqual([
      ['23:30', true],
      ['00:00', true],
    ]);
  });

  it('names the date where a new day starts (E-M25)', () => {
    const labels = columnLabels(halfHours(at('2026-12-22T22:30:00Z'), 1), 'de-CH', ZURICH);
    expect(labels.map((label) => label.day)).toEqual(['Di', 'Mi 23.12.']);
    expect(weekdayAndDate(at('2026-12-22T23:00:00Z'), 'en-US', ZURICH)).toBe('Wed 12/23');
  });

  it('is the same instant in another zone with other labels', () => {
    const start = at('2026-07-01T18:00:00Z');
    expect(clockTime(start, 'de-CH', ZURICH)).toBe('20:00');
    expect(clockTime(start, 'de-CH', 'America/New_York')).toBe('14:00');
    expect(halfHours(start, 1)).toEqual([start, start + HALF_HOUR_MS]);
  });
});

describe('now and next', () => {
  const now = { title: 'Tagesschau', start: '2026-12-11T19:00:00Z', end: '2026-12-11T19:15:00Z' };
  const next = { title: 'Wetter', start: '2026-12-11T19:15:00Z', end: '2026-12-11T19:20:00Z' };

  it('counts the progress', () => {
    expect(progressOf(now, at('2026-12-11T19:03:00Z'))).toBeCloseTo(20);
    expect(progressOf(now, at('2026-12-11T18:00:00Z'))).toBe(0);
    expect(progressOf(now, at('2026-12-11T20:00:00Z'))).toBe(100);
  });

  it('moves on to the next programme until the list is loaded again', () => {
    expect(nowNextAt({ now, next }, at('2026-12-11T19:05:00Z'))).toEqual({ now, next });
    expect(nowNextAt({ now, next }, at('2026-12-11T19:16:00Z'))).toEqual({ now: next });
    expect(nowNextAt({ now, next }, at('2026-12-11T19:30:00Z'))).toEqual({});
    expect(nowNextAt({ next }, at('2026-12-11T19:05:00Z'))).toEqual({ next });
    expect(nowNextPassed({ now, next }, at('2026-12-11T19:14:59Z'))).toBe(false);
    expect(nowNextPassed({ now, next }, at('2026-12-11T19:15:00Z'))).toBe(true);
    expect(nowNextPassed({}, at('2026-12-11T19:15:00Z'))).toBe(false);
  });
});

describe('the rows of the guide', () => {
  const from = at('2026-12-11T19:00:00Z');
  const programme = (start: string, end: string, title = start) => ({ start, end, title });
  const rows = [
    programme('2026-12-11T18:30:00Z', '2026-12-11T19:10:00Z', 'a'),
    programme('2026-12-11T19:10:00Z', '2026-12-11T20:00:00Z', 'b'),
    // The same programme from the next window, and one that ended before the guide starts.
    programme('2026-12-11T19:10:00Z', '2026-12-11T20:00:00Z', 'b'),
    programme('2026-12-11T18:00:00Z', '2026-12-11T18:30:00Z', 'old'),
    // A gap stays a gap (13.2).
    programme('2026-12-11T20:30:00Z', '2026-12-11T21:00:00Z', 'c'),
  ];

  it('keeps each programme once, in order, from the start of the guide', () => {
    expect(programmesFrom(rows, from).map((p) => p.title)).toEqual(['a', 'b', 'c']);
  });

  it('places a programme in hours, cut to the window', () => {
    const until = from + 2 * 60 * 60_000;
    expect(placeOf(rows[0]!, from, until)).toEqual({ offset: 0, length: 10 / 60 });
    expect(placeOf(rows[4]!, from, until)).toEqual({ offset: 1.5, length: 0.5 });
    expect(placeOf(programme('2026-12-11T20:30:00Z', '2026-12-11T22:00:00Z'), from, until)).toEqual(
      { offset: 1.5, length: 0.5 },
    );
  });

  it('keeps the time when the focus moves to another row', () => {
    const shown = programmesFrom(rows, from);
    expect(programmeAt(shown, at('2026-12-11T19:30:00Z'))).toBe(1);
    // In the gap: the next one; after the last: the last.
    expect(programmeAt(shown, at('2026-12-11T20:10:00Z'))).toBe(2);
    expect(programmeAt(shown, at('2026-12-11T23:00:00Z'))).toBe(2);
    expect(programmeAt([], from)).toBe(-1);
  });
});

describe('dayOf', () => {
  it('is the local calendar day', () => {
    expect(dayOf(at('2026-12-21T23:30:00Z'), ZURICH)).toBe('2026-12-22');
    expect(dayOf(at('2026-12-21T23:30:00Z'), 'UTC')).toBe('2026-12-21');
  });
});
