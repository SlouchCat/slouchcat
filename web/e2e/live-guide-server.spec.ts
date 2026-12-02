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
import type { components } from '@slouchcat/api-client';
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

// Live TV stage 2 against the real server and the source simulator (concept 28, plan P10 part 2):
// what admin-live-epg, admin-live-epg-mapping, live-guide, live-programme and notifications-live
// check against stubs, here once end to end. The list valid-100 of the simulator (tvg-ids
// testsender-001.livetest and on) and its XMLTV guide «klein» (5 channels with those ids, two days)
// as a url source; the import on the pool epg maps the five channels by tvg-id. Then by keyboard:
// LA-10 with the source and its last run, LA-11 with the mapping, LS-04 with the programmes at the
// time of the browser's zone (Asia/Kolkata, UTC+5:30, neither the server's nor UTC), the focus
// preview and the menu of a cell, LS-06 and LS-15, a reminder in LS-13 and as `mine.reminderId`,
// a reminder that fires in the bell and the band, and the search LS-05. Rule 8.
//
// The guide starts 37 minutes before the spec, so on «Testsender 001» «Tierwelt kompakt» runs
// (45 min.), «Kochstudio» starts in 8 minutes (60 min.) and «Krimi am Abend» in 68 (90 min.). The
// server has no clock of its own for tests: a reminder 15 minutes ahead of «Kochstudio» has its
// moment behind it already, so it fires at once (the job runs at its moment, 09 10.3).

test.describe.configure({ mode: 'serial' });
test.use({ storageState: { cookies: [], origins: [] } });

type Schemas = components['schemas'];

const OWNER = { email: 'live-programm@example.test', password: 'live-programm-0815' };
const ZONE = 'Asia/Kolkata';
const MINUTE = 60_000;
/** The alias of the guide in the run's simulator, of this spec alone. */
const ALIAS = 'e2e-programm';

let server: FreshServer;
let api: APIRequestContext;
let context: BrowserContext;
let page: Page;
/** The first day of the guide: 37 minutes before the spec, on a minute. */
let base: number;
/** «Testsender 001» of the list. */
let channelId: number;

const hm = (ms: number) =>
  new Intl.DateTimeFormat('de-CH', {
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
    timeZone: ZONE,
  }).format(ms);
/** «HH:MM–HH:MM» of a programme from `start` minutes after the base, `length` minutes long. */
const span = (start: number, length: number) =>
  `${hm(base + start * MINUTE)}–${hm(base + (start + length) * MINUTE)}`;

async function json<T>(response: Awaited<ReturnType<APIRequestContext['get']>>): Promise<T> {
  expect(response.ok(), `${response.url()}: ${await response.text()}`).toBe(true);
  return (await response.json()) as T;
}

const grid = () => page.getByRole('grid', { name: 'Programm' });
const cell = (name: string | RegExp) => grid().getByRole('gridcell', { name });

test.beforeAll(async ({ browser }) => {
  base = Math.floor(Date.now() / MINUTE) * MINUTE - 37 * MINUTE;
  const at = new Date(base).toISOString().replace(/\.\d{3}Z$/, 'Z');
  const guide = await fetch(`${LIVE_SIM_BASE}/_sim/epg/${ALIAS}?guide=small&base=${at}`, {
    method: 'POST',
  });
  expect(guide.ok, await guide.text()).toBe(true);

  // The fresh server may reach the run's simulator, nothing else local (start-server.mjs).
  server = await startFreshServer(undefined, {
    SLOUCHCAT_TEST_LIVE_SIM: `127.0.0.1:${LIVE_SIM_PORT}`,
  });
  api = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  const folder = join(MEDIA_DIR, '.e2e', 'LiveProgramm', 'Filme');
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

  // The list first: the automatic mapping of the import needs its channels.
  await json(
    await api.post('/api/v1/admin/live/sources', {
      data: {
        kind: 'm3u_url',
        name: 'Simulatorliste',
        url: `${LIVE_SIM_BASE}/m3u/valid-100.m3u`,
      },
    }),
  );
  await expect
    .poll(
      async () =>
        (await json<Schemas['LiveSource'][]>(await api.get('/api/v1/admin/live/sources'))).find(
          (source) => source.name === 'Simulatorliste',
        )?.counts.channels,
      { timeout: 20_000 },
    )
    .toBe(87);
  const created = await api.post('/api/v1/admin/live/epg/sources', {
    data: {
      kind: 'url',
      name: 'Simulator klein',
      url: `${LIVE_SIM_BASE}/epg/${ALIAS}.xml.gz`,
    } satisfies Schemas['LiveEpgSourceWrite'],
  });
  expect(created.status(), await created.text()).toBe(201);
  await expect
    .poll(
      async () => {
        const [source] = await json<Schemas['LiveEpgSource'][]>(
          await api.get('/api/v1/admin/live/epg/sources'),
        );
        return `${source?.state} ${source?.counts.mapped}`;
      },
      { timeout: 30_000 },
    )
    .toBe('ok 5');
  const channels = await json<{ items: { id: number; name: string; sourceName?: string }[] }>(
    await api.get('/api/v1/admin/live/channels?q=Testsender%20001&limit=5'),
  );
  channelId = channels.items.find((entry) => entry.name === 'Testsender 001')!.id;

  context = await browser.newContext({
    locale: 'de-CH',
    timezoneId: ZONE,
    serviceWorkers: 'block',
    storageState: await api.storageState(),
  });
  page = await context.newPage();
  await page.setViewportSize({ width: 1440, height: 900 });
});

