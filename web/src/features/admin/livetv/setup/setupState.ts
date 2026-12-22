import type { components } from '@slouchcat/api-client';

// What the administrator changed in the channel lists (concept 34, section 5.2), apart from React:
// per list the channels put in and taken out, and the wanted order. The lists themselves stay the
// server's; what a list holds is worked out from both, in the same way as the server does when it
// saves (lists_save.go), so an older state in the browser never takes a channel away.

type LiveEntryRef = components['schemas']['LiveEntryRef'];
type LiveListChanges = components['schemas']['LiveListChanges'];
type LiveListChange = components['schemas']['LiveListChange'];

/** A channel as a map key: `e12` an entry of a source, `c5` the channel of a single address. */
export type RefKey = string;

export const keyOf = (ref: LiveEntryRef): RefKey =>
  ref.entryId !== undefined ? `e${ref.entryId}` : `c${ref.channelId}`;

export const refOf = (key: RefKey): LiveEntryRef =>
  key.startsWith('e') ? { entryId: Number(key.slice(1)) } : { channelId: Number(key.slice(1)) };

/** The changes of one list; `id` is `g<groupId>` of a stored list, `n<key>` of a new one. */
export interface ListEdit {
  id: string;
  /** The new name; always there for a new list. */
  name?: string;
  hidden?: boolean;
  add: readonly RefKey[];
  remove: readonly RefKey[];
  /** The wanted order; channels not named stay behind it. */
  order?: readonly RefKey[];
}

export interface Edits {
  lists: readonly ListEdit[];
  /** Stored lists to delete, by group id. */
  deleted: readonly number[];
  /** The wanted order of the lists, by id. */
  listOrder?: readonly string[];
}

export const NO_EDITS: Edits = { lists: [], deleted: [] };

export const groupIdOf = (id: string): number | undefined =>
  id.startsWith('g') ? Number(id.slice(1)) : undefined;

export const listIdOf = (groupId: number): string => `g${groupId}`;

/** What the page needs of a stored list. */
export interface StoredList {
  id: number;
  name: string;
  hidden: boolean;
  count: number;
}

/** A list as the page shows it: the stored one with its changes, or a new one. */
export interface ListView {
  id: string;
  groupId?: number;
  name: string;
  hidden: boolean;
  /** Channels in it with the changes. */
  count: number;
  edit: ListEdit;
}

const emptyEdit = (id: string): ListEdit => ({ id, add: [], remove: [] });

export const editOf = (edits: Edits, id: string): ListEdit =>
  edits.lists.find((list) => list.id === id) ?? emptyEdit(id);

export const isDirty = (edits: Edits): boolean =>
  edits.lists.length > 0 || edits.deleted.length > 0 || edits.listOrder !== undefined;

/**
 * The lists in their order: the stored ones with their changes, new ones behind them. `held` has
 * the channels of stored lists as far as they are read: only with them a channel that another
 * administrator put in meanwhile counts once.
 */
export function listViews(
  edits: Edits,
  stored: readonly StoredList[],
  held?: ReadonlyMap<number, readonly RefKey[]>,
): ListView[] {
  const views: ListView[] = stored
    .filter((list) => !edits.deleted.includes(list.id))
    .map((list) => {
      const edit = editOf(edits, listIdOf(list.id));
      const keys = held?.get(list.id);
      return {
        id: listIdOf(list.id),
        groupId: list.id,
        name: edit.name ?? list.name,
        hidden: edit.hidden ?? list.hidden,
        count: keys
          ? membersOf(keys, edit).length
          : Math.max(0, list.count + edit.add.length - edit.remove.length),
        edit,
      };
    });
  for (const edit of edits.lists) {
    if (groupIdOf(edit.id) !== undefined) continue;
    views.push({
      id: edit.id,
      name: edit.name ?? '',
      hidden: edit.hidden ?? false,
      count: edit.add.length,
      edit,
    });
  }
  const order = edits.listOrder;
  if (!order) return views;
  const place = new Map(order.map((id, index) => [id, index]));
  // Lists not named stay behind, in their order (as the server puts them).
  return views
    .map((view, index) => ({ view, at: place.get(view.id) ?? order.length + index }))
    .sort((a, b) => a.at - b.at)
    .map(({ view }) => view);
}

/** The channels of a list in their order: the stored ones and the changes, as the server saves it. */
export function membersOf(stored: readonly RefKey[], edit: ListEdit): RefKey[] {
  const rest = new Set([...stored, ...edit.add]);
  for (const key of edit.remove) rest.delete(key);
  const out: RefKey[] = [];
  for (const key of edit.order ?? []) if (rest.delete(key)) out.push(key);
  out.push(...rest);
  return out;
}

