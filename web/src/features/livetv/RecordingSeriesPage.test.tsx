import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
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
    expect(within(lines[0]!).getByRole('link', { name: 'E01 · Folge 1' })).toHaveAttribute(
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
