import type { Page, Route } from '@playwright/test';
import type { components } from '@slouchcat/api-client';

// Stubs of live TV for viewers (concept 28, contract 1.46.0) for the live-* specs: the pages run
// against Playwright routes until the viewer services are wired to the server (P10a, P10b). Every
// channel is made up; no logo, no address, no provider. The pages of channels and the facets
// (groups since contract 1.48.0) are checked against the contract's schemas (`satisfies`, tsc of
// web:check:fast); live-groups-server.spec.ts runs the same pages against the real server.

export interface StubChannel {
  id: number;
  number?: number;
  name: string;
  country?: string;
  language?: string;
  categories?: components['schemas']['LiveChannel']['categories'];
  state: 'ok' | 'disturbed' | 'unknown';
  favorite: boolean;
  logo: { url: string };
  /** The visible groups of the channel (contract 1.48.0); absent on a server without groups. */
  groupIds?: number[];
}

/** A visible group of the stubs, named like the simulator's `group-title`s (stage 1b). */
export interface StubGroup {
  id: number;
  name: string;
}

/** A made-up channel; without a logo hash the page shows the initials and asks for nothing. */
export function channel(id: number, overrides: Partial<StubChannel> = {}): StubChannel {
  return {
    id,
    number: id,
    name: `Testkanal ${id}`,
    country: id % 2 === 0 ? 'DE' : 'CH',
    language: 'de',
    categories: id % 3 === 0 ? ['news'] : ['general'],
    state: 'ok',
    favorite: false,
    logo: { url: `/api/v1/live/images/channel/${id}/w256` },
    ...overrides,
  };
}

/** What a stub saw: method, path with query, and the JSON body. */
export interface Call {
  method: string;
  url: string;
  body: unknown;
}

/**
 * The effective right «Live-TV» of the active profile as the server would answer it: patches
 * `SessionInfo.live` of the real session and the entry `livetv` of «Meine Medien».
 */
export async function liveRight(page: Page, tv: boolean, channels = 16): Promise<void> {
  await page.route('**/api/v1/auth/session', async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as Record<string, unknown> | null;
    if (body && typeof body === 'object' && body.profile) {
      body.live = tv ? { tv: true } : { tv: false, reason: 'profile_not_allowed' };
    }
    await route.fulfill({ response, json: body });
  });
  await page.route('**/api/v1/my-media', async (route) => {
    const response = await route.fetch();
    const entries = ((await response.json()) as { key: string }[]).filter(
      (entry) => entry.key !== 'livetv',
    );
    if (tv) entries.splice(1, 0, { id: 'livetv', key: 'livetv', count: channels } as never);
    await route.fulfill({ response, json: entries });
  });
}

/**
 * Routes every `/api/v1/live/**` request of the viewer to `handler`; what it does not answer is a
 * 404 problem, as the server answers without the right. The calls are recorded.
 */
export async function stubViewer(
  page: Page,
  handler: (method: string, path: string, url: URL, body: unknown, route: Route) => unknown,
): Promise<Call[]> {
  const calls: Call[] = [];
  await page.route('**/api/v1/live/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.replace(/^\/api\/v1\/live/, '');
    let body: unknown = null;
    try {
      body = request.postDataJSON();
    } catch {
      body = null;
    }
    calls.push({ method: request.method(), url: `${path}${url.search}`, body });
    if (path.startsWith('/images/')) {
      await route.fulfill({ status: 404 });
      return;
    }
    const answer = await handler(request.method(), path, url, body, route);
    if (answer === undefined) {
      await route.fulfill({
        status: 404,
        contentType: 'application/problem+json',
        json: { type: 'about:blank', title: 'not found', status: 404, code: 'not_found' },
      });
    } else if (answer !== 'handled') {
      await route.fulfill(
        typeof answer === 'number' ? { status: answer } : { json: answer as object },
      );
    }
  });
  return calls;
}

/** A page of `listLiveChannels` from a list of channels, with search, favourites and paging. */
export function channelPage(all: readonly StubChannel[], url: URL) {
  const q = url.searchParams.get('q')?.toLowerCase();
  const countries = url.searchParams.getAll('country');
  const favorites = url.searchParams.get('favorites') === 'true';
  const groups = url.searchParams.getAll('group').map(Number);
  const offset = Number(url.searchParams.get('offset') ?? 0);
  const limit = Number(url.searchParams.get('limit') ?? 100);
  const matching = all.filter(
    (entry) =>
      (!q || entry.name.toLowerCase().includes(q) || String(entry.number) === q) &&
      (countries.length === 0 || countries.includes(entry.country ?? '')) &&
      (!favorites || entry.favorite) &&
      (groups.length === 0 || groups.some((id) => entry.groupIds?.includes(id))),
  );
  return {
    items: matching.slice(offset, offset + limit),
    total: matching.length,
    offset,
  } satisfies components['schemas']['LiveChannelPage'];
}

/**
 * The facets of `getLiveChannelFacets` for a list of channels; with `groups` (contract 1.48.0)
 * also the visible groups that hold a channel of the list, in their order.
 */
export function facets(all: readonly StubChannel[], groups?: readonly StubGroup[]) {
  const count = (values: string[]) =>
    [...new Set(values)].map((value) => ({
      value,
      count: values.filter((entry) => entry === value).length,
    }));
  return {
    country: count(all.map((entry) => entry.country ?? '')),
    language: count(all.map((entry) => entry.language ?? '')),
    category: count(all.flatMap((entry) => entry.categories ?? [])),
    ...(groups && {
      group: groups
        .map((group) => ({
          ...group,
          count: all.filter((entry) => entry.groupIds?.includes(group.id)).length,
        }))
        .filter((group) => group.count > 0),
    }),
  } satisfies components['schemas']['LiveChannelFacets'];
}

export const SESSION = '01JC0000000000000000000000';

/** A live session as `createLiveSession` and `tuneLiveSession` answer it. */
export function liveSession(
  of: StubChannel,
  tune: number,
  overrides: Record<string, unknown> = {},
): Record<string, unknown> {
  return {
    id: SESSION,
    kind: 'live',
    tune,
    playlistUrl: `/api/v1/live/play/${SESSION}/${tune}/index.m3u8?lt=stub`,
    heartbeatSeconds: 10,
    state: 'live',
    startPosition: 2,
    channel: of,
    decision: { path: 'original' },
    tracks: {
      audio: [
        { index: 0, language: 'de', codec: 'aac', channels: 2 },
        { index: 1, language: 'en', codec: 'aac', channels: 2 },
      ],
      subtitles: [],
      qualities: ['auto', 'original', '720p'],
    },
    ...overrides,
  };
}
