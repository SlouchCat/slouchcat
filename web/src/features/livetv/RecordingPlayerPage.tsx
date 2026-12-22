import { useQuery, useQueryClient } from '@tanstack/react-query';
import { getRouteApi } from '@tanstack/react-router';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import { useGoBack } from '@/lib/useGoBack';
import { Chip, Notice } from '@/ui';
import { browserPlatform, hlsEngine } from '../player/capabilities';
import {
  BUSY_RETRIES,
  BUSY_RETRY_FALLBACK_MS,
  isTranscodeBusy,
  PlayerMessage,
  StartError,
  usePlayerLeaving,
} from '../player/PlayerPage';
import type { PlayerSource, PlayerSourceGrowth } from '../player/playerSource';
import { useStopPlaybackOnLeave } from '../player/usePlaybackSession';
import { VideoPlayer } from '../player/VideoPlayer';
import playerStyles from '../player/Player.module.css';
import { liveKey, liveRecordingQuery } from './queries';
import {
  endRecordingSession,
  RECORDING_GONE_STATUS,
  RECORDING_REPORTING,
  recordingHeading,
  recordingPlaybackInfo,
  recordingProgressSink,
  startRecordingPlayback,
} from './recordingPlayback';
import { clockTime } from './programme';
import { recordingTitle } from './recordingText';
import styles from './Recordings.module.css';

const route = getRouteApi('/_authed/_active/tv/recordings/$recordingId/play');

/** While the recording runs the page asks for it this often: its end stops the growing timeline. */
export const RUNNING_REFRESH_MS = 30_000;

/** Counts the players opened, so each one starts its own session (as the library's player). */
let playerMounts = 0;

/**
 * The playback of a TV recording (concept 32, 11 and 14.5; package 6 step B7): the library's
 * player with the source «Aufnahme» (N-9), full screen. The start (`startLiveRecordingPlayback`)
 * runs once per opened player and answers the playlist, the profile's position, the recorded time
 * and whether it still grows; the player resumes there (`at` of the address starts elsewhere: 0
 * is «Von Beginn ansehen»), reports its progress to `reportLiveRecordingProgress` every 10 s, at a
 * pause, the end and when the window closes, and the session ends with
 * `endLiveRecordingPlayback` when the player is left. A recording that runs shows «Laufende
 * Aufnahme» with its sentence, and its timeline reaches as far as it has been recorded (11.3,
 * DVR-013). Back leads to where the player was opened from, else to the recording's page.
 * Whether the profile may play it is the server's answer (404, 409, the limits; rule 12).
 */
export function RecordingPlayerPage() {
  const { recordingId } = route.useParams();
  // Full screen belongs to the document; it ends with the player route (as /play).
  useEffect(
    () => () => {
      if (document.fullscreenElement) void document.exitFullscreen().catch(() => undefined);
    },
    [],
  );
  return <RecordingPlayerView key={recordingId} recordingId={recordingId} />;
}