/** `edits` with the list `id` changed; a list without a change left is no change at all. */
function withEdit(edits: Edits, id: string, change: (edit: ListEdit) => ListEdit): Edits {
  const next = change(editOf(edits, id));
  const known = edits.lists.some((list) => list.id === id);
  const empty =
    groupIdOf(id) !== undefined &&
    next.name === undefined &&
    next.hidden === undefined &&
    next.order === undefined &&
    next.add.length === 0 &&
    next.remove.length === 0;
  if (empty) return { ...edits, lists: edits.lists.filter((list) => list.id !== id) };
  return {
    ...edits,
    lists: known
      ? edits.lists.map((list) => (list.id === id ? next : list))
      : [...edits.lists, next],
  };
}

/** The edit without one of its optional parts. */
function omit(edit: ListEdit, part: 'name' | 'hidden' | 'order'): ListEdit {
  const rest = { ...edit };
  delete rest[part];
  return rest;
}

/** A new list at the end. `key` is the browser's name for it until it is saved. */
export const addList = (edits: Edits, key: string, name: string): Edits => ({
  ...edits,
  lists: [...edits.lists, { ...emptyEdit(`n${key}`), name: name.trim() }],
  ...(edits.listOrder ? { listOrder: [...edits.listOrder, `n${key}`] } : {}),
});

export const renameList = (edits: Edits, id: string, name: string, storedName?: string): Edits =>
  withEdit(edits, id, (edit) =>
    name.trim() === storedName ? omit(edit, 'name') : { ...edit, name: name.trim() },
  );

export const hideList = (edits: Edits, id: string, hidden: boolean, stored?: boolean): Edits =>
  withEdit(edits, id, (edit) => (hidden === stored ? omit(edit, 'hidden') : { ...edit, hidden }));

export function deleteList(edits: Edits, id: string): Edits {
  const groupId = groupIdOf(id);
  const order = edits.listOrder?.filter((other) => other !== id);
  return {
    lists: edits.lists.filter((list) => list.id !== id),
    deleted: groupId === undefined ? edits.deleted : [...edits.deleted, groupId],
    ...(order ? { listOrder: order } : {}),
  };
}

/** Moves the list one place up or down among the lists shown. */
export function moveList(edits: Edits, views: readonly ListView[], id: string, by: -1 | 1): Edits {
  const order = views.map((view) => view.id);
  const from = order.indexOf(id);
  const to = from + by;
  if (from < 0 || to < 0 || to >= order.length) return edits;
  [order[from], order[to]] = [order[to]!, order[from]!];
  return { ...edits, listOrder: order };
}

/** Puts channels in, at the end; `stored` says which of them the stored list holds. */
export function putIn(
  edits: Edits,
  id: string,
  keys: readonly RefKey[],
  stored: (key: RefKey) => boolean,
): Edits {
  return withEdit(edits, id, (edit) => {
    const removed = new Set(edit.remove);
    const added = new Set(edit.add);
    for (const key of keys) {
      if (removed.delete(key)) continue;
      if (!stored(key)) added.add(key);
    }
    return { ...edit, add: [...added], remove: [...removed] };
  });
}

/** Takes channels out; one that was only put in here is simply no longer put in. */
export function takeOut(
  edits: Edits,
  id: string,
  keys: readonly RefKey[],
  stored: (key: RefKey) => boolean,
): Edits {
  return withEdit(edits, id, (edit) => {
    const removed = new Set(edit.remove);
    const added = new Set(edit.add);
    for (const key of keys) {
      added.delete(key);
      if (stored(key)) removed.add(key);
    }
    const gone = new Set(keys);
    const { order, ...rest } = edit;
    const left = order?.filter((key) => !gone.has(key));
    return {
      ...rest,
      add: [...added],
      remove: [...removed],
      ...(left && left.length > 0 ? { order: left } : {}),
    };
  });
}

/** Sets the whole order of a list; the order it has anyway is no change. */
export function reorder(
  edits: Edits,
  id: string,
  stored: readonly RefKey[],
  order: readonly RefKey[],
): Edits {
  return withEdit(edits, id, (before) => {
    const edit = omit(before, 'order');
    const natural = membersOf(stored, edit);
    const same = natural.length === order.length && natural.every((key, i) => key === order[i]);
    return same ? edit : { ...edit, order };
  });
}

