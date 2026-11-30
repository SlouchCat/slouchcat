import { useMutation, useQuery } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import type { TFunction } from 'i18next';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import {
  ButtonLink,
  FactList,
  Notice,
  SelectField,
  Skeleton,
  StatusDot,
  Text,
  TextLink,
} from '@/ui';
import {
  AdminPage,
  AriaButton,
  BandPanel,
  DataTable,
  HeatGrid,
  StatusRegion,
  StatusStrip,
  useStatusMessage,
  type DataColumn,
} from '@/ui/aria';
import { AdminOnly } from './AdminOnly';
import { STATUS_DOT, channelLabel, clockText, codeText, eventText, liveProblem } from './format';
import { targetsHref, waitingChannels } from './netTargets';
import {
  LIVE_POLL_MS,
  liveChannelQuery,
  liveConfigQuery,
  liveDiagnosticsQuery,
  liveEventsQuery,
  liveSourcesQuery,
  testLiveChannelStream,
} from './queries';
import { deferralText } from './receptionFormat';
import { StreamFacts } from './TestResult';
import type {
  AdminLiveChannel,
  LiveDeferredChannel,
  LiveDisturbance,
  LiveEvent,
  LiveSourceDiagnosis,
  LiveStreamTest,
} from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

const route = getRouteApi('/_authed/_active/_chrome/admin/live/diagnostics');

/** The log shows this many entries, then «Mehr laden» as many again. */
const EVENTS_PAGE = 50;

/** Most severe first (15 section 3.13, «Jetzt»); a stall since stage 3. */
const SEVERITY = {
  unreachable: 0,
  frozen: 1,
  no_audio: 2,
  reconnecting: 3,
  // No outage (contract 1.50.0): a section of its own.
  not_permitted: 4,
} as const satisfies Record<LiveDisturbance['kind'], number>;

/** The kinds of the log's filter (`LiveEvent.kind`, the known ones). */
const EVENT_KINDS = [
  'disturbed',
  'recovered',
  'reconnect',
  'ingest_started',
  'ingest_ended',
  'precaution_resting',
  'single_stream',
  'access_check',
  'import_done',
  'import_failed',
  'net_target_confirmed',
  'net_target_revoked',
  // Reception, fallback sources, monitoring and checks (stage 3).
  'deferred',
  'resumed',
  'resume_failed',
  'source_switched',
  'quarantine',
  'frozen',
  'no_audio',
  'no_video',
  'low_bitrate',
  'cc_errors',
  'params_changed',
  'still_picture',
  'check_ok',
  'check_failed',
] as const;

/**
 * LA-13, monitoring and diagnosis (concept 28, 15 section 3.13, stage 1a); since stage 3 the stall,
 * the deferred permanent channels with their cause, the switches to a fallback source and the
 * hint of a source that seems to allow only one connection.
 */
export function LiveDiagnosticsPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.diagnostics.title')}>
      <DiagnosticsContent />
    </AdminOnly>
  );
}

