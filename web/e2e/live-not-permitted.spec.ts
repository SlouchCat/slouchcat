import type { Locator, Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  channel as adminChannel,
  blockedOverview,
  blockedSource,
  channelRow,
  config,
  diagnostics,
  homeSource,
  importItems,
  imports,
  ingests,
  minutesAgo,
  network,
  overview,
  proposalOf,
  resolution,
  sources,
  stubLive,
} from './admin-live-stubs';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';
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

// «Noch nicht freigegeben» (contract 1.50.0): the streams of a channel are targets in the home
// network that nobody confirmed. A missing confirmation is no outage: viewers read who can change it and
// get no «Erneut versuchen» (LS-01 to LS-03, LS-07), the administration says how many channels
// cannot be watched and leads to «Ziele im Heimnetz» of the source (LA-01 to LA-04). Rule 8: Tab,
// Enter, Escape, browser back, visible focus, no focus trap. Against typed stubs; the same against
// the real server is in live-groups-server.spec.ts.

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

const STATUS = 'Noch nicht freigegeben';
const WHO = 'Gilt für alle Profile. Der Server-Admin kann das ändern.';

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
    'Dieser Sender ist noch nicht freigegeben. Das gilt für alle Profile. Der Server-Admin kann das ändern.',
  );
  await expect(error).not.toContainText('nicht erreichbar');
  await expect(error.getByRole('button')).toHaveText(['Anderer Sender']);
  // Nothing runs on it: no progress of a programme behind the card (14 section 16).
  await expect(page.getByRole('progressbar', { name: 'Fortschritt der Sendung' })).toHaveCount(0);
  // This profile may open the administration: the way to the sources (LA-02). Nothing is live.
  await expect(error.getByRole('link', { name: 'Quellen verwalten' })).toHaveAttribute(
    'href',
    '/admin/live/sources',
  );
  await expect(page.getByText('LIVE', { exact: true })).toHaveCount(0);
  await expect(page.getByText(/\.invalid|\d+\.\d+\.\d+\.\d+|:\/\//)).toHaveCount(0);
  const tunes = () =>
    calls.filter((call) => call.method === 'POST' && /sessions$|tune$/.test(call.url)).length;
  expect(tunes()).toBe(1);

  // The channel list of the player says the same; Escape gives it back, another channel plays on.
  const other = error.getByRole('button', { name: 'Anderer Sender' });
  await resetFocus(page);
  await tabTo(page, other, 20);
  await tabTo(page, error.getByRole('link', { name: 'Quellen verwalten' }), 2);
  await page.keyboard.press('Shift+Tab');
  await expectFocusOn(page, other);
  await page.keyboard.press('Enter');
  // The list answers the error: the card does not shine through it.
  await expect(error).toBeHidden();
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

for (const [who, change] of [
  ['a user', { role: 'user' }],
  ['a profile that is not the primary one of an administrator', { isPrimary: false }],
] as const) {
  test(`the player of ${who} has no way into the administration`, async ({ page }) => {
    await stubWatching(page);
    await page.route('**/api/v1/auth/session', async (route) => {
      const response = await route.fetch();
      const body = (await response.json()) as Schemas['SessionInfo'];
      body.live = { tv: true };
      if ('role' in change) body.account.role = change.role;
      else if (body.profile) body.profile.isPrimary = change.isPrimary;
      await route.fulfill({ response, json: body });
    });
    await page.goto('/live/watch/2');
    const error = page.getByTestId('live-error');
    await expect(error).toContainText('Dieser Sender ist noch nicht freigegeben.');
    await expect(error.getByRole('button')).toHaveText(['Anderer Sender']);
    await expect(error.getByRole('link')).toHaveCount(0);
  });
}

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

/**
 * «Diese Ziele freigeben» of LA-02 or LA-04 (`free`, it has the focus): the dialog «Vorschlag» of the
 * server (ninth addendum to question 37), and its way by hand into «Ziele im Heimnetz».
 */
async function byHand(page: Page, free: Locator, name = 'Heimliste Beispiel') {
  await expectFocusOn(page, free);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: `Feste Ziele für «${name}» freigeben` });
  await expect(dialog).toBeVisible();
  const manual = dialog.getByRole('link', { name: 'Ziele von Hand eintragen' });
  await tabTo(page, manual, 20);
  await page.keyboard.press('Enter');
}

