import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { Fragment, lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { BACK_KEY, DetailBody, DetailHeader, DetailPage } from '@/features/catalog/DetailHeader';
import itemStyles from '@/features/catalog/ItemPage.module.css';
import { useBackFocus } from '@/features/catalog/useBackFocus';
import { PageRetry } from '@/features/discover/ItemGrid';
import { intlLocale } from '@/i18n';
import { formatDate, formatRuntime } from '@/lib/format';
import { invalidateAfterChange } from '@/lib/queryRefresh';
import { useBackKeys } from '@/lib/useBackKeys';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  AppLink,
  Button,
  Chip,
  Notice,
  ProgressBar,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  setSpatialFocus,
  useNearEnd,
  useSpatialItem,
} from '@/ui';
import type { EpisodeAction } from './EpisodeMenu';
import { useStopRecording, type StopRequest } from './guideChoice';
import { OutcomeRegions } from './OutcomeRegions';
import { recordingPlayTarget } from './recordingPlayback';
import { GONE_KEY, RecordingNotice, RecordingSkeleton } from './RecordingMessages';
import { useRecordingsRefresh } from './useRecordingsRefresh';
import { RECORDING_STATE_TONE, recordingEpisodeNumbers } from './recordingState';
import {
  deleteLiveRecording,
  liveKey,
  liveRecordingImages,
  liveRecordingImageUrl,
  liveRecordingRulesQuery,
  liveRecordingsQuery,
  liveTvChannelsQuery,
  type LiveRecording,
} from './queries';
import { StandIn } from './RecordingCard';
import type { RecordOutcome } from './RecordDialog';
import {
  formatRecordingBytes,
  minutesBetween,
  recordingHints,
  recordingProblem,
  recordingReason,
} from './recordingText';
import styles from './Recordings.module.css';

const EpisodeMenu = lazy(() =>
  import('./EpisodeMenu').then((module) => ({ default: module.EpisodeMenu })),
);
const MatchRecordingDialog = lazy(() =>
  import('./MatchRecordingDialog').then((module) => ({ default: module.MatchRecordingDialog })),
);
const StopRecordingDialog = lazy(() =>
  import('./StopRecordingDialog').then((module) => ({ default: module.StopRecordingDialog })),
);
const DeleteRecordingDialog = lazy(() =>
  import('./DeleteRecordingDialog').then((module) => ({ default: module.DeleteRecordingDialog })),
);

const route = getRouteApi('/_authed/_active/_chrome/tv/recordings/series/$seriesKey');

/**
 * The focus key and element id of the menu «…» of an episode: the focus goes to a neighbour after
 * a deletion, and the menu opens at the button.
 */
const episodeMenuKey = (id: string) => `rec-episode-menu-${id}`;

/**
 * The episode's link and «Abspielen» (`rec-ep-<id>`, `rec-ep-play-<id>`): back from its page or
 * its player the focus returns to the one it was left from (useBackFocus, hint 1).
 */
const EPISODE_PREFIX = 'rec-ep';
/** «Abspielen: E03» in the head. */
const SERIES_PLAY_KEY = 'series-play';
const episodeLinkKey = (id: string) => `${EPISODE_PREFIX}-${id}`;
/** How long an episode that left `running` is held at most while the list is read again. */
const HOLD_LEFT_MS = 2 * 60_000;
const episodePlayKey = (id: string) => `${EPISODE_PREFIX}-play-${id}`;

/**
 * The episodes by season, the seasons in the order they first come in the server's list (season
 * and episode, unknown ones last, 13.1), each season once even where the server's order puts an
 * episode elsewhere (it sorts by the season of the programme data, hint 5); unknown ones last.
 */
