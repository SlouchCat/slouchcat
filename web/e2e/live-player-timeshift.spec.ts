import type { Locator, Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { contrastsIn, PICTURES, showPicture, type Part } from './contrast';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { masterPlaylist, mediaPlaylist, segmentBytes, SEGMENT_MS } from './live-media';
import {
  channel,
  channelPage,
  dayProgramme,
  facets,
  guidePage,
  liveRight,
  liveSession,
  MINUTE,
  programme,
  SESSION,
  stubViewer,
  type Call,
  type StubProgramme,
} from './live-stubs';

// LS-07 in stage 4 «Persönliches Timeshift» (concept 28, 14 sections 4.6 to 4.8 and 5.10, contract
// 1.51.0) by keyboard (rule 8) in Chromium and Firefox: the time shift bar as a slider with a
// spoken position, pause, −10/+10, ±60, «Zurück zu Live», the edges of the window, why there is no
// time shift (AK-L-192, AK-L-125: 0 elements), the question before a switch (LD-10) and the jump of
// a converted session (W-1). The picture plays from a made-up stream (live-media.ts) whose
// wall-clock time starts at 20:41; the session buffer of the real server is tested by P9.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

type LiveSession = components['schemas']['LiveSession'];
type LiveHeartbeat = components['schemas']['LiveHeartbeat'];
type Problem = components['schemas']['Problem'];
type BeatBody = components['schemas']['LiveHeartbeatRequest'];
type SeekBody = components['schemas']['LiveSeekRequest'];

const at = (time: string) => Date.parse(`2026-11-28T${time}+01:00`);
/** Live when the test starts, and when channel 2 was tuned in: the window is 38 minutes long. */
const NOW = at('20:41:10');
const TUNED = at('20:03:10');
/** The player starts this many segments before the end of the list. */
const START_SEGMENTS = 3;

const film = programme(2, 'Der lange Beispielfilm', at('19:30:00'), at('20:10:00'));
const show = programme(2, 'Beispielshow', at('20:10:00'), at('22:00:00'));
const news = programme(2, 'Spätnachrichten', at('22:00:00'), at('22:15:00'));
const channels = [
  channel(1),
  channel(2, { hasEpg: true, now: show, next: news }),
  channel(3),
  channel(11),
];

interface Options {
  session?: Partial<LiveSession>;
  /** A converted session lists only what its conversion made since this time. */
  converted?: boolean;
  schedule?: readonly StubProgramme[];
}

/** The server of one viewer: his session, his buffer and what the player asked. */
class Server {
  calls: Call[] = [];
  tunes: number[] = [];
  beats: BeatBody[] = [];
  seeks: number[] = [];
  /** The rewind limit; a test moves it on. */
  windowStart = TUNED;
  notices: LiveHeartbeat['notices'] = [];
  buffer = true;
  /** The next jump is answered «too fast» once. */
  tooFast = false;
  /** The lists wait for this: until then a tune brings no picture. */
  listsAfter: Promise<void> = Promise.resolve();
  private tune = 0;
  private readonly began = Date.now();
  /** A converted session: its list begins here, and it made this many lists before. */
  private madeFrom = NOW - 20_000;
  private generation = 0;

  constructor(private readonly options: Options) {}

  get live(): number {
    return NOW + (Date.now() - this.began);
  }

  private segmentAt(date: number): number {
    return Math.floor((date - TUNED) / SEGMENT_MS);
  }

  private get run() {
    const last = this.segmentAt(this.live) - 1;
    if (this.options.converted) return { first: this.segmentAt(this.madeFrom), last };
    return {
      first: this.buffer ? Math.ceil((this.windowStart - TUNED) / SEGMENT_MS) : last - 2,
      last,
    };
  }

  session(channelId: number, startPosition?: number): LiveSession {
    const { first, last } = this.run;
    return {
      ...liveSession(
        channels.find((entry) => entry.id === channelId)!,
        this.tune,
        {
          startPosition: startPosition ?? ((last - first + 1 - START_SEGMENTS) * SEGMENT_MS) / 1000,
          timeshift: { enabled: true, maxMinutes: 60, windowStart: this.windowStart },
          actions: { pause: true },
          ...(this.options.converted && {
            decision: { path: 'video_transcode', reason: 'video_codec' },
          }),
          ...this.options.session,
        } satisfies Partial<LiveSession>,
      ),
    } as LiveSession;
  }

  private heartbeat(): LiveHeartbeat {
    return {
      state: 'live',
      expiresInSeconds: 60,
      liveEdge: this.live,
      ...(this.buffer && !this.options.session?.timeshift && { windowStart: this.windowStart }),
      notices: this.notices,
    };
  }

  async start(page: Page): Promise<void> {
    await liveRight(page, true);
    this.calls = await stubViewer(page, async (method, path, url, body, route) => {
      if (method === 'GET' && path === '/channels') return channelPage(channels, url);
      if (method === 'GET' && path === '/channels/facets') return facets(channels);
      const one = /^\/channels\/(\d+)$/.exec(path);
      if (method === 'GET' && one) return channels.find((entry) => entry.id === Number(one[1]));
      if (method === 'GET' && path === '/guide') return guidePage(channels, new Map(), url);
      const day = /^\/channels\/(\d+)\/programmes$/.exec(path);
      if (method === 'GET' && day) {
        const of = channels.find((entry) => entry.id === Number(day[1]))!;
        const schedule = new Map([[2, this.options.schedule ?? [film, show, news]]]);
        return dayProgramme(of, schedule, url.searchParams.get('day') ?? '', at('00:00:00'));
      }
      if (method === 'POST' && (path === '/sessions' || path === `/sessions/${SESSION}/tune`)) {
        const { channelId } = body as { channelId: number };
        this.tunes.push(channelId);
        this.tune += 1;
        return this.session(channelId);
      }
      if (method === 'POST' && path === `/sessions/${SESSION}/heartbeat`) {
        this.beats.push(body ?? {});
        return this.heartbeat();
      }
      if (method === 'POST' && path === `/sessions/${SESSION}/seek`) {
        if (this.tooFast) {
          this.tooFast = false;
          await route.fulfill({
            status: 429,
            headers: { 'Retry-After': '1' },
            contentType: 'application/problem+json',
            json: {
              type: 'about:blank',
              title: 'too fast',
              status: 429,
              code: 'live_too_fast',
            } satisfies Problem,
          });
          return 'handled';
        }
        const { positionDateTime } = body as SeekBody;
        this.seeks.push(positionDateTime);
        this.madeFrom = Math.min(positionDateTime, this.live - 3 * SEGMENT_MS);
        this.generation += 1;
        const inside = (positionDateTime - TUNED) % SEGMENT_MS;
        return this.session(this.tunes.at(-1)!, Math.max(0.1, inside / 1000));
      }
      if (method === 'DELETE' && path === `/sessions/${SESSION}`) return 204;
      const play = /^\/play\/[^/]+\/\d+\/(.+)$/.exec(path)?.[1];
      if (play === 'index.m3u8' || play === 'list.m3u8') {
        await this.listsAfter;
        await route.fulfill({
          contentType: 'application/vnd.apple.mpegurl',
          body:
            play === 'index.m3u8'
              ? masterPlaylist()
              : mediaPlaylist(this.run, TUNED, this.generation),
        });
        return 'handled';
      }
      const segment = Number(/^segment-(\d+)\.ts$/.exec(play ?? '')?.[1]);
      // A segment that fell out of the window is 404, as the server answers it.
      if (segment >= this.run.first && segment <= this.run.last) {
        await route.fulfill({ contentType: 'video/mp2t', body: segmentBytes(segment) });
        return 'handled';
      }
      return undefined;
    });
  }
}

interface Player {
  server: Server;
  bar: Locator;
  pill: Locator;
}

/** Opens channel 2 and waits until its picture plays. */
async function open(page: Page, options: Options = {}): Promise<Player> {
  const server = new Server(options);
  await server.start(page);
  await page.goto('/live/watch/2');
  await expect(page.getByRole('heading', { level: 1, name: '2 Testkanal 2' })).toBeVisible();
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  return {
    server,
    bar: page.getByRole('slider', { name: 'Zeitversatz' }),
    pill: page.locator('[data-live-pill]').getByRole('button'),
  };
}

/**
 * The rule label-content-name-mismatch of axe (WCAG 2.5.3): the spoken name of a control begins
 * with the words it shows.
 */
async function expectNameStartsWithText(control: Locator): Promise<void> {
  const shown = (await control.innerText()).replace(/\s+/g, ' ').trim();
  expect(shown.length).toBeGreaterThan(0);
  expect((await control.getAttribute('aria-label')) ?? '').toMatch(
    new RegExp(`^${shown.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`),
  );
}

type Box = { x: number; y: number; width: number; height: number };
const overlaps = (a: Box, b: Box) =>
  a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;

/** No two of what is visible lie on each other (14 4.5, WCAG 2.4.11). */
async function expectApart(parts: Record<string, Locator>): Promise<void> {
  const boxes: [string, Box][] = [];
  for (const [name, locator] of Object.entries(parts)) {
    if (!(await locator.isVisible())) continue;
    const box = await locator.boundingBox();
    if (box) boxes.push([name, box]);
  }
  const clashes = boxes.flatMap(([name, box], index) =>
    boxes
      .slice(index + 1)
      .filter(([, other]) => overlaps(box, other))
      .map(([other]) => `${name} × ${other}`),
  );
  expect(clashes).toEqual([]);
}

const paused = (page: Page) =>
  page.locator('video').evaluate((video: HTMLVideoElement) => video.paused);

/** Seconds behind live, from what the pill speaks («1 Minute 10 Sekunden zeitversetzt, …»). */
async function behind(pill: Locator): Promise<number> {
  const name = (await pill.getAttribute('aria-label')) ?? '';
  const part = (pattern: RegExp) => Number(pattern.exec(name)?.[1] ?? 0);
  return part(/(\d+) Minuten?/) * 60 + part(/(\d+) Sekunden?/);
}

/** The distance as asked, give or take what the picture needs to land there. */
async function expectBehind(pill: Locator, seconds: number): Promise<void> {
  await expect.poll(async () => Math.abs((await behind(pill)) - seconds)).toBeLessThanOrEqual(3);
}

test('pause, the time shift bar and back to live by keyboard @keyboard', async ({ page }) => {
  const { server, bar, pill } = await open(page);
  // At live: the pill is no button, the bar speaks the time and its limits.
  await expect(page.getByRole('img', { name: 'Live' })).toBeVisible();
  await expect(bar).toHaveAttribute('aria-valuetext', '20:41, live');
  expect(Number(await bar.getAttribute('aria-valuemax'))).toBeGreaterThan(37 * 60);
  await expect(page.getByText('seit 20:03', { exact: true })).toBeVisible();
  await expect(page.getByText('Live 20:41', { exact: true })).toBeVisible();
  const words = page.locator('[data-live-seek-bar]');
  await expect(words).toContainText('Beispielshow 20:10');
  await expect(words).toContainText('Spätnachrichten 22:00 (später)');
  // The running programme began inside the window: a mark, no stub.
  await expect(page.getByTitle('ab 20:10 Beispielshow')).toHaveCount(1);
  await expect(page.getByText('Vor 20:03 nicht verfügbar')).toHaveCount(0);

  // Space on the picture pauses: the picture stands, the distance grows, the controls stay.
  await page.keyboard.press('Space');
  await expect.poll(() => paused(page)).toBe(true);
  // The name begins with what the pill shows (WCAG 2.5.3, review M3).
  await expect(pill).toHaveAccessibleName(
    /^Pausiert · −0:0\d, \d Sekunden? zeitversetzt, zurück zu Live$/,
  );
  await expectNameStartsWithText(pill);
  await expect(bar).toHaveAttribute(
    'aria-valuetext',
    /^20:41, pausiert, \d+ Sekunden? zeitversetzt$/,
  );
  await expect(page.getByRole('button', { name: 'Abspielen' })).toBeVisible();
  await expect.poll(() => behind(pill), { timeout: 15_000 }).toBeGreaterThanOrEqual(4);
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-controls', 'shown');
  // The heartbeat says the pause and where it stands.
  await expect.poll(() => server.beats.at(-1)?.playing, { timeout: 15_000 }).toBe(false);
  expect(Math.abs((server.beats.at(-1)?.positionDateTime ?? 0) - NOW)).toBeLessThan(MINUTE);
  // K resumes where it stood, behind live.
  await page.keyboard.press('k');
  await expect.poll(() => paused(page)).toBe(false);
  await expect(pill).toHaveAccessibleName(/^−0:\d\d · Zurück zu Live, \d+ Sekunden zeitversetzt$/);
  await expectNameStartsWithText(pill);
  // L goes back to live; the pill is no button any more.
  await page.keyboard.press('l');
  await expect(pill).toHaveCount(0);
  await expect(page.getByRole('img', { name: 'Live' })).toBeVisible();

  // Tab reaches the bar with a visible focus; its field names the time and the programme.
  await resetFocus(page);
  await tabTo(page, bar, 6);
  await expect(bar.locator('[data-live-seek-field]')).toHaveText('20:41Beispielshow');
  await page.keyboard.press('ArrowLeft');
  await expectBehind(pill, 10);
  await page.keyboard.press('Shift+ArrowLeft');
  await expectBehind(pill, 70);
  await expect(bar).toHaveAttribute(
    'aria-valuetext',
    /^20:40, 1 Minute( \d+ Sekunden?)? zeitversetzt$/,
  );
  await page.keyboard.press('ArrowRight');
  await expectBehind(pill, 60);
  // ↑ and ↓ stay the volume, as on the bar of the video player.
  await page.keyboard.press('ArrowDown');
  await expect(page.getByRole('status').filter({ hasText: /^\d+ %$/ })).toBeVisible();
  await expectFocusOn(page, bar);

  // Home: the own tuning, never before it. The film there began earlier: the stub says so.
  await page.keyboard.press('Home');
  await expect(bar).toHaveAttribute('aria-valuetext', /^20:03, 38 Minuten/);
  await expect(words).toContainText('Der lange Beispielfilm 19:30');
  await expect(bar).toHaveAccessibleDescription('Vor 20:03 nicht verfügbar');
  await page.keyboard.press('Shift+ArrowLeft');
  await expect(
    page.getByRole('status').filter({ hasText: 'Vor 20:03 nicht verfügbar' }),
  ).toBeVisible();
  await expect(bar).toHaveAttribute('aria-valuetext', /^20:03, 3[78] Minuten/);
  // It plays there.
  const from = await page.locator('video').evaluate((v: HTMLVideoElement) => v.currentTime);
  await expect
    .poll(() => page.locator('video').evaluate((v: HTMLVideoElement) => v.currentTime))
    .toBeGreaterThan(from + 0.5);
  // End: live again.
  await page.keyboard.press('End');
  await expect(pill).toHaveCount(0);
  await expect(bar).toHaveAttribute('aria-valuetext', /^20:4\d, live$/);
  await expectFocusOn(page, bar);

  // On the original path nothing of it was a jump of the server: one session, one tune.
  expect(server.seeks).toEqual([]);
  expect(server.tunes).toEqual([2]);
  expect(server.calls.filter((call) => call.url === '/sessions')).toHaveLength(1);
});

test('a press on the pill «Pausiert» plays on at live, by pointer and by Enter (point 4) @keyboard', async ({
  page,
}) => {
  const { pill } = await open(page);
  // Paused at the edge («−0:00»): a click plays on, at live (Z-4a).
  await page.keyboard.press('Space');
  await expect.poll(() => paused(page)).toBe(true);
  await expect(pill).toHaveAccessibleName(/^Pausiert · −0:0\d,/);
  await pill.click();
  await expect.poll(() => paused(page)).toBe(false);
  await expect(pill).toHaveCount(0);
  await expect(page.getByRole('img', { name: 'Live' })).toBeVisible();

  // Paused longer: Tab reaches the pill with a visible ring, Enter jumps to live and plays.
  await resetFocus(page);
  await page.keyboard.press('Space');
  await expect.poll(() => paused(page)).toBe(true);
  await expect.poll(() => behind(pill), { timeout: 15_000 }).toBeGreaterThanOrEqual(3);
  await expect(pill).toHaveAccessibleName(/^Pausiert · −0:\d\d,/);
  await resetFocus(page);
  await tabTo(page, pill, 12);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect.poll(() => paused(page)).toBe(false);
  await expect(pill).toHaveCount(0);
  await expect(page.getByRole('img', { name: 'Live' })).toBeVisible();
});

test('the buttons of the time shift, the help and the way out @keyboard', async ({ page }) => {
  const { server, pill } = await open(page);
  // The toolbar: ◂ channel, −10, pause, +10, channel ▸ (14 section 4.5); ←/→ walk it.
  await resetFocus(page);
  await tabTo(page, page.getByRole('button', { name: /^Vorheriger Sender/ }), 8);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, page.getByRole('button', { name: '10 Sekunden zurück' }));
  await page.keyboard.press('Enter');
  await expectBehind(pill, 10);
  // Space is the key of the focused button, not of the player.
  await page.keyboard.press('Space');
  await expectBehind(pill, 20);
  expect(await paused(page)).toBe(false);
  await page.keyboard.press('ArrowRight');
  const play = page.getByRole('button', { name: 'Pause' });
  await expectFocusOn(page, play);
  await page.keyboard.press('Enter');
  await expect.poll(() => paused(page)).toBe(true);
  // The same button resumes, the focus stays on it.
  await expectFocusOn(page, page.getByRole('button', { name: 'Abspielen' }));
  await page.keyboard.press('Space');
  await expect.poll(() => paused(page)).toBe(false);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, page.getByRole('button', { name: '10 Sekunden vor' }));
  await page.keyboard.press('Enter');
  await expectBehind(pill, 13);
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  // The pill goes back to live and hands its focus on, because it is no button there.
  await expectFocusOn(page, pill);
  await page.keyboard.press('Enter');
  await expect(pill).toHaveCount(0);
  await expectFocusOn(page, page.getByRole('button', { name: 'Pause' }));
  // At live, forward has nowhere to go.
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('status').filter({ hasText: /^LIVE$/ })).toBeVisible();

  // The key help names the keys of the time shift.
  await page.keyboard.press('?');
  const help = page.getByRole('region', { name: 'Tasten im Live-Player' });
  await expect(help).toContainText('Anhalten oder weiter, auch mit der Leertaste');
  await expect(help).toContainText('10 Sekunden zurück oder vor, mit Umschalttaste 60 Sekunden');
  await expect(help).toContainText('Zurück zu Live, auch mit der Taste Ende');
  await page.keyboard.press('Escape');
  await expect(help).toHaveCount(0);

  await expectFocusOn(page, page.getByRole('button', { name: 'Tastenkürzel' }));

  // Enter on the picture pauses as well; no focus trap; Backspace leaves and ends the session.
  await resetFocus(page);
  await page.keyboard.press('Enter');
  await expect.poll(() => paused(page)).toBe(true);
  await expectNoFocusTrap(page);
  await page.keyboard.press('Backspace');
  await expect(page).not.toHaveURL(/\/live\/watch\//);
  await expect
    .poll(() =>
      server.calls.some((call) => call.method === 'DELETE' && call.url === `/sessions/${SESSION}`),
    )
    .toBe(true);
});

