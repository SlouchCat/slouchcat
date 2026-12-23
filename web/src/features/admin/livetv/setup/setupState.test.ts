import { describe, expect, it } from 'vitest';
import {
  addList,
  chosenKeys,
  deleteList,
  fromChanges,
  hideList,
  isDirty,
  leavingKeys,
  listViews,
  membersOf,
  moveList,
  moved,
  nameProblem,
  NO_EDITS,
  editOf,
  putIn,
  renameList,
  reorder,
  takeOut,
  toChanges,
  withoutGone,
  type StoredList,
} from './setupState';

const stored: StoredList[] = [
  { id: 1, name: 'Sport', hidden: false, count: 2 },
  { id: 2, name: 'Kinder', hidden: true, count: 0 },
];
const none = () => false;
const inSport = (key: string) => ['e1', 'e2'].includes(key);

describe('changed channel lists', () => {
  it('counts what a stored list holds with the changes and puts new lists behind it', () => {
    let edits = putIn(NO_EDITS, 'g1', ['e3', 'e4'], inSport);
    edits = takeOut(edits, 'g1', ['e1'], inSport);
    edits = addList(edits, 'a', ' News ');
    expect(listViews(edits, stored).map(({ id, name, count }) => ({ id, name, count }))).toEqual([
      { id: 'g1', name: 'Sport', count: 3 },
      { id: 'g2', name: 'Kinder', count: 0 },
      { id: 'na', name: 'News', count: 0 },
    ]);
  });

  it('counts a channel once that another administrator put into the list meanwhile', () => {
    const edits = putIn(NO_EDITS, 'g1', ['e2', 'e3'], none);
    expect(listViews(edits, stored, new Map([[1, ['e1', 'e2']]]))[0]!.count).toBe(3);
    // Taken out here, and gone from the list already.
    const less = takeOut(NO_EDITS, 'g1', ['e2'], inSport);
    expect(listViews(less, stored, new Map([[1, ['e1']]]))[0]!.count).toBe(1);
  });

  it('is no change once a channel went in and out again, or out and in', () => {
    const added = putIn(NO_EDITS, 'g1', ['e3'], inSport);
    expect(isDirty(added)).toBe(true);
    expect(isDirty(takeOut(added, 'g1', ['e3'], inSport))).toBe(false);
    const removed = takeOut(NO_EDITS, 'g1', ['e1'], inSport);
    expect(isDirty(putIn(removed, 'g1', ['e1'], inSport))).toBe(false);
  });

  it('does not put in twice what the list holds', () => {
    expect(isDirty(putIn(NO_EDITS, 'g1', ['e1', 'e2'], inSport))).toBe(false);
  });

  it('orders as the server: named ones first, the others behind them', () => {
    const edit = { id: 'g1', add: ['e4'], remove: ['e2'], order: ['e3', 'e1', 'e9'] };
    expect(membersOf(['e1', 'e2', 'e3', 'e5'], edit)).toEqual(['e3', 'e1', 'e5', 'e4']);
  });

  it('keeps an order only while it differs from the list’s own', () => {
    const changed = reorder(NO_EDITS, 'g1', ['e1', 'e2'], ['e2', 'e1']);
    expect(editOf(changed, 'g1').order).toEqual(['e2', 'e1']);
    expect(isDirty(reorder(changed, 'g1', ['e1', 'e2'], ['e1', 'e2']))).toBe(false);
  });

  it('forgets a rename back to the stored name and a switch back', () => {
    const renamed = renameList(NO_EDITS, 'g1', 'Fussball', 'Sport');
    expect(listViews(renamed, stored)[0]!.name).toBe('Fussball');
    expect(isDirty(renameList(renamed, 'g1', 'Sport', 'Sport'))).toBe(false);
    expect(isDirty(hideList(hideList(NO_EDITS, 'g2', false, true), 'g2', true, true))).toBe(false);
  });

  it('deletes a stored list by its id and a new one without a trace', () => {
    const edits = deleteList(putIn(NO_EDITS, 'g1', ['e3'], inSport), 'g1');
    expect(toChanges(edits)).toEqual({ deletedGroupIds: [1] });
    expect(isDirty(deleteList(addList(NO_EDITS, 'a', 'News'), 'na'))).toBe(false);
  });

  it('moves a list and names the whole order, a deleted list not in it', () => {
    const edits = addList(NO_EDITS, 'a', 'News');
    const after = moveList(edits, listViews(edits, stored), 'na', -1);
    expect(toChanges(after).listOrder).toEqual([{ groupId: 1 }, { key: 'a' }, { groupId: 2 }]);
    expect(toChanges(deleteList(after, 'g1')).listOrder).toEqual([{ key: 'a' }, { groupId: 2 }]);
  });

  it('goes to the draft and back unchanged, with what was removed named', () => {
    let edits = addList(NO_EDITS, 'a', 'News');
    edits = putIn(edits, 'na', ['e7', 'c5'], none);
    edits = reorder(edits, 'na', [], ['c5', 'e7']);
    edits = takeOut(edits, 'g1', ['e1'], inSport);
    const changes = toChanges(edits);
    expect(changes).toEqual({
      lists: [
        {
          key: 'a',
          name: 'News',
          add: [{ entryId: 7 }, { channelId: 5 }],
          order: [{ channelId: 5 }, { entryId: 7 }],
        },
        { groupId: 1, remove: [{ entryId: 1 }] },
      ],
    });
    expect(toChanges(fromChanges(changes))).toEqual(changes);
  });

  it('names each chosen channel once, also in two lists', () => {
    let edits = addList(addList(NO_EDITS, 'a', 'A'), 'b', 'B');
    edits = putIn(putIn(edits, 'na', ['e1', 'e2'], none), 'nb', ['e2'], none);
    expect(chosenKeys(edits)).toEqual(['e1', 'e2']);
  });

  it('drops the changes of a list that is gone from the server', () => {
    const edits = putIn(putIn(NO_EDITS, 'g1', ['e3'], none), 'g9', ['e3'], none);
    expect(withoutGone(edits, stored).lists.map((list) => list.id)).toEqual(['g1']);
    const fine = putIn(NO_EDITS, 'g1', ['e3'], none);
    expect(withoutGone(fine, stored)).toBe(fine);
  });

  it('refuses an empty name and one another list has', () => {
    const views = listViews(NO_EDITS, stored);
    expect(nameProblem('  ', views)).toBe('required');
    expect(nameProblem('sport', views)).toBe('taken');
    expect(nameProblem('SPORT', views, 'g1')).toBeNull();
  });

  it('moves one entry to a place, within the ends', () => {
    expect(moved(['a', 'b', 'c'], 0, 2)).toEqual(['b', 'c', 'a']);
    expect(moved(['a', 'b', 'c'], 2, -5)).toEqual(['c', 'a', 'b']);
  });
});

describe('the channels that leave television', () => {
  const held = new Map([
    [1, ['e1', 'e2', 'e3']],
    [2, ['e2', 'e4']],
  ]);

  it('are those taken out of their last list, not those another list keeps', () => {
    const edits = takeOut(NO_EDITS, 'g1', ['e1', 'e2'], () => true);
    expect(leavingKeys(edits, held)).toEqual(['e1']);
  });

  it('are those of a deleted list too, unless they are put in elsewhere', () => {
    const edits = putIn(deleteList(NO_EDITS, 'g2'), 'g1', ['e4'], none);
    expect(leavingKeys(edits, held)).toEqual([]);
    expect(leavingKeys(deleteList(NO_EDITS, 'g2'), held)).toEqual(['e4']);
  });
});
