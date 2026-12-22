import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, tabTo } from './keyboard';

// «Zugang erstellt» (concept 35, 5.1), the page an accepted invitation leads to (invite.spec.ts
// walks there). Any account session opens it, so the shared one does. The suite's server has no
// public address and is open at localhost, which no phone can reach: the tests that need a code
// add an address to the server's own answer.

// The service worker sends every GET under /api itself, past page.route.
test.use({ serviceWorkers: 'block' });

const PUBLIC = 'https://medien.example.org';

async function withPublicAddress(page: Page): Promise<void> {
  await page.route('**/api/v1/server/share', async (route) => {
    const response = await route.fetch();
    const share = (await response.json()) as { serverKey: string };
    await route.fulfill({ response, json: { ...share, publicUrl: PUBLIC } });
  });
}

const title = (page: Page) =>
  page.getByRole('heading', { level: 1, name: 'Dein Zugang ist erstellt' });
const goOn = (page: Page) => page.getByRole('link', { name: 'Weiter zu Slouchcat' });
const address = (page: Page) => page.getByRole('textbox', { name: 'Adresse des Servers' });
const copy = (page: Page) => page.getByRole('button', { name: 'Kopieren', exact: true });
const code = (page: Page) => page.getByRole('img', { name: `QR-Code mit der Adresse ${PUBLIC}` });

test('keyboard: address, copy, on to the start page and Back; no focus trap @keyboard', async ({
  page,
}) => {
  await withPublicAddress(page);
  await page.goto('/welcome');
  await expect(code(page)).toBeVisible();
  // The news takes the focus; Tab goes on from there.
  await expect(title(page)).toBeFocused();
  await page.keyboard.press('Tab');
  await expectFocusOn(page, address(page));
  await expect(address(page)).toHaveValue(PUBLIC);
  // The arrow keys stay in the field.
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, address(page));
  await page.keyboard.press('Tab');
  await expectFocusOn(page, copy(page));
  await page.keyboard.press('Enter');
  await expect(
    page.getByRole('status').filter({ hasText: /Adresse kopiert|Die Adresse ist markiert/ }),
  ).toBeVisible();
  // Without a clipboard the focus went to the marked address.
  await tabTo(page, goOn(page), 3);
  await expectNoFocusTrap(page);
  await goOn(page).focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/$/);
  await page.goBack();
  await expect(page).toHaveURL(/\/welcome$/);
  await expect(title(page)).toBeVisible();
});

test('without an address a phone can reach, or without an answer, the way on stays open', async ({
  page,
}) => {
  await page.goto('/welcome');
  await expect(page.getByText(/braucht der Server eine öffentliche Adresse/)).toBeVisible();
  await expect(address(page)).toHaveCount(0);
  await expect(goOn(page)).toBeVisible();

  await page.route('**/api/v1/server/share', (route) => route.abort());
  await page.reload();
  await expect(page.getByRole('button', { name: 'Erneut versuchen' })).toBeVisible();
  await goOn(page).click();
  await expect(page).toHaveURL(/\/$/);
});

test.describe('on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  test('keyboard: the way on first, the address to type, the code behind its button', async ({
    page,
  }) => {
    await withPublicAddress(page);
    await page.goto('/welcome');
    await expect(address(page)).toHaveValue(PUBLIC);
    await expect(code(page)).toBeHidden();
    await expect(page.getByText('Die Adresse des Servers eintragen.')).toBeVisible();
    await expect(title(page)).toBeFocused();
    await page.keyboard.press('Tab');
    await expectFocusOn(page, goOn(page));
    await page.keyboard.press('Tab');
    await expectFocusOn(page, address(page));
    await page.keyboard.press('Tab');
    await expectFocusOn(page, copy(page));
    await page.keyboard.press('Tab');
    const toggle = page.getByRole('button', { name: 'QR-Code trotzdem zeigen' });
    await expectFocusOn(page, toggle);
    await page.keyboard.press('Enter');
    await expect(code(page)).toBeVisible();
    await expectNoFocusTrap(page);
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      ),
    ).toBe(0);
  });
});
