// The programme pages of live TV keep their state in the URL (concept 28, 14 section 2): the guide
// `/live/guide?day=&time=&group=`, its search `/live/guide/search?q=&when=&genre=&group=` and the
// programme of a channel `/live/guide/channel/$channelId?day=`. Back restores them, a link can be
// shared. Kept apart from the pages: the router imports it for `validateSearch` without loading a
// page's chunk.

/** `YYYY-MM-DD`, a day in the time zone of the device. */
const DAY = /^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$/;
/** `HH:MM`, a time of the day. */
const TIME = /^([01]\d|2[0-3]):([0-5]\d)$/;

/** The group of the guide and its search: one group, «Meine Sender» or every channel. */
interface GroupSearch {
  /** A visible group (`LiveGroupFacet.id`). */
  group?: number;
  /** Only the favourites of the profile. */
  fav?: true;
}

export interface LiveGuideSearch extends GroupSearch {
  /** The day; absent = today. */
  day?: string;
  /** The time the guide starts at; absent = now. */
  time?: string;
}

/** When a hit of the search starts (contract `searchLiveProgrammes` `when`). */
export const SEARCH_WHEN = ['now', 'today', 'tomorrow', 'week'] as const;
export type LiveSearchWhen = (typeof SEARCH_WHEN)[number];

export interface LiveProgrammeSearch extends GroupSearch {
  q?: string;
  /** Absent = the next 7 days (`week`). */
  when?: Exclude<LiveSearchWhen, 'week'>;
  genre?: string;
}

export interface LiveChannelProgrammeSearch {
  day?: string;
}

const isTrue = (value: unknown) =>
  value === true || value === 'true' || value === 1 || value === '1';

function groupId(value: unknown): number | undefined {
  const id = typeof value === 'string' && /^\d{1,15}$/.test(value) ? Number(value) : value;
  return typeof id === 'number' && Number.isSafeInteger(id) && id > 0 ? id : undefined;
}

function groupOf(search: Record<string, unknown>): GroupSearch {
  const group = groupId(search.group);
  if (group !== undefined) return { group };
  return isTrue(search.fav) ? { fav: true } : {};
}

const dayOf = (value: unknown) =>
  typeof value === 'string' && DAY.test(value) ? value : undefined;

/** Keeps only valid parameters (`validateSearch` of `/live/guide`). */
export function validateLiveGuideSearch(search: Record<string, unknown>): LiveGuideSearch {
  const params: LiveGuideSearch = { ...groupOf(search) };
  const day = dayOf(search.day);
  if (day) params.day = day;
  if (typeof search.time === 'string' && TIME.test(search.time)) params.time = search.time;
  return params;
}

/** Keeps only valid parameters (`validateSearch` of `/live/guide/search`). */
export function validateLiveProgrammeSearch(search: Record<string, unknown>): LiveProgrammeSearch {
  const params: LiveProgrammeSearch = { ...groupOf(search) };
  const q = typeof search.q === 'number' ? String(search.q) : search.q;
  if (typeof q === 'string' && q.trim() !== '') params.q = q.trim().slice(0, 100);
  if (search.when === 'now' || search.when === 'today' || search.when === 'tomorrow') {
    params.when = search.when;
  }
  if (typeof search.genre === 'string' && search.genre.trim() !== '') {
    params.genre = search.genre.trim().slice(0, 100);
  }
  return params;
}

/** Keeps only a valid day (`validateSearch` of `/live/guide/channel/$channelId`). */
export function validateLiveChannelProgrammeSearch(
  search: Record<string, unknown>,
): LiveChannelProgrammeSearch {
  const day = dayOf(search.day);
  return day ? { day } : {};
}

/** The group filter of `getLiveGuide` and `searchLiveProgrammes`. */
export function groupParams(search: GroupSearch): { group?: number[]; favorites?: boolean } {
  if (search.group !== undefined) return { group: [search.group] };
  return search.fav ? { favorites: true } : {};
}

/** The value of the group's select: `all`, `fav` or the id of a group. */
export const groupValue = (search: GroupSearch): string =>
  search.group !== undefined ? String(search.group) : search.fav ? 'fav' : 'all';

/** The search for a value of the group's select. */
export function withGroup<T extends GroupSearch>(search: T, value: string): T {
  const next: T = { ...search };
  delete next.group;
  delete next.fav;
  if (value === 'fav') next.fav = true;
  else if (value !== 'all') {
    const id = groupId(value);
    if (id !== undefined) next.group = id;
  }
  return next;
}
