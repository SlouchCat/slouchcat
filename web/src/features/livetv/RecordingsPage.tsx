import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type InfiniteData,
  type UseInfiniteQueryResult,
} from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useBackFocus } from '@/features/catalog/useBackFocus';
import { PageRetry } from '@/features/discover/ItemGrid';
import discover from '@/features/discover/Discover.module.css';
import { intlLocale } from '@/i18n';
import { invalidateAfterChange } from '@/lib/queryRefresh';
import { useBackKeys } from '@/lib/useBackKeys';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import { useSearchText } from '@/lib/useSearchText';
import {
  Button,
  ChoiceChips,
  Notice,
  SearchField,
  Skeleton,
  SpatialButtonLink,
  SpatialTextLink,
  SpatialGroup,
  SpatialPage,
  setSpatialFocus,
  useNearEnd,
} from '@/ui';
import { OutcomeRegions } from './OutcomeRegions';
import {
  deleteLiveRecordingRule,
  liveKey,
  liveRecordingRulesQuery,
  liveRecordingStorageQuery,
  liveRecordingsQuery,
  liveTvChannelsQuery,
  stopLiveRecording,
  type LiveRecording,
  type LiveRecordingList,
  type LiveRecordingRule,
  type LiveRecordingsFilter,
} from './queries';
import type { RecordOutcome } from './RecordDialog';
import { RecordingCard } from './RecordingCard';
import {
  RuleRow,
  RunningCard,
  StorageBlock,
  UpcomingRow,
  ruleRowKey,
  runningCardKey,
  upcomingRowKey,
  type Logos,
} from './RecordingsArea';
import {
  RECORDINGS_MEDIA,
  RECORDINGS_VIEWS,
  type RecordingsMedia,
  type RecordingsParams,
} from './recordingsParams';
import { nextUpcoming, recordingProblem, recordingTitle } from './recordingText';
import { useProgrammeClock } from './useProgrammeClock';
import { useRecordingsRefresh } from './useRecordingsRefresh';
import styles from './Recordings.module.css';

const PlannedDialog = lazy(() =>
  import('./PlannedDialog').then((module) => ({ default: module.PlannedDialog })),
);
const StopRecordingDialog = lazy(() =>
  import('./StopRecordingDialog').then((module) => ({ default: module.StopRecordingDialog })),
);
const DeleteRuleDialog = lazy(() =>
  import('./DeleteRuleDialog').then((module) => ({ default: module.DeleteRuleDialog })),
);

const route = getRouteApi('/_authed/_active/_chrome/tv/recordings');

/** The focus key of the way back to «Fernsehen» above the title. */
const RECORDINGS_BACK_KEY = 'recordings-back';
/** Prefix of the tabs' focus keys; each tab gets `<prefix>-<part>`. */
const RECORDINGS_TABS_KEY = 'recordings-tabs';
/** Prefix of the filter chips of «Fertig». */
const RECORDINGS_MEDIA_KEY = 'recordings-media';
const RECORDINGS_SEARCH_KEY = 'recordings-search';
/** The grid of «Fertig»; its cards are `rec-card-<id>` (useBackFocus returns to the one left from). */
const RECORDINGS_GRID_KEY = 'recordings-grid';
const RECORDING_CARD_PREFIX = 'rec-card';
const recordingCardKey = (id: string) => `${RECORDING_CARD_PREFIX}-${id}`;

/** The four parts in the order of the tabs (concept 32, 14.4). */
const PARTS = ['library', ...RECORDINGS_VIEWS] as const;
type Part = (typeof PARTS)[number];

/** The sentence of an empty part that says how a first one comes about. */
const EMPTY_BODY: Partial<
  Record<Part, 'liveTv.recordings.empty.library.body' | 'liveTv.recordings.empty.rules.body'>
> = {
  library: 'liveTv.recordings.empty.library.body',
  rules: 'liveTv.recordings.empty.rules.body',
};

/** The shortest search the server takes (listLiveRecordings `q`, V-4). */
const Q_MIN = 2;
/** Quiet time after the last key before the address (and the request) follows the field. */
const SEARCH_SETTLE_MS = 300;

type RecordingsQuery = UseInfiniteQueryResult<InfiniteData<LiveRecordingList>>;