test('a switch asks before it discards the position (LD-10) @keyboard', async ({ page }) => {
  const { server, pill } = await open(page);
  const question = page.getByTestId('live-switch-question');
  // Less than a minute behind live nothing is asked.
  await page.keyboard.press('ArrowLeft');
  await expectBehind(pill, 10);
  await page.keyboard.press('n');
  await expect.poll(() => server.tunes).toEqual([2, 3]);
  await expect(question).toHaveCount(0);
  await page.keyboard.press('p');
  await expect.poll(() => server.tunes).toEqual([2, 3, 2]);
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');

  // From a minute on it asks: N, the question, and the focus stays where it is.
  await page.keyboard.press('Shift+ArrowLeft');
  await page.keyboard.press('Shift+ArrowLeft');
  await expectBehind(pill, 120);
  await page.keyboard.press('n');
  await expect(question).toBeVisible();
  await expect(page.getByRole('alertdialog', { name: 'Zu 3 Testkanal 3 wechseln?' })).toBeVisible();
  await expect(question).toContainText(
    'Du schaust 2 Minuten zeitversetzt. Beim Senderwechsel geht das verloren.',
  );
  await expect(question).toContainText('Nochmals drücken zum Wechseln');
  await expect(page).toHaveURL(/\/live\/watch\/2$/);
  // It is no modal dialog: Tab goes through it and out again.
  const stay = question.getByRole('button', { name: 'Bleiben' });
  await resetFocus(page);
  await tabTo(page, question.getByRole('checkbox', { name: 'Nicht mehr fragen' }), 6);
  await tabTo(page, stay, 3);
  await expectNoFocusTrap(page);
  // Esc stays, on this channel and in the player.
  await page.keyboard.press('Escape');
  await expect(question).toHaveCount(0);
  await expect(page).toHaveURL(/\/live\/watch\/2$/);
  expect(server.tunes).toEqual([2, 3, 2]);

  // The same key again within three seconds switches, another channel asks anew.
  await page.keyboard.press('n');
  await expect(question).toContainText('Zu 3 Testkanal 3 wechseln?');
  await page.keyboard.press('p');
  await expect(question).toContainText('Zu 1 Testkanal 1 wechseln?');
  expect(server.tunes).toEqual([2, 3, 2]);
  await page.keyboard.press('p');
  await expect.poll(() => server.tunes).toEqual([2, 3, 2, 1]);
  await expect(question).toHaveCount(0);
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  // The new channel begins at live.
  await expect(pill).toHaveCount(0);

  // Paused it asks at any distance, also for a channel of the list; its answer has the focus.
  // (K, because Space belongs to the button that has the focus.)
  await page.keyboard.press('k');
  await expect.poll(() => paused(page)).toBe(true);
  await page.keyboard.press('c');
  const list = page.getByRole('region', { name: 'Senderliste' });
  await expectFocusOn(page, list.getByRole('button', { name: '1 Testkanal 1 einschalten' }));
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(list).toHaveCount(0);
  await expect(question).toContainText(/Die Wiedergabe ist angehalten, \d+ Sekunden? hinter Live/);
  await expect(question).not.toContainText('Nochmals drücken');
  const go = question.getByRole('button', { name: 'Wechseln' });
  await expectFocusOn(page, stay);
  await page.keyboard.press('Enter');
  await expect(question).toHaveCount(0);
  await expectFocusOn(page, page.getByRole('button', { name: 'Senderliste' }));
  expect(await paused(page)).toBe(true);

  // «Nicht mehr fragen» with «Wechseln»: kept on this device, also after a reload.
  await resetFocus(page);
  await page.keyboard.press('n');
  const never = question.getByRole('checkbox', { name: 'Nicht mehr fragen' });
  await expect(never).toHaveAccessibleDescription('Gilt nur auf diesem Gerät.');
  await tabTo(page, never, 6);
  await page.keyboard.press('Space');
  await expect(never).toBeChecked();
  await tabTo(page, go, 2);
  await page.keyboard.press('Enter');
  await expect.poll(() => server.tunes.at(-1)).toBe(2);
  await page.reload();
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  await page.keyboard.press('Space');
  await expect.poll(() => paused(page)).toBe(true);
  await page.keyboard.press('n');
  await expect.poll(() => server.tunes.at(-1)).toBe(3);
  await expect(question).toHaveCount(0);
  // Nothing of it went to the server.
  expect(server.calls.some((call) => /ask|confirm/i.test(JSON.stringify(call.body)))).toBe(false);
});

