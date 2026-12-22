import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import type { Key } from 'react-aria-components';
import { DragList, type DragListDrop } from './DragList';

interface Entry {
  id: number;
  name: string;
}

const news: Entry[] = [
  { id: 1, name: '1 SRF 1' },
  { id: 2, name: '2 SRF zwei' },
  { id: 5, name: '5 RTS 1' },
  { id: 9, name: '9 Tagesschau 24' },
];
const sport: Entry[] = [
  { id: 11, name: '11 Sport Eins' },
  { id: 12, name: '12 Sport Zwei' },
];

/** Puts `keys` of `from` in front of `before` (null: at the end) of `into`. */
function place(into: Entry[], moved: Entry[], before: Key | null): Entry[] {
  const ids = new Set(moved.map((entry) => entry.id));
  const rest = into.filter((entry) => !ids.has(entry.id));
  const at = before === null ? rest.length : rest.findIndex((entry) => entry.id === before);
  return [
    ...rest.slice(0, at < 0 ? rest.length : at),
    ...moved,
    ...rest.slice(at < 0 ? rest.length : at),
  ];
}

/** Two lists of the same drag type: drag between them moves, within one orders. */
function Pair({
  left: initialLeft,
  right: initialRight,
  width,
}: {
  left: Entry[];
  right: Entry[];
  width: string;
}) {
  const [lists, setLists] = useState<Record<string, Entry[]>>({
    links: initialLeft,
    rechts: initialRight,
  });
  const [selected, setSelected] = useState<Record<string, Set<Key>>>({
    links: new Set([2]),
    rechts: new Set(),
  });
  const column = (id: 'links' | 'rechts', label: string) => {
    const items = lists[id]!;
    const pick = (keys: Key[]) => items.filter((entry) => keys.includes(entry.id));
    return (
      <DragList
        id={id}
        label={label}
        dragType="application/x-slouchcat-story"
        items={items}
        itemKey={(entry) => entry.id}
        itemText={(entry) => entry.name}
        selectedKeys={selected[id]!}
        onSelectionChange={(keys) => setSelected((previous) => ({ ...previous, [id]: keys }))}
        onReorder={(keys, before) =>
          setLists((previous) => ({ ...previous, [id]: place(items, pick(keys), before) }))
        }
        onReceive={({ keys, from, before }: DragListDrop) =>
          setLists((previous) => {
            const source = previous[from]!;
            const moved = source.filter((entry) => keys.includes(entry.id));
            return {
              ...previous,
              [from]: source.filter((entry) => !keys.includes(entry.id)),
              [id]: place(previous[id]!, moved, before),
            };
          })
        }
        emptyText="Kein Sender. Zieh Sender hierher."
      />
    );
  };
  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', gap: '1rem', width }}>
      <div style={{ flex: '1 1 14rem', minWidth: 0 }}>
        {column('links', 'Sender in Nachrichten')}
      </div>
      <div style={{ flex: '1 1 14rem', minWidth: 0 }}>{column('rechts', 'Sender in Sport')}</div>
    </div>
  );
}

const meta = {
  title: 'UI/DragList',
  component: Pair,
  args: { left: news, right: sport, width: '40rem' },
} satisfies Meta<typeof Pair>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Two lists side by side; «SRF zwei» is selected. */
export const TwoLists: Story = {};

/** The right list empty: the whole list is one place to drop, with a sentence in it. */
export const Empty: Story = { args: { right: [] } };

/** Tab reaches the left list: the focus ring sits on its first row. */
export const Focused: Story = { tags: ['press:Tab'] };

/**
 * A keyboard drag: Tab to «SRF zwei» (the selected row), → to its grip, Enter starts the drag
 * and goes to the first drop place, Tab to the next: the accent bar shows where it lands.
 */
export const KeyboardDrag: Story = { tags: ['press:Tab+ArrowRight+Enter+DropTarget+Tab'] };

/** A narrow column (a phone): the lists stand one above the other. */
export const Narrow: Story = { args: { width: '20rem' } };
