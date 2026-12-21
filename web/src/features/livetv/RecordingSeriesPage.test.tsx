import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { json, problem, renderApp } from '@/test/api';
import { at, channel, page, recording, recordingsApi, rule } from '@/test/recordings';
import type { LiveRecording } from './queries';

// The episodes of a series (concept 32, 14.4; package 6 step B5; `#web/serie`,
// `#web/serie-menue-folge`, `#web/folgenmenue`): head without actions on the whole series and
// without an age rating, the rule that records it, a line per episode, the menu «…» per episode
// whose actions act on that episode only (E-M6), and «Löschen» with its question.

const channels = [channel(1, 'Eins')];
const KEY = 'k-bergdoktor';

const episode = (id: string, number: number, patch: Partial<LiveRecording> = {}) =>
  recording(id, {
    kind: 'series',
    seriesKey: KEY,
    start: at(-2000 + number * 100),
    end: at(-1950 + number * 100),
    createdByProfile: 'Luca',
    programme: {
      title: 'Der Bergdoktor',
      subtitle: `Folge ${number}`,
      season: 1,
      episode: number,
      start: at(-2000 + number * 100),
      end: at(-1950 + number * 100),
    },
    metadata: {
      match: 'auto',
      media: 'show',
      tmdbId: 3,
      title: 'Der Bergdoktor',
      year: 2008,
      minAge: 12,
      overview: 'Ein Arzt in Tirol.',
      season: 1,
      episode: number,
      episodeTitle: `Folge ${number}`,
      images: [],
    },
    ...patch,
  });

const one = episode('e1', 1);
const two = episode('e2', 2, { state: 'incomplete', reason: 'source_failed' });
const three = episode('e3', 3, { canEdit: false });

function setup(items: LiveRecording[], routes: Parameters<typeof recordingsApi>[0]['routes'] = {}) {
  return recordingsApi({
    channels,
    views: {
      library: (url) => json(page(url.searchParams.get('series') === KEY ? items : [])),
    },
    rules: () =>
      json({
        items: [rule('s1', 'Der Bergdoktor', { seriesKey: KEY, createdByProfile: 'Luca' })],
      }),
    routes,
  });
}

