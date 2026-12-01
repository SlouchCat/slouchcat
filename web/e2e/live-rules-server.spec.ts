import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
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
import type { components } from '@slouchcat/api-client';
import { CSRF } from './catalog';
import { LIVE_SIM_BASE, LIVE_SIM_PORT, MEDIA_DIR } from './env';
import { startFreshServer, type FreshServer } from './fresh-server';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';

// Live TV stage 6 «Serien und wiederkehrende Aufnahmen» against the real server and the source
// simulator (concept 28, plan of stage 6, P7): the set «serien» of the simulator (five days from
// today in Zurich time, «Testserie Beta» at 20:15 with season and episode, its rerun at 23:30) as a
// url source, mapped by hand to a channel of the simulator. Then by keyboard: LS-06 «Serie
// aufnehmen» opens LD-02, the series plans its airings from the real guide and they show in LS-11
// «Serien» and «Termine»; an appointment is left out and does not come back when the rule is
// planned again; a changed pre-roll reaches the planned appointments; the series ends with its
// recordings kept. A recurring rule through LD-03 plans 14 days. The primary profile reads the rule
// of a profile with an age limit only (LS-14, AK-L-364). Rule 8.
//
// The server has no clock of its own for tests: the guide starts today (UTC midnight), the
// assertions take the third evening (two days ahead) and wait for conditions, never for a time.

test.describe.configure({ mode: 'serial' });
test.use({ storageState: { cookies: [], origins: [] } });

type Schemas = components['schemas'];

const OWNER = { email: 'live-serien@example.test', password: 'live-serien-0815' };
const GB = 1_000_000_000;
const HOUR = 3_600_000;
/** The test free space: 400 GB of 1000 GB. */
const ROOMY = `${400 * GB} ${1000 * GB}`;
/** The alias of the guide in the run's simulator, of this spec alone. */
const ALIAS = 'e2e-serien';
const CHANNEL = 'Serienkanal Eins';
const TITLE = 'Testserie Beta';

let server: FreshServer;
let api: APIRequestContext;
let child: APIRequestContext;
let context: BrowserContext;
let page: Page;
let freeDir: string;
let channel = 0;
let childProfile = 0;
/** UTC midnight of today, the first day of the guide. */
let base = 0;

async function json<T>(response: APIResponse): Promise<T> {
  expect(response.ok(), `${response.url()}: ${await response.text()}`).toBe(true);
  return (await response.json()) as T;
}

