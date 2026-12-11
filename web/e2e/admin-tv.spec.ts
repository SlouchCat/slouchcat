import type { APIRequestContext } from '@playwright/test';
import { CSRF } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { TABS_TO_PAGE_ACTION, adminArea, adminEntry } from './admin';

// /admin/tv (concept 31 package 1, 11.6 «ein Feld») by keyboard (rule 8) against the real
// administration API: Tab to «Quelle hinzufügen», Enter opens the dialog on its name, Tab to the
// address, a local address stays at its field, a public one is stored; «Bearbeiten» and
// «Entfernen» of the row by keyboard, Escape returns the focus, the browser's Back leaves for the
// page before; visible focus, no focus trap. The public address is a literal of TEST-NET-3: the
// server neither looks it up nor dials it, since nothing is received without a viewer (K31-N-09).
// Only the state «Bereit» appears here; «Empfängt», «Gestört» and the problem classes need a
// running reception and are covered by LiveTvPage.test.tsx.

const NAME = 'E2E Sender';
const ADDRESS = 'https://203.0.113.10/live.ts';

/** Removes the sources whose name starts with «E2E », whatever a failed run left behind. */
async function removeSources(owner: APIRequestContext): Promise<void> {
  const response = await owner.get('/api/v1/admin/live/sources');
  expect(response.status(), await response.text()).toBe(200);
  const { sources } = (await response.json()) as { sources: { id: number; name: string }[] };
  for (const source of sources.filter((item) => item.name.startsWith('E2E '))) {
    await owner.delete(`/api/v1/admin/live/sources/${source.id}`, { headers: CSRF });
  }
}

test('add, edit and remove a source by keyboard; a local address stays at its field @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    // From the administration's overview through the sidebar's tree by arrows (rule 8): the
    // overview, ↓ to the area «Medien», Enter opens it, ↓ to «Fernsehen», Enter. Back then has the
    // overview to return to.
    await page.goto('/admin');
    await expect(page.getByRole('heading', { level: 1, name: 'Alles im Blick' })).toBeVisible();
    await resetFocus(page);
    await tabTo(page, adminEntry(page, 'Übersicht'));
    await page.keyboard.press('ArrowDown');
    const media = adminArea(page, 'Medien');
    await expectFocusOn(page, media);
    await page.keyboard.press('Enter');
    await expect(media).toHaveAttribute('aria-expanded', 'true');
    const entry = adminEntry(page, 'Fernsehen');
    for (let presses = 0; presses < 15; presses += 1) {
      if (await entry.evaluate((element) => element === document.activeElement)) break;
      await page.keyboard.press('ArrowDown');
    }
    await expectFocusOn(page, entry);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/admin\/tv$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

    // «Quelle hinzufügen» by Tab, Enter opens the dialog on the name.
    const add = page.getByRole('button', { name: 'Quelle hinzufügen' });
    await resetFocus(page);
    await tabTo(page, add, TABS_TO_PAGE_ACTION + 4);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Quelle hinzufügen' });
    const name = dialog.getByRole('textbox', { name: /^Name/ });
    await expectFocusOn(page, name);
    await page.keyboard.type(NAME);
    const address = dialog.getByRole('textbox', { name: /^Adresse/ });
    await page.keyboard.press('Tab');
    await expectFocusOn(page, address);
    await page.keyboard.type('http://127.0.0.1:9/x.ts');
    // Enter in a field sends the form; the server's refusal stands at the address.
    await page.keyboard.press('Enter');
    // Exact: the field's help ends with the same sentence.
    await expect(
      dialog.getByText('Adressen im lokalen Netz sind nicht erlaubt.', { exact: true }),
    ).toBeVisible();
    await expect(address).toHaveAttribute('aria-invalid', 'true');

    await address.focus();
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type(ADDRESS);
    await page.keyboard.press('Enter');
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText(`${NAME} ist hinzugefügt.`)).toBeVisible();
    const table = page.getByRole('table', { name: 'Quellen' });
    const row = table.getByRole('row').filter({ hasText: NAME });
    await expect(row).toContainText('https://203.0.113.10');
    await expect(row).toContainText('Bereit');
    // The address with its path is never shown again, only its origin.
    await expect(page.locator('#content')).not.toContainText('live.ts');

    // «Bearbeiten»: the name is there, the address empty; Escape closes onto the row's button.
    const edit = table.getByRole('button', { name: `${NAME} bearbeiten` });
    await resetFocus(page);
    await tabTo(page, edit, 60);
    await page.keyboard.press('Enter');
    const editor = page.getByRole('dialog', { name: 'Quelle bearbeiten' });
    await expect(editor.getByRole('textbox', { name: /^Name/ })).toHaveValue(NAME);
    await expect(editor.getByRole('textbox', { name: /^Adresse/ })).toHaveValue('');
    await page.keyboard.press('Escape');
    await expect(editor).toHaveCount(0);
    await expectFocusOn(page, edit);

    // Enter again, rename, save; the name stays after a reload.
    await page.keyboard.press('Enter');
    const renamed = editor.getByRole('textbox', { name: /^Name/ });
    await expectFocusOn(page, renamed);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type(`${NAME} neu`);
    await page.keyboard.press('Enter');
    await expect(editor).toHaveCount(0);
    await expect(page.getByText(`${NAME} neu ist gespeichert.`)).toBeVisible();
    await page.reload();
    await expect(table.getByRole('rowheader', { name: `${NAME} neu` })).toBeVisible();
    // The empty address field kept the stored address: the row still shows its origin.
    await expect(table.getByRole('row').filter({ hasText: `${NAME} neu` })).toContainText(
      'https://203.0.113.10',
    );

    // «Entfernen» asks first; Escape keeps the source, Enter on the confirmation removes it.
    const remove = table.getByRole('button', { name: `${NAME} neu entfernen` });
    await resetFocus(page);
    await tabTo(page, remove, 60);
    await page.keyboard.press('Enter');
    const confirm = page.getByRole('alertdialog', { name: `${NAME} neu entfernen?` });
    await expectFocusOn(page, confirm.getByRole('button', { name: 'Entfernen' }));
    await page.keyboard.press('Escape');
    await expect(confirm).toHaveCount(0);
    await expect(table.getByRole('rowheader', { name: `${NAME} neu` })).toBeVisible();
    await expectFocusOn(page, remove);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, confirm.getByRole('button', { name: 'Entfernen' }));
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${NAME} neu ist entfernt.`)).toBeVisible();
    await expect(table.getByRole('rowheader', { name: `${NAME} neu` })).toHaveCount(0);
    await expect(page.locator('#content')).not.toContainText('{{');

    await resetFocus(page);
    await expectNoFocusTrap(page);

    // Back leaves for the overview (the reload replaced no entry).
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    await removeSources(owner);
  }
});
