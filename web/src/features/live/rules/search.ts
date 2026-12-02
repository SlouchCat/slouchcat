// The tabs of LS-11 «Geplant» in the address (concept 28, 14 section 2: `/live/scheduled?tab=`):
// «Termine» (the default, out of the address), «Serien» and «Wiederkehrend». Kept apart from the
// page: the router imports it for `validateSearch` without loading the page's chunk.

export const SCHEDULED_TABS = ['upcoming', 'series', 'recurring'] as const;
export type ScheduledTab = (typeof SCHEDULED_TABS)[number];

export interface LiveScheduledSearch {
  /** Absent = «Termine». */
  tab?: Exclude<ScheduledTab, 'upcoming'>;
}

/** Keeps only a known tab (`validateSearch` of `/live/scheduled`). */
export function validateLiveScheduledSearch(search: Record<string, unknown>): LiveScheduledSearch {
  return search.tab === 'series' || search.tab === 'recurring' ? { tab: search.tab } : {};
}

/** The address of a tab of LS-11 (the link of LS-09 «Herkunft» leads to «Serien»). */
export const scheduledPath = (tab: ScheduledTab = 'upcoming') =>
  tab === 'upcoming' ? '/live/scheduled' : `/live/scheduled?tab=${tab}`;
