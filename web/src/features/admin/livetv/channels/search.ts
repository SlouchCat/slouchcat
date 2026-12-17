import { emptyFilter, type ChannelFilter } from './filter';

// The filter of «Sender» in the address (package 14.7 links its tiles with `?epg=`): `q`, `epg`
// (comma list of LiveAdminChannelFilter.guide values) and `addedSince`. The route's search
// validation (router.tsx) is wired at the merge; these two pure functions are the whole mapping.

const GUIDE = new Set(['byId', 'byName', 'manual', 'stale', 'suggested', 'loading', 'none']);

/** The search parameters «Sender» reads and writes. */
export interface ChannelSearch {
  q?: string;
  epg?: string;
  addedSince?: string;
}

const text = (value: unknown): string | undefined =>
  typeof value === 'string' && value.trim() !== '' ? value.trim() : undefined;

/** The filter at entry from the address; unknown programme-data values are dropped. */
export function filterFromSearch(search: Readonly<Record<string, unknown>>): ChannelFilter {
  const q = text(search.q)?.slice(0, 200) ?? '';
  const guide = [
    ...new Set(
      (text(search.epg) ?? '')
        .split(',')
        .map((value) => value.trim())
        .filter((value) => GUIDE.has(value)),
    ),
  ];
  const since = text(search.addedSince);
  const addedSince = since !== undefined && !Number.isNaN(Date.parse(since)) ? since : undefined;
  return {
    ...emptyFilter,
    q,
    facets: guide.length > 0 ? { guide } : {},
    ...(addedSince ? { addedSince } : {}),
  };
}

/** The address of a filter: only what is set. */
export function searchFromFilter(filter: ChannelFilter): ChannelSearch {
  const out: ChannelSearch = {};
  const q = filter.q.trim();
  if (q) out.q = q;
  const guide = (filter.facets.guide ?? []).filter((value) => GUIDE.has(value));
  if (guide.length > 0) out.epg = guide.join(',');
  if (filter.addedSince) out.addedSince = filter.addedSince;
  return out;
}
