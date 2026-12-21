import type { Stats, StatsDays } from '@slouchcat/api-client';

/** The recordings of the statistics (concept 32, 16); absent from a server without them. */
export type StatsRecordings = NonNullable<Stats['recordings']>;
type StatsRecordingsDay = StatsRecordings['period']['days'][number];

/** What one bar of «Aufnahmen im Zeitverlauf» covers. */
export type BucketUnit = 'day' | 'week' | 'month';

/** One bar: its first day, how many days it covers, and the outcomes added up. */
export interface RecordingBucket {
  /** The first day of the bar (`YYYY-MM-DD`). */
  from: string;
  days: number;
  completed: number;
  incomplete: number;
  failed: number;
}

/** 7 and 30 days show a bar per day, 90 a bar per week, 365 a bar per month (concept 32, 16.3 [A]). */
export const bucketUnit = (period: StatsDays): BucketUnit =>
  period === 365 ? 'month' : period === 90 ? 'week' : 'day';

/**
 * The days of the period (oldest first, as the server sends them) added up into bars: a day each,
 * seven days each from the oldest (the last week may be shorter), or a calendar month each. The
 * client only adds up; the server counted (rule 12).
 */
export function recordingBuckets(
  days: readonly StatsRecordingsDay[],
  unit: BucketUnit,
): RecordingBucket[] {
  const buckets: RecordingBucket[] = [];
  days.forEach((day, index) => {
    const last = buckets.at(-1);
    const joins =
      last !== undefined &&
      (unit === 'week'
        ? index % 7 !== 0
        : unit === 'month' && last.from.slice(0, 7) === day.date.slice(0, 7));
    if (joins) {
      last.days += 1;
      last.completed += day.completed;
      last.incomplete += day.incomplete;
      last.failed += day.failed;
    } else {
      buckets.push({
        from: day.date,
        days: 1,
        completed: day.completed,
        incomplete: day.incomplete,
        failed: day.failed,
      });
    }
  });
  return buckets;
}
