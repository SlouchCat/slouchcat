import { CSRF } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { addListFile, removeSources } from './livetv';

// /admin/tv «Sender» and «Einstellungen» (concept 31, 11.6 and 7.2) by keyboard (rule 8) against
// the real administration API, without a stream (build plan B.32): a list file with three
// channels under `.example` names comes in through the API; ←/→ move between the tabs (and the
// address follows), the search narrows the table, Space switches a channel off, ↓ goes to the same
// switch of the next row, «Bereithalten» of a source with one slot is refused with its reason,
// two selected channels switch on together, a selected one goes into a group too («Zu Gruppe
// hinzufügen …», package 10), «Bearbeiten» changes name, number and groups (Escape returns the
// focus), and «Einstellungen» saves the source's reception slots, «Schnelles Zappen» (chosen
// by arrow key, it survives a reload) and the run-on with one «Speichern». Visible focus, no focus
// trap, Back leaves.

const SOURCE = 'E2E Kanäle';

const ZAPPING = ['off', 'next', 'direction', 'both'] as const;

interface Settings {
  lingerSeconds: number;
  maxWarm: number;
  zapping: (typeof ZAPPING)[number];
  pauseMinutes: number;
  pauseBudgetGb: number;
  pauseStore: { dir: string; state: string; active: number };
}

