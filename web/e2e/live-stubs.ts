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
  state: components['schemas']['LiveChannelState'];
  favorite: boolean;
  logo: { url: string };
  /** The visible groups of the channel (contract 1.48.0); absent on a server without groups. */
  groupIds?: number[];
  /** The channel has programme data (contract 1.49.0); absent on an older server. */
  hasEpg?: boolean;
  /** What runs now and next (contract 1.49.0, `listLiveChannels` with `now=true`). */
  now?: StubProgramme;
  next?: StubProgramme;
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

// ---- The programme guide (contract 1.49.0, stage 2) ----------------------------------------------
// Programmes are made up and placed around a fixed clock of the test (`page.clock`), so a grid,
// a running programme and its progress never depend on when the test runs.

export type StubProgramme = components['schemas']['LiveProgrammeBrief'];
type ProgrammeCard = components['schemas']['LiveProgrammeCard'];

export const MINUTE = 60_000;

/** 8 hex digits of a title, as the server's ref names them (OT-28-31); any stable value will do. */
function titleHash(title: string): string {
  let hash = 0x811c9dc5;
  for (const char of title) hash = Math.imul(hash ^ (char.codePointAt(0) ?? 0), 0x01000193) >>> 0;
  return hash.toString(16).padStart(8, '0');
}

/** A programme of a channel: `start` and `stop` in Unix milliseconds. */
export function programme(
  channelId: number,
  title: string,
  start: number,
  stop: number | undefined,
  extra: Partial<StubProgramme> = {},
): StubProgramme {
  return {
    ref: `${channelId}-${start}-${titleHash(title)}`,
    title,
    start,
    ...(stop === undefined ? { flags: ['end_unknown'] } : { stop }),
    ...extra,
  } satisfies StubProgramme;
}

/** The channel of a programme's ref. */
export const channelOfRef = (ref: string) => Number(ref.split('-')[0]);

/** The programmes of the channels, by channel id. */
export type Schedule = ReadonlyMap<number, readonly StubProgramme[]>;

/** A page of `getLiveGuide`: the programmes of each channel that touch the window. */
export function guidePage(all: readonly StubChannel[], schedule: Schedule, url: URL) {
  const from = Number(url.searchParams.get('from'));
  const to = Number(url.searchParams.get('to'));
  const page = channelPage(all, url);
  return {
    from,
    to,
    total: page.total,
    offset: page.offset,
    rows: page.items.map((entry) => ({
      channel: { ...entry, hasEpg: entry.hasEpg ?? true },
      programmes: (schedule.get(entry.id) ?? []).filter(
        (item) => item.start < to && (item.stop ?? Infinity) > from,
      ),
    })),
  } satisfies components['schemas']['LiveGuide'];
}

/** A programme with its channel, as the rows of the start page and the search hits carry it. */
export function card(of: StubChannel, item: StubProgramme, genres?: string[]): ProgrammeCard {
  return { ...item, channel: of, ...(genres && { genres }) } satisfies ProgrammeCard;
}

/** The day of a channel (`listLiveChannelProgrammes`): programmes and the gaps between them. */
export function dayProgramme(of: StubChannel, schedule: Schedule, day: string, dayStart: number) {
  const dayEnd = dayStart + 24 * 60 * MINUTE;
  const items = (schedule.get(of.id) ?? []).filter(
    (item) => item.start < dayEnd && (item.stop ?? item.start) > dayStart,
  );
  const entries: components['schemas']['LiveDayEntry'][] = [];
  let edge = dayStart;
  for (const item of items) {
    if (item.start > edge) entries.push({ gapFrom: edge, gapTo: item.start });
    entries.push({ programme: item });
    edge = Math.max(edge, item.stop ?? item.start);
  }
  if (items.length > 0 && edge < dayEnd) entries.push({ gapFrom: edge, gapTo: dayEnd });
  return {
    channel: of,
    day,
    tz: 'Europe/Zurich',
    hasEpg: of.hasEpg ?? items.length > 0,
    entries,
  } satisfies components['schemas']['LiveDayProgramme'];
}

/** The details of a programme (`getLiveProgramme`). */
export function programmeDetails(
  of: StubChannel,
  item: StubProgramme,
  now: number,
  extra: Partial<components['schemas']['LiveProgramme']> = {},
) {
  const state = (item.stop ?? Infinity) <= now ? 'past' : item.start <= now ? 'live' : 'upcoming';
  return {
    ...item,
    channel: of,
    state,
    actions: { watch: state === 'live', remind: state === 'upcoming' && of.hasEpg !== false },
    ...extra,
  } satisfies components['schemas']['LiveProgramme'];
}

/** A reminder of the active profile (`LiveReminder`). */
export function reminder(
  id: string,
  of: StubChannel,
  item: StubProgramme,
  leadMinutes: components['schemas']['LiveReminderLead'] = 5,
  extra: Partial<components['schemas']['LiveReminder']> = {},
) {
  return {
    id,
    leadMinutes,
    remindAt: item.start - leadMinutes * MINUTE,
    state: 'planned',
    matchState: 'exact',
    programme: item,
    channel: of,
    ...extra,
  } satisfies components['schemas']['LiveReminder'];
}

/** A page of `listLiveReminders`. */
export const reminderPage = (items: components['schemas']['LiveReminder'][]) =>
  ({ items, total: items.length, offset: 0 }) satisfies components['schemas']['LiveReminderPage'];

// ---- The recordings (contract 1.52.0, stage 5) ---------------------------------------------------
// Made-up recordings of the active profile for live-recordings*.spec.ts (P14); the pages run
// against these routes until the services are wired (P12, live-recordings-server.spec.ts).

