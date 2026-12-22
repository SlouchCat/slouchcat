import type { Locator, Page } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { removeSources } from './livetv';

// The multicast companion in the administration (concept 33, section 7) by keyboard (rule 8): the
// card in «Einstellungen» with its confirmations, the panel of the order through the restart, the
// return to where it was asked for, and the question in the source dialog. The suite's server has
// neither an updater nor a companion: what they would answer comes from the page's routes, so no
// companion starts, no multicast group is joined and no order reaches the server. Without the
// routes the server says for real that no updater answers: then the steps by hand stand there.

// A service worker would let the requests bypass the routes.
test.use({ serviceWorkers: 'block' });

const OFF = { companion: 'missing', interfaces: [], configured: 'no', switch: { state: 'ready' } };
const ON = {
  companion: 'running',
  interfaces: [{ name: 'eth0', isDefault: true }],
  configured: 'yes',
  switch: { state: 'ready' },
};
const BUSY = { state: 'refuses', code: 'busy', message: 'an order ended a moment ago' };

/** Answers for the companion and the updater; `answer` is what the server reports, null «away». */
async function mockCompanion(page: Page) {
  const mock: { answer: object | null; orders: string[] } = { answer: OFF, orders: [] };
  await page.route('**/api/v1/admin/live/multicast', (route) =>
    mock.answer ? route.fulfill({ json: mock.answer }) : route.abort(),
  );
  for (const [action, direction] of [
    ['enable', 'on'],
    ['disable', 'off'],
  ] as const) {
    await page.route(`**/api/v1/admin/live/multicast/${action}`, async (route) => {
      mock.orders.push(`${route.request().method()} ${action}`);
      const order = { direction, phase: 'preparing' };
      mock.answer = { ...mock.answer, order };
      await route.fulfill({ status: 202, json: order });
    });
  }
  return mock;
}

const card = (page: Page) => page.getByRole('region', { name: 'Multicast-Begleiter' });
const toggleOf = (page: Page) =>
  card(page).getByRole('button', { name: 'Multicast-Begleiter', exact: true });
const switchOf = (page: Page) =>
  card(page).getByRole('switch', { name: 'Multicast-Begleiter', exact: true });
const progress = (page: Page): Locator =>
  page
    .getByRole('status')
    .filter({ has: page.getByRole('list', { name: 'Schritte des Umschaltens' }) });

/** Opens the settings of the television and, by keyboard, the card. */
async function openCard(page: Page): Promise<void> {
  await page.goto('/admin/tv?tab=einstellungen');
  await expect(toggleOf(page)).toHaveAttribute('aria-expanded', 'false');
  await resetFocus(page);
  await tabTo(page, toggleOf(page), 80);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(toggleOf(page)).toHaveAttribute('aria-expanded', 'true');
}

