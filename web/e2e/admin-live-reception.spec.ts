import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  channelRow,
  receptionConfig,
  receptionDiagnostics,
  receptionIngests,
  receptionOverview,
  receptionRow,
  receptionSources,
  schedules,
  stubLive,
  type Call,
} from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// LA-09 «Empfang» (concept 28, 15 section 3.9, stage 3; AK-L-209 LA-09, rule 8): the strategy with
// the preload and the switch of every source in one form with the save bar, the schedules with
// the WeekdayPicker in one dialog for adding and changing, deleting with the channels that fall
// back, and the exceptions per channel with «Auf Standard zurück». Stubs typed against the
// contract (`satisfies`); P8 runs LA-09 against the real server.

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

const json = (call: Call | undefined) => call?.body as Record<string, unknown> | undefined;

function receptionStubs(page: Parameters<typeof stubLive>[0]) {
  let list: Schemas['LiveSchedule'][] = schedules.map((schedule) => ({ ...schedule }));
  let config: Schemas['LiveConfig'] = structuredClone(receptionConfig);
  let nextId = 3;
  return stubLive(page, (method, path, url) => {
    if (method === 'GET' && path === '/config') return config;
    if (method === 'PATCH' && path === '/config') {
      config = {
        ...config,
        reception: { ...config.reception, defaultStrategy: 'permanent' },
      };
      return config;
    }
    if (method === 'GET' && path === '/sources') return receptionSources;
    if (method === 'PATCH' && /^\/sources\/\d+$/.test(path)) return receptionSources[1];
    if (method === 'GET' && path === '/overview') return receptionOverview;
    if (method === 'GET' && path === '/ingests') return receptionIngests;
    if (method === 'GET' && path === '/schedules') return list;
    if (method === 'POST' && path === '/schedules') {
      const created = {
        id: nextId++,
        name: 'Morgens',
        timeZone: 'Europe/Zurich',
        windows: [{ weekdays: [1, 3, 4, 5], from: '06:00', to: '09:00' }],
        channelCount: 0,
        isDefault: false,
      };
      list = [...list, created];
      return created;
    }
    if (method === 'DELETE' && path === '/schedules/1') {
      list = list.filter((schedule) => schedule.id !== 1);
      return { channelsReset: 3 };
    }
    if (method === 'GET' && path === '/channels') {
      const strategy = url.searchParams.getAll('strategy');
      if (strategy.includes('custom')) {
        const items = [3, 4].map(receptionRow);
        return { items, total: 2, offset: 0, counts: { active: 2, total: 2, byStatus: {} } };
      }
      // 3 permanent and 2 scheduled channels take 5 of 8 receivers: more than half, as the
      // overview says (deferredPermanent.overHalf).
      const total = strategy.includes('permanent') ? 3 : strategy.includes('scheduled') ? 2 : 0;
      return {
        items: total ? [receptionRow(strategy.includes('permanent') ? 3 : 4)] : [],
        total,
        offset: 0,
        counts: { active: total, total, byStatus: {} },
      };
    }
    if (method === 'PATCH' && path === '/channels/3')
      return { ...channelRow(3), favorite: false, state: 'ok', locks: [], streams: [] };
    return undefined;
  });
}

