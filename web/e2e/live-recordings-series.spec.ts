import type { Locator, Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import {
  channel,
  channelPage,
  facets,
  guidePage,
  liveRights,
  liveRule,
  MINUTE,
  programme,
  programmeDetails,
  recording,
  recordingPage,
  stubViewer,
  type Call,
} from './live-stubs';

// The ways into the series and the recordings of the rules (concept 28, stage 6, P10) by keyboard
// (rule 8: Tab, arrows, Enter, Escape, Back, visible focus, no focus trap): LS-06 «Serie
// aufnehmen» only where the server offers it (`actions.recordSeries`, AK-L-192) and «Serie
// geplant» for the own rule (`mine.ruleId`), the link of LD-01 to LD-02 in its two wordings (Z-27),
// «Serie aufnehmen» in the context menu of the guide, LS-08 with the stacks of the series and the
// episodes of one in `?series=` (AK-L-139 UI part), LS-09 with «Herkunft» (the link to LS-11 or the
// text of an ended rule) and «Behalte die letzten N», and LD-11 «Diese Folge immer behalten»
// (AK-L-143 UI part). Against stubs of contract 1.53.0 at a fixed clock (Saturday, 28 November
// 2026, 20:41 in Zurich).

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

type Brief = components['schemas']['LiveRecordingBrief'];
type RuleCreate = components['schemas']['LiveRuleCreate'];

const at = (time: string) => Date.parse(`2026-11-28T${time}+01:00`);
const NOW = at('20:41:00');
const GB = 1_000_000_000;

const BETA = '01JD0000000000000000000S01';
const GAMMA = '01JD0000000000000000000S02';
const DELTA = '01JD0000000000000000000S03';
const EP1 = '01JD0000000000000000000E01';
const EP2 = '01JD0000000000000000000E02';
const EP3 = '01JD0000000000000000000E03';
const SOLO = '01JD0000000000000000000E04';
const ENDED = '01JD0000000000000000000E05';
const SINGLE = '01JD0000000000000000000E06';

/** Runs now, without an episode mark: no «Serie aufnehmen» (E-28-52 (a), Z-19). */
const alpha = programme(1, 'Testsendung Alpha', at('20:15:00'), at('21:45:00'));
/** Next, with an episode mark: the server offers «Serie aufnehmen». */
const beta = programme(1, 'Testserie Beta', at('21:45:00'), at('22:30:00'));
/** Later, planned by the own series «Testserie Gamma». */
const gamma = programme(1, 'Testserie Gamma', at('22:30:00'), at('23:15:00'));
const one = channel(1, { hasEpg: true, now: alpha, next: beta });
const channels = [one];
const schedule = new Map([[1, [alpha, beta, gamma]]]);

const OWN_ACTIONS: Brief['actions'] = {
  play: true,
  resume: false,
  delete: true,
  stop: false,
  extend: false,
  edit: false,
  retention: true,
};

/** An episode of «Testserie Beta» (behalte 10), `days` days ago at 21:45. */
const episode = (id: string, days: number, subtitle: string) =>
  recording(
    id,
    'Testserie Beta',
    at('21:45:00') - days * 24 * 60 * MINUTE,
    at('22:30:00') - days * 24 * 60 * MINUTE,
    {
      kind: 'rule',
      ruleId: BETA,
      ruleKind: 'series',
      ruleName: 'Testserie Beta',
      episodeReliable: true,
      subtitle,
      bytes: 2 * GB,
      actions: OWN_ACTIONS,
      retention: { mode: 'keep_last', keepLast: 10 },
    },
  );

function library(): Brief[] {
  return [
    episode(EP1, 1, 'Folge Eins'),
    recording(
      SINGLE,
      'Testsendung Epsilon',
      at('18:00:00') - 2 * 24 * 60 * MINUTE,
      at('19:00:00') - 2 * 24 * 60 * MINUTE,
      {
        actions: OWN_ACTIONS,
      },
    ),
    episode(EP2, 8, 'Folge Zwei'),
    recording(
      SOLO,
      'Testserie Delta',
      at('19:00:00') - 9 * 24 * 60 * MINUTE,
      at('19:30:00') - 9 * 24 * 60 * MINUTE,
      {
        kind: 'rule',
        ruleId: DELTA,
        ruleKind: 'recurring',
        ruleName: 'Testserie Delta',
        actions: OWN_ACTIONS,
      },
    ),
    episode(EP3, 15, 'Folge Drei'),
    recording(
      ENDED,
      'Testserie Omega',
      at('17:00:00') - 20 * 24 * 60 * MINUTE,
      at('18:00:00') - 20 * 24 * 60 * MINUTE,
      {
        kind: 'rule',
        ruleKind: 'series',
        actions: OWN_ACTIONS,
      },
    ),
  ];
}

const SERIES: components['schemas']['LiveRecordingSeries'][] = [
  { ruleId: DELTA, title: 'Testserie Delta', count: 1 },
  // What the server counts for the whole rule (also recordings this page does not load): 12.4 GB
  // where the three loaded episodes have 6, the newest on «Testkanal 2», two never watched, one
  // with gaps (contract 1.53.0, 14 3.8).
  {
    ruleId: BETA,
    title: 'Testserie Beta',
    count: 3,
    bytes: 12_400_000_000,
    latestStart: at('21:45:00') - 24 * 60 * MINUTE,
    newCount: 2,
    incompleteCount: 1,
    keepLast: 10,
    channelId: 2,
    channelName: 'Testkanal 2',
    channelNumber: 2,
    channelLogo: { url: '/api/v1/live/images/channel/2/w256?v=0a1b2c3d', hash: '0a1b2c3d' },
  },
];

/** The server of one profile with the right «Aufnahmen» (or without it). */
class Server {
  calls: Call[] = [];
  rules: RuleCreate[] = [];
  patches: unknown[] = [];

  constructor(private readonly right = true) {}

  async start(page: Page): Promise<void> {
    await liveRights(page, { tv: true, recordings: this.right });
    const rows = library();
    this.calls = await stubViewer(page, (method, path, url, body, route) => {
      if (method === 'GET' && path === '/channels') return channelPage(channels, url);
      if (method === 'GET' && path === '/channels/facets') return facets(channels);
      if (method === 'GET' && path === '/guide') return guidePage(channels, schedule, url);
      if (method === 'GET' && path === '/reminders') return { items: [], total: 0, offset: 0 };
      if (method === 'GET' && path === '/home') return { recent: [], favorites: [] };
      if (method === 'GET' && path === '/warnings') return { items: [], total: 0 };
      const details = /^\/programmes\/(.+)$/.exec(path);
      if (method === 'GET' && details) {
        const item = [alpha, beta, gamma].find(
          (entry) => entry.ref === decodeURIComponent(details[1]),
        );
        if (!item) return undefined;
        return programmeDetails(one, item, NOW, {
          actions: {
            watch: item === alpha,
            remind: item !== alpha,
            record: this.right,
            // A stale «true» without the right: the page still shows nothing (AK-L-192).
            recordSeries: item !== alpha,
          },
          ...(item === gamma && this.right && { mine: { ruleId: GAMMA } }),
        });
      }
      if (!this.right && (path.startsWith('/recordings') || path.startsWith('/rules'))) {
        return undefined;
      }
      if (method === 'GET' && path === '/recordings') return recordingPage(rows, url, SERIES);
      if (method === 'GET' && path === '/recordings/usage') {
        return { quotaBytes: 20 * GB, ownBytes: 9 * GB, otherProfilesBytes: 0, freeBytes: 11 * GB };
      }
      if (method === 'POST' && path === '/recordings/preview') {
        return {
          start: alpha.start - 2 * MINUTE,
          end: alpha.stop! + 10 * MINUTE,
          warnings: [],
          defaults: { preMinutes: 2, postMinutes: 10, retentionDays: 0 },
        } satisfies components['schemas']['LiveRecordingPreview'];
      }
      if (method === 'POST' && path === '/rules/preview') {
        return {
          upcoming: [
            {
              start: beta.start,
              end: beta.stop!,
              channelId: 1,
              channelName: 'Testkanal 1',
              title: 'Testserie Beta',
              expectedBytes: 2 * GB,
            },
          ],
          skipped: [],
          channels: [{ id: 1, name: 'Testkanal 1' }],
          episodesDetectable: true,
          firstRunDetectable: false,
          limitReached: false,
          warnings: [],
        } satisfies components['schemas']['LiveRulePreview'];
      }
      if (method === 'POST' && path === '/rules') {
        this.rules.push(body as RuleCreate);
        void route.fulfill({ status: 201, json: liveRule(BETA, 'Testserie Beta') });
        return 'handled';
      }
      if (method === 'GET' && path === `/rules/${GAMMA}`) {
        return liveRule(GAMMA, 'Testserie Gamma', { keepLast: 5, upcoming: [], skipped: [] });
      }
      if (method === 'GET' && path === '/rules') {
        return { items: [], total: 0, offset: 0 };
      }
      const oneRow = /^\/recordings\/(\w+)$/.exec(path);
      if (oneRow) {
        const row = rows.find((entry) => entry.id === oneRow[1]);
        if (!row) return undefined;
        if (method === 'PATCH') {
          this.patches.push(body);
          return { ...row, gaps: [] };
        }
        if (method === 'GET') return { ...row, gaps: [] };
      }
      return undefined;
    });
  }
}

/** Presses ↓ in an open menu until `item` has the focus. */
async function arrowTo(page: Page, item: Locator, max = 8): Promise<void> {
  for (let i = 0; i < max; i += 1) {
    if (await item.evaluate((element) => element === document.activeElement)) return;
    await page.keyboard.press('ArrowDown');
  }
  await expect(item).toBeFocused();
}

test('LS-06: «Serie aufnehmen» only where the server offers it, «Serie geplant» changes the own series @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server();
  await server.start(page);

  // A programme without an episode mark: no «Serie aufnehmen» (AK-L-192, Z-19).
  await page.goto(`/live/programs/${encodeURIComponent(alpha.ref)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Testsendung Alpha' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aufnehmen', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Serie aufnehmen' })).toHaveCount(0);

  // With the mark: Tab reaches it, Enter opens LD-02 from this programme; Escape goes back.
  await page.goto(`/live/programs/${encodeURIComponent(beta.ref)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Testserie Beta' })).toBeVisible();
  const record = page.getByRole('button', { name: 'Serie aufnehmen' });
  await resetFocus(page);
  await tabTo(page, record);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Serie aufnehmen' });
  await expect(dialog).toBeVisible();
  await expect(
    dialog.getByText('Slouchcat nimmt jede Sendung mit dem Titel «Testserie Beta» auf.'),
  ).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, record);
  // Planned once more: the series is created from this programme.
  await page.keyboard.press('Enter');
  await tabTo(page, dialog.getByRole('button', { name: 'Serie aufnehmen' }), 60);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  expect(server.rules).toHaveLength(1);
  expect(server.rules[0]).toMatchObject({ kind: 'series', programmeRef: beta.ref });

  // The own series of a programme: «Serie geplant» opens LD-02 to change that rule.
  await page.goto(`/live/programs/${encodeURIComponent(gamma.ref)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Testserie Gamma' })).toBeVisible();
  const planned = page.getByRole('button', { name: 'Serie geplant, ändern' });
  await expect(page.getByRole('button', { name: 'Serie aufnehmen' })).toHaveCount(0);
  await resetFocus(page);
  await tabTo(page, planned);
  await page.keyboard.press('Enter');
  const change = page.getByRole('dialog', { name: 'Serienaufnahme ändern' });
  await expect(change).toBeVisible();
  await expect(change.getByLabel('Behalten')).toHaveValue('5');
  await page.keyboard.press('Escape');
  await expect(change).toHaveCount(0);
  await expectFocusOn(page, planned);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-06 without «Aufnahmen»: no «Serie aufnehmen» even if the details offer it (AK-L-192)', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(false);
  await server.start(page);
  await page.goto(`/live/programs/${encodeURIComponent(beta.ref)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Testserie Beta' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Serie aufnehmen' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /Serie geplant/ })).toHaveCount(0);
});

