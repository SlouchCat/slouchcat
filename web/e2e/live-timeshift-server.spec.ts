import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  rmSync,
  statSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import {
  expect,
  request,
  test,
  type APIRequestContext,
  type APIResponse,
  type BrowserContext,
  type Page,
} from '@playwright/test';
import { CSRF } from './catalog';
import { LIVE_SIM_BASE, LIVE_SIM_PORT, MEDIA_DIR } from './env';
import { startFreshServer, type FreshServer } from './fresh-server';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';

// Live TV stage 4 «Persönliches Timeshift» against the real server and the source simulator
// (concept 28, plan P9): Marco's list of 18 4.7, (1) to (4) at the HTTP a client uses, (5) with the
// test free space of the e2e binary (SLOUCHCAT_TEST_LIVE_FREE, O-7), and the pages that show it:
// LA-16 with the real location and its buffers, the player with and without a buffer. What the
// seek bar does with a playing picture is live-player-timeshift.spec.ts against stubs: the
// synthetic channels of the simulator carry no picture a browser decodes (CI makes no live test
// streams), so the player here never has a window to seek in.
//
// A server of its own (fresh-server.ts). The owner has the rights «Live-TV» and «Timeshift» from
// the factory (Z-4); a second profile of the account is the second viewer. Folders of the buffers
// are read on the disk of the fresh server, only to see that they come and go.

test.describe.configure({ mode: 'serial' });
test.use({ storageState: { cookies: [], origins: [] } });

const OWNER = { email: 'live-zeitversatz@example.test', password: 'live-zeitversatz-0815' };
const GB = 1_000_000_000;
/** The test free space: 400 GB of 1000 GB, the reserve of the factory 5 % (50 GB). */
const ROOMY = `${400 * GB} ${1000 * GB}`;
/** 1 % free: below the reserve, the location is full. */
const FULL = `${10 * GB} ${1000 * GB}`;
const CAPABILITIES = { video: ['h264'], audio: ['aac'], hls: 'mse' };
/** Buffer segments carry the generation 2^30 + k (P6). */
const BUFFER_SEGMENT = /^seg\/10737418\d\d\//;

let server: FreshServer;
let api: APIRequestContext;
let second: APIRequestContext;
let context: BrowserContext;
let page: Page;
let freeFile: string;
let freeDir: string;
const channelId: Record<string, number> = {};
let secondProfile = 0;

interface Timeshift {
  enabled: boolean;
  reason?: string;
  maxMinutes?: number;
  windowStart?: number;
}
interface Session {
  id: string;
  tune: number;
  playlistUrl: string;
  startPosition?: number;
  timeshift?: Timeshift;
  actions?: { pause?: boolean };
}
interface Heartbeat {
  state: string;
  windowStart?: number;
  notices?: string[];
}
interface StorageLocation {
  path: string;
  health: string;
  buffers: number;
  usedBytes: number;
}

async function json<T>(response: APIResponse): Promise<T> {
  expect(response.ok(), `${response.url()}: ${await response.text()}`).toBe(true);
  return (await response.json()) as T;
}

async function single(name: string, path: string, number: number) {
  await json(
    await api.post('/api/v1/admin/live/sources', {
      data: {
        kind: 'single',
        name,
        url: `${LIVE_SIM_BASE}${path}`,
        single: { newChannel: { name, number } },
      },
    }),
  );
}

async function location(): Promise<StorageLocation> {
  const storage = await json<{ locations: StorageLocation[] }>(
    await api.get('/api/v1/admin/live/storage'),
  );
  return storage.locations[0];
}

/** The folder of the buffer of a tune (concept 28 10 2: `<location>/<session>-<tune>`). */
async function folder(session: Session): Promise<string> {
  return join((await location()).path, `${session.id}-${session.tune}`);
}

function pieces(dir: string): number {
  return existsSync(dir) ? readdirSync(dir).length : -1;
}

/** The bytes of the pieces in a buffer folder (the server writes pieces of 60 s, Z-1). */
function bytes(dir: string): number {
  return existsSync(dir)
    ? readdirSync(dir).reduce((sum, name) => sum + statSync(join(dir, name)).size, 0)
    : -1;
}

/** A heartbeat, paced at the limit of one call every 2 s. */
async function beat(
  client: APIRequestContext,
  session: Session,
  playing = true,
): Promise<Heartbeat> {
  await new Promise((resolve) => setTimeout(resolve, 2_100));
  return json<Heartbeat>(
    await client.post(`/api/v1/live/sessions/${session.id}/heartbeat`, { data: { playing } }),
  );
}

