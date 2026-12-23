import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { invalidateLiveTv, type LiveRemovalFacts } from '../../queries';
import { saveLiveLists, type LiveListsSave, type LiveListsSaved } from '../queries';
import { LossDialog } from './LossDialog';

/** Whether a save ended because the administrator said no to what would go. */
export const isCancelled = (error: unknown): boolean =>
  error instanceof DOMException && error.name === 'AbortError';

/** A request that takes channels out or deletes a list; only then something can leave television. */
const mayLose = ({ changes }: LiveListsSave): boolean =>
  (changes.deletedGroupIds?.length ?? 0) > 0 ||
  (changes.lists ?? []).some((list) => (list.remove?.length ?? 0) > 0);

/**
 * Saving channel lists (concept 34, 5.2), for the guided steps, «Kanallisten» and the dialogs of
 * «Alle Kanäle»: a request that takes something away is asked without storing first, and what
 * leaves television is said in «Was wegfällt» before it is stored. Saying no rejects with an
 * `AbortError` (isCancelled) and changes nothing. `before` runs after the yes and before the lists
 * are stored, for what else a form stores; it answers the body to store when that changed it. The
 * holder renders `dialog`. `isStoring` is true only from the yes on, while it is really stored.
 */
export function useSaveLists(): {
  save: (
    body: LiveListsSave,
    before?: () => Promise<LiveListsSave | undefined>,
  ) => Promise<LiveListsSaved>;
  dialog: ReactNode;
  isStoring: boolean;
} {
  const queryClient = useQueryClient();
  const [facts, setFacts] = useState<LiveRemovalFacts | null>(null);
  const [isStoring, setIsStoring] = useState(false);
  const answer = useRef<((yes: boolean) => void) | null>(null);
  const settle = useCallback((yes: boolean) => {
    setFacts(null);
    answer.current?.(yes);
    answer.current = null;
  }, []);
  // A page left with the question open never saves.
  useEffect(() => () => answer.current?.(false), []);

  const save = useCallback(
    async (body: LiveListsSave, before?: () => Promise<LiveListsSave | undefined>) => {
      if (mayLose(body)) {
        const { removal } = await saveLiveLists({ ...body, dryRun: true });
        if (removal && removal.channels > 0) {
          const yes = await new Promise<boolean>((resolve) => {
            answer.current = resolve;
            setFacts(removal);
          });
          if (!yes) throw new DOMException('Cancelled', 'AbortError');
        }
      }
      setIsStoring(true);
      try {
        const saved = await saveLiveLists((await before?.()) ?? body);
        await invalidateLiveTv(queryClient);
        return saved;
      } finally {
        setIsStoring(false);
      }
    },
    [queryClient],
  );
  return {
    save,
    isStoring,
    dialog: (
      <LossDialog facts={facts} onCancel={() => settle(false)} onConfirm={() => settle(true)} />
    ),
  };
}
