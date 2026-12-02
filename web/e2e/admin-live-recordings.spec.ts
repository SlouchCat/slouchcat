import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import { adminEntry, areaTab } from './admin';
import {
  recordingsConfig,
  recordingsLocation,
  recordingsOverview,
  recordingsStorage,
  storageCandidates,
  storageValidation,
  stubLive,
  type Call,
} from './admin-live-stubs';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';

// «Aufnahmen und Speicher» with the recordings (concept 28 stage 5, 15 sections 3.14 and 3.16;
// AK-L-214, UI parts of AK-L-159 and AK-L-216; rule 8): LA-14 with the defaults of new recordings
// in one form, LA-16 with the location «Aufnahmen» (none from the factory, Z-3; an earlier one read
// only, no moving), the limits in one form, the use per account without titles and the orphan
// files deleted only on their number. Stubs typed against the contract (`satisfies`).

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

const configPatches = (calls: readonly Call[]) =>
  calls.filter((call) => call.method === 'PATCH' && call.url === '/config');

/** A server of stage 5 that keeps what is saved. */
function recordingStubs(
  page: Parameters<typeof stubLive>[0],
  options: {
    recordings?: Schemas['LiveStorageLocation'] | null;
    earlier?: Schemas['LiveStorageLocation'][];
    accounts?: Schemas['LiveStorageAccount'][];
    sandbox?: boolean;
  } = {},
  answer?: Parameters<typeof stubLive>[1],
) {
  let config: Schemas['LiveConfig'] = structuredClone(recordingsConfig);
  let recordings = options.recordings === undefined ? recordingsLocation() : options.recordings;
  let files = 4;
  return stubLive(page, async (method, path, url, route) => {
    const own = await answer?.(method, path, url, route);
    if (own !== undefined) return own;
    const body = () => route.request().postDataJSON() as Record<string, unknown>;
    if (method === 'GET' && path === '/config') return config;
    if (method === 'PATCH' && path === '/config') {
      const sent = (body() as Schemas['LiveConfigUpdate']).recordings ?? {};
      config = { ...config, recordings: { ...config.recordings!, ...sent } };
      return config;
    }
    if (method === 'GET' && path === '/overview') return recordingsOverview();
    if (method === 'GET' && path === '/storage')
      return recordingsStorage({
        recordings,
        earlier: options.earlier,
        accounts: options.accounts,
        recordingFiles: files,
      });
    if (method === 'GET' && path === '/storage/candidates') return storageCandidates;
    if (method === 'POST' && path === '/storage/recordings/validate')
      return storageValidation(String(body().path));
    if (method === 'PUT' && path === '/storage/recordings') {
      recordings = recordingsLocation({ path: String(body().path), usedBytes: 0 });
      return recordings;
    }
    if (method === 'PATCH' && path === '/storage/recordings' && recordings) {
      const sent = body() as Schemas['LiveStorageLocationUpdate'];
      recordings = {
        ...recordings,
        capBytes: sent.capBytes ?? recordings.capBytes,
        reserve: { ...recordings.reserve!, ...sent.reserve },
      };
      return recordings;
    }
    if (method === 'POST' && path === '/storage/recordings/check' && recordings) {
      recordings = { ...recordings, health: 'ready' };
      return recordings;
    }
    if (method === 'DELETE' && path === '/storage/orphans') {
      if (Number(url.searchParams.get('confirm')) !== files) {
        await route.fulfill({
          status: 409,
          contentType: 'application/problem+json',
          json: {
            type: 'about:blank',
            title: 'conflict',
            status: 409,
            code: 'live_conflict',
            reason: 'orphans_changed',
            extensions: { files },
          },
        });
        return 'handled';
      }
      const deleted = { files, bytes: files * 300_000_000 };
      files = 0;
      return deleted satisfies Schemas['LiveOrphanRecordingsDeleted'];
    }
    return undefined;
  });
}

