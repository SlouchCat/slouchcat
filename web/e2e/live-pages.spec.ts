import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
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
  stubViewer,
  type StubChannel,
} from './live-stubs';

// Live TV for viewers (concept 28, 14 sections 1.1, 3.1 to 3.3; stage 1a): the entries in the
// navigation only with the effective right (LS-20, AK-L-217, AK-L-369), the start (LS-01), the
// channel list with filters in the address and 10'000 channels (LS-02, AK-L-187) and «Meine
// Sender» ordered by keyboard (LS-03, AK-L-188). Rule 8: Tab, arrows, Enter, Back, visible focus,
// no focus trap. Routes stub the viewer API until the services are wired (P10a); the right comes
// from the real session, patched per test.

test.use({ serviceWorkers: 'block' });

const TOTAL = 10_000;

/** The navigation entries «Live-TV»: the band «Meine Medien» and the top group. */
const navEntries = (page: Page) =>
  page.getByRole('navigation', { name: 'Hauptnavigation' }).getByRole('link', { name: /^Live-TV/ });

test('Live-TV in the navigation only with the right, both entries open the area @keyboard', async ({
  page,
}) => {
  await liveRight(page, true);
  await stubViewer(page, (method, path, url) => {
    if (method === 'GET' && path === '/home') return { recent: [], favorites: [] };
    if (method === 'GET' && path === '/channels') {
      return channelPage(
        Array.from({ length: 16 }, (_, i) => channel(i + 1)),
        url,
      );
    }
    return undefined;
  });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/');
  // Two entries: the top group beside start and search, and the band «Meine Medien».
  await expect(navEntries(page)).toHaveCount(2);
  const top = navEntries(page).first();
  const band = page.getByRole('link', { name: 'Live-TV, 16 Sender' });
  await expect(band).toBeVisible();
  // Keyboard: Tab reaches both, Enter opens the area.
  await resetFocus(page);
  await tabTo(page, top, 30);
  await tabTo(page, band, 30);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live$/);
  await expect(page.getByRole('heading', { level: 1, name: 'Live-TV' })).toBeVisible();
  await expect(navEntries(page).first()).toHaveAttribute('aria-current', 'page');
  await page.goto('/');
  await top.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live$/);

  // Phone width: both entries in the menu drawer, no overflow of the navigation.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  await page.getByRole('button', { name: 'Menü', exact: true }).click();
  const drawer = page.getByRole('dialog', { name: 'Menü' });
  await expect(drawer.getByRole('link', { name: /^Live-TV/ })).toHaveCount(2);
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth > document.documentElement.clientWidth,
  );
  expect(overflow).toBe(false);
});

test('without the right no entry and the address is «Nicht gefunden»', async ({ page }) => {
  await liveRight(page, false);
  // Without the right the server answers 404 for every live call.
  await stubViewer(page, () => undefined);
  for (const width of [390, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/');
    await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
    await expect(page.getByRole('link', { name: /^Live-TV/ })).toHaveCount(0);
  }
  await page.goto('/live');
  await expect(page.getByText('Nicht gefunden', { exact: true })).toBeVisible();
  await expect(page.getByText('Live-TV')).toHaveCount(0);
  await page.goto('/live/channels?country=CH');
  await expect(page.getByText('Nicht gefunden', { exact: true })).toBeVisible();
});

test('LS-01: rows of recent channels and favourites, keyboard and «Liste leeren» @keyboard', async ({
  page,
}) => {
  await liveRight(page, true);
  const recent = [channel(2), channel(3, { state: 'disturbed' }), channel(11)];
  let cleared = false;
  const calls = await stubViewer(page, (method, path, url) => {
    if (method === 'GET' && path === '/home') {
      return { recent: cleared ? [] : recent, favorites: [channel(1, { favorite: true })] };
    }
    if (method === 'GET' && path === '/channels') {
      return channelPage(
        Array.from({ length: 16 }, (_, i) => channel(i + 1)),
        url,
      );
    }
    if (method === 'DELETE' && path === '/recent') {
      cleared = true;
      return 204;
    }
    return undefined;
  });
  await page.goto('/live');
  await expect(page.getByRole('heading', { level: 1, name: 'Live-TV' })).toBeVisible();
  await expect(page.getByRole('main').getByText('16 Sender', { exact: true })).toBeVisible();
  const recentRow = page.getByRole('region', { name: 'Zuletzt gesehen' });
  await expect(recentRow.getByText('Gerade nicht erreichbar')).toBeVisible();

  // Tab into the row, → to the next channel, Enter tunes it through all channels.
  await resetFocus(page);
  const first = page.getByRole('link', { name: '2 Testkanal 2 einschalten' });
  await tabTo(page, first, 40);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, page.getByRole('link', { name: '3 Testkanal 3 einschalten' }));
  await expect(page.getByRole('link', { name: '3 Testkanal 3 einschalten' })).toHaveAttribute(
    'href',
    '/live/watch/3?list=all',
  );
  await expect(page.getByRole('link', { name: '1 Testkanal 1 einschalten' })).toHaveAttribute(
    'href',
    '/live/watch/1?list=fav',
  );
  await page.getByRole('button', { name: 'Liste leeren' }).click();
  await expect(
    page.getByText('Hier erscheinen die Sender, die du zuletzt geschaut hast.'),
  ).toBeVisible();
  expect(calls.some((call) => call.method === 'DELETE' && call.url === '/recent')).toBe(true);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-01: an empty offer says so', async ({ page }) => {
  await liveRight(page, true, 0);
  await stubViewer(page, (method, path) => {
    if (method === 'GET' && path === '/home') return { recent: [], favorites: [] };
    if (method === 'GET' && path === '/channels') return { items: [], total: 0, offset: 0 };
    return undefined;
  });
  await page.goto('/live');
  await expect(page.getByText('Noch keine Sender')).toBeVisible();
  await expect(
    page.getByText('Sobald der Server-Admin Sender einrichtet, erscheinen sie hier.'),
  ).toBeVisible();
});

