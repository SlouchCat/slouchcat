import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { ButtonLink, Chip, Notice, ProgressBar, Skeleton, Text } from '@/ui';
import {
  AriaButton,
  ConfirmDialog,
  DataTable,
  afterDialogsClosed,
  afterRender,
  focusTitleIfLost,
  type DataColumn,
  type StatusMessage,
} from '@/ui/aria';
import { CompanionHint } from './CompanionHint';
import { proposalsOf } from './GrantDecisions';
import { GrantDialog } from './GrantDialog';
import { whenText } from './list/syncReport';
import { SyncReportNotice } from './list/SyncReportNotice';
import styles from './LiveTv.module.css';
import own from './SourcesTab.module.css';
import {
  deleteLiveSource,
  dismissLiveSyncReport,
  liveGrantsQuery,
  liveSourcesQuery,
  invalidateLiveTv,
  refreshLiveSource,
  updateLiveSourceFile,
  type LiveSource,
  type LiveSyncResult,
} from './queries';
import { errorVerdict, networkProblem, syncMessage } from './verdict';

/** A sync by hand: by the address of a list, or by a new file of a list from a file. */
interface Sync {
  source: LiveSource;
  file?: File;
  force: boolean;
}

/** A list from a file: no address, so no sync by hand, only a new file (B.19). */
const isFileList = (source: LiveSource) => source.kind === 'list' && source.origin === '';

/** A source with a channel list of its own (package 14): a list by address or file, a login. */
const hasList = (source: LiveSource) => source.kind === 'list' || source.kind === 'xtream';

/** An Xtream login warns this long before its end (10.2). */
const EXPIRY_WARNING_MS = 14 * 24 * 60 * 60 * 1000;

/** The chip of a source's runtime state. */
const stateTone = {
  idle: 'outline',
  receiving: 'success',
  recovering: 'warning',
  disturbed: 'danger',
} as const satisfies Record<LiveSource['state'], string>;

interface SourcesTabProps {
  /** The page's h1: it takes the focus when its control went (a removed row, ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** Opens the dialog of a source. */
  onEdit: (source: LiveSource) => void;
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
  /** The page leads back to this source after an order for the companion (concept 33, 7.4). */
  arriveAt?: number;
  onArrived?: () => void;
}

/**
 * «Quellen» (concept 31, 11.6): every source as a row with its kind, origin (never the address),
 * channels, reception slots («1 von 2 belegt», 5.6) and state with the problem class; per row
 * «Aktualisieren» for a list by address or «Neue Datei» for a list from a file (9.3), then
 * «Bearbeiten» and «Entfernen», which asks first. A sync the protection rule refuses keeps the old
 * state and says why; «Trotzdem übernehmen» takes it anyway (K31-F-04). Above the table, a source
 * that waits for a network grant or names a network fault (8.4, 8.5) has a notice of one sentence
 * with what to do; «Freigabe ansehen» opens its proposals. One without the multicast companion asks
 * for it there (concept 33). An Xtream login (section 10) shows its
 * user, state, end and the provider's connections in its row and «Anmeldung prüfen», which logs
 * in and syncs; a refused or ended
 * login, an end within 14 days and a provider with plain HTTP stand in a notice above the table.
 *
 * Package 14 (20.3.4, mockup «Quellen»): a source with a channel list shows how much of it is in
 * the offer, its chosen and partly marked groups with what is new, the last sync, and «Senderliste»;
 * the result of its last sync stands below the table until it is closed, with «Neue zeigen».
 */