test('LA-14: the defaults of new recordings in one form, the time zone shown @keyboard', async ({
  page,
}) => {
  const calls = await recordingStubs(page);
  await page.goto('/admin/live/storage');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Aufnahmen und Speicher' }),
  ).toBeVisible();
  await expect(adminEntry(page, 'Aufnahmen und Speicher')).toBeVisible();
  await expect(areaTab(page, 'Aufnahmen und Speicher')).toHaveAttribute('aria-current', 'page');
  // The tab «Aufnahmen» comes first and is the default (15 1.1).
  await expect(page.getByRole('tab')).toHaveText(['Aufnahmen', 'Timeshift', 'Speicher']);
  await expect(page.getByRole('tab', { name: 'Aufnahmen' })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  const principle = page.getByRole('button', { name: 'So arbeiten Aufnahmen' });
  await expect(principle).toHaveAttribute('aria-expanded', 'false');
  // Numbers only: running and scheduled, no title, account or channel (DR-17).
  const strip = page.getByRole('group', { name: 'Aufnahmen in Zahlen' });
  await expect(strip).toContainText('Laufen jetzt2');
  await expect(strip).toContainText('Geplant23');
  await expect(strip).toContainText('Keine Grenze');
  await expect(page.getByText('Europe/Zurich', { exact: true })).toBeVisible();

  // Keyboard: the tabs with →/←, then the form in its order.
  await resetFocus(page);
  await tabTo(page, page.getByRole('tab', { name: 'Aufnahmen' }), 60);
  await page.keyboard.press('ArrowRight');
  await expect(page).toHaveURL(/tab=timeshift/);
  await page.keyboard.press('ArrowLeft');
  await expect(page).not.toHaveURL(/tab=/);

  const pre = page.getByRole('combobox', { name: 'Standard-Vorlauf' });
  await expect(pre).toHaveValue('2');
  await expect(pre.getByRole('option')).toHaveText([
    'Keiner',
    '1 Minute',
    '2 Minuten',
    '5 Minuten',
    '10 Minuten',
    '15 Minuten',
    '30 Minuten',
  ]);
  await tabTo(page, pre, 10);
  await pre.selectOption('5');
  const post = page.getByRole('combobox', { name: 'Standard-Nachlauf' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, post);
  await expect(post.getByRole('option')).toHaveText([
    'Keiner',
    '5 Minuten',
    '10 Minuten',
    '15 Minuten',
    '30 Minuten',
    '60 Minuten',
  ]);
  // The retention is only a suggestion (E-28-47 (a)).
  const retention = page.getByRole('combobox', { name: 'Vorschlag für die Aufbewahrung' });
  await expect(retention).toHaveValue('0');
  await expect(retention.getByRole('option')).toHaveText([
    '7 Tage',
    '14 Tage',
    '30 Tage',
    '90 Tage',
    'Bis das Profil löscht',
  ]);
  await expect(
    page.getByRole('combobox', { name: 'Längste Sofortaufnahme «bis ich stoppe»' }),
  ).toHaveValue('4');
  const follow = page.getByRole('switch', {
    name: 'Geplante Aufnahmen an Programmänderungen anpassen',
  });
  await expect(follow).toBeChecked();
  await tabTo(page, follow, 10);
  await page.keyboard.press('Space');
  await expect(follow).not.toBeChecked();

  // The warm-up from 10 to 120 s (AK-L-214); a number outside blocks the save.
  const warmup = page.getByRole('textbox', { name: 'Aufwärmzeit in Sekunden' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, warmup);
  await expect(page.getByText(/Der Empfang startet 30 Sekunden vor Beginn/)).toBeVisible();
  await warmup.fill('9');
  const bar = page.getByRole('region', { name: 'Speichern' });
  await bar.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(
    page.getByRole('alert').filter({ hasText: 'von 10 bis 120 Sekunden' }).first(),
  ).toBeVisible();
  expect(configPatches(calls)).toHaveLength(0);
  await warmup.fill('45');
  await expect(page.getByText(/Der Empfang startet 45 Sekunden vor Beginn/)).toBeVisible();

  // «Termine im Voraus planen» stands before «Höchstzahl» (15 3.14, stage 6): its link first.
  await page.keyboard.press('Tab');
  await expectFocusOn(page, page.getByRole('link', { name: 'Ändern unter EPG' }));

  // The most recordings at a time: none from the factory, else 1 to 100 (E-28-49 (B)).
  const limit = page.getByRole('combobox', { name: 'Höchstzahl gleichzeitiger Aufnahmen' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, limit);
  await limit.selectOption('own');
  const most = page.getByRole('textbox', { name: 'Höchstens gleichzeitig' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, most);
  await most.fill('3');

  // A look at another tab keeps what was typed.
  await page.getByRole('tab', { name: 'Speicher' }).click();
  await page.getByRole('tab', { name: 'Aufnahmen' }).click();
  await expect(most).toHaveValue('3');
  await bar.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(page.getByText(/Vorgaben für Aufnahmen gespeichert\./)).toBeVisible();
  expect(configPatches(calls).map((call) => call.body)).toEqual([
    { recordings: { preMinutes: 5, followEpg: false, warmupSeconds: 45, maxConcurrent: 3 } },
  ]);
  await expect(strip).toContainText('Höchstens gleichzeitig3');

  // «Verwerfen» takes a change away; the h1 takes the focus.
  await limit.selectOption('none');
  await bar.getByRole('button', { name: 'Verwerfen' }).press('Enter');
  await expect(limit).toHaveValue('own');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Aufnahmen und Speicher' }),
  ).toBeFocused();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-14: leaving with a changed default asks first, browser back too @keyboard', async ({
  page,
}) => {
  await recordingStubs(page);
  await page.goto('/admin/live');
  await areaTab(page, 'Aufnahmen und Speicher').press('Enter');
  await page.getByRole('combobox', { name: 'Standard-Nachlauf' }).selectOption('30');
  await page.goBack();
  const question = page.getByRole('alertdialog');
  await expect(question).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(question).toBeHidden();
  await expect(page).toHaveURL(/\/admin\/live\/storage/);
  await expect(page.getByRole('combobox', { name: 'Standard-Nachlauf' })).toHaveValue('30');
});

test('LA-16: the location «Aufnahmen», the earlier one read only, the use per account @keyboard', async ({
  page,
}) => {
  const calls = await recordingStubs(page, {
    earlier: [
      recordingsLocation({
        path: '/mnt/aufnahmen-alt',
        status: 'read_only',
        usedBytes: 300_000_000_000,
      }),
    ],
  });
  await page.goto('/admin/live/storage?tab=storage');
  // Exactly one location in use per role, both cards (AK-L-159, AK-L-216).
  const card = page.getByRole('region', { name: 'Aufnahmen', exact: true });
  await expect(page.getByRole('region', { name: 'Timeshift', exact: true })).toBeVisible();
  await expect(card).toContainText('/mnt/aufnahmen-beispiel');
  await expect(card).toContainText('Netzlaufwerk (NFS)');
  await expect(card).toContainText('ohne Grenze');
  await expect(card.getByRole('meter', { name: 'Belegung der Aufnahmen' })).toHaveAttribute(
    'aria-valuetext',
    /1[.,]2\sTB von 4\sTB/,
  );
  // The earlier location stays to read until it is empty; nothing moves.
  const earlier = card.getByRole('list', { name: 'Frühere Orte der Aufnahmen' });
  await expect(earlier).toContainText('/mnt/aufnahmen-alt');
  await expect(earlier).toContainText(/300\sGB Aufnahmen/);
  await expect(card).toContainText('Slouchcat verschiebt nichts.');

  // The use per account: sums only, never a title, a profile or a channel (DR-17).
  const table = page.getByRole('table', { name: 'Belegung der Aufnahmen je Konto' });
  await expect(table.getByRole('row')).toHaveCount(4);
  await expect(table.getByRole('columnheader')).toHaveText([
    'Konto',
    'Kontingent',
    'Belegt',
    'Anteil',
    'Aufnahmen',
    'Geplant, nächste 7 Tage',
    'Zustand',
    'Aktionen',
  ]);
  const wg = table.getByRole('row', { name: /wg@example\.test/ });
  await expect(wg).toContainText('Ab 90 %');
  await expect(wg.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '97');
  await expect(table.getByRole('row', { name: /gast@example\.test/ })).toContainText('Voll');
  // Nothing planned is said so, not «ca. 0 Byte» (review N9).
  await expect(table.getByRole('row', { name: /gast@example\.test/ })).toContainText(
    'nichts geplant',
  );
  await expect(
    page.getByText(/Titel, Profile, Sender und Zeiten der Aufnahmen siehst du nicht/),
  ).toBeVisible();

  // «Kontingent ändern …» with the keyboard: below the use it says what follows, nothing is deleted.
  let patched: unknown = null;
  await page.route('**/api/v1/admin/accounts/12', async (route) => {
    patched = route.request().postDataJSON();
    await route.fulfill({ status: 204 });
  });
  const change = table.getByRole('button', { name: 'Kontingent ändern … für wg@example.test' });
  await resetFocus(page);
  await tabTo(page, change, 80);
  // ↑/↓ move between the rows of the table.
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(
    page,
    table.getByRole('button', { name: 'Kontingent ändern … für gast@example.test' }),
  );
  await page.keyboard.press('ArrowUp');
  await expectFocusOn(page, change);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Kontingent von wg@example.test' });
  const quota = dialog.getByRole('textbox', { name: 'Kontingent in GB' });
  await expectFocusOn(page, quota);
  await expect(quota).toHaveValue('100');
  await expect(dialog).toContainText(/97\sGB \(18 Aufnahmen\)/);
  await quota.fill('50');
  await expect(dialog.getByText('Unter der heutigen Belegung')).toBeVisible();
  await expect(dialog).toContainText('Es wird nichts gelöscht.');
  await page.keyboard.press('Enter');
  await expect(dialog).toBeHidden();
  await expect(page.getByText(/Kontingent von wg@example\.test: 50\sGB\./)).toBeVisible();
  expect(patched).toEqual({ live: { quotaBytes: 50_000_000_000 } });
  // Escape closes without a change.
  await change.focus();
  await page.keyboard.press('Enter');
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expectFocusOn(page, change);

  // «Prüfen» of the location «Aufnahmen».
  const check = card.getByRole('button', { name: 'Prüfen' });
  await check.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByText('Speicherort «Aufnahmen» geprüft: Bereit.')).toBeVisible();
  expect(calls.some((call) => call.url === '/storage/recordings/check')).toBe(true);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-16: no location «Aufnahmen» from the factory; choosing one says where new ones go @keyboard', async ({
  page,
}) => {
  const calls = await recordingStubs(page, { recordings: null, accounts: [] });
  await page.goto('/admin/live/storage?tab=storage');
  // Z-3: no location until the administrator chooses; the page says what follows.
  await expect(
    page.getByText('Für Aufnahmen ist kein Speicherort eingerichtet', { exact: true }),
  ).toBeVisible();
  const card = page.getByRole('region', { name: 'Aufnahmen', exact: true });
  await expect(card).toContainText('Bis du einen Ordner wählst, startet keine Aufnahme.');
  await expect(card.getByRole('button', { name: 'Prüfen' })).toHaveCount(0);
  // Without a location the limit and its reserve wait; the default quota is there.
  await expect(
    page.getByText(/sobald ein Speicherort für Aufnahmen eingerichtet ist/),
  ).toBeVisible();
  await expect(
    page.getByRole('textbox', { name: 'Standard-Kontingent je Konto in GB' }),
  ).toHaveValue('20');
  await expect(page.getByText(/Noch hat kein Konto Aufnahmen\./)).toBeVisible();

  const choose = card.getByRole('button', { name: 'Ort wählen …' });
  await resetFocus(page);
  await tabTo(page, choose, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Speicherort «Aufnahmen» wählen' });
  const list = dialog.getByRole('listbox', { name: 'Ordner für Aufnahmen' });
  // No free typing (rule 4); the folder of Timeshift is no «jetziger Ort» of the recordings.
  await expect(dialog.getByRole('textbox')).toHaveCount(0);
  await expect(list.getByRole('option', { name: '/cache/live/timeshift' })).not.toContainText(
    'jetziger Ort',
  );
  await expectFocusOn(page, list.getByRole('option').first());
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, list.getByRole('option', { name: '/mnt/ssd-beispiel' }));
  await page.keyboard.press('Enter');
  await expect(dialog.getByRole('status')).toHaveText('Alle Prüfungen bestanden.');
  const next = dialog.getByRole('button', { name: 'Weiter' });
  await tabTo(page, next, 5);
  await page.keyboard.press('Enter');
  await expectFocusOn(
    page,
    dialog.getByRole('heading', { name: 'Schritt 3 von 4 · Bestehende Aufnahmen' }),
  );
  await expect(dialog).toContainText('Ab jetzt gehen alle neuen Aufnahmen in diesen Ordner.');
  await tabTo(page, next, 5);
  await page.keyboard.press('Enter');
  await expectFocusOn(page, dialog.getByRole('heading', { name: 'Schritt 4 von 4 · Bestätigen' }));
  await expect(dialog).toContainText('Neue Aufnahmen gehen ab jetzt in diesen Ordner:');
  await tabTo(page, dialog.getByRole('button', { name: 'Ort wechseln' }), 5);
  await page.keyboard.press('Enter');
  await expect(dialog).toBeHidden();
  await expect(page.getByText('Neue Aufnahmen gehen jetzt nach /mnt/ssd-beispiel.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PUT')).toEqual({
    method: 'PUT',
    url: '/storage/recordings',
    body: { path: '/mnt/ssd-beispiel' },
  });
  await expect(card).toContainText('/mnt/ssd-beispiel');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-16 «Ort ändern …» of the recordings names what stays at the old place', async ({
  page,
}) => {
  await recordingStubs(page);
  await page.goto('/admin/live/storage?tab=storage');
  const card = page.getByRole('region', { name: 'Aufnahmen', exact: true });
  await card.getByRole('button', { name: 'Ort ändern …' }).click();
  const dialog = page.getByRole('dialog', { name: 'Speicherort «Aufnahmen» ändern' });
  await dialog.getByRole('option', { name: '/mnt/ssd-beispiel' }).click();
  await dialog.getByRole('button', { name: 'Weiter' }).click();
  // AK-L-159: the change says what happens to the recordings there: they stay, nothing moves.
  await expect(dialog).toContainText(
    'Bestehende Aufnahmen bleiben am alten Ort abspielbar. Der alte Ort bleibt «nur lesen» eingetragen, bis er leer ist. Slouchcat verschiebt keine Aufnahme.',
  );
  await expect(dialog).toContainText('/mnt/aufnahmen-beispiel');
  await expect(dialog).toContainText(/Bleibt am alten Ort\s*1[.,]2\sTB/);
});

