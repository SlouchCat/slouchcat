import { useEffect, useRef } from 'react';

/** Quiet time after typing before a search of live TV asks the server (Radio: 300 ms). */
export const SEARCH_SETTLE_MS = 300;

/**
 * Calls `onSettled` with `text` once it rested for `delay` ms after a change (and once after the
 * first render): the search fields of live TV ask the server only when typing pauses. The caller
 * decides whether the text differs from what it shows; `onSettled` may change between renders.
 */
export function useSettledText(
  text: string,
  onSettled: (text: string) => void,
  delay: number = SEARCH_SETTLE_MS,
): void {
  const latest = useRef(onSettled);
  useEffect(() => {
    latest.current = onSettled;
  });
  useEffect(() => {
    const timer = window.setTimeout(() => latest.current(text), delay);
    return () => window.clearTimeout(timer);
  }, [delay, text]);
}
