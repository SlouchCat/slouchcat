import type { Route } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import { homeSource, network, overview, resolution, sources, stubLive } from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// Seventh addendum to question 37, point 8 (S-13, contract 1.54.0; 15 LA-02, LA-03, step 2a;
// interpretations Z-8a to Z-8c of the build session): a source with a confirmed UDP target and no
// interface shows «Schnittstelle fehlt» in its row and in the head of «Quelle ändern», and its
// switch «Aktiv» stays locked with the reason, focusable, until an interface is stored. A save the
// server refuses (422 `enabled: interface_missing`) is said at the field of the interface, also in
// «Quelle hinzufügen» before «Quelle speichern und Sender übernehmen». Rule 8: Tab, Space, Enter,
// visible focus, no focus trap. Invented names and addresses only.

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

const REASON =
  'Wähle zuerst eine Schnittstelle. Ohne Schnittstelle empfängt die Quelle nichts über UDP, RTP oder Multicast.';

/** «Heimnetz Beispiel» switched off, its UDP target confirmed, no interface chosen. */
const offWithout = {
  ...homeSource,
  enabled: false,
  // Off: nobody watches over it.
  running: { viewers: 0 },
  listenInterface: undefined,
  interfaceMissing: true,
  localNotAllowed: [],
} satisfies Schemas['LiveSource'];

/** The 422 of `createLiveSource` and `updateLiveSource` for a missing interface (S-13). */
async function refuseInterface(route: Route) {
  await route.fulfill({
    status: 422,
    contentType: 'application/problem+json',
    json: {
      type: 'about:blank',
      title: 'validation failed',
      status: 422,
      code: 'validation_failed',
      errors: [{ field: 'enabled', code: 'interface_missing' }],
    },
  });
  return 'handled' as const;
}