test('LA-16 «Grenzen»: limit, reserve of the recordings and default quota in one form @keyboard', async ({
  page,
}) => {
  const calls = await recordingStubs(page);
  await page.goto('/admin/live/storage?tab=storage');
  const cap = page.getByRole('combobox', { name: 'Aufnahmen insgesamt höchstens' });
  await expect(cap).toHaveValue('none');
  await resetFocus(page);
  await tabTo(page, cap, 80);
  await cap.selectOption('own');
  const capGb = page.getByRole('textbox', { name: 'Grenze für Aufnahmen in GB' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, capGb);
  await capGb.fill('2000');
  const reserve = page.getByRole('textbox', { name: 'Mindestens frei lassen: Aufnahmen, in GB' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, reserve);
  await expect(reserve).toHaveValue('20');
  await reserve.fill('50');
  const quota = page.getByRole('textbox', { name: 'Standard-Kontingent je Konto in GB' });
  await quota.fill('30');
  // The reserve of Timeshift stands in the same form, with one save bar.
  await expect(
    page.getByRole('textbox', { name: 'Mindestens frei lassen: Timeshift, in GB' }),
  ).toBeVisible();
  await expect(page.getByRole('region', { name: 'Speichern' })).toHaveCount(1);
  await page
    .getByRole('region', { name: 'Speichern' })
    .getByRole('button', { name: 'Speichern' })
    .press('Enter');
  await expect(page.getByText('Grenzen für Aufnahmen gespeichert.')).toBeVisible();
  expect(
    calls.filter((call) => call.method === 'PATCH').map((call) => [call.url, call.body]),
  ).toEqual([
    ['/storage/recordings', { capBytes: 2_000_000_000_000, reserve: { bytes: 50_000_000_000 } }],
    ['/config', { recordings: { defaultQuotaBytes: 30_000_000_000 } }],
  ]);
  await expect(page.getByRole('region', { name: 'Aufnahmen', exact: true })).toContainText(
    /Insgesamt höchstens\s*2\sTB/,
  );
});

test('LA-16 «Aufräumen»: orphan recording files only on their number, a changed number refused @keyboard', async ({
  page,
}) => {
  let changedOnce = true;
  const calls = await recordingStubs(page, {}, async (method, path, _url, route) => {
    // The first delete meets a number that changed meanwhile (409 `orphans_changed`).
    if (method === 'DELETE' && path === '/storage/orphans' && changedOnce) {
      changedOnce = false;
      await route.fulfill({
        status: 409,
        contentType: 'application/problem+json',
        json: {
          type: 'about:blank',
          title: 'conflict',
          status: 409,
          code: 'live_conflict',
          reason: 'orphans_changed',
          extensions: { files: 4 },
        },
      });
      return 'handled';
    }
    return undefined;
  });
  await page.goto('/admin/live/storage?tab=storage');
  const fold = page.getByRole('button', { name: 'Aufräumen', exact: true });
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await expect(fold).toHaveAccessibleDescription(/Verwaiste Aufnahmedateien: 4/);
  await resetFocus(page);
  await tabTo(page, fold, 100);
  await page.keyboard.press('Enter');
  await expect(page.getByText(/4 verwaiste Dateien, 1[.,]2\sGB\./)).toBeVisible();
  const remove = page.getByRole('button', { name: 'Verwaiste Aufnahmedateien löschen …' });
  await tabTo(page, remove, 10);
  await page.keyboard.press('Enter');
  const ask = page.getByRole('alertdialog', { name: '4 verwaiste Aufnahmedateien löschen?' });
  await expect(ask).toContainText('Das lässt sich nicht rückgängig machen.');
  // The question starts on «Abbrechen»: a deletion is never one Enter away.
  await expectFocusOn(page, ask.getByRole('button', { name: 'Abbrechen' }));
  await ask.getByRole('button', { name: 'Endgültig löschen' }).press('Enter');
  await expect(page.getByText(/Nichts gelöscht: Die Zahl hat sich geändert/)).toBeVisible();
  await remove.press('Enter');
  await ask.getByRole('button', { name: 'Endgültig löschen' }).press('Enter');
  await expect(
    page.getByText(/4 verwaiste Aufnahmedateien gelöscht \(1[.,]2\sGB\)\./),
  ).toBeVisible();
  expect(calls.filter((call) => call.method === 'DELETE').map((call) => call.url)).toEqual([
    '/storage/orphans?confirm=4',
    '/storage/orphans?confirm=4',
  ]);
  await expect(page.getByText('Keine verwaisten Aufnahmedateien.')).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-14 and LA-16 on a server without recordings: no tab «Aufnahmen», no card', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/config')
      return { ...recordingsConfig, recordings: undefined };
    if (method === 'GET' && path === '/overview') return recordingsOverview();
    if (method === 'GET' && path === '/storage') return recordingsStorage({ recordings: null });
    return undefined;
  });
  await page.goto('/admin/live/storage?tab=storage');
  await expect(page.getByRole('tab')).toHaveText(['Timeshift', 'Speicher']);
  await expect(page.getByRole('region', { name: 'Aufnahmen', exact: true })).toHaveCount(0);
  await expect(page.getByRole('table', { name: 'Belegung der Aufnahmen je Konto' })).toHaveCount(0);
});

