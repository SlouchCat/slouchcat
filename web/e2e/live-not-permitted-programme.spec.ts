import type { Page } from '@playwright/test';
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
  programmeDetails,
  reminder,
  reminderPage,
  SESSION,
  stubViewer,
  type Schedule,
  type StubChannel,
  type StubProgramme,
} from './live-stubs';

// The programme of a channel nobody can watch (`not_permitted`, contract 1.50.0) in LS-01, LS-04
// to LS-07, LS-13 and LS-15: the status beside running and coming programmes, also beside
// «Erinnern»; nothing on it «läuft», no remaining minutes, no progress, never «Sender läuft
// trotzdem»; the times stay, and «Einschalten» stays without being first. «Gestört» stands only
// beside what runs. Rule 8. Against typed stubs at a fixed clock.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

const NOW = new Date('2026-11-28T20:41:00+01:00').getTime();
const MIDNIGHT = new Date('2026-11-28T00:00:00+01:00').getTime();
const at = (hours: number, minutes = 0) => MIDNIGHT + (hours * 60 + minutes) * MINUTE;

const STATUS = 'Noch nicht freigegeben';
const WHO = 'Gilt für alle Profile. Der Server-Admin kann das ändern.';

const plays = channel(1);
const blocked = channel(2, { state: 'not_permitted' });
const disturbed = channel(3, { state: 'disturbed' });
const blockedNoData = channel(4, { state: 'not_permitted', hasEpg: false });
const channels: StubChannel[] = [plays, blocked, disturbed, blockedNoData];

const playsNow = programme(1, 'Testshow frei', at(20, 10), at(22));
const blockedNow = programme(2, 'Testshow gesperrt', at(20, 10), at(22));
const blockedSoon = programme(2, 'Testfilm gesperrt', at(22), at(23, 30));
const disturbedNow = programme(3, 'Testshow gestört', at(20, 10), at(22));
const disturbedSoon = programme(3, 'Testfilm gestört', at(22), at(23, 30));
const all: [StubChannel, StubProgramme][] = [
  [plays, playsNow],
  [blocked, blockedNow],
  [blocked, blockedSoon],
  [disturbed, disturbedNow],
  [disturbed, disturbedSoon],
];
const schedule: Schedule = new Map([
  [1, [playsNow]],
  [2, [blockedNow, blockedSoon]],
  [3, [disturbedNow, disturbedSoon]],
]);

