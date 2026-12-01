import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { masterPlaylist, segmentBytes, SEGMENT_MS } from './live-media';
import { liveRights, recording, SESSION, stubViewer, type Call } from './live-stubs';

// LS-10, the recording player (concept 28 stage 5, 14 section 3.10, AK-L-195 UI part) by keyboard
// (rule 8): a live session of kind `recording` played with the controls of the video player; the
// timeline spans the recording with the pre- and post-roll lighter and the gap hatched, 0–9 jump in
// per cent, ←/→ 10 s, Space pauses, the heartbeat carries the position for the own progress; the
// question where to start with an own position, no question and no progress for the recording of
// another profile (DR-21); a running recording grows and has «Zum aktuellen Stand»; a deleted one
// says so. The picture plays from a made-up stream (live-media.ts) whose wall-clock time starts at
// 20:13 (two minutes of pre-roll); P7 and P12 play the recordings of the real server.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

type Detail = components['schemas']['LiveRecording'];
type BeatBody = components['schemas']['LiveHeartbeatRequest'];

const at = (time: string) => Date.parse(`2026-11-28T${time}+01:00`);
const ID = '01JD0000000000000000000R07';
/** The list begins with the pre-roll; the programme 20:15–20:25, three minutes of post-roll. */
const LIST_START = at('20:13:00');
const CORE_START = at('20:15:00');
const CORE_END = at('20:25:00');
const LIST_END = at('20:28:00');
/** One minute is missing (the source was gone): no segments, a discontinuity after it. */
const GAP_FROM = at('20:19:00');
const GAP_TO = at('20:20:00');

const index = (date: number) => Math.floor((date - LIST_START) / SEGMENT_MS);

/** The media list of the recording: VOD when it is finished, else a list that grows. */
function recordingList(until: number, finished: boolean): string {
  const lines = [
    '#EXTM3U',
    '#EXT-X-VERSION:6',
    '#EXT-X-TARGETDURATION:2',
    '#EXT-X-MEDIA-SEQUENCE:0',
    finished ? '#EXT-X-PLAYLIST-TYPE:VOD' : '#EXT-X-PLAYLIST-TYPE:EVENT',
  ];
  let gapOpen = false;
  for (let i = 0; LIST_START + (i + 1) * SEGMENT_MS <= until; i++) {
    const start = LIST_START + i * SEGMENT_MS;
    if (start + SEGMENT_MS > GAP_FROM && start < GAP_TO) {
      gapOpen = true;
      continue;
    }
    if (gapOpen) {
      lines.push('#EXT-X-DISCONTINUITY');
      gapOpen = false;
    }
    lines.push(
      `#EXT-X-PROGRAM-DATE-TIME:${new Date(start).toISOString()}`,
      `#EXTINF:${(SEGMENT_MS / 1000).toFixed(3)},`,
      `segment-${i}.ts?lt=stub`,
    );
  }
  if (finished) lines.push('#EXT-X-ENDLIST');
  return `${lines.join('\n')}\n`;
}

const actions: Detail['actions'] = {
  play: true,
  resume: false,
  delete: true,
  stop: false,
  extend: false,
  edit: false,
  retention: true,
};

function detail(extra: Partial<Detail> = {}): Detail {
  return {
    ...recording(ID, 'Testsendung Alpha', CORE_START, CORE_END, {
      preMinutes: 2,
      postMinutes: 3,
      actions,
    }),
    gaps: [{ from: GAP_FROM, to: GAP_TO, reason: 'source_interrupted' }],
    tracks: {
      audio: [
        { index: 0, language: 'de', codec: 'aac' },
        { index: 1, language: 'en', codec: 'aac' },
      ],
    },
    ...extra,
  };
}

/** The server of one viewer and one recording. */
class Server {
  calls: Call[] = [];
  beats: BeatBody[] = [];
  creates = 0;
  outputs: unknown[] = [];
  /** The recording runs on: the list grows with the clock, the session says `recording_live`. */
  running = false;
  /** The recording was deleted: the session ends (410), a new one is not found. */
  deleted = false;
  private readonly began = Date.now();

  constructor(
    private readonly row: Detail,
    /** Seconds into the list where the server starts (the programme, or the own position). */
    private readonly startPosition = (CORE_START - LIST_START) / 1000,
  ) {}

