import type { components } from '@slouchcat/api-client';
import { queryOptions } from '@tanstack/react-query';
import { api, apiUrl, request } from '@/api/client';
import {
  EPG_SEARCH_MIN,
  liveTvKeys,
  type LiveEntryRef,
  type LiveEpgCandidate,
  type LiveEpgChannelHit,
} from '../queries';

// What the steps «Programm», «Netzwerk» and «Fertig», the page «Fernsehen» and the quality of a
// channel ask the server (concept 34, contract 1.62.0).

export type LiveSetup = components['schemas']['LiveSetup'];
export type LiveEntryMapping = components['schemas']['LiveEntryMapping'];
export type LiveEntryMatch = components['schemas']['LiveEntryMatch'];
export type LiveEntryMatches = components['schemas']['LiveEntryMatches'];
export type LiveEntryTile = components['schemas']['LiveEntryTile'];
export type LiveListsSaved = components['schemas']['LiveListsSaved'];
export type LiveListMember = components['schemas']['LiveListMember'];
export type LiveListOverview = components['schemas']['LiveListOverview'];
export type LiveLists = components['schemas']['LiveLists'];
export type LiveQuality = components['schemas']['LiveQuality'];

/** The most references `matchLiveEntries` takes in one call. */
const MATCH_REFS_MAX = 5000;
/** The most tiles `searchLiveEntries` answers in one page. */
export const TILES_MAX = 200;

/** One reference as a key: `e12` an entry of a list, `c7` the channel of a single address. */
export const refKey = (ref: LiveEntryRef): string =>
  ref.entryId !== undefined ? `e${ref.entryId}` : `c${ref.channelId}`;

/** The programme of the chosen channels, worked out against every channel in television. */
async function matchLiveEntries(
  refs: readonly LiveEntryRef[],
  guideSourceId: number,
  signal: AbortSignal,
): Promise<LiveEntryMatches> {
  const parts: LiveEntryRef[][] = [];
  for (let at = 0; at < refs.length; at += MATCH_REFS_MAX) {
    parts.push(refs.slice(at, at + MATCH_REFS_MAX));
  }
  const answers = await Promise.all(
    parts.map((part) =>
      request(api.POST('/admin/live/epg/match', { body: { refs: part, guideSourceId }, signal })),
    ),
  );
  return {
    matches: answers.flatMap((answer) => answer.matches),
    loading: answers.some((answer) => answer.loading),
    needsLoad: answers.some((answer) => answer.needsLoad),
  };
}

/** While programme data load, the step asks again this often. */
export const GUIDE_POLL_MS = 2_000;

/** `refsKey` stands for `refs` in the key: thousands of references would be hashed each render. */
export const entryMatchesQuery = (
  refs: readonly LiveEntryRef[],
  refsKey: string,
  guideSourceId: number,
) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'epg', 'match', guideSourceId, refsKey],
    queryFn: ({ signal }) => matchLiveEntries(refs, guideSourceId, signal),
    enabled: refs.length > 0,
    refetchInterval: ({ state }) => (state.data?.loading ? GUIDE_POLL_MS : false),
  });

/** The tiles (name, logo, qualities) of some references of a source, at most TILES_MAX. */
export const entryTilesQuery = (sourceId: number, refs: readonly LiveEntryRef[]) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'entries', sourceId, 'refs', refs.map(refKey).join()],
    queryFn: async ({ signal }): Promise<LiveEntryTile[]> =>
      (
        await request(
          api.POST('/admin/live/sources/{sourceId}/entries/search', {
            params: { path: { sourceId } },
            body: { refs: [...refs], limit: TILES_MAX },
            signal,
          }),
        )
      ).entries,
    enabled: refs.length > 0,
  });

/** The channels of one programme source like `q`, the most similar first. */
export const guideSearchQuery = (sourceId: number, q: string) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'epg', 'search', q, sourceId],
    queryFn: async ({ signal }): Promise<LiveEpgChannelHit[]> =>
      (
        await request(
          api.GET('/admin/live/epg/channels', { params: { query: { q, sourceId } }, signal }),
        )
      ).channels,
    enabled: q.length >= EPG_SEARCH_MIN,
    staleTime: 30_000,
  });

export type GuideTarget = Pick<LiveEpgCandidate, 'epgSourceId' | 'epgChannelId' | 'name' | 'now'>;

/** Every channel list with its first channels, and how many channels are in none. */
export const channelListsQuery = queryOptions({
  queryKey: [...liveTvKeys.all, 'lists'],
  queryFn: ({ signal }): Promise<LiveLists> => request(api.GET('/admin/live/lists', { signal })),
});

export const readListMembers = async (
  groupId: number,
  signal?: AbortSignal,
): Promise<LiveListMember[]> =>
  (
    await request(
      api.GET('/admin/live/lists/{groupId}/members', { params: { path: { groupId } }, signal }),
    )
  ).members;

export const channelListMembersQuery = (groupId: number) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'lists', groupId, 'members'],
    queryFn: ({ signal }) => readListMembers(groupId, signal),
  });

/** The step a draft is at. Apart from the draft of the open steps, which that page alone holds. */
export const draftStepQuery = (sourceId: number) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'sources', sourceId, 'draftStep'],
    queryFn: async ({ signal }): Promise<number> =>
      (
        await request(
          api.GET('/admin/live/sources/{sourceId}/setup', {
            params: { path: { sourceId } },
            signal,
          }),
        )
      ).step,
    retry: false,
  });

/** Moves every multicast grant of a source to another interface of the companion. */
export const setLiveGrantInterface = (sourceId: number, iface: string) =>
  request(
    api.PUT('/admin/live/sources/{sourceId}/grants/interface', {
      params: { path: { sourceId } },
      body: { interface: iface },
    }),
  );

/** The logo of an entry before it is in television, or of the channel of a single address. */
export const refLogoUrl = (ref: LiveEntryRef): string =>
  apiUrl(
    ref.entryId !== undefined
      ? `/admin/live/entries/${ref.entryId}/logo`
      : `/admin/live/channels/${ref.channelId}/logo`,
  );

// The addresses of the guided steps (concept 34; the router has them).

export const setupPaths = {
  add: '/admin/tv/neu',
  lists: '/admin/tv?tab=kanallisten',
  step: (sourceId: number, step: 2 | 3 | 4 | 5) =>
    `/admin/tv/quelle/${sourceId}/einrichten?schritt=${step}`,
};

/** «Entwurf verwerfen»: 409 `live_setup_done` when the source was saved in the meantime. */
export const discardLiveSetup = (sourceId: number) =>
  request(
    api.DELETE('/admin/live/sources/{sourceId}', {
      params: { path: { sourceId }, query: { onlySetup: true } },
    }),
  );
