import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { formatDateTime } from '@/lib/format';
import { Chip, Notice, Skeleton, Text } from '@/ui';
import {
  AriaButton,
  BandPanel,
  ConfirmDialog,
  DataTable,
  StatusStrip,
  afterDialogsClosed,
  focusTitleIfLost,
  type DataColumn,
  type StatusMessage,
} from '@/ui/aria';
import { CleanupNotices } from './CleanupNotices';
import { useCompanion } from './companionContext';
import { CompanionTodo } from './CompanionHint';
import { CompanionRefusalNotice } from './companionParts';
import styles from './LiveTv.module.css';
import { OverviewHome } from './OverviewHome';
import {
  LIVE_STATUS_POLL_MS,
  liveGrantsQuery,
  liveSourcesQuery,
  endLiveViewer,
  liveStatusQuery,
  invalidateLiveTv,
  type LiveStatusProblem,
  type LiveStatusSource,
  type LiveViewer,
  type LiveWarmChannel,
} from './queries';
import { problemHint, problemLabel } from './problems';
import { liveListsQuery } from './setup/queries';
import { useNetworkOpen } from './setup/useNetworkOpen';

/** The chip of a source's runtime state (as in «Quellen»). */
const stateTone = {
  idle: 'outline',
  receiving: 'success',
  recovering: 'warning',
  disturbed: 'danger',
} as const satisfies Record<LiveStatusSource['state'], string>;

/** A problem's key in the table: one line per cause (source and kind). */
const problemKey = (problem: LiveStatusProblem) => `${problem.sourceId ?? 0}:${problem.kind}`;

interface OverviewTabProps {
  /** The page's h1: it takes the focus when its control went (an ended viewer, ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
  /** «Freigaben ansehen»: the tab «Quellen», where each source's proposals open. */
  onShowGrants: () => void;
}

/**
 * «Übersicht» (concept 31, 11.6): first the channel lists and the sources with what is still to do
 * (OverviewHome, concept 34); below, the state of every source with its reception slots («1 von 2
 * belegt»), who watches what on which device and in which form, with «Beenden» after a
 * confirmation, the channels received without a viewer and why, the open network grants with the
 * way to them, and the problems: one line per cause with what, since when, who is affected and
 * what to do; «Details» shows the last technical message (for targets in the home network only
 * the class). Asked again every 5 s, paused while the confirmation is open. What the server
 * reports is shown as it is; a problem kind the page does not know yet gets a neutral label.
 */