function DiagnosticsContent() {
  const { t, i18n } = useTranslation();
  const clock = useNow();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const search = route.useSearch();
  const diagnostics = useQuery({ ...liveDiagnosticsQuery, refetchInterval: LIVE_POLL_MS });
  const config = useQuery(liveConfigQuery);
  const data = diagnostics.data;
  const now = diagnostics.dataUpdatedAt || clock;

  const columns: DataColumn<LiveDisturbance>[] = [
    {
      key: 'channel',
      header: t('admin.live.diagnostics.columns.channel'),
      rowHeader: true,
      cell: (entry) => entry.name,
    },
    {
      key: 'state',
      header: t('admin.live.diagnostics.columns.state'),
      cell: (entry) => (
        <span className={styles.state}>
          <StatusDot
            state={entry.kind === 'unreachable' || entry.kind === 'frozen' ? 'danger' : 'warning'}
          />
          {t(`admin.live.diagnostics.kind.${entry.kind}`)}
        </span>
      ),
    },
    {
      key: 'message',
      header: t('admin.live.diagnostics.columns.message'),
      cell: (entry) =>
        [
          t('admin.live.diagnostics.since', { time: clockText(entry.since, now, locale) }),
          entry.nextAttempt === undefined
            ? undefined
            : t('admin.live.diagnostics.next', { time: clockText(entry.nextAttempt, now, locale) }),
        ]
          .filter(Boolean)
          .join(t('format.separator')),
    },
    {
      key: 'actions',
      header: t('admin.live.diagnostics.columns.actions'),
      hideHeader: true,
      align: 'end',
      width: '18rem',
      cell: (entry) => (
        <span className={styles.actions}>
          <TextLink href={`${paths.adminLiveDiagnostics}?channel=${entry.channelId}`}>
            {t('admin.live.diagnostics.check')}
          </TextLink>
          <TextLink href={`${paths.adminLiveChannels}?edit=${entry.channelId}`}>
            {t('admin.live.diagnostics.edit')}
          </TextLink>
        </span>
      ),
    },
  ];

  // Channels that wait for a confirmation are no outage: not under «Jetzt gestört».
  const disturbed = (data?.now ?? []).filter((entry) => entry.kind !== 'not_permitted');
  const waiting = (data?.now ?? []).filter((entry) => entry.kind === 'not_permitted');
  // The channels name no source: straight to its targets when only one source waits.
  const sources = useQuery({ ...liveSourcesQuery, enabled: waiting.length > 0 });
  const blockedSources = (sources.data ?? []).filter((source) => waitingChannels(source) > 0);
  const onlyBlocked = blockedSources.length === 1 ? blockedSources[0] : undefined;
  const now7 = data?.days7;
  return (
    <AdminPage
      title={t('admin.live.diagnostics.title')}
      help={t('admin.live.diagnostics.intro')}
      liveSeconds={diagnostics.isError ? undefined : LIVE_POLL_MS / 1000}
      status={
        <StatusStrip
          label={t('admin.live.diagnostics.strip')}
          tiles={[
            {
              key: 'now',
              label: t('admin.live.diagnostics.now'),
              value: data ? number.format(disturbed.length) : '–',
              tone: disturbed.length > 0 ? 'danger' : undefined,
            },
            {
              key: 'days7',
              label: t('admin.live.diagnostics.days7'),
              value: now7
                ? t('admin.live.diagnostics.outagesValue', {
                    count: now7.outages,
                    number: number.format(now7.outages),
                  })
                : '–',
              note: now7
                ? [
                    t('admin.live.diagnostics.reconnectsValue', {
                      count: now7.reconnects,
                      number: number.format(now7.reconnects),
                    }),
                    ...(now7.switches === undefined
                      ? []
                      : [
                          t('admin.live.diagnostics.switchesValue', {
                            count: now7.switches,
                            number: number.format(now7.switches),
                          }),
                        ]),
                  ].join(t('format.separator'))
                : undefined,
            },
            ...(data?.deferred === undefined
              ? []
              : [
                  {
                    key: 'deferred',
                    label: t('admin.live.diagnostics.deferred'),
                    value: number.format(data.deferred.length),
                    tone: data.deferred.length > 0 ? ('warning' as const) : undefined,
                  },
                ]),
            {
              key: 'alert',
              label: t('admin.live.diagnostics.alert'),
              value: config.data
                ? t('admin.live.diagnostics.alertValue', {
                    count: config.data.monitoring.alertAfterMinutes,
                  })
                : '–',
              note: config.data?.monitoring.alertUsedOnly
                ? t('admin.live.diagnostics.alertUsedOnly')
                : undefined,
            },
          ]}
        />
      }
    >
      <div className={styles.page}>
        {diagnostics.isError && (
          <Notice
            tone="danger"
            title={liveProblem(t, diagnostics.error)}
            actions={
              <AriaButton icon="refresh" onPress={() => void diagnostics.refetch()}>
                {t('common.retry')}
              </AriaButton>
            }
          />
        )}
        {search.channel !== undefined && <ChannelDiagnosis channelId={search.channel} />}
        {diagnostics.isPending && <Skeleton shape="block" />}
        {data && (
          <section className={styles.stack} aria-labelledby="live-now">
            <h2 id="live-now" className={styles.sectionTitle}>
              {t('admin.live.diagnostics.now')}
            </h2>
            {disturbed.length === 0 ? (
              <Text tone="secondary">{t('admin.live.diagnostics.nothingNow')}</Text>
            ) : (
              <DataTable
                caption={t('admin.live.diagnostics.now')}
                columns={columns}
                rows={[...disturbed].sort(
                  (a, b) => SEVERITY[a.kind] - SEVERITY[b.kind] || a.since - b.since,
                )}
                rowKey={(entry) => String(entry.channelId)}
              />
            )}
            {(data.deferred?.length ?? 0) > 0 && (
              <DeferredNow channels={data.deferred ?? []} now={now} />
            )}
            <SourcesNow sources={data.sources} now={now} />
          </section>
        )}
        {waiting.length > 0 && (
          // Waits for the administrator and is no outage: a section of its own with the way there.
          <section className={styles.stack} aria-labelledby="live-not-permitted">
            <h2 id="live-not-permitted" className={styles.sectionTitle}>
              {t('admin.live.notPermitted.label')}
            </h2>
            <DataTable
              caption={t('admin.live.notPermitted.label')}
              columns={columns}
              rows={[...waiting].sort((a, b) => a.since - b.since)}
              rowKey={(entry) => String(entry.channelId)}
            />
            <span className={styles.actions}>
              {onlyBlocked ? (
                <ButtonLink href={targetsHref(onlyBlocked.id)} variant="secondary" icon="home">
                  {t('admin.live.netTargets.free')}
                </ButtonLink>
              ) : (
                <ButtonLink href={paths.adminLiveSources} variant="secondary" icon="settings">
                  {t('live.errors.manageSources')}
                </ButtonLink>
              )}
            </span>
          </section>
        )}
        {data && (
          <BandPanel
            collapsible
            icon="chart"
            title={t('admin.live.diagnostics.days7')}
            meta={[
              t('admin.live.diagnostics.days7Summary', {
                outages: number.format(data.days7.outages),
                reconnects: number.format(data.days7.reconnects),
              }),
              ...(data.days7.switches === undefined
                ? []
                : [
                    t('admin.live.diagnostics.switchesValue', {
                      count: data.days7.switches,
                      number: number.format(data.days7.switches),
                    }),
                  ]),
            ].join(t('format.separator'))}
          >
            <div className={styles.stack}>
              <div className={styles.heat}>
                <HeatGrid
                  title={t('admin.live.diagnostics.heat')}
                  values={mondayFirst(data.days7.heat, now)}
                  formatValue={(value) =>
                    t('admin.live.diagnostics.outagesValue', {
                      count: value,
                      number: number.format(value),
                    })
                  }
                />
              </div>
              {data.perChannel.length > 0 && (
                <DataTable
                  caption={t('admin.live.diagnostics.perChannel')}
                  columns={[
                    {
                      key: 'channel',
                      header: t('admin.live.diagnostics.columns.channel'),
                      rowHeader: true,
                      cell: (entry) => entry.name,
                    },
                    {
                      key: 'outages',
                      header: t('admin.live.diagnostics.outages'),
                      align: 'end',
                      cell: (entry) => number.format(entry.outages7d),
                    },
                    {
                      key: 'reconnects',
                      header: t('admin.live.diagnostics.reconnects'),
                      align: 'end',
                      cell: (entry) => number.format(entry.reconnects7d),
                    },
                    {
                      key: 'error',
                      header: t('admin.live.diagnostics.lastError'),
                      cell: (entry) => (entry.lastError ? codeText(t, entry.lastError) : '–'),
                    },
                  ]}
                  rows={data.perChannel}
                  rowKey={(entry) => String(entry.channelId)}
                />
              )}
            </div>
          </BandPanel>
        )}
        <EventLog channelId={search.channel} />
        <BandPanel
          collapsible
          icon="info"
          title={t('admin.live.diagnostics.rules.title')}
          meta={
            config.data
              ? t('admin.live.diagnostics.rules.summary', {
                  count: config.data.monitoring.alertAfterMinutes,
                })
              : undefined
          }
        >
          <div className={styles.stack}>
            <FactList
              facts={(['reconnect', 'stall', 'start', 'notify', 'checks'] as const).map(
                (rule) =>
                  [
                    t(`admin.live.diagnostics.rules.${rule}.label`),
                    t(`admin.live.diagnostics.rules.${rule}.value`, {
                      count: config.data?.monitoring.alertAfterMinutes ?? 10,
                    }),
                  ] as const,
              )}
            />
            <Text tone="secondary">{t('admin.live.diagnostics.rules.noRoundRobin')}</Text>
          </div>
        </BandPanel>
      </div>
    </AdminPage>
  );
}

