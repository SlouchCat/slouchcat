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
  backBufferLength: 10,
  manifestLoadPolicy: {
    default: {
      maxTimeToFirstByteMs: 10_000,
      maxLoadTimeMs: 20_000,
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
  let mediaRecovered = false;
  hls.on(Hls.Events.MANIFEST_PARSED, () => startPlaying(video));
  hls.on(Hls.Events.FRAG_LOADED, () => {
    mediaRecovered = false;
  });
  hls.on(Hls.Events.ERROR, (_event, data) => {
    if (!data.fatal) return;
    if (data.type === Hls.ErrorTypes.MEDIA_ERROR) {
      if (!mediaRecovered) {
        mediaRecovered = true;
        hls.recoverMediaError();
        return;
      }
      hls.stopLoad();
      events.onFailure({ media: true });
      return;
    }
    hls.stopLoad();
    events.onFailure(failureOf(data.response, data.networkDetails));
  });
  return {
    load: (url) => {
      mediaRecovered = false;
      if (!hls.media) hls.attachMedia(video);
      hls.loadSource(url);
    },
    stop: () => {
      hls.stopLoad();
      hls.detachMedia();
      clear(video);
    },
    destroy: () => {
      unwatch();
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
