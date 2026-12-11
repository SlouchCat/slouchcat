import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { TABS_TO_PAGE_ACTION, adminArea, adminEntry } from './admin';
import { E2E_LIST, removeSources } from './livetv';

// /admin/tv «Quellen» (concept 31, 9.1, 9.3 and 11.6) by keyboard (rule 8) against the real
// administration API, without a stream (build plan B.32): Tab to «Quelle hinzufügen», Enter opens
// the dialog on its name; an address under the reserved name `.example` is checked by itself and
// its sentence names the class «Nicht erreichbar»; Escape closes the dialog onto its button. A
// list file goes up by the file chooser and brings its channels; «Neue Datei» with a much shorter
// list is refused by the protection rule until «Trotzdem übernehmen»; «Bearbeiten» and «Entfernen»
// of the row by keyboard; the browser's Back leaves for the page before; visible focus, no focus
// trap. Every address of the list is a `.example` name: nothing is received without a viewer.

const NAME = 'E2E Liste';

/** The same list with one channel: less than half, so a sync refuses it (9.3). */
const SHORT_LIST = E2E_LIST.split('\n').slice(0, 3).join('\n');

/** Presses Enter on a control that opens the file chooser and picks `contents` as `name`. */
async function chooseFile(page: Page, name: string, contents: string): Promise<void> {
  const chooser = page.waitForEvent('filechooser');
  await page.keyboard.press('Enter');
  await (
    await chooser
  ).setFiles({
    name,
    mimeType: 'audio/x-mpegurl',
    buffer: Buffer.from(contents),
  });
}

test('add a list by file, sync it and remove it by keyboard; an address names its class @keyboard', async ({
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
    await expect(page.getByRole('tab', { name: 'Quellen' })).toHaveAttribute(
      'aria-selected',
      'true',
    );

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
    await page.keyboard.press('Tab');
    const address = dialog.getByRole('textbox', { name: /^Adresse oder Datei/ });
    await expectFocusOn(page, address);

    // The check runs by itself once typing pauses; `.example` is never resolved (RFC 2606).
    await page.keyboard.type('https://list.example/tv.m3u');
    await expect(dialog.getByText(/^Nicht erreichbar: /)).toBeVisible();
    // Escape closes the dialog onto the button that opened it; nothing was stored.
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, add);
    await expect(page.getByRole('rowheader', { name: NAME })).toHaveCount(0);

    // Enter again: the name, then «Datei wählen …» opens the file chooser.
    await page.keyboard.press('Enter');
    await expectFocusOn(page, name);
    await page.keyboard.type(NAME);
    const pick = dialog.getByRole('button', { name: 'Datei wählen …' });
    await tabTo(page, pick, 4);
    await chooseFile(page, 'e2e-liste.m3u', E2E_LIST);
    // The file replaces the address; the focus stays on the same button.
    await expect(dialog.getByText(/^e2e-liste\.m3u \(\d+ kB\): /)).toBeVisible();
    await expect(address).toHaveCount(0);
    await expectFocusOn(page, dialog.getByRole('button', { name: 'Andere Datei wählen …' }));
    await tabTo(page, dialog.getByRole('button', { name: 'Hinzufügen' }), 6);
    await page.keyboard.press('Enter');
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText(`${NAME} ist hinzugefügt.`)).toBeVisible();
    const table = page.getByRole('table', { name: 'Quellen' });
    const row = table.getByRole('row').filter({ hasText: NAME });
    await expect(row).toContainText('Senderliste');
    await expect(row).toContainText('Aus einer Datei');
    await expect(row.getByRole('cell').nth(1)).toHaveText('3');
    // No address of the list is ever shown.
    await expect(page.locator('#content')).not.toContainText('tv.example');

    // «Neue Datei» with one channel instead of three: the protection rule keeps the old state.
    const newFile = table.getByRole('button', { name: `Neue Datei für ${NAME}` });
    await resetFocus(page);
    await tabTo(page, newFile, 60);
    await chooseFile(page, 'e2e-kurz.m3u', SHORT_LIST);
    await expect(page.getByText(`Abgleich von ${NAME} verworfen`)).toBeVisible();
    await expect(
      page.getByText('Die neue Liste hat weniger als die Hälfte der bisherigen Sender.', {
        exact: false,
      }),
    ).toBeVisible();
    await expect(row.getByRole('cell').nth(1)).toHaveText('3');
    const force = page.getByRole('button', { name: 'Trotzdem übernehmen' });
    await resetFocus(page);
    await tabTo(page, force, 60);
    await page.keyboard.press('Enter');
    await expect(page.getByText(new RegExp(`^${NAME} ist abgeglichen: `))).toBeVisible();
    await expect(page.getByText(`Abgleich von ${NAME} verworfen`)).toHaveCount(0);
    // The notice went with its button; the focus is not lost in the document.
    await expect
      .poll(() => page.evaluate(() => document.activeElement !== document.body))
      .toBe(true);

    // «Bearbeiten»: the name is there, no address (a list from a file has none); Escape closes onto
    // the row's button.
    const edit = table.getByRole('button', { name: `${NAME} bearbeiten` });
    await resetFocus(page);
    await tabTo(page, edit, 60);
    await page.keyboard.press('Enter');
    const editor = page.getByRole('dialog', { name: 'Quelle bearbeiten' });
    await expect(editor.getByRole('textbox', { name: /^Name/ })).toHaveValue(NAME);
    await expect(editor.getByRole('textbox', { name: /^Adresse/ })).toHaveCount(0);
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
