import { describe, expect, it } from 'vitest';
import { TV_FAVORITES } from '@/app/paths';
import type { MediaPlatform } from '../player/capabilities';
import { channelsOf, liveCodecs, liveHlsUrl, shownGroupOf, type LiveChannel } from './queries';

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

describe('groups of the channel list', () => {
  const channel = (id: number, groupIds: number[], favorite = false): LiveChannel => ({
    id,
    name: `Sender ${id}`,
    number: id,
    groupIds,
    scarce: false,
    favorite,
  });
  const channels = [channel(1, [7]), channel(2, [7, 9], true), channel(3, [9]), channel(4, [])];
  // The server's order of each group (package 12): «Sport» puts 3 before 2.
  const groups = [
    { id: 9, name: 'Sport', channelIds: [3, 2] },
    { id: 7, name: 'Nachrichten', channelIds: [1, 2] },
  ];

  it('shows a group in the order of the server, «Alle» and «Favoriten» by number', () => {
    expect(channelsOf(channels, 7, groups).map((entry) => entry.id)).toEqual([1, 2]);
    expect(channelsOf(channels, 9, groups).map((entry) => entry.id)).toEqual([3, 2]);
    expect(channelsOf(channels, undefined, groups).map((entry) => entry.id)).toEqual([1, 2, 3, 4]);
    expect(channelsOf(channels, TV_FAVORITES, groups).map((entry) => entry.id)).toEqual([2]);
  });

  it('decides nothing itself: a group holds what the server names, nothing else', () => {
    // A channel naming the group in its groupIds but missing in channelIds is not in it; an id
    // the list does not have is left out.
    const named = [{ id: 7, name: 'Nachrichten', channelIds: [2, 99] }];
    expect(channelsOf(channels, 7, named).map((entry) => entry.id)).toEqual([2]);
    expect(channelsOf(channels, 5, named)).toEqual([]);
  });

  it('falls back to «Alle» for a group the list does not have', () => {
    expect(shownGroupOf(9, groups)).toBe(9);
    expect(shownGroupOf(8, groups)).toBeUndefined();
    expect(shownGroupOf(TV_FAVORITES, groups)).toBe(TV_FAVORITES);
    expect(shownGroupOf(undefined, groups)).toBeUndefined();
  });
});
