import type { APIRequestContext, Locator, Page } from '@playwright/test';
import { CSRF } from './catalog';
import { expect } from './fixtures';

// Shared by the e2e specs of /admin/tv (concept 31, build plan B.32): a list file of channels
// whose addresses use the reserved name `.example`, so nothing is ever received, and the clean-up
// of what a run stored (sources and their channel groups).

/** A list of three channels in two groups. */
export const E2E_LIST = [
  '#EXTM3U',
  '#EXTINF:-1 tvg-id="e2e.eins" tvg-chno="901" group-title="E2E Nachrichten",E2E Eins',
  'https://tv.example/eins.ts',
  '#EXTINF:-1 tvg-id="e2e.zwei" tvg-chno="902" group-title="E2E Nachrichten",E2E Zwei',
  'https://tv.example/zwei.ts',
  '#EXTINF:-1 tvg-id="e2e.drei" tvg-chno="903" group-title="E2E Sport",E2E Drei',
  'https://tv.example/drei.ts',
  '',
].join('\n');

/**
 * Removes the sources whose name starts with «E2E », whatever a failed run left behind, and the
 * groups named so (removeGroups).
 */
export async function removeSources(owner: APIRequestContext): Promise<void> {
  const response = await owner.get('/api/v1/admin/live/sources');
  expect(response.status(), await response.text()).toBe(200);
  const { sources } = (await response.json()) as { sources: { id: number; name: string }[] };
  for (const source of sources.filter((item) => item.name.startsWith('E2E '))) {
    await owner.delete(`/api/v1/admin/live/sources/${source.id}`, { headers: CSRF });
  }
  await removeGroups(owner);
}

/**
 * Deletes the channel groups whose name starts with «E2E » (concept 31 package 10): a group
 * outlives its source, so a run leaves the groups of E2E_LIST behind.
 */
async function removeGroups(owner: APIRequestContext): Promise<void> {
  const response = await owner.get('/api/v1/admin/live/groups');
  expect(response.status(), await response.text()).toBe(200);
  const { groups } = (await response.json()) as { groups: { id: number; name: string }[] };
  for (const group of groups.filter((item) => item.name.startsWith('E2E '))) {
    await owner.delete(`/api/v1/admin/live/groups/${group.id}`, { headers: CSRF });
  }
}

/** The id of the group named `name` (the sync made one per group of E2E_LIST). */
export async function groupIdOf(owner: APIRequestContext, name: string): Promise<number> {
  const response = await owner.get('/api/v1/admin/live/groups');
  expect(response.status(), await response.text()).toBe(200);
  const { groups } = (await response.json()) as { groups: { id: number; name: string }[] };
  const group = groups.find((item) => item.name === name);
  expect(group, `group ${name}`).toBeDefined();
  return group!.id;
}

/**
 * The channels of the administration matching `filter`, every page of searchLiveAdminChannels
 * (package 14.4) in the order of numbers.
 */
export async function adminChannels(
  owner: APIRequestContext,
  filter: Record<string, unknown> = {},
): Promise<{ id: number; name: string }[]> {
  const out: { id: number; name: string }[] = [];
  for (;;) {
    const response = await owner.post('/api/v1/admin/live/channels/search', {
      headers: CSRF,
      data: { filter, offset: out.length },
    });
    expect(response.status(), await response.text()).toBe(200);
    const page = (await response.json()) as {
      matching: number;
      channels: { id: number; name: string }[];
    };
    out.push(...page.channels);
    if (page.channels.length === 0 || out.length >= page.matching) return out;
  }
}

/** Puts the channels named in `names` into the group `groupId` too (the bulk action). */
export async function addToGroup(
  owner: APIRequestContext,
  names: string[],
  groupId: number,
): Promise<void> {
  const channels = await adminChannels(owner);
  const ids = channels.filter((channel) => names.includes(channel.name)).map((item) => item.id);
  expect(ids).toHaveLength(names.length);
  const response = await owner.patch('/api/v1/admin/live/channels', {
    headers: CSRF,
    data: { ids, addGroupId: groupId },
  });
  expect(response.status(), await response.text()).toBe(200);
}

