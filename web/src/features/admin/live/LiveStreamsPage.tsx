import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useId, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { FactList, Notice, Skeleton, StatusDot, Text } from '@/ui';
import {
  AdminPage,
  AriaButton,
  ConfirmDialog,
  DataTable,
  StatusRegion,
  StatusStrip,
  ToggleToolbar,
  afterDialogsClosed,
  focusTitleIfLost,
  useStatusMessage,
  type DataColumn,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import {
  INGEST_DOT,
  audioText,
  channelLabel,
  codeText,
  hasReceiver,
  durationText,
  kbpsText,
  liveProblem,
  siteParts,
  siteText,
  videoText,
} from './format';
import {
  LIVE_POLL_MS,
  liveAdminKeys,
  liveConfigQuery,
  liveIngestsQuery,
  reconnectLiveIngest,
  stopLiveIngest,
  switchLiveIngestSource,
} from './queries';
import { deferralText } from './receptionFormat';
import type { LiveIngest, LiveIngestState, LiveUdpCounters } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

/** The states of the filter in the order of the concept (15 section 3.12). */
const STATES = [
  'running',
  'connecting',
  'reconnecting',
  'grace',
  'deferred',
  'not_permitted',
  'disturbed',
] as const satisfies readonly LiveIngestState[];
type Filter = 'all' | LiveIngestState;

/** The channel has a receiver. */
const received = (ingest: LiveIngest) => ingest.state !== 'deferred' && hasReceiver(ingest);

/**
 * LA-12, the receivers Slouchcat runs now (concept 28, 15 section 3.12, stage 1a); since stage 3
 * the permanent and scheduled channels «zurückgestellt» with their cause, the hold reasons of the
 * strategies and «Zur nächsten Quelle wechseln».
 */
export function LiveStreamsPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.streams.title')}>
      <StreamsContent />
    </AdminOnly>
  );
}

