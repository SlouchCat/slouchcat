import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import type { LiveAdminChannel, LiveEpgOverview } from './queries';

/** An answer of `searchLiveAdminChannels` with every channel on one page. */
const searchPage = (list: readonly unknown[]) =>
  json({ total: list.length, matching: list.length, channels: list });

/** The search of the channels is a POST too; the changes are the other POST calls. */
const SEARCH = '/admin/live/channels/search';

// «Programmdaten» (concept 31, 11.6 and 13.2/13.3): a failed load names its class; «Anderer …»
// offers the server's candidates and a search over every channel of the programme data
// (`searchLiveEpgChannels`, from two characters on), for every suggestion; the channels without
// programme data and without a suggestion get the same dialog with «Zuordnen …».

const overview: LiveEpgOverview = {
  sources: [
    {
      id: 9,
      name: 'Programm',
      channels: 120,
      programmes: 340,
      lastFetch: { at: '2026-12-11T08:00:00Z', result: 'failed', problem: 'truncated' },
    },
  ],
  counts: {
    automatic: 2,
    byId: 2,
    byName: 0,
    loading: 0,
    manual: 0,
    suggested: 1,
    none: 2,
    stale: 0,
  },
  suggestions: [
    {
      channelId: 21,
      channelName: 'Eins',
      number: 1,
      candidates: [{ epgSourceId: 9, epgChannelId: 'eins.tv', name: 'Kanal Eins' }],
    },
  ],
};

const adminChannel = (id: number, name: string, number: number): LiveAdminChannel => ({
  id,
  sourceId: 1,
  addedAt: '2026-12-01T08:00:00Z',
  logo: 'none',
  sourceName: name,
  name,
  number,
  groupIds: [],
  enabled: true,
  groupHidden: false,
  keepWarm: false,
  epgMode: 'none',
  generationsPerHour: 0,
  entriesWithoutIdr: 0,
});

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /admin/live/sources': () => json({ sources: [] }),
  'GET /admin/live/epg': () => json(overview),
  // `guide: ['none']`: the channel with a suggestion is not among them.
  'POST /admin/live/channels/search': () => searchPage([adminChannel(22, 'Zwei', 2)]),
  'GET /admin/live/epg/channels': () =>
    json({
      channels: [
        {
          sourceId: 9,
          sourceName: 'Programm',
          id: 'zwei.tv',
          name: 'Kanal Zwei',
          now: { title: 'Nachrichten', start: '2026-12-11T08:00:00Z', end: '2026-12-11T08:30:00Z' },
        },
      ],
    }),
  'PUT /admin/live/channels/*/epg': () => json(adminChannel(22, 'Zwei', 2)),
  ...extra,
});

/** The `q` of every search the page sent. */
const searches = (fetchMock: ReturnType<typeof mockApi>['fetchMock']) =>
  fetchMock.mock.calls
    .map(([input]) => new URL(input.url))
    .filter((url) => url.pathname.endsWith('/admin/live/epg/channels'))
    .map((url) => url.searchParams.get('q'));

/** The overview with the load of source 9 as given (absent: none waits or runs). */
const withLoad = (load?: 'queued' | 'running'): LiveEpgOverview => ({
  ...overview,
  sources: overview.sources.map((source) => ({ ...source, ...(load ? { load } : {}) })),
});

