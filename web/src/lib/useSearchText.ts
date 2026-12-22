import { useEffect, useRef, useState } from 'react';

interface SearchTextOptions {
  /** Quiet time in ms after the last key before the address follows the field. */
  delay: number;
  /**
   * Whether the address gets the text without the spaces around it (default). Without, the text
   * goes as typed; a text of spaces only is no search either way.
   */
  trim?: boolean;
}

/**
 * The text of a search field whose search lives in the address (`?q=`): the field answers every
 * key at once, the address (and with it the request) follows `delay` ms after the last key through
 * `commit`, and the field follows the address when it changes from elsewhere (Back, a link, a
 * reset). A value this hook wrote itself is not taken back, so a key typed while the address
 * catches up stays in the field. `commit` may change between renders; the latest one is called.
 */
export function useSearchText(
  value: string | undefined,
  commit: (value: string | undefined) => void,
  { delay, trim = true }: SearchTextOptions,
): [string, (text: string) => void] {
  const [text, setText] = useState(value ?? '');
  const [seen, setSeen] = useState(value);
  const [sent, setSent] = useState(value);
  if (value !== seen) {
    setSeen(value);
    if (value !== sent) {
      setSent(value);
      setText(value ?? '');
    }
  }

  const latest = useRef(commit);
  useEffect(() => {
    latest.current = commit;
  });

  const typed = trim ? text.trim() : text;
  useEffect(() => {
    if (typed === (value ?? '')) return undefined;
    const timer = window.setTimeout(() => {
      const next = typed.trim() === '' ? undefined : typed;
      setSent(next);
      latest.current(next);
    }, delay);
    return () => window.clearTimeout(timer);
  }, [delay, typed, value]);

  return [text, setText];
}
