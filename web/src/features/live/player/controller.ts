import type { components } from '@slouchcat/api-client';
import { isApiError } from '@/api/client';
import { problemExtension } from '@/api/errors';
import type { LiveEngine, LiveEngineEvents } from './engine';
import { LiveMeter, type LiveTuneDirection } from './measure';
import { LiveTimeShift, type LiveToast } from './timeShift';

// The live session of the player (concept 28, 04 T-9, 08 section 3): one session per player, a
// tune per channel, the heartbeat every 10 s, and the one engine that plays the playlist of the
// current tune. Plain TypeScript, so a test drives it with a fake server and a fake engine; the
// page reads its state with useSyncExternalStore. The server decides (rule 12): the controller
// only shows what the session's state says.

type LiveChannel = components['schemas']['LiveChannel'];
export type LiveSession = components['schemas']['LiveSession'];
export type LiveHeartbeat = components['schemas']['LiveHeartbeat'];
export type LiveStartingReason = components['schemas']['LiveStartingReason'];
type PlaybackCapabilities = components['schemas']['PlaybackCapabilities'];
type LiveOutputRequest = components['schemas']['LiveOutputRequest'];
export type LiveZapList = components['schemas']['LiveZapList'];

/** How a channel was chosen (contract 1.50.0): the preload of the server looks ahead with it. */
export interface LiveTuneHow {
  direction: LiveTuneDirection;
  zapList?: LiveZapList;
}

/** The session of an answer and the raw header `Server-Timing` (for the measuring hooks). */
export interface LiveAnswer {
  session: LiveSession;
  serverTiming?: string;
}

/** What the server is asked; the page passes the real client, a test a fake. */
export interface LiveApi {
  create(
    channelId: number,
    capabilities: PlaybackCapabilities,
    zapList?: LiveZapList,
  ): Promise<LiveAnswer>;
  tune(sessionId: string, channelId: number, how: LiveTuneHow): Promise<LiveAnswer>;
  /** `zapUiOpen`: the channel list is open, the server preloads again (contract 1.50.0). */
  heartbeat(
    sessionId: string,
    playing: boolean,
    zapUiOpen: boolean,
    /** With time shift (contract 1.51.0): where playback is, Unix milliseconds. */
    positionDateTime?: number,
  ): Promise<LiveHeartbeat>;
  /** Plays a converted session from a wall-clock time (contract 1.51.0). */
  seek(sessionId: string, positionDateTime: number): Promise<LiveSession>;
  output(sessionId: string, output: LiveOutputRequest): Promise<LiveSession>;
  /** Ends the session (keepalive, the page may be going away). */
  end(sessionId: string): void;
}

/** The error pictures of the player (14 section 4.12). */
export type LiveErrorKind =
  | 'notFound'
  | 'gone'
  | 'unreachable'
  | 'notPermitted'
  | 'sourceRefused'
  | 'busy'
  | 'transcodeOff'
  | 'notPlayable'
  | 'rightRevoked'
  | 'watchLimit'
  | 'streamLimit'
  | 'unsupported'
  /** 403 `profile_required`: the choice of the profile ended (a replaced PIN, stage 5). */
  | 'profileRequired'
  | 'failed';

export interface LiveError {
  kind: LiveErrorKind;
  /** `watchLimit`: the profile's minutes; `streamLimit`: its streams. */
  limit?: number;
  used?: number;
}

/**
 * `switching` from the command until the server answers; `starting` until the first picture;
 * `live` while it plays; `reconnecting` while the source of a running playback is broken.
 */
export type LivePhase = 'switching' | 'starting' | 'live' | 'reconnecting' | 'error';

