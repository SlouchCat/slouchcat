import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  channel,
  channelRow,
  channelWithRules,
  ingests,
  recordingIngests,
  recordingsConfig,
  recordingsOverview,
  sources,
  stubLive,
} from './admin-live-stubs';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';

// The recordings on the pages the administration had before (concept 28 stage 5, 15 sections
// 3.1, 3.12 and 3.17; UI parts of AK-L-201, AK-L-212, AK-L-222, AK-L-223 and AK-L-226; rule 8):
// LA-01 with numbers and attention, LA-12 with recordings only as a number from 2 on, the tile
// «Private Aufnahme» of LA-21, «Aufnahmen» and the quota of an account and an invitation (LA-22)
// and the warning before an update while recordings run (LA-27). Never a title, a channel at an
// account or an account at a recording (DR-17, RD-06). Stubs typed against the contract.

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

/** A secret title that must never show in the administration. */
const TITLE = 'Testsendung Alpha';

test('LA-01: recordings as numbers, their location and the byte budget in «Braucht Aufmerksamkeit» @keyboard', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (path === '/overview') return recordingsOverview({ health: 'low' });
    if (path === '/ingests') return recordingIngests;
    if (path === '/config')
      return {
        ...recordingsConfig,
        recordings: { ...recordingsConfig.recordings, maxConcurrent: 4 },
      };
    return undefined;
  });
  await page.goto('/admin/live');
  const strip = page.getByRole('group', { name: 'Live-TV in Zahlen' });
  await expect(strip).toContainText('Aufnahmen2 laufen');
  await expect(strip).toContainText('23 geplant · Fast voll');
  const card = page.getByRole('region', { name: 'Aufnahmen', exact: true });
  await expect(card).toContainText('Laufen jetzt2');
  await expect(card).toContainText('Geplant23');
  // The limit of the administration, not a peak of the day (review N10).
  await expect(card).toContainText('Grenze gleichzeitig4');
  await expect(card).toContainText('SpeicherortFast voll');
  // «Ressourcen»: the bar of the recordings on their location (15 3.1 point 7, review M5), under a
  // heading of its own apart from the write queues.
  const resources = page.getByRole('region', { name: 'Ressourcen', exact: true });
  await expect(resources.getByText('Speicherorte', { exact: true })).toBeVisible();
  await expect(resources.getByRole('meter', { name: 'Aufnahmen' })).toHaveAttribute(
    'aria-valuetext',
    /1[.,]2\sTB von höchstens 4\sTB/,
  );
  await expect(page.getByText(/Der Speicherort «Aufnahmen» ist seit .* fast voll\./)).toBeVisible();
  await expect(
    page.getByText(/fasst das Byte-Budget nicht die Mindestteile aller laufenden Aufnahmen/),
  ).toBeVisible();
  await expect(page.getByRole('region', { name: 'Ressourcen' })).toContainText(
    /Schreibpuffer der Aufnahmen\s*48\sMB/,
  );
  await expect(page.getByRole('main')).not.toContainText(TITLE);

  // Keyboard: the card's link leads to «Aufnahmen und Speicher».
  const open = card.getByRole('link', { name: 'Aufnahmen und Speicher' });
  await resetFocus(page);
  await tabTo(page, open, 80);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/storage$/);
  await expect(
    page.getByRole('heading', { level: 1, name: 'Aufnahmen und Speicher' }),
  ).toBeVisible();
});

test('LA-01: without a location «Aufnahmen» the tile and the entry say so (Z-3)', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (path === '/overview') return recordingsOverview({ notSetUp: true });
    if (path === '/ingests') return ingests;
    if (path === '/config') return recordingsConfig;
    return undefined;
  });
  await page.goto('/admin/live');
  await expect(page.getByRole('group', { name: 'Live-TV in Zahlen' })).toContainText(
    'Speicherort nicht eingerichtet',
  );
  await expect(
    page.getByText(
      'Für Aufnahmen ist kein Speicherort eingerichtet. Bis du einen Ordner wählst, startet keine Aufnahme.',
    ),
  ).toBeVisible();
});

