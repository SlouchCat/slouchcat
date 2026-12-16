import type { components, paths } from '@slouchcat/api-client';
import { queryOptions, type QueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { api, apiUrl, request } from '@/api/client';

// The TV administration (concept 31, 11.6; contract 1.59.0): the sources with their reception
// slots, the channels of every source, the settings. An address never comes back; a source
// carries its origin, the runtime state and, while disturbed, the problem class.

export type LiveSource = components['schemas']['LiveSource'];
export type LiveSourceCreate = components['schemas']['LiveSourceCreate'];
export type LiveSourceUpdate = components['schemas']['LiveSourceUpdate'];
export type LiveAdminChannel = components['schemas']['LiveAdminChannel'];
export type LiveSettings = components['schemas']['LiveSettings'];
export type LiveZapping = components['schemas']['LiveZapping'];
export type LiveAdminGroup = components['schemas']['LiveAdminGroup'];

/** The narrowing of `listLiveAdminChannels`: source, search text, filter. */
export type LiveChannelFilter = NonNullable<
  paths['/admin/live/channels']['get']['parameters']['query']
>;
export type LiveChannelFilterKind = NonNullable<LiveChannelFilter['filter']>;

export const liveTvKeys = { all: ['admin', 'live'] as const };

/** The viewer's queries of live TV (channel list, guide; features/livetv/queries.ts). */
const viewerLiveKey = ['live'] as const;

/**
 * Refreshes after a change in the TV administration: its own lists and the viewer's channel list
 * and guide, which would otherwise keep what they had for up to a minute (staleTime). Every
 * mutation of the administration refreshes through here.
 */
export const invalidateLiveTv = (queryClient: QueryClient): Promise<void> =>
  Promise.all([
    queryClient.invalidateQueries({ queryKey: liveTvKeys.all }),
    queryClient.invalidateQueries({ queryKey: viewerLiveKey }),
  ]).then(() => undefined);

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

export type LiveProbe = components['schemas']['LiveProbe'];
export type LiveSyncResult = components['schemas']['LiveSyncResult'];

/**
 * What an address is (9.1), without storing it. The address goes in the body only, never into a
 * URL or a query key.
 */
export const probeLiveSource = (address: string, signal?: AbortSignal): Promise<LiveProbe> =>
  request(api.POST('/admin/live/sources/probe', { body: { address }, signal }));

// openapi-fetch sends a FormData as it is (with the CSRF header of every call); its type knows the
// parts only as strings.
type FileUpload = components['schemas']['LiveSourceFileUpload'];
type FileUpdate = components['schemas']['LiveSourceFileUpdate'];

/** A list from an uploaded M3U file (B.19): no address, no sync. */
export const createLiveSourceFile = (name: string, file: File): Promise<LiveSource> => {
  const form = new FormData();
  form.append('name', name);
  form.append('file', file);
  return request(api.POST('/admin/live/sources/file', { body: form as unknown as FileUpload }));
};

/** A new version of a list from a file; `force` takes it although the protection rule refuses it. */
export const updateLiveSourceFile = (
  sourceId: number,
  file: File,
  force: boolean,
): Promise<LiveSyncResult> => {
  const form = new FormData();
  if (force) form.append('force', 'true');
  form.append('file', file);
  return request(
    api.PUT('/admin/live/sources/{sourceId}/file', {
      params: { path: { sourceId } },
      body: form as unknown as FileUpdate,
    }),
  );
};

/** Syncs a list by its address by hand (9.3); `force` is «Trotzdem übernehmen». */
export const refreshLiveSource = (sourceId: number, force: boolean): Promise<LiveSyncResult> =>
  request(
    api.POST('/admin/live/sources/{sourceId}/refresh', {
      params: { path: { sourceId } },
      body: force ? { force } : {},
    }),
  );

export type LiveChannelUpdate = components['schemas']['LiveChannelUpdate'];
export type LiveSettingsUpdate = components['schemas']['LiveSettingsUpdate'];

/** Changes one channel; absent fields keep their value (9.3, 11.6). */
export const updateLiveChannel = (
  channelId: number,
  body: LiveChannelUpdate,
): Promise<LiveAdminChannel> =>
  request(api.PATCH('/admin/live/channels/{channelId}', { params: { path: { channelId } }, body }));

/** A change of several channels at once (`updateLiveChannels`). */
export type LiveChannelsChange =
  { enabled: boolean } | { keepWarm: boolean } | { addGroupId: number } | { removeGroupId: number };

/**
 * The most ids one `updateLiveChannels` request takes: `LiveChannelsUpdate.ids.maxItems` in
 * api/openapi.yaml (the server answers 422 above it). A source can have tens of thousands of
 * channels, so a longer selection goes in parts of this size.
 */
export const LIVE_CHANNELS_PER_REQUEST = 5000;

/**
 * A change of several channels that failed after earlier parts were stored: `stored` of `total`
 * ids went through, `cause` is the refusal of the next part.
 */
export class LiveChannelsPartlyStored extends Error {
  constructor(
    readonly stored: number,
    readonly total: number,
    readonly cause: unknown,
  ) {
    super('updateLiveChannels stopped after a stored part', { cause });
    this.name = 'LiveChannelsPartlyStored';
  }
}

/** The refusal behind a failed change of several channels, for the existing error texts. */
export const liveChannelsCause = (error: unknown): unknown =>
  error instanceof LiveChannelsPartlyStored ? error.cause : error;

/**
 * The text of a failed change of several channels: `message` names the refusal; after a stored
 * part the text says how many went through, so it never reads as if nothing changed.
 */
export const liveChannelsFailure = (
  t: TFunction,
  error: unknown,
  message: (cause: unknown) => string,
): string =>
  error instanceof LiveChannelsPartlyStored
    ? t('admin.tv.channels.bulkPartlyStored', {
        message: message(error.cause),
        stored: error.stored,
        total: error.total,
      })
    : message(error);

/**
 * Switches several channels on or off, keeps them warm, or puts them into a group or takes them
 * out of it, at once; the number of channels changed. More ids than one request takes go in
 * parts of LIVE_CHANNELS_PER_REQUEST, one after the other in the given order: adding to a group
 * orders the new members by number within one request only, so parallel parts could store them
 * out of order. The first refusal stops; after a stored part it comes as LiveChannelsPartlyStored.
 * No ids send nothing (the contract wants at least one).
 */
export const updateLiveChannels = async (
  ids: readonly number[],
  change: LiveChannelsChange,
): Promise<number> => {
  let updated = 0;
  for (let start = 0; start < ids.length; start += LIVE_CHANNELS_PER_REQUEST) {
    const part = ids.slice(start, start + LIVE_CHANNELS_PER_REQUEST);
    try {
      // One part after the other, never in parallel (see above).
      const result = await request(
        api.PATCH('/admin/live/channels', { body: { ids: part, ...change } }),
      );
      updated += result.updated;
    } catch (error) {
      if (start === 0) throw error;
      throw new LiveChannelsPartlyStored(start, ids.length, error);
    }
  }
  return updated;
};

export const updateLiveSettings = (body: LiveSettingsUpdate): Promise<LiveSettings> =>
  request(api.PATCH('/admin/live/settings', { body }));

// Network grants (concept 31, 8.4): a source names the multicast groups and the addresses in the
// home network it needs; nothing of it is fetched or joined before the administrator grants it.

export type LiveGrant = components['schemas']['LiveGrant'];
export type LiveGrantKind = components['schemas']['LiveGrantKind'];
export type LiveGrantOverview = components['schemas']['LiveGrantOverview'];
export type LiveGrantProposal = components['schemas']['LiveGrantProposal'];
export type LiveGrantTarget = components['schemas']['LiveGrantTarget'];
export type LiveMulticast = components['schemas']['LiveMulticast'];

/** The open proposals of every source per kind and every decided grant. */
export const liveGrantsQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'grants'],
  queryFn: ({ signal }): Promise<LiveGrantOverview> =>
    request(api.GET('/admin/live/grants', { signal })),
});

