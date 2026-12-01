import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import { expectFocusOn, expectNoFocusTrap, resetFocus, tabTo } from './keyboard';
import { channel, liveRight } from './live-stubs';

// Live TV in the bell, in the notification channels and in the search (concept 28, stage 2):
// LS-23 the entries of the kinds live_reminder, live_reminder_dropped and live_schedule_moved with
// their sign, text and target, a kind this version does not know as a general entry (AK-L-219);
// LS-22 the event «Live-TV: Erinnerungen» and the switch «Titel und Sender in Meldungen nach aussen
// nennen», locked for a profile with a PIN (SM-56); LS-24 only the way «Im TV-Programm suchen» in
// the search of the library, with the right (AK-L-220). By keyboard (rule 8). The bell and the
// channels are stubbed with the contract's types; P10 runs them against the real server.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

type Notification = components['schemas']['Notification'];

const at = new Date('2026-11-28T20:05:00+01:00').getTime();

const entries = [
  {
    id: 9801,
    kind: 'live_reminder',
    createdAt: '2026-11-28T19:00:00Z',
    live: {
      ref: '01JD0000000000000000000001',
      title: 'Beispielkrimi',
      channelId: 2,
      channelName: 'Testkanal 2',
      at,
      leadMinutes: 5,
    },
  },
  {
    id: 9802,
    kind: 'live_schedule_moved',
    createdAt: '2026-11-28T18:00:00Z',
    readAt: '2026-11-28T18:30:00Z',
    live: {
      ref: '01JD0000000000000000000002',
      title: 'Sport am Abend',
      channelId: 1,
      channelName: 'Testkanal 1',
      at: at + 15 * 60_000,
      previousAt: at,
      reason: 'moved',
    },
  },
  {
    id: 9803,
    kind: 'live_reminder_dropped',
    createdAt: '2026-11-28T17:00:00Z',
    live: {
      ref: '01JD0000000000000000000003',
      title: 'Beispielfilm',
      channelId: 3,
      channelName: 'Testkanal 3',
      at,
      reason: 'missing',
    },
  },
] satisfies Notification[];

async function stubBell(page: Page, list: readonly unknown[]) {
  await page.route(/\/api\/v1\/notifications(\?.*)?$/, (route) =>
    route.fulfill({
      json: { notifications: list, total: list.length, unread: 2, offset: 0, limit: 50 },
    }),
  );
}

test('LS-23: reminders in the bell, with sign, text and target @keyboard', async ({ page }) => {
  await liveRight(page, true);
  // A kind of a newer server is a general entry, never another kind's text (08 O-1).
  await stubBell(page, [
    ...entries,
    // (stage 5 knows the kinds of the recordings: an invented one stands for a newer server).
    { id: 9804, kind: 'live_kind_of_a_newer_server', createdAt: '2026-11-28T16:00:00Z' },
  ]);
  await page.goto('/notifications');
  const list = page.getByRole('list', { name: 'Benachrichtigungen' });
  const fired = list.getByRole('link', {
    name: /^Ungelesen: Beispielkrimi um 20:05 auf Testkanal 2/,
  });
  await expect(fired).toContainText('Erinnerung an eine Sendung');
  await expect(fired).toHaveAttribute('href', '/live/watch/2');
  await expect(fired.locator('svg')).toHaveCount(1);
  const moved = list.getByRole('link', {
    name: /Sport am Abend beginnt neu um 20:20 auf Testkanal 1/,
  });
  await expect(moved).toContainText('Sendung verschoben');
  await expect(moved).toHaveAttribute('href', '/live/reminders');
  const dropped = list.getByRole('link', { name: /Beispielfilm steht nicht mehr im Programm/ });
  await expect(dropped).toContainText('Erinnerung entfällt');
  await expect(dropped).toHaveAttribute('href', '/live/guide/channel/3?day=2026-11-28');
  const other = list.getByRole('link', { name: /Benachrichtigung/ });
  await expect(other).toContainText('Diese Fassung der App kennt diese Art noch nicht.');
  await expect(page.locator('#content')).not.toContainText('{{');

  // Keyboard: Tab reaches the entry, Enter opens its target.
  await resetFocus(page);
  await tabTo(page, fired, 60);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/watch\/2$/);
});

