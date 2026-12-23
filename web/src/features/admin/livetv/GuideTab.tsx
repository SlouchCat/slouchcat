import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
  type RefObject,
} from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { AppLink, Chip, Notice, ProgressBar, Skeleton, Text } from '@/ui';
import {
  AriaButton,
  BandPanel,
  DataTable,
  Form,
  FormDialog,
  RadioGroup,
  StatusStrip,
  TextField,
  afterDialogsClosed,
  afterRender,
  focusTitleIfLost,
  type DataColumn,
  type StatusMessage,
} from '@/ui/aria';
import own from './GuideTab.module.css';
import styles from './LiveTv.module.css';
import {
  EPG_SEARCH_MIN,
  liveEpgQuery,
  liveEpgSearchQuery,
  liveSourcesQuery,
  liveTvKeys,
  invalidateLiveTv,
  refreshLiveEpg,
  refreshLiveEpgSource,
  searchLiveAdminChannels,
  setLiveChannelEpg,
  type LiveAdminChannel,
  type LiveAdminChannelFilter,
  type LiveEpgCandidate,
  type LiveEpgChannelHit,
  type LiveEpgSource,
  type LiveEpgSuggestion,
} from './queries';
import { Underway } from './Underway';
import { useSettledText } from './useSettledText';

/**
 * After «Alle laden» the tab asks again this often, this long, for the new state; and this often
 * while a load of a source waits or runs (`LiveEpgSource.load`).
 */
const WATCH_EVERY_MS = 5_000;
const WATCH_FOR_MS = 60_000;

/** The suggestions shown on the page; the others are a link to «Alle Kanäle» away (mockup: 6). */
export const SUGGESTIONS_SHOWN = 6;

/** Whether a load that covers this programme source waits or runs. */
const isLoading = (source: LiveEpgSource) => source.load !== undefined;

/**
 * A load of one source refused because the source is gone (404) or is no programme source
 * (422 `validation_failed`, `sourceId`): removed or changed since the list was read.
 */
const isGone = (error: unknown) =>
  isApiError(error) && (error.code === 'not_found' || error.code === 'validation_failed');

/** The chip of the last fetch of a programme source. */
const fetchTone = {
  ok: 'success',
  unchanged: 'outline',
  refused: 'warning',
  failed: 'danger',
} as const satisfies Record<NonNullable<LiveEpgSource['lastFetch']>['result'], string>;

/** The states of programme data a tile leads to (`LiveAdminChannelFilter.guide`). */
type GuideState = NonNullable<LiveAdminChannelFilter['guide']>[number];

/**
 * «Alle Kanäle» with the filter of a tile: `?epg=` names the states of programme data, several by comma
 * (the page «Alle Kanäle» reads it into its filter «Programmdaten»).
 */
export const channelsWithGuide = (states: readonly GuideState[]) =>
  `${paths.adminTv}?tab=sender&epg=${states.join(',')}`;

/** «Alle Kanäle» narrowed to the channels new in the offer since `since` («Diese Kanäle zeigen»). */
export const channelsAddedSince = (since: string) =>
  `${paths.adminTv}?tab=sender&addedSince=${encodeURIComponent(since)}`;

/**
 * The first channels without programme data (as many as the suggestions shown); all of them are a
 * link to «Alle Kanäle» away (`?epg=none`), so the band never pages through the whole offer.
 */
export const unmappedQuery = {
  queryKey: [...liveTvKeys.all, 'channels', 'search', 'guide', 'none', 'first'],
  queryFn: ({ signal }: { signal: AbortSignal }) =>
    searchLiveAdminChannels(
      { filter: { guide: ['none'] }, offset: 0, limit: SUGGESTIONS_SHOWN },
      signal,
    ),
};

/** A channel of the programme data to map to: a candidate or a hit of the search. */
type Target = Pick<LiveEpgCandidate, 'epgSourceId' | 'epgChannelId' | 'name'>;

/**
 * A decision on a channel: a target, or null for «Keine». A suggestion stands in the work list; a
 * channel without programme data in the list below it (`unmapped`) has no candidates.
 */
interface Decision {
  suggestion: LiveEpgSuggestion;
  target: Target | null;
  list: 'suggestions' | 'unmapped';
}

