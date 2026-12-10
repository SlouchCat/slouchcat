import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { TABS_TO_PAGE_ACTION } from './admin';

// /admin/tv (concept 31 package 1, 11.6 «ein Feld») by keyboard (rule 8): Tab to «Quelle
// hinzufügen», Enter opens the dialog on its name, Tab to the address, a local address stays at
// its field, a public one is added; «Bearbeiten» and «Entfernen» of the row by keyboard, Escape
// returns the focus, the browser's Back leaves for the page before; visible focus, no focus trap.
// The live service is wired in a later step of the package (B5); until then the e2e server answers
// the source operations with 501, so they are answered here. The address check itself (local,
// scheme) is the server's and has its Go tests; here it is the page that shows the refusal.

interface Source {
  id: number;
  kind: 'stream';
  name: string;
  origin: string;
  channelId: number;
  state: 'idle' | 'receiving' | 'recovering' | 'disturbed';
  problem?: string;
  createdAt: string;
}

/** Answers the source operations from a list kept here, as the server would. */
async function stubSources(page: Page): Promise<Source[]> {
  const sources: Source[] = [];
  let next = 1;
  await page.route('**/api/v1/admin/live/sources**', async (route) => {
    const request = route.request();
    const id = Number(/\/sources\/(\d+)/.exec(request.url())?.[1] ?? 0);
    switch (request.method()) {
      case 'GET':
        return route.fulfill({ json: { sources } });
      case 'POST': {
        const body = request.postDataJSON() as { name: string; address: string };
        const url = new URL(body.address);
        if (url.hostname === '127.0.0.1') {
          return route.fulfill({
            status: 422,
            contentType: 'application/problem+json',
            json: {
              type: 'about:blank',
              title: 'validation_failed',
              status: 422,
              code: 'validation_failed',
              errors: [{ field: 'address', code: 'local_not_allowed' }],
            },
          });
        }
        const source: Source = {
          id: next++,
          kind: 'stream',
          name: body.name,
          origin: url.origin,
          channelId: 100 + next,
          state: 'idle',
          createdAt: new Date().toISOString(),
        };
        sources.push(source);
        return route.fulfill({ status: 201, json: source });
      }
      case 'PATCH': {
        const body = request.postDataJSON() as { name?: string };
        const source = sources.find((item) => item.id === id)!;
        if (body.name) source.name = body.name;
        return route.fulfill({ json: source });
      }
      case 'DELETE':
        sources.splice(
          sources.findIndex((item) => item.id === id),
          1,
        );
        return route.fulfill({ status: 204 });
      default:
        return route.fallback();
    }
  });
  return sources;
}

test.describe('live TV sources', () => {
  // Chromium sends the page's GET requests through the service worker, where page.route does not
  // see them; the worker stays out.
  test.use({ serviceWorkers: 'block' });

  test('add, edit and remove a source by keyboard; a local address stays at its field @keyboard', async ({
    page,
  }) => {
    const sources = await stubSources(page);
    // Come from the administration's overview, so Back has a page to return to.
    await page.goto('/admin');
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await page.goto('/admin/tv');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    await expect(page.getByText('Noch keine Quelle.')).toBeVisible();

    // «Quelle hinzufügen» by Tab, Enter opens the dialog on the name.
    const add = page.getByRole('button', { name: 'Quelle hinzufügen' });
    await resetFocus(page);
    await tabTo(page, add, TABS_TO_PAGE_ACTION + 4);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Quelle hinzufügen' });
    const name = dialog.getByRole('textbox', { name: /^Name/ });
    await expectFocusOn(page, name);
    await page.keyboard.type('E2E Sender');
    const address = dialog.getByRole('textbox', { name: /^Adresse/ });
    await page.keyboard.press('Tab');
    await expectFocusOn(page, address);
    await page.keyboard.type('http://127.0.0.1:9/x.ts');
    // Enter in a field sends the form; the refusal stands at the address.
    await page.keyboard.press('Enter');
    await expect(dialog.getByText('Adressen im lokalen Netz sind nicht erlaubt.')).toBeVisible();
    await expect(address).toHaveAttribute('aria-invalid', 'true');
    expect(sources).toHaveLength(0);

    await address.focus();
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type('https://stream.example/live.ts');
    await page.keyboard.press('Enter');
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText('E2E Sender ist hinzugefügt.')).toBeVisible();
    const table = page.getByRole('table', { name: 'Quellen' });
    const row = table.getByRole('row').filter({ hasText: 'E2E Sender' });
    await expect(row).toContainText('https://stream.example');
    await expect(row).toContainText('Bereit');
    // The address with its path is never shown again, only its origin.
    await expect(page.locator('#content')).not.toContainText('live.ts');

    // «Bearbeiten»: the name is there, the address empty; Escape closes onto the row's button.
    const edit = table.getByRole('button', { name: 'E2E Sender bearbeiten' });
    await resetFocus(page);
    await tabTo(page, edit, 60);
    await page.keyboard.press('Enter');
    const editor = page.getByRole('dialog', { name: 'Quelle bearbeiten' });
    await expect(editor.getByRole('textbox', { name: /^Name/ })).toHaveValue('E2E Sender');
    await expect(editor.getByRole('textbox', { name: /^Adresse/ })).toHaveValue('');
    await page.keyboard.press('Escape');
    await expect(editor).toHaveCount(0);
    await expectFocusOn(page, edit);

    // Enter again, rename, save.
    await page.keyboard.press('Enter');
    const renamed = editor.getByRole('textbox', { name: /^Name/ });
    await expectFocusOn(page, renamed);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type('E2E Sender neu');
    await page.keyboard.press('Enter');
    await expect(editor).toHaveCount(0);
    await expect(page.getByText('E2E Sender neu ist gespeichert.')).toBeVisible();
    await expect(table.getByRole('rowheader', { name: 'E2E Sender neu' })).toBeVisible();

    // «Entfernen» asks first; Escape keeps the source, Enter on the confirmation removes it.
    const remove = table.getByRole('button', { name: 'E2E Sender neu entfernen' });
    await resetFocus(page);
    await tabTo(page, remove, 60);
    await page.keyboard.press('Enter');
    const confirm = page.getByRole('alertdialog', { name: 'E2E Sender neu entfernen?' });
    await expectFocusOn(page, confirm.getByRole('button', { name: 'Entfernen' }));
    await page.keyboard.press('Escape');
    await expect(confirm).toHaveCount(0);
    await expect(table.getByRole('rowheader', { name: 'E2E Sender neu' })).toBeVisible();
    await expectFocusOn(page, remove);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, confirm.getByRole('button', { name: 'Entfernen' }));
    await page.keyboard.press('Enter');
    await expect(page.getByText('E2E Sender neu ist entfernt.')).toBeVisible();
    await expect(page.getByText('Noch keine Quelle.')).toBeVisible();
    expect(sources).toHaveLength(0);
    await expect(page.locator('#content')).not.toContainText('{{');

    await resetFocus(page);
    await expectNoFocusTrap(page);

    // Back leaves for the overview.
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  });
});