export interface LiveSnapshot {
  /** The channel chosen last (the banner shows it at once, 14 section 4.11). */
  channelId: number;
  phase: LivePhase;
  /** `performance.now()` of the last command: the page times «wird geladen» and «dauert länger». */
  since: number;
  session?: LiveSession;
  startingReason?: LiveStartingReason;
  /** With `reconnecting`: seconds to the next attempt of the server. */
  retryIn?: number;
  error?: LiveError;
  /** The first picture of this tune was on screen. */
  picture?: boolean;
  /**
   * The state of the chosen channel in the newest answer since its choice: the session's, or one
   * read beside it (`onRead`), whichever came last. Before the first one an entry's own counts.
   */
  known?: LiveChannel['state'];
  /** An error for another reason came after that answer: a lock it had no longer shows. */
  lockOutdated?: boolean;
  /**
   * The receiver of the tune plays from a fallback source (heartbeat notice `source_switched`,
   * LS-07): the info shows the sign «Ersatzquelle» while it lasts.
   */
  onFallback?: boolean;
  /**
   * Counts the sessions that switched to a fallback source: it grows once per session, the page
   * shows the toast «Auf eine Ersatzquelle umgeschaltet.» then (14 section 4.12).
   */
  fallbackToasts: number;
  /** Paused in the session buffer (stage 4); never without one. */
  paused: boolean;
  /** A jump of a converted session is under way to this time, Unix milliseconds. */
  seeking?: number;
  /** The last thing the time shift said; a new `id` is a new toast. */
  toast?: LiveToast;
}

/** The heartbeat of a running session (contract: `heartbeatSeconds`, 10). */
export const HEARTBEAT_MS = 10_000;
/**
 * While the channel starts the heartbeat asks STARTING_FIRST_POLLS times every
 * STARTING_FIRST_POLL_MS, then every STARTING_POLL_MS: the server takes a burst of BEAT_BURST
 * heartbeats, then one every 2 s. A quick question waits until that burst has room again, so fast
 * zapping gets no 429.
 */
export const STARTING_FIRST_POLLS = 3;
export const STARTING_FIRST_POLL_MS = 500;
export const STARTING_POLL_MS = 2_000;
/** Commands closer together than this are one: fast zapping tunes only the last channel (4.8). */
export const TUNE_SETTLE_MS = 300;
/** The server takes one heartbeat every 2 s; an opened channel list asks no sooner. */
const HEARTBEAT_SPACING_MS = 2_000;
/** The burst of heartbeats the server takes per session (04 8.5). */
const BEAT_BURST = 3;
/** The server allows one tune per second with a burst of 5 (04 14.4). */
const TUNE_SPACING_MS = 1_000;
const TUNE_BURST = 5;
const DEFAULT_RETRY_MS = 1_000;

export interface LiveControllerOptions {
  api: LiveApi;
  capabilities: () => PlaybackCapabilities;
  /** Makes the one engine of the player (null: the browser plays no HLS). */
  engine: (video: HTMLVideoElement, events: LiveEngineEvents) => Promise<LiveEngine | null>;
  /** The playlist URL the browser loads (the API base in front of the server's path). */
  url: (path: string) => string;
  now?: () => number;
}

/**
 * The session plays: `live`, and since contract 1.51.0 `shifted` and `paused`. A state the player
 * does not know counts as `live` (contract: LiveSessionState).
 */
const plays = (state: LiveSession['state']): boolean =>
  state !== 'starting' && state !== 'start_failed' && state !== 'reconnecting';

const START_ERRORS: Record<string, LiveErrorKind> = {
  live_source_unreachable: 'unreachable',
  live_source_no_picture: 'unreachable',
  live_start_timeout: 'unreachable',
  live_source_rejected: 'sourceRefused',
  // A missing confirmation, not an outage (contract 1.50.0): no «Erneut versuchen».
  live_channel_not_permitted: 'notPermitted',
  live_capacity: 'busy',
  transcode_busy: 'busy',
};

/**
 * An entry (a row of the channel list or of the guide over the picture, the channel with now and
 * next) as the player knows it, the rule of the apps (`LiveState.shown`): a list read earlier keeps
 * an old state, so the chosen channel takes the newest one. Only the lock is corrected beyond that:
 * a start that failed for want of a confirmation says so whatever was read, a picture proves a lock
 * wrong, and beside another error, which says why the channel does not play, an older lock goes.
 * Every other channel stays as it is.
 */
export function shownChannel(snapshot: LiveSnapshot, entry: LiveChannel): LiveChannel {
  if (entry.id !== snapshot.channelId) return entry;
  const { error, picture, lockOutdated } = snapshot;
  const newest = snapshot.known ?? entry.state;
  if (error?.kind === 'notPermitted') return { ...entry, state: 'not_permitted' };
  const refuted = newest === 'not_permitted' && (lockOutdated || (!error && picture));
  return { ...entry, state: refuted ? 'unknown' : newest };
}

