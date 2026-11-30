import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { imageUrl } from '@/api/client';
import { intlLocale } from '@/i18n';
import { usePagedList, type PlaceRange } from '@/lib/pagedList';
import { useWideScreen } from '@/lib/useWideScreen';
import { Chip, Notice, SearchField, Skeleton, StationLogo, Text } from '@/ui';
import {
  ActionMenu,
  AriaButton,
  ConfirmDialog,
  DataTable,
  ToggleToolbar,
  afterRender,
  focusTitleIfLost,
  type DataColumn,
} from '@/ui/aria';
import { EpgMappingDialog } from './EpgChannelSearch';
import { MAPPING_TONE, mappingReason, mappingTarget, previewText } from './epgFormat';
import { clockText, liveProblem } from './format';
import {
  acceptLiveEpgSuggestions,
  liveAdminKeys,
  liveEpgMappingsSource,
  removeLiveEpgMapping,
  setLiveEpgMapping,
  type LiveEpgMappingFilter,
} from './queries';
import { EPG_MAPPING_MODES } from './search';
import type { LiveEpgMapping, LiveEpgMappingMode, LiveEpgMappingPage } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

/** Typing waits this long before the table follows. */
const DEBOUNCE_MS = 300;
/** Cards of a phone per step of «Weitere anzeigen». */
const CARD_PAGE = 50;

/** The best suggestion by name is «sicher» at rank 90 (09 5.1, E-28-26 (a)). */
const SURE_RANK = 90;

/**
 * LA-11, the mapping of channels to EPG channels (concept 28, 15 section 3.11, 09 5): the counts
 * per kind as a filter, a search, one row per channel with where it points, why, and the next two
 * programmes; «Bestätigen» turns a suggestion into a mapping by hand, «Ändern …» searches every
 * EPG channel, «Entfernen» and «Ohne Programmdaten» in the row's menu. «Alle sicheren übernehmen»
 * takes every unique suggestion by name (rank 90) after a question.
 */
