import { type QueryClient, queryOptions, useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState } from 'react';
import { isApiError } from '@/api/client';
import { liveTvKeys, type LiveChannelCheck } from '../queries';
import { checkChannel } from './channelCheck';
import { listMembersQuery, type LiveListMember, liveListsQuery } from './queries';

/** One channel per list is received; of more lists than this only the first ones. */
export const CHECKED_LISTS_MAX = 10;

/** `waiting` for the ones before it; `unknown`: the check ended without an outcome. */
export type CheckState = 'waiting' | 'unknown' | LiveChannelCheck['state'];

/** The channel that stands for a list. */
export interface ListCheck {
  groupId: number;
  listName: string;
  channel: LiveListMember;
  state: CheckState;
  /** Why it failed. */
  problem?: LiveChannelCheck['problem'];
}

export interface SignalChecks {
  /** `failed`: not even the lists could be read. */
  state: 'idle' | 'running' | 'done' | 'failed';
  error: unknown;
  checks: readonly ListCheck[];
  start: () => void;
}

/**
 * The first multicast channel of each list that can be received, each channel once if possible.
 * One that comes by unicast says nothing about the network released here.
 */
async function channelsToCheck(queryClient: QueryClient, sourceId: number): Promise<ListCheck[]> {
  const { lists } = await queryClient.fetchQuery({ ...liveListsQuery, staleTime: 0 });
  const usable = (member: LiveListMember) =>
    member.sourceId === sourceId && member.multicast && member.enabled && !member.missing;
  const taken = new Set<number>();
  const out: ListCheck[] = [];
  for (const list of lists) {
    if (out.length >= CHECKED_LISTS_MAX) break;
    let members = list.first.filter(usable);
    const isPart = list.count > list.first.length;
    if (isPart && !members.some((member) => !taken.has(member.channelId))) {
      const all = await queryClient.fetchQuery({ ...listMembersQuery(list.id), staleTime: 0 });
      members = all.filter(usable);
    }
    const channel = members.find((member) => !taken.has(member.channelId));
    // A list whose only channels stand for others already needs no check of its own.
    if (!channel) continue;
    taken.add(channel.channelId);
    out.push({ groupId: list.id, listName: list.name, channel, state: 'waiting' });
  }
  return out;
}

/** The channels «Empfang prüfen» receives, for who asks later what became of them. */
export const checkedChannelsQuery = (sourceId: number) =>
  queryOptions({
    queryKey: [...liveTvKeys.all, 'lists', 'checked', sourceId],
    queryFn: async ({ client }) =>
      (await channelsToCheck(client, sourceId)).map(({ channel }) => channel.channelId),
  });

/** «Empfang prüfen»: one channel per list of the source, one after the other (4.5 point 4). */
export function useSignalChecks(sourceId: number): SignalChecks {
  const queryClient = useQueryClient();
  const [state, setState] = useState<SignalChecks['state']>('idle');
  const [checks, setChecks] = useState<readonly ListCheck[]>([]);
  const [error, setError] = useState<unknown>(null);
  const run = useRef<AbortController | null>(null);
  useEffect(
    () => () => {
      run.current?.abort();
      run.current = null;
    },
    [],
  );

  const start = useCallback(() => {
    run.current?.abort();
    const controller = new AbortController();
    run.current = controller;
    const { signal } = controller;
    setState('running');
    setChecks([]);
    setError(null);
    const go = async () => {
      const targets = await channelsToCheck(queryClient, sourceId);
      signal.throwIfAborted();
      setChecks(targets);
      const mark = (groupId: number, next: Pick<ListCheck, 'state' | 'problem'>) =>
        setChecks((now) =>
          now.map((check) => (check.groupId === groupId ? { ...check, ...next } : check)),
        );
      for (const { groupId, channel } of targets) {
        const { channelId } = channel;
        const outcome = await checkChannel(
          queryClient,
          channelId,
          signal,
          ({ state: now, problem }) => mark(groupId, { state: now, problem }),
        ).catch((reason: unknown) => {
          // One channel that cannot be checked does not end the run for the others.
          if (signal.aborted || !isApiError(reason)) throw reason;
          return null;
        });
        signal.throwIfAborted();
        if (outcome === null) mark(groupId, { state: 'unknown' });
      }
      setState('done');
    };
    go().catch((reason: unknown) => {
      if (signal.aborted) return;
      setError(reason);
      setState('failed');
    });
  }, [queryClient, sourceId]);

  return { state, error, checks, start };
}
