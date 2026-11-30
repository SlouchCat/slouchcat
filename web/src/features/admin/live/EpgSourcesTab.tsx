import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useEffect, useMemo, useRef, useState, type FormEvent, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import {
  Chip,
  FactList,
  Notice,
  SelectField,
  Skeleton,
  StatusDot,
  Text,
  VisuallyHidden,
} from '@/ui';
import {
  ActionMenu,
  AriaButton,
  BandPanel,
  ConfirmDialog,
  DataTable,
  Form,
  SettingRow,
  Switch,
  afterRender,
  focusTitleIfLost,
  rankTo,
  type DataColumn,
} from '@/ui/aria';
import { EpgSourceDialog } from './EpgSourceDialog';
import { EPG_STATE_DOT, counterTexts, dayText, heldText, shiftText } from './epgFormat';
import { EpgTestResult } from './EpgTestResult';
import { clockText, codeText, intervalText, liveProblem, siteAddress, siteText } from './format';
import {
  acceptHeldLiveEpgImport,
  deleteLiveEpgSource,
  liveAdminKeys,
  liveConfigQuery,
  liveEpgImportsQuery,
  liveEpgSourcesQuery,
  liveSourcesQuery,
  refreshLiveEpgSource,
  setLiveEpgSourceOrder,
  testLiveEpgSource,
  updateLiveConfig,
} from './queries';
import type { LiveConfig, LiveEpgSource, LiveEpgSourceTest, LiveSource } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

/** While an import runs, the list asks again this often for its state. */
const IMPORT_POLL_MS = 2000;
/** How long the list waits at most for a run asked for here to begin (the pool epg may be busy). */
const AWAIT_RUN_MS = 10 * 60_000;

/** «Vorschauzeitraum» 1 to 14 days, «Rückschau» 6 to 72 hours (09 2.6, 2.7). */
const PREVIEW_DAYS = Array.from({ length: 14 }, (_, index) => index + 1);
const LOOKBACK_HOURS = [6, 12, 24, 48, 72] as const;

/** What the dialog of LA-10 holds: a new source (maybe from an offer) or a stored one. */
export type EpgDialogState =
  { kind: 'new'; offer?: LiveSource } | { kind: 'edit'; source: LiveEpgSource };

/**
 * LA-10, the EPG sources (concept 28, 15 section 3.10, 09 2, 3.6): the table with state, numbers
 * and «Reicht bis», «Jetzt laden», «Testen», «Bearbeiten», «Entfernen», the order of the automatic
 * mapping, the runs in the fold-out with their warnings in plain words, a held run with «Trotzdem
 * übernehmen», the offers of lists that name an XMLTV address (Z-6) and the settings «Vorschau»,
 * «Rückschau» and «Sendungsbilder».
 */