async function stub(page: Page) {
  await page.clock.setFixedTime(NOW);
  await liveRight(page, true, 4);
  return stubViewer(page, (method, path, url) => {
    if (method === 'POST' && path === '/sessions') return liveSession(plays, 1);
    if (method === 'POST' && path === `/sessions/${SESSION}/heartbeat`)
      return {
        state: 'live',
        expiresInSeconds: 60,
      } satisfies components['schemas']['LiveHeartbeat'];
    if (method !== 'GET') return undefined;
    if (path === '/channels')
      return channelPage([plays, { ...blocked, now: blockedNow }, disturbed, blockedNoData], url);
    if (path === '/channels/facets') return facets(channels);
    if (path === '/guide') return guidePage(channels, schedule, url);
    if (path === '/home')
      return {
        recent: [],
        favorites: [],
        epgAvailable: true,
        now: [card(plays, playsNow), card(blocked, blockedNow), card(disturbed, disturbedNow)],
        soon: [card(blocked, blockedSoon), card(disturbed, disturbedSoon)],
        genres: [],
      } satisfies components['schemas']['LiveHome'];
    if (path === '/reminders')
      return reminderPage([
        reminder('01JD0000000000000000000001', blocked, blockedSoon, 5),
        reminder('01JD0000000000000000000002', disturbed, disturbedSoon, 5),
      ]);
    if (path === '/programmes')
      return {
        items: all.map(([of, item]) => card(of, item)),
        total: all.length,
        offset: 0,
        genres: [],
        missingEpgChannels: 1,
      } satisfies components['schemas']['LiveProgrammeSearchPage'];
    const details = /^\/programmes\/(.+)$/.exec(path);
    if (details) {
      const found = all.find(([, item]) => item.ref === decodeURIComponent(details[1]));
      return found && programmeDetails(found[0], found[1], NOW);
    }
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

test('LS-01, LS-05 and LS-13: the status beside running and coming programmes @keyboard', async ({
  page,
}) => {
  await stub(page);

  // LS-01, «Jetzt» and «Gleich»: the times stay, only what plays has a progress.
  await page.goto('/live');
  const card = (title: string) => page.getByRole('link', { name: new RegExp(title) });
  const progress = (title: string) => card(title).locator('[style*="width"]');
  await expect(card('Testshow gesperrt')).toContainText('20:10–22:00');
  await expect(card('Testshow gesperrt')).toContainText(STATUS);
  await expect(card('Testshow gesperrt')).toContainText(WHO);
  await expect(progress('Testshow gesperrt')).toHaveCount(0);
  await expect(card('Testfilm gesperrt')).toContainText('ab 22:00');
  await expect(card('Testfilm gesperrt')).toContainText(STATUS);
  await expect(card('Testshow gestört')).toContainText('Gerade nicht erreichbar');
  await expect(progress('Testshow gestört')).toHaveCount(1);
  await expect(card('Testfilm gestört')).not.toContainText('Gestört');
  await expect(card('Testshow frei')).not.toContainText(STATUS);
  await expect(progress('Testshow frei')).toHaveCount(1);
  await resetFocus(page);
  await tabTo(page, card('Testshow frei'), 40);
  await page.keyboard.press('ArrowRight');
  await expectFocusOn(page, card('Testshow gesperrt'));

  // LS-05, the hits: the same; «Einschalten» of the running one stays, it was never first there.
  await page.goto('/live/guide/search?q=Test');
  const hit = (title: string) => page.getByRole('listitem').filter({ hasText: title });
  await expect(hit('Testshow gesperrt')).toContainText(STATUS);
  await expect(hit('Testshow gesperrt')).not.toContainText(/Läuft|noch \d+ Min/);
  await expect(hit('Testshow gesperrt').getByRole('progressbar')).toHaveCount(0);
  await expect(
    hit('Testshow gesperrt').getByRole('link', { name: /^Testshow gesperrt auf/ }),
  ).toBeVisible();
  await expect(hit('Testfilm gesperrt')).toContainText(STATUS);
  await expect(hit('Testshow gestört')).toContainText('Läuft');
  await expect(hit('Testshow gestört')).toContainText('Gestört');
  await expect(hit('Testfilm gestört')).not.toContainText('Gestört');

  // LS-13, the reminders: coming programmes.
  await page.goto('/live/reminders');
  await expect(hit('Testfilm gesperrt')).toContainText(STATUS);
  await expect(hit('Testfilm gestört')).not.toContainText('Gestört');
  await resetFocus(page);
  await tabTo(page, page.getByRole('link', { name: /Testfilm gesperrt/ }), 40);
  await expectNoFocusTrap(page);
});

test('LS-06 and LS-15: nothing runs, the status beside «Erinnern», «Einschalten» is not first @keyboard', async ({
  page,
}) => {
  await stub(page);
  const path = (item: StubProgramme) => `/live/programs/${encodeURIComponent(item.ref)}`;
  const state = page.getByRole('status').filter({ hasText: STATUS });

  // LS-06, running: the time and the status, not «Läuft»; tuning is still allowed (the server).
  await page.goto(path(blockedNow));
  await expect(page.getByRole('heading', { level: 1, name: 'Testshow gesperrt' })).toBeVisible();
  await expect(page.getByText(/20:10–22:00/)).toBeVisible();
  await expect(state).toContainText(WHO);
  await expect(page.getByText(/^Läuft/)).toHaveCount(0);
  await expect(page.getByRole('progressbar')).toHaveCount(0);
  await resetFocus(page);
  await tabTo(page, page.getByRole('link', { name: 'Einschalten' }), 40);

  // A coming one: the status stands beside «Erinnern».
  await page.goto(path(blockedSoon));
  await expect(state).toBeVisible();
  await resetFocus(page);
  await tabTo(page, page.getByRole('button', { name: /Erinner/ }), 40);
  await expectNoFocusTrap(page);

  // «Gestört» only while it runs.
  await page.goto(path(disturbedNow));
  await expect(page.getByText('Gerade nicht erreichbar')).toBeVisible();
  await expect(page.getByText(/^Läuft/)).toBeVisible();
  await page.goto(path(disturbedSoon));
  await expect(page.getByRole('heading', { level: 1, name: 'Testfilm gestört' })).toBeVisible();
  await expect(page.getByText('Gerade nicht erreichbar')).toHaveCount(0);

  // LS-15: the status in the head and beside what is on and to come, nothing in the day runs.
  await page.goto('/live/guide/channel/2');
  await expect(page.getByRole('main').getByText(WHO, { exact: true }).first()).toBeVisible();
  const day = page.getByRole('list', { name: 'Senderprogramm' });
  await expect(day.getByRole('link', { name: /Testshow gesperrt/ })).not.toContainText('Läuft');
  await expect(day.getByRole('link', { name: /Testshow gesperrt/ })).toContainText('20:10–22:00');
  await expect(page.getByRole('progressbar')).toHaveCount(0);
  const watch = page.getByRole('link', { name: 'Einschalten' });
  const blockedGround = await watch.evaluate((e) => getComputedStyle(e).backgroundColor);
  await resetFocus(page);
  await tabTo(page, watch, 80);
  // A channel without programme data that nobody can watch.
  await page.goto('/live/guide/channel/4');
  await expect(page.getByRole('main').getByText(WHO)).toBeVisible();
  await expect(page.getByText(/trotzdem/)).toHaveCount(0);
  // The one that plays has «Einschalten» as the main button.
  await page.goto('/live/guide/channel/1');
  await expect(page.getByRole('link', { name: /Testshow frei/ })).toContainText('Läuft');
  expect(await watch.evaluate((e) => getComputedStyle(e).backgroundColor)).not.toBe(blockedGround);
});

test('LS-15: in the evening the head is out of view, the rows say the status @keyboard', async ({
  page,
}) => {
  await stub(page);
  // A whole day, one programme an hour, so 20:00 opens far below the head.
  const hours = Array.from({ length: 23 }, (_, hour) =>
    programme(2, `Testsendung ${hour}`, at(hour), at(hour + 1)),
  );
  await page.route(/\/api\/v1\/live\/channels\/2\/programmes/, (route) =>
    route.fulfill({
      json: dayProgramme(blocked, new Map([[2, hours]]), '2026-11-28', at(0)),
    }),
  );
  for (const size of [
    { width: 390, height: 844 },
    { width: 1440, height: 900 },
  ]) {
    await page.setViewportSize(size);
    await page.goto('/live/guide/channel/2');
    const day = page.getByRole('list', { name: 'Senderprogramm' });
    const row = (hour: number) =>
      day.getByRole('listitem').filter({ hasText: new RegExp(`Testsendung ${hour}(?!\\d)`) });
    // What is on is in view and marked (14 section 3.15), but nothing «läuft» and no progress.
    await expect(row(20)).toBeInViewport();
    await expect(page.getByRole('heading', { level: 1 })).not.toBeInViewport();
    await expect(row(20).locator('[data-state="live"]')).toHaveCount(1);
    await expect(row(20)).toContainText(/20:00–21:00\s*Jetzt/);
    await expect(row(20)).not.toContainText('Läuft');
    await expect(page.getByRole('progressbar')).toHaveCount(0);
    // The row says the whole status, a coming one the sign and the word, and speaks the rest.
    await expect(row(20).getByText(STATUS)).toBeInViewport();
    await expect(row(20).getByText(WHO)).toBeInViewport();
    await expect(row(21).getByText(STATUS)).toBeInViewport();
    await expect(row(21).getByRole('link')).toHaveAccessibleName(
      /Testsendung 21.*Noch nicht freigegeben ?\. Gilt für alle Profile\./,
    );
    await expect(row(19)).not.toContainText(STATUS);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    ).toBe(true);
  }
  await page.getByRole('link', { name: /Testsendung 20/ }).focus();
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, page.getByRole('link', { name: /Testsendung 21/ }));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/programs\//);
  await page.goBack();
  await expect(page.getByRole('link', { name: /Testsendung 20/ })).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);

  // «Gestört» stands beside what runs only, and that still «läuft».
  await page.goto('/live/guide/channel/3');
  const rows = page.getByRole('list', { name: 'Senderprogramm' }).getByRole('listitem');
  await expect(rows.filter({ hasText: 'Testshow gestört' })).toContainText(/Läuft.*Gestört/s);
  await expect(rows.filter({ hasText: 'Testfilm gestört' })).not.toContainText('Gestört');
});

