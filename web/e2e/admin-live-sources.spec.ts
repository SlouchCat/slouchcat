import { expect, test } from './fixtures';
import { channel, importItems, imports, sources, stubLive } from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// LA-02, LA-03 and LA-04 (concept 28, 15 sections 3.2 to 3.4; AK-L-202, AK-L-203, AK-L-204): the
// sources with their state, «Testen», «Jetzt aktualisieren» and «Entfernen» with the numbers of
// the question; «Quelle hinzufügen» in steps by keyboard up to the created source; «Quelle
// ändern» with secrets only writable (never a value in the page) and the confirmation with the
// number of viewers; the result of an import by group. Rule 8 on every page. Stubs until P10a.

test.use({ serviceWorkers: 'block' });

/** The answer of a test of a channel list: a preview run (S-3). */
const previewTest = {
  result: 'playlist',
  playlist: { entries: 412, groups: 18, withLogo: 397 },
  previewImportId: 50,
};
const preview = { ...imports[0], id: 50, trigger: 'test', outcome: 'preview' };

test('sources: list, test, refresh and remove with the numbers of the question @keyboard', async ({
  page,
}) => {
  let list = sources;
  const calls = await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/sources') return list;
    if (method === 'GET' && path === '/sources/1/imports') return imports;
    if (method === 'GET' && path === '/sources/2/imports') return [];
    if (method === 'POST' && path === '/source-tests') return previewTest;
    if (method === 'POST' && path === '/sources/1/refresh') return { jobId: 7 };
    if (method === 'DELETE' && path === '/sources/1') {
      list = list.filter((source) => source.id !== 1);
      return 204;
    }
    return undefined;
  });
  await page.goto('/admin/live/sources');
  const heading = page.getByRole('heading', { level: 1, name: 'Quellen' });
  await expect(heading).toBeVisible();
  const table = page.getByRole('table', { name: 'Quellen von Live-TV' });
  await expect(table.getByRole('row')).toHaveCount(3);
  const kabel = table.getByRole('row', { name: /Kabel Beispiel/ });
  await expect(kabel).toContainText('M3U-URL');
  await expect(kabel).toContainText('398 aktiv / 412');
  await expect(kabel).toContainText('in Ordnung');
  await expect(kabel).toContainText('nur von Hand');
  const xtream = table.getByRole('row', { name: /Beispielanbieter Xtream/ });
  await expect(xtream).toContainText('fehlgeschlagen');
  await expect(xtream).toContainText('Ein-Strom-Betrieb');
  // A failed import is said in plain words; the previous list stays (LTV-018).
  await expect(
    page.getByText(
      'Import «Beispielanbieter Xtream» fehlgeschlagen: Server nicht erreichbar (Zeitüberschreitung).',
    ),
  ).toBeVisible();
  // No address but scheme, host and port anywhere; never a path or a secret.
  await expect(page.locator('body')).not.toContainText('/playlist');

  // Keyboard: Tab to the fold-out of «Kabel Beispiel», Enter opens it: site, runs, way to LA-04.
  await resetFocus(page);
  const fold = kabel.getByRole('button', { name: 'Kabel Beispiel', exact: true });
  await tabTo(page, fold, 60);
  await page.keyboard.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText('https · iptv.example.invalid · 443')).toBeVisible();
  await expect(page.getByRole('link', { name: /in Ordnung/ })).toHaveAttribute(
    'href',
    '/admin/live/sources/1/import/9',
  );

  // «Testen»: the result as a notice, nothing changes.
  const test1 = page.getByRole('button', { name: 'Kabel Beispiel testen' });
  await test1.focus();
  await expectFocusOn(page, test1);
  await page.keyboard.press('Enter');
  await expect(page.getByText('Test «Kabel Beispiel»')).toBeVisible();
  await expect(page.getByText('412', { exact: true })).toBeVisible();
  expect(calls.find((call) => call.url === '/source-tests')?.body).toEqual({ sourceId: 1 });

  // «Jetzt aktualisieren» queues the import.
  await page.getByRole('button', { name: 'Kabel Beispiel jetzt aktualisieren' }).press('Enter');
  await expect(page.getByText('«Kabel Beispiel» wird aktualisiert.')).toBeVisible();

  // «Entfernen» from the row's menu: the question names 412 channels and 41 without another
  // source, the choice, and the 3 viewers that end within 5 seconds.
  const menu = page.getByRole('button', { name: 'Weitere Aktionen für Kabel Beispiel' });
  await menu.focus();
  await page.keyboard.press('Enter');
  await page.getByRole('menuitem', { name: 'Entfernen' }).press('Enter');
  const dialog = page.getByRole('alertdialog', { name: 'Quelle «Kabel Beispiel» entfernen?' });
  await expect(dialog).toContainText(
    '412 Sender stammen aus dieser Quelle; 41 davon haben keine andere Quelle.',
  );
  await expect(dialog).toContainText('Gerade laufen 3 Zuschauer über diese Quelle.');
  await dialog.getByText('Löschen', { exact: true }).click();
  await dialog.getByRole('button', { name: 'Entfernen' }).click();
  await expect(page.getByText('«Kabel Beispiel» ist entfernt.')).toBeVisible();
  const removal = calls.find((call) => call.method === 'DELETE');
  expect(removal?.url).toBe('/sources/1?orphans=delete&confirm=3');
  await expect(table.getByRole('row')).toHaveCount(2);
  await expect(heading).toBeFocused();

  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('«Quelle hinzufügen» in six steps by keyboard @keyboard', async ({ page }) => {
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'POST' && path === '/source-tests') return previewTest;
    if (method === 'GET' && path === '/imports/50') return preview;
    if (method === 'GET' && path === '/imports/50/items')
      return {
        items: importItems[url.searchParams.get('kind') ?? 'new'] ?? [],
        total: 3,
        offset: 0,
      };
    if (method === 'POST' && path === '/sources')
      return { ...sources[0], id: 3, name: 'Neue Liste' };
    if (method === 'GET' && path === '/sources')
      return [...sources, { ...sources[0], id: 3, name: 'Neue Liste' }];
    if (method === 'GET' && path.endsWith('/imports')) return [];
    return undefined;
  });
  await page.goto('/admin/live/sources/new');
  const step = (n: number, title: string) =>
    page.getByRole('heading', { level: 2, name: `Schritt ${n} von 6 · ${title}` });
  await expect(step(1, 'Art')).toBeVisible();
  // Step 1: the kinds as a radio group, ↓ moves; the address of a list is the default.
  const kind = page.getByRole('radiogroup', { name: 'Art der Quelle' });
  await expect(kind.getByRole('radio')).toHaveCount(4);
  await kind.getByRole('radio', { name: /Senderliste als Adresse/ }).focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowDown');
  await expect(kind.getByRole('radio', { name: /Senderliste als Datei/ })).toBeChecked();
  await page.keyboard.press('ArrowUp');
  await expect(kind.getByRole('radio', { name: /Senderliste als Adresse/ })).toBeChecked();
  await page.getByRole('button', { name: 'Weiter' }).press('Enter');

  // Step 2: the focus is on its heading; Enter in the last field goes on.
  await expect(step(2, 'Adresse und Zugang')).toBeFocused();
  await page.keyboard.press('Tab');
  await page.keyboard.type('Neue Liste');
  await page
    .getByRole('textbox', { name: 'Adresse' })
    .fill('https://iptv.example.invalid/liste.m3u');
  await page.getByRole('textbox', { name: 'Adresse' }).press('Enter');

  // Step 3: the test runs on its own; the result shows, «Weiter» goes on.
  await expect(step(3, 'Testen')).toBeFocused();
  await expect(page.getByText('Senderliste erkannt')).toBeVisible();
  const tested = calls.find((call) => call.url === '/source-tests');
  expect(tested?.body).toMatchObject({ kind: 'm3u_url', name: 'Neue Liste' });
  await page.getByRole('button', { name: 'Weiter' }).press('Enter');

  // Step 4: the preview with «übernehmen» per new entry; Space leaves one out.
  await expect(step(4, 'Vorschau')).toBeFocused();
  const take = page.getByRole('checkbox', { name: 'Neuer Kanal B übernehmen' });
  await take.focus();
  await page.keyboard.press('Space');
  await expect(take).not.toBeChecked();
  await page.getByRole('button', { name: 'Weiter' }).press('Enter');

  // Step 5: what an import takes over, all on (03 DR-16).
  await expect(step(5, 'Einstellungen')).toBeFocused();
  await expect(page.getByRole('switch', { name: 'Neue Sender sofort anbieten' })).toBeChecked();
  await page.getByRole('button', { name: 'Weiter' }).press('Enter');

  // Step 6: «Zurück» goes back a step, «Weiter» again; then the source is saved.
  await expect(step(6, 'Übernehmen')).toBeFocused();
  await page.getByRole('button', { name: 'Zurück' }).press('Enter');
  await expect(step(5, 'Einstellungen')).toBeFocused();
  await page.getByRole('button', { name: 'Weiter' }).press('Enter');
  await page.getByRole('button', { name: 'Quelle speichern und Sender übernehmen' }).press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/sources\?open=3$/);
  const created = calls.find((call) => call.method === 'POST' && call.url === '/sources');
  expect(created?.body).toMatchObject({
    kind: 'm3u_url',
    name: 'Neue Liste',
    url: 'https://iptv.example.invalid/liste.m3u',
    previewImportId: 50,
    excludeEntries: [2],
    newChannelsEnabled: true,
  });
  // The new source stands open (eben Angelegtes ist offen).
  await expect(page.getByRole('button', { name: 'Neue Liste', exact: true })).toHaveAttribute(
    'aria-expanded',
    'true',
  );
});

