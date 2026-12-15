import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { addListFile, removeSources } from './livetv';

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
