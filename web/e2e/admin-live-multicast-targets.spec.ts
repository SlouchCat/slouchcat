import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  GROUPS,
  groupTarget,
  homeSource,
  minutesAgo,
  multicastSource,
  network,
  overview,
  resolution,
  stubLive,
} from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// «Ziele im Heimnetz» of a multicast list (concept 28, 12 4.5, 15 LA-03 step 2a): the steps follow
// the protocol of the waiting rows, a multicast group is never called a device, and the way to many
// groups is said as it is: since the ninth addendum to question 37 a row is a network /28 (IPv6
// /124), which is the most one target holds, each with its own second confirmation, at most 16
// targets per source; a stored source has the proposal of the server for all of them at once
// (admin-live-net-target-proposal.spec.ts). How many targets are confirmed and how many entries wait
// stays up to date after every save. Never an address of the list. Rule 8: Tab, Enter, Space,
// visible focus, no focus trap. Every group is invented, in MCAST-TEST-NET (233.252.0.0/24) or the
// documentation range of IPv6 multicast (ff0x::db8:0:0/96).

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

/** «Quelle ändern» of `source`; a save stores the targets as the server does. */
async function open(
  page: Page,
  source: Schemas['LiveSource'],
  /** The checks the server takes before it answers one with 429 (10 a minute, 08 8). */
  checksBeforeTooFast = Number.POSITIVE_INFINITY,
) {
  let stored = source;
  let checks = 0;
  const calls = await stubLive(page, async (method, path, _url, route) => {
    if (method === 'GET' && path === `/sources/${source.id}`) return stored;
    if (method === 'GET' && path === '/sources') return [stored];
    if (method === 'GET' && path === '/overview') return overview({ network: network() });
    if (
      method === 'POST' &&
      path === '/net-targets/resolve' &&
      (checks += 1) === checksBeforeTooFast + 1
    ) {
      await route.fulfill({
        status: 429,
        headers: { 'Retry-After': '42' },
        contentType: 'application/problem+json',
        json: { type: 'about:blank', title: 'too fast', status: 429, code: 'live_too_fast' },
      });
      return 'handled';
    }
    if (method === 'POST' && path === '/net-targets/resolve')
      return resolution(
        (route.request().postDataJSON() as Schemas['LiveNetTargetResolveRequest']).host,
        route.request().postDataJSON() as Schemas['LiveNetTargetResolveRequest'],
      );
    if (method === 'PATCH' && path === `/sources/${source.id}`) {
      const body = route.request().postDataJSON() as Schemas['LiveSourceWrite'];
      const before = stored.localTargets ?? [];
      const targets = (body.localTargets ?? before).map((target, index) =>
        'confirmToken' in target && target.address !== undefined
          ? {
              id: 200 + before.length + index,
              protocol: target.protocol ?? 'udp',
              address: target.address,
              prefixLength: target.prefixLength ?? 32,
              portFrom: target.portFrom ?? 0,
              portTo: target.portTo ?? target.portFrom ?? 0,
              wide: target.wideConfirm !== undefined,
              confirmedAt: minutesAgo(0),
            }
          : before.find((entry) => entry.id === target.id)!,
      );
      stored = multicastSource(targets, body.listenInterface ?? stored.listenInterface);
      return stored;
    }
    return undefined;
  });
  await page.goto(`/admin/live/sources/${source.id}`);
  await expect(page.getByRole('heading', { level: 1, name: source.name })).toBeVisible();
  const waiting = page.getByRole('region', { name: 'Ziele im Heimnetz ausserhalb der Freigabe' });
  return { calls, waiting };
}

const list = (page: Page) => page.getByRole('list', { name: 'Feste Ziele im Heimnetz' });
const save = (page: Page) => page.getByRole('button', { name: 'Speichern' });
const v3 = (page: Page) => page.getByRole('checkbox', { name: /Mit dieser Freigabe darf/ });
const host = (page: Page) => page.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' });

/** «Viele Gruppen»: folded once the source has a target (Marco's rule «zugeklappt»). */
const manyGroups = (page: Page) => page.getByRole('button', { name: 'Viele Gruppen' });

/** Nothing is wider than the page. */
const fits = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);