/** The error picture of a start that failed (`startError`), with the session's decision. */
export function startErrorKind(code: string, session?: LiveSession): LiveErrorKind {
  // Without the containment of ffmpeg no live transcode runs (E-28-04 (b)): the server refuses the
  // path and names the reason in the decision (`04` T-27).
  if (session?.decision.reason === 'containment_unavailable') return 'transcodeOff';
  return START_ERRORS[code] ?? 'failed';
}

export class LiveController {
  private snapshot: LiveSnapshot;
  private readonly listeners = new Set<() => void>();
  private readonly opts: LiveControllerOptions;
  private readonly now: () => number;
  private engine: LiveEngine | null = null;
  private enginePromise: Promise<LiveEngine | null> | null = null;
  private sessionId: string | null = null;
  /** The tune whose playlist the engine plays (0 = none yet). */
  private loadedTune = 0;
  private loadedUrl = '';
  private wanted: number;
  private direction: LiveTuneDirection = 'direct';
  private requested: number | null = null;
  private inFlight = false;
  private settleTimer: number | undefined;
  private beatTimer: number | undefined;
  /** The session and tune whose start the heartbeat follows, and how often it asked so far. */
  private startingTune: string | undefined;
  private startingPolls = 0;
  /** What the player knows of the server's heartbeat bucket of the session. */
  private beatBucket = { session: '', tokens: BEAT_BURST, at: 0 };
  private tuneTimes: number[] = [];
  private playing = true;
  private destroyed = false;
  private started = false;
  /** A session the server said is gone was opened again once; a second loss is an error. */
  private reopened = false;
  private video: HTMLVideoElement | null = null;
  private readonly meter = new LiveMeter();
  private zapUiOpen = false;
  private zapList: LiveZapList | undefined;
  private lastBeat = Number.NEGATIVE_INFINITY;
  /** Where the next list goes on when the server names no start position. */
  private goOnAt: number | undefined;
  /** The session whose switch to a fallback source was told (once per session). */
  private fallbackTold: string | null = null;
  /** Pause, seeking and back to live in the session buffer (stage 4). */
  readonly shift: LiveTimeShift;

  constructor(channelId: number, opts: LiveControllerOptions) {
    this.opts = opts;
    this.now = opts.now ?? (() => performance.now());
    this.wanted = channelId;
    this.snapshot = {
      channelId,
      phase: 'switching',
      since: this.now(),
      fallbackToasts: 0,
      paused: false,
    };
    this.meter.command(channelId, 'direct', this.snapshot.since);
    this.shift = new LiveTimeShift({
      now: this.now,
      snapshot: this.getSnapshot,
      set: (patch) => this.set(patch),
      engine: () => this.engine,
      video: () => this.video,
      seek: (date) => this.opts.api.seek(this.sessionId ?? '', date),
      accept: (session) => {
        this.loadedTune = 0;
        this.accept(session);
      },
      reload: () => {
        this.loadedTune = 0;
        this.set({ phase: 'starting', since: this.now() });
        this.loadIfLive();
      },
      beat: () => void this.beat(),
      reopen: () => {
        this.set({ phase: 'switching', since: this.now() });
        this.request(this.wanted, true);
      },
    });
  }

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  readonly getSnapshot = () => this.snapshot;

  private set(patch: Partial<LiveSnapshot>) {
    this.snapshot = { ...this.snapshot, ...patch };
    for (const listener of this.listeners) listener();
  }

  /** Attaches the video element: the one engine is made here, once. */
  attach(video: HTMLVideoElement | null): void {
    if (!video || this.enginePromise) return;
    this.video = video;
    this.enginePromise = this.opts
      .engine(video, {
        onNetworkError: () => void this.beat(),
        onMediaError: () => this.fail({ kind: 'notPlayable' }),
        onLoaded: (what) => this.meter.loaded(this.loadedTune, what, this.now()),
        onWindowLeft: () => this.shift.onWindowLeft(),
      })
      .then((engine) => {
        if (this.destroyed) {
          engine?.destroy();
          return null;
        }
        this.engine = engine;
        if (!engine) this.fail({ kind: 'unsupported' });
        else this.loadIfLive();
        return engine;
      });
  }

