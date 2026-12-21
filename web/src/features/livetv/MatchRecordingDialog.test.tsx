import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { json, problem, renderApp } from '@/test/api';
import { at, channel, page, recording, recordingsApi, rule } from '@/test/recordings';
import type { LiveRecording } from './queries';

// «Metadaten korrigieren» (concept 32, 14.6, 10.5; package 6 step B6; DVR-008 «Korrektur: Suche,
// Wahl, Entfernen»): what is assigned, the search prefilled with the title of the programme, hits
// as choices with title, year and kind and without images, «Programmdaten behalten» removes a
// match, a sentence without hits; per recording, for a series per episode (E-M6).

const channels = [channel(1, 'Eins')];

const bare = recording('b1', {
  programme: { title: 'Seewiler Krimi', start: at(-120), end: at(-60) },
});
const matched = recording('m1', {
  programme: { title: 'Tatort', start: at(-120), end: at(-60) },
  metadata: { match: 'auto', media: 'movie', tmdbId: 7, title: 'Tatort: Falsch', year: 2019 },
});

const hits = [
  { media: 'movie', tmdbId: 11, title: 'Seewiler Krimi', year: 2024 },
  { media: 'show', tmdbId: 12, title: 'Seewiler Krimi', originalTitle: 'Lake Crime', year: 2021 },
];

function setup(item: LiveRecording, routes: Parameters<typeof recordingsApi>[0]['routes'] = {}) {
  return recordingsApi({
    channels,
    routes: {
      [`GET /live/recordings/${item.id}`]: () => json(item),
      [`POST /live/recordings/${item.id}/match/search`]: () => json({ items: hits }),
      ...routes,
    },
  });
}

async function openCorrection() {
  await userEvent.click(await screen.findByRole('button', { name: 'Zuordnung korrigieren' }));
  return screen.findByRole('dialog', { name: 'Metadaten korrigieren' });
}

