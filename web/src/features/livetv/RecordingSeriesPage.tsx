import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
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
  Button,
  Chip,
  Icon,
  Notice,
  ProgressBar,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  SpatialTextLink,
  setSpatialFocus,
  useNearEnd,
} from '@/ui';
import type { EpisodeAction } from './EpisodeMenu';
import { OutcomeRegions } from './OutcomeRegions';
import { recordingPlayTarget } from './recordingPlayback';
import { GONE_KEY, RecordingNotice, RecordingSkeleton } from './RecordingMessages';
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
const episodeLinkKey = (id: string) => `${EPISODE_PREFIX}-${id}`;
const episodePlayKey = (id: string) => `${EPISODE_PREFIX}-play-${id}`;

/** An episode as the series' stand-in: without its own line above the title (E-M8). */
const withoutEpisode = (recording: LiveRecording): LiveRecording => {
  if (!recording.programme) return recording;
  const programme = { ...recording.programme };
  delete programme.subtitle;
  return { ...recording, programme };
};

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
  return [...known, ...(unknown ? [[undefined, unknown] as const] : [])].map(
    ([season, episodes]) => ({ season, items: episodes }),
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
  const items = useMemo(() => listData?.pages.flatMap((entry) => entry.items) ?? [], [listData]);
  const total = listData?.pages[0]?.total;
  // The head speaks for the series: the newest episode with a match, else the newest.
  const head = useMemo(() => {
    const newest = items.slice().sort((a, b) => Date.parse(b.start) - Date.parse(a.start));
    return newest.find((entry) => entry.metadata?.title) ?? newest[0];
  }, [items]);
  const title = head?.metadata?.title ?? rule?.title ?? head?.programme?.title;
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
    if (listData?.pages[0]?.total === 0) setGone(t('liveTv.recordings.series.moved'));
    setCorrectedAt(null);
  }
  useEffect(() => {
    if (gone !== null) setSpatialFocus(GONE_KEY);
  }, [gone]);
  const [menu, setMenu] = useState<{ recording: LiveRecording; anchor: Element } | null>(null);
  const [deleting, setDeleting] = useState<LiveRecording | null>(null);
  const [matching, setMatching] = useState<LiveRecording | null>(null);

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
  } else if (total === 0) {
    body = <Notice title={t('liveTv.recordings.series.empty')} />;
  } else {
    body = bySeason(items).map(({ season, items: episodes }, index) => {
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
                busy={remove.isPending && remove.variables.recording.id === recording.id}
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
  const missing = (total === 0 && rules.isSuccess && !rule) || isApiError(list.error, 404);
  const totalBytes = items.reduce((sum, entry) => sum + entry.sizeBytes, 0);
  const year = head?.metadata?.year;
  const channelName = rule?.channelName ?? head?.channelName;
  const facts = [
    ...(year ? [String(year)] : []),
    ...(channelName ? [channelName] : []),
    ...(total !== undefined ? [t('liveTv.recordings.episodes', { count: total })] : []),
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

  if (gone !== null) return <RecordingNotice title={gone} replace />;

  // An empty list waits for the rules: an unknown key is «not there», not an empty series (hint 13).
  if (list.isPending || (total === 0 && rules.isPending)) return <RecordingSkeleton />;

  if (missing) return <RecordingNotice title={t('liveTv.recordings.series.notFound')} />;

  return (
    <SpatialPage defaultFocusKey={BACK_KEY}>
      <DetailPage>
        <DetailHeader
          images={head ? liveRecordingImages(head) : {}}
          cover="poster"
          // Without a poster the stand-in speaks for the series: channel, title, no episode line.
          coverFallback={
            head ? (
              <span className={`${styles.cardImageStandIn} ${styles.headStandIn}`}>
                <StandIn
                  recording={withoutEpisode(head)}
                  channel={channels.data?.channels.find((entry) => entry.id === head.channelId)}
                />
              </span>
            ) : undefined
          }
          onBack={goBack}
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
            // Always there, so the first message is announced; empty they take no room.
            <div className={styles.detailRegions}>
              <OutcomeRegions outcome={outcome} />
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
  /** Its deletion is on its way: «…» waits. */
  busy: boolean;
  /** Its menu is open (the button says so, `aria-expanded`). */
  open: boolean;
  onMenu: () => void;
}

/**
 * One episode of the series (14.4): still or a quiet frame with the progress, «E01 · Titel» as
 * the link to the page of the recording, channel and length, date and «Erstellt von», the state
 * word with its reason and hints, and with `canEdit` the menu «…» of this episode (E-M6).
 */
function EpisodeLine({ recording, name, locale, busy, open, onMenu }: EpisodeLineProps) {
  const { t } = useTranslation();
  const still = liveRecordingImageUrl(recording, 'still', 'w780');
  const [failed, setFailed] = useState(false);
  const tone = RECORDING_STATE_TONE[recording.state];
  const reason = recordingReason(t, recording);
  const hints = recordingHints(t, recording);
  const progress = recording.progress;
  const play = recordingPlayTarget(t, recording);
  return (
    <li className={styles.episode}>
      <span className={styles.episodeStill}>
        {still && !failed ? (
          <img
            src={still}
            alt=""
            loading="lazy"
            decoding="async"
            draggable={false}
            onError={() => setFailed(true)}
          />
        ) : (
          <span aria-hidden="true">
            <Icon name="tv" size="md" />
          </span>
        )}
        {progress && progress.percent > 0 && (
          <span className={styles.cardProgress}>
            <ProgressBar value={progress.percent} label={t('liveTv.progress', { title: name })} />
          </span>
        )}
      </span>
      <span className={styles.episodeText}>
        <span className={styles.episodeTitle}>
          <SpatialTextLink
            focusKey={episodeLinkKey(recording.id)}
            href={paths.tvRecording(recording.id)}
          >
            {name}
          </SpatialTextLink>
        </span>
        <span className={styles.rowLine}>
          {[
            recording.channelName,
            formatRuntime(t, minutesBetween(recording.start, recording.end)),
          ].join(t('format.separator'))}
        </span>
        <span className={styles.rowLine}>
          {[
            formatDate(recording.start, locale),
            ...(recording.createdByProfile
              ? [t('liveTv.recordings.createdBy', { name: recording.createdByProfile })]
              : []),
          ].join(t('format.separator'))}
        </span>
        <span className={styles.episodeState}>
          <Chip tone={tone}>{t(`liveTv.recordings.state.${recording.state}`)}</Chip>
          {reason && (
            <span
              className={styles.cardReason}
              data-tone={tone === 'danger' ? 'danger' : undefined}
            >
              {reason}
            </span>
          )}
          {hints.map((hint) => (
            <span key={hint} className={styles.cardReason}>
              {hint}
            </span>
          ))}
        </span>
      </span>
      {(play || recording.canEdit) && (
        <span className={styles.rowTool}>
          {/* «Abspielen» or «Fortsetzen» first (14.4, `#web/serie-menue-folge`; B7). */}
          {play && (
            <SpatialButtonLink
              focusKey={episodePlayKey(recording.id)}
              href={play.href}
              variant="primary"
              size="sm"
              icon="play"
              iconOnly
              // The name says what it does: «Fortsetzen», «Von Beginn ansehen» or «Abspielen» (H-2).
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
