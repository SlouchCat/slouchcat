import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, problem, renderApp } from '@/test/api';
import { at, channel, page, recording, recordingsApi, rule, storageOf } from '@/test/recordings';

// «Aufnahmen» with its content (concept 32, 14.4; package 6 step B4; `#web/aufnahmen-fertig`,
// `-laeuft`, `-geplant`, `-serienregeln`, `-zustaende`, `#web/reiter`, `#web/loeschen-testbetrieb`):
// path and storage in the head, filters and search only in «Fertig», the grid of cards, running
// cards with «Beenden», planned rows with the menu «…» and «Geplante Aufnahme», rules with
// «Serienregel löschen», the lists page by page, and the sentences of the server's answers.

const channels = [channel(1, 'Eins'), channel(2, 'Zwei')];

const done = recording('d1', {
  programme: { title: 'Krimi', start: at(-200), end: at(-110) },
});
const cut = recording('d2', {
  state: 'incomplete',
  reason: 'source_failed',
  programme: { title: 'Doku', start: at(-300), end: at(-240) },
});
const planned = recording('p1', {
  state: 'planned',
  kind: 'series',
  createdByProfile: 'Luca',
  programme: { title: 'Bergdoktor', start: at(60), end: at(110) },
  start: at(60),
  end: at(110),
  windowStart: at(55),
  windowEnd: at(115),
});
const waiting = recording('w1', {
  state: 'waiting',
  waitReason: 'no_slot',
  canEdit: false,
  programme: { title: 'Quiz', start: at(-2), end: at(40) },
  start: at(-2),
  end: at(40),
  windowStart: at(-7),
  windowEnd: at(45),
});
const runningOne = recording('r1', {
  state: 'recording',
  kind: 'instant',
  programme: { title: 'Nachrichten', start: at(-10), end: at(20) },
  start: at(-10),
  end: at(20),
  windowStart: at(-10),
  windowEnd: at(25),
  startedAt: at(-10),
});

/** The queries the page sent for the list «Fertig». */
const libraryRequests = () =>
  vi
    .mocked(fetch)
    .mock.calls.map(([input]) => new URL((input as Request).url))
    .filter(
      (url) =>
        url.pathname === '/api/v1/live/recordings' && url.searchParams.get('view') === 'library',
    )
    .map((url) => url.searchParams);

function setup(routes: Parameters<typeof recordingsApi>[0]['routes'] = {}) {
  return recordingsApi({
    channels,
    storage: () => json(storageOf()),
    views: {
      library: () => json(page([done, cut])),
      running: () => json(page([runningOne])),
      upcoming: () => json(page([planned, waiting])),
    },
    rules: () =>
      json({
        items: [
          rule('s1', 'Bergdoktor', { createdByProfile: 'Luca', recordings: 3 }),
          rule('s2', 'Tatort', { canEdit: false, resting: true }),
        ],
      }),
    routes,
  });
}