  /** The newest picture of a running recording: five minutes after the programme began, on. */
  private get edge(): number {
    return this.running ? at('20:22:00') + (Date.now() - this.began) : LIST_END;
  }

  async start(page: Page): Promise<void> {
    await liveRights(page, { tv: true, recordings: true });
    this.calls = await stubViewer(page, async (method, path, url, body, route) => {
      if (method === 'GET' && path === `/recordings/${ID}`) {
        return this.deleted ? undefined : this.row;
      }
      if (method === 'POST' && path === '/sessions') {
        if (this.deleted) return undefined;
        expect(body).toMatchObject({ recordingId: ID });
        this.creates += 1;
        return {
          id: SESSION,
          kind: 'recording',
          tune: 1,
          playlistUrl: `/api/v1/live/play/${SESSION}/1/index.m3u8?lt=stub`,
          heartbeatSeconds: 10,
          state: this.running ? 'recording_live' : 'recording_done',
          startPosition: this.startPosition,
          decision: { path: 'original' },
          tracks: {
            audio: [
              { index: 0, language: 'de', codec: 'aac', channels: 2 },
              { index: 1, language: 'en', codec: 'aac', channels: 2 },
            ],
            subtitles: [],
            qualities: ['auto', 'original'],
          },
          recording: this.row,
        } satisfies components['schemas']['LiveSession'];
      }
      if (method === 'POST' && path === `/sessions/${SESSION}/heartbeat`) {
        if (this.deleted) {
          await route.fulfill({
            status: 410,
            contentType: 'application/problem+json',
            json: { type: 'about:blank', title: 'gone', status: 410, code: 'live_session_gone' },
          });
          return 'handled';
        }
        this.beats.push(body as BeatBody);
        return {
          state: this.running ? 'recording_live' : 'recording_done',
          expiresInSeconds: 60,
          liveEdge: this.edge,
        } satisfies components['schemas']['LiveHeartbeat'];
      }
      if (method === 'PUT' && path === `/sessions/${SESSION}/output`) {
        this.outputs.push(body);
        return undefined;
      }
      if (method === 'DELETE' && path === `/sessions/${SESSION}`) return 204;
      const play = /^\/play\/[^/]+\/\d+\/(.+)$/.exec(path)?.[1];
      if (play === 'index.m3u8' || play === 'list.m3u8') {
        if (this.deleted) return 404;
        await route.fulfill({
          contentType: 'application/vnd.apple.mpegurl',
          body: play === 'index.m3u8' ? masterPlaylist() : recordingList(this.edge, !this.running),
        });
        return 'handled';
      }
      const segment = Number(/^segment-(\d+)\.ts$/.exec(play ?? '')?.[1]);
      if (!this.deleted && Number.isInteger(segment) && segment <= index(this.edge)) {
        await route.fulfill({ contentType: 'video/mp2t', body: segmentBytes(segment) });
        return 'handled';
      }
      return undefined;
    });
  }
}

const slider = (page: Page) => page.getByRole('slider', { name: 'Wiedergabeposition' });
/** Seconds into the list, as the slider says it. */
const seconds = async (page: Page) => Number(await slider(page).getAttribute('aria-valuenow'));

async function open(page: Page, server: Server, query = ''): Promise<void> {
  await server.start(page);
  await page.goto(`/live/recordings/${ID}/play${query}`);
  // The title of the player (and of the question, where it asks).
  await expect(page.getByRole('heading', { name: 'Testsendung Alpha' }).first()).toBeVisible();
}

async function playing(page: Page): Promise<void> {
  await expect(page.getByTestId('recording-player')).toHaveAttribute('data-phase', 'playing');
  await expect
    .poll(() => page.locator('video').evaluate((video: HTMLVideoElement) => video.currentTime))
    .toBeGreaterThan(0);
}

