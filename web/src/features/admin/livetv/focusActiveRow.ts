/**
 * Gives the focus to the box of the list's row in the Tab order (the row last worked in; the
 * list is one Tab stop) when «Auswahl aufheben» takes the bar and its control away. The bar
 * stands at the bottom of the window, so the focus goes back to where the reader works, without
 * a scroll: by keyboard that row stands in view (the reader came from it), by the pointer the
 * page stays where it is. False when the list has no such row.
 */
export function focusActiveRow(list: HTMLElement | null): boolean {
  const box = list?.querySelector<HTMLElement>(
    'tbody tr input[type="checkbox"]:not([tabindex="-1"]):not(:disabled)',
  );
  if (!box) return false;
  box.focus({ preventScroll: true });
  return true;
}