  /** Starts the session with the first channel (once; a remount of the page does not). */
  start(): void {
    if (this.started) return;
    this.started = true;
    this.request(this.wanted, true);
  }

  /**
   * Tunes a channel: the banner changes at once, the server is asked once the keys settle.
   * `direction` says how it was chosen (the next or previous of the list, else directly).
   */
  watch(channelId: number, direction: LiveTuneDirection = 'direct'): void {
    if (this.destroyed) return;
    if (channelId === this.wanted && this.snapshot.phase !== 'error') return;
    this.wanted = channelId;
    this.direction = direction;
    const at = this.now();
    this.meter.command(channelId, direction, at);
    // The old picture goes at once, never a still picture of the old channel (4.11).
    this.engine?.stop();
    this.loadedTune = 0;
    this.shift.reset();
    this.set({
      channelId,
      phase: 'switching',
      since: at,
      startingReason: undefined,
      retryIn: undefined,
      error: undefined,
      picture: undefined,
      ...(channelId !== this.snapshot.channelId && { known: undefined, lockOutdated: undefined }),
      // The next heartbeat says whether the new channel plays from a fallback source.
      onFallback: undefined,
    });
    window.clearTimeout(this.settleTimer);
    this.settleTimer = window.setTimeout(() => this.request(channelId), TUNE_SETTLE_MS);
  }

  /** «Erneut versuchen»: the current channel once more. */
  retry(): void {
    this.reopened = false;
    this.engine?.stop();
    this.loadedTune = 0;
    this.shift.reset();
    this.set({
      phase: 'switching',
      since: this.now(),
      error: undefined,
      picture: undefined,
      retryIn: undefined,
    });
    this.request(this.wanted, this.sessionId === null);
  }

  /**
   * The server just answered these channels beside the session (a list, now and next, the guide
   * over the picture): the chosen one's state there is the newest. Called as each answer arrives,
   * never for one shown later, so the order of the calls is the age of the answers.
   */
  readonly onRead = (channels: readonly LiveChannel[]): void => {
    const read = channels.find((channel) => channel.id === this.snapshot.channelId);
    if (read && !this.destroyed) this.set({ known: read.state, lockOutdated: undefined });
  };

  /**
   * The list the viewer switches through (contract 1.50.0): named with the next tune, so the
   * server preloads the neighbours in it; a tune without it keeps the list named last.
   */
  setZapList(list: LiveZapList): void {
    this.zapList = list;
  }

  /**
   * The channel list is open or closed (contract 1.50.0 `zapUiOpen`): opening it tells the
   * server at once (at most one heartbeat every 2 s), so the preload of the neighbours starts
   * again; while it stays open every heartbeat says so.
   */
  setZapUiOpen(open: boolean): void {
    if (open === this.zapUiOpen) return;
    this.zapUiOpen = open;
    if (!open || this.destroyed || !this.sessionId) return;
    const wait = Math.max(0, this.lastBeat + HEARTBEAT_SPACING_MS - this.now());
    this.scheduleBeat(wait);
  }

  /** The first picture of the current tune is on screen. */
  onPlaying(): void {
    this.playing = true;
    if (this.loadedTune) this.meter.frame(this.loadedTune, this.now(), 'playing');
    if (this.snapshot.phase === 'starting' || this.snapshot.phase === 'reconnecting') {
      this.set({ phase: 'live', picture: true, startingReason: undefined, retryIn: undefined });
    }
    this.shift.landed();
  }

  /** A picture is there; while paused nothing more comes, so it ends the loading picture. */
  onFrame(): void {
    if (this.snapshot.paused && this.snapshot.phase === 'starting') {
      this.set({ phase: 'live', startingReason: undefined });
    }
    if (this.snapshot.paused) this.shift.landed();
  }

  onPlay(): void {
    this.shift.onPlay();
  }

  onPause(): void {
    this.playing = false;
    this.shift.onPause();
    if (this.video && this.video.readyState >= this.video.HAVE_CURRENT_DATA) this.onFrame();
  }