test('the switch of the settings asks again after «Nicht mehr fragen» (LD-10, point 5) @keyboard', async ({
  page,
}) => {
  const { server } = await open(page);
  const question = page.getByTestId('live-switch-question');
  // «Nicht mehr fragen» was chosen on this device before.
  await page.evaluate(() => localStorage.setItem('slouchcat.live.askBeforeSwitch', '0'));
  await page.keyboard.press('Space');
  await expect.poll(() => paused(page)).toBe(true);
  await page.keyboard.press('n');
  await expect.poll(() => server.tunes).toEqual([2, 3]);
  await expect(question).toHaveCount(0);

  // The settings show the switch off; Space turns it on, on this device.
  await page.goto('/settings/playback');
  const ask = page
    .getByRole('region', { name: 'Live-TV' })
    .getByRole('switch', { name: 'Vor dem Senderwechsel mit Zeitversatz fragen' });
  await expect(ask).not.toBeChecked();
  await resetFocus(page);
  await tabTo(page, ask, 60);
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await expect(ask).toBeChecked();
  await page.goBack();

  // The player asks again.
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  await page.keyboard.press('Space');
  await expect.poll(() => paused(page)).toBe(true);
  const tunes = server.tunes.length;
  await page.keyboard.press('n');
  await expect(question).toBeVisible();
  expect(server.tunes).toHaveLength(tunes);
  await page.keyboard.press('Escape');
  await expect(question).toHaveCount(0);
});