/** `getMyChannels` of the real server with the switch of the profile; PUTs are answered here. */
async function stubChannels(page: Page, titles: { enabled: boolean; pinLocked: boolean }) {
  type Update = components['schemas']['ChannelSettingUpdate'];
  type ChannelName = components['schemas']['Channel'];
  const puts: { channel: ChannelName; body: Update }[] = [];
  await page.route(/\/api\/v1\/me\/channels$/, async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as components['schemas']['ChannelSettings'];
    await route.fulfill({ response, json: { ...body, liveTitles: titles } });
  });
  await page.route(/\/api\/v1\/me\/channels\/(email|push|telegram)$/, async (route) => {
    if (route.request().method() !== 'PUT') return route.fallback();
    const channel = /\/(\w+)$/.exec(route.request().url())![1] as ChannelName;
    const body = route.request().postDataJSON() as Update;
    puts.push({ channel, body });
    if (typeof body.liveTitles === 'boolean') titles.enabled = body.liveTitles;
    await route.fulfill({
      json: {
        channel,
        enabled: body.enabled,
        events: body.events,
        available: false,
      } satisfies Partial<components['schemas']['ChannelSetting']>,
    });
  });
  return puts;
}

test('LS-22: the event of reminders and the switch for titles outside the bell @keyboard', async ({
  page,
}) => {
  await liveRight(page, true);
  const puts = await stubChannels(page, { enabled: false, pinLocked: false });
  await page.goto('/settings/notifications');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Benachrichtigungskanäle' }),
  ).toBeVisible();
  const switcher = page.getByRole('switch', {
    name: 'Titel und Sender in Meldungen nach aussen nennen',
  });
  await expect(switcher).not.toBeChecked();
  await expect(page.getByText('Die Glocke in Slouchcat nennt sie immer.')).toBeVisible();
  // The event is offered in a channel's events.
  await page
    .getByRole('button', { name: /^E-Mail/ })
    .first()
    .click();
  await expect(page.getByRole('checkbox', { name: 'Live-TV: Erinnerungen' }).first()).toBeVisible();

  // Keyboard: Tab reaches the switch, Space turns it on; the request keeps the channel as stored.
  await resetFocus(page);
  await tabTo(page, switcher, 120);
  await page.keyboard.press('Space');
  await expect(page.getByText('Gespeichert.')).toBeVisible();
  expect(puts).toHaveLength(1);
  expect(puts[0].channel).not.toBe('email');
  expect(puts[0].body.liveTitles).toBe(true);
  expect(puts[0].body).toHaveProperty('enabled');
  expect(puts[0].body).toHaveProperty('events');
  await expect(switcher).toBeChecked();
  await expectFocusOn(page, switcher);
  await resetFocus(page);
  await expectNoFocusTrap(page, 150);
});

test('LS-22: a profile with a PIN cannot name titles outside the bell', async ({ page }) => {
  await liveRight(page, true);
  await stubChannels(page, { enabled: true, pinLocked: true });
  await page.goto('/settings/notifications');
  const switcher = page.getByRole('switch', {
    name: 'Titel und Sender in Meldungen nach aussen nennen',
  });
  await expect(switcher).toBeDisabled();
  await expect(switcher).not.toBeChecked();
  await expect(
    page.getByText(
      'Dieses Profil hat eine PIN: Meldungen nach aussen nennen nie Titel und Sender.',
    ),
  ).toBeVisible();
});

test('LS-24: the search of the library only points to the guide, with the right @keyboard', async ({
  page,
}) => {
  await liveRight(page, true);
  await page.goto('/search');
  await page.getByRole('searchbox').first().fill('krimi');
  const link = page.getByRole('link', { name: 'Im TV-Programm suchen: «krimi»' });
  await expect(link).toHaveAttribute('href', '/live/guide/search?q=krimi');
  await link.focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/guide\/search\?q=krimi$/);

  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await liveRight(page, false);
  await page.goto('/search?q=krimi');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(page.getByRole('link', { name: /Im TV-Programm suchen/ })).toHaveCount(0);
});

