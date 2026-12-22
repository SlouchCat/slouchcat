import { QueryClient } from '@tanstack/react-query';
import { createMemoryHistory } from '@tanstack/react-router';
import { describe, expect, it } from 'vitest';
import { createAppRouter } from './router';

// The routes under «Fernsehen» (concept 32, 14.4): `/tv/recordings` is a page with the app's
// header, `/tv/$channelId` the channel in full screen without it. The static part `recordings`
// must win over the channel's parameter, or the page would open as a channel «recordings».

const leafOf = (path: string) => {
  const router = createAppRouter(new QueryClient(), createMemoryHistory({ initialEntries: ['/'] }));
  return router.matchRoutes(path).at(-1)?.routeId;
};

describe('the routes under /tv', () => {
  it('opens «Aufnahmen» for /tv/recordings, not a channel', () => {
    expect(leafOf('/tv/recordings')).toBe('/_authed/_active/_chrome/tv/recordings');
  });

  it('opens a recording and the episodes of a series under /tv/recordings (B5)', () => {
    expect(leafOf('/tv/recordings/01JABCDEFGHJKMNPQRSTVWXYZ0')).toBe(
      '/_authed/_active/_chrome/tv/recordings/$recordingId',
    );
    expect(leafOf('/tv/recordings/series/0123456789abcdef0123456789abcdef')).toBe(
      '/_authed/_active/_chrome/tv/recordings/series/$seriesKey',
    );
  });

  it('plays a recording full screen under /tv/recordings, not a channel (B7)', () => {
    expect(leafOf('/tv/recordings/01JABCDEFGHJKMNPQRSTVWXYZ0/play')).toBe(
      '/_authed/_active/tv/recordings/$recordingId/play',
    );
  });

  it('still opens a channel for /tv/<id> and the list for /tv', () => {
    expect(leafOf('/tv/7')).toBe('/_authed/_active/tv/$channelId');
    expect(leafOf('/tv')).toBe('/_authed/_active/_chrome/tv');
  });
});