/** A key held down: one press and its repeats, as a keyboard sends them; `up` lets it go. */
async function hold(page: Page, key: string): Promise<void> {
  for (let i = 0; i < 6; i++) {
    await page.keyboard.down(key);
    await page.waitForTimeout(30);
  }
}

// Every key that switches: the two pairs of neighbours and a number no longer one begins with.
for (const [key, id, shown] of [
  ['n', 3, 'N'],
  ['p', 1, 'P'],
  ['PageUp', 3, 'Bild↑'],
  ['PageDown', 1, 'Bild↓'],
  ['3', 3, '3'],
] as const) {
  test(`held, ${shown} asks and only a new press switches, once (LD-10) @keyboard`, async ({
    page,
  }) => {
    const { server } = await open(page);
    const question = page.getByTestId('live-switch-question');
    await page.keyboard.press('k');
    await expect.poll(() => paused(page)).toBe(true);
    await hold(page, key);
    await expect(question).toContainText(`Zu ${id} Testkanal ${id} wechseln?`);
    await page.keyboard.up(key);
    expect(server.tunes).toEqual([2]);
    expect(await paused(page)).toBe(true);
    // The new press, held again: to the channel it named and no further.
    await hold(page, key);
    await page.keyboard.up(key);
    await expect.poll(() => server.tunes).toEqual([2, id]);
    await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
    await expect(page).toHaveURL(new RegExp(`/live/watch/${id}$`));
    expect(server.tunes).toEqual([2, id]);
  });
}

