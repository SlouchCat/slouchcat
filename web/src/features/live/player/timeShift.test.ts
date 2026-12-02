import type { components } from '@slouchcat/api-client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/client';
import { LiveController, type LiveApi, type LiveHeartbeat, type LiveSession } from './controller';
import type { LiveEngine, LiveEngineEvents, LiveTimeline } from './engine';
import { CONVERSION_PAUSE_MS, JUMP_SETTLE_MS } from './timeShift';

// The time shift of the live session against a fake server and a fake engine (concept 28 stage 4,
// 14 sections 4.6 to 4.8, contract 1.51.0): the position from the program date-time of the list,
// jumps inside the list on the original path and `seekLiveSession` with a conversion (W-1), the
// window that moves on, the end of the buffer and of a pause that was too long.

const SESSION = '01JC0000000000000000000000';
/** When this session tuned in, as the server's clock tells it. */
const TUNED = Date.parse('2026-11-28T20:03:00+01:00');
const MINUTE = 60_000;

const shifted = (over: Partial<LiveSession> = {}) =>
  ({
    id: SESSION,
    kind: 'live',
    tune: 1,
    playlistUrl: `/live/play/${SESSION}/1/index.m3u8?lt=x`,
    heartbeatSeconds: 10,
    state: 'live',
    startPosition: 2,
    decision: { path: 'original' },
    tracks: { audio: [], subtitles: [], qualities: ['auto'] },
    channel: { id: 1, name: 'Testkanal 1', state: 'ok', favorite: false, logo: { url: '' } },
    timeshift: { enabled: true, maxMinutes: 60, windowStart: TUNED },
    actions: { pause: true },
    ...over,
  }) satisfies components['schemas']['LiveSession'];

const problem = (status: number, code: string, retryAfterMs?: number) =>
  new ApiError(
    status,
    { type: 'about:blank', title: code, status, code },
    ...(retryAfterMs === undefined ? [] : [retryAfterMs]),
  );

/** A player whose clock runs with the fake timers: the picture moves on unless paused. */
class FakePlayer {
  readonly video = document.createElement('video');
  position: number;
  start = TUNED;
  private last = Date.now();
  private stopped = false;
  /** The list holds this much behind live; a converted session lists little. */
  listed = Infinity;
  readonly seeks: number[] = [];

  constructor(
    position: number,
    private readonly controller: () => LiveController,
  ) {
    this.position = position;
    Object.defineProperty(this.video, 'paused', { get: () => this.stopped });
    this.video.pause = () => {
      this.advance();
      this.stopped = true;
      this.controller().onPause();
    };
    this.video.play = () => {
      this.advance();
      const started = this.stopped;
      this.stopped = false;
      if (started) this.controller().onPlay();
      return Promise.resolve();
    };
  }

  private advance() {
    const now = Date.now();
    if (!this.stopped) this.position += now - this.last;
    this.last = now;
  }

  timeline = (): LiveTimeline => {
    this.advance();
    return { position: this.position, start: this.start, end: Date.now() };
  };

  seekTo = (date: number): boolean => {
    this.advance();
    if (Math.abs(date - this.position) > this.listed || date < this.start) return false;
    this.seeks.push(date);
    this.position = date;
    return true;
  };
}

async function flush() {
  for (let i = 0; i < 8; i++) await Promise.resolve();
}

async function setup(first: LiveSession = shifted()) {
  const box: { controller?: LiveController; events?: LiveEngineEvents } = {};
  const player = new FakePlayer(TUNED, () => box.controller!);
  const api = {
    create: vi.fn(() => Promise.resolve({ session: first })),
    tune: vi.fn((_id: string, channelId: number) =>
      Promise.resolve({
        session: shifted({ tune: 2, channel: { ...shifted().channel, id: channelId } }),
      }),
    ),
    heartbeat: vi.fn(() =>
      Promise.resolve<LiveHeartbeat>({
        state: 'live',
        expiresInSeconds: 60,
        windowStart: first.timeshift?.windowStart,
      }),
    ),
    seek: vi.fn<LiveApi['seek']>(() => Promise.resolve(first)),
    output: vi.fn(() => Promise.resolve(first)),
    end: vi.fn(),
  } satisfies LiveApi;
  const engine = {
    reportsLoads: false,
    load: vi.fn<LiveEngine['load']>(),
    swap: vi.fn(),
    timeline: player.timeline,
    seekTo: player.seekTo,
    toLive: vi.fn(),
    setTimeShift: vi.fn(),
    stop: vi.fn(),
    retry: vi.fn(),
    destroy: vi.fn(),
  } satisfies LiveEngine;
  const controller = new LiveController(1, {
    api,
    capabilities: () => ({ video: ['h264'], audio: ['aac'], hls: 'mse' }),
    engine: (_video, events) => {
      box.events = events;
      return Promise.resolve(engine);
    },
    url: (path) => path,
    now: () => Date.now(),
  });
  box.controller = controller;
  controller.attach(player.video);
  controller.start();
  await flush();
  controller.onPlaying();
  controller.shift.position();
  return { api, engine, controller, shift: controller.shift, player, events: () => box.events! };
}

