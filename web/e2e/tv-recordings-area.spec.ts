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
  addListFile,
  minutesFromNow,
  mockProgrammeData,
  removeSources,
  type E2EProgramme,
} from './livetv';

// «Fernsehen» with recordings (concept 32, 14.2 and 14.5; package 6 step B2) by keyboard (rule 8).
// The e2e server has no recording folder, so the recordings' answers come from page.route (as the
// programme data do): a folder that is `ok`, one running recording, one that waits, one finished.
// The line «E2E Eins» runs a programme; «E2E Zwei» is being recorded by the account. On /tv:
// → from a line reaches the star and a second → the button «Aufnehmen» (E-M4), which has no Tab
// stop of its own (W6 `#web/tabfolge`); Enter opens «Sendung aufnehmen», the arrows choose inside,
// Escape closes and the focus returns; «Aufnehmen» orders the recording. The skip link «Zu den
// Aufnahmen» jumps over the list into the area. «Aufnahme beenden» asks first, with «Abbrechen» as
// the default. From «Alle Aufnahmen» Backspace returns to the page. Visible focus, no focus trap.

const SOURCE = 'E2E Aufnahmebereich';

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

/** The recordings of the account as the server would answer them; returns the orders sent. */
async function mockRecordings(page: Page) {
  const orders: unknown[] = [];
  const views: Record<string, unknown[]> = {
    running: [
      recording('e2e-run', {
        state: 'recording',
        kind: 'instant',
        channelName: 'E2E Zwei',
        programme: { title: 'E2E Doku', start: minutesFromNow(-15), end: minutesFromNow(30) },
        start: minutesFromNow(-15),
        end: minutesFromNow(30),
        windowStart: minutesFromNow(-15),
        windowEnd: minutesFromNow(35),
        startedAt: minutesFromNow(-15),
      }),
    ],
    upcoming: [
      recording('e2e-wait', {
        state: 'waiting',
        waitReason: 'no_slot',
        programme: { title: 'E2E Quiz', start: minutesFromNow(-2), end: minutesFromNow(40) },
        start: minutesFromNow(-2),
        windowStart: minutesFromNow(-7),
      }),
    ],
    library: [
      recording('e2e-done', {
        programme: { title: 'E2E Krimi', start: minutesFromNow(-200), end: minutesFromNow(-110) },
      }),
    ],
  };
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
    (url) => url.pathname === '/api/v1/live/recordings/rules',
    (route) => route.fulfill({ json: { items: [] } }),
  );
  await page.route(
    (url) => url.pathname === '/api/v1/live/recordings',
    async (route) => {
      const request = route.request();
      if (request.method() === 'POST') {
        orders.push(request.postDataJSON());
        await route.fulfill({
          status: 201,
          json: recording('e2e-new', {
            state: 'recording',
            kind: 'instant',
            programme: {
              title: 'E2E Abendnachrichten',
              start: minutesFromNow(-10),
              end: minutesFromNow(20),
            },
          }),
        });
        return;
      }
      const items = views[new URL(request.url()).searchParams.get('view') ?? ''] ?? [];
      await route.fulfill({ json: { items, total: items.length } });
    },
  );
  return orders;
}