function bySeason(items: readonly LiveRecording[]) {
  const seasons = new Map<number | undefined, LiveRecording[]>();
  for (const item of items) {
    const { season } = recordingEpisodeNumbers(item);
    const entry = seasons.get(season);
    if (entry) entry.push(item);
    else seasons.set(season, [item]);
  }
  const known = [...seasons].filter(([season]) => season !== undefined);
  const unknown = seasons.get(undefined);
  // Within a season by episode (a running one joins the ended ones), unknown numbers last.
  const byEpisode = (episodes: LiveRecording[]) =>
    episodes
      .slice()
      .sort(
        (a, b) =>
          (recordingEpisodeNumbers(a).episode ?? Infinity) -
          (recordingEpisodeNumbers(b).episode ?? Infinity),
      );
  return [...known, ...(unknown ? [[undefined, unknown] as const] : [])].map(
    ([season, episodes]) => ({ season, items: byEpisode(episodes) }),
  );
}

/**
 * The episodes of a series of the account (concept 32, 14.4, E-M6; `#web/serie`,
 * `#web/serie-menue-folge`, `#web/folgenmenue`), by its key (`seriesKey`, also from a series rule,
 * V-2): the head as on the page of a recording, without «Löschen» and «Zuordnung korrigieren»
 * (nothing acts on the whole series), the rule that records it, then the seasons with a line per
 * episode: still or a quiet frame, «E01 · Titel» as the link to its page, channel and length, date
 * and «Erstellt von» (V-1), the state word and its reason, and with `canEdit` the menu «…» whose
 * actions act on this episode only. No age rating (E-M10). Only the episodes the profile sees are
 * listed (9.3, rule 12); a key it sees nothing of is an empty list.
 */
export function RecordingSeriesPage() {
  const { seriesKey } = route.useParams();
  return <SeriesView key={seriesKey} seriesKey={seriesKey} />;
}

