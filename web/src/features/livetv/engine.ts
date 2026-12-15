import type { HlsConfig } from 'hls.js';
import { browserPlatform, hlsEngine } from '@/features/player/capabilities';
import { readProblem, type LiveFailure } from './failure';

// The playback engine of live TV in the browser (concept 31, 11.3; decision 21.2 A): the
// existing hls.js (light build, its own chunk) where the classic MediaSource exists, the
// platform's own HLS player on the iPhone and iPad. One engine per player instance: a switch
// loads the new playlist into the same player, which ends the request before.

/** The request header that names the player instance (contract 1.59.0, `LivePlayerHeader`). */
export const PLAYER_HEADER = 'X-Slouchcat-Player';

const PLAYER_ID_CHARS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';

/** A random value for `X-Slouchcat-Player` (`[A-Za-z0-9_-]{1,64}`), one per player instance. */
export function newPlayerId(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(22));
  return Array.from(bytes, (byte) => PLAYER_ID_CHARS[byte % PLAYER_ID_CHARS.length]).join('');
}

/**
 * The buffer of a pause in the browser (12.1): hls.js keeps loading while paused until about this
 * much is stored, at 8 Mbit/s about one and a half minutes. The figure is the concept's [D Q11,
 * Q30], not measured; the browser may hold less [A].
 */
export const PAUSE_BUFFER_BYTES = 100 * 1000 * 1000;

/**
 * The longest a pause may store in time; the bytes above bound it first. Live, the small buffer
 * of LIVE_HLS_CONFIG applies again.
 */
export const PAUSE_MAX_BUFFER_S = 60 * 60;

/**
 * The buffer counts as full when what is stored ends this many segments short of the live edge
 * while paused: while hls.js still loads, it stays within about two of it.
 */
export const FULL_GAP_SEGMENTS = 4;

/**
 * A damaged picture (a decode error of the element, a fatal media error of hls.js) is skipped: the
 * player goes on at the fragment after the damaged one. At most this many such recoveries within
 * MEDIA_RECOVERY_WINDOW_MS, each one further on; the next damage ends the request as a disturbance
 * (5.7) and the page asks again at the live edge. Both figures are a choice, not measured.
 */
export const MEDIA_RECOVERIES = 3;
export const MEDIA_RECOVERY_WINDOW_MS = 30_000;

/** `MediaError.code` (the constants are missing outside a browser). */
const MEDIA_ERR_ABORTED = 1;
const MEDIA_ERR_SRC_NOT_SUPPORTED = 4;

/**
 * hls.js in the setting for live (11.3, [D Q30]): start two segments before the end of the
 * window, catch up through the playback rate (at most 1.03, the band of 11.1), jump back to the
 * start distance when the player lies more than three segments beyond it (11.1: «mehr als 5 s
 * über dem Ziel»), and a small buffer. The playlist's own retries are off: a refusal goes to the
 * sequence of attempts of the page (5.7), which also treats 429 like a 5xx (B.12).
 */
export const LIVE_HLS_CONFIG = {
  liveSyncDurationCount: 2,
  liveMaxLatencyDurationCount: 5,
  maxLiveSyncPlaybackRate: 1.03,
  lowLatencyMode: false,
  maxBufferLength: 10,
  maxMaxBufferLength: 20,
  maxBufferSize: PAUSE_BUFFER_BYTES,
  backBufferLength: 10,
  manifestLoadPolicy: {
    default: {
      // Above the server's longest cold start (a start point within 10 s, then the first segment
      // within 10 s), so the player gets its answer (the playlist or 503 live_no_signal).
      maxTimeToFirstByteMs: 25_000,
      maxLoadTimeMs: 30_000,
      timeoutRetry: null,
      errorRetry: null,
    },
  },
} satisfies Partial<HlsConfig>;

/** What the engine tells the page. */
export interface LiveEngineEvents {
  /** The picture runs. */
  onPicture(): void;
  /** The picture stopped and waits for data (a dropout). */
  onStall(): void;
  /** The request failed and the engine stopped. */
  onFailure(failure: LiveFailure): void;
}

