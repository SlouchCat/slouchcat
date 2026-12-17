import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState } from 'react';
import { liveTvKeys, type LiveListGroupMode, type LiveListStep } from '../queries';
import { withStep } from './draft';

// The draft of one source's channel list (concept 31 package 14, 20.3.5), as Radio keeps its offer
// draft (OfferTab.tsx): the steps, the steps once they rested (those go with every read), and what
// the controls show until the server's answer for a change is there. The lists read their pages
// with the rested steps from a ref and are invalidated in place when those change, so the rows stay
// and the focus stays on its box.

/** Quiet time after a change before the lists read again (Radio: 300 ms). */
export const DRAFT_SETTLE_MS = 300;

/** The key of every read of a source's channel list. */
export const listKey = (sourceId: number) =>
  [...liveTvKeys.all, 'sources', sourceId, 'list'] as const;

const NO_STEPS: readonly LiveListStep[] = [];

interface Shown {
  value: boolean | LiveListGroupMode;
  gen: number;
}

export interface ListDraft {
  /** The draft as the reader made it. */
  steps: readonly LiveListStep[];
  /** The steps the reads use (the draft once it rested). */
  settled: readonly LiveListStep[];
  /** The same for the page reads, which read it when they run. */
  stepsRef: { readonly current: readonly LiveListStep[] };
  /**
   * Adds a step to the draft as it stands now (also after an await: a step added meanwhile
   * stays); false when the draft would pass LIST_STEPS_MAX, which changes nothing.
   */
  add: (
    step: LiveListStep | readonly LiveListStep[],
    shown?: readonly [string, boolean | LiveListGroupMode][],
  ) => boolean;
  /** Forgets the draft («Verwerfen», after «Übernehmen»). */
  reset: () => void;
  /** What a control shows until the answer of its change: `e:<entry>` or `g:<group>`. */
  shown: (key: string) => boolean | LiveListGroupMode | undefined;
  /** The exceptions of a group remembered while it is «Nur markierte» or «Nichts». */
  memo: ReadonlyMap<number, readonly number[]>;
  remember: (groupId: number, ids: readonly number[] | null) => void;
}

export function useListDraft(sourceId: number): ListDraft {
  const queryClient = useQueryClient();
  const [steps, setSteps] = useState<readonly LiveListStep[]>(NO_STEPS);
  const [gen, setGen] = useState(0);
  // The draft and its generation as the last change left them, for `add` after an await: the
  // state of a render may be older than a step added meanwhile.
  const now = useRef<{ steps: readonly LiveListStep[]; gen: number }>({ steps: NO_STEPS, gen: 0 });
  const [overrides, setOverrides] = useState<ReadonlyMap<string, Shown>>(() => new Map());
  const [memo, setMemo] = useState<ReadonlyMap<number, readonly number[]>>(() => new Map());

  const [settled, setSettled] = useState<{ steps: readonly LiveListStep[]; gen: number }>({
    steps: [],
    gen: 0,
  });
  useEffect(() => {
    const at = gen;
    // An emptied draft at once (discarded, applied).
    const timer = window.setTimeout(
      () => setSettled({ steps, gen: at }),
      steps.length === 0 ? 0 : DRAFT_SETTLE_MS,
    );
    return () => window.clearTimeout(timer);
  }, [gen, steps]);

  const stepsRef = useRef<readonly LiveListStep[]>(NO_STEPS);
  useEffect(() => {
    if (stepsRef.current === settled.steps) return;
    stepsRef.current = settled.steps;
    let live = true;
    void queryClient.invalidateQueries({ queryKey: listKey(sourceId) }).then(() => {
      if (!live) return;
      // The answers are there: a control shows the server's value again, unless it changed since.
      setOverrides((previous) => {
        const next = new Map([...previous].filter(([, entry]) => entry.gen > settled.gen));
        return next.size === previous.size ? previous : next;
      });
    });
    return () => {
      live = false;
    };
  }, [queryClient, settled, sourceId]);

  const add = useCallback<ListDraft['add']>((step, shownValues = []) => {
    let next: LiveListStep[] | null = [...now.current.steps];
    const list: readonly LiveListStep[] = 'kind' in step ? [step] : step;
    for (const one of list) {
      next = next && withStep(next, one);
    }
    if (!next) return false;
    const at = now.current.gen + 1;
    now.current = { steps: next, gen: at };
    setGen(at);
    setOverrides((previous) => {
      const map = new Map(previous);
      for (const [key, value] of shownValues) map.set(key, { value, gen: at });
      return map;
    });
    setSteps(next);
    return true;
  }, []);

  const reset = useCallback(() => {
    now.current = { steps: NO_STEPS, gen: now.current.gen + 1 };
    setSteps(NO_STEPS);
    setGen(now.current.gen);
    setOverrides(new Map());
    setMemo(new Map());
  }, []);

  const remember = useCallback((groupId: number, ids: readonly number[] | null) => {
    setMemo((previous) => {
      const next = new Map(previous);
      if (ids && ids.length > 0) next.set(groupId, ids);
      else next.delete(groupId);
      return next;
    });
  }, []);

  return {
    steps,
    settled: settled.steps,
    stepsRef,
    add,
    reset,
    shown: (key) => overrides.get(key)?.value,
    memo,
    remember,
  };
}