test('switch the companion on and off from its card, through the restart @keyboard', async ({
  page,
}) => {
  const mock = await mockCompanion(page);
  await openCard(page);
  await expect(card(page)).toContainText('Aus');
  const control = switchOf(page);
  await page.keyboard.press('Tab');
  await expectFocusOn(page, control);
  await expectVisibleFocus(page);

  await expect(control).not.toBeChecked();
  await expect(card(page)).toContainText('startet Slouchcat kurz neu. Laufende Wiedergaben');

  // Space asks. Tab stays in the question, Escape gives the focus back and orders nothing; the
  // switch shows how it is all the while.
  await page.keyboard.press('Space');
  const confirm = page.getByRole('alertdialog', { name: 'Multicast-Begleiter einschalten?' });
  await expectFocusOn(page, confirm.getByRole('button', { name: 'Einschalten' }));
  await expect(confirm).toContainText('Laufende Wiedergaben brechen ab.');
  await page.keyboard.press('Tab');
  await expectFocusOn(page, confirm.getByRole('button', { name: 'Abbrechen' }));
  await page.keyboard.press('Escape');
  await expect(confirm).toHaveCount(0);
  await expectFocusOn(page, control);
  await expect(control).not.toBeChecked();
  expect(mock.orders).toEqual([]);

  // Space, Enter: the panel above the tabs takes the focus and shows the steps.
  await page.keyboard.press('Space');
  await expectFocusOn(page, confirm.getByRole('button', { name: 'Einschalten' }));
  await page.keyboard.press('Enter');
  await expectFocusOn(page, progress(page));
  expect(mock.orders).toEqual(['POST enable']);
  await expect(control).not.toBeChecked();
  await expect(control).toHaveAttribute('aria-readonly', 'true');
  const current = progress(page).locator('[aria-current="step"]');
  await expect(current).toHaveText(/^Vorbereitung/);
  mock.answer = { ...OFF, order: { direction: 'on', phase: 'restarting' } };
  await expect(current).toHaveText(/^Neustart/);
  // The server is away: the page keeps the step and waits.
  mock.answer = null;
  await expect(progress(page)).toContainText('Der Server antwortet gerade nicht. Warte auf ihn …');
  await expect(current).toHaveText(/^Neustart/);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);

  // The end: back at the switch, which is on but locked: the card waits for the busy updater by itself and then can switch off.
  await progress(page).focus();
  mock.answer = { ...ON, switch: BUSY, order: { direction: 'on', phase: 'done' } };
  await expect(page.getByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeVisible();
  await expect(progress(page)).toHaveCount(0);
  await expectFocusOn(page, control);
  await expectVisibleFocus(page);
  await expect(control).toBeChecked();
  await expect(card(page)).toContainText('Der Updater ist noch beschäftigt.');
  await page.keyboard.press('Space');
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await expect(control).toBeChecked();
  await expect(card(page).getByRole('button', { name: /von Hand/ })).toHaveCount(0);
  mock.answer = { ...ON, order: { direction: 'on', phase: 'done' } };
  await expect(control).not.toHaveAttribute('aria-readonly');

  await page.keyboard.press('Space');
  const confirmOff = page.getByRole('alertdialog', { name: 'Multicast-Begleiter ausschalten?' });
  await expectFocusOn(page, confirmOff.getByRole('button', { name: 'Ausschalten' }));
  await page.keyboard.press('Enter');
  await expectFocusOn(page, progress(page));
  expect(mock.orders).toEqual(['POST enable', 'POST disable']);

  // Rolled back: the card says so above the state, with the updater's reason.
  mock.answer = {
    ...ON,
    order: {
      direction: 'off',
      phase: 'rolled_back',
      code: 'unhealthy',
      message: 'the server did not get healthy',
    },
  };
  await expectFocusOn(page, control);
  await expect(card(page)).toContainText('Ausschalten des Multicast-Begleiters fehlgeschlagen');
  await expect(card(page)).toContainText('the server did not get healthy');
  await expect(control).toBeChecked();
  await expect(control).not.toHaveAttribute('aria-readonly');
  await expect(page.locator('#content')).not.toContainText('{{');
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

const SOURCE = 'E2E Begleiter';

test('switch the companion on from the source that needs it, and return to it @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    const mock = await mockCompanion(page);
    await page.goto('/admin/tv?tab=programmdaten');
    const add = page.getByRole('button', { name: 'Programmquelle hinzufügen' });
    await expect(add).toBeVisible();
    await resetFocus(page);
    await tabTo(page, add, 60);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Quelle hinzufügen' });
    await expectFocusOn(page, dialog.getByRole('textbox', { name: /^Name/ }));
    await page.keyboard.type(SOURCE);
    await page.keyboard.press('Tab');
    await page.keyboard.type('udp://@239.1.1.1:5000');
    await expect(dialog.getByText(/^Erkannt: ein Multicast-Stream/)).toBeVisible();
    await tabTo(page, dialog.getByRole('button', { name: 'Hinzufügen' }), 8);
    await page.keyboard.press('Enter');

    // The question stands above the proposal; its button is the first stop, and no second dialog
    // asks again.
    const step = page.getByRole('dialog', { name: `Netzwerkfreigabe für ${SOURCE}` });
    await expectFocusOn(page, step.getByText(new RegExp(`^${SOURCE} ist hinzugefügt\\. `)));
    await expect(step.getByText('Diese Quelle braucht den Multicast-Begleiter')).toBeVisible();
    await page.keyboard.press('Tab');
    await expectFocusOn(page, step.getByRole('button', { name: 'Begleiter einschalten' }));
    await expectVisibleFocus(page);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, step.getByRole('button', { name: 'Freigeben' }));
    await page.keyboard.press('Shift+Tab');
    await page.keyboard.press('Enter');
    await expect(step).toHaveCount(0);
    await expect(page.getByRole('alertdialog')).toHaveCount(0);
    await expectFocusOn(page, progress(page));
    expect(mock.orders).toEqual(['POST enable']);

    // Afterwards the page is back at the source: its grant is what is still open.
    mock.answer = { ...ON, order: { direction: 'on', phase: 'done' } };
    await expect(page.getByText('Der Multicast-Begleiter ist eingeschaltet.')).toBeVisible();
    await expectFocusOn(page, page.getByRole('button', { name: `Freigabe für ${SOURCE} ansehen` }));
    await expect(page).toHaveURL(/\/admin\/tv\?tab=quellen$/);
    await page.keyboard.press('Enter');
    await expect(step).toBeVisible();
    await expect(step.getByText('Diese Quelle braucht den Multicast-Begleiter')).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(step).toHaveCount(0);
    await resetFocus(page);
    await expectNoFocusTrap(page, 120);
  } finally {
    await removeSources(owner);
  }
});

test('without an updater the card has the steps by hand, also on a phone @keyboard', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openCard(page);
  await expect(card(page)).toContainText('Antwortet nicht');
  await expect(card(page)).toContainText('Ohne den Updater richtest du ihn von Hand ein.');
  const line = card(page).getByText('COMPOSE_FILE=compose.yaml:compose.multicast.yaml');
  await expect(line).toBeHidden();
  const steps = card(page).getByRole('button', { name: 'Schritte von Hand' });
  // The locked switch is a stop of its own: it names the reason that stands below it.
  await page.keyboard.press('Tab');
  await expectFocusOn(page, switchOf(page));
  await expect(switchOf(page)).toHaveAttribute('aria-readonly', 'true');
  await expect(switchOf(page)).toHaveAccessibleDescription(/Ohne den Updater richtest du ihn/);
  await page.keyboard.press('Tab');
  await expectFocusOn(page, steps);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(line).toBeVisible();
  await expect(card(page).getByRole('listitem')).toHaveCount(3);
  const copies = card(page).getByRole('button', { name: 'Kopieren' });
  await expect(copies).toHaveCount(3);
  for (let index = 0; index < 3; index += 1) {
    await page.keyboard.press('Tab');
    await expectFocusOn(page, copies.nth(index));
  }
  await page.keyboard.press('Tab');
  await expectFocusOn(
    page,
    card(page).getByRole('link', { name: /Anleitung: Fernsehen über Multicast/ }),
  );
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(390);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});
