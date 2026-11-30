import { browserPlatform, hlsEngine } from '@/features/player/capabilities';
import { liveHlsConfig } from './hlsConfig';

// The playback engine of the live player (concept 28, 05 section 5.3): one hls.js instance (the
// slim build, its own chunk) and one video element over every switch; a new channel is a new
// playlist on the same instance (`loadSource`), never a new player (AK-L-088). Safari on the
// iPhone plays the playlist itself (built, not checked, E-28-12 (b)). The video element counts
// the instances and the loaded segments in data attributes, so a test checks playback by player
// events instead of pixels (R-6).

export interface LiveEngineEvents {
  /** A playlist or segment request failed for good: the page asks the server (heartbeat). */
  onNetworkError(): void;
  /** The browser cannot decode the stream (after one recovery attempt). */
  onMediaError(): void;
  /** The playlist or a segment of the current playlist is loaded (the measuring hooks). */
  onLoaded?(what: 'list' | 'segment'): void;
}

export interface LiveEngine {
  /** Plays a playlist from `startPosition` seconds after its start (the server's start). */
  load(url: string, startPosition?: number): void;
  /** Swaps the token of the running playlist (a new `playlistUrl` after 11 hours). */
  swap(url: string): void;
  /** Stops loading: the old channel's picture goes at once (14 section 4.11). */
  stop(): void;
  /** Whether `onLoaded` reports the loads (hls.js; the platform player of Safari does not). */
  readonly reportsLoads: boolean;
  /** Loads on after a network error the server says is over. */
  retry(): void;
  destroy(): void;
}

/** Instances made by this page load, for the test of «one player over 50 switches». */
let created = 0;

function count(video: HTMLVideoElement, name: 'liveEngines' | 'liveFragments', value: number) {
  video.dataset[name] = String(value);
}

function nativeEngine(video: HTMLVideoElement, events: LiveEngineEvents): LiveEngine {
  const onError = () => events.onMediaError();
  video.addEventListener('error', onError);
  created += 1;
  count(video, 'liveEngines', created);
  return {
    reportsLoads: false,
    load: (url) => {
      video.src = url;
      void video.play().catch(() => undefined);
    },
    swap: (url) => {
      const at = video.currentTime;
      video.src = url;
      video.currentTime = at;
      void video.play().catch(() => undefined);
    },
    stop: () => {
      video.pause();
      video.removeAttribute('src');
      video.load();
    },
    retry: () => void video.play().catch(() => undefined),
    destroy: () => {
      video.removeEventListener('error', onError);
      video.removeAttribute('src');
      video.load();
    },
  };
}

async function hlsJsEngine(video: HTMLVideoElement, events: LiveEngineEvents): Promise<LiveEngine> {
  const { default: Hls } = await import('hls.js/light');
  // The engine starts loading itself, from the start of each new playlist (see `load`).
  const hls = new Hls({ ...liveHlsConfig(), autoStartLoad: false });
  let start = -1;
  created += 1;
  count(video, 'liveEngines', created);
  let fragments = 0;
  count(video, 'liveFragments', fragments);
  hls.on(Hls.Events.FRAG_LOADED, () => {
    fragments += 1;
    count(video, 'liveFragments', fragments);
    events.onLoaded?.('segment');
  });
  hls.on(Hls.Events.MANIFEST_PARSED, () => {
    events.onLoaded?.('list');
    hls.startLoad(start);
    void video.play().catch(() => undefined);
  });
  let mediaRecovered = false;
  hls.on(Hls.Events.ERROR, (_event, data) => {
    if (!data.fatal) return;
    if (data.type === Hls.ErrorTypes.MEDIA_ERROR && !mediaRecovered) {
      mediaRecovered = true;
      hls.recoverMediaError();
    } else if (data.type === Hls.ErrorTypes.NETWORK_ERROR) {
      // A 404 of the play routes means token, session or ring; only the heartbeat's answer
      // says whether the session is gone (contract: LivePlayNotFound).
      events.onNetworkError();
    } else {
      events.onMediaError();
    }
  });
  hls.attachMedia(video);
  return {
    reportsLoads: true,
    load: (url, startPosition) => {
      mediaRecovered = false;
      // The start of the new playlist, once its manifest is parsed.
      start = startPosition ?? -1;
      hls.stopLoad();
      hls.loadSource(url);
    },
    swap: (url) => {
      start = -1;
      hls.loadSource(url);
    },
    stop: () => hls.stopLoad(),
    retry: () => hls.startLoad(),
    destroy: () => hls.destroy(),
  };
}

/** The engine this browser plays live TV with; null when it plays no HLS at all. */
export async function createLiveEngine(
  video: HTMLVideoElement,
  events: LiveEngineEvents,
): Promise<LiveEngine | null> {
  switch (hlsEngine(browserPlatform())) {
    case 'native':
      return nativeEngine(video, events);
    case 'hlsjs':
      return hlsJsEngine(video, events);
    default:
      return null;
  }
}
