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
  // `filter=no_guide`: the channel with a suggestion is among them as well.
  'POST /admin/live/channels/search': () =>
    searchPage([adminChannel(21, 'Eins', 1), adminChannel(22, 'Zwei', 2)]),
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
    await user.click(within(table).getByRole('button', { name: 'Programm aktualisieren' }));
    await waitFor(() =>
      expect(
        calls
          .filter((call) => call.method === 'POST' && call.path !== SEARCH)
          .map((call) => call.path),
      ).toEqual(['/admin/live/epg/sources/9/refresh']),
    );
    expect(
      await screen.findByText(
        'Programm wird geladen. Der neue Stand erscheint hier, sobald der Abruf fertig ist.',
      ),
    ).toBeInTheDocument();
    // The button for every source stays.
    expect(screen.getByRole('button', { name: 'Jetzt aktualisieren' })).toBeEnabled();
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
    await user.click(within(table).getByRole('button', { name: 'Programm aktualisieren' }));
    // The tab's notice of a failure, as for «Jetzt aktualisieren», with what it means here.
    expect(await screen.findByRole('alert')).toHaveTextContent(
      '«Programm» gibt es als Programmquelle nicht mehr. Die Liste zeigt den aktuellen Stand.',
    );
  });

  it('shows a waiting or running load in its row and takes no press meanwhile', async () => {
    const { calls } = mockApi(routes({ 'GET /admin/live/epg': () => json(withLoad('running')) }));
    renderApp('/admin/tv?tab=programmdaten');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Programmquellen' });
    const row = within(table).getByRole('row', { name: /Programm/ });
    expect(row).toHaveTextContent('Wird geladen');
    const button = within(row).getByRole('button', { name: 'Programm aktualisieren' });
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
    const channelsBefore = asked('/admin/live/channels/search', 'POST');
    // The next answer has no load: the row says nothing more, and the page is asked again.
    await act(() => vi.advanceTimersByTimeAsync(5_000));
    await waitFor(() =>
      expect(within(table).getByRole('row', { name: /Programm/ })).not.toHaveTextContent('Wartet'),
    );
    await waitFor(() =>
      expect(asked('/admin/live/channels/search', 'POST')).toBeGreaterThan(channelsBefore),
    );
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
    // «Anderer …» with a single candidate as well.
    await user.click(
      await screen.findByRole('button', { name: 'Anderen Vorschlag für Eins wählen' }),
    );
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
});