function StreamsContent() {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const queryClient = useQueryClient();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const clock = useNow();
  const [message, setMessage] = useStatusMessage();
  const [stopping, setStopping] = useState<LiveIngest | null>(null);
  const ingests = useQuery({
    ...liveIngestsQuery,
    // The poll waits while the question is open (15 section 2).
    refetchInterval: stopping ? false : LIVE_POLL_MS,
  });
  const config = useQuery(liveConfigQuery);
  const [filter, setFilter] = useState<Filter>('all');

  const reconnect = useMutation({
    mutationFn: (ingest: LiveIngest) => reconnectLiveIngest(ingest.channelId),
    onSuccess: async (_data, ingest) => {
      setMessage(t('admin.live.streams.reconnecting', { name: channelLabel(ingest) }));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.ingests });
    },
  });
  const nextSource = useMutation({
    mutationFn: (ingest: LiveIngest) => switchLiveIngestSource(ingest.channelId),
    onSuccess: async (_data, ingest) => {
      setMessage(t('admin.live.streams.switching', { name: channelLabel(ingest) }));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.ingests });
    },
  });
  const stop = useMutation({
    mutationFn: (ingest: LiveIngest) => stopLiveIngest(ingest.channelId),
    onSuccess: async (_data, ingest) => {
      setMessage(t('admin.live.streams.stopped', { name: channelLabel(ingest) }));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.ingests });
      await afterDialogsClosed();
      focusTitleIfLost(titleRef);
    },
  });

  const list = ingests.data ?? [];
  const receivers = list.filter(hasReceiver);
  const now = ingests.dataUpdatedAt || clock;
  const shown = filter === 'all' ? list : list.filter((ingest) => ingest.state === filter);
  const viewers = list.reduce((sum, ingest) => sum + ingest.viewers, 0);
  // Recordings per receiver only as a number from 2 on, one as «laufen» (SM-45, RD-06): one is
  // one, so the sum is exact without ever naming an account.
  const recordings = list.reduce((sum, ingest) => sum + recordingCount(ingest), 0);
  const withRecordings = list.some((ingest) => ingest.recordingsActive === true);
  const transcoded = list.reduce((sum, ingest) => sum + (ingest.transcodes?.transcoded ?? 0), 0);
  const incoming = list.reduce((sum, ingest) => sum + (ingest.params?.bitrateKbps ?? 0), 0);
  const known = ingests.data !== undefined;
  const value = (count: number) => (known ? number.format(count) : '–');

  const columns: DataColumn<LiveIngest>[] = [
    {
      key: 'channel',
      header: t('admin.live.streams.columns.channel'),
      rowHeader: true,
      cell: (ingest) => channelLabel(ingest),
    },
    {
      key: 'source',
      header: t('admin.live.streams.columns.source'),
      cell: (ingest) =>
        ingest.source?.sourceName
          ? t(
              (ingest.source.rank ?? 1) > 1
                ? 'admin.live.streams.fallbackSource'
                : 'admin.live.streams.mainSource',
              { name: ingest.source.sourceName, rank: ingest.source.rank ?? 1 },
            )
          : '–',
    },
    {
      key: 'state',
      header: t('admin.live.streams.columns.state'),
      cell: (ingest) => (
        <span className={styles.nameText}>
          <span className={styles.state}>
            <StatusDot state={INGEST_DOT[ingest.state]} />
            {t(`admin.live.streams.state.${ingest.state}`)}
          </span>
          {ingest.deferred && (
            <span className={styles.detail}>{deferralText(t, ingest.deferred, now, locale)}</span>
          )}
          {/* The state names the cause of `not_permitted` already. */}
          {(ingest.attempt || ingest.error) && ingest.state !== 'not_permitted' && (
            <span className={styles.detail}>
              {[
                ingest.attempt
                  ? t('admin.live.streams.attempt', { n: ingest.attempt.n, of: ingest.attempt.of })
                  : undefined,
                ingest.error ? codeText(t, ingest.error) : undefined,
              ]
                .filter(Boolean)
                .join(t('format.separator'))}
            </span>
          )}
        </span>
      ),
    },
    {
      key: 'reason',
      header: t('admin.live.streams.columns.reason'),
      cell: (ingest) =>
        ingest.reasons
          .map((reason) =>
            reason === 'scheduled' && ingest.scheduleName
              ? t('admin.live.streams.reason.scheduledNamed', { name: ingest.scheduleName })
              : t(`admin.live.streams.reason.${reason}`),
          )
          .join(t('format.listSeparator')) || '–',
    },
    {
      key: 'runtime',
      header: t('admin.live.streams.columns.runtime'),
      cell: (ingest) => durationText(t, ingests.dataUpdatedAt - ingest.since),
    },
    {
      key: 'viewers',
      header: t('admin.live.streams.columns.viewers'),
      align: 'end',
      cell: (ingest) => number.format(ingest.viewers),
    },
    ...(withRecordings
      ? [
          {
            key: 'recordings',
            header: t('admin.live.streams.columns.recordings'),
            align: 'end' as const,
            cell: (ingest: LiveIngest) =>
              ingest.recordings !== undefined
                ? number.format(ingest.recordings)
                : ingest.recordingsActive
                  ? t('admin.live.streams.recordingsRunning')
                  : '–',
          },
        ]
      : []),
    {
      key: 'bitrate',
      header: t('admin.live.streams.columns.bitrate'),
      align: 'end',
      cell: (ingest) => kbpsText(ingest.params?.bitrateKbps, locale) ?? '–',
    },
    {
      key: 'actions',
      header: t('admin.live.streams.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (ingest) => (
        <span className={styles.actions}>
          {/* A deferred channel, or one that waits for a confirmation, has no connection to renew
              or to move. */}
          {received(ingest) && (
            <AriaButton
              variant="ghost"
              size="sm"
              icon="refresh"
              aria-label={t('admin.live.streams.reconnectLabel', { name: channelLabel(ingest) })}
              onPress={() => reconnect.mutate(ingest)}
            >
              {t('admin.live.streams.reconnect')}
            </AriaButton>
          )}
          {received(ingest) && (
            <AriaButton
              variant="ghost"
              size="sm"
              icon="next"
              isPending={
                nextSource.isPending && nextSource.variables?.channelId === ingest.channelId
              }
              aria-label={t('admin.live.streams.nextSourceLabel', { name: channelLabel(ingest) })}
              onPress={() => nextSource.mutate(ingest)}
            >
              {t('admin.live.streams.nextSource')}
            </AriaButton>
          )}
          <AriaButton
            variant="dangerQuiet"
            size="sm"
            aria-label={t('admin.live.streams.stopLabel', { name: channelLabel(ingest) })}
            onPress={() => setStopping(ingest)}
          >
            {t('admin.live.streams.stop')}
          </AriaButton>
        </span>
      ),
    },
  ];

  const failure = reconnect.error ?? nextSource.error ?? stop.error;
  return (
    <AdminPage
      title={t('admin.live.streams.title')}
      help={t('admin.live.streams.intro')}
      liveSeconds={stopping || ingests.isError ? undefined : LIVE_POLL_MS / 1000}
      titleRef={titleRef}
      status={
        <StatusStrip
          label={t('admin.live.streams.strip')}
          tiles={[
            {
              key: 'ingests',
              label: t('admin.live.overview.strip.ingests'),
              value:
                known && config.data
                  ? t('admin.live.overview.strip.ofMax', {
                      count: number.format(receivers.length),
                      max: number.format(config.data.reception.maxIngests),
                    })
                  : value(receivers.length),
            },
            {
              key: 'viewers',
              label: t('admin.live.overview.strip.viewers'),
              value: value(viewers),
            },
            ...(withRecordings || recordings > 0
              ? [
                  {
                    key: 'recordings',
                    label: t('admin.live.streams.columns.recordings'),
                    value: value(recordings),
                  },
                ]
              : []),
            {
              key: 'transcodes',
              label: t('admin.live.streams.transcodes'),
              value: value(transcoded),
            },
            {
              key: 'incoming',
              label: t('admin.live.streams.incoming'),
              value: known ? (kbpsText(incoming, locale) ?? '–') : '–',
              note: t('admin.live.streams.incomingNote'),
            },
          ]}
        />
      }
    >
      <div className={styles.page}>
        <StatusRegion message={message} />
        {failure && <Notice tone="danger" title={liveProblem(t, failure)} />}
        {ingests.isError && (
          <Notice
            tone="danger"
            title={liveProblem(t, ingests.error)}
            actions={
              <AriaButton icon="refresh" onPress={() => void ingests.refetch()}>
                {t('common.retry')}
              </AriaButton>
            }
          />
        )}
        <ToggleToolbar
          label={t('admin.live.streams.filter')}
          options={[
            { value: 'all', label: t('admin.live.streams.all'), count: value(list.length) },
            ...STATES.map((state) => ({
              value: state,
              label: t(`admin.live.streams.state.${state}`),
              count: value(list.filter((ingest) => ingest.state === state).length),
            })),
          ]}
          value={filter}
          onChange={(next) =>
            setFilter(next === 'all' ? 'all' : (STATES.find((state) => state === next) ?? 'all'))
          }
        />
        {ingests.isPending ? (
          <Skeleton shape="block" />
        ) : shown.length === 0 ? (
          <Text tone="secondary">
            {list.length === 0
              ? t('admin.live.streams.empty')
              : t('admin.live.streams.noneOfState')}
          </Text>
        ) : (
          <DataTable
            caption={t('admin.live.streams.caption')}
            columns={columns}
            rows={shown}
            rowKey={(ingest) => String(ingest.channelId)}
            expand={{ render: (ingest) => <IngestDetails ingest={ingest} /> }}
          />
        )}
      </div>
      <ConfirmDialog
        isOpen={stopping !== null}
        onOpenChange={(isOpen) => {
          if (isOpen) return;
          setStopping(null);
          void afterDialogsClosed().then(() => focusTitleIfLost(titleRef));
        }}
        tone="danger"
        title={t('admin.live.streams.stopTitle', { name: stopping ? channelLabel(stopping) : '' })}
        body={[
          t('admin.live.streams.stopBody', { count: stopping?.viewers ?? 0 }),
          ...(stopping?.recordingsActive ? [t('admin.live.streams.stopRecordings')] : []),
        ].join(' ')}
        confirmLabel={t('admin.live.streams.stop')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => {
          if (stopping) stop.mutate(stopping);
        }}
      />
    </AdminPage>
  );
}

