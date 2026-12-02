import type { components } from '@slouchcat/api-client';
import { isApiError } from '@/api/client';
import type { LiveHeartbeat, LiveSession, LiveSnapshot } from './controller';
import type { LiveEngine } from './engine';

// The time shift of the live session (concept 28 stage 4, 10 and 14 sections 4.6 to 4.8, contract
// 1.51.0): pause, back, forward and back to live in the viewer's own session buffer. The server
// decides whether there is one (rule 12): without `timeshift.enabled` and `actions.pause` nothing
// here does anything. On the original path a jump is a jump of the player inside the list; a
// converted session lists only what its conversion made, so a jump elsewhere is `seekLiveSession`
// and the list is loaded again (05 section 4.5, W-1).

export type LiveTimeshift = components['schemas']['LiveTimeshift'];

/** Closer to live than this is live; a jump this close goes to the live edge. */
export const LIVE_SNAP_MS = 3_000;
/** Into the window, so its first segment certainly holds the position. */
const WINDOW_INSET_MS = 100;
/** The window moves in pieces of about a minute (10 section 3.1). */
const MOVED_MS = 30_000;
/** A distance to live that differs less than this is the same one. */
const STEADY_MS = 900;
/** Jumps of a converted session closer together than this are one. */
export const JUMP_SETTLE_MS = 500;
/** The server takes two jumps in ten seconds; without `Retry-After` the next one waits this long. */
const JUMP_RETRY_MS = 5_000;
/**
 * A conversion ends after 60 s without a request (10 section 6), and the player stops asking soon
 * after a pause: past this a converted session goes on with a jump to where it stands.
 */
export const CONVERSION_PAUSE_MS = 30_000;

/** Where playback is in the session buffer; Unix milliseconds. */
export interface LivePosition {
  /** The rewind limit (the own tuning, later the end of the longest time shift). */
  start: number;
  /** What would play now without any pause or jump. */
  live: number;
  position: number;
  /** Milliseconds behind live; 0 at live. */
  behind: number;
  /** The limit is no longer the own tuning: the longest time shift or the cap moved it. */
  moved: boolean;
}

/** Said once on the picture; `at` is the new start of the window. */
export interface LiveToast {
  /** Grows with every toast, so the page shows the same words twice. */
  id: number;
  kind: 'shortened' | 'oldestGone' | 'unavailable' | 'pausedTooLong';
  at?: number;
}

/** What the time shift needs of the controller. */
export interface LiveTimeShiftHost {
  now(): number;
  snapshot(): LiveSnapshot;
  set(patch: Partial<LiveSnapshot>): void;
  engine(): LiveEngine | null;
  video(): HTMLVideoElement | null;
  seek(positionDateTime: number): Promise<LiveSession>;
  /** Plays a new answer of the session: its list is loaded again. */
  accept(session: LiveSession): void;
  /** Loads the list of the session again, at live. */
  reload(): void;
  /** Asks the server about the session now. */
  beat(): void;
  /** Opens a new session for the channel: the old one is gone. */
  reopen(): void;
}

/** Whether the session has its own buffer and the server lets the player pause and seek. */
export const canShift = (session: LiveSession | undefined): boolean =>
  session?.timeshift?.enabled === true && session.actions?.pause === true;

export class LiveTimeShift {
  private readonly host: LiveTimeShiftHost;
  /** Live was at `date` when the clock read `at`; from there it moves on with the clock. */
  private anchor: { date: number; at: number } | undefined;
  private steadyBehind = 0;
  /** The rewind limit of the own tuning. */
  private tunedAt: number | undefined;
  private pausedAt = 0;
  /** A heartbeat of this tune named the window: from now on none means no buffer. */
  private windowSeen = false;
  private toldWindow: number | undefined;
  /** The session ended while paused (longest time shift + 15 minutes); resuming tunes in anew. */
  private expired = false;
  /** The window left the paused position behind; said when playback goes on. */
  private leftWindow = false;
  private jumpTimer: number | undefined;
  /** A jump of a converted session waits for its answer. */
  private jumping = false;
  /** The jump's target has not reached the server yet. */
  private jumpOpen = false;
  /** The jump goes to live: where it lands is live. */
  private jumpToLive = false;
  private toasts = 0;

  constructor(host: LiveTimeShiftHost) {
    this.host = host;
  }

  get enabled(): boolean {
    return canShift(this.host.snapshot().session);
  }

  private get converted(): boolean {
    const path = this.host.snapshot().session?.decision.path;
    return path !== undefined && path !== 'original';
  }

  /** A new tune: a new buffer, at live. */
  reset(): void {
    this.cancelJump();
    this.anchor = undefined;
    this.tunedAt = undefined;
    this.windowSeen = false;
    this.toldWindow = undefined;
    this.expired = false;
    this.leftWindow = false;
    this.host.set({ paused: false, seeking: undefined });
  }

  destroy(): void {
    window.clearTimeout(this.jumpTimer);
  }

