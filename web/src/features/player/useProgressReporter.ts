import type { Progress, ProgressEvent } from '@slouchcat/api-client';
import { useCallback, useEffect, useRef, type RefObject } from 'react';
import { api } from '@/api/client';
import type { EndedReason } from './VideoPlayer';

/** Interval of `playing` events while the video runs (plan 3.4 step 7). */
export const PROGRESS_INTERVAL_MS = 10_000;

/**
 * What the server answered to one progress event: the merged progress of a title (the library),
 * or that it ended the playback (`stopped`, a source with its own reports: concept 32, 11.5).
 */
export interface ReportAnswer {
  progress?: Progress;
  stopped?: EndedReason;
}

/**
 * Where a progress event goes. The library's titles post it to `reportProgress` (the default);
 * another source (a TV recording, N-9) sends it to its own operation.
 */
export type ProgressSink = (
  event: ProgressEvent,
  keepalive: boolean,
  itemId: string,
) => Promise<ReportAnswer>;

/** The library's sink: `POST /items/{id}/progress`, the merged progress as the answer. */
const titleSink: ProgressSink = (body, keepalive, itemId) =>
  api
    .POST('/items/{id}/progress', { params: { path: { id: itemId } }, body, keepalive })
    .then(({ data }) => (data ? { progress: data } : {}));

interface ReporterOptions {
  itemId: string;
  mediaFileId: string;
  /** The playback session the events belong to (stream overview, W-6). */
  playbackSessionId: string;
  /** Duration from the media file, used until the element knows its own. */
  fallbackDurationMs: number;
  /** The <video> or <audio> element. */
  video: RefObject<HTMLMediaElement | null>;
  /** False until the media element is mounted. */
  enabled: boolean;
  /**
   * Send the element's speed with every event (audio, H-3): the server keeps it per profile and
   * title, so a change goes up with the next event.
   */
  reportRate?: boolean;
  /** The server's answer to an event (merged progress, today's watch time of K-5). */
  onProgress?: (progress: Progress) => void;
  /** Another destination than the library's `reportProgress` (a TV recording, N-9). */
  send?: ProgressSink;
  /** The sink said the server ended the playback (only a source with its own reports does). */
  onStopped?: (reason: EndedReason) => void;
  /**
   * A source whose stream needs a recent report (a TV recording: no piece after 60 s without one,
   * the session ends after 2 minutes without any request; concept 32, 11.3 and 11.5). Then the
   * reporter also reports `paused` while the picture stands, whenever the last report is this old,
   * and at once on play and seek when it is older. Absent for the library: nothing changes there.
   */
  reportEveryMs?: number;
  /**
   * The playback of a source ended (by the server) or failed: its duty to report is over, and no
   * event sends anything more, nor does leaving the player (the session must not be kept alive;
   * the source ends it its own way). Absent for the library: nothing changes there.
   */
  finished?: boolean;
}

/** Sends a report of the current state now; resolves once the sink answered (or failed). */
export type ReportNow = () => Promise<void>;

/**
 * Sends progress events for one playback: every 10 s while playing, on pause, on `ended`, when the
 * page is hidden and when the player is left (the last two with `keepalive`, so they survive the
 * page going away). `seq` rises per event; `playedMs` is wall-clock time actually spent playing
 * since the previous event (buffering and seeking do not count). With `reportEveryMs` (a source
 * with a duty to report) also while paused and at once on play and seek, see there.
 *
 * Returns a function that reports now and resolves when the sink answered: a source's stream that
 * refused a piece for want of a report loads on after it (VideoPlayer).
 */
