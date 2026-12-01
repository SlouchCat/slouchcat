import type { components } from '@slouchcat/api-client';
import { api, isApiError, request } from '@/api/client';
import { problemExtension } from '@/api/errors';
import { HEARTBEAT_MS, STARTING_POLL_MS, startErrorKind, type LiveSession } from './controller';
import type { LiveEngine, LiveEngineEvents, LiveTimeline } from './engine';

// The playback of a recording (concept 28 stage 5, LS-10, 11 6, contract 1.52.0): a live session of
// kind `recording` (`createLiveSession` with `recordingId`), played by the engine of the live player
// with the time shift's rules (no jump to an edge by itself, positions in wall-clock time from
// `EXT-X-PROGRAM-DATE-TIME`, so a gap of the recording is a jump in time and not in the list). A
// finished recording is a complete list, a running one grows (`recording_live`). The heartbeat every
// 10 s carries the position (`positionMs` in the list on the direct path, the program date-time
// always): the server stores the progress of the owning profile from it, never for the primary
// profile on another profile's recording (DR-21). A jump the loaded list cannot play (a converted
// session lists only what its conversion made) is `seekLiveSession` and the list is loaded again.
// Deleting the recording or replacing the PIN ends the session (410): it opens once more, and the
// server's answer (404, 403 `profile_required`) says why it cannot. Plain TypeScript, like the
// controller of the live player, so a test drives it with a fake server and a fake engine.

type PlaybackCapabilities = components['schemas']['PlaybackCapabilities'];
type LiveHeartbeat = components['schemas']['LiveHeartbeat'];
type LiveOutputRequest = components['schemas']['LiveOutputRequest'];

/** What the playback asks the server; the page passes the real client, a test a fake. */
export interface RecordingApi {
  create(recordingId: string, capabilities: PlaybackCapabilities): Promise<LiveSession>;
  heartbeat(
    sessionId: string,
    body: { playing: boolean; positionMs?: number; positionDateTime?: number },
  ): Promise<LiveHeartbeat>;
  seek(sessionId: string, positionDateTime: number): Promise<LiveSession>;
  output(sessionId: string, output: LiveOutputRequest): Promise<LiveSession>;
  end(sessionId: string): void;
}

/** The session calls of a recording (contract 1.52.0). */
export const recordingApi: RecordingApi = {
  create: (recordingId, capabilities) =>
    request(api.POST('/live/sessions', { body: { recordingId, capabilities } })),
  heartbeat: (sessionId, body) =>
    request(
      api.POST('/live/sessions/{sessionId}/heartbeat', { params: { path: { sessionId } }, body }),
    ),
  seek: (sessionId, positionDateTime) =>
    request(
      api.POST('/live/sessions/{sessionId}/seek', {
        params: { path: { sessionId } },
        body: { positionDateTime },
      }),
    ),
  output: (sessionId, output) =>
    request(
      api.PUT('/live/sessions/{sessionId}/output', {
        params: { path: { sessionId } },
        body: output,
      }),
    ),
  end: (sessionId) =>
    void api
      .DELETE('/live/sessions/{sessionId}', { params: { path: { sessionId } }, keepalive: true })
      .then(
        () => undefined,
        () => undefined,
      ),
};

/** The error pictures of the recording player (14 sections 3.10 and 4.12). */
export type RecordingErrorKind =
  /** The recording is gone (deleted, or not visible any more): 404. */
  | 'gone'
  /** The browser cannot decode it. */
  | 'notPlayable'
  /** It plays here only converted, and the conversion is off on this server (Z-19). */
  | 'transcodeOff'
  | 'busy'
  | 'watchLimit'
  | 'streamLimit'
  /** 403 `profile_required`: the choice of the profile ended (a replaced PIN). */
  | 'profileRequired'
  /** The browser plays no HLS at all. */
  | 'unsupported'
  | 'failed';

export interface RecordingError {
  kind: RecordingErrorKind;
  limit?: number;
}