/**
 * The 7 × 24 outages in the order of HeatGrid, Monday first; the server sends the last seven days
 * oldest first, so each row goes to its weekday.
 */
export function mondayFirst(heat: readonly (readonly number[])[], now: number): number[] {
  const grid = new Array<number>(7 * 24).fill(0);
  const today = new Date(now);
  heat.forEach((row, index) => {
    const day = new Date(today);
    day.setDate(today.getDate() - (heat.length - 1 - index));
    const weekday = (day.getDay() + 6) % 7;
    row.forEach((value, hour) => {
      grid[weekday * 24 + hour] = value;
    });
  });
  return grid;
}

/**
 * The sources with a runtime state: «Zugang prüfen», and what the server learnt from a rejection
 * or a displacement (pattern A and B, 04 5.3; «Quelle lehnt eine weitere Verbindung ab»).
 */
function SourcesNow({ sources, now }: { sources: readonly LiveSourceDiagnosis[]; now: number }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const shown = sources.filter(
    (source) =>
      source.accessState === 'check' ||
      source.runtime?.precautionResting !== undefined ||
      source.runtime?.singleStream !== undefined ||
      source.hint !== undefined,
  );
  if (shown.length === 0) return null;
  return (
    <>
      <h3 className={styles.sectionTitle}>{t('admin.live.diagnostics.sources')}</h3>
      <ul className={styles.rows}>
        {shown.map((source) => (
          <li key={source.sourceId} className={styles.row}>
            <span className={styles.rowTitle}>{source.name}</span>
            <span className={styles.detail}>{sourceLine(t, source, now, locale)}</span>
            {source.hint === 'single_connection' && (
              <span className={styles.detail}>
                {t('admin.live.precaution.hint', { name: source.name })}{' '}
                <TextLink href={`${paths.adminLiveSource(source.sourceId)}#vorladen`}>
                  {t('admin.live.sources.edit')}
                </TextLink>
              </span>
            )}
          </li>
        ))}
      </ul>
      <Text tone="secondary" variant="caption">
        {t('admin.live.diagnostics.restingRule')}
      </Text>
    </>
  );
}