test('switch, select, edit channels and save the settings by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  const before = await owner.get('/api/v1/admin/live/settings');
  expect(before.status(), await before.text()).toBe(200);
  const settings = (await before.json()) as Settings;
  try {
    await addListFile(owner, SOURCE);
    await page.goto('/admin');
    await page.goto('/admin/tv');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

    // The tabs by arrows: Tab reaches the selected one («Übersicht», the default), → → selects
    // «Sender», the address follows.
    const overview = page.getByRole('tab', { name: 'Übersicht' });
    await resetFocus(page);
    await tabTo(page, overview, 30);
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    const channels = page.getByRole('tab', { name: 'Sender' });
    await expectFocusOn(page, channels);
    await expect(channels).toHaveAttribute('aria-selected', 'true');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=sender$/);

    // The search narrows the list on the server.
    const search = page.getByRole('textbox', { name: /^Suchen/ });
    await tabTo(page, search, 6);
    await page.keyboard.type('E2E');
    const table = page.getByRole('table', { name: 'Sender' });
    await expect(page.getByText('3 Sender', { exact: true })).toBeVisible();
    await expect(table.getByRole('rowheader')).toHaveText(['E2E Eins', 'E2E Zwei', 'E2E Drei']);
    // The column «Gruppen» names the groups the list brought.
    const row = (name: string) =>
      table.getByRole('row').filter({ has: page.getByRole('rowheader', { name }) });
    await expect(row('E2E Eins')).toContainText('E2E Nachrichten');
    await expect(row('E2E Drei')).toContainText('E2E Sport');

    // Space switches «E2E Eins» off at once; ↓ goes to the same switch of the next row.
    const eins = table.getByRole('switch', { name: 'E2E Eins eingeschaltet' });
    await tabTo(page, eins, 30);
    await expect(eins).toBeChecked();
    await page.keyboard.press('Space');
    await expect(page.getByText('E2E Eins ist ausgeschaltet.')).toBeVisible();
    await expect(eins).not.toBeChecked();
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, table.getByRole('switch', { name: 'E2E Zwei eingeschaltet' }));
    await expectVisibleFocus(page);

    // A list from a file has one reception slot: keeping a channel warm needs slots minus one.
    await page.keyboard.press('Tab');
    const warm = table.getByRole('switch', { name: 'E2E Zwei bereithalten' });
    await expectFocusOn(page, warm);
    await page.keyboard.press('Space');
    await expect(
      page.getByText(
        'Bereithalten geht je Zugang nur für so viele Sender, wie er Empfangsplätze hat, weniger einen.',
      ),
    ).toBeVisible();
    await expect(warm).not.toBeChecked();

    // Two selected channels switch on together.
    await resetFocus(page);
    await tabTo(page, table.getByRole('checkbox', { name: 'E2E Eins auswählen' }), 40);
    await page.keyboard.press('Space');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, table.getByRole('checkbox', { name: 'E2E Drei auswählen' }));
    await page.keyboard.press('Space');
    await expect(page.getByText('2 ausgewählt')).toBeVisible();
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Einschalten', exact: true }), 40);
    await page.keyboard.press('Enter');
    await expect(page.getByText('2 Sender geändert.')).toBeVisible();
    await expect(eins).toBeChecked();

    // «Zu Gruppe hinzufügen …»: «E2E Drei» goes into «E2E Nachrichten» too; Escape closes the
    // dialog onto its button first.
    await resetFocus(page);
    await tabTo(page, table.getByRole('checkbox', { name: 'E2E Drei auswählen' }), 40);
    await page.keyboard.press('Space');
    await expect(page.getByText('1 ausgewählt')).toBeVisible();
    const addToGroup = page.getByRole('button', { name: 'Zu Gruppe hinzufügen …' });
    await resetFocus(page);
    await tabTo(page, addToGroup, 40);
    await page.keyboard.press('Enter');
    const groupDialog = page.getByRole('dialog', { name: '1 Sender zu einer Gruppe hinzufügen' });
    await expect(groupDialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(groupDialog).toHaveCount(0);
    await expectFocusOn(page, addToGroup);
    await page.keyboard.press('Enter');
    const groupSelect = groupDialog.getByRole('combobox', { name: 'Gruppe' });
    await tabTo(page, groupSelect, 4);
    await expectVisibleFocus(page);
    await groupSelect.selectOption({ label: 'E2E Nachrichten' });
    await tabTo(page, groupDialog.getByRole('button', { name: 'Hinzufügen' }), 4);
    await page.keyboard.press('Enter');
    await expect(groupDialog).toHaveCount(0);
    await expect(page.getByText('1 Sender geändert.')).toBeVisible();
    await expect(row('E2E Drei')).toContainText('E2E Nachrichten');
    await expect(row('E2E Drei')).toContainText('E2E Sport');

    // «Bearbeiten»: Escape closes onto the row's button; then own name and number by Enter.
    const edit = table.getByRole('button', { name: 'E2E Zwei bearbeiten' });
    await resetFocus(page);
    await tabTo(page, edit, 60);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'E2E Zwei bearbeiten' });
    const own = dialog.getByRole('textbox', { name: /^Eigener Name/ });
    await expectFocusOn(page, own);
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, edit);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, own);
    await page.keyboard.type('E2E Zwo');
    await page.keyboard.press('Tab');
    await expectFocusOn(page, dialog.getByRole('textbox', { name: /^Nummer/ }));
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type('950');
    // The groups are checkboxes: Space takes «E2E Zwei» out of «E2E Nachrichten» and puts it
    // into «E2E Sport»; Enter in the number saves.
    const news = dialog.getByRole('checkbox', { name: 'E2E Nachrichten' });
    await tabTo(page, news, 4);
    await expect(news).toBeChecked();
    await page.keyboard.press('Space');
    await expect(news).not.toBeChecked();
    const sport = dialog.getByRole('checkbox', { name: 'E2E Sport' });
    await tabTo(page, sport, 4);
    await page.keyboard.press('Space');
    await expect(sport).toBeChecked();
    await expectVisibleFocus(page);
    await dialog.getByRole('textbox', { name: /^Nummer/ }).focus();
    await page.keyboard.press('Enter');
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText('E2E Zwo ist gespeichert.')).toBeVisible();
    // The list follows the number: «E2E Zwo» is last now, in «E2E Sport» only.
    await expect(table.getByRole('rowheader')).toHaveText(['E2E Eins', 'E2E Drei', 'E2E Zwo']);
    await expect(row('E2E Zwo')).toContainText('E2E Sport');
    await expect(row('E2E Zwo')).not.toContainText('E2E Nachrichten');

    // «Einstellungen» by →: the run-on, saved with «Speichern».
    await resetFocus(page);
    await tabTo(page, channels, 30);
    await page.keyboard.press('ArrowRight');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=gruppen$/);
    await page.keyboard.press('ArrowRight');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=programmdaten$/);
    await page.keyboard.press('ArrowRight');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=einstellungen$/);
    // The first card holds the reception slots of the source, saved with the same «Speichern».
    const slots = page.getByRole('textbox', { name: 'Plätze von E2E Kanäle' });
    await tabTo(page, slots, 6);
    await expect(slots).toHaveValue('1');
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type('2');
    // «Schnelles Zappen» comes first in «Empfang ohne Zuschauer»: ↑ picks the level above (↓ from
    // the first one).
    const zapping = page.getByRole('combobox', { name: 'Schnelles Zappen' });
    await tabTo(page, zapping, 6);
    await expectVisibleFocus(page);
    await expect(zapping).toHaveValue(settings.zapping);
    const index = ZAPPING.indexOf(settings.zapping);
    const chosen = index === 0 ? ZAPPING[1] : ZAPPING[index - 1];
    await page.keyboard.press(index === 0 ? 'ArrowDown' : 'ArrowUp');
    await expect(zapping).toHaveValue(chosen);
    const linger = page.getByRole('textbox', { name: 'Nachlauf in Sekunden' });
    await tabTo(page, linger, 6);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type(String(settings.lingerSeconds === 90 ? 91 : 90));
    await tabTo(page, page.getByRole('button', { name: 'Speichern' }), 10);
    await page.keyboard.press('Enter');
    await expect(page.getByText('Die Einstellungen sind gespeichert.')).toBeVisible();
    await expect(page.getByRole('group', { name: SOURCE })).toHaveAccessibleDescription(
      '0 von 2 belegt',
    );
    const stored = await owner.get('/api/v1/admin/live/sources');
    const { sources } = (await stored.json()) as { sources: { name: string; slots: number }[] };
    expect(sources.find((source) => source.name === SOURCE)?.slots).toBe(2);
    // The chosen level is stored: it survives a reload.
    await page.reload();
    await expect(page.getByRole('combobox', { name: 'Schnelles Zappen' })).toHaveValue(chosen);
    await expect(page.locator('#content')).not.toContainText('{{');

    await resetFocus(page);
    await expectNoFocusTrap(page);

    // Back leaves the page: the tabs replaced their entries.
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    // Back to the default level, so the other specs keep both neighbours warm.
    await owner.patch('/api/v1/admin/live/settings', {
      headers: CSRF,
      data: {
        lingerSeconds: settings.lingerSeconds,
        maxWarm: settings.maxWarm,
        zapping: 'both',
      },
    });
    await removeSources(owner);
  }
});