const NOTICE = /^1.204 Sender von «Heimliste Beispiel» sind nicht freigegeben\.$/;
const BODY = 'Das ist keine Störung. Schauen geht erst, wenn du den Zugriff im Heimnetz freigibst.';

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
    if (path === '/sources/5/net-target-proposal') return proposalOf(blockedSource);
    if (path.endsWith('/imports')) return imports;
    return undefined;
  });

  // LA-01: not «Bereit», not «gestört», the entry with its way on.
  await page.goto('/admin/live');
  const strip = page.getByRole('group', { name: 'Live-TV in Zahlen' });
  await expect(strip).toContainText('Eingeschränkt');
  // «Sender» says the number, «Zustand» only why.
  await expect(strip).toContainText('EingeschränktSender nicht freigegeben');
  await expect(strip).toContainText(/von 1.616 · 0 gestört · 1.204 nicht freigegeben/);
  const attention = page.getByRole('list', { name: 'Braucht Aufmerksamkeit' });
  await expect(attention.getByRole('listitem')).toHaveText([
    /1.204 Sender von «Heimliste Beispiel» sind nicht freigegeben\. Schauen geht erst, wenn du den Zugriff im Heimnetz freigibst\./,
  ]);
  await resetFocus(page);
  await tabTo(page, attention.getByRole('link', { name: 'Diese Ziele freigeben' }), 60);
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
  // The notice is said once: the fold-out of its source names only networks and ports, the one of
  // the other source the number and the way as well. Every way has the same name.
  await table.getByRole('button', { name: 'Heimliste Beispiel', exact: true }).press('Enter');
  await expect(
    page.getByRole('list', { name: 'Netze und Ports ausserhalb der Freigabe' }),
  ).toContainText('192.168.1.16/28');
  await expect(page.getByText(/Ohne Freigabe verbindet Slouchcat nicht\./)).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Diese Ziele freigeben' })).toHaveCount(1);
  await table.getByRole('button', { name: 'Heimnetz Beispiel', exact: true }).press('Enter');
  await expect(
    page.getByText(
      '15 Sender zeigen auf Ziele im Heimnetz ausserhalb der Freigabe. Ohne Freigabe verbindet Slouchcat nicht.',
    ),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: 'Diese Ziele freigeben' })).toHaveCount(2);
  await resetFocus(page);
  const free = notice.getByRole('button', { name: 'Diese Ziele freigeben' });
  await tabTo(page, free, 60);
  await byHand(page, free);
  await expectInTargets(page, 5);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

/** 55 failed imports of other sources, every one newer than the blocked source (QA case 1). */
const failedImports = Array.from({ length: 55 }, (_, index) => ({
  kind: 'source_import_failed',
  sourceId: 100 + index,
  sourceName: `Fehlimport ${index + 1}`,
  code: 'timeout',
  since: minutesAgo(index),
})) satisfies Schemas['LiveAttention'][];

test('more than 50 newer entries: LA-01, LA-02 and LA-03 keep the hint and the way @keyboard', async ({
  page,
}) => {
  // The server keeps `source_not_permitted` beyond its 50 entries (S-11); LA-02 and LA-03 take the
  // decision from the source, so neither an overview of 50 newer entries nor a failed overview
  // hides it there.
  let answer: 'all' | 'cut' | 'failed' = 'all';
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/overview') {
      if (answer === 'failed') return 500;
      return {
        ...blockedOverview,
        attention:
          answer === 'all'
            ? [
                ...failedImports,
                ...blockedOverview.attention.map((entry) => ({ ...entry, since: minutesAgo(90) })),
              ]
            : failedImports.slice(0, 50),
      } satisfies Schemas['LiveOverview'];
    }
    if (path === '/ingests') return ingests;
    if (path === '/config') return config;
    if (path === '/sources') return [blockedSource];
    if (path === '/sources/5') return blockedSource;
    if (path === '/sources/5/net-target-proposal') return proposalOf(blockedSource);
    if (path.endsWith('/imports')) return imports;
    return undefined;
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/admin/live');
  const attention = page.getByRole('list', { name: 'Braucht Aufmerksamkeit' });
  await expect(attention.getByRole('listitem')).toHaveCount(56);
  await expect(
    attention
      .getByRole('listitem')
      .filter({ hasText: /«Heimliste Beispiel» sind nicht freigegeben/ }),
  ).toHaveCount(1);
  await resetFocus(page);
  await tabTo(page, attention.getByRole('link', { name: 'Diese Ziele freigeben' }), 160);
  await page.keyboard.press('Enter');
  await expectInTargets(page, 5);
  await expect(page.getByText(NOTICE)).toBeVisible();

  for (const which of ['cut', 'failed'] as const) {
    answer = which;
    await page.goto('/admin/live/sources');
    const notice = page.getByRole('status').filter({ hasText: 'nicht freigegeben' });
    await expect(notice.getByText(NOTICE)).toBeVisible();
    await resetFocus(page);
    const free = notice.getByRole('button', { name: 'Diese Ziele freigeben' });
    await tabTo(page, free, 60);
    await byHand(page, free);
    await expectInTargets(page, 5);
    await expect(page.getByText(NOTICE)).toBeVisible();
    await expect(page.getByRole('button', { name: 'Diese Ziele freigeben' }).first()).toBeVisible();
  }
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('LA-01 with 55 newer entries: the source that waits for targets stands first, on a desktop in the first screen', async ({
  page,
}) => {
  // The server sorts «Braucht Aufmerksamkeit» by time; the page keeps `source_not_permitted` ahead
  // of every other entry, whose order stays.
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/overview')
      return {
        ...blockedOverview,
        attention: [
          ...failedImports,
          ...blockedOverview.attention.map((entry) => ({ ...entry, since: minutesAgo(90) })),
        ],
      } satisfies Schemas['LiveOverview'];
    if (path === '/ingests') return ingests;
    if (path === '/config') return config;
    if (path === '/sources') return [blockedSource];
    return undefined;
  });
  for (const size of [
    { width: 1440, height: 900 },
    { width: 390, height: 844 },
  ]) {
    await page.setViewportSize(size);
    await page.goto('/admin/live');
    const items = page.getByRole('list', { name: 'Braucht Aufmerksamkeit' }).getByRole('listitem');
    await expect(items).toHaveCount(56);
    await expect(items.first()).toContainText('«Heimliste Beispiel» sind nicht freigegeben');
    await expect(items.nth(1)).toContainText('Fehlimport 1');
    await expect(items.last()).toContainText('Fehlimport 55');
    // At the top of the card: on a desktop in the first screen without scrolling; on a phone the
    // card itself starts below the head of the page, and the hint is the first thing in it.
    expect(await page.evaluate(() => window.scrollY)).toBe(0);
    const list = await page.getByRole('list', { name: 'Braucht Aufmerksamkeit' }).boundingBox();
    const link = await items
      .first()
      .getByRole('link', { name: 'Diese Ziele freigeben' })
      .boundingBox();
    expect(list).not.toBeNull();
    expect(link).not.toBeNull();
    const bottom = (link?.y ?? Infinity) + (link?.height ?? 0);
    expect(bottom - (list?.y ?? 0)).toBeLessThanOrEqual(200);
    if (size.width >= 1024) expect(bottom).toBeLessThanOrEqual(size.height);
  }
});

