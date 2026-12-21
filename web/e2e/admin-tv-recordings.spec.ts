import type { Page, Route } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// «Aufnahmen» in /admin/tv (concept 32, 6.1, 8.1, 13.2 and 14.7; package 6 step B8) by keyboard
// (rule 8; DVR-017): the tab by arrows from «Einstellungen», «Ordner wählen» opens the folder
// picker with only the configured root (N-13), Enter goes into a folder, «OK» stores it at once;
// the state then says «In Ordnung» with its checks. A quota of 0 stays at its row, 80 is saved
// with «Speichern»; «Als Nächstes geplant» folds out by Enter; the browser's Back leaves the page.
// The answers of the recordings come from page.route (the e2e server has no recording folder);
// requests through the service worker would pass it by.

test.use({ serviceWorkers: 'block' });

const GIB = 2 ** 30;
const minutes = (count: number) => new Date(Date.now() + count * 60_000).toISOString();

const checks = [
  'below_root',
  'not_reserved',
  'not_library',
  'directory',
  'empty_or_marked',
  'writable',
].map((check) => ({ check, result: 'passed' }));

/** The recording endpoints of the administration, with a folder once one was chosen. */
async function mockRecordings(page: Page): Promise<{ puts: unknown[] }> {
  let folder = false;
  let quota: number | null = null;
  const puts: unknown[] = [];
  const settings = () =>
    folder
      ? {
          folder: {
            rootId: 'r1',
            rootPath: '/srv/medien',
            rel: 'Aufnahmen',
            path: '/srv/medien/Aufnahmen',
          },
          state: 'ok',
          checks,
          warnings: [],
          freeBytes: 1100 * GIB,
          totalBytes: 2000 * GIB,
          quotaDefaultGb: 50,
          usedBytes: 92 * GIB,
          unknownFiles: 0,
        }
      : { state: 'unset', checks: [], warnings: [], quotaDefaultGb: 50, usedBytes: 0 };
  const account = () => ({
    accountId: 1,
    email: 'familie@example.org',
    quotaGb: quota ?? 50,
    quotaCustom: quota !== null,
    usedBytes: 46 * GIB,
    recordings: 12,
    rules: 2,
  });
  const respond = (route: Route, body: unknown) => route.fulfill({ json: body });
  await page.route('**/api/v1/admin/live/recordings/settings', async (route) => {
    if (route.request().method() === 'PUT') {
      puts.push(route.request().postDataJSON());
      folder = true;
    }
    return respond(route, settings());
  });
  await page.route('**/api/v1/admin/live/recordings/accounts', (route) =>
    respond(route, [account()]),
  );
  await page.route('**/api/v1/admin/live/recordings/accounts/1/quota', (route) => {
    const body = route.request().postDataJSON() as { quotaGb: number | null };
    puts.push(body);
    quota = body.quotaGb;
    return respond(route, account());
  });
  await page.route('**/api/v1/admin/live/recordings/activity', (route) =>
    respond(route, {
      active: [
        {
          channelName: 'Föhnwelle',
          channelNumber: 4,
          accountId: 1,
          email: 'familie@example.org',
          start: minutes(-10),
          end: minutes(40),
          state: 'recording',
          notRunHere: false,
        },
      ],
      planned: [
        {
          channelName: 'Bergsicht',
          accountId: 1,
          email: 'familie@example.org',
          start: minutes(60),
          end: minutes(105),
          state: 'planned',
          notRunHere: false,
        },
      ],
      problems: [],
    }),
  );
  await page.route('**/api/v1/admin/fs/roots', (route) =>
    respond(route, [
      { id: 'r1', path: '/srv/medien', source: 'configured', browsable: true, fsType: 'ext4' },
      {
        id: 'lib',
        path: '/srv/medien/Filme',
        source: 'library',
        browsable: true,
        fsType: 'ext4',
        libraryName: 'Filme',
      },
    ]),
  );
  await page.route('**/api/v1/admin/fs/browse', (route) => {
    const { rel } = route.request().postDataJSON() as { rel?: string };
    const inside = rel === 'Aufnahmen';
    return respond(route, {
      rootId: 'r1',
      rel: inside ? 'Aufnahmen' : '',
      path: inside ? '/srv/medien/Aufnahmen' : '/srv/medien',
      ...(inside ? { parentRel: '' } : {}),
      atRoot: !inside,
      fsType: 'ext4',
      watch: 'inotify',
      entries: inside
        ? []
        : [
            { name: 'Aufnahmen', rel: 'Aufnahmen', path: '/srv/medien/Aufnahmen' },
            { name: 'Filme', rel: 'Filme', path: '/srv/medien/Filme', libraryName: 'Filme' },
          ],
    });
  });
  return { puts };
}

