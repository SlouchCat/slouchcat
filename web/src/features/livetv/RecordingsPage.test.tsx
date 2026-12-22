import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, session, type Routes } from '@/test/api';
import type { LiveRecordingList, LiveRecordingRule, LiveRecordingRuleList } from './queries';

// «Aufnahmen» (concept 32, 14.4), step B1 of package 6: the head with the way back, the four
// parts as tabs with the numbers of the server's lists, the part in the address, and the states
// loading, error with «Erneut versuchen», empty and «not allowed» (404).

const list = (total: number): LiveRecordingList => ({ items: [], total });

const rule = (id: string, title: string): LiveRecordingRule => ({
  id,
  channelId: 1,
  channelName: 'SRF 1',
  title,
  createdAt: '2026-12-19T18:00:00Z',
  canEdit: true,
  notRunHere: false,
  channelMissing: false,
  limitReached: false,
  resting: false,
  recordings: 0,
});

type ViewReply = () => Response | Promise<Response>;

/**
 * The API with `listLiveRecordings` answered by its `view` (the route table of mockApi matches
 * the path alone); returns the queries the page sent to that operation.
 */
function recordingsApi(views: Record<string, ViewReply>, routes: Routes = {}) {
  const sent: URLSearchParams[] = [];
  const { fetchMock } = mockApi({
    'GET /auth/session': () => json({ ...session, liveTv: true }),
    ...routes,
  });
  const fallback = fetchMock.getMockImplementation();
  fetchMock.mockImplementation(async (input: Request) => {
    const url = new URL(input.url);
    if (input.method === 'GET' && url.pathname === '/api/v1/live/recordings') {
      sent.push(url.searchParams);
      const reply = views[url.searchParams.get('view') ?? ''];
      return reply ? reply() : problem(404, 'not_found');
    }
    if (!fallback) throw new Error('mockApi has no implementation');
    return fallback(input);
  });
  return sent;
}

const rules = (items: LiveRecordingRule[]): Routes => ({
  'GET /live/recordings/rules': () => json({ items } satisfies LiveRecordingRuleList),
});

const tabs = () => screen.findByRole('group', { name: 'Bereiche der Aufnahmen' });