test('LA-12: recordings only as a number from 2 on, never with an account @keyboard', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (path === '/ingests') return recordingIngests;
    if (path === '/config') return recordingsConfig;
    if (method === 'POST' && path === '/ingests/1/stop') return 204;
    return undefined;
  });
  await page.goto('/admin/live/streams');
  await expect(page.getByRole('group', { name: 'Empfang in Zahlen' })).toContainText('Aufnahmen3');
  const table = page.getByRole('table');
  await expect(table.getByRole('columnheader', { name: 'Aufnahmen' })).toBeVisible();
  const two = table.getByRole('row', { name: /Testkanal Eins/ });
  await expect(two).toContainText('Zuschauer, Aufnahme');
  await expect(two.getByRole('cell').nth(5)).toHaveText('2');
  const one = table.getByRole('row', { name: /Testkanal Info/ });
  await expect(one).toContainText('laufen');
  await expect(page.getByRole('main')).not.toContainText(TITLE);

  // «Beenden» by keyboard says that running recordings get a gap.
  const stop = two.getByRole('button', { name: 'Empfang von 1 Testkanal Eins beenden' });
  await resetFocus(page);
  await tabTo(page, stop, 80);
  await page.keyboard.press('Enter');
  const ask = page.getByRole('alertdialog');
  await expect(ask).toContainText('Laufende Aufnahmen bekommen eine Lücke.');
  await page.keyboard.press('Escape');
  await expect(ask).toBeHidden();
  await expectFocusOn(page, stop);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-21: the playback of a recording is «Private Aufnahme» without title @keyboard', async ({
  page,
}) => {
  await page.route('**/api/v1/admin/streams', (route) =>
    route.fulfill({
      json: [
        {
          id: '01JS0000000000000000000010',
          accountEmail: 'familie@example.test',
          profileName: 'Anna',
          device: { id: 'dev-1', name: 'Wohnzimmer-TV' },
          itemId: '',
          itemTitle: TITLE,
          mediaFileId: '',
          mode: 'transcode',
          hardware: true,
          quality: '720p',
          startedAt: new Date().toISOString(),
          lastActivityAt: new Date().toISOString(),
          kind: 'live_recording',
          source: 'file',
        },
      ] satisfies Schemas['AdminStream'][],
    }),
  );
  await page.route('**/api/v1/admin/radio/relays', (route) =>
    route.fulfill({
      json: {
        relays: [],
        load: {
          relays: 0,
          maxRelays: 10,
          bufferBytes: 0,
          budgetBytes: 0,
          uploadKbps: 0,
          bufferMode: 'tmpfs',
        },
      },
    }),
  );
  await page.goto('/admin/streams');
  const tile = page.getByRole('article', { name: 'Anna: Private Aufnahme' });
  await expect(tile).toContainText('Aufnahme');
  await expect(tile).toContainText('Wohnzimmer-TV');
  await expect(tile).toContainText('Umwandlung, 720p');
  await expect(tile).toContainText('Titel, Sender und Zeit siehst du nicht.');
  // The line of the progress says what runs, not a bare «–» (review N8).
  await expect(tile).toContainText('Spielt eine Aufnahme ab');
  await expect(page.getByRole('main')).not.toContainText(TITLE);
  const stop = tile.getByRole('button', { name: 'Stream von Anna beenden' });
  await resetFocus(page);
  await tabTo(page, stop, 60);
  await page.keyboard.press('Enter');
  const ask = page.getByRole('alertdialog', { name: 'Stream von Anna beenden?' });
  await expect(ask).toContainText('Die Wiedergabe der privaten Aufnahme stoppt');
  await expect(ask).not.toContainText(TITLE);
  await page.keyboard.press('Escape');
  await expectFocusOn(page, stop);
});

