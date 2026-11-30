import type { components } from '@slouchcat/api-client';

// The channel list of live TV keeps its filters in the URL (concept 28, 14 section 3.2:
// `/live/channels?group=&q=&country=&lang=&category=&fav=`), so Back restores them and a link can
// be shared. Several values of a filter are a comma-separated list, as on the radio page. Kept apart
// from the pages: the router imports it for `validateSearch` without loading a page's chunk.

export type LiveCategory = components['schemas']['LiveCategory'];

/** The fixed category list (E-28-18 (a)), in the order of the contract. */
export const LIVE_CATEGORIES = [
  'general',
  'news',
  'sports',
  'movies_series',
  'documentary',
  'kids',
  'music',
  'culture',
  'regional',
  'entertainment',
  'other',
] as const satisfies readonly LiveCategory[];

/** The facets with values to choose, in the order of the filter row. */
export const LIVE_FACETS = ['country', 'lang', 'category'] as const;
export type LiveFacetKey = (typeof LIVE_FACETS)[number];

/** The list (default) or the tiles. */
export type LiveView = 'list' | 'tiles';

/** The channel list's state in the URL. Absent = not set. */
export interface LiveChannelsSearch {
  q?: string;
  country?: string;
  lang?: string;
  category?: string;
  /** Only the profile's favourites (the entry «Meine Sender» of the facet «Gruppe»). */
  fav?: true;
  /**
   * Only the channels of this group (`LiveGroupFacet.id`, stage 1b): the facet «Gruppe» holds one
   * entry, so a group and «Meine Sender» never combine.
   */
  group?: number;
  /** `tiles`; absent = the list. */
  view?: 'tiles';
}

/** More values of one filter are not a filter any more (the contract allows 50). */
const MAX_VALUES = 50;

const valuePattern: Record<LiveFacetKey, RegExp> = {
  country: /^[A-Z]{2}$/,
  lang: /^[a-z]{2,3}$/,
  category: new RegExp(`^(${LIVE_CATEGORIES.join('|')})$`),
};

const normalise: Record<LiveFacetKey, (value: string) => string> = {
  country: (value) => value.toUpperCase(),
  lang: (value) => value.toLowerCase(),
  category: (value) => value.toLowerCase(),
};

const isTrue = (value: unknown) =>
  value === true || value === 'true' || value === 1 || value === '1';

/** A group id of the URL (the router may read `?group=4` as a number or as a text). */
function groupId(value: unknown): number | undefined {
  const id = typeof value === 'string' && /^\d{1,15}$/.test(value) ? Number(value) : value;
  return typeof id === 'number' && Number.isSafeInteger(id) && id > 0 ? id : undefined;
}

function facetList(facet: LiveFacetKey, value: unknown): string[] {
  if (typeof value !== 'string') return [];
  const values = value
    .split(',')
    .map((entry) => normalise[facet](entry.trim()))
    .filter((entry) => valuePattern[facet].test(entry));
  return [...new Set(values)].slice(0, MAX_VALUES);
}

/** Keeps only valid parameters (`validateSearch` of `/live/channels`); anything else is dropped. */
export function validateLiveChannelsSearch(search: Record<string, unknown>): LiveChannelsSearch {
  const params: LiveChannelsSearch = {};
  // The router reads a typed `?q=12` as a number: it is still the text (a channel number).
  const q = typeof search.q === 'number' ? String(search.q) : search.q;
  if (typeof q === 'string' && q.trim() !== '') params.q = q.trim().slice(0, 100);
  for (const facet of LIVE_FACETS) {
    const values = facetList(facet, search[facet]);
    if (values.length > 0) params[facet] = values.join(',');
  }
  const group = groupId(search.group);
  if (group !== undefined) params.group = group;
  else if (isTrue(search.fav)) params.fav = true;
  if (search.view === 'tiles') params.view = 'tiles';
  return params;
}

