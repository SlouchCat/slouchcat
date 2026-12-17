import { useEffect, type RefObject } from 'react';

/** The anchor and its top in the document (not on the screen: scrolling moves it not). */
interface Anchor {
  node: Element;
  top: number;
}

const documentTop = (node: Element) => node.getBoundingClientRect().top + window.scrollY;

/** Whether `node` stands in a sticky box below `root`: such a box moves with the scrolling. */
function inSticky(node: Element, root: Element): boolean {
  for (let at: Element | null = node; at && at !== root; at = at.parentElement) {
    if (getComputedStyle(at).position === 'sticky') return true;
  }
  return false;
}

/**
 * Keeps what the user acts on where it stands on the screen while the page above it changes: the
 * bulk bar coming, going or growing (a refusal, its limit line, a wrap), the selection's line, the
 * page's status line going one render after the selection (review H1), the strip «Unterwegs» or a
 * notice coming above a deep-scrolled list. The QA of package 14 saw the first row of «Sender»
 * move from y 470 to 612 when the first box was ticked.
 *
 * The anchor is the element of the tab the user last pressed, focused or typed in; a press on the
 * head box or in the search above the bar keeps that control in place and lets the rows below
 * move (review M1). Without one, or when it stands in a sticky box (the bar, the table's head, the
 * facet column), the list itself is the anchor. Whenever the tab or the page changes size (a
 * ResizeObserver, called after layout and before paint), the anchor's top in the document is
 * compared with the last one; the page scrolls by the difference, so nothing moves on the screen.
 * Nothing is measured while React renders (review L8). The hook takes over the browser's own
 * scroll anchoring for the page while the tab is open (`overflow-anchor: none` on the root), or
 * the page would move twice; it compensates every change of size instead (review M3). A page too
 * short to scroll keeps the rest of the move; a new window size keeps nothing until the next act.
 */
export function useKeepInPlace(
  rootRef: RefObject<HTMLElement | null>,
  listRef: RefObject<HTMLElement | null>,
): void {
  useEffect(() => {
    const root = rootRef.current;
    if (!root || typeof ResizeObserver !== 'function') return;
    // The element acted on, and whether it stands in a sticky box (checked once, when it is set).
    let acted: { node: Element; sticky: boolean } | null = null;
    let last: Anchor | null = null;
    // A new size of the window moves everything, as the user wanted: nothing is kept until the
    // next press, focus or key (the layouts of the new width come over several frames).
    let resized = false;

    const list = (): Element | null => {
      // A frame with `display: contents` has no box of its own: its first child stands for it.
      const frame = listRef.current;
      return frame && getComputedStyle(frame).display === 'contents'
        ? frame.firstElementChild
        : frame;
    };
    const anchor = (): Element | null =>
      acted && !acted.sticky && acted.node.isConnected && root.contains(acted.node)
        ? acted.node
        : list();
    const remember = () => {
      const node = anchor();
      last = node ? { node, top: documentTop(node) } : null;
    };
    // Scrolls by what the anchor moved since it was last measured, and measures it again.
    const keep = () => {
      const node = anchor();
      if (!node) {
        last = null;
        return;
      }
      const top = documentTop(node);
      if (!resized && last && last.node === node && top !== last.top) {
        window.scrollBy({ top: top - last.top, behavior: 'instant' });
      }
      last = { node, top: documentTop(node) };
    };
    const act = (event: Event) => {
      const target = event.target;
      if (!(target instanceof Element) || !root.contains(target)) return;
      // A change may have come before this event and its observer (the focus moving into a
      // refusal after it was drawn): it is kept for the old anchor first.
      keep();
      resized = false;
      // The row or the label stands for its control: a visually hidden input may move inside
      // its label when the box changes its look.
      const node = target.closest('tr') ?? target.closest('label') ?? target;
      if (acted?.node !== node) acted = { node, sticky: inSticky(node, root) };
      remember();
    };
    // Measured before the change: a press, a focus or a key starts what may move the page.
    root.addEventListener('pointerdown', act, true);
    root.addEventListener('focusin', act, true);
    root.addEventListener('keydown', act, true);
    const resize = () => {
      resized = true;
    };
    window.addEventListener('resize', resize);

    const observer = new ResizeObserver(keep);
    // The tab (the bar, the lines, the list) and the page (its status line above the tabs).
    observer.observe(root);
    observer.observe(document.body);

    const html = document.documentElement;
    const anchoring = html.style.overflowAnchor;
    html.style.overflowAnchor = 'none';
    return () => {
      observer.disconnect();
      root.removeEventListener('pointerdown', act, true);
      root.removeEventListener('focusin', act, true);
      root.removeEventListener('keydown', act, true);
      window.removeEventListener('resize', resize);
      html.style.overflowAnchor = anchoring;
    };
  }, [rootRef, listRef]);
}
