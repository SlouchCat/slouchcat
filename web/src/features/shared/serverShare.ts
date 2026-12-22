import type { components } from '@slouchcat/api-client';
import { queryOptions } from '@tanstack/react-query';
import { api, request } from '@/api/client';

export type ServerShare = components['schemas']['ServerShare'];

/** What the server code is made of (concept 35, section 7): the public address and the key. */
export const serverShareQuery = queryOptions({
  queryKey: ['server-share'],
  queryFn: ({ signal }): Promise<ServerShare> => request(api.GET('/server/share', { signal })),
  // `always`: a browser that calls itself offline still reaches a server in the same network, and
  // a paused request would leave the invitation link waiting for good.
  networkMode: 'always',
  // The code stays as it is while someone scans it.
  refetchOnWindowFocus: false,
});
