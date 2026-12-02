import type { Page, Route } from '@playwright/test';
import type { components } from '@slouchcat/api-client';

// Stubs of the live TV administration (concept 28, contract 1.51.0) for the admin-live specs: the
// pages run against Playwright routes until the services are wired to the server (P10a). Every
// name and host is made up (`.invalid`, `example.*`); nothing here is a real channel or provider.
// The sources, runs, rows, groups, duplicates and the 409 of «Nummern vergeben» are checked
// against the contract's schemas (`satisfies`, tsc of web:check:fast), so they cannot drift from
// the server; live-groups-server.spec.ts runs stage 1b against the real one.

/** The contract's schemas: the stubs of stage 1b are checked against them (`satisfies`). */
type Schemas = components['schemas'];

const NOW = Date.now();
export const minutesAgo = (minutes: number) => NOW - minutes * 60_000;

export const containmentUnavailable = {
  state: 'unavailable',
  reason: 'landlock_missing',
  consequence: 'original_only',
} as const;

/**
 * The network of the container (stage H, `LiveOverview.network`): bridge mode, two interfaces of
 * the test range, the second without multicast. Addresses are test values, never chosen (`17`).
 */
type Network = NonNullable<Schemas['LiveOverview']['network']>;

export function network(
  options: { mode?: Network['mode']; multicastSuspectMissing?: boolean } = {},
) {
  return {
    mode: options.mode ?? 'bridge',
    interfaces: [
      { name: 'eth0', addresses: ['192.168.1.5'], multicast: true },
      { name: 'eth1', addresses: ['10.0.0.5'], multicast: false },
    ],
    multicastSuspectMissing: options.multicastSuspectMissing ?? false,
  } satisfies Network;
}

export function overview(
  options: {
    hasSource?: boolean;
    containment?: Schemas['LiveOverview']['containment'];
    network?: Schemas['LiveOverview']['network'];
    localTargets?: number;
    localTargetSources?: number;
  } = {},
) {
  const hasSource = options.hasSource ?? true;
  return {
    counts: {
      sources: hasSource ? 2 : 0,
      channels: hasSource ? 412 : 0,
      activeChannels: hasSource ? 398 : 0,
      ingests: hasSource ? 3 : 0,
      viewers: hasSource ? 7 : 0,
      transcodes: hasSource ? 2 : 0,
      disturbed: hasSource ? 1 : 0,
      ...(options.localTargets !== undefined
        ? {
            localTargets: options.localTargets,
            localTargetSources: options.localTargetSources ?? 0,
          }
        : {}),
    },
    attention: hasSource
      ? [
          {
            kind: 'channel_disturbed',
            channelId: 15,
            channelName: 'Testkanal Info',
            since: minutesAgo(29),
          },
          {
            kind: 'source_import_failed',
            sourceId: 2,
            sourceName: 'Beispielanbieter Xtream',
            code: 'timeout',
            since: minutesAgo(200),
          },
        ]
      : [],
    resources: hasSource
      ? { cpuPct: 31, ramBytes: 2_100_000_000, ringBytes: 96 * 1024 * 1024 }
      : {},
    setup: { hasSource, hasChannels: hasSource, accountsEnabled: hasSource ? 1 : 0 },
    containment: options.containment ?? { state: 'available' },
    ...(options.network ? { network: options.network } : {}),
  } satisfies Schemas['LiveOverview'];
}

export const config = {
  reception: {
    graceSeconds: 30,
    maxIngests: 8,
    ringBudgetMb: 512,
    effectiveRingBudgetMb: 512,
    maxSessions: 16,
    transcodeSharePct: 50,
  },
  monitoring: { alertAfterMinutes: 10, alertUsedOnly: true },
  // Programme data (stage 2, contract 1.49.0): the defaults of 09 2.6, 2.7 and 9.
  epg: { days: 7, lookbackHours: 24, programmeImages: true },
} satisfies Schemas['LiveConfig'];

export const ingests = [
  {
    channelId: 1,
    channelName: 'Testkanal Eins',
    number: 1,
    source: { sourceName: 'Kabel Beispiel', rank: 1, site: 'https://iptv.example.invalid' },
    state: 'running',
    reasons: ['viewer'],
    since: minutesAgo(101),
    viewers: 2,
    params: {
      video: { codec: 'h264', width: 1920, height: 1080, fps: 50, interlaced: true },
      audio: [{ codec: 'aac', channels: 2, language: 'de' }],
      bitrateKbps: 7400,
    },
    transcodes: { direct: 2, transcoded: 0, hardware: 'QSV' },
    ringBytes: 12_000_000,
    viewersDetail: [
      {
        accountEmail: 'owner@example.test',
        profileName: 'Anna',
        deviceName: 'Wohnzimmer',
        mode: 'original',
      },
      // The picture without its sound (contract 1.46.0): the sound needs a transcode.
      {
        accountEmail: 'gast@example.test',
        profileName: 'Gast',
        mode: 'original',
        audioOmitted: 'containment_unavailable',
      },
    ],
  },
  {
    channelId: 15,
    channelName: 'Testkanal Info',
    number: 15,
    source: { sourceName: 'Kabel Beispiel', rank: 2, site: 'https://backup.example.invalid:8443' },
    state: 'reconnecting',
    attempt: { n: 2, of: 5 },
    reasons: ['viewer'],
    since: minutesAgo(5),
    viewers: 1,
    error: 'timeout',
  },
];

/**
 * A receiver of a multicast group over RTP in the home network (stage H, `LiveIngest.udp`): its
 * counters so far, with a receive buffer the host's rmem_max limited (12 4.10, R-H5).
 */
export const udpIngest = {
  channelId: 31,
  channelName: 'Testkanal Multicast',
  number: 31,
  source: { sourceName: 'Heimnetz Beispiel', rank: 1, site: 'rtp://239.10.0.1:5000' },
  state: 'running',
  reasons: ['viewer'],
  since: minutesAgo(12),
  viewers: 1,
  udp: {
    datagrams: 99_900,
    lost: 100,
    late: 4,
    floodDropped: 0,
    foreignDropped: 7,
    invalidDropped: 2,
    receiveBuffer: 425_984,
  },
};

