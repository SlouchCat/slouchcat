import { useQuery } from '@tanstack/react-query';
import { liveGrantsQuery, liveMulticastQuery } from '../queries';

/**
 * The sources whose network waits (concept 34, 4.5): a proposal is open that can be
 * decided, or multicast channels are granted and the companion is off. It follows from what the
 * server has; nothing is stored for it.
 */
export function useNetworkOpen(): ReadonlySet<number> {
  const { data: grants } = useQuery(liveGrantsQuery);
  const { data: multicast } = useQuery(liveMulticastQuery);
  const isOff = multicast?.companion === 'missing';
  return new Set([
    ...(grants?.proposals ?? [])
      .filter((proposal) => !proposal.draft)
      .map((proposal) => proposal.sourceId),
    ...(grants?.grants ?? [])
      .filter((grant) => isOff && grant.kind === 'multicast' && grant.state === 'granted')
      .map((grant) => grant.sourceId),
  ]);
}
