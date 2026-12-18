import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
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
  /** A ResizeObserver that the test calls; the layout effect observes the dock's stack. */
  const observed: (() => void)[] = [];
  class Observer {
    constructor(private readonly callback: () => void) {}
    observe() {
      observed.push(this.callback);
    }
    disconnect() {}
  }
  const resize = () => {
    for (const callback of observed) callback();
  };
  /** The page: its height and scroll position (the window is jsdom's 768 px). */
  const pageAt = (scrollHeight: number, scrollY: number) => {
    Object.defineProperty(document.documentElement, 'scrollHeight', {
      configurable: true,
      value: scrollHeight,
    });
    Object.defineProperty(window, 'scrollY', { configurable: true, value: scrollY });
  };

  beforeEach(() => {
    observed.length = 0;
    vi.stubGlobal('ResizeObserver', Observer);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    Reflect.deleteProperty(document.documentElement, 'scrollHeight');
    Reflect.deleteProperty(window, 'scrollY');
    Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
  });

  it('keeps room at the end as high as the bar, lowered only below the window', () => {
    // The height of what the dock shows, as the layout would give it.
    let height = 90;
    const box = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockImplementation(() => new DOMRect(0, 768 - height, 400, height));
    pageAt(3000, 3000 - 768);
    const { rerender, unmount } = render(
      <BulkDock>
        <BulkBar {...base} onAction={() => undefined} />
      </BulkDock>,
    );
    const dock = document.querySelector<HTMLElement>('[data-bulk-dock]')!;
    const root = document.documentElement;
    const room = () => dock.style.getPropertyValue('--bulk-dock-room');
    expect(dock).toHaveAttribute('data-bulk-cover');
    expect(dock).toHaveAttribute('data-room');
    expect(room()).toBe('90px');
    expect(root.style.getPropertyValue('--bulk-bar-height')).toBe('90px');

    // A refusal grows the bar: the room grows with it at once (QA D4).
    height = 300;
    resize();
    expect(room()).toBe('300px');
    // It shrinks again at the very end of the page: the room stays, nothing above moves.
    height = 90;
    resize();
    expect(room()).toBe('300px');
    // Scrolled away from the end the room follows the bar, out of sight.
    pageAt(3300, 1000);
    window.dispatchEvent(new Event('scroll'));
    expect(room()).toBe('90px');

    // The bar goes while the end is in view: the room stays; scrolled up step by step it goes
    // only by what lies below the window, and at 0 the dock stays in the flow, so the gap before
    // it does not go too (review 4, M-1: the page would clamp the scroll position).
    height = 0;
    rerender(<BulkDock />);
    pageAt(3090, 3090 - 768);
    resize();
    expect(dock).not.toHaveAttribute('data-bulk-cover');
    expect(room()).toBe('90px');
    pageAt(3090, 3090 - 768 - 40);
    window.dispatchEvent(new Event('scroll'));
    expect(room()).toBe('50px');
    pageAt(3050, 3050 - 768 - 50);
    window.dispatchEvent(new Event('scroll'));
    expect(room()).toBe('0px');
    expect(dock).toHaveAttribute('data-room');
    unmount();
    expect(root.style.getPropertyValue('--bulk-bar-height')).toBe('');
    box.mockRestore();
  });

  it('reads where the bar stands after it took its room, not before (review 4, L-1)', () => {
    const reveal = vi.fn();
    HTMLElement.prototype.scrollIntoView = reveal;
    // Out of the flow (no room yet) the stack would lie below the window, as under a positioned
    // ancestor; in the flow it stands at the window's bottom, over the row.
    let height = 0;
    const box = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockImplementation(function (this: HTMLElement) {
        if (this.tagName === 'TR') return new DOMRect(0, 700, 400, 60);
        const dock = this.closest('[data-bulk-dock]');
        const top = dock?.hasAttribute('data-room') ? 768 - height : 2000;
        return new DOMRect(0, top, 400, height);
      });
    function Page({ chosen }: { chosen: boolean }) {
      return (
        <>
          <table>
            <tbody>
              <tr>
                <td>
                  <input type="checkbox" aria-label="Eins auswählen" />
                </td>
              </tr>
            </tbody>
          </table>
          <BulkDock>{chosen && <BulkBar {...base} onAction={() => undefined} />}</BulkDock>
        </>
      );
    }
    const { rerender } = render(<Page chosen={false} />);
    const row = screen.getByRole('checkbox', { name: 'Eins auswählen' });
    row.focus();
    height = 90;
    rerender(<Page chosen />);
    resize();
    expect(reveal).toHaveBeenCalledOnce();
    expect(reveal.mock.contexts[0]).toBe(row.closest('tr'));
    box.mockRestore();
  });

  it('brings the row it comes over into view: the focused one, or the one a pointer pressed', () => {
    const reveal = vi.fn();
    HTMLElement.prototype.scrollIntoView = reveal;
    // The bar stands from 678 to 768; the row from 700 to 760, under it.
    let height = 0;
    const box = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockImplementation(function (this: HTMLElement) {
        if (this.tagName === 'TR') return new DOMRect(0, 700, 400, 60);
        return new DOMRect(0, 768 - height, 400, height);
      });
    function Page({ chosen, dialog = false }: { chosen: boolean; dialog?: boolean }) {
      return (
        <>
          <table>
            <tbody>
              <tr>
                <td>
                  <input type="checkbox" aria-label="Eins auswählen" />
                </td>
              </tr>
            </tbody>
          </table>
          {dialog && (
            <div role="dialog" aria-label="Dialog">
              <input aria-label="Feld" />
            </div>
          )}
          <BulkDock>{chosen && <BulkBar {...base} onAction={() => undefined} />}</BulkDock>
        </>
      );
    }
    const { rerender } = render(<Page chosen={false} />);
    const row = screen.getByRole('checkbox', { name: 'Eins auswählen' });
    const comes = (props: { chosen: boolean; dialog?: boolean }) => {
      height = 0;
      rerender(<Page chosen={false} dialog={props.dialog} />);
      resize();
      height = 90;
      rerender(<Page {...props} />);
      resize();
    };

    // By keyboard: the focused row comes up.
    row.focus();
    comes({ chosen: true });
    expect(reveal).toHaveBeenCalledOnce();
    expect(reveal.mock.contexts[0]).toBe(row.closest('tr'));
    // The focus in the bar: nothing moves.
    comes({ chosen: true });
    reveal.mockClear();
    screen.getAllByRole('button')[0]!.focus();
    height = 200;
    resize();
    expect(reveal).not.toHaveBeenCalled();
    // In a dialog: nothing moves.
    comes({ chosen: true, dialog: true });
    reveal.mockClear();
    screen.getByRole('textbox', { name: 'Feld' }).focus();
    height = 300;
    resize();
    expect(reveal).not.toHaveBeenCalled();
    // A pointer press on the row with the focus on the page: that row comes up.
    (document.activeElement as HTMLElement | null)?.blur();
    reveal.mockClear();
    row.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    comes({ chosen: true });
    expect(reveal).toHaveBeenCalledOnce();
    expect(reveal.mock.contexts[0]).toBe(row.closest('tr'));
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

  it('draws the same text anew under a new key, so it is said twice', () => {
    const { rerender } = render(<BulkDock note="Die Reihenfolge ist gespeichert." noteKey={1} />);
    const status = screen.getByRole('status');
    const first = status.firstChild;
    rerender(<BulkDock note="Die Reihenfolge ist gespeichert." noteKey={1} />);
    expect(status.firstChild).toBe(first);
    rerender(<BulkDock note="Die Reihenfolge ist gespeichert." noteKey={2} />);
    expect(screen.getByRole('status')).toBe(status);
    expect(status.firstChild).not.toBe(first);
    expect(status).toHaveTextContent('Die Reihenfolge ist gespeichert.');
  });

  it('stands above the bar while it stands, and names where the focus was outside', async () => {
    const user = userEvent.setup();
    const close = vi.fn();
    render(
      <>
        <button type="button">Spalte</button>
        <BulkDock note="1 Sender verschoben." closeLabel="Schliessen" onCloseNote={close}>
          <BulkBar
            label="Aktionen"
            countLabel="1 ausgewählt"
            clear={{ label: 'Auswahl aufheben', onPress: () => undefined }}
            actions={[{ key: 'on', label: 'Einschalten' }]}
            onAction={() => undefined}
            pickLabel="Aktion"
            runLabel="Ausführen"
            closeLabel="Schliessen"
          />
        </BulkDock>
      </>,
    );
    const status = screen.getByText('1 Sender verschoben.').closest('[role="status"]')!;
    const bar = screen.getByRole('region', { name: 'Aktionen' });
    expect(status.compareDocumentPosition(bar) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    await user.click(screen.getByRole('button', { name: 'Spalte' }));
    await user.click(screen.getByRole('button', { name: 'Schliessen' }));
    expect(close).toHaveBeenCalledWith(screen.getByRole('button', { name: 'Spalte' }));
  });
});
