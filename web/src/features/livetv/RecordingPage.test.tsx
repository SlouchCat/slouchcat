import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { json, problem, renderApp } from '@/test/api';
import { at, channel, recording, recordingsApi } from '@/test/recordings';
import type { LiveRecording } from './queries';

// The page of one recording (concept 32, 14.4; package 6 step B5; `#web/ersatzkarte`,
// `#web/ersatzkarte-ohne-logo`, `#web/loeschen-testbetrieb`): head without an age rating (E-M10),
// stand-in without a match (E-M8, DVR-009), notes, «Aufnahmeinformationen» with «Erstellt von»
// (V-1), and the actions the server allows (9.2): «Löschen» with a question, «Aufnahme beenden»,
// «Planung entfernen».

const channels = [channel(1, 'Eins')];

const matched = recording('m1', {
  state: 'incomplete',
  reason: 'source_failed',
  missingSeconds: 6 * 60,
  seams: 2,
  createdByProfile: 'Andrea',
  programme: { title: 'Tatort', start: at(-120), end: at(-60) },
  metadata: {
    match: 'auto',
    media: 'movie',
    tmdbId: 7,
    title: 'Tatort: Im Schatten',
    year: 2024,
    minAge: 16,
    overview: 'Ein Fall in Münster.',
    images: ['poster', 'backdrop'],
  },
});

const bare = recording('b1', {
  channelName: 'Eins',
  programme: {
    title: 'Abendjournal',
    subtitle: 'Ausgabe vom Montag',
    description: 'Nachrichten des Tages.',
    start: at(-120),
    end: at(-60),
  },
});

function setup(item: LiveRecording, routes: Parameters<typeof recordingsApi>[0]['routes'] = {}) {
  return recordingsApi({
    channels,
    routes: { [`GET /live/recordings/${item.id}`]: () => json(item), ...routes },
  });
}