function sourceLine(
  t: TFunction,
  source: LiveSourceDiagnosis,
  now: number,
  locale: string,
): string {
  const parts: string[] = [];
  if (source.accessState === 'check')
    parts.push(
      source.accessRetryAt === undefined
        ? t('admin.live.diagnostics.accessCheck')
        : t('admin.live.diagnostics.accessCheckUntil', {
            time: clockText(source.accessRetryAt, now, locale),
          }),
    );
  const resting = source.runtime?.precautionResting;
  if (resting)
    parts.push(
      t(
        resting.pattern === 'displacement'
          ? 'admin.live.diagnostics.patternB'
          : 'admin.live.diagnostics.patternA',
        { time: resting.until === undefined ? '–' : clockText(resting.until, now, locale) },
      ),
    );
  if (source.runtime?.singleStream) parts.push(t('admin.live.sources.singleStream'));
  return parts.join(t('format.separator'));
}

/**
 * The permanent and scheduled channels «zurückgestellt» right now (stage 3, E-28-30 (a)): the
 * cause, since when, the attempts and the next one, and the way to the channel.
 */
function DeferredNow({ channels, now }: { channels: readonly LiveDeferredChannel[]; now: number }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  return (
    <>
      <h3 className={styles.sectionTitle}>{t('admin.live.diagnostics.deferred')}</h3>
      <ul className={styles.rows}>
        {channels.map((channel) => (
          <li key={channel.channelId} className={styles.row}>
            <span className={styles.rowHead}>
              <StatusDot state="warning" />
              <span className={styles.rowTitle}>
                {channelLabel({ channelId: channel.channelId, channelName: channel.name })}
              </span>
            </span>
            <span className={styles.detail}>{deferralText(t, channel, now, locale)}</span>
            <span className={styles.actions}>
              <TextLink href={`${paths.adminLiveChannels}?edit=${channel.channelId}`}>
                {t('admin.live.diagnostics.edit')}
              </TextLink>
            </span>
          </li>
        ))}
      </ul>
      <Text tone="secondary" variant="caption">
        {t('admin.live.deferral.comesBack')}
      </Text>
    </>
  );
}

