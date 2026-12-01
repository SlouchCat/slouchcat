import type { Locator, Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { contrastsIn, PICTURES, showPicture } from './contrast';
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
  dayProgramme,
  facets,
  guidePage,
  liveRights,
  liveSession,
  MINUTE,
  programme,
  programmeDetails,
  recording,
  recordingPage,
  SESSION,
  stubViewer,
  type Call,
} from './live-stubs';

// The ways into the recordings outside their own pages (concept 28 stage 5, P15) by keyboard
// (rule 8): the button ● of the live player LS-07 with LD-04 «Jetzt aufnehmen», «Nimmt auf» and its
// menu, «Geplant» (AK-L-130 and AK-L-192 UI parts: ● only with the right «Aufnahmen», 0 elements
// without), «Aufnehmen» in the details LS-06 and in the guide LS-04 with R, where a programme
// planned already opens its recording instead of a second one (AK-L-131 UI part), «Zeit aufnehmen»
// of a channel without programme data LS-15, and the entries of the start LS-01 with their numbers
// (AK-L-186, only with the right). Against stubs of contract 1.52.0 at a fixed clock (Saturday,
// 28 November 2026, 20:41 in Zurich); P12 runs the recordings against the real server.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

type Brief = components['schemas']['LiveRecordingBrief'];
type Create = components['schemas']['LiveRecordingCreate'];

const at = (time: string) => Date.parse(`2026-11-28T${time}+01:00`);
const NOW = at('20:41:00');
const GB = 1_000_000_000;
const RUNNING = '01JD0000000000000000000I01';
const PLANNED = '01JD0000000000000000000S01';

const show = programme(1, 'Testsendung Alpha', at('20:15:00'), at('21:45:00'));
const later = programme(1, 'Testsendung Beta', at('21:45:00'), at('22:30:00'));
const one = channel(1, { hasEpg: true, now: show, next: later });
const noEpg = channel(2, { hasEpg: false });
const channels = [one, noEpg];

/** The server of one profile: its rights, what it planned and what runs. */
class Server {
  calls: Call[] = [];
  creates: Create[] = [];
  stops: string[] = [];
  rows: Brief[] = [];
  /** The programmes the profile planned (`mine` of the details). */
  planned = new Map<string, string>();
  freeBytes = 9 * GB;

  constructor(private readonly right: boolean) {}

  detail(id: string) {
    const row = this.rows.find((entry) => entry.id === id);
    return row && { ...row, gaps: [] };
  }

