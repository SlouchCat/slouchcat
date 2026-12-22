import type { components } from '@slouchcat/api-client';
import { queryOptions } from '@tanstack/react-query';
import { api, apiUrl, request } from '@/api/client';
import type { PagedSource } from '@/lib/pagedList';
import { liveTvKeys, type LiveEntryRef, type LiveSource } from '../queries';
import { keyOf } from './setupState';

// The guided steps and the channel lists (concept 34, contract 1.62.0): the tiles of a source, the
// lists with their members, the draft and the one operation that saves everything.

export type LiveSetup = components['schemas']['LiveSetup'];
export type LiveListChanges = components['schemas']['LiveListChanges'];
export type LiveEntryMapping = components['schemas']['LiveEntryMapping'];
export type LiveEntrySearch = components['schemas']['LiveEntrySearch'];
export type LiveEntryPage = components['schemas']['LiveEntryPage'];
export type LiveEntryTile = components['schemas']['LiveEntryTile'];
export type LiveListTheme = components['schemas']['LiveListTheme'];
export type LiveListMember = components['schemas']['LiveListMember'];
export type LiveListsSave = components['schemas']['LiveListsSave'];
export type LiveListsSaved = components['schemas']['LiveListsSaved'];
export type LiveQuality = components['schemas']['LiveQuality'];
export type LiveList = components['schemas']['LiveLists']['lists'][number];

/** The most references one request names (contract: `refs`, `idsOnly`). */
export const REFS_MAX = 5000;
/** The longest page of tiles. */
export const TILES_PAGE_MAX = 200;

export const searchLiveEntries = (
  sourceId: number,
  body: Partial<LiveEntrySearch>,
  signal?: AbortSignal,
): Promise<LiveEntryPage> =>
  request(
    api.POST('/admin/live/sources/{sourceId}/entries/search', {
      params: { path: { sourceId } },
      body: { limit: 100, ...body },
      signal,
    }),
  );

/** What the tile wall shows: a search, a group of the source, a suggestion's theme or what is new. */
export type TileFilter = Pick<LiveEntrySearch, 'q' | 'sourceGroupIds' | 'theme' | 'onlyNew'>;

export const tilesSource = (
  sourceId: number,
  filter: TileFilter,
): PagedSource<LiveEntryPage, LiveEntryTile> => ({
  key: [...liveTvKeys.all, 'entries', sourceId, filter],
  fetch: (offset, limit, signal) =>
    searchLiveEntries(sourceId, { ...filter, offset, limit }, signal),
  items: (page) => page.entries,
  total: (page) => page.matching,
  id: (tile) => keyOf(tile.ref),
});

/** The references of every tile of a filter («Alle n hinzufügen»), at most REFS_MAX. */
export const tileRefsQuery = (sourceId: number, filter: TileFilter, enabled: boolean) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'entries', sourceId, filter, 'refs'],
    queryFn: async ({ signal }) =>
      (await searchLiveEntries(sourceId, { ...filter, idsOnly: true }, signal)).refs ?? [],
    enabled,
  });

export const listSuggestionsQuery = (sourceId: number) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'suggestions', sourceId],
    queryFn: async ({ signal }) =>
      (
        await request(
          api.GET('/admin/live/sources/{sourceId}/suggestions', {
            params: { path: { sourceId } },
            signal,
          }),
        )
      ).suggestions,
  });

export const liveListsQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'lists'],
  queryFn: ({ signal }) => request(api.GET('/admin/live/lists', { signal })),
});

export const listMembersQuery = (groupId: number) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'lists', groupId, 'members'],
    queryFn: async ({ signal }): Promise<LiveListMember[]> =>
      (
        await request(
          api.GET('/admin/live/lists/{groupId}/members', {
            params: { path: { groupId } },
            signal,
          }),
        )
      ).members,
  });

// Apart from `liveTvKeys`: a refresh of the administration does not read the open draft again.
export const setupKey = (sourceId: number) => ['admin', 'liveSetup', sourceId] as const;

export const readLiveSetup = (sourceId: number, signal?: AbortSignal): Promise<LiveSetup> =>
  request(
    api.GET('/admin/live/sources/{sourceId}/setup', { params: { path: { sourceId } }, signal }),
  );

/** The draft of a source; 409 `live_setup_done` once the source is saved. Read once per visit. */
export const liveSetupQuery = (sourceId: number) =>
  queryOptions({
    queryKey: setupKey(sourceId),
    queryFn: ({ signal }) => readLiveSetup(sourceId, signal),
    // The page holds the draft from then on and is the one that writes it.
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });

/**
 * Stores the draft on the revision it was read with; 409 `live_setup_changed` on another one.
 * `keepalive` lets the request outlive the page (a reload, a closed tab).
 */
export const saveLiveSetup = (sourceId: number, body: LiveSetup, keepalive = false) =>
  request(
    api.PUT('/admin/live/sources/{sourceId}/setup', {
      params: { path: { sourceId } },
      body,
      ...(keepalive ? { keepalive } : {}),
    }),
  );

export const saveLiveLists = (body: LiveListsSave): Promise<LiveListsSaved> =>
  request(api.POST('/admin/live/lists', { body }));

type FileUpload = components['schemas']['LiveSourceFileUpload'];

/** A list from a file as the start of the guided steps; the server reads the parts in order. */
export const createSetupFile = (name: string, file: File): Promise<LiveSource> => {
  const form = new FormData();
  form.append('name', name);
  form.append('setup', 'true');
  form.append('file', file);
  return request(api.POST('/admin/live/sources/file', { body: form as unknown as FileUpload }));
};

/** The logo of an entry before it is in television, or of the channel of a single address. */
export const tileLogoUrl = (ref: LiveEntryRef): string =>
  ref.entryId !== undefined
    ? apiUrl(`/admin/live/entries/${ref.entryId}/logo`)
    : apiUrl(`/admin/live/channels/${ref.channelId}/logo`);

/**
 * «Entwurf verwerfen»: deletes a source that was never saved. `onlySetup` makes the server refuse
 * one that was saved meanwhile (409 `live_setup_done`), so this never takes channels away.
 */
export const discardLiveSetup = (sourceId: number) =>
  request(
    api.DELETE('/admin/live/sources/{sourceId}', {
      params: { path: { sourceId }, query: { onlySetup: true } },
    }),
  );