/** The real accounts with one more account that records, as a server of stage 5 lists it. */
async function withRecordingAccount(page: Page, patched: unknown[]) {
  await page.route('**/api/v1/admin/accounts', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const response = await route.fetch();
    const list = (await response.json()) as Schemas['AdminAccount'][];
    const family = {
      id: 9001,
      email: 'familie@example.test',
      role: 'user',
      isOwner: false,
      maxRating: 18,
      allLibraries: true,
      libraryIds: [],
      profiles: [{ id: 9101, name: 'Anna', maxRating: 18, isPrimary: true }],
      createdAt: '2026-11-01T10:00:00Z',
      limits: {},
      channels: [],
      live: {
        tv: true,
        timeshift: false,
        recordings: true,
        quotaBytes: 200_000_000_000,
        usedBytes: 142_000_000_000,
        recordingsCount: 31,
        overQuota: false,
      },
    } satisfies Schemas['AdminAccount'];
    await route.fulfill({ response, json: [...list, family] });
  });
  await page.route('**/api/v1/admin/accounts/9001', async (route) => {
    patched.push(route.request().postDataJSON());
    await route.fulfill({ status: 204 });
  });
}

test('LA-22: «Aufnahmen» and the quota of an account, a lower quota deletes nothing @keyboard', async ({
  page,
}) => {
  const patched: unknown[] = [];
  await withRecordingAccount(page, patched);
  await stubLive(page, (method, path) => (path === '/config' ? recordingsConfig : undefined));
  await page.goto('/admin/accounts');
  const toggle = page.getByRole('button', { name: 'familie@example.test', exact: true });
  await resetFocus(page);
  await tabTo(page, toggle, 80);
  await page.keyboard.press('Enter');
  const fold = page.getByRole('button', { name: 'Live-TV', exact: true });
  await expect(fold).toHaveAccessibleDescription(/^an · Aufnahmen an \(200\sGB\) · Timeshift aus$/);
  await tabTo(page, fold, 40);
  await page.keyboard.press('Enter');
  const tv = page.getByRole('switch', { name: 'Live-TV' });
  const recordings = page.getByRole('switch', { name: 'Aufnahmen' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, tv);
  await page.keyboard.press('Tab');
  await expectFocusOn(page, recordings);
  await expect(recordings).toBeChecked();
  const quota = page.getByRole('textbox', { name: 'Kontingent für Aufnahmen in GB' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, quota);
  await expect(quota).toHaveValue('200');
  // A field for a few digits, not the width of the form (review N7).
  expect((await quota.boundingBox())!.width).toBeLessThanOrEqual(16 * 16);
  await expect(page.getByText(/^Aufnahmen: 142\sGB von 200\sGB · 31 Aufnahmen$/)).toBeVisible();
  await quota.fill('50');
  await expect(
    page.getByText(/^Belegt sind 142\sGB\. Neue Aufnahmen werden abgelehnt/),
  ).toBeVisible();
  await tabTo(page, page.getByRole('button', { name: 'Zugriff speichern' }), 20);
  await page.keyboard.press('Enter');
  // The access goes with its form; of the live block only the quota changed.
  await expect
    .poll(() => (patched[0] as { live?: unknown } | undefined)?.live)
    .toEqual({ quotaBytes: 50_000_000_000 });
  await expect(page.getByRole('main')).not.toContainText(TITLE);
});

test('LA-22: an invitation carries «Aufnahmen» and its quota @keyboard', async ({ page }) => {
  let sent: unknown;
  await page.route('**/api/v1/admin/invitations', async (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    sent = route.request().postDataJSON();
    await route.fulfill({
      status: 409,
      contentType: 'application/problem+json',
      json: { type: 'about:blank', title: 'stub', status: 409, code: 'restart_pending' },
    });
  });
  await stubLive(page, (method, path) => (path === '/config' ? recordingsConfig : undefined));
  await page.goto('/admin/accounts');
  await page
    .getByRole('button', { name: /Konto einladen/ })
    .first()
    .click();
  const dialog = page.getByRole('dialog');
  const fold = dialog.getByRole('button', { name: 'Live-TV' });
  await fold.focus();
  await page.keyboard.press('Enter');
  const liveSwitch = dialog.getByRole('switch', { name: 'Live-TV' });
  const recordings = dialog.getByRole('switch', { name: 'Aufnahmen' });
  // Off for a new account, and locked without «Live-TV» but focusable with its reason (LS-21).
  await expect(recordings).not.toBeChecked();
  await expect(recordings).toHaveAttribute('aria-disabled', 'true');
  await expect(dialog).toContainText('Aufnahmen brauchen «Live-TV».');
  await page.keyboard.press('Tab');
  await expectFocusOn(page, liveSwitch);
  await page.keyboard.press('Space');
  await page.keyboard.press('Tab');
  await expectFocusOn(page, recordings);
  await page.keyboard.press('Space');
  await expect(recordings).toBeChecked();
  const quota = dialog.getByRole('textbox', { name: 'Kontingent für Aufnahmen in GB' });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, quota);
  await expect(quota).toHaveValue('');
  await expect(quota).toHaveAccessibleDescription(/Standard-Kontingent von 20\sGB/);
  await quota.fill('30');
  await expect(fold).toHaveAccessibleDescription(/^an · Aufnahmen an \(30\sGB\) · Timeshift aus$/);
  await tabTo(page, dialog.getByRole('button', { name: 'Einladung erstellen' }), 10);
  await page.keyboard.press('Enter');
  await expect
    .poll(() => (sent as { live?: unknown } | undefined)?.live)
    .toEqual({ tv: true, timeshift: false, recordings: true, quotaBytes: 30_000_000_000 });
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
});

test('LA-27: the update warns while recordings run or start within 15 minutes @keyboard', async ({
  page,
}) => {
  await page.route('**/api/v1/admin/dashboard', async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as { update: Record<string, unknown> };
    body.update = {
      ...body.update,
      available: true,
      development: false,
      latestVersion: '99.0.0',
      updaterConfigured: true,
      updaterAvailable: true,
    };
    await route.fulfill({ response, json: body });
  });
  await stubLive(page, (method, path) =>
    path === '/overview' ? recordingsOverview({ running: 2, startingWithin15Min: 1 }) : undefined,
  );
  const installs: string[] = [];
  await page.route('**/api/v1/admin/update/install**', async (route) => {
    installs.push(new URL(route.request().url()).search);
    // The numbers changed since: the server refuses once and names them.
    if (installs.length === 1) {
      await route.fulfill({
        status: 409,
        contentType: 'application/problem+json',
        json: {
          type: 'about:blank',
          title: 'conflict',
          status: 409,
          code: 'live_recordings_running',
          extensions: { running: 3, startingWithin15Min: 0 },
        },
      });
      return;
    }
    await route.fulfill({
      status: 409,
      contentType: 'application/problem+json',
      json: { type: 'about:blank', title: 'stub', status: 409, code: 'restart_pending' },
    });
  });
  await page.goto('/admin/server');
  const install = page.getByRole('button', { name: 'Update auf 99.0.0 installieren' });
  await resetFocus(page);
  await tabTo(page, install, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('alertdialog', { name: 'Update auf 99.0.0 installieren?' });
  await expect(dialog).toContainText(
    '2 Aufnahmen laufen, 1 beginnt in den nächsten 15 Minuten. Ein Update unterbricht sie (Lücke von etwa einer Minute).',
  );
  // «Später» changes nothing.
  await dialog.getByRole('button', { name: 'Später' }).press('Enter');
  await expect(dialog).toHaveCount(0);
  expect(installs).toEqual([]);
  await expectFocusOn(page, install);
  // «Trotzdem aktualisieren» confirms the recordings (`confirmLiveRecordings`).
  await page.keyboard.press('Enter');
  await dialog.getByRole('button', { name: 'Trotzdem aktualisieren' }).press('Enter');
  await expect.poll(() => installs).toEqual(['?confirmLiveRecordings=true']);
  await expect(page.getByText('Nicht aktualisiert: Inzwischen laufen Aufnahmen')).toBeVisible();
  await expect(
    page.getByText(/^3 Aufnahmen laufen\. Ein Update unterbricht sie/).first(),
  ).toBeVisible();
  await expect(page.getByRole('main')).not.toContainText(TITLE);
});

// 11 12, 15 LA-06 (T-29): hiding a channel on which only a recording runs asks first and names the
// recording that goes on to its end; a single recording at a channel comes as `recordingsActive`
// only (SM-45). Nothing ends without «Sofort beenden».
test('LA-06: hiding a channel names the running recording @keyboard', async ({ page }) => {
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/channels') {
      const offset = Number(url.searchParams.get('offset') ?? 0);
      return {
        items: [1].slice(offset).map(channelRow),
        total: 1,
        offset,
        counts: { active: 1, total: 1, byStatus: {} },
      };
    }
    if (method === 'GET' && path === '/channels/1')
      return { ...channel(1), running: { viewers: 0, recordingsActive: true } };
    if (method === 'PATCH' && path === '/channels/1') return { ...channel(1), enabled: false };
    return undefined;
  });
  await page.goto('/admin/live/channels');
  const toggle = page
    .getByRole('table', { name: 'Sender von Live-TV' })
    .getByRole('switch', { name: 'Testkanal 1 aktiv' });
  await toggle.focus();
  await page.keyboard.press('Space');
  const ask = page.getByRole('alertdialog', { name: 'Testkanal 1 ausblenden?' });
  await expect(ask).toContainText(
    'Ausblenden ist kein Sicherheitsmittel. 1 Aufnahme läuft bis zu ihrem Ende weiter.',
  );
  await expect(ask).not.toContainText(TITLE);
  expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
  await page.keyboard.press('Escape');
  await expect(ask).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

