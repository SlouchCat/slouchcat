import { isApiError } from '@/api/client';
import { finalError, pendingError, type LiveFailure, type LiveTvError } from './failure';
import type { LiveEngine } from './engine';
import type { LiveChannelRef, LivePause, LivePauseControl, LivePauseRefusal } from './queries';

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
/** In a pause the player repeats `paused` this often: the server ends it after 90 s without. */
export const PAUSE_BEAT_MS = 30_000;
/** A hint of the pause («Weiter geht es live») stays this long, as the overlay (11.5). */
export const PAUSE_NOTICE_MS = 4_000;

const REFUSALS: readonly LivePauseRefusal[] = ['off', 'full', 'unusable', 'limit'];

/**
 * A hint of the pause: the stored part played out (`toLive`), the server lost the pause
 * (`expired`), it refused one by its reason (`refused.…`, the state of the pause store or the
 * account), or the pause failed without such a reason (`failed`: the net, a 404, a 5xx).
 */
export type LivePauseNotice = 'toLive' | 'expired' | 'failed' | `refused.${LivePauseRefusal}`;

/** Why a pause did not start: the server's reason, else `failed` (no word on the store). */
const refusalOf = (error: unknown): LivePauseNotice => {
  const reason = isApiError(error, 409) ? error.problem?.reason : undefined;
  return reason && REFUSALS.includes(reason) ? `refused.${reason}` : 'failed';
};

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
  /** The viewer paused (package 11): the server stores the stream, the browser loads nothing. */
  paused: boolean;
  /**
   * The lag behind live as the server last said it; in a pause with `pausedAt` it grows (lagOf).
   */
  behindMs: number;
  /** When the server last said the lag of the pause; null while not paused. */
  pausedAt: number | null;
  /**
   * The pause store stopped writing (`full`: «Pause-Speicher voll»; `source`: the source changed);
   * the stored part plays, then live (12.2).
   */
  end: LivePause['end'] | null;
  /** A hint of the pause, for PAUSE_NOTICE_MS. */
  notice: LivePauseNotice | null;
}