test('LA-09 strategy: default, preload and the switch of a source in one form @keyboard', async ({
  page,
}) => {
  const calls = await receptionStubs(page);
  await page.goto('/admin/live/reception');
  await expect(page.getByRole('heading', { level: 1, name: 'Empfang' })).toBeVisible();
  // More than half of the receivers taken by permanent and scheduled channels (04 8.2).
  await expect(
    page.getByText(
      'Dauerhaft und nach Zeitplan empfangene Sender belegen mehr als die Hälfte der Eingänge.',
    ),
  ).toBeVisible();
  // The state of the precautionary reception per source; the hint of a single connection.
  await expect(page.getByText('an · läuft')).toBeVisible();
  await expect(page.getByText(/an · ruht bis .* · Muster A/)).toBeVisible();
  await expect(
    page.getByText(
      /Zugang mit nur einer Verbindung: Vorladen für «Beispielanbieter Xtream» ausschalten/,
    ),
  ).toBeVisible();

  // The default: ↓ in the radio group moves from «Bei Bedarf» to «Nach Zeitplan», ↑↑ to «Dauerhaft».
  await resetFocus(page);
  const radios = page.getByRole('radiogroup', { name: 'Standard für alle Sender' });
  await tabTo(page, radios.getByRole('radio', { name: 'Bei Bedarf' }), 60);
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowUp');
  await page.keyboard.press('ArrowUp');
  await expect(radios.getByRole('radio', { name: 'Dauerhaft' })).toBeChecked();
  // Each option says what it does, spoken with the radio (aria-describedby); «Dauerhaft» names
  // what it means as the default of every channel.
  await expect(radios.getByRole('radio', { name: 'Dauerhaft' })).toHaveAccessibleDescription(
    /Jeder aktive Sender ohne eigene Strategie läuft rund um die Uhr/,
  );
  await expect(radios.getByRole('radio', { name: 'Nach Zeitplan' })).toHaveAccessibleDescription(
    /ausserhalb davon wie «Bei Bedarf»/,
  );
  // V-4 and V-7 stand open, not in a folded panel.
  await expect(
    page.getByText(/Jeder dauerhaft, vorgeladen oder nach Zeitplan empfangene Sender belegt/),
  ).toBeVisible();
  await expect(
    page.getByText(/^Zugang mit nur einer Verbindung\? Dann lass/).first(),
  ).toBeVisible();

  // The switch of «Beispielanbieter Xtream» off with Space; the save bar says it changed.
  const xtream = page.getByRole('switch', {
    name: 'Vorladen für Sender von «Beispielanbieter Xtream»',
  });
  await tabTo(page, xtream, 80);
  await page.keyboard.press('Space');
  await expect(xtream).not.toBeChecked();
  const bar = page.getByRole('region', { name: 'Speichern' });
  await expect(bar).toContainText('Ungespeicherte Änderungen');
  await bar.getByRole('button', { name: 'Speichern' }).press('Enter');
  await expect(page.getByText('Empfang gespeichert.')).toBeVisible();
  expect(json(calls.find((call) => call.method === 'PATCH' && call.url === '/config'))).toEqual({
    reception: { defaultStrategy: 'permanent' },
  });
  expect(json(calls.find((call) => call.method === 'PATCH' && call.url === '/sources/2'))).toEqual({
    preloadEnabled: false,
  });
  // Never a number per source (rule 11): the only field of a source is its switch.
  expect(
    calls.filter((call) => call.method === 'PATCH' && call.url.startsWith('/sources')),
  ).toHaveLength(1);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-09 schedules: add with the WeekdayPicker, delete with the fall back @keyboard', async ({
  page,
}) => {
  const calls = await receptionStubs(page);
  await page.goto('/admin/live/reception?tab=schedules');
  const table = page.getByRole('table', { name: 'Zeitpläne' });
  const evening = table.getByRole('row', { name: /Abends/ });
  await expect(evening).toContainText('Mo–Fr 18:00–23:30 · Sa–So 10:00–24:00');
  await expect(evening).toContainText('Europe/Zurich');

  // «Zeitplan anlegen»: the name first, then the weekdays with ←/→ and Space.
  await page.getByRole('button', { name: 'Zeitplan anlegen' }).first().press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Zeitplan anlegen' });
  await expect(dialog).toBeVisible();
  await expectFocusOn(page, dialog.getByRole('textbox', { name: 'Name' }));
  await page.keyboard.type('Morgens');
  const days = dialog.getByRole('toolbar', { name: 'Wochentage' });
  await tabTo(page, days.getByRole('button', { name: 'Montag' }), 10);
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, days.getByRole('button', { name: 'Dienstag' }));
  await page.keyboard.press('Space');
  await expect(days.getByRole('button', { name: 'Dienstag' })).toHaveAttribute(
    'aria-pressed',
    'false',
  );
  await dialog.getByLabel('Von').fill('06:00');
  await dialog.getByLabel('Bis').fill('09:00');
  await dialog.getByRole('button', { name: 'Anlegen' }).press('Enter');
  await expect(page.getByText('Zeitplan «Morgens» angelegt.')).toBeVisible();
  expect(json(calls.find((call) => call.method === 'POST' && call.url === '/schedules'))).toEqual({
    name: 'Morgens',
    windows: [{ weekdays: [1, 3, 4, 5], from: '06:00', to: '09:00' }],
  });

  // Deleting «Abends» names the 3 channels that fall back to the default.
  await evening.getByRole('button', { name: 'Abends löschen' }).press('Enter');
  const confirm = page.getByRole('alertdialog', { name: 'Zeitplan «Abends» löschen?' });
  await expect(confirm).toContainText(
    '3 Sender nutzen «Abends». Sie fallen auf den Standard zurück.',
  );
  await confirm.getByRole('button', { name: 'Löschen' }).press('Enter');
  await expect(
    page.getByText('Zeitplan «Abends» gelöscht; 3 Sender folgen wieder dem Standard.'),
  ).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-09 exceptions: state per channel and «Auf Standard zurück» @keyboard', async ({
  page,
}) => {
  const calls = await receptionStubs(page);
  await page.goto('/admin/live/reception?tab=exceptions');
  const strip = page.getByRole('group', { name: 'Ausnahmen in Zahlen' });
  await expect(strip).toContainText('Dauerhaft');
  // The same count as the warning above: permanent and scheduled channels against 8 receivers.
  await expect(strip).toContainText('mit «Nach Zeitplan» zusammen 5 von 8 Eingängen');
  await expect(strip).toContainText('Zurückgestellt');
  const table = page.getByRole('table', { name: 'Sender mit eigener Strategie' });
  const three = table.getByRole('row', { name: /3 Testkanal 3/ });
  await expect(three).toContainText('Dauerhaft');
  await expect(three).toContainText(/zurückgestellt seit .*: hat einem Zuschauer Platz gemacht/);
  await expect(table.getByRole('row', { name: /4 Testkanal 4/ })).toContainText(
    'Nach Zeitplan «Abends»',
  );
  await resetFocus(page);
  await tabTo(page, three.getByRole('button', { name: 'Testkanal 3 auf Standard zurück' }), 60);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(page.getByText('Testkanal 3 folgt wieder dem Standard.')).toBeVisible();
  expect(json(calls.find((call) => call.method === 'PATCH' && call.url === '/channels/3'))).toEqual(
    {
      strategy: 'default',
    },
  );
  // The tabs: ← goes back to «Zeitpläne», the address follows.
  await page.getByRole('tab', { name: /^Ausnahmen/ }).focus();
  await page.keyboard.press('ArrowLeft');
  await expect(page).toHaveURL(/tab=schedules/);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LA-12 and LA-13: deferred channels, hold reasons, the next source and a stall', async ({
  page,
}) => {
  const calls = await stubLive(page, async (method, path, _url, route) => {
    if (method === 'GET' && path === '/ingests') return receptionIngests;
    if (method === 'GET' && path === '/config') return receptionConfig;
    if (method === 'GET' && path === '/diagnostics') return receptionDiagnostics;
    if (method === 'GET' && path === '/events') return { items: [], total: 0, offset: 0 };
    if (method === 'POST' && path === '/ingests/1/next-source') return 204;
    if (method === 'POST' && path === '/ingests/15/next-source') {
      await route.fulfill({
        status: 409,
        contentType: 'application/problem+json',
        json: {
          type: 'about:blank',
          title: 'conflict',
          status: 409,
          code: 'live_conflict',
          reason: 'no_other_source',
        },
      });
      return 'handled';
    }
    return undefined;
  });
  await page.goto('/admin/live/streams');
  const table = page.getByRole('table', { name: 'Laufende Eingänge' });
  const three = table.getByRole('row', { name: /3 Testkanal Drei/ });
  await expect(three).toContainText('Zurückgestellt');
  await expect(three).toContainText(/zurückgestellt seit .*: hat einem Zuschauer Platz gemacht/);
  await expect(three).toContainText('Dauerhaft');
  await expect(table.getByRole('row', { name: /4 Testkanal Vier/ })).toContainText(
    'Zeitplan «Abends»',
  );
  // A deferred channel has nothing to move: no «Zur nächsten Quelle wechseln».
  await expect(three.getByRole('button', { name: /nächsten Quelle/ })).toHaveCount(0);
  await table
    .getByRole('button', { name: '1 Testkanal Eins: zur nächsten Quelle wechseln' })
    .press('Enter');
  await expect(page.getByText('1 Testkanal Eins wechselt zur nächsten Quelle.')).toBeVisible();
  expect(
    calls.some((call) => call.method === 'POST' && call.url === '/ingests/1/next-source'),
  ).toBe(true);
  await table
    .getByRole('button', { name: '15 Testkanal Info: zur nächsten Quelle wechseln' })
    .press('Enter');
  await expect(
    page.getByText(
      'Dieser Sender hat keine weitere Quelle, auf die Slouchcat gerade wechseln kann.',
    ),
  ).toBeVisible();

  await page.goto('/admin/live/diagnostics');
  const now = page.getByRole('table', { name: 'Jetzt gestört' });
  // Most severe first: unreachable, then the stall, then «Kein Ton».
  await expect(now.getByRole('rowheader')).toHaveText([
    'Testkanal Info',
    'Testkanal Standbild',
    'Testkanal Drei',
  ]);
  await expect(now.getByRole('row', { name: /Testkanal Standbild/ })).toContainText('Stillstand');
  await expect(
    page.getByText(
      /zurückgestellt seit .*: konnte nicht starten, Obergrenze erreicht · 2 Versuche/,
    ),
  ).toBeVisible();
  await expect(page.getByText(/Zugang mit nur einer Verbindung/)).toBeVisible();
  await expect(page.getByRole('group', { name: 'Überwachung in Zahlen' })).toContainText(
    '6 Quellwechsel',
  );
});

test('LA-01: the deferred channel, the cost of the precaution and more than half', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/overview') return receptionOverview;
    if (method === 'GET' && path === '/ingests') return receptionIngests;
    if (method === 'GET' && path === '/config') return receptionConfig;
    return undefined;
  });
  await page.goto('/admin/live');
  await expect(
    page.getByText(
      /Testkanal Drei ist seit .* zurückgestellt: Hat einem Zuschauer Platz gemacht\./,
    ),
  ).toBeVisible();
  await expect(page.getByRole('link', { name: 'Streams öffnen' })).toBeVisible();
  await expect(page.getByText('2 Eingänge ohne Zuschauer')).toBeVisible();
  // The counter of preloads skipped for lack of room, next to the precaution (AK-L-361, X-3).
  await expect(page.getByText('Vorladen mangels Platz unterlassen')).toBeVisible();
  await expect(page.getByText('7-mal seit dem Serverstart')).toBeVisible();
  await expect(
    page.getByText(
      'Dauerhaft und nach Zeitplan empfangene Sender belegen mehr als die Hälfte der Eingänge.',
    ),
  ).toBeVisible();
  await expect(page.getByText('davon 1 zurückgestellt')).toBeVisible();
});