test('LA-01: «Diese Ziele freigeben» is a target of 44 px on a phone, of 24 px with a mouse', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/overview') return blockedOverview;
    if (path === '/ingests') return ingests;
    if (path === '/config') return config;
    if (path === '/sources') return [blockedSource];
    return undefined;
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/admin/live');
  const link = page
    .getByRole('list', { name: 'Braucht Aufmerksamkeit' })
    .getByRole('link', { name: 'Diese Ziele freigeben' });
  await expect(link).toBeVisible();
  const box = await link.boundingBox();
  expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
    true,
  );
  // With a mouse from 768 px the link keeps its line, but stays a target of at least 24 px
  // (WCAG 2.5.8).
  for (const width of [768, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(link).toBeVisible();
    expect((await link.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(24);
  }
});

test('LA-02 and LA-03 with text at 200 %, and every control of LA-02 wholly in view by Tab @keyboard', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/overview') return blockedOverview;
    if (path === '/sources') return [...sources, homeSource, blockedSource];
    if (path === '/sources/5') return blockedSource;
    if (path === '/sources/5/net-target-proposal') return proposalOf(blockedSource);
    if (path.endsWith('/imports')) return imports;
    return undefined;
  });
  // The button of the notice breaks its label instead of widening the page.
  await page.setViewportSize({ width: 390, height: 844 });
  for (const url of ['/admin/live/sources', '/admin/live/sources/5']) {
    await page.goto(url);
    await expect(page.getByText(NOTICE)).toBeVisible();
    await page.addStyleTag({ content: 'html { font-size: 200%; }' });
    // The button of the notice: on LA-03 the open fold has one of its own below.
    const free = page
      .getByRole('main')
      .getByRole('button', { name: 'Diese Ziele freigeben' })
      .first();
    await expect
      .poll(() => free.evaluate((element) => element.getBoundingClientRect().right))
      .toBeLessThanOrEqual(390);
  }

  // At 1280 px the table scrolls sideways: a control it showed only in part comes wholly into view.
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/admin/live/sources');
  const frame = page.getByRole('table', { name: 'Quellen von Live-TV' }).locator('..');
  await expect(frame).toBeVisible();
  await resetFocus(page);
  for (let presses = 0; presses < 60; presses += 1) {
    await page.keyboard.press('Tab');
    const cut = await frame.evaluate((box) => {
      const focused = document.activeElement;
      if (!focused || focused === box || !box.contains(focused)) return 0;
      const own = focused.getBoundingClientRect();
      const edge = box.getBoundingClientRect();
      return Math.max(0, edge.left - own.left, own.right - edge.right);
    });
    expect(cut, `Tab ${presses + 1}`).toBeLessThanOrEqual(1);
  }
});

