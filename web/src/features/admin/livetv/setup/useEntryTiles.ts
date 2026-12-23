import { useQueries } from '@tanstack/react-query';
import { useMemo } from 'react';
import type { LiveEntryRef } from '../queries';
import { type LiveEntryTile, TILES_PAGE_MAX } from './queries';
import { keyOf } from './setupState';
import { entryTilesQuery } from './stepQueries';

/**
 * Names and logos of the channels on screen. `refs` is every chosen channel; it is read in fixed
 * parts, and only the parts with a shown channel, so a row that moves on asks nothing twice.
 */
export function useEntryTiles(
  sourceId: number,
  refs: readonly LiveEntryRef[],
  shown: readonly string[],
): { tiles: ReadonlyMap<string, LiveEntryTile>; isPending: boolean } {
  const { parts, partOf } = useMemo(() => {
    const parts: LiveEntryRef[][] = [];
    const partOf = new Map<string, number>();
    refs.forEach((ref, index) => {
      const part = Math.floor(index / TILES_PAGE_MAX);
      (parts[part] ??= []).push(ref);
      partOf.set(keyOf(ref), part);
    });
    return { parts, partOf };
  }, [refs]);
  const needed = [...new Set(shown.flatMap((key) => partOf.get(key) ?? []))].sort((a, b) => a - b);
  return useQueries({
    queries: needed.map((part) => entryTilesQuery(sourceId, parts[part] ?? [])),
    combine: (answers) => ({
      tiles: new Map(
        answers.flatMap(({ data }) => (data ?? []).map((tile) => [keyOf(tile.ref), tile])),
      ),
      isPending: answers.some((answer) => answer.isPending),
    }),
  });
}
