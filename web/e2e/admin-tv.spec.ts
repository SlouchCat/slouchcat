import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { adminArea, adminEntry } from './admin';
import { addListFile, addMulticastSource, E2E_LIST, removeSources } from './livetv';

// /admin/tv «Quellen» (concept 31, 9.1, 9.3 and 11.6) by keyboard (rule 8) against the real
// administration API, without a stream (build plan B.32): Tab to «Programmquelle hinzufügen», Enter opens
// the dialog on its name; an address under the reserved name `.example` is checked by itself and
// its sentence names the class «Nicht erreichbar»; Escape closes the dialog onto its button. A
// list from a file (added through the API; the way by the page: admin-tv-setup.spec.ts) stands in
// «Quellen»: «Neue Datei» with a much shorter list is refused by the protection rule until
// «Trotzdem übernehmen»; «Bearbeiten» and «Entfernen» of the row by keyboard; the browser's Back
// leaves for the page before; visible focus, no focus trap. Every address of the list is a
// `.example` name: nothing is received without a viewer.

const NAME = 'E2E Liste';

// The Xtream test answers the check from the page (B.32: no panel exists); a service worker would
// let the request bypass the route.
test.use({ serviceWorkers: 'block' });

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

test('sync a list from a file, edit and remove it by keyboard; an address names its class @keyboard', async ({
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
    // «Übersicht» is the default tab; the new source stands in «Quellen» once it is added.
    await expect(page.getByRole('tab', { name: 'Übersicht' })).toHaveAttribute(
      'aria-selected',
      'true',
    );

    // «Programmdaten» by arrows; its «Programmquelle hinzufügen» opens the dialog on the name (a
    // source with channels is made in the guided steps, admin-tv-setup.spec.ts).
    await resetFocus(page);
    await tabTo(page, page.getByRole('tab', { name: 'Übersicht' }), 30);
    await page.keyboard.press('End');
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await expect(page).toHaveURL(/\?tab=programmdaten$/);
    const add = page.getByRole('button', { name: 'Programmquelle hinzufügen' });
    await tabTo(page, add);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Programmquelle hinzufügen' });
    const name = dialog.getByRole('textbox', { name: /^Name/ });
    await expectFocusOn(page, name);
    await page.keyboard.type(NAME);
    await page.keyboard.press('Tab');
    const address = dialog.getByRole('textbox', { name: /^Adresse/ });
    await expectFocusOn(page, address);

    // The check runs by itself once typing pauses; `.example` is never resolved (RFC 2606).
    await page.keyboard.type('https://list.example/tv.m3u');
    await expect(dialog.getByText(/^Nicht erreichbar: /)).toBeVisible();
    // Escape closes the dialog onto the button that opened it; nothing was stored.
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, add);
    await expect(page.getByRole('rowheader', { name: NAME })).toHaveCount(0);

    // The list stands in «Quellen», everything of it in television.
    await addListFile(owner, NAME);
    await page.goto('/admin/tv?tab=quellen');
    const table = page.getByRole('table', { name: 'Quellen' });
    const row = table.getByRole('row').filter({ hasText: NAME });
    await expect(row).toContainText('M3U-Liste');
    await expect(row).toContainText('Aus einer Datei');
    await expect(row.getByRole('cell').nth(1)).toHaveText('3 von 3');
    await expect(row.getByRole('link', { name: `Kanäle von ${NAME} wählen` })).toBeVisible();
    // No address of the list is ever shown.
    await expect(page.locator('#content')).not.toContainText('tv.example');

    // «Neue Datei» with one channel instead of three: the protection rule keeps the old state.
    const newFile = table.getByRole('button', { name: `Neue Datei für ${NAME}` });
    await resetFocus(page);
    await tabTo(page, newFile, 60);
    await chooseFile(page, 'e2e-kurz.m3u', SHORT_LIST);
    await expect(page.getByText(`Abgleich von ${NAME} verworfen`)).toBeVisible();
    await expect(
      page.getByText('Die neue Liste hat weniger als die Hälfte der bisherigen Kanäle.', {
        exact: false,
      }),
    ).toBeVisible();
    await expect(row.getByRole('cell').nth(1)).toHaveText('3 von 3');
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

    // The removed row took its button along; the page gives the lost focus to its h1 only once
    // the lists came anew and the dialog is gone (SourcesTab `remove`), after its message shows.
    // Started before that, resetFocus is followed by it, and Tab walks on from the h1 instead of
    // from the top of the page.
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeFocused();
    await resetFocus(page);
    await expectNoFocusTrap(page);

    // Back leaves for the page before; the tabs made no entry of their own.
    await page.goBack();
    await expect(page).toHaveURL(/\/admin\/tv\?tab=programmdaten$/);
  } finally {
    await removeSources(owner);
  }
});

