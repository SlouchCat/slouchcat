import { rmSync, mkdtempSync, writeFileSync, mkdirSync } from 'node:fs';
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
import { expectNoFocusTrap, resetFocus } from './keyboard';

// Live TV stage 5 «Aufnahmen» against the real server and the source simulator (concept 28, plan
// P12): the server in sandbox mode (Z-2: the only location «Aufnahmen» is <cache>/live/recordings,
// listed by the candidates of the role), an instant recording that records the simulator, cannot
// be deleted while it runs and is «fertig» once stopped, the library that refuses the location as
// a root (AK-L-148, the hook of main), and the pages that show it: LA-16 with the real location,
// LS-08 and LS-09 with the real recording, LS-10 that opens a live session of the recording. The
// synthetic channels of the simulator carry no picture a browser decodes, so LS-10 is checked up
// to the session and its list; the picture is live-player-recording.spec.ts against stubs.
//
// A server of its own (fresh-server.ts). The owner has «Live-TV» and «Aufnahmen» from the factory
// (RD-05). SLOUCHCAT_BROWSE_ROOTS is «/»: every folder may be a library root by that rule, so only
// the hook of the recordings refuses the location.

test.describe.configure({ mode: 'serial' });
test.use({ storageState: { cookies: [], origins: [] } });

const OWNER = { email: 'live-aufnahmen@example.test', password: 'live-aufnahmen-0815' };
const GB = 1_000_000_000;
/** The test free space: 400 GB of 1000 GB, the reserve of the factory 5 % (50 GB). */
const ROOMY = `${400 * GB} ${1000 * GB}`;
const CHANNEL = 'Aufnahme Eins';

let server: FreshServer;
let api: APIRequestContext;
let context: BrowserContext;
let page: Page;
let freeDir: string;
let channel = 0;
let location = '';
let recording = '';

interface Recording {
  id: string;
  state: string;
  bytes?: number;
  title: string;
  actions: { play: boolean; delete: boolean; stop: boolean };
}

async function json<T>(response: APIResponse): Promise<T> {
  expect(response.ok(), `${response.url()}: ${await response.text()}`).toBe(true);
  return (await response.json()) as T;
}

async function get(id: string): Promise<Recording> {
  return json<Recording>(await api.get(`/api/v1/live/recordings/${id}`));
}

test.beforeAll(async ({ browser }) => {
  freeDir = mkdtempSync(join(tmpdir(), 'slouchcat-e2e-free-'));
  const freeFile = join(freeDir, 'free');
  writeFileSync(freeFile, ROOMY);
  server = await startFreshServer(undefined, {
    SLOUCHCAT_TEST_LIVE_SIM: `127.0.0.1:${LIVE_SIM_PORT}`,
    SLOUCHCAT_TEST_LIVE_FREE: freeFile,
    SLOUCHCAT_SANDBOX: 'on',
    SLOUCHCAT_BROWSE_ROOTS: '/',
  });
  api = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  const library = join(MEDIA_DIR, '.e2e', 'LiveAufnahmen', 'Filme');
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
  await json(
    await api.post('/api/v1/admin/live/sources', {
      data: {
        kind: 'single',
        name: CHANNEL,
        url: `${LIVE_SIM_BASE}/ts/syn-h264`,
        single: { newChannel: { name: CHANNEL, number: 1 } },
      },
    }),
  );
  const channels = await json<{ items: { id: number; name: string }[] }>(
    await api.get('/api/v1/admin/live/channels?limit=10'),
  );
  channel = channels.items.find((item) => item.name === CHANNEL)?.id ?? 0;
  expect(channel).toBeGreaterThan(0);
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
  await api?.dispose();
  await server?.stop();
  if (freeDir) rmSync(freeDir, { recursive: true, force: true });
});

/** The location «Aufnahmen» below the cache (Z-2, Z-3): set up once, by its candidate. */
async function setUpLocation(): Promise<string> {
  if (location) return location;
  const candidates = await json<{ path: string }[]>(
    await api.get('/api/v1/admin/live/storage/candidates?role=recordings'),
  );
  expect(candidates).toHaveLength(1);
  expect(candidates[0].path).toMatch(/\/cache\/live\/recordings$/);
  await json(
    await api.put('/api/v1/admin/live/storage/recordings', {
      data: { path: candidates[0].path },
    }),
  );
  location = candidates[0].path;
  return location;
}

/** An instant recording of the simulator, stopped once it has data («fertig», 11 3.6). */
async function finishedRecording(): Promise<string> {
  if (recording) return recording;
  await setUpLocation();
  const created = await api.post('/api/v1/live/recordings', {
    data: { kind: 'instant', channelId: channel, until: 'until_stopped' },
  });
  expect(created.status(), await created.text()).toBe(201);
  const id = ((await created.json()) as { recording: Recording }).recording.id;
  await expect
    .poll(async () => (await get(id)).bytes ?? 0, { timeout: 30_000 })
    .toBeGreaterThan(188 * 1000);
  const stopped = await json<Recording>(await api.post(`/api/v1/live/recordings/${id}/stop`));
  expect(stopped.state).toBe('completed');
  recording = id;
  return id;
}