/** `keys` with the one at `from` at place `to`. */
export function moved<T>(keys: readonly T[], from: number, to: number): T[] {
  const out = [...keys];
  const [one] = out.splice(from, 1);
  if (one !== undefined) out.splice(Math.max(0, Math.min(out.length, to)), 0, one);
  return out;
}

/** Every channel the changes put into a list, once. */
export const chosenKeys = (edits: Edits): RefKey[] => [
  ...new Set(edits.lists.flatMap((list) => list.add)),
];

/**
 * The channels the changes take out of their last list; `held` has what every stored list holds.
 * One that was in no list before stays in television and is not among them.
 */
export function leavingKeys(edits: Edits, held: ReadonlyMap<number, readonly RefKey[]>): RefKey[] {
  const out = new Set<RefKey>();
  const kept = new Set<RefKey>(chosenKeys(edits));
  for (const [id, keys] of held) {
    const removed = new Set(editOf(edits, listIdOf(id)).remove);
    const isDeleted = edits.deleted.includes(id);
    for (const key of keys) (isDeleted || removed.has(key) ? out : kept).add(key);
  }
  return [...out].filter((key) => !kept.has(key));
}

/** The changes as the draft and `saveLiveLists` take them. */
export function toChanges(edits: Edits): LiveListChanges {
  const target = (id: string) => {
    const groupId = groupIdOf(id);
    return groupId === undefined ? { key: id.slice(1) } : { groupId };
  };
  const out: LiveListChanges = {};
  if (edits.lists.length > 0) {
    out.lists = edits.lists.map((list): LiveListChange => ({
      ...target(list.id),
      ...(list.name === undefined ? {} : { name: list.name }),
      ...(list.hidden === undefined ? {} : { hidden: list.hidden }),
      ...(list.add.length > 0 ? { add: list.add.map(refOf) } : {}),
      ...(list.remove.length > 0 ? { remove: list.remove.map(refOf) } : {}),
      ...(list.order ? { order: list.order.map(refOf) } : {}),
    }));
  }
  if (edits.deleted.length > 0) out.deletedGroupIds = [...edits.deleted];
  if (edits.listOrder) out.listOrder = edits.listOrder.map(target);
  return out;
}

/** The changes of a stored draft; what the lists hold otherwise is read from the server. */
export function fromChanges(changes: LiveListChanges): Edits {
  const idOf = (target: { groupId?: number; key?: string }) =>
    target.groupId !== undefined ? listIdOf(target.groupId) : `n${target.key ?? ''}`;
  return {
    lists: (changes.lists ?? []).map((list): ListEdit => ({
      id: idOf(list),
      ...(list.name === undefined ? {} : { name: list.name }),
      ...(list.hidden === undefined ? {} : { hidden: list.hidden }),
      add: (list.add ?? []).map(keyOf),
      remove: (list.remove ?? []).map(keyOf),
      ...(list.order ? { order: list.order.map(keyOf) } : {}),
    })),
    deleted: changes.deletedGroupIds ?? [],
    ...(changes.listOrder ? { listOrder: changes.listOrder.map(idOf) } : {}),
  };
}

/**
 * A draft whose lists may have changed on the server meanwhile: changes of a list that is gone go
 * too (else saving would answer 404 for good), and channels another administrator put into a list
 * already are no longer put in.
 */
export function withoutGone(edits: Edits, stored: readonly StoredList[]): Edits {
  const known = new Set(stored.map((list) => list.id));
  const there = (id: string) => {
    const groupId = groupIdOf(id);
    return groupId === undefined || known.has(groupId);
  };
  const lists = edits.lists.filter((list) => there(list.id));
  const deleted = edits.deleted.filter((id) => known.has(id));
  const listOrder = edits.listOrder?.filter(there);
  if (
    lists.length === edits.lists.length &&
    deleted.length === edits.deleted.length &&
    listOrder?.length === edits.listOrder?.length
  ) {
    return edits;
  }
  return { lists, deleted, ...(listOrder ? { listOrder } : {}) };
}

/** Why a name cannot be a list's, or null. Names are unique without regard to case. */
export function nameProblem(
  name: string,
  views: readonly ListView[],
  own?: string,
): 'required' | 'taken' | null {
  const wanted = name.trim().toLowerCase();
  if (wanted === '') return 'required';
  return views.some((view) => view.id !== own && view.name.trim().toLowerCase() === wanted)
    ? 'taken'
    : null;
}