test('LA-03: from the notice to the network and port, a target, and the notice is gone @keyboard', async ({
  page,
}) => {
  let stored: Schemas['LiveSource'] = blockedSource;
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === '/sources/5') return stored;
    if (method === 'GET' && path === '/sources/5/net-target-proposal') return proposalOf(stored);
    if (method === 'GET' && path === '/sources') return [stored];
    if (method === 'GET' && path === '/overview')
      return stored.counts.notPermitted === 0 ? overview({ network: network() }) : blockedOverview;
    if (method === 'POST' && path === '/net-targets/resolve') {
      const body = route.request().postDataJSON() as Schemas['LiveNetTargetResolveRequest'];
      return resolution(body.host, { portFrom: body.portFrom, protocol: body.protocol });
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
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/admin/live/sources/5');
  await expect(page.getByText(NOTICE)).toBeVisible();
  await expect(page.getByText(BODY)).toBeVisible();
  const fold = page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true });
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText(/^keine · 1.204 Sender warten$/)).toBeVisible();
  // Where there is room the way back comes first, as in LA-04. On a phone the save bar does not
  // cover the button before anything is scrolled.
  // The button of the notice; the open fold has one of its own below.
  const jump = page.getByRole('button', { name: 'Diese Ziele freigeben' }).first();
  const back = page.getByRole('main').getByRole('link', { name: 'Quellen', exact: true }).last();
  const y = async (locator: Locator) => (await locator.boundingBox())?.y ?? Number.NaN;
  const backFirst = async () => (await y(back)) < (await y(jump));
  await page.setViewportSize({ width: 768, height: 1024 });
  await expect.poll(backFirst).toBe(true);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(backFirst).toBe(false);
  expect(
    await jump.evaluate((element) => {
      const box = element.getBoundingClientRect();
      const bar = document.querySelector('[data-save-bar]')!.getBoundingClientRect();
      return window.scrollY === 0 && box.bottom < bar.top;
    }),
  ).toBe(true);

  // Folded by hand, the button of the notice shows the proposal; its way by hand opens the fold
  // again and moves into it.
  await fold.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await page.evaluate(() => window.scrollTo(0, 0));
  await resetFocus(page);
  await tabTo(page, jump, 40);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', {
    name: 'Feste Ziele für «Heimliste Beispiel» freigeben',
  });
  await tabTo(page, dialog.getByRole('button', { name: 'Ziele von Hand eintragen' }), 20);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expectFocusOn(page, fold);

  // There the network and port to allow, and the steps; never an address (12 4.5). The one row
  // brings its port and protocol, the device stays empty.
  const waiting = page.getByRole('region', { name: 'Ziele im Heimnetz ausserhalb der Freigabe' });
  await expect(waiting.getByRole('listitem').first()).toContainText(
    'http · 192.168.1.16/28 · Port 9981',
  );
  await expect(waiting.getByRole('listitem')).toHaveText([
    /192\.168\.1\.16\/28.*1.204 Sender$/,
    'Trage das Gerät aus diesem Netz mit diesem Port ein, bei mehreren Zeilen jedes einzeln.',
    'Wähle «Prüfen» und danach «Als Ziel übernehmen».',
    'Bestätige die Freigabe und wähle «Speichern».',
  ]);
  const device = page.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' });
  const port = page.getByRole('textbox', { name: 'Port', exact: true });
  await expect(device).toHaveValue('');
  await expect(port).toHaveValue('9981');
  await expect(page.getByRole('radio', { name: /Abruf über HTTP oder HTTPS/ })).toBeChecked();
  await expect(page.getByText('192.168.1.20', { exact: true })).toHaveCount(0);

  // Device, «Prüfen», «Als Ziel übernehmen», the confirmation, «Speichern»: all by Tab and key.
  await tabTo(page, device, 10);
  await page.keyboard.type('192.168.1.20');
  await tabTo(page, port, 5);
  await tabTo(page, page.getByRole('button', { name: 'Prüfen' }), 5);
  await page.keyboard.press('Enter');
  const take = page.getByRole('button', { name: 'Als Ziel übernehmen' });
  await expect(take).toBeVisible();
  await tabTo(page, take, 5);
  await page.keyboard.press('Enter');
  await expectFocusOn(page, device);
  await tabTo(page, page.getByRole('checkbox', { name: /Mit dieser Freigabe darf Slouchcat/ }), 12);
  await page.keyboard.press('Space');
  await tabTo(page, page.getByRole('button', { name: 'Speichern' }), 20);
  await page.keyboard.press('Enter');
  await expect(
    page.getByText('«Heimliste Beispiel» ist gespeichert.', { exact: true }),
  ).toBeVisible();
  await expect(page.getByText(NOTICE)).toHaveCount(0);
  await expect(waiting).toHaveCount(0);
  await expect(page.getByText('1 bestätigt', { exact: true })).toBeVisible();
  expect(calls.find((call) => call.url === '/net-targets/resolve')?.body).toEqual({
    host: '192.168.1.20',
    portFrom: 9981,
    protocol: 'tcp',
    sourceId: 5,
  });
  expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(1);
});

