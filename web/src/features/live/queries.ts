import type { components } from '@slouchcat/api-client';
import { queryOptions, useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { api, request } from '@/api/client';
import type { PagedSource } from '@/lib/pagedList';
import type { LiveQueryParams } from './search';

// The viewer's API calls of live TV (contract 1.46.0, concept 28 08 section 3); since contract
// 1.49.0 (stage 2) the channels come with what runs now and next (`now=true`). Every call answers
// 404 without the effective right «Live-TV» (rule 12: the server decides, never 403); the pages
// show «Nicht gefunden» then.

export type LiveChannel = components['schemas']['LiveChannel'];
export type LiveChannelPage = components['schemas']['LiveChannelPage'];
export type LiveChannelFacets = components['schemas']['LiveChannelFacets'];
export type LiveHome = components['schemas']['LiveHome'];

export const liveKeys = {
  all: ['live'] as const,
  home: ['live', 'home'] as const,
  channels: ['live', 'channels'] as const,
  facets: ['live', 'facets'] as const,
  favorites: ['live', 'favorites'] as const,
  channel: (id: number) => ['live', 'channel', id] as const,
};

/** LS-01 in one request: the recent channels and the favourites. */
export const liveHomeQuery = queryOptions({
  queryKey: liveKeys.home,
  queryFn: ({ signal }): Promise<LiveHome> => request(api.GET('/live/home', { signal })),
});

/** The channels of a filter as a list operation: read page by page as the list scrolls. */
export const liveChannelsSource = (
  params: LiveQueryParams,
): PagedSource<LiveChannelPage, LiveChannel> => ({
  key: [...liveKeys.channels, params],
  fetch: (offset, limit, signal) =>
    request(
      api.GET('/live/channels', {
        params: { query: { ...params, offset, limit, now: true } },
        signal,
      }),
    ),
  items: (page) => page.items,
  total: (page) => page.total,
  id: (channel) => channel.id,
});

/** Every channel of a filter at once (the player's zapping list), at most `limit`. */
export const liveChannelListQuery = (params: LiveQueryParams, limit = 200) =>
  queryOptions({
    queryKey: [...liveKeys.channels, 'all', params, limit] as const,
    queryFn: ({ signal }): Promise<LiveChannelPage> =>
      request(
        api.GET('/live/channels', { params: { query: { ...params, limit, now: true } }, signal }),
      ),
  });

export const liveFacetsQuery = (params: LiveQueryParams) =>
  queryOptions({
    queryKey: [...liveKeys.facets, params] as const,
    queryFn: ({ signal }): Promise<LiveChannelFacets> =>
      request(api.GET('/live/channels/facets', { params: { query: params }, signal })),
  });

export const liveFavoritesQuery = queryOptions({
  queryKey: liveKeys.favorites,
  queryFn: ({ signal }): Promise<LiveChannel[]> => request(api.GET('/live/favorites', { signal })),
});

const readChannel = (id: number, signal: AbortSignal): Promise<LiveChannel> =>
  request(api.GET('/live/channels/{channelId}', { params: { path: { channelId: id } }, signal }));

export const liveChannelQuery = (id: number) =>
  queryOptions({
    queryKey: liveKeys.channel(id),
    queryFn: ({ signal }) => readChannel(id, signal),
    retry: false,
  });

/** The channel of a reminder that fires: read when its band comes, never an older answer. */
export const reminderChannelQuery = (id: number, notificationId: number) =>
  queryOptions({
    queryKey: [...liveKeys.channel(id), 'reminder', notificationId] as const,
    queryFn: ({ signal }) => readChannel(id, signal),
    retry: false,
  });

/** Sets the favourite mark of a channel in every cached list, so the heart turns at once. */
function markFavorite(client: QueryClient, channelId: number, favorite: boolean): void {
  const mark = (channel: LiveChannel) =>
    channel.id === channelId ? { ...channel, favorite } : channel;
  client.setQueriesData<unknown>({ queryKey: liveKeys.all }, (data: unknown) => {
    if (Array.isArray(data)) return (data as LiveChannel[]).map(mark);
    if (data && typeof data === 'object') {
      const value = data as Partial<LiveChannelPage & LiveHome & LiveChannel>;
      if (Array.isArray(value.items)) return { ...value, items: value.items.map(mark) };
      if (Array.isArray(value.recent) && Array.isArray(value.favorites)) {
        return { ...value, recent: value.recent.map(mark), favorites: value.favorites.map(mark) };
      }
      if (value.id === channelId) return { ...value, favorite };
    }
    return data;
  });
}

/** Adds or removes a favourite; the heart turns at once and turns back when the server refuses. */
export function useLiveFavorite() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ channelId, favorite }: { channelId: number; favorite: boolean }) =>
      request(
        favorite
          ? api.PUT('/live/favorites/{channelId}', { params: { path: { channelId } } })
          : api.DELETE('/live/favorites/{channelId}', { params: { path: { channelId } } }),
      ),
    onMutate: ({ channelId, favorite }) => markFavorite(client, channelId, favorite),
    onError: (_error, { channelId, favorite }) => markFavorite(client, channelId, !favorite),
    onSettled: () =>
      Promise.all([
        client.invalidateQueries({ queryKey: liveKeys.favorites }),
        client.invalidateQueries({ queryKey: liveKeys.home }),
        client.invalidateQueries({ queryKey: liveKeys.channels }),
        client.invalidateQueries({ queryKey: liveKeys.facets }),
      ]),
  });
}

/** Puts the favourites in a new order (the complete list of their ids), at once on screen. */
export function useLiveFavoriteOrder() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (channelIds: number[]) =>
      request(api.PUT('/live/favorites', { body: { channelIds } })),
    onMutate: (channelIds) => {
      const before = client.getQueryData(liveFavoritesQuery.queryKey);
      if (before) {
        const byId = new Map(before.map((channel) => [channel.id, channel]));
        client.setQueryData(
          liveFavoritesQuery.queryKey,
          channelIds.flatMap((id) => byId.get(id) ?? []),
        );
      }
      return { before };
    },
    onError: (_error, _ids, context) => {
      if (context?.before) client.setQueryData(liveFavoritesQuery.queryKey, context.before);
    },
    onSettled: () =>
      Promise.all([
        client.invalidateQueries({ queryKey: liveKeys.favorites }),
        client.invalidateQueries({ queryKey: liveKeys.home }),
      ]),
  });
}

/** «Liste leeren» of the row «Zuletzt gesehen». */
export function useClearLiveRecent() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => request(api.DELETE('/live/recent')),
    onSuccess: () => client.invalidateQueries({ queryKey: liveKeys.home }),
  });
}
