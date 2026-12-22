import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Call, type Routes } from '@/test/api';
import { at, recording } from '@/test/recordings';
import type { LiveRecording } from './queries';
import type { LiveRecordingPlayback } from './recordingPlayback';
import { RUNNING_REFRESH_MS } from './RecordingPlayerPage';

// The playback of a TV recording (concept 32, 11 and 14.5; package 6 step B7): the library's
// player with the source «Aufnahme». Start, resume, progress and end go to the recordings'
// operations, never to those of the library; a running recording grows with a set clock.

const ID = '01JABCDEFGHJKMNPQRSTVWXYZ0';
const SESSION = '0123456789abcdef0123456789abcdef';
const PLAYLIST = `/live/recordings/sessions/${SESSION}/index.m3u8`;

// hls.js is mocked: jsdom has no MSE. The mock records how the player drives it.
const hlsMock = vi.hoisted(() => {
  type ErrorData = {
    type: string;
    details: string;
    fatal: boolean;
    response?: { code: number };
    networkDetails?: unknown;
  };
  /** What the player asked of hls.js, in order (startLoad after a report, W-1). */
  const log: string[] = [];
  const instances: {
    source?: string;
    config: unknown;
    emitError: (data: ErrorData) => void;
  }[] = [];
  class FakeHls {
    static Events = { ERROR: 'hlsError' };
    static ErrorTypes = { NETWORK_ERROR: 'networkError', MEDIA_ERROR: 'mediaError' };
    readonly record: (typeof instances)[number];
    private readonly handlers: ((event: string, data: ErrorData) => void)[] = [];
    constructor(config: unknown) {
      this.record = {
        config,
        emitError: (data) => this.handlers.forEach((handler) => handler('hlsError', data)),
      };
      instances.push(this.record);
    }
    on(event: string, handler: (event: string, data: ErrorData) => void) {
      if (event === 'hlsError') this.handlers.push(handler);
    }
    recoverMediaError() {}
    startLoad() {
      log.push('startLoad');
    }
    stopLoad() {
      log.push('stopLoad');
    }
    loadSource(source: string) {
      this.record.source = source;
      log.push('loadSource');
    }
    attachMedia() {}
    destroy() {}
  }
  return { instances, log, FakeHls };
});
vi.mock('hls.js/light', () => ({ default: hlsMock.FakeHls }));

const film = (patch: Partial<LiveRecording> = {}) =>
  recording(ID, {
    programme: { title: 'Nachtwache', start: at(-120), end: at(-60) },
    startedAt: at(-125),
    endedAt: at(-55),
    ...patch,
  });

const answer = (patch: Partial<LiveRecordingPlayback> = {}): LiveRecordingPlayback => ({
  form: 'conversion',
  sessionId: SESSION,
  playlistUrl: PLAYLIST,
  positionMs: 600_000,
  availableMs: 4_200_000,
  growing: false,
  ...patch,
});

function routes(
  shown: LiveRecording | (() => LiveRecording) = film(),
  started: Partial<LiveRecordingPlayback> = {},
): Routes {
  return {
    ...signedIn,
    [`GET /live/recordings/${ID}`]: () => json(typeof shown === 'function' ? shown() : shown),
    [`POST /live/recordings/${ID}/play`]: () => json(answer(started)),
    'POST /live/recordings/sessions/*/progress': () => new Response(null, { status: 204 }),
    'DELETE /live/recordings/sessions/*': () => new Response(null, { status: 204 }),
  };
}

/** jsdom has no media pipeline: model the element state the player reads. */
function stubMedia(duration = Number.NaN) {
  const state = { paused: true, ended: false, currentTime: 0, duration };
  vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockReturnValue('probably');
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockImplementation(function (
    this: HTMLMediaElement,
  ) {
    state.paused = false;
    this.dispatchEvent(new Event('play'));
    this.dispatchEvent(new Event('playing'));
    return Promise.resolve();
  });
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(function (
    this: HTMLMediaElement,
  ) {
    state.paused = true;
    this.dispatchEvent(new Event('pause'));
  });
  vi.spyOn(HTMLMediaElement.prototype, 'paused', 'get').mockImplementation(() => state.paused);
  vi.spyOn(HTMLMediaElement.prototype, 'ended', 'get').mockImplementation(() => state.ended);
  vi.spyOn(HTMLMediaElement.prototype, 'duration', 'get').mockImplementation(() => state.duration);
  vi.spyOn(HTMLMediaElement.prototype, 'currentTime', 'get').mockImplementation(
    () => state.currentTime,
  );
  vi.spyOn(HTMLMediaElement.prototype, 'currentTime', 'set').mockImplementation((value: number) => {
    state.currentTime = value;
  });
  return state;
}

