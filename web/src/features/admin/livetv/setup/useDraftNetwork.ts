import { useQuery } from '@tanstack/react-query';
import { useMemo } from 'react';
import { api, request } from '@/api/client';
import type { LiveSource } from '../queries';
import { setupKey } from './queries';
import type { DraftSave } from './useDraftSave';

/**
 * `needed`: a multicast network of the source waits for a decision once the draft is saved;
 * `unknown`: the server did not answer, so only the saving itself says it.
 */
export type DraftNetwork = 'needed' | 'none' | 'asking' | 'unknown';

/**
 * Whether the chosen channels need step 4 (concept 34, 4.5), as the server works it out from the
 * stored draft; so it holds after a reload and in another window. A list may be mixed, so the
 * answer belongs to the channels chosen, not to the source.
 */
export function useDraftNetwork(
  source: LiveSource,
  chosen: readonly string[],
  draft: Pick<DraftSave, 'flush'>,
  isAsked: boolean,
): DraftNetwork {
  const { id, kind } = source;
  const byKind = kind === 'multicast' ? 'needed' : kind === 'list' ? null : 'none';
  const channels = useMemo(() => chosen.join(), [chosen]);
  const { data, isError } = useQuery({
    // Beside the draft, not under `liveTvKeys`: a refresh of the administration does not ask again.
    queryKey: [...setupKey(id), 'network', channels],
    queryFn: async ({ signal }) => {
      // The proposals come from the draft at the server: what was chosen last goes there first.
      await draft.flush();
      const { proposals } = await request(api.GET('/admin/live/grants', { signal }));
      return proposals.some((entry) => entry.sourceId === id && entry.kind === 'multicast');
    },
    enabled: isAsked && byKind === null,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
  if (byKind) return byKind;
  if (data !== undefined) return data ? 'needed' : 'none';
  return isError ? 'unknown' : 'asking';
}
