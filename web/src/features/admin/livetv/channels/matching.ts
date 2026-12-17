// Which chosen channels still match a new filter (the mockup's «Auswahl beim Filterwechsel»),
// without reading the list: the server counts how many hits of the new filter lie outside a set
// of ids (a dry run of `updateLiveChannels` with the filter and those ids as exceptions), so the
// ids of the set that match are the hits minus that count. A set that matches partly is split in
// halves until each half matches wholly or not at all. Few requests for a few chosen channels;
// never a list of the hits.

/**
 * The hits of the new filter outside `ids` (`matching - |ids ∩ hits|`), from the server.
 */
export type CountOutside = (ids: readonly number[]) => Promise<number>;

/**
 * The ids of `ids` that are hits of the filter; `matching` is its hit count (page 0 of the search).
 * `max` caps the ids one request may carry as exceptions (SELECTION_IDS_MAX).
 */
export async function idsMatching(
  ids: readonly number[],
  matching: number,
  countOutside: CountOutside,
  max: number,
): Promise<Set<number>> {
  const out = new Set<number>();
  const inside = async (part: readonly number[]) => matching - (await countOutside(part));
  const visit = async (part: readonly number[], known?: number): Promise<void> => {
    if (part.length === 0) return;
    const count = known ?? (await inside(part));
    if (count <= 0) return;
    if (count >= part.length) {
      for (const id of part) out.add(id);
      return;
    }
    const half = Math.ceil(part.length / 2);
    const first = part.slice(0, half);
    const firstCount = await inside(first);
    await visit(first, firstCount);
    await visit(part.slice(half), count - firstCount);
  };
  for (let start = 0; start < ids.length; start += max) {
    // One part after the other: each count is a full scan of the offer on the server.
    await visit(ids.slice(start, start + max));
  }
  return out;
}
