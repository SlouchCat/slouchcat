import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { afterRender } from '@/ui/aria';
import { virtualRows } from '@/test/virtual';
import { json, mockApi, problem, renderApp, signedIn, type Call, type Routes } from '@/test/api';
import type {
  LiveAdminChannel,
  LiveAdminChannelFilter,
  LiveAdminGroup,
  LiveChannelsUpdate,
  LiveSource,
} from './queries';
import type { LiveListsSave } from './setup/queries';

// «Alle Kanäle» (concept 31 package 14, 20.3.5 to 20.3.8): the offer read in windows from
// `searchLiveAdminChannels`, the facets and chips, the selection by ids or by filter, the bulk bar
// with one request per action, the refusal of a row under it and of the bar in the bar.

const source = (overrides: Partial<LiveSource>): LiveSource => ({
  id: 1,
  kind: 'list',
  name: 'Anbieter Nord',
  origin: 'https://list.example',
  state: 'receiving',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 2,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 3,
  onlyAtHome: false,
  userAgent: 'Slouchcat/1.60.0',
  ...overrides,
});

const sources: LiveSource[] = [source({ id: 1 }), source({ id: 2, name: 'Anbieter Süd' })];

const channel = (overrides: Partial<LiveAdminChannel> = {}): LiveAdminChannel => ({
  id: 11,
  sourceId: 1,
  addedAt: '2026-12-01T08:00:00Z',
  logo: 'none',
  sourceName: 'Eins',
  name: 'Eins',
  number: 1,
  groupIds: [],
  enabled: true,
  groupHidden: false,
  keepWarm: false,
  epgMode: 'none',
  generationsPerHour: 0,
  entriesWithoutIdr: 0,
  ...overrides,
});

const channels: LiveAdminChannel[] = [
  channel({ groupIds: [4], sourceGroupTitle: 'NORD | ALLGEMEIN' }),
  channel({ id: 12, sourceId: 2, sourceName: 'Zwei', name: 'Zwei', number: 2, enabled: false }),
  channel({
    id: 13,
    sourceId: 2,
    sourceName: 'Zwei HD',
    name: 'Zwei HD',
    number: 3,
    enabled: false,
    unplayable: 'drm',
  }),
];

const groups: LiveAdminGroup[] = [
  { id: 4, name: 'Nord', channelCount: 1, hidden: false },
  { id: 5, name: 'Sport', channelCount: 0, hidden: false },
];

/** A page of the search: the channels of `list` from the request's offset. */
const searchPage =
  (list: readonly LiveAdminChannel[], extra: object = {}) =>
  (call: Call) => {
    const { offset = 0, limit = 100 } = call.body as { offset?: number; limit?: number };
    return json({
      total: list.length,
      matching: list.length,
      channels: list.slice(offset, offset + limit),
      ...(offset === 0 ? extra : {}),
    });
  };

/**
 * The search with `withinIds`: page 0 names the asked ids that are hits of the request's filter,
 * in the order asked (`withinMatching`).
 */
const searchWithin =
  (hitsOf: (filter?: LiveAdminChannelFilter) => readonly LiveAdminChannel[]) => (call: Call) => {
    const body = call.body as { filter?: LiveAdminChannelFilter; withinIds?: number[] };
    const hits = hitsOf(body.filter);
    const ids = new Set(hits.map((c) => c.id));
    return searchPage(
      hits,
      body.withinIds ? { withinMatching: body.withinIds.filter((id) => ids.has(id)) } : {},
    )(call);
  };

/**
 * The offer of the tests of «all hits»: more than page 0 holds (LIVE_CHANNELS_PAGE, 100), so not
 * every hit is loaded. jsdom measures every row 0 px tall, so the virtual table draws a window up
 * to the last place; with 190 it holds 22 loaded rows (places 78 to 99), with 150 it held 42, and
 * their controls were drawn again on every click and key (the tests ran out of time on the CI
 * runner).
 */
const MANY = 190;

/** Page 0 of a search answers; the other pages stay on their way. */
const firstPageOnly = (answer: (call: Call) => Response) => (call: Call) =>
  (call.body as { offset?: number }).offset ? new Promise<Response>(() => {}) : answer(call);

/** The status of the bulk bar's place at the bottom (BulkDock): what was done stands there. */
const dockStatus = () => document.querySelector<HTMLElement>('[data-bulk-dock] p[role="status"]');

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /admin/live/sources': () => json({ sources }),
  'GET /admin/live/groups': () => json({ groups }),
  'GET /admin/live/epg': () => json({ sources: [], counts: {}, suggestions: 0 }),
  'GET /admin/live/underway': () =>
    json({
      channels: 0,
      logos: { ok: 0, pending: 0, none: 0, failed: 0 },
      guides: [],
      logosOutstanding: 0,
    }),
  'POST /admin/live/channels/search': searchPage(channels),
  ...extra,
});

const patches = (calls: Call[]) =>
  calls.filter((call) => call.method === 'PATCH').map((call) => call.body as LiveChannelsUpdate);

/** Saving channel lists where nothing leaves television, and where one channel does. */
const savedLists = () => json({ created: [], added: 0, removed: 0, networkOpen: [] });
const leaving = () =>
  json({
    created: [],
    added: 0,
    removed: 1,
    networkOpen: [],
    removal: {
      channels: 1,
      watching: [],
      watchingCount: 0,
      numbers: 1,
      numberLow: 1,
      numberHigh: 1,
      favorites: 0,
      recordings: 1,
      recordingRules: 0,
      keepWarm: 0,
    },
  });
const listSaves = (calls: Call[]) =>
  calls
    .filter((call) => call.method === 'POST' && call.path === '/admin/live/lists')
    .map((call) => call.body as LiveListsSave);

/** The row whose name is `name` (its header holds the line below the name too). */
const rowOf = (name: string) =>
  within(screen.getByRole('table', { name: 'Kanäle im Fernsehen' }))
    .getAllByRole('rowheader')
    .find((header) => header.querySelector('span span span')?.textContent === name)!
    .closest('tr')!;

// The limit of single ids, made small for one test (5000 in the product).
const limit = vi.hoisted(() => ({ max: 5000 }));
vi.mock('@/lib/selection', async (importOriginal) => {
  const original = await importOriginal<typeof import('@/lib/selection')>();
  return {
    ...original,
    get SELECTION_IDS_MAX() {
      return limit.max;
    },
  };
});

// The search asks at once instead of after its quiet time (SEARCH_SETTLE_MS of real time per
// search): what the quiet time does is the test of useSettledText.
vi.mock('./useSettledText', async (importOriginal) => {
  const original = await importOriginal<typeof import('./useSettledText')>();
  return {
    ...original,
    useSettledText: (text: string, onSettled: (text: string) => void) =>
      original.useSettledText(text, onSettled, 0),
  };
});

