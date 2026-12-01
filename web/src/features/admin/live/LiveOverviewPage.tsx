import { useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useMemo, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { ButtonLink, FactList, Icon, Notice, Skeleton, StatusDot, Text, TextLink } from '@/ui';
import { AdminPage, AriaButton, DashCard, StatusStrip, StorageMeter } from '@/ui/aria';
import { HintList } from '../server/parts';
import { AdminOnly } from './AdminOnly';
import { liveHints } from './attention';
import { dayText } from './epgFormat';
import { channelLabel, clockText, hasReceiver, kbpsText, liveProblem } from './format';
import { ContainmentNotice, containmentTile } from './containment';
import { NetworkHints } from './NetTargetList';
import { LIVE_POLL_MS, liveConfigQuery, liveIngestsQuery, liveOverviewQuery } from './queries';
import { Responsibility } from './Responsibility';
import { healthTone } from './storageFormat';
import type { LiveIngest, LiveOverview, LiveStorageHealth, StripTile } from './types';
import styles from './Live.module.css';

/** The receivers on the overview: the five with the most viewers (15 section 3.1, item 5). */
const SHOWN_INGESTS = 5;

/** LA-01, the live TV overview (concept 28, 15 section 3.1, stage 1a). */
export function LiveOverviewPage() {
  const { t } = useTranslation();
  return (
    <AdminOnly title={t('admin.live.overview.title')}>
      <OverviewContent />
    </AdminOnly>
  );
}

function OverviewContent() {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const titleRef = useRef<HTMLHeadingElement>(null);
  const overview = useQuery({ ...liveOverviewQuery, refetchInterval: LIVE_POLL_MS });
  const ingests = useQuery({ ...liveIngestsQuery, refetchInterval: LIVE_POLL_MS });
  const config = useQuery(liveConfigQuery);
  const data = overview.data;

  const value = (count: number | undefined) => (count === undefined ? '–' : number.format(count));
  const counts = data?.counts;
  const notPermitted = counts?.channelsNotPermitted ?? 0;
  const status = (
    <StatusStrip
      label={t('admin.live.overview.strip.label')}
      tiles={[
        stateTile(t, data, number),
        {
          key: 'channels',
          label: t('admin.live.overview.strip.channels'),
          value: counts
            ? t('admin.live.overview.strip.channelsValue', {
                active: number.format(counts.activeChannels),
              })
            : '–',
          note: counts
            ? [
                t('admin.live.overview.strip.channelsNote', {
                  total: number.format(counts.channels),
                  disturbed: number.format(counts.disturbed),
                }),
                ...(notPermitted > 0
                  ? [
                      t('admin.live.notPermitted.badge', {
                        count: notPermitted,
                        number: number.format(notPermitted),
                      }),
                    ]
                  : []),
              ].join(t('format.separator'))
            : undefined,
          href: paths.adminLiveChannels,
        },
        {
          key: 'ingests',
          label: t('admin.live.overview.strip.ingests'),
          value:
            counts && config.data
              ? t('admin.live.overview.strip.ofMax', {
                  count: number.format(counts.ingests),
                  max: number.format(config.data.reception.maxIngests),
                })
              : value(counts?.ingests),
          note:
            (data?.deferredPermanent?.count ?? 0) > 0
              ? [
                  t('admin.live.overview.strip.ingestsNote'),
                  t('admin.live.overview.strip.ingestsDeferred', {
                    count: data?.deferredPermanent?.count ?? 0,
                    number: number.format(data?.deferredPermanent?.count ?? 0),
                  }),
                ].join(t('format.separator'))
              : t('admin.live.overview.strip.ingestsNote'),
          tone: (data?.deferredPermanent?.count ?? 0) > 0 ? ('warning' as const) : undefined,
          href: paths.adminLiveStreams,
        },
        {
          key: 'viewers',
          label: t('admin.live.overview.strip.viewers'),
          value: value(counts?.viewers),
          note:
            counts?.transcodes === undefined
              ? undefined
              : t('admin.live.overview.strip.transcodes', {
                  count: counts.transcodes,
                  number: number.format(counts.transcodes),
                }),
          href: paths.adminLiveStreams,
        },
        containmentTile(t, data?.containment),
        ...(data?.timeshiftStorage ? [timeshiftTile(t, data, data.timeshiftStorage, number)] : []),
        ...(data?.recordings ? [recordingsTile(t, data, number)] : []),
        ...(counts?.localTargets !== undefined ? [targetsTile(t, data, number)] : []),
      ]}
    />
  );

  return (
    <AdminPage
      title={t('admin.live.overview.title')}
      help={t('admin.live.overview.intro')}
      liveSeconds={overview.isError ? undefined : LIVE_POLL_MS / 1000}
      titleRef={titleRef}
      status={data?.setup.hasSource === false ? undefined : status}
      actions={
        <>
          <ButtonLink href={paths.adminLiveChannels} variant="secondary">
            {t('admin.live.overview.manageChannels')}
          </ButtonLink>
          <ButtonLink href={paths.adminLiveSourceNew} variant="primary" icon="plus">
            {t('admin.live.sources.add')}
          </ButtonLink>
        </>
      }
    >
      <div className={styles.page} aria-busy={overview.isPending}>
        {overview.isError && (
          <Notice
            tone="danger"
            title={liveProblem(t, overview.error)}
            actions={
              <AriaButton icon="refresh" onPress={() => void overview.refetch()}>
                {t('common.retry')}
              </AriaButton>
            }
          />
        )}
        {overview.isPending && <Skeleton shape="block" />}
        {data && <ContainmentNotice containment={data.containment} />}
        {data && <NetworkHints network={data.network} />}
        {data && !data.setup.hasSource && <SetupBand setup={data.setup} />}
        {data && data.setup.hasSource && (
          <div className={styles.panels}>
            <AttentionCard overview={data} now={overview.dataUpdatedAt} />
            <IngestsCard ingests={ingests.data?.filter(hasReceiver)} failed={ingests.isError} />
            <EpgCard overview={data} now={overview.dataUpdatedAt} />
            {data.recordings && (
              <RecordingsCard
                overview={data}
                maxConcurrent={config.data?.recordings?.maxConcurrent}
              />
            )}
            <ResourcesCard
              overview={data}
              budgetMb={config.data?.reception.effectiveRingBudgetMb}
              timeshiftCap={config.data?.timeshift?.effectiveCapBytes}
            />
          </div>
        )}
        <Responsibility texts={['v1']} />
      </div>
    </AdminPage>
  );
}

/** «Zustand»: computed, no main switch of its own (F-13). */
function stateTile(
  t: TFunction,
  data: LiveOverview | undefined,
  number: Intl.NumberFormat,
): StripTile {
  const base = { key: 'state', label: t('admin.live.overview.strip.state') };
  if (!data) return { ...base, value: '–' };
  if (!data.setup.hasSource)
    return { ...base, value: t('admin.live.overview.state.noSource'), tone: 'warning' as const };
  // Channels nobody can watch because their targets are not confirmed are no outage, but live TV
  // is not «Bereit» either (contract 1.50.0).
  const { disturbed, channelsNotPermitted: notPermitted = 0 } = data.counts;
  if (disturbed > 0 || notPermitted > 0)
    return {
      ...base,
      value: t('admin.live.overview.state.limited'),
      note: [
        ...(disturbed > 0
          ? [
              t('admin.live.overview.state.limitedNote', {
                count: disturbed,
                number: number.format(disturbed),
              }),
            ]
          : []),
        ...(notPermitted > 0
          ? // Without its number: «Sender» names it.
            [t('admin.live.overview.state.notPermittedNote')]
          : []),
      ].join(t('format.separator')),
      tone: 'warning' as const,
      href: disturbed > 0 ? paths.adminLiveDiagnostics : paths.adminLiveSources,
    };
  // The missing containment limits live TV (E-28-04 (b)): the state says so, not «Bereit».
  if (data.containment.state !== 'available')
    return {
      ...base,
      value: t('admin.live.overview.state.limited'),
      note: t('admin.live.containment.unavailable'),
      tone: 'warning' as const,
    };
  return { ...base, value: t('admin.live.overview.state.ready'), tone: 'success' as const };
}

/**
 * «Timeshift: Bereit · 3 Puffer laufen» (stage 4): the health of its location and the number of
 * buffers, a sum only (W-6); the bytes stand in «Ressourcen».
 */
function timeshiftTile(
  t: TFunction,
  data: LiveOverview,
  health: LiveStorageHealth,
  number: Intl.NumberFormat,
): StripTile {
  const buffers = data.resources?.timeshiftBuffers;
  return {
    key: 'timeshift',
    label: t('admin.live.overview.strip.timeshift'),
    value: t(`admin.live.storage.health.${health}`),
    note:
      buffers === undefined
        ? undefined
        : t('admin.live.overview.strip.timeshiftNote', {
            count: buffers,
            number: number.format(buffers),
          }),
    tone: healthTone(health),
    href: `${paths.adminLiveStorage}?tab=storage`,
  };
}

/**
 * «Aufnahmen: 2 laufen · 23 geplant» (stage 5): numbers only, never a title, an account or a
 * channel (DR-17); its tone follows the location «Aufnahmen», «nicht eingerichtet» before one is
 * chosen (Z-3).
 */
function recordingsTile(t: TFunction, data: LiveOverview, number: Intl.NumberFormat): StripTile {
  const recordings = data.recordings ?? { running: 0, scheduled: 0 };
  const health = data.recordingStorage;
  return {
    key: 'recordings',
    label: t('admin.live.overview.strip.recordings'),
    value: t('admin.live.overview.strip.recordingsValue', {
      count: recordings.running,
      number: number.format(recordings.running),
    }),
    note: [
      t('admin.live.overview.strip.recordingsScheduled', {
        number: number.format(recordings.scheduled),
      }),
      health
        ? t(`admin.live.storage.health.${health}`)
        : t('admin.live.overview.strip.recordingsNoLocation'),
    ].join(t('format.separator')),
    tone: health ? healthTone(health) : 'warning',
    href: paths.adminLiveStorage,
  };
}

/**
 * «Feste Ziele im Heimnetz: 2 bei 1 Quelle» with the network mode (LA-01, stage H); the hints of
 * the mode stand above the cards.
 */
function targetsTile(
  t: TFunction,
  data: LiveOverview | undefined,
  number: Intl.NumberFormat,
): StripTile {
  const targets = data?.counts.localTargets ?? 0;
  const sources = data?.counts.localTargetSources ?? 0;
  const mode = t(`admin.live.netTargets.mode.${data?.network?.mode ?? 'bridge'}`);
  return {
    key: 'targets',
    label: t('admin.live.overview.strip.targets'),
    value: number.format(targets),
    note:
      targets === 0
        ? mode
        : [
            t('admin.live.overview.strip.targetsNote', {
              count: sources,
              number: number.format(sources),
            }),
            mode,
          ].join(t('format.separator')),
    href: paths.adminLiveSources,
  };
}

/**
 * «Live-TV einrichten», only while no source exists (15 section 3.1, item 2): each step a link,
 * the done ones ticked; «Programmdaten hinzufügen» since stage 2.
 */
function SetupBand({ setup }: { setup: LiveOverview['setup'] }) {
  const { t } = useTranslation();
  const steps = [
    { key: 'source', href: paths.adminLiveSourceNew, done: setup.hasSource },
    { key: 'channels', href: paths.adminLiveChannels, done: setup.hasChannels },
    { key: 'epg', href: paths.adminLiveEpg, done: setup.hasEpg === true },
    { key: 'accounts', href: paths.adminAccounts, done: setup.accountsEnabled > 0 },
  ] as const;
  return (
    <section className={styles.setup} aria-labelledby="live-setup">
      <h2 id="live-setup" className={styles.sectionTitle}>
        {t('admin.live.setup.title')}
      </h2>
      <Text tone="secondary">{t('admin.live.setup.body')}</Text>
      <ol className={styles.steps}>
        {steps.map((step, index) => (
          <li key={step.key} className={styles.step}>
            <span className={styles.stepMark} aria-hidden="true">
              {step.done ? <Icon name="check" size="sm" /> : index + 1}
            </span>
            <TextLink href={step.href}>{t(`admin.live.setup.steps.${step.key}`)}</TextLink>
            {step.done && <Text tone="secondary">{t('admin.live.setup.done')}</Text>}
          </li>
        ))}
      </ol>
    </section>
  );
}

function AttentionCard({ overview, now }: { overview: LiveOverview; now: number }) {
  const { t, i18n } = useTranslation();
  const hints = [
    ...liveHints(t, overview.attention, now, intlLocale(i18n.language)),
    // Fewer than half of a source's channels: no entry of the server, but not «Alles in Ordnung»
    // beside «Eingeschränkt» either.
    ...((overview.counts.channelsNotPermitted ?? 0) > 0 &&
    !overview.attention.some((entry) => entry.kind === 'source_not_permitted')
      ? [
          {
            key: 'not_permitted',
            place: 'overview' as const,
            tone: 'warning' as const,
            title: t('admin.live.notPermitted.stillBlocked', {
              count: overview.counts.channelsNotPermitted ?? 0,
              number: new Intl.NumberFormat(intlLocale(i18n.language)).format(
                overview.counts.channelsNotPermitted ?? 0,
              ),
            }),
            action: (
              <TextLink href={paths.adminLiveSources}>{t('live.errors.manageSources')}</TextLink>
            ),
          },
        ]
      : []),
    // Permanent and scheduled channels take more than half of the receivers (stage 3, 04 8.2).
    ...(overview.deferredPermanent?.overHalf
      ? [
          {
            key: 'over_half',
            place: 'overview' as const,
            tone: 'warning' as const,
            title: t('admin.live.reception.overHalfTitle'),
            body: t('admin.live.reception.overHalfBody'),
            action: (
              <TextLink href={`${paths.adminLiveReception}?tab=exceptions`}>
                {t('admin.live.attention.link.reception')}
              </TextLink>
            ),
          },
        ]
      : []),
  ];
  return (
    <DashCard
      icon="warning"
      title={t('admin.live.attention.title')}
      count={new Intl.NumberFormat(intlLocale(i18n.language)).format(hints.length)}
      countLabel={t('admin.live.attention.count', { count: hints.length })}
      countLive
    >
      {hints.length === 0 ? (
        <Text tone="secondary" variant="caption">
          {t('admin.live.attention.none')}
        </Text>
      ) : (
        <HintList hints={hints} label={t('admin.live.attention.title')} />
      )}
    </DashCard>
  );
}

/**
 * «Aufnahmen» (LA-01 item 6, stage 5): how many run and are scheduled in 24 hours, the most at a
 * time and the location; no title, no account, no channel (15 section 4).
 */
function RecordingsCard({
  overview,
  maxConcurrent,
}: {
  overview: LiveOverview;
  maxConcurrent: number | undefined;
}) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const recordings = overview.recordings ?? { running: 0, scheduled: 0 };
  const health = overview.recordingStorage;
  return (
    <DashCard
      icon="disk"
      title={t('admin.live.overview.recordings.title')}
      footer={
        <TextLink href={paths.adminLiveStorage}>
          {t('admin.live.overview.recordings.open')}
        </TextLink>
      }
    >
      <FactList
        facts={[
          [t('admin.live.overview.recordings.running'), number.format(recordings.running)],
          [t('admin.live.overview.recordings.scheduled'), number.format(recordings.scheduled)],
          [
            t('admin.live.overview.recordings.concurrent'),
            maxConcurrent === undefined
              ? '–'
              : maxConcurrent > 0
                ? number.format(maxConcurrent)
                : t('admin.live.storage.dvr.noLimit'),
          ],
          [
            t('admin.live.overview.recordings.location'),
            health
              ? t(`admin.live.storage.health.${health}`)
              : t('admin.live.overview.strip.recordingsNoLocation'),
          ],
        ]}
      />
    </DashCard>
  );
}

