import type { Stats } from '@slouchcat/api-client';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import type { StatsRecordings } from './recordingBuckets';

// The tab «Aufnahmen» of the statistics (concept 32, 16; DVR-019): use in the period, the bars by
// outcome with the same numbers in a table, the outcomes, the stock without the period, the
// storage per account and the channels. The server counts; the page only adds days into bars.

const GIB = 2 ** 30;

/** `count` days ending on 21 December 2026, oldest first, with recordings on a few of them. */
function daysOf(count: number) {
  const end = Date.UTC(2026, 11, 21);
  return Array.from({ length: count }, (_, index) => {
    const date = new Date(end - (count - 1 - index) * 86_400_000).toISOString().slice(0, 10);
    const fromEnd = count - 1 - index;
    return {
      date,
      completed: fromEnd === 0 ? 2 : fromEnd === 1 ? 1 : fromEnd === 40 ? 3 : 0,
      incomplete: fromEnd === 1 ? 1 : 0,
      failed: fromEnd === 2 ? 1 : 0,
      cancelled: fromEnd === 0 ? 1 : 0,
    };
  });
}

const recordings = (days: number): StatsRecordings => ({
  stock: {
    recordings: 12,
    bytes: 46 * GIB,
    running: 2,
    freeBytes: 900 * GIB,
    totalBytes: 2000 * GIB,
    accounts: [
      {
        accountId: 1,
        email: 'owner@example.test',
        usedBytes: 40 * GIB,
        quotaBytes: 50 * GIB,
        share: 0.8,
      },
      {
        accountId: 2,
        email: 'gast@example.test',
        usedBytes: 6 * GIB,
        quotaBytes: 5 * GIB,
        share: 1.2,
      },
    ],
    seriesRules: 3,
  },
  period: {
    // One day per calendar day from the first day of the period to today, as the contract says:
    // 31 for 30 days (check of H-8, N-2).
    days: daysOf(days + 1),
    activeAccounts: 2,
    recordedMs: 5 * 3_600_000,
    playedMs: 90 * 60_000,
    withData: 5,
    watched: 3,
    watchedShare: 0.6,
    completed: 3,
    incomplete: 1,
    failed: 1,
    cancelled: 1,
    completedShare: 0.6,
    incompleteShare: 0.2,
    failedShare: 0.2,
    channels: [
      { name: 'SRF 1', recordings: 3 },
      { name: 'ZDF', recordings: 1 },
    ],
  },
});

const stats = (days: Stats['days'], withRecordings = true): Stats => ({
  days,
  topTitles: [],
  watchTime: [],
  playback: { direct: 0, remux: 0, transcode: 0, transcodeShare: 0, hardwareShare: 0 },
  devices: [],
  watchTimeByQuarterHour: Array.from({ length: 672 }, () => 0),
  timeWindowDays: 28,
  timeZone: 'Europe/Zurich',
  ...(withRecordings ? { recordings: recordings(days) } : {}),
});

const settings = (state: 'ok' | 'unset') => ({
  state,
  checks: [],
  warnings: [],
  quotaDefaultGb: 50,
  usedBytes: 0,
  ...(state === 'ok'
    ? { folder: { rootId: 1, rootPath: '/media', rel: 'tv', path: '/media/tv' } }
    : {}),
});

/** The period of the statistics request being answered: the last call of the fetch mock. */
let asked: () => Stats['days'] = () => 30;

const routes = {
  ...signedIn,
  'GET /admin/stats': () => json(stats(asked())),
  'GET /admin/live/recordings/settings': () => json(settings('ok')),
};

/** mockApi, with the statistics answered for the period each request asks for. */
function mockStats(table: Routes = routes) {
  const api = mockApi(table);
  asked = () => {
    const request = api.fetchMock.mock.calls.at(-1)?.[0];
    const days = request ? new URL(request.url).searchParams.get('days') : null;
    return Number(days ?? 30) as Stats['days'];
  };
  return api;
}

const rowsOf = (table: HTMLElement) =>
  within(table)
    .getAllByRole('row')
    .map((row) => [...row.querySelectorAll('th, td')].map((cell) => cell.textContent));

