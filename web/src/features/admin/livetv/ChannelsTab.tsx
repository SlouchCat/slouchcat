import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearch } from '@tanstack/react-router';
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
} from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import type { AdminTvSearch } from '@/app/router';
import { intlLocale } from '@/i18n';
import {
  allLoadedSelected,
  clearSelection,
  emptySelection,
  isSelected,
  offersAllHits,
  selectAllHits,
  selectedCount,
  selectLoaded,
  selectRange,
  SELECTION_IDS_MAX,
  toggleRow,
  type Selection,
} from '@/lib/selection';
import { rangeBySize, usePagedList, type PlaceRange } from '@/lib/pagedList';
import { AppLink, Chip, Notice, SelectField, Skeleton, Text, VisuallyHidden } from '@/ui';
import {
  AriaButton,
  BulkBar,
  DataTable,
  FacetPanel,
  FacetSummary,
  SelectCheck,
  Switch,
  TextField,
  afterRender,
  focusTitleIfLost,
  type BulkAction,
  type DataColumn,
  type StatusMessage,
  type SummaryChip,
} from '@/ui/aria';
import { BulkGroupDialog, type GroupShare } from './BulkGroupDialog';
import { ChannelDialog } from './ChannelDialog';
import { Underway } from './Underway';
import { AddDialog, hasList } from './channels/AddDialog';
import {
  bulkRefusal,
  bulkTarget,
  idsTarget,
  selectionChanged,
  type BulkTarget,
  type Refusal,
} from './channels/bulk';
import {
  buildFacets,
  emptyFilter,
  isFiltered,
  requestFilter,
  withFacet,
  type ChannelFilter,
} from './channels/filter';
import { GuideDialog } from './channels/GuideDialog';
import { filterFromSearch, searchFromFilter, searchKey } from './channels/search';
import { idsMatching } from './channels/matching';
import { NumberDialog } from './channels/NumberDialog';
import { OffDialog } from './channels/OffDialog';
import { TakeOutDialog } from './channels/TakeOutDialog';
import styles from './channels/Channels.module.css';
import {
  adminChannelsSource,
  invalidateLiveTv,
  liveEpgQuery,
  liveGroupsQuery,
  liveOfferedSourceGroupsQuery,
  liveSourcesQuery,
  updateLiveChannelsOnce,
  type LiveAdminChannel,
  type LiveAdminChannelSort,
  type LiveChannelsUpdate,
  type LiveChannelsUpdated,
  type LiveRemovalViewer,
} from './queries';
import { listErrorText } from './listErrors';

/** Typing waits this long before the list follows. */
const DEBOUNCE_MS = 300;
/** The search's limits (contract: 200 characters, 10 words). */
const Q_MAX_LENGTH = 200;
const Q_MAX_WORDS = 10;
/** From this many channels of one source in the offer the page suggests tidying up (20.3.5). */
const CLEANUP_FROM = 2000;
const DAY_MS = 86_400_000;
/** The Gruppen column needs this width; narrower, the groups stand in the line below the name. */
const GROUPS_COLUMN = '(width >= 1400px)';
/** The filter column stands beside the list from here (the administration's sidebar takes room). */
const FILTER_COLUMN = '(width >= 1400px)';

const SORTS = ['number', 'name', 'source'] as const satisfies readonly LiveAdminChannelSort[];

/** The bulk actions of the bar, in the mockup's order. */
type BulkKey =
  'on' | 'off' | 'addGroup' | 'removeGroup' | 'warmOn' | 'warmOff' | 'number' | 'guide' | 'takeOut';

type Dialog =
  | { kind: 'group'; action: 'add' | 'remove'; target: BulkTarget; shares: GroupShare[] }
  | { kind: 'number' | 'guide' | 'takeOut'; target: BulkTarget }
  | {
      kind: 'off';
      target: BulkTarget;
      name?: string;
      watching: LiveRemovalViewer[];
      watchingCount: number;
      fromRow: boolean;
    };

/** A refused action of a row: under its name until closed; the focus goes back to `control`. */
interface RowRefusal {
  id: number;
  refusal: Refusal;
  control: HTMLElement | null;
}

/** The filter before a change, for what of the selection still matches (matching.ts). */
interface FilterChange {
  key: string;
  selection: Selection<number>;
  oldLoaded: number[];
  oldTotal: number;
}

function useMatches(query: string): boolean {
  const [matches, setMatches] = useState(
    () => typeof window.matchMedia !== 'function' || window.matchMedia(query).matches,
  );
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') return;
    const list = window.matchMedia(query);
    const update = () => setMatches(list.matches);
    list.addEventListener('change', update);
    return () => list.removeEventListener('change', update);
  }, [query]);
  return matches;
}

/** The letters of the logo tile of a channel without a picture. */
const initials = (name: string) =>
  name
    .replace(/^[A-Z]{2,3}\s*[:|]\s*/, '')
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((word) => word[0]?.toLocaleUpperCase() ?? '')
    .join('');

