import { screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, renderApp, session } from '@/test/api';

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
      'Gerade ist hier kein Sender verfügbar; manche Sender gibt es nur im Heimnetz.',
    );
    expect(sentence.tagName).toBe('P');
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByRole('link', { name: 'Programmführer' })).toBeNull();
  });
});