/** The summary rows of `source` as the page shows them: network, port and number. */
const rowsOf = (source: Schemas['LiveSource']) =>
  (source.localNotAllowed ?? []).map(
    (row) =>
      new RegExp(
        `^${row.scheme === 'udp' || row.scheme === 'rtp' ? 'UDP/RTP' : 'HTTP'} · ${row.network.replace(/[.]/g, '\\.')} · Port ${row.port}${row.entries} Sender$`,
      ),
  );

const GROUP_STEPS = [
  'Trage eine Gruppe aus einem dieser Netze ein oder über «Netz statt Adresse …» das ganze Netz einer Zeile (/28), bei Bedarf mit einem Bereich von höchstens 16 nebeneinanderliegenden Ports.',
  'Nimm dazu den Port derselben Zeile und den Empfang über UDP oder RTP.',
  'Wähle «Prüfen». Bei einem Netz gibst du danach die zweite Bestätigung. Wähle dann «Als Ziel übernehmen».',
  'Jedes weitere Ziel trägst du auf dieselbe Weise ein. Mehrere Ziele speicherst du zusammen, spätestens 10 Minuten nach dem ersten «Prüfen».',
  'Bestätige die Freigabe und wähle «Speichern».',
];
const RATE =
  '«Prüfen» geht höchstens 10-mal je Minute. Bei mehr Netzen wartest du nach 10 Prüfungen eine Minute, bevor du die nächsten prüfst.';
/** «Viele Gruppen» of a stored source whose targets the form did not change. */
const MANY_GROUPS = [
  '«Diese Ziele freigeben» lässt Slouchcat diese Netze selbst vorschlagen; eine Bestätigung nimmt alle an.',
  'Jede Zeile ist ein Netz /28 (bei IPv6 /124) und passt genau in ein Ziel mit eigener zweiter Bestätigung. Nimm nur die Netze, die du wirklich brauchst.',
  'Mehr als 16 Ziele je Quelle gehen nicht, also höchstens 16 solche Netze mit je einem Port.',
  'Ein Ziel kann auch einen Bereich von höchstens 16 Ports umfassen, die nebeneinander liegen. Für Ports, die weiter auseinanderliegen, braucht dasselbe Netz ein weiteres Ziel.',
  RATE,
];

const WIDEN_1 = (port: number, to = port) =>
  `Dein Ziel mit Port 5510: Liegen Sender von Port ${port} in seinem Netz, entziehe es und trage es mit dem Bereich 5510–${to} neu ein.`;
const WIDEN_15 =
  'Deine 15 Ziele mit Port 5510: Entziehe jedes, in dessen Netz Sender von Port 5520 liegen, und trage es mit dem Bereich 5510–5520 neu ein.';
const OUTSIDE =
  'Deine Ziele decken 233.252.0.0/28 nicht ganz: Sender von Port 5520 können auch ausserhalb davon liegen und brauchen dann ein weiteres Ziel.';
const ROOM =
  'Dafür ist erst Platz, wenn du ein Ziel entziehst, das du nicht brauchst, oder einzelne Adressen durch ein Netz /28 ersetzt.';
const RANGE_NOTE =
  'Ein Bereich gibt auch alle Ports dazwischen frei. Entziehst du ein Ziel, enden laufende Empfänge darüber innert 5 Sekunden nach dem Speichern.';
const REVOKE_FIRST =
  'Entziehe unten zuerst ein Ziel, das du nicht brauchst. Danach erscheint «Ziel hinzufügen» wieder.';
const AFTER_REVOKE =
  'Nach dem Entziehen erscheint «Ziel hinzufügen» wieder, mit den Schritten zum Eintragen.';

/** A stored target of one address of `GROUPS`, or of a device over HTTP (invented addresses). */
const singleTarget = (index: number, protocol: 'udp' | 'tcp' = 'udp') =>
  ({
    id: 300 + index,
    protocol,
    address: protocol === 'udp' ? `233.252.0.${index + 1}` : `192.168.1.${index + 20}`,
    prefixLength: 32,
    portFrom: protocol === 'udp' ? GROUPS.port : 9981,
    portTo: protocol === 'udp' ? GROUPS.port : 9981,
    wide: false,
    confirmedAt: minutesAgo(20),
  }) satisfies Schemas['LiveNetTarget'];

