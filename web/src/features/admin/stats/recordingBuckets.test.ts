import { describe, expect, it } from 'vitest';
import { bucketUnit, recordingBuckets } from './recordingBuckets';

const day = (date: string, completed = 1, incomplete = 0, failed = 0, cancelled = 0) => ({
  date,
  completed,
  incomplete,
  failed,
  cancelled,
});

describe('recordingBuckets', () => {
  it('shows a bar per day for 7 and 30 days, per week for 90 and per month for 365', () => {
    expect([7, 30, 90, 365].map((period) => bucketUnit(period as 7 | 30 | 90 | 365))).toEqual([
      'day',
      'day',
      'week',
      'month',
    ]);
  });

  it('keeps every day as its own bar', () => {
    const buckets = recordingBuckets([day('2026-12-01', 2, 1), day('2026-12-02', 0, 0, 1)], 'day');
    expect(buckets).toEqual([
      { from: '2026-12-01', days: 1, completed: 2, incomplete: 1, failed: 0 },
      { from: '2026-12-02', days: 1, completed: 0, incomplete: 0, failed: 1 },
    ]);
  });

  it('adds up seven days from the oldest; the last week may be shorter', () => {
    const days = Array.from({ length: 9 }, (_, index) =>
      day(`2026-12-${String(index + 1).padStart(2, '0')}`, 1, index === 8 ? 1 : 0),
    );
    expect(recordingBuckets(days, 'week')).toEqual([
      { from: '2026-12-01', days: 7, completed: 7, incomplete: 0, failed: 0 },
      { from: '2026-12-08', days: 2, completed: 2, incomplete: 1, failed: 0 },
    ]);
  });

  it('adds up calendar months, cancelled ones left out of the bars', () => {
    const buckets = recordingBuckets(
      [day('2026-11-29', 1, 0, 0, 3), day('2026-11-30', 2), day('2026-12-01', 0, 0, 2)],
      'month',
    );
    expect(buckets).toEqual([
      { from: '2026-11-29', days: 2, completed: 3, incomplete: 0, failed: 0 },
      { from: '2026-12-01', days: 1, completed: 0, incomplete: 0, failed: 2 },
    ]);
  });
});
