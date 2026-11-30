import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { usePagedList, type PlaceRange } from '@/lib/pagedList';
import { Notice, Skeleton, StatusDot, Text, TextLink } from '@/ui';
import { ActionMenu, AriaButton, DataTable, StatusStrip, type DataColumn } from '@/ui/aria';
import { INGEST_DOT, channelLabel, liveProblem } from './format';
import {
  LIVE_POLL_MS,
  liveAdminKeys,
  liveChannelsSource,
  liveIngestsQuery,
  liveStrategyCountQuery,
  updateLiveChannel,
} from './queries';
import { channelStrategyText, deferralText } from './receptionFormat';
import type { AdminLiveChannelRow, LiveConfig, LiveIngest, LiveSchedule } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

interface ReceptionExceptionsTabProps {
  config: LiveConfig | undefined;
  schedules: LiveSchedule[] | undefined;
  /** «Zurückgestellt» of the overview (`deferredPermanent.count`). */
  deferredCount: number | undefined;
  onMessage: (text: string) => void;
}

/**
 * «Ausnahmen je Sender» of LA-09 (15 section 3.9): every channel whose reception is not «Standard»,
 * with its strategy, schedule and state («läuft», «zurückgestellt seit 20:36: hat einem Zuschauer
 * Platz gemacht», «gestört»), and «Auf Standard zurück». Above them the counts: permanent channels
 * with the receivers they take, scheduled ones and the deferred ones.
 */
