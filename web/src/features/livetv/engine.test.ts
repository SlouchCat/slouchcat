import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { finalError, offersRetry } from './failure';
import { GIVE_UP_MS, LivePlayback } from './playback';
import {
  createLiveEngine,
  failureOf,
  LIVE_HLS_CONFIG,
  MEDIA_RECOVERIES,
  MEDIA_RECOVERY_WINDOW_MS,
  newPlayerId,
  PLAYER_HEADER,
  playerXhrSetup,
  type LiveEngine,
} from './engine';

type Fragment = { sn: number; start: number; duration: number };
type Handler = (event: string, data: unknown) => void;

const hlsMock = vi.hoisted(() => {
  /** hls.js as far as the engine uses it; it records the calls into it. */
  class FakeHls {
    static Events = {
      MANIFEST_PARSED: 'hlsManifestParsed',
      FRAG_LOADED: 'hlsFragLoaded',
      FRAG_BUFFERED: 'hlsFragBuffered',
      LEVEL_UPDATED: 'hlsLevelUpdated',
      ERROR: 'hlsError',
    };
    static ErrorTypes = { MEDIA_ERROR: 'mediaError', NETWORK_ERROR: 'networkError' };
    static ErrorDetails = {
      BUFFER_FULL_ERROR: 'bufferFullError',
      BUFFER_APPEND_ERROR: 'bufferAppendError',
      FRAG_PARSING_ERROR: 'fragParsingError',
      MANIFEST_INCOMPATIBLE_CODECS_ERROR: 'manifestIncompatibleCodecsError',
      BUFFER_INCOMPATIBLE_CODECS_ERROR: 'bufferIncompatibleCodecsError',
      BUFFER_ADD_CODEC_ERROR: 'bufferAddCodecError',
      MANIFEST_LOAD_ERROR: 'manifestLoadError',
      LEVEL_LOAD_ERROR: 'levelLoadError',
      FRAG_LOAD_ERROR: 'fragLoadError',
    };
    static last: FakeHls | null = null;
    readonly calls: string[] = [];
    readonly handlers = new Map<string, Handler[]>();
    readonly config: Record<string, unknown>;
    media: HTMLMediaElement | null = null;
    latestLevelDetails: { fragments: Fragment[]; edge: number; targetduration: number } | null =
      null;
    liveSyncPosition: number | null = null;
    constructor(config: Record<string, unknown>) {
      this.config = { ...config };
      FakeHls.last = this;
    }
    on(event: string, handler: Handler) {
      this.handlers.set(event, [...(this.handlers.get(event) ?? []), handler]);
    }
    trigger(event: string, data: unknown) {
      for (const handler of this.handlers.get(event) ?? []) handler(event, data);
    }
    attachMedia(media: HTMLMediaElement) {
      this.media = media;
      this.calls.push('attachMedia');
      // A new MediaSource: the element's error goes with the old one.
      media.dispatchEvent(new Event('emptied'));
    }
    detachMedia() {
      this.media = null;
      this.calls.push('detachMedia');
    }
    loadSource(url: string) {
      this.calls.push(`loadSource ${url}`);
    }
    startLoad(position = -1) {
      this.calls.push(`startLoad ${position}`);
    }
    stopLoad() {
      this.calls.push('stopLoad');
    }
    pauseBuffering() {
      this.calls.push('pauseBuffering');
    }
    recoverMediaError() {
      this.calls.push('recoverMediaError');
    }
    destroy() {
      this.calls.push('destroy');
    }
  }
  return { FakeHls };
});

vi.mock('hls.js/light', () => ({ default: hlsMock.FakeHls }));
const platform = vi.hoisted((): { engine: 'hlsjs' | 'native' } => ({ engine: 'hlsjs' }));
vi.mock('@/features/player/capabilities', () => ({
  browserPlatform: () => ({}),
  hlsEngine: () => platform.engine,
}));