test('LS-02: 10’000 channels, search and filters in the address, Back restores @keyboard', async ({
  page,
}) => {
  await liveRight(page, true, TOTAL);
  const all: StubChannel[] = Array.from({ length: TOTAL }, (_, i) =>
    channel(i + 1, i === 14 ? { state: 'disturbed' } : {}),
  );
  const calls = await stubViewer(page, (method, path, url) => {
    if (method === 'GET' && path === '/channels') return channelPage(all, url);
    if (method === 'GET' && path === '/channels/facets') return facets(all.slice(0, 20));
    const fav = /^\/favorites\/(\d+)$/.exec(path);
    if (fav && (method === 'PUT' || method === 'DELETE')) {
      const entry = all[Number(fav[1]) - 1];
      entry.favorite = method === 'PUT';
      return 204;
    }
    return undefined;
  });
  await page.goto('/live/channels');
  await expect(page.getByRole('heading', { level: 1, name: 'Sender' })).toBeVisible();
  await expect(page.getByTestId('live-count')).toHaveText(/^10.000 Sender$/);
  const list = page.getByRole('list', { name: 'Sender von Live-TV' });
  await expect(list.getByRole('link', { name: '1 Testkanal 1 einschalten' })).toBeVisible();
  // Virtual: far fewer rows than channels in the document.
  expect(await list.locator('li').count()).toBeLessThanOrEqual(120);
  await expect(list.getByText('Gerade nicht erreichbar')).toBeVisible();

  // Keyboard: the search first, then down into the list, ↓ moves, → reaches the heart.
  await resetFocus(page);
  const search = page.getByRole('searchbox', { name: 'Sender suchen' });
  await tabTo(page, search, 30);
  const first = list.getByRole('link', { name: '1 Testkanal 1 einschalten' });
  await tabTo(page, first, 30);
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, list.getByRole('link', { name: '2 Testkanal 2 einschalten' }));
  await page.keyboard.press('ArrowRight');
  const heart = list.getByRole('button', { name: 'Testkanal 2 zu Meine Sender' });
  await expectFocusOn(page, heart);
  await page.keyboard.press('Enter');
  await expect(page.getByText('Testkanal 2 ist jetzt in Meine Sender.')).toBeVisible();
  expect(calls.some((call) => call.method === 'PUT' && call.url === '/favorites/2')).toBe(true);
  await page.getByRole('button', { name: 'Rückgängig' }).click();
  await expect
    .poll(() => calls.some((c) => c.method === 'DELETE' && c.url === '/favorites/2'))
    .toBe(true);

  // The search lives in the address; Back restores the list before it.
  await search.fill('Testkanal 42');
  await expect(page).toHaveURL(/q=Testkanal(\+|%20)42/);
  await expect(page.getByTestId('live-count')).toHaveText(/von 10.000 Sendern/);
  await page.getByRole('button', { name: 'Filter Suche: Testkanal 42 entfernen' }).click();
  await expect(page).not.toHaveURL(/q=/);
  await page.getByRole('combobox', { name: 'Gruppe' }).selectOption('fav');
  await expect(page).toHaveURL(/fav=/);
  await page.goBack();
  await expect(page).not.toHaveURL(/fav=/);

  // Enter on a row tunes the channel in the player, with the filter as the zapping list.
  await page.goto('/live/channels?q=Testkanal%207');
  const seven = page.getByRole('link', { name: '7 Testkanal 7 einschalten' });
  await expect(seven).toHaveAttribute('href', /\/live\/watch\/7\?list=q%3DTestkanal/);

  // No match: the state and its way out.
  await page.goto('/live/channels?q=gibtesnicht');
  await expect(page.getByText('Kein Sender passt zu den Filtern')).toBeVisible();
  await page.getByRole('button', { name: 'Filter entfernen', exact: true }).click();
  await expect(page.getByTestId('live-count')).toHaveText(/^10.000 Sender$/);

  // Tiles: the same channels as cards.
  await page.goto('/live/channels?view=tiles');
  await expect(page.getByRole('button', { name: 'Kacheln' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await expect(
    page.getByRole('list', { name: 'Sender von Live-TV' }).getByRole('link', {
      name: '1 Testkanal 1 einschalten',
    }),
  ).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('LS-03: favourites ordered with the keyboard and stored at once @keyboard', async ({
  page,
}) => {
  await liveRight(page, true);
  let favorites = [channel(1), channel(2), channel(10)].map((entry) => ({
    ...entry,
    favorite: true,
  }));
  const calls = await stubViewer(page, (method, path, _url, body) => {
    if (method === 'GET' && path === '/favorites') return favorites;
    if (method === 'PUT' && path === '/favorites') {
      const ids = (body as { channelIds: number[] }).channelIds;
      favorites = ids.map((id) => favorites.find((entry) => entry.id === id)!);
      return 204;
    }
    return undefined;
  });
  await page.goto('/live/channels/favorites');
  await expect(page.getByRole('heading', { level: 1, name: 'Meine Sender' })).toBeVisible();
  await expect(page.getByRole('link', { name: '1 Testkanal 1 einschalten' })).toHaveAttribute(
    'href',
    '/live/watch/1?list=fav',
  );
  await resetFocus(page);
  const order = page.getByRole('button', { name: 'Ordnen' });
  await tabTo(page, order, 30);
  await page.keyboard.press('Enter');
  const list = page.getByRole('list', { name: 'Reihenfolge von Meine Sender' });
  await expect(list).toBeVisible();
  // Alt+↓ moves the row of the focused button; the focus stays on the row.
  const down = list.getByRole('button', { name: 'Testkanal 1 nach unten' });
  await tabTo(page, down, 10);
  await page.keyboard.press('Alt+ArrowDown');
  await expect(page.getByRole('status').filter({ hasText: 'Platz 2 von 3' })).toBeVisible();
  await expectFocusOn(page, down);
  await page.keyboard.press('Alt+ArrowDown');
  await expect(page.getByRole('status').filter({ hasText: 'Platz 3 von 3' })).toBeVisible();
  await expect
    .poll(() =>
      calls
        .filter((call) => call.method === 'PUT' && call.url === '/favorites')
        .map((call) => (call.body as { channelIds: number[] }).channelIds.join(',')),
    )
    .toEqual(['2,1,10', '2,10,1']);
  await expect(list.getByRole('listitem').last()).toContainText('Testkanal 1');
  await expectVisibleFocus(page);
  // The button «Nach oben» moves it back by one.
  await list.getByRole('button', { name: 'Testkanal 1 nach oben' }).press('Enter');
  await expect(list.getByRole('listitem').nth(1)).toContainText('Testkanal 1');
  await page.getByRole('button', { name: 'Fertig' }).click();
  await expect(list).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-03: without favourites the way to the channels', async ({ page }) => {
  await liveRight(page, true);
  await stubViewer(page, (method, path, url) => {
    if (method === 'GET' && path === '/favorites') return [];
    if (method === 'GET' && path === '/channels') return channelPage([channel(1)], url);
    if (method === 'GET' && path === '/channels/facets') return facets([channel(1)]);
    return undefined;
  });
  await page.goto('/live/channels/favorites');
  await expect(page.getByText('Noch keine Lieblingssender')).toBeVisible();
  const go = page.getByRole('link', { name: 'Zu den Sendern' });
  await go.focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/channels$/);
});
