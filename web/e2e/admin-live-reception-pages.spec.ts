import { expect, test } from './fixtures';
import {
  channel,
  channelRow,
  groups,
  imports,
  minutesAgo,
  receptionConfig,
  receptionSources,
  schedules,
  sources,
  stubLive,
} from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// The pages stage 3 changes (concept 28, 15 sections 3.2, 3.3, 3.5, 3.6; AK-L-206 «Empfang»):
// LA-02 with the column «Vorladen» and the result of «Jetzt aktualisieren» without a reload (the
// open point of stage 2, Z-11), LA-03 with the switch «Vorladen für Sender dieser Quelle» (only a
// switch, never a number, rule 11), LA-06 with the fold «Empfang» and LA-05 with the filter
// «Empfang» and the bulk action «Empfang …» (`set_strategy`). Rule 8 on each.

test.use({ serviceWorkers: 'block' });

test('LA-02: «Vorladen» per source, and «Jetzt aktualisieren» shows its result without a reload @keyboard', async ({
  page,
}) => {
  // The refresh is a job a worker starts a moment later: the first answers after the request
  // still carry the old state, only a later one the new end of the import.
  let asked = 0;
  const after = () =>
    receptionSources.map((source) =>
      source.id === 2 && asked > 0
        ? { ...source, importState: 'ok' as const, lastImportAt: minutesAgo(0) }
        : source,
    );
  let answers = 0;
  const calls = await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/sources') {
      if (asked > 0) answers += 1;
      // Two answers after the request are still the old ones.
      return asked > 0 && answers <= 2 ? receptionSources : after();
    }
    if (method === 'GET' && path === '/sources/1/imports') return imports;
    if (method === 'GET' && path === '/sources/2/imports') return [];
    if (method === 'POST' && path === '/sources/2/refresh') {
      asked += 1;
      return { jobId: 8 };
    }
    return undefined;
  });
  await page.goto('/admin/live/sources');
  const table = page.getByRole('table', { name: 'Quellen von Live-TV' });
  const xtream = table.getByRole('row', { name: /Beispielanbieter Xtream/ });
  await expect(xtream).toContainText(/vorsorglicher Empfang ruht bis/);
  await expect(xtream).toContainText('Nur eine Verbindung?');
  await expect(
    page.getByText(/Zugang mit nur einer Verbindung: Vorladen für «Beispielanbieter Xtream»/),
  ).toBeVisible();
  const failed =
    'Import «Beispielanbieter Xtream» fehlgeschlagen: Server nicht erreichbar (Zeitüberschreitung).';
  await expect(page.getByText(failed)).toBeVisible();

  await resetFocus(page);
  const refresh = page.getByRole('button', { name: 'Beispielanbieter Xtream jetzt aktualisieren' });
  await tabTo(page, refresh, 80);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(page.getByText('«Beispielanbieter Xtream» wird aktualisiert.')).toBeVisible();
  // No reload: the list asks again until the source shows the new end of its import.
  await expect(page.getByText(failed)).toHaveCount(0, { timeout: 15_000 });
  await expect(xtream).toContainText('in Ordnung');
  expect(calls.filter((call) => call.method === 'GET' && call.url === '/sources').length).toBe(
    answers + 1,
  );
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-03: the fold «Vorladen» opens for its link and saves only the switch @keyboard', async ({
  page,
}) => {
  const xtream = receptionSources[1];
  const calls = await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/sources/2') return xtream;
    if (method === 'GET' && path === '/overview') return { network: undefined };
    if (method === 'PATCH' && path === '/sources/2') return { ...xtream, preloadEnabled: false };
    return undefined;
  });
  await page.goto('/admin/live/sources/2#vorladen');
  const fold = page.getByRole('button', { name: /^Vorladen/ });
  // A fold with a problem opens itself: the source refused a further connection.
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('#vorladen')).toContainText(/an, ruht bis .* \(Muster A\)/);
  const preload = page.getByRole('switch', { name: 'Vorladen für Sender dieser Quelle' });
  await expect(preload).toBeChecked();
  await expect(
    page.getByText(/Das ist eine Einstellung des Vorladens, kein Anbieterlimit\./),
  ).toBeVisible();
  // Never a number per source (rule 11): the fold has no text field.
  await expect(page.locator(`#vorladen`).getByRole('textbox')).toHaveCount(0);
  await preload.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await page
    .getByRole('region', { name: 'Speichern' })
    .getByRole('button', { name: 'Speichern' })
    .press('Enter');
  await expect(page.getByText('«Beispielanbieter Xtream» ist gespeichert.')).toBeVisible();
  // No confirmation: a change of the switch ends no viewer.
  expect(calls.find((call) => call.method === 'PATCH')?.url).toBe('/sources/2');
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ preloadEnabled: false });
});