describe('the page of a recording', () => {
  it('shows head, notes and facts without an age rating (E-M10, V-1)', async () => {
    setup(matched);
    renderApp('/tv/recordings/m1');
    expect(
      await screen.findByRole('heading', { level: 1, name: 'Tatort: Im Schatten' }),
    ).toBeVisible();
    expect(screen.getByText('Film')).toBeVisible();
    expect(screen.getByText('Unvollständig')).toBeVisible();
    expect(screen.getByText('2024 · Eins · 1 h · 1 GB · Originalqualität')).toBeVisible();
    expect(screen.getByText('Der Sender lieferte kein Bild.')).toBeVisible();
    expect(screen.getByText('6 Minuten fehlen')).toBeVisible();
    expect(screen.getByText('2 Unterbrechungen')).toBeVisible();
    expect(screen.getByText('Ein Fall in Münster.')).toBeVisible();
    // E-M10: the age of the match is not shown anywhere on the page.
    expect(screen.queryByText('16')).toBeNull();
    expect(screen.queryByText(/FSK|ab 16|16\+/)).toBeNull();

    const info = screen.getByRole('region', { name: 'Aufnahmeinformationen' });
    expect(within(info).getByText('Erstellt von')).toBeVisible();
    expect(within(info).getByText('Andrea')).toBeVisible();
    expect(within(info).getByText('Zugeordnet')).toBeVisible();
    expect(within(info).getByText('5 / 5 Min.')).toBeVisible();
    // «Löschen» is the quiet red of a dangerous action (H-3).
    expect(screen.getByRole('button', { name: 'Löschen' }).className).toMatch(/dangerQuiet/);
    // With a poster of the match the cover is the poster, gone below 900 px as in the library.
    expect(document.querySelector('[class*="posterNarrow"]')).toBeNull();
  });

  it('says «Ab sofort» for the lead-in of a recording ordered at once (H-7)', async () => {
    setup(
      recording('i1', {
        kind: 'instant',
        start: at(-30),
        end: at(30),
        windowStart: at(-125),
        windowEnd: at(35),
        programme: { title: 'Doku', start: at(-30), end: at(30) },
      }),
    );
    renderApp('/tv/recordings/i1');
    const info = await screen.findByRole('region', { name: 'Aufnahmeinformationen' });
    expect(within(info).getByText('Ab sofort / 5 Min.')).toBeVisible();
  });

  it('shows the 16:9 stand-in with only the channel without a match, on every width (E-M8, W-1)', async () => {
    setup(bare);
    const { container } = renderApp('/tv/recordings/b1');
    expect(await screen.findByRole('heading', { level: 1, name: 'Abendjournal' })).toBeVisible();
    expect(screen.getByText('Sendung')).toBeVisible();
    // No picture from the video or anywhere else: no image at all.
    expect(container.querySelector('img')).toBeNull();
    // The head's stand-in (design review W-1): logo or mark with the channel in the middle, no
    // title and no date (the head says them beside it), in the 16:9 frame of a still, and kept
    // above the title below 900 px.
    const cover = container.querySelector('[class*="standInHead"]');
    expect(cover).toHaveAttribute('aria-hidden', 'true');
    expect(cover?.textContent).toBe('Eins');
    expect(cover?.closest('[class*="stillFallback"]')).not.toBeNull();
    expect(cover?.closest('[class*="posterNarrow"]')).not.toBeNull();
    expect(screen.getByText('Ausgabe vom Montag', { selector: 'p' })).toBeVisible();
    expect(screen.getByText('Nachrichten des Tages.')).toBeVisible();
    // Where the words come from (B6): the programme data, no hit at the metadata services.
    expect(
      screen.getByText('Programmdaten · kein Treffer bei den Metadaten-Diensten'),
    ).toBeVisible();
    const info = screen.getByRole('region', { name: 'Aufnahmeinformationen' });
    expect(within(info).getByText('Programmdaten')).toBeVisible();
    expect(within(info).getByText('keine')).toBeVisible();
  });

  it('deletes after the question, once for a double click, and leaves a way back', async () => {
    const api = setup(matched, {
      'DELETE /live/recordings/m1': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv/recordings/m1');
    await userEvent.click(await screen.findByRole('button', { name: 'Löschen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Aufnahme löschen?' });
    expect(
      within(dialog).getByText(
        /^«Tatort: Im Schatten» wird für das ganze Konto gelöscht\. 1 GB werden frei\. Die Statistik bleibt erhalten\.$/,
      ),
    ).toBeVisible();
    // «Abbrechen» is the default: a stray Enter deletes nothing.
    expect(within(dialog).getByRole('button', { name: 'Abbrechen' })).toHaveFocus();
    await userEvent.dblClick(within(dialog).getByRole('button', { name: 'Endgültig löschen' }));
    expect(await screen.findByText('Aufnahme gelöscht.')).toBeVisible();
    const back = screen.getByRole('link', { name: 'Zu den Aufnahmen' });
    expect(back).toHaveAttribute('href', '/tv/recordings');
    await waitFor(() => expect(back).toHaveFocus());
    expect(api.calls.filter((call) => call.method === 'DELETE')).toHaveLength(1);
  });

  it('does not ask for the deleted recording again, and its way back replaces the page (hints 2, 3)', async () => {
    const api = setup(matched, {
      'DELETE /live/recordings/m1': () => new Response(null, { status: 204 }),
    });
    const { router } = renderApp('/tv/recordings/m1');
    await userEvent.click(await screen.findByRole('button', { name: 'Löschen' }));
    const reads = () =>
      api.calls.filter((call) => call.method === 'GET' && call.path === '/live/recordings/m1');
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: 'Endgültig löschen',
      }),
    );
    const back = await screen.findByRole('link', { name: 'Zu den Aufnahmen' });
    const before = reads().length;
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(reads()).toHaveLength(before);
    await userEvent.click(back);
    await waitFor(() => expect(router.state.location.pathname).toBe('/tv/recordings'));
    router.history.back();
    await waitFor(() => expect(router.state.location.pathname).not.toBe('/tv/recordings/m1'));
    expect(reads()).toHaveLength(before);
  });

  it('says that the other mode deletes nothing, and that a running one ends first (409)', async () => {
    let answer = problem(409, 'sandbox');
    setup(matched, { 'DELETE /live/recordings/m1': () => answer });
    renderApp('/tv/recordings/m1');
    const remove = await screen.findByRole('button', { name: 'Löschen' });
    await userEvent.click(remove);
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: 'Endgültig löschen',
      }),
    );
    expect(
      await screen.findByText('Im Testbetrieb werden keine Aufnahmen gelöscht.'),
    ).toBeVisible();
    expect(screen.getByRole('heading', { level: 1 })).toBeVisible();

    answer = problem(409, 'recording_active');
    await userEvent.click(remove);
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: 'Endgültig löschen',
      }),
    );
    expect(
      await screen.findByText('Die Aufnahme läuft noch. Beende sie, bevor du sie löschst.'),
    ).toBeVisible();
  });

  it('offers nothing to change without the right of the server, and says who may (9.2)', async () => {
    setup({ ...matched, canEdit: false });
    renderApp('/tv/recordings/m1');
    expect(
      await screen.findByText(
        'Nur der Ersteller und das Hauptprofil dürfen diese Aufnahme ändern.',
      ),
    ).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Löschen' })).toBeNull();
  });

  it('stops a running recording after the question and removes a planned one without it', async () => {
    const running = recording('r1', {
      state: 'recording',
      programme: { title: 'Sport', start: at(-10), end: at(50) },
      startedAt: at(-10),
    });
    const api = setup(running, {
      'POST /live/recordings/r1/stop': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv/recordings/r1');
    await userEvent.click(await screen.findByRole('button', { name: 'Aufnahme beenden' }));
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Beenden' }),
    );
    expect(await screen.findByText('Aufnahme beendet.')).toBeVisible();
    expect(api.calls.some((call) => call.path === '/live/recordings/r1/stop')).toBe(true);
  });

  it('puts «Abspielen» first, also without the right to change it (B7)', async () => {
    setup({ ...matched, canEdit: false });
    renderApp('/tv/recordings/m1');
    const play = await screen.findByRole('link', { name: 'Abspielen' });
    expect(play).toHaveAttribute('href', '/tv/recordings/m1/play');
    expect(screen.queryByRole('link', { name: 'Von Beginn ansehen' })).toBeNull();
  });

  it('offers «Fortsetzen» and «Von Beginn ansehen» where the profile stopped (B7)', async () => {
    setup({
      ...matched,
      progress: {
        positionMs: 600_000,
        durationMs: 3_600_000,
        percent: 17,
        completed: false,
        updatedAt: at(-30),
      },
    });
    renderApp('/tv/recordings/m1');
    const resume = await screen.findByRole('link', { name: 'Fortsetzen' });
    expect(resume).toHaveAttribute('href', '/tv/recordings/m1/play');
    expect(screen.getByRole('link', { name: 'Von Beginn ansehen' })).toHaveAttribute(
      'href',
      '/tv/recordings/m1/play?at=0',
    );
    // First in the row of actions, before «Zuordnung korrigieren» and «Löschen».
    const row = resume.parentElement!;
    expect([...row.querySelectorAll('a, button')].map((element) => element.textContent)).toEqual([
      'Fortsetzen',
      'Von Beginn ansehen',
      'Zuordnung korrigieren',
      'Löschen',
    ]);
  });

  it('plays a running recording from its start and nothing that has no data (B7)', async () => {
    setup(
      recording('r2', {
        state: 'recording',
        programme: { title: 'Sport', start: at(-10), end: at(50) },
        startedAt: at(-10),
      }),
    );
    renderApp('/tv/recordings/r2');
    expect(await screen.findByRole('link', { name: 'Von Beginn ansehen' })).toHaveAttribute(
      'href',
      '/tv/recordings/r2/play?at=0',
    );
  });

  it('offers no playback for a failed recording or a missing file (B7)', async () => {
    setup(
      recording('f1', {
        state: 'failed',
        programme: { title: 'Weg', start: at(-120), end: at(-60) },
      }),
    );
    renderApp('/tv/recordings/f1');
    expect(await screen.findByRole('heading', { level: 1, name: 'Weg' })).toBeVisible();
    expect(screen.queryByRole('link', { name: /Abspielen|Fortsetzen|Von Beginn/ })).toBeNull();
  });

  it('removes a planned recording without a question', async () => {
    const planned = recording('p1', {
      state: 'planned',
      programme: { title: 'Quiz', start: at(60), end: at(90) },
      start: at(60),
      end: at(90),
    });
    setup(planned, {
      'POST /live/recordings/p1/stop': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv/recordings/p1');
    await userEvent.click(await screen.findByRole('button', { name: 'Planung entfernen' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(await screen.findByText('Planung entfernt.')).toBeVisible();
  });

  it('says that the recording is not there for 404, with a way to the recordings (9.3)', async () => {
    recordingsApi({
      channels,
      routes: { 'GET /live/recordings/x1': () => problem(404, 'not_found') },
    });
    renderApp('/tv/recordings/x1');
    expect(await screen.findByText('Diese Aufnahme gibt es nicht oder nicht mehr.')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Zu den Aufnahmen' })).toHaveAttribute(
      'href',
      '/tv/recordings',
    );
  });
});