async function videoOf(container: HTMLElement) {
  return waitFor(() => {
    const element = container.querySelector('video');
    if (!element) throw new Error('no video yet');
    return element;
  });
}

const seekSlider = (container: HTMLElement) => {
  const slider = container.querySelector('[data-player-seek] [role="slider"]');
  if (!slider) throw new Error('no seek bar');
  return slider;
};

const reports = (calls: Call[]) =>
  calls.filter((call) => call.path === `/live/recordings/sessions/${SESSION}/progress`);

describe('the playback of a recording', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    hlsMock.instances.length = 0;
    hlsMock.log.length = 0;
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('starts its own playback with the capabilities and resumes where the profile stopped', async () => {
    const media = stubMedia();
    const { calls } = mockApi(routes());
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    // jsdom's stub plays HLS natively: the element loads the playlist below the API base.
    expect(video).toHaveAttribute('src', `/api/v1${PLAYLIST}`);
    const start = calls.find((call) => call.path === `/live/recordings/${ID}/play`);
    expect(start?.method).toBe('POST');
    expect(start?.body).toMatchObject({ capabilities: { hls: 'native' } });
    // Nothing of the library's playback (rule 12: the recording is not a title).
    expect(calls.some((call) => call.path.startsWith('/items/'))).toBe(false);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    expect(media.currentTime).toBe(600);
    // The head names the recording.
    expect(await screen.findByRole('heading', { name: 'Nachtwache' })).toBeInTheDocument();
    expect(screen.queryByText('Laufende Aufnahme')).toBeNull();
  });

  it('starts at the beginning for «Von Beginn ansehen» and drops `at` from the address', async () => {
    const media = stubMedia();
    mockApi(routes());
    const { container, router } = renderApp(`/tv/recordings/${ID}/play?at=0`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    expect(media.currentTime).toBe(0);
    await waitFor(() => expect(router.state.location.search).toEqual({}));
  });

  it('reports its progress to the recording every 10 s and at a pause, and ends the session when left', async () => {
    stubMedia();
    const { calls } = mockApi(routes());
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    await waitFor(() => expect(reports(calls)).toHaveLength(1));
    expect(reports(calls)[0]?.body).toEqual({
      seq: 1,
      positionMs: 600_000,
      playedMs: expect.any(Number) as number,
      state: 'playing',
    });
    fireEvent.click(screen.getByRole('button', { name: 'Pause' }));
    await waitFor(() => expect(reports(calls)).toHaveLength(2));
    expect(reports(calls)[1]?.body).toMatchObject({ seq: 2, state: 'paused' });

    // Back: the player is left, the session ends (with keepalive, so a closed window ends it too).
    fireEvent.click(screen.getAllByRole('button', { name: 'Zurück' })[0]!);
    await waitFor(() =>
      expect(
        calls.find(
          (call) =>
            call.method === 'DELETE' && call.path === `/live/recordings/sessions/${SESSION}`,
        )?.keepalive,
      ).toBe(true),
    );
    expect(calls.some((call) => call.path.startsWith('/playback/sessions'))).toBe(false);
  });

  it('ends the session when the window closes', async () => {
    stubMedia();
    const { calls } = mockApi(routes());
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    await videoOf(container);
    act(() => {
      window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: false }));
    });
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.method === 'DELETE' && call.path === `/live/recordings/sessions/${SESSION}`,
        ),
      ).toBe(true),
    );
  });

  it('grows the timeline of a running recording with the clock and seeks only within what is recorded', async () => {
    const media = stubMedia();
    const running = film({
      state: 'recording',
      startedAt: at(-30),
      endedAt: undefined,
      end: at(30),
      windowEnd: at(35),
    });
    mockApi(routes(running, { growing: true, availableMs: 1_800_000, positionMs: 0 }));
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    expect(await screen.findByText('Laufende Aufnahme')).toBeInTheDocument();
    expect(
      screen.getByText(
        'Spulen geht bis zum bisher aufgezeichneten Ende. Es wird kein zusätzlicher Platz beim Anbieter belegt.',
      ),
    ).toBeInTheDocument();
    expect(seekSlider(container)).toHaveAttribute('aria-valuemax', '1800');
    // 30 s later 30 s more are recorded: the timeline reaches further.
    await act(() => vi.advanceTimersByTimeAsync(30_000));
    await waitFor(() => expect(seekSlider(container)).toHaveAttribute('aria-valuemax', '1830'));

    // «Zum aufgezeichneten Ende» seeks to the recorded end less the playlist's 10 s, never past it.
    // It fades out with the controls (H-4): a move of the pointer brings both back.
    const player = container.querySelector('[data-controls]');
    if (!player) throw new Error('no player');
    fireEvent.pointerMove(player);
    fireEvent.click(await screen.findByRole('button', { name: 'Zum aufgezeichneten Ende' }));
    expect(media.currentTime).toBeGreaterThanOrEqual(1819);
    expect(media.currentTime).toBeLessThanOrEqual(1821);
    // There the button goes: the picture is at the end of what is recorded.
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Zum aufgezeichneten Ende' })).toBeNull(),
    );
  });

  it('draws the planned length of a running recording with the rest dashed and seeks only in what is recorded (W-4)', async () => {
    const media = stubMedia();
    const running = film({
      state: 'recording',
      startedAt: at(-30),
      endedAt: undefined,
      end: at(30),
      windowEnd: at(35),
    });
    mockApi(routes(running, { growing: true, availableMs: 1_800_000, positionMs: 0 }));
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    // The note names when it ends.
    expect(await screen.findByText(/^Aufnahme endet um \d{1,2}:\d{2}$/)).toBeInTheDocument();
    const slider = seekSlider(container);
    // The bar spans the planned 65 minutes; the slider goes as far as what is recorded.
    expect(slider).toHaveAttribute('aria-valuemax', '1800');
    expect(slider.getAttribute('aria-valuetext')).toMatch(
      /^0:00:00 \/ 0:30:00 aufgezeichnet · 1:05:00 geplant$/,
    );
    expect(screen.getByText(/aufgezeichnet · 1:05:00 geplant/)).toBeInTheDocument();
    const rest = slider.querySelector<HTMLElement>('[data-unrecorded]');
    expect(rest?.style.left).toMatch(/^46\.1/);
    expect(slider.querySelector('[data-recorded-end]')).not.toBeNull();

    // A click into the dashed rest lands at the recorded end less the gap: 30 s later 1830 s are
    // recorded, the playlist names them up to 1820 s.
    await act(() => vi.advanceTimersByTimeAsync(30_000));
    vi.spyOn(slider, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 650, 10));
    (slider as HTMLElement).setPointerCapture = vi.fn();
    (slider as HTMLElement).releasePointerCapture = vi.fn();
    fireEvent.pointerDown(slider, { pointerId: 1, clientX: 600, pointerType: 'mouse' });
    fireEvent.pointerUp(slider, { pointerId: 1, clientX: 600, pointerType: 'mouse' });
    expect(media.currentTime).toBeGreaterThanOrEqual(1819);
    expect(media.currentTime).toBeLessThanOrEqual(1821);
    // The keyboard does the same: «9» (90 % of the planned length) goes to the recorded end less
    // the gap, as far as → can go.
    media.currentTime = 0;
    fireEvent.keyDown(slider, { key: '9' });
    expect(media.currentTime).toBeGreaterThanOrEqual(1819);
    expect(media.currentTime).toBeLessThanOrEqual(1821);
  });

  it('hides «Zum aufgezeichneten Ende» with the controls (H-4)', async () => {
    const media = stubMedia();
    const running = film({
      state: 'recording',
      startedAt: at(-30),
      endedAt: undefined,
      end: at(30),
      windowEnd: at(35),
    });
    mockApi(routes(running, { growing: true, availableMs: 1_800_000, positionMs: 0 }));
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    expect(
      await screen.findByRole('button', { name: 'Zum aufgezeichneten Ende' }),
    ).toBeInTheDocument();
    media.paused = false;
    act(() => {
      video.dispatchEvent(new Event('play'));
      video.dispatchEvent(new Event('playing'));
    });
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    await waitFor(() =>
      expect(container.querySelector('[data-controls]')).toHaveAttribute('data-controls', 'hidden'),
    );
    expect(screen.queryByRole('button', { name: 'Zum aufgezeichneten Ende' })).toBeNull();
  });

  it('stops growing once the recording ended', async () => {
    stubMedia();
    let current = film({
      state: 'recording',
      startedAt: at(-30),
      endedAt: undefined,
      end: at(30),
      windowEnd: at(35),
    });
    mockApi(routes(() => current, { growing: true, availableMs: 1_800_000, positionMs: 0 }));
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    await videoOf(container);
    expect(await screen.findByText('Laufende Aufnahme')).toBeInTheDocument();
    current = film({ state: 'cancelled', startedAt: current.startedAt, endedAt: at(0) });
    await act(() => vi.advanceTimersByTimeAsync(RUNNING_REFRESH_MS));
    await waitFor(() => expect(screen.queryByText('Laufende Aufnahme')).toBeNull());
  });

  it('says why a recording does not play (409) and leads back to its page', async () => {
    stubMedia();
    mockApi({
      ...routes(),
      [`POST /live/recordings/${ID}/play`]: () => problem(409, 'recording_not_playable'),
    });
    const { router } = renderApp(`/tv/recordings/${ID}/play`);
    expect(
      await screen.findByText('Diese Aufnahme lässt sich nicht abspielen.'),
    ).toBeInTheDocument();
    expect(document.querySelector('main')).toHaveAttribute(
      'data-error-code',
      'recording_not_playable',
    );
    const back = screen.getByRole('button', { name: 'Zurück' });
    expect(back).toHaveFocus();
    fireEvent.click(back);
    await waitFor(() => expect(router.state.location.pathname).toBe(`/tv/recordings/${ID}`));
  });

  it('says that a recording is not there (404)', async () => {
    stubMedia();
    mockApi({
      ...signedIn,
      [`GET /live/recordings/${ID}`]: () => problem(404, 'not_found'),
      [`POST /live/recordings/${ID}/play`]: () => problem(404, 'not_found'),
    });
    renderApp(`/tv/recordings/${ID}/play`);
    expect(
      await screen.findByText('Diese Aufnahme gibt es nicht oder nicht mehr.'),
    ).toBeInTheDocument();
  });

  it('shows the limits of the profile as the library does', async () => {
    stubMedia();
    mockApi({
      ...routes(),
      [`POST /live/recordings/${ID}/play`]: () =>
        problem(409, 'stream_limit_reached', { extensions: { maxStreams: 2, activeStreams: 2 } }),
    });
    renderApp(`/tv/recordings/${ID}/play`);
    expect(await screen.findByText('Zu viele gleichzeitige Streams')).toBeInTheDocument();
  });

  it('ends when the server ended the session: a report answers 404', async () => {
    stubMedia();
    mockApi({
      ...routes(),
      'POST /live/recordings/sessions/*/progress': () => problem(404, 'not_found'),
    });
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    await waitFor(() =>
      expect(screen.getByRole('main', { name: 'Videoplayer' })).toHaveAttribute(
        'data-ended-reason',
        'admin',
      ),
    );
    expect(screen.getByText('Wiedergabe beendet')).toBeInTheDocument();
  });

  it('ends at the daily limit: a report answers 403', async () => {
    stubMedia();
    mockApi({
      ...routes(),
      'POST /live/recordings/sessions/*/progress': () => problem(403, 'watch_limit_reached'),
    });
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    await waitFor(() =>
      expect(screen.getByRole('main', { name: 'Videoplayer' })).toHaveAttribute(
        'data-ended-reason',
        'limit',
      ),
    );
  });

  it('ends when the playlist of hls.js answers 404 (the session is gone)', async () => {
    vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockImplementation((type) =>
      type === 'application/vnd.apple.mpegurl' ? '' : 'probably',
    );
    vi.stubGlobal('MediaSource', { isTypeSupported: () => true });
    mockApi(routes());
    renderApp(`/tv/recordings/${ID}/play`);
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    const hls = hlsMock.instances[0]!;
    expect(hls.source).toBe(`/api/v1${PLAYLIST}`);
    act(() =>
      hls.emitError({ type: 'networkError', details: 'x', fatal: true, response: { code: 404 } }),
    );
    await waitFor(() =>
      expect(screen.getByRole('main', { name: 'Videoplayer' })).toHaveAttribute(
        'data-ended-reason',
        'admin',
      ),
    );
  });
});

