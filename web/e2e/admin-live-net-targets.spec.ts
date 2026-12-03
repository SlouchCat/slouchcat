import type { Route } from '@playwright/test';
import { expect, test } from './fixtures';
import {
  config,
  diagnostics,
  events,
  homeSource,
  imports,
  importItems,
  ingests,
  minutesAgo,
  network,
  overview,
  proposalOf,
  resolution,
  sources,
  stubLive,
  udpIngest,
} from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// Stage H of live TV (concept 28, 15 LA-01 to LA-04, LA-03 step 2a, LA-13 log; 12 4.5 and 4.10):
// fixed targets in the home network per source, confirmed one by one with V-3, a network or a
// range only with a second confirmation that counts what it covers, refused targets with their
// reason, a changed resolution of a hostname asked again, revoking with the number of viewers;
// the badge and the summary rows of entries outside the targets, the counter of an import, the
// number of targets and the hints of the network mode on the overview, the log entries. Rule 8 on
// every page: Tab, Enter, Space, arrow keys, browser back, visible focus, no focus trap. The
// checklist of `18` 4.6 (1) to (3) runs against the stubs; P6 wires the real server later.

test.use({ serviceWorkers: 'block' });

/** A 422 of the resolution as the server answers a network wider than /28. */
async function tooWide(route: Route) {
  await route.fulfill({
    status: 422,
    contentType: 'application/problem+json',
    json: {
      type: 'about:blank',
      title: 'validation failed',
      status: 422,
      code: 'validation_failed',
      errors: [{ field: 'prefixLength', code: 'too_wide' }],
    },
  });
  return 'handled' as const;
}

/** The resolution of `resolveLiveNetTarget` for the request body of a stub call. */
function resolve(body: {
  host: string;
  protocol: string;
  prefixLength?: number;
  portFrom: number;
  portTo?: number;
}) {
  return resolution(body.host, body);
}