test('set the recording folder, a quota and read the situation by keyboard @keyboard', async ({
  page,
}) => {
  const { puts } = await mockRecordings(page);
  // From the overview of the administration, so Back has a page to return to.
  await page.goto('/admin');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await page.goto('/admin/tv?tab=einstellungen');
  await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

  // «Einstellungen» → «Aufnahmen» by the arrow key.
  await resetFocus(page);
  await tabTo(page, page.getByRole('tab', { name: 'Einstellungen' }), 30);
  await page.keyboard.press('ArrowRight');
  const tab = page.getByRole('tab', { name: 'Aufnahmen' });
  await expectFocusOn(page, tab);
  await expect(page).toHaveURL(/\/admin\/tv\?tab=aufnahmen$/);
  const storage = page.getByRole('region', { name: 'Aufnahmespeicher' });
  // DVR-015: without a folder the administration alone says «Nicht festgelegt».
  await expect(storage.getByText('Nicht festgelegt').first()).toBeVisible();
  await expect(storage.getByText(/Ohne Aufnahmeordner ist die Aufnahmefunktion aus/)).toBeVisible();

  // «Ordner wählen»: only the configured root, Enter goes into «Aufnahmen», «OK» stores it.
  const choose = storage.getByRole('button', { name: 'Ordner wählen' });
  await tabTo(page, choose, 10);
  await page.keyboard.press('Enter');
  const picker = page.getByRole('dialog', { name: 'Ordner auswählen' });
  await expect(picker).toBeVisible();
  const folder = picker.getByRole('option', { name: /^Aufnahmen/ });
  await expect(folder).toBeVisible();
  await folder.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(picker.getByRole('textbox', { name: 'Ordner' })).toHaveValue(
    '/srv/medien/Aufnahmen',
  );
  const ok = picker.getByRole('button', { name: 'OK' });
  await tabTo(page, ok, 10);
  await page.keyboard.press('Enter');
  await expect(picker).toHaveCount(0);
  await expect(page.getByText('Aufnahmeordner festgelegt.')).toBeVisible();
  expect(puts[0]).toEqual({ folder: { rootId: 'r1', rel: 'Aufnahmen' } });
  await expect(storage.getByText('In Ordnung')).toBeVisible();
  await expect(storage.getByText('/srv/medien/Aufnahmen')).toBeVisible();
  await expect(storage.getByRole('list', { name: 'Prüfungen' }).getByRole('listitem')).toHaveCount(
    6,
  );
  // The focus stays on the button, which now says «Anderen Ordner wählen».
  await expectFocusOn(page, storage.getByRole('button', { name: 'Anderen Ordner wählen' }));

  // A quota of 0 stays at its row; 80 is saved.
  const quota = page.getByRole('textbox', { name: 'Kontingent für familie@example.org in GB' });
  await tabTo(page, quota, 20);
  await page.keyboard.type('0');
  const save = page.getByRole('button', { name: 'Speichern' });
  await tabTo(page, save, 20);
  await page.keyboard.press('Enter');
  await expect(quota).toHaveAttribute('aria-invalid', 'true');
  await expect(
    page.getByText('Ganze Zahl von 1 bis 100 000, oder leer für die Vorgabe.'),
  ).toBeVisible();
  await quota.focus();
  await page.keyboard.press('Backspace');
  await page.keyboard.type('80');
  await tabTo(page, save, 20);
  await page.keyboard.press('Enter');
  await expect(page.getByText('Gespeichert.')).toBeVisible();
  expect(puts.at(-1)).toEqual({ quotaGb: 80 });

  // «Aktuelle Lage»: running and waiting open, «Als Nächstes geplant» folds out by Enter.
  await expect(page.getByRole('table', { name: 'Laufend und wartend' })).toContainText('Föhnwelle');
  const planned = page.getByRole('button', { name: /^Als Nächstes geplant/ });
  await tabTo(page, planned, 30);
  await expect(planned).toHaveAttribute('aria-expanded', 'false');
  await page.keyboard.press('Enter');
  await expect(planned).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('table', { name: 'Als Nächstes geplant' })).toContainText(
    'Bergsicht',
  );
  await expectNoFocusTrap(page);

  // A tab replaces the address (S-14): Back leaves the page for the one before.
  await page.goBack();
  await expect(page).toHaveURL(/\/admin$/);
});