/** The row of 12 channels on port 5520 in the first /28 of the groups. */
const ROW_5520 = { network: '233.252.0.0/28', port: 5520, scheme: 'udp', entries: 12 } as const;

/** A source at the limit with `targets`, whose channels of port 5520 still wait. */
const waitingOn5520 = (targets: Schemas['LiveNetTarget'][]) =>
  ({
    ...multicastSource(targets),
    counts: { ...homeSource.counts, channels: 254, active: 254, notPermitted: 12 },
    localNotAllowed: [ROW_5520],
  }) satisfies Schemas['LiveSource'];

/** Never an address of the list: a row names a network with its prefix. */
const ADDRESS = /\d+\.\d+\.\d+\.\d+ ·/;

test('at the limit, «all» only when the own targets take the whole network @keyboard', async ({
  page,
}) => {
  // 16 single addresses, 15 of them in the /28 of the row: the waiting channels may lie outside
  // them; no «im Zweifel alle».
  const { waiting } = await open(
    page,
    waitingOn5520(Array.from({ length: 16 }, (_, index) => singleTarget(index))),
  );
  await expect(waiting.getByRole('listitem')).toHaveText([
    /^UDP\/RTP · 233\.252\.0\.0\/28 · Port 552012 Sender$/,
    WIDEN_15,
    `${OUTSIDE} ${ROOM}`,
    RANGE_NOTE,
    AFTER_REVOKE,
  ]);
  await expect(waiting).not.toContainText('im Zweifel');

  // The /28 of the row and 15 devices elsewhere: one target lacks the port, and it takes the whole
  // network of the row, so the channels lie in it.
  const mixed = [
    groupTarget(0),
    ...Array.from({ length: 15 }, (_, index) => singleTarget(index, 'tcp')),
  ];
  await open(page, { ...waitingOn5520(mixed), id: 8, name: 'Gemischt Beispiel' });
  await expect(waiting.getByRole('listitem')).toHaveText([
    /^UDP\/RTP · 233\.252\.0\.0\/28 · Port 552012 Sender$/,
    WIDEN_1(5520),
    RANGE_NOTE,
    AFTER_REVOKE,
  ]);
  await expect(waiting).not.toContainText('im Zweifel');
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('at the limit, a waiting port with no range to widen to says how to make room @keyboard', async ({
  page,
}) => {
  // 16 single addresses; channels wait in a /28 without an own target and on port 5520.
  const singles = Array.from({ length: 16 }, (_, index) => singleTarget(index));
  const { waiting } = await open(page, {
    ...waitingOn5520(singles),
    localNotAllowed: [
      { network: '233.252.0.32/28', port: 5510, scheme: 'udp', entries: 16 },
      ROW_5520,
    ],
  });
  await expect(waiting.getByRole('listitem')).toHaveText([
    /^UDP\/RTP · 233\.252\.0\.32\/28 · Port 551016 Sender$/,
    /^UDP\/RTP · 233\.252\.0\.0\/28 · Port 552012 Sender$/,
    WIDEN_15,
    OUTSIDE,
    RANGE_NOTE,
    REVOKE_FIRST,
  ]);

  // All on 5510 in 16 /28, waiting on 5540: no range of 16 ports holds both, so no «all of them»,
  // but how to make room.
  const all = Array.from({ length: 16 }, (_, index) => groupTarget(index));
  await open(page, {
    ...waitingOn5520(all),
    id: 9,
    name: 'Weit Beispiel',
    localNotAllowed: [{ ...ROW_5520, port: 5540 }],
  });
  await expect(waiting.getByRole('listitem')).toHaveText([
    /^UDP\/RTP · 233\.252\.0\.0\/28 · Port 554012 Sender$/,
    'Dein Ziel mit Port 5510 kann Port 5540 nicht aufnehmen: Ein Bereich mit beiden hätte mehr als 16 Ports.',
    REVOKE_FIRST,
  ]);
  await expect(waiting).not.toContainText('im Zweifel');
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('at the limit with two waiting ports: the note on ranges stands once', async ({ page }) => {
  const all = Array.from({ length: 16 }, (_, index) => groupTarget(index));
  const { waiting } = await open(page, {
    ...waitingOn5520(all),
    localNotAllowed: [ROW_5520, { ...ROW_5520, port: 5525, entries: 4 }],
  });
  await expect(waiting.getByRole('listitem')).toHaveText([
    /Port 552012 Sender$/,
    /Port 55254 Sender$/,
    WIDEN_1(5520),
    WIDEN_1(5525),
    RANGE_NOTE,
    AFTER_REVOKE,
  ]);
});

test('at the limit with two ports in one network: a range per group, «too far» for none @keyboard', async ({
  page,
}) => {
  // In the /28 of the row: the target of the whole network on 5510 and one address on 5530.
  const targets = [
    ...Array.from({ length: 15 }, (_, index) => groupTarget(index)),
    { ...singleTarget(0), portFrom: 5530, portTo: 5530 },
  ];
  const { waiting } = await open(page, waitingOn5520(targets));
  await expect(
    waiting.getByText('Deine Ziele in 233.252.0.0/28: 1 mit Port 5510, 1 mit Port 5530.', {
      exact: true,
    }),
  ).toBeVisible();
  await expect(waiting.getByRole('listitem')).toHaveText([
    /^UDP\/RTP · 233\.252\.0\.0\/28 · Port 552012 Sender$/,
    WIDEN_1(5520),
    'Dein Ziel mit Port 5530: Liegen Sender von Port 5520 in seinem Netz, entziehe es und trage es mit dem Bereich 5520–5530 neu ein.',
    'Deine Ziele decken 233.252.0.0/28 ganz. Welche davon die Sender von Port 5520 enthalten, zeigt Slouchcat nicht: im Zweifel alle 2 ohne diesen Port.',
    RANGE_NOTE,
    AFTER_REVOKE,
  ]);
  await expect(waiting).not.toContainText('nicht aufnehmen');
  // On a phone «Port 5520» of the row stays on one line.
  await page.setViewportSize({ width: 390, height: 844 });
  const port = waiting
    .getByRole('list', { name: 'Netze und Ports ausserhalb der Freigabe' })
    .getByText('Port 5520', { exact: true });
  expect(await port.evaluate((element) => element.getClientRects().length)).toBe(1);
  expect(await fits(page)).toBe(true);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('242 groups, one of 16 networks confirmed: what to do, and the next one by keyboard @keyboard', async ({
  page,
}) => {
  const source = multicastSource([groupTarget(0)]);
  const { calls, waiting } = await open(page, source);
  await expect(
    page.getByText('1 bestätigt · 230 Sender warten · Schnittstelle eth0'),
  ).toBeVisible();
  await expect(
    waiting.getByText('Bestätigte Ziele: 1 von höchstens 16 · 230 Sender warten', {
      exact: true,
    }),
  ).toBeVisible();
  // The 15 networks /28 that wait, the most entries first; never an address, never a device. The
  // confirmed /28 has no row: nothing waits in it. «Viele Gruppen» opens on demand.
  expect(rowsOf(source)).toHaveLength(15);
  await expect(waiting.getByRole('listitem')).toHaveText([...rowsOf(source), ...GROUP_STEPS]);
  await expect(waiting.getByText(/^Deine Ziele in/)).toHaveCount(0);
  // The proposal of the server: the notice above has the one button of the page.
  await expect(page.getByRole('button', { name: 'Diese Ziele freigeben' })).toHaveCount(1);
  await expect(waiting.getByRole('button', { name: 'Diese Ziele freigeben' })).toHaveCount(0);
  await expect(manyGroups(page)).toHaveAttribute('aria-expanded', 'false');
  await manyGroups(page).focus();
  await page.keyboard.press('Enter');
  await expect(waiting.getByRole('listitem')).toHaveText([
    ...rowsOf(source),
    ...GROUP_STEPS,
    ...MANY_GROUPS,
  ]);
  await page.keyboard.press('Enter');
  await expect(manyGroups(page)).toHaveAttribute('aria-expanded', 'false');
  await expect(waiting).not.toContainText('Gerät');
  await expect(waiting).not.toContainText(ADDRESS);
  // The introduction of the targets says what the steps above say: a network over its button.
  await expect(
    page.getByText(
      'Gib jedes Ziel im Heimnetz frei, das diese Quelle erreichen darf. Ein Ziel ist eine Adresse mit einem Port, zum Beispiel 192.168.1.20 und 9981 oder die Multicast-Gruppe 239.10.0.1 und 5000; über «Netz statt Adresse …» auch ein kleines Netz oder ein Bereich von Ports. Einen Hostnamen löst Slouchcat beim Prüfen auf und speichert die gefundenen Adressen.',
      { exact: true },
    ),
  ).toBeVisible();
  for (const size of [
    { width: 390, height: 844 },
    { width: 768, height: 1024 },
    { width: 1440, height: 900 },
  ]) {
    await page.setViewportSize(size);
    expect(await fits(page)).toBe(true);
  }

  // The port and the protocol of the one row stand there; the group is the reader's.
  await expect(host(page)).toHaveValue('');
  await expect(page.getByRole('radio', { name: /Empfang über UDP oder RTP/ })).toBeChecked();
  await resetFocus(page);
  await tabTo(page, host(page), 60);
  const wide = page.getByRole('button', { name: 'Netz statt Adresse …' });
  await tabTo(page, wide, 6);
  await page.keyboard.press('Enter');
  const net = page.getByRole('textbox', { name: 'Netz', exact: true });
  await net.focus();
  await page.keyboard.type('233.252.0.16/28');
  await expect(page.getByRole('textbox', { name: 'Port oder Bereich' })).toHaveValue('5510');
  await page.keyboard.press('Enter');
  // The second confirmation counts what it covers; without it the network cannot be taken.
  const take = page.getByRole('button', { name: 'Als Ziel übernehmen' });
  await expect(take).toBeDisabled();
  await tabTo(
    page,
    page.getByRole('checkbox', { name: /Ich gebe 16 Adressen und 1 Port frei/ }),
    8,
  );
  await page.keyboard.press('Space');
  await tabTo(page, take, 4);
  await page.keyboard.press('Enter');
  await expectFocusOn(page, host(page));
  await expect(
    waiting.getByText(
      'Bestätigte Ziele: 1 von höchstens 16 · 230 Sender warten · noch nicht gespeichert: 1',
      { exact: true },
    ),
  ).toBeVisible();
  await tabTo(page, v3(page), 12);
  await page.keyboard.press('Space');
  await tabTo(page, save(page), 20);
  await page.keyboard.press('Enter');

  // The numbers are the new ones without a reload; the guidance stays while something waits.
  await expect(
    page.getByRole('status').filter({
      hasText: '«Multicast Beispiel» ist gespeichert. 214 Sender sind noch nicht freigegeben.',
    }),
  ).toBeVisible();
  await expect(
    waiting.getByText('Bestätigte Ziele: 2 von höchstens 16 · 214 Sender warten', {
      exact: true,
    }),
  ).toBeVisible();
  await expect(
    page.getByText('2 bestätigt · 214 Sender warten · Schnittstelle eth0'),
  ).toBeVisible();
  // The confirmed network has no row any more; the proposal is back with the stored targets.
  await expect(waiting.getByRole('listitem')).toHaveCount(14 + 5);
  await expect(waiting).not.toContainText('233.252.0.16/28');
  await expect(page.getByRole('button', { name: 'Diese Ziele freigeben' })).toHaveCount(1);
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
    localTargets: [
      { id: 100 },
      {
        protocol: 'udp',
        address: '233.252.0.16',
        prefixLength: 28,
        portFrom: 5510,
        confirmToken: 'token-233.252.0.16',
        wideConfirm: '16,1',
      },
    ],
  });
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('the other 15 networks one after the other, saved together, then nothing waits @keyboard', async ({
  page,
}) => {
  // The server takes ten checks a minute: the eleventh is refused once with 429 `live_too_fast`.
  const { calls, waiting } = await open(page, multicastSource([groupTarget(0)]), 10);
  await host(page).focus();
  for (let index = 1; index < 16; index += 1) {
    // Every network on its own: its own check, its own second confirmation.
    await page.getByRole('button', { name: 'Netz statt Adresse …' }).press('Enter');
    const net = page.getByRole('textbox', { name: 'Netz', exact: true });
    await net.fill(`233.252.0.${index * 16}/28`);
    await net.press('Enter');
    if (index === 11) {
      // How long to wait, from Retry-After; what was taken stays, the network stays typed.
      // A wait, not a fault: said politely, not as an alert in red.
      const wait =
        '«Prüfen» geht höchstens 10-mal je Minute. Warte noch 42 Sekunden und wähle dann wieder «Prüfen». Ziele, die du schon übernommen hast, bleiben in der Liste.';
      await expect(page.getByRole('status').filter({ hasText: wait })).toBeVisible();
      await expect(page.getByRole('alert').filter({ hasText: wait })).toHaveCount(0);
      await expect(list(page).getByRole('listitem')).toHaveCount(11);
      await expect(net).toHaveValue('233.252.0.176/28');
      await expectFocusOn(page, net);
      await net.press('Enter');
    }
    const take = page.getByRole('button', { name: 'Als Ziel übernehmen' });
    await expect(take).toBeDisabled();
    const second = page.getByRole('checkbox', { name: /Ich gebe 16 Adressen und 1 Port frei/ });
    await second.focus();
    await page.keyboard.press('Space');
    await take.press('Enter');
    await expect(list(page).getByRole('listitem')).toHaveCount(index + 1);
  }
  // The last place is taken: no fields and no button that does nothing, the focus is on the reason.
  const limit = page.getByText(
    'Höchstens 16 Ziele je Quelle. Für ein weiteres Ziel entziehe oder entferne zuerst eines.',
  );
  await expectFocusOn(page, limit);
  await expect(page.getByRole('button', { name: 'Prüfen' })).toHaveCount(0);
  await expect(
    waiting.getByText(
      'Alle 16 Ziele sind vergeben. Nach dem Speichern siehst du, ob noch Sender warten.',
    ),
  ).toBeVisible();
  // 16 targets in the form, 15 of them new: saving is the one step, nothing to revoke yet.
  await expect(waiting.getByRole('listitem')).toHaveText([
    ...rowsOf(multicastSource([groupTarget(0)])),
    'Bestätige die Freigabe und wähle «Speichern».',
  ]);
  await expect(waiting).not.toContainText('Entziehe');
  // Each waiting network holds one own target now; the form changed them, so no proposal.
  await expect(
    waiting.getByText(/^Deine Ziele in 233\.252\.0\.\d+\/28: 1 mit Port 5510\.$/),
  ).toHaveCount(15);
  await expect(waiting.getByRole('button', { name: 'Diese Ziele freigeben' })).toHaveCount(0);
  await tabTo(page, v3(page), 4);
  await page.keyboard.press('Space');
  await tabTo(page, save(page), 20);
  await page.keyboard.press('Enter');
  await expect(
    page.getByText('«Multicast Beispiel» ist gespeichert.', { exact: true }),
  ).toBeVisible();
  await expect(waiting).toHaveCount(0);
  await expect(page.getByText('16 bestätigt · Schnittstelle eth0', { exact: true })).toBeVisible();
  // One save with the kept target and 15 new ones, each with its own token and confirmation.
  const patches = calls.filter((call) => call.method === 'PATCH');
  expect(patches).toHaveLength(1);
  const sent = (patches[0].body as Schemas['LiveSourceWrite']).localTargets!;
  expect(sent).toHaveLength(16);
  expect(new Set(sent.slice(1).map((target) => target.confirmToken)).size).toBe(15);
  expect(sent.slice(1).every((target) => target.wideConfirm === '16,1')).toBe(true);

  // Removing one brings the fields back; the focus stays in the list, never on the page.
  const revoke = page.getByRole('button', {
    name: 'Ziel UDP/RTP · 233.252.0.240/28 · Port 5510 entziehen',
  });
  await revoke.focus();
  await page.keyboard.press('Enter');
  await expectFocusOn(
    page,
    page.getByRole('button', {
      name: 'Ziel UDP/RTP · 233.252.0.224/28 · Port 5510 entziehen',
    }),
  );
  await expect(host(page)).toBeVisible();
});

test('the limit is reached and entries still wait: said clearly, one target makes room @keyboard', async ({
  page,
}) => {
  const targets = Array.from({ length: 16 }, (_, index) => groupTarget(index));
  // A second port of the same groups, which 16 targets of one port leave no place for.
  const { waiting } = await open(page, waitingOn5520(targets));
  await expect(
    waiting.getByText('Bestätigte Ziele: 16 von höchstens 16 · 12 Sender warten', {
      exact: true,
    }),
  ).toBeVisible();
  await expect(waiting.getByText('Alle 16 Ziele dieser Quelle sind vergeben')).toBeVisible();
  await expect(
    waiting.getByText(
      '12 Sender liegen noch ausserhalb und bleiben gesperrt. Mehr Ziele lässt Slouchcat für eine Quelle nicht zu.',
    ),
  ).toBeVisible();
  // The own target of the network with its port; a further port next to its own needs no further
  // place (12 4.5): the one target of the /28 takes it with a range. No steps to enter a target
  // while there is no field for it.
  await expect(
    waiting.getByText('Deine Ziele in 233.252.0.0/28: 1 mit Port 5510.', { exact: true }),
  ).toBeVisible();
  await expect(waiting.getByRole('listitem')).toHaveText([
    /^UDP\/RTP · 233\.252\.0\.0\/28 · Port 552012 Sender$/,
    WIDEN_1(5520),
    RANGE_NOTE,
    AFTER_REVOKE,
  ]);
  await expect(manyGroups(page)).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByRole('button', { name: 'Prüfen' })).toHaveCount(0);
  await expect(host(page)).toHaveCount(0);
  for (const width of [390, 768]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await fits(page)).toBe(true);
  }
  await resetFocus(page);
  const first = page.getByRole('button', {
    name: 'Ziel UDP/RTP · 233.252.0.0/28 · Port 5510 entziehen',
  });
  await tabTo(page, first, 60);
  await page.keyboard.press('Enter');
  await expectFocusOn(
    page,
    page.getByRole('button', { name: 'Ziel UDP/RTP · 233.252.0.16/28 · Port 5510 entziehen' }),
  );
  await expectVisibleFocus(page);
  await expect(waiting.getByText('Alle 16 Ziele dieser Quelle sind vergeben')).toHaveCount(0);

  // One place is free and no own target is left in the network of the row: the steps of a group
  // with the port of the row. The target is entered again as a network with both ports in one
  // range, so running receptions of the other channels stay.
  await expect(waiting.getByRole('listitem')).toHaveText([
    /^UDP\/RTP · 233\.252\.0\.0\/28 · Port 552012 Sender$/,
    ...GROUP_STEPS,
  ]);
  await tabTo(page, page.getByRole('button', { name: 'Netz statt Adresse …' }), 40);
  await page.keyboard.press('Enter');
  const net = page.getByRole('textbox', { name: 'Netz', exact: true });
  const ports = page.getByRole('textbox', { name: 'Port oder Bereich' });
  await expect(ports).toHaveValue('5520');
  await net.focus();
  await page.keyboard.type('233.252.0.0/28');
  await ports.fill('5510-5520');
  await ports.press('Enter');
  await tabTo(
    page,
    page.getByRole('checkbox', { name: /Ich gebe 16 Adressen und 11 Ports frei/ }),
    8,
  );
  await page.keyboard.press('Space');
  await tabTo(page, page.getByRole('button', { name: 'Als Ziel übernehmen' }), 4);
  await page.keyboard.press('Enter');
  await expect(list(page).getByRole('listitem')).toHaveCount(16);
  await expect(
    list(page).getByText('233.252.0.0/28 · Ports 5510–5520', { exact: false }),
  ).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('HTTP, multicast and a single sender: each kind with its own steps @keyboard', async ({
  page,
}) => {
  const source = {
    ...multicastSource([]),
    counts: { ...homeSource.counts, channels: 66, active: 66, notPermitted: 20 },
    localNotAllowed: [
      { network: '192.168.1.16/28', port: 9981, scheme: 'http', entries: 12 },
      { network: '233.252.0.0/28', port: 5510, scheme: 'rtp', entries: 5 },
      { network: '192.168.2.32/28', port: 5530, scheme: 'udp', entries: 3 },
    ],
  } satisfies Schemas['LiveSource'];
  const { waiting } = await open(page, source);
  await expect(waiting.getByRole('heading', { level: 4 })).toHaveText([
    'Abruf über HTTP oder HTTPS',
    'Multicast-Gruppen über UDP oder RTP',
    'UDP oder RTP direkt von einer Absenderadresse',
  ]);
  await expect(waiting.getByRole('listitem')).toHaveText([
    /^HTTP · 192\.168\.1\.16\/28 · Port 9981/,
    'Trage das Gerät aus diesem Netz mit diesem Port ein, bei mehreren Zeilen jedes einzeln.',
    'Wähle «Prüfen» und danach «Als Ziel übernehmen».',
    'Bestätige die Freigabe und wähle «Speichern».',
    /^UDP\/RTP · 233\.252\.0\.0\/28 · Port 5510/,
    ...GROUP_STEPS,
    ...MANY_GROUPS,
    /^UDP\/RTP · 192\.168\.2\.32\/28 · Port 5530/,
    'Trage aus einem dieser Netze die Adresse ein, von der der Stream kommt.',
    'Nimm dazu den Port derselben Zeile und den Empfang über UDP oder RTP.',
    'Wähle «Prüfen» und danach «Als Ziel übernehmen».',
    'Bestätige die Freigabe und wähle «Speichern».',
  ]);
  // Several rows: none of them is the port to suggest.
  await expect(page.getByRole('textbox', { name: 'Port', exact: true })).toHaveValue('');
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await fits(page)).toBe(true);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('without an interface: the first step, and the hint also when nothing waits @keyboard', async ({
  page,
}) => {
  const { waiting } = await open(page, multicastSource([groupTarget(0)], ''));
  await expect(
    page.getByText('1 bestätigt · 230 Sender warten · Schnittstelle fehlt'),
  ).toBeVisible();
  const step =
    'Wähle unten bei «Schnittstelle für UDP, RTP und Multicast» die Schnittstelle, an der der Stream ankommt.';
  // The first step after the 15 rows.
  await expect(waiting.getByRole('listitem').nth(15)).toHaveText(step);
  const hint = page.getByText('Keine Schnittstelle gewählt', { exact: true });
  await expect(hint).toBeVisible();
  await expect(
    page.getByText(
      'Ohne Schnittstelle empfängt Slouchcat für diese Quelle nichts über UDP, RTP oder Multicast, auch nicht von bestätigten Zielen.',
    ),
  ).toBeVisible();
  // Chosen by keyboard: the step and the hint are gone, the focus stays on the field.
  const field = page.getByRole('combobox', { name: 'Schnittstelle für UDP, RTP und Multicast' });
  await resetFocus(page);
  await tabTo(page, field, 80);
  await page.keyboard.press('ArrowDown');
  await expect(field).toHaveValue('eth0');
  await expect(hint).toHaveCount(0);
  await expect(waiting.getByText(step)).toHaveCount(0);
  await expectFocusOn(page, field);
  await tabTo(page, save(page), 20);
  await page.keyboard.press('Enter');
  await expect(
    page.getByText('1 bestätigt · 230 Sender warten · Schnittstelle eth0'),
  ).toBeVisible();

  // Every target is confirmed and nothing waits, but nothing arrives either: the fold opens itself.
  const all = Array.from({ length: 16 }, (_, index) => groupTarget(index));
  await open(page, { ...multicastSource(all, ''), id: 7, name: 'Ohne Schnittstelle' });
  await expect(
    page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true }),
  ).toHaveAttribute('aria-expanded', 'true');
  await expect(hint).toBeVisible();
  await expect(page.getByText('16 bestätigt · Schnittstelle fehlt', { exact: true })).toBeVisible();
});

test('IPv6: a /124 per row, the most one target holds', async ({ page }) => {
  const { waiting } = await open(page, {
    ...multicastSource([]),
    counts: { ...homeSource.counts, channels: 40, active: 40, notPermitted: 40 },
    localNotAllowed: [{ network: 'ff0e::db8:0:0/124', port: 5510, scheme: 'udp', entries: 40 }],
  });
  await expect(waiting.getByRole('listitem')).toHaveText([
    /^UDP\/RTP · ff0e::db8:0:0\/124 · Port 5510/,
    'Trage eine Gruppe aus einem dieser Netze ein oder über «Netz statt Adresse …» das ganze Netz einer Zeile (/124), bei Bedarf mit einem Bereich von höchstens 16 nebeneinanderliegenden Ports.',
    ...GROUP_STEPS.slice(1),
    ...MANY_GROUPS,
  ]);
  await expect(waiting).not.toContainText('/64');
  await expect(waiting).not.toContainText('/24');
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await fits(page)).toBe(true);
});
