// The selection of a long list that the browser only holds in windows (concept 31, 20.3.8; the
// mockup's «Auswahl beim Filterwechsel» and «Lange Listen»). Two forms:
//
// - `ids`: the rows chosen one by one (a click, Space, Shift+Space, «select the loaded rows»);
// - `filter`: «all hits of the current filter, except these ids» after «Alle n Treffer auswählen».
//   The browser never lists 24 000 ids; the server gets the filter and the exceptions.
//
// Pure functions on an immutable value: every change returns a new selection. `anchor` is the
// position of the row last chosen by hand, the start of a range with Shift.

export type Selection<Id> =
  | { readonly mode: 'ids'; readonly ids: ReadonlySet<Id>; readonly anchor: number | null }
  | { readonly mode: 'filter'; readonly except: ReadonlySet<Id>; readonly anchor: number | null };

/** What the server gets for a bulk change: ids, or the filter with the ids left out. */
export type SelectionRequest<Id, F> =
  { ids: Id[] } | { selection: { filter: F; exceptIds: Id[]; expected: number } };

/** The most ids one request may carry (`updateLiveChannels`, concept 31, 20.3.6). */
export const SELECTION_IDS_MAX = 5000;

/** Nothing chosen. */
export function emptySelection<Id>(): Selection<Id> {
  return { mode: 'ids', ids: new Set<Id>(), anchor: null };
}

/** Whether the row with this id is chosen. */
export function isSelected<Id>(selection: Selection<Id>, id: Id): boolean {
  return selection.mode === 'ids' ? selection.ids.has(id) : !selection.except.has(id);
}

/** How many rows are chosen; `total` is the hit count of the current filter. */
export function selectedCount<Id>(selection: Selection<Id>, total: number): number {
  return selection.mode === 'ids' ? selection.ids.size : Math.max(0, total - selection.except.size);
}

/** The header checkbox: none, all hits, or some. */
export function headState<Id>(selection: Selection<Id>, total: number): boolean | 'mixed' {
  const count = selectedCount(selection, total);
  if (count === 0) return false;
  return count >= total ? true : 'mixed';
}

function withRow<Id>(selection: Selection<Id>, id: Id, on: boolean): Selection<Id> {
  if (selection.mode === 'ids') {
    if (selection.ids.has(id) === on) return selection;
    const ids = new Set(selection.ids);
    if (on) ids.add(id);
    else ids.delete(id);
    return { ...selection, ids };
  }
  if (selection.except.has(id) === !on) return selection;
  const except = new Set(selection.except);
  if (on) except.delete(id);
  else except.add(id);
  return { ...selection, except };
}

/**
 * Chooses or drops one row (a click on its box, Space). Without `on` it flips the row. The row
 * becomes the anchor of the next range.
 */
export function toggleRow<Id>(
  selection: Selection<Id>,
  id: Id,
  index: number,
  on: boolean = !isSelected(selection, id),
): Selection<Id> {
  return { ...withRow(selection, id, on), anchor: index };
}

/**
 * Shift+Space or Shift+click: every row from the anchor to `index` takes the state of the row at
 * `index` after the press (`on`, by default the opposite of its state now). `rows` holds the ids
 * by position as far as they are loaded (pagedList leaves the places between pages empty); empty
 * places are skipped, so a range never chooses a row nobody saw. Without an anchor it is a toggle.
 */
export function selectRange<Id>(
  selection: Selection<Id>,
  index: number,
  rows: readonly (Id | undefined)[],
  on?: boolean,
): Selection<Id> {
  const target = rows[index];
  if (target === undefined) return selection;
  const state = on ?? !isSelected(selection, target);
  if (selection.anchor === null) return toggleRow(selection, target, index, state);
  const from = Math.min(selection.anchor, index);
  const to = Math.max(selection.anchor, index);
  let next = selection;
  for (let position = from; position <= to; position += 1) {
    const id = rows[position];
    if (id !== undefined) next = withRow(next, id, state);
  }
  return { ...next, anchor: index };
}