test('LA-06 «Empfang» and LA-05 «Empfang …»: a schedule per channel and for many @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/groups') return groups;
    if (method === 'GET' && path === '/duplicates') return { items: [], total: 0, offset: 0 };
    if (method === 'GET' && path === '/config') return receptionConfig;
    if (method === 'GET' && path === '/schedules') return schedules;
    if (method === 'GET' && path === '/channels') {
      const strategy = url.searchParams.getAll('strategy');
      const rows = strategy.includes('permanent')
        ? [{ ...channelRow(2), strategy: 'permanent' as const }]
        : [1, 2, 3].map((id) =>
            id === 2 ? { ...channelRow(2), strategy: 'permanent' as const } : channelRow(id),
          );
      return {
        items: rows,
        total: rows.length,
        offset: 0,
        counts: { active: rows.length, total: rows.length, byStatus: {} },
      };
    }
    if (method === 'GET' && path === '/channels/1') return channel(1);
    if (method === 'PATCH' && path === '/channels/1')
      return { ...channel(1), strategy: 'scheduled', scheduleId: 1 };
    if (method === 'POST' && path === '/channels/bulk') return { changed: 2, errors: [] };
    return undefined;
  });
  await page.goto('/admin/live/channels');
  const table = page.getByRole('table', { name: 'Sender von Live-TV' });
  // The column «Empfang»: the default by its name, an own strategy as it is.
  await expect(table.getByRole('row', { name: /Testkanal 1\b/ })).toContainText(
    'Standard (bei Bedarf)',
  );
  await expect(table.getByRole('row', { name: /Testkanal 2\b/ })).toContainText('Dauerhaft');
  // The filter «Empfang» in the address.
  await page.getByRole('combobox', { name: 'Empfang' }).selectOption('permanent');
  await expect(page).toHaveURL(/strategy=permanent/);
  await expect(table.getByRole('rowheader')).toHaveCount(1);
  await page.getByRole('button', { name: 'Filter Dauerhaft entfernen' }).press('Enter');
  await expect(page).not.toHaveURL(/strategy=/);

  // «Empfang …» for two channels: «Nach Zeitplan» takes the first schedule.
  await resetFocus(page);
  await tabTo(page, table.getByRole('checkbox', { name: 'Testkanal 1 auswählen' }), 60);
  await page.keyboard.press('Space');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Space');
  const bar = page.getByRole('region', { name: 'Massenbearbeitung' });
  await bar.getByRole('button', { name: 'Empfang …' }).press('Enter');
  const bulk = page.getByRole('dialog', { name: 'Empfang' });
  await expect(bulk).toContainText('Gilt für 2 Sender.');
  // The focus starts on «Standard (bei Bedarf)»; ↓ four times reaches «Nach Zeitplan».
  await expectFocusOn(page, bulk.getByRole('radio', { name: 'Standard (bei Bedarf)' }));
  for (let i = 0; i < 4; i += 1) await page.keyboard.press('ArrowDown');
  await expect(bulk.getByRole('radio', { name: 'Nach Zeitplan' })).toBeChecked();
  await expect(bulk.getByRole('combobox', { name: 'Zeitplan' })).toHaveValue('1');
  await bulk.getByRole('button', { name: 'Anwenden' }).press('Enter');
  await expect(page.getByText('2 Sender geändert.')).toBeVisible();
  expect(calls.find((call) => call.url === '/channels/bulk')?.body).toEqual({
    ids: [1, 2],
    sort: 'number',
    action: 'set_strategy',
    value: 'scheduled',
    scheduleId: 1,
  });

  // LA-06: the fold «Empfang» stays closed with its summary, ↓ in the group picks the strategy.
  await page.goto('/admin/live/channels?edit=1');
  const dialog = page.getByRole('dialog', { name: 'Testkanal 1' });
  const fold = dialog.getByRole('button', { name: /^Empfang/ });
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await expect(fold).toHaveAccessibleDescription(/Standard \(bei Bedarf\)/);
  await fold.focus();
  await page.keyboard.press('Enter');
  const radios = dialog.getByRole('radiogroup', { name: 'Strategie' });
  await radios.getByRole('radio', { name: 'Standard (bei Bedarf)' }).focus();
  await expectVisibleFocus(page);
  for (let i = 0; i < 4; i += 1) await page.keyboard.press('ArrowDown');
  await expect(radios.getByRole('radio', { name: 'Nach Zeitplan' })).toBeChecked();
  await expectFocusOn(page, radios.getByRole('radio', { name: 'Nach Zeitplan' }));
  await expect(dialog.getByRole('combobox', { name: 'Zeitplan' })).toHaveValue('1');
  await expect(
    dialog.getByText(/belegt eine Verbindung zur Quelle, auch ohne Zuschauer/),
  ).toBeVisible();
  await dialog.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(page.getByText('«Testkanal 1» ist gespeichert.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PATCH' && call.url === '/channels/1')?.body).toEqual(
    {
      strategy: 'scheduled',
      scheduleId: 1,
    },
  );
});
