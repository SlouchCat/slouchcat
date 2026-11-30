import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useRef } from 'react';
import { mostlyWaiting, waitingChannels } from './netTargets';
import { liveAdminKeys, liveOverviewQuery } from './queries';
import type { LiveSource } from './types';

/**
 * The shown sources of which the server says that at least half of their channels wait for «Ziele
 * im Heimnetz» (the attention `source_not_permitted` of LA-01). New numbers of the sources (after
 * an import or a save) ask the overview again, so both say the same; a source without a waiting
 * channel is out at once.
 */
export function useMostlyWaiting(sources: readonly LiveSource[]): ReadonlySet<number> {
  const queryClient = useQueryClient();
  const overview = useQuery(liveOverviewQuery);
  const numbers = sources
    .map((source) => `${source.id}:${waitingChannels(source)}:${source.counts.active}`)
    .join();
  const shown = useRef(numbers);
  useEffect(() => {
    const before = shown.current;
    shown.current = numbers;
    // The first numbers come with the overview of this page; later ones are newer than it.
    if (before !== '' && before !== numbers)
      void queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
  }, [numbers, queryClient]);
  return useMemo(() => {
    const named = mostlyWaiting(overview.data?.attention ?? []);
    return new Set(
      sources.filter((s) => named.has(s.id) && waitingChannels(s) > 0).map((s) => s.id),
    );
  }, [overview.data, sources]);
}
