import { expect, test } from './fixtures';
import {
  channelRow,
  duplicates,
  groups,
  mergeChannel,
  sources,
  stubLive,
} from './admin-live-stubs';
import { expectNoFocusTrap, expectVisibleFocus, resetFocus, tabTo } from './keyboard';

// LA-07, duplicates and merging (concept 28, 15 section 3.7, stage 1b; AK-L-207): the
// suggestions with reasons and the channel that stays, «Kein Duplikat», «Zusammenführen …» in
// four steps with the summary the server reads before anything changes (favourites that move,
// viewers whose playback ends) and the merge with that number as its confirmation; merging from
// the choice of LA-05. Rule 8. Stubs until P6.

test.use({ serviceWorkers: 'block' });

test('duplicates: «Kein Duplikat» and «Zusammenführen …» in four steps @keyboard', async ({
  page,
}) => {
  let list = duplicates.items;
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/groups') return groups;
    if (method === 'GET' && path === '/duplicates')
      return { items: list, total: list.length, offset: 0 };
    if (method === 'GET' && path === '/channels')
      return {
        items: [1, 2, 3, 4].map(channelRow),
        total: 4,
        offset: Number(url.searchParams.get('offset') ?? 0),
        counts: { active: 4, total: 4, byStatus: {} },
      };
    if (method === 'GET' && path === '/channels/1')
      return mergeChannel(1, { number: 1, favorites: 12 });
    if (method === 'GET' && path === '/channels/2') return mergeChannel(2, { favorites: 4 });
    if (method === 'POST' && path === '/duplicates/dismiss') {
      list = list.slice(0, 1);
      return 204;
    }
    if (method === 'POST' && path === '/channels/merge/preview') {
      const body = calls.at(-1)?.body as { keepId: number; streamOrder: number[] };
      return {
        keepId: body.keepId,
        favoritesMoved: 4,
        duplicatesDropped: 1,
        scheduledMoved: 2,
        running: { viewers: 2 },
        streamIds: body.streamOrder,
      };
    }
    if (method === 'POST' && path === '/channels/merge') {
      list = [];
      const kept = mergeChannel(1, { number: 1, favorites: 16 });
      return { ...kept, streams: [...kept.streams, ...mergeChannel(2).streams] };
    }
    return undefined;
  });
  await page.goto('/admin/live/channels?tab=duplicates');
  const tab = page.getByRole('tab', { name: /^Duplikate/ });
  await expect(tab).toHaveAttribute('aria-selected', 'true');
  await expect(tab).toContainText('2');
  const table = page.getByRole('table', { name: 'Mögliche Duplikate' });
  const first = table.getByRole('row', { name: /Testkanal 1 HD/ });
  await expect(first).toContainText('gleiche EPG-Kennung «Testkanal1.invalid»');
  await expect(first).toContainText('«Testkanal 1» bleibt');
  const second = table.getByRole('row', { name: /Testkanal Drei/ });
  await expect(second).toContainText('Name gleich nach Bereinigung, gleiche Stream-Adresse');

  // «Kein Duplikat»: the server remembers the pair, the suggestion goes.
  await resetFocus(page);
  const dismiss = second.getByRole('button', {
    name: /Testkanal 3, Testkanal Drei: kein Duplikat/,
  });
  await tabTo(page, dismiss, 60);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  // It cannot be taken back, so it asks first.
  const ask = page.getByRole('alertdialog', {
    name: 'Testkanal 3, Testkanal Drei als «Kein Duplikat» merken?',
  });
  await expect(ask).toContainText('Das lässt sich nicht rückgängig machen');
  await ask.getByRole('button', { name: 'Kein Duplikat' }).press('Enter');
  await expect(
    page.getByText('Slouchcat merkt sich: Testkanal 3, Testkanal Drei sind keine Duplikate.'),
  ).toBeVisible();
  expect(calls.find((call) => call.url === '/duplicates/dismiss')?.body).toEqual({
    channelIds: [3, 4],
  });
  await expect(table.getByRole('row', { name: /Testkanal Drei/ })).toHaveCount(0);

  // «Zusammenführen …»: step 1 suggests the channel with a number and most favourites.
  await first.getByRole('button', { name: /zusammenführen$/ }).press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Sender zusammenführen' });
  const keep = dialog.getByRole('radiogroup', { name: '1 · Welcher Sender bleibt?' });
  await expect(
    keep.getByRole('radio', { name: /^Testkanal 1 · Nr\. 1 · 12 Favoriten/ }),
  ).toBeChecked();
  // Step 2: the name comes from the other channel; the groups are united.
  await dialog
    .getByRole('combobox', { name: 'Name' })
    .selectOption({ label: 'von «Testkanal 1 HD» · ohne Nummer · Beispielanbieter Xtream' });
  await expect(dialog.getByRole('switch', { name: 'Gruppen vereinigen' })).toBeChecked();
  // Step 3: the ranking of the streams; the other channel's stream moves to place 1.
  await dialog
    .getByRole('combobox', { name: 'Platz für Testkanal 1 HD Xtream' })
    .selectOption({ label: 'Platz 1' });
  // Step 4: the summary from the server, with the viewers whose playback ends.
  const summary = dialog.getByRole('region', { name: '4 · Zusammenfassung' });
  await expect(summary).toContainText('«Testkanal 1 HD» bleibt.');
  await expect(summary).toContainText('«Testkanal 1 HD Xtream» wird zur Hauptquelle.');
  await expect(summary).toContainText('4 Favoriten gehen auf «Testkanal 1 HD» über.');
  // Stage 5 (08 3.8): the appointments of recordings that move.
  await expect(summary).toContainText('2 geplante Aufnahmen gehen auf «Testkanal 1 HD» über.');
  await expect(summary).toContainText('1 doppelter Eintrag entfällt');
  await expect(summary).toContainText('Gerade schauen 2 Zuschauer einen der aufgegebenen Sender.');
  const preview = calls.filter((call) => call.url === '/channels/merge/preview').at(-1);
  expect(preview?.body).toEqual({
    keepId: 1,
    mergeIds: [2],
    take: { name: 2 },
    unionGroups: true,
    streamOrder: [102, 101],
  });
  await dialog.getByRole('button', { name: 'Zusammenführen', exact: true }).press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(
    page.getByText('«Testkanal 1» hat jetzt 2 Quellen in dieser Rangfolge.'),
  ).toBeVisible();
  // The merged suggestion is gone: the focus goes to the h1, not to the end of the document.
  await expect(page.getByRole('heading', { level: 1, name: 'Sender' })).toBeFocused();
  const merge = calls.find((call) => call.url.startsWith('/channels/merge?'));
  expect(merge?.url).toBe('/channels/merge?confirm=2');
  expect(merge?.body).toMatchObject({ keepId: 1, mergeIds: [2], streamOrder: [102, 101] });
  await expect(page.getByText('Keine möglichen Duplikate.')).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('merging from the choice of LA-05; Escape changes nothing @keyboard', async ({ page }) => {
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
    if (method === 'GET' && path === '/channels/1')
      return mergeChannel(1, { number: 1, favorites: 12 });
    if (method === 'GET' && path === '/channels/2') return mergeChannel(2, { favorites: 4 });
    if (method === 'POST' && path === '/channels/merge/preview')
      return {
        keepId: 1,
        favoritesMoved: 4,
        duplicatesDropped: 0,
        running: { viewers: 0 },
        streamIds: [101, 102],
      };
    return undefined;
  });
  await page.goto('/admin/live/channels');
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  await table.getByRole('checkbox', { name: 'Testkanal 1 auswählen' }).focus();
  await page.keyboard.press('Space');
  const bar = page.getByRole('region', { name: 'Massenbearbeitung' });
  // One channel is no merge.
  await expect(bar.getByRole('button', { name: 'Zusammenführen …' })).toBeDisabled();
  await table.getByRole('checkbox', { name: 'Testkanal 2 auswählen' }).focus();
  await page.keyboard.press('Space');
  await bar.getByRole('button', { name: 'Zusammenführen …' }).press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Sender zusammenführen' });
  await expect(dialog.getByRole('region', { name: '4 · Zusammenfassung' })).toContainText(
    '«Testkanal 1 HD Xtream» wird zur Ersatzquelle 2.',
  );
  // ↓ in step 1 chooses the other channel to stay; its stream leads now.
  await dialog.getByRole('radio', { name: /^Testkanal 1 · Nr\. 1/ }).focus();
  await page.keyboard.press('ArrowDown');
  await expect(dialog.getByRole('radio', { name: /^Testkanal 1 HD/ })).toBeChecked();
  await expect
    .poll(
      () =>
        (
          calls.filter((call) => call.url === '/channels/merge/preview').at(-1)?.body as {
            keepId?: number;
          }
        )?.keepId,
    )
    .toBe(2);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  expect(calls.some((call) => call.url.startsWith('/channels/merge?'))).toBe(false);
  // The choice stays for another action.
  await expect(bar).toContainText('2 ausgewählt');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});
