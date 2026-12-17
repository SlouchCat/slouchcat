import { focusLost } from '@/ui/aria';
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

/**
 * Gives the focus, never with a scroll, to a row in view (`focusRowInView`, the acted rows
 * first); else to the list's Tab stop, also outside the window; only when the list has no row at
 * all, to `fallback` (the h1 or the search). Never the h1 or the search while the list has rows:
 * focusing them scrolled the page to its top (QA D2, review of round 5).
 */
export function placeFocusInList(
  list: HTMLElement | null,
  fallback: HTMLElement | null,
  prefer?: ReadonlySet<string>,
): void {
  if (focusRowInView(list, prefer)) return;
  const rows = [...(list?.querySelectorAll<HTMLElement>(RECORD_ROWS) ?? [])];
  const stop =
    rows.map(controlOf).find((control) => control && control.getAttribute('tabindex') !== '-1') ??
    (rows[0] ? controlOf(rows[0]) : null);
  (stop ?? fallback)?.focus({ preventScroll: true });
}

/**
 * `placeFocusInList` for a focus lost after an action in the list; nothing when the focus is not
 * lost (another path placed it already, or the reader moved on).
 */
export function refocusAfterListAction(
  list: HTMLElement | null,
  fallback: HTMLElement | null,
  prefer?: ReadonlySet<string>,
): void {
  if (focusLost()) placeFocusInList(list, fallback, prefer);
}

/**
 * «Schliessen» of the dock's quiet line, never with a scroll: the focus goes back to `back`
 * (where the reader worked before, e.g. a button of «Sender ordnen» below the list) while it is
 * enabled and stands in the window; else to a row in view; else to the nearest control in view
 * around `back` (a column of «Sender ordnen» when its button turned off); else as
 * `placeFocusInList`. Nothing when the focus is not lost.
 */
export function refocusAfterClose(
  back: HTMLElement | null,
  list: HTMLElement | null,
  fallback: HTMLElement | null,
): void {
  if (!focusLost()) return;
  if (back?.isConnected && !back.matches(':disabled') && inWindow(back)) {
    back.focus({ preventScroll: true });
    if (document.activeElement === back) return;
  }
  if (focusRowInView(list)) return;
  for (let node = back?.parentElement; node && node !== document.body; node = node.parentElement) {
    const near = [...node.querySelectorAll<HTMLElement>(FOCUSABLE)].find(
      (control) =>
        !control.closest('[data-bulk-dock]') &&
        control.getAttribute('tabindex') !== '-1' &&
        inWindow(control),
    );
    if (near) {
      near.focus({ preventScroll: true });
      if (document.activeElement === near) return;
    }
  }
  placeFocusInList(list, fallback);
}

const FOCUSABLE =
  'a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), [tabindex]';

/** Whole in the window between the header and what covers the bottom. */
function inWindow(element: HTMLElement): boolean {
  const cover = windowCovers();
  const box = element.getBoundingClientRect();
  return (
    box.height > 0 &&
    box.top >= cover.top - 1 &&
    box.bottom <= window.innerHeight - cover.bottom + 1
  );
}