// The network grant of a multicast source (concept 31, 8.4 and 11.6) by keyboard (rule 8):
// «Quellen» says that the source waits; its button shows the proposal, which says what it opens
// (the group with its port) before «Freigeben»; Tab reaches the way to the companion, then
// «Freigeben», Enter grants. In «Einstellungen» the grant stands in the
// source's collapsed group, «Entziehen» asks first and revokes; the source waits for a grant
// again. The e2e server runs without a companion and without any stream: the step names the
// missing companion (switching it: admin-tv-companion.spec.ts), and nothing is ever received.
const MULTICAST = 'E2E Multicast';

test('grant the multicast group of a source and revoke it by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await page.goto('/admin');
    await addMulticastSource(owner, MULTICAST);
    await page.goto('/admin/tv?tab=quellen');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    const look = page.getByRole('button', { name: `Freigabe für ${MULTICAST} ansehen` });
    await expect(look).toBeVisible();
    await resetFocus(page);
    await tabTo(page, look, 60);
    await page.keyboard.press('Enter');

    // The proposal, with what it opens before its buttons.
    const step = page.getByRole('dialog', { name: `Netzwerkfreigabe für ${MULTICAST}` });
    await expect(step).toBeVisible();
    const proposal = step.getByRole('region', { name: 'Multicast-Gruppen' });
    await expect(
      proposal.getByText('Freigeben öffnet 1 Multicast-Gruppe: 239.1.1.1, Port 5000, für 1 Kanal.'),
    ).toBeVisible();
    // Above the proposal: the companion it needs, by hand, since this server has no updater.
    await expect(step.getByText('Diese Quelle braucht den Multicast-Begleiter')).toBeVisible();
    await page.keyboard.press('Tab');
    await expectFocusOn(page, step.getByRole('button', { name: 'Schritte von Hand' }));
    await page.keyboard.press('Tab');
    await expectFocusOn(page, proposal.getByRole('button', { name: 'Freigeben' }));
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(step).toHaveCount(0);
    await expect(page.getByText(`${MULTICAST} wartet auf eine Netzwerkfreigabe`)).toHaveCount(0);

    // «Einstellungen» by arrows; the grant stands in the collapsed group of its source.
    const sources = page.getByRole('tab', { name: 'Quellen' });
    await resetFocus(page);
    await tabTo(page, sources, 30);
    // The tabs from here to the last one.
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=einstellungen$/);
    const group = page.getByRole('button', { name: new RegExp(`^${MULTICAST}`) });
    await tabTo(page, group, 20);
    await expect(group).toHaveAttribute('aria-expanded', 'false');
    await page.keyboard.press('Enter');
    await expect(group).toHaveAttribute('aria-expanded', 'true');
    const table = page.getByRole('table', { name: `Freigaben von ${MULTICAST}` });
    await expect(table.getByRole('rowheader', { name: 'udp://@239.1.1.1:5000' })).toBeVisible();
    await expect(table).toContainText('Freigegeben');

    // «Entziehen» asks first; Escape keeps the grant, Enter on the confirmation revokes it.
    const revoke = table.getByRole('button', { name: 'Freigabe udp://@239.1.1.1:5000 entziehen' });
    await tabTo(page, revoke, 10);
    await page.keyboard.press('Enter');
    const confirm = page.getByRole('alertdialog', {
      name: 'Freigabe udp://@239.1.1.1:5000 entziehen?',
    });
    await expectFocusOn(page, confirm.getByRole('button', { name: 'Entziehen' }));
    await page.keyboard.press('Escape');
    await expect(confirm).toHaveCount(0);
    await expectFocusOn(page, revoke);
    await page.keyboard.press('Enter');
    await page.keyboard.press('Enter');
    await expect(page.getByText('Die Freigabe udp://@239.1.1.1:5000 ist entzogen.')).toBeVisible();
    await expect(page.getByText('Noch keine Freigabe.')).toBeVisible();
    await expect
      .poll(() => page.evaluate(() => document.activeElement !== document.body))
      .toBe(true);
    await expect(page.locator('#content')).not.toContainText('{{');

    // Back in «Quellen» the source waits for its grant again.
    await resetFocus(page);
    await tabTo(page, page.getByRole('tab', { name: 'Einstellungen' }), 30);
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=quellen$/);
    await expect(sources).toHaveAttribute('aria-selected', 'true');
    // (The notice's title may name the companion's fault of the check after the grant instead.)
    await expect(
      page.getByRole('button', { name: `Freigabe für ${MULTICAST} ansehen` }),
    ).toBeVisible();

    await resetFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});