/** The log, newest first, filtered by kind and by the channel of `?channel=`. */
function EventLog({ channelId }: { channelId?: number }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const [kind, setKind] = useState('');
  const [limit, setLimit] = useState(EVENTS_PAGE);
  const events = useQuery({
    ...liveEventsQuery({
      ...(channelId !== undefined ? { channelId } : {}),
      ...(kind !== '' ? { kind: [kind] } : {}),
      limit,
    }),
    refetchInterval: LIVE_POLL_MS,
  });
  const columns: DataColumn<LiveEvent>[] = [
    {
      key: 'at',
      header: t('admin.live.diagnostics.log.at'),
      width: '9rem',
      cell: (event) => (
        <time dateTime={new Date(event.at).toISOString()}>
          {new Intl.DateTimeFormat(locale, {
            day: 'numeric',
            month: 'numeric',
            hour: '2-digit',
            minute: '2-digit',
            second: '2-digit',
          }).format(event.at)}
        </time>
      ),
    },
    {
      key: 'text',
      header: t('admin.live.diagnostics.log.event'),
      rowHeader: true,
      cell: (event) => eventText(t, event, locale),
    },
  ];
  const page = events.data;
  return (
    <section className={styles.stack} aria-labelledby="live-log">
      <div className={styles.spread}>
        <h2 id="live-log" className={styles.sectionTitle}>
          {t('admin.live.diagnostics.log.title')}
        </h2>
        <SelectField
          label={t('admin.live.diagnostics.log.kind')}
          value={kind}
          options={[
            { value: '', label: t('admin.live.diagnostics.log.allKinds') },
            ...EVENT_KINDS.map((value) => ({
              value,
              label: t(`admin.live.events.kind.${value}`),
            })),
          ]}
          onChange={(value) => {
            setKind(value);
            setLimit(EVENTS_PAGE);
          }}
        />
      </div>
      {events.isError && <Notice tone="danger" title={liveProblem(t, events.error)} />}
      {events.isPending ? (
        <Skeleton shape="block" />
      ) : !page || page.items.length === 0 ? (
        <Text tone="secondary">{t('admin.live.diagnostics.log.empty')}</Text>
      ) : (
        <>
          <DataTable
            caption={t('admin.live.diagnostics.log.title')}
            columns={columns}
            rows={page.items}
            rowKey={(event) => String(event.id)}
          />
          {page.total > page.items.length && limit < 500 && (
            <span>
              <AriaButton onPress={() => setLimit((was) => Math.min(500, was + EVENTS_PAGE))}>
                {t('admin.live.diagnostics.log.more')}
              </AriaButton>
            </span>
          )}
        </>
      )}
    </section>
  );
}

