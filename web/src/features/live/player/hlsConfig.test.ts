import { describe, expect, it } from 'vitest';
import { liveHlsConfig } from './hlsConfig';
import { liveCodecs } from './capabilities';

// AK-L-088: the settings of hls.js for live TV, value by value (05 section 5.3).
describe('liveHlsConfig', () => {
  it('has the values of the concept without time shift', () => {
    expect(liveHlsConfig({ startPosition: 4.5 })).toEqual({
      startPosition: 4.5,
      liveSyncDurationCount: 2,
      lowLatencyMode: false,
      startFragPrefetch: true,
      maxLiveSyncPlaybackRate: 1,
      maxBufferLength: 12,
      maxMaxBufferLength: 12,
      backBufferLength: 30,
      liveMaxLatencyDurationCount: 4,
    });
  });

  it('never jumps to the edge with time shift and starts at the edge without a start', () => {
    const config = liveHlsConfig({ timeShift: true });
    expect(config.liveMaxLatencyDurationCount).toBe(Infinity);
    expect(config.startPosition).toBe(-1);
  });
});

// T-14: the browser says honestly what it plays in TS segments through the slim build.
describe('liveCodecs', () => {
  const platform = (supported: string[], canPlay: string[] = [], classicMse = true) => ({
    canPlayType: (type: string) => (canPlay.includes(type) ? 'maybe' : ''),
    isTypeSupported: (type: string) => supported.includes(type),
    classicMse,
  });
  const h264 = 'video/mp4; codecs="avc1.64001F"';
  const aac = 'audio/mp4; codecs="mp4a.40.2"';

  it('reports H.264 and AAC through hls.js, never HEVC, AC-3 or interlace', () => {
    const caps = liveCodecs(
      platform([h264, aac, 'video/mp4; codecs="hvc1.2.4.L120.90"', 'audio/mp4; codecs="ac-3"']),
    );
    expect(caps).toEqual({ hls: 'mse', video: ['h264'], audio: ['aac'] });
  });

  it('adds MPEG audio only when the browser plays it', () => {
    expect(liveCodecs(platform([h264, aac, 'audio/mpeg'])).audio).toEqual(['aac', 'mp3']);
  });

  it('lets the iPhone player read AC-3 itself (built, not checked)', () => {
    const caps = liveCodecs(
      platform([], ['application/vnd.apple.mpegurl', h264, aac, 'audio/mp4; codecs="ac-3"'], false),
    );
    expect(caps).toEqual({ hls: 'native', video: ['h264'], audio: ['aac', 'ac3'] });
  });
});