export const sources = [
  {
    id: 1,
    kind: 'm3u_url',
    name: 'Kabel Beispiel',
    enabled: true,
    site: 'https://iptv.example.invalid',
    hasCredentials: false,
    headerNames: ['Referer'],
    hasCustomUserAgent: false,
    origins: [],
    newChannelsEnabled: true,
    takeGroups: true,
    takeNumbers: true,
    refresh: { everyMinutes: 0 },
    importState: 'ok',
    lastImportAt: minutesAgo(60),
    accessState: 'ok',
    running: { viewers: 3 },
    counts: { channels: 412, active: 398, missing: 1, groups: 18, orphans: 41, orphanFavorites: 2 },
  },
  {
    id: 2,
    kind: 'xtream',
    name: 'Beispielanbieter Xtream',
    enabled: true,
    site: 'http://xtream.example.invalid:8080',
    hasCredentials: true,
    headerNames: [],
    hasCustomUserAgent: false,
    origins: [],
    newChannelsEnabled: true,
    takeGroups: true,
    takeNumbers: true,
    refresh: { everyMinutes: 0 },
    importState: 'failed',
    importError: 'timeout',
    lastImportAt: minutesAgo(200),
    accessState: 'ok',
    runtime: { singleStream: { since: minutesAgo(10), until: minutesAgo(-20) } },
    counts: { channels: 120, active: 120, missing: 0, groups: 4, orphans: 120, orphanFavorites: 0 },
  },
] satisfies Schemas['LiveSource'][];

/**
 * A source in the home network (stage H): a multicast stream with two confirmed groups, one of
 * them from a hostname, listening on eth0, and a list whose entries point outside its targets.
 */
export const homeSource = {
  id: 4,
  kind: 'm3u_url',
  name: 'Heimnetz Beispiel',
  enabled: true,
  site: 'https://iptv.example.invalid',
  hasCredentials: false,
  headerNames: [],
  hasCustomUserAgent: false,
  origins: [],
  newChannelsEnabled: true,
  takeGroups: true,
  takeNumbers: true,
  refresh: { everyMinutes: 0 },
  importState: 'ok',
  lastImportAt: minutesAgo(30),
  accessState: 'ok',
  running: { viewers: 2 },
  counts: { channels: 66, active: 64, missing: 0, groups: 3, orphans: 0, orphanFavorites: 0 },
  listenInterface: 'eth0',
  localTargets: [
    {
      id: 11,
      protocol: 'tcp',
      address: '192.168.1.20',
      prefixLength: 32,
      portFrom: 8080,
      portTo: 8080,
      wide: false,
      hostname: 'nas.example.invalid',
      confirmedAt: minutesAgo(300),
    },
    {
      id: 12,
      protocol: 'udp',
      address: '239.10.0.1',
      prefixLength: 32,
      portFrom: 5000,
      portTo: 5000,
      wide: false,
      confirmedAt: minutesAgo(300),
    },
  ],
  // Per network /28 (IPv6 /124) since the ninth addendum to question 37, the most entries first.
  localNotAllowed: [
    { network: '192.168.1.16/28', port: 9981, scheme: 'http', entries: 12 },
    { network: '239.10.1.0/28', port: 5000, scheme: 'udp', entries: 3 },
  ],
} satisfies Schemas['LiveSource'];

/**
 * A list just added whose every channel points to the home network, with no confirmed target
 * (contract 1.50.0): nobody can watch them, and nothing is broken.
 */
export const blockedSource = {
  ...homeSource,
  id: 5,
  name: 'Heimliste Beispiel',
  lastImportAt: minutesAgo(1),
  running: { viewers: 0 },
  counts: { ...homeSource.counts, channels: 1_204, active: 1_204, notPermitted: 1_204 },
  // At least half of its channels wait: the server says so at the source (S-11).
  notPermittedAttention: true,
  listenInterface: undefined,
  localTargets: [],
  localNotAllowed: [{ network: '192.168.1.16/28', port: 9981, scheme: 'http', entries: 1_204 }],
} satisfies Schemas['LiveSource'];

/** LA-01 with the blocked source: the count and the entry of «Braucht Aufmerksamkeit». */
export const blockedOverview = {
  ...overview({ network: network() }),
  counts: {
    ...overview().counts,
    channels: 1_616,
    activeChannels: 1_602,
    disturbed: 0,
    channelsNotPermitted: 1_204,
    localTargets: 0,
    localTargetSources: 0,
  },
  attention: [
    {
      kind: 'source_not_permitted',
      sourceId: 5,
      sourceName: 'Heimliste Beispiel',
      count: 1_204,
      since: minutesAgo(1),
    },
  ],
} satisfies Schemas['LiveOverview'];

/**
 * A list of 242 multicast groups with one port, all invented and in MCAST-TEST-NET (233.252.0.0/24,
 * RFC 5771, for documentation): 233.252.0.4 to 233.252.0.245. The first /28 holds 12 of them, the
 * last one 6, every other 16.
 */
export const GROUPS = {
  port: 5510,
  addresses: Array.from({ length: 242 }, (_, index) => index + 4),
} as const;

/**
 * The summary rows of the groups outside `covered`, as the server forms them since the ninth
 * addendum to question 37: one per network /28 and port, the most entries first, then by address.
 */
export function groupRows(covered: ReadonlySet<number> = new Set(), port: number = GROUPS.port) {
  const byNetwork = new Map<number, number>();
  for (const group of GROUPS.addresses) {
    if (covered.has(group)) continue;
    const base = group - (group % 16);
    byNetwork.set(base, (byNetwork.get(base) ?? 0) + 1);
  }
  return [...byNetwork]
    .sort(([a, one], [b, two]) => two - one || a - b)
    .map(([base, entries]) => ({
      network: `233.252.0.${base}/28`,
      port,
      scheme: 'udp',
      entries,
    })) satisfies Schemas['LiveLocalNotAllowed'][];
}

