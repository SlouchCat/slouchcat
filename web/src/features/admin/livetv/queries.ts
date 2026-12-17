import type { components } from '@slouchcat/api-client';
import { keepPreviousData, queryOptions, type QueryClient } from '@tanstack/react-query';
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

export type LiveAdminChannelFilter = components['schemas']['LiveAdminChannelFilter'];
export type LiveAdminChannelSearch = components['schemas']['LiveAdminChannelSearch'];
export type LiveAdminChannelPage = components['schemas']['LiveAdminChannelPage'];

/**
 * The narrowing the pages of package 13 use (source, search text, one state); liveChannelsQuery
 * maps it onto the filter of `searchLiveAdminChannels` until the page «Sender» filters by facets.
 */
export interface LiveChannelFilter {
  q?: string;
  sourceId?: number;
  filter?: LiveChannelFilterKind;
}
export type LiveChannelFilterKind =
  'enabled' | 'disabled' | 'missing' | 'unplayable' | 'keep_warm' | 'no_guide' | 'guide_suggested';

/** The filter of `searchLiveAdminChannels` for a narrowing of the pages of package 13. */
const adminChannelFilter = ({ q, sourceId, filter }: LiveChannelFilter): LiveAdminChannelFilter => {
  const out: LiveAdminChannelFilter = {};
  if (q) out.q = q;
  if (sourceId !== undefined) out.sourceIds = [sourceId];
  switch (filter) {
    case 'enabled':
      out.states = ['on', 'unplayable'];
      break;
    case 'disabled':
      out.states = ['off', 'hidden'];
      break;
    case 'missing':
    case 'unplayable':
      out.states = [filter];
      break;
    case 'keep_warm':
      out.keepWarm = [true];
      break;
    case 'no_guide':
      out.guide = ['none', 'suggested', 'loading'];
      break;
    case 'guide_suggested':
      out.guide = ['suggested'];
      break;
  }
  return out;
};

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

/**
 * One page of the channels in the offer (`searchLiveAdminChannels`, package 14.4): the filter, the
 * counts per facet value on the first page, and with a search text the entries outside the offer.
 */
export const searchLiveAdminChannels = (
  body: LiveAdminChannelSearch,
  signal?: AbortSignal,
): Promise<LiveAdminChannelPage> =>
  request(api.POST('/admin/live/channels/search', { body, signal }));

/** The longest page `searchLiveAdminChannels` answers (`LiveAdminChannelSearch.limit.maximum`). */
export const LIVE_CHANNELS_PAGE = 100;

/**
 * Every channel of the narrowing, ordered by number (the server sorts), read page by page from
 * `searchLiveAdminChannels`, for the pages of package 13 that still show the whole list.
 */
export const liveChannelsQuery = (filter: LiveChannelFilter) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'channels', filter],
    queryFn: async ({ signal }): Promise<LiveAdminChannel[]> => {
      const out: LiveAdminChannel[] = [];
      const narrowed = adminChannelFilter(filter);
      for (;;) {
        // One page after the other: the next offset depends on the answer before.
        const page = await searchLiveAdminChannels(
          { filter: narrowed, offset: out.length, limit: LIVE_CHANNELS_PAGE },
          signal,
        );
        out.push(...page.channels);
        if (page.channels.length === 0 || out.length >= page.matching) return out;
      }
    },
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

export type LiveSourceTake = components['schemas']['LiveSourceTake'];

/**
 * A list from an uploaded M3U file (B.19): no address, no sync. `take` is «Alles übernehmen» or
 * «Auswählen …» (package 14.4); the part goes before the file, as the server reads the parts in order.
 */
