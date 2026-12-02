import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi, useNavigate } from '@tanstack/react-router';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import {
  ButtonLink,
  Chip,
  FactList,
  Icon,
  Notice,
  Skeleton,
  StatusDot,
  Text,
  TextLink,
  VisuallyHidden,
} from '@/ui';
import {
  ActionMenu,
  AdminPage,
  AriaButton,
  DataTable,
  StatusRegion,
  afterDialogsClosed,
  focusTitleIfLost,
  useStatusMessage,
  type DataColumn,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { EpgOfferNotice } from './EpgOfferNotice';
import { clockText, codeText, liveProblem, refreshText, siteText } from './format';
import { LocalNotAllowedRows } from './LocalNotAllowed';
import { ProposalButton } from './NetTargetProposal';
import {
  needsTargets,
  netTargetProblem,
  PRELOAD_ID,
  protocolText,
  waitingChannels,
} from './netTargets';
import { NotPermittedNotice } from './NotPermittedNotice';
import {
  liveAdminKeys,
  liveSourceImportsQuery,
  liveSourcesQuery,
  refreshLiveSource,
  testLiveSource,
} from './queries';
import { precautionText } from './receptionFormat';
import { RemoveSourceDialog } from './RemoveSourceDialog';
import { Responsibility } from './Responsibility';
import { InterfaceMissing, SourceEnabledSwitch, useSourceEnabled } from './SourceEnabled';
import { SourceTestResult } from './TestResult';
import type { LiveSource, LiveSourceTest } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/admin/live/sources');

/** While an import of a source runs, the list asks again this often for its progress. */
const IMPORT_POLL_MS = 2000;
/** How long the list waits at most for a refresh asked for here to begin (the job may queue). */
const AWAIT_RUN_MS = 10 * 60_000;

/** A refresh asked for here, by source: the end of its last import then, and until when to wait. */
type Awaited = ReadonlyMap<number, { lastImportAt: number; until: number }>;

/**
 * The list asks again while an import runs, and after «Jetzt aktualisieren» until the source shows
 * a newer end of an import: the refresh is a job that a worker starts a moment later, so the state
 * right after the request is still the old one (stage 2 open point, Z-11; as LA-10 since
 * 8ee20076). At most AWAIT_RUN_MS per request.
 */
export function sourcesPolling(
  sources: readonly LiveSource[] | undefined,
  awaiting: Awaited,
  now: number,
): boolean {
  return (sources ?? []).some((source) => {
    if (source.importState === 'running') return true;
    const asked = awaiting.get(source.id);
    return (
      asked !== undefined && (source.lastImportAt ?? 0) === asked.lastImportAt && now < asked.until
    );
  });
}

/** LA-02, the sources (concept 28, 15 section 3.2, stage 1a). */
export function LiveSourcesPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.sources.title')}>
      <SourcesContent />
    </AdminOnly>
  );
}