function SeriesView({ seriesKey }: { seriesKey: string }) {
  const navigate = route.useNavigate();
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const queryClient = useQueryClient();
  const goBack = useGoBack(paths.tvRecordings());
  useBackKeys(goBack);
  const list = useInfiniteQuery(liveRecordingsQuery('library', { series: seriesKey }));
  const rules = useQuery(liveRecordingRulesQuery);
  const channels = useQuery(liveTvChannelsQuery);
  const rule = rules.data?.items.find((entry) => entry.seriesKey === seriesKey);
  const listData = list.data;
  const finished = useMemo(() => listData?.pages.flatMap((entry) => entry.items) ?? [], [listData]);
  const total = listData?.pages[0]?.total;
  // The episodes of the series that record now (design review W-3): the view `library` has only
  // ended ones; the running ones of the account come from `running`, matched by the series key
  // the server gives every recording of a series (K32-T-55). The server decides what the profile
  // sees in both lists (rule 12).
  const runningList = useInfiniteQuery(liveRecordingsQuery('running'));
  const runningData = runningList.data;
  // Every page of `running`, not only the first (H-g of the review of the correction round): the
  // account's running recordings are few, an episode of this series may be on any page.
  const {
    hasNextPage: runningMore,
    isFetchingNextPage: runningFetching,
    isFetchNextPageError: runningPageError,
    fetchNextPage: fetchRunningPage,
  } = runningList;
  useEffect(() => {
    if (runningMore && !runningFetching && !runningPageError) void fetchRunningPage();
  }, [runningMore, runningFetching, runningPageError, fetchRunningPage, runningData]);
  const runningAll = useMemo(
    () => runningData?.pages.flatMap((entry) => entry.items),
    [runningData],
  );
  // Read again at the planned end of a running recording, as on «Aufnahmen» (H-g).
  useRecordingsRefresh(runningAll, undefined, runningList.dataUpdatedAt);
  const runningEpisodes = useMemo(
    () => runningAll?.filter((entry) => entry.seriesKey === seriesKey) ?? [],
    [runningAll, seriesKey],
  );
  // An episode that left `running` stays (as it was last read) until the list of the series is
  // read after that, so it does not go from the page for a moment at its end (H-g).
  const [leftRunning, setLeftRunning] = useState<{
    seen: readonly LiveRecording[];
    left: readonly LiveRecording[];
    at: number;
  }>({ seen: runningEpisodes, left: [], at: 0 });
  if (leftRunning.seen !== runningEpisodes) {
    const ids = new Set(runningEpisodes.map((entry) => entry.id));
    setLeftRunning({
      seen: runningEpisodes,
      left: leftRunning.seen.filter((entry) => !ids.has(entry.id)),
      at: runningList.dataUpdatedAt,
    });
  }
  // The list may have answered before `running` (W-2 of the final review): read it again once an
  // episode left, and let go of the held one after a while, should that reading fail.
  const { refetch: refetchList } = list;
  useEffect(() => {
    if (leftRunning.left.length === 0) return undefined;
    // Anew, also when a reading is on its way: it may have started before the server moved the
    // episode (N-4 of the check).
    void refetchList();
    const timer = setTimeout(
      () =>
        setLeftRunning((current) => (current === leftRunning ? { ...current, left: [] } : current)),
      HOLD_LEFT_MS,
    );
    return () => clearTimeout(timer);
  }, [leftRunning, refetchList]);
  const finishedIds = useMemo(() => new Set(finished.map((entry) => entry.id)), [finished]);
  const held = useMemo(
    () =>
      list.dataUpdatedAt <= leftRunning.at
        ? leftRunning.left.filter((entry) => !finishedIds.has(entry.id))
        : [],
    [list.dataUpdatedAt, leftRunning, finishedIds],
  );
  // An episode that ended between the two readings is in both: once.
  const items = useMemo(
    () => [
      ...finished,
      ...[...runningEpisodes, ...held].filter((entry) => !finishedIds.has(entry.id)),
    ],
    [finished, finishedIds, runningEpisodes, held],
  );
  const seasons = useMemo(() => bySeason(items), [items]);
  // The head speaks for the series: the newest episode with a match, else the newest.
  const head = useMemo(() => {
    const newest = items.slice().sort((a, b) => Date.parse(b.start) - Date.parse(a.start));
    return newest.find((entry) => entry.metadata?.title) ?? newest[0];
  }, [items]);
  const title = head?.metadata?.title ?? rule?.title ?? head?.programme?.title;
  const headImages = head ? liveRecordingImages(head) : {};
  useDocumentTitle(title ?? t('liveTv.recordings.title'));

  // Back from an episode's page or player: the focus on the link or button it was left from.
  useBackFocus(
    EPISODE_PREFIX,
    items.flatMap((entry) => [episodeLinkKey(entry.id), episodePlayKey(entry.id)]),
  );

  const [outcome, setOutcome] = useState<RecordOutcome | null>(null);
  // The last episode went by an action on this page (W-2): what happened, as on the page of a
  // recording; and the time of the reading before a correction that may move an episode away.
  const [gone, setGone] = useState<string | null>(null);
  const [correctedAt, setCorrectedAt] = useState<number | null>(null);
  if (correctedAt !== null && list.dataUpdatedAt > correctedAt && gone === null) {
    // Read anew after the correction: was it the last one, the series is gone from here.
    if (listData?.pages[0]?.total === 0 && runningEpisodes.length === 0) {
      setGone(t('liveTv.recordings.series.moved'));
    }
    setCorrectedAt(null);
  }
  useEffect(() => {
    if (gone !== null) setSpatialFocus(GONE_KEY);
  }, [gone]);
  const [menu, setMenu] = useState<{ recording: LiveRecording; anchor: Element } | null>(null);
  const [deleting, setDeleting] = useState<LiveRecording | null>(null);
  const [matching, setMatching] = useState<LiveRecording | null>(null);
  const [stopping, setStopping] = useState<LiveRecording | null>(null);
  // «Aufnahme beenden» of a running episode: the message, the focus stays on its «…» (the
  // episode stays, as «Abgebrochen» or «Abgeschlossen», 7.1).
  const stop = useStopRecording<StopRequest>(setOutcome, (target) =>
    setSpatialFocus(episodeMenuKey(target.id)),
  );

  // The next page once the end of the list comes near (the cursor of the view).
  const [end, near] = useNearEnd();
  const { hasNextPage, isFetchingNextPage, isFetchNextPageError, fetchNextPage } = list;
  useEffect(() => {
    if (near && hasNextPage && !isFetchingNextPage && !isFetchNextPageError) void fetchNextPage();
  }, [near, hasNextPage, isFetchingNextPage, isFetchNextPageError, fetchNextPage, listData]);

  const editable = items.filter((entry) => entry.canEdit).map((entry) => entry.id);
  const remove = useMutation({
    mutationFn: ({ recording }: { recording: LiveRecording; next: string }) =>
      deleteLiveRecording(recording.id),
    onSuccess: (_result, { next }) => {
      if (next === GONE_KEY) setGone(t('liveTv.recordings.done.deleted'));
      else {
        setOutcome({ tone: 'info', text: t('liveTv.recordings.done.deleted') });
        setSpatialFocus(next);
      }
      void invalidateAfterChange(queryClient, { queryKey: liveKey });
    },
    onError: (error) => setOutcome({ tone: 'danger', text: recordingProblem(t, error, 'delete') }),
  });

  const nameOf = (recording: LiveRecording) => {
    const { episode } = recordingEpisodeNumbers(recording);
    const episodeTitle =
      recording.metadata?.episodeTitle ??
      recording.programme?.subtitle ??
      recording.programme?.title;
    if (episode === undefined) return episodeTitle ?? recording.channelName;
    const number = String(episode).padStart(2, '0');
    // Without a title only «E05», never a separator with nothing after it (hint 8).
    return episodeTitle
      ? t('liveTv.recordings.series.episode', { number, title: episodeTitle })
      : t('liveTv.recordings.series.episodeNumber', { number });
  };

  const onEpisodeAction = (action: EpisodeAction, recording: LiveRecording) => {
    setOutcome(null);
    if (action === 'play') {
      const play = recordingPlayTarget(t, recording);
      if (play) void navigate({ href: play.href });
    } else if (action === 'delete') setDeleting(recording);
    else if (action === 'stop') setStopping(recording);
    else setMatching(recording);
  };

  let body = null;
  if (list.isError && listData === undefined && !isApiError(list.error, 404)) {
    body = (
      <Notice
        tone="danger"
        title={problemMessage(t, list.error)}
        actions={
          <Button icon="refresh" onPress={() => void list.refetch()}>
            {t('common.retry')}
          </Button>
        }
      />
    );
  } else if (items.length === 0) {
    body = <Notice title={t('liveTv.recordings.series.empty')} />;
  } else {
    body = seasons.map(({ season, items: episodes }, index) => {
      const id = `rec-season-${index}`;
      return (
        <section key={id} className={styles.seasonBlock} aria-labelledby={id}>
          <h2 id={id} className={itemStyles.sectionTitle}>
            {season === undefined
              ? t('liveTv.recordings.series.otherEpisodes')
              : t('liveTv.recordings.series.season', { number: season })}
          </h2>
          <SpatialGroup as="ul" className={styles.episodes}>
            {episodes.map((recording) => (
              <EpisodeLine
                key={recording.id}
                recording={recording}
                name={nameOf(recording)}
                locale={locale}
                busy={
                  (remove.isPending && remove.variables.recording.id === recording.id) ||
                  (stop.isPending && stop.variables.id === recording.id)
                }
                open={menu?.recording.id === recording.id}
                onMenu={() => {
                  const anchor = document.getElementById(episodeMenuKey(recording.id));
                  if (anchor) setMenu({ recording, anchor });
                }}
              />
            ))}
          </SpatialGroup>
        </section>
      );
    });
  }

  // An unknown key with no rule either: nothing of this series is there for the profile. The list
  // answers 404 without the TV right: «not there» as well (W-3, rule 12).
  const missing =
    (total === 0 && runningEpisodes.length === 0 && rules.isSuccess && !rule) ||
    isApiError(list.error, 404);
  const totalBytes = items.reduce((sum, entry) => sum + entry.sizeBytes, 0);
  const year = head?.metadata?.year;
  const channelName = rule?.channelName ?? head?.channelName;
  const facts = [
    ...(year ? [String(year)] : []),
    ...(channelName ? [channelName] : []),
    // The ended ones of the list (all pages) and the running ones (H-g).
    ...(total !== undefined
      ? [t('liveTv.recordings.episodes', { count: total + items.length - finished.length })]
      : []),
    ...(items.length > 0 ? [formatRecordingBytes(totalBytes, locale)] : []),
    t('liveTv.recordings.detail.quality'),
  ];
  let ruleLine: string | undefined;
  if (rule) {
    ruleLine = rule.createdByProfile
      ? t('liveTv.recordings.series.ruleBy', {
          name: rule.createdByProfile,
          channel: rule.channelName,
        })
      : t('liveTv.recordings.series.rule', { channel: rule.channelName });
  }

  // «Abspielen: E03» in the head (design review W-2, as `nextUp` of the library): the first
  // begun episode, else the first not seen to its end, else the first that plays at all.
  const playable = seasons
    .flatMap((entry) => entry.items)
    .flatMap((entry) => {
      const target = recordingPlayTarget(t, entry);
      return target ? [{ entry, target }] : [];
    });
  const next =
    playable.find(
      ({ entry }) =>
        entry.progress !== undefined && !entry.progress.completed && entry.progress.positionMs > 0,
    ) ??
    playable.find(({ entry }) => !entry.progress?.completed) ??
    playable[0];
  let headPlay: { label: string; href: string } | undefined;
  if (next) {
    const { season, episode } = recordingEpisodeNumbers(next.entry);
    // With more than one season among the episodes «E03» alone is ambiguous: then the code of the
    // library's episode rows («S02E03», `item.episodeCode`).
    const manySeasons = seasons.filter((entry) => entry.season !== undefined).length > 1;
    const pad = (value: number) => String(value).padStart(2, '0');
    let code: string | undefined;
    if (episode !== undefined) {
      code =
        manySeasons && season !== undefined
          ? t('item.episodeCode', { season: pad(season), episode: pad(episode) })
          : t('liveTv.recordings.series.episodeNumber', { number: pad(episode) });
    }
    headPlay = {
      label: t('liveTv.recordings.play.labelFor', {
        label: next.target.label,
        name: code ?? nameOf(next.entry),
      }),
      href: next.target.href,
    };
  }

  if (gone !== null) return <RecordingNotice title={gone} replace />;

  // An empty list waits for the rules: an unknown key is «not there», not an empty series (hint 13).
  if (list.isPending || (total === 0 && (rules.isPending || runningList.isPending))) {
    return <RecordingSkeleton />;
  }

  if (missing) return <RecordingNotice title={t('liveTv.recordings.series.notFound')} />;

  return (
    <SpatialPage defaultFocusKey={BACK_KEY}>
      <DetailPage>
        <DetailHeader
          images={headImages}
          // As on the page of a recording (design review W-1): the poster, else the 16:9 stand-in.
          cover={headImages.poster ? 'poster' : 'still'}
          coverFallback={
            head ? (
              <span className={`${styles.cardImageStandIn} ${styles.headStandIn}`}>
                <StandIn
                  recording={head}
                  channel={channels.data?.channels.find((entry) => entry.id === head.channelId)}
                  variant="head"
                />
              </span>
            ) : undefined
          }
          fallbackOnNarrow
          onBack={goBack}
          // ↓ from «Zurück» to «Abspielen: E03», as on a page of the library (the stand-in is
          // not focusable, so the episodes would lie nearer below).
          belowBack={headPlay ? SERIES_PLAY_KEY : undefined}
          title={title ?? t('liveTv.recordings.detail.media.show')}
          facts={
            <div className={styles.detailFacts}>
              <p className={styles.detailChips}>
                <Chip tone="outline">{t('liveTv.recordings.detail.media.show')}</Chip>
              </p>
              <p className={itemStyles.muted}>{facts.join(t('format.separator'))}</p>
              {ruleLine && <p className={itemStyles.muted}>{ruleLine}</p>}
            </div>
          }
          actions={
            <div className={styles.detailActions}>
              {headPlay && (
                <SpatialGroup ordered className={itemStyles.roundActions}>
                  <SpatialButtonLink
                    focusKey={SERIES_PLAY_KEY}
                    href={headPlay.href}
                    variant="primary"
                    icon="play"
                  >
                    {headPlay.label}
                  </SpatialButtonLink>
                </SpatialGroup>
              )}
              {/* Always there, so the first message is announced; empty they take no room. */}
              <div className={styles.detailRegions}>
                <OutcomeRegions outcome={outcome} />
              </div>
            </div>
          }
          overview={head?.metadata?.overview}
        />
        <DetailBody>
          <div className={`${itemStyles.block} ${styles.seriesBody}`}>
            {body}
            {isFetchNextPageError && <PageRetry onRetry={() => void fetchNextPage()} />}
            {hasNextPage && !isFetchNextPageError && <div ref={end} aria-hidden="true" />}
          </div>
        </DetailBody>

        {menu && (
          <Suspense fallback={null}>
            <EpisodeMenu
              recording={menu.recording}
              name={nameOf(menu.recording)}
              anchor={menu.anchor}
              onAction={(action) => onEpisodeAction(action, menu.recording)}
              onClose={() => setMenu(null)}
            />
          </Suspense>
        )}
        {matching && (
          <Suspense fallback={null}>
            <MatchRecordingDialog
              recording={matching}
              name={nameOf(matching)}
              episode
              onClose={() => setMatching(null)}
              onDone={(next) => {
                setMatching(null);
                setOutcome(next);
                // A correction may move the episode to another series: the next reading says.
                setCorrectedAt(list.dataUpdatedAt);
              }}
            />
          </Suspense>
        )}
        {stopping && (
          <Suspense fallback={null}>
            <StopRecordingDialog
              title={nameOf(stopping)}
              running
              onConfirm={() => {
                if (!stop.isPending) {
                  stop.mutate({ id: stopping.id, title: nameOf(stopping), running: true });
                }
              }}
              onClose={() => setStopping(null)}
            />
          </Suspense>
        )}
        {deleting && (
          <Suspense fallback={null}>
            <DeleteRecordingDialog
              recording={deleting}
              episode
              onConfirm={() => {
                if (remove.isPending) return;
                // The focus goes to the neighbour's menu, else back to the head (a fixed target);
                // the last episode of all: «Aufnahme gelöscht.» with the way back (W-2).
                const index = editable.indexOf(deleting.id);
                const neighbour = editable[index + 1] ?? editable[index - 1];
                const last = items.length === 1 && !hasNextPage;
                remove.mutate({
                  recording: deleting,
                  next: neighbour ? episodeMenuKey(neighbour) : last ? GONE_KEY : BACK_KEY,
                });
              }}
              onClose={() => setDeleting(null)}
            />
          </Suspense>
        )}
      </DetailPage>
    </SpatialPage>
  );
}

