import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/client';
import type { LiveEngine } from './engine';
import {
  GIVE_UP_MS,
  isBehind,
  lagOf,
  LivePlayback,
  LOADING_HINT_MS,
  PAUSE_BEAT_MS,
  PAUSE_NOTICE_MS,
} from './playback';
import type { LivePause, LivePauseControl } from './queries';

function fakeEngine() {
  const loads: string[] = [];
  const calls: string[] = [];
  let stops = 0;
  const engine: LiveEngine = {
    player: 'player-1',
    load: (url, behind) => loads.push(behind ? `${url} behind` : url),
    stop: () => {
      stops += 1;
    },
    pause: () => calls.push('pause'),
    resume: () => calls.push('resume'),
    live: () => calls.push('live'),
    goLive: (url) => calls.push(`goLive ${url}`),
    destroy: () => {},
  };
  return { engine, loads, calls, stops: () => stops };
}

/**
 * The server's side of setLivePause: it records the calls and answers with `answer`, which a test
 * replaces (a refusal, a pause that is gone).
 */
function fakeServer() {
  const calls: string[] = [];
  const server = {
    calls,
    answer: (state: string): Promise<LivePause> =>
      Promise.resolve(
        state === 'live'
          ? { state: 'live', behindSeconds: 0, storedSeconds: 0 }
          : {
              state: state === 'paused' ? 'paused' : 'behind',
              behindSeconds: 5,
              storedSeconds: 5,
            },
      ),
    control: ((channelId, state, keepalive) => {
      calls.push(`${channelId} ${state}${keepalive ? ' keepalive' : ''}`);
      return server.answer(state);
    }) as LivePauseControl,
  };
  return server;
}

const refusal = (reason: string) =>
  Promise.reject(
    new ApiError(409, {
      type: 'about:blank',
      title: 'refused',
      status: 409,
      code: 'live_pause_unavailable',
      reason,
    } as ConstructorParameters<typeof ApiError>[1]),
  );

const url = (id: number) => `/hls/${id}`;