/** A recording that is on its way to be cancelled or stopped, and where the focus goes then. */
interface StopRequest {
  recording: LiveRecording;
  /** The focus key after it went: a neighbour row, else the tabs. */
  next: string;
}

/** The neighbour after `index` in `keys` (the next, else the one before), else the tabs. */
const neighbourKey = (keys: readonly string[], index: number, part: Part) =>
  keys[index + 1] ?? keys[index - 1] ?? `${RECORDINGS_TABS_KEY}-${part}`;

/**
 * «Aufnahmen» (concept 32, 14.4) under «Fernsehen»: the recordings of the account in four parts,
 * «Fertig», «Läuft gerade», «Geplant» and «Serienregeln», each tab with its number (`total` of the
 * view, the length of the rule list). Above the tabs the path «Fernsehen › Aufnahmen» and the
 * storage of the account; «Fertig» has the filters «Alle», «Filme», «Serien», «Sendungen» and the
 * search (E-M3, V-3, V-4). The part, the kind and the search live in the address. «Fertig» is a grid
 * of cards (N-3, E-M8), «Läuft gerade» the cards of the area with «Beenden», «Geplant» its rows
 * (waiting first) with the menu «…», «Serienregeln» the rules with «Serienregel löschen». The
 * lists load as they scroll. What is listed and who may change it is the server's answer (9.2,
 * 9.3, rule 12): 404 means TV is not allowed; an empty part says so in a sentence. A card opens
 * the page of its recording or of its series (B5).
 */
