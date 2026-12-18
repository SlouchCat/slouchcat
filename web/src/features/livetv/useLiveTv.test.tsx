import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { PLAYER_HEADER, type LiveEngine, type LiveEngineFactory } from './engine';
import { useLiveTv } from './useLiveTv';

// The pause over the server names the player the engine's requests name (W1): the platform's own
// HLS player (iPhone, iPad) sends no `X-Slouchcat-Player`, so the server keys its playlist to the
// session; a pause control with the header found no pause there (404).

const channels = { all: [{ id: 7, number: 1 }], ring: [{ id: 7, number: 1 }] };

function engineFactory(player: string | null): LiveEngineFactory {
  return () =>
    Promise.resolve({
      player,
      load: () => {},
      stop: () => {},
      pause: () => {},
      resume: () => {},
      live: () => {},
      goLive: () => {},
      destroy: () => {},
    } satisfies LiveEngine);
}

/** Pauses channel 7 and returns the player header of the pause control (null: none). */
async function pauseHeader(player: string | null): Promise<string | null> {
  const requests: Request[] = [];
  vi.stubGlobal('fetch', (input: Request) => {
    requests.push(input);
    return Promise.resolve(
      new Response(JSON.stringify({ state: 'paused', behindSeconds: 0, storedSeconds: 0 }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    );
  });
  const video = { current: document.createElement('video') };
  const engine = engineFactory(player);
  const onChoose = () => {};
  const { result, unmount } = renderHook(() =>
    useLiveTv(video, { channelId: 7, channels, onChoose, engine }),
  );
  await waitFor(() => expect(result.current.state.channelId).toBe(7));
  act(() => {
    result.current.playback.onPicture();
    result.current.playback.pause();
  });
  await waitFor(() => expect(requests).toHaveLength(1));
  const [request] = requests;
  expect(request?.url).toMatch(/\/live\/channels\/7\/pause$/);
  unmount();
  return request?.headers.get(PLAYER_HEADER) ?? null;
}

describe('the pause control of a player instance', () => {
  afterEach(() => vi.unstubAllGlobals());

  it("names no player on the platform's own HLS player", async () => {
    expect(await pauseHeader(null)).toBeNull();
  });

  it('names the player of hls.js', async () => {
    expect(await pauseHeader('player-1')).toBe('player-1');
  });
});
