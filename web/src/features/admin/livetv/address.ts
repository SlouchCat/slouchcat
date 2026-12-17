// The search parameters of the live TV pages in the administration (concept 31 package 14): the
// filter of «Sender» on /admin/tv and the start of «Senderliste» on /admin/tv/sources/$sourceId.
// Kept apart from the pages and without imports: the router validates with these functions
// without loading the pages' chunk.

/** The most characters of a search (contract: 200 characters, 10 words). */
export const SEARCH_MAX_LENGTH = 200;

/** The values of the facet «Programmdaten» (LiveAdminChannelFilter.guide) the address may name. */
export const GUIDE_STATES = [
  'byId',
  'byName',
  'manual',
  'stale',
  'suggested',
  'loading',
  'none',
] as const;
const GUIDE = new Set<string>(GUIDE_STATES);

/** The filter of «Sender» in the address: `q`, `epg` (comma list of GUIDE_STATES), `addedSince`. */
export interface ChannelSearch {
  q?: string;
  epg?: string;
  addedSince?: string;
}

/** The start of «Senderliste»: the search across all groups, or the filter «Neu». */
export interface SourceListSearch {
  q?: string;
  new?: boolean;
}

/**
 * A search from the address, trimmed; none when empty or longer than SEARCH_MAX_LENGTH. The router
 * parses a value that reads as JSON (`?q=123`, `?q=true`), so a number or a truth value is the
 * text it was typed as.
 */
export function searchText(value: unknown): string | undefined {
  const raw = typeof value === 'number' || typeof value === 'boolean' ? String(value) : value;
  if (typeof raw !== 'string') return undefined;
  const text = raw.trim();
  return text !== '' && text.length <= SEARCH_MAX_LENGTH ? text : undefined;
}

/** The programme-data states of `?epg=`, known ones only, each once, in the address's order. */
export function guideStates(value: unknown): string[] {
  if (typeof value !== 'string') return [];
  return [
    ...new Set(
      value
        .split(',')
        .map((state) => state.trim())
        .filter((state) => GUIDE.has(state)),
    ),
  ];
}

/** `?addedSince=` when it is a point in time. */
export function sinceOf(value: unknown): string | undefined {
  if (typeof value !== 'string') return undefined;
  const since = value.trim();
  return since !== '' && !Number.isNaN(Date.parse(since)) ? since : undefined;
}

/** The parameters of the address as the router hands them over: anything, to be checked. */
export interface RawChannelSearch {
  readonly q?: unknown;
  readonly epg?: unknown;
  readonly addedSince?: unknown;
}

/** The filter of «Sender» from the address: what is valid, nothing else. */
export function channelSearch(search: RawChannelSearch): ChannelSearch {
  const q = searchText(search.q);
  const epg = guideStates(search.epg);
  const addedSince = sinceOf(search.addedSince);
  return {
    ...(q === undefined ? {} : { q }),
    ...(epg.length > 0 ? { epg: epg.join(',') } : {}),
    ...(addedSince === undefined ? {} : { addedSince }),
  };
}

/** The start of «Senderliste» from the address: `q` and `new` (true, or left out). */
export function sourceListSearch(search: Readonly<Record<string, unknown>>): SourceListSearch {
  const q = searchText(search.q);
  const isNew = search.new === true || search.new === 'true';
  return { ...(q === undefined ? {} : { q }), ...(isNew ? { new: true } : {}) };
}
