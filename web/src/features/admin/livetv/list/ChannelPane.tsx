import { useQuery } from '@tanstack/react-query';
import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { PAGED_LIST_VIRTUAL_FROM, type PagedList, type PlaceRange } from '@/lib/pagedList';
import { Chip, Notice, Skeleton, Text } from '@/ui';
import {
  AriaButton,
  DataTable,
  FacetPanel,
  FacetSummary,
  SelectCheck,
  TextField,
  type DataColumn,
  type Facet,
} from '@/ui/aria';
import {
  previewLiveSourceListQuery,
  type LiveListEntry,
  type LiveListFacets,
  type LiveListGroup,
  type LiveListGroupMode,
  type LiveListPage,
} from '../queries';
import { Choices } from './Choices';
import { filterActive, type EntryFilter } from './draft';
import { LIST_SEARCH_MAX } from './GroupPane';
import styles from './SourceList.module.css';
import { DRAFT_SETTLE_MS, type ListDraft } from './useListDraft';
import { useSettledText } from '../useSettledText';
import { listErrorText } from '../listErrors';

/**
 * Below this width of its frame (px) the table of channels leaves out «Logo» and
 * «Programmkennung» and names both under the channel's name: the checkbox, the name and the state
 * keep their room in a pane from 1100 px (mockup: a narrow table stacks those two).
 */
export const NARROW_TABLE = 640;

/** Whether the element is narrower than NARROW_TABLE; unmeasured (0, as in tests) is wide. */
function useNarrow(node: HTMLElement | null): boolean {
  const [narrow, setNarrow] = useState(false);
  useLayoutEffect(() => {
    if (!node) return undefined;
    const update = () => {
      const width = node.clientWidth;
      setNarrow(width > 0 && width < NARROW_TABLE);
    };
    update();
    if (typeof ResizeObserver === 'undefined') return undefined;
    const observer = new ResizeObserver(update);
    observer.observe(node);
    return () => observer.disconnect();
  }, [node]);
  return narrow;
}

/** The filters of the entries, in the mockup's order, with the field of `LiveListFilter`. */
const FACETS = [
  ['marks', 'mark'],
  ['new', 'isNew'],
  ['changed', 'draft'],
  ['qualities', 'quality'],
  ['backup', 'backup'],
  ['prefixes', 'prefix'],
  ['sourceLogo', 'sourceLogo'],
  ['tvgId', 'epgId'],
] as const;

type FacetField = (typeof FACETS)[number][0];

const QUALITY = {
  '4K': 'admin.tv.filter.facets.quality.uhd',
  FHD: 'admin.tv.filter.facets.quality.fhd',
  HD: 'admin.tv.filter.facets.quality.hd',
  SD: 'admin.tv.filter.facets.quality.sd',
  HEVC: 'admin.tv.filter.facets.quality.hevc',
} as const;
const MARK = {
  in: 'admin.tv.filter.facets.mark.marked',
  excepted: 'admin.tv.filter.facets.mark.excepted',
  out: 'admin.tv.filter.facets.mark.unmarked',
} as const;
const YES_NO = {
  isNew: ['admin.tv.filter.facets.isNew.yes', 'admin.tv.filter.facets.isNew.no'],
  draft: ['admin.tv.filter.facets.draft.changed', 'admin.tv.filter.facets.draft.unchanged'],
  backup: ['admin.tv.filter.facets.backup.yes', 'admin.tv.filter.facets.backup.no'],
  sourceLogo: ['admin.tv.filter.facets.sourceLogo.yes', 'admin.tv.filter.facets.sourceLogo.no'],
  epgId: ['admin.tv.filter.facets.epgId.yes', 'admin.tv.filter.facets.epgId.no'],
} as const;
const TITLES = {
  mark: 'admin.tv.filter.facets.mark.title',
  isNew: 'admin.tv.filter.facets.isNew.title',
  draft: 'admin.tv.filter.facets.draft.title',
  quality: 'admin.tv.filter.facets.quality.title',
  backup: 'admin.tv.filter.facets.backup.title',
  prefix: 'admin.tv.filter.facets.prefix.title',
  sourceLogo: 'admin.tv.filter.facets.sourceLogo.title',
  epgId: 'admin.tv.filter.facets.epgId.title',
} as const;
const HINTS = {
  isNew: 'admin.tv.filter.facets.isNew.hint',
  quality: 'admin.tv.filter.facets.quality.hint',
  backup: 'admin.tv.filter.facets.backup.hint',
  prefix: 'admin.tv.filter.facets.prefix.hint',
  epgId: 'admin.tv.filter.facets.epgId.hint',
} as const;

