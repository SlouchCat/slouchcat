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
import { E2E_LIST, removeSources } from './livetv';

// The steps «Programm», «Netzwerk» and «Fertig» of the guided steps (concept 34, 4.4 to 4.6) by
// keyboard (rule 8): the suggestions with «Stimmt» and by hand, then one press that saves, grants,
// starts the companion through the restart and checks. Then the whole way from step 1 to 5, with and
// without multicast. The draft, its saving and the grants are the server's own; programme data, the
// companion and the checks come from routes, so no group is joined, no order reaches an updater and
// nothing is received.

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
  // The draft is stored on the revision it was read with.
  const draft = await owner.get(`/api/v1/admin/live/sources/${id}/setup`);
  const { revision } = (await draft.json()) as { revision: number };
  const stored = await owner.put(`/api/v1/admin/live/sources/${id}/setup`, {
    headers: CSRF,
    data: {
      revision,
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

/** Companion and checks as a server with an updater answers; `log` has the order of everything. */
async function mockNetwork(page: Page) {
  const mock = { log: [] as string[], away: false, companion: 'missing', order: '' };
  await page.route('**/api/v1/admin/live/lists', async (route) => {
    if (route.request().method() === 'POST') mock.log.push('save');
    await route.continue();
  });
  await page.route(/\/api\/v1\/admin\/live\/sources\/\d+\/grants$/, async (route) => {
    mock.log.push('grant');
    await route.continue();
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
    await page.route(`**/api/v1/admin/live/sources/${id}/setup`, (route) => {
      if (route.request().method() !== 'PUT') return route.continue();
      const { revision } = route.request().postDataJSON() as { revision: number };
      return route.fulfill({ json: { revision: revision + 1 } });
    });
    await page.goto('/admin/tv');
    await page.goto(`/admin/tv/quelle/${id}/einrichten?schritt=3`);
    const group = page.getByRole('radiogroup', { name: 'Programm' });
    await expect(group).toBeVisible();
    await resetFocus(page);
    await tabTo(page, group.getByRole('radio', { name: /E2E Programm/ }), 40);
    await page.keyboard.press('Space');
    await expect(group.getByRole('radio', { name: /E2E Programm/ })).toBeChecked();
    await press(page, 'Laden und zuordnen', 10);
    await expect(page.getByText('1 von 3 Kanälen hat ein Programm')).toBeVisible();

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
    const mock = await mockNetwork(page);
    await page.goto(`/admin/tv/quelle/${id}/einrichten?schritt=4`);
    await expect(page.getByText('239.255.90.0/30')).toBeVisible();
    expect(mock.log).toEqual([]);
    await resetFocus(page);
    await press(page, 'Speichern und Begleiter starten');
    await expect(page.getByText('Wird eingerichtet')).toBeVisible();
    await expect.poll(() => mock.log).toEqual(['save', 'grant', 'companion']);

    // The server is away, the page comes back in a new load, and goes on without a second press.
    mock.away = true;
    await expect(page.getByText('Slouchcat startet neu, das ist normal.')).toBeVisible();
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

test('the foot covers nothing that Tab reaches on a tablet @keyboard', async ({ page, owner }) => {
  await removeSources(owner);
  try {
    const id = await addDraft(owner, 4);
    await mockNetwork(page);
    // Low, so that every step goes on below the fold.
    await page.setViewportSize({ width: 768, height: 560 });
    for (const [step, ready] of [
      [2, page.getByRole('button', { name: 'Weiter: Programm' })],
      [4, page.getByRole('button', { name: 'Speichern und Begleiter starten' })],
    ] as const) {
      await page.goto(`/admin/tv/quelle/${id}/einrichten?schritt=${step}`);
      await expect(ready).toBeVisible();
      await resetFocus(page);
      let below = 0;
      let isInFoot = false;
      for (let presses = 0; presses < 80 && !isInFoot; presses += 1) {
        await page.keyboard.press('Tab');
        const at = await page.evaluate(() => {
          const foot = document.querySelector('[data-setup-foot]')!;
          const active = document.activeElement!;
          const box = active.getBoundingClientRect();
          return {
            name: (active.getAttribute('aria-label') ?? active.textContent ?? '').trim(),
            isInFoot: foot.contains(active),
            isBody: document.querySelector('#content')!.contains(active),
            hidden: box.bottom - foot.getBoundingClientRect().top,
            isScrolled: window.scrollY > 0,
          };
        });
        isInFoot = at.isInFoot;
        if (isInFoot || !at.isBody) continue;
        expect(at.hidden, `«${at.name}» of step ${step} is not under the foot`).toBeLessThanOrEqual(
          0,
        );
        if (at.isScrolled) below += 1;
      }
      expect(isInFoot, 'Tab reached the foot').toBe(true);
      expect(below, 'something was below the fold').toBeGreaterThan(0);
    }
  } finally {
    await removeSources(owner);
  }
});

const steps = (page: Page) => page.getByRole('navigation', { name: 'Schritte' });
const stepTitle = (page: Page, name: string) => page.getByRole('heading', { level: 2, name });
const tile = (page: Page, name: string) =>
  page
    .getByRole('list', { name: `Kanäle für «${LIST}»` })
    .getByRole('button', { name: new RegExp(`^${name}`) });

/**
 * Steps 1 to 3 by keyboard: the file, one list with two channels, «Ohne Programm» chosen. The
 * button at the choice then leads straight on.
 */
async function toProgramme(page: Page, file: string): Promise<void> {
  await page.goto('/admin/tv');
  await expect(page.getByRole('heading', { name: 'Noch keine Kanäle' })).toBeVisible();
  await resetFocus(page);
  await tabTo(page, page.getByRole('link', { name: 'Kanäle hinzufügen' }), 40);
  await page.keyboard.press('Enter');
  await expect(stepTitle(page, 'Woher kommen deine Kanäle?')).toBeVisible();
  await resetFocus(page);
  await tabTo(page, page.getByRole('button', { name: 'Datei wählen …' }));
  const chooser = page.waitForEvent('filechooser');
  await page.keyboard.press('Enter');
  await (
    await chooser
  ).setFiles({ name: 'liste.m3u', mimeType: 'audio/x-mpegurl', buffer: Buffer.from(file) });
  const name = page.getByRole('textbox', { name: /^Name der Quelle/ });
  await expect(name).toHaveValue('liste');
  await tabTo(page, name, 6);
  await page.keyboard.press('ControlOrMeta+A');
  await page.keyboard.type(SOURCE);
  await page.keyboard.press('Enter');

  await expectFocusOn(page, stepTitle(page, 'Welche Kanallisten möchtest du?'));
  await resetFocus(page);
  await tabTo(page, page.getByRole('textbox', { name: 'Name der neuen Kanalliste' }));
  await page.keyboard.type(LIST);
  await page.keyboard.press('Enter');
  await tabTo(page, tile(page, 'E2E Eins'));
  await page.keyboard.press('Enter');
  await expect(tile(page, 'E2E Eins')).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Enter');
  await expect(tile(page, 'E2E Zwei')).toHaveAttribute('aria-pressed', 'true');
  await press(page, 'Weiter: Programm');

  await expectFocusOn(page, stepTitle(page, 'Was läuft auf deinen Kanälen?'));
  const none = page.getByRole('radio', { name: /^Ohne Programm/ });
  await expect(none).toBeVisible();
  // One stop of Tab for the choice; the arrows choose.
  await tabTo(page, page.getByRole('radio', { name: /^Eigene Programmquelle/ }), 10);
  await page.keyboard.press('ArrowDown');
  await expect(none).toBeChecked();
}

/** «Ohne Programm» leads straight to the network; the draft keeps the choice. */
async function toNetwork(page: Page): Promise<void> {
  const stored = page.waitForResponse(
    (answer) =>
      answer.request().method() === 'PUT' &&
      answer.url().endsWith('/setup') &&
      (answer.request().postDataJSON() as { guide?: { kind: string } }).guide?.kind === 'none',
  );
  await press(page, 'Ohne Programm weiter', 3);
  await expectFocusOn(page, stepTitle(page, 'Netzwerk freigeben'));
  await expect(steps(page)).toContainText('ohne Programm');
  expect((await stored).ok()).toBe(true);
}

const MULTICAST = [
  '#EXTM3U',
  '#EXTINF:-1,E2E Eins',
  'udp://@239.255.91.1:5000',
  '#EXTINF:-1,E2E Zwei',
  'udp://@239.255.91.2:5000',
  '',
].join('\n');

test('the whole way without multicast: no network step, saved at the programme @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    await toProgramme(page, E2E_LIST);
    // Nothing is left to do after «Ohne Programm»: its button saves and ends.
    await expect(steps(page)).toContainText('nicht nötig');
    await press(page, 'Speichern und fertigstellen', 3);
    await expect(stepTitle(page, 'Deine Kanäle sind bereit')).toBeVisible();
    await expect(page).toHaveURL(/schritt=5$/);
    await expect(page.getByRole('list', { name: LIST }).getByRole('listitem')).toHaveCount(2);
    await expect(page.getByText('Netzwerk noch nicht freigegeben')).toHaveCount(0);
    await resetFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await removeSources(owner);
  }
});

test('the whole way with multicast: reloads in the draft, then the restart @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    const mock = await mockNetwork(page);
    await toProgramme(page, MULTICAST);
    await toNetwork(page);
    // Back at the programme, a new load knows the choice from the stored draft, and that the
    // network comes next.
    await resetFocus(page);
    await press(page, 'Zurück');
    await expectFocusOn(page, stepTitle(page, 'Was läuft auf deinen Kanälen?'));
    await page.reload();
    await expect(steps(page)).toContainText('ohne Programm');
    await resetFocus(page);
    await press(page, 'Weiter: Netzwerk');
    await expectFocusOn(page, stepTitle(page, 'Netzwerk freigeben'));
    await page.reload();
    await expect(page.getByText('239.255.91.0/30')).toBeVisible();
    expect(mock.log).toEqual([]);

    await resetFocus(page);
    await press(page, 'Speichern und Begleiter starten');
    await expect.poll(() => mock.log).toEqual(['save', 'grant', 'companion']);
    mock.away = true;
    await expect(page.getByText('Slouchcat startet neu, das ist normal.')).toBeVisible();
    mock.away = false;
    mock.companion = 'running';
    mock.order = 'done';
    await page.reload();
    await expect.poll(() => mock.log).toEqual(['save', 'grant', 'companion', 'check']);
    await expect(page.getByText('Alle geprüften Kanäle kommen an.')).toBeVisible();
    await resetFocus(page);
    await press(page, 'Fertigstellen');
    // Also after the restart the last step starts at its title.
    await expectFocusOn(page, stepTitle(page, 'Deine Kanäle sind bereit'));
    await expect(page.getByRole('list', { name: LIST }).getByRole('listitem')).toHaveCount(2);
  } finally {
    await removeSources(owner);
  }
});

test('leave the draft at the network step, go on from the start and discard it @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    const mock = await mockNetwork(page);
    await toProgramme(page, MULTICAST);
    await toNetwork(page);
    await resetFocus(page);
    await press(page, 'Später weitermachen');
    await expect(page).toHaveURL(/\/admin\/tv$/);
    const draft = page.getByRole('region', { name: `${SOURCE}: angefangen` });
    await expect(draft).toContainText('Schritt 4, Netzwerk');
    await resetFocus(page);
    await tabTo(page, draft.getByRole('link', { name: `Mit ${SOURCE} weitermachen` }), 40);
    await page.keyboard.press('Enter');
    await expect(stepTitle(page, 'Netzwerk freigeben')).toBeVisible();
    await resetFocus(page);
    await press(page, 'Entwurf verwerfen');
    const question = page.getByRole('alertdialog', { name: 'Entwurf verwerfen?' });
    await tabTo(page, question.getByRole('button', { name: 'Entwurf verwerfen' }), 3);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/admin\/tv$/);
    await expect(page.getByRole('heading', { name: 'Noch keine Kanäle' })).toBeVisible();
    await expect(draft).toHaveCount(0);
    expect(mock.log).toEqual([]);
  } finally {
    await removeSources(owner);
  }
});

