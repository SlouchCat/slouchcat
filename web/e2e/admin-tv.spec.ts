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
import { E2E_LIST, removeSources } from './livetv';

// /admin/tv «Quellen» (concept 31, 9.1, 9.3 and 11.6) by keyboard (rule 8) against the real
// administration API, without a stream (build plan B.32): Tab to «Programmquelle hinzufügen», Enter opens
// the dialog on its name; an address under the reserved name `.example` is checked by itself and
// its sentence names the class «Nicht erreichbar»; Escape closes the dialog onto its button. A
// list file goes up by the file chooser; the form asks «Alles übernehmen» or «Auswählen …» (a file
// has no count, so «Auswählen …» is preselected), and «Alles übernehmen» ends in the step «ist
// hinzugefügt» with «Ersten Sender abspielen» focused (package 14.5); «Neue Datei» with a much shorter
// list is refused by the protection rule until «Trotzdem übernehmen»; «Bearbeiten» and «Entfernen»
// of the row by keyboard; the browser's Back leaves for the page before; visible focus, no focus
// trap. Every address of the list is a `.example` name: nothing is received without a viewer.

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
    // A file has no count before it goes up: «Auswählen …» is preselected, so a hasty Enter
    // never takes a big list whole. The choice is one Tab stop; ↑ takes «Alles übernehmen».
    const choose = dialog.getByRole('radio', { name: /^Auswählen …/ });
    await expect(choose).toBeChecked();
    await expect(dialog.getByRole('button', { name: 'Hinzufügen und auswählen' })).toBeVisible();
    await tabTo(page, choose, 8);
    await page.keyboard.press('ArrowUp');
    const takeAll = dialog.getByRole('radio', { name: /^Alles übernehmen/ });
    await expect(takeAll).toBeChecked();
    await expectFocusOn(page, takeAll);
    const add2 = dialog.getByRole('button', { name: 'Hinzufügen' });
    await tabTo(page, add2, 8);
    await page.keyboard.press('Enter');
    // The step «ist hinzugefügt»: what is in the offer, and the first channel one Enter away.
    const done = page.getByRole('dialog', { name: `«${NAME}» ist hinzugefügt` });
    await expect(
      done.getByText(/^3 Sender sind im Angebot, in 2 Gruppen\. Nummern /),
    ).toBeVisible();
    await expectFocusOn(page, done.getByRole('link', { name: 'Ersten Sender abspielen' }));
    // Escape closes the step; the page says it and shows the source in «Quellen».
    await page.keyboard.press('Escape');
    await expect(done).toHaveCount(0);
    await expect(page.getByText(`${NAME} ist hinzugefügt.`)).toBeVisible();
    await expect(page).toHaveURL(/\?tab=quellen$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeFocused();
    const table = page.getByRole('table', { name: 'Quellen' });
    const row = table.getByRole('row').filter({ hasText: NAME });
    await expect(row).toContainText('Senderliste');
    await expect(row).toContainText('Aus einer Datei');
    await expect(row.getByRole('cell').nth(1)).toHaveText('3 von 3');
    await expect(row.getByRole('link', { name: `Senderliste von ${NAME}` })).toBeVisible();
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

    // Back leaves for the overview (the reload replaced no entry).
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    await removeSources(owner);
  }
});

// The network grant of a multicast source (concept 31, 8.4 and 11.6) by keyboard (rule 8): the
// check says the address needs a grant, «Hinzufügen» stores the source and shows the proposal as
// the next step, which says what it opens (the group with its port) before «Freigeben»; Tab from
// its sentence reaches the way to the companion, then «Freigeben», Enter grants. In «Einstellungen» the grant stands in the
// source's collapsed group, «Entziehen» asks first and revokes; the source waits for a grant
// again. The e2e server runs without a companion and without any stream: the step names the
// missing companion (switching it: admin-tv-companion.spec.ts), and nothing is ever received.
const MULTICAST = 'E2E Multicast';

