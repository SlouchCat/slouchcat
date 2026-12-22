import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, renderApp, session } from '@/test/api';
import type { LiveChannel, LiveChannelList } from './queries';

// «Fernsehen» (concept 31, 11.5 and 8.6): TV is allowed but the server lists no channel (none set
// up yet, or away from home only channels «Nur im Heimnetz»): one plain sentence, no error.

describe('live TV channel list', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('says in one plain sentence that no channel is available here', async () => {
    mockApi({
      'GET /auth/session': () => json({ ...session, liveTv: true }),
      'GET /live/channels': () => json({ channels: [], groups: [] }),
    });
    renderApp('/tv');
    const sentence = await screen.findByText(
      'Gerade ist hier kein Kanal verfügbar; manche Kanäle gibt es nur im Heimnetz.',
    );
    expect(sentence.tagName).toBe('P');
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByRole('link', { name: 'Programmführer' })).toBeNull();
  });

  // Package 10: the groups come by id in the order of the administration; a channel in two groups
  // is in each, and an old address with a group's name shows «Alle».
  const channel = (id: number, name: string, groupIds: number[]): LiveChannel => ({
    id,
    name,
    number: id,
    groupIds,
    scarce: false,
    favorite: false,
  });
  const twoGroups: LiveChannelList = {
    channels: [channel(1, 'Eins', [7]), channel(2, 'Zwei', [7, 9]), channel(3, 'Drei', [9])],
    // Not alphabetical and not by number: the client keeps the server's order, of the groups
    // and of the channels in a group (package 12: «Sport» has Drei before Zwei).
    groups: [
      { id: 9, name: 'Sport', channelIds: [3, 2] },
      { id: 7, name: 'Nachrichten', channelIds: [1, 2] },
    ],
  };

  it('offers the groups in the order of the server and shows a channel in each of its groups', async () => {
    mockApi({
      'GET /auth/session': () => json({ ...session, liveTv: true }),
      'GET /live/channels': () => json(twoGroups),
    });
    const { router } = renderApp('/tv');
    const user = userEvent.setup();
    const groups = await screen.findByRole('group', { name: 'Kanallisten' });
    const chips = within(groups).getAllByRole('button');
    expect(chips.map((chip) => chip.textContent)).toEqual(['Alle', 'Sport', 'Nachrichten']);

    await user.click(chips[1]!);
    await waitFor(() => expect(router.state.location.search).toEqual({ group: 9 }));
    expect(screen.getAllByRole('link', { name: /^2Zwei/ })[0]).toBeVisible();
    expect(screen.getAllByRole('link', { name: /^3Drei/ })[0]).toBeVisible();
    expect(screen.queryByRole('link', { name: /^1Eins/ })).toBeNull();
    const order = screen
      .getAllByRole('link')
      .map((link) => /^\d(Eins|Zwei|Drei)/.exec(link.textContent ?? '')?.[1])
      .filter((name) => name !== undefined);
    expect([...new Set(order)]).toEqual(['Drei', 'Zwei']);

    await user.click(within(groups).getByRole('button', { name: 'Nachrichten' }));
    await waitFor(() => expect(router.state.location.search).toEqual({ group: 7 }));
    expect(screen.getAllByRole('link', { name: /^1Eins/ })[0]).toBeVisible();
    expect(screen.getAllByRole('link', { name: /^2Zwei/ })[0]).toBeVisible();
    expect(screen.queryByRole('link', { name: /^3Drei/ })).toBeNull();
  });

  it('shows «Alle» for an old address with a group name', async () => {
    mockApi({
      'GET /auth/session': () => json({ ...session, liveTv: true }),
      'GET /live/channels': () => json(twoGroups),
    });
    renderApp('/tv?group=Sport');
    expect(await screen.findByRole('button', { name: 'Alle', pressed: true })).toBeVisible();
    expect(screen.getAllByRole('link', { name: /^1Eins/ })[0]).toBeVisible();
    expect(screen.getAllByRole('link', { name: /^3Drei/ })[0]).toBeVisible();
  });

  it('shows «Alle» for a group id the list does not have', async () => {
    mockApi({
      'GET /auth/session': () => json({ ...session, liveTv: true }),
      'GET /live/channels': () => json(twoGroups),
    });
    renderApp('/tv?group=42');
    expect(await screen.findByRole('button', { name: 'Alle', pressed: true })).toBeVisible();
    expect(screen.getAllByRole('link', { name: /^3Drei/ })[0]).toBeVisible();
  });
});