export const createLiveSourceFile = (
  name: string,
  file: File,
  take: LiveSourceTake,
): Promise<LiveSource> => {
  const form = new FormData();
  form.append('name', name);
  form.append('take', take);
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

export type LiveChannelsUpdate = components['schemas']['LiveChannelsUpdate'];
export type LiveChannelsUpdated = components['schemas']['LiveChannelsUpdated'];
export type LiveChannelSelection = components['schemas']['LiveChannelSelection'];
export type LiveNumberPlan = components['schemas']['LiveNumberPlan'];
export type LiveRemovalFacts = components['schemas']['LiveRemovalFacts'];

/** A change of several channels at once (`updateLiveChannels`). */
export type LiveChannelsChange =
  { enabled: boolean } | { keepWarm: boolean } | { addGroupId: number } | { removeGroupId: number };

/**
 * One request of `updateLiveChannels` as the contract has it (package 14.4): ids or a selection
 * (the filter now, except some ids), exactly one change, and `dryRun` for the plan without storing.
 */
export const updateLiveChannelsOnce = (body: LiveChannelsUpdate): Promise<LiveChannelsUpdated> =>
  request(api.PATCH('/admin/live/channels', { body }));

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

// The channel list of a source (concept 31 package 14, 20.3.6): the groups of the source and the
// entries as a draft of steps has them, «Übernehmen» with the list version, entries seen, the
// report of the last sync. The server computes every value; the browser only sends the steps.

export type LiveListStep = components['schemas']['LiveListStep'];
export type LiveListFilter = components['schemas']['LiveListFilter'];
export type LiveListGroupQuery = components['schemas']['LiveListGroupQuery'];
export type LiveListGroupPage = components['schemas']['LiveListGroupPage'];
export type LiveListGroup = components['schemas']['LiveListGroup'];
export type LiveListQuery = components['schemas']['LiveListQuery'];
export type LiveListPage = components['schemas']['LiveListPage'];
export type LiveListEntry = components['schemas']['LiveListEntry'];
export type LiveListApply = components['schemas']['LiveListApply'];
export type LiveListApplied = components['schemas']['LiveListApplied'];
export type LiveListSeen = components['schemas']['LiveListSeen'];
export type LiveSyncReport = components['schemas']['LiveSyncReport'];
export type LiveGroupTarget = components['schemas']['LiveGroupTarget'];

/** A page of the groups of the source as the steps have them (`listLiveSourceGroups`). */
export const liveSourceGroupsQuery = (sourceId: number, body: LiveListGroupQuery) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'sources', sourceId, 'list', 'groups', body],
    queryFn: ({ signal }): Promise<LiveListGroupPage> =>
      request(
        api.POST('/admin/live/sources/{sourceId}/list/groups', {
          params: { path: { sourceId } },
          body,
          signal,
        }),
      ),
    placeholderData: keepPreviousData,
  });

/** A page of the entries as the steps have them, with facets and the summary (`previewLiveSourceList`). */
export const previewLiveSourceListQuery = (sourceId: number, body: LiveListQuery) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'sources', sourceId, 'list', 'preview', body],
    queryFn: ({ signal }): Promise<LiveListPage> =>
      request(
        api.POST('/admin/live/sources/{sourceId}/list/preview', {
          params: { path: { sourceId } },
          body,
          signal,
        }),
      ),
    placeholderData: keepPreviousData,
  });

/**
 * «Übernehmen»: the draft against the list version it was made on; a sync in between is 409
 * `live_list_changed`, and the page fetches the preview again with the same steps.
 */
export const applyLiveSourceList = (
  sourceId: number,
  body: LiveListApply,
): Promise<LiveListApplied> =>
  request(
    api.POST('/admin/live/sources/{sourceId}/list/apply', { params: { path: { sourceId } }, body }),
  );

/** «Als gesehen markieren»: the entries of ids, or of the filter except some, are no longer new. */
export const markLiveSourceEntriesSeen = (
  sourceId: number,
  body: LiveListSeen,
): Promise<LiveChannelsUpdated> =>
  request(
    api.POST('/admin/live/sources/{sourceId}/list/seen', { params: { path: { sourceId } }, body }),
  );

/** Closes the report of the last sync of a source. */
export const dismissLiveSyncReport = (sourceId: number) =>
  request(
    api.DELETE('/admin/live/sources/{sourceId}/sync-report', { params: { path: { sourceId } } }),
  );

// «Unterwegs» (20.3.5): what the server still prepares for the channels new in the offer.

export type LiveUnderway = components['schemas']['LiveUnderway'];
export type LiveUnderwayGuide = components['schemas']['LiveUnderwayGuide'];

/** The strip «Unterwegs» is asked again this often while something is under way. */
export const LIVE_UNDERWAY_POLL_MS = 5_000;

export const liveUnderwayQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'underway'],
  queryFn: ({ signal }): Promise<LiveUnderway> =>
    request(api.GET('/admin/live/underway', { signal })),
});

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

export type LiveGroupsDeleted = components['schemas']['LiveGroupsDeleted'];

/** Hides or shows several groups at once (`updateLiveGroups`); unknown ids are left out. */
export const updateLiveGroups = (ids: number[], hidden: boolean): Promise<LiveChannelsUpdated> =>
  request(api.PATCH('/admin/live/groups', { body: { ids, hidden } }));