/** Beats until the heartbeat names the rewind limit of the buffer; returns it. */
async function windowStart(client: APIRequestContext, session: Session): Promise<number> {
  for (let i = 0; i < 12; i += 1) {
    const hb = await beat(client, session);
    if (hb.windowStart !== undefined) return hb.windowStart;
  }
  throw new Error(`no windowStart for ${session.id}`);
}

async function start(client: APIRequestContext, channel: number): Promise<Session> {
  const created = await client.post('/api/v1/live/sessions', {
    data: { channelId: channel, capabilities: CAPABILITIES },
  });
  expect(created.status(), await created.text()).toBe(201);
  return (await created.json()) as Session;
}

/** The media playlist of a session (the token of its playlist URL) and its segment URIs. */
async function media(
  client: APIRequestContext,
  session: Session,
): Promise<{ body: string; segments: string[] }> {
  const url = new URL(session.playlistUrl, server.url);
  const lt = url.searchParams.get('lt') ?? '';
  const res = await client.get(
    `/api/v1/live/play/${session.id}/${session.tune}/media.m3u8?lt=${encodeURIComponent(lt)}`,
  );
  expect(res.status()).toBe(200);
  const body = await res.text();
  return { body, segments: body.split('\n').filter((line) => line && !line.startsWith('#')) };
}

async function seek(client: APIRequestContext, session: Session, at: number): Promise<APIResponse> {
  return client.post(`/api/v1/live/sessions/${session.id}/seek`, {
    data: { positionDateTime: at },
  });
}

/**
 * Leaves the segments of the player on target unanswered. The synthetic picture of the simulator is
 * none a browser decodes: hls.js gives up on the first segment within seconds («lässt sich nicht
 * abspielen»), Chromium as well as Firefox, and that error takes the keys. A key pressed before it
 * came was luck (seen in CI, 1 December 2026); what the keys of a player say without a buffer or
 * without the right comes from the session, not from the picture.
 */
