import { queryOptions } from '@tanstack/react-query';
import { api, request } from '@/api/client';
import type { PagedSource } from '@/lib/pagedList';
import type {
  AdminLiveChannel,
  AdminLiveChannelPage,
  AdminLiveChannelRow,
  AdminLiveChannelStatus,
  LiveCategory,
  LiveChannelUpdate,
  LiveBulkRequest,
  LiveBulkResult,
  LiveGroupWrite,
  LiveConfigUpdate,
  LiveEpgMappingMode,
  LiveEpgMappingPage,
  LiveEpgMapping,
  LiveEpgMappingWrite,
  LiveEpgSourceTestRequest,
  LiveEpgSourceWrite,
  LiveEpgSuggestionAccept,
  LiveImportItemKind,
  LiveMergeRequest,
  LiveNetTargetProposalAccept,
  LiveNetTargetResolveRequest,
  LiveScheduleWrite,
  LiveStrategyFilter,
  LiveSourceTestRequest,
  LiveSourceWrite,
  LiveStorageLocationUpdate,
  LiveStorageRole,
} from './types';

/**
 * The live values of LA-01, LA-12 and LA-13 load every 5 s, like the streams page, and wait while
 * a dialog is open (15 section 2).
 */
export const LIVE_POLL_MS = 5000;

/** Every query of live TV in the administration starts with this key. */
export const liveAdminKeys = {
  all: ['admin', 'live'] as const,
  overview: ['admin', 'live', 'overview'] as const,
  ingests: ['admin', 'live', 'ingests'] as const,
  diagnostics: ['admin', 'live', 'diagnostics'] as const,
  sources: ['admin', 'live', 'sources'] as const,
  channels: ['admin', 'live', 'channels'] as const,
  groups: ['admin', 'live', 'groups'] as const,
  duplicates: ['admin', 'live', 'duplicates'] as const,
  epgSources: ['admin', 'live', 'epg', 'sources'] as const,
  epgMappings: ['admin', 'live', 'epg', 'mappings'] as const,
  schedules: ['admin', 'live', 'schedules'] as const,
  storage: ['admin', 'live', 'storage'] as const,
};

export const liveOverviewQuery = queryOptions({
  queryKey: liveAdminKeys.overview,
  queryFn: ({ signal }) => request(api.GET('/admin/live/overview', { signal })),
});

export const liveIngestsQuery = queryOptions({
  queryKey: liveAdminKeys.ingests,
  queryFn: ({ signal }) => request(api.GET('/admin/live/ingests', { signal })),
});

export const liveDiagnosticsQuery = queryOptions({
  queryKey: liveAdminKeys.diagnostics,
  queryFn: ({ signal }) => request(api.GET('/admin/live/diagnostics', { signal })),
});

export const liveConfigQuery = queryOptions({
  queryKey: [...liveAdminKeys.all, 'config'] as const,
  queryFn: ({ signal }) => request(api.GET('/admin/live/config', { signal })),
});

/** Changes one or more sections of the settings (LA-10 «Einstellungen» since stage 2). */
export const updateLiveConfig = (body: LiveConfigUpdate) =>
  request(api.PATCH('/admin/live/config', { body }));

/** The filter of the log (LA-13): a channel, a kind, the last so many entries. */
export interface LiveEventFilter {
  channelId?: number;
  sourceId?: number;
  kind?: string[];
  limit?: number;
}

export const liveEventsQuery = (filter: LiveEventFilter) =>
  queryOptions({
    queryKey: [...liveAdminKeys.diagnostics, 'events', filter] as const,
    queryFn: ({ signal }) =>
      request(api.GET('/admin/live/events', { params: { query: filter }, signal })),
  });

export const liveSourcesQuery = queryOptions({
  queryKey: liveAdminKeys.sources,
  queryFn: ({ signal }) => request(api.GET('/admin/live/sources', { signal })),
});

export const liveSourceQuery = (sourceId: number) =>
  queryOptions({
    queryKey: [...liveAdminKeys.sources, sourceId] as const,
    queryFn: ({ signal }) =>
      request(
        api.GET('/admin/live/sources/{sourceId}', { params: { path: { sourceId } }, signal }),
      ),
  });