describe('the episodes of a series', () => {
  it('plays an episode from its row and from its menu, also without the right to change it (B7)', async () => {
    setup([one, three]);
    const { router } = renderApp(`/tv/recordings/series/${KEY}`);
    // The episode without `canEdit` has no menu, but its «Abspielen».
    expect(await screen.findByRole('link', { name: 'Abspielen: E03 · Folge 3' })).toHaveAttribute(
      'href',
      '/tv/recordings/e3/play',
    );
    expect(screen.queryByRole('button', { name: 'Optionen: E03 · Folge 3' })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Optionen: E01 · Folge 1' }));
    const menu = await screen.findByRole('menu', { name: 'Optionen: E01 · Folge 1' });
    await userEvent.click(within(menu).getByRole('menuitem', { name: 'Abspielen' }));
    await waitFor(() => expect(router.state.location.pathname).toBe('/tv/recordings/e1/play'));
  });

  it('lists the episodes by season with a menu only where the server allows it (E-M6, E-M10)', async () => {
    setup([one, two, three]);
    renderApp(`/tv/recordings/series/${KEY}`);
    expect(await screen.findByRole('heading', { level: 1, name: 'Der Bergdoktor' })).toBeVisible();
    expect(screen.getByText(/^2008 · Eins · 3 Folgen · 3 GB · Originalqualität$/)).toBeVisible();
    expect(screen.getByText('Serienregel von Luca · nur Eins')).toBeVisible();
    // E-M10: no age rating; E-M6: nothing in the head acts on the whole series.
    expect(screen.queryByText('12')).toBeNull();
    expect(screen.queryByText(/FSK|ab 12|12\+/)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Löschen' })).toBeNull();

    const season = screen.getByRole('region', { name: 'Staffel 1' });
    const lines = within(season).getAllByRole('listitem');
    expect(lines).toHaveLength(3);
    expect(within(lines[0]!).getByRole('link', { name: /^E01 · Folge 1 / })).toHaveAttribute(
      'href',
      '/tv/recordings/e1',
    );
    expect(within(lines[0]!).getByText(/ · Erstellt von Luca$/)).toBeVisible();
    expect(within(lines[1]!).getByText('Unvollständig')).toBeVisible();
    expect(within(lines[1]!).getByText('Der Sender lieferte kein Bild.')).toBeVisible();
    expect(
      within(lines[0]!).getByRole('button', { name: 'Optionen: E01 · Folge 1' }),
    ).toBeVisible();
    expect(within(lines[2]!).queryByRole('button')).toBeNull();
  });

  it('deletes one episode from its menu after the question; the focus goes to the neighbour', async () => {
    const api = setup([one, two, three], {
      'DELETE /live/recordings/e1': () => new Response(null, { status: 204 }),
    });
    renderApp(`/tv/recordings/series/${KEY}`);
    const button = await screen.findByRole('button', { name: 'Optionen: E01 · Folge 1' });
    await userEvent.click(button);
    const menu = await screen.findByRole('menu', { name: 'Optionen: E01 · Folge 1' });
    expect(menu).toHaveAccessibleDescription('E01 · Folge 1 Gilt nur für diese Folge');
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((item) => item.textContent),
    ).toEqual([
      'Abspielen',
      expect.stringMatching(/^Zuordnung korrigieren/),
      expect.stringMatching(/^Löschen/),
    ]);
    await userEvent.click(within(menu).getByRole('menuitem', { name: /Löschen/ }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Aufnahme löschen?' });
    expect(within(dialog).getByText(/Die übrigen Folgen der Serie bleiben\.$/)).toBeVisible();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Endgültig löschen' }));
    expect(await screen.findByText('Aufnahme gelöscht.')).toBeVisible();
    expect(api.calls.filter((call) => call.method === 'DELETE')).toHaveLength(1);
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Optionen: E02 · Folge 2' })).toHaveFocus(),
    );
  });

  it('says that the other mode deletes nothing (409 sandbox)', async () => {
    setup([one], { 'DELETE /live/recordings/e1': () => problem(409, 'sandbox') });
    renderApp(`/tv/recordings/series/${KEY}`);
    await userEvent.click(await screen.findByRole('button', { name: 'Optionen: E01 · Folge 1' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: /Löschen/ }));
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: 'Endgültig löschen',
      }),
    );
    expect(
      await screen.findByText('Im Testbetrieb werden keine Aufnahmen gelöscht.'),
    ).toBeVisible();
  });

  it('says «Aufnahme gelöscht.» with the way back when the last episode went (W-2)', async () => {
    let items = [one];
    const api = recordingsApi({
      channels,
      views: { library: () => json(page(items)) },
      rules: () => json({ items: [] }),
      routes: {
        'DELETE /live/recordings/e1': () => {
          items = [];
          return new Response(null, { status: 204 });
        },
      },
    });
    const { router } = renderApp(`/tv/recordings/series/${KEY}`);
    await userEvent.click(await screen.findByRole('button', { name: 'Optionen: E01 · Folge 1' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: /Löschen/ }));
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: 'Endgültig löschen',
      }),
    );
    // The message stays in its polite region, the focus waits on the fixed way back.
    const status = await screen.findByRole('status');
    expect(within(status).getByText('Aufnahme gelöscht.')).toBeVisible();
    const back = screen.getByRole('link', { name: 'Zu den Aufnahmen' });
    await waitFor(() => expect(back).toHaveFocus());
    expect(screen.queryByText('Diese Serie gibt es nicht oder nicht mehr.')).toBeNull();
    expect(api.calls.filter((call) => call.method === 'DELETE')).toHaveLength(1);
    // The way back takes the place of the page: Back does not return to what is gone.
    await userEvent.click(back);
    await waitFor(() => expect(router.state.location.pathname).toBe('/tv/recordings'));
    router.history.back();
    await waitFor(() =>
      expect(router.state.location.pathname).not.toBe(`/tv/recordings/series/${KEY}`),
    );
  });

  it('says that the episode moved when a correction took the last one to another series (W-2)', async () => {
    let items = [one];
    recordingsApi({
      channels,
      views: { library: () => json(page(items)) },
      rules: () => json({ items: [] }),
      routes: {
        'POST /live/recordings/e1/match/search': () =>
          json({ items: [{ media: 'show', tmdbId: 99, title: 'Die Bergretter', year: 2009 }] }),
        'PUT /live/recordings/e1/match': () => {
          items = [];
          return new Response(null, { status: 204 });
        },
      },
    });
    renderApp(`/tv/recordings/series/${KEY}`);
    await userEvent.click(await screen.findByRole('button', { name: 'Optionen: E01 · Folge 1' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: /Zuordnung korrigieren/ }));
    const dialog = await screen.findByRole('dialog', { name: 'Metadaten korrigieren' });
    await userEvent.click(await within(dialog).findByRole('radio', { name: /^Die Bergretter/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(
      await screen.findByText(
        'Zuordnung gespeichert. Die Folge gehört jetzt nicht mehr zu dieser Serie.',
      ),
    ).toBeVisible();
    await waitFor(() =>
      expect(screen.getByRole('link', { name: 'Zu den Aufnahmen' })).toHaveFocus(),
    );
    expect(screen.queryByText('Diese Serie gibt es nicht oder nicht mehr.')).toBeNull();
  });

  it('says «not there» without head and retry when the list answers 404 (W-3)', async () => {
    recordingsApi({
      channels,
      views: { library: () => problem(404, 'not_found') },
      rules: () => problem(404, 'not_found'),
    });
    renderApp(`/tv/recordings/series/${KEY}`);
    expect(await screen.findByText('Diese Serie gibt es nicht oder nicht mehr.')).toBeVisible();
    expect(screen.queryByRole('heading', { level: 1 })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Erneut versuchen' })).toBeNull();
  });

  it('waits for the rules before an empty list says anything (hint 13)', async () => {
    const api = recordingsApi({
      channels,
      views: { library: () => json(page([])) },
      rules: () => new Promise<Response>(() => undefined),
    });
    renderApp('/tv/recordings/series/unknown');
    // The list has answered (empty); the rules have not.
    await waitFor(() =>
      expect(
        api.fetchMock.mock.calls.some(([request]) =>
          new URL(request.url).pathname.endsWith('/live/recordings'),
        ),
      ).toBe(true),
    );
    await new Promise((resolve) => setTimeout(resolve, 100));
    expect(document.querySelector('main[aria-busy="true"]')).not.toBeNull();
    expect(screen.queryByText('Von dieser Serie ist keine Folge fertig aufgenommen.')).toBeNull();
    expect(screen.queryByRole('heading', { level: 1 })).toBeNull();
  });

  it('groups by season even where the order puts an episode elsewhere, and names an episode without title «E05» (hints 5, 8)', async () => {
    const otherSeason = episode('s2e1', 1, {
      metadata: { ...one.metadata!, season: 2, episode: 1, episodeTitle: 'Neu' },
    });
    const bare = episode('e5', 5, {
      programme: undefined,
      metadata: { ...one.metadata!, episode: 5, episodeTitle: undefined },
    });
    setup([one, otherSeason, bare]);
    renderApp(`/tv/recordings/series/${KEY}`);
    const first = await screen.findByRole('region', { name: 'Staffel 1' });
    expect(within(first).getAllByRole('listitem')).toHaveLength(2);
    expect(screen.getAllByRole('region', { name: 'Staffel 1' })).toHaveLength(1);
    expect(screen.getByRole('region', { name: 'Staffel 2' })).toBeVisible();
    expect(within(first).getByRole('link', { name: /^E05 Eins · / })).toBeVisible();
  });

  it('names the play button of a line by what it does, and its menu button opens a menu (H-2, hint 7)', async () => {
    const running = episode('r1', 4, { state: 'recording' });
    const begun = episode('b1', 2, {
      progress: {
        positionMs: 60_000,
        durationMs: 3_000_000,
        percent: 2,
        completed: false,
        updatedAt: at(-30),
      },
    });
    setup([begun, running]);
    renderApp(`/tv/recordings/series/${KEY}`);
    expect(
      await screen.findByRole('link', { name: 'Von Beginn ansehen: E04 · Folge 4' }),
    ).toHaveAttribute('href', '/tv/recordings/r1/play?at=0');
    expect(screen.getByRole('link', { name: 'Fortsetzen: E02 · Folge 2' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'Optionen: E02 · Folge 2' })).toHaveAttribute(
      'aria-haspopup',
      'menu',
    );
  });

  it('offers «Fortsetzen: E02» in the head for the first begun episode, else the first unseen (W-2)', async () => {
    const seen = episode('e1', 1, {
      progress: {
        positionMs: 3_000_000,
        durationMs: 3_000_000,
        percent: 100,
        completed: true,
        updatedAt: at(-60),
      },
    });
    const begun = episode('e2', 2, {
      progress: {
        positionMs: 60_000,
        durationMs: 3_000_000,
        percent: 2,
        completed: false,
        updatedAt: at(-30),
      },
    });
    setup([seen, begun, episode('e3', 3)]);
    renderApp(`/tv/recordings/series/${KEY}`);
    expect(await screen.findByRole('link', { name: 'Fortsetzen: E02' })).toHaveAttribute(
      'href',
      '/tv/recordings/e2/play',
    );
  });

  it('plays the first unseen episode from the head, and has no button with nothing to play (W-2)', async () => {
    const seen = episode('e1', 1, {
      progress: {
        positionMs: 3_000_000,
        durationMs: 3_000_000,
        percent: 100,
        completed: true,
        updatedAt: at(-60),
      },
    });
    setup([seen, episode('e3', 3), episode('e2', 2, { fileMissing: true })]);
    const { unmount } = renderApp(`/tv/recordings/series/${KEY}`);
    expect(await screen.findByRole('link', { name: 'Abspielen: E03' })).toHaveAttribute(
      'href',
      '/tv/recordings/e3/play',
    );
    unmount();
    setup([episode('e2', 2, { fileMissing: true }), episode('e4', 4, { state: 'failed' })]);
    renderApp(`/tv/recordings/series/${KEY}`);
    await screen.findByRole('heading', { level: 1, name: 'Der Bergdoktor' });
    expect(screen.queryByRole('link', { name: /^(Abspielen|Fortsetzen): / })).toBeNull();
  });

  it('names season and episode in the head when the series has more than one season', async () => {
    const seen = episode('e1', 1, {
      progress: {
        positionMs: 3_000_000,
        durationMs: 3_000_000,
        percent: 100,
        completed: true,
        updatedAt: at(-60),
      },
    });
    const second = episode('s2e3', 3);
    const inSeasonTwo: LiveRecording = {
      ...second,
      programme: { ...second.programme!, season: 2 },
      metadata: { ...second.metadata!, season: 2 },
    };
    setup([seen, inSeasonTwo]);
    renderApp(`/tv/recordings/series/${KEY}`);
    expect(await screen.findByRole('link', { name: 'Abspielen: S02E03' })).toHaveAttribute(
      'href',
      '/tv/recordings/s2e3/play',
    );
  });

  it('shows an episode that records now in its season, and ends it from its menu (W-3)', async () => {
    const now = episode('r4', 4, { state: 'recording', start: at(-20), end: at(40) });
    const other = recording('x1', { state: 'recording', seriesKey: 'k-other' });
    const api = recordingsApi({
      channels,
      views: {
        library: (url) => json(page(url.searchParams.get('series') === KEY ? [one] : [])),
        running: () => json(page([now, other])),
      },
      rules: () => json({ items: [rule('s1', 'Der Bergdoktor', { seriesKey: KEY })] }),
      routes: { 'POST /live/recordings/r4/stop': () => new Response(null, { status: 204 }) },
    });
    renderApp(`/tv/recordings/series/${KEY}`);
    const season = await screen.findByRole('region', { name: 'Staffel 1' });
    const lines = within(season).getAllByRole('listitem');
    // In its place after E01, the one of the other series not at all.
    expect(lines).toHaveLength(2);
    expect(within(lines[1]!).getByText('Aufnahme läuft')).toBeVisible();
    expect(
      within(lines[1]!).getByRole('link', { name: 'Von Beginn ansehen: E04 · Folge 4' }),
    ).toHaveAttribute('href', '/tv/recordings/r4/play?at=0');
    await userEvent.click(
      within(lines[1]!).getByRole('button', { name: 'Optionen: E04 · Folge 4' }),
    );
    const menu = await screen.findByRole('menu', { name: 'Optionen: E04 · Folge 4' });
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((item) => item.textContent),
    ).toEqual(['Von Beginn ansehen', 'Aufnahme beenden']);
    await userEvent.click(within(menu).getByRole('menuitem', { name: 'Aufnahme beenden' }));
    const ask = await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' });
    await userEvent.click(within(ask).getByRole('button', { name: 'Beenden' }));
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    expect(
      api.fetchMock.mock.calls.some(
        ([request]) => new URL(request.url).pathname === '/api/v1/live/recordings/r4/stop',
      ),
    ).toBe(true);
  });

  it('counts the episodes that record now, also from a later page of `running` (H-g)', async () => {
    const now = episode('r4', 4, { state: 'recording', start: at(-20), end: at(40) });
    const later = episode('r5', 5, { state: 'recording', start: at(-10), end: at(50) });
    const other = recording('x1', { state: 'recording', seriesKey: 'k-other' });
    recordingsApi({
      channels,
      views: {
        library: (url) => json(page(url.searchParams.get('series') === KEY ? [one] : [])),
        running: (url) =>
          url.searchParams.get('cursor') === 'p2'
            ? json({ items: [later], total: 3 })
            : json({ items: [other, now], total: 3, nextCursor: 'p2' }),
      },
      rules: () => json({ items: [rule('s1', 'Der Bergdoktor', { seriesKey: KEY })] }),
    });
    renderApp(`/tv/recordings/series/${KEY}`);
    const season = await screen.findByRole('region', { name: 'Staffel 1' });
    await waitFor(() => expect(within(season).getAllByRole('listitem')).toHaveLength(3));
    expect(screen.getByText(/ · 3 Folgen · /)).toBeVisible();
  });

  it('reads `running` again at the planned end and keeps the episode until the list has it (H-g)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const now = episode('r4', 4, { state: 'recording', start: at(-20), end: at(1) });
      const done = { ...now, state: 'completed' as const };
      let ended = false;
      // The list of the series answers late after the end: `running` is read before it.
      let answerList: (() => void) | undefined;
      let runningReads = 0;
      recordingsApi({
        channels,
        views: {
          library: async (url) => {
            if (url.searchParams.get('series') !== KEY) return json(page([]));
            if (!ended) return json(page([one]));
            await new Promise<void>((resolve) => {
              answerList = resolve;
            });
            return json(page([one, done]));
          },
          running: () => {
            runningReads += 1;
            return json(page(ended ? [] : [now]));
          },
        },
        rules: () => json({ items: [rule('s1', 'Der Bergdoktor', { seriesKey: KEY })] }),
      });
      renderApp(`/tv/recordings/series/${KEY}`);
      const season = await screen.findByRole('region', { name: 'Staffel 1' });
      await waitFor(() => expect(within(season).getAllByRole('listitem')).toHaveLength(2));
      const reads = runningReads;
      // The planned end passes: `running` is read again by itself and no longer has it.
      ended = true;
      await act(() => vi.advanceTimersByTimeAsync(2 * 60_000));
      await waitFor(() => expect(runningReads).toBeGreaterThan(reads));
      await waitFor(() => expect(answerList).toBeDefined());
      // Until the list answers, the episode stays on the page.
      expect(within(season).getAllByRole('listitem')).toHaveLength(2);
      act(() => answerList?.());
      await waitFor(() => expect(within(season).getByText('Abgeschlossen')).toBeVisible());
      expect(within(season).getAllByRole('listitem')).toHaveLength(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it('reads the list again when an episode left `running` after the list answered (W-2 of the final review)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const now = episode('r4', 4, { state: 'recording', start: at(-20), end: at(1) });
      const done = { ...now, state: 'completed' as const };
      let ended = false;
      let listReadsAfterEnd = 0;
      let answerRunning: (() => void) | undefined;
      recordingsApi({
        channels,
        views: {
          // After the end the list answers at once, first still without the episode (the server
          // had not moved it yet), later with it.
          library: (url) => {
            if (url.searchParams.get('series') !== KEY) return json(page([]));
            if (!ended) return json(page([one]));
            listReadsAfterEnd += 1;
            return json(page(listReadsAfterEnd === 1 ? [one] : [one, done]));
          },
          // `running` answers after the list, already without the episode.
          running: async () => {
            if (!ended) return json(page([now]));
            await new Promise<void>((resolve) => {
              answerRunning = resolve;
            });
            return json(page([]));
          },
        },
        rules: () => json({ items: [rule('s1', 'Der Bergdoktor', { seriesKey: KEY })] }),
      });
      renderApp(`/tv/recordings/series/${KEY}`);
      const season = await screen.findByRole('region', { name: 'Staffel 1' });
      await waitFor(() => expect(within(season).getAllByRole('listitem')).toHaveLength(2));
      ended = true;
      await act(() => vi.advanceTimersByTimeAsync(2 * 60_000));
      await waitFor(() => expect(answerRunning).toBeDefined());
      await waitFor(() => expect(listReadsAfterEnd).toBe(1));
      act(() => answerRunning?.());
      // The held episode does not stay «läuft»: the list is read again and has it as ended.
      const fourth = () =>
        within(season)
          .getAllByRole('listitem')
          .find((item) => item.textContent?.includes('E04'));
      await waitFor(() => expect(fourth()).toHaveTextContent('Abgeschlossen'));
      expect(fourth()).not.toHaveTextContent('Aufnahme läuft');
      expect(within(season).getAllByRole('listitem')).toHaveLength(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it('reads the list anew when a reading from before the end is still on its way (N-4)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const now = episode('r4', 4, { state: 'recording', start: at(-20), end: at(1) });
      const done = { ...now, state: 'completed' as const };
      let ended = false;
      let listReadsAfterEnd = 0;
      let answerRunning: (() => void) | undefined;
      recordingsApi({
        channels,
        views: {
          // The first reading after the end hangs (it started before the server moved the
          // episode); a new one has the episode as ended.
          library: async (url) => {
            if (url.searchParams.get('series') !== KEY) return json(page([]));
            if (!ended) return json(page([one]));
            listReadsAfterEnd += 1;
            if (listReadsAfterEnd === 1) {
              await new Promise<void>(() => undefined);
            }
            return json(page([one, done]));
          },
          running: async () => {
            if (!ended) return json(page([now]));
            await new Promise<void>((resolve) => {
              answerRunning = resolve;
            });
            return json(page([]));
          },
        },
        rules: () => json({ items: [rule('s1', 'Der Bergdoktor', { seriesKey: KEY })] }),
      });
      renderApp(`/tv/recordings/series/${KEY}`);
      const season = await screen.findByRole('region', { name: 'Staffel 1' });
      await waitFor(() => expect(within(season).getAllByRole('listitem')).toHaveLength(2));
      ended = true;
      await act(() => vi.advanceTimersByTimeAsync(2 * 60_000));
      await waitFor(() => expect(answerRunning).toBeDefined());
      await waitFor(() => expect(listReadsAfterEnd).toBe(1));
      act(() => answerRunning?.());
      const fourth = () =>
        within(season)
          .getAllByRole('listitem')
          .find((item) => item.textContent?.includes('E04'));
      await waitFor(() => expect(fourth()).toHaveTextContent('Abgeschlossen'));
      expect(listReadsAfterEnd).toBe(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it('drops a held episode after a while when the list cannot be read again (W-2 of the final review)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const now = episode('r4', 4, { state: 'recording', start: at(-20), end: at(1) });
      let ended = false;
      let listReadsAfterEnd = 0;
      let answerRunning: (() => void) | undefined;
      recordingsApi({
        channels,
        views: {
          library: (url) => {
            if (url.searchParams.get('series') !== KEY) return json(page([]));
            if (!ended) return json(page([one]));
            listReadsAfterEnd += 1;
            return listReadsAfterEnd === 1 ? json(page([one])) : problem(500, 'internal_error');
          },
          running: async () => {
            if (!ended) return json(page([now]));
            await new Promise<void>((resolve) => {
              answerRunning = resolve;
            });
            return json(page([]));
          },
        },
        rules: () => json({ items: [rule('s1', 'Der Bergdoktor', { seriesKey: KEY })] }),
      });
      renderApp(`/tv/recordings/series/${KEY}`);
      const season = await screen.findByRole('region', { name: 'Staffel 1' });
      await waitFor(() => expect(within(season).getAllByRole('listitem')).toHaveLength(2));
      ended = true;
      await act(() => vi.advanceTimersByTimeAsync(2 * 60_000));
      await waitFor(() => expect(answerRunning).toBeDefined());
      await waitFor(() => expect(listReadsAfterEnd).toBe(1));
      act(() => answerRunning?.());
      // Still there for a while, gone after the hold of two minutes.
      await act(() => vi.advanceTimersByTimeAsync(60_000));
      expect(within(season).getAllByRole('listitem')).toHaveLength(2);
      await act(() => vi.advanceTimersByTimeAsync(2 * 60_000));
      await waitFor(() => expect(within(season).getAllByRole('listitem')).toHaveLength(1));
      expect(within(season).queryByText('Aufnahme läuft')).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it('keeps the focus on the episode after «Aufnahme beenden» while the lists are read anew (H-g)', async () => {
    const now = episode('r4', 4, { state: 'recording', start: at(-20), end: at(40) });
    const cancelled = { ...now, state: 'cancelled' as const };
    let stopped = false;
    let answerList: (() => void) | undefined;
    recordingsApi({
      channels,
      views: {
        // After the stop `running` no longer has it; the list has it, but answers late.
        library: async (url) => {
          if (url.searchParams.get('series') !== KEY) return json(page([]));
          if (!stopped) return json(page([one]));
          await new Promise<void>((resolve) => {
            answerList = resolve;
          });
          return json(page([one, cancelled]));
        },
        running: () => json(page(stopped ? [] : [now])),
      },
      rules: () => json({ items: [rule('s1', 'Der Bergdoktor', { seriesKey: KEY })] }),
      routes: {
        'POST /live/recordings/r4/stop': () => {
          stopped = true;
          return new Response(null, { status: 204 });
        },
      },
    });
    renderApp(`/tv/recordings/series/${KEY}`);
    const menuButton = await screen.findByRole('button', { name: 'Optionen: E04 · Folge 4' });
    await userEvent.click(menuButton);
    const menu = await screen.findByRole('menu', { name: 'Optionen: E04 · Folge 4' });
    await userEvent.click(within(menu).getByRole('menuitem', { name: 'Aufnahme beenden' }));
    const ask = await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' });
    await userEvent.click(within(ask).getByRole('button', { name: 'Beenden' }));
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    await waitFor(() => expect(answerList).toBeDefined());
    // While the list is read anew the episode and its «…» stay, with the focus.
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Optionen: E04 · Folge 4' })).toHaveFocus(),
    );
    act(() => answerList?.());
    await waitFor(() => expect(screen.getByText('Abgebrochen')).toBeVisible());
    expect(screen.getByRole('button', { name: 'Optionen: E04 · Folge 4' })).toHaveFocus();
  });

  it('makes the title and lines of an episode one link, without an empty frame, and names missing minutes (H-1, H-2)', async () => {
    setup([episode('e1', 1, { state: 'incomplete', missingSeconds: 5 * 60 })]);
    const { container } = renderApp(`/tv/recordings/series/${KEY}`);
    // One link named by all it shows: title, channel, length, date, creator, state and notes.
    const link = await screen.findByRole('link', {
      name: /^E01 · Folge 1 Eins · .*Erstellt von Luca.*Unvollständig.*5 Minuten fehlen$/,
    });
    expect(within(link).getByText('5 Minuten fehlen')).toBeVisible();
    // Without a still there is no empty frame with a TV mark.
    expect(container.querySelector('[class*="episodeStill"]')).toBeNull();
  });

  it('says that a series it sees nothing of is not there', async () => {
    recordingsApi({ channels });
    renderApp('/tv/recordings/series/unknown');
    expect(await screen.findByText('Diese Serie gibt es nicht oder nicht mehr.')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Zu den Aufnahmen' })).toHaveAttribute(
      'href',
      '/tv/recordings',
    );
  });
});