/** rowsOf for a table in a folded panel (in the document, not shown). */
const foldedRowsOf = (table: HTMLElement) =>
  within(table)
    .getAllByRole('row', { hidden: true })
    // As read: without the soft hyphens of the headers (design review H-13).
    .map((row) =>
      [...row.querySelectorAll('th, td')].map((cell) => cell.textContent?.replaceAll('\u00ad', '')),
    );

/** The label and value of each tile of a status strip. */
const tilesOf = (strip: HTMLElement) =>
  within(strip)
    .getAllByRole('term')
    .map((term) => term.parentElement?.textContent);

describe('admin statistics › recordings (concept 32, 16)', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('shows use in the period, the bars with their table, the outcomes and the stock (DVR-019)', async () => {
    mockStats();
    renderApp('/admin/stats?tab=aufnahmen');
    const tab = await screen.findByRole('tab', { name: 'Aufnahmen' });
    expect(tab).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('tab', { name: 'Übersicht' })).toHaveAttribute(
      'aria-selected',
      'false',
    );

    // «Nutzung im Zeitraum»: six tiles; «Aufnahmen» leaves the cancelled one out.
    const usage = await screen.findByRole('group', { name: 'Nutzung im Zeitraum' });
    expect(tilesOf(usage)).toEqual([
      expect.stringMatching(/^Aufnahmen5Abgeschlossen, unvollständig und fehlgeschlagen$/),
      expect.stringMatching(/^Aktive Konten2/),
      expect.stringMatching(/^Aufnahmezeit5 h/),
      expect.stringMatching(/^Wiedergabezeit1 h 30 min/),
      expect.stringMatching(/^Wiedergabequote60\s?%3 von 5 Aufnahmen mit Daten angesehen$/),
      expect.stringMatching(/^Erfolgsquote60\s?%3 von 5 abgeschlossen$/),
    ]);

    // A bar per day for 30 days, stacked by outcome; the same numbers in a folded table.
    const history = screen.getByRole('region', { name: 'Aufnahmen im Zeitverlauf' });
    expect(history).toHaveTextContent('30 Tage, je Tag');
    const figure = within(history).getByRole('figure', {
      name: 'Aufnahmen je Tag, gestapelt nach Ausgang',
    });
    // The numbers stand once, in the folded table of the page (hint 14 of the final review).
    expect(figure).toBeVisible();
    const chartRows = foldedRowsOf(
      within(history).getByRole('table', {
        name: 'Aufnahmen je Tag, gestapelt nach Ausgang',
        hidden: true,
      }),
    );
    // 31 calendar days and the header row.
    expect(chartRows).toHaveLength(32);
    expect(chartRows[0]).toEqual(['Tag', 'Abgeschlossen', 'Unvollständig', 'Fehlgeschlagen']);
    expect(chartRows.slice(-3)).toEqual([
      ['19. Dezember 2026', '0', '0', '1'],
      ['20. Dezember 2026', '1', '1', '0'],
      ['21. Dezember 2026', '2', '0', '0'],
    ]);
    const fold = within(history).getByRole('button', { name: /Dieselben Zahlen als Tabelle/ });
    expect(fold).toHaveAttribute('aria-expanded', 'false');
    expect(history).toHaveTextContent('31 Zeilen');

    // «Aufnahmeergebnisse»: count and share, the cancelled ones beside the rate.
    const outcomes = screen.getByRole('region', { name: 'Aufnahmeergebnisse' });
    expect(
      within(outcomes)
        .getAllByRole('definition')
        .map((value) => value.textContent),
    ).toEqual([
      expect.stringMatching(/^3 · 60\s?%$/),
      expect.stringMatching(/^1 · 20\s?%$/),
      expect.stringMatching(/^1 · 20\s?%$/),
      '1',
    ]);
    expect(outcomes).toHaveTextContent('Abgebrochen (nicht in der Quote)');

    // «Aktueller Bestand» with the running recordings (V-5).
    const stock = screen.getByRole('group', { name: 'Aktueller Bestand' });
    expect(tilesOf(stock)).toEqual([
      'Gespeicherte Aufnahmen12Mit Daten, alle Konten',
      // From 1000 GB on in TB (design review H-9).
      expect.stringMatching(/^Speicherverbrauch46\sGB900\sGB frei von 2\sTB$/),
      'Serienregeln3Alle Konten',
      'Laufende Aufnahmen2Jetzt, alle Konten',
    ]);
    expect(
      screen.getByRole('heading', { level: 2, name: 'Aktueller Bestand' }),
    ).toBeInTheDocument();

    // Accounts by e-mail address, an account above its quota above 100 %.
    const accounts = screen.getByRole('table', { name: 'Speicherauslastung pro Konto' });
    // Use and quota stand under the bar of the load (design review W-1).
    expect(rowsOf(accounts)).toEqual([
      ['Konto', 'Auslastung'],
      ['owner@example.test', expect.stringMatching(/^40\sGB \/ 50\sGB · 80\s?%$/)],
      [
        'gast@example.test',
        expect.stringMatching(/^6\sGB \/ 5\sGB · 120\s?% · über\u00adschritten$/),
      ],
    ]);
    expect(rowsOf(screen.getByRole('table', { name: 'Beliebteste Sender' }))).toEqual([
      ['Sender', 'Aufnahmen'],
      ['SRF 1', '3'],
      ['ZDF', '1'],
    ]);
    expect(
      screen.getByText(
        'Der Verlauf bleibt auch nach dem Löschen einer Aufnahme erhalten. Aufnahmezeit ist keine Zuschauerzeit.',
      ),
    ).toBeVisible();
    // No title of a recording and no action on one (16.4, O-13).
    // The only link of the tab is the way to the recording storage (H-5).
    expect(
      screen.queryAllByRole('link', { name: /Aufnahme/ }).map((link) => link.textContent),
    ).toEqual(['Aufnahmespeicher']);
  });

  it('keeps the tab when the period changes, with weeks at 90 and months at 365 days', async () => {
    const user = userEvent.setup();
    mockStats();
    const { router } = renderApp('/admin/stats?tab=aufnahmen');
    await screen.findByRole('group', { name: 'Nutzung im Zeitraum' });

    await user.click(screen.getByRole('radio', { name: '90 Tage' }));
    await waitFor(() =>
      expect(router.state.location.search).toEqual({ tab: 'aufnahmen', days: 90 }),
    );
    const weeks = await screen.findByRole('figure', {
      name: 'Aufnahmen je Woche, gestapelt nach Ausgang',
    });
    expect(weeks).toBeVisible();
    const weekRows = foldedRowsOf(
      screen.getByRole('table', {
        name: 'Aufnahmen je Woche, gestapelt nach Ausgang',
        hidden: true,
      }),
    );
    // 91 calendar days from 22 September: thirteen weeks of seven days.
    expect(weekRows).toHaveLength(14);
    expect(weekRows[1]?.[0]).toBe('Woche ab 22. September 2026');
    expect(weekRows.at(-1)).toEqual(['Woche ab 15. Dezember 2026', '3', '1', '1']);
    expect(screen.getByRole('region', { name: 'Aufnahmen im Zeitverlauf' })).toHaveTextContent(
      '90 Tage, je Woche',
    );

    await user.click(screen.getByRole('radio', { name: '365 Tage' }));
    const months = await screen.findByRole('figure', {
      name: 'Aufnahmen je Monat, gestapelt nach Ausgang',
    });
    expect(months).toBeVisible();
    const monthRows = foldedRowsOf(
      screen.getByRole('table', {
        name: 'Aufnahmen je Monat, gestapelt nach Ausgang',
        hidden: true,
      }),
    );
    expect(monthRows[1]?.[0]).toBe('Dezember 2025');
    // Day 40 before the end falls in November.
    expect(monthRows.at(-2)).toEqual(['November 2026', '3', '0', '0']);
    expect(monthRows.at(-1)).toEqual(['Dezember 2026', '3', '1', '1']);
  });

  it('says that there is no recording folder yet, with the way to set it (DVR-015)', async () => {
    mockStats({ ...routes, 'GET /admin/live/recordings/settings': () => json(settings('unset')) });
    renderApp('/admin/stats?tab=aufnahmen');
    expect(
      await screen.findByText(
        'Ohne Aufnahmeordner gibt es keine Aufnahmen. Den Ordner legst du unter Verwaltung › Fernsehen › Aufnahmen fest.',
      ),
    ).toBeVisible();
    expect(screen.getByRole('link', { name: 'Aufnahmespeicher' })).toHaveAttribute(
      'href',
      '/admin/tv?tab=aufnahmen',
    );
  });

  it('says that there are no figures from a server without them, also when the settings fail', async () => {
    mockStats({
      ...routes,
      'GET /admin/stats': () => json(stats(30, false)),
      'GET /admin/live/recordings/settings': () => problem(500, 'internal'),
    });
    renderApp('/admin/stats?tab=aufnahmen');
    expect(await screen.findByText('Zu den Aufnahmen liegen keine Zahlen vor.')).toBeVisible();
  });

  it('names the bars of the period shown while another period loads (hint 11)', async () => {
    const user = userEvent.setup();
    let answer: (() => void) | undefined;
    mockStats({
      ...routes,
      'GET /admin/stats': () => {
        const days = asked();
        if (days === 30) return json(stats(30));
        return new Promise<Response>((resolve) => {
          answer = () => resolve(json(stats(days)));
        });
      },
    });
    renderApp('/admin/stats?tab=aufnahmen');
    const history = await screen.findByRole('region', { name: 'Aufnahmen im Zeitverlauf' });
    await user.click(screen.getByRole('radio', { name: '90 Tage' }));
    await waitFor(() => expect(answer).toBeDefined());
    // The 30 days stay on screen until the 90 come: their unit and period, not the new ones.
    expect(history).toHaveTextContent('30 Tage, je Tag');
    expect(
      within(history).getByRole('figure', { name: 'Aufnahmen je Tag, gestapelt nach Ausgang' }),
    ).toBeInTheDocument();
    answer?.();
    expect(
      await screen.findByRole('figure', { name: 'Aufnahmen je Woche, gestapelt nach Ausgang' }),
    ).toBeInTheDocument();
  });

  it('writes the numbers of a bar in the language and keeps equal channel names apart (hints 10, 13)', async () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    try {
      const many = stats(30);
      const period = many.recordings!.period;
      period.days = period.days.map((day, index) =>
        index === period.days.length - 1 ? { ...day, completed: 1234 } : day,
      );
      period.channels = [
        { name: 'SRF 1', recordings: 3 },
        { name: 'SRF 1', recordings: 2 },
      ];
      mockStats({ ...routes, 'GET /admin/stats': () => json(many) });
      renderApp('/admin/stats?tab=aufnahmen');
      const figure = await screen.findByRole('figure', {
        name: 'Aufnahmen je Tag, gestapelt nach Ausgang',
      });
      const titles = [...figure.querySelectorAll('[title]')].map((bar) =>
        bar.getAttribute('title'),
      );
      expect(titles.at(-1)).toMatch(/^21\. Dezember 2026: 1[’'.\u202f ]234 abgeschlossen, /);
      expect(rowsOf(screen.getByRole('table', { name: 'Beliebteste Sender' })).slice(1)).toEqual([
        ['SRF 1', '3'],
        ['SRF 1', '2'],
      ]);
      expect(
        errors.mock.calls.some((call) => call.some((part) => /same key/.test(String(part)))),
      ).toBe(false);
    } finally {
      errors.mockRestore();
    }
  });

  it('gives screen readers the numbers of the bars once, in the table of the page (hint 14)', async () => {
    mockStats();
    renderApp('/admin/stats?tab=aufnahmen');
    const history = await screen.findByRole('region', { name: 'Aufnahmen im Zeitverlauf' });
    const figure = within(history).getByRole('figure', {
      name: 'Aufnahmen je Tag, gestapelt nach Ausgang',
    });
    expect(within(figure).queryByRole('table', { hidden: true })).toBeNull();
    expect(
      within(history).getAllByRole('table', {
        name: 'Aufnahmen je Tag, gestapelt nach Ausgang',
        hidden: true,
      }),
    ).toHaveLength(1);
  });

  it('shows the load per account as a bar with use, quota and share, an exceeded one marked (B-1, W-1, W-3)', async () => {
    mockStats();
    renderApp('/admin/stats?tab=aufnahmen');
    const accounts = await screen.findByRole('table', { name: 'Speicherauslastung pro Konto' });
    expect(
      within(accounts)
        .getAllByRole('columnheader')
        .map((header) => header.textContent),
    ).toEqual(['Konto', 'Auslastung']);
    expect(
      within(accounts).getByRole('progressbar', { name: 'Auslastung von owner@example.test' }),
    ).toHaveAttribute('aria-valuenow', '80');
    expect(within(accounts).getByRole('row', { name: /owner@example\.test/ })).toHaveTextContent(
      /40\sGB \/ 50\sGB · 80\s?%$/,
    );
    const over = within(accounts).getByText(/^6\sGB \/ 5\sGB · 120\s?% · über\u00adschritten$/);
    expect(over).toHaveAttribute('data-over');
  });

  it('heads the stock with a visible heading and its note, the way to the storage last (W-2, H-5)', async () => {
    mockStats();
    renderApp('/admin/stats?tab=aufnahmen');
    const heading = await screen.findByRole('heading', { level: 2, name: 'Aktueller Bestand' });
    expect(heading).toBeVisible();
    expect(screen.getByText('Unabhängig vom Zeitraum')).toBeVisible();
    expect(
      screen.getByRole('region', { name: 'Speicherauslastung pro Konto' }),
    ).not.toHaveTextContent('Unabhängig vom Zeitraum');
    const storage = screen.getByRole('link', { name: 'Aufnahmespeicher' });
    const note = screen.getByText(/Der Verlauf bleibt auch nach dem Löschen/);
    expect(note.compareDocumentPosition(storage) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('writes «–» for a share of nothing and a sentence instead of empty bars (H-7)', async () => {
    const empty = stats(30);
    const period = empty.recordings!.period;
    Object.assign(period, {
      days: period.days.map((day) => ({ ...day, completed: 0, incomplete: 0, failed: 0 })),
      withData: 0,
      watched: 0,
      watchedShare: 0,
      completed: 0,
      incomplete: 0,
      failed: 0,
      completedShare: 0,
      incompleteShare: 0,
      failedShare: 0,
    });
    mockStats({ ...routes, 'GET /admin/stats': () => json(empty) });
    renderApp('/admin/stats?tab=aufnahmen');
    const usage = await screen.findByRole('group', { name: 'Nutzung im Zeitraum' });
    const tiles = tilesOf(usage);
    expect(tiles[4]).toMatch(/^Wiedergabequote–/);
    expect(tiles[5]).toMatch(/^Erfolgsquote–/);
    const history = screen.getByRole('region', { name: 'Aufnahmen im Zeitverlauf' });
    expect(within(history).queryByRole('figure')).toBeNull();
    expect(history).toHaveTextContent('Im Zeitraum endete keine Aufnahme.');
    // The folded table of zeros stays.
    expect(
      within(history).getByRole('button', { name: /Dieselben Zahlen als Tabelle/ }),
    ).toBeVisible();
  });

  it('names the calendar days the bars cover (H-8)', async () => {
    mockStats();
    renderApp('/admin/stats?tab=aufnahmen');
    const history = await screen.findByRole('region', { name: 'Aufnahmen im Zeitverlauf' });
    // The server sends every calendar day from the day the period begins to today.
    expect(history).toHaveTextContent('30 Tage, je Tag · 21. November – 21. Dezember 2026');
  });

  it('names the year of both ends when the period crosses a new year (N-2)', async () => {
    mockStats({ ...routes, 'GET /admin/stats': () => json(stats(365)) });
    renderApp('/admin/stats?days=365&tab=aufnahmen');
    const history = await screen.findByRole('region', { name: 'Aufnahmen im Zeitverlauf' });
    await waitFor(() => expect(history).toHaveTextContent('21. Dezember 2025 – 21. Dezember 2026'));
  });

  it('moves between the tabs by the arrow keys and keeps the tab in the address', async () => {
    const user = userEvent.setup();
    mockStats();
    const { router } = renderApp('/admin/stats?days=7');
    const overview = await screen.findByRole('tab', { name: 'Übersicht' });
    expect(overview).toHaveAttribute('aria-selected', 'true');
    overview.focus();
    await user.keyboard('{ArrowRight}');
    expect(screen.getByRole('tab', { name: 'Aufnahmen' })).toHaveFocus();
    await waitFor(() =>
      expect(router.state.location.search).toEqual({ days: 7, tab: 'aufnahmen' }),
    );
    expect(await screen.findByRole('group', { name: 'Nutzung im Zeitraum' })).toBeVisible();
    await user.keyboard('{ArrowLeft}');
    await waitFor(() => expect(router.state.location.search).toEqual({ days: 7 }));
    expect(await screen.findByRole('group', { name: 'Wiedergabe' })).toBeVisible();
  });
});