/** Its source with the given fixed targets: what waits follows from them, as the server counts. */
export function multicastSource(
  targets: readonly Schemas['LiveNetTarget'][],
  listenInterface: string | undefined = 'eth0',
) {
  const covered = new Set(
    targets
      .filter((target) => target.protocol === 'udp' && target.portFrom === GROUPS.port)
      .flatMap((target) => {
        const first = Number(target.address.split('.')[3]);
        return Array.from({ length: 2 ** (32 - target.prefixLength) }, (_, index) => first + index);
      }),
  );
  const waiting = GROUPS.addresses.filter((group) => !covered.has(group)).length;
  return {
    ...homeSource,
    id: 6,
    name: 'Multicast Beispiel',
    running: { viewers: 0 },
    counts: { ...homeSource.counts, channels: 242, active: 242, notPermitted: waiting },
    // As the server decides it: at least one and at least half of the 242 channels wait.
    notPermittedAttention: waiting > 0 && waiting * 2 >= 242,
    listenInterface,
    localTargets: [...targets],
    localNotAllowed: groupRows(covered),
  } satisfies Schemas['LiveSource'];
}

/**
 * The proposal of the server for `source` (contract 1.55.0): one target per summary row with an
 * address, the most entries first, until the source would have 16 targets; the rest is `limit`.
 */
export function proposalOf(
  source: Schemas['LiveSource'],
  patch: Partial<Schemas['LiveNetTargetProposal']> = {},
): Schemas['LiveNetTargetProposal'] {
  const existing = source.localTargets?.length ?? 0;
  const rows = source.localNotAllowed ?? [];
  const room = Math.max(0, 16 - existing);
  const targets = rows.slice(0, room).map((row) => {
    const [address = '', prefix = '28'] = row.network.split('/');
    return {
      protocol: row.scheme === 'udp' || row.scheme === 'rtp' ? 'udp' : 'tcp',
      address,
      prefixLength: Number(prefix),
      portFrom: row.port,
      portTo: row.port,
      addressCount: 16,
      portCount: 1,
      entries: row.entries,
    } satisfies Schemas['LiveNetTargetProposed'];
  });
  const uncovered = rows.slice(room).map((row) => ({
    protocol: row.scheme === 'udp' || row.scheme === 'rtp' ? ('udp' as const) : ('tcp' as const),
    network: row.network,
    port: row.port,
    entries: row.entries,
    reason: 'limit',
  }));
  const sum = (list: { entries: number }[]) => list.reduce((all, row) => all + row.entries, 0);
  return {
    targets,
    uncovered,
    totals: {
      networks: targets.length,
      addresses: targets.length * 16,
      entries: sum(targets),
      uncoveredEntries: sum(uncovered),
      withoutNetwork: 0,
    },
    existingTargets: existing,
    maxTargets: 16,
    listFromInternet: source.kind === 'm3u_url' || source.kind === 'xtream',
    interfaceMissing: !source.listenInterface && targets.some((t) => t.protocol === 'udp'),
    ...(targets.length > 0 ? { token: `proposal-${source.id}`, expiresAt: NOW + 600_000 } : {}),
    ...patch,
  };
}

/** The stored target of the /28 of `GROUPS` that begins at `16 * index`. */
export const groupTarget = (index: number) =>
  ({
    id: 100 + index,
    protocol: 'udp',
    address: `233.252.0.${index * 16}`,
    prefixLength: 28,
    portFrom: GROUPS.port,
    portTo: GROUPS.port,
    wide: true,
    confirmedAt: minutesAgo(30 - index),
  }) satisfies Schemas['LiveNetTarget'];

/** The answer of `resolveLiveNetTarget` for one address or network as the server forms it. */
export function resolution(
  host: string,
  options: {
    protocol?: string;
    prefixLength?: number;
    portFrom: number;
    portTo?: number;
    hostname?: boolean;
    addresses?: string[];
  },
) {
  const prefixLength = options.prefixLength ?? 32;
  const portTo = options.portTo ?? options.portFrom;
  const addressCount = 2 ** (32 - prefixLength);
  const portCount = portTo - options.portFrom + 1;
  return {
    protocol: options.protocol ?? 'tcp',
    host,
    hostname: options.hostname ?? false,
    addresses: (options.addresses ?? [host]).map((address) => ({
      address,
      prefixLength,
      portFrom: options.portFrom,
      portTo,
      wide: addressCount > 1 || portCount > 1,
      addressCount,
      portCount,
    })),
    refused: [],
    confirmToken: `token-${host}`,
    expiresAt: NOW + 600_000,
  };
}

export const imports = [
  {
    id: 9,
    trigger: 'manual',
    outcome: 'ok',
    startedAt: minutesAgo(60),
    finishedAt: minutesAgo(59),
    counts: { new: 3, changed: 12, missing: 1, duplicates: 2, faulty: 4, unchanged: 396 },
  },
] satisfies Schemas['LiveImport'][];

export const importItems: Record<string, object[]> = {
  new: [
    { seq: 1, kind: 'new', entryName: 'Neuer Kanal A' },
    { seq: 2, kind: 'new', entryName: 'Neuer Kanal B' },
    { seq: 3, kind: 'new', entryName: 'Neuer Kanal C' },
  ],
  changed: [
    {
      seq: 4,
      kind: 'changed',
      entryName: 'Testkanal Eins HD',
      changes: ['name_changed'],
      kept: ['own_name'],
    },
  ],
  missing: [{ seq: 5, kind: 'missing', channelId: 77, entryName: 'Alter Kanal', favorites: 2 }],
  duplicate: [],
  faulty: [{ seq: 6, kind: 'faulty', line: 1204, reason: 'url_missing' }],
};

/** One row of the channel table; `id` 1 … `total`. */
export function channelRow(id: number) {
  return {
    id,
    number: id,
    name: `Testkanal ${id}`,
    groupNames: ['Beispielgruppe'],
    country: 'CH',
    language: 'de',
    categories: ['general'],
    streamCount: id === 1 ? 2 : 1,
    activeSourceName: 'Kabel Beispiel',
    enabled: true,
    status: id === 15 ? 'disturbed' : 'available',
    ...(id === 15 ? { statusSince: minutesAgo(29) } : {}),
    logo: { hash: `logo${id}`, url: `/api/v1/live/channels/${id}/logo/w256` },
  } satisfies Schemas['AdminLiveChannelRow'];
}