// 11 12, 15 LA-02: the question before removing a source names its running recordings as a number
// beside the viewers.
test('LA-02: removing a source names the running recordings @keyboard', async ({ page }) => {
  const list = [
    { ...sources[0], running: { viewers: 1, recordings: 2, recordingsActive: true } },
    ...sources.slice(1),
  ];
  await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/sources') return list;
    if (method === 'GET' && path.startsWith('/sources/') && path.endsWith('/imports')) return [];
    return undefined;
  });
  await page.goto('/admin/live/sources');
  const menu = page.getByRole('button', { name: 'Weitere Aktionen für Kabel Beispiel' });
  await menu.focus();
  await page.keyboard.press('Enter');
  await page.getByRole('menuitem', { name: 'Entfernen' }).press('Enter');
  const dialog = page.getByRole('alertdialog', { name: 'Quelle «Kabel Beispiel» entfernen?' });
  await expect(dialog).toContainText('Gerade läuft 1 Zuschauer über diese Quelle.');
  await expect(dialog).toContainText(
    'Gerade laufen 2 Aufnahmen über diese Quelle. Sie bekommen eine Lücke und wechseln, wenn möglich, zu einer anderen Quelle des Senders.',
  );
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

// Stage 6 (contract 1.53.0, 15 LA-06, LA-14 and LA-23): the recording rules of the profiles reach
// the administration as a number only. LA-06 counts them under «Nutzung» and in the question before
// deleting a channel; LA-14 shows how far ahead appointments are planned (display only); LA-23
// names the job that plans them. Never a title or a profile (DR-17).