  /** Quality, sound track or subtitles of the session. */
  async output(output: LiveOutputRequest): Promise<void> {
    if (!this.sessionId) return;
    try {
      const session = await this.opts.api.output(this.sessionId, output);
      // With time shift the new output starts where the viewer was (04 7.5): its list is new.
      if (this.shift.enabled) {
        this.goOnAt = this.shift.position()?.position;
        this.loadedTune = 0;
      }
      this.accept(session);
    } catch (error) {
      this.problem(error, false);
    }
  }

  destroy(): void {
    this.destroyed = true;
    window.clearTimeout(this.settleTimer);
    window.clearTimeout(this.beatTimer);
    this.shift.destroy();
    this.engine?.destroy();
    this.engine = null;
    if (this.sessionId) this.opts.api.end(this.sessionId);
    this.sessionId = null;
    this.listeners.clear();
  }

  /** Ends the session on the server without destroying the player (the page goes away). */
  endSession(): void {
    if (this.sessionId) this.opts.api.end(this.sessionId);
  }

  private spacingWait(): number {
    const now = this.now();
    this.tuneTimes = this.tuneTimes.filter((at) => now - at < TUNE_SPACING_MS * TUNE_BURST);
    if (this.tuneTimes.length < TUNE_BURST) return 0;
    const oldest = this.tuneTimes[0] ?? now;
    return Math.max(0, oldest + TUNE_SPACING_MS * TUNE_BURST - now);
  }

  private request(channelId: number, create = false): void {
    if (this.destroyed) return;
    this.requested = channelId;
    if (this.inFlight) return;
    const wait = this.spacingWait();
    if (wait > 0) {
      window.clearTimeout(this.settleTimer);
      this.settleTimer = window.setTimeout(() => this.request(channelId, create), wait);
      return;
    }
    void this.send(channelId, create || this.sessionId === null);
  }

  private async send(channelId: number, create: boolean): Promise<void> {
    this.inFlight = true;
    this.tuneTimes.push(this.now());
    try {
      const zapList = this.zapList;
      const { session, serverTiming } =
        create || !this.sessionId
          ? await this.opts.api.create(channelId, this.opts.capabilities(), zapList)
          : await this.opts.api.tune(this.sessionId, channelId, {
              direction: this.direction,
              zapList,
            });
      if (this.destroyed) {
        if (create) this.opts.api.end(session.id);
        return;
      }
      this.sessionId = session.id;
      if (channelId === this.wanted) {
        this.meter.answer(channelId, session.tune, serverTiming, this.now());
        this.accept(session);
      }
    } catch (error) {
      if (this.destroyed) return;
      if (isApiError(error, 409) && error.code === 'live_superseded') return;
      if (isApiError(error, 410)) {
        // The session ended on the server (restart, expiry): a new one with the same channel.
        this.sessionId = null;
        if (channelId === this.wanted) this.reopen();
        return;
      }
      if (isApiError(error, 429)) {
        this.inFlight = false;
        const wait = error.retryAfterMs ?? DEFAULT_RETRY_MS;
        window.clearTimeout(this.settleTimer);
        this.settleTimer = window.setTimeout(() => this.request(this.wanted), wait);
        return;
      }
      if (channelId === this.wanted) this.problem(error, create && !this.snapshot.session);
    } finally {
      this.inFlight = false;
    }
    // A newer channel was chosen while this answer was on its way.
    if (!this.destroyed && this.requested !== null && this.requested !== channelId) {
      this.request(this.requested);
    } else if (!this.destroyed && this.wanted !== channelId && !this.inFlight) {
      this.request(this.wanted);
    }
  }

  private reopen(): void {
    if (this.reopened) {
      this.fail({ kind: 'rightRevoked' });
      return;
    }
    this.reopened = true;
    this.engine?.stop();
    this.loadedTune = 0;
    this.shift.reset();
    this.set({ picture: undefined });
    this.request(this.wanted, true);
  }

  private accept(session: LiveSession): void {
    this.set({ session });
    if (session.channel) this.onRead([session.channel]);
    this.applyState(session.state, session, session.startingReason, undefined);
  }

