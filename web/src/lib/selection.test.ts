import { describe, expect, it } from 'vitest';
import {
  allLoadedSelected,
  capSelection,
  clearSelection,
  emptySelection,
  headState,
  isSelected,
  keepMatching,
  keepWithin,
  offersAllHits,
  SELECTION_IDS_MAX,
  selectAllHits,
  selectedCount,
  selectionRequest,
  selectLoaded,
  selectRange,
  toggleRow,
  withoutAnchor,
  type Selection,
} from './selection';

// The selection of a windowed list (concept 31, 20.3.8): ids, or all hits of the filter except
// some; the range with Shift over loaded rows; what a filter change keeps and drops; the shape
// the server gets.

const ids = (selection: Selection<number>) =>
  selection.mode === 'ids' ? [...selection.ids].sort((a, b) => a - b) : null;

describe('selection by id', () => {
  it('starts empty and toggles one row, which becomes the anchor', () => {
    const empty = emptySelection<number>();
    expect(selectedCount(empty, 100)).toBe(0);
    expect(headState(empty, 100)).toBe(false);

    const one = toggleRow(empty, 7, 3);
    expect(isSelected(one, 7)).toBe(true);
    expect(one.anchor).toBe(3);
    expect(selectedCount(one, 100)).toBe(1);
    expect(headState(one, 100)).toBe('mixed');
    // The old value stays as it was.
    expect(isSelected(empty, 7)).toBe(false);

    const off = toggleRow(one, 7, 3);
    expect(isSelected(off, 7)).toBe(false);
    expect(toggleRow(one, 7, 3, true)).toMatchObject({ mode: 'ids', anchor: 3 });
  });

  it('chooses a range from the anchor with Shift, either direction, skipping unloaded places', () => {
    // Places 0-4 loaded, 5-7 not yet, 8-9 loaded (pagedList leaves the gap empty).
    const rows = [10, 11, 12, 13, 14, undefined, undefined, undefined, 18, 19];
    const anchored = toggleRow(emptySelection<number>(), 11, 1);
    const down = selectRange(anchored, 8, rows);
    expect(ids(down)).toEqual([11, 12, 13, 14, 18]);
    expect(down.anchor).toBe(8);

    // Upwards from the new anchor, and dropping: the target is chosen, so the range drops.
    const up = selectRange(down, 2, rows);
    expect(ids(up)).toEqual([11]);

    // No anchor: a plain toggle. An empty place as target changes nothing.
    expect(ids(selectRange(emptySelection<number>(), 4, rows))).toEqual([14]);
    const unchanged = selectRange(anchored, 6, rows);
    expect(unchanged).toBe(anchored);
  });

  it('selects the loaded rows and then offers all hits', () => {
    const loaded = [1, 2, 3];
    const some = toggleRow(emptySelection<number>(), 2, 1);
    expect(allLoadedSelected(some, loaded)).toBe(false);
    expect(offersAllHits(some, loaded, 500)).toBe(false);

    const all = selectLoaded(some, loaded);
    expect(ids(all)).toEqual([1, 2, 3]);
    expect(allLoadedSelected(all, loaded)).toBe(true);
    expect(offersAllHits(all, loaded, 500)).toBe(true);
    // Every hit is loaded and chosen: nothing more to offer.
    expect(offersAllHits(all, loaded, 3)).toBe(false);
    expect(headState(all, 3)).toBe(true);
    // Nothing loaded: nothing to offer.
    expect(allLoadedSelected(all, [])).toBe(false);
  });
});

describe('selection of all hits', () => {
  it('counts hits minus exceptions and drops rows as exceptions', () => {
    const all = selectAllHits<number>();
    expect(selectedCount(all, 24903)).toBe(24903);
    expect(headState(all, 24903)).toBe(true);
    expect(isSelected(all, 99999)).toBe(true);

    const less = toggleRow(all, 5, 0, false);
    expect(less.mode).toBe('filter');
    expect(isSelected(less, 5)).toBe(false);
    expect(selectedCount(less, 24903)).toBe(24902);
    expect(headState(less, 24903)).toBe('mixed');
    expect(isSelected(toggleRow(less, 5, 0), 5)).toBe(true);
    // A range over loaded rows adds exceptions too.
    const range = selectRange(less, 3, [5, 6, 7, 8], false);
    expect(range.mode === 'filter' && [...range.except].sort()).toEqual([5, 6, 7, 8]);
    // All hits are chosen: no offer.
    expect(offersAllHits(all, [1, 2], 10)).toBe(false);
  });

  it('is sent as the filter with the exceptions, never as a list of ids', () => {
    const filter = { q: 'sport', groups: ['ch'] };
    const less = toggleRow(selectAllHits<number>(), 9, 0, false);
    expect(selectionRequest(less, filter, 4)).toEqual({
      selection: { filter, exceptIds: [9], expected: 4 },
    });
    const byId = toggleRow(emptySelection<number>(), 4, 0);
    expect(selectionRequest(byId, filter, 1)).toEqual({ ids: [4] });
  });

  it('clears to nothing', () => {
    expect(selectedCount(clearSelection<number>(), 10)).toBe(0);
    expect(clearSelection<number>().mode).toBe('ids');
  });
});