/** The names of the channels of the group `groupId`, in its order (package 12). */
export async function groupChannels(owner: APIRequestContext, groupId: number): Promise<string[]> {
  const response = await owner.get(`/api/v1/admin/live/groups/${groupId}/channels`);
  expect(response.status(), await response.text()).toBe(200);
  const { channels } = (await response.json()) as { channels: { name: string }[] };
  return channels.map((channel) => channel.name);
}

/**
 * Puts the channels named in `names` in front of `before` in the group `groupId`, as the
 * administration does (placeLiveGroupChannels, package 12): the operator's order of the group.
 */
export async function placeInGroup(
  owner: APIRequestContext,
  groupId: number,
  names: string[],
  before: string,
): Promise<void> {
  const channels = await adminChannels(owner);
  const idOf = (name: string) => channels.find((channel) => channel.name === name)!.id;
  const response = await owner.post(`/api/v1/admin/live/groups/${groupId}/channels`, {
    headers: CSRF,
    data: { channelIds: names.map(idOf), beforeChannelId: idOf(before), fromGroupId: groupId },
  });
  expect(response.status(), await response.text()).toBe(204);
}

/** Uploads E2E_LIST as a list from a file named `name`; returns the new source's id. */
export async function addListFile(owner: APIRequestContext, name: string): Promise<number> {
  const response = await owner.post('/api/v1/admin/live/sources/file', {
    headers: CSRF,
    multipart: {
      name,
      take: 'all', // before the file: the server reads the parts in order
      file: { name: 'e2e-liste.m3u', mimeType: 'audio/x-mpegurl', buffer: Buffer.from(E2E_LIST) },
    },
  });
  expect(response.status(), await response.text()).toBe(201);
  return ((await response.json()) as { id: number }).id;
}

/** What the viewer pages asked of the HLS playlist (mockPlaylist). */
export interface PlaylistRequests {
  /** The channel ids in the order asked. */
  channels: number[];
  /** The `X-Slouchcat-Player` value of each request. */
  players: (string | undefined)[];
}

/** The answer of the mocked playlist: a status and a problem body. */
export interface PlaylistAnswer {
  status: number;
  body: Record<string, unknown>;
}

/**
 * Answers every HLS playlist request of the page with what `answer` returns for the channel,
 * instead of the server (B.32: e2e plays nothing); records the channels and the player header.
 */
