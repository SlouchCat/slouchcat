import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
// The type brings the declaration of `window.__slouchcatLiveTimings` along.
import type { LiveZapTiming } from '../src/features/live/player/measure';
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
  liveRight,
  liveSession,
  SESSION,
  stubViewer,
  type Call,
  type StubChannel,
} from './live-stubs';

// LS-07 in stage 3 «Empfang und Umschalten» (concept 28, 14 sections 4.8 and 4.12, 05 sections 6
// and 8.5, contract 1.50.0) by keyboard (rule 8): the toast «Auf eine Ersatzquelle umgeschaltet.»
// once per session and the sign «Ersatzquelle» in the info while the heartbeat names
// `source_switched` (AK-L-102, the words), the list and the direction of every switch for the
// preload, `zapUiOpen` while the channel list is open, «Server ausgelastet» on a switch with «Erneut
// versuchen», and the measuring hooks of AK-L-086 (web part, no target value). Against stubs; the
// picture and t1 come only from the real server with the simulator (P8).

test.use({ serviceWorkers: 'block' });

type LiveHeartbeat = components['schemas']['LiveHeartbeat'];
type Problem = components['schemas']['Problem'];
type TuneBody = components['schemas']['LiveTuneRequest'];
type CreateBody = components['schemas']['LiveSessionRequest'];
type BeatBody = components['schemas']['LiveHeartbeatRequest'];

const channels: StubChannel[] = [
  channel(1, { favorite: true, groupIds: [2] }),
  channel(2, { favorite: true, groupIds: [2] }),
  channel(3, { favorite: true }),
  channel(11, { groupIds: [2] }),
  channel(12),
];
const groups = [{ id: 2, name: 'Testgruppe' }];

const SERVER_TIMING =
  'admit;dur=0.8, receive;dur=412.5, params;dur=230, segment;dur=95, total;dur=740';

interface Stub {
  calls: Call[];
  tunes: () => number[];
  beats: () => BeatBody[];
}

async function stubReception(
  page: Page,
  options: {
    /** The channels whose receiver plays from a fallback source. */
    onFallback?: ReadonlySet<number>;
    /** A tune of this channel is answered «busy» once. */
    busyOnce?: number;
  } = {},
): Promise<Stub> {
  await liveRight(page, true);
  let tune = 0;
  let current = 0;
  let busy = options.busyOnce;
  const tuned: number[] = [];
  const beats: BeatBody[] = [];
  const calls = await stubViewer(page, async (method, path, url, body, route) => {
    if (method === 'GET' && path === '/channels') return channelPage(channels, url);
    if (method === 'GET' && path === '/channels/facets') return facets(channels, groups);
    const one = /^\/channels\/(\d+)$/.exec(path);
    if (method === 'GET' && one) return channels.find((entry) => entry.id === Number(one[1]));
    if (method === 'POST' && (path === '/sessions' || path === `/sessions/${SESSION}/tune`)) {
      const id = (body as TuneBody | CreateBody).channelId;
      // Since contract 1.52.0 a session plays a channel or a recording; these tunes are channels.
      if (id === undefined) throw new Error('a tune of the live player names its channel');
      if (busy === id) {
        busy = undefined;
        await route.fulfill({
          status: 503,
          contentType: 'application/problem+json',
          json: {
            type: 'about:blank',
            title: 'busy',
            status: 503,
            code: 'live_capacity',
          } satisfies Problem,
        });
        return 'handled';
      }
      tuned.push(id);
      current = id;
      tune += 1;
      await route.fulfill({
        status: path === '/sessions' ? 201 : 200,
        headers: { 'Server-Timing': SERVER_TIMING },
        json: liveSession(
          channels.find((entry) => entry.id === id)!,
          tune,
        ),
      });
      return 'handled';
    }
    if (method === 'POST' && path === `/sessions/${SESSION}/heartbeat`) {
      beats.push(body ?? {});
      return {
        state: 'live',
        expiresInSeconds: 60,
        ...(options.onFallback?.has(current) && { notices: ['source_switched'] }),
      } satisfies LiveHeartbeat;
    }
    if (method === 'DELETE' && path === `/sessions/${SESSION}`) return 204;
    // No picture against stubs: the playlist answers 404, which the player reads as «ask the
    // heartbeat» (live-player.spec.ts).
    if (path.startsWith('/play/')) return 404;
    return undefined;
  });
  return { calls, tunes: () => tuned, beats: () => beats };
}