type RecordingBrief = components['schemas']['LiveRecordingBrief'];
type RecordingState = components['schemas']['LiveRecordingState'];

/**
 * The effective rights of the active profile in live TV (contract 1.52.0): patches
 * `SessionInfo.live` of the real session like `liveRight`, with «Aufnahmen» and LS-14.
 */
export async function liveRights(
  page: Page,
  rights: { tv: boolean; recordings?: boolean; profileRecordings?: boolean },
): Promise<void> {
  await page.route('**/api/v1/auth/session', async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as Record<string, unknown> | null;
    if (body && typeof body === 'object' && body.profile) {
      body.live = {
        ...(rights.tv ? { tv: true } : { tv: false, reason: 'account_not_allowed' }),
        recordings: rights.recordings ?? false,
        profileRecordings: rights.profileRecordings ?? false,
      } satisfies components['schemas']['LiveRights'];
    }
    await route.fulfill({ response, json: body });
  });
}

/** Every action the owning profile has on a finished recording. */
const OWN_ACTIONS: RecordingBrief['actions'] = {
  play: true,
  resume: false,
  delete: true,
  stop: false,
  extend: false,
  edit: false,
  retention: true,
};

/** A recording of the active profile; `start` and `end` are the core of the programme. */
export function recording(
  id: string,
  title: string,
  start: number,
  end: number | undefined,
  extra: Partial<RecordingBrief> = {},
): RecordingBrief {
  return {
    id,
    kind: 'single',
    state: 'completed',
    rev: 1,
    createdAt: start - 24 * 60 * MINUTE,
    actions: OWN_ACTIONS,
    title,
    channelId: 1,
    channelName: 'Testkanal 1',
    channelNumber: 1,
    start,
    ...(end !== undefined && { end }),
    preMinutes: 2,
    postMinutes: 10,
    bytes: 4_100_000_000,
    retention: { mode: 'unlimited' },
    ...extra,
  } satisfies RecordingBrief;
}

/**
 * A page of `listLiveRecordings` with the numbers of the filter bar, filtered like the server:
 * `ruleId` keeps the rows of one rule (LS-08 `?series=`); the library carries the stacks
 * `series` of the rules (contract 1.53.0).
 */
export function recordingPage(
  all: readonly RecordingBrief[],
  url: URL,
  series: readonly components['schemas']['LiveRecordingSeries'][] = [],
) {
  const upcoming = url.searchParams.get('view') === 'upcoming';
  const ruleId = url.searchParams.get('ruleId');
  const view = all.filter(
    (row) =>
      (ruleId === null || row.ruleId === ruleId) &&
      (upcoming
        ? ['scheduled', 'suspended', 'waiting'].includes(row.state)
        : !['scheduled', 'suspended'].includes(row.state)),
  );
  const states = url.searchParams.getAll('state') as RecordingState[];
  const items = states.length > 0 ? view.filter((row) => states.includes(row.state)) : view;
  const count = (wanted: RecordingState[]) =>
    view.filter((row) => wanted.includes(row.state)).length;
  const offset = Number(url.searchParams.get('offset') ?? 0);
  const limit = Number(url.searchParams.get('limit') ?? 50);
  return {
    items: items.slice(offset, offset + limit),
    total: items.length,
    offset,
    counts: {
      all: view.length,
      recording: count(['waiting', 'recording', 'recording_gap']),
      completed: count(['completed']),
      incomplete: count(['incomplete']),
      failed: count(['failed']),
    },
    ...(!upcoming && series.length > 0 && { series: [...series] }),
  } satisfies components['schemas']['LiveRecordingPage'];
}

// ---- The rules (contract 1.53.0, stage 6) --------------------------------------------------------
// Made-up series and recurring rules of the active profile for live-rules*.spec.ts (P9, P10); the
// pages run against these routes, P7 runs them against the server.

type Rule = components['schemas']['LiveRule'];

/** Every action the owning profile has on a series. */
const RULE_ACTIONS: Rule['actions'] = { edit: true, delete: true, clearEpisodes: true };

/** A rule of the active profile: a series of «Testkanal 1» unless `extra` says otherwise. */
export function liveRule(id: string, name: string, extra: Partial<Rule> = {}): Rule {
  return {
    id,
    kind: 'series',
    name,
    state: 'active',
    updatedAt: 1_764_000_000_000,
    actions: RULE_ACTIONS,
    channelId: 1,
    channelName: 'Testkanal 1',
    allChannels: false,
    preMinutes: 2,
    postMinutes: 10,
    tz: 'Europe/Zurich',
    episodesDetectable: true,
    firstRunDetectable: true,
    limitReached: false,
    counts: { scheduled: 0, recordings: 0, bytes: 0 },
    ...extra,
  } satisfies Rule;
}

/** A page of `listLiveRecordingRules`, filtered by `kind` like the server; without the details. */
export function rulePage(all: readonly Rule[], url: URL) {
  const kind = url.searchParams.get('kind');
  const items = all
    .filter((rule) => kind === null || rule.kind === kind)
    .map((rule) => {
      const listed = { ...rule };
      delete listed.upcoming;
      delete listed.skipped;
      return listed;
    });
  const offset = Number(url.searchParams.get('offset') ?? 0);
  const limit = Number(url.searchParams.get('limit') ?? 50);
  return {
    items: items.slice(offset, offset + limit),
    total: items.length,
    offset,
  } satisfies components['schemas']['LiveRulePage'];
}