export async function mockPlaylist(
  page: Page,
  answer: (channelId: number) => PlaylistAnswer,
): Promise<PlaylistRequests> {
  const requests: PlaylistRequests = { channels: [], players: [] };
  // A predicate on the path: the playlist address carries the page's codecs as a query.
  const playlist = /^\/api\/v1\/live\/channels\/\d+\/hls\/index\.m3u8$/;
  await page.route(
    (url) => playlist.test(url.pathname),
    async (route) => {
      const request = route.request();
      const channelId = Number(/\/channels\/(\d+)\//.exec(request.url())?.[1]);
      requests.channels.push(channelId);
      requests.players.push(request.headers()['x-slouchcat-player']);
      const { status, body } = answer(channelId);
      await route.fulfill({
        status,
        contentType: 'application/problem+json',
        body: JSON.stringify({ title: 'e2e', status, ...body }),
      });
    },
  );
  return requests;
}

/** A programme as the guide and now and next carry it. */
export interface E2EProgramme {
  title: string;
  start: string;
  end: string;
  subtitle?: string;
  description?: string;
  /** The account's recording of it (concept 32, 14.3), as the server marks it. */
  recording?: { id: string; state: 'planned' | 'waiting' | 'recording'; canEdit?: boolean };
  /** The account's series rule that covers it. */
  seriesRule?: { id: string; canEdit?: boolean };
}

/** Changes to a channel of the real list: logo version, now and next. */
export interface ChannelExtras {
  logoVersion?: string;
  now?: E2EProgramme;
  next?: E2EProgramme;
}

/**
 * Programme data and logos without a programme source (build plan B.32: no real guide address):
 * the real channel list comes from the server and gets `extras` by channel name; the guide
 * answers `programmes` by channel name for every window it is asked; a logo answers a tiny PNG
 * for the names in `logos` and 404 (no logo in the cache) for every other channel.
 */
export async function mockProgrammeData(
  page: Page,
  {
    extras = {},
    programmes = {},
    logos = [],
    dataUntil,
  }: {
    extras?: Record<string, ChannelExtras>;
    programmes?: Record<string, E2EProgramme[]>;
    logos?: string[];
    /** The start of the last programme the server has (E-M25); without it the guide shows 24 hours. */
    dataUntil?: string;
  },
): Promise<{ guideWindows: string[] }> {
  const asked = { guideWindows: [] as string[] };
  const ids = new Map<string, number>();
  await page.route(
    (url) => url.pathname === '/api/v1/live/channels',
    async (route) => {
      const response = await route.fetch();
      const body = (await response.json()) as {
        channels: ({ id: number; name: string } & ChannelExtras)[];
      };
      for (const channel of body.channels) {
        ids.set(channel.name, channel.id);
        Object.assign(channel, extras[channel.name] ?? {});
      }
      await route.fulfill({ response, json: body });
    },
  );
  await page.route(
    (url) => url.pathname === '/api/v1/live/guide',
    async (route) => {
      const url = new URL(route.request().url());
      asked.guideWindows.push(`${url.searchParams.get('from')}/${url.searchParams.get('hours')}`);
      const from = Date.parse(url.searchParams.get('from') ?? '');
      const until = from + Number(url.searchParams.get('hours') ?? 4) * 3_600_000;
      const channels = [...ids].map(([name, id]) => ({
        id,
        programmes: (programmes[name] ?? []).filter(
          (programme) => Date.parse(programme.end) > from && Date.parse(programme.start) < until,
        ),
      }));
      await route.fulfill({ json: { channels, ...(dataUntil ? { dataUntil } : {}) } });
    },
  );
  await page.route('**/api/v1/live/channels/*/logo*', async (route) => {
    const id = Number(/\/channels\/(\d+)\/logo/.exec(route.request().url())?.[1]);
    const name = [...ids].find(([, channelId]) => channelId === id)?.[0];
    if (name !== undefined && logos.includes(name)) {
      await route.fulfill({ status: 200, contentType: 'image/png', body: PIXEL_PNG });
    } else {
      await route.fulfill({
        status: 404,
        contentType: 'application/problem+json',
        body: JSON.stringify({ title: 'e2e', status: 404, code: 'not_found' }),
      });
    }
  });
  return asked;
}

/** A transparent PNG of one pixel. */
const PIXEL_PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgYGBgAAAABQABpfZFQAAAAABJRU5ErkJggg==',
  'base64',
);

/** An instant `minutes` from now as the server writes it. */
export const minutesFromNow = (minutes: number): string =>
  new Date(Date.now() + minutes * 60_000).toISOString();

// --- 14.7: «Gruppen» for hundreds of groups (concept 31 package 14.7) ---------------------------

/** The invented groups of the page «Gruppen» beside the two of E2E_LIST: «E2E Gruppe 01» … */
export const E2E_GROUP_COUNT = 36;

export const e2eGroupName = (index: number): string =>
  `E2E Gruppe ${String(index + 1).padStart(2, '0')}`;

/**
 * Adds E2E_GROUP_COUNT own groups without channels at the end of the order (removeSources deletes
 * them with the other groups named «E2E »).
 */
export async function addGroups(owner: APIRequestContext): Promise<void> {
  for (let index = 0; index < E2E_GROUP_COUNT; index += 1) {
    const response = await owner.post('/api/v1/admin/live/groups', {
      headers: CSRF,
      data: { name: e2eGroupName(index) },
    });
    expect(response.status(), await response.text()).toBe(201);
  }
}