test('LA-03: below half the fold opens without the notice, a save says what still waits @keyboard', async ({
  page,
}) => {
  const counts = { ...homeSource.counts, notPermitted: 15 };
  const some = { ...homeSource, counts } satisfies Schemas['LiveSource'];
  await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === '/sources/4') return some;
    if (method === 'GET' && path === '/sources') return [some];
    // Not in «Braucht Aufmerksamkeit»: the server says it is less than half.
    if (method === 'GET' && path === '/overview') return overview({ network: network() });
    if (method === 'POST' && path === '/net-targets/resolve') {
      const body = route.request().postDataJSON() as Schemas['LiveNetTargetResolveRequest'];
      return resolution(body.host, { portFrom: body.portFrom, hostname: true });
    }
    if (method === 'PATCH' && path === '/sources/4') return { ...some, name: 'Heimnetz neu' };
    return undefined;
  });
  await page.goto('/admin/live/sources/4');
  await expect(page.getByRole('heading', { level: 1, name: 'Heimnetz Beispiel' })).toBeVisible();
  await expect(page.getByText(BODY)).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true }),
  ).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText('2 bestätigt · 15 Sender warten · Schnittstelle eth0')).toBeVisible();
  // Two rows: none of them is the port to suggest.
  const waiting = page.getByRole('region', { name: 'Ziele im Heimnetz ausserhalb der Freigabe' });
  await expect(waiting).toContainText('udp · 239.10.1.0/28 · Port 5000');
  await expect(page.getByRole('textbox', { name: 'Port', exact: true })).toHaveValue('');

  await page.getByRole('button', { name: 'Allgemein', exact: true }).press('Enter');
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Heimnetz neu');
  const save = page.getByRole('button', { name: 'Speichern' });
  await resetFocus(page);
  await tabTo(page, save, 60);
  await page.keyboard.press('Enter');
  await expect(
    page.getByRole('status').filter({
      hasText: '«Heimnetz neu» ist gespeichert. 15 Sender sind noch nicht freigegeben.',
    }),
  ).toBeVisible();
});

test('one blocked channel, and an old import whose targets are allowed now', async ({ page }) => {
  const run = {
    ...imports[0],
    counts: { ...imports[0].counts, blockedLocal: 15 },
  } satisfies Schemas['LiveImport'];
  const one = {
    ...blockedSource,
    counts: { ...blockedSource.counts, channels: 1, active: 1, notPermitted: 1 },
    localNotAllowed: [{ network: '192.168.1.16/28', port: 9981, scheme: 'http', entries: 1 }],
  } satisfies Schemas['LiveSource'];
  let current: Schemas['LiveSource'] = one;
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/sources') return [current];
    if (path === '/sources/5') return current;
    if (path === '/sources/5/net-target-proposal') return proposalOf(current);
    if (path === '/overview')
      return {
        ...blockedOverview,
        attention: [{ ...blockedOverview.attention[0], count: 1 }],
      } satisfies Schemas['LiveOverview'];
    if (path.endsWith('/imports')) return [run];
    if (path === '/imports/9') return run;
    if (path === '/imports/9/items') return { items: [], total: 0, offset: 0 };
    return undefined;
  });
  await page.goto('/admin/live/sources');
  await expect(
    page.getByText('1 Sender von «Heimliste Beispiel» ist nicht freigegeben.', { exact: true }),
  ).toBeVisible();
  await expect(page.getByText(BODY)).toBeVisible();

  // LA-04 says what is blocked now (one entry), not what the run had (15).
  await page.goto('/admin/live/sources/5/import/9');
  await expect(
    page.getByText('1 Sender zeigt auf ein Ziel im Heimnetz ausserhalb der Freigabe.'),
  ).toBeVisible();
  await expect(
    page.getByText('Dieser Sender lässt sich erst nach der Freigabe schauen.'),
  ).toBeVisible();
  // Once allowed, the run only says what it was: nothing to do, no warning.
  current = {
    ...one,
    counts: { ...one.counts, notPermitted: 0 },
    localNotAllowed: [],
  };
  await page.reload();
  await expect(
    page.getByText(
      'Bei diesem Import zeigten 15 Sender auf Ziele im Heimnetz ausserhalb der Freigabe.',
    ),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: 'Diese Ziele freigeben' })).toHaveCount(0);
  await expect(page.getByText(/erst nach der Freigabe/)).toHaveCount(0);
});

