import type { LiveEntryTile } from '../queries';
import { keyOf, type Edits, type ListView, type RefKey } from '../setupState';

// Which list holds which tile. A wall asks this for every tile and every list, so the changes of a
// list are looked up, never walked.

/** What the changes put into a list and take out of it. */
interface ChangedKeys {
  add: ReadonlySet<RefKey>;
  remove: ReadonlySet<RefKey>;
}

/** The changes of every changed list, by its id. */
export const changedKeys = (edits: Edits): ReadonlyMap<string, ChangedKeys> =>
  new Map(
    edits.lists.map((list) => [list.id, { add: new Set(list.add), remove: new Set(list.remove) }]),
  );

/** Every way a draft may name the channel of a tile: any of its qualities. */
export const tileKeys = (tile: LiveEntryTile): RefKey[] => [
  ...new Set([
    keyOf(tile.ref),
    ...tile.qualities.map((quality) => keyOf({ entryId: quality.entryId })),
  ]),
];

/** Whether a list holds the tile: put in here, or stored and not taken out here. */
export function holdsTile(
  view: ListView,
  changed: ReadonlyMap<string, ChangedKeys>,
  tile: LiveEntryTile,
): boolean {
  const all = tileKeys(tile);
  const own = changed.get(view.id);
  if (own && all.some((key) => own.add.has(key))) return true;
  return (
    view.groupId !== undefined &&
    tile.groupIds.includes(view.groupId) &&
    !(own && all.some((key) => own.remove.has(key)))
  );
}
