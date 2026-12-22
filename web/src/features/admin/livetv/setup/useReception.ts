import { useQueries, useQuery } from '@tanstack/react-query';
import { liveGrantsQuery, liveMulticastQuery, liveSourcesQuery, liveStatusQuery } from '../queries';
import { isChecking } from './channelCheck';
import { listMembersQuery, liveListsQuery } from './queries';
import { useNetworkOpen } from './useNetworkOpen';
import { CHECKED_LISTS_MAX } from './useSignalChecks';

/** A check may still run when its step was left early. */
const CHECK_POLL_MS = 3_000;

/**
 * What is known of the reception of a saved source (step 5): `ready` needs no network of its own or
 * a checked channel arrived; `open` waits for a grant or the companion; `silent` had checks and
 * none arrived; `unchecked` has no result, as after a restart of the server, which keeps them in
 * memory only.
 */
export type Reception = 'loading' | 'ready' | 'open' | 'silent' | 'unchecked';

export function useReception(sourceId: number): Reception {
  const sources = useQuery(liveSourcesQuery);
  const grants = useQuery({ ...liveGrantsQuery, refetchOnMount: 'always' });
  const multicast = useQuery(liveMulticastQuery);
  const isOpen = useNetworkOpen().has(sourceId);
  const kind = sources.data?.find((source) => source.id === sourceId)?.kind;
  const isGranted = (grants.data?.grants ?? []).some(
    (grant) =>
      grant.sourceId === sourceId && grant.kind === 'multicast' && grant.state === 'granted',
  );
  const asks = isGranted && !isOpen;
  const status = useQuery({
    ...liveStatusQuery,
    refetchOnMount: 'always',
    enabled: asks,
    refetchInterval: ({ state }) => (state.data?.checks?.some(isChecking) ? CHECK_POLL_MS : false),
  });
  // The checks name their channel only; the lists know which channels are of this source.
  const lists = useQuery({ ...liveListsQuery, enabled: asks });
  const checkedLists = (asks ? (lists.data?.lists ?? []) : [])
    .filter((list) => list.count > 0)
    .slice(0, CHECKED_LISTS_MAX);
  const { own, isReading } = useQueries({
    // A short list names all its channels already.
    queries: checkedLists
      .filter((list) => list.count > list.first.length)
      .map((list) => listMembersQuery(list.id)),
    combine: (answers) => ({
      own: [
        ...checkedLists.flatMap((list) => list.first),
        ...answers.flatMap(({ data }) => data ?? []),
      ]
        .filter((member) => member.sourceId === sourceId && member.multicast)
        .map((member) => member.channelId),
      isReading: answers.some((answer) => answer.isPending),
    }),
  });

  if (kind === 'xtream') return 'ready';
  if (isOpen) return 'open';
  if (grants.isPending || multicast.isPending) return 'loading';
  if (grants.isError) return 'unchecked';
  if (!isGranted) return 'ready';
  if (status.isPending || lists.isPending || isReading) return 'loading';
  const ended = (status.data?.checks ?? []).filter(
    (check) => own.includes(check.channelId) && !isChecking(check),
  );
  if (ended.some((check) => check.state === 'ok')) return 'ready';
  return ended.length > 0 ? 'silent' : 'unchecked';
}
