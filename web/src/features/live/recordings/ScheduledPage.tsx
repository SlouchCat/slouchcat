import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { Button, ButtonLink, Chip, FactList, Notice, Skeleton } from '@/ui';
import { useWideScreen } from '@/lib/useWideScreen';
import { DataCards, DataTable, Tabs, useSearchSelection, type DataColumn } from '@/ui/aria';
import { LiveNotFound } from '../LiveNotFound';
import { LiveTabs } from '../LiveTabs';
import { ruleCountQuery, type LiveRule } from '../rules/api';
import { ruleOrigin, rowKindWord } from '../rules/format';
import { useRuleDialogs } from '../rules/RuleDialogs';
import { RulesTab } from '../rules/RulesTab';
import { SCHEDULED_TABS } from '../rules/search';
import { useSeriesDialog } from '../rules/SeriesDialog';
import { clockOf, dayLabel, localDay } from '../time';
import { useNow } from '../useNow';
import {
  isRunningState,
  recordingListQuery,
  recordingWarningsQuery,
  type LiveRecordingBrief,
} from './api';
import { AppointmentState } from './AppointmentState';
import {
  appointmentWhen,
  coreRange,
  fullTitle,
  gb,
  kindWord,
  retentionText,
  shortDate,
} from './format';
import { usePlanDialog, useManualDialog } from './planDialogs';
import { useDeleteDialog } from './useDeleteDialog';
import liveStyles from '../Live.module.css';
import styles from './Recordings.module.css';

/** The appointments by the day of their start, in the server's order (by start). */
function byDay(items: readonly LiveRecordingBrief[]) {
  const days = new Map<string, LiveRecordingBrief[]>();
  for (const item of items) {
    const day = localDay(item.start);
    days.set(day, [...(days.get(day) ?? []), item]);
  }
  return [...days.entries()];
}

/**
 * LS-11 «Geplant» (concept 28, 14 section 3.11) with three tabs in `?tab=`. «Termine» (stage 5):
 * every coming appointment and every running recording of the profile by day, with time and pre-
 * and post-roll, channel, title, kind (Einzeln, Manuell, Serie, Wiederkehrend) and state;
 * «Ändern» (LD-01 for a programme, LD-03 for a manual time) and «Abbrechen» (LD-06; an appointment
 * of a rule is left out alone or ends its rule) where the server allows them. A row folds out to
 * its retention, the expected size, its origin and the last adjustment to the programme data.
 * «Serien» and «Wiederkehrend» (stage 6): the rules with «Ändern» (LD-02, LD-03) and «Beenden»
 * (LD-06); opened, their next appointments, skipped airings and «Gedächtnis leeren». A band leads
 * to LS-12 when appointments have warnings.
 */
