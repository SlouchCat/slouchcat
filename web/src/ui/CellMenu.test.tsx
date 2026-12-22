import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { CellMenu } from './CellMenu';

/** A grid cell that opens the menu, inside a frame that closes on Escape, Backspace and `g`. */
function Cell({
  onAction,
  onFrameKey,
}: {
  onAction: (id: string) => void;
  onFrameKey: () => void;
}) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  return (
    // eslint-disable-next-line jsx-a11y/no-static-element-interactions -- the frame of a test
    <div
      onKeyDown={(event) => {
        if (['Escape', 'Backspace', 'g'].includes(event.key)) onFrameKey();
      }}
    >
      <div
        role="gridcell"
        tabIndex={0}
        aria-label="Stadtgeschichten"
        onKeyDown={(event) => {
          if (event.key === 'Enter') setAnchor(event.currentTarget);
        }}
      >
        Stadtgeschichten
      </div>
      {anchor && (
        <CellMenu
          anchor={anchor}
          label="Auswahl: Stadtgeschichten"
          head={<span>Kanal Vellen · 21:00</span>}
          items={[
            { id: 'watch', label: 'Schauen', description: 'Kanal Vellen live', icon: 'play' },
            { id: 'record', label: 'Aufnehmen', description: 'Nur diese Sendung oder die Serie' },
            { id: 'cancel', label: 'Aufnahme absagen', danger: true },
          ]}
          onAction={onAction}
          onClose={() => setAnchor(null)}
        />
      )}
    </div>
  );
}

const open = async (onAction = vi.fn(), onFrameKey = vi.fn()) => {
  const user = userEvent.setup();
  render(<Cell onAction={onAction} onFrameKey={onFrameKey} />);
  const cell = screen.getByRole('gridcell');
  cell.focus();
  await user.keyboard('{Enter}');
  const menu = await screen.findByRole('menu', { name: 'Auswahl: Stadtgeschichten' });
  await waitFor(() => expect(within(menu).getAllByRole('menuitem')[0]).toHaveFocus());
  return { user, cell, menu, onAction, onFrameKey };
};

describe('CellMenu (concept 32, N-4)', () => {
  it('opens at the cell with the first item focused and its sentence as description', async () => {
    const { menu } = await open();
    const items = within(menu).getAllByRole('menuitem');
    expect(items.map((item) => item.textContent)).toEqual([
      'SchauenKanal Vellen live',
      'AufnehmenNur diese Sendung oder die Serie',
      'Aufnahme absagen',
    ]);
    await waitFor(() => expect(items[0]).toHaveFocus());
    expect(items[0]).toHaveAccessibleDescription('Kanal Vellen live');
    expect(screen.getByRole('dialog', { name: 'Auswahl: Stadtgeschichten' })).toHaveTextContent(
      'Kanal Vellen · 21:00',
    );
  });

  it('picks with the arrows and Enter, then gives the focus back to the cell', async () => {
    const { user, cell, onAction } = await open();
    await user.keyboard('{ArrowDown}{Enter}');
    await waitFor(() => expect(onAction).toHaveBeenCalledWith('record'));
    expect(screen.queryByRole('menu')).toBeNull();
    await waitFor(() => expect(cell).toHaveFocus());
  });

  it('closes on Escape without an action; the frame behind it never hears the key', async () => {
    const { user, cell, onAction, onFrameKey } = await open();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
    await waitFor(() => expect(cell).toHaveFocus());
    expect(onAction).not.toHaveBeenCalled();
    expect(onFrameKey).not.toHaveBeenCalled();
  });

  it('keeps Backspace and `g` inside and closes on Tab (no trap)', async () => {
    const { user, cell, onFrameKey } = await open();
    await user.keyboard('g');
    await user.keyboard('{Backspace}');
    expect(onFrameKey).not.toHaveBeenCalled();
    expect(screen.getByRole('menu')).toBeInTheDocument();
    await user.tab();
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
    await waitFor(() => expect(cell).toHaveFocus());
  });
});