export function EpgSourcesTab({
  open: initialOpen,
  dialog,
  onDialogChange,
  onMessage,
  titleRef,
}: {
  /** An EPG source that stands open (a link, eben Angelegtes). */
  open?: number;
  dialog: EpgDialogState | null;
  onDialogChange: (next: EpgDialogState | null) => void;
  onMessage: (text: string) => void;
  /** The page's h1: it takes the focus when the pressed button went with the change. */
  titleRef: RefObject<HTMLHeadingElement | null>;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const queryClient = useQueryClient();
  // A run asked for here («Jetzt laden», «Trotzdem übernehmen») is a job that the worker of the
  // pool epg starts a moment later, and a new source waits for its first import: until the source
  // shows a new attempt the list asks again, so the result shows without a reload. By source: its
  // last attempt when the run was asked for, and until when to wait.
  const [awaiting, setAwaiting] = useState<
    ReadonlyMap<number, { lastAttemptAt: number; until: number }>
  >(() => new Map());
  const awaitRun = (source: LiveEpgSource) =>
    setAwaiting((was) =>
      new Map(was).set(source.id, {
        lastAttemptAt: source.lastAttemptAt ?? 0,
        until: Date.now() + AWAIT_RUN_MS,
      }),
    );
  const sources = useQuery({
    ...liveEpgSourcesQuery,
    refetchInterval: (query) =>
      query.state.data?.some((source) => {
        const asked = awaiting.get(source.id);
        return (
          source.state === 'running' ||
          (source.state === 'new' && source.enabled) ||
          (asked !== undefined &&
            (source.lastAttemptAt ?? 0) === asked.lastAttemptAt &&
            Date.now() < asked.until)
        );
      })
        ? IMPORT_POLL_MS
        : false,
  });
  const channelSources = useQuery(liveSourcesQuery);
  const [open, setOpen] = useState<ReadonlySet<string>>(
    () => new Set(initialOpen === undefined ? [] : [String(initialOpen)]),
  );
  const openRow = (id: number) => setOpen((was) => new Set([...was, String(id)]));

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: liveAdminKeys.epgSources }),
      queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview }),
    ]);
    // «Trotzdem übernehmen» or a removed row may take the pressed button with it.
    await afterRender();
    focusTitleIfLost(titleRef);
  };
  const [tested, setTested] = useState<{ source: LiveEpgSource; result: LiveEpgSourceTest } | null>(
    null,
  );
  const test = useMutation({
    mutationFn: (source: LiveEpgSource) => testLiveEpgSource({ epgSourceId: source.id }),
    onSuccess: (result, source) => setTested({ source, result }),
  });
  const refresh = useMutation({
    mutationFn: (source: LiveEpgSource) => refreshLiveEpgSource(source.id),
    onSuccess: async (_job, source) => {
      awaitRun(source);
      onMessage(t('admin.live.epg.sources.loading', { name: source.name }));
      await refreshAll();
    },
  });
  const accept = useMutation({
    mutationFn: (source: LiveEpgSource) => acceptHeldLiveEpgImport(source.id),
    onSuccess: async (_job, source) => {
      awaitRun(source);
      onMessage(t('admin.live.epg.sources.accepting', { name: source.name }));
      await refreshAll();
    },
  });
  const order = useMutation({
    mutationFn: (ids: number[]) => setLiveEpgSourceOrder(ids),
    onSuccess: (next) => {
      queryClient.setQueryData(liveEpgSourcesQuery.queryKey, next);
      onMessage(t('admin.live.epg.sources.ordered'));
    },
  });
  const [removing, setRemoving] = useState<LiveEpgSource | null>(null);
  // The hints above the table fold away with their summary in the head (Marco's rule); a run
  // that needs the reader («Läufe ansehen») opens its row below. A failed or held import is an
  // error, and a folded section with an error opens itself (Marco's rule; set below).
  const [hintsOpen, setHintsOpen] = useState(false);
  const remove = useMutation({
    mutationFn: (source: LiveEpgSource) => deleteLiveEpgSource(source.id),
    onSuccess: async (_result, source) => {
      onMessage(t('admin.live.epg.sources.removed', { name: source.name }));
      await refreshAll();
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.epgMappings });
    },
  });
  const failure = test.error ?? refresh.error ?? accept.error ?? order.error ?? remove.error;

  const list = useMemo(
    () => [...(sources.data ?? [])].sort((a, b) => a.position - b.position),
    [sources.data],
  );
  const failed = list.filter((source) => source.state === 'failed');
  const held = list.filter((source) => source.state === 'held');
  const offers = (channelSources.data ?? []).filter((source) => source.epgOffer);
  const hintCount = failed.length + held.length + offers.length;
  // Opens when a failed or held import is there (also on the first load); the reader may fold it
  // again, and it stays folded until the failed or held sources change.
  const troubleKey = [...failed, ...held]
    .map((source) => `${source.id}:${source.state}`)
    .sort()
    .join(',');
  const [troubleSeen, setTroubleSeen] = useState('');
  if (troubleKey !== troubleSeen) {
    setTroubleSeen(troubleKey);
    if (troubleKey !== '') setHintsOpen(true);
  }
  // «1 Import fehlgeschlagen · 1 Datei zurückgehalten · 1 Angebot einer Liste» in the head.
  const hintSummary = [
    failed.length > 0
      ? t('admin.live.epg.sources.hintFailed', { count: failed.length, number: failed.length })
      : undefined,
    held.length > 0
      ? t('admin.live.epg.sources.hintHeld', { count: held.length, number: held.length })
      : undefined,
    offers.length > 0
      ? t('admin.live.epg.sources.hintOffer', { count: offers.length, number: offers.length })
      : undefined,
  ]
    .filter(Boolean)
    .join(t('format.separator'));

  const columns: DataColumn<LiveEpgSource>[] = [
    {
      key: 'name',
      header: t('admin.live.epg.sources.columns.name'),
      rowHeader: true,
      cell: (source) => source.name,
    },
    {
      key: 'kind',
      header: t('admin.live.epg.sources.columns.kind'),
      cell: (source) => t(`admin.live.epg.kind.${source.kind}`),
    },
    {
      key: 'every',
      header: t('admin.live.epg.sources.columns.every'),
      cell: (source) =>
        source.kind === 'file'
          ? t('admin.live.epg.sources.byUpload')
          : intervalText(t, source.everyMinutes ?? 0),
    },
    {
      key: 'state',
      header: t('admin.live.epg.sources.columns.state'),
      cell: (source) => <StateCell source={source} />,
    },
    {
      key: 'channels',
      header: t('admin.live.epg.sources.columns.channels'),
      align: 'end',
      cell: (source) => (source.counts.channels ? number.format(source.counts.channels) : '–'),
    },
    {
      key: 'programmes',
      header: t('admin.live.epg.sources.columns.programmes'),
      align: 'end',
      cell: (source) => (source.counts.programmes ? number.format(source.counts.programmes) : '–'),
    },
    {
      key: 'until',
      header: t('admin.live.epg.sources.columns.until'),
      cell: (source) => (source.until === undefined ? '–' : dayText(source.until, locale)),
    },
    {
      key: 'actions',
      header: t('admin.live.epg.sources.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (source) => (
        <span className={styles.actions}>
          <AriaButton
            variant="ghost"
            size="sm"
            icon="refresh"
            isDisabled={source.state === 'running'}
            isPending={refresh.isPending && refresh.variables?.id === source.id}
            aria-label={t('admin.live.epg.sources.loadLabel', { name: source.name })}
            onPress={() => refresh.mutate(source)}
          >
            {t('admin.live.epg.sources.load')}
          </AriaButton>
          <AriaButton
            variant="ghost"
            size="sm"
            isPending={test.isPending && test.variables?.id === source.id}
            aria-label={t('admin.live.epg.sources.testLabel', { name: source.name })}
            onPress={() => test.mutate(source)}
          >
            {t('admin.live.epg.sources.test')}
          </AriaButton>
          <ActionMenu
            rowName={source.name}
            items={[
              { id: 'edit', label: t('admin.live.epg.sources.edit'), icon: 'pen' },
              // The order of the automatic mapping (09 2.1), only with more than one source.
              ...(list.length > 1
                ? [
                    {
                      id: 'up',
                      label: t('admin.live.editor.up'),
                      disabled: list[0]?.id === source.id,
                    },
                    {
                      id: 'down',
                      label: t('admin.live.editor.down'),
                      disabled: list.at(-1)?.id === source.id,
                    },
                  ]
                : []),
              {
                id: 'remove',
                label: t('admin.live.epg.sources.remove'),
                icon: 'trash',
                danger: true,
              },
            ]}
            onAction={(id) => {
              if (id === 'edit') onDialogChange({ kind: 'edit', source });
              if (id === 'up' || id === 'down') {
                const index = list.findIndex((entry) => entry.id === source.id);
                order.mutate(
                  rankTo(list, index, index + (id === 'up' ? -1 : 1), 'move').map(
                    (entry) => entry.id,
                  ),
                );
              }
              if (id === 'remove') setRemoving(source);
            }}
          />
        </span>
      ),
    },
  ];

  return (
    <div className={styles.stack}>
      {hintCount > 0 && (
        <BandPanel
          collapsible
          isExpanded={hintsOpen}
          onExpandedChange={setHintsOpen}
          icon="warning"
          title={t('admin.live.epg.sources.hints', { count: hintCount })}
          meta={hintSummary}
        >
          <div className={styles.stack}>
            {failed.map((source) => (
              <Notice
                key={`failed-${source.id}`}
                tone="warning"
                live={false}
                title={t('admin.live.epg.sources.failedTitle', {
                  name: source.name,
                  reason: codeText(t, source.stateReason, 'epg'),
                })}
                actions={
                  <>
                    <AriaButton icon="refresh" onPress={() => refresh.mutate(source)}>
                      {t('admin.live.epg.sources.retry')}
                    </AriaButton>
                    <AriaButton variant="ghost" onPress={() => openRow(source.id)}>
                      {t('admin.live.epg.sources.showRuns')}
                    </AriaButton>
                  </>
                }
              >
                {source.until === undefined
                  ? t('admin.live.epg.sources.failedBodyEmpty')
                  : t('admin.live.epg.sources.failedBody', {
                      until: clockText(source.until, now, locale),
                    })}
              </Notice>
            ))}
            {held.map((source) => (
              <Notice
                key={`held-${source.id}`}
                tone="warning"
                live={false}
                title={t('admin.live.epg.sources.heldTitle', { name: source.name })}
                actions={
                  <>
                    <AriaButton
                      icon="check"
                      isPending={accept.isPending && accept.variables?.id === source.id}
                      onPress={() => accept.mutate(source)}
                    >
                      {t('admin.live.epg.sources.acceptHeld')}
                    </AriaButton>
                    <AriaButton variant="ghost" onPress={() => openRow(source.id)}>
                      {t('admin.live.epg.sources.showRuns')}
                    </AriaButton>
                  </>
                }
              >
                {t('admin.live.epg.sources.heldBody')}
              </Notice>
            ))}
            {offers.map((source) => (
              <Notice
                key={`offer-${source.id}`}
                tone="info"
                live={false}
                title={t('admin.live.epg.offer.title', { name: source.name })}
                actions={
                  <AriaButton
                    icon="plus"
                    onPress={() => onDialogChange({ kind: 'new', offer: source })}
                  >
                    {t('admin.live.epg.offer.action')}
                  </AriaButton>
                }
              >
                {t('admin.live.epg.offer.body', {
                  site: siteAddress(source.epgOffer?.site) ?? '–',
                })}
              </Notice>
            ))}
          </div>
        </BandPanel>
      )}
      {failure && <Notice tone="danger" title={liveProblem(t, failure)} />}
      {tested && (
        <EpgTestResult
          result={tested.result}
          zone={tested.source.naiveTimeZone}
          title={t('admin.live.epg.sources.testOf', { name: tested.source.name })}
        />
      )}
      {sources.isError && (
        <Notice
          tone="danger"
          title={liveProblem(t, sources.error)}
          actions={
            <AriaButton icon="refresh" onPress={() => void sources.refetch()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      {sources.isPending ? (
        <Skeleton shape="block" />
      ) : list.length === 0 && !sources.isError ? (
        <div className={styles.stack}>
          <Text tone="secondary">{t('admin.live.epg.sources.empty')}</Text>
          <span>
            <AriaButton icon="plus" onPress={() => onDialogChange({ kind: 'new' })}>
              {t('admin.live.epg.sources.add')}
            </AriaButton>
          </span>
        </div>
      ) : (
        <>
          {list.length > 1 && (
            <Text tone="secondary" variant="caption">
              {t('admin.live.epg.sources.orderHelp')}
            </Text>
          )}
          <DataTable
            caption={t('admin.live.epg.sources.caption')}
            columns={columns}
            rows={list}
            rowKey={(source) => String(source.id)}
            expand={{
              render: (source) => (
                <SourceDetails
                  source={source}
                  onEdit={() => onDialogChange({ kind: 'edit', source })}
                  onAccept={() => accept.mutate(source)}
                  accepting={accept.isPending && accept.variables?.id === source.id}
                />
              ),
              expandedKeys: open,
              onExpandedChange: (key, expanded) =>
                setOpen((was) => {
                  const next = new Set(was);
                  if (expanded) next.add(key);
                  else next.delete(key);
                  return next;
                }),
            }}
          />
        </>
      )}
      <EpgSettings onMessage={onMessage} />
      <ConfirmDialog
        isOpen={removing !== null}
        onOpenChange={(isOpen) => {
          if (!isOpen) setRemoving(null);
        }}
        tone="danger"
        title={t('admin.live.epg.sources.removeTitle', { name: removing?.name ?? '' })}
        body={removing ? removeBody(t, removing, number) : ''}
        confirmLabel={t('admin.live.epg.sources.removeAction')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => {
          if (removing) remove.mutate(removing);
        }}
      />
      {dialog && (
        <EpgSourceDialog
          source={dialog.kind === 'edit' ? dialog.source : undefined}
          offer={dialog.kind === 'new' ? dialog.offer : undefined}
          onClose={() => onDialogChange(null)}
          onSaved={async (saved, created) => {
            onMessage(
              t(created ? 'admin.live.epg.sources.created' : 'admin.live.epg.sources.saved', {
                name: saved.name,
              }),
            );
            // Eben Angelegtes ist offen.
            if (created) openRow(saved.id);
            await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
          }}
        />
      )}
    </div>
  );
}

/** The question before «Entfernen»: what goes with the source, and that the mapping is redone. */
function removeBody(t: TFunction, source: LiveEpgSource, number: Intl.NumberFormat): string {
  return [
    t('admin.live.epg.sources.removeData', {
      channels: number.format(source.counts.channels),
      programmes: number.format(source.counts.programmes),
    }),
    source.counts.mapped > 0
      ? t('admin.live.epg.sources.removeMapped', {
          count: source.counts.mapped,
          number: number.format(source.counts.mapped),
        })
      : undefined,
    t('admin.live.epg.sources.removeTv'),
  ]
    .filter(Boolean)
    .join(' ');
}

/** «heute 04:10 · erfolgreich», «fehlgeschlagen», «läuft …», with «veraltet» after 2 intervals. */
function StateCell({ source }: { source: LiveEpgSource }) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const at =
    source.state === 'failed' || source.state === 'held'
      ? source.lastAttemptAt
      : source.lastSuccessAt;
  return (
    <span className={styles.nameText}>
      <span className={styles.state}>
        <StatusDot state={EPG_STATE_DOT[source.state]} />
        {[
          at === undefined || source.state === 'running' ? undefined : clockText(at, now, locale),
          t(`admin.live.epg.state.${source.state}`),
        ]
          .filter(Boolean)
          .join(t('format.separator'))}
      </span>
      {(source.stale || source.fileMissing) && (
        <span className={styles.badges}>
          {source.stale && source.lastSuccessAt !== undefined && (
            <Chip tone="warning">
              {t('admin.live.epg.sources.stale', {
                time: clockText(source.lastSuccessAt, now, locale),
              })}
            </Chip>
          )}
          {source.fileMissing && <Chip tone="danger">{t('admin.live.epg.fileMissing')}</Chip>}
        </span>
      )}
      {(source.localTargets?.length ?? 0) > 0 && (
        <span className={styles.badges}>
          <Chip tone="info" icon="home">
            {t('admin.live.sources.targets', {
              count: source.localTargets?.length ?? 0,
              number: String(source.localTargets?.length ?? 0),
            })}
          </Chip>
        </span>
      )}
    </span>
  );
}

/**
 * The fold-out of an EPG source: where its data come from (scheme, host and port only, T-28),
 * the zone and the shift, the next fetch, the mapped channels, a held run with «Trotzdem
 * übernehmen», and the last ten runs with their warnings in plain words (09 4).
 */
function SourceDetails({
  source,
  onEdit,
  onAccept,
  accepting,
}: {
  source: LiveEpgSource;
  onEdit: () => void;
  onAccept: () => void;
  accepting: boolean;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const number = new Intl.NumberFormat(locale);
  const runs = useQuery(liveEpgImportsQuery(source.id));
  // A new attempt of the source (the list asks again while a run is awaited) brings its runs anew.
  const queryClient = useQueryClient();
  const attempt = `${source.state}:${source.lastAttemptAt ?? 0}`;
  const shownAttempt = useRef(attempt);
  useEffect(() => {
    if (shownAttempt.current === attempt) return;
    shownAttempt.current = attempt;
    void queryClient.invalidateQueries({
      queryKey: liveEpgImportsQuery(source.id).queryKey,
      exact: true,
    });
  }, [attempt, queryClient, source.id]);
  const site =
    source.kind === 'file'
      ? source.fileMissing
        ? t('admin.live.epg.fileMissing')
        : t('admin.live.epg.sources.details.file')
      : source.kind === 'xtream'
        ? t('admin.live.epg.sources.details.xtream', { name: source.inputSourceName ?? '–' })
        : (siteText(t, source.site) ?? '–');
  const newestHeld = runs.data?.find((run) => run.outcome === 'held');
  return (
    <div className={styles.stack}>
      <FactList
        facts={[
          [t('admin.live.epg.sources.details.site'), site],
          [
            t('admin.live.epg.sources.details.times'),
            [
              t('admin.live.epg.form.zoneSummary', { zone: source.naiveTimeZone }),
              t('admin.live.epg.form.shiftSummary', { shift: shiftText(t, source.shiftMinutes) }),
            ].join(t('format.separator')),
          ],
          [
            t('admin.live.epg.sources.details.next'),
            source.kind === 'file' || !source.everyMinutes
              ? t('admin.live.refresh.byHand')
              : source.nextFetchAt === undefined
                ? '–'
                : clockText(source.nextFetchAt, now, locale),
          ],
          [
            t('admin.live.epg.sources.details.asOf'),
            source.lastSuccessAt === undefined ? '–' : clockText(source.lastSuccessAt, now, locale),
          ],
          [t('admin.live.epg.sources.details.mapped'), number.format(source.counts.mapped)],
          ...(source.kind === 'url'
            ? ([
                [
                  t('admin.live.sources.details.targets'),
                  source.localTargets?.length
                    ? t('admin.live.netTargets.summary', { count: source.localTargets.length })
                    : t('admin.live.netTargets.summaryNone'),
                ],
              ] as const)
            : []),
        ]}
      />
      {source.state === 'held' && (
        <Notice
          tone="warning"
          live={false}
          title={heldText(t, newestHeld?.heldReason, number)}
          actions={
            <AriaButton icon="check" isPending={accepting} onPress={onAccept}>
              {t('admin.live.epg.sources.acceptHeld')}
            </AriaButton>
          }
        >
          {t('admin.live.epg.sources.heldBody')}
        </Notice>
      )}
      <h3 className={styles.sectionTitle}>{t('admin.live.epg.sources.details.runs')}</h3>
      {runs.isPending ? (
        <Skeleton shape="block" />
      ) : runs.isError ? (
        <Text tone="secondary">{liveProblem(t, runs.error)}</Text>
      ) : runs.data.length === 0 ? (
        <Text tone="secondary">{t('admin.live.epg.sources.details.noRuns')}</Text>
      ) : (
        <ul className={styles.rows} aria-label={t('admin.live.epg.sources.details.runs')}>
          {runs.data.map((run) => {
            const warnings = counterTexts(t, run, source, number);
            return (
              <li key={run.id} className={styles.row}>
                <span className={styles.rowHead}>
                  <StatusDot
                    state={
                      run.outcome === 'failed'
                        ? 'danger'
                        : run.outcome === 'held'
                          ? 'warning'
                          : run.outcome === 'running'
                            ? 'active'
                            : 'success'
                    }
                  />
                  <span className={styles.rowTitle}>
                    {[
                      clockText(run.startedAt, now, locale),
                      t(`admin.live.epg.outcome.${run.outcome}`),
                    ].join(t('format.separator'))}
                  </span>
                </span>
                <span className={styles.detail}>
                  {run.outcome === 'failed'
                    ? [
                        codeText(t, run.error, 'epg'),
                        run.errorOffset !== undefined
                          ? t('admin.live.epg.test.offset', {
                              offset: number.format(run.errorOffset),
                            })
                          : undefined,
                        t('admin.live.epg.sources.keptOld'),
                      ]
                        .filter(Boolean)
                        .join(' ')
                    : run.outcome === 'held'
                      ? heldText(t, run.heldReason, number)
                      : t('admin.live.epg.sources.runCounts', {
                          channels: number.format(run.channelsSeen ?? 0),
                          programmes: number.format(run.programmesKept ?? 0),
                        })}
                </span>
                {warnings.length > 0 && (
                  <ul className={styles.warnings}>
                    {warnings.map((warning) => (
                      <li key={warning}>{warning}</li>
                    ))}
                  </ul>
                )}
              </li>
            );
          })}
        </ul>
      )}
      <span className={styles.actions}>
        <AriaButton variant="secondary" size="sm" icon="pen" onPress={onEdit}>
          {t('admin.live.epg.sources.edit')}
        </AriaButton>
      </span>
    </div>
  );
}

/**
 * «Einstellungen» of LA-10, folded with its summary: «Vorschauzeitraum» (1 to 14 days),
 * «Rückschau» (6 to 72 hours), «Sendungsbilder laden» (only over the server, only public), with
 * the sentences that an EPG failure leaves TV alone and that the data are not in the backup.
 */
function EpgSettings({ onMessage }: { onMessage: (text: string) => void }) {
  const { t } = useTranslation();
  const config = useQuery(liveConfigQuery);
  const epg = config.data?.epg;
  return (
    <BandPanel
      collapsible
      icon="sliders"
      title={t('admin.live.epg.settings.title')}
      meta={
        epg
          ? [
              t('admin.live.epg.settings.daysMeta', { count: epg.days }),
              t('admin.live.epg.settings.lookbackMeta', { count: epg.lookbackHours }),
              t(
                epg.programmeImages
                  ? 'admin.live.epg.settings.imagesOn'
                  : 'admin.live.epg.settings.imagesOff',
              ),
            ].join(t('format.separator'))
          : undefined
      }
    >
      {config.isError ? (
        <Notice tone="danger" title={liveProblem(t, config.error)} />
      ) : !epg ? (
        <Skeleton shape="block" />
      ) : (
        <SettingsForm epg={epg} onMessage={onMessage} />
      )}
    </BandPanel>
  );
}

function SettingsForm({
  epg,
  onMessage,
}: {
  epg: LiveConfig['epg'];
  onMessage: (text: string) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [days, setDays] = useState(epg.days);
  const [lookback, setLookback] = useState(epg.lookbackHours);
  const [images, setImages] = useState(epg.programmeImages);
  const lookbacks: readonly number[] = (LOOKBACK_HOURS as readonly number[]).includes(lookback)
    ? LOOKBACK_HOURS
    : [...LOOKBACK_HOURS, lookback].sort((a, b) => a - b);
  const dirty =
    days !== epg.days || lookback !== epg.lookbackHours || images !== epg.programmeImages;
  const save = useMutation({
    mutationFn: () =>
      updateLiveConfig({ epg: { days, lookbackHours: lookback, programmeImages: images } }),
    onSuccess: (next) => {
      queryClient.setQueryData(liveConfigQuery.queryKey, next);
      onMessage(t('admin.live.epg.settings.saved'));
    },
  });
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (dirty) save.mutate();
  };
  return (
    <Form className={styles.stack} onSubmit={onSubmit}>
      <SettingRow
        label={t('admin.live.epg.settings.days')}
        help={t('admin.live.epg.settings.daysHelp')}
      >
        <SelectField
          label={t('admin.live.epg.settings.days')}
          hideLabel
          value={String(days)}
          options={PREVIEW_DAYS.map((value) => ({
            value: String(value),
            label: t('admin.live.epg.settings.daysValue', { count: value }),
          }))}
          onChange={(value) => {
            setDays(Number(value));
          }}
        />
      </SettingRow>
      <SettingRow
        label={t('admin.live.epg.settings.lookback')}
        help={t('admin.live.epg.settings.lookbackHelp')}
      >
        <SelectField
          label={t('admin.live.epg.settings.lookback')}
          hideLabel
          value={String(lookback)}
          options={lookbacks.map((value) => ({
            value: String(value),
            label: t('admin.live.epg.settings.lookbackValue', { count: value }),
          }))}
          onChange={(value) => {
            setLookback(Number(value));
          }}
        />
      </SettingRow>
      <SettingRow
        label={t('admin.live.epg.settings.images')}
        help={t('admin.live.epg.settings.imagesHelp')}
      >
        <Switch
          isSelected={images}
          onChange={(on) => {
            setImages(on);
          }}
        >
          <VisuallyHidden>{t('admin.live.epg.settings.images')}</VisuallyHidden>
        </Switch>
      </SettingRow>
      <Text tone="secondary">{t('admin.live.epg.settings.tvRuns')}</Text>
      <Text tone="secondary">{t('admin.live.epg.settings.backup')}</Text>
      {save.error && <Notice tone="danger" title={liveProblem(t, save.error)} />}
      <span className={styles.footer}>
        <span />
        <AriaButton type="submit" variant="primary" isPending={save.isPending}>
          {t('admin.live.epg.settings.save')}
        </AriaButton>
      </span>
    </Form>
  );
}
