import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { isLoopback } from '@/lib/serverCode';
import { serverShareQuery, type ServerShare } from '../../shared/serverShare';

/**
 * The address an invitation link starts with (concept 35, section 6): the server's public one,
 * else the one this browser is connected through, either because none is set (`own`) or because
 * the answer did not come (`failed`).
 */
export interface InvitationAddress {
  base: string;
  source: 'public' | 'own' | 'failed';
}

/** How long a created link waits for the address: it is shown only once, so not for good. */
export const ADDRESS_DEADLINE_MS = 5000;

/** The address for the server's answer; null stands for a failed request. */
export function invitationAddress(
  share: ServerShare | null,
  ownAddress: string,
): InvitationAddress {
  if (!share) return { base: ownAddress, source: 'failed' };
  // A loopback address counts as not set, as for the server code (section 3.2).
  return share.publicUrl && !isLoopback(share.publicUrl)
    ? { base: share.publicUrl.replace(/\/+$/, ''), source: 'public' }
    : { base: ownAddress, source: 'own' };
}

/** The whole link; the server names only its path (`InvitationCreated.url`). */
export const invitationLink = (address: InvitationAddress, path: string) =>
  `${address.base}${path}`;

/**
 * Asks the server for its public address when the dialog opens and keeps the first answer, or its
 * failure: null until then. Once the invitation is created, an answer that stays away counts as
 * failed after `ADDRESS_DEADLINE_MS`. A later answer changes nothing, because the link is selected
 * and copied the moment it appears.
 */
export function useInvitationAddress(isCreated: boolean): InvitationAddress | null {
  const share = useQuery(serverShareQuery);
  const [address, setAddress] = useState<InvitationAddress | null>(null);
  const isWaiting = isCreated && address === null;
  useEffect(() => {
    if (!isWaiting) return;
    const deadline = window.setTimeout(
      () => setAddress((first) => first ?? invitationAddress(null, window.location.origin)),
      ADDRESS_DEADLINE_MS,
    );
    return () => window.clearTimeout(deadline);
  }, [isWaiting]);
  // Adjusted while rendering (no effect): the link shows in the render that brings the answer.
  if (!address && share.isFetchedAfterMount && !share.isFetching) {
    const first = invitationAddress(
      share.isError ? null : (share.data ?? null),
      window.location.origin,
    );
    setAddress(first);
    return first;
  }
  return address;
}