export function ReceptionExceptionsTab({
  config,
  schedules,
  deferredCount,
  onMessage,
}: ReceptionExceptionsTabProps) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const queryClient = useQueryClient();
  const [span, setSpan] = useState<PlaceRange>({ start: 0, end: 0 });
  const source = useMemo(() => liveChannelsSource({ strategy: ['custom'] }), []);
  const paged = usePagedList(source, span);
  const total = paged.total;
  const ingests = useQuery({ ...liveIngestsQuery, refetchInterval: LIVE_POLL_MS });
  const permanent = useQuery(liveStrategyCountQuery('permanent'));
  const scheduled = useQuery(liveStrategyCountQuery('scheduled'));
  const byChannel = useMemo(
    () => new Map((ingests.data ?? []).map((ingest) => [ingest.channelId, ingest])),
    [ingests.data],
  );
  const scheduleName = (id: number | undefined) =>
    schedules?.find((schedule) => schedule.id === id)?.name;

  const reset = useMutation({
    mutationFn: (row: AdminLiveChannelRow) => updateLiveChannel(row.id, { strategy: 'default' }),
    onSuccess: async (_next, row) => {
      onMessage(t('admin.live.reception.exceptions.resetDone', { name: row.name }));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.schedules });
    },
  });

  const columns: DataColumn<AdminLiveChannelRow>[] = [
    {
      key: 'channel',
      header: t('admin.live.reception.exceptions.columns.channel'),
      rowHeader: true,
      width: '28%',
      cell: (row) => (
        <span className={styles.rowName}>
          <TextLink href={`${paths.adminLiveChannels}?edit=${row.id}`}>
            {channelLabel({ channelId: row.id, number: row.number, channelName: row.name })}
          </TextLink>
          {/* Below 768 px «Auf Standard zurück» is a menu at the name. */}
          <span className={styles.narrowOnly}>
            <ActionMenu
              rowName={row.name}
              items={[{ id: 'reset', label: t('admin.live.reception.exceptions.reset') }]}
              onAction={() => reset.mutate(row)}
            />
          </span>
        </span>
      ),
    },
    {
      key: 'strategy',
      header: t('admin.live.reception.exceptions.columns.strategy'),
      width: '22%',
      cell: (row) =>
        channelStrategyText(
          t,
          row.strategy,
          config?.reception.defaultStrategy,
          scheduleName(row.scheduleId),
        ),
    },
    {
      key: 'state',
      header: t('admin.live.reception.exceptions.columns.state'),
      cell: (row) => <IngestState ingest={byChannel.get(row.id)} now={now} locale={locale} />,
    },
    {
      key: 'actions',
      header: t('admin.live.reception.exceptions.columns.actions'),
      hideHeader: true,
      align: 'end',
      width: '13rem',
      cell: (row) => (
        <span className={`${styles.actions} ${styles.wideOnly}`}>
          <AriaButton
            variant="ghost"
            size="sm"
            isPending={reset.isPending && reset.variables?.id === row.id}
            aria-label={t('admin.live.reception.exceptions.resetLabel', { name: row.name })}
            onPress={() => reset.mutate(row)}
          >
            {t('admin.live.reception.exceptions.reset')}
          </AriaButton>
        </span>
      ),
    },
  ];

  const count = (value: number | undefined) =>
    value === undefined
      ? '–'
      : t('admin.live.reception.exceptions.channels', {
          count: value,
          number: number.format(value),
        });
  return (
    <div className={styles.stack}>
      <StatusStrip
        label={t('admin.live.reception.exceptions.strip')}
        tiles={[
          {
            key: 'permanent',
            label: t('admin.live.reception.exceptions.permanent'),
            value: count(permanent.data),
            // The same count as the warning «mehr als die Hälfte»: permanent and scheduled
            // channels against the receivers (04 8.2).
            note:
              config && permanent.data !== undefined && scheduled.data !== undefined
                ? t('admin.live.reception.exceptions.permanentNote', {
                    count: number.format(permanent.data + scheduled.data),
                    max: number.format(config.reception.maxIngests),
                  })
                : undefined,
            href: `${paths.adminLiveChannels}?strategy=permanent`,
          },
          {
            key: 'scheduled',
            label: t('admin.live.reception.exceptions.scheduled'),
            value: count(scheduled.data),
            href: `${paths.adminLiveChannels}?strategy=scheduled`,
          },
          {
            key: 'deferred',
            label: t('admin.live.reception.exceptions.deferred'),
            value: deferredCount === undefined ? '–' : number.format(deferredCount),
            tone: (deferredCount ?? 0) > 0 ? 'warning' : undefined,
            href: paths.adminLiveStreams,
          },
        ]}
      />
      {reset.error && <Notice tone="danger" title={liveProblem(t, reset.error)} />}
      {paged.first.isError && (
        <Notice
          tone="danger"
          title={liveProblem(t, paged.first.error)}
          actions={
            <AriaButton icon="refresh" onPress={() => void paged.first.refetch()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      {paged.first.isPending ? (
        <Skeleton shape="block" />
      ) : total === 0 ? (
        <Text tone="secondary">{t('admin.live.reception.exceptions.empty')}</Text>
      ) : (
        <>
          <span className={styles.spread}>
            <Text tone="secondary">
              {t('admin.live.reception.exceptions.count', {
                count: total,
                number: number.format(total),
              })}
            </Text>
            <TextLink href={`${paths.adminLiveChannels}?strategy=custom`}>
              {t('admin.live.reception.exceptions.toChannels')}
            </TextLink>
          </span>
          <DataTable
            caption={t('admin.live.reception.exceptions.caption')}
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
  );
}

/** «läuft», «zurückgestellt seit …: …», «gestört» or «wird gerade nicht empfangen». */
function IngestState({
  ingest,
  now,
  locale,
}: {
  ingest: LiveIngest | undefined;
  now: number;
  locale: string;
}) {
  const { t } = useTranslation();
  if (!ingest)
    return <Text tone="secondary">{t('admin.live.reception.exceptions.notReceived')}</Text>;
  return (
    <span className={styles.state}>
      <StatusDot state={INGEST_DOT[ingest.state]} />
      {ingest.state === 'deferred' && ingest.deferred
        ? deferralText(t, ingest.deferred, now, locale)
        : t(`admin.live.streams.state.${ingest.state}`)}
    </span>
  );
}
