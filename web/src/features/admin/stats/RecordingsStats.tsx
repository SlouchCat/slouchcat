import type { StatsDays } from '@slouchcat/api-client';
import { useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { BreakAnywhere, QuotaLoad } from '@/features/admin/CellText';
import { liveRecordingSettingsQuery } from '@/features/admin/livetv/queries';
import { formatRecordingBytes } from '@/features/livetv/recordingText';
import { intlLocale } from '@/i18n';
import { formatDuration, formatLongDay } from '@/lib/format';
import { ButtonLink, Notice } from '@/ui';
import {
  BandPanel,
  ChartSwatch,
  DataTable,
  DisclosureGroup,
  SectionHeader,
  StackedBarChart,
  StatusStrip,
  type DataColumn,
  type StackSeries,
} from '@/ui/aria';
import {
  bucketUnit,
  recordingBuckets,
  type BucketUnit,
  type RecordingBucket,
  type StatsRecordings,
} from './recordingBuckets';
import styles from './Stats.module.css';

type StockAccount = StatsRecordings['stock']['accounts'][number];
type PeriodChannel = StatsRecordings['period']['channels'][number];

const OUTCOMES = ['completed', 'incomplete', 'failed'] as const;
const TONES = { completed: 'success', incomplete: 'warning', failed: 'danger' } as const;

/** The label of a bar: the day, the week from its first day, or the month. */
function bucketLabel(t: TFunction, locale: string, unit: BucketUnit, bucket: RecordingBucket) {
  if (unit === 'month') {
    return new Intl.DateTimeFormat(locale, {
      month: 'long',
      year: 'numeric',
      timeZone: 'UTC',
    }).format(new Date(`${bucket.from}T00:00:00Z`));
  }
  const day = formatLongDay(bucket.from, locale);
  return unit === 'week' ? t('admin.stats.recordings.weekLabel', { date: day }) : day;
}

/** The short label under a bar ("8. Dez.", "Dez."). */
function bucketTick(locale: string, unit: BucketUnit, bucket: RecordingBucket) {
  return new Intl.DateTimeFormat(
    locale,
    unit === 'month'
      ? { month: 'short', timeZone: 'UTC' }
      : { day: 'numeric', month: 'short', timeZone: 'UTC' },
  ).format(new Date(`${bucket.from}T00:00:00Z`));
}

interface RecordingsStatsProps {
  recordings: StatsRecordings | undefined;
  days: StatsDays;
}

/**
 * The tab «Aufnahmen» of the statistics (concept 32, 16; mockup «Statistik: Reiter Aufnahmen»):
 * «Nutzung im Zeitraum» as tiles, «Aufnahmen im Zeitverlauf» as bars stacked by outcome (a bar
 * per day, per week at 90 and per month at 365 days) with the same numbers in a folded table,
 * «Aufnahmeergebnisse», then «Aktueller Bestand» under its own heading without the period, the
 * storage per account by e-mail address and the channels with the most recordings. No title of a
 * recording and no profile (16.4); the server counts, the page only adds days up into bars.
 */
export function RecordingsStats({ recordings, days }: RecordingsStatsProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  // Only for the sentence that there is no folder yet (DVR-015); a failure leaves it out.
  const settings = useQuery(liveRecordingSettingsQuery);
  const unset = settings.data?.state === 'unset';
  const unsetNotice = unset && <Notice title={t('admin.stats.recordings.unset')} />;
  // The way to the recording storage at the end of the tab, always (H-5).
  const storageLink = (
    <div className={styles.endLink}>
      <ButtonLink href={paths.adminTvRecordings} icon="settings">
        {t('admin.stats.recordings.storageLink')}
      </ButtonLink>
    </div>
  );
  if (!recordings) {
    return (
      <>
        {unsetNotice || <Notice title={t('admin.stats.recordings.none')} />}
        {storageLink}
      </>
    );
  }
  const { stock, period } = recordings;
  const number = new Intl.NumberFormat(locale);
  const percentFormat = new Intl.NumberFormat(locale, {
    style: 'percent',
    maximumFractionDigits: 0,
  });
  // A share of nothing is no share: «–» (H-7).
  const share = (value: number, of: number) => (of === 0 ? '–' : percentFormat.format(value));
  const bytes = (value: number) => formatRecordingBytes(value, locale);
  const periodText = t('admin.stats.days', { count: days });
  const ended = period.completed + period.incomplete + period.failed;
  const unit = bucketUnit(days);
  const buckets = recordingBuckets(period.days, unit);
  // The server sends every calendar day from the day the period begins to today (one more than
  // `days`): the head names them (H-8).
  const firstDay = period.days[0]?.date;
  const lastDay = period.days.at(-1)?.date;
  const range =
    firstDay && lastDay
      ? t('admin.stats.recordings.range', {
          from: new Intl.DateTimeFormat(locale, {
            day: 'numeric',
            month: 'long',
            timeZone: 'UTC',
          }).format(new Date(`${firstDay}T00:00:00Z`)),
          to: formatLongDay(lastDay, locale),
        })
      : undefined;
  const outcomeLabel = (outcome: (typeof OUTCOMES)[number]) =>
    t(`admin.stats.recordings.outcome.${outcome}`);
  const series: StackSeries[] = OUTCOMES.map((outcome) => ({
    key: outcome,
    label: outcomeLabel(outcome),
    tone: TONES[outcome],
  }));
  const bars = buckets.map((bucket) => {
    const label = bucketLabel(t, locale, unit, bucket);
    return {
      key: bucket.from,
      label,
      tick: bucketTick(locale, unit, bucket),
      values: OUTCOMES.map((outcome) => bucket[outcome]),
      // The numbers in the language, as the table writes them (hint 13).
      tooltip: t('admin.stats.recordings.tooltip', {
        label,
        completed: number.format(bucket.completed),
        incomplete: number.format(bucket.incomplete),
        failed: number.format(bucket.failed),
      }),
    };
  });
  const bucketColumns: DataColumn<(typeof bars)[number]>[] = [
    {
      key: 'label',
      header: t(`admin.stats.recordings.unit.${unit}`),
      rowHeader: true,
      width: '22%',
      cell: (bar) => bar.label,
    },
    ...OUTCOMES.map((outcome, index): DataColumn<(typeof bars)[number]> => ({
      key: outcome,
      // With soft hyphens: a long header breaks at a syllable instead of widening the table (H-13).
      header: t(`admin.stats.recordings.tableHead.${outcome}`),
      width: '26%',
      align: 'end',
      cell: (bar) => (
        <span className={styles.numbers}>{number.format(bar.values[index] ?? 0)}</span>
      ),
    })),
  ];
  // Konto | Auslastung, use and quota under the bar as in the administration (design review W-1).
  const accountColumns: DataColumn<StockAccount>[] = [
    {
      key: 'account',
      header: t('admin.stats.recordings.columns.account'),
      rowHeader: true,
      cell: (account) => <BreakAnywhere>{account.email}</BreakAnywhere>,
    },
    {
      key: 'share',
      header: t('admin.stats.recordings.columns.share'),
      width: '12rem',
      cell: (account) => (
        <QuotaLoad
          share={account.share}
          used={t('admin.stats.recordings.usedOf', {
            used: bytes(account.usedBytes),
            quota: bytes(account.quotaBytes),
          })}
          label={t('admin.stats.recordings.shareOf', { email: account.email })}
        />
      ),
    },
  ];
  const channelColumns: DataColumn<PeriodChannel>[] = [
    {
      key: 'channel',
      header: t('admin.stats.recordings.columns.channel'),
      rowHeader: true,
      cell: (channel) => <BreakAnywhere>{channel.name}</BreakAnywhere>,
    },
    {
      key: 'recordings',
      header: t('admin.stats.recordings.columns.recordings'),
      align: 'end',
      cell: (channel) => (
        <span className={styles.numbers}>{number.format(channel.recordings)}</span>
      ),
    },
  ];
  const free =
    stock.freeBytes === undefined
      ? t('admin.stats.recordings.bytesNoteUnknown')
      : stock.totalBytes === undefined
        ? t('admin.stats.recordings.bytesNoteFree', { free: bytes(stock.freeBytes) })
        : t('admin.stats.recordings.bytesNote', {
            free: bytes(stock.freeBytes),
            total: bytes(stock.totalBytes),
          });

  return (
    <>
      {unsetNotice}
      <StatusStrip
        heading
        label={t('admin.stats.recordings.usage')}
        tiles={[
          {
            key: 'total',
            label: t('admin.stats.recordings.tiles.total'),
            value: number.format(ended),
            note: t('admin.stats.recordings.tiles.totalNote'),
          },
          {
            key: 'accounts',
            label: t('admin.stats.recordings.tiles.activeAccounts'),
            value: number.format(period.activeAccounts),
            note: t('admin.stats.recordings.tiles.activeAccountsNote'),
          },
          {
            key: 'recorded',
            label: t('admin.stats.recordings.tiles.recorded'),
            value: formatDuration(t, period.recordedMs),
            note: t('admin.stats.recordings.tiles.recordedNote'),
          },
          {
            key: 'played',
            label: t('admin.stats.recordings.tiles.played'),
            value: formatDuration(t, period.playedMs),
            note: t('admin.stats.recordings.tiles.playedNote'),
          },
          {
            key: 'watched',
            label: t('admin.stats.recordings.tiles.watchedShare'),
            value: share(period.watchedShare, period.withData),
            note: t('admin.stats.recordings.tiles.watchedShareNote', {
              watched: number.format(period.watched),
              withData: number.format(period.withData),
            }),
          },
          {
            key: 'completed',
            label: t('admin.stats.recordings.tiles.completedShare'),
            value: share(period.completedShare, ended),
            note: t('admin.stats.recordings.tiles.completedShareNote', {
              completed: number.format(period.completed),
              total: number.format(ended),
            }),
          },
        ]}
      />
      <div className={styles.pair}>
        <BandPanel
          title={t('admin.stats.recordings.history')}
          icon="chart"
          meta={[t(`admin.stats.recordings.per.${unit}`, { period: periodText }), range]
            .filter(Boolean)
            .join(t('format.separator'))}
        >
          <div className={styles.breakdown}>
            {/* Without an ended recording a sentence instead of empty bars (H-7). */}
            {ended === 0 ? (
              <p className={styles.muted}>{t('admin.stats.recordings.noneEnded')}</p>
            ) : (
              <StackedBarChart
                title={t(`admin.stats.recordings.chart.${unit}`)}
                label={t(`admin.stats.recordings.unit.${unit}`)}
                series={series}
                bars={bars}
                formatValue={(value) => number.format(value)}
                // The same numbers stand in the table below: screen readers get them once (hint 14).
                table={false}
              />
            )}
            <DisclosureGroup
              title={t('admin.stats.recordings.tableFold')}
              level={3}
              meta={t('admin.stats.recordings.tableRows', { count: bars.length })}
            >
              {/* The columns share the width of the panel, without the least width of a fixed
                  table: it does not scroll at 1440 px (H-13). */}
              <div className={styles.historyTable}>
                <DataTable
                  caption={t(`admin.stats.recordings.chart.${unit}`)}
                  columns={bucketColumns}
                  rows={bars}
                  rowKey={(bar) => bar.key}
                  layout="fixed"
                />
              </div>
            </DisclosureGroup>
          </div>
        </BandPanel>
        <BandPanel title={t('admin.stats.recordings.outcomes')} icon="check">
          <dl className={styles.outcomes}>
            {OUTCOMES.map((outcome, index) => (
              <div key={outcome} className={styles.outcome}>
                <dt>
                  <ChartSwatch tone={TONES[outcome]} />
                  {outcomeLabel(outcome)}
                </dt>
                <dd className={styles.numbers}>
                  {t('admin.stats.recordings.outcomeValue', {
                    count: number.format(period[outcome]),
                    share: share(
                      [period.completedShare, period.incompleteShare, period.failedShare][index] ??
                        0,
                      ended,
                    ),
                  })}
                </dd>
              </div>
            ))}
            <div className={styles.outcome}>
              <dt>{t('admin.stats.recordings.outcome.cancelled')}</dt>
              <dd className={styles.numbers}>{number.format(period.cancelled)}</dd>
            </div>
          </dl>
        </BandPanel>
      </div>
      {/* A visible heading with its note: the stock does not depend on the period (W-2). */}
      <SectionHeader
        title={t('admin.stats.recordings.stock')}
        description={t('admin.stats.recordings.stockHelp')}
      />
      <StatusStrip
        label={t('admin.stats.recordings.stock')}
        tiles={[
          {
            key: 'stored',
            label: t('admin.stats.recordings.stored'),
            value: number.format(stock.recordings),
            note: t('admin.stats.recordings.storedNote'),
          },
          {
            key: 'bytes',
            label: t('admin.stats.recordings.bytes'),
            value: bytes(stock.bytes),
            note: free,
          },
          {
            key: 'rules',
            label: t('admin.stats.recordings.rules'),
            value: number.format(stock.seriesRules),
            note: t('admin.stats.recordings.rulesNote'),
          },
          {
            key: 'running',
            label: t('admin.stats.recordings.running'),
            value: number.format(stock.running ?? 0),
            note: t('admin.stats.recordings.runningNote'),
          },
        ]}
      />
      <div className={styles.pair}>
        <BandPanel title={t('admin.stats.recordings.accounts')} icon="user">
          {stock.accounts.length === 0 ? (
            <p className={styles.muted}>{t('admin.stats.recordings.accountsEmpty')}</p>
          ) : (
            <DataTable
              caption={t('admin.stats.recordings.accounts')}
              columns={accountColumns}
              rows={stock.accounts}
              rowKey={(account) => String(account.accountId)}
            />
          )}
        </BandPanel>
        <BandPanel
          title={t('admin.stats.recordings.channels')}
          icon="tv"
          meta={t('admin.stats.recordings.channelsMeta', { period: periodText })}
        >
          {period.channels.length === 0 ? (
            <p className={styles.muted}>{t('admin.stats.recordings.channelsEmpty')}</p>
          ) : (
            <DataTable
              caption={t('admin.stats.recordings.channels')}
              columns={channelColumns}
              // Two channels may share a name: the place keeps them apart (hint 10).
              rows={period.channels.map((channel, index) => ({ ...channel, place: index }))}
              rowKey={(channel) => `${channel.place}-${channel.name}`}
            />
          )}
        </BandPanel>
      </div>
      <Notice>{t('admin.stats.recordings.note')}</Notice>
      {storageLink}
    </>
  );
}