// «Pause» in «Einstellungen» (concept 31 package 11) by keyboard (rule 8) against the real
// administration API: the band is folded, Enter opens it; the longest pause and the storage are
// fields of the form, a value out of range is marked at its field and nothing is sent, «Verwerfen»
// brings the stored values back, «Speichern» stores the right ones. Read-only below: the folder the
// e2e server got by default (<cache-dir>/live-pause, a sibling of the config folder, so the state
// is «In Ordnung») and no running pause.
test('the pause settings: fold, fields, refusal at the field and saving by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  const before = await owner.get('/api/v1/admin/live/settings');
  expect(before.status(), await before.text()).toBe(200);
  const settings = (await before.json()) as Settings;
  expect(settings.pauseStore.dir).toMatch(/[/\\]cache[/\\]live-pause$/);
  expect(settings.pauseStore).toMatchObject({ state: 'ok', active: 0 });
  try {
    await page.goto('/admin');
    await page.goto('/admin/tv?tab=einstellungen');
    const band = page.getByRole('button', { name: 'Pause', exact: true });
    await expect(band).toHaveAccessibleDescription('In Ordnung');
    await resetFocus(page);
    await tabTo(page, band, 40);
    await expect(band).toHaveAttribute('aria-expanded', 'false');
    await page.keyboard.press('Enter');
    await expect(band).toHaveAttribute('aria-expanded', 'true');

    const minutes = page.getByRole('textbox', { name: 'Höchstdauer der Pause in Minuten' });
    const budget = page.getByRole('textbox', { name: 'Speicher für Pausen in GB' });
    await tabTo(page, minutes, 4);
    await expect(minutes).toHaveValue(String(settings.pauseMinutes));
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type('241');
    await expect(page.getByText('Eine ganze Zahl von 0 bis 240.')).toBeVisible();
    await expect(minutes).toHaveAttribute('aria-invalid', 'true');
    await expect(page.getByText(settings.pauseStore.dir, { exact: true })).toBeVisible();

    // A wrong value sends nothing; «Verwerfen» brings the stored values back.
    await tabTo(page, page.getByRole('button', { name: 'Speichern' }), 10);
    await page.keyboard.press('Enter');
    const unchanged = (await (await owner.get('/api/v1/admin/live/settings')).json()) as Settings;
    expect(unchanged.pauseMinutes).toBe(settings.pauseMinutes);
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Verwerfen' }), 60);
    await page.keyboard.press('Enter');
    await expect(minutes).toHaveValue(String(settings.pauseMinutes));
    await expect(minutes).not.toHaveAttribute('aria-invalid', 'true');

    const wantMinutes = settings.pauseMinutes === 45 ? 46 : 45;
    const wantBudget = settings.pauseBudgetGb === 12 ? 13 : 12;
    await resetFocus(page);
    await tabTo(page, minutes, 60);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type(String(wantMinutes));
    await page.keyboard.press('Tab');
    await expectFocusOn(page, budget);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type(String(wantBudget));
    await tabTo(page, page.getByRole('button', { name: 'Speichern' }), 10);
    await page.keyboard.press('Enter');
    await expect(page.getByText('Die Einstellungen sind gespeichert.')).toBeVisible();
    const stored = (await (await owner.get('/api/v1/admin/live/settings')).json()) as Settings;
    expect(stored).toMatchObject({ pauseMinutes: wantMinutes, pauseBudgetGb: wantBudget });
    await expect(page.locator('#content')).not.toContainText('{{');

    await resetFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await owner.patch('/api/v1/admin/live/settings', {
      headers: CSRF,
      data: { pauseMinutes: settings.pauseMinutes, pauseBudgetGb: settings.pauseBudgetGb },
    });
  }
});