export interface LiveEngine {
  /** Ends the request before and loads `url`; the old picture goes at once. */
  load(url: string): void;
  /** Ends the request; the picture goes. */
  stop(): void;
  /**
   * The picture stops and the engine keeps loading into its buffer (12.1); while behind live the
   * catch-up rule rests (no jump back to the live distance, no faster playback).
   */
  pause(): void;
  /** Plays on from where the picture stopped, still behind live. */
  resume(): void;
  /** Whether the buffer of the pause is full: loading stopped short of the live edge. */
  bufferFull(): boolean;
  /** Stops loading and keeps what is stored: the server ends the viewer, the slot goes free. */
  stopLoading(): void;
  /** To the live edge of `url` in the live setting again (after stopLoading, a new request). */
  goLive(url: string): void;
  destroy(): void;
}

export type LiveEngineFactory = (
  video: HTMLVideoElement,
  playerId: string,
  events: LiveEngineEvents,
) => Promise<LiveEngine>;

/** Sets the player header on a request of hls.js; opens it first (the header needs that). */
export function playerXhrSetup(playerId: string) {
  return (xhr: XMLHttpRequest, url: string) => {
    xhr.open('GET', url, true);
    xhr.setRequestHeader(PLAYER_HEADER, playerId);
  };
}

/** The status and the problem of a failed request of hls.js (its `networkDetails` is the XHR). */
export function failureOf(response: { code?: number } | undefined, details: unknown): LiveFailure {
  const status = response?.code;
  const body =
    typeof XMLHttpRequest !== 'undefined' &&
    details instanceof XMLHttpRequest &&
    (details.responseType === '' || details.responseType === 'text')
      ? details.responseText
      : null;
  return { ...(status ? { status } : {}), ...readProblem(body) };
}

/** Plays and reports the picture; a page without a gesture plays muted (the page offers sound). */
function watchPicture(video: HTMLVideoElement, events: LiveEngineEvents): () => void {
  const onPlaying = () => events.onPicture();
  const onWaiting = () => events.onStall();
  video.addEventListener('playing', onPlaying);
  video.addEventListener('waiting', onWaiting);
  return () => {
    video.removeEventListener('playing', onPlaying);
    video.removeEventListener('waiting', onWaiting);
  };
}

/** Starts the element; without a gesture of the viewer the browser allows it only muted. */
export function startPlaying(video: HTMLVideoElement): void {
  video.play().catch((error: unknown) => {
    if (error instanceof DOMException && error.name === 'NotAllowedError' && !video.muted) {
      video.muted = true;
      video.play().catch(() => {});
    }
  });
}

function clear(video: HTMLVideoElement) {
  video.removeAttribute('src');
  video.load();
}

function nativeEngine(video: HTMLVideoElement, events: LiveEngineEvents): LiveEngine {
  const unwatch = watchPicture(video, events);
  // The platform player tells no status: every failure is a disturbance (5.7).
  const onError = () => {
    if (video.getAttribute('src')) events.onFailure({});
  };
  video.addEventListener('error', onError);
  return {
    load: (url) => {
      video.src = url;
      startPlaying(video);
    },
    stop: () => clear(video),
    // The platform's player decides itself how long it holds a pause (12.2, «iPhone räumt den
    // Puffer selbst»); live is a new request at the edge.
    pause: () => video.pause(),
    resume: () => startPlaying(video),
    bufferFull: () => false,
    stopLoading: () => {},
    goLive: (url) => {
      video.src = url;
      startPlaying(video);
    },
    destroy: () => {
      unwatch();
      video.removeEventListener('error', onError);
      clear(video);
    },
  };
}

/** Where the stored picture ends, in media time; the current time without a buffer. */
function bufferedEnd(video: HTMLVideoElement): number {
  const { buffered, currentTime } = video;
  for (let index = 0; index < buffered.length; index += 1) {
    if (buffered.start(index) <= currentTime + 0.5 && buffered.end(index) >= currentTime) {
      return buffered.end(index);
    }
  }
  return currentTime;
}