const words = (text: string) => text.trim().split(/\s+/).filter(Boolean).length;

interface ChannelsTabProps {
  /** The page's h1: it takes the focus when its control went (a row left the list, ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
}

/**
 * «Sender» (concept 31 package 14, 20.3.5 to 20.3.8; the mockup 31-live-tv-senderverwaltung):
 * the offer of every source, searched and narrowed by facets whose counts come from the server,
 * read in windows (never whole). A selection is the chosen rows, or «Alle n Treffer» of the filter
 * without the rows taken out; after a filter change what still matches stays chosen and the page
 * says how many fell out. The bar's actions go to the server in one request each; a refusal of a
 * row stands under it, one of the bar in the bar.
 */
export function ChannelsTab({ titleRef, onMessage }: ChannelsTabProps) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  const day = useMemo(
    () =>
      new Intl.DateTimeFormat(intlLocale(i18n.language), {
        dateStyle: 'medium',
        timeStyle: 'short',
      }),
    [i18n.language],
  );
  const groupsColumn = useMatches(GROUPS_COLUMN);
  const filterColumn = useMatches(FILTER_COLUMN);
  // «Fehlt seit n Tagen» counts from the page's opening.
  const [now] = useState(() => Date.now());

  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);

  // The search field and the filter; the search follows the typing after a pause. The filter
  // starts from the address (the tiles of «Programmdaten» link with `?epg=`) and stands in it.
  const address: AdminTvSearch = useSearch({ strict: false });
  const navigate = useNavigate();
  const [entry] = useState(() => filterFromSearch(address));
  const [text, setText] = useState(entry.q);
  const tooManyWords = words(text) > Q_MAX_WORDS;
  const [filter, setFilter] = useState<ChannelFilter>(entry);
  const [sort, setSort] = useState<LiveAdminChannelSort>('number');
  const request = useMemo(() => requestFilter(filter), [filter]);
  const filterKey = JSON.stringify(request);

  // The list in windows: page 0 with the counts, the other pages near the view.
  const [span, setSpan] = useState<PlaceRange>({ start: 0, end: 0 });
  const source = useMemo(() => adminChannelsSource(request, sort), [request, sort]);
  const list = usePagedList(source, rangeBySize(span));
  const page = list.first.data;
  const current = list.first.isSuccess && !list.first.isPlaceholderData;
  const matching = page?.matching ?? 0;
  const offered = page?.total ?? 0;

  const sources = useQuery(liveSourcesQuery);
  const sourceList = useMemo(() => sources.data ?? [], [sources.data]);
  const groups = useQuery(liveGroupsQuery);
  const groupList = useMemo(() => groups.data ?? [], [groups.data]);
  const epg = useQuery(liveEpgQuery);
  const listSources = sourceList.filter(hasList);
  const needsGroupTitles = Object.keys(page?.facets?.sourceGroups ?? {}).length > 0;
  const groupTitles = useQueries({
    queries: listSources.map((s) => ({
      ...liveOfferedSourceGroupsQuery(s.id),
      enabled: needsGroupTitles,
    })),
    combine: (results) =>
      Object.assign({}, ...results.map((result) => result.data ?? {})) as Record<string, string>,
  });

  // Every channel the page has seen by id: names and groups of chosen rows not drawn any more
  // (read in handlers and dialogs only).
  const seen = useRef(new Map<number, LiveAdminChannel>());
  useEffect(() => {
    for (const channel of list.slots) if (channel) seen.current.set(channel.id, channel);
  }, [list.slots]);
  const loadedIds = useMemo(
    () => list.slots.filter((c): c is LiveAdminChannel => c !== undefined).map((c) => c.id),
    [list.slots],
  );
  const rowIds = useMemo(() => list.slots.map((c) => c?.id), [list.slots]);

  // The selection, and what a filter change left of it.
  const [selection, setSelection] = useState<Selection<number>>(emptySelection);
  const [info, setInfo] = useState<string | undefined>();
  const chosen = selectedCount(selection, matching);
  // The view as last drawn, for a filter change from a handler or the search's pause.
  const latest = useRef({ selection, loaded: loadedIds, total: matching, filter });
  useEffect(() => {
    latest.current = { selection, loaded: loadedIds, total: matching, filter };
  });
  const [change, setChange] = useState<FilterChange | null>(null);
  const keeping = change !== null;
  /** Every change of search and filters: what of the selection still matches is checked after. */
  const changeFilter = useCallback((next: (previous: ChannelFilter) => ChannelFilter) => {
    const now = latest.current;
    const updated = next(now.filter);
    const key = JSON.stringify(requestFilter(updated));
    if (key === JSON.stringify(requestFilter(now.filter))) {
      setFilter(updated);
      return;
    }
    setFilter(updated);
    setChange((pending) =>
      pending
        ? { ...pending, key }
        : selectedCount(now.selection, now.total) > 0
          ? { key, selection: now.selection, oldLoaded: now.loaded, oldTotal: now.total }
          : null,
    );
  }, []);

  // The filter in the address: a change of the page replaces the entry (no step of Back per
  // keystroke); a change of the address from outside (Back, Forward, a link) becomes the filter.
  const addressKey = searchKey(address);
  const filterAddress = useMemo(() => searchFromFilter(filter), [filter]);
  const filterAddressKey = searchKey(filterAddress);
  const written = useRef({
    filter: filterAddressKey,
    address: addressKey,
    ours: new Set<string>(),
  });
  useEffect(() => {
    const seen = written.current;
    if (filterAddressKey === seen.filter) return;
    seen.filter = filterAddressKey;
    if (filterAddressKey === seen.address) return;
    seen.ours.add(filterAddressKey);
    void navigate({
      to: '.',
      replace: true,
      search: ((previous: AdminTvSearch) => ({
        ...previous,
        q: filterAddress.q,
        epg: filterAddress.epg,
        addedSince: filterAddress.addedSince,
      })) as never,
    });
  }, [filterAddress, filterAddressKey, navigate]);
  useEffect(() => {
    const seen = written.current;
    if (addressKey === seen.address) return;
    seen.address = addressKey;
    if (seen.ours.delete(addressKey) || addressKey === seen.filter) return;
    const next = filterFromSearch(address);
    setText(next.q);
    changeFilter(() => next);
  }, [address, addressKey, changeFilter]);

  useEffect(() => {
    if (tooManyWords) return;
    const timer = window.setTimeout(() => {
      const q = text.trim();
      changeFilter((previous) => (previous.q === q ? previous : { ...previous, q }));
    }, DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [changeFilter, text, tooManyWords]);
  useEffect(() => {
    if (!change || change.key !== filterKey || !current) return;
    let stale = false;
    const before = selectedCount(change.selection, change.oldTotal);
    const candidates =
      change.selection.mode === 'ids'
        ? [...change.selection.ids]
        : change.oldLoaded.filter(
            (id) => !(change.selection.mode === 'filter' && change.selection.except.has(id)),
          );
    // The server counts the hits of the new filter outside a set (a dry run, nothing stored).
    const countOutside = async (ids: readonly number[]) =>
      (
        await updateLiveChannelsOnce({
          // A dry run ignores `expected`.
          selection: { filter: request, exceptIds: [...ids], expected: 0 },
          enabled: true,
          dryRun: true,
        })
      ).updated;
    idsMatching(candidates, matching, countOutside, SELECTION_IDS_MAX)
      .then((kept) => {
        if (stale) return;
        const dropped = Math.max(0, before - kept.size);
        setSelection({ mode: 'ids', ids: kept, anchor: null });
        setInfo(
          dropped === 0
            ? undefined
            : kept.size === 0
              ? t('admin.tv.channelList.selection.cleared', { count: before })
              : t('admin.tv.channelList.selection.dropped', {
                  count: dropped,
                  kept: t('admin.tv.channelList.selection.kept', { count: kept.size }),
                }),
        );
      })
      .catch(() => {
        if (stale) return;
        // Not checkable: nothing stays chosen that the page cannot vouch for.
        setSelection(clearSelection());
        setInfo(t('admin.tv.channelList.selection.cleared', { count: before }));
      })
      .finally(() => {
        if (!stale) setChange(null);
      });
    return () => {
      stale = true;
    };
  }, [change, current, filterKey, matching, request, t]);

  // The dialogs and the refusals.
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [editing, setEditing] = useState<LiveAdminChannel | null>(null);
  const [adding, setAdding] = useState(false);
  const [refusal, setRefusal] = useState<Refusal | null>(null);
  const [rowRefusal, setRowRefusal] = useState<RowRefusal | null>(null);

  // After a change: the lists anew, and the focus on the h1 when its control left with its row.
  const refresh = useCallback(async () => {
    await invalidateLiveTv(queryClient);
    const signal = unmounted.current?.signal;
    await afterRender(signal);
    if (!signal?.aborted) focusTitleIfLost(titleRef);
  }, [queryClient, titleRef]);

  /** The target of a bulk action: the selection now, with the number the bar shows. */
  const target = (): BulkTarget => bulkTarget(selection, request, chosen);

  const doneText = (
    key: BulkKey,
    result: LiveChannelsUpdated,
    extra: { name?: string; from?: number } = {},
  ) => {
    const count = result.updated;
    const base = 'admin.tv.channelList.bulk.done';
    const main = (() => {
      switch (key) {
        case 'takeOut':
          return result.groupsDropped?.length
            ? t(`${base}.takeOutDropped`, {
                count,
                groups: t(`${base}.groups`, { count: result.groupsDropped.length }),
              })
            : t(`${base}.takeOut`, { count });
        case 'addGroup':
        case 'removeGroup':
          return t(`${base}.${key}`, { count, name: extra.name });
        case 'number':
          return t(`${base}.number`, { count, number: extra.from });
        case 'on':
          return t('admin.tv.channelList.bulk.done.on', { count });
        case 'off':
          return t('admin.tv.channelList.bulk.done.off', { count });
        case 'warmOn':
          return t('admin.tv.channelList.bulk.done.warmOn', { count });
        case 'warmOff':
          return t('admin.tv.channelList.bulk.done.warmOff', { count });
        default:
          return t('admin.tv.channels.bulkDone', { count });
      }
    })();
    return result.skipped
      ? `${main} ${t(`${base}.skippedSingle`, { count: result.skipped })}`
      : main;
  };

  /** A finished bulk action: its line, the selection gone, the lists anew. */
  const finished = (text: string) => {
    onMessage(text);
    setSelection(clearSelection());
    setInfo(undefined);
    setRefusal(null);
    setDialog(null);
    void refresh();
  };

  /** A refused bulk action: in the bar; changed hits reload the list and its counts. */
  const refused = (error: unknown) => {
    setRefusal(bulkRefusal(t, error, sourceList));
    if (selectionChanged(error)) void invalidateLiveTv(queryClient);
  };

  const bulk = useMutation({
    mutationFn: ({
      change: body,
      to,
    }: {
      key: BulkKey;
      change: LiveChannelsUpdate;
      to: BulkTarget;
    }) => updateLiveChannelsOnce({ ...to.body, ...body }),
    onSuccess: (result, { key }) => finished(doneText(key, result)),
    onError: refused,
  });

  // «Ausschalten» asks only while someone watches: the dry run says who.
  const offCheck = useMutation({
    mutationFn: (to: BulkTarget) =>
      updateLiveChannelsOnce({ ...to.body, enabled: false, dryRun: true }),
  });

  const runOff = (
    to: BulkTarget,
    fromRow?: { id: number; name: string; control: HTMLElement | null },
  ) => {
    offCheck.mutate(to, {
      onSuccess: (plan) => {
        const watchingCount = plan.watchingCount ?? plan.watching?.length ?? 0;
        if (watchingCount > 0) {
          setDialog({
            kind: 'off',
            target: to,
            ...(fromRow ? { name: fromRow.name } : {}),
            watching: plan.watching ?? [],
            watchingCount,
            fromRow: fromRow !== undefined,
          });
        } else if (fromRow) {
          row.mutate({ channel: fromRow, change: { enabled: false }, control: fromRow.control });
        } else {
          bulk.mutate({ key: 'off', change: { enabled: false }, to });
        }
      },
      onError: (error) => {
        if (fromRow)
          setRowRefusal({
            id: fromRow.id,
            refusal: bulkRefusal(t, error, sourceList),
            control: fromRow.control,
          });
        else refused(error);
      },
    });
  };

  // The switches of a row: one request with its id; a refusal stands under the row.
  const row = useMutation({
    mutationFn: ({
      channel,
      change: body,
    }: {
      channel: { id: number; name: string };
      change: LiveChannelsUpdate;
      control: HTMLElement | null;
    }) => updateLiveChannelsOnce({ ...idsTarget([channel.id]).body, ...body }),
    onSuccess: (_result, { channel, change: body }) => {
      setRowRefusal(null);
      onMessage(
        'enabled' in body
          ? t(body.enabled ? 'admin.tv.channels.switchedOn' : 'admin.tv.channels.switchedOff', {
              name: channel.name,
            })
          : t(body.keepWarm ? 'admin.tv.channels.warmOn' : 'admin.tv.channels.warmOff', {
              name: channel.name,
            }),
      );
      void refresh();
    },
    onError: (error, { channel, control }) =>
      setRowRefusal({ id: channel.id, refusal: bulkRefusal(t, error, sourceList), control }),
  });

  const closeRowRefusal = () => {
    const back = rowRefusal?.control;
    setRowRefusal(null);
    queueMicrotask(() => {
      if (back?.isConnected) back.focus();
      else focusTitleIfLost(titleRef);
    });
  };

  /** The groups the chosen channels stand in, with their number («Aus Gruppe …»). */
  const shares = (): GroupShare[] => {
    if (selection.mode === 'filter') {
      return Object.entries(page?.facets?.groups ?? {})
        .filter(([id, count]) => id !== '0' && count > 0)
        .map(([id, count]) => ({ id: Number(id), count }));
    }
    const counts = new Map<number, number>();
    for (const id of selection.ids) {
      for (const group of seen.current.get(id)?.groupIds ?? []) {
        counts.set(group, (counts.get(group) ?? 0) + 1);
      }
    }
    return [...counts].map(([id, count]) => ({ id, count }));
  };

  const onBulk = (key: string) => {
    setRefusal(null);
    const to = target();
    switch (key as BulkKey) {
      case 'on':
        return bulk.mutate({ key: 'on', change: { enabled: true }, to });
      case 'off':
        return runOff(to);
      case 'warmOn':
        return bulk.mutate({ key: 'warmOn', change: { keepWarm: true }, to });
      case 'warmOff':
        return bulk.mutate({ key: 'warmOff', change: { keepWarm: false }, to });
      case 'addGroup':
        return setDialog({ kind: 'group', action: 'add', target: to, shares: [] });
      case 'removeGroup':
        return setDialog({ kind: 'group', action: 'remove', target: to, shares: shares() });
      case 'number':
      case 'guide':
      case 'takeOut':
        return setDialog({ kind: key as 'number' | 'guide' | 'takeOut', target: to });
    }
  };

  const numberOf = (channelName: string) =>
    [...seen.current.values()].find((c) => c.name === channelName)?.number;

  // Shift with a click on a box, and Shift+Space in a row: the range from the last chosen row.
  const shiftClick = useRef(false);
  const choose = (id: number, index: number, on: boolean) => {
    setSelection((previous) =>
      shiftClick.current
        ? selectRange(previous, index, rowIds, on)
        : toggleRow(previous, id, index, on),
    );
    shiftClick.current = false;
  };
  const onTableKey = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== ' ' || !event.shiftKey) return;
    const place = (event.target as HTMLElement).closest<HTMLElement>('tr[data-place]')?.dataset
      .place;
    if (place === undefined) return;
    event.preventDefault();
    event.stopPropagation();
    if (event.type === 'keydown' && !event.repeat) {
      setSelection((previous) => selectRange(previous, Number(place), rowIds));
    }
  };

  const sourceName = (id: number) => sourceList.find((s) => s.id === id)?.name ?? '';
  const groupNames = (channel: LiveAdminChannel) =>
    channel.groupIds
      .map((id) => groupList.find((group) => group.id === id)?.name)
      .filter((name): name is string => name !== undefined)
      .join(t('format.listSeparator'));
  const guideSourceName = (id?: number) =>
    id === undefined ? undefined : epg.data?.sources.find((s) => s.id === id)?.name;
  const GUIDE_LABEL = {
    id: 'byId',
    name: 'byName',
    manual: 'manual',
    none: 'none',
    stale: 'stale',
  } as const;

  const columns: DataColumn<LiveAdminChannel>[] = [
    {
      key: 'select',
      header: t('admin.tv.channels.columns.select'),
      hideHeader: true,
      width: '3rem',
      cell: (channel) => (
        <SelectCheck
          label={t('admin.tv.channels.selectLabel', { name: channel.name })}
          isSelected={isSelected(selection, channel.id)}
          onChange={(on) => choose(channel.id, list.slots.indexOf(channel), on)}
        />
      ),
    },
    {
      key: 'number',
      width: '4.5rem',
      header: t('admin.tv.channelList.columns.number'),
      align: 'end',
      cell: (channel) => channel.number,
    },
    {
      key: 'name',
      header: t('admin.tv.channels.columns.name'),
      rowHeader: true,
      cell: (channel) => {
        const days = channel.missingSince
          ? Math.max(1, Math.floor((now - Date.parse(channel.missingSince)) / DAY_MS))
          : 0;
        const sub = [
          sourceName(channel.sourceId),
          channel.sourceGroupTitle,
          ...(groupsColumn
            ? []
            : [
                t('admin.tv.channelList.row.groups', {
                  list: groupNames(channel) || t('admin.tv.channelList.row.groupsNone'),
                }),
              ]),
        ]
          .filter(Boolean)
          .join(' · ');
        const refused = rowRefusal?.id === channel.id ? rowRefusal : null;
        return (
          <div>
            <span className={styles.nameCell}>
              <span className={styles.logo} aria-hidden="true">
                {initials(channel.name)}
              </span>
              <span className={styles.nameText}>
                <span className={styles.name}>{channel.name}</span>
                <span className={styles.sub}>{sub}</span>
                {(days > 0 || channel.unplayable || channel.groupHidden) && (
                  <span className={styles.marks}>
                    {days > 0 && (
                      <Chip tone="warning">
                        {t('admin.tv.channelList.row.missingSince', { count: days })}
                      </Chip>
                    )}
                    {channel.unplayable && (
                      <Chip tone="danger">{t('admin.tv.channels.states.unplayable')}</Chip>
                    )}
                    {channel.groupHidden && (
                      <Chip tone="warning">{t('admin.tv.channels.states.groupHidden')}</Chip>
                    )}
                  </span>
                )}
              </span>
            </span>
            {refused && (
              <div className={styles.rowRefusal}>
                <Notice
                  tone="danger"
                  title={refused.refusal.title}
                  actions={
                    <AriaButton variant="secondary" size="sm" onPress={closeRowRefusal}>
                      {t('common.close')}
                    </AriaButton>
                  }
                >
                  {refused.refusal.text}
                </Notice>
              </div>
            )}
          </div>
        );
      },
    },
    ...(groupsColumn
      ? [
          {
            key: 'groups',
            width: '13%',
            header: t('admin.tv.channels.columns.groups'),
            cell: (channel: LiveAdminChannel) => (
              <span className={styles.clip}>{groupNames(channel) || '–'}</span>
            ),
          },
        ]
      : []),
    {
      key: 'guide',
      width: '8.5rem',
      header: t('admin.tv.channelList.columns.guide'),
      cell: (channel) => {
        const from = guideSourceName(channel.epgSourceId);
        return (
          <span className={styles.guide}>
            <span className={styles.clip}>
              {t(`admin.tv.filter.facets.guide.${GUIDE_LABEL[channel.epgMode]}`)}
            </span>
            {from && channel.epgMode !== 'none' && (
              <span className={`${styles.muted} ${styles.clip}`}>{from}</span>
            )}
          </span>
        );
      },
    },
    {
      key: 'enabled',
      width: '4.5rem',
      header: t('admin.tv.channels.columns.enabled'),
      cell: (channel) => (
        <Switch
          isSelected={channel.enabled}
          onChange={(enabled) => {
            const control = document.activeElement as HTMLElement | null;
            if (enabled) row.mutate({ channel, change: { enabled }, control });
            else runOff(idsTarget([channel.id]), { id: channel.id, name: channel.name, control });
          }}
        >
          <VisuallyHidden>
            {t('admin.tv.channels.enabledLabel', { name: channel.name })}
          </VisuallyHidden>
        </Switch>
      ),
    },
    {
      key: 'keepWarm',
      width: '7rem',
      header: t('admin.tv.channels.columns.keepWarm'),
      cell: (channel) => (
        <Switch
          isSelected={channel.keepWarm}
          onChange={(keepWarm) =>
            row.mutate({
              channel,
              change: { keepWarm },
              control: document.activeElement as HTMLElement | null,
            })
          }
        >
          <VisuallyHidden>
            {t('admin.tv.channels.keepWarmLabel', { name: channel.name })}
          </VisuallyHidden>
        </Switch>
      ),
    },
    {
      key: 'actions',
      width: '8rem',
      header: t('admin.tv.channels.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (channel) => (
        <AriaButton
          variant="ghost"
          size="sm"
          aria-label={t('admin.tv.channelList.row.editLabel', { name: channel.name })}
          onPress={() => setEditing(channel)}
        >
          {t('admin.tv.edit')}
        </AriaButton>
      ),
    },
  ];

  // The facets with names and counts, the chips besides them.
  const facets = buildFacets(t, filter, page?.facets, {
    sources: sourceList,
    groups: groupList,
    sourceGroups: groupTitles,
  });
  const onFacet = (key: string, selected: string[]) =>
    changeFilter((previous) => withFacet(previous, key, selected));
  const resetFilters = () => {
    setText('');
    changeFilter(() => emptyFilter);
  };
  const sinceLabel = filter.addedSince
    ? t('admin.tv.filter.chips.value', {
        facet: t('admin.tv.filter.facets.addedSince.title'),
        value: day.format(new Date(filter.addedSince)),
      })
    : null;
  const extraChips: SummaryChip[] = [
    ...(filter.q
      ? [
          {
            key: 'q',
            label: t('admin.tv.filter.chips.search', { query: filter.q }),
            removeLabel: t('admin.tv.filter.chips.searchRemove', { query: filter.q }),
            onRemove: () => {
              setText('');
              changeFilter((previous) => ({ ...previous, q: '' }));
            },
          },
        ]
      : []),
    ...(sinceLabel
      ? [
          {
            key: 'addedSince',
            label: sinceLabel,
            removeLabel: t('admin.tv.filter.chips.onlyRemove', { label: sinceLabel }),
            onRemove: () =>
              changeFilter((previous) => ({ q: previous.q, facets: previous.facets })),
          },
        ]
      : []),
  ];

  const actions: BulkAction[] = [
    { key: 'on', label: t('admin.tv.channelList.bulk.on') },
    { key: 'off', label: t('admin.tv.channelList.bulk.off') },
    { key: 'addGroup', label: t('admin.tv.channelList.bulk.addGroup') },
    { key: 'removeGroup', label: t('admin.tv.channelList.bulk.removeGroup') },
    { key: 'warmOn', label: t('admin.tv.channelList.bulk.warmOn') },
    { key: 'warmOff', label: t('admin.tv.channelList.bulk.warmOff') },
    { key: 'number', label: t('admin.tv.channelList.bulk.number') },
    { key: 'guide', label: t('admin.tv.channelList.bulk.guide') },
    { key: 'takeOut', label: t('admin.tv.channelList.bulk.takeOut'), variant: 'dangerQuiet' },
  ];

  // Sources with very much in the offer: the way to tidy up in their channel list.
  const crowded = sourceList.filter((s) => (s.offer?.offered ?? 0) >= CLEANUP_FROM);
  const outside = filter.q ? (page?.outside ?? []).filter((o) => o.entries > 0) : [];

  const searchField = (
    <TextField
      type="search"
      label={t('admin.tv.filter.search')}
      description={t('admin.tv.filter.searchHelp')}
      value={text}
      onChange={setText}
      maxLength={Q_MAX_LENGTH}
      isInvalid={tooManyWords}
      validationBehavior="aria"
      validate={() => (tooManyWords ? t('admin.tv.filter.tooManyWords') : null)}
      autoComplete="off"
    />
  );

  const allChosenLoaded = allLoadedSelected(selection, loadedIds);

  return (
    <div className={styles.tab}>
      {crowded.map((s) => (
        <Notice
          key={s.id}
          tone="info"
          live={false}
          title={t('admin.tv.channelList.cleanup.title', {
            name: s.name,
            channels: s.offer?.offered ?? 0,
            groups: groupList.filter((g) => g.originSourceId === s.id).length,
          })}
          actions={
            <AppLink href={paths.adminTvSource(s.id)}>
              {t('admin.tv.channelList.cleanup.action')}
            </AppLink>
          }
        >
          {t('admin.tv.channelList.cleanup.body')}
        </Notice>
      ))}
      <Underway
        onShow={(since) => changeFilter((previous) => ({ ...previous, addedSince: since }))}
      />
      <div className={styles.work}>
        <div className={styles.filterColumn}>
          <FacetPanel
            facets={facets}
            onChange={onFacet}
            layout={filterColumn ? 'auto' : 'compact'}
            formatCount={(count) => number.format(count)}
            search={searchField}
            labels={{
              panel: t('admin.tv.filter.panel'),
              toggle: (active) =>
                active > 0
                  ? t('admin.tv.filter.toggleActive', { count: active })
                  : t('admin.tv.filter.toggle'),
              none: t('admin.tv.filter.summaryAll'),
              summary: (labels) =>
                labels.length <= 2
                  ? labels.join(t('format.listSeparator'))
                  : t('admin.tv.filter.summaryMore', {
                      names: labels.slice(0, 2).join(t('format.listSeparator')),
                      count: labels.length - 2,
                    }),
              searchIn: (facet) => t('admin.tv.filter.facetSearch', { facet }),
              showAll: (count) => t('admin.tv.filter.showAll', { count }),
              showLess: t('admin.tv.filter.showLess'),
              noMatch: t('admin.tv.filter.noValue'),
            }}
          />
        </div>
        <div className={styles.results}>
          <div className={styles.head}>
            <FacetSummary
              hitCount={t('admin.tv.channelList.count', { count: matching })}
              hitContext={t('admin.tv.channelList.ofTotal', { total: offered })}
              facets={facets}
              onChange={onFacet}
              extraChips={extraChips}
              onReset={resetFilters}
              labels={{
                group: t('admin.tv.filter.chips.label'),
                chip: (facet, value) => t('admin.tv.filter.chips.value', { facet, value }),
                remove: (facet, value) => t('admin.tv.filter.chips.valueRemove', { facet, value }),
                reset: t('admin.tv.filter.reset'),
                noFilter: t('admin.tv.filter.chips.none'),
              }}
            />
            <div className={styles.headTools}>
              <SelectField<LiveAdminChannelSort>
                label={t('admin.tv.channelList.sort.label')}
                value={sort}
                options={SORTS.map((value) => ({
                  value,
                  label: t(`admin.tv.channelList.sort.${value}`),
                }))}
                onChange={setSort}
              />
              <AriaButton variant="secondary" onPress={() => setAdding(true)}>
                {t('admin.tv.channelList.add')}
              </AriaButton>
            </div>
          </div>
          {outside.length > 0 && (
            <p className={styles.hint}>
              {t('admin.tv.channelList.listHint', { links: '' })}
              {outside.map((o, index) => (
                <span key={o.sourceId}>
                  {index > 0 && t('format.listSeparator')}
                  <AppLink href={paths.adminTvSource(o.sourceId, { q: filter.q })}>
                    {t('admin.tv.channelList.listHintItem', {
                      count: o.entries,
                      query: filter.q,
                      source: o.sourceName,
                    })}
                  </AppLink>
                </span>
              ))}
            </p>
          )}
          {list.first.isError && (
            <Notice tone="danger" title={listErrorText(t, list.first.error)} />
          )}
          {list.first.isPending ? (
            <Skeleton shape="block" />
          ) : offered === 0 && !list.first.isError ? (
            <div className={styles.empty}>
              <Text tone="secondary">{t('admin.tv.channelList.empty.none')}</Text>
              <AppLink href={`${paths.adminTv}?tab=quellen`}>
                {t('admin.tv.channelList.empty.toSources')}
              </AppLink>
            </div>
          ) : matching === 0 && isFiltered(filter) ? (
            <div className={styles.empty}>
              <Text tone="secondary">{t('admin.tv.channelList.empty.filtered')}</Text>
              <AriaButton variant="secondary" onPress={resetFilters}>
                {t('admin.tv.filter.reset')}
              </AriaButton>
            </div>
          ) : (
            <>
              <div className={styles.headTools}>
                <SelectCheck
                  label={t('admin.tv.channelList.selectLoaded')}
                  isSelected={allChosenLoaded}
                  // Mixed: some chosen, but not every loaded row.
                  isIndeterminate={!allChosenLoaded && chosen > 0}
                  onChange={(on) => {
                    setInfo(undefined);
                    setSelection((previous) =>
                      on ? selectLoaded(previous, loadedIds) : clearSelection(),
                    );
                  }}
                />
                <Text tone="secondary">{t('admin.tv.channelList.selectLoaded')}</Text>
              </div>
              {(chosen > 0 || info) && (
                <BulkBar
                  label={t('admin.tv.channelList.bulk.label')}
                  countLabel={t('admin.tv.channelList.selection.count', { count: chosen })}
                  note={
                    selection.mode === 'filter'
                      ? selection.except.size > 0
                        ? t('admin.tv.channelList.selection.allNoteExcept', {
                            count: selection.except.size,
                          })
                        : t('admin.tv.channelList.selection.allNote')
                      : undefined
                  }
                  selectAll={
                    offersAllHits(selection, loadedIds, matching)
                      ? {
                          label: t('admin.tv.channelList.selection.allHits', { count: matching }),
                          onPress: () => {
                            setSelection(selectAllHits());
                            setInfo(undefined);
                            onMessage(
                              t('admin.tv.channelList.selection.allSaid', { count: matching }),
                            );
                          },
                        }
                      : undefined
                  }
                  clear={{
                    label: t('admin.tv.channels.selectNone'),
                    onPress: () => {
                      setSelection(clearSelection());
                      setInfo(undefined);
                      setRefusal(null);
                      onMessage(t('admin.tv.channelList.selection.clearedSaid'));
                    },
                  }}
                  info={info}
                  refusal={refusal}
                  onCloseRefusal={() => setRefusal(null)}
                  closeLabel={t('common.close')}
                  actions={actions.map((a) => ({ ...a, isDisabled: chosen === 0 }))}
                  onAction={onBulk}
                  pickLabel={t('admin.tv.channelList.bulk.pick')}
                  runLabel={t('admin.tv.channelList.bulk.run')}
                  isPending={bulk.isPending || offCheck.isPending || keeping}
                />
              )}
              <div
                onKeyDownCapture={onTableKey}
                onKeyUpCapture={onTableKey}
                onPointerDownCapture={(event) => {
                  shiftClick.current = event.shiftKey;
                }}
              >
                <DataTable
                  caption={t('admin.tv.channelList.table')}
                  columns={columns}
                  rows={list.slots}
                  rowKey={(channel) => String(channel.id)}
                  layout="fixed"
                  virtual
                  rowKeys
                  onRange={setSpan}
                />
              </div>
              {list.failed && (
                <Notice
                  tone="warning"
                  title={t('errors.code.network')}
                  actions={
                    <AriaButton variant="secondary" size="sm" onPress={list.retry}>
                      {t('common.retry')}
                    </AriaButton>
                  }
                />
              )}
            </>
          )}
        </div>
      </div>
      {dialog?.kind === 'group' && (
        <BulkGroupDialog
          action={dialog.action}
          target={dialog.target}
          groups={groupList}
          shares={dialog.shares}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result, name) =>
            finished(
              doneText(dialog.action === 'add' ? 'addGroup' : 'removeGroup', result, { name }),
            )
          }
        />
      )}
      {dialog?.kind === 'number' && (
        <NumberDialog
          target={dialog.target}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result, from) => finished(doneText('number', result, { from }))}
        />
      )}
      {dialog?.kind === 'guide' && (
        <GuideDialog
          target={dialog.target}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result, how, name) => {
            const base = 'admin.tv.channelList.bulk.done';
            finished(
              how === 'confirmSuggestions'
                ? t(`${base}.guideConfirmed`, { count: result.updated })
                : how === 'none'
                  ? t(`${base}.guideNone`, { count: result.updated })
                  : t(`${base}.guideSearch`, { count: result.updated, name }),
            );
          }}
        />
      )}
      {dialog?.kind === 'takeOut' && (
        <TakeOutDialog
          target={dialog.target}
          numberOf={numberOf}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result) => finished(doneText('takeOut', result))}
        />
      )}
      {dialog?.kind === 'off' && (
        <OffDialog
          target={dialog.target}
          {...(dialog.name !== undefined ? { name: dialog.name } : {})}
          watching={dialog.watching}
          watchingCount={dialog.watchingCount}
          numberOf={numberOf}
          sources={sourceList}
          onClose={() => setDialog(null)}
          onDone={(result) => {
            if (dialog.fromRow) {
              setDialog(null);
              onMessage(t('admin.tv.channels.switchedOff', { name: dialog.name }));
              void refresh();
            } else finished(doneText('off', result));
          }}
        />
      )}
      {editing && (
        <ChannelDialog
          channel={editing}
          groups={groupList}
          sourceName={sourceName(editing.sourceId)}
          onClose={() => setEditing(null)}
          onMessage={onMessage}
          onSaved={(saved) => {
            setEditing(null);
            onMessage(t('admin.tv.saved', { name: saved.name }));
            void refresh();
          }}
        />
      )}
      {adding && <AddDialog sources={sourceList} onClose={() => setAdding(false)} />}
    </div>
  );
}