export function channel(id: number, running = 0) {
  return {
    ...channelRow(id),
    favorite: false,
    state: 'ok',
    locks: [],
    running: { viewers: running },
    streams: [
      {
        id: 101,
        rank: 1,
        sourceId: 1,
        sourceName: 'Kabel Beispiel',
        site: 'https://iptv.example.invalid',
        scheme: 'https',
        format: 'ts',
        state: 'ok',
      },
      {
        id: 102,
        rank: 2,
        sourceId: 2,
        sourceName: 'Beispielanbieter Xtream',
        site: 'http://xtream.example.invalid:8080',
        scheme: 'http',
        format: 'hls',
        state: 'unknown',
      },
    ],
    technical: {
      video: { codec: 'h264', width: 1920, height: 1080, fps: 25 },
      audio: [{ codec: 'aac', channels: 2, language: 'de' }],
      bitrateKbps: 8100,
    },
    availability: { outages7d: 2, reconnects7d: 5 },
    usage: { favorites: 12 },
  };
}

export const diagnostics = {
  now: [
    {
      channelId: 15,
      name: 'Testkanal Info',
      kind: 'unreachable',
      since: minutesAgo(29),
      nextAttempt: minutesAgo(-2),
    },
    { channelId: 17, name: 'Testkanal Drei', kind: 'no_audio', since: minutesAgo(11) },
  ],
  sources: [
    {
      sourceId: 2,
      name: 'Beispielanbieter Xtream',
      accessState: 'ok',
      runtime: {
        precautionResting: { since: minutesAgo(30), until: minutesAgo(-20), pattern: 'rejection' },
      },
    },
  ],
  days7: {
    outages: 14,
    reconnects: 38,
    heat: Array.from({ length: 7 }, (_, day) =>
      Array.from({ length: 24 }, (_, hour) => (day + hour) % 3),
    ),
  },
  perChannel: [
    { channelId: 15, name: 'Testkanal Info', outages7d: 6, reconnects7d: 12, lastError: 'timeout' },
  ],
};

export const events = {
  items: [
    {
      id: 3,
      at: minutesAgo(28),
      kind: 'reconnect',
      channelId: 15,
      channelName: 'Testkanal Info',
      host: 'iptv.example.invalid',
    },
    {
      id: 2,
      at: minutesAgo(29),
      kind: 'disturbed',
      channelId: 15,
      channelName: 'Testkanal Info',
      code: 'timeout',
    },
    {
      id: 1,
      at: minutesAgo(200),
      kind: 'import_failed',
      sourceId: 2,
      sourceName: 'Beispielanbieter Xtream',
      code: 'timeout',
    },
  ],
  total: 3,
  offset: 0,
};

/** What a stub saw: method, path with query, and the JSON body. */
export interface Call {
  method: string;
  url: string;
  body: unknown;
}

/**
 * Routes every `/api/v1/admin/live/**` request to `handler`; what it does not answer is a 404
 * problem, so a page that asks for something unexpected shows it. The calls are recorded.
 */
export async function stubLive(
  page: Page,
  handler: (method: string, path: string, url: URL, route: Route) => unknown,
): Promise<Call[]> {
  const calls: Call[] = [];
  await page.route('**/api/v1/admin/live/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.replace(/^\/api\/v1\/admin\/live/, '');
    let body: unknown = null;
    try {
      body = request.postDataJSON();
    } catch {
      body = null;
    }
    calls.push({ method: request.method(), url: `${path}${url.search}`, body });
    const answer = await handler(request.method(), path, url, route);
    if (answer === undefined) {
      await route.fulfill({
        status: 404,
        contentType: 'application/problem+json',
        json: { type: 'about:blank', title: 'not found', status: 404, code: 'live_not_found' },
      });
    } else if (answer !== 'handled') {
      await route.fulfill(
        typeof answer === 'number' ? { status: answer } : { json: answer as object },
      );
    }
  });
  // Logos of the stub channels answer 404: the initials show.
  await page.route('**/api/v1/live/channels/*/logo/**', (route) => route.fulfill({ status: 404 }));
  return calls;
}

// Stage 1b (contract 1.48.0): groups, duplicates, merging, the schedule and the held list. Made up
// names only; P6 checks the same pages against the real server later.

/** The groups of LA-08: two from the list of «Kabel Beispiel», one own, one hidden. */
export const groups: Schemas['LiveGroup'][] = [
  {
    id: 1,
    name: 'Schweiz',
    origin: 'source',
    sourceId: 1,
    sourceName: 'Kabel Beispiel',
    sourceKey: 'CH | Allgemein',
    visible: true,
    position: 0,
    channelCount: 6,
  },
  {
    id: 2,
    name: 'Nachrichten',
    origin: 'source',
    sourceId: 1,
    sourceName: 'Kabel Beispiel',
    sourceKey: 'News',
    visible: true,
    position: 1,
    channelCount: 4,
  },
  { id: 3, name: 'Abends', origin: 'own', visible: true, position: 2, channelCount: 2 },
  { id: 4, name: 'Archiv', origin: 'own', visible: false, position: 3, channelCount: 0 },
];

/** Two suggestions of LA-07: the same EPG id across two sources, and the same name. */
export const duplicates = {
  items: [
    {
      channels: [
        {
          id: 1,
          number: 1,
          name: 'Testkanal 1',
          sourceName: 'Kabel Beispiel',
          enabled: true,
          favorites: 12,
          logo: { hash: 'logo1', url: '/api/v1/live/channels/1/logo/w256' },
        },
        {
          id: 2,
          name: 'Testkanal 1 HD',
          sourceName: 'Beispielanbieter Xtream',
          enabled: true,
          favorites: 4,
          logo: { url: '/api/v1/live/channels/2/logo/w256' },
        },
      ],
      reasons: ['epg_id'],
      epgId: 'Testkanal1.invalid',
      keepId: 1,
    },
    {
      channels: [
        {
          id: 3,
          number: 3,
          name: 'Testkanal 3',
          sourceName: 'Kabel Beispiel',
          enabled: true,
          favorites: 0,
          logo: { url: '/api/v1/live/channels/3/logo/w256' },
        },
        {
          id: 4,
          name: 'Testkanal Drei',
          sourceName: 'Beispielanbieter Xtream',
          enabled: false,
          favorites: 0,
          logo: { url: '/api/v1/live/channels/4/logo/w256' },
        },
      ],
      reasons: ['name', 'stream'],
      keepId: 3,
    },
  ],
  total: 2,
  offset: 0,
} satisfies Schemas['LiveDuplicatePage'];