async function hlsJsEngine(
  video: HTMLVideoElement,
  playerId: string,
  events: LiveEngineEvents,
): Promise<LiveEngine> {
  const { default: Hls } = await import('hls.js/light');
  const hls = new Hls({ ...LIVE_HLS_CONFIG, xhrSetup: playerXhrSetup(playerId) });
  const unwatch = watchPicture(video, events);
  let loading = true;
  let quotaFull = false;
  /** The viewer paused (12.1): a recovery starts no playback. */
  let paused = false;
  /** The failure is reported: nothing more until the next request. */
  let failed = false;
  /** The element's error already handled: its two signals (element, hls.js) are one event. */
  let handled: MediaError | null = null;
  /** When the recoveries of this request happened (ms), for MEDIA_RECOVERIES. */
  let recoveries: number[] = [];
  /** The first fragment loaded in this request: at a fresh start it holds the damage. */
  let firstSn = -1;
  /** The fragment the last recovery went on at: the next one goes further. */
  let skippedTo = -1;
  /** The fragment a recovery waits for when it is not in the playlist yet. */
  let waitingFor: number | null = null;
  /** After a recovery until the first fragment is buffered: the empty buffer is not «full». */
  let refilling = false;
  const freshRequest = () => {
    failed = false;
    handled = null;
    recoveries = [];
    firstSn = skippedTo = -1;
    waitingFor = null;
    refilling = false;
  };
  const fail = (failure: LiveFailure) => {
    if (failed) return;
    failed = true;
    waitingFor = null;
    hls.stopLoad();
    events.onFailure(failure);
  };
  /**
   * Skips a damaged picture. The element takes no more data after its error, so hls.js gets a new
   * MediaSource (detachMedia, attachMedia, as recoverMediaError does), but loads on with
   * startLoad(position) at the fragment after the damaged one rather than at the current time,
   * which loaded the same damage again. The damaged fragment is the latest of the one that holds
   * the picture, the first one of the request (a fresh start) and the one the last recovery went
   * on at. The setting (live or pause) stays; in a pause nothing plays and the stored buffer is
   * gone with the element's error, hls.js refills it from the next fragment on.
   */
  const recover = () => {
    const now = Date.now();
    recoveries = recoveries.filter((at) => now - at < MEDIA_RECOVERY_WINDOW_MS);
    const details = hls.latestLevelDetails;
    const time = video.currentTime;
    const holding = details?.fragments.find((f) => f.start <= time && time < f.start + f.duration);
    const damaged = Math.max(holding?.sn ?? -1, firstSn, skippedTo);
    // Loading stopped (a full pause buffer), nothing to skip, or too often: a new request (5.7).
    if (!loading || !details || damaged < 0 || recoveries.length >= MEDIA_RECOVERIES) {
      fail({ damaged: true });
      return;
    }
    recoveries.push(now);
    refilling = true;
    const next = details.fragments.find((f) => f.sn > damaged);
    skippedTo = next?.sn ?? damaged + 1;
    hls.detachMedia();
    hls.attachMedia(video);
    if (next) {
      hls.startLoad(next.start);
    } else {
      // Not in the playlist yet: the playlist reloads, no fragment loads (the last one is the
      // damaged one) until LEVEL_UPDATED lists it, as at the live edge.
      waitingFor = skippedTo;
      hls.startLoad(details.edge);
      hls.pauseBuffering();
    }
    if (!paused) {
      events.onStall();
      startPlaying(video);
    }
  };
  /** A media error from the element or from hls.js: one event per error of the element. */
  const mediaFailed = () => {
    const { error } = video;
    if (failed || (error && error === handled)) return;
    handled = error;
    // The element cannot play the stream at all: final («hier nicht abspielbar»).
    if (error?.code === MEDIA_ERR_SRC_NOT_SUPPORTED) fail({ media: true });
    else recover();
  };
  const onElementError = () => {
    if (video.error && video.error.code !== MEDIA_ERR_ABORTED) mediaFailed();
  };
  // The live setting: the small buffer and the catch-up rule of 11.3.
  const liveSetting = () => {
    hls.config.maxMaxBufferLength = LIVE_HLS_CONFIG.maxMaxBufferLength;
    hls.config.liveMaxLatencyDuration = undefined;
    hls.config.maxLiveSyncPlaybackRate = LIVE_HLS_CONFIG.maxLiveSyncPlaybackRate;
    quotaFull = false;
  };
  hls.on(Hls.Events.MANIFEST_PARSED, () => startPlaying(video));
  hls.on(Hls.Events.FRAG_LOADED, (_event, { frag }) => {
    if (firstSn < 0 && typeof frag.sn === 'number') firstSn = frag.sn;
  });
  hls.on(Hls.Events.FRAG_BUFFERED, () => {
    refilling = false;
  });
  hls.on(Hls.Events.LEVEL_UPDATED, (_event, { details }) => {
    const sn = waitingFor;
    if (sn === null) return;
    const next = details.fragments.find((f) => f.sn >= sn);
    if (!next) return;
    waitingFor = null;
    hls.startLoad(next.start);
  });
  // A codec the browser cannot decode at all: no attempt changes it, final («nicht abspielbar»).
  const codecErrors = new Set<string>([
    Hls.ErrorDetails.MANIFEST_INCOMPATIBLE_CODECS_ERROR,
    Hls.ErrorDetails.BUFFER_INCOMPATIBLE_CODECS_ERROR,
    Hls.ErrorDetails.BUFFER_ADD_CODEC_ERROR,
  ]);
  hls.on(Hls.Events.ERROR, (_event, data) => {
    // The browser refused more data for the buffer: in a pause that is a full buffer (12.2).
    if (data.details === Hls.ErrorDetails.BUFFER_FULL_ERROR && video.paused) quotaFull = true;
    if (!data.fatal) return;
    if (data.type === Hls.ErrorTypes.MEDIA_ERROR) {
      if (codecErrors.has(data.details)) {
        fail({ media: true });
        return;
      }
      // About a fragment a recovery already went past: that damage is handled.
      const sn = data.frag?.sn;
      if (typeof sn === 'number' && sn < skippedTo) return;
      mediaFailed();
      return;
    }
    fail(failureOf(data.response, data.networkDetails));
  });
  return {
    load: (url) => {
      freshRequest();
      paused = false;
      liveSetting();
      loading = true;
      video.addEventListener('error', onElementError);
      if (!hls.media) hls.attachMedia(video);
      hls.loadSource(url);
    },
    stop: () => {
      video.removeEventListener('error', onElementError);
      paused = false;
      waitingFor = null;
      liveSetting();
      hls.stopLoad();
      hls.detachMedia();
      clear(video);
    },
    pause: () => {
      paused = true;
      // The bytes of PAUSE_BUFFER_BYTES bound the buffer now; nothing jumps back to live.
      hls.config.maxMaxBufferLength = PAUSE_MAX_BUFFER_S;
      hls.config.liveMaxLatencyDuration = Infinity;
      hls.config.maxLiveSyncPlaybackRate = 1;
      video.pause();
    },
    resume: () => {
      paused = false;
      startPlaying(video);
    },
    bufferFull: () => {
      if (!loading) return true;
      if (quotaFull) return true;
      if (refilling) return false;
      const edge = hls.liveSyncPosition;
      const segment = hls.latestLevelDetails?.targetduration;
      if (edge === null || !segment) return false;
      return edge - bufferedEnd(video) > FULL_GAP_SEGMENTS * segment;
    },
    stopLoading: () => {
      loading = false;
      hls.stopLoad();
    },
    goLive: (url) => {
      paused = false;
      liveSetting();
      if (!loading) {
        // The request ended with the full buffer: a new one, which starts at the live edge.
        freshRequest();
        loading = true;
        hls.loadSource(url);
        return;
      }
      const edge = hls.liveSyncPosition;
      if (edge !== null) video.currentTime = edge;
      startPlaying(video);
    },
    destroy: () => {
      unwatch();
      video.removeEventListener('error', onElementError);
      hls.destroy();
      clear(video);
    },
  };
}

/** The engine this browser plays HLS with; null without one (the page says «nicht abspielbar»). */
export const createLiveEngine: LiveEngineFactory = async (video, playerId, events) => {
  switch (hlsEngine(browserPlatform())) {
    case 'native':
      return nativeEngine(video, events);
    case 'hlsjs':
      return hlsJsEngine(video, playerId, events);
    default:
      throw new LiveUnsupported();
  }
};

/** The browser plays no HLS at all. */
export class LiveUnsupported extends Error {
  constructor() {
    super('this browser cannot play HLS');
    this.name = 'LiveUnsupported';
  }
}
