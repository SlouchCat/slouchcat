import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  config,
  epgHeldImport,
  epgImports,
  epgMappingPage,
  epgSources,
  epgTestLocal,
  epgTestOk,
  offerSource,
  overview,
  resolution,
  sources,
  stubLive,
} from './admin-live-stubs';
import { expectFocusOn, expectNoFocusTrap, expectVisibleFocus, resetFocus } from './keyboard';

// LA-10, the EPG sources (concept 28, 15 section 3.10, 09 2, 3.6; AK-L-210, UI part of AK-L-224):
// the table with state and «Reicht bis», a failed and a held source with «Trotzdem übernehmen»,
// the offer of a list (Z-6), «EPG-Quelle hinzufügen» and «Bearbeiten» in one form with an address
// in the home network (a fixed target, only HTTP, E-28-25 (a)), «Quelle testen» with «Laut dieser
// Quelle läuft jetzt …», the zone and the shift, «Entfernen» with its question and the settings.
// LA-01 «Programmdaten» and its attention entries. Rule 8. Stubs until P10.

test.use({ serviceWorkers: 'block' });

test('LA-10: EPG sources, held file, offer, add with a home target, edit and remove @keyboard', async ({
  page,
}) => {
  let list: components['schemas']['LiveEpgSource'][] = epgSources.map((source) => ({
    ...source,
  }));
  let epgConfig = { ...config };
  const calls = await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return [offerSource, sources[1]];
    if (method === 'GET' && path === '/overview') return overview();
    if (method === 'GET' && path === '/config') return epgConfig;
    if (method === 'PATCH' && path === '/config') {
      epgConfig = { ...epgConfig, epg: { ...epgConfig.epg, days: 10 } };
      return epgConfig;
    }
    if (method === 'GET' && path === '/epg/sources') return list;
    if (method === 'GET' && path === '/epg/mappings')
      return epgMappingPage(url.searchParams.getAll('mode'));
    if (method === 'GET' && /^\/epg\/sources\/\d+\/imports$/.test(path))
      return path === '/epg/sources/3/imports' ? [epgHeldImport] : epgImports;
    if (method === 'POST' && path === '/epg/sources/3/accept-held')
      return { jobId: 51 } satisfies components['schemas']['LiveJobAccepted'];
    if (method === 'POST' && path === '/epg/sources/1/refresh')
      return { jobId: 52 } satisfies components['schemas']['LiveJobAccepted'];
    if (method === 'POST' && path === '/epg/source-tests') {
      const body = calls.at(-1)?.body as { localTargets?: unknown[]; epgSourceId?: number };
      return body.epgSourceId === undefined && !body.localTargets ? epgTestLocal : epgTestOk;
    }
    if (method === 'POST' && path === '/net-targets/resolve')
      return resolution('192.168.1.20', { portFrom: 8080 });
    if (method === 'POST' && path === '/epg/sources') {
      const created: components['schemas']['LiveEpgSource'] = {
        ...epgSources[0],
        id: 9,
        name: 'EPG Heimnetz',
        position: 3,
        site: 'http://192.168.1.20:8080',
        naiveTimeZone: 'Europe/Zurich',
        state: 'new',
        counts: { channels: 0, programmes: 0, mapped: 0 },
        localTargets: [
          {
            id: 21,
            protocol: 'tcp',
            address: '192.168.1.20',
            prefixLength: 32,
            portFrom: 8080,
            portTo: 8080,
            wide: false,
            confirmedAt: Date.now(),
          },
        ],
      };
      list = [...list, created];
      return created;
    }
    if (method === 'PATCH' && path === '/epg/sources/1') {
      list = list.map((source) => (source.id === 1 ? { ...source, shiftMinutes: 60 } : source));
      return list[0];
    }
    if (method === 'PUT' && path === '/epg/sources/order') {
      const ids = (calls.at(-1)?.body as { epgSourceIds: number[] }).epgSourceIds;
      list = ids.map((id, position) => ({ ...list.find((source) => source.id === id)!, position }));
      return list;
    }
    if (method === 'DELETE' && path === '/epg/sources/2') {
      list = list.filter((source) => source.id !== 2);
      return 204;
    }
    return undefined;
  });

  await page.goto('/admin/live/epg');
  await expect(page.getByRole('heading', { name: 'EPG', level: 1 })).toBeVisible();
  // The tabs: ← and → move between them and select; the address keeps the tab.
  const tabs = page.getByRole('tablist', { name: 'Quellen und Zuordnungen der Programmdaten' });
  const sourcesTab = tabs.getByRole('tab', { name: /^Quellen/ });
  await sourcesTab.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowRight');
  await expect(tabs.getByRole('tab', { name: /^Zuordnungen/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  await expect(page).toHaveURL(/tab=mapping/);
  await page.keyboard.press('ArrowLeft');
  await expect(sourcesTab).toHaveAttribute('aria-selected', 'true');

  const table = page.getByRole('table', { name: 'EPG-Quellen' });
  const xmltv = table.getByRole('row', { name: /XMLTV Beispiel/ });
  await expect(xmltv).toContainText('XMLTV-Adresse');
  await expect(xmltv).toContainText('alle 24 Stunden');
  await expect(xmltv).toContainText('erfolgreich');
  await expect(table.getByRole('row', { name: /Programmdaten Xtream/ })).toContainText(
    'Programmdaten vom',
  );
  // The hints fold away with their summary in the head; a failed or held import is an error,
  // so they open themselves (Marco's rule). Enter folds them, and again opens them.
  const hints = page.getByRole('button', { name: /^3 Hinweise/ });
  await expect(hints).toHaveAttribute('aria-expanded', 'true');
  await expect(
    page.getByText('1 Import fehlgeschlagen · 1 Datei zurückgehalten · 1 Angebot einer Liste'),
  ).toBeVisible();
  await hints.press('Enter');
  await expect(hints).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByRole('button', { name: 'Trotzdem übernehmen' })).toHaveCount(0);
  await hints.press('Enter');
  await expect(hints).toHaveAttribute('aria-expanded', 'true');
  // A failed import leaves the old data; TV runs on (09 3.6).
  await expect(
    page.getByText('Import «Programmdaten Xtream» fehlgeschlagen: Server nicht erreichbar'),
  ).toBeVisible();

  // A held file: «Trotzdem übernehmen» by keyboard (09 3.6).
  await expect(page.getByText('«Datei Beispiel»: neue Datei zurückgehalten')).toBeVisible();
  await page.getByRole('button', { name: 'Trotzdem übernehmen' }).first().press('Enter');
  await expect(
    page.getByText('«Datei Beispiel»: Slouchcat übernimmt die zurückgehaltene Datei.'),
  ).toBeVisible();
  expect(calls.some((call) => call.url === '/epg/sources/3/accept-held')).toBe(true);

  // The fold-out of a source: its runs in plain words, never its address (T-28).
  await table.getByRole('button', { name: 'XMLTV Beispiel', exact: true }).press('Enter');
  const runs = page.getByRole('list', { name: 'Letzte Läufe' });
  await expect(runs).toContainText('41 Sendungen mit Ende vor Beginn übersprungen');
  await expect(runs).toContainText(
    '2 Zeiten lagen in der Stunde, die bei der Umstellung auf Sommerzeit ausfällt, und wurden verschoben (UTC)',
  );
  await expect(runs).toContainText('Die Programmdatei ist zu gross.');
  await expect(runs).toContainText('Fehlerstelle: Byte');
  await expect(page.getByText('https · epg.example.invalid · 443', { exact: true })).toBeVisible();

  // The offer of a list (Z-6): the dialog takes its address, never fetched on its own.
  await expect(page.getByText('Die Liste «Kabel Beispiel» nennt Programmdaten')).toBeVisible();
  await expect(
    page.getByText('Adresse der Programmdaten: epg.example.invalid.', {
      exact: false,
    }),
  ).toBeVisible();
  const offerButton = page.getByRole('button', { name: 'EPG-Quelle anlegen' });
  await offerButton.press('Enter');
  const offerDialog = page.getByRole('dialog', { name: 'EPG-Quelle hinzufügen' });
  await expect(offerDialog.getByRole('textbox', { name: 'Name' })).toHaveValue(
    'Programmdaten aus «Kabel Beispiel»',
  );
  await expect(offerDialog).toContainText('Adresse aus der Liste «Kabel Beispiel»');
  await page.keyboard.press('Escape');
  await expect(offerDialog).toHaveCount(0);
  await expectFocusOn(page, offerButton);

  // «EPG-Quelle hinzufügen»: name, address in the home network, test, target, test again, save.
  await page.getByRole('button', { name: 'EPG-Quelle hinzufügen' }).first().press('Enter');
  const dialog = page.getByRole('dialog', { name: 'EPG-Quelle hinzufügen' });
  await expect(dialog.getByRole('textbox', { name: 'Name' })).toBeFocused();
  await page.keyboard.type('EPG Heimnetz');
  await expect(dialog.getByRole('radio', { name: 'XMLTV-Adresse' })).toBeChecked();
  await dialog
    .getByRole('textbox', { name: 'Adresse der XMLTV-Datei' })
    .fill('http://192.168.1.20:8080/guide.xml');
  await dialog.getByRole('button', { name: 'Quelle testen' }).press('Enter');
  await expect(dialog.getByText('Slouchcat hat dabei keine Verbindung aufgebaut.')).toBeVisible();
  await dialog.getByRole('button', { name: 'Ziele im Heimnetz öffnen' }).press('Enter');
  // Only HTTP for an EPG source (Z-5): no choice of protocol.
  await expect(dialog.getByText('Nur Abruf über HTTP oder HTTPS')).toBeVisible();
  await expect(
    dialog.getByRole('radiogroup', { name: 'Wie erreicht Slouchcat das Ziel?' }),
  ).toHaveCount(0);
  await expect(dialog.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' })).toHaveValue(
    '192.168.1.20',
  );
  await dialog.getByRole('button', { name: 'Prüfen' }).press('Enter');
  await dialog.getByRole('button', { name: 'Als Ziel übernehmen' }).press('Enter');
  await dialog.getByRole('checkbox', { name: /Mit dieser Freigabe/ }).focus();
  await page.keyboard.press('Space');
  const resolve = calls.find((call) => call.url === '/net-targets/resolve');
  expect(resolve?.body).toEqual({
    host: '192.168.1.20',
    portFrom: 8080,
    protocol: 'tcp',
    owner: 'epg_source',
  });
  // The test again, now with the target: «Laut dieser Quelle läuft jetzt …».
  await dialog.getByRole('button', { name: 'Quelle testen' }).press('Enter');
  const now = dialog.getByRole('list', { name: 'Laut dieser Quelle läuft jetzt' });
  await expect(now).toContainText('Testkanal Eins');
  await expect(now).toContainText('Testsendung am Abend');
  await expect(dialog).toContainText('+0100');
  // «Abruf und Zeiten» is folded with its summary; the zone of times without an offset.
  const times = dialog.getByRole('button', { name: /^Abruf und Zeiten/ });
  await expect(dialog).toContainText('alle 24 Stunden · Zeitzone der Datei: UTC');
  await times.press('Enter');
  await dialog
    .getByRole('combobox', { name: 'Zeitzone, wenn die Datei keine angibt' })
    .selectOption('Europe/Zurich');
  await dialog.getByRole('button', { name: 'Quelle anlegen' }).press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(
    page.getByText('«EPG Heimnetz» angelegt. Slouchcat lädt die Programmdaten jetzt'),
  ).toBeVisible();
  const created = calls.find((call) => call.method === 'POST' && call.url === '/epg/sources');
  expect(created?.body).toEqual({
    kind: 'url',
    name: 'EPG Heimnetz',
    url: 'http://192.168.1.20:8080/guide.xml',
    naiveTimeZone: 'Europe/Zurich',
    shiftMinutes: 0,
    everyMinutes: 1440,
    localTargets: [
      {
        protocol: 'tcp',
        address: '192.168.1.20',
        portFrom: 8080,
        confirmToken: 'token-192.168.1.20',
      },
    ],
  });
  // Eben Angelegtes ist offen.
  await expect(table.getByRole('row', { name: /EPG Heimnetz/ })).toContainText(
    '1 festes Ziel im Heimnetz',
  );

  // «Testen» of a row: what the first 5 MiB hold.
  await xmltv.getByRole('button', { name: '«XMLTV Beispiel» testen' }).press('Enter');
  await expect(page.getByText('Test «XMLTV Beispiel»')).toBeVisible();

  // «Bearbeiten» in the same form: only what changed goes to the server.
  await xmltv.getByRole('button', { name: 'Weitere Aktionen für XMLTV Beispiel' }).press('Enter');
  await page.getByRole('menuitem', { name: 'Bearbeiten' }).press('Enter');
  const edit = page.getByRole('dialog', { name: 'EPG-Quelle «XMLTV Beispiel» ändern' });
  await expect(edit).toContainText('https · epg.example.invalid · 443');
  await edit.getByRole('button', { name: /^Abruf und Zeiten/ }).press('Enter');
  await edit
    .getByRole('combobox', { name: 'Verschiebung' })
    .selectOption({ label: '1 Std. später' });
  await edit.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(edit).toHaveCount(0);
  await expect(page.getByText('«XMLTV Beispiel» gespeichert.')).toBeVisible();
  expect(
    calls.find((call) => call.method === 'PATCH' && call.url === '/epg/sources/1')?.body,
  ).toEqual({ shiftMinutes: 60 });

  // The order of the automatic mapping: «Nach oben» in the row's menu (09 2.1).
  await table
    .getByRole('button', { name: 'Weitere Aktionen für Programmdaten Xtream' })
    .press('Enter');
  await page.getByRole('menuitem', { name: 'Nach oben' }).press('Enter');
  await expect(page.getByText('Reihenfolge gespeichert.')).toBeVisible();
  expect(calls.find((call) => call.url === '/epg/sources/order')?.body).toEqual({
    epgSourceIds: [2, 1, 3, 9],
  });
  await expect(table.getByRole('rowheader').first()).toHaveText('Programmdaten Xtream');

  // «Entfernen …» asks with what goes and how many channels were mapped.
  await table
    .getByRole('button', { name: 'Weitere Aktionen für Programmdaten Xtream' })
    .press('Enter');
  await page.getByRole('menuitem', { name: 'Entfernen …' }).press('Enter');
  const ask = page.getByRole('alertdialog', {
    name: 'EPG-Quelle «Programmdaten Xtream» entfernen?',
  });
  await expect(ask).toContainText('3 Sender sind ihr zugeordnet.');
  await expect(ask).toContainText('Das Fernsehen selbst läuft weiter.');
  await ask.getByRole('button', { name: 'Entfernen' }).press('Enter');
  await expect(page.getByText('EPG-Quelle «Programmdaten Xtream» entfernt.')).toBeVisible();
  expect(calls.some((call) => call.method === 'DELETE' && call.url === '/epg/sources/2')).toBe(
    true,
  );

  // «Einstellungen», folded with its summary: the preview period.
  const settings = page.getByRole('button', { name: /^Einstellungen/ });
  await expect(
    page.getByText('Vorschau 7 Tage · Rückschau 24 Std. · Sendungsbilder an'),
  ).toBeVisible();
  await settings.press('Enter');
  await page.getByRole('combobox', { name: 'Vorschauzeitraum' }).selectOption({ label: '10 Tage' });
  await page.getByRole('button', { name: 'Einstellungen speichern' }).press('Enter');
  await expect(page.getByText('Einstellungen gespeichert.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PATCH' && call.url === '/config')?.body).toEqual({
    epg: { days: 10, lookbackHours: 24, programmeImages: true },
  });

  await resetFocus(page);
  await expectNoFocusTrap(page, 160);
});