async function holdSegments(target: Page): Promise<void> {
  await target.route(/\/api\/v1\/live\/play\/[^?]+\/seg\//, () => {});
}

test.beforeAll(async ({ browser }) => {
  freeDir = mkdtempSync(join(tmpdir(), 'slouchcat-e2e-free-'));
  freeFile = join(freeDir, 'free');
  writeFileSync(freeFile, ROOMY);
  server = await startFreshServer(undefined, {
    SLOUCHCAT_TEST_LIVE_SIM: `127.0.0.1:${LIVE_SIM_PORT}`,
    SLOUCHCAT_TEST_LIVE_FREE: freeFile,
  });
  api = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  const library = join(MEDIA_DIR, '.e2e', 'LiveZeitversatz', 'Filme');
  mkdirSync(library, { recursive: true });
  writeFileSync(join(library, 'readme.txt'), 'no media here');
  const setup = await api.post('/api/v1/setup', {
    data: {
      ...OWNER,
      language: 'de',
      library: {
        name: 'Filme',
        kind: 'video',
        roots: [{ path: library, content: 'movie', providers: ['tmdb'] }],
      },
    },
  });
  expect(setup.status(), await setup.text()).toBe(201);
  await json(await api.post('/api/v1/auth/login', { data: OWNER }));
  await single('Zeitversatz Eins', '/ts/syn-h264', 1);
  await single('Zeitversatz Zwei', '/ts/syn-noaudio', 2);
  for (const channel of (
    await json<{ items: { id: number; name: string }[] }>(
      await api.get('/api/v1/admin/live/channels?limit=10'),
    )
  ).items) {
    channelId[channel.name] = channel.id;
  }
  // The second viewer: another profile of the account, in a session of its own.
  secondProfile = (
    await json<{ id: number }>(
      await api.post('/api/v1/profiles', { data: { name: 'Zweitprofil' } }),
    )
  ).id;
  second = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  await json(await second.post('/api/v1/auth/login', { data: OWNER }));
  await json(await second.post(`/api/v1/auth/profiles/${secondProfile}/select`));
  context = await browser.newContext({
    locale: 'de-CH',
    timezoneId: 'Europe/Zurich',
    serviceWorkers: 'block',
    storageState: await api.storageState(),
  });
  page = await context.newPage();
});

test.afterAll(async () => {
  await context?.close();
  await second?.dispose();
  await api?.dispose();
  await server?.stop();
  if (freeDir) rmSync(freeDir, { recursive: true, force: true });
});

let first: Session | undefined;
let firstStart = 0;
let other: Session | undefined;

/**
 * The session of the owner and that of the second profile, both on «Zeitversatz Eins» with a
 * buffer. Firefox runs only the tests marked @keyboard (playwright.config.ts), so those start what
 * they need when the tests before them did not run.
 */
async function firstSession(): Promise<Session> {
  if (!first) {
    first = await start(api, channelId['Zeitversatz Eins']);
    firstStart = await windowStart(api, first);
  }
  return first;
}

async function otherSession(): Promise<Session> {
  if (!other) {
    other = await start(second, channelId['Zeitversatz Eins']);
    await windowStart(second, other);
    const dir = await folder(other);
    await expect.poll(() => pieces(dir), { timeout: 10_000 }).toBeGreaterThan(0);
  }
  return other;
}

test('(1) pause, back to the rewind limit, back to live: the buffer of the own tune', async () => {
  const first = await firstSession();
  expect(first.timeshift).toBeDefined();
  expect(first.actions?.pause).toBe(true);
  const dir = await folder(first);
  await expect.poll(() => pieces(dir), { timeout: 10_000 }).toBeGreaterThan(0);

  // The pause: the session stays, the writer runs on.
  const before = bytes(dir);
  for (let i = 0; i < 3; i += 1) expect((await beat(api, first, false)).state).toBe('paused');
  expect(bytes(dir)).toBeGreaterThan(before);

  // Back to the rewind limit: the playlist lists the buffer, a segment of it plays.
  const back = await seek(api, first, firstStart);
  expect(back.status(), await back.text()).toBe(200);
  const { body, segments } = await media(api, first);
  const buffered = segments.filter((segment) => BUFFER_SEGMENT.test(segment));
  expect(buffered.length, body).toBeGreaterThan(1);
  expect(body).toContain('#EXT-X-START:');
  expect(body).not.toContain('#EXT-X-PLAYLIST-TYPE');
  const segment = await api.get(`/api/v1/live/play/${first.id}/${first.tune}/${buffered[0]}`);
  expect(segment.status()).toBe(200);
  expect((await segment.body())[0]).toBe(0x47);
  expect((await beat(api, first)).state).toBe('shifted');

  // Back to live: the newest segment, the state live.
  expect((await seek(api, first, Date.now() + 60_000)).status()).toBe(200);
  const live = await media(api, first);
  expect(
    (await api.get(`/api/v1/live/play/${first.id}/${first.tune}/${live.segments.at(-1)}`)).status(),
  ).toBe(200);
  expect((await beat(api, first)).state).toBe('live');
});

test('(2) never before the own switch-on: a time before the limit plays from it', async () => {
  const early = await seek(api, await firstSession(), firstStart - 10 * 60_000);
  expect(early.status()).toBe(200);
  const session = (await early.json()) as Session;
  expect(session.startPosition ?? 0).toBe(0);
  expect(session.timeshift?.windowStart).toBeGreaterThanOrEqual(firstStart);
});

test("(4) a second viewer has a buffer of its own, from its own switch-on, out of the first one's reach", async () => {
  const first = await firstSession();
  const other = await otherSession();
  const otherStart = other.timeshift?.windowStart ?? (await windowStart(second, other));
  expect(otherStart).toBeGreaterThan(firstStart);
  const dir = await folder(other);
  expect(dir).not.toBe(await folder(first));
  // Neither profile reaches the other's session (SM-37): the same 404 as an unknown one.
  for (const [client, session] of [
    [second, first],
    [api, other],
  ] as const) {
    const res = await seek(client, session, Date.now());
    expect(res.status()).toBe(404);
  }
  const storage = await location();
  expect(storage.buffers).toBe(2);
  expect(storage.usedBytes).toBeGreaterThan(0);
});

test('(3) a switch deletes the old buffer; LA-16 shows the real location with its buffers @keyboard', async () => {
  const before = await firstSession();
  // The second viewer's buffer is older than the one of the new tune below, so it is the larger
  // in (5).
  await otherSession();
  const old = await folder(before);
  await expect.poll(() => pieces(old), { timeout: 10_000 }).toBeGreaterThan(0);
  const tuned = await api.post(`/api/v1/live/sessions/${before.id}/tune`, {
    data: { channelId: channelId['Zeitversatz Zwei'] },
  });
  expect(tuned.status(), await tuned.text()).toBe(200);
  const after = (await tuned.json()) as Session;
  first = after;
  expect(after.id).toBe(before.id);
  await expect.poll(() => pieces(old), { timeout: 2_000 }).toBe(-1);
  await windowStart(api, after);
  const fresh = await folder(after);
  await expect.poll(() => pieces(fresh), { timeout: 10_000 }).toBeGreaterThan(0);

  await page.goto(`${server.url}/admin/live/storage?tab=storage`);
  const card = page.getByRole('region', { name: 'Timeshift', exact: true });
  await expect(card).toContainText((await location()).path);
  await expect(card).toContainText('Bereit');
  await expect(card.getByRole('meter', { name: 'Belegung der Timeshift-Puffer' })).toBeVisible();
  // Sums only: no list of buffers, profiles or channels.
  await expect(page.getByRole('main').getByRole('table')).toHaveCount(0);
  await expect(page.getByRole('main')).not.toContainText('Zeitversatz Eins');
  await expect(page.getByRole('main')).not.toContainText('Zweitprofil');
  await resetFocus(page);
  const check = card.getByRole('button', { name: 'Prüfen' });
  await tabTo(page, check, 60);
  await page.keyboard.press('Enter');
  await expect(page.getByText('Speicherort «Timeshift» geprüft: Bereit.')).toBeVisible();
  await expectFocusOn(page, check);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('(5) the location full to the reserve: the buffers end, a new tune plays without one, live goes on @keyboard', async () => {
  const first = await firstSession();
  const other = await otherSession();
  writeFileSync(freeFile, FULL);
  const checked = await json<StorageLocation>(
    await api.post('/api/v1/admin/live/storage/timeshift/check'),
  );
  expect(checked.health).toBe('full');
  // The larger buffer ends first (Marco, 30 November 2026: «Puffer beenden»), then the other.
  const otherDir = await folder(other);
  await expect.poll(() => pieces(otherDir), { timeout: 15_000 }).toBe(-1);
  // Live goes on from the ring: no window, no buffer segment, the newest segment plays.
  const hb = await beat(second, other);
  expect(hb.state).toBe('live');
  expect(hb.windowStart).toBeUndefined();
  const ring = await media(second, other);
  expect(ring.segments.filter((segment) => BUFFER_SEGMENT.test(segment))).toEqual([]);
  expect(
    (
      await second.get(`/api/v1/live/play/${other.id}/${other.tune}/${ring.segments.at(-1)}`)
    ).status(),
  ).toBe(200);
  // A new tune gets no buffer («Zeitversatz gerade nicht möglich»).
  const tuned = await api.post(`/api/v1/live/sessions/${first.id}/tune`, {
    data: { channelId: channelId['Zeitversatz Eins'] },
  });
  expect(tuned.status()).toBe(200);
  const without = (await tuned.json()) as Session;
  expect(without.timeshift).toEqual(
    expect.objectContaining({ enabled: false, reason: 'storage_full' }),
  );
  expect((await seek(api, without, Date.now())).status()).toBe(404);

  // LA-16 says so, also after «Prüfen» by keyboard.
  await page.goto(`${server.url}/admin/live/storage?tab=storage`);
  await expect(page.getByRole('alert')).toContainText('Der Speicherort «Timeshift» ist voll');
  const check = page
    .getByRole('region', { name: 'Timeshift', exact: true })
    .getByRole('button', { name: 'Prüfen' });
  await resetFocus(page);
  await tabTo(page, check, 60);
  await page.keyboard.press('Enter');
  await expect(page.getByText('Speicherort «Timeshift» geprüft: Voll.')).toBeVisible();
  await expectFocusOn(page, check);
});

// Chromium only (playwright.config.ts): Firefox shows the synthetic picture as «lässt sich nicht
// abspielen», and the error takes the keys.
test('(5) the player of a session without a buffer says why pause does nothing', async () => {
  await holdSegments(page);
  await page.goto(`${server.url}/live/watch/${channelId['Zeitversatz Zwei']}`);
  await expect(page.getByRole('heading', { level: 1, name: '2 Zeitversatz Zwei' })).toBeVisible();
  await page.locator('body').press('k');
  await expect(page.getByText('Zurückspulen ist gerade nicht möglich.')).toBeVisible();
  await expect(page.getByRole('group', { name: 'Zeitversatz' })).toHaveCount(0);
});

test('a profile without the right «Timeshift»: no seek bar, the pause key says why', async () => {
  await json(
    await api.patch(`/api/v1/profiles/${secondProfile}`, { data: { canLiveTimeshift: false } }),
  );
  const viewer = await context.browser()!.newContext({
    locale: 'de-CH',
    timezoneId: 'Europe/Zurich',
    serviceWorkers: 'block',
    storageState: await second.storageState(),
  });
  try {
    const watch = await viewer.newPage();
    await holdSegments(watch);
    await watch.goto(`${server.url}/live/watch/${channelId['Zeitversatz Eins']}`);
    await expect(
      watch.getByRole('heading', { level: 1, name: '1 Zeitversatz Eins' }),
    ).toBeVisible();
    await watch.locator('body').press('k');
    await expect(
      watch.getByText('Anhalten und Zurückspulen sind für dieses Profil nicht freigegeben.'),
    ).toBeVisible();
    await expect(watch.getByRole('group', { name: 'Zeitversatz' })).toHaveCount(0);
  } finally {
    await viewer.close();
  }
});