test('grant the multicast group of a new source and revoke it by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await page.goto('/admin');
    await page.goto('/admin/tv?tab=programmdaten');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

    const add = page.getByRole('button', { name: 'Programmquelle hinzufügen' });
    await expect(add).toBeVisible();
    await resetFocus(page);
    await tabTo(page, add);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Quelle hinzufügen' });
    await expectFocusOn(page, dialog.getByRole('textbox', { name: /^Name/ }));
    await page.keyboard.type(MULTICAST);
    await page.keyboard.press('Tab');
    await expectFocusOn(page, dialog.getByRole('textbox', { name: /^Adresse oder Datei/ }));
    await page.keyboard.type('udp://@239.1.1.1:5000');
    await expect(
      dialog.getByText(
        'Erkannt: ein Multicast-Stream mit einem Sender. Nach dem Hinzufügen fragt Slouchcat nach der Freigabe für 1 Multicast-Gruppe.',
      ),
    ).toBeVisible();
    await tabTo(page, dialog.getByRole('button', { name: 'Hinzufügen' }), 8);
    await page.keyboard.press('Enter');

    // The next step: the proposal, with what it opens before its buttons.
    const step = page.getByRole('dialog', { name: `Netzwerkfreigabe für ${MULTICAST}` });
    const intro = step.getByText(new RegExp(`^${MULTICAST} ist hinzugefügt\\. `));
    await expectFocusOn(page, intro);
    const proposal = step.getByRole('region', { name: 'Multicast-Gruppen' });
    await expect(
      proposal.getByText(
        'Freigeben öffnet 1 Multicast-Gruppe: 239.1.1.1, Port 5000, für 1 Sender.',
      ),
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
    // The step «ist hinzugefügt»: «Ersten Sender abspielen» (K31-F-53) takes the focus, so the
    // picture is one Enter away (package 14.5: inside the dialog).
    const done = page.getByRole('dialog', { name: `«${MULTICAST}» ist hinzugefügt` });
    await expectFocusOn(page, done.getByRole('link', { name: 'Ersten Sender abspielen' }));
    await expectVisibleFocus(page);
    await page.keyboard.press('Escape');
    await expect(done).toHaveCount(0);
    await expect(
      page.getByText(
        `${MULTICAST} ist hinzugefügt. Die Multicast-Gruppen von ${MULTICAST} sind freigegeben.`,
      ),
    ).toBeVisible();
    await expect(page.getByText(`${MULTICAST} wartet auf eine Netzwerkfreigabe`)).toHaveCount(0);

    // «Einstellungen» by arrows; the grant stands in the collapsed group of its source.
    const sources = page.getByRole('tab', { name: 'Quellen' });
    await resetFocus(page);
    await tabTo(page, sources, 30);
    // «Sender», «Gruppen», «Programmdaten», «Einstellungen».
    await page.keyboard.press('ArrowRight');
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

// An Xtream login (concept 31, section 10, 11.6, K31-F-05; plan B.18) by keyboard (rule 8). No
// panel exists in e2e (B.32): the check of the address is answered from the page as the server
// answers a login with Xtream marks (server and user, never the password). The proposal names
// server and user, the field is cleared, and the password is nowhere in the document, the address
// bar or the page's storage; «Hinzufügen» sends the address with `asXtream` to the real server,
// which cannot reach `panel.example`. «Xtream-Zugang eingeben» then shows server, user and a
// password field; after the refused login the password stands only in its own field.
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
    await page.goto('/admin/tv?tab=programmdaten');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    const add = page.getByRole('button', { name: 'Programmquelle hinzufügen' });
    await expect(add).toBeVisible();
    await resetFocus(page);
    await tabTo(page, add);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Quelle hinzufügen' });
    await expectFocusOn(page, dialog.getByRole('textbox', { name: /^Name/ }));
    await page.keyboard.type(XTREAM);
    await page.keyboard.press('Tab');
    const address = dialog.getByRole('textbox', { name: /^Adresse oder Datei/ });
    await expectFocusOn(page, address);
    await page.keyboard.type(`http://panel.example/get.php?username=user&password=${SECRET}`);
    // An address with a password is checked once the focus leaves the field, never while typing.
    await page.waitForTimeout(1_000);
    await expect(dialog.getByText('Xtream-Zugang erkannt')).toHaveCount(0);
    await page.keyboard.press('Tab');

    // The proposal: server and user; the field is cleared, the focus stays where Tab put it.
    await expect(dialog.getByText('Xtream-Zugang erkannt')).toBeVisible();
    await expect(
      dialog.getByText(/^Server http:\/\/panel\.example, Benutzer user\. /),
    ).toBeVisible();
    await expect(address).toHaveValue('');
    await expectFocusOn(page, dialog.getByRole('button', { name: 'Datei wählen …' }));
    expect(await leaks(page, SECRET)).toBe(false);
    // A login has no count before «Hinzufügen»: «Auswählen …» is preselected (package 14.5);
    // ↑ in the choice takes «Alles übernehmen».
    const choose = dialog.getByRole('radio', { name: /^Auswählen …/ });
    await expect(choose).toBeChecked();
    await tabTo(page, choose, 10);
    await page.keyboard.press('ArrowUp');
    const takeAll = dialog.getByRole('radio', { name: /^Alles übernehmen/ });
    await expect(takeAll).toBeChecked();

    // «Hinzufügen» sends the address with asXtream; the server cannot reach the panel.
    const created = page.waitForRequest(
      (request) => request.method() === 'POST' && /\/admin\/live\/sources$/.test(request.url()),
    );
    await tabTo(page, dialog.getByRole('button', { name: 'Hinzufügen' }), 10);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    expect((await created).postDataJSON()).toMatchObject({
      name: XTREAM,
      asXtream: true,
      take: 'all',
    });
    await expect(dialog.getByRole('alert')).toBeVisible();
    expect(await leaks(page, SECRET)).toBe(false);

    // «Verwerfen», then «Xtream-Zugang eingeben»: server, user and a password field.
    await tabTo(page, dialog.getByRole('button', { name: 'Verwerfen' }), 10);
    await page.keyboard.press('Enter');
    await expect(dialog.getByText('Xtream-Zugang erkannt')).toHaveCount(0);
    await expectFocusOn(page, address);
    await tabTo(page, dialog.getByRole('button', { name: 'Xtream-Zugang eingeben' }), 6);
    await page.keyboard.press('Enter');
    const server = dialog.getByRole('textbox', { name: /^Server/ });
    await expectFocusOn(page, server);
    await expect(address).toHaveCount(0);
    await page.keyboard.type('http://panel.example:8080');
    await page.keyboard.press('Tab');
    await expectFocusOn(page, dialog.getByRole('textbox', { name: /^Benutzer/ }));
    await page.keyboard.type('user');
    await page.keyboard.press('Tab');
    const password = dialog.getByLabel(/^Passwort/);
    await expectFocusOn(page, password);
    await expect(password).toHaveAttribute('type', 'password');
    await page.keyboard.type('pw-FAKE');
    await page.keyboard.press('Enter');
    await expect(dialog.getByRole('alert')).toBeVisible();
    expect(await leaks(page, 'pw-FAKE')).toBe(false);
    await expect(page.locator('body')).not.toContainText('{{');

    // Escape closes onto its button; nothing was stored.
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, add);
    await expect(page.getByRole('rowheader', { name: XTREAM })).toHaveCount(0);
    expect(await leaks(page, 'pw-FAKE')).toBe(false);
    await resetFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});
