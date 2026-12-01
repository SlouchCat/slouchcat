import { browserPlatform, hlsEngine } from '@/features/player/capabilities';
import { liveHlsConfig } from './hlsConfig';
import { dateAt, secondsAt } from './programTime';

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
  /** With time shift: the position fell out of the window, playback goes on at its start. */
  onWindowLeft?(): void;
}

/** How a playlist is loaded (stage 4); without it as in the stages before. */
export interface LiveLoadOptions {
  /** The tune has a session buffer: no jump to the live edge by itself (`10` 11). */
  timeShift?: boolean;
  /** The viewer paused: the picture of the new position, no playback. */
  paused?: boolean;
  /** Without a start position of the server: the wall-clock time to go on from. */
  at?: number;
}

/** Where playback is, in wall-clock time (Unix milliseconds). */
export interface LiveTimeline {
  position: number;
  /** The start of the oldest segment of the list. */
  start: number;
  /** The end of the newest segment of the list (a recording's length, stage 5). */
  end: number;
}

export interface LiveEngine {
  /** Plays a playlist from `startPosition` seconds after its start (the server's start). */
  load(url: string, startPosition?: number, options?: LiveLoadOptions): void;
  /**
   * Swaps the token of the running playlist (a new `playlistUrl` after 11 hours); with time shift
   * the position stays where it is.
   */
  swap(url: string): void;
  /** Where playback is; null while the list or its program date-times are unknown. */
  timeline(): LiveTimeline | null;
  /** Plays from a wall-clock time; false when the loaded list does not hold it. */
  seekTo(date: number): boolean;
  /** Jumps to the live edge of the loaded list. */
  toLive(): void;
  /** The session buffer came or went while the list plays. */
  setTimeShift(on: boolean): void;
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
  // Safari names the program date-time of the beginning of the element's time.
  const origin = () => {
    const ms = (video as { getStartDate?: () => Date }).getStartDate?.().getTime();
    return ms === undefined || Number.isNaN(ms) || video.seekable.length === 0 ? null : ms;
  };
  return {
    reportsLoads: false,
    load: (url, _startPosition, { paused = false } = {}) => {
      video.autoplay = !paused;
      video.src = url;
      if (!paused) void video.play().catch(() => undefined);
    },
    timeline: () => {
      const from = origin();
      if (from === null) return null;
      return {
        position: from + video.currentTime * 1000,
        start: from + video.seekable.start(0) * 1000,
        end: from + video.seekable.end(video.seekable.length - 1) * 1000,
      };
    },
    seekTo: (date) => {
      const from = origin();
      if (from === null) return false;
      const seconds = (date - from) / 1000;
      const { seekable } = video;
      if (seconds < seekable.start(0) || seconds > seekable.end(seekable.length - 1)) return false;
      video.currentTime = seconds;
      return true;
    },
    toLive: () => {
      const { seekable } = video;
      if (seekable.length > 0) video.currentTime = seekable.end(seekable.length - 1);
    },
    setTimeShift: () => undefined,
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

/** A pause this long fetches nothing more: the player holds nothing while it stands (`10` 13). */
export const PAUSE_HOLD_MS = 15_000;
/** Into the first segment of the window, so the position is inside it for certain. */
const WINDOW_INSET_SECONDS = 0.1;
/** With time shift a missing segment reads the list again, at most once in this time. */
const RELOAD_SPACING_MS = 3_000;

async function hlsJsEngine(video: HTMLVideoElement, events: LiveEngineEvents): Promise<LiveEngine> {
  const { default: Hls } = await import('hls.js/light');
  // The engine starts loading itself, from the start of each new playlist (see `load`).
  const hls = new Hls({ ...liveHlsConfig(), autoStartLoad: false });
  let start = -1;
  let timeShift = false;
  let paused = false;
  /** The wall-clock time a swapped list goes on from, until its first answer. */
  let goOnAt: number | undefined;
  let reloadedAt = Number.NEGATIVE_INFINITY;
  let holdTimer: number | undefined;
  const segments = () => hls.latestLevelDetails?.fragments ?? [];
  const setTimeShift = (on: boolean) => {
    timeShift = on;
    hls.config.liveMaxLatencyDurationCount = liveHlsConfig({
      timeShift: on,
    }).liveMaxLatencyDurationCount;
    if (!on) release();
  };
  const release = () => {
    window.clearTimeout(holdTimer);
    hls.resumeBuffering();
  };
  // A pause (the viewer's, or of the system) goes on reading the list, which names the window,
  // but soon no segments any more; a seek while paused shows its picture first.
  const hold = () => {
    release();
    if (!timeShift || !video.paused) return;
    holdTimer = window.setTimeout(() => {
      if (video.paused) hls.pauseBuffering();
    }, PAUSE_HOLD_MS);
  };
  video.addEventListener('pause', hold);
  video.addEventListener('play', release);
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
    video.autoplay = !paused;
    if (paused) hold();
    else void video.play().catch(() => undefined);
  });
  // hls.js tells about a new list before it looks whether the position is still inside, and would
  // jump to the live edge. With time shift playback goes on at the start of the window (`10` 3.3).
  hls.on(Hls.Events.LEVEL_UPDATED, (_event, { details }) => {
    if (goOnAt !== undefined) {
      const date = goOnAt;
      goOnAt = undefined;
      const oldest = details.fragments[0]?.programDateTime ?? Infinity;
      const at = date < oldest ? details.fragmentStart : secondsAt(details.fragments, date);
      if (at === undefined) return;
      start = at + WINDOW_INSET_SECONDS;
      hls.startLoad(start);
      return;
    }
    if (!timeShift || !hls.hasEnoughToStart || video.readyState === video.HAVE_ENOUGH_DATA) return;
    if (video.currentTime >= details.fragmentStart - hls.config.maxFragLookUpTolerance) return;
    video.currentTime = details.fragmentStart + WINDOW_INSET_SECONDS;
    events.onWindowLeft?.();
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
      // With time shift a 404 may be a segment that just left the window: the new list tells.
      const now = performance.now();
      if (timeShift && now - reloadedAt > RELOAD_SPACING_MS) {
        reloadedAt = now;
        hls.startLoad(hls.hasEnoughToStart ? video.currentTime : start);
      }
    } else {
      events.onMediaError();
    }
  });
  hls.attachMedia(video);
  return {
    reportsLoads: true,
    load: (url, startPosition, options = {}) => {
      mediaRecovered = false;
      // The start of the new playlist, once its manifest is parsed.
      start = startPosition ?? -1;
      paused = options.paused ?? false;
      goOnAt = startPosition === undefined ? options.at : undefined;
      setTimeShift(options.timeShift ?? false);
      release();
      hls.stopLoad();
      hls.loadSource(url);
    },
    swap: (url) => {
      start = -1;
      paused = timeShift && video.paused;
      goOnAt = timeShift ? dateAt(segments(), video.currentTime) : undefined;
      hls.loadSource(url);
    },
    timeline: () => {
      if (video.readyState === video.HAVE_NOTHING) return null;
      const list = segments();
      const position = dateAt(list, video.currentTime);
      const oldest = list[0]?.programDateTime ?? undefined;
      const newest = list[list.length - 1];
      if (position === undefined || oldest === undefined || newest === undefined) return null;
      const end =
        newest.programDateTime === null
          ? position
          : newest.programDateTime + newest.duration * 1000;
      return { position, start: oldest, end };
    },
    seekTo: (date) => {
      const seconds = secondsAt(segments(), date);
      if (seconds === undefined) return false;
      video.currentTime = seconds;
      hold();
      return true;
    },
    toLive: () => {
      const edge = hls.liveSyncPosition;
      if (edge !== null) video.currentTime = edge;
      hold();
    },
    setTimeShift,
    stop: () => hls.stopLoad(),
    retry: () => hls.startLoad(),
    destroy: () => {
      window.clearTimeout(holdTimer);
      video.removeEventListener('pause', hold);
      video.removeEventListener('play', release);
      hls.destroy();
    },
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
