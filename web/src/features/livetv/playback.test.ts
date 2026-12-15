import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { LiveEngine } from './engine';
import {
  FULL_CHECK_MS,
  GIVE_UP_MS,
  isBehind,
  lagOf,
  LivePlayback,
  LOADING_HINT_MS,
  PAUSE_NOTICE_MS,
} from './playback';

function fakeEngine() {
  const loads: string[] = [];
  const calls: string[] = [];
  let stops = 0;
  let full = false;
  const engine: LiveEngine = {
    load: (url) => loads.push(url),
    stop: () => {
      stops += 1;
    },
    pause: () => calls.push('pause'),
    resume: () => calls.push('resume'),
    bufferFull: () => full,
    stopLoading: () => calls.push('stopLoading'),
    goLive: (url) => calls.push(`goLive ${url}`),
    destroy: () => {},
  };
  return {
    engine,
    loads,
    calls,
    stops: () => stops,
    fill: () => {
      full = true;
    },
  };
}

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

  describe('the pause in the browser (12.1, 12.2)', () => {
    /** A playing channel 1 with a fake clock. */
    function playing() {
      const fake = fakeEngine();
      let now = 1_000_000;
      const clock = {
        now: () => now,
        pass: (ms: number) => {
          now += ms;
          vi.advanceTimersByTime(ms);
        },
      };
      const live = new LivePlayback(url, clock.now);
      live.attach(fake.engine);
      live.start(1);
      live.onPicture();
      return { fake, live, clock };
    }

    it('pauses and resumes behind live by the pause, without catching up', () => {
      const { fake, live, clock } = playing();
      live.togglePause();
      expect(live.getState()).toMatchObject({ paused: true, behindMs: 0 });
      clock.pass(252_000);
      expect(lagOf(live.getState(), clock.now())).toBe(252_000);
      live.togglePause();
      expect(live.getState()).toMatchObject({ paused: false, pausedAt: null, behindMs: 252_000 });
      // Playing on keeps the lag: nothing catches up while behind.
      clock.pass(60_000);
      expect(lagOf(live.getState(), clock.now())).toBe(252_000);
      expect(isBehind(live.getState())).toBe(true);
      expect(fake.calls).toEqual(['pause', 'resume']);
      // The request stays open the whole time: the server knows nothing of the pause.
      expect(fake.stops()).toBe(0);
    });

    it('jumps to live in the live setting with `l`', () => {
      const { fake, live, clock } = playing();
      live.pause();
      clock.pass(10_000);
      live.toLive();
      expect(live.getState()).toMatchObject({ paused: false, behindMs: 0, notice: null });
      expect(isBehind(live.getState())).toBe(false);
      expect(fake.calls).toEqual(['pause', 'goLive /hls/1']);
      // At live, `l` does nothing.
      live.toLive();
      expect(fake.calls).toHaveLength(2);
    });

    it('pauses only a running picture', () => {
      const fake = fakeEngine();
      const live = new LivePlayback(url);
      live.attach(fake.engine);
      live.start(1);
      live.pause();
      expect(live.getState().paused).toBe(false);
      expect(fake.calls).toEqual([]);
    });

    it('stops loading with a full buffer, plays the stored part, then live with a hint', () => {
      const { fake, live, clock } = playing();
      live.pause();
      clock.pass(FULL_CHECK_MS);
      expect(fake.calls).toEqual(['pause']);
      fake.fill();
      clock.pass(FULL_CHECK_MS);
      expect(live.getState()).toMatchObject({ paused: true, bufferFull: true });
      expect(fake.calls).toEqual(['pause', 'stopLoading']);
      // The picture stays paused; nothing plays on by itself.
      clock.pass(10 * FULL_CHECK_MS);
      expect(fake.calls).toEqual(['pause', 'stopLoading']);
      live.resume();
      // The stored part runs out: live follows, with the hint, which goes after a while.
      live.onStall();
      expect(fake.calls).toEqual(['pause', 'stopLoading', 'resume', 'goLive /hls/1']);
      expect(live.getState()).toMatchObject({ bufferFull: false, behindMs: 0, notice: 'toLive' });
      clock.pass(PAUSE_NOTICE_MS);
      expect(live.getState().notice).toBeNull();
    });

    it('a dropout while behind without a full buffer stays a dropout', () => {
      const { fake, live, clock } = playing();
      live.pause();
      clock.pass(5_000);
      live.resume();
      live.onStall();
      expect(fake.calls).toEqual(['pause', 'resume']);
      expect(live.getState()).toMatchObject({ playing: false, behindMs: 5_000 });
    });

    it('another channel and a new request start at live', () => {
      const { live, clock } = playing();
      live.pause();
      clock.pass(5_000);
      live.start(2);
      expect(live.getState()).toMatchObject({ channelId: 2, paused: false, behindMs: 0 });
      live.onPicture();
      live.pause();
      live.onFailure({ status: 503 });
      expect(live.getState()).toMatchObject({ paused: false, pausedAt: null, behindMs: 0 });
    });
  });
});
