import { useLayoutEffect, useRef, useState } from 'react';

/**
 * Whether the segments of the RadioGroup inside the element of the returned callback ref fit on
 * one line of the row that holds it (its parent). Their width on one line can only be measured
 * while they are drawn as segments: so new `labels` (other counts, another language) draw them as
 * segments once, the layout effect measures them before the browser paints and turns them into
 * a list of radios if they do not fit. While they are a list, the width measured for the same
 * labels is compared with the row when it changes size. «Gruppen» at 768 to about 1000 px had
 * four segments wrapping into two lines (QA N10): the list of radios takes less room there.
 *
 * Without ResizeObserver (jsdom) the segments count as fitting.
 */
export function useSegmentsFit(
  labels: string,
): [fits: boolean, ref: (node: HTMLElement | null) => void] {
  // The answer belongs to the labels it was measured for: other labels count as fitting until
  // they are measured, so they are drawn as segments first.
  const [fit, setFit] = useState({ labels, fits: true });
  const fits = fit.labels === labels ? fit.fits : true;
  // A state, not a ref: the element comes with the list, after the first render.
  const [node, setNode] = useState<HTMLElement | null>(null);
  // The width of the segments on one line, for `labels`.
  const need = useRef<{ labels: string; width: number } | null>(null);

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
        const edge = (side: 'Left' | 'Right') =>
          (Number.parseFloat(style[`padding${side}`]) || 0) +
          (Number.parseFloat(style[`border${side}Width`]) || 0);
        need.current = {
          labels,
          width:
            items.reduce((sum, item) => sum + item.getBoundingClientRect().width, 0) +
            (Number.parseFloat(style.columnGap) || 0) * Math.max(0, items.length - 1) +
            edge('Left') +
            edge('Right'),
        };
      }
      const measured = need.current;
      if (measured?.labels !== labels) return;
      const next = Math.ceil(measured.width) <= row.clientWidth;
      setFit((previous) =>
        previous.labels === labels && previous.fits === next ? previous : { labels, fits: next },
      );
    };
    check();
    const observer = new ResizeObserver(check);
    observer.observe(row);
    observer.observe(node);
    return () => observer.disconnect();
  }, [node, labels]);

  return [fits, setNode];
}