export const liveSourceImportsQuery = (sourceId: number) =>
  queryOptions({
    queryKey: [...liveAdminKeys.sources, sourceId, 'imports'] as const,
    queryFn: ({ signal }) =>
      request(
        api.GET('/admin/live/sources/{sourceId}/imports', {
          params: { path: { sourceId } },
          signal,
        }),
      ),
  });

export const liveImportQuery = (importId: number) =>
  queryOptions({
    queryKey: [...liveAdminKeys.all, 'import', importId] as const,
    queryFn: ({ signal }) =>
      request(
        api.GET('/admin/live/imports/{importId}', { params: { path: { importId } }, signal }),
      ),
  });

/** The entries of one group of an import run (LA-04), at most 500 at once. */
export const IMPORT_ITEMS_LIMIT = 500;

export const liveImportItemsQuery = (importId: number, kind: LiveImportItemKind) =>
  queryOptions({
    queryKey: [...liveAdminKeys.all, 'import', importId, 'items', kind] as const,
    queryFn: ({ signal }) =>
      request(
        api.GET('/admin/live/imports/{importId}/items', {
          params: { path: { importId }, query: { kind: [kind], limit: IMPORT_ITEMS_LIMIT } },
          signal,
        }),
      ),
  });

export const createLiveSource = (body: LiveSourceWrite) =>
  request(api.POST('/admin/live/sources', { body }));

/** `confirm` is the number of running viewers the question named (409 when it changed). */
export const updateLiveSource = (sourceId: number, body: LiveSourceWrite, confirm?: number) =>
  request(
    api.PATCH('/admin/live/sources/{sourceId}', {
      params: { path: { sourceId }, query: confirm === undefined ? {} : { confirm } },
      body,
    }),
  );

export const deleteLiveSource = (sourceId: number, orphans: 'keep' | 'delete', confirm: number) =>
  request(
    api.DELETE('/admin/live/sources/{sourceId}', {
      params: { path: { sourceId }, query: { orphans, confirm } },
    }),
  );

export const testLiveSource = (body: LiveSourceTestRequest) =>
  request(api.POST('/admin/live/source-tests', { body }));

/**
 * Resolves a fixed target in the home network once (stage H, LA-03 step 2a): the addresses to
 * confirm with a token bound to this administrator for 10 minutes, and the refused ones with their
 * reason. Nothing connects to the target; at most 10 a minute (429 `live_too_fast`).
 */
export const resolveLiveNetTarget = (body: LiveNetTargetResolveRequest) =>
  request(api.POST('/admin/live/net-targets/resolve', { body }));

/**
 * The fixed targets the server proposes for the blocked entries of a source (contract 1.55.0):
 * only reads. Not under `sources`: a refresh of the list does not compute a new proposal (and a
 * new token) while the reader looks at one.
 */
