import { expect, test } from './fixtures';
import { channel, config, diagnostics, events, ingests, stubLive } from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// LA-12 and LA-13 (concept 28, 15 sections 3.12 and 3.13; AK-L-212, AK-L-213): the receivers
// with source (scheme, host and port only), state, reason, runtime, viewers, bit rate and in the
// fold-out the technique and the viewers; «Beenden» with the question. The diagnosis: disturbed
// channels by severity, the sources' runtime state («Quelle lehnt eine weitere Verbindung ab»),
// the last 7 days, the log without addresses, and «Jetzt prüfen» of one channel. Rule 8. Stubs
// until P10a.

test.use({ serviceWorkers: 'block' });

test('active streams: filter, fold-out and «Beenden» by keyboard @keyboard', async ({ page }) => {
  let list = ingests;
  const calls = await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/ingests') return list;
    if (method === 'GET' && path === '/config') return config;
    if (method === 'POST' && path === '/ingests/1/reconnect') return 204;
    if (method === 'DELETE' && path === '/ingests/1') {
      list = list.filter((ingest) => ingest.channelId !== 1);
      return 204;
    }
    return undefined;
  });
  await page.goto('/admin/live/streams');
  const heading = page.getByRole('heading', { level: 1, name: 'Aktive Streams' });
  await expect(heading).toBeVisible();
  const strip = page.getByRole('group', { name: 'Empfang in Zahlen' });
  await expect(strip).toContainText('2 von 8');
  const table = page.getByRole('table', { name: 'Laufende Eingänge' });
  const one = table.getByRole('row', { name: /1 Testkanal Eins/ });
  await expect(one).toContainText('Kabel Beispiel (Hauptquelle)');
  await expect(one).toContainText('Läuft');
  await expect(one).toContainText('Zuschauer');
  await expect(one).toContainText(/7.4\sMb\/s/);
  const info = table.getByRole('row', { name: /15 Testkanal Info/ });
  await expect(info).toContainText('Ersatzquelle 2: Kabel Beispiel');
  await expect(info).toContainText('Versuch 2 von 5');

  // The state filter: ←/→ in the toolbar, Enter picks.
  const toolbar = page.getByRole('toolbar', { name: 'Nach Zustand filtern' });
  await resetFocus(page);
  await tabTo(page, toolbar.getByRole('button', { name: /^Alle/ }), 60);
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, toolbar.getByRole('button', { name: /^Wartet/ }));
  await page.keyboard.press('Enter');
  await expect(table.getByRole('rowheader')).toHaveCount(1);
  await page.keyboard.press('ArrowLeft');
  await page.keyboard.press('ArrowLeft');
  await page.keyboard.press('ArrowLeft');
  await page.keyboard.press('Enter');
  await expect(table.getByRole('rowheader')).toHaveCount(2);

  // The fold-out: technique and viewers with account, profile, device and mode.
  const fold = one.getByRole('button', { name: '1 Testkanal Eins', exact: true });
  await fold.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(page.getByText('https · iptv.example.invalid · 443')).toBeVisible();
  await expect(page.getByText('H.264 · 1920 × 1080 · 50 Halbbilder/s')).toBeVisible();
  await expect(page.getByText('Anna · owner@example.test')).toBeVisible();
  await expect(page.getByText('Wohnzimmer · direkt')).toBeVisible();
  await expect(
    page.getByText('Unbekanntes Gerät · direkt · ohne Ton: keine Sperre für die Umwandlung'),
  ).toBeVisible();

  // «Neu verbinden», then «Beenden» with the question naming the 2 viewers.
  await one.getByRole('button', { name: 'Testkanal Eins neu verbinden' }).press('Enter');
  await expect(page.getByText('1 Testkanal Eins verbindet neu.')).toBeVisible();
  await one.getByRole('button', { name: 'Empfang von 1 Testkanal Eins beenden' }).press('Enter');
  const confirm = page.getByRole('alertdialog', { name: 'Empfang von 1 Testkanal Eins beenden?' });
  await expect(confirm).toContainText('2 Zuschauer werden unterbrochen.');
  await page.keyboard.press('Enter');
  await expect(page.getByText('Empfang von 1 Testkanal Eins beendet.')).toBeVisible();
  expect(calls.some((call) => call.method === 'DELETE' && call.url === '/ingests/1')).toBe(true);
  await expect(table.getByRole('rowheader')).toHaveCount(1);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('diagnosis: now, sources, 7 days, log and «Jetzt prüfen» of a channel @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path) => {
    if (method === 'GET' && path === '/diagnostics') return diagnostics;
    if (method === 'GET' && path === '/config') return config;
    if (method === 'GET' && path === '/events') return events;
    if (method === 'GET' && path === '/channels/15') return { ...channel(15), status: 'disturbed' };
    if (method === 'POST' && path === '/streams/101/test')
      return { reachable: false, code: 'timeout' };
    if (method === 'POST' && path === '/streams/102/test')
      return {
        reachable: true,
        responseMs: 210,
        params: { video: { codec: 'h264', width: 1280, height: 720 } },
      };
    return undefined;
  });
  await page.goto('/admin/live/diagnostics');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Überwachung und Diagnose' }),
  ).toBeVisible();
  const now = page.getByRole('table', { name: 'Jetzt gestört' });
  // Most severe first: unreachable before «Kein Ton».
  await expect(now.getByRole('rowheader')).toHaveText(['Testkanal Info', 'Testkanal Drei']);
  await expect(now.getByRole('row', { name: /Testkanal Info/ })).toContainText('Nicht erreichbar');
  // The interpretation of 04 5.3, without a number per source.
  await expect(
    page.getByText(/Quelle lehnt eine weitere Verbindung ab \(Muster A\)/),
  ).toBeVisible();
  // The log names hosts only, never a path or a credential.
  const log = page.getByRole('table', { name: 'Protokoll' });
  await expect(log).toContainText('Testkanal Info · Wiederverbindung · iptv.example.invalid');
  await expect(log).toContainText(
    'Beispielanbieter Xtream · Import fehlgeschlagen · Server nicht erreichbar (Zeitüberschreitung).',
  );
  // The last 7 days and the rules are folded with their summary.
  const days = page.getByRole('button', { name: /^Letzte 7 Tage/ });
  await expect(days).toHaveAttribute('aria-expanded', 'false');
  await days.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('table', { name: 'Je Sender' })).toContainText('Testkanal Info');

  // «Prüfen» of a channel: `?channel=`, «Jetzt prüfen» checks every source in turn.
  await resetFocus(page);
  const check = now.getByRole('link', { name: 'Prüfen' }).first();
  await tabTo(page, check, 80);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/channel=15/);
  const checkNow = page.getByRole('button', { name: 'Jetzt prüfen' });
  await checkNow.focus();
  await expectFocusOn(page, checkNow);
  await page.keyboard.press('Enter');
  await expect(page.getByText('1. Kabel Beispiel')).toBeVisible();
  await expect(page.getByText('2. Beispielanbieter Xtream')).toBeVisible();
  expect(calls.filter((call) => call.url.endsWith('/test')).map((call) => call.url)).toEqual([
    '/streams/101/test',
    '/streams/102/test',
  ]);
  // The log of this channel only.
  expect(calls.some((call) => call.url.startsWith('/events?channelId=15'))).toBe(true);
  await page.goBack();
  await expect(page).not.toHaveURL(/channel=/);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});