/** A channel of a merge with one stream of its own (`id` 100 + channel id). */
export function mergeChannel(id: number, options: { number?: number; favorites?: number } = {}) {
  const base = channel(id, id === 2 ? 2 : 0);
  return {
    ...base,
    number: options.number,
    name: id === 2 ? 'Testkanal 1 HD' : `Testkanal ${id}`,
    usage: { favorites: options.favorites ?? 0 },
    groupIds: id === 1 ? [1] : [2],
    streams: [
      {
        ...base.streams[id === 2 ? 1 : 0],
        id: 100 + id,
        rank: 1,
        nameInSource: id === 2 ? 'Testkanal 1 HD Xtream' : `Testkanal ${id} CH`,
      },
    ],
  };
}

/** The 409 of an «assign_numbers» that changed nothing (all or nothing, contract 1.48.0). */
export const assignRefused = {
  changed: 0,
  errors: [
    { channelId: 3, code: 'number_taken', otherChannelId: 40 },
    { channelId: 2, code: 'out_of_range' },
  ],
} satisfies Schemas['LiveBulkResult'];

/** A held run of LA-04 (stage 1b): 61 % of the streams missing. */
export const heldImport = {
  id: 12,
  trigger: 'schedule',
  outcome: 'held',
  startedAt: minutesAgo(30),
  finishedAt: minutesAgo(29),
  counts: {
    new: 0,
    changed: 0,
    missing: 251,
    duplicates: 0,
    faulty: 0,
    unchanged: 161,
    groupsSkipped: 3,
  },
  heldReason: { kind: 'missing', before: 412, after: 161 },
} satisfies Schemas['LiveImport'];

// Stage 2 (contract 1.49.0): EPG sources, their runs, the mapping and the EPG channel search. The
// sources are made up (`.invalid`), the file content is never shown; P10 checks the same pages
// against the real server and the simulator later.

/** Three EPG sources of LA-10: an address that is fine, an Xtream source that failed, a held file. */
export const epgSources = [
  {
    id: 1,
    kind: 'url',
    name: 'XMLTV Beispiel',
    position: 0,
    enabled: true,
    site: 'https://epg.example.invalid',
    naiveTimeZone: 'UTC',
    shiftMinutes: 0,
    everyMinutes: 1440,
    state: 'ok',
    lastSuccessAt: minutesAgo(400),
    lastAttemptAt: minutesAgo(400),
    nextFetchAt: minutesAgo(-1040),
    until: minutesAgo(-7 * 1440),
    counts: { channels: 214, programmes: 48312, mapped: 9 },
  },
  {
    id: 2,
    kind: 'xtream',
    name: 'Programmdaten Xtream',
    position: 1,
    enabled: true,
    site: 'http://xtream.example.invalid:8080',
    inputSourceId: 2,
    inputSourceName: 'Beispielanbieter Xtream',
    naiveTimeZone: 'Europe/Zurich',
    shiftMinutes: 0,
    everyMinutes: 720,
    state: 'failed',
    stateReason: 'timeout',
    lastSuccessAt: minutesAgo(4000),
    lastAttemptAt: minutesAgo(30),
    stale: true,
    until: minutesAgo(-1440),
    counts: { channels: 120, programmes: 9100, mapped: 3 },
  },
  {
    id: 3,
    kind: 'file',
    name: 'Datei Beispiel',
    position: 2,
    enabled: true,
    naiveTimeZone: 'UTC',
    shiftMinutes: 0,
    state: 'held',
    stateReason: 'shrunk',
    lastSuccessAt: minutesAgo(3000),
    lastAttemptAt: minutesAgo(20),
    until: minutesAgo(-2 * 1440),
    counts: { channels: 12, programmes: 4800, mapped: 0 },
  },
] satisfies Schemas['LiveEpgSource'][];

/** The runs of an EPG source: the newest held back, one with warnings of 09 4, one failed. */
export const epgImports = [
  {
    id: 33,
    epgSourceId: 1,
    outcome: 'ok',
    startedAt: minutesAgo(400),
    finishedAt: minutesAgo(399),
    channelsSeen: 214,
    programmesKept: 48312,
    counters: { stop_before_start: 41, time_derived: 2, overlap: 0 },
  },
  {
    id: 32,
    epgSourceId: 1,
    outcome: 'failed',
    startedAt: minutesAgo(1840),
    finishedAt: minutesAgo(1839),
    counters: {},
    error: 'too_large',
    errorOffset: 18_000_000,
  },
] satisfies Schemas['LiveEpgImport'][];

export const epgHeldImport = {
  id: 40,
  epgSourceId: 3,
  outcome: 'held',
  startedAt: minutesAgo(20),
  finishedAt: minutesAgo(19),
  channelsSeen: 12,
  programmesKept: 0,
  counters: {},
  heldReason: { kind: 'shrunk', before: 4800, after: 120 },
} satisfies Schemas['LiveEpgImport'];

/** «Quelle testen» of an address in the home network without a target (nothing connected). */
export const epgTestLocal = {
  result: 'error',
  error: 'local_not_allowed',
  localHint: { address: '192.168.1.20', port: 8080, scheme: 'http' },
} satisfies Schemas['LiveEpgSourceTest'];

/** «Quelle testen» that read the first 5 MiB: offsets, a time span, what runs now. */
export const epgTestOk = {
  result: 'ok',
  compression: 'gzip',
  bytesRead: 5_242_880,
  truncated: true,
  channels: 214,
  programmes: 3120,
  from: minutesAgo(120),
  to: minutesAgo(-3 * 1440),
  offsets: ['+0100'],
  nowSamples: [
    {
      xmltvId: 'eins.invalid',
      displayName: 'Testkanal Eins',
      now: { title: 'Testsendung am Abend', start: minutesAgo(25), stop: minutesAgo(-35) },
    },
    { xmltvId: 'zwei.invalid', displayName: 'Testkanal Zwei' },
  ],
} satisfies Schemas['LiveEpgSourceTest'];

