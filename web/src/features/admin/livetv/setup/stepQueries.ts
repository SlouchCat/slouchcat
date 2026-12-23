import type { components } from '@slouchcat/api-client';
import { queryOptions } from '@tanstack/react-query';
import { api, request } from '@/api/client';
import {
  EPG_SEARCH_MIN,
  liveTvKeys,
  type LiveEntryRef,
  type LiveEpgCandidate,
  type LiveEpgChannelHit,
} from '../queries';
import { REFS_MAX, searchLiveEntries, TILES_PAGE_MAX, type LiveEntryTile } from './queries';
import { keyOf } from './setupState';

// What the steps «Programm», «Netzwerk» and «Fertig», the page «Fernsehen» and the quality of a
// channel ask the server (concept 34, contract 1.62.0).

export type LiveEntryMatch = components['schemas']['LiveEntryMatch'];
export type LiveEntryMatches = components['schemas']['LiveEntryMatches'];

/**
 * The programme of the chosen channels, worked out against every channel in television. One request
 * names at most REFS_MAX of `removed`; the step says so when there are more.
 */
async function matchLiveEntries(
  refs: readonly LiveEntryRef[],
  removed: readonly LiveEntryRef[],
  guideSourceId: number,
  signal: AbortSignal,
): Promise<LiveEntryMatches> {
  const parts: LiveEntryRef[][] = [];
  for (let at = 0; at < refs.length; at += REFS_MAX) {
    parts.push(refs.slice(at, at + REFS_MAX));
  }
  const answers = await Promise.all(
    parts.map((part) =>
      request(
        api.POST('/admin/live/epg/match', {
          body: {
            refs: part,
            guideSourceId,
            ...(removed.length > 0 ? { removed: removed.slice(0, REFS_MAX) } : {}),
          },
          signal,
        }),
      ),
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

/**
 * `refsKey` stands for `refs` and `removed` in the key: thousands of references would be hashed
 * each render. `removed`: the channels the same change takes out of television; null while unknown.
 */
export const entryMatchesQuery = (
  refs: readonly LiveEntryRef[],
  removed: readonly LiveEntryRef[] | null,
  refsKey: string,
  guideSourceId: number,
) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'epg', 'match', guideSourceId, refsKey],
    queryFn: ({ signal }) => matchLiveEntries(refs, removed ?? [], guideSourceId, signal),
    enabled: refs.length > 0 && removed !== null,
    refetchInterval: ({ state }) => (state.data?.loading ? GUIDE_POLL_MS : false),
  });

/** The tiles (name, logo, qualities) of some references of a source, at most TILES_PAGE_MAX. */
export const entryTilesQuery = (sourceId: number, refs: readonly LiveEntryRef[]) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'entries', sourceId, 'refs', refs.map(keyOf).join()],
    queryFn: async ({ signal }): Promise<LiveEntryTile[]> =>
      (await searchLiveEntries(sourceId, { refs: [...refs], limit: TILES_PAGE_MAX }, signal))
        .entries,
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
