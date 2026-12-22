import type { components } from '@slouchcat/api-client';
import { queryOptions } from '@tanstack/react-query';
import { api, request } from '@/api/client';

export type ServerShare = components['schemas']['ServerShare'];

/** The answer is two short values; longer than this means the connection hangs. */
const SHARE_TIMEOUT_MS = 10_000;

/** What the server code is made of (concept 35, section 7): the public address and the key. */
export const serverShareQuery = queryOptions({
  queryKey: ['server-share'],
  queryFn: ({ signal }): Promise<ServerShare> =>
    request(
      api.GET('/server/share', {
        // A connection that hangs ends in the error with «Erneut versuchen», not in a skeleton.
        signal: AbortSignal.any([signal, AbortSignal.timeout(SHARE_TIMEOUT_MS)]),
      }),
    ),
  // `always`: a browser that calls itself offline still reaches a server in the same network, and
  // a paused request would leave the invitation link waiting for good.
  networkMode: 'always',
  // Asked again wherever a code or a link is about to be shown: the public address may have been
  // changed since, here or in another tab.
  staleTime: 0,
  refetchOnMount: 'always',
  // Then the code stays as it is while someone scans it.
  refetchOnWindowFocus: false,
  refetchOnReconnect: false,
});
