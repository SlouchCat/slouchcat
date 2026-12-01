import type { Route } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import { adminEntry, areaTab } from './admin';
import {
  ingests,
  storage,
  storageCandidates,
  storageLocation,
  storageOverview,
  storageValidation,
  stubLive,
  timeshiftConfig,
  type Call,
} from './admin-live-stubs';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';

// «Aufnahmen und Speicher», stage 4 parts (concept 28, 15 sections 3.15 and 3.16, stage 4; AK-L-215, AK-L-216,
// the storage parts of AK-L-201 and AK-L-224; rule 8): LA-15 with the longest time shift and the
// cap in one form with the save bar, LA-16 with the location, its health, «Prüfen», «Ort ändern …»
// in four steps and «Aufräumen», and LA-01 and LA-12 with what stage 4 adds. Sums only: no page
// names the buffer of a profile or a channel. Stubs typed against the contract (`satisfies`).

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

const patched = (calls: readonly Call[]) =>
  calls.filter((call) => call.method === 'PATCH' && call.url === '/config');
const reserveSaved = (calls: readonly Call[]) =>
  calls.filter((call) => call.method === 'PATCH' && call.url === '/storage/timeshift');

/** A server of stage 4 that keeps what is saved; `changes` start the location in another state. */
function storageStubs(
  page: Parameters<typeof stubLive>[0],
  changes: Partial<Schemas['LiveStorageLocation']> = {},
  answer?: Parameters<typeof stubLive>[1],
) {
  let config: Schemas['LiveConfig'] = structuredClone(timeshiftConfig);
  let location: Schemas['LiveStorageLocation'] = storageLocation(changes);
  let orphans = true;
  return stubLive(page, async (method, path, url, route) => {
    const own = await answer?.(method, path, url, route);
    if (own !== undefined) return own;
    const body = () => route.request().postDataJSON() as Record<string, unknown>;
    if (method === 'GET' && path === '/config') return config;
    if (method === 'PATCH' && path === '/config') {
      const next = (body() as Schemas['LiveConfigUpdate']).timeshift ?? {};
      const capBytes = next.capBytes ?? config.timeshift?.capBytes ?? 0;
      config = {
        ...config,
        timeshift: {
          maxMinutes: next.maxMinutes ?? config.timeshift?.maxMinutes ?? 60,
          capBytes,
          effectiveCapBytes: capBytes || 50_000_000_000,
        },
      };
      location = { ...location, capBytes: capBytes || 50_000_000_000 };
      return config;
    }
    if (method === 'GET' && path === '/overview') return storageOverview(location.health);
    if (method === 'GET' && path === '/storage')
      return storage(location, orphans ? {} : { timeshiftBytes: 0, timeshiftBuffers: 0 });
    if (method === 'GET' && path === '/storage/candidates') return storageCandidates;
    if (method === 'POST' && path === '/storage/timeshift/validate')
      return storageValidation(String(body().path));
    if (method === 'PUT' && path === '/storage/timeshift') {
      location = {
        ...location,
        path: String(body().path),
        health: 'ready',
        freeBytes: 1_600_000_000_000,
        totalBytes: 1_800_000_000_000,
      };
      return location;
    }
    if (method === 'PATCH' && path === '/storage/timeshift') {
      const sent = (body() as Schemas['LiveStorageLocationUpdate']).reserve ?? {};
      const reserve = {
        bytes: sent.bytes ?? location.reserve?.bytes ?? 0,
        pct: sent.pct ?? location.reserve?.pct ?? 0,
      };
      const total = location.totalBytes ?? 0;
      location = {
        ...location,
        reserve,
        reserveBytes: Math.max(reserve.bytes, Math.floor(total / 100) * reserve.pct),
      };
      return location;
    }
    if (method === 'POST' && path === '/storage/timeshift/check') {
      location = { ...location, health: 'ready' };
      return location;
    }
    if (method === 'POST' && path === '/storage/cleanup') {
      orphans = false;
      return {
        buffers: 2,
        bytes: 1_200_000_000,
        at: Date.now(),
      } satisfies Schemas['LiveStorageCleanup'];
    }
    return undefined;
  });
}

