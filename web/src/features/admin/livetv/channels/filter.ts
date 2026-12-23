import type { TFunction } from 'i18next';
import type { Facet } from '@/ui/aria';
import type {
  LiveAdminChannelFacets,
  LiveAdminChannelFilter,
  LiveAdminGroup,
  LiveSource,
} from '../queries';

// The filter of the page «Alle Kanäle» (concept 31, 20.3.5 and 20.3.8; the mockup's SD_KEYS): the
// search text and one list of chosen values per facet, as the page holds it, and the filter of
// `searchLiveAdminChannels` it becomes. The server filters and counts; the browser only names the
// values (Regel 12: no rule of the server is computed here).

/** The facets of «Alle Kanäle», in the order of the filter column. */
export const FACET_KEYS = [
  'source',
  'sourceGroup',
  'group',
  'state',
  'guide',
  'logo',
  'keepWarm',
  'prefix',
  'quality',
  'backup',
] as const;
export type FacetKey = (typeof FACET_KEYS)[number];

/** The filter as the page holds it. */
export interface ChannelFilter {
  q: string;
  facets: Readonly<Partial<Record<FacetKey, readonly string[]>>>;
  /** «Diese Kanäle zeigen» of «Unterwegs»: the channels new in the offer since then. */
  addedSince?: string;
}

export const emptyFilter: ChannelFilter = { q: '', facets: {} };

const STATES = ['on', 'off', 'hidden', 'missing', 'unplayable'] as const;
const GUIDE = ['byId', 'byName', 'manual', 'stale', 'suggested', 'loading', 'none'] as const;
const LOGOS = ['ok', 'pending', 'none', 'failed'] as const;
const QUALITIES = ['4K', 'FHD', 'HD', 'SD', 'HEVC', ''] as const;
const BOOLS = ['true', 'false'] as const;

type Quality = NonNullable<LiveAdminChannelFilter['qualities']>[number];

const pick = <T extends string>(values: readonly string[] | undefined, known: readonly T[]) =>
  (values ?? []).filter((value): value is T => (known as readonly string[]).includes(value));
const ids = (values: readonly string[] | undefined) =>
  (values ?? []).map(Number).filter((value) => Number.isInteger(value) && value >= 0);

/** The filter of `searchLiveAdminChannels` (and of a selection by filter). */
export function requestFilter(filter: ChannelFilter): LiveAdminChannelFilter {
  const f = filter.facets;
  const out: LiveAdminChannelFilter = {};
  const q = filter.q.trim();
  if (q) out.q = q;
  if (f.source?.length) out.sourceIds = ids(f.source);
  if (f.sourceGroup?.length) out.sourceGroupIds = ids(f.sourceGroup);
  if (f.group?.length) out.groupIds = ids(f.group);
  if (f.state?.length) out.states = pick(f.state, STATES);
  if (f.guide?.length) out.guide = pick(f.guide, GUIDE);
  if (f.logo?.length) out.logos = pick(f.logo, LOGOS);
  if (f.keepWarm?.length) out.keepWarm = pick(f.keepWarm, BOOLS).map((v) => v === 'true');
  if (f.prefix?.length) out.prefixes = [...f.prefix];
  if (f.quality?.length) out.qualities = pick<Quality>(f.quality, QUALITIES);
  if (f.backup?.length) out.backup = pick(f.backup, BOOLS).map((v) => v === 'true');
  if (filter.addedSince) out.addedSince = filter.addedSince;
  return out;
}

/** Whether any facet, the search or «Diese Kanäle zeigen» narrows the list. */
export const isFiltered = (filter: ChannelFilter): boolean =>
  filter.q.trim() !== '' ||
  filter.addedSince !== undefined ||
  FACET_KEYS.some((key) => (filter.facets[key]?.length ?? 0) > 0);

/** The counts of the server per facet (`LiveAdminChannelFacets`). */
const COUNTS: Record<FacetKey, keyof LiveAdminChannelFacets> = {
  source: 'sources',
  sourceGroup: 'sourceGroups',
  group: 'groups',
  state: 'states',
  guide: 'guide',
  logo: 'logos',
  keepWarm: 'keepWarm',
  prefix: 'prefixes',
  quality: 'qualities',
  backup: 'backup',
};

/** What the page knows to name the values of the facets with ids. */
export interface FacetNames {
  sources: readonly LiveSource[];
  groups: readonly LiveAdminGroup[];
  /** Titles of the groups of the sources' lists, by id. */
  sourceGroups: Readonly<Record<string, string>>;
}

const QUALITY_KEYS = {
  '4K': 'admin.tv.filter.facets.quality.uhd',
  FHD: 'admin.tv.filter.facets.quality.fhd',
  HD: 'admin.tv.filter.facets.quality.hd',
  SD: 'admin.tv.filter.facets.quality.sd',
  HEVC: 'admin.tv.filter.facets.quality.hevc',
  '': 'admin.tv.filter.facets.quality.none',
} as const;