  async start(page: Page, counts?: components['schemas']['LiveHome']['counts']): Promise<void> {
    await liveRights(page, { tv: true, recordings: this.right });
    let tune = 0;
    this.calls = await stubViewer(page, (method, path, url, body) => {
      if (method === 'GET' && path === '/channels') return channelPage(channels, url);
      if (method === 'GET' && path === '/channels/facets') return facets(channels);
      const ch = /^\/channels\/(\d+)$/.exec(path);
      if (method === 'GET' && ch) return channels.find((entry) => entry.id === Number(ch[1]));
      const day = /^\/channels\/(\d+)\/programmes$/.exec(path);
      if (method === 'GET' && day) {
        const of = channels.find((entry) => entry.id === Number(day[1]))!;
        return dayProgramme(
          of,
          new Map([[1, [show, later]]]),
          url.searchParams.get('day') ?? '',
          at('00:00:00'),
        );
      }
      if (method === 'GET' && path === '/guide') {
        return guidePage(channels, new Map([[1, [show, later]]]), url);
      }
      if (method === 'GET' && path === '/reminders') return { items: [], total: 0, offset: 0 };
      if (method === 'GET' && path === '/home') {
        return {
          recent: [],
          favorites: [],
          epgAvailable: true,
          now: [],
          soon: [],
          genres: [],
          ...(this.right && counts && { counts }),
        } satisfies components['schemas']['LiveHome'];
      }
      if (method === 'POST' && path === '/sessions') {
        tune += 1;
        return liveSession(one, tune, { actions: { record: this.right } });
      }
      if (method === 'POST' && path === `/sessions/${SESSION}/heartbeat`) {
        return { state: 'live', expiresInSeconds: 60 };
      }
      if (method === 'DELETE' && path === `/sessions/${SESSION}`) return 204;
      if (path.startsWith('/play/')) return 404;
      const details = /^\/programmes\/(.+)$/.exec(path);
      if (method === 'GET' && details) {
        const ref = decodeURIComponent(details[1]);
        const item = [show, later].find((entry) => entry.ref === ref);
        if (!item) return undefined;
        const mine = this.planned.get(ref);
        return programmeDetails(one, item, NOW, {
          actions: {
            watch: item === show,
            remind: item !== show,
            record: this.right,
          },
          ...(mine && { mine: { recordingId: mine, recordingState: 'scheduled' } }),
        });
      }
      if (!this.right && path.startsWith('/recordings')) return undefined;
      if (method === 'GET' && path === '/recordings') return recordingPage(this.rows, url);
      if (method === 'GET' && path === '/recordings/usage') {
        return {
          quotaBytes: 20 * GB,
          ownBytes: 20 * GB - this.freeBytes,
          otherProfilesBytes: 0,
          freeBytes: this.freeBytes,
        } satisfies components['schemas']['LiveRecordingUsage'];
      }
      if (method === 'POST' && path === '/recordings/preview') {
        const ask = body as Create;
        const toEnd = ask.until === 'programme_end' || ask.kind === 'single';
        return {
          start: ask.kind === 'single' ? show.start - 2 * MINUTE : NOW,
          end: toEnd ? show.stop! + 10 * MINUTE : NOW + 4 * 60 * MINUTE,
          ...(ask.kind === 'single' && { startsNow: true }),
          warnings: [],
          defaults: { preMinutes: 2, postMinutes: 10, retentionDays: 0 },
        } satisfies components['schemas']['LiveRecordingPreview'];
      }
      if (method === 'POST' && path === '/recordings') {
        const ask = body as Create;
        this.creates.push(ask);
        const row =
          ask.kind === 'instant'
            ? recording(RUNNING, show.title, NOW, undefined, {
                kind: 'instant',
                state: 'recording',
                untilStopped: true,
                preMinutes: 0,
                postMinutes: 0,
                actions: {
                  play: true,
                  resume: false,
                  delete: false,
                  stop: true,
                  extend: true,
                  edit: false,
                  retention: true,
                },
              })
            : recording(PLANNED, show.title, show.start, show.stop, { state: 'scheduled' });
        this.rows = [...this.rows, row];
        if (ask.kind === 'single' && ask.programmeRef) this.planned.set(ask.programmeRef, row.id);
        return { recording: { ...row, gaps: [] }, warnings: [] };
      }
      const stop = /^\/recordings\/(\w+)\/stop$/.exec(path);
      if (method === 'POST' && stop) {
        this.stops.push(stop[1]);
        this.rows = this.rows.map((row) =>
          row.id === stop[1] ? { ...row, state: 'completed', end: NOW } : row,
        );
        return { ...this.detail(stop[1]) };
      }
      const one_ = /^\/recordings\/(\w+)$/.exec(path);
      if (method === 'GET' && one_) return this.detail(one_[1]);
      return undefined;
    });
  }
}

/** Presses ↓ in an open menu until `item` has the focus. */
async function arrowTo(page: Page, item: Locator, max = 6): Promise<void> {
  for (let i = 0; i < max; i += 1) {
    if (await item.evaluate((element) => element === document.activeElement)) return;
    await page.keyboard.press('ArrowDown');
  }
  await expect(item).toBeFocused();
}