test('the recordings of «Fernsehen» by keyboard: the button after the star, the dialog, the skip link @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const news: E2EProgramme = {
      title: 'E2E Abendnachrichten',
      start: minutesFromNow(-10),
      end: minutesFromNow(20),
    };
    const recorded: E2EProgramme = {
      title: 'E2E Doku',
      start: minutesFromNow(-15),
      end: minutesFromNow(30),
      recording: { id: 'e2e-run', state: 'recording', canEdit: true },
    };
    await mockProgrammeData(page, {
      extras: { 'E2E Eins': { now: news }, 'E2E Zwei': { now: recorded } },
    });
    const orders = await mockRecordings(page);

    await page.goto('/tv');
    const area = page.getByRole('complementary', { name: 'Aufnahmen' });
    await expect(area).toBeVisible();
    await expect(area.getByRole('article', { name: 'E2E Doku' })).toBeVisible();
    await expect(area.getByText('Wartet auf einen freien Platz beim Anbieter.')).toBeVisible();
    const eins = page.getByRole('link', { name: /E2E Eins/ }).first();
    const zwei = page.getByRole('link', { name: /E2E Zwei/ }).first();
    await expect(zwei.getByText('Aufnahme läuft')).toBeVisible();

    // → from the line reaches the star, a second → «Aufnehmen»; → stays, ← goes back.
    await resetFocus(page);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, eins);
    const star = page.getByRole('button', { name: /E2E Eins/ }).first();
    const record = page.getByRole('button', { name: 'E2E Eins aufnehmen' });
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, star);
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, record);
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, record);
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, star);
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, eins);

    // Tab stops at the line and the star only (W6): the next Tab after the star is the next line.
    await page.keyboard.press('Tab');
    await expectFocusOn(page, star);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, zwei);

    // Enter on «Aufnehmen» opens the dialog; the arrows choose, Escape closes, the focus returns.
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, eins);
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, record);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Sendung aufnehmen' });
    await expect(dialog).toBeVisible();
    const once = dialog.getByRole('radio', { name: /Nur diese Sendung/ });
    const series = dialog.getByRole('radio', { name: /Serie aufnehmen/ });
    await expect(once).toBeFocused();
    await expectVisibleFocus(page);
    await page.keyboard.press('ArrowDown');
    await expect(series).toBeChecked();
    await page.keyboard.press('ArrowUp');
    await expect(once).toBeChecked();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, record);

    // Again, and «Aufnehmen» orders the instant recording; the page says so.
    await page.keyboard.press('Enter');
    await expect(dialog).toBeVisible();
    await tabTo(page, dialog.getByRole('button', { name: 'Aufnehmen' }), 6);
    await page.keyboard.press('Enter');
    await expect(page.getByText('«E2E Abendnachrichten» wird aufgenommen.')).toBeVisible();
    expect(orders).toEqual([
      { channelId: expect.any(Number), instant: true, programmeStart: expect.any(String) },
    ]);

    // «Aufnahme beenden» on the recorded line asks first; «Abbrechen» is the default.
    // The focus came back to «Aufnehmen» of «E2E Eins»; ← twice to its line, ↓ to the next.
    await expectFocusOn(page, record);
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, eins);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, zwei);
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    const stop = page.getByRole('button', { name: 'Aufnahme beenden: E2E Zwei' });
    await expectFocusOn(page, stop);
    await page.keyboard.press('Enter');
    const ask = page.getByRole('alertdialog', { name: 'Aufnahme beenden?' });
    await expect(ask).toBeVisible();
    await expect(ask.getByRole('button', { name: 'Abbrechen' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(ask).toHaveCount(0);
    await expectFocusOn(page, stop);

    // The skip link before the list jumps into the area; Tab goes on in the area.
    await resetFocus(page);
    const skip = page.getByRole('link', { name: 'Zu den Aufnahmen' });
    await tabTo(page, skip);
    await page.keyboard.press('Enter');
    await expect(area).toBeFocused();
    await page.keyboard.press('Tab');
    await expectFocusOn(page, area.getByRole('link', { name: 'Alle Aufnahmen' }));

    // Back: Enter opens «Aufnahmen», Backspace there returns to «Fernsehen» with its area.
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL((url) => url.pathname === '/tv/recordings');
    // The page is loaded on demand: its back keys listen once it stands.
    await expect(page.getByRole('heading', { level: 1, name: 'Aufnahmen' })).toBeVisible();
    await expect(page.getByRole('group', { name: 'Bereiche der Aufnahmen' })).toBeVisible();
    await resetFocus(page);
    await page.keyboard.press('Backspace');
    await expect(page).toHaveURL((url) => url.pathname === '/tv');
    await expect(area).toBeVisible();
    await page.keyboard.press('ArrowDown');
    await expectVisibleFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});
