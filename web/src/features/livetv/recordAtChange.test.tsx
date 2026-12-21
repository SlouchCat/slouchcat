import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { json, renderApp } from '@/test/api';
import { channel, recording, recordingsApi } from '@/test/recordings';

// «Aufnehmen» right after a change of programme (H-1 of the final review of the web guide): the
// page's clock ticks every 15 s, so at 20:15:05 it may still say 20:14:55. The key, the button and
// the dialog mean the programme that runs at the press, not the one just over.

const local = (hour: number, minute: number, second = 0) =>
  new Date(2026, 11, 21, hour, minute, second).getTime();
const programme = (title: string, start: number, end: number) => ({
  title,
  start: new Date(start).toISOString(),
  end: new Date(end).toISOString(),
});
const NEWS = programme('Abendnachrichten', local(19, 30), local(20, 15));
const FILM = programme('Spätfilm', local(20, 15), local(22, 0));

function setup() {
  return recordingsApi({
    channels: [channel(7, 'Sieben', { now: NEWS, next: FILM })],
    routes: {
      'GET /live/guide': () => json({ channels: [{ id: 7, programmes: [NEWS, FILM] }] }),
      'POST /live/recordings': () =>
        json(recording('n1', { kind: 'instant', state: 'recording', programme: FILM }), 201),
    },
  });
}

/** Ten seconds later the programme has changed, the page's clock has not ticked. */
const change = () => vi.setSystemTime(local(20, 15, 5));

async function recordsTheFilm(calls: ReturnType<typeof setup>['calls']) {
  const dialog = await screen.findByRole('dialog', { name: 'Sendung aufnehmen' });
  expect(within(dialog).getByText('Spätfilm')).toBeVisible();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Aufnehmen' }));
  expect(await screen.findByText('«Spätfilm» wird aufgenommen.')).toBeInTheDocument();
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(
    calls.filter((call) => call.method === 'POST').map(({ path, body }) => ({ path, body })),
  ).toEqual([{ path: '/live/recordings', body: { channelId: 7, instant: true } }]);
}

describe('«Aufnehmen» between a change of programme and the next tick of the page', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(local(20, 14, 55));
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it.each(['key', 'button'])('records the new programme in the player: %s', async (how) => {
    const { calls } = setup();
    renderApp('/tv/7');
    const button = await screen.findByRole('button', { name: 'Aufnehmen' });
    change();
    if (how === 'button') await userEvent.click(button);
    else {
      act(() => document.body.focus());
      await userEvent.keyboard('r');
    }
    await recordsTheFilm(calls);
  });

  it('records the new programme from the list of «Fernsehen»', async () => {
    const { calls } = setup();
    renderApp('/tv');
    const button = await screen.findByRole('button', { name: 'Sieben aufnehmen' });
    change();
    await userEvent.click(button);
    await recordsTheFilm(calls);
  });

  it.each([
    ['«Fernsehen»', '/tv?view=guide'],
    ['the player', '/tv/7'],
  ])('records a programme that just began from the guide of %s', async (_, path) => {
    const { calls } = setup();
    renderApp(path);
    if (path === '/tv/7') {
      await userEvent.click(await screen.findByRole('button', { name: 'Programmführer' }));
    }
    const cell = await screen.findByRole('gridcell', { name: /Spätfilm/ });
    act(() => cell.focus());
    change();
    await userEvent.keyboard('r');
    await recordsTheFilm(calls);
  });

  it('records a programme that just began from the choice at its cell', async () => {
    const { calls } = setup();
    renderApp('/tv?view=guide');
    const cell = await screen.findByRole('gridcell', { name: /Spätfilm/ });
    await userEvent.click(cell);
    const record = await screen.findByRole('menuitem', { name: /Aufnehmen/ });
    change();
    await userEvent.click(record);
    await recordsTheFilm(calls);
  });
});