test('LA-15: the longest time shift and the cap in one form @keyboard', async ({ page }) => {
  const calls = await storageStubs(page);
  await page.goto('/admin/live/storage');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Aufnahmen und Speicher' }),
  ).toBeVisible();
  // The page stands in the sidebar and in the tabs of its area (LA-25).
  await expect(adminEntry(page, 'Aufnahmen und Speicher')).toBeVisible();
  await expect(areaTab(page, 'Aufnahmen und Speicher')).toHaveAttribute('aria-current', 'page');
  // The long introduction is folded with its summary (review 22).
  const principle = page.getByRole('button', { name: 'Jeder Zuschauer hat seinen eigenen Puffer' });
  await expect(principle).toHaveAttribute('aria-expanded', 'false');
  await expect(principle).toHaveAccessibleDescription('ein Puffer je Zuschauer, kein Archiv');

  // The calculation of 04 15.1: 60 minutes at 8 Mbit/s are 3,6 GB, 13 of them fit in 50 GB.
  const strip = page.getByRole('group', { name: 'Timeshift in Zahlen' });
  await expect(strip).toContainText(/etwa 3[.,]6\sGB/);
  await expect(strip).toContainText('13 volle Puffer');
  // How many fit in total, the running ones included: no free space (review N3).
  await expect(strip).toContainText('Fasst insgesamt');
  await expect(strip).toContainText('laufende Puffer mitgezählt');
  await expect(strip).not.toContainText('Platz für');
  await expect(strip).toContainText(/18[.,]4\sGB/);

  // Keyboard: the tabs with →/←, then the form in its order.
  await resetFocus(page);
  await tabTo(page, page.getByRole('tab', { name: 'Timeshift' }), 60);
  await page.keyboard.press('ArrowRight');
  await expect(page).toHaveURL(/tab=storage/);
  await page.keyboard.press('ArrowLeft');
  await expect(page).not.toHaveURL(/tab=/);
  const minutes = page.getByRole('combobox', { name: 'Höchstdauer je Zuschauer' });
  await expect(minutes).toHaveValue('60');
  // Exactly the values of 04 14.6, the factory value marked (AK-L-215).
  await expect(minutes.getByRole('option')).toHaveText([
    '15 Minuten',
    '30 Minuten',
    '1 Stunde (ab Werk)',
    '2 Stunden',
    '4 Stunden',
  ]);
  await tabTo(page, minutes, 10);
  await minutes.selectOption('120');
  await expect(strip).toContainText(/etwa 7[.,]2\sGB/);
  await expect(strip).toContainText('6 volle Puffer');

  // The cap: the factory value, then an own one; a number that is none blocks the save.
  const cap = page.getByRole('combobox', { name: 'Deckel über alle Puffer' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, cap);
  await expect(cap.getByRole('option', { name: /Ab Werk \(50\sGB\)/ })).toBeAttached();
  await cap.selectOption('own');
  const own = page.getByRole('textbox', { name: 'Eigener Deckel in GB' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, own);
  await expect(own).toHaveValue('50');
  await own.fill('0');
  const bar = page.getByRole('region', { name: 'Speichern' });
  await bar.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(
    page.getByRole('alert').filter({ hasText: /Gib den Deckel in GB ein, mindestens 0[.,]1\./ }),
  ).toBeVisible();
  expect(patched(calls)).toHaveLength(0);

  // Above the room of the volume: a warning, and it still saves (contract 1.51.0).
  await own.fill('400');
  await expect(page.getByText('Der Deckel ist grösser als der Platz')).toBeVisible();
  await own.fill('20');
  await expect(page.getByText('Der Deckel ist grösser als der Platz')).toHaveCount(0);
  await expect(strip).toContainText('2 volle Puffer');

  // A look at the other tab keeps what was typed.
  await page.getByRole('tab', { name: 'Speicher' }).click();
  await page.getByRole('tab', { name: 'Timeshift' }).click();
  await expect(own).toHaveValue('20');
  await expect(bar).toContainText('Ungespeicherte Änderungen');
  await bar.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(page.getByText('Timeshift gespeichert.')).toBeVisible();
  expect(patched(calls).map((call) => call.body)).toEqual([
    { timeshift: { maxMinutes: 120, capBytes: 20_000_000_000 } },
  ]);
  await expect(strip).toContainText(/von höchstens 20\sGB/);

  // Back to the factory cap: 0; «Verwerfen» takes a change away, the focus is not lost.
  await cap.selectOption('factory');
  await bar.getByRole('button', { name: 'Verwerfen' }).press('Enter');
  await expect(cap).toHaveValue('own');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Aufnahmen und Speicher' }),
  ).toBeFocused();

  // What happens at the cap is folded with its summary.
  const fold = page.getByRole('button', { name: 'Wenn der Deckel erreicht ist' });
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await resetFocus(page);
  await tabTo(page, fold, 80);
  await page.keyboard.press('Enter');
  await expect(page.getByText(/nie unter 5 Minuten\./)).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-15: a save that takes from running buffers says so; a pressing cap opens its fold', async ({
  page,
}) => {
  // The server says the cap pressed in the last two minutes: `usedBytes` alone cannot show it.
  await storageStubs(page, { capReached: true });
  await page.goto('/admin/live/storage');
  const fold = page.getByRole('button', { name: 'Wenn der Deckel erreicht ist' });
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  // As the server acts now (review 18): never below 5 minutes, then single buffers end.
  await expect(page.getByText(/nie unter 5 Minuten\./)).toBeVisible();
  await expect(
    page.getByText(/beendet Slouchcat einzelne Puffer, den grössten zuerst/),
  ).toBeVisible();
  await expect(page.getByText(/schreibt Slouchcat keinen neuen Teil/)).toBeVisible();
  await fold.click();
  await expect(fold).toHaveAttribute('aria-expanded', 'false');

  // A shorter duration and a cap below what the buffers take say what a save deletes (review 17).
  const shorter = page.getByText('Laufende Puffer werden kürzer');
  await expect(shorter).toHaveCount(0);
  await page.getByRole('combobox', { name: 'Höchstdauer je Zuschauer' }).selectOption('30');
  await expect(shorter).toBeVisible();
  await expect(page.getByText(/alles, was älter ist als 30 Minuten\./)).toBeVisible();
  await page.getByRole('combobox', { name: 'Deckel über alle Puffer' }).selectOption('own');
  const own = page.getByRole('textbox', { name: 'Eigener Deckel in GB' });
  await own.fill('10');
  await expect(
    page.getByText('Der Deckel liegt unter dem, was die Puffer jetzt belegen'),
  ).toBeVisible();
  await expect(page.getByText(/Die Puffer belegen 18[.,]4\sGB\./)).toBeVisible();
  await own.fill('20');
  await expect(
    page.getByText('Der Deckel liegt unter dem, was die Puffer jetzt belegen'),
  ).toHaveCount(0);
});

