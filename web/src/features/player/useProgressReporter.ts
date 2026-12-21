import type { Progress, ProgressEvent } from '@slouchcat/api-client';
import { useEffect, useRef, type RefObject } from 'react';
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
}

/**
 * Sends progress events for one playback: every 10 s while playing, on pause, on `ended`, when the
 * page is hidden and when the player is left (the last two with `keepalive`, so they survive the
 * page going away). `seq` rises per event; `playedMs` is wall-clock time actually spent playing
 * since the previous event (buffering and seeking do not count).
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
}: ReporterOptions): void {
  const seq = useRef(1);
  const answer = useRef(onProgress);
  const stopped = useRef(onStopped);
  useEffect(() => {
    answer.current = onProgress;
    stopped.current = onStopped;
  });
  const playedMs = useRef(0);
  const playingSince = useRef<number | null>(null);
  const started = useRef(false);

  useEffect(() => {
    const element = video.current;
    if (!enabled || !element) return;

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

    const send = (state: ProgressEvent['state'], keepalive = false) => {
      if (!started.current) return;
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
      sink(body, keepalive, itemId)
        .then((result) => {
          if (result.progress) answer.current?.(result.progress);
          if (result.stopped) stopped.current?.(result.stopped);
        })
        .catch(() => undefined);
    };

    const onPlaying = () => {
      started.current = true;
      startClock();
    };
    const onWaiting = () => stopClock();
    const onPause = () => {
      // When the video reaches its end the browser fires pause before ended; report only ended.
      if (element.ended) return;
      stopClock();
      send('paused');
    };
    const onEnded = () => {
      stopClock();
      send('ended');
    };
    const onHidden = () => {
      if (document.visibilityState === 'hidden') send(element.paused ? 'paused' : 'playing', true);
    };
    const onPageHide = () => send('paused', true);

    const interval = window.setInterval(() => {
      if (!element.paused && !element.ended) send('playing');
    }, PROGRESS_INTERVAL_MS);

    element.addEventListener('playing', onPlaying);
    element.addEventListener('waiting', onWaiting);
    element.addEventListener('pause', onPause);
    element.addEventListener('ended', onEnded);
    document.addEventListener('visibilitychange', onHidden);
    window.addEventListener('pagehide', onPageHide);

    return () => {
      window.clearInterval(interval);
      element.removeEventListener('playing', onPlaying);
      element.removeEventListener('waiting', onWaiting);
      element.removeEventListener('pause', onPause);
      element.removeEventListener('ended', onEnded);
      document.removeEventListener('visibilitychange', onHidden);
      window.removeEventListener('pagehide', onPageHide);
      // Leaving the player: report where the viewer stopped.
      if (!element.ended) send('paused', true);
    };
  }, [
    enabled,
    fallbackDurationMs,
    itemId,
    mediaFileId,
    playbackSessionId,
    reportRate,
    sink,
    video,
  ]);
}