/** A channel without programme data as a suggestion without candidates, for the same dialog. */
const asSuggestion = (channel: LiveAdminChannel): LiveEpgSuggestion => ({
  channelId: channel.id,
  channelName: channel.ownName ?? channel.name,
  number: channel.number,
  candidates: [],
});

interface GuideTabProps {
  /** The page's h1: it takes the focus when its control went (a decided suggestion, ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** «Programmquelle hinzufügen»: the page's dialog of a new source (address or list file). */
  onAdd: () => void;
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
}

/**
 * «Programmdaten» (concept 31, 11.6, 13 and package 14, mockup «Programmdaten»): «Unterwegs» on top;
 * the tiles Zugeordnet (aus Kennung · aus Namen · von Hand), Veraltet, Mit Vorschlag, Keine and Wird
 * geladen, each a link into «Alle Kanäle» with that filter (`?epg=`); every count comes from the server
 * and counts only the offer. The programme sources each load alone with their state in the row
 * (Wartet …, Lädt … with the percentage while the size is known, Geladen, Fehlgeschlagen with the
 * reason and «Nochmals laden»); «Alle laden» has the server load them one after the other. Below,
 * collapsed with their counts in the head: the suggestions (the first six with «Bestätigen»,
 * «Anderer …» and «Keine»; all of them in «Alle Kanäle») and the channels without programme data (the
 * first six with «Zuordnen …»; all of them in «Alle Kanäle»), each list one stop in the Tab order. A refusal stands where it happened until closed. The client
 * suggests nothing itself; a mapping is what the server stores.
 */
