import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { imageUrl } from '@/api/client';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { usePagedList, type PlaceRange } from '@/lib/pagedList';
import {
  ActiveFilters,
  ButtonLink,
  Notice,
  SearchField,
  SelectField,
  Skeleton,
  StationLogo,
  StatusDot,
  Text,
  TextLink,
  VisuallyHidden,
  type ActiveFilter,
} from '@/ui';
import {
  AdminPage,
  AriaButton,
  BulkBar,
  ConfirmDialog,
  DataTable,
  SelectCheck,
  StatusRegion,
  StatusStrip,
  Switch,
  Tabs,
  useSearchSelection,
  useStatusMessage,
  type DataColumn,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import {
  BULK_ACTIONS,
  BulkDialog,
  BulkErrors,
  type BulkAction,
  type BulkTarget,
} from './BulkDialog';
import { canDeleteChoice } from './bulkDelete';
import { ChannelEditor } from './ChannelEditor';
import { DisableDialog, useDisableChannel } from './DisableDialog';
import { DuplicatesTab } from './DuplicatesTab';
import { STATUS_DOT, clockText, liveProblem } from './format';
import { GroupsTab } from './GroupsTab';
import { MergeDialog } from './MergeDialog';
import {
  bulkUpdateLiveChannels,
  liveAdminKeys,
  liveChannelsSource,
  liveConfigQuery,
  liveDuplicatesQuery,
  liveGroupsQuery,
  liveSchedulesQuery,
  liveSourcesQuery,
  type LiveChannelFilter,
} from './queries';
import { channelStrategyText } from './receptionFormat';
import {
  CATEGORIES,
  CHANNEL_SORTS,
  CHANNEL_STATUSES,
  CHANNEL_TABS,
  STRATEGY_FILTERS,
  type LiveChannelsSearch,
} from './search';
import type {
  AdminLiveChannelRow,
  AdminLiveChannelStatus,
  LiveBulkFilter,
  LiveBulkResult,
  LiveGroup,
} from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/admin/live/channels');

/** Typing waits this long before the table follows. */
const DEBOUNCE_MS = 300;

/** The filters of the table without its order: what «Alle 412 Treffer» chooses. */
function filterOf(filter: LiveChannelFilter): LiveBulkFilter {
  const rest = { ...filter };
  delete rest.sort;
  return rest;
}

/**
 * Whether the focus has nowhere to stay after a delete or a merge: on the body, on a removed
 * element, in the BulkBar that goes with the choice, or in a dialog that is closing (no dialog of
 * the page is open when this is asked; react-aria keeps a closing one in the document while its
 * exit animation runs, with the focus inside, and Chromium is still there when the list is back).
 */
function focusLost(element: Element | null): boolean {
  return (
    element === null ||
    element === document.body ||
    !element.isConnected ||
    element.closest('[role="dialog"], [role="alertdialog"], [data-bulk-bar]') !== null
  );
}

/** At most this many channels merge at once (contract `mergeIds`, keep included). */
const MERGE_MAX = 20;

/**
 * The chosen rows of the table: their ids, or every match of the filters («Alle 412 Treffer
 * auswählen»). A choice belongs to the filters it was made under; another filter starts empty.
 */
interface Choice {
  key: string;
  ids: ReadonlySet<number>;
  all: boolean;
}

/** What the merge dialog holds: the channels and, from a suggestion, the one that stays. */
interface Merging {
  ids: number[];
  keepId?: number;
}

/**
 * LA-05, the channels (concept 28, 15 section 3.5, stage 1a), since stage 1b with the tabs
 * «Gruppen» (LA-08) and «Duplikate» (LA-07), the choice of rows with the BulkBar and «Nummern
 * vergeben …».
 */
export function LiveChannelsPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.channels.title')}>
      <ChannelsContent />
    </AdminOnly>
  );
}

