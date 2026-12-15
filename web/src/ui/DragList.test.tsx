import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import type { Key } from 'react-aria-components';
import { describe, expect, it, vi } from 'vitest';
import { DragList, type DragListDrop } from './DragList';

interface Entry {
  id: number;
  name: string;
}

const left: Entry[] = [
  { id: 1, name: 'Eins' },
  { id: 2, name: 'Zwei' },
  { id: 3, name: 'Drei' },
];
const right: Entry[] = [{ id: 7, name: 'Sieben' }];

function Harness({
  onReorder,
  onReceive,
  rightItems = right,
}: {
  onReorder?: (keys: Key[], before: Key | null) => void;
  onReceive?: (drop: DragListDrop) => void;
  rightItems?: Entry[];
}) {
  const [selected, setSelected] = useState<Set<Key>>(new Set());
  return (
    <>
      <DragList
        id="links"
        label="Links"
        dragType="application/x-test"
        items={left}
        itemKey={(entry) => entry.id}
        itemText={(entry) => entry.name}
        selectedKeys={selected}
        onSelectionChange={setSelected}
        onReorder={onReorder}
        emptyText="Leer"
      />
      <DragList
        id="rechts"
        label="Rechts"
        dragType="application/x-test"
        items={rightItems}
        itemKey={(entry) => entry.id}
        itemText={(entry) => entry.name}
        selectedKeys={new Set()}
        onSelectionChange={() => {}}
        onReceive={onReceive}
        emptyText="Leer"
      />
    </>
  );
}

/** react-aria sets a keyboard drag up in the next animation frame. */
const frame = () =>
  act(() => new Promise<void>((resolve) => requestAnimationFrame(() => resolve())));

const rows = (name: string) =>
  within(screen.getByRole('grid', { name }))
    .getAllByRole('row')
    .map((row) => row.textContent);

describe('DragList', () => {
  it('shows the rows and selects several with Space', async () => {
    render(<Harness />);
    expect(rows('Links')).toEqual(['Eins', 'Zwei', 'Drei']);
    const user = userEvent.setup();
    await user.tab();
    await user.keyboard(' ');
    await user.keyboard('{ArrowDown}{ArrowDown} ');
    const grid = screen.getByRole('grid', { name: 'Links' });
    const chosen = within(grid)
      .getAllByRole('row')
      .filter((row) => row.getAttribute('aria-selected') === 'true')
      .map((row) => row.textContent);
    expect(chosen).toEqual(['Eins', 'Drei']);
  });

  it('shows the empty sentence in an empty list', () => {
    render(<Harness rightItems={[]} />);
    expect(screen.getByText('Leer')).toBeVisible();
  });

  it('orders by keyboard: Enter starts the drag, Tab picks the place, Enter drops', async () => {
    const onReorder = vi.fn();
    render(<Harness onReorder={onReorder} />);
    const user = userEvent.setup();
    await user.tab();
    expect(document.activeElement).toHaveTextContent('Eins');
    // → reaches the grip of the row, Enter on it starts the drag.
    await user.keyboard('{ArrowRight}');
    expect(document.activeElement).toHaveAccessibleName('Drag Eins');
    await user.keyboard('{Enter}');
    await frame();
    // Tab goes from drop place to drop place; the place after «Zwei» puts it in front of «Drei».
    const target = screen.getByRole('button', { name: 'Insert between Zwei and Drei' });
    act(() => target.focus());
    await user.keyboard('{Enter}');
    await act(async () => {});
    expect(onReorder).toHaveBeenCalledWith([1], 3);
  });

  it('drops into the other list by keyboard', async () => {
    const onReceive = vi.fn();
    render(<Harness onReceive={onReceive} />);
    const user = userEvent.setup();
    await user.tab();
    await user.keyboard('{ArrowDown}');
    expect(document.activeElement).toHaveTextContent('Zwei');
    await user.keyboard('{ArrowRight}');
    expect(document.activeElement).toHaveAccessibleName('Drag Zwei');
    await user.keyboard('{Enter}');
    await frame();
    // The place in front of «Sieben» (react-aria names the places in the browser's language,
    // jsdom: en-US).
    const target = within(screen.getByRole('grid', { name: 'Rechts' })).getByRole('button', {
      name: 'Insert before Sieben',
    });
    act(() => target.focus());
    await user.keyboard('{Enter}');
    await vi.waitFor(() =>
      expect(onReceive).toHaveBeenCalledWith({ keys: [2], from: 'links', before: 7 }),
    );
  });
});