export function EpgMappingTab({
  mode,
  q,
  onFilter,
  onMessage,
  titleRef,
}: {
  mode?: LiveEpgMappingMode;
  q?: string;
  onFilter: (patch: { mode?: LiveEpgMappingMode; q?: string }) => void;
  onMessage: (text: string) => void;
  /** The page's h1: it takes the focus when the pressed button went with the change. */
  titleRef: RefObject<HTMLHeadingElement | null>;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const queryClient = useQueryClient();

  // The search field follows the address; typing reaches the address after a short pause.
  const [text, setText] = useState(q ?? '');
  useEffect(() => {
    const timer = window.setTimeout(() => {
      const next = text.trim();
      if (next !== (q ?? '')) onFilter({ q: next === '' ? undefined : next });
    }, DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only typing starts the pause
  }, [text]);

  const filter: LiveEpgMappingFilter = useMemo(
    () => ({ ...(mode ? { mode: [mode] } : {}), ...(q ? { q } : {}) }),
    [mode, q],
  );
  const [span, setSpan] = useState<PlaceRange>({ start: 0, end: 0 });
  // A phone shows the mappings as cards (the table's columns do not fit 390 px): page by page.
  const wide = useWideScreen();
  const [shown, setShown] = useState(CARD_PAGE);
  const source = useMemo(() => liveEpgMappingsSource(filter), [filter]);
  const paged = usePagedList(source, wide ? span : { start: 0, end: shown });
  const page: LiveEpgMappingPage | undefined = paged.first.data;
  const counts = page?.counts;

  const changed = async (text: string) => {
    onMessage(text);
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.epgMappings });
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
    await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
    await afterRender();
    focusTitleIfLost(titleRef);
  };
  const confirm = useMutation({
    mutationFn: (mapping: LiveEpgMapping) =>
      acceptLiveEpgSuggestions({ channelIds: [mapping.channelId] }),
    onSuccess: (_result, mapping) =>
      changed(t('admin.live.epg.mapping.confirmed', { name: mapping.channelName })),
  });
  const [askAll, setAskAll] = useState(false);
  const acceptAll = useMutation({
    mutationFn: () => acceptLiveEpgSuggestions({ allRank: SURE_RANK }),
    onSuccess: (result) =>
      changed(
        t('admin.live.epg.mapping.acceptedAll', {
          count: result.accepted,
          number: number.format(result.accepted),
        }),
      ),
  });
  const remove = useMutation({
    mutationFn: (mapping: LiveEpgMapping) => removeLiveEpgMapping(mapping.channelId),
    onSuccess: (_result, mapping) =>
      changed(t('admin.live.epg.mapping.removed', { name: mapping.channelName })),
  });
  const without = useMutation({
    mutationFn: (mapping: LiveEpgMapping) => setLiveEpgMapping(mapping.channelId, { mode: 'none' }),
    onSuccess: (_result, mapping) =>
      changed(t('admin.live.epg.mapping.withoutDone', { name: mapping.channelName })),
  });
  const [editing, setEditing] = useState<LiveEpgMapping>();
  const failure = confirm.error ?? acceptAll.error ?? remove.error ?? without.error;

  const label = (mapping: LiveEpgMapping) =>
    mapping.channelNumber === undefined
      ? mapping.channelName
      : `${mapping.channelNumber} ${mapping.channelName}`;

  const columns: DataColumn<LiveEpgMapping>[] = [
    {
      key: 'channel',
      header: t('admin.live.epg.mapping.columns.channel'),
      rowHeader: true,
      width: '17%',
      cell: (mapping) => (
        <span className={styles.nameCell}>
          <StationLogo
            name={mapping.channelName}
            src={mapping.logo?.hash ? imageUrl(mapping.logo) : undefined}
            size="sm"
          />
          <span className={styles.nameText}>
            <span>{label(mapping)}</span>
            {!mapping.enabled && (
              <span className={styles.sub}>{t('admin.live.epg.mapping.inactive')}</span>
            )}
          </span>
        </span>
      ),
    },
    {
      key: 'target',
      header: t('admin.live.epg.mapping.columns.target'),
      width: '21%',
      cell: (mapping) => {
        const best = mapping.suggestions?.[0];
        if (mapping.mode === 'suggested' && best)
          return t('admin.live.epg.mapping.suggestion', {
            target: mappingTarget(t, { mode: 'manual', ...best }),
          });
        return mappingTarget(t, mapping) ?? t('admin.live.epg.mapping.noTarget');
      },
    },
    {
      key: 'mode',
      header: t('admin.live.epg.mapping.columns.mode'),
      width: '9rem',
      cell: (mapping) => (
        <Chip tone={MAPPING_TONE[mapping.mode]}>
          {t(`admin.live.epg.mapping.mode.${mapping.mode}`)}
        </Chip>
      ),
    },
    {
      key: 'reason',
      header: t('admin.live.epg.mapping.columns.reason'),
      width: '13%',
      cell: (mapping) => (
        <span className={styles.nameText}>
          <span>{mappingReason(t, mapping) ?? '–'}</span>
          {mapping.orphanedSince !== undefined && (
            <span className={styles.sub}>
              {t('admin.live.epg.mapping.orphanedSince', {
                time: clockText(mapping.orphanedSince, now, locale),
              })}
            </span>
          )}
        </span>
      ),
    },
    {
      key: 'preview',
      header: t('admin.live.epg.mapping.columns.preview'),
      cell: (mapping) =>
        previewText(t, mapping.preview?.slice(0, 2), now, locale) ??
        (mapping.mode === 'missing' || mapping.mode === 'none'
          ? '–'
          : t('admin.live.epg.mapping.noPreview')),
    },
    {
      key: 'actions',
      header: t('admin.live.epg.mapping.columns.actions'),
      hideHeader: true,
      align: 'end',
      width: '16rem',
      cell: (mapping) => (
        <span className={styles.actions}>
          {mapping.mode === 'suggested' && (mapping.suggestions?.length ?? 0) > 0 && (
            <AriaButton
              size="sm"
              variant="ghost"
              icon="check"
              aria-label={t('admin.live.epg.mapping.confirmLabel', { name: mapping.channelName })}
              isPending={confirm.isPending && confirm.variables?.channelId === mapping.channelId}
              onPress={() => confirm.mutate(mapping)}
            >
              {t('admin.live.epg.mapping.confirm')}
            </AriaButton>
          )}
          <AriaButton
            size="sm"
            variant="ghost"
            aria-label={t('admin.live.epg.mapping.changeLabel', { name: mapping.channelName })}
            onPress={() => setEditing(mapping)}
          >
            {t('admin.live.epg.mapping.change')}
          </AriaButton>
          <ActionMenu
            rowName={mapping.channelName}
            items={[
              ...(mapping.mode !== 'missing' && mapping.mode !== 'suggested'
                ? [
                    {
                      id: 'remove',
                      label: t('admin.live.epg.mapping.remove'),
                      icon: 'close' as const,
                    },
                  ]
                : []),
              ...(mapping.mode !== 'none'
                ? [{ id: 'none', label: t('admin.live.epg.mapping.without') }]
                : []),
            ]}
            onAction={(id) => {
              if (id === 'remove') remove.mutate(mapping);
              if (id === 'none') without.mutate(mapping);
            }}
          />
        </span>
      ),
    },
  ];

  const value = (count: number | undefined) => (count === undefined ? '–' : number.format(count));
  const options = [
    { value: 'all', label: t('admin.live.epg.mapping.filter.all'), count: value(counts?.all) },
    ...EPG_MAPPING_MODES.map((entry) => ({
      value: entry,
      label: t(`admin.live.epg.mapping.filter.${entry}`),
      count: value(counts?.[entry]),
    })),
  ];
  const suggested = counts?.suggested ?? 0;
  const total = paged.total;

  return (
    <div className={styles.stack}>
      {suggested > 0 && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.live.epg.mapping.waiting', {
            count: suggested,
            number: number.format(suggested),
          })}
          actions={
            <>
              {mode !== 'suggested' && (
                <AriaButton onPress={() => onFilter({ mode: 'suggested' })}>
                  {t('admin.live.epg.mapping.showSuggested')}
                </AriaButton>
              )}
              <AriaButton
                icon="check"
                isPending={acceptAll.isPending}
                onPress={() => setAskAll(true)}
              >
                {t('admin.live.epg.mapping.acceptAll')}
              </AriaButton>
            </>
          }
        >
          {t('admin.live.epg.mapping.waitingBody')}
        </Notice>
      )}
      {failure && <Notice tone="danger" title={liveProblem(t, failure)} />}
      <ToggleToolbar
        label={t('admin.live.epg.mapping.filter.label')}
        options={options}
        value={mode ?? 'all'}
        onChange={(next) => onFilter({ mode: EPG_MAPPING_MODES.find((entry) => entry === next) })}
      />
      <span className={styles.filters}>
        <SearchField
          label={t('admin.live.epg.mapping.search')}
          placeholder={t('admin.live.epg.mapping.searchPlaceholder')}
          value={text}
          onChange={setText}
          showLabel
        />
      </span>
      {paged.first.isError ? (
        <Notice
          tone="danger"
          title={liveProblem(t, paged.first.error)}
          actions={
            <AriaButton icon="refresh" onPress={paged.retry}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      ) : !page ? (
        <Skeleton shape="block" />
      ) : total === 0 ? (
        <div className={styles.stack}>
          <Text tone="secondary">
            {mode || q ? t('admin.live.epg.mapping.noMatch') : t('admin.live.epg.mapping.empty')}
          </Text>
          {(mode || q) && (
            <span>
              <AriaButton
                onPress={() => {
                  setText('');
                  onFilter({ mode: undefined, q: undefined });
                }}
              >
                {t('admin.live.epg.mapping.showAll')}
              </AriaButton>
            </span>
          )}
        </div>
      ) : (
        <>
          <Text tone="secondary">
            {t('admin.live.epg.mapping.count', { count: total, number: number.format(total) })}
          </Text>
          {wide ? (
            <div className={styles.mappingTable}>
              <DataTable
                caption={t('admin.live.epg.mapping.caption')}
                columns={columns}
                rows={paged.slots}
                rowKey={(mapping) => String(mapping.channelId)}
                layout="fixed"
                virtual
                onRange={setSpan}
              />
            </div>
          ) : (
            <>
              <ul className={styles.mappingCards} aria-label={t('admin.live.epg.mapping.caption')}>
                {paged.slots.slice(0, shown).map((mapping, index) =>
                  mapping ? (
                    <li key={mapping.channelId} className={styles.mappingCard}>
                      {columns.map((column) =>
                        column.rowHeader ? (
                          <div key={column.key} className={styles.mappingCardHead}>
                            {column.cell(mapping)}
                          </div>
                        ) : (
                          <div key={column.key} className={styles.mappingCardField}>
                            {!column.hideHeader && (
                              <span className={styles.mappingCardTerm}>{column.header}</span>
                            )}
                            <span>{column.cell(mapping)}</span>
                          </div>
                        ),
                      )}
                    </li>
                  ) : (
                    <li key={`slot-${index}`}>
                      <Skeleton shape="line" />
                    </li>
                  ),
                )}
              </ul>
              {shown < total && (
                <span>
                  <AriaButton onPress={() => setShown((count) => count + CARD_PAGE)}>
                    {t('admin.live.epg.mapping.more')}
                  </AriaButton>
                </span>
              )}
            </>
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
          <Text tone="secondary" variant="caption">
            {t('admin.live.epg.mapping.oneSource')}
          </Text>
        </>
      )}
      <ConfirmDialog
        isOpen={askAll}
        onOpenChange={setAskAll}
        title={t('admin.live.epg.mapping.acceptAllTitle')}
        body={t('admin.live.epg.mapping.acceptAllBody')}
        confirmLabel={t('admin.live.epg.mapping.acceptAllAction')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => acceptAll.mutate()}
      />
      {editing && (
        <EpgMappingDialog
          mapping={editing}
          onClose={() => setEditing(undefined)}
          onSaved={(saved) =>
            changed(
              t('admin.live.epg.mapping.saved', {
                name: saved.channelName,
                target: mappingTarget(t, saved) ?? '',
              }),
            )
          }
        />
      )}
    </div>
  );
}
