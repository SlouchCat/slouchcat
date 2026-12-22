import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { addListFile, minutesFromNow, removeSources } from './livetv';

// The page of a recording and of a series (concept 32, 14.4; package 6 step B5) by keyboard
// (rule 8). The e2e server has no recording folder, so the answers come from page.route.
// «Fertig»: a card is one link; Enter opens the page of the recording with the focus on «Zurück».
// ↓ reaches «Löschen»; it asks with «Abbrechen» first, Escape returns the focus; «Endgültig
// löschen» deletes and leaves the focus on «Zu den Aufnahmen». The series page: the menu «…» of
// an episode opens with Enter, Escape returns the focus, an episode's link opens its page.
// «Metadaten korrigieren» (B6) opens with the focus in its search, ↑ and ↓ move among the hits,
// Escape returns the focus. Backspace goes back. Visible focus, no focus trap.

const SOURCE = 'E2E Aufnahme Einzelheiten';
const KEY = 'e2e-series-key';

// The answers come from page.route; requests through the service worker would pass it by.
test.use({ serviceWorkers: 'block' });

const GIB = 2 ** 30;

function recording(
  id: string,
  patch: Record<string, unknown>,
): Record<string, unknown> & { id: string } {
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

const episode = (id: string, number: number) =>
  recording(id, {
    kind: 'series',
    seriesKey: KEY,
    start: minutesFromNow(-3000 + number * 100),
    end: minutesFromNow(-2950 + number * 100),
    programme: {
      title: 'E2E Serie',
      subtitle: `Teil ${number}`,
      season: 1,
      episode: number,
      start: minutesFromNow(-3000 + number * 100),
      end: minutesFromNow(-2950 + number * 100),
    },
  });

/** The recordings of the account as the server would answer them; returns the deletions. */
async function mockRecordings(page: Page) {
  const deleted: string[] = [];
  const items = [
    recording('e2e-done', {
      programme: { title: 'E2E Krimi', start: minutesFromNow(-200), end: minutesFromNow(-110) },
    }),
    episode('e2e-ep1', 1),
    episode('e2e-ep2', 2),
    recording('e2e-long', {
      start: minutesFromNow(-400),
      end: minutesFromNow(-340),
      programme: {
        title: 'E2E Donaudampfschifffahrtsgesellschaftskapitänsmützenabzeichensammlung',
        start: minutesFromNow(-400),
        end: minutesFromNow(-340),
      },
    }),
    // A word of 81 letters in the title of the match and one of 61 in the channel's name (QA of
    // B8/B9, Teil 3).
    recording('e2e-long-match', {
      channelName: 'Donaudampfschifffahrtsgesellschaftskapitaensmuetzenabteilung',
      start: minutesFromNow(-500),
      end: minutesFromNow(-440),
      programme: { title: 'E2E Krimi', start: minutesFromNow(-500), end: minutesFromNow(-440) },
      metadata: {
        match: 'auto',
        media: 'movie',
        tmdbId: 11,
        title: 'Donaudampfschifffahrtsgesellschaftskapitaensmuetzenabteilungsleiterstellvertreter',
        originalTitle: 'The Long Evening',
        overview: 'Ein Film über einen langen Abend.',
        year: 2019,
        genres: ['Krimi', 'Drama'],
        images: ['poster', 'backdrop'],
      },
    }),
  ];
  const alive = () => items.filter((entry) => !deleted.includes(entry.id));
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
    (route) => route.fulfill({ json: { items: [] } }),
  );
  await page.route(
    // One recording: not «storage» and «rules», whose routes stand above.
    (url) =>
      /^\/api\/v1\/live\/recordings\/[^/]+$/.test(url.pathname) &&
      !/\/(storage|rules)$/.test(url.pathname),
    async (route) => {
      const id = /recordings\/([^/?]+)/.exec(route.request().url())?.[1] ?? '';
      const found = alive().find((entry) => entry.id === id);
      if (route.request().method() === 'DELETE') {
        deleted.push(id);
        await route.fulfill({ status: 204 });
      } else if (found) {
        await route.fulfill({ json: found });
      } else {
        await route.fulfill({
          status: 404,
          json: { type: 'about:blank', title: 'not_found', status: 404, code: 'not_found' },
        });
      }
    },
  );
  await page.route(
    (url) => /^\/api\/v1\/live\/recordings\/[^/]+\/match\/search$/.test(url.pathname),
    (route) =>
      route.fulfill({
        json: { items: [{ media: 'show', tmdbId: 5, title: 'E2E Serie', year: 2020 }] },
      }),
  );
  await page.route(
    (url) => url.pathname === '/api/v1/live/recordings',
    async (route) => {
      const params = new URL(route.request().url()).searchParams;
      const series = params.get('series');
      let list: unknown[] = [];
      if (params.get('view') === 'library') {
        list = series
          ? alive().filter((entry) => entry.seriesKey === series)
          : alive().filter((entry) => entry.seriesKey === undefined);
      }
      await route.fulfill({ json: { items: list, total: list.length } });
    },
  );
  return deleted;
}