test('«Quelle hinzufügen»: a multicast stream with its fixed targets in step 2a @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === '/overview') return overview({ network: network() });
    if (method === 'POST' && path === '/net-targets/resolve') {
      const body = route.request().postDataJSON() as Parameters<typeof resolve>[0];
      if (body.host === '127.0.0.1')
        return {
          protocol: body.protocol,
          host: '127.0.0.1',
          hostname: false,
          addresses: [],
          refused: [{ address: '127.0.0.1', reason: 'loopback' }],
        };
      if ((body.prefixLength ?? 32) < 28) return tooWide(route);
      return resolve(body);
    }
    if (method === 'POST' && path === '/source-tests')
      return {
        result: 'stream',
        stream: {
          reachable: true,
          params: { video: { codec: 'h264', width: 1920, height: 1080 } },
        },
      };
    return undefined;
  });
  await page.goto('/admin/live/sources/new');
  const step = (n: number, title: string) =>
    page.getByRole('heading', { level: 2, name: `Schritt ${n} von 5 · ${title}` });
  // Step 1: ↓ three times to «Einzelner Stream»; its help names UDP, RTP and multicast.
  const kind = page.getByRole('radiogroup', { name: 'Art der Quelle' });
  await kind.getByRole('radio', { name: /Senderliste als Adresse/ }).focus();
  for (let press = 0; press < 3; press += 1) await page.keyboard.press('ArrowDown');
  await expect(kind.getByRole('radio', { name: /Einzelner Stream/ })).toBeChecked();
  await expect(page.getByText(/im Heimnetz auch UDP, RTP und Multicast/)).toBeVisible();
  await page.getByRole('button', { name: 'Weiter' }).press('Enter');

  // Step 2 with a multicast address: section 2a stands in the step, the targets are empty.
  await expect(step(2, 'Adresse und Zugang')).toBeFocused();
  await page.keyboard.press('Tab');
  await page.keyboard.type('Multicast Beispiel');
  await page.getByRole('textbox', { name: 'Adresse' }).fill('udp://@239.10.0.1:5000');
  await expect(
    page.getByRole('heading', { level: 3, name: '2a · Feste Ziele im Heimnetz' }),
  ).toBeVisible();
  await expect(page.getByText('Noch keine Ziele freigegeben.')).toBeVisible();
  // The protocol follows the UDP address: «Empfang über UDP oder RTP»; ↑/↓ change it.
  const receive = page.getByRole('radio', { name: /Empfang über UDP oder RTP/ });
  const fetch = page.getByRole('radio', { name: /Abruf über HTTP oder HTTPS/ });
  await expect(receive).toBeChecked();
  await receive.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowUp');
  await expect(fetch).toBeChecked();
  await page.keyboard.press('ArrowDown');
  await expect(receive).toBeChecked();

  // Loopback is never confirmable, with its reason; nothing to take (12 4.4).
  const target = page.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' });
  await target.fill('127.0.0.1');
  const port = page.getByRole('textbox', { name: 'Port', exact: true });
  await port.fill('8096');
  await port.press('Enter');
  await expect(page.getByText('Loopback: nie freigebbar.')).toBeVisible();
  await expect(page.getByRole('button', { name: /als Ziel/i })).toHaveCount(0);
  // Enter in the adder checks the target and stays in step 2.
  await expect(step(2, 'Adresse und Zugang')).toBeVisible();

  // «Netz statt Adresse …»: a /24 is refused (checklist (1)), a /28 needs the second confirmation.
  await page.getByRole('button', { name: 'Netz statt Adresse …' }).press('Enter');
  const net = page.getByRole('textbox', { name: 'Netz' });
  await net.fill('192.168.1.0/24');
  await page.getByRole('textbox', { name: 'Port oder Bereich' }).fill('5000');
  await net.press('Enter');
  // The error stands at its field and describes it.
  await expect(net).toHaveAttribute('aria-invalid', 'true');
  await expect(net).toHaveAccessibleDescription(/Zu gross: höchstens 16 Adressen/);
  await net.fill('239.10.0.0/28');
  await net.press('Enter');
  await expect(
    page.getByText('UDP/RTP · 239.10.0.0/28 · Port 5000', { exact: true }),
  ).toBeVisible();
  const take = page.getByRole('button', { name: 'Als Ziel übernehmen' });
  await expect(take).toBeDisabled();
  const wide = page.getByRole('checkbox', { name: /Ich gebe 16 Adressen und 1 Port frei/ });
  await wide.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await expect(wide).toBeChecked();
  await take.focus();
  await page.keyboard.press('Enter');
  // The target is in the list as new; the focus is back in the field for the next one.
  const list = page.getByRole('list', { name: 'Feste Ziele im Heimnetz' });
  await expect(list.getByRole('listitem')).toHaveCount(1);
  await expect(list).toContainText('Netz oder Bereich');
  await expect(list).toContainText('neu, noch nicht gespeichert');
  await expectFocusOn(page, target);

  // One address with one port: the default, one confirmation. A port that is none is said at it.
  await target.fill('239.10.0.2');
  await port.fill('50a');
  await port.press('Enter');
  await expect(port).toHaveAttribute('aria-invalid', 'true');
  await expect(port).toHaveAccessibleDescription(/Trage einen Port von 1 bis 65535 ein\./);
  await port.fill('5000');
  await port.press('Enter');
  await page.getByRole('button', { name: 'Als Ziel übernehmen' }).press('Enter');
  await expect(list.getByRole('listitem')).toHaveCount(2);

  // V-3 with the warning for UDP above it (12 4.10); a single stream has no provider of a list.
  const v3 = page.getByRole('checkbox', { name: /Mit dieser Freigabe darf Slouchcat/ });
  await expect(v3).not.toBeChecked();
  await expect(page.getByText('Ein Gerät im Heimnetz kann diesen Sender fälschen')).toBeVisible();
  await expect(
    page.getByText(/Eine UDP- oder Multicast-Quelle vertraut jedem Gerät/),
  ).toBeVisible();
  await expect(page.getByText(/Der Anbieter dieser Liste/)).toHaveCount(0);
  // Without V-3 «Weiter» stays in step 2 and says why.
  await page.getByRole('button', { name: 'Weiter' }).press('Enter');
  await expect(page.getByText('Bestätige die neuen Ziele.', { exact: false })).toBeVisible();
  await expect(step(2, 'Adresse und Zugang')).toBeVisible();
  await v3.focus();
  await page.keyboard.press('Space');
  await expect(v3).toBeChecked();

  // The interface to listen on: eth0 with its address, eth1 without multicast.
  const iface = page.getByRole('combobox', { name: 'Schnittstelle für UDP, RTP und Multicast' });
  await expect(iface.locator('option')).toHaveText([
    'keine gewählt',
    'eth0 · 192.168.1.5',
    'eth1 · 10.0.0.5 · ohne Multicast',
  ]);
  await expect(iface).toHaveAccessibleDescription(
    'Slouchcat lauscht nur an der Adresse dieser Schnittstelle, nie an allen, und sendet dort nichts.',
  );
  await iface.selectOption('eth0');

  // «Weiter»: the test takes the confirmed targets with their tokens and the interface.
  await page.getByRole('button', { name: 'Weiter' }).press('Enter');
  await expect(step(3, 'Testen')).toBeFocused();
  await expect(page.getByText('Stream erkannt')).toBeVisible();
  const tested = calls.find((call) => call.url === '/source-tests');
  expect(tested?.body).toMatchObject({
    kind: 'single',
    url: 'udp://@239.10.0.1:5000',
    listenInterface: 'eth0',
    localTargets: [
      {
        protocol: 'udp',
        address: '239.10.0.0',
        prefixLength: 28,
        portFrom: 5000,
        confirmToken: 'token-239.10.0.0',
        wideConfirm: '16,1',
      },
      {
        protocol: 'udp',
        address: '239.10.0.2',
        portFrom: 5000,
        confirmToken: 'token-239.10.0.2',
      },
    ],
  });
  const resolved = calls.filter((call) => call.url === '/net-targets/resolve');
  expect(resolved.map((call) => call.body)).toEqual([
    { host: '127.0.0.1', portFrom: 8096, protocol: 'udp' },
    { host: '192.168.1.0', portFrom: 5000, prefixLength: 24, protocol: 'udp' },
    { host: '239.10.0.0', portFrom: 5000, prefixLength: 28, protocol: 'udp' },
    { host: '239.10.0.2', portFrom: 5000, protocol: 'udp' },
  ]);
  // «Zurück»: the targets are still there.
  await page.getByRole('button', { name: 'Zurück' }).press('Enter');
  await expect(step(2, 'Adresse und Zugang')).toBeFocused();
  await expect(list.getByRole('listitem')).toHaveCount(2);

  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('«Quelle hinzufügen»: the test names a typed address in the home network and leads to 2a @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === '/overview')
      return overview({ network: network({ multicastSuspectMissing: true }) });
    if (method === 'POST' && path === '/net-targets/resolve')
      return resolve(route.request().postDataJSON() as Parameters<typeof resolve>[0]);
    if (method === 'POST' && path === '/source-tests')
      return {
        result: 'error',
        error: 'local_not_allowed',
        localHint: { address: '192.168.1.20', port: 9981, scheme: 'http' },
      };
    return undefined;
  });
  await page.goto('/admin/live/sources/new');
  await page.getByRole('button', { name: 'Weiter' }).press('Enter');
  await page.keyboard.press('Tab');
  await page.keyboard.type('NAS Liste');
  const address = page.getByRole('textbox', { name: 'Adresse' });
  await address.fill('http://192.168.1.20:9981/liste.m3u');
  await address.press('Enter');

  // No connection, the address the reader typed is named (O-10); «Weiter» stays shut.
  await expect(
    page.getByText(
      'Die Adresse liegt im Heimnetz (192.168.1.20). Bestätige sie als festes Ziel dieser Quelle.',
    ),
  ).toBeVisible();
  await expect(page.getByText('Slouchcat hat dabei keine Verbindung aufgebaut.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Weiter' })).toBeDisabled();
  const back = page.getByRole('button', { name: 'Zurück zu Schritt 2: Ziel bestätigen' });
  await back.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');

  // Step 2a with the address and its port in the adder; the focus is on the target.
  const target = page.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' });
  await expect(target).toBeFocused();
  await expect(target).toHaveValue('192.168.1.20');
  await expect(page.getByRole('textbox', { name: 'Port', exact: true })).toHaveValue('9981');
  await expect(page.getByRole('radio', { name: /Abruf über HTTP oder HTTPS/ })).toBeChecked();
  // Checklist (3): the hint of the network for multicast stands in 2a.
  await expect(
    page.getByText('Vermutlich fehlt das Netz für Multicast. Siehe Installationsanleitung.'),
  ).toBeVisible();
  await page.keyboard.press('Enter');
  await page.getByRole('button', { name: 'Als Ziel übernehmen' }).press('Enter');
  // The list comes from this target, not from the internet: no sentence about a provider.
  await expect(page.getByRole('checkbox', { name: /Mit dieser Freigabe/ })).toBeVisible();
  await expect(page.getByText(/Der Anbieter dieser Liste/)).toHaveCount(0);
  // An http address needs «Abruf über HTTP»; a new source sends no sourceId.
  expect(calls.filter((call) => call.url === '/net-targets/resolve').at(-1)?.body).toEqual({
    host: '192.168.1.20',
    portFrom: 9981,
    protocol: 'tcp',
  });
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('«Quelle ändern»: a changed resolution asks again, revoking asks with the viewers @keyboard', async ({
  page,
}) => {
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === '/sources/4') return homeSource;
    if (method === 'GET' && path === '/sources') return [homeSource];
    if (method === 'GET' && path === '/overview') return overview({ network: network() });
    if (method === 'POST' && path === '/net-targets/resolve') {
      const body = route.request().postDataJSON() as Parameters<typeof resolve>[0];
      // The hostname resolves to another address now.
      if (body.host === 'nas.example.invalid')
        return resolution(body.host, { ...body, hostname: true, addresses: ['192.168.1.21'] });
      return resolve(body);
    }
    if (method === 'PATCH' && path === '/sources/4')
      return {
        ...homeSource,
        localTargets: [{ ...homeSource.localTargets[0], id: 13, address: '192.168.1.21' }],
      };
    return undefined;
  });
  await page.goto('/admin/live/sources/4');
  await expect(page.getByRole('heading', { level: 1, name: 'Heimnetz Beispiel' })).toBeVisible();
  // Entries wait outside the targets (stage 3): the fold opens itself and its summary says so.
  // Enter folds it and opens it again.
  const panel = page.getByRole('button', { name: /Ziele im Heimnetz/ });
  await expect(panel).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText('2 bestätigt · 15 Sender warten · Schnittstelle eth0')).toBeVisible();
  await resetFocus(page);
  await tabTo(page, panel, 40);
  await page.keyboard.press('Enter');
  await expect(panel).toHaveAttribute('aria-expanded', 'false');
  await page.keyboard.press('Enter');
  await expect(panel).toHaveAttribute('aria-expanded', 'true');

  // The hostname was resolved again on open: «Adresse geändert» and «Neue Adresse bestätigen».
  const list = page.getByRole('list', { name: 'Feste Ziele im Heimnetz' });
  const nas = list.getByRole('listitem').filter({ hasText: '192.168.1.20' });
  await expect(nas).toContainText('aus nas.example.invalid');
  await expect(nas).toContainText('Adresse geändert');
  // Only the warning: «bestätigt» would contradict it.
  await expect(nas).not.toContainText('bestätigt');
  await expect(list.getByRole('listitem').filter({ hasText: '239.10.0.1' })).not.toContainText(
    'Adresse geändert',
  );
  await nas
    .getByRole('button', { name: 'Neue Adresse für HTTP · 192.168.1.20 · Port 8080 bestätigen' })
    .press('Enter');
  await expect(page.getByText(/nas\.example\.invalid aufgelöst/)).toBeVisible();
  await page.getByRole('button', { name: 'Neue Adresse übernehmen' }).press('Enter');
  await expect(list.getByRole('listitem').filter({ hasText: '192.168.1.21' })).toContainText(
    'neu, noch nicht gespeichert',
  );
  await expect(list.getByRole('listitem').filter({ hasText: '192.168.1.20' })).toHaveCount(0);

  // Revoke the multicast group; the list comes from the internet: the provider sentence stands.
  await page
    .getByRole('button', { name: 'Ziel UDP/RTP · 239.10.0.1 · Port 5000 entziehen' })
    .press('Enter');
  await expect(list.getByRole('listitem')).toHaveCount(1);
  await expect(
    page.getByText(/Der Anbieter dieser Liste kann die freigegebenen Ziele/),
  ).toBeVisible();
  await expect(page.getByText(/Eine UDP- oder Multicast-Quelle vertraut/)).toBeVisible();

  // «Speichern» without V-3 asks for it; with it, the question names both targets and 2 viewers.
  const save = page.getByRole('button', { name: 'Speichern' });
  await save.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByText('Bestätige die neuen Ziele.', { exact: false })).toBeVisible();
  const v3 = page.getByRole('checkbox', { name: /Mit dieser Freigabe darf Slouchcat/ });
  await v3.focus();
  await page.keyboard.press('Space');
  await save.focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('alertdialog', { name: '2 feste Ziele entziehen?' });
  await expect(dialog).toContainText(
    'HTTP · 192.168.1.20 · Port 8080, UDP/RTP · 239.10.0.1 · Port 5000',
  );
  await expect(dialog).toContainText('Gerade schauen 2 Zuschauer über diese Quelle.');
  await expectFocusOn(page, dialog.getByRole('button', { name: 'Entziehen' }));
  await page.keyboard.press('Enter');
  await expect(page.getByText('«Heimnetz Beispiel» ist gespeichert.')).toBeVisible();
  // Every resolution of a stored source names it: its token holds for this source only.
  const checks = calls.filter((call) => call.url === '/net-targets/resolve');
  expect(checks.length).toBeGreaterThanOrEqual(2);
  for (const check of checks)
    expect(check.body).toMatchObject({
      host: 'nas.example.invalid',
      protocol: 'tcp',
      sourceId: 4,
    });
  const patch = calls.find((call) => call.method === 'PATCH');
  expect(patch?.url).toBe('/sources/4?confirm=2');
  expect(patch?.body).toEqual({
    localTargets: [
      {
        protocol: 'tcp',
        address: '192.168.1.21',
        portFrom: 8080,
        confirmToken: 'token-nas.example.invalid',
      },
    ],
  });
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('sources and import: the badge, the entries outside the targets, «Diese Ziele freigeben» @keyboard', async ({
  page,
}) => {
  const run = { ...imports[0], counts: { ...imports[0].counts, blockedLocal: 15 } };
  await stubLive(page, (method, path, url) => {
    if (method !== 'GET') return undefined;
    if (path === '/sources') return [sources[0], homeSource];
    if (path === '/sources/4') return homeSource;
    if (path.endsWith('/imports')) return [run];
    if (path === '/imports/9') return run;
    if (path === '/imports/9/items') {
      const items = importItems[url.searchParams.get('kind') ?? 'new'] ?? [];
      return { items, total: items.length, offset: 0 };
    }
    if (path === '/overview') return overview({ network: network() });
    if (path === '/sources/4/net-target-proposal') return proposalOf(homeSource);
    return undefined;
  });
  await page.route('**/api/v1/admin/live/net-targets/resolve', (route) =>
    route.fulfill({
      json: resolution('nas.example.invalid', {
        portFrom: 8080,
        hostname: true,
        addresses: ['192.168.1.20'],
      }),
    }),
  );
  await page.goto('/admin/live/sources');
  const table = page.getByRole('table', { name: 'Quellen von Live-TV' });
  const home = table.getByRole('row', { name: /Heimnetz Beispiel/ });
  await expect(home).toContainText('2 feste Ziele im Heimnetz · HTTP, UDP/RTP');
  await expect(table.getByRole('row', { name: /Kabel Beispiel/ })).not.toContainText('feste Ziele');

  // The fold-out: the targets, the interface and the summary rows (checklist (2)): per network
  // and port, never a single address, never a state of the target.
  await resetFocus(page);
  const fold = home.getByRole('button', { name: 'Heimnetz Beispiel', exact: true });
  await tabTo(page, fold, 80);
  await page.keyboard.press('Enter');
  await expect(
    page.getByRole('heading', { level: 3, name: 'Ziele im Heimnetz ausserhalb der Freigabe' }),
  ).toBeVisible();
  await expect(
    page.getByText(
      '15 Sender zeigen auf Ziele im Heimnetz ausserhalb der Freigabe. Ohne Freigabe verbindet Slouchcat nicht.',
    ),
  ).toBeVisible();
  const rows = page.getByRole('list', { name: 'Netze und Ports ausserhalb der Freigabe' });
  // Per network /28 since the ninth addendum to question 37.
  await expect(rows.getByRole('listitem').first()).toContainText(
    'HTTP · 192.168.1.16/28 · Port 9981',
  );
  await expect(rows.getByRole('listitem').first()).toContainText('12 Sender');
  await expect(rows.getByRole('listitem').nth(1)).toContainText(
    'UDP/RTP · 239.10.1.0/28 · Port 5000',
  );

  // «Diese Ziele freigeben» opens the proposal of the server; its way to the targets by hand opens
  // «Ziele im Heimnetz» of the source (a jump link opens its target).
  const free = page.getByRole('button', { name: 'Diese Ziele freigeben' });
  await free.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', {
    name: 'Feste Ziele für «Heimnetz Beispiel» freigeben',
  });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('link', { name: 'Ziele von Hand eintragen' }).press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/sources\/4#heimnetz$/);
  await expect(page.getByRole('button', { name: /Ziele im Heimnetz/ })).toHaveAttribute(
    'aria-expanded',
    'true',
  );
  // Back leaves it again.
  await page.goBack();
  await expect(page.getByRole('heading', { level: 1, name: 'Quellen' })).toBeVisible();

  // LA-04: the counter «Ziel im Heimnetz nicht freigegeben» with the rows and the same way on.
  await page.goto('/admin/live/sources/4/import/9');
  const strip = page.getByRole('group', { name: 'Zusammenfassung des Imports' });
  await expect(strip).toContainText('Ziel im Heimnetz nicht freigegeben');
  await expect(strip).toContainText('15');
  await expect(
    page.getByText('15 Sender zeigen auf Ziele im Heimnetz ausserhalb der Freigabe.'),
  ).toBeVisible();
  // The same button, once the source is read.
  await resetFocus(page);
  await tabTo(page, page.getByRole('button', { name: 'Diese Ziele freigeben' }), 80);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('overview and log: the targets, the network mode, multicast and the entries of the log @keyboard', async ({
  page,
}) => {
  const base = overview({
    network: network({ mode: 'host', multicastSuspectMissing: true }),
    localTargets: 2,
    localTargetSources: 1,
  });
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/overview')
      return {
        ...base,
        attention: [
          ...base.attention,
          {
            kind: 'multicast_no_packets',
            channelId: 31,
            channelName: 'Testkanal Multicast',
            since: minutesAgo(3),
          },
        ],
      };
    if (path === '/ingests') return ingests;
    if (path === '/config') return config;
    if (path === '/diagnostics') return diagnostics;
    if (path === '/events')
      return {
        ...events,
        items: [
          {
            id: 9,
            at: minutesAgo(1),
            kind: 'net_target_confirmed',
            sourceId: 4,
            sourceName: 'Heimnetz Beispiel',
            host: '192.168.1.20',
            port: 9981,
            accountEmail: 'admin@example.test',
          },
          {
            id: 8,
            at: minutesAgo(2),
            kind: 'net_target_revoked',
            sourceId: 4,
            sourceName: 'Heimnetz Beispiel',
            host: '239.10.0.1',
            port: 5000,
            accountEmail: 'admin@example.test',
          },
          {
            id: 7,
            at: minutesAgo(3),
            kind: 'net_target_confirmed',
            sourceId: 4,
            sourceName: 'Heimnetz Beispiel',
            host: '192.168.1.20',
            port: 5000,
            portTo: 5003,
            hostname: 'nas.example.invalid',
            accountEmail: 'admin@example.test',
          },
          {
            id: 6,
            at: minutesAgo(4),
            kind: 'ingest_ended',
            channelId: 31,
            channelName: 'Testkanal Multicast',
            udp: { ...udpIngest.udp, datagrams: 12_000 },
          },
          ...events.items,
        ],
        total: 7,
      };
    return undefined;
  });
  await page.goto('/admin/live');
  const strip = page.getByRole('group', { name: 'Live-TV in Zahlen' });
  await expect(strip).toContainText('Feste Ziele im Heimnetz');
  await expect(strip).toContainText('bei 1 Quelle · Netzmodus «host»');
  // Checklist (3) and R-H3: the hint for multicast and the lasting hint of the mode «host».
  await expect(
    page.getByText('Vermutlich fehlt das Netz für Multicast. Siehe Installationsanleitung.', {
      exact: true,
    }),
  ).toBeVisible();
  await expect(page.getByText(/Dienste, die dort nur an 127\.0\.0\.1 lauschen/)).toBeVisible();
  // Both hints lead to the installation guide, section «Live-TV aus dem Heimnetz».
  const guides = page.getByRole('link', {
    name: /Installationsanleitung: Live-TV aus dem Heimnetz/,
  });
  await expect(guides).toHaveCount(2);
  await expect(guides.first()).toHaveAttribute(
    'href',
    /docs\/INSTALLATION\.md#live-tv-aus-dem-heimnetz-ab-1470-freiwillig$/,
  );
  const attention = page.getByRole('list', { name: 'Braucht Aufmerksamkeit' });
  await expect(attention).toContainText(
    /Testkanal Multicast empfängt seit .* keine Pakete über Multicast\./,
  );
  // Keyboard: Tab reaches the tile of the targets; it leads to the sources.
  await resetFocus(page);
  const tile = strip.getByRole('link', { name: /Feste Ziele im Heimnetz/ });
  await tabTo(page, tile, 60);
  await expect(tile).toHaveAttribute('href', '/admin/live/sources');
  await resetFocus(page);
  await expectNoFocusTrap(page);

  // LA-13: confirmed and revoked targets with address, port and administrator, never a secret.
  await page.goto('/admin/live/diagnostics');
  const log = page.getByRole('table', { name: 'Protokoll' });
  await expect(log).toContainText(
    'Heimnetz Beispiel · festes Ziel bestätigt · 192.168.1.20 · Port 9981 · von admin@example.test',
  );
  await expect(log).toContainText(
    'Heimnetz Beispiel · festes Ziel entzogen · 239.10.0.1 · Port 5000 · von admin@example.test',
  );
  // A port range with the hostname it came from; the counters of an ended UDP receive.
  await expect(log).toContainText(
    'festes Ziel bestätigt · 192.168.1.20 · Ports 5000–5003 · aus nas.example.invalid',
  );
  await expect(log).toContainText(
    /Testkanal Multicast · Empfang beendet · Datagramme 12.000 · verloren 100 · verworfen 9/,
  );
  const kinds = page.getByRole('combobox', { name: 'Art' });
  await expect(kinds.locator('option', { hasText: 'festes Ziel bestätigt' })).toHaveCount(1);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('active streams: the counters of a UDP and RTP receive in the fold-out @keyboard', async ({
  page,
}) => {
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/ingests') return [...ingests, udpIngest];
    if (path === '/config') return config;
    return undefined;
  });
  await page.goto('/admin/live/streams');
  const table = page.getByRole('table', { name: 'Laufende Eingänge' });
  // A receiver over HTTP has no UDP counters.
  const one = table.getByRole('row', { name: /1 Testkanal Eins/ });
  await one.getByRole('button', { name: '1 Testkanal Eins', exact: true }).press('Enter');
  await expect(page.getByRole('heading', { name: 'Empfang über UDP' })).toHaveCount(0);

  // The multicast receiver: datagrams, loss of the RTP sequence, dropped by reason, the buffer.
  const multicast = table.getByRole('row', { name: /31 Testkanal Multicast/ });
  const fold = multicast.getByRole('button', { name: '31 Testkanal Multicast', exact: true });
  await resetFocus(page);
  await tabTo(page, fold, 80);
  await page.keyboard.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  const udp = page.getByRole('region', { name: 'Empfang über UDP' });
  await expect(udp).toContainText(/99.900/);
  await expect(udp).toContainText(
    /100 fehlen in der RTP-Folge \(0.1\s?%\) · 4 zu spät oder doppelt/,
  );
  await expect(udp).toContainText('Flut 0 · fremder Absender 7 · ungültig 2');
  await expect(udp).toContainText('begrenzt durch net.core.rmem_max des Hosts');
  // Numbers only, never an address of a sender.
  await expect(udp).not.toContainText('192.168.');
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});