describe('after a filter change', () => {
  const even = (id: number) => id % 2 === 0;

  it('keeps chosen ids that still match and counts the dropped ones', () => {
    const chosen = selectLoaded(emptySelection<number>(), [1, 2, 3, 4, 6]);
    const result = keepMatching(chosen, { oldTotal: 50, matches: even });
    expect(ids(result.selection)).toEqual([2, 4, 6]);
    expect(result).toMatchObject({ kept: 3, dropped: 2 });
    expect(result.selection.anchor).toBeNull();
  });

  it('turns all hits into ids: known hits that match stay, the unchecked ones count as dropped', () => {
    const all = toggleRow(selectAllHits<number>(), 2, 1, false);
    // The old filter had 10 hits; the page knows 6 of them.
    const result = keepMatching(all, { oldTotal: 10, oldHits: [1, 2, 3, 4, 6, 6], matches: even });
    expect(result.selection.mode).toBe('ids');
    expect(ids(result.selection)).toEqual([4, 6]);
    // 9 chosen before (10 minus the exception), 2 kept.
    expect(result).toMatchObject({ kept: 2, dropped: 7 });
  });

  it('drops nothing when everything still matches', () => {
    const chosen = selectLoaded(emptySelection<number>(), [2, 4]);
    expect(keepMatching(chosen, { oldTotal: 2, matches: even })).toMatchObject({
      kept: 2,
      dropped: 0,
    });
  });
});

describe('id limit', () => {
  const range = (from: number, to: number) =>
    Array.from({ length: to - from + 1 }, (_, i) => from + i);

  it('stops adding ids at the limit of one request, keeping the ones chosen before', () => {
    const before = selectLoaded(emptySelection<number>(), range(1, SELECTION_IDS_MAX - 2));
    const { selection, capped } = capSelection(
      before,
      selectLoaded(before, range(1, SELECTION_IDS_MAX + 10)),
    );
    expect(capped).toBe(true);
    expect(selectedCount(selection, 0)).toBe(SELECTION_IDS_MAX);
    expect(isSelected(selection, SELECTION_IDS_MAX - 2)).toBe(true);
    // The first new ones fill the room, in the order the change added them.
    expect(isSelected(selection, SELECTION_IDS_MAX)).toBe(true);
    expect(isSelected(selection, SELECTION_IDS_MAX + 1)).toBe(false);
  });

  it('holds the exceptions of «all hits» to the same limit', () => {
    const all = selectAllHits<number>();
    let out = all;
    for (const id of range(1, 3)) out = toggleRow(out, id, id, false);
    const { selection, capped } = capSelection(all, out, 2);
    expect(capped).toBe(true);
    expect(selection).toMatchObject({ mode: 'filter', except: new Set([1, 2]) });
  });

  it('leaves a change within the limit and a change of form alone', () => {
    const one = toggleRow(emptySelection<number>(), 1, 0);
    expect(capSelection(emptySelection<number>(), one, 1)).toEqual({
      selection: one,
      capped: false,
    });
    const all = selectAllHits<number>();
    expect(capSelection(one, all, 0)).toEqual({ selection: all, capped: false });
  });
});

describe('the answer to a filter change', () => {
  it('keeps the chosen ids that match and drops the others', () => {
    const chosen = selectLoaded(emptySelection<number>(), [1, 2, 3]);
    const next = keepWithin(chosen, 'ids', [1, 2, 3], new Set([2]), new Set());
    expect(next).toEqual({ mode: 'ids', ids: new Set([2]), anchor: null });
  });

  it('lets a row changed by hand after the request win', () => {
    // Asked for 1, 2, 3; meanwhile 1 was dropped and 3 dropped and chosen again, 9 chosen.
    let chosen = selectLoaded(emptySelection<number>(), [1, 2, 3]);
    chosen = toggleRow(toggleRow(toggleRow(chosen, 1, 0, false), 3, 2, false), 3, 2, true);
    chosen = toggleRow(chosen, 9, 8, true);
    const next = keepWithin(chosen, 'ids', [1, 2, 3], new Set([1]), new Set([1, 3]));
    expect(next).toMatchObject({ mode: 'ids', ids: new Set([3, 9]) });
  });

  it('keeps the exceptions of «all hits» that are still hits', () => {
    const all = toggleRow(toggleRow(selectAllHits<number>(), 4, 0, false), 5, 1, false);
    const next = keepWithin(all, 'filter', [4, 5], new Set([5]), new Set());
    expect(next).toEqual({ mode: 'filter', except: new Set([5]), anchor: null });
  });

  it('leaves a selection alone that changed its form meanwhile', () => {
    const all = selectAllHits<number>();
    expect(keepWithin(all, 'ids', [1], new Set(), new Set())).toBe(all);
  });

  it('forgets the anchor of a range', () => {
    const one = toggleRow(emptySelection<number>(), 1, 4);
    expect(withoutAnchor(one).anchor).toBeNull();
    expect(withoutAnchor(emptySelection<number>())).toEqual(emptySelection<number>());
  });
});