/**
 * The diagnosis of one channel (`?channel=`): its state, «Jetzt prüfen» (each stream in turn,
 * at most up to the start deadlines) and «Technische Angaben kopieren», a text built from the
 * results, which carry no address (T-28).
 */
function ChannelDiagnosis({ channelId }: { channelId: number }) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const channel = useQuery(liveChannelQuery(channelId));
  const [message, setMessage] = useStatusMessage();
  const check = useMutation({
    mutationFn: async (target: AdminLiveChannel) => {
      const results: { name: string; test: LiveStreamTest }[] = [];
      const ranked = [...target.streams].sort((a, b) => a.rank - b.rank);
      for (const stream of ranked)
        results.push({ name: stream.sourceName, test: await testLiveChannelStream(stream.id) });
      return results;
    },
  });
  const copy = async (
    target: AdminLiveChannel,
    results: { name: string; test: LiveStreamTest }[],
  ) => {
    const lines = [
      `${target.name} · ${t(`admin.live.channels.status.${target.status}`)}`,
      ...results.map(({ name, test }) =>
        [
          name,
          test.reachable ? t('admin.live.test.yes') : codeText(t, test.code),
          test.responseMs === undefined ? undefined : `${test.responseMs} ms`,
          test.params?.video?.codec,
          test.params?.video?.width && test.params.video.height
            ? `${test.params.video.width}x${test.params.video.height}`
            : undefined,
          test.params?.bitrateKbps === undefined ? undefined : `${test.params.bitrateKbps} kbit/s`,
        ]
          .filter(Boolean)
          .join(' · '),
      ),
    ];
    try {
      await navigator.clipboard.writeText(lines.join('\n'));
      setMessage(t('admin.live.diagnostics.copied'));
    } catch {
      setMessage(t('admin.live.diagnostics.copyFailed'));
    }
  };
  const data = channel.data;
  return (
    <BandPanel
      title={
        data ? t('admin.live.diagnostics.channelTitle', { name: data.name }) : t('common.loading')
      }
      icon="tv"
    >
      <div className={styles.stack}>
        <StatusRegion message={message} />
        {channel.isError && <Notice tone="danger" title={liveProblem(t, channel.error)} />}
        {data && (
          <>
            <span className={styles.state}>
              <StatusDot state={STATUS_DOT[data.status]} />
              {t(`admin.live.channels.status.${data.status}`)}
              {data.disturbedSince !== undefined &&
                ` ${t('admin.live.diagnostics.since', { time: clockText(data.disturbedSince, now, locale) })}`}
            </span>
            <span className={styles.actions}>
              <AriaButton
                variant="primary"
                icon="activity"
                isPending={check.isPending}
                onPress={() => check.mutate(data)}
              >
                {t('admin.live.diagnostics.checkNow')}
              </AriaButton>
              {check.data && (
                <AriaButton icon="copy" onPress={() => void copy(data, check.data)}>
                  {t('admin.live.diagnostics.copy')}
                </AriaButton>
              )}
              <TextLink href={`${paths.adminLiveChannels}?edit=${data.id}`}>
                {t('admin.live.diagnostics.edit')}
              </TextLink>
            </span>
            <Text tone="secondary" variant="caption">
              {t('admin.live.diagnostics.checkHelp')}
            </Text>
            {check.error && <Notice tone="danger" title={liveProblem(t, check.error)} />}
            {check.data?.map(({ name, test }, index) => (
              <div key={`${name}:${index}`} className={styles.stack}>
                <h3 className={styles.sectionTitle}>
                  {t('admin.live.editor.rank', { rank: index + 1, name })}
                </h3>
                <StreamFacts test={test} />
              </div>
            ))}
          </>
        )}
      </div>
    </BandPanel>
  );
}
