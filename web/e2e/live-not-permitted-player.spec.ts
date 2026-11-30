import type { Page } from '@playwright/test';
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
  liveRight,
  liveSession,
  MINUTE,
  programme,
  reminderPage,
  SESSION,
  stubViewer,
  type Schedule,
  type StubChannel,
} from './live-stubs';

// The player and channels that are not allowed yet (contract 1.50.0, LS-07, 14 sections 4.8 and
// 4.9): the channel list and the guide over the picture show the chosen channel as the session
// knows it, not as a list read before; beside an error no channel «läuft»; beside the lock nothing
// is «LIVE»; and the running cell of such a channel, which looks like a coming one, says that Enter
// switches. Rule 8. Against typed stubs at a fixed clock.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

const NOW = new Date('2026-11-28T20:41:00+01:00').getTime();
const MIDNIGHT = new Date('2026-11-28T00:00:00+01:00').getTime();
const at = (hours: number, minutes = 0) => MIDNIGHT + (hours * 60 + minutes) * MINUTE;

const STATUS = 'Noch nicht freigegeben';

type Schemas = components['schemas'];

interface Server {
  /** What the lists and the guide read. */
  listed: StubChannel[];
  /** The answer of a tune of a channel. */
  tuned: (id: number) => Record<string, unknown>;
  /** The first session is answered only then. */
  hold?: Promise<unknown>;
}

async function watch(page: Page, id: number, server: Server) {
  await page.clock.setFixedTime(NOW);
  await liveRight(page, true, server.listed.length);
  const schedule: Schedule = new Map(
    server.listed.map((entry) => [
      entry.id,
      [
        programme(entry.id, `Testshow ${entry.id}`, at(20, 10), at(22)),
        programme(entry.id, `Testfilm ${entry.id}`, at(22), at(23, 30)),
      ],
    ]),
  );
  const calls = await stubViewer(page, (method, path, url, body) => {
    if (method === 'POST' && (path === '/sessions' || path === `/sessions/${SESSION}/tune`))
      return server.tuned((body as Schemas['LiveTuneRequest']).channelId);
    if (method === 'POST' && path === `/sessions/${SESSION}/heartbeat`)
      return { state: 'starting', expiresInSeconds: 60 } satisfies Schemas['LiveHeartbeat'];
    if (method === 'DELETE') return 204;
    if (method !== 'GET') return undefined;
    if (path === '/channels') return channelPage(server.listed, url);
    if (path === '/channels/facets') return facets(server.listed);
    if (path === '/guide') return guidePage(server.listed, schedule, url);
    if (path === '/reminders') return reminderPage([]);
    if (path.startsWith('/play/')) return 404;
    return undefined;
  });
  if (server.hold)
    await page.route(/\/api\/v1\/live\/sessions$/, async (route) => {
      await server.hold;
      await route.fallback();
    });
  await page.goto(`/live/watch/${id}`);
  await expect(page.getByTestId('live-player')).toBeVisible();
  return calls;
}

const failed = (of: StubChannel, code: string) =>
  liveSession(of, 1, { state: 'start_failed', startError: { code } });

test('the list and the guide follow the session: a start that was refused shows the lock @keyboard', async ({
  page,
}) => {
  // The lists say nothing of it, the start fails for want of a confirmation.
  const listed = [channel(1), channel(2)];
  await watch(page, 2, {
    listed,
    tuned: (id) => failed(listed[id - 1]!, 'live_channel_not_permitted'),
  });
  await expect(page.getByTestId('live-error')).toContainText('noch nicht freigegeben');
  await page.keyboard.press('c');
  const list = page.getByRole('region', { name: 'Senderliste' });
  const chosen = list.getByRole('button', { name: /^2 Testkanal 2/ });
  await expectFocusOn(page, chosen);
  await expect(chosen).toContainText(STATUS);
  await expect(chosen).not.toContainText('Läuft gerade');
  await expect(list.getByRole('button', { name: /^1 Testkanal 1/ })).not.toContainText(STATUS);
  await page.keyboard.press('Escape');
  await page.keyboard.press('g');
  const guide = page.getByTestId('live-guide-overlay');
  await expect(guide.getByRole('rowheader', { name: /Testkanal 2/ })).toContainText(STATUS);
  await expect(guide.getByRole('rowheader', { name: /Testkanal 1/ })).not.toContainText(STATUS);
  await expect(
    guide.getByRole('gridcell', { name: /^2 Testkanal 2, .*Testshow 2/ }),
  ).not.toHaveAccessibleName(/läuft/);
});

