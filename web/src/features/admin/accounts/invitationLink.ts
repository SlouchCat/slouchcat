import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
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

/** The address for the server's answer; null stands for a failed request. */
export function invitationAddress(
  share: ServerShare | null,
  ownAddress: string,
): InvitationAddress {
  if (!share) return { base: ownAddress, source: 'failed' };
  return share.publicUrl
    ? { base: share.publicUrl.replace(/\/+$/, ''), source: 'public' }
    : { base: ownAddress, source: 'own' };
}

/** The whole link; the server names only its path (`InvitationCreated.url`). */
export const invitationLink = (address: InvitationAddress, path: string) =>
  `${address.base}${path}`;

/**
 * Asks the server for its public address when the dialog opens and keeps the first answer, or its
 * failure: null until then. A later answer changes nothing, because the link is selected and
 * copied the moment it appears.
 */
export function useInvitationAddress(): InvitationAddress | null {
  const share = useQuery({
    ...serverShareQuery,
    // An address of a minute ago may have been changed under «Integrationen».
    staleTime: 0,
    refetchOnMount: 'always',
  });
  const [address, setAddress] = useState<InvitationAddress | null>(null);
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