// The window and its rows have a size (jsdom has none): the list draws a window of rows as in a
// browser, not every place up to the last (test/virtual.ts).
beforeEach(() => {
  virtualRows({ viewport: { width: 1280, height: 600 } });
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

/**
 * Types `text` into the search field (or `field`) without a pause between the keys, as a fast
 * typist: with the quiet time at 0 only the whole text is searched, not each letter.
 */
async function search(text: string, field?: HTMLElement) {
  await userEvent
    .setup({ delay: null })
    .type(field ?? screen.getByRole('searchbox', { name: /^Suchen/ }), text);
}

describe('admin live TV «Alle Kanäle» (concept 31 package 14)', () => {
  it('lists the offer with the hit count, marks, groups and switches', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=sender');
    await screen.findByRole('table', { name: 'Kanäle im Fernsehen' });
    expect(screen.getByText('3 Kanäle')).toBeVisible();
    expect(screen.getByText('von 3 im Fernsehen')).toBeVisible();
    expect(screen.getByText('Kein Filter aktiv.')).toBeVisible();
    expect(within(rowOf('Zwei HD')).getByText('Nicht abspielbar')).toBeVisible();
    const eins = rowOf('Eins');
    expect(within(eins).getByText('Anbieter Nord · NORD | ALLGEMEIN')).toBeVisible();
    expect(within(eins).getByText('Nord')).toBeVisible();
    expect(within(eins).getByRole('switch', { name: 'Eins eingeschaltet' })).toBeChecked();
    expect(within(eins).getByRole('switch', { name: 'Eins bereithalten' })).not.toBeChecked();
  });

  it('never reads the list whole: only windows of 100 from the search', async () => {
    const many = Array.from({ length: 450 }, (_, i) =>
      channel({ id: 100 + i, name: `Kanal ${i}`, sourceName: `Kanal ${i}`, number: i + 1 }),
    );
    const { calls } = mockApi(routes({ 'POST /admin/live/channels/search': searchPage(many) }));
    renderApp('/admin/tv?tab=sender');
    expect(await screen.findByText('450 Kanäle')).toBeVisible();
    const reads = calls.filter((call) => call.path === '/admin/live/channels/search');
    for (const read of reads)
      expect((read.body as { limit: number }).limit).toBeLessThanOrEqual(100);
    expect(
      calls.some((call) => call.method === 'GET' && call.path === '/admin/live/channels'),
    ).toBe(false);
  });

  it('switches a row at once; «Ausschalten» asks the server first who watches', async () => {
    const { calls } = mockApi(routes({ 'PATCH /admin/live/channels': () => json({ updated: 1 }) }));
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('switch', { name: 'Eins eingeschaltet' }));
    expect(await screen.findByText('Eins ist ausgeschaltet.')).toBeInTheDocument();
    await user.click(screen.getByRole('switch', { name: 'Zwei bereithalten' }));
    expect(await screen.findByText('Zwei wird bereitgehalten.')).toBeInTheDocument();
    expect(patches(calls)).toEqual([
      { ids: [11], enabled: false, dryRun: true },
      { ids: [11], enabled: false },
      { ids: [12], keepWarm: true },
    ]);
  });

  it('shows a refused «Bereithalten» under its row until closed, then the focus returns', async () => {
    mockApi(
      routes({
        'PATCH /admin/live/channels': () =>
          problem(422, 'keep_warm_exceeds_slots', { extensions: { sourceId: 2, slots: 2 } }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    const warm = await screen.findByRole('switch', { name: 'Zwei bereithalten' });
    await user.click(warm);
    const alert = await within(rowOf('Zwei')).findByRole('alert');
    expect(alert).toHaveTextContent('Bereithalten abgelehnt.');
    expect(alert).toHaveTextContent(
      '«Anbieter Süd» hat 2 Empfangsplätze, also höchstens 1 bereitgehaltenen Kanal; er ist vergeben.',
    );
    await user.click(within(alert).getByRole('button', { name: 'Schliessen' }));
    expect(within(rowOf('Zwei')).queryByRole('alert')).toBeNull();
    await waitFor(() =>
      expect(screen.getByRole('switch', { name: 'Zwei bereithalten' })).toHaveFocus(),
    );
  });

  it('switches the chosen channels on in one request and says how many', async () => {
    const { calls } = mockApi(routes({ 'PATCH /admin/live/channels': () => json({ updated: 2 }) }));
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' }));
    const bar = screen.getByRole('region', { name: 'Aktionen für die Auswahl' });
    expect(within(bar).getByText('2 ausgewählt')).toBeVisible();
    await user.click(within(bar).getByRole('button', { name: 'Einschalten' }));
    expect(await screen.findByText('2 Kanäle eingeschaltet.')).toBeInTheDocument();
    expect(patches(calls)).toEqual([{ ids: [12, 13], enabled: true }]);
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: 'Aktionen für die Auswahl' })).toBeNull(),
    );
  });

  it('asks before «Ausschalten» only while someone watches', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/channels': (call) =>
          (call.body as LiveChannelsUpdate).dryRun
            ? json({
                updated: 1,
                watching: [
                  { profileName: 'Mia', channelName: 'Eins', since: '2026-12-17T08:00:00Z' },
                ],
                watchingCount: 1,
              })
            : json({ updated: 1 }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Eins auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Ausschalten' }));
    const dialog = await screen.findByRole('dialog', { name: '1 Kanäle ausschalten?' });
    expect(within(dialog).getByText('Eins: Mia')).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: '1 Kanal ausschalten' }));
    expect(await screen.findByText('1 Kanal ausgeschaltet.')).toBeInTheDocument();
    expect(patches(calls)).toEqual([
      { ids: [11], enabled: false, dryRun: true },
      { ids: [11], enabled: false },
    ]);
  });

  it('selects all hits of the filter and sends the filter, never the ids', async () => {
    const many = Array.from({ length: 150 }, (_, i) =>
      channel({ id: 100 + i, name: `Kanal ${i}`, sourceName: `Kanal ${i}`, number: i + 1 }),
    );
    const { calls } = mockApi(
      routes({
        // Only page 0 arrives: the other pages stay on their way, so not every hit is loaded.
        'POST /admin/live/channels/search': (call) =>
          (call.body as { offset?: number }).offset
            ? new Promise<Response>(() => {})
            : searchPage(many)(call),
        'PATCH /admin/live/channels': () => json({ updated: 149 }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await screen.findByText('150 Kanäle');
    // The head box takes what is loaded (page 0), not all 150.
    await user.click(screen.getByRole('checkbox', { name: 'Geladene auswählen' }));
    await user.click(await screen.findByRole('button', { name: 'Alle 150 Treffer auswählen' }));
    const bar = screen.getByRole('region', { name: 'Aktionen für die Auswahl' });
    expect(within(bar).getByText('150 ausgewählt')).toBeVisible();
    expect(within(bar).getByText('Alle Treffer dieses Filters.')).toBeVisible();
    // One row taken out by hand stays out: «ohne 1 abgewählten».
    const box = screen.getAllByRole('checkbox', { name: /^Kanal \d+ auswählen$/ })[0]!;
    const out = 100 + Number(/\d+/.exec(box.getAttribute('aria-label') ?? '')?.[0]);
    await user.click(box);
    expect(within(bar).getByText('Alle Treffer dieses Filters, ohne 1 abgewählten.')).toBeVisible();
    await user.click(within(bar).getByRole('button', { name: 'Bereithalten' }));
    await screen.findByText('149 Kanäle werden bereitgehalten.');
    expect(patches(calls)).toEqual([
      { selection: { filter: {}, exceptIds: [out], expected: 149 }, keepWarm: true },
    ]);
  });

  it('keeps the bar and the selection when the hits changed meanwhile', async () => {
    mockApi(
      routes({
        'PATCH /admin/live/channels': () => problem(409, 'live_selection_changed'),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Einschalten' }));
    const bar = screen.getByRole('region', { name: 'Aktionen für die Auswahl' });
    const alert = await within(bar).findByRole('alert');
    expect(alert).toHaveTextContent('Die Aktion ist abgelehnt.');
    expect(alert).toHaveTextContent('Inzwischen haben sich die Treffer geändert');
    expect(within(bar).getByText('1 ausgewählt')).toBeVisible();
  });

  it('keeps what still matches after a search, from the one request of the list', async () => {
    const hitsOf = (filter?: LiveAdminChannelFilter) =>
      filter?.q === 'hd' ? channels.filter((c) => c.name.endsWith('HD')) : channels;
    const { calls } = mockApi(routes({ 'POST /admin/live/channels/search': searchWithin(hitsOf) }));
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' }));
    await search('hd');
    const line =
      '1 ausgewählter Kanal passt nicht zum neuen Filter und ist abgewählt; 1 bleibt ausgewählt.';
    expect(await screen.findByText(line)).toBeVisible();
    // Said politely, in the bar's status.
    const bar = screen.getByRole('region', { name: 'Aktionen für die Auswahl' });
    expect(within(bar).getByRole('status')).toHaveTextContent(line);
    expect(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' })).toBeChecked();
    expect(within(bar).getByText('1 ausgewählt')).toBeVisible();
    // No dry run and no second request: page 0 of the new filter carried the chosen ids.
    expect(patches(calls)).toEqual([]);
    const searches = calls.filter(
      (call) => (call.body as { filter?: LiveAdminChannelFilter } | null)?.filter?.q === 'hd',
    );
    expect(searches.map((call) => (call.body as { withinIds?: number[] }).withinIds)).toEqual([
      [12, 13],
    ]);
  });

  it('keeps «all hits» through a narrowing filter, with its exceptions and the right count', async () => {
    const many = Array.from({ length: MANY }, (_, i) =>
      channel({
        id: 100 + i,
        name: `Kanal ${i}${i % 10 === 8 ? ' HD' : ''}`,
        sourceName: `Kanal ${i}`,
        number: i + 1,
      }),
    );
    const hitsOf = (filter?: LiveAdminChannelFilter) =>
      filter?.q === 'hd' ? many.filter((c) => c.name.endsWith('HD')) : many;
    const { calls } = mockApi(
      routes({
        // Only page 0 arrives: not every hit is loaded, so the bar offers all hits.
        'POST /admin/live/channels/search': firstPageOnly(searchWithin(hitsOf)),
        'PATCH /admin/live/channels': () => json({ updated: 18 }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await screen.findByText(`${MANY} Kanäle`);
    await user.click(screen.getByRole('checkbox', { name: 'Geladene auswählen' }));
    await user.click(await screen.findByRole('button', { name: `Alle ${MANY} Treffer auswählen` }));
    // Two taken out by hand: «Kanal 8 HD» (still a hit after the search) and «Kanal 9» (not).
    await user.click(within(rowOf('Kanal 8 HD')).getByRole('checkbox'));
    await user.click(within(rowOf('Kanal 9')).getByRole('checkbox'));
    const bar = screen.getByRole('region', { name: 'Aktionen für die Auswahl' });
    expect(within(bar).getByText('188 ausgewählt')).toBeVisible();
    await search('hd');
    // 19 hits without the one exception that is still a hit: 18; 188 - 18 fell out.
    expect(
      await within(bar).findByText(
        '170 ausgewählte Kanäle passen nicht zum neuen Filter und sind abgewählt; 18 bleiben ausgewählt.',
      ),
    ).toBeVisible();
    expect(within(bar).getByText('18 ausgewählt')).toBeVisible();
    expect(within(bar).getByText('Alle Treffer dieses Filters, ohne 1 abgewählten.')).toBeVisible();
    await user.click(within(bar).getByRole('button', { name: 'Bereithalten' }));
    await screen.findByText('18 Kanäle werden bereitgehalten.');
    expect(patches(calls)).toEqual([
      { selection: { filter: { q: 'hd' }, exceptIds: [108], expected: 18 }, keepWarm: true },
    ]);
  });

  it('lifts «all hits» when the filter widens, and says so', async () => {
    const many = Array.from({ length: MANY }, (_, i) =>
      channel({ id: 100 + i, name: `Kanal ${i}`, sourceName: `Kanal ${i}`, number: i + 1 }),
    );
    const { calls } = mockApi(
      routes({ 'POST /admin/live/channels/search': firstPageOnly(searchWithin(() => many)) }),
    );
    renderApp('/admin/tv?tab=sender&q=kanal');
    const user = userEvent.setup();
    await screen.findByText(`${MANY} Kanäle`);
    await user.click(screen.getByRole('checkbox', { name: 'Geladene auswählen' }));
    await user.click(await screen.findByRole('button', { name: `Alle ${MANY} Treffer auswählen` }));
    // Said to screen readers once, not as a notice on top of the page.
    expect(screen.getByText(`Alle ${MANY} Treffer sind ausgewählt.`)).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: /Treffer sind ausgewählt/ })).toBeNull();
    // The search replaced: the old hits cannot be named any more.
    await user.click(screen.getByRole('button', { name: 'Suche «kanal» entfernen' }));
    const line = 'Die Auswahl «alle Treffer» galt für den vorherigen Filter und ist aufgehoben.';
    // Nothing chosen: the bar is gone and its line stands where it stood, said politely.
    const said = await screen.findByText(line);
    expect(said.closest('p')).toHaveAttribute('role', 'status');
    expect(screen.queryByRole('region', { name: 'Aktionen für die Auswahl' })).toBeNull();
    expect(screen.queryByText(`Alle ${MANY} Treffer sind ausgewählt.`)).toBeNull();
    // «Schliessen» takes it away; so does the next choice.
    await user.click(screen.getByRole('button', { name: 'Schliessen' }));
    expect(screen.queryByText(line)).toBeNull();
    // Nothing was asked about rows nobody checked.
    expect(calls.some((call) => (call.body as { withinIds?: number[] } | null)?.withinIds)).toBe(
      false,
    );
  });

  it('says the lifted «all hits» also when the new filter has no hits', async () => {
    const many = Array.from({ length: MANY }, (_, i) =>
      channel({ id: 100 + i, name: `Kanal ${i}`, sourceName: `Kanal ${i}`, number: i + 1 }),
    );
    mockApi(
      routes({
        // «zzz» matches none of the offer.
        'POST /admin/live/channels/search': firstPageOnly((call) =>
          (call.body as { filter?: LiveAdminChannelFilter }).filter?.q === 'zzz'
            ? json({ total: many.length, matching: 0, channels: [] })
            : searchWithin(() => many)(call),
        ),
      }),
    );
    renderApp('/admin/tv?tab=sender&q=kanal');
    const user = userEvent.setup();
    await screen.findByText(`${MANY} Kanäle`);
    // The line's status stands outside the bar before anything is lifted.
    const lineStatus = () =>
      [...document.querySelectorAll('p[role="status"]')].find(
        (node) => !node.closest('[role="region"]'),
      );
    const before = lineStatus();
    expect(before).toBeDefined();
    await user.click(screen.getByRole('checkbox', { name: 'Geladene auswählen' }));
    await user.click(await screen.findByRole('button', { name: `Alle ${MANY} Treffer auswählen` }));
    // Another search with no hits: the empty state, and the line is said in the same region.
    const field = screen.getByRole('searchbox', { name: /^Suchen/ });
    await user.tripleClick(field);
    await userEvent.setup({ delay: null }).keyboard('zzz');
    await screen.findByText('Kein Kanal passt zu den Filtern.');
    const line = 'Die Auswahl «alle Treffer» galt für den vorherigen Filter und ist aufgehoben.';
    expect((await screen.findByText(line)).closest('p')).toBe(before);
    expect(before).toHaveAttribute('role', 'status');
  });

  it('stops at the limit of single ids, says why and offers all hits', async () => {
    // The limit made small: three loaded rows go past it.
    limit.max = 2;
    try {
      mockApi(routes());
      renderApp('/admin/tv?tab=sender');
      const user = userEvent.setup();
      await screen.findByRole('table', { name: 'Kanäle im Fernsehen' });
      await user.click(screen.getByRole('checkbox', { name: 'Geladene auswählen' }));
      const bar = screen.getByRole('region', { name: 'Aktionen für die Auswahl' });
      expect(within(bar).getByText('2 ausgewählt')).toBeVisible();
      expect(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' })).not.toBeChecked();
      expect(within(bar).getByRole('status')).toHaveTextContent(
        'Einzeln lassen sich höchstens 2 Kanäle auswählen. Für mehr: «Alle 3 Treffer auswählen».',
      );
      // One more by hand is not taken either.
      await user.click(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' }));
      expect(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' })).not.toBeChecked();
      await user.click(within(bar).getByRole('button', { name: 'Alle 3 Treffer auswählen' }));
      expect(within(bar).getByText('3 ausgewählt')).toBeVisible();
      expect(within(bar).getByRole('status')).toBeEmptyDOMElement();
    } finally {
      limit.max = 5000;
    }
  });

  it('names the limit when the server refuses too many ids', async () => {
    mockApi(
      routes({
        'PATCH /admin/live/channels': () =>
          problem(422, 'validation_failed', { errors: [{ field: 'ids', code: 'too_long' }] }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Einschalten' }));
    const bar = screen.getByRole('region', { name: 'Aktionen für die Auswahl' });
    expect(await within(bar).findByRole('alert')).toHaveTextContent(
      /Einzeln lassen sich höchstens 5.000 Kanäle auswählen\./,
    );
  });

  it('narrows by a facet and a search; the chips undo them', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/channels/search': searchPage(channels, {
          facets: {
            sources: { '1': 1, '2': 2 },
            sourceGroups: {},
            groups: { '0': 2, '4': 1 },
            states: { on: 1, off: 1, unplayable: 1 },
            guide: { none: 3 },
            logos: { none: 3 },
            keepWarm: { false: 3 },
            prefixes: { '': 3 },
            qualities: { '': 2, HD: 1 },
            backup: { false: 3 },
          },
        }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await screen.findByRole('table', { name: 'Kanäle im Fernsehen' });
    await search('zwei');
    const head = screen
      .getAllByRole('button', { name: /^Zustand/ })
      .find((button) => button.hasAttribute('aria-expanded'))!;
    await user.click(head);
    await user.click(
      within(screen.getByRole('group', { name: 'Zustand' })).getByRole('checkbox', {
        name: /Nicht abspielbar/,
      }),
    );
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.path === '/admin/live/channels/search' &&
            JSON.stringify((call.body as { filter?: unknown }).filter) ===
              JSON.stringify({ q: 'zwei', states: ['unplayable'] }),
        ),
      ).toBe(true),
    );
    const chips = screen.getByRole('group', { name: 'Aktive Filter' });
    await user.click(
      within(chips).getByRole('button', { name: 'Filter Zustand: Nicht abspielbar entfernen' }),
    );
    await user.click(within(chips).getByRole('button', { name: 'Suche «zwei» entfernen' }));
    expect(await screen.findByText('Kein Filter aktiv.')).toBeVisible();
  });

  it('starts from the filter in the address and writes its changes back without a step', async () => {
    const { calls } = mockApi(routes());
    const { router, history } = renderApp('/admin/tv?tab=sender&epg=stale');
    const user = userEvent.setup();
    await screen.findByRole('table', { name: 'Kanäle im Fernsehen' });
    expect(
      screen.getByRole('button', { name: 'Filter Programmdaten: Veraltet entfernen' }),
    ).toBeVisible();
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.path === '/admin/live/channels/search' &&
            JSON.stringify((call.body as { filter?: unknown }).filter) ===
              JSON.stringify({ guide: ['stale'] }),
        ),
      ).toBe(true),
    );
    const steps = history.length;
    await search('zwei');
    await waitFor(() =>
      expect(router.state.location.search).toEqual({ tab: 'sender', epg: 'stale', q: 'zwei' }),
    );
    // Replaced, not pushed: Back leaves the page as before.
    expect(history.length).toBe(steps);
    await user.click(
      screen.getByRole('button', { name: 'Filter Programmdaten: Veraltet entfernen' }),
    );
    await waitFor(() => expect(router.state.location.search).toEqual({ tab: 'sender', q: 'zwei' }));
  });

  it('follows the address when it changes from outside, as on Back', async () => {
    mockApi(routes());
    const { router } = renderApp('/admin/tv?tab=sender');
    await screen.findByRole('table', { name: 'Kanäle im Fernsehen' });
    expect(screen.getByText('Kein Filter aktiv.')).toBeVisible();
    await act(() => router.navigate({ href: '/admin/tv?tab=sender&q=eins&epg=none' }));
    expect(await screen.findByRole('button', { name: 'Suche «eins» entfernen' })).toBeVisible();
    expect(
      screen.getByRole('button', { name: 'Filter Programmdaten: Keine entfernen' }),
    ).toBeVisible();
    expect(screen.getByRole('searchbox', { name: /^Suchen/ })).toHaveValue('eins');
  });

  it('lands on the filtered list from a tile of «Programmdaten» inside the page', async () => {
    mockApi(
      routes({
        'GET /admin/live/epg': () =>
          json({
            sources: [],
            counts: {
              automatic: 0,
              byId: 0,
              byName: 0,
              manual: 0,
              loading: 0,
              suggested: 0,
              none: 3,
              stale: 0,
            },
            suggestions: [],
          }),
      }),
    );
    const { router } = renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole('link', { name: 'Keine: 3 Kanäle. In «Alle Kanäle» zeigen' }),
    );
    expect(await screen.findByRole('table', { name: 'Kanäle im Fernsehen' })).toBeVisible();
    expect(router.state.location.search).toEqual({ tab: 'sender', epg: 'none' });
    expect(
      screen.getByRole('button', { name: 'Filter Programmdaten: Keine entfernen' }),
    ).toBeVisible();
  });

  it('names the matches outside the offer and links into «Kanallisten» with that search', async () => {
    mockApi(
      routes({
        'POST /admin/live/channels/search': searchPage(channels, {
          outside: [{ sourceId: 2, sourceName: 'Anbieter Süd', entries: 4 }],
        }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await search('zwei', await screen.findByRole('searchbox', { name: /^Suchen/ }));
    const link = await screen.findByRole('link', {
      name: '4 Kanäle mit «zwei» bei «Anbieter Süd»',
    });
    expect(link).toHaveAttribute('href', '/admin/tv?tab=kanallisten&quelle=2&suche=zwei');
    // The links stand where the sentence puts them (one text with a place for them).
    expect(link.closest('p')).toHaveTextContent(
      'Nicht im Fernsehen, aber beim Anbieter: 4 Kanäle mit «zwei» bei «Anbieter Süd»',
    );
    // A new render keeps the link (its focus would go with it otherwise).
    const kept = screen.getByRole('link', { name: '4 Kanäle mit «zwei» bei «Anbieter Süd»' });
    await user.click(screen.getByRole('checkbox', { name: 'Zwei auswählen' }));
    expect(kept.isConnected).toBe(true);
  });

  it('edits name, number and groups; the facts of the source stand on top', async () => {
    let tries = 0;
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/channels/11': () => {
          tries += 1;
          return tries === 1
            ? problem(422, 'validation_failed', { errors: [{ field: 'number', code: 'taken' }] })
            : json({ ...channels[0], ownName: 'Eins plus', name: 'Eins plus', number: 7 });
        },
        'POST /admin/live/lists': savedLists,
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    expect(within(dialog).getByText('NORD | ALLGEMEIN')).toBeVisible();
    expect(within(dialog).getByText('Anbieter Nord')).toBeVisible();
    await user.type(within(dialog).getByRole('textbox', { name: /^Eigener Name/ }), 'Eins plus');
    const number = within(dialog).getByRole('textbox', { name: /^Nummer/ });
    await user.clear(number);
    await user.type(number, '2');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(
      await within(dialog).findByText('Diese Nummer hat schon ein anderer Kanal.'),
    ).toBeVisible();
    await user.clear(number);
    await user.type(number, '7');
    // The own groups as boxes: unticking takes «Nord» out; «Sport» comes from the picker.
    const choice = within(dialog).getByRole('group', { name: /^Kanallisten/ });
    expect(
      within(choice)
        .getAllByRole('checkbox')
        .map((box) => box.getAttribute('name')),
    ).toEqual(['groupIds']);
    await user.click(within(choice).getByRole('checkbox', { name: 'Nord' }));
    await user.click(within(dialog).getByRole('combobox', { name: 'Kanalliste hinzufügen' }));
    await user.keyboard('Spo{ArrowDown}{ArrowDown}{Enter}');
    expect(within(choice).getByRole('checkbox', { name: 'Sport' })).toBeChecked();
    // The picker is empty again and keeps the focus, for the next group.
    const picker = within(dialog).getByRole('combobox', { name: 'Kanalliste hinzufügen' });
    expect(picker).toHaveValue('');
    expect(picker).toHaveFocus();
    expect(within(choice).getByRole('checkbox', { name: 'Nord' })).not.toBeChecked();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Eins plus ist gespeichert.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'PATCH').at(-1)?.body).toEqual({
      name: 'Eins plus',
      number: 7,
    });
    // The lists go their own way, asked first since the channel leaves one.
    expect(listSaves(calls).at(-1)).toEqual({
      changes: {
        lists: [
          { groupId: 5, add: [{ channelId: 11 }] },
          { groupId: 4, remove: [{ channelId: 11 }] },
        ],
      },
    });
  });

  it('makes a group typed in the channel dialog when it is saved, once', async () => {
    let tries = 0;
    const { calls } = mockApi(
      routes({
        'POST /admin/live/lists': () => {
          tries += 1;
          return tries === 1 ? problem(500, 'internal') : savedLists();
        },
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Kanalliste hinzufügen' }));
    await user.keyboard('Kino{ArrowDown}{Enter}');
    const choice = within(dialog).getByRole('group', { name: /^Kanallisten/ });
    expect(within(choice).getByRole('checkbox', { name: 'Neue Kanalliste «Kino»' })).toBeChecked();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await user.click(await within(dialog).findByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText(/ist gespeichert\.$/)).toBeInTheDocument();
    // The list is made with the channel in it, in one request; nothing else changed.
    expect(listSaves(calls).at(-1)).toEqual({
      changes: { lists: [{ key: 'n0', name: 'Kino', add: [{ channelId: 11 }] }] },
    });
    expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(0);
  });

  it('names no group by its bare id: a skeleton while they load, a text when one is gone', async () => {
    let answer: (response: Response) => void = () => {};
    mockApi(
      routes({
        'GET /admin/live/groups': () => new Promise<Response>((resolve) => (answer = resolve)),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    // Loading: no box named «4» (the id of the channel's group «Nord»).
    expect(within(dialog).queryByRole('checkbox')).toBeNull();
    expect(within(dialog).queryByText('4')).toBeNull();
    // Loaded without «Nord» (deleted meanwhile): a text, not the id.
    act(() => answer(json({ groups: [groups[1]] })));
    const choice = await within(dialog).findByRole('group', { name: /^Kanallisten/ });
    expect(
      within(choice).getByRole('checkbox', { name: 'Kanalliste gibt es nicht mehr' }),
    ).toBeChecked();
    expect(within(dialog).queryByText('4')).toBeNull();
  });

  it('says so when the groups do not load, instead of a skeleton or a picker', async () => {
    mockApi(routes({ 'GET /admin/live/groups': () => problem(500, 'internal') }));
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    // A notice where the groups stand, not the id of the channel's group «Nord».
    expect(
      await within(dialog).findByText('Etwas ist schiefgelaufen. Versuche es erneut.'),
    ).toBeVisible();
    expect(within(dialog).queryByRole('group', { name: /^Kanallisten/ })).toBeNull();
    expect(within(dialog).queryByText('4')).toBeNull();
    // No picker either: it could not tell an existing name from a new one (review L1).
    expect(within(dialog).queryByRole('combobox', { name: 'Kanalliste hinzufügen' })).toBeNull();
    // The rest of the dialog works: name and number stay editable.
    expect(within(dialog).getByRole('textbox', { name: /^Nummer/ })).toBeEnabled();
  });

  it('keeps the known groups and the picker when only a reload of the groups fails', async () => {
    let failing = false;
    mockApi(
      routes({
        'GET /admin/live/groups': () => (failing ? problem(500, 'internal') : json({ groups })),
      }),
    );
    const { queryClient } = renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    expect(await within(dialog).findByRole('group', { name: /^Kanallisten/ })).toBeVisible();
    // A reload in the background fails while the dialog is open (review 4, L-3).
    failing = true;
    await act(() => queryClient.refetchQueries());
    expect(
      await within(dialog).findByText('Etwas ist schiefgelaufen. Versuche es erneut.'),
    ).toBeVisible();
    expect(within(dialog).getByRole('group', { name: /^Kanallisten/ })).toBeVisible();
    expect(within(dialog).getByRole('combobox', { name: 'Kanalliste hinzufügen' })).toBeVisible();
  });

  it('takes a typed name once, without regard to case', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Kanalliste hinzufügen' }));
    await user.keyboard('Kino{ArrowDown}{Enter}');
    await user.keyboard('kino{ArrowDown}{Enter}');
    const choice = within(dialog).getByRole('group', { name: /^Kanallisten/ });
    expect(
      within(choice)
        .getAllByRole('checkbox')
        .map((box) => box.getAttribute('value')),
    ).toEqual(['4', 'new:Kino']);
  });

  it('reloads the channels when the dialog closes after only its name was stored', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/channels/11': () => json({ ...channels[0], name: 'Anders' }),
        'POST /admin/live/lists': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'changes.lists.0.name', code: 'taken' }],
          }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Eigener Name/ }), 'Anders');
    await user.click(within(dialog).getByRole('combobox', { name: 'Kanalliste hinzufügen' }));
    await user.keyboard('Kino{ArrowDown}{Enter}');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(
      await within(dialog).findByText(/^Ein Name geht nicht oder ist inzwischen vergeben\./),
    ).toBeVisible();
    expect(patches(calls)).toHaveLength(1);
    const reads = () =>
      calls.filter((call) => call.method === 'GET' && call.path === '/admin/live/groups').length;
    const before = reads();
    await user.click(within(dialog).getByRole('button', { name: 'Abbrechen' }));
    await waitFor(() => expect(reads()).toBeGreaterThan(before));
  });

  it('draws the channel dialog for hundreds of groups with its own groups only', async () => {
    const many: LiveAdminGroup[] = Array.from({ length: 400 }, (_, index) => ({
      id: 100 + index,
      name: `Kanalliste ${String(index + 1).padStart(3, '0')}`,
      channelCount: 1,
      hidden: false,
    }));
    mockApi(
      routes({
        'GET /admin/live/groups': () => json({ groups: [...groups, ...many] }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    expect(within(dialog).getAllByRole('checkbox')).toHaveLength(1);
    await user.click(within(dialog).getByRole('combobox', { name: 'Kanalliste hinzufügen' }));
    await user.keyboard('Kanalliste');
    const list = await screen.findByRole('listbox');
    // A bounded list with the rest counted, not 400 options.
    expect(within(list).getAllByRole('option').length).toBeLessThanOrEqual(51);
    expect(screen.getByText('350 weitere; tippe weiter.')).toBeInTheDocument();
  });

  it('puts the chosen channels into a group, a new one too, and takes them out of one', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/channels': () => json({ updated: 2, groupId: 9 }),
        'POST /admin/live/lists': savedLists,
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Zu Kanalliste …' }));
    let dialog = await screen.findByRole('dialog', {
      name: '2 Kanäle zu einer Kanalliste hinzufügen',
    });
    await user.click(within(dialog).getByRole('combobox', { name: 'Kanalliste' }));
    await user.keyboard('Kino{ArrowDown}{Enter}');
    await user.click(
      within(dialog).getByRole('button', { name: 'Kanalliste anlegen und 2 hinzufügen' }),
    );
    expect(await screen.findByText('2 Kanäle in «Kino».')).toBeInTheDocument();
    expect(patches(calls).at(-1)).toEqual({ ids: [12, 13], addGroupName: 'Kino' });

    await user.click(screen.getByRole('checkbox', { name: 'Eins auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Aus Kanalliste …' }));
    dialog = await screen.findByRole('dialog', { name: '1 Kanal aus einer Kanalliste nehmen' });
    await user.click(within(dialog).getByRole('combobox', { name: 'Kanalliste' }));
    await user.keyboard('{ArrowDown}{Enter}');
    expect(within(dialog).getByText(/In «Nord» steht 1 der Auswahl\./)).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Aus der Kanalliste nehmen' }));
    expect(await screen.findByText('1 Kanal aus «Nord» genommen.')).toBeInTheDocument();
    expect(listSaves(calls)).toEqual([
      { changes: { lists: [{ groupId: 4, remove: [{ channelId: 11 }] }] }, dryRun: true },
      { changes: { lists: [{ groupId: 4, remove: [{ channelId: 11 }] }] } },
    ]);
  });

  it('says what goes before a channel loses its last list, and a no keeps everything', async () => {
    const { calls } = mockApi(routes({ 'POST /admin/live/lists': leaving }));
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Eins auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Aus Kanalliste …' }));
    const dialog = await screen.findByRole('dialog', {
      name: '1 Kanal aus einer Kanalliste nehmen',
    });
    expect(within(dialog).getByText(/sind nicht mehr im Fernsehen\./)).toBeVisible();
    await user.click(within(dialog).getByRole('combobox', { name: 'Kanalliste' }));
    await user.keyboard('{ArrowDown}{Enter}');
    await user.click(within(dialog).getByRole('button', { name: 'Aus der Kanalliste nehmen' }));
    let loss = await screen.findByRole('dialog', { name: '1 Kanal verlässt das Fernsehen' });
    expect(within(loss).getByText('1 geplante Aufnahme fällt aus.')).toBeVisible();
    await user.click(within(loss).getByRole('button', { name: 'Abbrechen' }));
    await waitFor(() => expect(loss).not.toBeInTheDocument());
    // The dialog before it stands as it was, without a refusal.
    expect(within(dialog).queryByRole('alert')).toBeNull();
    expect(listSaves(calls).every((body) => body.dryRun)).toBe(true);
    await user.click(within(dialog).getByRole('button', { name: 'Aus der Kanalliste nehmen' }));
    loss = await screen.findByRole('dialog', { name: '1 Kanal verlässt das Fernsehen' });
    await user.click(within(loss).getByRole('button', { name: 'Speichern und herausnehmen' }));
    expect(await screen.findByText('1 Kanal aus «Nord» genommen.')).toBeInTheDocument();
    expect(listSaves(calls).at(-1)?.dryRun).toBeUndefined();
  });

  it('asks the same in the dialog of a channel, before it stores anything', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/lists': leaving,
        'PATCH /admin/live/channels/11': () => json({ ...channels[0], name: 'Anders' }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Bearbeiten: Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Eins bearbeiten' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Eigener Name/ }), 'Anders');
    await user.click(within(dialog).getByRole('checkbox', { name: 'Nord' }));
    expect(
      within(dialog).getByText('Ohne Kanalliste ist der Kanal nicht mehr im Fernsehen.'),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    let loss = await screen.findByRole('dialog', { name: '1 Kanal verlässt das Fernsehen' });
    await user.click(within(loss).getByRole('button', { name: 'Abbrechen' }));
    await waitFor(() => expect(loss).not.toBeInTheDocument());
    expect(patches(calls)).toHaveLength(0);
    expect(within(dialog).getByRole('checkbox', { name: 'Nord' })).not.toBeChecked();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    loss = await screen.findByRole('dialog', { name: '1 Kanal verlässt das Fernsehen' });
    await user.click(within(loss).getByRole('button', { name: 'Speichern und herausnehmen' }));
    expect(await screen.findByText('1 Kanal aus dem Fernsehen genommen.')).toBeInTheDocument();
    expect(patches(calls)).toEqual([{ name: 'Anders' }]);
    expect(listSaves(calls).at(-1)).toEqual({
      changes: { lists: [{ groupId: 4, remove: [{ channelId: 11 }] }] },
    });
  });

  it('takes channels out of the offer only after the facts', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/channels': (call) =>
          (call.body as LiveChannelsUpdate).dryRun
            ? json({
                updated: 2,
                skipped: 1,
                removal: {
                  channels: 2,
                  watching: [],
                  watchingCount: 0,
                  numbers: 2,
                  numberLow: 2,
                  numberHigh: 3,
                  ownGroups: [],
                  ownGroupsCount: 0,
                  keepWarm: 0,
                  favorites: 0,
                  favoriteProfiles: 0,
                  keptNames: 0,
                  keptMappings: 0,
                  remaining: [{ sourceId: 2, sourceName: 'Anbieter Süd', channels: 0, groups: [] }],
                },
              })
            : json({ updated: 2, skipped: 1 }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Aus dem Fernsehen nehmen …' }));
    const dialog = await screen.findByRole('dialog', {
      name: '2 Kanäle aus dem Fernsehen nehmen?',
    });
    expect(
      await within(dialog).findByText('2 Nummern zwischen 2 und 3 werden frei.'),
    ).toBeVisible();
    expect(
      within(dialog).getByText(/1 Kanal einer einzelnen Adresse ist übersprungen/),
    ).toBeVisible();
    await user.click(
      within(dialog).getByRole('button', { name: '2 Kanäle aus dem Fernsehen nehmen' }),
    );
    expect(
      await screen.findByText(/^2 Kanäle aus dem Fernsehen genommen\. 1 Kanal/),
    ).toBeInTheDocument();
    expect(patches(calls).at(-1)).toEqual({ ids: [12, 13], takeOut: true });
  });

  it('names viewers without a number and closes a refused take-out onto «Abbrechen»', async () => {
    mockApi(
      routes({
        'PATCH /admin/live/channels': (call) =>
          (call.body as LiveChannelsUpdate).dryRun
            ? json({
                updated: 2,
                removal: {
                  channels: 2,
                  watching: [
                    { profileName: 'Mia', channelName: 'Zwei', since: '2026-12-17T10:00:00Z' },
                  ],
                  watchingCount: 1,
                  numbers: 2,
                  numberLow: 2,
                  numberHigh: 3,
                  ownGroups: [],
                  ownGroupsCount: 0,
                  keepWarm: 0,
                  favorites: 2,
                  favoriteProfiles: 1,
                  keptNames: 0,
                  keptMappings: 0,
                  remaining: [{ sourceId: 2, sourceName: 'Anbieter Süd', channels: 0, groups: [] }],
                },
              })
            : problem(503, 'unavailable'),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Aus dem Fernsehen nehmen …' }));
    const dialog = await screen.findByRole('dialog', {
      name: '2 Kanäle aus dem Fernsehen nehmen?',
    });
    // Sources repeat names: the facts name the channel, never a number looked up by its name.
    expect(
      await within(dialog).findByText('Mia schaut gerade «Zwei». Das Bild stoppt innert Sekunden.'),
    ).toBeVisible();
    expect(within(dialog).getByText('In den Favoriten: 2 Kanäle bei 1 Profil.')).toBeVisible();
    await user.click(
      within(dialog).getByRole('button', { name: '2 Kanäle aus dem Fernsehen nehmen' }),
    );
    const refusal = await within(dialog).findByRole('alert');
    await user.click(within(refusal).getByRole('button', { name: 'Schliessen' }));
    expect(within(dialog).queryByRole('alert')).toBeNull();
    expect(within(dialog).getByRole('button', { name: 'Abbrechen' })).toHaveFocus();
  });

  it('numbers the chosen channels with the preview of the server', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/channels': (call) => {
          const body = call.body as LiveChannelsUpdate;
          if (body.dryRun) {
            return json({
              updated: 2,
              numbers: {
                first: [
                  { channelId: 12, name: 'Zwei', number: 4, before: 2 },
                  { channelId: 13, name: 'Zwei HD', number: 6, before: 3 },
                ],
                skipped: 1,
                exceedsMax: false,
              },
            });
          }
          return json({ updated: 2 });
        },
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Nummerieren …' }));
    const dialog = await screen.findByRole('dialog', { name: '2 Kanäle nummerieren' });
    const first = within(dialog).getByRole('textbox', { name: /^Erste Nummer/ });
    await waitFor(() => expect(first).toHaveValue('4'));
    expect(
      await within(dialog).findByText(
        '1 Nummer ist schon bei anderen Kanälen und wird übersprungen.',
      ),
    ).toBeVisible();
    expect(within(dialog).getByText('bisher 3')).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: '2 Kanäle nummerieren' }));
    expect(await screen.findByText('2 Kanäle nummeriert ab 4.')).toBeInTheDocument();
    expect(patches(calls).at(-1)).toEqual({ ids: [12, 13], numberFrom: 4 });
  });

  it('suggests tidying up from 2000 channels of one source in the offer', async () => {
    mockApi(
      routes({
        'GET /admin/live/sources': () =>
          json({
            sources: [
              source({
                id: 1,
                offer: {
                  total: 24903,
                  offered: 24903,
                  newGroups: 0,
                  newEntries: 0,
                },
              }),
            ],
          }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    expect(
      await screen.findByText(/^Von «Anbieter Nord» sind 24.903 Kanäle im Fernsehen\.$/),
    ).toBeVisible();
    expect(screen.getByRole('link', { name: 'Kanallisten aufräumen' })).toHaveAttribute(
      'href',
      '/admin/tv?tab=kanallisten&quelle=1',
    );
  });

  it("says the result of a bulk action at the bottom, in the bar's place, until the next change", async () => {
    mockApi(routes({ 'PATCH /admin/live/channels': () => json({ updated: 1 }) }));
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Einschalten' }));
    // In the dock's status, there before the line (said once), and nowhere else: not in the
    // page's line above the tabs (Marco's decision of 17 December 2026).
    await waitFor(() => expect(dockStatus()).toHaveTextContent('1 Kanal eingeschaltet.'));
    expect(screen.getAllByText('1 Kanal eingeschaltet.')).toHaveLength(1);
    // The bar went with the selection; the next choice takes the line away.
    expect(screen.queryByRole('region', { name: 'Aktionen für die Auswahl' })).toBeNull();
    await user.click(screen.getByRole('checkbox', { name: 'Eins auswählen' }));
    expect(screen.queryByText('1 Kanal eingeschaltet.')).toBeNull();
  });

  it("takes the result of a row's switch to the bottom too, and «Schliessen» takes it away", async () => {
    // The reload after the switch is held until released: «Schliessen» comes while it runs.
    let release: (() => void) | null = null;
    let held = false;
    const page = searchPage(channels);
    mockApi(
      routes({
        'PATCH /admin/live/channels': () => {
          held = true;
          return json({ updated: 1 });
        },
        'POST /admin/live/channels/search': (call) =>
          held
            ? new Promise<Response>((done) => {
                release = () => done(page(call));
              })
            : page(call),
      }),
    );
    const { queryClient } = renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    const title = await screen.findByRole('heading', { level: 1 });
    let titleFocused = 0;
    title.addEventListener('focus', () => (titleFocused += 1));
    await user.click(await screen.findByRole('switch', { name: 'Zwei eingeschaltet' }));
    await waitFor(() => expect(dockStatus()).toHaveTextContent(/^Zwei ist (ein|aus)geschaltet\.$/));
    expect(screen.getAllByText(/^Zwei ist (ein|aus)geschaltet\.$/)).toHaveLength(1);
    await waitFor(() => expect(release).not.toBeNull());
    // No row stands in the window yet (jsdom lays nothing out): the lost focus goes to the list's
    // Tab stop, without a scroll, never to the h1.
    const dock = dockStatus()!.closest('[data-bulk-dock]') as HTMLElement;
    await user.click(within(dock).getByRole('button', { name: 'Schliessen' }));
    expect(dockStatus()).toHaveTextContent('');
    await waitFor(() => expect(document.activeElement?.closest('tbody')).not.toBeNull());
    // Now the reload ends with the rows in the window: the switch's own refresh leaves the focus
    // where it is; the h1 never had it (it scrolled the page to its top, QA D2).
    const box = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockImplementation(function (this: HTMLElement) {
        return this.tagName === 'TR' ? new DOMRect(0, 200, 400, 40) : new DOMRect();
      });
    const before = document.activeElement;
    release!();
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    await act(() => afterRender());
    expect(document.activeElement).toBe(before);
    expect(titleFocused).toBe(0);
    box.mockRestore();
  });

  it('says the result of a row above the bar while other rows stay chosen', async () => {
    mockApi(routes({ 'PATCH /admin/live/channels': () => json({ updated: 1 }) }));
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Eins auswählen' }));
    const bar = screen.getByRole('region', { name: 'Aktionen für die Auswahl' });
    await user.click(screen.getByRole('switch', { name: 'Zwei eingeschaltet' }));
    // Not lost behind the bar: a line of the dock above it, in its status.
    await waitFor(() => expect(dockStatus()).toHaveTextContent(/^Zwei ist (ein|aus)geschaltet\.$/));
    expect(bar).toBeVisible();
    expect(
      dockStatus()!.compareDocumentPosition(bar) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    // The next change of the selection takes it away; the bar stays.
    await user.click(screen.getByRole('checkbox', { name: 'Zwei auswählen' }));
    expect(dockStatus()).toHaveTextContent('');
    expect(within(bar).getByText('2 ausgewählt')).toBeVisible();
  });

  it('confirms the suggestions of programme data; the result names what changed, also 0', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/channels': (call) =>
          (call.body as LiveChannelsUpdate).dryRun
            ? json({ updated: 2, suggested: 1 })
            : json({ updated: 1 }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('checkbox', { name: 'Zwei auswählen' }));
    await user.click(screen.getByRole('checkbox', { name: 'Zwei HD auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Programmdaten …' }));
    const dialog = await screen.findByRole('dialog', { name: 'Programmdaten für 2 Kanäle' });
    expect(
      await within(dialog).findByRole('radio', {
        name: 'Vorschläge bestätigen (1 der Auswahl hat einen)',
      }),
    ).toBeChecked();
    // The search in one programme source says what it touches: only channels without data.
    await user.click(
      within(dialog).getByRole('radio', { name: 'In einer bestimmten Programmquelle suchen' }),
    );
    expect(
      within(dialog).getByText(
        /^Der Server sucht in dieser Quelle die ausgewählten Kanäle ohne Programmdaten\./,
      ),
    ).toBeVisible();
    await user.click(
      within(dialog).getByRole('radio', {
        name: 'Vorschläge bestätigen (1 der Auswahl hat einen)',
      }),
    );
    await user.click(within(dialog).getByRole('button', { name: '1 Vorschlag bestätigen' }));
    expect(await screen.findByText('1 Vorschlag bestätigt.')).toBeInTheDocument();
    expect(patches(calls).at(-1)).toEqual({ ids: [12, 13], epg: { mode: 'confirmSuggestions' } });
  });

  it('adds channels through «Kanallisten», with the channels of their source', async () => {
    mockApi(
      routes({
        'POST /admin/live/channels/search': searchPage(channels, {
          outside: [{ sourceId: 2, sourceName: 'Anbieter Süd', entries: 7 }],
        }),
      }),
    );
    renderApp('/admin/tv?tab=sender');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Kanäle hinzufügen …' }));
    const dialog = await screen.findByRole('dialog', { name: 'Kanäle hinzufügen' });
    expect(
      within(dialog).getByRole('link', { name: 'Kanäle wählen: Anbieter Nord' }),
    ).toHaveAttribute('href', '/admin/tv?tab=kanallisten&quelle=1');
    await search('kino', within(dialog).getByRole('searchbox', { name: 'Kanal suchen' }));
    expect(await within(dialog).findByText('7 Treffer, die nicht im Fernsehen sind')).toBeVisible();
    expect(within(dialog).getByRole('link', { name: 'Dort suchen: Anbieter Süd' })).toHaveAttribute(
      'href',
      '/admin/tv?tab=kanallisten&quelle=2&suche=kino',
    );
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Kanäle hinzufügen …' })).toHaveFocus(),
    );
  });
});
