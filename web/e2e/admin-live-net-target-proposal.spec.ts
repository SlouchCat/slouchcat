import type { Page, Route } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  groupTarget,
  multicastSource,
  network,
  overview,
  proposalOf,
  stubLive,
} from './admin-live-stubs';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';

// The dialog «Vorschlag» (ninth addendum to question 37, 15 LA-02, LA-03, LA-04; contract 1.55.0):
// «Diese Ziele freigeben» of a stored source shows the fixed targets the server computed, networks
// /28 with one port each, what they do not cover, and one confirmation (V-3, with the sentence for a
// list from the internet) that accepts them all. A changed or expired proposal is read again, a
// changed number of viewers is named, a missing interface is asked for at its field. Rule 8: Tab,
// Enter, Space, Escape, arrows, visible focus, no focus trap. Every group is invented, in
// MCAST-TEST-NET (233.252.0.0/24), against typed stubs.

test.use({ serviceWorkers: 'block' });

type Schemas = components['schemas'];

const NAME = 'Feste Ziele für «Multicast Beispiel» freigeben';
const TOTALS = '15 Netze, 240 Adressen, 230 Sender; danach 16 von 16 Zielen.';

/** What the stub answers to the acceptance: the next answer, then the stored source. */
type Answer = { status: number; json: object } | 'accept';

/**
 * LA-02 (or `at`) with the multicast list of one confirmed /28; the proposal is computed from the
 * stored source as the server does, and an acceptance stores it unless `answers` says otherwise.
 */
async function open(
  page: Page,
  options: { listenInterface?: string; answers?: Answer[]; at?: string } = {},
) {
  let stored = multicastSource([groupTarget(0)], options.listenInterface ?? 'eth0');
  let reads = 0;
  const answers = [...(options.answers ?? [])];
  const calls = await stubLive(page, async (method, path, _url, route: Route) => {
    if (method === 'GET' && path === '/sources') return [stored];
    if (method === 'GET' && path === '/sources/6') return stored;
    if (method === 'GET' && path.endsWith('/imports')) return [];
    if (method === 'GET' && path === '/overview') return overview({ network: network() });
    if (method === 'GET' && path === '/sources/6/net-target-proposal') {
      reads += 1;
      return proposalOf(stored, stored.localTargets?.length ? { token: `proposal-${reads}` } : {});
    }
    if (method === 'POST' && path === '/sources/6/net-target-proposal/accept') {
      const answer = answers.shift() ?? 'accept';
      if (answer !== 'accept') {
        await route.fulfill({
          status: answer.status,
          contentType: 'application/problem+json',
          json: answer.json,
        });
        return 'handled';
      }
      const all = Array.from({ length: 16 }, (_, index) => groupTarget(index));
      const body = route.request().postDataJSON() as Schemas['LiveNetTargetProposalAccept'];
      stored = multicastSource(all, body.listenInterface ?? stored.listenInterface);
      return stored;
    }
    return undefined;
  });
  await page.goto(options.at ?? '/admin/live/sources');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  return { calls, reads: () => reads };
}

const accepts = (calls: { method: string; url: string; body: unknown }[]) =>
  calls.filter((call) => call.method === 'POST' && call.url.includes('/accept'));

/** The notice of LA-02 and its button. */
const noticeButton = (page: Page) =>
  page
    .getByRole('status')
    .filter({ hasText: 'nicht freigegeben' })
    .getByRole('button', { name: 'Diese Ziele freigeben' });

async function openDialog(page: Page) {
  const free = noticeButton(page);
  await resetFocus(page);
  await tabTo(page, free, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: NAME });
  await expect(dialog).toBeVisible();
  return { free, dialog };
}

/** The confirmation, named by what it covers (12 4.5). */
const v3 = (page: Page) =>
  page.getByRole('dialog').getByRole('checkbox', { name: /^Ich gebe \d+ Netze mit zusammen/ });
const accept = (page: Page) =>
  page.getByRole('dialog').getByRole('button', { name: 'Vorschlag annehmen' });