export function ScheduledPage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  useDocumentTitle(t('live.recordings.scheduled.title'));
  const now = useNow();
  // A phone shows the appointments as cards (14 section 3.11), the columns do not fit 390 px.
  const wide = useWideScreen();
  const today = localDay(now);
  const [tab, selectTab] = useSearchSelection('tab', SCHEDULED_TABS, 'upcoming', {
    normalise: true,
  });
  const list = useInfiniteQuery(recordingListQuery({ view: 'upcoming' }));
  const warnings = useQuery(recordingWarningsQuery);
  const seriesCount = useQuery(ruleCountQuery('series'));
  const recurringCount = useQuery(ruleCountQuery('recurring'));
  const remove = useDeleteDialog();
  const rules = useRuleDialogs();
  const cancel = (row: LiveRecordingBrief) => {
    const when = appointmentWhen(row.start, language);
    // An appointment of a rule is left out (it does not come back) or ends its rule (Z-7).
    if (row.kind === 'rule' && row.ruleId) {
      rules.leaveOut(row, when);
      return;
    }
    remove.ask({ kind: 'appointment', id: row.id, title: row.title, when });
  };
  const planDialog = usePlanDialog(cancel);
  const manual = useManualDialog(cancel, rules.endRule);
  const series = useSeriesDialog(rules.endRule);
  const ruleActions = {
    onEdit: (rule: LiveRule) =>
      rule.kind === 'series' ? series.change(rule) : manual.changeRule(rule),
    onEnd: rules.endRule,
    onClear: rules.clearEpisodes,
  };

  if (isApiError(list.error, 404)) return <LiveNotFound />;

  const items = list.data?.pages.flatMap((page) => page.items) ?? [];
  const total = list.data?.pages[0]?.total ?? 0;
  const warned = warnings.data?.total ?? 0;

  const columns: DataColumn<LiveRecordingBrief>[] = [
    {
      key: 'time',
      header: t('live.recordings.scheduled.time'),
      rowHeader: true,
      width: '10rem',
      cell: (row) => (
        <span className={styles.timeCell}>
          <span>{coreRange(t, row, language)}</span>
          <span className={styles.muted}>
            {(row.preMinutes ?? 0) > 0 || (row.postMinutes ?? 0) > 0
              ? t('live.recordings.scheduled.padding', {
                  pre: row.preMinutes ?? 0,
                  post: row.postMinutes ?? 0,
                })
              : t('live.recordings.scheduled.noPadding')}
          </span>
        </span>
      ),
    },
    {
      key: 'channel',
      header: t('live.recordings.scheduled.channel'),
      width: '14%',
      cell: (row) =>
        row.channelNumber === undefined
          ? row.channelName
          : `${row.channelNumber} ${row.channelName}`,
    },
    {
      key: 'title',
      header: t('live.recordings.scheduled.programme'),
      cell: (row) => fullTitle(t, row),
    },
    {
      key: 'kind',
      header: t('live.recordings.scheduled.kind'),
      width: '7rem',
      cell: (row) => <Chip tone="info">{rowKindWord(t, row)}</Chip>,
    },
    {
      key: 'state',
      header: t('live.recordings.scheduled.state'),
      width: '12rem',
      cell: (row) => <AppointmentState row={row} now={now} />,
    },
    {
      key: 'actions',
      header: t('live.recordings.scheduled.actions'),
      hideHeader: true,
      align: 'end',
      width: '13rem',
      cell: (row) => (
        <span className={styles.rowActions}>
          {row.actions.edit && (
            <Button
              variant="secondary"
              size="sm"
              icon="pen"
              aria-label={t('live.recordings.scheduled.editLabel', { title: row.title })}
              onPress={() => (row.kind === 'manual' ? manual.change(row) : planDialog.change(row))}
            >
              {t('live.recordings.scheduled.edit')}
            </Button>
          )}
          {row.actions.delete && !isRunningState(row.state) && (
            <Button
              variant="ghost"
              size="sm"
              icon="close"
              aria-label={t('live.recordings.scheduled.cancelLabel', { title: row.title })}
              onPress={() => cancel(row)}
            >
              {t('live.recordings.scheduled.cancel')}
            </Button>
          )}
          {isRunningState(row.state) && (
            <ButtonLink variant="ghost" size="sm" href={paths.liveRecording(row.id)}>
              {t('live.recordings.details')}
            </ButtonLink>
          )}
        </span>
      ),
    },
  ];

  const expand = {
    render: (row: LiveRecordingBrief) => {
      const facts: [string, string][] = [
        [t('live.recordings.detail.retention'), retentionText(t, row.retention, language)],
        [
          t('live.recordings.scheduled.expected'),
          row.expectedBytes === undefined
            ? t('live.recordings.scheduled.sizeUnknown')
            : t('live.recordings.scheduled.about', { size: gb(row.expectedBytes, language) }),
        ],
        [
          t('live.recordings.detail.origin'),
          row.kind === 'instant'
            ? t('live.recordings.detail.originInstant')
            : (ruleOrigin(t, row) ??
              t('live.recordings.detail.originPlanned', {
                kind: kindWord(t, row.kind),
                date: shortDate(row.createdAt, language),
              })),
        ],
      ];
      if (row.adjustedFrom !== undefined) {
        facts.push([
          t('live.recordings.scheduled.adjusted'),
          t('live.recordings.scheduled.adjustedText', {
            now: clockOf(row.start, language),
            before: clockOf(row.adjustedFrom, language),
          }),
        ]);
      }
      return <FactList facts={facts} />;
    },
  };

  const upcomingContent = (
    <>
      {list.isPending && <Skeleton shape="block" />}
      {list.isError && (
        <Notice
          tone="danger"
          title={problemMessage(t, list.error)}
          actions={
            <div className={styles.actionRow}>
              <Button variant="secondary" icon="refresh" onPress={() => void list.refetch()}>
                {t('live.errors.retry')}
              </Button>
            </div>
          }
        />
      )}
      {list.isSuccess && items.length === 0 && (
        <Notice
          title={t('live.recordings.scheduled.empty')}
          actions={
            <div className={styles.actionRow}>
              <ButtonLink variant="secondary" href={paths.liveGuide}>
                {t('live.programme.toGuide')}
              </ButtonLink>
            </div>
          }
        />
      )}
      {byDay(items).map(([day, rows]) => (
        <section key={day} className={liveStyles.section} aria-labelledby={`live-sched-${day}`}>
          <h2 id={`live-sched-${day}`} className={liveStyles.dayHead}>
            {dayLabel(t, day, today, language)}
          </h2>
          {wide ? (
            <DataTable
              caption={t('live.recordings.scheduled.caption', {
                day: dayLabel(t, day, today, language),
              })}
              columns={columns}
              rows={rows}
              rowKey={(row) => row.id}
              layout="fixed"
              expand={expand}
            />
          ) : (
            <DataCards
              label={t('live.recordings.scheduled.caption', {
                day: dayLabel(t, day, today, language),
              })}
              columns={columns}
              rows={rows}
              rowKey={(row) => row.id}
              detail={expand.render}
              detailLabel={t('live.recordings.details')}
            />
          )}
        </section>
      ))}
      {list.hasNextPage && (
        <div className={styles.actionRow}>
          <Button
            variant="secondary"
            isDisabled={list.isFetchingNextPage}
            onPress={() => void list.fetchNextPage()}
          >
            {t('live.recordings.more')}
          </Button>
        </div>
      )}
    </>
  );

  return (
    // No arrow navigation of the browsing pages here: the table moves between its rows with ↑ and
    // ↓ itself (DataTable), as on the administration's tables.
    <main className={liveStyles.page} aria-busy={list.isPending || undefined}>
      <div className={liveStyles.head}>
        <LiveTabs current="recordings" />
        <div className={styles.titleRow}>
          <div className={liveStyles.titleLine}>
            <h1 className={liveStyles.title}>{t('live.recordings.scheduled.title')}</h1>
            {total > 0 && (
              <span className={liveStyles.count}>
                {t('live.recordings.scheduled.count', { count: total })}
              </span>
            )}
          </div>
          <div className={styles.headActions}>
            <ButtonLink variant="ghost" icon="back" href={paths.liveRecordings()}>
              {t('live.recordings.title')}
            </ButtonLink>
            <Button
              variant="primary"
              icon="plus"
              onPress={() => manual.create(tab === 'recurring' ? { repeat: 'daily' } : {})}
            >
              {t('live.recordings.newRecording')}
            </Button>
          </div>
        </div>
      </div>
      {remove.status}
      {rules.status}
      {planDialog.status}
      {manual.status}
      {series.status}

      {warned > 0 && (
        <Notice
          tone="warning"
          title={t('live.recordings.scheduled.warned', { count: warned })}
          actions={
            <div className={styles.actionRow}>
              <ButtonLink variant="secondary" icon="warning" href={paths.liveScheduledWarnings}>
                {t('live.recordings.warnings.open')}
              </ButtonLink>
            </div>
          }
        >
          {t('live.recordings.scheduled.warnedBody')}
        </Notice>
      )}

      <Tabs
        label={t('live.rules.tabs')}
        selectedKey={tab}
        onSelectionChange={selectTab}
        tabs={[
          {
            id: 'upcoming',
            label: t('live.rules.tab.upcoming'),
            ...(list.isSuccess && { count: String(total) }),
            content: <div className={styles.tabBody}>{upcomingContent}</div>,
          },
          {
            id: 'series',
            label: t('live.rules.tab.series'),
            ...(seriesCount.isSuccess && { count: String(seriesCount.data) }),
            content: (
              <RulesTab kind="series" actions={ruleActions} onCreate={() => manual.create()} />
            ),
          },
          {
            id: 'recurring',
            label: t('live.rules.tab.recurring'),
            ...(recurringCount.isSuccess && { count: String(recurringCount.data) }),
            content: (
              <RulesTab
                kind="recurring"
                actions={ruleActions}
                onCreate={() => manual.create({ repeat: 'daily' })}
              />
            ),
          },
        ]}
      />
      {planDialog.dialog}
      {manual.dialog}
      {series.dialog}
      {remove.dialog}
      {rules.dialog}
    </main>
  );
}