export interface RecordingSnapshot {
  phase: 'starting' | 'playing' | 'error';
  session?: LiveSession;
  error?: RecordingError;
  /** The recording runs on: its list grows («Zum aktuellen Stand»). */
  growing: boolean;
  /** The newest segment the server has, Unix ms (heartbeat `liveEdge`). */
  edge?: number;
  /** A jump of a converted session is on its way to this time, Unix ms. */
  seeking?: number;
  playing: boolean;
}

/** Where playback begins: the server's place (own progress or the programme), a time, the list start. */
export type RecordingStart = { kind: 'server' } | { kind: 'at'; date: number };

export interface RecordingPlaybackOptions {
  api: RecordingApi;
  capabilities: () => PlaybackCapabilities;
  engine: (video: HTMLVideoElement, events: LiveEngineEvents) => Promise<LiveEngine | null>;
  url: (path: string) => string;
}

/** Jumps closer together than this are one (as the time shift's). */
const JUMP_SETTLE_MS = 500;
/** Without `Retry-After` a jump the server called too fast waits this long. */
const JUMP_RETRY_MS = 5_000;
/** «Zum aktuellen Stand» lands this far before the newest picture, so it has something to play. */
const EDGE_MARGIN_MS = 3_000;

const plays = (state: LiveSession['state']) =>
  state !== 'starting' && state !== 'start_failed' && state !== 'reconnecting';

export class RecordingPlayback {
  private snapshot: RecordingSnapshot = { phase: 'starting', growing: false, playing: true };
  private readonly listeners = new Set<() => void>();
  private engine: LiveEngine | null = null;
  private video: HTMLVideoElement | null = null;
  private sessionId: string | null = null;
  private loadedUrl = '';
  private loaded = false;
  private beatTimer: number | undefined;
  private jumpTimer: number | undefined;
  private destroyed = false;
  private reopened = false;
  private start: RecordingStart;

