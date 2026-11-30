import { expect, test } from './fixtures';
import { adminArea, adminEntry, areaTab } from './admin';
import { config, containmentUnavailable, ingests, overview, stubLive } from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// LA-01 (concept 28, 15 section 3.1; AK-L-201, AK-L-225): the live TV overview with its numbers
// counted from the stubs, the containment's state with its reason (E-28-04 (b)), «Braucht
// Aufmerksamkeit», the receivers and the resources; without a source only «Live-TV einrichten».
// Rule 8: Tab, Enter, arrow keys, browser back, visible focus, no focus trap. The live services
// are not wired to the e2e server yet (P10a): the admin operations are Playwright routes.

test.use({ serviceWorkers: 'block' });

test('overview: a missing containment alone limits the state, it is not «Bereit»', async ({
  page,
}) => {
  const healthy = overview({ containment: containmentUnavailable });
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/overview') {
      return { ...healthy, counts: { ...healthy.counts, disturbed: 0 }, attention: [] };
    }
    if (path === '/ingests') return ingests;
    if (path === '/config') return config;
    return undefined;
  });
  await page.goto('/admin/live');
  const strip = page.getByRole('group', { name: 'Live-TV in Zahlen' });
  await expect(strip).toContainText('Eingeschränkt');
  await expect(strip).not.toContainText('Bereit');
});

test('overview: numbers, missing containment, attention and the way to a new source @keyboard', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/overview') return overview({ containment: containmentUnavailable });
    if (path === '/ingests') return ingests;
    if (path === '/config') return config;
    return undefined;
  });
  await page.goto('/admin/live');
  const heading = page.getByRole('heading', { level: 1, name: 'Live-TV' });
  await expect(heading).toBeVisible();

  // The area stands in the sidebar while its page is open, with its pages as tabs (LA-25).
  await expect(adminArea(page, 'Live-TV')).toHaveAttribute('aria-expanded', 'true');
  await expect(adminEntry(page, 'Quellen')).toBeVisible();
  await expect(areaTab(page, 'Diagnose')).toBeVisible();

  // The numbers as the stubs count them: 398 active of 412, 3 receivers of 8, 7 viewers.
  const strip = page.getByRole('group', { name: 'Live-TV in Zahlen' });
  await expect(strip).toContainText('Eingeschränkt');
  await expect(strip).toContainText('398 aktiv');
  await expect(strip).toContainText('3 von 8');
  await expect(strip).toContainText('7');
  await expect(strip).toContainText('2 Umwandlungen');
  // E-28-04 (b): the missing containment with its reason and consequence, never hidden.
  await expect(strip).toContainText('Eindämmung nicht verfügbar');
  const notice = page.getByText('Eindämmung nicht verfügbar: Umwandlung für Live-TV aus');
  await expect(notice).toBeVisible();
  await expect(page.getByText(/Landlock nicht an\. Live-TV läuft nur im Original/)).toBeVisible();

  // «Braucht Aufmerksamkeit»: the error first, each with its way on.
  const attention = page.getByRole('list', { name: 'Braucht Aufmerksamkeit' });
  await expect(attention.getByRole('listitem')).toHaveCount(2);
  await expect(attention.getByRole('listitem').first()).toContainText(
    /Testkanal Info ist seit .* nicht erreichbar\./,
  );
  await expect(attention.getByRole('listitem').nth(1)).toContainText(
    'Import «Beispielanbieter Xtream» fehlgeschlagen: Server nicht erreichbar (Zeitüberschreitung).',
  );
  await expect(attention.getByRole('link', { name: 'Diagnose öffnen' })).toHaveAttribute(
    'href',
    '/admin/live/diagnostics?channel=15',
  );
  // The receivers with their viewers; no account at recordings.
  const receivers = page.getByRole('list', { name: 'Aktive Eingänge' });
  await expect(receivers.getByRole('listitem').first()).toContainText('1 Testkanal Eins');
  await expect(receivers.getByRole('listitem').first()).toContainText('2 Zuschauer');
  // Resources: what the server cannot read shows «–» with the reason (E-28-19 (A)).
  await expect(page.getByText('– (nicht verfügbar auf diesem System)')).toBeVisible();

  // Keyboard: Tab reaches «Quelle hinzufügen» with a ring; Enter opens step 1 of the form.
  await resetFocus(page);
  const add = page.getByRole('link', { name: 'Quelle hinzufügen' }).first();
  await tabTo(page, add, 40);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/sources\/new$/);
  await expect(
    page.getByRole('heading', { level: 2, name: /Schritt 1 von 6 · Art/ }),
  ).toBeVisible();
  // Back returns to the overview.
  await page.goBack();
  await expect(heading).toBeVisible();

  // The responsibility panel is folded; Enter on its toggle opens it, its text is there.
  const toggle = page.getByRole('button', { name: /Verantwortung für Quellen/ });
  await toggle.focus();
  await expectVisibleFocus(page);
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await page.keyboard.press('Enter');
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText(/Slouchcat prüft keine Nutzungsrechte/)).toBeVisible();

  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('without a source only «Live-TV einrichten» with its steps @keyboard', async ({ page }) => {
  await stubLive(page, (method, path) => {
    if (path === '/overview') return overview({ hasSource: false });
    if (path === '/ingests') return [];
    if (path === '/config') return config;
    return undefined;
  });
  await page.goto('/admin/live');
  await expect(page.getByRole('heading', { level: 1, name: 'Live-TV' })).toBeVisible();
  const setup = page.getByRole('region', { name: 'Live-TV einrichten' });
  await expect(setup.getByRole('link')).toHaveText([
    'Quelle hinzufügen',
    'Sender prüfen',
    // Programme data are a step since stage 2 (15 section 3.1, item 2).
    'Programmdaten hinzufügen',
    'Konten freischalten',
  ]);
  // No numbers without a source, no attention card.
  await expect(page.getByRole('group', { name: 'Live-TV in Zahlen' })).toHaveCount(0);
  await expect(page.getByRole('list', { name: 'Braucht Aufmerksamkeit' })).toHaveCount(0);

  // The overview of the administration has only the entry «Live-TV einrichten» (E-28-15 (C)).
  await page.goto('/admin');
  const quick = page.getByRole('region', { name: 'Direkt zu deinen Aufgaben' });
  const entry = quick.getByRole('link', { name: /Live-TV einrichten/ });
  await expect(entry).toHaveAttribute('href', '/admin/live');
  // The sidebar has no area «Live-TV» before a source exists.
  await expect(adminArea(page, 'Live-TV')).toHaveCount(0);
  await entry.focus();
  await expectFocusOn(page, entry);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/admin\/live$/);
  await expect(setup).toBeVisible();
});
