import { expect, test } from './fixtures';
import { channel, channelRow, groups, sources, stubLive } from './admin-live-stubs';
import { expectFocusOn, expectNoFocusTrap, expectVisibleFocus, resetFocus } from './keyboard';

// LA-08, the channel groups (concept 28, 15 section 3.8, stage 1b; AK-L-208): groups from the
// sources and own ones, «Für Zuschauer sichtbar», the order by a select per row, «Gruppe
// hinzufügen» and «Bearbeiten» in one editor with search and multiple choice, «Löschen» only for
// own groups, with the question. The tabs of LA-05 by arrow keys. Rule 8. Stubs until P6.

test.use({ serviceWorkers: 'block' });

test('groups: tabs by arrows, visibility, order, add and delete by keyboard @keyboard', async ({
  page,
}) => {
  let list = groups.map((group) => ({ ...group }));
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/duplicates') return { items: [], total: 0, offset: 0 };
    if (method === 'GET' && path === '/groups') return list;
    if (method === 'GET' && path === '/channels') {
      const q = url.searchParams.get('q');
      const ids = url.searchParams.get('groupId') === '3' ? [5, 6] : q ? [42] : [1, 2, 3, 4];
      return {
        items: ids.map(channelRow),
        total: ids.length,
        offset: 0,
        counts: { active: 4, total: 4, byStatus: {} },
      };
    }
    if (method === 'PATCH' && path === '/groups/2') {
      list = list.map((group) => (group.id === 2 ? { ...group, visible: false } : group));
      return list.find((group) => group.id === 2);
    }
    if (method === 'PUT' && path === '/groups/order') {
      const ids = [2, 1, 3, 4];
      list = ids.map((id, position) => ({ ...list.find((group) => group.id === id)!, position }));
      return list;
    }
    if (method === 'POST' && path === '/groups') {
      const created = {
        id: 5,
        name: 'Sport am Abend',
        origin: 'own' as const,
        visible: true,
        position: 4,
        channelCount: 2,
      };
      list = [...list, created];
      return created;
    }
    if (method === 'PATCH' && path === '/groups/3') return { ...list[2], name: 'Abends' };
    if (method === 'DELETE' && path === '/groups/4') {
      list = list.filter((group) => group.id !== 4);
      return 204;
    }
    return undefined;
  });
  await page.goto('/admin/live/channels');
  // The tabs: ← and → move between them and select; the address keeps the tab.
  const tabs = page.getByRole('tablist', { name: 'Sender, Gruppen und Duplikate' });
  const channelsTab = tabs.getByRole('tab', { name: 'Sender' });
  await channelsTab.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowRight');
  const groupsTab = tabs.getByRole('tab', { name: /^Gruppen/ });
  await expect(groupsTab).toHaveAttribute('aria-selected', 'true');
  await expect(page).toHaveURL(/tab=groups/);
  await expect(groupsTab).toContainText('4');
  await expect(
    page.getByText('Gruppen ordnen Sender für die Zuschauer. Sie sind keine Rechte:', {
      exact: false,
    }),
  ).toBeVisible();

  const table = page.getByRole('table', { name: 'Sendergruppen' });
  const schweiz = table.getByRole('row', { name: /Schweiz/ });
  await expect(schweiz).toContainText('aus Quelle «Kabel Beispiel» · Kategorie «CH | Allgemein»');
  // A group from a source can be edited, not deleted; an own one can be deleted.
  await expect(schweiz.getByRole('button', { name: 'Schweiz löschen' })).toHaveCount(0);
  await expect(table.getByRole('button', { name: 'Abends löschen' })).toBeVisible();

  // «Für Zuschauer sichtbar» with Space.
  const visible = table.getByRole('switch', { name: 'Nachrichten für Zuschauer sichtbar' });
  await visible.focus();
  await page.keyboard.press('Space');
  await expect(page.getByText('«Nachrichten» ist für Zuschauer ausgeblendet.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ visible: false });

  // The order: the select of «Nachrichten» to place 1; the others move along.
  const place = table.getByRole('combobox', { name: 'Platz für Nachrichten' });
  await place.selectOption({ label: 'Platz 1' });
  await expect(table.getByRole('rowheader').first()).toHaveText('Nachrichten');
  expect(calls.find((call) => call.url === '/groups/order')?.body).toEqual({
    groupIds: [2, 1, 3, 4],
  });

  // «Gruppe hinzufügen»: name, search, Space chooses, the chosen list, «Speichern».
  await page.getByRole('button', { name: 'Gruppe hinzufügen' }).first().press('Enter');
  const editor = page.getByRole('dialog', { name: 'Gruppe hinzufügen' });
  await expect(editor.getByRole('textbox', { name: 'Name' })).toBeFocused();
  await page.keyboard.type('Sport am Abend');
  const pick = editor.getByRole('checkbox', { name: '1 · Testkanal 1' });
  await pick.focus();
  await page.keyboard.press('Space');
  await editor.getByRole('checkbox', { name: '2 · Testkanal 2' }).focus();
  await page.keyboard.press('Space');
  await expect(editor).toContainText('Gewählt: 2 Sender');
  // The search asks the server; the chosen ones stay.
  await editor.getByRole('searchbox', { name: 'Sender suchen' }).fill('Testkanal 42');
  await expect(editor.getByRole('checkbox', { name: '42 · Testkanal 42' })).toBeVisible();
  await expect(editor).toContainText('Gewählt: 2 Sender');
  const unpick = editor.getByRole('button', { name: '2 · Testkanal 2 aus der Gruppe nehmen' });
  await unpick.press('Enter');
  await expect(editor).toContainText('Gewählt: 1 Sender');
  await editor.getByRole('checkbox', { name: '42 · Testkanal 42' }).focus();
  await page.keyboard.press('Space');
  await editor.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(editor).toHaveCount(0);
  await expect(page.getByText('Gruppe «Sport am Abend» ist gespeichert.')).toBeVisible();
  expect(calls.find((call) => call.method === 'POST' && call.url === '/groups')?.body).toEqual({
    name: 'Sport am Abend',
    visible: true,
    channelIds: [1, 42],
  });

  // «Bearbeiten» of an own group: its channels are loaded; Escape closes without a change.
  await table.getByRole('button', { name: 'Abends bearbeiten' }).press('Enter');
  const edit = page.getByRole('dialog', { name: 'Gruppe «Abends» bearbeiten' });
  await expect(edit).toContainText('Gewählt: 2 Sender');
  await page.keyboard.press('Escape');
  await expect(edit).toHaveCount(0);
  await expectFocusOn(page, table.getByRole('button', { name: 'Abends bearbeiten' }));

  // A group from a source: rename and hide only; its channels come from the source.
  await table.getByRole('button', { name: 'Schweiz bearbeiten' }).press('Enter');
  const sourceGroup = page.getByRole('dialog', { name: 'Gruppe «Schweiz» bearbeiten' });
  await expect(sourceGroup).toContainText('Die Sender dieser Gruppe liefert die Quelle');
  await expect(sourceGroup.getByRole('searchbox')).toHaveCount(0);
  await page.keyboard.press('Escape');

  // «Löschen» asks; no channel is deleted.
  await table.getByRole('button', { name: 'Archiv löschen' }).press('Enter');
  const ask = page.getByRole('alertdialog', { name: 'Gruppe «Archiv» löschen?' });
  await expect(ask).toContainText('nur die Gruppe verschwindet');
  await ask.getByRole('button', { name: 'Löschen' }).press('Enter');
  await expect(page.getByText('Gruppe «Archiv» ist gelöscht.')).toBeVisible();
  await expect(table.getByRole('row', { name: /Archiv/ })).toHaveCount(0);

  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('LA-06: groups by multiple choice, an own logo file, «Als eigenen Sender abtrennen» @keyboard', async ({
  page,
}) => {
  let current = {
    ...channel(1, 2),
    locks: [] as string[],
    groupIds: [1],
    groupNames: ['Schweiz'],
    logoMode: 'source',
  };
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/groups') return groups;
    if (method === 'GET' && path === '/duplicates') return { items: [], total: 0, offset: 0 };
    if (method === 'GET' && path === '/channels')
      return {
        items: [1, 2].map(channelRow),
        total: 2,
        offset: Number(url.searchParams.get('offset') ?? 0),
        counts: { active: 2, total: 2, byStatus: {} },
      };
    if (method === 'GET' && path === '/channels/1') return current;
    if (method === 'PATCH' && path === '/channels/1') {
      current = { ...current, groupIds: [1, 3], groupNames: ['Schweiz', 'Abends'] };
      return current;
    }
    if (method === 'PUT' && path === '/channels/1/logo') {
      current = { ...current, logoMode: 'upload', locks: ['logo'] };
      return current;
    }
    if (method === 'POST' && path === '/channels/1/streams/102/split') {
      current = { ...current, streams: current.streams.slice(0, 1) };
      return { ...channel(9), name: 'Beispielanbieter Xtream Kanal' };
    }
    return undefined;
  });
  await page.goto('/admin/live/channels?edit=1');
  const dialog = page.getByRole('dialog', { name: 'Testkanal 1' });
  const panel = (name: string) => dialog.getByRole('button', { name: new RegExp(`^${name}`) });
  // «Gruppen»: every group as a box, own ones and those of the lists; Space adds «Abends».
  await panel('Gruppen').focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const boxes = dialog.getByRole('group', { name: 'Gruppen des Senders' });
  await expect(boxes.getByRole('checkbox', { name: 'Schweiz' })).toBeChecked();
  await expect(dialog).toContainText('für Zuschauer ausgeblendet');
  await boxes.getByRole('checkbox', { name: 'Abends' }).focus();
  await page.keyboard.press('Space');
  // «Logo»: «Datei hochladen», a file goes up with «Speichern».
  await panel('Logo').press('Enter');
  await dialog.getByRole('radio', { name: 'aus der Quelle' }).focus();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  await expect(dialog.getByRole('radio', { name: 'Datei hochladen' })).toBeChecked();
  await dialog.locator('input[type=file]').setInputFiles({
    name: 'logo.png',
    mimeType: 'image/png',
    buffer: Buffer.from('89504e470d0a1a0a', 'hex'),
  });
  await expect(dialog).toContainText('Gewählt: logo.png.');
  await dialog.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(page.getByText('«Testkanal 1» ist gespeichert.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ groupIds: [1, 3] });
  expect(calls.some((call) => call.method === 'PUT' && call.url === '/channels/1/logo')).toBe(true);
  await expect(dialog).toContainText('hochgeladene Datei');

  // «Quellen» → «Als eigenen Sender abtrennen» asks, with the viewers that end within 5 s.
  await panel('Quellen').press('Enter');
  await dialog
    .getByRole('button', { name: 'Beispielanbieter Xtream als eigenen Sender abtrennen' })
    .press('Enter');
  const ask = page.getByRole('alertdialog', {
    name: '«Beispielanbieter Xtream» als eigenen Sender abtrennen?',
  });
  await expect(ask).toContainText('Favoriten bleiben bei «Testkanal 1».');
  await expect(ask).toContainText('enden 2 Wiedergaben innert 5 Sekunden');
  await ask.getByRole('button', { name: 'Abtrennen' }).press('Enter');
  await expect(
    page.getByText('«Beispielanbieter Xtream Kanal» ist jetzt ein eigener Sender.'),
  ).toBeVisible();
  expect(calls.find((call) => call.url.includes('/split'))?.url).toBe(
    '/channels/1/streams/102/split?confirm=2',
  );
  // The focus goes to the list of streams, not lost with the button that asked.
  await expectFocusOn(page, dialog.getByRole('list', { name: 'Quellen' }));
  // The only stream left cannot be split off.
  await expect(dialog.getByRole('button', { name: /als eigenen Sender abtrennen/ })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});