test('LA-15: without a readable location no number of full buffers', async ({ page }) => {
  // How many fit depends on the cap and on the room of the volume (review 16).
  await storageStubs(page, { health: 'missing', freeBytes: 0 });
  await page.goto('/admin/live/storage');
  const strip = page.getByRole('group', { name: 'Timeshift in Zahlen' });
  await expect(strip).toContainText('Fasst insgesamt');
  await expect(strip).not.toContainText('volle Puffer');
  await expect(strip).toContainText('begrenzt durch Deckel und Platz');
});

test('LA-15: leaving with a changed setting asks first, browser back too @keyboard', async ({
  page,
}) => {
  await storageStubs(page);
  await page.goto('/admin/live');
  await areaTab(page, 'Aufnahmen und Speicher').press('Enter');
  await page.getByRole('combobox', { name: 'Höchstdauer je Zuschauer' }).selectOption('30');
  await page.goBack();
  const question = page.getByRole('alertdialog');
  await expect(question).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(question).toBeHidden();
  await expect(page).toHaveURL(/\/admin\/live\/storage/);
  await expect(page.getByRole('combobox', { name: 'Höchstdauer je Zuschauer' })).toHaveValue('30');
});

test('LA-16: sums only, no place for the start buffer, check and clean up @keyboard', async ({
  page,
}) => {
  const calls = await storageStubs(page, { health: 'low' });
  await page.goto('/admin/live/storage?tab=storage');
  // Almost full warns on both tabs; the link leads to the card.
  const warning = page.getByText('Der Speicherort «Timeshift» ist fast voll', { exact: true });
  await expect(warning).toBeVisible();

  // The start buffer has its size only: no place, no check (E-28-10 (b)).
  const start = page.getByRole('region', { name: 'Startpuffer' });
  await expect(start).toContainText('Arbeitsspeicher des Servers');
  await expect(start.getByRole('button')).toHaveCount(0);
  await expect(start.getByRole('link', { name: 'Grösse ändern' })).toHaveAttribute(
    'href',
    '/admin/live/reception',
  );

  const card = page.getByRole('region', { name: 'Timeshift', exact: true });
  await expect(card).toContainText(/Fast voll seit/);
  await expect(card).toContainText('/cache/live/timeshift');
  await expect(card).toContainText('Lokaler Datenträger (ext4)');
  // Almost full opens the rules of the reserve (review 19); they close again once it is ready.
  const limits = page.getByRole('button', { name: 'Reserve und volle Datenträger' });
  await expect(limits).toHaveAttribute('aria-expanded', 'true');
  await expect(card).toContainText(/256\sGB von 512\sGB/);
  await expect(card).toContainText(/25[.,]6\sGB/);
  await expect(card.getByRole('meter', { name: 'Belegung der Timeshift-Puffer' })).toHaveAttribute(
    'aria-valuetext',
    /18[.,]4\sGB von höchstens 50\sGB/,
  );
  // Sums only: neither a profile nor an account nor a channel of a buffer, and no list of them.
  await expect(page.getByRole('main').getByRole('table')).toHaveCount(0);

  await resetFocus(page);
  const check = card.getByRole('button', { name: 'Prüfen' });
  await tabTo(page, check, 60);
  await page.keyboard.press('Enter');
  await expect(page.getByText('Speicherort «Timeshift» geprüft: Bereit.')).toBeVisible();
  await expect(card).toContainText('Bereit');
  await expect(warning).toHaveCount(0);
  await expectFocusOn(page, check);
  expect(calls.some((call) => call.url === '/storage/timeshift/check')).toBe(true);

  // Both panels are folded with their summaries.
  await expect(limits).toHaveAttribute('aria-expanded', 'false');
  await expect(limits).toHaveAccessibleDescription(/25[.,]6\sGB bleiben frei/);
  const cleanup = page.getByRole('button', { name: 'Aufräumen', exact: true });
  await expect(cleanup).toHaveAttribute('aria-expanded', 'false');
  await expect(cleanup).toHaveAccessibleDescription(/^Verwaiste Dateien: 1[.,]2\sGB · zuletzt /);
  await tabTo(page, cleanup, 20);
  await page.keyboard.press('Enter');
  const run = page.getByRole('button', { name: 'Jetzt aufräumen' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, run);
  await page.keyboard.press('Enter');
  await expect(page.getByText(/2 verwaiste Puffer gelöscht \(1[.,]2\sGB\)\./)).toBeVisible();
  await expect(cleanup).toHaveAccessibleDescription(/^Keine verwaisten Dateien/);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-16: a failed cleanup opens its closed fold with the message', async ({ page }) => {
  let release: () => void = () => undefined;
  const closed = new Promise<void>((resolve) => {
    release = resolve;
  });
  await storageStubs(page, {}, async (method, path, _url, route) => {
    if (method !== 'POST' || path !== '/storage/cleanup') return undefined;
    await closed;
    await route.fulfill({
      status: 500,
      contentType: 'application/problem+json',
      json: { type: 'about:blank', title: 'stub', status: 500, code: 'internal' },
    });
    return 'handled';
  });
  await page.goto('/admin/live/storage?tab=storage');
  const fold = page.getByRole('button', { name: 'Aufräumen', exact: true });
  await fold.press('Enter');
  await page.getByRole('button', { name: 'Jetzt aufräumen' }).press('Enter');
  // Closed while it runs: the error opens the fold again (Marco's rule).
  await fold.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  release();
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('alert')).toContainText('Etwas ist schiefgelaufen.');
});

