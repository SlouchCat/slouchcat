import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// The tab «Aufnahmen» of /admin/stats (concept 32, 16; package 6 step B9) by keyboard (rule 8;
// DVR-017, DVR-019): the arrow keys move from «Übersicht» to «Aufnahmen» and keep it in the
// address beside the period; Tab reaches the way to the recording folder (the e2e server has
// none, DVR-015) and the folded table, Enter opens it; the period switches by arrows and the tab
// stays; the browser's Back leaves the page. The numbers come from the e2e server: no recording.

test('the tab «Aufnahmen» of the statistics: tab, period, table and Back by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  const response = await owner.get('/api/v1/admin/stats?days=7');
  expect(response.status(), await response.text()).toBe(200);
  const numbers = (await response.json()) as { recordings?: { period: { days: unknown[] } } };
  // A day per calendar day from the first day of the period to today: eight for 7 days.
  expect(numbers.recordings?.period.days).toHaveLength(8);

  // From the overview of the administration, so Back has a page to return to.
  await page.goto('/admin');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await page.goto('/admin/stats?days=7');
  await expect(page.getByRole('heading', { level: 1, name: 'Statistiken' })).toBeVisible();
  const overview = page.getByRole('tab', { name: 'Übersicht' });
  const recordings = page.getByRole('tab', { name: 'Aufnahmen' });
  await expect(overview).toHaveAttribute('aria-selected', 'true');

  // The selected tab is the list's Tab stop; the arrow key selects «Aufnahmen».
  await resetFocus(page);
  await tabTo(page, overview, 60);
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, recordings);
  await expect(recordings).toHaveAttribute('aria-selected', 'true');
  await expect(page).toHaveURL(/\/admin\/stats\?days=7&tab=aufnahmen$/);
  await expect(page.getByRole('group', { name: 'Nutzung im Zeitraum' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: 'Aktueller Bestand' })).toBeAttached();
  const history = page.getByRole('region', { name: 'Aufnahmen im Zeitverlauf' });
  await expect(history).toContainText('7 Tage, je Tag');
  // The e2e server has no recording: a sentence stands instead of empty bars (design review H-7).
  await expect(history).toContainText('Im Zeitraum endete keine Aufnahme.');
  await expect(history.getByRole('figure')).toHaveCount(0);

  // The same numbers as a table, folded; Enter opens it.
  const fold = history.getByRole('button', { name: /Dieselben Zahlen als Tabelle/ });
  await tabTo(page, fold, 10);
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await page.keyboard.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  const table = history.getByRole('table', { name: 'Aufnahmen je Tag, gestapelt nach Ausgang' });
  await expect(table.last().getByRole('row')).toHaveCount(9);

  // Without a recording folder the tab says so and leads to it at its end (DVR-015, H-5).
  const storage = page.getByRole('link', { name: 'Aufnahmespeicher' });
  await tabTo(page, storage, 10);
  await expect(storage).toHaveAttribute('href', '/admin/tv?tab=aufnahmen');
  await expectVisibleFocus(page);

  // The period by arrows, back up in the header: the tab stays, the bars become weeks.
  const seven = page.getByRole('radio', { name: '7 Tage' });
  await tabTo(page, seven, 30, 'Shift+Tab');
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, page.getByRole('radio', { name: '90 Tage' }));
  await expect(page).toHaveURL(/\/admin\/stats\?days=90&tab=aufnahmen$/);
  await expect(history).toContainText('90 Tage, je Woche');
  await expect(recordings).toHaveAttribute('aria-selected', 'true');

  await expectNoFocusTrap(page);

  // The tab and the period replace the address: Back leaves the page for the one before.
  await page.goBack();
  await expect(page).toHaveURL(/\/admin$/);
});

// Design review H-13 of B8/B9: the folded table of the history does not scroll at 1440 px.
test('the table of the history fits at 1440 px', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/admin/stats?days=30&tab=aufnahmen');
  const history = page.getByRole('region', { name: 'Aufnahmen im Zeitverlauf' });
  await history.getByRole('button', { name: /Dieselben Zahlen als Tabelle/ }).click();
  const table = history.getByRole('table', { name: 'Aufnahmen je Tag, gestapelt nach Ausgang' });
  await expect(table.last()).toBeVisible();
  const overflow = await table.last().evaluate((element) => {
    let frame: HTMLElement | null = element.parentElement;
    while (frame && getComputedStyle(frame).overflowX === 'visible') frame = frame.parentElement;
    return frame ? frame.scrollWidth - frame.clientWidth : 0;
  });
  expect(overflow).toBeLessThanOrEqual(0);
});
