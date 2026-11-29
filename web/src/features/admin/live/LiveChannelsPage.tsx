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
  DataTable,
  StatusRegion,
  StatusStrip,
  Switch,
  useStatusMessage,
  type DataColumn,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { ChannelEditor } from './ChannelEditor';
import { DisableDialog, useDisableChannel } from './DisableDialog';
import { STATUS_DOT, clockText, liveProblem } from './format';
import { liveChannelsSource, liveSourcesQuery, type LiveChannelFilter } from './queries';
import { CATEGORIES, CHANNEL_SORTS, CHANNEL_STATUSES, type LiveChannelsSearch } from './search';
import type { AdminLiveChannelRow, AdminLiveChannelStatus } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/admin/live/channels');

/** Typing waits this long before the table follows. */
const DEBOUNCE_MS = 300;

/** LA-05, the channels (concept 28, 15 section 3.5, stage 1a; bulk editing and numbers 1b). */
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
      ...(search.country ? { country: [search.country] } : {}),
      ...(search.language ? { language: [search.language] } : {}),
      ...(search.category ? { category: [search.category] } : {}),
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
    ...(search.category
      ? [
          {
            key: 'category',
            label: t(`admin.live.category.${search.category}`),
            onRemove: () => setSearch({ category: undefined }),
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
      cell: (row) =>
        row.activeSourceName
          ? t('admin.live.channels.sourcesValue', {
              count: row.streamCount,
              number: number.format(row.streamCount),
              name: row.activeSourceName,
            })
          : number.format(row.streamCount),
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

  const failure = enable.error ?? disable.error;
  return (
    <AdminPage
      title={t('admin.live.channels.title')}
      help={t('admin.live.channels.intro')}
      titleRef={titleRef}
      status={
        counts && (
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
              ...(['disturbed', 'new', 'missing'] as const).map((status) => ({
                key: status,
                label: t(`admin.live.channels.status.${status}`),
                value: number.format(counts.byStatus[status] ?? 0),
                tone:
                  status === 'disturbed' && (counts.byStatus[status] ?? 0) > 0
                    ? ('warning' as const)
                    : undefined,
              })),
            ]}
          />
        )
      }
      actions={
        <ButtonLink href={paths.adminLiveSourceNew} variant="secondary" icon="plus">
          {t('admin.live.channels.add')}
        </ButtonLink>
      }
    >
      <div className={styles.page}>
        <StatusRegion message={message} />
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
            <DataTable
              caption={t('admin.live.channels.caption')}
              columns={columns}
              rows={paged.slots}
              rowKey={(row) => String(row.id)}
              layout="fixed"
              virtual
              onRange={setSpan}
            />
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
      </div>
      <DisableDialog state={disable} />
      {search.edit !== undefined && (
        <ChannelEditor
          channelId={search.edit}
          onClose={() => setSearch({ edit: undefined })}
          onChanged={async (text) => {
            if (text) setMessage(text);
            await queryClient.invalidateQueries({ queryKey: source.key.slice(0, 3) });
          }}
        />
      )}
    </AdminPage>
  );
}
