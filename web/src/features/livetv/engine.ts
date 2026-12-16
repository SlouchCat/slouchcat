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
 * über dem Ziel»), and a small buffer. hls.js retries nothing itself, neither the first playlist
 * nor its reloads nor a segment or init part (its defaults retry those up to 2 and 6 times, with
 * waits up to 8 s): a refusal and a timeout go to the sequence of attempts of the page at once
 * (5.7: at once, after 0.5, 1, 2 s, then every 5 s), which also treats 429 like a 5xx (B.12). The
 * times of the reloads and the segments are those of hls.js 1.7.
 */
export const LIVE_HLS_CONFIG = {
  liveSyncDurationCount: 2,
  liveMaxLatencyDurationCount: 5,
  maxLiveSyncPlaybackRate: 1.03,
  lowLatencyMode: false,
  maxBufferLength: 10,
  maxMaxBufferLength: 20,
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
  playlistLoadPolicy: {
    default: {
      maxTimeToFirstByteMs: 10_000,
      maxLoadTimeMs: 20_000,
      timeoutRetry: null,
      errorRetry: null,
    },
  },
  fragLoadPolicy: {
    default: {
      maxTimeToFirstByteMs: 10_000,
      maxLoadTimeMs: 120_000,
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
  /** The playlist ended (`#EXT-X-ENDLIST`): the pause store stopped writing (package 11). */
  onEndList(): void;
  /** The picture played to the end of an ended playlist: what the pause stored is played. */
  onEnded(): void;
}

export interface LiveEngine {
  /**
   * The value of `X-Slouchcat-Player` on the requests of this engine; null: it sends none (the
   * platform's own HLS player cannot set a header), so the server keys its requests to the login
   * session as the player, and the pause control must name no player either.
   */
  readonly player: string | null;
  /**
   * Ends the request before and loads `url`; the old picture goes at once. `behind`: the playlist
   * comes from the pause store of the server, so the catch-up rule rests from the start.
   */
  load(url: string, behind?: boolean): void;
  /** Ends the request; the picture goes. */
  stop(): void;
  /**
   * The picture stops and the engine loads nothing (package 11: the server stores the pause);
   * from now on the catch-up rule rests (no jump to the live distance, no faster playback).
   */
  pause(): void;
  /** Loads on from where loading stopped and plays on from where the picture stopped. */
  resume(): void;
  /** The live setting again in the same request (a refused pause, a pause the server lost). */
  live(): void;
  /** A new request at the live edge of `url` in the live setting (the pause ended). */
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
  const onEnded = () => events.onEnded();
  video.addEventListener('playing', onPlaying);
  video.addEventListener('waiting', onWaiting);
  video.addEventListener('ended', onEnded);
  return () => {
    video.removeEventListener('playing', onPlaying);
    video.removeEventListener('waiting', onWaiting);
    video.removeEventListener('ended', onEnded);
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
    player: null,
    load: (url) => {
      video.src = url;
      startPlaying(video);
    },
    stop: () => clear(video),
    // The platform's player loads as it likes while paused; what it asks for comes from the pause
    // store of the server. Live is a new request at the edge.
    pause: () => video.pause(),
    resume: () => startPlaying(video),
    live: () => {},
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

async function hlsJsEngine(
  video: HTMLVideoElement,
  playerId: string,
  events: LiveEngineEvents,
): Promise<LiveEngine> {
  const { default: Hls } = await import('hls.js/light');
  const hls = new Hls({ ...LIVE_HLS_CONFIG, xhrSetup: playerXhrSetup(playerId) });
  const unwatch = watchPicture(video, events);
  /** The viewer paused (package 11): nothing loads, a recovery starts no playback. */
  let paused = false;
  /** How loading goes on after a recovery during the pause; null: where it stopped. */
  let resumeLoad: (() => void) | null = null;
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
  const freshRequest = () => {
    failed = false;
    handled = null;
    recoveries = [];
    firstSn = skippedTo = -1;
    waitingFor = null;
    resumeLoad = null;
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
   * on at. The setting (live or pause) stays. In a pause nothing plays and nothing loads: loading
   * goes on at that fragment with resume(), from the pause store of the server, so the pause
   * stays.
   */
  const recover = () => {
    const now = Date.now();
    recoveries = recoveries.filter((at) => now - at < MEDIA_RECOVERY_WINDOW_MS);
    const details = hls.latestLevelDetails;
    const time = video.currentTime;
    const holding = details?.fragments.find((f) => f.start <= time && time < f.start + f.duration);
    const damaged = Math.max(holding?.sn ?? -1, firstSn, skippedTo);
    // Nothing to skip, or too often: a new request (5.7).
    if (!details || damaged < 0 || recoveries.length >= MEDIA_RECOVERIES) {
      fail({ damaged: true });
      return;
    }
    recoveries.push(now);
    const next = details.fragments.find((f) => f.sn > damaged);
    skippedTo = next?.sn ?? damaged + 1;
    hls.detachMedia();
    hls.attachMedia(video);
    const goOn = () => {
      if (next) {
        hls.startLoad(next.start);
      } else {
        // Not in the playlist yet: the playlist reloads, no fragment loads (the last one is the
        // damaged one) until LEVEL_UPDATED lists it, as at the live edge.
        waitingFor = skippedTo;
        hls.startLoad(details.edge);
        hls.pauseBuffering();
      }
    };
    if (paused) {
      resumeLoad = goOn;
      return;
    }
    goOn();
    events.onStall();
    startPlaying(video);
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
  // The live setting: the catch-up rule of 11.3.
  const liveSetting = () => {
    hls.config.liveSyncDuration = undefined;
    hls.config.liveMaxLatencyDuration = undefined;
    hls.config.maxLiveSyncPlaybackRate = LIVE_HLS_CONFIG.maxLiveSyncPlaybackRate;
  };
  /**
   * Behind live (package 11): the playlist of the pause store starts at the oldest segment not
   * delivered yet, so the picture stands before its window. No jump to the live distance, no
   * faster playback, and where hls.js picks a fragment by the live distance (a fresh start, a
   * buffer that ends before the window), the start of the window: the next stored segment.
   */
  const behindSetting = () => {
    hls.config.liveSyncDuration = Infinity;
    hls.config.liveMaxLatencyDuration = Infinity;
    hls.config.maxLiveSyncPlaybackRate = 1;
  };
  /**
   * Ends a pause in the same request. startLoad(-1) goes on at the current time (hls.js takes its
   * last current time as the start), not at the live edge; the playlist of the pause store numbers
   * on from the last segment delivered, so its first segment follows the buffer.
   */
  const playOn = () => {
    if (!paused) return;
    paused = false;
    const goOn = resumeLoad;
    resumeLoad = null;
    if (goOn) goOn();
    else hls.startLoad();
    startPlaying(video);
  };
  hls.on(Hls.Events.MANIFEST_PARSED, () => startPlaying(video));
  hls.on(Hls.Events.FRAG_LOADED, (_event, { frag }) => {
    if (firstSn < 0 && typeof frag.sn === 'number') firstSn = frag.sn;
  });
  hls.on(Hls.Events.LEVEL_UPDATED, (_event, { details }) => {
    if (!details.live) events.onEndList();
    const sn = waitingFor;
    if (sn === null) return;
    const next = details.fragments.find((f) => f.sn >= sn);
    if (!next) return;
    waitingFor = null;
    hls.startLoad(next.start);
  });
  /**
   * The server decides on the playlist (rule 12): its refusal of the playlist (a manifest or a
   * level reload) is the answer, final or not (failure.ts). A refused segment or init part is not:
   * the server answers 404 for one when the browser is no longer a viewer (the administration ended
   * it, a reload of the catalog, a restart, a tab the browser throttled) or the segment left the
   * window. So it is a disturbance, and the next attempt asks for the playlist, which says what
   * holds. Only the used-up watch time (403 `watch_limit_reached`) stays final from a segment.
   */
  const playlistErrors = new Set<string>([
    Hls.ErrorDetails.MANIFEST_LOAD_ERROR,
    Hls.ErrorDetails.LEVEL_LOAD_ERROR,
  ]);
  const networkFailure = (details: string, failure: LiveFailure): LiveFailure =>
    playlistErrors.has(details) || failure.code === 'watch_limit_reached' ? failure : {};
  // A codec the browser cannot decode at all: no attempt changes it, final («nicht abspielbar»).
  const codecErrors = new Set<string>([
    Hls.ErrorDetails.MANIFEST_INCOMPATIBLE_CODECS_ERROR,
    Hls.ErrorDetails.BUFFER_INCOMPATIBLE_CODECS_ERROR,
    Hls.ErrorDetails.BUFFER_ADD_CODEC_ERROR,
  ]);
  hls.on(Hls.Events.ERROR, (_event, data) => {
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
    fail(networkFailure(data.details, failureOf(data.response, data.networkDetails)));
  });
  return {
    player: playerId,
    load: (url, behind = false) => {
      freshRequest();
      paused = false;
      if (behind) behindSetting();
      else liveSetting();
      video.addEventListener('error', onElementError);
      if (!hls.media) hls.attachMedia(video);
      hls.loadSource(url);
    },
    stop: () => {
      video.removeEventListener('error', onElementError);
      paused = false;
      waitingFor = null;
      resumeLoad = null;
      liveSetting();
      hls.stopLoad();
      hls.detachMedia();
      clear(video);
    },
    pause: () => {
      paused = true;
      behindSetting();
      video.pause();
      // In a pause the browser loads nothing (package 11): the server stores from the segment
      // after the last one it delivered.
      hls.stopLoad();
    },
    resume: playOn,
    live: () => {
      liveSetting();
      playOn();
    },
    goLive: (url) => {
      // The server ended the pause: a new request, which starts at the live edge.
      paused = false;
      liveSetting();
      freshRequest();
      hls.loadSource(url);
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