  private applyState(
    state: LiveSession['state'],
    session: LiveSession | undefined,
    reason: LiveStartingReason | undefined,
    retryIn: number | undefined,
    startError?: { code: string },
  ): void {
    window.clearTimeout(this.beatTimer);
    switch (state) {
      case 'start_failed':
        this.fail({
          kind: startErrorKind(startError?.code ?? session?.startError?.code ?? '', session),
        });
        return;
      case 'reconnecting':
        // Behind live the picture goes on from the buffer (`10` 13).
        if (!this.shift.playsFromBuffer) this.set({ phase: 'reconnecting', retryIn });
        break;
      case 'starting':
        this.set({ phase: 'starting', startingReason: reason });
        break;
      default:
        // `live`, `shifted`, `paused`, and any state the player does not know.
        if (this.snapshot.phase !== 'live')
          this.set({ phase: 'starting', startingReason: undefined });
        this.loadIfLive();
        break;
    }
    this.scheduleBeat(state === 'starting' ? this.startingPoll() : HEARTBEAT_MS);
    if (state !== 'starting') this.startingTune = undefined;
  }

  /**
   * The wait before the next heartbeat while the current tune starts: the first ones quickly, but
   * not before the server's burst has room for one.
   */
  private startingPoll(): number {
    const session = this.snapshot.session;
    const tune = session ? `${session.id}/${session.tune}` : '';
    if (tune !== this.startingTune) {
      this.startingTune = tune;
      this.startingPolls = 0;
    }
    this.startingPolls++;
    if (this.startingPolls > STARTING_FIRST_POLLS) return STARTING_POLL_MS;
    return Math.min(STARTING_POLL_MS, Math.max(STARTING_FIRST_POLL_MS, this.untilBeatToken()));
  }

  /** The heartbeat bucket of the session in `at` ms: the burst, filled by one every 2 s. */
  private beatTokens(id: string, at: number): number {
    const b = this.beatBucket;
    if (b.session !== id) return BEAT_BURST;
    return Math.min(BEAT_BURST, b.tokens + (at - b.at) / HEARTBEAT_SPACING_MS);
  }

  /** A heartbeat of session `id` leaves: it takes a token if the bucket has one. */
  private takeBeatToken(id: string): void {
    const now = this.now();
    const tokens = this.beatTokens(id, now);
    this.beatBucket = { session: id, tokens: tokens >= 1 ? tokens - 1 : tokens, at: now };
  }

  /** How long until the bucket of the current session has a token again, ms. */
  private untilBeatToken(): number {
    if (!this.sessionId) return 0;
    const tokens = this.beatTokens(this.sessionId, this.now());
    return tokens >= 1 ? 0 : Math.ceil((1 - tokens) * HEARTBEAT_SPACING_MS);
  }

  /** Loads the playlist of the current tune once the server reports it `live`. */
  private loadIfLive(): void {
    const session = this.snapshot.session;
    if (!this.engine || !session || !plays(session.state)) return;
    if (session.channel && session.channel.id !== this.wanted) return;
    if (this.loadedTune === session.tune) return;
    this.loadedTune = session.tune;
    this.loadedUrl = session.playlistUrl;
    this.engine.load(this.opts.url(session.playlistUrl), session.startPosition, {
      timeShift: this.shift.enabled,
      paused: this.snapshot.paused,
      at: this.goOnAt,
    });
    this.goOnAt = undefined;
    this.meter.watchFrame(this.video, session.tune, this.engine.reportsLoads);
  }

  private scheduleBeat(ms: number): void {
    window.clearTimeout(this.beatTimer);
    this.beatTimer = window.setTimeout(() => void this.beat(), ms);
  }

