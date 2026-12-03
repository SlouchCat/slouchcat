import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/client';
import type { LiveEngine, LiveEngineEvents } from './engine';
import {
  LiveController,
  shownChannel,
  startErrorKind,
  type LiveApi,
  type LiveHeartbeat,
  type LiveAnswer,
  type LiveSession,
} from './controller';

// The live session of the player against a fake server and a fake engine (concept 28, T-9,
// AK-L-088, AK-L-192): one engine over every switch, the playlist only once the server reports
// `live`, fast zapping tunes only the last channel, a gone session opens again, and the error
// pictures of 14 section 4.12 follow the server's answers.

const SESSION = '01JC0000000000000000000000';
const OTHER = '01JC0000000000000000000001';

function session(
  channelId: number,
  tune: number,
  state: LiveSession['state'] = 'live',
): LiveSession {
  return {
    id: SESSION,
    kind: 'live',
    tune,
    playlistUrl: `/live/play/${SESSION}/${tune}/index.m3u8?lt=x`,
    heartbeatSeconds: 10,
    state,
    decision: { path: 'original' },
    tracks: { audio: [], subtitles: [], qualities: ['auto'] },
    channel: {
      id: channelId,
      name: `Testkanal ${channelId}`,
      state: 'ok',
      favorite: false,
      logo: { url: '' },
    },
    startPosition: 2,
  };
}

function problem(status: number, code: string): ApiError {
  return new ApiError(status, { type: 'about:blank', title: code, status, code });
}

function fakes() {
  let tune = 0;
  const engines: LiveEngine[] = [];
  const loads: string[] = [];
  let events: LiveEngineEvents | undefined;
  const api = {
    create: vi.fn((channelId: number) => Promise.resolve({ session: session(channelId, ++tune) })),
    tune: vi.fn((_id: string, channelId: number): Promise<LiveAnswer> =>
      Promise.resolve({
        session: session(channelId, ++tune),
        serverTiming: 'admit;dur=1.5, receive;dur=40, total;dur=60',
      }),
    ),
    heartbeat: vi.fn(() => Promise.resolve<LiveHeartbeat>({ state: 'live', expiresInSeconds: 60 })),
    seek: vi.fn(() => Promise.resolve(session(1, tune))),
    output: vi.fn(() => Promise.resolve(session(1, tune))),
    end: vi.fn(),
  } satisfies LiveApi;
  const destroyed: ReturnType<typeof vi.fn>[] = [];
  const engine = vi.fn((_video: HTMLVideoElement, e: LiveEngineEvents) => {
    events = e;
    const destroy = vi.fn();
    const made: LiveEngine = {
      reportsLoads: false,
      load: vi.fn((url: string) => void loads.push(url)),
      swap: vi.fn(),
      timeline: vi.fn(() => null),
      seekTo: vi.fn(() => false),
      toLive: vi.fn(),
      setTimeShift: vi.fn(),
      stop: vi.fn(),
      retry: vi.fn(),
      destroy,
    };
    destroyed.push(destroy);
    engines.push(made);
    return Promise.resolve(made);
  });
  const controller = new LiveController(1, {
    api,
    capabilities: () => ({ video: ['h264'], audio: ['aac'], hls: 'mse' }),
    engine,
    url: (path) => `/api/v1${path}`,
    now: () => Date.now(),
  });
  return { api, engine, engines, destroyed, loads, controller, events: () => events! };
}

async function flush() {
  for (let i = 0; i < 5; i++) await Promise.resolve();
}