function ChannelsContent() {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const search = route.useSearch();
  const navigate = route.useNavigate();
  const queryClient = useQueryClient();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const [message, setMessage] = useStatusMessage();
  const setSearch = (patch: Partial<LiveChannelsSearch>) =>
    void navigate({ search: (previous) => ({ ...previous, ...patch }), replace: true });

  // The search field follows the address; typing reaches the address after a short pause.
  const [text, setText] = useState(search.q ?? '');
  useEffect(() => {
    const timer = window.setTimeout(() => {
      const q = text.trim();
      if (q !== (search.q ?? '')) setSearch({ q: q === '' ? undefined : q });
    }, DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only typing starts the pause
  }, [text]);

  const filter: LiveChannelFilter = useMemo(
    () => ({
      ...(search.q ? { q: search.q } : {}),
      ...(search.status ? { status: [search.status] } : {}),
      ...(search.source ? { source: [search.source] } : {}),
      ...(search.group ? { group: search.group } : {}),
      ...(search.groupId ? { groupId: [search.groupId] } : {}),
      ...(search.country ? { country: [search.country] } : {}),
      ...(search.language ? { language: [search.language] } : {}),
      ...(search.category ? { category: [search.category] } : {}),
      ...(search.strategy ? { strategy: [search.strategy] } : {}),
      ...(search.sort && search.sort !== 'number' ? { sort: search.sort } : {}),
    }),
    [search],
  );
  const [span, setSpan] = useState<PlaceRange>({ start: 0, end: 0 });
  const source = useMemo(() => liveChannelsSource(filter), [filter]);
  const paged = usePagedList(source, span);
  const first = paged.first;
  const total = paged.total;
  const counts = first.data?.counts;
  const sources = useQuery(liveSourcesQuery);
  const groups = useQuery(liveGroupsQuery);
  const duplicates = useQuery(liveDuplicatesQuery);
  const config = useQuery(liveConfigQuery);
  const schedules = useQuery(liveSchedulesQuery);
  const strategyLabel = (value: (typeof STRATEGY_FILTERS)[number]) =>
    value === 'default' || value === 'custom'
      ? t(`admin.live.channels.filters.${value}`)
      : t(`admin.live.reception.strategy.${value}`);
  const [tab, selectTab] = useSearchSelection('tab', CHANNEL_TABS, 'channels', {
    normalise: true,
  });
  const [addingGroup, setAddingGroup] = useState(false);

  // The choice of rows belongs to the filters; the order of the table does not change it.
  const bulkFilter: LiveBulkFilter = useMemo(() => filterOf(filter), [filter]);
  const choiceKey = JSON.stringify(bulkFilter);
  const [choiceState, setChoice] = useState<Choice>({ key: '', ids: new Set(), all: false });
  const choice: Choice =
    choiceState.key === choiceKey ? choiceState : { key: choiceKey, ids: new Set(), all: false };
  const chosen = choice.all ? total : choice.ids.size;
  const toggle = (id: number, on: boolean) =>
    setChoice(() => {
      const ids = new Set(choice.ids);
      if (on) ids.add(id);
      else ids.delete(id);
      return { key: choiceKey, ids, all: false };
    });
  const clearChoice = () => {
    setChoice({ key: choiceKey, ids: new Set(), all: false });
    setDeleteRefused(undefined);
  };
  const target: BulkTarget = choice.all ? { filter: bulkFilter } : { ids: [...choice.ids] };
  // The rows read so far (a virtual table reads page by page as it scrolls).
  const loaded = paged.slots.flatMap((row) => (row ? [row.id] : []));
  const allLoadedChosen = loaded.length > 0 && loaded.every((id) => choice.ids.has(id));
  const [bulk, setBulk] = useState<{ action: BulkAction; target: BulkTarget; count: number }>();
  const [merging, setMerging] = useState<Merging>();
  // «Löschen …» (contract 1.56.0): the question, then what the server refused (has_source). The
  // refusal belongs to the filters like the choice; another filter or «Auswahl aufheben» ends it.
  const [deleting, setDeleting] = useState<{ target: BulkTarget; count: number }>();
  const [refusedState, setDeleteRefused] = useState<{ key: string; result: LiveBulkResult }>();
  const deleteRefused = refusedState?.key === choiceKey ? refusedState.result : undefined;
  const refusedRef = useRef<HTMLDivElement>(null);
  // The refusal takes the focus and shows its start below the sticky header, even when it is
  // taller than the strip above the BulkBar (360 px, 200 % text); scroll-margin in Live.module.css.
  useEffect(() => {
    if (!deleteRefused) return;
    refusedRef.current?.focus({ preventScroll: true });
    refusedRef.current?.scrollIntoView({ block: 'start' });
  }, [deleteRefused]);
  // After a delete or a merge the chosen rows and the bar are gone: the focus goes to the h1 once
  // the dialog has closed, not to the end of the document.
  const titlePending = useRef(false);
  const [titleTick, setTitleTick] = useState(0);
  const focusTitleSoon = () => {
    titlePending.current = true;
    setTitleTick((tick) => tick + 1);
  };
  // The list reloads before this runs: when the reader has opened something meanwhile (a channel,
  // another dialog) or moved the focus to the page, it stays there.
  const editing = search.edit !== undefined;
  const dialogOpen = bulk !== undefined || addingGroup || editing;
  useEffect(() => {
    if (!titlePending.current || merging || deleting) return;
    titlePending.current = false;
    if (!dialogOpen && focusLost(document.activeElement)) titleRef.current?.focus();
  }, [titleTick, merging, deleting, dialogOpen]);
  const refusedTitle = (result: LiveBulkResult) =>
    t('admin.live.bulk.deleteRefused', {
      count: result.errors.length,
      number: number.format(result.errors.length),
    });
  const afterChange = async (text: string) => {
    setMessage(text);
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.groups });
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.duplicates });
  };

  const disable = useDisableChannel({
    onDone: async (text) => {
      setMessage(text);
      await queryClient.invalidateQueries({ queryKey: source.key.slice(0, 3) });
    },
  });
  const enable = useMutation({
    mutationFn: (row: AdminLiveChannelRow) => disable.update(row.id, true),
    onSuccess: (_data, row) => setMessage(t('admin.live.channels.enabled', { name: row.name })),
  });

  const editHref = (id: number) => {
    const params = new URLSearchParams();
    for (const [key, value] of Object.entries({ ...search, edit: id }))
      if (value !== undefined) params.set(key, String(value));
    return `${paths.adminLiveChannels}?${params.toString()}`;
  };
  const sourceName = (id: number) =>
    sources.data?.find((entry) => entry.id === id)?.name ?? `#${id}`;
  const active: ActiveFilter[] = [
    ...(search.q
      ? [{ key: 'q', label: search.q, onRemove: () => (setText(''), setSearch({ q: undefined })) }]
      : []),
    ...(search.status
      ? [
          {
            key: 'status',
            label: t(`admin.live.channels.status.${search.status}`),
            onRemove: () => setSearch({ status: undefined }),
          },
        ]
      : []),
    ...(search.source
      ? [
          {
            key: 'source',
            label: sourceName(search.source),
            onRemove: () => setSearch({ source: undefined }),
          },
        ]
      : []),
    ...(search.group
      ? [{ key: 'group', label: search.group, onRemove: () => setSearch({ group: undefined }) }]
      : []),
    ...(search.groupId
      ? [
          {
            key: 'groupId',
            label:
              groups.data?.find((group) => group.id === search.groupId)?.name ??
              `#${search.groupId}`,
            onRemove: () => setSearch({ groupId: undefined }),
          },
        ]
      : []),
    ...(search.category
      ? [
          {
            key: 'category',
            label: t(`admin.live.category.${search.category}`),
            onRemove: () => setSearch({ category: undefined }),
          },
        ]
      : []),
    ...(search.strategy
      ? [
          {
            key: 'strategy',
            label: strategyLabel(search.strategy),
            onRemove: () => setSearch({ strategy: undefined }),
          },
        ]
      : []),
    ...(search.country
      ? [
          {
            key: 'country',
            label: search.country,
            onRemove: () => setSearch({ country: undefined }),
          },
        ]
      : []),
    ...(search.language
      ? [
          {
            key: 'language',
            label: search.language,
            onRemove: () => setSearch({ language: undefined }),
          },
        ]
      : []),
  ].map((entry) => ({
    ...entry,
    removeLabel: t('admin.live.channels.removeFilter', { filter: entry.label }),
  }));

  const columns: DataColumn<AdminLiveChannelRow>[] = [
    {
      key: 'choose',
      header: t('admin.live.channels.columns.choose'),
      // The box in the header chooses every row read so far (15 section 3.5).
      headerContent: (
        <SelectCheck
          label={t('admin.live.channels.chooseLoaded')}
          isSelected={choice.all || allLoadedChosen}
          isDisabled={loaded.length === 0}
          onChange={(on) =>
            setChoice(
              on
                ? { key: choiceKey, ids: new Set([...choice.ids, ...loaded]), all: false }
                : { key: choiceKey, ids: new Set(), all: false },
            )
          }
        />
      ),
      width: '3rem',
      cell: (row) => (
        <SelectCheck
          label={t('admin.live.channels.chooseLabel', { name: row.name })}
          isSelected={choice.all || choice.ids.has(row.id)}
          // While every match is chosen a single row cannot leave the choice; «Auswahl
          // aufheben» starts again.
          isDisabled={choice.all}
          onChange={(on) => toggle(row.id, on)}
        />
      ),
    },
    {
      key: 'number',
      header: t('admin.live.channels.columns.number'),
      width: '4.5rem',
      cell: (row) => (row.number === undefined ? '–' : number.format(row.number)),
    },
    {
      key: 'name',
      header: t('admin.live.channels.columns.name'),
      rowHeader: true,
      cell: (row) => (
        <span className={styles.nameCell}>
          <StationLogo
            name={row.name}
            src={row.logo?.hash ? imageUrl(row.logo) : undefined}
            size="sm"
          />
          <span className={styles.nameText}>
            {/* The name leads to the editor (LA-06, `?edit=`), with the filters kept. */}
            <TextLink href={editHref(row.id)}>{row.name}</TextLink>
            <span className={styles.sub}>
              {[
                row.groupNames?.join(t('format.listSeparator')),
                row.sourceName && row.sourceName !== row.name
                  ? t('admin.live.channels.inSource', { name: row.sourceName })
                  : undefined,
              ]
                .filter(Boolean)
                .join(t('format.separator')) || ' '}
            </span>
          </span>
        </span>
      ),
    },
    {
      key: 'place',
      header: t('admin.live.channels.columns.place'),
      width: '7.5rem',
      cell: (row) => [row.country, row.language].filter(Boolean).join(t('format.separator')) || '–',
    },
    {
      key: 'category',
      header: t('admin.live.channels.columns.category'),
      width: '10rem',
      cell: (row) =>
        (row.categories ?? [])
          .map((category) => t(`admin.live.category.${category}`))
          .join(t('format.listSeparator')) || '–',
    },
    {
      key: 'sources',
      header: t('admin.live.channels.columns.sources'),
      width: '15%',
      cell: (row) => (
        <span className={styles.nameText}>
          {row.activeSourceName
            ? t('admin.live.channels.sourcesValue', {
                count: row.streamCount,
                number: number.format(row.streamCount),
                name: row.activeSourceName,
              })
            : number.format(row.streamCount)}
          {/* Blocked streams of a channel that runs on another one; else the state says it. */}
          {row.notPermittedStreams !== undefined && row.status !== 'not_permitted' && (
            <span className={styles.detail}>
              {t('admin.live.channels.notPermittedStreams', {
                count: row.notPermittedStreams,
                number: number.format(row.notPermittedStreams),
              })}
            </span>
          )}
        </span>
      ),
    },
    {
      key: 'strategy',
      header: t('admin.live.channels.columns.strategy'),
      width: '9rem',
      // «Dauerhaft» or «Standard (bei Bedarf)» (stage 3, 15 section 3.5).
      cell: (row) =>
        channelStrategyText(
          t,
          row.strategy,
          config.data?.reception.defaultStrategy,
          schedules.data?.find((schedule) => schedule.id === row.scheduleId)?.name,
        ),
    },
    {
      key: 'status',
      header: t('admin.live.channels.columns.status'),
      width: '15%',
      cell: (row) => (
        <span className={styles.state}>
          <StatusDot state={STATUS_DOT[row.status]} />
          {row.statusSince !== undefined && (row.status === 'disturbed' || row.status === 'missing')
            ? t(`admin.live.channels.statusSince.${row.status}`, {
                time: clockText(row.statusSince, now, locale),
              })
            : t(`admin.live.channels.status.${row.status}`)}
        </span>
      ),
    },
    {
      key: 'enabled',
      header: t('admin.live.channels.columns.enabled'),
      width: '6rem',
      align: 'end',
      cell: (row) => (
        <Switch
          isSelected={row.enabled}
          onChange={(on) => (on ? enable.mutate(row) : disable.ask(row.id, row.name))}
        >
          <VisuallyHidden>
            {t('admin.live.channels.enabledLabel', { name: row.name })}
          </VisuallyHidden>
        </Switch>
      ),
    },
  ];

  const remove = useMutation({
    mutationFn: (target: BulkTarget) =>
      bulkUpdateLiveChannels({ ...target, action: 'delete', sort: 'number' }),
    onMutate: () => setDeleteRefused(undefined),
    onSuccess: async (result) => {
      // All or nothing: a channel that still has a source deletes none (409 has_source).
      // The rows show their real state again, so «Löschen …» leaves a choice that no longer fits.
      if (result.refused) {
        setDeleteRefused({ key: choiceKey, result });
        await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
        return;
      }
      clearChoice();
      await afterChange(
        t('admin.live.bulk.deleted', {
          count: result.changed,
          number: number.format(result.changed),
        }),
      );
      focusTitleSoon();
    },
  });

  const failure = enable.error ?? disable.error ?? remove.error;
  const groupList = groups.data ?? [];
  const duplicateCount = duplicates.data?.total ?? 0;
  const openBulk = (action: BulkAction, whole = false) =>
    setBulk({
      action,
      target: whole ? { filter: bulkFilter } : target,
      count: whole ? total : chosen,
    });
  const bulkActions = [
    ...BULK_ACTIONS.map((action) => ({
      id: action,
      label: t(`admin.live.bulk.button.${action}`),
    })),
    {
      id: 'merge',
      label: t('admin.live.bulk.button.merge'),
      disabled: choice.all || chosen < 2 || chosen > MERGE_MAX,
    },
    // Only for channels without source or missing ones, as «Sender löschen» in LA-06.
    ...(canDeleteChoice(choice, paged.slots, search.status)
      ? [
          {
            id: 'delete',
            label: t('admin.live.bulk.button.delete'),
            danger: true,
            // No second question while the first delete runs.
            disabled: remove.isPending,
          },
        ]
      : []),
  ];
  const onBulkAction = (id: string) => {
    if (id === 'merge') setMerging({ ids: [...choice.ids] });
    else if (id === 'delete') setDeleting({ target, count: chosen });
    else {
      const action = BULK_ACTIONS.find((entry) => entry === id);
      if (action) openBulk(action);
    }
  };

  const channelsTab = (
    <div className={styles.page}>
      <div className={styles.filters}>
        <SearchField
          label={t('admin.live.channels.search')}
          placeholder={t('admin.live.channels.searchPlaceholder')}
          value={text}
          onChange={setText}
          showLabel
        />
        <SelectField<AdminLiveChannelStatus | ''>
          label={t('admin.live.channels.filters.status')}
          value={search.status ?? ''}
          options={[
            { value: '', label: t('admin.live.channels.filters.all') },
            ...CHANNEL_STATUSES.map((status) => ({
              value: status,
              label: t(`admin.live.channels.status.${status}`),
            })),
          ]}
          onChange={(status) => setSearch({ status: status === '' ? undefined : status })}
        />
        <SelectField
          label={t('admin.live.channels.filters.source')}
          value={search.source === undefined ? '' : String(search.source)}
          options={[
            { value: '', label: t('admin.live.channels.filters.allSources') },
            ...(sources.data ?? []).map((entry) => ({
              value: String(entry.id),
              label: entry.name,
            })),
          ]}
          onChange={(value) => setSearch({ source: value === '' ? undefined : Number(value) })}
        />
        <SelectField
          label={t('admin.live.channels.filters.group')}
          value={search.groupId === undefined ? '' : String(search.groupId)}
          options={[
            { value: '', label: t('admin.live.channels.filters.allGroups') },
            ...(groups.data ?? []).map((group) => ({
              value: String(group.id),
              label: group.name,
            })),
          ]}
          onChange={(value) => setSearch({ groupId: value === '' ? undefined : Number(value) })}
        />
        <SelectField
          label={t('admin.live.channels.filters.category')}
          value={search.category ?? ''}
          options={[
            { value: '', label: t('admin.live.channels.filters.allCategories') },
            ...CATEGORIES.map((category) => ({
              value: category,
              label: t(`admin.live.category.${category}`),
            })),
          ]}
          onChange={(value) =>
            setSearch({ category: CATEGORIES.find((category) => category === value) })
          }
        />
        <SelectField
          label={t('admin.live.channels.filters.strategy')}
          value={search.strategy ?? ''}
          options={[
            { value: '', label: t('admin.live.channels.filters.allStrategies') },
            ...STRATEGY_FILTERS.map((value) => ({ value, label: strategyLabel(value) })),
          ]}
          onChange={(value) =>
            setSearch({ strategy: STRATEGY_FILTERS.find((entry) => entry === value) })
          }
        />
        <SelectField
          label={t('admin.live.channels.filters.sort')}
          value={search.sort ?? 'number'}
          options={CHANNEL_SORTS.map((sort) => ({
            value: sort,
            label: t(`admin.live.channels.sort.${sort}`),
          }))}
          onChange={(value) =>
            setSearch({
              sort: value === 'number' ? undefined : CHANNEL_SORTS.find((sort) => sort === value),
            })
          }
        />
      </div>
      {active.length > 0 && (
        <ActiveFilters
          label={t('admin.live.channels.activeFilters')}
          filters={active}
          resetLabel={t('admin.live.channels.resetFilters')}
          onReset={() => {
            setText('');
            void navigate({ search: () => ({}), replace: true });
          }}
        />
      )}
      {failure && <Notice tone="danger" title={liveProblem(t, failure)} />}
      {deleteRefused && (
        // A named group: the focus lands on it and a screen reader says what it is.
        <div
          ref={refusedRef}
          tabIndex={-1}
          role="group"
          aria-label={refusedTitle(deleteRefused)}
          className={styles.refused}
        >
          <BulkErrors result={deleteRefused} title={refusedTitle(deleteRefused)} />
        </div>
      )}
      {first.isError && (
        <Notice
          tone="danger"
          title={liveProblem(t, first.error)}
          actions={
            <AriaButton icon="refresh" onPress={() => void first.refetch()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      {first.isPending ? (
        <Skeleton shape="block" />
      ) : total === 0 ? (
        <Text tone="secondary">
          {active.length > 0 ? t('admin.live.channels.noMatch') : t('admin.live.channels.empty')}
        </Text>
      ) : (
        <>
          <Text tone="secondary">
            {t('admin.live.channels.count', { count: total, number: number.format(total) })}
          </Text>
          {/* Ten columns need more than the 48 rem a fixed table takes by default. */}
          <div className={styles.wideTable}>
            <DataTable
              caption={t('admin.live.channels.caption')}
              columns={columns}
              rows={paged.slots}
              rowKey={(row) => String(row.id)}
              layout="fixed"
              virtual
              onRange={setSpan}
            />
          </div>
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
        </>
      )}
      <BulkBar
        label={t('admin.live.bulk.label')}
        count={
          chosen === 0
            ? undefined
            : choice.all
              ? t('admin.live.bulk.allChosen', { count: total, number: number.format(total) })
              : t('admin.live.bulk.chosen', { count: chosen, number: number.format(chosen) })
        }
        scope={
          // Every match only once every row read so far is chosen (15 section 3.5).
          !choice.all && allLoadedChosen && loaded.length < total ? (
            <AriaButton
              size="sm"
              variant="ghost"
              onPress={() => setChoice({ key: choiceKey, ids: choice.ids, all: true })}
            >
              {t('admin.live.bulk.chooseAll', { count: total, number: number.format(total) })}
            </AriaButton>
          ) : undefined
        }
        actions={bulkActions}
        onAction={onBulkAction}
        menuLabel={t('admin.live.bulk.menu')}
        clearLabel={t('admin.live.bulk.clear')}
        onClear={clearChoice}
      />
    </div>
  );

  return (
    <AdminPage
      title={t('admin.live.channels.title')}
      help={t(`admin.live.${tab}.intro` as 'admin.live.channels.intro')}
      titleRef={titleRef}
      status={
        tab === 'groups'
          ? groups.data && <GroupsStrip groups={groups.data} />
          : tab === 'duplicates'
            ? duplicates.data && (
                <StatusStrip
                  label={t('admin.live.duplicates.strip')}
                  tiles={[
                    {
                      key: 'suggestions',
                      label: t('admin.live.duplicates.suggestions'),
                      value: number.format(duplicateCount),
                      tone: duplicateCount > 0 ? ('warning' as const) : undefined,
                    },
                  ]}
                />
              )
            : counts && (
                <StatusStrip
                  label={t('admin.live.channels.strip')}
                  tiles={[
                    {
                      key: 'active',
                      label: t('admin.live.channels.counts.active'),
                      value: t('admin.live.channels.counts.activeValue', {
                        active: number.format(counts.active),
                        total: number.format(counts.total),
                      }),
                    },
                    ...(
                      [
                        'disturbed',
                        ...((counts.byStatus.not_permitted ?? 0) > 0
                          ? (['not_permitted'] as const)
                          : []),
                        'new',
                        'missing',
                        // Channels whose every source is off (contract 1.54.0); quiet, on purpose.
                        ...((counts.byStatus.source_off ?? 0) > 0 ? (['source_off'] as const) : []),
                      ] as const
                    ).map((status) => ({
                      key: status,
                      label: t(`admin.live.channels.status.${status}`),
                      value: number.format(counts.byStatus[status] ?? 0),
                      tone:
                        (status === 'disturbed' || status === 'not_permitted') &&
                        (counts.byStatus[status] ?? 0) > 0
                          ? ('warning' as const)
                          : undefined,
                    })),
                  ]}
                />
              )
      }
      actions={
        tab === 'groups' ? (
          <AriaButton variant="primary" icon="plus" onPress={() => setAddingGroup(true)}>
            {t('admin.live.groups.add')}
          </AriaButton>
        ) : tab === 'channels' ? (
          <>
            <ButtonLink href={paths.adminLiveSourceNew} variant="primary" icon="plus">
              {t('admin.live.channels.add')}
            </ButtonLink>
            <AriaButton
              variant="secondary"
              icon="list"
              isDisabled={total === 0}
              onPress={() => openBulk('numbers', true)}
            >
              {t('admin.live.bulk.numbersAll')}
            </AriaButton>
          </>
        ) : undefined
      }
    >
      <StatusRegion message={message} />
      <Tabs
        label={t('admin.live.channels.tabs.label')}
        selectedKey={tab}
        onSelectionChange={selectTab}
        tabs={[
          { id: 'channels', label: t('admin.live.channels.tabs.channels'), content: channelsTab },
          {
            id: 'groups',
            label: t('admin.live.channels.tabs.groups'),
            count: groups.data ? number.format(groupList.length) : undefined,
            content: (
              <GroupsTab
                onMessage={setMessage}
                adding={addingGroup}
                onAddingChange={setAddingGroup}
              />
            ),
          },
          {
            id: 'duplicates',
            label: t('admin.live.channels.tabs.duplicates'),
            count: duplicates.data ? number.format(duplicateCount) : undefined,
            tone: duplicateCount > 0 ? 'warning' : undefined,
            content: (
              <DuplicatesTab
                onMessage={setMessage}
                onMerge={(duplicate) =>
                  setMerging({
                    ids: duplicate.channels.map((channel) => channel.id),
                    keepId: duplicate.keepId,
                  })
                }
              />
            ),
          },
        ]}
      />
      <DisableDialog state={disable} />
      <ConfirmDialog
        isOpen={deleting !== undefined}
        onOpenChange={(isOpen) => {
          if (!isOpen) setDeleting(undefined);
        }}
        tone="danger"
        title={t('admin.live.bulk.deleteTitle', {
          count: deleting?.count ?? 0,
          number: number.format(deleting?.count ?? 0),
        })}
        body={t('admin.live.bulk.deleteBody')}
        confirmLabel={t('admin.live.bulk.deleteConfirm')}
        cancelLabel={t('common.cancel')}
        // Enter twice in the bar must not delete hundreds of channels (Dialog.tsx defaultFocus).
        defaultFocus="cancel"
        onConfirm={() => {
          if (deleting) remove.mutate(deleting.target);
        }}
      />
      {bulk && (
        <BulkDialog
          action={bulk.action}
          target={bulk.target}
          count={bulk.count}
          sort={search.sort ?? 'number'}
          groups={groupList}
          onClose={() => setBulk(undefined)}
          onDone={afterChange}
        />
      )}
      {merging && (
        <MergeDialog
          ids={merging.ids}
          keepId={merging.keepId}
          onClose={() => setMerging(undefined)}
          onMerged={async (text) => {
            clearChoice();
            await afterChange(text);
            focusTitleSoon();
          }}
        />
      )}
      {search.edit !== undefined && (
        <ChannelEditor
          channelId={search.edit}
          onClose={() => setSearch({ edit: undefined })}
          onChanged={async (text) => {
            if (text) setMessage(text);
            await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
            await queryClient.invalidateQueries({ queryKey: liveAdminKeys.duplicates });
          }}
        />
      )}
    </AdminPage>
  );
}

/** The head of LA-08: how many groups, how many viewers see, how many are own. */
function GroupsStrip({ groups }: { groups: readonly LiveGroup[] }) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  return (
    <StatusStrip
      label={t('admin.live.groups.strip')}
      tiles={[
        { key: 'all', label: t('admin.live.groups.countAll'), value: number.format(groups.length) },
        {
          key: 'visible',
          label: t('admin.live.groups.countVisible'),
          value: number.format(groups.filter((group) => group.visible).length),
        },
        {
          key: 'own',
          label: t('admin.live.groups.countOwn'),
          value: number.format(groups.filter((group) => group.origin === 'own').length),
        },
      ]}
    />
  );
}
