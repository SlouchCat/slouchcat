// «Meine Aufnahmen» keeps its filter and its order in the URL (concept 28, 14 section 2:
// `/live/recordings?state=&sort=`): Back restores them, «Aufnahmen aufräumen» on LS-12 links to
// `?sort=size`. `?series=` (stage 6, 14 section 3.8) shows the recordings of one rule, the episodes
// of a stack. Kept apart from the page: the router imports it for `validateSearch` without
// loading the page's chunk.

/** The filters of LS-08 (14 3.8): all, running, finished, with gaps, failed. */
export const RECORDING_FILTERS = ['all', 'running', 'completed', 'incomplete', 'failed'] as const;
export type RecordingFilter = (typeof RECORDING_FILTERS)[number];

/** The orders of LS-08; `newest` is the default and stays out of the URL. */
export const RECORDING_SORTS = [
  'newest',
  'oldest',
  'channel',
  'title',
  'size',
  'expiring',
] as const;
export type RecordingSort = (typeof RECORDING_SORTS)[number];

export interface LiveRecordingsSearch {
  /** Absent = all. */
  state?: Exclude<RecordingFilter, 'all'>;
  /** Absent = newest first. */
  sort?: Exclude<RecordingSort, 'newest'>;
  /** The rule whose recordings show (LS-08 `?series=`); absent = all recordings. */
  series?: string;
}

/** The form of a rule's id (ULID, as `listLiveRecordings` takes `ruleId`). */
const RULE_ID = /^[0-9A-HJKMNP-TV-Z]{26}$/;

const oneOf = <T extends string>(values: readonly T[], value: unknown): T | undefined =>
  typeof value === 'string' && (values as readonly string[]).includes(value)
    ? (value as T)
    : undefined;

/** Keeps only valid parameters (`validateSearch` of `/live/recordings`). */
export function validateLiveRecordingsSearch(
  search: Record<string, unknown>,
): LiveRecordingsSearch {
  const state = oneOf(RECORDING_FILTERS, search.state);
  const sort = oneOf(RECORDING_SORTS, search.sort);
  const series =
    typeof search.series === 'string' && RULE_ID.test(search.series) ? search.series : undefined;
  return {
    ...(state && state !== 'all' && { state }),
    ...(sort && sort !== 'newest' && { sort }),
    ...(series && { series }),
  };
}

/** The episodes of a stack: LS-08 with the recordings of one rule. */
export const seriesPath = (ruleId: string) =>
  `/live/recordings?series=${encodeURIComponent(ruleId)}`;