describe('the recordings page', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('shows the head with the way back to «Fernsehen» and the programme guide', async () => {
    recordingsApi(
      { library: () => json(list(0)), running: () => json(list(0)), upcoming: () => json(list(0)) },
      rules([]),
    );
    renderApp('/tv/recordings');
    expect(await screen.findByRole('heading', { level: 1, name: 'Aufnahmen' })).toBeVisible();
    expect(screen.getByText('Alle Aufnahmen deines Kontos')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Fernsehen' })).toHaveAttribute('href', '/tv');
    expect(screen.getByRole('link', { name: 'Programmführer' })).toHaveAttribute(
      'href',
      '/tv?view=guide',
    );
    await waitFor(() => expect(document.title).toContain('Aufnahmen'));
  });

  it('counts every part on its tab and keeps the chosen part in the address', async () => {
    recordingsApi(
      {
        library: () => json(list(12)),
        running: () => json(list(1)),
        upcoming: () => json(list(3)),
      },
      rules([rule('r1', 'Tatort'), rule('r2', 'Wilder')]),
    );
    const { router } = renderApp('/tv/recordings');
    const group = await tabs();
    await within(group).findByRole('button', { name: 'Fertig 12' });
    expect(
      within(group)
        .getAllByRole('button')
        .map((tab) => tab.textContent),
    ).toEqual(['Fertig 12', 'Läuft gerade 1', 'Geplant 3', 'Serienregeln 2']);
    expect(within(group).getByRole('button', { name: 'Fertig 12' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await userEvent.click(within(group).getByRole('button', { name: 'Geplant 3' }));
    await waitFor(() => expect(router.state.location.search).toEqual({ view: 'upcoming' }));
    expect(within(group).getByRole('button', { name: 'Geplant 3' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await userEvent.click(within(group).getByRole('button', { name: 'Fertig 12' }));
    await waitFor(() => expect(router.state.location.search).toEqual({}));
  });

  it('opens the part named in the address', async () => {
    recordingsApi(
      { library: () => json(list(2)), running: () => json(list(0)), upcoming: () => json(list(0)) },
      rules([]),
    );
    renderApp('/tv/recordings?view=rules');
    const group = await tabs();
    await waitFor(() =>
      expect(within(group).getByRole('button', { name: 'Serienregeln 0' })).toHaveAttribute(
        'aria-pressed',
        'true',
      ),
    );
    expect(await screen.findByText('Keine Serienregeln')).toBeVisible();
    expect(
      screen.getByText('Eine Serienregel entsteht im Programmführer mit «Serie aufnehmen».'),
    ).toBeVisible();
  });

  it('says in a sentence that a part is empty', async () => {
    recordingsApi(
      { library: () => json(list(0)), running: () => json(list(0)), upcoming: () => json(list(0)) },
      rules([]),
    );
    renderApp('/tv/recordings');
    expect(await screen.findByText('Noch keine Aufnahmen')).toBeVisible();
    expect(
      screen.getByText(
        'Aufnahmen programmierst du im Programmführer oder mit dem Knopf «Aufnehmen» in der Liste der Kanäle.',
      ),
    ).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Läuft gerade 0' }));
    expect(await screen.findByText('Keine laufenden Aufnahmen')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Geplant 0' }));
    expect(await screen.findByText('Keine geplanten Aufnahmen')).toBeVisible();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('reports a failed list with «Erneut versuchen», and the retry reads it again', async () => {
    let failing = true;
    recordingsApi(
      {
        library: () => (failing ? problem(500, 'internal') : json(list(4))),
        running: () => json(list(0)),
        upcoming: () => json(list(0)),
      },
      rules([]),
    );
    renderApp('/tv/recordings');
    const retry = await screen.findByRole('button', { name: 'Erneut versuchen' });
    expect(screen.getByRole('button', { name: 'Fertig' })).toBeVisible();
    failing = false;
    await userEvent.click(retry);
    expect(await screen.findByRole('button', { name: 'Fertig 4' })).toBeVisible();
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Erneut versuchen' })).toBeNull(),
    );
  });

  it('says that TV is not allowed when the server answers 404 (rule 12)', async () => {
    recordingsApi({});
    renderApp('/tv/recordings');
    expect(
      await screen.findByText('Fernsehen ist für dieses Profil nicht freigegeben.'),
    ).toBeVisible();
    expect(screen.queryByRole('group', { name: 'Bereiche der Aufnahmen' })).toBeNull();
  });

  it('narrows «Fertig» by the kind and the search of the address, and counts the whole part', async () => {
    const sent = recordingsApi(
      {
        library: () => json(list(0)),
        running: () => json(list(0)),
        upcoming: () => json(list(0)),
      },
      rules([]),
    );
    renderApp('/tv/recordings?media=movie&q=Tatort');
    expect(await screen.findByText('Keine Aufnahme passt zu dieser Auswahl.')).toBeVisible();
    const library = sent.filter((query) => query.get('view') === 'library');
    expect(library.map((query) => [query.get('media'), query.get('q')])).toEqual(
      expect.arrayContaining([
        [null, null],
        ['movie', 'Tatort'],
      ]),
    );
  });

  it('sends no search of one character', async () => {
    const sent = recordingsApi(
      { library: () => json(list(5)), running: () => json(list(0)), upcoming: () => json(list(0)) },
      rules([]),
    );
    renderApp('/tv/recordings?q=T');
    await screen.findByRole('button', { name: 'Fertig 5' });
    expect(sent.some((query) => query.has('q'))).toBe(false);
  });
});
