import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  blockedOverview,
  blockedSource,
  config,
  homeSource,
  importItems,
  imports,
  ingests,
  minutesAgo,
  network,
  overview,
  resolution,
  sources,
  stubLive,
} from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import {
  channel,
  channelPage,
  facets,
  liveRight,
  liveSession,
  SESSION,
  stubViewer,
  type StubChannel,
} from './live-stubs';

// «Nicht freigegeben» (contract 1.50.0): the streams of a channel are targets in the home network
// that nobody confirmed. A missing confirmation is no outage: viewers read who can change it and
// get no «Erneut versuchen» (LS-01 to LS-03, LS-07), the administration says how many channels
// cannot be watched and leads to «Ziele im Heimnetz» of the source (LA-01 to LA-04). Rule 8: Tab,
// Enter, Escape, browser back, visible focus, no focus trap. Against typed stubs; the same against
// the real server is in live-groups-server.spec.ts.

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

const STATUS = 'Nicht freigegeben';
const WHO = 'Der Server-Admin muss die Quelle freigeben';

const channels: StubChannel[] = [
  channel(1, { favorite: true }),
  channel(2, { favorite: true, state: 'not_permitted' }),
  channel(3, { state: 'disturbed' }),
];

/** The viewer API; a tune of a channel that is not allowed ends as the server ends it. */
async function stubWatching(page: Page) {
  await liveRight(page, true);
  let tune = 0;
  return stubViewer(page, (method, path, url, body) => {
    if (method === 'GET' && path === '/home')
      return { recent: [channels[1], channels[2]], favorites: [channels[1]] };
    if (method === 'GET' && path === '/channels') return channelPage(channels, url);
    if (method === 'GET' && path === '/favorites') return channels.slice(0, 2);
    if (method === 'GET' && path === '/channels/facets') return facets(channels);
    const one = /^\/channels\/(\d+)$/.exec(path);
    if (method === 'GET' && one) return channels[Number(one[1]) - 1];
    if (method === 'POST' && (path === '/sessions' || path === `/sessions/${SESSION}/tune`)) {
      const id = (body as Schemas['LiveTuneRequest']).channelId;
      return liveSession(
        channels[id - 1],
        (tune += 1),
        channels[id - 1].state === 'not_permitted'
          ? {
              state: 'start_failed',
              startError: {
                code: 'live_channel_not_permitted',
              } satisfies Schemas['LiveStartError'],
            }
          : {},
      );
    }
    if (method === 'POST' && path === `/sessions/${SESSION}/heartbeat`)
      return { state: 'live', expiresInSeconds: 60 } satisfies Schemas['LiveHeartbeat'];
    if (method === 'DELETE' && path === `/sessions/${SESSION}`) return 204;
    if (path.startsWith('/play/')) return 404;
    return undefined;
  });
}

test('viewers: «Nicht freigegeben» with who can change it, no outage, no retry @keyboard', async ({
  page,
}) => {
  const calls = await stubWatching(page);

  // LS-01: the tile; only the disturbed channel looks like an outage.
  await page.goto('/live');
  const recent = page.getByRole('region', { name: 'Zuletzt gesehen' });
  const tile = recent.getByRole('link', { name: /^2 Testkanal 2 Einschalten/ });
  await expect(tile).toContainText(STATUS);
  await expect(tile).toContainText(WHO);
  await expect(tile).not.toContainText('Gestört');
  await expect(tile).not.toContainText('nicht erreichbar');
  await expect(recent.getByRole('link', { name: /3 Testkanal 3/ })).toContainText('Gestört');
  await resetFocus(page);
  await tabTo(page, tile, 40);

  // LS-03: the row of «Meine Sender».
  await page.goto('/live/channels/favorites');
  await expect(page.getByRole('main').getByText(WHO)).toBeVisible();
  await expect(page.getByRole('main').getByText('Gestört')).toHaveCount(0);

  // LS-02: the row stays and can be tuned (LS-02); Enter opens the player.
  await page.goto('/live/channels');
  const list = page.getByRole('list', { name: 'Sender von Live-TV' });
  const row = list.getByRole('link', { name: /^2 Testkanal 2 Einschalten/ });
  await expect(row).toContainText(STATUS);
  await expect(row).toContainText(WHO);
  await expect(row).not.toContainText('Gestört');
  await resetFocus(page);
  await tabTo(page, row, 40);
  await page.keyboard.press('Enter');

  // LS-07: one sentence, «Anderer Sender» and nothing to try again, which would never help.
  const error = page.getByTestId('live-error');
  await expect(error).toContainText(
    'Dieser Sender ist noch nicht freigegeben. Der Server-Admin muss die Quelle zuerst freigeben.',
  );
  await expect(error).not.toContainText('nicht erreichbar');
  await expect(error.getByRole('button')).toHaveText(['Anderer Sender']);
  await expect(page.getByText(/\.invalid|\d+\.\d+\.\d+\.\d+|:\/\//)).toHaveCount(0);
  const tunes = () =>
    calls.filter((call) => call.method === 'POST' && /sessions$|tune$/.test(call.url)).length;
  expect(tunes()).toBe(1);

  // The channel list of the player says the same; Escape gives it back, another channel plays on.
  const other = error.getByRole('button', { name: 'Anderer Sender' });
  await resetFocus(page);
  await tabTo(page, other, 20);
  await page.keyboard.press('Enter');
  const zap = page.getByRole('region', { name: 'Senderliste' });
  const current = zap.getByRole('button', { name: /^2 Testkanal 2 Einschalten/ });
  await expect(current).toContainText(STATUS);
  await expect(current).not.toContainText('Läuft gerade');
  await expectFocusOn(page, current);
  await page.keyboard.press('ArrowUp');
  await expectFocusOn(page, zap.getByRole('button', { name: /^1 Testkanal 1 Einschalten/ }));
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  await expect(error).toHaveCount(0);
  await expect.poll(tunes).toBe(2);
  await resetFocus(page);
  await expectNoFocusTrap(page);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/\/live\/watch\//);
});

/** «Ziele im Heimnetz» of LA-03 is open and has the focus. */
async function expectInTargets(page: Page, sourceId: number) {
  await expect(page).toHaveURL(new RegExp(`/admin/live/sources/${sourceId}#heimnetz$`));
  const fold = page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true });
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expectFocusOn(page, fold);
  // Not only in the viewport: the fixed header does not cover what has the focus.
  await expect
    .poll(() =>
      fold.evaluate((element) => {
        const box = element.getBoundingClientRect();
        const top = document.elementFromPoint(box.x + box.width / 2, box.y + 2);
        return top !== null && element.contains(top);
      }),
    )
    .toBe(true);
}