// An Xtream login in step 1 of «Kanäle hinzufügen» (concept 34, 4.1; plan B.18) by keyboard (rule
// 8). No panel exists in e2e (B.32): the check of the address is answered from the page as the server
// answers a login with Xtream marks (server and user, never the password). The page names server and
// user, the field is cleared, and the password is nowhere in the document, the address bar or the
// page's storage; «Weiter» sends the address with `asXtream` to the real server, which cannot reach
// `panel.example`. «Mit Benutzer und Passwort anmelden» then shows server, user and a password
// field; after the refused login the password stands only in its own field.
const XTREAM = 'E2E Xtream';
const SECRET = 's3cret-test';

/** Whether `secret` stands anywhere but in a password field: markup, address, storage. */
const leaks = (page: Page, secret: string) =>
  page.evaluate((needle) => {
    const copy = document.documentElement.cloneNode(true) as HTMLElement;
    copy.querySelectorAll('input[type="password"]').forEach((input) => input.remove());
    const values = [...document.querySelectorAll('input:not([type="password"]), textarea')].map(
      (input) => (input as HTMLInputElement).value,
    );
    const stored = [
      ...[localStorage, sessionStorage].flatMap((storage) =>
        Object.keys(storage).map((key) => storage.getItem(key) ?? ''),
      ),
      JSON.stringify(history.state as unknown),
    ];
    return [copy.outerHTML, location.href, ...values, ...stored].some((text) =>
      String(text).includes(needle),
    );
  }, secret);

test('an Xtream login from an address and from its three fields, the password write-only @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  await page.route('**/admin/live/sources/probe', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        kind: 'xtream',
        xtream: { server: 'http://panel.example', username: 'user' },
      }),
    }),
  );
  try {
    await page.goto('/admin');
    await page.goto('/admin/tv/neu');
    const link = page.getByRole('textbox', { name: /^Link zur Quelle/ });
    await expect(link).toBeVisible();
    const next = page.getByRole('button', { name: 'Weiter: Kanallisten' });
    await resetFocus(page);
    await tabTo(page, link, 60);
    await page.keyboard.type(`http://panel.example/get.php?username=user&password=${SECRET}`);
    // An address with a password is checked once the focus leaves the field, never while typing.
    const found = page.getByRole('heading', { name: 'Zugang von user (Xtream)' });
    await page.waitForTimeout(1_000);
    await expect(found).toHaveCount(0);
    await page.keyboard.press('Tab');

    // Server and user; the field is cleared, the focus stays where Tab put it.
    await expect(found).toBeVisible();
    await expect(page.getByText(/^Server http:\/\/panel\.example\. /)).toBeVisible();
    await expect(link).toHaveValue('');
    await expectFocusOn(page, page.getByRole('button', { name: 'Datei wählen …' }));
    expect(await leaks(page, SECRET)).toBe(false);

    // «Weiter» sends the address with asXtream; the server cannot reach the panel.
    const name = page.getByRole('textbox', { name: /^Name der Quelle/ });
    await tabTo(page, name, 10);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type(XTREAM);
    const created = page.waitForRequest(
      (request) => request.method() === 'POST' && /\/admin\/live\/sources$/.test(request.url()),
    );
    await tabTo(page, next, 10);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    expect((await created).postDataJSON()).toMatchObject({
      name: XTREAM,
      asXtream: true,
      setup: true,
    });
    await expect(page.getByText(/^Nicht erreichbar: /)).toBeVisible();
    expect(await leaks(page, SECRET)).toBe(false);

    // «Mit Benutzer und Passwort anmelden»: server, user and a password field.
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Mit Benutzer und Passwort anmelden' }), 60);
    await page.keyboard.press('Enter');
    const server = page.getByRole('textbox', { name: /^Server/ });
    await expectFocusOn(page, server);
    await expect(link).toHaveCount(0);
    await page.keyboard.type('http://panel.example:8080');
    await page.keyboard.press('Tab');
    await expectFocusOn(page, page.getByRole('textbox', { name: /^Benutzer/ }));
    await page.keyboard.type('user');
    await page.keyboard.press('Tab');
    const password = page.getByLabel(/^Passwort/);
    await expectFocusOn(page, password);
    await expect(password).toHaveAttribute('type', 'password');
    await page.keyboard.type('pw-FAKE');
    await tabTo(page, next, 14);
    await page.keyboard.press('Enter');
    await expect(page.getByText(/^Nicht erreichbar: /)).toBeVisible();
    expect(await leaks(page, 'pw-FAKE')).toBe(false);
    await expect(page.locator('body')).not.toContainText('{{');
    await resetFocus(page);
    await expectNoFocusTrap(page);

    // Nothing was stored.
    await page.goto('/admin/tv?tab=quellen');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    await expect(page.getByRole('rowheader', { name: XTREAM })).toHaveCount(0);
    expect(await leaks(page, 'pw-FAKE')).toBe(false);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});