/**
 * The fold-out of a receiver: the technique of its stream, the start buffer, and its viewers with
 * account, profile, device and mode, as the streams page shows them (15 section 4).
 */
function IngestDetails({ ingest }: { ingest: LiveIngest }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const transcodes = ingest.transcodes;
  return (
    <div className={styles.stack}>
      <FactList
        facts={[
          [t('admin.live.streams.site'), siteText(t, ingest.source?.site) ?? '–'],
          [t('admin.live.tech.video'), videoText(t, ingest.params, locale) ?? '–'],
          [t('admin.live.tech.audio'), audioText(t, ingest.params) ?? '–'],
          [
            t('admin.live.streams.transcoding'),
            transcodes
              ? [
                  t('admin.live.streams.direct', { count: transcodes.direct ?? 0 }),
                  t('admin.live.streams.transcoded', { count: transcodes.transcoded ?? 0 }),
                  transcodes.hardware,
                ]
                  .filter(Boolean)
                  .join(t('format.separator'))
              : '–',
          ],
          [
            t('admin.live.streams.ring'),
            ingest.ringBytes === undefined ? '–' : formatBytes(ingest.ringBytes, locale),
          ],
        ]}
      />
      {ingest.udp && (
        <UdpFacts udp={ingest.udp} rtp={siteParts(ingest.source?.site)?.[0] === 'rtp'} />
      )}
      <h3 className={styles.sectionTitle}>{t('admin.live.streams.viewersTitle')}</h3>
      {(ingest.viewersDetail ?? []).length === 0 ? (
        <Text tone="secondary">{t('admin.live.streams.noViewers')}</Text>
      ) : (
        <ul className={styles.rows}>
          {(ingest.viewersDetail ?? []).map((viewer, index) => (
            <li
              key={`${viewer.accountEmail}:${viewer.profileName}:${index}`}
              className={styles.row}
            >
              <span className={styles.rowTitle}>
                {t('admin.live.streams.viewer', {
                  profile: viewer.profileName,
                  account: viewer.accountEmail,
                })}
              </span>
              <span className={styles.detail}>
                {[
                  viewer.deviceName ?? t('admin.streams.unknownDevice'),
                  t(`admin.live.streams.mode.${viewer.mode}`),
                  // Behind the live edge, from the viewer's own buffer (stage 4).
                  ...(viewer.shifted ? [t('admin.live.streams.shifted')] : []),
                  // The picture plays without its sound, and why (contract 1.46.0).
                  ...(viewer.audioOmitted
                    ? [t(`admin.live.streams.audioOmitted.${viewer.audioOmitted}`)]
                    : []),
                ].join(t('format.separator'))}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** The receive buffer Slouchcat asks the kernel for (security 4.10, «Annahme 4 MiB»). */
const UDP_BUFFER_ASKED = 4 * 1024 * 1024;

/**
 * The diagnosis of a receive over UDP or RTP (stage H, 12 4.10): datagrams, the loss of an RTP
 * sequence (plain UDP has none to count), the dropped ones by reason and the receive buffer the
 * kernel granted. Numbers only, never an address.
 */
function UdpFacts({ udp, rtp }: { udp: LiveUdpCounters; rtp: boolean }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const number = new Intl.NumberFormat(locale);
  const percent = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 2 });
  // An RTP receive counts gaps; one marked as plain UDP that still counted some is RTP too.
  const sequence = rtp || udp.lost > 0 || udp.late > 0;
  const expected = udp.datagrams + udp.lost;
  const limited = udp.receiveBuffer < UDP_BUFFER_ASKED;
  const headingId = useId();
  return (
    <section className={styles.stack} aria-labelledby={headingId}>
      <h3 id={headingId} className={styles.sectionTitle}>
        {t('admin.live.streams.udp.title')}
      </h3>
      <FactList
        facts={[
          [t('admin.live.streams.udp.datagrams'), number.format(udp.datagrams)],
          [
            t('admin.live.streams.udp.loss'),
            sequence
              ? t('admin.live.streams.udp.lossValue', {
                  lost: number.format(udp.lost),
                  percent: percent.format(expected === 0 ? 0 : udp.lost / expected),
                  late: number.format(udp.late),
                })
              : t('admin.live.streams.udp.lossNone'),
          ],
          [
            t('admin.live.streams.udp.dropped'),
            t('admin.live.streams.udp.droppedValue', {
              flood: number.format(udp.floodDropped),
              foreign: number.format(udp.foreignDropped),
              invalid: number.format(udp.invalidDropped),
            }),
          ],
          [
            t('admin.live.streams.udp.buffer'),
            [
              t('admin.live.streams.udp.bufferValue', {
                granted: formatBytes(udp.receiveBuffer, locale),
                asked: formatBytes(UDP_BUFFER_ASKED, locale),
              }),
              limited ? t('admin.live.streams.udp.bufferLimited') : undefined,
            ]
              .filter(Boolean)
              .join(t('format.separator')),
          ],
        ]}
      />
    </section>
  );
}

/** The recordings of a receiver: its number from 2 on, else 1 while one runs (SM-45). */
const recordingCount = (ingest: LiveIngest) =>
  ingest.recordings ?? (ingest.recordingsActive ? 1 : 0);