describe('the live setting of hls.js (11.3)', () => {
  it('starts two segments before the end and catches up within the band of 11.1', () => {
    expect(LIVE_HLS_CONFIG.liveSyncDurationCount).toBe(2);
    expect(LIVE_HLS_CONFIG.maxLiveSyncPlaybackRate).toBeGreaterThan(1);
    expect(LIVE_HLS_CONFIG.maxLiveSyncPlaybackRate).toBeLessThanOrEqual(1.03);
    expect(LIVE_HLS_CONFIG.liveMaxLatencyDurationCount).toBeGreaterThan(
      LIVE_HLS_CONFIG.liveSyncDurationCount,
    );
    expect(LIVE_HLS_CONFIG.lowLatencyMode).toBe(false);
  });

  it('keeps the buffer small', () => {
    expect(LIVE_HLS_CONFIG.maxBufferLength).toBeLessThanOrEqual(LIVE_HLS_CONFIG.maxMaxBufferLength);
    expect(LIVE_HLS_CONFIG.maxMaxBufferLength).toBeLessThanOrEqual(30);
  });

  it('leaves the attempts after a refused playlist to the page (5.7, B.12)', () => {
    expect(LIVE_HLS_CONFIG.manifestLoadPolicy.default.errorRetry).toBeNull();
    expect(LIVE_HLS_CONFIG.manifestLoadPolicy.default.timeoutRetry).toBeNull();
  });

  it('leaves the attempts after a failed reload, segment or init part to the page (5.7)', () => {
    for (const policy of [LIVE_HLS_CONFIG.playlistLoadPolicy, LIVE_HLS_CONFIG.fragLoadPolicy]) {
      expect(policy.default.errorRetry).toBeNull();
      expect(policy.default.timeoutRetry).toBeNull();
    }
  });

  it("waits for the server's answer to a cold start before it gives up", () => {
    // The server waits up to 10 s for a start point and then up to 10 s for the first segment.
    const policy = LIVE_HLS_CONFIG.manifestLoadPolicy.default;
    expect(policy.maxTimeToFirstByteMs).toBeGreaterThan(20_000);
    expect(policy.maxLoadTimeMs).toBeGreaterThan(policy.maxTimeToFirstByteMs);
  });
});

describe('the player header', () => {
  it('is a random value of the contract pattern per player instance', () => {
    const first = newPlayerId();
    expect(first).toMatch(/^[A-Za-z0-9_-]{1,64}$/);
    expect(newPlayerId()).not.toBe(first);
  });

  it('goes on every request of hls.js after it is opened', () => {
    const calls: string[] = [];
    const xhr = {
      open: vi.fn((method: string, url: string) => calls.push(`open ${method} ${url}`)),
      setRequestHeader: vi.fn((name: string, value: string) => calls.push(`${name}: ${value}`)),
    };
    playerXhrSetup('player-1')(
      xhr as unknown as XMLHttpRequest,
      '/api/v1/live/channels/3/hls/seg/7',
    );
    expect(calls).toEqual([
      'open GET /api/v1/live/channels/3/hls/seg/7',
      `${PLAYER_HEADER}: player-1`,
    ]);
  });
});

describe('the player a pause control names (W1)', () => {
  const events = {
    onPicture: () => {},
    onStall: () => {},
    onFailure: () => {},
    onEndList: () => {},
    onEnded: () => {},
  };
  afterEach(() => {
    platform.engine = 'hlsjs';
  });

  it('is the header of hls.js', async () => {
    const engine = await createLiveEngine(document.createElement('video'), 'player-1', events);
    expect(engine.player).toBe('player-1');
  });

  it("is none on the platform's own HLS player, which cannot send the header", async () => {
    platform.engine = 'native';
    const video = document.createElement('video');
    video.play = () => Promise.resolve();
    video.load = () => {};
    const engine = await createLiveEngine(video, 'player-1', events);
    engine.load('/hls/1');
    expect(video.getAttribute('src')).toBe('/hls/1');
    expect(engine.player).toBeNull();
    engine.destroy();
  });
});