describe('LiveController', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('keeps one engine over fifty switches and tunes the last of fast presses', async () => {
    const f = fakes();
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    expect(f.api.create).toHaveBeenCalledTimes(1);
    expect(f.loads).toEqual([`/api/v1/live/play/${SESSION}/1/index.m3u8?lt=x`]);

    for (let i = 0; i < 50; i++) {
      f.controller.watch(i % 2 === 0 ? 2 : 3);
      await vi.advanceTimersByTimeAsync(1_100);
    }
    expect(f.engine).toHaveBeenCalledTimes(1);
    expect(f.engines).toHaveLength(1);
    expect(f.api.tune).toHaveBeenCalledTimes(50);

    // Three presses within the settle time: one tune, for the last channel.
    f.controller.watch(7);
    f.controller.watch(8);
    f.controller.watch(9);
    expect(f.controller.getSnapshot()).toMatchObject({ channelId: 9, phase: 'switching' });
    await vi.advanceTimersByTimeAsync(400);
    expect(f.api.tune).toHaveBeenCalledTimes(51);
    expect(f.api.tune).toHaveBeenLastCalledWith(SESSION, 9, { direction: 'direct' });
    f.controller.onPlaying();
    expect(f.controller.getSnapshot().phase).toBe('live');
  });

  it('loads the playlist only once the server reports the channel live', async () => {
    const f = fakes();
    f.api.create.mockResolvedValueOnce({
      session: { ...session(1, 1, 'starting'), startingReason: 'connecting' },
    });
    f.api.heartbeat.mockResolvedValueOnce({
      state: 'starting',
      startingReason: 'waiting_picture',
      expiresInSeconds: 60,
    } as never);
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    expect(f.loads).toEqual([]);
    expect(f.controller.getSnapshot()).toMatchObject({
      phase: 'starting',
      startingReason: 'connecting',
    });
    // While it starts the heartbeat asks soon (the schedule: the next test).
    await vi.advanceTimersByTimeAsync(500);
    expect(f.controller.getSnapshot().startingReason).toBe('waiting_picture');
    await vi.advanceTimersByTimeAsync(500);
    expect(f.loads).toHaveLength(1);
  });

  it('asks three times every 0.5 s while the channel starts, then every 2 s, anew for each tune', async () => {
    const f = fakes();
    let state: LiveSession['state'] = 'starting';
    f.api.create.mockResolvedValueOnce({ session: session(1, 1, 'starting') });
    const asked: number[] = [];
    const t0 = Date.now();
    f.api.heartbeat.mockImplementation(() => {
      asked.push(Date.now() - t0);
      return Promise.resolve<LiveHeartbeat>({ state, expiresInSeconds: 60 } as never);
    });
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    await vi.advanceTimersByTimeAsync(5_500);
    // The server takes a burst of three heartbeats, then one every 2 s (04 8.5).
    expect(asked).toEqual([500, 1_000, 1_500, 3_500, 5_500]);

    // The channel plays: one heartbeat every 10 s, the burst fills again.
    state = 'live';
    await vi.advanceTimersByTimeAsync(7_000);
    state = 'starting';
    // A switch to another channel starts its tune with three quick questions again.
    f.api.tune.mockResolvedValueOnce({ session: session(2, 2, 'starting') });
    f.controller.watch(2);
    await vi.advanceTimersByTimeAsync(300); // the settle time of a command
    await flush();
    const tuned = Date.now() - t0;
    asked.length = 0;
    await vi.advanceTimersByTimeAsync(3_500);
    expect(asked.map((at) => at - tuned)).toEqual([500, 1_000, 1_500, 3_500]);
  });

  it('asks quickly only while the burst of the server has room, so fast zapping gets no 429', async () => {
    const f = fakes();
    f.api.create.mockResolvedValueOnce({ session: session(1, 1, 'starting') });
    const asked: number[] = [];
    const t0 = Date.now();
    f.api.heartbeat.mockImplementation(() => {
      asked.push(Date.now() - t0);
      return Promise.resolve<LiveHeartbeat>({ state: 'starting', expiresInSeconds: 60 } as never);
    });
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    await vi.advanceTimersByTimeAsync(1_500);
    expect(asked).toEqual([500, 1_000, 1_500]); // the burst of three is taken

    // The next channel at once: tuned at 1.8 s the bucket holds 0.65 heartbeats (a token bucket
    // of 0.5 per second, burst 3); the next one is there at 2.5 s, then one every 2 s.
    f.api.tune.mockResolvedValueOnce({ session: session(2, 2, 'starting') });
    f.controller.watch(2);
    await vi.advanceTimersByTimeAsync(300);
    await flush();
    asked.length = 0;
    await vi.advanceTimersByTimeAsync(5_000);
    expect(asked).toEqual([2_500, 4_500, 6_500]);
  });

  it('asks quickly again for a new session with the same tune number', async () => {
    const f = fakes();
    f.api.create
      .mockResolvedValueOnce({ session: session(1, 1, 'starting') })
      .mockResolvedValueOnce({ session: { ...session(1, 1, 'starting'), id: OTHER } });
    const asked: number[] = [];
    const t0 = Date.now();
    f.api.heartbeat.mockImplementation(() => {
      asked.push(Date.now() - t0);
      if (asked.length === 4) return Promise.reject(problem(410, 'live_session_gone'));
      return Promise.resolve<LiveHeartbeat>({ state: 'starting', expiresInSeconds: 60 } as never);
    });
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    await vi.advanceTimersByTimeAsync(3_500); // three quick, the fourth finds the session gone
    expect(asked).toEqual([500, 1_000, 1_500, 3_500]);
    expect(f.api.create).toHaveBeenCalledTimes(2);
    asked.length = 0;
    await vi.advanceTimersByTimeAsync(1_500);
    // A new session has its own burst of three; its tune 1 is not the old session's tune 1.
    expect(asked.map((at) => at - 3_500)).toEqual([500, 1_000, 1_500]);
  });

  it('sends the heartbeat every 10 s while it plays', async () => {
    const f = fakes();
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(f.api.heartbeat).toHaveBeenCalledTimes(3);
  });

  it('marks the sound left out when the heartbeat says the sound needs a transcode', async () => {
    const f = fakes();
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    expect(f.controller.getSnapshot().session?.decision.audioOmitted).toBeUndefined();
    f.api.heartbeat.mockResolvedValueOnce({
      state: 'live',
      expiresInSeconds: 60,
      notices: ['audio_needs_transcode'],
    });
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.controller.getSnapshot().session?.decision).toEqual({
      path: 'original',
      audioOmitted: 'containment_unavailable',
    });
    // The next channel brings its own decision.
    f.controller.watch(2);
    await vi.advanceTimersByTimeAsync(400);
    expect(f.controller.getSnapshot().session?.decision.audioOmitted).toBeUndefined();
  });

  it('opens a new session when the server says the old one is gone', async () => {
    const f = fakes();
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    f.api.heartbeat.mockRejectedValueOnce(problem(410, 'live_session_gone'));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.api.create).toHaveBeenCalledTimes(2);
    expect(f.engines).toHaveLength(1);
  });

  it('shows the error pictures of the server', async () => {
    const f = fakes();
    f.api.create.mockResolvedValueOnce({
      session: { ...session(1, 1, 'start_failed'), startError: { code: 'live_source_rejected' } },
    });
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    expect(f.controller.getSnapshot().error).toEqual({ kind: 'sourceRefused' });

    f.api.tune.mockResolvedValueOnce({
      session: {
        ...session(2, 2, 'start_failed'),
        decision: { path: 'audio_transcode', reason: 'containment_unavailable' },
        startError: { code: 'transcode_busy' },
      },
    });
    f.controller.watch(2);
    await vi.advanceTimersByTimeAsync(400);
    expect(f.controller.getSnapshot().error).toEqual({ kind: 'transcodeOff' });

    f.api.tune.mockRejectedValueOnce(problem(503, 'live_capacity'));
    f.controller.watch(3);
    await vi.advanceTimersByTimeAsync(1_100);
    expect(f.controller.getSnapshot().error).toEqual({ kind: 'busy' });

    f.api.tune.mockRejectedValueOnce(problem(404, 'not_found'));
    f.controller.watch(4);
    await vi.advanceTimersByTimeAsync(1_100);
    expect(f.controller.getSnapshot().error).toEqual({ kind: 'gone' });
  });

  it('names a replaced PIN (403 profile_required) apart from every other refusal', async () => {
    const f = fakes();
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    // The PIN of the profile was replaced (E-28-63 (b)): the session ends (410), a new one is refused.
    f.api.heartbeat.mockRejectedValueOnce(problem(410, 'live_session_gone'));
    f.api.create.mockRejectedValueOnce(problem(403, 'profile_required'));
    await vi.advanceTimersByTimeAsync(10_100);
    expect(f.controller.getSnapshot().error).toEqual({ kind: 'profileRequired' });
  });

  it('keeps a missing confirmation apart from an outage, and an unknown code general', () => {
    expect(startErrorKind('live_channel_not_permitted')).toBe('notPermitted');
    expect(startErrorKind('live_source_unreachable')).toBe('unreachable');
    expect(startErrorKind('live_something_newer')).toBe('failed');
  });

  it('answers «not found» when the first channel is invisible', async () => {
    const f = fakes();
    f.api.create.mockRejectedValueOnce(problem(404, 'not_found'));
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    expect(f.controller.getSnapshot().error).toEqual({ kind: 'notFound' });
  });

  it('asks the heartbeat after a network error and ends the session when destroyed', async () => {
    const f = fakes();
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    f.api.heartbeat.mockResolvedValueOnce({
      state: 'reconnecting',
      retryInSeconds: 20,
      expiresInSeconds: 60,
    } as never);
    f.events().onNetworkError();
    await flush();
    expect(f.controller.getSnapshot()).toMatchObject({ phase: 'reconnecting', retryIn: 20 });
    f.controller.destroy();
    expect(f.api.end).toHaveBeenCalledWith(SESSION);
    expect(f.destroyed[0]).toHaveBeenCalled();
  });
  it('names the list and the direction of a switch for the preload (contract 1.50.0)', async () => {
    const f = fakes();
    const controller = f.controller;
    controller.setZapList({ kind: 'favorites' });
    controller.attach(document.createElement('video'));
    controller.start();
    await flush();
    expect(f.api.create).toHaveBeenCalledWith(1, expect.anything(), { kind: 'favorites' });
    controller.watch(2, 'next');
    await vi.advanceTimersByTimeAsync(400);
    expect(f.api.tune).toHaveBeenLastCalledWith(SESSION, 2, {
      direction: 'next',
      zapList: { kind: 'favorites' },
    });
    controller.setZapList({ kind: 'group', groupId: 4 });
    controller.watch(1, 'previous');
    await vi.advanceTimersByTimeAsync(1_100);
    expect(f.api.tune).toHaveBeenLastCalledWith(SESSION, 1, {
      direction: 'previous',
      zapList: { kind: 'group', groupId: 4 },
    });
    // A number or the channel list tunes directly.
    controller.watch(3);
    await vi.advanceTimersByTimeAsync(1_100);
    expect(f.api.tune).toHaveBeenLastCalledWith(SESSION, 3, {
      direction: 'direct',
      zapList: { kind: 'group', groupId: 4 },
    });
    controller.destroy();
  });

  it('says zapUiOpen at once when the channel list opens, and in every heartbeat while open', async () => {
    const f = fakes();
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.api.heartbeat).toHaveBeenLastCalledWith(SESSION, true, false);
    // Opened 1 s after a heartbeat: the next one comes 2 s after the last, not 10 s.
    await vi.advanceTimersByTimeAsync(1_000);
    f.controller.setZapUiOpen(true);
    await vi.advanceTimersByTimeAsync(999);
    expect(f.api.heartbeat).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(f.api.heartbeat).toHaveBeenCalledTimes(2);
    expect(f.api.heartbeat).toHaveBeenLastCalledWith(SESSION, true, true);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.api.heartbeat).toHaveBeenLastCalledWith(SESSION, true, true);
    f.controller.setZapUiOpen(false);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.api.heartbeat).toHaveBeenLastCalledWith(SESSION, true, false);
    expect(f.api.heartbeat).toHaveBeenCalledTimes(4);
  });

  it('shows the fallback source while the notice lasts, the toast once per session', async () => {
    const f = fakes();
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    f.controller.onPlaying();
    const beat = (notices: LiveHeartbeat['notices']) =>
      f.api.heartbeat.mockResolvedValueOnce({ state: 'live', expiresInSeconds: 60, notices });
    beat(['source_switched']);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.controller.getSnapshot()).toMatchObject({ onFallback: true, fallbackToasts: 1 });
    // The session plays on: no new tune, no new session.
    expect(f.api.create).toHaveBeenCalledTimes(1);
    expect(f.api.tune).not.toHaveBeenCalled();
    beat(['source_switched']);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.controller.getSnapshot()).toMatchObject({ onFallback: true, fallbackToasts: 1 });
    // A notice the player does not know changes nothing; without the notice the sign goes.
    beat(['some_future_notice' as never]);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.controller.getSnapshot()).toMatchObject({ onFallback: false, fallbackToasts: 1 });
    // Another channel of the same session on a fallback: the sign again, no second toast.
    f.controller.watch(2);
    expect(f.controller.getSnapshot().onFallback).toBeUndefined();
    await vi.advanceTimersByTimeAsync(400);
    f.controller.onPlaying();
    beat(['source_switched']);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.controller.getSnapshot()).toMatchObject({ onFallback: true, fallbackToasts: 1 });
  });

  it('writes the measuring hooks only when a measuring run listens', async () => {
    const f = fakes();
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    f.controller.watch(2, 'next');
    await vi.advanceTimersByTimeAsync(400);
    expect(window.__slouchcatLiveTimings).toBeUndefined();

    window.__slouchcatLiveTimings = [];
    try {
      f.controller.watch(3, 'next');
      await vi.advanceTimersByTimeAsync(1_100);
      f.events().onLoaded?.('list');
      f.events().onLoaded?.('segment');
      f.events().onLoaded?.('segment');
      f.controller.onPlaying();
      const [entry, ...rest] = window.__slouchcatLiveTimings;
      expect(rest).toEqual([]);
      expect(entry).toMatchObject({
        channelId: 3,
        direction: 'next',
        tune: 3,
        server: { admit: 1.5, receive: 40, total: 60 },
        t1Source: 'playing',
      });
      expect(entry!.answered).toBeGreaterThanOrEqual(entry!.t0);
      expect(entry!.listLoaded).toBeGreaterThanOrEqual(entry!.answered!);
      expect(entry!.firstSegment).toBeGreaterThanOrEqual(entry!.listLoaded!);
      expect(entry!.t1).toBeGreaterThanOrEqual(entry!.firstSegment!);
    } finally {
      delete window.__slouchcatLiveTimings;
    }
  });
});

