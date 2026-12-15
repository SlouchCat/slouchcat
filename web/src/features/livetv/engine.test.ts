import { describe, expect, it, vi } from 'vitest';
import { failureOf, LIVE_HLS_CONFIG, newPlayerId, PLAYER_HEADER, playerXhrSetup } from './engine';

describe('the live setting of hls.js (11.3)', () => {
  it('starts two segments before the end and catches up within the band of 11.1', () => {
    expect(LIVE_HLS_CONFIG.liveSyncDurationCount).toBe(2);
    expect(LIVE_HLS_CONFIG.maxLiveSyncPlaybackRate).toBeGreaterThan(1);
    expect(LIVE_HLS_CONFIG.maxLiveSyncPlaybackRate).toBeLessThanOrEqual(1.03);
    expect(LIVE_HLS_CONFIG.liveMaxLatencyDurationCount).toBeGreaterThan(
      LIVE_HLS_CONFIG.liveSyncDurationCount,
    );
    expect(LIVE_HLS_CONFIG.lowLatencyMode).toBe(false);
  });

  it('keeps the buffer small', () => {
    expect(LIVE_HLS_CONFIG.maxBufferLength).toBeLessThanOrEqual(LIVE_HLS_CONFIG.maxMaxBufferLength);
    expect(LIVE_HLS_CONFIG.maxMaxBufferLength).toBeLessThanOrEqual(30);
  });

  it('leaves the attempts after a refused playlist to the page (5.7, B.12)', () => {
    expect(LIVE_HLS_CONFIG.manifestLoadPolicy.default.errorRetry).toBeNull();
    expect(LIVE_HLS_CONFIG.manifestLoadPolicy.default.timeoutRetry).toBeNull();
  });

  it("waits for the server's answer to a cold start before it gives up", () => {
    // The server waits up to 10 s for a start point and then up to 10 s for the first segment.
    const policy = LIVE_HLS_CONFIG.manifestLoadPolicy.default;
    expect(policy.maxTimeToFirstByteMs).toBeGreaterThan(20_000);
    expect(policy.maxLoadTimeMs).toBeGreaterThan(policy.maxTimeToFirstByteMs);
  });
});

describe('the player header', () => {
  it('is a random value of the contract pattern per player instance', () => {
    const first = newPlayerId();
    expect(first).toMatch(/^[A-Za-z0-9_-]{1,64}$/);
    expect(newPlayerId()).not.toBe(first);
  });

  it('goes on every request of hls.js after it is opened', () => {
    const calls: string[] = [];
    const xhr = {
      open: vi.fn((method: string, url: string) => calls.push(`open ${method} ${url}`)),
      setRequestHeader: vi.fn((name: string, value: string) => calls.push(`${name}: ${value}`)),
    };
    playerXhrSetup('player-1')(
      xhr as unknown as XMLHttpRequest,
      '/api/v1/live/channels/3/hls/seg/7',
    );
    expect(calls).toEqual([
      'open GET /api/v1/live/channels/3/hls/seg/7',
      `${PLAYER_HEADER}: player-1`,
    ]);
  });
});

describe('failureOf', () => {
  const xhrWith = (body: string) => {
    const xhr = Object.create(XMLHttpRequest.prototype) as XMLHttpRequest;
    Object.defineProperty(xhr, 'responseType', { value: 'text' });
    Object.defineProperty(xhr, 'responseText', { value: body });
    return xhr;
  };

  it('reads the status and the problem of a refused playlist', () => {
    const body = JSON.stringify({ code: 'live_slots_busy', channels: [{ id: 4, name: 'Vier' }] });
    expect(failureOf({ code: 409 }, xhrWith(body))).toEqual({
      status: 409,
      code: 'live_slots_busy',
      channels: [{ id: 4, name: 'Vier' }],
    });
  });

  it('has no status without an answer', () => {
    expect(failureOf({ code: 0 }, undefined)).toEqual({});
    expect(failureOf(undefined, null)).toEqual({});
  });
});