test('LA-10: hints without a failed or held import stay folded, one that fails opens them', async ({
  page,
}) => {
  let list: components['schemas']['LiveEpgSource'][] = epgSources.filter(
    (source) => source.state === 'ok',
  );
  await stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/sources') return [offerSource, sources[1]];
    if (method === 'GET' && path === '/overview') return overview();
    if (method === 'GET' && path === '/config') return config;
    if (method === 'GET' && path === '/epg/sources') return list;
    if (method === 'GET' && path === '/epg/mappings')
      return epgMappingPage(url.searchParams.getAll('mode'));
    if (method === 'GET' && /^\/epg\/sources\/\d+\/imports$/.test(path)) return epgImports;
    return undefined;
  });
  await page.goto('/admin/live/epg');
  // Only the offer of a list: nothing went wrong, so the hints stay folded with their summary.
  const hints = page.getByRole('button', { name: /^1 Hinweis/ });
  await expect(hints).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByText('1 Angebot einer Liste', { exact: true })).toBeVisible();
  // An import fails meanwhile: on the next visit the hints open themselves.
  list = epgSources.filter((source) => source.state !== 'held');
  await page.reload();
  const opened = page.getByRole('button', { name: /^2 Hinweise/ });
  await expect(opened).toHaveAttribute('aria-expanded', 'true');
  await expect(
    page.getByText('Import «Programmdaten Xtream» fehlgeschlagen: Server nicht erreichbar'),
  ).toBeVisible();
});

