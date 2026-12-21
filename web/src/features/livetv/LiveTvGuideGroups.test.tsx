import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, renderApp, session } from '@/test/api';
import { recordingsApi } from '@/test/recordings';
import type { LiveChannel, LiveChannelList } from './queries';

// The group choice of the programme guide (acceptance on dev, package 6): the same chips as the
// channel list above the grid; a choice keeps `view=guide` in the address, shows the group from
// its first channel, leaves the focus on the chip, and «Senderliste», Escape and Backspace lead to
// the list of the group chosen then. ← and → walk the chips (the guide is no spatial page) and
// never reach the grid.

const channel = (id: number, name: string, groupIds: number[], favorite = false): LiveChannel => ({
  id,
  name,
  number: id,
  groupIds,
  scarce: false,
  favorite,
});

const twoGroups: LiveChannelList = {
  channels: [channel(1, 'Eins', [7]), channel(2, 'Zwei', [7, 9]), channel(3, 'Drei', [9])],
  groups: [
    { id: 9, name: 'Sport', channelIds: [3, 2] },
    { id: 7, name: 'Nachrichten', channelIds: [1, 2] },
  ],
};

function setup(list: LiveChannelList = twoGroups) {
  return mockApi({
    'GET /auth/session': () => json({ ...session, liveTv: true }),
    'GET /live/channels': () => json(list),
    'GET /live/guide': () => json({ channels: [] }),
  });
}

/** The channels of the grid's rows, in order. */
const rowNames = () =>
  screen
    .getAllByRole('gridcell')
    .map((cell) => cell.getAttribute('aria-label') ?? cell.textContent ?? '')
    .map((label) => label.replace(/: .*$/, ''));

const chipsOf = async () => within(await screen.findByRole('group', { name: 'Gruppen' }));

describe('the group choice of the programme guide', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('stands above the grid with the chips of the list', async () => {
    setup();
    renderApp('/tv?view=guide');
    const chips = await chipsOf();
    expect(chips.getAllByRole('button').map((chip) => chip.textContent)).toEqual([
      'Alle',
      'Sport',
      'Nachrichten',
    ]);
    expect(chips.getByRole('button', { name: 'Alle' })).toHaveAttribute('aria-pressed', 'true');
    await waitFor(() => expect(rowNames()).toEqual(['Eins', 'Zwei', 'Drei']));
    const grid = screen.getByRole('grid', { name: 'Programmführer' });
    const group = screen.getByRole('group', { name: 'Gruppen' });
    expect(group.compareDocumentPosition(grid) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('shows the group chosen by Enter, keeps the guide in the address and the focus on the chip', async () => {
    setup();
    const { router } = renderApp('/tv?view=guide');
    const chips = await chipsOf();
    await waitFor(() => expect(rowNames()).toEqual(['Eins', 'Zwei', 'Drei']));
    const sport = chips.getByRole('button', { name: 'Sport' });
    sport.focus();
    await userEvent.keyboard('{Enter}');
    await waitFor(() => expect(router.state.location.search).toEqual({ group: 9, view: 'guide' }));
    // The group from its first channel, in its own order.
    await waitFor(() => expect(rowNames()).toEqual(['Drei', 'Zwei']));
    expect(chips.getByRole('button', { name: 'Sport' })).toHaveAttribute('aria-pressed', 'true');
    // The focus stays on the chip: not into the grid, not lost to the page.
    await new Promise((resolve) => requestAnimationFrame(resolve));
    expect(chips.getByRole('button', { name: 'Sport' })).toHaveFocus();
    expect(screen.getByRole('link', { name: 'Senderliste' })).toHaveAttribute(
      'href',
      '/tv?group=9',
    );
  });

  it('walks the chips with ← and →; the arrows never reach the grid', async () => {
    setup();
    const { router } = renderApp('/tv?view=guide');
    const chips = await chipsOf();
    await waitFor(() => expect(rowNames()).toEqual(['Eins', 'Zwei', 'Drei']));
    chips.getByRole('button', { name: 'Alle' }).focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(chips.getByRole('button', { name: 'Sport' })).toHaveFocus();
    await userEvent.keyboard('{ArrowRight}');
    expect(chips.getByRole('button', { name: 'Nachrichten' })).toHaveFocus();
    // The last chip stays the last; ← goes back.
    await userEvent.keyboard('{ArrowRight}');
    expect(chips.getByRole('button', { name: 'Nachrichten' })).toHaveFocus();
    await userEvent.keyboard('{ArrowLeft}');
    expect(chips.getByRole('button', { name: 'Sport' })).toHaveFocus();
    await userEvent.keyboard('{ArrowDown}{ArrowUp}');
    expect(chips.getByRole('button', { name: 'Sport' })).toHaveFocus();
    // Walking is no choice.
    expect(router.state.location.search).toEqual({ view: 'guide' });
  });

  it('closes the guide on Escape from a chip into the list of the group chosen', async () => {
    setup();
    const { router } = renderApp('/tv?view=guide');
    const chips = await chipsOf();
    await userEvent.click(chips.getByRole('button', { name: 'Nachrichten' }));
    await waitFor(() => expect(router.state.location.search).toEqual({ group: 7, view: 'guide' }));
    chips.getByRole('button', { name: 'Nachrichten' }).focus();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(router.state.location.search).toEqual({ group: 7 }));
    expect(router.state.location.pathname).toBe('/tv');
    expect(await screen.findByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
  });

  it('keeps the chips over an empty «Favoriten» with the sentence of the list', async () => {
    setup();
    renderApp('/tv?favorites=1&view=guide');
    const chips = await chipsOf();
    expect(chips.getAllByRole('button').map((chip) => chip.textContent)).toEqual([
      'Favoriten',
      'Alle',
      'Sport',
      'Nachrichten',
    ]);
    expect(
      await screen.findByText('Noch keine Favoriten. Markiere einen Sender mit dem Stern.'),
    ).toBeVisible();
    expect(screen.queryByRole('grid')).toBeNull();
  });

  it('is the same with a recording folder', async () => {
    recordingsApi({
      channels: twoGroups.channels,
      routes: {
        'GET /live/channels': () => json(twoGroups),
        'GET /live/guide': () => json({ channels: [] }),
      },
    });
    const { router } = renderApp('/tv?view=guide');
    expect(await screen.findByRole('link', { name: 'Aufnahmen' })).toBeVisible();
    const chips = await chipsOf();
    await userEvent.click(chips.getByRole('button', { name: 'Sport' }));
    await waitFor(() => expect(router.state.location.search).toEqual({ group: 9, view: 'guide' }));
    await waitFor(() => expect(rowNames()).toEqual(['Drei', 'Zwei']));
  });
});