/** Whether the multicast companion answers, and the interfaces it allows (8.2, 8.3). */
export const liveMulticastQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'multicast'],
  queryFn: ({ signal }): Promise<LiveMulticast> =>
    request(api.GET('/admin/live/multicast', { signal })),
});

/** Grants or refuses the open proposal of one kind; `iface` overrides a multicast interface. */
export const decideLiveGrants = (
  sourceId: number,
  kind: LiveGrantKind,
  decision: 'grant' | 'refuse',
  iface?: string,
) =>
  request(
    api.POST('/admin/live/sources/{sourceId}/grants', {
      params: { path: { sourceId } },
      body: { kind, decision, ...(iface ? { interface: iface } : {}) },
    }),
  );

/** Revokes a grant; a refused one is removed, so its target is proposed again. */
export const revokeLiveGrant = (grantId: number) =>
  request(api.DELETE('/admin/live/grants/{grantId}', { params: { path: { grantId } } }));

// Programme data (concept 31, 13 and 11.6): the programme sources with their last fetch, the
// counts of the mappings and the work list of the suggestions. A mapping is what the server
// stores; the administration only confirms, picks another candidate or says «Keine».

export type LiveEpgOverview = components['schemas']['LiveEpgOverview'];
export type LiveEpgSource = components['schemas']['LiveEpgSource'];
export type LiveEpgSuggestion = components['schemas']['LiveEpgSuggestion'];
export type LiveEpgCandidate = components['schemas']['LiveEpgCandidate'];

