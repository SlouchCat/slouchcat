import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/client';
import type { LiveEngine, LiveEngineEvents } from './engine';
import { LiveController, type LiveApi, type LiveHeartbeat, type LiveSession } from './controller';

// The live session of the player against a fake server and a fake engine (concept 28, T-9,
// AK-L-088, AK-L-192): one engine over every switch, the playlist only once the server reports
// `live`, fast zapping tunes only the last channel, a gone session opens again, and the error
// pictures of 14 section 4.12 follow the server's answers.

const SESSION = '01JC0000000000000000000000';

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
    create: vi.fn((channelId: number) => Promise.resolve(session(channelId, ++tune))),
    tune: vi.fn((_id: string, channelId: number) => Promise.resolve(session(channelId, ++tune))),
    heartbeat: vi.fn(() => Promise.resolve<LiveHeartbeat>({ state: 'live', expiresInSeconds: 60 })),
    output: vi.fn(() => Promise.resolve(session(1, tune))),
    end: vi.fn(),
  } satisfies LiveApi;
  const destroyed: ReturnType<typeof vi.fn>[] = [];
  const engine = vi.fn((_video: HTMLVideoElement, e: LiveEngineEvents) => {
    events = e;
    const destroy = vi.fn();
    const made: LiveEngine = {
      load: vi.fn((url: string) => void loads.push(url)),
      swap: vi.fn(),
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
    expect(f.api.tune).toHaveBeenLastCalledWith(SESSION, 9);
    f.controller.onPlaying();
    expect(f.controller.getSnapshot().phase).toBe('live');
  });

  it('loads the playlist only once the server reports the channel live', async () => {
    const f = fakes();
    f.api.create.mockResolvedValueOnce({
      ...session(1, 1, 'starting'),
      startingReason: 'connecting',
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
    // While it starts the heartbeat asks every 2 s.
    await vi.advanceTimersByTimeAsync(2_000);
    expect(f.controller.getSnapshot().startingReason).toBe('waiting_picture');
    await vi.advanceTimersByTimeAsync(2_000);
    expect(f.loads).toHaveLength(1);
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
      ...session(1, 1, 'start_failed'),
      startError: { code: 'live_source_rejected' },
    });
    f.controller.attach(document.createElement('video'));
    f.controller.start();
    await flush();
    expect(f.controller.getSnapshot().error).toEqual({ kind: 'sourceRefused' });

    f.api.tune.mockResolvedValueOnce({
      ...session(2, 2, 'start_failed'),
      decision: { path: 'audio_transcode', reason: 'containment_unavailable' },
      startError: { code: 'transcode_busy' },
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
});
