import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { getRouteApi, useNavigate } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { imageUrl, isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import {
  AppLink,
  Notice,
  ProgrammeCard,
  SelectField,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  type ProgrammeCardBadge,
} from '@/ui';
import { BulkBar, DisclosureGroup, LinkCard, ToggleToolbar } from '@/ui/aria';
import { LiveNotFound } from '../LiveNotFound';
import { LiveTabs } from '../LiveTabs';
import { programmeImage } from '../programmes';
import { useNow } from '../useNow';
import {
  DONE_STATES,
  profileRecordingsQuery,
  recordingListQuery,
  recordingUsageQuery,
  RUNNING_STATES,
  upcomingCountQuery,
  type LiveRecordingBrief,
  type LiveRecordingSeries,
  type LiveRecordingState,
} from './api';
import {
  coreMinutes,
  coreRange,
  duration,
  failText,
  fullTitle,
  gb,
  retentionText,
  shortDate,
  stateBadge,
  stateWord,
} from './format';
import { useManualDialog } from './planDialogs';
import {
  RECORDING_FILTERS,
  RECORDING_SORTS,
  seriesPath,
  type RecordingFilter,
  type RecordingSort,
} from './search';
import { stackSeries } from './series';
import { UsageMeter } from './UsageMeter';
import { useDeleteDialog } from './useDeleteDialog';
import liveStyles from '../Live.module.css';
import styles from './Recordings.module.css';

const route = getRouteApi('/_authed/_active/_chrome/live/recordings');

const FIRST_KEY = 'live-tab-recordings';

/** The states each filter asks the server for (11 3.6). */
const FILTER_STATES: Record<Exclude<RecordingFilter, 'all' | 'failed'>, LiveRecordingState[]> = {
  running: [...RUNNING_STATES],
  completed: ['completed'],
  incomplete: ['incomplete'],
};

/**
 * LS-08 «Meine Aufnahmen» (concept 28, 14 section 3.8; stage 5): the private recordings of the
 * active profile. The storage of the account (own, other profiles without names, free), the way to
 * «Aufnahmen meiner Profile» for the primary profile, the filters with their numbers and the order
 * in the URL, «Läuft» on top, the grid of the recordings, «Fehlgeschlagen und nicht aufgenommen»
 * folded with the reason in words, and «Auswählen» to delete several (LD-06). Without the right
 * «Aufnahmen» the server answers 404 and the page is «Nicht gefunden». Stage 6: the recordings of a
 * rule with more than one recording stand as one stack in the grid of «Alle» («Testserie Beta · 6
 * Folgen», a recording card with the chip «Serie»); Enter opens its episodes in `?series=`, with
 * the way back to all recordings. A filter of the state or the selection shows the recordings one by one (Auslegung der
 * Bau-Session: the numbers of the stacks count the whole library). A foreign or unknown rule is
 * «Nicht gefunden».
 */
export function RecordingsPage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  useDocumentTitle(t('live.recordings.title'));
  const search = route.useSearch();
  const navigate = useNavigate();
  const session = useActiveSession();
  const now = useNow();
  const filter: RecordingFilter = search.state ?? 'all';
  const sort: RecordingSort = search.sort ?? 'newest';
  const series = search.series;
  const [choosing, setChoosing] = useState(false);
  const [chosen, setChosen] = useState<ReadonlyMap<string, number>>(new Map());

  const all = filter === 'all';
  const usage = useQuery(recordingUsageQuery());
  const running = useInfiniteQuery({
    ...recordingListQuery({ state: [...RUNNING_STATES], sort, ruleId: series }),
    enabled: all || filter === 'running',
  });
  const gridStates = all
    ? [...DONE_STATES]
    : filter === 'failed' || filter === 'running'
      ? []
      : FILTER_STATES[filter];
  const grid = useInfiniteQuery({
    ...recordingListQuery({ state: gridStates, sort, ruleId: series }),
    enabled: gridStates.length > 0,
  });
  const failed = useInfiniteQuery({
    ...recordingListQuery({ state: ['failed'], sort, ruleId: series }),
    enabled: all || filter === 'failed',
  });
  const upcoming = useQuery(upcomingCountQuery);
  const profiles = useQuery({
    ...profileRecordingsQuery,
    enabled: session.live?.profileRecordings === true,
  });
  const manual = useManualDialog();
  const remove = useDeleteDialog((ids) => {
    setChosen((before) => {
      const next = new Map(before);
      for (const id of ids) next.delete(id);
      return next;
    });
    if (ids.length > 1) setChoosing(false);
  });

  const lists = [running, grid, failed].filter((query) => query.isEnabled);
  if (lists.some((query) => isApiError(query.error, 404)) || isApiError(usage.error, 404)) {
    return <LiveNotFound />;
  }

  const first = lists.find((query) => query.data)?.data?.pages[0];
  const counts = first?.counts;
  // A disabled query keeps the data of an earlier filter: only the enabled lists show.
  const itemsOf = (query: typeof grid) =>
    query.isEnabled ? (query.data?.pages.flatMap((page) => page.items) ?? []) : [];
  const runningItems = itemsOf(running);
  const gridItems = itemsOf(grid);
  const failedItems = itemsOf(failed);
  const pending = lists.some((query) => query.isPending);
  const error = lists.find((query) => query.isError)?.error;
  const kids = (profiles.data?.items ?? []).filter(
    (profile) => profile.count > 0 || (profile.scheduled ?? 0) > 0,
  );

  // A change of the filter or the order is a step of its own: Back undoes it (as on LS-02).
  const go = (next: { state?: RecordingFilter; sort?: RecordingSort }) => {
    const state = next.state ?? filter;
    const order = next.sort ?? sort;
    void navigate({
      to: '/live/recordings',
      search: {
        ...(state !== 'all' && { state }),
        ...(order !== 'newest' && { sort: order }),
        ...(series && { series }),
      },
    });
  };

  // The stacks of the rules (stage 6) and the rule of `?series=`.
  const stacks = first?.series;
  const shown = series ? stacks?.find((entry) => entry.ruleId === series) : undefined;
  const ruleRows = [...runningItems, ...gridItems, ...failedItems];
  /** «Behalte die letzten 10 Folgen» of a rule, as its recordings carry it, else «alle». */
  const keepOf = (ruleId: string) => {
    const keepLast = ruleRows.find((row) => row.ruleId === ruleId && row.retention.keepLast)
      ?.retention.keepLast;
    return keepLast === undefined
      ? t('live.recordings.series.keepAll')
      : t('live.recordings.retention.keepLast', { count: keepLast });
  };
  const grouped =
    !series && all && !choosing
      ? stackSeries(gridItems, stacks)
      : gridItems.map((row) => ({ kind: 'row' as const, row }));

  const toggle = (row: LiveRecordingBrief) =>
    setChosen((before) => {
      const next = new Map(before);
      if (next.has(row.id)) next.delete(row.id);
      else next.set(row.id, row.bytes ?? 0);
      return next;
    });

  const card = (row: LiveRecordingBrief) => {
    const writing = RUNNING_STATES.includes(row.state);
    const badge = stateBadge(t, row);
    const badges: ProgrammeCardBadge[] = [
      ...(badge && !writing ? [badge] : []),
      ...(!writing && row.progress === undefined && row.state !== 'cancelled'
        ? [{ tone: 'info' as const, text: t('live.recordings.new') }]
        : []),
      ...(row.progress?.watched
        ? [{ tone: 'neutral' as const, text: t('live.recordings.watched') }]
        : []),
    ];
    const size = row.bytes !== undefined ? gb(row.bytes, language) : undefined;
    // The time, then the size and the retention each on a line of their own: a card of 390 px cuts
    // none of them (review R1, N2).
    const time = writing
      ? coreRange(t, row, language)
      : [shortDate(row.start, language), duration(t, coreMinutes(row, now))].join(' · ');
    const progress = writing
      ? row.end !== undefined && row.end > row.start
        ? Math.min(100, Math.max(0, ((now - row.start) / (row.end - row.start)) * 100))
        : undefined
      : row.progress && !row.progress.watched && row.end !== undefined && row.end > row.start
        ? Math.min(100, (row.progress.positionMs / (row.end - row.start)) * 100)
        : undefined;
    return (
      <li key={row.id} className={liveStyles.cell}>
        <ProgrammeCard
          // In the episodes of a stack (`?series=`) the heading names the series: a card shows
          // its episode, not the series title again before it (cut on a phone otherwise).
          title={series && row.ruleId === series && row.subtitle ? row.subtitle : fullTitle(t, row)}
          channel={{ name: row.channelName, number: row.channelNumber }}
          time={time}
          imageUrl={programmeImage(row.image, 'w640')}
          progress={progress}
          writing={writing ? t('live.recordings.state.recording') : undefined}
          badges={badges}
          // The size on a line of its own with the retention: the line of the time is cut on a
          // phone (review N2).
          note={
            writing
              ? [t('live.recordings.sizeSoFar', { size: size ?? gb(0, language) })]
              : [size, retentionText(t, row.retention, language)].filter((line): line is string =>
                  Boolean(line),
                )
          }
          actionLabel={choosing ? t('live.recordings.choose') : t('live.recordings.details')}
          href={paths.liveRecording(row.id)}
          focusKey={`live-rec-${row.id}`}
          selection={
            choosing ? { selected: chosen.has(row.id), onToggle: () => toggle(row) } : undefined
          }
        />
      </li>
    );
  };

  // A stack looks like its neighbours (14 3.8 point 6, mockup viewer-b-2.js vbStackCard): the
  // picture of its newest recording, else the logo of that recording's channel; the title with
  // the number of episodes (its logo from `channelLogo`), «Serienaufnahme · 12,4 GB», «letzte So., 22.11.», the chips «Serie»,
  // «2 neu» and «Unvollständig» and «Behalte die letzten 10 Folgen» — all as the server counts
  // them for the whole rule (`LiveRecordingSeries`, contract 1.53.0). An older server without
  // these fields falls back to the first recording of the page.
  const stack = (entry: LiveRecordingSeries, cover: LiveRecordingBrief) => {
    const bytes =
      entry.bytes ??
      ruleRows
        .filter((row) => row.ruleId === entry.ruleId)
        .reduce((sum, row) => sum + (row.bytes ?? 0), 0);
    const badges: ProgrammeCardBadge[] = [
      { tone: 'info', text: t('live.rules.kind.series') },
      ...((entry.newCount ?? 0) > 0
        ? [
            {
              tone: 'info' as const,
              text: t('live.recordings.series.newCount', { count: entry.newCount }),
            },
          ]
        : []),
      ...((entry.incompleteCount ?? 0) > 0
        ? [{ tone: 'warning' as const, text: stateWord(t, 'incomplete') }]
        : []),
    ];
    const keep =
      entry.keepLast !== undefined
        ? t('live.recordings.retention.keepLast', { count: entry.keepLast })
        : entry.bytes !== undefined
          ? t('live.recordings.series.keepAll')
          : keepOf(entry.ruleId);
    return (
      <li key={`series-${entry.ruleId}`} className={`${liveStyles.cell} ${styles.stackCell}`}>
        <ProgrammeCard
          title={t('live.recordings.series.stack', { title: entry.title, count: entry.count })}
          channel={{
            name: entry.channelName ?? cover.channelName,
            number: entry.channelName !== undefined ? entry.channelNumber : cover.channelNumber,
            // The logo only with its hash, as LiveChannel.logo; without it the initials, no load.
            logoUrl: entry.channelLogo?.hash ? imageUrl({ url: entry.channelLogo.url }) : undefined,
          }}
          time={t('live.recordings.series.size', { size: gb(bytes, language) })}
          imageUrl={programmeImage(entry.image ?? cover.image, 'w640')}
          badges={badges}
          note={[
            ...(entry.latestStart !== undefined
              ? [
                  t('live.recordings.series.latest', {
                    date: shortDate(entry.latestStart, language),
                  }),
                ]
              : []),
            keep,
          ]}
          actionLabel={t('live.recordings.series.open')}
          href={seriesPath(entry.ruleId)}
          focusKey={`live-rec-series-${entry.ruleId}`}
        />
      </li>
    );
  };

  const more = (query: typeof grid) =>
    query.hasNextPage && (
      <SpatialGroup>
        <SpatialButton
          variant="secondary"
          isDisabled={query.isFetchingNextPage}
          onPress={() => void query.fetchNextPage()}
        >
          {t('live.recordings.more')}
        </SpatialButton>
      </SpatialGroup>
    );

  const failedList = (
    <ul className={styles.failedList}>
      {failedItems.map((row) => (
        <li key={row.id} className={styles.failedRow}>
          <div className={styles.failedText}>
            <AppLink className={styles.failedTitle} href={paths.liveRecording(row.id)}>
              {fullTitle(t, row)}
            </AppLink>
            <span className={styles.muted}>
              {[
                row.channelName,
                `${shortDate(row.start, language)}, ${coreRange(t, row, language)}`,
              ].join(' · ')}
            </span>
            <span>{failText(t, row.failReason)}</span>
          </div>
          {row.actions.delete && (
            <SpatialGroup>
              <SpatialButton
                variant="secondary"
                size="sm"
                icon="trash"
                aria-label={t('live.recordings.removeLabel', { title: row.title })}
                onPress={() => remove.ask({ kind: 'recording', id: row.id, title: row.title })}
              >
                {t('live.recordings.remove')}
              </SpatialButton>
            </SpatialGroup>
          )}
        </li>
      ))}
    </ul>
  );

  const total = counts?.all ?? 0;
  const empty = counts !== undefined && total === 0;
  const filteredEmpty =
    !empty &&
    !pending &&
    runningItems.length === 0 &&
    gridItems.length === 0 &&
    (filter !== 'failed' ? true : failedItems.length === 0) &&
    !(all && failedItems.length > 0);
  const chosenBytes = [...chosen.values()].reduce((sum, bytes) => sum + bytes, 0);

  return (
    <SpatialPage defaultFocusKey={FIRST_KEY}>
      <main className={liveStyles.page} aria-busy={pending || undefined}>
        <div className={liveStyles.head}>
          <LiveTabs current="recordings" />
          <div className={styles.titleRow}>
            <div className={liveStyles.titleLine}>
              <h1 className={liveStyles.title}>{t('live.recordings.title')}</h1>
              {total > 0 && (
                <span className={liveStyles.count}>
                  {t('live.recordings.count', { count: total })}
                </span>
              )}
            </div>
            <SpatialGroup className={styles.headActions} ordered>
              <SpatialButtonLink variant="secondary" icon="clock" href={paths.liveScheduled}>
                {upcoming.data === undefined
                  ? t('live.recordings.scheduledLink')
                  : t('live.recordings.scheduledCount', { count: upcoming.data })}
              </SpatialButtonLink>
              <SpatialButton variant="primary" icon="plus" onPress={() => manual.create()}>
                {t('live.recordings.newRecording')}
              </SpatialButton>
            </SpatialGroup>
          </div>
        </div>
        {remove.status}
        {manual.status}

        {usage.data && <UsageMeter usage={usage.data} />}

        {series && (
          <div className={styles.seriesHead}>
            <SpatialGroup>
              <SpatialButtonLink variant="ghost" icon="back" href={paths.liveRecordings()}>
                {t('live.recordings.series.back')}
              </SpatialButtonLink>
            </SpatialGroup>
            {(shown || counts) && (
              <h2 className={liveStyles.sectionTitle}>
                {t('live.recordings.series.stack', {
                  title: shown?.title ?? ruleRows[0]?.title ?? '',
                  count: counts?.all ?? shown?.count ?? 0,
                })}
              </h2>
            )}
            <p className={styles.muted}>{keepOf(series)}</p>
          </div>
        )}

        {kids.length > 0 && (
          <div className={styles.linkCard}>
            <LinkCard
              href={paths.liveRecordingProfiles}
              title={t('live.recordings.profilesLink')}
              description={kids.map((profile) => profile.name).join(t('format.listSeparator'))}
              icon="users"
            />
          </div>
        )}

        {!empty && (
          <div className={styles.tools}>
            <ToggleToolbar
              label={t('live.recordings.filterLabel')}
              value={filter}
              onChange={(value) => go({ state: value as RecordingFilter })}
              options={RECORDING_FILTERS.map((value) => {
                const count =
                  counts === undefined
                    ? undefined
                    : value === 'all'
                      ? counts.all
                      : value === 'running'
                        ? counts.recording
                        : counts[value];
                return {
                  value,
                  label: t(`live.recordings.filter.${value}`),
                  count: count === undefined ? '–' : String(count),
                };
              })}
            />
            <SelectField
              label={t('live.recordings.sortLabel')}
              value={sort}
              onChange={(value) => go({ sort: value })}
              options={RECORDING_SORTS.map((value) => ({
                value,
                label: t(`live.recordings.sort.${value}`),
              }))}
            />
            <SpatialGroup>
              <SpatialButton
                variant={choosing ? 'primary' : 'secondary'}
                icon="check"
                aria-pressed={choosing}
                onPress={() => {
                  setChoosing((on) => !on);
                  setChosen(new Map());
                }}
              >
                {choosing ? t('live.recordings.chooseEnd') : t('live.recordings.chooseStart')}
              </SpatialButton>
            </SpatialGroup>
          </div>
        )}

        {pending && <Skeleton shape="block" />}
        {error !== undefined && (
          <Notice
            tone="danger"
            title={problemMessage(t, error)}
            actions={
              <SpatialGroup>
                <SpatialButton
                  variant="secondary"
                  icon="refresh"
                  onPress={() => lists.forEach((query) => void query.refetch())}
                >
                  {t('live.errors.retry')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}

        {empty && (
          <Notice
            title={t('live.recordings.empty.title')}
            actions={
              <SpatialGroup>
                <SpatialButtonLink variant="secondary" href={paths.liveGuide}>
                  {t('live.programme.toGuide')}
                </SpatialButtonLink>
              </SpatialGroup>
            }
          >
            {t('live.recordings.empty.body')}
          </Notice>
        )}
        {filteredEmpty && (
          <Notice
            title={t('live.recordings.empty.filtered')}
            actions={
              <SpatialGroup>
                <SpatialButton variant="secondary" onPress={() => go({ state: 'all' })}>
                  {t('live.recordings.showAll')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}

        {runningItems.length > 0 && (
          <section className={liveStyles.section} aria-labelledby="live-rec-running">
            <h2 id="live-rec-running" className={liveStyles.sectionTitle}>
              {t('live.recordings.runningTitle')}
            </h2>
            <SpatialGroup focusKey="live-rec-running" className={styles.grid} as="ul">
              {runningItems.map(card)}
            </SpatialGroup>
            {more(running)}
          </section>
        )}

        {gridItems.length > 0 && (
          <section className={liveStyles.section} aria-labelledby="live-rec-grid">
            <h2 id="live-rec-grid" className={liveStyles.sectionTitle}>
              {t('live.recordings.gridTitle')}
            </h2>
            <SpatialGroup focusKey="live-rec-grid" className={styles.grid} as="ul">
              {grouped.map((entry) =>
                entry.kind === 'stack' ? stack(entry.series, entry.cover) : card(entry.row),
              )}
            </SpatialGroup>
            {more(grid)}
          </section>
        )}

        {filter === 'failed' && failedItems.length > 0 && (
          <section className={liveStyles.section} aria-labelledby="live-rec-failed">
            <h2 id="live-rec-failed" className={liveStyles.sectionTitle}>
              {t('live.recordings.failedTitle')}
            </h2>
            {failedList}
            {more(failed)}
          </section>
        )}
        {all && failedItems.length > 0 && (
          <DisclosureGroup
            title={t('live.recordings.failedTitle')}
            level={2}
            count={String(counts?.failed ?? failedItems.length)}
            countLabel={t('live.recordings.count', { count: counts?.failed ?? failedItems.length })}
          >
            {failedList}
            {more(failed)}
          </DisclosureGroup>
        )}

        {choosing && (
          <BulkBar
            label={t('live.recordings.bulkLabel')}
            count={
              chosen.size > 0
                ? t('live.recordings.chosen', {
                    count: chosen.size,
                    size: gb(chosenBytes, language),
                  })
                : undefined
            }
            actions={[{ id: 'delete', label: t('live.recordings.delete.confirm') }]}
            onAction={() =>
              remove.ask({ kind: 'many', ids: [...chosen.keys()], bytes: chosenBytes })
            }
            menuLabel={t('live.recordings.bulkMenu')}
            clearLabel={t('live.recordings.chooseClear')}
            onClear={() => setChosen(new Map())}
          />
        )}
        {manual.dialog}
        {remove.dialog}
      </main>
    </SpatialPage>
  );
}