describe('failureOf', () => {
  const xhrWith = (body: string) => {
    const xhr = Object.create(XMLHttpRequest.prototype) as XMLHttpRequest;
    Object.defineProperty(xhr, 'responseType', { value: 'text' });
    Object.defineProperty(xhr, 'responseText', { value: body });
    return xhr;
  };

  it('reads the status and the problem of a refused playlist', () => {
    const body = JSON.stringify({ code: 'live_slots_busy', channels: [{ id: 4, name: 'Vier' }] });
    expect(failureOf({ code: 409 }, xhrWith(body))).toEqual({
      status: 409,
      code: 'live_slots_busy',
      channels: [{ id: 4, name: 'Vier' }],
    });
  });

  it('has no status without an answer', () => {
    expect(failureOf({ code: 0 }, undefined)).toEqual({});
    expect(failureOf(undefined, null)).toEqual({});
  });
});

/** A video element whose error, time and playback the test sets. */
function fakeVideo() {
  const video = document.createElement('video');
  const state = { error: null as { code: number } | null, currentTime: 0, paused: true, plays: 0 };
  Object.defineProperty(video, 'error', { get: () => state.error });
  Object.defineProperty(video, 'currentTime', {
    get: () => state.currentTime,
    set: (value: number) => {
      state.currentTime = value;
    },
  });
  Object.defineProperty(video, 'paused', { get: () => state.paused });
  video.play = () => {
    state.plays += 1;
    state.paused = false;
    return Promise.resolve();
  };
  video.pause = () => {
    state.paused = true;
  };
  video.load = () => {};
  video.addEventListener('emptied', () => {
    state.error = null;
  });
  return {
    video,
    state,
    /** The element fails to decode (MEDIA_ERR_DECODE) or to play the source at all (4). */
    fail: (code = 3) => {
      state.error = { code };
      video.dispatchEvent(new Event('error'));
    },
  };
}

const fragments = (count: number): Fragment[] =>
  Array.from({ length: count }, (_, sn) => ({ sn, start: sn * 2, duration: 2 }));

