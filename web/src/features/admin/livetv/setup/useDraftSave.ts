import { useCallback, useEffect, useRef, useState } from 'react';
import { saveLiveSetup, type LiveSetup } from './queries';

/** A change waits this long for the next one before the draft is stored. */
export const DRAFT_SAVE_MS = 800;

/** Browsers refuse a `keepalive` request whose body is larger than 64 KiB; some room for others. */
const KEEPALIVE_MAX = 60_000;

export interface DraftSave {
  /** The last refusal, until a later save went through. */
  error: unknown;
  /** Stores what is not stored yet, at once; resolves once nothing is on its way. */
  flush: () => Promise<void>;
  /** Stores nothing any more (the source is being saved or discarded), or goes on again. */
  hold: (held: boolean) => void;
}

/**
 * Keeps the draft of a source at the server (concept 34, 5.1): shortly after a change, at once
 * with another step and when the page is left. One save after the other, always with the newest
 * state, so an older answer never overwrites a newer draft.
 */
export function useDraftSave(sourceId: number, setup: LiveSetup, stored: LiveSetup): DraftSave {
  const text = JSON.stringify(setup);
  const [error, setError] = useState<unknown>(null);
  const latest = useRef(text);
  const sent = useRef(JSON.stringify(stored));
  const running = useRef<Promise<void> | null>(null);
  const held = useRef(false);

  const flush = useCallback((): Promise<void> => {
    if (running.current) return running.current;
    const run = async () => {
      while (!held.current && latest.current !== sent.current) {
        const next = latest.current;
        try {
          await saveLiveSetup(sourceId, JSON.parse(next) as LiveSetup);
          sent.current = next;
          setError(null);
        } catch (failure) {
          // The next change, or «Erneut versuchen», tries again; the page keeps everything.
          setError(failure);
          return;
        }
      }
    };
    running.current = run().finally(() => {
      running.current = null;
    });
    return running.current;
  }, [sourceId]);

  const step = useRef(setup.step);
  useEffect(() => {
    latest.current = text;
    if (step.current !== setup.step) {
      step.current = setup.step;
      void flush();
      return undefined;
    }
    const timer = window.setTimeout(() => void flush(), DRAFT_SAVE_MS);
    return () => window.clearTimeout(timer);
  }, [flush, setup.step, text]);
  // Leaving the page stores the last change without waiting.
  useEffect(() => () => void flush(), [flush]);
  // A reload or a closed tab ends the page before an answer: the newest state goes out on its own.
  useEffect(() => {
    const onHide = () => {
      const next = latest.current;
      if (held.current || next === sent.current) return;
      const fits = new Blob([next]).size <= KEEPALIVE_MAX;
      saveLiveSetup(sourceId, JSON.parse(next) as LiveSetup, fits).then(
        () => {
          sent.current = next;
        },
        () => undefined, // nobody is left to read it; a page that comes back saves with its next change
      );
    };
    window.addEventListener('pagehide', onHide);
    return () => window.removeEventListener('pagehide', onHide);
  }, [sourceId]);

  return {
    error,
    flush,
    hold: useCallback((on: boolean) => {
      held.current = on;
    }, []),
  };
}
