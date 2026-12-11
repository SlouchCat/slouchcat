import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { LiveEngine } from './engine';
import { GIVE_UP_MS, LivePlayback, LOADING_HINT_MS } from './playback';

function fakeEngine() {
  const loads: string[] = [];
  let stops = 0;
  const engine: LiveEngine = {
    load: (url) => loads.push(url),
    stop: () => {
      stops += 1;
    },
    destroy: () => {},
  };
  return { engine, loads, stops: () => stops };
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
});