test('LS-07: ● records now (LD-04, R), «Nimmt auf» with its menu stops it (LD-06) @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(true);
  await server.start(page);
  await page.goto('/live/watch/1');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  const record = page.getByRole('toolbar').getByRole('button', { name: 'Aufnehmen', exact: true });
  await expect(record).toBeVisible();

  // R opens «Jetzt aufnehmen»: until the programme ends with the post-roll, or until stopped.
  await page.keyboard.press('r');
  const dialog = page.getByRole('dialog', { name: 'Jetzt aufnehmen' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText('Testkanal 1 · Testsendung Alpha (bis 21:45)')).toBeVisible();
  const howLong = dialog.getByRole('radiogroup', { name: 'Wie lange' });
  await expect(
    howLong.getByRole('radio', { name: 'Bis Sendungsende (21:45, mit Nachlauf bis 21:55)' }),
  ).toBeChecked();
  await expect(howLong.getByRole('radio')).toHaveCount(2);
  await expect(dialog.getByText(/beginnt jetzt \(20:41\), nicht am Anfang/)).toBeVisible();
  await tabTo(page, howLong.getByRole('radio', { checked: true }));
  await page.keyboard.press('ArrowDown');
  await expect(
    howLong.getByRole('radio', { name: 'Bis ich stoppe (höchstens 4 Stunden)' }),
  ).toBeChecked();
  await tabTo(page, dialog.getByRole('button', { name: 'Aufnehmen' }));
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  expect(server.creates).toEqual([{ kind: 'instant', channelId: 1, until: 'until_stopped' }]);
  await expect(page.getByText('Aufnahme läuft, bis du sie beendest.')).toBeVisible();

  // The button says it records, its menu stops it.
  const running = page.getByRole('button', { name: /^Nimmt auf · 0:00, Menü der Aufnahme$/ });
  await expect(running).toBeVisible();
  await expect(page.locator('[data-record="running"]')).toContainText('Nimmt auf · 0:00');
  await resetFocus(page);
  await tabTo(page, running);
  await page.keyboard.press('Enter');
  const menu = page.getByRole('menu');
  await expect(menu).toBeVisible();
  await expect(
    menu.getByRole('menuitemradio', { name: 'Bis Sendungsende verlängern' }),
  ).toBeVisible();
  await expect(menu.getByRole('menuitemradio', { name: 'Zu meinen Aufnahmen' })).toBeVisible();
  // The menu takes the focus on its first item; ↓ walks down.
  await expect(menu.getByRole('menuitemradio').first()).toBeFocused();
  const stopItem = menu.getByRole('menuitemradio', { name: 'Aufnahme beenden' });
  await arrowTo(page, stopItem);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  // «Aufnahme beenden» asks as in the TV app (review R3): keep recording, stop and keep it, or
  // delete it as well; the focus on «Weiter aufnehmen», the main button «Nur stoppen, behalten».
  const stopDialog = page.getByRole('dialog', { name: 'Aufnahme beenden' });
  await expect(stopDialog).toBeVisible();
  await expect(
    stopDialog.getByText('«Testsendung Alpha» läuft noch. Beenden, behalten oder auch löschen?'),
  ).toBeVisible();
  await expect(stopDialog.getByRole('button')).toHaveText([
    'Weiter aufnehmen',
    'Stoppen und löschen',
    'Nur stoppen, behalten',
  ]);
  await expectFocusOn(page, stopDialog.getByRole('button', { name: 'Weiter aufnehmen' }));
  await tabTo(page, stopDialog.getByRole('button', { name: 'Nur stoppen, behalten' }));
  await page.keyboard.press('Enter');
  await expect(stopDialog).toHaveCount(0);
  expect(server.stops).toEqual([RUNNING]);
  await expect(record).toBeVisible();
  await expectNoFocusTrap(page);
});

test('LS-07 without «Aufnahmen»: no ●, R does nothing, the help names no R (AK-L-192)', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(false);
  await server.start(page);
  await page.goto('/live/watch/1');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  await expect(page.locator('[data-record]')).toHaveCount(0);
  await page.keyboard.press('r');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await page.keyboard.press('?');
  const help = page.getByRole('region', { name: 'Tasten im Live-Player' });
  await expect(help).toBeVisible();
  await expect(help.getByText('Aufnehmen', { exact: true })).toHaveCount(0);
  expect(server.calls.some((call) => call.url.startsWith('/recordings'))).toBe(false);
});

test('LS-07: a full quota answers LD-04 with the notice, a planned programme shows «Geplant» @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(true);
  server.freeBytes = 0;
  await server.start(page);
  await page.goto('/live/watch/1');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  await page.keyboard.press('r');
  const dialog = page.getByRole('dialog', { name: 'Jetzt aufnehmen' });
  await expect(
    dialog.getByText(
      'Im Speicher deines Kontos ist kein Platz frei (20 GB von 20 GB). Lösche Aufnahmen, um aufzunehmen.',
    ),
  ).toBeVisible();
  await expect(dialog.getByRole('radio')).toHaveCount(0);
  await expect(dialog.getByRole('link', { name: 'Meine Aufnahmen' })).toBeVisible();
  await expectFocusOn(page, dialog.getByRole('button', { name: 'Schliessen' }));
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  expect(server.creates).toEqual([]);
});

