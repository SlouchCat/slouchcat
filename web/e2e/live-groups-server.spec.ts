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
import { CSRF } from './catalog';
import { LIVE_SIM_BASE, LIVE_SIM_PORT, MEDIA_DIR } from './env';
import { startFreshServer, type FreshServer } from './fresh-server';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';

// Live TV stage 1b against the real server and the source simulator (concept 28, plan P6 part 2):
// what admin-live-bulk/-groups/-duplicates and live-pages/-player check against stubs, here once
// end to end. A source of the simulator corpus valid-100 (87 channels, `group-title` «Testgruppe
// 01» with 43 and «Testgruppe 02» with 44) and a single stream named like its first channel. The
// administration shows the groups of the list (LA-08), «Nummern vergeben» numbers and a numbering
// that collides changes nothing and names every row (all or nothing, 15 3.5), the two channels of
// the same name merge through LA-07 with the confirmation of the one viewer of the given up
// channel (B-9); viewers filter LS-02 by «Gruppe» and zap through the group in LS-07. Last, a list
// with addresses of the home network and no confirmed target (contract 1.50.0): what
// live-not-permitted.spec.ts checks against stubs, as the server really answers it. Rule 8.
//
// A server of its own (fresh-server.ts), so the live data of this spec never meets another spec,
// and each browser starts from the same state. The source and the viewer session are made through
// the API; everything the spec checks is done in the browser.

test.describe.configure({ mode: 'serial' });
test.use({ storageState: { cookies: [], origins: [] } });

const OWNER = { email: 'live-gruppen@example.test', password: 'live-gruppen-0815' };

let server: FreshServer;
let api: APIRequestContext;
let context: BrowserContext;
let page: Page;
/** The groups of the list by name, from listLiveGroups. */
const groupId: Record<string, number> = {};

interface AdminRow {
  id: number;
  number?: number;
  name: string;
  sourceName?: string;
}

async function json<T>(response: Awaited<ReturnType<APIRequestContext['get']>>): Promise<T> {
  expect(response.ok(), `${response.url()}: ${await response.text()}`).toBe(true);
  return (await response.json()) as T;
}

/** The channels of LA-05 for a query of listAdminLiveChannels, in its order. */
async function adminChannels(query: string): Promise<AdminRow[]> {
  return (await json<{ items: AdminRow[] }>(await api.get(`/api/v1/admin/live/channels?${query}`)))
    .items;
}

test.beforeAll(async ({ browser }) => {
  // The fresh server may reach the run's simulator, nothing else local (start-server.mjs).
  server = await startFreshServer(undefined, {
    SLOUCHCAT_TEST_LIVE_SIM: `127.0.0.1:${LIVE_SIM_PORT}`,
  });
  api = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  const folder = join(MEDIA_DIR, '.e2e', 'LiveGruppen', 'Filme');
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

  // The list with its groups, imported by the job the creation queues.
  await json(
    await api.post('/api/v1/admin/live/sources', {
      data: {
        kind: 'm3u_url',
        name: 'Simulatorliste',
        url: `${LIVE_SIM_BASE}/m3u/valid-100.m3u`,
        takeGroups: true,
      },
    }),
  );
  // A single stream with the name of the list's first channel: the one suggestion of LA-07.
  await json(
    await api.post('/api/v1/admin/live/sources', {
      data: {
        kind: 'single',
        name: 'Einzelstrom',
        url: `${LIVE_SIM_BASE}/ts/q-b`,
        single: { newChannel: { name: 'Testsender 001' } },
      },
    }),
  );
  await expect
    .poll(
      async () =>
        (
          await json<{ name: string; importState: string; counts: { channels: number } }[]>(
            await api.get('/api/v1/admin/live/sources'),
          )
        ).find((source) => source.name === 'Simulatorliste')?.counts.channels,
      { timeout: 20_000 },
    )
    .toBe(87);
  for (const group of await json<{ id: number; name: string }[]>(
    await api.get('/api/v1/admin/live/groups'),
  )) {
    groupId[group.name] = group.id;
  }

  context = await browser.newContext({
    locale: 'de-CH',
    serviceWorkers: 'block',
    storageState: await api.storageState(),
  });
  page = await context.newPage();
});