test('the location «Aufnahmen» in sandbox mode: one candidate below the cache (Z-2)', async () => {
  // Without a location an instant recording is refused at once (Z-3, Z-24).
  const refused = await api.post('/api/v1/live/recordings', {
    data: { kind: 'instant', channelId: channel, until: 'until_stopped' },
  });
  expect(refused.status()).toBe(503);
  expect(((await refused.json()) as { code: string }).code).toBe('live_storage_unavailable');
  const path = await setUpLocation();
  const storage = await json<{ locations: { role: string; path: string; health: string }[] }>(
    await api.get('/api/v1/admin/live/storage'),
  );
  expect(storage.locations.find((l) => l.role === 'recordings')?.path).toBe(path);
  // A folder outside the cache: 409 sandbox, nothing is written there (rule 13).
  const outside = await api.post('/api/v1/admin/live/storage/recordings/validate', {
    data: { path: join(MEDIA_DIR, '.e2e', 'LiveAufnahmen') },
  });
  expect(outside.status()).toBe(409);
});

test('an instant recording records the simulator, runs, stops as «fertig» (AK-L-012, 11 3.6)', async () => {
  await setUpLocation();
  const created = await api.post('/api/v1/live/recordings', {
    data: { kind: 'instant', channelId: channel, until: 'until_stopped' },
  });
  expect(created.status(), await created.text()).toBe(201);
  const id = ((await created.json()) as { recording: Recording }).recording.id;
  await expect
    .poll(async () => (await get(id)).bytes ?? 0, { timeout: 30_000 })
    .toBeGreaterThan(188 * 1000);
  // A running recording is never deleted, it is stopped first (08 3.5).
  const running = await api.delete(`/api/v1/live/recordings/${id}`);
  expect(running.status()).toBe(409);
  const stopped = await json<Recording>(await api.post(`/api/v1/live/recordings/${id}/stop`));
  expect(stopped.state).toBe('completed');
  expect(stopped.actions.play).toBe(true);
  recording = id;
});

test('the library refuses the location «Aufnahmen» as a root (AK-L-148)', async () => {
  const path = await setUpLocation();
  const created = await api.post('/api/v1/admin/libraries', {
    data: {
      name: 'Aufnahmen als Bibliothek',
      kind: 'video',
      roots: [{ path, content: 'movie', providers: ['tmdb'] }],
    },
  });
  expect(created.status(), await created.text()).toBe(422);
  expect(await created.text()).toContain('library_path_invalid');
  const libraries = await json<{ name: string }[]>(await api.get('/api/v1/admin/libraries'));
  expect(libraries.map((l) => l.name)).not.toContain('Aufnahmen als Bibliothek');
});

test('LA-16 shows the real location «Aufnahmen» @keyboard', async () => {
  const path = await setUpLocation();
  await page.goto(`${server.url}/admin/live/storage?tab=storage`);
  const card = page.getByRole('region', { name: 'Aufnahmen', exact: true });
  await expect(card).toContainText(path);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-08, LS-09 and LS-10 with the recording of the real server @keyboard', async () => {
  const id = await finishedRecording();
  const detail = await get(id);
  await page.goto(`${server.url}/live/recordings`);
  await expect(page.getByRole('heading', { level: 1, name: 'Meine Aufnahmen' })).toBeVisible();
  await expect(page.getByRole('main')).toContainText(detail.title);
  await page.goto(`${server.url}/live/recordings/${id}`);
  await expect(page.getByRole('heading', { level: 1, name: detail.title })).toBeVisible();
  // LS-10: the player opens a live session of kind recording and loads its finished list.
  const session = page.waitForResponse(
    (res) => res.url().endsWith('/api/v1/live/sessions') && res.request().method() === 'POST',
  );
  const list = page.waitForResponse((res) => /\/live\/play\/.+\/media\.m3u8/.test(res.url()));
  await page.goto(`${server.url}/live/recordings/${id}/play?from=start`);
  const created = await session;
  expect(created.status()).toBe(201);
  expect(created.request().postDataJSON()).toMatchObject({ recordingId: id });
  expect(((await created.json()) as { kind: string }).kind).toBe('recording');
  const media = await list;
  expect(media.status()).toBe(200);
  expect(await media.text()).toContain('#EXT-X-ENDLIST');
  await expect(page.getByRole('heading', { name: detail.title }).first()).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('the deletion ends the playback and the recording is gone (SM-36)', async () => {
  const id = await finishedRecording();
  const session = await api.post('/api/v1/live/sessions', {
    data: { recordingId: id, capabilities: { video: ['h264'], audio: ['aac'], hls: 'mse' } },
  });
  expect(session.status(), await session.text()).toBe(201);
  const sid = ((await session.json()) as { id: string }).id;
  expect((await api.delete(`/api/v1/live/recordings/${id}`)).status()).toBe(204);
  expect((await api.get(`/api/v1/live/recordings/${id}`)).status()).toBe(404);
  await expect
    .poll(
      async () =>
        (
          await api.post(`/api/v1/live/sessions/${sid}/heartbeat`, { data: { playing: true } })
        ).status(),
      { timeout: 10_000, intervals: [2_100] },
    )
    .toBe(410);
  recording = '';
});
