import type { APIRequestContext, Page, Route } from '@playwright/test';
import { CSRF } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { removeSources } from './livetv';

// The steps «Programm», «Netzwerk» and «Fertig» of the guided steps (concept 34, 4.4 to 4.6) by
// keyboard (rule 8): the suggestions with «Stimmt» and by hand, then one press that saves, grants,
// starts the companion through the restart and checks. The draft and its saving are the server's
// own; programme data, grants, the companion and the checks come from routes, so no group is
// joined, no order reaches an updater and nothing is received.

test.use({ serviceWorkers: 'block' });

const SOURCE = 'E2E Schritte';
const LIST = 'E2E Liste';
const GUIDE = 900_100;

/** A draft with one list of three channels, at `step`. */
async function addDraft(owner: APIRequestContext, step: number): Promise<number> {
  const lines = ['Eins', 'Zwei', 'Drei'].flatMap((name, n) => [
    `#EXTINF:-1,E2E ${name}`,
    `udp://@239.255.90.${n + 1}:5000`,
  ]);
  const made = await owner.post('/api/v1/admin/live/sources/file', {
    headers: CSRF,
    multipart: {
      name: SOURCE,
      setup: 'true',
      file: {
        name: 'e2e-schritte.m3u',
        mimeType: 'audio/x-mpegurl',
        buffer: Buffer.from(['#EXTM3U', ...lines, ''].join('\n')),
      },
    },
  });
  expect(made.status(), await made.text()).toBe(201);
  const { id } = (await made.json()) as { id: number };
  const found = await owner.post(`/api/v1/admin/live/sources/${id}/entries/search`, {
    headers: CSRF,
    data: {},
  });
  expect(found.status(), await found.text()).toBe(200);
  const { entries } = (await found.json()) as { entries: { ref: object }[] };
  expect(entries).toHaveLength(3);
  const stored = await owner.put(`/api/v1/admin/live/sources/${id}/setup`, {
    headers: CSRF,
    data: {
      step,
      changes: { lists: [{ key: '1', name: LIST, add: entries.map((entry) => entry.ref) }] },
      mappings: [],
    },
  });
  expect(stored.ok(), await stored.text()).toBe(true);
  return id;
}

/** A programme source with a sure hit, two similar names and one channel it does not have. */
async function mockGuide(page: Page): Promise<void> {
  await page.route('**/api/v1/admin/live/epg', (route) =>
    route.fulfill({
      json: { sources: [{ id: GUIDE, name: 'E2E Programm', channels: 9, programmes: 90 }] },
    }),
  );
  await page.route('**/api/v1/admin/live/epg/match', async (route) => {
    const { refs } = route.request().postDataJSON() as { refs: object[] };
    const target = (id: string) => ({ epgSourceId: GUIDE, epgChannelId: id, name: `${id} TV` });
    await route.fulfill({
      json: {
        loading: false,
        needsLoad: false,
        matches: refs.map((ref, n) => ({
          ref,
          mode: n === 0 ? 'name' : 'none',
          pin: false,
          ...(n === 0 ? { hit: target('eins') } : {}),
          candidates: n === 0 ? [] : [target(`kanal${n}`)],
        })),
      },
    });
  });
}