describe('admin live TV programme data', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('loads one programme source by its button and says so', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/epg/sources/*/refresh': () => new Response(null, { status: 202 }),
      }),
    );
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Programmquellen' });
    await user.click(within(table).getByRole('button', { name: 'Programm nochmals laden' }));
    await waitFor(() =>
      expect(
        calls
          .filter((call) => call.method === 'POST' && call.path !== SEARCH)
          .map((call) => call.path),
      ).toEqual(['/admin/live/epg/sources/9/refresh']),
    );
    expect(await screen.findByText('«Programm» wird geladen.')).toBeInTheDocument();
    // The button for every source stays.
    expect(screen.getByRole('button', { name: 'Alle laden' })).toBeEnabled();
  });

  it('names a load of one source refused because the source is gone', async () => {
    mockApi(
      routes({
        'POST /admin/live/epg/sources/*/refresh': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'sourceId', code: 'invalid_value' }],
          }),
      }),
    );
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Programmquellen' });
    await user.click(within(table).getByRole('button', { name: 'Programm nochmals laden' }));
    // The notice stands in the row of the source until it is closed.
    const alert = await within(table).findByRole('alert');
    expect(alert).toHaveTextContent(
      '«Programm» gibt es als Programmquelle nicht mehr. Die Liste zeigt den aktuellen Stand.',
    );
    await user.click(within(alert).getByRole('button', { name: 'Schliessen' }));
    expect(within(table).queryByRole('alert')).toBeNull();
  });

  it('shows a waiting or running load in its row and takes no press meanwhile', async () => {
    const { calls } = mockApi(routes({ 'GET /admin/live/epg': () => json(withLoad('running')) }));
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Programmquellen' });
    const row = within(table).getByRole('row', { name: /Programm/ });
    expect(row).toHaveTextContent('Wird geladen');
    expect(row).toHaveTextContent('Lädt …');
    const button = within(row).getByRole('button', { name: 'Programm nochmals laden' });
    expect(button).toHaveAttribute('aria-disabled', 'true');
    await user.click(button);
    expect(calls.filter((call) => call.method === 'POST' && call.path !== SEARCH)).toEqual([]);
  });

  it('asks again while a load waits, stops when none does and refreshes the page then', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let answers = 0;
    const { calls } = mockApi(
      routes({
        'GET /admin/live/epg': () => {
          answers += 1;
          return json(withLoad(answers === 1 ? 'queued' : undefined));
        },
      }),
    );
    const asked = (path: string, method = 'GET') =>
      calls.filter((call) => call.method === method && call.path === path).length;
    renderApp('/admin/tv?tab=programmdaten');
    const table = await screen.findByRole('table', { name: 'Programmquellen' });
    expect(within(table).getByRole('row', { name: /Programm/ })).toHaveTextContent('Wartet');
    const groupsBefore = asked('/admin/live/sources');
    // The next answer has no load: the row says nothing more, and the page is asked again.
    await act(() => vi.advanceTimersByTimeAsync(5_000));
    await waitFor(() =>
      expect(within(table).getByRole('row', { name: /Programm/ })).not.toHaveTextContent('Wartet'),
    );
    await waitFor(() => expect(asked('/admin/live/sources')).toBeGreaterThan(groupsBefore));
    const epgAsked = asked('/admin/live/epg');
    await act(() => vi.advanceTimersByTimeAsync(20_000));
    expect(asked('/admin/live/epg')).toBe(epgAsked);
  });

  it('names the class of a failed load', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=programmdaten');
    const table = await screen.findByRole('table', { name: 'Programmquellen' });
    expect(within(table).getByRole('row', { name: /Programm/ })).toHaveTextContent(
      /Fehlgeschlagen.*Datei unvollständig/,
    );
  });

  it('searches the programme data from two characters on and maps a hit', async () => {
    const { calls, fetchMock } = mockApi(routes());
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    // «Anderer …» with a single candidate as well, in the band of the suggestions.
    await user.click(
      await screen.findByRole('button', { name: /^Vorschläge und veraltete Zuordnungen/ }),
    );
    await user.click(await screen.findByRole('button', { name: 'Anderer Vorschlag für Eins' }));
    const dialog = await screen.findByRole('dialog', { name: 'Programmdaten für Eins' });
    expect(within(dialog).getAllByRole('radio')).toHaveLength(1);
    const field = within(dialog).getByRole('textbox', { name: /^Kanal suchen/ });
    await user.type(field, 'z');
    // One character asks nothing.
    await new Promise((resolve) => setTimeout(resolve, 400));
    expect(searches(fetchMock)).toEqual([]);
    await user.type(field, 'w');
    const hit = await within(dialog).findByRole('radio', {
      name: /^Kanal Zwei · Programm · Jetzt: Nachrichten/,
    });
    expect(searches(fetchMock)).toEqual(['zw']);
    expect(within(dialog).getByText('1 Kanal gefunden.')).toBeInTheDocument();
    await user.click(hit);
    await user.click(within(dialog).getByRole('button', { name: 'Übernehmen' }));
    await waitFor(() =>
      expect(calls.find((call) => call.method === 'PUT')).toEqual(
        expect.objectContaining({
          path: '/admin/live/channels/21/epg',
          body: { epgSourceId: 9, epgChannelId: 'zwei.tv' },
        }),
      ),
    );
  });

  it('offers the search for a channel without programme data and without a suggestion', async () => {
    const { calls } = mockApi(routes());
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /^Ohne Programmdaten/ }));
    const table = await screen.findByRole('table', { name: 'Ohne Programmdaten' });
    // The channel with a suggestion stands in the work list only.
    expect(
      within(table)
        .getAllByRole('rowheader')
        .map((cell) => cell.textContent),
    ).toEqual(['Zwei']);
    await user.click(within(table).getByRole('button', { name: 'Programmdaten für Zwei wählen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Programmdaten für Zwei' });
    expect(within(dialog).queryAllByRole('radio')).toHaveLength(0);
    expect(within(dialog).getByRole('button', { name: 'Übernehmen' })).toBeDisabled();
    await user.type(within(dialog).getByRole('textbox', { name: /^Kanal suchen/ }), 'zwei');
    await user.click(await within(dialog).findByRole('radio', { name: /^Kanal Zwei/ }));
    await user.click(within(dialog).getByRole('button', { name: 'Übernehmen' }));
    expect(await screen.findByText('Zwei bekommt die Programmdaten von Kanal Zwei.')).toBeVisible();
    expect(calls.find((call) => call.method === 'PUT')?.path).toBe('/admin/live/channels/22/epg');
  });

  it('shows the first six channels without programme data, the others in «Alle Kanäle»', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/channels/search': () =>
          json({
            total: 300,
            matching: 300,
            channels: Array.from({ length: 6 }, (_, n) => adminChannel(30 + n, `Ohne ${n}`, n + 1)),
          }),
      }),
    );
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /^Ohne Programmdaten/ }));
    const table = await screen.findByRole('table', { name: 'Ohne Programmdaten' });
    expect(within(table).getAllByRole('rowheader')).toHaveLength(6);
    // One read of six, never a page through the whole offer.
    const reads = calls.filter((call) => call.path === SEARCH);
    expect(reads).toHaveLength(1);
    expect(reads[0]?.body).toMatchObject({ filter: { guide: ['none'] }, offset: 0, limit: 6 });
    expect(
      screen.getByRole('link', { name: 'Alle 300 ohne Programmdaten in «Alle Kanäle» zeigen' }),
    ).toHaveAttribute('href', '/admin/tv?tab=sender&epg=none');
    // One Tab stop for the list: only the first row's button is in the Tab order.
    const buttons = within(table).getAllByRole('button', { name: /^Programmdaten für Ohne/ });
    expect(buttons.filter((button) => button.tabIndex === 0)).toHaveLength(1);
  });

  it('counts from the server in tiles that lead into «Alle Kanäle» with their filter', async () => {
    const { calls } = mockApi(
      routes({
        'GET /admin/live/epg': () =>
          json({
            ...overview,
            counts: { ...overview.counts, automatic: 5, byId: 3, byName: 2, manual: 1, stale: 4 },
          }),
      }),
    );
    renderApp('/admin/tv?tab=programmdaten');
    const mapped = await screen.findByRole('link', {
      name: 'Zugeordnet: 6 Kanäle (3 aus Kennung · 2 aus Namen · 1 von Hand). In «Alle Kanäle» zeigen',
    });
    expect(mapped).toHaveAttribute('href', '/admin/tv?tab=sender&epg=byId,byName,manual');
    expect(
      screen.getByRole('link', {
        name: 'Veraltet: 4 Kanäle (Zuordnung passt nicht mehr). In «Alle Kanäle» zeigen',
      }),
    ).toHaveAttribute('href', '/admin/tv?tab=sender&epg=stale');
    expect(
      screen.getByRole('link', { name: 'Keine: 2 Kanäle. In «Alle Kanäle» zeigen' }),
    ).toHaveAttribute('href', '/admin/tv?tab=sender&epg=none');
    expect(screen.getByText('5 offen')).toBeVisible();
    // The page reads no channel list while its bands are closed.
    expect(calls.some((call) => call.path === SEARCH)).toBe(false);
  });

  it('shows the percentage of a running load when its size is known', async () => {
    mockApi(
      routes({
        'GET /admin/live/epg': () =>
          json({
            ...overview,
            sources: [{ ...overview.sources[0]!, load: 'running', progress: 0.42 }],
          }),
      }),
    );
    renderApp('/admin/tv?tab=programmdaten');
    const table = await screen.findByRole('table', { name: 'Programmquellen' });
    expect(within(table).getByRole('progressbar', { name: 'Wird geladen, 42 %' })).toBeVisible();
  });

  it('loads all sources one after the other and names a refusal until closed', async () => {
    let tries = 0;
    const { calls } = mockApi(
      routes({
        'POST /admin/live/epg/refresh': () => {
          tries += 1;
          return tries === 1 ? problem(500, 'internal') : new Response(null, { status: 202 });
        },
      }),
    );
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Alle laden' }));
    const alert = await screen.findByRole('alert');
    await user.click(within(alert).getByRole('button', { name: 'Schliessen' }));
    await user.click(screen.getByRole('button', { name: 'Alle laden' }));
    expect(
      await screen.findByText('Alle Programmquellen werden nacheinander geladen.'),
    ).toBeInTheDocument();
    expect(calls.filter((call) => call.path === '/admin/live/epg/refresh')).toHaveLength(2);
  });

  it('leaves its line above the tabs behind on the way to «Alle Kanäle», not to «Quellen»', async () => {
    mockApi(routes({ 'POST /admin/live/epg/refresh': () => new Response(null, { status: 202 }) }));
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Alle laden' }));
    const said = 'Alle Programmquellen werden nacheinander geladen.';
    expect(await screen.findByText(said)).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: 'Quellen' }));
    expect(screen.getByText(said)).toBeInTheDocument();
    // «Alle Kanäle» says what was done at the bottom: a stale line of another tab goes (review 5, L-1).
    await user.click(screen.getByRole('tab', { name: 'Alle Kanäle' }));
    expect(screen.queryByText(said)).toBeNull();
  });

  it('leaves its line behind also when «Alle Kanäle» comes by an address or by Back/Forward', async () => {
    mockApi(routes({ 'POST /admin/live/epg/refresh': () => new Response(null, { status: 202 }) }));
    const { history } = renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    const said = 'Alle Programmquellen werden nacheinander geladen.';
    await user.click(await screen.findByRole('button', { name: 'Alle laden' }));
    expect(await screen.findByText(said)).toBeInTheDocument();
    // A link (or selectTab from code) to «Alle Kanäle»: the line goes.
    act(() => history.push('/admin/tv?tab=sender'));
    await screen.findByRole('table', { name: 'Kanäle im Fernsehen' });
    expect(screen.queryByText(said)).toBeNull();
    // Back to «Programmdaten», the line said again; Forward to «Alle Kanäle»: it goes again.
    act(() => history.back());
    await user.click(await screen.findByRole('button', { name: 'Alle laden' }));
    expect(await screen.findByText(said)).toBeInTheDocument();
    act(() => history.forward());
    await screen.findByRole('table', { name: 'Kanäle im Fernsehen' });
    expect(screen.queryByText(said)).toBeNull();
  });

  it('confirms a suggestion', async () => {
    const { calls } = mockApi(routes());
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole('button', { name: /^Vorschläge und veraltete Zuordnungen/ }),
    );
    expect(screen.getByText('Vorschlag: Kanal Eins')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Bestätigen: Vorschlag für Eins' }));
    await waitFor(() =>
      expect(calls.find((call) => call.method === 'PUT')).toEqual(
        expect.objectContaining({
          path: '/admin/live/channels/21/epg',
          body: { epgSourceId: 9, epgChannelId: 'eins.tv' },
        }),
      ),
    );
  });
});