test('LA-02: «Schnittstelle fehlt» locks «Aktiv»; another source turns off at once @keyboard', async ({
  page,
}) => {
  let list: Schemas['LiveSource'][] = [...sources, offWithout];
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === '/sources') return list;
    if (method === 'PATCH' && path === '/sources/1') {
      const body = route.request().postDataJSON() as Schemas['LiveSourceWrite'];
      list = list.map((source) =>
        source.id === 1 ? { ...source, enabled: body.enabled ?? source.enabled } : source,
      );
      return list.find((source) => source.id === 1);
    }
    return undefined;
  });
  await page.goto('/admin/live/sources');
  const table = page.getByRole('table', { name: 'Quellen von Live-TV' });
  await expect(table.getByRole('columnheader', { name: 'Aktiv' })).toBeVisible();
  const home = table.getByRole('row', { name: /Heimnetz Beispiel/ });
  await expect(home).toContainText('Schnittstelle fehlt');
  const locked = home.getByRole('switch', { name: 'Heimnetz Beispiel aktiv' });
  await expect(locked).not.toBeChecked();
  await expect(locked).toHaveAttribute('aria-disabled', 'true');
  await expect(locked).toHaveAccessibleDescription('Schnittstelle fehlt');
  // Locked, not disabled: Tab reaches it with a visible focus, Space changes nothing.
  await resetFocus(page);
  await tabTo(page, locked, 80);
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await expect(locked).not.toBeChecked();
  expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(0);
  // The other rows say nothing of an interface.
  await expect(table.getByRole('row', { name: /Kabel Beispiel/ })).not.toContainText(
    'Schnittstelle fehlt',
  );

  // «Kabel Beispiel aktiv»: Space turns it off at once and says so.
  const kabel = table.getByRole('switch', { name: 'Kabel Beispiel aktiv' });
  await expect(kabel).toBeChecked();
  await kabel.focus();
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await expect(page.getByText('«Kabel Beispiel» ist ausgeschaltet. Gilt sofort.')).toBeVisible();
  await expect(kabel).not.toBeChecked();
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ enabled: false });
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('LA-03: the head says «Schnittstelle fehlt»; with an interface «Aktiv» turns on @keyboard', async ({
  page,
}) => {
  let stored: Schemas['LiveSource'] = offWithout;
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === `/sources/${stored.id}`) return stored;
    if (method === 'GET' && path === '/sources') return [stored];
    if (method === 'GET' && path === '/overview') return overview({ network: network() });
    if (method === 'PATCH' && path === `/sources/${stored.id}`) {
      const body = route.request().postDataJSON() as Schemas['LiveSourceWrite'];
      const listenInterface = body.listenInterface ?? stored.listenInterface;
      stored = {
        ...stored,
        ...(body.enabled === undefined ? {} : { enabled: body.enabled }),
        listenInterface: listenInterface || undefined,
        interfaceMissing: !listenInterface,
      };
      return stored;
    }
    return undefined;
  });
  await page.goto(`/admin/live/sources/${stored.id}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Heimnetz Beispiel' })).toBeVisible();
  await expect(page.getByText('Schnittstelle fehlt', { exact: true })).toBeVisible();
  const enabled = page.getByRole('switch', { name: 'Aktiv' });
  await expect(enabled).toHaveAttribute('aria-disabled', 'true');
  await expect(enabled).toHaveAccessibleDescription(REASON);
  await resetFocus(page);
  await tabTo(page, enabled, 40);
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await expect(enabled).not.toBeChecked();
  expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(0);

  // The reason is a jump link: Tab reaches it, Enter puts the focus on the field (L2).
  const reason = page.getByRole('link', { name: REASON });
  await page.keyboard.press('Tab');
  await expectFocusOn(page, reason);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const field = page.getByRole('combobox', { name: 'Schnittstelle für UDP, RTP und Multicast' });
  await expectFocusOn(page, field);
  await expect(page).toHaveURL(/#schnittstelle$/);
  // The interface by keyboard, then «Speichern».
  await page.keyboard.press('ArrowDown');
  await expect(field).toHaveValue('eth0');
  await tabTo(page, page.getByRole('button', { name: 'Speichern' }), 20);
  await page.keyboard.press('Enter');
  await expect(page.getByText('«Heimnetz Beispiel» ist gespeichert.')).toBeVisible();
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ listenInterface: 'eth0' });
  await expect(page.getByText('Schnittstelle fehlt', { exact: true })).toHaveCount(0);
  await expect(enabled).not.toHaveAttribute('aria-disabled');

  // Now Space turns the source on at once.
  await enabled.focus();
  await page.keyboard.press('Space');
  await expect(enabled).toBeChecked();
  await expect(page.getByText('«Heimnetz Beispiel» ist eingeschaltet. Gilt sofort.')).toBeVisible();
  expect(calls.filter((call) => call.method === 'PATCH').at(-1)?.body).toEqual({ enabled: true });
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('LA-03: a save the server refuses for the interface is said at its field @keyboard', async ({
  page,
}) => {
  // On, with its interface and no viewers; taking the interface away leaves a confirmed UDP target
  // without one, which the server refuses (Z-8b).
  const stored = { ...homeSource, running: { viewers: 0 }, localNotAllowed: [] };
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === `/sources/${stored.id}`) return stored;
    if (method === 'GET' && path === '/sources') return [stored];
    if (method === 'GET' && path === '/overview') return overview({ network: network() });
    if (method === 'PATCH' && path === `/sources/${stored.id}`) return refuseInterface(route);
    return undefined;
  });
  // A short window: the sticky save bar must not cover the field or its error (M2).
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.goto(`/admin/live/sources/${stored.id}`);
  const enabled = page.getByRole('switch', { name: 'Aktiv' });
  await expect(enabled).toBeChecked();
  await expect(enabled).not.toHaveAttribute('aria-disabled');
  await expect(page.getByText('Schnittstelle fehlt', { exact: true })).toHaveCount(0);

  const fold = page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true });
  await fold.press('Enter');
  const field = page.getByRole('combobox', { name: 'Schnittstelle für UDP, RTP und Multicast' });
  await field.selectOption('');
  await page.getByRole('button', { name: 'Speichern' }).press('Enter');
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ listenInterface: '' });
  // Said above the form and at the field; the focus goes to the field.
  await expect(page.getByRole('alert').filter({ hasText: REASON })).toBeVisible();
  await expectFocusOn(page, field);
  await expectVisibleFocus(page);
  await expect(page.getByText('Keine Schnittstelle gewählt', { exact: true })).toBeVisible();
  await expect(page.getByText(REASON)).toHaveCount(2);
  // The field and its error stand whole in view, above the save bar.
  const block = page.locator('#schnittstelle');
  const bar = page.locator('[data-save-bar]');
  await expect
    .poll(async () => {
      const [area, saving] = [await block.boundingBox(), await bar.boundingBox()];
      return area !== null && saving !== null && area.y >= 0 && area.y + area.height <= saving.y;
    })
    .toBe(true);
  // Choosing one by keyboard takes the error from the field.
  await page.keyboard.press('ArrowDown');
  await expect(field).toHaveValue('eth0');
  await expect(page.getByText('Keine Schnittstelle gewählt', { exact: true })).toHaveCount(0);
});

test('LA-02 at 1280 and 1440 px: no sideways scroll, «Schnittstelle fehlt» whole', async ({
  page,
}) => {
  await stubLive(page, (method, path) =>
    method === 'GET' && path === '/sources' ? [...sources, offWithout] : undefined,
  );
  for (const width of [1280, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/admin/live/sources');
    const table = page.getByRole('table', { name: 'Quellen von Live-TV' });
    await expect(table.getByRole('row')).toHaveCount(4);
    // The frame of the table scrolls sideways only when the table is wider than the page.
    const sideways = await table.evaluate((element) => {
      const frame = element.parentElement!;
      return frame.scrollWidth - frame.clientWidth;
    });
    expect(sideways, `${width} px`).toBeLessThanOrEqual(0);
    const missing = table.getByText('Schnittstelle fehlt', { exact: true });
    const cut = await missing.evaluate((element) => element.scrollWidth - element.clientWidth);
    expect(cut, `${width} px`).toBeLessThanOrEqual(0);
    await expect(table.getByRole('button', { name: 'Heimnetz Beispiel testen' })).toBeInViewport();
  }
});

test('«Quelle hinzufügen»: «Quelle speichern» asks for the interface of a UDP target (Z-8c) @keyboard', async ({
  page,
}) => {
  const created = { ...homeSource, id: 9, name: 'Multicast Neu', localNotAllowed: [] };
  const calls = await stubLive(page, (method, path, _url, route) => {
    if (method === 'GET' && path === '/overview') return overview({ network: network() });
    if (method === 'GET' && path === '/sources') return [created];
    if (method === 'GET' && path === '/sources/9/imports') return [];
    if (method === 'POST' && path === '/net-targets/resolve') {
      const body = route.request().postDataJSON() as Schemas['LiveNetTargetResolveRequest'];
      return resolution(body.host, body);
    }
    if (method === 'POST' && path === '/source-tests')
      return { result: 'stream', stream: { reachable: true } };
    if (method === 'POST' && path === '/sources') {
      const body = route.request().postDataJSON() as Schemas['LiveSourceWrite'];
      return body.listenInterface ? created : refuseInterface(route);
    }
    return undefined;
  });
  await page.goto('/admin/live/sources/new');
  const step = (n: number, title: string) =>
    page.getByRole('heading', { level: 2, name: `Schritt ${n} von 5 · ${title}` });
  const next = page.getByRole('button', { name: 'Weiter' });
  const kind = page.getByRole('radiogroup', { name: 'Art der Quelle' });
  await kind.getByRole('radio', { name: /Senderliste als Adresse/ }).focus();
  for (let press = 0; press < 3; press += 1) await page.keyboard.press('ArrowDown');
  await next.press('Enter');

  // Step 2 with a confirmed UDP target and no interface.
  await expect(step(2, 'Adresse und Zugang')).toBeFocused();
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Multicast Neu');
  await page.getByRole('textbox', { name: 'Adresse' }).fill('udp://@239.10.0.1:5000');
  await page.getByRole('textbox', { name: 'Ziel (Adresse oder Hostname)' }).fill('239.10.0.1');
  const port = page.getByRole('textbox', { name: 'Port', exact: true });
  await port.fill('5000');
  await port.press('Enter');
  await page.getByRole('button', { name: 'Als Ziel übernehmen' }).press('Enter');
  const v3 = page.getByRole('checkbox', { name: /Mit dieser Freigabe darf Slouchcat/ });
  await v3.focus();
  await page.keyboard.press('Space');
  await expect(v3).toBeChecked();
  await next.press('Enter');
  await expect(step(3, 'Testen')).toBeFocused();
  await expect(page.getByText('Stream erkannt')).toBeVisible();
  await next.press('Enter');
  await expect(step(4, 'Vorschau')).toBeFocused();
  await next.press('Enter');
  await expect(step(5, 'Übernehmen')).toBeFocused();
  const apply = page.getByRole('button', { name: 'Quelle speichern und Sender übernehmen' });
  await apply.press('Enter');

  // Refused: back in step 2, the focus on the interface, the error at its field.
  await expect(step(2, 'Adresse und Zugang')).toBeVisible();
  const field = page.getByRole('combobox', { name: 'Schnittstelle für UDP, RTP und Multicast' });
  await expectFocusOn(page, field);
  await expectVisibleFocus(page);
  await expect(page.getByRole('alert').filter({ hasText: REASON })).toBeVisible();
  await page.keyboard.press('ArrowDown');
  await expect(field).toHaveValue('eth0');
  await expect(page.getByText(REASON)).toHaveCount(0);

  // With the interface the steps lead to the stored source; a new interface asks for a new test.
  await next.press('Enter');
  await expect(step(3, 'Testen')).toBeFocused();
  await expect(page.getByText('Stream erkannt')).toBeVisible();
  await next.press('Enter');
  await expect(step(4, 'Vorschau')).toBeFocused();
  await next.press('Enter');
  await expect(step(5, 'Übernehmen')).toBeFocused();
  await apply.press('Enter');
  await expect(page).toHaveURL(/\/admin\/live\/sources\?open=9/);
  const posts = calls.filter((call) => call.method === 'POST' && call.url === '/sources');
  expect(posts).toHaveLength(2);
  expect(posts[1]?.body).toMatchObject({ kind: 'single', listenInterface: 'eth0' });
});
