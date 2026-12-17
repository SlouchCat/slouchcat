import { useLayoutEffect, useRef, type RefObject } from 'react';

/**
 * Keeps `ref` (a list) where it stands on the screen when `key` changes: the bulk bar coming or
 * going above the list would push the rows under the pointer (the QA of package 14: the first row
 * of «Sender» moved from y 470 to 612 when the first box was ticked). The page scrolls by what the
 * list moved, before the browser paints. The holder turns the browser's own scroll anchoring off
 * (`overflow-anchor: none`), or the page would move twice. A page too short to scroll keeps the
 * rest of the move.
 */
export function useKeepInPlace(ref: RefObject<HTMLElement | null>, key: string): void {
  // The list's top in the document (not the screen), so scrolling between two renders counts not.
  const last = useRef<{ key: string; top: number } | null>(null);
  useLayoutEffect(() => {
    // A frame with `display: contents` has no box of its own: its first child stands for it.
    const frame = ref.current;
    const node =
      frame && getComputedStyle(frame).display === 'contents' ? frame.firstElementChild : frame;
    if (!node) {
      last.current = null;
      return;
    }
    const top = node.getBoundingClientRect().top + window.scrollY;
    const before = last.current;
    if (before && before.key !== key && top !== before.top) {
      window.scrollBy({ top: top - before.top, behavior: 'instant' });
    }
    last.current = { key, top };
  });
}