test('LS-04: the guide shows and says the status, on a computer and a phone @keyboard', async ({
  page,
}) => {
  await stub(page);
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/live/guide');
  const grid = page.getByRole('grid', { name: 'Programm' });
  const head = (name: RegExp) => grid.getByRole('rowheader', { name });
  await expect(head(/Testkanal 2/)).toContainText(STATUS);
  await expect(head(/Testkanal 3/)).toContainText('Gestört');
  await expect(head(/Testkanal 1/)).not.toContainText(STATUS);
  // The word is not cut off in the narrow column.
  expect(
    await head(/Testkanal 2/)
      .getByText(STATUS)
      .evaluate((element) => {
        const box = element.closest('[data-kind]')!;
        return box.scrollHeight <= box.clientHeight + 1 && box.scrollWidth <= box.clientWidth + 1;
      }),
  ).toBe(true);
  // Spoken: the status instead of «läuft»; «Gestört» only at the running cell.
  const cell = (name: RegExp) => grid.getByRole('gridcell', { name });
  const running = cell(/^2 Testkanal 2, Noch nicht freigegeben, Testshow gesperrt/);
  await expect(running).not.toHaveAccessibleName(/läuft/);
  await expect(running.locator('[style*="width"]')).toHaveCount(0);
  await expect(cell(/^2 Testkanal 2, Noch nicht freigegeben, Testfilm gesperrt/)).toBeVisible();
  await expect(cell(/^3 Testkanal 3, Gestört, Testshow gestört.*läuft$/)).toBeVisible();
  await expect(cell(/^3 Testkanal 3, Testfilm gestört/)).toBeVisible();
  // Without programme data nothing says that it plays all the same.
  await expect(cell(/^4 Testkanal 4, Noch nicht freigegeben, Keine Programmdaten, /)).toBeVisible();
  await expect(page.getByText(/läuft trotzdem/)).toHaveCount(0);

  // By keyboard from the running cell down to the blocked one; the preview says the status.
  await resetFocus(page);
  await tabTo(page, cell(/^1 Testkanal 1, Testshow frei/), 60);
  await page.keyboard.press('ArrowDown');
  await expectFocusOn(page, running);
  const preview = page.locator('details').filter({ hasText: 'Testshow gesperrt' });
  await preview.locator('summary').click();
  await expect(preview.getByText(WHO)).toBeVisible();
  await resetFocus(page);
  await expectNoFocusTrap(page, 120);

  // A tablet has no room for names (14 section 4.1): the sign stays and is not covered, the words
  // are in its name.
  await page.setViewportSize({ width: 768, height: 900 });
  await page.goto('/live/guide');
  await expect(head(/Testkanal 2.*Noch nicht freigegeben/)).toBeVisible();
  const signShown = () =>
    grid
      .locator('[role="rowheader"] [data-kind="notPermitted"] svg')
      .first()
      .evaluate((sign) => {
        const box = sign.getBoundingClientRect();
        const top = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
        return box.width > 8 && top !== null && (sign.contains(top) || top.contains(sign));
      });
  await expect.poll(signShown).toBe(true);
  // The hits: the status has a line of its own, not the narrow column of the title.
  await page.goto('/live/guide/search?q=Test');
  const hit = page.getByRole('listitem').filter({ hasText: 'Testshow gesperrt' });
  const line = hit.locator('[data-kind="notPermitted"]');
  expect(
    await line.evaluate(
      (element) => element.clientHeight / parseFloat(getComputedStyle(element).fontSize),
    ),
  ).toBeLessThan(3.5);

  // A phone: the list says it under the channel.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/live/guide');
  const row = (name: string) => page.getByRole('listitem').filter({ hasText: name });
  await expect(row('Testkanal 2')).toContainText(STATUS);
  // In line with the programme below it.
  const left = (text: string) =>
    row('Testkanal 2')
      .getByText(text)
      .evaluate((element) => {
        const range = document.createRange();
        range.selectNodeContents(element.closest('[data-kind]') ?? element);
        return Math.round(range.getBoundingClientRect().x);
      });
  expect(await left(STATUS)).toBe(await left('Testshow gesperrt'));
  await expect(row('Testkanal 2').getByRole('progressbar')).toHaveCount(0);
  await expect(row('Testkanal 2')).toContainText('20:10–22:00');
  await expect(row('Testkanal 4')).toContainText('Keine Programmdaten');
  await expect(page.getByText(/läuft trotzdem/)).toHaveCount(0);
  await expect(row('Testkanal 1').getByRole('progressbar')).toHaveCount(1);
});

