import { expect, test } from './fixtures';
import {
  config,
  heldImport,
  importItems,
  ingests,
  minutesAgo,
  overview,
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

// The refresh on a schedule and the held back list (concept 28, stage 1b; LTV-018.01/.22): LA-02
// «Nächste» and the notice of a held list, LA-03 «Automatisch aktualisieren» in step 5 and as the
// panel «Aktualisierung» of «Quelle ändern», LA-04 «Liste trotzdem so übernehmen» and «So lassen»,
// LA-01 the hint. Rule 8 for the changed pages. Stubs until P6.

test.use({ serviceWorkers: 'block' });

const scheduled = {
  ...sources[0],
  refresh: { everyMinutes: 1440, atMinute: 360, next: minutesAgo(-600) },
};
const held = { ...sources[1], importState: 'held', importError: undefined };

test('sources: the next run, a held list, its import with «trotzdem übernehmen» @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return [scheduled, held];
    if (method === 'GET' && path === '/sources/1/imports') return [];
    if (method === 'GET' && path === '/sources/2/imports') return [heldImport];
    if (method === 'GET' && path === '/sources/2') return held;
    if (method === 'GET' && path === '/imports/12') return heldImport;
    if (method === 'GET' && path === '/imports/12/items') {
      const items = importItems[url.searchParams.get('kind') ?? 'new'] ?? [];
      return { items, total: items.length, offset: 0 };
    }
    if (method === 'POST' && path === '/imports/12/apply') return { jobId: 31 };
    return undefined;
  });
  await page.goto('/admin/live/sources');
  const table = page.getByRole('table', { name: 'Quellen von Live-TV' });
  const kabel = table.getByRole('row', { name: /Kabel Beispiel/ });
  // «Nächste»: the time of the next run and the interval.
  await expect(kabel).toContainText(/alle 24 Stunden um 06:00/);
  const xtream = table.getByRole('row', { name: /Beispielanbieter Xtream/ });
  await expect(xtream).toContainText('zurückgehalten');
  await expect(xtream).toContainText('nur von Hand');
  // The held list is said above the table, with the way to its runs.
  await expect(
    page.getByText('Die neue Liste von «Beispielanbieter Xtream» ist zurückgehalten.'),
  ).toBeVisible();

  // Keyboard: open the source, its last run leads to LA-04.
  await resetFocus(page);
  const fold = xtream.getByRole('button', { name: 'Beispielanbieter Xtream', exact: true });
  await tabTo(page, fold, 60);
  await page.keyboard.press('Enter');
  const run = page.getByRole('link', { name: /zurückgehalten/ });
  await expect(run).toHaveAttribute('href', '/admin/live/sources/2/import/12');
  await run.press('Enter');

  // LA-04: why it is held, «Liste trotzdem so übernehmen» and «So lassen».
  await expect(
    page.getByRole('heading', { level: 1, name: /Import «Beispielanbieter Xtream»/ }),
  ).toBeVisible();
  await expect(
    page.getByText(
      /^Die neue Liste hat 61 % weniger Sender als bisher\. Slouchcat hat sie zurückgehalten und keine Sender ausgeblendet\.$/,
    ),
  ).toBeVisible();
  const keep = page.getByRole('link', { name: 'So lassen' });
  await expect(keep).toHaveAttribute('href', '/admin/live/sources?open=2');
  // New groups beyond 1000 a run wait for the next run.
  await expect(
    page.getByText(/^3 neue Gruppen nicht angelegt \(höchstens 1.000 je Lauf\)/),
  ).toBeVisible();
  // The tile says what would happen, not what happened.
  await expect(page.getByRole('group', { name: 'Zusammenfassung des Imports' })).toContainText(
    'Würden verschwinden',
  );
  // Taking it over names the 251 channels on its button and asks first.
  const apply = page.getByRole('button', {
    name: 'Trotzdem übernehmen und 251 Sender ausblenden …',
  });
  await resetFocus(page);
  await tabTo(page, apply, 40);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const ask = page.getByRole('alertdialog', {
    name: 'Liste von «Beispielanbieter Xtream» trotzdem so übernehmen?',
  });
  await expect(ask).toContainText('251 Sender fehlen in der neuen Liste');
  await ask.getByRole('button', { name: 'Übernehmen' }).press('Enter');
  await expect(
    page.getByText('Die Liste von «Beispielanbieter Xtream» wird übernommen.'),
  ).toBeVisible();
  expect(calls.find((call) => call.method === 'POST')?.url).toBe('/imports/12/apply');
  // The focus follows to «Zur Quelle», which takes the place of the button.
  await expectFocusOn(page, page.getByRole('link', { name: 'Zur Quelle', exact: true }));
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('«Automatisch aktualisieren»: the panel of a stored source @keyboard', async ({ page }) => {
  const calls = await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/sources/1') return scheduled;
    if (method === 'PATCH' && path === '/sources/1')
      return { ...scheduled, refresh: { everyMinutes: 360, next: minutesAgo(-360) } };
    if (method === 'GET' && path === '/sources') return [scheduled];
    return undefined;
  });
  await page.goto('/admin/live/sources/1');
  // The folded panel says the schedule in its band.
  const panel = page.getByRole('button', { name: /^Aktualisierung/ });
  await expect(panel).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByText('alle 24 Stunden um 06:00', { exact: true })).toBeVisible();
  await panel.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const every = page.getByRole('combobox', { name: 'Automatisch aktualisieren' });
  await expect(every).toHaveValue('1440');
  await every.selectOption({ label: 'alle 6 Stunden' });
  const at = page.getByLabel('Uhrzeit');
  await expect(at).toHaveValue('06:00');
  await at.fill('');
  // The schedule needs no confirmation, even with viewers running.
  await page.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(page.getByText('«Kabel Beispiel» ist gespeichert.')).toBeVisible();
  const patch = calls.find((call) => call.method === 'PATCH');
  expect(patch?.url).toBe('/sources/1');
  expect(patch?.body).toEqual({ refreshEveryMinutes: 360, refreshAtMinute: -1 });

  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('step 5 of a new list suggests 24 hours; «wöchentlich» goes with the source @keyboard', async ({
  page,
}) => {
  const preview = { ...heldImport, id: 50, trigger: 'test', outcome: 'preview' };
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'POST' && path === '/source-tests')
      return {
        result: 'playlist',
        playlist: { entries: 412, groups: 18, withLogo: 397 },
        previewImportId: 50,
      };
    if (method === 'GET' && path === '/imports/50') return preview;
    if (method === 'GET' && path === '/imports/50/items') {
      const items = importItems[url.searchParams.get('kind') ?? 'new'] ?? [];
      return { items, total: items.length, offset: 0 };
    }
    if (method === 'POST' && path === '/sources') return { ...sources[0], id: 3, name: 'Liste' };
    if (method === 'GET' && path === '/sources') return [{ ...sources[0], id: 3, name: 'Liste' }];
    if (method === 'GET' && path.endsWith('/imports')) return [];
    return undefined;
  });
  await page.goto('/admin/live/sources/new');
  const next = page.getByRole('button', { name: 'Weiter' });
  await next.press('Enter');
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Liste');
  await page.getByRole('textbox', { name: 'Adresse' }).fill('https://iptv.example.invalid/l.m3u');
  await page.getByRole('textbox', { name: 'Adresse' }).press('Enter');
  await expect(page.getByText('Senderliste erkannt')).toBeVisible();
  await next.press('Enter');
  await next.press('Enter');
  const step5 = page.getByRole('heading', { level: 2, name: /Schritt 5 von 6/ });
  await expect(step5).toBeFocused();
  const every = page.getByRole('combobox', { name: 'Automatisch aktualisieren' });
  await expect(every).toHaveValue('1440');
  await expect(
    page.getByText('Vorschlag: alle 24 Stunden, bei Xtream alle 12 Stunden.'),
  ).toBeVisible();
  await expect(page.getByText(/Schutz vor unvollständigen Listen ist immer an/)).toBeVisible();
  // Tab from the heading reaches the select; ↓ on a closed select picks the next interval.
  await page.keyboard.press('Tab');
  await expectFocusOn(page, every);
  await every.selectOption({ label: 'wöchentlich' });
  await page.getByLabel('Uhrzeit').fill('05:30');
  await next.press('Enter');
  await page.getByRole('button', { name: 'Quelle speichern und Sender übernehmen' }).press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/sources\?open=3$/);
  const created = calls.find((call) => call.method === 'POST' && call.url === '/sources');
  expect(created?.body).toMatchObject({ refreshEveryMinutes: 10080, refreshAtMinute: 330 });
});

test('overview: a held list is a hint with the way to the source @keyboard', async ({ page }) => {
  const base = overview();
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/overview')
      return {
        ...base,
        attention: [
          {
            kind: 'source_held',
            sourceId: 2,
            sourceName: 'Beispielanbieter Xtream',
            since: minutesAgo(20),
          },
        ],
      };
    if (path === '/ingests') return ingests;
    if (path === '/config') return config;
    return undefined;
  });
  await page.goto('/admin/live');
  const attention = page.getByRole('list', { name: 'Braucht Aufmerksamkeit' });
  await expect(attention).toContainText(
    'Die neue Liste von «Beispielanbieter Xtream» ist zurückgehalten: Zu viel hat sich auf einmal geändert.',
  );
  const link = attention.getByRole('link', { name: 'Quelle ansehen' });
  await expect(link).toHaveAttribute('href', '/admin/live/sources?open=2');
  await resetFocus(page);
  await tabTo(page, link, 60);
  await expectVisibleFocus(page);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});