/** The labels of the facets with fixed values. */
const VALUE_KEYS = {
  state: {
    on: 'admin.tv.filter.facets.state.on',
    off: 'admin.tv.filter.facets.state.off',
    hidden: 'admin.tv.filter.facets.state.hidden',
    missing: 'admin.tv.filter.facets.state.missing',
    unplayable: 'admin.tv.filter.facets.state.unplayable',
  },
  guide: {
    byId: 'admin.tv.filter.facets.guide.byId',
    byName: 'admin.tv.filter.facets.guide.byName',
    manual: 'admin.tv.filter.facets.guide.manual',
    stale: 'admin.tv.filter.facets.guide.stale',
    suggested: 'admin.tv.filter.facets.guide.suggested',
    loading: 'admin.tv.filter.facets.guide.loading',
    none: 'admin.tv.filter.facets.guide.none',
  },
  logo: {
    ok: 'admin.tv.filter.facets.logo.ok',
    pending: 'admin.tv.filter.facets.logo.pending',
    none: 'admin.tv.filter.facets.logo.none',
    failed: 'admin.tv.filter.facets.logo.failed',
  },
} as const;

const TITLES = {
  source: 'admin.tv.filter.facets.source.title',
  sourceGroup: 'admin.tv.filter.facets.sourceGroup.title',
  group: 'admin.tv.filter.facets.group.title',
  state: 'admin.tv.filter.facets.state.title',
  guide: 'admin.tv.filter.facets.guide.title',
  logo: 'admin.tv.filter.facets.logo.title',
  keepWarm: 'admin.tv.filter.facets.keepWarm.title',
  prefix: 'admin.tv.filter.facets.prefix.title',
  quality: 'admin.tv.filter.facets.quality.title',
  backup: 'admin.tv.filter.facets.backup.title',
} as const satisfies Record<FacetKey, string>;

const lookup = <T extends Record<string, string>>(
  table: T,
  value: string,
): T[keyof T] | undefined => (Object.hasOwn(table, value) ? table[value as keyof T] : undefined);

function valueLabel(t: TFunction, key: FacetKey, value: string, names: FacetNames): string {
  switch (key) {
    case 'source':
      return names.sources.find((s) => String(s.id) === value)?.name ?? value;
    case 'sourceGroup':
      return names.sourceGroups[value] ?? value;
    case 'group':
      return value === '0'
        ? t('admin.tv.filter.facets.group.none')
        : (names.groups.find((g) => String(g.id) === value)?.name ?? value);
    case 'keepWarm':
      return t(
        value === 'true'
          ? 'admin.tv.filter.facets.keepWarm.yes'
          : 'admin.tv.filter.facets.keepWarm.no',
      );
    case 'backup':
      return t(
        value === 'true' ? 'admin.tv.filter.facets.backup.yes' : 'admin.tv.filter.facets.backup.no',
      );
    case 'prefix':
      return value === ''
        ? t('admin.tv.filter.facets.prefix.none')
        : t('admin.tv.filter.facets.prefix.value', { prefix: value });
    case 'quality':
      return t(lookup(QUALITY_KEYS, value) ?? QUALITY_KEYS['']);
    default: {
      const label = lookup(VALUE_KEYS[key], value);
      return label === undefined ? value : t(label);
    }
  }
}

/** A fixed order of the values, where the facet has one; else the most hits first. */
const ORDER: Partial<Record<FacetKey, readonly string[]>> = {
  state: STATES,
  guide: GUIDE,
  logo: LOGOS,
  keepWarm: BOOLS,
  quality: QUALITIES,
  backup: BOOLS,
};

/** Hints of the facets whose values the server reads from the name. */
const HINTS = {
  prefix: 'admin.tv.filter.facets.prefix.hint',
  quality: 'admin.tv.filter.facets.quality.hint',
  backup: 'admin.tv.filter.facets.backup.hint',
} as const;

/**
 * The facets of the filter column from the counts of page 0. A chosen value stays in its facet
 * with 0 hits, so it keeps its label and its chip.
 */
export function buildFacets(
  t: TFunction,
  filter: ChannelFilter,
  counts: LiveAdminChannelFacets | undefined,
  names: FacetNames,
): Facet[] {
  return FACET_KEYS.map((key) => {
    const own = counts?.[COUNTS[key]] ?? {};
    const selected = filter.facets[key] ?? [];
    const values = [...new Set([...Object.keys(own), ...selected])];
    const order = ORDER[key];
    if (order) values.sort((a, b) => order.indexOf(a) - order.indexOf(b));
    else
      values.sort(
        (a, b) =>
          (own[b] ?? 0) - (own[a] ?? 0) ||
          valueLabel(t, key, a, names).localeCompare(valueLabel(t, key, b, names)),
      );
    const hint = lookup(HINTS, key);
    return {
      key,
      title: t(TITLES[key]),
      values: values.map((value) => ({
        value,
        label: valueLabel(t, key, value, names),
        count: own[value] ?? 0,
      })),
      selected,
      ...(hint ? { hint: t(hint) } : {}),
    };
  });
}

/** The filter with facet `key` set to `selected`. */
export const withFacet = (
  filter: ChannelFilter,
  key: string,
  selected: readonly string[],
): ChannelFilter => ({ ...filter, facets: { ...filter.facets, [key]: selected } });
