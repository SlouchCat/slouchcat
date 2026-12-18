import type { ReactNode } from 'react';
import {
  Button,
  Checkbox,
  DropIndicator,
  GridList,
  GridListItem,
  ListLayout,
  Virtualizer,
  isTextDropItem,
  useDragAndDrop,
  type DropItem,
  type DropTarget,
  type Key,
  type Selection,
} from 'react-aria-components';
import styles from './DragList.module.css';
import { Icon } from './Icon';

/** Items dropped from another list of the same `dragType`; `before` null: at the end. */
export interface DragListDrop {
  keys: Key[];
  /** The `id` of the list they came from. */
  from: string;
  before: Key | null;
}

interface DragListProps<T> {
  /** The list's name in a drag: a drop names the list the items came from. */
  id: string;
  /** The accessible name of the list. */
  label: string;
  /** Lists with the same type exchange items; a list accepts no other drag. */
  dragType: string;
  items: readonly T[];
  itemKey: (item: T) => Key;
  /** The item as text: typeahead, the screen reader's drag announcements, the dragged text. */
  itemText: (item: T) => string;
  /** The content of a row; the text of `itemText` without it. */
  renderItem?: (item: T) => ReactNode;
  selectedKeys: ReadonlySet<Key>;
  onSelectionChange: (keys: Set<Key>) => void;
  /** Items of this list put in front of `before` (null: at the end), in list order. */
  onReorder?: (keys: Key[], before: Key | null) => void;
  /** Items of another list dropped here; without it the list takes no drop. */
  onReceive?: (drop: DragListDrop) => void;
  /** Shown in an empty list; an empty list that takes drops is one drop target. */
  emptyText: ReactNode;
  /** While a change is on its way: nothing can be dragged or dropped. */
  isDisabled?: boolean;
}

/** The item a drop target names, as the key of the item it lands in front of. */
function beforeOf<T>(
  target: DropTarget,
  items: readonly T[],
  itemKey: (item: T) => Key,
  skip: ReadonlySet<Key> = new Set(),
): Key | null {
  if (target.type === 'root') return null;
  const keys = items.map(itemKey);
  const index = keys.indexOf(target.key);
  if (target.dropPosition !== 'after') return target.key;
  return keys.slice(index + 1).find((key) => !skip.has(key)) ?? null;
}

/**
 * A list whose rows are selected (several at once) and dragged: within the list to order them,
 * and into another list of the same `dragType`. Built on GridList with useDragAndDrop of
 * react-aria-components 1.22.1, so the keyboard does all of it: ↑/↓ move, Space selects, → reaches
 * the row's grip and Enter on it starts a drag, Tab goes from drop place to drop place across the lists,
 * Enter drops, Escape cancels; react-aria announces each step to screen readers. Only «move» is
 * offered: a copy by modifier key works with the mouse only (react-aria picks the first allowed
 * operation for a keyboard drop), so a caller offers copying as a button. The rows are virtual
 * (ListLayout); the dragged and focused rows stay rendered while they scroll away.
 */
export function DragList<T>({
  id,
  label,
  dragType,
  items,
  itemKey,
  itemText,
  renderItem,
  selectedKeys,
  onSelectionChange,
  onReorder,
  onReceive,
  emptyText,
  isDisabled = false,
}: DragListProps<T>) {
  const ordered = (keys: Iterable<Key>) => {
    const wanted = new Set(keys);
    return items.map(itemKey).filter((key) => wanted.has(key));
  };
  const receive = async (dropped: DropItem[], before: Key | null) => {
    const parts = await Promise.all(
      dropped
        .filter(isTextDropItem)
        .filter((item) => item.types.has(dragType))
        .map((item) => item.getText(dragType)),
    );
    const parsed = parts.map((text) => JSON.parse(text) as { from: string; key: Key });
    const from = parsed[0]?.from;
    if (from === undefined || !onReceive) return;
    onReceive({ keys: parsed.map((part) => part.key), from, before });
  };

  const { dragAndDropHooks } = useDragAndDrop<T>({
    isDisabled,
    getItems: (keys) =>
      ordered(keys).map((key) => {
        const item = items.find((entry) => itemKey(entry) === key);
        return {
          [dragType]: JSON.stringify({ from: id, key }),
          'text/plain': item ? itemText(item) : String(key),
        };
      }),
    getAllowedDropOperations: () => ['move'],
    acceptedDragTypes: [dragType],
    ...(onReorder
      ? {
          onReorder: (event) => {
            const keys = ordered(event.keys);
            onReorder(keys, beforeOf(event.target, items, itemKey, new Set(keys)));
          },
        }
      : {}),
    ...(onReceive
      ? {
          onInsert: (event) => void receive(event.items, beforeOf(event.target, items, itemKey)),
          onRootDrop: (event) => void receive(event.items, null),
        }
      : {}),
    renderDropIndicator: (target) => <DropIndicator target={target} className={styles.indicator} />,
  });

  const select = (selection: Selection) =>
    onSelectionChange(new Set(selection === 'all' ? items.map(itemKey) : selection));

  return (
    <Virtualizer layout={ListLayout} layoutOptions={{ estimatedRowHeight: 48, gap: 0 }}>
      <GridList
        aria-label={label}
        className={styles.list}
        items={items}
        selectionMode="multiple"
        selectionBehavior="toggle"
        selectedKeys={new Set(selectedKeys)}
        onSelectionChange={select}
        dragAndDropHooks={dragAndDropHooks}
        renderEmptyState={() => <div className={styles.empty}>{emptyText}</div>}
      >
        {(item) => (
          <GridListItem id={itemKey(item)} textValue={itemText(item)} className={styles.row}>
            {/* The grip starts a drag by keyboard (→ from the row, then Enter); react-aria names
                it «<row> ziehen». The mouse drags the whole row. */}
            <Button slot="drag" className={styles.grip}>
              <Icon name="menu" size="sm" />
            </Button>
            <Checkbox slot="selection" className={styles.check}>
              <span className={styles.box} aria-hidden="true">
                <Icon name="check" size="sm" />
              </span>
            </Checkbox>
            <span className={styles.content}>{renderItem ? renderItem(item) : itemText(item)}</span>
          </GridListItem>
        )}
      </GridList>
    </Virtualizer>
  );
}
