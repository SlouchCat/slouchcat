import type { APIRequestContext, Locator, Page } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import {
  E2E_GROUP_COUNT,
  addGroups,
  addListFile,
  adminChannels,
  e2eGroups,
  focusGroupRow,
  groupChannels,
  groupIdOf,
  inWindow,
  expectRowInBand,
  expectResultAtBottom,
  focusedRowBand,
  measurePlace,
  pointAt,
  pressBox,
  pressInBand,
  removeSources,
  scrollToEnd,
  scrollToY,
  scrollUpFromEnd,
  scrollYOf,
  settle,
  topOf,
} from './livetv';

// /admin/tv «Gruppen» (concept 31 packages 10 and 14.7, mockup «Gruppen») by keyboard (rule 8)
// against the real administration API, without a stream (build plan B.32): a list file brings the
// groups «E2E Nachrichten» (two channels) and «E2E Sport» (one), and E2E_GROUP_COUNT own groups
// «E2E Gruppe 01» … stand behind them. →/← reach the tab between «Sender» and «Programmdaten» (the
// address follows). The list is one Tab stop: Tab enters it on one row, Home, End and ↓ move
// between rows in the same column. Enter on «nach oben» moves a group and the focus stays on the
// arrow; «Verschieben …» puts a group at a place by number («Ganz nach unten», Escape returns the
// focus); «Umbenennen» refuses a name another group has at the field; «Gruppe hinzufügen» puts a
// new one at the end; the search filters, Space on the box of every hit selects them, and the bar
// at the bottom of the window (reached after the list) hides them and shows them again; «Löschen» asks after the
// dry run and says the channels stay; the bar deletes the selection. Visible focus, no focus
// trap, Back leaves.

const SOURCE = 'E2E Gruppen';
/** Rows per Page up/down on «Gruppen» (GroupsTab's PAGE_STEP). */
const GROUP_PAGE_STEP = 10;