describe('the hls.js engine after a damaged picture (5.7)', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  async function started(count = 6) {
    const media = fakeVideo();
    const events = {
      onPicture: vi.fn(),
      onStall: vi.fn(),
      onFailure: vi.fn(),
      onEndList: vi.fn(),
      onEnded: vi.fn(),
    };
    const engine: LiveEngine = await createLiveEngine(media.video, 'player-1', events);
    const hls = hlsMock.FakeHls.last!;
    engine.load('/hls/1');
    hls.latestLevelDetails = { fragments: fragments(count), edge: count * 2, targetduration: 2 };
    hls.trigger(hlsMock.FakeHls.Events.FRAG_LOADED, { frag: { sn: 0 } });
    hls.calls.length = 0;
    return { media, events, engine, hls };
  }

  const fatalMedia = (hls: InstanceType<typeof hlsMock.FakeHls>, extra: object = {}) =>
    hls.trigger(hlsMock.FakeHls.Events.ERROR, {
      type: hlsMock.FakeHls.ErrorTypes.MEDIA_ERROR,
      details: hlsMock.FakeHls.ErrorDetails.BUFFER_APPEND_ERROR,
      fatal: true,
      ...extra,
    });

  it('goes on after the first fragment at a fresh start, never loads it again', async () => {
    const { media, events, hls } = await started();
    media.fail();
    expect(hls.calls).toEqual(['detachMedia', 'attachMedia', 'startLoad 2']);
    expect(events.onStall).toHaveBeenCalledOnce();
    expect(media.state.plays).toBe(1);
    expect(events.onFailure).not.toHaveBeenCalled();
  });

  it('recovers once when the element and hls.js report the same error', async () => {
    const { media, hls } = await started();
    // hls.js first (its append threw on the failed element), then the element's event.
    media.state.error = { code: 3 };
    fatalMedia(hls, { frag: { sn: 1 } });
    media.video.dispatchEvent(new Event('error'));
    expect(hls.calls).toEqual(['detachMedia', 'attachMedia', 'startLoad 2']);

    // The element first, then hls.js about a fragment the recovery went past.
    hls.calls.length = 0;
    media.fail();
    fatalMedia(hls, { frag: { sn: 1 } });
    expect(hls.calls).toEqual(['detachMedia', 'attachMedia', 'startLoad 4']);
  });

  it('moves forward with every recovery and gives up after the limit with one failure', async () => {
    const { media, events, hls } = await started(8);
    for (let index = 0; index < MEDIA_RECOVERIES; index += 1) media.fail();
    expect(hls.calls.filter((call) => call.startsWith('startLoad'))).toEqual([
      'startLoad 2',
      'startLoad 4',
      'startLoad 6',
    ]);
    hls.calls.length = 0;
    media.fail();
    fatalMedia(hls);
    media.fail();
    expect(hls.calls).toEqual(['stopLoad']);
    expect(events.onFailure).toHaveBeenCalledOnce();
    expect(events.onFailure).toHaveBeenCalledWith({ damaged: true });
  });

  it('counts the recoveries within the window only', async () => {
    const { media, events, hls } = await started(12);
    for (let index = 0; index < MEDIA_RECOVERIES; index += 1) media.fail();
    // The picture runs again; a single error after the window recovers again.
    media.video.dispatchEvent(new Event('playing'));
    expect(events.onPicture).toHaveBeenCalledOnce();
    vi.advanceTimersByTime(MEDIA_RECOVERY_WINDOW_MS);
    media.state.currentTime = 9;
    hls.calls.length = 0;
    media.fail();
    expect(hls.calls).toEqual(['detachMedia', 'attachMedia', 'startLoad 10']);
    expect(events.onFailure).not.toHaveBeenCalled();
  });

  it('goes on after the fragment that holds the picture', async () => {
    const { media, hls } = await started();
    media.state.currentTime = 5.5;
    media.fail();
    expect(hls.calls).toEqual(['detachMedia', 'attachMedia', 'startLoad 6']);
  });

  it('waits for the next fragment when the playlist does not list it yet', async () => {
    const { media, hls } = await started(1);
    media.fail();
    expect(hls.calls).toEqual(['detachMedia', 'attachMedia', 'startLoad 2', 'pauseBuffering']);
    hls.calls.length = 0;
    hls.trigger(hlsMock.FakeHls.Events.LEVEL_UPDATED, {
      details: { fragments: fragments(1), live: true },
    });
    expect(hls.calls).toEqual([]);
    hls.trigger(hlsMock.FakeHls.Events.LEVEL_UPDATED, {
      details: { fragments: fragments(2), live: true },
    });
    expect(hls.calls).toEqual(['startLoad 2']);
  });

  it('starts no playback and loads nothing in a pause; loading goes on there with resume', async () => {
    const { media, events, engine, hls } = await started();
    media.video.dispatchEvent(new Event('playing'));
    engine.pause();
    expect(hls.calls).toEqual(['stopLoad']);
    hls.calls.length = 0;
    const plays = media.state.plays;
    media.state.currentTime = 1;
    media.fail();
    expect(hls.calls).toEqual(['detachMedia', 'attachMedia']);
    expect(media.state.plays).toBe(plays);
    expect(events.onStall).not.toHaveBeenCalled();
    engine.resume();
    expect(hls.calls).toEqual(['detachMedia', 'attachMedia', 'startLoad 2']);
    expect(media.state.plays).toBe(plays + 1);
  });
  it('ends at once for a codec the browser cannot decode', async () => {
    const first = await started();
    first.hls.trigger(hlsMock.FakeHls.Events.ERROR, {
      type: hlsMock.FakeHls.ErrorTypes.MEDIA_ERROR,
      details: hlsMock.FakeHls.ErrorDetails.BUFFER_INCOMPATIBLE_CODECS_ERROR,
      fatal: true,
    });
    expect(first.events.onFailure).toHaveBeenCalledExactlyOnceWith({ media: true });
    expect(first.hls.calls).toEqual(['stopLoad']);

    const second = await started();
    second.media.fail(4);
    expect(second.events.onFailure).toHaveBeenCalledExactlyOnceWith({ media: true });
    expect(second.hls.calls).toEqual(['stopLoad']);
  });

  it('hears no error of the element after stop and destroy', async () => {
    const { media, events, engine, hls } = await started();
    engine.stop();
    hls.calls.length = 0;
    media.fail();
    engine.load('/hls/1');
    engine.destroy();
    hls.calls.length = 0;
    media.fail();
    expect(hls.calls).toEqual([]);
    expect(events.onFailure).not.toHaveBeenCalled();
    expect(events.onStall).not.toHaveBeenCalled();
  });

  it('starts each channel with a clean count', async () => {
    const { media, events, engine, hls } = await started();
    for (let index = 0; index < MEDIA_RECOVERIES; index += 1) media.fail();
    engine.load('/hls/2');
    hls.trigger(hlsMock.FakeHls.Events.FRAG_LOADED, { frag: { sn: 0 } });
    hls.calls.length = 0;
    media.fail();
    expect(hls.calls).toEqual(['detachMedia', 'attachMedia', 'startLoad 2']);
    expect(events.onFailure).not.toHaveBeenCalled();
  });
});