test('LD-01: «Stattdessen …» opens LD-02 in the wording of the programme (Z-27) @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server();
  await server.start(page);

  // Without an episode mark: «Stattdessen jede Ausstrahlung dieses Titels aufnehmen».
  await page.goto(`/live/programs/${encodeURIComponent(alpha.ref)}`);
  const record = page.getByRole('button', { name: 'Aufnehmen', exact: true });
  await resetFocus(page);
  await tabTo(page, record);
  await page.keyboard.press('Enter');
  const plan = page.getByRole('dialog', { name: 'Aufnahme planen' });
  await expect(plan).toBeVisible();
  await expect(plan.getByRole('button', { name: 'Stattdessen die Serie aufnehmen' })).toHaveCount(
    0,
  );
  const every = plan.getByRole('button', {
    name: 'Stattdessen jede Ausstrahlung dieses Titels aufnehmen',
  });
  await tabTo(page, every, 60);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(plan).toHaveCount(0);
  const series = page.getByRole('dialog', { name: 'Serie aufnehmen' });
  await expect(series).toBeVisible();
  await expect(
    series.getByText('Slouchcat nimmt jede Sendung mit dem Titel «Testsendung Alpha» auf.'),
  ).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(series).toHaveCount(0);

  // With the mark: «Stattdessen die Serie aufnehmen».
  await page.goto(`/live/programs/${encodeURIComponent(beta.ref)}`);
  await resetFocus(page);
  await tabTo(page, page.getByRole('button', { name: 'Aufnehmen', exact: true }));
  await page.keyboard.press('Enter');
  await expect(plan).toBeVisible();
  const instead = plan.getByRole('button', { name: 'Stattdessen die Serie aufnehmen' });
  // A way to another dialog, written as a link (design review N8).
  expect(
    await instead.evaluate((element) => getComputedStyle(element).textDecorationLine),
  ).toContain('underline');
  await expect(instead).toBeVisible();
  await expect(
    plan.getByRole('button', { name: 'Stattdessen jede Ausstrahlung dieses Titels aufnehmen' }),
  ).toHaveCount(0);
  await tabTo(page, instead, 60);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('dialog', { name: 'Serie aufnehmen' })).toBeVisible();
  await page.keyboard.press('Escape');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-04: the context menu of a cell offers «Serie aufnehmen» only where the server does @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server();
  await server.start(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/live/guide');
  const grid = page.getByRole('grid', { name: 'Programm' });
  await expect(grid).toBeVisible();
  const alphaCell = grid.getByRole('gridcell', {
    name: /^1 Testkanal 1, Testsendung Alpha, 20:15/,
  });
  const betaCell = grid.getByRole('gridcell', { name: /^1 Testkanal 1, Testserie Beta, 21:45/ });
  await resetFocus(page);
  await tabTo(page, alphaCell, 70);

  // Without an episode mark: the menu has «Aufnehmen», no «Serie aufnehmen».
  await page.keyboard.press('Shift+F10');
  const alphaMenu = page.getByRole('menu', { name: /Aktionen für Testsendung Alpha/ });
  await expect(alphaMenu.getByRole('menuitem', { name: 'Aufnehmen' })).toBeVisible();
  await expect
    .poll(() => server.calls.some((call) => call.url.startsWith('/programmes/')))
    .toBe(true);
  await expect(alphaMenu.getByRole('menuitem', { name: 'Serie aufnehmen' })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expectFocusOn(page, alphaCell);

  // With the mark: «Serie aufnehmen» opens LD-02; Escape gives the focus back to the cell.
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, betaCell);
  await page.keyboard.press('Shift+F10');
  const betaMenu = page.getByRole('menu', { name: /Aktionen für Testserie Beta/ });
  const item = betaMenu.getByRole('menuitem', { name: 'Serie aufnehmen' });
  await expect(item).toBeVisible();
  await arrowTo(page, item);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Serie aufnehmen' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, betaCell);
});