function SourcesContent() {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const search = route.useSearch();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const [message, setMessage] = useStatusMessage();
  const [awaiting, setAwaiting] = useState<Awaited>(() => new Map());
  const sources = useQuery({
    ...liveSourcesQuery,
    refetchInterval: (query) =>
      sourcesPolling(query.state.data, awaiting, Date.now()) ? IMPORT_POLL_MS : false,
  });
  // A source that was just added or that a link names stands open (eben Angelegtes ist offen).
  const [open, setOpen] = useState<ReadonlySet<string>>(
    () => new Set(search.open === undefined ? [] : [String(search.open)]),
  );

  const [tested, setTested] = useState<{ source: LiveSource; result: LiveSourceTest } | null>(null);
  const test = useMutation({
    mutationFn: (source: LiveSource) => testLiveSource({ sourceId: source.id }),
    onSuccess: (result, source) => setTested({ source, result }),
  });
  const refresh = useMutation({
    mutationFn: (source: LiveSource) => refreshLiveSource(source.id),
    onSuccess: async (_job, source) => {
      setAwaiting((was) =>
        new Map(was).set(source.id, {
          lastImportAt: source.lastImportAt ?? 0,
          until: Date.now() + AWAIT_RUN_MS,
        }),
      );
      setMessage(t('admin.live.sources.refreshing', { name: source.name }));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.sources });
    },
  });

  // «Aktiv» of a source (seventh addendum to question 37, points 7 and 8).
  const enabled = useSourceEnabled({ onDone: (text) => setMessage(text) });

  const [removing, setRemoving] = useState<LiveSource | null>(null);
  const failure = test.error ?? refresh.error ?? enabled.error;

  // «Diese Ziele freigeben» accepted (ninth addendum to question 37): the message here, a test of
  // that source is past, and the focus goes to the title when its button went with the notice.
  const proposalDone = async (text: string, next: LiveSource) => {
    setMessage(text);
    setTested((was) => (was?.source.id === next.id ? null : was));
    await afterDialogsClosed();
    focusTitleIfLost(titleRef);
  };

  const onMenu = (source: LiveSource, id: string) => {
    if (id === 'edit') void navigate({ to: paths.adminLiveSource(source.id) });
    if (id === 'remove') setRemoving(source);
  };

  const columns: DataColumn<LiveSource>[] = [
    {
      key: 'name',
      header: t('admin.live.sources.columns.name'),
      width: '11rem',
      rowHeader: true,
      cell: (source) => source.name,
    },
    {
      key: 'kind',
      header: t('admin.live.sources.columns.kind'),
      width: '7rem',
      cell: (source) => t(`admin.live.sources.kind.${source.kind}`),
    },
    {
      key: 'channels',
      header: t('admin.live.sources.columns.channels'),
      // Narrow: «Letzte Aktualisierung» takes the room (second review, item 3).
      width: '7rem',
      cell: (source) => (
        <span className={styles.nameText}>
          <span>
            {t('admin.live.sources.channelsValue', {
              active: number.format(source.counts.active),
              total: number.format(source.counts.channels),
            })}
          </span>
          {waitingChannels(source) > 0 && (
            // Text, not a chip: it wraps in a narrow column.
            <span className={styles.state}>
              <StatusDot state="warning" />
              {t('admin.live.notPermitted.badge', {
                count: waitingChannels(source),
                number: number.format(waitingChannels(source)),
              })}
            </span>
          )}
        </span>
      ),
    },
    {
      key: 'import',
      header: t('admin.live.sources.columns.import'),
      // The last and the next run in one column, and the badges of «Vorladen»: the row fits a
      // page of 1280 px with the switch «Aktiv». Whether «Vorladen» is on stands in the fold-out
      // (it is changed in LA-03 or LA-09, never here).
      cell: (source) => (
        <span className={styles.nameText}>
          <ImportState source={source} />
          <NextRefresh source={source} />
          <PreloadBadges source={source} />
        </span>
      ),
    },
    {
      key: 'enabled',
      header: t('admin.live.sources.enabled'),
      width: '9rem',
      // «Schnittstelle fehlt» stands under the switch and is the reason of its lock (S-13).
      cell: (source) => {
        const reason = source.interfaceMissing ? `live-source-interface-${source.id}` : undefined;
        return (
          <span className={styles.nameText}>
            <SourceEnabledSwitch
              source={source}
              label={
                <VisuallyHidden>
                  {t('admin.live.sources.enabledLabel', { name: source.name })}
                </VisuallyHidden>
              }
              describedBy={reason}
              onChange={(on) => enabled.mutate({ source, on })}
            />
            {reason && <InterfaceMissing id={reason} />}
          </span>
        );
      },
    },
    {
      key: 'actions',
      header: t('admin.live.sources.columns.actions'),
      hideHeader: true,
      align: 'end',
      // «Jetzt aktualisieren» is about 11.5rem wide; it never sticks out of the column.
      width: '13.5rem',
      // The buttons keep their words; on a narrow page they wrap onto a second line.
      cell: (source) => (
        <span className={`${styles.actions} ${styles.endActions}`}>
          <AriaButton
            variant="ghost"
            size="sm"
            icon="refresh"
            isDisabled={source.importState === 'running' || source.kind === 'single'}
            aria-label={t('admin.live.sources.refreshLabel', { name: source.name })}
            onPress={() => refresh.mutate(source)}
          >
            {t('admin.live.sources.refresh')}
          </AriaButton>
          <AriaButton
            variant="ghost"
            size="sm"
            isPending={test.isPending && test.variables?.id === source.id}
            aria-label={t('admin.live.sources.testLabel', { name: source.name })}
            onPress={() => test.mutate(source)}
          >
            {t('admin.live.sources.test')}
          </AriaButton>
          <ActionMenu
            rowName={source.name}
            items={[
              { id: 'edit', label: t('admin.live.sources.edit'), icon: 'pen' },
              { id: 'remove', label: t('admin.live.sources.remove'), icon: 'trash', danger: true },
            ]}
            onAction={(id) => onMenu(source, id)}
          />
        </span>
      ),
    },
  ];

  const list = useMemo(() => sources.data ?? [], [sources.data]);
  const mostly = list.filter(needsTargets);
  const failed = list.filter((source) => source.importState === 'failed');
  const held = list.filter((source) => source.importState === 'held');
  // Stage 3: a source with its switch on that refused a further connection (15 V-7).
  const single = list.filter(
    (source) => source.preloadEnabled === true && source.hint === 'single_connection',
  );

  return (
    <AdminPage
      title={t('admin.live.sources.title')}
      help={t('admin.live.sources.intro')}
      titleRef={titleRef}
      actions={
        <ButtonLink href={paths.adminLiveSourceNew} variant="primary" icon="plus">
          {t('admin.live.sources.add')}
        </ButtonLink>
      }
    >
      <div className={styles.page}>
        <Responsibility texts={['v1', 'v2']} />
        {failed.map((source) => (
          <Notice
            key={source.id}
            tone="warning"
            live={false}
            title={t('admin.live.sources.failedTitle', {
              name: source.name,
              reason: codeText(t, source.importError),
            })}
            actions={
              <TextLink href={`${paths.adminLiveSources}?open=${source.id}`}>
                {t('admin.live.sources.lastRuns')}
              </TextLink>
            }
          >
            {t('admin.live.sources.failedBody')}
          </Notice>
        ))}
        {held.map((source) => (
          <Notice
            key={source.id}
            tone="warning"
            live={false}
            title={t('admin.live.sources.heldTitle', { name: source.name })}
            actions={
              <TextLink href={`${paths.adminLiveSources}?open=${source.id}`}>
                {t('admin.live.sources.lastRuns')}
              </TextLink>
            }
          >
            {t('admin.live.sources.heldBody')}
          </Notice>
        ))}
        {/* A region of its own, always there: a notice that comes after an import is announced
            without the other messages of the page. */}
        <StatusRegion>
          {mostly.length > 0 && (
            <div className={styles.stack}>
              {mostly.map((source) => (
                <NotPermittedNotice
                  key={source.id}
                  source={source}
                  action={<ProposalButton source={source} onDone={proposalDone} />}
                />
              ))}
            </div>
          )}
        </StatusRegion>
        {single.map((source) => (
          <Notice
            key={`single-${source.id}`}
            tone="warning"
            live={false}
            title={t('admin.live.precaution.hint', { name: source.name })}
            actions={
              <TextLink href={`${paths.adminLiveSource(source.id)}#${PRELOAD_ID}`}>
                {t('admin.live.sources.edit')}
              </TextLink>
            }
          />
        ))}
        {/* A refused «Aktiv» in the words of the field error (S-13), every other problem as before. */}
        {failure && <Notice tone="danger" title={netTargetProblem(t, failure)} />}
        {tested && (
          <SourceTestResult
            result={tested.result}
            title={t('admin.live.sources.testOf', { name: tested.source.name })}
            freeTargets={<ProposalButton source={tested.source} onDone={proposalDone} />}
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
        {/* Right above the table: what a switch or a button of a row did stands near it. */}
        <StatusRegion message={message} />
        {sources.isPending ? (
          <Skeleton shape="block" />
        ) : list.length === 0 && !sources.isError ? (
          <div className={styles.stack}>
            <Text tone="secondary">{t('admin.live.sources.empty')}</Text>
            <span>
              <ButtonLink href={paths.adminLiveSourceNew} variant="secondary" icon="plus">
                {t('admin.live.sources.add')}
              </ButtonLink>
            </span>
          </div>
        ) : (
          <DataTable
            caption={t('admin.live.sources.caption')}
            // Widths from the columns (M1 of the review of the seventh addendum): name and the
            // runs share what is left, the row fits a page of 1280 px without sideways scroll.
            layout="fixed"
            columns={columns}
            rows={list}
            rowKey={(source) => String(source.id)}
            expand={{
              render: (source) => (
                <SourceDetails
                  source={source}
                  noticed={needsTargets(source)}
                  onProposalDone={proposalDone}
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
        )}
      </div>
      <RemoveSourceDialog
        source={removing}
        onClose={() => {
          setRemoving(null);
          void afterDialogsClosed().then(() => focusTitleIfLost(titleRef));
        }}
        onRemoved={async (source) => {
          setMessage(t('admin.live.sources.removed', { name: source.name }));
          await afterDialogsClosed();
          titleRef.current?.focus();
        }}
      />
    </AdminPage>
  );
}

/** «heute 06:00 · in Ordnung» or «fehlgeschlagen» with its dot; the progress while it runs. */
function ImportState({ source }: { source: LiveSource }) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const number = new Intl.NumberFormat(locale);
  const targets = source.localTargets?.length ?? 0;
  // «2 feste Ziele im Heimnetz» stands in every state (LA-02 «Abzeichen», stage H). Text with its
  // sign, not a chip: it wraps in the column, so the row fits a page of 1280 px.
  const targetsBadge =
    targets > 0 ? (
      <span className={styles.state}>
        <Icon name="home" size="sm" />
        <span>
          {[
            t('admin.live.sources.targets', { count: targets, number: number.format(targets) }),
            // HTTP, UDP/RTP: which protocols the targets allow (security review S4).
            [...new Set((source.localTargets ?? []).map((target) => target.protocol))]
              .sort()
              .map((protocol) => protocolText(t, protocol))
              .join(t('format.listSeparator')),
          ].join(t('format.separator'))}
        </span>
      </span>
    ) : null;
  if (source.importState === 'running') {
    return (
      <span className={styles.nameText}>
        <span className={styles.state}>
          <StatusDot state="active" />
          {source.progress && source.progress.total > 0
            ? t('admin.live.sources.progress', {
                done: number.format(source.progress.done),
                total: number.format(source.progress.total),
              })
            : t('admin.live.sources.importState.running')}
        </span>
        {targetsBadge}
      </span>
    );
  }
  if (source.importState === 'never')
    return (
      <span className={styles.nameText}>
        {t('admin.live.sources.importState.never')}
        {targetsBadge}
      </span>
    );
  const tone =
    source.importState === 'failed'
      ? 'danger'
      : source.importState === 'held'
        ? 'warning'
        : 'success';
  return (
    <span className={styles.nameText}>
      <span className={styles.state}>
        <StatusDot state={tone} />
        {[
          source.lastImportAt === undefined
            ? undefined
            : clockText(source.lastImportAt, now, locale),
          t(`admin.live.sources.importState.${source.importState}`),
        ]
          .filter(Boolean)
          .join(t('format.separator'))}
      </span>
      {targetsBadge}
      {source.runtime?.singleStream && (
        <span className={styles.badges}>
          <Chip tone="warning">{t('admin.live.sources.singleStream')}</Chip>
        </span>
      )}
      {source.accessState === 'check' && (
        <span className={styles.badges}>
          <Chip tone="danger">{t('admin.live.sources.accessCheck')}</Chip>
        </span>
      )}
    </span>
  );
}

/**
 * The fold-out of a source: scheme, host and port of its address, what an import takes over,
 * its groups, missing channels, and the last five runs with the way to their result (LA-04).
 */
function SourceDetails({
  source,
  noticed,
  onProposalDone,
}: {
  source: LiveSource;
  noticed: boolean;
  onProposalDone: (message: string, next: LiveSource) => Promise<void>;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const number = new Intl.NumberFormat(locale);
  const runs = useQuery(liveSourceImportsQuery(source.id));
  // A new end of an import (the list asks again after «Jetzt aktualisieren») brings its runs anew.
  const queryClient = useQueryClient();
  const attempt = `${source.importState}:${source.lastImportAt ?? 0}`;
  const shownAttempt = useRef(attempt);
  useEffect(() => {
    if (shownAttempt.current === attempt) return;
    shownAttempt.current = attempt;
    void queryClient.invalidateQueries({
      queryKey: liveSourceImportsQuery(source.id).queryKey,
      exact: true,
    });
  }, [attempt, queryClient, source.id]);
  const onOff = (value: boolean) => t(value ? 'admin.live.on' : 'admin.live.off');
  return (
    <div className={styles.stack}>
      <FactList
        facts={[
          [
            t('admin.live.sources.details.site'),
            source.kind === 'm3u_file'
              ? t('admin.live.sources.details.file')
              : (siteText(t, source.site) ?? '–'),
          ],
          [
            t('admin.live.sources.details.access'),
            t(source.hasCredentials ? 'admin.live.secret.set' : 'admin.live.secret.notSet'),
          ],
          [t('admin.live.sources.details.refresh'), refreshText(t, source.refresh, locale)],
          [t('admin.live.sources.details.newChannels'), onOff(source.newChannelsEnabled)],
          [t('admin.live.sources.details.groups'), number.format(source.counts.groups)],
          [t('admin.live.sources.details.missing'), number.format(source.counts.missing)],
          [t('admin.live.sources.details.origins'), number.format(source.origins.length)],
          [
            t('admin.live.sources.details.targets'),
            source.localTargets?.length
              ? t('admin.live.netTargets.summary', { count: source.localTargets.length })
              : t('admin.live.netTargets.summaryNone'),
          ],
          ...(source.listenInterface
            ? ([[t('admin.live.sources.details.interface'), source.listenInterface]] as const)
            : []),
          [t('admin.live.sources.details.preload'), precautionText(t, source, now, locale)],
        ]}
      />
      {source.hostMismatch && (
        <Text tone="secondary">{t('admin.live.sources.details.hostMismatch')}</Text>
      )}
      {(source.localNotAllowed?.length ?? 0) > 0 && (
        <OutsideTargets source={source} noticed={noticed} onProposalDone={onProposalDone} />
      )}
      <EpgOfferNotice source={source} />
      <h3 className={styles.sectionTitle}>{t('admin.live.sources.details.runs')}</h3>
      {runs.isPending ? (
        <Skeleton shape="block" />
      ) : runs.isError ? (
        <Text tone="secondary">{liveProblem(t, runs.error)}</Text>
      ) : runs.data.length === 0 ? (
        <Text tone="secondary">{t('admin.live.sources.details.noRuns')}</Text>
      ) : (
        <ul className={styles.rows}>
          {runs.data.slice(0, 5).map((run) => (
            <li key={run.id} className={styles.row}>
              <span className={styles.rowHead}>
                <StatusDot
                  state={
                    run.outcome === 'failed'
                      ? 'danger'
                      : run.outcome === 'held'
                        ? 'warning'
                        : 'success'
                  }
                />
                <TextLink href={paths.adminLiveImport(source.id, run.id)}>
                  {[
                    clockText(run.startedAt, now, locale),
                    t(`admin.live.import.outcome.${run.outcome}`),
                  ].join(t('format.separator'))}
                </TextLink>
              </span>
              <span className={styles.detail}>
                {run.outcome === 'failed'
                  ? codeText(t, run.error)
                  : t('admin.live.import.countsLine', {
                      new: number.format(run.counts.new ?? 0),
                      changed: number.format(run.counts.changed ?? 0),
                      missing: number.format(run.counts.missing ?? 0),
                    })}
              </span>
            </li>
          ))}
        </ul>
      )}
      <span className={styles.actions}>
        <ButtonLink
          href={paths.adminLiveSource(source.id)}
          variant="secondary"
          size="sm"
          icon="pen"
        >
          {t('admin.live.sources.edit')}
        </ButtonLink>
      </span>
    </div>
  );
}

/**
 * The summary row of entries outside the fixed targets (LA-02, 12 4.5): how many channels point to
 * the home network, per network /28 (/124) and port, with «Diese Ziele freigeben» (the proposal of
 * the server). The notice above the table (`noticed`) says the number and has the button already:
 * then only networks and ports.
 */
function OutsideTargets({
  source,
  noticed,
  onProposalDone,
}: {
  source: LiveSource;
  noticed: boolean;
  onProposalDone: (message: string, next: LiveSource) => Promise<void>;
}) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const rows = source.localNotAllowed ?? [];
  const entries = rows.reduce((sum, row) => sum + row.entries, 0);
  return (
    <section
      className={`${styles.stack} ${styles.fitPage}`}
      aria-labelledby={`live-outside-${source.id}`}
    >
      <h3 id={`live-outside-${source.id}`} className={styles.sectionTitle}>
        {t('admin.live.netTargets.outsideTitle')}
      </h3>
      {!noticed && (
        <Text tone="secondary">
          {t('admin.live.netTargets.outside', { count: entries, number: number.format(entries) })}
        </Text>
      )}
      <LocalNotAllowedRows rows={rows} />
      {!noticed && (
        <span className={styles.actions}>
          <ProposalButton source={source} size="sm" onDone={onProposalDone} />
        </span>
      )}
    </section>
  );
}

/**
 * «Nächste · morgen 06:00 · alle 24 Stunden um 06:00» under the last run, or «nur von Hand»
 * (stage 1b): the time of the next run and the interval, in one line that wraps in the column.
 */
function NextRefresh({ source }: { source: LiveSource }) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const refresh = source.refresh;
  return (
    <span className={styles.detail}>
      {!refresh || refresh.everyMinutes === 0
        ? t('admin.live.sources.byHand')
        : [
            t('admin.live.sources.columns.next'),
            refresh.next === undefined
              ? t('admin.live.sources.nextUnknown')
              : clockText(refresh.next, now, locale),
            refreshText(t, refresh, locale),
          ].join(t('format.separator'))}
    </span>
  );
}

/**
 * The badges of «Vorladen» (LA-02, stage 3): «vorsorglicher Empfang ruht bis 20:28» while it
 * rests, and «Nur eine Verbindung?» when the source refused a further connection or cut the older
 * one with the switch on (`hint: single_connection`; the notice above the table leads to the
 * switch). On or off stands in the fold-out.
 */
function PreloadBadges({ source }: { source: LiveSource }) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const on = source.preloadEnabled === true;
  const resting = on ? source.runtime?.precautionResting : undefined;
  const single = on && source.hint === 'single_connection';
  if (!resting && !single) return null;
  // Text with a dot, not chips: they wrap in the column (as the waiting channels).
  return (
    <>
      {resting && (
        <span className={styles.state}>
          <StatusDot state="warning" />
          {t('admin.live.precaution.restingBadge', {
            time: resting.until === undefined ? '–' : clockText(resting.until, now, locale),
          })}
        </span>
      )}
      {single && (
        <span className={styles.state}>
          <StatusDot state="warning" />
          {t('admin.live.precaution.hintChip')}
        </span>
      )}
    </>
  );
}