/**
 * «Programmdaten» (LA-01 item 8, stage 2): «Stand heute 04:10 · reicht bis Sa 5.12. · 2 Quellen ·
 * 1 Warnung», the way to LA-10; without an EPG source the sentence that TV runs without them.
 */
function EpgCard({ overview, now }: { overview: LiveOverview; now: number }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const number = new Intl.NumberFormat(locale);
  const epg = overview.epg;
  const sources = epg?.sources ?? overview.counts.epgSources ?? 0;
  const without = overview.counts.channelsWithoutEpg ?? 0;
  return (
    <DashCard
      icon="book"
      title={t('admin.live.overview.epg.title')}
      footer={
        <TextLink href={paths.adminLiveEpg}>
          {sources === 0 ? t('admin.live.epg.sources.add') : t('admin.live.overview.epg.open')}
        </TextLink>
      }
    >
      {sources === 0 ? (
        <Text tone="secondary" variant="caption">
          {t('admin.live.overview.epg.none')}
        </Text>
      ) : (
        <FactList
          facts={[
            [
              t('admin.live.overview.epg.asOf'),
              epg?.asOf === undefined ? '–' : clockText(epg.asOf, now, locale),
            ],
            [
              t('admin.live.overview.epg.until'),
              epg?.until === undefined ? '–' : dayText(epg.until, locale),
            ],
            [t('admin.live.overview.epg.sources'), number.format(sources)],
            [t('admin.live.overview.epg.warnings'), number.format(epg?.warnings ?? 0)],
            [t('admin.live.overview.epg.without'), number.format(without)],
          ]}
        />
      )}
    </DashCard>
  );
}

