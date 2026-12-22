import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { DataTable, type DataColumn } from './DataTable';

interface Job {
  id: string;
  name: string;
  state: string;
}

const rows: Job[] = [
  { id: 'scan', name: 'Bibliotheksscan', state: 'Bereit' },
  { id: 'fill', name: 'Metadaten auffüllen', state: '12 wartend' },
];

const columns: DataColumn<Job>[] = [
  { key: 'name', header: 'Jobart', rowHeader: true, cell: (row) => row.name },
  { key: 'state', header: 'Zustand', cell: (row) => row.state },
  {
    key: 'actions',
    header: 'Aktionen',
    hideHeader: true,
    cell: (row) => <button type="button">Starten {row.name}</button>,
  },
];

const table = () =>
  render(
    <DataTable
      caption="Jobarten"
      columns={columns}
      rows={rows}
      rowKey={(row) => row.id}
      expand={{ render: (row) => <p>Zeitplan von {row.name}</p> }}
    />,
  );

describe('DataTable with rows that fold out (concept 12, 11.2)', () => {
  it('keeps the table, its headers and the roles row and cell', () => {
    table();
    const grid = screen.getByRole('table', { name: 'Jobarten' });
    expect(
      within(grid)
        .getAllByRole('columnheader')
        .map((cell) => cell.textContent),
    ).toEqual(['Jobart', 'Zustand', 'Aktionen']);
    // Header row and two rows; the closed fold-outs are hidden rows.
    expect(within(grid).getAllByRole('row')).toHaveLength(3);
    expect(within(grid).getAllByRole('rowheader')).toHaveLength(2);
    expect(within(grid).getAllByRole('cell')).toHaveLength(4);
  });

  it('opens a row with Enter and Space into a row of its own below it', async () => {
    const user = userEvent.setup();
    table();
    const toggle = screen.getByRole('button', { name: 'Bibliotheksscan' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(toggle.closest('th')).toHaveAttribute('scope', 'row');

    toggle.focus();
    await user.keyboard('{Enter}');
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    const detail = screen.getByText('Zeitplan von Bibliotheksscan');
    const cell = detail.closest('td');
    expect(toggle).toHaveAttribute('aria-controls', cell?.id);
    expect(cell).toHaveAttribute('colspan', '3');
    // The fold-out is the next row of the table.
    expect(cell?.parentElement?.previousElementSibling).toBe(toggle.closest('tr'));
    expect(screen.getAllByRole('row')).toHaveLength(4);

    await user.keyboard(' ');
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByText('Zeitplan von Bibliotheksscan')).toBeNull();
  });

  it('moves with ↓ past a closed fold-out to the same control of the next row', async () => {
    const user = userEvent.setup();
    table();
    screen.getByRole('button', { name: 'Starten Bibliotheksscan' }).focus();
    await user.keyboard('{ArrowDown}');
    expect(screen.getByRole('button', { name: 'Starten Metadaten auffüllen' })).toHaveFocus();
    await user.keyboard('{ArrowUp}');
    expect(screen.getByRole('button', { name: 'Starten Bibliotheksscan' })).toHaveFocus();
  });

  it('follows the open rows of the page when it holds them', async () => {
    const user = userEvent.setup();
    const changes: [string, boolean][] = [];
    render(
      <DataTable
        caption="Jobarten"
        columns={columns}
        rows={rows}
        rowKey={(row) => row.id}
        expand={{
          render: (row) => row.state,
          expandedKeys: new Set(['fill']),
          onExpandedChange: (key, open) => changes.push([key, open]),
        }}
      />,
    );
    expect(screen.getByRole('button', { name: 'Metadaten auffüllen' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    await user.click(screen.getByRole('button', { name: 'Bibliotheksscan' }));
    expect(changes).toEqual([['scan', true]]);
  });

  it('leaves ↑ and ↓ to a select inside a fold-out', async () => {
    const user = userEvent.setup();
    render(
      <DataTable
        caption="Jobarten"
        columns={columns}
        rows={rows}
        rowKey={(row) => row.id}
        expand={{
          render: (row) => (
            <select aria-label={`Takt von ${row.name}`} defaultValue="6">
              <option value="1">1 h</option>
              <option value="6">6 h</option>
              <option value="24">24 h</option>
            </select>
          ),
        }}
      />,
    );
    await user.click(screen.getByRole('button', { name: 'Bibliotheksscan' }));
    const select = screen.getByRole('combobox', { name: 'Takt von Bibliotheksscan' });
    select.focus();
    const event = new KeyboardEvent('keydown', {
      key: 'ArrowDown',
      bubbles: true,
      cancelable: true,
    });
    select.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(false);
    expect(select).toHaveFocus();
  });

  it('leaves ↑ and ↓ to a text field in a row', () => {
    render(
      <DataTable
        caption="Notizen"
        columns={[
          { key: 'name', header: 'Jobart', rowHeader: true, cell: (row: Job) => row.name },
          {
            key: 'note',
            header: 'Notiz',
            cell: (row: Job) => <input aria-label={`Notiz zu ${row.name}`} />,
          },
        ]}
        rows={rows}
        rowKey={(row) => row.id}
      />,
    );
    const field = screen.getByRole('textbox', { name: 'Notiz zu Bibliotheksscan' });
    field.focus();
    const event = new KeyboardEvent('keydown', {
      key: 'ArrowDown',
      bubbles: true,
      cancelable: true,
    });
    field.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(false);
    expect(field).toHaveFocus();
  });
});

describe('DataTable with a fixed layout (K12-9)', () => {
  const sized: DataColumn<Job>[] = [
    { key: 'name', header: 'Jobart', rowHeader: true, width: '40%', cell: (row) => row.name },
    { key: 'state', header: 'Zustand', cell: (row) => row.state },
    {
      key: 'actions',
      header: 'Aktionen',
      hideHeader: true,
      width: '8rem',
      cell: (row) => <button type="button">Starten {row.name}</button>,
    },
  ];
  const widthsOf = (name: string) => {
    const grid = screen.getByRole('table', { name });
    return {
      grid,
      cols: Array.from(grid.querySelectorAll('colgroup > col'), (col) =>
        (col as HTMLTableColElement).style.getPropertyValue('--column-width'),
      ),
    };
  };

  it('takes the column widths from the definitions, not from the content', () => {
    render(
      <>
        <DataTable
          caption="Bibliothek"
          columns={sized}
          rows={rows}
          rowKey={(row) => row.id}
          layout="fixed"
        />
        <DataTable
          caption="Metadaten"
          columns={sized}
          rows={[{ id: 'long', name: 'Ein sehr viel längerer Name einer Jobart', state: '-' }]}
          rowKey={(row) => row.id}
          layout="fixed"
        />
      </>,
    );
    const first = widthsOf('Bibliothek');
    const second = widthsOf('Metadaten');
    expect(first.grid).toHaveClass('fixed');
    // One <col> per column; a column without a width shares what is left.
    expect(first.cols).toEqual(['40%', '', '8rem']);
    // Two groups with the same columns get the same widths, whatever their rows hold.
    expect(second.cols).toEqual(first.cols);
    // The headers and roles stay as they are.
    expect(
      within(first.grid)
        .getAllByRole('columnheader')
        .map((cell) => cell.textContent),
    ).toEqual(['Jobart', 'Zustand', 'Aktionen']);
  });

  it('sizes the columns from their content by default and ignores the widths', () => {
    render(<DataTable caption="Jobarten" columns={sized} rows={rows} rowKey={(row) => row.id} />);
    const { grid, cols } = widthsOf('Jobarten');
    expect(grid).not.toHaveClass('fixed');
    expect(cols).toEqual([]);
  });
});

describe('DataTable with rowKeys (concept 31, 20.3.8)', () => {
  interface Channel {
    id: string;
    name: string;
  }
  const channels: Channel[] = ['Eins', 'Zwei', 'Drei', 'Vier'].map((name) => ({ id: name, name }));
  const channelColumns: DataColumn<Channel>[] = [
    {
      key: 'pick',
      header: 'Auswahl',
      hideHeader: true,
      cell: (row) => <input type="checkbox" aria-label={`${row.name} auswählen`} />,
    },
    { key: 'name', header: 'Name', rowHeader: true, cell: (row) => row.name },
    {
      key: 'edit',
      header: 'Aktionen',
      hideHeader: true,
      cell: (row) => <button type="button">Bearbeiten {row.name}</button>,
    },
  ];
  const draw = () =>
    render(
      <>
        <button type="button">Davor</button>
        <DataTable
          caption="Sender"
          columns={channelColumns}
          rows={channels}
          rowKey={(row) => row.id}
          rowKeys
        />
        <button type="button">Danach</button>
      </>,
    );

  it('is one stop in the Tab order: the first row, then out of the table', async () => {
    const user = userEvent.setup();
    draw();
    screen.getByRole('button', { name: 'Davor' }).focus();
    await user.tab();
    expect(screen.getByRole('checkbox', { name: 'Eins auswählen' })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole('button', { name: 'Bearbeiten Eins' })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole('button', { name: 'Danach' })).toHaveFocus();
    await user.tab({ shift: true });
    expect(screen.getByRole('button', { name: 'Bearbeiten Eins' })).toHaveFocus();
  });

  it('follows the focus, also one set by script, and keeps the column with End and Home', async () => {
    const user = userEvent.setup();
    draw();
    screen.getByRole('button', { name: 'Bearbeiten Zwei' }).focus();
    expect(screen.getByRole('checkbox', { name: 'Eins auswählen' })).toHaveAttribute(
      'tabindex',
      '-1',
    );
    expect(screen.getByRole('checkbox', { name: 'Zwei auswählen' })).not.toHaveAttribute(
      'tabindex',
    );
    await user.keyboard('{End}');
    expect(screen.getByRole('button', { name: 'Bearbeiten Vier' })).toHaveFocus();
    await user.keyboard('{Home}');
    expect(screen.getByRole('button', { name: 'Bearbeiten Eins' })).toHaveFocus();
    await user.keyboard('{ArrowDown}');
    expect(screen.getByRole('button', { name: 'Bearbeiten Zwei' })).toHaveFocus();
    await user.keyboard('{PageDown}');
    expect(screen.getByRole('button', { name: 'Bearbeiten Vier' })).toHaveFocus();
    screen.getByRole('button', { name: 'Davor' }).focus();
    await user.tab();
    expect(screen.getByRole('checkbox', { name: 'Vier auswählen' })).toHaveFocus();
  });
});

describe('DataTable that stops being virtual', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('leaves no row observed without its index (TanStack «Missing attribute name»)', () => {
    // A ResizeObserver that keeps what it observes and reports a new size of each on demand.
    const observed = new Map<Element, ResizeObserverCallback>();
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(private readonly callback: ResizeObserverCallback) {}
        observe(target: Element) {
          observed.set(target, this.callback);
        }
        unobserve(target: Element) {
          observed.delete(target);
        }
        disconnect() {
          for (const [target, callback] of observed) {
            if (callback === this.callback) observed.delete(target);
          }
        }
      },
    );
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const many: Job[] = Array.from({ length: 30 }, (_, index) => ({
      id: `job-${index}`,
      name: `Job ${index}`,
      state: 'Bereit',
    }));
    const view = (virtual: boolean) => (
      <DataTable
        caption="Jobarten"
        columns={columns}
        rows={many}
        rowKey={(row) => row.id}
        virtual={virtual}
      />
    );
    const { rerender } = render(view(true));
    expect(document.querySelectorAll('tr[data-index]').length).toBeGreaterThan(0);
    // A search narrows the list below the virtual threshold: the same rows stay drawn.
    rerender(view(false));
    for (const [target, callback] of [...observed]) {
      callback([{ target } as unknown as ResizeObserverEntry], {} as ResizeObserver);
    }
    expect(warn).not.toHaveBeenCalledWith(expect.stringContaining('Missing attribute name'));
  });
});

describe('DataTable bringing a row into view (QA 3, D6 and D8)', () => {
  const fields = () =>
    render(
      <DataTable
        caption="Notizen"
        columns={[
          { key: 'name', header: 'Jobart', rowHeader: true, cell: (row: Job) => row.name },
          {
            key: 'note',
            header: 'Notiz',
            cell: (row: Job) => <input type="time" aria-label={`Zeit von ${row.name}`} />,
          },
          {
            key: 'actions',
            header: 'Aktionen',
            hideHeader: true,
            cell: (row: Job) => <button type="button">Starten {row.name}</button>,
          },
        ]}
        rows={rows}
        rowKey={(row) => row.id}
      />,
    );

  afterEach(() => {
    Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
  });

  it('brings the row of a keyboard focus into view, never after a pointer press', () => {
    const reveal = vi.fn();
    HTMLElement.prototype.scrollIntoView = reveal;
    fields();
    const first = screen.getByLabelText('Zeit von Bibliotheksscan');
    const second = screen.getByLabelText('Zeit von Metadaten auffüllen');
    // A click into a time field: it matches :focus-visible, yet the page stays.
    document.dispatchEvent(new Event('pointerdown'));
    first.focus();
    expect(reveal).not.toHaveBeenCalled();
    // By keyboard the row comes whole into view.
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }));
    second.focus();
    expect(reveal).toHaveBeenCalledOnce();
    expect(reveal.mock.contexts[0]).toBe(second.closest('tr'));
  });

  /** The fixed header as the token gives it: 64 px tall (jsdom lays nothing out). */
  const header = () =>
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (
      this: HTMLElement,
    ) {
      const tall = this.style.height.includes('--sc-size-header-height');
      return new DOMRect(0, 0, 100, tall ? 64 : 20);
    });
  /** The row's top margin while it is scrolled into view, by keyboard. */
  const marginWhileRevealed = (field: HTMLElement) => {
    let margin = 'not called';
    HTMLElement.prototype.scrollIntoView = function (this: HTMLElement) {
      margin = this.style.getPropertyValue('scroll-margin-block-start');
    };
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }));
    field.focus();
    return margin;
  };
  /** Gives `element` a vertical overflow that scrolls (or seems to). */
  const overflowing = (element: HTMLElement) => {
    element.style.overflowY = 'auto';
    Object.defineProperty(element, 'scrollHeight', { configurable: true, value: 101 });
    Object.defineProperty(element, 'clientHeight', { configurable: true, value: 100 });
  };

  it('keeps the header clear while a row comes into view, also with a pixel of overflow in its frame (D3, L-5)', () => {
    const box = header();
    fields();
    const field = screen.getByLabelText('Zeit von Metadaten auffüllen');
    // The table's frame scrolls sideways; its overflow-y computes to auto as well.
    overflowing(field.closest('table')!.parentElement!);
    expect(marginWhileRevealed(field)).toBe('64px');
    // Taken off again after the scroll.
    expect(field.closest('tr')!.style.getPropertyValue('scroll-margin-block-start')).toBe('');
    box.mockRestore();
  });

  it('takes no header margin for a row in a pane that scrolls itself', () => {
    const box = header();
    const { container } = fields();
    overflowing(container);
    expect(marginWhileRevealed(screen.getByLabelText('Zeit von Metadaten auffüllen'))).toBe('');
    box.mockRestore();
  });

  it('keeps the focus and the page with ↑ at the first row and ↓ at the last', () => {
    fields();
    const press = (button: HTMLElement, key: string) => {
      button.focus();
      const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true });
      button.dispatchEvent(event);
      return event.defaultPrevented;
    };
    const first = screen.getByRole('button', { name: 'Starten Bibliotheksscan' });
    const last = screen.getByRole('button', { name: 'Starten Metadaten auffüllen' });
    expect(press(first, 'ArrowUp')).toBe(true);
    expect(first).toHaveFocus();
    expect(press(last, 'ArrowDown')).toBe(true);
    expect(last).toHaveFocus();
    // A time field keeps its arrows, also at the first row: they change its value.
    expect(press(screen.getByLabelText('Zeit von Bibliotheksscan'), 'ArrowUp')).toBe(false);
  });
});