test('order, move, rename, add, select and delete channel groups by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  const names = async () => (await e2eGroups(owner)).map((group) => group.name);
  try {
    await addListFile(owner, SOURCE);
    await addGroups(owner);
    const start = await e2eGroups(owner);
    expect(start.slice(0, 2).map((group) => [group.name, group.channelCount])).toEqual([
      ['E2E Nachrichten', 2],
      ['E2E Sport', 1],
    ]);
    expect(start).toHaveLength(E2E_GROUP_COUNT + 2);
    await page.goto('/admin');
    await page.goto('/admin/tv');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

    // The tabs by arrows: «Übersicht», «Kanallisten», «Quellen», «Sender», «Gruppen».
    await resetFocus(page);
    await tabTo(page, page.getByRole('tab', { name: 'Übersicht' }), 30);
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    const groupsTab = page.getByRole('tab', { name: 'Gruppen' });
    await expectFocusOn(page, groupsTab);
    await expect(groupsTab).toHaveAttribute('aria-selected', 'true');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=gruppen$/);
    await expect(page.getByRole('tab', { name: 'Programmdaten' })).toBeVisible();

    const table = page.getByRole('table', { name: 'Gruppen' });
    const row = (name: string) =>
      table.getByRole('row').filter({
        has: page.getByRole('rowheader', {
          name: new RegExp(`^${name}\\s*(Ausgeblendet)?\\s*(eigene|aus «.*»)$`),
        }),
      });
    await expect(
      row('E2E Nachrichten').getByRole('cell', { name: '2', exact: true }),
    ).toBeVisible();
    await expect(row('E2E Sport').getByRole('cell', { name: '1', exact: true })).toBeVisible();
    await expect(row('E2E Gruppe 01')).toContainText('eigene');

    // One Tab stop: End reaches the last group, Home the first, in the same column.
    await resetFocus(page);
    await focusGroupRow(
      page,
      'E2E Nachrichten',
      table.getByRole('checkbox', { name: 'E2E Nachrichten auswählen' }),
    );
    await expectVisibleFocus(page);
    await page.keyboard.press('End');
    await expect(page.locator(':focus')).toHaveAccessibleName(/ auswählen$/);
    await page.keyboard.press('Home');
    await expect(page.locator(':focus')).toHaveAccessibleName(/ auswählen$/);

    // «E2E Sport nach oben»: the order is stored at once, the focus stays on the arrow.
    const up = table.getByRole('button', { name: 'E2E Sport nach oben' });
    await resetFocus(page);
    await focusGroupRow(page, 'E2E Sport', up);
    await page.keyboard.press('Enter');
    await expect(page.getByText(/^E2E Sport steht jetzt an Stelle \d+\.$/)).toBeVisible();
    await expect(page.locator(':focus')).toHaveAccessibleName(/^E2E Sport nach (oben|unten)$/);
    await expectVisibleFocus(page);
    await expect
      .poll(async () => (await names()).slice(0, 2))
      .toEqual(['E2E Sport', 'E2E Nachrichten']);
    // ↓ goes to the same control of the next row, «E2E Nachrichten».
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, table.getByRole('button', { name: 'E2E Nachrichten nach oben' }));

    // «Verschieben …»: Escape returns the focus; «Ganz nach unten» and Enter put the group last.
    const move = table.getByRole('button', { name: /^Verschieben: E2E Sport, jetzt an Stelle/ });
    await resetFocus(page);
    await focusGroupRow(page, 'E2E Sport', move);
    await page.keyboard.press('Enter');
    const moveDialog = page.getByRole('dialog', { name: '«E2E Sport» verschieben' });
    const place = moveDialog.getByRole('textbox', { name: /^An Stelle/ });
    await expectFocusOn(page, place);
    await page.keyboard.press('Escape');
    await expect(moveDialog).toHaveCount(0);
    await expectFocusOn(page, move);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, place);
    await tabTo(page, moveDialog.getByRole('button', { name: 'Ganz nach unten' }), 5);
    await page.keyboard.press('Enter');
    const last = await place.inputValue();
    await tabTo(page, moveDialog.getByRole('button', { name: `An Stelle ${last} verschieben` }), 5);
    await page.keyboard.press('Enter');
    await expect(moveDialog).toHaveCount(0);
    await expect(page.getByText(`E2E Sport steht jetzt an Stelle ${last}.`)).toBeVisible();
    await expect.poll(async () => (await names()).at(-1)).toBe('E2E Sport');
    await expect(page.locator(':focus')).toHaveAccessibleName(/^Verschieben: E2E Sport/);

    // «Umbenennen»: Escape closes onto the row's button; a name another group has (without
    // regard to case) stays at the field, then the new name is saved with Enter.
    const rename = table.getByRole('button', { name: 'Umbenennen: E2E Sport' });
    await resetFocus(page);
    await focusGroupRow(page, 'E2E Sport', rename);
    await page.keyboard.press('Enter');
    const renameDialog = page.getByRole('dialog', { name: 'E2E Sport umbenennen' });
    const name = renameDialog.getByRole('textbox', { name: /^Name/ });
    await expectFocusOn(page, name);
    await page.keyboard.press('Escape');
    await expect(renameDialog).toHaveCount(0);
    await expectFocusOn(page, rename);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, name);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type('e2e nachrichten');
    await page.keyboard.press('Enter');
    await expect(renameDialog.getByText('Diese Gruppe gibt es schon.')).toBeVisible();
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.type('E2E Sport HD');
    await page.keyboard.press('Enter');
    await expect(renameDialog).toHaveCount(0);
    await expect(page.getByText('Umbenannt in E2E Sport HD.')).toBeVisible();
    await expect(row('E2E Sport HD').getByRole('cell', { name: '1', exact: true })).toBeVisible();

    // «Gruppe hinzufügen»: the new group stands at the end, without channels.
    const add = page.getByRole('button', { name: 'Gruppe hinzufügen' });
    await resetFocus(page);
    await tabTo(page, add, 40);
    await page.keyboard.press('Enter');
    const addDialog = page.getByRole('dialog', { name: 'Gruppe hinzufügen' });
    await expectFocusOn(page, addDialog.getByRole('textbox', { name: /^Name/ }));
    await page.keyboard.type('E2E Kinder');
    await page.keyboard.press('Enter');
    await expect(addDialog).toHaveCount(0);
    await expect(page.getByText('E2E Kinder ist hinzugefügt.')).toBeVisible();
    await expect(row('E2E Kinder').getByRole('cell', { name: '0', exact: true })).toBeVisible();
    await expect
      .poll(async () => (await names()).slice(-2))
      .toEqual(['E2E Sport HD', 'E2E Kinder']);

    // The search keeps the own groups; Space on the box of every hit selects them, the bar at
    // the bottom hides them by their ids and shows them again.
    const search = page.getByRole('searchbox', { name: 'Gruppen suchen' });
    await resetFocus(page);
    await tabTo(page, search, 40);
    await page.keyboard.type('E2E Gruppe');
    await expect(page.getByText(`${E2E_GROUP_COUNT} Gruppen`, { exact: true })).toBeVisible();
    const every = page.getByRole('checkbox', {
      name: `Alle ${E2E_GROUP_COUNT} Treffer auswählen`,
    });
    await tabTo(page, every, 20);
    await page.keyboard.press('Space');
    const bar = page.getByRole('region', { name: 'Aktionen für die ausgewählten Gruppen' });
    await expect(bar.getByText(`${E2E_GROUP_COUNT} Gruppen ausgewählt`)).toBeVisible();
    // The bar stands at the bottom of the window, after the list in the Tab order.
    const hideAll = bar.getByRole('button', { name: 'Ausblenden' });
    await tabTo(page, hideAll, 30);
    expect(
      await table.evaluate(
        (node) =>
          (node.compareDocumentPosition(document.activeElement!) &
            Node.DOCUMENT_POSITION_FOLLOWING) !==
          0,
      ),
      'the bar is reached after the list',
    ).toBe(true);
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${E2E_GROUP_COUNT} Gruppen ausgeblendet.`)).toBeVisible();
    await expect(bar).toHaveCount(0);
    // The focus goes to a hidden row in view, not up to the search (QA D2: the page jumped).
    await expect(
      table.locator('tbody input[type="checkbox"]:not([role="switch"]):focus'),
    ).toHaveCount(1);
    await expectVisibleFocus(page);
    await expect
      .poll(async () =>
        (await e2eGroups(owner)).filter((group) => group.hidden).map((group) => group.name),
      )
      .toHaveLength(E2E_GROUP_COUNT);
    // «Alle … auswählen» stands before the list: Shift+Tab from the row back up to it.
    await tabTo(page, every, 20, 'Shift+Tab');
    await page.keyboard.press('Space');
    await tabTo(page, bar.getByRole('button', { name: 'Einblenden' }), 30);
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${E2E_GROUP_COUNT} Gruppen eingeblendet.`)).toBeVisible();
    await expect
      .poll(async () => (await e2eGroups(owner)).some((group) => group.hidden))
      .toBe(false);

    // The bar deletes the selection after the dry run: own groups, no channels (from the row
    // the focus stayed on, Shift+Tab back up to «Alle … auswählen»).
    await tabTo(page, every, 20, 'Shift+Tab');
    await page.keyboard.press('Space');
    await tabTo(page, bar.getByRole('button', { name: 'Löschen …' }), 30);
    await page.keyboard.press('Enter');
    const many = page.getByRole('dialog', { name: `${E2E_GROUP_COUNT} Gruppen löschen?` });
    await expect(many.getByText('In den Gruppen ist kein Sender.')).toBeVisible();
    await tabTo(page, many.getByRole('button', { name: `${E2E_GROUP_COUNT} löschen` }), 5);
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${E2E_GROUP_COUNT} Gruppen gelöscht.`)).toBeVisible();
    await expect.poll(names).toEqual(['E2E Nachrichten', 'E2E Sport HD', 'E2E Kinder']);
    await expectFocusOn(page, search);
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.press('Backspace');

    // «Löschen» of a row asks after the dry run and says the channels stay; Escape keeps the
    // group, «Löschen» deletes it.
    const remove = table.getByRole('button', { name: 'Löschen: E2E Nachrichten' });
    await resetFocus(page);
    await focusGroupRow(page, 'E2E Nachrichten', remove);
    await page.keyboard.press('Enter');
    const question = page.getByRole('dialog', { name: 'E2E Nachrichten löschen?' });
    await expect(
      question.getByText(
        '2 Sender bleiben im Angebot; sie stehen danach nur nicht mehr in dieser Gruppe.',
      ),
    ).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(question).toHaveCount(0);
    await expectFocusOn(page, remove);
    await page.keyboard.press('Enter');
    const confirm = question.getByRole('button', { name: 'Löschen' });
    await expect(confirm).toBeEnabled();
    await tabTo(page, confirm, 5);
    await page.keyboard.press('Enter');
    await expect(page.getByText('1 Gruppe gelöscht.')).toBeVisible();
    await expect(row('E2E Nachrichten')).toHaveCount(0);
    // The channels stay.
    const left = await adminChannels(owner, { q: 'E2E' });
    expect(left.map((channel) => channel.name)).toEqual(['E2E Eins', 'E2E Zwei', 'E2E Drei']);
    await expect(page.locator('#content')).not.toContainText('{{');

    // The deleted row took its button along; the page puts the lost focus on a row only once the
    // lists came anew and the dialog is gone (GroupsTab `onDeleted`), after its message shows.
    // Started before that, resetFocus is followed by it, and Tab walks on from that row instead
    // of from the top of the page.
    await expect(table.locator(':focus')).toHaveCount(1);
    await resetFocus(page);
    await expectNoFocusTrap(page);

    // Back leaves the page: the tabs replaced their entries.
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    await removeSources(owner);
  }
});

// Package 12 (D10/D11): «Ausgeblendet» per group and «Sender ordnen» with two columns, by
// keyboard. Space on the switch hides «E2E Sport» at once (the viewers lose the group and «E2E
// Drei», which is only there) and shows it again; «Sender ordnen» opens the columns with the
// address; Space selects «E2E Zwei», «Nach rechts verschieben» moves it to «E2E Sport», «Nach
// oben» orders it there (the focus stays in the column), a keyboard drag from the grip (→, Enter,
// Tab to the other list, Enter) moves «E2E Drei» to the left, Escape cancels a drag. Visible
// focus, no focus trap, both widths (narrow: the columns stand one above the other).

// The bulk bar sticks at the bottom of the window (decision of 17 December 2026): nothing above it
// moves when it comes, grows (a refusal) or goes, at the top of the page, deep in the list and at
// its very end; a focused row never stands under it or under the header; the focus going into
// the bar and out of it, or a refusal closing, scrolls nothing. At three widths, a test each, in
// Chromium and Firefox. Positions only. The refusal comes from an answer of the test (the server
// skips unknown ids and refuses nothing a test can provoke), so the service worker stays out.
test.describe('«Gruppen» with the bulk bar at the bottom', () => {
  test.use({ serviceWorkers: 'block' });

  /** «Gruppen» with the groups of the list and E2E_GROUP_COUNT own ones at `width` × `height`. */
  const openGroups = async (
    page: Page,
    owner: APIRequestContext,
    width: number,
    height: number,
  ) => {
    await removeSources(owner);
    await addListFile(owner, SOURCE);
    await addGroups(owner);
    await page.setViewportSize({ width, height });
    await page.goto('/admin/tv?tab=gruppen');
    const table = page.getByRole('table', { name: 'Gruppen' });
    const box = (n: string) => table.getByRole('checkbox', { name: `E2E Gruppe ${n} auswählen` });
    const bar = page.getByRole('region', { name: 'Aktionen für die ausgewählten Gruppen' });
    await expect(box('05')).toBeAttached();
    return {
      table,
      box,
      row: (n: string) => box(n).locator('xpath=ancestor::tr[1]'),
      bar,
      clear: bar.getByRole('button', { name: 'Auswahl aufheben' }),
    };
  };

  for (const [width, height] of [
    [1440, 900],
    [768, 1024],
    [390, 844],
  ] as const) {
    test(`the bulk bar at the bottom moves nothing above it at ${width} @keyboard`, async ({
      page,
      owner,
    }) => {
      try {
        const { box, row, bar, clear } = await openGroups(page, owner, width, height);
        const headInput = page.getByRole('checkbox', { name: /^Alle \d+ Treffer auswählen$/ });
        // The head box: its label, the box on the screen (the input in it is visually hidden).
        const head = headInput.locator('xpath=ancestor::label[1]');
        const search = page.getByRole('searchbox', { name: 'Gruppen suchen' });
        // «Ausblenden» is refused while `refuse` is on.
        let refuse = false;
        await page.route('**/api/v1/admin/live/groups', async (route) => {
          if (!refuse || route.request().method() !== 'PATCH') return route.fallback();
          await route.fulfill({
            status: 422,
            contentType: 'application/problem+json',
            body: JSON.stringify({
              type: 'about:blank',
              title: 'validation_failed',
              status: 422,
              code: 'validation_failed',
              errors: [{ field: 'ids', code: 'too_long' }],
            }),
          });
        });
        type Places = Record<string, Locator>;
        const where = async (places: Places) => {
          const tops: Record<string, number> = { scrollY: await scrollYOf(page) };
          for (const [name, locator] of Object.entries(places)) tops[name] = await topOf(locator);
          return tops;
        };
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
        const hide = async () => {
          const button = bar.getByRole('button', { name: 'Ausblenden', exact: true });
          if (await button.isVisible()) return pointAt(page, button);
          await bar.getByRole('combobox', { name: 'Aktion' }).selectOption('hide');
          await pointAt(page, bar.getByRole('button', { name: 'Ausführen' }));
        };
        /** The bar comes (by `press`), grows by a refusal that closes, and goes (by the pointer). */
        const comeGrowGo = async (press: () => Promise<void>, places: Places, what: string) => {
          let before = await where(places);
          await press();
          await expect(bar).toBeVisible();
          await expectSame(places, before, `${what}, the bar comes`);
          before = await where(places);
          refuse = true;
          await hide();
          const refusal = bar.getByRole('alert');
          await expect(refusal).toBeVisible();
          refuse = false;
          await expectSame(places, before, `${what}, a refusal grows it`);
          await pointAt(page, refusal.getByRole('button', { name: 'Schliessen' }));
          await expect(refusal).toHaveCount(0);
          await expectSame(places, before, `${what}, the refusal closes`);
          await pointAt(page, clear);
          await expect(bar).toHaveCount(0);
          await expectSame(places, before, `${what}, the bar goes`);
        };

        if (width === 390) {
          // A touch target of 44 px below 600 px (QA N8).
          expect((await head.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(44);
        }

        // 1. Near the top of the page: the head box (in the window) chooses every hit.
        await scrollToY(head, Math.round(height * 0.6));
        await comeGrowGo(() => pressBox(headInput), { search, head, first: row('01') }, 'top');

        // 2. Deep in the list: a ticked row at 40 % of the window.
        await scrollToY(row('20'), Math.round(height * 0.4));
        await comeGrowGo(
          () => pressBox(box('20')),
          { ticked: row('20'), above: row('19') },
          'deep',
        );

        // 3. At the very end of the page: the bar going does not move the rows (review H-B).
        await scrollToEnd(page);
        await settle(page);
        const last = { last: row('36'), before: row('35') };
        let before = await where(last);
        await pointAt(page, box('35').locator('xpath=ancestor::label[1]'));
        await expect(bar).toBeVisible();
        await expectSame(last, before, 'end, the bar comes');
        // The page keeps room at its end as high as the bar, also once a refusal grows it (QA
        // D4): scrolled down into it, the last rows stand above the bar.
        const lastAboveBar = async (what: string) => {
          await scrollToEnd(page);
          const lastBox = await last.last.boundingBox();
          expect
            .soft((lastBox?.y ?? 0) + (lastBox?.height ?? 0), `${what}: the last row above the bar`)
            .toBeLessThanOrEqual((await topOf(bar)) + 1);
        };
        await lastAboveBar('end');
        refuse = true;
        await hide();
        const refusal = bar.getByRole('alert');
        await expect(refusal).toBeVisible();
        refuse = false;
        await lastAboveBar('end, with the refusal');
        await pointAt(page, refusal.getByRole('button', { name: 'Schliessen' }));
        await expect(refusal).toHaveCount(0);
        before = await where(last);
        await pointAt(page, clear);
        await expect(bar).toHaveCount(0);
        await expectSame(last, before, 'end, the bar goes');
        // Up from the end the room goes out of sight; nothing in the window moves.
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
        const { table, box, row, bar, clear } = await openGroups(page, owner, width, height);
        // With a selection: the focused row stands between the header and the bar after every
        // key (38 rows: fewer presses than on «Sender»); the focus going from the control before
        // the bar into it and back scrolls nothing.
        await scrollToY(row('05'), Math.round(height * 0.4));
        await box('05').focus();
        await page.keyboard.press('Space');
        await expect(bar).toBeVisible();
        await expectRowInBand(page, 'Space');
        for (let i = 0; i < 20; i += 1) await pressInBand(page, 'ArrowDown', `↓ ${i + 1}`);
        await pressInBand(page, 'PageDown', 'Page down', GROUP_PAGE_STEP);
        await pressInBand(page, 'End', 'End');
        for (let i = 0; i < 3; i += 1)
          await pressInBand(page, 'PageUp', `Page up ${i + 1}`, GROUP_PAGE_STEP);
        await pressInBand(page, 'Home', 'Home');
        // ↑ at the first row keeps the focus and the page (QA D8: Firefox scrolled 69 px per
        // press and carried the row under the bar at 390).
        for (let i = 0; i < 5; i += 1) {
          await pressInBand(page, 'ArrowUp', `↑ at the first row ${i + 1}`);
        }
        // Tab leaves the list onto the control before the bar (it may scroll into view), then
        // into the bar and back: no scroll.
        const inBar = () => bar.evaluate((node) => node.contains(document.activeElement));
        const inTable = () => table.evaluate((node) => node.contains(document.activeElement));
        for (let i = 0; i < 16 && (await inTable()); i += 1) await page.keyboard.press('Tab');
        expect(await inTable(), 'Tab leaves the list').toBe(false);
        await settle(page);
        const start = await scrollYOf(page);
        for (let i = 0; i < 4 && !(await inBar()); i += 1) await page.keyboard.press('Tab');
        expect(await inBar(), 'Tab reaches the bar').toBe(true);
        expect.soft(await scrollYOf(page), 'Tab into the bar').toBe(start);
        await page.keyboard.press('Shift+Tab');
        expect(await inBar(), 'Shift+Tab leaves the bar').toBe(false);
        expect.soft(await scrollYOf(page), 'Shift+Tab out of the bar').toBe(start);
        await pointAt(page, clear);
        await expect(bar).toHaveCount(0);
      } finally {
        await removeSources(owner);
      }
    });

    // The bar coming over the row being worked on brings it up above it (QA D1, review H1), by
    // Space and by the pointer, with the row's bottom near the window's bottom.
    test(`the bulk bar brings the row it would cover into view at ${width} @keyboard`, async ({
      page,
      owner,
    }) => {
      try {
        const { box, row, bar, clear } = await openGroups(page, owner, width, height);
        const nearBottom = async (locator: Locator) => {
          const rowHeight = (await locator.boundingBox())?.height ?? 0;
          await scrollToY(locator, Math.round(height - rowHeight - 8));
          await settle(page);
        };
        await nearBottom(row('05'));
        await box('05').focus();
        await expectRowInBand(page, 'the row near the bottom, before');
        await page.keyboard.press('Space');
        await expect(bar).toBeVisible();
        await expectRowInBand(page, 'Space near the bottom');
        await pointAt(page, clear);
        await expect(bar).toHaveCount(0);

        await nearBottom(row('08'));
        await pointAt(page, box('08').locator('xpath=ancestor::label[1]'));
        await expect(bar).toBeVisible();
        await settle(page);
        const ticked = await row('08').boundingBox();
        expect
          .soft((ticked?.y ?? 0) + (ticked?.height ?? 0), 'the clicked row above the bar')
          .toBeLessThanOrEqual((await topOf(bar)) + 1);
        await pointAt(page, clear);
        await expect(bar).toHaveCount(0);
      } finally {
        await removeSources(owner);
      }
    });

    // After a bulk action deep in the list the page stays and the focus lands on the acted row
    // in view (QA D2: the search at the top took it and the page went there).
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

  // A selection of groups stands, the work goes on in «Sender ordnen» below the list, no group
  // row in the window: the columns' message is not lost behind the bar, it stands above it; the
  // pressed button and the page stay as it comes; «Schliessen» by keyboard gives the focus back
  // in the columns, visibly, and the page does not jump to the search at the top (review 5,
  // round 5b A and D).
  test('a message of «Sender ordnen» stands above the bar, and «Schliessen» keeps the place @keyboard', async ({
    page,
    owner,
  }) => {
    try {
      // Narrow, the columns stand one above the other: the left one has room below it, so its
      // buttons can stand in the middle of the window (at the end of the page the line coming
      // over the focused button would bring it up above the stack, WCAG 2.4.11, as built).
      const { box, bar, table } = await openGroups(page, owner, 390, 844);
      const source = (await e2eGroups(owner)).find(
        (group) => group.channelCount >= 2 && !group.name.startsWith('E2E Gruppe 0'),
      )!;
      await page.goto(`/admin/tv?tab=gruppen&links=${source.id}&rechts=alle`);
      await pressBox(box('01'));
      await expect(bar).toBeVisible();
      const column = page.getByRole('region', { name: `Sender in ${source.name}`, exact: true });
      const grid = column.getByRole('grid');
      await expect(grid.getByRole('row').first()).toBeVisible();
      await scrollToY(column, 120);
      await settle(page);
      const groupRowsInWindow = () =>
        table.evaluate((node) => {
          const rows = [...node.querySelectorAll('tbody tr')];
          return rows.filter((row) => {
            const place = row.getBoundingClientRect();
            return place.bottom > 64 && place.top < window.innerHeight;
          }).length;
        });
      await pointAt(page, grid.getByRole('row').first().getByRole('checkbox'));
      const add = column.getByRole('button', { name: 'Nach unten' });
      await scrollToY(add, 300);
      await settle(page);
      expect(await groupRowsInWindow(), 'no group row stands in the window').toBe(0);
      const measured = await measurePlace(page, add);
      await pointAt(page, add);
      const status = page.locator('[data-bulk-dock] > div > div > p[role="status"]');
      await expect(status).toHaveText(/^Die Reihenfolge von .+ ist gespeichert\.$/);
      const said = (await status.textContent()) ?? '';
      // Above the bar, which stays.
      await expect(bar).toBeVisible();
      const line = (await status.boundingBox())!;
      expect(line.y + line.height).toBeLessThanOrEqual((await bar.boundingBox())!.y);
      await expectResultAtBottom(page, said, add, measured, {
        reach: (button: Locator) => tabTo(page, button, 30),
        press: () => page.keyboard.press('Enter'),
      });
      expect(await groupRowsInWindow(), 'the page did not jump to the list').toBe(0);
      await expectVisibleFocus(page);
      expect(
        await page.evaluate(() => Boolean(document.activeElement?.closest('section'))),
        'the focus is back in the columns',
      ).toBe(true);
      await expect(bar).toBeVisible();
    } finally {
      await removeSources(owner);
    }
  });

  /**
   * «Einblenden» on rows 20 and 21 with row 20 at 40 % of the window. The page does not jump: the
   * message stands at the bottom, in the bar's place (Marco's decision of 17 December 2026), and
   * the acted row keeps its place on the screen and the page its scroll, as the message comes and
   * as «Schliessen» takes it away (review 4, L-7). Measured just before the action: by keyboard
   * the way to the bar passes «Sender ordnen», whose focus scrolls the page.
   */
  async function actDeep(
    page: Page,
    owner: APIRequestContext,
    width: number,
    height: number,
    by: 'pointer' | 'keyboard',
  ) {
    try {
      const { box, row, bar } = await openGroups(page, owner, width, height);
      await scrollToY(row('20'), Math.round(height * 0.4));
      await settle(page);
      if (by === 'pointer') {
        await pressBox(box('20'));
        await pressBox(box('21'));
      } else {
        await box('20').focus();
        await page.keyboard.press('Space');
        await page.keyboard.press('ArrowDown');
        await page.keyboard.press('Space');
      }
      await expect(bar).toBeVisible();
      const place = await row('20').getAttribute('data-place');
      const show = bar.getByRole('button', { name: 'Einblenden', exact: true });
      if (by === 'keyboard') await tabTo(page, show, 30);
      const measured = await measurePlace(page, row('20'));
      const inView = await inWindow(row('20'));
      if (by === 'keyboard') {
        await page.keyboard.press('Enter');
      } else if (await show.isVisible()) await pointAt(page, show);
      else {
        await bar.getByRole('combobox', { name: 'Aktion' }).selectOption('show');
        await pointAt(page, bar.getByRole('button', { name: 'Ausführen' }));
      }
      await expect(bar).toHaveCount(0);
      if (inView) await expect.poll(async () => (await focusedRowBand(page))?.place).toBe(place);
      await expectRowInBand(page, 'the focus after the action');
      if (by === 'keyboard') await expectVisibleFocus(page);
      // The line stands at the bottom; the row and the page stay, as it comes and as it goes.
      await expectResultAtBottom(page, /^2 Gruppen eingeblendet\.$/, row('20'), measured, {
        ...(by === 'keyboard' ? { reach: (button: Locator) => tabTo(page, button, 30) } : {}),
        press: (button: Locator) =>
          by === 'keyboard' ? page.keyboard.press('Enter') : pointAt(page, button),
      });
      // By pointer the focus goes back to the acted row; by keyboard to where Tab came from on the
      // way to «Schliessen» («Sender ordnen»), visibly.
      if (by === 'pointer') await expectRowInBand(page, 'the focus after «Schliessen»');
      else {
        // The element Tab came from on the way to «Schliessen» (refocusAfterClose's `back`).
        await expect(page.getByRole('button', { name: /^Sender ordnen(?!:)/ })).toBeFocused();
        await expectVisibleFocus(page);
      }
    } finally {
      await removeSources(owner);
    }
  }
});

test('«Gruppen» keeps room for the names and a filter on one line at 768 and 1024', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await addGroups(owner);
    await page.goto('/admin/tv?tab=gruppen');
    const table = page.getByRole('table', { name: 'Gruppen' });
    const filter = page.getByRole('radiogroup', { name: 'Gruppen zeigen' });
    await expect(table.getByRole('rowheader').first()).toBeVisible();
    for (const width of [768, 1024]) {
      await page.setViewportSize({ width, height: 900 });
      // The name keeps 12rem; the table scrolls sideways in its frame below that (QA N10).
      await expect
        .poll(async () => (await table.getByRole('rowheader').first().boundingBox())?.width ?? 0)
        .toBeGreaterThanOrEqual(191);
      // The segments stand on one line, or the filter is the list of radios.
      await expect
        .poll(() =>
          filter.evaluate((group) => {
            if (group.getAttribute('aria-orientation') === 'vertical') return 'list';
            const tops = [...group.querySelectorAll('label')].map((label) =>
              Math.round(label.getBoundingClientRect().top),
            );
            return new Set(tops).size === 1 ? 'one line' : `wrapped: ${tops.join(', ')}`;
          }),
        )
        .toMatch(/^(list|one line)$/);
    }
  } finally {
    await removeSources(owner);
  }
});

test('arrange channels in two columns and hide a group by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  const viewerList = async () => {
    const response = await owner.get('/api/v1/live/channels');
    expect(response.status(), await response.text()).toBe(200);
    return (await response.json()) as {
      channels: { name: string }[];
      groups: { name: string; channelIds: number[] }[];
    };
  };
  try {
    await addListFile(owner, SOURCE);
    const news = await groupIdOf(owner, 'E2E Nachrichten');
    const sport = await groupIdOf(owner, 'E2E Sport');
    await page.goto('/admin');
    await page.goto('/admin/tv?tab=gruppen');
    const table = page.getByRole('table', { name: 'Gruppen' });
    const row = (name: RegExp) =>
      table.getByRole('row').filter({ has: page.getByRole('rowheader', { name }) });
    await expect(row(/^E2E Sport/).getByRole('cell', { name: '1', exact: true })).toBeVisible();

    // «Ausgeblendet»: Space stores it at once; the row says so, the viewers lose the group and
    // its only channel. Space again shows it again.
    const hide = table.getByRole('switch', { name: 'E2E Sport ausgeblendet' });
    await resetFocus(page);
    await focusGroupRow(page, 'E2E Sport', hide);
    await page.keyboard.press('Space');
    await expect(
      page.getByText(
        'E2E Sport ist ausgeblendet. Ihre Sender sind aus, solange sie in keiner eingeblendeten Gruppe stehen.',
      ),
    ).toBeVisible();
    await expect(hide).toBeChecked();
    await expect(row(/^E2E Sport/)).toContainText('Ausgeblendet');
    await expectFocusOn(page, hide);
    await expect
      .poll(async () => (await viewerList()).groups.map((group) => group.name))
      .not.toContain('E2E Sport');
    expect((await viewerList()).channels.map((channel) => channel.name)).not.toContain('E2E Drei');
    await page.keyboard.press('Space');
    await expect(page.getByText('E2E Sport ist wieder eingeblendet.')).toBeVisible();
    await expect(hide).not.toBeChecked();
    await expect
      .poll(async () => (await viewerList()).groups.map((group) => group.name))
      .toContain('E2E Sport');

    // «Sender ordnen» of «E2E Nachrichten»: the columns open, the address names them.
    const arrange = table.getByRole('button', { name: 'Sender ordnen: E2E Nachrichten' });
    await resetFocus(page);
    await focusGroupRow(page, 'E2E Nachrichten', arrange);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(new RegExp(`[?&]links=${news}&rechts=alle$`));
    await expect(page.getByRole('button', { name: /^Sender ordnen(?!:)/ })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    // The right column shows «E2E Sport» (a choice of the select, then the address).
    await page.getByRole('combobox', { name: 'Rechte Spalte' }).selectOption(String(sport));
    await expect(page).toHaveURL(new RegExp(`[?&]links=${news}&rechts=${sport}$`));
    const left = page.getByRole('grid', { name: 'Sender in E2E Nachrichten' });
    const right = page.getByRole('grid', { name: 'Sender in E2E Sport' });
    const leftColumn = page.getByRole('region', { name: 'Sender in E2E Nachrichten' });
    const rightColumn = page.getByRole('region', { name: 'Sender in E2E Sport' });
    await expect(left.getByRole('row')).toHaveCount(2);
    await expect(right.getByRole('row')).toHaveCount(1);

    // Space selects «E2E Zwei» in the left list; «Nach rechts verschieben» moves it.
    await resetFocus(page);
    await tabTo(page, left.getByRole('row', { name: /E2E Eins/ }), 120);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, left.getByRole('row', { name: /E2E Zwei/ }));
    await page.keyboard.press('Space');
    await expect(leftColumn.getByText('1 ausgewählt')).toBeVisible();
    const moveRight = leftColumn.getByRole('button', { name: 'Nach rechts verschieben' });
    await tabTo(page, moveRight, 20);
    await page.keyboard.press('Enter');
    await expect(page.getByText('1 Sender nach E2E Sport verschoben.')).toBeVisible();
    await expect.poll(() => groupChannels(owner, sport)).toEqual(['E2E Drei', 'E2E Zwei']);
    expect(await groupChannels(owner, news)).toEqual(['E2E Eins']);

    // «Nach oben» in the right column puts «E2E Zwei» first; the focus stays in the column.
    await resetFocus(page);
    await tabTo(page, right.getByRole('row').first(), 140);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, right.getByRole('row', { name: /E2E Zwei/ }));
    await page.keyboard.press('Space');
    const up = rightColumn.getByRole('button', { name: 'Nach oben' });
    await tabTo(page, up, 20);
    await page.keyboard.press('Enter');
    await expect(page.getByText('Die Reihenfolge von E2E Sport ist gespeichert.')).toBeVisible();
    await expect.poll(() => groupChannels(owner, sport)).toEqual(['E2E Zwei', 'E2E Drei']);
    // At the top «Nach oben» turns off: the focus goes to «Nach unten».
    await expectFocusOn(page, rightColumn.getByRole('button', { name: 'Nach unten' }));
    // The viewers get the operator's order.
    const sportOfViewers = (await viewerList()).groups.find((group) => group.name === 'E2E Sport');
    expect(sportOfViewers?.channelIds).toHaveLength(2);

    // A keyboard drag: → from the row to its grip, Enter starts, Escape cancels (nothing moves).
    await resetFocus(page);
    await tabTo(page, right.getByRole('row').first(), 140);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, right.getByRole('row', { name: /E2E Drei/ }));
    await page.keyboard.press('ArrowRight');
    // react-aria names the grip «<row> ziehen».
    const grip = right.getByRole('button', { name: /E2E Drei ziehen$/ });
    await expectFocusOn(page, grip);
    await page.keyboard.press('Enter');
    // The drag is set up in the next frame and goes to the first drop place.
    await expect(grip).not.toBeFocused();
    await page.keyboard.press('Escape');
    await expectFocusOn(page, grip);
    expect(await groupChannels(owner, sport)).toEqual(['E2E Zwei', 'E2E Drei']);

    // Enter starts again; Tab goes from drop place to drop place until one in the left list,
    // Enter drops there: «E2E Drei» moves to «E2E Nachrichten».
    await page.keyboard.press('Enter');
    await expect(grip).not.toBeFocused();
    let inLeft = false;
    for (let presses = 0; presses < 10 && !inLeft; presses += 1) {
      await page.keyboard.press('Tab');
      inLeft = await left.evaluate((grid) => grid.contains(document.activeElement));
    }
    expect(inLeft, 'Tab reaches a drop place in the left list').toBe(true);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(page.getByText('1 Sender nach E2E Nachrichten verschoben.')).toBeVisible();
    await expect.poll(() => groupChannels(owner, sport)).toEqual(['E2E Zwei']);
    expect((await groupChannels(owner, news)).sort()).toEqual(['E2E Drei', 'E2E Eins']);
    await expect(page.locator('#content')).not.toContainText('{{');

    // react-aria ends a drop 50 ms after it (the timer of useDroppableCollection): until then it
    // gives the focus back to the list that took the drop, also when the list lost it meanwhile.
    // Started inside that time, resetFocus was undone and the walk began in the left list (9 of
    // 15 runs in Chromium). A timer set after the drop's fires after it; the focus in that list
    // is what the drop leaves behind.
    await page.evaluate(() => new Promise((resolve) => setTimeout(resolve, 50)));
    await expect(left.locator(':focus')).toHaveCount(1);
    await resetFocus(page);
    await expectNoFocusTrap(page, 200);

    // Narrow: the columns stand one above the other.
    await page.setViewportSize({ width: 420, height: 900 });
    const leftBox = await leftColumn.boundingBox();
    const rightBox = await rightColumn.boundingBox();
    expect(rightBox!.y).toBeGreaterThanOrEqual(leftBox!.y + leftBox!.height - 1);
    // «Nach rechts verschieben» acts on a selection, and the test makes it itself. The list first
    // shows what the server has (the dropped channel arrives with the refetch); then Tab enters the
    // list on its one stop, the row that had the focus last (where the drop went), not
    // necessarily the first row. Space selects that row if the drop did not leave it selected.
    await expect(left.getByRole('row')).toHaveCount(2);
    await resetFocus(page);
    let inList = false;
    for (let presses = 0; presses < 200 && !inList; presses += 1) {
      await page.keyboard.press('Tab');
      inList = await left.evaluate((grid) => grid.contains(document.activeElement));
    }
    expect(inList, 'Tab reaches the left list').toBe(true);
    await expectVisibleFocus(page);
    const key = await page.evaluate(
      () => document.activeElement?.closest('[role="row"]')?.getAttribute('data-key') ?? null,
    );
    expect(key, 'the focus is on a row of the list').not.toBeNull();
    const focusedRow = left.locator(`[role="row"][data-key="${key}"]`);
    // On the row itself, not on its grip: Space there would start a drag.
    await expect(focusedRow).toBeFocused();
    if ((await focusedRow.getAttribute('aria-selected')) !== 'true') {
      await page.keyboard.press('Space');
    }
    await expect(focusedRow).toHaveAttribute('aria-selected', 'true');
    await expect(moveRight).toBeEnabled();
    await resetFocus(page);
    await tabTo(page, moveRight, 200);
    await expectVisibleFocus(page);

    // Back leaves the page: the tabs and the columns replaced their entries.
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    await removeSources(owner);
  }
});