/** The list and the editor of channel 1 as `answer` gives it at the time of the request. */
async function channelEditor(page: Page, answer: () => ReturnType<typeof channelWithRules>) {
  return stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/channels') {
      const offset = Number(url.searchParams.get('offset') ?? 0);
      return {
        items: [{ ...channelRow(1), status: answer().status }].slice(offset),
        total: 1,
        offset,
        counts: { active: 1, total: 1, byStatus: {} },
      };
    }
    if (method === 'GET' && path === '/channels/1') return answer();
    if (method === 'DELETE' && path === '/channels/1') return 204;
    return undefined;
  });
}

test('LA-06: «Nutzung» and the question before deleting count the recording rules @keyboard', async ({
  page,
}) => {
  const calls = await channelEditor(page, () => channelWithRules(1, 2));
  await page.goto('/admin/live/channels?edit=1');
  const dialog = page.getByRole('dialog', { name: 'Testkanal 1' });
  const usage = dialog.getByRole('button', { name: /^Nutzung/ });
  await expect(usage).toHaveAccessibleDescription('3 Favoriten · 2 Aufnahmeregeln');
  await expect(usage).toHaveAttribute('aria-expanded', 'false');
  await usage.focus();
  await page.keyboard.press('Enter');
  await expect(usage).toHaveAttribute('aria-expanded', 'true');
  await expect(dialog).toContainText(
    'Aufnahmeregeln sind die Serien und wiederkehrenden Aufnahmen der Profile auf diesem Sender. Du siehst nur Zahlen, nie einen Titel oder ein Profil.',
  );

  // «Sender löschen» by keyboard: the question names favourites and rules, Escape deletes nothing.
  const remove = dialog.getByRole('button', { name: 'Sender löschen' });
  await tabTo(page, remove, 20);
  await page.keyboard.press('Enter');
  const ask = page.getByRole('alertdialog', { name: 'Sender «Testkanal 1» löschen?' });
  await expect(ask).toContainText(
    '3 Profile haben ihn als Favoriten; die Favoriten gehen verloren. 2 Aufnahmeregeln nehmen auf diesem Sender auf; sie planen danach keine Termine mehr. Geplante Aufnahmen auf diesem Sender werden abgesagt, und die Profile bekommen eine Meldung. Fertige Aufnahmen bleiben erhalten.',
  );
  await expect(ask).not.toContainText(TITLE);
  await page.keyboard.press('Escape');
  await expect(ask).toHaveCount(0);
  await expectFocusOn(page, remove);
  expect(calls.some((call) => call.method === 'DELETE')).toBe(false);

  // «Sender löschen» again and confirmed: one DELETE.
  await page.keyboard.press('Enter');
  await ask.getByRole('button', { name: 'Sender löschen' }).press('Enter');
  await expect.poll(() => calls.filter((call) => call.method === 'DELETE').length).toBe(1);
  await expect(page.getByText('«Testkanal 1» ist gelöscht.')).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-06: one rule in the singular, a server of 1.52.0 without a number of rules', async ({
  page,
}) => {
  let answer = channelWithRules(1, 1);
  await channelEditor(page, () => answer);
  await page.goto('/admin/live/channels?edit=1');
  const dialog = page.getByRole('dialog', { name: 'Testkanal 1' });
  await expect(dialog.getByRole('button', { name: /^Nutzung/ })).toHaveAccessibleDescription(
    '3 Favoriten · 1 Aufnahmeregel',
  );
  await dialog.getByRole('button', { name: 'Sender löschen' }).click();
  await expect(page.getByRole('alertdialog')).toContainText(
    '1 Aufnahmeregel nimmt auf diesem Sender auf; sie plant danach keine Termine mehr.',
  );

  // A server of 1.52.0 sends no number of rules: neither «Nutzung» nor the question names any.
  answer = channelWithRules(1);
  await page.goto('/admin/live/channels?edit=1');
  await expect(dialog.getByRole('button', { name: /^Nutzung/ })).toHaveAccessibleDescription(
    '3 Favoriten',
  );
  await dialog.getByRole('button', { name: 'Sender löschen' }).click();
  const ask = page.getByRole('alertdialog');
  await expect(ask).toContainText('3 Profile haben ihn als Favoriten');
  await expect(ask).not.toContainText('Aufnahmeregel');
});

