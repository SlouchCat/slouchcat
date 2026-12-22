import { channelSearch, guideStates, type ChannelSearch, type RawChannelSearch } from '../address';
import { emptyFilter, type ChannelFilter } from './filter';

// The filter of «Alle Kanäle» in the address (/admin/tv?tab=sender&q=…&epg=…&addedSince=…): the route
// validates it (address.ts, router.tsx), the page starts from it and writes its changes back. The
// tiles of «Programmdaten» link with `?epg=`, «Diese Kanäle zeigen» of «Unterwegs» sets
// `addedSince`. These two pure functions are the whole mapping.

export type { ChannelSearch };

/** The filter of the address; unknown programme-data values and an invalid date are dropped. */
export function filterFromSearch(search: RawChannelSearch): ChannelFilter {
  const valid = channelSearch(search);
  const guide = guideStates(valid.epg);
  return {
    ...emptyFilter,
    q: valid.q ?? '',
    facets: guide.length > 0 ? { guide } : {},
    ...(valid.addedSince ? { addedSince: valid.addedSince } : {}),
  };
}

/** The address of a filter: only what is set. */
export function searchFromFilter(filter: ChannelFilter): ChannelSearch {
  return channelSearch({
    q: filter.q,
    epg: (filter.facets.guide ?? []).join(','),
    addedSince: filter.addedSince,
  });
}

/** The same address, as one text (to compare two of them). */
export const searchKey = (search: ChannelSearch): string =>
  JSON.stringify([search.q ?? '', search.epg ?? '', search.addedSince ?? '']);