  private async beat(): Promise<void> {
    if (this.destroyed || !this.sessionId) return;
    const id = this.sessionId;
    this.lastBeat = this.now();
    this.takeBeatToken(id);
    try {
      const at = this.shift.position()?.position;
      const beat = await this.opts.api.heartbeat(
        id,
        this.playing,
        this.zapUiOpen,
        ...(at === undefined ? [] : [Math.round(at)]),
      );
      if (this.destroyed || id !== this.sessionId) return;
      this.reopened = false;
      this.fallback(id, beat.notices?.includes('source_switched') ?? false);
      this.shift.onBeat(beat);
      const session = this.snapshot.session;
      if (session && plays(beat.state) && !plays(session.state)) {
        this.set({ session: { ...session, state: 'live' } });
      }
      if (beat.playlistUrl && session && beat.playlistUrl !== this.loadedUrl && this.loadedTune) {
        // A new token after 11 hours (T-29): the same playlist with the new one.
        this.loadedUrl = beat.playlistUrl;
        this.set({ session: { ...this.snapshot.session!, playlistUrl: beat.playlistUrl } });
        this.engine?.swap(this.opts.url(beat.playlistUrl));
      }
      // The sound needs a transcode and containment is off: the picture plays without it. The
      // decision of the tune says so already; the heartbeat repeats it (contract 1.46.0).
      const current = this.snapshot.session;
      if (
        current &&
        beat.notices?.includes('audio_needs_transcode') &&
        !current.decision.audioOmitted
      ) {
        this.set({
          session: {
            ...current,
            decision: { ...current.decision, audioOmitted: 'containment_unavailable' },
          },
        });
      }
      if (plays(beat.state) && this.snapshot.phase === 'reconnecting') this.engine?.retry();
      // An error picture stays until the viewer acts; a new command answers for itself.
      if (this.snapshot.phase === 'switching' || this.snapshot.phase === 'error') {
        this.scheduleBeat(HEARTBEAT_MS);
        return;
      }
      this.applyState(
        beat.state,
        this.snapshot.session,
        beat.startingReason,
        beat.retryInSeconds,
        beat.startError,
      );
    } catch (error) {
      if (this.destroyed) return;
      if (isApiError(error, 410) || isApiError(error, 404)) {
        this.sessionId = null;
        if (this.shift.expire()) this.engine?.stop();
        else this.reopen();
        return;
      }
      if (
        isApiError(error, 403) &&
        (error.code === 'watch_limit_reached' || error.code === 'profile_required')
      ) {
        this.problem(error, false);
        return;
      }
      // A network problem or 429: the next heartbeat tries again.
      if (isApiError(error, 429)) this.beatBucket = { session: id, tokens: 0, at: this.now() };
      this.scheduleBeat(
        isApiError(error, 429) ? (error.retryAfterMs ?? STARTING_POLL_MS) : HEARTBEAT_MS,
      );
    }
  }

  /**
   * The notice `source_switched` (contract 1.50.0): the sign lasts as long as the notice, the
   * toast comes once per session (14 section 4.12). A notice the player does not know is ignored.
   */
  private fallback(sessionId: string, on: boolean): void {
    if (this.snapshot.phase === 'switching') return;
    const toast = on && this.fallbackTold !== sessionId;
    if (toast) this.fallbackTold = sessionId;
    if (on === (this.snapshot.onFallback ?? false) && !toast) return;
    this.set({
      onFallback: on,
      ...(toast && { fallbackToasts: this.snapshot.fallbackToasts + 1 }),
    });
  }

  private problem(error: unknown, first: boolean): void {
    if (isApiError(error, 403) && error.code === 'profile_required') {
      // The page goes back to the profile picker; the sign-in stays (E-28-63 (b)).
      this.fail({ kind: 'profileRequired' });
    } else if (isApiError(error, 404)) {
      this.fail({ kind: first ? 'notFound' : 'gone' });
    } else if (isApiError(error, 403) && error.code === 'watch_limit_reached') {
      this.fail({
        kind: 'watchLimit',
        limit: problemExtension(error, 'limitMinutes'),
        used: problemExtension(error, 'usedMinutes'),
      });
    } else if (isApiError(error, 409) && error.code === 'stream_limit_reached') {
      this.fail({
        kind: 'streamLimit',
        limit: problemExtension(error, 'maxStreams'),
        used: problemExtension(error, 'activeStreams'),
      });
    } else if (isApiError(error, 503)) {
      this.fail({ kind: 'busy' });
    } else {
      this.fail({ kind: 'failed' });
    }
  }

  private fail(error: LiveError): void {
    this.engine?.stop();
    this.loadedTune = 0;
    this.shift.reset();
    this.set({ phase: 'error', error, lockOutdated: error.kind !== 'notPermitted' });
    // The session stays and may tune again; its heartbeat keeps it.
    if (this.sessionId) this.scheduleBeat(HEARTBEAT_MS);
  }
}