test('LS-10: a finished recording by keyboard: the programme first, gaps, 0–9, ←/→, Space @keyboard', async ({
  page,
}) => {
  const server = new Server(detail());
  await open(page, server);
  await playing(page);
  // No question without an own position: it starts at the programme, after the pre-roll.
  expect(server.creates).toBe(1);
  await expect.poll(() => seconds(page)).toBeGreaterThanOrEqual(119);
  expect(await seconds(page)).toBeLessThan(135);
  // The whole recording, pre- and post-roll lighter, the gap hatched.
  await expect(
    page.getByText('Ganze Aufnahme · Vorlauf und Nachlauf heller · 1 Lücke schraffiert'),
  ).toBeVisible();
  await expect(page.locator('[data-gap]')).toHaveCount(1);
  await expect(page.locator('[data-segment="intro"]')).toHaveCount(1);
  await expect(page.locator('[data-segment="outro"]')).toHaveCount(1);
  // 468 segments of 1.92 s: 898.56 s from the first picture to the last.
  await expect(slider(page)).toHaveAttribute('aria-valuemax', '899');
  await expect(page.getByText(/Testkanal 1 · .*20:15–20:25 · Aufnahme/)).toBeVisible();

  // 5 jumps to half, → ten seconds on, ← back, Space pauses and plays.
  await page.keyboard.press('5');
  await expect.poll(() => seconds(page)).toBeGreaterThanOrEqual(445);
  const half = await seconds(page);
  expect(half).toBeLessThan(470);
  await page.keyboard.press('ArrowRight');
  await expect.poll(() => seconds(page)).toBeGreaterThanOrEqual(half + 9);
  await page.keyboard.press('Space');
  await expect
    .poll(() => page.locator('video').evaluate((v: HTMLVideoElement) => v.paused))
    .toBe(true);
  await page.keyboard.press('Space');
  await expect
    .poll(() => page.locator('video').evaluate((v: HTMLVideoElement) => v.paused))
    .toBe(false);

  // A jump into the gap lands on the first picture after it.
  await page.keyboard.press('4');
  await expect.poll(() => seconds(page)).toBeGreaterThanOrEqual((GAP_TO - LIST_START) / 1000 - 1);

  // The heartbeat names the place in the list and in time (the server keeps the own progress).
  await expect.poll(() => server.beats.length, { timeout: 15_000 }).toBeGreaterThan(0);
  expect(server.beats[0]).toMatchObject({ playing: true });
  expect(server.beats[0]?.positionMs).toBeGreaterThan(0);
  expect(server.beats[0]?.positionDateTime).toBeGreaterThan(LIST_START);

  // The buttons: no chapters, the subtitles say why, the sound has two tracks; Tab walks out.
  await page.mouse.move(400, 300);
  const chapter = page.getByRole('button', { name: 'Vorheriges Kapitel' });
  await expect(chapter).toHaveAttribute('aria-disabled', 'true');
  // The row of buttons is one Tab stop; →/← walk it.
  const subtitles = page.getByRole('button', { name: 'Untertitel' });
  await tabTo(page, page.getByRole('button', { name: /^(Abspielen|Anhalten|Pause)$/ }), 30);
  for (let i = 0; i < 12; i += 1) {
    if (await subtitles.evaluate((element) => element === document.activeElement)) break;
    await page.keyboard.press('ArrowRight');
  }
  await expectFocusOn(page, subtitles);
  await page.keyboard.press('Enter');
  await expect(
    page.getByText('Untertitel kommen mit einer späteren Fassung von Slouchcat.'),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: /^Ton: Deutsch/ })).toBeVisible();
  await expectNoFocusTrap(page);

  // Esc leaves the player; the session ends.
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/\/play/);
  await expect
    .poll(() =>
      server.calls.some((call) => call.method === 'DELETE' && call.url === `/sessions/${SESSION}`),
    )
    .toBe(true);
});

test('LS-10 asks where to start with an own position: «Weiter ab 5:00» or «Von vorne» @keyboard', async ({
  page,
}) => {
  const server = new Server(
    detail({
      actions: { ...actions, resume: true },
      progress: { positionMs: 300_000, watched: false },
    }),
    300,
  );
  await open(page, server);
  const question = page.getByRole('dialog', { name: 'Testsendung Alpha' });
  await expect(question).toBeVisible();
  await expect(question.getByText('Du hast diese Aufnahme angefangen.')).toBeVisible();
  // Nothing plays before the answer.
  expect(server.creates).toBe(0);
  const resume = question.getByRole('button', { name: 'Weiter ab 5:00' });
  await expectFocusOn(page, resume);
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, question.getByRole('button', { name: 'Von vorne' }));
  await page.keyboard.press('ArrowUp');
  await page.keyboard.press('Enter');
  await expect(question).toHaveCount(0);
  await playing(page);
  expect(server.creates).toBe(1);
  await expect.poll(() => seconds(page)).toBeGreaterThanOrEqual(299);

  // `from=start` answers the question in the address: the programme, no question.
  await page.goto(`/live/recordings/${ID}/play?from=start`);
  await expect(page.getByRole('dialog', { name: 'Testsendung Alpha' })).toHaveCount(0);
  await playing(page);
  await expect.poll(() => seconds(page)).toBeLessThan(140);
});