/** Grants, companion and checks as a server with an updater answers; `log` has the order. */
async function mockNetwork(page: Page, sourceId: number) {
  const mock = { log: [] as string[], away: false, companion: 'missing', order: '' };
  let granted = false;
  const target = { target: '239.255.90.0', port: 5000, scheme: 'udp', channels: 3 };
  await page.route('**/api/v1/admin/live/lists', async (route) => {
    if (route.request().method() === 'POST') mock.log.push('save');
    await route.continue();
  });
  await page.route('**/api/v1/admin/live/grants', (route) =>
    route.fulfill({
      json: {
        proposals: granted
          ? []
          : [
              {
                sourceId,
                kind: 'multicast',
                summary: '239.255.90.0/24, Port 5000',
                count: 3,
                items: [target],
              },
            ],
        grants: granted
          ? [
              {
                id: 1,
                sourceId,
                kind: 'multicast',
                state: 'granted',
                target: target.target,
                port: 5000,
                scheme: 'udp',
                decidedAt: new Date().toISOString(),
              },
            ]
          : [],
      },
    }),
  );
  await page.route(`**/api/v1/admin/live/sources/${sourceId}/grants`, async (route) => {
    mock.log.push('grant');
    granted = true;
    await route.fulfill({ status: 204 });
  });
  await page.route('**/api/v1/admin/live/multicast', (route) =>
    mock.away
      ? route.abort()
      : route.fulfill({
          json: {
            companion: mock.companion,
            interfaces: mock.companion === 'running' ? [{ name: 'eth0', isDefault: true }] : [],
            configured: mock.companion === 'running' ? 'yes' : 'no',
            switch: { state: 'ready' },
            ...(mock.order ? { order: { direction: 'on', phase: mock.order } } : {}),
          },
        }),
  );
  await page.route('**/api/v1/admin/live/multicast/enable', async (route) => {
    mock.log.push('companion');
    mock.order = 'starting';
    await route.fulfill({ status: 202, json: { direction: 'on', phase: 'preparing' } });
  });
  let checked: object | null = null;
  await page.route(/\/api\/v1\/admin\/live\/channels\/\d+\/check$/, async (route: Route) => {
    mock.log.push('check');
    const channelId = Number(/channels\/(\d+)\//.exec(route.request().url())![1]);
    const check = { id: 1, channelId, state: 'queued', requestedAt: new Date().toISOString() };
    checked = { ...check, state: 'ok' };
    await route.fulfill({ status: 202, json: check });
  });
  await page.route('**/api/v1/admin/live/status', (route) =>
    route.fulfill({
      json: {
        sources: [],
        viewers: [],
        warm: [],
        openGrants: 0,
        problems: [],
        checks: checked ? [checked] : [],
      },
    }),
  );
  return mock;
}

const press = async (page: Page, name: string, max = 40) => {
  const button = page.getByRole('button', { name, exact: true });
  await tabTo(page, button, max);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
};

test('«Programm» by keyboard: choose, confirm, correct by hand @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    const id = await addDraft(owner, 3);
    await mockGuide(page);
    // The server does not know the programme source of the routes, so it cannot store the choice.
    await page.route(`**/api/v1/admin/live/sources/${id}/setup`, (route) =>
      route.request().method() === 'PUT' ? route.fulfill({ status: 204 }) : route.continue(),
    );
    await page.goto('/admin/tv');
    await page.goto(`/admin/tv/quelle/${id}/einrichten?schritt=3`);
    const group = page.getByRole('radiogroup', { name: 'Programm' });
    await expect(group).toBeVisible();
    await resetFocus(page);
    await tabTo(page, group.getByRole('radio', { name: /E2E Programm/ }), 40);
    await page.keyboard.press('Space');
    await expect(group.getByRole('radio', { name: /E2E Programm/ })).toBeChecked();
    await press(page, 'Laden und zuordnen', 10);
    await expect(page.getByText('1 von 3 Kanälen haben ein Programm')).toBeVisible();

    // Enter on «Stimmt» goes to the next one.
    await press(page, 'Stimmt: E2E Zwei ist kanal1 TV');
    await expect(page.getByText('2 von 3 Kanälen haben ein Programm')).toBeVisible();
    await expectFocusOn(page, page.getByRole('button', { name: 'Stimmt: E2E Drei ist kanal2 TV' }));
    // The dialog: Escape gives the focus back, «Ohne Programm lassen» decides.
    const change = page.getByRole('button', { name: 'Programm für E2E Drei ändern' });
    await press(page, 'Programm für E2E Drei ändern', 5);
    const dialog = page.getByRole('dialog', { name: 'Programm für E2E Drei' });
    await expect(dialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, change);
    await page.keyboard.press('Enter');
    await tabTo(page, dialog.getByRole('button', { name: 'Ohne Programm lassen' }), 10);
    await page.keyboard.press('Enter');
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText('E2E Drei bleibt ohne Programm.')).toBeVisible();
    await expect(page.locator('#content')).not.toContainText('{{');
    await resetFocus(page);
    await expectNoFocusTrap(page);
    await page.goBack();
    await expect(page).toHaveURL(/\/admin\/tv$/);
  } finally {
    await removeSources(owner);
  }
});

test('«Netzwerk» and «Fertig» by keyboard: one press through the restart @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    const id = await addDraft(owner, 4);
    const mock = await mockNetwork(page, id);
    await page.goto(`/admin/tv/quelle/${id}/einrichten?schritt=4`);
    await expect(page.getByText('239.255.90.0/24, Port 5000')).toBeVisible();
    expect(mock.log).toEqual([]);
    await resetFocus(page);
    await press(page, 'Speichern und Begleiter starten');
    await expect(page.getByText('Wird eingerichtet')).toBeVisible();
    await expect.poll(() => mock.log).toEqual(['save', 'grant', 'companion']);

    // The server is away, the page comes back in a new load, and goes on without a second press.
    mock.away = true;
    await expect(
      page.getByText('Der Server antwortet gerade nicht.', { exact: false }),
    ).toBeVisible();
    mock.away = false;
    mock.order = 'waiting';
    await page.reload();
    await expect(page.getByText('Wird eingerichtet')).toBeVisible();
    mock.companion = 'running';
    mock.order = 'done';
    await expect.poll(() => mock.log).toEqual(['save', 'grant', 'companion', 'check']);
    await expect(page.getByText('Alle geprüften Kanäle kommen an.')).toBeVisible();
    await resetFocus(page);
    await press(page, 'Fertigstellen');

    await expect(page).toHaveURL(/schritt=5$/);
    await expect(page.getByRole('list', { name: LIST }).getByRole('listitem')).toHaveCount(3);
    const watch = page.getByRole('link', { name: 'Fernsehen starten' });
    await resetFocus(page);
    await tabTo(page, watch, 40);
    await expectVisibleFocus(page);
    await resetFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});
