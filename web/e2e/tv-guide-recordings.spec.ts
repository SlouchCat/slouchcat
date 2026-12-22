import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, expectVisibleFocus, tabTo } from './keyboard';
import {
  addListFile,
  minutesFromNow,
  mockProgrammeData,
  removeSources,
  type E2EProgramme,
} from './livetv';

// The programme guide with recordings (concept 32, 14.3, E-M1; package 6 step B3) by keyboard
// (rule 8). The e2e server has no recording folder, so the recordings' answers come from page.route
// (as the programme data do): a folder that is `ok`. «E2E Eins» runs a programme and has one ahead;
// on «E2E Zwei» the account records the running programme of a series rule. A cell marks its
// recording in words; Enter opens the choice at the cell with «Schauen» focused, the arrows move in
// it, Escape and Backspace close only the choice (the guide stays), the focus returns to the cell.
// «Aufnehmen» of a future programme opens «Aufnahme programmieren»; `r` opens it at once.
// «Serienregel öffnen» leads to the rules of «Aufnahmen», Backspace back. Tab leaves the grid in
// one stop. Visible focus, no focus trap.

const SOURCE = 'E2E Programmführer Aufnahmen';

// The answers come from page.route; requests through the service worker would pass it by.
test.use({ serviceWorkers: 'block' });

const GIB = 2 ** 30;

/** The recordings of the account as the server would answer them; returns the orders sent. */
async function mockRecordings(page: Page, film: E2EProgramme) {
  const orders: unknown[] = [];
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
          json: {
            id: 'e2e-new',
            kind: 'single',
            state: 'planned',
            channelName: 'E2E Eins',
            programme: film,
            start: film.start,
            end: film.end,
            windowStart: film.start,
            windowEnd: film.end,
            sizeBytes: 0,
            missingSeconds: 0,
            seams: 0,
            notRunHere: false,
            canEdit: true,
          },
        });
        return;
      }
      await route.fulfill({ json: { items: [], total: 0 } });
    },
  );
  return orders;
}

