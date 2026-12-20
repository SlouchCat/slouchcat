import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, expectVisibleFocus, resetFocus } from './keyboard';
import { addListFile, minutesFromNow, removeSources } from './livetv';

// «Aufnahmen» with its content (concept 32, 14.4; package 6 step B4) by keyboard (rule 8). The
// e2e server has no recording folder, so the recordings' answers come from page.route: a folder
// that is `ok`, two finished recordings, a planned and a waiting one, a running one and a rule.
// «Fertig»: ↓ from the tabs reaches the filters, ↓ again the search; typing narrows the address.
// «Geplant»: the menu «…» of a row opens «Geplante Aufnahme», Escape returns the focus, «Planung
// entfernen» cancels and the focus goes to the neighbour. «Serienregeln»: «Serienregel löschen»
// asks with «Abbrechen» first. Backspace returns to «Fernsehen». Visible focus, no focus trap.

const SOURCE = 'E2E Aufnahmen Inhalt';

// The answers come from page.route; requests through the service worker would pass it by.
test.use({ serviceWorkers: 'block' });

const GIB = 2 ** 30;

function recording(id: string, patch: Record<string, unknown>) {
  return {
    id,
    kind: 'single',
    state: 'completed',
    channelName: 'E2E Eins',
    start: minutesFromNow(-120),
    end: minutesFromNow(-60),
    windowStart: minutesFromNow(-125),
    windowEnd: minutesFromNow(-55),
    sizeBytes: GIB,
    missingSeconds: 0,
    seams: 0,
    notRunHere: false,
    canEdit: true,
    ...patch,
  };
}

/** The recordings of the account as the server would answer them; returns the changes sent. */
async function mockRecordings(page: Page) {
  const changes: string[] = [];
  const views: Record<string, unknown[]> = {
    library: [
      recording('e2e-done', {
        programme: { title: 'E2E Krimi', start: minutesFromNow(-200), end: minutesFromNow(-110) },
      }),
    ],
    running: [],
    upcoming: [
      recording('e2e-wait', {
        state: 'waiting',
        waitReason: 'no_slot',
        programme: { title: 'E2E Quiz', start: minutesFromNow(-2), end: minutesFromNow(40) },
        start: minutesFromNow(-2),
        end: minutesFromNow(40),
        windowStart: minutesFromNow(-7),
        windowEnd: minutesFromNow(45),
      }),
      recording('e2e-plan', {
        state: 'planned',
        programme: { title: 'E2E Film', start: minutesFromNow(60), end: minutesFromNow(150) },
        start: minutesFromNow(60),
        end: minutesFromNow(150),
        windowStart: minutesFromNow(55),
        windowEnd: minutesFromNow(155),
      }),
    ],
  };
  const rules = [
    {
      id: 'e2e-rule',
      channelName: 'E2E Eins',
      title: 'E2E Serie',
      createdAt: minutesFromNow(-1440),
      canEdit: true,
      notRunHere: false,
      channelMissing: false,
      limitReached: false,
      resting: false,
      recordings: 2,
    },
  ];
  await page.route(
    (url) => url.pathname === '/api/v1/live/recordings/storage',
    (route) =>
      route.fulfill({
        json: {
          usedBytes: 12 * GIB,
          quotaBytes: 50 * GIB,
          availableBytes: 38 * GIB,
          level: 'ok',
          state: 'ok',
        },
      }),
  );
  await page.route(
    (url) => url.pathname.startsWith('/api/v1/live/recordings/rules'),
    (route) => route.fulfill({ json: { items: rules } }),
  );
  await page.route(
    (url) => /^\/api\/v1\/live\/recordings\/[^/]+\/stop$/.test(url.pathname),
    async (route) => {
      const id = /recordings\/([^/]+)\/stop/.exec(route.request().url())?.[1] ?? '';
      changes.push(`stop ${id}`);
      views.upcoming = (views.upcoming ?? []).filter(
        (entry) => (entry as { id: string }).id !== id,
      );
      await route.fulfill({ status: 204 });
    },
  );
  await page.route(
    (url) => url.pathname === '/api/v1/live/recordings',
    async (route) => {
      const items = views[new URL(route.request().url()).searchParams.get('view') ?? ''] ?? [];
      await route.fulfill({ json: { items, total: items.length } });
    },
  );
  return changes;
}

