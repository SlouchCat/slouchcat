import type { InvalidateQueryFilters, QueryClient, QueryFilters } from '@tanstack/react-query';

// Reading queries anew after a change was stored (a mutation's `onSuccess`), where the page acts
// on what the lists show afterwards (the focus after a row left).

/**
 * Invalidates the queries of `filters`, those on their first read as well. `invalidateQueries`
 * starts a read on its way again only when the query holds data already (query-core
 * `Query.fetch`: `cancelRefetch` needs data). A first read keeps running, and its answer, asked
 * for before the change, clears the mark: the view opened right before the change (a search
 * typed, a filter set) would show the list from before it. Such reads are cancelled first, but
 * only of the queries the invalidation reads again (`refetchType`, by default those in use): no
 * other read is lost, and none at all with `refetchType: 'none'`.
 */
export async function invalidateAfterChange(
  client: QueryClient,
  filters: InvalidateQueryFilters,
): Promise<void> {
  const { refetchType, ...query } = filters;
  const read = refetchType ?? query.type ?? 'active';
  if (read !== 'none') {
    await client.cancelQueries({
      ...query,
      type: read,
      fetchStatus: 'fetching',
      predicate: (entry) => entry.state.data === undefined && (query.predicate?.(entry) ?? true),
    });
  }
  await client.invalidateQueries(filters);
}

/**
 * Resolves once no query of `filters` is on its way, at once when none is. `invalidateQueries`
 * ends early when one of its reads is replaced meanwhile (the view changed to another key, a
 * second invalidation); what the change made of the lists is there only when they rest. A view
 * that changes its key ends the old read before it starts the new one, in one go: the cache is
 * looked at after that go (a microtask), not in between.
 */
export function queriesAtRest(client: QueryClient, filters: QueryFilters): Promise<void> {
  return new Promise((resolve) => {
    if (client.isFetching(filters) === 0) {
      resolve();
      return;
    }
    let queued = false;
    const look = () => {
      queued = false;
      if (client.isFetching(filters) > 0) return;
      stop();
      resolve();
    };
    const stop = client.getQueryCache().subscribe(() => {
      if (queued) return;
      queued = true;
      queueMicrotask(look);
    });
  });
}