/** The groups named «E2E …» in the order of the administration, with what the page shows. */
export async function e2eGroups(
  owner: APIRequestContext,
): Promise<{ id: number; name: string; channelCount: number; hidden: boolean }[]> {
  const response = await owner.get('/api/v1/admin/live/groups');
  expect(response.status(), await response.text()).toBe(200);
  const { groups } = (await response.json()) as {
    groups: { id: number; name: string; channelCount: number; hidden: boolean }[];
  };
  return groups.filter((group) => group.name.startsWith('E2E '));
}

/**
 * Moves the focus into the row of the group `name` of a list that is one Tab stop (the page
 * «Gruppen»): Tab until the focus is in the table, Home to its first row, ↓ until the row, then Tab
 * to `control` of that row. Each step by keyboard.
 */
export async function focusGroupRow(
  page: Page,
  name: string,
  control: Locator,
  maxTabs = 80,
): Promise<void> {
  const table = page.getByRole('table', { name: 'Gruppen' });
  let inTable = false;
  for (let presses = 0; presses < maxTabs && !inTable; presses += 1) {
    await page.keyboard.press('Tab');
    inTable = await table.evaluate((node) => node.contains(document.activeElement));
  }
  expect(inTable, 'Tab reaches the list of groups').toBe(true);
  await page.keyboard.press('Home');
  const rowName = () =>
    page.evaluate(
      () =>
        document.activeElement
          ?.closest('tr')
          ?.querySelector('th, [role="rowheader"]')
          ?.textContent?.replace(/^\d+/, '') ?? '',
    );
  for (let presses = 0; presses < 400 && !(await rowName()).startsWith(name); presses += 1) {
    await page.keyboard.press('ArrowDown');
  }
  expect(await rowName()).toMatch(new RegExp(`^${name}`));
  for (let presses = 0; presses < 12; presses += 1) {
    if (await control.evaluate((element) => element === document.activeElement)) return;
    await page.keyboard.press('Tab');
  }
  await expect(control).toBeFocused();
}

// Package 14.5 (web: sources and channel list): a big invented list for the page «Senderliste».

/** The groups of BIG_LIST: «XA: E2E Gruppe 01» …, their channels «E2E Kanal 01-01» …. */
export const BIG_GROUPS = 30;
export const BIG_PER_GROUP = 20;

/** The title of group `n` (1-based) of BIG_LIST; the prefix alternates between two codes. */
export const bigGroup = (n: number): string =>
  `${n % 2 === 1 ? 'XA' : 'XB'}: E2E Gruppe ${String(n).padStart(2, '0')}`;

/** A list of BIG_GROUPS × BIG_PER_GROUP channels, every address under `tv.example`. */
export const BIG_LIST = [
  '#EXTM3U',
  ...Array.from({ length: BIG_GROUPS }, (_, g) =>
    Array.from({ length: BIG_PER_GROUP }, (_, i) => {
      const id = `${String(g + 1).padStart(2, '0')}-${String(i + 1).padStart(2, '0')}`;
      return [
        `#EXTINF:-1 tvg-id="e2e.${id}" group-title="${bigGroup(g + 1)}",E2E Kanal ${id}`,
        `https://tv.example/gross/${id}.ts`,
      ];
    }).flat(),
  ).flat(),
  '',
].join('\n');

/** Uploads BIG_LIST as a list from a file with «Auswählen …» (nothing in the offer yet). */
export async function addBigListFile(owner: APIRequestContext, name: string): Promise<number> {
  const response = await owner.post('/api/v1/admin/live/sources/file', {
    headers: CSRF,
    multipart: {
      name,
      take: 'choose',
      file: { name: 'e2e-gross.m3u', mimeType: 'audio/x-mpegurl', buffer: Buffer.from(BIG_LIST) },
    },
  });
  expect(response.status(), await response.text()).toBe(201);
  return ((await response.json()) as { id: number }).id;
}
// End of package 14.5.

// --- Package 14.6 «Sender» (appended): a list of several hundred invented channels ---

/** The groups of offerList, in turn. */
export const OFFER_GROUPS = ['E2E Gruppe A', 'E2E Gruppe B', 'E2E Gruppe C'] as const;

/**
 * A list file with `count` invented channels «E2E Kanal 001» … under `.example` addresses,
 * numbered from 2001, in OFFER_GROUPS in turn; every tenth one carries « HD» (quality facet).
 */