test('LA-16: every problem of the location with its explanation', async ({ page }) => {
  for (const [health, title, body] of [
    ['full', 'ist voll', /schauen ohne Zeitversatz\. Live läuft weiter\./],
    ['missing', 'fehlt', /in keinen anderen Ordner/],
    ['unwritable', 'ist nicht beschreibbar', /weicht in keinen anderen Ordner aus/],
  ] as const) {
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    await storageStubs(page, { health, ...(health === 'missing' ? { freeBytes: 0 } : {}) });
    await page.goto('/admin/live/storage?tab=storage');
    const alert = page.getByRole('alert');
    await expect(alert).toContainText(`Der Speicherort «Timeshift» ${title}`);
    await expect(alert).toContainText(body);
    const free = page
      .getByRole('region', { name: 'Timeshift', exact: true })
      .getByText('Frei auf dem Datenträger')
      .locator('xpath=following-sibling::*');
    // A missing location has no volume to read: unknown, never «0 Byte».
    await expect(free).toHaveText(health === 'missing' ? '–' : /256\sGB von 512\sGB/);
    // On the other tab the same notice leads to the storage.
    await page.getByRole('tab', { name: 'Timeshift' }).click();
    await expect(alert.getByRole('link', { name: 'Zum Speicher' })).toHaveAttribute(
      'href',
      '/admin/live/storage?tab=storage',
    );
  }
});