describe('the recordings page with its content', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('shows the path «Fernsehen › Aufnahmen» and the storage in the head (H7)', async () => {
    setup();
    renderApp('/tv/recordings');
    const path = await screen.findByRole('navigation', { name: 'Pfad' });
    expect(within(path).getByRole('link', { name: 'Fernsehen' })).toHaveAttribute('href', '/tv');
    expect(within(path).getByText('Aufnahmen')).toHaveAttribute('aria-current', 'page');
    expect(await screen.findByRole('meter', { name: 'Speicher des Kontos' })).toBeVisible();
  });

  it('leads from the card of a series group to the page of the series (hint 4)', async () => {
    recordingsApi({
      channels,
      storage: () => json(storageOf()),
      views: {
        library: () => json(page([{ ...done, kind: 'series', seriesKey: 'k-berg', episodes: 3 }])),
        running: () => json(page([])),
        upcoming: () => json(page([])),
      },
      rules: () => json({ items: [] }),
    });
    renderApp('/tv/recordings');
    const card = await screen.findByRole('link', { name: /3 Folgen/ });
    expect(card).toHaveAttribute('href', '/tv/recordings/series/k-berg');
  });

  it('lists «Fertig» as cards with the state word and the reason, filters and search only there', async () => {
    setup();
    renderApp('/tv/recordings');
    const card = await screen.findByRole('link', { name: /^Doku, / });
    expect(within(card).getByText('Unvollständig')).toBeVisible();
    expect(screen.getByRole('link', { name: /^Krimi, / })).toBeVisible();
    const filters = screen.getByRole('region', { name: 'Filter der Aufnahmen' });
    expect(
      within(filters)
        .getAllByRole('button')
        .map((button) => button.textContent),
    ).toEqual(['Alle', 'Filme', 'Serien', 'Sendungen']);
    expect(within(filters).getByRole('searchbox', { name: 'Aufnahmen suchen' })).toBeVisible();
    // The whole card is one link to the page of its recording (B5), named by title, state and
    // date; the reason is its description.
    expect(card).toHaveAttribute('href', '/tv/recordings/d2');
    expect(card).toHaveAccessibleName(/^Doku, Unvollständig, Eins · /);
    expect(card).toHaveAccessibleDescription('Der Sender lieferte kein Bild.');

    await userEvent.click(screen.getByRole('button', { name: /^Läuft gerade/ }));
    expect(await screen.findByRole('article', { name: 'Nachrichten' })).toBeVisible();
    expect(screen.queryByRole('region', { name: 'Filter der Aufnahmen' })).toBeNull();
  });

  it('leads from running, planned and rule rows to the pages of recording and series (B5)', async () => {
    recordingsApi({
      channels,
      views: {
        running: () => json(page([runningOne])),
        upcoming: () => json(page([planned])),
      },
      rules: () => json({ items: [rule('s1', 'Bergdoktor', { seriesKey: 'k1' })] }),
    });
    renderApp('/tv/recordings?view=running');
    expect(await screen.findByRole('link', { name: 'Nachrichten' })).toHaveAttribute(
      'href',
      '/tv/recordings/r1',
    );
    await userEvent.click(screen.getByRole('button', { name: /^Geplant/ }));
    // A planned row keeps one stop, its menu «…»; «Geplante Aufnahme» leads on.
    await userEvent.click(await screen.findByRole('button', { name: 'Optionen: Bergdoktor' }));
    const dialog = await screen.findByRole('dialog', { name: 'Geplante Aufnahme' });
    expect(within(dialog).getByRole('link', { name: 'Aufnahme öffnen' })).toHaveAttribute(
      'href',
      '/tv/recordings/p1',
    );
    await userEvent.keyboard('{Escape}');
    await userEvent.click(screen.getByRole('button', { name: /^Serienregeln/ }));
    expect(await screen.findByRole('link', { name: 'Bergdoktor' })).toHaveAttribute(
      'href',
      '/tv/recordings/series/k1',
    );
  });

  it('puts the kind and the search into the address, the search after a moment', async () => {
    setup();
    const { router } = renderApp('/tv/recordings');
    await screen.findByRole('link', { name: /^Krimi, / });
    await userEvent.click(screen.getByRole('button', { name: 'Filme' }));
    await waitFor(() => expect(router.state.location.search).toEqual({ media: 'movie' }));
    await userEvent.type(screen.getByRole('searchbox', { name: 'Aufnahmen suchen' }), 'Kr');
    await waitFor(() => expect(router.state.location.search).toEqual({ media: 'movie', q: 'Kr' }));
  });

  it('lists the planned with the waiting first; «…» opens «Wartende Aufnahme» without the right', async () => {
    setup();
    renderApp('/tv/recordings?view=upcoming');
    const menus = await screen.findAllByRole('button', { name: /^Optionen: / });
    expect(menus.map((button) => button.getAttribute('aria-label'))).toEqual([
      'Optionen: Quiz',
      'Optionen: Bergdoktor',
    ]);
    await userEvent.click(menus[0]!);
    const dialog = await screen.findByRole('dialog', { name: 'Wartende Aufnahme' });
    expect(within(dialog).getByText('Wartet auf einen freien Platz beim Anbieter.')).toBeVisible();
    expect(
      within(dialog).getByText('Nur der Ersteller und das Hauptprofil dürfen die Planung ändern.'),
    ).toBeVisible();
    expect(within(dialog).queryByRole('button', { name: 'Planung entfernen' })).toBeNull();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Schliessen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    await waitFor(() => expect(menus[0]).toHaveFocus());
  });

  it('removes a planned episode without a question: one call, the message, the focus on the neighbour', async () => {
    const { calls } = setup({
      'POST /live/recordings/p1/stop': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv/recordings?view=upcoming');
    await userEvent.click(await screen.findByRole('button', { name: 'Optionen: Bergdoktor' }));
    const dialog = await screen.findByRole('dialog', { name: 'Geplante Aufnahme' });
    expect(within(dialog).getByText('Luca')).toBeVisible();
    expect(within(dialog).getByText('Serienaufnahme')).toBeVisible();
    expect(
      within(dialog).getByText(
        'Sagst du diese Folge ab, plant die Serienregel sie nicht neu. Die Regel selbst bleibt.',
      ),
    ).toBeVisible();
    await userEvent.dblClick(within(dialog).getByRole('button', { name: 'Planung entfernen' }));
    expect(
      await screen.findByText('Planung entfernt. Die Serienregel plant diese Folge nicht neu.'),
    ).toBeVisible();
    expect(calls.filter((call) => call.method === 'POST').map((call) => call.path)).toEqual([
      '/live/recordings/p1/stop',
    ]);
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Optionen: Quiz' })).toHaveFocus(),
    );
  });

  it('says a refusal of the other mode at once in a sentence (409 sandbox)', async () => {
    setup({ 'POST /live/recordings/p1/stop': () => problem(409, 'sandbox') });
    renderApp('/tv/recordings?view=upcoming');
    await userEvent.click(await screen.findByRole('button', { name: 'Optionen: Bergdoktor' }));
    const dialog = await screen.findByRole('dialog', { name: 'Geplante Aufnahme' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Planung entfernen' }));
    const alert = await screen.findByText(
      'Diese Aufnahme stammt aus dem anderen Betrieb. Dieser Server ändert sie nicht.',
    );
    expect(alert.closest('[aria-live="assertive"]')).not.toBeNull();
  });

  it('lists the rules with their state, «Erstellt von» and delete only with the right', async () => {
    const { calls } = setup({
      'DELETE /live/recordings/rules/s1': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv/recordings?view=rules');
    expect(await screen.findByText('Erstellt von Luca')).toBeVisible();
    expect(screen.getByText('Ruht')).toBeVisible();
    expect(screen.getAllByText('Eins · Jede Folge einmal · Nur dieser Sender')).toHaveLength(2);
    expect(screen.queryByRole('button', { name: 'Serienregel löschen: Tatort' })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Serienregel löschen: Bergdoktor' }));
    const ask = await screen.findByRole('alertdialog', { name: 'Serienregel löschen?' });
    expect(ask).toHaveTextContent(
      'Die geplanten Folgen von «Bergdoktor» fallen weg. Laufende und vorhandene Aufnahmen bleiben.',
    );
    expect(within(ask).getByRole('button', { name: 'Abbrechen' })).toHaveFocus();
    await userEvent.click(within(ask).getByRole('button', { name: 'Löschen' }));
    expect(await screen.findByText('Serienregel gelöscht.')).toBeVisible();
    expect(calls.filter((call) => call.method === 'DELETE').map((call) => call.path)).toEqual([
      '/live/recordings/rules/s1',
    ]);
  });

  it('stops a running recording after the question', async () => {
    const { calls } = setup({
      'POST /live/recordings/r1/stop': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv/recordings?view=running');
    await userEvent.click(await screen.findByRole('button', { name: 'Beenden: Nachrichten' }));
    const ask = await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' });
    await userEvent.click(within(ask).getByRole('button', { name: 'Beenden' }));
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1);
  });

  it('reads the next page of «Fertig» by its cursor once the end of the grid comes near', async () => {
    // The end of the list is in view at once (concept 18 C-3: no «Mehr laden»).
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        constructor(private readonly callback: IntersectionObserverCallback) {}
        observe() {
          this.callback([{ isIntersecting: true } as IntersectionObserverEntry], this as never);
        }
        disconnect() {}
      },
    );
    const pages: string[] = [];
    recordingsApi({
      channels,
      views: {
        library: () => json(page([])),
        running: () => json(page([])),
        upcoming: () => json(page([])),
      },
      routes: {},
    });
    // The cursor: the first page names the next, the second ends the list.
    const fetchMock = vi.mocked(fetch);
    const fallback = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input) => {
      if (!(input instanceof Request)) throw new Error('expected a Request');
      const url = new URL(input.url);
      if (
        url.pathname === '/api/v1/live/recordings' &&
        url.searchParams.get('view') === 'library'
      ) {
        const cursor = url.searchParams.get('cursor');
        pages.push(cursor ?? '');
        return cursor
          ? json({ items: [cut], total: 2 })
          : json({ items: [done], total: 2, nextCursor: 'c2' });
      }
      return fallback!(input);
    });
    renderApp('/tv/recordings');
    expect(await screen.findByRole('link', { name: /^Doku, / })).toBeVisible();
    expect(screen.getByRole('link', { name: /^Krimi, / })).toBeVisible();
    expect(pages).toEqual(['', 'c2']);
  });
  it('opens «Geplante Aufnahme» from the menu «…» of a planned row in the area of «Fernsehen»', async () => {
    const { calls } = setup({
      'POST /live/recordings/p1/stop': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv');
    const area = await screen.findByRole('complementary', { name: 'Aufnahmen' });
    await userEvent.click(
      await within(area).findByRole('button', { name: 'Optionen: Bergdoktor' }),
    );
    const dialog = await screen.findByRole('dialog', { name: 'Geplante Aufnahme' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Planung entfernen' }));
    expect(
      await screen.findByText('Planung entfernt. Die Serienregel plant diese Folge nicht neu.'),
    ).toBeVisible();
    expect(calls.filter((call) => call.method === 'POST').map((call) => call.path)).toEqual([
      '/live/recordings/p1/stop',
    ]);
    await waitFor(() =>
      expect(within(area).getByRole('link', { name: /^Alle.*Geplant/ })).toHaveFocus(),
    );
  });
  it('keeps the chosen tab when a search settles after it (W-2, set clock)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      setup();
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      const { router } = renderApp('/tv/recordings');
      await screen.findByRole('link', { name: /^Krimi, / });
      await user.type(screen.getByRole('searchbox', { name: 'Aufnahmen suchen' }), 'Kr');
      // Within the 300 ms of the search: another tab.
      await user.click(screen.getByRole('button', { name: /^Geplant/ }));
      expect(router.state.location.search).toEqual({ view: 'upcoming' });
      await vi.advanceTimersByTimeAsync(1_000);
      expect(router.state.location.search).toEqual({ view: 'upcoming' });
      expect(screen.getByRole('button', { name: /^Geplant/ })).toHaveAttribute(
        'aria-pressed',
        'true',
      );
    } finally {
      vi.useRealTimers();
    }
  });

  it('drops a search not yet in the address when another tab is chosen (N-1, set clock)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      setup();
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      const { router } = renderApp('/tv/recordings');
      await screen.findByRole('link', { name: /^Krimi, / });
      await user.type(screen.getByRole('searchbox', { name: 'Aufnahmen suchen' }), 'Kr');
      // Within the 300 ms of the search: another tab, the delay passes there, then back.
      await user.click(screen.getByRole('button', { name: /^Geplant/ }));
      await vi.advanceTimersByTimeAsync(1_000);
      await user.click(screen.getByRole('button', { name: /^Fertig/ }));
      expect(router.state.location.search).toEqual({});
      expect(await screen.findByRole('searchbox', { name: 'Aufnahmen suchen' })).toHaveValue('');
      await vi.advanceTimersByTimeAsync(1_000);
      expect(router.state.location.search).toEqual({});
      expect(libraryRequests().some((query) => query.has('q'))).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it('says that one character is no search yet and does not send it (H-5, V-4)', async () => {
    setup();
    const { router } = renderApp('/tv/recordings');
    await screen.findByRole('link', { name: /^Krimi, / });
    const field = screen.getByRole('searchbox', { name: 'Aufnahmen suchen' });
    expect(field).not.toHaveAccessibleDescription();
    await userEvent.type(field, 'K');
    expect(field).toHaveAccessibleDescription('Mindestens zwei Zeichen');
    await waitFor(() => expect(router.state.location.search).toEqual({ q: 'K' }));
    expect(libraryRequests().some((query) => query.has('q'))).toBe(false);
    await userEvent.type(field, 'r');
    expect(field).not.toHaveAccessibleDescription();
    await waitFor(() =>
      expect(libraryRequests().some((query) => query.get('q') === 'Kr')).toBe(true),
    );
  });

  it('sends the chosen kind with the request of «Fertig» (V-3)', async () => {
    setup();
    renderApp('/tv/recordings');
    await screen.findByRole('link', { name: /^Krimi, / });
    await userEvent.click(screen.getByRole('button', { name: 'Serien' }));
    await waitFor(() =>
      expect(libraryRequests().some((query) => query.get('media') === 'show')).toBe(true),
    );
  });

  it('sends one cancellation while it is on its way, however often it is asked (H-10)', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { calls } = setup({
      'POST /live/recordings/p1/stop': () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    });
    renderApp('/tv/recordings?view=upcoming');
    const menu = await screen.findByRole('button', { name: 'Optionen: Bergdoktor' });
    for (let round = 0; round < 2; round += 1) {
      await userEvent.click(menu);
      const dialog = await screen.findByRole('dialog', { name: 'Geplante Aufnahme' });
      await userEvent.click(within(dialog).getByRole('button', { name: 'Planung entfernen' }));
      await waitFor(() => expect(dialog).not.toBeInTheDocument());
    }
    expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1);
    answer(new Response(null, { status: 204 }));
    expect(
      await screen.findByText('Planung entfernt. Die Serienregel plant diese Folge nicht neu.'),
    ).toBeVisible();
  });

  it('puts the focus on the neighbour card after «Beenden» in «Läuft gerade» (H-6)', async () => {
    const second = recording('r2', {
      ...runningOne,
      id: 'r2',
      programme: { title: 'Wetter', start: at(-5), end: at(10) },
    });
    recordingsApi({
      channels,
      storage: () => json(storageOf()),
      views: {
        library: () => json(page([])),
        running: () => json(page([runningOne, second])),
        upcoming: () => json(page([])),
      },
      routes: { 'POST /live/recordings/r1/stop': () => new Response(null, { status: 204 }) },
    });
    renderApp('/tv/recordings?view=running');
    await userEvent.click(await screen.findByRole('button', { name: 'Beenden: Nachrichten' }));
    const ask = await screen.findByRole('alertdialog', { name: 'Aufnahme beenden?' });
    await userEvent.click(within(ask).getByRole('button', { name: 'Beenden' }));
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Beenden: Wetter' })).toHaveFocus(),
    );
  });
  it('names the state of each rule in a sentence; deleting is a sign at the row end (W-4)', async () => {
    setup();
    renderApp('/tv/recordings?view=rules');
    expect(await screen.findByText('Plant jede neue Folge selbst.')).toBeVisible();
    expect(screen.getByText('Ruht im Testbetrieb und plant nichts mehr.')).toBeVisible();
    const remove = screen.getByRole('button', { name: 'Serienregel löschen: Bergdoktor' });
    // A sign without words: its name comes from its label alone.
    expect(remove).toHaveTextContent('');
    expect(screen.queryByRole('button', { name: 'Serienregel löschen: Tatort' })).toBeNull();
  });

  it('hides filter and search while «Fertig» is empty without them', async () => {
    recordingsApi({
      channels,
      storage: () => json(storageOf()),
      views: {
        library: () => json(page([])),
        running: () => json(page([])),
        upcoming: () => json(page([])),
      },
    });
    renderApp('/tv/recordings');
    expect(await screen.findByText('Noch keine Aufnahmen')).toBeVisible();
    expect(screen.queryByRole('region', { name: 'Filter der Aufnahmen' })).toBeNull();
    expect(screen.queryByRole('searchbox')).toBeNull();
  });

  it('keeps filter and search while a chosen filter finds nothing (N-4)', async () => {
    recordingsApi({
      channels,
      storage: () => json(storageOf()),
      views: {
        // Films: none; without the filter the two recordings.
        library: (url) => json(page(url.searchParams.get('media') === 'movie' ? [] : [done, cut])),
        running: () => json(page([])),
        upcoming: () => json(page([])),
      },
    });
    renderApp('/tv/recordings?media=movie');
    expect(await screen.findByText('Keine Aufnahme passt zu dieser Auswahl.')).toBeVisible();
    const filters = screen.getByRole('region', { name: 'Filter der Aufnahmen' });
    expect(within(filters).getByRole('button', { name: 'Filme' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(within(filters).getByRole('searchbox', { name: 'Aufnahmen suchen' })).toBeVisible();
  });
});