test('LS-07: the programme planned already shows «Geplant» and opens LD-01 to change it @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(true);
  server.rows = [
    recording(PLANNED, show.title, show.start, show.stop, {
      state: 'scheduled',
      actions: {
        play: false,
        resume: false,
        delete: true,
        stop: false,
        extend: false,
        edit: false,
        retention: true,
      },
    }),
  ];
  server.planned.set(show.ref, PLANNED);
  await server.start(page);
  await page.goto('/live/watch/1');
  const planned = page.getByRole('button', { name: 'Geplant: Aufnahme ändern' });
  await expect(planned).toBeVisible();
  await resetFocus(page);
  await tabTo(page, planned);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Aufnahme ändern' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, planned);
});

test('LS-06: «Aufnehmen» plans the programme (LD-01), then it is «Aufnahme geplant» @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(true);
  await server.start(page);
  await page.goto(`/live/programs/${encodeURIComponent(show.ref)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Testsendung Alpha' })).toBeVisible();
  const record = page.getByRole('button', { name: 'Aufnehmen', exact: true });
  await resetFocus(page);
  await tabTo(page, record);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Aufnahme planen' });
  await expect(dialog).toBeVisible();
  // The programme runs: it records from now (LD-01).
  await tabTo(page, dialog.getByRole('button', { name: 'Ab jetzt aufnehmen' }));
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  expect(server.creates).toEqual([{ kind: 'single', programmeRef: show.ref }]);
  const planned = page.getByRole('button', { name: 'Aufnahme geplant, ändern' });
  await expect(planned).toBeVisible();
  await expect(record).toHaveCount(0);
  await expectNoFocusTrap(page);
});

test('LS-06 and LS-01 without «Aufnahmen»: no «Aufnehmen», no entries of the recordings (AK-L-186)', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(false);
  await server.start(page, { recordingsRunning: 1, scheduled: 5, warnings: 2 });
  await page.goto(`/live/programs/${encodeURIComponent(show.ref)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Testsendung Alpha' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aufnehmen', exact: true })).toHaveCount(0);
  await page.goto('/live');
  await expect(page.getByRole('heading', { level: 1, name: 'Live-TV' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Programm', exact: true }).last()).toBeVisible();
  await expect(page.getByRole('link', { name: 'Meine Aufnahmen' })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Geplant' })).toHaveCount(0);
  await expect(page.getByText(/brauchen deine Aufmerksamkeit/)).toHaveCount(0);
});

test('LS-01: the entries «Meine Aufnahmen · 1 läuft», «Geplant · 5» and the warnings @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(true);
  await server.start(page, { recordingsRunning: 1, scheduled: 5, warnings: 2 });
  await page.goto('/live');
  await expect(page.getByRole('heading', { level: 1, name: 'Live-TV' })).toBeVisible();
  const notice = page.getByText('2 geplante Aufnahmen brauchen deine Aufmerksamkeit');
  await expect(notice).toBeVisible();
  const mine = page.getByRole('link', { name: 'Meine Aufnahmen' });
  await expect(mine).toHaveAccessibleDescription('1 läuft');
  await expect(page.getByRole('link', { name: 'Geplant' })).toHaveAccessibleDescription(
    '5 Termine',
  );
  await resetFocus(page);
  await tabTo(page, page.getByRole('link', { name: 'Konflikte und Warnungen' }), 60);
  await tabTo(page, mine, 80);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/recordings$/);
});