/** One row of LA-11 per channel: automatic, unsure, missing, by hand, without, orphaned. */
export function epgMapping(id: number) {
  const base = {
    channelId: id,
    channelNumber: id,
    channelName: `Testkanal ${id}`,
    enabled: true,
    logo: { url: `/api/v1/live/channels/${id}/logo/w256` },
  };
  const preview = [
    { title: 'Testsendung A', start: minutesAgo(10), stop: minutesAgo(-50) },
    { title: 'Testsendung B', start: minutesAgo(-50), stop: minutesAgo(-110) },
  ];
  switch (id) {
    case 1:
      return {
        ...base,
        mode: 'auto',
        reason: 'tvg_id',
        epgSourceId: 1,
        sourceName: 'XMLTV Beispiel',
        xmltvId: 'eins.invalid',
        displayName: 'Testkanal Eins',
        until: minutesAgo(-7 * 1440),
        preview,
      } satisfies Schemas['LiveEpgMapping'];
    case 2:
      return {
        ...base,
        mode: 'suggested',
        suggestions: [
          {
            epgSourceId: 1,
            sourceName: 'XMLTV Beispiel',
            xmltvId: 'zwei.invalid',
            displayName: 'Testkanal 2',
            rank: 90,
          },
        ],
      } satisfies Schemas['LiveEpgMapping'];
    case 3:
      return { ...base, mode: 'missing' } satisfies Schemas['LiveEpgMapping'];
    case 4:
      return {
        ...base,
        mode: 'orphaned',
        reason: 'admin',
        epgSourceId: 2,
        sourceName: 'Programmdaten Xtream',
        xmltvId: 'vier.invalid',
        orphanedSince: minutesAgo(600),
      } satisfies Schemas['LiveEpgMapping'];
    default:
      return { ...base, mode: 'none', enabled: false } satisfies Schemas['LiveEpgMapping'];
  }
}

export const epgMappingCounts = {
  all: 5,
  auto: 1,
  suggested: 3,
  manual: 0,
  missing: 1,
  none: 1,
  orphaned: 1,
} satisfies Schemas['LiveEpgMappingPage']['counts'];

/** The answer of `listLiveEpgMappings` for the modes asked (several combine with OR). */
export function epgMappingPage(modes: string[], q?: string) {
  const items = [1, 2, 3, 4, 5]
    .map(epgMapping)
    .filter((row) => modes.length === 0 || modes.includes(row.mode))
    .filter((row) => !q || row.channelName.toLowerCase().includes(q.toLowerCase()));
  return {
    items,
    total: items.length,
    offset: 0,
    counts: epgMappingCounts,
  } satisfies Schemas['LiveEpgMappingPage'];
}

/** Hits of the EPG channel search, each with its source and the next two programmes. */
export const epgChannels = [
  {
    epgSourceId: 1,
    sourceName: 'XMLTV Beispiel',
    xmltvId: 'eins.invalid',
    displayName: 'Testkanal Eins',
    next: [
      { title: 'Testsendung A', start: minutesAgo(10) },
      { title: 'Testsendung B', start: minutesAgo(-50) },
    ],
  },
  {
    epgSourceId: 2,
    sourceName: 'Programmdaten Xtream',
    xmltvId: 'eins.hd.invalid',
    displayName: 'Testkanal Eins HD',
    next: [],
  },
] satisfies Schemas['LiveEpgChannel'][];

/** «Kabel Beispiel» whose list names an XMLTV address (`url-tvg`): the offer of Z-6. */
export const offerSource = {
  ...sources[0],
  epgOffer: { site: 'https://epg.example.invalid' },
} satisfies Schemas['LiveSource'];

// Stage 3 «Empfang und Umschalten» (contract 1.50.0): the strategies, the schedules, the switch
// «Vorladen für Sender dieser Quelle» and the deferred channels. Made up names only; P8 checks
// LA-09 against the real server (live-reception-server.spec.ts).

/** The settings with the reception of stage 3, as a server of 1.50.0 answers them by default. */
export const receptionConfig = {
  ...config,
  reception: {
    ...config.reception,
    defaultStrategy: 'on_demand',
    preload: true,
    preloadPerDirection: 1,
    preloadMax: 4,
    automaticKeep: 3,
    automaticFavorites: true,
  },
  monitoring: { ...config.monitoring, idleCheckHours: 24, checkOthers: false },
} satisfies Schemas['LiveConfig'];

/** The schedules of LA-09: «Abends» for three channels, «Wochenende» for none. */
export const schedules = [
  {
    id: 1,
    name: 'Abends',
    timeZone: 'Europe/Zurich',
    windows: [
      { weekdays: [1, 2, 3, 4, 5], from: '18:00', to: '23:30' },
      { weekdays: [6, 7], from: '10:00', to: '24:00' },
    ],
    channelCount: 3,
    isDefault: false,
  },
  {
    id: 2,
    name: 'Wochenende',
    timeZone: 'Europe/Zurich',
    windows: [{ weekdays: [6, 7], from: '08:00', to: '12:00' }],
    channelCount: 0,
    isDefault: false,
  },
] satisfies Schemas['LiveSchedule'][];

/**
 * The sources of stage 3: «Kabel Beispiel» with its switch on and running, «Beispielanbieter
 * Xtream» with its switch on, resting after pattern A and the hint of a single connection.
 */
export const receptionSources = [
  { ...sources[0], preloadEnabled: true },
  {
    ...sources[1],
    preloadEnabled: true,
    hint: 'single_connection',
    runtime: {
      precautionResting: { since: minutesAgo(13), until: minutesAgo(-17), pattern: 'rejection' },
    },
  },
] satisfies Schemas['LiveSource'][];

/** A permanent channel that gave way to a viewer, and one on the schedule «Abends». */
export const deferredIngest = {
  channelId: 3,
  channelName: 'Testkanal Drei',
  number: 3,
  state: 'deferred',
  reasons: ['permanent'],
  since: minutesAgo(5),
  viewers: 0,
  deferred: { cause: 'yielded', since: minutesAgo(5), attempts: 0 },
} satisfies Schemas['LiveIngest'];

export const scheduledIngest = {
  channelId: 4,
  channelName: 'Testkanal Vier',
  number: 4,
  source: { sourceName: 'Kabel Beispiel', rank: 1, site: 'https://iptv.example.invalid' },
  state: 'running',
  reasons: ['scheduled'],
  scheduleName: 'Abends',
  since: minutesAgo(40),
  viewers: 0,
} satisfies Schemas['LiveIngest'];

export const receptionIngests = [...ingests, deferredIngest, scheduledIngest];

