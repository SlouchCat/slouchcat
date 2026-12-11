import { finalError, pendingError, type LiveFailure, type LiveTvError } from './failure';
import type { LiveEngine } from './engine';
import type { LiveChannelRef } from './queries';

// One channel in full screen in the browser (concept 31, 11.1 and 5.7, device side), the same
// rules as the android LiveTvController: one player, one request. After a disturbance the page
// asks again at once, then after 0.5, 1 and 2 s and then every 5 s; after GIVE_UP_MS without a
// picture it shows the message with «Nochmals» and asks no more. A refusal another attempt cannot
// change ends at once (failure.ts). «Sender wird geladen» shows after LOADING_HINT_MS without a
// picture.

/** The waits before the attempts after a disturbance (5.7); the last one repeats. */
export const WAITS_MS = [0, 500, 1_000, 2_000, 5_000] as const;
/** After this long without a picture the message with «Nochmals» (5.7). */
export const GIVE_UP_MS = 60_000;
/** A picture that held this long ends the sequence: the next disturbance starts it anew. */
export const STEADY_MS = 10_000;
/** «Sender wird geladen» after this long without a picture (11.5). */
export const LOADING_HINT_MS = 1_000;
/** How often a pause asks the engine whether its buffer is full (12.2). */
export const FULL_CHECK_MS = 1_000;
/** A hint of the pause («Weiter geht es live») stays this long, as the overlay (11.5). */
export const PAUSE_NOTICE_MS = 4_000;

export interface LivePlaybackState {
  /** The channel that plays or is being opened; null: nothing. */
  channelId: number | null;
  /** The picture runs. */
  playing: boolean;
  /** «Sender wird geladen»: no picture for LOADING_HINT_MS. */
  loading: boolean;
  error: LiveTvError | null;
  /** 409 `live_slots_busy`: the channels that run without a new slot, to watch along (11.5). */
  running: readonly LiveChannelRef[];
  /** The viewer paused (12.1); the engine keeps loading until its buffer is full. */
  paused: boolean;
  /** The lag behind live before the current pause; with `pausedAt` the whole lag (lagOf). */
  behindMs: number;
  /** When the current pause began; null while not paused. */
  pausedAt: number | null;
  /** «Pause-Speicher voll»: loading stopped, the stored part plays, then live (12.2). */
  bufferFull: boolean;
  /** The hint after the jump to live at the end of the stored part. */
  notice: 'toLive' | null;
}

/** Live, not paused: what every new request and every ended one starts from. */
const atLive = {
  paused: false,
  behindMs: 0,
  pausedAt: null,
  bufferFull: false,
} as const satisfies Partial<LivePlaybackState>;

const idle: LivePlaybackState = {
  channelId: null,
  playing: false,
  loading: false,
  error: null,
  running: [],
  ...atLive,
  notice: null,
};

/** The lag behind live at `now` (shown as «−4:12», 11.5); 0 at live. */
export function lagOf(state: LivePlaybackState, now: number): number {
  return state.behindMs + (state.pausedAt === null ? 0 : Math.max(0, now - state.pausedAt));
}

/** Whether the picture stands behind live: paused, or resumed after a pause. */
export const isBehind = (state: LivePlaybackState) => state.paused || state.behindMs > 0;

type Timer = ReturnType<typeof setTimeout>;

export class LivePlayback {
  private state: LivePlaybackState = idle;
  private readonly listeners = new Set<() => void>();
  private engine: LiveEngine | null = null;
  /** The request is open in the engine. */
  private open = false;
  /** The browser plays no HLS (LiveUnsupported). */
  private noEngine = false;
  /** A request is wanted (it waits for the engine or for the next attempt). */
  private wanted = false;
  private retries = 0;
  private disturbedSince: number | null = null;
  private pending: LiveTvError = 'disturbed';
  private retryTimer: Timer | undefined;
  private giveUpTimer: Timer | undefined;
  private steadyTimer: Timer | undefined;
  private hintTimer: Timer | undefined;
  private fullTimer: ReturnType<typeof setInterval> | undefined;
  private noticeTimer: Timer | undefined;
  /** Loading stopped with a full buffer: when the stored part runs out, live follows. */
  private loadingStopped = false;