test('«Quelle ändern»: secrets only writable, a change of access asks with the viewers @keyboard', async ({
  page,
}) => {
  const xtream = { ...sources[1], headerNames: ['X-Token'], running: { viewers: 2 } };
  const calls = await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/sources/2') return xtream;
    if (method === 'PATCH' && path === '/sources/2') return { ...xtream, name: 'Xtream neu' };
    if (method === 'GET' && path === '/sources') return sources;
    return undefined;
  });
  await page.goto('/admin/live/sources/2');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Beispielanbieter Xtream' }),
  ).toBeVisible();
  // Folded panels with their summary; open them all by keyboard.
  const address = page.getByRole('button', { name: /Adresse und Zugang/ });
  await expect(address).toHaveAttribute('aria-expanded', 'false');
  await expect(
    page.getByText(
      /Xtream · http · xtream\.example\.invalid · 8080 · Benutzer und Passwort gesetzt/,
    ),
  ).toBeVisible();
  await address.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByText('Adresse gespeichert')).toBeVisible();
  await expect(
    page.getByText('http · xtream.example.invalid · 8080', { exact: true }),
  ).toBeVisible();
  const headers = page.getByRole('button', { name: /Kopfzeilen und User-Agent/ });
  await headers.press('Enter');
  await expect(page.getByText('X-Token', { exact: true })).toBeVisible();
  // No field holds a stored secret: every password field is empty, no address is filled in.
  for (const input of await page.locator('input[type=password], input[type=url]').all())
    await expect(input).toHaveValue('');
  await expect(page.locator('body')).not.toContainText('xtream.example.invalid:8080/');

  // A new address: «Neue Adresse eingeben», type, save; 2 viewers run, the question says so.
  await page.getByRole('button', { name: 'Neue Adresse eingeben' }).press('Enter');
  await page.getByRole('textbox', { name: 'Server' }).fill('http://xtream2.example.invalid:8080');
  const save = page.getByRole('button', { name: 'Speichern' });
  await save.focus();
  await page.keyboard.press('Enter');
  const confirm = page.getByRole('alertdialog', { name: 'Empfang dieser Quelle neu aufbauen?' });
  await expect(confirm).toContainText('Über diese Quelle laufen gerade 2 Zuschauer.');
  await expectFocusOn(page, confirm.getByRole('button', { name: 'Ändern' }));
  await page.keyboard.press('Enter');
  await expect(page.getByText('«Xtream neu» ist gespeichert.')).toBeVisible();
  const patch = calls.find((call) => call.method === 'PATCH');
  expect(patch?.url).toBe('/sources/2?confirm=2');
  expect(patch?.body).toEqual({ url: 'http://xtream2.example.invalid:8080' });

  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('import result: groups by keyboard, faulty entries with line and reason @keyboard', async ({
  page,
}) => {
  await stubLive(page, (method, path, url) => {
    if (path === '/sources/1') return sources[0];
    if (path === '/imports/9') return imports[0];
    if (path === '/imports/9/items') {
      const kind = url.searchParams.get('kind') ?? 'new';
      const items = importItems[kind] ?? [];
      return { items, total: items.length, offset: 0 };
    }
    if (path === '/channels/77') return channel(77);
    return undefined;
  });
  await page.goto('/admin/live/sources/1/import/9');
  await expect(
    page.getByRole('heading', { level: 1, name: /Import «Kabel Beispiel»/ }),
  ).toBeVisible();
  const strip = page.getByRole('group', { name: 'Zusammenfassung des Imports' });
  for (const text of ['Neu', 'Geändert', 'Verschwunden', 'Fehlerhafte Einträge', '396'])
    await expect(strip).toContainText(text);
  const toolbar = page.getByRole('toolbar', { name: 'Einträge nach Art' });
  const group = (name: string) => toolbar.getByRole('button', { name: new RegExp(`^${name}`) });
  await resetFocus(page);
  await tabTo(page, group('Neu'), 60);
  // → to «Fehlerhafte Einträge» and Enter: line 1204, «Adresse fehlt.».
  for (let step = 0; step < 4; step += 1) await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, group('Fehlerhafte Einträge'));
  await page.keyboard.press('Enter');
  const table = page.getByRole('table', { name: 'Fehlerhafte Einträge' });
  await expect(table).toContainText(/1.204/);
  await expect(table).toContainText('Adresse fehlt.');
  // «Verschwunden»: the favourites and «Sender löschen …» with a question.
  await group('Verschwunden').click();
  await expect(page.getByRole('table', { name: 'Verschwunden' })).toContainText('Alter Kanal');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('«Quelle hinzufügen»: one save at a time; an expired preview leads back to the test @keyboard', async ({
  page,
}) => {
  // LA-03 step 6: a preview serves one source and lasts an hour. The server refuses an expired or
  // used one and stores nothing (422 `previewImportId: not_found`); the wizard tests again and
  // saves from the new preview. A second submit while the save runs sends nothing.
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  let tests = 0;
  const calls = await stubLive(page, async (method, path, url, route) => {
    if (method === 'POST' && path === '/source-tests') {
      tests += 1;
      return { ...previewTest, previewImportId: 49 + tests };
    }
    if (method === 'GET' && /^\/imports\/5[01]$/.test(path))
      return { ...preview, id: Number(path.slice('/imports/'.length)) };
    if (method === 'GET' && /^\/imports\/5[01]\/items$/.test(path))
      return {
        items: importItems[url.searchParams.get('kind') ?? 'new'] ?? [],
        total: 3,
        offset: 0,
      };
    if (method === 'POST' && path === '/sources') {
      const body = route.request().postDataJSON() as { previewImportId?: number };
      if (body.previewImportId === 50) {
        await held;
        await route.fulfill({
          status: 422,
          contentType: 'application/problem+json',
          json: {
            type: 'about:blank',
            title: 'validation failed',
            status: 422,
            code: 'validation_failed',
            errors: [{ field: 'previewImportId', code: 'not_found' }],
          },
        });
        return 'handled';
      }
      return { ...sources[0], id: 3, name: 'Neue Liste' };
    }
    if (method === 'GET' && path === '/sources')
      return [...sources, { ...sources[0], id: 3, name: 'Neue Liste' }];
    if (method === 'GET' && path.endsWith('/imports')) return [];
    return undefined;
  });
  await page.goto('/admin/live/sources/new');
  const step = (n: number, title: string) =>
    page.getByRole('heading', { level: 2, name: `Schritt ${n} von 6 · ${title}` });
  const next = page.getByRole('button', { name: 'Weiter' });
  await page
    .getByRole('radiogroup', { name: 'Art der Quelle' })
    .getByRole('radio', { name: /Senderliste als Adresse/ })
    .focus();
  await next.press('Enter');
  await expect(step(2, 'Adresse und Zugang')).toBeFocused();
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Neue Liste');
  await page
    .getByRole('textbox', { name: 'Adresse' })
    .fill('https://iptv.example.invalid/liste.m3u');
  await page.getByRole('textbox', { name: 'Adresse' }).press('Enter');
  const toApply = async () => {
    await expect(page.getByText('Senderliste erkannt')).toBeVisible();
    await next.press('Enter');
    await expect(step(4, 'Vorschau')).toBeFocused();
    await next.press('Enter');
    await expect(step(5, 'Einstellungen')).toBeFocused();
    await next.press('Enter');
    await expect(step(6, 'Übernehmen')).toBeFocused();
  };
  await expect(step(3, 'Testen')).toBeFocused();
  await toApply();
  const apply = page.getByRole('button', { name: 'Quelle speichern und Sender übernehmen' });
  await apply.press('Enter');
  const posts = () => calls.filter((call) => call.method === 'POST' && call.url === '/sources');
  await expect.poll(() => posts().length).toBe(1);
  // While the save runs, the form submitted once more sends no second create.
  await page.locator('form').evaluate((form: HTMLFormElement) => form.requestSubmit());
  await page.locator('form').evaluate((form: HTMLFormElement) => form.requestSubmit());
  release();

  // Refused: back in step 3, the note says why, the test runs again on its own.
  await expect(step(3, 'Testen')).toBeVisible();
  const note = page.getByText(
    'Die Vorschau gilt nicht mehr, darum ist die Quelle nicht gespeichert.',
    {
      exact: false,
    },
  );
  await expect(note).toBeVisible();
  await expect.poll(() => tests).toBe(2);
  expect(posts()).toHaveLength(1);
  await expect(step(3, 'Testen')).toBeFocused();
  // The note belongs to that moment: «Zurück» clears it, the new result stays without a new test.
  await page.getByRole('button', { name: 'Zurück' }).press('Enter');
  await expect(step(2, 'Adresse und Zugang')).toBeFocused();
  await next.press('Enter');
  await expect(step(3, 'Testen')).toBeFocused();
  await expect(note).toHaveCount(0);
  expect(tests).toBe(2);
  await toApply();
  // The refused save of before shows no error on the last step.
  await expect(page.getByRole('alert')).toHaveCount(0);
  await apply.press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/sources\?open=3$/);
  expect(posts()).toHaveLength(2);
  expect(posts()[1]?.body).toMatchObject({ previewImportId: 51 });
});
