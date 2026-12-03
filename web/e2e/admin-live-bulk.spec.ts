import { expect, test } from './fixtures';
import { assignRefused, channelRow, groups, sources, stubLive } from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// LA-05 with the BulkBar (concept 28, 15 section 3.5, stage 1b; AK-L-205 rest): 10'000 channels in
// the virtual table, rows chosen with Space, the bar with its count, «Alle 10'000 Treffer
// auswählen», one dialog per action with «Gilt für … Sender.», «Nummern vergeben …» with the
// channels that kept their number, the filter «Gruppe» in the address. Rule 8. Stubs until P6
// checks the page against the real server.

test.use({ serviceWorkers: 'block' });

const TOTAL = 10_000;

test('BulkBar: choose rows, widen to every match, one dialog per action @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, async (method, path, url, route) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/groups') return groups;
    if (method === 'GET' && path === '/duplicates') return { items: [], total: 0, offset: 0 };
    if (method === 'GET' && path === '/channels') {
      const group = url.searchParams.get('groupId');
      const offset = Number(url.searchParams.get('offset') ?? 0);
      const limit = Number(url.searchParams.get('limit') ?? 100);
      const total = group ? 6 : TOTAL;
      return {
        items: Array.from(
          { length: Math.max(0, Math.min(limit, total - offset)) },
          (_, i) => offset + i + 1,
        ).map(channelRow),
        total,
        offset,
        counts: { active: 9_800, total: TOTAL, byStatus: {} },
      };
    }
    if (method === 'GET' && /^\/channels\/\d+$/.test(path)) {
      const id = Number(path.split('/')[2]);
      return { ...channelRow(id), locks: [], streams: [], running: { viewers: 0 } };
    }
    if (method === 'POST' && path === '/channels/bulk') {
      const body = (calls.at(-1)?.body ?? {}) as { action?: string };
      // All or nothing: a number another channel holds refuses the whole numbering (409).
      if (body.action === 'assign_numbers') {
        await route.fulfill({ status: 409, json: assignRefused });
        return 'handled';
      }
      return { changed: 3, errors: [] };
    }
    return undefined;
  });
  await page.goto('/admin/live/channels');
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  await expect(table.getByRole('link', { name: 'Testkanal 1', exact: true })).toBeVisible();
  // No bar while nothing is chosen.
  const bar = page.getByRole('region', { name: 'Massenbearbeitung' });
  await expect(bar).toHaveCount(0);

  // Keyboard: Tab to the first row's box, Space chooses, ↓ goes to the next row's box.
  await resetFocus(page);
  const box1 = table.getByRole('checkbox', { name: 'Testkanal 1 auswählen' });
  await tabTo(page, box1, 60);
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, table.getByRole('checkbox', { name: 'Testkanal 2 auswählen' }));
  await page.keyboard.press('Space');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Space');
  await expect(bar).toContainText('3 ausgewählt');
  // Every match only once every row read so far is chosen (15 section 3.5).
  await expect(bar.getByRole('button', { name: /Treffer auswählen/ })).toHaveCount(0);

  // «Zu Gruppe hinzufügen …»: the dialog names its group and how many channels it touches.
  await bar.getByRole('button', { name: 'Zu Gruppe hinzufügen …' }).press('Enter');
  const add = page.getByRole('dialog', { name: 'Zu Gruppe hinzufügen' });
  await expect(add).toContainText('Gilt für 3 Sender.');
  await add.getByRole('combobox', { name: 'Gruppe' }).selectOption('3');
  await add.getByRole('button', { name: 'Anwenden' }).press('Enter');
  await expect(add).toHaveCount(0);
  await expect(page.getByText('3 Sender geändert.')).toBeVisible();
  expect(calls.find((call) => call.url === '/channels/bulk')?.body).toEqual({
    ids: [1, 2, 3],
    sort: 'number',
    action: 'add_group',
    groupId: 3,
  });

  // «Nummern vergeben …»: a number another channel holds stays with it, the dialog says which.
  await bar.getByRole('button', { name: 'Nummern vergeben …' }).press('Enter');
  const numbers = page.getByRole('dialog', { name: 'Nummern vergeben' });
  await expect(numbers.getByRole('textbox', { name: 'Nummern ab' })).toBeFocused();
  await page.keyboard.press('Control+a');
  await page.keyboard.type('101');
  await expect(numbers.getByRole('radio', { name: 'überschreiben' })).toBeChecked();
  await numbers.getByRole('button', { name: 'Nummern vergeben' }).press('Enter');
  // Nothing changed; the dialog stays open and names every row with its reason.
  await expect(numbers).toContainText('Nichts vergeben: Für 2 Sender passen die Nummern nicht.');
  await expect(numbers).toContainText('Testkanal 3: Nummer schon vergeben an Testkanal 40.');
  await expect(numbers).toContainText('Testkanal 2: Nummer ausserhalb des Bereichs');
  await expect(page.getByText(/Nummern? vergeben\.$/)).toHaveCount(0);
  // A start of 0 is an error at the field, before anything is sent.
  await numbers.getByRole('textbox', { name: 'Nummern ab' }).fill('0');
  await numbers.getByRole('button', { name: 'Nummern vergeben' }).press('Enter');
  await expect(numbers).toContainText('Mindestens 1.');
  const assign = calls.filter((call) => call.url === '/channels/bulk').at(-1);
  expect(assign?.body).toMatchObject({
    ids: [1, 2, 3],
    action: 'assign_numbers',
    numbers: { start: 101, step: 1, overwrite: true },
  });
  expect(calls.filter((call) => call.url === '/channels/bulk')).toHaveLength(2);
  await numbers.getByRole('button', { name: 'Abbrechen' }).press('Enter');
  await expect(numbers).toHaveCount(0);

  // The box in the header chooses every row read so far; then «Alle 10'000 Treffer auswählen».
  const all = table.getByRole('checkbox', { name: 'Alle Sender der Liste auswählen' });
  await all.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await expect(all).toBeChecked();
  await expect(bar).not.toContainText('3 ausgewählt');
  // «Alle 10'000 Treffer auswählen»: the boxes stay ticked, the action goes to the filter.
  await bar.getByRole('button', { name: /^Alle 10.000 Treffer auswählen$/ }).press('Enter');
  await expect(bar).toContainText(/Alle 10.000 Treffer ausgewählt/);
  await expect(table.getByRole('checkbox', { name: 'Testkanal 5 auswählen' })).toBeChecked();
  // Merging needs a choice of 2 to 20 named channels.
  await expect(bar.getByRole('button', { name: 'Zusammenführen …' })).toBeDisabled();
  await bar.getByRole('button', { name: 'Deaktivieren' }).press('Enter');
  const off = page.getByRole('dialog', { name: 'Sender deaktivieren' });
  await expect(off).toContainText(/Gilt für 10.000 Sender \(alle Treffer der Filter\)\./);
  await expect(off).toContainText('höchstens 12 Stunden');
  // Escape closes the dialog without a change.
  await page.keyboard.press('Escape');
  await expect(off).toHaveCount(0);
  expect(calls.filter((call) => call.url === '/channels/bulk')).toHaveLength(2);
  await bar.getByRole('button', { name: 'Aktivieren', exact: true }).press('Enter');
  const on = page.getByRole('dialog', { name: 'Sender aktivieren' });
  // The button says what it does.
  await on.getByRole('button', { name: 'Aktivieren' }).press('Enter');
  // The dialog closes once the server answered.
  await expect(on).toHaveCount(0);
  expect(calls.filter((call) => call.url === '/channels/bulk').at(-1)?.body).toEqual({
    filter: {},
    sort: 'number',
    action: 'enable',
  });

  // «Auswahl aufheben» hides the bar.
  await bar.getByRole('button', { name: 'Auswahl aufheben' }).press('Enter');
  await expect(bar).toHaveCount(0);

  // The filter «Gruppe» stands in the address and starts a new, empty choice.
  await page.getByLabel('Gruppe', { exact: true }).selectOption('1');
  await expect(page).toHaveURL(/groupId=1/);
  await expect(page.getByText(/^6 Sender$/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Filter Schweiz entfernen' })).toBeVisible();
  expect(calls.some((call) => call.url.includes('groupId=1'))).toBe(true);
  await resetFocus(page);
  await expectNoFocusTrap(page, 140);
});

