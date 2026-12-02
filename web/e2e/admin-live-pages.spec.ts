import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import { adminArea, adminEntry } from './admin';
import { config, overview, stubLive } from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// The existing administration pages with live TV (concept 28, 15 section 3.17; AK-L-221,
// AK-L-222, AK-L-223, AK-L-224, AK-L-225, AK-L-227): the card «Live-TV» and the live cases on the
// overview, the area in the sidebar once a source exists, a live viewer on «Streams», the switch
// «Live-TV» of an invitation (off for a new account), the group «Live-TV» of the jobs, «Live-TV»
// in «Meine Medien» and the backup's note. The server's answers are taken as they are and only
// get the live parts the services do not deliver yet (P10a).

test.use({ serviceWorkers: 'block' });

const live = { ingests: 3, viewers: 4, disturbed: 1, containment: { state: 'available' } };

/** The real dashboard with a live tile, as a server with a source answers (DashboardLive). */
async function withLiveDashboard(page: Page) {
  await page.route('**/api/v1/admin/dashboard', async (route) => {
    const response = await route.fetch();
    const json = (await response.json()) as Record<string, unknown>;
    await route.fulfill({ response, json: { ...json, live } });
  });
}

test('overview with live TV: card, cases and the area with its pill @keyboard', async ({
  page,
}) => {
  await withLiveDashboard(page);
  await stubLive(page, (method, path) => (path === '/overview' ? overview() : undefined));
  await page.goto('/admin');
  await expect(page.getByRole('link', { name: 'Live-TV öffnen' })).toHaveAttribute(
    'href',
    '/admin/live',
  );
  await expect(page.getByText('Eingeschränkt', { exact: true })).toBeVisible();
  // The live cases join «Braucht Aufmerksamkeit».
  await expect(page.getByText(/Testkanal Info ist seit .* nicht erreichbar\./)).toBeVisible();
  // The area stands in the sidebar with the number of disturbed channels (LA-25).
  const area = adminArea(page, 'Live-TV');
  await expect(area).toBeVisible();
  await expect(area).toHaveAccessibleName(/Live-TV, 1 Sender gestört/);
  await area.focus();
  await page.keyboard.press('Enter');
  await expect(area).toHaveAttribute('aria-expanded', 'true');
  const diagnosis = adminEntry(page, 'Diagnose');
  await expect(diagnosis).toHaveAccessibleName(/Diagnose, 1 Sender gestört/);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('a live viewer on «Streams» with the group «Live-TV» @keyboard', async ({ page }) => {
  await page.route('**/api/v1/admin/streams', (route) =>
    route.fulfill({
      json: [
        {
          id: '01JS0000000000000000000009',
          accountEmail: 'owner@example.test',
          profileName: 'Anna',
          device: { id: 'dev-1', name: 'Wohnzimmer-TV' },
          itemId: 'ls-1',
          itemTitle: 'Testkanal Zwei',
          mediaFileId: 'ls-1',
          mode: 'direct',
          hardware: false,
          startedAt: new Date().toISOString(),
          lastActivityAt: new Date().toISOString(),
          kind: 'live',
          source: 'feed',
          liveChannel: { id: 2, name: 'Testkanal Zwei', number: 2 },
        },
      ],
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
  const tile = page.getByRole('article', { name: 'Anna: 2 Testkanal Zwei' });
  await expect(tile).toContainText('Live-TV');
  await expect(tile).toContainText('Wohnzimmer-TV');
  await expect(tile).toContainText('Live');
  const toolbar = page.getByRole('toolbar', { name: 'Nach Art filtern' });
  const liveFilter = toolbar.getByRole('button', { name: /^Live-TV/ });
  await expect(liveFilter).toHaveText('Live-TV 1');
  await resetFocus(page);
  await tabTo(page, toolbar.getByRole('button', { name: /^Alle/ }), 60);
  for (let step = 0; step < 5; step += 1) await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, liveFilter);
  await page.keyboard.press('Enter');
  await expect(liveFilter).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Tab');
  await expectFocusOn(page, tile.getByRole('button', { name: 'Stream von Anna beenden' }));
});

test('an invitation carries «Live-TV» and «Timeshift», off for a new account @keyboard', async ({
  page,
}) => {
  // The settings of a server before stage 5 (no recordings), so the switches are the two of it.
  await stubLive(page, (method, path) => (path === '/config' ? config : undefined));
  // The body of the invitation only; nothing is created on the e2e server.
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
  await page.goto('/admin/accounts');
  await page
    .getByRole('button', { name: /Konto einladen/ })
    .first()
    .click();
  const dialog = page.getByRole('dialog');
  // The block is folded with its summary (LA-22).
  const fold = dialog.getByRole('button', { name: 'Live-TV' });
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await expect(fold).toHaveAccessibleDescription('aus');
  await fold.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const liveSwitch = dialog.getByRole('switch', { name: 'Live-TV' });
  const timeshift = dialog.getByRole('switch', { name: 'Timeshift' });
  await expect(liveSwitch).not.toBeChecked();
  await expect(dialog).toContainText('Live-TV kennt keine Altersprüfung.');
  // «Timeshift» is locked without «Live-TV» (DR-22): Tab goes from the switch past it.
  await expect(timeshift).toBeDisabled();
  await expect(dialog).toContainText('Timeshift braucht «Live-TV».');
  await page.keyboard.press('Tab');
  await expectFocusOn(page, liveSwitch);
  await page.keyboard.press('Space');
  await expect(liveSwitch).toBeChecked();
  await expect(timeshift).toBeEnabled();
  await expect(timeshift).not.toBeChecked();
  await page.keyboard.press('Tab');
  await expectFocusOn(page, timeshift);
  await page.keyboard.press('Space');
  await expect(timeshift).toBeChecked();
  await expect(fold).toHaveAccessibleDescription('an · Timeshift an');
  await page.keyboard.press('Tab');
  await expectFocusOn(page, dialog.getByRole('button', { name: 'Einladung erstellen' }));
  await page.keyboard.press('Enter');
  await expect.poll(() => sent).toMatchObject({ live: { tv: true, timeshift: true } });
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
});

test('jobs, «Meine Medien» and the backup with live TV @keyboard', async ({ page }) => {
  await withLiveDashboard(page);
  await page.route('**/api/v1/admin/job-types', async (route) => {
    const response = await route.fetch();
    const json = (await response.json()) as { types: Record<string, unknown>[] };
    const base = json.types[0] ?? {};
    // Since stage 2 also the job types of the programme data and the reminders (LA-23).
    const types = [
      'livetv.sources.refresh',
      'livetv.logo.fetch',
      'livetv.epg.poll',
      'livetv.epg.import',
      'livetv.epg.reconcile',
      'livetv.reminder.fire',
      // Stage 5: the retention and the removal of the files of deleted recordings (LA-23).
      'livetv.dvr.retention',
      'livetv.dvr.purge',
    ].map((type) => ({
      ...base,
      type,
      group: 'livetv',
      trigger: 'manual',
      paused: false,
      known: true,
    }));
    await route.fulfill({ response, json: { ...json, types: [...json.types, ...types] } });
  });
  await page.goto('/admin/jobs');
  const tab = page.getByRole('tab', { name: /^Live-TV/ });
  await tab.click();
  await expect(
    page.getByText(
      'Pausieren hält Importe, Prüfungen, Erinnerungen, das Planen der Aufnahmeregeln und das Löschen nach Frist an, nie den Empfang und nie eine Aufnahme.',
    ),
  ).toBeVisible();
  const jobs = page.getByRole('table', { name: 'Jobs der Gruppe Live-TV' });
  await expect(jobs).toContainText('Senderliste aktualisieren');
  for (const name of [
    'Programmdaten nach Zeitplan',
    'Programmdaten laden',
    'Erinnerungen und Aufnahmen an Programmänderungen anpassen',
    'Erinnerung zustellen',
    'Aufbewahrungsfristen der Aufnahmen anwenden',
    'Dateien gelöschter Aufnahmen entfernen',
  ])
    await expect(jobs).toContainText(name);

  await page.route('**/api/v1/admin/my-media', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const response = await route.fetch();
    const json = (await response.json()) as { key: string; count: number }[];
    // The entry with the count of a server with 412 channels (the e2e server has none).
    const rest = json.filter((entry) => entry.key !== 'livetv');
    await route.fulfill({
      response,
      json: [
        ...rest,
        {
          id: 'livetv',
          key: 'livetv',
          position: rest.length,
          hideSidebar: false,
          hideHome: false,
          count: 412,
        },
      ],
    });
  });
  await page.goto('/admin/my-media');
  const row = page.getByRole('row', { name: /Live-TV/ });
  await expect(row).toContainText('412 Sender');
  await expect(row.getByRole('checkbox').first()).toBeVisible();

  await page.goto('/admin/backup');
  const note = page.getByRole('button', { name: /Live-TV in der Sicherung/ });
  await expect(note).toHaveAttribute('aria-expanded', 'false');
  await note.focus();
  await page.keyboard.press('Enter');
  await expect(
    page.getByText(
      'Aufnahmen und Puffer sind nicht Teil der Sicherung. Gesichert werden Quellen, Sender, Zuordnungen und Planungen.',
    ),
  ).toBeVisible();
  // Stage 5: the appointments stay after a restore, recordings without files say so (AK-L-227).
  await expect(
    page.getByText(
      'Nach einer Wiederherstellung bleiben die geplanten Aufnahmen. Aufnahmen, deren Dateien fehlen, stehen bei ihrem Profil als «Dateien fehlen».',
    ),
  ).toBeVisible();
  // Stage 2: the programme data are a file of their own (LA-28, E-28-24 (a)).
  await expect(
    page.getByText(
      'Programmdaten liegen in einer eigenen Datei und werden nach einer Wiederherstellung neu geladen.',
    ),
  ).toBeVisible();
});
