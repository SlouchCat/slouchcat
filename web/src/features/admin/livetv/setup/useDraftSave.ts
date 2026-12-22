import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError, isApiError } from '@/api/client';
import { setupChanged } from './lists/texts';
import { readLiveSetup, saveLiveSetup, type LiveSetup } from './queries';
import { fromChanges, toChanges } from './setupState';

/** A change waits this long for the next one before the draft is stored. */
export const DRAFT_SAVE_MS = 800;

/** Browsers refuse a `keepalive` request whose body is larger than 64 KiB; some room for others. */
const KEEPALIVE_MAX = 60_000;

/** What the page changes of a draft; the revision is this hook's. */
export type DraftContent = Omit<LiveSetup, 'revision'>;

export interface DraftSave {
  /** The last refusal, until a later save went through. */
  error: unknown;
  /** Stores what is not stored yet, at once; resolves once nothing is on its way. */
  flush: () => Promise<void>;
  /**
   * Stores nothing any more (the source is being saved or discarded). Resolves once nothing is on
   * its way, with the revision that is stored then.
   */
  hold: () => Promise<number>;
  /** Goes on again after `hold`, with what was left meanwhile. */
  release: () => void;
  /** The server said that the draft was changed elsewhere: nothing is stored from here any more. */
  refuse: (error: unknown) => void;
}

/** The content of a draft as text; the same one whether the page or the server wrote it. */
const textOf = ({ step, changes, guide, mappings }: DraftContent): string =>
  JSON.stringify({
    step,
    changes: toChanges(fromChanges(changes)),
    guide: guide && [guide.kind, guide.sourceId],
    mappings: mappings.map(({ ref, epgSourceId, epgChannelId, epgName, pinned }) => [
      ref.entryId,
      ref.channelId,
      epgSourceId,
      epgChannelId,
      epgName,
      pinned === true,
    ]),
  });

/** What the server answers to a save on an old revision; said here before one is tried. */
const changedElsewhere = () =>
  new ApiError(409, {
    type: 'about:blank',
    title: 'Conflict',
    status: 409,
    code: 'live_setup_changed',
  });

/** Whether a save may have been stored although no answer says so. */
const isUnsure = (failure: unknown): boolean => !isApiError(failure) || failure.status >= 500;

/**
 * Keeps the draft of a source at the server (concept 34, 5.1): shortly after a change, at once
 * with another step and when the page is left. One save after the other, always with the newest
 * state on the revision the one before it made. A draft another window stored since is never
 * overwritten: the saving stops there.
 */
export function useDraftSave(sourceId: number, setup: DraftContent, stored: LiveSetup): DraftSave {
  const text = textOf(setup);
  const [error, setError] = useState<unknown>(null);
  const latest = useRef({ text, setup });
  // Looking at another step than the stored one is no change: a second window that is only opened
  // must not make the first one's revision old.
  const [opened] = useState(() => textOf({ ...stored, step: setup.step }));
  const sent = useRef(opened);
  const revision = useRef(stored.revision);
  /** Saves without an answer, as text: one of them may be what the server has. */
  const unsure = useRef<string[]>([]);
  const running = useRef<Promise<void> | null>(null);
  const isHeld = useRef(false);
  const isStopped = useRef(false);
  /** The page came back from the browser's cache: what the server has now is not known. */
  const isBack = useRef(false);
  /** What went out with the last pagehide, as text. */
  const parting = useRef<string | null>(null);

  /** An answer came. The one of an earlier save, after that of a later one, says nothing new. */
  const arrived = useCallback((storedText: string, made: number) => {
    unsure.current = unsure.current.filter((one) => one !== storedText);
    if (made <= revision.current) return;
    revision.current = made;
    sent.current = storedText;
    setError(null);
  }, []);

  /** Takes the server's revision when what it has is an own save whose answer was lost. */
  const recognise = useCallback(async (): Promise<boolean> => {
    if (unsure.current.length === 0) return false;
    const now = await readLiveSetup(sourceId).catch(() => null);
    if (!now) return false;
    const found = textOf(now);
    if (!unsure.current.includes(found)) return false;
    revision.current = now.revision;
    sent.current = found;
    unsure.current = [];
    return true;
  }, [sourceId]);

  /**
   * Back from the cache: the draft may have been stored elsewhere meanwhile, or by the last request of
   * this page. Whether the saving may go on.
   */
  const reread = useCallback(async (): Promise<boolean> => {
    const now = await readLiveSetup(sourceId);
    if (now.revision !== revision.current) {
      const found = textOf(now);
      if (found !== sent.current && !unsure.current.includes(found)) return false;
      revision.current = now.revision;
      sent.current = found;
    }
    isBack.current = false;
    return true;
  }, [sourceId]);

  const flush = useCallback((): Promise<void> => {
    if (running.current) return running.current;
    const run = async () => {
      while (
        !isHeld.current &&
        !isStopped.current &&
        (isBack.current || latest.current.text !== sent.current)
      ) {
        if (isBack.current) {
          try {
            if (await reread()) continue;
            isStopped.current = true;
            setError(changedElsewhere());
          } catch (failure) {
            setError(failure);
          }
          return;
        }
        const next = latest.current;
        try {
          const answer = await saveLiveSetup(sourceId, {
            ...next.setup,
            revision: revision.current,
          });
          arrived(next.text, answer.revision);
        } catch (failure) {
          if (setupChanged(failure)) {
            if (await recognise()) continue;
            isStopped.current = true;
          } else if (isUnsure(failure)) unsure.current.push(next.text);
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
  }, [arrived, recognise, reread, sourceId]);

  const step = useRef(setup.step);
  useEffect(() => {
    latest.current = { text, setup };
  });
  useEffect(() => {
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
  // A save on its way counts as arrived: the server makes the next revision with each one.
  useEffect(() => {
    const onHide = () => {
      const next = latest.current;
      if (isHeld.current || isStopped.current || next.text === sent.current) return;
      if (parting.current === next.text) return;
      parting.current = next.text;
      const body = { ...next.setup, revision: revision.current + (running.current ? 1 : 0) };
      const fits = new Blob([JSON.stringify(body)]).size <= KEEPALIVE_MAX;
      unsure.current.push(next.text);
      saveLiveSetup(sourceId, body, fits).then(
        (answer) => arrived(next.text, answer.revision),
        () => {
          parting.current = null; // nobody is left to read why; a page that comes back tries again
        },
      );
    };
    const onShow = (event: PageTransitionEvent) => {
      if (!event.persisted) return;
      isBack.current = true;
      parting.current = null;
      // A request the cache cut off ends first.
      void flush().then(() => (isBack.current ? flush() : undefined));
    };
    window.addEventListener('pagehide', onHide);
    window.addEventListener('pageshow', onShow);
    return () => {
      window.removeEventListener('pagehide', onHide);
      window.removeEventListener('pageshow', onShow);
    };
  }, [arrived, flush, sourceId]);

  return {
    error,
    flush,
    hold: useCallback(async () => {
      isHeld.current = true;
      await running.current;
      await recognise();
      return revision.current;
    }, [recognise]),
    release: useCallback(() => {
      isHeld.current = false;
      void flush();
    }, [flush]),
    refuse: useCallback((failure: unknown) => {
      isStopped.current = true;
      setError(failure);
    }, []),
  };
}