describe('the dialog «Metadaten korrigieren»', () => {
  it('says politely that the choice is being saved while the button waits (H-h)', async () => {
    let answer: (() => void) | undefined;
    setup(bare, {
      'PUT /live/recordings/b1/match': () =>
        new Promise<Response>((resolve) => {
          answer = () => resolve(new Response(null, { status: 204 }));
        }),
    });
    renderApp('/tv/recordings/b1');
    const dialog = await openCorrection();
    await userEvent.click(
      await within(dialog).findByRole('radio', { name: /^Seewiler Krimi\s*2024 · Film$/ }),
    );
    await userEvent.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    const waiting = await within(dialog).findByRole('button', { name: 'Wird gespeichert …' });
    expect(waiting).toHaveAttribute('aria-busy', 'true');
    expect(
      within(dialog)
        .getAllByRole('status')
        .some((region) => region.textContent === 'Wird gespeichert …'),
    ).toBe(true);
    answer?.();
    expect(await screen.findByText('Zuordnung gespeichert.')).toBeVisible();
  });

  it('searches with the title, shows hits without images and saves the choice (DVR-008)', async () => {
    const { calls } = setup(bare, {
      'PUT /live/recordings/b1/match': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv/recordings/b1');
    const dialog = await openCorrection();
    expect(within(dialog).getByText('Seewiler Krimi', { selector: 'dd' })).toBeVisible();
    expect(within(dialog).getByText('Keine Zuordnung (Programmdaten)')).toBeVisible();
    expect(within(dialog).getByRole('textbox', { name: 'Suchbegriff' })).toHaveValue(
      'Seewiler Krimi',
    );
    const film = await within(dialog).findByRole('radio', {
      name: /^Seewiler Krimi\s*2024 · Film$/,
    });
    expect(
      within(dialog).getByRole('radio', { name: /^Seewiler Krimi\s*2021 · Serie · Lake Crime$/ }),
    ).toBeVisible();
    // No poster: the contract's hits have no images.
    expect(dialog.querySelector('img')).toBeNull();
    expect(within(dialog).getByRole('radio', { name: /Programmdaten behalten/ })).toBeChecked();
    expect(within(dialog).getByText('Die Korrektur gilt nur für diese Aufnahme.')).toBeVisible();
    await userEvent.click(film);
    await userEvent.dblClick(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Zuordnung gespeichert.')).toBeVisible();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(calls.find((call) => call.path === '/live/recordings/b1/match/search')?.body).toEqual({
      query: 'Seewiler Krimi',
    });
    const puts = calls.filter((call) => call.method === 'PUT');
    expect(puts).toHaveLength(1);
    expect(puts[0]?.body).toEqual({ media: 'movie', tmdbId: 11 });
    // No announcement is left that names the closed dialog's button (axe `role-img-alt`, W-7).
    const orphans = [...document.querySelectorAll('[role="img"][aria-labelledby]')].filter(
      (node) => !document.getElementById(node.getAttribute('aria-labelledby') ?? ''),
    );
    expect(orphans).toEqual([]);
  });

  it('starts the choice over with another search and never closes silently (W-1)', async () => {
    let answer = hits;
    const { calls } = setup(bare, {
      'POST /live/recordings/b1/match/search': () => json({ items: answer }),
      'PUT /live/recordings/b1/match': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv/recordings/b1');
    const dialog = await openCorrection();
    await userEvent.click(
      await within(dialog).findByRole('radio', { name: /^Seewiler Krimi\s*2024 · Film$/ }),
    );
    // Another search without the chosen hit: the choice starts over.
    answer = [hits[1]!];
    const field = within(dialog).getByRole('textbox', { name: 'Suchbegriff' });
    await userEvent.clear(field);
    await userEvent.type(field, 'Lake Crime{Enter}');
    const show = await within(dialog).findByRole('radio', {
      name: /^Seewiler Krimi\s*2021 · Serie · Lake Crime$/,
    });
    expect(show).not.toBeChecked();
    expect(within(dialog).getByRole('radio', { name: /Programmdaten behalten/ })).toBeChecked();
    await userEvent.click(show);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Zuordnung gespeichert.')).toBeVisible();
    expect(calls.filter((call) => call.method === 'PUT').map((call) => call.body)).toEqual([
      { media: 'show', tmdbId: 12 },
    ]);
  });

  it('asks for a choice when the assigned title is not among the hits of another search (W-1)', async () => {
    const { calls } = setup(matched, {
      'POST /live/recordings/m1/match/search': () => json({ items: hits }),
    });
    renderApp('/tv/recordings/m1');
    const dialog = await openCorrection();
    await within(dialog).findByRole('radio', { name: /^Seewiler Krimi\s*2024 · Film$/ });
    const field = within(dialog).getByRole('textbox', { name: 'Suchbegriff' });
    await userEvent.clear(field);
    await userEvent.type(field, 'Seewiler{Enter}');
    await within(dialog).findByRole('radio', { name: /^Seewiler Krimi\s*2024 · Film$/ });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    // Nothing shown as chosen: the dialog stays and says so, nothing is sent.
    expect(screen.getByRole('dialog', { name: 'Metadaten korrigieren' })).toBeVisible();
    expect(
      within(dialog)
        .getAllByRole('radio')
        .some((radio) => (radio as HTMLInputElement).checked),
    ).toBe(false);
    expect(calls.filter((call) => ['PUT', 'DELETE'].includes(call.method))).toHaveLength(0);
  });

  it('removes a match with «Programmdaten behalten» (DVR-008)', async () => {
    const { calls } = setup(matched, {
      'DELETE /live/recordings/m1/match': () => new Response(null, { status: 204 }),
    });
    renderApp('/tv/recordings/m1');
    const dialog = await openCorrection();
    expect(within(dialog).getByText('Tatort: Falsch · 2019 · Film')).toBeVisible();
    const keep = await within(dialog).findByRole('radio', {
      name: /^Programmdaten behalten\s*Entfernt die bestehende Zuordnung$/,
    });
    await userEvent.click(keep);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Zuordnung entfernt.')).toBeVisible();
    expect(calls.filter((call) => call.method === 'DELETE').map((call) => call.path)).toEqual([
      '/live/recordings/m1/match',
    ]);
  });

  it('says that the recording keeps its programme data without hits, and searches anew', async () => {
    let answer: unknown[] = [];
    const { calls } = setup(bare, {
      'POST /live/recordings/b1/match/search': () => json({ items: answer }),
    });
    renderApp('/tv/recordings/b1');
    const dialog = await openCorrection();
    expect(
      await within(dialog).findByText(
        'Kein Treffer für «Seewiler Krimi». Ohne Zuordnung bleibt die Aufnahme mit den Programmdaten.',
      ),
    ).toBeVisible();
    answer = hits;
    const field = within(dialog).getByRole('textbox', { name: 'Suchbegriff' });
    await userEvent.clear(field);
    await userEvent.type(field, 'Seewil{Enter}');
    expect(
      await within(dialog).findByRole('radio', { name: /^Seewiler Krimi\s*2024 · Film$/ }),
    ).toBeVisible();
    expect(
      calls.filter((call) => call.path === '/live/recordings/b1/match/search').at(-1)?.body,
    ).toEqual({ query: 'Seewil' });
  });

  it('says what the metadata service answered (429, 422)', async () => {
    setup(bare, {
      'POST /live/recordings/b1/match/search': () => problem(429, 'too_many_attempts'),
    });
    renderApp('/tv/recordings/b1');
    const dialog = await openCorrection();
    expect(
      await within(dialog).findByText(
        'Zu viele Versuche. Warte einen Moment und versuche es dann erneut.',
      ),
    ).toBeVisible();
  });

  it('corrects one episode of a series from its menu, with its season and episode (E-M6)', async () => {
    const episode = recording('e2', {
      kind: 'series',
      seriesKey: 'k1',
      programme: {
        title: 'Seewiler Krimi',
        subtitle: 'Die Brücke',
        season: 2,
        episode: 4,
        start: at(-120),
        end: at(-60),
      },
    });
    const { calls } = recordingsApi({
      channels,
      views: { library: () => json(page([episode])) },
      rules: () => json({ items: [rule('s1', 'Seewiler Krimi', { seriesKey: 'k1' })] }),
      routes: {
        'POST /live/recordings/e2/match/search': () => json({ items: hits }),
        'PUT /live/recordings/e2/match': () => new Response(null, { status: 204 }),
      },
    });
    renderApp('/tv/recordings/series/k1');
    await userEvent.click(
      await screen.findByRole('button', { name: 'Optionen: E04 · Die Brücke' }),
    );
    await userEvent.click(await screen.findByRole('menuitem', { name: /Zuordnung korrigieren/ }));
    const dialog = await screen.findByRole('dialog', { name: 'Metadaten korrigieren' });
    expect(within(dialog).getByText('E04 · Die Brücke')).toBeVisible();
    expect(within(dialog).getByText('Die Korrektur gilt nur für diese Folge.')).toBeVisible();
    await userEvent.click(
      await within(dialog).findByRole('radio', { name: /^Seewiler Krimi\s*2021 · Serie/ }),
    );
    await userEvent.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Zuordnung gespeichert.')).toBeVisible();
    expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({
      media: 'show',
      tmdbId: 12,
      season: 2,
      episode: 4,
    });
  });

  it('assigns the series alone when TMDB does not know the episode (422 episode)', async () => {
    const episode = recording('e3', {
      programme: { title: 'Seewiler Krimi', season: 9, episode: 99, start: at(-90), end: at(-30) },
    });
    let puts = 0;
    const { calls } = setup(episode, {
      'PUT /live/recordings/e3/match': () => {
        puts += 1;
        return puts === 1
          ? problem(422, 'validation_failed', {
              errors: [{ field: 'episode', code: 'invalid' }],
            })
          : new Response(null, { status: 204 });
      },
    });
    renderApp('/tv/recordings/e3');
    const dialog = await openCorrection();
    await userEvent.click(
      await within(dialog).findByRole('radio', { name: /^Seewiler Krimi\s*2021 · Serie/ }),
    );
    await userEvent.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Zuordnung gespeichert.')).toBeVisible();
    expect(calls.filter((call) => call.method === 'PUT').map((call) => call.body)).toEqual([
      { media: 'show', tmdbId: 12, season: 9, episode: 99 },
      { media: 'show', tmdbId: 12 },
    ]);
  });

  it('offers no correction without the right of the server (9.2)', async () => {
    setup({ ...bare, canEdit: false });
    renderApp('/tv/recordings/b1');
    await screen.findByRole('heading', { level: 1, name: 'Seewiler Krimi' });
    expect(screen.queryByRole('button', { name: 'Zuordnung korrigieren' })).toBeNull();
  });
});