const ENTRIES = 'Diese Sender lassen sich erst nach der Freigabe schauen.';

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
    if (path === '/sources/5/net-target-proposal') return proposalOf(blockedSource);
    if (path.endsWith('/imports')) return [run];
    if (path === '/imports/9') return created ? run : { ...run, outcome: 'preview' };
    if (path === '/imports/9/items') {
      const items = importItems[url.searchParams.get('kind') ?? 'new'] ?? [];
      return { items, total: items.length, offset: 0 };
    }
    if (path === '/overview') return created ? blockedOverview : overview({ network: network() });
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
  await expect(page.getByText(/^1.204 Sender zeigen auf Ziele im Heimnetz/)).toBeVisible();
  await expect(page.getByText(ENTRIES)).toBeVisible();
  // The preview knows no networks yet (contract): it says where they stand.
  await expect(
    page.getByText(
      'Welche Netze und Ports es sind, siehst du nach dem Speichern bei der Quelle unter «Ziele im Heimnetz».',
    ),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: 'Diese Ziele freigeben' })).toBeVisible();
  await next.press('Enter');
  await next.press('Enter');
  await page.getByRole('button', { name: 'Quelle speichern und Sender übernehmen' }).press('Enter');

  // LA-02 with the new source open: the notice, its button leads into the section.
  await expect(page).toHaveURL(/\/admin\/live\/sources\?open=5$/);
  const notice = page.getByRole('status').filter({ hasText: 'nicht freigegeben' });
  await expect(notice.getByText(NOTICE)).toBeVisible();
  await resetFocus(page);
  const free = notice.getByRole('button', { name: 'Diese Ziele freigeben' });
  await tabTo(page, free, 60);
  await byHand(page, free);
  await expectInTargets(page, 5);

  // LA-04 of a later import: what is blocked now with its networks, and the same way.
  await page.goto('/admin/live/sources/5/import/9');
  await expect(page.getByText(ENTRIES)).toBeVisible();
  await expect(page.getByText('http · 192.168.1.16/28 · Port 9981')).toBeVisible();
  await resetFocus(page);
  const again = page.getByRole('button', { name: 'Diese Ziele freigeben' });
  await tabTo(page, again, 80);
  await byHand(page, again);
  await expectInTargets(page, 5);
});

