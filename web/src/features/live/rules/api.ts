import type { components } from '@slouchcat/api-client';
import {
  infiniteQueryOptions,
  keepPreviousData,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useDeferredValue } from 'react';
import { api, request } from '@/api/client';
import { liveKeys } from '../queries';
import { recordingKeys } from '../recordings/api';

// The viewer's API calls of the series and recurring recordings (contract 1.53.0, concept 28
// stage 6, 08 2.5): list, read, preview, create, change, end and «Gedächtnis leeren», and leaving
// out one appointment of a rule (`deleteLiveRecording?skip=true`). Every call answers 404 without
// the right «Aufnahmen»; the server says per rule what the profile may do (`actions`, rule 12), the
// pages show only those buttons. The keys hang below the recordings, so every change of a
// recording reads the rules again and the other way round.

export type LiveRule = components['schemas']['LiveRule'];
export type LiveRuleKind = components['schemas']['LiveRuleKind'];
export type LiveRuleCreate = components['schemas']['LiveRuleCreate'];
export type LiveRuleUpdate = components['schemas']['LiveRuleUpdate'];
export type LiveRulePreview = components['schemas']['LiveRulePreview'];
export type LiveRulePreviewItem = components['schemas']['LiveRulePreviewItem'];
export type LiveRuleSkipped = components['schemas']['LiveRuleSkipped'];
export type LiveRulePage = components['schemas']['LiveRulePage'];

/** A page of the list asks for this many rules (the contract allows 100). */
export const RULE_PAGE = 50;

export const ruleKeys = {
  all: [...recordingKeys.all, 'rules'] as const,
  list: (kind: LiveRuleKind, profileId?: number) =>
    [...recordingKeys.all, 'rules', 'list', kind, profileId ?? 0] as const,
  count: (kind: LiveRuleKind) => [...recordingKeys.all, 'rules', 'count', kind] as const,
  one: (id: string, profileId?: number) =>
    [...recordingKeys.all, 'rules', 'one', id, profileId ?? 0] as const,
};

/** The rules of one kind page by page (LS-11 «Serien», «Wiederkehrend», LS-14). */
export const ruleListQuery = (kind: LiveRuleKind, profileId?: number) =>
  infiniteQueryOptions({
    queryKey: ruleKeys.list(kind, profileId),
    queryFn: ({ pageParam, signal }) =>
      request(
        api.GET('/live/rules', {
          params: {
            query: {
              kind,
              offset: pageParam,
              limit: RULE_PAGE,
              ...(profileId !== undefined && { profileId }),
            },
          },
          signal,
        }),
      ),
    initialPageParam: 0,
    getNextPageParam: (last: LiveRulePage) => {
      const next = last.offset + last.items.length;
      return last.items.length > 0 && next < last.total ? next : undefined;
    },
    retry: false,
  });

/** The number of the own rules of a kind (the tabs of LS-11). */
export const ruleCountQuery = (kind: LiveRuleKind) =>
  queryOptions({
    queryKey: ruleKeys.count(kind),
    queryFn: async ({ signal }): Promise<number> =>
      (await request(api.GET('/live/rules', { params: { query: { kind, limit: 1 } }, signal })))
        .total,
    retry: false,
  });

/** One rule with its next appointments and the airings it skips (LS-11 opened, LS-14). */
export const ruleQuery = (id: string, profileId?: number) =>
  queryOptions({
    queryKey: ruleKeys.one(id, profileId),
    queryFn: ({ signal }): Promise<LiveRule> =>
      request(api.GET('/live/rules/{ruleId}', { params: { path: { ruleId: id } }, signal })),
    retry: false,
  });

/**
 * The appointments a rule would plan, before it is stored (LD-02, LD-03); with `ruleId` the
 * preview of a change of that rule. It stores nothing; the body waits for the typing to settle.
 */
export function useRulePreview(body: LiveRuleCreate | null, ruleId?: string) {
  const deferred = useDeferredValue(body);
  return useQuery({
    queryKey: [...ruleKeys.all, 'preview', ruleId ?? '', deferred] as const,
    queryFn: ({ signal }): Promise<LiveRulePreview> =>
      request(
        api.POST('/live/rules/preview', {
          params: { query: ruleId === undefined ? {} : { ruleId } },
          body: deferred!,
          signal,
        }),
      ),
    enabled: deferred !== null,
    placeholderData: keepPreviousData,
    retry: false,
    staleTime: 30_000,
  });
}

/** Reads the recordings, the rules and the details of programmes (`mine.ruleId`) again. */
function useRefresh() {
  const client = useQueryClient();
  return () =>
    Promise.all([
      client.invalidateQueries({ queryKey: recordingKeys.all }),
      client.invalidateQueries({ queryKey: [...liveKeys.all, 'programme'] }),
    ]);
}

/**
 * Records a series or a recurring time (LD-02, LD-03). `existed` is true when the server answered
 * 200 with the same rule that was there already (RD-10).
 */
export function useCreateRule() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: LiveRuleCreate) => {
      const call = api.POST('/live/rules', { body });
      const rule = await request(call);
      return { rule, existed: (await call).response.status === 200 };
    },
    onSettled: refresh,
  });
}

/** Changes a rule; 409 `live_conflict` with `changed` or `rule_exists` (LD-02, LD-03 «Ändern»). */
export function useUpdateRule() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: LiveRuleUpdate }) =>
      request(api.PATCH('/live/rules/{ruleId}', { params: { path: { ruleId: id } }, body })),
    onSettled: refresh,
  });
}

/** Ends a rule; its recordings stay (`keep`) or go as well (`delete`) (LD-06). */
export function useEndRule() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ id, recordings }: { id: string; recordings: 'keep' | 'delete' }) =>
      request(
        api.DELETE('/live/rules/{ruleId}', {
          params: { path: { ruleId: id }, query: { recordings } },
        }),
      ),
    onSettled: refresh,
  });
}

/** «Gedächtnis leeren»: the series forgets the episodes it recorded (11 2.4). */
export function useClearEpisodes() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (id: string) =>
      request(api.DELETE('/live/rules/{ruleId}/episodes', { params: { path: { ruleId: id } } })),
    onSettled: refresh,
  });
}

/** Leaves out one appointment of a rule; it does not come back (LD-06, Z-7). */
export function useSkipAppointment() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (id: string) =>
      request(
        api.DELETE('/live/recordings/{recordingId}', {
          params: { path: { recordingId: id }, query: { skip: true } },
        }),
      ),
    onSettled: refresh,
  });
}