test('LA-02: the proposal by keyboard, accepted with one confirmation @keyboard', async ({
  page,
}) => {
  const { calls } = await open(page);
  const { dialog } = await openDialog(page);

  // The dialog starts with its numbers; the focus is on them and visible.
  const lead = dialog.getByText(TOTALS, { exact: true });
  await expectFocusOn(page, lead);
  await expectVisibleFocus(page);
  // 15 networks of one protocol and port: one fold, folded; Enter opens it, one line per network.
  const proposed = dialog.getByRole('region', { name: 'Vorgeschlagene Netze' });
  const group = proposed.getByRole('button', { name: /^UDP\/RTP · Port 5510/ });
  await expect(group).toHaveAttribute('aria-expanded', 'false');
  await expect(proposed).toContainText('230 Sender');
  await tabTo(page, group, 3);
  await page.keyboard.press('Enter');
  const rows = proposed.getByRole('listitem');
  await expect(rows).toHaveCount(15);
  await expect(rows.first()).toHaveText('233.252.0.16/2816 Sender');
  await expect(rows.last()).toHaveText('233.252.0.240/286 Sender');
  await page.keyboard.press('Enter');
  await expect(group).toHaveAttribute('aria-expanded', 'false');
  // Never an address of the list: networks with their prefix only.
  await expect(dialog).not.toContainText(/\d+\.\d+\.\d+\.\d+ ·/);
  // The warning for UDP, then the confirmation that counts what it covers and names the provider
  // of a list from the internet.
  await expect(dialog.getByText('Ein Gerät im Heimnetz kann diesen Sender fälschen')).toBeVisible();
  await expect(v3(page)).toHaveAccessibleName(
    /^Ich gebe 15 Netze mit zusammen 240 Adressen frei, jedes mit einem Port\./,
  );
  // V-3 (and the sentence about the provider) describe the checkbox itself.
  await expect(v3(page)).toHaveAccessibleDescription(
    /^Mit dieser Freigabe darf Slouchcat .* Der Anbieter dieser Liste kann/,
  );

  // Arrows do not leave the dialog; Tab reaches the confirmation, Space ticks it.
  await page.keyboard.press('ArrowDown');
  await expect(dialog).toBeVisible();
  expect(await dialog.evaluate((element) => element.contains(document.activeElement))).toBe(true);
  await tabTo(page, v3(page), 6);
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await expect(v3(page)).toBeChecked();
  await tabTo(page, dialog.getByRole('link', { name: 'Ziele von Hand eintragen' }), 3);
  await tabTo(page, accept(page), 4);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');

  // The message on the page; the notice and its button are gone, the focus is on the title.
  await expect(
    page.getByRole('status').filter({ hasText: '15 Netze für «Multicast Beispiel» freigegeben.' }),
  ).toBeVisible();
  await expect(dialog).toHaveCount(0);
  await expect(noticeButton(page)).toHaveCount(0);
  // As after every dialog of the administration that took its own button with it (focusTitleIfLost).
  await expect(page.getByRole('heading', { level: 1, name: 'Quellen' })).toBeFocused();
  const sent = accepts(calls);
  expect(sent).toHaveLength(1);
  expect(sent[0]?.url).toBe('/sources/6/net-target-proposal/accept?confirm=0');
  expect(sent[0]?.body).toEqual({ token: 'proposal-1' });
  await expect(
    page.getByRole('table', { name: 'Quellen von Live-TV' }).getByRole('row', {
      name: /Multicast Beispiel/,
    }),
  ).toContainText('16 feste Ziele im Heimnetz');
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('Escape, «Abbrechen» and an unticked confirmation change nothing @keyboard', async ({
  page,
}) => {
  const { calls } = await open(page);
  const { free, dialog } = await openDialog(page);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, free);

  await page.keyboard.press('Enter');
  await expect(dialog).toBeVisible();
  // «Vorschlag annehmen» without the tick: the confirmation is asked for, the focus goes there.
  await tabTo(page, accept(page), 10);
  await page.keyboard.press('Enter');
  await expectFocusOn(page, v3(page));
  await expect(
    dialog.getByText('Bestätige die neuen Ziele. Ohne Bestätigung speichert Slouchcat sie nicht.'),
  ).toBeVisible();
  await tabTo(page, dialog.getByRole('button', { name: 'Abbrechen' }), 4);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, free);
  expect(accepts(calls)).toHaveLength(0);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);
});