/** «Aktive Eingänge»: the five with the most viewers; no accounts at recordings (DR-17). */
function IngestsCard({ ingests, failed }: { ingests: LiveIngest[] | undefined; failed: boolean }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const shown = [...(ingests ?? [])]
    .sort((a, b) => b.viewers - a.viewers || a.channelId - b.channelId)
    .slice(0, SHOWN_INGESTS);
  return (
    <DashCard
      icon="activity"
      title={t('admin.live.overview.ingests.title')}
      count={ingests ? new Intl.NumberFormat(locale).format(ingests.length) : undefined}
      footer={
        <TextLink href={paths.adminLiveStreams}>{t('admin.live.overview.ingests.all')}</TextLink>
      }
    >
      {failed ? (
        <Text tone="secondary" variant="caption">
          {t('admin.live.overview.ingests.failed')}
        </Text>
      ) : !ingests ? (
        <Skeleton shape="block" />
      ) : shown.length === 0 ? (
        <Text tone="secondary" variant="caption">
          {t('admin.live.streams.empty')}
        </Text>
      ) : (
        <ul className={styles.rows} aria-label={t('admin.live.overview.ingests.title')}>
          {shown.map((ingest) => (
            <li key={ingest.channelId} className={styles.row}>
              <span className={styles.rowHead}>
                <StatusDot state={ingest.state === 'running' ? 'success' : 'warning'} />
                <span className={styles.rowTitle}>{channelLabel(ingest)}</span>
              </span>
              <span className={styles.detail}>
                {[
                  t(`admin.live.streams.state.${ingest.state}`),
                  t('admin.live.streams.viewers', { count: ingest.viewers }),
                  kbpsText(ingest.params?.bitrateKbps, locale),
                ]
                  .filter(Boolean)
                  .join(t('format.separator'))}
              </span>
            </li>
          ))}
        </ul>
      )}
    </DashCard>
  );
}