function RecordingPlayerView({ recordingId }: { recordingId: string }) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const { at } = route.useSearch();
  const navigate = route.useNavigate();
  const queryClient = useQueryClient();
  const goBack = useGoBack(paths.tvRecording(recordingId));
  const leaving = usePlayerLeaving();
  // Fixed for this player: where it starts, its own session, the start of the measurement.
  const [startAt] = useState(at);
  const [mount] = useState(() => (playerMounts += 1));
  const [openedAt] = useState(() => performance.now());

  const recording = useQuery({
    ...liveRecordingQuery(recordingId),
    // While it records, its end (and with it the end of the growing timeline) shows within 30 s.
    refetchInterval: (query) =>
      query.state.data?.state === 'recording' ? RUNNING_REFRESH_MS : false,
  });
  // The start makes a session (and may start a conversion): once per opened player, never again
  // on focus, reconnect or staleness, under a key outside `['live']`, which every change of the
  // recordings reads anew. Only a busy transcoder is retried, after the server's delay.
  const playback = useQuery({
    queryKey: ['recordingPlayback', recordingId, mount],
    queryFn: ({ signal }) => startRecordingPlayback(recordingId, signal),
    staleTime: Infinity,
    gcTime: 0,
    retry: (failureCount, error) => isTranscodeBusy(error) && failureCount < BUSY_RETRIES,
    retryDelay: (_failureCount, error) =>
      (isApiError(error) ? error.retryAfterMs : null) ?? BUSY_RETRY_FALLBACK_MS,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const started = playback.data;
  const shown = recording.data;
  useDocumentTitle(shown ? recordingTitle(shown) : t('liveTv.recordings.title'));

  // `at` starts this player only: once the session runs it leaves the address, so a reload
  // resumes where the profile stopped (as /play).
  const startedOk = playback.isSuccess;
  useEffect(() => {
    if (at === undefined || !startedOk) return;
    void navigate({ search: (previous) => ({ ...previous, at: undefined }), replace: true });
  }, [at, navigate, startedOk]);

  const sessionId = started?.sessionId;
  useStopPlaybackOnLeave(sessionId, endRecordingSession);
  // Progress changed while watching: the cards, rows and the page of the recording read anew.
  useEffect(
    () => () => {
      void queryClient.invalidateQueries({ queryKey: liveKey });
    },
    [queryClient],
  );

  // The player's start answer hangs on the recording's id and the session only: the title is
  // taken once, when it first arrives. The running recording is read again every 30 s, and its
  // match with the metadata services may change its title minutes after the start; a new answer
  // would rebuild the stream at the start position (W-2). The head follows the title (`heading`).
  const [infoTitle, setInfoTitle] = useState<string>();
  if (infoTitle === undefined && shown) setInfoTitle(recordingTitle(shown));
  const info = useMemo(
    () =>
      started && infoTitle !== undefined
        ? recordingPlaybackInfo(recordingId, infoTitle, started)
        : undefined,
    [recordingId, started, infoTitle],
  );
  const report = useMemo(
    () => (sessionId ? recordingProgressSink(sessionId) : undefined),
    [sessionId],
  );
  // Growing while the start said so and the recording still records (its page reads it again).
  const running = started?.growing === true && shown?.state === 'recording';
  const answeredAt = playback.dataUpdatedAt;
  const startedAtIso = shown?.startedAt ?? shown?.windowStart;
  const windowEnd = shown?.windowEnd;
  const growth = useMemo((): PlayerSourceGrowth | undefined => {
    if (!running || !started || !startedAtIso || !windowEnd) return undefined;
    return {
      availableMs: started.availableMs,
      at: answeredAt,
      capMs: Math.max(started.availableMs, Date.parse(windowEnd) - Date.parse(startedAtIso)),
      note: (
        <div className={styles.playerNote}>
          <p>
            <Chip tone="danger" icon="record">
              {t('liveTv.recordings.player.running')}
            </Chip>
          </p>
          {/* When it ends (design review W-4): the end of its window. */}
          <p className={styles.playerNoteEnd}>
            {t('liveTv.recordings.player.endsAt', {
              time: clockTime(Date.parse(windowEnd), locale),
            })}
          </p>
          <p>{t('liveTv.recordings.player.runningNote')}</p>
        </div>
      ),
      toEndLabel: t('liveTv.recordings.player.toEnd'),
    };
  }, [answeredAt, locale, running, started, startedAtIso, t, windowEnd]);
  const heading = useMemo(
    () => (shown ? recordingHeading(t, shown, locale) : undefined),
    [locale, shown, t],
  );
  const source = useMemo(
    (): PlayerSource | undefined =>
      report && heading
        ? {
            report,
            goneStatus: RECORDING_GONE_STATUS,
            reporting: RECORDING_REPORTING,
            heading,
            growth,
          }
        : undefined,
    [growth, heading, report],
  );
  const engine = useMemo(() => (started ? hlsEngine(browserPlatform()) : null), [started]);

  if (info && source && engine && engine !== 'unsupported') {
    return (
      <VideoPlayer
        key={info.playbackSessionId}
        info={info}
        engine={engine}
        openedAt={openedAt}
        onBack={goBack}
        leaving={leaving}
        startPositionMs={startAt}
        source={source}
      />
    );
  }

  const missing = isApiError(recording.error, 404) || isApiError(playback.error, 404);
  const errorCode =
    playback.isError && isApiError(playback.error) ? playback.error.code : undefined;
  const pending = !missing && !playback.isError && (playback.isPending || recording.isPending);
  return (
    <PlayerMessage onBack={goBack} errorCode={missing ? 'not_found' : errorCode}>
      {pending && !isTranscodeBusy(playback.failureReason) && (
        <p className={playerStyles.loading}>{t('player.loading')}</p>
      )}
      {pending && isTranscodeBusy(playback.failureReason) && (
        <Notice tone="info" title={t('player.busy.title')}>
          {t('player.busy.body')}
        </Notice>
      )}
      {missing && <Notice tone="info" title={t('liveTv.recordings.detail.notFound')} />}
      {!missing && playback.isError && <StartError error={playback.error} />}
      {!missing && !playback.isError && recording.isError && <StartError error={recording.error} />}
      {engine === 'unsupported' && (
        <Notice tone="warning" title={t('player.unsupported.title')}>
          <p>{t('player.unsupported.body')}</p>
        </Notice>
      )}
    </PlayerMessage>
  );
}
