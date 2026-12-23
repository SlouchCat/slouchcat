import { describe, expect, it, vi } from 'vitest';
import type { LiveEntryTile } from '../queries';
import { listViews, NO_EDITS, putIn, takeOut } from '../setupState';
import { changedKeys, holdsTile } from './tiles';

const tile = (id: number, groupIds: number[] = []): LiveEntryTile => ({
  ref: { entryId: id },
  name: `Kanal ${id}`,
  sourceGroupTitle: '',
  quality: 'HD',
  qualities: [
    { entryId: id, quality: 'HD' },
    { entryId: id + 1, quality: 'SD' },
  ],
  groupIds,
  missing: false,
  new: false,
  hasLogo: false,
});
const stored = [{ id: 3, name: 'Sport', hidden: false, count: 2 }];

describe('whether a list holds a tile', () => {
  it('knows it by any quality, put in here or stored and not taken out here', () => {
    const put = putIn(NO_EDITS, 'g3', ['e2'], () => false);
    const [view] = listViews(put, stored);
    const changed = changedKeys(put);
    expect(holdsTile(view!, changed, tile(1))).toBe(true);
    expect(holdsTile(view!, changed, tile(10))).toBe(false);
    expect(holdsTile(view!, changed, tile(10, [3]))).toBe(true);
    const out = takeOut(NO_EDITS, 'g3', ['e11'], () => true);
    expect(holdsTile(listViews(out, stored)[0]!, changedKeys(out), tile(10, [3]))).toBe(false);
  });

  it('never walks the changes of a list for a tile', () => {
    const keys = Array.from({ length: 5000 }, (_, n) => `e${n + 100}`);
    const edits = putIn(NO_EDITS, 'g3', keys, () => false);
    const [view] = listViews(edits, stored);
    const changed = changedKeys(edits);
    const { add } = view!.edit;
    const some = vi.spyOn(add as string[], 'some');
    const includes = vi.spyOn(add as string[], 'includes');
    expect(holdsTile(view!, changed, tile(1))).toBe(false);
    expect(some).not.toHaveBeenCalled();
    expect(includes).not.toHaveBeenCalled();
  });
});
