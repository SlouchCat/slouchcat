import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  channel,
  channelRow,
  duplicates,
  epgChannels,
  epgMapping,
  epgMappingPage,
  epgSources,
  groups,
  mergeChannel,
  sources,
  stubLive,
} from './admin-live-stubs';
import { expectFocusOn, expectNoFocusTrap, expectVisibleFocus, resetFocus } from './keyboard';

type Schemas = components['schemas'];

// LA-11, the mapping of channels to EPG channels (concept 28, 15 section 3.11, 09 5; AK-L-211):
// the counts per kind as a filter in the address, «Bestätigen», «Alle sicheren übernehmen» after a
// question (rank 90 only, E-28-26 (a)), «Ändern …» with the search over every EPG channel and its
// next two programmes, «Ohne Programmdaten», «Automatisch zuordnen». LA-06 «Programmdaten» and the
// merge «Programmdaten von» (B-10 of stage 1b). Rule 8. Stubs until P10.

test.use({ serviceWorkers: 'block' });

test('LA-11: filter, confirm, apply all sure ones, change, without and auto @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/epg/sources') return epgSources;
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/epg/mappings')
      return epgMappingPage(
        url.searchParams.getAll('mode'),
        url.searchParams.get('q') ?? undefined,
      );
    if (method === 'GET' && path === '/epg/channels') return epgChannels;
    if (method === 'POST' && path === '/epg/mappings/accept-suggestions') {
      const body = calls.at(-1)?.body as { allRank?: number };
      return {
        accepted: body.allRank === 90 ? 3 : 1,
      } satisfies Schemas['LiveEpgSuggestionAccepted'];
    }
    if (method === 'PUT' && path === '/epg/mappings/1')
      return {
        ...epgMapping(1),
        mode: 'manual',
        reason: 'admin',
      } satisfies Schemas['LiveEpgMapping'];
    if (method === 'PUT' && path === '/epg/mappings/3')
      return { ...epgMapping(3), mode: 'none' } satisfies Schemas['LiveEpgMapping'];
    if (method === 'POST' && path === '/epg/mappings/auto')
      return { mapped: 9, remaining: 3 } satisfies Schemas['LiveEpgAutoMappingResult'];
    return undefined;
  });
  await page.goto('/admin/live/epg?tab=mapping');
  await expect(page.getByRole('tab', { name: /^Zuordnungen/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  const table = page.getByRole('table', { name: 'Zuordnungen der Sender' });
  await expect(table.getByRole('row', { name: /Testkanal 1/ })).toContainText(
    'XMLTV Beispiel › Testkanal Eins (eins.invalid)',
  );
  await expect(table.getByRole('row', { name: /Testkanal 1/ })).toContainText(
    'gleiche Kennung (tvg-id)',
  );
  await expect(table.getByRole('row', { name: /Testkanal 2/ })).toContainText(
    'Vorschlag: XMLTV Beispiel › Testkanal 2 (zwei.invalid)',
  );
  await expect(table.getByRole('row', { name: /Testkanal 4/ })).toContainText('verwaist');

  // The filter: a toolbar, ← and → move, Space presses; the address keeps it.
  const toolbar = page.getByRole('toolbar', { name: 'Zuordnungen filtern' });
  await toolbar.getByRole('button', { name: /^Alle/ }).focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  await expect(toolbar.getByRole('button', { name: /^Unsicher/ })).toBeFocused();
  await page.keyboard.press('Space');
  await expect(page).toHaveURL(/mode=suggested/);
  await expect(table.getByRole('row')).toHaveCount(2);
  expect(calls.some((call) => call.url.includes('/epg/mappings?mode=suggested'))).toBe(true);

  // «Bestätigen» turns the suggestion into a mapping by hand.
  await table
    .getByRole('button', { name: 'Vorschlag für «Testkanal 2» bestätigen' })
    .press('Enter');
  await expect(
    page.getByText('Zuordnung für «Testkanal 2» bestätigt; sie gilt jetzt als «von Hand».'),
  ).toBeVisible();
  expect(calls.find((call) => call.url === '/epg/mappings/accept-suggestions')?.body).toEqual({
    channelIds: [2],
  });

  // «Alle sicheren übernehmen» asks first, then takes rank 90 only.
  await expect(page.getByText('3 Vorschläge warten auf deine Prüfung')).toBeVisible();
  await page.getByRole('button', { name: 'Alle sicheren übernehmen' }).press('Enter');
  const ask = page.getByRole('alertdialog', { name: 'Alle eindeutigen Vorschläge übernehmen?' });
  await expect(ask).toContainText('(Rang 90)');
  await ask.getByRole('button', { name: 'Übernehmen' }).press('Enter');
  await expect(page.getByText('3 Vorschläge übernommen.')).toBeVisible();
  expect(
    calls.filter((call) => call.url === '/epg/mappings/accept-suggestions').at(-1)?.body,
  ).toEqual({ allRank: 90 });

  // Back to all; «Ändern …» searches every EPG channel and saves the choice as «von Hand».
  await toolbar.getByRole('button', { name: /^Alle/ }).press('Space');
  await expect(page).not.toHaveURL(/mode=/);
  const change = table.getByRole('button', { name: 'Zuordnung von «Testkanal 1» ändern' });
  await change.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'EPG-Kanal für «Testkanal 1» wählen' });
  const search = dialog.getByRole('searchbox', { name: 'EPG-Kanal suchen' });
  await expect(search).toBeFocused();
  await search.fill('Eins');
  await expect.poll(() => calls.some((call) => call.url === '/epg/channels?q=Eins')).toBe(true);
  const hits = dialog.getByRole('list', { name: 'Treffer' });
  await expect(hits).toContainText('Testkanal Eins (eins.invalid)');
  await expect(hits).toContainText('XMLTV Beispiel');
  await expect(hits).toContainText('Testsendung A');
  await expect(hits).toContainText('keine Sendungen in den nächsten Stunden');
  await dialog
    .getByRole('button', {
      name: '«Testkanal 1»: Testkanal Eins (eins.invalid) aus «XMLTV Beispiel» zuordnen',
    })
    .press('Enter');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, change);
  expect(
    calls.find((call) => call.method === 'PUT' && call.url === '/epg/mappings/1')?.body,
  ).toEqual({
    mode: 'manual',
    epgSourceId: 1,
    xmltvId: 'eins.invalid',
  });

  // «Ohne Programmdaten» in the row's menu.
  await table.getByRole('button', { name: 'Weitere Aktionen für Testkanal 3' }).press('Enter');
  await page.getByRole('menuitem', { name: 'Ohne Programmdaten' }).press('Enter');
  await expect(page.getByText('«Testkanal 3» bleibt bewusst ohne Programmdaten.')).toBeVisible();
  expect(
    calls.find((call) => call.method === 'PUT' && call.url === '/epg/mappings/3')?.body,
  ).toEqual({
    mode: 'none',
  });

  // «Automatisch zuordnen» in the head: only channels without a mapping, by an id.
  await page.getByRole('button', { name: 'Automatisch zuordnen' }).press('Enter');
  await expect(page.getByText('9 Sender zugeordnet, 3 bleiben ohne.')).toBeVisible();

  // The search follows the address after a pause.
  await page.getByRole('searchbox', { name: 'Sender suchen' }).fill('Testkanal 4');
  await expect(page).toHaveURL(/q=Testkanal(\+|%20)4/);
  await expect(table.getByRole('row')).toHaveCount(2);

  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('LA-06 «Programmdaten» and the merge «Programmdaten von» @keyboard', async ({ page }) => {
  // The mapping of «Testkanal 1» as LA-06 reads it (`AdminLiveChannel.epg`).
  let epg: Record<string, unknown> = {
    mode: 'auto',
    reason: 'tvg_id',
    epgSourceId: 1,
    sourceName: 'XMLTV Beispiel',
    xmltvId: 'eins.invalid',
    displayName: 'Testkanal Eins',
    preview: [
      { title: 'Testsendung A', start: Date.now() - 600_000 },
      { title: 'Testsendung B', start: Date.now() + 3_000_000 },
    ],
  };
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/groups') return groups;
    if (method === 'GET' && path === '/duplicates')
      return { items: duplicates.items.slice(0, 1), total: 1, offset: 0 };
    if (method === 'GET' && path === '/channels')
      return {
        items: [1, 2].map(channelRow),
        total: 2,
        offset: Number(url.searchParams.get('offset') ?? 0),
        counts: { active: 2, total: 2, byStatus: {} },
      };
    if (method === 'GET' && path === '/channels/1') return { ...channel(1), epg };
    if (method === 'GET' && path === '/epg/channels') return epgChannels;
    if (method === 'PUT' && path === '/epg/mappings/1') {
      const body = calls.at(-1)?.body as { mode: string };
      epg =
        body.mode === 'none'
          ? { mode: 'none' }
          : { ...epg, mode: 'manual', reason: 'admin', epgSourceId: 2, xmltvId: 'eins.hd.invalid' };
      return { ...epgMapping(1), ...epg } satisfies Schemas['LiveEpgMapping'];
    }
    return undefined;
  });
  await page.goto('/admin/live/channels?edit=1');
  const dialog = page.getByRole('dialog', { name: 'Testkanal 1' });
  const panel = dialog.getByRole('button', { name: /^Programmdaten/ });
  await expect(dialog).toContainText('XMLTV Beispiel › Testkanal Eins (eins.invalid)');
  await panel.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(dialog.getByText('Die nächsten Sendungen')).toBeVisible();
  await expect(dialog).toContainText('Testsendung B');
  // A new EPG channel by the search; Enter in the search does not save the editor.
  const search = dialog.getByRole('searchbox', { name: 'EPG-Kanal suchen' });
  await search.fill('Eins');
  await search.press('Enter');
  expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
  await dialog
    .getByRole('button', {
      name: '«Testkanal 1»: Testkanal Eins HD (eins.hd.invalid) aus «Programmdaten Xtream» zuordnen',
    })
    .press('Enter');
  await expect(dialog.getByText('«Testkanal 1» ist jetzt', { exact: false })).toBeVisible();
  expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({
    mode: 'manual',
    epgSourceId: 2,
    xmltvId: 'eins.hd.invalid',
  });
  // «Ohne Programmdaten»: the channel is «bewusst ohne».
  await dialog.getByRole('button', { name: 'Ohne Programmdaten' }).press('Enter');
  await expect(dialog.getByText('«Testkanal 1» bleibt bewusst ohne Programmdaten.')).toBeVisible();
  expect(calls.filter((call) => call.method === 'PUT').at(-1)?.body).toEqual({ mode: 'none' });
  // The pressed button went with the change: the focus stays in the dialog, at the search.
  await expectFocusOn(page, dialog.getByRole('heading', { name: 'Anderen EPG-Kanal wählen' }));
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);

  // The merge of LA-07 takes the mapping of the chosen channel («Programmdaten von»).
  await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/groups') return groups;
    if (method === 'GET' && path === '/duplicates')
      return { items: duplicates.items.slice(0, 1), total: 1, offset: 0 };
    if (method === 'GET' && path === '/channels/1')
      return { ...mergeChannel(1, { number: 1, favorites: 12 }), epg };
    if (method === 'GET' && path === '/channels/2')
      return {
        ...mergeChannel(2, { favorites: 4 }),
        epg: {
          mode: 'manual',
          epgSourceId: 2,
          sourceName: 'Programmdaten Xtream',
          xmltvId: 'eins.hd.invalid',
        },
      };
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
  const previews: unknown[] = [];
  page.on('request', (request) => {
    if (request.url().endsWith('/channels/merge/preview')) previews.push(request.postDataJSON());
  });
  await page.goto('/admin/live/channels?tab=duplicates');
  await page
    .getByRole('table', { name: 'Mögliche Duplikate' })
    .getByRole('button', { name: /zusammenführen$/ })
    .press('Enter');
  const merge = page.getByRole('dialog', { name: 'Sender zusammenführen' });
  const from = merge.getByRole('combobox', { name: 'Programmdaten von' });
  await from.selectOption({
    label: 'von «Testkanal 1 HD» · ohne Nummer · Beispielanbieter Xtream',
  });
  await expect(merge).toContainText('Programmdaten Xtream › eins.hd.invalid');
  await expect
    .poll(() => (previews.at(-1) as { take?: { epg?: number } } | undefined)?.take?.epg)
    .toBe(2);
  await page.keyboard.press('Escape');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});
