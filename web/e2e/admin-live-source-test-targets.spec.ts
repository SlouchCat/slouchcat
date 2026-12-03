import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  homeSource,
  imports,
  network,
  overview,
  proposalOf,
  resolution,
  sources,
  stubLive,
} from './admin-live-stubs';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';

// «Testen» of an existing source (15 3.4, contract 1.50.0): the test of a list names its entries
// outside the fixed targets per network and port (`localNotAllowed`), as the preview of a new
// source does, with «Diese Ziele freigeben» (the proposal of the server, ninth addendum to question
// 37) and its way to «Ziele im Heimnetz». Never an address. On LA-02 and in «Quelle ändern». Rule 8: Tab, Enter, visible focus, no focus trap. Invented groups of MCAST-TEST-NET
// only, against typed stubs.

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

/** The rows of the test differ from the stored ones of the source: the page shows the test's. */
const rows = [
  { network: '233.252.0.16/28', port: 5510, scheme: 'udp', entries: 16 },
  { network: '233.252.1.0/28', port: 5512, scheme: 'udp', entries: 8 },
] satisfies Schemas['LiveLocalNotAllowed'][];

const tested = {
  result: 'playlist',
  playlist: { entries: 316, groups: 3, withLogo: 0 },
  previewImportId: 60,
  localNotAllowed: rows,
} satisfies Schemas['LiveSourceTest'];

const NOTICE = /^24 Sender zeigen auf Ziele im Heimnetz ausserhalb der Freigabe\./;
const ENTRIES = 'Diese Sender lassen sich erst nach der Freigabe schauen.';

/** The networks and ports of the test, in its order, never a single address. */
async function expectTestRows(page: Page) {
  await expect(page.getByText(NOTICE)).toBeVisible();
  await expect(page.getByText(ENTRIES)).toBeVisible();
  const outside = page
    .getByRole('list', { name: 'Netze und Ports ausserhalb der Freigabe' })
    .filter({ hasText: '233.252.0.16/28' });
  await expect(outside.getByRole('listitem')).toHaveText([
    /^UDP\/RTP · 233\.252\.0\.16\/28 · Port 5510/,
    /^UDP\/RTP · 233\.252\.1\.0\/28 · Port 5512/,
  ]);
  await expect(page.getByText(/siehst du nach dem Speichern/)).toHaveCount(0);
}

test('LA-02: «Testen» names the networks and ports outside the targets @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path) => {
    if (method === 'POST' && path === '/source-tests') return tested;
    if (method !== 'GET') return undefined;
    if (path === '/sources') return [sources[0], homeSource];
    if (path === '/sources/4') return homeSource;
    if (path.endsWith('/imports')) return imports;
    if (path === '/overview') return overview({ network: network() });
    if (path === '/sources/4/net-target-proposal') return proposalOf(homeSource);
    return undefined;
  });
  await page.goto('/admin/live/sources');
  await expect(page.getByRole('heading', { level: 1, name: 'Quellen' })).toBeVisible();
  await expect(page.getByText(NOTICE)).toHaveCount(0);

  const testIt = page.getByRole('button', { name: 'Heimnetz Beispiel testen' });
  await resetFocus(page);
  await tabTo(page, testIt, 60);
  await page.keyboard.press('Enter');
  await expect(page.getByText('Test «Heimnetz Beispiel»')).toBeVisible();
  await expectTestRows(page);
  expect(calls.find((call) => call.url === '/source-tests')?.body).toEqual({ sourceId: 4 });

  // The way on: «Diese Ziele freigeben» opens the proposal; by hand into «Ziele im Heimnetz».
  const free = page.getByRole('button', { name: 'Diese Ziele freigeben' });
  await expect(free).toHaveCount(1);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
  await resetFocus(page);
  await tabTo(page, free, 80);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', {
    name: 'Feste Ziele für «Heimnetz Beispiel» freigeben',
  });
  await dialog.getByRole('link', { name: 'Ziele von Hand eintragen' }).press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/sources\/4#heimnetz$/);
  const fold = page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true });
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expectFocusOn(page, fold);
});

test('«Quelle ändern»: «Testen» names the networks and ports and leads into the section @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'POST' && path === '/source-tests') return tested;
    if (method === 'POST' && path === '/net-targets/resolve') {
      const body = route.request().postDataJSON() as Schemas['LiveNetTargetResolveRequest'];
      return resolution(body.host, {
        ...body,
        hostname: body.host === 'nas.example.invalid',
        addresses: body.host === 'nas.example.invalid' ? ['192.168.1.20'] : [body.host],
      });
    }
    if (method !== 'GET') return undefined;
    if (path === '/sources') return [homeSource];
    if (path === '/sources/4') return homeSource;
    if (path.endsWith('/imports')) return imports;
    if (path === '/overview') return overview({ network: network() });
    if (path === '/sources/4/net-target-proposal') return proposalOf(homeSource);
    return undefined;
  });
  await page.goto('/admin/live/sources/4');
  await expect(page.getByRole('heading', { level: 1, name: 'Heimnetz Beispiel' })).toBeVisible();
  const fold = page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true });
  // Close the section, so the way back into it shows.
  await resetFocus(page);
  await tabTo(page, fold, 40);
  await page.keyboard.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'false');

  const testIt = page.getByRole('button', { name: 'Testen', exact: true });
  await resetFocus(page);
  await tabTo(page, testIt, 40);
  await page.keyboard.press('Enter');
  await expectTestRows(page);
  expect(calls.find((call) => call.url === '/source-tests')?.body).toMatchObject({ sourceId: 4 });

  const free = page.getByRole('button', { name: 'Diese Ziele freigeben' });
  await resetFocus(page);
  await tabTo(page, free, 60);
  await page.keyboard.press('Enter');
  // On «Quelle ändern» the way by hand closes the dialog and opens the section.
  const dialog = page.getByRole('dialog', {
    name: 'Feste Ziele für «Heimnetz Beispiel» freigeben',
  });
  await dialog.getByRole('button', { name: 'Ziele von Hand eintragen' }).press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expectFocusOn(page, fold);
  await resetFocus(page);
  await expectNoFocusTrap(page, 160);
});