export const liveNetTargetProposalQuery = (sourceId: number) =>
  queryOptions({
    queryKey: [...liveAdminKeys.all, 'net-target-proposal', sourceId] as const,
    queryFn: ({ signal }) =>
      request(
        api.GET('/admin/live/sources/{sourceId}/net-target-proposal', {
          params: { path: { sourceId } },
          signal,
        }),
      ),
    staleTime: 0,
    gcTime: 0,
    // A new reading is a new token: never behind the reader's back while the dialog is open.
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

/** The key of an acceptance under way: the dialog does not close while one runs. */
export const acceptProposalKey = (sourceId: number) =>
  [...liveAdminKeys.all, 'net-target-proposal-accept', sourceId] as const;

/** Accepts the proposal `body.token` binds, with the number of viewers the dialog named. */
export const acceptLiveNetTargetProposal = (
  sourceId: number,
  body: LiveNetTargetProposalAccept,
  confirm: number,
) =>
  request(
    api.POST('/admin/live/sources/{sourceId}/net-target-proposal/accept', {
      params: { path: { sourceId }, query: { confirm } },
      body,
    }),
  );

export const refreshLiveSource = (sourceId: number) =>
  request(api.POST('/admin/live/sources/{sourceId}/refresh', { params: { path: { sourceId } } }));

/** Uploads an M3U file (at most 200 MiB, `04` 14.9) as the raw body; the server keeps it 1 hour. */
export const LIVE_UPLOAD_MAX_BYTES = 200 * 1024 * 1024;

/** An XMLTV file of an EPG source (stage 2, LA-10): raw or packed, at most 1 GiB. */
export const LIVE_XMLTV_MAX_BYTES = 1024 * 1024 * 1024;

export const uploadLiveFile = (file: File, kind: 'm3u' | 'xmltv' = 'm3u') =>
  request(
    api.PUT('/admin/live/uploads/{kind}', {
      params: { path: { kind } },
      // openapi-fetch sends a Blob as it is; its type knows the binary body only as a string.
      body: file as unknown as string,
      bodySerializer: (body: unknown) => body as Blob,
      headers: { 'Content-Type': 'application/octet-stream' },
    }),
  );

/** The filter of the channel table (LA-05) as the operation takes it. */
export interface LiveChannelFilter {
  q?: string;
  status?: AdminLiveChannelStatus[];
  source?: number[];
  group?: string;
  /** The groups by id (stage 1b); several combine with OR. */
  groupId?: number[];
  country?: string[];
  language?: string[];
  category?: LiveCategory[];
  /** The reception (stage 3): `default`, `custom` (LA-09 «Ausnahmen») or one strategy. */
  strategy?: LiveStrategyFilter[];
  sort?: 'number' | 'name' | 'status';
}

/** Every channel of the filter, read page by page as the virtual table scrolls (10'000 rows). */
export const liveChannelsSource = (
  filter: LiveChannelFilter,
): PagedSource<AdminLiveChannelPage, AdminLiveChannelRow> => ({
  key: [...liveAdminKeys.channels, 'list', filter],
  fetch: (offset, limit, signal) =>
    request(
      api.GET('/admin/live/channels', {
        params: { query: { ...filter, offset, limit } },
        signal,
      }),
    ),
  items: (page) => page.items,
  total: (page) => page.total,
  id: (channel) => channel.id,
});

export const liveChannelQuery = (channelId: number) =>
  queryOptions({
    queryKey: [...liveAdminKeys.channels, channelId] as const,
    queryFn: ({ signal }): Promise<AdminLiveChannel> =>
      request(
        api.GET('/admin/live/channels/{channelId}', { params: { path: { channelId } }, signal }),
      ),
  });

export const updateLiveChannel = (channelId: number, body: LiveChannelUpdate) =>
  request(api.PATCH('/admin/live/channels/{channelId}', { params: { path: { channelId } }, body }));

export const deleteLiveChannel = (channelId: number) =>
  request(api.DELETE('/admin/live/channels/{channelId}', { params: { path: { channelId } } }));

export const endLiveChannelNow = (channelId: number, confirm: number) =>
  request(
    api.POST('/admin/live/channels/{channelId}/end-now', {
      params: { path: { channelId }, query: { confirm } },
    }),
  );

export const setLiveChannelStreams = (channelId: number, streamIds: number[]) =>
  request(
    api.PUT('/admin/live/channels/{channelId}/streams', {
      params: { path: { channelId } },
      body: { streamIds },
    }),
  );

export const testLiveChannelStream = (streamId: number) =>
  request(api.POST('/admin/live/streams/{streamId}/test', { params: { path: { streamId } } }));

export const reconnectLiveIngest = (channelId: number) =>
  request(
    api.POST('/admin/live/ingests/{channelId}/reconnect', { params: { path: { channelId } } }),
  );

/**
 * «Zur nächsten Quelle wechseln» (LA-12, stage 3): the receiver takes the next stream in rank; the
 * viewers stay. 409 `live_conflict` `no_other_source` when there is none; nothing changes then.
 */
export const switchLiveIngestSource = (channelId: number) =>
  request(
    api.POST('/admin/live/ingests/{channelId}/next-source', { params: { path: { channelId } } }),
  );

export const stopLiveIngest = (channelId: number) =>
  request(api.DELETE('/admin/live/ingests/{channelId}', { params: { path: { channelId } } }));

/**
 * Takes over a held back list anyway (LA-04, stage 1b): the same list that run read, as a new run
 * (`trigger: apply_held`). Only the newest held run of a source; else 409 `not_held` or `changed`.
 */
export const applyHeldLiveImport = (importId: number) =>
  request(api.POST('/admin/live/imports/{importId}/apply', { params: { path: { importId } } }));

/**
 * One action of the BulkBar (LA-05) on chosen ids or on every channel of a filter. «Nummern
 * vergeben» is all or nothing: a 409 carries the refused rows as a `LiveBulkResult` (no problem
 * body), returned here with `refused` so the dialog lists them; nothing changed then.
 */
export async function bulkUpdateLiveChannels(
  body: LiveBulkRequest,
): Promise<LiveBulkResult & { refused?: true }> {
  const result = await api.POST('/admin/live/channels/bulk', { body });
  const refused = result.error as Partial<LiveBulkResult> | undefined;
  if (result.response.status === 409 && Array.isArray(refused?.errors))
    return { changed: 0, errors: refused.errors, refused: true };
  return request(Promise.resolve(result));
}

/** The channel groups (LA-08), from the lists and own ones, in their order; hidden ones too. */
export const liveGroupsQuery = queryOptions({
  queryKey: liveAdminKeys.groups,
  queryFn: ({ signal }) => request(api.GET('/admin/live/groups', { signal })),
});

export const createLiveGroup = (body: LiveGroupWrite) =>
  request(api.POST('/admin/live/groups', { body }));

export const updateLiveGroup = (groupId: number, body: LiveGroupWrite) =>
  request(api.PATCH('/admin/live/groups/{groupId}', { params: { path: { groupId } }, body }));

export const deleteLiveGroup = (groupId: number) =>
  request(api.DELETE('/admin/live/groups/{groupId}', { params: { path: { groupId } } }));

/** The whole order of the groups, first = top. */
export const setLiveGroupOrder = (groupIds: number[]) =>
  request(api.PUT('/admin/live/groups/order', { body: { groupIds } }));

/** Suggestions of LA-07, at most 200 a page; computed per request by the server. */
export const DUPLICATES_LIMIT = 200;

export const liveDuplicatesQuery = queryOptions({
  queryKey: liveAdminKeys.duplicates,
  queryFn: ({ signal }) =>
    request(
      api.GET('/admin/live/duplicates', { params: { query: { limit: DUPLICATES_LIMIT } }, signal }),
    ),
});

/** «Kein Duplikat»: the server remembers every pair of these channels. */
export const dismissLiveDuplicate = (channelIds: number[]) =>
  request(api.POST('/admin/live/duplicates/dismiss', { body: { channelIds } }));

/** What a merge would do (LA-07 step 4); changes nothing. */
export const previewLiveChannelMerge = (body: LiveMergeRequest) =>
  request(api.POST('/admin/live/channels/merge/preview', { body }));

/** `confirm` is the number of viewers the preview named; 409 `confirm_running` when it changed. */
export const mergeLiveChannels = (body: LiveMergeRequest, confirm: number) =>
  request(api.POST('/admin/live/channels/merge', { params: { query: { confirm } }, body }));

/** «Als eigenen Sender abtrennen» (LA-06): the stream becomes a channel of its own. */
export const splitLiveChannelStream = (channelId: number, streamId: number, confirm: number) =>
  request(
    api.POST('/admin/live/channels/{channelId}/streams/{streamId}/split', {
      params: { path: { channelId, streamId }, query: { confirm } },
    }),
  );

/** An own logo (LA-06, 12 SM-13): PNG only, at most 10 MiB; the server checks the content. */
export const LIVE_LOGO_MAX_BYTES = 10 * 1024 * 1024;

export const uploadLiveChannelLogo = (channelId: number, file: File) =>
  request(
    api.PUT('/admin/live/channels/{channelId}/logo', {
      params: { path: { channelId } },
      // openapi-fetch sends a Blob as it is; its type knows the binary body only as a string.
      body: file as unknown as string,
      bodySerializer: (body: unknown) => body as Blob,
      headers: { 'Content-Type': 'application/octet-stream' },
    }),
  );

/** The largest page of the channel table (contract). */
const CHANNELS_PAGE_MAX = 500;

/**
 * Every channel of a group as the group editor lists it (LA-08), read page by page; at most
 * 10'000 channels, so at most 20 pages.
 */
export const liveGroupMembersQuery = (groupId: number) =>
  queryOptions({
    queryKey: [...liveAdminKeys.groups, groupId, 'members'] as const,
    queryFn: async ({ signal }) => {
      const members: { id: number; label: string }[] = [];
      for (let offset = 0; ; offset += CHANNELS_PAGE_MAX) {
        const page = await request(
          api.GET('/admin/live/channels', {
            params: { query: { groupId: [groupId], offset, limit: CHANNELS_PAGE_MAX } },
            signal,
          }),
        );
        for (const row of page.items)
          members.push({
            id: row.id,
            label: row.number === undefined ? row.name : `${row.number} · ${row.name}`,
          });
        if (page.items.length === 0 || offset + page.items.length >= page.total) return members;
      }
    },
    staleTime: 0,
  });

/** The channels the group editor offers for a search: the first 50 matches by number. */
export const liveChannelPickQuery = (q: string) =>
  queryOptions({
    queryKey: [...liveAdminKeys.channels, 'pick', q] as const,
    queryFn: ({ signal }) =>
      request(
        api.GET('/admin/live/channels', {
          params: { query: { ...(q === '' ? {} : { q }), limit: 50 } },
          signal,
        }),
      ),
  });

// Programme data (stage 2, contract 1.49.0): the EPG sources of LA-10 and the mapping of LA-11.

/** The EPG sources in the order of the automatic mapping, without their addresses (T-28). */
export const liveEpgSourcesQuery = queryOptions({
  queryKey: liveAdminKeys.epgSources,
  queryFn: ({ signal }) => request(api.GET('/admin/live/epg/sources', { signal })),
});

/** The newest ten import runs of an EPG source, newest first. */
export const liveEpgImportsQuery = (epgSourceId: number) =>
  queryOptions({
    queryKey: [...liveAdminKeys.epgSources, epgSourceId, 'imports'] as const,
    queryFn: ({ signal }) =>
      request(
        api.GET('/admin/live/epg/sources/{epgSourceId}/imports', {
          params: { path: { epgSourceId } },
          signal,
        }),
      ),
  });

export const createLiveEpgSource = (body: LiveEpgSourceWrite) =>
  request(api.POST('/admin/live/epg/sources', { body }));

export const updateLiveEpgSource = (epgSourceId: number, body: LiveEpgSourceWrite) =>
  request(
    api.PATCH('/admin/live/epg/sources/{epgSourceId}', {
      params: { path: { epgSourceId } },
      body,
    }),
  );

export const deleteLiveEpgSource = (epgSourceId: number) =>
  request(
    api.DELETE('/admin/live/epg/sources/{epgSourceId}', { params: { path: { epgSourceId } } }),
  );

/** Reads at most the first 5 MiB and stores nothing; six a minute (429 `live_too_fast`). */
export const testLiveEpgSource = (body: LiveEpgSourceTestRequest) =>
  request(api.POST('/admin/live/epg/source-tests', { body }));

/** The whole order of the EPG sources, first = tried first by the automatic mapping. */
export const setLiveEpgSourceOrder = (epgSourceIds: number[]) =>
  request(api.PUT('/admin/live/epg/sources/order', { body: { epgSourceIds } }));

/** «Jetzt laden»: the job `livetv.epg.import` with manual priority. */
export const refreshLiveEpgSource = (epgSourceId: number) =>
  request(
    api.POST('/admin/live/epg/sources/{epgSourceId}/refresh', {
      params: { path: { epgSourceId } },
    }),
  );

/** «Trotzdem übernehmen»: the file of the newest held run, without the check (09 3.6). */
export const acceptHeldLiveEpgImport = (epgSourceId: number) =>
  request(
    api.POST('/admin/live/epg/sources/{epgSourceId}/accept-held', {
      params: { path: { epgSourceId } },
    }),
  );

/** The filter of LA-11: modes (several combine with OR) and the folded channel name. */
export interface LiveEpgMappingFilter {
  mode?: LiveEpgMappingMode[];
  q?: string;
}

/** Every channel's mapping of the filter, read page by page as the virtual table scrolls. */
export const liveEpgMappingsSource = (
  filter: LiveEpgMappingFilter,
): PagedSource<LiveEpgMappingPage, LiveEpgMapping> => ({
  key: [...liveAdminKeys.epgMappings, 'list', filter],
  fetch: (offset, limit, signal) =>
    request(
      api.GET('/admin/live/epg/mappings', {
        params: { query: { ...filter, offset, limit } },
        signal,
      }),
    ),
  items: (page) => page.items,
  total: (page) => page.total,
  id: (mapping) => mapping.channelId,
});

/** «Bestätigen» of chosen suggestions, or «Alle sicheren übernehmen» (`allRank: 90`). */
export const acceptLiveEpgSuggestions = (body: LiveEpgSuggestionAccept) =>
  request(api.POST('/admin/live/epg/mappings/accept-suggestions', { body }));

/** «Automatisch zuordnen»: only channels without a mapping, only by an id. */
export const runLiveEpgAutoMapping = () => request(api.POST('/admin/live/epg/mappings/auto', {}));

/** A mapping by hand (`manual`) or «Ohne Programmdaten» (`none`); one per channel (DR-19). */
export const setLiveEpgMapping = (channelId: number, body: LiveEpgMappingWrite) =>
  request(
    api.PUT('/admin/live/epg/mappings/{channelId}', { params: { path: { channelId } }, body }),
  );

export const removeLiveEpgMapping = (channelId: number) =>
  request(api.DELETE('/admin/live/epg/mappings/{channelId}', { params: { path: { channelId } } }));

/** The EPG channels of every source that match `q` (at least 2 characters), with two programmes. */
export const liveEpgChannelsQuery = (q: string) =>
  queryOptions({
    queryKey: [...liveAdminKeys.all, 'epg', 'channels', q] as const,
    queryFn: ({ signal }) =>
      request(api.GET('/admin/live/epg/channels', { params: { query: { q } }, signal })),
    enabled: q.length >= 2,
  });

// Reception (stage 3, contract 1.50.0): the named schedules of LA-09.

/** The schedules by name, with their windows and the number of channels on them. */
export const liveSchedulesQuery = queryOptions({
  queryKey: liveAdminKeys.schedules,
  queryFn: ({ signal }) => request(api.GET('/admin/live/schedules', { signal })),
});

export const createLiveSchedule = (body: LiveScheduleWrite) =>
  request(api.POST('/admin/live/schedules', { body }));

/** Only sent fields change; `windows` replaces every window. */
export const updateLiveSchedule = (scheduleId: number, body: LiveScheduleWrite) =>
  request(
    api.PATCH('/admin/live/schedules/{scheduleId}', { params: { path: { scheduleId } }, body }),
  );

/** Its channels fall back to «Standard» in the same step; 409 `default_schedule` for the default. */
export const deleteLiveSchedule = (scheduleId: number) =>
  request(api.DELETE('/admin/live/schedules/{scheduleId}', { params: { path: { scheduleId } } }));

/** How many channels have this strategy filter (one row read, the total counts). */
export const liveStrategyCountQuery = (strategy: LiveStrategyFilter) =>
  queryOptions({
    queryKey: [...liveAdminKeys.channels, 'strategyCount', strategy] as const,
    queryFn: async ({ signal }) =>
      (
        await request(
          api.GET('/admin/live/channels', {
            params: { query: { strategy: [strategy], limit: 1 } },
            signal,
          }),
        )
      ).total,
  });

/** The storage location «Timeshift» with its sums and the orphans (LA-16, stage 4): no buffer. */
export const liveStorageQuery = queryOptions({
  queryKey: liveAdminKeys.storage,
  queryFn: ({ signal }) => request(api.GET('/admin/live/storage', { signal })),
});

/**
 * The writable mounted folders the location of a role may move to; only these are accepted (rule 4).
 * Since contract 1.52.0 the server lists them per role (in sandbox mode `<cache>/live/recordings` for
 * «Aufnahmen»).
 */
export const liveStorageCandidatesQuery = (role: LiveStorageRole = 'timeshift') =>
  queryOptions({
    queryKey: [...liveAdminKeys.storage, 'candidates', role] as const,
    queryFn: ({ signal }) =>
      request(api.GET('/admin/live/storage/candidates', { params: { query: { role } }, signal })),
  });

const ofRole = (role: LiveStorageRole) => ({ params: { path: { role } } }) as const;

/**
 * Checks a candidate without changing anything (step 2 of «Ort ändern …»), for the location
 * «Timeshift» or, since stage 5, «Aufnahmen».
 */
export const validateLiveStorage = (path: string, role: LiveStorageRole = 'timeshift') =>
  request(api.POST('/admin/live/storage/{role}/validate', { ...ofRole(role), body: { path } }));

/**
 * Moves the location: new buffers or recordings go there, running ones stay at the old place (an
 * earlier location «Aufnahmen» stays `read_only` until it is empty). A folder the check answered
 * with a `renewal` goes only with its `confirmation`, after the administrator confirmed it.
 */
export const setLiveStorage = ({
  path,
  confirmation,
  role = 'timeshift',
}: {
  path: string;
  confirmation?: string;
  role?: LiveStorageRole;
}) =>
  request(
    api.PUT('/admin/live/storage/{role}', {
      ...ofRole(role),
      body: confirmation === undefined ? { path } : { path, confirmation },
    }),
  );

/** Changes the reserve of the location (LTV-019.13); only the sent fields change. */
export const updateLiveStorageReserve = (
  reserve: NonNullable<LiveStorageLocationUpdate['reserve']>,
  role: LiveStorageRole = 'timeshift',
) => request(api.PATCH('/admin/live/storage/{role}', { ...ofRole(role), body: { reserve } }));

/**
 * Changes the location «Aufnahmen» (stage 5): its limit «insgesamt höchstens» (`capBytes`, 0 = none)
 * and its reserve; only the sent fields change.
 */
export const updateLiveRecordingStorage = (body: LiveStorageLocationUpdate) =>
  request(api.PATCH('/admin/live/storage/{role}', { ...ofRole('recordings'), body }));

/** Checks the location in use now, like the server does every minute. */
export const checkLiveStorage = (role: LiveStorageRole = 'timeshift') =>
  request(api.POST('/admin/live/storage/{role}/check', ofRole(role)));

/**
 * Deletes the orphan files of the locations «Aufnahmen» (stage 5, E-28-45 (A)), only with their
 * number as `confirm`; a number that changed meanwhile answers 409 `orphans_changed`.
 */
export const deleteLiveOrphanRecordings = (confirm: number) =>
  request(api.DELETE('/admin/live/storage/orphans', { params: { query: { confirm } } }));

/** Deletes the files of ended buffers now; never a running buffer. */
export const cleanupLiveStorage = () => request(api.POST('/admin/live/storage/cleanup'));

/**
 * The recording quota of one account (LA-16 «Kontingent ändern …», LA-22): only `live.quotaBytes`
 * changes, 0 = back to the default quota; a quota below the use is stored (`overQuota`), nothing
 * is deleted (E-28-46 (a)). Also for an administrator's account.
 */
export const setAccountRecordingQuota = (accountId: number, quotaBytes: number) =>
  request(
    api.PATCH('/admin/accounts/{id}', {
      params: { path: { id: accountId } },
      body: { live: { quotaBytes } },
    }),
  );