export function offerList(count: number): string {
  const lines = ['#EXTM3U'];
  for (let i = 1; i <= count; i += 1) {
    const n = String(i).padStart(3, '0');
    const group = OFFER_GROUPS[(i - 1) % OFFER_GROUPS.length];
    const name = `E2E Kanal ${n}${i % 10 === 0 ? ' HD' : ''}`;
    lines.push(
      `#EXTINF:-1 tvg-id="e2e.kanal${n}" tvg-chno="${2000 + i}" group-title="${group}",${name}`,
      `https://viele.example/${n}.ts`,
    );
  }
  lines.push('');
  return lines.join('\n');
}

/** Uploads offerList(count) as a list from a file named `name`, everything in the offer. */
export async function addOfferListFile(
  owner: APIRequestContext,
  name: string,
  count: number,
): Promise<number> {
  const response = await owner.post('/api/v1/admin/live/sources/file', {
    headers: CSRF,
    multipart: {
      name,
      take: 'all', // before the file: the server reads the parts in order
      file: {
        name: 'e2e-viele.m3u',
        mimeType: 'audio/x-mpegurl',
        buffer: Buffer.from(offerList(count)),
      },
    },
  });
  expect(response.status(), await response.text()).toBe(201);
  return ((await response.json()) as { id: number }).id;
}

// --- end of package 14.6 ---

// What stays in place (the review of package 14, M4): positions on the screen, never durations.

/** The top of `locator` on the screen, rounded. */
export const topOf = async (locator: Locator) => Math.round((await locator.boundingBox())?.y ?? -1);

/**
 * The control `locator` stands where it stood: `before`, within a pixel of rounding. Soft: a run
 * names every place that moved, not only the first.
 */
export async function expectTop(locator: Locator, before: number, what: string): Promise<void> {
  const after = await topOf(locator);
  expect.soft(Math.abs(after - before), `${what}: ${before} → ${after}`).toBeLessThanOrEqual(1);
}

/** Scrolls the page so that the top of `locator` stands at `y` on the screen. */
export const scrollToY = (locator: Locator, y: number) =>
  locator.evaluate((node, at) => {
    window.scrollBy({ top: node.getBoundingClientRect().top - at, behavior: 'instant' });
  }, y);

/** A box by the pointer: a press on its label (the input itself is visually hidden). */
export const pressBox = (box: Locator) => box.locator('xpath=ancestor::label[1]').click();

/**
 * A press of the pointer where `locator` stands now. Playwright's own click first scrolls a
 * control of a sticky box (the bulk bar) to the box's place in the flow, which no user does.
 */
export async function pointAt(page: Page, locator: Locator): Promise<void> {
  const box = await locator.boundingBox();
  expect(box, 'the control is drawn').not.toBeNull();
  await page.mouse.click(box!.x + box!.width / 2, box!.y + box!.height / 2);
}

// The bulk bar at the bottom of the window (decision of 17 December 2026): what covers the window
// and where the focused row stands, positions only.

/**
 * Where the row with the focus stands: its top and bottom, the bottom of the fixed header and the
 * top of what covers the bottom of the window (the bulk bar or its line, the bar of a draft; the
 * window's bottom without one), and the page's scroll position. Null without a focused row.
 */
export const focusedRowBand = (page: Page) =>
  page.evaluate(() => {
    const row = document.activeElement?.closest('tr');
    if (!row) return null;
    const box = row.getBoundingClientRect();
    const headerBottom = Math.max(
      0,
      ...[...document.querySelectorAll('header')]
        .filter((header) => ['fixed', 'sticky'].includes(getComputedStyle(header).position))
        .map((header) => header.getBoundingClientRect().bottom),
    );
    const covers = [...document.querySelectorAll('[data-bulk-cover] > *, [data-draft-bar]')].map(
      (cover) => cover.getBoundingClientRect().top,
    );
    return {
      place: row.getAttribute('data-place') ?? row.getAttribute('data-row-key'),
      top: Math.round(box.top),
      bottom: Math.round(box.bottom),
      headerBottom: Math.round(headerBottom),
      coverTop: Math.round(Math.min(window.innerHeight, ...covers)),
      scrollY: Math.round(window.scrollY),
    };
  });