export function RecordingsPage() {
  const { t, i18n } = useTranslation();
  useDocumentTitle(t('liveTv.recordings.title'));
  const goBack = useGoBack(paths.tv());
  useBackKeys(goBack);
  const queryClient = useQueryClient();
  const now = useProgrammeClock();
  const params = route.useSearch();
  const navigate = route.useNavigate();
  const part: Part = params.view ?? 'library';

  // The search of «Fertig»: the field answers at once, the address follows (useSearchText). A
  // search that settles after another tab was chosen (within its delay) changes nothing: filter and
  // search belong to «Fertig» alone, and the chosen tab stays (code review W-2).
  const updateLibrary = (change: Pick<RecordingsParams, 'media' | 'q'>) =>
    void navigate({
      search: (previous: RecordingsParams): RecordingsParams => {
        if (previous.view) return previous;
        const next = { media: previous.media, q: previous.q, ...change };
        return {
          ...(next.media ? { media: next.media } : {}),
          ...(next.q ? { q: next.q } : {}),
        };
      },
      replace: true,
    });
  const [text, setText] = useSearchText(
    params.q,
    (q) => {
      if (part === 'library') updateLibrary({ q });
    },
    {
      delay: SEARCH_SETTLE_MS,
    },
  );
  // Field and address agree at all times: outside «Fertig» the address has no search, so the field
  // drops a text it still held (one typed within the delay before another tab; N-1). Adjusted
  // while rendering, which also cancels the pending commit of that text.
  if (part !== 'library' && text !== '') setText('');

  // The narrowed list of «Fertig»; a search of one character is no search yet (V-4).
  const filter: LiveRecordingsFilter = {
    ...(params.media ? { media: params.media } : {}),
    ...(params.q && params.q.length >= Q_MIN ? { q: params.q } : {}),
  };
  const narrowed = filter.media !== undefined || filter.q !== undefined;

  // Every tab counts its whole part, so all four lists ask for their first page.
  const library = useInfiniteQuery(liveRecordingsQuery('library'));
  const running = useInfiniteQuery(liveRecordingsQuery('running'));
  const upcoming = useInfiniteQuery(liveRecordingsQuery('upcoming'));
  const rules = useQuery(liveRecordingRulesQuery);
  const filtered = useInfiniteQuery({
    ...liveRecordingsQuery('library', filter),
    enabled: part === 'library' && narrowed,
  });
  const storage = useQuery(liveRecordingStorageQuery);
  const channels = useQuery(liveTvChannelsQuery);
  const logos: Logos = useMemo(
    () => new Map((channels.data?.channels ?? []).map((channel) => [channel.id, channel])),
    [channels.data],
  );
  useRecordingsRefresh(
    running.data?.pages[0]?.items,
    upcoming.data?.pages[0]?.items,
    Math.max(running.dataUpdatedAt, upcoming.dataUpdatedAt),
  );

  const numbers = new Intl.NumberFormat(intlLocale(i18n.language));
  const counts: Record<Part, number | undefined> = {
    library: library.data?.pages[0]?.total,
    running: running.data?.pages[0]?.total,
    upcoming: upcoming.data?.pages[0]?.total,
    rules: rules.data?.items.length,
  };

  const lists: Record<Exclude<Part, 'rules'>, RecordingsQuery> = {
    library: narrowed ? filtered : library,
    running,
    upcoming,
  };
  const list = part === 'rules' ? undefined : lists[part];
  const shown = list ?? rules;
  const total = list ? list.data?.pages[0]?.total : counts.rules;
  const listData = list?.data;
  const items = useMemo(() => listData?.pages.flatMap((entry) => entry.items) ?? [], [listData]);
  const upcomingItems = useMemo(
    () => (part === 'upcoming' ? nextUpcoming(items, items.length) : []),
    [items, part],
  );
  const ruleItems = rules.data?.items ?? [];
  // The next page once the end of the list comes near (concept 18 C-3; the cursor of the view).
  const [end, near] = useNearEnd();
  const hasNext = list?.hasNextPage ?? false;
  const nextBusy = list?.isFetchingNextPage ?? false;
  const nextFailed = list?.isFetchNextPageError ?? false;
  const fetchNext = list?.fetchNextPage;
  const pageCount = list?.data?.pages.length;
  useEffect(() => {
    if (near && hasNext && !nextBusy && !nextFailed) void fetchNext?.();
  }, [near, hasNext, nextBusy, nextFailed, fetchNext, pageCount]);
  // Back from the page of a recording or a series: the focus on the card it was opened from.
  useBackFocus(
    RECORDING_CARD_PREFIX,
    part === 'library' ? items.map((entry) => recordingCardKey(entry.id)) : [],
  );
  const emptyBody = EMPTY_BODY[part];
  const notAllowed = [library, running, upcoming, rules].some((query) =>
    isApiError(query.error, 404),
  );

  const [outcome, setOutcome] = useState<RecordOutcome | null>(null);
  const [plannedFor, setPlannedFor] = useState<LiveRecording | null>(null);
  const [stopFor, setStopFor] = useState<LiveRecording | null>(null);
  const [ruleFor, setRuleFor] = useState<LiveRecordingRule | null>(null);

  // A change is stored: the message, the focus on the neighbour, the lists read anew behind it.
  const changed = (text: string, next: string) => {
    setOutcome({ tone: 'info', text });
    setSpatialFocus(next);
    void invalidateAfterChange(queryClient, { queryKey: liveKey });
  };
  const stop = useMutation({
    mutationFn: ({ recording }: StopRequest) => stopLiveRecording(recording.id),
    onSuccess: (_result, { recording, next }) => {
      const key =
        recording.state === 'recording'
          ? 'liveTv.recordings.done.stopped'
          : recording.kind === 'series'
            ? 'liveTv.recordings.done.cancelledRule'
            : 'liveTv.recordings.done.removed';
      changed(t(key), next);
    },
    onError: (error) =>
      setOutcome({ tone: 'danger', text: recordingProblem(t, error, 'recording') }),
  });
  const removeRule = useMutation({
    mutationFn: ({ rule }: { rule: LiveRecordingRule; next: string }) =>
      deleteLiveRecordingRule(rule.id),
    onSuccess: (_result, { next }) => changed(t('liveTv.recordings.done.ruleDeleted'), next),
    onError: (error) => setOutcome({ tone: 'danger', text: recordingProblem(t, error, 'rule') }),
  });
  const stopping = stop.isPending ? stop.variables.recording.id : null;

  const upcomingKeys = upcomingItems.map((entry) => upcomingRowKey(entry.id));
  const runningKeys =
    part === 'running'
      ? items.filter((entry) => entry.canEdit).map((entry) => runningCardKey(entry.id))
      : [];
  const ruleKeys = ruleItems.filter((rule) => rule.canEdit).map((rule) => ruleRowKey(rule.id));
  const cancel = (recording: LiveRecording) => {
    if (stopping === recording.id) return;
    const index = upcomingItems.findIndex((entry) => entry.id === recording.id);
    stop.mutate({ recording, next: neighbourKey(upcomingKeys, index, part) });
  };

  const select = (value: string) => {
    setOutcome(null);
    void navigate({
      search: (): RecordingsParams =>
        RECORDINGS_VIEWS.some((view) => view === value)
          ? { view: value as (typeof RECORDINGS_VIEWS)[number] }
          : {},
      replace: true,
    });
  };
  const channelOf = (recording: LiveRecording) =>
    recording.channelId === undefined ? undefined : logos.get(recording.channelId);

  let body = null;
  if (part === 'library') {
    body = (
      <SpatialGroup
        as="ul"
        focusKey={RECORDINGS_GRID_KEY}
        className={`${styles.cardList} ${styles.pageGrid}`}
        aria-label={t('liveTv.recordings.tabs.library')}
      >
        {items.map((recording) => (
          <li key={recording.id}>
            <RecordingCard
              recording={recording}
              channel={channelOf(recording)}
              focusKey={recordingCardKey(recording.id)}
            />
          </li>
        ))}
      </SpatialGroup>
    );
  } else if (part === 'running') {
    body = (
      <div className={styles.pageRunning}>
        {items.map((recording) => (
          <RunningCard
            key={recording.id}
            focusKey={runningCardKey(recording.id)}
            recording={recording}
            now={now}
            stopping={stopping === recording.id}
            onStop={(chosen) => {
              setOutcome(null);
              setStopFor(chosen);
            }}
          />
        ))}
      </div>
    );
  } else if (part === 'upcoming') {
    body = (
      <ul className={`${styles.rows} ${styles.pageRows}`}>
        {upcomingItems.map((recording) => (
          <UpcomingRow
            key={recording.id}
            recording={recording}
            now={now}
            logos={logos}
            onMenu={(chosen) => {
              setOutcome(null);
              setPlannedFor(chosen);
            }}
          />
        ))}
      </ul>
    );
  } else {
    body = (
      <ul className={`${styles.rows} ${styles.pageRows}`}>
        {ruleItems.map((rule) => (
          <RuleRow
            key={rule.id}
            rule={rule}
            now={now}
            logos={logos}
            full
            onDelete={(chosen) => {
              setOutcome(null);
              setRuleFor(chosen);
            }}
          />
        ))}
      </ul>
    );
  }

  const mediaLabel = (entry: RecordingsMedia | 'all') => t(`liveTv.recordings.page.media.${entry}`);

  return (
    <SpatialPage defaultFocusKey={RECORDINGS_BACK_KEY}>
      <main className={`${discover.page} ${styles.page}`} aria-busy={shown.isPending || undefined}>
        <div className={discover.head}>
          {/* The path «Fernsehen › Aufnahmen» (14.2, H7) in one line; its first step leads back. */}
          <nav aria-label={t('liveTv.recordings.page.path')}>
            <ol className={styles.path}>
              <li>
                <SpatialTextLink focusKey={RECORDINGS_BACK_KEY} href={paths.tv()}>
                  {t('liveTv.title')}
                </SpatialTextLink>
                <span aria-hidden="true">›</span>
              </li>
              <li aria-current="page">{t('liveTv.recordings.title')}</li>
            </ol>
          </nav>
          <h1 className={discover.title}>{t('liveTv.recordings.title')}</h1>
          <p className={discover.overview}>{t('liveTv.recordings.overview')}</p>
          <SpatialGroup className={discover.actions}>
            <SpatialButtonLink variant="secondary" icon="grid" href={paths.tvGuide()}>
              {t('liveTv.guide')}
            </SpatialButtonLink>
          </SpatialGroup>
        </div>

        {/* The storage of the account: its own block of the column, as wide as tabs and grid (W-1). */}
        {storage.data && storage.data.state !== 'unset' && (
          <div className={styles.pageStorage}>
            <StorageBlock storage={storage.data} />
          </div>
        )}

        {/* The live regions sit in one block with the tabs: empty they add no gap of the page (W-2);
          a message keeps its own space below. */}
        <div className={styles.pageTabs}>
          <OutcomeRegions outcome={outcome} />
          {notAllowed || (
            <ChoiceChips
              variant="tabs"
              label={t('liveTv.recordings.tabs.label')}
              focusKey={RECORDINGS_TABS_KEY}
              value={part}
              onChange={select}
              options={PARTS.map((entry) => {
                const count = counts[entry];
                return {
                  value: entry,
                  label: t(`liveTv.recordings.tabs.${entry}`),
                  ...(count === undefined ? {} : { count: numbers.format(count) }),
                };
              })}
            />
          )}
        </div>

        {notAllowed ? (
          <Notice title={t('liveTv.notAllowed')} />
        ) : (
          <>
            {/* Filter and search; a library that is empty without them has nothing to narrow. */}
            {part === 'library' && !(total === 0 && !narrowed) && (
              <section className={styles.filters} aria-label={t('liveTv.recordings.page.filters')}>
                <ChoiceChips
                  label={t('liveTv.recordings.page.filterLabel')}
                  focusKey={RECORDINGS_MEDIA_KEY}
                  value={params.media ?? 'all'}
                  onChange={(value) =>
                    updateLibrary({
                      media: RECORDINGS_MEDIA.find((entry) => entry === value),
                    })
                  }
                  options={(['all', ...RECORDINGS_MEDIA] as const).map((entry) => ({
                    value: entry,
                    label: mediaLabel(entry),
                  }))}
                />
                <SearchField
                  label={t('liveTv.recordings.page.search')}
                  placeholder={t('liveTv.recordings.page.search')}
                  focusKey={RECORDINGS_SEARCH_KEY}
                  value={text}
                  onChange={setText}
                  // One character is no search yet (V-4): the field says so.
                  description={
                    text.trim().length === 1 ? t('liveTv.recordings.page.searchHint') : ''
                  }
                />
              </section>
            )}

            {shown.isPending && <Skeleton shape="block" />}
            {shown.isError && shown.data === undefined && (
              <Notice
                tone="danger"
                title={problemMessage(t, shown.error)}
                actions={
                  <Button icon="refresh" onPress={() => void shown.refetch()}>
                    {t('common.retry')}
                  </Button>
                }
              />
            )}
            {total !== undefined && total > 0 && body}
            {nextFailed && <PageRetry onRetry={() => void fetchNext?.()} />}
            {hasNext && !nextFailed && <div ref={end} aria-hidden="true" />}
            {total === 0 &&
              (part === 'library' && narrowed ? (
                <Notice title={t('liveTv.recordings.emptyFilter')} />
              ) : emptyBody ? (
                <Notice title={t(`liveTv.recordings.empty.${part}.title`)}>{t(emptyBody)}</Notice>
              ) : (
                <Notice title={t(`liveTv.recordings.empty.${part}.title`)} />
              ))}
          </>
        )}

        {plannedFor && (
          <Suspense fallback={null}>
            <PlannedDialog
              recording={plannedFor}
              channel={channelOf(plannedFor)}
              now={now}
              onRemove={() => cancel(plannedFor)}
              onClose={() => setPlannedFor(null)}
            />
          </Suspense>
        )}
        {stopFor && (
          <Suspense fallback={null}>
            <StopRecordingDialog
              title={recordingTitle(stopFor)}
              running={stopFor.state === 'recording'}
              onConfirm={() => {
                if (stopping === stopFor.id) return;
                // The focus goes to the neighbour card (H-6); planned ones go to their row's.
                const keys = stopFor.state === 'recording' ? runningKeys : upcomingKeys;
                const own =
                  stopFor.state === 'recording'
                    ? runningCardKey(stopFor.id)
                    : upcomingRowKey(stopFor.id);
                stop.mutate({
                  recording: stopFor,
                  next: neighbourKey(keys, keys.indexOf(own), part),
                });
              }}
              onClose={() => setStopFor(null)}
            />
          </Suspense>
        )}
        {ruleFor && (
          <Suspense fallback={null}>
            <DeleteRuleDialog
              title={ruleFor.title}
              onConfirm={() => {
                if (removeRule.isPending) return;
                const index = ruleKeys.indexOf(ruleRowKey(ruleFor.id));
                removeRule.mutate({ rule: ruleFor, next: neighbourKey(ruleKeys, index, part) });
              }}
              onClose={() => setRuleFor(null)}
            />
          </Suspense>
        )}
      </main>
    </SpatialPage>
  );
}
