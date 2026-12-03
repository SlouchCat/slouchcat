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
import { MEDIA_DIR } from './env';
import { startFreshServer, type FreshServer } from './fresh-server';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// The dialog «Vorschlag» against the real server (ninth addendum to question 37, contract 1.55.0):
// what admin-live-net-target-proposal checks against stubs, here once end to end. The server
// computes the networks /28 of an uploaded multicast list, the dialog asks for the interface of the
// source that is on, and one confirmation stores every network as a fixed target; the channels are
// allowed afterwards. A server of its own in sandbox mode (ADR 0057): the acceptance stores in the
// database only, so the sandbox lets it through. Every multicast group is invented, in
// MCAST-TEST-NET (233.252.0.0/24); nothing connects to it. Rule 8: Tab, Enter, Space, arrows,
// visible focus, no focus trap.

test.describe.configure({ mode: 'serial' });
test.use({ storageState: { cookies: [], origins: [] } });

const OWNER = { email: 'live-vorschlag@example.test', password: 'live-vorschlag-0815' };
const PORT = 5510;
/** Groups .2 to .4 (the /28 from .0), .17 to .31 (15 in the /28 from .16), .32 to .40 (9). */
const GROUPS = [2, 3, 4, ...Array.from({ length: 24 }, (_, index) => index + 17)];
const pad = (n: number) => String(n).padStart(2, '0');

let server: FreshServer;
let api: APIRequestContext;
let context: BrowserContext;
let page: Page;

async function json<T>(response: Awaited<ReturnType<APIRequestContext['get']>>): Promise<T> {
  expect(response.ok(), `${response.url()}: ${await response.text()}`).toBe(true);
  return (await response.json()) as T;
}

test.beforeAll(async ({ browser }) => {
  server = await startFreshServer(undefined, {
    SLOUCHCAT_SANDBOX: 'on',
    SLOUCHCAT_INSTANCE_NAME: 'Vorschlagstest',
  });
  api = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  const folder = join(MEDIA_DIR, '.e2e', 'LiveVorschlag', 'Filme');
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

interface Source {
  id: number;
  listenInterface?: string;
  counts: { notPermitted?: number };
  localTargets?: { protocol: string; address: string; prefixLength: number; portFrom: number }[];
}

test('LA-02: the proposal of the server, the interface, one confirmation, and the channels are allowed @keyboard', async () => {
  const upload = await json<{ uploadId: string }>(
    await api.put('/api/v1/admin/live/uploads/m3u', {
      headers: { 'Content-Type': 'application/octet-stream' },
      data: Buffer.from(
        [
          '#EXTM3U',
          ...GROUPS.flatMap((n) => [
            `#EXTINF:-1 tvg-id="vorschlag${pad(n)}.invalid",Vorschlagsender ${pad(n)}`,
            `udp://@233.252.0.${n}:${PORT}`,
          ]),
          '',
        ].join('\n'),
      ),
    }),
  );
  const created = await json<{ id: number }>(
    await api.post('/api/v1/admin/live/sources', {
      data: { kind: 'm3u_file', name: 'Gruppenvorschlag', uploadId: upload.uploadId },
    }),
  );
  const source = async () =>
    json<Source>(await api.get(`/api/v1/admin/live/sources/${created.id}`));
  await expect
    .poll(async () => (await source()).counts.notPermitted, { timeout: 20_000 })
    .toBe(GROUPS.length);

  // LA-02: the notice of the source and its button, by keyboard.
  await page.goto(`${server.url}/admin/live/sources`);
  const free = page
    .getByRole('status')
    .filter({ hasText: 'Gruppenvorschlag' })
    .getByRole('button', { name: 'Diese Ziele freigeben' });
  await resetFocus(page);
  await tabTo(page, free, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Feste Ziele für «Gruppenvorschlag» freigeben' });
  await expect(dialog).toBeVisible();

  // The numbers of the server first, with the focus; the three networks it proposes, the most
  // entries first, and nothing it does not cover.
  const lead = dialog.getByText('3 Netze, 48 Adressen, 27 Sender; danach 3 von 16 Zielen.', {
    exact: true,
  });
  await expectFocusOn(page, lead);
  // Three networks: their fold by protocol and port is open, one line per network.
  const proposed = dialog.getByRole('region', { name: 'Vorgeschlagene Netze' });
  await expect(proposed.getByRole('button', { name: /^UDP\/RTP · Port 5510/ })).toHaveAttribute(
    'aria-expanded',
    'true',
  );
  await expect(proposed.getByRole('listitem')).toHaveText([
    '233.252.0.16/2815 Sender',
    '233.252.0.32/289 Sender',
    '233.252.0.0/283 Sender',
  ]);
  await expect(dialog.getByRole('region', { name: 'Nicht gedeckt' })).toHaveCount(0);
  // Never a group of the list.
  await expect(dialog).not.toContainText(/233\.252\.0\.\d+ ·|233\.252\.0\.\d+:/);

  // An uploaded file has no provider who changes it: V-3 without the sentence about the provider.
  // The confirmation is named by what it covers; V-3 describes it.
  const v3 = dialog.getByRole('checkbox', {
    name: 'Ich gebe 3 Netze mit zusammen 48 Adressen frei, jedes mit einem Port. Damit darf die Senderliste dieser Quelle jedes Gerät in diesen Netzen auf diesen Ports ansprechen, auch ohne dass du es merkst.',
  });
  // V-3 (and the sentence about the provider) describe the checkbox itself.
  await expect(v3).toHaveAccessibleDescription(/^Mit dieser Freigabe darf Slouchcat/);
  await expect(dialog).not.toContainText('Der Anbieter dieser Liste');

  // The source is on and has no interface: the dialog asks for it. The loopback of the test build
  // listens (loopbackListen; the release build refuses it, A-7).
  const iface = dialog.getByRole('combobox', { name: 'Schnittstelle für UDP, RTP und Multicast' });
  await tabTo(page, iface, 6);
  await iface.selectOption('lo');
  await expectFocusOn(page, iface);
  await tabTo(page, v3, 6);
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await tabTo(page, dialog.getByRole('button', { name: 'Vorschlag annehmen' }), 4);
  await page.keyboard.press('Enter');
  await expect(
    page.getByRole('status').filter({ hasText: '3 Netze für «Gruppenvorschlag» freigegeben.' }),
  ).toBeVisible();
  await expect(dialog).toHaveCount(0);

  // The server agrees: three fixed targets /28 over UDP with one port, the interface, and no channel
  // waits any more.
  const after = await source();
  expect(after.listenInterface).toBe('lo');
  expect(
    (after.localTargets ?? []).map((target) => [
      target.protocol,
      `${target.address}/${target.prefixLength}`,
      target.portFrom,
    ]),
  ).toEqual([
    // The source keeps its targets in the order of their addresses.
    ['udp', '233.252.0.0/28', PORT],
    ['udp', '233.252.0.16/28', PORT],
    ['udp', '233.252.0.32/28', PORT],
  ]);
  await expect.poll(async () => (await source()).counts.notPermitted, { timeout: 10_000 }).toBe(0);
  // LA-02: the notice is gone, the row names its targets; the focus went to the title.
  await expect(free).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 1, name: 'Quellen' })).toBeFocused();
  await expect(
    page.getByRole('table', { name: 'Quellen von Live-TV' }).getByRole('row', {
      name: /Gruppenvorschlag/,
    }),
  ).toContainText('3 feste Ziele im Heimnetz · UDP/RTP');
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});