/**
 * The focused row stands wholly between the header and what covers the bottom, in each of the
 * next three frames (a correction a frame later would show), within a pixel of rounding.
 */
export async function expectRowInBand(page: Page, what: string): Promise<void> {
  for (let frame = 0; frame < 3; frame += 1) {
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => done(null))));
    const band = await focusedRowBand(page);
    expect(band, `${what}: a focused row`).not.toBeNull();
    expect
      .soft(band!.top, `${what}, frame ${frame}: ${JSON.stringify(band)}`)
      .toBeGreaterThanOrEqual(band!.headerBottom - 1);
    expect
      .soft(band!.bottom, `${what}, frame ${frame}: ${JSON.stringify(band)}`)
      .toBeLessThanOrEqual(band!.coverTop + 1);
  }
}

/**
 * The place a key sends the focus to from the focused row, as DataTable counts it: ↑/↓ one row
 * (the list's edge keeps it), Home and End the first and last row, Page up/down as many rows as
 * fill 80 % of the window (or `pageStep` rows, for a list with its own step). Null without a
 * focused row with a place.
 */
const expectedPlace = (page: Page, key: string, pageStep?: number) =>
  page.evaluate(
    ([pressed, step]) => {
      const row = document.activeElement?.closest<HTMLElement>('tr[data-place]');
      if (!row) return null;
      const index = Number(row.dataset.place);
      const table = row.closest('table');
      const total = table?.getAttribute('aria-rowcount');
      const count = total
        ? Number(total) - 1
        : (row.closest('tbody')?.querySelectorAll('tr[data-place]').length ?? 0);
      const page =
        step ??
        Math.max(
          1,
          Math.floor((window.innerHeight * 0.8) / Math.max(1, row.getBoundingClientRect().height)),
        );
      const next: Record<string, number> = {
        ArrowDown: Math.min(count - 1, index + 1),
        ArrowUp: Math.max(0, index - 1),
        Home: 0,
        End: count - 1,
        PageDown: Math.min(count - 1, index + page),
        PageUp: Math.max(0, index - page),
      };
      return String(next[pressed] ?? index);
    },
    [key, pageStep] as const,
  );

/**
 * Presses `key` in a table, waits until the focus stands on the row the key sends it to (a row
 * not drawn takes it once it is there; at the list's edge it stays), then the focused row stands
 * in the band.
 */
export async function pressInBand(
  page: Page,
  key: string,
  what: string,
  pageStep?: number,
): Promise<void> {
  const expected = await expectedPlace(page, key, pageStep);
  expect(expected, `${what}: a focused row before the key`).not.toBeNull();
  await page.keyboard.press(key);
  // (On the way to a row not drawn the focus may fall to the page for a moment.)
  await expect
    .poll(async () => (await focusedRowBand(page))?.place, `${what}: the focus on row ${expected}`)
    .toBe(expected);
  await expectRowInBand(page, what);
}

/** The page's scroll position, rounded. */
export const scrollYOf = (page: Page) => page.evaluate(() => Math.round(window.scrollY));

/** The page's scroll position one frame on (a scroll a frame after a press shows). */
const scrollYNextFrame = (page: Page) =>
  page.evaluate(
    () =>
      new Promise<number>((done) => requestAnimationFrame(() => done(Math.round(window.scrollY)))),
  );

/** Whether `locator` stands whole in the window, below the app's header. */
export const inWindow = (locator: Locator) =>
  locator.evaluate((node) => {
    const box = node.getBoundingClientRect();
    const header = document.querySelector('header')?.getBoundingClientRect().bottom ?? 0;
    return box.top >= header && box.bottom <= window.innerHeight;
  });

/**
 * From the very end of the page with the room of a bar that went: scrolls up in steps of 24 px
 * until the room is gone and three steps more. Each step moves the page by exactly its 24 px; a
 * page that got shorter by more than what lay below the window would clamp the scroll position
 * (review 4, M-1). Positions only.
 */