export function GuideTab({ titleRef, onAdd, onMessage }: GuideTabProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const count = new Intl.NumberFormat(locale);
  const moment = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' });
  const clock = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' });
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [watchUntil, setWatchUntil] = useState(0);
  const epg = useQuery({
    ...liveEpgQuery,
    refetchInterval: (query) =>
      Date.now() < watchUntil || query.state.data?.sources.some(isLoading) ? WATCH_EVERY_MS : false,
  });
  // A load that ended brings new channels and programmes: the counts, the suggestions and the
  // channels without programme data are asked again.
  const loading = useRef<ReadonlySet<number>>(new Set());
  useEffect(() => {
    if (!epg.data) return;
    const now = new Set(epg.data.sources.filter(isLoading).map((source) => source.id));
    const ended = [...loading.current].some((id) => !now.has(id));
    loading.current = now;
    if (ended) void invalidateLiveTv(queryClient);
  }, [epg.data, queryClient]);
  // The state of a source and its problem class come with the sources; without them the table
  // still stands.
  const sources = useQuery(liveSourcesQuery);
  const sourceById = new Map((sources.data ?? []).map((source) => [source.id, source]));

  // The first channels without programme data: read only while their band is open.
  const [unmappedOpen, setUnmappedOpen] = useState(false);
  const unmappedList = useQuery({ ...unmappedQuery, enabled: unmappedOpen });
  const unmappedRows = useMemo(
    () => (unmappedList.data?.channels ?? []).map(asSuggestion),
    [unmappedList.data],
  );

  const [other, setOther] = useState<{
    suggestion: LiveEpgSuggestion;
    list: Decision['list'];
  } | null>(null);
  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  const worklist = useRef<HTMLDivElement>(null);
  const unmappedTable = useRef<HTMLDivElement>(null);

  const refresh = useMutation({
    mutationFn: refreshLiveEpg,
    onSuccess: async () => {
      onMessage(t('admin.tv.guidePage.said.all'));
      setWatchUntil(Date.now() + WATCH_FOR_MS);
      await invalidateLiveTv(queryClient);
    },
  });

  const refreshOne = useMutation({
    mutationFn: (source: LiveEpgSource) => refreshLiveEpgSource(source.id),
    onSuccess: async (_started, source) => {
      const busy = (epg.data?.sources ?? []).some(
        (entry) => entry.id !== source.id && entry.load === 'running',
      );
      onMessage(
        t(busy ? 'admin.tv.guidePage.said.queued' : 'admin.tv.guidePage.said.loading', {
          name: source.name,
        }),
      );
      await invalidateLiveTv(queryClient);
    },
    // A source removed or changed meanwhile: the list shows what the server has now.
    onError: (error) => {
      if (isGone(error)) void invalidateLiveTv(queryClient);
    },
  });
  const refreshOneFailure = refreshOne.error
    ? isGone(refreshOne.error)
      ? t('admin.tv.guide.refreshOneGone', { name: refreshOne.variables?.name ?? '' })
      : problemMessage(t, refreshOne.error)
    : null;

  const decide = useMutation({
    mutationFn: ({ suggestion, target }: Decision) =>
      setLiveChannelEpg(suggestion.channelId, target),
    onSuccess: async (_channel, { suggestion, target, list }) => {
      const rowsBefore = list === 'suggestions' ? (epg.data?.suggestions ?? []) : unmappedRows;
      const place = rowsBefore.findIndex((entry) => entry?.channelId === suggestion.channelId);
      onMessage(
        target
          ? t('admin.tv.guide.mapped', { channel: suggestion.channelName, name: target.name })
          : t('admin.tv.guide.unmapped', { channel: suggestion.channelName }),
      );
      await invalidateLiveTv(queryClient);
      // The decided row leaves its list, and its buttons with it: the focus goes to the first
      // button of the row now in its place (the next channel), else to the title.
      const signal = unmounted.current?.signal;
      await afterDialogsClosed(signal);
      await afterRender(signal);
      if (signal?.aborted) return;
      const container = list === 'suggestions' ? worklist.current : unmappedTable.current;
      const rows = container?.querySelectorAll('tbody tr[data-row-key]');
      const next = rows && rows.length > 0 ? rows[Math.min(place, rows.length - 1)] : undefined;
      const button = next?.querySelector('button');
      if (button) button.focus();
      else focusTitleIfLost(titleRef);
    },
  });
  /** The decision under way for this suggestion: the target, null for «Keine», or undefined. */
  const deciding = (suggestion: LiveEpgSuggestion) =>
    decide.isPending && decide.variables.suggestion.channelId === suggestion.channelId
      ? decide.variables.target
      : undefined;

  /** «Jetzt: Tagesschau, 20:00 – 20:15» of a candidate or a hit; «Keine Angabe» without one. */
  const evidence = (candidate: Pick<LiveEpgCandidate, 'now'>) =>
    candidate.now
      ? t('admin.tv.guide.running', {
          title: candidate.now.title,
          start: clock.format(new Date(candidate.now.start)),
          end: clock.format(new Date(candidate.now.end)),
        })
      : t('liveTv.noInfo');

  /** «Schliessen» of a refusal: it goes, and the focus stays on the control that was refused. */
  const closeButton = (reset: () => void) => (
    <AriaButton variant="secondary" size="sm" onPress={reset}>
      {t('common.close')}
    </AriaButton>
  );

  /** The state of a programme source as the server reports it (the mockup's column «Zustand»). */
  const stateOf = (row: LiveEpgSource) => {
    const problem = sourceById.get(row.id)?.problem;
    if (row.load === 'running') {
      const percent = row.progress === undefined ? undefined : Math.round(row.progress * 100);
      const text =
        percent === undefined
          ? t('admin.tv.guide.load.running')
          : t('admin.tv.guidePage.state.running', { percent });
      return (
        <span className={own.loading}>
          {percent !== undefined && <ProgressBar value={percent} label={text} />}
          <span>{text}</span>
        </span>
      );
    }
    if (row.load === 'queued') return <span>{t('admin.tv.guidePage.state.queued')}</span>;
    if (!row.lastFetch) {
      return <span className={styles.problem}>{t('admin.tv.guidePage.state.never')}</span>;
    }
    // Why the last load failed (13.2); absent after a restart until the next load.
    const failure = row.lastFetch.result === 'failed' ? row.lastFetch.problem : undefined;
    return (
      <span className={styles.state}>
        <Chip tone={fetchTone[row.lastFetch.result]}>
          {t(`admin.tv.guide.fetch.${row.lastFetch.result}`)}
        </Chip>
        <span className={styles.problem}>
          {failure && `${t(`admin.tv.guide.problems.${failure}`)} · `}
          {moment.format(new Date(row.lastFetch.at))}
        </span>
        {problem && <span className={styles.problem}>{t(`admin.tv.problems.${problem}`)}</span>}
      </span>
    );
  };

  /** The button of a programme source: «Laden», «Nochmals laden», or its load under way. */
  const actionOf = (row: LiveEpgSource) => {
    const starting = refreshOne.isPending && refreshOne.variables.id === row.id;
    const busy = row.load !== undefined || starting;
    const failed = row.lastFetch?.result === 'failed';
    const never = row.lastFetch === undefined;
    // One button through every state: it keeps its place, its name and the focus, and takes no
    // press while a load waits or runs (the server queues nothing twice).
    return (
      <AriaButton
        variant={never && !busy ? 'primary' : 'secondary'}
        size="sm"
        aria-label={t(
          failed
            ? 'admin.tv.guidePage.actions.retryLabel'
            : never
              ? 'admin.tv.guidePage.actions.loadLabel'
              : 'admin.tv.guidePage.actions.loadNowLabel',
          { name: row.name },
        )}
        isPending={busy}
        onPress={() => refreshOne.mutate(row)}
      >
        {row.load === 'running'
          ? t('admin.tv.guidePage.actions.loading')
          : busy
            ? t('admin.tv.guidePage.actions.waiting')
            : failed
              ? t('admin.tv.guidePage.actions.retry')
              : t('admin.tv.guidePage.actions.load')}
      </AriaButton>
    );
  };

  // Every column has a length: on a narrow screen the table scrolls sideways in its frame
  // instead of squeezing the name to a letter per line (DataTable, `layout="fixed"`).
  const sourceColumns: DataColumn<LiveEpgSource>[] = [
    {
      key: 'name',
      width: '14rem',
      header: t('admin.tv.columns.name'),
      rowHeader: true,
      cell: (row) => {
        const parent = row.derivedFrom !== undefined ? sourceById.get(row.derivedFrom) : undefined;
        const origin = sourceById.get(row.id)?.origin;
        return (
          <span className={styles.kindCell}>
            <span>{row.name}</span>
            {row.derivedFrom !== undefined ? (
              <span className={styles.problem}>
                {t('admin.tv.guide.derived', { name: parent?.name ?? '' })}
              </span>
            ) : (
              origin && <span className={styles.origin}>{origin}</span>
            )}
          </span>
        );
      },
    },
    {
      key: 'channels',
      width: '6rem',
      align: 'end',
      header: t('admin.tv.guide.columns.channels'),
      cell: (row) => count.format(row.channels),
    },
    {
      key: 'programmes',
      width: '7rem',
      align: 'end',
      header: t('admin.tv.guide.columns.programmes'),
      cell: (row) => count.format(row.programmes),
    },
    {
      key: 'state',
      width: '16rem',
      header: t('admin.tv.columns.state'),
      cell: (row) => (
        <span className={own.stateCell}>
          {stateOf(row)}
          {refreshOneFailure && refreshOne.variables?.id === row.id && (
            <Notice
              tone="danger"
              title={refreshOneFailure}
              actions={closeButton(() => refreshOne.reset())}
            />
          )}
        </span>
      ),
    },
    {
      key: 'actions',
      width: '9rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: actionOf,
    },
  ];

  const numberColumn: DataColumn<LiveEpgSuggestion> = {
    key: 'number',
    width: '5rem',
    align: 'end',
    header: t('admin.tv.channels.columns.number'),
    cell: (row) => row.number,
  };
  const channelColumn: DataColumn<LiveEpgSuggestion> = {
    key: 'channel',
    header: t('admin.tv.guide.columns.channel'),
    rowHeader: true,
    cell: (row) => row.channelName,
  };
  const suggestionColumns: DataColumn<LiveEpgSuggestion>[] = [
    numberColumn,
    channelColumn,
    {
      key: 'candidate',
      width: '34%',
      header: t('admin.tv.guide.columns.candidate'),
      cell: (row) => {
        const best = row.candidates[0];
        if (!best) return null;
        return (
          <span className={styles.kindCell}>
            <span>{t('admin.tv.guidePage.suggestions.suggestion', { name: best.name })}</span>
            <span className={styles.problem}>{evidence(best)}</span>
          </span>
        );
      },
    },
    {
      key: 'actions',
      width: '22rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (row) => {
        const best = row.candidates[0];
        const pending = deciding(row);
        return (
          <span className={styles.actions}>
            {best && (
              <AriaButton
                variant="ghost"
                size="sm"
                aria-label={t('admin.tv.guidePage.suggestions.confirmLabel', {
                  channel: row.channelName,
                })}
                isPending={pending !== undefined && pending !== null}
                onPress={() =>
                  decide.mutate({ suggestion: row, target: best, list: 'suggestions' })
                }
              >
                {t('admin.tv.guide.confirm')}
              </AriaButton>
            )}
            <AriaButton
              variant="ghost"
              size="sm"
              aria-label={t('admin.tv.guidePage.suggestions.otherLabel', {
                channel: row.channelName,
              })}
              onPress={() => setOther({ suggestion: row, list: 'suggestions' })}
            >
              {t('admin.tv.guide.other')}
            </AriaButton>
            <AriaButton
              variant="ghost"
              size="sm"
              aria-label={t('admin.tv.guide.noneLabel', { channel: row.channelName })}
              isPending={pending === null}
              onPress={() => decide.mutate({ suggestion: row, target: null, list: 'suggestions' })}
            >
              {t('admin.tv.guide.none')}
            </AriaButton>
          </span>
        );
      },
    },
  ];

  const unmappedColumns: DataColumn<LiveEpgSuggestion>[] = [
    numberColumn,
    channelColumn,
    {
      key: 'actions',
      width: '10rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (row) => (
        <AriaButton
          variant="ghost"
          size="sm"
          aria-label={t('admin.tv.guide.assignLabel', { channel: row.channelName })}
          isPending={deciding(row) !== undefined}
          onPress={() => setOther({ suggestion: row, list: 'unmapped' })}
        >
          {t('admin.tv.guide.assign')}
        </AriaButton>
      ),
    },
  ];

  if (epg.isPending) return <Skeleton shape="block" />;
  if (epg.isError) return <Notice tone="danger" title={problemMessage(t, epg.error)} />;
  const { counts, suggestions } = epg.data;
  const guides = epg.data.sources;
  // `automatic` is already byId + byName (LiveEpgCounts): the tile adds the mappings by hand.
  const mapped = counts.byId + counts.byName + counts.manual;
  const open = counts.suggested + counts.stale;

  return (
    <div className={`${styles.tab} ${own.page}`}>
      <Underway onShow={(since) => void navigate({ href: channelsAddedSince(since) })} />
      <div className={own.tiles}>
        <StatusStrip
          label={t('admin.tv.guide.counts')}
          heading
          tiles={[
            {
              key: 'mapped',
              label: t('admin.tv.guidePage.tiles.mapped'),
              value: count.format(mapped),
              note: t('admin.tv.guidePage.tiles.mappedDetail', {
                byId: counts.byId,
                byName: counts.byName,
                manual: counts.manual,
              }),
              href: channelsWithGuide(['byId', 'byName', 'manual']),
              linkLabel: t('admin.tv.guidePage.tiles.labelDetail', {
                title: t('admin.tv.guidePage.tiles.mapped'),
                count: mapped,
                detail: t('admin.tv.guidePage.tiles.mappedDetail', {
                  byId: counts.byId,
                  byName: counts.byName,
                  manual: counts.manual,
                }),
              }),
            },
            {
              key: 'stale',
              label: t('admin.tv.guidePage.tiles.stale'),
              value: count.format(counts.stale),
              note: t('admin.tv.guidePage.tiles.staleDetail'),
              tone: counts.stale > 0 ? 'warning' : 'neutral',
              href: channelsWithGuide(['stale']),
              linkLabel: t('admin.tv.guidePage.tiles.labelDetail', {
                title: t('admin.tv.guidePage.tiles.stale'),
                count: counts.stale,
                detail: t('admin.tv.guidePage.tiles.staleDetail'),
              }),
            },
            {
              key: 'suggested',
              label: t('admin.tv.guidePage.tiles.suggested'),
              value: count.format(counts.suggested),
              tone: counts.suggested > 0 ? 'warning' : 'neutral',
              href: channelsWithGuide(['suggested']),
              linkLabel: t('admin.tv.guidePage.tiles.label', {
                title: t('admin.tv.guidePage.tiles.suggested'),
                count: counts.suggested,
              }),
            },
            {
              key: 'none',
              label: t('admin.tv.guidePage.tiles.none'),
              value: count.format(counts.none),
              href: channelsWithGuide(['none']),
              linkLabel: t('admin.tv.guidePage.tiles.label', {
                title: t('admin.tv.guidePage.tiles.none'),
                count: counts.none,
              }),
            },
            {
              key: 'loading',
              label: t('admin.tv.guidePage.tiles.loading'),
              value: count.format(counts.loading),
              href: channelsWithGuide(['loading']),
              linkLabel: t('admin.tv.guidePage.tiles.label', {
                title: t('admin.tv.guidePage.tiles.loading'),
                count: counts.loading,
              }),
            },
          ]}
        />
      </div>
      <Text tone="secondary">{t('admin.tv.guidePage.countedNote')}</Text>

      <BandPanel title={t('admin.tv.guide.sources')} icon="list">
        <div className={styles.toolbar}>
          <Text tone="secondary">{t('admin.tv.guidePage.sourcesNote')}</Text>
          <span className={styles.actions}>
            <AriaButton
              icon="refresh"
              isPending={refresh.isPending}
              isDisabled={guides.length === 0}
              onPress={() => refresh.mutate()}
            >
              {t('admin.tv.guidePage.loadAll')}
            </AriaButton>
            <AriaButton variant="primary" icon="plus" onPress={onAdd}>
              {t('admin.tv.guide.add')}
            </AriaButton>
          </span>
        </div>
        {refresh.error && (
          <Notice
            tone="danger"
            title={problemMessage(t, refresh.error)}
            actions={closeButton(() => refresh.reset())}
          />
        )}
        {guides.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.guide.noSources')}</Text>
        ) : (
          <div className={own.sourcesTable}>
            <DataTable
              caption={t('admin.tv.guide.sources')}
              columns={sourceColumns}
              rows={guides}
              rowKey={(row) => String(row.id)}
              layout="fixed"
            />
          </div>
        )}
      </BandPanel>

      <BandPanel
        title={t('admin.tv.guidePage.suggestions.title')}
        icon="check"
        collapsible
        meta={t('admin.tv.guidePage.suggestions.open', { count: open })}
      >
        {decide.error && (
          <Notice
            tone="danger"
            title={problemMessage(t, decide.error)}
            actions={closeButton(() => decide.reset())}
          />
        )}
        {suggestions.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.guide.noSuggestions')}</Text>
        ) : (
          <>
            <Text tone="secondary">{t('admin.tv.guidePage.suggestions.help')}</Text>
            <div ref={worklist}>
              <DataTable
                caption={t('admin.tv.guide.suggestions')}
                columns={suggestionColumns}
                rows={suggestions.slice(0, SUGGESTIONS_SHOWN)}
                rowKey={(row) => String(row.channelId)}
                layout="fixed"
                rowKeys
              />
            </div>
            {counts.suggested > SUGGESTIONS_SHOWN && (
              <AppLink className={own.link} href={channelsWithGuide(['suggested'])}>
                {t('admin.tv.guidePage.suggestions.showAll', { count: counts.suggested })}
              </AppLink>
            )}
          </>
        )}
      </BandPanel>

      <BandPanel
        title={t('admin.tv.guide.unmappedTitle')}
        icon="list"
        collapsible
        isExpanded={unmappedOpen}
        onExpandedChange={setUnmappedOpen}
        meta={t('admin.tv.channelList.count', { count: counts.none })}
      >
        {unmappedList.isError && (
          <Notice tone="danger" title={problemMessage(t, unmappedList.error)} />
        )}
        {unmappedOpen && unmappedList.isPending ? (
          <Skeleton shape="block" />
        ) : unmappedRows.length === 0 ? (
          !unmappedList.isError && <Text tone="secondary">{t('admin.tv.guide.noUnmapped')}</Text>
        ) : (
          <>
            <Text tone="secondary">{t('admin.tv.guide.unmappedHelp')}</Text>
            <div ref={unmappedTable}>
              <DataTable
                caption={t('admin.tv.guide.unmappedTitle')}
                columns={unmappedColumns}
                rows={unmappedRows}
                rowKey={(row) => String(row.channelId)}
                layout="fixed"
                rowKeys
              />
            </div>
            {(unmappedList.data?.matching ?? 0) > unmappedRows.length && (
              <AppLink className={own.link} href={channelsWithGuide(['none'])}>
                {t('admin.tv.guidePage.unmapped.showAll', {
                  count: unmappedList.data?.matching ?? 0,
                })}
              </AppLink>
            )}
          </>
        )}
      </BandPanel>

      {other && (
        <OtherDialog
          suggestion={other.suggestion}
          evidence={evidence}
          pending={decide.isPending}
          onClose={() => setOther(null)}
          onPick={(target) => {
            decide.mutate({ suggestion: other.suggestion, target, list: other.list });
            setOther(null);
          }}
        />
      )}
    </div>
  );
}