test('LA-10: no EPG source yet, and LA-01 «Programmdaten» with its attention @keyboard', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/sources') return sources;
    if (method === 'GET' && path === '/config') return config;
    if (method === 'GET' && path === '/ingests') return [];
    if (method === 'GET' && path === '/epg/sources') return [];
    if (method === 'GET' && path === '/epg/mappings') return epgMappingPage([]);
    if (method === 'GET' && path === '/overview')
      return {
        ...overview(),
        counts: { ...overview().counts, epgSources: 2, channelsWithoutEpg: 12 },
        setup: { ...overview().setup, hasEpg: true },
        epg: {
          asOf: Date.now() - 400 * 60_000,
          until: Date.now() + 7 * 86_400_000,
          sources: 2,
          warnings: 1,
        },
        attention: [
          {
            kind: 'epg_import_failed',
            epgSourceId: 2,
            epgSourceName: 'Programmdaten Xtream',
            code: 'timeout',
            since: Date.now() - 30 * 60_000,
          },
          { kind: 'channels_without_epg', count: 12, since: Date.now() - 120 * 60_000 },
          { kind: 'reminders_paused', since: Date.now() - 10 * 60_000 },
        ],
      } satisfies components['schemas']['LiveOverview'];
    return undefined;
  });
  await page.goto('/admin/live/epg');
  await expect(
    page.getByText('Noch keine Programmdaten. Ohne sie läuft Fernsehen trotzdem'),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: 'EPG-Quelle hinzufügen' })).toHaveCount(2);

  await page.goto('/admin/live');
  const card = page.getByRole('region', { name: 'Programmdaten' });
  await expect(card).toContainText('Aktive Sender ohne Programmdaten');
  await expect(card).toContainText('12');
  await expect(
    page.getByText('Programmdaten «Programmdaten Xtream» konnten nicht geladen werden'),
  ).toBeVisible();
  await expect(page.getByText('12 aktive Sender ohne Programmdaten.')).toBeVisible();
  await expect(
    page.getByText('Erinnerungen warten: Die Jobart «Erinnerung zustellen» ist pausiert.'),
  ).toBeVisible();
  const toMapping = page.getByRole('link', { name: 'Zuordnungen öffnen' });
  await toMapping.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/epg\?tab=mapping&mode=missing/);
  await expect(page.getByRole('button', { name: /^Fehlt/ })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await page.goBack();
  await expect(page).toHaveURL(/\/admin\/live$/);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});