test('LS-08: a series is one stack, Enter opens its episodes in `?series=`, Back returns (AK-L-139) @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server();
  await server.start(page);
  await page.goto('/live/recordings');
  await expect(page.getByRole('heading', { level: 1, name: 'Meine Aufnahmen' })).toBeVisible();

  // The three episodes of «Testserie Beta» are one stack; a rule with one recording and a single
  // recording stay cards of their own.
  const stack = page.getByRole('link', { name: /Testserie Beta · 3 Folgen/ });
  await expect(stack).toBeVisible();
  await expect(stack).toContainText('Behalte die letzten 10 Folgen');
  // A stack looks like its neighbours (design review M1, 14 3.8): the logo of the channel of the
  // newest recording without a picture, the size of the series and its newest date as the server
  // counts them, the chips «Serie», «2 neu», «Unvollständig» and the title in the weight of the
  // others.
  await expect(stack).toContainText(/Serienaufnahme · 12\.4\s*GB/);
  await expect(stack).toContainText('letzte Fr., 27.11.');
  await expect(stack.getByText('Serie', { exact: true })).toBeVisible();
  await expect(stack.getByText('2 neu', { exact: true })).toBeVisible();
  await expect(stack.getByText('Unvollständig', { exact: true })).toBeVisible();
  await expect(stack).toContainText('2 Testkanal 2');
  // The edge of a stack behind its picture (mockup vbr-stk).
  expect(
    await stack.evaluate((element) => getComputedStyle(element.closest('li')!, '::before').content),
  ).not.toBe('none');
  // Its logo as the channel has it (`channelLogo` with a hash).
  // The stub answers the picture with 404, so the card falls back to the initials afterwards;
  // what counts is that it asked for the logo of the newest recording's channel.
  await expect
    .poll(() => server.calls.some((call) => call.url.startsWith('/images/channel/2/w256')))
    .toBe(true);
  const weight = (link: RegExp, title: string) =>
    page
      .getByRole('link', { name: link })
      .getByText(title, { exact: true })
      .evaluate((element) => getComputedStyle(element).fontWeight);
  expect(await weight(/Testserie Beta · 3 Folgen/, 'Testserie Beta · 3 Folgen')).toBe(
    await weight(/Testsendung Epsilon/, 'Testsendung Epsilon'),
  );
  await expect(page.getByText(/Folge (Eins|Zwei|Drei)/)).toHaveCount(0);
  await expect(page.getByRole('link', { name: /Testserie Delta/ })).toBeVisible();
  const single = page.getByRole('link', { name: /Testsendung Epsilon/ });
  await expect(single).toBeVisible();

  // The grid is one group: the arrows move between the stack and the cards.
  await resetFocus(page);
  await tabTo(page, stack, 60);
  await expectVisibleFocus(page);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, single);
  await page.keyboard.press('ArrowLeft');
  await expectFocusOn(page, stack);
  await page.keyboard.press('Enter');

  await expect(page).toHaveURL(`/live/recordings?series=${BETA}`);
  await expect(
    page.getByRole('heading', { level: 2, name: 'Testserie Beta · 3 Folgen' }),
  ).toBeVisible();
  await expect(page.getByText('Behalte die letzten 10 Folgen').first()).toBeVisible();
  for (const name of ['Folge Eins', 'Folge Zwei', 'Folge Drei']) {
    await expect(page.getByRole('link', { name: new RegExp(name) })).toBeVisible();
  }
  // The episodes of a stack name the episode, not the series again before it: on a phone the
  // title is not cut (re-check 3).
  await page.setViewportSize({ width: 390, height: 844 });
  const first = page.getByRole('link', { name: /Folge Eins/ }).getByText('Folge Eins', {
    exact: true,
  });
  await expect(first).toBeVisible();
  expect(await first.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
  await expect(page.getByText(/Testserie Beta · «Folge/)).toHaveCount(0);
  await page.setViewportSize({ width: 1280, height: 720 });
  await expect(page.getByRole('link', { name: /Testsendung Epsilon/ })).toHaveCount(0);
  expect(server.calls.some((call) => call.url.includes(`ruleId=${BETA}`))).toBe(true);

  // «Alle Aufnahmen» leads back; Back of the browser returns to the episodes and again.
  const all = page.getByRole('link', { name: 'Alle Aufnahmen' });
  await resetFocus(page);
  await tabTo(page, all, 40);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL('/live/recordings');
  await expect(stack).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(`/live/recordings?series=${BETA}`);
  await page.goBack();
  await expect(page).toHaveURL('/live/recordings');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('LS-09: «Herkunft» links to LS-11, an ended rule says so; LD-11 «Diese Folge immer behalten» (AK-L-143) @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server();
  await server.start(page);

  // An ended rule: the text of the kind, no link.
  await page.goto(`/live/recordings/${ENDED}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Testserie Omega' })).toBeVisible();
  await expect(page.getByText('Aus einer beendeten Serienaufnahme')).toBeVisible();
  await expect(page.getByRole('link', { name: /Serienaufnahme/ })).toHaveCount(0);

  // An episode of a series that runs: «Behalte die letzten 10 Folgen» and the way to LS-11.
  await page.goto(`/live/recordings/${EP1}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Testserie Beta' })).toBeVisible();
  await expect(page.getByText('Behalte die letzten 10 Folgen')).toBeVisible();

  // LD-11: the switch keeps this episode out of the N; while it is on, the days do not apply.
  const keep = page.getByRole('button', { name: 'Aufbewahrung', exact: true });
  await resetFocus(page);
  await tabTo(page, keep);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Aufbewahrung ändern' });
  await expect(dialog).toBeVisible();
  const always = dialog.getByRole('switch', {
    name: 'Diese Folge immer behalten (zählt nicht zu den 10)',
  });
  await expect(always).not.toBeChecked();
  await tabTo(page, always, 20);
  await expectVisibleFocus(page);
  await page.keyboard.press('Space');
  await expect(always).toBeChecked();
  await expect(dialog.getByRole('radio', { name: '30 Tage' })).toBeDisabled();
  // The locked days say why (all apps use the same sentence).
  await expect(dialog.getByRole('radiogroup', { name: 'Aufbewahren' })).toHaveAccessibleDescription(
    'Ruht, solange diese Folge immer behalten wird.',
  );
  await tabTo(page, dialog.getByRole('button', { name: 'Speichern' }), 20);
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  expect(server.patches).toEqual([{ retentionDays: 0, rev: 1, keep: true }]);

  const origin = page.getByRole('link', { name: 'Serienaufnahme «Testserie Beta»' });
  await tabTo(page, origin, 40);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL('/live/scheduled?tab=series');
  await page.goBack();
  await expect(page).toHaveURL(`/live/recordings/${EP1}`);
  await resetFocus(page);
  await expectNoFocusTrap(page);
});
