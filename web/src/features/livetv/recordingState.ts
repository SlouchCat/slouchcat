import type { LiveRecording } from './queries';

// What the pages of the recordings (card, page of a recording, series) read alike from a
// recording (code review B5/B6, hints 6 and 9): the tone of its state word, its season and episode.

/** The tone of the state word of a recording (14.4). */
export const RECORDING_STATE_TONE = {
  planned: 'outline',
  waiting: 'warning',
  recording: 'danger',
  completed: 'success',
  incomplete: 'warning',
  failed: 'danger',
  cancelled: 'neutral',
} as const satisfies Record<LiveRecording['state'], string>;

/**
 * Season and episode of a recording, both from one source: its match when that names either,
 * else the programme data. Mixed («Staffel» of the match, «Folge» of the programme) they would
 * name an episode that does not exist (hint 6).
 */
export function recordingEpisodeNumbers(recording: LiveRecording): {
  season?: number;
  episode?: number;
} {
  const metadata = recording.metadata;
  if (metadata && (metadata.season !== undefined || metadata.episode !== undefined)) {
    return { season: metadata.season, episode: metadata.episode };
  }
  return { season: recording.programme?.season, episode: recording.programme?.episode };
}