// ---- Corrections after the design review of stage 5 (review-5-design-web) --------------------

for (const [width, height] of [
  [1440, 900],
  [390, 844],
] as const) {
  test(`LA-16 «Belegung je Konto» fits: every «Kontingent ändern …» on the screen (H3, ${width} px) @keyboard`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height });
    await recordingStubs(page);
    await page.goto('/admin/live/storage?tab=storage');
    // The CI runners draw with DejaVu Sans, wider than the fonts of a desktop: the table fits with
    // it too (9 px too wide there with fixed column lengths).
    await page.addStyleTag({ content: "* { font-family: 'DejaVu Sans' !important; }" });
    const change = page.getByRole('button', { name: /^Kontingent ändern …/ });
    await expect(change).toHaveCount(3);
    for (const button of await change.all()) {
      await button.scrollIntoViewIfNeeded();
      const box = (await button.boundingBox())!;
      expect(box.x + box.width).toBeLessThanOrEqual(width);
      // Not cut by the frame of the table: the whole button is drawn.
      expect(await button.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
    }
    if (width < 768) {
      // A phone: one card per account, every figure with its name.
      await expect(
        page.getByRole('table', { name: 'Belegung der Aufnahmen je Konto' }),
      ).toHaveCount(0);
      const cards = page.getByRole('list', { name: 'Belegung der Aufnahmen je Konto' });
      await expect(cards.getByRole('listitem')).toHaveCount(3);
      await expect(cards.getByRole('listitem').first()).toContainText('Geplant, nächste 7 Tage');
    } else {
      // An address on one line, never broken inside a word; the whole of it in its title (R2).
      const email = page
        .getByRole('table', { name: 'Belegung der Aufnahmen je Konto' })
        .getByText('familie@example.test', { exact: true });
      await expect(email).toHaveAttribute('title', 'familie@example.test');
      const lines = await email.evaluate((element) => {
        const range = document.createRange();
        range.selectNodeContents(element);
        return new Set([...range.getClientRects()].map((rect) => Math.round(rect.top))).size;
      });
      expect(lines).toBe(1);
      const frame = await page
        .getByRole('table', { name: 'Belegung der Aufnahmen je Konto' })
        .evaluate((table) => {
          const box = table.parentElement!;
          return box.scrollWidth - box.clientWidth;
        });
      expect(frame).toBe(0);
    }
    await resetFocus(page);
    await tabTo(page, change.first(), 120);
    await page.keyboard.press('Enter');
    await expect(page.getByRole('dialog')).toBeVisible();
  });
}
