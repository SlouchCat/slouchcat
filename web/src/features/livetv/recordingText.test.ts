import { describe, expect, it } from 'vitest';
import { recording, rule } from '@/test/recordings';
import {
  formatRecordingBytes,
  minutesBetween,
  nextRecordingBoundary,
  nextUpcoming,
  ruleState,
} from './recordingText';

describe('the words of the recordings', () => {
  it('counts a quota in units of 2^30 bytes, so 50 GB read as 50 GB', () => {
    expect(formatRecordingBytes(50 * 2 ** 30, 'en')).toBe('50 GB');
    expect(formatRecordingBytes(41.3 * 2 ** 30, 'en')).toBe('41.3 GB');
    expect(formatRecordingBytes(-5, 'en')).toBe('0 GB');
  });

  it('writes 1000 GB and more in TB of 2^40 bytes (H-9)', () => {
    expect(formatRecordingBytes(999 * 2 ** 30, 'en')).toBe('999 GB');
    expect(formatRecordingBytes(2000 * 2 ** 30, 'en')).toBe('2 TB');
    expect(formatRecordingBytes(1.2 * 2 ** 40, 'en')).toBe('1.2 TB');
  });

  it('decides between GB and TB after rounding, so never «1,000 GB» (N-6)', () => {
    expect(formatRecordingBytes(999.94 * 2 ** 30, 'en')).toBe('999.9 GB');
    expect(formatRecordingBytes(999.95 * 2 ** 30, 'en')).toBe('1 TB');
    expect(formatRecordingBytes(999.99 * 2 ** 30, 'en')).toBe('1 TB');
    expect(formatRecordingBytes(1000 * 2 ** 30, 'en')).toBe('1 TB');
  });

  it('puts waiting recordings first, then the earliest window, at most the count asked', () => {
    const items = [
      recording('late', { state: 'planned', windowStart: '2026-12-20T22:00:00Z' }),
      recording('early', { state: 'planned', windowStart: '2026-12-20T20:00:00Z' }),
      recording('wait', { state: 'waiting', windowStart: '2026-12-20T19:00:00Z' }),
    ];
    expect(nextUpcoming(items, 2).map((item) => item.id)).toEqual(['wait', 'early']);
    expect(items.map((item) => item.id)).toEqual(['late', 'early', 'wait']);
  });

  it('names the state of a rule by the first flag that applies', () => {
    expect(ruleState(rule('a', 'A')).key).toBe('active');
    expect(ruleState(rule('b', 'B', { resting: true })).key).toBe('resting');
    expect(ruleState(rule('c', 'C', { limitReached: true, resting: true })).key).toBe(
      'limitReached',
    );
    expect(ruleState(rule('d', 'D', { channelMissing: true, limitReached: true })).key).toBe(
      'channelMissing',
    );
    expect(ruleState(rule('e', 'E', { notRunHere: true, channelMissing: true })).key).toBe(
      'notRunHere',
    );
  });

  it('counts whole minutes and never below zero', () => {
    expect(minutesBetween('2026-12-20T20:00:00Z', '2026-12-20T20:55:20Z')).toBe(55);
    expect(minutesBetween('2026-12-20T21:00:00Z', '2026-12-20T20:00:00Z')).toBe(0);
  });

  it('finds the next boundary after now: an end of a running, a start of a planned window', () => {
    const now = Date.parse('2026-12-20T20:00:00Z');
    expect(
      nextRecordingBoundary(
        [{ windowEnd: '2026-12-20T21:00:00Z' }, { windowEnd: '2026-12-20T19:59:00Z' }],
        [{ windowStart: '2026-12-20T20:30:00Z' }, { windowStart: '2026-12-20T19:00:00Z' }],
        now,
      ),
    ).toBe(Date.parse('2026-12-20T20:30:00Z'));
    expect(nextRecordingBoundary([{ windowEnd: '2026-12-20T19:00:00Z' }], [], now)).toBeUndefined();
  });
});