describe('a table wider than its frame', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });
  const wide = (own: DataColumn<Job>[]) => {
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(private readonly report: () => void) {}
        observe() {
          this.report();
        }
        disconnect() {
          /* nothing kept */
        }
      },
    );
    vi.spyOn(Element.prototype, 'scrollWidth', 'get').mockReturnValue(600);
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(300);
    const table = (now: DataColumn<Job>[]) => (
      <DataTable caption="Jobarten" columns={now} rows={rows} rowKey={(row) => row.id} />
    );
    const { rerender } = render(table(own));
    return (now: DataColumn<Job>[]) => rerender(table(now));
  };

  it('is a stop of Tab with its name when nothing inside brings the keyboard there', async () => {
    wide(columns.slice(0, 2));
    await userEvent.tab();
    expect(screen.getByRole('group', { name: 'Jobarten' })).toHaveFocus();
  });

  it('adds no stop when a control inside does', async () => {
    wide(columns);
    await userEvent.tab();
    expect(screen.getByRole('button', { name: 'Starten Bibliotheksscan' })).toHaveFocus();
    expect(screen.queryByRole('group')).toBeNull();
  });

  it('takes the stop away and brings it back as the content changes, at the same size', async () => {
    const show = wide(columns.slice(0, 2));
    expect(screen.getByRole('group', { name: 'Jobarten' })).toBeVisible();
    show(columns);
    await waitFor(() => expect(screen.queryByRole('group')).toBeNull());
    show(columns.slice(0, 2));
    expect(await screen.findByRole('group', { name: 'Jobarten' })).toBeVisible();
  });
});