const beat = (over: Partial<LiveHeartbeat>): LiveHeartbeat => ({
  state: 'live',
  expiresInSeconds: 60,
  ...over,
});

const converted = (over: Partial<LiveSession> = {}) =>
  shifted({ decision: { path: 'video_transcode' }, ...over });

describe('LiveTimeShift', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(TUNED);
  });
  afterEach(() => vi.useRealTimers());

  it('offers nothing without a buffer, without the action or on an older server', async () => {
    for (const session of [
      shifted({ timeshift: { enabled: false, reason: 'no_right' }, actions: { pause: false } }),
      shifted({ actions: undefined }),
      shifted({ timeshift: undefined, actions: undefined }),
    ]) {
      const { shift, engine, controller, player } = await setup(session);
      expect(shift.enabled).toBe(false);
      expect(shift.position()).toBeNull();
      expect(shift.seekBy(-10)).toBeNull();
      shift.toggle();
      expect(player.video.paused).toBe(false);
      expect(engine.load).toHaveBeenLastCalledWith(
        expect.any(String),
        2,
        expect.objectContaining({ timeShift: false }),
      );
      controller.destroy();
    }
  });

  it('pauses, measures the distance and goes on from there', async () => {
    const { shift, controller, player, api, engine } = await setup();
    expect(engine.load).toHaveBeenCalledExactlyOnceWith(expect.any(String), 2, {
      timeShift: true,
      paused: false,
      at: undefined,
    });
    await vi.advanceTimersByTimeAsync(5 * MINUTE);
    expect(shift.position()).toEqual({
      start: TUNED,
      live: TUNED + 5 * MINUTE,
      position: TUNED + 5 * MINUTE,
      behind: 0,
      moved: false,
    });
    shift.toggle();
    expect(controller.getSnapshot().paused).toBe(true);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(shift.position()).toMatchObject({ position: TUNED + 5 * MINUTE, behind: 30_000 });
    // The heartbeat says the pause and where it stands.
    expect(api.heartbeat).toHaveBeenLastCalledWith(SESSION, false, false, TUNED + 5 * MINUTE);
    shift.toggle();
    expect(controller.getSnapshot().paused).toBe(false);
    expect(player.video.paused).toBe(false);
    await vi.advanceTimersByTimeAsync(MINUTE);
    expect(shift.position()).toMatchObject({
      position: TUNED + 6 * MINUTE,
      live: TUNED + 6 * MINUTE + 30_000,
      behind: 30_000,
    });
    expect(api.seek).not.toHaveBeenCalled();
  });

  it('takes a second press before the element tells its pause', async () => {
    const { shift, controller, player } = await setup();
    await vi.advanceTimersByTimeAsync(MINUTE);
    // A real element fires `pause` in a later task.
    const pause = player.video.pause.bind(player.video);
    const onPause = vi.spyOn(controller, 'onPause').mockImplementation(() => undefined);
    player.video.pause = pause;
    shift.toggle();
    expect(controller.getSnapshot().paused).toBe(true);
    shift.toggle();
    expect(controller.getSnapshot().paused).toBe(false);
    expect(player.video.paused).toBe(false);
    onPause.mockRestore();
  });

  it('follows a media key as it follows its own button', async () => {
    const { controller, player } = await setup();
    await vi.advanceTimersByTimeAsync(MINUTE);
    player.video.pause();
    expect(controller.getSnapshot().paused).toBe(true);
    await player.video.play();
    expect(controller.getSnapshot().paused).toBe(false);
  });

  it('seeks in the list, never before the own tuning, and back to live', async () => {
    const { shift, player, engine } = await setup();
    await vi.advanceTimersByTimeAsync(MINUTE);
    expect(shift.seekBy(-10)).toBe('inside');
    expect(shift.position()).toMatchObject({ behind: 10_000 });
    expect(shift.seekBy(-60)).toBe('start');
    expect(player.position).toBeGreaterThanOrEqual(TUNED);
    expect(player.position).toBeLessThan(TUNED + 1_000);
    expect(shift.seekBy(10)).toBe('inside');
    expect(shift.seekBy(60)).toBe('live');
    expect(engine.toLive).toHaveBeenCalledOnce();
    // Live is where the player lands, whatever its distance to the edge of the list.
    player.position = TUNED + MINUTE - 4_000;
    expect(shift.position()).toMatchObject({ behind: 0 });
    // At live there is nothing to do.
    shift.toLive();
    expect(engine.toLive).toHaveBeenCalledOnce();
  });

  it('plays on from the pill paused at the edge, «Pausiert · −0:00» (Z-4a)', async () => {
    const { shift, controller, player, engine } = await setup();
    await vi.advanceTimersByTimeAsync(MINUTE);
    shift.toggle();
    expect(controller.getSnapshot().paused).toBe(true);
    expect(shift.position()).toMatchObject({ behind: 0 });
    shift.toLive();
    expect(controller.getSnapshot().paused).toBe(false);
    expect(player.video.paused).toBe(false);
    // At the edge already: no jump to it.
    expect(engine.toLive).not.toHaveBeenCalled();
    expect(shift.position()).toMatchObject({ behind: 0 });
    // Paused a moment longer, the pill jumps to the edge and plays.
    shift.toggle();
    await vi.advanceTimersByTimeAsync(3_000);
    expect(shift.position()).toMatchObject({ behind: 3_000 });
    shift.toLive();
    expect(controller.getSnapshot().paused).toBe(false);
    expect(player.video.paused).toBe(false);
    expect(engine.toLive).toHaveBeenCalledOnce();
  });

  it('counts a stall as a distance to live and a jitter not at all', async () => {
    const { shift, player } = await setup();
    await vi.advanceTimersByTimeAsync(MINUTE);
    player.position -= 5_000;
    expect(shift.position()).toMatchObject({ behind: 5_000 });
    player.position += 400;
    expect(shift.position()).toMatchObject({ behind: 5_000 });
  });

  it('goes on at the start of the window when a pause outlasts it, and says so', async () => {
    const { shift, player, controller, api } = await setup();
    await vi.advanceTimersByTimeAsync(MINUTE);
    shift.toggle();
    api.heartbeat.mockResolvedValue(beat({ state: 'paused', windowStart: TUNED + 10 * MINUTE }));
    player.start = TUNED + 10 * MINUTE;
    await vi.advanceTimersByTimeAsync(70 * MINUTE);
    expect(shift.position()).toMatchObject({
      start: TUNED + 10 * MINUTE,
      position: TUNED + 10 * MINUTE,
      behind: 61 * MINUTE,
      moved: true,
    });
    expect(controller.getSnapshot().toast).toBeUndefined();
    shift.toggle();
    expect(controller.getSnapshot()).toMatchObject({
      paused: false,
      toast: { kind: 'oldestGone', at: TUNED + 10 * MINUTE },
    });
    expect(player.seeks.at(-1)).toBe(TUNED + 10 * MINUTE + 100);
    expect(player.video.paused).toBe(false);
  });

  it('says it when the window leaves the playing position, after a pause on resuming', async () => {
    const { shift, player, controller, events } = await setup();
    await vi.advanceTimersByTimeAsync(5 * MINUTE);
    shift.seekBy(-60);
    player.start = TUNED + 5 * MINUTE;
    player.position = player.start;
    events().onWindowLeft?.();
    expect(controller.getSnapshot().toast).toMatchObject({
      id: 1,
      kind: 'oldestGone',
      at: TUNED + 5 * MINUTE,
    });
    shift.toggle();
    events().onWindowLeft?.();
    expect(controller.getSnapshot().toast?.id).toBe(1);
    shift.toggle();
    expect(controller.getSnapshot().toast).toMatchObject({ id: 2, kind: 'oldestGone' });
  });

  it('tells a shortened buffer once per new start, and ignores notices it does not know', async () => {
    const { controller, api, shift } = await setup();
    await vi.advanceTimersByTimeAsync(20 * MINUTE);
    const start = TUNED + 10 * MINUTE;
    api.heartbeat.mockResolvedValue(
      beat({ windowStart: start, notices: ['timeshift_shortened', 'some_future_notice' as never] }),
    );
    await vi.advanceTimersByTimeAsync(30_000);
    expect(controller.getSnapshot().toast).toEqual({ id: 1, kind: 'shortened', at: start });
    expect(shift.position()).toMatchObject({ start, moved: true });
  });

  it('plays on live when the buffer ends, and shifts again with a new one', async () => {
    const { controller, api, shift, engine, player } = await setup();
    await vi.advanceTimersByTimeAsync(5 * MINUTE);
    shift.toggle();
    api.heartbeat.mockResolvedValue(beat({ notices: ['timeshift_unavailable'] }));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(shift.enabled).toBe(false);
    expect(controller.getSnapshot()).toMatchObject({
      paused: false,
      toast: { kind: 'unavailable' },
      session: { timeshift: { enabled: false, reason: 'disabled' } },
    });
    // It was not at live, so the list is loaded again, at its live edge.
    expect(engine.load).toHaveBeenCalledTimes(2);
    expect(engine.load).toHaveBeenLastCalledWith(
      expect.any(String),
      undefined,
      expect.objectContaining({ timeShift: false, paused: false }),
    );
    // The same notice again says nothing new.
    await vi.advanceTimersByTimeAsync(20_000);
    expect(controller.getSnapshot().toast?.id).toBe(1);

    // It landed at the edge; a new buffer begins there.
    const again = Date.now();
    player.position = again;
    api.heartbeat.mockResolvedValue(beat({ windowStart: again }));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(shift.enabled).toBe(true);
    expect(engine.setTimeShift).toHaveBeenLastCalledWith(true);
    expect(shift.position()).toMatchObject({ start: again, behind: 0, moved: false });
  });

  it('a window that is missing after it was named is the end of the buffer as well', async () => {
    const { api, shift, engine } = await setup();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(shift.enabled).toBe(true);
    api.heartbeat.mockResolvedValue(beat({}));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(shift.enabled).toBe(false);
    // It played live: nothing is loaded again.
    expect(engine.load).toHaveBeenCalledOnce();
    expect(engine.setTimeShift).toHaveBeenLastCalledWith(false);
  });

  it('a gone session waits for the viewer while paused and then tunes in anew', async () => {
    const { api, shift, controller } = await setup();
    await vi.advanceTimersByTimeAsync(MINUTE);
    shift.toggle();
    api.heartbeat.mockRejectedValueOnce(problem(410, 'live_session_gone'));
    await vi.advanceTimersByTimeAsync(30_000);
    expect(api.create).toHaveBeenCalledOnce();
    expect(controller.getSnapshot()).toMatchObject({ paused: true, phase: 'live' });
    shift.toggle();
    await flush();
    expect(api.create).toHaveBeenCalledTimes(2);
    expect(controller.getSnapshot()).toMatchObject({
      paused: false,
      toast: { kind: 'pausedTooLong' },
    });
  });

  it('keeps the picture of a shifted position while the source is gone', async () => {
    const { api, shift, controller } = await setup();
    await vi.advanceTimersByTimeAsync(MINUTE);
    api.heartbeat.mockResolvedValue(
      beat({ state: 'reconnecting', retryInSeconds: 20, windowStart: TUNED }),
    );
    shift.seekBy(-30);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(controller.getSnapshot().phase).toBe('live');
  });

  it.each(['shifted', 'paused', 'some_future_state'] as const)(
    'plays on in the state %s',
    async (state) => {
      const { api, controller, engine } = await setup();
      api.heartbeat.mockResolvedValue(
        beat({ state: state as LiveHeartbeat['state'], windowStart: TUNED }),
      );
      await vi.advanceTimersByTimeAsync(20_000);
      expect(controller.getSnapshot().phase).toBe('live');
      expect(engine.load).toHaveBeenCalledOnce();
    },
  );

  it('a switch starts at live again', async () => {
    const { controller, shift, engine } = await setup();
    await vi.advanceTimersByTimeAsync(MINUTE);
    shift.toggle();
    controller.watch(2);
    expect(controller.getSnapshot()).toMatchObject({ phase: 'switching', paused: false });
    expect(shift.position()).toBeNull();
    await vi.advanceTimersByTimeAsync(400);
    expect(engine.load).toHaveBeenLastCalledWith(
      expect.any(String),
      2,
      expect.objectContaining({ timeShift: true, paused: false }),
    );
  });

  describe('with a conversion (W-1)', () => {
    async function farBack() {
      const context = await setup(converted());
      context.player.listed = 4_000;
      await vi.advanceTimersByTimeAsync(10 * MINUTE);
      return context;
    }

    it('asks the server once for a run of jumps and loads the list again', async () => {
      const { shift, api, engine, controller, player } = await farBack();
      const live = TUNED + 10 * MINUTE;
      for (let i = 0; i < 6; i++) shift.seekBy(-10);
      expect(controller.getSnapshot().seeking).toBe(live - MINUTE);
      // The bar already stands where it will go on.
      expect(shift.position()).toMatchObject({ position: live - MINUTE, behind: MINUTE });
      expect(api.seek).not.toHaveBeenCalled();
      api.seek.mockResolvedValueOnce(converted({ startPosition: 1.5 }));
      await vi.advanceTimersByTimeAsync(JUMP_SETTLE_MS);
      expect(api.seek).toHaveBeenCalledExactlyOnceWith(SESSION, live - MINUTE);
      expect(engine.load).toHaveBeenCalledTimes(2);
      expect(engine.load).toHaveBeenLastCalledWith(
        expect.any(String),
        1.5,
        expect.objectContaining({ timeShift: true, paused: false }),
      );
      player.position = live - MINUTE;
      controller.onPlaying();
      expect(controller.getSnapshot()).toMatchObject({ phase: 'live', seeking: undefined });
    });

    it('shows the new picture and stays paused', async () => {
      const { shift, engine, controller } = await farBack();
      shift.toggle();
      shift.seekBy(-60);
      await vi.advanceTimersByTimeAsync(JUMP_SETTLE_MS);
      expect(engine.load).toHaveBeenLastCalledWith(
        expect.any(String),
        2,
        expect.objectContaining({ paused: true }),
      );
      expect(controller.getSnapshot().phase).toBe('starting');
      controller.onFrame();
      expect(controller.getSnapshot()).toMatchObject({
        phase: 'live',
        paused: true,
        seeking: undefined,
      });
    });

    it('waits when the server says it is too fast, and then goes where it was asked last', async () => {
      const { shift, api } = await farBack();
      api.seek.mockRejectedValueOnce(problem(429, 'live_too_fast', 4_000));
      shift.seekBy(-60);
      await vi.advanceTimersByTimeAsync(JUMP_SETTLE_MS);
      expect(api.seek).toHaveBeenCalledOnce();
      await vi.advanceTimersByTimeAsync(3_999);
      expect(api.seek).toHaveBeenCalledOnce();
      await vi.advanceTimersByTimeAsync(1);
      expect(api.seek).toHaveBeenCalledTimes(2);
    });

    it('a newer jump replaces the one on its way', async () => {
      const { shift, api, engine } = await farBack();
      let answer: (session: LiveSession) => void = () => undefined;
      api.seek.mockImplementationOnce(
        () => new Promise<LiveSession>((resolve) => (answer = resolve)),
      );
      shift.seekBy(-60);
      await vi.advanceTimersByTimeAsync(JUMP_SETTLE_MS);
      shift.seekBy(-60);
      expect(api.seek).toHaveBeenCalledOnce();
      answer(converted());
      await flush();
      expect(api.seek).toHaveBeenCalledTimes(2);
      const [first, second] = api.seek.mock.calls.map(([, date]) => date);
      expect(first! - second!).toBeGreaterThan(59_000);
      expect(engine.load).toHaveBeenCalledTimes(2);
    });

    it('goes back to live and on after a long pause with a jump of the server', async () => {
      const { shift, api, controller, player } = await farBack();
      shift.toggle();
      const at = player.timeline().position;
      await vi.advanceTimersByTimeAsync(CONVERSION_PAUSE_MS);
      shift.toggle();
      await vi.advanceTimersByTimeAsync(0);
      expect(api.seek).toHaveBeenLastCalledWith(SESSION, at);
      expect(controller.getSnapshot().paused).toBe(false);
      player.position = at;
      controller.onPlaying();

      const live = shift.position()!.live;
      shift.toLive();
      await vi.advanceTimersByTimeAsync(0);
      expect(api.seek).toHaveBeenLastCalledWith(SESSION, live);
      // The server ends the jump at its live edge, wherever that is.
      player.position = live - 5_000;
      controller.onPlaying();
      expect(shift.position()).toMatchObject({ behind: 0 });
    });

    it('asks the heartbeat when the jump is answered «not found»', async () => {
      const { shift, api } = await farBack();
      api.seek.mockRejectedValueOnce(problem(404, 'not_found'));
      api.heartbeat.mockResolvedValue(beat({}));
      const before = api.heartbeat.mock.calls.length;
      shift.seekBy(-60);
      await vi.advanceTimersByTimeAsync(JUMP_SETTLE_MS);
      expect(shift.enabled).toBe(false);
      expect(api.heartbeat).toHaveBeenCalledTimes(before + 1);
    });
  });
});
