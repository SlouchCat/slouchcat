import type { APIRequestContext, Locator, Page } from '@playwright/test';
import { adminArea, adminEntry } from './admin';
import { CSRF } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import {
  addListFile,
  addOfferListFile,
  expectBarStaysOnFocus,
  expectRowInBand,
  expectResultAtBottom,
  focusedRowBand,
  measurePlace,
  groupChannels,
  groupIdOf,
  inWindow,
  pointAt,
  pressBox,
  pressInBand,
  removeSources,
  scrollToEnd,
  scrollToY,
  scrollUpFromEnd,
  scrollYOf,
  settle,
  settleList,
  topOf,
} from './livetv';

// /admin/tv «Alle Kanäle» (concept 31 package 14, 20.3.5 to 20.3.8) and «Einstellungen» (11.6, 7.2) by
// keyboard (rule 8) against the real administration API, without a stream (build plan B.32). A
// list file with 300 invented channels under `.example` addresses comes in through the API; the
// page reads it in windows. ←/→ move between the tabs (the address follows); the search narrows
// the list on the server; the list is one Tab stop in which ↑/↓, Page up/down, Home and End keep
// the column; Space chooses a row, Shift+Space the range; Tab from the list reaches the bulk bar
// at the bottom of the window; «Alle n Treffer auswählen» chooses beyond the loaded rows; a
// refused action of the bar stands in the bar, one of a row under the row, both until closed;
// dialogs close with Escape onto their button; a facet narrows and its chip undoes it. «Einstellungen» saves the source's
// reception slots, «Schnelles Zappen» and the run-on with one «Speichern». Visible focus, no focus
// trap, Back leaves.

const SOURCE = 'E2E Kanäle';
const BIG = 'E2E Viele';
const BIG_COUNT = 300;

const ZAPPING = ['off', 'next', 'direction', 'both'] as const;

interface Settings {
  lingerSeconds: number;
  maxWarm: number;
  zapping: (typeof ZAPPING)[number];
  pauseMinutes: number;
  pauseBudgetGb: number;
  pauseStore: { dir: string; state: string; active: number };
}

/** The accessible name of the focused box (react-aria puts it on the input or its label). */
const focusedLabel = (page: Page) =>
  page.evaluate(() => {
    const active = document.activeElement;
    return (
      active?.getAttribute('aria-label') ??
      active?.closest('[aria-label]')?.getAttribute('aria-label') ??
      `${active?.tagName ?? ''}`
    );
  });

/**
 * Tab until the focus is inside `region` (at most `max` presses): the bar at the bottom comes
 * after the list, which is one Tab stop (its row's controls, then the bar).
 */
async function tabInto(page: Page, region: string, max = 12): Promise<void> {
  for (let i = 0; i < max; i += 1) {
    await page.keyboard.press('Tab');
    const inside = await page.evaluate(
      (name) => !!document.activeElement?.closest(`[role="region"][aria-label="${name}"]`),
      region,
    );
    if (inside) return;
  }
  throw new Error(`Tab did not reach ${region}`);
}

/** Shift+Tab until `locator` has the focus (at most `max` presses). */
async function shiftTabTo(page: Page, locator: Locator, max = 12): Promise<void> {
  for (let i = 0; i < max; i += 1) {
    if (await locator.evaluate((node) => node === document.activeElement)) return;
    await page.keyboard.press('Shift+Tab');
  }
  await expect(locator).toBeFocused();
}

/**
 * Into the list by Tab (one stop: the row last focused), then Home and ↓ to the box of row
 * `row` (1-based) of the list.
 */
async function toBox(page: Page, table: Locator, row: number): Promise<void> {
  await resetFocus(page);
  for (let i = 0; i < 90; i += 1) {
    await page.keyboard.press('Tab');
    if (await table.evaluate((node) => node.contains(document.activeElement))) break;
  }
  await expect(table.locator(':focus')).toHaveCount(1);
  // The row's first control is its box; Home keeps that column.
  await page.keyboard.press('Home');
  for (let i = 1; i < row; i += 1) await page.keyboard.press('ArrowDown');
}

/**
 * From the administration's overview through the sidebar's tree to «Fernsehen» by arrows, then by
 * → along its tabs to `tab` (`steps` to the right of «Übersicht»). One `goto` only: a second one
 * right after the first is aborted by Firefox under load (NS_BINDING_ABORTED).
 */
async function openTv(page: Page, tab?: { name: string; steps: number }): Promise<void> {
  await page.goto('/admin');
  await expect(page.getByRole('heading', { level: 1, name: 'Alles im Blick' })).toBeVisible();
  await resetFocus(page);
  await tabTo(page, adminEntry(page, 'Übersicht'));
  await page.keyboard.press('ArrowDown');
  const media = adminArea(page, 'Medien');
  await expectFocusOn(page, media);
  if ((await media.getAttribute('aria-expanded')) !== 'true') await page.keyboard.press('Enter');
  await expect(media).toHaveAttribute('aria-expanded', 'true');
  const entry = adminEntry(page, 'Fernsehen');
  for (let presses = 0; presses < 15; presses += 1) {
    if (await entry.evaluate((element) => element === document.activeElement)) break;
    await page.keyboard.press('ArrowDown');
  }
  await expectFocusOn(page, entry);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/admin\/tv$/);
  await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
  if (!tab) return;
  await resetFocus(page);
  await tabTo(page, page.getByRole('tab', { name: 'Übersicht' }), 30);
  for (let i = 0; i < tab.steps; i += 1) await page.keyboard.press('ArrowRight');
  await expect(page.getByRole('tab', { name: tab.name })).toHaveAttribute('aria-selected', 'true');
}