export function useProgressReporter({
  itemId,
  mediaFileId,
  playbackSessionId,
  fallbackDurationMs,
  video,
  enabled,
  reportRate = false,
  onProgress,
  send: sink = titleSink,
  onStopped,
  reportEveryMs,
  finished = false,
}: ReporterOptions): ReportNow {
  const seq = useRef(1);
  const reportNow = useRef<ReportNow>(() => Promise.resolve());
  /** Date.now() of the last report sent (the duty to report of a source). */
  const lastSentAt = useRef(0);
  const answer = useRef(onProgress);
  const stopped = useRef(onStopped);
  // Read by the timer: a change must not restart the effect (its cleanup reports).
  const over = useRef(finished);
  useEffect(() => {
    answer.current = onProgress;
    stopped.current = onStopped;
    over.current = finished;
  });
  const playedMs = useRef(0);
  const playingSince = useRef<number | null>(null);
  const started = useRef(false);

  useEffect(() => {
    const element = video.current;
    if (!enabled || !element) return;
    // The start of the playback counts as its first report on the server (concept 32, 11.5).
    lastSentAt.current = Date.now();

    const stopClock = () => {
      if (playingSince.current !== null) {
        playedMs.current += performance.now() - playingSince.current;
        playingSince.current = null;
      }
    };
    const startClock = () => {
      stopClock();
      playingSince.current = performance.now();
    };

    // The duty to report of a source also holds before the first frame played (autoplay blocked),
    // once the element knows where it stands (after the jump to the resume position).
    const mayReport = () =>
      started.current ||
      (reportEveryMs !== undefined && element.readyState >= HTMLMediaElement.HAVE_METADATA);
    const send = (state: ProgressEvent['state'], keepalive = false): Promise<void> => {
      // After the end of a source's playback nothing reports: pause, hiding, leaving the page and
      // the player only kept its session alive (hint 16). The library never sets `finished`.
      if (over.current || !mayReport()) return Promise.resolve();
      lastSentAt.current = Date.now();
      const running = playingSince.current !== null;
      stopClock();
      const body: ProgressEvent = {
        mediaFileId,
        playbackSessionId,
        positionMs: Math.max(0, Math.round(element.currentTime * 1000)),
        durationMs: Number.isFinite(element.duration)
          ? Math.round(element.duration * 1000)
          : fallbackDurationMs,
        playedMs: Math.round(playedMs.current),
        seq: seq.current,
        state,
        clientTime: new Date().toISOString(),
        ...(reportRate ? { playbackRate: Math.round(element.playbackRate * 100) / 100 } : {}),
      };
      seq.current += 1;
      playedMs.current = 0;
      if (running) startClock();
      // Progress is best effort: a lost event is repaired by the next one.
      return sink(body, keepalive, itemId)
        .then((result) => {
          if (result.progress) answer.current?.(result.progress);
          if (result.stopped) stopped.current?.(result.stopped);
        })
        .catch(() => undefined);
    };
    const stateNow = (): ProgressEvent['state'] => (element.paused ? 'paused' : 'playing');
    /** The duty to report: the last report is at least `reportEveryMs` old. */
    const due = () =>
      reportEveryMs !== undefined && Date.now() - lastSentAt.current >= reportEveryMs;
    reportNow.current = () => send(stateNow());

    const onPlaying = () => {
      started.current = true;
      startClock();
    };
    // Resuming or seeking after a long pause asks for a piece at once: report before it does.
    const onResume = () => {
      if (!over.current && due()) void send(stateNow());
    };
    const onWaiting = () => stopClock();
    const onPause = () => {
      // When the video reaches its end the browser fires pause before ended; report only ended.
      if (element.ended) return;
      stopClock();
      void send('paused');
    };
    const onEnded = () => {
      stopClock();
      void send('ended');
    };
    const onHidden = () => {
      if (document.visibilityState === 'hidden') void send(stateNow(), true);
    };
    const onPageHide = () => void send('paused', true);

    // One timer for the life of the player: `playing` every 10 s; with a duty to report also
    // `paused` (no played time) whenever the last report is that old.
    const interval = window.setInterval(() => {
      if (element.ended || over.current) return;
      if (!element.paused) void send('playing');
      else if (due()) void send('paused');
    }, PROGRESS_INTERVAL_MS);

    element.addEventListener('playing', onPlaying);
    if (reportEveryMs !== undefined) {
      element.addEventListener('play', onResume);
      element.addEventListener('seeking', onResume);
    }
    element.addEventListener('waiting', onWaiting);
    element.addEventListener('pause', onPause);
    element.addEventListener('ended', onEnded);
    document.addEventListener('visibilitychange', onHidden);
    window.addEventListener('pagehide', onPageHide);

    return () => {
      window.clearInterval(interval);
      reportNow.current = () => Promise.resolve();
      element.removeEventListener('playing', onPlaying);
      element.removeEventListener('play', onResume);
      element.removeEventListener('seeking', onResume);
      element.removeEventListener('waiting', onWaiting);
      element.removeEventListener('pause', onPause);
      element.removeEventListener('ended', onEnded);
      document.removeEventListener('visibilitychange', onHidden);
      window.removeEventListener('pagehide', onPageHide);
      // Leaving the player: report where the viewer stopped.
      if (!element.ended) void send('paused', true);
    };
  }, [
    enabled,
    fallbackDurationMs,
    itemId,
    mediaFileId,
    playbackSessionId,
    reportEveryMs,
    reportRate,
    sink,
    video,
  ]);
  return useCallback(() => reportNow.current(), []);
}