test('a number asks again only with a new Enter (LD-10) @keyboard', async ({ page }) => {
  const { server } = await open(page);
  const question = page.getByTestId('live-switch-question');
  await page.keyboard.press('k');
  await expect.poll(() => paused(page)).toBe(true);
  // 11 begins with 1, so the number waits for Enter.
  await page.keyboard.press('1');
  await hold(page, 'Enter');
  await expect(question).toContainText('Zu 1 Testkanal 1 wechseln?');
  // The repeats are no Enter on the picture either: it stays paused.
  await page.keyboard.up('Enter');
  expect(await paused(page)).toBe(true);
  expect(server.tunes).toEqual([2]);
  // A held digit types once: it is no second 1, and no answer.
  await hold(page, '1');
  await expect(page.getByText('Zu 1 Testkanal 1 wechseln?')).toBeVisible();
  await page.keyboard.up('1');
  expect(server.tunes).toEqual([2]);
  await hold(page, 'Enter');
  await page.keyboard.up('Enter');
  await expect.poll(() => server.tunes).toEqual([2, 1]);
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  expect(await paused(page)).toBe(false);
  expect(server.tunes).toEqual([2, 1]);
});

test('held Enter on a button, in the list and in the guide answers nothing (LD-10) @keyboard', async ({
  page,
}) => {
  const { server } = await open(page);
  const question = page.getByTestId('live-switch-question');
  const go = question.getByRole('button', { name: 'Wechseln' });
  const stay = question.getByRole('button', { name: 'Bleiben' });
  const next = page.getByRole('button', { name: /^Nächster Sender/ });
  await page.keyboard.press('k');
  await expect.poll(() => paused(page)).toBe(true);

  // The button: Enter and Space. The safe answer is the one that stands out and has the focus.
  for (const key of ['Enter', 'Space']) {
    await resetFocus(page);
    await tabTo(page, next, 12);
    await hold(page, key);
    await page.keyboard.up(key);
    await expect(question).toContainText('Zu 3 Testkanal 3 wechseln?');
    await expectFocusOn(page, stay);
    await expect(stay).toHaveClass(/primary/);
    await expect(go).not.toHaveClass(/primary/);
    expect(server.tunes).toEqual([2]);
    await page.keyboard.press('Enter');
    await expect(question).toHaveCount(0);
    await expectFocusOn(page, next);
    expect(server.tunes).toEqual([2]);
  }

  // A row of the channel list.
  await page.keyboard.press('c');
  const list = page.getByRole('region', { name: 'Senderliste' });
  await expectFocusOn(page, list.getByRole('button', { name: '2 Testkanal 2 einschalten' }));
  await page.keyboard.press('ArrowDown');
  await hold(page, 'Enter');
  await page.keyboard.up('Enter');
  await expect(list).toHaveCount(0);
  await expectFocusOn(page, stay);
  await page.keyboard.press('Escape');
  await expect(question).toHaveCount(0);
  await expectFocusOn(page, page.getByRole('button', { name: 'Senderliste' }));
  expect(server.tunes).toEqual([2]);

  // A cell of the guide over the picture.
  await page.keyboard.press('g');
  const guide = page.getByTestId('live-guide-overlay');
  await expect(guide.getByRole('gridcell').first()).toBeVisible();
  await expect(guide.locator('[role="gridcell"]:focus')).toHaveCount(1);
  await page.keyboard.press('ArrowDown');
  await hold(page, 'Enter');
  await page.keyboard.up('Enter');
  await expect(guide).toHaveCount(0);
  await expect(question).toContainText('Zu 3 Testkanal 3 wechseln?');
  await expectFocusOn(page, stay);
  await page.keyboard.press('Escape');
  await expect(question).toHaveCount(0);
  await expectFocusOn(page, page.getByRole('button', { name: 'Programm', exact: true }));
  expect(server.tunes).toEqual([2]);

  // «Wechseln», held: one switch, although the focus goes back to a button that switches.
  await resetFocus(page);
  await tabTo(page, next, 12);
  await page.keyboard.press('Enter');
  await expectFocusOn(page, stay);
  await page.keyboard.press('Shift+Tab');
  await expectFocusOn(page, go);
  await hold(page, 'Enter');
  await page.keyboard.up('Enter');
  await expect.poll(() => server.tunes).toEqual([2, 3]);
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  await expectFocusOn(page, next);
  await expect(page).toHaveURL(/\/live\/watch\/3$/);
  expect(server.tunes).toEqual([2, 3]);
  await expectNoFocusTrap(page);
});

test('Esc stays from «Nicht mehr fragen» as well (LD-10) @keyboard', async ({ page }) => {
  const { server } = await open(page);
  const question = page.getByTestId('live-switch-question');
  const never = question.getByRole('checkbox', { name: 'Nicht mehr fragen' });
  await page.keyboard.press('k');
  await expect.poll(() => paused(page)).toBe(true);
  for (const key of ['Escape', 'Backspace']) {
    await page.keyboard.press('n');
    await resetFocus(page);
    await tabTo(page, never, 6);
    await page.keyboard.press(key);
    await expect(question).toHaveCount(0);
    await expect(page).toHaveURL(/\/live\/watch\/2$/);
  }
  expect(server.tunes).toEqual([2]);
});

