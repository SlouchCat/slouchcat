import { useLayoutEffect, useRef, useState } from 'react';

/**
 * Whether the segments of the RadioGroup inside the element of the returned callback ref fit on
 * one line of the row that holds it (its parent). While they are drawn as segments, their width
 * on one line is measured (the segments and the gaps between them); while they are a list of
 * radios, that width is compared with the row. «Gruppen» at 768 to about 1000 px had four segments wrapping into two
 * lines (QA N10): the list of radios takes less room there.
 *
 * Without ResizeObserver (jsdom) the segments count as fitting.
 */
export function useSegmentsFit(): [fits: boolean, ref: (node: HTMLElement | null) => void] {
  const [fits, setFits] = useState(true);
  // A state, not a ref: the element comes with the list, after the first render.
  const [node, setNode] = useState<HTMLElement | null>(null);
  // The width of the segments on one line, from the last time they were drawn as segments.
  const need = useRef<number | null>(null);

  useLayoutEffect(() => {
    const row = node?.parentElement;
    if (!node || !row || typeof ResizeObserver !== 'function') return;
    const check = () => {
      const group = node.querySelector<HTMLElement>('[role="radiogroup"]');
      if (!group) return;
      if (group.getAttribute('aria-orientation') !== 'vertical') {
        const box = node.querySelector('input[type="radio"]')?.closest('label')?.parentElement;
        if (!box) return;
        const style = getComputedStyle(box);
        const items = [...box.children];
        need.current =
          items.reduce((sum, item) => sum + item.getBoundingClientRect().width, 0) +
          (Number.parseFloat(style.columnGap) || 0) * Math.max(0, items.length - 1) +
          (Number.parseFloat(style.paddingLeft) || 0) +
          (Number.parseFloat(style.paddingRight) || 0);
      }
      if (need.current !== null) setFits(Math.ceil(need.current) <= row.clientWidth);
    };
    check();
    const observer = new ResizeObserver(check);
    observer.observe(row);
    observer.observe(node);
    return () => observer.disconnect();
  }, [node]);

  return [fits, setNode];
}