type FacetKey = (typeof FACETS)[number][1];

const pick = <T extends object>(map: T, key: string): T[keyof T] | undefined =>
  key in map ? map[key as keyof T] : undefined;

/** The label of a value of a facet. */
function valueLabel(t: TFunction, facet: FacetKey, value: string): string {
  switch (facet) {
    case 'mark':
      return t(pick(MARK, value) ?? MARK.out);
    case 'quality':
      return t(pick(QUALITY, value) ?? 'admin.tv.filter.facets.quality.none');
    case 'prefix':
      return value
        ? t('admin.tv.filter.facets.prefix.value', { prefix: value })
        : t('admin.tv.filter.facets.prefix.none');
    default: {
      const [yes, no] = YES_NO[facet];
      return t(value === 'true' ? yes : no);
    }
  }
}

/** The chosen values of a field of the filter, as the facets name them. */
const chosenOf = (filter: EntryFilter, field: FacetField): string[] =>
  ((filter[field] ?? []) as readonly (string | boolean)[]).map(String);

/** The facets of the entries from the counts of page 0; a group's own list has no prefix. */
export function entryFacets(
  t: TFunction,
  facets: LiveListFacets | undefined,
  filter: EntryFilter,
  inGroup: boolean,
): Facet[] {
  return FACETS.filter(([field]) => !(inGroup && field === 'prefixes')).map(([field, key]) => {
    const counts: Record<string, number> = facets?.[field] ?? {};
    const selected = chosenOf(filter, field);
    const values = Object.keys(counts);
    for (const value of selected) if (!values.includes(value)) values.push(value);
    return {
      key: field,
      title: t(TITLES[key]),
      hint: key in HINTS ? t(HINTS[key as keyof typeof HINTS]) : undefined,
      selected,
      values: values.map((value) => ({
        value,
        label: valueLabel(t, key, value),
        count: counts[value] ?? 0,
      })),
    };
  });
}

/** The filter with a facet's new choice. */
export function withFacet(filter: EntryFilter, field: string, selected: string[]): EntryFilter {
  const next: EntryFilter = { ...filter };
  const key = field as FacetField;
  const booleans =
    key === 'new' ||
    key === 'changed' ||
    key === 'backup' ||
    key === 'sourceLogo' ||
    key === 'tvgId';
  if (selected.length === 0) {
    delete next[key];
    return next;
  }
  return {
    ...next,
    [key]: booleans ? selected.map((value) => value === 'true') : selected,
  };
}

interface ChannelPaneProps {
  /** The group open on the right, or null for every entry of the source. */
  group: LiveListGroup | null;
  draft: ListDraft;
  sourceId: number;
  filter: EntryFilter;
  onFilter: (filter: EntryFilter) => void;
  paged: PagedList<LiveListPage, LiveListEntry>;
  /** The rows the table draws, for the pages to read. */
  onRange: (span: PlaceRange) => void;
  number: Intl.NumberFormat;
  /** The mode of the open group as the controls show it. */
  mode: LiveListGroupMode | null;
  onMode: (mode: LiveListGroupMode) => void;
  /** Whether the group's exceptions are read before its mode changes: the modes wait. */
  modeBusy: boolean;
  /** The exceptions remembered for the open group while it is not «alle». */
  remembered: number;
  /** Marks or demarks entries (single ones or a range of loaded ones). */
  onMark: (entries: readonly LiveListEntry[], on: boolean) => void;
  /** «Alle n markieren / demarkieren» for every hit of the filter. */
  onMarkMatching: (on: boolean, count: number) => void;
  /** «Bei n nicht mehr «neu» zeigen». */
  onSeen: () => void;
  /** A refusal of an action of this pane (also a full draft); stays until closed. */
  refusal: string | null;
  onCloseRefusal: () => void;
  /** «Alle Gruppen» of the narrow view. */
  onBack: () => void;
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** The radio of «Alle Sender, ausser demarkierten», where «Wieder markieren» leaves the focus. */
  modeAllRef: RefObject<HTMLDivElement | null>;
}