describe('the hls.js engine in the pause over the server (package 11)', () => {
  async function started() {
    const media = fakeVideo();
    const events = {
      onPicture: vi.fn(),
      onStall: vi.fn(),
      onFailure: vi.fn(),
      onEndList: vi.fn(),
      onEnded: vi.fn(),
    };
    const engine: LiveEngine = await createLiveEngine(media.video, 'player-1', events);
    const hls = hlsMock.FakeHls.last!;
    engine.load('/hls/1');
    hls.calls.length = 0;
    return { media, events, engine, hls };
  }

  it('stops loading in a pause and goes on where it stopped, with the catch-up rule resting', async () => {
    const { media, engine, hls } = await started();
    media.state.paused = false;
    engine.pause();
    expect(media.state.paused).toBe(true);
    expect(hls.calls).toEqual(['stopLoad']);
    expect(hls.config).toMatchObject({
      liveSyncDuration: Infinity,
      liveMaxLatencyDuration: Infinity,
      maxLiveSyncPlaybackRate: 1,
    });
    engine.resume();
    // -1: hls.js goes on at its last current time, not at the live edge.
    expect(hls.calls).toEqual(['stopLoad', 'startLoad -1']);
    expect(media.state.paused).toBe(false);
    // Playing behind live keeps the rule resting; a second resume does nothing.
    expect(hls.config.liveMaxLatencyDuration).toBe(Infinity);
    engine.resume();
    expect(hls.calls).toEqual(['stopLoad', 'startLoad -1']);
  });

  it('plays on live after a refused pause, in the live setting', async () => {
    const { engine, hls } = await started();
    engine.pause();
    engine.live();
    expect(hls.calls).toEqual(['stopLoad', 'startLoad -1']);
    expect(hls.config).toMatchObject({
      liveSyncDuration: undefined,
      liveMaxLatencyDuration: undefined,
      maxLiveSyncPlaybackRate: LIVE_HLS_CONFIG.maxLiveSyncPlaybackRate,
    });
  });

  it('goes live with a new request; a request behind live starts with the rule resting', async () => {
    const { engine, hls } = await started();
    engine.pause();
    engine.goLive('/hls/1');
    expect(hls.calls).toEqual(['stopLoad', 'loadSource /hls/1']);
    expect(hls.config.liveMaxLatencyDuration).toBeUndefined();
    engine.load('/hls/1', true);
    expect(hls.config).toMatchObject({ liveSyncDuration: Infinity, maxLiveSyncPlaybackRate: 1 });
  });

  it('reports the end of the playlist and the end of the stored picture', async () => {
    const { media, events, hls } = await started();
    hls.trigger(hlsMock.FakeHls.Events.LEVEL_UPDATED, {
      details: { fragments: fragments(2), live: true },
    });
    expect(events.onEndList).not.toHaveBeenCalled();
    hls.trigger(hlsMock.FakeHls.Events.LEVEL_UPDATED, {
      details: { fragments: fragments(2), live: false },
    });
    expect(events.onEndList).toHaveBeenCalledOnce();
    media.video.dispatchEvent(new Event('ended'));
    expect(events.onEnded).toHaveBeenCalledOnce();
  });
});

