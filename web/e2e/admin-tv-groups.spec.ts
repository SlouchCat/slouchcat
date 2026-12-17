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
  expectTop,
  focusGroupRow,
  groupChannels,
  groupIdOf,
  pointAt,
  pressBox,
  removeSources,
  scrollToY,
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
// above the list (reached before it) hides them and shows them again; «Löschen» asks after the
// dry run and says the channels stay; the bar deletes the selection. Visible focus, no focus
// trap, Back leaves.

const SOURCE = 'E2E Gruppen';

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

    // The tabs by arrows: «Übersicht», «Quellen», «Sender», «Gruppen».
    await resetFocus(page);
    await tabTo(page, page.getByRole('tab', { name: 'Übersicht' }), 30);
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

    // The search keeps the own groups; Space on the box of every hit selects them, the bar
    // above the list hides them by their ids and shows them again.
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
    // The bar comes before the list.
    const hideAll = bar.getByRole('button', { name: 'Ausblenden' });
    await tabTo(page, hideAll, 10);
    expect(
      await table.evaluate((node) => node.contains(document.activeElement)),
      'the bar is reached before the list',
    ).toBe(false);
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${E2E_GROUP_COUNT} Gruppen ausgeblendet.`)).toBeVisible();
    await expect(bar).toHaveCount(0);
    await expectFocusOn(page, search);
    await expect
      .poll(async () =>
        (await e2eGroups(owner)).filter((group) => group.hidden).map((group) => group.name),
      )
      .toHaveLength(E2E_GROUP_COUNT);
    await tabTo(page, every, 20);
    await page.keyboard.press('Space');
    await tabTo(page, bar.getByRole('button', { name: 'Einblenden' }), 10);
    await page.keyboard.press('Enter');
    await expect(page.getByText(`${E2E_GROUP_COUNT} Gruppen eingeblendet.`)).toBeVisible();
    await expect
      .poll(async () => (await e2eGroups(owner)).some((group) => group.hidden))
      .toBe(false);

    // The bar deletes the selection after the dry run: own groups, no channels.
    await tabTo(page, every, 20);
    await page.keyboard.press('Space');
    await tabTo(page, bar.getByRole('button', { name: 'Löschen …' }), 10);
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

// What the pointer acts on stays where it is on the screen while the bar comes and goes (review
// of package 14, M1, M4): a ticked row, the next row after an action with its line above the
// tabs, the head box above the bar. At three widths, on a page that scrolls.
test('rows and the head box of «Gruppen» stay in place while the bulk bar changes', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await addListFile(owner, SOURCE);
    await addGroups(owner);
    await page.goto('/admin/tv?tab=gruppen');
    const table = page.getByRole('table', { name: 'Gruppen' });
    const box = (n: string) => table.getByRole('checkbox', { name: `E2E Gruppe ${n} auswählen` });
    const row = (n: string) => box(n).locator('xpath=ancestor::tr[1]');
    const bar = page.getByRole('region', { name: 'Aktionen für die ausgewählten Gruppen' });
    const head = page.getByRole('checkbox', { name: /^Alle \d+ Treffer auswählen$/ });
    await expect(box('05')).toBeVisible();

    for (const [width, height] of [
      [1440, 900],
      [768, 1024],
      [390, 844],
    ] as const) {
      await page.setViewportSize({ width, height });
      const at = Math.round(height * 0.6);

      // 1. Ticking a row: the bar comes above the list, the row stays.
      await scrollToY(row('05'), at);
      let before = await topOf(row('05'));
      await pressBox(box('05'));
      await expect(bar).toBeVisible();
      await expectTop(row('05'), before, `${width}: ticked row`);

      // 2. After an action its line stands above the tabs; the next ticked row stays.
      const hide = bar.getByRole('button', { name: 'Ausblenden', exact: true });
      if (await hide.isVisible()) await pointAt(page, hide);
      else {
        await bar.getByRole('combobox', { name: 'Aktion' }).selectOption('hide');
        await pointAt(page, bar.getByRole('button', { name: 'Ausführen' }));
      }
      await expect(page.getByText('1 Gruppe ausgeblendet.', { exact: true })).toBeVisible();
      await expect(bar).toHaveCount(0);
      await scrollToY(row('07'), at);
      before = await topOf(row('07'));
      await pressBox(box('07'));
      await expect(bar).toBeVisible();
      await expectTop(row('07'), before, `${width}: next row after an action`);
      await bar.getByRole('button', { name: 'Auswahl aufheben' }).click();
      await expect(bar).toHaveCount(0);

      // 3. The head box stands above the place of the bar: it stays under the pointer.
      // (Its label, the box on the screen: the input in it is visually hidden.)
      const headBox = head.locator('xpath=ancestor::label[1]');
      if (width === 390) {
        // A touch target of 44 px below 600 px (QA N8).
        expect((await headBox.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(44);
      }
      await scrollToY(headBox, Math.round(height * 0.4));
      before = await topOf(headBox);
      await pressBox(head);
      await expect(bar).toBeVisible();
      await expectTop(headBox, before, `${width}: head box`);
      await bar.getByRole('button', { name: 'Auswahl aufheben' }).click();
      await expect(bar).toHaveCount(0);
    }
  } finally {
    await removeSources(owner);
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
