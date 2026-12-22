import type { components } from '@slouchcat/api-client';
import { keepPreviousData, queryOptions, type QueryClient } from '@tanstack/react-query';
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
 * Rows of «Gruppen» drawn at first and added each time the end of the list comes near (mockup:
 * 100). Beside the page of the channels, so a unit test can make both small through this module.
 */
export const GROUPS_WINDOW = 100;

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
export type LiveNumberPlan = components['schemas']['LiveNumberPlan'];
export type LiveRemovalFacts = components['schemas']['LiveRemovalFacts'];

/**
 * One request of `updateLiveChannels` as the contract has it (package 14.4): ids or a selection
 * (the filter now, except some ids), exactly one change, and `dryRun` for the plan without storing.
 */
export const updateLiveChannelsOnce = (body: LiveChannelsUpdate): Promise<LiveChannelsUpdated> =>
  request(api.PATCH('/admin/live/channels', { body }));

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
export type LiveEntryRef = components['schemas']['LiveEntryRef'];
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

/** «Nicht mehr «neu» zeigen»: every entry of the source, or those of refs, are no longer new. */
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
export type LiveMulticastOrder = components['schemas']['LiveMulticastOrder'];

/** The open proposals of every source per kind and every decided grant. */
export const liveGrantsQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'grants'],
  queryFn: ({ signal }): Promise<LiveGrantOverview> =>
    request(api.GET('/admin/live/grants', { signal })),
});

/**
 * Whether the multicast companion answers, and the interfaces it allows (8.2, 8.3); whether the
 * updater can switch it, and the last order (concept 33). Pages read it through `useCompanion`.
 */
export const liveMulticastQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'multicast'],
  queryFn: ({ signal }): Promise<LiveMulticast> =>
    request(api.GET('/admin/live/multicast', { signal })),
});

/**
 * Asks the updater to switch the multicast companion on or off (concept 33). It answers after its
 * checks, up to a minute later, with the order it took; the server restarts during the order.
 */
export const switchLiveMulticast = (
  direction: LiveMulticastOrder['direction'],
  signal?: AbortSignal,
): Promise<LiveMulticastOrder> =>
  request(
    direction === 'on'
      ? api.POST('/admin/live/multicast/enable', { signal })
      : api.POST('/admin/live/multicast/disable', { signal }),
  );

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

// Package 14.5 (web: sources and channel list): the schema types the pages of the channel list name.
export type LiveSyncPart = components['schemas']['LiveSyncPart'];
export type LiveListSummary = components['schemas']['LiveListSummary'];
export type LiveListGroupMode = components['schemas']['LiveListGroupMode'];
export type LiveListGroupFilter = components['schemas']['LiveListGroupFilter'];
export type LiveListFacets = components['schemas']['LiveListFacets'];

/** One page of the groups of a channel list as the steps have them, for a paged list. */
export const fetchLiveSourceGroups = (
  sourceId: number,
  body: LiveListGroupQuery,
  signal?: AbortSignal,
): Promise<LiveListGroupPage> =>
  request(
    api.POST('/admin/live/sources/{sourceId}/list/groups', {
      params: { path: { sourceId } },
      body,
      signal,
    }),
  );

/** One page of the entries of a channel list as the steps have them, for a paged list. */
export const fetchLiveSourceList = (
  sourceId: number,
  body: LiveListQuery,
  signal?: AbortSignal,
): Promise<LiveListPage> =>
  request(
    api.POST('/admin/live/sources/{sourceId}/list/preview', {
      params: { path: { sourceId } },
      body,
      signal,
    }),
  );
// End of package 14.5.

// --- Package 14.6 «Sender» (appended; the page lists the offer in windows, never whole) ---