/** Live, not paused: what every new request and every ended one starts from. */
const atLive = {
  paused: false,
  behindMs: 0,
  pausedAt: null,
  end: null,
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
  private beatTimer: ReturnType<typeof setInterval> | undefined;
  private noticeTimer: Timer | undefined;
  /** Counts the requests: an answer of setLivePause for an earlier one is late and goes. */
  private generation = 0;
  /** The server no longer knows the pause (a sign of life failed): resuming goes live. */
  private pauseLost = false;

  constructor(
    private readonly urlOf: (channelId: number) => string,
    private readonly control: LivePauseControl = () => Promise.reject(new Error('no control')),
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
   * Pauses the picture (package 11): the picture stops, the engine loads nothing, and the server
   * stores the stream from the last segment it delivered (`setLivePause paused`), repeated every
   * PAUSE_BEAT_MS as the sign of life. A refusal plays on live with the reason as a hint.
   */
  pause(): void {
    const { channelId } = this.state;
    if (channelId === null || !this.engine || !this.open || !this.state.playing) return;
    if (this.state.paused) return;
    this.engine.pause();
    this.set({ ...this.state, paused: true, pausedAt: this.now(), notice: null });
    const generation = this.generation;
    this.control(channelId, 'paused').then(
      (pause) => {
        if (generation !== this.generation || !this.state.paused) return;
        this.pauseLost = false;
        this.apply(pause);
        this.startBeat(channelId);
      },
      (error: unknown) => {
        if (generation !== this.generation || !this.state.paused) return;
        // Behind live already (a pause before), the pause the server held is gone: live.
        if (this.state.behindMs > 0) {
          this.toLive('expired');
          return;
        }
        this.engine?.live();
        this.set({ ...this.state, ...atLive });
        this.showNotice(refusalOf(error));
      },
    );
  }

  /**
   * Plays on where the picture stopped, behind live by the pause (`setLivePause playing`): the
   * playlist comes from the pause store. A pause the server no longer holds goes live with a hint.
   */
  resume(): void {
    const { channelId, paused } = this.state;
    if (channelId === null || !paused || !this.engine) return;
    this.stopBeat();
    if (this.pauseLost) {
      this.toLive('expired');
      return;
    }
    const generation = this.generation;
    const behindMs = lagOf(this.state, this.now());
    this.set({ ...this.state, paused: false, pausedAt: null, behindMs });
    const playOn = () => {
      if (generation === this.generation) this.engine?.resume();
    };
    this.control(channelId, 'playing').then(
      (pause) => {
        if (generation !== this.generation) return;
        if (pause.state === 'live') {
          this.toLive('expired');
          return;
        }
        this.apply(pause);
        playOn();
      },
      (error: unknown) => {
        if (generation !== this.generation) return;
        if (isApiError(error, 404)) this.toLive('expired');
        else playOn();
      },
    );
  }

  /** Space and the pause button: pause, or resume. */
  togglePause(): void {
    if (this.state.paused) this.resume();
    else this.pause();
  }

  /**
   * `l` and «Zu Live»: ends the pause (`setLivePause live`), then a new request at the live edge;
   * with `notice` the hint says why. Between two attempts of the sequence (5.7) the waiting
   * attempt goes at once and at the live edge, once the server ended the pause (else the new
   * request of the player would go on from the pause store).
   */
  toLive(notice: LivePauseNotice | null = null): void {
    const { channelId } = this.state;
    if (channelId === null || !this.engine || !isBehind(this.state)) return;
    const between = !this.open && this.wanted && this.retryTimer !== undefined;
    if (!this.open && !between) return;
    if (between) {
      clearTimeout(this.retryTimer);
      this.retryTimer = undefined;
    }
    this.stopBeat();
    this.pauseLost = false;
    this.set({ ...this.state, ...atLive });
    if (notice) this.showNotice(notice);
    else this.clearNotice();
    const generation = this.generation;
    // The playlist is live once the server ended the pause; without an answer it ends by itself.
    const goLive = () => {
      if (generation !== this.generation) return;
      if (this.open) this.engine?.goLive(this.urlOf(channelId));
      else if (between && this.wanted && this.retryTimer === undefined) this.request();
    };
    this.control(channelId, 'live').then(goLive, goLive);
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

  /** A dropout: the last picture stands, after a second the hint, the request stays open. */
  readonly onStall = (): void => {
    if (!this.open) return;
    this.set({ ...this.state, playing: false });
    this.disturbed();
    this.armHint();
  };

  readonly onFailure = (failure: LiveFailure): void => {
    if (!this.open) return;
    // The running channels belong to the answer «Empfangsplätze belegt»: another answer of a later
    // attempt (the net, a 5xx) takes them away, so the page no longer reads «belegt».
    const running = failure.code === 'live_slots_busy' ? (failure.channels ?? []) : [];
    if (running.length > 0 || this.state.running.length > 0) this.set({ ...this.state, running });
    const final = finalError(failure);
    if (final) this.fail(final);
    else this.recover(pendingError(failure));
  };

  /**
   * The playlist of the pause store ended: the store stopped writing. Its answer says why
   * («Pause-Speicher voll», the source); the stored part plays on.
   */
  readonly onEndList = (): void => {
    const { channelId } = this.state;
    if (!this.open || channelId === null || !isBehind(this.state) || this.state.end) return;
    const generation = this.generation;
    this.control(channelId, 'playing').then(
      (pause) => {
        if (generation === this.generation && pause.state !== 'live' && isBehind(this.state)) {
          this.apply(pause);
        }
      },
      () => {},
    );
  };

  /** The stored part played to its end: the pause is over, live follows with the hint. */
  readonly onEnded = (): void => {
    if (!this.open) return;
    this.toLive('toLive');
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
    // Behind live the server still holds the pause (90 s): the new request goes on from its
    // store. Whether it still holds it, its answer says; without, the picture is live.
    const behind = isBehind(this.state);
    this.engine.load(this.urlOf(channelId), behind);
    if (!behind) return;
    const generation = this.generation;
    const lost = () => {
      if (generation !== this.generation || !isBehind(this.state)) return;
      this.engine?.live();
      this.set({ ...this.state, ...atLive });
      this.showNotice('expired');
    };
    this.control(channelId, 'playing').then((pause) => {
      if (pause.state === 'live') lost();
      else if (generation === this.generation && isBehind(this.state)) this.apply(pause);
    }, lost);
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
    // Behind live the new request goes on from the pause store of the server (request()); in a
    // pause it plays on from there as well.
    if (this.state.paused) {
      const behindMs = lagOf(this.state, now);
      this.set({ ...this.state, paused: false, pausedAt: null, behindMs, playing: false });
    } else {
      this.set({ ...this.state, playing: false });
    }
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
    this.endPause();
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

  /** Takes the server's answer: the lag, since when it grows, why the store stopped. */
  private apply(pause: LivePause): void {
    const paused = pause.state === 'paused';
    this.set({
      ...this.state,
      behindMs: pause.behindSeconds * 1000,
      pausedAt: paused ? this.now() : null,
      end: pause.end ?? null,
    });
  }

  /** The sign of life of a pause: `paused` again every PAUSE_BEAT_MS while the picture stands. */
  private startBeat(channelId: number): void {
    this.stopBeat();
    const generation = this.generation;
    this.beatTimer = setInterval(() => {
      this.control(channelId, 'paused').then(
        (pause) => {
          if (generation === this.generation && this.state.paused) this.apply(pause);
        },
        (error: unknown) => {
          // Gone at the server (404): resuming goes live. A failure of the net may pass.
          if (generation === this.generation && isApiError(error, 404)) {
            this.pauseLost = true;
            this.stopBeat();
          }
        },
      );
    }, PAUSE_BEAT_MS);
  }

  private stopBeat(): void {
    clearInterval(this.beatTimer);
    this.beatTimer = undefined;
  }

  private showNotice(notice: LivePauseNotice): void {
    clearTimeout(this.noticeTimer);
    this.set({ ...this.state, notice });
    this.noticeTimer = setTimeout(() => {
      this.noticeTimer = undefined;
      this.set({ ...this.state, notice: null });
    }, PAUSE_NOTICE_MS);
  }

  private clearNotice(): void {
    clearTimeout(this.noticeTimer);
    this.noticeTimer = undefined;
    if (this.state.notice) this.set({ ...this.state, notice: null });
  }

  /**
   * The request ends for good (another channel, leaving, a final message): a pause of the server
   * ends with `live`, without waiting for it (the server also ends it at the next request of the
   * player and after 90 s).
   */
  private endPause(): void {
    this.stopBeat();
    this.pauseLost = false;
    const { channelId } = this.state;
    if (channelId === null || !isBehind(this.state)) return;
    this.control(channelId, 'live', true).catch(() => {});
  }

  private endRequest(): void {
    this.generation += 1;
    clearTimeout(this.retryTimer);
    this.retryTimer = undefined;
    if (this.open) this.engine?.stop();
    this.open = false;
  }

  private reset(): void {
    this.endPause();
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