export function SourcesTab({ titleRef, onEdit, onMessage, arriveAt, onArrived }: SourcesTabProps) {
  const { t, i18n } = useTranslation();
  const day = new Intl.DateTimeFormat(intlLocale(i18n.language), { dateStyle: 'medium' });
  // The day the tab opened is enough for a warning 14 days ahead.
  const [now] = useState(() => Date.now());
  const queryClient = useQueryClient();
  const sources = useQuery(liveSourcesQuery);
  // The proposals only add notices: without an answer the table stands as it is.
  const grants = useQuery(liveGrantsQuery);
  const [granting, setGranting] = useState<LiveSource | null>(null);
  const [removing, setRemoving] = useState<LiveSource | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);

  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  // Its notice comes before its row: what is still to do there goes on (the open grant).
  const tab = useRef<HTMLDivElement>(null);
  const settled = !sources.isPending && !grants.isPending;
  useEffect(() => {
    if (arriveAt === undefined || !settled) return;
    const control =
      tab.current?.querySelector<HTMLElement>(`[data-source-notice="${arriveAt}"] button`) ??
      tab.current?.querySelector<HTMLElement>(
        `[data-row-key="${arriveAt}"] :is(a[href], button:not(:disabled))`,
      );
    (control ?? titleRef.current)?.focus();
    onArrived?.();
  }, [arriveAt, settled, onArrived, titleRef]);
  const fileInput = useRef<HTMLInputElement>(null);
  const [fileFor, setFileFor] = useState<LiveSource | null>(null);
  // The refused sync, kept for «Trotzdem übernehmen» (with its file, for a list from a file).
  const [refused, setRefused] = useState<{
    sync: Sync;
    reason: NonNullable<LiveSyncResult['refused']>;
  } | null>(null);
  const sync = useMutation({
    mutationFn: ({ source, file, force }: Sync): Promise<LiveSyncResult> =>
      file ? updateLiveSourceFile(source.id, file, force) : refreshLiveSource(source.id, force),
    onSuccess: async (result, request) => {
      if (result.refused) {
        setRefused({ sync: request, reason: result.refused });
        onMessage(null);
      } else {
        setRefused(null);
        onMessage(syncMessage(t, request.source.name, result));
      }
      await invalidateLiveTv(queryClient);
      // «Trotzdem übernehmen» goes with its notice.
      const signal = unmounted.current?.signal;
      await afterRender(signal);
      if (!signal?.aborted) focusTitleIfLost(titleRef);
    },
  });
  const syncFailure = sync.error
    ? (errorVerdict(t, sync.error)?.text ?? problemMessage(t, sync.error))
    : null;

  const dismiss = useMutation({
    mutationFn: (source: LiveSource) => dismissLiveSyncReport(source.id),
    onSuccess: async () => {
      await invalidateLiveTv(queryClient);
      const signal = unmounted.current?.signal;
      await afterRender(signal);
      if (!signal?.aborted) focusTitleIfLost(titleRef);
    },
  });

  const remove = useMutation({
    mutationFn: (source: LiveSource) => deleteLiveSource(source.id),
    onSuccess: async (_data, source) => {
      onMessage(t('admin.tv.remove.done', { name: source.name }));
      await invalidateLiveTv(queryClient);
      const signal = unmounted.current?.signal;
      await afterDialogsClosed(signal);
      if (!signal?.aborted) focusTitleIfLost(titleRef);
    },
  });

  const columns: DataColumn<LiveSource>[] = [
    {
      key: 'name',
      header: t('admin.tv.columns.name'),
      rowHeader: true,
      cell: (source) => source.name,
    },
    {
      // The kind and, below it, where the source comes from (origin only, never the address).
      key: 'kind',
      width: '16%',
      header: t('admin.tv.columns.kind'),
      cell: (source) => (
        <span className={styles.kindCell}>
          <span>{t(`admin.tv.kinds.${source.kind}`)}</span>
          {source.origin ? (
            <span className={styles.origin}>{source.origin}</span>
          ) : (
            <span className={styles.problem}>{t('admin.tv.fromFile')}</span>
          )}
          {source.xtream && <span className={styles.problem}>{loginLine(source.xtream)}</span>}
        </span>
      ),
    },
    {
      // How much of the channel list is in the offer; a single address has its one channel.
      key: 'channels',
      width: '9rem',
      header: t('admin.tv.sources.columns.offer'),
      cell: (source) =>
        hasList(source) && source.offer ? (
          <span className={own.share}>
            <span>
              {t('admin.tv.sources.shareMeter', {
                taken: source.offer.offered,
                total: source.offer.total,
              })}
            </span>
            <ProgressBar
              value={source.offer.total > 0 ? (source.offer.offered / source.offer.total) * 100 : 0}
              label={t('admin.tv.sources.share', {
                taken: source.offer.offered,
                total: source.offer.total,
              })}
            />
          </span>
        ) : (
          t('admin.tv.sources.channels', { count: source.channelCount })
        ),
    },
    {
      // The groups of the source: chosen, partly marked, and what came new.
      key: 'groups',
      width: '9rem',
      header: t('admin.tv.sources.columns.sourceGroups'),
      cell: (source) => {
        const offer = source.offer;
        if (!hasList(source) || !offer) return t('admin.tv.sources.none');
        const words = [
          offer.chosenGroups > 0
            ? t('admin.tv.sources.chosen', { count: offer.chosenGroups })
            : null,
          offer.markedGroups > 0
            ? t('admin.tv.sources.partly', { count: offer.markedGroups })
            : null,
        ].filter((word): word is string => word !== null);
        return (
          <span className={styles.kindCell}>
            <span>
              {words.length > 0 ? words.join(t('format.separator')) : t('admin.tv.sources.none')}
            </span>
            {(offer.newGroups > 0 || offer.newEntries > 0) && (
              <span className={own.fresh}>
                {offer.newGroups > 0 && (
                  <Chip tone="info">
                    {t('admin.tv.sources.newGroups', { count: offer.newGroups })}
                  </Chip>
                )}
                {offer.newEntries > 0 && (
                  <Chip tone="info">
                    {t('admin.tv.sources.newChannels', { count: offer.newEntries })}
                  </Chip>
                )}
              </span>
            )}
          </span>
        );
      },
    },
    {
      key: 'slots',
      width: '7rem',
      header: t('admin.tv.sources.columns.slots'),
      cell: (source) =>
        source.kind === 'guide'
          ? t('admin.tv.sources.none')
          : t('admin.tv.slotsValue', { inUse: source.slotsInUse, slots: source.slots }),
    },
    {
      key: 'state',
      width: '10rem',
      header: t('admin.tv.columns.state'),
      cell: (source) => (
        <span className={styles.state}>
          <Chip tone={stateTone[source.state]}>{t(`admin.tv.states.${source.state}`)}</Chip>
          {source.problem && (
            <span className={styles.problem}>{t(`admin.tv.problems.${source.problem}`)}</span>
          )}
          {hasList(source) && source.lastSync && (
            <span className={styles.problem}>
              {t('admin.tv.sources.lastSync', {
                when: whenText(t, source.lastSync.at, intlLocale(i18n.language)),
              })}
            </span>
          )}
        </span>
      ),
    },
    {
      key: 'actions',
      width: '14rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (source) => (
        <span className={styles.actions}>
          {hasList(source) && (
            <ButtonLink
              variant="secondary"
              size="sm"
              href={paths.adminTvSource(source.id)}
              aria-label={t('admin.tv.sources.listLabel', { name: source.name })}
            >
              {t('admin.tv.sources.list')}
            </ButtonLink>
          )}
          {source.kind === 'xtream' && (
            <AriaButton
              variant="ghost"
              size="sm"
              aria-label={t('admin.tv.xtream.checkLabel', { name: source.name })}
              isPending={sync.isPending && sync.variables.source.id === source.id}
              onPress={() => sync.mutate({ source, force: false })}
            >
              {t('admin.tv.xtream.check')}
            </AriaButton>
          )}
          {source.kind === 'list' &&
            (isFileList(source) ? (
              <AriaButton
                variant="ghost"
                size="sm"
                aria-label={t('admin.tv.sync.fileLabel', { name: source.name })}
                isPending={sync.isPending && sync.variables.source.id === source.id}
                onPress={() => {
                  setFileFor(source);
                  fileInput.current?.click();
                }}
              >
                {t('admin.tv.sync.file')}
              </AriaButton>
            ) : (
              <AriaButton
                variant="ghost"
                size="sm"
                aria-label={t('admin.tv.sources.syncLabel', { name: source.name })}
                isPending={sync.isPending && sync.variables.source.id === source.id}
                onPress={() => sync.mutate({ source, force: false })}
              >
                {t('admin.tv.sources.sync')}
              </AriaButton>
            ))}
          <AriaButton
            variant="ghost"
            size="sm"
            aria-label={t('admin.tv.editLabel', { name: source.name })}
            onPress={() => onEdit(source)}
          >
            {t('admin.tv.edit')}
          </AriaButton>
          <AriaButton
            variant="dangerQuiet"
            size="sm"
            aria-label={t('admin.tv.remove.label', { name: source.name })}
            onPress={() => {
              setRemoving(source);
              setConfirmOpen(true);
            }}
          >
            {t('admin.tv.remove.action')}
          </AriaButton>
        </span>
      ),
    },
  ];

  /** User, state, end and the provider's connections of a login; never the password (10.3). */
  function loginLine(login: NonNullable<LiveSource['xtream']>): string {
    const parts = [
      t('admin.tv.xtream.user', { username: login.username }),
      t(`admin.tv.xtream.status.${login.status}`),
    ];
    if (login.expiresAt) {
      parts.push(t('admin.tv.xtream.until', { date: day.format(new Date(login.expiresAt)) }));
    }
    if (login.maxConnections !== undefined) {
      parts.push(
        t('admin.tv.xtream.connections', {
          active: login.activeConnections ?? 0,
          count: login.maxConnections,
        }),
      );
    }
    return parts.join(t('format.separator'));
  }

  /** The sentences of a login that needs attention: refused, ended, ending soon, plain HTTP. */
  function loginWarnings(source: LiveSource): { tone: 'warning' | 'danger'; texts: string[] } {
    const login = source.xtream;
    const texts: string[] = [];
    if (!login) return { tone: 'warning', texts };
    const failed = login.status === 'login_failed' || login.status === 'expired';
    if (login.status === 'login_failed' || login.status === 'expired') {
      texts.push(t(`admin.tv.xtream.warn.${login.status}`));
    }
    if (!failed && login.expiresAt) {
      const left = new Date(login.expiresAt).getTime() - now;
      if (left <= EXPIRY_WARNING_MS) {
        texts.push(
          t('admin.tv.xtream.warn.expiring', {
            date: day.format(new Date(login.expiresAt)),
          }),
        );
      }
    }
    if (login.httpOnly) texts.push(t('admin.tv.xtream.warn.httpOnly'));
    return { tone: failed ? 'danger' : 'warning', texts };
  }

  const list = sources.data ?? [];
  const logins = list.flatMap((source) => {
    const warnings = loginWarnings(source);
    return warnings.texts.length > 0 ? [{ source, ...warnings }] : [];
  });
  const reports = list.flatMap((source) =>
    hasList(source) && source.syncReport ? [{ source, report: source.syncReport }] : [],
  );
  const waiting = list.flatMap((source) => {
    const open = proposalsOf(grants.data?.proposals, source.id).length > 0;
    const companion = source.problem === 'companion_missing';
    const fault = networkProblem(t, source.problem);
    return open || fault || companion ? [{ source, open, fault, companion }] : [];
  });

  return (
    <div ref={tab} className={styles.tab}>
      {remove.error && <Notice tone="danger">{problemMessage(t, remove.error)}</Notice>}
      {syncFailure && <Notice tone="danger">{syncFailure}</Notice>}
      {refused && (
        <Notice
          tone="warning"
          title={t('admin.tv.sync.refusedTitle', { name: refused.sync.source.name })}
          actions={
            <AriaButton
              size="sm"
              isPending={sync.isPending}
              onPress={() => sync.mutate({ ...refused.sync, force: true })}
            >
              {t('admin.tv.sync.force')}
            </AriaButton>
          }
        >
          {`${t(`admin.tv.sync.refused.${refused.reason}`)} ${t('admin.tv.sync.refusedKept')}`}
        </Notice>
      )}
      <input
        ref={fileInput}
        type="file"
        accept=".m3u,.m3u8,.txt,.gz,audio/x-mpegurl,application/vnd.apple.mpegurl"
        hidden
        aria-label={t('admin.tv.sync.file')}
        onChange={(event) => {
          const picked = event.currentTarget.files?.[0];
          // The same file again is a new choice.
          event.currentTarget.value = '';
          if (picked && fileFor) sync.mutate({ source: fileFor, file: picked, force: false });
        }}
      />
      {waiting.length > 0 && (
        <div className={styles.notices}>
          {waiting.map(({ source, open, fault, companion }) => {
            const title =
              source.problem && (fault || companion)
                ? t('admin.tv.networkTitle', {
                    name: source.name,
                    problem: t(`admin.tv.problems.${source.problem}`),
                  })
                : t('admin.tv.grants.waitingTitle', { name: source.name });
            const show = open && (
              <AriaButton
                size="sm"
                aria-label={t('admin.tv.grants.openLabel', { name: source.name })}
                onPress={() => setGranting(source)}
              >
                {t('admin.tv.grants.open')}
              </AriaButton>
            );
            return (
              <div key={source.id} data-source-notice={source.id} className={styles.notices}>
                {companion ? (
                  <CompanionHint
                    place={{ at: 'source', sourceId: source.id }}
                    title={title}
                    actions={show}
                  />
                ) : (
                  <Notice tone="warning" live={false} title={title} actions={show}>
                    {fault ?? t('admin.tv.grants.waiting')}
                  </Notice>
                )}
              </div>
            );
          })}
        </div>
      )}
      {logins.length > 0 && (
        <div className={styles.notices}>
          {logins.map(({ source, tone, texts }) => (
            <Notice
              key={source.id}
              tone={tone}
              live={false}
              title={t('admin.tv.xtream.noticeTitle', { name: source.name })}
            >
              {texts.join(' ')}
            </Notice>
          ))}
        </div>
      )}
      {sources.isError && <Notice tone="danger" title={problemMessage(t, sources.error)} />}
      {sources.isPending ? (
        <Skeleton shape="block" />
      ) : list.length === 0 ? (
        !sources.isError && <Text tone="secondary">{t('admin.tv.empty')}</Text>
      ) : (
        <div className={`${styles.sourcesTable} ${own.table}`}>
          <DataTable
            caption={t('admin.tv.list')}
            columns={columns}
            rows={list}
            rowKey={(source) => String(source.id)}
            layout="fixed"
          />
        </div>
      )}
      {dismiss.error && <Notice tone="danger">{problemMessage(t, dismiss.error)}</Notice>}
      {reports.length > 0 && (
        <div className={styles.notices}>
          {reports.map(({ source, report }) => (
            <SyncReportNotice
              key={source.id}
              source={source}
              report={report}
              dismissing={dismiss.isPending && dismiss.variables.id === source.id}
              onDismiss={() => dismiss.mutate(source)}
            />
          ))}
        </div>
      )}
      {granting && (
        <GrantDialog
          source={granting}
          onClose={() => {
            setGranting(null);
            // The last decision took the notice and its button, the dialog's opener, with it.
            const signal = unmounted.current?.signal;
            void afterDialogsClosed(signal).then(() => {
              if (!signal?.aborted) focusTitleIfLost(titleRef);
            });
          }}
          onDecided={(sentence) => onMessage(sentence)}
        />
      )}
      {removing && (
        <ConfirmDialog
          isOpen={confirmOpen}
          onOpenChange={(open) => {
            setConfirmOpen(open);
            if (open) return;
            const signal = unmounted.current?.signal;
            void afterDialogsClosed(signal).then(() => {
              if (!signal?.aborted) focusTitleIfLost(titleRef);
            });
          }}
          title={t('admin.tv.remove.title', { name: removing.name })}
          body={t('admin.tv.remove.body')}
          confirmLabel={t('admin.tv.remove.confirm')}
          cancelLabel={t('common.cancel')}
          tone="danger"
          onConfirm={() => remove.mutate(removing)}
        />
      )}
    </div>
  );
}