export const liveEpgQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'epg'],
  queryFn: ({ signal }): Promise<LiveEpgOverview> =>
    request(api.GET('/admin/live/epg', { signal })),
});

/** Maps a channel to a channel of a programme source; null is «Keine» (no programme data). */
export const setLiveChannelEpg = (
  channelId: number,
  target: Pick<LiveEpgCandidate, 'epgSourceId' | 'epgChannelId'> | null,
): Promise<LiveAdminChannel> =>
  request(
    api.PUT('/admin/live/channels/{channelId}/epg', {
      params: { path: { channelId } },
      body: target ? { epgSourceId: target.epgSourceId, epgChannelId: target.epgChannelId } : {},
    }),
  );

/** «Jetzt aktualisieren»: the server starts loading every programme source; it answers first. */
export const refreshLiveEpg = () => request(api.POST('/admin/live/epg/refresh', {}));

/**
 * «Aktualisieren» of one programme source: the server queues a load of this source alone and
 * answers first; a second press while it waits or runs queues nothing (`LiveEpgSource.load`).
 */
export const refreshLiveEpgSource = (sourceId: number) =>
  request(
    api.POST('/admin/live/epg/sources/{sourceId}/refresh', { params: { path: { sourceId } } }),
  );

export type LiveEpgChannelHit = components['schemas']['LiveEpgChannelHit'];

/** The shortest search text `searchLiveEpgChannels` takes (after trimming). */
export const EPG_SEARCH_MIN = 2;

/**
 * «Anderer …» (13.3 point 3): the channels of the programme data whose id or display name is
 * like `q`, the most similar first, each with its programme source and what runs there now.
 */
export const liveEpgSearchQuery = (q: string) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'epg', 'search', q],
    queryFn: ({ signal }): Promise<LiveEpgChannelHit[]> =>
      request(api.GET('/admin/live/epg/channels', { params: { query: { q } }, signal })).then(
        (hits) => hits.channels,
      ),
    enabled: q.length >= EPG_SEARCH_MIN,
    staleTime: 30_000,
  });

// The overview (concept 31, 11.6 and 17.3): the state and slots of every source, who watches what
// (with «Beenden»), the channels kept warm, the open grants and the problems, one line per cause.

export type LiveStatus = components['schemas']['LiveStatus'];
export type LiveStatusSource = components['schemas']['LiveStatusSource'];
export type LiveViewer = components['schemas']['LiveViewer'];
export type LiveWarmChannel = components['schemas']['LiveWarmChannel'];
export type LiveStatusProblem = components['schemas']['LiveStatusProblem'];