describe('LivePlayback', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('loads the channel at once and ends the request before on a switch', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    live.start(2);
    expect(fake.loads).toEqual(['/hls/1', '/hls/2']);
    expect(fake.stops()).toBe(1);
    expect(live.getState().channelId).toBe(2);
  });

  it('opens a channel chosen before the engine is ready', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.start(5);
    expect(fake.loads).toEqual([]);
    live.attach(fake.engine);
    expect(fake.loads).toEqual(['/hls/5']);
  });

  it('says «Sender wird geladen» after a second without a picture, and plays with one', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    vi.advanceTimersByTime(LOADING_HINT_MS - 1);
    expect(live.getState().loading).toBe(false);
    vi.advanceTimersByTime(1);
    expect(live.getState().loading).toBe(true);
    live.onPicture();
    expect(live.getState()).toMatchObject({ playing: true, loading: false, error: null });
  });

  it('ends at once on 415 and on 409 live_conversions_busy', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    live.onFailure({ status: 415, code: 'live_not_playable' });
    expect(live.getState().error).toBe('notPlayable');
    live.start(2);
    live.onFailure({ status: 409, code: 'live_conversions_busy' });
    expect(live.getState().error).toBe('conversionsBusy');
    vi.advanceTimersByTime(GIVE_UP_MS * 2);
    expect(fake.loads).toEqual(['/hls/1', '/hls/2']);
  });

  it('asks again after damaged pictures; a codec the browser cannot decode ends at once', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    live.onFailure({ damaged: true });
    expect(live.getState().error).toBeNull();
    vi.advanceTimersByTime(0);
    expect(fake.loads).toEqual(['/hls/1', '/hls/1']);
    live.onFailure({ media: true });
    expect(live.getState().error).toBe('notPlayable');
    vi.advanceTimersByTime(GIVE_UP_MS * 2);
    expect(fake.loads).toEqual(['/hls/1', '/hls/1']);
  });

  it('a dropout without a picture ends in the message after a minute, never loads for good', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    // The engine skips a damaged picture: a dropout from the page's view.
    live.onStall();
    vi.advanceTimersByTime(GIVE_UP_MS - 1);
    expect(live.getState()).toMatchObject({ loading: true, error: null });
    vi.advanceTimersByTime(1);
    expect(live.getState()).toMatchObject({ loading: false, error: 'disturbed' });
  });

  it('asks again after 429 like after a 5xx: at once, 0.5, 1, 2 s, then every 5 s', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    const failAndWait = (ms: number) => {
      live.onFailure({ status: 429, code: 'live_too_many_requests' });
      const before = fake.loads.length;
      if (ms > 0) {
        vi.advanceTimersByTime(ms - 1);
        expect(fake.loads.length).toBe(before);
      }
      vi.advanceTimersByTime(1);
      expect(fake.loads.length).toBe(before + 1);
    };
    for (const wait of [0, 500, 1_000, 2_000, 5_000, 5_000]) failAndWait(wait);
    expect(live.getState().error).toBeNull();
  });

  it('shows the running channels of live_slots_busy at once and gives up after a minute', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    const busy = { status: 409, code: 'live_slots_busy', channels: [{ id: 7, name: 'Sieben' }] };
    live.onFailure(busy);
    expect(live.getState().running).toEqual([{ id: 7, name: 'Sieben' }]);
    expect(live.getState().error).toBeNull();
    for (let elapsed = 0; elapsed < GIVE_UP_MS; elapsed += 500) {
      vi.advanceTimersByTime(500);
      live.onFailure(busy);
    }
    vi.advanceTimersByTime(GIVE_UP_MS);
    expect(live.getState().error).toBe('slotsBusy');
    const loads = fake.loads.length;
    vi.advanceTimersByTime(GIVE_UP_MS);
    expect(fake.loads.length).toBe(loads);

    // «Nochmals»: a new sequence.
    live.retry();
    expect(fake.loads.length).toBe(loads + 1);
    expect(live.getState()).toMatchObject({ error: null, running: [] });
  });

  it('takes the running channels away when a later attempt gets another answer', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    live.onFailure({ status: 409, code: 'live_slots_busy', channels: [{ id: 7, name: 'Sieben' }] });
    expect(live.getState().running).toHaveLength(1);
    vi.advanceTimersByTime(0);
    live.onFailure({ status: 503 });
    expect(live.getState()).toMatchObject({ running: [], error: null });
    vi.advanceTimersByTime(GIVE_UP_MS);
    expect(live.getState()).toMatchObject({ running: [], error: 'disturbed' });
  });

  it('ignores events after the request ended and stops on leaving', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    live.stop();
    live.onPicture();
    live.onFailure({ status: 503 });
    expect(live.getState()).toMatchObject({ channelId: null, playing: false, error: null });
    expect(fake.stops()).toBe(1);
  });

  it('reads «hier nicht abspielbar» without a request in a browser without HLS', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.unsupported();
    live.start(3);
    live.attach(fake.engine);
    expect(live.getState()).toMatchObject({ channelId: 3, error: 'notPlayable' });
    expect(fake.loads).toEqual([]);
  });

  it('holds a channel without a request: the request before ends at once', () => {
    const fake = fakeEngine();
    const live = new LivePlayback(url);
    live.attach(fake.engine);
    live.start(1);
    live.hold(2);
    expect(fake.stops()).toBe(1);
    expect(fake.loads).toEqual(['/hls/1']);
    expect(live.getState()).toMatchObject({ channelId: 2, playing: false, error: null });
    live.onFailure({ status: 503 });
    expect(live.getState().error).toBeNull();
    live.start(2);
    expect(fake.loads).toEqual(['/hls/1', '/hls/2']);
  });

  describe('the pause over the server (package 11)', () => {
    /** A playing channel 1 with a fake clock and a fake server. */
    function playing() {
      const fake = fakeEngine();
      const server = fakeServer();
      let now = 1_000_000;
      const clock = {
        now: () => now,
        pass: async (ms: number) => {
          now += ms;
          await vi.advanceTimersByTimeAsync(ms);
        },
      };
      const live = new LivePlayback(url, server.control, clock.now);
      live.attach(fake.engine);
      live.start(1);
      live.onPicture();
      return { fake, server, live, clock };
    }

    it('pauses through the server, repeats the sign of life, and resumes behind live', async () => {
      const { fake, server, live, clock } = playing();
      live.togglePause();
      expect(live.getState()).toMatchObject({ paused: true, behindMs: 0 });
      expect(fake.calls).toEqual(['pause']);
      await clock.pass(0);
      // The server's lag, and from its answer on it grows by itself.
      expect(live.getState()).toMatchObject({ paused: true, behindMs: 5_000 });
      await clock.pass(PAUSE_BEAT_MS);
      expect(server.calls).toEqual(['1 paused', '1 paused']);
      server.answer = () =>
        Promise.resolve({ state: 'behind', behindSeconds: 252, storedSeconds: 250 });
      live.togglePause();
      expect(server.calls).toEqual(['1 paused', '1 paused', '1 playing']);
      await clock.pass(0);
      expect(live.getState()).toMatchObject({ paused: false, pausedAt: null, behindMs: 252_000 });
      expect(fake.calls).toEqual(['pause', 'resume']);
      // Playing on keeps the lag and sends no sign of life; the request stays open.
      await clock.pass(2 * PAUSE_BEAT_MS);
      expect(lagOf(live.getState(), clock.now())).toBe(252_000);
      expect(isBehind(live.getState())).toBe(true);
      expect(server.calls).toHaveLength(3);
      expect(fake.stops()).toBe(0);
    });

    it('plays on live with the reason when the server refuses the pause', async () => {
      const { fake, server, live, clock } = playing();
      server.answer = () => refusal('limit');
      live.pause();
      await clock.pass(0);
      expect(fake.calls).toEqual(['pause', 'live']);
      expect(live.getState()).toMatchObject({
        paused: false,
        behindMs: 0,
        notice: 'refused.limit',
      });
      await clock.pass(PAUSE_NOTICE_MS);
      expect(live.getState().notice).toBeNull();
      // Without a reason (404, the net, a 5xx) the pause failed: no word on the pause store.
      for (const error of [
        new ApiError(404, null),
        new TypeError('offline'),
        new ApiError(503, null),
      ]) {
        server.answer = () => Promise.reject(error);
        live.pause();
        await clock.pass(0);
        expect(live.getState().notice).toBe('failed');
        await clock.pass(PAUSE_NOTICE_MS);
      }
      // The store's own state still reads as its reason.
      server.answer = () => refusal('unusable');
      live.pause();
      await clock.pass(0);
      expect(live.getState().notice).toBe('refused.unusable');
      expect(server.calls).toEqual(['1 paused', '1 paused', '1 paused', '1 paused', '1 paused']);
    });

    it('jumps to live with `l`: the server ends the pause, then a new request at the edge', async () => {
      const { fake, server, live, clock } = playing();
      live.pause();
      await clock.pass(10_000);
      live.toLive();
      expect(live.getState()).toMatchObject({ paused: false, behindMs: 0, notice: null });
      expect(isBehind(live.getState())).toBe(false);
      expect(fake.calls).toEqual(['pause']);
      await clock.pass(0);
      expect(server.calls).toEqual(['1 paused', '1 live']);
      expect(fake.calls).toEqual(['pause', 'goLive /hls/1']);
      // At live, `l` does nothing.
      live.toLive();
      expect(server.calls).toHaveLength(2);
    });

    it('jumps to live between two attempts: the waiting attempt goes at once, at the edge', async () => {
      const { fake, server, live, clock } = playing();
      live.pause();
      await clock.pass(10_000);
      live.resume();
      await clock.pass(0);
      expect(isBehind(live.getState())).toBe(true);
      // Behind live the request drops twice: the second attempt waits 0.5 s.
      live.onFailure({ status: 503 });
      await clock.pass(0);
      expect(fake.loads.at(-1)).toBe('/hls/1 behind');
      live.onFailure({ status: 503 });
      const loads = fake.loads.length;
      live.toLive();
      expect(live.getState()).toMatchObject({ paused: false, behindMs: 0 });
      await clock.pass(0);
      // The server ended the pause first, then the attempt at the live edge.
      expect(server.calls.at(-1)).toBe('1 live');
      expect(fake.loads.slice(loads)).toEqual(['/hls/1']);
      // The wait of the sequence does not load a second time.
      await clock.pass(1_000);
      expect(fake.loads.slice(loads)).toEqual(['/hls/1']);
    });

    it('pauses only a running picture', () => {
      const fake = fakeEngine();
      const server = fakeServer();
      const live = new LivePlayback(url, server.control);
      live.attach(fake.engine);
      live.start(1);
      live.pause();
      expect(live.getState().paused).toBe(false);
      expect(fake.calls).toEqual([]);
      expect(server.calls).toEqual([]);
    });

    it('says why the store stopped, plays the stored part, then live with a hint', async () => {
      const { fake, server, live, clock } = playing();
      live.pause();
      await clock.pass(0);
      server.answer = () =>
        Promise.resolve({ state: 'paused', behindSeconds: 1800, storedSeconds: 1800, end: 'full' });
      await clock.pass(PAUSE_BEAT_MS);
      expect(live.getState()).toMatchObject({ paused: true, end: 'full' });
      server.answer = () =>
        Promise.resolve({ state: 'behind', behindSeconds: 1830, storedSeconds: 1800, end: 'full' });
      live.resume();
      await clock.pass(0);
      expect(live.getState()).toMatchObject({ paused: false, end: 'full', behindMs: 1_830_000 });
      // The playlist ended and its last segment played: live follows, with the hint.
      live.onEnded();
      await clock.pass(0);
      expect(fake.calls).toEqual(['pause', 'resume', 'goLive /hls/1']);
      expect(live.getState()).toMatchObject({ end: null, behindMs: 0, notice: 'toLive' });
      await clock.pass(PAUSE_NOTICE_MS);
      expect(live.getState().notice).toBeNull();
    });

    it('asks why when the playlist of the store ends while behind', async () => {
      const { server, live, clock } = playing();
      live.pause();
      await clock.pass(0);
      live.resume();
      await clock.pass(0);
      server.answer = () =>
        Promise.resolve({ state: 'behind', behindSeconds: 9, storedSeconds: 4, end: 'source' });
      live.onEndList();
      await clock.pass(0);
      expect(live.getState()).toMatchObject({ end: 'source', paused: false });
      expect(server.calls).toEqual(['1 paused', '1 playing', '1 playing']);
    });

    it('goes live with «Pause verloren» when the server lost the pause', async () => {
      const { fake, server, live, clock } = playing();
      live.pause();
      await clock.pass(0);
      // The sign of life finds no pause (a restart of the server): resuming goes live.
      server.answer = () => Promise.reject(new ApiError(404, null));
      await clock.pass(PAUSE_BEAT_MS);
      live.resume();
      await clock.pass(0);
      expect(fake.calls).toEqual(['pause', 'goLive /hls/1']);
      expect(live.getState()).toMatchObject({ paused: false, behindMs: 0, notice: 'expired' });

      // The server answers `live` to «Fortsetzen»: the same.
      server.answer = (state) =>
        Promise.resolve(
          state === 'paused'
            ? { state: 'paused', behindSeconds: 1, storedSeconds: 1 }
            : { state: 'live', behindSeconds: 0, storedSeconds: 0 },
        );
      live.onPicture();
      live.pause();
      await clock.pass(0);
      live.resume();
      await clock.pass(0);
      expect(fake.calls.slice(-2)).toEqual(['pause', 'goLive /hls/1']);
      expect(live.getState().notice).toBe('expired');
    });

    it('a dropout while behind stays a dropout', async () => {
      const { fake, live, clock } = playing();
      live.pause();
      await clock.pass(5_000);
      live.resume();
      await clock.pass(0);
      live.onStall();
      expect(fake.calls).toEqual(['pause', 'resume']);
      expect(live.getState()).toMatchObject({ playing: false, behindMs: 5_000 });
    });

    it('a new request behind live goes on from the store; without it, live', async () => {
      const { fake, server, live, clock } = playing();
      live.pause();
      await clock.pass(0);
      live.resume();
      await clock.pass(0);
      live.onFailure({ status: 503 });
      await clock.pass(0);
      expect(fake.loads).toEqual(['/hls/1', '/hls/1 behind']);
      expect(live.getState()).toMatchObject({ behindMs: 5_000, notice: null });
      expect(server.calls).toEqual(['1 paused', '1 playing', '1 playing']);

      server.answer = () => Promise.resolve({ state: 'live', behindSeconds: 0, storedSeconds: 0 });
      live.onFailure({ status: 503 });
      await clock.pass(500);
      expect(fake.calls).toEqual(['pause', 'resume', 'live']);
      expect(live.getState()).toMatchObject({ behindMs: 0, notice: 'expired' });
    });

    it('another channel and leaving end the pause without waiting', async () => {
      const { server, live, clock } = playing();
      live.pause();
      await clock.pass(5_000);
      live.start(2);
      expect(live.getState()).toMatchObject({ channelId: 2, paused: false, behindMs: 0 });
      expect(server.calls).toEqual(['1 paused', '1 live keepalive']);
      live.onPicture();
      live.pause();
      await clock.pass(0);
      live.stop();
      expect(server.calls).toEqual([
        '1 paused',
        '1 live keepalive',
        '2 paused',
        '2 live keepalive',
      ]);
      // No sign of life after leaving.
      await clock.pass(2 * PAUSE_BEAT_MS);
      expect(server.calls).toHaveLength(4);
    });
  });
});