  constructor(
    private readonly recordingId: string,
    private readonly opts: RecordingPlaybackOptions,
    start: RecordingStart,
  ) {
    this.start = start;
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  getSnapshot = () => this.snapshot;

  private set(patch: Partial<RecordingSnapshot>) {
    this.snapshot = { ...this.snapshot, ...patch };
    for (const listener of this.listeners) listener();
  }

  /** The video element: the one engine plays into it. */
  attach(video: HTMLVideoElement | null): void {
    if (!video || video === this.video) return;
    this.video = video;
    void this.opts
      .engine(video, {
        onNetworkError: () => this.scheduleBeat(0),
        onMediaError: () => this.fail({ kind: 'notPlayable' }),
      })
      .then((engine) => {
        if (this.destroyed) {
          engine?.destroy();
          return;
        }
        if (!engine) {
          this.fail({ kind: 'unsupported' });
          return;
        }
        this.engine = engine;
        this.loadIfReady();
      });
  }

  /** Opens the session; a second call does nothing. */
  begin(): void {
    if (this.sessionId || this.destroyed) return;
    void this.open();
  }

  /** Where playback is in wall-clock time, with the list's ends; null before the first picture. */
  timeline(): LiveTimeline | null {
    return this.engine?.timeline() ?? null;
  }

  /** The position in the list in milliseconds (the server's `positionMs`). */
  private listPosition(): number | undefined {
    const at = this.video?.currentTime;
    return at === undefined || Number.isNaN(at) ? undefined : Math.max(0, Math.round(at * 1000));
  }

  private get converted(): boolean {
    const path = this.snapshot.session?.decision.path;
    return path !== undefined && path !== 'original';
  }

  /** Plays from a wall-clock time; a converted session asks the server and loads its list again. */
  seekTo(date: number): void {
    const line = this.timeline();
    const target = line ? Math.min(Math.max(date, line.start), line.end) : date;
    if (this.snapshot.seeking === undefined && this.engine?.seekTo(target)) return;
    if (!this.converted) return;
    this.set({ seeking: target });
    window.clearTimeout(this.jumpTimer);
    this.jumpTimer = window.setTimeout(() => void this.jump(), JUMP_SETTLE_MS);
  }

  /** «Zum aktuellen Stand» of a running recording (the pattern of «Zurück zu Live»). */
  toEdge(): void {
    if (!this.converted) {
      this.engine?.toLive();
      void this.video?.play().catch(() => undefined);
      return;
    }
    const edge = this.snapshot.edge ?? this.timeline()?.end;
    if (edge !== undefined) this.seekTo(edge - EDGE_MARGIN_MS);
  }

  onPlay(): void {
    if (!this.snapshot.playing) this.set({ playing: true });
  }

  onPause(): void {
    if (this.snapshot.playing) this.set({ playing: false });
  }

  /** The sound track of the session: the server decides the path anew from the place. */
  async output(output: LiveOutputRequest): Promise<void> {
    if (!this.sessionId) return;
    const at = this.timeline()?.position;
    try {
      const session = await this.opts.api.output(this.sessionId, output);
      if (this.destroyed) return;
      this.loaded = false;
      this.start = at === undefined ? { kind: 'server' } : { kind: 'at', date: at };
      this.accept(session);
    } catch (error) {
      this.problem(error);
    }
  }

  destroy(): void {
    this.destroyed = true;
    window.clearTimeout(this.beatTimer);
    window.clearTimeout(this.jumpTimer);
    this.engine?.destroy();
    this.engine = null;
    if (this.sessionId) this.opts.api.end(this.sessionId);
    this.sessionId = null;
    this.listeners.clear();
  }

  private async open(): Promise<void> {
    try {
      const session = await this.opts.api.create(this.recordingId, this.opts.capabilities());
      if (this.destroyed) {
        this.opts.api.end(session.id);
        return;
      }
      this.sessionId = session.id;
      this.loaded = false;
      this.accept(session);
    } catch (error) {
      if (!this.destroyed) this.problem(error);
    }
  }

  private accept(session: LiveSession): void {
    this.set({
      session,
      seeking: undefined,
      growing: session.state === 'recording_live' ? true : this.snapshot.growing,
    });
    this.apply(session.state, session.startError?.code);
  }

  private apply(state: LiveSession['state'], code?: string): void {
    window.clearTimeout(this.beatTimer);
    if (state === 'start_failed') {
      this.fail({ kind: this.startKind(code) });
      return;
    }
    if (plays(state)) this.loadIfReady();
    this.scheduleBeat(state === 'starting' ? STARTING_POLL_MS : HEARTBEAT_MS);
  }

  private startKind(code: string | undefined): RecordingErrorKind {
    const kind = startErrorKind(code ?? '', this.snapshot.session);
    return kind === 'transcodeOff' || kind === 'busy' ? kind : 'failed';
  }

  /** Loads the list once the session plays and the engine is there. */
  private loadIfReady(): void {
    const session = this.snapshot.session;
    if (!this.engine || !session || this.loaded || !plays(session.state)) return;
    this.loaded = true;
    this.loadedUrl = session.playlistUrl;
    const start = this.start;
    // Only the first load of a session goes to the chosen place; later ones go where the server says.
    this.start = { kind: 'server' };
    if (start.kind === 'at' && !this.converted) {
      this.engine.load(this.opts.url(session.playlistUrl), undefined, {
        timeShift: true,
        at: start.date,
      });
    } else if (start.kind === 'at') {
      // A converted list starts where its conversion starts: the server jumps there first.
      this.loaded = false;
      this.set({ seeking: start.date });
      void this.jump();
      return;
    } else {
      this.engine.load(this.opts.url(session.playlistUrl), session.startPosition, {
        timeShift: true,
      });
    }
    this.set({ phase: 'playing', error: undefined });
  }

  private async jump(): Promise<void> {
    const date = this.snapshot.seeking;
    if (date === undefined || !this.sessionId) return;
    try {
      const session = await this.opts.api.seek(this.sessionId, Math.round(date));
      if (this.destroyed) return;
      this.loaded = false;
      this.start = { kind: 'server' };
      this.accept(session);
    } catch (error) {
      if (this.destroyed) return;
      if (isApiError(error, 429)) {
        this.jumpTimer = window.setTimeout(
          () => void this.jump(),
          error.retryAfterMs ?? JUMP_RETRY_MS,
        );
        return;
      }
      this.set({ seeking: undefined });
      if (isApiError(error, 410) || isApiError(error, 404)) this.scheduleBeat(0);
    }
  }

  private scheduleBeat(ms: number): void {
    window.clearTimeout(this.beatTimer);
    this.beatTimer = window.setTimeout(() => void this.beat(), ms);
  }

  private async beat(): Promise<void> {
    if (this.destroyed || !this.sessionId || this.snapshot.phase === 'error') return;
    const id = this.sessionId;
    const at = this.timeline()?.position;
    try {
      const beat = await this.opts.api.heartbeat(id, {
        playing: this.snapshot.playing,
        // The place in the list counts only on the direct path; the time always.
        ...(!this.converted && this.listPosition() !== undefined
          ? { positionMs: this.listPosition() }
          : {}),
        ...(at !== undefined && { positionDateTime: Math.round(at) }),
      });
      if (this.destroyed || id !== this.sessionId) return;
      this.reopened = false;
      this.set({
        growing: beat.state === 'recording_live',
        ...(beat.liveEdge !== undefined && { edge: beat.liveEdge }),
      });
      const session = this.snapshot.session;
      if (beat.playlistUrl && session && beat.playlistUrl !== this.loadedUrl && this.loaded) {
        // A new token after 11 hours (T-29): the same list with the new one.
        this.loadedUrl = beat.playlistUrl;
        this.set({ session: { ...session, playlistUrl: beat.playlistUrl } });
        this.engine?.swap(this.opts.url(beat.playlistUrl));
      }
      if (session && plays(beat.state) && !plays(session.state)) {
        this.set({ session: { ...session, state: beat.state } });
      }
      this.apply(beat.state, beat.startError?.code);
    } catch (error) {
      if (this.destroyed) return;
      if (isApiError(error, 410) || isApiError(error, 404)) {
        this.reopen();
        return;
      }
      if (isApiError(error, 403)) {
        this.problem(error);
        return;
      }
      this.scheduleBeat(
        isApiError(error, 429) ? (error.retryAfterMs ?? STARTING_POLL_MS) : HEARTBEAT_MS,
      );
    }
  }

  /**
   * The session ended on the server: once it opens again at the place, and the server says whether
   * the recording is still there (404 after a deletion) and the profile still chosen (403).
   */
  private reopen(): void {
    this.sessionId = null;
    if (this.reopened) {
      this.fail({ kind: 'gone' });
      return;
    }
    this.reopened = true;
    const at = this.timeline()?.position;
    this.engine?.stop();
    this.loaded = false;
    this.start = at === undefined ? { kind: 'server' } : { kind: 'at', date: at };
    void this.open();
  }

  private problem(error: unknown): void {
    if (isApiError(error, 403) && error.code === 'profile_required') {
      this.fail({ kind: 'profileRequired' });
    } else if (isApiError(error, 404) || isApiError(error, 410)) {
      this.fail({ kind: 'gone' });
    } else if (isApiError(error, 403) && error.code === 'watch_limit_reached') {
      this.fail({ kind: 'watchLimit', limit: problemExtension(error, 'limitMinutes') });
    } else if (isApiError(error, 409) && error.code === 'stream_limit_reached') {
      this.fail({ kind: 'streamLimit', limit: problemExtension(error, 'maxStreams') });
    } else if (isApiError(error, 503)) {
      this.fail({ kind: 'busy' });
    } else {
      this.fail({ kind: 'failed' });
    }
  }

  private fail(error: RecordingError): void {
    window.clearTimeout(this.beatTimer);
    this.engine?.stop();
    this.loaded = false;
    this.set({ phase: 'error', error, seeking: undefined });
  }
}