/** The overview and the TV viewers on «Streams» are asked again this often. */
export const LIVE_STATUS_POLL_MS = 5_000;

export const liveStatusQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'status'],
  queryFn: ({ signal }): Promise<LiveStatus> => request(api.GET('/admin/live/status', { signal })),
});

/**
 * The logo of a viewer's channel for the administration (`getAdminLiveChannelLogo`), whatever the
 * profile of the administrator may watch; `v` makes it cacheable for good. Undefined without a logo.
 */
export const adminLiveLogoUrl = (
  viewer: Pick<LiveViewer, 'channelId' | 'logoVersion'>,
): string | undefined =>
  viewer.logoVersion
    ? apiUrl(
        `/admin/live/channels/${viewer.channelId}/logo?v=${encodeURIComponent(viewer.logoVersion)}`,
      )
    : undefined;

/** «Beenden»: the viewer's stream ends at once; its device may ask again. */
export const endLiveViewer = (viewerId: number) =>
  request(api.DELETE('/admin/live/status/viewers/{viewerId}', { params: { path: { viewerId } } }));

export type LiveChannelCheck = components['schemas']['LiveChannelCheck'];

/** «Sender prüfen» (5.6, B.28): runs at once or waits in the server for a free slot. */
export const checkLiveChannel = (channelId: number): Promise<LiveChannelCheck> =>
  request(api.POST('/admin/live/channels/{channelId}/check', { params: { path: { channelId } } }));

// The channel groups (concept 31 package 10, 11.6): a list of the administration in its order;
// a channel may be in several groups. The viewers see a group while it holds a channel for them.

/** Every group with its number of channels, in the order of the administration. */
export const liveGroupsQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'groups'],
  queryFn: ({ signal }): Promise<LiveAdminGroup[]> =>
    request(api.GET('/admin/live/groups', { signal })).then((list) => list.groups),
});

/** A new group at the end of the list. */
export const createLiveGroup = (name: string): Promise<LiveAdminGroup> =>
  request(api.POST('/admin/live/groups', { body: { name } }));

export const renameLiveGroup = (groupId: number, name: string): Promise<LiveAdminGroup> =>
  updateLiveGroup(groupId, { name });

export type LiveGroupUpdate = components['schemas']['LiveGroupUpdate'];

/** Renames a group or hides it from the viewers (package 12: its channels are off meanwhile). */
export const updateLiveGroup = (groupId: number, body: LiveGroupUpdate): Promise<LiveAdminGroup> =>
  request(api.PATCH('/admin/live/groups/{groupId}', { params: { path: { groupId } }, body }));

/** Deletes a group; its channels stay. */
export const deleteLiveGroup = (groupId: number) =>
  request(api.DELETE('/admin/live/groups/{groupId}', { params: { path: { groupId } } }));

/** The complete new order of the groups. */
export const setLiveGroupOrder = (groupIds: number[]) =>
  request(api.PUT('/admin/live/groups/order', { body: { groupIds } }));

// Arranging the channels of a group (concept 31 package 12, D8): the channels of a group in the
// order of the administration, and one call that puts channels in front of another one of the
// group, or at its end; with `fromGroupId` they leave that group in the same step.

export type LiveGroupPlace = components['schemas']['LiveGroupPlace'];

/** Every channel of the group, also the disabled and missing ones, in the group's order. */
export const liveGroupChannelsQuery = (groupId: number) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'groups', groupId, 'channels'],
    queryFn: ({ signal }): Promise<LiveAdminChannel[]> =>
      request(
        api.GET('/admin/live/groups/{groupId}/channels', {
          params: { path: { groupId } },
          signal,
        }),
      ).then((list) => list.channels),
  });

/** Places channels in a group: order (`fromGroupId` = the group), move, or also add (without). */
export const placeLiveGroupChannels = (groupId: number, body: LiveGroupPlace) =>
  request(
    api.POST('/admin/live/groups/{groupId}/channels', { params: { path: { groupId } }, body }),
  );