/**
 * Deletes several groups (`deleteLiveGroups`); with `dryRun` only the facts: channels, those left
 * without a group, the groups a source makes again with its next sync.
 */
export const deleteLiveGroups = (ids: number[], dryRun = false): Promise<LiveGroupsDeleted> =>
  request(api.POST('/admin/live/groups/delete', { body: { ids, ...(dryRun ? { dryRun } : {}) } }));

/** «Verschieben …»: the group to place `position` (from 1), the others keep their order. */
export const moveLiveGroup = (groupId: number, position: number) =>
  request(
    api.PUT('/admin/live/groups/{groupId}/position', {
      params: { path: { groupId } },
      body: { position },
    }),
  );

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

// --- Package 14.6 «Sender» (appended; the page lists the offer in windows, never whole) ---

/**
 * The channels of the offer for a search as a windowed list (`usePagedList`): page 0 carries the
 * hit count, the count in the offer, the counts per facet value and, with a search text, the
 * entries outside the offer per source.
 */
export const adminChannelsSource = (
  filter: LiveAdminChannelFilter,
  sort: LiveAdminChannelSort,
) => ({
  key: [...liveTvKeys.all, 'channels', 'search', filter, sort] as const,
  fetch: (offset: number, limit: number, signal: AbortSignal) =>
    searchLiveAdminChannels({ filter, sort, offset, limit }, signal),
  items: (page: LiveAdminChannelPage) => page.channels,
  total: (page: LiveAdminChannelPage) => page.matching,
  id: (channel: LiveAdminChannel) => channel.id,
  pageSize: LIVE_CHANNELS_PAGE,
});

export type LiveAdminChannelSort = NonNullable<LiveAdminChannelSearch['sort']>;

/**
 * The titles of the groups of a source's channel list that have channels in the offer, by id (the
 * facet «Gruppe der Quelle» counts ids). Read page by page from `listLiveSourceGroups` with
 * «Im Angebot»: at most one entry per group of the source, never the channels.
 */
export const liveOfferedSourceGroupsQuery = (sourceId: number) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'sources', sourceId, 'list', 'offeredGroups'],
    queryFn: async ({ signal }): Promise<Record<string, string>> => {
      const out: Record<string, string> = {};
      let read = 0;
      for (;;) {
        // One page after the other: the next offset depends on the answer before.
        const page = await request(
          api.POST('/admin/live/sources/{sourceId}/list/groups', {
            params: { path: { sourceId } },
            body: { filter: { show: 'offered' }, offset: read, limit: LIVE_CHANNELS_PAGE },
            signal,
          }),
        );
        for (const group of page.groups) out[String(group.id)] = group.title;
        read += page.groups.length;
        if (page.groups.length === 0 || read >= page.matching) return out;
      }
    },
  });

export type LiveRemovalViewer = components['schemas']['LiveRemovalViewer'];
export type LiveAdminChannelFacets = components['schemas']['LiveAdminChannelFacets'];
export type LiveOutsideCount = components['schemas']['LiveOutsideCount'];

/** The dry run of a bulk change: the plan, nothing stored (`updateLiveChannels` with `dryRun`). */
export const liveChannelsDryRunQuery = (body: LiveChannelsUpdate, enabled = true) =>
  queryOptions({
    // Outside liveTvKeys: a change's refresh must not run the plan of a closing dialog again.
    queryKey: ['liveChannelsDryRun', body],
    queryFn: (): Promise<LiveChannelsUpdated> => updateLiveChannelsOnce({ ...body, dryRun: true }),
    enabled,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  });

/** The highest number in the offer (the default of «Nummerieren …»: that plus one). */
export const liveLastNumberQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'channels', 'lastNumber'],
  queryFn: async ({ signal }): Promise<number> => {
    const head = await searchLiveAdminChannels({ sort: 'number', limit: 1 }, signal);
    if (head.total === 0) return 0;
    const last = await searchLiveAdminChannels(
      { sort: 'number', offset: head.total - 1, limit: 1 },
      signal,
    );
    return last.channels[0]?.number ?? 0;
  },
  staleTime: 0,
});

/** The entries outside the offer that match `q`, per source (`outside` of the search's page 0). */
export const liveOutsideQuery = (q: string) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'channels', 'outside', q],
    queryFn: ({ signal }): Promise<LiveOutsideCount[]> =>
      searchLiveAdminChannels({ filter: { q }, limit: 1 }, signal).then(
        (page) => page.outside ?? [],
      ),
    enabled: q.trim() !== '',
    placeholderData: keepPreviousData,
  });

// --- end of package 14.6 ---