test('LS-13: a reminder that fires shows a band at the top until a button is pressed @keyboard', async ({
  page,
}, testInfo) => {
  const now = new Date('2026-11-28T20:00:00+01:00').getTime();
  await page.clock.setFixedTime(now);
  await liveRight(page, true);
  const reads: string[] = [];
  const fired = {
    id: 9901,
    kind: 'live_reminder',
    createdAt: '2026-11-28T19:00:00Z',
    live: {
      ref: '01JD0000000000000000000009',
      title: 'Beispielkrimi',
      channelId: 2,
      channelName: 'Testkanal 2',
      at: now + 5 * 60_000,
      leadMinutes: 5,
    },
  } satisfies Notification;
  await stubBell(page, [fired]);
  await page.route(/\/api\/v1\/notifications\/\d+\/read$/, (route) => {
    reads.push(route.request().url());
    return route.fulfill({ status: 204 });
  });
  await page.goto('/');
  const band = page.getByTestId('reminder-band');
  // The text is a live region, an empty one for a status that comes later stands beside it; the
  // buttons are outside of both.
  await expect(band.getByRole('status')).toHaveText([
    'Beispielkrimi beginnt in 5 Min. auf Testkanal 2',
    '',
  ]);
  await expect(band.getByRole('status').getByRole('link')).toHaveCount(0);
  // It takes no focus; Tab reaches «Einschalten», Enter tunes the channel and the entry is read.
  await expect(band.getByRole('link', { name: 'Einschalten' })).not.toBeFocused();
  await resetFocus(page);
  await tabTo(page, band.getByRole('link', { name: 'Einschalten' }), 80);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/watch\/2$/);
  await expect.poll(() => reads.length).toBe(1);

  // «Schliessen» on another page: the band goes and stays gone in this tab.
  await page.goto('/notifications');
  await expect(band).toHaveCount(0);
  await page.evaluate(() => sessionStorage.clear());
  await page.goto('/');
  await band.getByRole('button', { name: 'Schliessen' }).click();
  await expect(band).toHaveCount(0);
  await page.goto('/watchlist');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(band).toHaveCount(0);

  // It pushes the page down instead of covering its top, as the apps do: under the header, the
  // page's title under the band; «Schliessen» gives the room back.
  await page.evaluate(() => sessionStorage.clear());
  await page.goto('/watchlist');
  const title = page.getByRole('heading', { level: 1 });
  await expect(band).toBeVisible();
  await expect(title).toBeVisible();
  const header = (await page.getByRole('banner').boundingBox())!;
  const shown = (await band.boundingBox())!;
  const below = (await title.boundingBox())!;
  expect(shown.y).toBeGreaterThanOrEqual(header.y + header.height);
  expect(below.y).toBeGreaterThanOrEqual(shown.y + shown.height);
  await testInfo.attach('reminder-band-pushes-page', {
    body: await page.screenshot(),
    contentType: 'image/png',
  });
  await band.getByRole('button', { name: 'Schliessen' }).click();
  await expect(band).toHaveCount(0);
  await expect
    .poll(async () => below.y - (await title.boundingBox())!.y)
    .toBeGreaterThanOrEqual(shown.height);

  // At the start of the programme it says so; ten minutes after it no band any more.
  await page.evaluate(() => sessionStorage.clear());
  await page.clock.setFixedTime(now + 5 * 60_000);
  await page.goto('/');
  await expect(band).toContainText('Beispielkrimi beginnt jetzt auf Testkanal 2');
  await page.clock.setFixedTime(now + 16 * 60_000);
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
  await expect(band).toHaveCount(0);
});

test('LS-13: the band says when nobody can watch the channel of the reminder @keyboard', async ({
  page,
}) => {
  const now = new Date('2026-11-28T20:00:00+01:00').getTime();
  await page.clock.setFixedTime(now);
  await liveRight(page, true);
  await stubBell(page, [
    {
      id: 9902,
      kind: 'live_reminder',
      createdAt: '2026-11-28T19:00:00Z',
      live: {
        ref: '01JD0000000000000000000010',
        title: 'Beispielkrimi mit einem langen Titel',
        channelId: 2,
        channelName: 'Testkanal 2',
        at: now + 5 * 60_000,
        leadMinutes: 5,
      },
    } satisfies Notification,
  ]);
  let state: 'not_permitted' | 'ok' | 'error' = 'not_permitted';
  let reads = 0;
  await page.route(/\/api\/v1\/live\/channels\/2$/, (route) => {
    reads += 1;
    return state === 'error'
      ? route.fulfill({ status: 500, json: { code: 'internal', status: 500 } })
      : route.fulfill({ json: channel(2, { state }) });
  });
  const band = page.getByTestId('reminder-band');
  const text = 'Beispielkrimi mit einem langen Titel beginnt in 5 Min. auf Testkanal 2';
  const watch = band.getByRole('link', { name: 'Einschalten' });
  const ground = () => watch.evaluate((element) => getComputedStyle(element).backgroundColor);

  for (const width of [360, 390]) {
    await page.setViewportSize({ width, height: 780 });
    reads = 0;
    await page.goto('/watchlist');
    // The status comes in a region of its own: the text is not read again.
    await expect(band.getByRole('status')).toHaveText([
      text,
      'Noch nicht freigegeben\u00a0· Gilt für alle Profile. Der Server-Admin kann das ändern.',
    ]);
    expect(reads).toBe(1);
    // No button is cut off and nothing is wider than the page.
    for (const button of [watch, band.getByRole('button', { name: 'Schliessen' })]) {
      const box = (await button.boundingBox())!;
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(width);
    }
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    ).toBe(true);
  }
  const second = await ground();
  await resetFocus(page);
  await tabTo(page, watch, 60);
  await tabTo(page, band.getByRole('button', { name: 'Schliessen' }), 2);

  // Allowed, or no answer: the band as it always is, «Einschalten» first.
  for (const next of ['ok', 'error'] as const) {
    state = next;
    await page.goto('/watchlist');
    await expect(band.getByRole('status')).toHaveText([text, '']);
    await expect.poll(ground).not.toBe(second);
  }
  await tabTo(page, watch, 60);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/live\/watch\/2$/);
});
