// The search parameters of the live TV page in the administration: the filter of «Alle Kanäle»
// (concept 31 package 14) and the start of «Kanallisten» (concept 34), both on /admin/tv.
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

/** The filter of «Alle Kanäle» in the address: `q`, `epg` (comma list of GUIDE_STATES), `addedSince`. */
export interface ChannelSearch {
  q?: string;
  epg?: string;
  addedSince?: string;
}

/**
 * What the wall of «Kanallisten» starts with: the source, a search, or only the new channels.
 * Names of their own, so they never meet the filter of «Alle Kanäle» on the same page.
 */
export interface ListsSearch {
  quelle?: number;
  suche?: string;
  neue?: true;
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

/** The filter of «Alle Kanäle» from the address: what is valid, nothing else. */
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

/** The start of «Kanallisten» from the address: what is valid; nothing without a source. */
export function listsSearch(search: Readonly<Record<string, unknown>>): ListsSearch {
  const raw = search.quelle;
  const id = typeof raw === 'string' && /^\d{1,15}$/.test(raw) ? Number(raw) : raw;
  if (typeof id !== 'number' || !Number.isSafeInteger(id) || id <= 0) return {};
  const suche = searchText(search.suche);
  const isNew = search.neue === true || search.neue === 'true';
  return {
    quelle: id,
    ...(suche === undefined ? {} : { suche }),
    ...(isNew ? { neue: true } : {}),
  };
}
