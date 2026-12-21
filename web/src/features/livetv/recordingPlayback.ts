import type { components, PlaybackInfo } from '@slouchcat/api-client';
import type { TFunction } from 'i18next';
import { api, request } from '@/api/client';
import { paths } from '@/app/paths';
import { formatDate } from '@/lib/format';
import { deviceCapabilities } from '../player/capabilities';
import type { PlayerSourceHeading } from '../player/playerSource';
import type { EndSession } from '../player/usePlaybackSession';
import type { ProgressSink } from '../player/useProgressReporter';
import type { LiveRecording } from './queries';
import { recordingTitle } from './recordingText';

// The playback of a TV recording (concept 32, 11 and 14.5; package 6 step B7): the library's
// player with the source «Aufnahme» (N-9). The server decides the form and whether the profile may
// play it (rule 12); these are its calls and the words the player shows.

export type LiveRecordingPlayback = components['schemas']['LiveRecordingPlayback'];

/** `startLiveRecordingPlayback`: the device's capabilities in, the session and its playlist out. */
export const startRecordingPlayback = (recordingId: string, signal?: AbortSignal) =>
  request(
    api.POST('/live/recordings/{recordingId}/play', {
      params: { path: { recordingId } },
      body: { capabilities: deviceCapabilities() },
      signal,
    }),
  );

/**
 * The player's progress events for `reportLiveRecordingProgress` (11.5): position, played time,
 * the state and the number of the report. 403 (the daily watch time is used up) and 404 (the
 * session is gone: another login, the recording went or is hidden now) end the playback.
 */
export const recordingProgressSink =
  (sessionId: string): ProgressSink =>
  async (event, keepalive) => {
    const { response } = await api.POST('/live/recordings/sessions/{sessionId}/progress', {
      params: { path: { sessionId } },
      body: {
        seq: event.seq,
        positionMs: event.positionMs,
        playedMs: event.playedMs,
        state: event.state,
      },
      keepalive,
    });
    if (response.status === 403) return { stopped: 'limit' };
    if (response.status === 404) return { stopped: 'admin' };
    return {};
  };

/** `endLiveRecordingPlayback` with `keepalive`, so it outlives a closed window. */
export const endRecordingSession: EndSession = (sessionId) =>
  api.DELETE('/live/recordings/sessions/{sessionId}', {
    params: { path: { sessionId } },
    keepalive: true,
  });

/** «S01E04» of a recording: its match, else its programme data; undefined when unknown. */
export function recordingEpisodeCode(t: TFunction, recording: LiveRecording): string | undefined {
  const season = recording.metadata?.season ?? recording.programme?.season;
  const episode = recording.metadata?.episode ?? recording.programme?.episode;
  if (season === undefined || episode === undefined) return undefined;
  return t('item.episodeCode', {
    season: String(season).padStart(2, '0'),
    episode: String(episode).padStart(2, '0'),
  });
}

/**
 * The head of the player: the title of the recording, under it the episode («S01E04 · Titel»),
 * else the channel and the day.
 */
export function recordingHeading(
  t: TFunction,
  recording: LiveRecording,
  locale: string,
): PlayerSourceHeading {
  const code = recordingEpisodeCode(t, recording);
  const episodeTitle = recording.metadata?.episodeTitle ?? recording.programme?.subtitle;
  const episodeLine = [code, episodeTitle].filter(Boolean).join(t('format.separator'));
  return {
    title: recordingTitle(recording),
    subtitle:
      episodeLine ||
      [recording.channelName, formatDate(recording.start, locale)].join(t('format.separator')),
  };
}

/**
 * The recording as the player's start answer: the player reads its stream, ids and resume
 * position from it (only primitives and the start's answer, so a refetch of the recording does not
 * make a new answer and restart the stream). A recording has no versions, tracks to choose, qualities, chapters or
 * segments (14.5: no choice of quality), so those are empty; the words of the head come from the
 * source (`recordingHeading`), not from `item`. While it grows, its length is open (0), so the
 * resume position is never taken for the end of the file.
 */
export function recordingPlaybackInfo(
  recordingId: string,
  title: string,
  playback: LiveRecordingPlayback,
): PlaybackInfo {
  return {
    mode: 'hls',
    mediaKind: 'video',
    item: { id: recordingId, kind: 'movie', title, images: {}, inWatchlist: false },
    mediaFile: {
      id: playback.sessionId,
      container: playback.form === 'original' ? 'ts' : 'mp4',
      sizeBytes: 0,
      available: true,
      durationMs: playback.growing ? 0 : playback.availableMs,
    },
    streamUrl: playback.playlistUrl,
    resumePositionMs: playback.positionMs,
    playbackSessionId: playback.sessionId,
    tracks: { mediaFileId: playback.sessionId, audio: [], subtitles: [] },
    selection: {},
    qualities: [],
    chapters: [],
    segments: {},
  };
}

/** States with recorded data the server may play (11.3: also a recording that still runs). */
const PLAYABLE: readonly LiveRecording['state'][] = [
  'recording',
  'completed',
  'incomplete',
  'cancelled',
];

/** The start of a recording's playback: the words of its button and where it goes. */
export interface RecordingPlayTarget {
  label: string;
  href: string;
  /** «Von Beginn ansehen» beside «Fortsetzen». */
  restartHref?: string;
}

/**
 * What «Abspielen» does for a recording (14.4, 14.5): «Fortsetzen» where the profile stopped
 * (`progress`, not finished), «Von Beginn ansehen» for one that still runs and was not begun,
 * else «Abspielen» from the start. Undefined for a recording without data to play (planned,
 * waiting, failed, its file missing): the server would refuse it with 409 anyway (rule 12).
 */
export function recordingPlayTarget(
  t: TFunction,
  recording: LiveRecording,
): RecordingPlayTarget | undefined {
  if (!PLAYABLE.includes(recording.state) || recording.fileMissing) return undefined;
  const progress = recording.progress;
  const fromStart = paths.tvRecordingPlay(recording.id, 0);
  if (progress && !progress.completed && progress.positionMs > 0) {
    return {
      label: t('liveTv.recordings.play.resume'),
      href: paths.tvRecordingPlay(recording.id),
      restartHref: fromStart,
    };
  }
  if (recording.state === 'recording') {
    return { label: t('liveTv.recordings.play.fromStart'), href: fromStart };
  }
  // Seen to its end: again from the start; else where the server keeps the position (0).
  return {
    label: t('liveTv.recordings.play.play'),
    href: progress?.completed ? fromStart : paths.tvRecordingPlay(recording.id),
  };
}