test('LA-16 «Ort ändern …»: a failed check locks «Weiter», a good folder moves @keyboard', async ({
  page,
}) => {
  const calls = await storageStubs(page);
  await page.goto('/admin/live/storage?tab=storage');
  const change = page.getByRole('button', { name: 'Ort ändern …' });
  await resetFocus(page);
  await tabTo(page, change, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Speicherort «Timeshift» ändern' });
  const list = dialog.getByRole('listbox', { name: 'Ordner für Timeshift' });
  // No free typing (rule 4): the folders are a list and nothing else.
  await expect(dialog.getByRole('textbox')).toHaveCount(0);
  const current = list.getByRole('option', { name: '/cache/live/timeshift' });
  await expectFocusOn(page, current);
  await expect(current).toContainText('jetziger Ort');
  // The location in use cannot be chosen.
  await page.keyboard.press('Enter');
  await expect(dialog.getByRole('heading', { name: /Schritt 1 von 4/ })).toBeVisible();

  // The last folder fails: what and why stand there, «Weiter» is locked.
  await page.keyboard.press('End');
  await expectFocusOn(page, list.getByRole('option', { name: '/mnt/netz-beispiel' }));
  await page.keyboard.press('Enter');
  await expectFocusOn(page, dialog.getByRole('heading', { name: 'Schritt 2 von 4 · Prüfungen' }));
  await expect(dialog.getByRole('status')).toHaveText('2 Prüfungen nicht bestanden.');
  const results = dialog.getByRole('list', { name: 'Prüfungen' });
  await expect(results.getByRole('listitem')).toHaveCount(6);
  await expect(results).toContainText('Nicht bestanden: Genug freier Platz');
  // Each row says why (15 3.16, review 20); the fold only what to do.
  await expect(
    results.getByRole('listitem').filter({ hasText: 'Genug freier Platz' }),
  ).toContainText(/Nur 900\sMB frei, aber 5\sGB müssen immer frei bleiben\./);
  await expect(
    results.getByRole('listitem').filter({ hasText: 'Datenträger eingehängt' }),
  ).toContainText('Hier ist kein Datenträger eingehängt.');
  // The probe did not run (`not_checked`): no failure of its own.
  await expect(results).toContainText('Nicht geprüft: Ordner vorhanden und beschreibbar');
  const why = dialog.getByRole('button', { name: 'Was du tun kannst' });
  await expect(why).toHaveAttribute('aria-expanded', 'true');
  await expect(dialog).toContainText(
    'Hänge das Laufwerk ein und binde es im Container ein, dann prüfe noch einmal.',
  );
  // A folder that cannot be chosen is not called «möglich».
  await expect(dialog).not.toContainText('Netzlaufwerk: möglich');
  const next = dialog.getByRole('button', { name: 'Weiter' });
  await expect(next).toBeDisabled();

  // Tab stays in the dialog; «Zurück» returns to the list.
  await tabTo(page, why, 5);
  await tabTo(page, dialog.getByRole('button', { name: 'Noch einmal prüfen' }), 5);
  await tabTo(page, dialog.getByRole('button', { name: 'Zurück' }), 5);
  await page.keyboard.press('Enter');
  await expectFocusOn(page, current);

  // The SSD passes: the running buffers, the confirmation, the move.
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(dialog.getByRole('status')).toHaveText('Alle Prüfungen bestanden.');
  await tabTo(page, next, 5);
  await page.keyboard.press('Enter');
  await expectFocusOn(
    page,
    dialog.getByRole('heading', { name: 'Schritt 3 von 4 · Laufende Puffer' }),
  );
  await expect(dialog).toContainText(
    'Laufende Puffer bleiben am alten Ort, bis sie enden. Neue entstehen am neuen Ort.',
  );
  await tabTo(page, next, 5);
  await page.keyboard.press('Enter');
  await expectFocusOn(page, dialog.getByRole('heading', { name: 'Schritt 4 von 4 · Bestätigen' }));
  expect(calls.some((call) => call.method === 'PUT')).toBe(false);
  await tabTo(page, dialog.getByRole('button', { name: 'Ort wechseln' }), 5);
  await page.keyboard.press('Enter');
  await expect(dialog).toBeHidden();
  await expect(page.getByText('Timeshift liegt jetzt in /mnt/ssd-beispiel.')).toBeVisible();
  await expect(page.getByRole('region', { name: 'Timeshift', exact: true })).toContainText(
    '/mnt/ssd-beispiel',
  );
  await expectFocusOn(page, change);
  expect(calls.find((call) => call.method === 'PUT')).toEqual({
    method: 'PUT',
    url: '/storage/timeshift',
    body: { path: '/mnt/ssd-beispiel' },
  });

  // Escape closes without a change, the focus returns to the button.
  await page.keyboard.press('Enter');
  await expect(list).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expectFocusOn(page, change);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-16 «Ort ändern …»: the note of a RAM disk, and 409 sandbox in words', async ({ page }) => {
  await storageStubs(page, {}, async (method, path, _url, route) => {
    if (method !== 'PUT' || path !== '/storage/timeshift') return undefined;
    await route.fulfill({
      status: 409,
      contentType: 'application/problem+json',
      json: { type: 'about:blank', title: 'sandbox', status: 409, code: 'sandbox' },
    });
    return 'handled';
  });
  await page.goto('/admin/live/storage?tab=storage');
  await page.getByRole('button', { name: 'Ort ändern …' }).click();
  const dialog = page.getByRole('dialog', { name: 'Speicherort «Timeshift» ändern' });
  await dialog.getByRole('option', { name: '/mnt/ram-beispiel' }).click();
  await expect(dialog.getByRole('status')).toHaveText('Alle Prüfungen bestanden, mit Hinweis.');
  // 8 GB less the reserve of 5 GB leave 3 GB, and the factory cap is 20 % of the free 8 GB:
  // 1,6 GB hold 26 minutes at 8 Mbit/s, for all viewers together (10 10.1, review 15).
  await expect(dialog).toContainText(
    /Von 8\sGB bleiben über der Reserve 3\sGB, und der Deckel erlaubt 1[.,]6\sGB\. Das fasst bei 8 Mbit\/s rund 26 Minuten/,
  );
  const next = dialog.getByRole('button', { name: 'Weiter' });
  await next.click();
  await next.click();
  await dialog.getByRole('button', { name: 'Ort wechseln' }).click();
  await expect(dialog.getByRole('alert')).toContainText(
    'Dieser Server ist eine Kopie. Damit er keine Ordner des Originals anfasst',
  );
  // Nothing moved: the dialog stays, «Abbrechen» leaves the old place.
  await dialog.getByRole('button', { name: 'Abbrechen' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('region', { name: 'Timeshift', exact: true })).toContainText(
    '/cache/live/timeshift',
  );
});

/** The checks of a folder that passes but needs a confirmation (contract 1.51.0, review 13). */
function renewalOf(path: string, renewal: Schemas['LiveStorageRenewal']) {
  return { ...storageValidation(path), renewal } satisfies Schemas['LiveStorageValidation'];
}

/** A 422 of `setLiveStorageLocation` at one field. */
async function refused(route: Route, field: string, code: string) {
  await route.fulfill({
    status: 422,
    contentType: 'application/problem+json',
    json: {
      type: 'about:blank',
      title: 'validation failed',
      status: 422,
      code: 'validation_failed',
      errors: [{ field, code }],
    },
  });
  return 'handled' as const;
}

test('LA-16: a missing location is set up again only with a confirmation @keyboard', async ({
  page,
}) => {
  // A lost marker never comes back by itself; the folder in use is offered exactly then. It may
  // be the disk below a missing drive: the server cannot prove it is the folder of before.
  const calls = await storageStubs(
    page,
    { health: 'missing', freeBytes: 0, buffers: 0 },
    (method, path, _url, route) =>
      method === 'POST' && path === '/storage/timeshift/validate'
        ? String((route.request().postDataJSON() as { path: string }).path) ===
          '/cache/live/timeshift'
          ? renewalOf('/cache/live/timeshift', {
              reason: 'no_proof',
              fsType: 'ext4',
              previousFsType: 'ext4',
              confirmation: 'confirm-1',
            })
          : undefined
        : undefined,
  );
  await page.goto('/admin/live/storage?tab=storage');
  await expect(page.getByRole('alert')).toContainText('richte den Ort mit «Ort ändern …» neu ein');
  await expect(page.getByRole('alert')).toContainText('Fehlt ein Laufwerk, hänge es zuerst ein.');
  const change = page.getByRole('button', { name: 'Ort ändern …' });
  await resetFocus(page);
  await tabTo(page, change, 60);
  await page.keyboard.press('Enter');
  const moving = page.getByRole('dialog', { name: 'Speicherort «Timeshift» ändern' });
  const list = moving.getByRole('listbox', { name: 'Ordner für Timeshift' });
  // «Hier neu einrichten» never takes the first focus: it stands after the other folders.
  await expectFocusOn(page, list.getByRole('option', { name: '/mnt/ssd-beispiel' }));
  await page.keyboard.press('End');
  const current = list.getByRole('option', { name: '/cache/live/timeshift' });
  await expectFocusOn(page, current);
  await expect(current).toContainText('Hier neu einrichten');
  await expect(current).not.toContainText('jetziger Ort');
  await page.keyboard.press('Enter');

  // A title and steps of its own (review 22).
  const dialog = page.getByRole('dialog', { name: 'Speicherort «Timeshift» neu einrichten' });
  await expectFocusOn(page, dialog.getByRole('heading', { name: 'Schritt 2 von 4 · Prüfungen' }));
  await expect(dialog.getByRole('status')).toHaveText(
    'Nicht alles lässt sich beweisen. Der Ordner braucht deine Bestätigung.',
  );
  await expect(dialog).toContainText('Der Ort fehlt und lässt sich neu einrichten');
  await expect(dialog).not.toContainText('Nicht der jetzige Ort');
  // The drive is what the checks cannot prove: no plain ✓ beside the warning (review M2).
  const mounted = dialog
    .getByRole('list', { name: 'Prüfungen' })
    .getByRole('listitem')
    .filter({ hasText: 'Datenträger eingehängt' });
  await expect(mounted).toHaveAttribute('data-result', 'warning');
  await expect(mounted).toContainText('Nicht beweisbar: Datenträger eingehängt');
  await expect(mounted).toContainText(
    'Ob es das richtige Laufwerk ist, lässt sich nicht beweisen.',
  );
  await expect(dialog).not.toContainText('Alle Prüfungen bestanden');
  // Why it is not proven, the file systems, and the way that is right for a missing drive.
  await expect(dialog).toContainText('Ist das richtige Laufwerk eingehängt?');
  await expect(dialog).toContainText(
    'Die Markerdatei fehlt, an der Slouchcat den Ordner wiedererkennt.',
  );
  await expect(dialog).toContainText(/Dateisystem jetzt\s*Lokaler Datenträger \(ext4\)/);
  await expect(dialog).toContainText('Laufwerk fehlt? Zuerst einhängen, nicht neu einrichten.');
  const next = dialog.getByRole('button', { name: 'Weiter' });
  await tabTo(page, next, 6);
  await page.keyboard.press('Enter');
  await expectFocusOn(
    page,
    dialog.getByRole('heading', { name: 'Schritt 3 von 4 · Was geschieht' }),
  );
  await expect(dialog).toContainText('Slouchcat legt in diesem Ordner eine neue Markerdatei an');
  await tabTo(page, next, 5);
  await page.keyboard.press('Enter');
  await expectFocusOn(
    page,
    dialog.getByRole('heading', { name: 'Schritt 4 von 4 · Neu einrichten' }),
  );

  // Without the box ticked nothing is sent; the box is no first focus either.
  const box = dialog.getByRole('checkbox', {
    name: 'Das ist der richtige Ordner auf dem richtigen Laufwerk. Slouchcat darf ihn für Timeshift einrichten.',
  });
  await expect(box).not.toBeChecked();
  const submit = dialog.getByRole('button', { name: 'Neu einrichten' });
  await tabTo(page, submit, 6);
  await page.keyboard.press('Enter');
  await expect(dialog.getByRole('alert')).toHaveText(
    'Bestätige zuerst, dass das richtige Laufwerk eingehängt ist.',
  );
  expect(calls.some((call) => call.method === 'PUT')).toBe(false);
  await box.focus();
  await page.keyboard.press('Space');
  await expect(box).toBeChecked();
  await expect(dialog.getByRole('alert')).toHaveCount(0);
  await tabTo(page, submit, 6);
  await page.keyboard.press('Enter');
  await expect(dialog).toBeHidden();
  await expect(
    page.getByText('Timeshift ist in /cache/live/timeshift neu eingerichtet.'),
  ).toBeVisible();
  await expect(page.getByText('Der Speicherort «Timeshift» fehlt')).toHaveCount(0);
  await expectFocusOn(page, change);
  // The confirmation goes along with the move.
  expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({
    path: '/cache/live/timeshift',
    confirmation: 'confirm-1',
  });
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-16: a changed folder is checked again, a foreign one refused, another marker confirmed', async ({
  page,
}) => {
  let checksRun = 0;
  let put = 0;
  const calls = await storageStubs(page, {}, async (method, path, _url, route) => {
    if (method === 'GET' && path === '/storage/candidates')
      return [
        ...storageCandidates,
        {
          path: '/mnt/fremd-beispiel',
          fsType: 'ext4',
          freeBytes: 90_000_000_000,
          totalBytes: 100_000_000_000,
          current: false,
        },
        {
          path: '/mnt/haengt-beispiel',
          freeBytes: 0,
          current: false,
          notResponding: true,
        },
      ] satisfies Schemas['LiveStorageCandidate'][];
    if (method === 'POST' && path === '/storage/timeshift/validate') {
      const folder = String((route.request().postDataJSON() as { path: string }).path);
      if (folder === '/mnt/fremd-beispiel') {
        const base = storageValidation('/mnt/ssd-beispiel');
        return {
          ...base,
          ok: false,
          checks: base.checks.map((check) =>
            check.name === 'not_same'
              ? { name: 'not_same', ok: false, code: 'other_server' }
              : check.name === 'writable'
                ? { name: 'writable', ok: false, code: 'not_checked' }
                : check,
          ),
        } satisfies Schemas['LiveStorageValidation'];
      }
      if (folder === '/mnt/ssd-beispiel') {
        checksRun += 1;
        return renewalOf(folder, {
          reason: 'other_marker',
          fsType: 'ext4',
          confirmation: `marker-${checksRun}`,
        });
      }
      return undefined;
    }
    if (method === 'PUT' && path === '/storage/timeshift') {
      put += 1;
      // The folder changed between the check and the move: the server wants a new check.
      if (put === 1) return refused(route, 'confirmation', 'changed');
    }
    return undefined;
  });
  await page.goto('/admin/live/storage?tab=storage');
  await page.getByRole('button', { name: 'Ort ändern …' }).click();
  const dialog = page.getByRole('dialog', { name: 'Speicherort «Timeshift» ändern' });
  // A folder that does not answer says so instead of a type and its free space.
  await expect(dialog.getByRole('option', { name: '/mnt/haengt-beispiel' })).toContainText(
    'antwortet nicht',
  );

  // The folder of another server is refused: no confirmation can take it (review 13).
  await dialog.getByRole('option', { name: '/mnt/fremd-beispiel' }).click();
  await expect(dialog.getByRole('status')).toHaveText('1 Prüfung nicht bestanden.');
  await expect(
    dialog
      .getByRole('list', { name: 'Prüfungen' })
      .getByRole('listitem')
      .filter({ hasText: 'Nicht der jetzige Ort' }),
  ).toContainText('Im Ordner liegen Puffer eines anderen Speicherorts');
  await expect(dialog).toContainText('auch nicht mit Bestätigung');
  await expect(dialog.getByRole('button', { name: 'Weiter' })).toBeDisabled();
  await expect(dialog.getByRole('checkbox')).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Zurück' }).click();

  // The marker of another location: a move like any other, but only with a confirmation.
  await dialog.getByRole('option', { name: '/mnt/ssd-beispiel' }).click();
  await expect(dialog).toContainText('Der Ordner gehört zu einem anderen Speicherort');
  await expect(
    dialog
      .getByRole('list', { name: 'Prüfungen' })
      .getByRole('listitem')
      .filter({ hasText: 'Nicht der jetzige Ort' }),
  ).toContainText('Nicht beweisbar: Nicht der jetzige OrtDer Ordner trägt die Markerdatei');
  await expect(dialog).not.toContainText('Dateisystem beim Einrichten');
  const next = dialog.getByRole('button', { name: 'Weiter' });
  await next.click();
  await next.click();
  await expect(dialog).toContainText('Nutzt ein anderer Server den Ordner noch?');
  await expect(dialog).not.toContainText('Zuerst einhängen');
  const box = dialog.getByRole('checkbox');
  const label = dialog.getByText('Das ist der richtige Ordner auf dem richtigen Laufwerk.', {
    exact: false,
  });
  await label.click();
  await expect(box).toBeChecked();
  await dialog.getByRole('button', { name: 'Ort wechseln' }).click();
  const alert = dialog.getByRole('alert');
  await expect(alert).toContainText('Der Ordner hat sich seit der Prüfung verändert');
  // «Noch einmal prüfen» checks it anew; the old confirmation does not count any more.
  await alert.getByRole('button', { name: 'Noch einmal prüfen' }).click();
  await expect(dialog.getByRole('heading', { name: 'Schritt 2 von 4 · Prüfungen' })).toBeFocused();
  await expect(dialog.getByRole('status')).toHaveText(
    'Nicht alles lässt sich beweisen. Der Ordner braucht deine Bestätigung.',
  );
  await next.click();
  await next.click();
  await expect(box).not.toBeChecked();
  await label.click();
  await expect(box).toBeChecked();
  await dialog.getByRole('button', { name: 'Ort wechseln' }).click();
  await expect(dialog).toBeHidden();
  expect(calls.filter((call) => call.method === 'PUT').map((call) => call.body)).toEqual([
    { path: '/mnt/ssd-beispiel', confirmation: 'marker-1' },
    { path: '/mnt/ssd-beispiel', confirmation: 'marker-2' },
  ]);
});

test('LA-16: a location that does not answer says so at once', async ({ page }) => {
  await storageStubs(page, { notResponding: true });
  await page.goto('/admin/live/storage?tab=storage');
  const notice = page.getByRole('status').filter({ hasText: 'antwortet nicht' }).first();
  await expect(notice).toContainText('Der Speicherort «Timeshift» antwortet nicht');
  await expect(notice).toContainText('länger als 75 Sekunden');
  const card = page.getByRole('region', { name: 'Timeshift', exact: true });
  await expect(card).toContainText('Antwortet nicht');
  // Its free space is unknown, never the one of the disk below.
  await expect(
    card.getByText('Frei auf dem Datenträger').locator('xpath=following-sibling::*'),
  ).toHaveText('–');
});

test('LA-16 in sandbox mode says why only one folder is there', async ({ page }) => {
  await page.route('**/healthz', async (route) => {
    const response = await route.fetch();
    await route.fulfill({
      response,
      json: { ...((await response.json()) as object), sandbox: true },
    });
  });
  await storageStubs(page, {}, (method, path) =>
    method === 'GET' && path === '/storage/candidates' ? [storageCandidates[0]] : undefined,
  );
  await page.goto('/admin/live/storage?tab=storage');
  await page.getByRole('button', { name: 'Ort ändern …' }).click();
  const dialog = page.getByRole('dialog', { name: 'Speicherort «Timeshift» ändern' });
  await expect(dialog).toContainText('Im Testbetrieb geht nur der Cache-Ordner');
  await expect(dialog.getByRole('option')).toHaveCount(1);
  await expect(dialog).not.toContainText('Compose-Datei');
});

test('LA-01 and LA-12: the storage tile, its entry, the meter and a shifted viewer', async ({
  page,
}) => {
  await storageStubs(page, { health: 'full' }, (method, path) =>
    method === 'GET' && path === '/ingests'
      ? ([
          {
            ...ingests[0],
            viewersDetail: [
              {
                accountEmail: 'owner@example.test',
                profileName: 'Anna',
                deviceName: 'Wohnzimmer',
                mode: 'original',
                shifted: true,
              },
            ],
          },
        ] as Schemas['LiveIngest'][])
      : undefined,
  );
  await page.goto('/admin/live');
  const strip = page.getByRole('group', { name: 'Live-TV in Zahlen' });
  const tile = strip.getByRole('link', { name: /Timeshift/ });
  await expect(tile).toContainText('Voll');
  await expect(tile).toContainText('3 Puffer laufen');
  await expect(tile).toHaveAttribute('href', '/admin/live/storage?tab=storage');
  // An error comes before the warnings (15 section 3.1), with the way to its card.
  const entry = page
    .getByRole('list', { name: 'Braucht Aufmerksamkeit' })
    .getByRole('listitem')
    .filter({ hasText: 'Speicherort «Timeshift»' });
  await expect(entry).toContainText(/ist seit .* voll\. Es entstehen keine neuen Puffer/);
  await expect(entry.getByRole('link', { name: 'Speicher öffnen' })).toHaveAttribute(
    'href',
    '/admin/live/storage?tab=storage',
  );
  await expect(page.getByRole('meter', { name: 'Timeshift-Puffer' })).toHaveAttribute(
    'aria-valuetext',
    /18[.,]4\sGB von höchstens 50\sGB/,
  );

  await page.goto('/admin/live/streams');
  const row = page
    .getByRole('table', { name: 'Laufende Eingänge' })
    .getByRole('row', { name: /1 Testkanal Eins/ });
  await row
    .getByRole('button', { name: /Testkanal Eins/ })
    .first()
    .press('Enter');
  await expect(page.getByText(/Wohnzimmer · .* · zeitversetzt/)).toBeVisible();
});

test('LA-16 «Grenzen»: the reserve of Timeshift in GB and percent, one form @keyboard', async ({
  page,
}) => {
  const calls = await storageStubs(page);
  await page.goto('/admin/live/storage?tab=storage');
  const card = page.getByRole('region', { name: 'Timeshift', exact: true });
  await expect(card).toContainText(/25[.,]6\sGB/);

  // The factory reserve (04 14.6): 5 GB and 5 %, of 512 GB the 5 % stay free.
  const gb = page.getByRole('textbox', { name: 'Mindestens frei lassen: Timeshift, in GB' });
  const pct = page.getByRole('textbox', {
    name: 'Mindestens frei lassen: Timeshift, in % des Datenträgers',
  });
  await expect(gb).toHaveValue('5');
  await expect(pct).toHaveValue('5');
  await expect(
    page.getByText(/Auf diesem Datenträger bleiben damit 25[.,]6\sGB frei\./),
  ).toBeVisible();

  // Keyboard: from «Prüfen» into the form, in its order, then the save bar.
  await resetFocus(page);
  await tabTo(page, gb, 60);
  await gb.fill('300');
  // Above what is free and used together: no room is left for Timeshift.
  const noRoom = page.getByText('Über dieser Reserve bleibt kein Platz für Timeshift');
  await expect(noRoom).toBeVisible();
  await gb.fill('30');
  await expect(noRoom).toHaveCount(0);
  await page.keyboard.press('Tab');
  await expectFocusOn(page, pct);
  await pct.fill('51');
  const bar = page.getByRole('region', { name: 'Speichern' });
  const save = bar.getByRole('button', { name: 'Speichern' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, bar.getByRole('button', { name: 'Verwerfen' }));
  await save.press('Enter');
  await expect(
    page.getByRole('alert').filter({ hasText: /den Anteil als ganze Zahl von 0 bis 50\./ }),
  ).toBeVisible();
  expect(reserveSaved(calls)).toHaveLength(0);

  // A look at the other tab keeps what was typed.
  await pct.fill('0');
  await expect(page.getByText(/Auf diesem Datenträger bleiben damit 30\sGB frei\./)).toBeVisible();
  await page.getByRole('tab', { name: 'Timeshift' }).click();
  await page.getByRole('tab', { name: 'Speicher' }).click();
  await expect(gb).toHaveValue('30');
  await expect(bar).toContainText('Ungespeicherte Änderungen');
  await save.press('Enter');
  await expect(page.getByText('Reserve für Timeshift gespeichert.')).toBeVisible();
  expect(reserveSaved(calls).map((call) => call.body)).toEqual([
    { reserve: { bytes: 30_000_000_000, pct: 0 } },
  ]);
  await expect(card).toContainText(/30\sGB/);
  await expect(bar).toContainText('Gespeichert');

  // No reserve at all is allowed and says what it means; «Verwerfen» takes it away.
  await gb.fill('0');
  await expect(page.getByText('Keine Reserve', { exact: true })).toBeVisible();
  await bar.getByRole('button', { name: 'Verwerfen' }).press('Enter');
  await expect(gb).toHaveValue('30');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Aufnahmen und Speicher' }),
  ).toBeFocused();

  // The rules below say the reserve is a setting and only the warning threshold is fixed.
  const limits = page.getByRole('button', { name: 'Reserve und volle Datenträger' });
  await expect(limits).toHaveAccessibleDescription(/30\sGB bleiben frei/);
  await limits.press('Enter');
  await expect(page.getByText('Diese Schwelle ist fest.', { exact: false })).toBeVisible();
  expect(reserveSaved(calls)).toHaveLength(1);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-16 «Grenzen»: leaving with a changed reserve asks first', async ({ page }) => {
  await storageStubs(page);
  await page.goto('/admin/live');
  await areaTab(page, 'Aufnahmen und Speicher').press('Enter');
  await page.getByRole('tab', { name: 'Speicher' }).click();
  await page.getByRole('textbox', { name: 'Mindestens frei lassen: Timeshift, in GB' }).fill('8');
  await page.goBack();
  const question = page.getByRole('alertdialog');
  await expect(question).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(question).toBeHidden();
  await expect(page).toHaveURL(/tab=storage/);
});