test.beforeAll(async ({ browser }) => {
  base = Math.floor(Date.now() / (24 * HOUR)) * 24 * HOUR;
  const at = new Date(base).toISOString().replace(/\.\d{3}Z$/, 'Z');
  const guide = await fetch(`${LIVE_SIM_BASE}/_sim/epg/${ALIAS}?guide=serien&base=${at}`, {
    method: 'POST',
  });
  expect(guide.ok, await guide.text()).toBe(true);

  freeDir = mkdtempSync(join(tmpdir(), 'slouchcat-e2e-free-'));
  const freeFile = join(freeDir, 'free');
  writeFileSync(freeFile, ROOMY);
  // The zone of the server is the zone of the rules (Z-15); the sandbox keeps «Aufnahmen» in the
  // cache (Z-2).
  server = await startFreshServer(undefined, {
    SLOUCHCAT_TEST_LIVE_SIM: `127.0.0.1:${LIVE_SIM_PORT}`,
    SLOUCHCAT_TEST_LIVE_FREE: freeFile,
    SLOUCHCAT_SANDBOX: 'on',
    TZ: 'Europe/Zurich',
  });
  api = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  const folder = join(MEDIA_DIR, '.e2e', 'LiveSerien', 'Filme');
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

  // The location «Aufnahmen» below the cache, the one channel of the simulator.
  const [candidate] = await json<{ path: string }[]>(
    await api.get('/api/v1/admin/live/storage/candidates?role=recordings'),
  );
  await json(
    await api.put('/api/v1/admin/live/storage/recordings', { data: { path: candidate.path } }),
  );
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
  channel =
    (
      await json<{ items: { id: number; name: string }[] }>(
        await api.get('/api/v1/admin/live/channels?limit=10'),
      )
    ).items.find((item) => item.name === CHANNEL)?.id ?? 0;
  expect(channel).toBeGreaterThan(0);

  // The guide «serien» as a url source; its channel serien-1 mapped by hand to the channel. The
  // mapping reads the file again, then the programmes of the third evening are in the guide.
  const created = await api.post('/api/v1/admin/live/epg/sources', {
    data: {
      kind: 'url',
      name: 'Simulator serien',
      url: `${LIVE_SIM_BASE}/epg/${ALIAS}.xml`,
    } satisfies Schemas['LiveEpgSourceWrite'],
  });
  expect(created.status(), await created.text()).toBe(201);
  const source = ((await created.json()) as Schemas['LiveEpgSource']).id;
  await expect
    .poll(
      async () =>
        (
          await json<Schemas['LiveEpgSource'][]>(await api.get('/api/v1/admin/live/epg/sources'))
        ).find((entry) => entry.id === source)?.counts.channels,
      { timeout: 20_000 },
    )
    .toBe(2);
  await json(
    await api.put(`/api/v1/admin/live/epg/mappings/${channel}`, {
      data: { mode: 'manual', epgSourceId: source, xmltvId: 'serien-1.livetest' },
    }),
  );
  await expect.poll(async () => (await third()).length, { timeout: 20_000 }).toBeGreaterThan(0);

  // A profile with an age limit, «Live-TV» and «Aufnahmen», in a session of its own.
  childProfile = (
    await json<{ id: number }>(
      await api.post('/api/v1/profiles', {
        data: { name: 'Mia', maxRating: 12, canLiveTv: true, canLiveRecord: true },
      }),
    )
  ).id;
  child = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  await json(await child.post('/api/v1/auth/login', { data: OWNER }));
  await json(await child.post(`/api/v1/auth/profiles/${childProfile}/select`));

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
  await child?.dispose();
  await api?.dispose();
  await server?.stop();
  if (freeDir) rmSync(freeDir, { recursive: true, force: true });
});

/** The airings of «Testserie Beta» on the third evening (20:15 and 23:30 in Zurich), by start. */
async function third(): Promise<Schemas['LiveProgrammeBrief'][]> {
  const from = base + 2 * 24 * HOUR + 17 * HOUR;
  const guide = await api.get(`/api/v1/live/guide?from=${from}&to=${from + 6 * HOUR}&limit=10`);
  if (!guide.ok()) return [];
  const rows = ((await guide.json()) as Schemas['LiveGuide']).rows;
  return rows
    .filter((row) => row.channel.id === channel)
    .flatMap((row) => row.programmes)
    .filter((programme) => programme.title === TITLE);
}

/** The appointments of a rule that are planned, by start. */
async function scheduled(ruleId: string): Promise<Schemas['LiveRecordingBrief'][]> {
  const page = await json<Schemas['LiveRecordingPage']>(
    await api.get(`/api/v1/live/recordings?view=upcoming&ruleId=${ruleId}&limit=100`),
  );
  return page.items.filter((item) => item.state === 'scheduled');
}

async function rules(kind: 'series' | 'recurring', session = api): Promise<Schemas['LiveRule'][]> {
  return (await json<Schemas['LiveRulePage']>(await session.get(`/api/v1/live/rules?kind=${kind}`)))
    .items;
}

