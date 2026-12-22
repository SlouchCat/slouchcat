import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, expectVisibleFocus, resetFocus } from './keyboard';
import { addListFile, removeSources } from './livetv';

// «Aufnahmen» (concept 32, 14.4; package 6, step B1) by keyboard (rule 8) against the real API: a
// list file gives the owner the TV right; the e2e server has no recording folder, so the side
// navigation has no «Aufnahmen» (14.2) and every part is empty. On /tv/recordings the first arrow
// lands on the way back «Fernsehen», ↓ reaches «Programmführer» and the four tabs with their
// numbers, → moves between the tabs, Enter picks one (the address follows), ↑ returns through the
// head, Enter on «Fernsehen» leads to the channel list, the browser's Back returns to the part
// chosen. On a phone the tabs scroll in one row and → keeps the focused one in view. Visible
// focus, no focus trap.

const SOURCE = 'E2E Aufnahmen';

test('the recordings page by keyboard @keyboard', async ({ page, owner }) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);

    // Without a recording folder there is «Fernsehen» but no «Aufnahmen» (14.2, 18).
    await page.goto('/');
    const media = page.getByRole('list', { name: 'Meine Medien' });
    await expect(media.getByRole('link', { name: 'Fernsehen' })).toBeVisible();
    await expect(media.getByRole('link', { name: 'Aufnahmen' })).toHaveCount(0);

    await page.goto('/tv/recordings');
    await expect(page.getByRole('heading', { level: 1, name: 'Aufnahmen' })).toBeVisible();
    const tabs = page.getByRole('group', { name: 'Bereiche der Aufnahmen' });
    const finished = tabs.getByRole('button', { name: 'Fertig 0' });
    const running = tabs.getByRole('button', { name: 'Läuft gerade 0' });
    const planned = tabs.getByRole('button', { name: 'Geplant 0' });
    const rules = tabs.getByRole('button', { name: 'Serienregeln 0' });
    await expect(rules).toBeVisible();
    await expect(finished).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByText('Noch keine Aufnahmen')).toBeVisible();

    // The first arrow lands on the way back, ↓ goes through the head to the tabs.
    const back = page.getByRole('main').getByRole('link', { name: 'Fernsehen' });
    await resetFocus(page);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, back);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, page.getByRole('main').getByRole('link', { name: 'Programmführer' }));
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, finished);
    await expectVisibleFocus(page);

    // → moves along the tabs, Enter picks one; the address and the sentence follow.
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, running);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\?view=running$/);
    await expect(running).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByText('Keine laufenden Aufnahmen')).toBeVisible();
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, planned);
    await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, rules);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv\/recordings\?view=rules$/);
    await expect(page.getByText('Keine Serienregeln')).toBeVisible();

    // ↑ goes back through the head; the way back leads to «Fernsehen», and the browser's Back
    // returns to the part chosen.
    await page.keyboard.press('ArrowUp');
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, back);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/tv$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    await page.goBack();
    await expect(page).toHaveURL(/\/tv\/recordings\?view=rules$/);
    await expect(rules).toHaveAttribute('aria-pressed', 'true');

    // Tab from a tab leaves the tabs and the page: no trap.
    await rules.focus();
    await page.keyboard.press('ArrowLeft');
    await expectFocusOn(page, planned);
    await expectNoFocusTrap(page);

    // On a phone the tabs stay in one row and scroll (as `Tabs`): → brings the focused tab into
    // view, the page itself does not scroll sideways.
    await page.setViewportSize({ width: 320, height: 700 });
    await page.goto('/tv/recordings');
    await expect(finished).toHaveAttribute('aria-pressed', 'true');
    const boxes = await Promise.all([finished, rules].map((tab) => tab.boundingBox()));
    expect(boxes[0]?.y).toBe(boxes[1]?.y);
    await finished.focus();
    for (const tab of [running, planned, rules]) {
      await page.keyboard.press('ArrowRight');
      await expectFocusOn(page, tab);
      await expect(tab).toBeInViewport({ ratio: 1 });
    }
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      ),
    ).toBe(0);
  } finally {
    await removeSources(owner);
  }
});