/**
 * «Ressourcen»: CPU, GPU, RAM and the start buffers in memory; a value the server cannot read
 * shows «–» with «Nicht verfügbar auf diesem System» (E-28-19 (A), F-22). Since stage 4 the bytes
 * of all Timeshift buffers below their cap; since stage 5 the recordings on the location «Aufnahmen»
 * below its limit (15 section 3.1 point 7). The bars stand under a heading of their own, apart from
 * the facts above them (review M5).
 */
function ResourcesCard({
  overview,
  budgetMb,
  timeshiftCap,
}: {
  overview: LiveOverview;
  budgetMb?: number;
  timeshiftCap?: number;
}) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const percent = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 0 });
  const resources = overview.resources ?? {};
  const missing = t('admin.live.overview.resources.missing');
  const or = (text: string | undefined) => text ?? missing;
  const timeshift =
    resources.timeshiftBytes === undefined || timeshiftCap === undefined
      ? undefined
      : t('admin.live.storage.location.usageOf', {
          used: formatBytes(resources.timeshiftBytes, locale),
          max: formatBytes(timeshiftCap, locale),
        });
  const recordingLimit = resources.recordingStorageLimitBytes;
  const recordings =
    resources.recordingStorageBytes === undefined
      ? undefined
      : recordingLimit === undefined
        ? formatBytes(resources.recordingStorageBytes, locale)
        : t('admin.live.storage.location.usageOf', {
            used: formatBytes(resources.recordingStorageBytes, locale),
            max: formatBytes(recordingLimit, locale),
          });
  return (
    <DashCard icon="server" title={t('admin.live.overview.resources.title')}>
      <FactList
        facts={[
          [
            t('admin.live.overview.resources.cpu'),
            or(resources.cpuPct === undefined ? undefined : percent.format(resources.cpuPct / 100)),
          ],
          [
            t('admin.live.overview.resources.gpu'),
            or(resources.gpuPct === undefined ? undefined : percent.format(resources.gpuPct / 100)),
          ],
          [
            t('admin.live.overview.resources.ram'),
            or(
              resources.ramBytes === undefined
                ? undefined
                : formatBytes(resources.ramBytes, locale),
            ),
          ],
          [
            t('admin.live.overview.resources.ring'),
            or(
              resources.ringBytes === undefined
                ? undefined
                : budgetMb === undefined
                  ? formatBytes(resources.ringBytes, locale)
                  : t('admin.live.overview.resources.ringOf', {
                      used: formatBytes(resources.ringBytes, locale),
                      budget: formatBytes(budgetMb * 1_000_000, locale),
                    }),
            ),
          ],
          // The write queues of the running recordings in memory (stage 5).
          ...(resources.recordingBytes === undefined
            ? []
            : ([
                [
                  t('admin.live.overview.resources.recordings'),
                  formatBytes(resources.recordingBytes, locale),
                ],
              ] as const)),
          // The cost of preloading, «automatisch» and checks (stage 3, 15 section 3.1 item 7).
          ...(overview.counts.precautionIngests === undefined
            ? []
            : ([
                [
                  t('admin.live.overview.resources.precaution'),
                  t('admin.live.overview.resources.precautionValue', {
                    count: overview.counts.precautionIngests,
                    number: new Intl.NumberFormat(locale).format(overview.counts.precautionIngests),
                  }),
                ],
              ] as const)),
          // The preloads that stayed away for lack of room since the start of the server, next to
          // the precautionary reception (AK-L-361, eighth addendum to question 37, X-3).
          ...(overview.counts.preloadsSkippedForRoom === undefined
            ? []
            : ([
                [
                  t('admin.live.overview.resources.preloadNoRoom'),
                  t('admin.live.overview.resources.preloadNoRoomValue', {
                    count: overview.counts.preloadsSkippedForRoom,
                    number: new Intl.NumberFormat(locale).format(
                      overview.counts.preloadsSkippedForRoom,
                    ),
                  }),
                ],
              ] as const)),
        ]}
      />
      {(timeshift !== undefined || recordings !== undefined) && (
        <p className={styles.meterHead}>{t('admin.live.overview.resources.storage')}</p>
      )}
      {timeshift !== undefined && (
        <StorageMeter
          label={t('admin.live.overview.resources.timeshift')}
          valueText={timeshift}
          total={timeshiftCap ?? 0}
          parts={[
            {
              key: 'timeshift',
              value: resources.timeshiftBytes ?? 0,
              label: t('admin.live.overview.resources.timeshiftOf', { usage: timeshift }),
              tone: 'accent',
            },
          ]}
        />
      )}
      {recordings !== undefined && (
        <StorageMeter
          label={t('admin.live.overview.resources.recordingStorage')}
          valueText={recordings}
          total={recordingLimit ?? resources.recordingStorageBytes ?? 0}
          parts={[
            {
              key: 'recordings',
              value: resources.recordingStorageBytes ?? 0,
              label: t('admin.live.overview.resources.recordingStorageOf', { usage: recordings }),
              tone: 'accent',
            },
          ]}
        />
      )}
    </DashCard>
  );
}
