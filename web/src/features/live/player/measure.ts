import type { components } from '@slouchcat/api-client';

// The measuring hooks of the live player (concept 28, 05 section 8.5, 17 section 6.3, AK-L-086):
// per switch t0 (the command, monotonic clock), the answer of the server with its partial times
// from the header `Server-Timing`, the playlist and the first segment loaded, and t1 (the first
// presented frame of the new channel: `requestVideoFrameCallback`, else the event «playing»).
// Nothing is shown and nothing is sent: the values go into `window.__slouchcatLiveTimings`, and
// only when a measuring run created that array before the page loaded (Playwright's
// `addInitScript`). Without it every call returns at once. No target value (Z-10).

export type LiveTuneDirection = NonNullable<components['schemas']['LiveTuneRequest']['direction']>;

export interface LiveZapTiming {
  channelId: number;
  direction: LiveTuneDirection;
  /** `performance.now()` of the command. */
  t0: number;
  /** The answer of `createLiveSession` or `tuneLiveSession` arrived. */
  answered?: number;
  tune?: number;
  /** The partial times of the server in milliseconds (`admit`, `receive`, … `total`). */
  server?: Record<string, number>;
  /** The playlist of the tune is loaded. */
  listLoaded?: number;
  /** The first segment of the tune is loaded. */
  firstSegment?: number;
  /** The first presented frame of the tune. */
  t1?: number;
  /** Where t1 comes from: a presented frame or, without `requestVideoFrameCallback`, «playing». */
  t1Source?: 'frame' | 'playing';
}

declare global {
  interface Window {
    /** Created by a measuring run only (e2e, benchmark); the player then appends one per switch. */
    __slouchcatLiveTimings?: LiveZapTiming[];
  }
}

const buffer = (): LiveZapTiming[] | undefined => {
  const timings = typeof window === 'undefined' ? undefined : window.__slouchcatLiveTimings;
  return Array.isArray(timings) ? timings : undefined;
};

/** Whether a measuring run listens. */
export const measuring = () => buffer() !== undefined;

/**
 * The partial times of a `Server-Timing` header: `admit;dur=1.2, receive;dur=30` gives
 * `{ admit: 1.2, receive: 30 }`. Entries without a duration and unknown parameters are skipped.
 */
export function parseServerTiming(header: string | null | undefined): Record<string, number> {
  const times: Record<string, number> = {};
  if (!header) return times;
  for (const entry of header.split(',')) {
    const [name, ...params] = entry.split(';').map((part) => part.trim());
    if (!name || !/^[A-Za-z0-9_.-]+$/.test(name)) continue;
    for (const param of params) {
      const match = /^dur=("?)([0-9]+(?:\.[0-9]+)?)\1$/.exec(param);
      if (match) times[name] = Number(match[2]);
    }
  }
  return times;
}

/**
 * The hooks of one player: the controller reports the command, the answer and the loads, the
 * video element the first frame. The entry of a command lands in the buffer once the server
 * answered for its channel, so fast zapping records only the switches that were tuned.
 */
export class LiveMeter {
  private pending: LiveZapTiming | null = null;
  private current: LiveZapTiming | null = null;

  command(channelId: number, direction: LiveTuneDirection, at: number): void {
    if (!measuring()) return;
    this.pending = { channelId, direction, t0: at };
  }

  answer(channelId: number, tune: number, serverTiming: string | undefined, at: number): void {
    const timings = buffer();
    const entry = this.pending;
    if (!timings || !entry || entry.channelId !== channelId) return;
    this.pending = null;
    entry.answered = at;
    entry.tune = tune;
    entry.server = parseServerTiming(serverTiming);
    this.current = entry;
    timings.push(entry);
  }

  /** The playlist or the first segment of `tune` is loaded. */
  loaded(tune: number, what: 'list' | 'segment', at: number): void {
    const entry = this.current;
    if (!entry || entry.tune !== tune || !measuring()) return;
    if (what === 'list') entry.listLoaded ??= at;
    else entry.firstSegment ??= at;
  }

  /** The first frame of `tune` is on screen. */
  frame(tune: number, at: number, source: 'frame' | 'playing'): void {
    const entry = this.current;
    if (!entry || entry.tune !== tune || entry.t1 !== undefined || !measuring()) return;
    entry.t1 = at;
    entry.t1Source = source;
  }

  /**
   * Waits for the first presented frame of `tune` on `video` (when the browser can tell). With
   * `afterSegment` (hls.js reports its loads) a frame counts only once a segment of the tune is
   * loaded, so a frame still buffered from the old channel never ends the measurement.
   */
  watchFrame(video: HTMLVideoElement | null, tune: number, afterSegment: boolean): void {
    if (!video || !measuring() || typeof video.requestVideoFrameCallback !== 'function') return;
    const wait = () =>
      video.requestVideoFrameCallback((_now, metadata) => {
        const entry = this.current;
        if (!entry || entry.tune !== tune || entry.t1 !== undefined) return;
        if (afterSegment && entry.firstSegment === undefined) wait();
        else this.frame(tune, metadata.presentationTime, 'frame');
      });
    wait();
  }
}