test('a new list: the preview and step 2a name the networks and ports before saving @keyboard', async ({
  page,
}) => {
  // The test of the new list names its entries outside the targets per network and port (S-12,
  // 15 3.4); invented groups of MCAST-TEST-NET only.
  const rows = [
    { network: '233.252.0.0/28', port: 5510, scheme: 'udp', entries: 12 },
  ] satisfies Schemas['LiveLocalNotAllowed'][];
  const run = {
    ...imports[0],
    outcome: 'preview',
    counts: { new: 12, blockedLocal: 12 },
  } satisfies Schemas['LiveImport'];
  await stubLive(page, (method, path, url, route) => {
    if (method === 'POST' && path === '/source-tests')
      return {
        result: 'playlist',
        playlist: { entries: 12, groups: 0, withLogo: 0 },
        previewImportId: 9,
        localNotAllowed: rows,
      } satisfies Schemas['LiveSourceTest'];
    if (method === 'POST' && path === '/net-targets/resolve') {
      const body = route.request().postDataJSON() as Schemas['LiveNetTargetResolveRequest'];
      return resolution(body.host, { ...body, protocol: body.protocol });
    }
    if (method !== 'GET') return undefined;
    if (path === '/sources') return [];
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
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Multicast neu');
  await page
    .getByRole('textbox', { name: 'Adresse', exact: true })
    .fill('https://iptv.example.invalid/gruppen.m3u');
  await next.press('Enter');
  await expect(next).toBeEnabled();
  await next.press('Enter');

  // The preview: the network and the port with their number, never an address.
  await expect(page.getByText(/^12 Sender zeigen auf Ziele im Heimnetz/)).toBeVisible();
  const outside = page.getByRole('list', { name: 'Netze und Ports ausserhalb der Freigabe' });
  await expect(outside.getByRole('listitem')).toHaveText([/^udp · 233\.252\.0\.0\/28 · Port 5510/]);
  await expect(page.getByText(/siehst du nach dem Speichern/)).toHaveCount(0);
  await resetFocus(page);
  await tabTo(page, page.getByRole('button', { name: 'Diese Ziele freigeben' }), 40);
  await page.keyboard.press('Enter');

  // Step 2a: the same rows, the steps for groups, the port of the row; nothing is stored yet.
  const heading = page.getByRole('heading', { name: '2a · Feste Ziele im Heimnetz', exact: true });
  await expectFocusOn(page, heading);
  const waiting = page.getByRole('region', { name: 'Ziele im Heimnetz ausserhalb der Freigabe' });
  await expect(
    waiting.getByText('Bestätigte Ziele: 0 von höchstens 16 · 12 Sender warten', {
      exact: true,
    }),
  ).toBeVisible();
  await expect(waiting.getByRole('listitem').first()).toHaveText(
    /^udp · 233\.252\.0\.0\/28 · Port 551012 Sender$/,
  );
  await expect(waiting).toContainText('Wähle unten bei «Schnittstelle für UDP, RTP und Multicast»');
  await expect(waiting).not.toContainText('Gerät');
  // The wizard has no «Speichern»: «Weiter», and the targets are saved with the last button.
  await expect(
    waiting.getByText(
      'Bestätige die Freigabe und wähle «Weiter». Gespeichert werden die Ziele erst mit «Quelle speichern und Sender übernehmen», spätestens 10 Minuten nach dem ersten «Prüfen».',
      { exact: true },
    ),
  ).toBeVisible();
  await expect(waiting).not.toContainText('«Speichern»');
  // The ten minutes stand once, in that last step.
  await expect(
    waiting.getByText('Jedes weitere Ziel trägst du auf dieselbe Weise ein.', { exact: true }),
  ).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Port', exact: true })).toHaveValue('5510');
  const host = page.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' });
  await tabTo(page, host, 60);
  await tabTo(page, page.getByRole('button', { name: 'Netz statt Adresse …' }), 6);
  await page.keyboard.press('Enter');
  const net = page.getByRole('textbox', { name: 'Netz', exact: true });
  await net.fill('233.252.0.0/28');
  await net.press('Enter');
  await tabTo(
    page,
    page.getByRole('checkbox', { name: /Ich gebe 16 Adressen und 1 Port frei/ }),
    8,
  );
  await page.keyboard.press('Space');
  await tabTo(page, page.getByRole('button', { name: 'Als Ziel übernehmen' }), 4);
  await page.keyboard.press('Enter');
  await expect(
    waiting.getByText(
      'Bestätigte Ziele: 0 von höchstens 16 · 12 Sender warten · noch nicht gespeichert: 1',
      { exact: true },
    ),
  ).toBeVisible();
  for (const width of [390, 768, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    ).toBe(true);
  }
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

/** LA-06 of a channel whose every stream is blocked. */
const channel3 = () => ({
  ...adminChannel(3),
  status: 'not_permitted',
  state: 'not_permitted',
});

test('channels imported but off: no count, but the fold and LA-04 say what to do @keyboard', async ({
  page,
}) => {
  // Nobody sees the channels, so none counts and nothing is in «Braucht Aufmerksamkeit».
  const off = {
    ...blockedSource,
    newChannelsEnabled: false,
    counts: { ...blockedSource.counts, active: 0, notPermitted: 0 },
  } satisfies Schemas['LiveSource'];
  const run = {
    ...imports[0],
    counts: { new: 1_204, blockedLocal: 1_204 },
  } satisfies Schemas['LiveImport'];
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/sources') return [off];
    if (path === '/sources/5') return off;
    if (path === '/sources/5/net-target-proposal') return proposalOf(off);
    if (path === '/overview') return overview({ network: network() });
    if (path.endsWith('/imports')) return [run];
    if (path === '/imports/9') return run;
    if (path === '/imports/9/items') return { items: [], total: 0, offset: 0 };
    return undefined;
  });
  // LA-04, where the import ends: the entries, their networks and the way to them.
  await page.goto('/admin/live/sources/5/import/9');
  await expect(page.getByText(ENTRIES)).toBeVisible();
  await expect(page.getByText('http · 192.168.1.16/28 · Port 9981')).toBeVisible();
  await resetFocus(page);
  const free = page.getByRole('button', { name: 'Diese Ziele freigeben' });
  await tabTo(page, free, 80);
  await byHand(page, free);
  await expectInTargets(page, 5);

  // LA-03 without the jump: no notice about channels, but the open fold with what waits.
  await page.goto('/admin/live/sources/5');
  await expect(
    page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true }),
  ).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText(/^keine · 1.204 Sender warten$/)).toBeVisible();
  await expect(
    page.getByRole('region', { name: 'Ziele im Heimnetz ausserhalb der Freigabe' }),
  ).toContainText('192.168.1.16/28');
  await expect(page.getByText(BODY)).toHaveCount(0);

  // LA-02: no notice, the fold-out has the networks and the way.
  await page.goto('/admin/live/sources?open=5');
  await expect(page.getByText(/Ohne Freigabe verbindet Slouchcat nicht\./)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Diese Ziele freigeben' })).toHaveCount(1);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('LA-01, LA-05, LA-06, LA-12 and LA-13 show the state and count no outage @keyboard', async ({
  page,
}) => {
  const rows = [
    { ...channelRow(2), notPermittedStreams: 1 },
    {
      ...channelRow(3),
      status: 'not_permitted',
      activeSourceName: undefined,
      streamCount: 2,
      notPermittedStreams: 2,
    },
  ] satisfies Schemas['AdminLiveChannelRow'][];
  const waiting = {
    channelId: 3,
    channelName: 'Testkanal 3',
    number: 3,
    state: 'not_permitted',
    error: 'live_channel_not_permitted',
    reasons: ['permanent'],
    since: minutesAgo(12),
    viewers: 0,
  } satisfies Schemas['LiveIngest'];
  let stubbed: Schemas['LiveSource'][] = [...sources];
  await stubLive(page, (method, path, url) => {
    if (method !== 'GET') return undefined;
    // Fewer than half of a source's channels: the server sends no entry.
    if (path === '/overview')
      return {
        ...overview(),
        counts: { ...overview().counts, disturbed: 0, ingests: 1, channelsNotPermitted: 1 },
        attention: [],
      } satisfies Schemas['LiveOverview'];
    if (path === '/config') return config;
    if (path === '/ingests') return [ingests[0], waiting];
    if (path === '/diagnostics')
      return {
        ...diagnostics,
        now: [
          {
            channelId: 15,
            name: 'Testkanal Info',
            kind: 'unreachable',
            since: minutesAgo(29),
          },
          {
            channelId: 3,
            name: 'Testkanal 3',
            kind: 'not_permitted',
            since: minutesAgo(12),
          },
        ] satisfies Schemas['LiveDisturbance'][],
      };
    if (path === '/events') return { items: [], total: 0, offset: 0 };
    if (path === '/sources') return stubbed;
    if (path === '/groups' || path === '/schedules') return [];
    if (path === '/duplicates') return { items: [], total: 0, offset: 0 };
    if (path === '/channels') {
      const items = url.searchParams.get('status') === 'not_permitted' ? [rows[1]] : rows;
      return {
        items,
        total: items.length,
        offset: 0,
        counts: { active: 2, total: 2, byStatus: { not_permitted: 1 } },
      };
    }
    if (path === '/channels/3')
      return {
        ...channel3(),
        streams: channel3().streams.map((stream) => ({ ...stream, state: 'local_not_allowed' })),
      };
    return undefined;
  });

  // LA-01: never «Alles in Ordnung» beside «Eingeschränkt»; the waiting channel has no receiver.
  await page.goto('/admin/live');
  const attention = page.getByRole('list', { name: 'Braucht Aufmerksamkeit' });
  await expect(attention.getByRole('listitem')).toHaveText([
    /^1 Sender ist noch nicht freigegeben\.Quellen verwalten$/,
  ]);
  await expect(page.getByText('Alles in Ordnung.')).toHaveCount(0);
  await expect(
    page.getByRole('list', { name: 'Aktive Eingänge' }).getByRole('listitem'),
  ).toHaveCount(1);
  await resetFocus(page);
  await tabTo(page, attention.getByRole('link', { name: 'Quellen verwalten' }), 60);

  // LA-05: the mixed channel is available and shows its blocked stream; the filter by keyboard.
  await page.goto('/admin/live/channels');
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  const mixed = table.getByRole('row', { name: /Testkanal 2\b/ });
  await expect(mixed).toContainText('Verfügbar');
  await expect(mixed).toContainText('1 Stream nicht freigegeben');
  // All of it is to be read, not cut off.
  expect(
    await mixed
      .getByText('1 Stream nicht freigegeben')
      .evaluate((element) => element.scrollWidth <= element.clientWidth),
  ).toBe(true);
  await expect(mixed).not.toContainText('Gestört');
  const all = table.getByRole('row', { name: /Testkanal 3\b/ });
  await expect(all).toContainText('Ziel im Heimnetz nicht freigegeben');
  await expect(all).not.toContainText(/Gestört|aktiv:|Streams nicht freigegeben/);
  await page.getByLabel('Zustand').selectOption('not_permitted');
  await expect(page).toHaveURL(/status=not_permitted/);
  await expect(table.getByRole('rowheader')).toHaveCount(1);

  // LA-06: the state, and no stream is the active one.
  await page.goto('/admin/live/channels?edit=3');
  const dialog = page.getByRole('dialog', { name: 'Testkanal 3' });
  await expect(dialog).toContainText('Ziel im Heimnetz nicht freigegeben');
  await expect(dialog.getByText('2 Quellen, keine freigegeben')).toBeVisible();
  await expect(dialog.getByText(/aktiv: /)).toHaveCount(0);

  // LA-12: one receiver, the waiting channel with its state and nothing to renew or to move.
  await page.goto('/admin/live/streams');
  await expect(page.getByText('1 von 8', { exact: true })).toBeVisible();
  const ingest = page.getByRole('row', { name: /Testkanal 3/ });
  await expect(ingest.getByText('Ziel im Heimnetz nicht freigegeben')).toHaveCount(1);
  await expect(ingest.getByRole('button', { name: /neu verbinden/i })).toHaveCount(0);

  // LA-13: not under «Jetzt gestört», but in a table of its own.
  await page.goto('/admin/live/diagnostics');
  const numbers = page.getByRole('group', { name: 'Überwachung in Zahlen' });
  await expect(numbers).toContainText(/Jetzt gestört1(?!\d)/);
  const disturbedNow = page.getByRole('table', { name: 'Jetzt gestört' });
  await expect(disturbedNow).not.toContainText('Testkanal 3');
  const notAllowed = page.getByRole('region', { name: 'Nicht freigegeben' });
  await expect(
    notAllowed.getByRole('heading', { level: 2, name: 'Nicht freigegeben' }),
  ).toBeVisible();
  await expect(notAllowed.getByRole('table', { name: 'Nicht freigegeben' })).toContainText(
    'Testkanal 3',
  );
  // A section of its own, with the way to the sources: more than one may wait.
  await expect(
    page.getByRole('region', { name: 'Jetzt gestört' }).getByText('Nicht freigegeben'),
  ).toHaveCount(0);
  await resetFocus(page);
  await tabTo(page, notAllowed.getByRole('link', { name: 'Quellen verwalten' }), 120);
  // Only one source waits: straight to its targets.
  stubbed = [...sources, blockedSource];
  await page.goto('/admin/live/diagnostics');
  await expect(notAllowed.getByRole('link', { name: 'Diese Ziele freigeben' })).toHaveAttribute(
    'href',
    '/admin/live/sources/5#heimnetz',
  );
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});