  /** Where playback is; null without a buffer or before the first picture. */
  position(): LivePosition | null {
    const { session, seeking, phase } = this.host.snapshot();
    if (!canShift(session) || phase === 'switching') return null;
    const timeline = this.host.engine()?.timeline() ?? null;
    const at = seeking ?? timeline?.position;
    if (at === undefined) return null;
    const now = this.host.now();
    if (!this.anchor || at > this.anchor.date + (now - this.anchor.at)) {
      this.anchor = { date: at, at: now };
    }
    const live = this.anchor.date + (now - this.anchor.at);
    // A converted session lists only what its conversion made: only the server knows its limit.
    const listed = this.converted ? undefined : timeline?.start;
    const limits = [session?.timeshift?.windowStart, listed].filter((ms) => ms !== undefined);
    const start = Math.min(live, limits.length > 0 ? Math.max(...limits) : at);
    this.tunedAt ??= session?.timeshift?.windowStart ?? start;
    // The window of the own tuning begins at the first picture after it, not at the key press.
    const moved = start - this.tunedAt >= MOVED_MS;
    const position = Math.max(start, at);
    const { paused } = this.host.snapshot();
    if (live - position < LIVE_SNAP_MS && !paused) {
      return { start, live, position: live, behind: 0, moved };
    }
    // While it plays the distance is constant; the element's clock and ours differ by a hair,
    // which must not turn 12:30 into 12:29 and back (a screen reader would speak each turn).
    if (paused || Math.abs(live - position - this.steadyBehind) >= STEADY_MS) {
      this.steadyBehind = live - position;
    }
    return { start, live, position, behind: this.steadyBehind, moved };
  }

  /** Whether playback goes on although the source is gone: it plays from the buffer. */
  get playsFromBuffer(): boolean {
    return this.host.snapshot().paused || (this.position()?.behind ?? 0) > 0;
  }

  /** Space, K, the button: pause or resume. */
  toggle(): void {
    if (!this.enabled) return;
    if (this.host.snapshot().paused) {
      this.resume();
      return;
    }
    this.host.video()?.pause();
    // At once, not with the element's event a moment later: a second press would pause again.
    this.onPause();
  }

  /** The element paused: the viewer, a media key or the system. */
  onPause(): void {
    const { paused, phase } = this.host.snapshot();
    if (paused || phase === 'switching' || phase === 'error' || !this.enabled) return;
    // An event of a pause that is over again.
    if (this.host.video()?.paused === false) return;
    this.position();
    this.pausedAt = this.host.now();
    this.host.set({ paused: true });
  }

  /** The element plays again: by `resume`, a media key or the system. */
  onPlay(): void {
    if (this.host.snapshot().paused) this.resume();
  }

  private resume(): void {
    const at = this.position();
    this.host.set({ paused: false });
    if (this.expired) {
      this.reset();
      this.toast('pausedTooLong');
      this.host.reopen();
      return;
    }
    const left = this.leftWindow || (at !== null && this.rawPosition() < at.start);
    this.leftWindow = false;
    if (at && left) this.toast('oldestGone', at.start);
    if (at && this.converted && this.host.now() - this.pausedAt >= CONVERSION_PAUSE_MS) {
      this.jump(at.position, 0);
      return;
    }
    if (at && left) this.go(at.start);
    void this.host
      .video()
      ?.play()
      .catch(() => undefined);
  }

  /** The position of the element, also before the start of the window. */
  private rawPosition(): number {
    return this.host.engine()?.timeline()?.position ?? Infinity;
  }

  /** Back (negative) or forward; answers whether the jump ended at one of the ends. */
  seekBy(seconds: number): 'start' | 'live' | 'inside' | null {
    const at = this.position();
    return at ? this.seekTo(at.position + seconds * 1000) : null;
  }

  seekTo(date: number): 'start' | 'live' | 'inside' | null {
    const at = this.position();
    if (!at) return null;
    if (date >= at.live - LIVE_SNAP_MS) {
      this.toLive();
      return 'live';
    }
    this.go(Math.max(date, at.start));
    return date <= at.start ? 'start' : 'inside';
  }

  private go(date: number): void {
    this.leftWindow = false;
    const start = this.position()?.start ?? date;
    const target = Math.max(date, start + WINDOW_INSET_MS);
    if (!this.jumpOpen && !this.jumping && this.host.engine()?.seekTo(target)) {
      this.host.set({ seeking: undefined });
      return;
    }
    this.jump(target);
  }

  /** L, End, the pill: the live edge, and playback goes on. */
  toLive(): void {
    const at = this.position();
    if (!at) return;
    const { paused } = this.host.snapshot();
    if (this.expired) {
      this.resume();
      return;
    }
    // Paused at the edge the pill says «Pausiert · −0:00»: a press plays on from there, as in the
    // apps (seventh addendum to question 37, point 4; Z-4a). Playing at live there is nothing to do.
    if (at.behind === 0) {
      if (paused) this.resume();
      return;
    }
    this.leftWindow = false;
    this.host.set({ paused: false });
    if (this.converted) {
      this.jump(at.live, 0);
      this.jumpToLive = true;
      return;
    }
    this.cancelJump();
    this.host.set({ seeking: undefined });
    this.host.engine()?.toLive();
    // Live is wherever the player lands: its distance to the edge of the list is its own.
    this.anchor = undefined;
    if (paused) {
      void this.host
        .video()
        ?.play()
        .catch(() => undefined);
    }
  }

