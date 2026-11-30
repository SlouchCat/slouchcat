import { describe, expect, it } from 'vitest';
import { dateAt, secondsAt } from './programTime';

// Two segments, 20 s without a source, then one more: the list's own time goes on without a gap.
const t0 = Date.parse('2026-11-28T20:03:00+01:00');
const segments = [
  { start: 100, duration: 2, programDateTime: t0 },
  { start: 102, duration: 2, programDateTime: t0 + 2_000 },
  { start: 104, duration: 2, programDateTime: t0 + 24_000 },
];

describe('programTime', () => {
  it('names the wall-clock time of a position, also past the ends of the list', () => {
    expect(dateAt(segments, 103)).toBe(t0 + 3_000);
    expect(dateAt(segments, 104.5)).toBe(t0 + 24_500);
    expect(dateAt(segments, 98)).toBe(t0 - 2_000);
    expect(dateAt(segments, 107)).toBe(t0 + 27_000);
    expect(dateAt([], 1)).toBeUndefined();
    expect(dateAt([{ start: 0, duration: 2, programDateTime: null }], 1)).toBeUndefined();
  });

  it('finds the position of a time, over a gap the first picture after it', () => {
    expect(secondsAt(segments, t0)).toBe(100);
    expect(secondsAt(segments, t0 + 3_500)).toBe(103.5);
    expect(secondsAt(segments, t0 + 10_000)).toBe(104);
    expect(secondsAt(segments, t0 + 25_000)).toBe(105);
    // Outside the list there is nothing to play.
    expect(secondsAt(segments, t0 - 1)).toBeUndefined();
    expect(secondsAt(segments, t0 + 27_000)).toBeUndefined();
  });
});
