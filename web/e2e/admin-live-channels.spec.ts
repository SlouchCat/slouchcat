import { expect, test } from './fixtures';
import { channel, channelRow, sources, stubLive } from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// LA-05 and LA-06 (concept 28, 15 sections 3.5 and 3.6; AK-L-052 structure and keyboard,
// AK-L-205, AK-L-206): 10'000 channels in a virtual table (at most 100 rows in the document),
// search and filters in the address, the switch «Aktiv» with the question when something runs,
// and the editor by keyboard: folded panels, the ranking of the sources moved with the keyboard
// and saved. Rule 8. Stubs until P10a; times of the server are not measured here (CT 190).

test.use({ serviceWorkers: 'block' });

const TOTAL = 10_000;

test('10’000 channels: virtual table, search and filter in the address @keyboard', async ({
  page,
}) => {
  await page.route('**/api/v1/live/channels/*/logo/*', (route) =>
    route.fulfill({
      contentType: 'image/svg+xml',
      body: '<svg xmlns="http://www.w3.org/2000/svg"/>',
    }),
  );
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/channels') {
      const q = url.searchParams.get('q');
      const status = url.searchParams.get('status');
      const offset = Number(url.searchParams.get('offset') ?? 0);
      const limit = Number(url.searchParams.get('limit') ?? 100);
      const total = q ? 1 : status === 'disturbed' ? 1 : TOTAL;
      const ids = q ? [42] : status === 'disturbed' ? [15] : [];
      const items = (
        ids.length > 0
          ? ids
          : Array.from(
              { length: Math.max(0, Math.min(limit, total - offset)) },
              (_, i) => offset + i + 1,
            )
      ).map(channelRow);
      return {
        items,
        total,
        offset,
        counts: { active: 9_800, total: TOTAL, byStatus: { disturbed: 13, new: 4, missing: 2 } },
      };
    }
    return undefined;
  });
  await page.goto('/admin/live/channels');
  await expect(page.getByRole('heading', { level: 1, name: 'Sender' })).toBeVisible();
  await expect(page.getByRole('group', { name: 'Sender in Zahlen' })).toContainText(
    /9.800 von 10.000/,
  );
  await expect(page.getByText(/^10.000 Sender$/)).toBeVisible();
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  await expect(table.getByRole('link', { name: 'Testkanal 1', exact: true })).toBeVisible();
  // A virtual list: far fewer rows than channels in the document.
  expect(await table.locator('tbody tr').count()).toBeLessThanOrEqual(100);
  const row15 = table.getByRole('row', { name: /Testkanal 15\b/ });
  await expect(row15).toContainText(/Gestört seit/);

  // Keyboard: Tab to the first channel's name, ↓ goes down the column.
  await resetFocus(page);
  const first = table.getByRole('link', { name: 'Testkanal 1', exact: true });
  await tabTo(page, first, 60);
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, table.getByRole('link', { name: 'Testkanal 2', exact: true }));

  // Search: the address keeps it, the table follows.
  const search = page.getByRole('searchbox', { name: 'Sender suchen' });
  await search.focus();
  await expectVisibleFocus(page);
  await page.keyboard.type('Testkanal 42');
  await expect(page).toHaveURL(/q=Testkanal\+42|q=Testkanal%2042/);
  await expect(page.getByText('1 Sender', { exact: true })).toBeVisible();
  expect(calls.some((call) => call.url.includes('q=Testkanal'))).toBe(true);
  // The filter «Zustand» in the address too; the chip removes it.
  await page.getByRole('button', { name: 'Filter Testkanal 42 entfernen' }).click();
  await page.getByLabel('Zustand').selectOption('disturbed');
  await expect(page).toHaveURL(/status=disturbed/);
  await expect(table.getByRole('rowheader')).toHaveCount(1);
  // Back in the browser returns to the filter before.
  await page.goto('/admin/live/channels?status=disturbed');
  await expect(page.getByRole('button', { name: 'Filter Gestört entfernen' })).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('the switch «Aktiv» asks when something runs; the editor by keyboard @keyboard', async ({
  page,
}) => {
  let order = [101, 102];
  const enabled = true;
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/channels') {
      const offset = Number(url.searchParams.get('offset') ?? 0);
      return {
        items: [1, 2, 3]
          .slice(offset)
          .map((id) => ({ ...channelRow(id), enabled: id !== 1 || enabled })),
        total: 3,
        offset,
        counts: { active: 3, total: 3, byStatus: {} },
      };
    }
    if (path === '/channels/1') {
      const current = { ...channel(1, 2), enabled };
      current.streams = order.map((id, index) => ({
        ...channel(1).streams.find((stream) => stream.id === id)!,
        rank: index + 1,
      }));
      return current;
    }
    if (method === 'PATCH' && path === '/channels/2') return { ...channel(2), enabled: false };
    if (method === 'GET' && path === '/channels/2') return channel(2, 0);
    if (method === 'PUT' && path === '/channels/1/streams') {
      order = [102, 101];
      return {
        ...channel(1, 2),
        streams: channel(1)
          .streams.reverse()
          .map((stream, index) => ({ ...stream, rank: index + 1 })),
      };
    }
    if (method === 'POST' && path === '/streams/102/test')
      return {
        reachable: true,
        responseMs: 120,
        firstFrameMs: 1400,
        params: { bitrateKbps: 5200 },
      };
    return undefined;
  });
  await page.goto('/admin/live/channels');
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  // Switching off a channel without viewers: at once, no question.
  const switch2 = table.getByRole('switch', { name: 'Testkanal 2 aktiv' });
  await switch2.focus();
  await page.keyboard.press('Space');
  await expect(page.getByText('«Testkanal 2» ist für alles Neue ausgeblendet.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ enabled: false });
  // With 2 viewers the question says what goes on (T-29).
  const switch1 = table.getByRole('switch', { name: 'Testkanal 1 aktiv' });
  await switch1.focus();
  await page.keyboard.press('Space');
  const ask = page.getByRole('alertdialog', { name: 'Testkanal 1 ausblenden?' });
  await expect(ask).toContainText('2 Zuschauer laufen weiter, höchstens 12 Stunden.');
  await expect(ask.getByRole('button', { name: 'Ausblenden und sofort beenden' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(ask).toHaveCount(0);

  // The editor: Enter on the name opens it in `?edit=`.
  await table.getByRole('link', { name: 'Testkanal 1', exact: true }).press('Enter');
  await expect(page).toHaveURL(/edit=1/);
  const dialog = page.getByRole('dialog', { name: 'Testkanal 1' });
  await expect(dialog).toBeVisible();
  // The logo shows in the head and in «Logo»; a logo that does not load (the stubs have none)
  // leaves the channel's initials in the head, never the sign of a broken image.
  await expect(dialog.locator('img[src*="/channels/1/logo/"]')).toHaveCount(1);
  await expect(dialog.locator('[data-initials]').first()).toBeVisible();
  const panel = (name: string) => dialog.getByRole('button', { name: new RegExp(`^${name}`) });
  for (const name of [
    'Allgemein',
    'Logo',
    'Gruppen',
    'Quellen',
    'Technik',
    'Verfügbarkeit',
    'Nutzung',
  ])
    await expect(panel(name)).toHaveAttribute('aria-expanded', 'false');
  // «Quellen»: scheme, host and port only; «Nach unten» moves the first source by keyboard.
  await panel('Quellen').focus();
  await page.keyboard.press('Enter');
  await expect(dialog.getByText(/https · iptv\.example\.invalid · 443/)).toBeVisible();
  const down = dialog.getByRole('button', { name: 'Kabel Beispiel nach unten' });
  await down.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(dialog.getByText('1. Beispielanbieter Xtream')).toBeVisible();
  // «Testen» of a stream shows what it found.
  await dialog.getByRole('button', { name: 'Beispielanbieter Xtream testen' }).press('Enter');
  await expect(dialog.getByText(/^1.4 s$/)).toBeVisible();
  // «Technik»: codec, resolution, bit rate.
  await panel('Technik').press('Enter');
  await expect(dialog).toContainText('H.264 · 1920 × 1080 · 25 Bilder/s');
  await dialog.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(page.getByText('«Testkanal 1» ist gespeichert.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({ streamIds: [102, 101] });
  // Escape closes the editor; the address loses `?edit=`.
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(page).not.toHaveURL(/edit=/);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('at 768 px the name of a channel stays out of «Land · Sprache»', async ({ page }) => {
  const rows = [{ ...channelRow(1), name: 'Testkanal Nachrichten HD' }];
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/sources') return sources;
    if (path === '/channels')
      return { items: rows, total: 1, offset: 0, counts: { active: 1, total: 1, byStatus: {} } };
    return undefined;
  });
  await page.setViewportSize({ width: 768, height: 1024 });
  await page.goto('/admin/live/channels');
  const row = page
    .getByRole('table', { name: 'Sender von Live-TV' })
    .getByRole('row', { name: /Testkanal Nachrichten HD/ });
  await expect(row).toContainText('CH · de');
  const gap = await row.evaluate((element) => {
    const name = element.querySelector('th')!;
    const place = document.createRange();
    place.selectNodeContents(name.nextElementSibling!);
    return (
      place.getBoundingClientRect().left - name.querySelector('a')!.getBoundingClientRect().right
    );
  });
  expect(gap).toBeGreaterThan(0);
});

test('«Quelle ausgeschaltet»: its number, the filter in the address and the editor @keyboard', async ({
  page,
}) => {
  // Seventh addendum to question 37, point 7 (contract 1.54.0): every stream of channel 3 belongs
  // to a source that is off.
  const off = { ...channelRow(3), status: 'source_off' as const };
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/channels') {
      const only = url.searchParams.get('status') === 'source_off';
      return {
        items: only ? [off] : [channelRow(1), channelRow(2), off],
        total: only ? 1 : 3,
        offset: 0,
        counts: { active: 3, total: 3, byStatus: { source_off: 1 } },
      };
    }
    if (method === 'GET' && path === '/channels/3') return { ...channel(3), status: 'source_off' };
    return undefined;
  });
  await page.goto('/admin/live/channels');
  await expect(page.getByRole('group', { name: 'Sender in Zahlen' })).toContainText(
    'Quelle ausgeschaltet',
  );
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  await expect(table.getByRole('row', { name: /Testkanal 3\b/ })).toContainText(
    'Quelle ausgeschaltet',
  );
  // The filter «Zustand» by keyboard: the value is in the address and in the request.
  const status = page.getByLabel('Zustand');
  await resetFocus(page);
  await tabTo(page, status, 60);
  await expectVisibleFocus(page);
  await status.selectOption('source_off');
  await expect(page).toHaveURL(/status=source_off/);
  await expect(table.getByRole('rowheader')).toHaveCount(1);
  expect(calls.some((call) => call.url.includes('status=source_off'))).toBe(true);
  await expect(
    page.getByRole('button', { name: 'Filter Quelle ausgeschaltet entfernen' }),
  ).toBeVisible();
  // The editor names the state in its head (LA-06).
  await table.getByRole('link', { name: 'Testkanal 3', exact: true }).press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Testkanal 3' });
  await expect(dialog).toContainText('Quelle ausgeschaltet');
  await dialog.getByRole('button', { name: 'Sender schliessen' }).press('Enter');
  await expect(dialog).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});