test('a series from LS-06 plans from the guide, LS-11 shows it, a left-out appointment stays out, the pre-roll changes, the series ends @keyboard', async () => {
  // LS-06 of the third evening: «Serie aufnehmen» by keyboard opens LD-02.
  const [airing] = await third();
  await page.goto(`${server.url}/live/programs/${encodeURIComponent(airing.ref)}`);
  await expect(page.getByRole('heading', { level: 1, name: TITLE })).toBeVisible();
  const record = page.getByRole('button', { name: 'Serie aufnehmen' });
  await resetFocus(page);
  await tabTo(page, record, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Serie aufnehmen' });
  await expect(
    dialog.getByText(`Slouchcat nimmt jede Sendung mit dem Titel «${TITLE}» auf.`),
  ).toBeVisible();
  await expect(
    dialog.getByText(
      'Folgen werden erkannt (Staffel und Folge). Schon aufgenommene Folgen werden übersprungen.',
    ),
  ).toBeVisible();
  await tabTo(page, dialog.getByRole('button', { name: 'Serie aufnehmen' }), 60);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText(`Serienaufnahme «${TITLE}» angelegt.`)).toBeVisible();

  // The series plans every episode once from the real guide, the chosen airing among them.
  const [series] = await rules('series');
  expect(series).toMatchObject({
    kind: 'series',
    name: TITLE,
    channelId: channel,
    tz: 'Europe/Zurich',
  });
  expect(series.episodesDetectable).toBe(true);
  const planned = await scheduled(series.id);
  expect(planned.map((entry) => entry.start)).toContain(airing.start);
  expect(planned.length).toBeGreaterThanOrEqual(3);
  expect(planned.every((entry) => entry.kind === 'rule' && entry.ruleId === series.id)).toBe(true);

  // LS-11 «Serien»: the row with its numbers; opened, its next appointments.
  await page.goto(`${server.url}/live/scheduled?tab=series`);
  await expect(page.getByRole('tab', { name: /Serien/ })).toHaveAttribute('aria-selected', 'true');
  const row = page.getByRole('button', { name: TITLE, exact: true });
  await resetFocus(page);
  await tabTo(page, row, 60);
  await page.keyboard.press('Enter');
  await expect(row).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText(`${planned.length} Termine geplant`, { exact: false })).toBeVisible();
  await expect(
    page.getByText(new RegExp(`20:15–21:00 · ${CHANNEL} · ${TITLE}`)).first(),
  ).toBeVisible();

  // LS-11 «Termine»: the first appointment of the series is left out (LD-06), it does not come
  // back when the rule plans again (AK-L-196).
  await page.goto(`${server.url}/live/scheduled`);
  await expect(page.getByRole('cell', { name: 'Serie', exact: true }).first()).toBeVisible();
  const first = planned[0];
  const cancel = page.getByRole('button', { name: `«${TITLE}» nicht aufnehmen` }).first();
  await resetFocus(page);
  await tabTo(page, cancel, 80);
  await page.keyboard.press('Enter');
  const leave = page.getByRole('dialog', { name: 'Aufnahme nicht machen?' });
  await expectFocusOn(page, leave.getByRole('button', { name: 'Behalten' }));
  await expect(leave.getByRole('radio', { name: 'Nur diesen Termin auslassen' })).toBeChecked();
  await leave.getByRole('button', { name: 'Nicht aufnehmen' }).click();
  await expect(leave).toHaveCount(0);
  await expect(page.getByText('Der Termin wird ausgelassen und kommt nicht wieder.')).toBeVisible();
  const skipped = await json<Schemas['LiveRecording']>(
    await api.get(`/api/v1/live/recordings/${first.id}`),
  );
  expect(skipped).toMatchObject({ state: 'cancelled', cancelReason: 'skipped' });

  // LD-02 «Ändern» on LS-11: the pre-roll goes to 5 minutes; the planned appointments take it, the
  // left-out one stays out.
  await page.goto(`${server.url}/live/scheduled?tab=series`);
  const edit = page.getByRole('button', { name: `«${TITLE}» ändern` });
  await resetFocus(page);
  await tabTo(page, edit, 60);
  await page.keyboard.press('Enter');
  const change = page.getByRole('dialog', { name: 'Serienaufnahme ändern' });
  await change.getByLabel('Vorlauf', { exact: true }).selectOption('5');
  await change.getByRole('button', { name: 'Speichern' }).click();
  await expect(change).toHaveCount(0);
  await expect(page.getByText(`Serienaufnahme «${TITLE}» gespeichert.`)).toBeVisible();
  await expect
    .poll(async () => (await scheduled(series.id)).map((entry) => entry.preMinutes))
    .toEqual(planned.slice(1).map(() => 5));
  expect((await scheduled(series.id)).map((entry) => entry.start)).not.toContain(first.start);

  // LD-06: the series ends, its recordings kept; the appointments go, the rule is gone.
  const end = page.getByRole('button', { name: `«${TITLE}» beenden` });
  await resetFocus(page);
  await tabTo(page, end, 60);
  await page.keyboard.press('Enter');
  const ending = page.getByRole('dialog', { name: 'Serienaufnahme beenden' });
  // The series has no recording yet, so there is nothing to choose: it ends keeping (Z-8).
  await expect(
    ending.getByText(`${planned.length - 1} geplante Termine entfallen.`, { exact: false }),
  ).toBeVisible();
  await expect(ending.getByRole('radio')).toHaveCount(0);
  await expectFocusOn(page, ending.getByRole('button', { name: 'Behalten' }));
  const ended = page.waitForRequest(
    (req) => req.method() === 'DELETE' && req.url().includes(`/api/v1/live/rules/${series.id}`),
  );
  await ending.getByRole('button', { name: 'Beenden' }).click();
  expect((await ended).url()).not.toContain('recordings=delete');
  await expect(ending).toHaveCount(0);
  await expect(page.getByText(`Serienaufnahme «${TITLE}» beendet.`)).toBeVisible();
  expect((await api.get(`/api/v1/live/rules/${series.id}`)).status()).toBe(404);
  expect(await rules('series')).toHaveLength(0);
  await expect(page.getByText('Keine Serienaufnahmen.')).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('a recurring rule through LD-03 plans 14 days on the channel @keyboard', async () => {
  await page.goto(`${server.url}/live/scheduled?tab=recurring`);
  const create = page.getByRole('button', { name: 'Neue Aufnahme' }).first();
  await resetFocus(page);
  await tabTo(page, create, 40);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Manuelle Aufnahme' });
  await expect(dialog.getByRole('radio', { name: 'täglich' })).toBeChecked();
  await dialog.getByLabel('Sender', { exact: true }).selectOption(String(channel));
  await dialog.getByLabel('Beginn', { exact: true }).fill('06:10');
  await dialog.getByLabel('Dauer in Minuten').fill('20');
  await expect(dialog.getByLabel('Name', { exact: true })).toHaveValue(`${CHANNEL}, täglich 06:10`);
  await dialog.getByRole('button', { name: 'Aufnahme planen' }).click();
  await expect(dialog).toHaveCount(0);

  const [rule] = await rules('recurring');
  expect(rule).toMatchObject({
    kind: 'recurring',
    channelId: channel,
    startLocal: '06:10',
    durationMinutes: 20,
  });
  const planned = await scheduled(rule.id);
  expect(planned.length).toBeGreaterThanOrEqual(13);
  expect(planned.length).toBeLessThanOrEqual(15);
  await expect(page.getByText(/täglich ab 06:10, 20 Min\./)).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-14: the primary profile reads the rule of a profile with an age limit only (AK-L-364) @keyboard', async () => {
  // The child's own recurring rule, through its own session.
  const made = await child.post('/api/v1/live/rules', {
    data: {
      kind: 'recurring',
      channelId: channel,
      weekdays: [6],
      startLocal: '09:00',
      durationMinutes: 30,
      name: 'Samstagmorgen',
    },
  });
  expect([200, 201]).toContain(made.status());
  const own = (await made.json()) as Schemas['LiveRule'];
  // The primary profile: read only through the API, every change the 404 of an unknown rule.
  const read = await json<Schemas['LiveRule']>(await api.get(`/api/v1/live/rules/${own.id}`));
  expect(read.ownedByOtherProfile?.profileId).toBe(childProfile);
  expect(read.actions).toEqual({ edit: false, delete: false, clearEpisodes: false });
  for (const response of [
    await api.patch(`/api/v1/live/rules/${own.id}`, { data: { keepLast: 1 } }),
    await api.delete(`/api/v1/live/rules/${own.id}`),
  ]) {
    expect(response.status()).toBe(404);
  }

  // LS-14: the rule of Mia, opened, without «Ändern», «Beenden» or «Gedächtnis leeren».
  await page.goto(`${server.url}/live/recordings/profiles`);
  const fold = page.getByRole('button', { name: /^Mia/ });
  await resetFocus(page);
  await tabTo(page, fold, 40);
  await page.keyboard.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText('Planungen ändert nur Mia selbst.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Samstagmorgen', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: /ändern|beenden|Gedächtnis/ })).toHaveCount(0);
  expect((await child.get(`/api/v1/live/rules/${own.id}`)).status()).toBe(200);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});