/** hls.js instead of the element's own HLS (Chromium, Firefox): MSE present, no native HLS. */
function useHlsJs() {
  vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockImplementation((type) =>
    type === 'application/vnd.apple.mpegurl' ? '' : 'probably',
  );
  vi.stubGlobal('MediaSource', { isTypeSupported: () => true });
}

/** The XHR hls.js hands over with a failed segment: its body is the server's problem. */
const segmentXhr = (code: string) => ({
  status: 409,
  responseType: 'arraybuffer',
  response: new TextEncoder().encode(JSON.stringify({ status: 409, code })).buffer,
});

const fragmentError = (code: string) => ({
  type: 'networkError',
  details: 'fragLoadError',
  fatal: true,
  response: { code: 409 },
  networkDetails: segmentXhr(code),
});

// The duty to report (concept 32, 11.3 and 11.5; W-1 of the review of B7): without a report for
// 60 s the stream gives no piece (409 `progress_required`), after 2 minutes without any request the
// server ends the session. A paused or resumed recording must not run into either.
describe('the duty to report of a recording', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    hlsMock.instances.length = 0;
    hlsMock.log.length = 0;
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('keeps the session through a pause of more than 2 minutes with a report about every 30 s', async () => {
    stubMedia();
    const { calls } = mockApi(routes());
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Pause' }));
    await waitFor(() => expect(reports(calls)).toHaveLength(1));
    expect(reports(calls)[0]?.body).toMatchObject({ seq: 1, state: 'paused' });

    await act(() => vi.advanceTimersByTimeAsync(130_000));
    const paused = reports(calls).slice(1);
    // 130 s at most 40 s apart: at least three more, none of them with played time.
    expect(paused.length).toBeGreaterThanOrEqual(3);
    for (const report of paused) {
      expect(report.body).toMatchObject({ state: 'paused', playedMs: 0 });
    }
    // Never more than 40 s without a report (the server allows 60 s).
    expect(paused.length).toBeLessThanOrEqual(5);
    expect(screen.queryByText('Wiedergabe beendet')).toBeNull();
  });

  it('reports at once when it plays or seeks again and the last report is older than 30 s', async () => {
    stubMedia();
    const { calls } = mockApi(routes());
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Pause' }));
    await waitFor(() => expect(reports(calls)).toHaveLength(1));
    // The timer of 10 s looked 30 s after its start, a moment before the pause report was 30 s
    // old: 35 s after the pause nothing more has gone.
    await act(() => vi.advanceTimersByTimeAsync(35_000));
    expect(reports(calls)).toHaveLength(1);
    // Seeking with a report older than 30 s: reported at once, before a piece is asked for.
    act(() => {
      video.dispatchEvent(new Event('seeking'));
    });
    await waitFor(() => expect(reports(calls)).toHaveLength(2));
    expect(reports(calls)[1]?.body).toMatchObject({ seq: 2, state: 'paused', playedMs: 0 });

    // Playing again 31 s later: no timer reported meanwhile, the play reports at once.
    await act(() => vi.advanceTimersByTimeAsync(31_000));
    expect(reports(calls)).toHaveLength(2);
    fireEvent.click(screen.getByRole('button', { name: 'Abspielen' }));
    await waitFor(() => expect(reports(calls)).toHaveLength(3));
    expect(reports(calls)[2]?.body).toMatchObject({ seq: 3, state: 'playing' });
  });

  it('reports and loads on when a piece answers 409 `progress_required`, without a new session', async () => {
    stubMedia();
    useHlsJs();
    const { calls } = mockApi(routes());
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    await screen.findByRole('button', { name: 'Pause' });
    const reported = reports(calls).length;
    hlsMock.log.length = 0;

    act(() => hlsMock.instances[0]!.emitError(fragmentError('progress_required')));
    await waitFor(() => expect(hlsMock.log).toContain('startLoad'));
    // First the report, then the next piece.
    expect(reports(calls)).toHaveLength(reported + 1);
    expect(hlsMock.instances).toHaveLength(1);
    expect(calls.filter((call) => call.path === `/live/recordings/${ID}/play`)).toHaveLength(1);
    const region = screen.getByRole('main', { name: 'Videoplayer' });
    expect(region).not.toHaveAttribute('data-ended-reason');
    expect(screen.queryByText('Wiedergabe beendet')).toBeNull();
    expect(screen.queryByText('Diese Aufnahme lässt sich nicht abspielen.')).toBeNull();
    expect(screen.queryByText('Wiedergabe nicht möglich')).toBeNull();
  });

  it('starts the next piece only after the report was answered', async () => {
    stubMedia();
    useHlsJs();
    let answerReport: (() => void) | undefined;
    const { calls } = mockApi({
      ...routes(),
      'POST /live/recordings/sessions/*/progress': () =>
        new Promise<Response>((resolve) => {
          answerReport = () => resolve(new Response(null, { status: 204 }));
        }),
    });
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    await screen.findByRole('button', { name: 'Pause' });
    hlsMock.log.length = 0;
    act(() => hlsMock.instances[0]!.emitError(fragmentError('progress_required')));
    await waitFor(() => expect(reports(calls).length).toBeGreaterThan(0));
    expect(hlsMock.log).not.toContain('startLoad');
    await act(async () => {
      answerReport?.();
      await Promise.resolve();
    });
    await waitFor(() => expect(hlsMock.log).toContain('startLoad'));
  });

  it('takes a 409 `recording_not_playable` of a piece for a failure, not for a new source', async () => {
    stubMedia();
    useHlsJs();
    const { calls } = mockApi(routes());
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    await videoOf(container);
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    act(() => hlsMock.instances[0]!.emitError(fragmentError('recording_not_playable')));
    expect(await screen.findByText('Wiedergabe nicht möglich')).toBeInTheDocument();
    expect(calls.filter((call) => call.path === `/live/recordings/${ID}/play`)).toHaveLength(1);
    expect(hlsMock.instances).toHaveLength(1);
  });

  it('reports and reloads at the position when the element of native HLS fails on a piece', async () => {
    const media = stubMedia();
    const load = vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => undefined);
    const { calls } = mockApi({
      ...routes(),
      'GET /live/recordings/sessions/*/index.m3u8': () =>
        new Response('#EXTM3U\n#EXTINF:4.000,\nseg/0\n', { status: 200 }),
      'GET /live/recordings/sessions/*/seg/0': () => problem(409, 'progress_required'),
    });
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    await screen.findByRole('button', { name: 'Pause' });
    media.currentTime = 900;
    const reported = reports(calls).length;
    act(() => {
      video.dispatchEvent(new Event('error'));
    });
    await waitFor(() => expect(load).toHaveBeenCalledTimes(1));
    expect(reports(calls)).toHaveLength(reported + 1);
    // The reload comes back where the picture was, not at the start of the player.
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    expect(media.currentTime).toBe(900);
    expect(screen.queryByText('Wiedergabe nicht möglich')).toBeNull();
  });

  it('fails instead of reloading when the stream does not show the refusal for want of a report (H-d)', async () => {
    stubMedia();
    const load = vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => undefined);
    const { calls } = mockApi({
      ...routes(),
      'GET /live/recordings/sessions/*/index.m3u8': () =>
        new Response('#EXTM3U\n#EXTINF:4.000,\nseg/0\n', { status: 200 }),
      'GET /live/recordings/sessions/*/seg/0': () => new Response('x', { status: 206 }),
    });
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    await screen.findByRole('button', { name: 'Pause' });
    const reported = reports(calls).length;
    act(() => {
      video.dispatchEvent(new Event('error'));
    });
    // A decoding error is no refusal: no report, no reload, a failure.
    expect(await screen.findByText('Wiedergabe nicht möglich')).toBeInTheDocument();
    expect(load).not.toHaveBeenCalled();
    expect(reports(calls)).toHaveLength(reported);
  });

  it('touches no destroyed hls.js when the report answers after the player went (H-c)', async () => {
    stubMedia();
    useHlsJs();
    const answers: (() => void)[] = [];
    mockApi({
      ...routes(),
      'POST /live/recordings/sessions/*/progress': () =>
        new Promise<Response>((resolve) => {
          answers.push(() => resolve(new Response(null, { status: 204 })));
        }),
    });
    const { container, unmount } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    await screen.findByRole('button', { name: 'Pause' });
    hlsMock.log.length = 0;
    act(() => hlsMock.instances[0]!.emitError(fragmentError('progress_required')));
    await waitFor(() => expect(answers.length).toBeGreaterThan(0));
    unmount();
    await act(async () => {
      answers.forEach((answerReport) => answerReport());
      await vi.advanceTimersByTimeAsync(100);
    });
    expect(hlsMock.log).not.toContain('startLoad');
  });

  it('reports nothing more once the server ended the session (N-1)', async () => {
    stubMedia();
    const { calls } = mockApi({
      ...routes(),
      'POST /live/recordings/sessions/*/progress': () => problem(404, 'not_found'),
    });
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Pause' }));
    await waitFor(() =>
      expect(screen.getByRole('main', { name: 'Videoplayer' })).toHaveAttribute(
        'data-ended-reason',
        'admin',
      ),
    );
    const sent = reports(calls).length;
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(reports(calls)).toHaveLength(sent);
  });

  it('reports nothing more after the playback failed (N-1)', async () => {
    stubMedia();
    useHlsJs();
    const { calls } = mockApi(routes());
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    await screen.findByRole('button', { name: 'Pause' });
    act(() => hlsMock.instances[0]!.emitError(fragmentError('recording_not_playable')));
    expect(await screen.findByText('Wiedergabe nicht möglich')).toBeInTheDocument();
    const sent = reports(calls).length;
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(reports(calls)).toHaveLength(sent);
  });

  it('keeps quiet on pause, hiding, leaving the page and the player after the end (hint 16)', async () => {
    stubMedia();
    const { calls } = mockApi({
      ...routes(),
      'POST /live/recordings/sessions/*/progress': () => problem(404, 'not_found'),
    });
    const { container, unmount } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Pause' }));
    await waitFor(() =>
      expect(screen.getByRole('main', { name: 'Videoplayer' })).toHaveAttribute(
        'data-ended-reason',
        'admin',
      ),
    );
    const sent = reports(calls).length;
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    try {
      act(() => {
        video.dispatchEvent(new Event('play'));
        video.dispatchEvent(new Event('pause'));
        document.dispatchEvent(new Event('visibilitychange'));
        window.dispatchEvent(new Event('pagehide'));
      });
      await act(() => vi.advanceTimersByTimeAsync(100));
      expect(reports(calls)).toHaveLength(sent);
      unmount();
      await act(() => vi.advanceTimersByTimeAsync(100));
      expect(reports(calls)).toHaveLength(sent);
    } finally {
      visibility.mockRestore();
    }
  });

  it('keeps its stream when a refetch brings another title (no second load, same position)', async () => {
    const media = stubMedia();
    useHlsJs();
    let current = film({
      state: 'recording',
      startedAt: at(-30),
      endedAt: undefined,
      end: at(30),
      windowEnd: at(35),
    });
    mockApi(routes(() => current, { growing: true, availableMs: 1_800_000, positionMs: 0 }));
    const { container } = renderApp(`/tv/recordings/${ID}/play`);
    const video = await videoOf(container);
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    act(() => {
      video.dispatchEvent(new Event('loadedmetadata'));
    });
    media.currentTime = 120;
    // The match with the metadata services comes minutes after the start: another title.
    current = {
      ...current,
      metadata: { match: 'auto', title: 'Die Nachtwache (Film)' },
    };
    await act(() => vi.advanceTimersByTimeAsync(RUNNING_REFRESH_MS));
    await screen.findByRole('heading', { name: 'Die Nachtwache (Film)' });
    expect(hlsMock.instances).toHaveLength(1);
    expect(hlsMock.log.filter((entry) => entry === 'loadSource')).toHaveLength(1);
    expect(media.currentTime).toBe(120);
  });
});