test.afterAll(async () => {
  await context?.close();
  await api?.dispose();
  await server?.stop();
});

test('LA-08: the groups of the list, from the source and with their channels @keyboard', async () => {
  await page.goto(`${server.url}/admin/live/channels`);
  const tabs = page.getByRole('tablist', { name: 'Sender, Gruppen und Duplikate' });
  await tabs.getByRole('tab', { name: 'Sender' }).focus();
  await page.keyboard.press('ArrowRight');
  const groupsTab = tabs.getByRole('tab', { name: /^Gruppen/ });
  await expect(groupsTab).toHaveAttribute('aria-selected', 'true');
  await expect(page).toHaveURL(/tab=groups/);
  // Exactly the two groups of the channels; films and series of the list are no channels.
  await expect(groupsTab).toContainText('2');
  const table = page.getByRole('table', { name: 'Sendergruppen' });
  await expect(table.getByRole('rowheader')).toHaveText(['Testgruppe 01', 'Testgruppe 02']);
  for (const [name, count] of [
    ['Testgruppe 01', '43'],
    ['Testgruppe 02', '44'],
  ] as const) {
    const row = table.getByRole('row', { name: new RegExp(name) });
    await expect(row).toContainText(`aus Quelle «Simulatorliste» · Kategorie «${name}»`);
    await expect(row.getByRole('cell', { name: count, exact: true })).toBeVisible();
    // A group the source still delivers cannot be deleted.
    await expect(row.getByRole('button', { name: `${name} löschen` })).toHaveCount(0);
    await expect(row.getByRole('switch', { name: `${name} für Zuschauer sichtbar` })).toBeChecked();
  }
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-05: «Nummern vergeben» numbers, a collision changes nothing and names each row @keyboard', async () => {
  await page.goto(`${server.url}/admin/live/channels?groupId=${groupId['Testgruppe 01']}`);
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  await expect(table.getByRole('link', { name: 'Testsender 001', exact: true })).toBeVisible();
  const bar = page.getByRole('region', { name: 'Massenbearbeitung' });

  // The first three rows by keyboard: Space chooses, ↓ goes on.
  await resetFocus(page);
  await tabTo(page, table.getByRole('checkbox', { name: 'Testsender 001 auswählen' }), 80);
  for (const next of ['002', '003']) {
    await page.keyboard.press('Space');
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(
      page,
      table.getByRole('checkbox', { name: `Testsender ${next} auswählen` }),
    );
  }
  await page.keyboard.press('Space');
  await expect(bar).toContainText('3 ausgewählt');
  await bar.getByRole('button', { name: 'Nummern vergeben …' }).press('Enter');
  const numbers = page.getByRole('dialog', { name: 'Nummern vergeben' });
  await expect(numbers).toContainText('Gilt für 3 Sender.');
  await expect(numbers.getByRole('textbox', { name: 'Nummern ab' })).toBeFocused();
  await page.keyboard.press('Control+a');
  await page.keyboard.type('501');
  await expect(numbers.getByRole('radio', { name: 'überschreiben' })).toBeChecked();
  await numbers.getByRole('button', { name: 'Nummern vergeben' }).press('Enter');
  await expect(numbers).toHaveCount(0);
  await expect(page.getByText('3 Nummern vergeben.')).toBeVisible();
  const numbered = await adminChannels(
    `groupId=${groupId['Testgruppe 01']}&q=Testsender%2000&sort=number&limit=10`,
  );
  expect(Object.fromEntries(numbered.map((row) => [row.name, row.number]))).toMatchObject({
    'Testsender 001': 501,
    'Testsender 002': 502,
    'Testsender 003': 503,
    'Testsender 004': 4,
  });

  // 004 and 005 from 6: 6 and 7 belong to channels outside the numbering, so nothing changes.
  await page.reload();
  await expect(table.getByRole('link', { name: 'Testsender 004', exact: true })).toBeVisible();
  await table.getByRole('checkbox', { name: 'Testsender 004 auswählen' }).focus();
  await page.keyboard.press('Space');
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, table.getByRole('checkbox', { name: 'Testsender 005 auswählen' }));
  await page.keyboard.press('Space');
  await expect(bar).toContainText('2 ausgewählt');
  const answer = page.waitForResponse(
    (response) =>
      response.url().endsWith('/api/v1/admin/live/channels/bulk') &&
      response.request().method() === 'POST',
  );
  await bar.getByRole('button', { name: 'Nummern vergeben …' }).press('Enter');
  await expect(numbers.getByRole('textbox', { name: 'Nummern ab' })).toBeFocused();
  await page.keyboard.press('Control+a');
  await page.keyboard.type('6');
  await numbers.getByRole('button', { name: 'Nummern vergeben' }).press('Enter');
  expect((await answer).status()).toBe(409);
  await expect(numbers).toContainText('Nichts vergeben: Für 2 Sender passen die Nummern nicht.');
  await expect(numbers).toContainText('Testsender 004: Nummer schon vergeben an Testsender 006.');
  await expect(numbers).toContainText('Testsender 005: Nummer schon vergeben an Testsender 007.');
  await numbers.getByRole('button', { name: 'Abbrechen' }).press('Enter');
  await expect(numbers).toHaveCount(0);
  const kept = await adminChannels(
    `groupId=${groupId['Testgruppe 01']}&q=Testsender%2000&sort=number&limit=10`,
  );
  expect(Object.fromEntries(kept.map((row) => [row.name, row.number]))).toMatchObject({
    'Testsender 004': 4,
    'Testsender 005': 5,
    'Testsender 006': 6,
    'Testsender 007': 7,
  });
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-07: two channels of two sources merge with the viewer’s confirmation @keyboard', async () => {
  const [listed] = await adminChannels('q=Testsender%20001&sort=number&limit=5').then((rows) =>
    rows.filter((row) => row.sourceName === 'Simulatorliste'),
  );
  const [single] = await adminChannels('q=Testsender%20001&sort=number&limit=5').then((rows) =>
    rows.filter((row) => row.sourceName === 'Einzelstrom'),
  );
  expect(listed?.number).toBe(501);
  expect(single?.number).toBeUndefined();

  await page.goto(`${server.url}/admin/live/channels?tab=duplicates`);
  const tab = page.getByRole('tab', { name: /^Duplikate/ });
  await expect(tab).toHaveAttribute('aria-selected', 'true');
  await expect(tab).toContainText('1');
  const table = page.getByRole('table', { name: 'Mögliche Duplikate' });
  const row = table.getByRole('row', { name: /Testsender 001/ });
  await expect(row).toContainText('Name gleich nach Bereinigung');
  await expect(row).toContainText('«Testsender 001» bleibt');

  // A viewer on the channel that is given up: the merge needs its confirmation (B-9).
  const viewer = await json<{ id: string }>(
    await api.post('/api/v1/live/sessions', {
      data: {
        channelId: single.id,
        capabilities: { video: ['h264'], audio: ['aac'], hls: 'mse' },
      },
    }),
  );
  expect(viewer.id).toBeTruthy();

  await resetFocus(page);
  const merge = row.getByRole('button', { name: /zusammenführen$/ });
  await tabTo(page, merge, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Sender zusammenführen' });
  // Step 1 suggests the channel with a number.
  await expect(
    dialog
      .getByRole('radiogroup', { name: '1 · Welcher Sender bleibt?' })
      .getByRole('radio', { name: /^Testsender 001 · Nr\. 501/ }),
  ).toBeChecked();
  const summary = dialog.getByRole('region', { name: '4 · Zusammenfassung' });
  await expect(summary).toContainText('«Testsender 001» bleibt.');
  await expect(summary).toContainText(
    'Gerade schaut 1 Zuschauer einen der aufgegebenen Sender. Mit dem Zusammenführen endet die Wiedergabe innert 5 Sekunden.',
  );
  const sent = page.waitForResponse(
    (response) =>
      response.url().includes('/api/v1/admin/live/channels/merge?') &&
      response.request().method() === 'POST',
  );
  await dialog.getByRole('button', { name: 'Zusammenführen', exact: true }).press('Enter');
  const response = await sent;
  expect(new URL(response.url()).searchParams.get('confirm')).toBe('1');
  expect(response.status()).toBe(200);
  await expect(dialog).toHaveCount(0);
  await expect(
    page.getByText('«Testsender 001» hat jetzt 2 Quellen in dieser Rangfolge.'),
  ).toBeVisible();
  await expect(page.getByText('Keine möglichen Duplikate.')).toBeVisible();

  // One channel with both streams; the given up one is gone from the list.
  const after = await adminChannels('q=Testsender%20001&limit=5');
  expect(after.map((entry) => entry.id)).toEqual([listed.id]);
  const kept = await json<{ streams: { id: number }[] }>(
    await api.get(`/api/v1/admin/live/channels/${listed.id}`),
  );
  expect(kept.streams).toHaveLength(2);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-02: «Gruppe» lists the groups with counts and filters exactly a group @keyboard', async () => {
  const second = groupId['Testgruppe 02'];
  await page.goto(`${server.url}/live/channels`);
  await expect(page.getByTestId('live-count')).toHaveText('87 Sender');
  const trigger = page.getByRole('button', { name: 'Gruppe Alle Sender' });
  await resetFocus(page);
  await tabTo(page, page.getByRole('searchbox', { name: 'Sender suchen' }), 30);
  await tabTo(page, trigger, 5);
  await page.keyboard.press('Enter');
  const entries = page.getByRole('group', { name: 'Gruppe' });
  await expect(entries.getByRole('button')).toHaveText([
    'Alle Sender87',
    'Meine Sender0',
    'Testgruppe 0143',
    'Testgruppe 0244',
  ]);
  await expectFocusOn(page, entries.getByRole('button', { name: /^Alle Sender/ }));
  const listed = page.waitForResponse((response) => {
    const url = new URL(response.url());
    return (
      url.pathname === '/api/v1/live/channels' && url.searchParams.get('group') === String(second)
    );
  });
  for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, entries.getByRole('button', { name: /^Testgruppe 02/ }));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(`/live/channels\\?group=${second}$`));
  await expectFocusOn(page, page.getByRole('button', { name: 'Gruppe Testgruppe 02' }));
  await expect(
    page.getByRole('heading', { level: 2, name: 'Testgruppe 02 · 44 Sender' }),
  ).toBeVisible();
  await expect(page.getByTestId('live-count')).toHaveText('44 von 87 Sendern');

  // The page asks for the group, and the server answers exactly its channels (AK-L-058).
  const answer = (await (await listed).json()) as { items: { name: string }[]; total: number };
  const members = await adminChannels(`groupId=${second}&limit=200`);
  expect(answer.total).toBe(44);
  expect(answer.items.map((entry) => entry.name).sort()).toEqual(
    members.map((entry) => entry.name).sort(),
  );
  const list = page.getByRole('list', { name: 'Sender von Live-TV' });
  await expect(list.getByRole('link', { name: '51 Testsender 051 einschalten' })).toHaveAttribute(
    'href',
    `/live/watch/${members.find((entry) => entry.number === 51)!.id}?list=group%3A${second}`,
  );
  await expect(
    list.getByRole('link', { name: /Testsender 0(0|1|2|3|4)\d einschalten/ }),
  ).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-07: the player zaps within the group and the list choice changes it @keyboard', async () => {
  const first = groupId['Testgruppe 01'];
  const second = groupId['Testgruppe 02'];
  await page.goto(`${server.url}/live/channels?group=${second}`);
  const list = page.getByRole('list', { name: 'Sender von Live-TV' });
  const start = list.getByRole('link', { name: '51 Testsender 051 einschalten' });
  await resetFocus(page);
  await tabTo(page, start, 60);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: '51 Testsender 051' })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`\\?list=group%3A${second}$`));

  // N goes on within the group, P back and round to its end (99; 100 is a film of the list).
  await page.keyboard.press('n');
  await expect(page.getByRole('heading', { level: 1, name: '52 Testsender 052' })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`\\?list=group%3A${second}$`));
  await page.keyboard.press('p');
  await expect(page.getByRole('heading', { level: 1, name: '51 Testsender 051' })).toBeVisible();
  await page.keyboard.press('p');
  await expect(page.getByRole('heading', { level: 1, name: '99 Testsender 099' })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`\\?list=group%3A${second}$`));

  // C: the list names the group and offers the groups of the server.
  await page.keyboard.press('c');
  const zap = page.getByRole('region', { name: 'Senderliste' });
  await expect(zap).toBeVisible();
  const choice = zap.getByRole('combobox', { name: 'Liste wählen' });
  await expect(choice.locator('option:checked')).toHaveText('Testgruppe 02');
  await expect(choice.locator('option')).toHaveText([
    'Alle Sender',
    'Meine Sender',
    'Testgruppe 01',
    'Testgruppe 02',
  ]);
  await expectFocusOn(page, zap.getByRole('button', { name: '99 Testsender 099 einschalten' }));
  // Home goes to the group's first channel; Shift+Tab from there reaches the choice (Firefox
  // stops once on the list itself, which scrolls with 44 channels).
  await page.keyboard.press('Home');
  await expectFocusOn(page, zap.getByRole('button', { name: '51 Testsender 051 einschalten' }));
  for (let presses = 0; presses < 2; presses += 1) {
    if (await choice.evaluate((element) => element === document.activeElement)) break;
    await page.keyboard.press('Shift+Tab');
  }
  await expectFocusOn(page, choice);
  await choice.selectOption({ label: 'Testgruppe 01' });
  await expect(page).toHaveURL(new RegExp(`\\?list=group%3A${first}$`));
  await expectFocusOn(page, choice);
  await page.keyboard.press('Escape');
  await expect(zap).toHaveCount(0);

  // N now goes through group 01, by number: 099 is not in it, so N starts at its first channel.
  const [head] = (
    await json<{ items: { id: number; number?: number; name: string }[] }>(
      await api.get(`/api/v1/live/channels?group=${first}&limit=1`),
    )
  ).items;
  await page.keyboard.press('n');
  await expect(
    page.getByRole('heading', { level: 1, name: `${head.number} ${head.name}` }),
  ).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/live/watch/${head.id}\\?list=group%3A${first}$`));
});

test('a list of the home network without a target: «Noch nicht freigegeben», and the whole way to watching it @keyboard', async () => {
  // The server decides from the address alone and never connects, so any private address will do.
  const upload = await json<{ uploadId: string }>(
    await api.put('/api/v1/admin/live/uploads/m3u', {
      headers: { 'Content-Type': 'application/octet-stream' },
      data: Buffer.from(
        [
          '#EXTM3U',
          ...[1, 2].flatMap((n) => [
            `#EXTINF:-1 tvg-id="heim${n}.invalid",Heimsender ${n}`,
            `http://10.20.30.40:9981/stream/${n}`,
          ]),
          '',
        ].join('\n'),
      ),
    }),
  );
  const source = await json<{ id: number }>(
    await api.post('/api/v1/admin/live/sources', {
      data: { kind: 'm3u_file', name: 'Heimliste', uploadId: upload.uploadId },
    }),
  );
  await expect
    .poll(
      async () =>
        (
          await json<{ counts: { notPermitted?: number } }>(
            await api.get(`/api/v1/admin/live/sources/${source.id}`),
          )
        ).counts.notPermitted,
      { timeout: 20_000 },
    )
    .toBe(2);

  // Viewers: the row says it, the player too, with nothing to try again.
  await page.goto(`${server.url}/live/channels?q=Heimsender`);
  const row = page
    .getByRole('list', { name: 'Sender von Live-TV' })
    .getByRole('link', { name: /Heimsender 1 Einschalten/ });
  await expect(row).toContainText('Noch nicht freigegeben');
  await expect(row).not.toContainText('Gestört');
  await resetFocus(page);
  await tabTo(page, row, 60);
  await page.keyboard.press('Enter');
  const error = page.getByTestId('live-error');
  await expect(error).toContainText('Dieser Sender ist noch nicht freigegeben.');
  await expect(error.getByRole('button')).toHaveText(['Anderer Sender']);

  // LA-01: the entry of «Braucht Aufmerksamkeit» leads into «Ziele im Heimnetz» of the source.
  await page.goto(`${server.url}/admin/live`);
  const attention = page.getByRole('list', { name: 'Braucht Aufmerksamkeit' });
  const entry = attention.getByRole('listitem').filter({ hasText: 'Heimliste' });
  await expect(entry).toContainText('2 Sender von «Heimliste» sind nicht freigegeben');
  await resetFocus(page);
  await tabTo(page, entry.getByRole('link', { name: 'Diese Ziele freigeben' }), 60);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(`/admin/live/sources/${source.id}#heimnetz$`));
  const fold = page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true });
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expectFocusOn(page, fold);
  await expect(page.getByText('2 Sender von «Heimliste» sind nicht freigegeben.')).toBeVisible();

  // LA-02 says the same.
  await page.goto(`${server.url}/admin/live/sources`);
  await expect(page.getByText('2 Sender von «Heimliste» sind nicht freigegeben.')).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);

  // LA-03 names the network and port of the server, never the address of the list (12 4.5), and
  // takes over port and protocol of the only row.
  await page.goto(`${server.url}/admin/live/sources/${source.id}#heimnetz`);
  const waiting = page.getByRole('region', { name: 'Ziele im Heimnetz ausserhalb der Freigabe' });
  // Per network /28 since the ninth addendum to question 37.
  await expect(waiting).toContainText('http · 10.20.30.32/28 · Port 9981');
  expect(await page.locator('main').innerText()).not.toContain('10.20.30.40');
  const device = page.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' });
  await expect(device).toHaveValue('');
  await expect(page.getByRole('textbox', { name: 'Port', exact: true })).toHaveValue('9981');

  // The device, «Prüfen», «Als Ziel übernehmen», the confirmation and «Speichern» by keyboard.
  await resetFocus(page);
  await tabTo(page, device, 60);
  await page.keyboard.type('10.20.30.40');
  await tabTo(page, page.getByRole('button', { name: 'Prüfen' }), 6);
  await page.keyboard.press('Enter');
  const take = page.getByRole('button', { name: 'Als Ziel übernehmen' });
  await expect(take).toBeVisible();
  await tabTo(page, take, 5);
  await page.keyboard.press('Enter');
  await tabTo(page, page.getByRole('checkbox', { name: /Mit dieser Freigabe darf Slouchcat/ }), 14);
  await page.keyboard.press('Space');
  await tabTo(page, page.getByRole('button', { name: 'Speichern' }), 24);
  await page.keyboard.press('Enter');
  await expect(page.getByText('«Heimliste» ist gespeichert.', { exact: true })).toBeVisible();
  await expect(waiting).toHaveCount(0);
  await expect(page.getByText(/Sender von «Heimliste» (ist|sind) nicht freigegeben/)).toHaveCount(
    0,
  );

  // The server agrees everywhere: no count, no entry of «Braucht Aufmerksamkeit», no state.
  const after = await json<{ counts: { notPermitted?: number }; localNotAllowed?: unknown[] }>(
    await api.get(`/api/v1/admin/live/sources/${source.id}`),
  );
  expect(after.counts.notPermitted).toBe(0);
  expect(after.localNotAllowed ?? []).toEqual([]);
  const overview = await json<{ attention: { kind: string }[] }>(
    await api.get('/api/v1/admin/live/overview'),
  );
  expect(overview.attention.map((item) => item.kind)).not.toContain('source_not_permitted');
  await page.goto(`${server.url}/live/channels?q=Heimsender`);
  await expect(row).toBeVisible();
  await expect(row).not.toContainText('freigegeben');
});