export async function scrollUpFromEnd(page: Page, what: string): Promise<void> {
  const room = () =>
    page.evaluate(
      () =>
        document
          .querySelector<HTMLElement>('[data-bulk-dock]')
          ?.style.getPropertyValue('--bulk-dock-room') ?? '',
    );
  expect(await room(), `${what}: room left at the end`).not.toBe('0px');
  let after = 3;
  for (let step = 0; step < 200 && after > 0; step += 1) {
    const start = await scrollYNextFrame(page);
    await page.evaluate(() => window.scrollBy({ top: -24, behavior: 'instant' }));
    expect(start - (await scrollYNextFrame(page)), `${what}: step ${step + 1} from ${start}`).toBe(
      24,
    );
    if ((await room()) === '0px') after -= 1;
  }
  expect(await room(), `${what}: the room is gone`).toBe('0px');
}

/**
 * Scrolls the page to its very end; again while the end moves away (a virtual list measures the
 * rows it draws there, taller than their estimate), until it stays there over three frames.
 */
export async function scrollToEnd(page: Page): Promise<void> {
  for (let round = 0; round < 5; round += 1) {
    await page.evaluate(async () => {
      const frame = () => new Promise((done) => requestAnimationFrame(() => done(null)));
      const end = () => document.documentElement.scrollHeight - window.innerHeight;
      let still = 0;
      for (let frames = 0; frames < 240 && still < 3; frames += 1) {
        if (window.scrollY < end() - 1) {
          window.scrollTo({ top: end(), behavior: 'instant' });
          still = 0;
        } else still += 1;
        await frame();
      }
    });
    // Rows drawn after the jump are measured late and may make the page longer again: once the
    // list is settled, still at the end, or to the end once more.
    await settleList(page);
    const atEnd = await page.evaluate(
      () => window.scrollY >= document.documentElement.scrollHeight - window.innerHeight - 1,
    );
    if (atEnd) return;
  }
}

/**
 * Waits for a settled virtual list before positions are measured, by a condition: the fonts
 * loaded, then `scrollHeight`, `scrollY`, the set of drawn rows (`tr[data-place]`) and the height
 * of each drawn row the same over five frames in a row. After a far jump TanStack Virtual measures
 * the rows it just drew in later ResizeObserver rounds (Firefox schedules them after layout) and
 * corrects `scrollY` by each difference for rows above the window; a measurement taken meanwhile
 * sees a scroll that no click caused (review 5b, point 6). This is not a raised timeout: the frame
 * limit only ends a wait that never settles, and then the test fails here, saying so.
 */
export async function settleList(page: Page): Promise<void> {
  const settled = await page.evaluate(async () => {
    await document.fonts.ready;
    const frame = () => new Promise((done) => requestAnimationFrame(() => done(null)));
    const signature = () =>
      [
        document.documentElement.scrollHeight,
        window.scrollY,
        ...[...document.querySelectorAll<HTMLElement>('tr[data-place]')].map(
          (row) => `${row.dataset.place}:${row.getBoundingClientRect().height}`,
        ),
      ].join('|');
    let last = signature();
    let still = 0;
    for (let frames = 0; frames < 600 && still < 5; frames += 1) {
      await frame();
      const now = signature();
      still = now === last ? still + 1 : 0;
      last = now;
    }
    return still >= 5;
  });
  expect(settled, 'the virtual list settles (five frames without a change)').toBe(true);
}

/**
 * Waits until the page has stopped scrolling by itself (a virtual list measuring the rows it just
 * drew): the scroll position the same over three frames. Before a measurement, not after one.
 */
export async function settle(page: Page): Promise<void> {
  await page.evaluate(async () => {
    const frame = () => new Promise((done) => requestAnimationFrame(() => done(null)));
    let last = window.scrollY;
    let still = 0;
    for (let frames = 0; frames < 120 && still < 3; frames += 1) {
      await frame();
      still = window.scrollY === last ? still + 1 : 0;
      last = window.scrollY;
    }
  });
}

