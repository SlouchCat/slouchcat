import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { addListFile, groupChannels, groupIdOf, removeSources } from './livetv';

// /admin/tv «Gruppen» (concept 31 package 10, 11.6) by keyboard (rule 8) against the real
// administration API, without a stream (build plan B.32): a list file brings the groups «E2E
// Nachrichten» (two channels) and «E2E Sport» (one). →/← reach the tab between «Sender» and
// «Programmdaten» (the address follows); Enter on «nach oben» moves a group and the focus stays
// in its row, ↓ goes to the same control of the next row; «Umbenennen» refuses a name another
// group has at the field (Escape returns the focus first); «Gruppe hinzufügen» puts a new one at
// the end; «Löschen» asks first and says the channels stay. Visible focus, no focus trap, Back
// leaves.

const SOURCE = 'E2E Gruppen';

interface Group {
  id: number;
  name: string;
  channelCount: number;
}

test('order, rename, add and delete channel groups by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  const stored = async (): Promise<Group[]> => {
    const response = await owner.get('/api/v1/admin/live/groups');
    expect(response.status(), await response.text()).toBe(200);
    const { groups } = (await response.json()) as { groups: Group[] };
    return groups.filter((group) => group.name.startsWith('E2E '));
  };
  try {
    await addListFile(owner, SOURCE);
    expect((await stored()).map((group) => [group.name, group.channelCount])).toEqual([
      ['E2E Nachrichten', 2],
      ['E2E Sport', 1],
    ]);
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
      table.getByRole('row').filter({ has: page.getByRole('rowheader', { name, exact: true }) });
    await expect(row('E2E Nachrichten')).toContainText('2 Sender');
    await expect(row('E2E Sport')).toContainText('1 Sender');

    // «E2E Sport nach oben»: the order is stored at once, the focus stays in the row.
    const up = table.getByRole('button', { name: 'E2E Sport nach oben' });
    await resetFocus(page);
    await tabTo(page, up, 60);
    await page.keyboard.press('Enter');
    await expect(page.getByText(/^E2E Sport steht jetzt an Stelle \d+\.$/)).toBeVisible();
    await expect(page.locator(':focus')).toHaveAccessibleName(/^E2E Sport nach (oben|unten)$/);
    await expectVisibleFocus(page);
    await expect
      .poll(async () => (await stored()).map((group) => group.name))
      .toEqual(['E2E Sport', 'E2E Nachrichten']);
    // ↓ goes to the first control of the same column in the next row, «E2E Nachrichten».
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, table.getByRole('button', { name: 'E2E Nachrichten nach oben' }));

    // «Umbenennen»: Escape closes onto the row's button; a name another group has (without
    // regard to case) stays at the field, then the new name is saved with Enter.
    const rename = table.getByRole('button', { name: 'E2E Sport umbenennen' });
    await resetFocus(page);
    await tabTo(page, rename, 60);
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
    await expect(row('E2E Sport HD')).toContainText('1 Sender');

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
    await expect(row('E2E Kinder')).toContainText('0 Sender');
    await expect
      .poll(async () => (await stored()).map((group) => group.name))
      .toEqual(['E2E Sport HD', 'E2E Nachrichten', 'E2E Kinder']);

    // «Löschen» asks first and says the channels stay; Escape keeps the group, Enter deletes it.
    const remove = table.getByRole('button', { name: 'E2E Nachrichten löschen' });
    await resetFocus(page);
    await tabTo(page, remove, 60);
    await page.keyboard.press('Enter');
    const question = page.getByRole('alertdialog', { name: 'E2E Nachrichten löschen?' });
    await expect(
      question.getByText('Die 2 Sender bleiben; sie sind danach nur nicht mehr in dieser Gruppe.'),
    ).toBeVisible();
    await expectFocusOn(page, question.getByRole('button', { name: 'Löschen' }));
    await page.keyboard.press('Escape');
    await expect(question).toHaveCount(0);
    await expectFocusOn(page, remove);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, question.getByRole('button', { name: 'Löschen' }));
    await page.keyboard.press('Enter');
    await expect(page.getByText('E2E Nachrichten ist gelöscht.')).toBeVisible();
    await expect(row('E2E Nachrichten')).toHaveCount(0);
    // The channels stay.
    const channels = await owner.get('/api/v1/admin/live/channels?q=E2E');
    const { channels: left } = (await channels.json()) as { channels: { name: string }[] };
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
    await expect(row(/^E2E Sport/)).toContainText('1 Sender');

    // «Ausgeblendet»: Space stores it at once; the row says so, the viewers lose the group and
    // its only channel. Space again shows it again.
    const hide = table.getByRole('switch', { name: 'E2E Sport ausgeblendet' });
    await resetFocus(page);
    await tabTo(page, hide, 60);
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
    const arrange = table.getByRole('button', { name: 'Sender von E2E Nachrichten ordnen' });
    await resetFocus(page);
    await tabTo(page, arrange, 80);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(new RegExp(`[?&]links=${news}&rechts=alle$`));
    await expect(page.getByRole('button', { name: /^Sender ordnen/ })).toHaveAttribute(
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
