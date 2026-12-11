import type { components } from '@slouchcat/api-client';
import { queryOptions } from '@tanstack/react-query';
import { api, apiUrl, request } from '@/api/client';

// Watching TV (concept 31, 11.1 and 11.5; contract 1.59.0): the channels the active profile may
// watch, by number, and the HLS playlist the browser plays (11.3). The server decides what is
// listed and what plays (rule 12); the client shows its answers.

export type LiveChannel = components['schemas']['LiveChannel'];
export type LiveChannelList = components['schemas']['LiveChannelList'];
export type LiveChannelRef = components['schemas']['LiveChannelRef'];

/** The channel list, loaded once when «Fernsehen» opens (11.1). */
export const liveTvChannelsQuery = queryOptions({
  queryKey: ['live', 'channels'],
  queryFn: ({ signal }): Promise<LiveChannelList> => request(api.GET('/live/channels', { signal })),
  staleTime: 60_000,
});

/** The live playlist of a channel for the browser (`getLiveHlsPlaylist`); no secret in it (K31-S-01). */
export const liveHlsUrl = (channelId: number): string =>
  apiUrl(`/live/channels/${channelId}/hls/index.m3u8`);

/** The channels of `group` in list order; undefined: every channel («Alle»). */
export const channelsOf = (
  channels: readonly LiveChannel[],
  group: string | undefined,
): LiveChannel[] =>
  group === undefined ? [...channels] : channels.filter((channel) => channel.group === group);