/** The channels with a strategy of their own (LA-09 «Ausnahmen je Sender»). */
export function receptionRow(id: number) {
  return {
    ...channelRow(id),
    strategy: id === 4 ? 'scheduled' : 'permanent',
    ...(id === 4 ? { scheduleId: 1 } : {}),
  } satisfies Schemas['AdminLiveChannelRow'];
}

/** The overview of stage 3: one deferred permanent channel, more than half the receivers taken. */
export const receptionOverview = {
  ...overview(),
  counts: { ...overview().counts, precautionIngests: 2, preloadsSkippedForRoom: 7 },
  attention: [
    ...overview().attention,
    {
      kind: 'channel_deferred',
      channelId: 3,
      channelName: 'Testkanal Drei',
      code: 'yielded',
      since: minutesAgo(12),
    },
  ],
  deferredPermanent: { count: 1, overHalf: true },
} satisfies Schemas['LiveOverview'];

/** LA-13 of stage 3: a stall, the deferred channel and the switches of the last 7 days. */
export const receptionDiagnostics = {
  ...diagnostics,
  now: [
    ...diagnostics.now,
    {
      channelId: 18,
      name: 'Testkanal Standbild',
      kind: 'frozen',
      since: minutesAgo(3),
    } satisfies Schemas['LiveDisturbance'],
  ],
  sources: [
    {
      ...diagnostics.sources[0],
      preloadEnabled: true,
      hint: 'single_connection',
    },
  ],
  deferred: [
    {
      channelId: 3,
      name: 'Testkanal Drei',
      cause: 'capacity',
      since: minutesAgo(5),
      attempts: 2,
      nextAttempt: minutesAgo(-1),
    },
  ] satisfies Schemas['LiveDeferredChannel'][],
  days7: { ...diagnostics.days7, switches: 6 },
};

// Stage 4 «Persönliches Timeshift» (contract 1.51.0): the settings of LA-15, the location of
// LA-16 with its sums (never a buffer), the folders and the checks of «Ort ändern …». Made up
// paths only; P9 checks the page against the real server.

/** The settings with Timeshift as a server of 1.51.0 answers them by default. */
export const timeshiftConfig = {
  ...receptionConfig,
  timeshift: { maxMinutes: 60, capBytes: 0, effectiveCapBytes: 50_000_000_000 },
} satisfies Schemas['LiveConfig'];

/** The location «Timeshift» below the cache, by default ready with three buffers. */
export function storageLocation(changes: Partial<Schemas['LiveStorageLocation']> = {}) {
  return {
    role: 'timeshift',
    path: '/cache/live/timeshift',
    fsType: 'ext4',
    health: 'ready',
    healthSince: minutesAgo(600),
    lastCheck: minutesAgo(0),
    freeBytes: 256_000_000_000,
    totalBytes: 512_000_000_000,
    usedBytes: 18_400_000_000,
    reserveBytes: 25_600_000_000,
    reserve: { bytes: 5_000_000_000, pct: 5 },
    capBytes: 50_000_000_000,
    buffers: 3,
    ...changes,
  } satisfies Schemas['LiveStorageLocation'];
}

export function storage(
  location: Schemas['LiveStorageLocation'] = storageLocation(),
  orphans: Partial<Schemas['LiveStorageOrphans']> = {},
) {
  return {
    locations: [location],
    orphans: {
      timeshiftBytes: 1_200_000_000,
      timeshiftBuffers: 2,
      lastCleanup: minutesAgo(90),
      ...orphans,
    },
  } satisfies Schemas['LiveStorage'];
}

/** The folders of «Ort ändern …»: the one in use, an SSD, a RAM disk and an unmounted share. */
export const storageCandidates = [
  {
    path: '/cache/live/timeshift',
    fsType: 'ext4',
    freeBytes: 256_000_000_000,
    totalBytes: 512_000_000_000,
    current: true,
  },
  {
    path: '/mnt/ssd-beispiel',
    fsType: 'ext4',
    freeBytes: 1_600_000_000_000,
    totalBytes: 1_800_000_000_000,
    current: false,
  },
  {
    path: '/mnt/ram-beispiel',
    fsType: 'tmpfs',
    freeBytes: 8_000_000_000,
    totalBytes: 8_000_000_000,
    current: false,
  },
  {
    path: '/mnt/netz-beispiel',
    fsType: 'cifs',
    freeBytes: 900_000_000,
    totalBytes: 40_000_000_000,
    current: false,
  },
] satisfies Schemas['LiveStorageCandidate'][];

/** The checks of a folder: all passed, with the note of a RAM disk, or failed like a lost share. */
export function storageValidation(path: string) {
  const failed = path === '/mnt/netz-beispiel';
  const tmpfs = path === '/mnt/ram-beispiel';
  return {
    ok: !failed,
    checks: [
      failed
        ? { name: 'writable', ok: false, code: 'not_checked' }
        : { name: 'writable', ok: true },
      {
        name: 'space',
        ok: !failed,
        freeBytes: failed ? 900_000_000 : tmpfs ? 8_000_000_000 : 1_600_000_000_000,
        reserveBytes: failed || tmpfs ? 5_000_000_000 : 90_000_000_000,
        ...(failed ? { code: 'below_reserve' } : {}),
      },
      {
        name: 'kind',
        ok: true,
        fsType: failed ? 'smb' : tmpfs ? 'tmpfs' : 'ext4',
        ...(failed ? { warning: true, code: 'network' } : {}),
        ...(tmpfs ? { warning: true, code: 'tmpfs' } : {}),
      },
      { name: 'mounted', ok: !failed, ...(failed ? { code: 'not_mounted' } : {}) },
      { name: 'not_media', ok: true },
      { name: 'not_same', ok: true },
    ],
  } satisfies Schemas['LiveStorageValidation'];
}

/** The overview of stage 4: the location with its health, the sums and its entry. */
export function storageOverview(health: Schemas['LiveStorageHealth'] = 'ready') {
  const base = overview();
  return {
    ...base,
    resources: { ...base.resources, timeshiftBytes: 18_400_000_000, timeshiftBuffers: 3 },
    timeshiftStorage: health,
    attention: [
      ...base.attention,
      ...(health === 'ready'
        ? []
        : [{ kind: 'storage_problem', code: health, since: minutesAgo(12) }]),
    ],
  } satisfies Schemas['LiveOverview'];
}

