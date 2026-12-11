import type { components, paths } from '@slouchcat/api-client';
import { queryOptions } from '@tanstack/react-query';
import { api, request } from '@/api/client';

// The TV administration (concept 31, 11.6; contract 1.59.0): the sources with their reception
// slots, the channels of every source, the settings. An address never comes back; a source
// carries its origin, the runtime state and, while disturbed, the problem class.

export type LiveSource = components['schemas']['LiveSource'];
export type LiveSourceCreate = components['schemas']['LiveSourceCreate'];
export type LiveSourceUpdate = components['schemas']['LiveSourceUpdate'];
export type LiveAdminChannel = components['schemas']['LiveAdminChannel'];
export type LiveSettings = components['schemas']['LiveSettings'];

/** The narrowing of `listLiveAdminChannels`: source, search text, filter. */
export type LiveChannelFilter = NonNullable<
  paths['/admin/live/channels']['get']['parameters']['query']
>;
export type LiveChannelFilterKind = NonNullable<LiveChannelFilter['filter']>;

export const liveTvKeys = { all: ['admin', 'live'] as const };

export const liveSourcesQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'sources'],
  queryFn: ({ signal }): Promise<LiveSource[]> =>
    request(api.GET('/admin/live/sources', { signal })).then((list) => list.sources),
});

/** Every channel of the filter, ordered by number (the server sorts). */
export const liveChannelsQuery = (filter: LiveChannelFilter) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'channels', filter],
    queryFn: ({ signal }): Promise<LiveAdminChannel[]> =>
      request(api.GET('/admin/live/channels', { params: { query: filter }, signal })).then(
        (list) => list.channels,
      ),
  });

export const liveSettingsQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'settings'],
  queryFn: ({ signal }): Promise<LiveSettings> =>
    request(api.GET('/admin/live/settings', { signal })),
});

export const createLiveSource = (body: LiveSourceCreate): Promise<LiveSource> =>
  request(api.POST('/admin/live/sources', { body }));

export const updateLiveSource = (sourceId: number, body: LiveSourceUpdate): Promise<LiveSource> =>
  request(api.PATCH('/admin/live/sources/{sourceId}', { params: { path: { sourceId } }, body }));

export const deleteLiveSource = (sourceId: number) =>
  request(api.DELETE('/admin/live/sources/{sourceId}', { params: { path: { sourceId } } }));