test('LS-07: the guide over the picture says the status too @keyboard', async ({ page }) => {
  await stub(page);
  await page.goto('/live/watch/1');
  await expect(page.getByTestId('live-player')).toBeVisible();
  await page.keyboard.press('g');
  const overlay = page.getByTestId('live-guide-overlay');
  await expect(overlay.getByRole('rowheader', { name: /Testkanal 2/ })).toContainText(STATUS);
  await expect(
    overlay.getByRole('gridcell', { name: /^2 Testkanal 2, Noch nicht freigegeben, Testshow/ }),
  ).not.toHaveAccessibleName(/läuft/);
  await expect(overlay.getByText(/läuft trotzdem/)).toHaveCount(0);
  // The details of a coming programme: the status above «Erinnern».
  await expect(overlay.getByRole('gridcell', { name: /^1 Testkanal 1, Testshow/ })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowRight');
  await expect(
    overlay.getByRole('gridcell', { name: /^2 Testkanal 2, .*Testfilm gesperrt/ }),
  ).toBeFocused();
  await page.keyboard.press('Enter');
  const side = overlay.getByRole('complementary');
  await expect(side.getByText(WHO)).toBeVisible();
  await expect(side.getByRole('button', { name: /Erinner/ })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(side).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(overlay).toHaveCount(0);

  // While the player tunes, the banner says the status; without programme data not that the channel
  // plays.
  for (const [id, text] of [
    [2, '20:10–22:00 Testshow gesperrt'],
    [4, 'Keine Programmdaten'],
  ] as const) {
    await page.goto(`/live/watch/${id}`);
    const banner = page.getByTestId('live-banner');
    await expect(banner).toContainText(text);
    await expect(banner).toContainText(STATUS);
    await expect(banner).toContainText(WHO);
    await expect(banner).not.toContainText('läuft trotzdem');
  }
});