test('the choice at a cell of the guide by keyboard: watch, plan, `r`, the series rule @keyboard', async ({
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
    const film: E2EProgramme = {
      title: 'E2E Spielfilm',
      start: minutesFromNow(20),
      end: minutesFromNow(110),
    };
    const doku: E2EProgramme = {
      title: 'E2E Doku',
      start: minutesFromNow(-15),
      end: minutesFromNow(30),
      recording: { id: 'e2e-run', state: 'recording', canEdit: true },
      seriesRule: { id: 'e2e-rule', canEdit: true },
    };
    await mockProgrammeData(page, {
      extras: { 'E2E Eins': { now: news, next: film }, 'E2E Zwei': { now: doku } },
      programmes: { 'E2E Eins': [news, film], 'E2E Zwei': [doku] },
    });
    const orders = await mockRecordings(page, film);

    await page.goto('/tv?view=guide');
    const grid = page.getByRole('grid', { name: 'Programmführer' });
    const cell = (name: RegExp) => grid.getByRole('gridcell', { name });
    await expectFocusOn(page, cell(/^E2E Abendnachrichten, /));
    await expect(cell(/^E2E Doku, .*, Läuft, Serie$/)).toBeVisible();
    await expect(page.getByRole('list', { name: 'Kennzeichen der Aufnahmen' })).toBeVisible();
    await expect(page.getByText('Sendung wählen, um zu schauen oder aufzunehmen.')).toBeVisible();

    // Enter opens the choice at the cell: «Schauen» focused, ↓ moves; Escape closes only it.
    await page.keyboard.press('ArrowRight');
    const filmCell = cell(/^E2E Spielfilm, /);
    await expectFocusOn(page, filmCell);
    await page.keyboard.press('Enter');
    const menu = page.getByRole('menu', { name: 'Auswahl: E2E Spielfilm' });
    await expect(menu).toBeVisible();
    await expect(menu.getByRole('menuitem', { name: /^Schauen/ })).toBeFocused();
    await expectVisibleFocus(page);
    await page.keyboard.press('ArrowDown');
    await expect(menu.getByRole('menuitem', { name: /^Aufnehmen/ })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(menu).toHaveCount(0);
    await expect(page).toHaveURL(/\/tv\?view=guide$/);
    await expectFocusOn(page, filmCell);

    // Backspace in the choice does not close the guide either; Tab closes the choice.
    await page.keyboard.press('Enter');
    await expect(menu).toBeVisible();
    await page.keyboard.press('Backspace');
    await expect(page).toHaveURL(/\/tv\?view=guide$/);
    await page.keyboard.press('Tab');
    await expect(menu).toHaveCount(0);
    await expectFocusOn(page, filmCell);

    // «Aufnehmen» of the future programme: «Aufnahme programmieren», one order with its start.
    await page.keyboard.press('Enter');
    await expect(menu).toBeVisible();
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    const plan = page.getByRole('dialog', { name: 'Aufnahme programmieren' });
    await expect(plan).toBeVisible();
    await expect(plan.getByRole('radio', { name: /Nur diese Sendung/ })).toBeFocused();
    await tabTo(page, plan.getByRole('button', { name: 'Programmieren' }), 6);
    await page.keyboard.press('Enter');
    await expect(page.getByText('«E2E Spielfilm» ist programmiert.')).toBeVisible();
    expect(orders).toEqual([{ channelId: expect.any(Number), programmeStart: film.start }]);
    await expectFocusOn(page, filmCell);

    // `r` on the running programme opens «Sendung aufnehmen» at once; Escape back to the cell.
    await page.keyboard.press('ArrowLeft');
    const newsCell = cell(/^E2E Abendnachrichten, /);
    await expectFocusOn(page, newsCell);
    await page.keyboard.press('r');
    const instant = page.getByRole('dialog', { name: 'Sendung aufnehmen' });
    await expect(instant).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(instant).toHaveCount(0);
    await expect(page).toHaveURL(/\/tv\?view=guide$/);
    await expectFocusOn(page, newsCell);

    // Behind the last programme there is nothing to order: no «Aufnehmen», and `r` says so (C-1).
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    const restCell = cell(/^E2E Eins: Keine Programmdaten$/);
    await expectFocusOn(page, restCell);
    await page.keyboard.press('Enter');
    const restMenu = page.getByRole('menu', { name: 'Auswahl: E2E Eins' });
    await expect(restMenu.getByRole('menuitem')).toHaveText([/^Schauen/]);
    await page.keyboard.press('Escape');
    await expectFocusOn(page, restCell);
    await page.keyboard.press('r');
    await expect(page.locator('[aria-live]').getByText('Keine Programmdaten')).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    expect(orders).toHaveLength(1);
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, newsCell);

    // The recorded programme: open, stop, the series rule; End and Enter open the rules.
    await page.keyboard.press('ArrowDown');
    const dokuCell = cell(/^E2E Doku, /);
    await expectFocusOn(page, dokuCell);
    await page.keyboard.press('Enter');
    const dokuMenu = page.getByRole('menu', { name: 'Auswahl: E2E Doku' });
    await expect(dokuMenu.getByRole('menuitem')).toHaveText([
      /^Schauen/,
      /^Aufnahme öffnen/,
      /^Aufnahme beenden/,
      /^Serienregel öffnen/,
    ]);
    await page.keyboard.press('End');
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\?view=rules$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Aufnahmen' })).toBeVisible();
    await page.keyboard.press('Backspace');
    await expect(page).toHaveURL(/\/tv\?view=guide$/);

    // Tab leaves the grid in one stop; Shift+Tab before it reaches the day bar and the group
    // choice, one stop each, then «Senderliste»; no trap.
    await expectFocusOn(page, cell(/^E2E Abendnachrichten, /));
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(
      page,
      page.getByRole('group', { name: 'Tag' }).getByRole('button', { name: 'Heute' }),
    );
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(
      page,
      page.getByRole('group', { name: 'Gruppen' }).getByRole('button', { name: 'Alle' }),
    );
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, page.getByRole('link', { name: 'Senderliste' }));
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, page.getByRole('main').getByRole('link', { name: 'Aufnahmen' }));
    for (let index = 0; index < 4; index += 1) await page.keyboard.press('Tab');
    await expectFocusOn(page, cell(/^E2E Abendnachrichten, /));
    await expectNoFocusTrap(page);

    // Escape on a cell still closes the guide.
    await cell(/^E2E Abendnachrichten, /).focus();
    await page.keyboard.press('Escape');
    await expect(page).toHaveURL(/\/tv$/);
  } finally {
    await removeSources(owner);
  }
});