/** The chosen values of a facet. */
export const valuesOf = (search: LiveChannelsSearch, facet: LiveFacetKey): string[] =>
  facetList(facet, search[facet]);

/** The search with other values for one facet; no values removes the filter. */
export function withValues(
  search: LiveChannelsSearch,
  facet: LiveFacetKey,
  values: readonly string[],
): LiveChannelsSearch {
  const next: LiveChannelsSearch = { ...search };
  const valid = facetList(facet, values.join(','));
  if (valid.length > 0) next[facet] = valid.join(',');
  else delete next[facet];
  return next;
}

/** Whether anything narrows the list. */
export const hasLiveFilter = (search: LiveChannelsSearch): boolean =>
  search.q !== undefined ||
  search.fav === true ||
  search.group !== undefined ||
  LIVE_FACETS.some((facet) => search[facet]);

/** The filters of `listLiveChannels` and `getLiveChannelFacets` for the URL state. */
export function liveQueryParams(search: LiveChannelsSearch) {
  const params: {
    q?: string;
    country?: string[];
    language?: string[];
    category?: LiveCategory[];
    favorites?: boolean;
    group?: number[];
  } = {};
  if (search.q) params.q = search.q;
  const country = valuesOf(search, 'country');
  if (country.length > 0) params.country = country;
  const language = valuesOf(search, 'lang');
  if (language.length > 0) params.language = language;
  const category = valuesOf(search, 'category') as LiveCategory[];
  if (category.length > 0) params.category = category;
  if (search.fav) params.favorites = true;
  if (search.group !== undefined) params.group = [search.group];
  return params;
}

export type LiveQueryParams = ReturnType<typeof liveQueryParams>;

/**
 * Where the player came from (14 section 4.8): the zapping list follows it. `fav` = «Meine
 * Sender», `all` = every channel by number, `group:<id>` = the channels of a group (stage 1b),
 * otherwise the filter of the channel list.
 */
export interface LiveWatchSearch {
  list?: string;
}

/** The zapping list of the player for a channel list's filter (`?list=`). */
export function listOf(search: LiveChannelsSearch): string | undefined {
  if (!hasLiveFilter(search)) return undefined;
  const only = !search.q && !LIVE_FACETS.some((facet) => search[facet]);
  if (only && search.group !== undefined) return groupList(search.group);
  if (only && search.fav) return 'fav';
  const parts = new URLSearchParams();
  if (search.group !== undefined) parts.set('group', String(search.group));
  if (search.q) parts.set('q', search.q);
  for (const facet of LIVE_FACETS) if (search[facet]) parts.set(facet, search[facet]);
  if (search.fav) parts.set('fav', '1');
  return parts.toString();
}

/** The zapping list of one group. */
export const groupList = (id: number) => `group:${id}`;

/** The group of a zapping list `group:<id>`; any other list has none. */
export function groupOfList(list: string | undefined): number | undefined {
  const match = list ? /^group:(\d{1,15})$/.exec(list) : null;
  return match ? groupId(match[1]) : undefined;
}

/** The channel list's filter a zapping list stands for; `fav` and `all` are named lists. */
export function searchOfList(list: string | undefined): LiveChannelsSearch {
  if (!list || list === 'all') return {};
  if (list === 'fav') return { fav: true };
  if (list.startsWith('group:')) {
    const group = groupOfList(list);
    return group === undefined ? {} : { group };
  }
  return validateLiveChannelsSearch(Object.fromEntries(new URLSearchParams(list)));
}

/** Keeps a valid `?list=` (`validateSearch` of `/live/watch/$channelId`). */
export function validateLiveWatchSearch(search: Record<string, unknown>): LiveWatchSearch {
  const list = search.list;
  if (typeof list !== 'string' || list === '' || list.length > 600) return {};
  if (list === 'fav' || list === 'all') return { list };
  return hasLiveFilter(searchOfList(list)) ? { list } : {};
}