test('«Nummern vergeben …» in the head numbers every match of the filters @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/groups') return groups;
    if (method === 'GET' && path === '/duplicates') return { items: [], total: 0, offset: 0 };
    if (method === 'GET' && path === '/channels')
      return {
        items: [1, 2, 3].map(channelRow),
        total: 3,
        offset: Number(url.searchParams.get('offset') ?? 0),
        counts: { active: 3, total: 3, byStatus: {} },
      };
    if (method === 'POST' && path === '/channels/bulk') return { changed: 3, errors: [] };
    return undefined;
  });
  await page.goto('/admin/live/channels?sort=name');
  // The button waits for the list: without channels there is nothing to number.
  const numbersAll = page.getByRole('button', { name: 'Alle Nummern vergeben …' });
  await expect(numbersAll).toBeEnabled();
  await numbersAll.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Nummern vergeben' });
  await expect(dialog).toContainText('In der aktuellen Sortierung (Name).');
  await expect(dialog).toContainText('Gilt für 3 Sender (alle Treffer der Filter).');
  // «nur leere füllen» with ↓ in the radio group.
  await dialog.getByRole('radio', { name: 'überschreiben' }).focus();
  await page.keyboard.press('ArrowDown');
  await expect(dialog.getByRole('radio', { name: 'nur leere füllen' })).toBeChecked();
  await dialog.getByRole('textbox', { name: 'Schritt' }).fill('10');
  await dialog.getByRole('textbox', { name: 'Schritt' }).press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText('3 Nummern vergeben.')).toBeVisible();
  expect(calls.find((call) => call.url === '/channels/bulk')?.body).toEqual({
    filter: {},
    sort: 'name',
    action: 'assign_numbers',
    numbers: { start: 1, step: 10, overwrite: false },
  });
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('on a phone the BulkBar holds its actions in one menu @keyboard', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/groups') return groups;
    if (method === 'GET' && path === '/duplicates') return { items: [], total: 0, offset: 0 };
    if (method === 'GET' && path === '/channels')
      return {
        items: [1, 2, 3].map(channelRow),
        total: 3,
        offset: Number(url.searchParams.get('offset') ?? 0),
        counts: { active: 3, total: 3, byStatus: {} },
      };
    return undefined;
  });
  await page.goto('/admin/live/channels');
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  await table.getByRole('checkbox', { name: 'Testkanal 1 auswählen' }).focus();
  await page.keyboard.press('Space');
  const bar = page.getByRole('region', { name: 'Massenbearbeitung' });
  await expect(bar).toContainText('1 ausgewählt');
  // The buttons give way to «Aktionen …»; the bar stays low.
  await expect(bar.getByRole('button', { name: 'Deaktivieren' })).toBeHidden();
  const box = await bar.boundingBox();
  expect(box?.height ?? 0).toBeLessThan(140);
  await bar.getByRole('button', { name: 'Aktionen …' }).press('Enter');
  await page.getByRole('menuitem', { name: 'Deaktivieren' }).press('Enter');
  await expect(page.getByRole('dialog', { name: 'Sender deaktivieren' })).toContainText(
    'Gilt für 1 Sender.',
  );
  await page.keyboard.press('Escape');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('«Löschen …» deletes every channel without source at once @keyboard', async ({ page }) => {
  // 1440 × 900: the sticky BulkBar must not cover the refusal (design review L2).
  await page.setViewportSize({ width: 1440, height: 900 });
  // Tenth addendum to question 37 (contract 1.56.0): the filter «Ohne Quelle», «Alle … Treffer
  // auswählen», «Löschen …» with its question; all or nothing, a channel with a source is named.
  const ORPHANS = 250;
  const orphan = (id: number) => ({
    ...channelRow(id),
    streamCount: 0,
    enabled: false,
    status: 'no_source' as const,
  });
  let refuseOnce = true;
  const calls = await stubLive(page, async (method, path, url, route) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/groups') return groups;
    if (method === 'GET' && path === '/duplicates') return { items: [], total: 0, offset: 0 };
    if (method === 'GET' && path === '/channels') {
      const none = url.searchParams.get('status') === 'no_source';
      const offset = Number(url.searchParams.get('offset') ?? 0);
      const limit = Number(url.searchParams.get('limit') ?? 100);
      const total = none ? ORPHANS : 3;
      return {
        items: Array.from(
          { length: Math.max(0, Math.min(limit, total - offset)) },
          (_, i) => offset + i + 1,
        ).map((id) => (none ? orphan(id) : channelRow(id))),
        total,
        offset,
        counts: { active: 3, total: ORPHANS + 3, byStatus: { no_source: ORPHANS } },
      };
    }
    if (method === 'GET' && /^\/channels\/\d+$/.test(path)) {
      const id = Number(path.split('/')[2]);
      return { ...channelRow(id), locks: [], streams: [], running: { viewers: 0 } };
    }
    if (method === 'POST' && path === '/channels/bulk') {
      // A source came back for one channel meanwhile: nothing deleted, that one named (409).
      if (refuseOnce) {
        refuseOnce = false;
        await route.fulfill({
          status: 409,
          json: { changed: 0, errors: [{ channelId: 7, code: 'has_source' }] },
        });
        return 'handled';
      }
      return { changed: ORPHANS, errors: [] };
    }
    return undefined;
  });
  await page.goto('/admin/live/channels');
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  const bar = page.getByRole('region', { name: 'Massenbearbeitung' });
  // A channel with a source: the bar offers no «Löschen …».
  await table.getByRole('checkbox', { name: 'Testkanal 1 auswählen' }).focus();
  await page.keyboard.press('Space');
  await expect(bar).toContainText('1 ausgewählt');
  await expect(bar.getByRole('button', { name: 'Löschen …' })).toHaveCount(0);

  // The filter «Ohne Quelle» starts a new choice; the box in the head, then every match.
  await page.getByLabel('Zustand').selectOption('no_source');
  await expect(page).toHaveURL(/status=no_source/);
  await expect(table.getByRole('link', { name: 'Testkanal 1', exact: true })).toBeVisible();
  const all = table.getByRole('checkbox', { name: 'Alle Sender der Liste auswählen' });
  await all.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await bar.getByRole('button', { name: /^Alle 250 Treffer auswählen$/ }).press('Enter');
  await expect(bar).toContainText('Alle 250 Treffer ausgewählt');

  // «Löschen …» asks first; Escape cancels without a call and gives the focus back.
  const remove = bar.getByRole('button', { name: 'Löschen …' });
  await remove.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const question = page.getByRole('alertdialog', { name: '250 Sender löschen?' });
  await expect(question).toContainText('Favoriten dieser Sender gehen verloren.');
  await expect(question).toContainText('Geplante Aufnahmen auf ihnen werden abgesagt');
  await page.keyboard.press('Escape');
  await expect(question).toHaveCount(0);
  await expectFocusOn(page, remove);
  expect(calls.filter((call) => call.url === '/channels/bulk')).toHaveLength(0);

  // The question opens with the focus on «Abbrechen»: Enter twice deletes nothing. Tab, then Enter
  // confirms; the server refuses all of it for one channel.
  const lists = () => calls.filter((call) => call.url.startsWith('/channels?')).length;
  await page.keyboard.press('Enter');
  await expect(question).toBeVisible();
  await expectFocusOn(page, question.getByRole('button', { name: 'Abbrechen' }));
  await page.keyboard.press('Tab');
  await expectFocusOn(page, question.getByRole('button', { name: 'Löschen', exact: true }));
  const before = lists();
  await page.keyboard.press('Enter');
  await expect(question).toHaveCount(0);
  // The refusal takes the focus, stands above the bar, and the list is read anew.
  const refusal = page.getByText('Nichts gelöscht: 1 Sender hat noch eine Quelle.');
  await expect(refusal).toBeVisible();
  await expect(page.getByText('Testkanal 7: hat noch eine Quelle.')).toBeVisible();
  // A named group; its start below the sticky header, its end above the bar.
  const notice = page.getByRole('group', {
    name: 'Nichts gelöscht: 1 Sender hat noch eine Quelle.',
  });
  await expectFocusOn(page, notice);
  await expect(notice).toContainText('Testkanal 7: hat noch eine Quelle.');
  const noticeBox = await notice.boundingBox();
  const barBox = await bar.boundingBox();
  const headerBox = await page.getByRole('banner').boundingBox();
  expect(noticeBox?.y ?? 0).toBeGreaterThanOrEqual((headerBox?.y ?? 0) + (headerBox?.height ?? 0));
  expect((noticeBox?.y ?? 0) + (noticeBox?.height ?? 0)).toBeLessThanOrEqual(barBox?.y ?? 0);
  await expect.poll(lists).toBeGreaterThan(before);
  expect(calls.filter((call) => call.url === '/channels/bulk').at(-1)?.body).toEqual({
    filter: { status: ['no_source'] },
    action: 'delete',
    sort: 'number',
  });

  // Again: every channel goes, the page says how many, the choice is gone, the focus on the h1.
  await remove.press('Enter');
  await question.getByRole('button', { name: 'Löschen', exact: true }).press('Enter');
  await expect(page.getByText('250 Sender gelöscht.')).toBeVisible();
  await expect(refusal).toHaveCount(0);
  await expect(bar).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 1, name: 'Sender' })).toBeFocused();
  expect(calls.filter((call) => call.url === '/channels/bulk')).toHaveLength(2);
  await resetFocus(page);
  await expectNoFocusTrap(page, 140);
});