  private jump(date: number, settle = JUMP_SETTLE_MS): void {
    this.jumpOpen = true;
    this.jumpToLive = false;
    this.host.set({ seeking: date });
    if (this.jumping) return;
    window.clearTimeout(this.jumpTimer);
    this.jumpTimer = window.setTimeout(() => void this.send(), settle);
  }

  private cancelJump(): void {
    window.clearTimeout(this.jumpTimer);
    this.jumpOpen = false;
  }

  private async send(): Promise<void> {
    const before = this.host.snapshot();
    const date = before.seeking;
    if (date === undefined || !this.enabled) return;
    const current = () => {
      const { session, phase } = this.host.snapshot();
      return phase !== 'switching' && session?.tune === before.session?.tune;
    };
    this.jumping = true;
    this.jumpOpen = false;
    try {
      const session = await this.host.seek(Math.round(date));
      // A newer jump is asked below; a switch meanwhile made this one pointless.
      if (current() && !this.jumpOpen) {
        this.host.set({ phase: 'starting', since: this.host.now() });
        this.host.accept(session);
      }
    } catch (error) {
      if (!current()) return;
      if (isApiError(error, 429)) {
        this.jumpOpen = true;
        this.jumpTimer = window.setTimeout(
          () => void this.send(),
          error.retryAfterMs ?? JUMP_RETRY_MS,
        );
        return;
      }
      this.cancelJump();
      this.host.set({ seeking: undefined });
      if (isApiError(error, 404)) {
        // No right, no buffer or no session any more: the heartbeat knows which.
        this.end();
        this.host.beat();
      } else if (isApiError(error, 410)) {
        this.host.beat();
      } else {
        this.toast('unavailable');
      }
      return;
    } finally {
      this.jumping = false;
    }
    if (this.jumpOpen && current()) void this.send();
  }

  /** The first picture of a loaded list: a jump has landed. */
  landed(): void {
    if (this.jumping || this.jumpOpen || this.host.snapshot().seeking === undefined) return;
    if (this.jumpToLive) this.anchor = undefined;
    this.jumpToLive = false;
    this.host.set({ seeking: undefined });
  }

  /** The position fell out of the window; the engine set it to the start. */
  onWindowLeft(): void {
    if (this.host.snapshot().paused) this.leftWindow = true;
    else this.toast('oldestGone', this.position()?.start);
  }

  /** The session is gone while paused: nothing is tuned in before the viewer resumes. */
  expire(): boolean {
    if (!this.enabled || !this.host.snapshot().paused) return false;
    this.expired = true;
    return true;
  }

  /** The window of the heartbeat and its notices; one the player does not know is ignored. */
  onBeat(beat: LiveHeartbeat): void {
    const { session, phase } = this.host.snapshot();
    const shift = session?.timeshift;
    if (!session || !shift || phase === 'switching') return;
    const { windowStart } = beat;
    if (windowStart === undefined) {
      // The buffer ended (write error, the right «Timeshift» taken away): the notice says so, and
      // so does its window, which every heartbeat of a buffer names.
      const told = beat.notices?.includes('timeshift_unavailable') ?? false;
      const playing = beat.state !== 'starting' && beat.state !== 'start_failed';
      if (this.enabled && (told || (this.windowSeen && playing))) this.end();
      return;
    }
    this.windowSeen = true;
    const shortened = beat.notices?.includes('timeshift_shortened') ?? false;
    if (shortened && this.enabled && this.toldWindow !== windowStart) {
      this.toldWindow = windowStart;
      this.toast('shortened', windowStart);
    }
    if (shift.enabled && shift.windowStart === windowStart) return;
    if (!shift.enabled) {
      // The location is in order again: a new buffer from now on (`10` 10.3).
      this.anchor = undefined;
      this.tunedAt = undefined;
      this.host.engine()?.setTimeShift(true);
    }
    this.host.set({
      session: {
        ...session,
        timeshift: { ...shift, enabled: true, reason: undefined, windowStart },
        actions: shift.enabled ? session.actions : { ...session.actions, pause: true },
      },
    });
  }

  /** The buffer is gone: the session plays on live, from the edge if it was not there. */
  private end(): void {
    const { session } = this.host.snapshot();
    if (!session?.timeshift) return;
    const away = this.playsFromBuffer;
    this.reset();
    this.host.set({
      session: {
        ...session,
        // It named a place in the buffer; without one the player starts at the live edge.
        startPosition: away ? undefined : session.startPosition,
        timeshift: {
          enabled: false,
          reason: 'disabled',
          maxMinutes: session.timeshift.maxMinutes,
        },
        actions: { ...session.actions, pause: false },
      },
    });
    this.toast('unavailable');
    if (away) this.host.reload();
    else this.host.engine()?.setTimeShift(false);
  }

  private toast(kind: LiveToast['kind'], at?: number): void {
    this.toasts += 1;
    this.host.set({ toast: { id: this.toasts, kind, at } });
  }
}