test('the content of «Aufnahmen» by keyboard: filters, search, «Geplante Aufnahme», rules @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const changes = await mockRecordings(page);

    await page.goto('/tv/recordings');
    const main = page.getByRole('main');
    await expect(main.getByRole('navigation', { name: 'Pfad' })).toBeVisible();
    await expect(main.getByRole('meter', { name: 'Speicher des Kontos' })).toBeVisible();
    await expect(main.getByRole('link', { name: /^E2E Krimi, / })).toBeVisible();
    const tabs = page.getByRole('group', { name: 'Bereiche der Aufnahmen' });
    const finished = tabs.getByRole('button', { name: /^Fertig/ });
    const planned = tabs.getByRole('button', { name: /^Geplant/ });
    const rulesTab = tabs.getByRole('button', { name: /^Serienregeln/ });
    const all = page.getByRole('button', { name: 'Alle', exact: true });
    const search = page.getByRole('searchbox', { name: 'Aufnahmen suchen' });

    // ↓ from the head reaches the tabs, then the filters, then the search; → moves in the filters.
    await resetFocus(page);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, main.getByRole('link', { name: 'Fernsehen' }));
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, main.getByRole('link', { name: 'Programmführer' }));
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, finished);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, all);
    await expectVisibleFocus(page);
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, page.getByRole('button', { name: 'Filme', exact: true }));
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\?media=movie$/);
    // Tab goes on to the search; typing puts the search into the address after a moment.
    await page.keyboard.press('Tab');
    await page.keyboard.press('Tab');
    await page.keyboard.press('Tab');
    await expectFocusOn(page, search);
    await page.keyboard.type('Kr');
    await expect(page).toHaveURL(/\/tv\/recordings\?media=movie&q=Kr$/);

    // «Geplant»: the waiting row first; its menu «…» opens «Wartende Aufnahme».
    await planned.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\?view=upcoming$/);
    const quizMenu = page.getByRole('button', { name: 'Optionen: E2E Quiz' });
    const filmMenu = page.getByRole('button', { name: 'Optionen: E2E Film' });
    await expect(quizMenu).toBeVisible();
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, quizMenu);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, filmMenu);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Geplante Aufnahme' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole('button', { name: 'Schliessen' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, filmMenu);

    // «Planung entfernen» cancels without a further question; the focus goes to the neighbour.
    await page.keyboard.press('Enter');
    await expect(dialog).toBeVisible();
    // Between «Schliessen» and «Planung entfernen» stands «Aufnahme öffnen» (B5).
    await page.keyboard.press('Tab');
    await expect(dialog.getByRole('link', { name: 'Aufnahme öffnen' })).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(dialog.getByRole('button', { name: 'Planung entfernen' })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByText('Planung entfernt.', { exact: true })).toBeVisible();
    expect(changes).toEqual(['stop e2e-plan']);
    await expect(filmMenu).toHaveCount(0);
    await expectFocusOn(page, quizMenu);

    // «Serienregeln»: «Serienregel löschen» asks with «Abbrechen» first; Escape returns.
    await rulesTab.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\?view=rules$/);
    const remove = page.getByRole('button', { name: 'Serienregel löschen: E2E Serie' });
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, remove);
    await page.keyboard.press('Enter');
    const ask = page.getByRole('alertdialog', { name: 'Serienregel löschen?' });
    await expect(ask.getByRole('button', { name: 'Abbrechen' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(ask).toHaveCount(0);
    await expectFocusOn(page, remove);
    await expectNoFocusTrap(page);

    // Backspace returns to «Fernsehen».
    await resetFocus(page);
    await page.keyboard.press('Backspace');
    await expect(page).toHaveURL(/\/tv(\?.*)?$/);
  } finally {
    await removeSources(owner);
  }
});