test('a changed proposal is read again, a changed number of viewers is named @keyboard', async ({
  page,
}) => {
  const { calls, reads } = await open(page, {
    answers: [
      {
        status: 409,
        json: {
          type: 'about:blank',
          title: 'conflict',
          status: 409,
          code: 'live_conflict',
          reason: 'changed',
        },
      },
      {
        status: 409,
        json: {
          type: 'about:blank',
          title: 'conflict',
          status: 409,
          code: 'live_conflict',
          reason: 'confirm_running',
          viewers: 2,
        },
      },
    ],
  });
  const { dialog } = await openDialog(page);
  await tabTo(page, v3(page), 6);
  await page.keyboard.press('Space');
  await tabTo(page, accept(page), 4);
  await page.keyboard.press('Enter');
  await expect(
    dialog.getByText(
      'Die Ziele oder die gesperrten Sender der Quelle haben sich inzwischen geändert. Slouchcat hat den Vorschlag neu berechnet: Prüfe ihn und bestätige noch einmal.',
    ),
  ).toBeVisible();
  await expect.poll(reads).toBe(2);
  await expect(v3(page)).not.toBeChecked();

  // The new proposal, ticked again: now two viewers watch, the dialog says so before it asks again.
  await tabTo(page, v3(page), 10);
  await page.keyboard.press('Space');
  await tabTo(page, accept(page), 4);
  await page.keyboard.press('Enter');
  await expect(
    dialog.getByText(
      'Jetzt laufen 2 Zuschauer über diese Quelle. Prüfe und bestätige noch einmal.',
    ),
  ).toBeVisible();
  await expect(dialog.getByText(/^Über diese Quelle laufen gerade 2 Zuschauer\./)).toBeVisible();
  await expect(v3(page)).toBeChecked();
  await tabTo(page, accept(page), 6);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  expect(accepts(calls).map((call) => [call.url, call.body])).toEqual([
    ['/sources/6/net-target-proposal/accept?confirm=0', { token: 'proposal-1' }],
    ['/sources/6/net-target-proposal/accept?confirm=0', { token: 'proposal-2' }],
    ['/sources/6/net-target-proposal/accept?confirm=2', { token: 'proposal-2' }],
  ]);
});

test('LA-03: without an interface the dialog asks for it; the way by hand opens the fold @keyboard', async ({
  page,
}) => {
  const { calls } = await open(page, {
    listenInterface: '',
    at: '/admin/live/sources/6',
    answers: [
      {
        status: 422,
        json: {
          type: 'about:blank',
          title: 'invalid',
          status: 422,
          code: 'validation_failed',
          errors: [{ field: 'enabled', code: 'interface_missing' }],
        },
      },
    ],
  });
  // The notice of «Quelle ändern» and the one of the open fold: the notice comes first.
  // One button on the page: the notice has it, the open fold none of its own.
  const free = page.getByRole('button', { name: 'Diese Ziele freigeben' });
  await expect(free).toHaveCount(1);
  await resetFocus(page);
  await tabTo(page, free, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: NAME });
  const field = dialog.getByRole('combobox', { name: 'Schnittstelle für UDP, RTP und Multicast' });
  await expect(field).toHaveValue('');
  await expect(dialog.getByText('Keine Schnittstelle gewählt', { exact: true })).toBeVisible();
  await tabTo(page, v3(page), 8);
  await page.keyboard.press('Space');
  await tabTo(page, accept(page), 4);
  await page.keyboard.press('Enter');
  // The server refuses it for the source that is on: said at the field, the focus there.
  await expect(
    dialog
      .getByRole('alert')
      .filter({ hasText: 'Wähle zuerst eine Schnittstelle. Ohne Schnittstelle empfängt' }),
  ).toBeVisible();
  await expectFocusOn(page, field);
  await page.keyboard.press('ArrowDown');
  await expect(field).toHaveValue('eth0');
  await tabTo(page, accept(page), 8);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  expect(accepts(calls).map((call) => call.body)).toEqual([
    { token: 'proposal-1' },
    { token: 'proposal-1', listenInterface: 'eth0' },
  ]);
  // The form takes the stored targets and interface: nothing is left unsaved.
  await expect(page.getByText('16 bestätigt · Schnittstelle eth0', { exact: true })).toBeVisible();
  await expect(
    page.getByRole('status').filter({ hasText: '15 Netze für «Multicast Beispiel» freigegeben.' }),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: 'Verwerfen' })).toHaveCount(0);
  await expect(page.getByText('Ungespeicherte Änderungen')).toHaveCount(0);
  await resetFocus(page);
  await expectNoFocusTrap(page, 160);
});

