import { mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import {
  expect,
  request,
  test,
  type APIRequestContext,
  type BrowserContext,
  type Page,
} from '@playwright/test';
// The type brings the declaration of `window.__slouchcatLiveTimings` along.
import type { LiveZapTiming } from '../src/features/live/player/measure';
import { CSRF } from './catalog';
import { LIVE_SIM_BASE, LIVE_SIM_PORT, MEDIA_DIR } from './env';
import { startFreshServer, type FreshServer } from './fresh-server';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// Live TV stage 3 «Empfang und Umschalten» against the real server and the source simulator
// (concept 28, plan P8 part 2): what admin-live-reception*, admin-live-multicast-targets and
// live-player-reception check against stubs, here once end to end. LA-09 creates a schedule, LA-06
// sets a channel to «Dauerhaft» and it receives without a viewer (LA-09 «Ausnahmen», LA-13); the
// session goes on from a fallback source when the first one breaks off, the toast says so (LS-07,
// AK-L-102 in words) while the measuring hooks write the times of the real server (AK-L-086,
// no target value); a multicast list without a target is «Noch nicht freigegeben» for viewers and
// for a permanent channel, until a /28 of it is confirmed in «Ziele im Heimnetz» (12 4.5, 15 LA-03).
// Rule 8 on every page.
//
// The simulator plays its synthetic channels only (CI makes no live test streams): syn-h264 is the
// first source of «Empfangstest», syn-noaudio its fallback and the stream of «Dauertest». Every
// multicast group is invented, in MCAST-TEST-NET (233.252.0.0/24); nothing connects to it, the
// source has no listening interface. A server of its own (fresh-server.ts); the sources and the
// fault of the simulator are made through the API, everything the spec checks in the browser.

test.describe.configure({ mode: 'serial' });
test.use({ storageState: { cookies: [], origins: [] } });

const OWNER = { email: 'live-empfang@example.test', password: 'live-empfang-0815' };
const GROUP_PORT = 5510;
/** Groups 233.252.0.1 to .20: the /28 from .0 covers 15 of them. */
const GROUPS = Array.from({ length: 20 }, (_, index) => index + 1);
const pad = (n: number) => String(n).padStart(2, '0');

let server: FreshServer;
let api: APIRequestContext;
let context: BrowserContext;
let page: Page;
/** The channels by name. */
const channelId: Record<string, number> = {};

interface Ingest {
  channelId: number;
  state: string;
  reasons?: string[];
  viewers: number;
  error?: string;
}

async function json<T>(response: Awaited<ReturnType<APIRequestContext['get']>>): Promise<T> {
  expect(response.ok(), `${response.url()}: ${await response.text()}`).toBe(true);
  return (await response.json()) as T;
}

/** A fault of the simulator for `channel` (empty: none) and the cut of its connections. */
async function simFault(channel: string, query: string, drop = false) {
  const fault = await fetch(`${LIVE_SIM_BASE}/_sim/channel/${channel}/fault?${query}`, {
    method: 'POST',
  });
  expect(fault.ok).toBe(true);
  if (drop) {
    const cut = await fetch(`${LIVE_SIM_BASE}/_sim/channel/${channel}/drop`, { method: 'POST' });
    expect(cut.ok).toBe(true);
  }
}

/** The open connections of a channel of the simulator (`GET /_sim/stats`). */
async function simOpen(channel: string): Promise<number> {
  const stats = (await (await fetch(`${LIVE_SIM_BASE}/_sim/stats`)).json()) as {
    channels: Record<string, { open: number }>;
  };
  return stats.channels[channel]?.open ?? 0;
}

/** The receivers of LA-13 (listLiveIngests). */
async function ingests(): Promise<Ingest[]> {
  return json<Ingest[]>(await api.get('/api/v1/admin/live/ingests'));
}

async function single(name: string, path: string, single: Record<string, unknown>) {
  return json<{ id: number }>(
    await api.post('/api/v1/admin/live/sources', {
      data: { kind: 'single', name, url: `${LIVE_SIM_BASE}${path}`, single },
    }),
  );
}

test.beforeAll(async ({ browser }) => {
  // The fresh server may reach the run's simulator, nothing else local (start-server.mjs).
  server = await startFreshServer(undefined, {
    SLOUCHCAT_TEST_LIVE_SIM: `127.0.0.1:${LIVE_SIM_PORT}`,
  });
  api = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  const folder = join(MEDIA_DIR, '.e2e', 'LiveEmpfang', 'Filme');
  mkdirSync(folder, { recursive: true });
  writeFileSync(join(folder, 'readme.txt'), 'no media here');
  const setup = await api.post('/api/v1/setup', {
    data: {
      ...OWNER,
      language: 'de',
      library: {
        name: 'Filme',
        kind: 'video',
        roots: [{ path: folder, content: 'movie', providers: ['tmdb'] }],
      },
    },
  });
  expect(setup.status(), await setup.text()).toBe(201);
  await json(await api.post('/api/v1/auth/login', { data: OWNER }));

  // «Empfangstest» with two streams in this rank, «Dauertest» with one.
  await single('Hauptstrom', '/ts/syn-h264', { newChannel: { name: 'Empfangstest', number: 1 } });
  await single('Dauerstrom', '/ts/syn-noaudio', { newChannel: { name: 'Dauertest', number: 2 } });
  for (const channel of (
    await json<{ items: { id: number; name: string }[] }>(
      await api.get('/api/v1/admin/live/channels?limit=10'),
    )
  ).items) {
    channelId[channel.name] = channel.id;
  }
  await single('Ersatzstrom', '/ts/syn-noaudio', { addToChannelId: channelId['Empfangstest'] });
  const detail = await json<{ streams: unknown[] }>(
    await api.get(`/api/v1/admin/live/channels/${channelId['Empfangstest']}`),
  );
  expect(detail.streams).toHaveLength(2);

  context = await browser.newContext({
    locale: 'de-CH',
    serviceWorkers: 'block',
    storageState: await api.storageState(),
  });
  page = await context.newPage();
});

test.afterAll(async () => {
  // The simulator serves the rest of the run: no fault stays behind.
  await simFault('syn-h264', '').catch(() => undefined);
  await context?.close();
  await api?.dispose();
  await server?.stop();
});

test('LA-09: a schedule by keyboard, stored as entered @keyboard', async () => {
  await page.goto(`${server.url}/admin/live/reception?tab=schedules`);
  await expect(page.getByRole('heading', { level: 1, name: 'Empfang' })).toBeVisible();
  await resetFocus(page);
  await tabTo(page, page.getByRole('button', { name: 'Zeitplan anlegen' }).first(), 60);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Zeitplan anlegen' });
  await expectFocusOn(page, dialog.getByRole('textbox', { name: 'Name' }));
  await page.keyboard.type('Frühschicht');
  // Monday to Friday stay chosen; Saturday and Sunday are not.
  const days = dialog.getByRole('toolbar', { name: 'Wochentage' });
  await tabTo(page, days.getByRole('button', { name: 'Montag' }), 10);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, days.getByRole('button', { name: 'Dienstag' }));
  await dialog.getByLabel('Von').fill('05:30');
  await dialog.getByLabel('Bis').fill('08:00');
  const sent = page.waitForResponse(
    (response) =>
      response.url().endsWith('/api/v1/admin/live/schedules') &&
      response.request().method() === 'POST',
  );
  await dialog.getByRole('button', { name: 'Anlegen' }).press('Enter');
  expect((await sent).status()).toBe(201);
  await expect(page.getByText('Zeitplan «Frühschicht» angelegt.')).toBeVisible();
  await expect(dialog).toHaveCount(0);
  const row = page.getByRole('table', { name: 'Zeitpläne' }).getByRole('row', {
    name: /Frühschicht/,
  });
  await expect(row).toBeVisible();

  // The server keeps what the dialog shows.
  const schedules = await json<
    { name: string; windows: { weekdays: number[]; from: string; to: string }[] }[]
  >(await api.get('/api/v1/admin/live/schedules'));
  const stored = schedules.find((schedule) => schedule.name === 'Frühschicht');
  expect(stored?.windows).toEqual([{ weekdays: [1, 2, 3, 4, 5], from: '05:30', to: '08:00' }]);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-06 «Dauerhaft»: the channel receives without a viewer, LA-09 and LA-13 say so @keyboard', async () => {
  const id = channelId['Dauertest'];
  expect((await ingests()).filter((entry) => entry.channelId === id)).toEqual([]);
  await page.goto(`${server.url}/admin/live/channels?edit=${id}`);
  const dialog = page.getByRole('dialog', { name: 'Dauertest' });
  const fold = dialog.getByRole('button', { name: /^Empfang/ });
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await fold.focus();
  await page.keyboard.press('Enter');
  const radios = dialog.getByRole('radiogroup', { name: 'Strategie' });
  const permanent = radios.getByRole('radio', { name: 'Dauerhaft' });
  await radios.getByRole('radio', { name: 'Standard (bei Bedarf)' }).focus();
  await expectVisibleFocus(page);
  for (let presses = 0; presses < 5; presses += 1) {
    if (await permanent.isChecked()) break;
    await page.keyboard.press('ArrowDown');
  }
  await expect(permanent).toBeChecked();
  await expectFocusOn(page, permanent);
  await dialog.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(page.getByText('«Dauertest» ist gespeichert.')).toBeVisible();

  // A receiver with the hold reason «permanent» and no viewer. The 5 s of 04 6.2 are the bound of
  // TestLiveReceptionThroughTheAPI on the server; the 15 s here leave room for a loaded runner and
  // promise no time.
  await expect
    .poll(
      async () =>
        (await ingests())
          .filter((entry) => entry.channelId === id)
          .map((entry) => ({
            state: entry.state,
            permanent: entry.reasons?.includes('permanent'),
          })),
      { timeout: 15_000 },
    )
    .toEqual([{ state: 'running', permanent: true }]);
  expect(await simOpen('syn-noaudio')).toBeGreaterThanOrEqual(1);

  await page.goto(`${server.url}/admin/live/reception?tab=exceptions`);
  const table = page.getByRole('table', { name: 'Sender mit eigener Strategie' });
  await expect(table.getByRole('row', { name: /2 Dauertest/ })).toContainText('Dauerhaft');
  await page.goto(`${server.url}/admin/live/streams`);
  const streams = page.getByRole('table', { name: 'Laufende Eingänge' });
  await expect(streams.getByRole('row', { name: /2 Dauertest/ })).toContainText('Dauerhaft');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-07: the first source breaks off, the session goes on from the fallback and the player says so; the hooks write the times', async () => {
  // A measuring run creates the buffer before the page loads (05 8.5, AK-L-086).
  await page.addInitScript(() => {
    window.__slouchcatLiveTimings = [];
  });
  let creates = 0;
  page.on('request', (request) => {
    if (request.method() === 'POST' && new URL(request.url()).pathname === '/api/v1/live/sessions')
      creates += 1;
  });
  const id = channelId['Empfangstest'];
  await page.goto(`${server.url}/live/watch/${id}`);
  await expect(page.getByRole('heading', { level: 1, name: '1 Empfangstest' })).toBeVisible();
  // The receiver plays from the first source in rank.
  await expect
    .poll(async () => (await ingests()).find((entry) => entry.channelId === id)?.viewers, {
      timeout: 15_000,
    })
    .toBe(1);
  await expect.poll(() => simOpen('syn-h264')).toBe(1);

  // The hooks: t0, the answer with the partial times of this server, never shown. The entry lands
  // once the answer is read. No t1: the synthetic channels carry no picture a browser can decode.
  const read = () => page.evaluate(() => window.__slouchcatLiveTimings ?? []);
  await expect.poll(async () => (await read()).length).toBe(1);
  const timings: LiveZapTiming[] = await read();
  expect(timings.map(({ channelId, direction }) => ({ channelId, direction }))).toEqual([
    { channelId: id, direction: 'direct' },
  ]);
  const [timing] = timings;
  expect(timing.answered).toBeGreaterThanOrEqual(timing.t0);
  expect(Object.keys(timing.server ?? {})).toContain('total');
  for (const value of Object.values(timing.server ?? {})) expect(value).toBeGreaterThanOrEqual(0);
  await expect(page.getByText(/dur=/)).toHaveCount(0);

  // syn-h264 answers 503 from now on and its connection breaks off (plan 6 (3)). The toast comes
  // with the heartbeat, also while the browser shows that it cannot decode the synthetic picture;
  // the sign in the info needs a playing picture and is checked against stubs
  // (live-player-reception.spec.ts).
  try {
    await simFault('syn-h264', 'status=503', true);
    const toast = page
      .getByRole('status')
      .filter({ hasText: 'Auf eine Ersatzquelle umgeschaltet.' });
    await expect(toast).toBeVisible({ timeout: 30_000 });
    // The viewer stays in his session: no second one, the receiver on the fallback.
    await expect.poll(() => simOpen('syn-h264')).toBe(0);
    await expect
      .poll(async () => (await ingests()).find((entry) => entry.channelId === id)?.viewers)
      .toBe(1);
    expect(creates).toBe(1);
  } finally {
    await simFault('syn-h264', '');
  }
  const events = await json<{ items: { kind: string }[] }>(
    await api.get(`/api/v1/admin/live/events?channelId=${id}&limit=50`),
  );
  expect(events.items.map((event) => event.kind)).toContain('source_switched');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('a multicast list without a target: «Noch nicht freigegeben», then a /28 confirmed by keyboard @keyboard', async () => {
  const upload = await json<{ uploadId: string }>(
    await api.put('/api/v1/admin/live/uploads/m3u', {
      headers: { 'Content-Type': 'application/octet-stream' },
      data: Buffer.from(
        [
          '#EXTM3U',
          ...GROUPS.flatMap((n) => [
            `#EXTINF:-1 tvg-id="gruppe${pad(n)}.invalid",Gruppensender ${pad(n)}`,
            `udp://@233.252.0.${n}:${GROUP_PORT}`,
          ]),
          '',
        ].join('\n'),
      ),
    }),
  );
  const source = await json<{ id: number }>(
    await api.post('/api/v1/admin/live/sources', {
      data: { kind: 'm3u_file', name: 'Gruppenliste', uploadId: upload.uploadId },
    }),
  );
  const notPermitted = async () =>
    (
      await json<{ counts: { notPermitted?: number } }>(
        await api.get(`/api/v1/admin/live/sources/${source.id}`),
      )
    ).counts.notPermitted;
  await expect.poll(notPermitted, { timeout: 20_000 }).toBe(GROUPS.length);
  const ids = Object.fromEntries(
    (
      await json<{ items: { id: number; name: string }[] }>(
        await api.get('/api/v1/admin/live/channels?q=Gruppensender&limit=50'),
      )
    ).items.map((channel) => [channel.name, channel.id]),
  );

  // A permanent channel of the list waits and connects nowhere (LA-13 says why).
  const first = ids['Gruppensender 01'];
  await json(
    await api.patch(`/api/v1/admin/live/channels/${first}`, { data: { strategy: 'permanent' } }),
  );
  const state = async () => (await ingests()).find((entry) => entry.channelId === first)?.state;
  await expect.poll(state, { timeout: 15_000 }).toBe('not_permitted');

  // Viewers: «Noch nicht freigegeben», in the list and in the player.
  await page.goto(`${server.url}/live/channels?q=Gruppensender`);
  const list = page.getByRole('list', { name: 'Sender von Live-TV' });
  const one = list.getByRole('link', { name: /Gruppensender 01 Einschalten/ });
  const sixteen = list.getByRole('link', { name: /Gruppensender 16 Einschalten/ });
  await expect(one).toContainText('Noch nicht freigegeben');
  await expect(sixteen).toContainText('Noch nicht freigegeben');

  // LA-03: the networks /28 and the port of the list (ninth addendum to question 37), never a group
  // of it; the steps for groups.
  await page.goto(`${server.url}/admin/live/sources/${source.id}#heimnetz`);
  const waiting = page.getByRole('region', { name: 'Ziele im Heimnetz ausserhalb der Freigabe' });
  const rows = waiting.getByRole('list', { name: 'Netze und Ports ausserhalb der Freigabe' });
  await expect(rows.getByRole('listitem')).toHaveText([
    `UDP/RTP · 233.252.0.0/28 · Port ${GROUP_PORT}15 Sender`,
    `UDP/RTP · 233.252.0.16/28 · Port ${GROUP_PORT}5 Sender`,
  ]);
  await expect(waiting).toContainText(`${GROUPS.length} Sender`);
  expect(await page.locator('main').innerText()).not.toMatch(/233\.252\.0\.\d+:/);
  const host = page.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' });
  await expect(host).toHaveValue('');

  // The /28 from .0 with its second confirmation, then the confirmation and «Speichern».
  await resetFocus(page);
  await tabTo(page, host, 60);
  await tabTo(page, page.getByRole('button', { name: 'Netz statt Adresse …' }), 6);
  await page.keyboard.press('Enter');
  const net = page.getByRole('textbox', { name: 'Netz', exact: true });
  await net.focus();
  await page.keyboard.type('233.252.0.0/28');
  await expect(page.getByRole('textbox', { name: 'Port oder Bereich' })).toHaveValue(
    String(GROUP_PORT),
  );
  await page.keyboard.press('Enter');
  const take = page.getByRole('button', { name: 'Als Ziel übernehmen' });
  await expect(take).toBeDisabled();
  await tabTo(
    page,
    page.getByRole('checkbox', { name: /Ich gebe 16 Adressen und 1 Port frei/ }),
    8,
  );
  await page.keyboard.press('Space');
  await tabTo(page, take, 4);
  await page.keyboard.press('Enter');
  await expectFocusOn(page, host);
  await tabTo(page, page.getByRole('checkbox', { name: /Mit dieser Freigabe darf/ }), 14);
  await page.keyboard.press('Space');
  const save = page.getByRole('button', { name: 'Speichern' });
  await tabTo(page, save, 24);
  await page.keyboard.press('Enter');
  // The source is on and the /28 is a confirmed UDP target: without a listening interface the
  // server refuses the save (S-13, seventh addendum to question 37, point 8, Z-8b), and the form
  // says it at the field of the interface, with the focus there.
  const iface = page.getByRole('combobox', { name: 'Schnittstelle für UDP, RTP und Multicast' });
  await expect(
    page.getByRole('alert').filter({ hasText: 'Wähle zuerst eine Schnittstelle.' }),
  ).toBeVisible();
  await expectFocusOn(page, iface);
  // The loopback of the test build listens (loopbackListen, the release build refuses it, A-7).
  await iface.selectOption('lo');
  await tabTo(page, save, 24);
  await page.keyboard.press('Enter');
  const rest = GROUPS.length - 15;
  await expect(
    page.getByRole('status').filter({
      hasText: `«Gruppenliste» ist gespeichert. ${rest} Sender sind noch nicht freigegeben.`,
    }),
  ).toBeVisible();
  await expect(waiting).toContainText(`${rest} Sender`);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);

  // The server agrees: 5 groups wait, and the permanent channel is no longer «not permitted» but
  // keeps its receiver, which now listens on the chosen interface (no sender sends there; how it
  // fares is not this test's business). Viewers see only .16 to .20 locked.
  await expect.poll(notPermitted, { timeout: 10_000 }).toBe(rest);
  const receiver = async () => (await ingests()).find((ingest) => ingest.channelId === first);
  const kept = async () => {
    const state = (await receiver())?.state;
    return state !== undefined && state !== 'not_permitted';
  };
  await expect.poll(kept, { timeout: 15_000 }).toBe(true);
  await page.goto(`${server.url}/live/channels?q=Gruppensender`);
  await expect(sixteen).toContainText('Noch nicht freigegeben');
  await expect(one).toBeVisible();
  await expect(one).not.toContainText('freigegeben');
});