describe('a refused request of hls.js (5.7, W2)', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  const xhrWith = (body: string) => {
    const xhr = Object.create(XMLHttpRequest.prototype) as XMLHttpRequest;
    Object.defineProperty(xhr, 'responseType', { value: 'text' });
    Object.defineProperty(xhr, 'responseText', { value: body });
    return xhr;
  };

  /** The real engine on the fake hls.js under the page's sequence of attempts. */
  async function watching() {
    const playback = new LivePlayback((id) => `/hls/${id}`);
    const engine = await createLiveEngine(fakeVideo().video, 'player-1', playback);
    const hls = hlsMock.FakeHls.last!;
    playback.attach(engine);
    playback.start(7);
    const loads = () => hls.calls.filter((call) => call.startsWith('loadSource')).length;
    const refuse = (details: string, status: number, body = '', extra: object = {}) =>
      hls.trigger(hlsMock.FakeHls.Events.ERROR, {
        type: hlsMock.FakeHls.ErrorTypes.NETWORK_ERROR,
        details,
        fatal: true,
        response: { code: status },
        networkDetails: xhrWith(body),
        ...extra,
      });
    return { playback, loads, refuse };
  }

  it('takes a 404 on a segment or init part as a disturbance: the sequence, then «Nochmals»', async () => {
    for (const frag of [{ sn: 3 }, { sn: 'initSegment' }]) {
      const { playback, loads, refuse } = await watching();
      const { FRAG_LOAD_ERROR } = hlsMock.FakeHls.ErrorDetails;
      // Every attempt gets the same answer: at once, after 0.5, 1 and 2 s, then every 5 s.
      const times: number[] = [];
      const started = Date.now();
      let seen = loads();
      refuse(FRAG_LOAD_ERROR, 404, '', { frag });
      for (let ms = 0; ms < GIVE_UP_MS + 1_000; ms += 100) {
        await vi.advanceTimersByTimeAsync(100);
        if (loads() > seen) {
          seen = loads();
          times.push(Date.now() - started);
          refuse(FRAG_LOAD_ERROR, 404, '', { frag });
        }
      }
      expect(times.slice(0, 5)).toEqual([100, 600, 1_600, 3_600, 8_600]);
      expect(times.at(-1)).toBeLessThan(GIVE_UP_MS);
      const { error } = playback.getState();
      expect(error).toBe('disturbed');
      expect(offersRetry.disturbed).toBe(true);
      playback.stop();
    }
  });

  it('takes a refused playlist as the answer: 404 is final «nicht erlaubt»', async () => {
    for (const details of ['manifestLoadError', 'levelLoadError']) {
      const { playback, loads, refuse } = await watching();
      const before = loads();
      refuse(details, 404);
      await vi.advanceTimersByTimeAsync(10_000);
      expect(playback.getState().error).toBe('notAllowed');
      expect(offersRetry.notAllowed).toBe(false);
      expect(loads()).toBe(before);
    }
  });

  it('ends at once when a segment says the watch time is used up', async () => {
    const { playback, refuse } = await watching();
    refuse('fragLoadError', 403, JSON.stringify({ code: 'watch_limit_reached' }), {
      frag: { sn: 3 },
    });
    expect(playback.getState().error).toBe('watchLimit');
    expect(finalError({ status: 403, code: 'watch_limit_reached' })).toBe('watchLimit');
  });
});