/**
 * Chooses or clears a value of a facet by keyboard: «Filter» opens the column (folded at 1280 px),
 * Enter opens the facet, Space flips the value.
 */
async function flipFacetValue(page: Page, facet: string, value: RegExp): Promise<void> {
  const toggle = page.getByRole('button', { name: 'Filter', exact: true });
  await resetFocus(page);
  await tabTo(page, toggle, 40);
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') await page.keyboard.press('Enter');
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  const head = page
    .getByRole('button', { name: new RegExp(`^${facet}`) })
    .and(page.locator('[aria-expanded]'));
  await tabTo(page, head, 30);
  if ((await head.getAttribute('aria-expanded')) !== 'true') await page.keyboard.press('Enter');
  const box = page.getByRole('group', { name: facet }).getByRole('checkbox', { name: value });
  await tabTo(page, box, 12);
  await page.keyboard.press('Space');
}

test('the channel list: search, one Tab stop, selection, bulk bar and dialogs by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addOfferListFile(owner, BIG, BIG_COUNT);
    await openTv(page);

    // The tabs by arrows: Tab reaches the selected one («Übersicht»), → → selects «Alle Kanäle».
    const overview = page.getByRole('tab', { name: 'Übersicht' });
    await resetFocus(page);
    await tabTo(page, overview, 30);
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    const channels = page.getByRole('tab', { name: 'Alle Kanäle' });
    await expectFocusOn(page, channels);
    await expect(page).toHaveURL(/\/admin\/tv\?tab=sender$/);

    // The search narrows on the server; the hit count stands in the head.
    const search = page.getByRole('searchbox', { name: /^Suchen/ });
    await tabTo(page, search, 6);
    await page.keyboard.type('E2E Kanal');
    // The search follows the typing after a pause: its chip says it is applied.
    await expect(page.getByRole('button', { name: 'Suche «E2E Kanal» entfernen' })).toBeVisible();
    // The address keeps the search (replaced: Back still leaves the page, see the end).
    await expect(page).toHaveURL(/\/admin\/tv\?tab=sender&q=E2E(%20|\+)Kanal$/);
    await expect(page.getByText(`${BIG_COUNT} Kanäle`, { exact: true })).toBeVisible();
    const table = page.getByRole('table', { name: 'Kanäle im Fernsehen' });
    const box = (n: string) => table.getByRole('checkbox', { name: `E2E Kanal ${n} auswählen` });
    await expect(box('001')).toBeVisible();
    // A finished bulk action puts the lost focus on a row only once the lists came anew
    // (useChannelBulk `refresh`), after its message shows. Started before that, resetFocus is
    // followed by it, and Tab moves on from that row's box to its next control.
    const focusBackInList = () => expect(table.locator(':focus')).toHaveCount(1);

    // One Tab stop: Tab from the head reaches the first row's box; End, Home and Page down keep
    // the column, also to rows not loaded yet.
    await tabTo(page, box('001'), 40);
    await expectVisibleFocus(page);
    await page.keyboard.press('End');
    await expectFocusOn(page, box('300 HD'));
    await page.keyboard.press('Home');
    await expectFocusOn(page, box('001'));
    await page.keyboard.press('PageDown');
    await expect
      .poll(() => focusedLabel(page))
      .toMatch(/^E2E Kanal (0[1-9]\d|00[2-9]).* auswählen$/);
    await page.keyboard.press('Home');
    await expectFocusOn(page, box('001'));

    // Space chooses, ↓ ↓ and Shift+Space choose the range: three chosen.
    await page.keyboard.press('Space');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, box('003'));
    await page.keyboard.press('Shift+Space');
    const bar = page.getByRole('region', { name: 'Aktionen für die Auswahl' });
    await expect(bar.getByText('3 ausgewählt')).toBeVisible();
    await expect(box('002')).toBeChecked();

    // Tab from the list reaches the bar at the bottom. «Bereithalten» on a source with one slot
    // is refused in the bar until closed; closing returns the focus to the action.
    await tabInto(page, 'Aktionen für die Auswahl');
    const warm = bar.getByRole('button', { name: 'Bereithalten', exact: true });
    await tabTo(page, warm, 12);
    await page.keyboard.press('Enter');
    const refusal = bar.getByRole('alert');
    await expect(refusal).toContainText('Bereithalten abgelehnt.');
    await shiftTabTo(page, refusal.getByRole('button', { name: 'Schliessen' }), 12);
    await page.keyboard.press('Enter');
    await expect(refusal).toHaveCount(0);
    await expectFocusOn(page, warm);

    // «Ausschalten» asks only while someone watches: nobody does, so it runs at once.
    const off = bar.getByRole('button', { name: 'Ausschalten', exact: true });
    await shiftTabTo(page, off, 12);
    await page.keyboard.press('Enter');
    await expect(page.getByText('3 Kanäle ausgeschaltet.')).toBeVisible();
    await expect(
      table.getByRole('switch', { name: 'E2E Kanal 002 eingeschaltet' }),
    ).not.toBeChecked();
    await focusBackInList();

    // A dialog of the bar closes with Escape onto its button.
    await toBox(page, table, 4);
    await expectFocusOn(page, box('004'));
    await page.keyboard.press('Space');
    await tabInto(page, 'Aktionen für die Auswahl');
    const numbering = bar.getByRole('button', { name: 'Nummerieren …' });
    await tabTo(page, numbering, 12);
    await page.keyboard.press('Enter');
    const numberDialog = page.getByRole('dialog', { name: '1 Kanal nummerieren' });
    await expect(numberDialog).toBeVisible();
    await expect(numberDialog.getByText('Vorschau')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(numberDialog).toHaveCount(0);
    await expectFocusOn(page, numbering);

    // The head box chooses the loaded rows; «Alle 300 Treffer auswählen» all hits of the search.
    // They go into a new group in one request: the group picker takes a new name.
    const head = page.getByRole('checkbox', { name: 'Geladene auswählen' });
    await resetFocus(page);
    await tabTo(page, head, 90);
    await page.keyboard.press('Space');
    const allHits = bar.getByRole('button', { name: `Alle ${BIG_COUNT} Treffer auswählen` });
    await tabTo(page, allHits, 16);
    await page.keyboard.press('Enter');
    await expect(bar.getByText(`${BIG_COUNT} ausgewählt`)).toBeVisible();
    // The pressed link left with the offer; Tab goes on from the bar's head.
    const toGroup = bar.getByRole('button', { name: 'Zu Kanalliste …' });
    await resetFocus(page);
    await tabTo(page, toGroup, 80);
    await page.keyboard.press('Enter');
    const groupDialog = page.getByRole('dialog', {
      name: `${BIG_COUNT} Kanäle zu einer Kanalliste hinzufügen`,
    });
    const picker = groupDialog.getByRole('combobox', { name: 'Kanalliste' });
    await expectFocusOn(page, picker);
    await page.keyboard.type('E2E Alle');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    await expect(picker).toHaveValue('Neue Kanalliste «E2E Alle»');
    await tabTo(
      page,
      groupDialog.getByRole('button', { name: `Kanalliste anlegen und ${BIG_COUNT} hinzufügen` }),
      6,
    );
    await page.keyboard.press('Enter');
    await expect(groupDialog).toHaveCount(0);
    await expect(page.getByText(`${BIG_COUNT} Kanäle in «E2E Alle».`)).toBeVisible();
    expect(await groupChannels(owner, await groupIdOf(owner, 'E2E Alle'))).toHaveLength(BIG_COUNT);
    await focusBackInList();

    // A refused switch of a row stands under the row until closed; the focus goes back to it.
    const rowWarm = table.getByRole('switch', { name: 'E2E Kanal 005 bereithalten' });
    await toBox(page, table, 5);
    await expectFocusOn(page, box('005'));
    await tabTo(page, rowWarm, 8);
    await page.keyboard.press('Space');
    // The notice stands in the row of the switch (under the channel's name).
    const rowAlert = table.getByRole('alert');
    await expect(rowAlert).toContainText('Bereithalten abgelehnt.');
    expect(
      await rowAlert.evaluate(
        (node) =>
          node.closest('tr')?.querySelector('[aria-label]')?.getAttribute('aria-label') ?? '',
      ),
    ).toBe('E2E Kanal 005 auswählen');
    await shiftTabTo(page, rowAlert.getByRole('button', { name: 'Schliessen' }), 8);
    await page.keyboard.press('Enter');
    await expect(rowAlert).toHaveCount(0);
    await expectFocusOn(page, rowWarm);

    // «Bearbeiten» names the group of the source. Its groups are a short list of boxes; one more
    // comes from the searchable picker, a typed name makes a new group when the form is saved.
    const edit = table.getByRole('button', { name: 'Bearbeiten: E2E Kanal 005' });
    await tabTo(page, edit, 8);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'E2E Kanal 005 bearbeiten' });
    await expect(dialog.getByRole('definition').getByText('E2E Gruppe B')).toBeVisible();
    await expectFocusOn(page, dialog.getByRole('textbox', { name: /^Eigener Name/ }));
    const groupPicker = dialog.getByRole('combobox', { name: 'Kanalliste hinzufügen' });
    await tabTo(page, groupPicker, 8);
    await page.keyboard.type('E2E Neu');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    const ownGroups = dialog.getByRole('group', { name: /^Kanallisten/ });
    await expect(
      ownGroups.getByRole('checkbox', { name: 'Neue Kanalliste «E2E Neu»' }),
    ).toBeChecked();
    // The picker is empty again and keeps the focus for the next group.
    await expectFocusOn(page, groupPicker);
    await expect(groupPicker).toHaveValue('');
    await expectVisibleFocus(page);
    await tabTo(page, dialog.getByRole('button', { name: 'Speichern' }), 8);
    await page.keyboard.press('Enter');
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText(/^E2E Kanal 005 ist gespeichert\.$/)).toBeVisible();
    expect(await groupChannels(owner, await groupIdOf(owner, 'E2E Neu'))).toEqual([
      'E2E Kanal 005',
    ]);
    // Escape returns the focus to the row's button.
    await expectFocusOn(page, edit);
    await page.keyboard.press('Enter');
    await expect(dialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, edit);

    // A facet: «Zustand» opens by Enter, «Ausgeschaltet» narrows to the three switched off; the
    // chip takes it away again.
    // At 1280 px the facets fold behind «Filter» (beside the list from 1400 px).
    const toggle = page.getByRole('button', { name: 'Filter', exact: true });
    await resetFocus(page);
    await tabTo(page, toggle, 40);
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await page.keyboard.press('Enter');
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    const facet = page
      .getByRole('button', { name: /^Zustand/ })
      .and(page.locator('[aria-expanded]'));
    await tabTo(page, facet, 12);
    await page.keyboard.press('Enter');
    const offValue = page
      .getByRole('group', { name: 'Zustand' })
      .getByRole('checkbox', { name: /^Ausgeschaltet/ });
    await tabTo(page, offValue, 10);
    await page.keyboard.press('Space');
    await expect(page.getByText('3 Kanäle', { exact: true })).toBeVisible();
    const chip = page.getByRole('button', { name: 'Filter Zustand: Ausgeschaltet entfernen' });
    await tabTo(page, chip, 40);
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${BIG_COUNT} Kanäle`, { exact: true })).toBeVisible();

    // «Aus dem Fernsehen nehmen …» always shows the facts; the button names action and count.
    await toBox(page, table, 1);
    await expectFocusOn(page, box('001'));
    await page.keyboard.press('Space');
    await tabInto(page, 'Aktionen für die Auswahl');
    await tabTo(page, bar.getByRole('button', { name: 'Aus dem Fernsehen nehmen …' }), 12);
    await page.keyboard.press('Enter');
    const takeOut = page.getByRole('dialog', { name: '1 Kanal aus dem Fernsehen nehmen?' });
    await expect(takeOut.getByText('Geht verloren')).toBeVisible();
    await expectFocusOn(page, takeOut.getByRole('button', { name: 'Abbrechen' }));
    await tabTo(page, takeOut.getByRole('button', { name: '1 Kanal aus dem Fernsehen nehmen' }), 4);
    await page.keyboard.press('Enter');
    await expect(page.getByText('1 Kanal aus dem Fernsehen genommen.')).toBeVisible();
    await expect(page.getByText(`${BIG_COUNT - 1} Kanäle`, { exact: true })).toBeVisible();
    await expect(page.locator('#content')).not.toContainText('{{');
    await focusBackInList();

    await resetFocus(page);
    await expectNoFocusTrap(page);

    // Back leaves the page: the tabs replaced their entries.
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    await removeSources(owner);
  }
});

test('a channel leaves television with its last list only after the question @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    // Three channels, each in the list of its group.
    await addOfferListFile(owner, BIG, 3);
    await openTv(page, { name: 'Alle Kanäle', steps: 3 });
    const table = page.getByRole('table', { name: 'Kanäle im Fernsehen' });
    await expect(page.getByText('3 Kanäle', { exact: true })).toBeVisible();
    const question = page.getByRole('dialog', { name: '1 Kanal verlässt das Fernsehen' });
    const cancel = question.getByRole('button', { name: 'Abbrechen' });
    const goOn = question.getByRole('button', { name: 'Speichern und herausnehmen' });

    // In the dialog of a channel: its only list unticked.
    await toBox(page, table, 1);
    await tabTo(page, table.getByRole('button', { name: 'Bearbeiten: E2E Kanal 001' }), 8);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'E2E Kanal 001 bearbeiten' });
    const own = dialog.getByRole('group', { name: /^Kanallisten/ }).getByRole('checkbox');
    await expect(own).toHaveCount(1);
    await tabTo(page, own, 8);
    await page.keyboard.press('Space');
    await expect(
      dialog.getByText('Ohne Kanalliste ist der Kanal nicht mehr im Fernsehen.'),
    ).toBeVisible();
    const store = dialog.getByRole('button', { name: 'Speichern' });
    await tabTo(page, store, 8);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, cancel);
    await expectVisibleFocus(page);
    // Escape closes the question alone; the form stands as it was.
    await page.keyboard.press('Escape');
    await expect(question).toHaveCount(0);
    await expect(own).not.toBeChecked();
    await expectFocusOn(page, store);
    await page.keyboard.press('Enter');
    await tabTo(page, goOn, 3);
    await page.keyboard.press('Enter');
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText('1 Kanal aus dem Fernsehen genommen.')).toBeVisible();
    await expect(page.getByText('2 Kanäle', { exact: true })).toBeVisible();

    // With the bar: «Aus Kanalliste …», the only list of the channel.
    await toBox(page, table, 1);
    await page.keyboard.press('Space');
    await tabInto(page, 'Aktionen für die Auswahl');
    const bar = page.getByRole('region', { name: 'Aktionen für die Auswahl' });
    await tabTo(page, bar.getByRole('button', { name: 'Aus Kanalliste …' }), 12);
    await page.keyboard.press('Enter');
    const out = page.getByRole('dialog', { name: '1 Kanal aus einer Kanalliste nehmen' });
    await expectFocusOn(page, out.getByRole('combobox', { name: 'Kanalliste' }));
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    const take = out.getByRole('button', { name: 'Aus der Kanalliste nehmen' });
    await tabTo(page, take, 6);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, cancel);
    await page.keyboard.press('Enter');
    await expect(question).toHaveCount(0);
    await expectFocusOn(page, take);
    await page.keyboard.press('Enter');
    await tabTo(page, goOn, 3);
    await page.keyboard.press('Enter');
    await expect(out).toHaveCount(0);
    await expect(page.getByText(/^1 Kanal aus «E2E Gruppe .» genommen\.$/)).toBeVisible();
    await expect(page.getByText('1 Kanal', { exact: true })).toBeVisible();
    await expect(table.locator(':focus')).toHaveCount(1);
    await expect(page.locator('#content')).not.toContainText('{{');
    await resetFocus(page);
    await expectNoFocusTrap(page);
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    await removeSources(owner);
  }
});

test('the selection across a filter change: what still matches stays, «all hits» narrows or is lifted @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addOfferListFile(owner, BIG, BIG_COUNT);
    await openTv(page, { name: 'Alle Kanäle', steps: 3 });
    const table = page.getByRole('table', { name: 'Kanäle im Fernsehen' });
    const box = (n: string) => table.getByRole('checkbox', { name: `E2E Kanal ${n} auswählen` });
    const bar = page.getByRole('region', { name: 'Aktionen für die Auswahl' });
    // The bar's line after a filter change, said politely.
    const status = bar.getByRole('status');
    const quality = 'Qualität im Namen';
    await expect(page.getByText(`${BIG_COUNT} Kanäle`, { exact: true })).toBeVisible();

    // Chosen one by one: 001 and 010 HD. The quality «HD» keeps 010 HD and drops 001; the page
    // asked the server for exactly these two in the list's own request.
    await toBox(page, table, 1);
    await expectFocusOn(page, box('001'));
    await page.keyboard.press('Space');
    for (let i = 1; i < 10; i += 1) await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, box('010 HD'));
    await page.keyboard.press('Space');
    await expect(bar.getByText('2 ausgewählt', { exact: true })).toBeVisible();
    await flipFacetValue(page, quality, /^HD\b/);
    await expect(page.getByText('30 Kanäle', { exact: true })).toBeVisible();
    await expect(status).toHaveText(
      '1 ausgewählter Kanal passt nicht zum neuen Filter und ist abgewählt; 1 bleibt ausgewählt.',
    );
    await expect(bar.getByText('1 ausgewählt', { exact: true })).toBeVisible();
    await expect(box('010 HD')).toBeChecked();

    // «Auswahl aufheben», the filter off again: nothing chosen, nothing said.
    const clear = bar.getByRole('button', { name: 'Auswahl aufheben' });
    await resetFocus(page);
    await tabTo(page, clear, 80);
    await page.keyboard.press('Enter');
    await expect(bar).toHaveCount(0);
    const chip = page.getByRole('button', { name: `Filter ${quality}: HD entfernen` });
    await resetFocus(page);
    await tabTo(page, chip, 80);
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${BIG_COUNT} Kanäle`, { exact: true })).toBeVisible();

    // «Alle 300 Treffer auswählen», 020 HD taken out by hand: 299 chosen.
    const head = page.getByRole('checkbox', { name: 'Geladene auswählen' });
    await resetFocus(page);
    await tabTo(page, head, 90);
    await page.keyboard.press('Space');
    await tabTo(page, bar.getByRole('button', { name: `Alle ${BIG_COUNT} Treffer auswählen` }), 16);
    await page.keyboard.press('Enter');
    await expect(bar.getByText(`${BIG_COUNT} ausgewählt`, { exact: true })).toBeVisible();
    await toBox(page, table, 20);
    await expectFocusOn(page, box('020 HD'));
    await page.keyboard.press('Space');
    await expect(bar.getByText(`${BIG_COUNT - 1} ausgewählt`, { exact: true })).toBeVisible();

    // A narrowing filter keeps «all hits» with the exception: 30 hits without 020 HD are 29.
    await flipFacetValue(page, quality, /^HD\b/);
    await expect(page.getByText('30 Kanäle', { exact: true })).toBeVisible();
    await expect(status).toHaveText(
      '270 ausgewählte Kanäle passen nicht zum neuen Filter und sind abgewählt; 29 bleiben ausgewählt.',
    );
    await expect(bar.getByText('29 ausgewählt', { exact: true })).toBeVisible();
    await expect(bar.getByText('Alle Treffer dieses Filters, ohne 1 abgewählten.')).toBeVisible();
    await expect(box('020 HD')).not.toBeChecked();
    await expect(box('030 HD')).toBeChecked();

    // A widening change: the old hits cannot be named any more, so the selection is lifted.
    await resetFocus(page);
    await tabTo(page, chip, 80);
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${BIG_COUNT} Kanäle`, { exact: true })).toBeVisible();
    // Nothing chosen: the bar went, its line stands where it stood until closed.
    const lifted = page.getByRole('status').filter({
      hasText: 'Die Auswahl «alle Treffer» galt für den vorherigen Filter und ist aufgehoben.',
    });
    await expect(lifted).toBeVisible();
    await expect(bar).toHaveCount(0);
    await expect(box('001')).not.toBeChecked();
    const closeLine = page.getByRole('button', { name: 'Schliessen' });
    await tabTo(page, closeLine, 80);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(lifted).toHaveCount(0);
    await expect(page.locator('#content')).not.toContainText('{{');

    await resetFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});

/** An action of the bulk bar by the pointer: its button, or below 600 px «Aktion» and «Ausführen». */
async function runBulk(page: Page, bar: Locator, key: string, label: string): Promise<void> {
  const button = bar.getByRole('button', { name: label, exact: true });
  if (await button.isVisible()) {
    await pointAt(page, button);
    return;
  }
  await bar.getByRole('combobox', { name: 'Aktion' }).selectOption(key);
  await pointAt(page, bar.getByRole('button', { name: 'Ausführen' }));
}

// The bulk bar sticks at the bottom of the window (decision of 17 December 2026): nothing above it
// moves when it comes, grows (a refusal) or goes, at the top of the page, deep in the list and at
// its very end; a focused row never stands under it or under the header, for every key of the
// list; the focus going into the bar and out of it, or a refusal closing, scrolls nothing. At
// three widths, a test each, in Chromium and Firefox. Positions only.
const SIZES = [
  [1440, 900],
  [768, 1024],
  [390, 844],
] as const;

/** «Alle Kanäle» with BIG_COUNT channels at `width` × `height`, and what the tests below measure. */
async function openBulkPage(page: Page, owner: APIRequestContext, width: number, height: number) {
  await removeSources(owner);
  await addOfferListFile(owner, BIG, BIG_COUNT);
  await page.setViewportSize({ width, height });
  await page.goto('/admin/tv?tab=sender');
  const table = page.getByRole('table', { name: 'Kanäle im Fernsehen' });
  const box = (n: string) => table.getByRole('checkbox', { name: `E2E Kanal ${n} auswählen` });
  const bar = page.getByRole('region', { name: 'Aktionen für die Auswahl' });
  await expect(box('001')).toBeAttached();
  return {
    table,
    box,
    row: (n: string) => box(n).locator('xpath=ancestor::tr[1]'),
    bar,
    clear: bar.getByRole('button', { name: 'Auswahl aufheben' }),
  };
}

for (const [width, height] of SIZES) {
  test(`the bulk bar at the bottom moves nothing above it at ${width} @keyboard`, async ({
    page,
    owner,
  }) => {
    try {
      const { table, box, row, bar, clear } = await openBulkPage(page, owner, width, height);
      const headBox = page.getByRole('checkbox', { name: 'Geladene auswählen' });
      // The head box: its label, the box on the screen (the input in it is visually hidden).
      const head = headBox.locator('xpath=ancestor::label[1]');
      const search = page.getByRole('searchbox', { name: /^Suchen/ });
      type Places = Record<string, Locator>;

      /** The tops of `places` and the page's scroll position. */
      const where = async (places: Places) => {
        const tops: Record<string, number> = { scrollY: await scrollYOf(page) };
        for (const [name, locator] of Object.entries(places)) tops[name] = await topOf(locator);
        return tops;
      };
      /** Every place stands where it stood (within a pixel), the page did not scroll. */
      const expectSame = async (places: Places, before: Record<string, number>, what: string) => {
        const after = await where(places);
        for (const name of Object.keys(before)) {
          expect
            .soft(
              Math.abs(after[name] - before[name]),
              `${what}: ${name} ${before[name]} → ${after[name]}`,
            )
            .toBeLessThanOrEqual(1);
        }
      };
      /** The bar comes (by `press`), grows by a refusal that closes, and goes (by the pointer). */
      const comeGrowGo = async (press: () => Promise<void>, places: Places, what: string) => {
        let before = await where(places);
        await press();
        await expect(bar).toBeVisible();
        await expectSame(places, before, `${what}, the bar comes`);
        before = await where(places);
        await runBulk(page, bar, 'warmOn', 'Bereithalten');
        const refusal = bar.getByRole('alert');
        await expect(refusal).toContainText('Bereithalten abgelehnt.');
        await expectSame(places, before, `${what}, a refusal grows it`);
        await pointAt(page, refusal.getByRole('button', { name: 'Schliessen' }));
        await expect(refusal).toHaveCount(0);
        await expectSame(places, before, `${what}, the refusal closes`);
        await pointAt(page, clear);
        await expect(bar).toHaveCount(0);
        await expectSame(places, before, `${what}, the bar goes`);
      };

      if (width === 1440) {
        // The table fits its frame: no sideways scroll of 2 px for «Bearbeiten» (QA N4).
        await expect
          .poll(() =>
            table.evaluate((element) => {
              const frame = element.parentElement;
              return frame ? frame.scrollWidth - frame.clientWidth : -1;
            }),
          )
          .toBe(0);
      }
      if (width === 390) {
        // A touch target of 44 px below 600 px (QA N8).
        expect((await head.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(44);
      }

      // 1. Near the top of the page: the head box (in the window) chooses the loaded rows.
      await scrollToY(head, Math.round(height * 0.6));
      await comeGrowGo(() => pressBox(headBox), { search, head, first: row('001') }, 'top');

      // 2. Deep in the list: a ticked row at 40 % of the window (down the page until the
      // virtual list draws it).
      for (let i = 0; i < 60 && (await box('041').count()) === 0; i += 1) {
        await page.mouse.wheel(0, 400);
        await settle(page);
      }
      await scrollToY(row('041'), Math.round(height * 0.4));
      await settleList(page);
      await comeGrowGo(
        () => pressBox(box('041')),
        { ticked: row('041'), above: row('040 HD') },
        'deep',
      );

      // 3. At the very end of the page: the bar going does not move the rows (review H-B).
      // The last page of rows arrives once the end is near and its rows measure taller than
      // their estimate, so the end moves away again (Firefox at 768): to the end until the last
      // row is there.
      await expect
        .poll(async () => {
          await scrollToEnd(page);
          return box('300 HD').count();
        })
        .toBe(1);
      await scrollToEnd(page);
      await expect(row('300 HD')).toBeInViewport();
      const last = { last: row('300 HD'), before: row('299') };
      // «Moves nothing» is what the reader sees: the clicked row, the last row and the row above
      // it keep their place on the screen. The scroll is recorded beside them: a list still
      // measuring rows above the window corrects scrollY without moving anything on the screen
      // (review 5b, point 6), which a settled list (settleList in scrollToEnd) no longer does.
      const seen = { clicked: row('296'), ...last };
      const onScreen = async () => {
        const tops = await where(seen);
        const { scrollY, ...rest } = tops;
        return { scrollY, tops: rest };
      };
      const atClick = await onScreen();
      // A row the bar does not cover (one it covers comes up above it, the test below).
      await pointAt(page, box('296').locator('xpath=ancestor::label[1]'));
      await expect(bar).toBeVisible();
      await settle(page);
      const afterClick = await onScreen();
      const step = `end, the bar comes (scrollY ${atClick.scrollY} → ${afterClick.scrollY})`;
      for (const name of Object.keys(atClick.tops)) {
        expect
          .soft(
            Math.abs(afterClick.tops[name] - atClick.tops[name]),
            `${step}: ${name} on the screen ${atClick.tops[name]} → ${afterClick.tops[name]}`,
          )
          .toBeLessThanOrEqual(1);
      }
      if (afterClick.scrollY !== atClick.scrollY) {
        test.info().annotations.push({
          type: 'scroll without a move',
          description: `${step}: the rows kept their place on the screen`,
        });
      }
      let before = await where(last);
      // The page keeps room at its end as high as the bar, also once a refusal grows it (QA D4):
      // scrolled down into it, the last rows stand above the bar.
      const lastAboveBar = async (what: string) => {
        await scrollToEnd(page);
        const lastBox = await last.last.boundingBox();
        expect
          .soft((lastBox?.y ?? 0) + (lastBox?.height ?? 0), `${what}: the last row above the bar`)
          .toBeLessThanOrEqual((await topOf(bar)) + 1);
      };
      await lastAboveBar('end');
      await runBulk(page, bar, 'warmOn', 'Bereithalten');
      const refusal = bar.getByRole('alert');
      await expect(refusal).toContainText('Bereithalten abgelehnt.');
      await lastAboveBar('end, with the refusal');
      await pointAt(page, refusal.getByRole('button', { name: 'Schliessen' }));
      await expect(refusal).toHaveCount(0);
      // The bar shrinks and goes at the very end: the room stays while it shows, nothing moves.
      before = await where(last);
      await pointAt(page, clear);
      await expect(bar).toHaveCount(0);
      await expectSame(last, before, 'end, the bar goes');
      // Away from the end the room follows the bar again (none): it shrinks out of sight, and
      // nothing in the window moves when it goes.
      await scrollUpFromEnd(page, 'up from the end');
    } finally {
      await removeSources(owner);
    }
  });

  test(`the bulk bar at the bottom never covers the focused row at ${width} @keyboard`, async ({
    page,
    owner,
  }) => {
    try {
      const { box, row, bar, clear } = await openBulkPage(page, owner, width, height);
      // With a selection: the focused row stands between the header and the bar after every
      // key; into the bar and out of it the page does not scroll.
      await scrollToY(row('011'), Math.round(height * 0.4));
      await box('011').focus();
      await page.keyboard.press('Space');
      await expect(bar).toBeVisible();
      await expectRowInBand(page, 'Space');
      for (let i = 0; i < 30; i += 1) await pressInBand(page, 'ArrowDown', `↓ ${i + 1}`);
      for (let i = 0; i < 5; i += 1) await pressInBand(page, 'PageDown', `Page down ${i + 1}`);
      await pressInBand(page, 'End', 'End');
      await expectBarStaysOnFocus(page, bar, 'at the end');
      for (let i = 0; i < 5; i += 1) await pressInBand(page, 'PageUp', `Page up ${i + 1}`);
      await pressInBand(page, 'Home', 'Home');
      // ↑ at the first row keeps the focus and the page (QA D8: the browser scrolled a line per
      // press and carried the row under the bar).
      for (let i = 0; i < 5; i += 1)
        await pressInBand(page, 'ArrowUp', `↑ at the first row ${i + 1}`);
      await expectBarStaysOnFocus(page, bar, 'at the top');
      await pointAt(page, clear);
      await expect(bar).toHaveCount(0);
    } finally {
      await removeSources(owner);
    }
  });

  // The bar coming over the row being worked on brings that row up above it (QA D1, review H1):
  // the row ticked by Space with its bottom near the window's bottom, and the row ticked by the
  // pointer there. A row it does not cover stays where it is (the tests above).
  test(`the bulk bar brings the row it would cover into view at ${width} @keyboard`, async ({
    page,
    owner,
  }) => {
    try {
      const { box, row, bar, clear } = await openBulkPage(page, owner, width, height);
      const nearBottom = async (locator: Locator) => {
        const rowHeight = (await locator.boundingBox())?.height ?? 0;
        await scrollToY(locator, Math.round(height - rowHeight - 8));
        await settle(page);
      };
      await nearBottom(row('011'));
      await box('011').focus();
      await expectRowInBand(page, 'the row near the bottom, before');
      await page.keyboard.press('Space');
      await expect(bar).toBeVisible();
      await expectRowInBand(page, 'Space near the bottom');
      await pointAt(page, clear);
      await expect(bar).toHaveCount(0);

      await nearBottom(row('013'));
      await pointAt(page, box('013').locator('xpath=ancestor::label[1]'));
      await expect(bar).toBeVisible();
      await settle(page);
      const ticked = await row('013').boundingBox();
      expect
        .soft((ticked?.y ?? 0) + (ticked?.height ?? 0), 'the clicked row above the bar')
        .toBeLessThanOrEqual((await topOf(bar)) + 1);
      await pointAt(page, clear);
      await expect(bar).toHaveCount(0);
    } finally {
      await removeSources(owner);
    }
  });

  // After a bulk action deep in the list the page stays where it was and the focus lands on a
  // row in view, the acted one while it is there (QA D2: the h1 took it and the page jumped to
  // its top).
  test(`a bulk action deep in the list leaves the page where it was at ${width} @keyboard`, async ({
    page,
    owner,
  }) => {
    await actDeep(page, owner, width, height, 'pointer');
  });
}

// The same by keyboard (review 4, L-6): Space on the two rows, Tab into the bar, Enter.
test('a bulk action by keyboard deep in the list leaves the page where it was @keyboard', async ({
  page,
  owner,
}) => {
  await actDeep(page, owner, 1440, 900, 'keyboard');
});

// The message of a row's switch and of a dialog stand at the bottom too, in the bar's place:
// nothing in the list moves as they come or as «Schliessen» takes them away (review 5, L-6).
for (const [width, height] of [[1440, 900]] as const) {
  test(`a row's and a dialog's message stand at the bottom without a move at ${width} @keyboard`, async ({
    page,
    owner,
  }) => {
    try {
      const { table, box, row } = await openBulkPage(page, owner, width, height);
      for (let i = 0; i < 60 && (await box('041').count()) === 0; i += 1) {
        await page.mouse.wheel(0, 400);
        await settle(page);
      }
      await scrollToY(row('041'), Math.round(height * 0.4));
      await settleList(page);
      await settle(page);
      const press = (button: Locator) => pointAt(page, button);

      // The switch «Eingeschaltet» of a row (nobody watches: no question, off at once).
      let measured = await measurePlace(page, row('041'));
      // The switch's input is hidden; its label is what a pointer hits.
      await pointAt(
        page,
        table
          .getByRole('switch', { name: 'E2E Kanal 041 eingeschaltet' })
          .locator('xpath=ancestor::label[1]'),
      );
      await expectResultAtBottom(page, /^E2E Kanal 041 ist ausgeschaltet\./, row('041'), measured, {
        press,
      });

      // The dialog of a row: a name of its own, «Speichern»; row 042 keeps its place.
      measured = await measurePlace(page, row('042'));
      await pointAt(page, table.getByRole('button', { name: 'Bearbeiten: E2E Kanal 041' }));
      const dialog = page.getByRole('dialog', { name: 'E2E Kanal 041 bearbeiten' });
      await dialog.getByRole('textbox', { name: /^Eigener Name/ }).fill('E2E Kanal 041 neu');
      await pointAt(page, dialog.getByRole('button', { name: 'Speichern' }));
      await expect(dialog).toHaveCount(0);
      await expectResultAtBottom(page, /ist gespeichert\.$/, row('042'), measured, { press });
      await expect(page.locator('#content')).not.toContainText('{{');
    } finally {
      await removeSources(owner);
    }
  });
}

/**
 * «Einschalten» on rows 041 and 042 with 041 at 40 % of the window. The page does not jump: the
 * message stands at the bottom, in the bar's place (Marco's decision of 17 December 2026), and
 * the acted row keeps its place on the screen and the page its scroll, as the message comes and
 * as «Schliessen» takes it away (review 4, L-7). Measured just before the action.
 */
async function actDeep(
  page: Page,
  owner: APIRequestContext,
  width: number,
  height: number,
  by: 'pointer' | 'keyboard',
) {
  try {
    const { box, row, bar } = await openBulkPage(page, owner, width, height);
    for (let i = 0; i < 60 && (await box('041').count()) === 0; i += 1) {
      await page.mouse.wheel(0, 400);
      await settle(page);
    }
    await scrollToY(row('041'), Math.round(height * 0.4));
    await settleList(page);
    if (by === 'pointer') {
      await pressBox(box('041'));
      await pressBox(box('042'));
    } else {
      await box('041').focus();
      await page.keyboard.press('Space');
      await page.keyboard.press('ArrowDown');
      await page.keyboard.press('Space');
    }
    await expect(bar).toBeVisible();
    if (by === 'keyboard') {
      await tabTo(page, bar.getByRole('button', { name: 'Einschalten', exact: true }), 30);
    }
    const measured = await measurePlace(page, row('041'));
    const inView = await inWindow(row('041'));
    if (by === 'keyboard') await page.keyboard.press('Enter');
    else await runBulk(page, bar, 'on', 'Einschalten');
    await expect(bar).toHaveCount(0);
    if (inView) await expect.poll(async () => (await focusedRowBand(page))?.place).toBe('40');
    await expectRowInBand(page, 'the focus after the action');
    if (by === 'keyboard') await expectVisibleFocus(page);
    // The line stands at the bottom; the row and the page stay, as it comes and as it goes.
    await expectResultAtBottom(page, /^2 Kanäle eingeschaltet\.$/, row('041'), measured, {
      ...(by === 'keyboard' ? { reach: (button: Locator) => tabTo(page, button, 30) } : {}),
      press: (button: Locator) =>
        by === 'keyboard' ? page.keyboard.press('Enter') : pointAt(page, button),
    });
    await expectRowInBand(page, 'the focus after «Schliessen»');
  } finally {
    await removeSources(owner);
  }
}

test('the reception settings: slots, «Schnelles Zappen» and run-on by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  const before = await owner.get('/api/v1/admin/live/settings');
  expect(before.status(), await before.text()).toBe(200);
  const settings = (await before.json()) as Settings;
  try {
    await addListFile(owner, SOURCE);
    await openTv(page, { name: 'Alle Kanäle', steps: 3 });
    const channels = page.getByRole('tab', { name: 'Alle Kanäle' });

    // «Einstellungen» by →: the run-on, saved with «Speichern».
    await resetFocus(page);
    await tabTo(page, channels, 30);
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
    await openTv(page, { name: 'Einstellungen', steps: 5 });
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