  constructor(
    private readonly urlOf: (channelId: number) => string,
    private readonly now: () => number = () => Date.now(),
  ) {}

  readonly subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  readonly getState = (): LivePlaybackState => this.state;

  /** The engine is ready: a channel chosen before starts now; null: the engine is gone. */
  attach(engine: LiveEngine | null): void {
    this.engine = engine;
    if (!engine) {
      this.open = false;
      return;
    }
    if (this.wanted && !this.open) this.request();
  }

  /** The browser plays no HLS at all: every channel reads «hier nicht abspielbar». */
  unsupported(): void {
    this.noEngine = true;
    if (this.state.channelId !== null) this.notPlayable(this.state.channelId);
  }

  /** Plays `channelId`: ends the request before and opens its own at once (6.4). */
  start(channelId: number): void {
    if (this.noEngine) {
      this.notPlayable(channelId);
      return;
    }
    this.reset();
    this.set({ ...idle, channelId });
    this.request();
  }

  /** Shows `channelId` without a request: the picture and the sound before end at once (6.4). */
  hold(channelId: number): void {
    this.reset();
    this.set({ ...idle, channelId });
    this.armHint();
  }

  /** The server marks the channel `unplayable`, or the browser plays no HLS: no request. */
  notPlayable(channelId: number): void {
    this.reset();
    this.set({ ...idle, channelId, error: 'notPlayable' });
  }

  /** «Nochmals» after a message: a new sequence of attempts. */
  retry(): void {
    const { channelId, error } = this.state;
    if (channelId === null || error === null || error === 'signedOut') return;
    this.start(channelId);
  }

  /**
   * Pauses the picture (12.1): the server knows nothing of it, the engine keeps loading into its
   * buffer, and once that is full it stops loading, so the slot goes free (12.2).
   */
  pause(): void {
    if (!this.engine || !this.open || !this.state.playing || this.state.paused) return;
    this.engine.pause();
    this.set({ ...this.state, paused: true, pausedAt: this.now(), notice: null });
    this.fullTimer = setInterval(() => {
      if (!this.engine?.bufferFull()) return;
      this.stopFullCheck();
      this.engine.stopLoading();
      this.loadingStopped = true;
      this.set({ ...this.state, bufferFull: true });
    }, FULL_CHECK_MS);
  }

  /** Plays on where the picture stopped, behind live by the pause; no catching up. */
  resume(): void {
    const { paused, pausedAt } = this.state;
    if (!paused || !this.engine) return;
    this.stopFullCheck();
    const behindMs = this.state.behindMs + (pausedAt === null ? 0 : this.now() - pausedAt);
    this.set({ ...this.state, paused: false, pausedAt: null, behindMs });
    this.engine.resume();
  }

  /** Space and the pause button: pause, or resume. */
  togglePause(): void {
    if (this.state.paused) this.resume();
    else this.pause();
  }

  /** `l` and «Zu Live»: to the live edge in the live setting; with `notice` the hint says so. */
  toLive(notice: LivePlaybackState['notice'] = null): void {
    const { channelId } = this.state;
    if (channelId === null || !this.engine || !this.open || !isBehind(this.state)) return;
    this.stopFullCheck();
    this.loadingStopped = false;
    this.set({ ...this.state, ...atLive, notice });
    this.engine.goLive(this.urlOf(channelId));
    clearTimeout(this.noticeTimer);
    this.noticeTimer = notice
      ? setTimeout(() => {
          this.noticeTimer = undefined;
          this.set({ ...this.state, notice: null });
        }, PAUSE_NOTICE_MS)
      : undefined;
  }

  /** Leaving the full screen ends the request. */
  stop(): void {
    this.reset();
    this.set(idle);
  }

  // ---------- events of the engine ----------

  readonly onPicture = (): void => {
    if (!this.open) return;
    clearTimeout(this.giveUpTimer);
    this.giveUpTimer = undefined;
    clearTimeout(this.hintTimer);
    this.hintTimer = undefined;
    if (this.disturbedSince !== null && this.steadyTimer === undefined) {
      this.steadyTimer = setTimeout(() => {
        this.steadyTimer = undefined;
        this.disturbedSince = null;
        this.retries = 0;
      }, STEADY_MS);
    }
    this.set({ ...this.state, playing: true, loading: false, error: null, running: [] });
  };