test('LA-03: «Ziele von Hand eintragen» closes the dialog and moves into «Ziele im Heimnetz» @keyboard', async ({
  page,
}) => {
  await open(page, { at: '/admin/live/sources/6' });
  const fold = page.getByRole('button', { name: 'Ziele im Heimnetz', exact: true });
  await fold.press('Enter');
  await expect(fold).toHaveAttribute('aria-expanded', 'false');
  const free = page.getByRole('button', { name: 'Diese Ziele freigeben' });
  await expect(free).toHaveCount(1);
  await resetFocus(page);
  await tabTo(page, free, 60);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: NAME });
  await tabTo(page, dialog.getByRole('button', { name: 'Ziele von Hand eintragen' }), 8);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  await expectFocusOn(page, fold);
  await expectVisibleFocus(page);
});

test('nothing to propose: why, the networks with their reason, and only «Schliessen» @keyboard', async ({
  page,
}) => {
  // All 16 targets are taken; the groups of a second port wait.
  const all = Array.from({ length: 16 }, (_, index) => groupTarget(index));
  const full = {
    ...multicastSource(all),
    counts: { ...multicastSource(all).counts, notPermitted: 12 },
    notPermittedAttention: false,
    localNotAllowed: [{ network: '233.252.0.0/28', port: 5520, scheme: 'udp', entries: 12 }],
  } satisfies Schemas['LiveSource'];
  await stubLive(page, (method, path) => {
    if (method !== 'GET') return undefined;
    if (path === '/sources') return [full];
    if (path === '/sources/6') return full;
    if (path.endsWith('/imports')) return [];
    if (path === '/overview') return overview({ network: network() });
    if (path === '/sources/6/net-target-proposal') return proposalOf(full);
    return undefined;
  });
  await page.goto('/admin/live/sources?open=6');
  const free = page.getByRole('button', { name: 'Diese Ziele freigeben' });
  await resetFocus(page);
  await tabTo(page, free, 80);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: NAME });
  await expectFocusOn(
    page,
    dialog.getByText(
      'Nichts vorzuschlagen: Die Quelle hat schon alle 16 Ziele. Für ein weiteres Netz entziehe zuerst ein Ziel, das du nicht brauchst.',
    ),
  );
  const why = dialog.getByRole('button', { name: /Netze und Gründe/ });
  await expect(why).toHaveAttribute('aria-expanded', 'true');
  const reasons = dialog.getByRole('region', { name: 'Nicht gedeckt' }).getByRole('listitem');
  await expect(reasons).toHaveText([
    'UDP/RTP · 233.252.0.0/28 · Port 552012 SenderGrenze von 16 Zielen je Quelle erreicht.',
  ]);
  await expect(dialog.getByRole('checkbox')).toHaveCount(0);
  await expect(dialog.getByRole('button', { name: 'Vorschlag annehmen' })).toHaveCount(0);
  // Folded by keyboard, and closed.
  await tabTo(page, why, 4);
  await page.keyboard.press('Enter');
  await expect(why).toHaveAttribute('aria-expanded', 'false');
  await tabTo(page, dialog.getByRole('button', { name: 'Schliessen' }), 6);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, free);
});

test('the dialog fits a phone, a tablet and a desktop', async ({ page }) => {
  await open(page);
  for (const size of [
    { width: 390, height: 844 },
    { width: 768, height: 1024 },
    { width: 1440, height: 900 },
  ]) {
    await page.setViewportSize(size);
    const { dialog } = await openDialog(page);
    const box = await dialog.boundingBox();
    expect(box?.width ?? Infinity).toBeLessThanOrEqual(size.width);
    expect(await dialog.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(
      true,
    );
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
  }
});
