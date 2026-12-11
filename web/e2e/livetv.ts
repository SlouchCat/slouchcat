import type { APIRequestContext, Page } from '@playwright/test';
import { CSRF } from './catalog';
import { expect } from './fixtures';

// Shared by the e2e specs of /admin/tv (concept 31, build plan B.32): a list file of channels
// whose addresses use the reserved name `.example`, so nothing is ever received, and the clean-up
// of what a run stored.

/** A list of three channels in two groups. */
export const E2E_LIST = [
  '#EXTM3U',
  '#EXTINF:-1 tvg-id="e2e.eins" tvg-chno="901" group-title="E2E Nachrichten",E2E Eins',
  'https://tv.example/eins.ts',
  '#EXTINF:-1 tvg-id="e2e.zwei" tvg-chno="902" group-title="E2E Nachrichten",E2E Zwei',
  'https://tv.example/zwei.ts',
  '#EXTINF:-1 tvg-id="e2e.drei" tvg-chno="903" group-title="E2E Sport",E2E Drei',
  'https://tv.example/drei.ts',
  '',
].join('\n');

/** Removes the sources whose name starts with «E2E », whatever a failed run left behind. */
export async function removeSources(owner: APIRequestContext): Promise<void> {
  const response = await owner.get('/api/v1/admin/live/sources');
  expect(response.status(), await response.text()).toBe(200);
  const { sources } = (await response.json()) as { sources: { id: number; name: string }[] };
  for (const source of sources.filter((item) => item.name.startsWith('E2E '))) {
    await owner.delete(`/api/v1/admin/live/sources/${source.id}`, { headers: CSRF });
  }
}

/** Uploads E2E_LIST as a list from a file named `name`; returns the new source's id. */
export async function addListFile(owner: APIRequestContext, name: string): Promise<number> {
  const response = await owner.post('/api/v1/admin/live/sources/file', {
    headers: CSRF,
    multipart: {
      name,
      file: { name: 'e2e-liste.m3u', mimeType: 'audio/x-mpegurl', buffer: Buffer.from(E2E_LIST) },
    },
  });
  expect(response.status(), await response.text()).toBe(201);
  return ((await response.json()) as { id: number }).id;
}

/** What the viewer pages asked of the HLS playlist (mockPlaylist). */
export interface PlaylistRequests {
  /** The channel ids in the order asked. */
  channels: number[];
  /** The `X-Slouchcat-Player` value of each request. */
  players: (string | undefined)[];
}

/** The answer of the mocked playlist: a status and a problem body. */
export interface PlaylistAnswer {
  status: number;
  body: Record<string, unknown>;
}

/**
 * Answers every HLS playlist request of the page with what `answer` returns for the channel,
 * instead of the server (B.32: e2e plays nothing); records the channels and the player header.
 */
export async function mockPlaylist(
  page: Page,
  answer: (channelId: number) => PlaylistAnswer,
): Promise<PlaylistRequests> {
  const requests: PlaylistRequests = { channels: [], players: [] };
  await page.route('**/api/v1/live/channels/*/hls/index.m3u8', async (route) => {
    const request = route.request();
    const channelId = Number(/\/channels\/(\d+)\//.exec(request.url())?.[1]);
    requests.channels.push(channelId);
    requests.players.push(request.headers()['x-slouchcat-player']);
    const { status, body } = answer(channelId);
    await route.fulfill({
      status,
      contentType: 'application/problem+json',
      body: JSON.stringify({ title: 'e2e', status, ...body }),
    });
  });
  return requests;
}
