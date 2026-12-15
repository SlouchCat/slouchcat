import { describe, expect, it } from 'vitest';
import type { MediaPlatform } from '../player/capabilities';
import { liveCodecs, liveHlsUrl } from './queries';

const h264 = 'video/mp4; codecs="avc1.64001F"';
const hevc = 'video/mp4; codecs="hvc1.2.4.L120.90"';

const platform = (types: string[]): MediaPlatform => ({
  canPlayType: (type) => (types.includes(type) ? 'maybe' : ''),
  isTypeSupported: (type) => types.includes(type),
  classicMse: true,
});

describe('live codecs', () => {
  it('names hevc only when the capability probe finds it', () => {
    expect(liveCodecs(platform([h264]))).toBe('h264,aac');
    expect(liveCodecs(platform([h264, hevc]))).toBe('h264,hevc,aac');
  });

  it('leaves out a decoder the browser lacks', () => {
    expect(liveCodecs(platform([]))).toBe('aac');
  });
});

describe('live playlist address', () => {
  it('carries the codecs of the page and stays the same between calls', () => {
    const url = liveHlsUrl(7);
    expect(url).toMatch(/\/live\/channels\/7\/hls\/index\.m3u8\?codecs=[a-z0-9,]+$/);
    expect(url).toContain('aac');
    expect(liveHlsUrl(7)).toBe(url);
  });
});
