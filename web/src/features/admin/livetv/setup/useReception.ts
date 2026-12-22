import { useQuery } from '@tanstack/react-query';
import { liveGrantsQuery, liveMulticastQuery, liveSourcesQuery, liveStatusQuery } from '../queries';
import { isChecking } from './channelCheck';
import { useNetworkOpen } from './useNetworkOpen';
import { checkedChannelsQuery } from './useSignalChecks';

/** A check may still run when its step was left early. */
const CHECK_POLL_MS = 3_000;

/**
 * What is known of the reception of a saved source (step 5): `ready` has no multicast channel in
 * the lists or a checked channel arrived; `open` waits for a grant or the companion; `refused` has only refused
 * networks; `partly` has some of them, and no answer says which channels those are, so it never
 * counts as ready; `silent` had checks and none arrived; `unchecked` has no result, as after a
 * restart of the server, which keeps them in memory only; `idle` has none either, and its channels
 * are all off or gone from the source, so there is nothing to check.
 */
export type Reception =
  'loading' | 'ready' | 'open' | 'refused' | 'partly' | 'silent' | 'unchecked' | 'idle';

export function useReception(sourceId: number): Reception {
  const sources = useQuery(liveSourcesQuery);
  const grants = useQuery({ ...liveGrantsQuery, refetchOnMount: 'always' });
  const multicast = useQuery(liveMulticastQuery);
  const isOpen = useNetworkOpen().has(sourceId);
  const kind = sources.data?.find((source) => source.id === sourceId)?.kind;
  const decided = (grants.data?.grants ?? []).filter(
    (grant) => grant.sourceId === sourceId && grant.kind === 'multicast',
  );
  const isGranted = decided.some((grant) => grant.state === 'granted');
  const isRefused = decided.some((grant) => grant.state === 'refused');
  const asks = decided.length > 0 && !isOpen;
  const status = useQuery({
    ...liveStatusQuery,
    refetchOnMount: 'always',
    enabled: asks,
    refetchInterval: ({ state }) => (state.data?.checks?.some(isChecking) ? CHECK_POLL_MS : false),
  });
  const checked = useQuery({
    ...checkedChannelsQuery(sourceId),
    refetchOnMount: 'always',
    enabled: asks,
  });

  if (kind === 'xtream') return 'ready';
  if (isOpen) return 'open';
  if (grants.isPending || multicast.isPending) return 'loading';
  if (grants.isError) return 'unchecked';
  if (decided.length === 0) return 'ready';
  if (checked.isPending) return 'loading';
  // An old decision whose channels are in no list any more says nothing about these lists.
  if (checked.data?.hasMulticast === false) return 'ready';
  if (!isGranted) return 'refused';
  if (checked.isError) return 'unchecked';
  if (status.isPending) return 'loading';
  const best = isRefused ? 'partly' : 'ready';
  const { channelIds } = checked.data;
  if (channelIds.length === 0) return isRefused ? 'partly' : 'idle';
  const ended = (status.data?.checks ?? []).filter(
    (check) => channelIds.includes(check.channelId) && !isChecking(check),
  );
  if (ended.some((check) => check.state === 'ok')) return best;
  return ended.length > 0 ? 'silent' : 'unchecked';
}