/** Ids page 0 of the list checks against its filter (`withinIds`), under a key of their own. */
export interface WithinIds {
  /**
   * Stands in the list's key for the ids (one per filter change; the ids stay out of the key), so
   * page 0 is read anew for the change even without ids.
   */
  token: number;
  /** Sent as `withinIds` when there are any. */
  ids: readonly number[];
  /** Gets each page 0 read under this token as it arrives (a cancelled read never arrives). */
  onAnswer?: (page: LiveAdminChannelPage) => void;
}

/**
 * The channels of the offer for a search as a windowed list (`usePagedList`): page 0 carries the
 * hit count, the count in the offer, the counts per facet value and, with a search text, the
 * entries outside the offer per source. With `within`, page 0 also names which of those ids
 * match the filter (`withinMatching`): the chosen channels after a filter change, in the same
 * request as the rows and the counts, cancelled with it through its signal.
 */
export const adminChannelsSource = (
  filter: LiveAdminChannelFilter,
  sort: LiveAdminChannelSort,
  within?: WithinIds,
) => ({
  key: [
    ...liveTvKeys.all,
    'channels',
    'search',
    filter,
    sort,
    ...(within ? [{ within: within.token }] : []),
  ] as const,
  fetch: async (offset: number, limit: number, signal: AbortSignal) => {
    const first = within !== undefined && offset === 0;
    const page = await searchLiveAdminChannels(
      {
        filter,
        sort,
        offset,
        limit,
        ...(first && within.ids.length > 0 ? { withinIds: [...within.ids] } : {}),
      },
      signal,
    );
    if (first) within.onAnswer?.(page);
    return page;
  },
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

// Recordings in the administration (concept 32, 13.2 and 14.7; package 6 step B8; contract
// 1.60.0): the recording folder with its checks, the default quota, the quota of every account
// and what the recordings do now, never with a title (9.2, O-13).

export type LiveRecordingSettings = components['schemas']['LiveRecordingSettings'];
export type LiveRecordingSettingsUpdate = components['schemas']['LiveRecordingSettingsUpdate'];
export type LiveRecordingAccount = components['schemas']['LiveRecordingAccount'];
export type LiveRecordingActivity = components['schemas']['LiveRecordingActivity'];
export type LiveRecordingActivityEntry = components['schemas']['LiveRecordingActivityEntry'];
export type LiveRecordingFolderCheckName = components['schemas']['LiveRecordingFolderCheckName'];

/** Under the administration's key: `invalidateLiveTv` refreshes them with the rest. */
const recordingsKey = [...liveTvKeys.all, 'recordings'] as const;

export const liveRecordingSettingsQuery = queryOptions({
  queryKey: [...recordingsKey, 'settings'],
  queryFn: ({ signal }): Promise<LiveRecordingSettings> =>
    request(api.GET('/admin/live/recordings/settings', { signal })),
});

export const liveRecordingAccountsQuery = queryOptions({
  queryKey: [...recordingsKey, 'accounts'],
  queryFn: ({ signal }): Promise<LiveRecordingAccount[]> =>
    request(api.GET('/admin/live/recordings/accounts', { signal })),
});

export const liveRecordingActivityQuery = queryOptions({
  queryKey: [...recordingsKey, 'activity'],
  queryFn: ({ signal }): Promise<LiveRecordingActivity> =>
    request(api.GET('/admin/live/recordings/activity', { signal })),
  // What runs changes by itself: read again every minute while the tab is open.
  refetchInterval: 60_000,
});

/** Sets the folder (a configured root and a path below it) or the default quota. */
export const updateLiveRecordingSettings = (
  body: LiveRecordingSettingsUpdate,
): Promise<LiveRecordingSettings> => request(api.PUT('/admin/live/recordings/settings', { body }));

/** An own quota in whole GB, or `null` for the default. */
export const setLiveRecordingQuota = (
  accountId: number,
  quotaGb: number | null,
): Promise<LiveRecordingAccount> =>
  request(
    api.PUT('/admin/live/recordings/accounts/{accountId}/quota', {
      params: { path: { accountId } },
      body: { quotaGb },
    }),
  );
