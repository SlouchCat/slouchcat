import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, expectVisibleFocus, resetFocus } from './keyboard';
import { addListFile, mockPlaylist, removeSources } from './livetv';

// «Fernsehen» (concept 31, 11.5) by keyboard (rule 8) against the real API, without a stream
// (build plan B.32): a list file with three channels under `.example` names comes in through the
// administration API. The side navigation has «Fernsehen» before «Radio»; on /tv the first arrow
// lands on the first channel, ↑ goes to the group choice, a group narrows the list (and the
// address follows), digits jump to a number, Enter opens the channel in full screen, the
// browser's Back returns. Visible focus, no focus trap.

const SOURCE = 'E2E Fernsehen';

// The playlist answers come from page.route; requests through the service worker would pass it by.
test.use({ serviceWorkers: 'block' });

test('the channel list by keyboard @keyboard', async ({ page, owner }) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await mockPlaylist(page, () => ({ status: 409, body: { code: 'live_conversions_busy' } }));

    await page.goto('/');
    const media = page.getByRole('list', { name: 'Meine Medien' });
    const links = media.getByRole('link');
    await expect(media.getByRole('link', { name: 'Fernsehen' })).toBeVisible();
    const names = await links.evaluateAll((all) => all.map((link) => link.textContent ?? ''));
    const tv = names.findIndex((name) => name.startsWith('Fernsehen'));
    const radio = names.findIndex((name) => name.startsWith('Radio'));
    expect(tv).toBeGreaterThanOrEqual(0);
    if (radio >= 0) expect(tv).toBe(radio - 1);

    await page.goto('/tv');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    const eins = page.getByRole('link', { name: /E2E Eins/ });
    const zwei = page.getByRole('link', { name: /E2E Zwei/ });
    const drei = page.getByRole('link', { name: /E2E Drei/ });
    await expect(drei).toBeVisible();

    // The first arrow lands on the first line of the list (no other channels in the e2e data).
    await resetFocus(page);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, eins);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, zwei);

    // ↑ from the first line goes to the group choice; → picks «E2E Sport», Enter shows it.
    await page.keyboard.press('ArrowUp');
    await page.keyboard.press('ArrowUp');
    const all = page.getByRole('button', { name: 'Alle' });
    await expectFocusOn(page, all);
    await expect(all).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    const sport = page.getByRole('button', { name: 'E2E Sport' });
    await expectFocusOn(page, sport);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\?group=E2E(%20|\+)Sport$/);
    await expect(sport).toHaveAttribute('aria-pressed', 'true');
    await expect(eins).toHaveCount(0);
    await expect(drei).toBeVisible();

    // ← on a line goes back to the group chosen; «Alle» shows every channel again.
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, drei);
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, sport);
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, all);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv$/);
    await expect(eins).toBeVisible();

    // ↓ returns to the line left last; digits jump to the channel with that number.
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, drei);
    const number = await eins.getAttribute('data-channel-number');
    expect(number).toBeTruthy();
    await page.keyboard.type(number ?? '');
    await expectFocusOn(page, eins);

    // Enter opens it in full screen; the browser's Back returns to the list.
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/\d+$/);
    await expect(page.getByText('E2E Eins', { exact: true })).toBeVisible();
    await page.goBack();
    await expect(page).toHaveURL(/\/tv$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

    await page.keyboard.press('ArrowDown');
    await expectVisibleFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});