// The way on is on the screen of a small phone without scrolling, in every step and also when the
// page is at its start; nothing is wider than the screen.
for (const viewport of [
  { width: 375, height: 667 },
  { width: 320, height: 640 },
]) {
  test(`the foot stands on a phone of ${viewport.width} by ${viewport.height}`, async ({
    page,
    owner,
  }) => {
    await page.setViewportSize(viewport);
    await removeSources(owner);
    try {
      const id = await addDraft(owner, 4);
      await mockNetwork(page);
      await mockGuide(page);
      const main: [number, string][] = [
        [1, 'Weiter: Kanallisten'],
        [2, 'Weiter: Programm'],
        [3, 'Ohne Programm weiter'],
        [4, 'Speichern und Begleiter starten'],
      ];
      for (const [step, name] of main) {
        await page.goto(`/admin/tv/quelle/${id}/einrichten?schritt=${step}`);
        if (step === 3) await page.getByText('Ohne Programm', { exact: true }).click();
        const button = page.getByRole('button', { name, exact: true });
        await expect(button).toBeInViewport({ ratio: 1 });
        // One line of words: 44 px to touch, not two lines of them.
        expect((await button.boundingBox())!.height).toBeLessThan(50);
        const width = await page.evaluate(() => document.documentElement.scrollWidth);
        expect(width, `step ${step}`).toBe(viewport.width);
      }
    } finally {
      await removeSources(owner);
    }
  });
}