describe('shownChannel: the chosen channel as the player knows it (LiveState.shown of the apps)', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  const entry = (id: number, state: NonNullable<LiveSession['channel']>['state']) => ({
    ...session(id, 1).channel!,
    state,
  });

  it('takes the state of the session, not the one of a list read before', async () => {
    const f = fakes();
    const shown = (id: number, state: Parameters<typeof entry>[1]) =>
      shownChannel(f.controller.getSnapshot(), entry(id, state)).state;
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    // Before any answer an entry keeps its own state.
    expect(shown(1, 'not_permitted')).toBe('not_permitted');
    await flush();
    expect(shown(1, 'not_permitted')).toBe('ok');
    // Every other channel stays as its list says.
    expect(shown(2, 'not_permitted')).toBe('not_permitted');
  });

  it('follows the newest answer, and a picture proves a lock wrong', async () => {
    const f = fakes();
    const shown = (state: Parameters<typeof entry>[1]) =>
      shownChannel(f.controller.getSnapshot(), entry(1, state)).state;
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    f.controller.onRead([entry(2, 'ok'), entry(1, 'disturbed')]);
    expect(shown('ok')).toBe('disturbed');
    f.controller.onRead([entry(2, 'not_permitted')]);
    expect(shown('ok')).toBe('disturbed');
    f.controller.onRead([entry(1, 'not_permitted')]);
    expect(shown('ok')).toBe('not_permitted');
    f.controller.onPlaying();
    expect(shown('ok')).toBe('unknown');
    // Another channel: nothing is known of it yet.
    f.controller.watch(2);
    expect(shownChannel(f.controller.getSnapshot(), entry(2, 'disturbed')).state).toBe('disturbed');
  });

  it('shows the lock of a refused start, and none older than another error', async () => {
    const f = fakes();
    const shown = (state: Parameters<typeof entry>[1]) =>
      shownChannel(f.controller.getSnapshot(), entry(1, state)).state;
    f.api.create.mockResolvedValueOnce({
      session: {
        ...session(1, 1, 'start_failed'),
        startError: { code: 'live_channel_not_permitted' },
      },
    });
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    expect(shown('ok')).toBe('not_permitted');

    f.api.tune.mockResolvedValueOnce({
      session: {
        ...session(1, 2, 'start_failed'),
        startError: { code: 'live_source_unreachable' },
        channel: entry(1, 'not_permitted'),
      },
    });
    f.controller.retry();
    await flush();
    expect(f.controller.getSnapshot().error?.kind).toBe('unreachable');
    expect(shown('ok')).toBe('unknown');
    // A newer answer brings it back.
    f.controller.onRead([entry(1, 'not_permitted')]);
    expect(shown('ok')).toBe('not_permitted');
  });
});