// W-5 of the design review: on a phone the first click on a cell that stands partly outside the
// scroller opens its choice (the focus by pointer does not scroll it away from under the pointer),
// and the open cell says so (`aria-expanded`).
test('the first click on a cell half outside opens its choice at 390 px', async ({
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
    const film: E2EProgramme = {
      title: 'E2E Spielfilm',
      subtitle: 'Teil eins der langen Nacht',
      description:
        'Eine lange Beschreibung, die auf einem Telefon über mehrere Zeilen läuft und den Kasten über dem Raster wachsen lässt, sobald die Zelle den Fokus bekommt.',
      start: minutesFromNow(20),
      end: minutesFromNow(110),
    };
    // Details that make the box above the grid grow when the cell takes the focus.
    const late: E2EProgramme = {
      title: 'E2E Spätfilm',
      subtitle: 'Teil zwei der langen Nacht',
      description:
        'Eine lange Beschreibung, die auf einem Telefon über mehrere Zeilen läuft und den Kasten über dem Raster wachsen lässt, sobald die Zelle den Fokus bekommt.',
      start: minutesFromNow(110),
      end: minutesFromNow(200),
    };
    await mockProgrammeData(page, {
      extras: { 'E2E Eins': { now: news, next: film } },
      programmes: { 'E2E Eins': [news, film, late] },
    });
    await mockRecordings(page, film);
    await page.setViewportSize({ width: 390, height: 844 });

    await page.goto('/tv?view=guide');
    const grid = page.getByRole('grid', { name: 'Programmführer' });
    await expect(grid.getByRole('gridcell', { name: /^E2E Abendnachrichten, / })).toBeFocused();
    const scroller = page.locator('[class*="guideScroller"]');
    const box = await scroller.boundingBox();
    // The first cell of the row that reaches past the right edge of the scroller.
    let target = null;
    for (const name of [/^E2E Spielfilm, /, /^E2E Spätfilm, /]) {
      const cellBox = await grid.getByRole('gridcell', { name }).boundingBox();
      if (
        box &&
        cellBox &&
        cellBox.x < box.x + box.width &&
        cellBox.x + cellBox.width > box.x + box.width
      ) {
        target = {
          name,
          x: (cellBox.x + box.x + box.width) / 2,
          y: cellBox.y + cellBox.height / 2,
        };
        break;
      }
    }
    expect(target).not.toBeNull();
    if (!target) return;
    const before = await scroller.evaluate((element) => element.scrollLeft);
    await page.mouse.click(target.x, target.y);
    const menu = page.getByRole('menu');
    await expect(menu).toBeVisible();
    expect(await scroller.evaluate((element) => element.scrollLeft)).toBe(before);
    await expect(grid.getByRole('gridcell', { name: target.name })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    await page.keyboard.press('Escape');
    await expect(menu).toHaveCount(0);
    await expect(grid.getByRole('gridcell', { name: target.name })).toHaveAttribute(
      'aria-expanded',
      'false',
    );
  } finally {
    await removeSources(owner);
  }
});