test('the second press is announced with its key, each time it counts (LD-10)', async ({
  page,
}) => {
  const { server } = await open(page);
  const alert = page.getByTestId('live-switch-question').getByRole('alert');
  await page.keyboard.press('k');
  await expect.poll(() => paused(page)).toBe(true);
  for (const [key, shown] of [
    ['n', 'N'],
    ['p', 'P'],
    ['PageUp', 'Bild↑'],
    ['PageDown', 'Bild↓'],
    ['3', '3'],
  ]) {
    await page.keyboard.press(key);
    await expect(alert).toContainText(/Die Wiedergabe ist angehalten, \d+ Sekunden? hinter Live/);
    await expect(alert).toContainText(`Nochmals drücken zum Wechseln: ${shown}`);
  }
  // It is said once: the distance of the question does not count on with the pause.
  const said = await alert.textContent();
  await page.waitForTimeout(1_500);
  expect(await alert.textContent()).toBe(said);
  // Three seconds later the same key asks anew, as a new announcement.
  await expect(alert).not.toContainText('Nochmals drücken');
  await alert.evaluate((element) => element.setAttribute('data-said', ''));
  await page.keyboard.press('3');
  await expect(alert).toContainText('Nochmals drücken zum Wechseln: 3');
  await expect(alert).not.toHaveAttribute('data-said');
  expect(server.tunes).toEqual([2]);
});

test('until the first picture the bar is empty and its keys say so @keyboard', async ({ page }) => {
  const server = new Server({});
  let release = () => undefined as void;
  server.listsAfter = new Promise((resolve) => (release = resolve));
  await server.start(page);
  await page.goto('/live/watch/2');
  const bar = page.getByRole('slider', { name: 'Zeitversatz' });
  await expect(bar).toHaveAttribute('aria-disabled', 'true');
  // No time, no thumb, no mark, no stub: nothing that looks like live.
  const region = page.locator('[data-live-seek-bar]');
  await expect(region).toHaveText(/^\s*$/);
  await expect(bar).toHaveAttribute('aria-valuetext', 'Testkanal 2 wird geladen');
  await expect(region.locator('[data-live-seek-stub], [data-live-seek-mark]')).toHaveCount(0);
  await expect(region.locator('[data-live-seek-end], [data-live-seek-thumb]')).toHaveCount(0);
  const before = await region.boundingBox();

  const sentence = page
    .getByRole('status')
    .filter({ hasText: 'Zurückspulen ist gerade nicht möglich.' });
  // It keeps its place in the Tab order, so a switch never takes the focus away.
  await resetFocus(page);
  await tabTo(page, bar, 8);
  for (const key of ['ArrowLeft', 'Shift+ArrowRight', 'Home', 'End', 'l']) {
    await page.keyboard.press(key);
    await expect(sentence).toBeVisible();
    await expect(sentence).toHaveCount(0);
  }
  await expectFocusOn(page, bar);

  release();
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  await expect(bar).not.toHaveAttribute('aria-disabled');
  await expect(bar).toHaveAttribute('aria-valuetext', '20:41, live');
  await expect(page.getByText('seit 20:03', { exact: true })).toBeVisible();
  await expectFocusOn(page, bar);
  // The picture moves nothing.
  expect((await region.boundingBox())?.height).toBe(before?.height);
});

for (const [width, height] of [
  [844, 390],
  [390, 844],
  [1440, 900],
]) {
  test(`nothing lies over the head, the loading message, the banner or the field (${width} × ${height})`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height });
    const server = new Server({});
    let release = () => undefined as void;
    server.listsAfter = new Promise((resolve) => (release = resolve));
    await server.start(page);
    await page.goto('/live/watch/2');
    const parts = {
      back: page.locator('[data-live-top]').getByRole('button', { name: 'Zurück' }),
      title: page.getByRole('heading', { level: 1 }),
      loading: page.getByRole('status').filter({ hasText: 'Testkanal 2 wird geladen' }),
      note: page.getByRole('status').filter({ hasText: 'Zurückspulen ist gerade nicht möglich.' }),
      banner: page.getByTestId('live-banner'),
      question: page.getByTestId('live-switch-question'),
      field: page.locator('[data-live-seek-field]'),
      track: page.locator('[data-live-seek-track]'),
      toolbar: page.getByRole('toolbar', { name: 'Bedienung' }),
    };
    // While the first picture is on its way (review N2, M1); a key that cannot rewind says so
    // below the card, not on it (review round 3).
    await expect(parts.loading).toBeVisible();
    await expect(parts.banner).toBeAttached();
    await expectApart(parts);
    await page.getByRole('slider', { name: 'Zeitversatz' }).focus();
    await page.keyboard.press('ArrowLeft');
    await expect(parts.note).toBeVisible();
    await expectApart(parts);

    release();
    await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
    await expectApart(parts);
    // I shows now and next on every screen, between the head and the bar (14 4.5).
    await page.keyboard.press('i');
    await expect(parts.banner).toBeVisible();
    await expect(parts.banner).toBeInViewport({ ratio: 1 });
    await expectApart(parts);
    // The field at the thumb and the banner (review N1).
    const bar = page.getByRole('slider', { name: 'Zeitversatz' });
    await page.keyboard.press('k');
    await expect.poll(() => paused(page)).toBe(true);
    await expect(parts.banner).toHaveCount(0, { timeout: 8_000 });
    await bar.focus();
    await bar.press('Home');
    await expect(parts.field).toBeVisible();
    await expectApart(parts);
    // I brings the banner back while the field shows at the left: the banner comes first and
    // the field steps back, nothing lies on each other (review N1, round 3).
    await page.keyboard.press('i');
    await expect(parts.banner).toBeVisible();
    await expect(parts.field).toBeHidden();
    await expectApart(parts);
    // The question before a switch (review M1).
    await page.keyboard.press('n');
    await expect(parts.question).toBeVisible();
    await expect(parts.question).toBeInViewport({ ratio: 1 });
    // Its answers are on the screen, not scrolled away inside it.
    for (const answer of ['Wechseln', 'Bleiben'])
      await expect(parts.question.getByRole('button', { name: answer })).toBeInViewport({
        ratio: 1,
      });
    await expectApart(parts);
    // After the switch the banner names the new channel (14 4.5), still apart from the rest.
    await parts.question.getByRole('button', { name: 'Wechseln' }).click();
    await expect(page.getByRole('heading', { level: 1, name: '3 Testkanal 3' })).toBeVisible();
    await expect(parts.banner).toBeVisible();
    await expect(parts.banner).toContainText('Testkanal 3');
    await expect(parts.banner).toBeInViewport({ ratio: 1 });
    await expectApart(parts);
  });
}