/**
 * From the focused row Tab into `bar` and Shift+Tab back into the row: no press scrolls the page
 * (QA D5: Chromium scrolled 378 px per Shift+Tab into the bar on top).
 */
export async function expectBarStaysOnFocus(page: Page, bar: Locator, what: string): Promise<void> {
  // A row just brought into view may still settle: that ends first.
  await settle(page);
  const start = await scrollYOf(page);
  const row = (await focusedRowBand(page))?.place;
  const inBar = () => bar.evaluate((node) => node.contains(document.activeElement));
  let presses = 0;
  for (; presses < 16 && !(await inBar()); presses += 1) {
    await page.keyboard.press('Tab');
    expect.soft(await scrollYNextFrame(page), `${what}: Tab ${presses + 1}`).toBe(start);
  }
  expect(await inBar(), `${what}: Tab reaches the bar`).toBe(true);
  for (let back = 0; back < 16 && (await focusedRowBand(page)) === null; back += 1) {
    await page.keyboard.press('Shift+Tab');
    expect.soft(await scrollYNextFrame(page), `${what}: Shift+Tab ${back + 1}`).toBe(start);
  }
  expect((await focusedRowBand(page))?.place, `${what}: back in the row`).toBe(row);
}

/**
 * What a bulk action or a row did stands at the bottom, in the bar's place (BulkDock's status,
 * Marco's decision of 17 December 2026 «unten, am Platz der Leiste»): visible in the lower half of
 * the window. Nothing in the list moves when it comes or when «Schliessen» takes it away: `row`
 * keeps its place on the screen (rounding: 1 px) and the page does not scroll. `measured` is what
 * was read just before the action; `close` reaches and presses «Schliessen» (by pointer or by
 * keyboard), measured again just before the press, since Tab may pass a control that scrolls.
 */
export async function expectResultAtBottom(
  page: Page,
  text: RegExp | string,
  row: Locator,
  measured: { top: number; scrollY: number },
  close: { reach?: (button: Locator) => Promise<void>; press: (button: Locator) => Promise<void> },
): Promise<void> {
  // The dock's own line (the bar has a status of its own further in).
  const status = page.locator('[data-bulk-dock] > div > div > p[role="status"]');
  await expect(status).toHaveText(text);
  await expect(status).toBeInViewport();
  const box = await status.boundingBox();
  const height = page.viewportSize()?.height ?? 0;
  expect
    .soft(box!.y, 'the line stands in the lower half of the window')
    .toBeGreaterThan(height / 2);
  // The page's line above the tabs says nothing of it (said once, at the bottom).
  await expect(page.getByText(text)).toHaveCount(1);
  await expectInPlace(page, row, measured, 'as the line comes');

  const button = page.locator('[data-bulk-dock]').getByRole('button', { name: 'Schliessen' });
  // By pointer nothing comes between: the place read before the action is the measure still (a
  // late move, e.g. from the reload, would show). By keyboard the way to «Schliessen» may pass a
  // control that scrolls («Sender ordnen»): measured again just before the press.
  let before = measured;
  if (close.reach) {
    await close.reach(button);
    await settle(page);
    before = await measurePlace(page, row);
  }
  await close.press(button);
  await expect(status).toHaveText('');
  await expectInPlace(page, row, before, 'as «Schliessen» takes the line away');
}

async function expectInPlace(
  page: Page,
  row: Locator,
  measured: { top: number; scrollY: number },
  when: string,
): Promise<void> {
  await settle(page);
  const top = await topOf(row);
  expect
    .soft(
      Math.abs(top - measured.top),
      `the acted row stays where it stood ${when}: ${top}, was ${measured.top}`,
    )
    .toBeLessThanOrEqual(1);
  expect.soft(await scrollYOf(page), `the page does not scroll ${when}`).toBe(measured.scrollY);
}

/** The place of `row` on the screen and the page's scroll, read just before an action. */
export const measurePlace = async (page: Page, row: Locator) => ({
  top: await topOf(row),
  scrollY: await scrollYOf(page),
});