const bodies = <T>(stub: Stub, url: string) =>
  stub.calls
    .filter((call) => call.method === 'POST' && call.url === url)
    .map((call) => call.body as T);

test('a fallback source: the toast once per session, the sign in the info @keyboard', async ({
  page,
}) => {
  const stub = await stubReception(page, { onFallback: new Set([2, 3]) });
  await page.goto('/live/watch/2');
  await expect(page.getByRole('heading', { level: 1, name: '2 Testkanal 2' })).toBeVisible();
  const banner = page.getByTestId('live-banner');
  const toast = page.getByRole('status').filter({ hasText: 'Auf eine Ersatzquelle umgeschaltet.' });
  // The heartbeat names source_switched: the toast and, in the info, the sign.
  await expect(toast).toBeVisible();
  await expect(banner.getByText('Ersatzquelle', { exact: true })).toBeVisible();
  // The viewer stays in his session and tune: one create, no further tune, no error picture.
  expect(bodies(stub, '/sessions')).toHaveLength(1);
  expect(stub.tunes()).toEqual([2]);
  await expect(page.getByTestId('live-error')).toHaveCount(0);
  // Without a measuring run the player writes no hooks (05 8.5, O-9).
  expect(await page.evaluate(() => window.__slouchcatLiveTimings)).toBeUndefined();

  // The toast goes after a while; the next channel of the session plays from a fallback as well:
  // the sign again, the toast not a second time (once per session).
  await expect(toast).toHaveCount(0, { timeout: 10_000 });
  await page.keyboard.press('n');
  await expect(page.getByRole('heading', { level: 1, name: '3 Testkanal 3' })).toBeVisible();
  await expect.poll(() => stub.tunes()).toEqual([2, 3]);
  await expect(banner.getByText('Ersatzquelle', { exact: true })).toBeVisible();
  await expect(toast).toHaveCount(0);
  // A channel on its first source shows no sign.
  await page.keyboard.press('n');
  await expect(page.getByRole('heading', { level: 1, name: '11 Testkanal 11' })).toBeVisible();
  await expect.poll(() => stub.beats().length).toBeGreaterThan(2);
  await page.keyboard.press('i');
  await expect(banner).toBeVisible();
  await expect(banner.getByText('Ersatzquelle', { exact: true })).toHaveCount(0);

  // The player by keyboard as before: Tab reaches the toolbar with visible focus, no trap, Esc
  // leaves and the session ends.
  await resetFocus(page);
  await tabTo(page, page.getByRole('button', { name: /^Vorheriger Sender/ }), 10);
  await expectVisibleFocus(page);
  await expectNoFocusTrap(page);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/\/live\/watch\//);
  await expect
    .poll(() =>
      stub.calls.some((call) => call.method === 'DELETE' && call.url === `/sessions/${SESSION}`),
    )
    .toBe(true);
});

