import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, session } from '@/test/api';

// A channel in full screen while its channel list fails (W6): only 404 means TV is not allowed;
// the net or a 5xx says what happened and offers «Nochmals», which asks for the list again.

const list = {
  channels: [{ id: 7, name: 'Sieben', number: 7, groupIds: [], scarce: false, favorite: false }],
  groups: [],
};

describe('the full screen when the channel list fails', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('reads «nicht erlaubt» for 404, without «Nochmals»', async () => {
    mockApi({
      'GET /auth/session': () => json({ ...session, liveTv: true }),
      'GET /live/channels': () => problem(404, 'not_found'),
    });
    renderApp('/tv/7');
    expect(
      await screen.findByText('Fernsehen ist für dieses Profil nicht freigegeben.'),
    ).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Nochmals' })).toBeNull();
  });

  it('offers «Nochmals» after another failure and asks for the list again', async () => {
    let answers = 0;
    const { calls } = mockApi({
      'GET /auth/session': () => json({ ...session, liveTv: true }),
      'GET /live/channels': () => {
        answers += 1;
        return answers === 1 ? problem(503, 'unavailable') : json(list);
      },
    });
    renderApp('/tv/7');
    const retry = await screen.findByRole('button', { name: 'Nochmals' });
    expect(screen.queryByText('Fernsehen ist für dieses Profil nicht freigegeben.')).toBeNull();
    await userEvent.setup().click(retry);
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Nochmals' })).toBeNull());
    expect(calls.filter((call) => call.path === '/live/channels')).toHaveLength(2);
    expect(screen.queryByText('Fernsehen ist für dieses Profil nicht freigegeben.')).toBeNull();
  });
});
