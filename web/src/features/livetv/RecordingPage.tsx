import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { lazy, Suspense, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { BACK_KEY, DetailBody, DetailHeader, DetailPage } from '@/features/catalog/DetailHeader';
import itemStyles from '@/features/catalog/ItemPage.module.css';
import { intlLocale } from '@/i18n';
import { formatDate, formatRuntime } from '@/lib/format';
import { invalidateAfterChange } from '@/lib/queryRefresh';
import { useBackKeys } from '@/lib/useBackKeys';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import {
  Button,
  ButtonLink,
  Chip,
  FactList,
  Icon,
  Notice,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  SpatialTextLink,
  setSpatialFocus,
} from '@/ui';
import { OutcomeRegions } from './OutcomeRegions';
import { recordingPlayTarget } from './recordingPlayback';
import { clockTime } from './programme';
import {
  deleteLiveRecording,
  liveKey,
  liveRecordingImages,
  liveRecordingQuery,
  liveTvChannelsQuery,
  stopLiveRecording,
  type LiveRecording,
} from './queries';
import type { RecordOutcome } from './RecordDialog';
import { StandIn } from './RecordingCard';
import {
  formatRecordingBytes,
  minutesBetween,
  recordingHints,
  recordingProblem,
  recordingReason,
  recordingTitle,
} from './recordingText';
import styles from './Recordings.module.css';

const DeleteRecordingDialog = lazy(() =>
  import('./DeleteRecordingDialog').then((module) => ({ default: module.DeleteRecordingDialog })),
);
const MatchRecordingDialog = lazy(() =>
  import('./MatchRecordingDialog').then((module) => ({ default: module.MatchRecordingDialog })),
);
const StopRecordingDialog = lazy(() =>
  import('./StopRecordingDialog').then((module) => ({ default: module.StopRecordingDialog })),
);

const route = getRouteApi('/_authed/_active/_chrome/tv/recordings/$recordingId');

/** The focus keys of the head's actions. */
const PLAY_KEY = 'recording-play';
const RESTART_KEY = 'recording-restart';
const DELETE_KEY = 'recording-delete';
const MATCH_KEY = 'recording-match';
const STOP_KEY = 'recording-stop';
const CANCEL_KEY = 'recording-cancel';
/** The way back after the recording went (deleted, cancelled). */
const GONE_KEY = 'recording-gone';

const ENDED = ['completed', 'incomplete', 'failed', 'cancelled'] as const;
type Ended = (typeof ENDED)[number];
const isEnded = (state: LiveRecording['state']): state is Ended =>
  ENDED.some((entry) => entry === state);

const STATE_TONE = {
  planned: 'outline',
  waiting: 'warning',
  recording: 'danger',
  completed: 'success',
  incomplete: 'warning',
  failed: 'danger',
  cancelled: 'neutral',
} as const;

/** The kind word of the head: the match's kind, else «Sendung» (E-M3: all without a match). */
const mediaOf = (recording: LiveRecording): 'movie' | 'show' | 'programme' =>
  recording.metadata?.match === 'manual_none'
    ? 'programme'
    : (recording.metadata?.media ?? 'programme');

/**
 * The page of one recording (concept 32, 14.4; `#web/ersatzkarte`, `#web/ersatzkarte-ohne-logo`,
 * `#web/loeschen-testbetrieb`): the head of a detail page with the poster of its match or the
 * stand-in (E-M8), the words of kind and state, «Jahr · Sender · Dauer · Grösse ·
 * Originalqualität», the notes (reason, missing time, seams, file missing, programme lost, other
 * mode), the overview; below «Aufnahmeinformationen» with «Erstellt von» (V-1). No age rating in
 * the head (E-M10). With `canEdit` of the server (9.2): «Löschen» for a recording that has ended
 * (asks first), «Aufnahme beenden» for a running one (asks first), «Planung entfernen» for a
 * planned or waiting one (no further question, 14.4); without it a sentence says who may.
 * Playing comes with the player's new source (B7). Whether the profile sees the recording is the
 * server's answer: 404 is «not there» (9.3, rule 12).
 */
export function RecordingPage() {
  const { recordingId } = route.useParams();
  // One state (dialogs, messages, «gelöscht») per recording.
  return <RecordingView key={recordingId} recordingId={recordingId} />;
}

/** The recording is unknown, gone or not visible to the profile (404): a way back. */
function RecordingMissing() {
  const { t } = useTranslation();
  useDocumentTitle(t('liveTv.recordings.detail.notFound'));
  return (
    <main className={`${itemStyles.detail} ${itemStyles.message}`}>
      <Notice
        tone="info"
        title={t('liveTv.recordings.detail.notFound')}
        actions={
          <ButtonLink href={paths.tvRecordings()} variant="primary">
            {t('liveTv.recordings.detail.toRecordings')}
          </ButtonLink>
        }
      />
    </main>
  );
}

function RecordingView({ recordingId }: { recordingId: string }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const queryClient = useQueryClient();
  const query = useQuery(liveRecordingQuery(recordingId));
  const channels = useQuery(liveTvChannelsQuery);
  const recording = query.data;
  const goBack = useGoBack(paths.tvRecordings());
  useBackKeys(goBack);
  useDocumentTitle(recording ? recordingTitle(recording) : t('liveTv.recordings.title'));
  const [outcome, setOutcome] = useState<RecordOutcome | null>(null);
  const [asking, setAsking] = useState<'delete' | 'stop' | 'match' | null>(null);
  // The recording went on this page: what went, and the way back as the fixed target.
  const [gone, setGone] = useState<string | null>(null);

  /** It went: its own query leaves the cache (it would answer 404), the rest is read anew. */
  const went = (text: string) => {
    queryClient.removeQueries({ queryKey: liveRecordingQuery(recordingId).queryKey });
    setGone(text);
    setOutcome(null);
    setSpatialFocus(GONE_KEY);
    void invalidateAfterChange(queryClient, { queryKey: liveKey });
  };
  const remove = useMutation({
    mutationFn: () => deleteLiveRecording(recordingId),
    onSuccess: () => went(t('liveTv.recordings.done.deleted')),
    onError: (error) => setOutcome({ tone: 'danger', text: recordingProblem(t, error, 'delete') }),
  });
  // The variable says whether it runs: a running one stays, a planned one goes (7.1).
  const stop = useMutation<Awaited<ReturnType<typeof stopLiveRecording>>, Error, boolean>({
    mutationFn: () => stopLiveRecording(recordingId),
    onSuccess: (_result, running) => {
      if (running) {
        // It stays as «Abgebrochen» or «Abgeschlossen» (7.1): the page reads it anew. «Aufnahme
        // beenden» goes then; the focus moves to «Löschen» where the server allows it, else back.
        setOutcome({ tone: 'info', text: t('liveTv.recordings.done.stopped') });
        void invalidateAfterChange(queryClient, { queryKey: liveKey }).then(() => {
          const now = queryClient.getQueryData(liveRecordingQuery(recordingId).queryKey);
          setSpatialFocus(now?.canEdit && isEnded(now.state) ? DELETE_KEY : BACK_KEY);
        });
      } else {
        went(t('liveTv.recordings.done.removed'));
      }
    },
    onError: (error) =>
      setOutcome({ tone: 'danger', text: recordingProblem(t, error, 'recording') }),
  });

  if (gone !== null) {
    return (
      <SpatialPage defaultFocusKey={GONE_KEY}>
        <main className={`${itemStyles.detail} ${itemStyles.message}`}>
          <Notice
            tone="info"
            title={gone}
            actions={
              <SpatialGroup>
                <SpatialButtonLink
                  focusKey={GONE_KEY}
                  href={paths.tvRecordings()}
                  variant="primary"
                  icon="back"
                >
                  {t('liveTv.recordings.detail.toRecordings')}
                </SpatialButtonLink>
              </SpatialGroup>
            }
          />
        </main>
      </SpatialPage>
    );
  }

  if (query.isPending) {
    return (
      <main className={itemStyles.detail} aria-busy="true">
        <div className={itemStyles.loading}>
          <Skeleton shape="title" />
          <Skeleton shape="line" />
          <Skeleton shape="block" />
        </div>
      </main>
    );
  }

  if (!recording) {
    if (isApiError(query.error, 404)) return <RecordingMissing />;
    return (
      <main className={`${itemStyles.detail} ${itemStyles.message}`}>
        <Notice
          tone="danger"
          title={problemMessage(t, query.error)}
          actions={
            <Button icon="refresh" onPress={() => void query.refetch()}>
              {t('common.retry')}
            </Button>
          }
        />
      </main>
    );
  }

  const title = recordingTitle(recording);
  const channel =
    recording.channelId === undefined
      ? undefined
      : channels.data?.channels.find((entry) => entry.id === recording.channelId);
  const ended = isEnded(recording.state);
  const running = recording.state === 'recording';
  const metadata = recording.metadata;
  const episodeCode =
    (metadata?.season ?? recording.programme?.season) !== undefined &&
    (metadata?.episode ?? recording.programme?.episode) !== undefined
      ? t('item.episodeCode', {
          season: String(metadata?.season ?? recording.programme?.season).padStart(2, '0'),
          episode: String(metadata?.episode ?? recording.programme?.episode).padStart(2, '0'),
        })
      : undefined;
  const episodeTitle = metadata?.episodeTitle ?? recording.programme?.subtitle;
  const episodeLine = [episodeCode, episodeTitle].filter(Boolean).join(t('format.separator'));
  const facts = [
    ...(metadata?.year ? [String(metadata.year)] : []),
    recording.channelName,
    formatRuntime(t, minutesBetween(recording.start, recording.end)),
    formatRecordingBytes(recording.sizeBytes, locale),
    t('liveTv.recordings.detail.quality'),
  ];
  const tone = STATE_TONE[recording.state];

  // The notes beside the state (14.4): why it waits or ended so, what is missing, the flags.
  const reason = recordingReason(t, recording);
  const missingMinutes = Math.ceil(recording.missingSeconds / 60);
  const notes: { text: string; danger?: boolean }[] = [
    ...(reason ? [{ text: reason, danger: recording.state === 'failed' }] : []),
    ...(ended && recording.state !== 'failed' && missingMinutes > 0
      ? [{ text: t('liveTv.recordings.detail.missingNote', { count: missingMinutes }) }]
      : []),
    ...(recording.seams > 0
      ? [{ text: t('liveTv.recordings.detail.seamsNote', { count: recording.seams }) }]
      : []),
    ...recordingHints(t, recording).map((text) => ({ text })),
  ];
  // Where the words come from without a match (E-M8, 14.4): the programme data.
  let source: string | undefined;
  if (metadata?.match === 'manual_none') source = t('liveTv.recordings.match.removedNote');
  else if (!metadata && ended) source = t('liveTv.recordings.match.noMatchNote');

  const clock = (iso: string) => clockTime(Date.parse(iso), locale);
  const before = minutesBetween(recording.windowStart, recording.start);
  const after = minutesBetween(recording.end, recording.windowEnd);
  let recordedTime = '–';
  if (recording.startedAt && recording.endedAt) {
    recordedTime = t('liveTv.times', {
      start: clock(recording.startedAt),
      end: clock(recording.endedAt),
    });
  } else if (recording.startedAt) {
    recordedTime = t('liveTv.recordings.detail.since', { time: clock(recording.startedAt) });
  }
  let metadataWord = t('liveTv.recordings.detail.metadata.programme');
  if (metadata?.match === 'manual_none') {
    metadataWord = t('liveTv.recordings.detail.metadata.removed');
  } else if (metadata) {
    metadataWord = t('liveTv.recordings.detail.metadata.matched');
  }
  const infoFacts: (readonly [string, ReactNode])[] = [
    [t('liveTv.recordings.detail.date'), formatDate(recording.start, locale)],
    [t('liveTv.recordings.planned.channel'), recording.channelName],
    [t('liveTv.recordings.detail.size'), formatRecordingBytes(recording.sizeBytes, locale)],
    [
      t('liveTv.recordings.detail.margins'),
      t('liveTv.recordings.detail.marginsValue', { before, after }),
    ],
    [t('liveTv.recordings.detail.recorded'), recordedTime],
    [
      t('liveTv.recordings.detail.broadcast'),
      t('liveTv.times', { start: clock(recording.start), end: clock(recording.end) }),
    ],
    [
      t('liveTv.recordings.detail.missing'),
      missingMinutes > 0
        ? t('liveTv.recordings.dialog.minutes', { count: missingMinutes })
        : t('liveTv.recordings.detail.missingNone'),
    ],
    ...(recording.seams > 0
      ? [[t('liveTv.recordings.detail.seams'), String(recording.seams)] as const]
      : []),
    [t('liveTv.recordings.detail.metadata.label'), metadataWord],
    ...(recording.createdByProfile
      ? [[t('liveTv.recordings.planned.createdBy'), recording.createdByProfile] as const]
      : []),
  ];

  // The actions the server allows (9.2): never decided here. «Abspielen» or «Fortsetzen» comes
  // first for everyone who sees the recording (14.4, `#web/ersatzkarte`; B7); the server answers
  // whether it plays (rule 12).
  const actions: ReactNode[] = [];
  const play = recordingPlayTarget(t, recording);
  if (play) {
    actions.push(
      <SpatialButtonLink
        key="play"
        focusKey={PLAY_KEY}
        href={play.href}
        variant="primary"
        icon="play"
      >
        {play.label}
      </SpatialButtonLink>,
    );
  }
  if (play?.restartHref) {
    actions.push(
      <SpatialButtonLink
        key="restart"
        focusKey={RESTART_KEY}
        href={play.restartHref}
        variant="secondary"
        icon="replay"
      >
        {t('liveTv.recordings.play.fromStart')}
      </SpatialButtonLink>,
    );
  }
  if (recording.canEdit && ended) {
    actions.push(
      <SpatialButton
        key="match"
        focusKey={MATCH_KEY}
        variant="secondary"
        icon="pen"
        onPress={() => {
          setOutcome(null);
          setAsking('match');
        }}
      >
        {t('liveTv.recordings.match.button')}
      </SpatialButton>,
    );
    actions.push(
      <SpatialButton
        key="delete"
        focusKey={DELETE_KEY}
        variant="secondary"
        icon="trash"
        isWaiting={remove.isPending}
        onPress={() => {
          setOutcome(null);
          setAsking('delete');
        }}
      >
        {t('liveTv.recordings.delete.button')}
      </SpatialButton>,
    );
  } else if (recording.canEdit && running) {
    actions.push(
      <SpatialButton
        key="stop"
        focusKey={STOP_KEY}
        variant="secondary"
        icon="stop"
        isWaiting={stop.isPending}
        onPress={() => {
          setOutcome(null);
          setAsking('stop');
        }}
      >
        {t('liveTv.recordings.choice.stop')}
      </SpatialButton>,
    );
  } else if (recording.canEdit) {
    actions.push(
      <SpatialButton
        key="cancel"
        focusKey={CANCEL_KEY}
        variant="secondary"
        icon="close"
        isWaiting={stop.isPending}
        // Without a further question (14.4, «Planung entfernen»); the message follows.
        onPress={() => {
          if (stop.isPending) return;
          setOutcome(null);
          stop.mutate(false);
        }}
      >
        {t('liveTv.recordings.planned.remove')}
      </SpatialButton>,
    );
  }

  return (
    <SpatialPage defaultFocusKey={BACK_KEY}>
      <DetailPage>
        <DetailHeader
          images={liveRecordingImages(recording)}
          cover="poster"
          coverFallback={
            <span className={`${styles.cardImageStandIn} ${styles.headStandIn}`}>
              <StandIn recording={recording} channel={channel} />
            </span>
          }
          onBack={goBack}
          kicker={
            recording.seriesKey ? (
              <SpatialTextLink href={paths.tvRecordingSeries(recording.seriesKey)}>
                {t('liveTv.recordings.detail.allEpisodes')}
              </SpatialTextLink>
            ) : undefined
          }
          title={title}
          lines={episodeLine ? [episodeLine] : []}
          facts={
            <div className={styles.detailFacts}>
              <p className={styles.detailChips}>
                <Chip tone="outline">
                  {t(`liveTv.recordings.detail.media.${mediaOf(recording)}`)}
                </Chip>
                <Chip
                  tone={tone}
                  icon={running ? 'record' : recording.state === 'waiting' ? 'clock' : undefined}
                >
                  {t(`liveTv.recordings.state.${recording.state}`)}
                </Chip>
              </p>
              <p className={itemStyles.muted}>{facts.join(t('format.separator'))}</p>
              {source && (
                <p className={styles.detailSource}>
                  <Icon name="tv" size="sm" />
                  {source}
                </p>
              )}
              {notes.length > 0 && (
                <ul className={styles.detailNotes}>
                  {notes.map((note) => (
                    <li key={note.text} data-tone={note.danger ? 'danger' : undefined}>
                      <Icon name="warning" size="sm" />
                      {note.text}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          }
          actions={
            <div className={styles.detailActions}>
              {actions.length > 0 && (
                <SpatialGroup ordered className={itemStyles.roundActions}>
                  {actions}
                </SpatialGroup>
              )}
              {!recording.canEdit && (
                <p className={itemStyles.muted}>{t('liveTv.recordings.detail.notYours')}</p>
              )}
              {/* Always there, so the first message is announced; empty they take no room. */}
              <div className={styles.detailRegions}>
                <OutcomeRegions outcome={outcome} />
              </div>
            </div>
          }
          overview={
            metadata?.episodeOverview ?? metadata?.overview ?? recording.programme?.description
          }
        />
        <DetailBody>
          <section className={itemStyles.block} aria-labelledby="recording-info">
            <h2 id="recording-info" className={itemStyles.sectionTitle}>
              {t('liveTv.recordings.detail.info')}
            </h2>
            <FactList facts={infoFacts} />
          </section>
        </DetailBody>

        {asking === 'delete' && (
          <Suspense fallback={null}>
            <DeleteRecordingDialog
              recording={recording}
              onConfirm={() => {
                if (!remove.isPending) remove.mutate();
              }}
              onClose={() => setAsking(null)}
            />
          </Suspense>
        )}
        {asking === 'match' && (
          <Suspense fallback={null}>
            <MatchRecordingDialog
              recording={recording}
              name={episodeLine ? `${title}${t('format.separator')}${episodeLine}` : title}
              onClose={() => setAsking(null)}
              onDone={(next) => {
                setAsking(null);
                setOutcome(next);
              }}
            />
          </Suspense>
        )}
        {asking === 'stop' && (
          <Suspense fallback={null}>
            <StopRecordingDialog
              title={title}
              running
              onConfirm={() => {
                if (!stop.isPending) stop.mutate(true);
              }}
              onClose={() => setAsking(null)}
            />
          </Suspense>
        )}
      </DetailPage>
    </SpatialPage>
  );
}