const NOTICE = /^1.204 Sender von «Heimliste Beispiel» sind nicht freigegeben\.$/;
const BODY = /Das ist keine Störung: .* Schauen ist erst möglich, wenn du die Ziele freigibst\./;

test('LA-01 and LA-02: the count, the notice and the jump to «Ziele im Heimnetz» @keyboard', async ({
  page,
}) => {
  // A few blocked channels of a source (under half) are a badge, no notice.
  const some = { ...homeSource.counts, notPermitted: 15 };
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/overview') return blockedOverview;
    if (path === '/ingests') return ingests;
    if (path === '/config') return config;
    if (path === '/sources') return [sources[0], { ...homeSource, counts: some }, blockedSource];
    if (path === '/sources/5') return blockedSource;
    if (path.endsWith('/imports')) return imports;
    return undefined;
  });

  // LA-01: not «Bereit», not «gestört», the entry with its way on.
  await page.goto('/admin/live');
  const strip = page.getByRole('group', { name: 'Live-TV in Zahlen' });
  await expect(strip).toContainText('Eingeschränkt');
  await expect(strip).toContainText(/1.204 Sender nicht freigegeben/);
  await expect(strip).toContainText(/von 1.616 · 0 gestört · 1.204 nicht freigegeben/);
  const attention = page.getByRole('list', { name: 'Braucht Aufmerksamkeit' });
  await expect(attention.getByRole('listitem')).toHaveText([
    /1.204 Sender von «Heimliste Beispiel» sind nicht freigegeben und lassen sich nicht schauen, bis du die Ziele im Heimnetz freigibst\./,
  ]);
  await resetFocus(page);
  await tabTo(page, attention.getByRole('link', { name: 'Ziele im Heimnetz öffnen' }), 60);
  await page.keyboard.press('Enter');
  await expectInTargets(page, 5);
  await page.goBack();
  await expect(page.getByRole('heading', { level: 1, name: 'Live-TV' })).toBeVisible();

  // LA-02: one notice, for the source with all its channels blocked; a badge at each.
  await page.goto('/admin/live/sources');
  const table = page.getByRole('table', { name: 'Quellen von Live-TV' });
  await expect(table.getByRole('row', { name: /Heimliste Beispiel/ })).toContainText(
    /1.204 nicht freigegeben/,
  );
  await expect(table.getByRole('row', { name: /Heimnetz Beispiel/ })).toContainText(
    '15 nicht freigegeben',
  );
  await expect(table.getByRole('row', { name: /Kabel Beispiel/ })).not.toContainText(
    'nicht freigegeben',
  );
  const notice = page.getByRole('status').filter({ hasText: 'nicht freigegeben' });
  await expect(notice).toHaveCount(1);
  await expect(notice.getByText(NOTICE)).toBeVisible();
  await expect(notice).toContainText(BODY);
  await resetFocus(page);
  await tabTo(page, notice.getByRole('link', { name: 'Ziele im Heimnetz öffnen' }), 60);
  await page.keyboard.press('Enter');
  await expectInTargets(page, 5);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('LA-03: the fold opens itself, a saved target takes the notice away @keyboard', async ({
  page,
}) => {
  let stored: Schemas['LiveSource'] = blockedSource;
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === '/sources/5') return stored;
    if (method === 'GET' && path === '/sources') return [stored];
    if (method === 'GET' && path === '/overview') return overview({ network: network() });
    if (method === 'POST' && path === '/net-targets/resolve') {
      const body = route.request().postDataJSON() as Schemas['LiveNetTargetResolveRequest'];
      return resolution(body.host, { portFrom: body.portFrom });
    }
    if (method === 'PATCH' && path === '/sources/5') {
      stored = {
        ...blockedSource,
        counts: { ...blockedSource.counts, notPermitted: 0 },
        localTargets: [
          {
            id: 21,
            protocol: 'tcp',
            address: '192.168.1.20',
            prefixLength: 32,
            portFrom: 9981,
            portTo: 9981,
            wide: false,
            confirmedAt: minutesAgo(0),
          },
        ],
        localNotAllowed: [],
      };
      return stored;
    }
    return undefined;
  });
  await page.goto('/admin/live/sources/5');
  const notice = page.getByRole('status').filter({ hasText: 'nicht freigegeben' });
  await expect(notice.getByText(NOTICE)).toBeVisible();
  await expect(notice).toContainText(BODY);
  const fold = page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true });
  await expect(fold).toHaveAttribute('aria-expanded', 'true');

  // Folded by hand, the button of the notice opens it again and moves into it.
  await fold.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await resetFocus(page);
  await tabTo(page, notice.getByRole('button', { name: 'Ziele im Heimnetz öffnen' }), 40);
  await page.keyboard.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expectFocusOn(page, fold);

  // From there Tab reaches the target; checked, taken, confirmed and saved by keyboard.
  await tabTo(page, page.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' }), 10);
  await page.keyboard.type('192.168.1.20');
  await tabTo(page, page.getByRole('textbox', { name: 'Port', exact: true }), 5);
  await page.keyboard.type('9981');
  await page.keyboard.press('Enter');
  await page.getByRole('button', { name: 'Als Ziel übernehmen' }).press('Enter');
  const v3 = page.getByRole('checkbox', { name: /Mit dieser Freigabe darf Slouchcat/ });
  await v3.focus();
  await page.keyboard.press('Space');
  const save = page.getByRole('button', { name: 'Speichern' });
  await save.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(page.getByText('«Heimliste Beispiel» ist gespeichert.')).toBeVisible();
  await expect(notice).toHaveCount(0);
  expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(1);
});

