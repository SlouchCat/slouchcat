import {
  Fragment,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from 'react';
import { Icon } from './Icon';
import { Skeleton } from './Skeleton';
import { rootPadding, useVirtualPlaces, windowCovers, type PlaceSpan } from './useVirtualPlaces';
import styles from './DataTable.module.css';

export interface DataColumn<T> {
  key: string;
  header: string;
  cell: (row: T) => ReactNode;
  /** The cell names its row for screen readers (`<th scope="row">`), usually the first column. */
  rowHeader?: boolean;
  /** Keep the header for screen readers only (an actions column). */
  hideHeader?: boolean;
  /** Right-aligned content (actions, numbers). */
  align?: 'start' | 'end';
  /**
   * The column's width in a table with `layout="fixed"`: a share of the table (`'24%'`) or a
   * length in rem for content of a known size (a checkbox, a button, a short header word).
   * Columns without one share what is left equally. When every column has a length, the table
   * is at least as wide as their sum and shares more room out among them. Ignored in the
   * automatic layout and on a phone.
   */
  width?: string;
}

/** Rows that fold out (concept 12, 11.2): what a row shows below itself when it is open. */
export interface DataTableExpand<T> {
  /** The fold-out of a row, in a row of its own below it (`<tr><td colSpan>`). */
  render: (row: T) => ReactNode;
  /** Open rows when the page holds them; uncontrolled (all closed at first) without. */
  expandedKeys?: ReadonlySet<string>;
  onExpandedChange?: (key: string, expanded: boolean) => void;
}

interface DataTableProps<T> {
  /** Name of the table (its caption, visible to screen readers only). */
  caption: string;
  columns: readonly DataColumn<T>[];
  /** The records; an undefined one is an empty place while its page is on its way. */
  rows: readonly (T | undefined)[];
  rowKey: (row: T) => string;
  /**
   * Rows that fold out: the cell of the row-header column (else the first) becomes a button with
   * `aria-expanded` and `aria-controls`; its content must not hold controls of its own.
   */
  expand?: DataTableExpand<T>;
  /**
   * `fixed`: the columns take their `width`, not the width of their content, so several tables
   * with the same columns (one per group of a page) line up (K12-9). Text wraps inside its
   * column; below a least width the table scrolls sideways in its frame. Below 768 px (a phone)
   * the table lays out as `auto`. `auto` (the default): the browser sizes the columns from their
   * content.
   */
  layout?: 'auto' | 'fixed';
  /**
   * A long table (concept 18 C-3, useVirtualPlaces): only the rows near the view are in the
   * document, with room for the others above and below; ↑/↓ and Tab bring a row that is not
   * drawn into view. Best with `layout="fixed"`, so the columns keep their widths while the rows
   * change. No fold-outs (`expand`) in a virtual table.
   */
  virtual?: boolean;
  /** The places to read (a virtual table, useVirtualPlaces). */
  onRange?: (span: PlaceSpan) => void;
  /**
   * The table is one stop in the Tab order (concept 31, 20.3.8): only the controls of the row
   * with the focus (else the first drawn row) are tabbable, Tab from its last control leaves the
   * table. ↑/↓ as always; Page up/down move by a screen of rows, Home and End to the first and
   * the last row, in the same column, also to rows not loaded yet (useVirtualPlaces). Space stays
   * with the cell's control. The row follows any focus, also one set by script.
   */
  rowKeys?: boolean;
}

/** The expected height of a row of a virtual table in px, until it is measured. */
const ROW_ESTIMATE = 48;

const FOCUSABLE =
  'a[href], button:not(:disabled), input:not(:disabled), [tabindex="0"], [data-row-tab="0"]';

/**
 * Every control of a row whose place in the Tab order `rowKeys` manages. `data-row-tab` keeps
 * what the control had: "0" for an explicit tabindex 0, "none" for none.
 */
const ROW_CONTROLS = 'a[href], button, input, select, textarea, [tabindex="0"], [data-row-tab]';

/** Keys of `rowKeys` that move by more than one row. */
const JUMPS = new Set(['PageUp', 'PageDown', 'Home', 'End']);

/**
 * Makes the controls of the record row at place `active` tabbable and takes the others out of
 * the Tab order; the first drawn row stands in when that row is not drawn.
 */
function rovingTabs(body: HTMLTableSectionElement, active: number) {
  // Each row's controls read once: this runs after every render of the table.
  const rows = [...body.querySelectorAll<HTMLTableRowElement>('tr[data-place]')]
    .map((row) => ({ row, controls: row.querySelectorAll<HTMLElement>(ROW_CONTROLS) }))
    .filter(({ controls }) => controls.length > 0);
  const current = rows.find(({ row }) => Number(row.dataset.place) === active)?.row ?? rows[0]?.row;
  for (const { row, controls } of rows) {
    for (const control of controls) {
      if (row === current) {
        const kept = control.dataset.rowTab;
        if (kept === undefined) continue;
        if (kept === '0') control.setAttribute('tabindex', '0');
        else control.removeAttribute('tabindex');
        delete control.dataset.rowTab;
      } else if (control.dataset.rowTab === undefined) {
        control.dataset.rowTab = control.getAttribute('tabindex') === '0' ? '0' : 'none';
        control.setAttribute('tabindex', '-1');
      }
    }
  }
}

/**
 * Controls that use ↑ and ↓ themselves (a select picks, a field moves the caret). A checkbox
 * has no use for them and keeps moving between rows.
 */
const OWN_ARROWS =
  'input:not([type="checkbox"]), select, textarea, [contenteditable], [role="radiogroup"], [role="slider"], [role="listbox"], [role="combobox"]';

/** A row of a record, not the fold-out below it. */
const isRecordRow = (row: Element | null): row is HTMLTableRowElement =>
  row instanceof HTMLTableRowElement && row.hasAttribute('data-row-key') && !row.hidden;

/**
 * Moves focus between rows with ↑ and ↓: from a control in one row to the control in the same
 * column of the next row (or its first control). Tab keeps the DOM order and leaves the table.
 * Inside a fold-out and inside controls with arrows of their own the keys stay where they are.
 */
function moveBetweenRows(event: KeyboardEvent) {
  if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  const target = event.target as HTMLElement;
  if (target.closest(OWN_ARROWS)) return;
  const cell = target.closest('td, th');
  const row = cell?.parentElement ?? null;
  if (!(cell instanceof HTMLTableCellElement) || !isRecordRow(row)) return;
  const step = (from: Element) =>
    event.key === 'ArrowDown' ? from.nextElementSibling : from.previousElementSibling;
  // Fold-outs, open or closed, are rows of their own; the arrows go from record to record. The
  // room for rows of a virtual table that are not drawn ends the way (useVirtualPlaces goes on).
  const isSpacer = (element: Element | null) => element?.hasAttribute('data-spacer') === true;
  let next = step(row);
  while (next instanceof HTMLTableRowElement && !isSpacer(next) && !isRecordRow(next)) {
    next = step(next);
  }
  if (isSpacer(next)) return;
  // The list's first or last row: the focus stays and the page stays too. The browser would
  // scroll the page by a line per press and carry the focused row under a bar or the header
  // (QA D8: five presses in Firefox moved the first row of «Gruppen» under the bulk bar). The
  // price, on purpose: ↓ at the last row no longer scrolls on to what follows the table; Page
  // down, Space on the page and Tab still do (review 4, L-2).
  if (!(next instanceof HTMLTableRowElement)) {
    event.preventDefault();
    return;
  }
  const sameColumn = next.cells[cell.cellIndex]?.querySelector<HTMLElement>(FOCUSABLE);
  const destination = sameColumn ?? next.querySelector<HTMLElement>(FOCUSABLE);
  if (!destination) return;
  event.preventDefault();
  destination.focus();
}

/**
 * Whether the last input was a pointer (a press) rather than a key: one pair of listeners for the
 * whole app, set up by the first table. `:focus-visible` cannot tell: a text field, a time field
 * or a select matches it after a click as well (QA D6).
 */
let pointerLast = false;
let watching = false;
function watchModality() {
  if (watching || typeof document === 'undefined') return;
  watching = true;
  document.addEventListener(
    'pointerdown',
    () => {
      pointerLast = true;
    },
    true,
  );
  document.addEventListener(
    'keydown',
    () => {
      pointerLast = false;
    },
    true,
  );
}

/**
 * Whether an element between the table and the page scrolls (a dialog, a pane): the row scrolls
 * there. The table's own frame is left out: its `overflow-x: auto` computes `overflow-y` to
 * `auto` as well, and a pixel of vertical overflow would switch the header margin off (review 4,
 * L-5).
 */
function scrollsInside(node: Element): boolean {
  const table = node.closest('table');
  const frameClass = styles.frame;
  const frame =
    frameClass && table?.parentElement?.classList.contains(frameClass) ? table.parentElement : null;
  for (
    let element = (frame ?? table ?? node).parentElement;
    element && element !== document.body && element !== document.documentElement;
    element = element.parentElement
  ) {
    const { overflowY } = getComputedStyle(element);
    if (
      (overflowY === 'auto' || overflowY === 'scroll') &&
      element.scrollHeight > element.clientHeight
    ) {
      return true;
    }
  }
  return false;
}

/**
 * A row that takes the focus by keyboard comes whole into view, not only its control (the
 * browser scrolls just the control into view): ↑/↓, Page up/down, Home, End and Tab never leave
 * the focused row cut at the bottom or under the header or a bar (WCAG 2.2, 2.4.11). What covers
 * the window is what the virtual lists take (`windowCovers`): the app's fixed header at
 * the top, which most pages give no scroll padding for, and the page's scroll padding at the
 * bottom. Not after a pointer press: a row half in view, or a field in a fold-out, that is clicked
 * stays under the pointer.
 */
function revealRow(event: FocusEvent) {
  const target = event.target;
  if (pointerLast || !(target instanceof HTMLElement)) return;
  const row = target.closest('tr');
  if (!row || typeof row.scrollIntoView !== 'function') return;
  // In the window the header covers more than the page's padding says: the row keeps that much
  // more room above it while it is brought into view.
  const extra = scrollsInside(row) ? 0 : Math.max(0, windowCovers().top - rootPadding('start'));
  if (extra > 0) row.style.setProperty('scroll-margin-block-start', `${extra}px`);
  row.scrollIntoView({ block: 'nearest' });
  if (extra > 0) row.style.removeProperty('scroll-margin-block-start');
}

const CONTROLS = 'a[href], button, input, select, textarea, [tabindex="0"]';

/**
 * Whether the frame needs a stop of Tab of its own: columns stand outside it and no control inside
 * brings the keyboard there (WCAG 2.1.1). With a control the arrows and Tab already scroll it.
 */
function useScrollStop() {
  const ref = useRef<HTMLDivElement>(null);
  const [needsStop, setNeedsStop] = useState(false);
  useEffect(() => {
    const frame = ref.current;
    if (!frame || typeof ResizeObserver === 'undefined') return undefined;
    const measure = () => {
      // Controls first: with one inside, rows that come and go cost no layout. A pixel of rounding
      // is no column.
      setNeedsStop(
        frame.querySelector(CONTROLS) === null && frame.scrollWidth > frame.clientWidth + 1,
      );
    };
    const sizes = new ResizeObserver(measure);
    sizes.observe(frame);
    if (frame.firstElementChild) sizes.observe(frame.firstElementChild);
    // Other content may bring or take a control without another size.
    const content = new MutationObserver(measure);
    content.observe(frame, { childList: true, subtree: true });
    return () => {
      sizes.disconnect();
      content.disconnect();
    };
  }, []);
  return { ref, needsStop };
}

/**
 * A table of records (devices, streams) with header row and row headers. Each row's controls
 * (buttons, links) are in the Tab order; ↑/↓ jump between rows. On narrow screens the table
 * scrolls sideways inside its frame instead of widening the page. With `expand` a row folds out
 * into a row of its own below it; the table, its headers and the roles row/cell stay as they are.
 */
export function DataTable<T>({
  caption,
  columns,
  rows,
  rowKey,
  expand,
  layout = 'auto',
  virtual = false,
  onRange,
  rowKeys = false,
}: DataTableProps<T>) {
  const id = useId();
  const { ref: frameRef, needsStop } = useScrollStop();
  const [ownExpanded, setOwnExpanded] = useState<ReadonlySet<string>>(() => new Set());
  const expanded = expand?.expandedKeys ?? ownExpanded;
  const toggle = (key: string) => {
    const open = !expanded.has(key);
    const next = new Set(ownExpanded);
    if (open) next.add(key);
    else next.delete(key);
    setOwnExpanded(next);
    expand?.onExpandedChange?.(key, open);
  };
  const toggleColumn = expand
    ? (columns.find((column) => column.rowHeader) ?? columns[0])?.key
    : undefined;
  // A native listener: the rows are not widgets of their own, only their controls are.
  const body = useRef<HTMLTableSectionElement>(null);
  useEffect(() => {
    const node = body.current;
    if (!node) return;
    watchModality();
    node.addEventListener('keydown', moveBetweenRows);
    node.addEventListener('focusin', revealRow);
    return () => {
      node.removeEventListener('keydown', moveBetweenRows);
      node.removeEventListener('focusin', revealRow);
    };
  }, []);
  // The rows start at the body, below the header row: its top is the scroll margin.
  const places = useVirtualPlaces({
    count: rows.length,
    virtual,
    estimate: ROW_ESTIMATE,
    root: body,
    onRange,
    ready: (index) => rows[index] !== undefined,
    arrows: true,
    tabPlaces: !rowKeys,
  });

  // `rowKeys`: the row with the focus is the table's one stop in the Tab order. Set on the drawn
  // controls after every render (rows come and go while the window scrolls).
  const active = useRef(0);
  useLayoutEffect(() => {
    if (rowKeys && body.current) rovingTabs(body.current, active.current);
  });
  const go = useRef(places.go);
  useEffect(() => {
    go.current = places.go;
  });
  useEffect(() => {
    const node = body.current;
    if (!node || !rowKeys) return;
    const onFocusIn = (event: FocusEvent) => {
      const row = (event.target as HTMLElement).closest<HTMLElement>('tr[data-place]');
      if (!row) return;
      active.current = Number(row.dataset.place);
      rovingTabs(node, active.current);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (!JUMPS.has(event.key) || event.altKey || event.ctrlKey || event.metaKey) return;
      if (event.shiftKey) return;
      const target = event.target as HTMLElement;
      if (target.closest(OWN_ARROWS)) return;
      const cell = target.closest('td, th');
      const row = cell?.parentElement;
      if (!(cell instanceof HTMLTableCellElement) || !(row instanceof HTMLTableRowElement)) return;
      const index = Number(row.dataset.place);
      if (Number.isNaN(index)) return;
      const total = node.closest('table')?.getAttribute('aria-rowcount');
      const count =
        total === null || total === undefined
          ? node.querySelectorAll('tr[data-place]').length
          : Number(total) - 1;
      const height = Math.max(1, row.getBoundingClientRect().height);
      const page = Math.max(1, Math.floor((window.innerHeight * 0.8) / height));
      const next =
        event.key === 'Home'
          ? 0
          : event.key === 'End'
            ? count - 1
            : event.key === 'PageUp'
              ? Math.max(0, index - page)
              : Math.min(count - 1, index + page);
      event.preventDefault();
      if (next === index) return;
      const position = Math.max(0, [...row.querySelectorAll(FOCUSABLE)].indexOf(target));
      go.current(next, position, cell.cellIndex);
    };
    node.addEventListener('focusin', onFocusIn);
    node.addEventListener('keydown', onKeyDown);
    return () => {
      node.removeEventListener('focusin', onFocusIn);
      node.removeEventListener('keydown', onKeyDown);
    };
  }, [rowKeys]);
  // Room for the rows that are not drawn: a row of its own above and below them.
  const spacer = (height: number, end: number) =>
    height > 0 ? (
      <tr
        key={`spacer-${end}`}
        className={styles.spacer}
        data-spacer=""
        aria-hidden="true"
        style={{ height }}
      >
        <td colSpan={columns.length} />
      </tr>
    ) : null;
  return (
    <div
      ref={frameRef}
      className={styles.frame}
      {...(needsStop ? { role: 'group', 'aria-label': caption, tabIndex: 0 } : {})}
    >
      <table
        className={`${styles.table} ${layout === 'fixed' ? styles.fixed : ''}`}
        // A virtual table has only some of its rows in the document: their count and positions.
        {...(virtual ? { 'aria-rowcount': rows.length + 1 } : {})}
      >
        <caption className={styles.caption}>{caption}</caption>
        {layout === 'fixed' && (
          <colgroup>
            {columns.map((column) => (
              <col
                key={column.key}
                // A variable, not the width itself: the stylesheet applies it from 768 px only.
                style={
                  column.width === undefined
                    ? undefined
                    : ({ '--column-width': column.width } as CSSProperties)
                }
              />
            ))}
          </colgroup>
        )}
        <thead>
          <tr {...(virtual ? { 'aria-rowindex': 1 } : {})}>
            {columns.map((column) => (
              <th
                key={column.key}
                scope="col"
                className={`${styles.head} ${column.align === 'end' ? styles.end : ''}`}
              >
                {column.hideHeader ? (
                  <span className={styles.caption}>{column.header}</span>
                ) : (
                  column.header
                )}
              </th>
            ))}
          </tr>
        </thead>
        <tbody ref={body}>
          {places.rows.map(({ index, space }) => {
            const row = rows[index];
            // Room for the rows above that are not drawn (useVirtualPlaces).
            const room = spacer(space, index);
            // A virtual table measures each drawn row (useVirtualPlaces).
            // Its position among all rows (the header row is the first) for screen readers.
            const measured = virtual
              ? { 'data-index': index, ref: places.measure, 'aria-rowindex': index + 2 }
              : {};
            if (row === undefined) {
              // An empty place: a record row without controls, so ↑/↓ stop at it until it fills.
              return (
                <Fragment key={`place-${index}`}>
                  {room}
                  <tr
                    className={styles.row}
                    data-row-key={`place-${index}`}
                    data-place={index}
                    {...measured}
                  >
                    <td colSpan={columns.length} className={styles.cell}>
                      <Skeleton />
                    </td>
                  </tr>
                </Fragment>
              );
            }
            const key = rowKey(row);
            const open = expanded.has(key);
            const detailId = `${id}-${index}`;
            return (
              <Fragment key={key}>
                {room}
                <tr className={styles.row} data-row-key={key} data-place={index} {...measured}>
                  {columns.map((column) => {
                    const className = `${styles.cell} ${column.align === 'end' ? styles.end : ''}`;
                    const content =
                      column.key === toggleColumn ? (
                        <button
                          type="button"
                          className={styles.toggle}
                          aria-expanded={open}
                          aria-controls={detailId}
                          onClick={() => toggle(key)}
                        >
                          <span className={`${styles.chevron} ${open ? styles.open : ''}`}>
                            <Icon name="chevronRight" size="sm" />
                          </span>
                          {column.cell(row)}
                        </button>
                      ) : (
                        column.cell(row)
                      );
                    return column.rowHeader ? (
                      <th key={column.key} scope="row" className={className}>
                        {content}
                      </th>
                    ) : (
                      <td key={column.key} className={className}>
                        {content}
                      </td>
                    );
                  })}
                </tr>
                {expand && (
                  <tr className={styles.detailRow} hidden={!open}>
                    <td id={detailId} colSpan={columns.length} className={styles.detail}>
                      {open && expand.render(row)}
                    </td>
                  </tr>
                )}
              </Fragment>
            );
          })}
          {spacer(places.after, -1)}
        </tbody>
      </table>
    </div>
  );
}
