import type { components } from '@slouchcat/api-client';
import type { TvRecordingsView } from '@/app/paths';

// «Aufnahmen» keeps its part, its filter and its search in the URL (concept 32, 14.4): the
// browser's back button returns to the same view. Kept apart from the page: the router imports it
// for `validateSearch` without loading the page's chunk.

/** The parts besides «Fertig», in the order of the tabs. */
export const RECORDINGS_VIEWS = [
  'running',
  'upcoming',
  'rules',
] as const satisfies readonly TvRecordingsView[];

export type RecordingsMedia = components['schemas']['LiveRecordingListMedia'];

/** The filters of «Fertig» besides «Alle» (listLiveRecordings `media`, V-3, E-M3). */
export const RECORDINGS_MEDIA = [
  'movie',
  'show',
  'programme',
] as const satisfies readonly RecordingsMedia[];

/** The longest search the server takes (listLiveRecordings `q`, V-4). */
export const RECORDINGS_Q_MAX = 100;

export interface RecordingsParams {
  view?: TvRecordingsView;
  media?: RecordingsMedia;
  q?: string;
}

/**
 * Keeps a known part; filter and search only for «Fertig», the one part that has them (the server
 * takes `media` and `q` only with `view=library`). Anything else is dropped (`validateSearch`).
 */
export function validateRecordingsParams(search: Record<string, unknown>): RecordingsParams {
  const view = RECORDINGS_VIEWS.find((entry) => entry === search.view);
  if (view) return { view };
  const media = RECORDINGS_MEDIA.find((entry) => entry === search.media);
  const q = typeof search.q === 'string' ? search.q.trim().slice(0, RECORDINGS_Q_MAX) : '';
  return { ...(media ? { media } : {}), ...(q ? { q } : {}) };
}