test('a new source and its import: the notice stands where the administrator lands @keyboard', async ({
  page,
}) => {
  const run = {
    ...imports[0],
    counts: { new: 1_204, blockedLocal: 1_204 },
  } satisfies Schemas['LiveImport'];
  let created = false;
  await stubLive(page, (method, path, url) => {
    if (method === 'POST' && path === '/source-tests')
      return {
        result: 'playlist',
        playlist: { entries: 1_204, groups: 0, withLogo: 0 },
        previewImportId: 9,
      } satisfies Schemas['LiveSourceTest'];
    if (method === 'POST' && path === '/sources') {
      created = true;
      return blockedSource;
    }
    if (method !== 'GET') return undefined;
    if (path === '/sources') return created ? [blockedSource] : [];
    if (path === '/sources/5') return blockedSource;
    if (path.endsWith('/imports')) return [run];
    if (path === '/imports/9') return run;
    if (path === '/imports/9/items') {
      const items = importItems[url.searchParams.get('kind') ?? 'new'] ?? [];
      return { items, total: items.length, offset: 0 };
    }
    if (path === '/overview') return overview({ network: network() });
    return undefined;
  });
  await page.goto('/admin/live/sources/new');
  const next = page.getByRole('button', { name: 'Weiter' });
  await next.press('Enter');
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Heimliste Beispiel');
  await page
    .getByRole('textbox', { name: 'Adresse', exact: true })
    .fill('https://iptv.example.invalid/liste.m3u');
  await next.press('Enter');
  await expect(next).toBeEnabled();
  await next.press('Enter');
  // The preview says it before anything is stored (LA-04, with the way back to step 2a).
  await expect(page.getByText(/^1.204 Einträge zeigen auf Ziele im Heimnetz/)).toBeVisible();
  await expect(page.getByText(BODY)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Diese Ziele freigeben' })).toBeVisible();
  await next.press('Enter');
  await next.press('Enter');
  await page.getByRole('button', { name: 'Quelle speichern und Sender übernehmen' }).press('Enter');

  // LA-02 with the new source open: the notice, its button leads into the section.
  await expect(page).toHaveURL(/\/admin\/live\/sources\?open=5$/);
  const notice = page.getByRole('status').filter({ hasText: 'nicht freigegeben' });
  await expect(notice.getByText(NOTICE)).toBeVisible();
  await resetFocus(page);
  await tabTo(page, notice.getByRole('link', { name: 'Ziele im Heimnetz öffnen' }), 60);
  await page.keyboard.press('Enter');
  await expectInTargets(page, 5);

  // LA-04 of a later import: the same words, its button leads there as well.
  await page.goto('/admin/live/sources/5/import/9');
  await expect(page.getByText(BODY)).toBeVisible();
  await resetFocus(page);
  await tabTo(page, page.getByRole('link', { name: 'Diese Ziele freigeben' }), 80);
  await page.keyboard.press('Enter');
  await expectInTargets(page, 5);
});