export function OverviewTab({ titleRef, onMessage, onShowGrants }: OverviewTabProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const count = new Intl.NumberFormat(locale);
  const queryClient = useQueryClient();
  const { refusal } = useCompanion();
  const [ending, setEnding] = useState<LiveViewer | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);
  // Ends the waits for a closed dialog with the tab, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  const refocus = async () => {
    const signal = unmounted.current?.signal;
    await afterDialogsClosed(signal);
    if (!signal?.aborted) focusTitleIfLost(titleRef);
  };
  // The offer of each source, for the way into the clean-up (its count, no list of channels).
  const offers = useQuery(liveSourcesQuery);
  const lists = useQuery(liveListsQuery);
  const { data: grants } = useQuery(liveGrantsQuery);
  const waiting = useNetworkOpen();
  const status = useQuery({
    ...liveStatusQuery,
    refetchInterval: confirmOpen ? false : LIVE_STATUS_POLL_MS,
    refetchOnWindowFocus: !confirmOpen,
  });

  const end = useMutation({
    mutationFn: (viewer: LiveViewer) => endLiveViewer(viewer.id),
    onSuccess: async (_data, viewer) => {
      onMessage(
        t('admin.tv.overview.ended', { profile: viewer.profileName, channel: viewer.channelName }),
      );
      await invalidateLiveTv(queryClient);
      await refocus();
    },
  });

  if (status.isPending) return <Skeleton shape="block" />;
  if (status.isError) return <Notice tone="danger" title={problemMessage(t, status.error)} />;
  const { sources: reported, viewers, warm, openGrants, problems } = status.data;
  // A draft receives nothing yet; it stands above with the way to go on.
  const drafts = new Set((offers.data ?? []).filter((source) => source.setup).map(({ id }) => id));
  const sources = reported.filter((source) => !drafts.has(source.id));
  // Said once: at its source above, or by the draft that decides it at its end.
  const proposals = grants?.proposals ?? [];
  const saysGrants =
    openGrants > 0 &&
    waiting.size === 0 &&
    !(proposals.length > 0 && proposals.every((proposal) => proposal.draft));
  // Nothing was ever set up: the way to the first channels stands alone.
  const isBare =
    offers.isSuccess &&
    lists.isSuccess &&
    lists.data.lists.every((list) => list.count === 0) &&
    sources.length === 0 &&
    offers.data.length === drafts.size &&
    viewers.length + warm.length + problems.length === 0;
  const sourceName = new Map(sources.map((source) => [source.id, source.name]));
  const since = (iso: string) => <time dateTime={iso}>{formatDateTime(iso, locale)}</time>;

  const sourceColumns: DataColumn<LiveStatusSource>[] = [
    {
      key: 'name',
      header: t('admin.tv.columns.name'),
      rowHeader: true,
      cell: (source) => source.name,
    },
    {
      key: 'kind',
      width: '20%',
      header: t('admin.tv.columns.kind'),
      cell: (source) => t(`admin.tv.kinds.${source.kind}`),
    },
    {
      key: 'slots',
      width: '10rem',
      header: t('admin.tv.columns.slots'),
      cell: (source) =>
        source.kind === 'guide'
          ? '–'
          : t('admin.tv.slotsValue', { inUse: source.slotsInUse, slots: source.slots }),
    },
    {
      key: 'state',
      width: '30%',
      header: t('admin.tv.columns.state'),
      cell: (source) => (
        <span className={styles.state}>
          <Chip tone={stateTone[source.state]}>{t(`admin.tv.states.${source.state}`)}</Chip>
          {source.notice === 'active_cons' && (
            <span className={styles.problem}>{t('admin.tv.overview.activeCons')}</span>
          )}
        </span>
      ),
    },
  ];

  const viewerColumns: DataColumn<LiveViewer>[] = [
    {
      key: 'profile',
      header: t('admin.tv.overview.columns.profile'),
      rowHeader: true,
      cell: (viewer) => viewer.profileName,
    },
    {
      key: 'channel',
      header: t('admin.tv.overview.columns.channel'),
      cell: (viewer) => viewer.channelName,
    },
    {
      key: 'device',
      header: t('admin.tv.overview.columns.device'),
      cell: (viewer) =>
        viewer.device ? (
          viewer.device
        ) : (
          <span className={styles.problem}>{t('admin.tv.overview.unknownDevice')}</span>
        ),
    },
    {
      key: 'form',
      width: '9rem',
      header: t('admin.tv.overview.columns.form'),
      cell: (viewer) => t(`admin.tv.overview.forms.${viewer.form}`),
    },
    {
      key: 'since',
      width: '11rem',
      header: t('admin.tv.overview.columns.since'),
      cell: (viewer) => since(viewer.since),
    },
    {
      key: 'actions',
      width: '7rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (viewer) => (
        <AriaButton
          variant="dangerQuiet"
          size="sm"
          aria-label={t('admin.tv.overview.endLabel', {
            profile: viewer.profileName,
            channel: viewer.channelName,
          })}
          isPending={end.isPending && end.variables.id === viewer.id}
          onPress={() => {
            setEnding(viewer);
            setConfirmOpen(true);
          }}
        >
          {t('admin.tv.overview.end')}
        </AriaButton>
      ),
    },
  ];

  const warmColumns: DataColumn<LiveWarmChannel>[] = [
    {
      key: 'channel',
      header: t('admin.tv.overview.columns.channel'),
      rowHeader: true,
      cell: (channel) => channel.channelName,
    },
    {
      key: 'reason',
      width: '40%',
      header: t('admin.tv.overview.columns.reason'),
      // A channel received for a recording carries the mark of the recordings (Ergänzung,
      // `#web/verwaltung-uebersicht`): no title, no account (13.2).
      cell: (channel) =>
        channel.reason === 'recording' ? (
          <Chip tone="danger" icon="record">
            {t('admin.tv.overview.reasons.recording')}
          </Chip>
        ) : (
          t(`admin.tv.overview.reasons.${channel.reason}`)
        ),
    },
  ];

  /** Who a problem affects: its source and the channels, or the channels alone. */
  const affected = (problem: LiveStatusProblem) => {
    const channels =
      problem.kind === 'untrusted_proxy' || problem.kind === 'proxy_names_no_device'
        ? t('admin.tv.overview.homeChannels', { count: problem.channels })
        : t('admin.tv.overview.channels', { count: problem.channels });
    const name = problem.sourceId !== undefined ? sourceName.get(problem.sourceId) : undefined;
    return (
      <span className={styles.kindCell}>
        {name && <span>{name}</span>}
        <span className={styles.problem}>{channels}</span>
      </span>
    );
  };

  const problemColumns: DataColumn<LiveStatusProblem>[] = [
    {
      key: 'what',
      width: '24%',
      header: t('admin.tv.overview.columns.problem'),
      rowHeader: true,
      cell: (problem) => problemLabel(t, i18n, problem),
    },
    {
      key: 'affected',
      width: '20%',
      header: t('admin.tv.overview.columns.affected'),
      cell: affected,
    },
    {
      key: 'since',
      width: '11rem',
      header: t('admin.tv.overview.columns.since'),
      cell: (problem) => since(problem.since),
    },
    {
      key: 'todo',
      header: t('admin.tv.overview.columns.todo'),
      cell: (problem) =>
        problem.kind === 'companion_missing' ? (
          <CompanionTodo sourceId={problem.sourceId} />
        ) : (
          (problemHint(t, i18n, problem) ?? '–')
        ),
    },
  ];

  if (isBare) {
    return (
      <div className={styles.tab}>
        <OverviewHome titleRef={titleRef} onMessage={onMessage} />
      </div>
    );
  }
  return (
    <div className={styles.tab}>
      <OverviewHome titleRef={titleRef} onMessage={onMessage} />
      <CleanupNotices sources={offers.data ?? []} />
      <StatusStrip
        label={t('admin.tv.overview.summary')}
        heading
        tiles={[
          {
            key: 'viewers',
            label: t('admin.tv.overview.viewers'),
            value: count.format(viewers.length),
          },
          { key: 'warm', label: t('admin.tv.overview.warm'), value: count.format(warm.length) },
          {
            key: 'problems',
            label: t('admin.tv.overview.problems'),
            value: count.format(problems.length),
            tone: problems.length > 0 ? 'warning' : 'neutral',
          },
        ]}
      />
      {end.error && <Notice tone="danger">{problemMessage(t, end.error)}</Notice>}
      {refusal?.place.at === 'overview' && <CompanionRefusalNotice refusal={refusal} />}
      {saysGrants && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.tv.overview.grantsOpen', { count: openGrants })}
          actions={
            <AriaButton size="sm" onPress={onShowGrants}>
              {t('admin.tv.overview.grantsShow')}
            </AriaButton>
          }
        >
          {t('admin.tv.overview.grantsHelp')}
        </Notice>
      )}

      <BandPanel title={t('admin.tv.overview.problems')} icon="warning">
        {problems.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.overview.noProblems')}</Text>
        ) : (
          <DataTable
            caption={t('admin.tv.overview.problems')}
            columns={problemColumns}
            rows={problems}
            rowKey={problemKey}
            layout="fixed"
            expand={{
              render: (problem) => (
                <span className={styles.details}>
                  <span>{t('admin.tv.overview.detail')}</span>
                  <span className={styles.origin}>{problem.detail ?? '–'}</span>
                </span>
              ),
            }}
          />
        )}
      </BandPanel>

      <BandPanel title={t('admin.tv.overview.viewers')} icon="users">
        {viewers.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.overview.noViewers')}</Text>
        ) : (
          <DataTable
            caption={t('admin.tv.overview.viewers')}
            columns={viewerColumns}
            rows={viewers}
            rowKey={(viewer) => String(viewer.id)}
            layout="fixed"
          />
        )}
      </BandPanel>

      <BandPanel title={t('admin.tv.overview.sources')} icon="tv">
        {sources.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.empty')}</Text>
        ) : (
          <DataTable
            caption={t('admin.tv.overview.sources')}
            columns={sourceColumns}
            rows={sources}
            rowKey={(source) => String(source.id)}
            layout="fixed"
          />
        )}
      </BandPanel>

      <BandPanel title={t('admin.tv.overview.warm')} icon="activity">
        {warm.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.overview.noWarm')}</Text>
        ) : (
          <DataTable
            caption={t('admin.tv.overview.warm')}
            columns={warmColumns}
            rows={warm}
            rowKey={(channel) => String(channel.channelId)}
            layout="fixed"
          />
        )}
      </BandPanel>

      {ending && (
        <ConfirmDialog
          isOpen={confirmOpen}
          onOpenChange={(open) => {
            setConfirmOpen(open);
            if (!open) void refocus();
          }}
          title={t('admin.tv.overview.endTitle', { profile: ending.profileName })}
          body={t('admin.tv.overview.endBody', { channel: ending.channelName })}
          confirmLabel={t('admin.tv.overview.endConfirm')}
          cancelLabel={t('common.cancel')}
          tone="danger"
          onConfirm={() => end.mutate(ending)}
        />
      )}
    </div>
  );
}