test('LS-04: R plans the focused programme, R on a planned one opens it «schon geplant» @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(true);
  await server.start(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/live/guide');
  const grid = page.getByRole('grid', { name: 'Programm' });
  await expect(grid).toBeVisible();
  await expect(
    page.getByText(/· R aufnehmen · E erinnern ·/, { exact: false }).first(),
  ).toBeVisible();
  const cell = grid.getByRole('gridcell', { name: /^1 Testkanal 1, Testsendung Alpha, 20:15/ });
  await resetFocus(page);
  await tabTo(page, cell, 70);
  await page.keyboard.press('r');
  const plan = page.getByRole('dialog', { name: 'Aufnahme planen' });
  await expect(plan).toBeVisible();
  await tabTo(page, plan.getByRole('button', { name: 'Ab jetzt aufnehmen' }));
  await page.keyboard.press('Enter');
  await expect(plan).toHaveCount(0);
  expect(server.creates).toHaveLength(1);
  await expectFocusOn(page, cell);

  // Again: the programme is planned, R opens that recording to change it; nothing new.
  await page.keyboard.press('r');
  const change = page.getByRole('dialog', { name: 'Aufnahme ändern' });
  await expect(change).toBeVisible();
  await expect(page.getByText('«Testsendung Alpha» ist schon geplant.')).toBeAttached();
  await page.keyboard.press('Escape');
  await expect(change).toHaveCount(0);
  expect(server.creates).toHaveLength(1);

  // The context menu of the cell has «Aufnehmen» too.
  await expectFocusOn(page, cell);
  await page.keyboard.press('Shift+F10');
  const menu = page.getByRole('menu', { name: /Aktionen für Testsendung Alpha/ });
  await expect(menu.getByRole('menuitem', { name: 'Aufnehmen' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expectFocusOn(page, cell);
});

test('LS-15: a channel without programme data offers «Zeit aufnehmen» (LD-03 with the channel) @keyboard', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  const server = new Server(true);
  await server.start(page);
  await page.goto('/live/guide/channel/2');
  await expect(page.getByText('Für diesen Sender gibt es keine Programmdaten.')).toBeVisible();
  const time = page.getByRole('button', { name: 'Zeit aufnehmen' });
  await resetFocus(page);
  await tabTo(page, time, 70);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Manuelle Aufnahme' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('combobox', { name: 'Sender', exact: true })).toHaveValue('2');
  await expect(dialog.getByRole('textbox', { name: 'Name' })).toHaveValue(
    'Testkanal 2, Sa., 28.11., 20:45',
  );
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expectFocusOn(page, time);

  // A stretch without data still to come on a channel with data has its own «Zeit aufnehmen».
  await page.goto('/live/guide/channel/1');
  await expect(page.getByRole('button', { name: 'Zeit aufnehmen, 22:30–00:00' })).toBeVisible();
  expect(server.creates).toEqual([]);
});

test('LS-07: a replaced PIN ends the choice of the profile: the player leads to the picker (AK-L-366)', async ({
  page,
}) => {
  await page.clock.setFixedTime(NOW);
  await liveRights(page, { tv: true, recordings: true });
  await stubViewer(page, async (method, path, _url, _body, route) => {
    if (method === 'GET' && path === '/channels') return channelPage(channels, _url);
    if (method === 'POST' && path === '/sessions') {
      // The primary profile replaced the PIN: the server knows no chosen profile any more.
      await route.fulfill({
        status: 403,
        contentType: 'application/problem+json',
        json: { type: 'about:blank', title: 'profile', status: 403, code: 'profile_required' },
      });
      return 'handled';
    }
    return undefined;
  });
  await page.goto('/live/watch/1');
  await expect(page).toHaveURL(/\/profiles$/);
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
});

// ---- Corrections after the design review of stage 5 (review-5-design-web) --------------------

for (const [width, height] of [
  [1440, 900],
  [768, 1024],
  [390, 844],
] as const) {
  test(`LS-07 ● on its own ground with its word over every picture, ≥ 4.5:1 (H1, M6, ${width} px)`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height });
    await page.clock.setFixedTime(NOW);
    const server = new Server(true);
    await server.start(page);
    await page.goto('/live/watch/1');
    const record = page
      .getByRole('toolbar')
      .getByRole('button', { name: 'Aufnehmen', exact: true });
    await expect(record).toBeVisible();
    // The word stands beside the dot at every width (14 6.12), not a square of the dot alone.
    await expect(page.locator('[data-record="off"]')).toContainText('Aufnehmen');
    expect((await record.boundingBox())!.width).toBeGreaterThan(90);
    const measure = async (state: string) => {
      for (const picture of Object.keys(PICTURES) as (keyof typeof PICTURES)[]) {
        await showPicture(page, picture);
        await page.mouse.move(width / 2, height / 2);
        const measured = await contrastsIn(page, `[data-record="${state}"]`, []);
        expect(measured.length, `${state} ${picture}`).toBeGreaterThan(0);
        expect(
          measured.filter(({ kind, ratio }) => ratio < (kind === 'text' ? 4.5 : 3)),
          `${state} ${picture}`,
        ).toEqual([]);
      }
    };
    await measure('off');
    // «Nimmt auf» filled in the colour of a recording, the text dark on it (14 4.10, 6.12).
    await page.keyboard.press('r');
    const dialog = page.getByRole('dialog', { name: 'Jetzt aufnehmen' });
    await dialog.getByRole('button', { name: 'Aufnehmen' }).click();
    await expect(dialog).toHaveCount(0);
    const running = page.locator('[data-record="running"] button');
    await expect(running).toHaveCSS('background-color', 'rgb(255, 90, 82)');
    await expect(running).toHaveCSS('color', 'rgb(22, 8, 10)');
    await measure('running');
  });
}