// Stage 5 (contract 1.52.0): the recordings in the administration. Made up accounts and folders
// only; sums per account, never a title, a profile or a channel (DR-17). P12 checks the pages
// against the real server.

/** The settings of a server of 1.52.0: the defaults of the recordings as the factory sets them. */
export const recordingsConfig = {
  ...timeshiftConfig,
  recordings: {
    preMinutes: 2,
    postMinutes: 10,
    retentionSuggestionDays: 0,
    instantMaxHours: 4,
    followEpg: true,
    warmupSeconds: 30,
    maxConcurrent: 0,
    defaultQuotaBytes: 20_000_000_000,
    serverTimeZone: 'Europe/Zurich',
  },
} satisfies Schemas['LiveConfig'];

/** The location «Aufnahmen» on a made-up share, by default ready with 1.2 of 4 TB. */
export function recordingsLocation(changes: Partial<Schemas['LiveStorageLocation']> = {}) {
  return {
    role: 'recordings',
    path: '/mnt/aufnahmen-beispiel',
    fsType: 'nfs4',
    health: 'ready',
    healthSince: minutesAgo(600),
    lastCheck: minutesAgo(1),
    freeBytes: 2_800_000_000_000,
    totalBytes: 4_000_000_000_000,
    usedBytes: 1_200_000_000_000,
    reserveBytes: 200_000_000_000,
    reserve: { bytes: 20_000_000_000, pct: 5 },
    capBytes: 0,
    buffers: 0,
    ...changes,
  } satisfies Schemas['LiveStorageLocation'];
}

/** Three accounts with the right «Aufnahmen»: one fine, one from 90 %, one full. */
export const recordingAccounts = [
  {
    accountId: 11,
    email: 'familie@example.test',
    quotaBytes: 200_000_000_000,
    usedBytes: 142_000_000_000,
    recordings: 31,
    forecast7dBytes: 12_000_000_000,
    state: 'ok',
  },
  {
    accountId: 12,
    email: 'wg@example.test',
    quotaBytes: 100_000_000_000,
    usedBytes: 97_000_000_000,
    recordings: 18,
    forecast7dBytes: 4_000_000_000,
    state: 'high',
  },
  {
    accountId: 13,
    email: 'gast@example.test',
    quotaBytes: 20_000_000_000,
    usedBytes: 21_500_000_000,
    recordings: 5,
    forecast7dBytes: 0,
    state: 'full',
  },
] satisfies Schemas['LiveStorageAccount'][];

/**
 * The storage of a server of 1.52.0: Timeshift, the location «Aufnahmen» (none = not chosen yet,
 * Z-3), earlier locations that are read only, the use per account and the orphan files.
 */
export function recordingsStorage(
  options: {
    recordings?: Schemas['LiveStorageLocation'] | null;
    earlier?: Schemas['LiveStorageLocation'][];
    accounts?: Schemas['LiveStorageAccount'][];
    recordingFiles?: number;
  } = {},
) {
  const recordings = options.recordings === undefined ? recordingsLocation() : options.recordings;
  const files = options.recordingFiles ?? 4;
  return {
    locations: [storageLocation(), ...(recordings ? [recordings] : []), ...(options.earlier ?? [])],
    accounts: options.accounts ?? recordingAccounts,
    orphans: {
      timeshiftBytes: 0,
      timeshiftBuffers: 0,
      lastCleanup: minutesAgo(90),
      recordingFiles: files,
      recordingBytes: files * 300_000_000,
    },
  } satisfies Schemas['LiveStorage'];
}

/**
 * The overview of stage 5: running and scheduled recordings as numbers, the health of the location
 * «Aufnahmen» and what an update would interrupt (LA-27).
 */
export function recordingsOverview(
  options: {
    running?: number;
    scheduled?: number;
    startingWithin15Min?: number;
    health?: Schemas['LiveStorageHealth'];
    notSetUp?: boolean;
  } = {},
) {
  const base = storageOverview();
  const running = options.running ?? 2;
  return {
    ...base,
    resources: {
      ...base.resources,
      recordingBytes: 48_000_000,
      // The location «Aufnahmen» in use and its limit (contract 1.52.0, the StorageMeter of LA-01).
      ...(options.notSetUp
        ? {}
        : {
            recordingStorageBytes: 1_200_000_000_000,
            recordingStorageLimitBytes: 4_000_000_000_000,
          }),
    },
    recordings: { running, scheduled: options.scheduled ?? 23 },
    ...(options.notSetUp ? {} : { recordingStorage: options.health ?? 'ready' }),
    updateImpact: { running, startingWithin15Min: options.startingWithin15Min ?? 1 },
    attention: [
      ...base.attention,
      ...(options.notSetUp
        ? [
            {
              kind: 'storage_problem',
              role: 'recordings' as const,
              code: 'not_set_up',
              since: minutesAgo(30),
            },
          ]
        : options.health && options.health !== 'ready'
          ? [
              {
                kind: 'storage_problem',
                role: 'recordings' as const,
                code: options.health,
                since: minutesAgo(8),
              },
            ]
          : []),
      { kind: 'recording_budget_low', since: minutesAgo(3) },
    ],
  } satisfies Schemas['LiveOverview'];
}

/**
 * A receiver with two recordings and one with exactly one (only «Aufnahmen laufen», SM-45); built
 * on the untyped receivers of stage 1a.
 */
export const recordingIngests = [
  { ...ingests[0], reasons: ['viewer', 'recording'], recordingsActive: true, recordings: 2 },
  { ...ingests[1], reasons: ['recording'], viewers: 0, recordingsActive: true },
  ...ingests.slice(2),
];

// Stage 6 (contract 1.53.0): the recording rules of the profiles reach the administration only as
// a number at a channel (LA-06), never with a title or a profile (DR-17).

/**
 * A channel that vanished from its source (so it may be deleted) with 3 favourites and `rules`
 * recording rules; without `rules` as a server of 1.52.0 answers.
 */
export function channelWithRules(id: number, rules?: number) {
  return {
    ...channel(id),
    status: 'missing',
    usage: {
      favorites: 3,
      ...(rules === undefined ? {} : { rules }),
    } satisfies Schemas['LiveChannelUsage'],
  };
}