/** The parts of the time shift bar; the frame of the pill is drawn in the same place. */
const PARTS: Part[] = [
  { name: 'track', selector: '[data-live-seek-track]', property: 'background-color' },
  { name: 'played', selector: '[data-live-seek-played]', property: 'background-color' },
  {
    name: 'mark',
    selector: '[data-live-seek-mark]',
    property: 'background-color',
    touches: ['track', 'played'],
  },
  {
    name: 'end',
    selector: '[data-live-seek-end]',
    property: 'background-color',
    touches: ['track', 'played'],
  },
  {
    name: 'thumb',
    selector: '[data-live-seek-thumb]',
    property: 'background-color',
    touches: ['track', 'played'],
  },
  { name: 'stub', selector: '[data-live-seek-stub]', property: 'background-image' },
  { name: 'pill', selector: '[data-live-pill] button', property: 'border-top-color' },
];

for (const [width, height] of [
  [1440, 900],
  [768, 1024],
  [844, 390],
  [390, 844],
]) {
  test(`the bar stays readable over every picture, its limits in place (${width} × ${height})`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height });
    const { bar, pill } = await open(page);
    // On a low screen the words around the track give way to the banner after tuning in: they
    // are measured once its five seconds are over.
    await expect(page.getByTestId('live-banner')).toHaveCount(0, { timeout: 8_000 });
    // Between the own tuning and the next programme: the stub, a mark, a played part.
    await page.keyboard.press('k');
    await expect.poll(() => paused(page)).toBe(true);
    await expect.poll(() => behind(pill)).toBeGreaterThanOrEqual(1);
    await bar.press('Home');
    await expect(bar).toHaveAttribute('aria-valuetext', /^20:03, /);
    for (let i = 0; i < 3; i++) await bar.press('Shift+ArrowRight');
    await expect(bar).toHaveAttribute('aria-valuetext', /^20:06, /);
    await expect(bar).toHaveAccessibleDescription('Vor 20:03 nicht verfügbar');

    for (const picture of Object.keys(PICTURES) as (keyof typeof PICTURES)[]) {
      await showPicture(page, picture);
      const measured = await contrastsIn(page, '[data-live-bar]', PARTS);
      const names = measured.map(({ name }) => name);
      expect(names).toEqual(
        expect.arrayContaining(['Der lange Beispielfilm', '19:30', 'seit 20:03', 'Live 20:41']),
      );
      expect(measured.filter(({ kind }) => kind === 'part').length).toBeGreaterThan(8);
      // Text at least 4.5:1 (concept 24, Z-6), what is drawn at least 3:1.
      expect(
        measured.filter(({ kind, ratio }) => ratio < (kind === 'text' ? 4.5 : 3)),
        picture,
      ).toEqual([]);
      // The head as well: «Zurück», its arrow and the title (review H1).
      const head = await contrastsIn(page, '[data-live-top]', []);
      expect(head.map(({ name }) => name)).toEqual(
        expect.arrayContaining(['Zurück', '2 Testkanal 2']),
      );
      expect(head.some(({ kind }) => kind === 'icon')).toBe(true);
      expect(
        head.filter(({ kind, ratio }) => ratio < (kind === 'text' ? 4.5 : 3)),
        `head ${picture}`,
      ).toEqual([]);
    }

    // The sketch of 4.7: the reason at the stub, «seit» at the beginning of the track, a line at
    // its end for live.
    const box = async (locator: Locator) => (await locator.boundingBox())!;
    const track = await box(page.locator('[data-live-seek-track]'));
    const stub = await box(page.locator('[data-live-seek-stub]'));
    const since = await box(page.getByText('seit 20:03', { exact: true }));
    const reason = await box(page.getByText('Vor 20:03 nicht verfügbar', { exact: true }));
    const end = await box(page.locator('[data-live-seek-end]'));
    expect(Math.abs(since.x - track.x)).toBeLessThanOrEqual(1);
    expect(Math.abs(reason.x - stub.x)).toBeLessThanOrEqual(1);
    expect(reason.y).toBeGreaterThanOrEqual(since.y + since.height - 1);
    expect(Math.abs(end.x + end.width / 2 - (track.x + track.width))).toBeLessThanOrEqual(1);
    expect(end.height).toBeGreaterThan(track.height);

    // Nothing the bar says about time is cut off, the pill is a target for a thumb.
    for (const text of ['19:30', '22:00 (später)']) {
      const part = page.getByText(text, { exact: true });
      expect(await part.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
    }
    expect((await box(pill)).height).toBeGreaterThanOrEqual(44);

    // The question hides the field it would cut, and is on the screen as a whole.
    await expect(bar.locator('[data-live-seek-field]')).toBeVisible();
    await page.keyboard.press('n');
    const question = page.getByTestId('live-switch-question');
    await expect(question).toBeInViewport({ ratio: 1 });
    await expect(bar.locator('[data-live-seek-field]')).toBeHidden();
    const field = await box(page.locator('[data-live-seek-bar]'));
    const asked = await box(question);
    expect(asked.y + asked.height).toBeLessThanOrEqual(field.y);
    await page.keyboard.press('Escape');
    await expect(bar.locator('[data-live-seek-field]')).toBeVisible();
  });
}

