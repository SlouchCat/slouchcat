import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/client';
import type { LiveSession } from './controller';
import type { LiveEngine, LiveTimeline } from './engine';
import { RecordingPlayback, type RecordingApi, type RecordingStart } from './recordingPlayback';

// The playback of a recording (concept 28 stage 5, LS-10, 11 6) against a fake server and a fake
// engine: the place it starts, the position in the heartbeat, a growing list, the jump of a converted
// session, and the end of a deleted recording or a replaced PIN.

const SESSION = '01JC0000000000000000000000';
const RECORDING = '01JC0000000000000000000R01';
const START = Date.parse('2026-11-28T20:13:00+01:00');

function session(extra: Partial<LiveSession> = {}): LiveSession {
  return {
    id: SESSION,
    kind: 'recording',
    tune: 1,
    playlistUrl: `/live/play/${SESSION}/1/index.m3u8?lt=x`,
    heartbeatSeconds: 10,
    state: 'recording_done',
    decision: { path: 'original' },
    tracks: { audio: [], subtitles: [], qualities: ['auto'] },
    startPosition: 120,
    ...extra,
  };
}

const problem = (status: number, code: string) =>
  new ApiError(status, { type: 'about:blank', title: code, status, code });

function fakes(start: RecordingStart = { kind: 'server' }, first: LiveSession = session()) {
  let line: LiveTimeline | null = null;
  const loads: unknown[][] = [];
  const api = {
    create: vi.fn(() => Promise.resolve(first)),
    heartbeat: vi.fn(() => Promise.resolve({ state: first.state, expiresInSeconds: 60 } as const)),
    seek: vi.fn((_id: string, date: number) =>
      Promise.resolve(
        session({ startPosition: 1, decision: first.decision, playlistUrl: `/x/${date}` }),
      ),
    ),
    output: vi.fn(() => Promise.resolve(session())),
    end: vi.fn(),
  } satisfies RecordingApi;
  // `satisfies` keeps the spies' own types: asserting on them is no unbound method.
  const engine = {
    reportsLoads: true,
    load: vi.fn((...args: unknown[]) => void loads.push(args)),
    swap: vi.fn(),
    timeline: vi.fn(() => line),
    seekTo: vi.fn(() => false),
    toLive: vi.fn(),
    setTimeShift: vi.fn(),
    stop: vi.fn(),
    retry: vi.fn(),
    destroy: vi.fn(),
  } satisfies LiveEngine;
  const video = document.createElement('video');
  const playback = new RecordingPlayback(
    RECORDING,
    {
      api,
      capabilities: () => ({ video: ['h264'], audio: ['aac'], hls: 'mse' }),
      engine: () => Promise.resolve(engine),
      url: (path) => `/api/v1${path}`,
    },
    start,
  );
  playback.attach(video);
  return {
    api,
    engine,
    loads,
    playback,
    video,
    setLine: (next: LiveTimeline | null) => (line = next),
  };
}

async function flush() {
  for (let i = 0; i < 6; i++) await Promise.resolve();
}

describe('RecordingPlayback', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('opens a session of the recording and plays from the place of the server', async () => {
    const f = fakes();
    f.playback.begin();
    await flush();
    expect(f.api.create).toHaveBeenCalledWith(RECORDING, expect.any(Object));
    expect(f.loads).toEqual([
      [`/api/v1/live/play/${SESSION}/1/index.m3u8?lt=x`, 120, { timeShift: true }],
    ]);
    expect(f.playback.getSnapshot().phase).toBe('playing');
  });

  it('«Von vorne» starts at the programme, after the pre-roll', async () => {
    const f = fakes({ kind: 'at', date: START });
    f.playback.begin();
    await flush();
    expect(f.loads).toEqual([
      [`/api/v1/live/play/${SESSION}/1/index.m3u8?lt=x`, undefined, { timeShift: true, at: START }],
    ]);
  });

  it('a converted session asks the server for the place and loads the list it answers', async () => {
    const f = fakes(
      { kind: 'at', date: START },
      session({ decision: { path: 'video_transcode', reason: 'video_codec' } }),
    );
    f.playback.begin();
    await flush();
    await vi.advanceTimersByTimeAsync(0);
    expect(f.api.seek).toHaveBeenCalledWith(SESSION, START);
    expect(f.loads).toEqual([[`/api/v1/x/${START}`, 1, { timeShift: true }]]);
  });

  it('reports the place in the list and in time, and knows a growing recording', async () => {
    const f = fakes(undefined, session({ state: 'recording_live' }));
    f.api.heartbeat.mockResolvedValue({ state: 'recording_live', expiresInSeconds: 60 } as never);
    f.playback.begin();
    await flush();
    expect(f.playback.getSnapshot().growing).toBe(true);
    f.video.currentTime = 0;
    f.setLine({ position: START + 5_000, start: START, end: START + 60_000 });
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.api.heartbeat).toHaveBeenLastCalledWith(SESSION, {
      playing: true,
      positionMs: 0,
      positionDateTime: START + 5_000,
    });
  });

  it('a deleted recording ends the playback: the session is gone, a new one is not found', async () => {
    const f = fakes();
    f.playback.begin();
    await flush();
    f.api.heartbeat.mockRejectedValueOnce(problem(410, 'live_session_gone'));
    f.api.create.mockRejectedValueOnce(problem(404, 'not_found'));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.api.create).toHaveBeenCalledTimes(2);
    expect(f.playback.getSnapshot()).toMatchObject({ phase: 'error', error: { kind: 'gone' } });
    expect(f.engine.stop).toHaveBeenCalled();
  });

  it('a replaced PIN sends the viewer to the profile picker (403 profile_required)', async () => {
    const f = fakes();
    f.playback.begin();
    await flush();
    f.api.heartbeat.mockRejectedValueOnce(problem(410, 'live_session_gone'));
    f.api.create.mockRejectedValueOnce(problem(403, 'profile_required'));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(f.playback.getSnapshot().error).toEqual({ kind: 'profileRequired' });
  });

  it('a recording that needs a conversion the server has not says so', async () => {
    const f = fakes(
      undefined,
      session({
        state: 'start_failed',
        decision: { path: 'video_transcode', reason: 'containment_unavailable' },
      }),
    );
    f.playback.begin();
    await flush();
    expect(f.playback.getSnapshot().error).toEqual({ kind: 'transcodeOff' });
    expect(f.loads).toEqual([]);
  });

  it('ends its session when the page goes', async () => {
    const f = fakes();
    f.playback.begin();
    await flush();
    f.playback.destroy();
    expect(f.api.end).toHaveBeenCalledWith(SESSION);
    expect(f.engine.destroy).toHaveBeenCalled();
  });
});