// The groups as chips keep the width of their words on a phone: the row scrolls to the side, and
// the arrows bring the last one into sight.
test('the chips of the groups scroll on a phone instead of shrinking @keyboard', async ({
  page,
  owner,
}) => {
  await page.setViewportSize({ width: 375, height: 667 });
  await removeSources(owner);
  try {
    const id = await addDraft(owner, 2);
    await page.route(`**/api/v1/admin/live/sources/${id}/entries/search`, async (route) => {
      const answer = await route.fetch();
      const body = (await answer.json()) as { groups?: object[] };
      const names = ['Nachrichten', 'Dokumentation', 'Sport und Freizeit', 'Kinderprogramm'];
      await route.fulfill({
        response: answer,
        json: {
          ...body,
          ...(body.groups && {
            groups: names.map((title, n) => ({ id: 1 + n, title, count: 1 })),
          }),
        },
      });
    });
    await page.goto(`/admin/tv/quelle/${id}/einrichten?schritt=2`);
    const last = page.getByRole('button', { name: /^Kinderprogramm/ });
    await expect(last).toBeAttached();
    await expect(last).not.toBeInViewport({ ratio: 1 });
    const cut = await last.evaluate((chip) => chip.scrollWidth > chip.clientWidth + 1);
    expect(cut).toBe(false);
    await resetFocus(page);
    await tabTo(page, page.getByRole('button', { name: 'Alle 3', exact: true }), 40);
    for (let n = 0; n < 4; n += 1) await page.keyboard.press('ArrowRight');
    await expectFocusOn(page, last);
    // All but the rounding of a scrolled pixel.
    await expect(last).toBeInViewport({ ratio: 0.99 });
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(375);
  } finally {
    await removeSources(owner);
  }
});