/**
 * The channels of one group of the source, or of the whole source (mockup, right pane): the three
 * modes of the group with its exceptions, search and filters, the hits with «Alle n markieren /
 * demarkieren» and «Bei n nicht mehr «neu» zeigen», and the entries as a virtual table that is one
 * stop in the Tab order. Space marks; Shift+Space marks or demarks up to the row changed last.
 */
export function ChannelPane({
  group,
  draft,
  sourceId,
  filter,
  onFilter,
  paged,
  onRange,
  number,
  mode,
  onMode,
  modeBusy,
  remembered,
  onMark,
  onMarkMatching,
  onSeen,
  refusal,
  onCloseRefusal,
  onBack,
  titleRef,
  modeAllRef,
}: ChannelPaneProps) {
  const { t } = useTranslation();
  const first = paged.first.data;
  const matching = first?.matching ?? 0;
  const inGroup = group !== null;
  const [tableNode, setTableNode] = useState<HTMLDivElement | null>(null);
  const narrow = useNarrow(tableNode);
  const facets = entryFacets(t, first?.facets, filter, inGroup);

  // The search asks the server once typing rests.
  const [text, setText] = useState(filter.q ?? '');
  useSettledText(
    text,
    (typed) => {
      const q = typed.trim() || undefined;
      if (q !== filter.q) onFilter({ ...filter, q });
    },
    DRAFT_SETTLE_MS,
  );
  // A reset from outside («Alle Filter zurücksetzen», a chip) empties the field too.
  const [shownQ, setShownQ] = useState(filter.q);
  if (shownQ !== filter.q) {
    setShownQ(filter.q);
    if ((filter.q ?? '') !== text.trim()) setText(filter.q ?? '');
  }

  // The exceptions of a chosen group: the first six with «Wieder markieren».
  const exceptions = useQuery({
    ...previewLiveSourceListQuery(sourceId, {
      steps: [...draft.settled],
      filter: { sourceGroupIds: group ? [group.id] : [], marks: ['excepted'] },
      limit: 6,
    }),
    enabled: group !== null && mode === 'all' && group.exceptions > 0,
  });
  const excepted = mode === 'all' && group && group.exceptions > 0 ? exceptions.data : undefined;

  const marked = (entry: LiveListEntry) => {
    const shown = draft.shown(`e:${entry.id}`);
    return typeof shown === 'boolean' ? shown : entry.marked;
  };
  const stateText = (
    entry: LiveListEntry,
  ): { text: string; tone: 'changed' | 'taken' | 'muted' } | null => {
    const now = marked(entry);
    const changed = now !== entry.offered;
    const base = 'admin.tv.sourceList.channels.state';
    if (changed) {
      if (now) return { text: t(`${base}.joins`), tone: 'changed' };
      return {
        text: t(
          entry.mark === 'excepted' || mode === 'all'
            ? `${base}.becomesException`
            : `${base}.leaves`,
        ),
        tone: 'changed',
      };
    }
    if (entry.offered) return { text: t(`${base}.offered`), tone: 'taken' };
    if (entry.mark === 'excepted') return { text: t(`${base}.leftOut`), tone: 'muted' };
    return null;
  };

  // The row changed last, for Shift+Space.
  const last = useRef<{ index: number; on: boolean } | null>(null);
  // Another group, filter or search holds other rows at those places: the range starts anew.
  const scope = `${group?.id ?? ''}:${JSON.stringify(filter)}`;
  useEffect(() => {
    last.current = null;
  }, [scope]);
  const mark = (entry: LiveListEntry, on: boolean) => {
    const index = paged.slots.indexOf(entry);
    if (index >= 0) last.current = { index, on };
    onMark([entry], on);
  };
  const onRangeKey = (event: React.KeyboardEvent) => {
    if (event.key !== ' ' || !event.shiftKey) return;
    const place = (event.target as HTMLElement).closest<HTMLElement>('[data-place]');
    if (!place) return;
    event.preventDefault();
    event.stopPropagation();
    if (event.type !== 'keydown') return;
    const index = Number(place.dataset.place);
    const from = last.current ?? { index, on: true };
    const [low, high] = from.index < index ? [from.index, index] : [index, from.index];
    const range = paged.slots
      .slice(low, high + 1)
      .filter((entry): entry is LiveListEntry => entry !== undefined);
    last.current = { index, on: from.on };
    onMark(range, from.on);
  };

  const columns: DataColumn<LiveListEntry>[] = [
    {
      key: 'mark',
      width: '3rem',
      header: t('admin.tv.sourceList.channels.columns.marked'),
      hideHeader: true,
      cell: (entry) => (
        <SelectCheck
          label={t('admin.tv.sourceList.channels.mark', { name: entry.name })}
          isSelected={marked(entry)}
          onChange={(on) => mark(entry, on)}
        />
      ),
    },
    {
      key: 'name',
      header: t('admin.tv.columns.name'),
      rowHeader: true,
      cell: (entry) => (
        <span className={styles.entryName}>
          <span className={styles.groupTitle}>
            <span className={styles.clip} title={entry.ownName || entry.name}>
              {entry.ownName || entry.name}
            </span>
            {entry.new && <Chip tone="info">{t('admin.tv.sourceList.groups.new')}</Chip>}
            {entry.missing && (
              <Chip tone="warning">{t('admin.tv.filter.facets.state.missing')}</Chip>
            )}
          </span>
          {!inGroup && <span className={styles.groupMeta}>{entry.sourceGroupTitle}</span>}
          {narrow && (
            <span className={styles.groupMeta}>
              {t('admin.tv.sourceList.channels.facts', {
                logo: t(
                  entry.sourceLogo
                    ? 'admin.tv.sourceList.channels.yes'
                    : 'admin.tv.sourceList.channels.no',
                ),
                epg: t(
                  entry.tvgId
                    ? 'admin.tv.sourceList.channels.yes'
                    : 'admin.tv.sourceList.channels.no',
                ),
              })}
            </span>
          )}
        </span>
      ),
    },
    {
      key: 'logo',
      width: '5rem',
      header: t('admin.tv.sourceList.channels.columns.logo'),
      cell: (entry) => (
        <span className={entry.sourceLogo ? undefined : styles.muted}>
          {t(
            entry.sourceLogo
              ? 'admin.tv.sourceList.channels.yes'
              : 'admin.tv.sourceList.channels.no',
          )}
        </span>
      ),
    },
    {
      key: 'epg',
      width: '9rem',
      header: t('admin.tv.sourceList.channels.columns.epgId'),
      cell: (entry) => (
        <span className={entry.tvgId ? undefined : styles.muted}>
          {t(entry.tvgId ? 'admin.tv.sourceList.channels.yes' : 'admin.tv.sourceList.channels.no')}
        </span>
      ),
    },
    {
      key: 'state',
      width: '9rem',
      header: t('admin.tv.columns.state'),
      hideHeader: true,
      cell: (entry) => {
        const state = stateText(entry);
        return state ? (
          <span className={`${styles[state.tone]} ${styles.state}`}>{state.text}</span>
        ) : null;
      },
    },
  ];

  const newHits = first?.facets?.new?.true ?? 0;
  const narrowed = filterActive(filter);
  const modeHelp = {
    all: [
      t('admin.tv.sourceList.mode.allHelp'),
      mode !== 'all' && remembered > 0
        ? t('admin.tv.sourceList.mode.restored', { count: remembered })
        : null,
    ],
    marked: [
      t('admin.tv.sourceList.mode.markedHelp'),
      mode === 'all' && group && group.exceptions > 0
        ? t('admin.tv.sourceList.mode.kept', { count: group.exceptions })
        : null,
    ],
    none: [
      mode === 'all' && group && group.exceptions > 0
        ? t('admin.tv.sourceList.mode.kept', { count: group.exceptions })
        : null,
    ],
  };
  const help = (key: keyof typeof modeHelp) =>
    modeHelp[key].filter((line): line is string => line !== null).join(' ') || undefined;

  return (
    <section className={styles.pane} aria-labelledby="source-list-channels" data-results="">
      <div className={styles.paneHead}>
        <span className={styles.back}>
          <AriaButton variant="ghost" size="sm" icon="chevronLeft" onPress={onBack}>
            {t('admin.tv.sourceList.channels.back')}
          </AriaButton>
        </span>
        <h3 id="source-list-channels" ref={titleRef} tabIndex={-1} className={styles.paneTitle}>
          {group
            ? t('admin.tv.sourceList.channels.groupTitle', { name: group.title })
            : t('admin.tv.sourceList.channels.allTitle')}
        </h3>
        {group && (
          <Text tone="secondary">
            {t('admin.tv.sourceList.channels.count', { count: group.entries })}
          </Text>
        )}
      </div>
      {group && mode && (
        <div className={styles.mode} ref={modeAllRef} aria-busy={modeBusy || undefined}>
          <Choices
            legend={t('admin.tv.sourceList.mode.legend')}
            value={mode}
            onChange={(value) => onMode(value as LiveListGroupMode)}
            busy={modeBusy ? t('admin.tv.sourceList.mode.loading') : undefined}
            choices={[
              { value: 'all', label: t('admin.tv.sourceList.mode.all'), help: help('all') },
              {
                value: 'marked',
                label: t('admin.tv.sourceList.mode.marked'),
                help: help('marked'),
              },
              { value: 'none', label: t('admin.tv.sourceList.mode.none'), help: help('none') },
            ]}
          />
          {excepted && excepted.entries.length > 0 && (
            <div className={styles.exceptions}>
              <p className={styles.exceptionsTitle}>
                {t('admin.tv.sourceList.exceptions.title', { count: excepted.matching })}
              </p>
              <ul className={styles.exceptionList}>
                {excepted.entries.map((entry) => (
                  <li key={entry.id}>
                    <span className={styles.clip}>{entry.ownName || entry.name}</span>
                    <AriaButton
                      variant="ghost"
                      size="sm"
                      aria-label={t('admin.tv.sourceList.exceptions.remarkLabel', {
                        name: entry.name,
                      })}
                      onPress={() => onMark([entry], true)}
                    >
                      {t('admin.tv.sourceList.exceptions.remark')}
                    </AriaButton>
                  </li>
                ))}
              </ul>
              {excepted.matching > excepted.entries.length && (
                <Text tone="secondary">
                  {t('admin.tv.sourceList.exceptions.more', {
                    count: excepted.matching - excepted.entries.length,
                  })}
                </Text>
              )}
            </div>
          )}
        </div>
      )}
      <FacetPanel
        layout="compact"
        facets={facets}
        onChange={(field, selected) => onFilter(withFacet(filter, field, selected))}
        formatCount={(count) => number.format(count)}
        labels={{
          panel: t('admin.tv.filter.panel'),
          toggle: (active) =>
            active > 0
              ? t('admin.tv.filter.toggleActive', { count: active })
              : t('admin.tv.filter.toggle'),
          none: t('admin.tv.filter.summaryAll'),
          summary: (labels) =>
            labels.length > 2
              ? t('admin.tv.filter.summaryMore', {
                  names: labels.slice(0, 2).join(t('admin.tv.removal.listSeparator')),
                  count: labels.length - 2,
                })
              : labels.join(t('admin.tv.removal.listSeparator')),
          searchIn: (title) => t('admin.tv.filter.facetSearch', { facet: title }),
          showAll: (count) => t('admin.tv.filter.showAll', { count }),
          showLess: t('admin.tv.filter.showLess'),
          noMatch: t('admin.tv.filter.noValue'),
        }}
        search={
          <TextField
            label={t(
              inGroup
                ? 'admin.tv.sourceList.channels.searchGroup'
                : 'admin.tv.sourceList.channels.searchAll',
            )}
            type="search"
            placeholder={t('admin.tv.sourceList.channels.searchPlaceholder')}
            description={t('admin.tv.sourceList.channels.searchHelp')}
            value={text}
            maxLength={LIST_SEARCH_MAX}
            autoComplete="off"
            onChange={setText}
          />
        }
      />
      <FacetSummary
        hitCount={t('admin.tv.sourceList.channels.hits', { count: matching })}
        hitContext={t(
          inGroup
            ? 'admin.tv.sourceList.channels.hitsInGroup'
            : 'admin.tv.sourceList.channels.hitsInList',
        )}
        facets={facets}
        onChange={(field, selected) => onFilter(withFacet(filter, field, selected))}
        extraChips={
          filter.q
            ? [
                {
                  key: 'q',
                  label: t('admin.tv.filter.chips.search', { query: filter.q }),
                  removeLabel: t('admin.tv.filter.chips.searchRemove', { query: filter.q }),
                  onRemove: () => onFilter({ ...filter, q: undefined }),
                },
              ]
            : []
        }
        onReset={() => onFilter({})}
        labels={{
          group: t('admin.tv.filter.chips.label'),
          chip: (facet, value) => t('admin.tv.filter.chips.value', { facet, value }),
          remove: (facet, value) => t('admin.tv.filter.chips.valueRemove', { facet, value }),
          reset: t('admin.tv.filter.reset'),
        }}
      />
      {matching > 0 && (
        <div className={styles.hitActions}>
          <AriaButton variant="ghost" size="sm" onPress={() => onMarkMatching(true, matching)}>
            {t('admin.tv.sourceList.channels.markAll', { count: matching })}
          </AriaButton>
          <AriaButton variant="ghost" size="sm" onPress={() => onMarkMatching(false, matching)}>
            {t('admin.tv.sourceList.channels.demarkAll', { count: matching })}
          </AriaButton>
          {newHits > 0 && (
            <AriaButton variant="ghost" size="sm" onPress={onSeen}>
              {t('admin.tv.sourceList.channels.seen', { count: newHits })}
            </AriaButton>
          )}
        </div>
      )}
      {refusal && (
        <div role="alert" className={styles.refusal}>
          <Notice
            tone="danger"
            live={false}
            actions={
              <AriaButton variant="ghost" size="sm" onPress={onCloseRefusal}>
                {t('common.close')}
              </AriaButton>
            }
          >
            {refusal}
          </Notice>
        </div>
      )}
      {paged.first.isError && <Notice tone="danger" title={listErrorText(t, paged.first.error)} />}
      {paged.first.isPending ? (
        <Skeleton shape="block" />
      ) : matching === 0 ? (
        <div className={styles.empty}>
          <Text tone="secondary">
            {t(
              narrowed
                ? 'admin.tv.sourceList.channels.emptyFiltered'
                : 'admin.tv.sourceList.channels.emptyGroup',
            )}
          </Text>
          {narrowed && (
            <AriaButton size="sm" onPress={() => onFilter({})}>
              {t('admin.tv.filter.reset')}
            </AriaButton>
          )}
        </div>
      ) : (
        <div
          ref={setTableNode}
          className={styles.entryTable}
          onKeyDownCapture={onRangeKey}
          onKeyUpCapture={onRangeKey}
        >
          <DataTable
            caption={
              group
                ? t('admin.tv.sourceList.channels.tableGroup', { name: group.title })
                : t('admin.tv.sourceList.channels.table')
            }
            columns={
              narrow
                ? columns.flatMap((column) =>
                    column.key === 'logo' || column.key === 'epg'
                      ? []
                      : column.key === 'state'
                        ? // «wird Ausnahme» on one line in the medium weight, with the padding.
                          [{ ...column, width: '8.5rem' }]
                        : [column],
                  )
                : columns
            }
            rows={paged.slots}
            rowKey={(entry) => String(entry.id)}
            layout="fixed"
            virtual={matching > PAGED_LIST_VIRTUAL_FROM}
            rowKeys
            onRange={onRange}
          />
        </div>
      )}
      {paged.failed && (
        <Notice
          tone="danger"
          title={t('library.page.pageFailed')}
          actions={
            <AriaButton icon="refresh" onPress={paged.retry}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
    </section>
  );
}