test.afterAll(async () => {
  await context?.close();
  await api?.dispose();
  await server?.stop();
});

test('LA-10 shows the source and its last run, LA-11 the mapping by tvg-id @keyboard', async () => {
  await page.goto(`${server.url}/admin/live/epg`);
  await expect(page.getByRole('heading', { name: 'EPG', level: 1 })).toBeVisible();
  const table = page.getByRole('table', { name: 'EPG-Quellen' });
  const row = table.getByRole('row', { name: /Simulator klein/ });
  await expect(row).toContainText('XMLTV-Adresse');
  await expect(row).toContainText('erfolgreich');
  await expect(row.getByRole('cell', { name: '5', exact: true })).toBeVisible();
  await expect(row.getByRole('cell', { name: '241', exact: true })).toBeVisible();
  // The list names the same site in its url-tvg, which this source takes already: no offer (Z-6),
  // and nothing failed, so there are no hints at all.
  await expect(page.getByRole('button', { name: /Hinweis/ })).toHaveCount(0);

  // The fold-out of the source by keyboard: where the data come from, its last run.
  const name = table.getByRole('button', { name: 'Simulator klein', exact: true });
  await name.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const runs = page.getByRole('list', { name: 'Letzte Läufe' });
  await expect(runs).toContainText('erfolgreich');
  await expect(
    page.getByText(`http · 127.0.0.1 · ${LIVE_SIM_PORT}`, { exact: true }),
  ).toBeVisible();

  // LA-11: → selects «Zuordnungen»; the channel is mapped by its tvg-id.
  const tabs = page.getByRole('tablist', { name: 'Quellen und Zuordnungen der Programmdaten' });
  await tabs.getByRole('tab', { name: /^Quellen/ }).focus();
  await page.keyboard.press('ArrowRight');
  await expect(tabs.getByRole('tab', { name: /^Zuordnungen/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  const mapping = page.getByRole('table', { name: 'Zuordnungen der Sender' });
  const mapped = mapping
    .getByRole('row')
    .filter({ has: page.getByRole('rowheader', { name: '1 Testsender 001', exact: true }) });
  await expect(mapped).toContainText('Simulator klein › Testsender 001 (testsender-001.livetest)');
  await expect(mapped).toContainText('gleiche Kennung (tvg-id)');
  await expect(mapped).toContainText('automatisch');
  // Its preview at the time of the browser's zone.
  await expect(mapped).toContainText(
    `${hm(base)} Tierwelt kompakt · ${hm(base + 45 * MINUTE)} Kochstudio`,
  );
  await resetFocus(page);
  await expectNoFocusTrap(page, 160);
});

test('LS-04: the programmes at the time of the browser, the preview and the menu @keyboard', async () => {
  await page.goto(`${server.url}/live/guide`);
  await expect(page.getByRole('heading', { level: 1, name: 'Programm' })).toBeVisible();
  // At the time of the zone of the browser; channel 5 writes the same instants with +0100.
  const running = cell(`1 Testsender 001, Tierwelt kompakt, ${span(0, 45)}, läuft`);
  await expect(running).toBeVisible();
  await expect(cell(`5 Testsender 005, Sport heute, ${span(0, 75)}, läuft`)).toBeVisible();
  // A channel of the list without data in the guide still runs.
  await expect(
    cell(/^6 Testsender 006, Keine Programmdaten · Sender läuft trotzdem/),
  ).toBeVisible();

  // One Tab stop on the running programme; → the next one, the preview follows the focus.
  await resetFocus(page);
  await tabTo(page, running, 80);
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowRight');
  const coming = cell(new RegExp(`^1 Testsender 001, Kochstudio, ${span(45, 60)}`));
  await expectFocusOn(page, coming);
  const head = page.locator('details').locator('summary');
  await expect(head).toContainText(`Kochstudio · 1 Testsender 001 · ${span(45, 60)}`);

  // Shift+F10 opens the menu of the cell; Esc closes it and the focus is back. Since contract
  // 1.52.0 (concept 28 stage 5, 14 section 4.1, LD-01) a programme that has not ended offers
  // «Aufnehmen» to a profile with the right; since 1.53.0 (stage 6, LD-02, AK-L-192) also
  // «Serie aufnehmen», because every programme of the small guide carries an episode mark.
  await page.keyboard.press('Shift+F10');
  const menu = page.getByRole('menu', { name: 'Aktionen für Kochstudio' });
  await expect(menu.getByRole('menuitem')).toHaveText([
    'Details',
    'Aufnehmen',
    'Serie aufnehmen',
    'Erinnern',
    'Senderprogramm',
  ]);
  await expect(menu.getByRole('menuitem', { name: 'Details' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toHaveCount(0);
  await expectFocusOn(page, coming);
  // The running programme offers «Einschalten» first.
  await page.keyboard.press('ArrowLeft');
  await page.keyboard.press('ContextMenu');
  await expect(
    page.getByRole('menu', { name: 'Aktionen für Tierwelt kompakt' }).getByRole('menuitem'),
  ).toHaveText(['Einschalten', 'Details', 'Aufnehmen', 'Serie aufnehmen', 'Senderprogramm']);
  await page.keyboard.press('Escape');
  await expectFocusOn(page, running);
});

test('LS-06 and LS-15: the details of a programme and the day of its channel @keyboard', async () => {
  await page.goto(`${server.url}/live/guide`);
  const coming = cell(new RegExp(`^1 Testsender 001, Kochstudio, ${span(45, 60)}`));
  await resetFocus(page);
  await tabTo(page, cell(/^1 Testsender 001, Tierwelt kompakt/), 80);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, coming);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(`/live/programs/${channelId}-`));
  await expect(page.getByRole('heading', { level: 1, name: 'Kochstudio' })).toBeVisible();
  await expect(page.getByText('Folge 2', { exact: true })).toBeVisible();
  await expect(
    page.getByText('Erfundene Sendung 2 auf Testsender 001. Keine echten Inhalte.'),
  ).toBeVisible();
  await expect(
    page.getByText(new RegExp(`^Testsender 001 · .*${span(45, 60)} · 60 Min\\.$`)),
  ).toBeVisible();
  // A coming programme: «Erinnern», no «Einschalten».
  await expect(page.getByRole('button', { name: 'Erinnern' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Einschalten' })).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page, 100);

  // «Senderprogramm» from the menu of the cell: the day of the channel.
  await page.goBack();
  await resetFocus(page);
  await tabTo(page, cell(/^1 Testsender 001, Tierwelt kompakt/), 80);
  await page.keyboard.press('Shift+F10');
  const menu = page.getByRole('menu', { name: 'Aktionen für Tierwelt kompakt' });
  await expect(menu.getByRole('menuitem', { name: 'Einschalten' })).toBeFocused();
  // Details, Aufnehmen (since contract 1.52.0) and Serie aufnehmen (since 1.53.0) lie between.
  // «Serie aufnehmen» comes with the details of the cell: wait for it before counting.
  await expect(menu.getByRole('menuitem', { name: 'Serie aufnehmen' })).toBeVisible();
  for (let i = 0; i < 4; i++) await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, menu.getByRole('menuitem', { name: 'Senderprogramm' }));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(`/live/guide/channel/${channelId}`));
  await expect(page.getByRole('heading', { level: 1, name: '1 Testsender 001' })).toBeVisible();
  const list = page.getByRole('list', { name: 'Senderprogramm' });
  await expect(list.getByRole('link', { name: /Tierwelt kompakt/ }).first()).toContainText('Läuft');
  await expect(list.getByRole('link', { name: /Kochstudio/ }).first()).toContainText(span(45, 60));
  await expect(page.getByRole('link', { name: 'Einschalten' })).toHaveAttribute(
    'href',
    `/live/watch/${channelId}`,
  );
});

test('LS-13: a reminder by keyboard, in the reminders and as mine.reminderId @keyboard', async () => {
  await page.goto(`${server.url}/live/guide`);
  const krimi = cell(new RegExp(`^1 Testsender 001, Krimi am Abend, ${span(105, 90)}`));
  await resetFocus(page);
  await tabTo(page, cell(/^1 Testsender 001, Tierwelt kompakt/), 80);
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, krimi);
  await page.keyboard.press('e');
  const dialog = page.getByRole('dialog', { name: 'Erinnern an «Krimi am Abend»' });
  await expect(dialog.getByRole('radio', { name: '5 Min. vorher (Standard)' })).toBeFocused();
  await tabTo(page, dialog.getByRole('button', { name: 'Erinnern' }), 6);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText('Erinnerung gespeichert')).toBeVisible();
  await expect(cell(/^1 Testsender 001, Krimi am Abend.*Erinnerung 5 Min\. vorher/)).toBeVisible();

  // The server keeps it: the reminders of the profile, and the programme names it as its own.
  const reminders = await json<Schemas['LiveReminderPage']>(
    await api.get('/api/v1/live/reminders'),
  );
  expect(reminders.items).toHaveLength(1);
  const [own] = reminders.items;
  expect(own).toMatchObject({ leadMinutes: 5, state: 'planned' });
  expect(own.remindAt).toBe(base + 100 * MINUTE);
  const details = await json<Schemas['LiveProgramme']>(
    await api.get(`/api/v1/live/programmes/${own.programme.ref}`),
  );
  expect(details.mine?.reminderId).toBe(own.id);

  await page.goto(`${server.url}/live/reminders`);
  await expect(page.getByRole('heading', { level: 1, name: 'Erinnerungen' })).toBeVisible();
  await expect(page.getByText('1 Erinnerung', { exact: true })).toBeVisible();
  await expect(page.getByText('Erinnert 5 Min. vorher')).toBeVisible();
  const change = page.getByRole('button', { name: 'Erinnerung an Krimi am Abend ändern' });
  await resetFocus(page);
  await tabTo(page, change, 80);
  await expectVisibleFocus(page);

  // The details show it too.
  await page.goto(`${server.url}/live/programs/${own.programme.ref}`);
  await expect(page.getByText(`Erinnerung um ${hm(base + 100 * MINUTE)}`)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Erinnerung ändern' })).toBeVisible();
});

test('LS-13 and LS-23: a reminder that fires is in the bell and in the band @keyboard', async () => {
  // 15 minutes ahead of «Kochstudio», which starts in less than 8: its moment is past, so the job
  // of the pool notify sends it at once.
  await page.goto(`${server.url}/live/guide`);
  await resetFocus(page);
  await tabTo(page, cell(/^1 Testsender 001, Tierwelt kompakt/), 80);
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('e');
  const dialog = page.getByRole('dialog', { name: 'Erinnern an «Kochstudio»' });
  await expect(dialog.getByRole('radio', { name: '5 Min. vorher (Standard)' })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(dialog.getByRole('radio', { name: '15 Min. vorher' })).toBeChecked();
  await dialog.getByRole('button', { name: 'Erinnern' }).press('Enter');
  await expect(page.getByText('Erinnerung gespeichert')).toBeVisible();

  await expect
    .poll(
      async () =>
        (
          await json<Schemas['NotificationPage']>(await api.get('/api/v1/notifications'))
        ).notifications.find((entry) => entry.kind === 'live_reminder')?.live?.title,
      { timeout: 20_000 },
    )
    .toBe('Kochstudio');
  const fired = (
    await json<Schemas['NotificationPage']>(await api.get('/api/v1/notifications'))
  ).notifications.find((entry) => entry.kind === 'live_reminder')!;
  expect(fired.live).toMatchObject({ channelId, at: base + 45 * MINUTE, leadMinutes: 15 });

  // The band at the top of every page, under the header, until a button is pressed.
  await page.goto(`${server.url}/live/guide`);
  const band = page.getByTestId('reminder-band');
  await expect(band.getByRole('status').first()).toHaveText(
    /^Kochstudio beginnt in \d Min\. auf Testsender 001$/,
  );
  const header = (await page.getByRole('banner').boundingBox())!;
  const shown = (await band.boundingBox())!;
  const title = (await page.getByRole('heading', { level: 1, name: 'Programm' }).boundingBox())!;
  expect(shown.y).toBeGreaterThanOrEqual(header.y + header.height);
  expect(title.y).toBeGreaterThanOrEqual(shown.y + shown.height);
  // The bell counts it; its entry leads to the channel.
  await expect(page.getByRole('link', { name: 'Benachrichtigungen, 1 ungelesen' })).toBeVisible();
  await page.goto(`${server.url}/notifications`);
  const entry = page.getByRole('list', { name: 'Benachrichtigungen' }).getByRole('link', {
    name: new RegExp(`^Ungelesen: Kochstudio um ${hm(base + 45 * MINUTE)} auf Testsender 001`),
  });
  await expect(entry).toContainText('Erinnerung an eine Sendung');
  await expect(entry).toHaveAttribute('href', `/live/watch/${channelId}`);

  // «Schliessen» by keyboard: the band goes and the entry is read.
  await page.goto(`${server.url}/live/guide`);
  await resetFocus(page);
  const close = band.getByRole('button', { name: 'Schliessen' });
  await tabTo(page, close, 80);
  await page.keyboard.press('Enter');
  await expect(band).toHaveCount(0);
  await expect
    .poll(
      async () =>
        (
          await json<Schemas['NotificationPage']>(await api.get('/api/v1/notifications'))
        ).notifications.find((item) => item.id === fired.id)?.readAt,
    )
    .toBeTruthy();
});

test('LS-05: the search finds a title of the guide @keyboard', async () => {
  await page.goto(`${server.url}/live/guide/search`);
  await expect(page.getByRole('heading', { level: 1, name: 'Programm durchsuchen' })).toBeVisible();
  const field = page.getByRole('searchbox', { name: 'Sendungen suchen' });
  await expect(field).toBeFocused();
  await page.keyboard.type('Tierwelt');
  await expect(page).toHaveURL(/q=Tierwelt/);
  await expect(page.getByText(/^\d+ Sendungen$/)).toBeVisible();
  const hit = page.getByRole('link', { name: /Tierwelt kompakt/ }).first();
  await expect(hit).toBeVisible();
  await resetFocus(page);
  await tabTo(page, hit, 80);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/programs\//);
  await expect(page.getByRole('heading', { level: 1, name: 'Tierwelt kompakt' })).toBeVisible();

  await page.goto(`${server.url}/live/guide/search`);
  await expect(field).toBeFocused();
  await page.keyboard.type('gibtesnicht');
  await expect(page.getByText('Keine Sendung gefunden.')).toBeVisible();
});

test('LA-10: a failed import opens the folded hints by itself @keyboard', async () => {
  // The guide answers 503 from now on; «Jetzt laden» by keyboard fails, the old data stay.
  const at = new Date(base).toISOString().replace(/\.\d{3}Z$/, 'Z');
  const broken = await fetch(
    `${LIVE_SIM_BASE}/_sim/epg/${ALIAS}?guide=small&base=${at}&status=503`,
    { method: 'POST' },
  );
  expect(broken.ok, await broken.text()).toBe(true);
  // «Jetzt laden» waits 10 s after the last attempt (429 before, refreshInterval of the server).
  const [source] = await json<Schemas['LiveEpgSource'][]>(
    await api.get('/api/v1/admin/live/epg/sources'),
  );
  const wait = (source.lastAttemptAt ?? 0) + 10_500 - Date.now();
  if (wait > 0) await page.waitForTimeout(wait);
  await page.goto(`${server.url}/admin/live/epg`);
  const table = page.getByRole('table', { name: 'EPG-Quellen' });
  const load = table.getByRole('button', { name: '«Simulator klein» jetzt laden' });
  // The fold-out first, so its runs follow the new one.
  await table.getByRole('button', { name: 'Simulator klein', exact: true }).press('Enter');
  const runs = page.getByRole('list', { name: 'Letzte Läufe' });
  await expect(runs).toContainText('erfolgreich');
  await load.focus();
  await page.keyboard.press('Enter');
  await expect(
    page.getByText('«Simulator klein»: Slouchcat lädt die Programmdaten jetzt.'),
  ).toBeVisible();
  await expect(table.getByRole('row', { name: /Simulator klein/ })).toContainText(
    'fehlgeschlagen',
    { timeout: 30_000 },
  );
  // Marco's rule: a folded section with an error opens itself.
  const hints = page.getByRole('button', { name: /^1 Hinweis/ });
  await expect(hints).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText('1 Import fehlgeschlagen', { exact: true })).toBeVisible();
  await expect(page.getByText(/^Import «Simulator klein» fehlgeschlagen: /)).toBeVisible();
  await expect(table.getByRole('row', { name: /Simulator klein/ })).toContainText('241');
  await expect(runs.getByRole('listitem').first()).toContainText('fehlgeschlagen');
  // Folded by the reader it stays folded on the next load of the list.
  await hints.press('Enter');
  await expect(hints).toHaveAttribute('aria-expanded', 'false');
  // And on the next visit it opens again.
  await page.reload();
  await expect(page.getByRole('button', { name: /^1 Hinweis/ })).toHaveAttribute(
    'aria-expanded',
    'true',
  );
});
