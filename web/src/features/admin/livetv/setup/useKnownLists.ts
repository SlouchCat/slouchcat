import { useEffect, useEffectEvent } from 'react';
import { withoutGone, type Edits, type StoredList } from './setupState';

/**
 * Lets the changes of lists go that the server no longer has, each time the lists are read anew:
 * saving them would be refused for good. Not while the changes are being saved, since a list they
 * delete is gone then too.
 */
export function useKnownLists(
  edits: Edits,
  stored: readonly StoredList[] | undefined,
  isPaused: boolean,
  onDropped: (left: Edits) => void,
): void {
  const dropped = useEffectEvent(onDropped);
  useEffect(() => {
    if (!stored || isPaused) return;
    const left = withoutGone(edits, stored);
    if (left !== edits) dropped(left);
  }, [edits, isPaused, stored]);
}
