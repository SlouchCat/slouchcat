import type { Locator, Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';
import {
  card,
  channel,
  channelPage,
  dayProgramme,
  facets,
  guidePage,
  liveRight,
  liveSession,
  MINUTE,
  programme,
  SESSION,
  stubViewer,
  type Schedule,
  type StubChannel,
} from './live-stubs';

// «Ausgeschaltet» (contract 1.54.0, seventh addendum to question 37, point 7): every source of a
// channel is switched off. Viewers still see the channel, its logo dimmed under a scrim, with the
// word and who can change it (Z-7b), never the source's name; nothing on it «läuft», no progress,
// never «Sender läuft trotzdem». Tuning stays possible and ends as the server ends it (Z-7c).
// The display follows «Noch nicht freigegeben» (live-not-permitted*.spec.ts) without the lock.
// Rule 8: Tab, arrows, Enter, Escape, Back, visible focus, no focus trap. Against typed stubs at a
// fixed clock.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

type Schemas = components['schemas'];

const NOW = new Date('2026-11-28T20:41:00+01:00').getTime();
const MIDNIGHT = new Date('2026-11-28T00:00:00+01:00').getTime();
const at = (hours: number, minutes = 0) => MIDNIGHT + (hours * 60 + minutes) * MINUTE;

const STATUS = 'Ausgeschaltet';
const WHO = 'Gilt für alle Profile. Der Server-Admin kann das ändern.';

const plays = channel(1);
const off = channel(2, { state: 'source_off' });
const offNoData = channel(4, { state: 'source_off', hasEpg: false });
const channels: StubChannel[] = [plays, off, channel(3), offNoData];

const playsNow = programme(1, 'Testshow frei', at(20, 10), at(22));
const offNow = programme(2, 'Testshow aus', at(20, 10), at(22));
const offSoon = programme(2, 'Testfilm aus', at(22), at(23, 30));
const schedule: Schedule = new Map([
  [1, [playsNow]],
  [2, [offNow, offSoon]],
]);

async function stub(page: Page) {
  await page.clock.setFixedTime(NOW);
  await liveRight(page, true, 4);
  let tune = 0;
  return stubViewer(page, (method, path, url, body) => {
    if (method === 'POST' && (path === '/sessions' || path === `/sessions/${SESSION}/tune`)) {
      const of = channels.find(
        (entry) => entry.id === (body as Schemas['LiveTuneRequest']).channelId,
      )!;
      tune += 1;
      // The start ends as the server ends it (Z-7c): no new error code. A channel without a usable
      // entry ends its hold `live_channel_unavailable`, a start says it `live_source_unreachable`
      // (server/internal/live/session_tune.go liveStartCode).
      return liveSession(
        of,
        tune,
        of.state === 'source_off'
          ? {
              state: 'start_failed',
              startError: { code: 'live_source_unreachable' } satisfies Schemas['LiveStartError'],
            }
          : {},
      );
    }
    if (method === 'POST' && path === `/sessions/${SESSION}/heartbeat`)
      return { state: 'live', expiresInSeconds: 60 } satisfies Schemas['LiveHeartbeat'];
    if (method === 'DELETE' && path === `/sessions/${SESSION}`) return 204;
    if (path.startsWith('/play/')) return 404;
    if (method !== 'GET') return undefined;
    if (path === '/channels')
      return channelPage(
        [{ ...plays, now: playsNow }, { ...off, now: offNow }, channels[2], offNoData],
        url,
      );
    if (path === '/channels/facets') return facets(channels);
    if (path === '/guide') return guidePage(channels, schedule, url);
    if (path === '/home')
      return {
        recent: [off, plays],
        favorites: [],
        epgAvailable: true,
        now: [card(plays, playsNow), card(off, offNow)],
        soon: [card(off, offSoon)],
        genres: [],
      } satisfies Schemas['LiveHome'];
    const day = /^\/channels\/(\d+)\/programmes$/.exec(path);
    if (day)
      return dayProgramme(
        channels[Number(day[1]) - 1],
        schedule,
        url.searchParams.get('day')!,
        at(0),
      );
    const one = /^\/channels\/(\d+)$/.exec(path);
    return one ? channels[Number(one[1]) - 1] : undefined;
  });
}

/** The channel's logo in `scope` lies under the scrim (or not). */
const dimmedLogos = (scope: Locator) => scope.locator('[data-dimmed]');

test('viewers: «Ausgeschaltet», dimmed, who can change it, nothing runs @keyboard', async ({
  page,
}) => {
  await stub(page);

  // LS-01: the tile and the programme cards; the times stay, no progress, no source named.
  await page.goto('/live');
  const tile = page
    .getByRole('region', { name: 'Zuletzt gesehen' })
    .getByRole('link', { name: /^2 Testkanal 2 Einschalten/ });
  await expect(tile).toContainText(STATUS);
  await expect(tile).toContainText(WHO);
  await expect(tile).not.toContainText('Gestört');
  await expect(dimmedLogos(tile)).toHaveCount(1);
  const free = page
    .getByRole('region', { name: 'Zuletzt gesehen' })
    .getByRole('link', { name: /^1 Testkanal 1 Einschalten/ });
  await expect(dimmedLogos(free)).toHaveCount(0);
  const now = page.getByRole('link', { name: /Testshow aus/ });
  await expect(now).toContainText('20:10–22:00');
  await expect(now).toContainText(STATUS);
  await expect(now.locator('[style*="width"]')).toHaveCount(0);
  await expect(page.getByRole('link', { name: /Testfilm aus/ })).toContainText(STATUS);
  await expect(page.getByRole('link', { name: '1 Testkanal 1 Testshow frei' })).not.toContainText(
    STATUS,
  );
  await expect(page.getByText(/\.invalid|:\/\//)).toHaveCount(0);
  await resetFocus(page);
  await tabTo(page, tile, 40);

  // LS-02: the row stays, dimmed, with the word; Enter tunes it.
  await page.goto('/live/channels');
  const list = page.getByRole('list', { name: 'Sender von Live-TV' });
  const row = list.getByRole('link', { name: /^2 Testkanal 2 Einschalten/ });
  await expect(row).toContainText(STATUS);
  await expect(row).toContainText(WHO);
  await expect(row.getByRole('progressbar')).toHaveCount(0);
  await expect(dimmedLogos(row)).toHaveCount(1);
  await expect(dimmedLogos(list.getByRole('link', { name: /^1 Testkanal 1/ }))).toHaveCount(0);
  await resetFocus(page);
  await tabTo(page, row, 40);
  await expectNoFocusTrap(page);

  // LS-15: the day of the channel; what is on is marked, nothing «läuft», no «trotzdem».
  await page.goto('/live/guide/channel/2');
  await expect(page.getByRole('main').getByText(WHO, { exact: true }).first()).toBeVisible();
  const day = page.getByRole('list', { name: 'Senderprogramm' });
  await expect(day.getByRole('link', { name: /Testshow aus/ })).toContainText('20:10–22:00');
  await expect(day.getByRole('link', { name: /Testshow aus/ })).not.toContainText('Läuft');
  await expect(page.getByRole('progressbar')).toHaveCount(0);
  await resetFocus(page);
  await tabTo(page, page.getByRole('link', { name: 'Einschalten' }), 80);
  await page.goto('/live/guide/channel/4');
  await expect(page.getByRole('main').getByText(WHO)).toBeVisible();
  await expect(page.getByText(/trotzdem/)).toHaveCount(0);
});

test('LS-04: the guide shows, dims and says it; a tablet keeps the sign @keyboard', async ({
  page,
}) => {
  await stub(page);
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/live/guide');
  const grid = page.getByRole('grid', { name: 'Programm' });
  const head = grid.getByRole('rowheader', { name: /Testkanal 2/ });
  await expect(head).toContainText(STATUS);
  // The sign stays on the line of the word, with the app's font too (review M3).
  const lines = await head
    .locator('[data-kind="sourceOff"] svg')
    .evaluate((sign) => sign.parentElement!.parentElement!.getClientRects().length);
  expect(lines).toBe(1);
  await expect(dimmedLogos(head)).toHaveCount(1);
  await expect(dimmedLogos(grid.getByRole('rowheader', { name: /Testkanal 1/ }))).toHaveCount(0);
  const cell = (name: RegExp) => grid.getByRole('gridcell', { name });
  const running = cell(/^2 Testkanal 2, Ausgeschaltet, Testshow aus/);
  await expect(running).not.toHaveAccessibleName(/läuft/);
  await expect(running.locator('[style*="width"]')).toHaveCount(0);
  await expect(cell(/^4 Testkanal 4, Ausgeschaltet, Keine Programmdaten, /)).toBeVisible();
  await expect(page.getByText(/läuft trotzdem/)).toHaveCount(0);
  await resetFocus(page);
  await tabTo(page, cell(/^1 Testkanal 1, Testshow frei/), 60);
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, running);
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);

  // A tablet has no room for the word: the sign stays, and it is not the lock.
  await page.setViewportSize({ width: 768, height: 900 });
  await page.goto('/live/guide');
  await expect(grid.getByRole('rowheader', { name: /Testkanal 2.*Ausgeschaltet/ })).toBeVisible();
  await expect(
    grid.locator('[role="rowheader"] [data-kind="sourceOff"] svg').first(),
  ).toBeVisible();
});

test('the player: tuning ends as the server ends it, the list says «Ausgeschaltet» @keyboard', async ({
  page,
}) => {
  const calls = await stub(page);
  await page.goto('/live/channels');
  const list = page.getByRole('list', { name: 'Sender von Live-TV' });
  const row = list.getByRole('link', { name: /^2 Testkanal 2 Einschalten/ });
  await expect(row).toContainText(STATUS);
  // Tab into the list, the arrow to the next row, Enter tunes it.
  await resetFocus(page);
  await tabTo(page, list.getByRole('link', { name: /^1 Testkanal 1 Einschalten/ }), 60);
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, row);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/watch\/2$/);
  const error = page.getByTestId('live-error');
  await expect(error).toBeVisible();
  // The player says why from the channel's state, not «nicht erreichbar», and offers nothing to
  // try again (review of the seventh addendum, M1).
  await expect(error).toContainText(`${STATUS} · ${WHO}`);
  await expect(error).not.toContainText('nicht erreichbar');
  await expect(error.getByRole('button', { name: 'Erneut versuchen' })).toHaveCount(0);
  await expect(error.getByRole('button', { name: 'Anderer Sender' })).toBeVisible();
  // Its logo greyed as in the lists, and no progress of «Testshow aus» behind the card (Z-7b).
  await expect(dimmedLogos(error)).toHaveCount(1);
  await expect(page.getByRole('progressbar', { name: 'Fortschritt der Sendung' })).toHaveCount(0);
  await expect(page.getByText(/Testshow aus · /)).toHaveCount(0);
  // Nothing is live beside it, and no source is named.
  await expect(page.getByText('LIVE', { exact: true })).toHaveCount(0);
  await expect(page.getByText(/\.invalid|\d+\.\d+\.\d+\.\d+|:\/\//)).toHaveCount(0);

  // The channel list of the player: the chosen row says the state, not «Läuft gerade».
  await page.keyboard.press('c');
  const zap = page.getByRole('region', { name: 'Senderliste' });
  const current = zap.getByRole('button', { name: /^2 Testkanal 2 Einschalten/ });
  await expect(current).toContainText(STATUS);
  await expect(current).not.toContainText('Läuft gerade');
  await expect(dimmedLogos(current)).toHaveCount(1);
  await expectFocusOn(page, current);
  await page.keyboard.press('ArrowUp');
  await expectFocusOn(page, zap.getByRole('button', { name: /^1 Testkanal 1 Einschalten/ }));
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  await expect(error).toHaveCount(0);
  await expect
    .poll(() => calls.filter((call) => call.method === 'POST' && /sessions$|tune$/.test(call.url)))
    .toHaveLength(2);
  await resetFocus(page);
  await expectNoFocusTrap(page);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/\/live\/watch\//);
});
