// Zapping in one player (concept 31, 6.4 and 11.5, the browser's side; the android
// LiveTvZapping). Every key shows its channel at once and loads it at once through the target,
// which ends the request before. Two exceptions, both to spare the source (6.4 point 3): a held
// key (the system's repeats) loads only when it goes up; a channel of a source with at most two
// slots loads only after SCARCE_QUIET_MS without a key. Digits pick a channel by its number: at
// Enter, at once when no other number starts with them, or after DIGIT_WAIT_MS. Up and down walk
// the ring: the group the viewer chose.

/** A channel as zapping needs it (`listLiveChannels`). */
export interface ZapChannel {
  id: number;
  number: number;
  /** The login of its source has at most two reception slots (6.4 point 3). */
  scarce?: boolean;
  /** The server marks it `unplayable`: never asked for. */
  unplayable?: unknown;
}

export interface ZapState {
  /** The channel the last choice named: the overlay shows it at once (6.4 point 1). */
  channelId: number | null;
  /** The digits of a direct entry being typed. */
  digits: string | null;
  /** Counts every change of channel: the page shows the overlay for each one. */
  changes: number;
}

/** What zapping drives: the player (LivePlayback). */
export interface ZapTarget {
  start(channelId: number): void;
  /** Shows the channel without a request: the picture and the sound before end at once. */
  hold(channelId: number): void;
  notPlayable(channelId: number): void;
}

/** Channel numbers have at most this many digits. */
export const MAX_DIGITS = 5;
/** Sources with at most two slots: the browser asks only after this long without a key (6.4). */
export const SCARCE_QUIET_MS = 400;
/** A direct entry loads after this long without a further digit (11.5). */
export const DIGIT_WAIT_MS = 1_500;

type Timer = ReturnType<typeof setTimeout>;

export class LiveZapping {
  private state: ZapState = { channelId: null, digits: null, changes: 0 };
  private readonly listeners = new Set<() => void>();
  private all: readonly ZapChannel[] = [];
  private ring: readonly ZapChannel[] = [];
  /** A key is held: the channels it passes show, none loads before release(). */
  private held = false;
  /** The channel that waits SCARCE_QUIET_MS without a key. */
  private waiting: ZapChannel | null = null;
  private loadTimer: Timer | undefined;
  private digitTimer: Timer | undefined;

  constructor(private readonly target: ZapTarget) {}

  readonly subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  readonly getState = (): ZapState => this.state;

  /** Every channel by number, and the ring of up and down (the group shown, in its order). */
  channels(all: readonly ZapChannel[], ring: readonly ZapChannel[] = all): void {
    this.all = all;
    this.ring = ring.length > 0 ? ring : all;
  }

  /** A channel chosen on purpose (the page's channel, a line of the list): loads at once. */
  play(channelId: number): void {
    const channel = this.all.find((entry) => entry.id === channelId);
    if (!channel) return;
    this.held = false;
    this.choose(channel, false);
  }

  /** Up, down, channel +/−: `delta` channels on in the ring; `repeat`: a held key's repeat. */
  step(delta: number, repeat = false): void {
    const channel = this.neighbour(this.state.channelId, delta);
    if (!channel) return;
    if (repeat) this.held = true;
    this.choose(channel, true);
  }

  /** The key went up: a held key loads the channel it came to. */
  release(): void {
    if (!this.held) return;
    this.held = false;
    const channel = this.all.find((entry) => entry.id === this.state.channelId);
    if (channel) this.load(channel, true);
  }

  /** A digit of a direct entry (11.5). */
  digit(digit: number): void {
    clearTimeout(this.digitTimer);
    const typed = `${this.state.digits ?? ''}${digit}`.slice(-MAX_DIGITS);
    this.set({ ...this.state, digits: typed });
    // Every key counts for the quiet time of a scarce source.
    if (this.waiting) this.load(this.waiting, true);
    const prefix = typed.replace(/^0+/, '');
    const candidates =
      prefix === '' ? [] : this.all.filter((entry) => String(entry.number).startsWith(prefix));
    if (
      typed.length === MAX_DIGITS ||
      (candidates.length === 1 && candidates[0]?.number === Number(typed))
    ) {
      this.commit();
      return;
    }
    this.digitTimer = setTimeout(() => this.commit(), DIGIT_WAIT_MS);
  }

  /** Enter during a direct entry loads the number typed; false: no entry is open. */
  confirm(): boolean {
    if (this.state.digits === null) return false;
    this.commit();
    return true;
  }

  /** Leaving the full screen: nothing waits any more. */
  cancel(): void {
    clearTimeout(this.loadTimer);
    clearTimeout(this.digitTimer);
    this.waiting = null;
    this.held = false;
    if (this.state.digits !== null) this.set({ ...this.state, digits: null });
  }

  private commit(): void {
    clearTimeout(this.digitTimer);
    const typed = this.state.digits;
    if (typed === null) return;
    this.set({ ...this.state, digits: null });
    const channel = this.all.find((entry) => entry.number === Number(typed));
    if (channel) this.choose(channel, true);
  }

  private choose(channel: ZapChannel, wait: boolean): void {
    clearTimeout(this.digitTimer);
    this.set({ channelId: channel.id, digits: null, changes: this.state.changes + 1 });
    this.load(channel, wait);
  }

  private load(channel: ZapChannel, wait: boolean): void {
    clearTimeout(this.loadTimer);
    this.waiting = null;
    if (channel.unplayable) {
      this.target.notPlayable(channel.id);
      return;
    }
    if (this.held || (wait && channel.scarce)) {
      // The picture and the sound before end at once (6.4 point 1).
      this.target.hold(channel.id);
      if (this.held) return;
      this.waiting = channel;
      this.loadTimer = setTimeout(() => {
        this.waiting = null;
        this.target.start(channel.id);
      }, SCARCE_QUIET_MS);
      return;
    }
    this.target.start(channel.id);
  }

  /** The channel `delta` on in the ring; from outside the ring the next one by number. */
  private neighbour(current: number | null, delta: number): ZapChannel | undefined {
    const { ring } = this;
    const first = ring[0];
    const last = ring.at(-1);
    const index = ring.findIndex((entry) => entry.id === current);
    if (index >= 0) return ring[(((index + delta) % ring.length) + ring.length) % ring.length];
    const number = this.all.find((entry) => entry.id === current)?.number;
    if (number === undefined) return delta >= 0 ? first : last;
    return delta >= 0
      ? (ring.find((entry) => entry.number > number) ?? first)
      : (ring.findLast((entry) => entry.number < number) ?? last);
  }

  private set(next: ZapState): void {
    this.state = next;
    for (const listener of this.listeners) listener();
  }
}