  /**
   * A dropout: the last picture stands, after a second the hint, the request stays open. After a
   * full buffer it is the end of the stored part: live follows with a hint (12.2).
   */
  readonly onStall = (): void => {
    if (!this.open) return;
    if (this.loadingStopped && !this.state.paused) {
      this.toLive('toLive');
      return;
    }
    this.set({ ...this.state, playing: false });
    this.disturbed();
    this.armHint();
  };

  readonly onFailure = (failure: LiveFailure): void => {
    if (!this.open) return;
    if (failure.code === 'live_slots_busy') {
      this.set({ ...this.state, running: failure.channels ?? [] });
    }
    const final = finalError(failure);
    if (final) this.fail(final);
    else this.recover(pendingError(failure));
  };

  // ---------- the sequence ----------

  private request(): void {
    const { channelId } = this.state;
    if (channelId === null) return;
    this.wanted = true;
    this.armHint();
    // Without an engine yet, attach() opens the request.
    if (!this.engine) return;
    this.open = true;
    this.engine.load(this.urlOf(channelId));
  }

  /** From the first moment without a picture the message comes after GIVE_UP_MS. */
  private disturbed(): void {
    clearTimeout(this.steadyTimer);
    this.steadyTimer = undefined;
    if (this.disturbedSince === null) {
      this.disturbedSince = this.now();
      this.retries = 0;
      this.pending = 'disturbed';
    }
    if (this.giveUpTimer !== undefined) return;
    const wait = Math.max(0, this.disturbedSince + GIVE_UP_MS - this.now());
    this.giveUpTimer = setTimeout(() => {
      this.giveUpTimer = undefined;
      this.fail(this.pending);
    }, wait);
  }

  private recover(error: LiveTvError): void {
    this.endRequest();
    this.disturbed();
    this.pending = error;
    const now = this.now();
    const since = this.disturbedSince ?? now;
    const wait = WAITS_MS[Math.min(this.retries, WAITS_MS.length - 1)] ?? 0;
    // A new request starts at live: what a pause stored is gone with the old one.
    this.set({ ...this.state, ...atLive, playing: false });
    this.armHint();
    // No attempt at or after the mark: the message comes there.
    if (now + wait - since >= GIVE_UP_MS) return;
    this.retries += 1;
    this.retryTimer = setTimeout(() => {
      this.retryTimer = undefined;
      this.request();
    }, wait);
  }

  private fail(error: LiveTvError): void {
    this.endRequest();
    this.wanted = false;
    for (const timer of [this.giveUpTimer, this.steadyTimer, this.hintTimer]) clearTimeout(timer);
    this.giveUpTimer = this.steadyTimer = this.hintTimer = undefined;
    this.set({ ...this.state, ...atLive, playing: false, loading: false, error });
  }

  private armHint(): void {
    if (this.state.loading || this.hintTimer !== undefined) return;
    this.hintTimer = setTimeout(() => {
      this.hintTimer = undefined;
      if (!this.state.playing && this.state.error === null) {
        this.set({ ...this.state, loading: true });
      }
    }, LOADING_HINT_MS);
  }

  private stopFullCheck(): void {
    clearInterval(this.fullTimer);
    this.fullTimer = undefined;
  }

  private endRequest(): void {
    clearTimeout(this.retryTimer);
    this.retryTimer = undefined;
    this.stopFullCheck();
    this.loadingStopped = false;
    if (this.open) this.engine?.stop();
    this.open = false;
  }

  private reset(): void {
    this.endRequest();
    this.wanted = false;
    for (const timer of [this.giveUpTimer, this.steadyTimer, this.hintTimer, this.noticeTimer]) {
      clearTimeout(timer);
    }
    this.giveUpTimer = this.steadyTimer = this.hintTimer = this.noticeTimer = undefined;
    this.disturbedSince = null;
    this.retries = 0;
  }

  private set(next: LivePlaybackState): void {
    this.state = next;
    for (const listener of this.listeners) listener();
  }
}
