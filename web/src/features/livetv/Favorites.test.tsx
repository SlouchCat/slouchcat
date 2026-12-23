import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, session } from '@/test/api';
import type { LiveChannel } from './queries';

// The stars of «Fernsehen» (concept 31, 11.5, K31-F-52): a labelled button per line, the change
// shows at once and goes back with a sentence when the server refuses it; «Favoriten» stands
// first while the profile has a star, and `?favorites=1` shows only the starred channels.

const channel = (id: number, name: string, favorite = false): LiveChannel => ({
  id,
  name,
  number: id,
  groupIds: [5],
  scarce: false,
  favorite,
});

const list = (channels: LiveChannel[]) => ({ channels, groups: [{ id: 5, name: 'Schweiz' }] });

describe('live TV favourites', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('stars a channel at once; «Favoriten» comes first and shows it', async () => {
    let favorite = false;
    const { calls } = mockApi({
      'GET /auth/session': () => json({ ...session, liveTv: true }),
      'GET /live/channels': () => json(list([channel(1, 'Eins', favorite), channel(2, 'Zwei')])),
      'PUT /live/favorites/1': () => {
        favorite = true;
        return new Response(null, { status: 204 });
      },
    });
    const { router } = renderApp('/tv');
    const user = userEvent.setup();
    const star = await screen.findByRole('button', { name: 'Eins: Favorit' });
    expect(star).toHaveAttribute('aria-pressed', 'false');
    expect(screen.queryByRole('button', { name: 'Favoriten' })).toBeNull();

    await user.click(star);
    expect(star).toHaveAttribute('aria-pressed', 'true');
    await waitFor(() =>
      expect(calls.some((call) => call.method === 'PUT' && call.path === '/live/favorites/1')).toBe(
        true,
      ),
    );
    const groups = screen.getByRole('group', { name: 'Kanallisten' });
    const chips = within(groups).getAllByRole('button');
    expect(chips.map((chip) => chip.textContent)).toEqual(['Favoriten', 'Alle', 'Schweiz']);

    await user.click(chips[0]!);
    await waitFor(() => expect(router.state.location.search).toEqual({ favorites: 1 }));
    expect(screen.getAllByRole('link', { name: /Eins/ })[0]).toBeVisible();
    expect(screen.queryByRole('link', { name: /Zwei/ })).toBeNull();
  });

  it('puts the star back with a sentence when the server refuses it', async () => {
    mockApi({
      'GET /auth/session': () => json({ ...session, liveTv: true }),
      'GET /live/channels': () => json(list([channel(1, 'Eins', true), channel(2, 'Zwei')])),
      'DELETE /live/favorites/1': () => problem(500, 'internal'),
    });
    renderApp('/tv?favorites=1');
    const user = userEvent.setup();
    const star = await screen.findByRole('button', { name: 'Eins: Favorit' });
    expect(star).toHaveAttribute('aria-pressed', 'true');
    await user.click(star);
    expect(
      await screen.findByText('Der Stern von «Eins» liess sich nicht ändern. Versuch es nochmals.'),
    ).toBeVisible();
    expect(screen.getByRole('button', { name: 'Eins: Favorit' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
  });

  it('says how to star a channel when «Favoriten» is empty', async () => {
    mockApi({
      'GET /auth/session': () => json({ ...session, liveTv: true }),
      'GET /live/channels': () => json(list([channel(1, 'Eins')])),
    });
    renderApp('/tv?favorites=1');
    expect(
      await screen.findByText('Noch keine Favoriten. Markiere einen Kanal mit dem Stern.'),
    ).toBeVisible();
    expect(screen.getByRole('button', { name: 'Favoriten', pressed: true })).toBeVisible();
  });
});