test('LS-10 for the primary profile on a profile’s recording: no question, no progress', async ({
  page,
}) => {
  const server = new Server(detail({ ownedByOtherProfile: { profileId: 7, profileName: 'Mia' } }));
  await open(page, server);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(
    page.getByText(/Aufnahme von Mia · Fortschritt wird nicht gespeichert/),
  ).toBeVisible();
  await playing(page);
});

test('LS-10: a running recording grows, «Zum aktuellen Stand»; deleted, it says so @keyboard', async ({
  page,
}) => {
  const server = new Server(
    detail({
      state: 'recording',
      end: CORE_END,
      gaps: [{ from: GAP_FROM, to: GAP_TO, reason: 'source_interrupted' }],
    }),
  );
  server.running = true;
  await open(page, server);
  await playing(page);
  await expect(page.getByText('Aufnahme läuft', { exact: true })).toBeVisible();
  const toEdge = page.getByRole('button', { name: 'Zum aktuellen Stand' });
  await expect(toEdge).toBeVisible();
  await resetFocus(page);
  await tabTo(page, toEdge, 30);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect.poll(() => seconds(page)).toBeGreaterThan((at('20:22:00') - LIST_START) / 1000 - 20);

  // The recording is deleted: the session ends, a new one is not found.
  server.deleted = true;
  await expect(page.getByTestId('recording-error')).toContainText(
    'Diese Aufnahme gibt es nicht mehr.',
    { timeout: 25_000 },
  );
  await expect(page.getByRole('link', { name: 'Zu meinen Aufnahmen' })).toBeVisible();
});

test('LS-10: a recording without its files does not play and says why @keyboard', async ({
  page,
}) => {
  const server = new Server(detail({ filesMissing: true, actions: { ...actions, play: false } }));
  await server.start(page);
  await page.goto(`/live/recordings/${ID}/play`);
  await expect(
    page.getByText(
      'Die Dateien dieser Aufnahme fehlen auf dem Server. Sie lässt sich nicht abspielen.',
    ),
  ).toBeVisible();
  await expectFocusOn(page, page.getByRole('button', { name: 'Zurück' }));
  expect(server.creates).toBe(0);
});

// ---- Corrections after the design review of stage 5 (review-5-design-web) --------------------

test('LS-10 offers the third start «Ab Aufnahmebeginn (mit Vorlauf)» (M7) @keyboard', async ({
  page,
}) => {
  const server = new Server(
    detail({
      actions: { ...actions, resume: true },
      progress: { positionMs: 300_000, watched: false },
    }),
    300,
  );
  await open(page, server);
  const question = page.getByRole('dialog', { name: 'Testsendung Alpha' });
  await expect(question.getByRole('button')).toHaveText([
    'Weiter ab 5:00',
    'Von vorne',
    'Ab Aufnahmebeginn (mit Vorlauf)',
    'Abbrechen',
  ]);
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(
    page,
    question.getByRole('button', { name: 'Ab Aufnahmebeginn (mit Vorlauf)' }),
  );
  await page.keyboard.press('Enter');
  await playing(page);
  // From the first picture of the list, before the programme (its two minutes of pre-roll).
  await expect.poll(() => seconds(page)).toBeLessThan(30);
});

test('LS-10 on a phone: the line above the timeline names the gap (N1)', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const server = new Server(detail());
  await open(page, server);
  await playing(page);
  await page.mouse.move(100, 300);
  const line = page.getByText('1 Lücke schraffiert', { exact: true });
  await expect(line).toBeVisible();
  expect(await line.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
});

test('LS-10 at 768 px: the line of a running recording fits (N1)', async ({ page }) => {
  await page.setViewportSize({ width: 768, height: 1024 });
  const server = new Server(detail({ state: 'recording' }));
  server.running = true;
  await open(page, server);
  await playing(page);
  await page.mouse.move(100, 300);
  // The chip says it runs; the line names the parts, whole.
  const line = page.getByText('Vorlauf und Nachlauf heller · 1 Lücke schraffiert', { exact: true });
  await expect(line).toBeVisible();
  expect(await line.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
});