test('LA-14: «Termine im Voraus planen» is shown only, its link leads to the EPG sources @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/config') return recordingsConfig;
    if (method === 'GET' && path === '/overview') return recordingsOverview();
    return undefined;
  });
  await page.goto('/admin/live/storage');
  await expect(page.getByText('Termine im Voraus planen', { exact: true })).toBeVisible();
  // Series as far as the programme data reach (7 days from the EPG settings), recurring 14 days.
  await expect(
    page.getByText('Serien: so weit wie die Programmdaten (7 Tage) · wiederkehrend: 14 Tage', {
      exact: true,
    }),
  ).toBeVisible();
  await expect(
    page.getByText(
      'Nur Anzeige. Je Regel stehen höchstens 50 Termine im Plan; weitere folgen, wenn frühere vorbei sind.',
    ),
  ).toBeVisible();
  // Nothing to choose: no field of its own, only the link to where the days are set.
  // The line stands before «Höchstzahl gleichzeitiger Aufnahmen» as in 15 3.14 (review N1).
  const link = page.getByRole('link', { name: 'Ändern unter EPG' });
  const limit = page.getByRole('combobox', { name: 'Höchstzahl gleichzeitiger Aufnahmen' });
  const warmup = page.getByRole('textbox', { name: 'Aufwärmzeit in Sekunden' });
  await resetFocus(page);
  await tabTo(page, warmup, 80);
  await page.keyboard.press('Tab');
  await expectFocusOn(page, link);
  await page.keyboard.press('Tab');
  await expectFocusOn(page, limit);
  await link.focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/epg\?tab=sources$/);
  expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-23: the job livetv.dvr.expand with name, description and trigger @keyboard', async ({
  page,
}) => {
  const TYPE = 'livetv.dvr.expand';
  const NAME = 'Termine aus Serien und wiederkehrenden Regeln berechnen';
  await page.route('**/api/v1/admin/job-types', async (route) => {
    const response = await route.fetch();
    const json = (await response.json()) as { types: Record<string, unknown>[] };
    const base = json.types[0] ?? {};
    const types = json.types.filter((info) => info.type !== TYPE);
    await route.fulfill({
      response,
      json: {
        ...json,
        types: [
          ...types,
          { ...base, type: TYPE, group: 'livetv', trigger: 'schedule', paused: false, known: true },
        ],
      },
    });
  });
  await page.goto('/admin/jobs');
  const tab = page.getByRole('tab', { name: /^Live-TV/ });
  await resetFocus(page);
  await tabTo(page, page.getByRole('tab', { selected: true }), 60);
  for (let presses = 0; presses < 8; presses += 1) {
    if ((await tab.getAttribute('aria-selected')) === 'true') break;
    await page.keyboard.press('ArrowRight');
  }
  await expect(tab).toHaveAttribute('aria-selected', 'true');
  const DESCRIPTION =
    'Plant die Termine der Serien und wiederkehrenden Aufnahmen aller Profile: Neue Ausstrahlungen kommen dazu, entfallene und ausgelassene gehen weg, höchstens 50 Termine je Regel. Laufende Aufnahmen bleiben unberührt.';
  const row = page.getByRole('row', { name: new RegExp(`^${NAME}`) });
  await expect(row.getByRole('cell').first()).toHaveText(DESCRIPTION);
  const toggle = page.getByRole('button', { name: NAME, exact: true });
  await tabTo(page, toggle, 30);
  await page.keyboard.press('Enter');
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText(TYPE, { exact: true })).toBeVisible();
  await expect(
    page.getByText('Zeitplan täglich und nach jedem Abgleich mit neuen Programmdaten'),
  ).toBeVisible();
  await expect(page.getByRole('main')).not.toContainText(TITLE);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});
