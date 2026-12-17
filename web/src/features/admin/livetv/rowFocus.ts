import { windowCovers } from '@/ui';

// Where the focus goes when the bulk bar takes its control away («Auswahl aufheben», a finished
// bulk action, «Schliessen» of the quiet line): to a row the reader sees, so the page does not
// move (the h1 at the top of the page would scroll it there, QA D2).

const RECORD_ROWS = 'tbody tr[data-row-key][data-place]';
/** A row's selection box (its switches are checkboxes too, with the role switch). */
const BOX = 'input[type="checkbox"]:not([role="switch"])';

/** The control of a row that takes the focus: its box, else its first control. */
function controlOf(row: Element): HTMLElement | null {
  return (
    row.querySelector<HTMLElement>(`${BOX}:not(:disabled)`) ??
    row.querySelector<HTMLElement>('a[href], button:not(:disabled), input:not(:disabled)')
  );
}

/** The keys of the rows whose box is ticked now: the rows a bulk action acts on. */
export function chosenRowKeys(list: HTMLElement | null): ReadonlySet<string> {
  const keys = new Set<string>();
  for (const row of list?.querySelectorAll<HTMLElement>(RECORD_ROWS) ?? []) {
    const key = row.dataset.rowKey;
    if (key && row.querySelector(`${BOX}:checked`)) keys.add(key);
  }
  return keys;
}

/**
 * Gives the focus, without a scroll, to a row that stands whole in the window between the header
 * and what covers the bottom: one of the rows `prefer` names (the rows just acted on), else the
 * list's row in the Tab order (the row last worked in; the list is one Tab stop), else the first
 * row in view. False when no row stands in view; the caller then picks a stable place.
 */
export function focusRowInView(
  list: HTMLElement | null,
  prefer: ReadonlySet<string> = new Set(),
): boolean {
  if (!list) return false;
  const cover = windowCovers();
  const bottom = window.innerHeight - cover.bottom;
  const inView = [...list.querySelectorAll<HTMLElement>(RECORD_ROWS)].filter((row) => {
    const box = row.getBoundingClientRect();
    return box.height > 0 && box.top >= cover.top - 1 && box.bottom <= bottom + 1;
  });
  const row =
    inView.find((candidate) => prefer.has(candidate.dataset.rowKey ?? '')) ??
    inView.find((candidate) => controlOf(candidate)?.getAttribute('tabindex') !== '-1') ??
    inView[0];
  const control = row ? controlOf(row) : null;
  if (!control) return false;
  control.focus({ preventScroll: true });
  return true;
}