interface OtherDialogProps {
  suggestion: LiveEpgSuggestion;
  evidence: (candidate: Pick<LiveEpgCandidate, 'now'>) => string;
  pending: boolean;
  onClose: () => void;
  onPick: (target: Target) => void;
}

/** The key of a channel of the programme data among the radio buttons. */
const targetKey = (sourceId: number, channelId: string) => `${sourceId}:${channelId}`;
const candidateKey = (candidate: LiveEpgCandidate) =>
  targetKey(candidate.epgSourceId, candidate.epgChannelId);
const hitKey = (hit: LiveEpgChannelHit) => targetKey(hit.sourceId, hit.id);

/**
 * «Anderer …» and «Zuordnen …»: the candidates the server found for the channel, ordered by
 * similarity, and a search over every channel of the programme data (`searchLiveEpgChannels`,
 * from two characters on); each with what runs there now as the evidence (13.3 point 3). One
 * choice across both lists; «Übernehmen» stores it.
 */
function OtherDialog({ suggestion, evidence, pending, onClose, onPick }: OtherDialogProps) {
  const { t } = useTranslation();
  const [choice, setChoice] = useState(() => {
    const second = suggestion.candidates[1] ?? suggestion.candidates[0];
    return second ? candidateKey(second) : '';
  });
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  useSettledText(text, (typed) => setQ(typed.trim()));
  const search = useQuery(liveEpgSearchQuery(q));
  const searched = q.length >= EPG_SEARCH_MIN;
  const hits = searched ? (search.data ?? []) : [];

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const candidate = suggestion.candidates.find((entry) => candidateKey(entry) === choice);
    if (candidate) {
      onPick(candidate);
      return;
    }
    const hit = hits.find((entry) => hitKey(entry) === choice);
    if (hit) onPick({ epgSourceId: hit.sourceId, epgChannelId: hit.id, name: hit.name });
  };

  // The choice is one radio of one of the two groups; the other has none checked (and so a Tab
  // stop on its first radio).
  const inCandidates = suggestion.candidates.some((entry) => candidateKey(entry) === choice);
  const inHits = hits.some((entry) => hitKey(entry) === choice);

  let found: string | null = null;
  if (searched && search.isFetching && !search.data) found = t('admin.tv.guide.searching');
  else if (searched && search.isSuccess) {
    found =
      hits.length === 0
        ? t('admin.tv.guide.noHits')
        : t('admin.tv.guide.hitCount', { count: hits.length });
  }

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.guide.otherTitle', { channel: suggestion.channelName })}
    >
      <Form className={styles.form} onSubmit={onSubmit}>
        {suggestion.candidates.length > 0 && (
          <RadioGroup
            label={t('admin.tv.guide.candidates')}
            value={inCandidates ? choice : null}
            onChange={setChoice}
            options={suggestion.candidates.map((candidate) => ({
              value: candidateKey(candidate),
              label: `${candidate.name} · ${evidence(candidate)}`,
            }))}
          />
        )}
        <TextField
          label={t('admin.tv.guide.searchLabel')}
          description={t('admin.tv.guide.searchHelp')}
          value={text}
          onChange={setText}
          autoComplete="off"
          spellCheck="false"
          maxLength={100}
        />
        <p className={styles.problem} aria-live="polite">
          {found}
        </p>
        {search.isError && searched && (
          <Notice tone="danger">{problemMessage(t, search.error)}</Notice>
        )}
        {hits.length > 0 && (
          <RadioGroup
            label={t('admin.tv.guide.hits')}
            orientation="vertical"
            value={inHits ? choice : null}
            onChange={setChoice}
            options={hits.map((hit) => ({
              value: hitKey(hit),
              label: t('admin.tv.guide.hit', {
                name: hit.name,
                source: hit.sourceName,
                evidence: evidence(hit),
              }),
            }))}
          />
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isPending={pending} isDisabled={!choice}>
            {t('admin.tv.guide.take')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}
