import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState } from 'react';
import { checkSignal, type CheckResult } from './channelCheck';
import { channelListsQuery, readListMembers, type LiveListMember } from './stepQueries';

/** One channel per list is received; of more lists than this only the first ones. */
export const CHECKED_LISTS_MAX = 10;

/** The channel that stands for a list. */
export interface ListCheck {
  groupId: number;
  listName: string;
  channel: LiveListMember;
  result: 'waiting' | 'checking' | CheckResult;
}

export interface SignalChecks {
  /** `failed`: not even the lists could be read. */
  state: 'idle' | 'running' | 'done' | 'failed';
  error: unknown;
  checks: readonly ListCheck[];
  start: () => void;
}

/** The first channel of each list that can be received, each channel once if possible. */
async function channelsToCheck(
  lists: readonly { id: number; name: string; count: number; first: LiveListMember[] }[],
  sourceId: number,
  signal: AbortSignal,
): Promise<ListCheck[]> {
  const usable = (member: LiveListMember) =>
    member.sourceId === sourceId && member.enabled && !member.missing;
  const taken = new Set<number>();
  const out: ListCheck[] = [];
  for (const list of lists) {
    if (out.length >= CHECKED_LISTS_MAX) break;
    let members = list.first.filter(usable);
    const isPart = list.count > list.first.length;
    if (isPart && !members.some((member) => !taken.has(member.channelId))) {
      members = (await readListMembers(list.id, signal)).filter(usable);
    }
    const channel = members.find((member) => !taken.has(member.channelId));
    // A list whose only channels stand for others already needs no check of its own.
    if (!channel) continue;
    taken.add(channel.channelId);
    out.push({ groupId: list.id, listName: list.name, channel, result: 'waiting' });
  }
  return out;
}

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
      const { lists } = await queryClient.fetchQuery({ ...channelListsQuery, staleTime: 0 });
      signal.throwIfAborted();
      const targets = await channelsToCheck(lists, sourceId, signal);
      signal.throwIfAborted();
      setChecks(targets);
      const mark = (groupId: number, result: ListCheck['result']) =>
        setChecks((now) =>
          now.map((check) => (check.groupId === groupId ? { ...check, result } : check)),
        );
      for (const { groupId, channel } of targets) {
        mark(groupId, 'checking');
        const result = await checkSignal(queryClient, channel, signal).catch(
          (): CheckResult => 'unknown',
        );
        // Aborted (the page closed, or a new run began): this run says nothing any more.
        signal.throwIfAborted();
        mark(groupId, result);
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