test('an older lock of the list goes once the session knows better @keyboard', async ({ page }) => {
  const listed = [channel(1), channel(2, { state: 'not_permitted' })];
  let answer: (value?: unknown) => void = () => undefined;
  const hold = new Promise((resolve) => (answer = resolve));
  await watch(page, 2, {
    listed,
    hold,
    tuned: () => liveSession(channel(2), 1, { state: 'starting', startingReason: 'connecting' }),
  });
  // Before the answer: the lock, and nothing is «LIVE» beside it.
  await expect(page.getByTestId('live-banner')).toContainText(STATUS);
  await expect(page.getByText('LIVE', { exact: true })).toHaveCount(0);
  answer();
  await expect(page.getByTestId('live-banner')).not.toContainText(STATUS);
  await expect(page.getByText('LIVE', { exact: true })).toBeVisible();
  await page.keyboard.press('c');
  const list = page.getByRole('region', { name: 'Senderliste' });
  const chosen = list.getByRole('button', { name: /^2 Testkanal 2/ });
  await expect(chosen).not.toContainText(STATUS);
  await expect(chosen).toContainText('Läuft gerade');
  await page.keyboard.press('Escape');
  // The guide is read after the session: it is the newer answer.
  await page.keyboard.press('g');
  await expect(
    page.getByTestId('live-guide-overlay').getByRole('rowheader', { name: /Testkanal 2/ }),
  ).toContainText(STATUS);
});

test('beside «nicht erreichbar» the chosen channel is marked but does not «läuft gerade» @keyboard', async ({
  page,
}) => {
  const listed = [channel(1), channel(2)];
  await watch(page, 2, {
    listed,
    tuned: (id) => failed(listed[id - 1]!, 'live_source_unreachable'),
  });
  const error = page.getByTestId('live-error');
  await expect(error).toContainText('nicht erreichbar');
  await resetFocus(page);
  await tabTo(page, error.getByRole('button', { name: 'Anderer Sender' }), 20);
  await page.keyboard.press('Enter');
  const list = page.getByRole('region', { name: 'Senderliste' });
  const chosen = list.getByRole('button', { name: /^2 Testkanal 2/ });
  await expectFocusOn(page, chosen);
  await expectVisibleFocus(page);
  await expect(chosen).toHaveAttribute('aria-current', 'true');
  await expect(list.locator('[data-zap][data-current]')).toHaveCount(1);
  await expect(chosen).not.toContainText('Läuft gerade');
  await resetFocus(page);
  await expectNoFocusTrap(page);
});

test('the guide says that Enter switches to a channel that is not allowed yet @keyboard', async ({
  page,
}) => {
  const listed = [
    channel(1),
    channel(2, { state: 'not_permitted' }),
    channel(3, { state: 'not_permitted', hasEpg: false }),
  ];
  const calls = await watch(page, 1, {
    listed,
    tuned: (id) =>
      listed[id - 1]!.state === 'not_permitted'
        ? failed(listed[id - 1]!, 'live_channel_not_permitted')
        : liveSession(listed[id - 1]!, 1, { state: 'starting', startingReason: 'connecting' }),
  });
  await page.keyboard.press('g');
  const guide = page.getByTestId('live-guide-overlay');
  await expect(guide.getByRole('gridcell', { name: /^1 Testkanal 1, Testshow 1/ })).toBeFocused();
  const usual =
    'Enter: laufende Sendung einschalten, künftige zeigt Details · Esc oder G schliesst';
  await expect(guide.getByText(usual)).toBeVisible();
  const grid = guide.getByRole('grid');
  const top = (await grid.boundingBox())!.y;

  // The running cell looks like a coming one: its name and the line say what Enter does.
  await page.keyboard.press('ArrowDown');
  const running = guide.getByRole('gridcell', {
    name: '2 Testkanal 2, Noch nicht freigegeben, Testshow 2, 20:10–22:00, Enter schaltet um',
  });
  await expectFocusOn(page, running);
  await expect(running).toHaveAttribute('data-state', 'upcoming');
  await expect(
    guide.getByText('Enter schaltet Testkanal 2 ein · Esc oder G schliesst'),
  ).toBeVisible();
  expect((await grid.boundingBox())!.y).toBe(top);
  // A coming one shows its details, as everywhere.
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, guide.getByRole('gridcell', { name: /Testfilm 2.*23:30$/ }));
  await expect(guide.getByText(usual)).toBeVisible();
  await page.keyboard.press('ArrowLeft');
  await expectFocusOn(page, running);

  // Enter switches (14 section 4.9), also there.
  await page.keyboard.press('Enter');
  await expect(guide).toHaveCount(0);
  await expect(page).toHaveURL(/\/live\/watch\/2/);
  await expect
    .poll(() =>
      calls
        .filter((call) => call.method === 'POST' && /sessions$|tune$/.test(call.url))
        .map((call) => (call.body as Schemas['LiveTuneRequest']).channelId),
    )
    .toEqual([1, 2]);
});