interface EpisodeLineProps {
  recording: LiveRecording;
  /** «E02 · Zwischenlandung». */
  name: string;
  locale: string;
  /** Its deletion or stop is on its way: «…» waits. */
  busy: boolean;
  /** Its menu is open (the button says so, `aria-expanded`). */
  open: boolean;
  onMenu: () => void;
}

/**
 * One episode of the series (14.4): still with the progress, «E01 · Titel» with channel and
 * length, date and «Erstellt von», the state word with its reason, the missing minutes and hints,
 * all one link to the page of the recording named by all of it, so the name holds what is seen
 * (as `EpisodeRow`, design review H-1; axe `label-content-name-mismatch`); then «Abspielen»
 * and with `canEdit` the menu «…» of this episode (E-M6). Without a still no empty frame: the
 * progress goes under the text. On a narrow line the buttons take a row of their own.
 */
function EpisodeLine({ recording, name, locale, busy, open, onMenu }: EpisodeLineProps) {
  const { t } = useTranslation();
  const { ref, onFocus } = useSpatialItem<HTMLAnchorElement>({
    focusKey: episodeLinkKey(recording.id),
  });
  const still = liveRecordingImageUrl(recording, 'still', 'w780');
  const [failed, setFailed] = useState(false);
  const tone = RECORDING_STATE_TONE[recording.state];
  const reason = recordingReason(t, recording);
  const missingMinutes = Math.ceil(recording.missingSeconds / 60);
  const notes = [
    ...(reason ? [{ text: reason, danger: tone === 'danger' }] : []),
    // The missing time as on the page of the recording (design review H-2).
    ...(recording.state !== 'failed' && recording.state !== 'recording' && missingMinutes > 0
      ? [{ text: t('liveTv.recordings.detail.missingNote', { count: missingMinutes }) }]
      : []),
    ...recordingHints(t, recording).map((text) => ({ text })),
  ];
  const progress = recording.progress;
  const play = recordingPlayTarget(t, recording);
  const bar =
    progress && progress.percent > 0 ? (
      <span className={styles.cardProgress}>
        <ProgressBar value={progress.percent} label={t('liveTv.progress', { title: name })} />
      </span>
    ) : null;
  const picture = still && !failed;
  return (
    <li className={styles.episode}>
      <AppLink
        ref={ref}
        href={paths.tvRecording(recording.id)}
        className={styles.episodeLink}
        onFocus={onFocus}
      >
        {picture && (
          <span className={styles.episodeStill}>
            <img
              src={still}
              alt=""
              loading="lazy"
              decoding="async"
              draggable={false}
              onError={() => setFailed(true)}
            />
            {bar}
          </span>
        )}
        <span className={styles.episodeText}>
          {/* The spaces between the parts keep the link's name readable; a flex box lays none. */}
          <span className={styles.episodeTitle}>{name}</span>{' '}
          <span className={styles.episodeDetails}>
            <span className={styles.rowLine}>
              {[
                recording.channelName,
                formatRuntime(t, minutesBetween(recording.start, recording.end)),
              ].join(t('format.separator'))}
            </span>{' '}
            <span className={styles.rowLine}>
              {[
                formatDate(recording.start, locale),
                ...(recording.createdByProfile
                  ? [t('liveTv.recordings.createdBy', { name: recording.createdByProfile })]
                  : []),
              ].join(t('format.separator'))}
            </span>{' '}
            <span className={styles.episodeState}>
              <Chip tone={tone} icon={recording.state === 'recording' ? 'record' : undefined}>
                {t(`liveTv.recordings.state.${recording.state}`)}
              </Chip>
              {notes.map((note) => (
                <Fragment key={note.text}>
                  {' '}
                  <span
                    className={styles.cardReason}
                    data-tone={note.danger ? 'danger' : undefined}
                  >
                    {note.text}
                  </span>
                </Fragment>
              ))}
            </span>
          </span>
          {!picture && bar && <span className={styles.episodeBar}>{bar}</span>}
        </span>
      </AppLink>
      {(play || recording.canEdit) && (
        <span className={`${styles.rowTool} ${styles.episodeTools}`}>
          {/* «Abspielen», «Fortsetzen» or «Von Beginn ansehen» first (14.4; B7). */}
          {play && (
            <SpatialButtonLink
              focusKey={episodePlayKey(recording.id)}
              href={play.href}
              variant="secondary"
              size="sm"
              icon="play"
              iconOnly
              // The name says what it does (H-2 of the review of B7).
              aria-label={t('liveTv.recordings.play.labelFor', { label: play.label, name })}
            />
          )}
          {recording.canEdit && (
            <SpatialButton
              id={episodeMenuKey(recording.id)}
              focusKey={episodeMenuKey(recording.id)}
              variant="secondary"
              size="sm"
              icon="more"
              iconOnly
              aria-haspopup="menu"
              aria-expanded={open}
              aria-label={t('liveTv.recordings.planned.menu', { name })}
              isWaiting={busy}
              onPress={onMenu}
            />
          )}
        </span>
      )}
    </li>
  );
}