/** Chooses every loaded row (the header checkbox while not all hits are loaded). */
export function selectLoaded<Id>(selection: Selection<Id>, loaded: Iterable<Id>): Selection<Id> {
  let next = selection;
  for (const id of loaded) next = withRow(next, id, true);
  return next;
}

/** Whether every loaded row is chosen: then the bar offers «Alle n Treffer auswählen». */
export function allLoadedSelected<Id>(selection: Selection<Id>, loaded: Iterable<Id>): boolean {
  let any = false;
  for (const id of loaded) {
    any = true;
    if (!isSelected(selection, id)) return false;
  }
  return any;
}

/**
 * Whether the bar offers «Alle n Treffer auswählen»: chosen one by one, every loaded row is
 * chosen, and the filter has more hits than that.
 */
export function offersAllHits<Id>(
  selection: Selection<Id>,
  loaded: Iterable<Id>,
  total: number,
): boolean {
  return (
    selection.mode === 'ids' && selection.ids.size < total && allLoadedSelected(selection, loaded)
  );
}

/** «Alle n Treffer auswählen»: every hit of the current filter, loaded or not. */
export function selectAllHits<Id>(): Selection<Id> {
  return { mode: 'filter', except: new Set<Id>(), anchor: null };
}

/** «Auswahl aufheben». */
export function clearSelection<Id>(): Selection<Id> {
  return emptySelection<Id>();
}

/** What a filter change left of the selection, and the counts for the line on screen. */
export interface KeptSelection<Id> {
  selection: Selection<Id>;
  /** Chosen rows that still match the new filter. */
  kept: number;
  /** Chosen rows that no longer match (or that the page could not check), now dropped. */
  dropped: number;
}

interface FilterChange<Id> {
  /** The hit count of the old filter (for a selection of all hits). */
  oldTotal: number;
  /**
   * The old filter's hits the page knows (the loaded rows, or a read of the server), for a
   * selection of all hits. Hits it does not list cannot be checked and count as dropped.
   */
  oldHits?: Iterable<Id>;
  /** Whether an id matches the new filter. */
  matches: (id: Id) => boolean;
}

/**
 * After a change of search or filters: what still matches stays chosen, the rest is dropped and
 * counted («1'342 ausgewählte Sender passen nicht zum neuen Filter und sind abgewählt; 1'969
 * bleiben ausgewählt»). The result is always chosen by id: «all hits» belonged to the old filter.
 */
export function keepMatching<Id>(
  selection: Selection<Id>,
  { oldTotal, oldHits = [], matches }: FilterChange<Id>,
): KeptSelection<Id> {
  const before = selectedCount(selection, oldTotal);
  const candidates =
    selection.mode === 'ids'
      ? selection.ids
      : [...new Set(oldHits)].filter((id) => !selection.except.has(id));
  const ids = new Set<Id>();
  for (const id of candidates) if (matches(id)) ids.add(id);
  return {
    selection: { mode: 'ids', ids, anchor: null },
    kept: ids.size,
    dropped: Math.max(0, before - ids.size),
  };
}

/**
 * The selection as the server takes it: the ids, or the current filter, its exceptions and how many
 * channels the page showed (`expected`; another number at the write is 409).
 */
export function selectionRequest<Id, F>(
  selection: Selection<Id>,
  filter: F,
  expected: number,
): SelectionRequest<Id, F> {
  return selection.mode === 'ids'
    ? { ids: [...selection.ids] }
    : { selection: { filter, exceptIds: [...selection.except], expected } };
}

/** Whether the selection is too large to send as ids (SELECTION_IDS_MAX). */
export function exceedsIdLimit<Id>(selection: Selection<Id>): boolean {
  return selection.mode === 'ids' && selection.ids.size > SELECTION_IDS_MAX;
}