test('the page of a recording and of a series by keyboard: open, delete, episode menu @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    const deleted = await mockRecordings(page);

    // «Fertig»: the card is one link; Enter opens the page of the recording.
    await page.goto('/tv/recordings');
    const card = page.getByRole('link', { name: /^E2E Krimi, Abgeschlossen, / });
    await expect(card).toBeVisible();
    await tabTo(page, card);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\/e2e-done$/);
    await expect(page.getByRole('heading', { level: 1, name: 'E2E Krimi' })).toBeVisible();
    const back = page.getByRole('button', { name: 'Zurück' });
    await expectFocusOn(page, back);
    await expectVisibleFocus(page);

    // ↓ reaches «Löschen»; the question has «Abbrechen» first, Escape returns the focus.
    // ↓ reaches «Abspielen» (B7), → «Zuordnung korrigieren» (B6), → «Löschen».
    const remove = page.getByRole('button', { name: 'Löschen' });
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, page.getByRole('link', { name: 'Abspielen' }));
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, page.getByRole('button', { name: 'Zuordnung korrigieren' }));
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, remove);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    const ask = page.getByRole('alertdialog', { name: 'Aufnahme löschen?' });
    await expect(ask.getByRole('button', { name: 'Abbrechen' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(ask).toHaveCount(0);
    await expectFocusOn(page, remove);
    await expectNoFocusTrap(page);

    // «Endgültig löschen»: the page says so and leaves the focus on the way back.
    await remove.focus();
    await page.keyboard.press('Enter');
    await page.keyboard.press('Tab');
    await expect(ask.getByRole('button', { name: 'Endgültig löschen' })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByText('Aufnahme gelöscht.', { exact: true })).toBeVisible();
    expect(deleted).toEqual(['e2e-done']);
    await expectFocusOn(page, page.getByRole('link', { name: 'Zu den Aufnahmen' }));
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings$/);

    // The series page: the menu «…» of an episode opens with Enter; Escape returns the focus.
    await page.goto(`/tv/recordings/series/${KEY}`);
    await expect(page.getByRole('heading', { level: 1, name: 'E2E Serie' })).toBeVisible();
    // A fresh load sets no focus: Tab from the top reaches the round back arrow.
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Zurück' }));
    const firstLink = page.getByRole('link', { name: /^E01 · Teil 1 / });
    const firstMenu = page.getByRole('button', { name: 'Optionen: E01 · Teil 1' });
    // ↓ reaches «Abspielen: E01» in the head (W-2 of the design review), ↓ again the first episode.
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, page.getByRole('link', { name: 'Abspielen: E01', exact: true }));
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, firstLink);
    // → reaches the episode's «Abspielen» (B7), then its menu «…».
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, page.getByRole('link', { name: 'Abspielen: E01 · Teil 1' }));
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, firstMenu);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    const menu = page.getByRole('menu', { name: 'Optionen: E01 · Teil 1' });
    await expect(menu.getByRole('menuitem', { name: 'Abspielen' })).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(menu.getByRole('menuitem', { name: /Zuordnung korrigieren/ })).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(menu.getByRole('menuitem', { name: /Löschen/ })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(menu).toHaveCount(0);
    await expectFocusOn(page, firstMenu);
    await expectNoFocusTrap(page);

    // The link of an episode opens its page; Backspace goes back to the series.
    await firstLink.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\/e2e-ep1$/);
    await expect(page.getByRole('link', { name: 'Alle Folgen der Serie' })).toBeVisible();

    // «Zuordnung korrigieren» (B6): the search field takes the focus, ↓ moves among the hits,
    // Escape closes and returns the focus to the button.
    const correct = page.getByRole('button', { name: 'Zuordnung korrigieren' });
    await tabTo(page, correct);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Metadaten korrigieren' });
    await expect(dialog.getByRole('textbox', { name: 'Suchbegriff' })).toBeFocused();
    const hit = dialog.getByRole('radio', { name: /^E2E Serie/ });
    await expect(hit).toBeVisible();
    await tabTo(page, dialog.getByRole('radio', { name: /Programmdaten behalten/ }));
    await page.keyboard.press('ArrowUp');
    await expect(hit).toBeFocused();
    await expect(hit).toBeChecked();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, correct);
    await expectNoFocusTrap(page);

    await resetFocus(page);
    await page.keyboard.press('Backspace');
    await expect(page).toHaveURL(new RegExp(`/tv/recordings/series/${KEY}$`));
    // Back on the series, the focus is on the episode it was left from (hint 1).
    await expectFocusOn(page, firstLink);
    await expectVisibleFocus(page);
  } finally {
    await removeSources(owner);
  }
});

test('a very long word in the title of a recording wraps inside a phone (A14)', async ({
  page,
}) => {
  await mockRecordings(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/tv/recordings/e2e-long');
  const title = page.getByRole('heading', { level: 1 });
  await expect(title).toContainText('Donaudampfschifffahrts');
  const box = await title.evaluate((element) => {
    const rect = element.getBoundingClientRect();
    return {
      right: rect.right,
      scroll: element.scrollWidth - element.clientWidth,
      page: document.documentElement.scrollWidth - window.innerWidth,
    };
  });
  expect(box.right).toBeLessThanOrEqual(390);
  expect(box.scroll).toBeLessThanOrEqual(0);
  expect(box.page).toBeLessThanOrEqual(0);

  // A longer word in the title of the match and a long channel name (QA of B8/B9, Teil 3): the
  // page does not get wider, and no text runs out of its box (where the box itself stays inside
  // the window, only the text overflows).
  await page.goto('/tv/recordings/e2e-long-match');
  await expect(page.getByRole('heading', { level: 1 })).toContainText('abteilungsleiter');
  const wide = await page.evaluate(() => ({
    page: document.documentElement.scrollWidth - window.innerWidth,
    overflowing: [...document.querySelectorAll<HTMLElement>('main *')]
      .filter((element) => {
        const style = getComputedStyle(element);
        if (style.overflowX !== 'visible' || style.display === 'contents') return false;
        return element.scrollWidth > element.clientWidth + 1 && element.clientWidth > 0;
      })
      .map((element) => `${element.tagName}.${element.className}`),
  }));
  expect(wide.overflowing).toEqual([]);
  expect(wide.page).toBeLessThanOrEqual(0);
});