test('the window moves on: a shortened buffer, the oldest part, its end @keyboard', async ({
  page,
}) => {
  // Three heartbeats of 10 s and the 12 s the player has fetched ahead run in real time.
  test.setTimeout(90_000);
  const { server, bar, pill } = await open(page);
  // The server shortened the buffer for others: said once, with the new limit.
  server.notices = ['timeshift_shortened'];
  server.windowStart = at('20:21:10');
  const note = (text: string) => page.getByRole('status').filter({ hasText: text });
  await expect(note('Der Zeitversatz wurde gekürzt: zurück bis 20:21.')).toBeVisible({
    timeout: 15_000,
  });
  await expect(page.getByText('ab 20:21', { exact: true })).toBeVisible();
  server.notices = [];

  // Behind live the player fetches 12 s ahead, not all it could: what is delivered counts as
  // watched (12 10.3).
  const ahead = () =>
    page.locator('video').evaluate((video: HTMLVideoElement) => {
      for (let i = 0; i < video.buffered.length; i++) {
        if (
          video.buffered.start(i) <= video.currentTime + 0.5 &&
          video.buffered.end(i) > video.currentTime
        )
          return video.buffered.end(i) - video.currentTime;
      }
      return 0;
    });
  // Playing at the limit, which moves on past it: on at the new start, not at live.
  await resetFocus(page);
  await tabTo(page, bar, 6);
  await page.keyboard.press('Home');
  await expect(bar).toHaveAttribute('aria-valuetext', /^20:21, 2\d Minuten/);
  await expect.poll(ahead).toBeGreaterThan(8);
  expect(await ahead()).toBeLessThan(18);
  server.windowStart = at('20:31:10');
  await expect(note('Die älteste Minute ist weggefallen. Weiter ab 20:31.')).toBeVisible({
    timeout: 25_000,
  });
  await expect(bar).toHaveAttribute('aria-valuetext', /^20:31, /);
  await expect.poll(() => behind(pill)).toBeGreaterThan(8 * 60);
  await expectFocusOn(page, bar);

  // The buffer ends (no space, or the right was taken away): live plays on, nothing to seek.
  server.buffer = false;
  server.notices = ['timeshift_unavailable'];
  await expect(note('Zurückspulen ist gerade nicht möglich.')).toBeVisible({ timeout: 15_000 });
  await expect(bar).toHaveCount(0);
  await expect(pill).toHaveCount(0);
  await expect(page.getByRole('img', { name: 'Live' })).toBeVisible();
  await expect(page.getByRole('button', { name: /Pause|Abspielen|10 Sekunden/ })).toHaveCount(0);
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  expect(await paused(page)).toBe(false);
  expect(server.tunes).toEqual([2]);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('a converted session jumps on the server and loads its list again @keyboard', async ({
  page,
}) => {
  const { server, bar, pill } = await open(page, { converted: true });
  // The rewind limit is the session's, not the start of the short list.
  await expect(page.getByText('seit 20:03', { exact: true })).toBeVisible();
  await resetFocus(page);
  await tabTo(page, bar, 6);
  // A run of keys is one jump; the bar stands at its target at once.
  for (let i = 0; i < 5; i++) await page.keyboard.press('Shift+ArrowLeft');
  await expect(bar).toHaveAttribute(
    'aria-valuetext',
    /^20:36, [45] Minuten( \d+ Sekunden?)? zeitversetzt$/,
  );
  await expect.poll(() => server.seeks.length).toBe(1);
  expect(Math.abs(server.seeks[0] - (NOW - 5 * MINUTE))).toBeLessThan(30_000);
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  await expect.poll(() => behind(pill)).toBeGreaterThan(4.5 * 60);
  await expectFocusOn(page, bar);
  // One player and one video element, whatever it loads.
  await expect(page.locator('video')).toHaveAttribute('data-live-engines', '1');

  // «Too fast» is no error: it waits and then goes to the last target.
  server.tooFast = true;
  await page.keyboard.press('Home');
  await expect(bar).toHaveAttribute('aria-valuetext', /^20:03, 3[78] Minuten/);
  await expect.poll(() => server.seeks.length).toBe(2);
  expect(server.seeks[1] - TUNED).toBeLessThan(1_000);
  await expect(page.getByTestId('live-player')).toHaveAttribute('data-phase', 'live');
  await expect(page.getByTestId('live-error')).toHaveCount(0);

  // Back to live is a jump as well: the list does not hold the live edge.
  await page.keyboard.press('End');
  await expect.poll(() => server.seeks.length).toBe(3);
  expect(Math.abs(server.seeks[2] - server.live)).toBeLessThan(MINUTE);
  await expect(page.getByRole('img', { name: 'Live' })).toBeVisible();
  await expect(pill).toHaveCount(0);
  await expectFocusOn(page, bar);
  await expectNoFocusTrap(page);
  expect(server.tunes).toEqual([2]);
});

test('without the right there is nothing to pause or seek @keyboard', async ({ page }) => {
  await page.clock.setFixedTime(NOW);
  await open(page, {
    session: {
      timeshift: { enabled: false, reason: 'no_right', maxMinutes: 60 },
      actions: { pause: false },
    },
  });
  // AK-L-192, AK-L-125: 0 elements; the live sign and the progress of the programme stay.
  const controls = page.getByRole('button', { name: /Pause|Abspielen|10 Sekunden|zurück zu Live/ });
  await expect(page.getByRole('img', { name: 'Live' })).toBeVisible();
  await expect(controls).toHaveCount(0);
  await expect(page.getByRole('slider', { name: 'Zeitversatz' })).toHaveCount(0);
  await expect(page.getByRole('progressbar', { name: 'Fortschritt der Sendung' })).toBeVisible();
  await expect(page.getByText('Zurückspulen ist gerade nicht möglich.')).toHaveCount(0);
  for (const key of ['Space', 'k', 'ArrowLeft', 'Shift+ArrowRight', 'End', 'l']) {
    await page.keyboard.press(key);
    await expect(
      page.getByText('Anhalten und Zurückspulen sind für dieses Profil nicht freigegeben.'),
    ).toBeVisible();
    expect(await paused(page)).toBe(false);
    await expect(
      page.getByText('Anhalten und Zurückspulen sind für dieses Profil nicht freigegeben.'),
    ).toHaveCount(0);
  }
  // The key help does not offer them either.
  await page.keyboard.press('?');
  const help = page.getByRole('region', { name: 'Tasten im Live-Player' });
  await expect(help).toBeVisible();
  await expect(help).not.toContainText('Anhalten oder weiter');
  await page.keyboard.press('Escape');
  // A switch asks nothing.
  await page.keyboard.press('n');
  await expect(page).toHaveURL(/\/live\/watch\/3$/);
  await resetFocus(page);
  await tabTo(page, page.getByRole('button', { name: /^Vorheriger Sender/ }), 8);
  await expectVisibleFocus(page);
  await expectNoFocusTrap(page);
});

for (const reason of ['storage_full', 'storage_missing', 'disabled'] as const) {
  test(`without a buffer (${reason}) the player says so and plays live`, async ({ page }) => {
    await open(page, {
      session: {
        timeshift: { enabled: false, reason, maxMinutes: 60 },
        actions: { pause: false },
      },
    });
    const sentence = 'Zurückspulen ist gerade nicht möglich.';
    await expect(page.getByTestId('live-banner')).toContainText(sentence);
    await expect(page.getByRole('slider', { name: 'Zeitversatz' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: /Pause|10 Sekunden/ })).toHaveCount(0);
    await page.keyboard.press('Space');
    await expect(page.getByRole('status').filter({ hasText: sentence })).toBeVisible();
    expect(await paused(page)).toBe(false);
  });
}
