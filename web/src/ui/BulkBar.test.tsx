import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { BulkBar, BulkDock, type BulkAction, type BulkRefusal } from './BulkBar';

// The bar of a selection (concept 31, 20.3.8): count, «Alle n Treffer auswählen», «Auswahl
// aufheben», the line after a filter change, the refusal that stays until closed, the actions as
// buttons and as a select with «Ausführen».

const actions: BulkAction[] = [
  { key: 'on', label: 'Einschalten' },
  { key: 'addGroup', label: 'Zu Gruppe …', shortLabel: 'Zu Gruppe' },
  { key: 'warmOn', label: 'Bereithalten' },
  { key: 'remove', label: 'Aus dem Angebot nehmen …', variant: 'dangerQuiet' },
];

const base = {
  label: 'Aktionen für die Auswahl',
  countLabel: '120 ausgewählt',
  clear: { label: 'Auswahl aufheben', onPress: () => undefined },
  closeLabel: 'Schliessen',
  actions,
  pickLabel: 'Aktion',
  runLabel: 'Ausführen',
};

describe('BulkBar', () => {
  it('names the selection and offers all hits and clearing', async () => {
    const user = userEvent.setup();
    const selectAll = vi.fn();
    const clear = vi.fn();
    render(
      <BulkBar
        {...base}
        selectAll={{ label: 'Alle 24’903 Treffer auswählen', onPress: selectAll }}
        clear={{ label: 'Auswahl aufheben', onPress: clear }}
        onAction={() => undefined}
      />,
    );
    const bar = screen.getByRole('region', { name: 'Aktionen für die Auswahl' });
    expect(bar).toHaveTextContent('120 ausgewählt');
    await user.click(within(bar).getByRole('button', { name: 'Alle 24’903 Treffer auswählen' }));
    await user.click(within(bar).getByRole('button', { name: 'Auswahl aufheben' }));
    expect(selectAll).toHaveBeenCalledOnce();
    expect(clear).toHaveBeenCalledOnce();
  });

  it('runs an action from its button and from the narrow select', async () => {
    const user = userEvent.setup();
    const onAction = vi.fn();
    render(<BulkBar {...base} onAction={onAction} />);
    await user.click(screen.getByRole('button', { name: 'Bereithalten' }));
    expect(onAction).toHaveBeenLastCalledWith('warmOn');

    // The narrow form (jsdom applies no container query, so both forms are in the tree).
    const pick = screen.getByRole('combobox', { name: 'Aktion' });
    expect(within(pick).getByRole('option', { name: 'Zu Gruppe' })).toBeInTheDocument();
    await user.selectOptions(pick, 'addGroup');
    await user.click(screen.getByRole('button', { name: 'Ausführen' }));
    expect(onAction).toHaveBeenLastCalledWith('addGroup');
  });

  it('shows the line after a filter change and holds the actions while one runs', () => {
    render(
      <BulkBar
        {...base}
        info="1’342 ausgewählte Sender passen nicht zum neuen Filter und sind abgewählt."
        isPending
        onAction={() => undefined}
      />,
    );
    expect(screen.getByText(/passen nicht zum neuen Filter/)).toBeVisible();
    expect(screen.getByRole('button', { name: 'Einschalten' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Ausführen' })).toBeDisabled();
  });

  it('says the line in a polite status that is there before the line', () => {
    const { rerender } = render(<BulkBar {...base} onAction={() => undefined} />);
    const status = screen.getByRole('status');
    expect(status).toBeEmptyDOMElement();
    rerender(
      <BulkBar
        {...base}
        info="Die Auswahl «alle Treffer» galt für den vorherigen Filter und ist aufgehoben."
        onAction={() => undefined}
      />,
    );
    // The same element: a live region announces a change of its content, not its arrival.
    expect(screen.getByRole('status')).toBe(status);
    expect(status).toHaveTextContent('galt für den vorherigen Filter');
  });

  it('keeps a refusal until it is closed and gives the focus back to the refused action', async () => {
    const user = userEvent.setup();
    function Page() {
      const [refusal, setRefusal] = useState<BulkRefusal | null>(null);
      return (
        <BulkBar
          {...base}
          refusal={refusal}
          onCloseRefusal={() => setRefusal(null)}
          onAction={(key) =>
            key === 'warmOn' &&
            setRefusal({
              title: 'Bereithalten abgelehnt.',
              text: '«Kabel Haus» hat 4 Empfangsplätze, also höchstens 3 bereitgehaltene Sender.',
            })
          }
        />
      );
    }
    render(<Page />);
    const warm = screen.getByRole('button', { name: 'Bereithalten' });
    await user.click(warm);
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('Bereithalten abgelehnt.');
    expect(alert).toHaveTextContent('höchstens 3');
    // It stays while other things happen.
    await user.click(screen.getByRole('button', { name: 'Einschalten' }));
    expect(screen.getByRole('alert')).toBeInTheDocument();

    await user.click(warm);
    await user.click(within(screen.getByRole('alert')).getByRole('button', { name: 'Schliessen' }));
    expect(screen.queryByRole('alert')).toBeNull();
    await waitFor(() => expect(warm).toHaveFocus());
  });
});

describe('BulkDock', () => {
  it('holds the bar out of the flow and keeps the largest room it needed at the end of the page', () => {
    // The height of what the dock shows, as the layout would give it.
    let height = 90;
    const box = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockImplementation(() => new DOMRect(0, 0, 400, height));
    const { rerender, unmount } = render(
      <BulkDock>
        <BulkBar {...base} onAction={() => undefined} />
      </BulkDock>,
    );
    const dock = document.querySelector<HTMLElement>('[data-bulk-dock]');
    const root = document.documentElement;
    expect(dock).not.toBeNull();
    expect(dock).toHaveAttribute('data-bulk-cover');
    expect(dock!.style.getPropertyValue('--bulk-dock-room')).toBe('90px');
    expect(root.style.getPropertyValue('--bulk-bar-height')).toBe('90px');

    // The bar goes: the room stays (the page gets no shorter), the cover is gone.
    height = 0;
    rerender(<BulkDock />);
    expect(dock).not.toHaveAttribute('data-bulk-cover');
    expect(dock!.style.getPropertyValue('--bulk-dock-room')).toBe('90px');
    unmount();
    expect(root.style.getPropertyValue('--bulk-bar-height')).toBe('');
    box.mockRestore();
  });

  it("shows the quiet line in the bar's place, in a status that is always there", async () => {
    const user = userEvent.setup();
    const close = vi.fn();
    const { rerender } = render(<BulkDock closeLabel="Schliessen" onCloseNote={close} />);
    const status = screen.getByRole('status');
    expect(status).toBeEmptyDOMElement();
    expect(screen.queryByRole('button', { name: 'Schliessen' })).toBeNull();
    rerender(
      <BulkDock
        note="Die Auswahl «alle Treffer» galt für den vorherigen Filter und ist aufgehoben."
        closeLabel="Schliessen"
        onCloseNote={close}
      />,
    );
    // The same element: a live region announces a change of its content, not its arrival.
    expect(screen.getByRole('status')).toBe(status);
    expect(status).toHaveTextContent('galt für den vorherigen Filter');
    expect(document.querySelector('[data-bulk-dock]')).toHaveAttribute('data-bulk-cover');
    await user.click(screen.getByRole('button', { name: 'Schliessen' }));
    expect(close).toHaveBeenCalledOnce();
  });
});
