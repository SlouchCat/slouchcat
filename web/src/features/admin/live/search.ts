import type {
  AdminLiveChannelStatus,
  LiveCategory,
  LiveEpgMappingMode,
  LiveStrategyFilter,
} from './types';

/** The states of the filter «Zustand» of LA-05, in the order of the concept (15 section 3.5). */
export const CHANNEL_STATUSES = [
  'available',
  'disturbed',
  'not_permitted',
  'inactive',
  'new',
  'missing',
  'no_source',
  // Contract 1.54.0, seventh addendum to question 37, point 7: «Quelle ausgeschaltet».
  'source_off',
] as const satisfies readonly AdminLiveChannelStatus[];

/** The fixed category list (E-28-18 (a)), in the order of the contract. */
export const CATEGORIES = [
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

export const CHANNEL_SORTS = ['number', 'name', 'status'] as const;

/** The filter «Empfang» of LA-05 (stage 3): Standard, an own strategy, or one of the four. */
export const STRATEGY_FILTERS = [
  'default',
  'custom',
  'permanent',
  'automatic',
  'on_demand',
  'scheduled',
] as const satisfies readonly LiveStrategyFilter[];

/** The tabs of LA-05: the channels, the groups (LA-08) and the duplicates (LA-07), stage 1b. */
export const CHANNEL_TABS = ['channels', 'groups', 'duplicates'] as const;
export type ChannelTab = (typeof CHANNEL_TABS)[number];
export type ChannelSort = (typeof CHANNEL_SORTS)[number];

/** What the channel table keeps in the address (filters in the URL, 15 section 3.5). */
export interface LiveChannelsSearch {
  /** The tab (`?tab=groups`, `?tab=duplicates`); absent = the channels. */
  tab?: ChannelTab;
  /** The channel whose editor is open (LA-06, `?edit=`). */
  edit?: number;
  q?: string;
  status?: AdminLiveChannelStatus;
  source?: number;
  /** A group by its name in the list (stage 1a links). */
  group?: string;
  /** A group by its id (stage 1b, the filter «Gruppe»). */
  groupId?: number;
  country?: string;
  language?: string;
  category?: LiveCategory;
  /** The reception (stage 3, `?strategy=custom` from LA-09). */
  strategy?: LiveStrategyFilter;
  sort?: ChannelSort;
}

const id = (value: unknown) => {
  const number = Number(value);
  return Number.isInteger(number) && number > 0 ? number : undefined;
};
const text = (value: unknown, max: number) =>
  typeof value === 'string' && value.trim() !== '' && value.length <= max ? value : undefined;
const oneOf = <T extends string>(values: readonly T[], value: unknown): T | undefined =>
  values.find((entry) => entry === value);

/** Drops what is not a known value, so a hand-typed address never reaches the server as is. */
const defined = <T extends object>(value: T): T =>
  Object.fromEntries(Object.entries(value).filter(([, entry]) => entry !== undefined)) as T;

export function liveChannelsSearch(search: Record<string, unknown>): LiveChannelsSearch {
  const tab = oneOf(CHANNEL_TABS, search.tab);
  return defined({
    tab: tab === 'channels' ? undefined : tab,
    edit: id(search.edit),
    q: text(search.q, 200),
    status: oneOf(CHANNEL_STATUSES, search.status),
    source: id(search.source),
    group: text(search.group, 500),
    groupId: id(search.groupId),
    country:
      typeof search.country === 'string' && /^[A-Z]{2}$/.test(search.country)
        ? search.country
        : undefined,
    language:
      typeof search.language === 'string' && /^[a-z]{2,3}$/.test(search.language)
        ? search.language
        : undefined,
    category: oneOf(CATEGORIES, search.category),
    strategy: oneOf(STRATEGY_FILTERS, search.strategy),
    sort: oneOf(CHANNEL_SORTS, search.sort),
  });
}

/** LA-13 for one channel (`?channel=`). */
export function liveDiagnosticsSearch(search: Record<string, unknown>): { channel?: number } {
  return defined({ channel: id(search.channel) });
}

/** The tabs of «EPG» (15 section 1.1, stage 2): the EPG sources (LA-10) and the mapping (LA-11). */
export const EPG_TABS = ['sources', 'mapping'] as const;
export type EpgTab = (typeof EPG_TABS)[number];

/** The filters of LA-11 in the order of the concept (15 section 3.11, 09 5.5). */
export const EPG_MAPPING_MODES = [
  'auto',
  'suggested',
  'manual',
  'missing',
  'none',
  'orphaned',
] as const satisfies readonly LiveEpgMappingMode[];

/** What «EPG» keeps in the address. */
export interface LiveEpgSearch {
  /** The tab (`?tab=mapping`); absent = the EPG sources. */
  tab?: EpgTab;
  /** The filter of LA-11 (`?mode=missing` from the overview). */
  mode?: LiveEpgMappingMode;
  q?: string;
  /** An EPG source that stands open (eben Angelegtes ist offen, a link of the overview). */
  open?: number;
  /** «EPG-Quelle anlegen» from the XMLTV address a list names (Z-6): the source of that list. */
  offer?: number;
}

export function liveEpgSearch(search: Record<string, unknown>): LiveEpgSearch {
  const tab = oneOf(EPG_TABS, search.tab);
  return defined({
    tab: tab === 'sources' ? undefined : tab,
    mode: oneOf(EPG_MAPPING_MODES, search.mode),
    q: text(search.q, 200),
    open: id(search.open),
    offer: id(search.offer),
  });
}

/** The tabs of LA-09 «Empfang» (stage 3): the strategy, the schedules and the exceptions. */
export const RECEPTION_TABS = ['strategy', 'schedules', 'exceptions'] as const;
export type ReceptionTab = (typeof RECEPTION_TABS)[number];

/** What «Empfang» keeps in the address: the tab (`?tab=schedules`); absent = the strategy. */
export function liveReceptionSearch(search: Record<string, unknown>): { tab?: ReceptionTab } {
  const tab = oneOf(RECEPTION_TABS, search.tab);
  return defined({ tab: tab === 'strategy' ? undefined : tab });
}

/**
 * The tabs of «Aufnahmen und Speicher»: LA-14 (stage 5), LA-15 and LA-16 (stage 4), in the order
 * of the concept (15 section 1.1).
 */
export const STORAGE_TABS = ['dvr', 'timeshift', 'storage'] as const;
export type StorageTab = (typeof STORAGE_TABS)[number];

/**
 * What the page keeps in the address: the tab (`?tab=storage`); absent = «Aufnahmen», or Timeshift
 * on a server without recordings (older than stage 5).
 */
export function liveStorageSearch(search: Record<string, unknown>): { tab?: StorageTab } {
  const tab = oneOf(STORAGE_TABS, search.tab);
  return defined({ tab: tab === 'dvr' ? undefined : tab });
}