test('the list and the direction of every switch, zapUiOpen with the open list @keyboard', async ({
  page,
}) => {
  const stub = await stubReception(page);
  // From «Meine Sender»: the server preloads in the favourites.
  await page.goto('/live/watch/1?list=fav');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  await expect.poll(() => bodies<CreateBody>(stub, '/sessions').length).toBe(1);
  expect(bodies<CreateBody>(stub, '/sessions')[0]).toMatchObject({
    channelId: 1,
    zapList: { kind: 'favorites' },
  });
  const tunes = () => bodies<TuneBody>(stub, `/sessions/${SESSION}/tune`);

  // N and Page↓: the next of the list; P: the previous one.
  await page.keyboard.press('n');
  await expect.poll(() => tunes().length).toBe(1);
  expect(tunes()[0]).toEqual({ channelId: 2, direction: 'next', zapList: { kind: 'favorites' } });
  await page.keyboard.press('p');
  await expect.poll(() => tunes().length).toBe(2);
  expect(tunes()[1]).toEqual({
    channelId: 1,
    direction: 'previous',
    zapList: { kind: 'favorites' },
  });
  // A number tunes directly.
  await page.keyboard.press('3');
  await expect.poll(() => tunes().length).toBe(3);
  expect(tunes()[2]).toMatchObject({ channelId: 3, direction: 'direct' });

  // The open channel list says zapUiOpen in the heartbeat, at once (the preload starts again).
  const before = stub.beats().length;
  await page.keyboard.press('c');
  const list = page.getByRole('region', { name: 'Senderliste' });
  await expect(list).toBeVisible();
  await expect
    .poll(() =>
      stub
        .beats()
        .slice(before)
        .some((beat) => beat.zapUiOpen === true),
    )
    .toBe(true);
  // Enter on a channel of the list tunes directly and closes the list.
  await expectFocusOn(page, list.getByRole('button', { name: '3 Testkanal 3 einschalten' }));
  await page.keyboard.press('ArrowUp');
  await page.keyboard.press('Enter');
  await expect(list).toHaveCount(0);
  await expect.poll(() => tunes().length).toBe(4);
  expect(tunes()[3]).toMatchObject({ channelId: 2, direction: 'direct' });
  await expectFocusOn(page, page.getByRole('button', { name: 'Senderliste' }));

  // A group: the server preloads in the group.
  await page.goto('/live/watch/11?list=group%3A2');
  await expect(page.getByRole('heading', { level: 1, name: '11 Testkanal 11' })).toBeVisible();
  await expect.poll(() => bodies<CreateBody>(stub, '/sessions').length).toBe(2);
  expect(bodies<CreateBody>(stub, '/sessions')[1]).toMatchObject({
    channelId: 11,
    zapList: { kind: 'group', groupId: 2 },
  });
});

test('a busy server on a switch: «Erneut versuchen» by keyboard @keyboard', async ({ page }) => {
  const stub = await stubReception(page, { busyOnce: 2 });
  await page.goto('/live/watch/1');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  await page.keyboard.press('n');
  const error = page.getByTestId('live-error');
  // The player names no cause (14 section 4.12).
  await expect(error).toContainText(
    'Der Server ist gerade ausgelastet. Versuche es gleich nochmals.',
  );
  const retry = error.getByRole('button', { name: 'Erneut versuchen' });
  await resetFocus(page);
  await tabTo(page, retry, 10);
  await expectVisibleFocus(page);
  await page.keyboard.press('Enter');
  await expect(error).toHaveCount(0);
  await expect.poll(() => stub.tunes()).toEqual([1, 2]);
  await expect(page.getByRole('heading', { level: 1, name: '2 Testkanal 2' })).toBeVisible();
});

test('the measuring hooks write t0, the answer and the Server-Timing of each switch', async ({
  page,
}) => {
  // A measuring run creates the buffer before the page loads (05 8.5, AK-L-086, web part).
  await page.addInitScript(() => {
    window.__slouchcatLiveTimings = [];
  });
  const stub = await stubReception(page);
  await page.goto('/live/watch/1');
  await expect(page.getByRole('heading', { level: 1, name: '1 Testkanal 1' })).toBeVisible();
  await page.keyboard.press('n');
  await expect.poll(() => stub.tunes()).toEqual([1, 2]);
  const timings: LiveZapTiming[] = await page.evaluate(() => window.__slouchcatLiveTimings ?? []);
  expect(timings.map(({ channelId, direction, tune }) => ({ channelId, direction, tune }))).toEqual(
    [
      { channelId: 1, direction: 'direct', tune: 1 },
      { channelId: 2, direction: 'next', tune: 2 },
    ],
  );
  for (const timing of timings) {
    expect(timing.server).toEqual({
      admit: 0.8,
      receive: 412.5,
      params: 230,
      segment: 95,
      total: 740,
    });
    expect(timing.answered).toBeGreaterThanOrEqual(timing.t0);
  }
  // Nothing of it is shown.
  await expect(page.getByText(/412|740/)).toHaveCount(0);
});
